//go:build linux && !android

package linux

import (
	"fmt"
	"math"
	"slices"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// NsgoView is the GTK widget of one node, as NSH's NshView is: a
// GtkWidget subclass registered from Go. The core lays everything out,
// so a view never measures itself: its parent places it at the frame
// the core gave it (size_allocate, with the frame's origin, the scroll
// offset and the view's transform in one GskTransform), and it draws
// itself in snapshot: shadow and background, its content, its children
// (clipped to the rounded bounds when it clips), then its border. Native
// widgets a view hosts (a GtkEntry, a page, a video) are children of its
// widget placed after the app's children, so they stack, clip, fade and
// transform with the rest.
//
// One more NsgoView without a node is the surface: it fills the window
// below the menu bar, paints the root's background, holds the root view
// and takes the pointer.

// The class struct offsets the backend writes vfuncs at, from GTK 4's
// gtkwidget.h on 64-bit targets: GObjectClass is 136 bytes, then
// GtkWidgetClass adds 25 vfuncs, a private pointer and 8 padding slots.
// registerViewType checks the sizes against GLib's own before writing.
const (
	objectClassSize   = 136
	widgetClassSize   = objectClassSize + 34*8
	offDispose        = 40 // GObjectClass.dispose
	offSizeAllocate   = objectClassSize + 8*8
	offFocus          = objectClassSize + 15*8
	offSnapshot       = objectClassSize + 23*8
	offContains       = objectClassSize + 24*8
	gtkPickDefault    = 0
	gtkOrientationH   = 0
	gtkOrientationV   = 1
	textOverhang      = 2 // points glyphs may paint outside their view
	shadowBlurPerUnit = 2 // GSK blurs by twice a shadow radius, as NSH does
)

// gTypeQuery is GLib's GTypeQuery.
type gTypeQuery struct {
	typ          uintptr
	name         uintptr
	classSize    uint32
	instanceSize uint32
}

// GDK and graphene values, laid out as C has them.
type (
	gdkRGBA        struct{ r, g, b, a float32 }
	grapheneRect   struct{ x, y, w, h float32 }
	graphenePoint  struct{ x, y float32 }
	grapheneSize   struct{ w, h float32 }
	gskRoundedRect struct {
		bounds grapheneRect
		corner [4]grapheneSize
	}
	gskShadow struct {
		color          gdkRGBA
		dx, dy, radius float32
	}
)

var (
	viewType      uintptr
	viewTypeOnce  sync.Once
	viewTypeErr   error
	parentDispose uintptr // GtkWidget's dispose, chained up to
)

// widgetRef is what a widget's vfuncs find: its window and its view, nil
// for the surface.
type widgetRef struct {
	w *window
	v *view
	// scrollContent marks v's internal scroll-content container widget.
	scrollContent bool
	// popup is the overlay's popup a popup's painter draws (overlaypopup.go).
	popup *overlayPopup
}

// scrollPerfObserver is a test-only hook attached to a window to measure a
// KindScroll's native child placements, snapshot submissions and callback time.
type scrollPerfObserver struct {
	target        *view
	allocs        int
	snaps         int
	contentAllocs int
	contentSnaps  int
	allocDur      time.Duration
	snapDur       time.Duration
	inAlloc       bool
	inSnap        bool
}

// widgets maps NsgoView instances to their views. GTK calls the vfuncs on
// the main thread; the lock only keeps tests' windows apart.
var widgets = struct {
	sync.Mutex
	m map[uintptr]widgetRef
}{m: map[uintptr]widgetRef{}}

func lookupWidget(widget uintptr) (widgetRef, bool) {
	widgets.Lock()
	r, ok := widgets.m[widget]
	widgets.Unlock()
	return r, ok
}

func setWidget(widget uintptr, r widgetRef) {
	widgets.Lock()
	widgets.m[widget] = r
	widgets.Unlock()
}

func forgetWidget(widget uintptr) {
	widgets.Lock()
	delete(widgets.m, widget)
	widgets.Unlock()
}

// registerViewType registers NsgoView once per process.
func registerViewType() error {
	viewTypeOnce.Do(func() {
		var widget, unowned gTypeQuery
		gTypeQueryFn(gtkWidgetGetType(), &widget)
		gTypeQueryFn(gInitiallyUnownedGetType(), &unowned)
		if unowned.classSize != objectClassSize || widget.classSize != widgetClassSize {
			viewTypeErr = fmt.Errorf("unexpected GtkWidgetClass layout: %d bytes over %d", widget.classSize, unowned.classSize)
			return
		}
		viewType = gTypeRegisterStaticSimple(gtkWidgetGetType(), cstr("NsgoView"), widget.classSize,
			cbViewClassInit, widget.instanceSize, 0, 0)
		if viewType == 0 {
			viewTypeErr = fmt.Errorf("GLib did not register NsgoView")
			return
		}
		if err := registerPassViewType(widget.classSize, widget.instanceSize); err != nil {
			viewTypeErr = err
			return
		}
		// Range roles expose their value to AT-SPI only on widgets that
		// are GtkAccessibleRange; set_current_value routes Orca / AT-SPI
		// Value.setCurrentValue calls to increment/decrement actions.
		info := gInterfaceInfo{init: cbRangeIfaceInit}
		gTypeAddInterfaceStatic(viewType, gtkAccessibleRangeGetType(), &info)
	})
	return viewTypeErr
}

// setSlot writes the function pointer fn at offset in a class struct.
func setSlot(class uintptr, offset uintptr, fn uintptr) {
	*(*uintptr)(cPointer(class + offset)) = fn
}

func viewClassInitCallback(class, data uintptr) {
	parent := gTypeClassPeekParent(class)
	parentDispose = *(*uintptr)(cPointer(parent + offDispose))
	setSlot(class, offDispose, cbViewDispose)
	setSlot(class, offSizeAllocate, cbViewSizeAllocate)
	setSlot(class, offFocus, cbViewFocus)
	setSlot(class, offSnapshot, cbViewSnapshot)
}

// viewDisposeCallback unparents the children, as GTK asks of widgets
// that parent their own, and chains up.
func viewDisposeCallback(object uintptr) {
	for c := gtkWidgetGetFirstChild(object); c != 0; c = gtkWidgetGetFirstChild(object) {
		gtkWidgetUnparent(c)
	}
	forgetWidget(object)
	if parentDispose != 0 {
		purego.SyscallN(parentDispose, object)
	}
}

func viewSizeAllocateCallback(widget uintptr, width, height, baseline int32) {
	if p := vfuncObserver; p != nil {
		defer p.exit(p.enter(), false)
	}
	r, ok := lookupWidget(widget)
	if !ok || r.w.closing.Load() {
		return
	}
	if r.v == nil {
		r.w.allocateSurface(width, height)
	} else if r.scrollContent {
		r.w.allocateScrollContent(r.v)
	} else {
		r.w.allocateView(r.v)
	}
	if len(r.w.hiddenCanvases) > 0 {
		r.w.revealDue = true
	}
}

// viewFocusCallback declines GTK's directional focus traversal (such as
// GtkWindow's initial focus on mapping and arrow-key keynav) so NSGo owns
// focus placement and Tab order while every active Tab stop stays focusable
// for GTK and AT-SPI.
func viewFocusCallback(widget uintptr, direction int32) int32 {
	return 0
}

func viewSnapshotCallback(widget, snapshot uintptr) {
	if p := vfuncObserver; p != nil {
		defer p.exit(p.enter(), true)
	}
	r, ok := lookupWidget(widget)
	if !ok || r.w.closing.Load() {
		return
	}
	r.w.perfPaint()
	if r.v == nil {
		r.w.snapshotSurface(snapshot)
		return
	}
	if r.scrollContent {
		r.w.snapshotScrollContent(r.v, snapshot)
		return
	}
	if r.v.viewStyle().Hidden {
		return // mapped for a page that loads in it
	}
	r.w.snapshotView(r.v, snapshot)
}

// newViewWidget makes an NsgoView (or NsgoPassView for pass) for v (nil:
// the surface) and keeps a reference to it, which dropWidget releases.
func (w *window) newViewWidget(v *view, pass bool) uintptr {
	role := int32(-1)
	t := viewType
	if v != nil {
		if !v.roleSet {
			if r, ok := w.roles[v.id]; ok {
				v.role = r
			} else {
				v.role = -1
			}
			v.roleSet = true
		}
		role = v.role
		v.passWidget = pass
		if pass {
			t = viewPassType
		}
	}
	var widget uintptr
	if v != nil && !pass && role < 0 {
		widget = takeSpareWidget()
	}
	if widget == 0 {
		widget = newAccessibleWidget(t, role)
		gObjectRefSink(widget)
	}
	setWidget(widget, widgetRef{w: w, v: v})
	if v != nil {
		gSignalConnectData(widget, cstrNotifyHasFocus, cbControlFocus, w.handle, 0, 0)
	} else {
		// Only the surface owns the drop controllers, including in an embedded view.
		bindLook()
		addLookCSS()
		gtkWidgetAddCSSClass(widget, cstr("nsgo-surface"))
	}
	return widget
}

// newScrollContentWidget makes the internal NsgoPassView container that holds a
// KindScroll's non-sticky direct children so offset-only scrolls translate one
// widget instead of every child. Using NsgoPassView lets GTK's picking test its
// children and pass through the container itself to v's widget (or below a
// box-none scroll view).
func (w *window) newScrollContentWidget(v *view) uintptr {
	widget := newAccessibleWidget(viewPassType, -1)
	gObjectRefSink(widget)
	if gtkWidgetSetCanTarget != nil {
		gtkWidgetSetCanTarget(widget, boolInt(v.canTarget()))
	}
	setWidget(widget, widgetRef{w: w, v: v, scrollContent: true})
	if w.embedded && w.dir != 0 {
		gtkWidgetSetDirection(widget, w.dir)
	}
	return widget
}

// dropScrollContent destroys v's internal scroll content container widget.
func (w *window) dropScrollContent(v *view) {
	sc := v.scrollContent
	if sc == 0 {
		return
	}
	for c := gtkWidgetGetFirstChild(sc); c != 0; c = gtkWidgetGetFirstChild(sc) {
		gtkWidgetUnparent(c)
	}
	if gtkWidgetGetParent(sc) != 0 {
		gtkWidgetUnparent(sc)
	}
	forgetWidget(sc)
	gObjectUnref(sc)
	v.scrollContent = 0
	v.scrollContentSplit = 0
	v.scrollContentPlaced = false
	v.scrollContentAllocNeeded = false
}

// dropWidget takes v's widget out of the tree and releases it.
func (w *window) dropWidget(v *view) {
	w.dropScrollContent(v)
	if v.widget == 0 {
		return
	}
	w.unparentWidget(v.widget)
	forgetWidget(v.widget)
	gObjectUnref(v.widget)
	v.widget = 0
	v.allocated = false
}

// unparentWidget takes widget from its parent, which places its
// children again.
func (w *window) unparentWidget(widget uintptr) {
	if widget == 0 {
		return
	}
	if parent := gtkWidgetGetParent(widget); parent != 0 {
		gtkWidgetUnparent(widget)
		w.queueAllocate(parent)
		gtkWidgetQueueDraw(parent)
	}
}

// scrollLayerEligibility returns the current scroll-layer eligibility flags for v.
func (w *window) scrollLayerEligibility(v *view) scrollLayerEligibility {
	hasPersp := v.viewStyle().ChildPerspective > 0
	if !hasPersp && v.transition != nil {
		hasPersp = v.transition.shown.ChildPerspective > 0 || v.transition.from.ChildPerspective > 0 || v.transition.to.ChildPerspective > 0
	}
	return scrollLayerEligibility{
		kind:             v.kind,
		hasChildPersp:    hasPersp,
		hasEffect:        v.fx != nil || v.fxArea != 0,
		hasHostedOrParts: v.entry != 0 || v.hint != 0 || len(v.parts) > 0 || v.web != nil || v.video != nil || v.native != nil || v.shader != nil || v.gpu != nil,
		hasOverlayPopups: v.id == w.root && len(w.overlayPopups) > 0,
		blendingChildren: v.blendingChildren,
	}
}

// focusedWidgetIn returns the currently focused GTK widget if it is a
// descendant of v.widget, so live reparenting can restore keyboard focus.
func (w *window) focusedWidgetIn(v *view) uintptr {
	top := w.toplevel()
	if top == 0 || v == nil || v.widget == 0 {
		return 0
	}
	f := gtkWindowGetFocus(top)
	for cur := f; cur != 0; cur = gtkWidgetGetParent(cur) {
		if cur == v.widget {
			return f
		}
	}
	return 0
}

func (w *window) restoreFocusWidget(saved uintptr) {
	if saved == 0 {
		return
	}
	top := w.toplevel()
	if top == 0 || gtkWindowGetFocus(top) == saved {
		return
	}
	if gtkWidgetGetRoot(saved) == top {
		gtkWindowSetFocus(top, saved)
	}
}

// orderChildWidgets ensures every child in children that is parented to parent
// appears in slice order right before after. It performs no GTK calls when the
// widgets are already ordered.
func orderChildWidgets(parent uintptr, children []*view, after uintptr) bool {
	moved := false
	next := after
	for _, c := range slices.Backward(children) {
		cw := c.widget
		if cw == 0 || gtkWidgetGetParent(cw) != parent {
			continue
		}
		if gtkWidgetGetNextSibling(cw) != next {
			gtkWidgetInsertBefore(cw, parent, next)
			moved = true
		}
		next = cw
	}
	return moved
}

// teardownScrollContent moves every GTK child of v.scrollContent back into
// v.widget in place and releases the content container.
func (w *window) teardownScrollContent(v *view) {
	sc := v.scrollContent
	if sc == 0 {
		return
	}
	savedFocus := w.focusedWidgetIn(v)
	for c := gtkWidgetGetFirstChild(sc); c != 0; c = gtkWidgetGetFirstChild(sc) {
		gtkWidgetUnparent(c)
		gtkWidgetInsertBefore(c, v.widget, sc)
	}
	gtkWidgetUnparent(sc)
	forgetWidget(sc)
	gObjectUnref(sc)
	v.scrollContent = 0
	v.scrollContentSplit = 0
	v.scrollContentPlaced = false
	v.scrollContentAllocNeeded = false
	// Reconcile GTK sibling order in case a child that triggered teardown
	// (such as a non-trailing sticky or blending view) was inserted into
	// v.widget after sc while belonging earlier in v.children.
	orderChildWidgets(v.widget, v.children, firstNative(v))
	w.queueAllocate(v.widget)
	gtkWidgetQueueDraw(v.widget)
	w.restoreFocusWidget(savedFocus)
}

// syncScrollContent reconciles v.scrollContent with v's current children,
// sticky cells, blend modes, perspective and effects.
func (w *window) syncScrollContent(v *view) {
	if v == nil || v.deleted || v.kind != driver.KindScroll || v.widget == 0 {
		return
	}
	useLayer, split := planScrollLayer(
		w.scrollLayerEligibility(v),
		len(v.children),
		func(i int) driver.NodeID { return v.children[i].id },
		v.sticky,
		func(id driver.NodeID) bool {
			c := w.view(id)
			return c != nil && c.parent == v
		},
	)
	if !useLayer {
		if v.scrollContent != 0 {
			w.teardownScrollContent(v)
		}
		return
	}
	savedFocus := w.focusedWidgetIn(v)
	created := false
	if v.scrollContent == 0 {
		v.scrollContent = w.newScrollContentWidget(v)
		gtkWidgetInsertBefore(v.scrollContent, v.widget, gtkWidgetGetFirstChild(v.widget))
		created = true
	}
	changedContent := created
	changedOuter := created
	// Ensure v.children[0:split] live in v.scrollContent in order.
	for i := range split {
		c := v.children[i]
		if c.widget == 0 || gtkWidgetGetParent(c.widget) == v.scrollContent {
			continue
		}
		var next uintptr
		for j := i + 1; j < split; j++ {
			if cw := v.children[j].widget; cw != 0 && gtkWidgetGetParent(cw) == v.scrollContent {
				next = cw
				break
			}
		}
		if gtkWidgetGetParent(c.widget) != 0 {
			gtkWidgetUnparent(c.widget)
		}
		gtkWidgetInsertBefore(c.widget, v.scrollContent, next)
		changedContent = true
		changedOuter = true
	}
	// Ensure trailing sticky children v.children[split:] live directly in v.widget after v.scrollContent.
	for i := split; i < len(v.children); i++ {
		c := v.children[i]
		if c.widget == 0 || gtkWidgetGetParent(c.widget) == v.widget {
			continue
		}
		next := firstNative(v)
		for j := i + 1; j < len(v.children); j++ {
			if cw := v.children[j].widget; cw != 0 && gtkWidgetGetParent(cw) == v.widget {
				next = cw
				break
			}
		}
		if gtkWidgetGetParent(c.widget) != 0 {
			gtkWidgetUnparent(c.widget)
		}
		gtkWidgetInsertBefore(c.widget, v.widget, next)
		changedContent = true
		changedOuter = true
	}
	if orderChildWidgets(v.scrollContent, v.children[:split], 0) {
		changedContent = true
		changedOuter = true
	}
	if orderChildWidgets(v.widget, v.children[split:], firstNative(v)) {
		changedOuter = true
	}
	v.scrollContentSplit = split
	if changedContent {
		w.queueAllocate(v.scrollContent)
		gtkWidgetQueueDraw(v.scrollContent)
	}
	if changedOuter {
		w.queueAllocate(v.widget)
		gtkWidgetQueueDraw(v.widget)
	}
	w.restoreFocusWidget(savedFocus)
}

// insertWidget puts v's widget into p's before the widget of before, or
// after p's other children but before the native widgets p hosts. For eligible
// KindScroll parents, non-sticky direct children insert directly into
// p.scrollContent in O(1).
func (w *window) insertWidget(p, v, before *view, at int) bool {
	if v.widget == 0 || p.widget == 0 {
		return false
	}
	w.unparentWidget(v.widget)
	if p.kind == driver.KindScroll {
		if p.scrollContent == 0 && len(p.children) == 1 && len(p.sticky) == 0 && w.scrollLayerEligibility(p).eligible() {
			p.scrollContent = w.newScrollContentWidget(p)
			gtkWidgetInsertBefore(p.scrollContent, p.widget, gtkWidgetGetFirstChild(p.widget))
			gtkWidgetInsertBefore(v.widget, p.scrollContent, 0)
			p.scrollContentSplit = 1
			w.queueAllocate(p.scrollContent)
			gtkWidgetQueueDraw(p.scrollContent)
			w.queueAllocate(p.widget)
			gtkWidgetQueueDraw(p.widget)
			return false
		}
		if p.scrollContent != 0 {
			if at <= p.scrollContentSplit && v.viewStyle().BlendMode == driver.BlendNormal && !isStickyCellID(p.sticky, v.id) {
				beforeInLayer := before != nil && before.widget != 0 && gtkWidgetGetParent(before.widget) == p.scrollContent
				if beforeInLayer || at == p.scrollContentSplit {
					var next uintptr
					if beforeInLayer {
						next = before.widget
					}
					gtkWidgetInsertBefore(v.widget, p.scrollContent, next)
					p.scrollContentSplit++
					w.queueAllocate(p.scrollContent)
					gtkWidgetQueueDraw(p.scrollContent)
					return false
				}
			}
			// Inserted into or past the sticky suffix, or carries BlendMode:
			// attach under p.widget and let the caller reconcile the scroll layer.
			next := firstNative(p)
			if before != nil && before.widget != 0 && gtkWidgetGetParent(before.widget) == p.widget {
				next = before.widget
			}
			gtkWidgetInsertBefore(v.widget, p.widget, next)
			w.queueAllocate(p.widget)
			gtkWidgetQueueDraw(p.widget)
			return true
		}
	}
	next := uintptr(0)
	if before != nil && before.widget != 0 && gtkWidgetGetParent(before.widget) == p.widget {
		next = before.widget
	} else if p.kind != driver.KindInput {
		next = firstNative(p)
	}
	gtkWidgetInsertBefore(v.widget, p.widget, next)
	w.queueAllocate(p.widget)
	gtkWidgetQueueDraw(p.widget)
	return p.kind == driver.KindScroll
}

// firstChildView returns the first child of parent that is an NsgoView, or 0.
func firstChildView(parent uintptr) uintptr {
	for c := gtkWidgetGetFirstChild(parent); c != 0; c = gtkWidgetGetNextSibling(c) {
		if _, ok := lookupWidget(c); ok {
			return c
		}
	}
	return 0
}

// firstNative returns the first child of p that is no NsgoView: the first native widget it hosts above its children, or 0. A GPU view's GtkGLArea sits beneath p's children so HUD overlays paint over it.
func firstNative(p *view) uintptr {
	for c := gtkWidgetGetFirstChild(p.widget); c != 0; c = gtkWidgetGetNextSibling(c) {
		if p.gpu != nil && c == p.gpu.area {
			continue
		}
		if _, ok := lookupWidget(c); !ok {
			return c
		}
	}
	return 0
}

// queueAllocate schedules widget for layout.
func (w *window) queueAllocate(widget uintptr) {
	if widget != 0 {
		gtkWidgetQueueAllocate(widget)
	}
}

// moved tells GTK that v's frame, transform or visibility AND its own drawing changed: its parent places it again and v re-snapshots. A tray icon's tree draws its icon again instead (queueTrayDraw), as do reposition and changed.
func (w *window) moved(v *view) {
	v.keyframeDrawn = v.drawKeyframe()
	w.movedPlaced(v)
}

// movedPlaced tells GTK that v's widget's parent places it again and v
// re-snapshots, with v's drawn-keyframe flag already recorded.
func (w *window) movedPlaced(v *view) {
	if v.widget == 0 {
		return
	}
	w.queueTrayDraw()
	if parent := gtkWidgetGetParent(v.widget); parent != 0 {
		w.queueAllocate(parent)
	}
	gtkWidgetQueueDraw(v.widget)
}

// reposition tells GTK that only v's placement or transform in its parent changed: its parent re-allocates it with the new transform while GTK keeps v's cached GskRenderNode intact. Views whose own snapshot depends on their transform (BackfaceHidden or shader effects) still queue a draw.
func (w *window) reposition(v *view) {
	v.keyframeDrawn = v.drawKeyframe()
	if v.widget == 0 {
		return
	}
	w.queueTrayDraw()
	if parent := gtkWidgetGetParent(v.widget); parent != 0 {
		w.queueAllocate(parent)
	}
	if v.viewStyle().BackfaceHidden || v.fx != nil {
		gtkWidgetQueueDraw(v.widget)
	}
}

// changed tells GTK that something v draws changed.
func (w *window) changed(v *view) {
	if w.keyframeChanged(v) {
		return
	}
	if v.widget != 0 {
		w.queueTrayDraw()
		gtkWidgetQueueDraw(v.widget)
	}
}

// invalidate applies a classified invalidation to v. A placement or transform
// change re-snapshots the canvas views under v, whose cached snapshots bake in
// their device-pixel origin from every ancestor's placement.
func (w *window) invalidate(v *view, inv viewInvalidation) {
	switch inv {
	case invalidateDraw:
		w.changed(v)
	case invalidateReposition:
		w.reposition(v)
	case invalidateBoth:
		w.moved(v)
	}
	if inv == invalidateReposition || inv == invalidateBoth {
		w.redrawCanvasesUnder(v)
	}
}

// showWidget hides v's widget, and with it what it hosts, while v is hidden. One a hidden page loads in stays mapped but draws nothing (viewSnapshotCallback).
func (w *window) showWidget(v *view) {
	if v.widget != 0 {
		gtkWidgetSetChildVisible(v.widget, boolInt(!v.viewStyle().Hidden || v.loads > 0))
		w.syncCanTarget(v)
	}
}

// canTarget reports whether GTK's picking must enter v: only views that are
// or hold a native widget taking its own pointer events (an editor, a page,
// a video's controls or a native component). The surface hit tests every
// other view itself, so GTK's pick, which visits every targetable widget
// and computes its CSS style, stops at the surface or at the chain leading
// to a native widget. That also keeps GTK's pointer target, and with it its
// crossing events and hover state flags, from changing as views scroll
// under a still pointer.
func (v *view) canTarget() bool {
	return v.pickNatives > 0 && !(v.viewStyle().Hidden || v.deleted || v.viewProps().PointerEvents == driver.PointerEventsNone)
}

// syncCanTarget sets whether GTK's picking enters v's widget (canTarget).
// A box-none view on the way to a native widget stays targetable, and its
// NsgoPassView contains returns false so the pick passes through it.
func (w *window) syncCanTarget(v *view) {
	if v.widget == 0 || gtkWidgetSetCanTarget == nil {
		return
	}
	target := boolInt(v.canTarget())
	gtkWidgetSetCanTarget(v.widget, target)
	if v.scrollContent != 0 {
		gtkWidgetSetCanTarget(v.scrollContent, target)
	}
}

// setNativeTarget records whether v itself holds a native widget that takes
// its own pointer events, making v and its ancestors targets for GTK's
// picking while it does.
func (w *window) setNativeTarget(v *view, on bool) {
	if v.nativeTarget == on {
		return
	}
	v.nativeTarget = on
	w.pickCoversStale = true
	if on {
		if w.nativeTargets == nil {
			w.nativeTargets = map[*view]struct{}{}
		}
		w.nativeTargets[v] = struct{}{}
		w.addPickNatives(v, 1)
	} else {
		delete(w.nativeTargets, v)
		w.addPickNatives(v, -1)
	}
}

// syncPickCovers makes the views drawn over a native target targets for
// GTK's picking too. Only views on the way to a native widget are targets
// otherwise (canTarget), so GTK's picking would pass through a plain view
// drawn over an editor, say an overlay's button, and give the editor the
// pointer: it would show its I-beam and take the press. A view that takes
// the pointer itself and overlaps a native target, drawn after it, stops
// GTK's picking at its own widget, so the surface hit tests it as usual.
func (w *window) syncPickCovers() {
	w.pickCoversStale = false
	var next map[*view]struct{}
	for n := range w.nativeTargets {
		if n.deleted {
			continue
		}
		b, shown := w.surfaceBounds(n)
		if !shown || b.Size.Width <= 0 || b.Size.Height <= 0 {
			continue
		}
		for c := n; c.parent != nil; c = c.parent {
			kids := c.parent.children
			i := slices.Index(kids, c)
			if i < 0 {
				continue
			}
			for _, s := range kids[i+1:] {
				next = w.collectPickCovers(s, b, next)
			}
		}
	}
	for v := range w.pickCovers {
		if _, ok := next[v]; !ok {
			if v.deleted {
				// Its widget is gone, and its ancestors forgot its count as it left them.
				v.pickCover = false
				continue
			}
			w.setPickCover(v, false)
		}
	}
	for v := range next {
		w.setPickCover(v, true)
	}
	w.pickCovers = next
}

// collectPickCovers adds v and the views in its subtree that take the
// pointer themselves and overlap b, in surface coordinates, to covers. A
// view that clips its children and misses b holds none.
func (w *window) collectPickCovers(v *view, b driver.Bounds, covers map[*view]struct{}) map[*view]struct{} {
	if hidden, transparent := v.PointerVisibility(); v.deleted || hidden || transparent || v.viewProps().PointerEvents == driver.PointerEventsNone {
		return covers
	}
	vb, _ := w.surfaceBounds(v)
	over := boundsOverlap(vb, b)
	clips := v.viewStyle().Clip || v.kind == driver.KindScroll
	if !over && clips {
		return covers
	}
	if over && v.viewProps().PointerEvents != driver.PointerEventsBoxNone {
		if covers == nil {
			covers = map[*view]struct{}{}
		}
		covers[v] = struct{}{}
		if clips {
			// Its own widget takes the pick everywhere its children show.
			return covers
		}
	}
	for _, c := range v.children {
		covers = w.collectPickCovers(c, b, covers)
	}
	return covers
}

// boundsOverlap reports whether a and b share any area.
func boundsOverlap(a, b driver.Bounds) bool {
	return a.Origin.X < b.Origin.X+b.Size.Width && b.Origin.X < a.Origin.X+a.Size.Width &&
		a.Origin.Y < b.Origin.Y+b.Size.Height && b.Origin.Y < a.Origin.Y+a.Size.Height
}

// setPickCover records whether v is drawn over a native target, making v
// and its ancestors targets for GTK's picking while it is.
func (w *window) setPickCover(v *view, on bool) {
	if v.pickCover == on {
		return
	}
	v.pickCover = on
	if on {
		w.addPickNatives(v, 1)
	} else {
		w.addPickNatives(v, -1)
	}
}

// addPickNatives adds n to the count of native targets v and its ancestors
// hold, syncing each whose count starts or stops being zero.
func (w *window) addPickNatives(v *view, n int32) {
	if n == 0 {
		return
	}
	for p := v; p != nil; p = p.parent {
		had := p.pickNatives > 0
		p.pickNatives += n
		if had != (p.pickNatives > 0) {
			w.syncPickTarget(p)
		}
	}
}

// syncPickTarget syncs how GTK's picking treats v: whether it enters v's
// widget, whether v's widget is an NsgoPassView, and whether it clips the
// pick to v. Only a box-none view GTK's picking enters needs an
// NsgoPassView, so the others never swap their widget for one.
func (w *window) syncPickTarget(v *view) {
	w.setViewPass(v, v.viewProps().PointerEvents == driver.PointerEventsBoxNone && v.pickNatives > 0)
	w.syncCanTarget(v)
	w.syncPickClip(v)
}

// syncPickClip makes GTK's pick skip the children of a view that clips them
// (Clip or a scroll) where the point is outside the view, so a child scrolled
// out of sight does not take the pointer from what is visible there. A
// box-none view's contains is always false, so it cannot clip GTK's pick.
func (w *window) syncPickClip(v *view) {
	if v.widget == 0 {
		return
	}
	overflow := int32(gtkOverflowVisible)
	if (v.viewStyle().Clip || v.kind == driver.KindScroll) && !v.passWidget {
		overflow = gtkOverflowHidden
	}
	gtkWidgetSetOverflow(v.widget, overflow)
}

// allocateSurface reports the size GTK gave the surface and places the
// root view in it.
func (w *window) allocateSurface(width, height int32) {
	// What the resize drains must not destroy the surface GTK is allocating (requestDestroy).
	w.allocating++
	defer func() { w.allocating-- }()
	if w.limits.watched {
		w.applyMaximumHints()
	}
	w.finishFrameResize()
	size := driver.Size{Width: driver.Points(width), Height: driver.Points(height)}
	if !w.started {
		// The surface exists now, so its scale and direction are known.
		w.started = true
		w.updateEnvironment()
		if w.embedded && w.engine == nil {
			w.lastWidth, w.lastHeight = size.Width, size.Height
			w.startEngine(w.app, w.opts, size)
		}
		// On non-composited X11 (window.solid-csd) or themes with window border/padding,
		// GTK's client-side frame comes out of default_size and shrinks the content
		// below opts.Width x opts.Height. Expand default_size once by that chrome so
		// the content matches the requested size while keeping the resize frame.
		if w.win != 0 && !w.embedded && w.chrome.titleBar == driver.TitleBarHidden && !w.transparent && !w.opts.Maximized && w.opts.Width > 0 && w.opts.Height > 0 {
			bindWindowLimits()
			if surface := gtkNativeGetSurface(w.win); surface != 0 {
				shortW := int32(w.opts.Width) - width
				shortH := int32(w.opts.Height) - height
				if (shortW > 0 || shortH > 0) && shortW >= 0 && shortH >= 0 && shortW <= 32 && shortH <= 32 &&
					gdkSurfaceGetWidth(surface) >= int32(w.opts.Width) && gdkSurfaceGetHeight(surface) >= int32(w.opts.Height) {
					wantW := int32(w.opts.Width) + shortW
					wantH := int32(w.opts.Height) + shortH
					w.post(func() {
						if !w.closing.Load() && w.win != 0 && w.chrome.titleBar == driver.TitleBarHidden && !w.transparent && gtkWindowIsMaximized(w.win) == 0 {
							gtkWindowSetDefaultSize(w.win, wantW, wantH)
						}
					})
				}
			}
		}
	}
	// GTK may have set the surface's input region as it allocated the window.
	w.input.stale = true
	var surfAt graphenePoint
	if w.surface != 0 && gtkWidgetGetNative != nil && gtkWidgetComputePoint != nil {
		if native := gtkWidgetGetNative(w.surface); native != 0 {
			gtkWidgetComputePoint(w.surface, native, &graphenePoint{}, &surfAt)
		}
	}
	surfaceMoved := w.popupSurfaceSet && (size != w.popupSurfaceSize || surfAt != w.popupSurfaceAt)
	w.popupSurfaceSize, w.popupSurfaceAt, w.popupSurfaceSet = size, surfAt, true
	if size.Width != w.lastWidth || size.Height != w.lastHeight {
		w.lastWidth, w.lastHeight = size.Width, size.Height
		if w.engine != nil {
			w.resize(size)
		}
	}
	if root := w.view(w.root); root != nil && root.widget != 0 && gtkWidgetGetParent(root.widget) == w.surface {
		w.place(root, 0, 0)
	}
	if surfaceMoved {
		w.presentPopups()
	}
}

// resize reports the surface's new size to the engine without blocking GTK's
// size_allocate pass, matching NSH's Surface::resized. The engine coalesces
// rapid size changes asynchronously and the idle apply callback mounts the
// commit on the next frame.
func (w *window) resize(size driver.Size) {
	if w.isTextClosed() {
		return
	}
	w.engine.Resize(size, driver.Geometry{})
}

// allocateView places v's children at their frames less v's scroll
// offset, and the native widgets it hosts.
func (w *window) allocateView(v *view) {
	var perf *scrollPerfObserver
	var start time.Time
	if w.scrollPerf != nil && w.scrollPerf.target == v {
		perf = w.scrollPerf
		start = time.Now()
		perf.inAlloc = true
		defer func() {
			perf.inAlloc = false
			perf.allocDur += time.Since(start)
		}()
	}
	v.placed = true
	v.allocNeeded = false
	ox, oy := float32(math.Round(float64(v.offset.X))), float32(math.Round(float64(v.offset.Y)))
	if v.scrollContent != 0 {
		w.allocateScrollLayer(v, ox, oy)
		for i := v.scrollContentSplit; i < len(v.children); i++ {
			if child := v.children[i]; child.widget != 0 && gtkWidgetGetParent(child.widget) == v.widget {
				if perf != nil {
					perf.allocs++
				}
				w.place(child, ox, oy)
			}
		}
		if v.dyingChildren > 0 {
			for c := gtkWidgetGetFirstChild(v.widget); c != 0; c = gtkWidgetGetNextSibling(c) {
				if c == v.scrollContent {
					continue
				}
				if r, ok := lookupWidget(c); ok && r.v != nil && !r.scrollContent && r.v.dying {
					if perf != nil {
						perf.allocs++
					}
					w.place(r.v, ox, oy)
				}
			}
		}
		return
	}
	if v.plainChildren() {
		for _, child := range v.children {
			if child.widget != 0 {
				if perf != nil {
					perf.allocs++
				}
				w.place(child, ox, oy)
			}
		}
		return
	}
	for c := gtkWidgetGetFirstChild(v.widget); c != 0; c = gtkWidgetGetNextSibling(c) {
		if r, ok := lookupWidget(c); ok {
			if r.v != nil && !r.scrollContent {
				if perf != nil {
					perf.allocs++
				}
				w.place(r.v, ox, oy)
			}
			continue
		}
		if part := v.part(c); part != nil {
			allocateNative(c, part.bounds)
			continue
		}
		switch {
		case c == v.fxArea && c != 0:
			if sh := shaders.Load(); sh != nil {
				allocateNative(c, sh.effectArea(w, v))
			}
		case c == v.entry && v.textView != 0:
			b := editorBounds(v.inputConfig())
			spaceEditorAsText(v)
			allocateNative(c, b)
			w.settleInputScroll(v, b)
		case c == v.entry, c == v.hint:
			spaceEditorAsText(v)
			allocateNative(c, v.inputConfig().Content)
		case v.hosted() != nil && c == v.hosted().child:
			b := driver.Bounds{Size: v.shownFrame().Size}
			if v.web != nil {
				// WebKit sizes a page's surface from its widget: mapped at
				// 0 × 0 it may never present a frame, so a page maps once
				// its view has a size. One under DisplayNone has none, so it loads in a point.
				if v.web.hiddenIn != nil {
					b.Size.Width, b.Size.Height = max(b.Size.Width, 1), max(b.Size.Height, 1)
				}
				gtkWidgetSetChildVisible(c, boolInt(b.Size.Width >= 1 && b.Size.Height >= 1))
			}
			allocateNative(c, b)
		}
	}
}

// allocateScrollLayer places v's scroll content container at (-ox, -oy) and
// v's scroll zoom scale. When neither its size nor any child changed, GTK
// updates only its transform without calling allocateScrollContent.
func (w *window) allocateScrollLayer(v *view, ox, oy float32) {
	if w.scrollPerf != nil && w.scrollPerf.target == v {
		w.scrollPerf.allocs++
	}
	cw, ch := scrollLayerSize(v.shownFrame().Size, v.size)
	var t uintptr
	if z := v.zoomScale(); z != 1 {
		m := driver.Translate3D(-float64(ox), -float64(oy), 0).
			Mul(driver.Matrix3D{z, 0, 0, 0, 0, z, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1})
		t = gskMatrixTransform(0, m)
	} else if ox != 0 || oy != 0 {
		pt := graphenePoint{-ox, -oy}
		t = gskTransformTranslate(0, &pt)
	}
	v.scrollContentPlaced = false
	gtkWidgetGetPreferredSize(v.scrollContent, nil, nil)
	gtkWidgetAllocate(v.scrollContent, cw, ch, -1, t)
	if !v.scrollContentPlaced && v.scrollContentAllocNeeded {
		w.allocateScrollContent(v)
	}
}

// allocateScrollContent places the direct children hosted inside
// v.scrollContent at their un-scrolled frames; v.scrollContent itself carries
// the scroll offset and zoom transform.
func (w *window) allocateScrollContent(v *view) {
	var perf *scrollPerfObserver
	var start time.Time
	if w.scrollPerf != nil && w.scrollPerf.target == v {
		perf = w.scrollPerf
		if !perf.inAlloc {
			start = time.Now()
			defer func() { perf.allocDur += time.Since(start) }()
		}
	}
	v.scrollContentPlaced = true
	v.scrollContentAllocNeeded = false
	if v.dyingChildren == 0 {
		limit := min(v.scrollContentSplit, len(v.children))
		for i := range limit {
			if child := v.children[i]; child.widget != 0 {
				if perf != nil {
					perf.allocs++
					perf.contentAllocs++
				}
				w.placeInScrollContent(child)
			}
		}
		return
	}
	for c := gtkWidgetGetFirstChild(v.scrollContent); c != 0; c = gtkWidgetGetNextSibling(c) {
		if r, ok := lookupWidget(c); ok && r.v != nil && !r.scrollContent {
			if perf != nil {
				perf.allocs++
				perf.contentAllocs++
			}
			w.placeInScrollContent(r.v)
		}
	}
}

// place allocates v's widget at the frame it shows, less its parent's
// scroll offset ox, oy (and scaled by its parent's scroll zoom when set), with its transform around its center and the scale of a layout animation after it.
func (w *window) place(v *view, ox, oy float32) {
	w.placeWith(v, ox, oy, true)
}

// placeInScrollContent allocates v's widget inside its parent scroll view's
// scrollContent container, which already applies the scroll offset and zoom.
func (w *window) placeInScrollContent(v *view) {
	w.placeWith(v, 0, 0, false)
}

func (w *window) placeWith(v *view, ox, oy float32, applyParentZoom bool) {
	if v.viewStyle().Hidden && v.loads == 0 {
		return
	}
	f := v.shownFrame()
	var t uintptr
	hasXform := v.hasOwnTransform() && !v.drawKeyframe()
	if applyParentZoom && !hasXform {
		if p := v.parent; p != nil && p.kind == driver.KindScroll && p.zoomScale() != 1 {
			hasXform = true
		}
	}
	if !hasXform {
		tx, ty := float32(f.Origin.X)-ox, float32(f.Origin.Y)-oy
		if tx != 0 || ty != 0 {
			pt := graphenePoint{tx, ty}
			t = gskTransformTranslate(0, &pt)
		}
	} else {
		var m driver.Matrix3D
		if p := v.parent; applyParentZoom && p != nil && p.kind == driver.KindScroll && p.zoomScale() != 1 {
			z := p.zoomScale()
			m = driver.Translate3D(-float64(ox), -float64(oy), 0).
				Mul(driver.Matrix3D{z, 0, 0, 0, 0, z, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}).
				Mul(v.placedMatrix(0, 0))
		} else {
			m = v.placedMatrix(ox, oy)
		}
		t = gskMatrixTransform(0, m)
	}
	width := int32(math.Ceil(max(float64(f.Size.Width), 0)))
	height := int32(math.Ceil(max(float64(f.Size.Height), 0)))
	v.placed = false
	// Inserting, removing or refocusing a child queues a GTK resize up its
	// ancestors, and GTK expects a measure to settle it before allocating
	// the widget. The core already sized v, so the measure only does that.
	gtkWidgetGetPreferredSize(v.widget, nil, nil)
	gtkWidgetAllocate(v.widget, width, height, -1, t)
	v.allocated = width > 0 || height > 0
	v.allocOrigin = f.Origin
	if !v.placed && v.allocNeeded {
		w.allocateView(v)
	}
}

// allocateNative gives a hosted widget b, or its minimum size where that
// is larger: the view clips what overflows.
func allocateNative(widget uintptr, b driver.Bounds) {
	var minW, natW, minH, natH int32
	gtkWidgetMeasure(widget, gtkOrientationH, -1, &minW, &natW, nil, nil)
	gtkWidgetMeasure(widget, gtkOrientationV, -1, &minH, &natH, nil, nil)
	width := max(int32(math.Ceil(float64(b.Size.Width))), minW, 0)
	height := max(int32(math.Ceil(float64(b.Size.Height))), minH, 0)
	t := gskTransformTranslate(0, &graphenePoint{float32(b.Origin.X), float32(b.Origin.Y)})
	gtkWidgetAllocate(widget, width, height, -1, t)
}

// snapshotSurface paints an opaque surface's background, then the root view.
func (w *window) snapshotSurface(snap uintptr) {
	// The frame's layout is done: the canvases it showed draw in it.
	// Looking after each view's allocation, every hidden canvas's way up
	// its ancestors, took a twentieth of a fast scroll's frame.
	if w.revealDue {
		w.revealDue = false
		w.revealCanvases()
	}
	w.updateInputRegion()
	root := w.view(w.root)
	rect := grapheneRect{0, 0, float32(gtkWidgetGetWidth(w.surface)), float32(gtkWidgetGetHeight(w.surface))}
	if (!w.transparent && w.material == driver.WindowMaterialNone) || !displayComposites() {
		bg := driver.RGB(0xffffff)
		if root != nil {
			bg = background(root)
		}
		c := rgba(bg)
		gtkSnapshotAppendColor(snap, &c, &rect)
	}
	if root != nil && root.widget != 0 && gtkWidgetGetParent(root.widget) == w.surface {
		gtkWidgetSnapshotChild(w.surface, root.widget, snap)
	}
	w.snapshotSelectionHandles(snap)
	w.snapshotCaption(snap, rect.w)
	w.snapshotPerf(snap, rect.w)
}

// rgba is c as GDK's color.
func rgba(c driver.Color) gdkRGBA {
	r, g, b, a := c.Components()
	return gdkRGBA{float32(r), float32(g), float32(b), float32(a)}
}

// roundedRect is a rectangle with radius r on every corner, clamped to
// half its sides.
func roundedRect(x, y, width, height, r float32) gskRoundedRect {
	r = max(min(r, width/2, height/2), 0)
	c := grapheneSize{r, r}
	return gskRoundedRect{bounds: grapheneRect{x, y, width, height}, corner: [4]grapheneSize{c, c, c, c}}
}

// The bindings of NsgoView and its drawing.
var (
	gTypeQueryFn                    func(uintptr, *gTypeQuery)
	gTypeRegisterStaticSimple       func(uintptr, *byte, uint32, uintptr, uint32, uintptr, uint32) uintptr
	gTypeClassPeekParent            func(uintptr) uintptr
	gInitiallyUnownedGetType        func() uintptr
	gtkWidgetGetType                func() uintptr
	gtkWidgetSetParent              func(uintptr, uintptr)
	gtkWidgetUnparent               func(uintptr)
	gtkWidgetInsertBefore           func(uintptr, uintptr, uintptr)
	gtkWidgetGetFirstChild          func(uintptr) uintptr
	gtkWidgetGetNextSibling         func(uintptr) uintptr
	gtkWidgetAllocate               func(uintptr, int32, int32, int32, uintptr)
	gtkWidgetMeasure                func(uintptr, int32, int32, *int32, *int32, *int32, *int32)
	gtkWidgetGetPreferredSize       func(uintptr, unsafe.Pointer, unsafe.Pointer)
	gtkWidgetSnapshotChild          func(uintptr, uintptr, uintptr)
	gtkWidgetSetChildVisible        func(uintptr, int32)
	gtkWidgetGetChildVisible        func(uintptr) int32
	gtkWidgetPick                   func(uintptr, float64, float64, int32) uintptr
	gtkWidgetComputePoint           func(uintptr, uintptr, *graphenePoint, *graphenePoint) int32
	gtkWidgetComputeBounds          func(uintptr, uintptr, *grapheneRect) int32
	gtkWidgetPaintableNew           func(uintptr) uintptr
	gtkNativeGetSurfaceTransform    func(uintptr, *float64, *float64)
	gdkPaintableSnapshot            func(uintptr, uintptr, float64, float64)
	gtkSnapshotNew                  func() uintptr
	gtkSnapshotFreeToNode           func(uintptr) uintptr
	gtkSnapshotAppendColor          func(uintptr, *gdkRGBA, *grapheneRect)
	gtkSnapshotAppendCairo          func(uintptr, *grapheneRect) uintptr
	gtkSnapshotAppendBorder         func(uintptr, *gskRoundedRect, *[4]float32, *[4]gdkRGBA)
	gtkSnapshotAppendOutset         func(uintptr, *gskRoundedRect, *gdkRGBA, float32, float32, float32, float32)
	gtkSnapshotPushRoundedClip      func(uintptr, *gskRoundedRect)
	gtkSnapshotPushOpacity          func(uintptr, float64)
	gtkSnapshotPushClip             func(uintptr, *grapheneRect)
	gtkSnapshotPushBlur             func(uintptr, float64)
	gtkSnapshotPushShadow           func(uintptr, *gskShadow, uintptr)
	gtkSnapshotPop                  func(uintptr)
	gtkSnapshotPushBlend            func(uintptr, int32)
	gtkSnapshotAppendNode           func(uintptr, uintptr)
	gtkSnapshotAppendLayout         func(uintptr, uintptr, *gdkRGBA)
	gtkSnapshotSave                 func(uintptr)
	gtkSnapshotTranslate            func(uintptr, *graphenePoint)
	gtkSnapshotRestore              func(uintptr)
	gskTextNodeNew                  func(uintptr, uintptr, *gdkRGBA, *graphenePoint) uintptr
	gskRenderNodeDraw               func(uintptr, uintptr)
	gskRenderNodeUnref              func(uintptr)
	gskRenderNodeRef                func(uintptr) uintptr
	gskTransformTranslate           func(uintptr, *graphenePoint) uintptr
	gtkEventControllerLegacyNew     func() uintptr
	gdkEventGetEventType            func(uintptr) int32
	gdkEventGetPosition             func(uintptr, *float64, *float64) int32
	gdkEventGetModifierState        func(uintptr) uint32
	gdkEventGetDevice               func(uintptr) uintptr
	gdkEventGetTime                 func(uintptr) uint32
	gdkButtonEventGetButton         func(uintptr) uint32
	gdkScrollEventGetDirection      func(uintptr) int32
	gdkScrollEventGetDeltas         func(uintptr, *float64, *float64)
	gdkScrollEventIsStop            func(uintptr) int32
	gdkScrollEventGetUnit           func(uintptr) int32 // from GTK 4.8
	gdkTouchpadEventGetGesturePhase func(uintptr) int32
)

// bindWidget registers the bindings of NsgoView; bind calls it.
func bindWidget() {
	gobject := func(fn any, name string) { purego.RegisterLibFunc(fn, gobjectLib, name) }
	gobject(&gTypeQueryFn, "g_type_query")
	gobject(&gTypeRegisterStaticSimple, "g_type_register_static_simple")
	gobject(&gTypeClassPeekParent, "g_type_class_peek_parent")
	gobject(&gInitiallyUnownedGetType, "g_initially_unowned_get_type")
	gtk := func(fn any, name string) { purego.RegisterLibFunc(fn, gtkLib, name) }
	gtk(&gtkWidgetGetType, "gtk_widget_get_type")
	bindSyscall(&gtkWidgetSetParent, gtkLib, "gtk_widget_set_parent")
	bindSyscall(&gtkWidgetUnparent, gtkLib, "gtk_widget_unparent")
	bindSyscall(&gtkWidgetInsertBefore, gtkLib, "gtk_widget_insert_before")
	bindSyscall(&gtkWidgetGetFirstChild, gtkLib, "gtk_widget_get_first_child")
	bindSyscall(&gtkWidgetGetNextSibling, gtkLib, "gtk_widget_get_next_sibling")
	bindSyscall(&gtkWidgetAllocate, gtkLib, "gtk_widget_allocate")
	gtk(&gtkWidgetMeasure, "gtk_widget_measure")
	bindSyscall(&gtkWidgetGetPreferredSize, gtkLib, "gtk_widget_get_preferred_size")
	bindSyscall(&gtkWidgetSnapshotChild, gtkLib, "gtk_widget_snapshot_child")
	bindSyscall(&gtkWidgetSetChildVisible, gtkLib, "gtk_widget_set_child_visible")
	bindSyscall(&gtkWidgetGetChildVisible, gtkLib, "gtk_widget_get_child_visible")
	gtk(&gtkWidgetPick, "gtk_widget_pick")
	gtk(&gtkWidgetComputePoint, "gtk_widget_compute_point")
	gtk(&gtkWidgetComputeBounds, "gtk_widget_compute_bounds")
	gtk(&gtkWidgetPaintableNew, "gtk_widget_paintable_new")
	gtk(&gtkNativeGetSurfaceTransform, "gtk_native_get_surface_transform")
	gtk(&gdkPaintableSnapshot, "gdk_paintable_snapshot")
	bindSyscall(&gtkSnapshotNew, gtkLib, "gtk_snapshot_new")
	bindSyscall(&gtkSnapshotFreeToNode, gtkLib, "gtk_snapshot_free_to_node")
	bindSyscall(&gtkSnapshotAppendColor, gtkLib, "gtk_snapshot_append_color")
	bindSyscall(&gtkSnapshotAppendCairo, gtkLib, "gtk_snapshot_append_cairo")
	bindSyscall(&gtkSnapshotAppendBorder, gtkLib, "gtk_snapshot_append_border")
	gtk(&gtkSnapshotAppendOutset, "gtk_snapshot_append_outset_shadow")
	bindSyscall(&gtkSnapshotPushRoundedClip, gtkLib, "gtk_snapshot_push_rounded_clip")
	gtk(&gtkSnapshotPushOpacity, "gtk_snapshot_push_opacity")
	bindSyscall(&gtkSnapshotPushClip, gtkLib, "gtk_snapshot_push_clip")
	gtk(&gtkSnapshotPushBlur, "gtk_snapshot_push_blur")
	gtk(&gtkSnapshotPushShadow, "gtk_snapshot_push_shadow")
	bindSyscall(&gtkSnapshotPop, gtkLib, "gtk_snapshot_pop")
	bindSyscall(&gtkSnapshotPushBlend, gtkLib, "gtk_snapshot_push_blend")
	bindSyscall(&gtkSnapshotAppendNode, gtkLib, "gtk_snapshot_append_node")
	bindSyscall(&gtkSnapshotAppendLayout, gtkLib, "gtk_snapshot_append_layout")
	bindSyscall(&gtkSnapshotSave, gtkLib, "gtk_snapshot_save")
	bindSyscall(&gtkSnapshotTranslate, gtkLib, "gtk_snapshot_translate")
	bindSyscall(&gtkSnapshotRestore, gtkLib, "gtk_snapshot_restore")
	bindSyscall(&gskTextNodeNew, gtkLib, "gsk_text_node_new")
	bindSyscall(&gskRenderNodeDraw, gtkLib, "gsk_render_node_draw")
	bindSyscall(&gskRenderNodeUnref, gtkLib, "gsk_render_node_unref")
	bindSyscall(&gskRenderNodeRef, gtkLib, "gsk_render_node_ref")
	bindSyscall(&gskTransformTranslate, gtkLib, "gsk_transform_translate")
	gtk(&gtkEventControllerLegacyNew, "gtk_event_controller_legacy_new")
	gtk(&gdkEventGetEventType, "gdk_event_get_event_type")
	gtk(&gdkEventGetPosition, "gdk_event_get_position")
	gtk(&gdkEventGetModifierState, "gdk_event_get_modifier_state")
	gtk(&gdkEventGetDevice, "gdk_event_get_device")
	gtk(&gdkEventGetTime, "gdk_event_get_time")
	gtk(&gdkButtonEventGetButton, "gdk_button_event_get_button")
	gtk(&gdkScrollEventGetDirection, "gdk_scroll_event_get_direction")
	gtk(&gdkScrollEventGetDeltas, "gdk_scroll_event_get_deltas")
	gtk(&gdkScrollEventIsStop, "gdk_scroll_event_is_stop")
	if _, err := purego.Dlsym(gtkLib, "gdk_scroll_event_get_unit"); err == nil {
		gtk(&gdkScrollEventGetUnit, "gdk_scroll_event_get_unit")
	}
	gtk(&gdkTouchpadEventGetGesturePhase, "gdk_touchpad_event_get_gesture_phase")
}
