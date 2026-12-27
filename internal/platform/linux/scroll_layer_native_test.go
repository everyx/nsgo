//go:build linux && !android

package linux

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

func findViewByTestID(w *window, id string) *view {
	for _, v := range w.views {
		if v != nil && !v.deleted && v.viewProps().TestID == id {
			return v
		}
	}
	return nil
}

func waitScrollMounted(tb testing.TB, w *window, scrollID string, wantRows int, grouped bool) *view {
	tb.Helper()
	var sv *view
	deadline := time.Now().Add(15 * time.Second)
	for {
		var ready bool
		w.onLoop(tb, func() {
			sv = findViewByTestID(w, scrollID)
			if sv == nil || sv.frame.Size.Width <= 0 || sv.frame.Size.Height <= 0 {
				return
			}
			var rows []*view
			if grouped {
				if len(sv.children) == 1 {
					rows = sv.children[0].children
				}
			} else {
				rows = sv.children
			}
			if len(rows) < wantRows {
				return
			}
			for i := range wantRows {
				if rows[i].widget == 0 || !rows[i].allocated {
					return
				}
			}
			ready = true
		})
		if ready {
			return sv
		}
		if time.Now().After(deadline) {
			tb.Fatalf("scroll %q never finished mounting %d rows (grouped=%v)", scrollID, wantRows, grouped)
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func waitScrollSnapshot(tb testing.TB, w *window, obs *scrollPerfObserver, prevSnaps int) {
	tb.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var done bool
		w.onLoop(tb, func() {
			done = obs.snaps > prevSnaps
		})
		if done {
			return
		}
		if time.Now().After(deadline) {
			tb.Fatalf("timed out waiting for scroll snapshot (snaps=%d, prev=%d)", obs.snaps, prevSnaps)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

type scrollStepStats struct {
	allocs        int
	snaps         int
	contentAllocs int
	contentSnaps  int
	combinedUs    float64
}

func runScrollFixture(tb testing.TB, rowCount int, grouped bool) (mountDur time.Duration, stepMedian scrollStepStats, updateStats scrollStepStats) {
	tb.Helper()
	title := fmt.Sprintf("nsgo-scroll-%d-%v", rowCount, grouped)
	var flipRow0 func()
	mountStart := time.Now()
	app := func(cx *core.Scope) core.Node {
		offset := core.NewSignal(cx, driver.Points(0))
		flip := core.NewSignal(cx, false)
		flipRow0 = func() { cx.Post(func() { flip.Update(func(v bool) bool { return !v }) }) }
		cx.Effect(func() {
			cx.SetTitle(fmt.Sprintf("%s|%v|%v", title, offset.Get(), flip.Get()))
		})
		rows := make([]core.Node, rowCount)
		for i := range rowCount {
			if i == 0 {
				rows[i] = core.View{
					TestID: "row-0",
					StyleFunc: func() core.Style {
						bg := driver.RGB(0xff0000)
						if flip.Get() {
							bg = driver.RGB(0x00ff00)
						}
						return core.Style{
							Width:      driver.Pt(320),
							Height:     driver.Pt(24),
							FlexShrink: core.NoShrink,
							Background: bg,
						}
					},
				}
				continue
			}
			bg := driver.RGB(0xff0000)
			if i%2 == 1 {
				bg = driver.RGB(0x0000ff)
			}
			rows[i] = core.View{
				Style: core.Style{
					Width:      driver.Pt(320),
					Height:     driver.Pt(24),
					FlexShrink: core.NoShrink,
					Background: bg,
				},
			}
		}
		children := rows
		if grouped {
			children = []core.Node{
				core.View{
					TestID:   "group",
					Style:    core.Style{Width: driver.Pt(320), FlexShrink: core.NoShrink},
					Children: rows,
				},
			}
		}
		return core.View{
			Style: core.Style{
				Width:      driver.Pt(360),
				Height:     driver.Pt(280),
				Background: driver.RGB(0xffffff),
			},
			Children: []core.Node{
				core.Scroll{
					TestID:        "scroll",
					HideIndicator: true,
					OnScroll:      func(e core.ScrollEvent) { offset.Set(e.Offset.Y) },
					Style:         core.Style{Width: driver.Pt(320), Height: driver.Pt(240)},
					Children:      children,
				},
			},
		}
	}
	w, closeWin := openTestWindow(tb, app, Options{Title: title, Width: 360, Height: 280})
	defer closeWin()
	sv := waitScrollMounted(tb, w, "scroll", rowCount, grouped)
	waitPixels(tb, w, "row 0 red and row 1 blue before scrolling", func(p pixels) bool {
		r0, r1 := p.at(24, 12), p.at(24, 36)
		return r0[2] == 0xff && r0[0] == 0 && r1[0] == 0xff && r1[2] == 0
	})
	mountDur = time.Since(mountStart)

	obs := &scrollPerfObserver{target: sv}
	w.onLoop(tb, func() { w.scrollPerf = obs })
	defer w.onLoop(tb, func() { w.scrollPerf = nil })

	// 16 steps of +12pt, discarding the first 3 warmup steps (same protocol as #4335).
	const steps = 16
	const warmup = 3
	var samples []scrollStepStats
	var expectedY driver.Points
	for step := range steps {
		var prevSnaps int
		w.onLoop(tb, func() {
			obs.allocs, obs.snaps, obs.contentAllocs, obs.contentSnaps = 0, 0, 0, 0
			obs.allocDur, obs.snapDur = 0, 0
			prevSnaps = obs.snaps
			w.wheel(driver.Point{X: 24, Y: 24}, 0, 12, false)
		})
		waitScrollSnapshot(tb, w, obs, prevSnaps)
		expectedY += 12
		var gotY driver.Points
		var st scrollStepStats
		w.onLoop(tb, func() {
			gotY = sv.offset.Y
			st = scrollStepStats{
				allocs:        obs.allocs,
				snaps:         obs.snaps,
				contentAllocs: obs.contentAllocs,
				contentSnaps:  obs.contentSnaps,
				combinedUs:    float64(obs.allocDur+obs.snapDur) / float64(time.Microsecond),
			}
		})
		if gotY != expectedY {
			tb.Fatalf("step %d: offset.Y = %v, want %v", step, gotY, expectedY)
		}
		if step >= warmup {
			samples = append(samples, st)
		}
	}
	slices.SortFunc(samples, func(a, b scrollStepStats) int {
		switch {
		case a.combinedUs < b.combinedUs:
			return -1
		case a.combinedUs > b.combinedUs:
			return 1
		default:
			return 0
		}
	})
	stepMedian = samples[len(samples)/2]

	// Verify pixels shifted by 16*12 = 192pt (row 8 at top: even index -> red, row 9 below -> blue).
	waitPixels(tb, w, "scrolled rows at offset 192 (row 8 red, row 9 blue)", func(p pixels) bool {
		r8, r9 := p.at(24, 12), p.at(24, 36)
		return r8[2] == 0xff && r8[0] == 0 && r9[0] == 0xff && r9[2] == 0
	})

	// Scroll back to 0 and perform an actual content update on row 0.
	w.onLoop(tb, func() {
		w.scrollTo(sv, driver.Point{})
	})
	waitPixels(tb, w, "row 0 red after scrolling back to 0", func(p pixels) bool {
		r0 := p.at(24, 12)
		return r0[2] == 0xff && r0[1] == 0 && r0[0] == 0
	})
	w.onLoop(tb, func() {
		obs.allocs, obs.snaps, obs.contentAllocs, obs.contentSnaps = 0, 0, 0, 0
		obs.allocDur, obs.snapDur = 0, 0
	})
	flipRow0()
	waitPixels(tb, w, "row 0 green after content update", func(p pixels) bool {
		r0 := p.at(24, 12)
		return r0[1] == 0xff && r0[2] == 0 && r0[0] == 0
	})
	w.onLoop(tb, func() {
		updateStats = scrollStepStats{
			allocs:        obs.allocs,
			snaps:         obs.snaps,
			contentAllocs: obs.contentAllocs,
			contentSnaps:  obs.contentSnaps,
			combinedUs:    float64(obs.allocDur+obs.snapDur) / float64(time.Microsecond),
		}
	})
	return mountDur, stepMedian, updateStats
}

// TestScrollStaticDirectChildrenBoundedWork verifies #4335: scrolling a static
// core.Scroll with 32, 256 or 1024 direct children performs O(1) GTK child
// placements and snapshot submissions (1 scrollContent allocation, 1 snapshot,
// 0 inner child allocations or snapshots) on every offset-only step, while
// rendering exact pixels and still repainting on content updates.
func TestScrollStaticDirectChildrenBoundedWork(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	for _, n := range []int{32, 256, 1024} {
		t.Run(fmt.Sprintf("direct_%d", n), func(t *testing.T) {
			mountDur, step, upd := runScrollFixture(t, n, false)
			t.Logf("rows=%d mount=%v offset_step={allocs:%d snaps:%d contentAllocs:%d contentSnaps:%d %.1fus} content_update={allocs:%d snaps:%d %.1fus}",
				n, mountDur.Round(time.Millisecond), step.allocs, step.snaps, step.contentAllocs, step.contentSnaps, step.combinedUs,
				upd.allocs, upd.snaps, upd.combinedUs)
			if step.allocs != 1 || step.snaps != 1 || step.contentAllocs != 0 || step.contentSnaps != 0 {
				t.Fatalf("rows=%d offset-only step = %+v, want allocs=1 snaps=1 contentAllocs=0 contentSnaps=0", n, step)
			}
		})
	}
}

// BenchmarkScrollDirectChildrenNative benchmarks mounting, offset-only scroll
// translation (direct children vs grouped control), and content updates across
// 32, 256 and 1024 rows (#4335).
func BenchmarkScrollDirectChildrenNative(b *testing.B) {
	if testing.Short() {
		b.Skip("opens a window")
	}
	for _, n := range []int{32, 256, 1024} {
		for _, grouped := range []bool{false, true} {
			mode := "direct"
			if grouped {
				mode = "grouped"
			}
			b.Run(fmt.Sprintf("%s_%d", mode, n), func(b *testing.B) {
				var lastMount time.Duration
				var lastStep, lastUpd scrollStepStats
				b.ResetTimer()
				for range b.N {
					lastMount, lastStep, lastUpd = runScrollFixture(b, n, grouped)
				}
				b.StopTimer()
				b.ReportMetric(float64(lastMount.Microseconds()), "mount_us")
				b.ReportMetric(float64(lastStep.allocs), "offset_allocs/step")
				b.ReportMetric(float64(lastStep.snaps), "offset_snaps/step")
				b.ReportMetric(lastStep.combinedUs, "offset_cb_us/step")
				b.ReportMetric(float64(lastUpd.snaps), "update_snaps/step")
				b.ReportMetric(lastUpd.combinedUs, "update_cb_us/step")
			})
		}
	}
}

// TestScrollContentLayerInteractionAndMutationsNative verifies pointer hits,
// hover, GTK native-only picking, and dynamic child add/remove/reorder/resize
// inside a core.Scroll backed by scrollContent (#4335).
func TestScrollContentLayerInteractionAndMutationsNative(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	title := "nsgo-scroll-interact"
	type rowItem struct {
		id     int
		height driver.Points
		color  driver.Color
	}
	initial := make([]rowItem, 40)
	for i := range initial {
		c := driver.RGB(0xcc3333)
		if i%2 == 1 {
			c = driver.RGB(0x3333cc)
		}
		initial[i] = rowItem{id: i, height: 24, color: c}
	}
	var setRows func([]rowItem)
	app := func(cx *core.Scope) core.Node {
		rows := core.NewSignalFunc(cx, initial, slices.Equal)
		pressed := core.NewSignal(cx, -1)
		hovered := core.NewSignal(cx, -1)
		setRows = func(next []rowItem) { cx.Post(func() { rows.Set(next) }) }
		cx.Effect(func() {
			cx.SetTitle(fmt.Sprintf("%s|%d|%d|%d", title, pressed.Get(), hovered.Get(), len(rows.Get())))
		})
		return core.View{
			Style: core.Style{Width: driver.Pt(320), Height: driver.Pt(240), Background: driver.RGB(0xffffff)},
			Children: []core.Node{
				core.Scroll{
					TestID:        "scroll",
					HideIndicator: true,
					Style:         core.Style{Width: driver.Pt(320), Height: driver.Pt(240)},
					Children: []core.Node{
						core.Each(rows.Get, func(r rowItem) int { return r.id }, func(_ *core.Scope, item func() rowItem, _ func() int) core.Node {
							id := item().id
							return core.View{
								TestID: fmt.Sprintf("row-%d", id),
								OnPress: func(core.PressEvent) {
									pressed.Set(id)
								},
								OnMouseEnter: func(core.MouseEvent) {
									hovered.Set(id)
								},
								StyleFunc: func() core.Style {
									it := item()
									return core.Style{
										Width:      driver.Pt(320),
										Height:     driver.Pt(it.height),
										FlexShrink: core.NoShrink,
										Background: it.color,
									}
								},
							}
						}),
					},
				},
			},
		}
	}
	w := startTestWindow(t, app, Options{Title: title, Width: 320, Height: 240})
	waitForTitle(t, w, title+"|-1|-1|40")
	sv := waitScrollMounted(t, w, "scroll", 40, false)

	// Scroll down 20 rows (480pt) so row-20 sits at y=0..24.
	w.onLoop(t, func() {
		if sv.scrollContent == 0 {
			t.Fatal("scrollContent not created for plain Scroll")
		}
		w.scrollTo(sv, driver.Point{Y: 480})
	})
	waitPixels(t, w, "row-20 red at top after scrolling 480pt", func(p pixels) bool {
		px := p.at(20, 12)
		return px[2] == 0xcc && px[1] == 0x33 && px[0] == 0x33
	})

	// Pointer press, hover, and surface hit-testing at (20, 12) must hit row-20
	// while GTK's widget picking skips plain non-native scroll rows.
	w.onLoop(t, func() {
		row20 := findViewByTestID(w, "row-20")
		if row20 == nil {
			t.Fatal("row-20 missing")
		}
		if hit := viewAt(w.view(w.root), driver.Point{X: 20, Y: 12}, func(*view) bool { return true }); hit != row20 {
			t.Fatalf("viewAt(20, 12) = %v, want row-20", hit)
		}
		if picked := gtkWidgetPick(w.surface, 20, 12, gtkPickDefault); picked != w.surface {
			t.Fatalf("gtkWidgetPick(20, 12) = %#x, want surface %#x (scrollContent=%#x)", picked, w.surface, sv.scrollContent)
		}
		w.movePointer(driver.Point{X: 20, Y: 12}, 0)
		w.press(driver.Point{X: 20, Y: 12})
	})
	waitForTitle(t, w, title+"|20|20|40")

	// Dynamic add (prepend green row 100), remove row 1, resize row 100 to 48pt, and reorder.
	mutated := append([]rowItem{{id: 100, height: 48, color: driver.RGB(0x22aa22)}}, initial...)
	mutated = slices.Delete(mutated, 2, 3) // remove id=1
	mutated[1], mutated[2] = mutated[2], mutated[1]
	setRows(mutated)
	// The rows above are 24pt taller, so row 19 moves under the still pointer: its hover also says the mutation has arrived, which the title before it, |20|20|40, cannot.
	waitForTitle(t, w, title+"|20|19|40")
	w.onLoop(t, func() {
		w.scrollTo(sv, driver.Point{Y: 0})
	})
	waitPixels(t, w, "prepended 48pt green row-100 at top", func(p pixels) bool {
		top, mid := p.at(20, 10), p.at(20, 40)
		return top[1] == 0xaa && top[2] == 0x22 && mid[1] == 0xaa && mid[2] == 0x22
	})
	w.onLoop(t, func() {
		w.movePointer(driver.Point{X: 20, Y: 40}, 0)
		w.press(driver.Point{X: 20, Y: 40})
	})
	waitForTitle(t, w, title+"|100|100|40")

	// Offset-only scrolling after dynamic mutations must still be O(1).
	obs := &scrollPerfObserver{target: sv}
	w.onLoop(t, func() { w.scrollPerf = obs })
	defer w.onLoop(t, func() { w.scrollPerf = nil })
	var prev int
	w.onLoop(t, func() {
		obs.allocs, obs.snaps, obs.contentAllocs, obs.contentSnaps = 0, 0, 0, 0
		prev = obs.snaps
		w.wheel(driver.Point{X: 20, Y: 20}, 0, 24, false)
	})
	waitScrollSnapshot(t, w, obs, prev)
	w.onLoop(t, func() {
		if obs.allocs != 1 || obs.snaps != 1 || obs.contentAllocs != 0 || obs.contentSnaps != 0 {
			t.Fatalf("after dynamic mutation, offset-only scroll = allocs:%d snaps:%d contentAllocs:%d contentSnaps:%d, want 1/1/0/0",
				obs.allocs, obs.snaps, obs.contentAllocs, obs.contentSnaps)
		}
	})
}

// TestScrollContentLayerClipScrollbarAndAxesNative verifies rounded clipping,
// container-edge scrollbar indicator, horizontal scrolling, 2D zoom panning
// and negative/overscroll offsets with scrollContent active (#4335).
func TestScrollContentLayerClipScrollbarAndAxesNative(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	t.Run("rounded_clip_and_scrollbar", func(t *testing.T) {
		title := "nsgo-scroll-clip-bar"
		app := func(cx *core.Scope) core.Node {
			cx.SetTitle(title)
			return core.View{
				Style: core.Style{Width: driver.Pt(240), Height: driver.Pt(200), Padding: driver.All(20), Background: driver.RGB(0xffffff)},
				Children: []core.Node{
					core.Scroll{
						TestID: "scroll",
						Style:  core.Style{Width: driver.Pt(160), Height: driver.Pt(120), CornerRadius: 24, Background: driver.RGB(0xf0f0f0)},
						Children: []core.Node{
							core.View{Style: core.Style{Width: driver.Pt(160), Height: driver.Pt(100), FlexShrink: core.NoShrink, Background: driver.RGB(0xff0000)}},
							core.View{Style: core.Style{Width: driver.Pt(160), Height: driver.Pt(300), FlexShrink: core.NoShrink, Background: driver.RGB(0x0000ff)}},
						},
					},
				},
			}
		}
		w := startTestWindow(t, app, Options{Title: title, Width: 240, Height: 200})
		waitForTitle(t, w, title)
		sv := waitScrollMounted(t, w, "scroll", 2, false)
		// Show the scroll indicator against the right edge and scroll 60pt.
		w.onLoop(t, func() {
			w.hoverBars(driver.Point{X: 20 + 160 - 6, Y: 80})
			w.scrollTo(sv, driver.Point{Y: 60})
			w.showBar(sv)
		})
		waitPixels(t, w, "rounded corners white, scrolled red/blue inside, scrollbar thumb at right edge", func(p pixels) bool {
			corner := p.at(22, 22) // outside 24pt corner radius
			below := p.at(80, 150) // outside scroll viewport
			topIn := p.at(80, 30)  // red (row 0 y=0..100 shifted by -60 -> y=0..40)
			botIn := p.at(80, 100) // blue (row 1 y=100..400 shifted by -60 -> y=40..340)
			// Scrollbar thumb lies near right edge of scroll, darker than pure blue.
			thumb := p.at(176, 55)
			white := func(px []byte) bool { return px[0] == 0xff && px[1] == 0xff && px[2] == 0xff }
			return white(corner) && white(below) &&
				topIn[2] == 0xff && topIn[0] == 0 &&
				botIn[0] == 0xff && botIn[2] == 0 &&
				thumb[0] < 0xe0
		})
		// Negative overscroll offset (rubberband/pull) exposes scroll view background at top.
		w.onLoop(t, func() { w.moveOffset(sv, driver.Point{Y: -30}) })
		waitPixels(t, w, "negative overscroll shifts content down", func(p pixels) bool {
			topBg := p.at(80, 30) // scroll background #f0f0f0
			redIn := p.at(80, 65) // red starts at 20+30=50
			return topBg[0] == 0xf0 && topBg[1] == 0xf0 && topBg[2] == 0xf0 && redIn[2] == 0xff && redIn[0] == 0
		})
	})

	t.Run("horizontal_and_2d_zoom", func(t *testing.T) {
		title := "nsgo-scroll-horiz-zoom"
		app := func(cx *core.Scope) core.Node {
			cx.SetTitle(title)
			return core.View{
				Style: core.Style{Width: driver.Pt(300), Height: driver.Pt(240), Background: driver.RGB(0xffffff)},
				Children: []core.Node{
					core.Scroll{
						TestID:        "hscroll",
						Horizontal:    true,
						HideIndicator: true,
						Style:         core.Style{Width: driver.Pt(100), Height: driver.Pt(60), Direction: core.Row},
						Children: []core.Node{
							core.View{Style: core.Style{Width: driver.Pt(80), Height: driver.Pt(60), FlexShrink: core.NoShrink, Background: driver.RGB(0xff0000)}},
							core.View{Style: core.Style{Width: driver.Pt(200), Height: driver.Pt(60), FlexShrink: core.NoShrink, Background: driver.RGB(0x00ff00)}},
						},
					},
					core.Scroll{
						TestID:        "zscroll",
						HideIndicator: true,
						MinZoomScale:  1,
						MaxZoomScale:  3,
						ZoomScale:     2,
						Style:         core.Style{Width: driver.Pt(100), Height: driver.Pt(100)},
						Children: []core.Node{
							core.View{Style: core.Style{Width: driver.Pt(120), Height: driver.Pt(120), FlexShrink: core.NoShrink, Background: driver.RGB(0x0000ff)},
								Children: []core.Node{
									core.View{Style: core.Style{Position: core.Absolute, Left: driver.Pt(50), Top: driver.Pt(50), Width: driver.Pt(40), Height: driver.Pt(40), Background: driver.RGB(0xffff00)}},
								}},
						},
					},
				},
			}
		}
		w := startTestWindow(t, app, Options{Title: title, Width: 300, Height: 240})
		waitForTitle(t, w, title)
		hs := waitScrollMounted(t, w, "hscroll", 2, false)
		zs := waitScrollMounted(t, w, "zscroll", 1, false)

		obs := &scrollPerfObserver{target: hs}
		w.onLoop(t, func() { w.scrollPerf = obs })
		var prev int
		w.onLoop(t, func() {
			obs.allocs, obs.snaps, obs.contentAllocs, obs.contentSnaps = 0, 0, 0, 0
			prev = obs.snaps
			w.wheel(driver.Point{X: 20, Y: 20}, 90, 0, false)
		})
		waitScrollSnapshot(t, w, obs, prev)
		w.onLoop(t, func() {
			if obs.allocs != 1 || obs.snaps != 1 || obs.contentAllocs != 0 || obs.contentSnaps != 0 {
				t.Fatalf("horizontal scroll = %+v, want 1/1/0/0", *obs)
			}
			w.scrollPerf = nil
		})
		waitPixels(t, w, "horizontal scroll shifted green into view", func(p pixels) bool {
			px := p.at(20, 20)
			return px[1] == 0xff && px[2] == 0 && px[0] == 0
		})

		// At zoom=2, the yellow square at unzoomed (50..90, 50..90) sits at zoomed (100..180, 100..180).
		// Scrolling zscroll to (100, 100) puts the yellow square right at the top-left of zscroll (surface y=60..140).
		w.onLoop(t, func() {
			if zs.scrollContent == 0 {
				t.Fatal("zscroll missing scrollContent")
			}
			w.scrollTo(zs, driver.Point{X: 100, Y: 100})
		})
		waitPixels(t, w, "2D zoomed yellow square scrolled to top-left of zscroll", func(p pixels) bool {
			px := p.at(20, 80) // (20, 20) inside zscroll at y=60..160
			return px[2] == 0xff && px[1] == 0xff && px[0] == 0
		})
	})
}

// TestScrollContentLayerStickyAndFallbacksNative verifies trailing sticky
// cells (staying pinned while scrollContent stays O(1)), non-trailing sticky
// fallback, nested sticky descendants, BlendMode fallback and ChildPerspective
// fallback (#4335).
func TestScrollContentLayerStickyAndFallbacksNative(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}

	t.Run("trailing_sticky_keeps_scroll_layer_o1", func(t *testing.T) {
		title := "nsgo-scroll-trailing-sticky"
		app := func(cx *core.Scope) core.Node {
			cx.SetTitle(title)
			children := make([]core.Node, 33)
			for i := range 32 {
				bg := driver.RGB(0xeeeeee)
				if i%2 == 1 {
					bg = driver.RGB(0xcccccc)
				}
				children[i] = core.View{Style: core.Style{Width: driver.Pt(200), Height: driver.Pt(24), FlexShrink: core.NoShrink, Background: bg}}
			}
			// Trailing sticky footer pinned to bottom of the 120pt viewport.
			children[32] = core.View{
				TestID: "sticky-footer",
				Style: core.Style{
					Width:      driver.Pt(200),
					Height:     driver.Pt(24),
					FlexShrink: core.NoShrink,
					Position:   core.Sticky,
					Bottom:     driver.Pt(0),
					Background: driver.RGB(0x00aa00),
				},
			}
			return core.View{
				Style: core.Style{Width: driver.Pt(240), Height: driver.Pt(160), Background: driver.RGB(0xffffff)},
				Children: []core.Node{
					core.Scroll{
						TestID:        "scroll",
						HideIndicator: true,
						Style:         core.Style{Width: driver.Pt(200), Height: driver.Pt(120)},
						Children:      children,
					},
				},
			}
		}
		w := startTestWindow(t, app, Options{Title: title, Width: 240, Height: 160})
		waitForTitle(t, w, title)
		sv := waitScrollMounted(t, w, "scroll", 33, false)
		waitPixels(t, w, "green trailing sticky footer pinned at viewport bottom", func(p pixels) bool {
			px := p.at(50, 108)
			return px[1] == 0xaa && px[0] == 0 && px[2] == 0
		})
		obs := &scrollPerfObserver{target: sv}
		w.onLoop(t, func() {
			if sv.scrollContent == 0 || sv.scrollContentSplit != 32 {
				t.Fatalf("scrollContent=%#x split=%d, want active layer with split=32", sv.scrollContent, sv.scrollContentSplit)
			}
			w.scrollPerf = obs
		})
		var prev int
		w.onLoop(t, func() {
			obs.allocs, obs.snaps, obs.contentAllocs, obs.contentSnaps = 0, 0, 0, 0
			prev = obs.snaps
			w.wheel(driver.Point{X: 50, Y: 50}, 0, 48, false)
		})
		waitScrollSnapshot(t, w, obs, prev)
		w.onLoop(t, func() {
			w.scrollPerf = nil
			// 1 scrollContent + 1 trailing sticky footer = 2 placements/snapshots, 0 inner content allocations/snapshots.
			if obs.allocs != 2 || obs.snaps != 2 || obs.contentAllocs != 0 || obs.contentSnaps != 0 {
				t.Fatalf("trailing sticky scroll = %+v, want allocs=2 snaps=2 contentAllocs=0 contentSnaps=0", *obs)
			}
		})
		waitPixels(t, w, "green trailing sticky footer still pinned at viewport bottom after scroll", func(p pixels) bool {
			px := p.at(50, 108)
			return px[1] == 0xaa && px[0] == 0 && px[2] == 0
		})
	})

	t.Run("non_trailing_sticky_fallback", func(t *testing.T) {
		title := "nsgo-scroll-nontrailing-sticky"
		app := func(cx *core.Scope) core.Node {
			cx.SetTitle(title)
			return core.View{
				Style: core.Style{Width: driver.Pt(200), Height: driver.Pt(160), Background: driver.RGB(0xffffff)},
				Children: []core.Node{
					core.Scroll{
						TestID:        "scroll",
						HideIndicator: true,
						Style:         core.Style{Width: driver.Pt(200), Height: driver.Pt(120)},
						Children: []core.Node{
							core.View{
								TestID: "sticky-header",
								Style: core.Style{
									Width:      driver.Pt(200),
									Height:     driver.Pt(24),
									FlexShrink: core.NoShrink,
									Position:   core.Sticky,
									Top:        driver.Pt(0),
									Background: driver.RGB(0x0088ff),
								},
							},
							// Higher ZIndex places this non-sticky sibling after the sticky header
							// in native child order, requiring the direct fallback to preserve z-order.
							core.View{Style: core.Style{Width: driver.Pt(200), Height: driver.Pt(400), FlexShrink: core.NoShrink, ZIndex: 1, Background: driver.RGB(0xffcccc)}},
						},
					},
				},
			}
		}
		w := startTestWindow(t, app, Options{Title: title, Width: 200, Height: 160})
		waitForTitle(t, w, title)
		sv := waitScrollMounted(t, w, "scroll", 2, false)
		w.onLoop(t, func() {
			if sv.scrollContent != 0 {
				t.Fatalf("non-trailing sticky scroll kept scrollContent=%#x, want direct fallback", sv.scrollContent)
			}
			w.scrollTo(sv, driver.Point{Y: 100})
		})
		waitPixels(t, w, "higher-z non-sticky sibling paints over sticky header in exact z-order", func(p pixels) bool {
			px := p.at(50, 12)
			return px[2] == 0xff && px[1] == 0xcc && px[0] == 0xcc
		})
	})

	t.Run("nested_sticky_descendant", func(t *testing.T) {
		title := "nsgo-scroll-nested-sticky"
		app := func(cx *core.Scope) core.Node {
			cx.SetTitle(title)
			return core.View{
				Style: core.Style{Width: driver.Pt(200), Height: driver.Pt(160), Background: driver.RGB(0xffffff)},
				Children: []core.Node{
					core.Scroll{
						TestID:        "scroll",
						HideIndicator: true,
						Style:         core.Style{Width: driver.Pt(200), Height: driver.Pt(120)},
						Children: []core.Node{
							core.View{
								Style: core.Style{Width: driver.Pt(200), Height: driver.Pt(400), FlexShrink: core.NoShrink, Background: driver.RGB(0xdddddd)},
								Children: []core.Node{
									core.View{
										TestID: "nested-header",
										Style: core.Style{
											Width:      driver.Pt(200),
											Height:     driver.Pt(24),
											FlexShrink: core.NoShrink,
											Position:   core.Sticky,
											Top:        driver.Pt(0),
											Background: driver.RGB(0x00aa66),
										},
									},
									core.View{Style: core.Style{Width: driver.Pt(200), Height: driver.Pt(376), FlexShrink: core.NoShrink, Background: driver.RGB(0xdddddd)}},
								},
							},
						},
					},
				},
			}
		}
		w := startTestWindow(t, app, Options{Title: title, Width: 200, Height: 160})
		waitForTitle(t, w, title)
		sv := waitScrollMounted(t, w, "scroll", 1, false)
		w.onLoop(t, func() {
			if sv.scrollContent == 0 {
				t.Fatal("nested sticky scroll should keep scrollContent")
			}
			w.scrollTo(sv, driver.Point{Y: 120})
		})
		waitPixels(t, w, "nested sticky header stays pinned at top of viewport after scrolling 120pt", func(p pixels) bool {
			px := p.at(50, 12)
			return px[1] == 0xaa && px[0] == 0x66 && px[2] == 0
		})
	})

	t.Run("blend_and_perspective_fallbacks", func(t *testing.T) {
		title := "nsgo-scroll-blend-persp"
		app := func(cx *core.Scope) core.Node {
			cx.SetTitle(title)
			return core.View{
				Style: core.Style{Width: driver.Pt(240), Height: driver.Pt(160), Background: driver.RGB(0xffffff)},
				Children: []core.Node{
					core.Scroll{
						TestID:        "blend-scroll",
						HideIndicator: true,
						Style:         core.Style{Width: driver.Pt(100), Height: driver.Pt(80), Background: driver.RGB(0xff00ff)},
						Children: []core.Node{
							core.View{Style: core.Style{Width: driver.Pt(100), Height: driver.Pt(120), FlexShrink: core.NoShrink, Background: driver.RGB(0x00ffff), BlendMode: core.BlendMultiply}},
						},
					},
					core.Scroll{
						TestID:        "persp-scroll",
						HideIndicator: true,
						Style:         core.Style{Width: driver.Pt(100), Height: driver.Pt(80), Perspective: 600},
						Children: []core.Node{
							core.View{Style: core.Style{Width: driver.Pt(100), Height: driver.Pt(120), FlexShrink: core.NoShrink, Background: driver.RGB(0x112233)}},
						},
					},
				},
			}
		}
		w := startTestWindow(t, app, Options{Title: title, Width: 240, Height: 160})
		waitForTitle(t, w, title)
		bs := waitScrollMounted(t, w, "blend-scroll", 1, false)
		ps := waitScrollMounted(t, w, "persp-scroll", 1, false)
		w.onLoop(t, func() {
			if bs.scrollContent != 0 {
				t.Fatalf("blend-scroll kept scrollContent=%#x, want fallback", bs.scrollContent)
			}
			if ps.scrollContent != 0 {
				t.Fatalf("persp-scroll kept scrollContent=%#x, want fallback", ps.scrollContent)
			}
		})
		// Cyan (#00ffff) multiplied over magenta (#ff00ff) yields blue (#0000ff).
		waitPixels(t, w, "blending child multiplies against scroll background", func(p pixels) bool {
			px := p.at(20, 20)
			return px[0] == 0xff && px[1] == 0 && px[2] == 0
		})
	})

	t.Run("prepend_blending_child_preserves_z_order_on_teardown", func(t *testing.T) {
		title := "nsgo-scroll-blend-teardown-order"
		var prepend func()
		app := func(cx *core.Scope) core.Node {
			withBlend := core.NewSignal(cx, false)
			prepend = func() { cx.Post(func() { withBlend.Set(true) }) }
			cx.Effect(func() {
				cx.SetTitle(fmt.Sprintf("%s|%v", title, withBlend.Get()))
			})
			return core.View{
				Style: core.Style{Width: driver.Pt(160), Height: driver.Pt(120), Background: driver.RGB(0xffffff)},
				Children: []core.Node{
					core.Scroll{
						TestID:        "scroll",
						HideIndicator: true,
						Style:         core.Style{Width: driver.Pt(160), Height: driver.Pt(120), Background: driver.RGB(0xff00ff)},
						Children: []core.Node{
							core.Show{
								When: withBlend.Get,
								Then: func(*core.Scope) core.Node {
									return core.View{
										TestID: "blend-back",
										Style: core.Style{
											Position:   core.Absolute,
											Left:       driver.Pt(0),
											Top:        driver.Pt(0),
											Width:      driver.Pt(160),
											Height:     driver.Pt(120),
											Background: driver.RGB(0x00ffff),
											BlendMode:  core.BlendMultiply,
										},
									}
								},
							},
							core.View{
								TestID: "front-card",
								Style: core.Style{
									Width:      driver.Pt(160),
									Height:     driver.Pt(120),
									FlexShrink: core.NoShrink,
									Background: driver.RGB(0xff0000),
								},
							},
						},
					},
				},
			}
		}
		w := startTestWindow(t, app, Options{Title: title, Width: 160, Height: 120})
		waitForTitle(t, w, title+"|false")
		sv := waitScrollMounted(t, w, "scroll", 1, false)
		w.onLoop(t, func() {
			if sv.scrollContent == 0 {
				t.Fatal("scroll missing scrollContent before blending child is prepended")
			}
		})
		prepend()
		waitForTitle(t, w, title+"|true")
		waitScrollMounted(t, w, "scroll", 2, false)
		w.onLoop(t, func() {
			if sv.scrollContent != 0 {
				t.Fatalf("scroll kept scrollContent=%#x after prepending blending child", sv.scrollContent)
			}
			back := findViewByTestID(w, "blend-back")
			front := findViewByTestID(w, "front-card")
			if back == nil || front == nil {
				t.Fatalf("missing views: back=%v front=%v", back, front)
			}
			first := gtkWidgetGetFirstChild(sv.widget)
			second := gtkWidgetGetNextSibling(first)
			if first != back.widget || second != front.widget {
				t.Fatalf("GTK child order = [%#x, %#x], want [blend-back %#x, front-card %#x]", first, second, back.widget, front.widget)
			}
			if hit := viewAt(w.view(w.root), driver.Point{X: 40, Y: 40}, func(*view) bool { return true }); hit != front {
				t.Fatalf("viewAt(40, 40) = %v, want front-card", hit)
			}
			if picked := gtkWidgetPick(w.surface, 40, 40, gtkPickDefault); picked != w.surface {
				t.Fatalf("gtkWidgetPick(40, 40) = %#x, want surface %#x", picked, w.surface)
			}
		})
		// front-card (#ff0000) sits after blend-back in child order so it must paint opaque red on top
		// (if blend-back #00ffff were wrongly ordered above front-card, multiply would yield black #000000).
		waitPixels(t, w, "opaque red front-card stays on top of prepended blending child", func(p pixels) bool {
			px := p.at(40, 40)
			return px[2] == 0xff && px[1] == 0 && px[0] == 0
		})
	})
}

const scrollATSPIButtonLabel = "NSGo scrolled focusable button"

// TestScrollContentLayerFocusAndATSPI verifies keyboard focus, GTK bounds
// computation and AT-SPI component screen coordinates for a child inside a
// core.Scroll backed by scrollContent before and after scrolling (#4335).
func TestScrollContentLayerFocusAndATSPI(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	if phase := os.Getenv("NSGO_TEST_SCROLL_ATSPI_PHASE"); phase != "" {
		probeScrollButtonATSPI(t, phase)
		return
	}
	if os.Getenv("NSGO_TEST_ACCESS_PROCESS") != t.Name() {
		bus, err := exec.LookPath("dbus-run-session")
		if err != nil {
			t.Skip("needs dbus-run-session")
		}
		cmd := exec.Command(bus, "--", os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v", "-test.timeout=45s")
		cmd.Env = append(os.Environ(), "NSGO_TEST_ACCESS_PROCESS="+t.Name(), "GTK_A11Y=atspi")
		runAccessibilityProcess(t, cmd)
		return
	}
	title := "nsgo-scroll-a11y"
	app := func(cx *core.Scope) core.Node {
		cx.SetTitle(title)
		return core.View{
			Style: core.Style{Width: driver.Pt(240), Height: driver.Pt(200), Background: driver.RGB(0xffffff)},
			Children: []core.Node{
				core.Scroll{
					TestID:        "scroll",
					HideIndicator: true,
					Style:         core.Style{Width: driver.Pt(240), Height: driver.Pt(160)},
					Children: []core.Node{
						core.View{Style: core.Style{Width: driver.Pt(200), Height: driver.Pt(120), FlexShrink: core.NoShrink}},
						core.View{
							TestID:  "target-btn",
							Role:    core.RoleButton,
							Label:   scrollATSPIButtonLabel,
							OnPress: func(core.PressEvent) {},
							Style:   core.Style{Width: driver.Pt(180), Height: driver.Pt(32), FlexShrink: core.NoShrink, Background: driver.RGB(0x2266cc)},
						},
						core.View{Style: core.Style{Width: driver.Pt(200), Height: driver.Pt(300), FlexShrink: core.NoShrink}},
					},
				},
			},
		}
	}
	w := startTestWindow(t, app, Options{Title: title, Width: 240, Height: 200})
	waitForTitle(t, w, title)
	sv := waitScrollMounted(t, w, "scroll", 3, false)

	var beforeBounds, afterBounds grapheneRect
	w.onLoop(t, func() {
		if sv.scrollContent == 0 {
			t.Fatal("scroll missing scrollContent")
		}
		if !w.tab(false) {
			t.Fatal("Tab did not focus button inside scrollContent")
		}
		btn := findViewByTestID(w, "target-btn")
		if w.controlFocus != btn {
			t.Fatalf("controlFocus = %v, want target-btn", w.controlFocus)
		}
		if gtkWidgetComputeBounds(btn.widget, w.surface, &beforeBounds) == 0 {
			t.Fatal("gtkWidgetComputeBounds before scroll failed")
		}
	})

	probe := func(phase string) string {
		t.Helper()
		cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v", "-test.timeout=15s")
		cmd.Env = append(os.Environ(), "NSGO_TEST_SCROLL_ATSPI_PHASE="+phase)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("phase %s: %v\n%s", phase, err, out)
		}
		if strings.Contains(string(out), "--- SKIP:") {
			t.Skip(string(out))
		}
		return string(out)
	}
	outBefore := probe("before")

	// Scroll down 80pt and verify both GTK bounds and AT-SPI extents shift by -80pt while focus stays intact.
	w.onLoop(t, func() {
		w.scrollTo(sv, driver.Point{Y: 80})
	})
	waitPixels(t, w, "blue target button moved up by 80pt (y=40..72)", func(p pixels) bool {
		px := p.at(40, 56)
		return px[0] == 0xcc && px[1] == 0x66 && px[2] == 0x22
	})
	w.onLoop(t, func() {
		btn := findViewByTestID(w, "target-btn")
		if w.controlFocus != btn {
			t.Fatalf("focus lost after scroll: controlFocus = %v", w.controlFocus)
		}
		if gtkWidgetComputeBounds(btn.widget, w.surface, &afterBounds) == 0 {
			t.Fatal("gtkWidgetComputeBounds after scroll failed")
		}
	})
	if delta := beforeBounds.y - afterBounds.y; math.Abs(float64(delta-80)) > 1 {
		t.Fatalf("GTK bounds y before=%.1f after=%.1f (delta=%.1f), want delta=80", beforeBounds.y, afterBounds.y, delta)
	}
	outAfter := probe("after")

	parseY := func(out string) int {
		for line := range strings.SplitSeq(out, "\n") {
			if _, after, ok := strings.Cut(line, "ATSPI_EXTENT_Y="); ok {
				var y int
				if _, err := fmt.Sscanf(after, "%d", &y); err == nil {
					return y
				}
			}
		}
		t.Fatalf("missing ATSPI_EXTENT_Y in output:\n%s", out)
		return 0
	}
	yBefore, yAfter := parseY(outBefore), parseY(outAfter)
	if delta := yBefore - yAfter; delta < 78 || delta > 82 {
		t.Fatalf("AT-SPI extent y before=%d after=%d (delta=%d), want delta ~80", yBefore, yAfter, delta)
	}
}

type atspiRect struct{ x, y, w, h int32 }

func probeScrollButtonATSPI(t *testing.T, phase string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	lib, err := purego.Dlopen("libatspi.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		t.Skip("needs libatspi: ", err)
	}
	var (
		init       func() int32
		desktop    func(int32) uintptr
		name       func(uintptr, *uintptr) uintptr
		count      func(uintptr, *uintptr) int32
		child      func(uintptr, int32, *uintptr) uintptr
		states     func(uintptr) uintptr
		contains   func(uintptr, int32) int32
		getExtents func(uintptr, int32, *uintptr) *atspiRect
		clear      func(uintptr)
		retain     func(uintptr) uintptr
	)
	purego.RegisterLibFunc(&init, lib, "atspi_init")
	purego.RegisterLibFunc(&desktop, lib, "atspi_get_desktop")
	purego.RegisterLibFunc(&name, lib, "atspi_accessible_get_name")
	purego.RegisterLibFunc(&count, lib, "atspi_accessible_get_child_count")
	purego.RegisterLibFunc(&child, lib, "atspi_accessible_get_child_at_index")
	purego.RegisterLibFunc(&states, lib, "atspi_accessible_get_state_set")
	purego.RegisterLibFunc(&contains, lib, "atspi_state_set_contains")
	purego.RegisterLibFunc(&getExtents, lib, "atspi_component_get_extents")
	purego.RegisterLibFunc(&clear, lib, "atspi_accessible_clear_cache")
	purego.RegisterLibFunc(&retain, gobjectLib, "g_object_ref")
	if init() != 0 {
		t.Fatal("AT-SPI could not connect to the private bus")
	}
	var find func(uintptr, int) uintptr
	find = func(node uintptr, depth int) uintptr {
		if node == 0 || depth > 14 {
			return 0
		}
		clear(node)
		s := name(node, nil)
		got := goString(s)
		gFree(s)
		if got == scrollATSPIButtonLabel {
			retain(node)
			return node
		}
		for i, n := int32(0), count(node, nil); i < n; i++ {
			c := child(node, i, nil)
			found := find(c, depth+1)
			if c != 0 {
				gObjectUnref(c)
			}
			if found != 0 {
				return found
			}
		}
		return 0
	}
	var node uintptr
	for deadline := time.Now().Add(10 * time.Second); node == 0; time.Sleep(20 * time.Millisecond) {
		root := desktop(0)
		node = find(root, 0)
		if root != 0 {
			gObjectUnref(root)
		}
		if time.Now().After(deadline) {
			t.Fatalf("phase %s: scrolled button did not appear on AT-SPI", phase)
		}
	}
	defer gObjectUnref(node)
	const focusableState, focusedState = 11, 12
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		clear(node)
		set := states(node)
		okFocus := contains(set, focusableState) != 0 && contains(set, focusedState) != 0
		gObjectUnref(set)
		if okFocus {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("phase %s: scrolled button not focused in AT-SPI", phase)
		}
	}
	const atspiCoordTypeWindow = 1
	rect := getExtents(node, atspiCoordTypeWindow, nil)
	if rect == nil {
		t.Fatalf("phase %s: atspi_component_get_extents returned nil", phase)
	}
	y := rect.y
	gFree(uintptr(unsafe.Pointer(rect)))
	t.Logf("ATSPI_EXTENT_Y=%d", y)
}
