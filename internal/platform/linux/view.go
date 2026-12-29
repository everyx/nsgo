//go:build linux && !android

package linux

import (
	"math"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/caption"
	"github.com/nsgo-dev/nsgo/internal/platform/field"
	"github.com/nsgo-dev/nsgo/internal/platform/finger"
	"github.com/nsgo-dev/nsgo/internal/platform/hover"
	"github.com/nsgo-dev/nsgo/internal/platform/scrollbar"
	"github.com/nsgo-dev/nsgo/internal/platform/viewtree"
)

// view is the main thread's copy of one mounted view, drawn by its
// widget.
type view struct {
	win          *window
	widget       uintptr // NsgoView, or NsgoPassView for a box-none view
	role         int32   // GtkAccessibleRole the widget was made with
	loads        int32   // hidden pages in it that load, for which its widget stays mapped (loadHidden)
	id           driver.NodeID
	parent       *view
	children     []*view
	frame        driver.Bounds
	style        *driver.ViewStyle
	events       driver.EventMask
	props        *driver.ViewProps
	overflow     driver.Bounds // where its children reach outside it (ItemOverflow)
	allocOrigin  driver.Point  // shownFrame().Origin when place last allocated v.widget
	pickNatives  int32         // native targets v and its subtree hold (canTarget)
	kind         driver.ViewKind
	passWidget   bool // widget is NsgoPassView
	roleSet      bool
	allocNeeded  bool
	placed       bool
	nativeTarget bool // v holds a native widget that takes its own pointer events
	pickCover    bool // v is drawn over a native target, so GTK's picking must stop at it (syncPickCovers)
	deleted      bool
	allocated    bool // true once place allocated v.widget with a non-empty size
	// transformedKids is ItemOverflow's Transformed: a child may be drawn transformed, outside overflow.
	transformedKids bool

	// A text view's layout and where it goes in the view, its content
	// and the UTF-16 range of it a selection highlights.
	text             driver.TextLayout
	content          driver.Bounds
	plain            string
	spans            []driver.TextSpan
	selStart, selEnd int

	// glide is how a scroll view a finger let go comes to rest, and
	// refreshing whether it keeps the refresh room (touchscroll.go);
	// glideShows says v's glide is user momentum that shows its scroll indicator.
	glide      *scrollbar.Motion
	refreshing bool
	glideShows bool
	barTicking bool // whether the scroll indicator fade runs on the frame clock

	// modal is a modal's way in, and presented whether it came in yet.
	modal     driver.ModalAnimation
	presented bool

	// access is what GTK was last told of the view, and parts a canvas's
	// named parts (access.go). focusable and editorFocusable cache what
	// gtk_widget_set_focusable last set on widget and its hosted input editor.
	access          accessState
	parts           []canvasPart
	accessCovered   bool // a modal covers it: assistive technology does not see it
	focusable       bool
	editorFocusable bool

	// A scroll view's configuration, content size, offset and zoom scale.
	scroll  *driver.ScrollConfig
	size    driver.Size
	offset  driver.Point
	zoom    float64
	zooming *zoomAnim
	wheel   scrollbar.Wheel // a snapping view's wheel turns
	// The bar: when it last showed and its opacity.
	barShown time.Time
	barAlpha float32
	// applied counts the core's ItemScrollTo and ItemScrollBy items,
	// reported with each offset; sticky are a scroll view's sticky cells,
	// and laid and shift a sticky cell's frame from the core and how far
	// it is moved from it.
	applied uint32
	sticky  scrollbar.StickyCells
	laid    driver.Bounds
	shift   driver.Point

	// An input's editor: entry is what is placed at the content, a
	// GtkEntry, or a GtkScrolledWindow holding the GtkTextView textView
	// of buffer; hint is a text view's placeholder label.
	entry, textView, buffer, hint, vadj uintptr
	langTag, keepAllTag, alignTag       uintptr
	riseTags                            map[int32]uintptr
	editorPlaceholder                   editorPlaceholderState
	provider                            uintptr // the editor's CSS, for the display
	editorNum                           uint64  // names the editor's widgets for its CSS (editorName)
	input                               *driver.InputConfig
	fs                                  field.State
	preedit                             preeditState
	// setting is the window setting the text, not the user; clipping an
	// insertion cut to maxLength.
	setting, clipping bool
	// acting is a text view's user action in progress, which changed the
	// text or not; deleting a deletion not reported yet, replacing one of the
	// selection, which the text inserted next may replace.
	acting, changed, deleting, replacing bool
	entryRises                           bool // whether entry's attributes hold runRises
	inputScrollApplied                   uint32
	lastInputScroll                      driver.Point
	lastInputScrollMax                   driver.Points
	lastInputApplied                     uint32
	inputScrollReported                  bool
	imagePending                         bool // the image waits for its first layout to decode

	// An image view's configuration, source and placeholder.
	image               *driver.ImageConfig
	source, placeholder imageSlot

	// A canvas's drawing, and what of it must be drawn again.
	drawing *driver.Drawing
	canvas  canvasDraw

	// A web view's page, a video's player, a native component, a shader's GL area and a 3D GPU view's GL area.
	web    *web
	video  *video
	native *component
	shader *glShaderView
	gpu    *glGPUView
	// fx is its effect, transition or navigation shader, fxArea the area
	// of the effect drawn over its children, its own or a screen
	// shader's (effect.go).
	fx     *effect
	fxArea uintptr

	// What animates: the style after the first, and the scroll offset.
	styled     bool
	born       uint64 // the batch that created it
	transition *transition
	// keyframeStart is when the keyframe animation of style began.
	keyframeStart time.Time
	// keyframeDrawn is the value of drawKeyframe last recorded by step, moved,
	// reposition, changed or a change path: a change of it reallocates the
	// parent once.
	keyframeDrawn bool
	scrolling     *scrollbar.OffsetAnimation
	// animated holds the values the animator binds over the style, nil
	// while none are bound.
	animated *driver.AnimatedValues
	// layout is a running layout animation: the frame moving, the view
	// appearing or leaving.
	layout *layoutAnim
	// scrollContent is an internal NsgoPassView child of a KindScroll's widget
	// holding its non-sticky direct children so offset-only scrolls translate
	// one container widget and reuse its cached GskRenderNode instead of
	// re-allocating and re-snapshotting every direct child.
	scrollContent            uintptr
	scrollContentSplit       int
	scrollContentPlaced      bool
	scrollContentAllocNeeded bool
	// blendingChildren counts direct children in v.children with BlendMode != BlendNormal.
	blendingChildren int
	// dying views are deleted but still drawn while they leave; their
	// IDs may belong to new views already. dyingChildren counts leaving
	// child widgets still parented to v.widget while detached from v.children.
	dying         bool
	dyingChildren int
	dyingParent   *view
}

// plainChildren reports whether v.widget's GTK child list consists solely of
// v.children's widgets in order, with no scroll content layer, hosted native
// widgets, effect area, canvas accessibility parts or dying children attached.
func (v *view) plainChildren() bool {
	return v.scrollContent == 0 && v.entry == 0 && v.hint == 0 && v.fxArea == 0 && len(v.parts) == 0 &&
		v.dyingChildren == 0 && v.web == nil && v.video == nil && v.native == nil &&
		v.shader == nil && v.gpu == nil
}

// ownsChildWidget reports whether widget is currently parented to v.widget or
// v.scrollContent.
func (v *view) ownsChildWidget(widget uintptr) bool {
	if widget == 0 {
		return false
	}
	parent := gtkWidgetGetParent(widget)
	return parent != 0 && (parent == v.widget || (v.scrollContent != 0 && parent == v.scrollContent))
}

// hasOwnTransform reports whether placing v requires a general matrix transform
// beyond its parent's scroll zoom (which a scroll content layer applies once).
func (v *view) hasOwnTransform() bool {
	return v.hasOwnExtraTransform() || v.viewStyle().Animation.Active()
}

// hasOwnExtraTransform reports whether v has a transform of its own besides
// its keyframe animation: a style transform, a running transition, animated
// transform values, a layout animation's scale or the parent's perspective.
func (v *view) hasOwnExtraTransform() bool {
	if v.transition != nil || v.viewStyle().Transform != (driver.Transform{}) {
		return true
	}
	if v.animated != nil && v.animated.Set&driver.AnimatedTransformMask != 0 {
		return true
	}
	if l := v.layout; l != nil && l.fade != nil && l.fade.Transition().Property == driver.LayoutScale {
		return true
	}
	if p := v.parent; p != nil {
		if p.viewStyle().ChildPerspective > 0 || (p.transition != nil && p.transition.shown.ChildPerspective > 0) {
			return true
		}
	}
	return false
}

// hasTransform reports whether placing v requires a general matrix transform
// rather than a plain translation by (frame.Origin - scrollOffset).
func (v *view) hasTransform() bool {
	if v.hasOwnTransform() {
		return true
	}
	if p := v.parent; p != nil && p.kind == driver.KindScroll && p.zoomScale() != 1 {
		return true
	}
	return false
}

// The zero configurations a view without its own shows.
var (
	zeroScrollConfig driver.ScrollConfig
	zeroInputConfig  driver.InputConfig
	zeroImageConfig  driver.ImageConfig
)

// viewStyle is v's style; nil stands for the zero style.
func (v *view) viewStyle() *driver.ViewStyle {
	if v.style == nil {
		return &driver.ZeroViewStyle
	}
	return v.style
}

// viewProps are v's props; nil stands for no props.
func (v *view) viewProps() *driver.ViewProps {
	if v.props == nil {
		return &driver.ZeroViewProps
	}
	return v.props
}

// scrollConfig, inputConfig and imageConfig are a scroll view's, an
// input's and an image view's configurations, shared with the batch that
// set them; nil, for other views and before one is set, stands for the
// zero configuration.
func (v *view) scrollConfig() *driver.ScrollConfig {
	if v.scroll == nil {
		return &zeroScrollConfig
	}
	return v.scroll
}

func (v *view) inputConfig() *driver.InputConfig {
	if v.input == nil {
		return &zeroInputConfig
	}
	return v.input
}

func (v *view) imageConfig() *driver.ImageConfig {
	if v.image == nil {
		return &zeroImageConfig
	}
	return v.image
}

// ownStyle gives v a style of its own to change in place: v.style is
// shared with the batch that set it, or driver.DefaultViewStyle.
func (v *view) ownStyle() *driver.ViewStyle {
	s := *v.viewStyle()
	v.style = &s
	return v.viewStyle()
}

// ownProps gives v props of their own to change in place: v.props are
// shared with the batch that set them, or driver.ZeroViewProps.
func (v *view) ownProps() *driver.ViewProps {
	p := *v.viewProps()
	v.props = &p
	return v.viewProps()
}

// detach takes v out of its parent's children.
func (v *view) detach() {
	if p := v.parent; p != nil {
		if i := slices.Index(p.children, v); i >= 0 {
			p.children = slices.Delete(p.children, i, i+1)
			if p.scrollContent != 0 && i < p.scrollContentSplit {
				p.scrollContentSplit--
			}
			if v.viewStyle().BlendMode != driver.BlendNormal {
				p.blendingChildren--
			}
			if p.win != nil {
				p.win.keyframeChanged(p)
			}
		}
		if v.pickNatives > 0 && v.win != nil {
			v.win.addPickNatives(p, -v.pickNatives)
		}
		v.parent = nil
		if v.win != nil {
			v.win.keyframeChanged(v)
		}
	}
}

// compactDetached drops detached children (c.parent != p) in one pass,
// keeping scrollContentSplit, blendingChildren and p's keyframe state accurate.
func (p *view) compactDetached() {
	if p.deleted {
		return
	}
	oldLen := len(p.children)
	oldSplit := p.scrollContentSplit
	newSplit := 0
	blending := 0
	n := 0
	for i, c := range p.children {
		if c.parent != p {
			continue
		}
		if p.scrollContent != 0 && i < oldSplit {
			newSplit++
		}
		if c.viewStyle().BlendMode != driver.BlendNormal {
			blending++
		}
		p.children[n] = c
		n++
	}
	clear(p.children[n:])
	p.children = p.children[:n]
	if p.scrollContent != 0 {
		p.scrollContentSplit = newSplit
	}
	p.blendingChildren = blending
	if n != oldLen && p.win != nil {
		p.win.keyframeChanged(p)
	}
}

// chrome is the desktop window's title bar and application menu.
type chrome struct {
	titleBar driver.TitleBarStyle
	height   driver.Points // the app's title bar height
	// background is the opaque color along the top of the content, which the default title bar blends with, or 0 when the core knows none (WindowSetBackground); titleProvider is the style that paints the bar in it, under the window's titleName.
	background        driver.Color
	titleProvider     uintptr
	titleName         string
	fullScreen        bool
	fullScreenRequest *fullScreenRequest
	// constraints are the app's limits on the window.
	constraints driver.WindowConstraints
	menu        []driver.MenuEntry
	keys        map[string]menuRef
	// menuBar says when the bar shows; with MenuBarAutoHide, revealed is
	// set while a key showed it, and altAlone while Alt is down alone.
	menuBar            driver.MenuBarMode
	revealed, altAlone bool
}

// menuRef is a menu item's ID and role.
type menuRef struct {
	id        uint32
	role      driver.MenuRole
	notInText bool
}

// hidden reports whether the system title bar is hidden now.
func (w *window) hidden() bool {
	return w.chrome.titleBar == driver.TitleBarHidden && !w.chrome.fullScreen
}

// titleBarArea is what a hidden title bar still covers: the bar and the
// caption buttons the surface draws (caption.go), or the app's own bar
// height where it draws none.
func (w *window) titleBarArea() driver.Edges {
	if !w.hidden() {
		return driver.Edges{}
	}
	if !w.captionButtons() {
		return driver.Edges{Top: w.chrome.height}
	}
	left, right := caption.Insets(w.caption.controls, w.captionPlacement())
	return driver.Edges{Top: caption.Height(w.chrome.height), Left: left, Right: right}
}

// shortcutOf returns e's shortcut, its role's when it has none.
func shortcutOf(e *driver.MenuEntry) string {
	return driver.MenuShortcutKey(*e, false)
}

// menuKeys gathers the shortcuts of entries' items, skipping editing roles
// without OnSelect (ID == 0), whose keys the focused GtkEntry handles itself.
func (w *window) menuKeys(entries []driver.MenuEntry) {
	for i := range entries {
		e := &entries[i]
		switch {
		case e.Separator, e.Disabled, driver.MenuRoleUnsupported(e.Role, driver.OSLinux, speakAvailable()):
		case len(e.Items) > 0:
			w.menuKeys(e.Items)
		default:
			if k := shortcutOf(e); k != "" && (!e.Role.EditsText() || e.ID != 0) {
				if _, taken := w.chrome.keys[k]; !taken {
					w.chrome.keys[k] = menuRef{e.ID, e.Role, e.NotInText}
				}
			}
		}
	}
}

func hit(v *view, p driver.Point, match func(*view) bool) *view {
	return viewtree.Hit(v, p, match)
}

// above reports whether v shows above modal m though it is not in it.
func above(v, m *view) bool {
	return viewtree.Above(v, m, func(v *view) *view { return v.parent }, func(v *view) []*view { return v.children })
}

// reaches reports whether drops reach v while scope, the newest modal or the root, bounds them: v is in scope or above it.
func reaches(scope, v *view) bool {
	for p := v; p != nil; p = p.parent {
		if p == scope {
			return true
		}
	}
	return above(v, scope)
}

func (v *view) PointerVisibility() (hidden, transparent bool) {
	return v.viewStyle().Hidden, v.kind != driver.KindModal && v.shownOpacity() <= 0
}

func (v *view) PointerChildren(local driver.Point) (driver.Point, []*view) {
	return v.contentPoint(local), v.children
}

func (v *view) ScrollbarContains(local driver.Point) bool {
	return v.kind == driver.KindScroll && !v.scrollConfig().HideIndicator && !v.scrollConfig().Behavior.NoScroll && v.bar().Contains(local)
}

func (v *view) PointerModal() bool {
	return v.kind == driver.KindModal
}

func (v *view) PointerReach(p driver.Point) (local driver.Point, self, children bool) {
	local = v.local(p)
	if math.IsInf(float64(local.X), 0) || math.IsInf(float64(local.Y), 0) {
		return local, false, false
	}
	self, children = driver.ReachView(v.shownFrame().Size, v.viewProps(), v.overflow, v.transformedKids, v.shownStyle().ClipPath(), local)
	return local, self, children
}

// scrollsAt appends the scroll views under p, outermost first; p is in
// the coordinates of v's parent's content. A view with ScrollTarget redirects
// the ancestor walk to its target scroll view, keeping inner scroll views ahead
// of the redirected target.
func scrollsAt(v *view, p driver.Point, out []*view) []*view {
	return viewtree.ScrollsAt(v, p,
		func(n *view) bool { return n.kind == driver.KindScroll },
		func(n *view) (*view, bool) {
			tid := n.viewProps().ScrollTarget
			if tid == 0 {
				return nil, false
			}
			if n.win != nil {
				t := n.win.view(tid)
				return t, t != nil
			}
			return viewtree.Find(v, func(c *view) bool { return c.id == tid })
		},
		func(n *view) (*view, bool) { return n.parent, n.parent != nil },
		out,
	)
}

func viewsAt(v *view, p driver.Point, match func(*view) bool, out []*view) ([]*view, bool) {
	return viewtree.ViewsAt(v, p, match, out)
}

func viewAt(v *view, p driver.Point, match func(*view) bool) *view {
	return viewtree.ViewAt(v, p, match)
}

// movePointer follows the pointer to surface point at, with modifiers
// state.
func (w *window) movePointer(at driver.Point, state uint32) {
	w.lastPointer, w.pointerIn, w.pointerState = at, true, state
	if w.barDrag != nil {
		w.updatePointerCursor()
		return
	}
	w.captionMotion(at)
	w.hoverViews()
	w.updatePointerCursor()
	w.mouseMoved(modifiers(state))
	if state&gdkButton1 != 0 {
		w.touch(w.fingers.Move(at))
	}
}

// onBarThumb reports whether p (surface coordinates) lies over a visible
// scroll bar thumb that a press would grab.
func (w *window) onBarThumb(root *view, p driver.Point) bool {
	if root == nil {
		return false
	}
	v, local := barAt(root, p)
	if v == nil || !w.showsBar(v) {
		return false
	}
	return v.bar().OnIndicatorThumb(local, 4)
}

// updatePointerCursor shows the resize-edge cursor, scroll-bar thumb arrow,
// text-span cursor, selectable-text I-beam or view cursor under the pointer on the surface.
// Views' widgets carry no cursor of their own: GTK shows the cursor of the
// deepest picked widget or its nearest ancestor that sets one, and GTK's
// picking reaches only native widgets, which keep their own (canTarget).
func (w *window) updatePointerCursor() {
	if !w.pointerIn && w.barDrag == nil {
		return
	}
	root := w.view(w.root)
	if name := w.overrideCursor(root); name != "" {
		w.cursorText = nil
		w.setSurfaceCursorName("override:"+name, name)
		return
	}
	cursor := driver.CursorAuto
	var custom *driver.CustomCursor
	var text *view
	if root != nil {
		// The view the pointer hovers and presses, along the frontmost path:
		// a fully transparent view, as a list waiting to show, gives none.
		top := viewAt(root, w.lastPointer, func(*view) bool { return true })
		if top != nil && top.kind == driver.KindText {
			text = top
		}
		for v := top; v != nil; v = v.parent {
			st := v.shownStyle()
			if st.CursorImage != nil {
				cursor, custom = st.Cursor, st.CursorImage
				break
			}
			if c := st.Cursor; c != driver.CursorAuto {
				cursor = c
				break
			}
		}
	}
	w.cursorText = nil
	// A text whose spans name no cursor and that does not select keeps its layout untouched: glyphAt would make one it has not drawn.
	if text != nil {
		hasSpanCursor := driver.HasSpanCursor(text.spans)
		st := text.shownStyle()
		canSelect := st.CursorImage == nil && st.Cursor == driver.CursorAuto && text.selects()
		if hasSpanCursor || canSelect {
			if l, isText := text.text.(*textLayout); isText {
				if _, shown := w.surfaceBounds(text); shown {
					local := text.surfacePoint(w.lastPointer)
					idx := l.glyphAt(local.X-text.content.Origin.X, local.Y-text.content.Origin.Y)
					c, ok := driver.CursorAuto, false
					if hasSpanCursor {
						c, ok = driver.SpanCursor(text.spans, idx)
					}
					presses := text.events.Has(driver.EventPress) || text.events.Has(driver.EventLongPress) || text.events.Has(driver.EventPressDown)
					if !ok && canSelect && idx >= 0 && !(presses && driver.PressesAt(text.spans, idx)) {
						c, ok = driver.CursorText, true
					}
					if ok {
						cursor, custom = c, nil
						w.cursorText = text
					}
				}
			}
		}
	}
	if w.surface == 0 {
		return
	}
	var customCur uintptr
	var customKey string
	if custom != nil {
		if getCur, ok := linuxCustomCursor.Get(); ok {
			customCur, customKey = getCur(w, custom, cursor)
		}
		if customCur == 0 {
			cursor = custom.EffectiveFallback(cursor)
		}
	}
	switch {
	case w.surfaceCursorSet && customKey != "" && customKey == w.surfaceCursorKey:
		// Already showing this custom cursor.
	case customCur != 0:
		gtkWidgetSetCursor(w.surface, customCur)
		if w.grabCursorWidget != 0 {
			gtkWidgetSetCursor(w.grabCursorWidget, customCur)
		}
		w.surfaceCursor, w.surfaceCursorKey, w.surfaceCursorSet = cursor, customKey, true
	case w.surfaceCursorSet && w.surfaceCursorKey == "" && cursor == w.surfaceCursor:
		// GTK makes a new cursor for every name it is given.
	case cursor == driver.CursorAuto:
		gtkWidgetSetCursorFromName(w.surface, nil)
		if w.grabCursorWidget != 0 {
			gtkWidgetSetCursorFromName(w.grabCursorWidget, nil)
		}
		w.surfaceCursor, w.surfaceCursorKey, w.surfaceCursorSet = cursor, "", true
	default:
		name := cstr(cursor.Name())
		gtkWidgetSetCursorFromName(w.surface, name)
		if w.grabCursorWidget != 0 {
			gtkWidgetSetCursorFromName(w.grabCursorWidget, name)
		}
		w.surfaceCursor, w.surfaceCursorKey, w.surfaceCursorSet = cursor, "", true
	}
}

// overrideCursor names the cursor that wins over the views' under the
// pointer: the arrow on a scroll bar's thumb, also while a drag of it is
// past the window, and a resize edge's own. It is "" elsewhere.
func (w *window) overrideCursor(root *view) string {
	if w.barDrag != nil {
		return driver.CursorDefault.Name()
	}
	if _, edge, ok := w.resizeEdge(w.lastPointer); ok {
		return edge
	}
	if w.onBarThumb(root, w.lastPointer) {
		return driver.CursorDefault.Name()
	}
	return ""
}

// setGrabCursorWidget mirrors w.surface's current cursor onto widget, a
// non-native descendant of w.surface that took GTK4's implicit pointer grab on
// button press. GTK4's update_cursor stops walking parents at the grabbed
// widget, so mirroring keeps both the initial cursor and drag-time cursor
// transitions (such as grab -> grabbing) visible until the grab ends.
func (w *window) setGrabCursorWidget(widget uintptr) {
	if widget == 0 || widget == w.surface {
		return
	}
	w.grabCursorWidget = widget
	if w.surface != 0 && gtkWidgetGetCursor != nil && gtkWidgetSetCursor != nil {
		gtkWidgetSetCursor(widget, gtkWidgetGetCursor(w.surface))
	}
}

// clearGrabCursorWidget removes the temporary cursor from the grabbed
// descendant once the implicit pointer grab ends so it inherits from w.surface
// again.
func (w *window) clearGrabCursorWidget() {
	if w.grabCursorWidget == 0 {
		return
	}
	if gtkWidgetSetCursor != nil {
		gtkWidgetSetCursor(w.grabCursorWidget, 0)
	}
	w.grabCursorWidget = 0
}

// setSurfaceCursorName shows the cursor name on the surface under key,
// unless it already does.
func (w *window) setSurfaceCursorName(key, name string) {
	if w.surface == 0 || w.surfaceCursorSet && w.surfaceCursorKey == key {
		return
	}
	c := cstr(name)
	gtkWidgetSetCursorFromName(w.surface, c)
	if w.grabCursorWidget != 0 {
		gtkWidgetSetCursorFromName(w.grabCursorWidget, c)
	}
	w.surfaceCursor, w.surfaceCursorKey, w.surfaceCursorSet = driver.CursorAuto, key, true
}

// touch reports the views' fingers, when ok.
func (w *window) touch(ev driver.Event, ok bool) {
	if ok {
		w.captureTouches(&ev)
		w.engine.Dispatch(ev)
	}
}

// listensTouches reports whether a view listens to touches.
func (w *window) listensTouches() bool {
	for _, v := range w.views {
		if v != nil && finger.Listens(v.events) {
			return true
		}
	}
	return false
}

// mouseMoved reports the pointer's move to the views under it that
// follow moves, innermost first.
func (w *window) mouseMoved(mods driver.Modifiers) {
	// The samples belong to the move that brought them: a modifier key's resent move has none.
	samples := w.deviceSamples
	w.deviceSamples = nil
	root := w.view(w.root)
	if root == nil {
		return
	}
	under, _ := viewsAt(root, w.lastPointer, func(v *view) bool { return v.events.Has(driver.EventMouseMove) }, nil)
	for _, v := range slices.Backward(under) {
		local := v.surfacePoint(w.lastPointer)
		w.engine.Dispatch(driver.Event{Kind: driver.EventMouseMove, ID: v.id, Point: local, Page: w.lastPointer,
			Modifiers: mods, Button: hover.Pressed(w.pointerState, mouseButtons), PointerState: w.device, Coalesced: samples})
	}
}

// hoverViews reports the pointer entering and leaving the views that
// follow hovers, as NSH's views hear it from the system.
func (w *window) hoverViews() {
	var under []driver.NodeID
	if root := w.view(w.root); root != nil && w.pointerIn {
		views, _ := viewsAt(root, w.lastPointer, func(v *view) bool { return hover.Follows(v.events) }, nil)
		for _, v := range views {
			under = append(under, v.id)
		}
	}
	for _, e := range w.hovered.Move(under) {
		if v := w.view(e.ID); v != nil {
			e.Point = v.surfacePoint(w.lastPointer)
			e.Page, e.Modifiers, e.Button = w.lastPointer, modifiers(w.pointerState), hover.Pressed(w.pointerState, mouseButtons)
		}
		w.engine.Dispatch(e)
	}
}

// repickDelay is how long after a scroll's last step the views hovered and the cursor follow the content under a still pointer, as on macOS: a pick is a hit test of the surface, and a scroll moves content every frame.
const repickDelay = 120 * time.Millisecond

// scrolledUnderPointer has the views hovered and the cursor follow a scroll once it settles.
func (w *window) scrolledUnderPointer() {
	if !w.pointerIn {
		return
	}
	w.repickAt = time.Now().Add(repickDelay)
	if !w.repicking {
		w.repicking = true
		w.repickIn(repickDelay)
	}
}

func (w *window) repickIn(wait time.Duration) {
	time.AfterFunc(wait, func() {
		w.post(func() {
			if w.closing.Load() {
				return
			}
			if wait := time.Until(w.repickAt); wait > time.Millisecond {
				w.repickIn(wait)
				return
			}
			w.repicking = false
			if w.barDrag == nil {
				w.hoverViews()
				w.updatePointerCursor()
			}
		})
	})
}

// barDrag is the pointer dragging a scroll bar: from is where it pressed
// and origin the scroll view's, in the surface.
type barDrag struct {
	v            *view
	from, origin driver.Point
	drag         scrollbar.Drag
	virtual      bool
	virtualAt    float64
}

// bar returns a scroll view's scroll bar.
func (v *view) bar() scrollbar.Bar {
	b := scrollbar.Bar{Horizontal: v.scrollConfig().Horizontal, RTL: v.win != nil && v.win.dir == gtkTextDirRTL, Frame: v.frame.Size, Content: v.size, Offset: v.offset,
		Inset: v.scrollConfig().Behavior.ContentInset, BarInset: v.scrollConfig().Behavior.BarInset(), VirtualTotal: v.scrollConfig().VirtualTotal, VirtualOrigin: v.scrollConfig().VirtualOrigin}
	if v.win != nil && v.win.barDrag != nil && v.win.barDrag.v == v && v.win.barDrag.virtual {
		b.VirtualAt, b.HasVirtualAt = v.win.barDrag.virtualAt, true
	}
	return b
}

// hoverBars shows the bars of the scroll views whose edge track at, the
// pointer, is over, as macOS does: moving along the track keeps the bar up,
// while crossing the content leaves it alone.
func (w *window) hoverBars(at driver.Point) {
	root := w.view(w.root)
	if root == nil {
		return
	}
	for _, v := range scrollsAt(root, at, nil) {
		c := v.scrollConfig()
		if c.HideIndicator || c.Behavior.NoScroll {
			continue
		}
		if _, _, ok := v.bar().Indicator(); !ok {
			continue
		}
		if v.bar().OnEdge(v.surfacePoint(at)) {
			was := w.showsBar(v)
			w.showBar(v)
			if !was && w.pointerIn && w.barDrag == nil {
				w.updatePointerCursor()
			}
		}
	}
}

// showsBar reports whether v's scroll bar is visible: its opacity is above zero.
func (w *window) showsBar(v *view) bool {
	return v != nil && !v.scrollConfig().HideIndicator && v.barAlpha > 0
}

// pressBar starts dragging the scroll bar under at, if there is one.
func (w *window) pressBar(at driver.Point) bool {
	root := w.view(w.root)
	if root == nil {
		return false
	}
	v, local := barAt(root, at)
	if v == nil || !w.showsBar(v) {
		return false // a faded bar leaves the press to the content, as macOS's does
	}
	w.barDrag = &barDrag{v: v, from: at, origin: driver.Point{X: at.X - local.X, Y: at.Y - local.Y}, drag: v.bar().PressIndicator(local)}
	w.showBar(v)
	w.interruptScroll(v)
	w.scrollEvent(v, driver.EventScrollDragStart)
	w.updatePointerCursor()
	w.dragBar(at)
	return true
}

// dragBar scrolls the dragged bar's view to follow the pointer at at.
func (w *window) dragBar(at driver.Point) {
	d := w.barDrag
	if d.v.deleted {
		w.barDrag = nil
		return
	}
	w.interruptScroll(d.v) // the bar takes over
	local := driver.Point{X: at.X - d.origin.X, Y: at.Y - d.origin.Y}
	if target, ok := d.drag.VirtualOffset(local); ok {
		d.virtual, d.virtualAt = true, target
		w.showBar(d.v)
		w.changed(d.v)
		w.engine.Dispatch(driver.Event{Kind: driver.EventVirtualScroll, ID: d.v.id, VirtualOffset: target, Count: d.v.applied})
		return
	}
	w.scrollTo(d.v, d.drag.Offset(local))
}

func barAt(v *view, p driver.Point) (*view, driver.Point) {
	return viewtree.BarAt(v, p)
}

// pressTarget is the view a click at at in the surface goes to.
func (w *window) pressTarget(at driver.Point) *view {
	root := w.view(w.root)
	if root == nil {
		return nil
	}
	return viewAt(root, at, func(v *view) bool {
		if v.linkText() {
			return v.linkAt(at)
		}
		return v.events.Has(driver.EventPress) || v.kind == driver.KindInput || v.kind == driver.KindWeb
	})
}

// press reports a click at p in the surface, with the modifiers and
// count of its press: on text with links, with the offset of the
// character under it; elsewhere the engine finds the view.
func (w *window) press(at driver.Point) {
	w.pressOn(w.pressTarget(at), at)
}

// pressOn reports a click at at in the surface on v, its press target.
func (w *window) pressOn(v *view, at driver.Point) {
	if v == nil {
		return
	}
	if v.kind == driver.KindWeb {
		return
	}
	ev := w.down
	ev.Kind, ev.ID, ev.Point, ev.Page = driver.EventPress, v.id, v.surfacePoint(at), at
	if v.kind == driver.KindText {
		if l, ok := v.text.(*textLayout); ok {
			ev.Index = l.glyphAt(ev.Point.X-v.content.Origin.X, ev.Point.Y-v.content.Origin.Y)
		}
	}
	w.engine.Dispatch(ev)
}

// pressOutside reports a press at at to each shown view that asks for presses outside it and holds neither the point nor the view there, which may reach past its frame. It does not take the press: on desktops a press outside goes on to what is under the pointer.
func (w *window) pressOutside(at driver.Point) {
	var under *view
	picked := false
	for _, v := range w.views {
		if v == nil || v.deleted || !v.events.Has(driver.EventPressOutside) {
			continue
		}
		if root := w.view(w.root); root != nil && !picked {
			picked, under = true, hit(root, at, func(*view) bool { return true })
		}
		hidden := false
		for p := v; p != nil; p = p.parent {
			if p.viewStyle().Hidden {
				hidden = true
				break
			}
		}
		if hidden {
			continue
		}
		if _, shown := w.surfaceBounds(v); shown && !(driver.Bounds{Size: v.frame.Size}).Contains(v.surfacePoint(at)) && !descendant(under, v) {
			w.engine.Dispatch(driver.Event{Kind: driver.EventPressOutside, ID: v.id, Point: at})
		}
	}
}

// contextIndexAt returns the UTF-8 byte offset of the glyph under surface
// point at in text view v, or -1 outside its glyphs.
func (v *view) contextIndexAt(at driver.Point) int {
	l, ok := v.text.(*textLayout)
	if !ok || l == nil {
		return -1
	}
	local := v.surfacePoint(at)
	return l.glyphAt(local.X-v.content.Origin.X, local.Y-v.content.Origin.Y)
}

// contextMenu reports a secondary click at p to the view under it that
// asks for it, at p in the view's coordinates.
func (w *window) contextMenu(at driver.Point) {
	root := w.view(w.root)
	if root == nil || w.inputMenuAt(at, w.down.Modifiers) {
		return
	}
	idx := 0
	v := viewAt(root, at, func(v *view) bool {
		if !v.events.Has(driver.EventContextMenu) {
			return false
		}
		if v.kind == driver.KindText {
			i := v.contextIndexAt(at)
			if !driver.ContextMenuAt(v.spans, i) {
				return false
			}
			idx = i
		}
		return true
	})
	if v != nil {
		ev := driver.Event{Kind: driver.EventContextMenu, ID: v.id,
			Point: v.surfacePoint(at), Page: at, Modifiers: w.down.Modifiers}
		if v.kind == driver.KindText {
			ev.Index = idx
		}
		w.engine.Dispatch(ev)
	}
}

// setCursor notes that v's cursor changed, for the surface to show at the
// end of the batch if v is under the pointer (updatePointerCursor).
func (w *window) setCursor(v *view) {
	w.cursorStale = true
}

// treeChildren returns v's children in the tree's order, which Tab
// follows where a ZIndex stacks them in another.
func (v *view) treeChildren() []*view {
	if v.win == nil || len(v.win.treeOrders) == 0 {
		return v.children
	}
	return driver.InTreeOrder(v.children, v.win.treeOrders[v], func(c *view) driver.NodeID { return c.id })
}
