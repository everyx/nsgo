//go:build linux && !android

package linux

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/caption"
)

func TestPopupLayoutShadowMargins(t *testing.T) {
	const mx, my float32 = 39, 45

	t.Run("bottom with shadow margin larger than offset", func(t *testing.T) {
		box := driver.Bounds{Origin: driver.Point{X: 150, Y: 200}, Size: driver.Size{Width: 220, Height: 4}}
		f := driver.Bounds{Origin: driver.Point{X: 150, Y: 204}, Size: driver.Size{Width: 220, Height: 300}}
		rect, ox, oy := popupLayout(box, driver.OverlaySideBottom, f, mx, my)
		// GTK places popover top-left at (rect.x + ox, rect.y + rect.height + oy).
		// Visible frame top-left is (+mx, +my) inside the painter.
		gotLeft := float32(rect.x+ox) + mx
		gotTop := float32(rect.y+rect.h+oy) + my
		if gotLeft != float32(f.Origin.X) || gotTop != float32(f.Origin.Y) {
			t.Fatalf("bottom frame origin = (%.0f, %.0f), want (%.0f, %.0f) (rect=%+v ox=%d oy=%d)",
				gotLeft, gotTop, f.Origin.X, f.Origin.Y, rect, ox, oy)
		}
		if rect.y != 200 {
			t.Fatalf("rect.y = %d, want 200 (stay inside anchor box)", rect.y)
		}
	})

	t.Run("top with shadow margin larger than anchor height", func(t *testing.T) {
		box := driver.Bounds{Origin: driver.Point{X: 200, Y: 500}, Size: driver.Size{Width: 300, Height: 40}}
		f := driver.Bounds{Origin: driver.Point{X: 200, Y: 140}, Size: driver.Size{Width: 300, Height: 360}}
		rect, ox, oy := popupLayout(box, driver.OverlaySideTop, f, mx, my)
		// GTK places popover bottom-left at (rect.x + ox, rect.y + oy).
		// Visible frame bottom is (-my) inside the painter.
		gotLeft := float32(rect.x+ox) + mx
		gotBottom := float32(rect.y+oy) - my
		wantBottom := float32(f.Origin.Y + f.Size.Height)
		if gotLeft != float32(f.Origin.X) || gotBottom != wantBottom {
			t.Fatalf("top frame (left, bottom) = (%.0f, %.0f), want (%.0f, %.0f) (rect=%+v ox=%d oy=%d)",
				gotLeft, gotBottom, f.Origin.X, wantBottom, rect, ox, oy)
		}
		if rect.y != 500 {
			t.Fatalf("rect.y = %d, want 500 (must not push past anchor bottom)", rect.y)
		}
	})

	t.Run("left with shadow margin larger than anchor width", func(t *testing.T) {
		box := driver.Bounds{Origin: driver.Point{X: 300, Y: 100}, Size: driver.Size{Width: 20, Height: 40}}
		f := driver.Bounds{Origin: driver.Point{X: 100, Y: 100}, Size: driver.Size{Width: 200, Height: 40}}
		rect, ox, oy := popupLayout(box, driver.OverlaySideLeft, f, mx, my)
		gotRight := float32(rect.x+ox) - mx
		gotTop := float32(rect.y+oy) + my
		wantRight := float32(f.Origin.X + f.Size.Width)
		if gotRight != wantRight || gotTop != float32(f.Origin.Y) {
			t.Fatalf("left frame (right, top) = (%.0f, %.0f), want (%.0f, %.0f) (rect=%+v ox=%d oy=%d)",
				gotRight, gotTop, wantRight, f.Origin.Y, rect, ox, oy)
		}
		if rect.x != 300 {
			t.Fatalf("rect.x = %d, want 300", rect.x)
		}
	})

	t.Run("right with shadow margin larger than anchor width", func(t *testing.T) {
		box := driver.Bounds{Origin: driver.Point{X: 100, Y: 100}, Size: driver.Size{Width: 20, Height: 40}}
		f := driver.Bounds{Origin: driver.Point{X: 120, Y: 100}, Size: driver.Size{Width: 200, Height: 40}}
		rect, ox, oy := popupLayout(box, driver.OverlaySideRight, f, mx, my)
		gotLeft := float32(rect.x+rect.w+ox) + mx
		gotTop := float32(rect.y+oy) + my
		if gotLeft != float32(f.Origin.X) || gotTop != float32(f.Origin.Y) {
			t.Fatalf("right frame (left, top) = (%.0f, %.0f), want (%.0f, %.0f) (rect=%+v ox=%d oy=%d)",
				gotLeft, gotTop, f.Origin.X, f.Origin.Y, rect, ox, oy)
		}
		if rect.x != 100 {
			t.Fatalf("rect.x = %d, want 100", rect.x)
		}
	})

	t.Run("flipped bottom to top keeps frame flush above anchor", func(t *testing.T) {
		box := driver.Bounds{Origin: driver.Point{X: 150, Y: 440}, Size: driver.Size{Width: 220, Height: 4}}
		f := driver.Bounds{Origin: driver.Point{X: 150, Y: 444}, Size: driver.Size{Width: 220, Height: 360}}
		ff := flippedPopupFrame(box, driver.OverlaySideBottom, driver.OverlaySideTop, f)
		rect, ox, oy := popupLayout(box, driver.OverlaySideTop, ff, mx, my)
		gotBottom := float32(rect.y+oy) - my
		if gotBottom != float32(box.Origin.Y) {
			t.Fatalf("flipped top frame bottom = %.0f, want %.0f (rect=%+v ox=%d oy=%d)",
				gotBottom, box.Origin.Y, rect, ox, oy)
		}
	})

	t.Run("flipped top to bottom preserves gap below anchor", func(t *testing.T) {
		box := driver.Bounds{Origin: driver.Point{X: 150, Y: 200}, Size: driver.Size{Width: 220, Height: 30}}
		f := driver.Bounds{Origin: driver.Point{X: 150, Y: 94}, Size: driver.Size{Width: 220, Height: 100}}
		ff := flippedPopupFrame(box, driver.OverlaySideTop, driver.OverlaySideBottom, f)
		rect, ox, oy := popupLayout(box, driver.OverlaySideBottom, ff, mx, my)
		gotTop := float32(rect.y+rect.h+oy) + my
		wantTop := float32(box.Origin.Y + box.Size.Height + 6)
		if gotTop != wantTop {
			t.Fatalf("flipped bottom frame top = %.0f, want %.0f (rect=%+v ox=%d oy=%d)",
				gotTop, wantTop, rect, ox, oy)
		}
	})

	t.Run("flipped right to left preserves gap left of anchor", func(t *testing.T) {
		box := driver.Bounds{Origin: driver.Point{X: 300, Y: 100}, Size: driver.Size{Width: 20, Height: 40}}
		f := driver.Bounds{Origin: driver.Point{X: 326, Y: 100}, Size: driver.Size{Width: 200, Height: 40}}
		ff := flippedPopupFrame(box, driver.OverlaySideRight, driver.OverlaySideLeft, f)
		rect, ox, oy := popupLayout(box, driver.OverlaySideLeft, ff, mx, my)
		gotRight := float32(rect.x+ox) - mx
		wantRight := float32(box.Origin.X - 6)
		if gotRight != wantRight {
			t.Fatalf("flipped left frame right = %.0f, want %.0f (rect=%+v ox=%d oy=%d)",
				gotRight, wantRight, rect, ox, oy)
		}
	})

	t.Run("flipped left to right preserves gap right of anchor", func(t *testing.T) {
		box := driver.Bounds{Origin: driver.Point{X: 300, Y: 100}, Size: driver.Size{Width: 20, Height: 40}}
		f := driver.Bounds{Origin: driver.Point{X: 94, Y: 100}, Size: driver.Size{Width: 200, Height: 40}}
		ff := flippedPopupFrame(box, driver.OverlaySideLeft, driver.OverlaySideRight, f)
		rect, ox, oy := popupLayout(box, driver.OverlaySideRight, ff, mx, my)
		gotLeft := float32(rect.x+rect.w+ox) + mx
		wantLeft := float32(box.Origin.X + box.Size.Width + 6)
		if gotLeft != wantLeft {
			t.Fatalf("flipped right frame left = %.0f, want %.0f (rect=%+v ox=%d oy=%d)",
				gotLeft, wantLeft, rect, ox, oy)
		}
	})
}

func TestPlacedIgnoresUnconfiguredWaylandLayout(t *testing.T) {
	req := driver.Bounds{Origin: driver.Point{X: 600, Y: 350}, Size: driver.Size{Width: 220, Height: 4}}
	if side, ok := placedSide(driver.OverlaySideBottom, 0, req, 0, 0, driver.Size{Width: 220, Height: 300}); ok {
		t.Fatalf("placedSide with rectAnchor=0 returned (%d, true), want ok=false", side)
	}

	prevAnchor := gdkPopupGetRectAnchor
	prevNative := gtkWidgetGetNative
	t.Cleanup(func() {
		gdkPopupGetRectAnchor = prevAnchor
		gtkWidgetGetNative = prevNative
	})

	gdkPopupGetRectAnchor = func(uintptr) int32 { return 0 }
	nativeCalled := false
	gtkWidgetGetNative = func(uintptr) uintptr { nativeCalled = true; return 0 }

	var events []driver.Event
	eng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
		Event: func(_ uint32, ev driver.Event) { events = append(events, ev) },
	})
	t.Cleanup(eng.Close)

	root := &view{id: 1}
	popupView := &view{id: 2, frame: driver.Bounds{Origin: driver.Point{X: 600, Y: 354}, Size: driver.Size{Width: 220, Height: 300}}}
	w := &window{
		engine: eng,
		root:   root.id,
		views:  []*view{nil, root, popupView},
	}
	p := &overlayPopup{
		w:           w,
		v:           popupView,
		request:     req,
		side:        driver.OverlaySideBottom,
		appliedSide: driver.OverlaySideBottom,
		size:        popupView.frame.Size,
		marginX:     39,
		marginY:     45,
		placedOnce:  true,
	}

	p.placed(42)

	if nativeCalled {
		t.Fatal("placed continued past rect_anchor == 0 check")
	}
	if p.appliedSide != driver.OverlaySideBottom || p.flipAdjusted {
		t.Fatalf("unconfigured layout mutated flip state: appliedSide=%d flipAdjusted=%v", p.appliedSide, p.flipAdjusted)
	}
	if p.toldSet || len(events) != 0 || len(w.tasks) != 0 {
		t.Fatalf("unconfigured layout dispatched state: toldSet=%v events=%+v tasks=%d", p.toldSet, events, len(w.tasks))
	}
}

func TestPopupPlacementCacheAndSameAnchorResize(t *testing.T) {
	prevSetPos := gtkPopoverSetPosition
	prevSetPoint := gtkPopoverSetPointingTo
	prevSetOff := gtkPopoverSetOffset
	prevPresent := gtkPopoverPresent
	prevHalign := gtkWidgetSetHalign
	prevValign := gtkWidgetSetValign
	prevDraw := gtkWidgetQueueDraw
	prevResize := gtkWidgetQueueResize
	t.Cleanup(func() {
		gtkPopoverSetPosition = prevSetPos
		gtkPopoverSetPointingTo = prevSetPoint
		gtkPopoverSetOffset = prevSetOff
		gtkPopoverPresent = prevPresent
		gtkWidgetSetHalign = prevHalign
		gtkWidgetSetValign = prevValign
		gtkWidgetQueueDraw = prevDraw
		gtkWidgetQueueResize = prevResize
	})

	type call struct {
		pos    int32
		rect   gdkRectangle
		ox, oy int32
	}
	var calls []call
	var lastPos int32
	var lastRect gdkRectangle
	var lastOX, lastOY int32
	var draws, resizes int

	gtkPopoverSetPosition = func(_ uintptr, pos int32) { lastPos = pos }
	gtkPopoverSetPointingTo = func(_ uintptr, r *gdkRectangle) { lastRect = *r }
	gtkPopoverSetOffset = func(_ uintptr, ox, oy int32) { lastOX, lastOY = ox, oy }
	gtkPopoverPresent = func(uintptr) { calls = append(calls, call{lastPos, lastRect, lastOX, lastOY}) }
	gtkWidgetSetHalign = func(uintptr, int32) {}
	gtkWidgetSetValign = func(uintptr, int32) {}
	gtkWidgetQueueDraw = func(uintptr) { draws++ }
	gtkWidgetQueueResize = func(uintptr) { resizes++ }

	shadowStyle := driver.ViewStyle{
		Effects: &driver.Effects{
			Shadows: []driver.BoxShadow{{Offset: driver.Point{Y: 6}, Blur: 18, Color: 0x00000040}},
		},
	}
	mx, my := popupMargin(&shadowStyle)
	if mx != 39 || my != 45 {
		t.Fatalf("popupMargin = (%v, %v), want (39, 45)", mx, my)
	}

	v := &view{
		id:    2,
		style: new(shadowStyle),
		frame: driver.Bounds{Origin: driver.Point{X: 1100, Y: 614}, Size: driver.Size{Width: 220, Height: 300}},
		props: &driver.ViewProps{
			BeyondWindow:  true,
			OverlayAnchor: driver.Bounds{Origin: driver.Point{X: 1100, Y: 610}, Size: driver.Size{Width: 220, Height: 4}},
			OverlaySide:   driver.OverlaySideBottom,
		},
	}
	p := &overlayPopup{w: &window{}, v: v, popover: 10, painter: 11}

	// 1. Initial placement requests Bottom with negative shadow offset oy=-45.
	p.place()
	if len(calls) != 1 || calls[0].pos != 3 || calls[0].ox != -39 || calls[0].oy != -45 {
		t.Fatalf("initial placement = %+v, want pos=Bottom(3) ox=-39 oy=-45", calls)
	}

	// 2. Compositor flips to Top and slides horizontally left to x=1052.
	if !p.shouldFlipReapply(driver.OverlaySideTop) {
		t.Fatal("expected flip reapply for Bottom -> Top")
	}
	p.appliedSide = driver.OverlaySideTop
	p.flipAdjusted = true
	if p.shouldFlipReapply(driver.OverlaySideBottom) {
		t.Fatal("shouldFlipReapply must guard against ping-pong on same placement")
	}

	// Core applies EventOverlayPlaced (frame moves to slid+flipped (1052, 310),
	// props stay at requested Bottom + unslid anchor box).
	v.frame.Origin = driver.Point{X: 1052, Y: 310}
	calls, draws = nil, 0
	p.place()
	if len(calls) != 0 {
		t.Fatalf("unrelated/post-placed batch called gtkPopoverPresent %d times, want 0", len(calls))
	}
	if draws != 0 {
		t.Fatalf("frame origin update alone queued %d painter redraws, want 0", draws)
	}

	// 3. Same-anchor resize to 320x380 keeps appliedSide=Top and unslid ox=-39, oy=+45.
	v.frame = driver.Bounds{Origin: driver.Point{X: 1052, Y: 230}, Size: driver.Size{Width: 320, Height: 380}}
	v.ownProps().OverlayAnchor = driver.Bounds{Origin: driver.Point{X: 1100, Y: 610}, Size: driver.Size{Width: 320, Height: 4}}
	p.place()
	if p.appliedSide != driver.OverlaySideTop {
		t.Fatalf("same-anchor resize reset appliedSide to %d, want Top(%d)", p.appliedSide, driver.OverlaySideTop)
	}
	if p.flipAdjusted {
		t.Fatal("same-anchor resize did not reset flipAdjusted for new size")
	}
	if len(calls) != 1 || calls[0].pos != 2 || calls[0].ox != -39 || calls[0].oy != 45 {
		t.Fatalf("resized placement = %+v, want pos=Top(2) ox=-39 oy=+45 (slide must not weld into ox)", calls)
	}

	// 4. If resized popup flips back Top -> Bottom, one flip adjustment is allowed.
	if !p.shouldFlipReapply(driver.OverlaySideBottom) {
		t.Fatal("expected flip reapply for resized Top -> Bottom")
	}

	// 5. Same-anchor AlignEnd resize shifts box.X by -dw and still keeps appliedSide=Top.
	calls = nil
	v.frame = driver.Bounds{Origin: driver.Point{X: 1002, Y: 230}, Size: driver.Size{Width: 370, Height: 380}}
	v.ownProps().OverlayAnchor = driver.Bounds{Origin: driver.Point{X: 1050, Y: 610}, Size: driver.Size{Width: 370, Height: 4}}
	p.place()
	if p.appliedSide != driver.OverlaySideTop {
		t.Fatalf("AlignEnd same-anchor resize reset appliedSide to %d, want Top", p.appliedSide)
	}
	if len(calls) != 1 || calls[0].pos != 2 || calls[0].ox != -39 || calls[0].oy != 45 {
		t.Fatalf("AlignEnd resized placement = %+v, want pos=Top(2) ox=-39 oy=+45", calls)
	}

	// 6. Margin change triggers re-placement and painter redraw while keeping appliedSide=Top.
	calls, draws = nil, 0
	v.style = &driver.ViewStyle{}
	p.place()
	if len(calls) != 1 || calls[0].pos != 2 || calls[0].ox != -12 || calls[0].oy != 12 {
		t.Fatalf("margin change placement = %+v, want pos=Top(2) ox=-12 oy=+12", calls)
	}
	if draws == 0 {
		t.Fatal("margin change did not queue painter redraw")
	}

	// 7. Moving to a different anchor resets appliedSide back to requested Bottom.
	calls = nil
	v.frame = driver.Bounds{Origin: driver.Point{X: 200, Y: 104}, Size: driver.Size{Width: 370, Height: 380}}
	v.ownProps().OverlayAnchor = driver.Bounds{Origin: driver.Point{X: 200, Y: 100}, Size: driver.Size{Width: 370, Height: 4}}
	p.place()
	if p.appliedSide != driver.OverlaySideBottom {
		t.Fatalf("moved anchor kept appliedSide=%d, want Bottom(%d)", p.appliedSide, driver.OverlaySideBottom)
	}
	if len(calls) != 1 || calls[0].pos != 3 {
		t.Fatalf("moved anchor placement = %+v, want pos=Bottom(3)", calls)
	}
}

func TestPopupDrawOffsetTracksCapturedNodeOrigin(t *testing.T) {
	v := &view{
		id:          2,
		frame:       driver.Bounds{Origin: driver.Point{X: 600, Y: 614}, Size: driver.Size{Width: 220, Height: 300}},
		allocOrigin: driver.Point{X: 600, Y: 614},
	}
	p := &overlayPopup{
		v:          v,
		marginX:    39,
		marginY:    45,
		offX:       39 - 600,
		offY:       45 - 614,
		nodeOrigin: v.allocOrigin,
	}

	// Core updates v.frame.Origin to (600, 310) before root re-allocates/snapshots.
	v.frame.Origin = driver.Point{X: 600, Y: 310}
	p.offX = p.marginX - float32(v.frame.Origin.X)
	p.offY = p.marginY - float32(v.frame.Origin.Y)

	// Input offset tracks v.frame.Origin, while drawOffset keeps translating the
	// old render node using its captured origin (600, 614) -> frame stays at (39, 45).
	dx, dy := p.drawOffset()
	if dx != 39-600 || dy != 45-614 {
		t.Fatalf("drawOffset before re-capture = (%v, %v), want (%v, %v)", dx, dy, 39-600, 45-614)
	}

	// After root re-allocates at (600, 310) and captureOverlay records the new node:
	v.allocOrigin = driver.Point{X: 600, Y: 310}
	p.nodeOrigin = v.allocOrigin
	dx, dy = p.drawOffset()
	if dx != 39-600 || dy != 45-310 {
		t.Fatalf("drawOffset after re-capture = (%v, %v), want (%v, %v)", dx, dy, 39-600, 45-310)
	}
}

func TestPopupInputConvertsPopoverToPainterCoordinates(t *testing.T) {
	prevCompute := gtkWidgetComputePoint
	t.Cleanup(func() { gtkWidgetComputePoint = prevCompute })

	const popoverWidget, painterWidget uintptr = 101, 202
	gtkWidgetComputePoint = func(widget, target uintptr, pt, out *graphenePoint) int32 {
		if widget != popoverWidget || target != painterWidget {
			return 0
		}
		// Simulate a popover whose painter starts at (8, 12) inside the popover.
		out.x = pt.x - 8
		out.y = pt.y - 12
		return 1
	}

	w := &window{}
	const h uintptr = 999991
	overlayPopups[h] = &overlayPopup{
		w:       w,
		handle:  h,
		popover: popoverWidget,
		painter: painterWidget,
		offX:    39 - 600,
		offY:    45 - 310,
	}
	t.Cleanup(func() { delete(overlayPopups, h) })

	gotW, gotX, gotY := popupInput(h, 8+39+25, 12+45+40)
	if gotW != w {
		t.Fatal("popupInput returned wrong window")
	}
	if gotX != 625 || gotY != 350 {
		t.Fatalf("popupInput = (%v, %v), want (625, 350)", gotX, gotY)
	}
}

func TestShieldSkipsResizeAndCaptionForPopupEvents(t *testing.T) {
	prevEvType := gdkEventGetEventType
	prevEvPos := gdkEventGetPosition
	prevEvSurf := gdkEventGetSurface
	prevBtn := gdkButtonEventGetButton
	prevDev := gdkEventGetDevice
	prevMods := gdkEventGetModifierState
	prevDevSrc := gdkDeviceGetSource
	prevNative := gtkWidgetGetNative
	prevSurf := gtkNativeGetSurface
	prevSurfXform := gtkNativeGetSurfaceTransform
	prevCompute := gtkWidgetComputePoint
	prevPick := gtkWidgetPick
	prevWidth := gtkWidgetGetWidth
	prevHeight := gtkWidgetGetHeight
	prevMax := gtkWindowIsMaximized
	prevFull := gtkWindowIsFullscreen
	prevBeginResize := gdkToplevelBeginResize
	prevDraw := gtkWidgetQueueDraw
	prevWinActive := gtkWindowIsActive
	prevWinClose := gtkWindowClose
	t.Cleanup(func() {
		gdkEventGetEventType = prevEvType
		gdkEventGetPosition = prevEvPos
		gdkEventGetSurface = prevEvSurf
		gdkButtonEventGetButton = prevBtn
		gdkEventGetDevice = prevDev
		gdkEventGetModifierState = prevMods
		gdkDeviceGetSource = prevDevSrc
		gtkWidgetGetNative = prevNative
		gtkNativeGetSurface = prevSurf
		gtkNativeGetSurfaceTransform = prevSurfXform
		gtkWidgetComputePoint = prevCompute
		gtkWidgetPick = prevPick
		gtkWidgetGetWidth = prevWidth
		gtkWidgetGetHeight = prevHeight
		gtkWindowIsMaximized = prevMax
		gtkWindowIsFullscreen = prevFull
		gdkToplevelBeginResize = prevBeginResize
		gtkWidgetQueueDraw = prevDraw
		gtkWindowIsActive = prevWinActive
		gtkWindowClose = prevWinClose
	})

	const (
		winHandle    uintptr = 10
		surfaceW     uintptr = 20
		winNative    uintptr = 30
		winSurface   uintptr = 40
		popoverW     uintptr = 50
		painterW     uintptr = 51
		popupSurface uintptr = 60
		mouseDev     uintptr = 70
		popupHandle  uintptr = 999992
	)

	var resizes int
	var evSurf uintptr
	var evPos driver.Point
	gdkEventGetEventType = func(uintptr) int32 { return gdkButtonPress }
	gdkEventGetPosition = func(_ uintptr, x, y *float64) int32 { *x, *y = float64(evPos.X), float64(evPos.Y); return 1 }
	gdkEventGetSurface = func(uintptr) uintptr { return evSurf }
	gdkButtonEventGetButton = func(uintptr) uint32 { return 1 }
	gdkEventGetDevice = func(uintptr) uintptr { return mouseDev }
	gdkEventGetModifierState = func(uintptr) uint32 { return 0 }
	gdkDeviceGetSource = func(uintptr) int32 { return 0 } // mouse
	gtkWidgetGetNative = func(w uintptr) uintptr {
		if w == popoverW {
			return popoverW
		}
		return winNative
	}
	gtkNativeGetSurface = func(n uintptr) uintptr {
		if n == popoverW {
			return popupSurface
		}
		return winSurface
	}
	gtkNativeGetSurfaceTransform = func(_ uintptr, x, y *float64) { *x, *y = 0, 0 }
	gtkWidgetComputePoint = func(_, _ uintptr, pt, out *graphenePoint) int32 { *out = *pt; return 1 }
	gtkWidgetPick = func(uintptr, float64, float64, int32) uintptr { return 0 }
	gtkWidgetGetWidth = func(uintptr) int32 { return 800 }
	gtkWidgetGetHeight = func(uintptr) int32 { return 600 }
	gtkWindowIsMaximized = func(uintptr) int32 { return 0 }
	gtkWindowIsFullscreen = func(uintptr) int32 { return 0 }
	gdkToplevelBeginResize = func(uintptr, int32, uintptr, int32, float64, float64, uint32) { resizes++ }
	gtkWidgetQueueDraw = func(uintptr) {}
	gtkWindowIsActive = func(uintptr) int32 { return 1 }
	gtkWindowClose = func(uintptr) {}

	eng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{})
	t.Cleanup(eng.Close)

	root := &view{id: 1, frame: driver.Bounds{Size: driver.Size{Width: 800, Height: 600}}}
	w := &window{
		win:       winHandle,
		surface:   surfaceW,
		kind:      driver.SurfaceWindow,
		chrome:    chrome{titleBar: driver.TitleBarHidden},
		engine:    eng,
		root:      root.id,
		views:     []*view{nil, root},
		heldMouse: true,
		animator:  driver.NewAnimator(func(driver.Event) {}),
		ticking:   true,
	}
	p := &overlayPopup{
		w:       w,
		handle:  popupHandle,
		popover: popoverW,
		painter: painterW,
		offX:    0,
		offY:    0,
	}
	w.overlayPopups = []*overlayPopup{p}
	overlayPopups[popupHandle] = p
	t.Cleanup(func() { delete(overlayPopups, popupHandle) })

	// 1. Popup press overlapping the east resize edge must NOT start window resize.
	evSurf = popupSurface
	evPos = driver.Point{X: 798, Y: 300}
	if shieldCallback(0, 1, popupHandle) != 0 {
		t.Fatal("shieldCallback consumed popup press over window resize edge")
	}
	if resizes != 0 {
		t.Fatalf("popup press triggered %d window resizes, want 0", resizes)
	}

	// 2. Popup press overlapping the close caption button must NOT press caption.
	closeAt := driver.Point{X: 780, Y: 18}
	if got := w.captionAt(closeAt); got == caption.None {
		t.Fatalf("test setup: expected caption button at %v", closeAt)
	}
	evSurf = popupSurface
	evPos = closeAt
	if shieldCallback(0, 1, popupHandle) != 0 {
		t.Fatal("shieldCallback consumed popup press over caption button")
	}
	if w.caption.held || w.caption.pressed != caption.None {
		t.Fatalf("popup press activated caption button: held=%v pressed=%v", w.caption.held, w.caption.pressed)
	}

	// 3. Direct main-surface press at the same resize edge still starts window resize.
	evSurf = winSurface
	evPos = driver.Point{X: 798, Y: 300}
	if !w.shield(1) || resizes != 1 {
		t.Fatalf("main-surface resize edge press: resizes=%d, want 1", resizes)
	}
}

func TestPassThroughPopupEmptiesInputRegionDuringLayout(t *testing.T) {
	prevAnchor := gdkPopupGetRectAnchor
	prevCreate := cairoRegionCreate
	prevUnion := cairoRegionUnionRectangle
	prevSetRegion := gdkSurfaceSetInputRegion
	prevDestroy := cairoRegionDestroy
	t.Cleanup(func() {
		gdkPopupGetRectAnchor = prevAnchor
		cairoRegionCreate = prevCreate
		cairoRegionUnionRectangle = prevUnion
		gdkSurfaceSetInputRegion = prevSetRegion
		cairoRegionDestroy = prevDestroy
	})

	type regionCall struct {
		surface uintptr
		rects   []cairoRectInt
	}
	var nextRegion uintptr = 500
	liveRects := map[uintptr][]cairoRectInt{}
	var applied []regionCall
	var destroyed int

	gdkPopupGetRectAnchor = func(uintptr) int32 { return 0 }
	cairoRegionCreate = func() uintptr {
		nextRegion++
		liveRects[nextRegion] = nil
		return nextRegion
	}
	cairoRegionUnionRectangle = func(region uintptr, r *cairoRectInt) int32 {
		liveRects[region] = append(liveRects[region], *r)
		return 0
	}
	gdkSurfaceSetInputRegion = func(surface, region uintptr) {
		applied = append(applied, regionCall{
			surface: surface,
			rects:   append([]cairoRectInt(nil), liveRects[region]...),
		})
	}
	cairoRegionDestroy = func(region uintptr) {
		delete(liveRects, region)
		destroyed++
	}

	eng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{})
	t.Cleanup(eng.Close)

	root := &view{id: 1}
	popupView := &view{
		id:    2,
		frame: driver.Bounds{Origin: driver.Point{X: 40, Y: 80}, Size: driver.Size{Width: 160, Height: 48}},
		props: &driver.ViewProps{BeyondWindow: true, PointerEvents: driver.PointerEventsNone},
	}
	w := &window{
		engine: eng,
		root:   root.id,
		views:  []*view{nil, root, popupView},
	}
	const (
		popupHandle  uintptr = 999993
		popupSurface uintptr = 61
	)
	p := &overlayPopup{
		w:           w,
		v:           popupView,
		handle:      popupHandle,
		side:        driver.OverlaySideTop,
		appliedSide: driver.OverlaySideTop,
		size:        popupView.frame.Size,
		placedOnce:  true,
	}
	overlayPopups[popupHandle] = p
	t.Cleanup(func() { delete(overlayPopups, popupHandle) })

	// Even before Wayland configures the popup (rect_anchor == 0) and before any
	// posted task runs, a pass-through popup empties its surface input region in
	// the layout callback itself.
	popupLayoutCallback(popupSurface, 184, 72, popupHandle)
	if len(applied) != 1 || applied[0].surface != popupSurface || len(applied[0].rects) != 0 {
		t.Fatalf("pass-through layout input region calls = %+v, want 1 empty region on surface %d", applied, popupSurface)
	}
	if destroyed != 1 || len(liveRects) != 0 {
		t.Fatalf("cairo region lifecycle: destroyed=%d live=%d, want 1 and 0", destroyed, len(liveRects))
	}

	// An interactive popup does not empty its input region synchronously during layout.
	applied, destroyed = nil, 0
	popupView.ownProps().PointerEvents = driver.PointerEventsAuto
	popupLayoutCallback(popupSurface, 184, 72, popupHandle)
	if len(applied) != 0 {
		t.Fatalf("interactive layout unexpectedly set synchronous input region: %+v", applied)
	}
}

func TestFlippedPopupSuppressesSnapshotUntilFlipPlacementLands(t *testing.T) {
	prevAnchor := gdkPopupGetRectAnchor
	prevPosX := gdkPopupGetPositionX
	prevPosY := gdkPopupGetPositionY
	prevSurfW := gdkSurfaceGetWidth
	prevSurfH := gdkSurfaceGetHeight
	prevNative := gtkWidgetGetNative
	prevSurf := gtkNativeGetSurface
	prevSurfXform := gtkNativeGetSurfaceTransform
	prevCompute := gtkWidgetComputePoint
	prevSetPos := gtkPopoverSetPosition
	prevSetPoint := gtkPopoverSetPointingTo
	prevSetOff := gtkPopoverSetOffset
	prevPresent := gtkPopoverPresent
	prevHalign := gtkWidgetSetHalign
	prevValign := gtkWidgetSetValign
	prevDraw := gtkWidgetQueueDraw
	prevResize := gtkWidgetQueueResize
	prevCreate := cairoRegionCreate
	prevUnion := cairoRegionUnionRectangle
	prevSetRegion := gdkSurfaceSetInputRegion
	prevDestroy := cairoRegionDestroy
	prevSave := gtkSnapshotSave
	prevTranslate := gtkSnapshotTranslate
	prevAppend := gtkSnapshotAppendNode
	prevRestore := gtkSnapshotRestore
	t.Cleanup(func() {
		gdkPopupGetRectAnchor = prevAnchor
		gdkPopupGetPositionX = prevPosX
		gdkPopupGetPositionY = prevPosY
		gdkSurfaceGetWidth = prevSurfW
		gdkSurfaceGetHeight = prevSurfH
		gtkWidgetGetNative = prevNative
		gtkNativeGetSurface = prevSurf
		gtkNativeGetSurfaceTransform = prevSurfXform
		gtkWidgetComputePoint = prevCompute
		gtkPopoverSetPosition = prevSetPos
		gtkPopoverSetPointingTo = prevSetPoint
		gtkPopoverSetOffset = prevSetOff
		gtkPopoverPresent = prevPresent
		gtkWidgetSetHalign = prevHalign
		gtkWidgetSetValign = prevValign
		gtkWidgetQueueDraw = prevDraw
		gtkWidgetQueueResize = prevResize
		cairoRegionCreate = prevCreate
		cairoRegionUnionRectangle = prevUnion
		gdkSurfaceSetInputRegion = prevSetRegion
		cairoRegionDestroy = prevDestroy
		gtkSnapshotSave = prevSave
		gtkSnapshotTranslate = prevTranslate
		gtkSnapshotAppendNode = prevAppend
		gtkSnapshotRestore = prevRestore
	})

	const (
		surfaceW     uintptr = 21
		winNative    uintptr = 31
		winSurface   uintptr = 41
		popoverW     uintptr = 52
		painterW     uintptr = 53
		popupSurface uintptr = 62
		renderNode   uintptr = 777
		snapshotH    uintptr = 888
		popupHandle  uintptr = 999994
	)

	var (
		rectAnchor   int32
		posX, posY   int32
		presentedPos []int32
		lastPos      int32
		appended     []uintptr
		draws        int
	)
	gdkPopupGetRectAnchor = func(uintptr) int32 { return rectAnchor }
	gdkPopupGetPositionX = func(uintptr) int32 { return posX }
	gdkPopupGetPositionY = func(uintptr) int32 { return posY }
	gdkSurfaceGetWidth = func(uintptr) int32 { return 298 }
	gdkSurfaceGetHeight = func(uintptr) int32 { return 390 }
	gtkWidgetGetNative = func(w uintptr) uintptr {
		if w == popoverW {
			return popoverW
		}
		return winNative
	}
	gtkNativeGetSurface = func(n uintptr) uintptr {
		if n == popoverW {
			return popupSurface
		}
		return winSurface
	}
	gtkNativeGetSurfaceTransform = func(_ uintptr, x, y *float64) { *x, *y = 0, 0 }
	gtkWidgetComputePoint = func(_, _ uintptr, pt, out *graphenePoint) int32 { *out = *pt; return 1 }
	gtkPopoverSetPosition = func(_ uintptr, pos int32) { lastPos = pos }
	gtkPopoverSetPointingTo = func(uintptr, *gdkRectangle) {}
	gtkPopoverSetOffset = func(uintptr, int32, int32) {}
	gtkPopoverPresent = func(uintptr) { presentedPos = append(presentedPos, lastPos) }
	gtkWidgetSetHalign = func(uintptr, int32) {}
	gtkWidgetSetValign = func(uintptr, int32) {}
	gtkWidgetQueueDraw = func(uintptr) { draws++ }
	gtkWidgetQueueResize = func(uintptr) {}
	cairoRegionCreate = func() uintptr { return 1 }
	cairoRegionUnionRectangle = func(uintptr, *cairoRectInt) int32 { return 0 }
	gdkSurfaceSetInputRegion = func(uintptr, uintptr) {}
	cairoRegionDestroy = func(uintptr) {}
	gtkSnapshotSave = func(uintptr) {}
	gtkSnapshotTranslate = func(uintptr, *graphenePoint) {}
	gtkSnapshotAppendNode = func(_ uintptr, node uintptr) { appended = append(appended, node) }
	gtkSnapshotRestore = func(uintptr) {}

	var events []driver.Event
	eng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
		Event: func(_ uint32, ev driver.Event) { events = append(events, ev) },
	})
	t.Cleanup(eng.Close)

	shadowStyle := driver.ViewStyle{
		Effects: &driver.Effects{
			Shadows: []driver.BoxShadow{{Offset: driver.Point{Y: 6}, Blur: 18, Color: 0x00000040}},
		},
	}
	box := driver.Bounds{Origin: driver.Point{X: 200, Y: 500}, Size: driver.Size{Width: 220, Height: 4}}
	root := &view{id: 1}
	popupView := &view{
		id:          2,
		style:       new(shadowStyle),
		frame:       driver.Bounds{Origin: driver.Point{X: 200, Y: 504}, Size: driver.Size{Width: 220, Height: 300}},
		allocOrigin: driver.Point{X: 200, Y: 504},
		props: &driver.ViewProps{
			BeyondWindow:  true,
			OverlayAnchor: box,
			OverlaySide:   driver.OverlaySideBottom,
		},
	}
	w := &window{
		surface:  surfaceW,
		popupGap: 4, // already calibrated so placed does not queue a calibration re-place
		engine:   eng,
		root:     root.id,
		views:    []*view{nil, root, popupView},
	}
	p := &overlayPopup{
		w:          w,
		v:          popupView,
		handle:     popupHandle,
		popover:    popoverW,
		painter:    painterW,
		node:       renderNode,
		nodeOrigin: popupView.allocOrigin,
	}
	overlayPopups[popupHandle] = p
	setWidget(painterW, widgetRef{w: w, popup: p})
	t.Cleanup(func() {
		forgetWidget(painterW)
		delete(overlayPopups, popupHandle)
	})

	p.place()
	if len(presentedPos) != 1 || presentedPos[0] != 3 {
		t.Fatalf("initial present positions = %v, want [3 (Bottom)]", presentedPos)
	}

	// Before any flip is detected, painterSnapshotCallback draws the captured node.
	painterSnapshotCallback(painterW, snapshotH)
	if len(appended) != 1 || appended[0] != renderNode {
		t.Fatalf("snapshot before flip appended %v, want [%d]", appended, renderNode)
	}

	// 1. Compositor flips the popup from Bottom to Top (GDK_GRAVITY_NORTH_WEST = 1,
	// frame placed above box.Origin.Y = 500 at y = 200 -> surface y = 200 - 45 = 155).
	appended, draws = nil, 0
	rectAnchor = 1
	posX, posY = 200-39, 200-45
	p.placed(popupSurface)

	if !p.unplaced || p.appliedSide != driver.OverlaySideTop || !p.flipAdjusted {
		t.Fatalf("after flip layout: unplaced=%v appliedSide=%d flipAdjusted=%v, want true, Top(%d), true",
			p.unplaced, p.appliedSide, p.flipAdjusted, driver.OverlaySideTop)
	}
	if draws == 0 {
		t.Fatal("flip transition did not queue painter draw to hide unplaced frame")
	}
	if p.toldSet || len(events) != 0 {
		t.Fatalf("flip transition reported intermediate placement early: toldSet=%v events=%+v", p.toldSet, events)
	}

	// While the flip re-application is still pending, snapshot must draw nothing.
	painterSnapshotCallback(painterW, snapshotH)
	if len(appended) != 0 {
		t.Fatalf("snapshot during pending flip drew %v, want nothing", appended)
	}

	// 2. Run the posted flip re-application; until the flipped layout lands, snapshot still draws nothing.
	if len(w.tasks) != 1 {
		t.Fatalf("queued tasks = %d, want 1 flip reapply task", len(w.tasks))
	}
	task := w.tasks[0]
	w.tasks = nil
	task()
	if len(presentedPos) != 2 || presentedPos[1] != 2 {
		t.Fatalf("present positions after flip reapply = %v, want [3 2 (Top)]", presentedPos)
	}
	painterSnapshotCallback(painterW, snapshotH)
	if len(appended) != 0 {
		t.Fatalf("snapshot before flipped layout landed drew %v, want nothing", appended)
	}

	// 3. Flipped layout lands on Top: unplaced clears and snapshot draws the node again.
	draws = 0
	p.placed(popupSurface)
	if p.unplaced || !p.toldSet {
		t.Fatalf("after flipped layout landed: unplaced=%v toldSet=%v, want false, true", p.unplaced, p.toldSet)
	}
	if draws == 0 {
		t.Fatal("landing flipped layout did not queue painter draw to reveal popup")
	}
	painterSnapshotCallback(painterW, snapshotH)
	if len(appended) != 1 || appended[0] != renderNode {
		t.Fatalf("snapshot after flipped layout landed appended %v, want [%d]", appended, renderNode)
	}
}

func TestPendingOverlayNodesAreReleased(t *testing.T) {
	prev := gskRenderNodeUnref
	var unreffed []uintptr
	gskRenderNodeUnref = func(node uintptr) { unreffed = append(unreffed, node) }
	t.Cleanup(func() { gskRenderNodeUnref = prev })

	v1, v2, v3 := &view{}, &view{}, &view{}
	w := &window{pendingOverlays: map[*view]pendingOverlay{
		v1: {node: 0x10, origin: driver.Point{X: 1, Y: 2}},
		v2: {node: 0x20},
		v3: {node: 0x30},
	}}
	w.dropPendingOverlay(v1)
	w.dropPendingOverlay(v1)
	if len(unreffed) != 1 || unreffed[0] != 0x10 {
		t.Fatalf("dropPendingOverlay unreffed %v, want [0x10]", unreffed)
	}
	if node, origin, ok := w.takePendingOverlay(v2); !ok || node != 0x20 || origin != (driver.Point{}) {
		t.Fatalf("takePendingOverlay = (%#x, %v, %v), want (0x20, zero, true)", node, origin, ok)
	}
	if _, ok := w.pendingOverlays[v2]; ok {
		t.Fatal("takePendingOverlay left the node in pendingOverlays")
	}
	if len(unreffed) != 1 {
		t.Fatalf("takePendingOverlay unreffed %v, want ownership transferred", unreffed)
	}
	w.dropPendingOverlays()
	if len(w.pendingOverlays) != 0 || len(unreffed) != 2 || unreffed[1] != 0x30 {
		t.Fatalf("dropPendingOverlays left %d entries and unreffed %v, want [0x10 0x30]", len(w.pendingOverlays), unreffed)
	}
}
