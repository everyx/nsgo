//go:build linux && !android

package linux

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestScrollIndicatorUsesOverlayGeometry checks the indicator's shared
// overlay geometry (2pt end margin, 32pt minimum) rather than the old bar
// thumb geometry (no margin, 24pt minimum) (#6354).
func TestScrollIndicatorUsesOverlayGeometry(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	title := "nsgo-scroll-indicator-geometry"
	app := func(cx *core.Scope) core.Node {
		cx.SetTitle(title)
		return core.View{Style: core.Style{Width: core.Pt(200), Height: core.Pt(200), Background: driver.RGB(0xffffff)}, Children: []core.Node{
			core.Scroll{TestID: "scroll", Style: core.Style{Width: core.Pt(200), Height: core.Pt(200), Background: driver.RGB(0xffffff)},
				Children: []core.Node{
					core.View{Style: core.Style{Width: core.Pt(200), Height: core.Pt(10000), FlexShrink: core.NoShrink, Background: driver.RGB(0xffffff)}},
				}},
		}}
	}
	w := startTestWindow(t, app, Options{Title: title, Width: 200, Height: 200, TitleBar: driver.TitleBarHidden})
	waitForTitle(t, w, title)
	waitSurfaceMapped(t, w)
	sv := waitScrollMounted(t, w, "scroll", 1, false)
	waitPixels(t, w, "white window surface", func(p pixels) bool {
		px := p.at(10, 10)
		return p.width == 200 && px[0] == 0xff && px[1] == 0xff && px[2] == 0xff
	})
	w.onLoop(t, func() {
		w.hoverBars(driver.Point{X: 100, Y: 100})
		if w.showsBar(sv) {
			t.Error("hovering the content showed the scroll indicator")
		}
		w.hoverBars(driver.Point{X: 194, Y: 100})
		if !w.showsBar(sv) {
			t.Fatal("hovering the edge track did not show the scroll indicator")
		}
		sv.barShown = time.Now().Add(time.Hour) // keep it visible while reading pixels
	})
	deadline := time.Now().Add(2 * time.Second)
	for {
		p := w.surfacePixels(t)
		top := p.at(194, 0)
		mid := p.at(194, 30)
		white := func(px []byte) bool { return px[0] == 0xff && px[1] == 0xff && px[2] == 0xff }
		dark := func(px []byte) bool { return px[0] < 0xf0 && px[1] < 0xf0 && px[2] < 0xf0 }
		if white(top) && dark(mid) {
			w.onLoop(t, func() { sv.barTicking = false })
			for deadline := time.Now().Add(time.Second); ; time.Sleep(5 * time.Millisecond) {
				var ticking bool
				w.onLoop(t, func() { ticking = w.ticking })
				if !ticking {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("animation clock did not stop")
				}
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("indicator pixels size=%dx%d top=%v mid=%v, want white 2pt end margin and a 32pt-minimum dark thumb", p.width, p.height, top, mid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestScrollIndicatorFadesAfterHold checks that the overlay indicator holds
// at full opacity for IndicatorHold after it shows, then fades out over
// IndicatorFade on the frame clock (#6354).
func TestScrollIndicatorFadesAfterHold(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	title := "nsgo-scroll-indicator-fade"
	app := func(cx *core.Scope) core.Node {
		cx.SetTitle(title)
		return core.View{Style: core.Style{Width: core.Pt(200), Height: core.Pt(200), Background: driver.RGB(0xffffff)}, Children: []core.Node{
			core.Scroll{TestID: "scroll", Style: core.Style{Width: core.Pt(200), Height: core.Pt(200), Background: driver.RGB(0xffffff)},
				Children: []core.Node{
					core.View{Style: core.Style{Width: core.Pt(200), Height: core.Pt(1000), FlexShrink: core.NoShrink, Background: driver.RGB(0xffffff)}},
				}},
		}}
	}
	w := startTestWindow(t, app, Options{Title: title, Width: 200, Height: 200, TitleBar: driver.TitleBarHidden})
	waitForTitle(t, w, title)
	waitSurfaceMapped(t, w)
	sv := waitScrollMounted(t, w, "scroll", 1, false)
	waitPixels(t, w, "white window surface", func(p pixels) bool {
		px := p.at(10, 10)
		return p.width == 200 && px[0] == 0xff && px[1] == 0xff && px[2] == 0xff
	})
	w.onLoop(t, func() { w.hoverBars(driver.Point{X: 194, Y: 100}) })
	darkAt := func() bool {
		p := w.surfacePixels(t)
		if p.width == 0 {
			return false
		}
		px := p.at(194, 20)
		return px[3] > 0 && px[0] < 0xf0 && px[1] < 0xf0 && px[2] < 0xf0
	}
	deadline := time.Now().Add(5 * time.Second)
	for !darkAt() {
		if time.Now().After(deadline) {
			var shows bool
			var alpha float32
			var ticking bool
			w.onLoop(t, func() { shows, alpha, ticking = w.showsBar(sv), sv.barAlpha, sv.barTicking })
			px := w.surfacePixels(t).at(194, 20)
			t.Fatalf("indicator did not appear after moving on its edge track: shows=%v alpha=%v ticking=%v px=%v", shows, alpha, ticking, px)
		}
		time.Sleep(20 * time.Millisecond)
	}
	// Still at full opacity in the hold window, then gone after hold + fade.
	time.Sleep(200 * time.Millisecond)
	if !darkAt() {
		t.Fatal("indicator faded before IndicatorHold elapsed")
	}
	deadline = time.Now().Add(3 * time.Second)
	for {
		var shows bool
		w.onLoop(t, func() { shows = w.showsBar(sv) })
		if !shows && !darkAt() {
			return
		}
		if time.Now().After(deadline) {
			var alpha float32
			var ticking bool
			w.onLoop(t, func() { alpha, ticking = sv.barAlpha, sv.barTicking })
			px := w.surfacePixels(t).at(194, 20)
			t.Fatalf("indicator did not fade after IndicatorHold+IndicatorFade: shows=%v alpha=%v ticking=%v px=%v", shows, alpha, ticking, px)
		}
		time.Sleep(30 * time.Millisecond)
	}
}
