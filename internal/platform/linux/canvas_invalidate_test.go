//go:build linux && !android

package linux

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestPlacementInvalidationRedrawsCanvasesUnder checks that a change to a
// view's placement or transform queues a redraw of every canvas under it, so
// the cached snapshot's device-pixel snap translation is recomputed, while a
// paint-only change leaves the canvases' snapshots alone.
func TestPlacementInvalidationRedrawsCanvasesUnder(t *testing.T) {
	prevDraw, prevParent := gtkWidgetQueueDraw, gtkWidgetGetParent
	var draws []uintptr
	gtkWidgetQueueDraw = func(widget uintptr) { draws = append(draws, widget) }
	gtkWidgetGetParent = func(uintptr) uintptr { return 0 }
	t.Cleanup(func() {
		gtkWidgetQueueDraw = prevDraw
		gtkWidgetGetParent = prevParent
	})

	style := &driver.ViewStyle{Opacity: 1}
	canvas := &view{id: 3, kind: driver.KindCanvas, widget: 103, style: style, drawing: &driver.Drawing{}}
	plain := &view{id: 4, kind: driver.KindView, widget: 104, style: style}
	parent := &view{id: 2, kind: driver.KindView, widget: 102, style: style, children: []*view{canvas, plain}}
	root := &view{id: 1, kind: driver.KindView, widget: 101, style: style, children: []*view{parent}}
	canvas.parent, plain.parent, parent.parent = parent, parent, root
	w := &window{animator: driver.NewAnimator(nil), views: []*view{nil, root, parent, canvas, plain}}

	take := func() []uintptr {
		d := draws
		draws = nil
		return d
	}
	w.invalidate(parent, invalidateDraw)
	if ds := take(); slices.Contains(ds, 103) || !slices.Contains(ds, 102) {
		t.Fatalf("paint-only invalidation drew %v, want parent %d and no canvas %d", ds, 102, 103)
	}
	for _, inv := range []viewInvalidation{invalidateReposition, invalidateBoth} {
		w.invalidate(parent, inv)
		ds := take()
		if !slices.Contains(ds, 103) {
			t.Fatalf("invalidation %v drew %v, want canvas %d", inv, ds, 103)
		}
		if slices.Contains(ds, 104) {
			t.Fatalf("invalidation %v drew plain sibling %d with the canvas", inv, 104)
		}
	}
	w.invalidate(canvas, invalidateReposition)
	if ds := take(); !slices.Contains(ds, 103) {
		t.Fatalf("canvas reposition drew %v, want its own widget %d", ds, 103)
	}
	w.invalidate(root, invalidateReposition)
	if ds := take(); !slices.Contains(ds, 103) {
		t.Fatalf("ancestor reposition drew %v, want descendant canvas %d", ds, 103)
	}
}
