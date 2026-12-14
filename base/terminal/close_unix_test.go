//go:build darwin || linux

package terminal

import (
	"context"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func waitForReady(t *testing.T, term *Terminal) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(term.Text(), "ready") {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("program never became ready: %q", term.Text())
}

// waitDoneCode waits for OnExit, which finish calls right after closing Done, so its arrival measures Done within scheduler noise.
func waitDoneCode(t *testing.T, term *Terminal, exited <-chan int, timeout time.Duration) int {
	t.Helper()
	select {
	case code := <-exited:
		select {
		case <-term.Done():
		case <-time.After(5 * time.Second):
			t.Fatal("Done did not close after OnExit")
		}
		return code
	case <-time.After(timeout):
		t.Fatalf("program did not exit within %v", timeout)
	}
	return 0
}

func TestTerminalNaturalExitIsFast(t *testing.T) {
	for round := range 10 {
		exited := make(chan int, 1)
		term := newTerminal(t, Options{
			Command: []string{"/bin/sh", "-c", "printf 'ready\\n'; read x; exit 3"},
			OnExit:  func(code int) { exited <- code },
		})
		term.Resize(80, 24)
		waitForReady(t, term)
		start := time.Now()
		if !term.SendKey("ctrl+d") {
			t.Fatalf("round %d: SendKey(ctrl+d) = false", round)
		}
		code := waitDoneCode(t, term, exited, 250*time.Millisecond)
		if code != 3 {
			t.Fatalf("round %d: exit = %d, want 3", round, code)
		}
		if elapsed := time.Since(start); elapsed >= 250*time.Millisecond {
			t.Fatalf("round %d: Done after %v, want under 250ms", round, elapsed)
		}
	}
}

func TestTerminalStdioClosedHangupResponds(t *testing.T) {
	exited := make(chan int, 1)
	term := newTerminal(t, Options{
		Command: []string{"/bin/sh", "-c", "printf 'ready\\n'; exec 0<&- 1>&- 2>&-; exec sleep 30"},
		OnExit:  func(code int) { exited <- code },
	})
	term.Resize(80, 24)
	waitForReady(t, term)
	if code := waitDoneCode(t, term, exited, 5*time.Second); code != 128+int(syscall.SIGHUP) {
		t.Fatalf("exit = %d, want SIGHUP (%d)", code, 128+int(syscall.SIGHUP))
	}
}

func TestTerminalStdioClosedHangupIgnored(t *testing.T) {
	exited := make(chan int, 1)
	term := newTerminal(t, Options{
		Command: []string{"/bin/sh", "-c", "trap '' HUP; printf 'ready\\n'; exec 0<&- 1>&- 2>&-; exec sleep 30"},
		OnExit:  func(code int) { exited <- code },
	})
	term.Resize(80, 24)
	waitForReady(t, term)
	if code := waitDoneCode(t, term, exited, 5*time.Second); code != 128+int(syscall.SIGTERM) {
		t.Fatalf("exit = %d, want SIGTERM (%d)", code, 128+int(syscall.SIGTERM))
	}
}

func TestTerminalNaturalExitWithBackgroundHoldingTerminal(t *testing.T) {
	bgFile := filepath.Join(t.TempDir(), "bg.pid")
	t.Cleanup(func() {
		data, err := os.ReadFile(bgFile)
		if err != nil {
			return
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
		if err != nil {
			return
		}
		_ = syscall.Kill(pid, syscall.SIGKILL) // ESRCH is fine.
	})
	exited := make(chan int, 1)
	term := newTerminal(t, Options{
		Command: []string{"/bin/sh", "-c", "trap '' HUP; sleep 30 & echo $! > \"$BGFILE\"; printf 'ready\\n'; exit 3"},
		Env:     append(os.Environ(), "BGFILE="+bgFile),
		OnExit:  func(code int) { exited <- code },
	})
	term.Resize(80, 24)
	if code := waitDoneCode(t, term, exited, 5*time.Second); code != 3 {
		t.Fatalf("exit = %d, want 3", code)
	}
}

func TestViewCleanupWithInheritedHangupIgnored(t *testing.T) {
	if os.Getenv("NSGO_TEST_TERMINAL_CLOSE") != "1" {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "/bin/sh", "-c", `trap '' HUP; exec "$@"`, "sh",
			os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = append(os.Environ(), "NSGO_TEST_TERMINAL_CLOSE=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("view cleanup with inherited SIGHUP ignored: %v\n%s", err, out)
		}
		return
	}
	if !signal.Ignored(syscall.SIGHUP) {
		t.Fatal("helper did not inherit an ignored SIGHUP")
	}
	exited := make(chan int, 1)
	term := newTerminal(t, Options{
		Command: []string{"/bin/sh", "-c", "printf 'ready\\n'; exec sleep 30"},
		OnExit:  func(code int) { exited <- code },
	})
	var shown *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		shown = core.NewSignal(cx, true)
		return core.Show{When: shown.Get, Then: func(cx *core.Scope) core.Node {
			// The owner closes its terminal when its view is removed, as the gallery does; a terminal can also outlive a view.
			cx.Cleanup(func() { term.Close() })
			return View{Terminal: term, TestID: "terminal", Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
		}}
	}, nsgotest.Size(640, 400))
	app.WaitUntil(5*time.Second, func() bool { return strings.Contains(term.Text(), "ready") })
	term.mu.Lock()
	proc := term.proc
	term.mu.Unlock()
	app.Post(func() { shown.Set(false) })
	app.WaitForGone("id:terminal", time.Second)
	select {
	case <-term.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the program outlived its view's cleanup")
	}
	if code, err := proc.Wait(); code != 128+int(syscall.SIGTERM) || err != nil {
		t.Fatalf("shell exit = %d, %v; want SIGTERM", code, err)
	}
	select {
	case code := <-exited:
		if code != 128+int(syscall.SIGTERM) {
			t.Fatalf("OnExit = %d, want SIGTERM", code)
		}
	case <-time.After(time.Second):
		t.Fatal("OnExit was not called")
	}
}
