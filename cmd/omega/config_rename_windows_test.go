//go:build windows

package main

// The Windows half of the config replace: a held target must not fail a toggle.

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestWriteDisabledRetriesHeldTarget pins the Windows rename retry: a target
// open without delete sharing (an AV scan, the indexer, an editor) makes
// os.Rename answer access denied. The replace must retry the rename, log the
// transient sighting once, and land the toggle; a clean replace logs nothing.
func TestWriteDisabledRetriesHeldTarget(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(toggleYAML), 0o600); err != nil {
		t.Fatalf("seed config: %v", err)
	}

	// Read/write sharing keeps writeDisabled's own read working; the missing
	// delete sharing is what makes the replace fail like a genuinely held file.
	heldPath, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatalf("encode path: %v", err)
	}
	holder, err := syscall.CreateFile(heldPath,
		syscall.GENERIC_READ, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE,
		nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatalf("hold target: %v", err)
	}
	held := true
	defer func() {
		if held {
			syscall.CloseHandle(holder)
		}
	}()

	// Wrap the rename seam only to release the handle after the first, really
	// failing attempt: the retry then sees a free target.
	origRename := renameFile
	attempts := 0
	renameFile = func(from, to string) error {
		attempts++
		renameErr := origRename(from, to)
		if attempts == 1 {
			syscall.CloseHandle(holder)
			held = false
		}
		return renameErr
	}
	defer func() { renameFile = origRename }()

	backoff := renameBackoff
	renameBackoff = time.Millisecond
	defer func() { renameBackoff = backoff }()

	var writeErr error
	out := captureStderr(t, func() {
		writeErr = writeDisabled(path, DisabledNamespaces{Modules: []string{"delegate"}})
	})
	if writeErr != nil {
		t.Fatalf("writeDisabled with a held target: %v", writeErr)
	}
	if attempts != 2 {
		t.Fatalf("replace attempts = %d, want 2 (one held attempt, one retry)", attempts)
	}
	if n := strings.Count(out, "config replace retried"); n != 1 {
		t.Fatalf("retry log lines = %d, want 1 (stderr %q)", n, out)
	}
	t.Logf("retried replace logged: %s", strings.TrimSpace(out))
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("written config unreadable: %v", err)
	}
	if len(cfg.Disabled.Modules) != 1 || cfg.Disabled.Modules[0] != "delegate" {
		t.Fatalf("config disabled = %v, want [delegate]", cfg.Disabled.Modules)
	}

	quiet := captureStderr(t, func() {
		writeErr = writeDisabled(path, DisabledNamespaces{})
	})
	if writeErr != nil {
		t.Fatalf("clean replace: %v", writeErr)
	}
	if quiet != "" {
		t.Fatalf("the happy path logged: %q", quiet)
	}
}
