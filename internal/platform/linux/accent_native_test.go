//go:build linux && !android

package linux

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestWindowAccentFollowsGNOME opens a window, changes GNOME's accent-color, and
// sees the window's environment follow without a restart.
func TestWindowAccentFollowsGNOME(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	bindGSettings()
	settings := gnomeInterfaceSettingsForWatch()
	if settings == 0 || gSettingsSetString == nil {
		t.Skip("no org.gnome.desktop.interface schema")
	}
	prevPtr := gSettingsGetString(settings, cstr("accent-color"))
	prev := goString(prevPtr)
	if prevPtr != 0 {
		gFree(prevPtr)
	}
	target, targetColor := "orange", driver.RGB(0xed5b00)
	if prev == target {
		target, targetColor = "teal", driver.RGB(0x2190a4)
	}
	// Register before startTestWindow so LIFO cleanup runs after the window has closed.
	t.Cleanup(func() {
		restored := make(chan struct{})
		restore := func() {
			defer close(restored)
			gSettingsSetString(settings, cstr("accent-color"), cstr(prev))
		}
		select {
		case testWindowCalls() <- restore:
		case <-time.After(10 * time.Second):
			t.Error("the GTK thread did not accept accent cleanup")
			return
		}
		select {
		case <-restored:
		case <-time.After(10 * time.Second):
			t.Error("the GTK thread did not finish accent cleanup")
		}
	})
	app := func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(360), Height: core.Pt(240), Background: driver.RGB(0xffffff)}}
	}
	w := startTestWindow(t, app, Options{Title: "nsgo-accent", Width: 360, Height: 240})

	accentOf := func() driver.Color {
		var c driver.Color
		w.onLoop(t, func() { c = w.env.Accent })
		return c
	}
	// The window starts out naming the session's accent (or none).
	if got, want := accentOf(), gnomeAccentColor(prev); got != want {
		t.Fatalf("initial accent = %#x, want %#x for %q", uint32(got), uint32(want), prev)
	}
	w.onLoop(t, func() { gSettingsSetString(settings, cstr("accent-color"), cstr(target)) })
	deadline := time.Now().Add(10 * time.Second)
	for {
		if got := accentOf(); got == targetColor {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("accent after setting %s = %#x, want %#x", target, uint32(accentOf()), uint32(targetColor))
		}
		time.Sleep(50 * time.Millisecond)
	}
}
