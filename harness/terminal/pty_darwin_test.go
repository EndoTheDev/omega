//go:build darwin

// Package terminal - the darwin pty door's self-check. TestRealPTYShellEcho
// (terminal_test.go) already runs the spawn-resize-prompt-echo loop on every build whose
// SupportsPTY is true; this file pins what is door-specific: the slave really is a
// controlling terminal, an explicit shell exit reports its status, and the kill path
// closes the master from under a parked read without hanging.
package terminal

import (
	"errors"
	"os"
	"testing"
	"time"
)

// skipNoDarwinPTY gates the door tests: a real /dev/ptmx and a shell to run on it.
func skipNoDarwinPTY(t *testing.T) {
	t.Helper()
	if !SupportsPTY() {
		t.Skip("this platform build carries no pty door")
	}
	if _, err := os.Stat("/dev/ptmx"); err != nil {
		t.Skipf("no /dev/ptmx on this box: %v", err)
	}
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skipf("no /bin/sh: %v", err)
	}
	t.Setenv("SHELL", "/bin/sh")
}

// TestDarwinPTYControllingTTYAndExit: the grant/unlock/name ioctl route must yield a
// slave the child sees as its controlling terminal, and the exit watcher must report the
// shell's own status.
func TestDarwinPTYControllingTTYAndExit(t *testing.T) {
	skipNoDarwinPTY(t)
	proc, err := spawnProcess(t.TempDir())
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}
	defer proc.Kill()
	if err := proc.Resize(30, 100); err != nil {
		t.Fatalf("resize: %v", err)
	}
	if err := drainUntil(t, proc, "$ ", testWaitTimeout); err != nil {
		t.Fatalf("prompt: %v", err)
	}
	// tty(1) names the controlling terminal: a /dev/ttys* slave means the child bound the
	// pts the master is wired to, not some inherited stdin.
	if _, err := proc.Write([]byte("tty\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := drainUntil(t, proc, "/dev/ttys", testWaitTimeout); err != nil {
		t.Fatalf("controlling tty: %v", err)
	}
	if _, err := proc.Write([]byte("test -t 0 && test -t 1 && echo omega-tty-proof\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := drainUntil(t, proc, "omega-tty-proof", testWaitTimeout); err != nil {
		t.Fatalf("tty proof: %v", err)
	}
	if _, err := proc.Write([]byte("exit 0\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	// The shell cannot finish exiting while its last output still sits unread in the
	// master's queue: darwin blocks that exit until a reader drains it, so a silent
	// master parks this fence forever. The session's read loop always drains, and this
	// test stands in for that loop.
	go func() {
		buf := make([]byte, 4096)
		for {
			if _, err := proc.Read(buf); err != nil {
				return
			}
		}
	}()
	select {
	case <-proc.Done():
	case <-time.After(testWaitTimeout):
		t.Fatal("the exit watcher never fired after the shell's own exit")
	}
	if code := proc.ExitCode(); code != 0 {
		t.Fatalf("exit code %d, want 0", code)
	}
}

// TestDarwinPTYKillHandshake: Kill with a reader parked on the master must leave - the
// parked read returns, the exit watcher closes, the master is closed after it, never
// under it.
func TestDarwinPTYKillHandshake(t *testing.T) {
	skipNoDarwinPTY(t)
	proc, err := spawnProcess(t.TempDir())
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}

	left := make(chan error, 1)
	go func() {
		buf := make([]byte, 4096)
		for {
			_, err := proc.Read(buf)
			if err != nil {
				left <- err
				return
			}
		}
	}()
	time.Sleep(100 * time.Millisecond) // the read parks on the master

	if err := proc.Kill(); err != nil {
		t.Fatalf("kill: %v", err)
	}
	select {
	case err := <-left:
		if err == nil {
			t.Fatal("the parked read survived the kill")
		}
	case <-time.After(testWaitTimeout):
		t.Fatal("the parked read never returned - the kill left it hanging")
	}

	select {
	case <-proc.Done():
	case <-time.After(testWaitTimeout):
		t.Fatal("the exit watcher never fired")
	}
	if code := proc.ExitCode(); code != -1 {
		t.Fatalf("exit code %d, want -1 (the signal death)", code)
	}

	if _, err := proc.Read(make([]byte, 8)); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("post-kill read: %v, want os.ErrClosed", err)
	}
	if _, err := proc.Write([]byte("x")); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("post-kill write: %v, want os.ErrClosed", err)
	}
}

// TestDarwinPTYIdleKill: with nothing parked on the master, Kill closes it directly and
// the watcher still settles.
func TestDarwinPTYIdleKill(t *testing.T) {
	skipNoDarwinPTY(t)
	proc, err := spawnProcess(t.TempDir())
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}
	if err := proc.Kill(); err != nil {
		t.Fatalf("kill: %v", err)
	}
	if _, err := proc.Read(make([]byte, 8)); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("post-kill read: %v, want os.ErrClosed", err)
	}
	select {
	case <-proc.Done():
	case <-time.After(testWaitTimeout):
		t.Fatal("the exit watcher never fired")
	}
}
