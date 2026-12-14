//go:build linux && !android

package linux

import (
	"math"
	"sync"
	"time"

	"github.com/ebitengine/purego"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/caption"
)

// A hidden title bar keeps GTK's client-side decorations, as Windows keeps
// its frame: the GtkWindow stays decorated with a titlebar that never
// shows, so the app's content reaches the window's top while GTK still
// rounds its corners, draws its shadow and resizes it from its edges, and
// squares them when maximized or tiled. Over the app the surface draws
// Linux's circular caption buttons using the desktop's gtk-decoration-layout,
// GTK palette and symbolic icons, and takes the pointer over them before any
// view. A transparent window stays undecorated.

var (
	gtkStyleContextLookupColor func(context uintptr, name *byte, color *gdkRGBA) int32
	gtkWidgetGetColor          func(widget uintptr, color *gdkRGBA)
	bindCaptionTheme           = sync.OnceFunc(func() {
		if gtkLib == 0 {
			return
		}
		if sym, err := purego.Dlsym(gtkLib, "gtk_style_context_lookup_color"); err == nil {
			purego.RegisterFunc(&gtkStyleContextLookupColor, sym)
		}
		if sym, err := purego.Dlsym(gtkLib, "gtk_widget_get_color"); err == nil {
			purego.RegisterFunc(&gtkWidgetGetColor, sym)
		}
	})
)

// colorFromRGBA converts a GdkRGBA (float32 0..1 channels) to driver.Color (0xRRGGBBAA).
func colorFromRGBA(c gdkRGBA) driver.Color {
	clamp := func(v float32) uint32 {
		if v <= 0 {
			return 0
		}
		if v >= 1 {
			return 255
		}
		return uint32(math.Round(float64(v) * 255))
	}
	return driver.Color(clamp(c.r)<<24 | clamp(c.g)<<16 | clamp(c.b)<<8 | clamp(c.a))
}

// sessionDecorationLayout returns the desktop's window-button layout string,
// reading GtkSettings:gtk-decoration-layout first and falling back to GNOME's
// org.gnome.desktop.wm.preferences button-layout and then GTK's default.
func sessionDecorationLayout() string {
	if gtkSettingsGetDefault != nil {
		if settings := gtkSettingsGetDefault(); settings != 0 {
			if layout := settingString(settings, "gtk-decoration-layout"); layout != "" {
				return layout
			}
		}
	}
	if layout := gnomeButtonLayout(); layout != "" {
		return layout
	}
	return ":minimize,maximize,close"
}

// captionState is what the window keeps of its caption buttons.
type captionState struct {
	// blank is the titlebar of a hidden title bar, a widget that never shows; held with the limits' header so either survives the other replacing it.
	blank uintptr
	// titlebar is the widget the GtkWindow has as its titlebar now, 0 for GTK's own.
	titlebar uintptr
	controls driver.WindowControlsStyle
	// noButtons is set while the app draws its own buttons (WindowControls.Hidden).
	noButtons bool
	hover     caption.Button
	// held is set from a press the buttons took to its release, pressed the button the first button went down on.
	held    bool
	pressed caption.Button
	// drawn is the look the buttons were last drawn in, so a change of it redraws them.
	drawn captionLook
	icons captionIcons
	// fades is each button's shown-color journey between states, indexed by button.
	fades [caption.Close + 1]captionFade
}

// captionLook is what the buttons' drawing depends on beside the pointer.
type captionLook struct {
	maximized, inactive, dark bool
	palette                   captionPalette
	placement                 caption.Placement
}

// captionButtons reports whether the surface draws the caption buttons: in a hidden title bar of a window of the app's own that the app did not take them from.
func (w *window) captionButtons() bool {
	return w.hidden() && w.ownWindow() && !w.transparent && !w.caption.noButtons
}

// captionPlacement returns the desktop's current left and right caption buttons.
func (w *window) captionPlacement() caption.Placement {
	return caption.ParsePlacement(sessionDecorationLayout())
}

// captionPalette resolves the caption buttons' colors from GTK's active theme
// for w.win, falling back to Adwaita light/dark colors when unavailable.
func (w *window) captionPalette() captionPalette {
	bindCaptionTheme()
	var lookup func(string) (driver.Color, bool)
	var widgetColor func() (driver.Color, bool)
	if w.win != 0 {
		if gtkWidgetGetStyleContext != nil && gtkStyleContextLookupColor != nil {
			if ctx := gtkWidgetGetStyleContext(w.win); ctx != 0 {
				lookup = func(name string) (driver.Color, bool) {
					var c gdkRGBA
					if gtkStyleContextLookupColor(ctx, cstr(name), &c) != 0 {
						return colorFromRGBA(c), true
					}
					return 0, false
				}
			}
		}
		if gtkWidgetGetColor != nil {
			widgetColor = func() (driver.Color, bool) {
				var c gdkRGBA
				gtkWidgetGetColor(w.win, &c)
				col := colorFromRGBA(c)
				return col, col&0xff != 0
			}
		}
	}
	return resolveCaptionPalette(w.shownDark(), lookup, widgetColor)
}

// captionGeometry is where the buttons sit, in device pixels when scale is the display's.
func (w *window) captionGeometry(scale float64) caption.Geometry[driver.Points] {
	px := func(p driver.Points) driver.Points { return driver.Points(math.Round(float64(p) * scale)) }
	return caption.LayoutWith(w.caption.controls, px(caption.Height(w.chrome.height)), px, w.captionPlacement())
}

// captionAt is the enabled caption button at surface point p, or None.
func (w *window) captionAt(p driver.Point) caption.Button {
	if !w.captionButtons() || w.surface == 0 {
		return caption.None
	}
	b := w.captionGeometry(1).At(p.X, p.Y, driver.Points(gtkWidgetGetWidth(w.surface)))
	if !caption.Enabled(b, w.chrome.constraints) {
		return caption.None
	}
	return b
}

// applyDecorations decorates the window as its title bar and transparency ask: undecorated while transparent, with GTK's client-side frame and a titlebar that never shows while the title bar is hidden, else with the system's title bar, the limits' header when they need one.
func (w *window) applyDecorations() {
	if w.win == 0 {
		return
	}
	switch {
	case w.transparent:
		gtkWindowSetDecorated(w.win, 0)
		return
	case w.chrome.titleBar == driver.TitleBarHidden:
		if w.caption.blank == 0 {
			w.caption.blank = gObjectRefSink(gtkBoxNew(0, 0))
			gtkWidgetSetVisible(w.caption.blank, 0)
		}
		w.setTitlebar(w.caption.blank)
	default:
		w.setTitlebar(w.limits.header)
	}
	gtkWindowSetDecorated(w.win, 1)
}

// setTitlebar gives the GtkWindow titlebar, 0 for its own. GTK requires going from none to one or back while the window is unrealized, so a realized window is unrealized first and mapped again if it was.
func (w *window) setTitlebar(titlebar uintptr) {
	if w.caption.titlebar == titlebar {
		return
	}
	bindWindowLimits()
	mapped := gtkWidgetGetMapped(w.win) != 0
	if (w.caption.titlebar == 0) != (titlebar == 0) && gtkWidgetGetRealized(w.win) != 0 {
		w.limits.rewatchState = w.watchedRoot != 0
		w.limits.native = 0
		gtkWidgetUnrealize(w.win)
	}
	gtkWindowSetTitlebar(w.win, titlebar)
	w.caption.titlebar = titlebar
	if mapped && gtkWidgetGetMapped(w.win) == 0 {
		gtkWidgetMap(w.win)
		w.updateDecorationLayout()
	}
}

// releaseTitlebars drops the references the window holds on its titlebars.
func (w *window) releaseTitlebars() {
	for _, t := range []*uintptr{&w.caption.blank, &w.limits.header} {
		if *t != 0 {
			gObjectUnref(*t)
			*t = 0
		}
	}
}

// setControls follows WindowSetControls: the app takes the buttons away or picks their style.
func (w *window) setControls(c driver.WindowControls) {
	if c.Hidden == w.caption.noButtons && c.Style == w.caption.controls {
		return
	}
	w.caption.noButtons, w.caption.controls = c.Hidden, c.Style
	w.caption.hover, w.caption.pressed, w.caption.held = caption.None, caption.None, false
	if w.captionButtons() {
		w.snapCaptionFade(time.Now(), w.currentCaptionLook())
	} else {
		clear(w.caption.fades[:])
	}
	w.updateEnvironment()
	w.redrawCaption()
}

// redrawCaption has the surface draw the buttons again.
func (w *window) redrawCaption() {
	if w.surface != 0 {
		gtkWidgetQueueDraw(w.surface)
	}
}

// currentCaptionLook is the look the buttons show in now.
func (w *window) currentCaptionLook() captionLook {
	return captionLook{
		maximized: gtkWindowIsMaximized(w.win) != 0,
		inactive:  !windowActive(w.win),
		dark:      w.shownDark(),
		palette:   w.captionPalette(),
		placement: w.captionPlacement(),
	}
}

// followCaptionLook redraws the buttons when the window's maximized or active state, theme palette, decoration layout or appearance changed since they were drawn.
func (w *window) followCaptionLook() {
	if !w.captionButtons() {
		return
	}
	w.applyCaptionLook(w.currentCaptionLook(), time.Now())
}

// applyCaptionLook updates caption hover, press and fade state for look and
// redraws when the look changed or a hovered/pressed button left the placement.
func (w *window) applyCaptionLook(look captionLook, now time.Time) {
	cleared := false
	if w.caption.hover != caption.None && !look.placement.Contains(w.caption.hover) {
		w.caption.hover = caption.None
		cleared = true
	}
	if w.caption.pressed != caption.None && !look.placement.Contains(w.caption.pressed) {
		w.caption.pressed = caption.None
		w.caption.held = false
		cleared = true
	}
	if cleared || look != w.caption.drawn {
		w.snapCaptionFade(now, look)
		w.redrawCaption()
	}
}

// captionPointer takes a GDK pointer event of type typ over the caption buttons, or one that follows a press on them, before the views (captionPress, captionRelease, captionMotion), reporting whether it took it.
func (w *window) captionPointer(typ int32, at driver.Point, button uint32) bool {
	switch typ {
	case gdkMotionNotify:
		return w.captionMotion(at)
	case gdkButtonPress:
		return w.captionPress(at, button)
	case gdkButtonRelease:
		return w.captionRelease(at, button)
	}
	return false
}

// captionPress takes a press of button on a caption button: the first button holds it, and the others do nothing there.
func (w *window) captionPress(at driver.Point, button uint32) bool {
	b := w.captionAt(at)
	if b == caption.None {
		return false
	}
	w.caption.held = true
	if button == 1 {
		w.caption.pressed = b
		w.caption.hover = b
		w.kickCaptionFade(time.Now(), w.currentCaptionLook())
		w.redrawCaption()
	}
	return true
}

// captionRelease takes the release of a press the caption buttons took, which runs the button pressed if the pointer is still over it.
func (w *window) captionRelease(at driver.Point, button uint32) bool {
	if !w.caption.held {
		return false
	}
	pressed := w.caption.pressed
	w.caption.held, w.caption.pressed = false, caption.None
	w.kickCaptionFade(time.Now(), w.currentCaptionLook())
	w.redrawCaption()
	if button == 1 && w.captionAt(at) == pressed {
		w.runCaption(pressed)
	}
	return true
}

// captionMotion lights the button under the pointer, only the pressed one while a press holds one, and reports whether a press holds one.
func (w *window) captionMotion(at driver.Point) bool {
	under := w.captionAt(at)
	if p := w.caption.pressed; p != caption.None {
		if under != p {
			under = caption.None
		}
		w.setCaptionHover(under)
		return true
	}
	w.setCaptionHover(under)
	return false
}

// gdkButtonEventButton is the button of a GDK event of type typ, 0 for an event that is not a button's.
func gdkButtonEventButton(event uintptr, typ int32) uint32 {
	if typ != gdkButtonPress && typ != gdkButtonRelease {
		return 0
	}
	return gdkButtonEventGetButton(event)
}

// setCaptionHover lights b, None for none.
func (w *window) setCaptionHover(b caption.Button) {
	if w.caption.hover != b {
		w.caption.hover = b
		w.kickCaptionFade(time.Now(), w.currentCaptionLook())
		w.redrawCaption()
	}
}

// captionTarget returns the colors button b shows in look once any fade settles.
func (w *window) captionTarget(b caption.Button, look captionLook) (driver.Color, driver.Color) {
	enabled := caption.Enabled(b, w.chrome.constraints)
	hovered := enabled && w.caption.hover == b
	pressed := hovered && w.caption.pressed == b
	return look.palette.background(w.caption.controls, hovered, pressed, enabled, look.inactive),
		look.palette.foreground(hovered, enabled, look.inactive)
}

// shownCaptionColors returns the colors button b shows at now, first aiming
// its fade at its current target: a first sight snaps instead of fading,
// and so does a target that moved while no fade was running, since that is
// a change of look the snapshot is the first to see, not a state change the
// pointer paths already kicked a fade for.
func (w *window) shownCaptionColors(b caption.Button, look captionLook, now time.Time) (driver.Color, driver.Color) {
	toBg, toFg := w.captionTarget(b, look)
	reduce := w.motionReduced()
	old := w.caption.fades[b]
	settled := !old.active || now.Sub(old.start) >= captionTransitionDuration
	var f captionFade
	if old.seen && settled && (old.toBg != toBg || old.toFg != toFg) {
		f = captionFadeSnap(toBg, toFg, now)
	} else {
		f = captionFadeRetarget(old, toBg, toFg, now, reduce)
	}
	w.caption.fades[b] = f
	if f.active && !w.ticking {
		w.post(w.startClock)
	}
	return captionFadeShown(f, now, reduce)
}

// snapCaptionFade aims every placed button straight at its target in look:
// a change of look takes effect at once, as it did before the fades, and
// only hover and press, which kickCaptionFade serves, fade. It does not
// redraw of its own.
func (w *window) snapCaptionFade(now time.Time, look captionLook) {
	clear(w.caption.fades[:])
	if !w.captionButtons() {
		return
	}
	for _, side := range [][]caption.Button{look.placement.LeftButtons(), look.placement.RightButtons()} {
		for _, b := range side {
			toBg, toFg := w.captionTarget(b, look)
			w.caption.fades[b] = captionFadeSnap(toBg, toFg, now)
		}
	}
}

// kickCaptionFade aims every placed button's fade at its target in look and
// starts the clock while any fade runs; it does not redraw of its own.
func (w *window) kickCaptionFade(now time.Time, look captionLook) {
	if !w.captionButtons() {
		return
	}
	reduce := w.motionReduced()
	anyActive := false
	for _, side := range [][]caption.Button{look.placement.LeftButtons(), look.placement.RightButtons()} {
		for _, b := range side {
			toBg, toFg := w.captionTarget(b, look)
			f := captionFadeRetarget(w.caption.fades[b], toBg, toFg, now, reduce)
			w.caption.fades[b] = f
			anyActive = anyActive || f.active
		}
	}
	if anyActive {
		w.startClock()
	}
}

// runCaption does what button b does.
func (w *window) runCaption(b caption.Button) {
	switch b {
	case caption.Minimize:
		w.setCaptionHover(caption.None)
		w.minimize()
	case caption.Maximize:
		w.toggleMaximize()
	case caption.Close:
		w.requestClose()
	}
}

// snapshotCaption draws the caption buttons over the app on whichever sides
// the desktop's decoration layout places them, aligning their glyphs to the
// display's pixels and coloring them from GTK's active theme.
func (w *window) snapshotCaption(snap uintptr, width float32) {
	if !w.captionButtons() {
		return
	}
	look := w.currentCaptionLook()
	w.caption.drawn = look
	scale := max(float64(w.displayScale()), 1)
	px := func(p driver.Points) driver.Points { return driver.Points(math.Round(float64(p) * scale)) }
	pt := func(v driver.Points) float32 { return float32(float64(v) / scale) }
	g := caption.LayoutWith(w.caption.controls, px(caption.Height(w.chrome.height)), px, look.placement)
	var icons *captionIcons
	if w.caption.controls != driver.WindowControlsSystem && look.placement.LeftCount+look.placement.RightCount > 0 {
		icons = w.captionIcons()
	}
	glyph := px(captionGlyphSize(w.caption.controls))
	circle := px(linuxCaptionCircleSize)
	stroke := max(px(1), 1)
	fill := func(x, y, wd, h driver.Points, c driver.Color) {
		col := rgba(c)
		gtkSnapshotAppendColor(snap, &col, &grapheneRect{pt(x), pt(y), pt(wd), pt(h)})
	}
	full := px(driver.Points(width))
	now := time.Now()
	g.ForEach(full, func(b caption.Button, left driver.Points) {
		bg, fg := w.shownCaptionColors(b, look, now)
		bx, by, bw, bh, circular := captionButtonVisual(w.caption.controls, left, g.Top, g.Width, g.Height, circle)
		radius := float32(0)
		if circular {
			radius = pt(min(bw, bh)) / 2
		}
		if bg&0xff != 0 {
			r := roundedRect(pt(bx), pt(by), pt(bw), pt(bh), radius)
			gtkSnapshotPushRoundedClip(snap, &r)
			col := rgba(bg)
			gtkSnapshotAppendColor(snap, &col, &r.bounds)
			gtkSnapshotPop(snap)
		}
		if icons != nil {
			if icon := icons.paintable(b, look.maximized); icon != 0 {
				icons.snapshot(icon, snap, pt(bx+bw/2)-captionIconSize/2, pt(by+bh/2)-captionIconSize/2, fg)
				return
			}
		}
		x, y := bx+(bw-glyph)/2, by+(bh-glyph)/2
		switch {
		case b == caption.Minimize:
			// The minus sits a little low, as its glyph reads.
			fill(x, y+px(2)+glyph/2, glyph, stroke, fg)
		case b == caption.Maximize && look.maximized:
			// Restore: a square with another behind it.
			o := max(px(2), 2)
			strokeBox(fill, x, y+o, glyph-o, stroke, fg)
			fill(x+o, y, glyph-o, stroke, fg)
			fill(x+glyph-stroke, y, stroke, glyph-o, fg)
			fill(x+o, y, stroke, o, fg)
			fill(x+glyph-o, y+glyph-o-stroke, o, stroke, fg)
		case b == caption.Maximize:
			strokeBox(fill, x, y, glyph, stroke, fg)
		default:
			path := gskPath([]driver.Segment{
				{Kind: driver.SegmentMove, P: [3][2]float64{{float64(pt(x)), float64(pt(y))}}},
				{Kind: driver.SegmentLine, P: [3][2]float64{{float64(pt(x + glyph)), float64(pt(y + glyph))}}},
				{Kind: driver.SegmentMove, P: [3][2]float64{{float64(pt(x + glyph)), float64(pt(y))}}},
				{Kind: driver.SegmentLine, P: [3][2]float64{{float64(pt(x)), float64(pt(y + glyph))}}},
			})
			s := gskStrokeNew(pt(stroke))
			col := rgba(fg)
			gtkSnapshotAppendStroke(snap, path, s, &col)
			gskStrokeFree(s)
			gskPathUnref(path)
		}
	})
}

// strokeBox draws a square's outline side long inside the pixels from x, y with fill.
func strokeBox(fill func(x, y, w, h driver.Points, c driver.Color), x, y, side, stroke driver.Points, c driver.Color) {
	fill(x, y, side, stroke, c)
	fill(x, y+side-stroke, side, stroke, c)
	fill(x, y+stroke, stroke, side-2*stroke, c)
	fill(x+side-stroke, y+stroke, stroke, side-2*stroke, c)
}
