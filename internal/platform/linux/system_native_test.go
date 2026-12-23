//go:build linux && !android

package linux

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestSettingsToWatchIncludesColorScheme(t *testing.T) {
	names := settingsToWatch(true)
	if !slices.Contains(names, "gtk-interface-color-scheme") {
		t.Fatal("GTK 4.20 color scheme is not watched")
	}
	if slices.Contains(settingsToWatch(false), "gtk-interface-color-scheme") {
		t.Fatal("pre-4.20 settings watch a color scheme that does not exist")
	}
	if !slices.Contains(names, "gtk-enable-primary-paste") {
		t.Fatal("gtk-enable-primary-paste is not watched")
	}
}

var (
	gtkWindowGetToplevels   func() uintptr
	gTypeNameFromInstance   func(instance uintptr) uintptr
	gtkFileChooserSetFile   func(chooser, file, err uintptr) int32
	gtkDialogResponse       func(dialog uintptr, response int32)
	gtkFileChooserGetAction func(chooser uintptr) int32

	gtkFileChooserGetCurrentFolder func(chooser uintptr) uintptr
	gtkWidgetGetCSSName            func(widget uintptr) uintptr
	gtkToggleButtonGetActive       func(button uintptr) int32
	gtkLabelGetText                func(label uintptr) uintptr
)

func init() {
	if openLibs() == nil {
		purego.RegisterLibFunc(&gtkWindowGetToplevels, gtkLib, "gtk_window_get_toplevels")
		purego.RegisterLibFunc(&gTypeNameFromInstance, gobjectLib, "g_type_name_from_instance")
		purego.RegisterLibFunc(&gtkFileChooserSetFile, gtkLib, "gtk_file_chooser_set_file")
		purego.RegisterLibFunc(&gtkDialogResponse, gtkLib, "gtk_dialog_response")
		purego.RegisterLibFunc(&gtkFileChooserGetAction, gtkLib, "gtk_file_chooser_get_action")
		purego.RegisterLibFunc(&gtkFileChooserGetCurrentFolder, gtkLib, "gtk_file_chooser_get_current_folder")
		purego.RegisterLibFunc(&gtkWidgetGetCSSName, gtkLib, "gtk_widget_get_css_name")
		purego.RegisterLibFunc(&gtkToggleButtonGetActive, gtkLib, "gtk_toggle_button_get_active")
		purego.RegisterLibFunc(&gtkLabelGetText, gtkLib, "gtk_label_get_text")
	}
}

// chooserDialog returns the file chooser dialog GtkFileDialog shows in
// the process when it uses no portal, or 0; the newest when several are.
func chooserDialog() uintptr {
	list := gtkWindowGetToplevels()
	var found uintptr
	for i := range gListModelGetNItems(list) {
		win := gListModelGetItem(list, i)
		gObjectUnref(win) // the list keeps it
		if goString(gTypeNameFromInstance(win)) == "GtkFileChooserDialog" && gtkWidgetGetVisible(win) != 0 {
			found = win
		}
	}
	return found
}

// chooserSettled reports whether the path bar of the file chooser dialog has finished walking up to the folder the dialog shows, so the dialog may close. GTK 4.14's path bar queries each ancestor asynchronously and adds its buttons to its box only when the walk ends, the shown folder's one active; a dialog closed mid-walk frees that box, and the cancelled walk then removes its buttons from it (gtk_path_bar_set_file_finish in gtkpathbar.c), which takes SIGSEGV inside the main loop (#2818). Without a current folder the dialog shows recent files, whose one button has no folder to name.
func chooserSettled(dialog uintptr) bool {
	want := ""
	if folder := gtkFileChooserGetCurrentFolder(dialog); folder != 0 {
		want = filepath.Base(filePath(folder))
		gObjectUnref(folder)
	}
	var settled func(widget uintptr, inPathBar bool) bool
	settled = func(widget uintptr, inPathBar bool) bool {
		inPathBar = inPathBar || goString(gtkWidgetGetCSSName(widget)) == "pathbar"
		if inPathBar && goString(gTypeNameFromInstance(widget)) == "GtkToggleButton" && gtkToggleButtonGetActive(widget) != 0 {
			return want == "" || buttonLabel(widget) == want
		}
		for child := gtkWidgetGetFirstChild(widget); child != 0; child = gtkWidgetGetNextSibling(child) {
			if settled(child, inPathBar) {
				return true
			}
		}
		return false
	}
	return settled(dialog, false)
}

// buttonLabel returns the text of the first label inside widget.
func buttonLabel(widget uintptr) string {
	if goString(gTypeNameFromInstance(widget)) == "GtkLabel" {
		return goString(gtkLabelGetText(widget))
	}
	for child := gtkWidgetGetFirstChild(widget); child != 0; child = gtkWidgetGetNextSibling(child) {
		if s := buttonLabel(child); s != "" {
			return s
		}
	}
	return ""
}

// TestServicesReachGTK puts an image on the clipboard and reads it back,
// forces the appearance, sizes the window, hides its menu bar until Alt,
// shows a context menu and quits.
func TestServicesReachGTK(t *testing.T) {
	scopes := make(chan *core.Scope, 1)
	status := make(chan string, 16)
	app := func(c *core.Scope) core.Node {
		scopes <- c
		c.SetApplicationMenu([]core.MenuItem{{Label: "File", Items: []core.MenuItem{{Label: "New", OnSelect: func() {}}}}})
		return core.View{Style: core.Style{Background: driver.RGB(0xffffff)}}
	}
	w := startTestWindow(t, app, Options{Title: "nsgo-services", Width: 360, Height: 240})
	cx := <-scopes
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
	wait := func(what string, ok func() bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			var done bool
			w.onLoop(t, func() { done = ok() })
			if done {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s did not happen", what)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}

	m := image.NewRGBA(image.Rect(0, 0, 3, 2))
	for i := range m.Pix {
		m.Pix[i] = 0xff
	}
	var b bytes.Buffer
	png.Encode(&b, m)
	cx.Post(func() { cx.SetClipboardImage(b.Bytes()) })
	if got := ask(func(say func(string)) {
		cx.HasClipboardImage(func(has bool) {
			cx.ReadClipboardImage(func(img core.ClipboardImage, ok bool, _ error) {
				cx.HasClipboardText(func(text bool) { say(fmt.Sprintf("%v %v %v %v", has, ok, img.Size, text)) })
			})
		})
	}); got != "true true {3 2} false" {
		t.Errorf("image = %s", got)
	}
	cx.Post(func() { cx.SetClipboard("linux text") })
	if got := ask(func(say func(string)) {
		cx.ReadClipboard(func(s string) { cx.HasClipboardImage(func(has bool) { say(fmt.Sprintf("%s %v", s, has)) }) })
	}); got != "linux text false" {
		t.Errorf("text = %s", got)
	}

	// Files written to the clipboard read back as their file: URLs, offered to file managers as text/uri-list and GNOME's copy.
	file := filepath.Join(t.TempDir(), "clip probe #1.txt")
	if err := os.WriteFile(file, []byte("clipboard fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := ask(func(say func(string)) {
		cx.WriteClipboardFiles([]string{file}, func(err error) {
			cx.ReadClipboardFiles(func(uris []string) { say(fmt.Sprintf("%v %v", err, uris)) })
		})
	}); got != fmt.Sprintf("<nil> [%s]", fileURL(file)) {
		t.Errorf("files = %s", got)
	}
	wait("the files' formats", func() bool {
		formats := gdkClipboardGetFormats(displayClipboard())
		return gdkContentFormatsContainMimeType(formats, cstr("text/uri-list")) != 0 &&
			gdkContentFormatsContainMimeType(formats, cstr("x-special/gnome-copied-files")) != 0
	})

	// A forced appearance has GTK draw dark, and the system's setting
	// comes back.
	dark := func() bool {
		if colorScheme() {
			return settingInt(gtkSettingsGetDefault(), "gtk-interface-color-scheme") == schemeDark
		}
		return settingBool(gtkSettingsGetDefault(), "gtk-application-prefer-dark-theme")
	}
	// scheme is the raw setting, so a session's unsupported or default scheme is told apart from a value the app wrote.
	scheme := func() int32 {
		if colorScheme() {
			return settingInt(gtkSettingsGetDefault(), "gtk-interface-color-scheme")
		}
		return int32(boolInt(settingBool(gtkSettingsGetDefault(), "gtk-application-prefer-dark-theme")))
	}
	var before bool
	var beforeScheme int32
	w.onLoop(t, func() { before, beforeScheme = dark(), scheme() })
	cx.Post(func() { cx.SetAppearance(core.AppearanceDark) })
	wait("a dark appearance", dark)
	cx.Post(func() { cx.SetAppearance(core.AppearanceSystem) })
	wait("the system's appearance", func() bool { return dark() == before && scheme() == beforeScheme })

	// The session's appearance changing reaches Env.Dark of a running app, after it forced one and went back to the system's.
	envDark := func(want bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for ask(func(say func(string)) { say(fmt.Sprint(core.Untracked(cx, cx.Env().Dark))) }) != fmt.Sprint(want) {
			if time.Now().After(deadline) {
				t.Fatalf("Env.Dark did not become %v", want)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	var darkTheme bool
	w.onLoop(t, func() {
		darkTheme = strings.Contains(strings.ToLower(settingString(gtkSettingsGetDefault(), "gtk-theme-name")+os.Getenv("GTK_THEME")), "dark")
	})
	if darkTheme {
		t.Log("a dark GTK theme shows dark whatever the scheme, so the scheme's changes are not checked")
	} else {
		envDark(before)
		w.onLoop(t, func() {
			if colorScheme() {
				gObjectSetBool(gtkSettingsGetDefault(), cstr("gtk-interface-color-scheme"), map[bool]int32{false: schemeDark, true: schemeLight}[before], 0)
			} else {
				gObjectSetBool(gtkSettingsGetDefault(), cstr("gtk-application-prefer-dark-theme"), boolInt(!before), 0)
			}
		})
		envDark(!before)
		w.onLoop(t, func() {
			name := "gtk-application-prefer-dark-theme"
			if colorScheme() {
				name = "gtk-interface-color-scheme"
			}
			gtkSettingsResetProperty(gtkSettingsGetDefault(), cstr(name))
		})
		envDark(before)
	}

	cx.Post(func() { cx.SetWindowFrame(core.WindowFrame{Width: 500, Height: 300}) })
	wait("the new size", func() bool {
		var width, height int32
		gtkWindowGetDefaultSize(w.win, &width, &height)
		return width == 500 && height == 300
	})

	// The menu bar hides until Alt is pressed and released alone.
	if w.menuBar == 0 {
		t.Error("no menu bar")
	}
	cx.Post(func() { cx.SetMenuBar(core.MenuBarAutoHide) })
	wait("the menu bar hiding", func() bool { return w.menuBar == 0 })
	w.onLoop(t, func() {
		w.menuBarKey(gdkAltL, 0, true, false)
		w.menuBarKey(gdkAltL, gdkAlt, false, false)
	})
	wait("Alt showing the menu bar", func() bool { return w.menuBar != 0 })
	w.onLoop(t, func() {
		w.menuBarKey(gdkAltL, 0, true, false)
		w.menuBarKey(gdkAltL, gdkAlt, false, false)
	})
	wait("Alt hiding the menu bar", func() bool { return w.menuBar == 0 })

	// A context menu pops up, and closing it reports it closed.
	chose := make(chan string, 2)
	cx.Post(func() {
		cx.PopupMenu([]core.MenuItem{{Label: "Copy", OnSelect: func() { chose <- "copy" }}}, core.Point{X: 20, Y: 20},
			func() { status <- "closed" })
	})
	wait("the context menu", func() bool { return w.popover != 0 && gtkWidgetGetVisible(w.popover) != 0 })
	w.onLoop(t, func() {
		for action := range w.popupRefs {
			gActionActivate(action, 0)
		}
		gtkPopoverPopdown(w.popover)
	})
	select {
	case s := <-status:
		if s != "closed" {
			t.Errorf("status = %s", s)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the context menu did not report closing")
	}
	select {
	case s := <-chose:
		if s != "copy" {
			t.Errorf("chose %s", s)
		}
	case <-time.After(5 * time.Second):
		t.Error("the item chosen did not run")
	}

	if got := ask(func(say func(string)) { say(cx.Env().OSVersion().String()) }); got == "0.0" || !strings.Contains(got, ".") {
		t.Errorf("OS version = %s", got)
	}

	// Quitting ends the main loop, so nothing runs on it after.
	cx.Post(cx.Quit)
	time.Sleep(500 * time.Millisecond)
	if !w.closing.Load() {
		t.Error("Quit did not close the window")
	}
}

// TestFileDialogsReachGTK picks a file as it is through GtkFileDialog, saves a copy of it, and saves nothing when the dialog is cancelled. The dialogs show in the process only without the desktop's portal, which GTK reads from its environment as it starts, so the test runs in a process of its own started with GDK_DEBUG=no-portals. That process adds gl-disable: where EGL has no DRI3 device, GTK warns and then takes SIGSEGV inside its main loop, and a dialog needs no GL context.
//
// With NSGO_GTK_GDB=1 the process runs under gdb, which stops at a fault before Go's handler does and prints every thread's C frames (#2818).
func TestFileDialogsReachGTK(t *testing.T) {
	if !strings.Contains(os.Getenv("GDK_DEBUG"), "no-portals") {
		args := []string{os.Args[0], "-test.run=^TestFileDialogsReachGTK$", "-test.v"}
		underGDB := os.Getenv("NSGO_GTK_GDB") == "1"
		if underGDB {
			gdb, err := exec.LookPath("gdb")
			if err != nil {
				t.Fatalf("NSGO_GTK_GDB=1 runs the dialogs under gdb: %v", err)
			}
			// Go preempts goroutines with SIGURG and may see SIGPIPE, neither of which is the fault.
			args = append([]string{gdb, "--batch", "-return-child-result", "-ex", "handle SIGURG SIGPIPE nostop noprint pass", "-ex", "run", "-ex", "thread apply all bt full", "--args"}, args...)
		}
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Env = append(os.Environ(), "GDK_DEBUG=no-portals,gl-disable")
		out, err := cmd.CombinedOutput()
		// gdb kills the process it stopped at a signal and may still exit 0.
		if err != nil || underGDB && bytes.Contains(out, []byte("received signal")) {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	bindSavePreflight() // saveDialogDestination reads every dialog's choice
	// Create the temp directories before startTestWindow so t.Cleanup (LIFO) closes the GTK window and stops its main loop before removing folders that GTK's file chooser monitors may still be watching.
	dir := t.TempDir()
	exportDir := t.TempDir()
	// A save with no start folder opens GTK's working directory. The package's, hundreds of files, loads slowly enough on a busy runner to hold the path bar's walk past the settling wait (#4886), so the dialogs start in an empty one.
	t.Chdir(t.TempDir())
	scopes := make(chan *core.Scope, 1)
	status := make(chan string, 16)
	app := func(c *core.Scope) core.Node {
		scopes <- c
		return core.View{Style: core.Style{Background: driver.RGB(0xffffff)}}
	}
	w := startTestWindow(t, app, Options{Title: "nsgo-file-dialogs", Width: 360, Height: 240})
	cx := <-scopes
	wait := func(what string, ok func() bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			var done bool
			w.onLoop(t, func() { done = ok() })
			if done {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s did not happen", what)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	notes := filepath.Join(dir, "notes.txt")
	os.WriteFile(notes, []byte("notes"), 0o644)
	next := func(what string) string {
		t.Helper()
		select {
		case s := <-status:
			return s
		case <-time.After(5 * time.Second):
			t.Fatalf("%s did not answer", what)
		}
		return ""
	}
	answer := func(path string) {
		t.Helper()
		var dlg uintptr
		wait("a file dialog", func() bool { dlg = chooserDialog(); return dlg != 0 })
		const accept, cancel = -3, -6 // GTK_RESPONSE_*
		if path == "" {
			wait("the file dialog settling", func() bool { return chooserSettled(dlg) })
			w.onLoop(t, func() { gtkDialogResponse(dlg, cancel) })
		} else {
			w.onLoop(t, func() {
				if filepath.IsAbs(path) {
					file := gFileNewForPath(cstr(path))
					gtkFileChooserSetFile(dlg, file, 0)
					gObjectUnref(file)
				}
				const save = 1 // GTK_FILE_CHOOSER_ACTION_SAVE
				if gtkFileChooserGetAction(dlg) == save {
					// The name the dialog suggested stays otherwise.
					gtkFileChooserSetCurrentName(dlg, cstr(filepath.Base(path)))
				}
			})
			// The chooser loads the folder, then selects the file.
			wait("the file dialog choosing "+path, func() bool {
				got := saveDialogDestination(dlg)
				return got == path || !filepath.IsAbs(path) && filepath.Base(got) == path
			})
			wait("the file dialog settling", func() bool { return chooserSettled(dlg) })
			w.onLoop(t, func() { gtkDialogResponse(dlg, accept) })
		}
		wait("the file dialog closing", func() bool { return chooserDialog() == 0 })
	}
	cx.Post(func() {
		cx.PickFiles(core.PickFilesOptions{Types: []string{"text/plain"}}, func(files []core.File, err error) {
			var parts []string
			for _, f := range files {
				parts = append(parts, fmt.Sprintf("%s %s %d %v", f.Name, f.MIME, f.Size, f.Path == notes))
			}
			status <- fmt.Sprint(strings.Join(parts, ","), " ", err)
		})
	})
	answer(notes)
	if s := next("the pick"); s != "notes.txt text/plain 5 true <nil>" {
		t.Errorf("picked %q", s)
	}
	folder := filepath.Join(dir, "photos")
	os.Mkdir(folder, 0o755)
	cx.Post(func() {
		cx.PickDirectories(core.PickDirectoriesOptions{}, func(dirs []core.Directory, err error) {
			var parts []string
			for _, d := range dirs {
				parts = append(parts, fmt.Sprintf("%s %v", d.Name, d.Path == folder))
			}
			status <- fmt.Sprint(strings.Join(parts, ","), " ", err)
		})
	})
	answer(folder)
	if s := next("the folder pick"); s != "photos true <nil>" {
		t.Errorf("picked %q", s)
	}
	copied := filepath.Join(exportDir, "copy.txt")
	refused := filepath.Join(exportDir, "reserved.txt")
	const refusal = "The app reserves this destination."
	cx.Post(func() {
		cx.SaveFile(core.SaveOptions{Name: "reserved.txt", Path: notes, Start: exportDir, Accept: func(path string) error {
			if path == refused {
				return fmt.Errorf("%s", refusal)
			}
			if path != copied {
				return fmt.Errorf("preflight destination %q, want %q", path, copied)
			}
			return nil
		}}, func(saved bool, path string, err error) {
			status <- fmt.Sprintf("%v %q %v", saved, path, err)
		})
	})
	var original uintptr
	wait("the save dialog", func() bool { original = chooserDialog(); return original != 0 })
	wait("the initial destination", func() bool { return saveDialogDestination(original) == refused })
	w.onLoop(t, func() { gtkDialogResponse(original, dialogAccept) })
	wait("the refusal inside the original dialog", func() bool {
		p := w.saveDialogs[original]
		return chooserDialog() == original && p != nil && gtkWidgetGetVisible(p.warning) != 0 && p.refusal.Text == refusal
	})
	if _, err := os.Stat(refused); !os.IsNotExist(err) {
		t.Fatalf("the refused destination was touched: %v", err)
	}
	select {
	case got := <-status:
		t.Fatalf("refusal completed the save: %s", got)
	default:
	}
	answer("copy.txt")
	if s := next("the save"); s != fmt.Sprintf("true %q <nil>", copied) {
		t.Errorf("saved %q", s)
	}
	if b, _ := os.ReadFile(copied); string(b) != "notes" {
		t.Errorf("the copy holds %q", b)
	}
	cx.Post(func() {
		cx.SaveFile(core.SaveOptions{Name: "cancelled.txt", Data: []byte("x")}, func(saved bool, path string, err error) { status <- fmt.Sprintf("%v %q %v", saved, path, err) })
	})
	answer("")
	if s := next("the cancelled save"); s != `false "" <nil>` {
		t.Errorf("a cancelled save answered %q", s)
	}

}
