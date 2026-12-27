//go:build linux && !android

package linux

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestScrollBarThumbCursorShowsArrowOverTextContent(t *testing.T) {
	w := &window{root: 1}
	baseStyle := driver.DefaultViewStyle
	root := &view{id: 1, kind: driver.KindView, frame: driver.Bounds{Size: driver.Size{Width: 200, Height: 200}}, style: &baseStyle, win: w}
	scroll := &view{
		id:     2,
		kind:   driver.KindScroll,
		parent: root,
		frame:  driver.Bounds{Size: driver.Size{Width: 200, Height: 200}},
		size:   driver.Size{Width: 200, Height: 1000},
		scroll: &driver.ScrollConfig{},
		style:  &baseStyle,
		win:    w,
	}
	textStyle := driver.DefaultViewStyle
	textStyle.Cursor = driver.CursorText
	content := &view{
		id:     3,
		kind:   driver.KindView,
		parent: scroll,
		frame:  driver.Bounds{Size: driver.Size{Width: 200, Height: 1000}},
		style:  &textStyle,
		win:    w,
	}
	root.children = []*view{scroll}
	scroll.children = []*view{content}
	w.views = []*view{nil, root, scroll, content}
	scroll.barAlpha = 1

	// Over content: not on the thumb.
	if w.onBarThumb(root, driver.Point{X: 50, Y: 15}) {
		t.Fatal("content point matched onBarThumb")
	}
	// Over the visible thumb: onBarThumb returns true (arrow override).
	if !w.onBarThumb(root, driver.Point{X: 195, Y: 15}) {
		t.Fatal("thumb point did not match onBarThumb")
	}
	// Track below the thumb: leaves cursor to content.
	if w.onBarThumb(root, driver.Point{X: 195, Y: 150}) {
		t.Fatal("track point below thumb matched onBarThumb")
	}
	// Hidden indicator: never overrides cursor.
	scroll.scroll.HideIndicator = true
	if w.onBarThumb(root, driver.Point{X: 195, Y: 15}) {
		t.Fatal("hidden indicator matched onBarThumb")
	}
}
