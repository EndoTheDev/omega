package main

import (
	"testing"
)

// The serving pick: a name reference into the stack. These pins are the card's law -
// the pick serves, renaming/removing is free, a dropped pick leaves no server, and the
// legacy "default" row keeps working on load without ever becoming magic again.

func TestProviderPickServes(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Provider.ModelName = "main-model"
	cfg.Provider.Instances = []ProviderInstance{
		{Name: "home", Type: "ollama", Host: "http://home:11434"},
		{Name: "work", Type: "openai", Host: "http://work:9000", APIKey: "sk-work"},
	}
	cfg.Provider.Serving = "work"

	if inst, ok := cfg.servingInstance(); !ok || inst.Name != "work" {
		t.Fatalf("servingInstance() = %+v, %v; want the picked row", inst, ok)
	}
	sec := providerSection(cfg)
	if sec.Serving != "work" {
		t.Fatalf("provider section serving = %q, want work", sec.Serving)
	}
	if sec.Type != "openai" || sec.Host != "http://work:9000" || sec.APIKey != "sk-work" {
		t.Fatalf("the base does not ride the picked row: %+v", sec)
	}
	if _, ok := sec.Instances["work"]; ok {
		t.Fatal("the serving row must not be duplicated as a named instance")
	}
	if home, ok := sec.Instances["home"]; !ok || home.Host != "http://home:11434" {
		t.Fatalf("the other rows must ride the named set: %+v", sec.Instances)
	}
	// switching the pick moves the base, rows untouched
	cfg.Provider.Serving = "home"
	if sec := providerSection(cfg); sec.Host != "http://home:11434" || sec.Serving != "home" {
		t.Fatalf("the pick did not move the base: %+v", sec)
	}
}

func TestProviderServingMigration(t *testing.T) {
	// a legacy document (no serving key) keeps working: the default row serves
	legacy := writeTempConfig(t, `
provider:
  model_name: llama3
  instances:
    - name: default
      type: ollama
    - name: work
      type: openai
`)
	cfg, err := LoadConfig(legacy)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Provider.Serving != LegacyProviderInstance {
		t.Fatalf("legacy pick = %q, want %q (the default row keeps serving)", cfg.Provider.Serving, LegacyProviderInstance)
	}

	// a PRESENT empty pick is the operator's none and is never re-picked on load
	none := writeTempConfig(t, `
provider:
  model_name: llama3
  serving: ""
  instances:
    - name: default
      type: ollama
    - name: work
      type: openai
`)
	cfg, err = LoadConfig(none)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Provider.Serving != "" {
		t.Fatalf("an explicit none was re-picked as %q", cfg.Provider.Serving)
	}

	// rows with no default row and no pick: no serving provider, and the load holds
	nodefault := writeTempConfig(t, `
provider:
  model_name: llama3
  instances:
    - name: work
      type: openai
`)
	cfg, err = LoadConfig(nodefault)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Provider.Serving != "" {
		t.Fatalf("pick = %q, want none", cfg.Provider.Serving)
	}
}

func TestZeroRowProviderStackLoads(t *testing.T) {
	path := writeTempConfig(t, `
provider:
  model_name: llama3
  serving: ""
  instances: []
`)
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("a zero-row config must load: %v", err)
	}
	if len(cfg.Provider.Instances) != 0 {
		t.Fatalf("rows = %+v, want none", cfg.Provider.Instances)
	}
	if _, ok := cfg.servingInstance(); ok {
		t.Fatal("zero rows must leave no serving provider")
	}
	sec := providerSection(cfg)
	if sec.Serving != "" || len(sec.Instances) != 0 {
		t.Fatalf("provider section = %+v, want the empty stack", sec)
	}

	// a save writes the empty stack and the none pick; the reload must not resurrect a
	// default row or a pick
	if err := writeConfigFile(path, &cfg); err != nil {
		t.Fatalf("write: %v", err)
	}
	back, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if len(back.Provider.Instances) != 0 || back.Provider.Serving != "" {
		t.Fatalf("reloaded stack = %+v serving %q; want empty and none", back.Provider.Instances, back.Provider.Serving)
	}
}

func TestRemovedPickLeavesNoServingProvider(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Provider.ModelName = "m"
	cfg.Provider.Instances = []ProviderInstance{
		{Name: LegacyProviderInstance, Type: "ollama"},
		{Name: "work", Type: "openai", Host: "http://work:9000"},
	}
	cfg.Provider.Serving = "work"

	// the save drops the picked row (a plain delete)
	list := []any{map[string]any{"name": LegacyProviderInstance, "type": "ollama", "host": "", "api_key": ""}}
	if err := applySettingValues(&cfg, map[string]any{"provider.instances": list}); err != nil {
		t.Fatalf("removing the picked row was refused: %v", err)
	}
	if cfg.Provider.Serving != "" {
		t.Fatalf("the pick = %q, want none (never a fallback to another row)", cfg.Provider.Serving)
	}
	if _, ok := cfg.servingInstance(); ok {
		t.Fatal("a removed pick still resolves a serving row")
	}
	// the state LOADS (no write-side wall); the loud failure belongs to the run
	if err := cfg.Validate(); err != nil {
		t.Fatalf("a removed pick must load, not wall: %v", err)
	}
	if providerSection(cfg).Serving != "" {
		t.Fatal("the provider section picked a row the user did not")
	}

	// and it persists as explicit none: a reload never re-picks the surviving default row
	path := writeTempConfig(t, "provider:\n  model_name: m\n")
	if err := writeConfigFile(path, &cfg); err != nil {
		t.Fatalf("write: %v", err)
	}
	back, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if back.Provider.Serving != "" {
		t.Fatalf("reload re-picked %q after the pick was removed", back.Provider.Serving)
	}
}

func TestEnvOverrideMaterializesTheLegacyRowWhenUnpicked(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Provider.Instances = nil
	cfg.Provider.Serving = ""
	t.Setenv("OMEGA_HOST", "http://env-host:11434")
	applyEnv(&cfg)
	if cfg.Provider.Serving != LegacyProviderInstance {
		t.Fatalf("env override on an unpicked stack left no serving row (pick %q)", cfg.Provider.Serving)
	}
	inst, ok := cfg.Provider.instance(LegacyProviderInstance)
	if !ok || inst.Host != "http://env-host:11434" {
		t.Fatalf("env row = %+v, %v; want the legacy row carrying the override", inst, ok)
	}
}
