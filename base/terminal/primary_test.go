package terminal

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func primaryEnvironment(selection, paste bool) core.Environment {
	return core.Environment{OS: core.OSLinux, Idiom: core.IdiomDesktop, PrimarySelection: selection, PrimaryPaste: paste}
}

func TestCopyOnSelectModes(t *testing.T) {
	t.Run("Off", func(t *testing.T) {
		term, _ := clipboardTerminal(t)
		term.Feed([]byte("hello world\r\n"))
		ref := &Ref{}
		var scope *core.Scope
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			scope = cx
			return View{Terminal: term, Ref: ref, TestID: "term", AutoFocus: true,
				Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
		}, nsgotest.Size(640, 300), nsgotest.Environment(primaryEnvironment(true, true)))
		app.WaitUntil(5*time.Second, func() bool { return ref.v != nil && ref.v.cols > 0 })
		app.Post(func() { scope.SetClipboard("regular") })
		app.Settle()

		point := mouseAt(app, ref, 1, 0)
		app.PressAt("id:term-screen", point)
		app.PressAt("id:term-screen", point)
		app.Settle()
		if app.PrimarySelection != "" || app.Clipboard != "regular" {
			t.Fatalf("CopyOnSelectOff wrote primary=%q clipboard=%q, want empty/regular", app.PrimarySelection, app.Clipboard)
		}
		app.Post(ref.SelectAll)
		app.Settle()
		if app.PrimarySelection != "" || app.Clipboard != "regular" {
			t.Fatalf("CopyOnSelectOff SelectAll wrote primary=%q clipboard=%q, want empty/regular", app.PrimarySelection, app.Clipboard)
		}
	})

	t.Run("Primary", func(t *testing.T) {
		term, _ := clipboardTerminal(t)
		term.Feed([]byte("hello world\r\n"))
		ref := &Ref{}
		var scope *core.Scope
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			scope = cx
			return View{Terminal: term, Ref: ref, TestID: "term", Label: "Terminal", AutoFocus: true,
				CopyOnSelect: CopyOnSelectPrimary,
				Style:        core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
		}, nsgotest.Size(640, 300), nsgotest.Environment(primaryEnvironment(true, false)))
		app.WaitUntil(5*time.Second, func() bool { return ref.v != nil && ref.v.cols > 0 })
		app.Post(func() { scope.SetClipboard("regular") })
		app.Settle()

		point := mouseAt(app, ref, 1, 0)
		app.PressAt("id:term-screen", point)
		app.PressAt("id:term-screen", point)
		app.Settle()
		if got := app.PrimarySelection; got != "hello" {
			t.Fatalf("CopyOnSelectPrimary primary = %q, want hello", got)
		}
		if got := app.Clipboard; got != "regular" {
			t.Fatalf("CopyOnSelectPrimary changed regular clipboard to %q", got)
		}

		app.Post(ref.SelectAll)
		app.Settle()
		if !strings.Contains(app.PrimarySelection, "hello world") {
			t.Fatalf("CopyOnSelectPrimary SelectAll primary = %q, want hello world", app.PrimarySelection)
		}
		if got := app.Clipboard; got != "regular" {
			t.Fatalf("CopyOnSelectPrimary SelectAll changed regular clipboard to %q", got)
		}
	})

	t.Run("Clipboard", func(t *testing.T) {
		// CopyOnSelectClipboard works on platforms without primary selection (such as macOS).
		term, _ := clipboardTerminal(t)
		term.Feed([]byte("hello world\r\n"))
		ref := &Ref{}
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return View{Terminal: term, Ref: ref, TestID: "term", Label: "Terminal", AutoFocus: true,
				CopyOnSelect: CopyOnSelectClipboard,
				Style:        core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
		}, nsgotest.Size(640, 300), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
		app.WaitUntil(5*time.Second, func() bool { return ref.v != nil && ref.v.cols > 0 })

		point := mouseAt(app, ref, 1, 0)
		app.PressAt("id:term-screen", point)
		app.PressAt("id:term-screen", point)
		app.Settle()
		if got := app.Clipboard; got != "hello" {
			t.Fatalf("CopyOnSelectClipboard clipboard = %q, want hello", got)
		}
		if app.PrimarySelection != "" {
			t.Fatalf("CopyOnSelectClipboard wrote primary selection %q", app.PrimarySelection)
		}

		app.Post(ref.SelectAll)
		app.Settle()
		if !strings.Contains(app.Clipboard, "hello world") {
			t.Fatalf("CopyOnSelectClipboard SelectAll clipboard = %q, want hello world", app.Clipboard)
		}
	})
}

func TestPasteFromSelectionActionAndKeybind(t *testing.T) {
	term, conn := clipboardTerminal(t)
	var scope *core.Scope
	ref := &Ref{}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return View{Terminal: term, Ref: ref, TestID: "term", Label: "Terminal", AutoFocus: true,
			Keybinds: []Keybind{{Key: "shift+insert", Action: PasteFromSelection}},
			Style:    core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
	}, nsgotest.Size(640, 300), nsgotest.Environment(primaryEnvironment(true, false)))
	app.WaitUntil(5*time.Second, func() bool { return len(app.Query("id:term-screen")) == 1 && ref.v.cols > 0 })
	app.Post(func() {
		scope.SetClipboard("from-regular")
		scope.SetPrimarySelection("from-primary")
	})
	app.Settle()
	waitInput := func(want string) {
		t.Helper()
		var got string
		app.WaitUntil(5*time.Second, func() bool { got += conn.take(); return got == want })
	}
	app.Key("shift+insert")
	waitInput("from-primary")
	app.Post(ref.PasteFromSelection)
	waitInput("from-primary")
	if got := app.Clipboard; got != "from-regular" {
		t.Fatalf("PasteFromSelection changed regular clipboard to %q", got)
	}
}

func TestMiddleClickPastesPrimarySelection(t *testing.T) {
	term, conn := clipboardTerminal(t)
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return View{Terminal: term, TestID: "term", Label: "Terminal",
			MiddleClickAction: MiddleClickPasteFromSelection,
			Style:             core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
	}, nsgotest.Size(640, 300), nsgotest.Environment(primaryEnvironment(true, false)))
	app.WaitUntil(5*time.Second, func() bool { return len(app.Query("id:term-screen")) == 1 })
	app.Post(func() {
		scope.SetClipboard("from-regular")
		scope.SetPrimarySelection("from-primary")
	})
	app.Settle()

	// MiddleClickPasteFromSelection pastes whenever Env.PrimarySelection() is
	// true, even when the desktop's Env.PrimaryPaste() preference is false.
	app.MouseDown("id:term-screen", core.MouseButtonMiddle)
	app.MouseUp("id:term-screen", core.MouseButtonMiddle)
	app.Settle()
	actionInput(t, app, term, conn, "from-primary")

	// A program capturing the mouse takes middle click before the UI action.
	term.Feed([]byte("\x1b[?1000h\x1b[?1006h"))
	app.Settle()
	app.MouseDown("id:term-screen", core.MouseButtonMiddle)
	app.MouseUp("id:term-screen", core.MouseButtonMiddle)
	app.Settle()
	got := conn.take()
	if !strings.Contains(got, "\x1b[<1;") || strings.Contains(got, "from-primary") {
		t.Fatalf("middle click during mouse tracking = %q, want SGR middle-button report without paste", got)
	}

	// Custom MouseReportingBypass yields middle click back to primary paste.
	term2, conn2 := clipboardTerminal(t)
	var scope2 *core.Scope
	app2 := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope2 = cx
		return View{Terminal: term2, TestID: "term", Label: "Terminal",
			MiddleClickAction:    MiddleClickPasteFromSelection,
			MouseReportingBypass: func(e core.MouseButtonEvent) bool { return e.Button == core.MouseButtonMiddle },
			Style:                core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
	}, nsgotest.Size(640, 300), nsgotest.Environment(primaryEnvironment(true, false)))
	app2.WaitUntil(5*time.Second, func() bool { return len(app2.Query("id:term-screen")) == 1 })
	app2.Post(func() { scope2.SetPrimarySelection("bypassed-primary") })
	app2.Settle()
	term2.Feed([]byte("\x1b[?1000h\x1b[?1006h"))
	app2.Settle()
	app2.MouseDown("id:term-screen", core.MouseButtonMiddle)
	app2.MouseUp("id:term-screen", core.MouseButtonMiddle)
	app2.Settle()
	actionInput(t, app2, term2, conn2, "bypassed-primary")
}

func TestMiddleClickAppPolicyWithPrimaryPaste(t *testing.T) {
	term, conn := clipboardTerminal(t)
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.Dynamic(func(cx *core.Scope) core.Node {
			action := MiddleClickIgnore
			if cx.Env().PrimaryPaste() {
				action = MiddleClickPasteFromSelection
			}
			return View{Terminal: term, TestID: "term", Label: "Terminal",
				MiddleClickAction: action,
				Style:             core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
		})
	}, nsgotest.Size(640, 300), nsgotest.Environment(primaryEnvironment(true, false)))
	app.WaitUntil(5*time.Second, func() bool { return len(app.Query("id:term-screen")) == 1 })
	app.Post(func() { scope.SetPrimarySelection("from-primary") })
	app.Settle()

	app.MouseDown("id:term-screen", core.MouseButtonMiddle)
	app.MouseUp("id:term-screen", core.MouseButtonMiddle)
	app.Settle()
	actionInput(t, app, term, conn, "")

	app.SetEnvironment(primaryEnvironment(true, true))
	app.Settle()
	app.MouseDown("id:term-screen", core.MouseButtonMiddle)
	app.MouseUp("id:term-screen", core.MouseButtonMiddle)
	app.Settle()
	actionInput(t, app, term, conn, "from-primary")
}

func TestPrimarySelectionUnavailable(t *testing.T) {
	term, conn := clipboardTerminal(t)
	var scope *core.Scope
	ref := &Ref{}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return View{Terminal: term, Ref: ref, TestID: "term", Label: "Terminal", AutoFocus: true,
			AllowClipboardRead: true, AllowClipboardWrite: true, CopyOnSelect: CopyOnSelectPrimary,
			MiddleClickAction: MiddleClickPasteFromSelection,
			Keybinds:          []Keybind{{Key: "shift+insert", Action: PasteFromSelection}},
			Style:             core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
	}, nsgotest.Size(640, 300), nsgotest.Environment(primaryEnvironment(false, false)))
	app.WaitUntil(5*time.Second, func() bool { return len(app.Query("id:term-screen")) == 1 && ref.v.cols > 0 })
	app.Post(func() {
		scope.SetClipboard("regular")
		scope.SetPrimarySelection("ignored")
	})
	app.Settle()
	point := mouseAt(app, ref, 1, 0)
	app.PressAt("id:term-screen", point)
	app.PressAt("id:term-screen", point)
	app.Settle()
	if app.PrimarySelection != "" {
		t.Fatalf("unsupported primary selection wrote %q", app.PrimarySelection)
	}
	app.Key("shift+insert")
	actionInput(t, app, term, conn, "")
	app.MouseDown("id:term-screen", core.MouseButtonMiddle)
	app.MouseUp("id:term-screen", core.MouseButtonMiddle)
	app.Settle()
	actionInput(t, app, term, conn, "")
	term.Feed([]byte("\x1b]52;p;cHJpbWFyeQ==\x1b\\\x1b]52;p;?\x1b\\"))
	got := clipboardReply(t, app, conn, "\x1b]52;p;")
	if got != "\x1b]52;p;\x1b\\" || app.Clipboard != "regular" {
		t.Fatalf("unsupported primary OSC 52 = %q regular %q", got, app.Clipboard)
	}
}

func TestKittyReadPrimarySelection(t *testing.T) {
	term, conn := clipboardTerminal(t)
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return View{Terminal: term, AllowClipboardRead: true, TestID: "term", Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
	}, nsgotest.Size(480, 300), nsgotest.Environment(primaryEnvironment(true, true)))
	app.WaitUntil(5*time.Second, func() bool { return len(app.Query("id:term-screen")) == 1 })
	app.Post(func() { scope.SetPrimarySelection("primary-selection") })
	app.Settle()
	term.Feed([]byte("\x1b]5522;type=read:loc=primary:id=x;dGV4dC9wbGFpbg==\x1b\\"))
	got := clipboardReply(t, app, conn, "status=DONE")
	want := base64.StdEncoding.EncodeToString([]byte("primary-selection"))
	if !strings.Contains(got, "status=OK") || !strings.Contains(got, ":loc=primary") || !strings.Contains(got, want) {
		t.Fatalf("Kitty primary read = %q, want loc=primary with %s", got, want)
	}
}
