package core

import "github.com/nsgo-dev/nsgo/internal/driver"

// The root view's anchored overlays past the window: a desktop shows
// them in popup windows of their own over the screen, as its system's
// menus do, and tells the core where they may go (EventOverlayArea).
// The core places them there, in the root view's coordinates, and marks
// each one so placed ViewProps.BeyondWindow, the one thing the platform
// goes by. Overlays without an anchor, those of modals and frames, and
// modals stay in the window.

// placedByPlatformReach is how far from its anchor an overlay the
// platform places may go, for the core: nowhere near, so it is placed on
// its side as if nothing were in the way and the platform keeps it on
// screen.
const placedByPlatformReach = 1e6

// overlayRoom is where the platform shows the root view's anchored
// overlays past the window (EventOverlayArea).
type overlayRoom struct {
	// area is where they are placed and flipped, in the root view's
	// coordinates, or, when byPlatform, only the size they are laid out
	// in, as the platform places them itself.
	area       Bounds
	byPlatform bool
}

// beyondState is what an overlay shown past the window keeps.
type beyondState struct {
	// real is its anchor's box in the root view; anchor, side and origin are
	// where the platform that places it puts it, as requested
	// (ViewProps.OverlayAnchor, ViewProps.OverlaySide).
	real   Bounds
	anchor Bounds
	side   Placement
	origin Point
	// placed is where that platform said it went (EventOverlayPlaced),
	// taken while its anchor and requested side hold.
	placed *platformPlaced
	// room is the room that platform had for it beside real anchor roomAt,
	// when that was less than its size (a list taller than the screen
	// beside its trigger): laid out in it while that anchor holds.
	room   *Size
	roomAt Bounds
}

// platformPlaced is where a platform placed an overlay.
type platformPlaced struct {
	anchor     Bounds
	size       Size
	origin     Point
	side       Placement
	wantSide   Placement
	wantOrigin Point
}

// setOverlayRoom applies EventOverlayArea.
func (t *Tree) setOverlayRoom(ev driver.Event) {
	var room *overlayRoom
	switch ev.Index {
	case driver.OverlayArea:
		room = &overlayRoom{area: Bounds{Origin: ev.Point, Size: ev.Size}}
	case driver.OverlayPlacedByPlatform:
		room = &overlayRoom{area: Bounds{Size: ev.Size}, byPlatform: true}
	}
	if room == t.overlayRoom || room != nil && t.overlayRoom != nil && *room == *t.overlayRoom {
		return
	}
	had := t.overlayRoom != nil
	t.overlayRoom = room
	if had != (room != nil) && t.view != nil {
		// Enabling or clearing the overlay room changes whether commit
		// computes the root view's overflow area.
		t.mark(t.view)
	}
	// Their room changed: laid out and placed again. With none shown the
	// next one is placed in it as it shows.
	for _, n := range t.view.hosted {
		if !n.deleted && n.hoist.overlay != nil && n.hoist.anchored() {
			t.markLayout(n)
			t.changed = true
		}
	}
}

// overlayPlaced applies EventOverlayPlaced: overlay ID's frame moves where
// the platform put it, and a size less than its own is its room beside
// that anchor, which it is laid out in, so a list scrolls within what is
// on screen.
func (t *Tree) overlayPlaced(ev driver.Event) {
	n := t.node(ev.ID)
	if n == nil || n.hoist == nil || n.hoist.beyond == nil || t.overlayRoom == nil || !t.overlayRoom.byPlatform {
		return
	}
	at := n.hoist.placed
	// A report from a popup that is closing arrives while the overlay is
	// hidden and laid out at zero size; caching that placement would make the
	// next showing extrapolate from the hidden layout (#6011).
	if n.hidden || hiddenIn(n) || at.Bounds.Size.Width <= 0 || at.Bounds.Size.Height <= 0 {
		return
	}
	b := n.hoist.beyond
	placed := &platformPlaced{
		anchor: b.real, size: at.Bounds.Size, origin: ev.Point, side: Placement(ev.Index),
		wantSide: b.side, wantOrigin: b.origin,
	}
	// Less room than its size on an axis: that axis's room, for as long
	// as the anchor holds (it never grows back there: the platform shows
	// a smaller overlay whole).
	short := func(shown, laid Points) bool { return shown < laid-0.5 }
	room := b.room
	if room != nil && b.roomAt != b.real {
		room = nil
	}
	if w, h := short(ev.Size.Width, at.Bounds.Size.Width), short(ev.Size.Height, at.Bounds.Size.Height); w || h {
		r := Size{Width: placedByPlatformReach, Height: placedByPlatformReach}
		if room != nil {
			r = *room
		}
		if w {
			r.Width = min(r.Width, ev.Size.Width)
		}
		if h {
			r.Height = min(r.Height, ev.Size.Height)
		}
		room = &r
	}
	same := func(a, b *platformPlaced) bool { return a == b || a != nil && b != nil && *a == *b }
	sameRoom := room == b.room || room != nil && b.room != nil && *room == *b.room
	if same(placed, b.placed) && sameRoom && b.roomAt == b.real {
		return
	}
	b.placed, b.room, b.roomAt = placed, room, b.real
	t.markLayout(n)
	t.changed = true
}

// anchored reports whether an overlay has an anchor of its own.
func (h *hoistNode) anchored() bool {
	return h.overlay != nil && (h.overlay.Anchor != nil || h.anchorBounds != nil)
}

// beyondWindow returns the room overlay n hosted in host is shown in past
// the window, nil when it stays in it.
func (t *Tree) beyondWindow(n, host *node) *overlayRoom {
	if host != t.view || !n.hoist.anchored() {
		return nil
	}
	return t.overlayRoom
}

// beyondSpace is the room overlay n is laid out in past the window: the
// platform's area, or the room it had beside anchor when it places n
// itself.
func beyondSpace(n *node, room *overlayRoom, anchor Bounds) Size {
	size := room.area.Size
	if b := n.hoist.beyond; room.byPlatform && b != nil && b.room != nil && b.roomAt == anchor {
		size = Size{Width: min(size.Width, b.room.Width), Height: min(size.Height, b.room.Height)}
	}
	return size
}

// beyondArea is where overlay n with margin is placed past the window.
func beyondArea(room *overlayRoom, margin Points) Bounds {
	if room.byPlatform {
		far := Points(placedByPlatformReach)
		return Bounds{Origin: Point{X: -far, Y: -far}, Size: Size{Width: 2 * far, Height: 2 * far}}
	}
	a := room.area
	return Bounds{Origin: Point{X: a.Origin.X + margin, Y: a.Origin.Y + margin},
		Size: Size{Width: max(a.Size.Width-2*margin, 0), Height: max(a.Size.Height-2*margin, 0)}}
}

// placedBy returns where the platform put overlay n, which it places
// itself, at origin on side of anchor at size, as it said. When the anchor
// and requested side hold while the overlay resizes, it keeps the platform's
// chosen side and shifts the origin to keep the anchor-facing edge fixed
// until the platform reports the resized placement.
func placedBy(n *node, anchor Bounds, size Size, origin Point, side Placement) (Point, Placement) {
	b := n.hoist.beyond
	if b == nil || b.placed == nil {
		return origin, side
	}
	p := b.placed
	if p.anchor != anchor || p.wantSide != side {
		return origin, side
	}
	if p.size == size {
		return p.origin, p.side
	}
	est := p.origin
	switch p.side {
	case PlaceTop:
		est.X += origin.X - p.wantOrigin.X
		est.Y += p.size.Height - size.Height
	case PlaceBottom:
		est.X += origin.X - p.wantOrigin.X
	case PlaceLeft:
		est.X += p.size.Width - size.Width
		est.Y += origin.Y - p.wantOrigin.Y
	case PlaceRight:
		est.Y += origin.Y - p.wantOrigin.Y
	}
	return est, p.side
}

// platformAnchor is the box a platform that places an overlay itself puts
// it beside, centered across it, so it goes at origin on side of anchor
// at size where nothing is in the way: the overlay's span across, and
// along from the anchor's far edge to the overlay's, its offset included.
func platformAnchor(anchor Bounds, origin Point, size Size, side Placement) Bounds {
	switch side {
	case PlaceTop:
		end := anchor.Origin.Y + anchor.Size.Height
		top := origin.Y + size.Height
		return Bounds{Origin: Point{X: origin.X, Y: top}, Size: Size{Width: size.Width, Height: max(end-top, 0)}}
	case PlaceLeft:
		end := anchor.Origin.X + anchor.Size.Width
		left := origin.X + size.Width
		return Bounds{Origin: Point{X: left, Y: origin.Y}, Size: Size{Width: max(end-left, 0), Height: size.Height}}
	case PlaceRight:
		return Bounds{Origin: Point{X: anchor.Origin.X, Y: origin.Y}, Size: Size{Width: max(origin.X-anchor.Origin.X, 0), Height: size.Height}}
	}
	return Bounds{Origin: Point{X: origin.X, Y: anchor.Origin.Y}, Size: Size{Width: size.Width, Height: max(origin.Y-anchor.Origin.Y, 0)}}
}

// setBeyond marks overlay n shown past the window or not, beside real,
// and where a platform that places it itself puts it.
func (t *Tree) setBeyond(n *node, beyond bool, real, anchor Bounds, side Placement, origin Point) {
	h := n.hoist
	switch {
	case !beyond && h.beyond == nil:
		return
	case !beyond:
		h.beyond = nil
		t.mark(n)
		return
	case h.beyond == nil:
		h.beyond = &beyondState{}
	case h.beyond.real == real && h.beyond.anchor == anchor && h.beyond.side == side && h.beyond.origin == origin:
		return
	}
	b := h.beyond
	b.real, b.anchor, b.side, b.origin = real, anchor, side, origin
	t.mark(n)
}

// beyondProps writes overlay n's mark into p.
func (h *hoistNode) beyondProps(p *driver.ViewProps) {
	if b := h.beyond; b != nil {
		p.BeyondWindow, p.OverlayAnchor, p.OverlaySide = true, b.anchor, uint8(b.side)
	}
}
