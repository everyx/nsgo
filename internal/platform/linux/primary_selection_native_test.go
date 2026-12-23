//go:build linux && !android

package linux

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

func TestPrimarySelectionAndGtkSetting(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	scopes := make(chan *core.Scope, 1)
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		scopes <- cx
		return core.View{Style: core.Style{Width: core.Pt(240), Height: core.Pt(160)}}
	}, Options{Title: "nsgo-primary-selection", Width: 240, Height: 160})
	cx := <-scopes
	status := make(chan string, 16)
	ask := func(fn func(say func(string))) string {
		t.Helper()
		cx.Post(func() { fn(func(s string) { status <- s }) })
		select {
		case s := <-status:
			return s
		case <-time.After(5 * time.Second):
			t.Fatal("no answer")
		}
		return ""
	}

	if got := ask(func(say func(string)) { say(fmt.Sprint(cx.Env().PrimarySelection(), cx.Env().PrimaryPaste())) }); !strings.HasPrefix(got, "true ") {
		t.Fatalf("primary selection environment = %q, want primary selection available", got)
	}
	cx.Post(func() { cx.SetPrimarySelection("primary-selection") })
	if got := ask(func(say func(string)) { cx.ReadPrimarySelection(say) }); got != "primary-selection" {
		t.Fatalf("primary selection read = %q, want primary-selection", got)
	}
	cx.Post(func() { cx.SetClipboard("regular") })
	if got := ask(func(say func(string)) { cx.ReadClipboard(say) }); got != "regular" {
		t.Fatalf("regular clipboard read = %q, want regular", got)
	}
	// On X11, verify writing the regular clipboard leaves the primary selection intact
	// (an unfocused Wayland test window may have its primary selection cancelled by the compositor).
	if ask(func(say func(string)) { say(cx.Env().DisplayServer()) }) == "x11" {
		if got := ask(func(say func(string)) { cx.ReadPrimarySelection(say) }); got != "primary-selection" {
			t.Fatalf("primary selection after regular clipboard write = %q, want primary-selection", got)
		}
	}

	settings := gtkSettingsGetDefault()
	if settings == 0 {
		t.Skip("GTK has no settings object")
	}
	var before bool
	w.onLoop(t, func() { before = settingBool(settings, "gtk-enable-primary-paste") })
	t.Cleanup(func() {
		w.onLoop(t, func() { gtkSettingsResetProperty(gtkSettingsGetDefault(), cstr("gtk-enable-primary-paste")) })
	})
	w.onLoop(t, func() {
		gObjectSetBool(settings, cstr("gtk-enable-primary-paste"), boolInt(!before), 0)
	})
	deadline := time.Now().Add(5 * time.Second)
	for {
		got := ask(func(say func(string)) { say(fmt.Sprint(core.Untracked(cx, cx.Env().PrimaryPaste))) })
		if got == fmt.Sprint(!before) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("Env.PrimaryPaste did not follow gtk-enable-primary-paste to %v", !before)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
