//go:build linux && !android

package linux

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/caption"
)

func captionChannels(c driver.Color) [4]int {
	v := uint32(c)
	return [4]int{int(v >> 24 & 0xff), int(v >> 16 & 0xff), int(v >> 8 & 0xff), int(v & 0xff)}
}

func captionCloseTo(t *testing.T, what string, got, want driver.Color) {
	t.Helper()
	g, w := captionChannels(got), captionChannels(want)
	for i := range g {
		d := g[i] - w[i]
		if d < -1 || d > 1 {
			t.Errorf("%s = %#08x %v, want %#08x %v (±1 per channel)", what, uint32(got), g, uint32(want), w)
			return
		}
	}
}

func captionEasedMix(from, to driver.Color, elapsed time.Duration) driver.Color {
	return driver.MixColors(from, to, float32(driver.EaseOut.At(float64(elapsed)/float64(captionTransitionDuration))), driver.ColorSpaceSRGB)
}

// captionFadeLook is a hand-built look needing no GTK calls.
func captionFadeLook() captionLook {
	return captionLook{
		palette:   resolveCaptionPalette(false, nil, nil),
		placement: caption.DefaultPlacement(),
	}
}

// captionFadeWindow is a window needing no GTK calls: its look is passed in,
// its clock is already ticking (or not, per ticking), and redraws only count
// through the gtkWidgetQueueDraw stub the caller installs.
func captionFadeWindow(envReduce bool, pin func(driver.Environment) driver.Environment, ticking bool) *window {
	w := &window{
		win:      1,
		kind:     driver.SurfaceWindow,
		surface:  0x100,
		ticking:  ticking,
		animator: driver.NewAnimator(nil),
		env:      driver.Environment{ReduceMotion: envReduce},
		envPin:   pin,
		chrome:   chrome{titleBar: driver.TitleBarHidden},
	}
	return w
}

func captionPin(pinned *bool) func(driver.Environment) driver.Environment {
	if pinned == nil {
		return nil
	}
	return func(env driver.Environment) driver.Environment {
		env.ReduceMotion = *pinned
		return env
	}
}

func countCaptionDraws(t *testing.T) *int {
	t.Helper()
	old := gtkWidgetQueueDraw
	draws := new(int)
	gtkWidgetQueueDraw = func(uintptr) { *draws++ }
	t.Cleanup(func() { gtkWidgetQueueDraw = old })
	return draws
}

func TestCaptionFadeExactMidpoint(t *testing.T) {
	p := resolveCaptionPalette(false, nil, nil)
	rest := p.background(driver.WindowControlsDefault, false, false, true, false)
	hover := p.background(driver.WindowControlsDefault, true, false, true, false)
	t0 := time.Unix(1_700_000_000, 0)
	half := t0.Add(captionTransitionDuration / 2)

	// Background-only: rest to hover at half duration follows EaseOut, not linear.
	f := captionFadeRetarget(captionFade{seen: true, fromBg: rest, toBg: rest, fromFg: p.fg, toFg: p.fg}, hover, p.fg, t0, false)
	gotBg, _ := captionFadeShown(f, half, false)
	captionCloseTo(t, "bg midpoint", gotBg, captionEasedMix(rest, hover, captionTransitionDuration/2))
	linearA := (captionChannels(rest)[3] + captionChannels(hover)[3]) / 2
	if d := captionChannels(gotBg)[3] - linearA; d < 3 {
		t.Errorf("bg midpoint alpha %#x, linear would be %#x: EaseOut shape not distinguished", captionChannels(gotBg)[3], linearA)
	}

	// Foreground hue change keeps its channels (no greying through zero).
	fromFg, toFg := driver.Color(0x81a1c1ff), driver.Color(0xd8dee9ff)
	f = captionFadeRetarget(captionFade{seen: true, fromBg: rest, toBg: rest, fromFg: fromFg, toFg: fromFg}, rest, toFg, t0, false)
	_, gotFg := captionFadeShown(f, half, false)
	captionCloseTo(t, "fg midpoint", gotFg, captionEasedMix(fromFg, toFg, captionTransitionDuration/2))
	fCh := captionChannels(gotFg)
	for i, ch := range fCh[:3] {
		if ch == 0 {
			t.Errorf("fg midpoint channel %d went grey (0): %#08x", i, uint32(gotFg))
		}
	}

	// A zero-alpha end takes the other end's RGB, so nothing sweeps through grey.
	f = captionFadeRetarget(captionFade{seen: true, fromBg: 0, toBg: 0, fromFg: p.fg, toFg: p.fg}, hover, p.fg, t0, false)
	gotBg, _ = captionFadeShown(f, half, false)
	captionCloseTo(t, "zero-alpha midpoint", gotBg, captionEasedMix(0, hover, captionTransitionDuration/2))
	gCh, wCh := captionChannels(gotBg), captionChannels(hover)
	for i := range 3 {
		if d := gCh[i] - wCh[i]; d < -1 || d > 1 {
			t.Errorf("zero-alpha midpoint RGB %v, want hover's %v", gCh[:3], wCh[:3])
		}
	}
}

func TestCaptionFadeFirstSightSnaps(t *testing.T) {
	p := resolveCaptionPalette(false, nil, nil)
	restBg := p.background(driver.WindowControlsDefault, false, false, true, false)
	hoverBg := p.background(driver.WindowControlsDefault, true, false, true, false)
	systemBg := p.background(driver.WindowControlsSystem, false, false, true, false)
	if systemBg != 0 {
		t.Fatalf("system rest bg = %#08x, want the legitimate zero target", uint32(systemBg))
	}
	t0 := time.Unix(1_700_000_000, 0)

	for _, target := range []driver.Color{restBg, systemBg} {
		f := captionFadeRetarget(captionFade{}, target, p.fg, t0, false)
		if !f.seen || f.active {
			t.Errorf("first sight of %#08x: seen=%v active=%v, want seen and snapped", uint32(target), f.seen, f.active)
		}
		if bg, fg := captionFadeShown(f, t0, false); bg != target || fg != p.fg {
			t.Errorf("first sight shown = (%#08x, %#08x), want immediate target (%#08x, %#08x)", uint32(bg), uint32(fg), uint32(target), uint32(p.fg))
		}
	}

	f := captionFadeRetarget(captionFade{}, restBg, p.fg, t0, false)
	f = captionFadeRetarget(f, hoverBg, p.fg, t0, false)
	if !f.active {
		t.Fatal("hover after first sight did not start a fade")
	}
	gotBg, _ := captionFadeShown(f, t0.Add(captionTransitionDuration/2), false)
	captionCloseTo(t, "hover midpoint after first sight", gotBg, captionEasedMix(restBg, hoverBg, captionTransitionDuration/2))
}

func TestCaptionFadeRetargetComposition(t *testing.T) {
	p := resolveCaptionPalette(false, nil, nil)
	rest := p.background(driver.WindowControlsDefault, false, false, true, false)
	hover := p.background(driver.WindowControlsDefault, true, false, true, false)
	pressed := p.background(driver.WindowControlsDefault, true, true, true, false)
	t0 := time.Unix(1_700_000_000, 0)
	half := captionTransitionDuration / 2

	f := captionFadeRetarget(captionFade{}, rest, p.fg, t0, false)
	f = captionFadeRetarget(f, hover, p.fg, t0, false)
	midBg, _ := captionFadeShown(f, t0.Add(half), false)
	captionCloseTo(t, "hover midpoint", midBg, captionEasedMix(rest, hover, half))

	// Press mid-fade: the new fade starts from exactly what showed then.
	f = captionFadeRetarget(f, pressed, p.fg, t0.Add(half), false)
	if f.fromBg != midBg {
		t.Errorf("pressed fade from = %#08x, want the shown hover midpoint %#08x", uint32(f.fromBg), uint32(midBg))
	}
	gotBg, _ := captionFadeShown(f, t0.Add(half).Add(half), false)
	captionCloseTo(t, "pressed midpoint", gotBg, captionEasedMix(midBg, pressed, half))
	if gotBg, _ := captionFadeShown(f, t0.Add(half).Add(captionTransitionDuration), false); gotBg != pressed {
		t.Errorf("pressed settled = %#08x, want %#08x", uint32(gotBg), uint32(pressed))
	}

	// Drag out to rest, then re-enter hover: each leg starts from what showed.
	f = captionFadeRetarget(f, rest, p.fg, t0.Add(half).Add(captionTransitionDuration), false)
	if gotBg, _ := captionFadeShown(f, t0.Add(half).Add(2*captionTransitionDuration), false); gotBg != rest {
		t.Errorf("drag-out settled = %#08x, want rest %#08x", uint32(gotBg), uint32(rest))
	}
	f = captionFadeRetarget(f, hover, p.fg, t0.Add(half).Add(2*captionTransitionDuration), false)
	gotBg, _ = captionFadeShown(f, t0.Add(half).Add(2*captionTransitionDuration).Add(half), false)
	captionCloseTo(t, "re-entered hover midpoint", gotBg, captionEasedMix(rest, hover, half))
}

func TestCaptionFadeReducedMotion(t *testing.T) {
	look := captionFadeLook()
	restBg := look.palette.background(driver.WindowControlsDefault, false, false, true, false)
	hoverBg := look.palette.background(driver.WindowControlsDefault, true, false, true, false)
	t0 := time.Unix(1_700_000_000, 0)
	tru, fls := true, false

	cases := []struct {
		name       string
		envReduce  bool
		pin        *bool
		wantActive bool
	}{
		{"pin true", false, &tru, false},
		{"pin true over env true", true, &tru, false},
		{"pin false over env true", true, &fls, true},
		{"no pin env true", true, nil, false},
		{"no pin env false", false, nil, true},
	}
	for _, tc := range cases {
		w := captionFadeWindow(tc.envReduce, captionPin(tc.pin), true)
		w.shownCaptionColors(caption.Close, look, t0) // first sight: rest, seen
		w.caption.hover = caption.Close
		w.kickCaptionFade(t0, look)
		f := w.caption.fades[caption.Close]
		if f.active != tc.wantActive {
			t.Errorf("%s: active=%v, want %v", tc.name, f.active, tc.wantActive)
		}
		if tc.wantActive {
			if bg, _ := captionFadeShown(f, t0, false); bg != restBg {
				t.Errorf("%s: fade starts at %#08x, want rest %#08x", tc.name, uint32(bg), uint32(restBg))
			}
		} else if bg, _ := w.shownCaptionColors(caption.Close, look, t0); bg != hoverBg {
			t.Errorf("%s: shown bg = %#08x, want immediate hover %#08x", tc.name, uint32(bg), uint32(hoverBg))
		}
	}
}

func TestCaptionFadeWiring(t *testing.T) {
	draws := countCaptionDraws(t)
	look := captionFadeLook()
	w := captionFadeWindow(false, nil, true)
	t0 := time.Unix(1_700_000_000, 0)
	half := captionTransitionDuration / 2

	restBg, _ := w.shownCaptionColors(caption.Close, look, t0)
	hoverBg := look.palette.background(driver.WindowControlsDefault, true, false, true, false)
	pressedBg := look.palette.background(driver.WindowControlsDefault, true, true, true, false)
	if restBg != look.palette.background(driver.WindowControlsDefault, false, false, true, false) {
		t.Fatalf("first sight rest = %#08x", uint32(restBg))
	}

	w.caption.hover = caption.Close // field write, as a kick site would leave it
	w.kickCaptionFade(t0, look)
	f := w.caption.fades[caption.Close]
	if !f.active {
		t.Fatal("kick to hover did not activate the close fade")
	}
	if *draws != 0 {
		t.Fatalf("kick drew %d times, want no redraw of its own", *draws)
	}

	if !w.stepCaption(t0.Add(half)) {
		t.Fatal("stepCaption at midpoint reported settled")
	}
	if *draws != 1 {
		t.Errorf("midpoint step drew %d times, want 1", *draws)
	}
	if bg, _ := w.shownCaptionColors(caption.Close, look, t0.Add(half)); bg != captionEasedMix(restBg, hoverBg, half) {
		// ±1 per channel is the contract; exact equality holds for these values.
		captionCloseTo(t, "wiring midpoint", bg, captionEasedMix(restBg, hoverBg, half))
	}

	// Re-kick at the same target mid-fade keeps the original start (m1).
	w.kickCaptionFade(t0.Add(half), look)
	if start := w.caption.fades[caption.Close].start; !start.Equal(t0) {
		t.Errorf("re-kick restarted the fade at %v, want %v", start, t0)
	}

	if w.stepCaption(t0.Add(captionTransitionDuration)) {
		t.Error("stepCaption at settle reported still running")
	}
	if *draws != 2 {
		t.Errorf("settle step drew %d times total, want 2 (settle tick included)", *draws)
	}
	if w.caption.fades[caption.Close].active {
		t.Error("fade still active after settle step")
	}
	if bg, _ := w.shownCaptionColors(caption.Close, look, t0.Add(captionTransitionDuration)); bg != hoverBg {
		t.Errorf("settled shown bg = %#08x, want hover %#08x", uint32(bg), uint32(hoverBg))
	}
	if w.stepCaption(t0.Add(captionTransitionDuration + time.Second)) {
		t.Error("idle stepCaption reported running")
	}
	if *draws != 2 {
		t.Errorf("idle step drew again: %d total, want 2", *draws)
	}

	// Pressed (mouse click) fades the same way, from hover to pressed.
	w.caption.pressed = caption.Close
	w.kickCaptionFade(t0.Add(200*time.Millisecond), look)
	if !w.caption.fades[caption.Close].active {
		t.Fatal("kick to pressed did not activate the close fade")
	}
	if !w.stepCaption(t0.Add(200 * time.Millisecond).Add(half)) {
		t.Fatal("pressed midpoint step reported settled")
	}
	captionCloseTo(t, "pressed midpoint", mustShownBg(w, look, t0.Add(200*time.Millisecond).Add(half)), captionEasedMix(hoverBg, pressedBg, half))
	if w.stepCaption(t0.Add(200 * time.Millisecond).Add(captionTransitionDuration)) {
		t.Error("pressed step at settle reported still running")
	}
	if bg, _ := w.shownCaptionColors(caption.Close, look, t0.Add(200*time.Millisecond).Add(captionTransitionDuration)); bg != pressedBg {
		t.Errorf("pressed settled bg = %#08x, want %#08x", uint32(bg), uint32(pressedBg))
	}

	// Release back to hover, then away: fades run to each target.
	w.caption.pressed = caption.None
	w.kickCaptionFade(t0.Add(500*time.Millisecond), look)
	if bg := settleCaption(t, w, look, t0.Add(500*time.Millisecond)); bg != hoverBg {
		t.Errorf("released-to-hover settled = %#08x, want %#08x", uint32(bg), uint32(hoverBg))
	}
	w.caption.hover = caption.None
	w.kickCaptionFade(t0.Add(800*time.Millisecond), look)
	if bg := settleCaption(t, w, look, t0.Add(800*time.Millisecond)); bg != restBg {
		t.Errorf("hover-out settled = %#08x, want rest %#08x", uint32(bg), uint32(restBg))
	}
}

func mustShownBg(w *window, look captionLook, now time.Time) driver.Color {
	bg, _ := w.shownCaptionColors(caption.Close, look, now)
	return bg
}

func settleCaption(t *testing.T, w *window, look captionLook, start time.Time) driver.Color {
	t.Helper()
	w.stepCaption(start.Add(captionTransitionDuration))
	return mustShownBg(w, look, start.Add(captionTransitionDuration))
}

func TestCaptionFadeReducedMotionRevokedMidFade(t *testing.T) {
	draws := countCaptionDraws(t)
	look := captionFadeLook()
	pinned := false
	w := captionFadeWindow(false, captionPin(&pinned), true)
	t0 := time.Unix(1_700_000_000, 0)

	w.shownCaptionColors(caption.Close, look, t0)
	w.caption.hover = caption.Close
	w.kickCaptionFade(t0, look)
	if !w.caption.fades[caption.Close].active {
		t.Fatal("fade did not activate before revoke")
	}
	pinned = true
	if w.stepCaption(t0.Add(captionTransitionDuration / 2)) {
		t.Error("revoked stepCaption reported running")
	}
	if w.caption.fades[caption.Close].active {
		t.Error("fade still active after reduced-motion revoke")
	}
	if *draws != 1 {
		t.Errorf("revoke step drew %d times, want exactly 1", *draws)
	}
	hoverBg := look.palette.background(driver.WindowControlsDefault, true, false, true, false)
	if bg, _ := w.shownCaptionColors(caption.Close, look, t0.Add(captionTransitionDuration/2)); bg != hoverBg {
		t.Errorf("after revoke shown bg = %#08x, want target %#08x at once", uint32(bg), uint32(hoverBg))
	}
}

func TestCaptionFadeFirstSightDoesNotStartClock(t *testing.T) {
	look := captionFadeLook()
	w := captionFadeWindow(false, nil, false)
	t0 := time.Unix(1_700_000_000, 0)

	w.shownCaptionColors(caption.Close, look, t0)
	w.shownCaptionColors(caption.Close, look, t0.Add(time.Second))
	if w.ticking {
		t.Error("first-sight shownCaptionColors started the clock")
	}
	if !w.caption.fades[caption.Close].seen || w.caption.fades[caption.Close].active {
		t.Errorf("first sight fade = %+v, want seen and inactive", w.caption.fades[caption.Close])
	}

	// A target that moved while no fade was running is a change of look the
	// snapshot is first to see (a palette that settled after the window was
	// created, say): it snaps instead of fading, and starts no clock.
	// Hover changes proper arrive through the pointer paths' kick, which
	// TestCaptionFadeWiring covers, so the snapshot needs no fade of its own.
	w.tasks = []func(){func() {}}
	queued := len(w.tasks)
	w.caption.hover = caption.Close
	if bg, _ := w.shownCaptionColors(caption.Close, look, t0.Add(2*time.Second)); bg != look.palette.background(driver.WindowControlsDefault, true, false, true, false) {
		t.Errorf("settled snapshot after a look change showed %#08x, want the new target at once", uint32(bg))
	}
	if w.ticking {
		t.Error("shownCaptionColors started the clock directly")
	}
	if len(w.tasks) != queued {
		t.Errorf("settled snapshot queued %d tasks, want %d (no post of startClock)", len(w.tasks), queued)
	}
	if !w.caption.fades[caption.Close].seen || w.caption.fades[caption.Close].active {
		t.Errorf("settled snapshot fade = %+v, want seen and snapped", w.caption.fades[caption.Close])
	}
}

// TestCaptionFadeLookChangeSnapsAtSnapshot is the startup regression: the
// buttons are first seen in the palette the window was created with, then
// the look settles to the desktop's (a CSS provider installed, the window
// activated). The snapshot that first sees the new look must show it at
// once, at full strength, not fade to it from the settling colors.
func TestCaptionFadeLookChangeSnapsAtSnapshot(t *testing.T) {
	look := captionFadeLook()
	settledLook := look
	settledLook.palette = captionPalette{
		fg:         driver.Color(0x000000ff),
		inactiveFg: driver.Color(0x000000ff),
		disabledFg: driver.Color(0x00000666),
	}
	w := captionFadeWindow(false, nil, true)
	t0 := time.Unix(1_700_000_000, 0)

	w.shownCaptionColors(caption.Close, look, t0)
	if !w.caption.fades[caption.Close].seen || w.caption.fades[caption.Close].active {
		t.Fatalf("first sight fade = %+v, want seen and snapped", w.caption.fades[caption.Close])
	}

	// The look settles: the very next snapshot shows the settled target.
	wantBg, wantFg := w.captionTarget(caption.Close, settledLook)
	gotBg, gotFg := w.shownCaptionColors(caption.Close, settledLook, t0.Add(10*time.Millisecond))
	if gotBg != wantBg || gotFg != wantFg {
		t.Errorf("settled snapshot showed (%#08x, %#08x), want (%#08x, %#08x) at once", uint32(gotBg), uint32(gotFg), uint32(wantBg), uint32(wantFg))
	}
	if w.caption.fades[caption.Close].active {
		t.Error("look change at a settled snapshot started a fade")
	}
	// And it stays: a later snapshot at the same settled look is unchanged.
	if bg, fg := w.shownCaptionColors(caption.Close, settledLook, t0.Add(time.Second)); bg != wantBg || fg != wantFg {
		t.Errorf("later settled snapshot showed (%#08x, %#08x), want (%#08x, %#08x)", uint32(bg), uint32(fg), uint32(wantBg), uint32(wantFg))
	}
}

// TestCaptionFadeSnapCaptionFade checks that a change of look snaps every
// placed button straight to its target in the new look, ending any hover
// fade in flight, while a hover kick still fades.
func TestCaptionFadeSnapCaptionFade(t *testing.T) {
	look := captionFadeLook()
	w := captionFadeWindow(false, nil, true)
	t0 := time.Unix(1_700_000_000, 0)

	// Unseen buttons snap to their target and count as seen.
	w.snapCaptionFade(t0, look)
	restBg, _ := w.captionTarget(caption.Close, look)
	if bg, _ := w.shownCaptionColors(caption.Close, look, t0); bg != restBg {
		t.Fatalf("snapped first sight showed %#08x, want rest %#08x", uint32(bg), uint32(restBg))
	}
	if !w.caption.fades[caption.Close].seen || w.caption.fades[caption.Close].active {
		t.Fatalf("snapped fade = %+v, want seen and inactive", w.caption.fades[caption.Close])
	}

	// Hover fades as before; a look change mid-fade snaps to the hover
	// target of the new look instead of riding the old fade out.
	w.caption.hover = caption.Close
	w.kickCaptionFade(t0, look)
	if !w.caption.fades[caption.Close].active {
		t.Fatal("hover kick did not fade")
	}
	settledLook := look
	settledLook.palette = captionPalette{fg: driver.Color(0x000000ff), inactiveFg: driver.Color(0x000000ff), disabledFg: driver.Color(0x00000666)}
	w.snapCaptionFade(t0.Add(captionTransitionDuration/2), settledLook)
	hoverBg, _ := w.captionTarget(caption.Close, settledLook)
	if bg, _ := w.shownCaptionColors(caption.Close, settledLook, t0.Add(captionTransitionDuration/2)); bg != hoverBg {
		t.Errorf("snap mid-fade showed %#08x, want new hover target %#08x", uint32(bg), uint32(hoverBg))
	}
	if w.caption.fades[caption.Close].active {
		t.Error("snap left the hover fade running")
	}
}

// TestCaptionFadeFollowCaptionLookPreservesHoverFade checks that an unchanged
// look (such as an unrelated updateEnvironment call while no button is pressed)
// leaves an active hover fade running, while a real look or placement change
// snaps the fades and redraws.
func TestCaptionFadeFollowCaptionLookPreservesHoverFade(t *testing.T) {
	draws := countCaptionDraws(t)
	look := captionFadeLook()
	w := captionFadeWindow(false, nil, true)
	w.caption.drawn = look
	t0 := time.Unix(1_700_000_000, 0)

	w.snapCaptionFade(t0, look)
	w.caption.hover = caption.Close
	w.kickCaptionFade(t0, look)
	if !w.caption.fades[caption.Close].active {
		t.Fatal("hover kick did not activate the close fade")
	}

	// Same look with pressed == None must not clear or snap the hover fade.
	w.applyCaptionLook(look, t0.Add(captionTransitionDuration/4))
	if !w.caption.fades[caption.Close].active {
		t.Fatal("unchanged applyCaptionLook snapped an active hover fade")
	}
	if *draws != 0 {
		t.Errorf("unchanged applyCaptionLook drew %d times, want 0", *draws)
	}

	// Removing the hovered button from placement clears hover, clears its fade
	// so no removed button remains active, and redraws.
	noClose := look
	noClose.placement = caption.ParsePlacement(":minimize,maximize")
	w.applyCaptionLook(noClose, t0.Add(captionTransitionDuration/2))
	if w.caption.hover != caption.None {
		t.Errorf("hover after removing close button = %v, want None", w.caption.hover)
	}
	if w.caption.fades[caption.Close].active || w.caption.fades[caption.Close].seen {
		t.Errorf("removed button fade = %+v, want cleared", w.caption.fades[caption.Close])
	}
	if *draws != 1 {
		t.Errorf("placement change drew %d times, want 1", *draws)
	}
}
