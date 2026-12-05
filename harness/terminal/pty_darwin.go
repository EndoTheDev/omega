//go:build darwin

package terminal

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/unix"
)

// openpty opens the master/slave pair on the BSD route: /dev/ptmx plus the grantpt(3),
// unlockpt(3) and ptsname(3) behaviour reproduced with the ioctls underneath them.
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
