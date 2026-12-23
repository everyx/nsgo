package terminal

import (
	"math"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/base/terminal/locales"
	"github.com/nsgo-dev/nsgo/core"
)

// Action is a terminal action, named after Ghostty's. Actions belonging to an app's windows or tabs stay in the app's own keymap.
type Action uint8

const (
	CopyToClipboard Action = iota
	PasteFromClipboard
	SelectAll
	ClearScreen
	IncreaseFontSize
	DecreaseFontSize
	ResetFontSize
	SetFontSize
	// Ignore consumes the binding without sending input to the program.
	Ignore
	// PreviousCommandMark scrolls to the previous OSC 133 command prompt in scrollback.
	PreviousCommandMark
	// NextCommandMark scrolls to the next OSC 133 command prompt in scrollback.
	NextCommandMark
	// ScrollToTop scrolls the viewport to the top of the scrollback.
	ScrollToTop
	// ScrollToBottom scrolls the viewport to the bottom (the active screen).
	ScrollToBottom
	// ScrollPageUp scrolls the viewport up by one page, or Amount pages when set.
	ScrollPageUp
	// ScrollPageDown scrolls the viewport down by one page, or Amount pages when set.
	ScrollPageDown
	// PasteFromSelection pastes the primary selection, as Ghostty's paste_from_selection.
	PasteFromSelection
)

// Keybind binds Key, as core.Scope.OnKey names it, to Action. Amount is the point size for SetFontSize and the step for Increase/DecreaseFontSize, one point when zero. Bindings run only while the terminal input is focused and no input method is composing.
type Keybind struct {
	Key    string
	Action Action
	Amount core.Points
}

// RightClickAction is what the view does on a secondary click. A program that captures the mouse takes it before these UI actions, unless MouseReportingBypass yields the click.
type RightClickAction uint8

const (
	RightClickContextMenu RightClickAction = iota
	RightClickPaste
	RightClickCopy
	RightClickCopyOrPaste
	RightClickIgnore
)

// CopyOnSelect chooses where the view copies a finished selection (mouse
// selection, long press, or SelectAll). CopyOnSelectOff is the zero value.
type CopyOnSelect uint8

const (
	// CopyOnSelectOff leaves selections uncopied until an explicit Copy action.
	CopyOnSelectOff CopyOnSelect = iota
	// CopyOnSelectPrimary copies selections to the primary selection where the
	// platform supports it (Env.PrimarySelection), without touching the regular
	// clipboard.
	CopyOnSelectPrimary
	// CopyOnSelectClipboard copies selections to the system clipboard on all
	// platforms.
	CopyOnSelectClipboard
)

// MiddleClickAction is what the view does on a middle click. A program that captures the mouse takes it before these UI actions, unless MouseReportingBypass yields the click.
type MiddleClickAction uint8

const (
	// MiddleClickIgnore leaves a middle click to selection and the app.
	MiddleClickIgnore MiddleClickAction = iota
	// MiddleClickPasteFromSelection pastes the primary selection on a middle
	// click whenever the platform supports it (Env.PrimarySelection). Apps that
	// want to follow the desktop preference can gate this option on
	// Env.PrimaryPaste().
	MiddleClickPasteFromSelection
)

func configuredFontSize(font core.Font) core.Points {
	if font.Size <= 0 || math.IsNaN(float64(font.Size)) {
		return 13
	}
	return font.Size
}

// FontSize reports the view's current point size, tracked for controls that display it. It returns zero while the view is unmounted.
func (r *Ref) FontSize() core.Points {
	if r == nil || r.v == nil {
		return 0
	}
	return r.v.fontSize.Get()
}

// SetFontSize sets the view's point size, clamped to Ghostty's range of 1–255 points. It does not restart the terminal or replace its input.
func (r *Ref) SetFontSize(size core.Points) {
	if r != nil && r.v != nil {
		r.v.setFontSize(size)
	}
}

// Perform runs an action on the mounted view, returning false for an unknown action or an unavailable session operation.
func (r *Ref) Perform(action Action, amount core.Points) bool {
	return r != nil && r.v != nil && r.v.perform(action, amount)
}

func (v *view) setFontSize(size core.Points) bool {
	if math.IsNaN(float64(size)) || math.IsInf(float64(size), 0) {
		return false
	}
	v.fontSize.Set(min(max(size, 1), 255))
	return true
}

func (v *view) perform(action Action, amount core.Points) bool {
	if (action >= IncreaseFontSize && action <= SetFontSize || action == ScrollPageUp || action == ScrollPageDown) &&
		(math.IsNaN(float64(amount)) || math.IsInf(float64(amount), 0)) {
		return false
	}
	if amount == 0 {
		amount = 1
	}
	switch action {
	case IncreaseFontSize:
		return v.setFontSize(v.fontSize.Get() + min(max(amount, 0), 255))
	case DecreaseFontSize:
		return v.setFontSize(v.fontSize.Get() - min(max(amount, 0), 255))
	case ResetFontSize:
		return v.setFontSize(configuredFontSize(v.p.Font))
	case SetFontSize:
		return v.setFontSize(amount)
	case Ignore:
		return true
	}
	if v.t == nil {
		return false
	}
	switch action {
	case CopyToClipboard:
		v.copy()
	case PasteFromClipboard:
		v.paste()
	case PasteFromSelection:
		v.pasteFromSelection()
	case SelectAll:
		v.selectAll()
	case ClearScreen:
		return v.t.ClearScreen()
	case PreviousCommandMark:
		return v.t.PreviousCommandMark()
	case NextCommandMark:
		return v.t.NextCommandMark()
	case ScrollToTop:
		return v.scrollToTop()
	case ScrollToBottom:
		return v.scrollToBottom()
	case ScrollPageUp:
		pages := max(int(math.Round(float64(amount))), 1)
		return v.scrollPages(-pages)
	case ScrollPageDown:
		pages := max(int(math.Round(float64(amount))), 1)
		return v.scrollPages(pages)
	default:
		return false
	}
	return true
}

func (v *view) bindActions(register func(string, func())) {
	bind := func(key string, action Action, amount core.Points) {
		register(key, func() { v.perform(action, amount) })
	}
	bind("mod+=", IncreaseFontSize, 1)
	bind("mod+shift+=", IncreaseFontSize, 1)
	bind("mod+-", DecreaseFontSize, 1)
	bind("mod+0", ResetFontSize, 0)
	for _, binding := range v.p.Keybinds {
		bind(binding.Key, binding.Action, binding.Amount)
	}
}

// withContextMenu adds a hit wrapper inside the existing root, preserving the root's style, reference and geometry. Its trigger is unstyled.
func (v *view) withContextMenu(children []core.Node) []core.Node {
	p := &v.p
	if p.RightClickAction == RightClickIgnore {
		return children
	}
	fill := core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0)}
	if p.RightClickAction != RightClickContextMenu {
		return []core.Node{core.View{Style: fill, OnContextMenu: func(core.ContextMenuEvent) {
			switch p.RightClickAction {
			case RightClickPaste:
				v.paste()
			case RightClickCopy:
				v.copy()
			case RightClickCopyOrPaste:
				if v.selected.Get() {
					v.copy()
				} else {
					v.paste()
				}
			}
		}, Children: children}}
	}
	m := func() locales.Messages { return locales.For(v.cx) }
	item := func(id string, label func() string, action Action, disabled func() bool) core.Node {
		var itemChildren []core.Node
		if p.MenuItemLeading != nil {
			if lead := p.MenuItemLeading(v.cx, action); lead != nil {
				itemChildren = append(itemChildren, lead)
			}
		}
		itemChildren = append(itemChildren, core.Text{ContentFunc: label, MaxLines: 1, Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1)}})
		return base.MenuItem{TestID: v.testID("menu-" + id), LabelFunc: label, Disabled: disabled,
			Class: p.MenuItemClass, Style: p.MenuItemStyle, StyleFunc: p.MenuItemStyleFunc,
			OnSelect: func() { v.perform(action, 0) },
			Children: itemChildren}
	}
	return []core.Node{base.ContextMenu{Style: fill,
		Offset: 2, Margin: 8,
		Trigger:    core.View{Style: fill, Children: children},
		PopupClass: p.MenuClass, PopupStyle: p.MenuStyle, PopupStyleFunc: p.MenuStyleFunc,
		Children: []core.Node{
			item("copy", func() string { return m().Copy() }, CopyToClipboard, func() bool { return !v.selected.Get() }),
			item("paste", func() string { return m().Paste() }, PasteFromClipboard, func() bool { return v.t == nil || p.ReadOnly }),
			item("select-all", func() string { return m().SelectAll() }, SelectAll, func() bool { return v.t == nil }),
			item("clear", func() string { return m().Clear() }, ClearScreen, func() bool {
				v.rev.Get()
				if v.t == nil {
					return true
				}
				v.t.mu.Lock()
				defer v.t.mu.Unlock()
				return v.t.term == nil || v.t.term.AltScreen()
			}),
		}}}
}
