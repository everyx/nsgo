package linux

import (
	"strings"
	"testing"
)

func TestLookCSSClearsDropActiveHighlight(t *testing.T) {
	const rule = ":not(window):drop(active) { border-color: transparent; box-shadow: none; }"
	if !strings.Contains(lookCSS, rule) {
		t.Fatalf("lookCSS does not clear GTK's :drop(active) accent border and inset shadow: %q", lookCSS)
	}
}
