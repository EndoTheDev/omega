//go:build windows

package core

import (
	"os/exec"
	"syscall"
)

// createNoWindow is CREATE_NO_WINDOW, which syscall does not export.
const createNoWindow = 0x08000000

// HideConsole keeps cmd off a visible console: a console child of a console-less
// parent allocates a fresh one, and its teardown kills the child with 0xC000013A.
// Spawns with their own detach semantics (the terminal capsule) set the flags.
func HideConsole(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= createNoWindow
	cmd.SysProcAttr.HideWindow = true
}
