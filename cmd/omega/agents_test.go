package main

// agents_test.go: the agent layering + CLI

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/store"
	"github.com/EndoTheDev/omega/harness/terminal"
)

func agentLayerBase() Config {
	cfg := DefaultConfig()
	cfg.setServingInstance(ProviderInstance{Name: LegacyProviderInstance, Host: "http://localhost:11434"})
	cfg.Provider.ModelName = "glm-5.3"
	return cfg
}

// primaryOf is the primary provider row.
func primaryOf(cfg Config) ProviderInstance {
	inst, _ := cfg.servingInstance()
	return inst
}

// TestAgentLayerStorePinSurvives pins the delegate child's store pin. The agent layer's
// data isolation re-points a store that still reads as the home default at
// <home>/agents/<name>/data/ omega.db - correct for an agent's own sessions, fatal for
// a delegated child whose caller pre-created its session in the CALLER's store: `run
// --session <id>` answered "session not found" and every prod delegate child died at
// startup. An env-set OMEGA_DB_PATH is caller intent and survives the layer; with no
// pin, the agent's own store stands.
func TestAgentLayerStorePinSurvives(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	if err := agent.ScaffoldAgent(home, "coder", "probe duty"); err != nil {
		t.Fatal(err)
	}

	cfg := agentLayerBase()
	if err := resolveHomePaths(&cfg); err != nil {
		t.Fatal(err)
	}
	callerDB := cfg.Store.DBPath // the home store the caller opened
	t.Setenv("OMEGA_DB_PATH", callerDB)
	if err := ApplyAgentLayer(&cfg, home, "coder"); err != nil {
		t.Fatalf("apply layer: %v", err)
	}
	if cfg.Store.DBPath == callerDB {
		t.Fatalf("premise broken: the layer no longer re-points the home store (%q)", cfg.Store.DBPath)
	}
	applyDBPathEnvOverride(&cfg)
	if want := canonPath(callerDB); cfg.Store.DBPath != want {
		t.Fatalf("store pin after the agent layer = %q, want the caller's %q", cfg.Store.DBPath, want)
	}

	t.Setenv("OMEGA_DB_PATH", "")
	unpinned := agentLayerBase()
	if err := resolveHomePaths(&unpinned); err != nil {
		t.Fatal(err)
	}
	if err := ApplyAgentLayer(&unpinned, home, "coder"); err != nil {
		t.Fatalf("apply layer: %v", err)
	}
	applyDBPathEnvOverride(&unpinned)
	if want := canonPath(filepath.Join(agent.AgentDir(home, "coder"), "data", "omega.db")); unpinned.Store.DBPath != want {
		t.Fatalf("unpinned store = %q, want the agent's own %q", unpinned.Store.DBPath, want)
	}
}

func TestApplyAgentLayerOverridesModel(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	if err := agent.ScaffoldAgent(home, "scout", "probe duty"); err != nil {
		t.Fatal(err)
	}
	layer := "provider:\n  model_name: qwen3-coder\nsystem_prompt: \"You are scout.\"\n"
	if err := os.WriteFile(agent.AgentConfigPath(home, "scout"), []byte(layer), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := agentLayerBase()
	if err := ApplyAgentLayer(&cfg, home, "scout"); err != nil {
		t.Fatalf("apply layer: %v", err)
	}
	if cfg.Provider.ModelName != "qwen3-coder" {
		t.Errorf("model = %q, want the layer's qwen3-coder", cfg.Provider.ModelName)
	}
	if cfg.SystemPrompt != "You are scout." {
		t.Errorf("system_prompt = %q", cfg.SystemPrompt)
	}
	// the layer does not touch knobs it never set: the host provider's
	// type and host stand (a provider.instance reference is the only way
	// an agent redirects them, and a secret can never ride the layer).
	if host := primaryOf(cfg).Host; host != "http://localhost:11434" {
		t.Errorf("host clobbered: %q", host)
	}
}

// TestApplyModelEnvOverrideBeatsLayer pins the wake contract's model specificity: an
// explicit OMEGA_MODEL (a delegate fire's or cron fire's per-run model riding the env)
// wins over a persona layer's provider.model, which otherwise applies AFTER applyEnv
// and would silently clobber it.
func TestApplyModelEnvOverrideBeatsLayer(t *testing.T) {
	t.Setenv("OMEGA_MODEL", " glm-5.2 ")
	cfg := agentLayerBase()
	cfg.Provider.ModelName = "qwen3-coder" // what the layer just wrote
	applyModelEnvOverride(&cfg)
	if cfg.Provider.ModelName != "glm-5.2" {
		t.Errorf("explicit model = %q, want the OMEGA_MODEL glm-5.2 (trimmed)", cfg.Provider.ModelName)
	}

	t.Setenv("OMEGA_MODEL", "")
	cfg = agentLayerBase()
	cfg.Provider.ModelName = "qwen3-coder"
	applyModelEnvOverride(&cfg)
	if cfg.Provider.ModelName != "qwen3-coder" {
		t.Errorf("empty env must inherit, got %q", cfg.Provider.ModelName)
	}
}

func TestApplyAgentLayerScopesWritablePaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	if err := agent.ScaffoldAgent(home, "scout", ""); err != nil {
		t.Fatal(err)
	}
	cfg := agentLayerBase()
	cfg.Store.DBPath = filepath.ToSlash(filepath.Join(home, "data", "omega.db"))
	cfg.Memory.File = filepath.ToSlash(filepath.Join(home, "memory.md"))
	cfg.Memory.UserProfileFile = filepath.ToSlash(filepath.Join(home, "user.md"))
	cfg.Logging.File = filepath.ToSlash(filepath.Join(home, "omega.log"))
	cfg.Skills.Dir = filepath.ToSlash(filepath.Join(home, "skills"))
	if err := ApplyAgentLayer(&cfg, home, "scout"); err != nil {
		t.Fatalf("apply layer: %v", err)
	}
	dir := filepath.ToSlash(agent.AgentDir(home, "scout"))
	if cfg.Store.DBPath != filepath.ToSlash(filepath.Join(dir, "data", "omega.db")) {
		t.Errorf("store db = %q, want the agent's own data dir", cfg.Store.DBPath)
	}
	if cfg.Memory.File != filepath.ToSlash(filepath.Join(dir, "memory.md")) {
		t.Errorf("memory = %q, want agent-scoped", cfg.Memory.File)
	}
	if cfg.Memory.UserProfileFile != filepath.ToSlash(filepath.Join(dir, "user.md")) {
		t.Errorf("user profile = %q, want agent-scoped", cfg.Memory.UserProfileFile)
	}
	if cfg.Skills.Dir != filepath.ToSlash(filepath.Join(dir, "skills")) {
		t.Errorf("skills dir = %q, want agent-own", cfg.Skills.Dir)
	}
	if cfg.Skills.SharedDir != filepath.ToSlash(filepath.Join(home, "skills", "shared")) {
		t.Errorf("shared dir = %q, want home/skills/shared", cfg.Skills.SharedDir)
	}
	if cfg.Logging.File != filepath.ToSlash(filepath.Join(dir, "scout.log")) {
		t.Errorf("log = %q, want the agent's own <name>.log (ruling 1: no logs/ dir)", cfg.Logging.File)
	}
}

func TestApplyAgentLayerRespectsLayerPaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	if err := agent.ScaffoldAgent(home, "scout", ""); err != nil {
		t.Fatal(err)
	}
	layer := "memory:\n  file: custom-mem.md\nlogging:\n  file: custom.log\n"
	if err := os.WriteFile(agent.AgentConfigPath(home, "scout"), []byte(layer), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := agentLayerBase()
	if err := ApplyAgentLayer(&cfg, home, "scout"); err != nil {
		t.Fatal(err)
	}
	if cfg.Memory.File != "custom-mem.md" {
		t.Errorf("layer-set memory.file clobbered: %q", cfg.Memory.File)
	}
	if cfg.Logging.File != "custom.log" {
		t.Errorf("layer-set logging.file clobbered: %q", cfg.Logging.File)
	}
}

func TestApplyAgentLayerUnknownAgent(t *testing.T) {
	home := t.TempDir()
	if err := ApplyAgentLayer(&Config{}, home, "ghost"); err == nil {
		t.Errorf("unknown agent accepted")
	}
}

func TestCmdAgentsCreateAndList(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	if err := cmdAgents([]string{"create", "scout", "probe", "duty"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := os.Stat(agent.AgentConfigPath(home, "scout")); err != nil {
		t.Errorf("scaffold missing after create: %v", err)
	}
	// listing includes it.
	if err := printAgents(home); err != nil {
		t.Errorf("printAgents: %v", err)
	}
	if err := cmdAgents([]string{"frobnicate"}); err == nil {
		t.Errorf("frobnicate accepted")
	}
	// create is idempotent-hostile: second create is a conflict.
	if err := cmdAgents([]string{"create", "scout"}); err == nil {
		t.Errorf("duplicate create accepted")
	}
}

func TestResolveAgentName(t *testing.T) {
	t.Setenv("OMEGA_AGENT", "")
	if resolveAgentName() != "" {
		t.Errorf("empty env surfaced a name")
	}
	t.Setenv("OMEGA_AGENT", "scout")
	if resolveAgentName() != "scout" {
		t.Errorf("resolveAgentName lost the target")
	}
	t.Setenv("OMEGA_AGENT", " scout ")
	if resolveAgentName() != "scout" {
		t.Errorf("whitespace not trimmed")
	}
}

func TestResolveHomePathsMainPersonaAtRoot(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	cfg := DefaultConfig()
	if cfg.Memory.File != "memory.md" || cfg.Memory.UserProfileFile != "user.md" {
		t.Fatalf("precondition: defaults, got %q / %q", cfg.Memory.File, cfg.Memory.UserProfileFile)
	}
	if err := resolveHomePaths(&cfg); err != nil {
		t.Fatal(err)
	}
	wantMem := filepath.ToSlash(filepath.Join(home, "memory.md"))
	if cfg.Memory.File != wantMem {
		t.Errorf("memory.file = %q, want the home root (ruling 3)", cfg.Memory.File)
	}
	wantUser := filepath.ToSlash(filepath.Join(home, "user.md"))
	if cfg.Memory.UserProfileFile != wantUser {
		t.Errorf("user profile = %q, want the home root", cfg.Memory.UserProfileFile)
	}
}

func TestApplyAgentLayerMainLayersNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	cfg := agentLayerBase()
	cfg.Memory.File = filepath.Join(home, "memory.md")
	if err := ApplyAgentLayer(&cfg, home, agent.DefaultAgentName); err != nil {
		t.Fatalf("apply main layer: %v", err)
	}
	if cfg.Memory.File != filepath.Join(home, "memory.md") {
		t.Errorf("main persona file moved: %q (main = the home root, ruling 1)", cfg.Memory.File)
	}
	if cfg.agentName != "" {
		t.Errorf("main agent layer named the agent %q, want empty (main keeps its own opening line)", cfg.agentName)
	}
}

func TestHelpMentionsAgents(t *testing.T) {
	if !strings.Contains(helpText, "omega agents") {
		t.Errorf("help text lost the agents command")
	}
}

// testStrPtr is the one-line *string helper for the write-lane calls below.
func testStrPtr(s string) *string { return &s }

// TestAgentConfigLayerTier3bRoundTrip is the write lane's end-to-end witness. The reset
// half is the reason the lane grew a delete verb at all: the scope payload's overridden
// flag is STRUCTURAL (the file names the key), so "reset to main" must REMOVE the key,
// never write main's value down (which would leave a permanent phantom override, and
// for provider.api_key would persist the read mask as the agent's secret).
func TestAgentConfigLayerTier3bRoundTrip(t *testing.T) {
	// The agent package cannot import this package's mask constant
	// (layer law), so its mirror must be pinned equal here or the
	// refusal lane guards a different string than the read lane emits.
	if agent.MaskedSecretPlaceholder != maskedSecret {
		t.Fatalf("agent.MaskedSecretPlaceholder = %q, maskedSecret = %q - the mask mirror drifted",
			agent.MaskedSecretPlaceholder, maskedSecret)
	}

	home := scopeHome(t, scopeMainConfig, map[string]string{"alpha": scopeAlphaConfig})
	mainConfigPath := filepath.Join(home, "config", "config.yaml")

	turns := 42
	if err := agent.UpdateAgentConfigLayer(home, "alpha", agent.AgentConfigUpdates{MaxTurns: &turns}); err != nil {
		t.Fatalf("write max_turns: %v", err)
	}
	lay, err := agent.ReadAgentConfigLayer(home, "alpha")
	if err != nil {
		t.Fatalf("read layer: %v", err)
	}
	if lay.MaxTurns == nil || *lay.MaxTurns != 42 {
		t.Fatalf("layer max_turns = %v, want 42", lay.MaxTurns)
	}

	// The wake's own overlay: the layer's int lands on cfg, and the provider.instance.
	cfg, err := LoadConfig(mainConfigPath)
	if err != nil {
		t.Fatalf("load host config: %v", err)
	}
	cfg.MaxTurns = 11 // main's value, which the layer must win over
	if err := ApplyAgentLayer(&cfg, home, "alpha"); err != nil {
		t.Fatalf("apply layer: %v", err)
	}
	if cfg.MaxTurns != 42 {
		t.Fatalf("cfg.MaxTurns after the layer = %d, want 42 (the layer's int)", cfg.MaxTurns)
	}

	schema, err := settingsSchema(mainConfigPath)
	if err != nil {
		t.Fatalf("settingsSchema: %v", err)
	}
	alpha := scopeByName(t, schema, "alpha")
	if k := scopeKnob(t, alpha, "max_turns"); k.Value != 42 || !k.Overridden {
		t.Fatalf("alpha max_turns = %+v, want the written 42, overridden", k)
	}

	if err := agent.UpdateAgentConfigLayer(home, "alpha", agent.AgentConfigUpdates{
		Unset: []string{"system_prompt", "max_turns"},
	}); err != nil {
		t.Fatalf("unset: %v", err)
	}
	lay, err = agent.ReadAgentConfigLayer(home, "alpha")
	if err != nil {
		t.Fatalf("read layer after unset: %v", err)
	}
	if lay.MaxTurns != nil || lay.SystemPrompt.Set {
		t.Fatalf("after the reset the layer still overrides: %+v", lay)
	}

	cfg, err = LoadConfig(mainConfigPath)
	if err != nil {
		t.Fatalf("load host config: %v", err)
	}
	cfg.MaxTurns = 11
	cfg.SystemPrompt = "main prompt"
	if err := ApplyAgentLayer(&cfg, home, "alpha"); err != nil {
		t.Fatalf("apply layer after unset: %v", err)
	}
	if cfg.MaxTurns != 11 {
		t.Errorf("cfg.MaxTurns after the reset = %d, want main's 11", cfg.MaxTurns)
	}
	if cfg.SystemPrompt != "main prompt" {
		t.Errorf("cfg.SystemPrompt after the reset = %q, want main's", cfg.SystemPrompt)
	}

	// The scope payload says "inherited", not "overridden with main's value" - asserted
	// against the payload's OWN main knob, so the two surfaces cannot drift. system_prompt
	// has no main knob (the prompt is inspected, not edited): its inherited value is the
	// config key itself.
	schema, err = settingsSchema(mainConfigPath)
	if err != nil {
		t.Fatalf("settingsSchema after unset: %v", err)
	}
	alpha = scopeByName(t, schema, "alpha")
	if k := scopeKnob(t, alpha, "max_turns"); k.Overridden || k.Value != mainKnob(t, schema, "max_turns").Value {
		t.Errorf("alpha max_turns = %+v, want inherited main value + overridden=false", k)
	}
	if k := scopeKnob(t, alpha, "system_prompt"); k.Overridden || k.Value != "main prompt" {
		t.Errorf("alpha system_prompt = %+v, want the inherited config key + overridden=false", k)
	}
	if k := scopeKnob(t, alpha, "provider.instance"); !k.Overridden || k.Value != "work" {
		t.Errorf("provider.instance = %+v, want the untouched work override", k)
	}

	// a provider sub-key reset falls back for THAT knob only --
	if err := agent.UpdateAgentConfigLayer(home, "alpha", agent.AgentConfigUpdates{
		ModelName: testStrPtr("scout-model"),
	}); err != nil {
		t.Fatalf("set model_name: %v", err)
	}
	if err := agent.UpdateAgentConfigLayer(home, "alpha", agent.AgentConfigUpdates{
		Unset: []string{"provider.model_name"},
	}); err != nil {
		t.Fatalf("unset model_name: %v", err)
	}
	cfg, err = LoadConfig(mainConfigPath)
	if err != nil {
		t.Fatalf("load host config: %v", err)
	}
	cfg.Provider.ModelName = "main-model"
	if err := ApplyAgentLayer(&cfg, home, "alpha"); err != nil {
		t.Fatalf("apply layer after model_name reset: %v", err)
	}
	if cfg.Provider.ModelName != "main-model" {
		t.Errorf("model_name after the reset = %q, want main's main-model", cfg.Provider.ModelName)
	}
	if primary := primaryOf(cfg); primary.Type != "openai" || primary.Host != "http://work-host:9000" || primary.APIKey != "work-secret" {
		t.Errorf("provider after the model_name reset = %+v, want the resolved work instance", primary)
	}
	schema, err = settingsSchema(mainConfigPath)
	if err != nil {
		t.Fatalf("settingsSchema after model_name reset: %v", err)
	}
	alpha = scopeByName(t, schema, "alpha")
	if k := scopeKnob(t, alpha, "provider.model_name"); k.Overridden {
		t.Errorf("provider.model_name = %+v, want inherited after its reset", k)
	}
	if k := scopeKnob(t, alpha, "provider.instance"); !k.Overridden || k.Value != "work" {
		t.Errorf("provider.instance = %+v, want the untouched work override", k)
	}

	if err := agent.UpdateAgentConfigLayer(home, "alpha", agent.AgentConfigUpdates{
		APIKey: testStrPtr(maskedSecret),
	}); err == nil {
		t.Error("the write lane accepted the read mask as an api_key")
	}
	raw, err := os.ReadFile(agent.AgentConfigPath(home, "alpha"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), maskedSecret) {
		t.Errorf("the layer carries the read mask:\n%s", raw)
	}
}

// TestApplyAgentLayerDefinitionLaws pins the definition layer's runtime half.
func TestApplyAgentLayerDefinitionLaws(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	writeScopeFile(t, filepath.Join(home, "config", "config.yaml"), scopeMainConfig)
	if err := agent.ScaffoldAgent(home, "scout", "probe duty"); err != nil {
		t.Fatal(err)
	}
	for _, skill := range []string{"alpha", "beta"} {
		dir := filepath.Join(agent.AgentDir(home, "scout"), "skills", skill)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("# "+skill), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	layer := "provider:\n  instance: work\n  model_name: scout-model\ntoggles: [kanban]\nskills:\n  allow: [alpha]\n"
	if err := os.WriteFile(agent.AgentConfigPath(home, "scout"), []byte(layer), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(filepath.Join(home, "config", "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := ApplyAgentLayer(&cfg, home, "scout"); err != nil {
		t.Fatalf("apply layer: %v", err)
	}
	if primary := primaryOf(cfg); primary.Type != "openai" || primary.Host != "http://work-host:9000" || primary.APIKey != "work-secret" {
		t.Errorf("provider = %+v, want the resolved work instance", primary)
	}
	if cfg.Provider.ModelName != "scout-model" {
		t.Errorf("model = %q, want the layer's scout-model", cfg.Provider.ModelName)
	}
	if cfg.agentName != "scout" || strings.Join(cfg.agentToggles, ",") != "kanban" {
		t.Errorf("agent scope = %q toggles %v, want scout/[kanban]", cfg.agentName, cfg.agentToggles)
	}
	if strings.Join(cfg.agentSkillsAllow, ",") != "alpha" || !cfg.agentSkillsAllowSet {
		t.Errorf("skills allowlist = %v (set %v), want [alpha]", cfg.agentSkillsAllow, cfg.agentSkillsAllowSet)
	}

	// An empty allowlist means NO skills, never inherited.
	if err := os.WriteFile(agent.AgentConfigPath(home, "scout"), []byte("description: probe duty\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err = LoadConfig(filepath.Join(home, "config", "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := ApplyAgentLayer(&cfg, home, "scout"); err != nil {
		t.Fatalf("apply layer (no allowlist): %v", err)
	}
	if len(cfg.agentSkillsAllow) != 0 || !cfg.agentSkillsAllowSet {
		t.Errorf("allowlist = %v (set %v), want an explicit empty set (empty = NO skills)", cfg.agentSkillsAllow, cfg.agentSkillsAllowSet)
	}
	if len(cfg.agentToggles) != 0 {
		t.Errorf("agent toggles = %v, want none (always off)", cfg.agentToggles)
	}

	legacy := "provider:\n  type: openai\n  host: http://x\n  api_key: sk-old\n"
	if err := os.WriteFile(agent.AgentConfigPath(home, "scout"), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	err = ApplyAgentLayer(&Config{}, home, "scout")
	if err == nil {
		t.Fatal("a legacy secret in an agent file was accepted at wake")
	}
	for _, want := range []string{"secret-free", "provider.api_key"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal lost %q: %v", want, err)
		}
	}
}

// TestApplyAgentLayerModeAndSwitches pins the layer's mode and feature switches landing
// on the run config, the skills section reading the mode, and the wake refusing an
// invalid value.
func TestApplyAgentLayerModeAndSwitches(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	if err := agent.ScaffoldAgent(home, "scout", ""); err != nil {
		t.Fatal(err)
	}
	layer := "mode: one-tool\nswitches:\n  the board: false\n"
	if err := os.WriteFile(agent.AgentConfigPath(home, "scout"), []byte(layer), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := agentLayerBase()
	if err := ApplyAgentLayer(&cfg, home, "scout"); err != nil {
		t.Fatalf("apply layer: %v", err)
	}
	if cfg.Mode != agent.ModeOneTool {
		t.Errorf("cfg.Mode = %q, want one-tool", cfg.Mode)
	}
	if on, ok := cfg.agentSwitches["the board"]; !ok || on {
		t.Errorf("cfg.agentSwitches = %v, want the board off", cfg.agentSwitches)
	}
	if got := skillsSection(cfg).Mode; got != agent.ModeOneTool {
		t.Errorf("skills section mode = %q, want one-tool", got)
	}

	// A secondary agent without a mode never inherits a host mode: absent is normal.
	mainCfg := agentLayerBase()
	mainCfg.Mode = agent.ModeOneTool
	if err := agent.ScaffoldAgent(home, "plain", ""); err != nil {
		t.Fatal(err)
	}
	if err := ApplyAgentLayer(&mainCfg, home, "plain"); err != nil {
		t.Fatalf("apply layer plain: %v", err)
	}
	if mainCfg.Mode != "" || agent.ModeOrDefault(mainCfg.Mode) != agent.ModeNormal {
		t.Errorf("secondary agent absent mode = %q, want the normal default (not main's)", mainCfg.Mode)
	}

	bad := "mode: bogus\n"
	if err := os.WriteFile(agent.AgentConfigPath(home, "scout"), []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ApplyAgentLayer(&cfg, home, "scout"); err == nil {
		t.Error("invalid mode in the layer was accepted")
	}
	unknown := "switches:\n  no such feature: true\n"
	if err := os.WriteFile(agent.AgentConfigPath(home, "scout"), []byte(unknown), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ApplyAgentLayer(&cfg, home, "scout"); err == nil {
		t.Error("unknown feature in the switches block was accepted")
	}
}

// TestOneToolShellToolsMatchTheRegisteredNames pins agent.OneToolTools to the terminal
// capsule's registered shell tool names - the mode cut names no guessed tool.
func TestOneToolShellToolsMatchTheRegisteredNames(t *testing.T) {
	registered := make([]string, 0, len(agent.OneToolTools))
	for name := range terminal.NewShellProvider(nil, nil).Tools() {
		registered = append(registered, name)
	}
	sort.Strings(registered)
	want := append([]string(nil), agent.OneToolTools...)
	sort.Strings(want)
	if strings.Join(registered, ",") != strings.Join(want, ",") {
		t.Fatalf("registered shell tools = %v, want agent.OneToolTools %v", registered, want)
	}
}

// TestChatRecordsItsModeAtCreation pins the chat snapshot: a new chat records its
// agent's mode at creation, changing the agent's mode later leaves the chat's recorded
// mode unchanged, and a new chat takes the new mode.
func TestChatRecordsItsModeAtCreation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	if err := agent.ScaffoldAgent(home, "scout", ""); err != nil {
		t.Fatal(err)
	}
	if err := agent.UpdateAgentConfigLayer(home, "scout", agent.AgentConfigUpdates{Mode: strPtr(agent.ModeOneTool)}); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.SetHome(home)
	ctx := context.Background()
	if err := st.CreateAgentSession(ctx, "s-one", "", "", "scout"); err != nil {
		t.Fatal(err)
	}
	first, err := st.GetSession(ctx, "s-one")
	if err != nil {
		t.Fatal(err)
	}
	if first.Mode != agent.ModeOneTool {
		t.Fatalf("new chat mode = %q, want the agent's one-tool", first.Mode)
	}

	if err := agent.UpdateAgentConfigLayer(home, "scout", agent.AgentConfigUpdates{Mode: strPtr(agent.ModeNormal)}); err != nil {
		t.Fatal(err)
	}
	again, err := st.GetSession(ctx, "s-one")
	if err != nil {
		t.Fatal(err)
	}
	if again.Mode != agent.ModeOneTool {
		t.Errorf("existing chat mode after the agent flip = %q, want its recorded one-tool", again.Mode)
	}
	if err := st.CreateAgentSession(ctx, "s-two", "", "", "scout"); err != nil {
		t.Fatal(err)
	}
	second, err := st.GetSession(ctx, "s-two")
	if err != nil {
		t.Fatal(err)
	}
	if second.Mode != agent.ModeNormal {
		t.Errorf("new chat after the flip = %q, want the new normal mode", second.Mode)
	}
}

// modeCaptureLoop records the mode one run was offered.
type modeCaptureLoop struct{ mode string }

func (l *modeCaptureLoop) Run(_ context.Context, opts agent.LoopOptions) error {
	l.mode = opts.Mode
	opts.Events <- core.AgentStart{Type: "agent_start"}
	opts.Events <- core.AgentEnd{Type: "agent_end", FinishReason: "stop"}
	return nil
}

func strPtr(s string) *string { return &s }

// TestRunUsesTheChatRecordedMode pins the run side of the chat snapshot: a run against
// an existing session uses the mode the chat recorded at creation, never the agent's
// later mode.
func TestRunUsesTheChatRecordedMode(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	if err := agent.ScaffoldAgent(home, "scout", ""); err != nil {
		t.Fatal(err)
	}
	if err := agent.UpdateAgentConfigLayer(home, "scout", agent.AgentConfigUpdates{Mode: strPtr(agent.ModeOneTool)}); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.SetHome(home)
	ctx := context.Background()
	if err := st.CreateAgentSession(ctx, "s-one", "", "", "scout"); err != nil {
		t.Fatal(err)
	}
	if err := agent.UpdateAgentConfigLayer(home, "scout", agent.AgentConfigUpdates{Mode: strPtr(agent.ModeNormal)}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateAgentSession(ctx, "s-two", "", "", "scout"); err != nil {
		t.Fatal(err)
	}

	ag := agent.NewAgent(nil, nil, 0)
	loop := &modeCaptureLoop{}
	ag.SetLoopProvider(loop)
	ag.SetSessionStore(st)
	ag.SetMode(agent.ModeNormal)

	drain := func(runCtx context.Context) {
		for range ag.Run(runCtx, []core.Message{core.NewUser("hi")}, nil) {
		}
	}
	drain(agent.WithSessionID(ctx, "s-one"))
	if loop.mode != agent.ModeOneTool {
		t.Errorf("run on the old chat = mode %q, want its recorded one-tool", loop.mode)
	}
	drain(agent.WithSessionID(ctx, "s-two"))
	if loop.mode != agent.ModeNormal {
		t.Errorf("run on the new chat = mode %q, want its recorded normal", loop.mode)
	}
	drain(ctx)
	if loop.mode != agent.ModeNormal {
		t.Errorf("one-shot run = mode %q, want the agent's normal", loop.mode)
	}
}

// TestApplyAgentLayerActingMode pins the acting mode landing on the run config: an agent
// layer's acting_mode applies, an absent one means act (never main's setting), and an
// invalid value stops the wake loudly.
func TestApplyAgentLayerActingMode(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	if err := agent.ScaffoldAgent(home, "scout", ""); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(agent.AgentConfigPath(home, "scout"), []byte("acting_mode: dry-run\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := agentLayerBase()
	if err := ApplyAgentLayer(&cfg, home, "scout"); err != nil {
		t.Fatalf("apply layer: %v", err)
	}
	if cfg.ActingMode != agent.ActingDryRun {
		t.Errorf("cfg.ActingMode = %q, want dry-run", cfg.ActingMode)
	}
	if cfg.Mode != "" {
		t.Errorf("acting_mode changed cfg.Mode to %q, want empty", cfg.Mode)
	}

	// A secondary agent without an acting mode never inherits main's: absent is act.
	mainCfg := agentLayerBase()
	mainCfg.ActingMode = agent.ActingExplainOnly
	if err := agent.ScaffoldAgent(home, "plain", ""); err != nil {
		t.Fatal(err)
	}
	if err := ApplyAgentLayer(&mainCfg, home, "plain"); err != nil {
		t.Fatalf("apply layer plain: %v", err)
	}
	if mainCfg.ActingMode != "" || agent.ActingModeOrDefault(mainCfg.ActingMode) != agent.ActingAct {
		t.Errorf("secondary agent absent acting_mode = %q, want the act default (not main's)", mainCfg.ActingMode)
	}

	if err := os.WriteFile(agent.AgentConfigPath(home, "scout"), []byte("acting_mode: bogus\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ApplyAgentLayer(&cfg, home, "scout"); err == nil {
		t.Error("invalid acting_mode in the layer was accepted")
	}
}
