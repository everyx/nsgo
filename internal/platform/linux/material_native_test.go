//go:build linux && !android

package linux

import (
	"os"
	"testing"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestWindowMaterialFollowsBackdropBlur verifies that Linux applies
// WindowMaterial through a per-window CSS provider orthogonal to transparency
// only when the Wayland compositor supports behind-window blur with GTK 4.24+,
// reports the active material in Environment.WindowMaterial, keeps window
// decorations and hidden-titlebar caption buttons intact, restores an opaque
// window on WindowMaterialNone, and stays opaque with WindowMaterialNone where
// backdrop blur is unavailable.
func TestWindowMaterialFollowsBackdropBlur(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	var (
		hasCSSClass  func(widget uintptr, class *byte) int32
		getDecorated func(window uintptr) int32
	)
	purego.RegisterLibFunc(&hasCSSClass, gtkLib, "gtk_widget_has_css_class")
	purego.RegisterLibFunc(&getDecorated, gtkLib, "gtk_window_get_decorated")

	w := startTestWindow(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(240), Height: core.Pt(160)}}
	}, Options{
		Title:    "nsgo-material",
		Width:    240,
		Height:   160,
		TitleBar: driver.TitleBarHidden,
		Material: driver.WindowMaterialSidebar,
	})

	w.onLoop(t, func() {
		blur := displayServer() == "wayland" && displayComposites() &&
			gtkGetMinorVersion != nil && gtkGetMinorVersion() >= 24 &&
			!waylandProtocolDisabled(os.Getenv("GDK_WAYLAND_DISABLE"), ProtoExtBackgroundEffect) &&
			waylandGlobalVersion("ext_background_effect_manager_v1") >= 1
		// Material must remain orthogonal to transparency: decorations and
		// hidden-titlebar caption buttons stay active.
		if w.transparent || hasCSSClass(w.win, cstr("nsgo-transparent")) != 0 {
			t.Error("WindowMaterial unexpectedly toggled transparent mode")
		}
		if getDecorated(w.win) == 0 {
			t.Error("WindowMaterial undecorated the window")
		}
		if !w.captionButtons() {
			t.Error("WindowMaterial hid hidden-titlebar caption buttons")
		}

		want := driver.WindowMaterialNone
		if blur {
			want = driver.WindowMaterialSidebar
		}
		if got := w.environment().WindowMaterial; got != want {
			t.Fatalf("initial WindowMaterial = %v, want %v (blur=%v)", got, want, blur)
		}
		if got := hasCSSClass(w.win, cstr("nsgo-material")) != 0; got != blur {
			t.Errorf("initial nsgo-material class = %v, want %v (blur=%v)", got, blur, blur)
		}
		if !blur {
			// Runtime WindowSetMaterial requests stay opaque where blur is unavailable.
			w.windowCommand(&driver.WindowCommand{Action: driver.WindowSetMaterial, Material: driver.WindowMaterialAcrylic})
			if got := w.environment().WindowMaterial; got != driver.WindowMaterialNone {
				t.Errorf("after WindowSetMaterial(Acrylic), WindowMaterial = %v, want None", got)
			}
			if hasCSSClass(w.win, cstr("nsgo-material")) != 0 {
				t.Error("WindowSetMaterial(Acrylic) installed nsgo-material class without blur")
			}
			w.windowCommand(&driver.WindowCommand{Action: driver.WindowSetMaterial, Material: driver.WindowMaterialNone})
			return
		}

		// Runtime change via WindowSetMaterial.
		w.windowCommand(&driver.WindowCommand{Action: driver.WindowSetMaterial, Material: driver.WindowMaterialAcrylic})
		if got := w.environment().WindowMaterial; got != driver.WindowMaterialAcrylic {
			t.Errorf("after WindowSetMaterial(Acrylic), WindowMaterial = %v, want Acrylic", got)
		}
		if hasCSSClass(w.win, cstr("nsgo-material")) == 0 {
			t.Error("WindowSetMaterial(Acrylic) lacks nsgo-material class")
		}

		// Clearing to WindowMaterialNone removes provider and restores opaque state.
		w.windowCommand(&driver.WindowCommand{Action: driver.WindowSetMaterial, Material: driver.WindowMaterialNone})
		if got := w.environment().WindowMaterial; got != driver.WindowMaterialNone {
			t.Errorf("after WindowSetMaterial(None), WindowMaterial = %v, want None", got)
		}
		if hasCSSClass(w.win, cstr("nsgo-material")) != 0 {
			t.Error("WindowMaterialNone left nsgo-material class installed")
		}
	})
}
