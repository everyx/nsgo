package core

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// beyondApp is a 320 × 480 root with a trigger whose bottom is at 460, and
// an anchored 360 × 200 overlay below it, wider and taller than the room
// it has there, plus an overlay without an anchor.
func beyondApp(positions *[]OverlayPosition) func(cx *Scope) Node {
	return func(cx *Scope) Node {
		var trigger Ref
		return View{Children: []Node{
			View{Ref: &trigger, Style: Style{Position: Absolute, Left: Pt(120), Top: Pt(420), Width: Pt(80), Height: Pt(40)}},
			Overlay{Anchor: &trigger, Placement: PlaceBottom, Align: AlignStart, Margin: 8, TestID: "menu",
				Style:      Style{Width: Pt(360), Height: Pt(200)},
				OnPosition: func(p OverlayPosition) { *positions = append(*positions, p) }},
			Overlay{TestID: "free", Style: Style{Position: Absolute, Left: Pt(10), Top: Pt(10), Width: Pt(20), Height: Pt(20)}},
		}}
	}
}

// sentPropsIn returns the last props batch b sends for n.
func sentPropsIn(b *driver.MountBatch, n *node) (driver.ViewProps, bool) {
	var p driver.ViewProps
	var ok bool
	for _, it := range b.Items {
		if it.Kind == driver.ItemViewProps && it.ID == n.id {
			p, ok = *it.ViewProps, true
		}
	}
	return p, ok
}

// An anchored overlay goes in the area the platform shows overlays in past
// the window, marked so, and back in the window when the platform takes
// the area away; one without an anchor stays in the window.
func TestAnchoredOverlaysGoPastTheWindowInTheAreaGiven(t *testing.T) {
	var positions []OverlayPosition
	h := newHost(t, Size{Width: 320, Height: 480}, beyondApp(&positions))
	h.commit()
	h.drain()
	menu := h.find("menu")
	inside := Bounds{Origin: Point{X: 8, Y: 220}, Size: Size{Width: 360, Height: 200}}
	if got := menu.frame; got != inside {
		t.Fatalf("in the window the menu is at %v, want %v", got, inside)
	}

	// A work area around the window, which starts 100 points from its left
	// and 50 from its top.
	h.tree.Dispatch(driver.Event{Kind: driver.EventOverlayArea, Index: driver.OverlayArea,
		Point: Point{X: -100, Y: -50}, Size: Size{Width: 1280, Height: 800}})
	b := h.commit()
	h.drain()
	past := Bounds{Origin: Point{X: 120, Y: 460}, Size: Size{Width: 360, Height: 200}}
	if got := menu.frame; got != past {
		t.Fatalf("past the window the menu is at %v, want %v", got, past)
	}
	if p, ok := sentPropsIn(b, menu); !ok || !p.BeyondWindow {
		t.Fatalf("the menu's props %+v (sent %v), want it marked past the window", p, ok)
	}
	if !menu.sentProps().BeyondWindow || h.find("free").sentProps().BeyondWindow {
		t.Fatal("only the anchored overlay goes past the window")
	}
	if n := len(positions); n == 0 || positions[n-1].Available.Height != -50+800-8-460 {
		t.Fatalf("positions %+v, want the room below the trigger in the area", positions)
	}

	h.tree.Dispatch(driver.Event{Kind: driver.EventOverlayArea})
	b = h.commit()
	if got := menu.frame; got != inside {
		t.Fatalf("back in the window the menu is at %v, want %v", got, inside)
	}
	if p, ok := sentPropsIn(b, menu); !ok || p.BeyondWindow {
		t.Fatalf("the menu's props %+v (sent %v), want it no longer marked", p, ok)
	}
}

// Where the platform places overlays itself, the core places each on its
// side as if nothing were in the way, gives the platform the box to put
// it beside, and takes where it says it went and the room it had there.
func TestAPlatformPlacesOverlaysPastTheWindow(t *testing.T) {
	var positions []OverlayPosition
	h := newHost(t, Size{Width: 320, Height: 480}, beyondApp(&positions))
	h.tree.Dispatch(driver.Event{Kind: driver.EventOverlayArea, Index: driver.OverlayPlacedByPlatform,
		Size: Size{Width: 1920, Height: 1080}})
	h.commit()
	h.drain()
	menu := h.find("menu")
	below := Bounds{Origin: Point{X: 120, Y: 460}, Size: Size{Width: 360, Height: 200}}
	if got := menu.frame; got != below {
		t.Fatalf("the menu is at %v, want %v", got, below)
	}
	p := menu.sentProps()
	box := Bounds{Origin: Point{X: 120, Y: 420}, Size: Size{Width: 360, Height: 40}}
	if !p.BeyondWindow || p.OverlayAnchor != box || p.OverlaySide != driver.OverlaySideBottom {
		t.Fatalf("props %+v, want the menu past the window below %v", p, box)
	}
	if n := len(positions); n == 0 || positions[n-1].Available != (Size{Width: 1904, Height: 1064}) {
		t.Fatalf("positions %+v, want the display's room less the margin", positions)
	}

	// The platform flipped it above the trigger to keep it on screen.
	h.tree.Dispatch(driver.Event{Kind: driver.EventOverlayPlaced, ID: menu.id, Point: Point{X: 120, Y: 220},
		Index: driver.OverlaySideTop, Size: Size{Width: 360, Height: 200}})
	h.commit()
	h.drain()
	if got := menu.frame.Origin; got != (Point{X: 120, Y: 220}) {
		t.Fatalf("the menu is at %v, want where the platform put it", got)
	}
	if n := len(positions); n == 0 || positions[n-1].Placement != PlaceTop {
		t.Fatalf("positions %+v, want the side the platform put it on", positions)
	}
	if got := menu.sentProps().OverlaySide; got != driver.OverlaySideBottom {
		t.Fatalf("the side sent is %d, want the requested side %d", got, driver.OverlaySideBottom)
	}

	// The screen had room for only 120 points of it there: it is laid out
	// in that room.
	h.tree.Dispatch(driver.Event{Kind: driver.EventOverlayPlaced, ID: menu.id, Point: Point{X: 120, Y: 300},
		Index: driver.OverlaySideTop, Size: Size{Width: 360, Height: 120}})
	h.commit()
	h.drain()
	if n := len(positions); n == 0 || positions[n-1].Available.Height != 120-16 {
		t.Fatalf("positions %+v, want the room the platform had, less the margin", positions)
	}

	// Elsewhere it is ignored.
	h.tree.Dispatch(driver.Event{Kind: driver.EventOverlayArea, Index: driver.OverlayArea,
		Size: Size{Width: 1920, Height: 1080}})
	h.commit()
	h.tree.Dispatch(driver.Event{Kind: driver.EventOverlayPlaced, ID: menu.id, Point: Point{X: 5, Y: 5},
		Index: driver.OverlaySideTop, Size: Size{Width: 360, Height: 200}})
	h.commit()
	if got := menu.frame.Origin; got != (Point{X: 120, Y: 460}) {
		t.Fatalf("placed in the area the menu is at %v, want below its trigger", got)
	}
}

// The root view reaches its overlays past the window, so a press there
// finds them.
func TestTheRootReachesItsOverlaysPastTheWindow(t *testing.T) {
	var positions []OverlayPosition
	h := newHost(t, Size{Width: 320, Height: 480}, beyondApp(&positions))
	h.commit()
	h.tree.Dispatch(driver.Event{Kind: driver.EventOverlayArea, Index: driver.OverlayArea,
		Point: Point{X: -100, Y: -50}, Size: Size{Width: 1280, Height: 800}})
	h.commit()
	root := h.tree.view
	if got, want := root.sent.overflow, (Bounds{Size: Size{Width: 480, Height: 660}}); got != want {
		t.Fatalf("the root's overflow is %v, want %v", got, want)
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventOverlayArea})
	h.commit()
	if got := root.sent.overflow; got.Size.Height > 480 {
		t.Fatalf("back in the window the root's overflow is %v", got)
	}
}

func TestOverlayRoomChangeRecomputesRootOverflow(t *testing.T) {
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		return View{
			Style: Style{Width: Pt(200), Height: Pt(200)},
			Children: []Node{
				View{Style: Style{Width: Pt(320), Height: Pt(100)}},
			},
		}
	})
	h.commit()
	h.tree.Dispatch(driver.Event{Kind: driver.EventOverlayArea, Index: driver.OverlayArea,
		Point: Point{X: -100, Y: -50}, Size: Size{Width: 1280, Height: 800}})
	// Must send the root view's overflow area on this commit rather than
	// leaving it for checkCommit to flag as a missed ItemOverflow.
	h.commit()
	if got, want := h.tree.view.sent.overflow, (Bounds{Size: Size{Width: 320, Height: 200}}); got != want {
		t.Fatalf("root overflow after EventOverlayArea = %v, want %v", got, want)
	}
}

// When a platform flips (and optionally slides) an overlay, core keeps
// sending the requested side and unslid anchor box, and preserves the
// platform's flipped side across same-anchor resizes instead of jumping
// back across the anchor.
func TestPlatformPlacedOverlayKeepsFlippedSideOnSameAnchorResize(t *testing.T) {
	var (
		width, height *Signal[Points]
		anchorSig     *Signal[Bounds]
		positions     []OverlayPosition
	)
	h := newHost(t, Size{Width: 1200, Height: 670}, func(cx *Scope) Node {
		width = NewSignal(cx, Points(220))
		height = NewSignal(cx, Points(300))
		anchorSig = NewSignal(cx, Bounds{Origin: Point{X: 1100, Y: 610}})
		return View{Style: Style{Width: Pt(1200), Height: Pt(670)}, Children: []Node{
			Overlay{
				TestID:       "menu",
				AnchorBounds: anchorSig.Get,
				Placement:    PlaceBottom,
				Align:        AlignStart,
				Offset:       4,
				Margin:       8,
				StyleFunc: func() Style {
					return Style{Width: Pt(width.Get()), Height: Pt(height.Get())}
				},
				OnPosition: func(p OverlayPosition) { positions = append(positions, p) },
			},
		}}
	})
	h.tree.Dispatch(driver.Event{Kind: driver.EventOverlayArea, Index: driver.OverlayPlacedByPlatform,
		Size: Size{Width: 1280, Height: 720}})
	h.commit()
	h.drain()
	menu := h.find("menu")
	wantBox := Bounds{Origin: Point{X: 1100, Y: 610}, Size: Size{Width: 220, Height: 4}}
	if p := menu.sentProps(); p.OverlayAnchor != wantBox || p.OverlaySide != driver.OverlaySideBottom {
		t.Fatalf("initial props = %+v, want anchor=%v side=%d", p, wantBox, driver.OverlaySideBottom)
	}

	// Compositor flips vertically to Top and slides horizontally left by 48pt.
	h.tree.Dispatch(driver.Event{Kind: driver.EventOverlayPlaced, ID: menu.id,
		Point: Point{X: 1052, Y: 310}, Index: driver.OverlaySideTop, Size: Size{Width: 220, Height: 300}})
	h.commit()
	h.drain()
	if got := menu.frame.Origin; got != (Point{X: 1052, Y: 310}) {
		t.Fatalf("flipped origin = %v, want (1052, 310)", got)
	}
	if p := menu.sentProps(); p.OverlayAnchor != wantBox || p.OverlaySide != driver.OverlaySideBottom {
		t.Fatalf("after flip props = %+v, want unchanged anchor=%v requested side=%d", p, wantBox, driver.OverlaySideBottom)
	}
	if pos := positions[len(positions)-1]; pos.Placement != PlaceTop {
		t.Fatalf("OnPosition placement = %v, want PlaceTop", pos.Placement)
	}

	// Click an item that resizes the menu to 320x380 at the same anchor.
	positions = nil
	width.Set(320)
	height.Set(380)
	h.commit()
	h.drain()
	if got, want := menu.frame, (Bounds{Origin: Point{X: 1052, Y: 230}, Size: Size{Width: 320, Height: 380}}); got != want {
		t.Fatalf("resized frame = %v, want %v (must keep Top and bottom edge at 610)", got, want)
	}
	if len(positions) == 0 || positions[len(positions)-1].Placement != PlaceTop {
		t.Fatalf("OnPosition after resize = %+v, want PlaceTop without jumping to PlaceBottom", positions)
	}
	wantResizedBox := Bounds{Origin: Point{X: 1100, Y: 610}, Size: Size{Width: 320, Height: 4}}
	if p := menu.sentProps(); p.OverlayAnchor != wantResizedBox || p.OverlaySide != driver.OverlaySideBottom {
		t.Fatalf("after resize props = %+v, want anchor=%v side=%d", p, wantResizedBox, driver.OverlaySideBottom)
	}

	// Moving to a new anchor resets to the requested side (PlaceBottom).
	anchorSig.Set(Bounds{Origin: Point{X: 300, Y: 100}})
	h.commit()
	h.drain()
	if got, want := menu.frame.Origin, (Point{X: 300, Y: 104}); got != want {
		t.Fatalf("moved anchor origin = %v, want %v", got, want)
	}
	if pos := positions[len(positions)-1]; pos.Placement != PlaceBottom {
		t.Fatalf("moved anchor placement = %v, want PlaceBottom", pos.Placement)
	}
}

func TestPlatformPlacedOverlayAlignEndAndHorizontalFlipResize(t *testing.T) {
	var (
		wRight *Signal[Points]
		hRight *Signal[Points]
		wEnd   *Signal[Points]
	)
	h := newHost(t, Size{Width: 800, Height: 600}, func(cx *Scope) Node {
		wRight = NewSignal(cx, Points(200))
		hRight = NewSignal(cx, Points(100))
		wEnd = NewSignal(cx, Points(200))
		return View{Style: Style{Width: Pt(800), Height: Pt(600)}, Children: []Node{
			Overlay{
				TestID:       "horiz",
				AnchorBounds: func() Bounds { return Bounds{Origin: Point{X: 700, Y: 200}, Size: Size{Width: 40, Height: 30}} },
				Placement:    PlaceRight,
				Align:        AlignStart,
				Offset:       4,
				StyleFunc:    func() Style { return Style{Width: Pt(wRight.Get()), Height: Pt(hRight.Get())} },
			},
			Overlay{
				TestID:       "end",
				AnchorBounds: func() Bounds { return Bounds{Origin: Point{X: 500, Y: 550}, Size: Size{Width: 100, Height: 20}} },
				Placement:    PlaceBottom,
				Align:        AlignEnd,
				Offset:       4,
				StyleFunc:    func() Style { return Style{Width: Pt(wEnd.Get()), Height: Pt(200)} },
			},
		}}
	})
	h.tree.Dispatch(driver.Event{Kind: driver.EventOverlayArea, Index: driver.OverlayPlacedByPlatform,
		Size: Size{Width: 800, Height: 600}})
	h.commit()
	h.drain()

	horiz := h.find("horiz")
	end := h.find("end")
	// Flip horiz Right -> Left (right edge at 700, origin X=500).
	h.tree.Dispatch(driver.Event{Kind: driver.EventOverlayPlaced, ID: horiz.id,
		Point: Point{X: 500, Y: 200}, Index: driver.OverlaySideLeft, Size: Size{Width: 200, Height: 100}})
	// Flip end Bottom -> Top (aligned end: origin X=400, Y=350).
	h.tree.Dispatch(driver.Event{Kind: driver.EventOverlayPlaced, ID: end.id,
		Point: Point{X: 400, Y: 350}, Index: driver.OverlaySideTop, Size: Size{Width: 200, Height: 200}})
	h.commit()
	h.drain()

	wRight.Set(260)
	hRight.Set(140)
	wEnd.Set(300)
	h.commit()
	h.drain()

	if got, want := horiz.frame.Origin, (Point{X: 440, Y: 200}); got != want {
		t.Fatalf("horiz flipped Left resized origin = %v, want %v", got, want)
	}
	if got, want := end.frame.Origin, (Point{X: 300, Y: 350}); got != want {
		t.Fatalf("end flipped Top resized origin = %v, want %v", got, want)
	}
}

// A platform placement report that arrives while an overlay is hidden must
// not be cached for its next showing, or the zero-size hidden layout would
// extrapolate the re-shown overlay away from the anchor (#6011).
func TestPlatformPlacedOverlayIgnoresHiddenReport(t *testing.T) {
	var visible *Signal[bool]
	h := newHost(t, Size{Width: 320, Height: 480}, func(cx *Scope) Node {
		visible = NewSignal(cx, true)
		var trigger Ref
		return View{Children: []Node{
			View{Ref: &trigger, Style: Style{Position: Absolute, Left: Pt(6), Top: Pt(46), Width: Pt(168), Height: Pt(36)}},
			Overlay{Anchor: &trigger, Placement: PlaceTop, Offset: 4, Margin: 4, TestID: "tip",
				StyleFunc: func() Style {
					if !visible.Get() {
						return Style{Display: DisplayNone}
					}
					return Style{Width: Pt(280), Height: Pt(24)}
				}},
		}}
	})
	h.tree.Dispatch(driver.Event{Kind: driver.EventOverlayArea, Index: driver.OverlayPlacedByPlatform,
		Size: Size{Width: 1280, Height: 800}})
	h.commit()
	h.drain()
	tip := h.find("tip")
	want := Bounds{Origin: Point{X: -50, Y: 18}, Size: Size{Width: 280, Height: 24}}
	if tip.frame != want {
		t.Fatalf("shown tip frame = %v, want %v", tip.frame, want)
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventOverlayPlaced, ID: tip.id, Point: Point{X: -50, Y: 18},
		Index: driver.OverlaySideTop, Size: Size{Width: 280, Height: 24}})
	h.commit()
	h.drain()

	visible.Set(false)
	h.commit()
	h.drain()
	// Late placement report from the closing popup, after the overlay is hidden.
	h.tree.Dispatch(driver.Event{Kind: driver.EventOverlayPlaced, ID: tip.id, Point: Point{X: -50, Y: 18},
		Index: driver.OverlaySideTop, Size: Size{Width: 280, Height: 24}})
	h.commit()
	h.drain()

	visible.Set(true)
	h.commit()
	h.drain()
	if tip.frame != want {
		t.Fatalf("re-shown tip frame = %v, want %v", tip.frame, want)
	}
}

// Reopening a platform-placed overlay starts from the anchor-derived
// requested placement, not a platform flip cached before or during hiding,
// and takes the platform's next report only once it shows at its real size.
func TestPlatformPlacedOverlayReopensFromRequestedPlacement(t *testing.T) {
	var shown *Signal[bool]
	h := newHost(t, Size{Width: 320, Height: 480}, func(cx *Scope) Node {
		shown = NewSignal(cx, true)
		var trigger Ref
		return View{Children: []Node{
			View{Ref: &trigger, Style: Style{Position: Absolute, Left: Pt(6), Top: Pt(46), Width: Pt(168), Height: Pt(36)}},
			Overlay{Anchor: &trigger, Placement: PlaceTop, Offset: 4, Margin: 4, TestID: "tip",
				StyleFunc: func() Style {
					if !shown.Get() {
						return Style{Display: DisplayNone}
					}
					return Style{Width: Pt(280), Height: Pt(24)}
				}},
		}}
	})
	h.tree.Dispatch(driver.Event{Kind: driver.EventOverlayArea, Index: driver.OverlayPlacedByPlatform,
		Size: Size{Width: 1280, Height: 800}})
	h.commit()
	h.drain()
	tip := h.find("tip")
	requested := Bounds{Origin: Point{X: -50, Y: 18}, Size: Size{Width: 280, Height: 24}}
	flipped := Bounds{Origin: Point{X: -50, Y: 86}, Size: Size{Width: 280, Height: 24}}
	if tip.frame != requested {
		t.Fatalf("shown tip frame = %v, want %v", tip.frame, requested)
	}

	h.tree.Dispatch(driver.Event{Kind: driver.EventOverlayPlaced, ID: tip.id, Point: flipped.Origin,
		Index: driver.OverlaySideBottom, Size: flipped.Size})
	h.commit()
	h.drain()
	if tip.frame != flipped {
		t.Fatalf("platform-placed tip frame = %v, want %v", tip.frame, flipped)
	}

	shown.Set(false)
	h.commit()
	h.drain()
	// A late hidden report must not be used either.
	h.tree.Dispatch(driver.Event{Kind: driver.EventOverlayPlaced, ID: tip.id, Point: flipped.Origin,
		Index: driver.OverlaySideBottom, Size: flipped.Size})
	h.commit()
	h.drain()

	shown.Set(true)
	h.commit()
	h.drain()
	if tip.frame != requested {
		t.Fatalf("re-shown tip frame = %v, want fresh requested %v before the platform report", tip.frame, requested)
	}

	h.tree.Dispatch(driver.Event{Kind: driver.EventOverlayPlaced, ID: tip.id, Point: flipped.Origin,
		Index: driver.OverlaySideBottom, Size: flipped.Size})
	h.commit()
	h.drain()
	if tip.frame != flipped {
		t.Fatalf("tip frame after platform report = %v, want %v", tip.frame, flipped)
	}
}
