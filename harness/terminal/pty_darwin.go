//go:build darwin

// Package terminal - the pty seam's darwin leg: the BSD openpty route on /dev/ptmx.
// The Linux devpts ioctl set does not exist here, so the grant/unlock/name trio
// (grantpt(3), unlockpt(3), ptsname(3)) is reproduced with its underlying ioctls.
package terminal

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"unsafe"

	"golang.org/x/sys/unix"
)

// ptySupported: the darwin build carries the pty door.
const ptySupported = true

func spawnProcess(workdir string) (process, error) {
	shell := shellPath()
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

func openpty() (int, *os.File, error) {
	m, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, nil, err
	}
	cleanup := func() {
		unix.Close(m)
	}
	// ptsname: the kernel writes the slave's /dev node path into the buffer the ioctl
	// request's parameter length declares (128 bytes for TIOCPTYGNAME).
	var nameBuf [128]byte
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(m), uintptr(unix.TIOCPTYGNAME), uintptr(unsafe.Pointer(&nameBuf[0]))); errno != 0 {
		cleanup()
		return -1, nil, fmt.Errorf("pty name: %w", errno)
	}
	end := bytes.IndexByte(nameBuf[:], 0)
	if end < 0 {
		cleanup()
		return -1, nil, errors.New("pty name: TIOCPTYGNAME left the name unterminated")
	}
	name := string(nameBuf[:end])
	// grantpt/unlockpt on the BSD model: the slave side is handed to this uid and its
	// lock flag cleared. Both ioctls ignore the arg they are given.
	if err := unix.IoctlSetPointerInt(m, unix.TIOCPTYGRANT, 0); err != nil {
		cleanup()
		return -1, nil, fmt.Errorf("grant pty: %w", err)
	}
	if err := unix.IoctlSetPointerInt(m, unix.TIOCPTYUNLK, 0); err != nil {
		cleanup()
		return -1, nil, fmt.Errorf("unlock pty: %w", err)
	}
	s, err := unix.Open(name, unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		cleanup()
		return -1, nil, fmt.Errorf("open slave %s: %w", name, err)
	}
	return m, os.NewFile(uintptr(s), name), nil
}

// shellPath picks the shell the same way VS Code's default profile does.
func shellPath() string {
	candidates := []string{}
	if sh := os.Getenv("SHELL"); sh != "" {
		candidates = append(candidates, sh)
	}
	candidates = append(candidates, "/bin/zsh", "/bin/bash", "/bin/sh")
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return "/bin/sh"
}

type ptyProcess struct {
	master *os.File
	cmd    *exec.Cmd
	done   chan struct{}
	code   int

	// Close is owned, never raced - the same handshake the linux door carries: an op
	// announces itself under mu before it touches the master and settles after; close
	// marks the close and performs it only when the count is zero, otherwise the last
	// op out closes the master itself. A kill hangs the pty up, so a parked read
	// returns at once and the deferred close lands on its heels, never under it.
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
