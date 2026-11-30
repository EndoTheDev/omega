//go:build windows

package terminal

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// detachedShellCommand: no ctx, so a run cancellation never kills the shell child
// (detachChild adds the process group + job object). The command rides a RAW child
// command line, unescaped and byte-for-byte as typed - argv is never re-quoted.
//
// CREATE_NO_WINDOW: a tool exec never owns a visible console. omega usually runs with
// no console (the desktop lane is a scheduled task), and a console child of a
// console-less parent allocates a fresh one - which Win11 hands to Windows Terminal as
// a foreground tab titled with the command line, stealing focus mid-turn.
func detachedShellCommand(command string) *exec.Cmd {
	c := exec.Command("cmd")
	c.SysProcAttr = &syscall.SysProcAttr{
		CmdLine:       "cmd /C " + command,
		CreationFlags: windows.CREATE_NO_WINDOW,
		HideWindow:    true,
	}
	return c
}
