//go:build linux && !android

package linux

// Anchored overlays shown past the edges of their window
// (driver.ViewProps.BeyondWindow), each in a popover of its own, a popup
// surface the compositor places against a box in the window (an xdg_popup
// on Wayland, an override-redirect window on X11), flipping or sliding it
// to keep it on screen as the system's menus are (NSH's popup.rs).
//
// A Wayland client knows neither where its window is on screen nor the work
// area, so the core does not place these overlays: it lays each out in the
// size of the window's monitor and puts it on its side of its anchor as if
// nothing were in the way (OverlayPlacedByPlatform), giving the box to put
// it beside (ViewProps.OverlayAnchor). The popover goes against that box on
// that side, and where the compositor put it, the side it flipped to and
// the room it had included, goes back to the core (EventOverlayPlaced),
// which moves the overlay's frame there.
//
// The overlay's view stays in its window's tree, at its frame in the root
// view's coordinates: hit testing, focus, the keyboard and accessibility go
// on as for any view of the window. Only its drawing moves: the root view's
// snapshot records the overlay's render node aside, and the popover's
// painter draws that node, the overlay's own shadows on a see-through
// surface around it, the popover's theme taken off. The popover's input
// region is the overlay's frame, so presses on its shadow go below; the
// window's own input controllers take its input at the same point of the
// root view. The popover is not autohide, so the window keeps the keyboard.
//
// A display without a compositing manager cannot show a see-through
// surface: there the overlays stay in their window.

import (
	"math"
	"slices"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// popupCSS takes the popover's theme off: no frame, background, shadow,
// arrow or padding around what the overlay draws.
const popupCSS = `popover.nsgo-popup, popover.nsgo-popup > contents {
	background: none; border: none; border-radius: 0; box-shadow: none;
	margin: 0; padding: 0; min-width: 0; min-height: 0;
}
popover.nsgo-popup > arrow { min-width: 0; min-height: 0; }`

// popupMotionRoom is room around an overlay's frame for what its children
// draw past it in motion, beyond its own shadows.
const popupMotionRoom = 12

const offMeasure = objectClassSize + 12*8

var (
	gtkPopoverNew               func() uintptr
	gtkPopoverSetChild          func(uintptr, uintptr)
	gtkPopoverSetAutohide       func(uintptr, int32)
	gtkPopoverSetCascadePopdown func(uintptr, int32)
	gtkPopoverSetOffset         func(uintptr, int32, int32)
	gtkPopoverPresent           func(uintptr)
	gtkWidgetSetCanFocus        func(uintptr, int32)
	gdkPopupGetPositionX        func(uintptr) int32
	gdkPopupGetPositionY        func(uintptr) int32
	gdkPopupGetRectAnchor       func(uintptr) int32
	gdkEventGetSurface          func(uintptr) uintptr

	cbPainterSnapshot, cbPainterMeasure, cbPainterClassInit uintptr
	cbPopupRealize, cbPopupLayout                           uintptr
	painterType                                             uintptr

	bindOverlayPopups = sync.OnceFunc(func() {
		gtk := func(fn any, name string) { purego.RegisterLibFunc(fn, gtkLib, name) }
		gtk(&gtkPopoverNew, "gtk_popover_new")
		gtk(&gtkPopoverSetChild, "gtk_popover_set_child")
		gtk(&gtkPopoverSetAutohide, "gtk_popover_set_autohide")
		gtk(&gtkPopoverSetCascadePopdown, "gtk_popover_set_cascade_popdown")
		gtk(&gtkPopoverSetOffset, "gtk_popover_set_offset")
		gtk(&gtkPopoverPresent, "gtk_popover_present")
		gtk(&gtkWidgetSetCanFocus, "gtk_widget_set_can_focus")
		gtk(&gdkPopupGetPositionX, "gdk_popup_get_position_x")
		gtk(&gdkPopupGetPositionY, "gdk_popup_get_position_y")
		gtk(&gdkPopupGetRectAnchor, "gdk_popup_get_rect_anchor")
		gtk(&gdkEventGetSurface, "gdk_event_get_surface")
		bindLook()
		bindWindowLimits()
		cbPainterSnapshot = newCallback(painterSnapshotCallback)
		cbPainterMeasure = newCallback(painterMeasureCallback)
		cbPainterClassInit = newCallback(func(class, data uintptr) {
			setSlot(class, offSnapshot, cbPainterSnapshot)
			setSlot(class, offMeasure, cbPainterMeasure)
		})
		cbPopupRealize = newCallback(popupRealizeCallback)
		cbPopupLayout = newCallback(popupLayoutCallback)
		var widget gTypeQuery
		gTypeQueryFn(gtkWidgetGetType(), &widget)
		painterType = gTypeRegisterStaticSimple(gtkWidgetGetType(), cstr("NsgoPopupPainter"), widget.classSize,
			cbPainterClassInit, widget.instanceSize, 0, 0)
	})
	popupStyled bool
	// overlayPopups are the open popups, by their handle, which their
	// widgets' callbacks and input controllers carry.
	overlayPopups = map[uintptr]*overlayPopup{}
)

// pendingOverlay is the render node of an overlay captured by the root
// view's snapshot before its popup opens, so the popup's first frame already
// has its content and the window does not paint it in the meantime.
type pendingOverlay struct {
	node   uintptr
	origin driver.Point
}

// overlayPopup is an overlay shown in a popover of its own.
type overlayPopup struct {
	w      *window
	v      *view
	handle uintptr
	// popover is the popup and painter what it shows, the render node of
	// the overlay its root view recorded (node).
	popover, painter, node uintptr
	// above are the render nodes of the Topmost overlays the window shows
	// after this one, as a drag's preview: the popup draws them over its
	// overlay where they cross it, as the window would.
	above []uintptr
	// offset is where the root view's origin is in the painter for input
	// mapping, nodeOrigin is the allocated frame origin baked into node when
	// captureOverlay recorded it, and width/height are the painter's size.
	offX, offY    float32
	nodeOrigin    driver.Point
	width, height int32
	// marginX and marginY are the room around the frame the popup has.
	marginX, marginY float32
	// inputRect is the frame in the popup's surface as it was last placed (syncInputRegion).
	inputRect cairoRectInt
	// request is the box and side the popup was last placed against, and
	// the overlay's size then: placed again only when they or margins change.
	request      driver.Bounds
	side         uint8
	appliedSide  uint8
	flipAdjusted bool
	// unplaced is the compositor's flip on its way to the side it chose:
	// laid out with the offset of the side asked, the popup draws nothing
	// until it is placed again there, rather than a frame off its anchor.
	unplaced   bool
	size       driver.Size
	placedOnce bool
	// want is where the core put the overlay as it was last placed.
	want driver.Point
	// at is where GDK last had the popup on its window's surface, and shadow how far into the surface the window's content started then (shadowAt).
	at     [2]int32
	shadow [2]float64
	atSet  bool
	// told is where the core was last told the popup went.
	told    driver.Event
	toldSet bool
}

// popupsEnabled reports whether overlays show past the window: with a
// compositor to show a see-through popup.
func popupsEnabled(widget uintptr) bool {
	bindLook()
	display := gdkDisplayGetDefault()
	return display != 0 && gdkDisplayIsComposited(display) != 0
}

// syncPopupsCallback runs the deferred popup sync on the main loop, at the
// default idle priority: gtk_popover_popup blocks on the Wayland popup's
// configure, which needs the loop's Wayland source and frame commit to run
// first.
func syncPopupsCallback(data uintptr) int32 {
	if !loopWork.start(cbSyncPopups, data) {
		return 0
	}
	return syncPopupsWork(data)
}

func syncPopupsWork(data uintptr) int32 {
	if w := windowOf(data); w != nil {
		w.popupSyncPosted = false
		if !w.closing.Load() {
			w.syncPopups()
		}
	}
	return 0
}

// queuePopupSync schedules syncPopups after the frame's layout and paint,
// where Wayland requests have been flushed.
func (w *window) queuePopupSync() {
	if w.popupSyncPosted {
		return
	}
	w.popupSyncPosted = true
	loopWork.add(gPriorityPostDraw, cbSyncPopups, w.handle, syncPopupsWork)
}

// syncPopups runs after each batch: the root view hears its monitor's
// size, the overlays marked past the window get a popup, those no longer
// marked lose theirs, and each popup goes against its box.
func (w *window) syncPopups() {
	if w.closing.Load() {
		return
	}
	bindOverlayPopups()
	root := w.view(w.root)
	enabled := root != nil && root.widget != 0 && popupsEnabled(root.widget)
	w.tellOverlayRoom(root, enabled)
	droppedPending := false
	for v := range w.pendingOverlays {
		if !enabled || root == nil || v == nil || v.deleted || v.parent != root || !showsBeyond(v) {
			w.dropPendingOverlay(v)
			droppedPending = true
		}
	}
	for _, p := range slices.Clone(w.overlayPopups) {
		if !enabled || p.v.deleted || p.v.parent != root || !showsBeyond(p.v) {
			p.close()
		}
	}
	if !enabled {
		if droppedPending && root != nil && root.widget != 0 {
			gtkWidgetQueueDraw(root.widget)
		}
		return
	}
	for _, v := range root.children {
		if v != nil && v.widget != 0 && showsBeyond(v) && w.popupOf(v) == nil {
			w.openPopup(root, v)
		}
	}
	for _, p := range w.overlayPopups {
		p.place()
	}
}

// showsBeyond reports whether the core placed v for a popup of its own.
func showsBeyond(v *view) bool { return v.viewProps().BeyondWindow && !v.viewStyle().Hidden }

// popupOf returns the popup showing overlay v, nil while it shows in the
// window.
func (w *window) popupOf(v *view) *overlayPopup {
	for _, p := range w.overlayPopups {
		if p.v == v {
			return p
		}
	}
	return nil
}

// popupShowing returns the popup showing overlay v, nil for any other view
// or while it shows in the window; it costs nothing while none is open.
func (w *window) popupShowing(v *view) *overlayPopup {
	if v == nil || len(w.overlayPopups) == 0 {
		return nil
	}
	return w.popupOf(v)
}

// tellOverlayRoom gives the root view the size of its window's monitor, or
// none while its overlays stay in it.
func (w *window) tellOverlayRoom(root *view, enabled bool) {
	if w.engine == nil {
		return
	}
	var room driver.Size
	ok := false
	if enabled {
		if native := gtkWidgetGetNative(root.widget); native != 0 {
			if surface := gtkNativeGetSurface(native); surface != 0 {
				if monitor := gdkDisplayGetMonitorAtSurface(gdkDisplayGetDefault(), surface); monitor != 0 {
					var g gdkMonitorRectangle
					gdkMonitorGetGeometry(monitor, &g)
					room, ok = driver.Size{Width: driver.Points(g.Width), Height: driver.Points(g.Height)}, g.Width > 0
				}
			}
		}
	}
	if ok == w.overlayRoomSent && room == w.overlayRoom {
		return
	}
	w.overlayRoom, w.overlayRoomSent = room, ok
	ev := driver.Event{Kind: driver.EventOverlayArea}
	if ok {
		ev.Index, ev.Size = driver.OverlayPlacedByPlatform, room
	}
	w.engine.Dispatch(ev)
}

// openPopup shows overlay v of root in a popover of its own.
func (w *window) openPopup(root, v *view) {
	if !popupStyled {
		popupStyled = true
		provider := gtkCssProviderNew()
		gtkCssProviderLoadFromString(provider, cstr(popupCSS))
		gtkStyleContextAddForDisplay(gdkDisplayGetDefault(), provider, 800+2)
	}
	h := nextHandle.Add(1)
	p := &overlayPopup{w: w, v: v, handle: h}
	if node, origin, ok := w.takePendingOverlay(v); ok {
		p.node, p.nodeOrigin = node, origin
	}
	overlayPopups[h] = p
	p.painter = gObjectRef(gObjectNew(painterType, nil))
	setWidget(p.painter, widgetRef{w: w, popup: p})
	p.popover = gtkPopoverNew()
	gtkWidgetAddCSSClass(p.popover, cstr("nsgo-popup"))
	gtkPopoverSetHasArrow(p.popover, 0)
	// Not modal: it takes neither the keyboard nor a grab, so the window
	// keeps the focus, and it hides only when the core hides it.
	gtkPopoverSetAutohide(p.popover, 0)
	gtkPopoverSetCascadePopdown(p.popover, 0)
	gtkWidgetSetCanFocus(p.popover, 0)
	// Its alignment is the overlay's start as the core placed it, already
	// mirrored in a right-to-left layout.
	gtkWidgetSetDirection(p.popover, 1) // GTK_TEXT_DIR_LTR
	gtkPopoverSetChild(p.popover, p.painter)
	gtkWidgetSetParent(p.popover, w.surface)
	gSignalConnect(p.popover, "realize", cbPopupRealize, h)
	w.setupPointerInputs(p.popover, h)
	w.overlayPopups = append(w.overlayPopups, p)
	w.syncScrollContent(root)
	p.place()
	gtkPopoverPopup(p.popover)
	// The window no longer draws it.
	gtkWidgetQueueDraw(root.widget)
}

// close takes p's popover away; the window draws its overlay again while
// it stays there.
func (p *overlayPopup) close() {
	w := p.w
	w.overlayPopups = slices.DeleteFunc(w.overlayPopups, func(q *overlayPopup) bool { return q == p })
	delete(overlayPopups, p.handle)
	gtkPopoverPopdown(p.popover)
	gtkWidgetUnparent(p.popover)
	forgetWidget(p.painter)
	gObjectUnref(p.painter)
	if p.node != 0 {
		gskRenderNodeUnref(p.node)
		p.node = 0
	}
	p.dropAbove()
	if root := w.view(w.root); root != nil && root.widget != 0 {
		w.syncScrollContent(root)
		gtkWidgetQueueDraw(root.widget)
	}
}

// closePopups closes the window's popups as it goes.
func (w *window) closePopups() {
	for _, p := range slices.Clone(w.overlayPopups) {
		p.close()
	}
	w.dropPendingOverlays()
}

// presentPopups re-presents open popups when the parent surface's allocation
// changes (window resize or chrome shift).
func (w *window) presentPopups() {
	if gtkPopoverPresent == nil {
		return
	}
	for _, p := range w.overlayPopups {
		if p.placedOnce && p.popover != 0 {
			gtkWidgetQueueAllocate(p.popover) // a popover presents only for an allocation it needs
			gtkPopoverPresent(p.popover)
		}
	}
}

// windowMoved places the open popups again once GDK knows where X11 has the window. A popup GDK places before that, as the window manager puts a window just opened or maximized elsewhere, ends off by that move.
func (w *window) windowMoved() {
	w.presentPopups()
	for _, p := range slices.Clone(w.overlayPopups) {
		if p.unplaced {
			continue // its flip lands with a layout of its own, until which it draws nothing
		}
		if native := gtkWidgetGetNative(p.popover); native != 0 {
			if s := gtkNativeGetSurface(native); s != 0 {
				p.placed(s)
			}
		}
	}
}

// place puts p against its overlay's box, on the side the core requested,
// when the box, side, size or shadow margins changed. When the anchor stays
// the same across a resize, it keeps the side the compositor chose so a
// flipped popup does not jump back across its anchor.
func (p *overlayPopup) place() {
	v := p.v
	f := v.frame
	mx, my := popupMargin(v.viewStyle())
	marginChanged := mx != p.marginX || my != p.marginY
	p.marginX, p.marginY = mx, my
	offX, offY := mx-float32(f.Origin.X), my-float32(f.Origin.Y)
	if offX != p.offX || offY != p.offY {
		p.offX, p.offY = offX, offY
	}
	if marginChanged && p.painter != 0 && gtkWidgetQueueDraw != nil {
		gtkWidgetQueueDraw(p.painter)
	}
	width, height := int32(math.Ceil(float64(f.Size.Width)+float64(mx)*2)), int32(math.Ceil(float64(f.Size.Height)+float64(my)*2))
	if width != p.width || height != p.height {
		p.width, p.height = width, height
		if p.painter != 0 && gtkWidgetQueueResize != nil {
			gtkWidgetQueueResize(p.painter)
		}
	}
	box, side := v.viewProps().OverlayAnchor, v.viewProps().OverlaySide
	reapply, appliedSide := p.planPlacement(box, side, f.Size, marginChanged)
	if !reapply {
		return
	}
	wantOrigin := popupWantOrigin(box, side, f.Size)
	p.placedOnce, p.request, p.side, p.appliedSide, p.flipAdjusted, p.size, p.want =
		true, box, side, appliedSide, false, f.Size, wantOrigin
	placementFrame := flippedPopupFrame(box, side, appliedSide, driver.Bounds{Origin: wantOrigin, Size: f.Size})
	p.applyPlacement(box, appliedSide, placementFrame, mx, my)
}

// planPlacement reports whether p needs to re-apply its popover placement and
// which side to request, preserving appliedSide across same-anchor resizes.
func (p *overlayPopup) planPlacement(box driver.Bounds, side uint8, size driver.Size, marginChanged bool) (bool, uint8) {
	if p.placedOnce && !marginChanged && box == p.request && side == p.side && size == p.size {
		return false, p.appliedSide
	}
	appliedSide := side
	if p.placedOnce && side == p.side && samePopupAnchor(p.request, box, side, p.size, size) {
		appliedSide = p.appliedSide
	}
	return true, appliedSide
}

// popupWantOrigin recovers the unslid, unflipped frame origin encoded in
// OverlayAnchor box for requested side and overlay size.
func popupWantOrigin(box driver.Bounds, side uint8, size driver.Size) driver.Point {
	switch side {
	case driver.OverlaySideTop:
		return driver.Point{X: box.Origin.X, Y: box.Origin.Y - size.Height}
	case driver.OverlaySideLeft:
		return driver.Point{X: box.Origin.X - size.Width, Y: box.Origin.Y}
	case driver.OverlaySideRight:
		return driver.Point{X: box.Origin.X + box.Size.Width, Y: box.Origin.Y}
	default:
		return driver.Point{X: box.Origin.X, Y: box.Origin.Y + box.Size.Height}
	}
}

// samePopupAnchor reports whether newBox represents the same anchor as oldBox
// on requested side after an overlay resize or shadow-margin update.
func samePopupAnchor(oldBox, newBox driver.Bounds, side uint8, oldSize, newSize driver.Size) bool {
	switch side {
	case driver.OverlaySideLeft, driver.OverlaySideRight:
		if newBox.Origin.X != oldBox.Origin.X || newBox.Size.Width != oldBox.Size.Width {
			return false
		}
		if newSize.Height == oldSize.Height {
			return newBox.Origin.Y == oldBox.Origin.Y
		}
		dy := newBox.Origin.Y - oldBox.Origin.Y
		dh := oldSize.Height - newSize.Height
		return dy >= min(0, dh)-1 && dy <= max(0, dh)+1
	default:
		if newBox.Origin.Y != oldBox.Origin.Y || newBox.Size.Height != oldBox.Size.Height {
			return false
		}
		if newSize.Width == oldSize.Width {
			return newBox.Origin.X == oldBox.Origin.X
		}
		dx := newBox.Origin.X - oldBox.Origin.X
		dw := oldSize.Width - newSize.Width
		return dx >= min(0, dw)-1 && dx <= max(0, dw)+1
	}
}

func (p *overlayPopup) applyPlacement(box driver.Bounds, side uint8, f driver.Bounds, mx, my float32) {
	rect, ox, oy := popupLayout(box, side, f, mx, my)
	// What GTK takes of the gap to the box, for its theme's arrow, given
	// back.
	switch g := p.w.popupGap; side {
	case driver.OverlaySideTop:
		oy -= g
	case driver.OverlaySideLeft:
		ox -= g
	case driver.OverlaySideRight:
		ox += g
	default:
		oy += g
	}
	const alignFill, alignStart = 0, 1
	const posLeft, posRight, posTop, posBottom = 0, 1, 2, 3
	pos := int32(posBottom)
	switch side {
	case driver.OverlaySideTop:
		pos = posTop
	case driver.OverlaySideLeft:
		pos = posLeft
	case driver.OverlaySideRight:
		pos = posRight
	}
	if pos == posTop || pos == posBottom {
		gtkWidgetSetHalign(p.popover, alignStart)
		gtkWidgetSetValign(p.popover, alignFill)
	} else {
		gtkWidgetSetValign(p.popover, alignStart)
		gtkWidgetSetHalign(p.popover, alignFill)
	}
	gtkPopoverSetPosition(p.popover, pos)
	// The box is in the root view's coordinates, the popover's parent the
	// surface the root view fills.
	gtkPopoverSetPointingTo(p.popover, &rect)
	gtkPopoverSetOffset(p.popover, ox, oy)
	gtkPopoverPresent(p.popover)
}

// flippedPopupFrame mirrors frame f across box when the compositor flips a
// popup from wantSide to actualSide so its shadow margin offset is computed
// for the side it actually landed on.
func flippedPopupFrame(box driver.Bounds, wantSide, actualSide uint8, f driver.Bounds) driver.Bounds {
	out := f
	switch {
	case wantSide == driver.OverlaySideBottom && actualSide == driver.OverlaySideTop:
		gap := f.Origin.Y - (box.Origin.Y + box.Size.Height)
		out.Origin.Y = box.Origin.Y - f.Size.Height - gap
	case wantSide == driver.OverlaySideTop && actualSide == driver.OverlaySideBottom:
		gap := box.Origin.Y - (f.Origin.Y + f.Size.Height)
		out.Origin.Y = box.Origin.Y + box.Size.Height + gap
	case wantSide == driver.OverlaySideRight && actualSide == driver.OverlaySideLeft:
		gap := f.Origin.X - (box.Origin.X + box.Size.Width)
		out.Origin.X = box.Origin.X - f.Size.Width - gap
	case wantSide == driver.OverlaySideLeft && actualSide == driver.OverlaySideRight:
		gap := box.Origin.X - (f.Origin.X + f.Size.Width)
		out.Origin.X = box.Origin.X + box.Size.Width + gap
	}
	return out
}

// popupLayout returns the rectangle and offset that put a popup of frame
// (in the root view's coordinates, mx and my around it) where the core
// placed it against box on side, the popover's start on the rectangle's.
// Positive gaps stay in the rectangle; negative margins (shadow/motion room
// extending into box) stay in the offset so the rectangle stays within box.
func popupLayout(box driver.Bounds, side uint8, f driver.Bounds, mx, my float32) (gdkRectangle, int32, int32) {
	ax, ay := float32(box.Origin.X), float32(box.Origin.Y)
	aw, ah := max(float32(box.Size.Width), 1), max(float32(box.Size.Height), 1)
	left, top := float32(f.Origin.X)-mx, float32(f.Origin.Y)-my
	right := float32(f.Origin.X+f.Size.Width) + mx
	bottom := float32(f.Origin.Y+f.Size.Height) + my
	x, y, w, h := ax, ay, aw, ah
	var ox, oy float32
	switch side {
	case driver.OverlaySideTop:
		ox = left - ax
		if gap := ay - bottom; gap >= 0 {
			y, h = ay-gap, ah+gap
		} else {
			oy = bottom - ay
		}
	case driver.OverlaySideRight:
		oy = top - ay
		if gap := left - (ax + aw); gap >= 0 {
			w = aw + gap
		} else {
			ox = left - (ax + aw)
		}
	case driver.OverlaySideLeft:
		oy = top - ay
		if gap := ax - right; gap >= 0 {
			x, w = ax-gap, aw+gap
		} else {
			ox = right - ax
		}
	default:
		ox = left - ax
		if gap := top - (ay + ah); gap >= 0 {
			h = ah + gap
		} else {
			oy = top - (ay + ah)
		}
	}
	round := func(v float32) int32 { return int32(math.Round(float64(v))) }
	return gdkRectangle{round(x), round(y), max(round(w), 1), max(round(h), 1)}, round(ox), round(oy)
}

// popupMargin is the room around an overlay of style s its popup has on
// each axis: its shadows' and outline's reach, the same on both sides so a
// flipped popup keeps its gap, and room for motion.
func popupMargin(s *driver.ViewStyle) (float32, float32) {
	var x, y float32
	if o := s.Outline; o.Visible() {
		r := max(float32(o.Offset+o.Width), 0)
		x, y = max(x, r), max(y, r)
	}
	if s.ShadowColor&0xff != 0 {
		r := 2 * max(float32(s.ShadowRadius), 0)
		x, y = max(x, abs32(float32(s.ShadowOffset.X))+r), max(y, abs32(float32(s.ShadowOffset.Y))+r)
	}
	if e := s.Effects; e != nil {
		for _, b := range e.Shadows {
			if b.Inset || b.Color&0xff == 0 {
				continue
			}
			r := float32(b.Spread) + 1.5*max(float32(b.Blur), 0)
			x, y = max(x, abs32(float32(b.Offset.X))+r), max(y, abs32(float32(b.Offset.Y))+r)
		}
	}
	return float32(math.Ceil(float64(x + popupMotionRoom))), float32(math.Ceil(float64(y + popupMotionRoom)))
}

func abs32(v float32) float32 { return float32(math.Abs(float64(v))) }

// placed tells the core where the compositor put p, the side it flipped to
// and the room it had included, and has the popup take the pointer only
// over the overlay's frame.
func (p *overlayPopup) placed(surface uintptr) {
	w := p.w
	root := w.view(w.root)
	if root == nil || w.engine == nil {
		return
	}
	g := gdkPopupGetRectAnchor(surface)
	if g == 0 {
		// On Wayland, GTK can emit an initial layout before the compositor
		// sends xdg_popup.configure; rect_anchor is 0 and the position is
		// unconfigured, so wait for the configured layout.
		return
	}
	native := gtkWidgetGetNative(w.surface)
	if native == 0 {
		return
	}
	var nx, ny float64
	gtkNativeGetSurfaceTransform(native, &nx, &ny)
	var rootAt graphenePoint
	if gtkWidgetComputePoint(w.surface, native, &graphenePoint{}, &rootAt) == 0 {
		return
	}
	var px, py float64
	gtkNativeGetSurfaceTransform(p.popover, &px, &py)
	var painterAt graphenePoint
	if gtkWidgetComputePoint(p.painter, p.popover, &graphenePoint{}, &painterAt) == 0 {
		return
	}
	at := [2]int32{gdkPopupGetPositionX(surface), gdkPopupGetPositionY(surface)}
	nx, ny = p.shadowAt(at, [2]float64{nx, ny}, drawsOnX11())
	x := float32(at[0]) + float32(px) + painterAt.x + p.marginX - float32(nx) - rootAt.x
	y := float32(at[1]) + float32(py) + painterAt.y + p.marginY - float32(ny) - rootAt.y
	f := p.v.frame
	side, ok := placedSide(p.side, g, p.request, x, y, f.Size)
	if !ok {
		return
	}
	// When the compositor flips or slides the popup to the opposite side,
	// GTK/Wayland keeps the offset we set for the applied side (e.g. a
	// negative y offset compensating for shadow margin on bottom pushes a
	// flipped top popup further upward). Re-apply the placement for the
	// actual side once per placement so the visible frame stays flush with
	// its anchor without oscillating.
	if p.shouldFlipReapply(side) {
		wantSide := p.side
		req := p.request
		size := p.size
		flipped := side
		p.appliedSide = flipped
		p.flipAdjusted = true
		p.setUnplaced(true)
		h := p.handle
		w.post(func() {
			if q := overlayPopups[h]; q != nil && q.side == wantSide && q.request == req && q.size == size && q.appliedSide == flipped {
				ff := flippedPopupFrame(q.request, q.side, flipped, driver.Bounds{Origin: q.want, Size: q.size})
				q.applyPlacement(q.request, flipped, ff, q.marginX, q.marginY)
			}
		})
		return
	}
	p.setUnplaced(false)
	// The compositor shrinks a popup the screen has no room for: the
	// frame's share of what it gave is the overlay's room there. The
	// popover lays the painter out from the surface's start whichever side
	// was cut, so the frame keeps what is past its start.
	shown := driver.Size{
		Width:  driver.Points(min(float32(gdkSurfaceGetWidth(surface))-painterAt.x-p.marginX, float32(f.Size.Width))),
		Height: driver.Points(min(float32(gdkSurfaceGetHeight(surface))-painterAt.y-p.marginY, float32(f.Size.Height))),
	}
	ev := driver.Event{Kind: driver.EventOverlayPlaced, ID: p.v.id,
		Point: driver.Point{X: driver.Points(math.Round(float64(x))), Y: driver.Points(math.Round(float64(y)))},
		Index: int(side), Size: shown}
	// GTK puts a popover a few pixels nearer the box than asked, for the
	// arrow its theme would draw: learned from the first one placed on the
	// side asked, and given back to every popover from then on.
	// Only once it is where it was asked across: the first layout of a
	// popup can come before the compositor placed it.
	if w.popupGap == 0 && uint8(side) == p.side {
		var lost, across float32
		switch side {
		case driver.OverlaySideTop:
			lost, across = float32(ev.Point.Y-p.want.Y), float32(ev.Point.X-p.want.X)
		case driver.OverlaySideLeft:
			lost, across = float32(ev.Point.X-p.want.X), float32(ev.Point.Y-p.want.Y)
		case driver.OverlaySideRight:
			lost, across = float32(p.want.X-ev.Point.X), float32(ev.Point.Y-p.want.Y)
		default:
			lost, across = float32(p.want.Y-ev.Point.Y), float32(ev.Point.X-p.want.X)
		}
		if lost >= 1 && lost <= 12 && abs32(across) < 1 {
			w.popupGap = int32(math.Round(float64(lost)))
			h := p.handle
			w.post(func() {
				if q := overlayPopups[h]; q != nil {
					q.placedOnce = false
					q.place()
				}
			})
		}
	}
	if !p.toldSet || ev.Point != p.told.Point || ev.Index != p.told.Index || ev.Size != p.told.Size {
		p.told, p.toldSet = ev, true
		w.engine.Dispatch(ev)
	}
	// The shadow lets the pointer through: only the frame takes it.
	p.inputRect = cairoRectInt{int32(math.Round(px + float64(painterAt.x+p.marginX))), int32(math.Round(py + float64(painterAt.y+p.marginY))),
		int32(math.Ceil(float64(f.Size.Width))), int32(math.Ceil(float64(f.Size.Height)))}
	p.syncInputRegion()
}

// syncInputRegion has p's surface take the pointer over its frame, or
// nowhere while the pointer passes through its overlay: as it was last
// placed, and as the overlay's pointer events change in place, as they do
// while it closes.
func (p *overlayPopup) syncInputRegion() {
	h := p.handle
	p.w.post(func() {
		q := overlayPopups[h]
		if q == nil {
			return
		}
		r := q.inputRect
		if q.v.viewProps().PointerEvents == driver.PointerEventsNone {
			r.width, r.height = 0, 0
		}
		native := gtkWidgetGetNative(q.popover)
		if native == 0 {
			return
		}
		if s := gtkNativeGetSurface(native); s != 0 {
			region := cairoRegionCreate()
			cairoRegionUnionRectangle(region, &r)
			gdkSurfaceSetInputRegion(s, region)
			cairoRegionDestroy(region)
		}
	})
}

// shadowAt returns the window's shadow that GDK's position at of the popup on the window's surface counts, given the window's shadow now. On Wayland GDK works the position out as the compositor configures the popup: a window that loses its shadow after that, as it maximizes, takes the popup along with its content, while GDK's position stays as it was.
func (p *overlayPopup) shadowAt(at [2]int32, now [2]float64, x11 bool) (float64, float64) {
	if !p.atSet || at != p.at || x11 {
		p.at, p.shadow, p.atSet = at, now, true
	}
	return p.shadow[0], p.shadow[1]
}

// beginOverlaySnapshot drops each popup's shared Topmost nodes before root
// view v snapshots its children in order, so a popup skipped in a pass (for
// example before its first allocation) never accumulates stale or duplicate
// render nodes.
func (w *window) beginOverlaySnapshot(v *view) {
	if len(w.overlayPopups) == 0 || v.id != w.root || w.backdropStop != nil || w.trayWalk {
		return
	}
	for _, p := range w.overlayPopups {
		if len(p.above) > 0 {
			p.dropAbove()
			gtkWidgetQueueDraw(p.painter)
		}
	}
}

// takePendingOverlay removes and returns the render node captured for v before
// its popup opened.
func (w *window) takePendingOverlay(v *view) (uintptr, driver.Point, bool) {
	p, ok := w.pendingOverlays[v]
	if !ok {
		return 0, driver.Point{}, false
	}
	delete(w.pendingOverlays, v)
	return p.node, p.origin, true
}

// dropPendingOverlay releases the render node captured for v before its popup
// opened, if any.
func (w *window) dropPendingOverlay(v *view) {
	if p, ok := w.pendingOverlays[v]; ok {
		if p.node != 0 {
			gskRenderNodeUnref(p.node)
		}
		delete(w.pendingOverlays, v)
	}
}

// dropPendingOverlays releases every captured overlay render node waiting for
// a popup.
func (w *window) dropPendingOverlays() {
	for v, p := range w.pendingOverlays {
		if p.node != 0 {
			gskRenderNodeUnref(p.node)
		}
		delete(w.pendingOverlays, v)
	}
}

// captureOverlay records overlay c's render node aside for its popup instead of
// drawing it into its root view v, and reports whether it did. An overlay whose
// popup has not opened yet is captured into pendingOverlays so the first popup
// frame has its content and the window never paints it in the meantime. A
// Topmost overlay the window shows after a popup's goes to that popup too.
func (w *window) captureOverlay(v *view, c, snap uintptr) bool {
	if v.id != w.root || w.trayWalk {
		return false
	}
	var p *overlayPopup
	for _, q := range w.overlayPopups {
		if q.v.widget == c {
			p = q
			break
		}
	}
	if p == nil {
		r, ok := lookupWidget(c)
		if !ok || r.v == nil || r.v.parent != v || !showsBeyond(r.v) || !popupsEnabled(v.widget) {
			if len(w.overlayPopups) == 0 {
				return false
			}
			return w.shareTopmost(v, c, snap)
		}
		if w.backdropStop != nil {
			// Backdrop passes walk root to sample what lies behind a view; they
			// must not mutate popup render nodes or intercept backdropPath.
			return w.backdropPath[v] != r.v
		}
		aside := gtkSnapshotNew()
		gtkWidgetSnapshotChild(v.widget, c, aside)
		node := gtkSnapshotFreeToNode(aside)
		w.dropPendingOverlay(r.v)
		if node != 0 {
			if w.pendingOverlays == nil {
				w.pendingOverlays = make(map[*view]pendingOverlay)
			}
			w.pendingOverlays[r.v] = pendingOverlay{node: node, origin: r.v.allocOrigin}
		}
		return true
	}
	if w.backdropStop != nil {
		// Backdrop passes walk root to sample what lies behind a view; they
		// must not mutate popup render nodes or intercept backdropPath.
		return w.backdropPath[v] != p.v
	}
	aside := gtkSnapshotNew()
	gtkWidgetSnapshotChild(v.widget, c, aside)
	if p.node != 0 {
		gskRenderNodeUnref(p.node)
	}
	p.node = gtkSnapshotFreeToNode(aside)
	p.nodeOrigin = p.v.allocOrigin
	gtkWidgetQueueDraw(p.painter)
	return true
}

// shareTopmost draws root view v's child c, when it is a Topmost overlay
// shown in the window, into snap and into the popups of the overlays before
// it, and reports whether it did.
func (w *window) shareTopmost(v *view, c, snap uintptr) bool {
	r, ok := lookupWidget(c)
	if !ok || r.v == nil || r.scrollContent || !r.v.viewProps().Topmost {
		return false
	}
	at := slices.Index(v.children, r.v)
	var below []*overlayPopup
	for _, p := range w.overlayPopups {
		if p.node == 0 {
			continue
		}
		if i := slices.Index(v.children, p.v); i >= 0 && i < at {
			below = append(below, p)
		}
	}
	if len(below) == 0 {
		return false
	}
	aside := gtkSnapshotNew()
	gtkWidgetSnapshotChild(v.widget, c, aside)
	node := gtkSnapshotFreeToNode(aside)
	if node == 0 {
		return true
	}
	gtkSnapshotAppendNode(snap, node)
	for _, p := range below {
		p.above = append(p.above, gskRenderNodeRef(node))
		gtkWidgetQueueDraw(p.painter)
	}
	gskRenderNodeUnref(node)
	return true
}

// dropAbove lets go of the Topmost overlays p drew over its own.
func (p *overlayPopup) dropAbove() {
	for _, n := range p.above {
		gskRenderNodeUnref(n)
	}
	p.above = p.above[:0]
}

// popupAt returns where event happened in the root view when it happened
// on a popup of the window's.
func (w *window) popupAt(event uintptr) (driver.Point, bool) {
	if len(w.overlayPopups) == 0 {
		return driver.Point{}, false
	}
	surface := gdkEventGetSurface(event)
	for _, p := range w.overlayPopups {
		native := gtkWidgetGetNative(p.popover)
		if native == 0 || gtkNativeGetSurface(native) != surface {
			continue
		}
		var x, y float64
		if gdkEventGetPosition(event, &x, &y) == 0 {
			return driver.Point{}, false
		}
		var sx, sy float64
		gtkNativeGetSurfaceTransform(p.popover, &sx, &sy)
		var at graphenePoint
		if gtkWidgetComputePoint(p.popover, p.painter, &graphenePoint{float32(x - sx), float32(y - sy)}, &at) == 0 {
			return driver.Point{}, false
		}
		return driver.Point{X: driver.Points(at.x - p.offX), Y: driver.Points(at.y - p.offY)}, true
	}
	return driver.Point{}, false
}

// placedSide determines which side of req the compositor placed the popup on
// from GDK's rect_anchor gravity and the popup's frame position (x, y).
// It returns ok=false when rectAnchor is 0 (before Wayland configures the
// popup).
func placedSide(wantSide uint8, rectAnchor int32, req driver.Bounds, x, y float32, size driver.Size) (uint8, bool) {
	if rectAnchor == 0 {
		return 0, false
	}
	// The side of the box the compositor's rectangle anchor says, a
	// GdkGravity, which counts from GDK_GRAVITY_NORTH_WEST at 1.
	const northEast, east, southWest, south, southEast = 3, 6, 7, 8, 9
	switch wantSide {
	case driver.OverlaySideLeft, driver.OverlaySideRight:
		side := uint8(driver.OverlaySideLeft)
		if rectAnchor == northEast || rectAnchor == east || rectAnchor == southEast {
			side = driver.OverlaySideRight
		}
		if x+float32(size.Width) <= float32(req.Origin.X)+1 {
			side = driver.OverlaySideLeft
		} else if x >= float32(req.Origin.X+req.Size.Width)-1 {
			side = driver.OverlaySideRight
		}
		return side, true
	default:
		side := uint8(driver.OverlaySideTop)
		if rectAnchor == southWest || rectAnchor == south || rectAnchor == southEast {
			side = driver.OverlaySideBottom
		}
		if y+float32(size.Height) <= float32(req.Origin.Y)+1 {
			side = driver.OverlaySideTop
		} else if y >= float32(req.Origin.Y+req.Size.Height)-1 {
			side = driver.OverlaySideBottom
		}
		return side, true
	}
}

// setUnplaced hides or shows what p draws while a flip is on its way.
func (p *overlayPopup) setUnplaced(on bool) {
	if p.unplaced == on {
		return
	}
	p.unplaced = on
	if p.painter != 0 && gtkWidgetQueueDraw != nil {
		gtkWidgetQueueDraw(p.painter)
	}
}

// shouldFlipReapply reports whether a compositor flip to side requires one
// placement re-application to mirror the shadow margin offset.
func (p *overlayPopup) shouldFlipReapply(side uint8) bool {
	return side != p.appliedSide && !p.flipAdjusted && (p.marginX > 0 || p.marginY > 0)
}

// drawOffset returns the translation that places p.node (recorded when p.v
// was allocated at p.nodeOrigin) at (p.marginX, p.marginY) inside p.painter.
func (p *overlayPopup) drawOffset() (float32, float32) {
	return p.marginX - float32(p.nodeOrigin.X), p.marginY - float32(p.nodeOrigin.Y)
}

// popupInput returns the window a popup's input controller's data names,
// with x and y, in the popover, taken through its painter into the root view.
func popupInput(data uintptr, x, y float64) (*window, float64, float64) {
	if p := overlayPopups[data]; p != nil {
		if p.popover != 0 && p.painter != 0 && gtkWidgetComputePoint != nil {
			var at graphenePoint
			if gtkWidgetComputePoint(p.popover, p.painter, &graphenePoint{float32(x), float32(y)}, &at) != 0 {
				x, y = float64(at.x), float64(at.y)
			}
		}
		return p.w, x - float64(p.offX), y - float64(p.offY)
	}
	return windowOf(data), x, y
}

// pressBeyond reports a press beyond the window, as it loses the focus to
// another app or window, as outside each overlay that watches presses.
func (w *window) pressBeyond() {
	if len(w.overlayPopups) == 0 || w.engine == nil {
		return
	}
	far := driver.Point{X: -1e6, Y: -1e6}
	for _, v := range w.views {
		if v != nil && v.events.Has(driver.EventPressOutside) {
			w.engine.Dispatch(driver.Event{Kind: driver.EventPressOutside, ID: v.id, Point: far})
		}
	}
}

func popupRealizeCallback(widget, data uintptr) {
	p := overlayPopups[data]
	if p == nil {
		return
	}
	native := gtkWidgetGetNative(p.popover)
	if native == 0 {
		return
	}
	if s := gtkNativeGetSurface(native); s != 0 {
		gSignalConnect(s, "layout", cbPopupLayout, data)
	}
}

func popupLayoutCallback(surface uintptr, width, height int32, data uintptr) {
	if p := overlayPopups[data]; p != nil {
		if p.v.viewProps().PointerEvents == driver.PointerEventsNone {
			// GTK has just given the popover its whole surface for input, as
			// it does on every allocation; one the pointer passes through
			// takes none of it in this same frame, before placed's posted
			// region. Its surface, motion room included, covers the edge of
			// its anchor: the pointer there would cross into it and out
			// again, leaving the window, and so the anchor, whose tooltip
			// the popup is, which would close again.
			region := cairoRegionCreate()
			gdkSurfaceSetInputRegion(surface, region)
			cairoRegionDestroy(region)
		}
		p.placed(surface)
	}
}

func painterSnapshotCallback(widget, snapshot uintptr) {
	r, ok := lookupWidget(widget)
	if !ok || r.popup == nil || r.popup.node == 0 || r.popup.unplaced {
		return
	}
	p := r.popup
	dx, dy := p.drawOffset()
	gtkSnapshotSave(snapshot)
	gtkSnapshotTranslate(snapshot, &graphenePoint{dx, dy})
	gtkSnapshotAppendNode(snapshot, p.node)
	for _, n := range p.above {
		gtkSnapshotAppendNode(snapshot, n)
	}
	gtkSnapshotRestore(snapshot)
}

// painterMeasureCallback sizes the painter to its overlay and what it
// draws around it, down to nothing: a compositor that shrinks the popup (a
// list taller than the screen) gets a popover that takes it, where GTK
// would take one down whose minimum the surface is under. The core then
// lays the overlay out in that room.
func painterMeasureCallback(widget uintptr, orientation, forSize int32, minimum, natural, minBaseline, natBaseline unsafe.Pointer) {
	var v int32
	if r, ok := lookupWidget(widget); ok && r.popup != nil {
		v = r.popup.height
		if orientation == 0 { // GTK_ORIENTATION_HORIZONTAL
			v = r.popup.width
		}
	}
	*(*int32)(minimum) = 0
	*(*int32)(natural) = v
	*(*int32)(minBaseline) = -1
	*(*int32)(natBaseline) = -1
}
