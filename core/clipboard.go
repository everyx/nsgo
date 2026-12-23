package core

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// SetPrimarySelection puts text on the primary selection, which the desktop
// sets to the text selected with the mouse and pastes with the middle button:
// X11's PRIMARY selection and Wayland's primary selection clipboard. It does
// not touch the regular clipboard. Where the platform has no primary selection
// (non-Linux targets), or Access refuses the clipboard, it does nothing.
// Ownership and AccessClipboard apply as they do to SetClipboard.
func (cx *Scope) SetPrimarySelection(text string) {
	t := cx.tree()
	if t == nil || cx.denied(serviceClipboard, "") || !cx.Env().primarySelection.Get() {
		return
	}
	t.commands = append(t.commands, driver.MountItem{Kind: driver.ItemSetClipboard, Value: text, Primary: true})
	t.changed = true
}

// ReadPrimarySelection calls done with the primary selection's text, "" when
// it holds none or the platform has none, or Access refuses the clipboard.
// Ownership and AccessClipboard apply as they do to ReadClipboard.
func (cx *Scope) ReadPrimarySelection(done func(text string)) {
	t := cx.tree()
	if t == nil || cx.denied(serviceClipboard, "") || !cx.Env().primarySelection.Get() {
		if done != nil {
			done("")
		}
		return
	}
	t.request(cx, driver.MountItem{Kind: driver.ItemReadClipboard, Clipboard: driver.ClipboardReadText, Primary: true}, func(ev driver.Event) {
		if done != nil {
			done(ev.Text)
		}
	})
}

// ReadClipboardItems calls done with a snapshot of the clipboard's native
// format names and bytes. The combined bytes are limited to 48 MiB.
// A platform without representation access reports CodeUnavailable.
func (cx *Scope) ReadClipboardItems(done func([]ClipboardItem, error)) {
	t, err := cx.clipboardItemsTree()
	if err != nil {
		done(nil, err)
		return
	}
	t.request(cx, driver.MountItem{Kind: driver.ItemReadClipboard, Clipboard: driver.ClipboardReadItems}, func(ev driver.Event) {
		result, _ := ev.Data.(driver.ClipboardResult)
		done(result.Items, clipboardItemsError(result.Err))
	})
}

// WriteClipboardItems replaces the clipboard with items, or clears it when
// items is empty. An optional done callback receives the result when the
// platform finishes. The bytes are copied before the call returns.
func (cx *Scope) WriteClipboardItems(items []ClipboardItem, done ...func(error)) {
	var complete func(error)
	if len(done) > 0 {
		complete = done[0]
	}
	t, err := cx.clipboardItemsTree()
	if err == nil {
		err = clipboardItemsError(driver.ValidateClipboardItems(items))
	}
	if err != nil {
		if complete != nil {
			complete(err)
		}
		return
	}
	item := driver.MountItem{Kind: driver.ItemSetClipboardItems, Payload: driver.CloneClipboardItems(items)}
	t.rt.clipboardWritten()
	if complete != nil {
		t.request(cx, item, func(ev driver.Event) {
			result, _ := ev.Data.(driver.ClipboardResult)
			complete(clipboardItemsError(result.Err))
		})
		return
	}
	t.commands = append(t.commands, item)
	t.changed = true
}

// WriteClipboardFiles replaces the clipboard with the local files at paths, as copying them in a file manager does: pasting into one copies them, and ReadClipboardFiles answers their file: URLs. Each path must be absolute; the files are not opened. An optional done callback receives the result when the platform finishes. It works on macOS, Windows and Linux, and reports CodeUnavailable elsewhere.
func (cx *Scope) WriteClipboardFiles(paths []string, done ...func(error)) {
	var complete func(error)
	if len(done) > 0 {
		complete = done[0]
	}
	t, err := cx.clipboardFilesTree()
	if err == nil {
		err = validateClipboardFiles(paths)
	}
	if err != nil {
		if complete != nil {
			complete(err)
		}
		return
	}
	// Clean gives each path the platform's separators, which Windows' shell needs in CF_HDROP.
	cleaned := make([]string, len(paths))
	for i, path := range paths {
		cleaned[i] = filepath.Clean(path)
	}
	item := driver.MountItem{Kind: driver.ItemSetClipboardFiles, Payload: cleaned}
	t.rt.clipboardWritten()
	if complete != nil {
		t.request(cx, item, func(ev driver.Event) {
			result, _ := ev.Data.(driver.ClipboardResult)
			complete(result.Err)
		})
		return
	}
	t.commands = append(t.commands, item)
	t.changed = true
}

func (cx *Scope) clipboardFilesTree() (*Tree, error) {
	if err := cx.gate(serviceClipboard, ""); err != nil {
		return nil, err
	}
	if t := cx.tree(); t != nil && cx.Env().clipboardFiles.Get() {
		return t, nil
	}
	return nil, Unavailable("putting files on the clipboard is unavailable on this platform")
}

func validateClipboardFiles(paths []string) error {
	if len(paths) == 0 {
		return errors.New("nsgo: WriteClipboardFiles needs at least one file")
	}
	for _, path := range paths {
		if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
			return fmt.Errorf("nsgo: WriteClipboardFiles needs absolute paths, not %q", path)
		}
	}
	return nil
}

// ClipboardChangeCount calls done with the platform's clipboard sequence
// number, or -1 if unavailable. Compare counts for equality because a native
// sequence can wrap.
func (cx *Scope) ClipboardChangeCount(done func(int64)) {
	t, err := cx.clipboardItemsTree()
	if err != nil {
		done(-1)
		return
	}
	t.request(cx, driver.MountItem{Kind: driver.ItemReadClipboard, Clipboard: driver.ClipboardReadChangeCount}, func(ev driver.Event) {
		result, ok := ev.Data.(driver.ClipboardResult)
		if !ok || result.Err != nil {
			done(-1)
			return
		}
		done(result.ChangeCount)
	})
}

// ClipboardFormats calls done with native format names currently offered by the clipboard, without copying their payloads. It answers an empty slice when the clipboard is empty or the platform cannot name its formats.
func (cx *Scope) ClipboardFormats(done func([]string)) {
	t, err := cx.clipboardItemsTree()
	if err != nil {
		done(nil)
		return
	}
	t.request(cx, driver.MountItem{Kind: driver.ItemReadClipboard, Clipboard: driver.ClipboardReadFormats}, func(ev driver.Event) {
		result, ok := ev.Data.(driver.ClipboardResult)
		if !ok || result.Err != nil {
			done(nil)
			return
		}
		done(result.Formats)
	})
}

func (cx *Scope) clipboardItemsTree() (*Tree, error) {
	if err := cx.gate(serviceClipboard, ""); err != nil {
		return nil, err
	}
	if t := cx.tree(); t != nil && cx.Env().clipboardItems.Get() {
		return t, nil
	}
	return nil, Unavailable("clipboard representations are unavailable on this platform")
}

func clipboardItemsError(err error) error {
	if errors.Is(err, driver.ErrClipboardQuota) {
		return &Error{Code: CodeQuotaExceeded, Message: err.Error(), Err: err}
	}
	return err
}
