package main

import (
	"strings"
	"testing"
)

// TestResolvedConfigServesTheEffectiveTruth pins the host half of GET /config/resolved:
// the pick resolves against the stack, the stack rows carry name/type/host with the key
// reduced to its mask, the seats read the configured words, and both hashes are present.
func TestResolvedConfigServesTheEffectiveTruth(t *testing.T) {
	path := writeTestConfig(t, strings.Join([]string{
		"provider:",
		"  model_name: test-model",
		"  serving: work",
		"  instances:",
		"    - name: work",
		"      type: openai",
		"      host: http://work:1234",
		"      api_key: sk-work-secret",
		"    - name: local",
		"      type: ollama",
		"      host: http://localhost:11434",
		"vision_model: default",
		"",
	}, "\n"))
	s := &omegaSettings{path: path}

	res, err := s.ResolvedConfig()
	if err != nil {
		t.Fatalf("ResolvedConfig: %v", err)
	}
	if res.Serving != "work" {
		t.Errorf("serving = %q, want the pick \"work\"", res.Serving)
	}
	if res.ServingRow == nil || res.ServingRow.Name != "work" || res.ServingRow.Host != "http://work:1234" {
		t.Fatalf("serving_row = %+v, want the work row", res.ServingRow)
	}
	if len(res.ProviderRows) != 2 {
		t.Fatalf("provider_rows = %d, want 2", len(res.ProviderRows))
	}
	if res.ProviderRows[0].APIKeyMask != maskedSecret {
		t.Errorf("work api_key_mask = %q, want %q", res.ProviderRows[0].APIKeyMask, maskedSecret)
	}
	if res.ProviderRows[1].APIKeyMask != "" {
		t.Errorf("local api_key_mask = %q, want empty", res.ProviderRows[1].APIKeyMask)
	}
	if res.ProviderRows[0].Serving != true || res.ProviderRows[1].Serving {
		t.Error("serving flags do not mark exactly the picked row")
	}
	if len(res.Seats) != 7 {
		t.Fatalf("seats = %d, want the seven model slots", len(res.Seats))
	}
	if res.Seats[0].Seat != "main" || res.Seats[0].Model != "test-model" {
		t.Errorf("main seat = %+v, want test-model", res.Seats[0])
	}
	if res.Seats[1].Seat != "vision" || res.Seats[1].Model != "default" {
		t.Errorf("vision seat = %+v, want the literal \"default\"", res.Seats[1])
	}
	if len(res.EffectiveHash) != 64 || len(res.RawHash) != 64 {
		t.Errorf("hashes = %q / %q, want two sha256 digests", res.EffectiveHash, res.RawHash)
	}
	if strings.Contains(res.EffectiveHash, "sk-work") || strings.Contains(res.RawHash, "sk-work") {
		t.Error("a hash carries the raw secret text")
	}
}

// TestResolvedConfigHashesShowWrittenVersusServed: a hand-written (un-normalized) file
// hashes differently from the config it resolves to, and the file omega itself writes
// hashes equal - that equality is the surface's drift signal.
func TestResolvedConfigHashesShowWrittenVersusServed(t *testing.T) {
	path := writeTestConfig(t, "provider:\n  model_name: test-model\n")
	s := &omegaSettings{path: path}

	hand, err := s.ResolvedConfig()
	if err != nil {
		t.Fatalf("ResolvedConfig: %v", err)
	}
	if hand.EffectiveHash == hand.RawHash {
		t.Error("a hand-written file (defaults never materialized) hashed equal to its resolution")
	}

	// The save door's own writer: the bytes it lands ARE the normalized config, so the
	// next read sees zero drift.
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if err := writeConfigFile(path, &cfg); err != nil {
		t.Fatalf("writeConfigFile: %v", err)
	}
	served, err := s.ResolvedConfig()
	if err != nil {
		t.Fatalf("ResolvedConfig after save: %v", err)
	}
	if served.EffectiveHash != served.RawHash {
		t.Errorf("a file omega wrote hashed as drift: effective %s raw %s", served.EffectiveHash, served.RawHash)
	}
}
