package tui

import (
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// clipboardWait is how long a read waits for the terminal's clipboard,
// which many terminals never answer, before the process's copy answers.
const clipboardWait = 250 * time.Millisecond

// systemClipboard is the user's terminal's clipboard: write posts text to
// it (OSC 52), and read asks for its text, reporting whether the terminal
// may answer through tree.clipboardAnswer, which it must call within a
// moment with ok false when no answer came.
type systemClipboard struct {
	write func(text string)
	read  func() bool
}

// takeClipboard applies a clipboard item to the process's copy, mirrors
// what changes its text to the terminal's clipboard and answers reads,
// from the terminal's clipboard where it answers.
func (t *tree) takeClipboard(it *driver.MountItem) {
	before := t.clipboard.ChangeCount
	ev, answer, _ := t.clipboard.Take(it)
	if !it.Primary && t.clipboard.ChangeCount != before && t.system.write != nil {
		switch it.Kind {
		case driver.ItemSetClipboard, driver.ItemClearClipboard:
			t.system.write(t.clipboard.Text)
		}
	}
	if !answer {
		return
	}
	if !it.Primary && it.Kind == driver.ItemReadClipboard && (it.Clipboard == driver.ClipboardReadText || it.Clipboard == driver.ClipboardReadHasText) {
		item := *it
		if t.readSystem(func() {
			ev, _, _ := t.clipboard.Take(&item)
			t.emit(ev)
		}) {
			return
		}
	}
	t.emit(ev)
}

// readSystem runs then once the terminal's clipboard has answered, or
// has not in time, and reports whether it asked; then runs only when it
// did.
func (t *tree) readSystem(then func()) bool {
	if len(t.clipboardWaits) > 0 {
		t.clipboardWaits = append(t.clipboardWaits, then)
		return true
	}
	if t.system.read == nil || !t.system.read() {
		return false
	}
	t.clipboardWaits = append(t.clipboardWaits, then)
	return true
}

// clipboardAnswer takes the terminal's clipboard text, when ok, as the
// process's copy, which another app may have changed, and runs what
// waited for it.
func (t *tree) clipboardAnswer(text string, ok bool) {
	if ok && text != t.clipboard.Text {
		t.clipboard.Take(&driver.MountItem{Kind: driver.ItemSetClipboard, Value: text})
		// Another app's copy, which no expiry of this app's takes.
		t.clipboard.Written = 0
	}
	t.clipboardRound++
	waits := t.clipboardWaits
	t.clipboardWaits = nil
	for _, then := range waits {
		then()
	}
}

// copyText is the user's copy from a field.
func (t *tree) copyText(text string) {
	t.takeClipboard(&driver.MountItem{Kind: driver.ItemSetClipboard, Value: text})
	// The user's copy, which an expiry of the app's leaves.
	t.clipboard.Written = 0
}

// pasteFromClipboard pastes the clipboard's text into v, the terminal's
// where it answers.
func (t *tree) pasteFromClipboard(v *view) {
	paste := func() {
		if t.views[v.id] == v {
			t.pasteText(v, t.clipboard.Text)
		}
	}
	if !t.readSystem(paste) {
		paste()
	}
}
