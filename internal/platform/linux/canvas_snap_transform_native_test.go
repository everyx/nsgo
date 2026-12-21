//go:build linux && !android

package linux

import (
	"fmt"
	"image"
	"math"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestCanvasAncestorTransformResnapshots animates a parent's fractional
// transform back to zero under a still canvas and checks its lines land on
// device pixels again, rather than keeping the snap translation cached during
// the transform.
func TestCanvasAncestorTransformResnapshots(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	const (
		winW, winH       = 240, 160
		parentX, parentY = 20, 20
		canvasW, canvasH = 120, 60
	)
	title := "nsgo-native-" + t.Name()
	var setTx func(core.Points)
	app := func(cx *core.Scope) core.Node {
		tx := core.NewSignal(cx, core.Points(0.37))
		setTx = func(v core.Points) { cx.Post(func() { tx.Set(v) }) }
		cx.Effect(func() { cx.SetTitle(fmt.Sprintf("%s|%.2f", title, tx.Get())) })
		return core.View{
			Style: core.Style{Width: core.Pt(winW), Height: core.Pt(winH), Background: core.RGB(0xffffff)},
			Children: []core.Node{
				core.View{
					StyleFunc: func() core.Style {
						return core.Style{
							Position: core.Absolute, Left: core.Pt(parentX), Top: core.Pt(parentY),
							Width: core.Pt(canvasW), Height: core.Pt(canvasH),
							Transform: core.Transform{TranslateX: tx.Get()},
						}
					},
					Children: []core.Node{core.Canvas{
						TestID: "lines",
						Style:  core.Style{Width: core.Pt(canvasW), Height: core.Pt(canvasH)},
						Draw: func(d *core.Drawing, size core.Size) {
							d.SetFillColor(core.RGB(0xffffff)).FillRect(0, 0, float32(size.Width), float32(size.Height))
							d.SetFillColor(core.RGB(0x000000))
							for x := core.Points(0); x < canvasW; x += 4 {
								d.FillRect(float32(x), 0, 1, float32(size.Height))
							}
						},
					}},
				},
			},
		}
	}
	w := startTestWindow(t, app, Options{Title: title, Width: winW, Height: winH})
	waitForTitle(t, w, title+"|0.37")
	var scale int
	w.onLoop(t, func() { scale = int(max(gtkWidgetGetScaleFactor(w.surface), 1)) })
	// At the fractional translation the snapped canvas has a pure black line
	// at parentX and white next to it.
	crisp := func(p pixels) bool {
		x, y := parentX*scale, (parentY+canvasH/2)*scale
		line := p.at(x, y)
		next := p.at(x+scale, y)
		return line[0] < 16 && line[1] < 16 && line[2] < 16 && next[0] > 240 && next[1] > 240 && next[2] > 240
	}
	waitPixels(t, w, "sharp canvas lines at the fractional translation", crisp)

	setTx(0)
	waitForTitle(t, w, title+"|0.00")
	waitPixels(t, w, "sharp canvas lines after the ancestor transform returned to zero", crisp)
}

// TestCanvasTransformChangeResnapshotsAtScales models GTK's cached child
// snapshot: a canvas snapshot keeps the device-pixel translation computed at
// the fractional transform until the invalidated canvas redraws it. After the
// parent transform returns to zero, the canvas must draw again and match a
// canvas that was never transformed, at integer and fractional scales.
func TestCanvasTransformChangeResnapshotsAtScales(t *testing.T) {
	if err := openLibs(); err != nil {
		t.Skip(err)
	}
	prevDraw, prevParent, prevMapped := gtkWidgetQueueDraw, gtkWidgetGetParent, gtkWidgetGetMapped
	prevNative, prevCompute, prevSurface := gtkWidgetGetNative, gtkWidgetComputePoint, gtkNativeGetSurfaceTransform
	var draws []uintptr
	gtkWidgetQueueDraw = func(widget uintptr) { draws = append(draws, widget) }
	gtkWidgetGetParent = func(uintptr) uintptr { return 0 }
	gtkWidgetGetMapped = func(uintptr) int32 { return 1 }
	gtkWidgetGetNative = func(uintptr) uintptr { return 0 }
	gtkWidgetComputePoint = func(uintptr, uintptr, *graphenePoint, *graphenePoint) int32 { return 0 }
	gtkNativeGetSurfaceTransform = func(uintptr, *float64, *float64) {}
	t.Cleanup(func() {
		gtkWidgetQueueDraw, gtkWidgetGetParent, gtkWidgetGetMapped = prevDraw, prevParent, prevMapped
		gtkWidgetGetNative, gtkWidgetComputePoint, gtkNativeGetSurfaceTransform = prevNative, prevCompute, prevSurface
	})

	const (
		sceneW, sceneH   = 180.0, 100.0
		parentX, parentY = 20.0, 20.0
		canvasW, canvasH = 120.0, 60.0
	)
	type scene struct {
		w              *window
		parent, canvas *view
	}
	setup := func(ratio float64, tx float32) *scene {
		w := &window{animator: driver.NewAnimator(nil), env: driver.Environment{PixelRatio: float32(ratio)}}
		style := &driver.ViewStyle{Opacity: 1}
		root := &view{id: 1, kind: driver.KindView, widget: 101, style: style,
			frame: driver.Bounds{Size: driver.Size{Width: driver.Points(sceneW), Height: driver.Points(sceneH)}}}
		transform := *style
		transform.Transform.TranslateX = driver.Points(tx)
		parent := &view{id: 2, kind: driver.KindView, widget: 102, parent: root, style: &transform,
			frame: driver.Bounds{Origin: driver.Point{X: driver.Points(parentX), Y: driver.Points(parentY)}, Size: driver.Size{Width: driver.Points(canvasW), Height: driver.Points(canvasH)}}}
		canvasStyle := &driver.ViewStyle{Opacity: 1}
		canvas := &view{id: 3, kind: driver.KindCanvas, widget: 103, parent: parent, style: canvasStyle,
			frame: driver.Bounds{Size: driver.Size{Width: driver.Points(canvasW), Height: driver.Points(canvasH)}}}
		root.children, parent.children = []*view{parent}, []*view{canvas}
		w.views = []*view{nil, root, parent, canvas}
		d := driver.NewDrawing(nil)
		d.SetFillColor(driver.RGB(0xffffff)).FillRect(0, 0, canvasW, canvasH)
		d.SetFillColor(driver.RGB(0x000000))
		for x := 0.0; x < canvasW; x += 4 {
			d.FillRect(float32(x), 0, 1, canvasH)
		}
		w.setCanvas(canvas, d)
		canvas.canvas.whole = false
		return &scene{w: w, parent: parent, canvas: canvas}
	}
	release := func(s *scene) {
		s.canvas.canvas.raster.release()
		s.w.releaseRasterCache()
		s.w.releaseTextContexts()
	}
	snapshot := func(s *scene) uintptr {
		snap := gtkSnapshotNew()
		s.w.snapshotCanvas(s.canvas, snap, canvasW, canvasH)
		return gtkSnapshotFreeToNode(snap)
	}
	render := func(ratio, tx float64, canvasNode uintptr) *image.RGBA {
		snap := gtkSnapshotNew()
		bg := rgba(driver.RGB(0xffffff))
		gtkSnapshotAppendColor(snap, &bg, &grapheneRect{0, 0, sceneW, sceneH})
		gtkSnapshotSave(snap)
		gtkSnapshotTranslate(snap, &graphenePoint{float32(parentX + tx), float32(parentY)})
		gtkSnapshotAppendNode(snap, canvasNode)
		gtkSnapshotRestore(snap)
		node := gtkSnapshotFreeToNode(snap)
		defer gskRenderNodeUnref(node)
		return renderNodeCairo(node, ratio, int(math.Ceil(sceneW*ratio)), int(math.Ceil(sceneH*ratio)))
	}
	diff := func(a, b *image.RGBA) int {
		n := 0
		for i := range a.Pix {
			if d := pixelDiff(a.Pix[i], b.Pix[i]); d > 2 {
				n++
			}
		}
		return n
	}

	for _, tc := range []struct {
		name  string
		ratio float64
	}{
		{"1x", 1},
		{"1.3333x", 160.0 / 120.0},
		{"1.5x", 1.5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ref := setup(tc.ratio, 0)
			defer release(ref)
			refNode := snapshot(ref)
			want := render(tc.ratio, 0, refNode)
			gskRenderNodeUnref(refNode)

			animated := setup(tc.ratio, 0.37)
			defer release(animated)
			node := snapshot(animated)
			draws = nil
			old := animated.parent.style
			next := *old
			next.Transform.TranslateX = 0
			animated.parent.style = &next
			inv, _ := classifyStyleInvalidation(old, &next, false, false)
			animated.w.invalidate(animated.parent, inv)
			if slices.Contains(draws, 103) {
				// GTK would snapshot the canvas widget again once it drew.
				gskRenderNodeUnref(node)
				node = snapshot(animated)
			}
			got := render(tc.ratio, 0, node)
			gskRenderNodeUnref(node)
			if n := diff(want, got); n > 0 {
				t.Fatalf("canvas after transform settle differs from a never-transformed one in %d bytes; cached snap translation was not refreshed", n)
			}
		})
	}
}

func pixelDiff(a, b byte) byte {
	if a > b {
		return a - b
	}
	return b - a
}
