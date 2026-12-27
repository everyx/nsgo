//go:build linux && !android

package linux

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/scrollbar"
)

func TestScrollIndicatorColor(t *testing.T) {
	if got, want := scrollIndicatorColor(false, 1), driver.RGBA(0x000000, 0.45); got != want {
		t.Errorf("light indicator color = %#x, want %#x", got, want)
	}
	if got, want := scrollIndicatorColor(true, 1), driver.RGBA(0xffffff, 0.55); got != want {
		t.Errorf("dark indicator color = %#x, want %#x", got, want)
	}
	if got, want := scrollIndicatorColor(false, 0.5), driver.RGBA(0x000000, 0.45*0.5); got != want {
		t.Errorf("faded indicator color = %#x, want %#x", got, want)
	}
}

func TestScrollIndicatorHoldFadeAndDrag(t *testing.T) {
	w := &window{}
	v := &view{kind: driver.KindScroll, frame: driver.Bounds{Size: driver.Size{Width: 200, Height: 200}}, size: driver.Size{Width: 200, Height: 1000}}
	w.showBar(v)
	if !w.showsBar(v) || v.barAlpha != 1 || !v.barTicking {
		t.Fatalf("showBar: showsBar=%v alpha=%v ticking=%v, want true, 1, true", w.showsBar(v), v.barAlpha, v.barTicking)
	}
	base := time.Now()
	v.barShown = base
	if keep := w.step(v, base.Add(scrollbar.IndicatorHold/2), false); !keep || v.barAlpha != 1 {
		t.Fatalf("during hold: keep=%v alpha=%v, want true, 1", keep, v.barAlpha)
	}
	if keep := w.step(v, base.Add(scrollbar.IndicatorHold+scrollbar.IndicatorFade/2), false); !keep {
		t.Fatalf("mid-fade keep=%v, want true", keep)
	}
	if a := v.barAlpha; a <= 0 || a >= 1 {
		t.Fatalf("mid-fade alpha=%v, want between 0 and 1", a)
	}
	if keep := w.step(v, base.Add(scrollbar.IndicatorHold+scrollbar.IndicatorFade), false); keep || v.barTicking || w.showsBar(v) {
		t.Fatalf("at fade end: keep=%v ticking=%v showsBar=%v, want false, false, false", keep, v.barTicking, w.showsBar(v))
	}

	// A held thumb stays visible past the hold and fade.
	w.showBar(v)
	v.barShown = base
	w.barDrag = &barDrag{v: v}
	if keep := w.step(v, base.Add(10*time.Second), false); !keep || v.barAlpha != 1 || !v.barTicking {
		t.Fatalf("dragged thumb: keep=%v alpha=%v ticking=%v, want true, 1, true", keep, v.barAlpha, v.barTicking)
	}
	w.barDrag = nil
	base = v.barShown
	w.step(v, base.Add(scrollbar.IndicatorHold+scrollbar.IndicatorFade), false)
	if w.showsBar(v) {
		t.Fatal("released thumb did not fade after the hold")
	}
}

func TestPressFadedIndicatorLeavesPressToContent(t *testing.T) {
	w := &window{root: 1}
	baseStyle := driver.DefaultViewStyle
	root := &view{id: 1, kind: driver.KindView, frame: driver.Bounds{Size: driver.Size{Width: 200, Height: 200}}, style: &baseStyle, win: w}
	scroll := &view{id: 2, kind: driver.KindScroll, parent: root, frame: driver.Bounds{Size: driver.Size{Width: 200, Height: 200}},
		size: driver.Size{Width: 200, Height: 1000}, scroll: &driver.ScrollConfig{}, style: &baseStyle, win: w}
	root.children = []*view{scroll}
	w.views = []*view{nil, root, scroll}
	if w.pressBar(driver.Point{X: 194, Y: 15}) {
		t.Fatal("a faded indicator took the press")
	}
	scroll.barAlpha = 1
	if !w.pressBar(driver.Point{X: 194, Y: 15}) {
		t.Fatal("a shown indicator did not take the press")
	}
	if w.barDrag == nil || w.barDrag.v != scroll {
		t.Fatalf("pressBar drag = %+v, want scroll", w.barDrag)
	}
	w.barDrag = nil
}

func TestProgrammaticScrollDoesNotShowIndicator(t *testing.T) {
	w := &window{animator: driver.NewAnimator(nil)}
	v := &view{kind: driver.KindScroll, frame: driver.Bounds{Size: driver.Size{Width: 200, Height: 200}}, size: driver.Size{Width: 200, Height: 1000}}
	w.moveOffset(v, driver.Point{Y: 40})
	if w.showsBar(v) || v.barAlpha != 0 || v.barTicking {
		t.Fatalf("programmatic moveOffset showed indicator: shows=%v alpha=%v ticking=%v", w.showsBar(v), v.barAlpha, v.barTicking)
	}
}
