//go:build unix

package terminal

// The group-signal settle: darwin's killpg answers EPERM where linux answers ESRCH, and
// a kernel that never produces EPERM cannot prove the fallback. The seam (groupSignal)
// makes the answer testable on every unix build.

import (
	"errors"
	"slices"
	"syscall"
	"testing"
)

func TestSignalGroupSettlesADeadGroupsEPERM(t *testing.T) {
	t.Cleanup(func() { groupSignal = syscall.Kill })

	var calls []int
	var groupErr, pidErr error
	groupSignal = func(pid int, _ syscall.Signal) error {
		calls = append(calls, pid)
		if pid < 0 {
			return groupErr
		}
		return pidErr
	}

	// the darwin answer for a zombie-only group: the leader's own pid still takes it
	groupErr, pidErr = syscall.EPERM, nil
	if err := signalGroup(4242, syscall.SIGTERM); err != nil {
		t.Fatalf("signalGroup = %v, want the pid fallback to carry it", err)
	}
	if want := []int{-4242, 4242}; !slices.Equal(calls, want) {
		t.Fatalf("signals = %v, want %v (the group, then the leader's pid)", calls, want)
	}

	// a refusal on both is a real refusal, never a swallow
	calls = nil
	pidErr = syscall.EPERM
	if err := signalGroup(4242, syscall.SIGKILL); !errors.Is(err, syscall.EPERM) {
		t.Fatalf("both denied = %v, want EPERM", err)
	}

	// ESRCH is already-dead: the caller re-checks liveness, no second signal
	calls = nil
	groupErr, pidErr = syscall.ESRCH, nil
	if err := signalGroup(4242, syscall.SIGTERM); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("dead group = %v, want ESRCH", err)
	}
	if want := []int{-4242}; !slices.Equal(calls, want) {
		t.Fatalf("signals = %v, want %v (no fallback on ESRCH)", calls, want)
	}

	// kill(-1, ...) is every process this user may signal, not one child's group
	calls = nil
	groupErr, pidErr = nil, nil
	if err := signalGroup(1, syscall.SIGTERM); err == nil {
		t.Fatal("group 1 was signaled: that is the whole user's process set")
	}
	if len(calls) != 0 {
		t.Fatalf("signals = %v, want none for pid 1", calls)
	}
}
