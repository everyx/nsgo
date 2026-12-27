//go:build linux && !android

package linux

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestSelectionDragAutoScroll holds one drag update at a viewport edge. The
// GTK frame clock must keep moving both the viewport and Pango selection, with
// the selectable area either inside or around the scroll view, stopping cleanly
// on interior return, release, gesture cancellation, grab break, or clear.
func TestSelectionDragAutoScroll(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	title := "nsgo-selection-autoscroll"
	content := strings.Repeat("Synthetic paragraph for cross-screen text selection.\n", 100)
	var scrollEvents, selectionEvents atomic.Int64
	app := func(cx *core.Scope) core.Node {
		cx.SetTitle(title + "|ready")
		text := func() core.Node {
			return core.Text{Content: content, Style: core.Style{Width: core.Pct(100), FontSize: 16, LineHeight: 24}}
		}
		padded := func(selectable bool) core.Node {
			return core.View{Selectable: selectable, OnTextSelection: func(core.TextSelection) { selectionEvents.Add(1) },
				Style: core.Style{Width: core.Pct(100), FlexShrink: core.NoShrink, Padding: core.All(12)}, Children: []core.Node{text()}}
		}
		scroll := func(child core.Node) core.Node {
			return core.Scroll{Style: core.Style{Width: core.Pt(480), Height: core.Pt(240), FlexShrink: core.NoShrink},
				OnScroll: func(core.ScrollEvent) { scrollEvents.Add(1) }, Children: []core.Node{child}}
		}
		return core.View{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100), Direction: core.Row,
			Padding: core.All(24), Gap: 24, Background: core.RGB(0xffffff)}, Children: []core.Node{
			scroll(padded(true)),
			core.View{Selectable: true, OnTextSelection: func(core.TextSelection) { selectionEvents.Add(1) },
				Style: core.Style{Width: core.Pt(480), Height: core.Pt(240), FlexShrink: core.NoShrink}, Children: []core.Node{scroll(padded(false))}},
		}}
	}
	w := startTestWindow(t, app, Options{Title: title, Width: 1032, Height: 288})
	waitForTitle(t, w, title+"|ready")
	waitSurfaceMapped(t, w)

	for _, tc := range []struct {
		name    string
		down    bool
		outside bool
		stop    string
	}{
		{"up inside area release", false, false, "release"},
		{"down inside area capture lost", true, false, "cancel"},
		{"up surrounding area clear", false, true, "clear"},
		{"down surrounding area release", true, true, "release"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sc *view
			var bounds driver.Bounds
			var anchor, edge driver.Point
			var beforeEvents, beforeSelections int64
			var applied uint32
			var initialChars int
			w.onLoop(t, func() {
				w.clearSelection()
				for _, v := range w.views {
					if v == nil || v.kind != driver.KindScroll {
						continue
					}
					b, _ := w.surfaceBounds(v)
					if sc == nil || (tc.outside && b.Origin.X > bounds.Origin.X) || (!tc.outside && b.Origin.X < bounds.Origin.X) {
						sc, bounds = v, b
					}
				}
				if sc == nil {
					t.Error("scroll views were not mounted")
					return
				}
				w.interruptScroll(sc)
				w.scrollTo(sc, driver.Point{Y: 1000})
				if sc.offset.Y != 1000 {
					t.Errorf("positive control: long document scrolled to %v, want y=1000", sc.offset)
					return
				}
				anchor = driver.Point{X: bounds.Origin.X + 180, Y: bounds.Origin.Y + bounds.Size.Height - 36}
				edge = driver.Point{X: anchor.X, Y: bounds.Origin.Y + 1}
				if tc.down {
					anchor.Y = bounds.Origin.Y + 36
					edge.Y = bounds.Origin.Y + bounds.Size.Height - 1
				}
				w.pointerDown(anchor, 1, 0, 0, 1)
				if w.selecting == nil || !w.selecting.Dragging {
					t.Error("native press did not start a text selection drag")
					return
				}
				sc.barAlpha, sc.barTicking, sc.barShown = 0, false, time.Time{}
				dragUpdateCallback(0, float64(edge.X-anchor.X), float64(edge.Y-anchor.Y), w.handle)
				beforeEvents, beforeSelections, applied = scrollEvents.Load(), selectionEvents.Load(), sc.applied
				initialChars = len(w.selecting.Model.Text(w.selecting))
			})
			if t.Failed() {
				return
			}
			moved := func(from, to driver.Points) bool {
				return (tc.down && to > from) || (!tc.down && to < from)
			}

			// Wait for the GTK frame clock to scroll and extend selection across ticks.
			var sampleOffset, afterOffset driver.Points
			var sampleChars, afterChars int
			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				time.Sleep(40 * time.Millisecond)
				var done bool
				w.onLoop(t, func() {
					curOff := sc.offset.Y
					curChars := len(w.selecting.Model.Text(w.selecting))
					if sampleOffset == 0 && moved(1000, curOff) && curChars > initialChars {
						sampleOffset, sampleChars = curOff, curChars
						if !w.showsBar(sc) {
							t.Error("autoscroll did not show the scroll indicator")
						}
					} else if sampleOffset != 0 && moved(sampleOffset, curOff) && curChars > sampleChars {
						afterOffset, afterChars = curOff, curChars
						done = true
					}
				})
				if done {
					break
				}
			}
			if sampleOffset == 0 || afterOffset == 0 {
				t.Fatalf("stationary edge did not keep extending: offsets 1000 -> %g -> %g; chars %d -> %d -> %d",
					sampleOffset, afterOffset, initialChars, sampleChars, afterChars)
			}

			// Moving pointer back inside stops autoscrolling immediately.
			var resting driver.Points
			w.onLoop(t, func() {
				middle := driver.Point{X: anchor.X, Y: bounds.Origin.Y + bounds.Size.Height/2}
				dragUpdateCallback(0, float64(middle.X-anchor.X), float64(middle.Y-anchor.Y), w.handle)
				resting = sc.offset.Y
				if w.selectionAutoScroll == nil || w.selectionAutoScroll.ticking {
					t.Error("interior pointer did not stop autoscroll immediately")
				}
			})
			time.Sleep(140 * time.Millisecond)
			w.onLoop(t, func() {
				if sc.offset.Y != resting {
					t.Errorf("interior pointer kept scrolling: %g -> %g", resting, sc.offset.Y)
				}
				// Resume beyond the viewport, without a second press.
				if tc.down {
					edge.Y = bounds.Origin.Y + bounds.Size.Height + 16
				} else {
					edge.Y = bounds.Origin.Y - 16
				}
				sc.barAlpha, sc.barTicking, sc.barShown = 0, false, time.Time{}
				dragUpdateCallback(0, float64(edge.X-anchor.X), float64(edge.Y-anchor.Y), w.handle)
			})

			resumed := false
			deadline = time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				time.Sleep(40 * time.Millisecond)
				w.onLoop(t, func() {
					if moved(resting, sc.offset.Y) {
						resumed = true
						if !w.showsBar(sc) {
							t.Error("resumed autoscroll did not show the scroll indicator")
						}
					}
				})
				if resumed {
					break
				}
			}
			if !resumed {
				t.Fatalf("outside pointer did not resume autoscroll from %g", resting)
			}

			// Wait for engine to dispatch queued scroll and selection events, then stop.
			w.engine.Sync()
			w.onLoop(t, func() {
				if sc.applied != applied {
					t.Errorf("user autoscroll advanced app command count: %d -> %d", applied, sc.applied)
				}
				if scrollEvents.Load() <= beforeEvents || selectionEvents.Load() <= beforeSelections {
					t.Errorf("autoscroll did not report scroll (%d -> %d) and selection (%d -> %d) events",
						beforeEvents, scrollEvents.Load(), beforeSelections, selectionEvents.Load())
				}
				switch tc.stop {
				case "cancel":
					dragCancelCallback(0, 0, w.handle)
				case "clear":
					w.selectKey(gdkEscape, 0)
					w.pointerUp(edge)
				default:
					dragEndCallback(0, float64(edge.X-anchor.X), float64(edge.Y-anchor.Y), w.handle)
					w.pointerUp(edge)
				}
				if w.selecting != nil && w.selecting.Dragging {
					t.Errorf("%s did not end the drag", tc.stop)
				}
				if w.selectionAutoScroll != nil {
					t.Errorf("%s did not clear selectionAutoScroll", tc.stop)
				}
				resting = sc.offset.Y
			})
			time.Sleep(140 * time.Millisecond)
			w.onLoop(t, func() {
				if sc.offset.Y != resting {
					t.Errorf("%s left scrolling: %g -> %g", tc.stop, resting, sc.offset.Y)
				}
			})
		})
	}
}

// TestSelectionDragAutoScrollHorizontal verifies stationary horizontal edge
// autoscrolling in a horizontal Scroll viewport on Linux.
func TestSelectionDragAutoScrollHorizontal(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	title := "nsgo-selection-autoscroll-h"
	longLine := strings.Repeat("word ", 200)
	app := func(cx *core.Scope) core.Node {
		cx.SetTitle(title + "|ready")
		return core.View{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100), Padding: core.All(20), Background: core.RGB(0xffffff)}, Children: []core.Node{
			core.Scroll{
				Horizontal: true,
				Style:      core.Style{Width: core.Pt(300), Height: core.Pt(80), FlexShrink: core.NoShrink},
				Children: []core.Node{
					core.View{
						Selectable: true,
						Style:      core.Style{Width: core.Pt(2400), Height: core.Pt(60), FlexShrink: core.NoShrink, Padding: core.All(10)},
						Children: []core.Node{
							core.Text{Content: longLine, MaxLines: 1, Style: core.Style{FontSize: 16, LineHeight: 24}},
						},
					},
				},
			},
		}}
	}
	w := startTestWindow(t, app, Options{Title: title, Width: 360, Height: 140})
	waitForTitle(t, w, title+"|ready")
	waitSurfaceMapped(t, w)

	var sc, textView *view
	var bounds driver.Bounds
	var anchor, edge driver.Point
	var initialChars int
	w.onLoop(t, func() {
		for _, v := range w.views {
			if v == nil {
				continue
			}
			if v.kind == driver.KindScroll && sc == nil {
				sc = v
				bounds, _ = w.surfaceBounds(v)
			}
			if v.kind == driver.KindText && textView == nil {
				textView = v
			}
		}
		if sc == nil || textView == nil {
			t.Error("horizontal scroll view or text not mounted")
			return
		}
		w.scrollTo(sc, driver.Point{X: 200})
		tb, _ := w.surfaceBounds(textView)
		anchor = driver.Point{X: bounds.Origin.X + 40, Y: tb.Origin.Y + tb.Size.Height/2}
		edge = driver.Point{X: bounds.Origin.X + bounds.Size.Width + 12, Y: anchor.Y}
		w.pointerDown(anchor, 1, 0, 0, 1)
		dragUpdateCallback(0, float64(edge.X-anchor.X), 0, w.handle)
		initialChars = len(w.selecting.Model.Text(w.selecting))
		if initialChars == 0 {
			t.Errorf("initial horizontal drag selected 0 chars (anchor=%v edge=%v textBounds=%v)", anchor, edge, tb)
		}
	})
	if t.Failed() {
		return
	}
	var movedX driver.Points
	var chars int
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(40 * time.Millisecond)
		w.onLoop(t, func() {
			movedX = sc.offset.X
			chars = len(w.selecting.Model.Text(w.selecting))
		})
		if movedX > 240 && chars > initialChars {
			break
		}
	}
	if movedX <= 240 || chars <= initialChars {
		t.Fatalf("horizontal edge drag did not autoscroll and extend: offset.X 200 -> %g, chars %d -> %d", movedX, initialChars, chars)
	}
	// Move back inside to stop immediately, then drag past the left edge to scroll left.
	var restingX driver.Points
	w.onLoop(t, func() {
		middle := driver.Point{X: bounds.Origin.X + bounds.Size.Width/2, Y: anchor.Y}
		dragUpdateCallback(0, float64(middle.X-anchor.X), 0, w.handle)
		restingX = sc.offset.X
		if w.selectionAutoScroll == nil || w.selectionAutoScroll.ticking {
			t.Error("interior pointer did not stop horizontal autoscroll immediately")
		}
		leftEdge := driver.Point{X: bounds.Origin.X - 12, Y: anchor.Y}
		edge = leftEdge
		dragUpdateCallback(0, float64(leftEdge.X-anchor.X), 0, w.handle)
	})
	if t.Failed() {
		return
	}
	var leftMovedX driver.Points
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(40 * time.Millisecond)
		w.onLoop(t, func() {
			leftMovedX = sc.offset.X
		})
		if leftMovedX < restingX-20 {
			break
		}
	}
	if leftMovedX >= restingX-20 {
		t.Fatalf("left horizontal edge drag did not scroll back left: offset.X %g -> %g", restingX, leftMovedX)
	}
	w.onLoop(t, func() {
		dragEndCallback(0, float64(edge.X-anchor.X), 0, w.handle)
		w.pointerUp(edge)
	})
}

func waitSurfaceMapped(t *testing.T, w *window) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var ready bool
		w.onLoop(t, func() {
			ready = gtkWidgetGetMapped(w.surface) != 0 && gtkWidgetGetFrameClock(w.surface) != 0
		})
		if ready {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("GTK surface did not map with a frame clock")
}
