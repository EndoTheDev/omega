package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// TestRepoRootLayout pins the root cleanup: the bench image and the sandbox
// files live under scripts/bench/, the systemd unit under scripts/deploy/, and
// no bench, docker or deploy folder sits at the root.
func TestRepoRootLayout(t *testing.T) {
	root := filepath.Join("..", "..")
	for _, name := range []string{
		"Dockerfile.test",
		"bench-compose.yml",
		"bench-config.yaml",
		"sandbox-smoke.ps1",
		"windows-sandbox.wsb",
	} {
		path := filepath.Join(root, "scripts", "bench", name)
		if _, err := os.Stat(path); err != nil {
			t.Errorf("scripts/bench/%s is missing: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "scripts", "deploy", "omega.service")); err != nil {
		t.Errorf("scripts/deploy/omega.service is missing: %v", err)
	}
	for _, dir := range []string{"bench", "docker", "deploy"} {
		if _, err := os.Stat(filepath.Join(root, dir)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s must not exist at the repo root (stat error: %v)", dir, err)
		}
	}
}
