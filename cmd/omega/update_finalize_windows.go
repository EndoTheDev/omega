//go:build windows

package main

// The Windows finalize mechanism: swap the staged exe into place, spawn the new
// binary DETACHED, supervise the same 30s window from the parent, then exit. Windows has
// no syscall.Exec, so the parent is the supervisor: a finalize that left a half-swapped
// install or an unsupervised process would be a defect, not a platform variance.

import (
	"fmt"
	"os"
	"time"
)

// finalizePlatform implements the host-mode seam for Windows.
func finalizePlatform(req finalizeRequest) (finalizeOutcome, error) {
	// The swap is atomic per file: the running image is renamed into omega.bak and the
	// staged binary copied into its place, exactly like the CLI's replaceBinary.
	if err := req.Swap(req.StagedPath, req.ExePath); err != nil {
		return finalizeOutcome{Serving: true}, fmt.Errorf("swap the staged binary: %w", err)
	}
	// The console twin installs with its exe or not at all: a newer omega.com beside a
	// reverted exe would resolve the typed word to a release nobody accepted.
	twinHadPrior := req.TwinPath != "" && fileExists(req.TwinPath)
	if req.TwinPath != "" {
		if err := req.Swap(req.StagedTwinPath, req.TwinPath); err != nil {
			revertTwinSlot(req, twinHadPrior)
			_ = req.Rollback(req.ExePath, req.ExePath+".bak")
			return finalizeOutcome{Serving: true}, fmt.Errorf("swap the console twin: %w", err)
		}
	}
	revert := func() {
		revertTwinSlot(req, twinHadPrior)
		_ = req.Rollback(req.ExePath, req.ExePath+".bak")
	}
	if req.Stop != nil {
		req.Stop()
	}
	// The store is closed now: re-take the snapshot so a row the old serve committed before
	// the stop is still in the rollback point.
	if req.Checkpoint != nil {
		if err := req.Checkpoint(); err != nil {
			revert()
			return finalizeOutcome{}, fmt.Errorf("re-checkpoint the rollback snapshot: %w", err)
		}
	}
	// The child binds the same port: the parent's listener must be released first.
	if err := waitPortFree(req.PortAddr, 20*time.Second); err != nil {
		revert()
		return finalizeOutcome{}, fmt.Errorf("release the serving port: %w", err)
	}
	child, err := req.Spawn(req.ConfigPath)
	if err != nil {
		revert()
		return finalizeOutcome{}, fmt.Errorf("start the new binary: %w", err)
	}
	if err := superviseWindow(req); err != nil {
		if child != nil {
			_ = child.Kill()
		}
		revert()
		return finalizeOutcome{}, err
	}
	return finalizeOutcome{}, nil
}

// revertTwinSlot returns the twin slot to its pre-install state. A twin the update
// replaced comes back from omega.com.bak; a twin the update introduced - a first
// install leaves no .bak - is REMOVED, because a newer omega.com beside a reverted exe
// resolves the typed word to a release nobody accepted, and with no twin the typed word
// falls back to the restored omega.exe.
func revertTwinSlot(req finalizeRequest, hadPrior bool) {
	if req.TwinPath == "" {
		return
	}
	if hadPrior {
		if err := req.Rollback(req.TwinPath, req.TwinPath+".bak"); err != nil && req.Logf != nil {
			req.Logf("update: reverting the console twin: %v", err)
		}
		return
	}
	if err := os.Remove(req.TwinPath); err != nil && !os.IsNotExist(err) && req.Logf != nil {
		req.Logf("update: removing the first-install console twin: %v", err)
	}
}

// spawnFinalizeChild starts the installed binary detached, exactly like the desktop's
// instance spawn but with no job object: the replacement server outlives the parent
// that supervises the swap.
func spawnFinalizeChild(configPath string) (finalizeChild, error) {
	proc, err := startDetachedServe(configPath)
	if err != nil {
		return nil, err
	}
	return proc, nil
}
