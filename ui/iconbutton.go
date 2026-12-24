package ui

import (
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// IconButtonVariant is an IconButton's look.
type IconButtonVariant uint8

const (
	// IconButtonGhost is a square with no fill at rest, as a toolbar's: a
	// fill under the pointer, held down and while Selected. It is the
	// default.
	IconButtonGhost IconButtonVariant = iota
	// IconButtonPrimary is a circle filled with the accent, for the main
	// action.
	IconButtonPrimary
	// IconButtonRaised is a circle on a raised toolbar face.
	IconButtonRaised
	// IconButtonFilled is a flat filled circle without a rim or shadow.
	IconButtonFilled
)

// IconButton is a button of an icon alone, Size points across, faded while Disabled. Icon follows what it reads, and LabelFunc replaces Label, what assistive technology reads. The label is also the tooltip that shows as the pointer rests on it, unless Tooltip says otherwise.
type IconButton struct {
	Icon      func() *core.SVG
	Label     string
	LabelFunc func() string
	// Tooltip, when set, says the tooltip in place of the label, and follows it; one that returns "" shows none.
	Tooltip func() string
	// Shortcut is the keys that press it, such as "mod+=", shown after the tooltip text as the platform writes them when a hardware keyboard is connected. The app binds the keys.
	Shortcut string
	Variant  IconButtonVariant
	// Size is 28 for IconButtonGhost and 32 for a circle when 0.
	Size core.Points
	// IconSize is the glyph's, 60% of Size for IconButtonGhost and 45% for
	// a circle when 0, and Tint its color, the look's when nil.
	IconSize core.Points
	Tint     func() core.Color
	// Fill colors the face of IconButtonFilled; the theme's inset color when nil.
	Fill func() core.Color
	// Selected reports the state to assistive technology, and fills IconButtonGhost while it holds; the circles show no selected look.
	Selected func() bool
	Disabled func() bool
	OnPress  func()
	// OnFocusIn and OnFocusOut are base.Button's.
	OnFocusIn, OnFocusOut func()
	TestID                string
}

// Render implements core.Node.
func (b IconButton) Render(cx *core.Scope) core.Node {
	if b.Variant != IconButtonGhost {
		return b.circle(cx)
	}
	size := b.Size
	if size == 0 {
		size = 28
	}
	var press func(core.PressEvent)
	if b.OnPress != nil {
		press = func(core.PressEvent) { b.OnPress() }
	}
	style := core.Style{Width: core.Pt(size), Height: core.Pt(size), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
		CornerRadius: 8, Disabled: Dimmed(), FocusVisible: FocusRing(-2),
		Selected: &core.Style{Background: Alpha(core.ColorText, 0.1)}}
	styleFunc := func() core.Style { return core.Style{Transition: stateMotion(cx)} }
	if b.Selected == nil {
		style.Hover = &core.Style{Background: Alpha(core.ColorText, 0.08)}
		style.Active = &core.Style{Background: Alpha(core.ColorText, 0.14)}
	} else {
		styleFunc = func() core.Style {
			// A selected button's hover and press go a step past its fill, as state styles merge over Selected.
			var hover, press float32 = 0.08, 0.14
			if b.Selected() {
				hover, press = 0.14, 0.18
			}
			return core.Style{Transition: stateMotion(cx), Hover: &core.Style{Background: Alpha(core.ColorText, hover)}, Active: &core.Style{Background: Alpha(core.ColorText, press)}}
		}
	}
	icon := core.Icon{
		SVGFunc: b.Icon,
		Style:   core.Style{Width: core.Pt(b.glyph(size, 0.6)), Height: core.Pt(b.glyph(size, 0.6))},
	}
	if b.Tint != nil {
		icon.StyleFunc = func() core.Style { return core.Style{Color: b.Tint()} }
	} else {
		icon.Style.Color = core.ColorText
	}
	return base.Button{OnPress: press, Label: b.Label, LabelFunc: b.LabelFunc,
		Selected: b.Selected, Disabled: b.Disabled, OnFocusIn: b.OnFocusIn, OnFocusOut: b.OnFocusOut, TestID: b.TestID, Tooltip: b.tooltip(cx), Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOff},
		Style: style, StyleFunc: styleFunc, Children: []core.Node{icon}}
}

// circle is the round looks: a face that sinks under the finger.
func (b IconButton) circle(cx *core.Scope) core.Node {
	size := b.Size
	if size == 0 {
		size = 32
	}
	primary := b.Variant == IconButtonPrimary
	filled := b.Variant == IconButtonFilled
	faceStyle := core.Style{Width: core.Pt(size), Height: core.Pt(size), CornerRadius: size / 2, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}
	faceStyleFunc := func() core.Style { return core.Style{Transition: stateMotion(cx)} }
	switch {
	case primary:
		faceStyle.Background = core.ColorAccent
		faceStyle.GroupStyle = &core.GroupStyle{Hover: &core.Style{Background: core.ColorAccentHover}, Active: &core.Style{Background: core.ColorAccentPressed}}
	case filled:
		if b.Fill != nil {
			faceStyleFunc = func() core.Style {
				base := b.Fill()
				return core.Style{Transition: stateMotion(cx), Background: base,
					GroupStyle: &core.GroupStyle{Hover: &core.Style{Background: Mix(base, core.ColorText, 0.08)}, Active: &core.Style{Background: Mix(base, core.ColorText, 0.14)}}}
			}
		} else {
			faceStyle.Background = ColorInset
			faceStyle.GroupStyle = &core.GroupStyle{Hover: &core.Style{Background: Mix(ColorInset, core.ColorText, 0.08)}, Active: &core.Style{Background: Mix(ColorInset, core.ColorText, 0.14)}}
		}
	default:
		faceStyle.Background, faceStyle.BorderWidth, faceStyle.BorderColor = ColorRaised, 1, core.ColorBorder
		faceStyle.GroupStyle = &core.GroupStyle{Hover: &core.Style{Background: core.ColorSurfaceHover}, Active: &core.Style{Background: core.ColorSurfacePressed}}
		faceStyleFunc = func() core.Style {
			s := FinOf(cx).Raised().Style()
			s.Transition = stateMotion(cx)
			return s
		}
	}
	icon := core.Icon{
		SVGFunc: b.Icon,
		Style:   core.Style{Width: core.Pt(b.glyph(size, 0.45)), Height: core.Pt(b.glyph(size, 0.45))},
	}
	if b.Tint != nil {
		icon.StyleFunc = func() core.Style { return core.Style{Color: b.Tint()} }
	} else if primary {
		icon.Style.Color = core.ColorAccentText
	} else {
		icon.Style.Color = core.ColorText
	}
	return Press{OnPress: b.OnPress, Scale: 0.96, Label: b.Label, LabelFunc: b.LabelFunc, Selected: b.Selected, Disabled: b.Disabled, OnFocusIn: b.OnFocusIn, OnFocusOut: b.OnFocusOut, TestID: b.TestID,
		HitSlop: max(0, (44-size)/2), Style: core.Style{Group: "button"}, Tooltip: b.tooltip(cx),
		Children: []core.Node{core.View{Style: faceStyle, StyleFunc: faceStyleFunc, Children: []core.Node{icon}}}}
}

// tooltip is the bubble that shows as the pointer rests on the button: Tooltip, else the label, and none while that is empty.
func (b IconButton) tooltip(cx *core.Scope) core.Node {
	text := b.Tooltip
	if text == nil {
		text = b.LabelFunc
	}
	if text == nil {
		if b.Label == "" {
			return nil
		}
		return tooltipBubbleShortcut(cx, b.Label, nil, b.Shortcut)
	}
	return core.Show{When: func() bool { return text() != "" }, Then: func(cx *core.Scope) core.Node { return tooltipBubbleShortcut(cx, "", text, b.Shortcut) }}
}

// glyph is the icon's size, ratio of size unless IconSize sets it.
func (b IconButton) glyph(size core.Points, ratio float64) core.Points {
	if b.IconSize != 0 {
		return b.IconSize
	}
	return size * core.Points(ratio)
}
