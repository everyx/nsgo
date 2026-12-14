// The arch gate here is only the fixture's: the repo's prebuilt
// libghostty-vt exists for amd64/arm64. The fallback itself is not
// arch-gated (see internal/library/system_linux.go).
//go:build linux && !android && (amd64 || arm64)

package terminal

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestSystemLibghosttyFallback builds one host with -tags
// nsgo_ghosttyfile (so nothing is embedded and no beside library is
// staged for it) and runs it under four loader environments. The host
// calls terminal.Load, then proves the library works by feeding a
// Conn terminal and printing what it renders.
//
// The absent case assumes the CI image has no system libghostty-vt
// installed: LD_LIBRARY_PATH then points at an empty directory and the
// bare SONAME resolves nowhere.
func TestSystemLibghosttyFallback(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.Abs(filepath.Join(cwd, "../.."))
	if err != nil {
		t.Fatal(err)
	}

	hostDir := t.TempDir()
	hostSrc := `package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/base/terminal"
)

type pipeConn struct{ r *io.PipeReader }

func (c *pipeConn) Read(p []byte) (int, error)  { return c.r.Read(p) }
func (c *pipeConn) Write(p []byte) (int, error) { return len(p), nil }
func (c *pipeConn) Close() error                { return c.r.Close() }

func main() {
	if err := terminal.Load(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	r, w := io.Pipe()
	defer w.Close()
	term, err := terminal.New(terminal.Options{Conn: &pipeConn{r: r}})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer term.Close()
	term.Feed([]byte("hello-system-lib\r\n"))
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(term.Text(), "hello-system-lib") {
			fmt.Println("LOADED hello-system-lib")
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	fmt.Fprintln(os.Stderr, "loaded but did not render:", term.Text())
	os.Exit(1)
}
`
	if err := os.WriteFile(filepath.Join(hostDir, "main.go"), []byte(hostSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	rootMod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	goVersion := ""
	for line := range strings.Lines(string(rootMod)) {
		if v, ok := strings.CutPrefix(line, "go "); ok {
			goVersion = strings.TrimSpace(v)
			break
		}
	}
	if goVersion == "" {
		t.Fatal("repo go.mod has no go directive")
	}
	goMod := "module example.com/systemghostty\n\ngo " + goVersion + "\n\nrequire github.com/nsgo-dev/nsgo v0.0.0\n\nreplace github.com/nsgo-dev/nsgo => " + filepath.ToSlash(root) + "\n"
	if err := os.WriteFile(filepath.Join(hostDir, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}

	built := filepath.Join(t.TempDir(), "host")
	build := exec.Command("go", "build", "-tags", "nsgo_ghosttyfile", "-o", built, ".")
	build.Dir = hostDir
	build.Env = cleanEnv("GOWORK=off", "GOFLAGS=-mod=mod")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building host: %v\n%s", err, out)
	}

	repoLib := func(arch string) string {
		return filepath.Join(root, "base", "terminal", "internal", "library", "lib", "linux-"+arch, "libghostty-vt.so")
	}
	otherArch := "arm64"
	if runtime.GOARCH == "arm64" {
		otherArch = "amd64"
	}
	copyTo := func(t *testing.T, src, dst string) {
		t.Helper()
		data, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, data, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// sonameDir stages src as libghostty-vt.so.1 in a fresh directory.
	sonameDir := func(t *testing.T, src string) string {
		t.Helper()
		dir := t.TempDir()
		copyTo(t, src, filepath.Join(dir, "libghostty-vt.so.1"))
		return dir
	}

	for _, tc := range []struct {
		name       string
		setup      func(t *testing.T) (exe, ldLibraryPath string)
		wantLoaded bool
	}{
		{
			name: "system SONAME",
			setup: func(t *testing.T) (string, string) {
				dir := t.TempDir()
				exe := filepath.Join(dir, "host")
				copyTo(t, built, exe)
				return exe, sonameDir(t, repoLib(runtime.GOARCH))
			},
			wantLoaded: true,
		},
		{
			name: "beside wins",
			setup: func(t *testing.T) (string, string) {
				dir := t.TempDir()
				exe := filepath.Join(dir, "host")
				copyTo(t, built, exe)
				copyTo(t, repoLib(runtime.GOARCH), filepath.Join(dir, "libghostty-vt.so"))
				return exe, t.TempDir()
			},
			wantLoaded: true,
		},
		{
			name: "absent",
			setup: func(t *testing.T) (string, string) {
				dir := t.TempDir()
				exe := filepath.Join(dir, "host")
				copyTo(t, built, exe)
				return exe, t.TempDir()
			},
			wantLoaded: false,
		},
		{
			name: "wrong arch SONAME",
			setup: func(t *testing.T) (string, string) {
				dir := t.TempDir()
				exe := filepath.Join(dir, "host")
				copyTo(t, built, exe)
				return exe, sonameDir(t, repoLib(otherArch))
			},
			wantLoaded: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exe, ld := tc.setup(t)
			cmd := exec.Command(exe)
			cmd.Env = cleanEnv("NSGO_GHOSTTY_VT=", "LD_LIBRARY_PATH="+ld)
			var stdout, stderr bytes.Buffer
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			err := cmd.Run()
			if tc.wantLoaded {
				if err != nil {
					t.Fatalf("host failed: %v\nstdout: %s\nstderr: %s", err, stdout.String(), stderr.String())
				}
				if !strings.Contains(stdout.String(), "LOADED hello-system-lib") {
					t.Fatalf("stdout = %q, want LOADED witness", stdout.String())
				}
				return
			}
			if err == nil {
				t.Fatalf("host succeeded (stdout %q), want failure", stdout.String())
			}
			// Stage-agnostic: a wrong-arch library dies in dlopen, so
			// only the SONAME, the failure and the missing witness are
			// asserted here; exact manifest rejection is L2's job.
			if !strings.Contains(stderr.String(), "libghostty-vt.so.1") {
				t.Fatalf("stderr = %q, want it to name libghostty-vt.so.1", stderr.String())
			}
			if strings.Contains(stdout.String(), "LOADED") {
				t.Fatalf("stdout = %q, want no LOADED witness", stdout.String())
			}
		})
	}
}

// cleanEnv is os.Environ without the variables these tests set, plus
// extra, so a developer's LD_LIBRARY_PATH or NSGO_GHOSTTY_VT cannot leak
// into a case.
func cleanEnv(extra ...string) []string {
	env := os.Environ()
	filtered := env[:0]
	for _, kv := range env {
		key, _, _ := strings.Cut(kv, "=")
		switch key {
		case "GOWORK", "GOFLAGS", "LD_LIBRARY_PATH", "NSGO_GHOSTTY_VT":
		default:
			filtered = append(filtered, kv)
		}
	}
	return append(filtered, extra...)
}
