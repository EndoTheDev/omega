//go:build windows

package cron

// sweep_windows_test.go: the Windows-only pins for the state file's two sharing-violation
// windows. A handle opened without share-delete fails both sides: waitForState's read of
// cronstate.json (the runner's atomic swap holds the file with DELETE access for the length
// of the rename) and saveCronState's rename over it. The poll must treat the failure as a
// retry; the save must wait the reader out and still land the new bytes.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestWaitForStateRetriesThroughPinnedFile(t *testing.T) {
	home := t.TempDir()
	writeState(t, home, cronState{Jobs: map[string]int64{}})
	p, err := syscall.UTF16PtrFromString(filepath.Join(home, cronStateFileName))
	if err != nil {
		t.Fatal(err)
	}
	// Share mode 0: every os.ReadFile of the pinned file fails with the sharing violation.
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatalf("pin open: %v", err)
	}
	go func() {
		time.Sleep(200 * time.Millisecond)
		_ = syscall.CloseHandle(h)
	}()
	waitForState(t, home, func(st cronState) bool {
		return len(st.Jobs) == 0
	})
}

// A reader holds cronstate.json for 120ms, shorter than the save's retry budget: the save
// waits it out and the disk holds the new state. A save with no retry fails here; so does
// one whose budget is shorter than the hold.
func TestSaveCronStateSwapsThroughAPinnedFile(t *testing.T) {
	const (
		pinHold   = 120 * time.Millisecond
		pinRounds = 5
	)
	home := t.TempDir()
	writeState(t, home, cronState{Jobs: map[string]int64{"stale": 100}})
	r := NewRunner(&Config{}, home)
	r.lastFire = map[string]int64{"daily": 42}

	for round := 1; round <= pinRounds; round++ {
		release := pinState(t, home)
		timer := time.AfterFunc(pinHold, release)
		started := time.Now()
		err := saveWithin(t, r)
		outlivedPin := time.Since(started) >= pinHold
		timer.Stop()
		release()
		if err != nil {
			t.Fatalf("round %d: save under a reader that releases after %v: %v", round, pinHold, err)
		}
		// Only a save that outlived the pin proves the retry: under load the test goroutine
		// can run past the release before the save's first attempt, and such a round passes
		// on any code.
		if !outlivedPin {
			continue
		}
		if st := readState(t, home); st.Jobs["daily"] != 42 || len(st.Jobs) != 1 {
			t.Fatalf("round %d: on-disk state after the save = %+v, want jobs {daily:42}", round, st)
		}
		return
	}
	t.Fatalf("no round out of %d outlived the %v pin; the retry is unproven", pinRounds, pinHold)
}

// A reader that never lets go inside the budget: the save returns its last error instead of
// hanging, and the destination keeps the old bytes.
func TestSaveCronStateFailsLoudOnAFileHeldPastTheBudget(t *testing.T) {
	home := t.TempDir()
	writeState(t, home, cronState{Jobs: map[string]int64{"stale": 100}})
	r := NewRunner(&Config{}, home)
	r.lastFire = map[string]int64{"daily": 42}
	release := pinState(t, home)

	err := saveWithin(t, r)
	release()
	if err == nil {
		t.Fatalf("save under a reader held past the %v retry budget returned no error", swapRetryBudget)
	}
	if st := readState(t, home); st.Jobs["stale"] != 100 || len(st.Jobs) != 1 {
		t.Fatalf("on-disk state after the failed save = %+v, want the old jobs {stale:100}", st)
	}
}

// saveWithin runs the save off the test goroutine, so a hang fails the test at the
// package's wait bound instead of at the suite deadline.
func saveWithin(t *testing.T, r *Runner) error {
	t.Helper()
	started := time.Now()
	done := make(chan error, 1)
	go func() { done <- r.saveCronState() }()
	select {
	case err := <-done:
		t.Logf("saveCronState returned after %v: %v", time.Since(started), err)
		return err
	case <-time.After(testWaitTimeout):
		t.Fatal("saveCronState hung under a pinned state file")
		return nil
	}
}

// pinState opens cronstate.json with share mode 0, so no rename over it succeeds until the
// returned release runs; a test ending any other way releases it at cleanup.
func pinState(t *testing.T, home string) func() {
	t.Helper()
	p, err := syscall.UTF16PtrFromString(filepath.Join(home, cronStateFileName))
	if err != nil {
		t.Fatal(err)
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatalf("pin open: %v", err)
	}
	release := sync.OnceFunc(func() {
		// A failed close has no reader left to tell.
		_ = syscall.CloseHandle(h)
	})
	t.Cleanup(release)
	return release
}

// Two saves overlap in one process: the first save's swap is held, then refused, while the
// second save has its own temp file staged. The failure removes only the first save's temp
// file, so the second's survives intact and the second save lands. One Runner serializes
// its saves, so two Runners on one home are how two saves come to overlap.
func TestFailedSaveLeavesAnotherSavesTmpIntact(t *testing.T) {
	home := t.TempDir()
	writeState(t, home, cronState{Jobs: map[string]int64{"stale": 100}})
	failing := NewRunner(&Config{}, home)
	failing.lastFire = map[string]int64{"failing": 2}
	other := NewRunner(&Config{}, home)
	other.lastFire = map[string]int64{"other": 1}

	// The swap hook holds each save where its temp file is already staged, and refuses only
	// the first save's swap. No outcome below waits on the product's retry budget.
	var calls atomic.Int32
	entered := make(chan string, 2)
	releaseFailing := make(chan struct{})
	releaseOther := make(chan struct{})
	abort := make(chan struct{})
	swapStateFile = func(tmp, path string) error {
		n := calls.Add(1)
		entered <- tmp
		gate := releaseOther
		if n == 1 {
			gate = releaseFailing
		}
		select {
		case <-gate:
		case <-abort:
			return errors.New("test: save aborted")
		}
		if n == 1 {
			return errors.New("test: swap refused")
		}
		return swapFile(tmp, path)
	}
	t.Cleanup(func() {
		swapStateFile = swapFile
		close(abort)
	})
	await := func() string {
		t.Helper()
		select {
		case name := <-entered:
			return name
		case <-time.After(testWaitTimeout):
			t.Fatal("a save never reached its swap")
			return ""
		}
	}

	failed := make(chan error, 1)
	go func() { failed <- failing.saveCronState() }()
	await()

	completed := make(chan error, 1)
	go func() { completed <- other.saveCronState() }()
	await()

	staged := stateTmps(t, home)
	if len(staged) != 2 {
		t.Fatalf("temp files while both saves await their swap = %v, want one per save", staged)
	}

	close(releaseFailing)
	var failErr error
	select {
	case failErr = <-failed:
	case <-time.After(testWaitTimeout):
		t.Fatal("the refused save never returned")
	}
	if failErr == nil {
		t.Fatal("the refused save returned no error")
	}

	// The failed save took only its own temp file: the other save's is still staged.
	left := stateTmps(t, home)
	if len(left) != 1 {
		t.Fatalf("temp files after the failed save = %v, want the other save's one", left)
	}
	stagedBytes, err := os.ReadFile(left[0])
	if err != nil {
		t.Fatalf("read the surviving temp file %s: %v", left[0], err)
	}
	if !strings.Contains(string(stagedBytes), `"other"`) || strings.Contains(string(stagedBytes), `"failing"`) {
		t.Fatalf("surviving temp file %s holds %s, want the other save's state", left[0], stagedBytes)
	}

	close(releaseOther)
	select {
	case err := <-completed:
		if err != nil {
			t.Fatalf("the save whose temp file survived the failure: %v", err)
		}
	case <-time.After(testWaitTimeout):
		t.Fatal("the save whose temp file survived never finished")
	}
	if st := readState(t, home); st.Jobs["other"] != 1 || len(st.Jobs) != 1 {
		t.Fatalf("on-disk state after both saves = %+v, want jobs {other:1}", st)
	}
	if left := stateTmps(t, home); len(left) != 0 {
		t.Fatalf("temp files left behind: %v", left)
	}
}
