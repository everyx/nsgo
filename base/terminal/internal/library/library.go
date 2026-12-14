//go:build !js || nsgominiprogram || nsgoharmony

// Package library finds libghostty-vt for the terminal: the file
// $NSGO_GHOSTTY_VT names, the one the nsgo tool put into the app, or on
// desktops the build for the platform the package embeds, written once
// into the user's cache. Android's package places its build beside libnsgo.so.
// On Linux terminal.Load falls back to the system libghostty-vt.so.1 when
// Find fails; Find itself never returns that bare SONAME.
//
// The builds in lib/ come from Ghostty's sources at the commit the terminal binds, built by `go run ./tools/libghostty`. The nsgo tool signs them into iOS and tvOS apps as GhosttyVT.framework and into macOS apps' Frameworks, stages it beside Windows and Linux executables, and supplies an iOS or tvOS host's companion GhosttyVT.xcframework.
package library

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// Find returns the libghostty-vt to load, the first of:
//
//   - the file $NSGO_GHOSTTY_VT names;
//   - the one in the app: an iOS app's GhosttyVT.framework, a macOS app's
//     Frameworks, or beside the executable;
//   - on desktops, the build this package embeds for the platform,
//     written once into the user's cache
//     (<cache>/nsgo/libghostty-vt/<sha256>/).
//
// On Linux, when this fails, terminal.Load falls back to the system
// libghostty-vt.so.1; Find itself never returns that bare SONAME.
func Find() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		exe = ""
	}
	return find(exe)
}

// find is Find for a given executable ("" when none could be named), so
// tests can search a fixture app instead of the test binary's directory.
func find(exe string) (string, error) {
	if p := os.Getenv("NSGO_GHOSTTY_VT"); p != "" {
		return p, nil
	}
	if exe != "" {
		if path := findInApp(exe); path != "" {
			return path, nil
		}
	}
	if embedded == nil {
		if runtime.GOOS == "ios" {
			return "", fmt.Errorf("terminal: the app has no GhosttyVT.framework: build it with the nsgo tool")
		}
		if name != "" {
			return "", fmt.Errorf("terminal: the app has no %s beside its executable: build it with the nsgo tool", name)
		}
		return "", fmt.Errorf("terminal: libghostty-vt has no build for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	return extract()
}

// extract writes the embedded build into the user's cache, through a
// temporary file beside it so that no process loads a partial one, and
// returns its path.
func extract() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(embedded)
	path := filepath.Join(cache, "nsgo", "libghostty-vt", hex.EncodeToString(sum[:8]), name)
	if fi, err := os.Stat(path); err == nil && fi.Size() == int64(len(embedded)) {
		return path, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), name+".*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(embedded)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o755)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		return "", fmt.Errorf("terminal: writing libghostty-vt: %w", err)
	}
	return path, nil
}

// findInApp searches the host bundle as well as a standalone executable's directory. Catalyst uses a macOS bundle layout even though its terminal takes the iOS path.
func findInApp(executable string) string {
	return findInAppWithName(executable, name)
}

func findInAppWithName(executable, libName string) string {
	dir := filepath.Dir(executable)
	paths := []string{
		filepath.Join(dir, "Frameworks", "GhosttyVT.framework", "GhosttyVT"),
		filepath.Join(dir, "..", "Frameworks", "GhosttyVT.framework", "GhosttyVT"),
	}
	if libName != "" {
		paths = append(paths, filepath.Join(dir, "..", "Frameworks", libName), filepath.Join(dir, libName))
	}
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	return ""
}
