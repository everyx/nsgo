//go:build linux && !android

package linux

import (
	"os"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// A window's material on Linux is applied through a per-window GTK CSS
// provider scoping a translucent surface tint and CSS backdrop-filter blur,
// which GTK 4.24+ forwards to Wayland compositors advertising
// ext_background_effect_manager_v1. It stays orthogonal to setTransparent so
// a material window keeps its decorations and hidden-titlebar caption buttons.
// On X11, compositors without backdrop blur, older GTK, or surfaces without a
// top-level window of their own, it degrades cleanly to opaque and reports
// WindowMaterialNone in Environment.WindowMaterial.

// backdropBlurSupported reports whether the active display can blur behind a
// window: a composited Wayland display with ext_background_effect_manager_v1
// under GTK 4.24+, the same gate as CompositorCapabilities.BackdropBlur.
func backdropBlurSupported() bool {
	if displayServer() != "wayland" {
		return false
	}
	disable := os.Getenv("GDK_WAYLAND_DISABLE")
	if waylandProtocolDisabled(disable, ProtoExtBackgroundEffect) {
		return false
	}
	composited := displayComposites()
	gtkMinor := uint32(0)
	if gtkGetMinorVersion != nil {
		gtkMinor = gtkGetMinorVersion()
	}
	effect := uint32(0)
	if composited && gtkMinor >= minGTKMinorForBackdropEffect {
		effect = waylandGlobalVersion(ProtoExtBackgroundEffect)
	}
	return supportsBackdropBlur(DisplayBackendWayland, composited, gtkMinor, effect, disable)
}

// backdropFilterCSS reports whether GTK supports CSS backdrop-filter (4.22+).
func backdropFilterCSS() bool {
	return gtkGetMinorVersion != nil && gtkGetMinorVersion() >= minGTKMinorForBackdropFilter
}

// setMaterial requests m behind the window's content, or WindowMaterialNone to
// restore an opaque window.
func (w *window) setMaterial(m driver.WindowMaterial) {
	if w.win == 0 {
		return
	}
	w.materialRequested = m
	w.applyMaterial()
}

// refreshMaterial reapplies a requested material after compositing or
// appearance (light/dark) changes.
func (w *window) refreshMaterial() {
	if w.win == 0 || (w.materialRequested == driver.WindowMaterialNone && w.material == driver.WindowMaterialNone && w.materialProvider == 0) {
		return
	}
	w.applyMaterial()
}

// applyMaterial installs or removes the per-window material CSS provider so
// w.material always reflects the material actually active on this display.
func (w *window) applyMaterial() {
	if w.win == 0 {
		return
	}
	prev := w.material
	prevDark := w.materialDark
	want := driver.WindowMaterialNone
	if w.materialRequested != driver.WindowMaterialNone && w.ownWindow() && backdropBlurSupported() {
		want = w.materialRequested
	}
	dark := w.shownDark()
	if want == driver.WindowMaterialNone {
		hadProvider := w.materialProvider != 0
		w.removeMaterial()
		w.material = driver.WindowMaterialNone
		if prev != driver.WindowMaterialNone || hadProvider {
			w.applyTitleBarColor()
			w.updateEnvironment()
			w.redrawSurface()
		}
		return
	}
	if prev == want && prevDark == dark && w.materialProvider != 0 {
		return
	}
	css := materialCSS(w.windowCSSName(), want, dark, backdropFilterCSS())
	if css == "" {
		w.removeMaterial()
		w.material = driver.WindowMaterialNone
		if prev != driver.WindowMaterialNone {
			w.applyTitleBarColor()
			w.updateEnvironment()
			w.redrawSurface()
		}
		return
	}
	w.removeMaterialProvider()
	w.materialProvider = gtkCssProviderNew()
	gtkCssProviderLoadFromString(w.materialProvider, cstr(css))
	// Above the theme and lookCSS (600), below title bar tinting (700) and field styles (800).
	gtkStyleContextAddForDisplay(gdkDisplayGetDefault(), w.materialProvider, 650)
	w.setCSSClass("nsgo-material", true)
	w.material = want
	w.materialDark = dark
	if prev != want {
		w.applyTitleBarColor()
		w.updateEnvironment()
	}
	w.redrawSurface()
}

// removeMaterial takes the material CSS provider and class off the window.
func (w *window) removeMaterial() {
	w.removeMaterialProvider()
	if w.win != 0 && w.material != driver.WindowMaterialNone {
		w.setCSSClass("nsgo-material", false)
	}
}

// removeMaterialProvider removes and releases w.materialProvider from the display.
func (w *window) removeMaterialProvider() {
	if w.materialProvider == 0 {
		return
	}
	if display := gdkDisplayGetDefault(); display != 0 {
		gtkStyleContextRemoveDisplay(display, w.materialProvider)
	}
	gObjectUnref(w.materialProvider)
	w.materialProvider = 0
}

// redrawSurface queues a redraw of w.surface when present.
func (w *window) redrawSurface() {
	if w.surface != 0 {
		gtkWidgetQueueDraw(w.surface)
	}
}
