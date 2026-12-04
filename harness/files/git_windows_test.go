//go:build windows

package files

import (
	"context"
	"testing"

	"golang.org/x/sys/windows"
)

// The visible-console pin: a git spawn never owns a console window. A console child of
// a console-less parent allocates a fresh one, and its teardown is what kills the child
// with 0xC000013A (STATUS_CONTROL_C_EXIT) mid-read.
func TestGitCommandSuppressesConsoleWindow(t *testing.T) {
	cmd := gitCommand(context.Background(), t.TempDir(), "status")
	if cmd.SysProcAttr == nil {
		t.Fatal("the git child must carry a SysProcAttr")
	}
	if cmd.SysProcAttr.CreationFlags&windows.CREATE_NO_WINDOW == 0 {
		t.Fatalf("CREATE_NO_WINDOW is missing from CreationFlags 0x%x: the child would allocate a visible console",
			cmd.SysProcAttr.CreationFlags)
	}
	if !cmd.SysProcAttr.HideWindow {
		t.Fatal("HideWindow must be set alongside CREATE_NO_WINDOW (SW_HIDE on any window the child would show)")
	}
}
