//go:build linux

package terminal

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// openpty opens the master/slave pair on the Linux devpts route: /dev/ptmx, the slave's
// lock cleared via TIOCSPTLCK, its number read via TIOCGPTN, then /dev/pts/<n> opened.
func openpty() (int, *os.File, error) {
	m, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, nil, err
	}
	cleanup := func() {
		unix.Close(m)
	}
	// grantpt/unlockpt: clear the TIOCSPTLCK lock flag on the master.
	if err := unix.IoctlSetPointerInt(m, unix.TIOCSPTLCK, 0); err != nil {
		cleanup()
		return -1, nil, fmt.Errorf("unlock pty: %w", err)
	}
	n, err := unix.IoctlGetInt(m, unix.TIOCGPTN)
	if err != nil {
		cleanup()
		return -1, nil, fmt.Errorf("pty name: %w", err)
	}
	s, err := unix.Open(fmt.Sprintf("/dev/pts/%d", n), unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		cleanup()
		return -1, nil, fmt.Errorf("open slave: %w", err)
	}
	return m, os.NewFile(uintptr(s), fmt.Sprintf("/dev/pts/%d", n)), nil
}

// shellPath picks the shell the same way VS Code's default profile does.
func shellPath() string {
	candidates := []string{}
	if sh := os.Getenv("SHELL"); sh != "" {
		candidates = append(candidates, sh)
	}
	candidates = append(candidates, "/bin/bash", "/bin/sh")
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return "/bin/sh"
}
