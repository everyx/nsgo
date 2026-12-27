//go:build linux && !android

package linux

import (
	"math"
	"slices"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

var emptyEffects driver.Effects

// painter draws a view's Cairo content (an image) into a context.
type painter struct {
	w  *window
	cr uintptr
}

const (
	operatorClear      = 0
	operatorSource     = 1
	operatorSourceOver = 2
)

// snapshotView draws v into its widget's snapshot, as NSH's NshView
// does: its shadows and background, its gradients and inset shadows, its
// content (Cairo nodes for images, canvases and text), its children
// (clipped to its shape when it clips), its scroll indicator, then its
// border over the content, as UIKit draws layer borders, and its outline.
// Its opacity, filters and mask take all of it, natives included.
func (w *window) snapshotView(v *view, snap uintptr) {
	if w.scrollPerf != nil && w.scrollPerf.target == v && !w.trayWalk && w.backdropStop == nil {
		perf := w.scrollPerf
		start := time.Now()
		perf.inSnap = true
		defer func() {
			perf.inSnap = false
			perf.snapDur += time.Since(start)
		}()
	}
	s := w.styleOf(v)
	k, _ := v.keyframe()
	opacity := s.Opacity * v.layoutOpacity() * k.Opacity
	if s.Hidden || opacity <= 0 {
		return
	}
	if s.BackfaceHidden && v.parent != nil && facingAway(v.placement(0, 0)) {
		return
	}
	s = s.SnapBorders(float64(w.env.PixelRatio))
	size := v.shownFrame().Size
	width, height := float32(size.Width), float32(size.Height)
	if v.drawKeyframe() {
		bindEffects() // gtkSnapshotTransform and gskTransformUnref, bound with the effect callbacks
		gtkSnapshotSave(snap)
		defer gtkSnapshotRestore(snap)
		if t := gskMatrixTransform(0, k.Matrix(size)); t != 0 {
			gtkSnapshotTransform(snap, t)
			gskTransformUnref(t)
		}
	}
	pops := 0
	if opacity < 1 {
		gtkSnapshotPushOpacity(snap, float64(opacity))
		pops++
	}
	// The clip path cuts what the filters draw, as CSS clips after
	// filtering.
	if c := s.ClipPath(); c != nil {
		r, radii := c.Rect(size)
		rr := cornersRect(float32(r.Origin.X), float32(r.Origin.Y), float32(r.Size.Width), float32(r.Size.Height), radii)
		gtkSnapshotPushRoundedClip(snap, &rr)
		pops++
	}
	e := s.Effects
	if e == nil {
		e = &emptyEffects
	}
	// So does the mask.
	if e.Mask != nil {
		gtkSnapshotPushMask(snap, maskAlpha)
		appendGradient(snap, e.Mask, width, height)
		gtkSnapshotPop(snap)
		pops++
	}
	pops += pushFilters(snap, e.Filters)
	sh := newShape(s, width, height)
	sh.scale = w.displayScale()
	filled := s.Background&0xff != 0 || len(e.Gradients) > 0
	shadowed := s.ShadowColor&0xff != 0 && (s.ShadowRadius > 0 || s.ShadowOffset != driver.Point{})
	// A shadow takes the box's shape when the view fills it, else the
	// shape of what it draws.
	contentShadow := shadowed && !filled
	if contentShadow {
		shadow := gskShadow{rgba(s.ShadowColor), float32(s.ShadowOffset.X), float32(s.ShadowOffset.Y),
			float32(s.ShadowRadius) * shadowBlurPerUnit}
		gtkSnapshotPushShadow(snap, &shadow, 1)
		pops++
	}
	// A child that blends mixes with what its parent drew under it: a
	// view with one draws into a snapshot of its own, which each blending
	// child closes into its blend's bottom (snapshotChild).
	cur := snap
	blends := blendingChild(v)
	if blends {
		cur = gtkSnapshotNew()
	}
	if width > 0 && height > 0 {
		if shadowed && filled {
			c := rgba(s.ShadowColor)
			gtkSnapshotAppendOutset(cur, &sh.rect, &c, float32(s.ShadowOffset.X), float32(s.ShadowOffset.Y),
				0, float32(s.ShadowRadius)*shadowBlurPerUnit)
		}
		// The first shadow is on top.
		for _, b := range slices.Backward(e.Shadows) {
			if !b.Inset {
				c := rgba(b.Color)
				gtkSnapshotAppendOutset(cur, &sh.rect, &c, float32(b.Offset.X), float32(b.Offset.Y), float32(b.Spread), float32(b.Blur))
			}
		}
		if len(e.BackdropFilters) > 0 {
			w.snapshotBackdrop(v, cur, &sh, e.BackdropFilters)
		}
		if rim, inset, ok := s.Rim(); ok {
			if !e.BackgroundClipText {
				sh.fillRim(cur, s.Background, inset)
			}
			rimmed := *s
			rimmed.BorderColor = rim
			s = &rimmed
		} else if s.Background&0xff != 0 && !e.BackgroundClipText {
			sh.fill(cur, s.Background)
		}
		if len(e.Gradients) > 0 && !e.BackgroundClipText {
			sh.pushClip(cur)
			for i := len(e.Gradients) - 1; i >= 0; i-- {
				appendGradient(cur, &e.Gradients[i], width, height)
			}
			gtkSnapshotPop(cur)
		}
		w.snapshotInsets(cur, s, &sh, e.Shadows)
	}
	clip := s.Clip || v.kind == driver.KindScroll || v.kind == driver.KindImage || v.kind == driver.KindInput
	if s.Clip || v.kind == driver.KindScroll {
		// What clips its children keeps them inside its border, as CSS clips overflow to the padding box.
		sh.padding = s
	}
	if clip {
		sh.pushClip(cur)
	}
	w.snapshotContent(v, s, cur)
	drawn := false
	if sh := shaders.Load(); sh != nil {
		drawn = sh.snapshotEffect(w, v, cur)
	}
	if !drawn {
		w.beginOverlaySnapshot(v)
		fadeMask := fadingEdgeMask(v)
		if fadeMask != nil && !w.backdropStopped && width > 0 && height > 0 {
			gtkSnapshotPushMask(cur, maskAlpha)
			appendGradient(cur, fadeMask, width, height)
			gtkSnapshotPop(cur)
		} else {
			fadeMask = nil
		}
		var pinnedWidgets []uintptr
		switch {
		case v.scrollContent != 0 && !blends:
			pinnedWidgets = w.snapshotScrollLayerChildren(v, cur, fadeMask != nil)
		case v.plainChildren() && !blends:
			for _, child := range v.children {
				if w.backdropStop != nil && child == w.backdropStop {
					w.backdropStopped = true
					break
				}
				c := child.widget
				if c == 0 {
					continue
				}
				// A view inserted since the last layout has no allocation until the next frame's; a snapshot taken between skips it. A tray icon's views are never allocated and draw where their frames are (walkChild).
				if !w.trayWalk && !child.allocated && child.frame.Size.Width >= 1 && child.frame.Size.Height >= 1 &&
					gtkWidgetGetWidth(c) == 0 && gtkWidgetGetHeight(c) == 0 {
					continue
				}
				if fadeMask != nil && isPinnedSticky(v.sticky, child.id) {
					pinnedWidgets = append(pinnedWidgets, c)
					continue
				}
				w.snapshotChildWidget(v, c, cur)
				if w.backdropStopped {
					break
				}
			}
		default:
			for c := gtkWidgetGetFirstChild(v.widget); c != 0; c = gtkWidgetGetNextSibling(c) {
				if w.backdropStop != nil && c == w.backdropStop.widget {
					w.backdropStopped = true
					break
				}
				if c == v.fxArea {
					continue // drawn only while its effect shows
				}
				// A view inserted since the last layout has no allocation until the next frame's; a snapshot taken between skips it, unless it draws a tray icon.
				if r, ok := lookupWidget(c); ok && r.v != nil && !r.scrollContent {
					if !w.trayWalk && !r.v.allocated &&
						r.v.frame.Size.Width >= 1 && r.v.frame.Size.Height >= 1 &&
						gtkWidgetGetWidth(c) == 0 && gtkWidgetGetHeight(c) == 0 {
						continue
					}
					if fadeMask != nil && isPinnedSticky(v.sticky, r.v.id) {
						pinnedWidgets = append(pinnedWidgets, c)
						continue
					}
				}
				if blends {
					cur = w.snapshotChild(v, c, cur, clip, &sh)
				} else {
					w.snapshotChildWidget(v, c, cur)
				}
				if w.backdropStopped {
					break
				}
			}
		}
		if fadeMask != nil {
			gtkSnapshotPop(cur)
			for _, c := range pinnedWidgets {
				if w.backdropStopped {
					break
				}
				if blends {
					cur = w.snapshotChild(v, c, cur, clip, &sh)
				} else {
					w.snapshotChildWidget(v, c, cur)
				}
			}
		}
	}
	if !w.backdropStopped && v.kind == driver.KindScroll {
		snapshotEdges(v, cur)
		snapshotSpinner(v, cur, time.Now())
		if w.showsBar(v) {
			w.snapshotIndicator(v, cur)
		}
	}
	if clip {
		gtkSnapshotPop(cur)
	}
	if !w.backdropStopped {
		snapshotBorder(cur, &sh, s)
		if o := s.Outline; o.Visible() && width > 0 && height > 0 {
			sh.stroke(cur, -(o.Offset + o.Width/2), o.Width, o.Color, o.Style)
		}
	}
	if blends {
		if node := gtkSnapshotFreeToNode(cur); node != 0 {
			gtkSnapshotAppendNode(snap, node)
			gskRenderNodeUnref(node)
		}
	}
	for range pops {
		gtkSnapshotPop(snap)
	}
}

// gskBlends are GSK's blend modes in driver.BlendMode's order, normal
// first; GSK has no plus-lighter or plus-darker, which stay normal.
var gskBlends = [...]int32{
	driver.BlendMultiply: 1, driver.BlendScreen: 2, driver.BlendOverlay: 3, driver.BlendDarken: 4,
	driver.BlendLighten: 5, driver.BlendColorDodge: 6, driver.BlendColorBurn: 7, driver.BlendHardLight: 8,
	driver.BlendSoftLight: 9, driver.BlendDifference: 10, driver.BlendExclusion: 11, driver.BlendColor: 12,
	driver.BlendHue: 13, driver.BlendSaturation: 14, driver.BlendLuminosity: 15, driver.BlendPlusLighter: 0,
}

// blendOf returns the GSK blend mode child widget c draws with, 0 for
// none.
func (w *window) blendOf(c uintptr) int32 {
	r, ok := lookupWidget(c)
	if !ok || r.v == nil || r.scrollContent {
		return 0
	}
	if b := w.styleOf(r.v).BlendMode; int(b) < len(gskBlends) {
		return gskBlends[b]
	}
	return 0
}

// blendingChild reports whether a direct child of v blends.
func blendingChild(v *view) bool {
	return v.blendingChildren > 0
}

// snapshotScrollLayerChildren draws a KindScroll view that hosts its non-sticky
// direct children inside v.scrollContent: one gtkWidgetSnapshotChild submission
// for the content layer (reusing its cached GskRenderNode on offset-only
// scrolls), followed by any trailing sticky children parented directly to
// v.widget. Tray walks and backdrop passes targeting a descendant walk the
// child list directly so they stop at backdropStop without reusing the cached
// subtree node.
func (w *window) snapshotScrollLayerChildren(v *view, cur uintptr, deferPinned bool) []uintptr {
	if w.trayWalk {
		for _, child := range v.children {
			if child.widget != 0 {
				w.walkChild(v, child, cur)
			}
		}
		return nil
	}
	var pinned []uintptr
	limit := min(v.scrollContentSplit, len(v.children))
	if next := w.backdropPath[v]; next != nil {
		ox, oy := float32(math.Round(float64(v.offset.X))), float32(math.Round(float64(v.offset.Y)))
		gtkSnapshotSave(cur)
		if z := v.zoomScale(); z != 1 {
			m := driver.Translate3D(-float64(ox), -float64(oy), 0).
				Mul(driver.Matrix3D{z, 0, 0, 0, 0, z, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1})
			if t := gskMatrixTransform(0, m); t != 0 {
				gtkSnapshotTransform(cur, t)
				gskTransformUnref(t)
			}
		} else if ox != 0 || oy != 0 {
			gtkSnapshotTranslate(cur, &graphenePoint{-ox, -oy})
		}
		for i := range limit {
			child := v.children[i]
			if child == w.backdropStop {
				w.backdropStopped = true
				break
			}
			if child == next {
				gtkSnapshotSave(cur)
				if t := gskMatrixTransform(0, child.placedMatrix(0, 0)); t != 0 {
					gtkSnapshotTransform(cur, t)
					gskTransformUnref(t)
				}
				w.snapshotView(child, cur)
				gtkSnapshotRestore(cur)
				if w.backdropStopped {
					break
				}
				continue
			}
			c := child.widget
			if c == 0 {
				continue
			}
			if !child.allocated && child.frame.Size.Width >= 1 && child.frame.Size.Height >= 1 &&
				gtkWidgetGetWidth(c) == 0 && gtkWidgetGetHeight(c) == 0 {
				continue
			}
			gtkWidgetSnapshotChild(v.scrollContent, c, cur)
		}
		gtkSnapshotRestore(cur)
		if w.backdropStopped {
			return nil
		}
		for i := limit; i < len(v.children); i++ {
			child := v.children[i]
			if child == w.backdropStop {
				w.backdropStopped = true
				break
			}
			c := child.widget
			if c == 0 || gtkWidgetGetParent(c) != v.widget {
				continue
			}
			if !child.allocated && child.frame.Size.Width >= 1 && child.frame.Size.Height >= 1 &&
				gtkWidgetGetWidth(c) == 0 && gtkWidgetGetHeight(c) == 0 {
				continue
			}
			if deferPinned && isPinnedSticky(v.sticky, child.id) {
				pinned = append(pinned, c)
				continue
			}
			w.snapshotChildWidget(v, c, cur)
			if w.backdropStopped {
				break
			}
		}
		return pinned
	}
	if w.scrollPerf != nil && w.scrollPerf.target == v && w.backdropStop == nil {
		w.scrollPerf.snaps++
	}
	gtkWidgetSnapshotChild(v.widget, v.scrollContent, cur)
	for i := limit; i < len(v.children); i++ {
		child := v.children[i]
		c := child.widget
		if c == 0 || gtkWidgetGetParent(c) != v.widget {
			continue
		}
		if !child.allocated && child.frame.Size.Width >= 1 && child.frame.Size.Height >= 1 &&
			gtkWidgetGetWidth(c) == 0 && gtkWidgetGetHeight(c) == 0 {
			continue
		}
		if deferPinned && isPinnedSticky(v.sticky, child.id) {
			pinned = append(pinned, c)
			continue
		}
		w.snapshotChildWidget(v, c, cur)
	}
	if v.dyingChildren > 0 {
		for c := gtkWidgetGetFirstChild(v.widget); c != 0; c = gtkWidgetGetNextSibling(c) {
			if c == v.scrollContent {
				continue
			}
			if r, ok := lookupWidget(c); ok && r.v != nil && !r.scrollContent && r.v.dying {
				w.snapshotChildWidget(v, c, cur)
			}
		}
	}
	return pinned
}

// snapshotScrollContent draws the children hosted inside v.scrollContent.
// On offset-only scrolls GTK reuses v.scrollContent's cached GskRenderNode and
// does not call this callback.
func (w *window) snapshotScrollContent(v *view, snap uintptr) {
	var perf *scrollPerfObserver
	var start time.Time
	if w.scrollPerf != nil && w.scrollPerf.target == v {
		perf = w.scrollPerf
		if !perf.inSnap {
			start = time.Now()
			defer func() { perf.snapDur += time.Since(start) }()
		}
	}
	if v.dyingChildren == 0 {
		limit := min(v.scrollContentSplit, len(v.children))
		for i := range limit {
			child := v.children[i]
			c := child.widget
			if c == 0 {
				continue
			}
			if !child.allocated && child.frame.Size.Width >= 1 && child.frame.Size.Height >= 1 &&
				gtkWidgetGetWidth(c) == 0 && gtkWidgetGetHeight(c) == 0 {
				continue
			}
			if perf != nil {
				perf.snaps++
				perf.contentSnaps++
			}
			gtkWidgetSnapshotChild(v.scrollContent, c, snap)
		}
		return
	}
	for c := gtkWidgetGetFirstChild(v.scrollContent); c != 0; c = gtkWidgetGetNextSibling(c) {
		if r, ok := lookupWidget(c); ok && r.v != nil && !r.scrollContent && !r.v.allocated &&
			r.v.frame.Size.Width >= 1 && r.v.frame.Size.Height >= 1 &&
			gtkWidgetGetWidth(c) == 0 && gtkWidgetGetHeight(c) == 0 {
			continue
		}
		if perf != nil {
			perf.snaps++
			perf.contentSnaps++
		}
		gtkWidgetSnapshotChild(v.scrollContent, c, snap)
	}
}

// snapshotChild draws child widget c of v into cur, its content clip
// pushed when clip; a child that blends closes cur, what v drew so far,
// into its blend's bottom and goes on in a new snapshot it returns.
func (w *window) snapshotChild(v *view, c, cur uintptr, clip bool, sh *shape) uintptr {
	mode := w.blendOf(c)
	if mode == 0 {
		w.snapshotChildWidget(v, c, cur)
		return cur
	}
	if clip {
		gtkSnapshotPop(cur)
	}
	below := gtkSnapshotFreeToNode(cur)
	cur = gtkSnapshotNew()
	gtkSnapshotPushBlend(cur, mode)
	if below != 0 {
		gtkSnapshotAppendNode(cur, below)
		gskRenderNodeUnref(below)
	}
	gtkSnapshotPop(cur)
	if clip {
		sh.pushClip(cur)
	}
	w.snapshotChildWidget(v, c, cur)
	if clip {
		gtkSnapshotPop(cur)
	}
	gtkSnapshotPop(cur)
	if clip {
		sh.pushClip(cur)
	}
	return cur
}

// snapshotChildWidget snapshots child widget c of v into snap: walking directly into the next ancestor on backdropPath without touching GTK's cached render nodes, walking every view of a tray icon's tree (walkChild), and delegating other children to GTK.
func (w *window) snapshotChildWidget(v *view, c, snap uintptr) {
	// An overlay shown past the window is its popup's to draw.
	if w.captureOverlay(v, c, snap) {
		return
	}
	if w.trayWalk {
		if r, ok := lookupWidget(c); ok && r.v != nil {
			w.walkChild(v, r.v, snap)
		}
		return
	}
	if next := w.backdropPath[v]; next != nil && next.widget == c {
		ox, oy := float32(math.Round(float64(v.offset.X))), float32(math.Round(float64(v.offset.Y)))
		gtkSnapshotSave(snap)
		if t := gskMatrixTransform(0, next.placedMatrix(ox, oy)); t != 0 {
			gtkSnapshotTransform(snap, t)
			gskTransformUnref(t)
		}
		w.snapshotView(next, snap)
		gtkSnapshotRestore(snap)
		return
	}
	if c == v.entry || c == v.hint {
		spaceEditorAsText(v)
		if pangoFontMapReloadFont != nil {
			w.snapshotEditor(v.widget, c, snap)
			return
		}
	}
	if w.scrollPerf != nil && w.scrollPerf.target == v && w.backdropStop == nil {
		w.scrollPerf.snaps++
	}
	gtkWidgetSnapshotChild(v.widget, c, snap)
}

// snapshotInsets draws the inset shadows inside the padding box, the
// first on top.
func (w *window) snapshotInsets(snap uintptr, s *driver.ViewStyle, sh *shape, shadows []driver.BoxShadow) {
	inset := false
	for _, b := range shadows {
		inset = inset || b.Inset
	}
	if !inset {
		return
	}
	widths := s.Borders
	if widths == (driver.Edges{}) {
		widths = driver.All(s.BorderWidth)
	}
	inner := driver.InnerRadii(sh.radii, widths)
	padding := gskRoundedRect{bounds: grapheneRect{float32(widths.Left), float32(widths.Top),
		sh.w - float32(widths.Left+widths.Right), sh.h - float32(widths.Top+widths.Bottom)}}
	for i, r := range inner {
		padding.corner[i] = grapheneSize{float32(r[0]), float32(r[1])}
	}
	for _, b := range slices.Backward(shadows) {
		if b.Inset {
			c := rgba(b.Color)
			gtkSnapshotAppendInset(snap, &padding, &c, float32(b.Offset.X), float32(b.Offset.Y), float32(b.Spread), float32(b.Blur))
		}
	}
}

// snapshotContent draws what v shows inside its box with Cairo, as the
// backend's images, canvases and Pango text are drawn.
func (w *window) snapshotContent(v *view, s *driver.ViewStyle, snap uintptr) {
	size := v.shownFrame().Size
	width, height := float64(size.Width), float64(size.Height)
	switch {
	case width <= 0 || height <= 0:
	case v.kind == driver.KindImage && (v.source.pic != nil || v.placeholder.pic != nil):
		if snapImg, ok := linuxImageSnapshot.Get(); ok {
			snapImg(w, v, s.TintColor, snap, width, height)
		}
	case v.kind == driver.KindCanvas && v.drawing != nil:
		if ch := canvases.Load(); ch != nil {
			ch.snapshotCanvas(w, v, snap, width, height)
		}
	}
	if l, ok := v.text.(*textLayout); ok && l != nil && l.text != "" {
		// Glyphs and decoration lines may paint past their view's box.
		a := v.animated
		tinted := a != nil && a.Has(driver.PropTextColor)
		var tint *driver.Color
		if tinted {
			tint = &a.TextColor
		}
		if e := s.Effects; e != nil && e.BackgroundClipText {
			l.snapshotClippedBackground(snap, v.content.Origin.X, v.content.Origin.Y, float32(size.Width), float32(size.Height), s.Background, e.Gradients)
		}
		l.snapshotBackgrounds(snap, v.content.Origin.X, v.content.Origin.Y, tint)
		snapshotSelection(w, v, l, snap, v.content.Origin.X, v.content.Origin.Y)
		if sh := l.shadow; sh.Color != 0 {
			s := gskShadow{rgba(sh.Color), float32(sh.Offset.X), float32(sh.Offset.Y), float32(sh.Radius) * shadowBlurPerUnit}
			gtkSnapshotPushShadow(snap, &s, 1)
		}
		if tinted {
			// Recolor the cached text render node on the GPU via a color matrix
			// rather than rasterizing into a Cairo surface every animation frame.
			c := rgba(a.TextColor)
			var buf [24]float32
			off := int((16 - uintptr(unsafe.Pointer(&buf[0]))%16) % 16 / 4)
			mat := buf[off : off+16]
			vec := buf[off+16 : off+20]
			mat[15] = c.a
			vec[0], vec[1], vec[2] = c.r, c.g, c.b
			gtkSnapshotPushColorMatrix(snap, unsafe.Pointer(&mat[0]), unsafe.Pointer(&vec[0]))
			l.snapshot(snap, v.content.Origin.X, v.content.Origin.Y, w.displayScale())
			gtkSnapshotPop(snap)
		} else {
			l.snapshot(snap, v.content.Origin.X, v.content.Origin.Y, w.displayScale())
		}
		if l.shadow.Color != 0 {
			gtkSnapshotPop(snap)
		}
	}
}

// fillRounded paints c inside r's corners.
func fillRounded(snap uintptr, r *gskRoundedRect, c driver.Color) {
	color := rgba(c)
	if r.corner[0].w > 0 || r.corner[1].w > 0 || r.corner[2].w > 0 || r.corner[3].w > 0 {
		gtkSnapshotPushRoundedClip(snap, r)
		gtkSnapshotAppendColor(snap, &color, &r.bounds)
		gtkSnapshotPop(snap)
		return
	}
	gtkSnapshotAppendColor(snap, &color, &r.bounds)
}

// snapshotBorder draws the border inside the box, with a width and color
// per side when ViewStyle.Borders sets them; GSK meets the sides on the
// diagonals, as CSS does. Dashes, dots and continuous corners are paths:
// a stroke around the box where the sides are the same, else each side cut
// to its part.
func snapshotBorder(snap uintptr, sh *shape, s *driver.ViewStyle) {
	if sh.w <= 0 || sh.h <= 0 {
		return
	}
	b, c := s.BorderWidths(), driver.AllColors(s.BorderColor)
	if s.Borders != (driver.Edges{}) {
		c = s.BorderColors
	}
	width := func(points driver.Points, col driver.Color) float32 {
		if points <= 0 || col&0xff == 0 {
			return 0
		}
		return float32(points)
	}
	widths := [4]float32{width(b.Top, c.Top), width(b.Right, c.Right), width(b.Bottom, c.Bottom), width(b.Left, c.Left)}
	if widths == ([4]float32{}) {
		return
	}
	dashed := s.BorderStyle.Dashed()
	switch {
	case !dashed && !sh.continuous:
		colors := [4]gdkRGBA{rgba(c.Top), rgba(c.Right), rgba(c.Bottom), rgba(c.Left)}
		gtkSnapshotAppendBorder(snap, &sh.rect, &widths, &colors)
	case b == driver.All(b.Top) && c == driver.AllColors(c.Top):
		sh.stroke(snap, b.Top/2, b.Top, c.Top, s.BorderStyle)
	case dashed:
		size := driver.Size{Width: driver.Points(sh.w), Height: driver.Points(sh.h)}
		for i, side := range s.DashedSides(size) {
			if side.Line != nil {
				sh.paintSide(snap, i, b, side.Part, side.Line, strokeOf(side.Width, s.BorderStyle), side.Color)
			}
		}
	default:
		ring := s.BorderRing(driver.Size{Width: driver.Points(sh.w), Height: driver.Points(sh.h)})
		colors := [4]driver.Color{c.Top, c.Right, c.Bottom, c.Left}
		for i, part := range driver.BorderParts(float64(sh.w), float64(sh.h), b) {
			if widths[i] > 0 {
				sh.paintSide(snap, i, b, part, ring, maskStroke{}, colors[i])
			}
		}
	}
}

// snapshotIndicator draws v's overlay scroll indicator at its current opacity.
func (w *window) snapshotIndicator(v *view, snap uintptr) {
	thumb, _, ok := v.bar().Indicator()
	if !ok || v.barAlpha <= 0 {
		return
	}
	r := roundedRect(float32(thumb.Origin.X), float32(thumb.Origin.Y), float32(thumb.Size.Width), float32(thumb.Size.Height),
		min(float32(thumb.Size.Width), float32(thumb.Size.Height))/2)
	fillRounded(snap, &r, scrollIndicatorColor(w.shownDark(), v.barAlpha))
}

// scrollIndicatorColor is the overlay indicator's color at opacity alpha.
func scrollIndicatorColor(dark bool, alpha float32) driver.Color {
	if dark {
		return driver.RGBA(0xffffff, 0.55*alpha)
	}
	return driver.RGBA(0x000000, 0.45*alpha)
}

// paint draws the surface as GTK shows it, natives included, into cr:
// the window's pixels without reading the screen back. It reports whether
// GTK had a render node to draw; false means the surface's cached snapshot
// was invalidated (for example by gtk_gl_area_queue_render) and GTK has
// not painted the next frame yet.
func (w *window) paint(cr uintptr) bool {
	width, height := gtkWidgetGetWidth(w.surface), gtkWidgetGetHeight(w.surface)
	paintable := gtkWidgetPaintableNew(w.surface)
	snap := gtkSnapshotNew()
	gdkPaintableSnapshot(paintable, snap, float64(width), float64(height))
	node := gtkSnapshotFreeToNode(snap)
	if node != 0 {
		gskRenderNodeDraw(node, cr)
		gskRenderNodeUnref(node)
	}
	gObjectUnref(paintable)
	return node != 0
}

// rect is a rectangle in points.
type rect struct {
	x, y, w, h, r float64
}

// roundRect adds a rounded rectangle to the current path, from its top
// edge clockwise as the web's roundRect goes, so a canvas's dashes start
// where they do on the other targets.
func roundRect(cr uintptr, r rect) {
	if r.w <= 0 || r.h <= 0 {
		return
	}
	radius := math.Min(math.Min(r.r, r.w/2), r.h/2)
	if radius <= 0 {
		cairoRectangle(cr, r.x, r.y, r.w, r.h)
		return
	}
	x, y, w, h := r.x, r.y, r.w, r.h
	cairoMoveTo(cr, x+radius, y)
	cairoArc(cr, x+w-radius, y+radius, radius, -math.Pi/2, 0)
	cairoArc(cr, x+w-radius, y+h-radius, radius, 0, math.Pi/2)
	cairoArc(cr, x+radius, y+h-radius, radius, math.Pi/2, math.Pi)
	cairoArc(cr, x+radius, y+radius, radius, math.Pi, 3*math.Pi/2)
	cairoClosePath(cr)
}

// setColor sets c as Cairo's source.
func setColor(cr uintptr, c driver.Color) {
	r, g, b, a := c.Components()
	cairoSetSourceRGBA(cr, r, g, b, a)
}
