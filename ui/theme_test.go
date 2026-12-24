package ui

import (
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// showcase is a component of each kind the gallery shares, popups
// closed, in a column that scrolls.
func showcase(cx *core.Scope) core.Node {
	on, value, tab := core.NewSignal(cx, true), core.NewSignal(cx, 2.0), core.NewSignal(cx, 1)
	tags := core.NewSignalFunc(cx, []string{"go", "ui"}, slices.Equal)
	sel := NewSelection(cx, false)
	rows := []string{"One", "Two", "Three"}
	return core.Scroll{TestID: "showcase", Style: core.Style{FlexGrow: 1}, Children: []core.Node{core.View{Style: core.Style{Gap: 12}, Children: []core.Node{
		core.HStack(core.Style{Gap: 8},
			Button{Text: "Primary"}, Button{Text: "Secondary", Variant: ButtonSecondary}, Button{Icon: lucide.Plus, Label: "Add", Variant: ButtonOutline},
			IconButton{Variant: IconButtonPrimary, Icon: lucide.Play, Label: "Play"}, IconButton{Icon: lucide.Search, Label: "Search", Selected: on.Get},
			Badge{Text: "New", Variant: BadgeAccent}, Avatar{Name: "Ada Lovelace", Status: AvatarOnline},
			AvatarGroup{Members: []AvatarGroupMember{{Name: "Ada"}, {Name: "Alan"}, {Name: "Grace"}}, Max: 2},
		),
		core.View{Style: CardStyle.Merge(core.Style{Gap: 12, Padding: core.All(14)}), Children: []core.Node{
			Checkbox{Text: "Checked", Checked: on.Get, OnChange: on.Set},
			RadioGroup{Children: []core.Node{Radio{Text: "Radio", Checked: on.Get}}},
			Switch{Checked: on.Get, OnChange: on.Set, Label: "Switch"},
			Tabs[int]{Options: []Option[int]{{Value: 0, Label: "One"}, {Value: 1, Label: "Two"}}, Value: tab.Get, OnChange: tab.Set},
			Tabs[int]{Variant: TabsUnderline, Options: []Option[int]{{Value: 0, Label: "One"}, {Value: 1, Label: "Two"}}, Value: tab.Get, OnChange: tab.Set},
			Progress{Label: "Progress", Value: func() float32 { return 40 }}, Meter{Value: func() float64 { return 0.4 }},
			Input{Label: "Name", Placeholder: "Name"},
			NumberInput{Label: "Count", Value: value.Get, OnChange: value.Set, LeadingText: "W"},
			TagInput{Label: "Tags", Tags: tags.Get, OnChange: tags.Set}, Rating{Label: "Rating", Value: func() int { return 3 }},
			core.HStack(core.Style{Gap: 8},
				ToggleButton{Text: "Bold", On: on.Get, OnChange: on.Set}, ToggleButton{Icon: lucide.Star, Label: "Star"},
				HoldToConfirm{Text: "Hold", Variant: HoldDanger}, HoldToConfirm{Text: "Done", ConfirmedText: "Done", Confirmed: on.Get},
			),
			Stepper{Current: func() int { return 1 }, OnSelect: func(int) {},
				Steps: []StepperStep{{Label: "One"}, {Label: "Two", Description: "Now"}, {Label: "Three", Error: "Failed"}}},
			Stepper{Current: func() int { return 1 }, Vertical: true, Steps: []StepperStep{{Label: "One"}, {Label: "Two"}}},
			Slider{Label: "Level", Value: func() float64 { return 30 }, Step: 10},
			Slider{Label: "Range", Value: func() float64 { return 20 }, High: func() float64 { return 70 }},
			core.HStack(core.Style{Gap: 8},
				ProgressRing{Value: func() float32 { return 60 }}, Spinner{}, Spinner{Variant: SpinnerSpokes},
				Select[int]{Placeholder: "Pick", Options: []Option[int]{{Value: 1, Label: "One"}}},
			),
		}},
		Accordion{Items: []AccordionItem{{Text: "Open", Content: core.Text{Content: "Body"}}, {Text: "Closed"}},
			Open: func(i int) bool { return i == 0 }},
		FormSection{Title: "Account", Footer: "Footer", Children: []core.Node{
			FormField{Title: "Name", Input: base.Input{Placeholder: "Ada"}},
			FormRow{Icon: lucide.Bell, Title: "Alerts", Control: Switch{Label: "Alerts", Checked: on.Get, OnChange: on.Set}},
			FormRow{Title: "Sign out", Variant: FormRowDanger, OnPress: func() {}},
		}},
		Collapsible{Text: "Collapsible", Open: on.Get, OnOpenChange: on.Set, Content: core.Text{Content: "Body"}},
		Breadcrumbs{Items: []string{"Home", "Docs", "Guide", "Page"}},
		NavHeader{Title: "Header", OnBack: func() {}, BackLabel: "Back"},
		Skeleton{Lines: 2, Avatar: true, Label: "Loading"},
		Image{Label: "Picture"},
		ImageCompare{Label: "Compare", Before: core.View{}, After: core.View{}, BeforeLabel: "Before"},
		ScrollView{Style: core.Style{Height: core.Pt(80)}, BottomBar: []core.Node{IconButton{Icon: lucide.Plus, Label: "Add"}},
			Children: []core.Node{core.View{Style: core.Style{Height: core.Pt(400)}}}},
		List{Label: "List", Count: func() int { return len(rows) }, Selection: sel, RowLabel: func(i int) string { return rows[i] },
			Row: func(cx *core.Scope, r core.ListRow) core.Node {
				return core.Text{ContentFunc: func() string { return rows[r.Index()] }}
			}, Style: core.Style{Height: core.Pt(120)}},
		ListRow{Icon: lucide.Folder, Title: "Row title", SubtitleIcon: lucide.GitBranch, Subtitle: "Row subtitle",
			Trailing: core.Text{Content: "2m", Style: core.Style{FontSize: 11, Color: core.ColorTextMuted}}, SubtitleTrailing: core.Text{Content: "Done", Style: core.Style{FontSize: 11, Color: core.ColorTextMuted}},
			Selected: on.Get, Dimmed: func() bool { return false }, OnPress: func() {}},
		TextView{Markdown: "# Title\n\nSome `code`, a [link](https://example.com) and\n\n> a quote.\n"},
		ResizablePanelGroup{HandleLabel: "Resize", Style: core.Style{Height: core.Pt(60)},
			Panels: []base.ResizablePanel{{MinSize: -1}, {MinSize: -1}}},
		Menu{Trigger: Button{Text: "Menu"}, Children: []core.Node{MenuItem{Text: "Item"}}},
		Popover{Trigger: Button{Text: "Popover", Variant: ButtonSecondary}},
	}}}}
}

// TestThemes keeps the default accent and neutrals free of a hue, and has
// what floats follow the theme shown.
func TestThemes(t *testing.T) {
	headless(t)
	th := core.DefaultTheme()
	if th.Light.Accent != core.RGB(0x007aff) || th.Dark.Accent != core.RGB(0x0a84ff) || th.Light.Colors["accentFill"] != th.Light.Accent {
		t.Fatalf("default accent = %v", th.Light.Accent)
	}
	for _, p := range []core.Palette{th.Light, th.Dark} {
		for _, c := range []core.Color{p.Background, p.Surface, p.SurfaceHover, p.SurfacePressed, p.Border, p.Text, p.TextMuted,
			p.Colors["inset"], p.Colors["raised"], p.Colors["field"], p.Colors["line"], p.Colors["faint"], p.Colors["track"]} {
			if r, g, b, _ := c.Components(); r != g || g != b {
				t.Errorf("neutral %v has a hue", c)
			}
		}
	}
	if d := WarmDuskTheme(); d.Light.Accent != core.RGB(0xbd481b) || d.Dark.Accent != core.RGB(0xed986e) {
		t.Fatalf("Warm Dusk accents = %v, %v", d.Light.Accent, d.Dark.Accent)
	}
	for _, theme := range []*core.Theme{th, WarmDuskTheme()} {
		for _, p := range []core.Palette{theme.Light, theme.Dark} {
			for _, c := range []core.Color{p.Border, p.TextMuted, p.SurfaceHover, p.SurfacePressed, p.Scrollbar,
				p.Colors["fieldBorder"], p.Colors["line"], p.Colors["faint"], p.Colors["track"]} {
				if _, _, _, a := c.Components(); a >= 1 || Alpha(c, 1) != Alpha(p.Text, 1) {
					t.Fatalf("overlay %v is not a translucent %v", c, p.Text)
				}
			}
		}
		var menu, winMenu, simMenu, pill, lightScrim, darkScrim Finish
		darkDesktop := desktopEnv
		darkDesktop.Dark = true
		winDesktop := desktopEnv
		winDesktop.OS, winDesktop.PopupMaterials = core.OSWindows, false
		simDesktop := desktopEnv
		simDesktop.Simulated = true
		start(t, desktopEnv, func(cx *core.Scope) core.Node {
			cx.SetTheme(theme)
			return core.View{TestID: "finish", StyleFunc: func() core.Style {
				menu, pill, lightScrim = FinOf(cx).Menu(), FinOf(cx).Pill(), FinOf(cx).Scrim()
				return core.Style{}
			}}
		})
		start(t, winDesktop, func(cx *core.Scope) core.Node {
			cx.SetTheme(theme)
			return core.View{TestID: "finish", StyleFunc: func() core.Style {
				winMenu = FinOf(cx).Menu()
				return core.Style{}
			}}
		})
		start(t, simDesktop, func(cx *core.Scope) core.Node {
			cx.SetTheme(theme)
			return core.View{TestID: "finish", StyleFunc: func() core.Style {
				simMenu = FinOf(cx).Menu()
				return core.Style{}
			}}
		})
		start(t, darkDesktop, func(cx *core.Scope) core.Node {
			cx.SetTheme(theme)
			return core.View{TestID: "finish", StyleFunc: func() core.Style {
				darkScrim = FinOf(cx).Scrim()
				return core.Style{}
			}}
		})
		if menu.Background != Alpha(theme.Light.Surface, 0.45) || menu.Border != theme.Light.Border ||
			menu.BackdropMaterial != core.BackdropRegular || len(menu.Backdrop) != 1 ||
			pill.Background != theme.Light.Colors["raised"] {
			t.Fatalf("macOS finishes %+v, %+v do not follow the theme", menu, pill)
		}
		for name, got := range map[string]Finish{"windows 10": winMenu, "simulated macOS": simMenu} {
			if got.Background != theme.Light.Surface || got.Border != theme.Light.Border ||
				got.BackdropMaterial != 0 || len(got.Backdrop) != 0 {
				t.Fatalf("%s menu finish = %+v, want opaque Surface with no backdrop", name, got)
			}
		}
		if lightScrim.Background != Black(0.18) || darkScrim.Background != Black(0.5) {
			t.Fatalf("scrim finishes = light %v, dark %v; want %v, %v", lightScrim.Background, darkScrim.Background, Black(0.18), Black(0.5))
		}
	}
}

// TestAppearanceRestylesInPlace turns the components dark: each restyles
// in place, built once, and looks as it does in a dark build.
func TestAppearanceRestylesInPlace(t *testing.T) {
	headless(t)
	for _, e := range []core.Environment{desktopEnv, phoneEnv} {
		dark := e
		dark.Dark = true
		app, _ := start(t, e, showcase)
		app.FastForward(time.Second)
		before, _ := looks(rootOf(app.Find("showcase")))
		app.SetEnvironment(dark)
		app.FastForward(time.Second)
		ids, got := looks(rootOf(app.Find("showcase")))
		kept := map[uint64]bool{}
		for _, id := range ids {
			kept[id] = true
		}
		for _, id := range before {
			if !kept[id] {
				t.Fatalf("%v: view %d was built again", e.Idiom, id)
			}
		}
		fresh, _ := start(t, dark, showcase)
		fresh.FastForward(time.Second)
		_, want := looks(rootOf(fresh.Find("showcase")))
		if len(got) != len(want) {
			t.Fatalf("%v: %d views after the switch, %d in a dark build", e.Idiom, len(got), len(want))
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("%v: view %d after the switch:\n%s\nin a dark build:\n%s", e.Idiom, i, got[i], want[i])
			}
		}
	}
}

func TestExtendedSemanticColorRolesMatchColorsOf(t *testing.T) {
	headless(t)
	roles := []struct {
		id    string
		color core.Color
		want  func(Colors) core.Color
	}{
		{"inset", ColorInset, Colors.Inset},
		{"raised", ColorRaised, Colors.Raised},
		{"field", ColorField, Colors.Field},
		{"fieldBorder", ColorFieldBorder, Colors.FieldBorder},
		{"line", ColorLine, Colors.Line},
		{"faint", ColorFaint, Colors.Faint},
		{"accentFill", ColorAccentFill, Colors.AccentFill},
		{"light", ColorLight, Colors.Light},
		{"onLight", ColorOnLight, Colors.OnLight},
		{"track", ColorTrack, Colors.Track},
		{"knob", ColorKnob, Colors.Knob},
		{"code", ColorCode, Colors.Code},
		{"info", ColorInfo, Colors.Info},
		{"down", ColorDown, Colors.Down},
	}

	for _, tc := range []struct {
		name  string
		theme *core.Theme
	}{
		{"default", core.DefaultTheme()},
		{"warm-dusk", WarmDuskTheme()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var scope *core.Scope
			app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
				cx.SetTheme(tc.theme)
				scope = cx
				children := make([]core.Node, 0, len(roles))
				for _, r := range roles {
					children = append(children, core.View{TestID: r.id, Style: core.Style{Width: core.Pt(10), Height: core.Pt(10), Background: r.color}})
				}
				return core.VStack(core.Style{}, children...)
			})

			check := func(mode string) {
				t.Helper()
				colors := ColorsOf(scope)
				for _, r := range roles {
					v := app.Find(r.id)
					if v == nil {
						t.Fatalf("%s: missing view %q", mode, r.id)
					}
					want := r.want(colors)
					if got := v.Style.Background; got != want {
						t.Errorf("%s %s: Background = %v, want %v", mode, r.id, got, want)
					}
				}
			}

			check("light")
			dark := desktopEnv
			dark.Dark = true
			app.SetEnvironment(dark)
			app.FastForward(time.Second)
			check("dark")
		})
	}
}

func TestDeferredAlphaMixOverAndStaticHelpers(t *testing.T) {
	var scope *core.Scope
	app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		scope = cx
		return core.VStack(core.Style{},
			core.View{TestID: "alpha", Style: core.Style{Width: core.Pt(10), Height: core.Pt(10), Background: Alpha(core.ColorBorder, 0.5)}},
			core.View{TestID: "mix", Style: core.Style{Width: core.Pt(10), Height: core.Pt(10), Background: Mix(core.ColorBackground, core.ColorAccent, 0.12)}},
			core.View{TestID: "mix-translucent", Style: core.Style{Width: core.Pt(10), Height: core.Pt(10), Background: Mix(core.ColorBorder, core.ColorAccent, 0.35)}},
			core.View{TestID: "over", Style: core.Style{Width: core.Pt(10), Height: core.Pt(10), Background: core.ColorText.Faded(0.12).Over(core.ColorSurface)}},
			core.View{TestID: "card", Style: CardStyle.Merge(core.Style{Width: core.Pt(10), Height: core.Pt(10)})},
			core.View{TestID: "hovered", Style: core.Style{Width: core.Pt(10), Height: core.Pt(10), Background: Hovered().Background}},
			core.View{TestID: "focus", Style: core.Style{Width: core.Pt(10), Height: core.Pt(10), OutlineWidth: FocusRing(2).OutlineWidth, OutlineColor: FocusRing(2).OutlineColor, OutlineOffset: FocusRing(2).OutlineOffset}},
		)
	})

	check := func(mode string) {
		t.Helper()
		p := scope.Palette()
		if got, want := app.Find("alpha").Style.Background, Alpha(p.Border, 0.5); got != want {
			t.Errorf("%s Alpha(ColorBorder, 0.5) = %#x, want %#x", mode, got, want)
		}
		if got, want := app.Find("mix").Style.Background, Mix(p.Background, p.Accent, 0.12); got != want {
			t.Errorf("%s Mix(ColorBackground, ColorAccent, 0.12) = %#x, want %#x", mode, got, want)
		}
		if got, want := app.Find("mix-translucent").Style.Background, Mix(p.Border, p.Accent, 0.35); got != want {
			t.Errorf("%s Mix(ColorBorder, ColorAccent, 0.35) = %#x, want %#x", mode, got, want)
		}
		if got, want := app.Find("over").Style.Background, p.Text.Faded(0.12).Over(p.Surface); got != want {
			t.Errorf("%s ColorText.Faded(0.12).Over(ColorSurface) = %#x, want %#x", mode, got, want)
		}
		if got := app.Find("card").Style; got.Background != p.Surface || got.BorderColor != p.Border {
			t.Errorf("%s CardStyle = bg:%#x border:%#x, want %#x/%#x", mode, got.Background, got.BorderColor, p.Surface, p.Border)
		}
		if got, want := app.Find("hovered").Style.Background, p.Text.Faded(0.05); got != want {
			t.Errorf("%s Hovered() = %#x, want %#x", mode, got, want)
		}
		if got, want := app.Find("focus").Style.Outline.Color, scope.Palette().Focus; got != want {
			t.Errorf("%s FocusRing(2) outline = %#x, want %#x", mode, got, want)
		}
		if got, want := scope.ResolveColor(core.ColorAccent.Faded(0.5)), p.Accent.Faded(0.5); got != want {
			t.Errorf("%s ResolveColor(ColorAccent.Faded(0.5)) = %#x, want %#x", mode, got, want)
		}
	}

	check("light")
	dark := desktopEnv
	dark.Dark = true
	app.SetEnvironment(dark)
	app.FastForward(time.Second)
	check("dark")
}

// TestFocusRingFollowsSystemAccent checks that ui.FocusRing resolves the
// accent-derived Focus role and follows system accent changes in place.
func TestFocusRingFollowsSystemAccent(t *testing.T) {
	headless(t)
	env := core.Environment{OS: core.OSLinux, Idiom: core.IdiomDesktop, Locale: "en-US"}
	orange := core.RGB(0xff8800)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
			Button{Text: "Button", TestID: "btn", OnPress: func() {}},
		}}
	}, nsgotest.Environment(env), nsgotest.Size(400, 200))
	app.Focus("id:btn")
	outline := func() core.Color {
		v := app.Find("id:btn")
		if v == nil {
			t.Fatal("button not found")
		}
		return v.Style.Outline.Color
	}
	if got, want := outline(), core.DefaultTheme().Light.Focus; got != want {
		t.Fatalf("without a system accent: outline = %#x, want default Focus %#x", got, want)
	}
	app.SetAccentColor(orange)
	if got, want := outline(), orange.Faded(0.55); got != want {
		t.Fatalf("with orange accent: outline = %#x, want %#x", got, want)
	}
	dark := env
	dark.Dark, dark.AccentColor = true, orange
	app.SetEnvironment(dark)
	if got, want := outline(), orange.Faded(0.8); got != want {
		t.Fatalf("with dark orange accent: outline = %#x, want %#x", got, want)
	}
	app.SetAccentColor(0)
	if got, want := outline(), core.DefaultTheme().Dark.Focus; got != want {
		t.Fatalf("after clearing the accent: outline = %#x, want default dark Focus %#x", got, want)
	}
}
