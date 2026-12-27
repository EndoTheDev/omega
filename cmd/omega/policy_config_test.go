package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The retired operator policy key must be loud: a config that still carries text under it
// does not load, and the error names the new home of the text. An empty or absent key loads.
func TestLoadConfigRetiredPolicyKey(t *testing.T) {
	home := t.TempDir()
	write := func(body string) string {
		path := filepath.Join(home, "config.yaml")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatalf("write config: %v", err)
		}
		return path
	}
	base := "provider:\n  model_name: m\ntrust:\n  approval:\n    mode: smart\n"

	if _, err := LoadConfig(write(base)); err != nil {
		t.Fatalf("a config without the old key failed: %v", err)
	}
	if _, err := LoadConfig(write(base + "    smart_policy: \"\"\n")); err != nil {
		t.Fatalf("an empty old key failed: %v", err)
	}
	_, err := LoadConfig(write(base + "    smart_policy: |\n      one line\n"))
	if err == nil || !strings.Contains(err.Error(), "smart_policy was removed") || !strings.Contains(err.Error(), "policy_file") {
		t.Fatalf("an old key with text gave %v, want the error that names the old key and the new file", err)
	}
}

// The policy settings have defaults, an env override, and a floor of one.
func TestPolicySettingsDefaultsAndLimit(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Trust.Approval.PolicyFile != "policy.md" || cfg.Trust.Approval.PolicyCharLimit != 4400 {
		t.Fatalf("policy defaults = %q and %d, want policy.md and 4400", cfg.Trust.Approval.PolicyFile, cfg.Trust.Approval.PolicyCharLimit)
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	body := "provider:\n  model_name: m\ntrust:\n  approval:\n    policy_char_limit: 0\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	if _, err := LoadConfig(path); err == nil || !strings.Contains(err.Error(), "policy_char_limit must be > 0") {
		t.Fatalf("a limit of 0 gave %v, want the floor error", err)
	}
	t.Setenv("OMEGA_POLICY_CHAR_LIMIT", "12")
	body = "provider:\n  model_name: m\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("load with the env: %v", err)
	}
	if cfg.Trust.Approval.PolicyCharLimit != 12 {
		t.Fatalf("the env gave %d, want 12", cfg.Trust.Approval.PolicyCharLimit)
	}
}
