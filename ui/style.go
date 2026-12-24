package ui

import (
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// Weights, short.
const (
	Regular  = core.FontWeightNormal
	Medium   = core.FontWeightMedium
	Semibold = core.FontWeightSemibold
	Bold     = core.FontWeightBold
)

// constant is s as a string that may change.
func constant(s string) func() string { return func() string { return s } }

// Touch reports whether the device's primary pointing input is coarse
// (touches on a touch screen) rather than a fine pointer or none (as on
// a desktop, a Mac-idiom run, or a TV).
func Touch(cx *core.Scope) bool {
	return core.Untracked(cx, cx.Env().Pointer) == core.PointerCoarse
}

// finePointer reports whether the device has a fine pointing device that
// can hover (a mouse or trackpad), rather than touches or a TV remote.
func finePointer(cx *core.Scope) bool {
	return core.Untracked(cx, cx.Env().Pointer) == core.PointerFine
}

// showShortcuts reports whether shortcut hints should show, tracked on
// Env.HardwareKeyboard so attaching or detaching a physical keyboard
// updates them in place.
func showShortcuts(cx *core.Scope) bool {
	return cx.Env().HardwareKeyboard()
}

// RowHeight is a row's height.
const RowHeight core.Points = 36

// FillRest grows to fill its container.
var FillRest = core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), MinHeight: core.Pt(0)}

// transparent is no color that is set, unlike 0: a border kept for its
// width, a fill a state replaces.
var transparent = core.RGBA(0xffffff, 0)

// is reads an optional state.
func is(fn func() bool) bool { return fn != nil && fn() }

// ReduceMotion reports whether the user asked for less motion as the
// tree is built.
func ReduceMotion(cx *core.Scope) bool { return core.Untracked(cx, cx.Env().ReduceMotion) }

// quick is the transition of a control's fill and edge between states.
var quick = core.Transition{Duration: 120 * time.Millisecond, Easing: core.EaseOut,
	Properties: core.TransitionBackground | core.TransitionBorder}

// stateMotion is quick, or none under reduced motion. Read it in a
// StyleFunc so a runtime change of ReduceMotion follows in place.
func stateMotion(cx *core.Scope) core.Transition {
	if cx.Env().ReduceMotion() {
		return core.Transition{}
	}
	return quick
}

// The motion of popups, as macOS's: a menu or a dropdown (Menu,
// ContextMenu, Select, Combobox, DatePicker) shows at once and fades out,
// a Popover grows in from slightly smaller, and a Tooltip fades. Under
// reduced motion base's popupMotion skips both phases.
var (
	popupPop        = core.Transition{Duration: 140 * time.Millisecond, Easing: core.EaseOut, Properties: core.TransitionOpacity | core.TransitionTransform}
	popupFaded      = core.Style{Opacity: core.Alpha(0)}
	popoverStarting = core.Style{Opacity: core.Alpha(0), Transform: core.Transform{Scale: 0.96}}
	tooltipFade     = core.Transition{Duration: 120 * time.Millisecond, Easing: core.EaseOut, Properties: core.TransitionOpacity | core.TransitionTransform}
	tooltipStart    = core.Style{Opacity: core.Alpha(0), Transform: core.Transform{Scale: 0.96}}
	tooltipEnd      = core.Style{Opacity: core.Alpha(0)}
)

// The type the components set text in, by role: small print, running
// text, a control's text, a dialog's or a group's title, a page's
// heading, and code.
var (
	TypeCaption = core.Style{FontSize: 12, LineHeight: 16}
	TypeBody    = core.Style{FontSize: 13, LineHeight: 18}
	TypeLabel   = core.Style{FontSize: 13, LineHeight: 18, FontWeight: Medium}
	TypeTitle   = core.Style{FontSize: 15, LineHeight: 20, FontWeight: Semibold}
	TypeHeading = core.Style{FontSize: 20, LineHeight: 26, FontWeight: Semibold}
	TypeCode    = core.Style{FontSize: 12, LineHeight: 18, FontFamily: Mono}
)

// iconSize is an icon's size beside text of the body's size.
const iconSize core.Points = 16

// Smaller and larger radii than RadiusControl: marks inside controls
// (a checkbox, a chip), and capsules and circles.
const (
	RadiusSmall core.Points = 4
	RadiusFull  core.Points = 9999
)

// line is content in s, wrapping unless lines says how many it takes.
func line(content string, s core.Style, lines int) core.Node {
	return core.Text{Content: content, MaxLines: lines, Style: s}
}

// Dimmed is a disabled control: faded, with nothing under the pointer.
func Dimmed() *core.Style {
	return &core.Style{Opacity: core.Alpha(0.45), Cursor: core.CursorDefault}
}

// scrim is the backdrop behind a dialog or a sheet.
var scrim = core.Style{Background: Black(0.4)}

// surface is what every popup is drawn on, read in a StyleFunc: a card
// with the soft shadow of what floats.
func surface(cx *core.Scope) core.Style {
	return core.Style{Background: core.ColorSurface, Color: core.ColorText, CornerRadius: RadiusCard, BorderCurve: core.BorderCurveContinuous,
		BorderWidth: 1, BorderColor: core.ColorBorder, Shadows: FinOf(cx).Menu().Shadows}
}

// sheetPanel is a popup as a sheet at side, rounded where it meets the
// app, read in a StyleFunc.
func sheetPanel(cx *core.Scope, side core.Placement) core.Style {
	s := core.Style{Background: core.ColorSurface, Color: core.ColorText, Shadows: FinOf(cx).Menu().Shadows}
	const r = 16
	switch side {
	case core.PlaceTop:
		s.CornerRadii = core.Corners{BottomLeft: r, BottomRight: r}
	case core.PlaceLeft:
		s.CornerRadii = core.Corners{TopRight: r, BottomRight: r}
		s.Width, s.MaxWidth, s.Height = core.Pt(320), core.Pct(85), core.Pct(100)
	case core.PlaceRight:
		s.CornerRadii = core.Corners{TopLeft: r, BottomLeft: r}
		s.Width, s.MaxWidth, s.Height = core.Pt(320), core.Pct(85), core.Pct(100)
	default:
		s.CornerRadii = core.Corners{TopLeft: r, TopRight: r}
		s.MaxHeight = core.Pct(90)
	}
	return s
}

// sheetContent is a bottom sheet's padded content, clear of the safe
// area, under the grabber the sheet draws when grabber is set.
func sheetContent(children []core.Node, grabber bool, style core.Style, styleFunc func() core.Style) []core.Node {
	pad := core.All(16)
	if grabber {
		// The grabber stands 8 points from the top; the content keeps
		// the 8 points and gap it had below it.
		pad.Top = 8 + 12
	}
	contentStyle := core.Style{Padding: pad, PaddingEnv: core.EnvEdges{Bottom: core.EnvSafeArea}, Gap: 12, FlexShrink: core.Shrink(1)}.Merge(style)
	return []core.Node{core.View{Style: contentStyle, StyleFunc: styleFunc, Children: children}}
}

// tooltipBubble is a tooltip's look: content in the page's color on a
// small bubble of the text's.
func tooltipBubble(cx *core.Scope, content string, contentFunc func() string) core.Node {
	return tooltipBubbleShortcut(cx, content, contentFunc, "")
}

func tooltipBubbleShortcut(cx *core.Scope, content string, contentFunc func() string, shortcut string) core.Node {
	label := core.Text{Content: content, ContentFunc: contentFunc, Style: TypeCaption.Merge(core.Style{Color: core.ColorBackground})}
	if shortcut == "" {
		return core.View{Style: core.Style{CornerRadius: RadiusSmall, Padding: core.Symmetric(4, 8), MaxWidth: core.Pt(280), Background: core.ColorText},
			StyleFunc: func() core.Style {
				return core.Style{Shadows: FinOf(cx).Raised().Shadows}
			},
			Children: []core.Node{label}}
	}
	label.Style = TypeCaption.Merge(core.Style{FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), Color: core.ColorBackground})
	key := core.Show{
		When: func() bool { return showShortcuts(cx) },
		Then: func(cx *core.Scope) core.Node {
			return core.Text{
				ContentFunc: func() string { return cx.KeyLabel(shortcut) },
				MaxLines:    1,
				Style:       TypeCaption.Merge(core.Style{FlexShrink: core.NoShrink, Color: core.ColorBackground.Faded(0.6)}),
			}
		},
	}
	return core.View{
		Style: core.Style{
			Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8,
			CornerRadius: RadiusSmall, Padding: core.Symmetric(4, 8), MaxWidth: core.Pt(280),
			Background: core.ColorText,
		},
		StyleFunc: func() core.Style {
			return core.Style{Shadows: FinOf(cx).Raised().Shadows}
		},
		Children: []core.Node{label, key},
	}
}

// glyph returns an Icon sized to size points for a possibly-nil Lucide accessor.
func glyph(svg func() *core.SVG, size core.Points) core.Icon {
	return core.Icon{SVGFunc: svg, Style: core.Style{Width: core.Pt(size), Height: core.Pt(size)}}
}

// CardStyle is a card's flat bordered surface.
var CardStyle = core.Style{
	Background:   core.ColorSurface,
	CornerRadius: RadiusCard,
	BorderCurve:  core.BorderCurveContinuous,
	BorderWidth:  1,
	BorderColor:  core.ColorBorder,
}
