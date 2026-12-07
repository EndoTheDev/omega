//go:build linux || darwin

// Package terminal - the PTY seam. One unix body serves linux and darwin: spawn, the
// owned master close handshake, the reaping watcher, kill and resize are the same code
// on both. Only openpty's ioctl set and the shell candidate list genuinely differ, and
// those live in pty_linux.go / pty_darwin.go.
package terminal

import (
	"fmt"
	"os"
	"os/exec"
	"sync"

	"golang.org/x/sys/unix"
)

// ptySupported: the unix builds carry the pty door.
const ptySupported = true

func spawnProcess(workdir string) (process, error) {
	shell, err := shellPath()
	if err != nil {
		return nil, err
	}
	masterFD, slave, err := openpty()
	if err != nil {
		return nil, fmt.Errorf("openpty: %w", err)
	}
	master := os.NewFile(uintptr(masterFD), "/dev/ptmx")

	cmd := exec.Command(shell)
	cmd.Dir = workdir
	cmd.Env = append(os.Environ(),
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
		// the pty is a fresh session - make sure it looks and behaves
		// like a real terminal, never like the omega process's stdin
		"TERM_PROGRAM=omega",
	)
	cmd.Stdin = slave
	cmd.Stdout = slave
	cmd.Stderr = slave
	// the child leads its own session with the slave as controlling terminal - job control
	// (Ctrl-C, Ctrl-Z) works, Ctrl-C never reaches omega
	cmd.SysProcAttr = &unix.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		slave.Close()
		master.Close()
		return nil, fmt.Errorf("start %s: %w", shell, err)
	}
	slave.Close()
	return &ptyProcess{master: master, cmd: cmd}, nil
}

type ptyProcess struct {
	master *os.File
	cmd    *exec.Cmd
	done   chan struct{}
	code   int

	// The master close handshake: the session loops park in Read/Write on the master for
	// the shell's whole life, and the kill path must never yank the fd out from under a
	// parked op. On a pollable master (the normal /dev/ptmx) os.File's fdmu makes a
	// concurrent Close race-clean today, but the fd is then loose in the open/close table
	// while the syscall is still parked on it, and a master the runtime could NOT put in
	// the poller (a blocking fd) turns the same close into the classic fd-reuse race: the
	// parked read can come back with another file's bytes. So the close is owned, never
	// raced: an op announces itself under mu before it touches the master and settles
	// after; closeMaster marks the close and performs it only when the count is zero,
	// otherwise the LAST op out closes the master itself. Kill still breaks a parked read
	// the way it always did - the SIGKILL to the child's group hangs the pty up, the read
	// returns EIO at once - so the deferred close lands on the parked op's heels, never
	// under it.
	mu       sync.Mutex
	closed   bool
	inFlight int
}

func (p *ptyProcess) enter() bool {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return false
	}
	p.inFlight++
	p.mu.Unlock()
	return true
}

func (p *ptyProcess) leave() {
	p.mu.Lock()
	p.inFlight--
	own := p.closed && p.inFlight == 0
	p.mu.Unlock()
	if own {
		_ = p.master.Close()
	}
}

func (p *ptyProcess) Read(b []byte) (int, error) {
	if !p.enter() {
		return 0, os.ErrClosed
	}
	defer p.leave()
	return p.master.Read(b)
}

func (p *ptyProcess) Write(b []byte) (int, error) {
	if !p.enter() {
		return 0, os.ErrClosed
	}
	defer p.leave()
	return p.master.Write(b)
}

func (p *ptyProcess) Close() error {
	return p.closeMaster()
}

func (p *ptyProcess) closeMaster() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	idle := p.inFlight == 0
	p.mu.Unlock()
	if idle {
		return p.master.Close()
	}
	return nil
}

// Done runs the watcher: reap the child, then close the done fence.
// The session's watchLoop owns the exit broadcast, so the exit code
// must be stored BEFORE the fence closes.
func (p *ptyProcess) start() {
	p.done = make(chan struct{})
	go func() {
		// ProcessState.ExitCode: -1 when the child was killed by a signal.
		p.cmd.Wait()
		p.code = p.cmd.ProcessState.ExitCode()
		close(p.done)
	}()
}

// Done fires only once the master is drained: a shell that exits with output still
// queued in the pty cannot finish exiting, so a caller that stops reading stalls this
// fence for good (the session's read loop never stops).
func (p *ptyProcess) Done() <-chan struct{} {
	if p.done == nil {
		p.start()
	}
	return p.done
}

func (p *ptyProcess) Kill() error {
	if p.cmd.Process == nil {
		return nil
	}
	if err := unix.Kill(-p.cmd.Process.Pid, unix.SIGKILL); err != nil {
		_ = p.cmd.Process.Kill()
	}
	return p.closeMaster()
}

func (p *ptyProcess) ExitCode() int { return p.code }

func (p *ptyProcess) Resize(rows, cols uint16) error {
	ws := unix.Winsize{Row: rows, Col: cols, Xpixel: 0, Ypixel: 0}
	if err := unix.IoctlSetWinsize(int(p.master.Fd()), unix.TIOCSWINSZ, &ws); err != nil {
		return fmt.Errorf("resize: %w", err)
	}
	return nil
}
