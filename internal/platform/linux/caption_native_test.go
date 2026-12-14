//go:build linux && !android

package linux

import (
	"os"
	"testing"
	"time"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/caption"
)

// TestWindowConstraintsHiddenTitleBarButtons opens a window with its title bar hidden: it keeps GTK's client-side frame with a titlebar that never shows, reports the bar and NSGo's caption buttons, lights the button under the pointer, leaves a button its constraints disable alone, maximizes and restores from the maximize button where a window manager runs, takes the buttons away when the app hides them, and closes from the close button.
func TestWindowConstraintsHiddenTitleBarButtons(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	var (
		getDecorated func(uintptr) int32
		getTitlebar  func(uintptr) uintptr
		hasCSSClass  func(uintptr, *byte) int32
		setString    func(uintptr, *byte, *byte, uintptr)
	)
	purego.RegisterLibFunc(&getDecorated, gtkLib, "gtk_window_get_decorated")
	purego.RegisterLibFunc(&getTitlebar, gtkLib, "gtk_window_get_titlebar")
	purego.RegisterLibFunc(&hasCSSClass, gtkLib, "gtk_widget_has_css_class")
	purego.RegisterLibFunc(&setString, gobjectLib, "g_object_set")
	app := func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(360), Height: core.Pt(240), Background: driver.RGB(0xffffff)}}
	}
	var prevLayout string
	var layoutChanged bool
	// Register before startTestWindow so LIFO cleanup runs after the window has
	// closed and the shared GTK thread is idle on testWindowCalls; this test
	// presses the close button before returning, which stops w.run() before
	// cleanup runs and would make w.onLoop time out.
	t.Cleanup(func() {
		if !layoutChanged {
			return
		}
		restored := make(chan struct{})
		restore := func() {
			defer close(restored)
			if settings := gtkSettingsGetDefault(); settings != 0 {
				setString(settings, cstr("gtk-decoration-layout"), cstr(prevLayout), 0)
			}
		}
		select {
		case testWindowCalls() <- restore:
		case <-time.After(10 * time.Second):
			t.Error("the GTK thread did not accept decoration-layout cleanup")
			return
		}
		select {
		case <-restored:
		case <-time.After(10 * time.Second):
			t.Error("the GTK thread did not finish decoration-layout cleanup")
		}
	})
	w := startTestWindow(t, app, Options{Title: "nsgo-caption-buttons", Width: 360, Height: 240, TitleBar: driver.TitleBarHidden})
	w.onLoop(t, func() {
		prevLayout = settingString(gtkSettingsGetDefault(), "gtk-decoration-layout")
		setString(gtkSettingsGetDefault(), cstr("gtk-decoration-layout"), cstr(":minimize,maximize,close"), 0)
		layoutChanged = true
	})

	var width driver.Points
	for end := time.Now().Add(5 * time.Second); width < 200; time.Sleep(10 * time.Millisecond) {
		w.onLoop(t, func() { width = driver.Points(gtkWidgetGetWidth(w.surface)) })
		if time.Now().After(end) {
			t.Fatalf("the surface is %v wide", width)
		}
	}
	// center is b's center in the surface as wide as it is now, called on the loop.
	center := func(b caption.Button) driver.Point {
		width := driver.Points(gtkWidgetGetWidth(w.surface))
		for i, c := range caption.Buttons {
			if c == b {
				return driver.Point{X: width - caption.Margin - driver.Points(i)*(caption.ButtonSize+caption.ButtonGap) - caption.ButtonSize/2, Y: caption.DefaultHeight / 2}
			}
		}
		return driver.Point{}
	}
	w.onLoop(t, func() {
		if getDecorated(w.win) == 0 {
			t.Error("a hidden title bar undecorates the window")
		}
		if bar := getTitlebar(w.win); bar == 0 || gtkWidgetGetVisible(bar) != 0 {
			t.Error("a hidden title bar has no titlebar of its own, or shows it")
		}
		if hasCSSClass(w.win, cstr("csd")) == 0 && hasCSSClass(w.win, cstr("solid-csd")) == 0 {
			t.Error("a hidden title bar's window has no client-side frame")
		}
		want := driver.Edges{Top: caption.DefaultHeight, Right: caption.Right(driver.WindowControlsDefault)}
		if got := w.environment().TitleBar; got != want {
			t.Errorf("TitleBar=%+v, want %+v", got, want)
		}
	})

	// hover moves the pointer to b, or to the bar's left end for None.
	hover := func(b caption.Button) caption.Button {
		var got caption.Button
		w.onLoop(t, func() {
			p := driver.Point{X: 40, Y: 16}
			if b != caption.None {
				p = center(b)
			}
			motionCallback(0, float64(p.X), float64(p.Y), w.handle)
			got = w.caption.hover
		})
		return got
	}
	if got := hover(caption.Close); got != caption.Close {
		t.Errorf("over the close button lights %v", got)
	}
	if got := hover(caption.None); got != caption.None {
		t.Errorf("away from the buttons lights %v", got)
	}

	press := func(b caption.Button) {
		var p driver.Point
		w.onLoop(t, func() { p = center(b); w.pointerDown(p, 1, 0, 0, 1) })
		w.onLoop(t, func() { w.pointerUp(p) })
	}
	w.onLoop(t, func() { w.setConstraints(driver.WindowConstraints{NoMinimize: true}) })
	if got := hover(caption.Minimize); got != caption.None {
		t.Errorf("a disabled minimize button lights as %v", got)
	}
	w.onLoop(t, func() { w.setConstraints(driver.WindowConstraints{}) })

	maximized := func(want bool) bool {
		var got bool
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			w.onLoop(t, func() { got = gtkWindowIsMaximized(w.win) != 0 })
			if got == want {
				return true
			}
		}
		return false
	}
	press(caption.Maximize)
	switch {
	case maximized(true):
		w.onLoop(t, func() {
			if !w.environment().Maximized {
				t.Error("the maximize button maximized the window, which does not say so")
			}
		})
		press(caption.Maximize)
		if !maximized(false) {
			t.Error("the maximize button did not restore the window")
		}
	case os.Getenv("NSGO_REQUIRE_WINDOW_MANAGER") == "1":
		t.Error("the maximize button did not maximize the window")
	default:
		t.Log("no window manager maximized the window")
	}

	w.onLoop(t, func() {
		w.windowCommand(&driver.WindowCommand{Action: driver.WindowSetControls, Controls: driver.WindowControls{Hidden: true}})
		if got := w.environment().TitleBar; got.Right != 0 {
			t.Errorf("TitleBar with the buttons hidden=%+v", got)
		}
	})
	if got := hover(caption.Close); got != caption.None {
		t.Errorf("hidden buttons light %v", got)
	}
	w.onLoop(t, func() {
		w.windowCommand(&driver.WindowCommand{Action: driver.WindowSetControls, Controls: driver.WindowControls{}})
	})

	press(caption.Close)
	// The loop stops as the window closes, so its state is read as the test's cleanup reads it.
	for end := time.Now().Add(3 * time.Second); !w.closing.Load(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the close button did not close the window")
		}
	}
}

// TestHiddenTitleBarDecorationLayout verifies that a hidden title bar follows
// GtkSettings:gtk-decoration-layout live, placing buttons on the left or right,
// filtering unknown tokens, and reporting both Left and Right TitleBar insets (#3749).
func TestHiddenTitleBarDecorationLayout(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	var setString func(uintptr, *byte, *byte, uintptr)
	purego.RegisterLibFunc(&setString, gobjectLib, "g_object_set")

	w := startTestWindow(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(360), Height: core.Pt(240)}}
	}, Options{Title: "nsgo-caption-layout", Width: 360, Height: 240, TitleBar: driver.TitleBarHidden})

	var width driver.Points
	for end := time.Now().Add(5 * time.Second); width < 200; time.Sleep(10 * time.Millisecond) {
		w.onLoop(t, func() { width = driver.Points(gtkWidgetGetWidth(w.surface)) })
		if time.Now().After(end) {
			t.Fatalf("the surface is %v wide", width)
		}
	}

	var prevLayout string
	w.onLoop(t, func() {
		prevLayout = settingString(gtkSettingsGetDefault(), "gtk-decoration-layout")
	})
	t.Cleanup(func() {
		w.onLoop(t, func() {
			if settings := gtkSettingsGetDefault(); settings != 0 {
				setString(settings, cstr("gtk-decoration-layout"), cstr(prevLayout), 0)
			}
		})
	})

	// Close alone on the left ("close:").
	w.onLoop(t, func() {
		setString(gtkSettingsGetDefault(), cstr("gtk-decoration-layout"), cstr("close:"), 0)
		want := driver.Edges{Top: caption.DefaultHeight, Left: caption.Span(driver.WindowControlsDefault, 1), Right: 0}
		if got := w.environment().TitleBar; got != want {
			t.Errorf("close: TitleBar = %+v, want %+v", got, want)
		}
		if got := w.captionAt(driver.Point{X: caption.Margin + caption.ButtonSize/2, Y: caption.DefaultHeight / 2}); got != caption.Close {
			t.Errorf("close: left hit = %v, want Close", got)
		}
		if got := w.captionAt(driver.Point{X: width - caption.Margin - caption.ButtonSize/2, Y: caption.DefaultHeight / 2}); got != caption.None {
			t.Errorf("close: right hit = %v, want None", got)
		}
	})

	// Unknown token + Close alone on the right ("appmenu:close").
	w.onLoop(t, func() {
		setString(gtkSettingsGetDefault(), cstr("gtk-decoration-layout"), cstr("appmenu:close"), 0)
		want := driver.Edges{Top: caption.DefaultHeight, Left: 0, Right: caption.Span(driver.WindowControlsDefault, 1)}
		if got := w.environment().TitleBar; got != want {
			t.Errorf("appmenu:close TitleBar = %+v, want %+v", got, want)
		}
		if got := w.captionAt(driver.Point{X: caption.Margin + caption.ButtonSize/2, Y: caption.DefaultHeight / 2}); got != caption.None {
			t.Errorf("appmenu:close left hit = %v, want None", got)
		}
		if got := w.captionAt(driver.Point{X: width - caption.Margin - caption.ButtonSize/2, Y: caption.DefaultHeight / 2}); got != caption.Close {
			t.Errorf("appmenu:close right hit = %v, want Close", got)
		}
	})

	// Both sides populated ("close:minimize,maximize").
	w.onLoop(t, func() {
		setString(gtkSettingsGetDefault(), cstr("gtk-decoration-layout"), cstr("close:minimize,maximize"), 0)
		want := driver.Edges{
			Top:   caption.DefaultHeight,
			Left:  caption.Span(driver.WindowControlsDefault, 1),
			Right: caption.Span(driver.WindowControlsDefault, 2),
		}
		if got := w.environment().TitleBar; got != want {
			t.Errorf("close:minimize,maximize TitleBar = %+v, want %+v", got, want)
		}
		if got := w.captionAt(driver.Point{X: caption.Margin + caption.ButtonSize/2, Y: caption.DefaultHeight / 2}); got != caption.Close {
			t.Errorf("both-sides left hit = %v, want Close", got)
		}
		if got := w.captionAt(driver.Point{X: width - caption.Margin - caption.ButtonSize/2, Y: caption.DefaultHeight / 2}); got != caption.Maximize {
			t.Errorf("both-sides rightmost hit = %v, want Maximize", got)
		}
	})
}

// TestHiddenTitleBarNativeThemeAppearance verifies that Linux caption buttons
// take their foreground from GTK's active theme rather than Windows' hardcoded
// grays or close-button red hover fill (#3748).
func TestHiddenTitleBarNativeThemeAppearance(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	w := startTestWindow(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(240), Height: core.Pt(160)}}
	}, Options{Title: "nsgo-caption-theme", Width: 240, Height: 160, TitleBar: driver.TitleBarHidden, Appearance: driver.AppearanceDark})

	t.Cleanup(func() {
		w.onLoop(t, func() { w.setAppearance(driver.AppearanceSystem) })
	})

	w.onLoop(t, func() {
		dark := w.captionPalette()
		if dark.fg == 0x717171ff || dark.fg == 0xb7b7b7ff {
			t.Errorf("dark caption fg = %#08x, must come from GTK theme rather than Windows gray", uint32(dark.fg))
		}
		hover := dark.background(driver.WindowControlsDefault, true, false, true, false)
		if hover == 0xe81123ff {
			t.Errorf("close hover background = %#08x, must not use Windows red #e81123", uint32(hover))
		}
		w.setAppearance(driver.AppearanceLight)
		light := w.captionPalette()
		if light.fg == 0x717171ff || light.fg == 0xb7b7b7ff {
			t.Errorf("light caption fg = %#08x, must come from GTK theme rather than Windows gray", uint32(light.fg))
		}
	})
}

// TestWindowConstraintsCaptionFade hovers the close button of a hidden-title-bar
// window and checks the pill fades to its hover color: a non-rest response
// on the way, no overshoot past the target, and the exact target color once
// the fade settles. The pill is sampled below its glyph, over the white app.
func TestWindowConstraintsCaptionFade(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	var setString func(uintptr, *byte, *byte, uintptr)
	purego.RegisterLibFunc(&setString, gobjectLib, "g_object_set")
	var prevLayout string
	var layoutChanged bool
	// Registered before startTestWindow, as in
	// TestWindowConstraintsHiddenTitleBarButtons, so restoration runs after
	// the window has closed.
	t.Cleanup(func() {
		if !layoutChanged {
			return
		}
		restored := make(chan struct{})
		restore := func() {
			defer close(restored)
			if settings := gtkSettingsGetDefault(); settings != 0 {
				setString(settings, cstr("gtk-decoration-layout"), cstr(prevLayout), 0)
			}
		}
		select {
		case testWindowCalls() <- restore:
		case <-time.After(10 * time.Second):
			t.Error("the GTK thread did not accept decoration-layout cleanup")
			return
		}
		select {
		case <-restored:
		case <-time.After(10 * time.Second):
			t.Error("the GTK thread did not finish decoration-layout cleanup")
		}
	})
	w := startTestWindow(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(360), Height: core.Pt(240), Background: driver.RGB(0xffffff)}}
	}, Options{Title: "nsgo-caption-fade", Width: 360, Height: 240, TitleBar: driver.TitleBarHidden})
	w.onLoop(t, func() {
		w.envPin = func(env driver.Environment) driver.Environment {
			env.ReduceMotion = false
			return env
		}
		prevLayout = settingString(gtkSettingsGetDefault(), "gtk-decoration-layout")
		setString(gtkSettingsGetDefault(), cstr("gtk-decoration-layout"), cstr(":minimize,maximize,close"), 0)
		layoutChanged = true
	})

	center := func() driver.Point {
		width := driver.Points(gtkWidgetGetWidth(w.surface))
		return driver.Point{X: width - caption.Margin - caption.ButtonSize/2, Y: caption.DefaultHeight / 2}
	}
	// sample reads the pill pixel below the close glyph, on the loop.
	sample := func() [4]int {
		var px [4]int
		w.onLoop(t, func() {
			c := center()
			x, y := float32(c.X), float32(c.Y+9)
			paintable := gtkWidgetPaintableNew(w.surface)
			defer gObjectUnref(paintable)
			snap := gtkSnapshotNew()
			gtkSnapshotTranslate(snap, &graphenePoint{-x, -y})
			gdkPaintableSnapshot(paintable, snap, float64(gtkWidgetGetWidth(w.surface)), float64(gtkWidgetGetHeight(w.surface)))
			node := gtkSnapshotFreeToNode(snap)
			if node == 0 {
				return
			}
			defer gskRenderNodeUnref(node)
			pixels, _ := renderNodePixels(t, node, 16, 16)
			px = [4]int{int(pixels[2]), int(pixels[1]), int(pixels[0]), int(pixels[3])} // cairo ARGB32 memory order is B,G,R,A
		})
		return px
	}
	// composite is target over the white app behind the pill.
	composite := func(target driver.Color) [3]int {
		var out [3]int
		ch := captionChannels(target)
		for i := range 3 {
			out[i] = (ch[i]*ch[3] + 255*(255-ch[3]) + 127) / 255
		}
		return out
	}

	// Poll until the window has painted and the close fade has been seen at rest.
	var rest [4]int
	var restWant [3]int
	var target driver.Color
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		w.onLoop(t, func() {
			if f := w.caption.fades[caption.Close]; f.seen {
				target = f.toBg
			}
		})
		if target != 0 {
			restWant = composite(target)
			rest = sample()
			ok := true
			if rest[3] == 0 {
				ok = false
			}
			for i := range 3 {
				if d := rest[i] - restWant[i]; d < -2 || d > 2 {
					ok = false
				}
			}
			if ok {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("rest pill pixel %v never matched composite of %#08x over white %v", rest, uint32(target), restWant)
		}
	}

	w.onLoop(t, func() {
		c := center()
		motionCallback(0, float64(c.X), float64(c.Y), w.handle)
	})
	var hoverWant [3]int
	var hoverBg driver.Color
	w.onLoop(t, func() {
		hoverBg = w.caption.fades[caption.Close].toBg
		hoverWant = composite(hoverBg)
	})
	responded := false
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		got := sample()
		if got[3] == 0 {
			continue // a snapshot taken before the surface repainted paints nothing there
		}
		for i := range 3 {
			lo, hi := rest[i], hoverWant[i]
			if lo > hi {
				lo, hi = hi, lo
			}
			if got[i] < lo-1 || got[i] > hi+1 {
				t.Errorf("pill pixel %v overshoots rest %v / hover %v toward %#08x channel", got, rest, hoverWant, uint32(hoverBg))
				break
			}
		}
		if got != rest {
			responded = true
		}
		var active bool
		w.onLoop(t, func() { active = w.caption.fades[caption.Close].active })
		if !active {
			break
		}
	}
	if !responded {
		t.Error("hovering the close button never faded its pill from rest")
	}
	// Settled: poll until the pill shows the hover target. A real pointer
	// leave/enter on a crowded display can clear the synthetic hover, so
	// re-issue the motion while polling instead of trusting one sample.
	var settled [4]int
	matched := false
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		var hover caption.Button
		w.onLoop(t, func() {
			hover = w.caption.hover
			if hover == caption.Close {
				hoverWant = composite(w.caption.fades[caption.Close].toBg)
			}
		})
		if hover != caption.Close {
			w.onLoop(t, func() {
				c := center()
				motionCallback(0, float64(c.X), float64(c.Y), w.handle)
			})
			continue
		}
		settled = sample()
		if settled[3] == 0 {
			continue
		}
		matched = true
		for i := range 3 {
			if d := settled[i] - hoverWant[i]; d < -1 || d > 1 {
				matched = false
			}
		}
		if matched {
			break
		}
	}
	if !matched {
		t.Errorf("settled pill pixel %v never reached hover target %v (±1 per channel)", settled[:3], hoverWant)
	}
}
