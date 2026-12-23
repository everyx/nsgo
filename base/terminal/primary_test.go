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

func TestCopyOnSelectUsesPrimarySelection(t *testing.T) {
	term, _ := clipboardTerminal(t)
	term.Feed([]byte("hello world\r\n"))
	ref := &Ref{}
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return View{Terminal: term, Ref: ref, TestID: "term", Label: "Terminal", AutoFocus: true, CopyOnSelect: true,
			Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
	}, nsgotest.Size(640, 300), nsgotest.Environment(primaryEnvironment(true, true)))
	app.WaitUntil(5*time.Second, func() bool { return ref.v != nil && ref.v.cols > 0 })
	app.Post(func() { scope.SetClipboard("regular") })
	app.Settle()
	point := mouseAt(app, ref, 1, 0)
	app.PressAt("id:term-screen", point)
	app.PressAt("id:term-screen", point)
	app.Settle()
	if got := app.PrimarySelection; got != "hello" {
		t.Fatalf("copy-on-select primary = %q, want hello", got)
	}
	if got := app.Clipboard; got != "regular" {
		t.Fatalf("copy-on-select changed regular clipboard to %q", got)
	}

	// With CopyOnSelect off, selecting writes nothing to the primary selection.
	term2, _ := clipboardTerminal(t)
	term2.Feed([]byte("hello world\r\n"))
	ref2 := &Ref{}
	app2 := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return View{Terminal: term2, Ref: ref2, TestID: "term", AutoFocus: true,
			Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
	}, nsgotest.Size(640, 300), nsgotest.Environment(primaryEnvironment(true, true)))
	app2.WaitUntil(5*time.Second, func() bool { return ref2.v != nil && ref2.v.cols > 0 })
	p2 := mouseAt(app2, ref2, 1, 0)
	app2.PressAt("id:term-screen", p2)
	app2.PressAt("id:term-screen", p2)
	app2.Settle()
	if got := app2.PrimarySelection; got != "" {
		t.Fatalf("selection with CopyOnSelect off wrote primary %q", got)
	}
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
	}, nsgotest.Size(640, 300), nsgotest.Environment(primaryEnvironment(true, true)))
	app.WaitUntil(5*time.Second, func() bool { return len(app.Query("id:term-screen")) == 1 })
	app.Post(func() {
		scope.SetClipboard("from-regular")
		scope.SetPrimarySelection("from-primary")
	})
	app.Settle()
	app.MouseDown("id:term-screen", core.MouseButtonMiddle)
	app.MouseUp("id:term-screen", core.MouseButtonMiddle)
	app.Settle()
	actionInput(t, app, term, conn, "from-primary")

	// GNOME's gtk-enable-primary-paste off makes middle click paste nothing.
	app.SetEnvironment(primaryEnvironment(true, false))
	app.Settle()
	app.MouseDown("id:term-screen", core.MouseButtonMiddle)
	app.MouseUp("id:term-screen", core.MouseButtonMiddle)
	app.Settle()
	actionInput(t, app, term, conn, "")
}

func TestPrimarySelectionUnavailable(t *testing.T) {
	term, conn := clipboardTerminal(t)
	var scope *core.Scope
	ref := &Ref{}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return View{Terminal: term, Ref: ref, TestID: "term", Label: "Terminal", AutoFocus: true,
			AllowClipboardRead: true, AllowClipboardWrite: true, CopyOnSelect: true,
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
