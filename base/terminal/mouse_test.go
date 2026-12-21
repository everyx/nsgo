package terminal

import (
	"fmt"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/terminal/internal/vt"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func mouseApp(t *testing.T, preference func(*core.Scope) func() bool) (*nsgotest.App, *Terminal, *recordingConn, *Ref) {
	t.Helper()
	return mouseAppIn(t, core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}, preference)
}

func mouseAppIn(t *testing.T, env core.Environment, preference func(*core.Scope) func() bool) (*nsgotest.App, *Terminal, *recordingConn, *Ref) {
	t.Helper()
	conn := newRecordingConn()
	term, err := New(Options{Conn: conn})
	if err != nil {
		if !vt.Supported {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	t.Cleanup(func() { term.Close() })
	ref := &Ref{}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		var enabled func() bool
		if preference != nil {
			enabled = preference(cx)
		}
		return View{Terminal: term, Ref: ref, TestID: "terminal", MouseReporting: enabled,
			Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
	}, nsgotest.Size(640, 320), nsgotest.Environment(env))
	app.WaitUntil(5*time.Second, func() bool { return len(app.Query("id:terminal-screen")) == 1 && ref.v.cols > 0 })
	return app, term, conn, ref
}

func mouseAt(app *nsgotest.App, ref *Ref, col, row int) core.Point {
	var point core.Point
	app.Post(func() {
		v := ref.v
		point = core.Point{X: core.Points(v.padX + (float32(col)+.5)*v.cellW), Y: core.Points(float64(v.padY+(float32(row)+.5)*v.cellH) + v.scrollY)}
	})
	app.Settle()
	return point
}

// The marker shares the actual input queue, so an empty expected report is checked after earlier writes have drained rather than by a timing sleep.
func mouseInput(t *testing.T, app *nsgotest.App, term *Terminal, conn *recordingConn, want string) {
	t.Helper()
	const marker = "\x00mouse-input-barrier\x00"
	term.Send([]byte(marker))
	var got string
	app.WaitUntil(5*time.Second, func() bool { got += conn.take(); return strings.Contains(got, marker) })
	got = strings.TrimSuffix(got, marker)
	if got != want {
		t.Fatalf("program input = %q, want %q", got, want)
	}
}

// wheelCaptured reports whether the hit layer takes every wheel and touchpad
// scroll for a program, rather than only notches for the scrollback.
func wheelCaptured(v *nsgotest.View) bool {
	return v.Events.Has(driver.EventWheel) && !v.Props.WheelNotchesOnly
}

func mouseMode(app *nsgotest.App, term *Terminal, sequence string, capture bool) {
	term.Feed([]byte(sequence))
	app.WaitUntil(5*time.Second, func() bool { return wheelCaptured(app.Find("id:terminal-screen")) == capture })
	app.Settle()
}

// A terminal program can cancel its drag on focus-out. Linux dispatches the press gesture and the raw mouse buttons separately; exercise both.
func TestTerminalPressKeepsProgramFocus(t *testing.T) {
	if target := nsgotest.Target(); target != "" && target != "linux" {
		t.Skip("checks Linux press routing and the headless model")
	}
	app, term, conn, ref := mouseApp(t, nil)
	app.Post(ref.Focus)
	app.Settle()
	mouseMode(app, term, "\x1b[?1002h\x1b[?1004h\x1b[?1006h", true)
	const screen = "id:terminal-screen"
	from, to := mouseAt(app, ref, 8, 3), mouseAt(app, ref, 11, 4)
	for range 2 {
		app.PressAt(screen, from)
		app.MouseDownAt(screen, from, core.MouseButtonLeft)
		app.HoverAt(screen, to)
		app.MouseUpAt(screen, to, core.MouseButtonLeft)
		mouseInput(t, app, term, conn, "\x1b[<0;9;4M\x1b[<32;12;5M\x1b[<0;12;5m")
	}
	// A real focus change must still reach the program, once per edge.
	app.Post(func() { ref.v.sinkRef.Blur() })
	app.Settle()
	mouseInput(t, app, term, conn, "\x1b[O")
	app.PressAt(screen, from)
	mouseInput(t, app, term, conn, "\x1b[I")
}

func TestViewReportsRequestedMouseEvents(t *testing.T) {
	app, term, conn, ref := mouseApp(t, nil)
	mouseMode(app, term, "\x1b[?1000h\x1b[?1006h", true)
	point := mouseAt(app, ref, 25, 2)
	for _, pair := range []struct {
		button core.MouseButton
		code   int
	}{{core.MouseButtonLeft, 0}, {core.MouseButtonRight, 2}, {core.MouseButtonMiddle, 1}, {core.MouseButtonBack, 128}, {core.MouseButtonForward, 129}} {
		app.MouseDownAt("id:terminal-screen", point, pair.button)
		mouseInput(t, app, term, conn, fmt.Sprintf("\x1b[<%d;26;3M", pair.code))
		app.MouseUpAt("id:terminal-screen", point, pair.button)
		mouseInput(t, app, term, conn, fmt.Sprintf("\x1b[<%d;26;3m", pair.code))
	}
	mods := core.Modifiers{Control: true, Alt: true}
	app.MouseDownAtWith("id:terminal-screen", point, core.MouseButtonLeft, mods)
	mouseInput(t, app, term, conn, "\x1b[<24;26;3M")
	app.MouseUpAtWith("id:terminal-screen", point, core.MouseButtonLeft, mods)
	mouseInput(t, app, term, conn, "\x1b[<24;26;3m")
	// 1000 excludes motion even with a button held; 1002 includes drags, and 1003 includes hover. The encoder deduplicates within a cell.
	app.HoverAt("id:terminal-screen", mouseAt(app, ref, 2, 1))
	mouseInput(t, app, term, conn, "")
	mouseMode(app, term, "\x1b[?1000l\x1b[?1002h", true)
	point = mouseAt(app, ref, 2, 1)
	app.MouseDownAt("id:terminal-screen", point, core.MouseButtonLeft)
	mouseInput(t, app, term, conn, "\x1b[<0;3;2M")
	app.HoverAt("id:terminal-screen", mouseAt(app, ref, 3, 1))
	mouseInput(t, app, term, conn, "\x1b[<32;4;2M")
	app.MouseUpAt("id:terminal-screen", mouseAt(app, ref, 3, 1), core.MouseButtonLeft)
	mouseInput(t, app, term, conn, "\x1b[<0;4;2m")
	mouseMode(app, term, "\x1b[?1002l\x1b[?1003h", true)
	point = mouseAt(app, ref, 4, 2)
	app.HoverAt("id:terminal-screen", point)
	mouseInput(t, app, term, conn, "\x1b[<35;5;3M")
	point.X += .2
	app.HoverAt("id:terminal-screen", point)
	mouseInput(t, app, term, conn, "")
}

// TestViewWheelReportsAndAlternateScreenKeys turns a mouse wheel notch while a program asks for wheel reports or alternate-screen cursor keys: each notch sends Ghostty's three, on macOS's line and the notch of Linux, Windows, Android and browsers, a web build running as another OS included.
func TestViewWheelReportsAndAlternateScreenKeys(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("model discrete-wheel reports; real touchpad covered by TestTerminalNativeMouseAndTouchpad")
	}
	for _, tc := range []struct {
		name      string
		os        core.OS
		simulated bool
		notch     core.Points
	}{
		{"macOS", core.OSMacOS, false, 40},
		{"Linux", core.OSLinux, false, 99},
		{"Windows", core.OSWindows, false, 99},
		{"Android", core.OSAndroid, false, 99},
		{"web", core.OSWeb, false, 100},
		{"web as macOS", core.OSMacOS, true, 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, term, conn, _ := mouseAppIn(t, core.Environment{OS: tc.os, Simulated: tc.simulated, Idiom: core.IdiomDesktop}, nil)
			id := app.Find("id:terminal-screen").ID
			mouseMode(app, term, "\x1b[?1000h\x1b[?1006h", true)
			app.Wheel("id:terminal-screen", core.Point{Y: -tc.notch}, core.Modifiers{})
			// Wheel's point is the content's center; only the button/count matter here, while the mouse test checks exact cell conversion.
			const marker = "\x00wheel-barrier\x00"
			term.Send([]byte(marker))
			var got string
			app.WaitUntil(5*time.Second, func() bool { got += conn.take(); return strings.Contains(got, marker) })
			if strings.Count(got, "\x1b[<65;") != 3 {
				t.Fatalf("wheel reports = %q, want three down reports", got)
			}
			mouseMode(app, term, "\x1b[?1000l\x1b[?1049h\x1b[?1007h\x1b[?1h", true)
			app.Wheel("id:terminal-screen", core.Point{Y: tc.notch}, core.Modifiers{})
			mouseInput(t, app, term, conn, strings.Repeat("\x1bOA", 3))
			mouseMode(app, term, "\x1b[?1l", true)
			app.Wheel("id:terminal-screen", core.Point{Y: -tc.notch}, core.Modifiers{})
			mouseInput(t, app, term, conn, strings.Repeat("\x1b[B", 3))
			mouseMode(app, term, "\x1b[?1007l", false)
			mouseInput(t, app, term, conn, "")
			if got := app.Find("id:terminal-screen"); got.ID != id || wheelCaptured(got) {
				t.Fatalf("normal scrolling remounted the hit layer or kept interception: %+v", got)
			}
		})
	}
}

func TestMouseReportingPreferenceRestoresSelection(t *testing.T) {
	var enabled *core.Signal[bool]
	app, term, conn, ref := mouseApp(t, func(cx *core.Scope) func() bool { enabled = core.NewSignal(cx, true); return enabled.Get })
	mouseMode(app, term, "hello world\x1b[?1000h\x1b[?1006h", true)
	id := app.Find("id:terminal-screen").ID
	app.Post(func() { enabled.Set(false) })
	app.Settle()
	if got := app.Find("id:terminal-screen"); got.ID != id || wheelCaptured(got) {
		t.Fatal("reporting preference did not restore native scrolling in place")
	}
	point := mouseAt(app, ref, 1, 0)
	app.PressAt("id:terminal-screen", point)
	app.PressAt("id:terminal-screen", point)
	mouseInput(t, app, term, conn, "")
	var selected bool
	app.Post(func() { selected = ref.Selected() })
	app.Settle()
	if !selected {
		t.Fatal("disabling reporting did not restore selection")
	}
	app.Post(ref.Copy)
	app.Settle()
	if got := app.Clipboard; !strings.Contains(got, "hell") {
		t.Fatalf("selection after disabling reporting = %q", got)
	}
}

func TestMousePixelProtocolUsesRenderedCoordinates(t *testing.T) {
	app, term, conn, ref := mouseApp(t, nil)
	mouseMode(app, term, "\x1b[?1000h\x1b[?1006l\x1b[?1016h", true)
	point := core.Point{X: 36.25, Y: 20.25}
	var wantX, wantY int
	app.Post(func() {
		_, _, x, y := ref.v.cellAt(point)
		wantX, wantY = int(x)+1, int(y)+1
	})
	app.Settle()
	app.MouseDownAt("id:terminal-screen", point, core.MouseButtonLeft)
	const marker = "\x00pixel-barrier\x00"
	term.Send([]byte(marker))
	var got string
	app.WaitUntil(5*time.Second, func() bool { got += conn.take(); return strings.Contains(got, marker) })
	var x, y int
	if _, err := fmt.Sscanf(strings.TrimSuffix(got, marker), "\x1b[<0;%d;%dM", &x, &y); err != nil || math.Abs(float64(x-wantX)) > 1 || math.Abs(float64(y-wantY)) > 1 {
		t.Fatalf("pixel report=%q, want rendered coordinates %d,%d", got, wantX, wantY)
	}
	app.MouseUpAt("id:terminal-screen", point, core.MouseButtonLeft)
	mouseInput(t, app, term, conn, fmt.Sprintf("\x1b[<0;%d;%dm", x, y))
}

func TestShiftKeepsSelectionWhileMouseReportsEnabled(t *testing.T) {
	app, term, conn, ref := mouseApp(t, nil)
	mouseMode(app, term, "hello world\x1b[?1000h\x1b[?1006h", true)
	point := mouseAt(app, ref, 1, 0)
	app.PressAtWith("id:terminal-screen", point, core.Modifiers{Shift: true})
	app.PressAtWith("id:terminal-screen", point, core.Modifiers{Shift: true})
	mouseInput(t, app, term, conn, "")
	var selected bool
	app.Post(func() { selected = ref.Selected() })
	app.Settle()
	if !selected {
		t.Fatal("Shift did not retain selection under mouse capture")
	}
}

func TestTerminalNativeMouseAndTouchpad(t *testing.T) {
	if os.Getenv("NSGO_TEST_TARGET") != "macos" {
		t.Skip("actual AppKit mouse and touchpad acceptance")
	}
	app, term, conn, ref := mouseApp(t, nil)
	mouseMode(app, term, "\x1b[?1000h\x1b[?1006h", true)
	point := mouseAt(app, ref, 2, 1)
	app.MouseDownAt("id:terminal-screen", point, core.MouseButtonLeft)
	app.MouseUpAt("id:terminal-screen", point, core.MouseButtonLeft)
	mouseInput(t, app, term, conn, "\x1b[<0;3;2M\x1b[<0;3;2m")
	var height core.Points
	app.Post(func() { height = core.Points(ref.v.cellH) })
	app.Settle()
	app.TouchpadScroll("id:terminal-screen", core.Point{}, core.Point{Y: -2 * height})
	const marker = "\x00native-wheel-barrier\x00"
	term.Send([]byte(marker))
	var got string
	app.WaitUntil(5*time.Second, func() bool { got += conn.take(); return strings.Contains(got, marker) })
	if strings.Count(got, "\x1b[<65;") != 2 {
		t.Fatalf("native touchpad reports = %q", got)
	}
	mouseMode(app, term, "\x1b[?1000l\x1b[?1049h\x1b[?1007h\x1b[?1h", true)
	app.TouchpadScroll("id:terminal-screen", core.Point{}, core.Point{Y: 2 * height})
	mouseInput(t, app, term, conn, strings.Repeat("\x1bOA", 2))
	term.Feed([]byte("\x1b[HMouse buttons and precision wheel reached the session.\r\n"))
	app.Settle()
	app.Screenshot("terminal-mouse/native")
}

// TestScrollbackWheelStepsLinesByMultiplier turns a mouse wheel over the main screen's scrollback: each notch moves it Ghostty's three lines, or as many as MouseScrollMultiplier.Discrete says, on macOS's line and the notch of Linux, Windows, Android and browsers, a web build running as another OS included, while a touchpad's scrolls stay with the native scroll layer.
func TestScrollbackWheelStepsLinesByMultiplier(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("models discrete wheel notches")
	}
	for _, tc := range []struct {
		name      string
		os        core.OS
		simulated bool
		notch     core.Points
		discrete  float64
		want      int
	}{
		{"macOS default", core.OSMacOS, false, 40, 0, 3},
		{"macOS one", core.OSMacOS, false, 40, 1, 1},
		{"Linux default", core.OSLinux, false, 99, 0, 3},
		{"Linux five", core.OSLinux, false, 99, 5, 5},
		{"Windows default", core.OSWindows, false, 99, 0, 3},
		{"Android default", core.OSAndroid, false, 99, 0, 3},
		{"web default", core.OSWeb, false, 100, 0, 3},
		{"web two", core.OSWeb, false, 100, 2, 2},
		{"web as macOS", core.OSMacOS, true, 100, 0, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			term, err := New(Options{Conn: newRecordingConn()})
			if err != nil {
				if !vt.Supported {
					t.Skip(err)
				}
				t.Fatal(err)
			}
			t.Cleanup(func() { term.Close() })
			ref := &Ref{}
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				return View{Terminal: term, Ref: ref, TestID: "terminal", MouseScrollMultiplier: MouseScrollMultiplier{Discrete: tc.discrete},
					Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
			}, nsgotest.Size(640, 320), nsgotest.Environment(core.Environment{OS: tc.os, Simulated: tc.simulated, Idiom: core.IdiomDesktop}))
			term.Feed([]byte(strings.Repeat("line\r\n", 200)))
			app.WaitUntil(5*time.Second, func() bool { return ref.v != nil && ref.v.rows > 0 && ref.v.content.GetUntracked() > 400 })
			app.Settle()
			offset := func() int {
				term.mu.Lock()
				defer term.mu.Unlock()
				return int(term.term.Scrollbar().Offset)
			}
			screen := app.Find("id:terminal-screen")
			if !screen.Events.Has(driver.EventWheel) || !screen.Props.WheelNotchesOnly {
				t.Fatalf("the scrollback's hit layer takes events %v, notches only %v; want notches only", screen.Events, screen.Props.WheelNotchesOnly)
			}
			bottom := offset()
			app.Wheel("id:terminal-screen", core.Point{Y: tc.notch}, core.Modifiers{})
			app.WaitUntil(5*time.Second, func() bool { return offset() != bottom })
			if got := bottom - offset(); got != tc.want {
				t.Fatalf("a notch up scrolled %d lines, want %d", got, tc.want)
			}
			app.Settle()
			if y := app.Find("id:terminal-scroll").Offset.Y; math.Abs(float64(y)-float64(offset())*float64(ref.v.cellH)) > .5 {
				t.Fatalf("the scroll layer is at %v, want row %d", y, offset())
			}
			app.Wheel("id:terminal-screen", core.Point{Y: -tc.notch}, core.Modifiers{})
			app.WaitUntil(5*time.Second, func() bool { return offset() == bottom })
		})
	}
}

func TestScrollbackPassesNotchesPastItsEdgesToThePage(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("models discrete wheel notches")
	}
	term, err := New(Options{Conn: newRecordingConn()})
	if err != nil {
		if !vt.Supported {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	t.Cleanup(func() { term.Close() })
	ref := &Ref{}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.Scroll{TestID: "page", Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}, Children: []core.Node{
			core.View{Style: core.Style{Height: core.Pt(200)}},
			View{Terminal: term, Ref: ref, TestID: "terminal", Style: core.Style{Width: core.Pct(100), Height: core.Pt(240)}},
			core.View{Style: core.Style{Height: core.Pt(400)}},
		}}
	}, nsgotest.Size(640, 320), nsgotest.Environment(core.Environment{OS: core.OSLinux, Idiom: core.IdiomDesktop}))
	term.Feed([]byte(strings.Repeat("line\r\n", 200)))
	app.WaitUntil(5*time.Second, func() bool { return ref.v != nil && ref.v.rows > 0 && ref.v.content.GetUntracked() > 400 })
	app.Settle()
	offset := func() int {
		term.mu.Lock()
		defer term.mu.Unlock()
		return int(term.term.Scrollbar().Offset)
	}
	page := func() core.Points { return app.Find("id:page").Offset.Y }
	bottom := offset()

	// At the screen, a notch down goes on to the page.
	app.Wheel("id:terminal-screen", core.Point{Y: -99}, core.Modifiers{})
	app.Settle()
	if offset() != bottom || page() <= 0 {
		t.Fatalf("a notch down at the screen left the scrollback at row %d (from %d) and the page at %v; want the page to scroll", offset(), bottom, page())
	}
	below := page()

	// A notch up the scrollback takes, leaving the page.
	app.Wheel("id:terminal-screen", core.Point{Y: 99}, core.Modifiers{})
	app.WaitUntil(5*time.Second, func() bool { return offset() != bottom })
	app.Settle()
	if page() != below {
		t.Fatalf("a notch the scrollback took moved the page from %v to %v", below, page())
	}

	// At the scrollback's top, a notch up goes on to the page.
	term.mu.Lock()
	term.term.ScrollToTop()
	term.redraw()
	term.mu.Unlock()
	app.Settle()
	app.Wheel("id:terminal-screen", core.Point{Y: 99}, core.Modifiers{})
	app.Settle()
	if offset() != 0 || page() >= below {
		t.Fatalf("a notch up at the scrollback's top left it at row %d and the page at %v (from %v); want the page to scroll up", offset(), page(), below)
	}
}

func TestWheelStepsPreserveFractionAndDirection(t *testing.T) {
	var pending float64
	for _, tc := range []struct {
		delta float64
		want  int
	}{{.4, 0}, {.4, 0}, {.4, 1}, {-.5, 0}, {-.8, -1}, {2.7, 2}} {
		if got := wheelSteps(&pending, tc.delta); got != tc.want {
			t.Fatalf("delta %v: got %d want %d, residual %v", tc.delta, got, tc.want, pending)
		}
	}
}

func TestMouseShapeCursorMapping(t *testing.T) {
	if len(mouseShapeCursors) != len(shapeNames) {
		t.Fatalf("mouseShapeCursors has %d entries, shapeNames has %d", len(mouseShapeCursors), len(shapeNames))
	}
	for shape, got := range mouseShapeCursors {
		if got == core.CursorAuto {
			t.Errorf("shape %d (%q) mapped to CursorAuto", shape, shapeNames[shape])
		}
	}
	for _, tc := range []struct {
		shape int
		want  core.Cursor
	}{
		{vt.MouseShapeDefault, core.CursorDefault},
		{vt.MouseShapeContextMenu, core.CursorDefault},
		{vt.MouseShapeHelp, core.CursorHelp},
		{vt.MouseShapePointer, core.CursorPointer},
		{vt.MouseShapeProgress, core.CursorProgress},
		{vt.MouseShapeWait, core.CursorWait},
		{vt.MouseShapeCell, core.CursorCrosshair},
		{vt.MouseShapeCrosshair, core.CursorCrosshair},
		{vt.MouseShapeText, core.CursorText},
		{vt.MouseShapeVerticalText, core.CursorText},
		{vt.MouseShapeAlias, core.CursorDefault},
		{vt.MouseShapeCopy, core.CursorDefault},
		{vt.MouseShapeMove, core.CursorMove},
		{vt.MouseShapeNoDrop, core.CursorNotAllowed},
		{vt.MouseShapeNotAllowed, core.CursorNotAllowed},
		{vt.MouseShapeGrab, core.CursorGrab},
		{vt.MouseShapeGrabbing, core.CursorGrabbing},
		{vt.MouseShapeAllScroll, core.CursorMove},
		{vt.MouseShapeColResize, core.CursorColResize},
		{vt.MouseShapeRowResize, core.CursorRowResize},
		{vt.MouseShapeNResize, core.CursorRowResize},
		{vt.MouseShapeEResize, core.CursorColResize},
		{vt.MouseShapeSResize, core.CursorRowResize},
		{vt.MouseShapeWResize, core.CursorColResize},
		{vt.MouseShapeNEResize, core.CursorNeswResize},
		{vt.MouseShapeNWResize, core.CursorNwseResize},
		{vt.MouseShapeSEResize, core.CursorNwseResize},
		{vt.MouseShapeSWResize, core.CursorNeswResize},
		{vt.MouseShapeEWResize, core.CursorColResize},
		{vt.MouseShapeNSResize, core.CursorRowResize},
		{vt.MouseShapeNESWResize, core.CursorNeswResize},
		{vt.MouseShapeNWSEResize, core.CursorNwseResize},
		{vt.MouseShapeZoomIn, core.CursorZoomIn},
		{vt.MouseShapeZoomOut, core.CursorZoomOut},
		{-1, core.CursorText},
		{len(mouseShapeCursors), core.CursorText},
	} {
		if got := mouseShapeCursor(tc.shape); got != tc.want {
			t.Errorf("mouseShapeCursor(%d) = %v, want %v", tc.shape, got, tc.want)
		}
	}
}

func TestViewAppliesOSC22MouseShape(t *testing.T) {
	app, term, _, ref := mouseApp(t, nil)
	const screen = "id:terminal-screen"
	waitCursor := func(want core.Cursor) {
		t.Helper()
		app.WaitUntil(5*time.Second, func() bool {
			return app.CursorAt(screen).Cursor == want
		})
	}

	id := app.Find(screen).ID
	waitCursor(core.CursorText)

	// Every OSC 22 shape updates hitView's cursor in place without remounting.
	for shape, name := range shapeNames {
		term.Feed([]byte("\x1b]22;" + name + "\x1b\\"))
		want := mouseShapeCursors[shape]
		waitCursor(want)
		if got := app.Find(screen); got.ID != id || got.Style.Cursor != want {
			t.Fatalf("OSC 22 %q: id=%d (want %d), cursor=%v (want %v)", name, got.ID, id, got.Style.Cursor, want)
		}
	}

	// Empty OSC 22 resets the cursor back to text.
	term.Feed([]byte("\x1b]22;wait\x1b\\"))
	waitCursor(core.CursorWait)
	term.Feed([]byte("\x1b]22;\x1b\\"))
	waitCursor(core.CursorText)

	// Hovered links keep CursorPointer precedence and restore the program's
	// current shape when leaving the link.
	term.Feed([]byte("\x1b[Hhttps://example.com plain\x1b]22;wait\x1b\\"))
	waitCursor(core.CursorWait)

	mods := core.Modifiers{Control: true, Platform: true}
	move := func(col, row int, held core.Modifiers) {
		p := mouseAt(app, ref, col, row)
		app.Post(func() { ref.v.mouseMove(core.MouseEvent{Position: p, Modifiers: held}) })
		app.Settle()
	}

	// Plain hover without the link modifier keeps the program's shape.
	move(2, 0, core.Modifiers{})
	if got := app.CursorAt(screen).Cursor; got != core.CursorWait {
		t.Fatalf("plain hover over link: cursor=%v, want %v", got, core.CursorWait)
	}

	// Armed link hover overrides the program's shape with CursorPointer.
	move(2, 0, mods)
	waitCursor(core.CursorPointer)

	// Program shape changes while armed on a link take effect once leaving it.
	term.Feed([]byte("\x1b]22;crosshair\x1b\\"))
	app.Settle()
	if got := app.CursorAt(screen).Cursor; got != core.CursorPointer {
		t.Fatalf("armed hover after OSC 22 change: cursor=%v, want %v", got, core.CursorPointer)
	}

	move(22, 0, mods)
	waitCursor(core.CursorCrosshair)

	// Re-arming and leaving via MouseLeave also restores the program's shape.
	move(2, 0, mods)
	waitCursor(core.CursorPointer)
	app.Post(func() { ref.v.mouseLeave(core.MouseEvent{}) })
	app.Settle()
	waitCursor(core.CursorCrosshair)

	if got := app.Find(screen).ID; got != id {
		t.Fatalf("hitView remounted during OSC 22 updates: id=%d, want %d", got, id)
	}
}

// TestViewLinkHoverFollowsModifierKeys presses and releases the link
// modifier under a resting pointer without moving it: the hovered link arms
// and unarms at once, lying over the program's cursor shape again after.
func TestViewLinkHoverFollowsModifierKeys(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  core.Environment
	}{
		{"command", core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}},
		{"control", core.Environment{OS: core.OSLinux, Idiom: core.IdiomDesktop}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, term, _, ref := mouseAppIn(t, tc.env, nil)
			const screen = "id:terminal-screen"
			waitCursor := func(want core.Cursor) {
				t.Helper()
				app.WaitUntil(5*time.Second, func() bool { return app.CursorAt(screen).Cursor == want })
			}
			term.Feed([]byte("\x1b[Hhttps://example.com plain\x1b]22;wait\x1b\\"))
			waitCursor(core.CursorWait)
			app.HoverAt(screen, mouseAt(app, ref, 2, 0))
			waitCursor(core.CursorWait)

			// mod is Command on Apple keyboards and Control elsewhere, as
			// opensLinks reads them.
			app.KeyDown("mod")
			waitCursor(core.CursorPointer)
			app.WaitUntil(5*time.Second, func() bool { return ref.v.linkOn.GetUntracked() })
			app.KeyUp("mod")
			waitCursor(core.CursorWait)
			app.WaitUntil(5*time.Second, func() bool { return !ref.v.linkOn.GetUntracked() })
		})
	}
}

func TestViewMouseTrackingDefaultCursor(t *testing.T) {
	app, term, _, ref := mouseApp(t, nil)
	const screen = "id:terminal-screen"
	waitCursor := func(want core.Cursor) {
		t.Helper()
		app.WaitUntil(5*time.Second, func() bool {
			return app.CursorAt(screen).Cursor == want
		})
	}

	id := app.Find(screen).ID
	waitCursor(core.CursorText)

	// Pi's fullscreen sequence switches the pointer to the default arrow, and
	// its disable sequence restores the text I-beam.
	term.Feed([]byte("\x1b[?1049h\x1b[?1000h\x1b[?1002h\x1b[?1003h\x1b[?1004h\x1b[?1006h"))
	waitCursor(core.CursorDefault)
	term.Feed([]byte("\x1b[?1006l\x1b[?1004l\x1b[?1003l\x1b[?1002l\x1b[?1000l\x1b[?1049l"))
	waitCursor(core.CursorText)

	// Single mouse modes (?1000 and ?9) and overlapping modes keep CursorDefault
	// until the last mouse tracking mode is disabled.
	term.Feed([]byte("\x1b[?9h"))
	waitCursor(core.CursorDefault)
	term.Feed([]byte("\x1b[?9l"))
	waitCursor(core.CursorText)

	term.Feed([]byte("\x1b[?1000h\x1b[?1002h"))
	waitCursor(core.CursorDefault)
	term.Feed([]byte("\x1b[?1002l"))
	app.Settle()
	if got := app.CursorAt(screen).Cursor; got != core.CursorDefault {
		t.Fatalf("disabling ?1002 while ?1000 stays active: cursor=%v, want %v", got, core.CursorDefault)
	}
	term.Feed([]byte("\x1b[?1000l"))
	waitCursor(core.CursorText)

	// Explicit OSC 22 shapes override while tracking is active, and an empty
	// OSC 22 reset restores CursorDefault while tracking vs CursorText off.
	term.Feed([]byte("\x1b[?1000h\x1b[?1006h"))
	waitCursor(core.CursorDefault)
	term.Feed([]byte("\x1b]22;pointer\x1b\\"))
	waitCursor(core.CursorPointer)
	term.Feed([]byte("\x1b]22;wait\x1b\\"))
	waitCursor(core.CursorWait)
	term.Feed([]byte("\x1b]22;text\x1b\\"))
	waitCursor(core.CursorText)
	term.Feed([]byte("\x1b]22;\x1b\\"))
	waitCursor(core.CursorDefault)

	// Hovered links keep CursorPointer precedence over mouse tracking's
	// CursorDefault and restore the effective shape on unhover or leave.
	term.Feed([]byte("\x1b[Hhttps://example.com plain"))
	app.Settle()
	mods := core.Modifiers{Control: true, Platform: true}
	move := func(col, row int, held core.Modifiers) {
		p := mouseAt(app, ref, col, row)
		app.Post(func() { ref.v.mouseMove(core.MouseEvent{Position: p, Modifiers: held}) })
		app.Settle()
	}

	move(2, 0, core.Modifiers{})
	if got := app.CursorAt(screen).Cursor; got != core.CursorDefault {
		t.Fatalf("plain hover over link while tracking: cursor=%v, want %v", got, core.CursorDefault)
	}
	move(2, 0, mods)
	waitCursor(core.CursorPointer)
	move(22, 0, mods)
	waitCursor(core.CursorDefault)

	// Disabling mouse tracking while armed on a link takes effect upon leaving.
	move(2, 0, mods)
	waitCursor(core.CursorPointer)
	term.Feed([]byte("\x1b[?1006l\x1b[?1000l"))
	app.Settle()
	if got := app.CursorAt(screen).Cursor; got != core.CursorPointer {
		t.Fatalf("armed link after disabling tracking: cursor=%v, want %v", got, core.CursorPointer)
	}
	app.Post(func() { ref.v.mouseLeave(core.MouseEvent{}) })
	app.Settle()
	waitCursor(core.CursorText)

	// Empty OSC 22 reset with tracking off restores CursorText.
	term.Feed([]byte("\x1b]22;wait\x1b\\"))
	waitCursor(core.CursorWait)
	term.Feed([]byte("\x1b]22;\x1b\\"))
	waitCursor(core.CursorText)

	if got := app.Find(screen).ID; got != id {
		t.Fatalf("hitView remounted during mouse tracking cursor updates: id=%d, want %d", got, id)
	}
}
