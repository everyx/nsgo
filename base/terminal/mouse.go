package terminal

import (
	"bytes"
	"math"
	"time"

	"github.com/nsgo-dev/nsgo/base/terminal/internal/vt"
	"github.com/nsgo-dev/nsgo/core"
)

// MouseScrollMultiplier scales a program's scrolling: Precision for touchpads, Discrete for mouse wheels. Zero uses Ghostty's defaults, 1 and 3; positive values are clamped to [0.01, 10000].
type MouseScrollMultiplier struct {
	Precision, Discrete float64
}

func mouseMultiplier(value, fallback float64) float64 {
	if value <= 0 || math.IsNaN(value) {
		return fallback
	}
	return min(max(value, .01), 10000)
}

func (v *view) mouseEnabled() bool {
	return !v.p.ReadOnly && (v.p.MouseReporting == nil || v.p.MouseReporting())
}

func (v *view) mouseBypass(e core.MouseButtonEvent) bool {
	if v.p.MouseReportingBypass != nil {
		return v.p.MouseReportingBypass(e)
	}
	return e.Modifiers.Shift
}

type wheelTarget uint8

const (
	wheelScrollback wheelTarget = iota
	wheelMouse
	wheelArrows
)

// wheelTarget is read with the terminal locked. A reporting preference cannot turn a program's explicit mouse mode into alternate-scroll keys.
func (v *view) wheelTarget(enabled bool) wheelTarget {
	t := v.t
	if t == nil || t.term == nil {
		return wheelScrollback
	}
	if t.term.MouseTracking() {
		if enabled {
			return wheelMouse
		}
		return wheelScrollback
	}
	if t.term.AltScreen() && t.term.Mode(vt.ModeAltScroll) && !v.p.ReadOnly {
		return wheelArrows
	}
	return wheelScrollback
}

// mouseShapeCursors maps GhosttyMouseShape values to core.Cursor. Shapes
// without a direct core.Cursor take the nearest equivalent.
var mouseShapeCursors = [...]core.Cursor{
	vt.MouseShapeDefault:      core.CursorDefault,
	vt.MouseShapeContextMenu:  core.CursorDefault,
	vt.MouseShapeHelp:         core.CursorHelp,
	vt.MouseShapePointer:      core.CursorPointer,
	vt.MouseShapeProgress:     core.CursorProgress,
	vt.MouseShapeWait:         core.CursorWait,
	vt.MouseShapeCell:         core.CursorCrosshair,
	vt.MouseShapeCrosshair:    core.CursorCrosshair,
	vt.MouseShapeText:         core.CursorText,
	vt.MouseShapeVerticalText: core.CursorText,
	vt.MouseShapeAlias:        core.CursorDefault,
	vt.MouseShapeCopy:         core.CursorDefault,
	vt.MouseShapeMove:         core.CursorMove,
	vt.MouseShapeNoDrop:       core.CursorNotAllowed,
	vt.MouseShapeNotAllowed:   core.CursorNotAllowed,
	vt.MouseShapeGrab:         core.CursorGrab,
	vt.MouseShapeGrabbing:     core.CursorGrabbing,
	vt.MouseShapeAllScroll:    core.CursorMove,
	vt.MouseShapeColResize:    core.CursorColResize,
	vt.MouseShapeRowResize:    core.CursorRowResize,
	vt.MouseShapeNResize:      core.CursorRowResize,
	vt.MouseShapeEResize:      core.CursorColResize,
	vt.MouseShapeSResize:      core.CursorRowResize,
	vt.MouseShapeWResize:      core.CursorColResize,
	vt.MouseShapeNEResize:     core.CursorNeswResize,
	vt.MouseShapeNWResize:     core.CursorNwseResize,
	vt.MouseShapeSEResize:     core.CursorNwseResize,
	vt.MouseShapeSWResize:     core.CursorNeswResize,
	vt.MouseShapeEWResize:     core.CursorColResize,
	vt.MouseShapeNSResize:     core.CursorRowResize,
	vt.MouseShapeNESWResize:   core.CursorNeswResize,
	vt.MouseShapeNWSEResize:   core.CursorNwseResize,
	vt.MouseShapeZoomIn:       core.CursorZoomIn,
	vt.MouseShapeZoomOut:      core.CursorZoomOut,
}

func mouseShapeCursor(shape int) core.Cursor {
	if shape >= 0 && shape < len(mouseShapeCursors) {
		return mouseShapeCursors[shape]
	}
	return core.CursorText
}

type hitState struct {
	wheel  wheelTarget
	cursor core.Cursor
}

// hitView keeps its native identity while mouse modes and pointer shapes change. The main screen's scrollback takes only a mouse wheel's notches, stepping lines by MouseScrollMultiplier as Ghostty does, so a touchpad's scrolls keep the platform's native scrolling and inertia.
func (v *view) hitView() core.Node {
	return core.Func(func(cx *core.Scope) core.Node {
		state := core.NewMemo(cx, func() hitState {
			v.rev.Get()
			enabled := v.mouseEnabled()
			if v.t == nil {
				return hitState{wheel: wheelScrollback, cursor: core.CursorText}
			}
			v.t.mu.Lock()
			defer v.t.mu.Unlock()
			cursor := core.CursorText
			if v.t.term != nil {
				cursor = mouseShapeCursor(v.t.term.MouseShape())
			}
			return hitState{wheel: v.wheelTarget(enabled), cursor: cursor}
		})
		element := core.NewElement(cx, core.View{})
		last := wheelScrollback
		cx.Effect(func() {
			st := state.Get()
			if st.wheel != last {
				v.wheelX, v.wheelY, last = 0, 0, st.wheel
			}
			cursor := st.cursor
			if v.linkOn.Get() {
				cursor = core.CursorPointer
			}
			props := core.View{NoFocus: true, TestID: v.testID("screen"),
				Style:       core.Style{Height: core.Pt(v.content.Get()), Cursor: cursor},
				OnPressDown: v.pressDown, OnPressUp: v.pressUp,
				OnMouseDown: v.mouseDown, OnMouseUp: v.mouseUp,
				OnMouseMove: v.mouseMove, OnMouseLeave: v.mouseLeave,
				OnLongPress: v.longPress, DelayLongPress: 200 * time.Millisecond}
			props.OnWheel = v.wheel
			props.WheelNotchesOnly = st.wheel == wheelScrollback
			if st.wheel == wheelMouse {
				// A program's right click must not also open a menu unless bypassed.
				props.OnContextMenu = v.contextMenu
			}
			element.Set(props)
		})
		return element
	})
}

func mouseButton(button core.MouseButton) int {
	switch button {
	case core.MouseButtonLeft:
		return vt.ButtonLeft
	case core.MouseButtonRight:
		return vt.ButtonRight
	case core.MouseButtonMiddle:
		return vt.ButtonMiddle
	case core.MouseButtonBack:
		return 8
	case core.MouseButtonForward:
		return 9
	}
	return vt.ButtonNone
}

func mouseMods(mods core.Modifiers) vt.Mods {
	var out vt.Mods
	if mods.Shift {
		out |= vt.ModShift
	}
	if mods.Control {
		out |= vt.ModCtrl
	}
	if mods.Alt {
		out |= vt.ModAlt
	}
	if mods.Platform {
		out |= vt.ModSuper
	}
	return out
}

// reportMouse encodes under t.mu. Cell protocols use cell centers on the integer geometry the ABI takes, avoiding drift from fractional advances. Pixel mode keeps the actual rendered pixels instead.
// It reports whether non-motion mouse input was refused by a full input queue.
func (v *view) reportMouse(action vt.MouseAction, button int, mods core.Modifiers, pos core.Point) bool {
	t := v.t
	if t.term == nil {
		return false
	}
	if v.mouse == nil {
		var err error
		if v.mouse, err = vt.NewMouseEncoder(); err != nil {
			return false
		}
	}
	cw, ch := max(int(v.cellW*v.ratio), 1), max(int(v.cellH*v.ratio), 1)
	col, row, px, py := v.cellAt(pos)
	x, y := (float32(col)+.5)*float32(cw), (float32(row)+.5)*float32(ch)
	width, height := v.cols*cw, v.rows*ch
	if t.term.Mode(vt.Mode(1016)) {
		x, y = float32(px), float32(py)
		width, height = int(float32(v.cols)*v.cellW*v.ratio), int(float32(v.rows)*v.cellH*v.ratio)
	}
	v.mouse.Sync(t.term, width, height, cw, ch, 0, 0, v.mouseHeld != 0)
	if data := v.mouse.Encode(action, button, mouseMods(mods), x, y); len(data) > 0 {
		copied := bytes.Clone(data)
		if action == vt.MouseMotion {
			t.in.pushMotion(copied)
			return false
		}
		return t.in.pushKind(copied, inputNormal) == pushRefused
	}
	return false
}

func (v *view) contextMenu(e core.ContextMenuEvent) {
	t := v.t
	if t == nil || !v.mouseEnabled() {
		e.Decline()
		return
	}
	t.mu.Lock()
	tracking := t.term != nil && t.term.MouseTracking()
	t.mu.Unlock()
	if !tracking {
		e.Decline()
		return
	}
	btn := core.MouseButtonEvent{
		Position:     e.Position,
		PagePosition: e.PagePosition,
		Modifiers:    e.Modifiers,
		Button:       core.MouseButtonRight,
		Clicks:       1,
		Pointer:      core.PointerMouse,
		Pressure:     0.5,
	}
	if v.mouseBypass(btn) {
		e.Decline()
	}
}

func (v *view) mouseDown(e core.MouseButtonEvent) {
	if e.Button == core.MouseButtonMiddle && v.p.MiddleClickAction == MiddleClickPasteFromSelection && !v.p.ReadOnly {
		if v.middlePastes(e) {
			return
		}
	}
	enabled := v.mouseEnabled()
	t := v.t
	if t == nil || !enabled {
		return
	}
	t.mu.Lock()
	tracking := t.term != nil && t.term.MouseTracking()
	t.mu.Unlock()
	if !tracking {
		return
	}
	bypassed := v.mouseBypass(e)
	var dropped bool
	defer func() {
		if dropped {
			t.notifyInputDropped()
		}
	}()
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.term == nil || !t.term.MouseTracking() {
		return
	}
	if bypassed {
		if e.Button < 8 {
			v.mouseBypassed |= 1 << e.Button
		}
		return
	}
	if e.Button < 8 {
		v.mouseBypassed &^= 1 << e.Button
	}
	col, row, _, _ := v.cellAt(e.Position)
	if e.Button == core.MouseButtonLeft && v.opensLinks(e.Modifiers) && v.linkAt(col, row).url != "" {
		return
	}
	if e.Button < 8 {
		v.mouseHeld |= 1 << e.Button
	}
	dropped = v.reportMouse(vt.MousePress, mouseButton(e.Button), e.Modifiers, e.Position)
	if v.setSelectionLocked(nil) {
		t.redraw()
	}
}

// middlePastes handles a middle click as MiddleClickPasteFromSelection. It
// reports false when the program's mouse tracking takes the button instead,
// unless MouseReportingBypass yields the click.
func (v *view) middlePastes(e core.MouseButtonEvent) bool {
	t := v.t
	if t == nil {
		return false
	}
	enabled := v.mouseEnabled()
	t.mu.Lock()
	tracking := t.term != nil && enabled && t.term.MouseTracking()
	t.mu.Unlock()
	if tracking {
		if !v.mouseBypass(e) {
			return false
		}
		if e.Button < 8 {
			t.mu.Lock()
			v.mouseBypassed |= 1 << e.Button
			t.mu.Unlock()
		}
	}
	if !v.cx.Env().PrimarySelection() {
		return true
	}
	v.sinkRef.Focus()
	v.pasteFromSelection()
	return true
}

func (v *view) mouseUp(e core.MouseButtonEvent) {
	t := v.t
	if t == nil {
		return
	}
	var dropped bool
	defer func() {
		if dropped {
			t.notifyInputDropped()
		}
	}()
	t.mu.Lock()
	defer t.mu.Unlock()
	if e.Button < 8 {
		v.mouseBypassed &^= 1 << e.Button
	}
	if e.Button >= 8 || v.mouseHeld&(1<<e.Button) == 0 {
		return
	}
	v.mouseHeld &^= 1 << e.Button
	dropped = v.reportMouse(vt.MouseRelease, mouseButton(e.Button), e.Modifiers, e.Position)
}

func (v *view) reportMotion(e core.MouseEvent) {
	enabled := v.mouseEnabled()
	t := v.t
	if t == nil || !enabled {
		return
	}
	t.mu.Lock()
	tracking := t.term != nil && t.term.MouseTracking()
	held := v.mouseHeld
	bypassedMask := v.mouseBypassed
	t.mu.Unlock()
	if !tracking {
		return
	}
	button := e.PressedButton
	if button != core.MouseButtonNone {
		if button < 8 && bypassedMask&(1<<button) != 0 {
			return
		}
	} else if bypassedMask != 0 {
		return
	}
	if button == core.MouseButtonNone {
		for b := core.MouseButtonLeft; b <= core.MouseButtonForward; b++ {
			if held&(1<<b) != 0 {
				button = b
				break
			}
		}
	}
	alreadyHeld := button != core.MouseButtonNone && button < 8 && held&(1<<button) != 0
	if !alreadyHeld && v.mouseBypass(core.MouseButtonEvent{
		Position: e.Position, PagePosition: e.PagePosition, Modifiers: e.Modifiers,
		Button: button, PointerState: e.PointerState,
	}) {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.term != nil && t.term.MouseTracking() {
		v.reportMouse(vt.MouseMotion, mouseButton(button), e.Modifiers, e.Position)
	}
}

// wheel follows a wheel's turn or a touchpad's scroll over the screen and reports whether it used it: the scrollback declines what it cannot move by, a horizontal turn or one past its top or bottom, so the scroll views around the terminal take it, as nested native scroll views chain.
func (v *view) wheel(e core.WheelEvent) bool {
	enabled := v.mouseEnabled()
	t := v.t
	if t == nil {
		return false
	}
	var dropped bool
	defer func() {
		if dropped {
			t.notifyInputDropped()
		}
	}()
	t.mu.Lock()
	defer t.mu.Unlock()
	mode := v.wheelTarget(enabled)
	if mode == wheelScrollback && !v.scrollbackMoves(e.Delta.Y) {
		v.wheelX, v.wheelY = 0, 0
		return false
	}
	if e.Phase == core.GestureBegan {
		v.wheelX, v.wheelY = 0, 0
	}
	xUnit, yUnit := float64(v.cellW), float64(v.cellH)
	mult := mouseMultiplier(v.p.MouseScrollMultiplier.Precision, 1)
	if !e.Touchpad {
		env := v.cx.Env()
		os := env.OS()
		if env.Simulated() {
			// Only a web build running as another OS sends wheel events while simulated, and they are its browser's; mini programs and the TUI send none.
			os = core.OSWeb
		}
		unit := wheelNotch(os)
		xUnit, yUnit, mult = unit, unit, mouseMultiplier(v.p.MouseScrollMultiplier.Discrete, 3)
	}
	// Delta moves the content, so a positive one scrolls up or left: the steps count the other way, down and right.
	x := wheelSteps(&v.wheelX, -float64(e.Delta.X)/max(xUnit, 1)*mult)
	y := wheelSteps(&v.wheelY, -float64(e.Delta.Y)/max(yUnit, 1)*mult)
	if mode == wheelScrollback {
		// The view's scroll layer follows the viewport as it redraws.
		if y != 0 {
			t.term.ScrollBy(y)
			t.redraw()
		}
		return true
	}
	if v.setSelectionLocked(nil) {
		t.redraw()
	}
	if mode == wheelMouse {
		for range abs(y) {
			button := vt.WheelDown
			if y < 0 {
				button = vt.WheelUp
			}
			if v.reportMouse(vt.MousePress, button, e.Modifiers, e.Position) {
				dropped = true
			}
		}
		for range abs(x) {
			button := vt.WheelRight
			if x < 0 {
				button = vt.WheelLeft
			}
			if v.reportMouse(vt.MousePress, button, e.Modifiers, e.Position) {
				dropped = true
			}
		}
	} else {
		sequence := "\x1b[B"
		if y < 0 {
			sequence = "\x1b[A"
		}
		if t.term.Mode(vt.ModeCursorKeys) {
			sequence = "\x1bOB"
			if y < 0 {
				sequence = "\x1bOA"
			}
		}
		for range abs(y) {
			if t.in.pushKind([]byte(sequence), inputNormal) == pushRefused {
				dropped = true
			}
		}
	}
	t.redraw()
	return true
}

// scrollbackMoves reports whether the scrollback can move by a wheel's vertical delta dy, which moves the content: down, toward its top, for a positive one, while rows are above the viewport, and up toward the screen for a negative one while it shows the scrollback; a horizontal turn moves nothing. It is called with the terminal's lock held.
func (v *view) scrollbackMoves(dy core.Points) bool {
	term := v.t.term
	switch {
	case term == nil:
		return false
	case dy > 0:
		return term.Scrollbar().Offset > 0
	case dy < 0:
		return !term.AtBottom()
	}
	return false
}

// wheelNotch is how far a mouse wheel's notch moves content on os: a line of UIKit's and AppKit's 40 points on Apple's systems, which Ghostty's multiplier counts, and elsewhere a notch, which Ghostty counts: browsers' 100 points, and three 33-point lines on Windows, Linux and Android.
func wheelNotch(os core.OS) float64 {
	switch os {
	case core.OSMacOS, core.OSIOS:
		return 40
	case core.OSWeb:
		return 100
	}
	return 99
}

func wheelSteps(pending *float64, delta float64) int {
	if math.IsNaN(delta) || math.IsInf(delta, 0) {
		return 0
	}
	*pending += delta
	steps := int(math.Trunc(*pending))
	*pending -= float64(steps)
	return steps
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
