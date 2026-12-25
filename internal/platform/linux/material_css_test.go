package linux

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestMaterialTierMappingCoversAll17Materials(t *testing.T) {
	cases := []struct {
		m    driver.WindowMaterial
		want materialTier
	}{
		{driver.WindowMaterialNone, materialTierNone},
		{driver.WindowMaterialWindow, materialTierBase},
		{driver.WindowMaterialContent, materialTierBase},
		{driver.WindowMaterialSidebar, materialTierBase},
		{driver.WindowMaterialHeader, materialTierBase},
		{driver.WindowMaterialTitlebar, materialTierBase},
		{driver.WindowMaterialUnderWindow, materialTierBase},
		{driver.WindowMaterialUnderPage, materialTierBase},
		{driver.WindowMaterialMenu, materialTierTransient},
		{driver.WindowMaterialPopover, materialTierTransient},
		{driver.WindowMaterialHUD, materialTierTransient},
		{driver.WindowMaterialSheet, materialTierTransient},
		{driver.WindowMaterialTooltip, materialTierTransient},
		{driver.WindowMaterialSelection, materialTierTransient},
		{driver.WindowMaterialFullScreenUI, materialTierTransient},
		{driver.WindowMaterialMica, materialTierBase},
		{driver.WindowMaterialAcrylic, materialTierTransient},
		{driver.WindowMaterialTabbed, materialTierTabbed},
	}
	if len(cases) != 18 {
		t.Fatalf("expected 18 cases (None + 17 materials), got %d", len(cases))
	}
	for _, tc := range cases {
		if got := materialTierFor(tc.m); got != tc.want {
			t.Errorf("materialTierFor(%v) = %v, want %v", tc.m, got, tc.want)
		}
		spec := materialSpecFor(tc.m)
		if tc.want == materialTierNone {
			if spec.tier != materialTierNone || spec.blurRadius != 0 {
				t.Errorf("materialSpecFor(None) = %+v, want zero", spec)
			}
			continue
		}
		if spec.lightAlpha <= 0 || spec.lightAlpha >= 1 || spec.darkAlpha <= 0 || spec.darkAlpha >= 1 {
			t.Errorf("materialSpecFor(%v) alphas light=%v dark=%v must be translucent (0, 1)", tc.m, spec.lightAlpha, spec.darkAlpha)
		}
		if spec.blurRadius <= 0 {
			t.Errorf("materialSpecFor(%v) blurRadius = %d, want > 0", tc.m, spec.blurRadius)
		}
	}
}

func TestMaterialCSS(t *testing.T) {
	if css := materialCSS("nsgo-window-1", driver.WindowMaterialNone, false, true); css != "" {
		t.Errorf("WindowMaterialNone produced CSS %q, want empty", css)
	}
	if css := materialCSS("", driver.WindowMaterialSidebar, false, true); css != "" {
		t.Errorf("empty name produced CSS %q, want empty", css)
	}

	lightBlur := materialCSS("nsgo-window-7", driver.WindowMaterialSidebar, false, true)
	for _, want := range []string{
		"#nsgo-window-7.nsgo-material:not(.nsgo-transparent)",
		"background-color: rgba(246, 246, 246, 0.82);",
		"background-image: none;",
		"backdrop-filter: blur(24px);",
		"#nsgo-window-7.nsgo-material:not(.nsgo-transparent) > box { background: none; }",
	} {
		if !strings.Contains(lightBlur, want) {
			t.Errorf("light blur CSS missing %q:\n%s", want, lightBlur)
		}
	}

	darkNoBlur := materialCSS("nsgo-window-7", driver.WindowMaterialAcrylic, true, false)
	if !strings.Contains(darkNoBlur, "background-color: rgba(36, 36, 36, 0.70);") {
		t.Errorf("dark acrylic CSS missing dark rgba:\n%s", darkNoBlur)
	}
	if strings.Contains(darkNoBlur, "backdrop-filter") {
		t.Errorf("CSS with blur=false should omit backdrop-filter:\n%s", darkNoBlur)
	}

	// All three tiers produce distinct CSS rules.
	baseCSS := materialCSS("w", driver.WindowMaterialMica, false, true)
	tabbedCSS := materialCSS("w", driver.WindowMaterialTabbed, false, true)
	transientCSS := materialCSS("w", driver.WindowMaterialAcrylic, false, true)
	if baseCSS == tabbedCSS || baseCSS == transientCSS || tabbedCSS == transientCSS {
		t.Errorf("expected three distinct tier CSS rules:\nbase=%s\ntabbed=%s\ntransient=%s", baseCSS, tabbedCSS, transientCSS)
	}
}
