package linux

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// materialTier groups the 17 active WindowMaterial constants into three visual
// tiers, matching Windows' Mica / Mica Alt / Acrylic grouping.
type materialTier uint8

const (
	materialTierNone materialTier = iota
	// materialTierBase is the standard window/sidebar surface tier (Mica).
	materialTierBase
	// materialTierTabbed is the denser shell surface tier (Mica Alt).
	materialTierTabbed
	// materialTierTransient is the lighter, more heavily blurred floating surface tier (Acrylic).
	materialTierTransient
)

// materialSpec defines the translucent tint and compositor blur radius of a tier.
type materialSpec struct {
	tier       materialTier
	lightRGB   [3]uint8
	lightAlpha float64
	darkRGB    [3]uint8
	darkAlpha  float64
	blurRadius int
}

// materialTierFor maps every driver.WindowMaterial constant to one of the three
// Linux material tiers, or materialTierNone for WindowMaterialNone.
func materialTierFor(m driver.WindowMaterial) materialTier {
	switch m {
	case driver.WindowMaterialNone:
		return materialTierNone
	case driver.WindowMaterialTabbed:
		return materialTierTabbed
	case driver.WindowMaterialAcrylic, driver.WindowMaterialMenu, driver.WindowMaterialPopover,
		driver.WindowMaterialHUD, driver.WindowMaterialSheet, driver.WindowMaterialTooltip,
		driver.WindowMaterialSelection, driver.WindowMaterialFullScreenUI:
		return materialTierTransient
	default:
		// WindowMaterialMica, WindowMaterialWindow, WindowMaterialContent,
		// WindowMaterialSidebar, WindowMaterialHeader, WindowMaterialTitlebar,
		// WindowMaterialUnderWindow, WindowMaterialUnderPage, and any future
		// window-area material.
		return materialTierBase
	}
}

// materialSpecFor returns the tint and blur parameters for m.
func materialSpecFor(m driver.WindowMaterial) materialSpec {
	switch materialTierFor(m) {
	case materialTierTabbed:
		return materialSpec{
			tier:       materialTierTabbed,
			lightRGB:   [3]uint8{240, 240, 240},
			lightAlpha: 0.88,
			darkRGB:    [3]uint8{24, 24, 24},
			darkAlpha:  0.86,
			blurRadius: 28,
		}
	case materialTierTransient:
		return materialSpec{
			tier:       materialTierTransient,
			lightRGB:   [3]uint8{250, 250, 250},
			lightAlpha: 0.72,
			darkRGB:    [3]uint8{36, 36, 36},
			darkAlpha:  0.70,
			blurRadius: 32,
		}
	case materialTierBase:
		return materialSpec{
			tier:       materialTierBase,
			lightRGB:   [3]uint8{246, 246, 246},
			lightAlpha: 0.82,
			darkRGB:    [3]uint8{32, 32, 32},
			darkAlpha:  0.80,
			blurRadius: 24,
		}
	default:
		return materialSpec{}
	}
}

// materialCSS builds the per-window GTK CSS rule for m on the GtkWindow named
// name. WindowMaterialNone returns "". When blur is true (GTK 4.24+), it adds
// CSS backdrop-filter so compositors with ext_background_effect_manager_v1 frost the
// desktop behind the window; older GTK versions degrade cleanly to pure
// translucency without CSS parser warnings. Transparent windows (.nsgo-transparent)
// stay completely clear and orthogonal to material styling.
func materialCSS(name string, m driver.WindowMaterial, dark, blur bool) string {
	spec := materialSpecFor(m)
	if spec.tier == materialTierNone || name == "" {
		return ""
	}
	rgb, alpha := spec.lightRGB, spec.lightAlpha
	if dark {
		rgb, alpha = spec.darkRGB, spec.darkAlpha
	}
	filter := ""
	if blur && spec.blurRadius > 0 {
		filter = fmt.Sprintf(" backdrop-filter: blur(%dpx);", spec.blurRadius)
	}
	return fmt.Sprintf(
		"#%[1]s.nsgo-material:not(.nsgo-transparent) { background-color: rgba(%d, %d, %d, %.2f); background-image: none;%s }\n"+
			"#%[1]s.nsgo-material:not(.nsgo-transparent) > box { background: none; }\n",
		name, rgb[0], rgb[1], rgb[2], alpha, filter,
	)
}
