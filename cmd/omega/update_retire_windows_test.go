//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestRetireConsoleTwin removes a twin an older release installed beside the exe: one
// image serves the terminal and the double-click now, and a stale .COM shadows it.
func TestRetireConsoleTwin(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "omega.exe")
	twin := filepath.Join(dir, "omega.com")
	bak := twin + ".bak"
	for _, p := range []string{exe, twin, bak} {
		if err := os.WriteFile(p, []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	retireConsoleTwin(exe)
	if _, err := os.Stat(twin); !os.IsNotExist(err) {
		t.Fatalf("the twin survived the retire: %v", err)
	}
	if _, err := os.Stat(bak); !os.IsNotExist(err) {
		t.Fatalf("the twin backup survived the retire: %v", err)
	}
	if _, err := os.Stat(exe); err != nil {
		t.Fatalf("the retire removed the exe: %v", err)
	}
}

// TestRetireConsoleTwinLeavesTheRunningImage: a twin that updated itself runs from the
// .com slot, and Windows locks a running image - the retire must skip it rather than warn
// on every run.
func TestRetireConsoleTwinLeavesTheRunningImage(t *testing.T) {
	dir := t.TempDir()
	running := filepath.Join(dir, "omega.com")
	if err := os.WriteFile(running, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	retireConsoleTwin(running)
	if _, err := os.Stat(running); err != nil {
		t.Fatalf("the retire removed the running image: %v", err)
	}
}
