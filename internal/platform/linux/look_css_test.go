//go:build linux && !android

package linux

import (
	"strings"
	"testing"
)

func TestLookCSSClearsDropActiveHighlight(t *testing.T) {
	const rule = ".nsgo-surface:drop(active) { border-color: transparent; box-shadow: none; }"
	if !strings.Contains(lookCSS, rule) {
		t.Fatalf("lookCSS does not clear GTK's :drop(active) accent border and inset shadow: %q", lookCSS)
	}
	if strings.Contains(lookCSS, ":not(window):drop(active)") {
		t.Fatal("drop styling must not affect unrelated widgets in the embedding application")
	}
}
