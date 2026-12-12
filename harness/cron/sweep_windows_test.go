//go:build windows

package cron

// sweep_windows_test.go: the Windows-only pins for the state file's two sharing-violation
// windows. A handle opened without share-delete fails both sides: waitForState's read of
// cronstate.json (the runner's atomic swap holds the file with DELETE access for the length
// of the rename) and saveCronState's rename over it. The poll must treat the failure as a
// retry; the save must wait the reader out and still land the new bytes.

import (
	"path/filepath"
	"sync"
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
