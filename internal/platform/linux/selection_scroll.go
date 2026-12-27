//go:build linux && !android

package linux

import (
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/textselect"
)

// selectionAutoScroll belongs to one press. Keep its original view so an area
// around several scroll views follows the one where the drag began.
type selectionAutoScroll struct {
	source  *view
	point   driver.Point
	active  *view
	last    time.Time
	ticking bool
}

func (w *window) selectionSourceAt(p driver.Point) *view {
	root := w.view(w.root)
	if root == nil {
		return nil
	}
	return viewAt(root, p, func(*view) bool { return true })
}

func (w *window) setSelectionAutoScrollActive(v *view) {
	s := w.selectionAutoScroll
	if s == nil || s.active == v {
		return
	}
	old := s.active
	s.active = v
	if old != nil && !old.deleted && old.widget != 0 {
		gtkWidgetQueueDraw(old.widget)
	}
	if v != nil && !v.deleted && v.widget != 0 {
		gtkWidgetQueueDraw(v.widget)
	}
}

func (w *window) stopSelectionAutoScroll() {
	s := w.selectionAutoScroll
	if s == nil {
		return
	}
	w.setSelectionAutoScrollActive(nil)
	s.ticking = false
	w.selectionAutoScroll = nil
}

func (w *window) autoScrollSelection(p driver.Point) {
	s := w.selectionAutoScroll
	if s == nil {
		return
	}
	s.point = p
	if v, _ := w.selectionScrollTarget(s.source, p, textselect.AutoScrollProbeInterval); v == nil {
		if s.ticking {
			s.ticking = false
			w.setSelectionAutoScrollActive(nil)
		}
		return
	}
	if s.ticking {
		return
	}
	s.ticking = true
	s.last = time.Now()
	if w.surface != 0 {
		w.startClock()
	}
}

func (w *window) stepSelectionAutoScroll(now time.Time) bool {
	s := w.selectionAutoScroll
	if s == nil || !s.ticking {
		return false
	}
	sl := w.selecting
	if w.closing.Load() || sl == nil || !sl.Dragging {
		w.stopSelectionAutoScroll()
		return false
	}
	dt := min(now.Sub(s.last), textselect.AutoScrollMaxDelta)
	s.last = now
	if dt <= 0 {
		return true
	}
	v, to := w.selectionScrollTarget(s.source, s.point, dt)
	if v == nil {
		s.ticking = false
		w.setSelectionAutoScrollActive(nil)
		return false
	}
	w.setSelectionAutoScrollActive(v)
	w.interruptScroll(v)
	if w.scrollTo(v, to) {
		w.showBar(v)
	}
	// The pointer stayed put, but the text underneath it moved.
	w.listSelection()
	sl.Model.Drag(sl, s.point)
	w.showSelection()
	return true
}

func (w *window) selectionScrollTree() textselect.ScrollTree[*view] {
	return textselect.ScrollTree[*view]{
		Parent:        func(v *view) (*view, bool) { return v.parent, v.parent != nil },
		Deleted:       func(v *view) bool { return v.deleted },
		IsScroll:      func(v *view) bool { return v.kind == driver.KindScroll },
		Style:         func(v *view) *driver.ViewStyle { return v.viewStyle() },
		Config:        func(v *view) *driver.ScrollConfig { return v.scrollConfig() },
		Offset:        func(v *view) driver.Point { return v.offset },
		ClampOffset:   func(v *view, offset driver.Point) driver.Point { return v.clampOffset(offset, false) },
		SurfaceBounds: w.surfaceBounds,
	}
}

// selectionScrollTarget chooses the innermost ancestor that can move toward
// the pointer. A clipped inner view uses its visible port, and an exhausted
// one leaves an outer scroll view a chance to move at its own edge.
func (w *window) selectionScrollTarget(source *view, p driver.Point, dt time.Duration) (*view, driver.Point) {
	return w.selectionScrollTree().ScrollTarget(source, p, dt)
}

// selectionScrollPort clips the viewport to the window and clipping ancestors.
// Its coordinates match the surface-space text boxes used by listSelection.
func (w *window) selectionScrollPort(v *view) (textselect.Port, bool) {
	return w.selectionScrollTree().ScrollPort(v)
}
