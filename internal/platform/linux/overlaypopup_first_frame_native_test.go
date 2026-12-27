//go:build linux && !android

package linux

import (
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestOverlayPopupFirstFrameHasNoWindowFlash opens an anchored overlay near
// the left edge of a 300x200 window, where its anchor-derived request starts
// outside the window. The window must not paint a clipped copy of it before
// the popup opens, and the popup must have its render node as soon as it
// exists so its first visible frame is not empty (#6338).
func TestOverlayPopupFirstFrameHasNoWindowFlash(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	var scope *core.Scope
	var open *core.Signal[bool]
	app := func(cx *core.Scope) core.Node {
		scope = cx
		open = core.NewSignal(cx, false)
		var anchor core.Ref
		return core.View{Style: core.Style{Width: core.Pt(300), Height: core.Pt(200), Background: driver.RGB(0xffffff)}, Children: []core.Node{
			core.View{Ref: &anchor, Style: core.Style{Position: core.Absolute, Left: core.Pt(8), Top: core.Pt(60), Width: core.Pt(100), Height: core.Pt(30), Background: driver.RGB(0xcccccc)}},
			core.Overlay{Anchor: &anchor, Placement: core.PlaceTop, TestID: "tip", StyleFunc: func() core.Style {
				if !open.Get() {
					return core.Style{Display: core.DisplayNone}
				}
				return core.Style{Width: core.Pt(240), Height: core.Pt(24), Background: driver.RGB(0x2244aa)}
			}},
		}}
	}
	w := startTestWindow(t, app, Options{Title: "nsgo-overlay-first-frame", Width: 300, Height: 200})
	var composited bool
	w.onLoop(t, func() { composited = popupsEnabled(w.surface) })
	if !composited {
		t.Skip("no compositor: overlays stay in the window")
	}
	time.Sleep(100 * time.Millisecond)

	var (
		mu      sync.Mutex
		on      bool
		records []struct {
			popups   int
			node     bool
			rootBlue int
		}
	)
	record := newCallback(func(clock, data uintptr) {
		mu.Lock()
		armed := on
		mu.Unlock()
		if !armed {
			return
		}
		p := w.drawnPixels()
		blue := 0
		for y := 0; y < p.height; y++ {
			for x := 0; x < p.width; x++ {
				if isColor(p.at(x, y), 0x2244aa) {
					blue++
				}
			}
		}
		r := struct {
			popups   int
			node     bool
			rootBlue int
		}{popups: len(w.overlayPopups), rootBlue: blue}
		if len(w.overlayPopups) > 0 {
			r.node = w.overlayPopups[0].node != 0
		}
		mu.Lock()
		if on {
			records = append(records, r)
		}
		mu.Unlock()
	})
	var clock uintptr
	var handler uint64
	w.onLoop(t, func() {
		clock = gtkWidgetGetFrameClock(w.surface)
		handler = gSignalConnect(clock, "after-paint", record, 0)
	})
	defer w.onLoop(t, func() { gSignalHandlerDisconnect(clock, handler) })

	mu.Lock()
	on = true
	mu.Unlock()
	scope.Post(func() { open.Set(true) })
	deadline := time.Now().Add(5 * time.Second)
	for {
		var settled bool
		w.onLoop(t, func() {
			if len(w.overlayPopups) == 1 {
				p := w.overlayPopups[0]
				settled = p.node != 0 && p.toldSet && p.v.frame.Origin.X == 0
			}
		})
		if settled {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the popup did not settle after the platform clamped its frame")
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	on = false
	seen := append([]struct {
		popups   int
		node     bool
		rootBlue int
	}(nil), records...)
	mu.Unlock()
	if len(seen) == 0 {
		t.Fatal("no frames recorded")
	}
	sawPopup := false
	for i, r := range seen {
		if r.rootBlue != 0 {
			t.Fatalf("frame %d painted the overlay inside the window (%d blue pixels) while popups=%d", i, r.rootBlue, r.popups)
		}
		if r.popups > 0 {
			sawPopup = true
			if !r.node {
				t.Fatalf("frame %d had an open popup with no render node", i)
			}
		}
	}
	if !sawPopup {
		t.Fatal("no popup frame was recorded")
	}
}
