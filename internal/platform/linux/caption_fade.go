package linux

import (
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// captionTransitionDuration is how long a caption button takes to fade
// between states: ui's quick transition duration (ui/style.go), kept local
// because a backend cannot import ui and GTK exposes no numeric transition
// duration (reduced motion still comes from the system, via motionReduced).
const captionTransitionDuration = 120 * time.Millisecond

// captionFade is one caption button's shown-color journey between states.
type captionFade struct {
	// seen is false until the button has been shown once: a first sight
	// snaps to its target instead of fading from the zero color, which a
	// legitimate target (a disabled or system-style rest background) can
	// equal, so only seen distinguishes unseen from seen-at-zero.
	seen         bool
	fromBg, toBg driver.Color
	fromFg, toFg driver.Color
	start        time.Time
	active       bool
}

// captionFadeShown returns the colors f shows at now.
func captionFadeShown(f captionFade, now time.Time, reduce bool) (driver.Color, driver.Color) {
	if !f.active || reduce {
		return f.toBg, f.toFg
	}
	elapsed := now.Sub(f.start)
	if elapsed >= captionTransitionDuration {
		return f.toBg, f.toFg
	}
	if elapsed <= 0 {
		return f.fromBg, f.fromFg
	}
	p := float32(driver.EaseOut.At(float64(elapsed) / float64(captionTransitionDuration)))
	return driver.MixColors(f.fromBg, f.toBg, p, driver.ColorSpaceSRGB),
		driver.MixColors(f.fromFg, f.toFg, p, driver.ColorSpaceSRGB)
}

// captionFadeSnap aims straight at (toBg, toFg) with no journey: a change
// of look (palette, active state, placement, constraints) is not a state
// change to fade between, and while the look settles at startup its colors
// can pass through values no state has, which a fade would keep showing
// until the look stops moving.
func captionFadeSnap(toBg, toFg driver.Color, now time.Time) captionFade {
	return captionFade{seen: true, fromBg: toBg, toBg: toBg, fromFg: toFg, toFg: toFg, start: now}
}

// captionFadeRetarget aims f at (toBg, toFg) from what it shows at now.
func captionFadeRetarget(f captionFade, toBg, toFg driver.Color, now time.Time, reduce bool) captionFade {
	if !f.seen {
		return captionFadeSnap(toBg, toFg, now)
	}
	if f.active && f.toBg == toBg && f.toFg == toFg {
		return f
	}
	fromBg, fromFg := captionFadeShown(f, now, reduce)
	return captionFade{
		seen:   true,
		fromBg: fromBg, toBg: toBg,
		fromFg: fromFg, toFg: toFg,
		start:  now,
		active: !reduce && (fromBg != toBg || fromFg != toFg),
	}
}
