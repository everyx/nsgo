package vt

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func probeTerminal(t *testing.T, limit uint64) (*Terminal, *bytes.Buffer) {
	t.Helper()
	loadLib(t)
	var out bytes.Buffer
	term, err := NewTerminal(20, 5, Effects{
		WritePTY: func(p []byte) { out.Write(p) },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(term.Free)
	term.SetImageLimit(limit)
	// A browser guest has no temp directory to make; the setter's own
	// result there still decides the mediums it claims.
	dir := "/tmp"
	if runtime.GOOS != "js" {
		dir = t.TempDir()
	}
	term.SetImageMediums(dir)
	return term, &out
}

func onePixelPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A probe asks whether its declared image could be stored, its payload
// aside: dummy payloads, a bare probe and a PNG whose dimensions are not
// declared all earn OK, as programs rely on to detect graphics support.
func TestKittyProbe(t *testing.T) {
	term, out := probeTerminal(t, 64<<20)
	png1 := base64.StdEncoding.EncodeToString(onePixelPNG(t))
	zero16 := base64.StdEncoding.EncodeToString(make([]byte, 16))
	for _, c := range []struct {
		name  string
		probe string
		file  bool // needs the file medium
	}{
		{"file dummy", "\x1b_Gi=31,s=32,v=32,a=q,t=f,f=24;AAAA\x1b\\", true},
		{"direct dummy", "\x1b_Gi=31,s=32,v=32,a=q,t=d,f=24;AAAA\x1b\\", false},
		{"zero dummy", "\x1b_Gi=31,s=2,v=2,a=q,f=24;" + zero16 + "\x1b\\", false},
		{"png no dims", "\x1b_Gi=31,a=q,f=32;" + png1 + "\x1b\\", false},
		{"png dims", "\x1b_Gi=31,s=1,v=1,a=q,f=32;" + png1 + "\x1b\\", false},
		{"bare", "\x1b_Gi=31,a=q\x1b\\", false},
		{"docs valid", "\x1b_Gi=31,s=1,v=1,a=q,f=24;AAAA\x1b\\", false},
		{"png f100", "\x1b_Gi=31,a=q,f=100;" + png1 + "\x1b\\", false},
		{"png f100 dims", "\x1b_Gi=31,s=1,v=1,a=q,f=100;" + png1 + "\x1b\\", false},
	} {
		out.Reset()
		term.Write([]byte(c.probe))
		if got := out.String(); !strings.Contains(got, ";OK\x1b\\") {
			if c.file && !term.mediumFile {
				t.Logf("%s: no file medium here, reply %q", c.name, got)
				continue
			}
			t.Errorf("%s: reply %q, want OK", c.name, got)
		}
	}
	// A format the library lacks keeps its refusal, and dimensions past
	// its limit are not promised either.
	for _, c := range []struct{ name, probe string }{
		{"unknown format", "\x1b_Gi=31,s=1,v=1,a=q,f=42;AAAA\x1b\\"},
		{"oversize side", "\x1b_Gi=31,s=10001,v=1,a=q,f=24;AAAA\x1b\\"},
	} {
		out.Reset()
		term.Write([]byte(c.probe))
		if got := out.String(); strings.Contains(got, ";OK\x1b\\") || !strings.Contains(got, "EINVAL") {
			t.Errorf("%s: reply %q, want an EINVAL", c.name, got)
		}
	}
	// A probe stores nothing: an image already there keeps its pixels.
	sendPNG(term, 7, onePixelPNG(t))
	before, ok := term.Image(7)
	if !ok {
		t.Fatal("stored image 7 missing")
	}
	term.Write([]byte("\x1b_Gi=7,s=2,v=2,a=q,f=24;AAAA\x1b\\"))
	if after, ok := term.Image(7); !ok || after.Generation != before.Generation || !bytes.Equal(after.Pixels, before.Pixels) {
		t.Errorf("probe changed image 7: (%+v, %v), want generation %d", after, ok, before.Generation)
	}
}

// Storing is bounded by the limit: a declared image over it, and any
// image at a zero limit, earn no OK.
func TestKittyProbeLimits(t *testing.T) {
	term, out := probeTerminal(t, 100)
	term.Write([]byte("\x1b_Gi=31,s=10,v=10,a=q,f=24;AAAA\x1b\\"))
	if got := out.String(); strings.Contains(got, ";OK\x1b\\") {
		t.Errorf("over-limit reply %q, want no OK", got)
	}

	term, out = probeTerminal(t, 0)
	term.Write([]byte("\x1b_Gi=31,s=1,v=1,a=q,f=24;AAAA\x1b\\"))
	if got := out.String(); strings.Contains(got, ";OK\x1b\\") {
		t.Errorf("disabled-storage reply %q, want no OK", got)
	}
}

// Probes split across Writes, and several in one Write with other
// replies between them, are each answered once, in order.
func TestKittyProbeSplitAndOrder(t *testing.T) {
	term, out := probeTerminal(t, 64<<20)
	probe := "\x1b_Gi=31,s=32,v=32,a=q,f=24;AAAA\x1b\\"
	for i := range len(probe) {
		term.Write([]byte(probe[i : i+1]))
	}
	if got := out.String(); strings.Count(got, ";OK\x1b\\") != 1 {
		t.Fatalf("byte-by-byte probe: replies %q, want one OK", got)
	}

	out.Reset()
	term.Write([]byte(
		"\x1b_Gi=31,a=q\x1b\\" +
			"\x1b[c" +
			"\x1b_Gi=32,a=q\x1b\\"))
	got := out.String()
	first := strings.Index(got, "i=31;OK")
	da := strings.Index(got, "\x1b[?")
	second := strings.Index(got, "i=32;OK")
	if first < 0 || da < first || second < da {
		t.Errorf("replies out of order: %q (probe %d, DA %d, probe %d)", got, first, da, second)
	}
}

// A real transmission by file path stores its image, as Ghostty's app
// accepts it.
func TestKittyImageByFile(t *testing.T) {
	if runtime.GOOS == "js" {
		t.Skip("a browser guest has no files to transmit")
	}
	term, out := probeTerminal(t, 64<<20)
	if !term.mediumFile {
		t.Skip("no file medium here")
	}
	path := filepath.Join(t.TempDir(), "img.png")
	if err := os.WriteFile(path, onePixelPNG(t), 0o600); err != nil {
		t.Fatal(err)
	}
	enc := base64.StdEncoding.EncodeToString([]byte(path))
	term.Write([]byte("\x1b_Ga=t,f=100,t=f,i=9;" + enc + "\x1b\\"))
	if got := out.String(); !strings.Contains(got, ";OK\x1b\\") {
		t.Fatalf("file transmission reply %q, want OK", got)
	}
	if _, ok := term.Image(9); !ok {
		t.Error("image sent by file path was not stored")
	}
}
