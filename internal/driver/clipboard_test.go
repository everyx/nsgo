package driver

import (
	"strings"
	"testing"
	"time"
)

func TestMemoryClipboardClearsOnlyWhatItStillHolds(t *testing.T) {
	var c MemoryClipboard
	c.Take(&MountItem{Kind: ItemSetClipboard, Value: "secret", On: true, Time: time.Minute})
	if c.Text != "secret" || !c.Sensitive {
		t.Fatalf("after a sensitive write: %q sensitive %t", c.Text, c.Sensitive)
	}
	c.Take(&MountItem{Kind: ItemSetClipboard, Value: "later"})
	if c.Sensitive {
		t.Fatal("a plain write kept the sensitive mark")
	}
	c.Take(&MountItem{Kind: ItemClearClipboard, Value: "secret"})
	if c.Text != "later" {
		t.Fatalf("an expired write cleared a later copy: %q", c.Text)
	}
	c.Take(&MountItem{Kind: ItemSetClipboard, Value: "secret", On: true})
	count := c.ChangeCount
	c.Take(&MountItem{Kind: ItemClearClipboard, Value: "secret"})
	if c.Text != "" || c.Sensitive || c.Items != nil || c.ChangeCount != count+1 {
		t.Fatalf("after the clear: %q sensitive %t items %v count %d", c.Text, c.Sensitive, c.Items, c.ChangeCount)
	}
}

func TestTraceHidesSecretClipboardText(t *testing.T) {
	for _, it := range []MountItem{
		{Kind: ItemSetClipboard, Value: "hunter2", On: true},
		{Kind: ItemSetClipboard, Value: "hunter2", Time: time.Second},
		{Kind: ItemClearClipboard, Value: "hunter2"},
	} {
		if line := it.TraceLine(); strings.Contains(line, "hunter2") {
			t.Errorf("trace shows the secret: %s", line)
		}
	}
	plain := MountItem{Kind: ItemSetClipboard, Value: "hello"}
	if line := plain.TraceLine(); !strings.Contains(line, "hello") {
		t.Errorf("trace of a plain write %q lacks its text", line)
	}
}

func TestMemoryClipboardPrimarySelection(t *testing.T) {
	var c MemoryClipboard
	c.Take(&MountItem{Kind: ItemSetClipboard, Value: "regular"})
	c.Take(&MountItem{Kind: ItemSetClipboard, Value: "selection", Primary: true})
	if c.Text != "regular" || c.PrimaryText != "selection" || c.ChangeCount != 1 {
		t.Fatalf("primary write changed regular clipboard: %+v", c)
	}
	ev, answer, _ := c.Take(&MountItem{Kind: ItemReadClipboard, Clipboard: ClipboardReadText, Primary: true})
	if !answer || ev.Text != "selection" {
		t.Fatalf("primary read = %+v, answered %v", ev, answer)
	}
	ev, answer, _ = c.Take(&MountItem{Kind: ItemReadClipboard, Clipboard: ClipboardReadHasText, Primary: true})
	if !answer || !ev.Finished {
		t.Fatalf("primary has-text = %+v, answered %v", ev, answer)
	}
	ev, answer, _ = c.Take(&MountItem{Kind: ItemReadClipboard, Clipboard: ClipboardReadText})
	if !answer || ev.Text != "regular" {
		t.Fatalf("regular read after primary write = %+v, answered %v", ev, answer)
	}
	c.Take(&MountItem{Kind: ItemSetClipboard, Value: ""})
	if c.Text != "" || c.PrimaryText != "selection" {
		t.Fatalf("clearing regular clipboard changed primary: %+v", c)
	}
	c.Take(&MountItem{Kind: ItemSetClipboard, Value: "regular"})
	c.Take(&MountItem{Kind: ItemSetClipboard, Value: "", Primary: true})
	if c.PrimaryText != "" || c.Text != "regular" {
		t.Fatalf("clearing primary selection changed regular clipboard: %+v", c)
	}
}
