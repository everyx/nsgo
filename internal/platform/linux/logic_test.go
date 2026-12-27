//go:build linux && !android

package linux

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/gif"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/scrollbar"
)

func closeTo(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestKeyNamesMatchOnKeys(t *testing.T) {
	for _, c := range []struct {
		keyval uint32
		shift  bool
		want   string
	}{
		{'a', false, "a"}, {'A', false, "a"}, {'Z', false, "z"}, {'0', false, "0"}, {'9', false, "9"},
		{gdkF1, false, "f1"}, {gdkF1 + 23, false, "f24"},
		{gdkEscape, false, "escape"}, {gdkReturn, false, "enter"}, {gdkSpace, false, "space"},
		{gdkPageUp, false, "pageup"}, {gdkDown, false, "down"}, {gdkPrint, false, "printscreen"},
		{'?', true, "/"}, {'+', true, "="}, {'_', true, "-"},
		{0, false, ""},
		// Modifiers, Caps Lock and Menu: keyvals that are no characters.
		{0xffe1, false, ""}, {0xffe5, false, ""}, {0xff67, false, ""},
		// Unicode's keyvals, such as Georgian's, and the keypad's.
		{gdkUnicode | 0x10d0, false, "ა"},
		{0xff96, false, "left"}, {0xff95, false, "home"}, {0xff9e, false, "insert"}, {0xff9f, false, "delete"},
		{gdkKPAdd, false, "+"}, {0xffad, false, "-"}, {0xffaa, false, "*"}, {0xffaf, false, "/"}, {0xffae, false, "."},
	} {
		if got := keyName(c.keyval, c.shift); got != c.want {
			t.Errorf("keyName(0x%X, %v) = %q, want %q", c.keyval, c.shift, got, c.want)
		}
	}
}

// TestShiftedKeyNamesFollowTheLayout checks that a key pressed with Shift is named by what the active layout types there without it, and as on a US keyboard only when the layout does not say.
func TestShiftedKeyNamesFollowTheLayout(t *testing.T) {
	old := unshiftedKeyval
	t.Cleanup(func() { unshiftedKeyval = old })
	german := map[uint32]uint32{16: '7', 61: '-', 35: '+'} // by hardware keycode
	unshiftedKeyval = func(_ *window, keycode, _, _ uint32) (uint32, bool) {
		plain, ok := german[keycode]
		return plain, ok
	}
	for _, c := range []struct {
		keycode, keyval, state uint32
		want                   string
	}{
		{16, '/', gdkShift, "7"}, {61, '_', gdkShift, "-"}, {35, '*', gdkShift, "+"},
		{35, '+', 0, "+"}, {61, '?', gdkShift, "-"}, {99, '?', gdkShift, "/"}, {23, 0xff09, gdkShift, "tab"},
	} {
		if got := new(window).pressName(c.keycode, c.keyval, c.state); got != c.want {
			t.Errorf("keycode %d typing %#x with state %d is named %q, want %q", c.keycode, c.keyval, c.state, got, c.want)
		}
	}
}

func TestPortalTriggersUseXDGNames(t *testing.T) {
	for _, test := range []struct {
		key, want string
		ok        bool
	}{
		{"mod+shift+s", "CTRL+SHIFT+s", true},
		{"meta+alt+space", "LOGO+ALT+space", true},
		{"ctrl+f12", "CTRL+F12", true},
		{"ctrl+plus", "CTRL+plus", true},
		{"ctrl++", "CTRL+plus", true},
		{"shift++", "SHIFT+plus", true},
		{"ctrl+", "", false},
		{"pageup", "Page_Up", true},
		{"ctrl+shift+printscreen", "CTRL+SHIFT+Print", true},
		{"unknown+a", "", false},
		{"shift", "", false},
	} {
		got, ok := portalTrigger(test.key)
		if got != test.want || ok != test.ok {
			t.Errorf("portalTrigger(%q) = (%q, %v), want (%q, %v)", test.key, got, ok, test.want, test.ok)
		}
	}
}

func TestX11HotKeyUsesTheKeypadForLiteralPlus(t *testing.T) {
	if got, ok := hotKeyTrigger("mod++", "KP_Add"); !ok || got != "CTRL+KP_Add" {
		t.Fatalf("X11 trigger for mod++ = (%q, %v), want CTRL+KP_Add", got, ok)
	}
}

func TestPortalQuoteEscapesGVariantStrings(t *testing.T) {
	if got := portalQuote("a'b\\c"); got != "'a\\'b\\\\c'" {
		t.Fatalf("portalQuote = %q", got)
	}
}

func TestX11TriggerModifiers(t *testing.T) {
	mods, ok := x11TriggerModifiers([]string{"CTRL", "ALT", "SHIFT", "LOGO"})
	if !ok || mods != x11ControlMask|x11Mod1Mask|x11ShiftMask|x11Mod4Mask {
		t.Fatalf("x11TriggerModifiers = (%#x, %v)", mods, ok)
	}
	if _, ok := x11TriggerModifiers([]string{"NOPE"}); ok {
		t.Fatal("unknown X11 modifier was accepted")
	}
}

// TestX11ShortcutsIgnoreLocksGroupsAndButtons: a grabbed press matches its combination whatever locks, pointer buttons and XKB layout group its state also carries.
func TestX11ShortcutsIgnoreLocksGroupsAndButtons(t *testing.T) {
	x := &x11HotKeys{bindings: map[x11HotKey]uint32{{keycode: 45, modifiers: x11ControlMask | x11Mod1Mask}: 7}}
	press := func(kind int32, state, keycode uint32) (uint32, bool) {
		var ev [24]uint64 // sizeof(XEvent) on LP64
		p := unsafe.Pointer(&ev[0])
		*(*int32)(p) = kind
		*(*uint32)(unsafe.Add(p, 80)) = state
		*(*uint32)(unsafe.Add(p, 84)) = keycode
		return x.match(p)
	}
	const button1, group2 = 1 << 8, 1 << 13
	if id, ok := press(x11KeyPress, x11ControlMask|x11Mod1Mask|x11LockMask|x11Mod2Mask|button1|group2, 45); !ok || id != 7 {
		t.Errorf("a press with locks, a button and the second group = (%d, %v), want (7, true)", id, ok)
	}
	if _, ok := press(x11KeyPress, x11ControlMask|x11Mod1Mask|x11ShiftMask, 45); ok {
		t.Error("a press with Shift added matched Ctrl+Alt")
	}
	if _, ok := press(x11KeyPress+1, x11ControlMask|x11Mod1Mask, 45); ok {
		t.Error("a key release matched")
	}
}

func TestUnshiftedFindsTheTypingKey(t *testing.T) {
	if got := unshifted('?'); got != '/' {
		t.Fatalf("? types / on a US layout, got %q", got)
	}
	if got := unshifted('A'); got != 'A' {
		t.Fatalf("a letter stayed %q", got)
	}
}

func TestWindowIsComposingFollowsFocusedPreedit(t *testing.T) {
	w := &window{}
	if w.isComposing() {
		t.Fatal("window without focused field reported composing")
	}
	v := &view{kind: driver.KindInput}
	w.focus = v
	if w.isComposing() {
		t.Fatal("focused field without preedit reported composing")
	}
	v.preedit.Changed("ni", true)
	if !w.isComposing() {
		t.Fatal("focused field with active preedit did not report composing")
	}
	v.preedit.Reset()
	if w.isComposing() {
		t.Fatal("cleared preedit still reported composing")
	}
}

func TestSessionLocaleIsABCP47Tag(t *testing.T) {
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "de_DE.UTF-8@euro")
	t.Setenv("LANG", "fr_FR.UTF-8")
	if got := sessionLocale(); got != "de-DE" {
		t.Fatalf("locale = %q, want de-DE", got)
	}
}

func TestRightToLeftFollowsTheLanguage(t *testing.T) {
	for _, c := range []struct {
		locale string
		want   bool
	}{{"ar-SA", true}, {"he-IL", true}, {"fa", true}, {"en-US", false}, {"zh-CN", false}, {"", false}} {
		if got := rightToLeft(c.locale); got != c.want {
			t.Errorf("rightToLeft(%q) = %v, want %v", c.locale, got, c.want)
		}
	}
}

func TestPanActivation(t *testing.T) {
	if activates(driver.PanActivation{}, driver.Point{X: 5, Y: 5}) {
		t.Fatal("a short drag activated a pan")
	}
	if !activates(driver.PanActivation{}, driver.Point{X: 8, Y: 8}) {
		t.Fatal("a drag past the slop did not activate")
	}
	a := driver.PanActivation{ActiveOffsetX: 20, ActiveOffsetY: 40}
	if !activates(a, driver.Point{X: 25}) || activates(a, driver.Point{X: 10, Y: 10}) {
		t.Fatal("active offsets")
	}
	a.FailOffsetY = 30
	if !fails(a, driver.Point{Y: 50}) || fails(a, driver.Point{Y: 20}) {
		t.Fatal("fail offsets")
	}
	if rest(driver.EventPinch) != 1 || rest(driver.EventRotation) != 0 {
		t.Fatal("gesture rest values")
	}
}

func TestPanConsumesPressOnChildAfterDragEnd(t *testing.T) {
	origGetSource := gdkDeviceGetSource
	origQueueDraw := gtkWidgetQueueDraw
	origGetSurface := gtkNativeGetSurface
	gdkDeviceGetSource = func(uintptr) int32 { return gdkSourceTouchscreen }
	gtkWidgetQueueDraw = func(uintptr) {}
	gtkNativeGetSurface = func(uintptr) uintptr { return 0 }
	t.Cleanup(func() {
		gdkDeviceGetSource = origGetSource
		gtkWidgetQueueDraw = origQueueDraw
		gtkNativeGetSurface = origGetSurface
	})

	var events []driver.Event
	eng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
		Event: func(_ uint32, ev driver.Event) { events = append(events, ev) },
	})
	t.Cleanup(eng.Close)

	visible := driver.ViewStyle{Opacity: 1}
	row := &view{
		id:     1,
		kind:   driver.KindView,
		style:  new(visible),
		frame:  driver.Bounds{Size: driver.Size{Width: 400, Height: 200}},
		events: 1 << driver.EventPan,
		props:  &driver.ViewProps{PanActivation: driver.PanActivation{ActiveOffsetX: 10, FailOffsetY: 12}},
	}
	media := &view{
		id:     2,
		kind:   driver.KindView,
		parent: row,
		style:  new(visible),
		frame:  driver.Bounds{Origin: driver.Point{X: 20, Y: 20}, Size: driver.Size{Width: 300, Height: 160}},
		events: 1<<driver.EventPress | 1<<driver.EventPressDown | 1<<driver.EventPressUp,
	}
	row.children = []*view{media}

	w := &window{
		win:      1,
		surface:  2,
		kind:     driver.SurfaceWindow,
		engine:   eng,
		root:     row.id,
		views:    []*view{nil, row, media},
		animator: driver.NewAnimator(func(driver.Event) {}),
		ticking:  true,
	}
	handle := registerWindow(w)
	w.handle = handle
	t.Cleanup(func() { windowHandles.Delete(handle) })

	// Finger goes down on the wide media child, drags left past PanActivation,
	// lifts while still over the media child (GTK delivers drag-end before click released).
	start := driver.Point{X: 200, Y: 100}
	w.pointerDown(start, 1, 1, 0, 1)
	dragUpdateCallback(0, -30, 0, handle)
	dragEndCallback(0, -60, 0, handle)
	w.pointerUp(driver.Point{X: 140, Y: 100})

	for _, ev := range events {
		if ev.Kind == driver.EventPress {
			t.Fatalf("unexpected EventPress after active pan ended: %+v", ev)
		}
	}
	var sawPanEnded bool
	for _, ev := range events {
		if ev.Kind == driver.EventPan && ev.Phase == driver.GestureEnded {
			sawPanEnded = true
		}
	}
	if !sawPanEnded {
		t.Fatalf("expected EventPan GestureEnded, got events: %+v", events)
	}
}

func TestMixMovesOnlyThePropertiesAsked(t *testing.T) {
	from := driver.ViewStyle{Opacity: 0, Background: driver.RGB(0xff0000), BorderWidth: 0,
		Transform: driver.Transform{TranslateX: 0}, ShadowRadius: 0}
	to := driver.ViewStyle{Opacity: 1, Background: driver.RGB(0x0000ff), BorderWidth: 10,
		Transform: driver.Transform{TranslateX: 20}, ShadowRadius: 4}
	mixed := driver.MixStyles(from, to, 0.5, driver.TransitionOpacity|driver.TransitionBackground)
	if mixed.Opacity != 0.5 {
		t.Fatalf("opacity = %v", mixed.Opacity)
	}
	if mixed.Background != driver.RGBA(0x800080, 1) {
		t.Fatalf("background = %08x", mixed.Background)
	}
	if mixed.BorderWidth != 10 || mixed.Transform.TranslateX != 20 {
		t.Fatalf("untouched fields = %+v", mixed)
	}
	full := driver.MixStyles(from, to, 0.5, allProperties)
	if full.Transform.TranslateX != 10 || full.ShadowRadius != 2 {
		t.Fatalf("full mix = %+v", full)
	}
	same := driver.MixStyles(to, to, 0.5, allProperties)
	if same.Opacity != to.Opacity || same.Background != to.Background || same.BorderWidth != to.BorderWidth ||
		same.Transform.TranslateX != to.Transform.TranslateX {
		t.Fatalf("unchanged = %+v, want %+v", same, to)
	}
}

func TestImageDensityFromTheURI(t *testing.T) {
	for _, c := range []struct {
		uri  string
		want float64
	}{
		{"logo.png", 1}, {"logo@2x.png", 2}, {"/images/logo@1.5x.png", 1.5},
		{"logo@3X.png", 1}, {"logo@2.png", 1}, {"logo@x.png", 1}, {"logo@-2x.png", 1},
		{"logo@0x.png", 1}, {"logo@+2x.png", 1}, {"logo@infx.png", 1}, {"logo@nanx.png", 1},
		{"logo@1e-45x.png", 1}, {"logo@2xfoo.png", 1}, {"flag@infx@2x.png", 2}, {"a/b@2x", 2},
	} {
		if got := density(c.uri); got != c.want {
			t.Errorf("density(%q) = %g, want %g", c.uri, got, c.want)
		}
	}
}

func TestImageFitModes(t *testing.T) {
	w := &window{}
	s := &imageSlot{src: driver.ImageSource{}, pic: &picture{width: 400, height: 200}}
	r := rect{x: 5, w: 100, h: 100}
	fit := func(mode driver.ResizeMode, pos driver.ObjectPosition, s *imageSlot) rect {
		return w.fit(&view{image: &driver.ImageConfig{ResizeMode: mode, Position: pos}}, s, r)
	}
	if dst := fit(driver.Stretch, driver.ObjectPosition{}, s); dst != r {
		t.Fatalf("stretch = %+v", dst)
	}
	if dst := fit(driver.Contain, driver.ObjectPosition{}, s); dst != (rect{x: 5, y: 25, w: 100, h: 50}) {
		t.Fatalf("contain = %+v", dst)
	}
	if dst := fit(driver.Cover, driver.ObjectPosition{}, s); dst != (rect{x: -45, w: 200, h: 100}) {
		t.Fatalf("cover = %+v", dst)
	}
	if dst := fit(driver.Cover, driver.ObjectPosition{X: core.PositionEnd}, s); dst != (rect{x: -95, w: 200, h: 100}) {
		t.Fatalf("cover at the right = %+v", dst)
	}
	if dst := fit(driver.Center, driver.ObjectPosition{}, s); dst != (rect{x: -145, y: -50, w: 400, h: 200}) {
		t.Fatalf("center of a large picture = %+v", dst)
	}
	if dst := fit(driver.ScaleDown, driver.ObjectPosition{}, s); dst != (rect{x: 5, y: 25, w: 100, h: 50}) {
		t.Fatalf("scale-down of a large picture = %+v", dst)
	}
	small := &imageSlot{src: driver.ImageSource{}, pic: &picture{width: 40, height: 20}}
	if dst := fit(driver.ScaleDown, driver.ObjectPosition{}, small); dst != (rect{x: 35, y: 40, w: 40, h: 20}) {
		t.Fatalf("scale-down = %+v", dst)
	}
	small.src.URI = "logo@2x.png"
	if dst := fit(driver.Center, driver.ObjectPosition{}, small); dst != (rect{x: 45, y: 45, w: 20, h: 10}) {
		t.Fatalf("center @2x = %+v", dst)
	}
	small.src.Size = driver.Size{Width: 80, Height: 40}
	if dst := fit(driver.Center, driver.ObjectPosition{Y: core.PositionStart}, small); dst != (rect{x: 15, w: 80, h: 40}) {
		t.Fatalf("center with size at the top = %+v", dst)
	}
}

func TestImageFadesIn(t *testing.T) {
	s := &imageSlot{}
	now := time.Now()
	if got := s.alpha(now); got != 1 {
		t.Fatalf("alpha without a fade = %v", got)
	}
	s.fadeAt, s.fade = now, 200*time.Millisecond
	if got := s.alpha(now.Add(50 * time.Millisecond)); got != 0.25 {
		t.Fatalf("alpha a quarter in = %v", got)
	}
	if got := s.alpha(now.Add(time.Second)); got != 1 {
		t.Fatalf("alpha after = %v", got)
	}
}

func TestHitFindsTheTopmostMatchAndSkipsHiddenViews(t *testing.T) {
	visible := driver.ViewStyle{Opacity: 1}
	below := &view{id: 2, kind: driver.KindView, style: new(visible), frame: driver.Bounds{Size: driver.Size{Width: 50, Height: 50}}}
	above := &view{id: 3, kind: driver.KindView, style: new(visible), frame: driver.Bounds{Origin: driver.Point{X: 20}, Size: driver.Size{Width: 50, Height: 50}}}
	root := &view{id: 1, kind: driver.KindView, style: new(visible), frame: driver.Bounds{Size: driver.Size{Width: 100, Height: 100}}, children: []*view{below, above}}
	all := func(*view) bool { return true }
	if got := hit(root, driver.Point{X: 30, Y: 30}, all); got != above {
		t.Fatalf("hit = %p, want the later child %p", got, above)
	}
	above.ownStyle().Opacity = 0
	if got := hit(root, driver.Point{X: 30, Y: 30}, all); got != below {
		t.Fatalf("zero-opacity child = %p, want %p", got, below)
	}
	above.ownStyle().Opacity = 1
	above.ownStyle().Hidden = true
	if got := hit(root, driver.Point{X: 30, Y: 30}, all); got != below {
		t.Fatalf("hidden child = %p, want %p", got, below)
	}
	if got := hit(root, driver.Point{X: 300, Y: 300}, all); got != nil {
		t.Fatalf("outside = %+v", got)
	}
	scroll := &view{id: 4, kind: driver.KindScroll, style: new(visible), frame: driver.Bounds{Size: driver.Size{Width: 100, Height: 100}},
		offset: driver.Point{Y: 40}, children: []*view{{
			id: 5, kind: driver.KindView, style: new(visible), frame: driver.Bounds{Origin: driver.Point{Y: 60}, Size: driver.Size{Width: 20, Height: 20}},
		}}}
	if got := hit(scroll, driver.Point{X: 10, Y: 30}, all); got == nil || got.id != 5 {
		t.Fatalf("scrolled hit = %+v", got)
	}
}

func TestScrollsAtReturnsTheScrollViewsAroundAPoint(t *testing.T) {
	visible := driver.ViewStyle{Opacity: 1}
	inner := &view{id: 3, kind: driver.KindScroll, style: new(visible), frame: driver.Bounds{Origin: driver.Point{X: 10, Y: 10}, Size: driver.Size{Width: 50, Height: 50}}}
	outer := &view{id: 2, kind: driver.KindScroll, style: new(visible), frame: driver.Bounds{Size: driver.Size{Width: 100, Height: 100}}, children: []*view{inner}}
	root := &view{id: 1, kind: driver.KindView, style: new(visible), frame: driver.Bounds{Size: driver.Size{Width: 100, Height: 100}}, children: []*view{outer}}
	got := scrollsAt(root, driver.Point{X: 30, Y: 30}, nil)
	if len(got) != 2 || got[0] != outer || got[1] != inner {
		t.Fatalf("scrollsAt = %v", got)
	}
	if got := scrollsAt(root, driver.Point{X: 300}, nil); len(got) != 0 {
		t.Fatalf("outside = %v", got)
	}
}

// TestScrollsAtPassesThroughViewsThatTakeNoPointer turns the wheel over
// views that let the pointer through, as a DataTable's body and overlays
// do: the scroll view they cover is still the one under it.
func TestScrollsAtPassesThroughViewsThatTakeNoPointer(t *testing.T) {
	visible := driver.ViewStyle{Opacity: 1}
	area := driver.Bounds{Size: driver.Size{Width: 100, Height: 100}}
	at := driver.Point{X: 30, Y: 30}
	scroll := &view{id: 2, kind: driver.KindScroll, style: new(visible), frame: area}
	body := &view{id: 3, kind: driver.KindView, style: new(visible), frame: area,
		props: &driver.ViewProps{PointerEvents: driver.PointerEventsNone}}
	overlay := &view{id: 4, kind: driver.KindView, style: new(visible), frame: area,
		props: &driver.ViewProps{PointerEvents: driver.PointerEventsBoxNone}}
	root := &view{id: 1, kind: driver.KindView, style: new(visible), frame: area, children: []*view{scroll, body, overlay}}
	if got := scrollsAt(root, at, nil); len(got) != 1 || got[0] != scroll {
		t.Fatalf("scrollsAt through views that take no pointer = %v, want the scroll view", got)
	}
	// A view that takes the pointer keeps the wheel from what it covers.
	overlay.ownProps().PointerEvents = driver.PointerEventsAuto
	if got := scrollsAt(root, at, nil); len(got) != 0 {
		t.Fatalf("scrollsAt under a view that takes the pointer = %v", got)
	}
	// Naming the scroll view as ScrollTarget hands scrolls over the overlay to it.
	overlay.ownProps().ScrollTarget = scroll.id
	if got := scrollsAt(root, at, nil); len(got) != 1 || got[0] != scroll {
		t.Fatalf("scrollsAt with ScrollTarget = %v, want [%v]", got, scroll)
	}
}

// TestBarAtPassesThroughViewsThatTakeNoPointer grabs the bar of a scroll
// view under the views that let the pointer through.
func TestBarAtPassesThroughViewsThatTakeNoPointer(t *testing.T) {
	visible := driver.ViewStyle{Opacity: 1}
	area := driver.Bounds{Size: driver.Size{Width: 100, Height: 100}}
	scroll := &view{id: 2, kind: driver.KindScroll, style: new(visible), frame: area,
		size: driver.Size{Width: 100, Height: 300}}
	body := &view{id: 3, kind: driver.KindView, style: new(visible), frame: area,
		props: &driver.ViewProps{PointerEvents: driver.PointerEventsNone}}
	overlay := &view{id: 4, kind: driver.KindView, style: new(visible), frame: area,
		props: &driver.ViewProps{PointerEvents: driver.PointerEventsBoxNone}}
	root := &view{id: 1, kind: driver.KindView, style: new(visible), frame: area, children: []*view{scroll, body, overlay}}
	at := driver.Point{X: 95, Y: 40}
	if got, local := barAt(root, at); got != scroll || local != at {
		t.Fatalf("barAt = %v at %v, want the scroll view at %v", got, local, at)
	}
	overlay.ownProps().PointerEvents = driver.PointerEventsAuto
	if got, _ := barAt(root, at); got != nil {
		t.Fatalf("barAt under a view that takes the pointer = %v", got)
	}
}

func TestBackgroundIsTheNearestOpaqueAncestor(t *testing.T) {
	root := &view{id: 1, style: &driver.ViewStyle{Background: driver.RGB(0x112233)}}
	clear := &view{id: 2, parent: root}
	colored := &view{id: 3, parent: clear, style: &driver.ViewStyle{Background: driver.RGB(0x445566)}}
	if got := background(colored); got != driver.RGB(0x445566) {
		t.Fatalf("background = %08x", got)
	}
	if got := background(clear); got != driver.RGB(0x112233) {
		t.Fatalf("inherited background = %08x", got)
	}
	if got := background(nil); got != driver.RGB(0xffffff) {
		t.Fatalf("default background = %08x", got)
	}
}

func TestSurfaceBoundsAddsAncestorsAndScrollOffsets(t *testing.T) {
	root := &view{id: 1, kind: driver.KindView, frame: driver.Bounds{Origin: driver.Point{X: 10, Y: 20},
		Size: driver.Size{Width: 200, Height: 200}}, offset: driver.Point{X: 3, Y: 4}}
	child := &view{id: 2, kind: driver.KindView, parent: root, frame: driver.Bounds{Origin: driver.Point{X: 5, Y: 6},
		Size: driver.Size{Width: 30, Height: 40}}}
	w := &window{root: 1, views: []*view{nil, root, child}}
	b, ok := w.surfaceBounds(child)
	if !ok || b != (driver.Bounds{Origin: driver.Point{X: 12, Y: 22}, Size: driver.Size{Width: 30, Height: 40}}) {
		t.Fatalf("surfaceBounds = %+v, %v", b, ok)
	}
	if _, ok := w.surfaceBounds(&view{id: 9}); ok {
		t.Fatal("a detached view reported bounds")
	}
}

func TestMenuKeysSkipEditingRolesAndKeepTheFirst(t *testing.T) {
	w := &window{chrome: chrome{keys: map[string]menuRef{}}}
	w.menuKeys([]driver.MenuEntry{
		{Role: driver.MenuCopy},
		{Label: "Save", Shortcut: "mod+s"},
		{Label: "Save again", Shortcut: "mod+s"},
		{Label: "Disabled", Shortcut: "mod+d", Disabled: true},
		{Label: "Quit", Role: driver.MenuQuit},
	})
	if len(w.chrome.keys) != 2 {
		t.Fatalf("keys = %v", w.chrome.keys)
	}
	if ref := w.chrome.keys["mod+s"]; ref.id != 0 {
		t.Fatalf("mod+s = %+v", ref)
	}
	if ref, ok := w.chrome.keys["alt+f4"]; !ok || ref.role != driver.MenuQuit {
		t.Fatalf("the role's shortcut = %+v, %v", ref, ok)
	}
	if _, ok := w.chrome.keys["mod+c"]; ok {
		t.Fatal("an editing role bound its shortcut")
	}
}

func TestMenuShortcutsLeaveFieldsTheirKeys(t *testing.T) {
	w := &window{chrome: chrome{keys: map[string]menuRef{}}}
	w.menuKeys([]driver.MenuEntry{
		{Label: "Run", Shortcut: "mod+r", NotInText: true},
		{Role: driver.MenuUndo, ID: 7},
	})
	if ref := w.chrome.keys["mod+r"]; !ref.notInText {
		t.Fatalf("mod+r = %+v", ref)
	}
	if ref, ok := w.chrome.keys["mod+z"]; !ok || ref.id != 7 || ref.role != driver.MenuUndo {
		t.Fatalf("mod+z = %+v, %v", ref, ok)
	}
	w.focus = &view{}
	if w.menuShortcut("mod+r") {
		t.Fatal("the menu took a focused field's key")
	}
	if w.menuShortcut("mod+z") {
		t.Fatal("the menu took an editing role shortcut while a field had focus")
	}
}

// TestMenuKeysOfTheNewEditingRoles checks that Paste and Match Style, which no field handles the key of, takes its shortcut from the menu, Delete leaves its own to the field, and neither has a shortcut of its own off macOS.
func TestMenuKeysOfTheNewEditingRoles(t *testing.T) {
	w := &window{chrome: chrome{keys: map[string]menuRef{}}}
	w.menuKeys([]driver.MenuEntry{{Role: driver.MenuPasteAndMatchStyle}, {Role: driver.MenuDelete},
		{Role: driver.MenuPasteAndMatchStyle, Shortcut: "ctrl+shift+v"}, {Role: driver.MenuDelete, Shortcut: "delete"}})
	if ref, ok := w.chrome.keys["ctrl+shift+v"]; !ok || ref.role != driver.MenuPasteAndMatchStyle {
		t.Errorf("ctrl+shift+v = %+v, %v; want Paste and Match Style", ref, ok)
	}
	if len(w.chrome.keys) != 1 {
		t.Errorf("keys = %+v, want ctrl+shift+v alone", w.chrome.keys)
	}
}

func TestMenuHelpers(t *testing.T) {
	for _, r := range []driver.MenuRole{driver.MenuAbout, driver.MenuHide, driver.MenuHideOthers, driver.MenuShowAll,
		driver.MenuServices, driver.MenuBringAllToFront} {
		if !driver.MenuRoleUnsupported(r, driver.OSLinux, false) {
			t.Errorf("%v is supported", r)
		}
	}
	if driver.MenuRoleUnsupported(driver.MenuQuit, driver.OSLinux, false) || driver.MenuRoleUnsupported(driver.MenuCopy, driver.OSLinux, false) {
		t.Fatal("a supported role is unsupported")
	}
	for _, speaks := range []bool{false, true} {
		speechAs(t, speaks)
		if driver.MenuRoleUnsupported(driver.MenuStartSpeaking, driver.OSLinux, speaks) == speaks || driver.MenuRoleUnsupported(driver.MenuStopSpeaking, driver.OSLinux, speaks) == speaks {
			t.Errorf("with speech %v, the Speech items are unsupported: %v", speaks, !speaks)
		}
	}
	if got := shortcutOf(&driver.MenuEntry{Role: driver.MenuQuit}); got != "alt+f4" {
		t.Fatalf("quit shortcut = %q", got)
	}
	if got := shortcutOf(&driver.MenuEntry{Role: driver.MenuQuit, Shortcut: "mod+q"}); got != "mod+q" {
		t.Fatalf("given shortcut = %q", got)
	}
}

func TestEntryStyleCarriesTheTextStyle(t *testing.T) {
	v := &view{id: 4, editorNum: 4, input: &driver.InputConfig{Style: driver.TextStyle{
		Font:  driver.Font{Family: "Noto Sans", Size: 15, Weight: driver.FontWeightBold, Italic: true},
		Color: driver.RGB(0x123456), Align: driver.TextAlignEnd, LetterSpacing: 2.5,
	}, PlaceholderColor: driver.RGB(0xff0000), SelectionColor: driver.RGB(0x00ff00)}}
	css := entryStyle(v)
	for _, want := range []string{"transparent", "#nsgo-input-4 > *:not(popover):not(selection):not(placeholder)", "#nsgo-input-4 > text > *:not(popover):not(selection):not(placeholder)", "placeholder", "rgba(255,0,0,1.000)", "selection { background-color: rgba(0,255,0,0.302)", "caret-color: rgba(0,255,0", `font-family: "Noto Sans"`, "font-size: 15.000px", "font-weight: 700",
		"font-style: italic", "#nsgo-input-4-hint { letter-spacing: 2.500px", "rgba(18,52,86"} {
		if !strings.Contains(css, want) {
			t.Errorf("CSS lacks %q:\n%s", want, css)
		}
	}
}

// TestEntryStyleCarriesTheLineHeight checks that a text view and its placeholder take the line height and the font, and that a field's one line does not (#310).
func TestEntryStyleCarriesTheLineHeight(t *testing.T) {
	v := &view{id: 4, editorNum: 4, input: &driver.InputConfig{Multiline: true, Style: driver.TextStyle{Font: driver.Font{Size: 15}, LineHeight: 25.5}}}
	css := entryStyle(v)
	for _, want := range []string{"#nsgo-input-4-hint { padding", "#nsgo-input-4-hint { font-size: 15.000px", "#nsgo-input-4-hint { line-height: 25.500px; }"} {
		if !strings.Contains(css, want) {
			t.Errorf("CSS lacks %q:\n%s", want, css)
		}
	}
	v.ownInput().Multiline = false
	if css := entryStyle(v); strings.Contains(css, "line-height") {
		t.Errorf("a field's CSS sets a line height:\n%s", css)
	}
}

// TestMultilineEditorBounds checks that a multiline input's scrolled window
// fills the padding box while a single-line entry stays at the content box (#1598).
func TestMultilineEditorBounds(t *testing.T) {
	pad := driver.Edges{Top: 18, Right: 20, Bottom: 20, Left: 12}
	content := driver.Bounds{Origin: driver.Point{X: 13, Y: 19}, Size: driver.Size{Width: 266, Height: 160}}
	in := driver.InputConfig{Multiline: true, Padding: pad, Content: content}
	want := driver.Bounds{Origin: driver.Point{X: 1, Y: 1}, Size: driver.Size{Width: 298, Height: 198}}
	if got := editorBounds(&in); got != want {
		t.Errorf("multiline editorBounds = %+v, want padding box %+v", got, want)
	}
	in.Multiline = false
	if got := editorBounds(&in); got != content {
		t.Errorf("single-line editorBounds = %+v, want content box %+v", got, content)
	}
}

func TestHistoryKeysStepThroughAPage(t *testing.T) {
	for _, c := range []struct {
		keyval, state uint32
		want          int
	}{
		{gdkLeft, gdkAlt, -1}, {gdkKPRight, gdkAlt, 1}, {gdkBack, 0, -1}, {gdkForward, 0, 1},
		{gdkLeft, 0, 0}, {gdkLeft, gdkAlt | gdkShift, 0}, {gdkBack, gdkControl, 0},
		// Lock keys do not count.
		{gdkLeft, gdkAlt | 1<<1, -1},
	} {
		if got := historyKey(c.keyval, c.state); got != c.want {
			t.Errorf("historyKey(0x%X, 0x%X) = %d, want %d", c.keyval, c.state, got, c.want)
		}
	}
}

func TestMediaErrorsKeepTheFirstLine(t *testing.T) {
	gst := "Error from element /GstPlayBin3:playbin3/GstDecodebin3:decodebin3-0: " +
		"Your GStreamer installation is missing a plug-in.\n" +
		"Your GStreamer installation is missing a plug-in.\n" +
		"../gstdecodebin3.c(3258): mq_slot_check_reconfiguration (): /GstPlayBin3\n" +
		"No suitable plugins found"
	if got := mediaError(gst); !strings.HasPrefix(got, "Your GStreamer installation is missing a plug-in. No") ||
		strings.Contains(got, "\n") {
		t.Errorf("mediaError = %q", got)
	}
	if got := mediaError("Resource not found."); got != "Resource not found." {
		t.Errorf("mediaError = %q", got)
	}
}

func TestVideoFitModes(t *testing.T) {
	for mode, want := range map[driver.ResizeMode]int32{
		driver.Cover: gtkContentFitCover, driver.Contain: gtkContentFitContain,
		driver.Stretch: gtkContentFitFill, driver.Center: gtkContentFitScaleDown,
	} {
		if got := contentFit(mode); got != want {
			t.Errorf("contentFit(%d) = %d, want %d", mode, got, want)
		}
	}
}

func TestAStatusReadsItsWholeText(t *testing.T) {
	text := func(s string) *view { return &view{kind: driver.KindText, plain: s} }
	changed := text("3")
	hidden := text("hidden")
	hidden.ownStyle().Hidden = true
	status := &view{kind: driver.KindView, props: &driver.ViewProps{Role: driver.RoleStatus}, children: []*view{
		text("Saved"), {kind: driver.KindView, children: []*view{changed, text("files")}},
		{kind: driver.KindImage, props: &driver.ViewProps{Label: "done"}}, hidden,
	}}
	if got := statusText(status); got != "Saved 3 files done" {
		t.Errorf("a status reads %q", got)
	}
	status.ownProps().Label = "Saving"
	if got := statusText(status); got != "Saving" {
		t.Errorf("a labelled status reads %q", got)
	}
	if got := statusText(text("1 item")); got != "1 item" {
		t.Errorf("a status text reads %q", got)
	}
}

// TestMenuShowsNoMacRolesNorEmptySubmenus checks which entries the GTK menu shows: neither macOS's roles, nor the Speech items where nothing speaks, nor a Help holder with no items, nor a submenu none of whose items it shows.
func TestMenuShowsNoMacRolesNorEmptySubmenus(t *testing.T) {
	for _, speech := range []bool{false, true} {
		speechAs(t, speech)
		for _, c := range []struct {
			e    driver.MenuEntry
			want bool
		}{
			{driver.MenuEntry{Label: "Copy", Role: driver.MenuCopy}, true},
			{driver.MenuEntry{Role: driver.MenuStartSpeaking}, speech},
			{driver.MenuEntry{Role: driver.MenuServices, Items: []driver.MenuEntry{{Label: "Mine", ID: 1}}}, false},
			{driver.MenuEntry{Label: "Help", Role: driver.MenuHelpMenu}, false},
			{driver.MenuEntry{Label: "Help", Role: driver.MenuHelpMenu, Items: []driver.MenuEntry{{Label: "Docs", ID: 1}}}, true},
			{driver.MenuEntry{Label: "Speech", Items: []driver.MenuEntry{{Role: driver.MenuStartSpeaking}, {Separator: true}, {Role: driver.MenuStopSpeaking}}}, speech},
			{driver.MenuEntry{Label: "Empty"}, true},
		} {
			if got := shown(&c.e); got != c.want {
				t.Errorf("with speech %v, shown(%+v) = %v, want %v", speech, c.e, got, c.want)
			}
		}
	}
}

// speechAs has the backend say speech is available, or not, for the rest of the test.
func speechAs(t *testing.T, ok bool) {
	t.Helper()
	was := speakAvailable
	speakAvailable = func() bool { return ok }
	t.Cleanup(func() { speakAvailable = was })
}

// TestStartSpeakingReadsTheSelection checks what Start Speaking reads of a field: the characters GTK's offsets select, in either order, which are not bytes, or the whole text without a selection.
func TestStartSpeakingReadsTheSelection(t *testing.T) {
	for _, c := range []struct {
		text       string
		start, end int
		want       string
	}{
		{"hello world", 6, 11, "world"},
		{"hello world", 3, 3, "hello world"},
		{"日本語のテキスト", 4, 8, "テキスト"},
		{"日本語のテキスト", 3, 0, "日本語"},
		{"a😀b", 1, 2, "😀"},
		{"abc", 1, 9, "bc"},
	} {
		if got := speechText(c.text, c.start, c.end); got != c.want {
			t.Errorf("speechText(%q, %d, %d) = %q, want %q", c.text, c.start, c.end, got, c.want)
		}
	}
}

// TestTitleBarDoubleClickFollowsGTK maps gtk-titlebar-double-click's values to what GTK 4's header bars do with them.
func TestTitleBarDoubleClickFollowsGTK(t *testing.T) {
	for setting, want := range map[string]titleBarAction{
		"": titleBarToggleMaximize, "toggle-maximize": titleBarToggleMaximize,
		"toggle-maximize-horizontally": titleBarToggleMaximize, "toggle-maximize-vertically": titleBarToggleMaximize,
		"minimize": titleBarMinimize, "lower": titleBarLower, "none": titleBarNone, "menu": titleBarShowMenu,
	} {
		if got := titleBarDoubleClickAction(setting); got != want {
			t.Errorf("titleBarDoubleClickAction(%q) = %d, want %d", setting, got, want)
		}
	}
}

func TestWindowResizeEdge(t *testing.T) {
	size := driver.Size{Width: 800, Height: 600}
	cases := []struct {
		name       string
		at         driver.Point
		wantEdge   int32
		wantCursor string
		wantOK     bool
	}{
		{"center", driver.Point{X: 400, Y: 300}, 0, "", false},
		{"just inside left", driver.Point{X: 10, Y: 300}, 0, "", false},
		{"top-left corner", driver.Point{X: 2, Y: 10}, gdkSurfaceEdgeNorthWest, "nw-resize", true},
		{"top-right corner", driver.Point{X: 790, Y: 2}, gdkSurfaceEdgeNorthEast, "ne-resize", true},
		{"bottom-left corner", driver.Point{X: 10, Y: 598}, gdkSurfaceEdgeSouthWest, "sw-resize", true},
		{"bottom-right corner", driver.Point{X: 798, Y: 592}, gdkSurfaceEdgeSouthEast, "se-resize", true},
		{"north edge", driver.Point{X: 400, Y: 2}, gdkSurfaceEdgeNorth, "n-resize", true},
		{"south edge", driver.Point{X: 400, Y: 598}, gdkSurfaceEdgeSouth, "s-resize", true},
		{"west edge", driver.Point{X: 2, Y: 300}, gdkSurfaceEdgeWest, "w-resize", true},
		{"east edge", driver.Point{X: 798, Y: 300}, gdkSurfaceEdgeEast, "e-resize", true},
		{"outside", driver.Point{X: -1, Y: 300}, 0, "", false},
	}
	for _, tc := range cases {
		edge, cur, ok := windowResizeEdge(tc.at, size)
		if ok != tc.wantOK || edge != tc.wantEdge || cur != tc.wantCursor {
			t.Errorf("%s (%+v): got (%d, %q, %v), want (%d, %q, %v)", tc.name, tc.at, edge, cur, ok, tc.wantEdge, tc.wantCursor, tc.wantOK)
		}
	}
	if _, _, ok := windowResizeEdge(driver.Point{X: 1, Y: 1}, driver.Size{}); ok {
		t.Error("zero-size window reported a resize edge")
	}
}

func TestResizeEdgeGating(t *testing.T) {
	prevMax := gtkWindowIsMaximized
	prevFull := gtkWindowIsFullscreen
	prevW := gtkWidgetGetWidth
	prevH := gtkWidgetGetHeight
	t.Cleanup(func() {
		gtkWindowIsMaximized = prevMax
		gtkWindowIsFullscreen = prevFull
		gtkWidgetGetWidth = prevW
		gtkWidgetGetHeight = prevH
	})

	var maximized, fullscreen int32
	gtkWindowIsMaximized = func(uintptr) int32 { return maximized }
	gtkWindowIsFullscreen = func(uintptr) int32 { return fullscreen }
	gtkWidgetGetWidth = func(uintptr) int32 { return 800 }
	gtkWidgetGetHeight = func(uintptr) int32 { return 600 }

	newWin := func() *window {
		return &window{
			win:     1,
			surface: 2,
			kind:    driver.SurfaceWindow,
			chrome:  chrome{titleBar: driver.TitleBarHidden},
		}
	}
	east := driver.Point{X: 798, Y: 300}

	w := newWin()
	if edge, cur, ok := w.resizeEdge(east); !ok || edge != gdkSurfaceEdgeEast || cur != "e-resize" {
		t.Fatalf("resizable TitleBarHidden: got (%d, %q, %v), want (%d, %q, true)", edge, cur, ok, gdkSurfaceEdgeEast, "e-resize")
	}

	w = newWin()
	w.chrome.titleBar = driver.TitleBarDefault
	if _, _, ok := w.resizeEdge(east); ok {
		t.Error("TitleBarDefault reported a resize edge")
	}

	w = newWin()
	w.chrome.constraints.NoResize = true
	if _, _, ok := w.resizeEdge(east); ok {
		t.Error("NoResize window reported a resize edge")
	}

	w = newWin()
	w.chrome.constraints = driver.WindowConstraints{MinWidth: 800, MaxWidth: 800, MinHeight: 600, MaxHeight: 600}
	if _, _, ok := w.resizeEdge(east); ok {
		t.Error("fixed min==max window reported a resize edge")
	}

	w = newWin()
	w.chrome.constraints = driver.WindowConstraints{MinWidth: 800, MaxWidth: 800}
	if _, _, ok := w.resizeEdge(east); !ok {
		t.Error("single-axis constrained window should still allow resize handles")
	}

	w = newWin()
	maximized = 1
	if _, _, ok := w.resizeEdge(east); ok {
		t.Error("maximized window reported a resize edge")
	}
	maximized = 0

	w = newWin()
	w.chrome.fullScreen = true
	if _, _, ok := w.resizeEdge(east); ok {
		t.Error("chrome.fullScreen window reported a resize edge")
	}

	w = newWin()
	fullscreen = 1
	if _, _, ok := w.resizeEdge(east); ok {
		t.Error("gtkWindowIsFullscreen window reported a resize edge")
	}
	fullscreen = 0

	w = newWin()
	w.transparent = true
	if _, _, ok := w.resizeEdge(east); ok {
		t.Error("transparent window reported a resize edge")
	}

	w = newWin()
	w.embedded = true
	if _, _, ok := w.resizeEdge(east); ok {
		t.Error("embedded window reported a resize edge")
	}

	w = newWin()
	w.kind = driver.SurfacePanel
	if _, _, ok := w.resizeEdge(east); ok {
		t.Error("panel surface reported a resize edge")
	}
}

func TestWindowResizeInputPrecedence(t *testing.T) {
	prevMax := gtkWindowIsMaximized
	prevFull := gtkWindowIsFullscreen
	prevW := gtkWidgetGetWidth
	prevH := gtkWidgetGetHeight
	prevNative := gtkWidgetGetNative
	prevSurf := gtkNativeGetSurface
	prevBeginResize := gdkToplevelBeginResize
	prevDevSrc := gdkDeviceGetSource
	prevEvType := gdkEventGetEventType
	prevEvPos := gdkEventGetPosition
	prevSurfXform := gtkNativeGetSurfaceTransform
	prevComputePt := gtkWidgetComputePoint
	prevBtn := gdkButtonEventGetButton
	prevEvDev := gdkEventGetDevice
	prevEvState := gdkEventGetModifierState
	prevPick := gtkWidgetPick
	prevQueueDraw := gtkWidgetQueueDraw
	t.Cleanup(func() {
		gtkWindowIsMaximized = prevMax
		gtkWindowIsFullscreen = prevFull
		gtkWidgetGetWidth = prevW
		gtkWidgetGetHeight = prevH
		gtkWidgetGetNative = prevNative
		gtkNativeGetSurface = prevSurf
		gdkToplevelBeginResize = prevBeginResize
		gdkDeviceGetSource = prevDevSrc
		gdkEventGetEventType = prevEvType
		gdkEventGetPosition = prevEvPos
		gtkNativeGetSurfaceTransform = prevSurfXform
		gtkWidgetComputePoint = prevComputePt
		gdkButtonEventGetButton = prevBtn
		gdkEventGetDevice = prevEvDev
		gdkEventGetModifierState = prevEvState
		gtkWidgetPick = prevPick
		gtkWidgetQueueDraw = prevQueueDraw
	})

	const (
		mouseDev uintptr = 10
		touchDev uintptr = 11
		gdkSurf  uintptr = 99
	)
	gtkWindowIsMaximized = func(uintptr) int32 { return 0 }
	gtkWindowIsFullscreen = func(uintptr) int32 { return 0 }
	gtkWidgetGetWidth = func(uintptr) int32 { return 800 }
	gtkWidgetGetHeight = func(uintptr) int32 { return 600 }
	gtkWidgetGetNative = func(uintptr) uintptr { return 55 }
	gtkNativeGetSurface = func(uintptr) uintptr { return gdkSurf }
	gtkNativeGetSurfaceTransform = func(_ uintptr, sx, sy *float64) { *sx, *sy = 0, 0 }
	gtkWidgetComputePoint = func(_, _ uintptr, in, out *graphenePoint) int32 { *out = *in; return 1 }
	gtkWidgetPick = func(uintptr, float64, float64, int32) uintptr { return 2 }
	gtkWidgetQueueDraw = func(uintptr) {}
	gdkDeviceGetSource = func(dev uintptr) int32 {
		if dev == touchDev {
			return gdkSourceTouchscreen
		}
		return 0
	}

	type resizeCall struct {
		surface uintptr
		edge    int32
		device  uintptr
		button  int32
		x, y    float64
	}
	var resizes []resizeCall
	gdkToplevelBeginResize = func(surface uintptr, edge int32, device uintptr, button int32, x, y float64, _ uint32) {
		resizes = append(resizes, resizeCall{surface, edge, device, button, x, y})
	}

	var events []driver.Event
	eng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
		Event: func(_ uint32, ev driver.Event) { events = append(events, ev) },
	})
	t.Cleanup(eng.Close)

	visible := driver.ViewStyle{Opacity: 1}
	scroll := &view{
		id:    1,
		kind:  driver.KindScroll,
		style: new(visible),
		frame: driver.Bounds{Size: driver.Size{Width: 800, Height: 600}},
		size:  driver.Size{Width: 800, Height: 2000},
	}
	focused := &view{
		id:     2,
		kind:   driver.KindInput,
		parent: scroll,
		style:  new(visible),
		frame:  driver.Bounds{Origin: driver.Point{X: 20, Y: 20}, Size: driver.Size{Width: 200, Height: 40}},
	}
	popover := &view{
		id:     3,
		kind:   driver.KindView,
		parent: scroll,
		style:  new(visible),
		frame:  driver.Bounds{Origin: driver.Point{X: 20, Y: 100}, Size: driver.Size{Width: 200, Height: 100}},
		events: 1<<driver.EventPressOutside | 1<<driver.EventTouch | 1<<driver.EventMouseDown,
	}
	scroll.children = []*view{focused, popover}

	w := &window{
		win:       1,
		surface:   2,
		kind:      driver.SurfaceWindow,
		chrome:    chrome{titleBar: driver.TitleBarHidden},
		engine:    eng,
		root:      scroll.id,
		views:     []*view{nil, scroll, focused, popover},
		focus:     focused,
		heldMouse: true,
		animator:  driver.NewAnimator(func(driver.Event) {}),
		ticking:   true,
	}

	// Verify the east edge overlaps the scrollbar grab strip so this exercises precedence.
	east := driver.Point{X: 798, Y: 300}
	if !scroll.bar().Contains(east) {
		t.Fatalf("expected scroll bar to contain east edge %+v", east)
	}

	// 1. Mouse button 1 on the east edge starts WM resize before scrollbar, focus, pressOutside, or fingers.
	gtkNativeGetSurfaceTransform = func(_ uintptr, sx, sy *float64) { *sx, *sy = 14, 12 }
	w.pointerDown(east, 1, mouseDev, 0, 1)
	gtkNativeGetSurfaceTransform = func(_ uintptr, sx, sy *float64) { *sx, *sy = 0, 0 }
	if len(resizes) == 1 && (resizes[0].x != 812 || resizes[0].y != 312) {
		t.Errorf("resize from (%v, %v), want the GDK surface's (812, 312), whose shadow is 14 by 12", resizes[0].x, resizes[0].y)
	}
	if len(resizes) != 1 || resizes[0].edge != gdkSurfaceEdgeEast || resizes[0].button != 1 || resizes[0].device != mouseDev {
		t.Fatalf("resizes = %+v, want 1 east mouse resize", resizes)
	}
	if w.barDrag != nil {
		t.Fatal("scrollbar drag started on resize edge")
	}
	if w.focus != focused {
		t.Fatal("resize press blurred focused entry")
	}
	if !w.pressConsumed || w.pressedDown {
		t.Fatalf("pressConsumed=%v pressedDown=%v, want true/false", w.pressConsumed, w.pressedDown)
	}
	if len(events) != 0 {
		t.Fatalf("dispatched events on resize press = %+v, want none", events)
	}
	if _, ok := w.fingers.Up(east); ok {
		t.Fatal("resize press leaked an active finger in w.fingers")
	}

	// 2. Touch device and X11 touch events do not call gdk_toplevel_begin_resize with button=1.
	resizes = nil
	gdkEventGetEventType = func(uintptr) int32 { return gdkButtonPress }
	if w.beginWindowResize(1, touchDev, east) {
		t.Fatal("beginWindowResize accepted a touch device")
	}
	gdkEventGetEventType = func(uintptr) int32 { return gdkTouchBegin }
	w.currentEvent = 1
	if w.beginWindowResize(1, mouseDev, east) {
		t.Fatal("beginWindowResize accepted a gdkTouchBegin event")
	}
	w.currentEvent = 0
	if w.beginWindowResize(3, mouseDev, east) {
		t.Fatal("beginWindowResize accepted button 3")
	}
	if len(resizes) != 0 {
		t.Fatalf("unexpected resizes for touch/button3: %+v", resizes)
	}

	// 3. shield intercepts button-1 mouse presses on the resize edge before mouseButtonDown.
	var evType int32 = gdkButtonPress
	var evPos = east
	var evBtn uint32 = 1
	var evDev = mouseDev
	gdkEventGetEventType = func(uintptr) int32 { return evType }
	gdkEventGetPosition = func(_ uintptr, x, y *float64) int32 { *x, *y = float64(evPos.X), float64(evPos.Y); return 1 }
	gdkButtonEventGetButton = func(uintptr) uint32 { return evBtn }
	gdkEventGetDevice = func(uintptr) uintptr { return evDev }
	gdkEventGetModifierState = func(uintptr) uint32 { return 0 }

	events = nil
	resizes = nil
	if !w.shield(1) {
		t.Fatal("shield did not intercept resize-edge press")
	}
	if len(resizes) != 1 || resizes[0].edge != gdkSurfaceEdgeEast {
		t.Fatalf("shield resizes = %+v, want 1 east resize", resizes)
	}
	if len(w.mouseHeld) != 0 || len(events) != 0 {
		t.Fatalf("shield resize leaked mouseHeld=%v events=%+v", w.mouseHeld, events)
	}

	// 4. shield lets interior button-1 presses reach mouseButtonDown normally.
	evPos = driver.Point{X: 100, Y: 150}
	resizes = nil
	if w.shield(1) {
		t.Fatal("shield unexpectedly consumed interior press")
	}
	if len(resizes) != 0 {
		t.Fatalf("interior press triggered resize: %+v", resizes)
	}
	if _, held := w.mouseHeld[driver.MouseButtonLeft]; !held {
		t.Fatal("interior press did not record held left mouse button")
	}
	if len(events) == 0 || events[0].Kind != driver.EventInputModality || events[0].Count != driver.ModalityPointer {
		t.Fatalf("interior press events = %+v, want leading pointer EventInputModality", events)
	}
}

func TestResizeEdgeCursorPrecedence(t *testing.T) {
	prevMax := gtkWindowIsMaximized
	prevFull := gtkWindowIsFullscreen
	prevW := gtkWidgetGetWidth
	prevH := gtkWidgetGetHeight
	prevSetName := gtkWidgetSetCursorFromName
	prevSetCur := gtkWidgetSetCursor
	prevXY := pangoLayoutXyToIndex
	t.Cleanup(func() {
		gtkWindowIsMaximized = prevMax
		gtkWindowIsFullscreen = prevFull
		gtkWidgetGetWidth = prevW
		gtkWidgetGetHeight = prevH
		gtkWidgetSetCursorFromName = prevSetName
		gtkWidgetSetCursor = prevSetCur
		pangoLayoutXyToIndex = prevXY
	})

	cstrString := func(p *byte) string {
		if p == nil {
			return ""
		}
		var b []byte
		for i := 0; ; i++ {
			c := *(*byte)(unsafe.Add(unsafe.Pointer(p), i))
			if c == 0 {
				return string(b)
			}
			b = append(b, c)
		}
	}

	var maximized int32
	gtkWindowIsMaximized = func(uintptr) int32 { return maximized }
	gtkWindowIsFullscreen = func(uintptr) int32 { return 0 }
	gtkWidgetGetWidth = func(uintptr) int32 { return 800 }
	gtkWidgetGetHeight = func(uintptr) int32 { return 600 }
	pangoLayoutXyToIndex = func(_ uintptr, _, _ int32, index, trailing *int32) int32 {
		*index, *trailing = 1, 0
		return 1
	}

	cursors := map[uintptr]string{}
	gtkWidgetSetCursorFromName = func(widget uintptr, name *byte) {
		cursors[widget] = cstrString(name)
	}
	gtkWidgetSetCursor = func(uintptr, uintptr) {}

	root := &view{
		id:     1,
		widget: 101,
		kind:   driver.KindView,
		style:  &driver.ViewStyle{Opacity: 1, Cursor: driver.CursorCrosshair},
		frame:  driver.Bounds{Size: driver.Size{Width: 800, Height: 600}},
	}
	child := &view{
		id:     2,
		widget: 102,
		kind:   driver.KindView,
		parent: root,
		style:  &driver.ViewStyle{Opacity: 1, Cursor: driver.CursorPointer},
		frame:  driver.Bounds{Origin: driver.Point{X: 400, Y: 0}, Size: driver.Size{Width: 400, Height: 300}},
	}
	text := &view{
		id:     3,
		widget: 103,
		kind:   driver.KindText,
		parent: root,
		style:  &driver.ViewStyle{Opacity: 1, Cursor: driver.CursorHelp},
		frame:  driver.Bounds{Origin: driver.Point{X: 400, Y: 300}, Size: driver.Size{Width: 400, Height: 300}},
		text:   &textLayout{text: "link", layout: 1},
		spans:  []driver.TextSpan{{Start: 0, End: 4, Cursor: driver.CursorGrab}},
	}
	root.children = []*view{child, text}

	w := &window{
		win:       1,
		surface:   100,
		kind:      driver.SurfaceWindow,
		chrome:    chrome{titleBar: driver.TitleBarHidden},
		root:      root.id,
		views:     []*view{nil, root, child, text},
		pointerIn: true,
	}
	h := registerWindow(w)
	w.handle = h
	t.Cleanup(func() { windowHandles.Delete(h) })

	w.setCursor(root)
	w.setCursor(child)
	w.setCursor(text)

	// Views' widgets never carry a cursor: the surface shows the one under
	// the pointer, as GTK's picking stops at the surface.
	viewCursors := func() bool {
		for _, v := range []*view{root, child, text} {
			if _, ok := cursors[v.widget]; ok {
				return true
			}
		}
		return false
	}

	// 1. Inside child: shows child's cursor.
	w.lastPointer = driver.Point{X: 600, Y: 150}
	w.updatePointerCursor()
	if cursors[w.surface] != "pointer" {
		t.Fatalf("inside child: surface=%q", cursors[w.surface])
	}

	// 2. East edge over child: the surface shows the resize cursor.
	w.lastPointer = driver.Point{X: 798, Y: 150}
	w.updatePointerCursor()
	if cursors[w.surface] != "e-resize" {
		t.Fatalf("east edge over child: surface=%q", cursors[w.surface])
	}

	// 3. A view's cursor changing does not clobber the active resize cursor.
	w.setCursor(child)
	w.updatePointerCursor()
	if cursors[w.surface] != "e-resize" {
		t.Fatalf("setCursor clobbered resize cursor: got %q, want e-resize", cursors[w.surface])
	}

	// 4. Move off edge onto text span: the span cursor wins over the text's style.
	w.lastPointer = driver.Point{X: 600, Y: 450}
	w.updatePointerCursor()
	if w.cursorText != text || cursors[w.surface] != "grab" {
		t.Fatalf("on text span: surface=%q cursorText=%v", cursors[w.surface], w.cursorText)
	}

	// 5. Move onto east edge over text span: resize cursor wins and span cursor is suppressed.
	w.lastPointer = driver.Point{X: 798, Y: 450}
	w.updatePointerCursor()
	if w.cursorText != nil || cursors[w.surface] != "e-resize" {
		t.Fatalf("east edge over text span: surface=%q cursorText=%v", cursors[w.surface], w.cursorText)
	}

	// 6. Maximizing while resting on the edge restores the span cursor.
	maximized = 1
	w.updatePointerCursor()
	if w.cursorText != text || cursors[w.surface] != "grab" {
		t.Fatalf("maximized on edge: surface=%q cursorText=%v", cursors[w.surface], w.cursorText)
	}

	// 7. Unmaximize back to resize cursor, then leave the window.
	maximized = 0
	w.updatePointerCursor()
	if cursors[w.surface] != "e-resize" {
		t.Fatalf("unmaximized on edge: surface=%q", cursors[w.surface])
	}
	leaveCallback(0, h)
	if w.cursorText != nil {
		t.Fatalf("after leave: cursorText=%v", w.cursorText)
	}
	if viewCursors() {
		t.Fatalf("a view's widget got a cursor: %v", cursors)
	}
}

func TestUpdatePointerCursorMirrorsGrabbedDescendant(t *testing.T) {
	prevMax := gtkWindowIsMaximized
	prevFull := gtkWindowIsFullscreen
	prevW := gtkWidgetGetWidth
	prevH := gtkWidgetGetHeight
	prevSetName := gtkWidgetSetCursorFromName
	prevSetCur := gtkWidgetSetCursor
	prevGetCur := gtkWidgetGetCursor
	t.Cleanup(func() {
		gtkWindowIsMaximized = prevMax
		gtkWindowIsFullscreen = prevFull
		gtkWidgetGetWidth = prevW
		gtkWidgetGetHeight = prevH
		gtkWidgetSetCursorFromName = prevSetName
		gtkWidgetSetCursor = prevSetCur
		gtkWidgetGetCursor = prevGetCur
	})

	cstrString := func(p *byte) string {
		if p == nil {
			return ""
		}
		var b []byte
		for i := 0; ; i++ {
			c := *(*byte)(unsafe.Add(unsafe.Pointer(p), i))
			if c == 0 {
				return string(b)
			}
			b = append(b, c)
		}
	}

	gtkWindowIsMaximized = func(uintptr) int32 { return 0 }
	gtkWindowIsFullscreen = func(uintptr) int32 { return 0 }
	gtkWidgetGetWidth = func(uintptr) int32 { return 800 }
	gtkWidgetGetHeight = func(uintptr) int32 { return 600 }

	widgetNames := map[uintptr]string{}
	widgetHandles := map[uintptr]uintptr{}
	nextHandle := uintptr(900)
	gtkWidgetSetCursorFromName = func(widget uintptr, name *byte) {
		s := cstrString(name)
		widgetNames[widget] = s
		if s == "" {
			widgetHandles[widget] = 0
		} else {
			nextHandle++
			widgetHandles[widget] = nextHandle
		}
	}
	gtkWidgetGetCursor = func(widget uintptr) uintptr {
		return widgetHandles[widget]
	}
	gtkWidgetSetCursor = func(widget, cur uintptr) {
		widgetHandles[widget] = cur
		if cur == 0 {
			widgetNames[widget] = ""
		}
	}

	root := &view{
		id:     1,
		widget: 101,
		kind:   driver.KindView,
		style:  &driver.ViewStyle{Opacity: 1, Cursor: driver.CursorGrab},
		frame:  driver.Bounds{Size: driver.Size{Width: 800, Height: 600}},
	}
	w := &window{
		win:         1,
		surface:     100,
		kind:        driver.SurfaceWindow,
		root:        root.id,
		views:       []*view{nil, root},
		pointerIn:   true,
		lastPointer: driver.Point{X: 400, Y: 300},
	}

	// Normal hover: only w.surface gets the cursor.
	w.updatePointerCursor()
	if widgetNames[w.surface] != "grab" || widgetHandles[root.widget] != 0 {
		t.Fatalf("hover: surface=%q rootHandle=%d", widgetNames[w.surface], widgetHandles[root.widget])
	}

	// Button press on a targetable non-native descendant mirrors w.surface's cursor onto it.
	w.setGrabCursorWidget(root.widget)
	if widgetHandles[root.widget] == 0 || widgetHandles[root.widget] != widgetHandles[w.surface] {
		t.Fatalf("press mirror: rootHandle=%d surfaceHandle=%d", widgetHandles[root.widget], widgetHandles[w.surface])
	}

	// Drag transitions CursorGrab -> CursorGrabbing on both w.surface and the grabbed descendant.
	root.ownStyle().Cursor = driver.CursorGrabbing
	w.updatePointerCursor()
	if widgetNames[w.surface] != "grabbing" || widgetNames[root.widget] != "grabbing" {
		t.Fatalf("drag: surface=%q root=%q, want both grabbing", widgetNames[w.surface], widgetNames[root.widget])
	}

	// Button release clears the descendant's cursor so it inherits from w.surface again.
	w.clearGrabCursorWidget()
	if w.grabCursorWidget != 0 || widgetHandles[root.widget] != 0 {
		t.Fatalf("release: grab=%d rootHandle=%d, want 0", w.grabCursorWidget, widgetHandles[root.widget])
	}

	// Closing overlay returns w.surface to CursorAuto (nil) without leaving any cursor behind.
	root.ownStyle().Cursor = driver.CursorAuto
	w.updatePointerCursor()
	if widgetNames[w.surface] != "" || widgetHandles[w.surface] != 0 || widgetHandles[root.widget] != 0 {
		t.Fatalf("after auto: surface=%q/%d root=%d", widgetNames[w.surface], widgetHandles[w.surface], widgetHandles[root.widget])
	}
}

func TestSelectableTextCursorFollowsGlyphs(t *testing.T) {
	prevSetName := gtkWidgetSetCursorFromName
	prevSetCur := gtkWidgetSetCursor
	prevXY := pangoLayoutXyToIndex
	t.Cleanup(func() {
		gtkWidgetSetCursorFromName = prevSetName
		gtkWidgetSetCursor = prevSetCur
		pangoLayoutXyToIndex = prevXY
	})

	cstrString := func(p *byte) string {
		if p == nil {
			return ""
		}
		var b []byte
		for i := 0; ; i++ {
			c := *(*byte)(unsafe.Add(unsafe.Pointer(p), i))
			if c == 0 {
				return string(b)
			}
			b = append(b, c)
		}
	}

	// Glyphs occupy x in [0, 100): [0, 50) plain ("plain "), [50, 100) link ("link").
	// x >= 100 is blank trailing space inside the wider text box.
	pangoLayoutXyToIndex = func(_ uintptr, x, _ int32, index, trailing *int32) int32 {
		px := float64(x) / pangoScale
		switch {
		case px >= 0 && px < 50:
			*index, *trailing = 2, 0
			return 1
		case px >= 50 && px < 100:
			*index, *trailing = 7, 0
			return 1
		default:
			return 0
		}
	}

	cursors := map[uintptr]string{}
	gtkWidgetSetCursorFromName = func(widget uintptr, name *byte) {
		cursors[widget] = cstrString(name)
	}
	gtkWidgetSetCursor = func(uintptr, uintptr) {}

	area := &view{
		id:     1,
		widget: 101,
		kind:   driver.KindView,
		props:  &driver.ViewProps{SelectionArea: true},
		style:  &driver.ViewStyle{Opacity: 1},
		frame:  driver.Bounds{Size: driver.Size{Width: 400, Height: 200}},
	}
	text := &view{
		id:     2,
		widget: 102,
		kind:   driver.KindText,
		parent: area,
		events: 1 << driver.EventPress,
		style:  &driver.ViewStyle{Opacity: 1},
		frame:  driver.Bounds{Origin: driver.Point{X: 10, Y: 10}, Size: driver.Size{Width: 300, Height: 30}},
		text:   &textLayout{text: "plain link", layout: 1},
		spans: []driver.TextSpan{
			{Start: 0, End: 6},
			{Start: 6, End: 10, Link: true, Cursor: driver.CursorPointer},
		},
	}
	attach := &view{
		id:     3,
		widget: 103,
		kind:   driver.KindView,
		parent: text,
		style:  &driver.ViewStyle{Opacity: 1},
		frame:  driver.Bounds{Origin: driver.Point{X: 10, Y: 5}, Size: driver.Size{Width: 20, Height: 20}},
	}
	text.children = []*view{attach}
	button := &view{
		id:     4,
		widget: 104,
		kind:   driver.KindView,
		parent: area,
		events: 1 << driver.EventPress,
		style:  &driver.ViewStyle{Opacity: 1},
		frame:  driver.Bounds{Origin: driver.Point{X: 10, Y: 60}, Size: driver.Size{Width: 120, Height: 30}},
	}
	btnText := &view{
		id:     5,
		widget: 105,
		kind:   driver.KindText,
		parent: button,
		props:  &driver.ViewProps{Selectable: driver.SelectableOn},
		style:  &driver.ViewStyle{Opacity: 1},
		frame:  driver.Bounds{Size: driver.Size{Width: 120, Height: 30}},
		text:   &textLayout{text: "Copy", layout: 1},
	}
	button.children = []*view{btnText}
	nonSel := &view{
		id:     6,
		widget: 106,
		kind:   driver.KindText,
		parent: area,
		props:  &driver.ViewProps{Selectable: driver.SelectableOff},
		style:  &driver.ViewStyle{Opacity: 1},
		frame:  driver.Bounds{Origin: driver.Point{X: 10, Y: 100}, Size: driver.Size{Width: 200, Height: 30}},
		text:   &textLayout{text: "plain", layout: 1},
	}
	area.children = []*view{text, button, nonSel}

	w := &window{
		win:       1,
		surface:   100,
		kind:      driver.SurfaceWindow,
		root:      area.id,
		views:     []*view{nil, area, text, attach, button, btnText, nonSel},
		pointerIn: true,
	}

	// 1. Over plain glyphs of selectable text: shows I-beam.
	w.lastPointer = driver.Point{X: 45, Y: 25}
	w.updatePointerCursor()
	if cursors[w.surface] != "text" || w.cursorText != text {
		t.Fatalf("over plain glyphs: surface=%q cursorText=%v, want text", cursors[w.surface], w.cursorText)
	}

	// 2. Over trailing blank space inside the same text box: restores default arrow.
	w.lastPointer = driver.Point{X: 200, Y: 25}
	w.updatePointerCursor()
	if cursors[w.surface] != "" || w.cursorText != nil {
		t.Fatalf("over trailing blank space: surface=%q cursorText=%v, want empty", cursors[w.surface], w.cursorText)
	}

	// 3. Over link span glyphs: span cursor wins over I-beam.
	w.lastPointer = driver.Point{X: 80, Y: 25}
	w.updatePointerCursor()
	if cursors[w.surface] != "pointer" || w.cursorText != text {
		t.Fatalf("over link glyphs: surface=%q cursorText=%v, want pointer", cursors[w.surface], w.cursorText)
	}

	// 4. Over inline attachment child inside text: does not leak I-beam.
	w.lastPointer = driver.Point{X: 25, Y: 20}
	w.updatePointerCursor()
	if cursors[w.surface] != "" || w.cursorText != nil {
		t.Fatalf("over inline attachment: surface=%q cursorText=%v, want empty", cursors[w.surface], w.cursorText)
	}

	// 5. Explicit Cursor on the text itself wins over automatic I-beam.
	text.ownStyle().Cursor = driver.CursorHelp
	w.setCursor(text)
	w.lastPointer = driver.Point{X: 45, Y: 25}
	w.updatePointerCursor()
	if cursors[w.surface] != "help" || w.cursorText != nil {
		t.Fatalf("explicit text cursor: surface=%q cursorText=%v, want help", cursors[w.surface], w.cursorText)
	}
	text.ownStyle().Cursor = driver.CursorAuto
	w.setCursor(text)

	// 6. Text inside a pressable button stays default arrow even with SelectableOn.
	w.lastPointer = driver.Point{X: 30, Y: 75}
	w.updatePointerCursor()
	if cursors[w.surface] != "" || w.cursorText != nil {
		t.Fatalf("text in pressable button: surface=%q cursorText=%v, want empty", cursors[w.surface], w.cursorText)
	}

	// 7. SelectableOff text inside SelectionArea stays default arrow.
	w.lastPointer = driver.Point{X: 30, Y: 115}
	w.updatePointerCursor()
	if cursors[w.surface] != "" || w.cursorText != nil {
		t.Fatalf("SelectableOff text: surface=%q cursorText=%v, want empty", cursors[w.surface], w.cursorText)
	}

	// 7b. Text that is fully transparent, as a list waiting to show, is
	// not under the pointer: no I-beam over its glyphs.
	text.ownStyle().Opacity = 0
	w.lastPointer = driver.Point{X: 45, Y: 25}
	w.updatePointerCursor()
	if cursors[w.surface] != "" || w.cursorText != nil {
		t.Fatalf("transparent text: surface=%q cursorText=%v, want empty", cursors[w.surface], w.cursorText)
	}
	text.ownStyle().Opacity = 1

	// 8. areaAt marks onLink only over link glyphs, not plain text, trailing space, or attachments.
	if gotArea, onLink := w.areaAt(driver.Point{X: 45, Y: 25}); gotArea != area || onLink {
		t.Fatalf("areaAt over plain glyphs = (%v, %v), want (area, false)", gotArea, onLink)
	}
	if gotArea, onLink := w.areaAt(driver.Point{X: 80, Y: 25}); gotArea != area || !onLink {
		t.Fatalf("areaAt over link glyphs = (%v, %v), want (area, true)", gotArea, onLink)
	}
	if gotArea, onLink := w.areaAt(driver.Point{X: 150, Y: 25}); gotArea != area || onLink {
		t.Fatalf("areaAt over trailing blank space = (%v, %v), want (area, false)", gotArea, onLink)
	}
	if gotArea, onLink := w.areaAt(driver.Point{X: 25, Y: 20}); gotArea != area || onLink {
		t.Fatalf("areaAt over inline attachment = (%v, %v), want (area, false)", gotArea, onLink)
	}
}

func TestTextPressUsesDrawnGlyphs(t *testing.T) {
	prevXY := pangoLayoutXyToIndex
	prevIdle := gIdleAdd
	t.Cleanup(func() {
		pangoLayoutXyToIndex = prevXY
		gIdleAdd = prevIdle
	})
	// This window has no handle, as those of other tests: what they left queued is not its own.
	loopWork.start(cbRun, 0)
	idle := make(chan struct{}, 1)
	gIdleAdd = func(uintptr, uintptr) uint32 {
		select {
		case idle <- struct{}{}:
		default:
		}
		return 1
	}

	const content = "link mid link"
	// Glyphs occupy x in [0, 120) of the content: [0, 30) "link ",
	// [30, 90) "mid ", [90, 120) "link". Pango returns 0 outside the glyphs
	// while still writing the nearest character, which here is inside the
	// leading or trailing link.
	pangoLayoutXyToIndex = func(_ uintptr, x, y int32, index, trailing *int32) int32 {
		px, py := float64(x)/pangoScale, float64(y)/pangoScale
		*trailing = 0
		switch {
		case py < 0 || py >= 20:
			*index = 0
			return 0
		case px < 0:
			*index = 0
			return 0
		case px >= 120:
			*index = int32(len(content) - 1)
			return 0
		case px < 30:
			*index = 0
			return 1
		case px < 90:
			*index = 5
			return 1
		default:
			*index = 9
			return 1
		}
	}

	var events []driver.Event
	eng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
		Event: func(_ uint32, ev driver.Event) { events = append(events, ev) },
	})
	t.Cleanup(eng.Close)

	spans := []driver.TextSpan{
		{Start: 0, End: 4, Link: true},
		{Start: 4, End: 9},
		{Start: 9, End: 13, Link: true},
	}
	text := &view{
		id:      1,
		kind:    driver.KindText,
		events:  1<<driver.EventPress | 1<<driver.EventLongPress,
		props:   &driver.ViewProps{DelayLongPress: time.Millisecond},
		style:   &driver.ViewStyle{Opacity: 1},
		content: driver.Bounds{Origin: driver.Point{X: 20}, Size: driver.Size{Width: 300, Height: 20}},
		frame:   driver.Bounds{Size: driver.Size{Width: 340, Height: 20}},
		text:    &textLayout{text: content, layout: 1},
		spans:   spans,
	}
	w := &window{
		engine: eng,
		root:   text.id,
		views:  []*view{nil, text},
	}
	pressIndex := func(at driver.Point) int {
		t.Helper()
		events = nil
		w.press(at)
		if len(events) != 1 || events[0].Kind != driver.EventPress || events[0].ID != text.id {
			t.Fatalf("press at %v dispatched %+v, want one EventPress on %d", at, events, text.id)
		}
		return events[0].Index
	}
	longPressIndex := func(at driver.Point) int {
		t.Helper()
		events = nil
		select {
		case <-idle:
		default:
		}
		w.startLongPress(at)
		select {
		case <-idle:
		case <-time.After(time.Second):
			t.Fatalf("long press at %v did not post", at)
		}
		w.runTasks()
		if len(events) != 1 || events[0].Kind != driver.EventLongPress || events[0].ID != text.id {
			t.Fatalf("long press at %v dispatched %+v, want one EventLongPress on %d", at, events, text.id)
		}
		return events[0].Index
	}

	for _, tc := range []struct {
		name string
		x    driver.Points
		want int
		hits bool
	}{
		{"left of leading link", 5, -1, false},
		{"inside leading link", 30, 0, true},
		{"inside plain text", 70, 5, false},
		{"inside trailing link", 120, 9, true},
		{"right of trailing link", 160, -1, false},
	} {
		at := driver.Point{X: tc.x, Y: 10}
		l := text.text.(*textLayout)
		if got := l.glyphAt(at.X-text.content.Origin.X, at.Y-text.content.Origin.Y); got != tc.want {
			t.Errorf("glyphAt %s at x=%v = %d, want %d", tc.name, tc.x, got, tc.want)
		}
		if tc.hits {
			if got := pressIndex(at); got != tc.want {
				t.Errorf("press %s at x=%v: Index = %d, want %d", tc.name, tc.x, got, tc.want)
			}
			if got := longPressIndex(at); got != tc.want {
				t.Errorf("long press %s at x=%v: Index = %d, want %d", tc.name, tc.x, got, tc.want)
			}
		} else {
			events = nil
			w.press(at)
			if len(events) != 0 {
				t.Errorf("press %s at x=%v outside link spans dispatched %+v, want pass-through", tc.name, tc.x, events)
			}
			if got := w.hitEvent(at, driver.EventLongPress); got != nil {
				t.Errorf("hitEvent(EventLongPress) %s at x=%v = %v, want nil", tc.name, tc.x, got)
			}
		}
	}
	if driver.PressesAt(spans, -1) {
		t.Error("PressesAt(-1) = true, want false outside glyphs")
	}
	if !driver.PressesAt(spans, 0) || !driver.PressesAt(spans, 9) || driver.PressesAt(spans, 5) {
		t.Error("PressesAt does not identify the link spans")
	}
}

func TestTextDecorationAndContentBounds(t *testing.T) {
	l := &textLayout{
		width:  60,
		height: 18,
		under:  []rect{{x: 0, y: -3, w: 60, h: 24}},
		over: []decorationLine{
			{x: 0, y: 28, w: 60, t: 4, style: driver.DecorationSolid},
			{x: 0, y: 24, w: 60, t: 3, style: driver.DecorationDouble},
			{x: 0, y: -5, w: 60, t: 3, style: driver.DecorationWavy},
			{x: 0, y: -5, w: 60, t: 3, style: driver.DecorationZigzag},
		},
	}
	dec, ok := l.decorationBounds(4, 6)
	if !ok {
		t.Fatal("decorationBounds reported no decorations")
	}
	// Zigzag at y=6-5=1 with amp=3, miter=0.75 and AA=1 reaches top <= -4 (wavy reaches -3);
	// solid at y=6+28=34 with t=4 and AA=1 reaches bottom >= 39.
	if dec.y > -4 || dec.y+dec.h < 39 || dec.x > 2 || dec.x+dec.w < 66 {
		t.Fatalf("decorationBounds = %+v, want top <= -4, bottom >= 39, left <= 2, right >= 66", dec)
	}
	// Sub-1pt zigzag keeps a 1pt amplitude floor plus miter and AA padding.
	_, zy0, _, zy1 := (decorationLine{x: 0, y: 10, w: 20, t: 0.7, style: driver.DecorationZigzag}).bounds()
	if zy0 > 8 || zy1 < 12.7 {
		t.Fatalf("sub-1pt zigzag vertical bounds = [%v, %v], want <= 8 and >= 12.7", zy0, zy1)
	}
	cb := l.contentBounds(4, 6, 60, 18)
	if cb.y > dec.y || cb.y+cb.h < dec.y+dec.h || cb.x > dec.x || cb.x+cb.w < dec.x+dec.w {
		t.Fatalf("contentBounds = %+v, want to cover decorationBounds %+v", cb, dec)
	}
	// Empty over reports false.
	if _, ok := (&textLayout{width: 40, height: 16}).decorationBounds(0, 0); ok {
		t.Fatal("decorationBounds reported true for empty over")
	}
}

type noopPreparedText struct{}

func (noopPreparedText) Measure(driver.Points) driver.Size    { return driver.Size{} }
func (noopPreparedText) Layout(driver.Size) driver.TextLayout { return noopPreparedText{} }
func (noopPreparedText) Release()                             {}

// wheelPlatform is noopPlatform recording the view that takes the wheel.
type wheelPlatform struct {
	noopPlatform
	id atomic.Uint32
}

func (p *wheelPlatform) Mount(b *driver.MountBatch) {
	for _, it := range b.Items {
		if it.Kind == driver.ItemEvents && it.Events.Has(driver.EventWheel) {
			p.id.Store(uint32(it.ID))
		}
	}
}

// startWheelEngine starts an engine whose app is one view whose OnWheel uses every event, as a test's made-up view taking the wheel needs the engine to answer, and returns that view's node ID, which the test's view takes.
func startWheelEngine(t *testing.T, opts engine.Options) (*engine.Engine, driver.NodeID) {
	t.Helper()
	p := &wheelPlatform{}
	eng := engine.Start(p, func(*core.Scope) core.Node {
		return core.View{OnWheel: func(core.WheelEvent) bool { return true }}
	}, opts)
	t.Cleanup(eng.Close)
	eng.Sync()
	id := driver.NodeID(p.id.Load())
	if id == 0 {
		t.Fatal("no view takes the wheel")
	}
	return eng, id
}

// placeViews returns the views indexed by their IDs, as a window keeps them.
func placeViews(vs ...*view) []*view {
	var out []*view
	for _, v := range vs {
		for len(out) <= int(v.id) {
			out = append(out, nil)
		}
		out[v.id] = v
	}
	return out
}

// TestModifierKeyUnderRestingPointerMovesHover holds a modifier key pressed
// or released under a resting pointer to a mouse move with the modifiers
// after the change: GDK's state at a press is before the key and at a
// release still holds it, as the test host and GTK report it.
func TestModifierKeyUnderRestingPointerMovesHover(t *testing.T) {
	prevRoot := gtkWidgetGetRoot
	gtkWidgetGetRoot = func(uintptr) uintptr { return 0 }
	t.Cleanup(func() { gtkWidgetGetRoot = prevRoot })
	var events []driver.Event
	eng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
		Event: func(_ uint32, ev driver.Event) {
			if ev.Kind == driver.EventMouseMove {
				events = append(events, ev)
			}
		},
	})
	t.Cleanup(eng.Close)
	visible := driver.ViewStyle{Opacity: 1}
	root := &view{
		id: 1, kind: driver.KindView, style: new(visible),
		events: 1 << driver.EventMouseMove,
		frame:  driver.Bounds{Size: driver.Size{Width: 200, Height: 100}},
	}
	w := &window{
		engine:      eng,
		root:        root.id,
		views:       []*view{nil, root},
		pointerIn:   true,
		lastPointer: driver.Point{X: 50, Y: 50},
	}
	h := registerWindow(w)
	w.handle = h
	t.Cleanup(func() { windowHandles.Delete(h) })

	const ctrlL, shiftL = 0xffe3, 0xffe1
	const controlCode, shiftCode = 37, 50
	expect := func(want driver.Modifiers) {
		t.Helper()
		got := events
		events = nil
		if len(got) != 1 || got[0].ID != root.id || got[0].Modifiers != want {
			t.Fatalf("modifier move = %+v, want one EventMouseMove with %+v", got, want)
		}
	}
	keyPressedCallback(0, ctrlL, controlCode, 0, h)
	expect(driver.Modifiers{Control: true})
	keyReleasedCallback(0, ctrlL, controlCode, gdkControl, h)
	expect(driver.Modifiers{})

	keyPressedCallback(0, shiftL, shiftCode, 0, h)
	expect(driver.Modifiers{Shift: true})
	keyPressedCallback(0, ctrlL, controlCode, gdkShift, h)
	expect(driver.Modifiers{Control: true, Shift: true})
	keyReleasedCallback(0, ctrlL, controlCode, gdkControl|gdkShift, h)
	expect(driver.Modifiers{Shift: true})
	keyReleasedCallback(0, shiftL, shiftCode, gdkShift, h)
	expect(driver.Modifiers{})

	// A modifier under a held button leaves the hover move alone.
	keyPressedCallback(0, ctrlL, controlCode, gdkButton1, h)
	if len(events) != 0 {
		t.Fatalf("modifier move with a button held = %+v, want none", events)
	}
	keyReleasedCallback(0, ctrlL, controlCode, gdkControl|gdkButton1, h)
	if len(events) != 0 {
		t.Fatalf("modifier move with a button held = %+v, want none", events)
	}
}

type noopPlatform struct{}

func (noopPlatform) Prepare(*driver.AttributedText) driver.PreparedText { return noopPreparedText{} }
func (noopPlatform) Mount(*driver.MountBatch)                           {}
func (noopPlatform) RequestFrame()                                      {}
func (noopPlatform) SubmitGPU(driver.GPUFrame)                          {}

func TestTouchBrakingClaimsGlideAndSnap(t *testing.T) {
	prevSource := gdkDeviceGetSource
	gdkDeviceGetSource = func(uintptr) int32 { return gdkSourceTouchscreen }
	t.Cleanup(func() { gdkDeviceGetSource = prevSource })

	var events []driver.Event
	eng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
		Event: func(_ uint32, ev driver.Event) { events = append(events, ev) },
	})
	t.Cleanup(eng.Close)

	visible := driver.ViewStyle{Opacity: 1}
	root := &view{id: 1, kind: driver.KindView, style: new(visible), frame: driver.Bounds{Size: driver.Size{Width: 300, Height: 400}}}
	scroll := &view{
		id:     2,
		style:  new(visible),
		kind:   driver.KindScroll,
		parent: root,
		frame:  driver.Bounds{Size: driver.Size{Width: 300, Height: 400}},
		size:   driver.Size{Width: 300, Height: 2000},
		events: 1<<driver.EventScrollDragStart | 1<<driver.EventScrollDragEnd |
			1<<driver.EventMomentumStart | 1<<driver.EventMomentumEnd | 1<<driver.EventScrollEnd,
	}
	child := &view{
		id:     3,
		style:  new(visible),
		kind:   driver.KindView,
		parent: scroll,
		frame:  driver.Bounds{Size: driver.Size{Width: 300, Height: 2000}},
		events: 1<<driver.EventPressDown | 1<<driver.EventPressUp | 1<<driver.EventPress,
	}
	scroll.children = []*view{child}
	root.children = []*view{scroll}
	w := &window{
		engine:   eng,
		root:     root.id,
		views:    []*view{nil, root, scroll, child},
		animator: driver.NewAnimator(func(driver.Event) {}),
		ticking:  true,
	}
	count := func(kind driver.EventKind) int {
		n := 0
		for _, ev := range events {
			if ev.Kind == kind {
				n++
			}
		}
		return n
	}
	const touchDevice uintptr = 1
	at := driver.Point{X: 100, Y: 200}

	// 1. Touch down stopping a glide (and touchpad wheelMotion) presses nothing when it lifts.
	m := scrollbar.Release(scroll.scrollConfig(), scroll.frame.Size, scroll.size, driver.Point{Y: 100}, 1.2, 0, 1600, time.Now())
	scroll.offset = driver.Point{Y: 100}
	scroll.glide = &m
	w.wheelMotion = &m
	events = nil
	w.pointerDown(at, 1, touchDevice, 0, 1)
	if scroll.glide != nil || w.wheelMotion != nil {
		t.Fatal("braking pointerDown did not stop glide and wheelMotion")
	}
	if !w.touchMove(driver.Point{X: 100, Y: 196}) {
		t.Fatal("sub-slop touchMove after braking returned false; want true")
	}
	if !w.touchUp() {
		t.Fatal("touchUp after braking without drag returned false; want true")
	}
	w.pointerUp(at)
	if count(driver.EventPressDown) != 0 || count(driver.EventPressUp) != 0 || count(driver.EventPress) != 0 {
		t.Errorf("braking touch pressed child: %+v", events)
	}
	if got := count(driver.EventMomentumEnd); got != 1 {
		t.Errorf("momentum end count = %d, want 1", got)
	}
	if count(driver.EventScrollDragStart) != 0 || count(driver.EventScrollDragEnd) != 0 || count(driver.EventScrollEnd) != 0 {
		t.Errorf("braking tap emitted unexpected scroll events: %+v", events)
	}

	// 2. Touch down stopping a snap presses nothing when it lifts.
	scroll.scrolling = &scrollbar.OffsetAnimation{From: driver.Point{Y: 100}, To: driver.Point{Y: 400}, Start: time.Now(), Momentum: true}
	events = nil
	w.pointerDown(at, 1, touchDevice, 0, 1)
	if scroll.scrolling != nil {
		t.Fatal("braking pointerDown did not stop snap")
	}
	if !w.touchUp() {
		t.Fatal("touchUp after braking snap returned false; want true")
	}
	w.pointerUp(at)
	if count(driver.EventPressDown) != 0 || count(driver.EventPressUp) != 0 || count(driver.EventPress) != 0 {
		t.Errorf("snap braking touch pressed child: %+v", events)
	}
	if got := count(driver.EventMomentumEnd); got != 1 {
		t.Errorf("snap brake momentum end count = %d, want 1", got)
	}
	if count(driver.EventScrollDragStart) != 0 || count(driver.EventScrollDragEnd) != 0 || count(driver.EventScrollEnd) != 0 {
		t.Errorf("snap braking tap emitted unexpected scroll events: %+v", events)
	}

	// 3. Touch down stopping an animated ScrollTo presses nothing and does not emit momentum end.
	scroll.scrolling = &scrollbar.OffsetAnimation{From: driver.Point{Y: 100}, To: driver.Point{Y: 400}, Start: time.Now()}
	events = nil
	w.pointerDown(at, 1, touchDevice, 0, 1)
	if scroll.scrolling != nil {
		t.Fatal("braking pointerDown did not stop animated scroll")
	}
	if !w.touchUp() {
		t.Fatal("touchUp after braking animated scroll returned false; want true")
	}
	w.pointerUp(at)
	if count(driver.EventPressDown) != 0 || count(driver.EventPressUp) != 0 || count(driver.EventPress) != 0 {
		t.Errorf("animated scroll brake pressed child: %+v", events)
	}
	if count(driver.EventMomentumEnd) != 0 {
		t.Errorf("animated scroll brake reported momentum end: %+v", events)
	}

	// 4. Braking touch that drags past TouchSlop scrolls smoothly without pressing child.
	scroll.glide = &m
	scroll.offset = driver.Point{Y: 100}
	events = nil
	w.pointerDown(at, 1, touchDevice, 0, 1)
	if !w.touchMove(driver.Point{X: 100, Y: 195}) {
		t.Fatal("sub-slop move during braking drag returned false")
	}
	if count(driver.EventScrollDragStart) != 0 {
		t.Fatal("sub-slop move started drag")
	}
	if !w.touchMove(driver.Point{X: 100, Y: 150}) {
		t.Fatal("move past slop during braking drag returned false")
	}
	if !w.touchMove(driver.Point{X: 100, Y: 110}) {
		t.Fatal("continued move during braking drag returned false")
	}
	if count(driver.EventScrollDragStart) != 1 {
		t.Errorf("drag start count = %d, want 1", count(driver.EventScrollDragStart))
	}
	if scroll.offset.Y <= 100 {
		t.Errorf("offset.Y = %v, want > 100 after braking drag", scroll.offset.Y)
	}
	if !w.touchUp() {
		t.Fatal("touchUp after braking drag returned false")
	}
	w.pointerUp(driver.Point{X: 100, Y: 110})
	if count(driver.EventScrollDragEnd) != 1 {
		t.Errorf("drag end count = %d, want 1", count(driver.EventScrollDragEnd))
	}
	if count(driver.EventPressDown) != 0 || count(driver.EventPressUp) != 0 || count(driver.EventPress) != 0 {
		t.Errorf("braking drag pressed child: %+v", events)
	}
	scroll.glide = nil

	// 5. Touch at rest delivers press down, press up and press to the child.
	events = nil
	w.pointerDown(at, 1, touchDevice, 0, 1)
	if w.touchMove(driver.Point{X: 100, Y: 196}) {
		t.Fatal("sub-slop touchMove at rest returned true; want false")
	}
	if w.touchUp() {
		t.Fatal("touchUp at rest without drag returned true; want false")
	}
	w.pointerUp(at)
	if count(driver.EventPressDown) != 1 || count(driver.EventPressUp) != 1 || count(driver.EventPress) != 1 {
		t.Errorf("tap at rest events = %+v; want 1 PressDown, 1 PressUp, 1 Press", events)
	}

	// A touch that starts a scroll ends the press it began.
	events = nil
	w.pointerDown(at, 1, touchDevice, 0, 1)
	if !w.touchMove(driver.Point{X: 100, Y: 150}) {
		t.Fatal("a move past the slop did not scroll")
	}
	if count(driver.EventPressDown) != 1 || count(driver.EventPressUp) != 1 {
		t.Errorf("a touch taken by the scroll view: %+v; want its press down and up", events)
	}
	w.touchUp()
	w.pointerUp(driver.Point{X: 100, Y: 150})
	if count(driver.EventPressUp) != 1 || count(driver.EventPress) != 0 {
		t.Errorf("a touch that scrolled: %+v; want no second up and no press", events)
	}
	scroll.glide, scroll.offset = nil, driver.Point{Y: 100}

	// 6. NoScroll leaves touches alone.
	scroll.ownScroll().Behavior.NoScroll = true
	scroll.glide = &m
	events = nil
	w.pointerDown(at, 1, touchDevice, 0, 1)
	w.touchUp()
	w.pointerUp(at)
	if scroll.glide == nil {
		t.Fatal("NoScroll view had its glide cleared")
	}
	if count(driver.EventPressDown) != 1 || count(driver.EventPressUp) != 1 || count(driver.EventPress) != 1 {
		t.Errorf("tap on NoScroll view events = %+v; want 1 PressDown, 1 PressUp, 1 Press", events)
	}
}

func TestFontMetricsStayBounded(t *testing.T) {
	var m map[fontKey]driver.Points
	for i := range maxFontMetrics * 3 {
		remember(&m, fontKey{font: driver.FontKeyOf(driver.Font{Size: driver.Points(i)})}, driver.Points(i))
		if len(m) > maxFontMetrics {
			t.Fatalf("%d metrics cached, want at most %d", len(m), maxFontMetrics)
		}
	}
	last := fontKey{font: driver.FontKeyOf(driver.Font{Size: maxFontMetrics*3 - 1})}
	if m[last] != maxFontMetrics*3-1 {
		t.Error("the latest metric is not cached")
	}
}

func TestShieldedTouchpadScrollGlidesAndInterrupts(t *testing.T) {
	var events []driver.Event
	eng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
		Event: func(_ uint32, ev driver.Event) { events = append(events, ev) },
	})
	t.Cleanup(eng.Close)

	visible := driver.ViewStyle{Opacity: 1}
	root := &view{id: 1, kind: driver.KindView, style: new(visible), frame: driver.Bounds{Size: driver.Size{Width: 300, Height: 400}}}
	scroll := &view{
		id:     2,
		style:  new(visible),
		kind:   driver.KindScroll,
		parent: root,
		frame:  driver.Bounds{Size: driver.Size{Width: 300, Height: 400}},
		size:   driver.Size{Width: 300, Height: 10000},
		events: 1<<driver.EventMomentumStart | 1<<driver.EventMomentumEnd | 1<<driver.EventScrollEnd,
	}
	root.children = []*view{scroll}
	w := &window{
		engine:   eng,
		root:     root.id,
		views:    []*view{nil, root, scroll},
		animator: driver.NewAnimator(func(driver.Event) {}),
		ticking:  true,
	}
	count := func(kind driver.EventKind) int {
		n := 0
		for _, ev := range events {
			if ev.Kind == kind {
				n++
			}
		}
		return n
	}

	at := driver.Point{X: 100, Y: 100}
	now := time.Now()

	// 1. Shielded smooth surface-unit scroll deltas followed by a stop event
	// glide past the deltas, decelerate smoothly, and come to rest.
	w.shieldScrollEvent(0, at, 0, 16, true, true, false, 1000, now)
	w.shieldScrollEvent(0, at, 0, 16, true, true, false, 1008, now.Add(8*time.Millisecond))
	w.shieldScrollEvent(0, at, 0, 16, true, true, false, 1016, now.Add(16*time.Millisecond))
	w.shieldScrollEvent(0, at, 0, 0, true, true, true, 1016, now.Add(16*time.Millisecond))
	if scroll.offset.Y != 48 {
		t.Fatalf("offset after deltas = %v, want 48", scroll.offset.Y)
	}
	if scroll.glide == nil || w.wheelMotion == nil {
		t.Fatal("shielded touchpad stop did not start wheel glide")
	}
	if count(driver.EventMomentumStart) != 1 {
		t.Fatalf("momentum start count = %d, want 1", count(driver.EventMomentumStart))
	}
	startOffset := scroll.offset.Y
	stepTime := time.Now()
	prevStep := driver.Points(0)
	prevPos := startOffset
	done := false
	for i := 1; i <= 400; i++ {
		if !w.stepGlide(scroll, stepTime.Add(time.Duration(i)*16*time.Millisecond)) {
			done = true
			break
		}
		step := scroll.offset.Y - prevPos
		if i > 2 && step > prevStep+0.01 {
			t.Fatalf("glide step %d accelerated: %v > %v", i, step, prevStep)
		}
		prevStep, prevPos = step, scroll.offset.Y
	}
	if !done {
		t.Fatal("glide did not finish")
	}
	if scroll.offset.Y <= startOffset+200 {
		t.Fatalf("glided to %v, want well past %v", scroll.offset.Y, startOffset)
	}
	if scroll.glide != nil || w.wheelMotion != nil {
		t.Fatal("completed glide left glide or wheelMotion set")
	}
	if count(driver.EventMomentumEnd) != 1 || count(driver.EventScrollEnd) != 1 {
		t.Fatalf("end events: momentumEnd=%d scrollEnd=%d, want 1/1", count(driver.EventMomentumEnd), count(driver.EventScrollEnd))
	}

	// 2. Touchpad hold (fingers landing over the shield) interrupts an active glide.
	events = nil
	w.shieldScrollEvent(0, at, 0, 16, true, true, false, 2000, now)
	w.shieldScrollEvent(0, at, 0, 16, true, true, false, 2008, now.Add(8*time.Millisecond))
	w.shieldScrollEvent(0, at, 0, 0, true, true, true, 2008, now.Add(8*time.Millisecond))
	if scroll.glide == nil || w.wheelMotion == nil {
		t.Fatal("second shielded flick did not start glide")
	}
	w.shieldTouchpadHold(gdkTouchpadPhaseBegin, 2040, now.Add(40*time.Millisecond))
	if scroll.glide != nil || w.wheelMotion != nil {
		t.Fatal("shielded touchpad hold did not stop active glide")
	}
	if count(driver.EventMomentumEnd) != 1 {
		t.Fatalf("momentum end after hold = %d, want 1", count(driver.EventMomentumEnd))
	}
	// Lifting fingers without scrolling clears the hold without starting a glide.
	w.shieldTouchpadHold(gdkTouchpadPhaseEnd, 2080, now.Add(80*time.Millisecond))
	if w.shieldScroll.active || scroll.glide != nil {
		t.Fatal("hold end without deltas left tracker active or started glide")
	}

	// 3. A new shielded scroll without a hold also stops an active glide.
	events = nil
	w.shieldScrollEvent(0, at, 0, 16, true, true, false, 3000, now)
	w.shieldScrollEvent(0, at, 0, 16, true, true, false, 3008, now.Add(8*time.Millisecond))
	w.shieldScrollEvent(0, at, 0, 0, true, true, true, 3008, now.Add(8*time.Millisecond))
	if scroll.glide == nil {
		t.Fatal("third shielded flick did not start glide")
	}
	w.shieldScrollEvent(0, at, 0, 10, true, true, false, 3050, now.Add(50*time.Millisecond))
	if scroll.glide != nil || w.wheelMotion != nil {
		t.Fatal("new shielded scroll did not stop previous glide")
	}
	if count(driver.EventMomentumEnd) != 1 {
		t.Fatalf("momentum end after new scroll = %d, want 1", count(driver.EventMomentumEnd))
	}
	// Pausing before stop ends cleanly without gliding.
	w.shieldScrollEvent(0, at, 0, 0, true, true, true, 3250, now.Add(250*time.Millisecond))
	if scroll.glide != nil || w.wheelMotion != nil {
		t.Fatal("paused stop unexpectedly started glide")
	}

	// 4. Discrete mouse wheel and Control+scroll never start a glide.
	w.shieldScrollEvent(0, at, 0, 1, false, false, false, 4000, now)
	if w.shieldScroll.active || scroll.glide != nil {
		t.Fatal("discrete wheel activated shieldScroll or started glide")
	}
	w.shieldScrollEvent(gdkControl, at, 0, 16, true, true, false, 4100, now)
	w.shieldScrollEvent(gdkControl, at, 0, 16, true, true, false, 4108, now.Add(8*time.Millisecond))
	w.shieldScrollEvent(gdkControl, at, 0, 0, true, true, true, 4108, now.Add(8*time.Millisecond))
	if w.shieldScroll.active || scroll.glide != nil {
		t.Fatal("Control+scroll activated shieldScroll or started glide")
	}

	// 5. Shift swaps axes so vertical touchpad flicks glide a horizontal scroll view.
	scroll.ownScroll().Horizontal = true
	scroll.size = driver.Size{Width: 10000, Height: 400}
	scroll.offset = driver.Point{}
	w.shieldScrollEvent(gdkShift, at, 0, 16, true, true, false, 5000, now)
	w.shieldScrollEvent(gdkShift, at, 0, 16, true, true, false, 5008, now.Add(8*time.Millisecond))
	w.shieldScrollEvent(gdkShift, at, 0, 0, true, true, true, 5008, now.Add(8*time.Millisecond))
	if scroll.offset.X != 32 || scroll.glide == nil {
		t.Fatalf("Shift horizontal scroll: offset.X=%v glide=%v, want 32 and non-nil", scroll.offset.X, scroll.glide != nil)
	}
	w.stopWheelGlide()

	// 6. ReduceMotion suppresses gliding.
	w.env.ReduceMotion = true
	w.shieldScrollEvent(gdkShift, at, 0, 16, true, true, false, 6000, now)
	w.shieldScrollEvent(gdkShift, at, 0, 16, true, true, false, 6008, now.Add(8*time.Millisecond))
	w.shieldScrollEvent(gdkShift, at, 0, 0, true, true, true, 6008, now.Add(8*time.Millisecond))
	if scroll.glide != nil {
		t.Fatal("ReduceMotion did not suppress shielded glide")
	}
}

func TestShieldedTouchpadScrollOnWheelAndCleanup(t *testing.T) {
	var events []driver.Event
	eng, wheelID := startWheelEngine(t, engine.Options{
		Event: func(_ uint32, ev driver.Event) { events = append(events, ev) },
	})

	visible := driver.ViewStyle{Opacity: 1}
	root := &view{id: wheelID + 1, kind: driver.KindView, style: new(visible), frame: driver.Bounds{Size: driver.Size{Width: 300, Height: 400}}}
	taker := &view{
		id:     wheelID,
		style:  new(visible),
		kind:   driver.KindView,
		parent: root,
		frame:  driver.Bounds{Size: driver.Size{Width: 300, Height: 400}},
		events: 1 << driver.EventWheel,
	}
	root.children = []*view{taker}
	w := &window{
		engine:   eng,
		root:     root.id,
		views:    placeViews(root, taker),
		animator: driver.NewAnimator(func(driver.Event) {}),
		ticking:  true,
	}

	at := driver.Point{X: 50, Y: 60}
	now := time.Now()
	w.shieldScrollEvent(0, at, 0, 12, true, true, false, 1000, now)
	w.shieldScrollEvent(0, at, 0, 12, true, true, false, 1008, now.Add(8*time.Millisecond))
	w.shieldScrollEvent(0, at, 0, 12, true, true, false, 1016, now.Add(16*time.Millisecond))
	w.shieldScrollEvent(0, at, 0, 0, true, true, true, 1016, now.Add(16*time.Millisecond))

	if len(events) != 4 {
		t.Fatalf("wheel events = %d, want 4 (3 changed + 1 ended)", len(events))
	}
	end := events[3]
	if end.Kind != driver.EventWheel || end.Phase != driver.GestureEnded || !end.Precise {
		t.Fatalf("end event = %+v, want precise EventWheel GestureEnded", end)
	}
	if math.Abs(float64(end.Velocity.Y)-(-1500)) > 5 {
		t.Fatalf("end Velocity.Y = %v, want ~-1500", end.Velocity.Y)
	}
	if w.wheelTaker != nil {
		t.Fatal("wheelTaker was not cleared after GestureEnded")
	}

	// Paused lift over OnWheel still sends GestureEnded with zero velocity.
	events = nil
	w.shieldScrollEvent(0, at, 0, 12, true, true, false, 2000, now)
	w.shieldScrollEvent(0, at, 0, 12, true, true, false, 2008, now.Add(8*time.Millisecond))
	w.shieldScrollEvent(0, at, 0, 0, true, true, true, 2200, now.Add(200*time.Millisecond))
	if len(events) != 3 || events[2].Phase != driver.GestureEnded || events[2].Velocity != (driver.Point{}) {
		t.Fatalf("paused OnWheel events = %+v, want final GestureEnded with zero velocity", events)
	}

	// pointerDown resets an in-progress shieldScroll cleanly.
	w.shieldScrollEvent(0, at, 0, 12, true, true, false, 3000, now)
	if !w.shieldScroll.active {
		t.Fatal("shieldScroll should be active")
	}
	w.pointerDown(at, 1, 0, 0, 1)
	if w.shieldScroll.active {
		t.Fatal("pointerDown did not reset shieldScroll")
	}
}

// TestWheelActivationFilter checks that a view's OnWheel is asked only for
// scrolls its WheelActivation matches, latches declined vertical touchpad
// gestures against mid-scroll horizontal wobble, and keeps a gesture it took.
func TestWheelActivationFilter(t *testing.T) {
	var events []driver.Event
	eng, wheelID := startWheelEngine(t, engine.Options{
		Event: func(_ uint32, ev driver.Event) { events = append(events, ev) },
	})

	visible := driver.ViewStyle{Opacity: 1}
	root := &view{id: wheelID + 1, kind: driver.KindView, style: new(visible), frame: driver.Bounds{Size: driver.Size{Width: 300, Height: 400}}}
	taker := &view{
		id:     wheelID,
		style:  new(visible),
		kind:   driver.KindView,
		parent: root,
		frame:  driver.Bounds{Size: driver.Size{Width: 300, Height: 400}},
		events: 1 << driver.EventWheel,
		props: &driver.ViewProps{
			WheelActivation: driver.WheelActivation{
				Source:             driver.WheelTouchpad,
				MinHorizontalRatio: 2.5,
			},
		},
	}
	root.children = []*view{taker}
	w := &window{
		engine:   eng,
		root:     root.id,
		views:    placeViews(root, taker),
		animator: driver.NewAnimator(func(driver.Event) {}),
		ticking:  true,
	}

	at := driver.Point{X: 50, Y: 60}
	// Discrete mouse wheel passes through when Source is WheelTouchpad.
	if w.wheelTaken(0, at, 30, 0, false) {
		t.Fatal("discrete mouse wheel should not be taken when Source is WheelTouchpad")
	}

	// A touchpad gesture starting vertically or steeply passes through AND latches
	// wheelDeclined so a mid-gesture horizontal wobble cannot hijack it.
	w.wheelBegin()
	if w.wheelTaken(0, at, 0, 0, true) || w.wheelDeclined {
		t.Fatal("zero-delta start should stay undecided without latching declined")
	}
	if w.wheelTaken(0, at, 4, 10, true) {
		t.Fatal("steep touchpad scroll should pass through to enclosing scroll view")
	}
	if !w.wheelDeclined {
		t.Fatal("non-zero non-matching touchpad delta did not latch wheelDeclined")
	}
	if w.wheelTaken(0, at, 15, 2, true) {
		t.Fatal("horizontal finger wobble mid-scroll hijacked an already-declined touchpad gesture")
	}
	w.wheelEnd()

	// A fresh touchpad gesture starting with zero delta then a shallow horizontal swipe is claimed and latched.
	w.wheelBegin()
	if w.wheelTaken(0, at, 0, 0, true) {
		t.Fatal("zero-delta start should not be taken before direction is known")
	}
	if !w.wheelTaken(0, at, 15, 2, true) {
		t.Fatal("horizontal touchpad swipe should be taken")
	}
	if len(events) != 1 || events[0].Phase != driver.GestureBegan || !events[0].Precise {
		t.Fatalf("expected GestureBegan precise event, got %+v", events)
	}
	// Once latched, subsequent deltas stay with the taker even if vertical.
	if !w.wheelTaken(0, at, 3, 5, true) {
		t.Fatal("latched touchpad gesture should keep going to taker")
	}
	if len(events) != 2 || events[1].Phase != driver.GestureChanged {
		t.Fatalf("expected GestureChanged event, got %+v", events)
	}
	w.wheelEnd()

	// Source: WheelNotches takes discrete wheel notches and ignores touchpad scrolls.
	events = nil
	taker.props.WheelActivation = driver.WheelActivation{Source: driver.WheelNotches}
	w.wheelBegin()
	if w.wheelTaken(0, at, 15, 0, true) {
		t.Fatal("touchpad scroll should not be taken when Source is WheelNotches")
	}
	w.wheelEnd()
	if !w.wheelTaken(0, at, 0, 99, false) {
		t.Fatal("discrete mouse wheel should be taken when Source is WheelNotches")
	}
	if len(events) != 1 || events[0].Phase != driver.GestureChanged || events[0].Precise {
		t.Fatalf("expected discrete GestureChanged event, got %+v", events)
	}
}

func TestBackdropPath(t *testing.T) {
	root := &view{id: 1, frame: driver.Bounds{Size: driver.Size{Width: 400, Height: 300}},
		style: &driver.ViewStyle{Opacity: 1}}
	scroll := &view{id: 2, parent: root,
		frame:  driver.Bounds{Origin: driver.Point{X: 20, Y: 30}, Size: driver.Size{Width: 200, Height: 150}},
		offset: driver.Point{X: 5.4, Y: 10.6}, // rounds to (5, 11) as allocateView does
		style:  &driver.ViewStyle{Opacity: 1}}
	host := &view{id: 3, parent: scroll,
		frame: driver.Bounds{Origin: driver.Point{X: 40, Y: 50}, Size: driver.Size{Width: 80, Height: 60}},
		style: &driver.ViewStyle{Opacity: 1, Transform: driver.Transform{Scale: 2}}}
	detached := &view{id: 4, frame: driver.Bounds{Size: driver.Size{Width: 10, Height: 10}},
		style: &driver.ViewStyle{Opacity: 1}}

	if _, _, ok := backdropPath(nil, host); ok {
		t.Error("backdropPath(nil, host) succeeded")
	}
	if _, _, ok := backdropPath(root, nil); ok {
		t.Error("backdropPath(root, nil) succeeded")
	}
	if _, _, ok := backdropPath(root, root); ok {
		t.Error("backdropPath(root, root) succeeded; root has no backdrop")
	}
	if _, _, ok := backdropPath(root, detached); ok {
		t.Error("backdropPath(root, detached) succeeded")
	}

	path, surfaceToHost, ok := backdropPath(root, host)
	if !ok {
		t.Fatal("backdropPath(root, host) returned ok=false")
	}
	if len(path) != 2 || path[root] != scroll || path[scroll] != host {
		t.Fatalf("path = %v, want root->scroll->host", path)
	}
	// Verify surfaceToHost is the exact inverse of host's composed placement.
	hostToSurface := root.placement(0, 0).Mul(scroll.placement(0, 0)).Mul(host.placement(5, 11))
	for _, pt := range [][2]float64{{0, 0}, {40, 30}, {80, 60}, {-10, -5}} {
		sx, sy := hostToSurface.Apply(pt[0], pt[1])
		hx, hy := surfaceToHost.Apply(sx, sy)
		if !closeTo(hx, pt[0]) || !closeTo(hy, pt[1]) {
			t.Errorf("local (%g,%g) -> surface (%g,%g) -> local (%g,%g)", pt[0], pt[1], sx, sy, hx, hy)
		}
	}

	// A layout scale animation starting from zero is clamped by layoutScale so picking can invert it, and the backdrop path still maps through it.
	collapsed := &view{id: 6, parent: root,
		frame: driver.Bounds{Size: driver.Size{Width: 10, Height: 10}},
		style: &driver.ViewStyle{Opacity: 1}}
	fadePhase := driver.StartLayoutPhase(driver.LayoutTransition{Property: driver.LayoutScale}, 0)
	collapsed.layout = &layoutAnim{fade: &fadePhase, shownPart: 0}
	if _, _, ok := backdropPath(root, collapsed); !ok {
		t.Error("backdropPath through a collapsed layout scale failed")
	}
}

func TestAccessibilityLevelAndSpinButton(t *testing.T) {
	if got := roleNick(driver.KindInput, &driver.ViewProps{Role: driver.RoleSpinButton}, false); got != "spin-button" {
		t.Errorf("spin button input roleNick = %q, want spin-button", got)
	}
	if got := roleNick(driver.KindView, &driver.ViewProps{Role: driver.RoleHeader}, false); got != "heading" {
		t.Errorf("header roleNick = %q, want heading", got)
	}

	const levelProp = int32(42)
	prevEnums := enums
	prevInit := gValueInit
	prevUnset := gValueUnset
	prevSetInt := gValueSetInt
	prevSetBool := gValueSetBoolean
	prevSetStr := gValueSetString
	prevUpdateProp := gtkAccessibleUpdatePropertyValue
	prevResetProp := gtkAccessibleResetProperty
	prevUpdateState := gtkAccessibleUpdateStateValue
	prevResetState := gtkAccessibleResetState
	t.Cleanup(func() {
		enums = prevEnums
		gValueInit = prevInit
		gValueUnset = prevUnset
		gValueSetInt = prevSetInt
		gValueSetBoolean = prevSetBool
		gValueSetString = prevSetStr
		gtkAccessibleUpdatePropertyValue = prevUpdateProp
		gtkAccessibleResetProperty = prevResetProp
		gtkAccessibleUpdateStateValue = prevUpdateState
		gtkAccessibleResetState = prevResetState
	})

	enums = map[string]map[string]int32{
		"property": {"label": 1, "description": 2, "value-text": 3, "level": levelProp},
		"state":    {"disabled": -1, "selected": -1, "checked": -1, "pressed": -1, "expanded": -1, "hidden": -1, "busy": -1, "invalid": -1},
	}
	var lastType uintptr
	gValueInit = func(_ *gValue, typ uintptr) {
		lastType = typ
	}
	gValueUnset = func(*gValue) {}
	gValueSetInt = func(v *gValue, n int32) { v.data[0] = uint64(uint32(n)) }
	gValueSetBoolean = func(v *gValue, n int32) { v.data[0] = uint64(uint32(n)) }
	gValueSetString = func(*gValue, *byte) {}
	gtkAccessibleUpdateStateValue = func(uintptr, int32, *int32, *gValue) {}
	gtkAccessibleResetState = func(uintptr, int32) {}

	var ops []int32
	gtkAccessibleUpdatePropertyValue = func(_ uintptr, _ int32, prop *int32, val *gValue) {
		if *prop == levelProp {
			if lastType != gTypeInt {
				t.Errorf("level property GType = %d, want gTypeInt (%d)", lastType, gTypeInt)
			}
			ops = append(ops, int32(val.data[0]))
		}
	}
	gtkAccessibleResetProperty = func(_ uintptr, prop int32) {
		if prop == levelProp {
			ops = append(ops, 0)
		}
	}

	w := &window{}
	v := &view{widget: 1, props: &driver.ViewProps{Role: driver.RoleHeader, Level: 3}}
	w.updateAccess(v)
	v.ownProps().Level = 2
	w.updateAccess(v)
	v.ownProps().Level = 2
	w.updateAccess(v)
	v.ownProps().Level = 0
	w.updateAccess(v)
	want := []int32{3, 2, 0}
	if len(ops) != len(want) {
		t.Fatalf("level ops = %v, want %v", ops, want)
	}
	for i := range want {
		if ops[i] != want[i] {
			t.Fatalf("level ops = %v, want %v", ops, want)
		}
	}
}

func TestScrollZoomAndHitTesting(t *testing.T) {
	w := &window{animator: driver.NewAnimator(nil), env: driver.Environment{ReduceMotion: true}}
	child := &view{id: 2, kind: driver.KindView, frame: driver.Bounds{Origin: driver.Point{X: 20, Y: 30}, Size: driver.Size{Width: 40, Height: 40}},
		style: &driver.ViewStyle{Opacity: 1}}
	scroll := &view{id: 1, kind: driver.KindScroll, frame: driver.Bounds{Size: driver.Size{Width: 200, Height: 200}},
		size: driver.Size{Width: 200, Height: 200}, style: &driver.ViewStyle{Opacity: 1}, children: []*view{child}}
	child.parent = scroll
	w.views = []*view{nil, scroll, child}
	w.root = 1

	old := scroll.scrollConfig()
	scroll.scroll = &driver.ScrollConfig{MinZoomScale: 0.5, MaxZoomScale: 4, ZoomScale: 2}
	w.configureScrollZoom(scroll, old)
	if scroll.zoomScale() != 2 || scroll.zoomValue() != 2 {
		t.Fatalf("initial zoom = %v / %v, want 2", scroll.zoomScale(), scroll.zoomValue())
	}
	if got := hit(scroll, driver.Point{X: 50, Y: 70}, func(*view) bool { return true }); got != child {
		t.Fatalf("hit at zoomed child = %v, want child", got)
	}
	if got := hit(scroll, driver.Point{X: 25, Y: 35}, func(*view) bool { return true }); got != scroll {
		t.Fatalf("hit at unzoomed origin = %v, want scroll", got)
	}
	w.zoomTo(scroll, &driver.ZoomRequest{Scale: 3, Center: &driver.Point{X: 50, Y: 50}}, false)
	if scroll.zoomScale() != 3 || scroll.offset != (driver.Point{X: 50, Y: 50}) {
		t.Fatalf("after zoomTo(3): zoom=%v offset=%+v, want 3 and (50, 50)", scroll.zoomScale(), scroll.offset)
	}
	// Ctrl+wheel zooms around pointer and clamps to MaxZoomScale.
	if !w.wheelZoom(driver.Point{X: 100, Y: 100}, -10) {
		t.Fatal("wheelZoom did not claim zooming scroll view")
	}
	if scroll.zoomScale() != 4 {
		t.Fatalf("clamped wheelZoom = %v, want 4", scroll.zoomScale())
	}
}

func TestCanvasRasterScaleFollowsStyleAndScrollZoom(t *testing.T) {
	w := &window{env: driver.Environment{PixelRatio: 2}}
	scroll := &view{kind: driver.KindScroll, scroll: &driver.ScrollConfig{MinZoomScale: 0.5, MaxZoomScale: 4, ZoomScale: 2}, zoom: 2}
	holder := &view{kind: driver.KindView, parent: scroll, style: &driver.ViewStyle{Opacity: 1, Transform: driver.Transform{Scale: 1.5}}}
	canvas := &view{kind: driver.KindCanvas, parent: holder, style: &driver.ViewStyle{Opacity: 1}}

	// Scroll zoom 2x * style transform 1.5x = 3x * pixelRatio 2 = 6.
	if got := w.canvasRasterScale(canvas, 100, 100); got != 6 {
		t.Fatalf("combined canvasRasterScale = %v, want 6", got)
	}
	// Step rounding: style scale 2.2 rounds up to step 2.5 (no scroll zoom).
	scroll.scroll = &driver.ScrollConfig{}
	scroll.zoom = 1
	holder.ownStyle().Transform.Scale = 2.2
	if got := w.canvasRasterScale(canvas, 100, 100); got != 5 {
		t.Fatalf("stepped canvasRasterScale = %v, want 5", got)
	}
	// Cap at 4x (8 px/pt at ratio 2).
	holder.ownStyle().Transform.Scale = 8
	if got := w.canvasRasterScale(canvas, 100, 100); got != 8 {
		t.Fatalf("capped canvasRasterScale = %v, want 8", got)
	}
	// Large canvas past 4096×4096 at base ratio 2 stays at base ratio 2.
	if got := w.canvasRasterScale(canvas, 2048, 2048); got != 2 {
		t.Fatalf("budget-capped canvasRasterScale = %v, want 2", got)
	}
}

// A test's pinned ReduceMotion: false wins over the machine's Reduce Motion, as a test host's windows read the app's pinned environment.
func TestPinnedMotionWinsOverTheMachines(t *testing.T) {
	for _, pinned := range []bool{false, true} {
		w := &window{animator: driver.NewAnimator(nil), env: driver.Environment{ReduceMotion: true}, ticking: true,
			envPin: func(env driver.Environment) driver.Environment { env.ReduceMotion = pinned; return env }}
		scroll := &view{id: 1, kind: driver.KindScroll, frame: driver.Bounds{Size: driver.Size{Width: 200, Height: 200}},
			size: driver.Size{Width: 400, Height: 400}, style: &driver.ViewStyle{Opacity: 1}}
		w.views = []*view{nil, scroll}
		w.root = 1
		scroll.scroll = &driver.ScrollConfig{MinZoomScale: 0.5, MaxZoomScale: 4, ZoomScale: 1}
		w.zoomTo(scroll, &driver.ZoomRequest{Scale: 3}, true)
		if animated := scroll.zooming != nil; animated == pinned {
			t.Errorf("pinned ReduceMotion %v: animated zoom %v", pinned, animated)
		}
	}
}

// TestScrollByCarriesAGlide inserts rows above a gliding view, as an
// anchored Scroll does: the glide goes on from the shifted offset and
// stops at the content's new edges.
func TestScrollByCarriesAGlide(t *testing.T) {
	eng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{})
	t.Cleanup(eng.Close)
	for _, c := range []struct {
		name             string
		offset, velocity driver.Points
		insert           driver.Points
		touchpad         bool
		want             driver.Points // where it stops; 0 for where it would have plus insert
	}{
		{name: "down", offset: 2500, velocity: 1, insert: 960},
		{name: "down to the new end", offset: 5300, velocity: 1.5, insert: 960, want: 6560},
		{name: "up to the top", offset: 300, velocity: -1.5, insert: 100, want: -1},
		{name: "touchpad up to the top", offset: 300, velocity: -1.5, insert: 100, touchpad: true, want: -1},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, scroll := scrollByWindow(eng)
			scroll.offset.Y = c.offset
			start := time.Now()
			if c.touchpad {
				w.wheeled = scroll
				w.wheelGlide(0, float32(c.velocity))
			} else {
				lo, hi := scrollbar.Limits(scroll.scrollConfig(), scroll.frame.Size, scroll.size, false)
				m := scrollbar.Release(scroll.scrollConfig(), scroll.frame.Size, scroll.size, scroll.offset, float32(c.velocity), lo, hi, start)
				scroll.glide = &m
			}
			if scroll.glide == nil {
				t.Fatal("the view does not glide")
			}
			end := start.Add(10 * time.Second)
			want := c.want
			if want == 0 {
				ref := *scroll.glide
				at, _ := ref.At(end)
				want = at + c.insert
			} else if want < 0 {
				want = 0
			}

			w.stepGlide(scroll, start.Add(50*time.Millisecond))
			before := scroll.offset.Y
			scroll.size.Height += c.insert
			w.scrollBy(scroll, driver.Point{Y: c.insert})
			if got := scroll.offset.Y; got != before+c.insert {
				t.Fatalf("scrollBy moved %v to %v, want %v", before, got, before+c.insert)
			}
			w.stepGlide(scroll, start.Add(66*time.Millisecond))
			if step := scroll.offset.Y - before - c.insert; step*c.velocity <= 0 || math.Abs(float64(step)) > 40 {
				t.Fatalf("the next frame moved %v from the shifted offset %v", step, before+c.insert)
			}
			if w.stepGlide(scroll, end); scroll.glide != nil {
				t.Fatal("the glide did not end")
			}
			if got := scroll.offset.Y; math.Abs(float64(got-want)) > 0.01 {
				t.Errorf("it stopped at %v, want %v", got, want)
			}
		})
	}
}

// TestScrollByCarriesAFingerDrag inserts rows above a view a finger drags:
// the next move goes on from the shifted offset.
func TestScrollByCarriesAFingerDrag(t *testing.T) {
	eng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{})
	t.Cleanup(eng.Close)
	w, scroll := scrollByWindow(eng)
	scroll.offset.Y = 2500
	w.touchDown(driver.Point{X: 100, Y: 300})
	w.touchMove(driver.Point{X: 100, Y: 250})
	w.touchMove(driver.Point{X: 100, Y: 240})
	if got := scroll.offset.Y; got != 2510 {
		t.Fatalf("the drag moved to %v, want 2510", got)
	}
	scroll.size.Height += 960
	w.scrollBy(scroll, driver.Point{Y: 960})
	w.touchMove(driver.Point{X: 100, Y: 230})
	if got := scroll.offset.Y; got != 3480 {
		t.Fatalf("after rows landed above, the drag moved to %v, want 3480", got)
	}
}

// TestWheelMovesNotchesAtOnce turns a mouse wheel over a scroll view: each
// notch moves the view its whole step at once, as GtkScrolledWindow moves a
// wheel's detents, with nothing left to ease on later frames, and a
// touchpad's scroll follows the fingers the same way.
func TestWheelMovesNotchesAtOnce(t *testing.T) {
	eng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{})
	t.Cleanup(eng.Close)
	w, scroll := scrollByWindow(eng)
	if w.motionReduced() {
		t.Fatal("the test needs animation effects on")
	}
	step := wheelNotchStep(scroll.frame.Size.Height)
	scroll.offset.Y = 1000
	at := driver.Point{X: 150, Y: 200}

	w.wheel(at, 0, 1, true)
	if got := scroll.offset.Y; got != 1000+step {
		t.Fatalf("one notch moved to %v, want %v at once", got, 1000+step)
	}
	w.wheel(at, 0, 1, true)
	if got := scroll.offset.Y; got != 1000+2*step {
		t.Fatalf("two notches moved to %v, want %v at once", got, 1000+2*step)
	}
	w.step(scroll, time.Now().Add(100*time.Millisecond), false)
	if got := scroll.offset.Y; got != 1000+2*step || scroll.scrolling != nil {
		t.Fatalf("a later frame moved the view to %v (animation %+v), want it kept at %v", got, scroll.scrolling, 1000+2*step)
	}
	w.wheel(at, 0, -1, true)
	if got := scroll.offset.Y; got != 1000+step {
		t.Fatalf("a reversed notch moved to %v, want %v", got, 1000+step)
	}
	w.wheel(at, 0, 10, false)
	if got := scroll.offset.Y; got != 1010+step {
		t.Fatalf("touchpad scroll moved to %v, want %v", got, 1010+step)
	}
}

// TestWheelNotchesPassOnAtTheEdge turns the wheel over an inner scroll view
// until it reaches its end: notches coming at once stay on it, and one after
// a pause scrolls the outer view.
func TestWheelNotchesPassOnAtTheEdge(t *testing.T) {
	eng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{})
	t.Cleanup(eng.Close)
	w, outer := scrollByWindow(eng)
	visible := driver.ViewStyle{Opacity: 1}
	inner := &view{
		id: 3, kind: driver.KindScroll, style: new(visible), parent: outer,
		frame: driver.Bounds{Size: driver.Size{Width: 300, Height: 100}},
		size:  driver.Size{Width: 300, Height: 150},
	}
	outer.children = []*view{inner}
	w.views = append(w.views, inner)
	at := driver.Point{X: 150, Y: 50}

	outerStep := wheelNotchStep(outer.frame.Size.Height)
	innerStep := wheelNotchStep(inner.frame.Size.Height)

	w.wheel(at, 0, 1, true)
	w.wheel(at, 0, 1, true)
	w.wheel(at, 0, 1, true)
	if inner.offset.Y != 50 || outer.offset.Y != 0 {
		t.Fatalf("inner at %v, outer at %v; want the inner at its end 50 and the outer still", inner.offset.Y, outer.offset.Y)
	}
	// A notch coming at once stays on the inner view at its edge: one
	// scroll moves one view.
	w.wheel(at, 0, 1, true)
	if inner.offset.Y != 50 || outer.offset.Y != 0 {
		t.Fatalf("inner at %v, outer at %v; want the inner kept at 50 and the outer still", inner.offset.Y, outer.offset.Y)
	}
	// After a pause the next notch finds its view anew and passes on.
	w.wheelLast = time.Time{}
	w.wheel(at, 0, 1, true)
	if outer.offset.Y != outerStep || inner.offset.Y != 50 {
		t.Fatalf("outer at %v, inner at %v; want the outer moved to %v", outer.offset.Y, inner.offset.Y, outerStep)
	}

	// A horizontal turn switches axes at once, and a reversed vertical turn
	// moves the inner view up, leaving the horizontal one where it went. The
	// outer view goes back to its top, so the inner one is under the pointer.
	outer.offset.Y = 0
	horiz := &view{
		id: 4, kind: driver.KindScroll, style: new(visible), parent: inner,
		scroll: &driver.ScrollConfig{Horizontal: true},
		frame:  driver.Bounds{Size: driver.Size{Width: 300, Height: 200}},
		size:   driver.Size{Width: 600, Height: 200},
	}
	inner.children = []*view{horiz}
	w.views = append(w.views, horiz)
	w.wheel(at, 1, 0, true)
	hstep := wheelNotchStep(horiz.frame.Size.Width)
	if horiz.offset.X != hstep {
		t.Fatalf("horizontal view at %v, want %v", horiz.offset.X, hstep)
	}
	w.wheel(at, 0, -1, true)
	if inner.offset.Y != 50-innerStep || outer.offset.Y != 0 || horiz.offset.X != hstep {
		t.Fatalf("inner at %v, outer at %v, horizontal at %v; want %v, 0, %v", inner.offset.Y, outer.offset.Y, horiz.offset.X, 50-innerStep, hstep)
	}
}

// TestWheelStaysOnItsViewAsAnotherComesUnder scrolls a page until a view
// that scrolls too comes under the pointer: the wheel's notches and the
// touchpad's scroll stay on the page, and only a new scroll moves the view.
func TestWheelStaysOnItsViewAsAnotherComesUnder(t *testing.T) {
	eng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{})
	t.Cleanup(eng.Close)
	w, page := scrollByWindow(eng)
	at := driver.Point{X: 150, Y: 50}
	block := &view{
		id: 3, kind: driver.KindScroll, style: &driver.ViewStyle{Opacity: 1}, parent: page,
		frame: driver.Bounds{Size: driver.Size{Width: 300, Height: 100}},
		size:  driver.Size{Width: 300, Height: 400},
	}
	w.views = append(w.views, block)

	w.wheel(at, 0, 1, true)
	to := page.offset.Y
	if to == 0 {
		t.Fatal("the page did not take the wheel")
	}
	page.children = []*view{block} // the page brings the block under the pointer
	w.wheel(at, 0, 1, true)
	if block.offset.Y != 0 || page.offset.Y <= to {
		t.Fatalf("block at %v, page at %v; want the page going on past %v", block.offset.Y, page.offset.Y, to)
	}

	// A touchpad's scroll stays on the page however long it pauses.
	w.wheelBegin()
	page.children = nil
	w.wheel(at, 0, 10, false)
	page.children = []*view{block}
	w.wheelLast = time.Time{}
	from := page.offset.Y
	w.wheel(at, 0, 10, false)
	if block.offset.Y != 0 || page.offset.Y != from+10 {
		t.Fatalf("block at %v, page at %v; want the page moved 10 from %v", block.offset.Y, page.offset.Y, from)
	}

	// Fingers landing again begin a scroll the block takes, the page back
	// at its top so the block is under the pointer.
	page.offset.Y = 0
	w.wheelBegin()
	w.wheel(at, 0, 10, false)
	if block.offset.Y != 10 {
		t.Fatalf("block at %v after a new scroll, want 10", block.offset.Y)
	}
}

// scrollByWindow is a window showing a 400-point scroll view of 6000
// points of content.
func scrollByWindow(eng *engine.Engine) (*window, *view) {
	visible := driver.ViewStyle{Opacity: 1}
	root := &view{id: 1, kind: driver.KindView, style: new(visible), frame: driver.Bounds{Size: driver.Size{Width: 300, Height: 400}}}
	scroll := &view{
		id: 2, kind: driver.KindScroll, style: new(visible), parent: root,
		frame: driver.Bounds{Size: driver.Size{Width: 300, Height: 400}},
		size:  driver.Size{Width: 300, Height: 6000},
	}
	root.children = []*view{scroll}
	w := &window{
		engine: eng, root: root.id, views: []*view{nil, root, scroll},
		animator: driver.NewAnimator(func(driver.Event) {}), ticking: true,
	}
	return w, scroll
}

func TestOverlayPopupBlocksClickThroughAndFindsPopupInput(t *testing.T) {
	visible := driver.ViewStyle{Opacity: 1}
	root := &view{id: 1, kind: driver.KindView, style: new(visible), frame: driver.Bounds{Size: driver.Size{Width: 400, Height: 400}}}
	behindBtn := &view{
		id: 2, kind: driver.KindView, parent: root, style: new(visible),
		events: 1 << driver.EventPress,
		frame:  driver.Bounds{Origin: driver.Point{X: 20, Y: 20}, Size: driver.Size{Width: 200, Height: 200}},
	}
	popup := &view{
		id: 3, kind: driver.KindView, parent: root, style: new(visible),
		props:  &driver.ViewProps{BeyondWindow: true},
		events: 1 << driver.EventPressOutside,
		frame:  driver.Bounds{Origin: driver.Point{X: 50, Y: 50}, Size: driver.Size{Width: 160, Height: 160}},
	}
	input := &view{
		id: 4, kind: driver.KindInput, parent: popup, style: new(visible),
		frame: driver.Bounds{Origin: driver.Point{X: 10, Y: 10}, Size: driver.Size{Width: 120, Height: 30}},
	}
	clearBtn := &view{
		id: 5, kind: driver.KindView, parent: popup, style: new(visible),
		events: 1 << driver.EventPress,
		frame:  driver.Bounds{Origin: driver.Point{X: 110, Y: 15}, Size: driver.Size{Width: 20, Height: 20}},
	}
	popup.children = []*view{input, clearBtn}
	root.children = []*view{behindBtn, popup}

	// Unmatched click on padding inside the overlay popup must not click through to behindBtn.
	if got := viewAt(root, driver.Point{X: 100, Y: 150}, func(v *view) bool { return v.events.Has(driver.EventPress) }); got != nil {
		t.Fatalf("viewAt on overlay popup padding leaked through to %v, want nil", got.id)
	}

	// Click on the KindInput inside the popup identifies that field for focusing.
	if got := popupInputTarget(popup, driver.Point{X: 80, Y: 70}); got != input {
		t.Fatalf("popupInputTarget on input = %v, want input (%d)", got, input.id)
	}

	// Click on the pressable clear button above the input yields nil so the button press runs.
	if got := popupInputTarget(popup, driver.Point{X: 165, Y: 75}); got != nil {
		t.Fatalf("popupInputTarget on clearBtn = %v, want nil", got)
	}

	// Click outside the popup still reaches behindBtn.
	if got := viewAt(root, driver.Point{X: 30, Y: 30}, func(v *view) bool { return v.events.Has(driver.EventPress) }); got != behindBtn {
		t.Fatalf("viewAt outside popup = %v, want behindBtn (%d)", got, behindBtn.id)
	}
}

func TestImageWaitsForLayoutAcrossBatches(t *testing.T) {
	picturesBefore := pictures
	pictures = &pictureCache{entries: map[pictureKey]*pictureEntry{}}
	defer func() { pictures = picturesBefore }()
	v := &view{id: 1, kind: driver.KindImage}
	w := &window{views: []*view{nil, v}}
	w.animator = driver.NewAnimator(nil)
	w.EnableImages()
	src := driver.ImageSource{Data: []byte(t.Name())}
	cfg := &driver.ImageConfig{Source: src}
	w.apply(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemImage, ID: 1, Payload: cfg}}})
	defer v.source.reset(driver.ImageSource{})
	if v.source.load != nil || v.source.pic != nil {
		t.Fatal("started a full-size decode before layout")
	}
	size := driver.Size{Width: 32, Height: 32}
	r := w.decodeRequest(v, &v.source)
	r.view = size
	key, ok := pictureCacheKey(src, r)
	if !ok {
		t.Fatal("uncacheable source")
	}
	pic := pictures.put(key, &picture{width: 32, height: 32})
	w.apply(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemFrame, ID: 1, Frame: driver.Bounds{Size: size}}}})
	if v.source.pic == nil || v.source.pic.data != pic.data {
		t.Fatal("first layout did not load the view-sized picture")
	}
}

func TestImageLoadCanSupplyLayout(t *testing.T) {
	v := &view{events: 1 << driver.EventLoad}
	v.source.src = driver.ImageSource{URI: "asset:photo.png"}
	if v.waitForImageLayout() {
		t.Fatal("OnLoad cannot size the view if loading waits for layout")
	}
}

func TestImageStillOptionReloadsAndDecodesFirstFrame(t *testing.T) {
	pal := color.Palette{color.RGBA{R: 255, A: 255}, color.RGBA{G: 255, A: 255}}
	g := &gif.GIF{}
	for i := range 2 {
		m := image.NewPaletted(image.Rect(0, 0, 4, 4), pal)
		for j := range m.Pix {
			m.Pix[j] = byte(i)
		}
		g.Image = append(g.Image, m)
		g.Delay = append(g.Delay, 5)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		t.Fatal(err)
	}

	anim, err := decodeImage(context.Background(), buf.Bytes(), decodeRequest{})
	if err != nil {
		t.Fatalf("decodeImage(still=false): %v", err)
	}
	if len(anim.frames) != 2 {
		t.Fatalf("animated frames = %d, want 2", len(anim.frames))
	}

	still, err := decodeImage(context.Background(), buf.Bytes(), decodeRequest{still: true})
	if err != nil {
		t.Fatalf("decodeImage(still=true): %v", err)
	}
	if still.frames != nil || still.plays != 0 {
		t.Fatalf("still decode kept frames=%d plays=%d, want nil and 0", len(still.frames), still.plays)
	}
	if !bytes.Equal(still.pix, anim.frames[0].Pix) {
		t.Fatal("still decode pixels differ from animated frame 0")
	}

	w := &window{}
	v := &view{kind: driver.KindImage}
	src := driver.ImageSource{URI: "https://example.com/a.gif"}
	if !w.setImage(v, &driver.ImageConfig{Source: src, Still: false}) {
		t.Fatal("initial setImage did not report changed")
	}
	if w.setImage(v, &driver.ImageConfig{Source: src, Still: false}) {
		t.Fatal("identical setImage unexpectedly reported changed")
	}
	if !w.setImage(v, &driver.ImageConfig{Source: src, Still: true}) {
		t.Fatal("toggling Still on encoded source did not trigger reload")
	}

	px := image.NewRGBA(image.Rect(0, 0, 2, 2))
	pxSrc := driver.ImageSource{Pixels: px, Version: 1}
	w.setImage(v, &driver.ImageConfig{Source: pxSrc, Still: false})
	if w.setImage(v, &driver.ImageConfig{Source: pxSrc, Still: true}) {
		t.Fatal("toggling Still on pixel source unexpectedly triggered reload")
	}
}

func TestPressOutsideGoesOnToViewUnderPointer(t *testing.T) {
	prevSettings, prevDraw := gtkSettingsGetDefault, gtkWidgetQueueDraw
	gtkSettingsGetDefault = func() uintptr { return 0 }
	gtkWidgetQueueDraw = func(uintptr) {}
	t.Cleanup(func() {
		gtkSettingsGetDefault = prevSettings
		gtkWidgetQueueDraw = prevDraw
	})

	var events []driver.Event
	eng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
		Event: func(_ uint32, ev driver.Event) { events = append(events, ev) },
	})
	t.Cleanup(eng.Close)

	visible := driver.ViewStyle{Opacity: 1}
	root := &view{
		id: 1, kind: driver.KindView, style: new(visible),
		frame: driver.Bounds{Size: driver.Size{Width: 400, Height: 400}},
	}
	target := &view{
		id: 2, kind: driver.KindView, parent: root, style: new(visible),
		events: 1<<driver.EventPress | 1<<driver.EventPressDown | 1<<driver.EventMouseDown | 1<<driver.EventContextMenu,
		frame:  driver.Bounds{Origin: driver.Point{X: 10, Y: 10}, Size: driver.Size{Width: 100, Height: 40}},
	}
	popup := &view{
		id: 3, kind: driver.KindView, parent: root, style: new(visible),
		events: 1 << driver.EventPressOutside,
		frame:  driver.Bounds{Origin: driver.Point{X: 200, Y: 200}, Size: driver.Size{Width: 120, Height: 120}},
	}
	layer := &view{
		id: 4, kind: driver.KindView, parent: root, style: &driver.ViewStyle{Opacity: 1, Hidden: true},
		frame: driver.Bounds{Origin: driver.Point{X: 200, Y: 0}, Size: driver.Size{Width: 100, Height: 100}},
	}
	hiddenPopup := &view{
		id: 5, kind: driver.KindView, parent: layer, style: new(visible),
		events: 1 << driver.EventPressOutside,
		frame:  driver.Bounds{Size: driver.Size{Width: 100, Height: 100}},
	}
	deletedPopup := &view{
		id: 6, kind: driver.KindView, parent: root, style: new(visible), deleted: true,
		events: 1 << driver.EventPressOutside,
		frame:  driver.Bounds{Origin: driver.Point{X: 300, Y: 0}, Size: driver.Size{Width: 100, Height: 100}},
	}
	layer.children = []*view{hiddenPopup}
	root.children = []*view{target, popup, layer, deletedPopup}

	w := &window{
		engine:   eng,
		root:     root.id,
		views:    []*view{nil, root, target, popup, layer, hiddenPopup, deletedPopup},
		animator: driver.NewAnimator(func(driver.Event) {}),
		ticking:  true,
	}

	// A primary press outside the open popup tells it, then goes on to the view under the pointer.
	outsidePt := driver.Point{X: 50, Y: 25}
	w.pointerDown(outsidePt, 1, 0, 0, 1)
	w.pointerUp(outsidePt)
	var sawOutside, sawPress bool
	for _, ev := range events {
		switch {
		case ev.Kind == driver.EventPressOutside && ev.ID == popup.id:
			sawOutside = true
		case ev.Kind == driver.EventPressOutside:
			t.Fatalf("EventPressOutside sent to hidden or deleted view %d", ev.ID)
		case ev.Kind == driver.EventPress && ev.ID == target.id:
			sawPress = true
		}
	}
	if !sawOutside || !sawPress {
		t.Fatalf("primary press outside events = %+v, want EventPressOutside on popup and EventPress on target", events)
	}

	// A secondary press outside also tells the popup and opens the context menu under the pointer.
	events = nil
	w.pointerDown(outsidePt, 3, 0, 0, 1)
	sawOutside = false
	var sawContext bool
	for _, ev := range events {
		if ev.Kind == driver.EventPressOutside && ev.ID == popup.id {
			sawOutside = true
		}
		if ev.Kind == driver.EventContextMenu && ev.ID == target.id {
			sawContext = true
		}
	}
	if !sawOutside || !sawContext {
		t.Fatalf("secondary press outside events = %+v, want EventPressOutside on popup and EventContextMenu on target", events)
	}
}

func TestScrollbarDragSuppressesHoverAndMouseMove(t *testing.T) {
	prevDraw := gtkWidgetQueueDraw
	gtkWidgetQueueDraw = func(uintptr) {}
	t.Cleanup(func() { gtkWidgetQueueDraw = prevDraw })

	var events []driver.Event
	eng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
		Event: func(_ uint32, ev driver.Event) { events = append(events, ev) },
	})
	t.Cleanup(eng.Close)

	visible := driver.ViewStyle{Opacity: 1}
	scroll := &view{
		id: 1, kind: driver.KindScroll, style: new(visible),
		frame: driver.Bounds{Size: driver.Size{Width: 300, Height: 200}},
		size:  driver.Size{Width: 300, Height: 1000},
	}
	row1 := &view{
		id: 2, kind: driver.KindView, parent: scroll, style: new(visible),
		events: 1<<driver.EventMouseEnter | 1<<driver.EventMouseLeave | 1<<driver.EventMouseMove,
		frame:  driver.Bounds{Origin: driver.Point{X: 0, Y: 0}, Size: driver.Size{Width: 300, Height: 80}},
	}
	row2 := &view{
		id: 3, kind: driver.KindView, parent: scroll, style: new(visible),
		events: 1<<driver.EventMouseEnter | 1<<driver.EventMouseLeave | 1<<driver.EventMouseMove,
		frame:  driver.Bounds{Origin: driver.Point{X: 0, Y: 80}, Size: driver.Size{Width: 300, Height: 80}},
	}
	scroll.children = []*view{row1, row2}

	w := &window{
		engine:   eng,
		root:     scroll.id,
		views:    []*view{nil, scroll, row1, row2},
		animator: driver.NewAnimator(func(driver.Event) {}),
		ticking:  true,
	}

	// Hover row1 first.
	w.movePointer(driver.Point{X: 100, Y: 40}, 0)
	events = nil

	// Press the shown scrollbar on the right edge and drag across row2.
	w.showBar(scroll)
	barPt := driver.Point{X: 295, Y: 20}
	if bar, _ := barAt(scroll, barPt); bar != scroll {
		t.Fatalf("barAt(%+v) = %v, want scroll", barPt, bar)
	}
	if !w.pressBar(barPt) {
		t.Fatal("pressBar(barPt) = false, want true")
	}
	events = nil

	w.movePointer(driver.Point{X: 100, Y: 120}, gdkButton1)
	for _, ev := range events {
		if ev.Kind == driver.EventMouseEnter || ev.Kind == driver.EventMouseLeave || ev.Kind == driver.EventMouseMove {
			t.Fatalf("unexpected pointer event %+v during scrollbar drag", ev)
		}
	}
}

func TestFrontmostSiblingAbsorbsMouseDownAndPress(t *testing.T) {
	prevSettings, prevDraw := gtkSettingsGetDefault, gtkWidgetQueueDraw
	gtkSettingsGetDefault = func() uintptr { return 0 }
	gtkWidgetQueueDraw = func(uintptr) {}
	t.Cleanup(func() {
		gtkSettingsGetDefault = prevSettings
		gtkWidgetQueueDraw = prevDraw
	})

	var events []driver.Event
	eng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
		Event: func(_ uint32, ev driver.Event) { events = append(events, ev) },
	})
	t.Cleanup(eng.Close)

	visible := driver.ViewStyle{Opacity: 1}
	root := &view{
		id: 1, kind: driver.KindView, style: new(visible),
		frame: driver.Bounds{Size: driver.Size{Width: 400, Height: 400}},
	}
	behindRow := &view{
		id: 2, kind: driver.KindView, parent: root, style: new(visible),
		events: 1<<driver.EventMouseDown | 1<<driver.EventPressDown | 1<<driver.EventPress | 1<<driver.EventContextMenu,
		frame:  driver.Bounds{Origin: driver.Point{X: 0, Y: 0}, Size: driver.Size{Width: 400, Height: 100}},
	}
	// Custom scrollbar sibling (like base.Scrollbar) sits above the scroll content
	// with EventTouch (Responder) and no EventMouseDown or EventPress.
	customScrollbar := &view{
		id: 3, kind: driver.KindView, parent: root, style: new(visible),
		events: 1 << driver.EventTouch,
		frame:  driver.Bounds{Origin: driver.Point{X: 384, Y: 0}, Size: driver.Size{Width: 16, Height: 400}},
	}
	root.children = []*view{behindRow, customScrollbar}

	w := &window{
		engine:   eng,
		root:     root.id,
		views:    []*view{nil, root, behindRow, customScrollbar},
		animator: driver.NewAnimator(func(driver.Event) {}),
		ticking:  true,
	}

	barPt := driver.Point{X: 392, Y: 40}
	if w.mouseButtonDown(driver.MouseButtonLeft, barPt, driver.Modifiers{}) {
		t.Fatal("mouseButtonDown on custom scrollbar leaked to behindRow")
	}
	w.pointerDown(barPt, 1, 0, 0, 1)
	w.pointerUp(barPt)
	for _, ev := range events {
		if ev.ID == behindRow.id {
			t.Fatalf("unexpected event %+v leaked through customScrollbar to behindRow", ev)
		}
	}

	// Clicking directly on behindRow (away from customScrollbar) still reaches behindRow.
	events = nil
	rowPt := driver.Point{X: 100, Y: 40}
	if !w.mouseButtonDown(driver.MouseButtonLeft, rowPt, driver.Modifiers{}) {
		t.Fatal("mouseButtonDown directly on behindRow returned false, want true")
	}
}

func TestCaptureOverlaySkipsMutationsDuringBackdropAndTrayWalk(t *testing.T) {
	root := &view{id: 1, kind: driver.KindView}
	popupView := &view{id: 2, kind: driver.KindView, parent: root, widget: 0x100, props: &driver.ViewProps{BeyondWindow: true}}
	topmostView := &view{id: 3, kind: driver.KindView, parent: root, widget: 0x200, props: &driver.ViewProps{Topmost: true}}
	root.children = []*view{popupView, topmostView}

	const sentinelNode = uintptr(0xdead)
	p := &overlayPopup{v: popupView, node: sentinelNode, above: []uintptr{0xbeef}}
	w := &window{
		root:          root.id,
		overlayPopups: []*overlayPopup{p},
		backdropStop:  topmostView,
		backdropPath:  map[*view]*view{root: topmostView},
	}

	// Popup not on backdropPath is skipped from the window's backdrop without
	// mutating its cached render node or shared Topmost nodes.
	if !w.captureOverlay(root, popupView.widget, 0) {
		t.Fatal("captureOverlay did not skip off-path popup during backdrop pass")
	}
	if p.node != sentinelNode || len(p.above) != 1 {
		t.Fatalf("backdrop pass mutated popup state: node=%#x above=%v", p.node, p.above)
	}

	// Topmost overlay on backdropPath must fall through to backdropPath walking
	// instead of entering shareTopmost.
	if w.captureOverlay(root, topmostView.widget, 0) {
		t.Fatal("captureOverlay intercepted Topmost overlay during backdrop pass")
	}
	if len(p.above) != 1 {
		t.Fatalf("backdrop pass mutated popup above list: %v", p.above)
	}

	// Popup on backdropPath (e.g. a frosted child inside the popup) must fall
	// through so snapshotChildWidget descends along backdropPath.
	w.backdropPath = map[*view]*view{root: popupView}
	if w.captureOverlay(root, popupView.widget, 0) {
		t.Fatal("captureOverlay blocked backdropPath descent into popup")
	}

	// Tray walks never capture or share overlays.
	w.backdropStop = nil
	w.backdropPath = nil
	w.trayWalk = true
	if w.captureOverlay(root, popupView.widget, 0) || w.captureOverlay(root, topmostView.widget, 0) {
		t.Fatal("captureOverlay ran during trayWalk")
	}
}

// TestWheelTurnsSidewaysRow turns a mouse wheel over a row that only
// scrolls sideways: with no vertical view able to move, the turn scrolls
// the row; inside a list that can move, the list takes it; a touchpad's
// vertical swipe never turns sideways.
func TestWheelTurnsSidewaysRow(t *testing.T) {
	eng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{})
	t.Cleanup(eng.Close)
	w, list := scrollByWindow(eng)
	visible := driver.ViewStyle{Opacity: 1}
	row := &view{
		id: 3, kind: driver.KindScroll, style: new(visible), parent: list,
		scroll: &driver.ScrollConfig{Horizontal: true},
		frame:  driver.Bounds{Size: driver.Size{Width: 300, Height: 100}},
		size:   driver.Size{Width: 900, Height: 100},
	}
	list.children = []*view{row}
	w.views = append(w.views, row)
	at := driver.Point{X: 150, Y: 50}

	w.wheel(at, 0, 1, true)
	if list.offset.Y == 0 || row.offset.X != 0 {
		t.Fatalf("list at %v, row at %v; want the list to take the wheel", list.offset.Y, row.offset.X)
	}

	// Reaching an edge of a scrollable vertical list never diverts a vertical
	// wheel turn into a nested horizontal row.
	list.offset.Y = 0
	row.offset.X = 100
	w.wheelLast = time.Time{}
	w.wheel(at, 0, -1, true)
	if row.offset.X != 100 || list.offset.Y != 0 {
		t.Fatalf("at vertical edge: row at %v, list at %v; want neither moving", row.offset.X, list.offset.Y)
	}

	row.offset.X = 0
	list.size.Height = 400    // nothing to scroll vertically
	w.wheelLast = time.Time{} // a new scroll
	// A touchpad's vertical swipe never turns sideways.
	w.wheelBegin()
	w.wheel(at, 0, 10, false)
	w.wheelEnd()
	if row.offset.X != 0 || list.offset.Y != 0 {
		t.Fatalf("touchpad vertical swipe moved row=%v list=%v, want 0/0", row.offset.X, list.offset.Y)
	}

	w.wheel(at, 0, 1, true)
	if row.offset.X != 45 || list.offset.Y != 0 {
		t.Fatalf("row at %v, list at %v; want the row moved to 45", row.offset.X, list.offset.Y)
	}
}

// TestWheelLatchLifecycle checks that scroll ownership ends cleanly on
// touchpad gesture end, pointer leave, and view deletion, does not leak
// across unrelated views or resurrect expired latches, and is not stolen
// by an OnWheel view sliding under the pointer.
func TestWheelLatchLifecycle(t *testing.T) {
	eng, wheelID := startWheelEngine(t, engine.Options{})
	visible := driver.ViewStyle{Opacity: 1}
	root := &view{id: wheelID + 1, kind: driver.KindView, style: new(visible), frame: driver.Bounds{Size: driver.Size{Width: 600, Height: 400}}}
	left := &view{
		id: wheelID + 2, kind: driver.KindScroll, style: new(visible), parent: root,
		frame: driver.Bounds{Origin: driver.Point{X: 0, Y: 0}, Size: driver.Size{Width: 300, Height: 400}},
		size:  driver.Size{Width: 300, Height: 1200},
	}
	right := &view{
		id: wheelID + 3, kind: driver.KindScroll, style: new(visible), parent: root,
		frame: driver.Bounds{Origin: driver.Point{X: 300, Y: 0}, Size: driver.Size{Width: 300, Height: 400}},
		size:  driver.Size{Width: 300, Height: 1200},
	}
	root.children = []*view{left, right}
	w := &window{
		engine:   eng,
		root:     root.id,
		views:    placeViews(root, left, right),
		animator: driver.NewAnimator(func(driver.Event) {}),
		ticking:  true,
	}
	atLeft := driver.Point{X: 100, Y: 100}
	atRight := driver.Point{X: 400, Y: 100}

	// 1. After wheelEnd, a smooth scroll over another view targets that view
	// instead of staying stuck on left.
	w.wheelBegin()
	w.wheel(atLeft, 0, 20, false)
	if left.offset.Y != 20 {
		t.Fatalf("left offset = %v, want 20", left.offset.Y)
	}
	w.wheelEnd()
	w.wheel(atRight, 0, 15, false)
	if right.offset.Y != 15 || left.offset.Y != 20 {
		t.Fatalf("after wheelEnd: left=%v right=%v, want 20/15", left.offset.Y, right.offset.Y)
	}

	// 2. Pointer leave breaks both gesture and notch latches, while leaving
	// w.wheeled set when a touchpad glide is still in flight.
	w.wheelBegin()
	w.wheel(atLeft, 0, 10, false)
	h := registerWindow(w)
	w.handle = h
	t.Cleanup(func() { windowHandles.Delete(h) })
	leaveCallback(0, h)
	if w.wheelGesture || !w.wheelLast.IsZero() || w.wheeled != nil {
		t.Fatalf("leave without glide left gesture=%v last=%v wheeled=%v", w.wheelGesture, w.wheelLast, w.wheeled)
	}
	w.wheelBegin()
	w.wheel(atLeft, 0, 10, false)
	w.wheelDecelerate(0, 0, 2000, true)
	if left.glide == nil || w.wheelMotion == nil || w.wheelGesture {
		t.Fatalf("after decelerate: glide=%v motion=%v gesture=%v", left.glide, w.wheelMotion, w.wheelGesture)
	}
	leaveCallback(0, h)
	if w.wheeled != left || w.wheelMotion == nil {
		t.Fatalf("leave during glide cleared wheeled=%v motion=%v", w.wheeled, w.wheelMotion)
	}
	w.stopWheelGlide()

	// 3. Deleting the latched view mid-scroll clears w.wheeled cleanly.
	w.wheelBegin()
	w.wheel(atLeft, 0, 10, false)
	w.delete(left)
	if w.wheeled != nil || !w.wheelLast.IsZero() {
		t.Fatalf("delete left wheeled=%v last=%v, want nil/zero", w.wheeled, w.wheelLast)
	}
	w.wheel(atRight, 0, 10, false)
	if right.offset.Y != 25 {
		t.Fatalf("after deleting left, right offset = %v, want 25", right.offset.Y)
	}

	// 4. An OnWheel child sliding under the pointer does not steal an active
	// touchpad gesture on right, while Ctrl+wheel still reaches OnWheel.
	onWheel := &view{
		id: wheelID, kind: driver.KindView, style: new(visible), parent: right,
		events: 1 << driver.EventWheel,
		frame:  driver.Bounds{Size: driver.Size{Width: 300, Height: 400}},
	}
	w.views[onWheel.id] = onWheel
	w.wheelBegin()
	w.wheel(atRight, 0, 10, false) // right owns the gesture before onWheel appears
	right.children = []*view{onWheel}
	if w.wheelTaken(0, atRight, 0, 10, true) {
		t.Fatal("OnWheel child stole an active touchpad scroll from its scroll view")
	}
	if !w.wheelTaken(gdkControl, atRight, 0, -wheelNotch, false) {
		t.Fatal("Ctrl+wheel did not reach OnWheel view")
	}
	right.children = nil
	w.wheelEnd()

	// 5. An expired latch followed by a no-op turn at an edge is not resurrected.
	right.offset.Y = 0
	w.wheel(atRight, 0, 1, true)
	w.wheelLast = time.Time{} // expire the latch
	right.offset.Y = 0
	w.wheel(atRight, 0, -1, true) // at top edge: cannot move
	if w.wheeled != nil || !w.wheelLast.IsZero() {
		t.Fatalf("no-op turn after expiry left wheeled=%v last=%v, want nil/zero", w.wheeled, w.wheelLast)
	}
}

// TestAccessibilityOrientation gives GTK a view's orientation as a
// GtkOrientation, and resets it when the view has none.
func TestAccessibilityOrientation(t *testing.T) {
	const orientationProp = int32(43)
	prevEnums := enums
	prevInit, prevUnset, prevSetInt := gValueInit, gValueUnset, gValueSetInt
	prevSetBool, prevSetStr := gValueSetBoolean, gValueSetString
	prevUpdateProp, prevResetProp := gtkAccessibleUpdatePropertyValue, gtkAccessibleResetProperty
	prevUpdateState, prevResetState := gtkAccessibleUpdateStateValue, gtkAccessibleResetState
	t.Cleanup(func() {
		enums = prevEnums
		gValueInit, gValueUnset, gValueSetInt = prevInit, prevUnset, prevSetInt
		gValueSetBoolean, gValueSetString = prevSetBool, prevSetStr
		gtkAccessibleUpdatePropertyValue, gtkAccessibleResetProperty = prevUpdateProp, prevResetProp
		gtkAccessibleUpdateStateValue, gtkAccessibleResetState = prevUpdateState, prevResetState
	})
	enums = map[string]map[string]int32{
		"property": {"label": 1, "description": 2, "value-text": 3, "orientation": orientationProp},
		"state":    {"disabled": -1, "selected": -1, "checked": -1, "pressed": -1, "expanded": -1, "hidden": -1, "busy": -1, "invalid": -1},
	}
	var lastType uintptr
	gValueInit = func(_ *gValue, typ uintptr) { lastType = typ }
	gValueUnset = func(*gValue) {}
	gValueSetInt = func(v *gValue, n int32) { v.data[0] = uint64(uint32(n)) }
	gValueSetBoolean = func(v *gValue, n int32) { v.data[0] = uint64(uint32(n)) }
	gValueSetString = func(*gValue, *byte) {}
	gtkAccessibleUpdateStateValue = func(uintptr, int32, *int32, *gValue) {}
	gtkAccessibleResetState = func(uintptr, int32) {}
	var ops []string
	gtkAccessibleUpdatePropertyValue = func(_ uintptr, _ int32, prop *int32, val *gValue) {
		if *prop == orientationProp {
			if lastType != gTypeInt {
				t.Errorf("orientation GType = %d, want gTypeInt (%d)", lastType, gTypeInt)
			}
			ops = append(ops, strconv.Itoa(int(int32(val.data[0]))))
		}
	}
	gtkAccessibleResetProperty = func(_ uintptr, prop int32) {
		if prop == orientationProp {
			ops = append(ops, "reset")
		}
	}
	w := &window{}
	v := &view{widget: 1, props: &driver.ViewProps{Role: driver.RoleAdjustable, Orientation: driver.AccessibilityVertical}}
	w.updateAccess(v)
	v.ownProps().Orientation = driver.AccessibilityHorizontal
	w.updateAccess(v)
	v.ownProps().Orientation = driver.AccessibilityOrientationNone
	w.updateAccess(v)
	if got, want := strings.Join(ops, " "), "1 0 reset"; got != want {
		t.Fatalf("orientation ops = %q, want %q", got, want)
	}
}

// TestBulkDetachReleasesNativeTargets checks that views holding native
// widgets leave none counted on their old ancestors, which GTK's picking
// would go on entering, however a batch takes them out.
func TestBulkDetachReleasesNativeTargets(t *testing.T) {
	w := &window{root: 1, animator: driver.NewAnimator(func(driver.Event) {})}
	w.views = make([]*view, 7)
	add := func(id driver.NodeID, parent *view) *view {
		v := &view{win: w, id: id, kind: driver.KindView, style: &driver.DefaultViewStyle, props: &driver.ZeroViewProps, parent: parent}
		if parent != nil {
			parent.children = append(parent.children, v)
		}
		w.views[id] = v
		return v
	}
	root := add(1, nil)
	box := add(2, root)
	plain, removed, deleted, kept := add(3, box), add(4, box), add(5, box), add(6, box)
	for _, v := range []*view{removed, deleted, kept} {
		w.setNativeTarget(v, true)
	}
	if root.pickNatives != 3 || box.pickNatives != 3 || plain.pickNatives != 0 {
		t.Fatalf("natives counted: root=%d box=%d plain=%d, want 3, 3, 0", root.pickNatives, box.pickNatives, plain.pickNatives)
	}
	w.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemRemove, ID: 3},
		{Kind: driver.ItemRemove, ID: 4},
		{Kind: driver.ItemDelete, ID: 5},
	}})
	if root.pickNatives != 1 || box.pickNatives != 1 || removed.pickNatives != 1 {
		t.Fatalf("after taking two out: root=%d box=%d removed=%d, want 1 each", root.pickNatives, box.pickNatives, removed.pickNatives)
	}
	if !slices.Equal(box.children, []*view{kept}) {
		t.Fatalf("box keeps %d children, want the one left", len(box.children))
	}
	w.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{{Kind: driver.ItemInsert, ID: 4, Parent: 1}}})
	if root.pickNatives != 2 || box.pickNatives != 1 {
		t.Fatalf("after moving one to the root: root=%d box=%d, want 2, 1", root.pickNatives, box.pickNatives)
	}
}

func TestBulkDetachPreservesOrderSplitAndBlending(t *testing.T) {
	w := &window{
		root:     1,
		animator: driver.NewAnimator(func(driver.Event) {}),
	}
	makeView := func(id driver.NodeID, kind driver.ViewKind, blend driver.BlendMode) *view {
		s := driver.DefaultViewStyle
		s.BlendMode = blend
		v := &view{
			win:   w,
			id:    id,
			kind:  kind,
			style: &s,
			props: &driver.ZeroViewProps,
		}
		for len(w.views) <= int(id) {
			w.views = append(w.views, nil)
		}
		w.views[id] = v
		return v
	}

	// Build a KindScroll root with scrollContent != 0, 8 children, scrollContentSplit = 5:
	//   indices 0..4 (before split): IDs 2, 3(blend), 4, 5(blend), 6
	//   indices 5..7 (at/after split): IDs 7(blend), 8, 9(blend)
	// Plus an extra unattached view (ID 10) inserted after the bulk removals,
	// and a subtree (parent ID 11 with children 12, 13) deleted child-before-parent.
	root := makeView(1, driver.KindScroll, driver.BlendNormal)
	root.scrollContent = 1 // non-zero sentinel to exercise scrollContentSplit tracking
	root.scrollContentSplit = 5

	blends := map[driver.NodeID]driver.BlendMode{
		3: driver.BlendMultiply,
		5: driver.BlendScreen,
		7: driver.BlendMultiply,
		9: driver.BlendOverlay,
	}
	for id := driver.NodeID(2); id <= 9; id++ {
		bm := blends[id]
		if bm == 0 {
			bm = driver.BlendNormal
		}
		c := makeView(id, driver.KindView, bm)
		c.parent = root
		root.children = append(root.children, c)
		if bm != driver.BlendNormal {
			root.blendingChildren++
		}
	}
	extra := makeView(10, driver.KindView, driver.BlendNormal)

	// Subtree where children are deleted before their parent in the same batch.
	subParent := makeView(11, driver.KindView, driver.BlendNormal)
	subParent.parent = root
	root.children = append(root.children, subParent)
	subChild1 := makeView(12, driver.KindView, driver.BlendMultiply)
	subChild1.parent = subParent
	subChild2 := makeView(13, driver.KindView, driver.BlendNormal)
	subChild2.parent = subParent
	subParent.children = []*view{subChild1, subChild2}
	subParent.blendingChildren = 1

	// Bulk remove/delete:
	// - before split: remove 2, delete 3(blend), delete 5(blend) -> surviving before split: 4, 6 (split = 2)
	// - after split: delete 7(blend), remove 8 -> surviving after split: 9(blend)
	// - child-before-parent delete: delete 12, delete 13, delete 11
	// - then insert 10 before 9 (must flush detaches first so sibling order is compacted)
	w.apply(&driver.MountBatch{
		Root: 1,
		Items: []driver.MountItem{
			{Kind: driver.ItemRemove, ID: 2},
			{Kind: driver.ItemDelete, ID: 3},
			{Kind: driver.ItemDelete, ID: 5},
			{Kind: driver.ItemDelete, ID: 7},
			{Kind: driver.ItemRemove, ID: 8},
			{Kind: driver.ItemDelete, ID: 12},
			{Kind: driver.ItemDelete, ID: 13},
			{Kind: driver.ItemDelete, ID: 11},
			{Kind: driver.ItemInsert, ID: 10, Parent: 1, Before: 9},
		},
	})

	wantIDs := []driver.NodeID{4, 6, 10, 9}
	gotIDs := make([]driver.NodeID, len(root.children))
	for i, c := range root.children {
		gotIDs[i] = c.id
		if c.parent != root {
			t.Errorf("child %d parent = %v, want root", c.id, c.parent)
		}
	}
	if !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("root.children = %v, want %v", gotIDs, wantIDs)
	}
	if root.scrollContentSplit != 2 {
		t.Fatalf("root.scrollContentSplit = %d, want 2", root.scrollContentSplit)
	}
	if root.blendingChildren != 1 {
		t.Fatalf("root.blendingChildren = %d, want 1", root.blendingChildren)
	}
	for _, id := range []driver.NodeID{2, 8} {
		v := w.view(id)
		if v == nil || v.parent != nil || v.deleted {
			t.Errorf("removed view %d: v=%v parent=%v deleted=%v", id, v, v.parent, v.deleted)
		}
	}
	for _, id := range []driver.NodeID{3, 5, 7, 11, 12, 13} {
		if w.view(id) != nil {
			t.Errorf("deleted view %d still in w.views", id)
		}
	}
	if !subParent.deleted || !subChild1.deleted || !subChild2.deleted || extra.parent != root {
		t.Fatalf("unexpected state: subDeleted=(%v,%v,%v) extraParent=%v", subParent.deleted, subChild1.deleted, subChild2.deleted, extra.parent)
	}

	// Bulk delete all remaining children at the end of a batch (trailing flush).
	w.apply(&driver.MountBatch{
		Root: 1,
		Items: []driver.MountItem{
			{Kind: driver.ItemDelete, ID: 4},
			{Kind: driver.ItemDelete, ID: 6},
			{Kind: driver.ItemDelete, ID: 10},
			{Kind: driver.ItemDelete, ID: 9},
		},
	})
	if len(root.children) != 0 || root.scrollContentSplit != 0 || root.blendingChildren != 0 {
		t.Fatalf("after clearing root: children=%d split=%d blending=%d, want 0/0/0", len(root.children), root.scrollContentSplit, root.blendingChildren)
	}
}

func TestCanReleasePressGuardsDisabledHiddenNonInteractiveAndDetached(t *testing.T) {
	var events []driver.EventKind
	e := engine.Start(portalTestPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
		CheckCommits: true,
		Event:        func(_ uint32, ev driver.Event) { events = append(events, ev.Kind) },
	})
	t.Cleanup(e.Close)

	w := &window{root: 1, engine: e}
	visible := func() *driver.ViewStyle { return &driver.ViewStyle{Opacity: 1} }
	root := &view{id: 1, win: w, style: visible(), frame: driver.Bounds{Size: driver.Size{Width: 200, Height: 200}}}
	parent := &view{id: 2, win: w, parent: root, style: visible(), props: &driver.ViewProps{}, frame: driver.Bounds{Size: driver.Size{Width: 200, Height: 200}}}
	btn := &view{id: 3, win: w, parent: parent, style: visible(), props: &driver.ViewProps{}, frame: driver.Bounds{Size: driver.Size{Width: 100, Height: 40}},
		events: 1<<driver.EventPress | 1<<driver.EventPressDown | 1<<driver.EventPressUp}
	parent.children = []*view{btn}
	root.children = []*view{parent}
	w.views = []*view{nil, root, parent, btn}

	if !w.canReleasePress(btn) {
		t.Fatal("eligible view was rejected")
	}

	// PointerEventsBoxNone on the pressed view itself stays eligible for bubbled presses.
	btn.props.PointerEvents = driver.PointerEventsBoxNone
	if !w.canReleasePress(btn) {
		t.Fatal("PointerEventsBoxNone on pressed view itself was rejected")
	}
	btn.props.PointerEvents = driver.PointerEventsAuto

	at := driver.Point{X: 20, Y: 20}
	checkSuppressed := func(name string, mutate, restore func()) {
		t.Helper()
		events = nil
		w.pointerDown(at, 1, 0, 0, 1)
		mutate()
		w.pointerUp(at)
		restore()
		if !slices.Contains(events, driver.EventPressUp) {
			t.Fatalf("%s: expected EventPressUp to pair with EventPressDown, got %v", name, events)
		}
		if slices.Contains(events, driver.EventPress) {
			t.Fatalf("%s: EventPress fired after target became ineligible, got %v", name, events)
		}
	}

	checkSuppressed("disabled self", func() { btn.props.Disabled = true }, func() { btn.props.Disabled = false })
	checkSuppressed("disabled ancestor", func() { parent.props.Disabled = true }, func() { parent.props.Disabled = false })
	checkSuppressed("hidden self", func() { btn.style.Hidden = true }, func() { btn.style.Hidden = false })
	checkSuppressed("hidden ancestor", func() { parent.style.Hidden = true }, func() { parent.style.Hidden = false })
	checkSuppressed("animated zero-opacity ancestor",
		func() { parent.animated = &driver.AnimatedValues{Set: 1 << driver.PropOpacity, Opacity: 0} },
		func() { parent.animated = nil })
	checkSuppressed("pointer-events none self", func() { btn.props.PointerEvents = driver.PointerEventsNone }, func() { btn.props.PointerEvents = driver.PointerEventsAuto })
	checkSuppressed("pointer-events box-only ancestor", func() { parent.props.PointerEvents = driver.PointerEventsBoxOnly }, func() { parent.props.PointerEvents = driver.PointerEventsAuto })
	checkSuppressed("detached", func() { btn.parent = nil; parent.children = nil }, func() { btn.parent = parent; parent.children = []*view{btn} })

	// Covered by a modal while inside-modal stays eligible.
	modal := &view{id: 4, kind: driver.KindModal, win: w, parent: root, style: visible(), props: &driver.ViewProps{}}
	modalBtn := &view{id: 5, win: w, parent: modal, style: visible(), props: &driver.ViewProps{}}
	modal.children = []*view{modalBtn}
	root.children = append(root.children, modal)
	w.views = append(w.views, modal, modalBtn)
	w.invalidateFocusScope()
	if w.canReleasePress(btn) {
		t.Fatal("view covered by a modal was allowed to complete press")
	}
	if !w.canReleasePress(modalBtn) {
		t.Fatal("view inside active modal was rejected")
	}
	modal.style.Opacity = 0
	if !w.canReleasePress(modalBtn) {
		t.Fatal("view inside fading-in zero-opacity modal was rejected")
	}
	modal.style.Opacity = 1
}

func TestBlockNativeCancelsOtherPanAndPreservesOwnPan(t *testing.T) {
	var panPhases []driver.GesturePhase
	p := portalTestPlatform{}
	eng := engine.Start(p, func(*core.Scope) core.Node {
		return core.View{
			Style: core.Style{Width: core.Pt(200), Height: core.Pt(200)},
			OnPan: func(e core.PanEvent) { panPhases = append(panPhases, e.Phase) },
		}
	}, engine.Options{})
	t.Cleanup(eng.Close)
	eng.Resize(driver.Size{Width: 200, Height: 200}, driver.Geometry{})

	visible := &driver.ViewStyle{Opacity: 1}
	root := &view{id: 1, kind: driver.KindView, style: visible, frame: driver.Bounds{Size: driver.Size{Width: 200, Height: 200}}}
	outer := &view{id: 2, kind: driver.KindView, parent: root, style: visible, frame: driver.Bounds{Size: driver.Size{Width: 200, Height: 200}}, events: 1 << driver.EventPan}
	root.children = []*view{outer}
	w := &window{
		engine:   eng,
		root:     root.id,
		views:    []*view{nil, root, outer},
		animator: driver.NewAnimator(func(driver.Event) {}),
	}
	outer.win = w
	root.win = w

	// 1. Pending pan on outer is cleared silently when another node (3) blocks native.
	w.panDown(driver.Point{X: 20, Y: 20}, driver.PointerMouse)
	if w.panning == nil || w.panning.v != outer {
		t.Fatalf("panDown did not start pending pan on outer: %+v", w.panning)
	}
	w.setBlockNative(3)
	if w.panning != nil {
		t.Fatal("setBlockNative(3) did not clear pending pan on outer (id=2)")
	}

	// 2. While blockNative == 3, panDown does not start a new pan on outer (id=2).
	w.panDown(driver.Point{X: 20, Y: 20}, driver.PointerMouse)
	if w.panning != nil {
		t.Fatal("panDown started pan on outer while another node held blockNative")
	}

	// 3. Clearing blockNative allows panDown again; own ID (2) preserves active pan, other ID (3) cancels it.
	w.setBlockNative(0)
	w.panDown(driver.Point{X: 20, Y: 20}, driver.PointerMouse)
	if w.panning == nil {
		t.Fatal("panDown failed after setBlockNative(0)")
	}
	w.panning.active = true
	w.panning.lastPage = driver.Point{X: 40, Y: 20}
	w.setBlockNative(outer.id)
	if w.panning == nil || !w.panning.active {
		t.Fatal("setBlockNative(outer.id) cancelled outer's own pan")
	}
	w.setBlockNative(3)
	if w.panning != nil {
		t.Fatal("setBlockNative(3) did not cancel active pan on outer")
	}
}

// TestATakenReleaseEndsTheMirroredCursor ends the cursor shown on the grabbed widget when a drag keeps the button's release from the window.
func TestATakenReleaseEndsTheMirroredCursor(t *testing.T) {
	prev := gtkWidgetSetCursor
	t.Cleanup(func() { gtkWidgetSetCursor = prev })
	cursors := map[uintptr]uintptr{101: 7}
	gtkWidgetSetCursor = func(widget, cursor uintptr) { cursors[widget] = cursor }
	w := &window{surface: 100, grabCursorWidget: 101, pointerState: gdkButton1}
	w.releaseTaken(driver.Point{})
	if w.grabCursorWidget != 0 || cursors[101] != 0 || w.pointerState != 0 {
		t.Errorf("after the release: widget %d, cursor %d, state %d; want none", w.grabCursorWidget, cursors[101], w.pointerState)
	}
}
