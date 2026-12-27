//go:build linux && !android

package linux

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/scrollbar"
	"github.com/nsgo-dev/nsgo/internal/platform/textselect"
)

func selectionScrollFixture() (*window, *view, *view) {
	root := &view{id: 1, frame: driver.Bounds{Size: driver.Size{Width: 400, Height: 300}}}
	sc := &view{
		id:     2,
		kind:   driver.KindScroll,
		parent: root,
		frame:  driver.Bounds{Origin: driver.Point{X: 20, Y: 30}, Size: driver.Size{Width: 200, Height: 120}},
		size:   driver.Size{Width: 200, Height: 800},
		offset: driver.Point{Y: 200},
	}
	text := &view{id: 3, kind: driver.KindText, parent: sc}
	root.children, sc.children = []*view{sc}, []*view{text}
	w := &window{
		root:     1,
		views:    []*view{nil, root, sc, text},
		animator: driver.NewAnimator(nil),
	}
	return w, sc, text
}

func TestSelectionScrollTarget(t *testing.T) {
	const frameInterval = textselect.AutoScrollProbeInterval
	for _, tc := range []struct {
		name string
		p    driver.Point
		down bool
	}{
		{"top band", driver.Point{X: 100, Y: 31}, false},
		{"above", driver.Point{X: 100, Y: 10}, false},
		{"bottom band", driver.Point{X: 100, Y: 149}, true},
		{"below", driver.Point{X: 100, Y: 170}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, sc, text := selectionScrollFixture()
			v, to := w.selectionScrollTarget(text, tc.p, 16*time.Millisecond)
			if v != sc || (tc.down && to.Y <= sc.offset.Y) || (!tc.down && to.Y >= sc.offset.Y) || to.X != 0 {
				t.Fatalf("target = %p %v, want scroll %p moving down=%v from %v", v, to, sc, tc.down, sc.offset)
			}
			_, twice := w.selectionScrollTarget(text, tc.p, 32*time.Millisecond)
			if !closeTo(float64(twice.Y-sc.offset.Y), float64(2*(to.Y-sc.offset.Y))) {
				t.Errorf("32 ms moved %g, want twice 16 ms's %g", twice.Y-sc.offset.Y, to.Y-sc.offset.Y)
			}
		})
	}
	t.Run("interior and limits", func(t *testing.T) {
		w, sc, text := selectionScrollFixture()
		if v, _ := w.selectionScrollTarget(text, driver.Point{X: 100, Y: 90}, frameInterval); v != nil {
			t.Error("pointer in the middle starts scrolling")
		}
		sc.offset.Y = -100 // A touch pull must not start edge scrolling in the middle.
		if v, _ := w.selectionScrollTarget(text, driver.Point{X: 100, Y: 90}, frameInterval); v != nil {
			t.Error("interior pointer settles an overscrolled view")
		}
		sc.offset.Y = 1
		if v, to := w.selectionScrollTarget(text, driver.Point{X: 100, Y: 0}, frameInterval); v != sc || to.Y != 0 {
			t.Fatalf("top clamp = %p %v, want scroll at zero", v, to)
		}
		sc.offset.Y = 0
		if v, _ := w.selectionScrollTarget(text, driver.Point{X: 100, Y: 0}, frameInterval); v != nil {
			t.Error("exhausted scroll keeps ticking")
		}
		sc.offset = sc.clampOffset(driver.Point{Y: 10000}, false)
		if v, _ := w.selectionScrollTarget(text, driver.Point{X: 100, Y: 200}, frameInterval); v != nil {
			t.Error("bottom limit keeps ticking")
		}
	})
	t.Run("insets and horizontal axis", func(t *testing.T) {
		w, sc, text := selectionScrollFixture()
		sc.ownScroll().Behavior.ContentInset.Top = 12
		sc.offset.Y = 0
		if v, to := w.selectionScrollTarget(text, driver.Point{X: 100, Y: 0}, frameInterval); v != sc || to.Y != -12 {
			t.Fatalf("inset clamp = %p %v, want -12", v, to)
		}
		sc.ownScroll().Horizontal = true
		sc.ownScroll().Behavior.ContentInset = driver.Edges{}
		sc.size, sc.offset = driver.Size{Width: 800, Height: 120}, driver.Point{X: 200}
		for _, x := range []driver.Points{0, 240} {
			v, to := w.selectionScrollTarget(text, driver.Point{X: x, Y: 90}, frameInterval)
			if v != sc || to.Y != 0 || (x == 0 && to.X >= 200) || (x > 0 && to.X <= 200) {
				t.Errorf("horizontal pointer x=%g: target %p %v", x, v, to)
			}
		}
	})
	for _, state := range []string{"disabled", "hidden", "deleted", "detached"} {
		t.Run(state, func(t *testing.T) {
			w, sc, text := selectionScrollFixture()
			switch state {
			case "disabled":
				sc.ownScroll().Behavior.NoScroll = true
			case "hidden":
				sc.parent.ownStyle().Hidden = true
			case "deleted":
				text.deleted = true
			case "detached":
				sc.parent = nil
			}
			if v, _ := w.selectionScrollTarget(text, driver.Point{X: 100, Y: 0}, frameInterval); v != nil {
				t.Errorf("%s selection still scrolls", state)
			}
		})
	}
}

func TestSelectionScrollNestedPort(t *testing.T) {
	const frameInterval = textselect.AutoScrollProbeInterval
	w, outer, text := selectionScrollFixture()
	outer.frame.Size.Height, outer.offset.Y = 200, 100
	inner := &view{
		id:     4,
		kind:   driver.KindScroll,
		parent: outer,
		frame:  driver.Bounds{Origin: driver.Point{Y: 50}, Size: driver.Size{Width: 200, Height: 160}},
		size:   driver.Size{Width: 200, Height: 600},
		offset: driver.Point{Y: 100},
	}
	outer.children, inner.children, text.parent = []*view{inner}, []*view{text}, inner
	w.views = append(w.views, inner)
	port, ok := w.selectionScrollPort(inner)
	if !ok || port != (textselect.Port{Left: 20, Top: 30, Right: 220, Bottom: 140}) {
		t.Fatalf("clipped inner viewport = %v, %v", port, ok)
	}
	p := driver.Point{X: 100, Y: 31}
	if v, to := w.selectionScrollTarget(text, p, frameInterval); v != inner || to.Y >= inner.offset.Y {
		t.Fatalf("inner selection target = %p %v, want inner %p moving up", v, to, inner)
	}
	inner.offset.Y = 0
	if v, to := w.selectionScrollTarget(text, p, frameInterval); v != outer || to.Y >= outer.offset.Y {
		t.Fatalf("exhausted inner target = %p %v, want outer %p moving up", v, to, outer)
	}
	// Exhausting an inner view alone must not scroll an outer view whose
	// own visible edge the pointer has not reached.
	inner.frame.Origin.Y = 180
	if v, _ := w.selectionScrollTarget(text, driver.Point{X: 100, Y: 111}, frameInterval); v != nil {
		t.Errorf("inner top inside the outer viewport scrolls %p", v)
	}
}

func TestSelectionScrollClippedPort(t *testing.T) {
	const frameInterval = textselect.AutoScrollProbeInterval
	w, sc, text := selectionScrollFixture()
	clip := &view{
		id:     4,
		parent: w.views[1],
		style:  &driver.ViewStyle{Clip: true, BorderWidth: 4},
		frame:  driver.Bounds{Origin: driver.Point{X: 20, Y: 40}, Size: driver.Size{Width: 160, Height: 100}},
	}
	w.views[1].children = []*view{clip}
	clip.children, sc.parent = []*view{sc}, clip
	sc.frame = driver.Bounds{Origin: driver.Point{X: -20, Y: -30}, Size: driver.Size{Width: 200, Height: 200}}
	w.views = append(w.views, clip)
	port, ok := w.selectionScrollPort(sc)
	if !ok || port != (textselect.Port{Left: 24, Top: 44, Right: 176, Bottom: 136}) {
		t.Fatalf("clipped padding box = %v, %v", port, ok)
	}
	if v, to := w.selectionScrollTarget(text, driver.Point{X: 100, Y: 45}, frameInterval); v != sc || to.Y >= sc.offset.Y {
		t.Errorf("visible clipping edge did not scroll up: %p %v", v, to)
	}
	clip.frame.Size.Height = 0
	if v, _ := w.selectionScrollTarget(text, driver.Point{X: 100, Y: 45}, frameInterval); v != nil {
		t.Error("invisible viewport still scrolls")
	}
}

func TestSelectionAutoScrollLifecycle(t *testing.T) {
	start := func() (*window, *view, *view) {
		w, sc, text := selectionScrollFixture()
		w.selecting = &textselect.Selection{Area: sc.id, Dragging: true}
		w.selectionAutoScroll = &selectionAutoScroll{source: text, point: driver.Point{X: 100, Y: 90}}
		return w, sc, text
	}

	t.Run("step moves scroll, shows bar, interior stops immediately, edge resumes", func(t *testing.T) {
		w, sc, _ := start()
		w.autoScrollSelection(driver.Point{X: 100, Y: 170})
		if !w.selectionAutoScroll.ticking {
			t.Fatal("edge drag did not start ticking")
		}
		t0 := w.selectionAutoScroll.last
		if !w.stepSelectionAutoScroll(t0.Add(16 * time.Millisecond)) {
			t.Fatal("step stopped unexpectedly")
		}
		if sc.offset.Y <= 200 {
			t.Fatalf("offset = %g, want > 200", sc.offset.Y)
		}
		if !w.showsBar(sc) {
			t.Error("autoscroll did not mark scroll indicator visible")
		}
		// Moving back inside stops ticking; the bar stays for IndicatorHold,
		// then fades out over IndicatorFade.
		w.autoScrollSelection(driver.Point{X: 100, Y: 90})
		if w.selectionAutoScroll.ticking {
			t.Fatal("interior move kept ticking")
		}
		if !w.showsBar(sc) {
			t.Fatal("interior move hid the bar before IndicatorHold elapsed")
		}
		base := time.Now()
		sc.barShown = base
		w.step(sc, base.Add(scrollbar.IndicatorHold+scrollbar.IndicatorFade/2), false)
		if a := sc.barAlpha; a <= 0 || a >= 1 {
			t.Fatalf("mid-fade barAlpha = %v, want between 0 and 1", a)
		}
		w.step(sc, base.Add(scrollbar.IndicatorHold+scrollbar.IndicatorFade), false)
		if w.showsBar(sc) || sc.barTicking {
			t.Fatalf("bar did not fade out: showsBar=%v ticking=%v", w.showsBar(sc), sc.barTicking)
		}
		if w.stepSelectionAutoScroll(t0.Add(32 * time.Millisecond)) {
			t.Error("step kept running after interior stop")
		}
		// Moving back past the top edge resumes without a new press.
		resting := sc.offset.Y
		w.autoScrollSelection(driver.Point{X: 100, Y: 10})
		if !w.selectionAutoScroll.ticking {
			t.Fatal("resumed edge drag did not restart ticking")
		}
		if !w.stepSelectionAutoScroll(w.selectionAutoScroll.last.Add(16 * time.Millisecond)) {
			t.Fatal("resumed step stopped unexpectedly")
		}
		if sc.offset.Y >= resting {
			t.Errorf("resumed upward scroll offset = %g, want < %g", sc.offset.Y, resting)
		}
	})

	t.Run("stops on release, cancel, grab broken, clear, delete, and close", func(t *testing.T) {
		for _, stop := range []string{"selectUp", "dragCancel", "grabBroken", "focusLost", "clear", "deleteSource", "close"} {
			t.Run(stop, func(t *testing.T) {
				w, sc, text := start()
				w.autoScrollSelection(driver.Point{X: 100, Y: 170})
				w.stepSelectionAutoScroll(w.selectionAutoScroll.last.Add(16 * time.Millisecond))
				if !w.showsBar(sc) {
					t.Fatal("expected bar shown before stop")
				}
				switch stop {
				case "selectUp":
					w.selectUp()
				case "dragCancel":
					h := registerWindow(w)
					defer windowHandles.Delete(h)
					dragCancelCallback(0, 0, h)
				case "grabBroken":
					origType := gdkEventGetEventType
					gdkEventGetEventType = func(uintptr) int32 { return gdkGrabBroken }
					defer func() { gdkEventGetEventType = origType }()
					if w.shieldEvent(1, false) {
						t.Error("GDK_GRAB_BROKEN should not be consumed")
					}
				case "focusLost":
					// A window that has never been active ignores an inactive state
					// notification; losing focus after becoming active stops the drag.
					h := registerWindow(w)
					defer windowHandles.Delete(h)
					activityCallback(0, 0, 0)
					if w.selectionAutoScroll == nil || !w.selecting.Dragging {
						t.Fatal("inactive state notification aborted drag before focus was ever acquired")
					}
					w.selectingActive = true
					activityCallback(0, 0, 0)
				case "clear":
					w.clearSelection()
				case "deleteSource":
					w.delete(text)
				case "close":
					w.closing.Store(true)
					if w.stepSelectionAutoScroll(w.selectionAutoScroll.last.Add(16 * time.Millisecond)) {
						t.Error("closing window kept stepping")
					}
				}
				if w.selectionAutoScroll != nil {
					t.Errorf("%s left selectionAutoScroll active", stop)
				}
				if !w.showsBar(sc) {
					t.Errorf("%s hid the scroll bar before IndicatorHold elapsed", stop)
				}
				if stop != "deleteSource" && stop != "close" && w.selecting != nil && w.selecting.Dragging {
					t.Errorf("%s left selection dragging", stop)
				}
			})
		}
	})
}
