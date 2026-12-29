//go:build linux && !android

package linux

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
)

func wheelRig(t *testing.T) (*window, *view) {
	t.Helper()
	eng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{})
	t.Cleanup(eng.Close)
	return scrollByWindow(eng)
}

// A finger beside the edge, where no bar shows, scrolls the content and grabs no bar.
func TestAFingerOnTheBarsStripScrollsTheContent(t *testing.T) {
	prev := gdkDeviceGetSource
	gdkDeviceGetSource = func(uintptr) int32 { return gdkSourceTouchscreen }
	t.Cleanup(func() { gdkDeviceGetSource = prev })
	w, v := wheelRig(t)
	v.offset.Y = 100
	w.pointerDown(driver.Point{X: 295, Y: 300}, 1, 1, 0, 1)
	if v.offset.Y != 100 || w.barDrag != nil {
		t.Fatalf("the finger took the bar, at %v", v.offset.Y)
	}
	w.touchMove(driver.Point{X: 295, Y: 280})
	w.touchMove(driver.Point{X: 295, Y: 260})
	if v.offset.Y != 120 {
		t.Errorf("the drag moved the content to %v, want 120", v.offset.Y)
	}
}

// A touchpad scroll a little off the vertical over a row scrolls the page around it.
func TestATouchpadScrollGoesAlongItsAxis(t *testing.T) {
	w, page := wheelRig(t)
	row := &view{id: 3, kind: driver.KindScroll, style: new(driver.ViewStyle{Opacity: 1}), parent: page,
		frame: driver.Bounds{Size: driver.Size{Width: 300, Height: 300}}, size: driver.Size{Width: 2000, Height: 300}}
	row.ownScroll().Horizontal = true
	page.children = []*view{row}
	w.views = append(w.views, row)
	at := driver.Point{X: 150, Y: 100}
	scroll := func(dx, dy float64) {
		w.wheelBegin()
		for range 5 {
			w.wheel(at, dx, dy, false)
		}
		w.wheelEnd()
	}
	scroll(1, 20)
	if page.offset.Y != 100 || row.offset.X != 0 {
		t.Errorf("scrolled down, the page is at %v and the row at %v, want 100 and 0", page.offset.Y, row.offset.X)
	}
	scroll(20, 1)
	if page.offset.Y != 100 || row.offset.X != 100 {
		t.Errorf("scrolled right, the page is at %v and the row at %v, want 100 and 100", page.offset.Y, row.offset.X)
	}
	// Alone with a page that fits, the row takes the little that goes its way.
	page.size, page.offset = page.frame.Size, driver.Point{}
	scroll(1, 20)
	if row.offset.X != 105 {
		t.Errorf("in a page that fits the row is at %v, want 105", row.offset.X)
	}
}

// Fingers resting on the touchpad hold a paging view until they lift.
func TestFingersRestingOnTheTouchpadHoldAPage(t *testing.T) {
	w, v := wheelRig(t)
	v.ownScroll().Behavior.Paging = true
	v.ownScroll().HideIndicator = true // keep the overlay indicator fade out of the wheel-hold step check
	w.wheelBegin()
	w.wheel(driver.Point{X: 150, Y: 200}, 0, 60, false)
	w.animating = nil
	later := time.Now().Add(200 * time.Millisecond) // long enough to rest, too short to settle
	if w.step(v, later, true) || v.scrolling != nil {
		t.Fatal("the page settled under the resting fingers")
	}
	w.wheelEnd()
	if len(w.animating) != 1 {
		t.Fatal("lifting the fingers did not wake the view")
	}
	w.step(v, later, true)
	if v.scrolling == nil || v.scrolling.To.Y != 400 {
		t.Errorf("the lifted page settles by %+v, want to 400", v.scrolling)
	}
}

// An animated scroll past the end, as to an offset the app guessed, takes its whole time to the end.
func TestAnAnimatedScrollPastTheEndGlidesToIt(t *testing.T) {
	w, v := wheelRig(t)
	w.scrollAnimated(v, driver.Point{Y: 100000})
	if v.scrolling == nil || v.scrolling.To.Y != 5600 {
		t.Fatalf("the scroll goes by %+v, want to 5600", v.scrolling)
	}
}
