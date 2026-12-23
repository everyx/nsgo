package nsgotest

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestClipboardReadsRestoredWindowsText(t *testing.T) {
	const text = "copy 東京 😀"
	var data []byte
	for _, unit := range utf16.Encode([]rune(text + "\x00padding")) {
		data = binary.LittleEndian.AppendUint16(data, unit)
	}
	app := Start(t, func(cx *core.Scope) core.Node {
		got := core.NewSignal(cx, "")
		cx.WriteClipboardItems([]core.ClipboardItem{{Representations: []core.ClipboardRepresentation{
			{Type: "CF_UNICODETEXT", Data: data},
		}}}, func(err error) {
			if err != nil {
				t.Error(err)
			}
			cx.ReadClipboard(got.Set)
		})
		return core.Text{ContentFunc: got.Get}
	})
	app.Find("text:" + text)
}

func TestClipboardFilesRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clip probe #1.txt")
	if err := os.WriteFile(path, []byte("clipboard fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	app := Start(t, func(cx *core.Scope) core.Node {
		got := core.NewSignal(cx, "")
		cx.WriteClipboardFiles([]string{path}, func(err error) {
			if err != nil {
				t.Error(err)
			}
			cx.ReadClipboardFiles(func(uris []string) {
				if len(uris) != 1 {
					t.Errorf("read files %v", uris)
					return
				}
				f, err := core.FileFromURL(uris[0])
				if err != nil {
					t.Error(err)
				}
				if f.Path != path {
					t.Errorf("read back %q, want %q", f.Path, path)
				}
				got.Set("read back")
			})
		})
		return core.Text{ContentFunc: got.Get}
	})
	app.Find("text:read back")
	if want := []string{driver.FilePathURL(path)}; !reflect.DeepEqual(app.ClipboardFiles, want) {
		t.Errorf("ClipboardFiles = %v, want %v", app.ClipboardFiles, want)
	}
	if app.Clipboard != "" || app.ClipboardChangeCount != 1 {
		t.Errorf("text %q, change count %d after writing files", app.Clipboard, app.ClipboardChangeCount)
	}
}

func TestClipboardSaveOverwriteRestore(t *testing.T) {
	start := []core.ClipboardItem{
		{Representations: []core.ClipboardRepresentation{
			{Type: "public.utf8-plain-text", Data: []byte("bold")},
			{Type: "public.rtf", Data: []byte("{\\rtf1 \\b bold}")},
			{Type: "public.html", Data: []byte("<b>bold</b>")},
			{Type: "org.nspasteboard.ConcealedType"},
		}},
		{Representations: []core.ClipboardRepresentation{{Type: "public.file-url", Data: []byte("file:///tmp/sample.txt")}}},
	}
	var cx *core.Scope
	app := Start(t, func(scope *core.Scope) core.Node {
		cx = scope
		return core.View{}
	})
	var saved, restored []core.ClipboardItem
	var before, afterText, afterRestore int64
	app.Post(func() {
		cx.WriteClipboardItems(start, func(err error) {
			if err != nil {
				t.Error(err)
			}
			cx.ClipboardChangeCount(func(n int64) { before = n })
			cx.ReadClipboardItems(func(items []core.ClipboardItem, err error) {
				if err != nil {
					t.Error(err)
				}
				saved = items
			})
		})
	})
	app.Settle()
	if !reflect.DeepEqual(start, saved) {
		t.Fatalf("saved clipboard = %#v", saved)
	}

	app.Post(func() {
		cx.SetClipboard("temporary")
		cx.ClipboardChangeCount(func(n int64) { afterText = n })
	})
	app.Settle()
	if app.Clipboard != "temporary" || afterText <= before {
		t.Fatalf("overwrite gave %q, change count %d to %d", app.Clipboard, before, afterText)
	}

	app.Post(func() {
		cx.WriteClipboardItems(saved)
		cx.ClipboardChangeCount(func(n int64) { afterRestore = n })
		cx.ReadClipboardItems(func(items []core.ClipboardItem, err error) {
			if err != nil {
				t.Error(err)
			}
			restored = items
		})
	})
	app.WaitUntil(time.Second, func() bool { return len(restored) > 0 })
	if !reflect.DeepEqual(start, restored) || afterRestore <= afterText {
		t.Fatalf("restore gave %#v, change count %d to %d", restored, afterText, afterRestore)
	}
	if app.Clipboard != "bold" || len(app.ClipboardFiles) != 1 || app.ClipboardFiles[0] != "file:///tmp/sample.txt" {
		t.Errorf("restored clipboard has text %q and files %v", app.Clipboard, app.ClipboardFiles)
	}

	var failure error
	app.Post(func() {
		cx.WriteClipboardItems([]core.ClipboardItem{{Representations: []core.ClipboardRepresentation{
			{Type: "public.text", Data: make([]byte, core.MaxClipboardImage+1)},
		}}}, func(err error) { failure = err })
	})
	app.Settle()
	if core.ErrorCode(failure) != core.CodeQuotaExceeded || app.ClipboardChangeCount != afterRestore {
		t.Errorf("oversize write returned %v and changed count to %d", failure, app.ClipboardChangeCount)
	}
	app.Post(func() { cx.WriteClipboardItems(nil) })
	app.Settle()
	if len(app.ClipboardItems) != 0 || app.Clipboard != "" || app.ClipboardChangeCount <= afterRestore {
		t.Error("empty items did not clear the clipboard")
	}
}

func TestClipboardSensitiveExpires(t *testing.T) {
	app := Start(t, func(cx *core.Scope) core.Node {
		open := core.NewSignal(cx, true)
		return core.Show{When: open.Get, Then: func(cx *core.Scope) core.Node {
			return core.View{Role: core.RoleButton, Label: "copy", TestID: "copy", OnPress: func(core.PressEvent) {
				cx.SetClipboard("s3cret", core.ClipboardOptions{Sensitive: true, Expire: time.Minute})
				// Leaving the screen that copied keeps the expiry.
				open.Set(false)
			}, Style: core.Style{Width: core.Pt(40), Height: core.Pt(40)}}
		}}
	})
	app.Press("id:copy")
	if app.Clipboard != "s3cret" || !app.ClipboardSensitive {
		t.Fatalf("clipboard %q sensitive %t, want the secret marked sensitive", app.Clipboard, app.ClipboardSensitive)
	}
	app.Advance(59 * time.Second)
	if app.Clipboard != "s3cret" {
		t.Fatalf("clipboard %q before it expires", app.Clipboard)
	}
	app.Advance(time.Second)
	if app.Clipboard != "" || app.ClipboardSensitive {
		t.Fatalf("clipboard %q sensitive %t after it expires, want it empty", app.Clipboard, app.ClipboardSensitive)
	}
}

func TestClipboardExpiryKeepsALaterCopy(t *testing.T) {
	app := Start(t, func(cx *core.Scope) core.Node {
		return core.View{Role: core.RoleButton, Label: "copy", TestID: "copy", OnPress: func(core.PressEvent) {
			cx.SetClipboard("token", core.ClipboardOptions{Expire: time.Second})
		}, Style: core.Style{Width: core.Pt(40), Height: core.Pt(40)}}
	})
	app.Press("id:copy")
	if app.ClipboardSensitive {
		t.Fatal("an expiring write that is not sensitive was marked sensitive")
	}
	// The user copies something else before the token expires.
	app.Clipboard = "the user's copy"
	app.Advance(2 * time.Second)
	if app.Clipboard != "the user's copy" {
		t.Fatalf("clipboard %q, want the later copy kept", app.Clipboard)
	}
}

func TestClipboardCopyingAgainRestartsTheExpiry(t *testing.T) {
	var cx *core.Scope
	app := Start(t, func(c *core.Scope) core.Node {
		cx = c
		return core.Text{Content: "token"}
	})
	app.Post(func() { cx.SetClipboard("token", core.ClipboardOptions{Expire: time.Minute}) })
	app.Settle()
	app.Advance(50 * time.Second)
	// The same text copied again with an expiry of its own: the first expiry no longer applies.
	app.Post(func() { cx.SetClipboard("token", core.ClipboardOptions{Expire: time.Minute}) })
	app.Settle()
	app.Advance(20 * time.Second)
	if app.Clipboard != "token" {
		t.Fatalf("clipboard %q 70s after the first copy, want the second copy kept", app.Clipboard)
	}
	app.Advance(40 * time.Second)
	if app.Clipboard != "" {
		t.Fatalf("clipboard %q after the second copy expired, want it empty", app.Clipboard)
	}

	// A plain copy of the same text cancels the expiry.
	app.Post(func() { cx.SetClipboard("token", core.ClipboardOptions{Expire: time.Minute}) })
	app.Settle()
	app.Post(func() { cx.SetClipboard("token") })
	app.Settle()
	app.Advance(2 * time.Minute)
	if app.Clipboard != "token" {
		t.Fatalf("clipboard %q, want the plain copy kept", app.Clipboard)
	}
}

func TestClipboardExpiryKeepsTheUsersCopyOfTheSameText(t *testing.T) {
	app := Start(t, func(cx *core.Scope) core.Node {
		return core.View{Children: []core.Node{
			core.View{Role: core.RoleButton, Label: "copy", TestID: "copy", OnPress: func(core.PressEvent) {
				cx.SetClipboard("token", core.ClipboardOptions{Expire: time.Minute})
			}, Style: core.Style{Width: core.Pt(40), Height: core.Pt(40)}},
			core.Input{TestID: "field", DefaultValue: "token", Style: core.Style{Height: core.Pt(40)}},
		}}
	})
	app.Press("id:copy")
	// The user copies the same text from a field.
	app.Focus("id:field")
	app.Key("mod+a")
	app.Key("mod+c")
	app.Advance(2 * time.Minute)
	if app.Clipboard != "token" {
		t.Fatalf("clipboard %q, want the user's copy kept", app.Clipboard)
	}
}

func TestClipboardExpiryOutlivesTheWindowThatCopied(t *testing.T) {
	app := StartApp(t, func(cx *core.Scope) {
		cx.SetMainView(func(*core.Scope) core.Node { return core.Text{Content: "main"} })
		cx.OpenWindow(core.WindowOptions{Title: "Detail", Width: 200, Height: 120}, func(cx *core.Scope) core.Node {
			return core.View{Role: core.RoleButton, Label: "copy", TestID: "copy", OnPress: func(core.PressEvent) {
				cx.SetClipboard("s3cret", core.ClipboardOptions{Sensitive: true, Expire: time.Minute})
			}, Style: core.Style{Width: core.Pt(40), Height: core.Pt(40)}}
		})
	}, Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	detail := app.Surface("title:Detail")
	detail.Press("id:copy")
	if app.Clipboard != "s3cret" {
		t.Fatalf("clipboard %q, want the secret", app.Clipboard)
	}
	if !detail.Close() {
		t.Fatal("the detail window did not close")
	}
	app.Advance(time.Minute)
	if app.Clipboard != "" {
		t.Fatalf("clipboard %q after the secret expired with its window closed, want it empty", app.Clipboard)
	}
}

func TestClipboardNonPositiveExpireDoesNotClear(t *testing.T) {
	var cx *core.Scope
	app := Start(t, func(c *core.Scope) core.Node {
		cx = c
		return core.Text{Content: "token"}
	})
	for _, expire := range []time.Duration{0, -time.Second} {
		app.Post(func() { cx.SetClipboard("keep", core.ClipboardOptions{Sensitive: true, Expire: expire}) })
		app.Settle()
		app.Advance(time.Hour)
		if app.Clipboard != "keep" || !app.ClipboardSensitive {
			t.Fatalf("expire %v: clipboard %q sensitive %t, want kept", expire, app.Clipboard, app.ClipboardSensitive)
		}
	}
}

func TestClipboardWriteIsReportedWritten(t *testing.T) {
	var heard []core.ClipboardWrite
	app := Start(t, func(cx *core.Scope) core.Node {
		return core.View{Role: core.RoleButton, Label: "copy", TestID: "copy", OnPress: func(core.PressEvent) {
			cx.SetClipboard("copied", core.ClipboardOptions{Done: func(w core.ClipboardWrite) { heard = append(heard, w) }})
		}, Style: core.Style{Width: core.Pt(40), Height: core.Pt(40)}}
	})
	app.Press("id:copy")
	if app.Clipboard != "copied" || !reflect.DeepEqual(heard, []core.ClipboardWrite{core.ClipboardWritten}) {
		t.Fatalf("clipboard %q, heard %v, want the text written", app.Clipboard, heard)
	}
}

func TestPrimarySelectionRoundTrip(t *testing.T) {
	// Default headless phone environment has no primary selection.
	var defaultScope *core.Scope
	defaultGot := "unset"
	defaultApp := Start(t, func(cx *core.Scope) core.Node {
		defaultScope = cx
		return core.View{}
	})
	defaultApp.Post(func() {
		if defaultScope.Env().PrimarySelection() || defaultScope.Env().PrimaryPaste() {
			t.Errorf("default headless primary env = (%v, %v), want (false, false)",
				defaultScope.Env().PrimarySelection(), defaultScope.Env().PrimaryPaste())
		}
		defaultScope.SetPrimarySelection("ignored")
		defaultScope.ReadPrimarySelection(func(text string) { defaultGot = text })
	})
	defaultApp.Settle()
	if defaultGot != "" || defaultApp.PrimarySelection != "" {
		t.Fatalf("default headless primary selection = %q/%q, want empty", defaultGot, defaultApp.PrimarySelection)
	}

	var scope *core.Scope
	got := ""
	app := Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{}
	}, Environment(core.Environment{OS: core.OSLinux, Idiom: core.IdiomDesktop, PrimarySelection: true}))
	app.Post(func() {
		scope.SetClipboard("regular")
		scope.SetPrimarySelection("selected")
		scope.ReadPrimarySelection(func(text string) { got = text })
	})
	app.Settle()
	if got != "selected" || app.PrimarySelection != "selected" || app.Clipboard != "regular" {
		t.Fatalf("primary %q/%q, regular %q; want selected/selected, regular", got, app.PrimarySelection, app.Clipboard)
	}
	if app.ClipboardChangeCount != 1 {
		t.Fatalf("primary write changed clipboard count to %d, want 1", app.ClipboardChangeCount)
	}
}
