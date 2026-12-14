//go:build !js || nsgominiprogram || nsgoharmony

package vt

import (
	"encoding/json"
	"strings"
	"testing"
)

// loadedManifest returns the manifest of the library loadLib loaded.
func loadedManifest(t *testing.T) manifest {
	t.Helper()
	loadLib(t)
	p := call(fnTypeJSON)
	if p == 0 {
		t.Fatal("no type manifest")
	}
	var m manifest
	if err := json.Unmarshal([]byte(cStringAt(p)), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// TestCheckManifestRejectsTampered locks the manifest check on the
// native side: a system library whose ABI disagrees with this binding
// must be refused before use, whatever field disagrees.
func TestCheckManifestRejectsTampered(t *testing.T) {
	if err := checkManifest(loadedManifest(t)); err != nil {
		t.Fatalf("checkManifest(loaded) = %v, want nil", err)
	}

	t.Run("pointer size", func(t *testing.T) {
		m := loadedManifest(t)
		m.ABI.PointerSize++
		if err := checkManifest(m); err == nil || !strings.Contains(err.Error(), "pointers") {
			t.Fatalf("checkManifest(tampered pointer size) = %v, want pointer-size rejection", err)
		}
	})

	t.Run("type size", func(t *testing.T) {
		m := loadedManifest(t)
		ti, ok := m.Types["GhosttyCell"]
		if !ok {
			t.Fatal("manifest has no GhosttyCell")
		}
		ti.Size++
		m.Types["GhosttyCell"] = ti
		if err := checkManifest(m); err == nil || !strings.Contains(err.Error(), "GhosttyCell") {
			t.Fatalf("checkManifest(tampered type size) = %v, want GhosttyCell rejection", err)
		}
	})

	t.Run("enum value", func(t *testing.T) {
		m := loadedManifest(t)
		ti, ok := m.Types["GhosttyKey"]
		if !ok {
			t.Fatal("manifest has no GhosttyKey")
		}
		ti.Values["A"]++
		m.Types["GhosttyKey"] = ti
		if err := checkManifest(m); err == nil || !strings.Contains(err.Error(), "GhosttyKey") {
			t.Fatalf("checkManifest(tampered enum) = %v, want GhosttyKey rejection", err)
		}
	})
}
