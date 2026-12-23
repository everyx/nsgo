package nsgotest

import (
	"errors"
	"image"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// RunBackendContract runs the shared cross-backend contract suite against the
// active nsgotest host (headless by default, or a native, web, or TUI host
// under `nsgo test -target`).
//
// Single-app targets that permit one Start per test process (such as phones,
// watches, TVs, and browsers) can instead invoke each Contract* function in its
// own top-level Test function.
func RunBackendContract(t *testing.T, opts ...Option) {
	t.Helper()
	t.Run("LifecycleAndDisposal", func(t *testing.T) {
		ContractLifecycleAndDisposal(t, opts...)
	})
	t.Run("ClippingAndHitTesting", func(t *testing.T) {
		ContractClippingAndHitTesting(t, opts...)
	})
	t.Run("FocusAndUnmount", func(t *testing.T) {
		ContractFocusAndUnmount(t, opts...)
	})
	t.Run("GesturesAndInput", func(t *testing.T) {
		ContractGesturesAndInput(t, opts...)
	})
	t.Run("AccessibilityParity", func(t *testing.T) {
		ContractAccessibilityParity(t, opts...)
	})
	t.Run("DeterministicFallbacks", func(t *testing.T) {
		ContractDeterministicFallbacks(t, opts...)
	})
}

func contractOpts(base []Option, extra ...Option) []Option {
	out := make([]Option, 0, len(extra)+len(base))
	out = append(out, extra...)
	out = append(out, base...)
	return out
}

// ContractLifecycleAndDisposal verifies mount, reactive update, keyed reorder,
// unmount cleanup ordering, NodeID reuse without stale mounts or handlers, and
// app-teardown scope cleanup.
func ContractLifecycleAndDisposal(t *testing.T, opts ...Option) {
	t.Helper()

	type row struct {
		key   string
		label string
	}

	var (
		rootCleaned      atomic.Int32
		unmountedRows    []string
		ephemeralCleaned int
		oldPresses       int
		newPresses       int
		rowsSig          *core.Signal[[]row]
		phaseSig         *core.Signal[int]
	)

	// Registered before Start so it executes after Start's cleanup disposes the app.
	t.Cleanup(func() {
		if got := rootCleaned.Load(); got != 1 {
			t.Errorf("root Scope.Cleanup ran %d times on teardown, want 1", got)
		}
	})

	app := Start(t, func(cx *core.Scope) core.Node {
		cx.Cleanup(func() { rootCleaned.Add(1) })
		rowsSig = core.NewSignalFunc(cx, []row{
			{key: "a", label: "Alpha"},
			{key: "b", label: "Beta"},
			{key: "c", label: "Gamma"},
		}, slices.Equal)
		phaseSig = core.NewSignal(cx, 1)

		return core.View{
			Style: core.Style{Padding: core.All(8), Gap: 4},
			Children: []core.Node{
				core.View{
					TestID: "list",
					Style:  core.Style{Gap: 4},
					Children: []core.Node{
						core.Each(rowsSig.Get, func(r row) string { return r.key }, func(rcx *core.Scope, item func() row, _ func() int) core.Node {
							key := item().key
							rcx.Cleanup(func() { unmountedRows = append(unmountedRows, key) })
							return core.View{
								TestID: "row-" + key,
								Style:  core.Style{Width: core.Pt(160), Height: core.Pt(24)},
								Children: []core.Node{
									core.Text{TestID: "text-" + key, ContentFunc: func() string { return item().label }},
								},
							}
						}),
					},
				},
				core.Show{
					When: func() bool { return phaseSig.Get() == 1 },
					Then: func(scx *core.Scope) core.Node {
						scx.Cleanup(func() { ephemeralCleaned++ })
						return core.View{
							TestID:  "ephemeral-v1",
							Style:   core.Style{Width: core.Pt(160), Height: core.Pt(32)},
							OnPress: func(core.PressEvent) { oldPresses++ },
							Children: []core.Node{
								core.Text{Content: "Version 1"},
							},
						}
					},
				},
				core.Show{
					When: func() bool { return phaseSig.Get() == 2 },
					Then: func(*core.Scope) core.Node {
						return core.View{
							TestID:  "ephemeral-v2",
							Style:   core.Style{Width: core.Pt(160), Height: core.Pt(32)},
							OnPress: func(core.PressEvent) { newPresses++ },
							Children: []core.Node{
								core.Text{Content: "Version 2"},
							},
						}
					},
				},
			},
		}
	}, contractOpts(opts, Size(320, 400))...)

	// Initial mount check.
	if got := app.Find("id:text-a").Text; got != "Alpha" {
		t.Fatalf("initial row a text = %q, want Alpha", got)
	}
	v1ID := app.Find("id:ephemeral-v1").ID

	// Update + reorder + delete "b" + insert "d".
	app.Post(func() {
		rowsSig.Set([]row{
			{key: "c", label: "Gamma"},
			{key: "a", label: "Alpha-Updated"},
			{key: "d", label: "Delta"},
		})
	})
	app.Settle()

	if app.Exists("id:row-b") {
		t.Fatal("removed row-b is still mounted")
	}
	if !slices.Equal(unmountedRows, []string{"b"}) {
		t.Fatalf("unmounted row cleanups = %v, want [b]", unmountedRows)
	}
	if got := app.Find("id:text-a").Text; got != "Alpha-Updated" {
		t.Fatalf("updated row a text = %q, want Alpha-Updated", got)
	}
	yC := app.Find("id:row-c").Bounds().Origin.Y
	yA := app.Find("id:row-a").Bounds().Origin.Y
	yD := app.Find("id:row-d").Bounds().Origin.Y
	if !(yC < yA && yA < yD) {
		t.Fatalf("reordered row Y positions = [c:%v a:%v d:%v], want strictly increasing", yC, yA, yD)
	}

	// Unmount ephemeral-v1 completely first, verify cleanup and no stale view.
	app.Post(func() { phaseSig.Set(0) })
	app.Settle()
	if ephemeralCleaned != 1 {
		t.Fatalf("ephemeral v1 cleanup count = %d, want 1", ephemeralCleaned)
	}
	if app.Exists("id:ephemeral-v1") {
		t.Fatal("ephemeral-v1 remained visible after unmount")
	}

	// Remount replacement branch (reusing freed NodeIDs); verify old handler never fires.
	app.Post(func() { phaseSig.Set(2) })
	app.Settle()
	v2 := app.Find("id:ephemeral-v2")
	if v2.ID == 0 {
		t.Fatalf("replacement view got invalid ID 0 (previous ID %d)", v1ID)
	}
	app.Press("id:ephemeral-v2")
	if oldPresses != 0 || newPresses != 1 {
		t.Fatalf("press counts after NodeID reuse: old=%d new=%d, want 0 and 1", oldPresses, newPresses)
	}
}

// ContractClippingAndHitTesting verifies Style.Clip bounds exclude clipped
// descendants from visibility and hit-testing, and verifies overlay occlusion
// and PointerEventsNone passthrough.
func ContractClippingAndHitTesting(t *testing.T, opts ...Option) {
	t.Helper()

	var (
		insideHits  int
		clippedHits int
		belowHits   int
		underHits   int
		overlayHits int
		blockSig    *core.Signal[bool]
	)

	app := Start(t, func(cx *core.Scope) core.Node {
		blockSig = core.NewSignal(cx, false)
		return core.View{
			Style: core.Style{Padding: core.All(10), Gap: 0},
			Children: []core.Node{
				core.View{
					TestID: "clip-box",
					Style:  core.Style{Width: core.Pt(140), Height: core.Pt(60), Overflow: core.Hidden},
					Children: []core.Node{
						core.View{
							TestID:  "inside",
							Style:   core.Style{Width: core.Pt(120), Height: core.Pt(40)},
							OnPress: func(core.PressEvent) { insideHits++ },
							Children: []core.Node{
								core.Text{Content: "Inside"},
							},
						},
						core.View{
							TestID:  "clipped-out",
							Style:   core.Style{Position: core.Absolute, Top: core.Pt(70), Left: core.Pt(0), Width: core.Pt(120), Height: core.Pt(40)},
							OnPress: func(core.PressEvent) { clippedHits++ },
							Children: []core.Node{
								core.Text{Content: "Clipped"},
							},
						},
					},
				},
				core.View{
					TestID:  "below-clip",
					Style:   core.Style{Width: core.Pt(140), Height: core.Pt(60)},
					OnPress: func(core.PressEvent) { belowHits++ },
					Children: []core.Node{
						core.Text{Content: "Below"},
					},
				},
				core.View{
					TestID: "stack-stage",
					Style:  core.Style{Width: core.Pt(140), Height: core.Pt(60), Margin: core.Edges{Top: 12}},
					Children: []core.Node{
						core.View{
							TestID:  "under",
							Style:   core.Style{Width: core.Pt(140), Height: core.Pt(60)},
							OnPress: func(core.PressEvent) { underHits++ },
							Children: []core.Node{
								core.Text{Content: "Under"},
							},
						},
						core.View{
							TestID:  "overlay",
							OnPress: func(core.PressEvent) { overlayHits++ },
							StyleFunc: func() core.Style {
								pe := core.PointerEventsNone
								if blockSig.Get() {
									pe = core.PointerEventsAuto
								}
								return core.Style{
									Position:      core.Absolute,
									Top:           core.Pt(0),
									Left:          core.Pt(0),
									Width:         core.Pt(140),
									Height:        core.Pt(60),
									PointerEvents: pe,
								}
							},
						},
					},
				},
			},
		}
	}, contractOpts(opts, Size(320, 320))...)

	if !app.Exists("id:inside") {
		t.Fatal("visible child inside clip-box was not found")
	}
	if app.Exists("id:clipped-out") {
		t.Fatal("clipped-out child should not be visible outside Style.Clip bounds")
	}
	if app.FindMounted("id:clipped-out") == nil {
		t.Fatal("clipped-out child should remain present in mounted tree")
	}

	app.Press("id:inside")
	if insideHits != 1 {
		t.Fatalf("insideHits = %d, want 1", insideHits)
	}

	// Pressing the sibling occupying the overflow region must hit below-clip, never clipped-out.
	app.PressAt("id:below-clip", core.Point{X: 40, Y: 25})
	if clippedHits != 0 || belowHits != 1 {
		t.Fatalf("overflow hit test: clippedHits=%d belowHits=%d, want 0 and 1", clippedHits, belowHits)
	}

	// PointerEventsNone overlay lets point press pass through to "under".
	app.PressAt("id:stack-stage", core.Point{X: 70, Y: 30})
	if underHits != 1 || overlayHits != 0 {
		t.Fatalf("PointerEventsNone hit test: underHits=%d overlayHits=%d, want 1 and 0", underHits, overlayHits)
	}

	// Blocking overlay intercepts point press so "under" does not receive it.
	app.Post(func() { blockSig.Set(true) })
	app.Settle()
	app.PressAt("id:stack-stage", core.Point{X: 70, Y: 30})
	if underHits != 1 || overlayHits != 1 {
		t.Fatalf("blocking overlay hit test: underHits=%d overlayHits=%d, want 1 and 1", underHits, overlayHits)
	}
}

// ContractFocusAndUnmount verifies programmatic Focus/Blur, focus clearing on
// unmount without leaking to replacement views, and desktop/web Tab traversal
// skipping Disabled and NoFocus views.
func ContractFocusAndUnmount(t *testing.T, opts ...Option) {
	t.Helper()

	var (
		refA       core.Ref
		showA      *core.Signal[bool]
		showB      *core.Signal[bool]
		focusA     int
		blurA      int
		btnPresses int
		envOS      core.OS
		envIdiom   core.Idiom
	)

	app := Start(t, func(cx *core.Scope) core.Node {
		envOS = cx.Env().OS()
		envIdiom = cx.Env().Idiom()
		showA = core.NewSignal(cx, true)
		showB = core.NewSignal(cx, true)
		return core.View{
			Style: core.Style{Padding: core.All(10), Gap: 8},
			Children: []core.Node{
				core.Show{
					When: showA.Get,
					Then: func(*core.Scope) core.Node {
						return core.Input{
							TestID:  "input-a",
							Ref:     &refA,
							Style:   core.Style{Width: core.Pt(180), Height: core.Pt(32)},
							OnFocus: func() { focusA++ },
							OnBlur:  func() { blurA++ },
						}
					},
					Else: func(*core.Scope) core.Node {
						return core.Input{
							TestID: "input-replacement",
							Style:  core.Style{Width: core.Pt(180), Height: core.Pt(32)},
						}
					},
				},
				core.Show{
					When: showB.Get,
					Then: func(*core.Scope) core.Node {
						return core.Input{
							TestID: "input-b",
							Style:  core.Style{Width: core.Pt(180), Height: core.Pt(32)},
						}
					},
				},
				core.View{
					TestID:   "btn-disabled",
					Disabled: func() bool { return true },
					OnPress:  func(core.PressEvent) {},
					Style:    core.Style{Width: core.Pt(120), Height: core.Pt(32)},
					Children: []core.Node{core.Text{Content: "Disabled"}},
				},
				core.View{
					TestID:   "btn-nofocus",
					NoFocus:  true,
					OnPress:  func(core.PressEvent) {},
					Style:    core.Style{Width: core.Pt(120), Height: core.Pt(32)},
					Children: []core.Node{core.Text{Content: "NoFocus"}},
				},
				core.View{
					TestID:   "btn-focus",
					OnPress:  func(core.PressEvent) { btnPresses++ },
					Style:    core.Style{Width: core.Pt(120), Height: core.Pt(32)},
					Children: []core.Node{core.Text{Content: "Action"}},
				},
			},
		}
	}, contractOpts(opts, Size(320, 320))...)

	// Programmatic focus and blur on input-a.
	app.Post(func() { refA.Focus() })
	app.Settle()
	if !app.Find("id:input-a").Focused {
		t.Fatal("input-a did not become focused after Ref.Focus")
	}
	if focusA != 1 {
		t.Fatalf("input-a OnFocus count = %d, want 1", focusA)
	}

	app.Post(func() { refA.Blur() })
	app.Settle()
	if app.Find("id:input-a").Focused {
		t.Fatal("input-a remained focused after Ref.Blur")
	}
	if blurA != 1 {
		t.Fatalf("input-a OnBlur count = %d, want 1", blurA)
	}

	// Unmounting a focused input clears focus and does not pass focus to its replacement.
	app.Post(func() { refA.Focus() })
	app.Settle()
	if !app.Find("id:input-a").Focused {
		t.Fatal("input-a did not refocus before unmount")
	}
	app.Post(func() { showA.Set(false) })
	app.Settle()
	if app.Exists("id:input-a") {
		t.Fatal("input-a still mounted after Show toggled false")
	}
	if app.Find("id:input-replacement").Focused {
		t.Fatal("replacement input inherited focus from unmounted input-a")
	}

	// Desktop/web keyboard focus traversal skips Disabled and NoFocus views.
	if envIdiom == core.IdiomDesktop || envOS == core.OSWeb {
		app.Focus("id:input-b")
		if !app.Find("id:input-b").Focused {
			t.Fatal("input-b not focused after Focus step")
		}
		app.Key("Tab")
		if !app.Find("id:btn-focus").Focused {
			t.Fatal("Tab did not skip disabled/NoFocus views to reach btn-focus")
		}
		app.Key("Return")
		if btnPresses != 1 {
			t.Fatalf("Return on focused btn-focus: presses = %d, want 1", btnPresses)
		}
		app.Key("Shift+Tab")
		if !app.Find("id:input-b").Focused {
			t.Fatal("Shift+Tab did not return focus to input-b")
		}
	}
}

// ContractGesturesAndInput verifies ordered press lifecycles, headless touch
// cancellation aborting press activation, and keyboard focus consumption ahead
// of keymap bindings.
func ContractGesturesAndInput(t *testing.T, opts ...Option) {
	t.Helper()

	var (
		pressPhases []string
		touchPhases []core.TouchPhase
		cancelPress int
		keyDowns    []string
		keyUps      []string
		bindings    int
		envOS       core.OS
		envIdiom    core.Idiom
	)

	app := Start(t, func(cx *core.Scope) core.Node {
		envOS = cx.Env().OS()
		envIdiom = cx.Env().Idiom()
		cx.OnKeyWith("k", core.KeyOptions{When: core.KeyAlways}, func() { bindings++ })
		cx.OnKeyWith("x", core.KeyOptions{When: core.KeyAlways}, func() { bindings++ })
		return core.View{
			Style: core.Style{Padding: core.All(10), Gap: 8},
			Children: []core.Node{
				core.View{
					TestID:      "press-btn",
					Style:       core.Style{Width: core.Pt(160), Height: core.Pt(40)},
					OnPressDown: func(core.PressEvent) { pressPhases = append(pressPhases, "down") },
					OnPressUp:   func(core.PressEvent) { pressPhases = append(pressPhases, "up") },
					OnPress:     func(core.PressEvent) { pressPhases = append(pressPhases, "press") },
					Children:    []core.Node{core.Text{Content: "Press"}},
				},
				core.View{
					TestID:  "touch-pad",
					Style:   core.Style{Width: core.Pt(160), Height: core.Pt(60)},
					OnPress: func(core.PressEvent) { cancelPress++ },
					OnTouch: func(e core.TouchEvent) { touchPhases = append(touchPhases, e.Phase) },
					Children: []core.Node{
						core.Text{Content: "Touch"},
					},
				},
				core.View{
					TestID:    "key-pad",
					Focusable: func() bool { return true },
					Style:     core.Style{Width: core.Pt(160), Height: core.Pt(40)},
					OnKeyDown: func(e core.KeyEvent) bool {
						keyDowns = append(keyDowns, e.Key)
						return e.Key == "k"
					},
					OnKeyUp: func(e core.KeyEvent) {
						keyUps = append(keyUps, e.Key)
					},
					Children: []core.Node{core.Text{Content: "Keys"}},
				},
			},
		}
	}, contractOpts(opts, Size(320, 320))...)

	// Ordered press lifecycle.
	app.Press("id:press-btn")
	if want := []string{"down", "up", "press"}; !slices.Equal(pressPhases, want) {
		t.Fatalf("press lifecycle phases = %v, want %v", pressPhases, want)
	}

	// Headless touch sequence and cancellation (must deliver cancel and never activate OnPress).
	if Target() == "" {
		f := app.Touch("id:touch-pad", core.Point{X: 20, Y: 20})
		f.Move(core.Point{X: 35, Y: 25})
		f.Cancel()
		wantTouch := []core.TouchPhase{core.TouchStart, core.TouchMove, core.TouchCancel}
		if !slices.Equal(touchPhases, wantTouch) {
			t.Fatalf("touch cancellation phases = %v, want %v", touchPhases, wantTouch)
		}
		if cancelPress != 0 {
			t.Fatalf("cancelled touch triggered OnPress %d times, want 0", cancelPress)
		}
	}

	// Keyboard consumption ordering and KeyDown/KeyUp pairing on desktop/web environments.
	if (envIdiom == core.IdiomDesktop || envOS == core.OSWeb) && Target() != "watchos_simulator" {
		app.Focus("id:key-pad")
		app.Key("k")
		if bindings != 0 {
			t.Fatalf("consumed key 'k' still fired keymap binding (%d times)", bindings)
		}
		app.Key("x")
		if bindings != 1 {
			t.Fatalf("unconsumed key 'x' binding count = %d, want 1", bindings)
		}
		keyDowns = nil
		keyUps = nil
		app.KeyDown("a")
		app.KeyUp("a")
		if !slices.Equal(keyDowns, []string{"a"}) || !slices.Equal(keyUps, []string{"a"}) {
			t.Fatalf("KeyDown/KeyUp delivered downs=%v ups=%v, want [a] and [a]", keyDowns, keyUps)
		}
	}
}

// ContractAccessibilityParity verifies semantic roles, reactive labels, hints,
// values, states, live regions, and custom accessibility action dispatch.
func ContractAccessibilityParity(t *testing.T, opts ...Option) {
	t.Helper()

	var (
		playing  *core.Signal[bool]
		checked  *core.Signal[bool]
		expanded *core.Signal[bool]
		actions  []string
	)

	app := Start(t, func(cx *core.Scope) core.Node {
		playing = core.NewSignal(cx, false)
		checked = core.NewSignal(cx, false)
		expanded = core.NewSignal(cx, false)

		return core.View{
			Style: core.Style{Padding: core.All(10), Gap: 6},
			Children: []core.Node{
				core.View{
					TestID: "a11y-btn",
					Role:   core.RoleButton,
					LabelFunc: func() string {
						if playing.Get() {
							return "Pause"
						}
						return "Play"
					},
					Hint: "Toggles playback",
					AccessibilityActions: []core.AccessibilityAction{
						{Name: core.ActionActivate},
						{Name: "inspect", Label: "Inspect"},
					},
					OnAccessibilityAction: func(name string) {
						actions = append(actions, name)
						if name == "inspect" || name == core.ActionActivate {
							playing.Set(!playing.Get())
						}
					},
					Style: core.Style{Width: core.Pt(140), Height: core.Pt(32)},
				},
				core.View{
					TestID:  "a11y-check",
					Role:    core.RoleCheckbox,
					Label:   "Notifications",
					Checked: checked.Get,
					OnPress: func(core.PressEvent) { checked.Set(!checked.Get()) },
					Style:   core.Style{Width: core.Pt(140), Height: core.Pt(32)},
				},
				core.View{
					TestID:     "a11y-disclosure",
					Role:       core.RoleButton,
					Label:      "Details",
					Expandable: func() bool { return true },
					Expanded:   expanded.Get,
					OnPress:    func(core.PressEvent) { expanded.Set(!expanded.Get()) },
					Style:      core.Style{Width: core.Pt(140), Height: core.Pt(32)},
				},
				core.View{
					TestID: "a11y-slider",
					Role:   core.RoleAdjustable,
					Label:  "Volume",
					AccessibilityValue: func() core.AccessibilityValue {
						return core.AccessibilityValue{Min: 0, Max: 100, Now: 40, Text: "40%"}
					},
					Style: core.Style{Width: core.Pt(140), Height: core.Pt(24)},
				},
				core.View{
					TestID:   "a11y-disabled",
					Role:     core.RoleButton,
					Label:    "Locked",
					Disabled: func() bool { return true },
					Style:    core.Style{Width: core.Pt(140), Height: core.Pt(24)},
				},
				core.View{
					TestID:   "a11y-selected",
					Role:     core.RoleOption,
					Label:    "Current",
					Selected: func() bool { return true },
					Busy:     func() bool { return true },
					Style:    core.Style{Width: core.Pt(140), Height: core.Pt(24)},
				},
				core.View{
					TestID:     "a11y-live",
					Role:       core.RoleStatus,
					LiveRegion: core.LiveRegionPolite,
					Style:      core.Style{Width: core.Pt(140), Height: core.Pt(24)},
					Children:   []core.Node{core.Text{Content: "Ready"}},
				},
			},
		}
	}, contractOpts(opts, Size(320, 360))...)

	btn := app.Find("role:button Play")
	if btn.Props.Hint != "Toggles playback" {
		t.Fatalf("button hint = %q, want Toggles playback", btn.Props.Hint)
	}
	if !btn.Props.HasAction("inspect") || !btn.Props.HasAction(core.ActionActivate) {
		t.Fatalf("button actions = %+v, want activate and inspect", btn.Props.ActionList())
	}
	if !app.Exists("hint:Toggles playback") {
		t.Fatal("hint selector did not match a11y-btn")
	}
	if !app.Exists("value:40%") {
		t.Fatal("value selector did not match a11y-slider")
	}
	if !app.Exists("live:polite") {
		t.Fatal("live:polite selector did not match a11y-live")
	}
	if !app.Exists("id:a11y-disabled >> state:disabled") && !app.Find("id:a11y-disabled").Props.Disabled {
		t.Fatal("a11y-disabled did not report Disabled state")
	}
	sel := app.Find("id:a11y-selected")
	if !sel.Props.Selected || !sel.Props.Busy {
		t.Fatalf("a11y-selected props: selected=%v busy=%v, want both true", sel.Props.Selected, sel.Props.Busy)
	}

	// Trigger checkbox and disclosure state transitions.
	app.Press("id:a11y-check")
	if !app.Find("id:a11y-check").Props.Checked {
		t.Fatal("checkbox Checked = false, want true")
	}
	app.Press("id:a11y-disclosure")
	if !app.Find("id:a11y-disclosure").Props.Expanded {
		t.Fatal("disclosure Expanded = false, want true")
	}

	// Custom accessibility action updates reactive label cleanly.
	app.AccessibilityAction("id:a11y-btn", "inspect")
	if !slices.Equal(actions, []string{"inspect"}) {
		t.Fatalf("received accessibility actions = %v, want [inspect]", actions)
	}
	if !app.Exists("role:button Pause") {
		t.Fatal("reactive accessibility label did not update from Play to Pause")
	}
}

// ContractDeterministicFallbacks verifies capability probes and deterministic
// error/no-op behavior for unsupported platform features without panicking or
// hanging.
func ContractDeterministicFallbacks(t *testing.T, opts ...Option) {
	t.Helper()

	var (
		scope            *core.Scope
		envSnap          *core.Env
		diskDone         atomic.Bool
		diskErr          error
		renderDone       atomic.Bool
		renderErr        error
		webErrs          []error
		evalDone         atomic.Bool
		evalErr          error
		webRef           core.Ref
		hasWebView       bool
		supportsGPU      bool
		canRender        bool
		canSignApple     bool
		primarySelection bool
		primaryPaste     bool
		primaryText      string
		primaryDone      atomic.Bool
		appleDone        atomic.Bool
		appleErr         error
	)

	startOpts := contractOpts(opts, Size(320, 320))
	if Target() == "" {
		// Exercise a restricted capability profile deterministically headless.
		startOpts = contractOpts(opts,
			Size(320, 320),
			Environment(core.Environment{
				OS:                core.OSIOS,
				Idiom:             core.IdiomTV,
				HasWebView:        false,
				CanRenderDrawings: false,
				SignInWithApple:   false,
			}),
			NoGPU(),
		)
	}

	app := Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		envSnap = cx.Env()
		hasWebView = envSnap.HasWebView()
		supportsGPU = envSnap.SupportsGPU()
		canRender = envSnap.CanRenderDrawings()
		canSignApple = envSnap.CanSignInWithApple()
		primarySelection = envSnap.PrimarySelection()
		primaryPaste = envSnap.PrimaryPaste()

		// Probe additional capability getters to ensure none panic on any target.
		_ = envSnap.CanPlayAudio()
		_ = envSnap.CanSpeak()
		_ = envSnap.CanRecognizeSpeech()
		_ = envSnap.CanLockPointer()
		_ = cx.CanWatchPointer()
		_ = envSnap.CanLookUp()
		_ = envSnap.CanQuickLook()
		_ = envSnap.CanRequestReview()
		_ = envSnap.CanUseGameServices()

		children := []core.Node{
			core.Text{TestID: "fallback-marker", Content: "Fallback contract"},
		}
		if !hasWebView {
			children = append(children, core.WebView{
				TestID:  "unsupported-web",
				Ref:     &webRef,
				Source:  core.WebSrc("https://example.com/fallback"),
				OnError: func(err error) { webErrs = append(webErrs, err) },
			})
		}
		return core.View{Children: children}
	}, startOpts...)

	if !app.Exists("id:fallback-marker") {
		t.Fatal("fallback contract view did not mount")
	}

	if primaryPaste && !primarySelection {
		t.Fatal("Env.PrimaryPaste is true where Env.PrimarySelection is false")
	}

	// Primary selection reads complete deterministically, empty where unsupported.
	app.Post(func() {
		scope.ReadPrimarySelection(func(text string) {
			primaryText = text
			primaryDone.Store(true)
		})
	})
	app.WaitUntil(2*time.Second, primaryDone.Load)
	if !primaryDone.Load() {
		t.Fatal("ReadPrimarySelection did not complete")
	}
	if !primarySelection && primaryText != "" {
		t.Fatalf("unsupported primary selection read %q, want empty", primaryText)
	}

	// DiskSpace must always complete deterministically (ErrDiskSpaceUnavailable when unconfigured headless).
	app.Post(func() {
		scope.DiskSpace(func(_ core.DiskSpace, err error) {
			diskErr = err
			diskDone.Store(true)
		})
	})
	app.WaitUntil(2*time.Second, diskDone.Load)
	if Target() == "" && !errors.Is(diskErr, core.ErrDiskSpaceUnavailable) {
		t.Fatalf("headless DiskSpace error = %v, want ErrDiskSpaceUnavailable", diskErr)
	}

	// RenderDrawing when CanRenderDrawings is false must fail deterministically with an error.
	if !canRender {
		app.Post(func() {
			d := core.NewDrawing(core.ApproxTextEngine{})
			d.SetFillColor(core.RGB(0xff0000)).FillRect(0, 0, 10, 10)
			scope.RenderDrawing(d, core.Size{Width: 10, Height: 10}, 1, func(_ image.Image, err error) {
				renderErr = err
				renderDone.Store(true)
			})
		})
		app.WaitUntil(2*time.Second, renderDone.Load)
		if renderErr == nil {
			t.Fatal("RenderDrawing succeeded when Env.CanRenderDrawings() is false; want deterministic error")
		}
	}

	// SignInWithApple when unavailable must complete with a deterministic error instead of hanging.
	if !canSignApple {
		app.Post(func() {
			scope.SignInWithApple(core.AppleSignInOptions{}, func(_ core.AppleCredential, err error) {
				appleErr = err
				appleDone.Store(true)
			})
		})
		app.WaitUntil(2*time.Second, appleDone.Load)
		if appleErr == nil {
			t.Fatal("SignInWithApple succeeded when Env.CanSignInWithApple() is false; want deterministic error")
		}
	}

	// Unsupported WebView snapshot must complete deterministically with an error rather than hanging.
	if !hasWebView {
		app.Post(func() {
			webRef.Snapshot(core.WebSnapshot{}, func(_ []byte, err error) {
				evalErr = err
				evalDone.Store(true)
			})
		})
		app.WaitUntil(2*time.Second, evalDone.Load)
		if evalErr == nil {
			t.Fatal("WebView.Snapshot succeeded when Env.HasWebView() is false; want deterministic error")
		}
		if len(webErrs) > 0 && !errors.Is(webErrs[0], errors.ErrUnsupported) && !strings.Contains(strings.ToLower(webErrs[0].Error()), "unsupported") {
			t.Fatalf("unsupported WebView error = %v, want unsupported error", webErrs[0])
		}
	}

	// Headless NoGPU profile must report SupportsGPU() == false cleanly.
	if Target() == "" && supportsGPU {
		t.Fatal("SupportsGPU() = true under NoGPU(), want false")
	}
}
