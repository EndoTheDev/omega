//go:build windows

package terminal

import (
	"testing"

	"golang.org/x/sys/windows"
)

// The serializer's windows pin: the default (cmd) shell string must ride a RAW child
// command line.
func TestBuildShellRawCommandLineWindows(t *testing.T) {
	if err := SetShell(""); err != nil {
		t.Fatalf("clear: %v", err)
	}
	command := `powershell -NoProfile -Command "$x=5; Write-Output $x"`
	c, err := detachedShellCommand(command)
	if err != nil {
		t.Fatalf("detachedShellCommand: %v", err)
	}
	if c.SysProcAttr == nil || c.SysProcAttr.CmdLine != "cmd /C "+command {
		t.Fatalf("the shell string must ride a raw command line verbatim, got CmdLine=%q", c.SysProcAttr.CmdLine)
	}
	if len(c.Args) != 1 {
		t.Fatalf("argv must stay empty (nothing to escape), got %v", c.Args)
	}
}

// The visible-console pin: a tool exec never owns a console window. Asserted after
// detachChild, which ORs the process-group flag into the same field - the suppression
// must survive that OR, not merely exist before it.
func TestDetachedShellSuppressesConsoleWindow(t *testing.T) {
	c, err := detachedShellCommand("echo no-window-pin")
	if err != nil {
		t.Fatalf("detachedShellCommand: %v", err)
	}
	tree := detachChild(c)
	defer tree.close()

	if c.SysProcAttr == nil {
		t.Fatal("the shell child must carry a SysProcAttr")
	}
	if c.SysProcAttr.CreationFlags&windows.CREATE_NO_WINDOW == 0 {
		t.Fatalf("CREATE_NO_WINDOW is missing from CreationFlags 0x%x: the child would allocate a visible console",
			c.SysProcAttr.CreationFlags)
	}
	if !c.SysProcAttr.HideWindow {
		t.Fatal("HideWindow must be set alongside CREATE_NO_WINDOW (SW_HIDE on any window the child would show)")
	}
	if c.SysProcAttr.CreationFlags&createNewProcessGroup == 0 {
		t.Fatalf("detachChild's process-group flag was lost: CreationFlags 0x%x", c.SysProcAttr.CreationFlags)
	}
}
