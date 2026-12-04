//go:build !windows

package core

import "os/exec"

// HideConsole is a no-op outside Windows: there is no console to suppress.
func HideConsole(cmd *exec.Cmd) {}
