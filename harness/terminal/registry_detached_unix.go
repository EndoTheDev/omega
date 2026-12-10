//go:build unix

package terminal

import (
	"errors"
	"fmt"
	"os/exec"
	"syscall"
)

func detachChild(cmd *exec.Cmd) treeKiller {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
	return treeKiller{}
}

type treeKiller struct{}

func (treeKiller) attach(cmd *exec.Cmd) {}

// term is the pid-level TERM.
func (treeKiller) term(pid int) error { return signalTerm(pid) }

func (treeKiller) kill(pid int) error { return signalKill(pid) }

func (treeKiller) close() {}

func groupAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// signalTerm signals the child's whole process group. The detached shell is the group
// leader, so TERM reaches the command's children - a spawned pipeline must not leave
// grandchildren running after a kill.
func signalTerm(pid int) error {
	return signalGroup(pid, syscall.SIGTERM)
}

// signalKill escalates to SIGKILL on the process group. ESRCH is already-dead -
// callers re-check liveness either way.
func signalKill(pid int) error {
	return signalGroup(pid, syscall.SIGKILL)
}

// groupSignal is syscall.Kill; a seam so the EPERM fallback below is testable on a box
// whose kernel answers a dead group with ESRCH.
var groupSignal = syscall.Kill

// signalRefused reports a group signal the kernel could not deliver because the group
// takes no signal: darwin answers EPERM where nobody can receive it, and both darwin and
// linux answer ESRCH where no member is left - gone or going, never running on.
func signalRefused(err error) bool {
	return errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.ESRCH)
}

// signalGroup signals the group led by pid. XNU's killpg answers EPERM where Linux
// answers ESRCH: a group whose only member is a zombie, or a group with nobody left,
// has no process able to receive the signal (POSIX leaves that answer open, and darwin
// took EPERM). That is a dead group, not a refusal - so an EPERM falls back to the
// leader's own pid, which a zombie still accepts and a reaped one answers ESRCH to, and
// the caller's liveness checks settle the rest. A group with a living member is a
// receiver, so the group signal is never masked where it reaches anyone.
func signalGroup(pid int, signal syscall.Signal) error {
	if pid < 2 {
		return fmt.Errorf("refusing to signal group %d: that is not one child's group", pid)
	}
	err := groupSignal(-pid, signal)
	if err != nil && errors.Is(err, syscall.EPERM) {
		return groupSignal(pid, signal)
	}
	return err
}
