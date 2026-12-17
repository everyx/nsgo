//go:build linux && !android

package linux

import (
	"fmt"
	"sync"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// GTK 4 draws a window with an alpha channel wherever the display composites, an RGBA visual on X11 and any surface on Wayland, so a transparent window is an undecorated one whose theme background is gone: it loses the style class that paints it, and a style of NSGo's own clears it and the shadow GTK draws; its surface also leaves out the opaque fill behind the root (widget.go). NoShadow clears the shadow GTK draws around its own decorations; a window manager's, as on X11 with server-side ones, stays, as does the window manager's frame: NoShadow never trades it for GTK's client title bar. Without a compositor, as on X11 without a compositing manager, there is no alpha to show through and the window shows black where the app draws nothing, which the environment says (CanMakeWindowsTransparent). A transparent panel (SurfaceConfig.Transparent), whose content draws its own corners and shadow, is cleared the same way only where the display composites, keeping its background elsewhere; the environment's WindowTransparent says whether a window or panel shows through now. GTK 4 keeps a window off the task list only on X11, through its GdkX11Surface's hint, and Wayland has no such hint, which the environment says too (CanSkipTaskbar).

// lookCSS clears the theme's background, border and shadow from windows of the classes NSGo gives them, from a transparent one's box, from GTK's drop-target accent border and inset shadow, and from GtkVideo's opaque black default.
const lookCSS = `
window.nsgo-transparent, window.nsgo-transparent > box { background: none; border: none; box-shadow: none; }
window.nsgo-no-shadow, window.nsgo-no-shadow.csd { box-shadow: none; }
:not(window):drop(active) { border-color: transparent; box-shadow: none; }
video.nsgo-video { background: none; }
`

var (
	gtkWidgetAddCSSClass               func(widget uintptr, class *byte)
	gtkWidgetRemoveCSSClass            func(widget uintptr, class *byte)
	gdkDisplayIsComposited             func(display uintptr) int32
	gdkDisplayIsRGBA                   func(display uintptr) int32
	gdkX11SurfaceSetSkipTaskbarHint    func(surface uintptr, skip int32)
	gdkX11SurfaceSetSkipTaskbarHintSet bool
	// bindLook binds what windows' looks need, once.
	bindLook = sync.OnceFunc(func() {
		purego.RegisterLibFunc(&gtkWidgetAddCSSClass, gtkLib, "gtk_widget_add_css_class")
		purego.RegisterLibFunc(&gtkWidgetRemoveCSSClass, gtkLib, "gtk_widget_remove_css_class")
		purego.RegisterLibFunc(&gdkDisplayIsComposited, gtkLib, "gdk_display_is_composited")
		purego.RegisterLibFunc(&gdkDisplayIsRGBA, gtkLib, "gdk_display_is_rgba")
		if _, err := purego.Dlsym(gtkLib, "gdk_x11_surface_set_skip_taskbar_hint"); err == nil {
			purego.RegisterLibFunc(&gdkX11SurfaceSetSkipTaskbarHint, gtkLib, "gdk_x11_surface_set_skip_taskbar_hint")
			gdkX11SurfaceSetSkipTaskbarHintSet = true
		}
	})
	// addLookCSS gives the display lookCSS, above the theme, once a window needs it.
	addLookCSS = sync.OnceFunc(func() {
		provider := gtkCssProviderNew()
		gtkCssProviderLoadFromString(provider, cstr(lookCSS))
		// GTK_STYLE_PROVIDER_PRIORITY_APPLICATION.
		gtkStyleContextAddForDisplay(gdkDisplayGetDefault(), provider, 600)
	})
)

// ownWindow reports whether the surface shows in a top-level window of its own, which turns transparent and leaves the task list: not a view a host embeds, the app's own surface (Options.Hidden), a panel or a tray icon's.
func (w *window) ownWindow() bool {
	return w.win != 0 && !w.embedded && !(w.primary && w.opts.Hidden) && w.kind == driver.SurfaceWindow
}

// displayComposites reports whether the display shows a window's alpha over what is behind it: a compositor with an RGBA visual, as every Wayland one and an X11 compositing manager are.
func displayComposites() bool {
	bindLook()
	display := gdkDisplayGetDefault()
	return display != 0 && gdkDisplayIsComposited(display) != 0 && gdkDisplayIsRGBA(display) != 0
}

// skipTaskbarHint reports whether GDK has the hint that keeps a window off the task list: only on X11, Xwayland included.
func skipTaskbarHint() bool {
	if bindLook(); !gdkX11SurfaceSetSkipTaskbarHintSet {
		return false
	}
	if bindX11Panels(); !x11PanelsReady {
		return false
	}
	display := gdkDisplayGetDefault()
	return display != 0 && gTypeIsA(display, gdkX11DisplayGetType()) != 0
}

// applyLook opens the window as opts ask: transparent, material, without a shadow, off the task list, with its title bar hidden.
func (w *window) applyLook(opts Options) {
	addLookCSS()
	if opts.Transparent {
		w.setTransparent(true)
	}
	if opts.Material != driver.WindowMaterialNone {
		w.setMaterial(opts.Material)
	}
	if opts.NoShadow {
		w.setShadow(false)
	}
	if opts.SkipTaskbar {
		w.setSkipTaskbar(true)
	}
	// Keep the requested title bar style (TitleBarSystem included), and hide the bar before GTK first maps the window so the system's never shows; the environment the window first reports has the bar's height.
	w.chrome.titleBar, w.chrome.height = opts.TitleBar, opts.TitleBarHeight
	if opts.TitleBar == driver.TitleBarHidden {
		w.applyDecorations()
	}
}

// setCSSClass gives the window class, or takes it away.
func (w *window) setCSSClass(class string, on bool) {
	bindLook()
	addLookCSS()
	if on {
		gtkWidgetAddCSSClass(w.win, cstr(class))
	} else {
		gtkWidgetRemoveCSSClass(w.win, cstr(class))
	}
}

// setTransparent makes the window undecorated and clear wherever the app draws nothing, or gives it back its theme's background and its decorations (applyDecorations).
func (w *window) setTransparent(on bool) {
	if w.win == 0 {
		return
	}
	w.transparent = on
	w.setCSSClass("background", !on)
	w.setCSSClass("nsgo-transparent", on)
	w.applyDecorations()
	w.showMenuBar()
	w.applyTitleBarColor()
	w.updateEnvironment()
}

// titleBarCSS paints the title bar GTK draws for the window named name, its own or the header bar the window's limits give it (constraints.go), in background, an opaque color, with its title and buttons in the text color that reads on it, unfocused ones dimmer, as the theme's does.
func titleBarCSS(name string, background driver.Color) string {
	fg := "rgba(0, 0, 0, 0.8)"
	if background.Dark() {
		fg = "#ffffff"
	}
	bg := fmt.Sprintf("#%06x", uint32(background>>8))
	return fmt.Sprintf(`#%[1]s .titlebar { background: %[2]s; color: %[3]s; box-shadow: none; }
#%[1]s .titlebar:backdrop { background: %[2]s; color: alpha(%[3]s, 0.6); }
`, name, bg, fg)
}

// windowCSSName assigns and returns w.win's unique GTK widget name so per-window
// CSS providers (title bar tinting and window materials) target this window alone.
func (w *window) windowCSSName() string {
	if w.chrome.titleName == "" {
		w.chrome.titleName = fmt.Sprintf("nsgo-window-%d", surfaceNames.Add(1))
		gtkWidgetSetName(w.win, cstr(w.chrome.titleName))
	}
	return w.chrome.titleName
}

// applyTitleBarColor paints the default title bar of a decorated window of the app's own in the color along the top of its content (titleBarCSS), or leaves it to the theme without such a color, with TitleBarSystem, a hidden title bar, a material or a transparent window. It is a style under the window's name, above the theme, as embedded views' schemes are (scheme.go).
func (w *window) applyTitleBarColor() {
	blends := w.ownWindow() && w.chrome.titleBar == driver.TitleBarDefault && w.chrome.background&0xff == 0xff && !w.transparent && w.material == driver.WindowMaterialNone
	w.removeTitleBarColor()
	if !blends {
		return
	}
	name := w.windowCSSName()
	w.chrome.titleProvider = gtkCssProviderNew()
	gtkCssProviderLoadFromString(w.chrome.titleProvider, cstr(titleBarCSS(name, w.chrome.background)))
	gtkStyleContextAddForDisplay(gdkDisplayGetDefault(), w.chrome.titleProvider, 700)
}

// removeTitleBarColor takes applyTitleBarColor's style away.
func (w *window) removeTitleBarColor() {
	if w.chrome.titleProvider == 0 {
		return
	}
	gtkStyleContextRemoveDisplay(gdkDisplayGetDefault(), w.chrome.titleProvider)
	gObjectUnref(w.chrome.titleProvider)
	w.chrome.titleProvider = 0
}

// setShadow keeps the shadow GTK draws around the window, or clears it.
func (w *window) setShadow(on bool) {
	if w.win != 0 {
		w.setCSSClass("nsgo-no-shadow", !on)
	}
}

// setSkipTaskbar keeps the window off the X11 task list, or puts it back; elsewhere it does nothing, as CanSkipTaskbar says.
func (w *window) setSkipTaskbar(on bool) {
	if w.win == 0 || !skipTaskbarHint() {
		return
	}
	// The hint is the GdkSurface's, which the window has once realized.
	gtkWidgetRealize(w.win)
	if surface := gtkNativeGetSurface(w.win); surface != 0 {
		gdkX11SurfaceSetSkipTaskbarHint(surface, boolInt(on))
	}
}
