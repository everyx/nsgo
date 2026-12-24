package ui

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestIconButtonActivation presses every variant with and without OnPress, by pointer and by keyboard, and keeps a face's press from opening its menu.
func TestIconButtonActivation(t *testing.T) {
	var presses [4]atomic.Int32
	variants := []struct {
		name    string
		variant IconButtonVariant
	}{
		{"ghost", IconButtonGhost},
		{"primary", IconButtonPrimary},
		{"raised", IconButtonRaised},
		{"filled", IconButtonFilled},
	}
	app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		children := []core.Node{
			Menu{TestID: "menu", Label: "Actions",
				Face:     IconButton{Icon: lucide.Ellipsis, TestID: "face"},
				Children: []core.Node{MenuItem{Text: "Rename"}}},
		}
		for i, v := range variants {
			button := IconButton{Icon: lucide.Plus, Variant: v.variant, TestID: v.name}
			action := button
			action.TestID += "-action"
			action.OnPress = func() { presses[i].Add(1) }
			children = append(children, button, action)
		}
		return core.View{Children: children}
	})

	for i, v := range variants {
		for _, active := range []bool{false, true} {
			id := "id:" + v.name
			var want int32
			if active {
				id += "-action"
				want++
			}
			app.Press(id)
			if got := presses[i].Load(); got != want {
				t.Fatalf("%s after pointer press: got %d callbacks, want %d", id, got, want)
			}
			app.Focus(id)
			for _, key := range []string{"space", "enter"} {
				app.Key(key)
				if !app.Find(id).Focused {
					t.Fatalf("%s lost keyboard focus after %s", id, key)
				}
				if active {
					want++
				}
				if got := presses[i].Load(); got != want {
					t.Fatalf("%s after %s: got %d callbacks, want %d", id, key, got, want)
				}
			}
		}
	}

	app.PressAt("id:face", core.Point{X: 14, Y: 14})
	if app.Exists("text:Rename") {
		t.Fatal("pointer press on the icon button opened the enclosing menu")
	}
	app.Focus("id:face")
	app.Key("space")
	if !app.Find("id:face").Focused || app.Exists("text:Rename") {
		t.Fatal("keyboard activation escaped the icon button face")
	}
	app.Focus("id:menu")
	app.Key("space")
	app.Find("text:Rename")
}

// TestIconButtonShowsItsLabelAsATooltip shows the label of a ghost button and of a circle once the pointer has rested on each, and not before.
func TestIconButtonShowsItsLabelAsATooltip(t *testing.T) {
	app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{AlignItems: core.AlignStart, Padding: core.All(40), Gap: 12}, Children: []core.Node{
			IconButton{Icon: lucide.X, Label: "Close", TestID: "close"},
			IconButton{Icon: lucide.Plus, Label: "Add", Variant: IconButtonPrimary, TestID: "add"},
			IconButton{Icon: lucide.Minus, Label: "Remove", Variant: IconButtonRaised, TestID: "remove"},
		}}
	})
	for _, c := range []struct{ id, label string }{{"close", "Close"}, {"add", "Add"}, {"remove", "Remove"}} {
		if app.Exists("text:" + c.label) {
			t.Fatalf("%s: a tooltip shows before the pointer rests on it", c.id)
		}
		app.Hover("id:" + c.id)
		app.Advance(600 * time.Millisecond)
		if !app.Exists("text:" + c.label) {
			t.Fatalf("%s: no tooltip says %q", c.id, c.label)
		}
		app.HoverOut()
		app.Settle()
	}
}

// TestIconButtonTooltipOverridesItsLabel shows a Tooltip in place of the label.
func TestIconButtonTooltipOverridesItsLabel(t *testing.T) {
	app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{AlignItems: core.AlignStart, Padding: core.All(40)}, Children: []core.Node{
			IconButton{Icon: lucide.X, Label: "Close", Tooltip: func() string { return "Close this panel" }, TestID: "close"},
		}}
	})
	app.Hover("id:close")
	app.Advance(600 * time.Millisecond)
	app.Find("text:Close this panel")
	if app.Exists(`text:"Close"`) {
		t.Fatal("the label shows beside the Tooltip")
	}
}

// TestIconButtonTooltipFollowsItsText follows a LabelFunc and a Tooltip as they change, showing nothing while the text is empty.
func TestIconButtonTooltipFollowsItsText(t *testing.T) {
	var label, tip *core.Signal[string]
	app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		label, tip = core.NewSignal(cx, "Play"), core.NewSignal(cx, "Mute")
		return core.View{Style: core.Style{AlignItems: core.AlignStart, Padding: core.All(40), Gap: 12}, Children: []core.Node{
			IconButton{Icon: lucide.Play, LabelFunc: label.Get, TestID: "play"},
			IconButton{Icon: lucide.Volume2, Label: "Volume", Tooltip: tip.Get, Variant: IconButtonRaised, TestID: "volume"},
		}}
	})
	app.Hover("id:play")
	app.Advance(600 * time.Millisecond)
	app.Find("text:Play")
	app.Post(func() { label.Set("Pause") })
	app.Settle()
	app.Find("text:Pause")
	if app.Exists(`text:"Play"`) {
		t.Fatal("the tooltip keeps the old label")
	}
	app.HoverOut()
	app.Settle()

	before := drawn(app.Dump())
	app.Hover("id:volume")
	app.Advance(600 * time.Millisecond)
	app.Find("text:Mute")
	app.Post(func() { tip.Set("") })
	app.Settle()
	if app.Exists("text:Mute") || drawn(app.Dump()) != before {
		t.Fatalf("a bubble shows for an empty Tooltip:\n%s", app.Dump())
	}
	app.Post(func() { tip.Set("Unmute") })
	app.Settle()
	app.Find("text:Unmute")
}

// TestIconButtonShowsNoTooltipForAnEmptyHint keeps a Tooltip that says nothing, or a button with no label, from showing a bubble.
func TestIconButtonShowsNoTooltipForAnEmptyHint(t *testing.T) {
	app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{AlignItems: core.AlignStart, Padding: core.All(40), Gap: 12}, Children: []core.Node{
			IconButton{Icon: lucide.X, Label: "Close", Tooltip: func() string { return "" }, TestID: "close"},
			IconButton{Icon: lucide.Plus, TestID: "bare"},
		}}
	})
	before := drawn(app.Dump())
	for _, id := range []string{"close", "bare"} {
		app.Hover("id:" + id)
		app.Advance(600 * time.Millisecond)
		if after := drawn(app.Dump()); after != before {
			t.Fatalf("%s: a bubble shows as the pointer rests on it:\n%s", id, after)
		}
	}
}

// drawn is a Dump without its empty views, such as an overlay that holds nothing.
func drawn(dump string) string {
	var b strings.Builder
	for line := range strings.Lines(dump) {
		if !strings.HasSuffix(strings.TrimSpace(line), " 0x0") {
			b.WriteString(line)
		}
	}
	return b.String()
}

// TestIconButtonGhostFillsWhileSelected fills a selected ghost button at rest, follows Selected, and keeps hover and press apart from that fill.
func TestIconButtonGhostFillsWhileSelected(t *testing.T) {
	var set func(bool)
	app, p := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		selected := core.NewSignal(cx, false)
		set = selected.Set
		return core.View{Style: core.Style{AlignItems: core.AlignStart}, Children: []core.Node{
			IconButton{Icon: lucide.Bold, Label: "Bold", Selected: selected.Get, OnPress: func() {}, TestID: "bold"},
			IconButton{Icon: lucide.Plus, Label: "Add", Variant: IconButtonRaised, Selected: selected.Get, TestID: "add"},
		}}
	})
	background := func() core.Color { app.Settle(); return app.Find("id:bold").Style.Background }
	raised := app.Find("id:add").Children[0].Style.Background
	if got := background(); got != 0 {
		t.Fatalf("an unselected ghost button at rest = %x, want no fill", got)
	}
	app.Hover("id:bold")
	if got := background(); got != Alpha(p.Text, 0.08) {
		t.Fatalf("an unselected ghost button under the pointer = %x, want %x", got, Alpha(p.Text, 0.08))
	}
	app.HoverOut()

	set(true)
	if got := background(); got != Alpha(p.Text, 0.1) {
		t.Fatalf("a selected ghost button at rest = %x, want %x", got, Alpha(p.Text, 0.1))
	}
	app.Hover("id:bold")
	if got := background(); got != Alpha(p.Text, 0.14) {
		t.Fatalf("a selected ghost button under the pointer = %x, want %x", got, Alpha(p.Text, 0.14))
	}
	app.PressDown("id:bold")
	if got := background(); got != Alpha(p.Text, 0.18) {
		t.Fatalf("a selected ghost button held down = %x, want %x", got, Alpha(p.Text, 0.18))
	}
	app.PressUp("id:bold")
	app.HoverOut()
	if got := app.Find("id:add").Children[0].Style.Background; got != raised {
		t.Fatalf("a selected raised circle = %x, want its rest face %x", got, raised)
	}

	set(false)
	if got := background(); got != 0 {
		t.Fatalf("a ghost button no longer selected = %x, want no fill", got)
	}
}

func TestIconButtonTooltipShowsPlatformShortcutAndHidesOnTouch(t *testing.T) {
	cases := []struct {
		name string
		env  core.Environment
		want string
	}{
		{"macos", core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, Locale: "en-US"}, "⌘="},
		{"windows", core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop, Locale: "en-US"}, "Ctrl+="},
		{"linux", core.Environment{OS: core.OSLinux, Idiom: core.IdiomDesktop, Locale: "en-US"}, "Ctrl+="},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app, _ := start(t, tc.env, func(cx *core.Scope) core.Node {
				return core.View{Style: core.Style{AlignItems: core.AlignStart, Padding: core.All(40), Gap: 12}, Children: []core.Node{
					IconButton{Icon: lucide.Plus, Label: "Zoom in", Shortcut: "mod+=", TestID: "zoom"},
					IconButton{Icon: lucide.X, Label: "Hidden", Tooltip: func() string { return "" }, Shortcut: "mod+w", TestID: "empty"},
				}}
			})
			app.Hover("id:zoom")
			app.Advance(600 * time.Millisecond)
			app.Find("text:Zoom in")
			app.Find("text:" + tc.want)
			app.HoverOut()
			app.Settle()

			// Empty Tooltip shows no tooltip and no shortcut.
			app.Hover("id:empty")
			app.Advance(600 * time.Millisecond)
			if app.Exists("text:Hidden") || app.Exists("text:⌘W") || app.Exists("text:Ctrl+W") {
				t.Fatal("empty Tooltip showed a tooltip or shortcut")
			}
		})
	}

	// On a touch environment, tooltip shows the label alone without the shortcut.
	t.Run("touch", func(t *testing.T) {
		touchEnv := core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, Locale: "en-US"}
		app, _ := start(t, touchEnv, func(cx *core.Scope) core.Node {
			return core.View{Style: core.Style{AlignItems: core.AlignStart, Padding: core.All(40)}, Children: []core.Node{
				IconButton{Icon: lucide.Plus, Label: "Zoom in", Shortcut: "mod+=", TestID: "zoom"},
			}}
		})
		app.Hover("id:zoom")
		app.Advance(600 * time.Millisecond)
		if app.Exists("text:⌘=") || app.Exists("text:Ctrl+=") {
			t.Fatal("touch tooltip showed a keyboard shortcut")
		}
	})
}

// TestIconButtonStateTransitions gives every IconButton variant the shared
// quick state transition for its fill and edge, and none under ReduceMotion,
// including when the setting changes while mounted.
func TestIconButtonStateTransitions(t *testing.T) {
	headless(t)
	quickState := core.Transition{Duration: 120 * time.Millisecond, Easing: core.EaseOut,
		Properties: core.TransitionBackground | core.TransitionBorder}
	build := func(t *testing.T, e core.Environment) *nsgotest.App {
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			return core.View{Style: core.Style{AlignItems: core.AlignStart}, Children: []core.Node{
				IconButton{Icon: lucide.Plus, TestID: "ghost", OnPress: func() {}},
				IconButton{Icon: lucide.Bold, TestID: "selected", Selected: func() bool { return true }, OnPress: func() {}},
				IconButton{Icon: lucide.Play, TestID: "primary", Variant: IconButtonPrimary, OnPress: func() {}},
				IconButton{Icon: lucide.Bell, TestID: "raised", Variant: IconButtonRaised, OnPress: func() {}},
				IconButton{Icon: lucide.Trash, TestID: "filled", Variant: IconButtonFilled, OnPress: func() {}},
				IconButton{Icon: lucide.Star, TestID: "custom", Variant: IconButtonFilled, OnPress: func() {},
					Fill: func() core.Color { return core.RGB(0x123456) }},
			}}
		})
		return app
	}
	check := func(t *testing.T, app *nsgotest.App, want core.Transition) {
		t.Helper()
		for _, id := range []string{"ghost", "selected"} {
			if got := app.Find(id).Style.Transition; got != want {
				t.Errorf("%s transition = %+v, want %+v", id, got, want)
			}
		}
		for _, id := range []string{"primary", "raised", "filled", "custom"} {
			if got := app.Find(id).Children[0].Style.Transition; got != want {
				t.Errorf("%s face transition = %+v, want %+v", id, got, want)
			}
		}
	}
	t.Run("normal", func(t *testing.T) {
		app := build(t, desktopEnv)
		check(t, app, quickState)
		reduced := desktopEnv
		reduced.ReduceMotion = true
		app.SetEnvironment(reduced)
		app.Settle()
		check(t, app, core.Transition{})
		app.SetEnvironment(desktopEnv)
		app.Settle()
		check(t, app, quickState)
	})
	t.Run("reduced-at-mount", func(t *testing.T) {
		reduced := desktopEnv
		reduced.ReduceMotion = true
		check(t, build(t, reduced), core.Transition{})
	})
}
