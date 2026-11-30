package main

// The resolved-state surface's host half: the config the machine actually serves from,
// post-normalize (defaults + migration + OMEGA_* env), beside the raw file's hash. It
// rides omegaSettings because that struct already owns the config file path and the
// LoadConfig door the settings pane reads through - one loader, one truth.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"

	agentapi "github.com/EndoTheDev/omega/agent/api"
	"gopkg.in/yaml.v3"
)

// ResolvedConfig answers GET /config/resolved: the effective config truth, read-only.
// Every credential is reduced to its mask; the two hashes let a human see whether the
// file on disk is what the machine resolves (equal) or whether normalization / env /
// a hand edit sits between them (different).
func (s *omegaSettings) ResolvedConfig() (*agentapi.ResolvedConfig, error) {
	cfg, err := LoadConfig(s.path)
	if err != nil {
		return nil, err
	}
	// The effective hash covers the RESOLVED config, serialized through the same encoder
	// writeConfigFile uses - so a file omega wrote and nothing changed hashes equal to
	// itself, and any difference is real drift.
	effective, err := yaml.Marshal(&cfg)
	if err != nil {
		return nil, fmt.Errorf("encode config: %w", err)
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	out := &agentapi.ResolvedConfig{
		ConfigPath:    s.path,
		Serving:       cfg.Provider.Serving,
		EffectiveHash: hashHex(effective),
		RawHash:       hashHex(raw),
	}
	out.ProviderRows = make([]agentapi.ResolvedProviderRow, 0, len(cfg.Provider.Instances))
	for _, inst := range cfg.Provider.Instances {
		row := agentapi.ResolvedProviderRow{
			Name:    inst.Name,
			Type:    inst.Type,
			Host:    inst.Host,
			Serving: inst.Name == cfg.Provider.Serving,
		}
		if inst.APIKey != "" {
			row.APIKeyMask = maskedSecret
		}
		out.ProviderRows = append(out.ProviderRows, row)
		if row.Serving {
			serving := row
			out.ServingRow = &serving
		}
	}
	out.Seats = []agentapi.ResolvedSeat{
		{Seat: "main", Key: "provider.model_name", Model: cfg.Provider.ModelName},
		{Seat: "vision", Key: "provider.vision_model", Model: cfg.VisionModel},
		{Seat: "title", Key: "provider.title_model", Model: cfg.TitleModel},
		{Seat: "compaction", Key: "provider.compaction_model", Model: cfg.CompactionModel},
		{Seat: "summarizer", Key: "provider.summarizer_model", Model: cfg.SummarizerModel},
		{Seat: "skills", Key: "provider.skills_model", Model: cfg.SkillsModel},
		{Seat: "approvals", Key: "provider.approvals_model", Model: cfg.ApprovalsModel},
	}
	return out, nil
}

// hashHex is sha256 rendered as the lowercase hex the wire carries.
func hashHex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
