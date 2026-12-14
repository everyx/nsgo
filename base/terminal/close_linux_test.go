//go:build linux

package terminal

import (
	"syscall"
	"testing"
	"time"
)

// Linux reports EIO on the PTY master as soon as all slave descriptors close,
// even while the session leader stays alive with the slave as its controlling
// terminal; Darwin keeps the controlling terminal open until the leader exits.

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
