package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/compactor"
	"github.com/EndoTheDev/omega/harness/provider"
	"github.com/EndoTheDev/omega/harness/terminal"
	"github.com/EndoTheDev/omega/harness/trust/verdict"
	"github.com/EndoTheDev/omega/llm"
	"gopkg.in/yaml.v3"
)

// settingsKnobKeys lists every knob the schema exposes, as the single inventory.
func settingsKnobKeys(t *testing.T) map[string]bool {
	t.Helper()
	return map[string]bool{
		"provider.model_name":               true,
		"provider.vision_model":             true,
		"provider.title_model":              true,
		"provider.compaction_model":         true,
		"provider.summarizer_model":         true,
		"provider.skills_model":             true,
		"provider.approvals_model":          true,
		"provider.instances":                true,
		"provider.serving":                  true,
		"desktop.instances":                 true,
		"desktop.start_minimized":           true,
		"desktop.minimize_to_tray":          true,
		"desktop.close_to_tray":             true,
		"server.port":                       true,
		"server.bind":                       true,
		"server.run_timeout":                true,
		"server.cron_heartbeat_timeout":     true,
		"server.default_workspace":          true,
		"store.db_path":                     true,
		"shell":                             true,
		"updates.channel":                   true,
		"updates.auto_check":                true,
		"updates.auto_update":               true,
		"updates.managed":                   true,
		"sessions.retention_days":           true,
		"sessions.summarize_after_hours":    true,
		"compaction.enabled":                true,
		"compaction.threshold":              true,
		"compaction.context_window":         true,
		"compaction.keep_last":              true,
		"compaction.keep_first":             true,
		"compaction.reserve_tokens":         true,
		"compaction.max_tool_output":        true,
		"compaction.max_tool_result_tokens": true,
		"http_timeout":                      true,
		"max_turns":                         true,
		"skills.dir":                        true,
		"memory.enabled":                    true,
		"memory.user_profile_enabled":       true,
		"memory.char_limit":                 true,
		"memory.user_char_limit":            true,
		"memory.file":                       true,
		"memory.user_file":                  true,
		"logging.enabled":                   true,
		"logging.file":                      true,
		"trust.approval.mode":               true,
		"trust.approval.policy_file":        true,
		"trust.approval.policy_char_limit":  true,
		"trust.approval.monitor":            true,
		"trust.approval.judge_fail_closed":  true,
		"trust.levels_file":                 true,
		"trust.verdict.timeout_s":           true,
		"dispatch.model":                    true,
		"dispatch.max_workers":              true,
		"dispatch.max_turns":                true,
	}
}

// schemaKnobKeys flattens the schema groups into a path set.
func schemaKnobKeys(groups []core.SettingsGroup) map[string]bool {
	out := map[string]bool{}
	for _, g := range groups {
		for _, k := range g.Knobs {
			out[k.Key] = true
		}
	}
	return out
}

// TestModelKnobsTyped pins the typed model pickers' schema shape.
func TestModelKnobsTyped(t *testing.T) {
	cfg := DefaultConfig()
	for _, g := range settingGroups(&cfg) {
		for _, k := range g.Knobs {
			switch k.Key {
			case "provider.model_name":
				if k.Type != "model" {
					t.Errorf("%s type = %q, want model", k.Key, k.Type)
				}
				if k.Filter != "" {
					t.Errorf("%s filter = %q, want empty (full chat list)", k.Key, k.Filter)
				}
			case "provider.title_model":
				if k.Type != "model" {
					t.Errorf("%s type = %q, want model", k.Key, k.Type)
				}
				if k.Filter != "" {
					t.Errorf("%s filter = %q, want empty (full chat list)", k.Key, k.Filter)
				}
			case "provider.vision_model":
				if k.Type != "model" {
					t.Errorf("%s type = %q, want model", k.Key, k.Type)
				}
				if k.Filter != "vision" {
					t.Errorf("%s filter = %q, want vision", k.Key, k.Filter)
				}
			case "approvals.model", "skills.curator_model", "sessions.summarizer_model":
				t.Errorf("%s: the per-subsystem model knobs moved to provider settings (card t_fc0b2f2d); this case must die with the schema", k.Key)
			case "provider.compaction_model", "provider.summarizer_model", "provider.skills_model":
				if k.Type != "model" {
					t.Errorf("%s type = %q, want model", k.Key, k.Type)
				}
				if k.Filter != "" {
					t.Errorf("%s filter = %q, want empty (the full model list)", k.Key, k.Filter)
				}
				if !k.Slot {
					t.Errorf("%s is not marked slot = true (the instance selector)", k.Key)
				}
			case "provider.approvals_model":
				if k.Type != "model" {
					t.Errorf("%s type = %q, want model", k.Key, k.Type)
				}
				if k.Filter != "decision" {
					t.Errorf("%s filter = %q, want decision (the decision-family dropdown)", k.Key, k.Filter)
				}
				if !k.Slot {
					t.Errorf("%s is not marked slot = true (the instance selector)", k.Key)
				}
			default:
				if k.Type == "model" {
					t.Errorf("%s renders a model picker but is not a model slot", k.Key)
				}
			}
		}
	}
}

// TestModelKnobFilterValidValues fails a filter value the webui has no renderer.
func TestModelKnobFilterValidValues(t *testing.T) {
	valid := map[string]bool{"": true, "vision": true, "decision": true}
	cfg := DefaultConfig()
	for _, g := range settingGroups(&cfg) {
		for _, k := range g.Knobs {
			if k.Type == "model" && !valid[k.Filter] {
				t.Errorf("%s: unknown model filter %q", k.Key, k.Filter)
			}
		}
	}
}

// TestSettingGroupModules pins which settings group names a capsule: the pane greys the
// entry whose module is off, and the off state is the module's own switch. logging names
// no module - its logger sits in the always-on tier and has no switch.
func TestSettingGroupModules(t *testing.T) {
	cfg := DefaultConfig()
	want := map[string]string{
		"compaction": "compactor",
		"skills":     "skills",
		"memory":     "memory",
		"trust":      "trust",
	}
	for _, g := range settingGroups(&cfg) {
		if got := want[g.Key]; got != g.Module {
			t.Errorf("%s module = %q, want %q", g.Key, g.Module, got)
		}
	}
}

// TestKeepFirstIsASettingsRow pins the door for the kept start: the compaction group
// carries compaction.keep_first with the config default, and a saved value reaches the
// config field the compactor reads.
func TestKeepFirstIsASettingsRow(t *testing.T) {
	cfg := DefaultConfig()
	var row *core.SettingsKnob
	for _, g := range settingGroups(&cfg) {
		if g.Key != "compaction" {
			continue
		}
		for _, k := range g.Knobs {
			if k.Key == "compaction.keep_first" {
				row = &k
			}
		}
	}
	if row == nil {
		t.Fatal("the compaction group carries no compaction.keep_first row")
	}
	if row.Default != cfg.Compaction.KeepFirst {
		t.Errorf("row default = %v, want the config default %d", row.Default, cfg.Compaction.KeepFirst)
	}
	saved := DefaultConfig()
	if err := applySettingValues(&saved, map[string]any{"compaction.keep_first": float64(0)}); err != nil {
		t.Fatalf("save keep_first 0: %v", err)
	}
	if saved.Compaction.KeepFirst != 0 {
		t.Errorf("saved keep_first = %d, want 0", saved.Compaction.KeepFirst)
	}
}

func TestSettingGroupsCoverEveryConfigKnob(t *testing.T) {
	cfg := DefaultConfig()
	got := schemaKnobKeys(settingGroups(&cfg))
	want := settingsKnobKeys(t)
	for key := range want {
		if !got[key] {
			t.Errorf("no knob for config key %q", key)
		}
	}
	for key := range got {
		if !want[key] {
			t.Errorf("schema knob %q has no Config field behind it (invented key?)", key)
		}
	}
}

// TestEveryRowOfTheFourOmegaGroupsHasPlainNameHelpAndDefault pins the short page's rows
// (the pages of the four omega groups): each carries a plain name, one line of help and
// a default. runtime.max_turns is the agent's own value, filtered from the page.
func TestEveryRowOfTheFourOmegaGroupsHasPlainNameHelpAndDefault(t *testing.T) {
	cfg := DefaultConfig()
	pageGroups := map[string]bool{
		"updates": true, "store": true, "sessions": true, "trust": true,
		"server": true, "shell": true, "logging": true, "runtime": true, "desktop": true,
	}
	seen := map[string]bool{}
	for _, g := range settingGroups(&cfg) {
		if !pageGroups[g.Key] {
			continue
		}
		for _, k := range g.Knobs {
			if k.Key == "max_turns" {
				continue
			}
			seen[k.Key] = true
			name := strings.TrimSpace(k.Label)
			if name == "" {
				t.Errorf("%s: no plain name", k.Key)
			}
			if name == k.Key || strings.Contains(name, "_") {
				t.Errorf("%s: name %q reads like a technical key", k.Key, name)
			}
			help := strings.TrimSpace(k.Help)
			if help == "" {
				t.Errorf("%s: no line of help", k.Key)
			}
			if !strings.HasSuffix(help, ".") || strings.Contains(help, ". ") {
				t.Errorf("%s: help %q is not one sentence", k.Key, help)
			}
			if k.Default == nil {
				t.Errorf("%s: no default on the wire", k.Key)
			}
		}
	}
	if len(seen) != 30 {
		t.Errorf("rows of the four omega groups = %d, want 30 (4 updates + 3 data + 6 safety + 17 system)", len(seen))
	}
}

// writeTestConfig lands a minimal valid config.yaml in a temp dir.
func writeTestConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

const testConfigYAML = "provider:\n  model_name: test-model\n"

func TestApplySettingValuesTyped(t *testing.T) {
	cfg := DefaultConfig()
	err := applySettingValues(&cfg, map[string]any{
		"provider.instances": []any{
			map[string]any{
				"name":    " default ",
				"type":    " OpenAI ",
				"host":    "  http://localhost:11434  ",
				"api_key": "",
			},
		},
		"provider.compaction_model": "big:big-model",
		"provider.summarizer_model": "small-model",
		"provider.skills_model":     "small-model",
		"provider.approvals_model":  "big:big-model",
		"server.port":               float64(9000),
		"compaction.enabled":        false,
		"compaction.threshold":      0.75,
		"http_timeout":              float64(120),
		"logging.file":              "x.log",
		"server.default_workspace":  t.TempDir(),
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(cfg.Provider.Instances) != 1 {
		t.Fatalf("instances: got %d rows, want 1", len(cfg.Provider.Instances))
	}
	inst, ok := cfg.Provider.instance(LegacyProviderInstance)
	if !ok {
		t.Fatalf("the primary row %q is missing", LegacyProviderInstance)
	}
	if inst.Type != "openai" {
		t.Errorf("type not trimmed and lowercased: %q", inst.Type)
	}
	if inst.Host != "http://localhost:11434" {
		t.Errorf("host not trimmed: %q", inst.Host)
	}
	if cfg.CompactionModel != "big:big-model" || cfg.SummarizerModel != "small-model" ||
		cfg.SkillsModel != "small-model" || cfg.ApprovalsModel != "big:big-model" {
		t.Errorf("per-subsystem model slots not applied: %q %q %q %q",
			cfg.CompactionModel, cfg.SummarizerModel, cfg.SkillsModel, cfg.ApprovalsModel)
	}
	if cfg.Server.Port != 9000 {
		t.Errorf("port: %d", cfg.Server.Port)
	}
	if cfg.Compaction.Enabled {
		t.Error("compaction.enabled stay true")
	}
	if cfg.Compaction.Threshold != 0.75 {
		t.Errorf("threshold: %v", cfg.Compaction.Threshold)
	}
	if cfg.HTTPTimeout != 120 {
		t.Errorf("http_timeout: %d", cfg.HTTPTimeout)
	}
	if cfg.Logging.File != "x.log" {
		t.Errorf("logging.file: %q", cfg.Logging.File)
	}
	if cfg.Server.DefaultWorkspace == "" {
		t.Error("default_workspace not applied from an existing absolute dir")
	}
	err = applySettingValues(&cfg, map[string]any{"server.default_workspace": ""})
	if err != nil {
		t.Fatalf("apply clear: %v", err)
	}
	if cfg.Server.DefaultWorkspace != "" {
		t.Errorf("default_workspace empty clear: got %q", cfg.Server.DefaultWorkspace)
	}
}

func TestApplySettingValuesErrors(t *testing.T) {
	cases := []struct {
		name   string
		values map[string]any
		want   string
	}{
		{"unknown key", map[string]any{"nope.nope": 1}, "unknown setting"},
		{"int as float fraction", map[string]any{"server.port": 9000.5}, "whole number"},
		{"int as non-numeric", map[string]any{"server.port": "big"}, "whole number"},
		{"int out of range", map[string]any{"server.port": float64(0)}, "out of range"},
		{"port above uint16", map[string]any{"server.port": float64(70000)}, "out of range"},
		{"float out of range", map[string]any{"compaction.threshold": float64(2)}, "out of range"},
		{"bool as string", map[string]any{"compaction.enabled": "yes"}, "true or false"},
		{"string where number", map[string]any{"http_timeout": "120s"}, "whole number"},
		{"default workspace relative", map[string]any{"server.default_workspace": "rel/path"}, "must be an absolute path"},
		{"default workspace missing", map[string]any{"server.default_workspace": "/omega-definitely-not-here"}, "no such file or directory"},
		// gated knobs: the hot-PUT path never writes these, and the error names config.yaml.
		{"api_key write", map[string]any{"provider.api_key": "sk-x"}, "config.yaml"},
		{"bind write", map[string]any{"server.bind": "0.0.0.0"}, "config.yaml"},
		{"masked echo write", map[string]any{"provider.api_key": maskedSecret}, "config.yaml"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := DefaultConfig()
			err := applySettingValues(&cfg, tc.values)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestSaveSettingsPersistsAndReturnsRefreshedSchema(t *testing.T) {
	path := writeTestConfig(t, testConfigYAML)
	pctx := &agent.Context{}
	pctx.ApplyOffer("compactor", "test", &compactor.Compactor{})

	payload, err := saveSettings(path, pctx, nil, nil, nil, nil, map[string]any{
		"compaction.enabled":  false,
		"provider.model_name": "new-model",
	})
	if err != nil {
		t.Fatalf("save: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved Config
	if err := yaml.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Compaction.Enabled {
		t.Error("compaction.enabled not persisted to disk")
	}
	if saved.Provider.ModelName != "new-model" {
		t.Errorf("model_name not persisted: %q", saved.Provider.ModelName)
	}

	if payload == nil || len(payload.Groups) == 0 {
		t.Fatalf("refreshed payload missing groups: %v", payload)
	}
	groups := payload.Groups
	if got := schemaKnobKeys(groups); len(got) != len(settingsKnobKeys(t)) {
		t.Errorf("refreshed schema knob count %d != inventory %d", len(got), len(settingsKnobKeys(t)))
	}
	for _, g := range groups {
		for _, k := range g.Knobs {
			if k.Key == "compaction.enabled" && k.Value != false {
				t.Errorf("compaction.enabled knob value %v, want false", k.Value)
			}
		}
	}
}

func TestSaveSettingsRejectsInvalidValuesWithoutWriting(t *testing.T) {
	path := writeTestConfig(t, testConfigYAML)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := saveSettings(path, nil, nil, nil, nil, nil, map[string]any{
		"server.port": float64(0),
	}); err == nil {
		t.Fatal("expected validation error for port 0")
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !after.ModTime().Equal(before.ModTime()) {
		t.Error("config file was rewritten despite validation failure")
	}
}

func TestWriteConfigFileAtomicNoStrayTemp(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	cfg := DefaultConfig()
	cfg.Provider.ModelName = "m"
	if err := writeConfigFile(path, &cfg); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "config.yaml" {
		for _, e := range entries {
			t.Logf("leftover: %s", e.Name())
		}
		t.Fatalf("temp file survived the atomic write: %d entries", len(entries))
	}
}

// TestSchemaMasksAPIKey: the providers list rides masked - the plain text never.
func TestSchemaMasksAPIKey(t *testing.T) {
	keyOf := func(p *core.SettingsSchema, name string) string {
		for _, g := range p.Groups {
			for _, k := range g.Knobs {
				if k.Key != "provider.instances" {
					continue
				}
				list, _ := k.Value.([]map[string]any)
				for _, row := range list {
					if row["name"] == name {
						got, _ := row["api_key"].(string)
						return got
					}
				}
			}
		}
		t.Errorf("no %q row in the provider.instances knob", name)
		return ""
	}
	path := writeTestConfig(t, testConfigYAML+"  api_key: sk-hunter2\n")
	payload, err := settingsSchema(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := keyOf(payload, LegacyProviderInstance); got != maskedSecret {
		t.Errorf("GET schema api_key %q, want masked", got)
	}
	refreshed, err := saveSettings(path, nil, nil, nil, nil, nil, map[string]any{
		"compaction.keep_last": float64(4),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := keyOf(refreshed, LegacyProviderInstance); got != maskedSecret {
		t.Errorf("save-refresh api_key %q, want masked", got)
	}
	path = writeTestConfig(t, testConfigYAML)
	payload, err = settingsSchema(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := keyOf(payload, LegacyProviderInstance); got != "" {
		t.Errorf("api_key without a stored key %q, want empty", got)
	}
}

func TestHotApplyFlowsToCompactorAndHTTPClient(t *testing.T) {
	comp := &compactor.Compactor{}
	pushed := ""
	channelPushed := ""
	terminalPushed := ""
	agentPrompt := ""
	agentTurns := 0
	setFilesWorkspace := func(ws string) { pushed = ws }
	setChannelWorkspace := func(ws string) { channelPushed = ws }
	setTerminalWorkspace := func(ws string) { terminalPushed = ws }
	setAgentConfig := func(prompt string, maxTurns int) { agentPrompt, agentTurns = prompt, maxTurns }
	pctx := &agent.Context{}
	pctx.ApplyOffer("compactor", "test", comp)
	cfg := DefaultConfig()
	cfg.HTTPTimeout = 42
	cfg.Compaction.Enabled = false
	cfg.Compaction.KeepLast = 7
	cfg.Server.DefaultWorkspace = "/tmp/lane"
	cfg.MaxTurns = 33
	hotApply(cfg, "", pctx, setFilesWorkspace, setChannelWorkspace, setTerminalWorkspace, setAgentConfig)

	if got := llm.HTTPClient().Timeout; got != 42*time.Second {
		t.Errorf("http client timeout %v, want 42s", got)
	}
	if pushed != "/tmp/lane" {
		t.Errorf("SetDefaultWorkspace hook: files knob received %q, want /tmp/lane (the hot-apply must push to the knob hook)", pushed)
	}
	if channelPushed != "/tmp/lane" {
		t.Errorf("SetDefaultWorkspace hook: channel knob received %q, want /tmp/lane (the hot-apply must push to the knob hook)", channelPushed)
	}
	if terminalPushed != "/tmp/lane" {
		t.Errorf("SetDefaultWorkspace hook: terminal knob received %q, want /tmp/lane (the hot-apply must push to the knob hook)", terminalPushed)
	}
	if agentPrompt != "" || agentTurns != 33 {
		t.Errorf("SetAgentConfig hook: prompt %q turns %d, want \"\"/33 (the runtime knobs must ride the hook live)", agentPrompt, agentTurns)
	}
	msgs := []core.Message{core.User{Content: "hello"}, core.Assistant{Content: "hi there"}}
	out, err := comp.Compact(context.Background(), msgs)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != len(msgs) {
		t.Errorf("disabled compaction changed the message count")
	}

	pushes := 0
	countingHook := func(string) { pushes++ }
	hotApply(cfg, cfg.Server.DefaultWorkspace, pctx, countingHook, countingHook, countingHook, setAgentConfig)
	if pushes != 0 {
		t.Errorf("unchanged workspace re-pushed %d times, want 0", pushes)
	}
	hotApply(cfg, "/elsewhere", pctx, countingHook, countingHook, countingHook, setAgentConfig)
	if pushes != 3 {
		t.Errorf("changed workspace pushed %d times, want 3 (files + channel + terminal hooks)", pushes)
	}

	// nil hook (no files capsule mounted) and nil context must not panic
	hotApply(cfg, "", pctx, nil, nil, nil, nil)
	hotApply(cfg, "", nil, setFilesWorkspace, nil, nil, nil)
	hotApply(cfg, "", nil, nil, nil, nil, setAgentConfig)
	hotApply(cfg, "", nil, nil, nil, nil, nil)
}

func TestOmegaSettingsImplementsSeam(t *testing.T) {
	path := writeTestConfig(t, testConfigYAML)
	s := &omegaSettings{path: path, pctx: nil}
	payload, err := s.Schema()
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	if payload == nil || len(payload.Groups) == 0 {
		t.Fatalf("schema missing groups")
	}
	if _, err := s.Save(map[string]any{"compaction.keep_last": float64(4)}); err != nil {
		t.Fatalf("save: %v", err)
	}
}

// the merged provider.instances knob - apply law.
func TestApplyProviderInstancesKnob(t *testing.T) {
	inst := func(name, typ string) map[string]any {
		return map[string]any{"name": name, "type": typ, "host": "", "api_key": ""}
	}
	masked := func(name string) map[string]any {
		m := inst(name, "openai")
		m["api_key"] = maskedSecret
		return m
	}
	add := func(cfg *Config, rows ...map[string]any) error {
		list := make([]any, len(rows))
		for i, r := range rows {
			list[i] = r
		}
		return applySettingValues(cfg, map[string]any{"provider.instances": list})
	}
	// newCfg starts from the defaults with a hostless primary row, the shape the pane.
	newCfg := func() Config {
		cfg := DefaultConfig()
		cfg.Provider.ModelName = "m"
		cfg.Provider.setInstance(ProviderInstance{Name: LegacyProviderInstance, Type: "ollama"})
		return cfg
	}

	cfg := newCfg()
	if err := add(&cfg, inst("default", "ollama"), inst("backup", "openai")); err != nil {
		t.Fatalf("add: %v", err)
	}
	if len(cfg.Provider.Instances) != 2 {
		t.Fatalf("instances not applied: %+v", cfg.Provider.Instances)
	}
	backup, ok := cfg.Provider.instance("backup")
	if !ok || backup.APIKey != "" || backup.Type != "openai" {
		t.Fatalf("the added row did not land: %+v", backup)
	}
	// the submitted order is the stored order - nothing reshuffles the operator's stack
	if first := cfg.Provider.Instances[0]; first.Name != LegacyProviderInstance {
		t.Fatalf("rows are not in submitted order: %+v", cfg.Provider.Instances)
	}

	// EVERY row is free, the serving one included: a rename is an ordinary edit, and the
	// pick clears because the row it named is gone - no fallback to another row.
	cfg = newCfg() // Serving: "default", rows [default]
	if err := add(&cfg, inst("prod", "ollama")); err != nil {
		t.Fatalf("renaming the serving row was refused: %v", err)
	}
	if _, ok := cfg.Provider.instance("prod"); !ok {
		t.Fatalf("the renamed row did not land: %+v", cfg.Provider.Instances)
	}
	if cfg.Provider.Serving != "" {
		t.Fatalf("the pick followed a removed name: %q (want none)", cfg.Provider.Serving)
	}
	// zero rows is a legal save: no rows, no serving provider, no write-side wall
	cfg = newCfg()
	if err := add(&cfg); err != nil {
		t.Fatalf("an empty stack was refused: %v", err)
	}
	if len(cfg.Provider.Instances) != 0 || cfg.Provider.Serving != "" {
		t.Fatalf("empty stack landed as %+v serving %q", cfg.Provider.Instances, cfg.Provider.Serving)
	}

	// a model_name row is a loud refusal, never silently dropped
	cfg = newCfg()
	if err := add(&cfg, map[string]any{"name": "default", "type": "ollama", "model_name": "gpt-4o", "host": "", "api_key": ""}); err == nil || !strings.Contains(err.Error(), "no longer settable") {
		t.Fatalf("expected the model_name refusal, got %v", err)
	}

	// save-side validation: a bad type lands in the row and cfg.Validate.
	cfg = newCfg()
	if err := add(&cfg, inst("default", "azure")); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "not recognized") {
		t.Fatal("expected Validate to refuse the unknown type, got", err)
	}

	// duplicate names fail before anything else
	cfg = newCfg()
	if err := add(&cfg, inst("default", "ollama"), inst("default", "ollama")); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatal("expected duplicated name in the list to fail, got", err)
	}

	// masked round trip: "****" on a NEW row has no stored secret behind it, so the save.
	cfg = newCfg()
	if err := add(&cfg, inst("default", "ollama"), masked("backup")); err == nil || !strings.Contains(err.Error(), "masked") {
		t.Fatal("expected masked key on a NEW instance to refuse, got", err)
	}
	cfg = newCfg()
	cfg.Provider.setInstance(ProviderInstance{Name: "backup", Type: "openai", APIKey: "sk-kept"})
	if err := add(&cfg, inst("default", "ollama"), masked("backup")); err != nil {
		t.Fatalf("masked round trip refused: %v", err)
	}
	backup, _ = cfg.Provider.instance("backup")
	if backup.APIKey != "sk-kept" {
		t.Fatalf("masked round trip wiped the secret: %q", backup.APIKey)
	}
}

// TestSchemaProviderInstancesKnob: the merge folds every older provider shape.
func TestSchemaProviderInstancesKnob(t *testing.T) {
	path := writeTestConfig(t, testConfigYAML+`
  host: http://localhost:11434
providers:
  zeta:
    type: anthropic
    api_key: sk-z
  alpha:
    type: openai
`)
	payload, err := settingsSchema(path)
	if err != nil {
		t.Fatal(err)
	}
	var knob *core.SettingsKnob
	for _, g := range payload.Groups {
		for i, k := range g.Knobs {
			if k.Key == "provider.instances" {
				knob = &g.Knobs[i]
			}
		}
	}
	if knob == nil {
		t.Fatal("no provider.instances knob in schema")
	}
	list, ok := knob.Value.([]map[string]any)
	if !ok || len(list) != 3 {
		t.Fatalf("instances knob value: %v", knob.Value)
	}
	if list[0]["name"] != LegacyProviderInstance || list[1]["name"] != "alpha" || list[2]["name"] != "zeta" {
		t.Fatalf("rows not primary-first then name order: %v", list)
	}
	if list[0]["host"] != "http://localhost:11434" {
		t.Fatalf("the flat trio did not become the primary row: %v", list[0])
	}
	if list[2]["api_key"] != maskedSecret {
		t.Fatalf("instance key not masked: %v", list[2])
	}
	if list[0]["api_key"] != "" || list[1]["api_key"] != "" {
		t.Fatalf("a missing key must stay empty: %v %v", list[0], list[1])
	}
	for _, row := range list {
		if _, has := row["model_name"]; has {
			t.Fatalf("rows must carry no model column: %v", row)
		}
	}
}

// A row's host and api_key are the pane's to write: the host is free text
// (no scheme forced, no URL shape required) and the key is write-only (the
// wire carries only the mask - an empty cell or the mask keeps the stored
// secret, a plain value overwrites it).
func TestApplyProviderInstancesFreeFields(t *testing.T) {
	row := func(name, host, key string) map[string]any {
		return map[string]any{"name": name, "type": "openai", "host": host, "api_key": key}
	}
	const sharedHost = "http://10.0.0.9:8080"
	stored := func() *Config {
		cfg := DefaultConfig()
		cfg.Provider.Instances = []ProviderInstance{
			{Name: LegacyProviderInstance, Type: "openai", Host: "", APIKey: "sk-default"},
			{Name: "alpha", Type: "openai", Host: sharedHost, APIKey: "sk-alpha"},
			{Name: "beta", Type: "openai", Host: sharedHost, APIKey: "sk-beta"},
		}
		return &cfg
	}
	primary := row(LegacyProviderInstance, "", maskedSecret)
	dkey := func(cfg *Config, name string) string {
		inst, _ := cfg.Provider.instance(name)
		return inst.APIKey
	}
	apply := func(t *testing.T, cfg *Config, rows ...map[string]any) error {
		t.Helper()
		list := make([]any, len(rows))
		for i, r := range rows {
			list[i] = r
		}
		return applySettingValues(cfg, map[string]any{"provider.instances": list})
	}

	// the host is verbatim: any scheme, any shape, or none at all
	for _, host := range []string{
		"http://evil:9999",
		"10.1.2.3:9000/v1",
		"not a url at all",
		"tcp://weird/../path#frag",
		":",
	} {
		cfg := stored()
		if err := apply(t, cfg, primary, row("alpha", host, maskedSecret), row("beta", sharedHost, maskedSecret)); err != nil {
			t.Fatalf("host %q refused: %v", host, err)
		}
		if inst, _ := cfg.Provider.instance("alpha"); inst.Host != host {
			t.Fatalf("host %q did not land verbatim: %q", host, inst.Host)
		}
		if dkey(cfg, "alpha") != "sk-alpha" {
			t.Fatalf("host edit wiped the masked secret: %q", dkey(cfg, "alpha"))
		}
	}
	// a NEW row carries its own host, whatever it is
	cfg := stored()
	if err := apply(t, cfg, primary, row("alpha", sharedHost, maskedSecret), row("beta", sharedHost, maskedSecret), row("plant", "localhost:11434", "")); err != nil {
		t.Fatalf("new row with a free-text host refused: %v", err)
	}
	if inst, _ := cfg.Provider.instance("plant"); inst.Host != "localhost:11434" {
		t.Fatalf("the new row's host did not land: %q", inst.Host)
	}

	// write-only: the mask keeps, an EMPTY cell keeps, a plain value overwrites
	cfg = stored()
	if err := apply(t, cfg, primary, row("alpha", sharedHost, ""), row("beta", sharedHost, maskedSecret)); err != nil {
		t.Fatalf("empty key cell refused: %v", err)
	}
	if got := dkey(cfg, "alpha"); got != "sk-alpha" {
		t.Fatalf("an empty cell wiped the stored secret: %q", got)
	}
	cfg = stored()
	if err := apply(t, cfg, primary, row("alpha", sharedHost, "sk-fresh"), row("beta", sharedHost, maskedSecret)); err != nil {
		t.Fatalf("plain key overwrite refused: %v", err)
	}
	if got := dkey(cfg, "alpha"); got != "sk-fresh" {
		t.Fatalf("a plain key did not overwrite the secret: %q", got)
	}
	cfg = stored()
	if err := apply(t, cfg, primary, row("alpha", sharedHost, "sk-fresh"), row("beta", sharedHost, "sk-beta-2")); err != nil {
		t.Fatalf("two-row overwrite refused: %v", err)
	}
	if dkey(cfg, "alpha") != "sk-fresh" || dkey(cfg, "beta") != "sk-beta-2" {
		t.Fatalf("row overwrites did not land: %q %q", dkey(cfg, "alpha"), dkey(cfg, "beta"))
	}

	// a rename (new name, same masked cell) inherits the ONE dropped row's key
	cfg = stored()
	if err := apply(t, cfg,
		primary,                                 // keep the served provider
		row("alpha", sharedHost, maskedSecret),  // keep
		row("beta-r", sharedHost, maskedSecret), // rename, key inherits
		row("gamma", "", ""),                    // keyless hostless row adds
	); err != nil {
		t.Fatalf("name-level edit refused: %v", err)
	}
	if dkey(cfg, LegacyProviderInstance) != "sk-default" {
		t.Fatalf("masked round trip wiped the primary secret: %q", dkey(cfg, LegacyProviderInstance))
	}
	if dkey(cfg, "alpha") != "sk-alpha" {
		t.Fatalf("masked round trip wiped the secret: %q", dkey(cfg, "alpha"))
	}
	if dkey(cfg, "beta-r") != "sk-beta" {
		t.Fatalf("rename did not inherit the dropped row's key: %q", dkey(cfg, "beta-r"))
	}
	if _, has := cfg.Provider.instance("beta"); has {
		t.Fatal("old name beta should be gone after its rename")
	}
	if _, has := cfg.Provider.instance("gamma"); !has {
		t.Fatal("keyless hostless row was not added")
	}

	// a mask on a brand-new name with nothing dropped has no secret to keep
	cfg = stored()
	if err := apply(t, cfg, primary, row("alpha", sharedHost, maskedSecret), row("beta", sharedHost, maskedSecret), row("plant", "", maskedSecret)); err == nil || !strings.Contains(err.Error(), "masked") {
		t.Fatalf("expected the no-secret-to-inherit refusal, got %v", err)
	}
	// ...and two dropped keyed rows make the source ambiguous
	cfg = stored()
	if err := apply(t, cfg, primary, row("alpha-r", sharedHost, maskedSecret), row("beta-r", sharedHost, maskedSecret), row("gamma-r", sharedHost, maskedSecret)); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("expected the ambiguous-inheritance refusal, got %v", err)
	}
	// a failed apply never mutates the stored rows
	if inst, _ := cfg.Provider.instance("alpha"); inst.APIKey != "sk-alpha" || inst.Host != sharedHost {
		t.Fatalf("failed apply mutated the stored row: %+v", inst)
	}
}

// TestProviderKeyIsWriteOnly pins the two halves of the mask protocol together: the
// schema never carries the plain key back (the pane can only render the set-state), and
// an empty edit changes nothing (the server's keep path).
func TestProviderKeyIsWriteOnly(t *testing.T) {
	path := writeTestConfig(t, testConfigYAML+`
  instances:
    - name: default
      type: openai
      api_key: sk-stored
`)
	payload, err := settingsSchema(path)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(raw), "sk-stored") {
		t.Fatalf("the settings payload carries the plain key:\n%s", raw)
	}
	var knob *core.SettingsKnob
	for _, g := range payload.Groups {
		for i, k := range g.Knobs {
			if k.Key == "provider.instances" {
				knob = &g.Knobs[i]
			}
		}
	}
	if knob == nil {
		t.Fatal("no provider.instances knob in schema")
	}
	rows, ok := knob.Value.([]map[string]any)
	if !ok || len(rows) != 1 {
		t.Fatalf("instances knob value: %v", knob.Value)
	}
	if rows[0]["api_key"] != maskedSecret {
		t.Fatalf("a saved key must render as the mask, got %v", rows[0]["api_key"])
	}

	// an empty cell (what the pane submits when the operator touches nothing) keeps it
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	list := []any{map[string]any{"name": LegacyProviderInstance, "type": "openai", "host": "", "api_key": ""}}
	if err := applySettingValues(&cfg, map[string]any{"provider.instances": list}); err != nil {
		t.Fatalf("empty-key save refused: %v", err)
	}
	inst, _ := cfg.Provider.instance(LegacyProviderInstance)
	if inst.APIKey != "sk-stored" {
		t.Fatalf("an empty edit changed the stored key: %q", inst.APIKey)
	}
	// ...and a typed value replaces it
	list = []any{map[string]any{"name": LegacyProviderInstance, "type": "openai", "host": "", "api_key": "sk-fresh"}}
	if err := applySettingValues(&cfg, map[string]any{"provider.instances": list}); err != nil {
		t.Fatalf("plain-key save refused: %v", err)
	}
	if inst, _ = cfg.Provider.instance(LegacyProviderInstance); inst.APIKey != "sk-fresh" {
		t.Fatalf("a typed key did not overwrite the stored one: %q", inst.APIKey)
	}
}

// TestAuxModelDefaultOptionSet pins WHICH knobs offer the auxiliary "default.
// Exact set equality: a new model knob has to be a deliberate decision, never a silent
// inheritance.
func TestAuxModelDefaultOptionSet(t *testing.T) {
	cfg := DefaultConfig()
	want := []string{
		"provider.vision_model",
		"provider.title_model",
		"provider.compaction_model",
		"provider.summarizer_model",
		"provider.skills_model",
	}
	flagged := map[string]bool{}
	seen := map[string]bool{}
	for _, g := range settingGroups(&cfg) {
		for _, k := range g.Knobs {
			seen[k.Key] = true
			if k.DefaultOption {
				flagged[k.Key] = true
			}
		}
	}
	for _, key := range want {
		if !flagged[key] {
			t.Errorf("%s does not offer the default entry", key)
		}
	}
	if len(flagged) != len(want) {
		t.Fatalf("default_option knobs = %v, want exactly %v", flagged, want)
	}
	for _, key := range []string{"provider.approvals_model", "provider.model_name"} {
		if !seen[key] {
			t.Fatalf("%s missing from the schema - the exclusion assert went vacuous", key)
		}
		if flagged[key] {
			t.Errorf("%s offers the default entry, want it excluded", key)
		}
	}
}

// The "default" choice persists as the WORD on every auxiliary knob that offers it:
// saving writes <knob>: default to config.yaml - never resolved against whatever main
// model happened to be selected - and the refreshed schema reads it back verbatim.
func TestAuxModelDefaultPersistsVerbatim(t *testing.T) {
	cases := []struct {
		knob  string
		field func(Config) string
	}{
		{"provider.vision_model", func(c Config) string { return c.VisionModel }},
		{"provider.title_model", func(c Config) string { return c.TitleModel }},
		{"provider.compaction_model", func(c Config) string { return c.CompactionModel }},
		{"provider.summarizer_model", func(c Config) string { return c.SummarizerModel }},
		{"provider.skills_model", func(c Config) string { return c.SkillsModel }},
	}
	for _, c := range cases {
		t.Run(c.knob, func(t *testing.T) {
			path := writeTestConfig(t, testConfigYAML)
			payload, err := saveSettings(path, nil, nil, nil, nil, nil, map[string]any{
				c.knob: "default",
			})
			if err != nil {
				t.Fatalf("save: %v", err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var saved Config
			if err := yaml.Unmarshal(data, &saved); err != nil {
				t.Fatal(err)
			}
			if got := c.field(saved); got != "default" {
				t.Fatalf("persisted %s = %q, want the literal \"default\"", c.knob, got)
			}
			knob, ok := payload.Knob(c.knob)
			if !ok {
				t.Fatalf("refreshed schema lost the %s knob", c.knob)
			}
			if knob.Value != "default" {
				t.Fatalf("refreshed %s value = %v, want default", c.knob, knob.Value)
			}
		})
	}
}

// settings tier 2a: machine-readable Default ---

// knobWire renders the schema as the /settings GET really carries it and returns knob.
func knobWire(t *testing.T, payload *core.SettingsSchema) map[string]map[string]any {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal schema: %v", err)
	}
	var wire struct {
		Groups []struct {
			Knobs []map[string]any `json:"knobs"`
		} `json:"groups"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatalf("unmarshal schema: %v", err)
	}
	out := map[string]map[string]any{}
	for _, g := range wire.Groups {
		for _, k := range g.Knobs {
			key, _ := k["key"].(string)
			out[key] = k
		}
	}
	return out
}

// TestSchemaKnobDefaultRidesTheGET pins three representative knobs on the wire. tier
// 2b's modified-dot compares against exactly this field.
func TestSchemaKnobDefaultRidesTheGET(t *testing.T) {
	path := writeTestConfig(t, testConfigYAML)
	payload, err := settingsSchema(path)
	if err != nil {
		t.Fatal(err)
	}
	knobs := knobWire(t, payload)
	for _, want := range []struct {
		key  string
		def  any
		live bool
	}{
		{"store.db_path", "omega.db", false},                  // text default
		{"sessions.summarize_after_hours", float64(24), true}, // "0 = the default (24h)"
		{"compaction.threshold", 0.6, true},                   // live knob
	} {
		knob, ok := knobs[want.key]
		if !ok {
			t.Fatalf("no %s knob on the wire", want.key)
		}
		def, present := knob["default"]
		if !present {
			t.Fatalf("%s: no default key on the wire (omitempty must not ride this field)", want.key)
		}
		if !reflect.DeepEqual(def, want.def) {
			t.Errorf("%s default = %v (%T), want %v", want.key, def, def, want.def)
		}
		if live, _ := knob["live"].(bool); live != want.live {
			t.Errorf("%s live = %v, want %v", want.key, live, want.live)
		}
	}
}

// TestShellKnob is the picker's server half: an unset key reads the platform default
// (cmd on windows, sh on unix) - what omega always ran - and the options are the shells
// detected on this machine, with the default among them.
func TestShellKnob(t *testing.T) {
	path := writeTestConfig(t, testConfigYAML)
	payload, err := settingsSchema(path)
	if err != nil {
		t.Fatal(err)
	}
	knob, ok := payload.Knob("shell")
	if !ok {
		t.Fatal("the schema lost the shell knob")
	}
	if knob.Type != "select" {
		t.Fatalf("shell knob type = %q, want select", knob.Type)
	}
	if knob.Value != terminal.DefaultShellChoice() {
		t.Fatalf("unset shell value = %v, want the platform default %q", knob.Value, terminal.DefaultShellChoice())
	}
	if knob.Default != terminal.DefaultShellChoice() {
		t.Fatalf("shell default = %v, want %q", knob.Default, terminal.DefaultShellChoice())
	}
	hasDefault := false
	for _, opt := range knob.Options {
		if opt == terminal.DefaultShellChoice() {
			hasDefault = true
		}
		if label, ok := knob.Labels[opt]; !ok || label == "" {
			t.Fatalf("option %q has no label", opt)
		}
	}
	if !hasDefault {
		t.Fatalf("the detected options %v omit the default %q", knob.Options, terminal.DefaultShellChoice())
	}
}

// TestShellDefaultMatchesTheCapsule pins the host's default against the capsule's: the
// settings knob and the spawn resolver must name the same shell when config.yaml is silent.
func TestShellDefaultMatchesTheCapsule(t *testing.T) {
	if got, want := DefaultConfig().Shell, terminal.DefaultShellChoice(); got != want {
		t.Fatalf("config shell default %q != the capsule's %q", got, want)
	}
}

// TestShellSettingRefusesAnUnavailableWord: a hand edit and a save share one validator,
// so a word this machine cannot run fails loudly instead of decaying into another shell.
func TestShellSettingRefusesAnUnavailableWord(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Provider.ModelName = "test-model"
	if err := applySettingValues(&cfg, map[string]any{"shell": "no-such-shell-xyz"}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if cfg.Shell != "no-such-shell-xyz" {
		t.Fatalf("the value did not land on the field: %q", cfg.Shell)
	}
	err := cfg.Validate()
	if err == nil || !strings.Contains(err.Error(), "no-such-shell-xyz") {
		t.Fatalf("Validate accepted an unavailable shell: %v", err)
	}
	// An explicit empty clears back to the platform default.
	if err := applySettingValues(&cfg, map[string]any{"shell": ""}); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("the cleared shell must validate: %v", err)
	}
}

// TestSchemaDefaultsAreTheFreshConfigLayer is the whole-table pin: a config.yaml naming
// only the required model_name leaves every knob at its default, so Value must equal
// Default for all 40 - and the single documented omission (provider.model_name,
// required by Validate) must answer JSON null rather than being absent.
func TestSchemaDefaultsAreTheFreshConfigLayer(t *testing.T) {
	path := writeTestConfig(t, testConfigYAML)
	payload, err := settingsSchema(path)
	if err != nil {
		t.Fatal(err)
	}
	knobs := knobWire(t, payload)
	if len(knobs) != len(settingsKnobKeys(t)) {
		t.Fatalf("schema carries %d knobs, inventory says %d", len(knobs), len(settingsKnobKeys(t)))
	}
	omitted := []string{}
	for key, knob := range knobs {
		def, present := knob["default"]
		if !present {
			t.Fatalf("%s: default key missing from the wire", key)
		}
		if def == nil {
			omitted = append(omitted, key)
			continue
		}
		if !reflect.DeepEqual(knob["value"], def) {
			t.Errorf("%s: value %v != default %v on a config naming no key", key, knob["value"], def)
		}
	}
	if len(omitted) != 1 || omitted[0] != "provider.model_name" {
		t.Errorf("knobs without a default = %v, want exactly [provider.model_name]", omitted)
	}
}

// recordingRunTimeout is the cron capsule's offered face as the host sees it.
type recordingRunTimeout struct {
	got    time.Duration
	pushed bool
}

func (rr *recordingRunTimeout) SetRunTimeout(d time.Duration) {
	rr.got, rr.pushed = d, true
}

// TestHotApplyPushesCronRunTimeout pins the host half of the cron run-timeout push.
// The capsule is reached through its offered seam - never an import.
func TestHotApplyPushesCronRunTimeout(t *testing.T) {
	stub := &recordingRunTimeout{}
	pctx := &agent.Context{}
	pctx.ApplyOffer("cron", "test", stub)
	cfg := DefaultConfig()
	cfg.Server.RunTimeout = 120
	hotApply(cfg, cfg.Server.DefaultWorkspace, pctx, nil, nil, nil, nil)
	if !stub.pushed {
		t.Fatalf("cron SetRunTimeout never called: the fire would fall back to its own home-candidate read")
	}
	if stub.got != 120*time.Second {
		t.Fatalf("pushed run timeout = %s, want the config's 120s", stub.got)
	}
	// A second save pushes the NEW value, not the first one.
	stub.pushed = false
	cfg.Server.RunTimeout = 45
	hotApply(cfg, cfg.Server.DefaultWorkspace, pctx, nil, nil, nil, nil)
	if !stub.pushed || stub.got != 45*time.Second {
		t.Fatalf("re-push = %s (called %v), want 45s", stub.got, stub.pushed)
	}
	// An unmounted cron capsule (or a disabled module) is a no-op: no panic,.
	hotApply(cfg, cfg.Server.DefaultWorkspace, &agent.Context{}, nil, nil, nil, nil)
}

// TestVerdictTimerRoundTrip pins the config round-trip: a saved timer - the 0 = no timer
// value included - reloads as the same value, and the refreshed knob reports it beside its
// own default, so 0 can never read as "unset".
func TestVerdictTimerRoundTrip(t *testing.T) {
	path := writeTestConfig(t, testConfigYAML)
	def := int(verdict.DefaultTimeout / time.Second)

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Trust.Verdict.TimeoutS != def {
		t.Fatalf("an absent trust.verdict key = %d, want the %d default", cfg.Trust.Verdict.TimeoutS, def)
	}

	for _, want := range []int{0, 900} {
		payload, err := saveSettings(path, nil, nil, nil, nil, nil, map[string]any{
			"trust.verdict.timeout_s": float64(want),
		})
		if err != nil {
			t.Fatalf("save %d: %v", want, err)
		}
		reloaded, err := LoadConfig(path)
		if err != nil {
			t.Fatalf("reload after saving %d: %v", want, err)
		}
		if reloaded.Trust.Verdict.TimeoutS != want {
			t.Fatalf("reloaded trust.verdict.timeout_s = %d, want %d", reloaded.Trust.Verdict.TimeoutS, want)
		}
		knob, ok := payload.Knob("trust.verdict.timeout_s")
		if !ok {
			t.Fatal("the refreshed schema lost trust.verdict.timeout_s")
		}
		if knob.Value != want {
			t.Errorf("knob value = %v, want %d", knob.Value, want)
		}
		if knob.Default != def {
			t.Errorf("knob default = %v, want %d - a 0 value must keep its default beside it", knob.Default, def)
		}
		// The pane renders the number input off these three, and off the label's promise.
		if knob.Type != "number" {
			t.Errorf("knob type = %q, want number", knob.Type)
		}
		if knob.Min == nil || *knob.Min != 0 {
			t.Errorf("knob min = %v, want 0 (the no-timer floor)", knob.Min)
		}
		if knob.Step == nil || *knob.Step != 1 {
			t.Errorf("knob step = %v, want 1 second", knob.Step)
		}
		if !strings.Contains(knob.Label, "0 = no timer") || !strings.Contains(knob.Help, "0 = NO TIMER") {
			t.Errorf("knob must state what 0 means: label %q help %q", knob.Label, knob.Help)
		}
	}

	// The knob refuses a negative timer: 0 is the floor, not a signed range.
	if _, err := saveSettings(path, nil, nil, nil, nil, nil, map[string]any{"trust.verdict.timeout_s": float64(-1)}); err == nil {
		t.Fatal("a negative trust.verdict.timeout_s must be refused")
	}
}

// recordingVerdictTimer is the hub's consumer-owned face, as the host resolves it.
type recordingVerdictTimer struct {
	got   time.Duration
	calls int
}

func (r *recordingVerdictTimer) SetDeadline(d time.Duration) { r.got, r.calls = d, r.calls+1 }

// TestHotApplyPushesVerdictTimer: the auto-verdict timer applies live, and 0 - no timer -
// is a value the push must carry, not a skipped write.
func TestHotApplyPushesVerdictTimer(t *testing.T) {
	stub := &recordingVerdictTimer{}
	pctx := &agent.Context{}
	pctx.ApplyOffer("verdicts", "test", stub)

	cfg := DefaultConfig()
	cfg.Trust.Verdict.TimeoutS = 0
	hotApply(cfg, cfg.Server.DefaultWorkspace, pctx, nil, nil, nil, nil)
	if stub.calls != 1 || stub.got != 0 {
		t.Fatalf("push of 0 = %s (calls %d), want a real no-timer write", stub.got, stub.calls)
	}

	cfg.Trust.Verdict.TimeoutS = 600
	hotApply(cfg, cfg.Server.DefaultWorkspace, pctx, nil, nil, nil, nil)
	if stub.got != 10*time.Minute {
		t.Fatalf("re-push = %s, want the config's 600s", stub.got)
	}

	// An unmounted trust module is a no-op.
	hotApply(cfg, cfg.Server.DefaultWorkspace, &agent.Context{}, nil, nil, nil, nil)
}

// TestProviderKnobsAreLive: the provider cluster's knobs apply without a restart.
func TestProviderKnobsAreLive(t *testing.T) {
	cfg := DefaultConfig()
	seen := map[string]bool{}
	for _, g := range settingGroups(&cfg) {
		for _, k := range g.Knobs {
			seen[k.Key] = k.Live
		}
	}
	for _, key := range []string{
		"provider.instances",
		"provider.vision_model",
		"provider.title_model",
		"provider.compaction_model",
		"provider.summarizer_model",
		"provider.skills_model",
		"provider.approvals_model",
	} {
		live, ok := seen[key]
		if !ok {
			t.Fatalf("%s is missing from the schema - the live assert went vacuous", key)
		}
		if !live {
			t.Errorf("%s is not live: a save would need a restart", key)
		}
	}
	// The negative half: model_name must NOT claim live while the live apply does not.
	live, ok := seen["provider.model_name"]
	if !ok {
		t.Fatal("provider.model_name is missing from the schema")
	}
	if live {
		t.Error("provider.model_name claims live, but Provider.SetConfig preserves the running model on a save - a model_name save would be silently restart-only")
	}
}

// the three live lanes the provider merge opened, as the host sees them.
type recordingProviderConfig struct {
	got    provider.Config
	pushed bool
}

func (r *recordingProviderConfig) SetConfig(c provider.Config) { r.got, r.pushed = c, true }

type recordingCaptioner struct {
	model string
	calls int
}

func (r *recordingCaptioner) Caption(context.Context, core.ImageContent) (string, error) {
	return "", nil
}

func (r *recordingCaptioner) SetModel(m string) { r.model, r.calls = m, r.calls+1 }

type recordingTitleChannel struct{ model string }

func (r *recordingTitleChannel) Start(context.Context, core.ChannelDeps) error { return nil }
func (r *recordingTitleChannel) Stop() error                                   { return nil }
func (r *recordingTitleChannel) SetTitleModel(m string)                        { r.model = m }

// TestHotApplyPushesProviderLanes: one settings save re-points the running provider.
func TestHotApplyPushesProviderLanes(t *testing.T) {
	stub := &recordingProviderConfig{}
	pctx := &agent.Context{}
	pctx.ApplyOffer("provider", "test", stub)
	captioner := &recordingCaptioner{model: "old-vision"}
	pctx.Captioner = captioner
	channel := &recordingTitleChannel{model: "old-title"}
	pctx.Channels = append(pctx.Channels, channel)

	cfg := DefaultConfig()
	cfg.Provider.setInstance(ProviderInstance{
		Name: LegacyProviderInstance, Type: "openai", Host: "http://moved:9000", APIKey: "sk-primary",
	})
	cfg.Provider.setInstance(ProviderInstance{
		Name: "work", Type: "openai", Host: "http://work:9000", APIKey: "sk-work",
	})
	cfg.VisionModel = "work:vision-model"
	cfg.TitleModel = "work:title-model"

	hotApply(cfg, cfg.Server.DefaultWorkspace, pctx, nil, nil, nil, nil)
	if !stub.pushed {
		t.Fatal("provider SetConfig never called: a save would need a restart")
	}
	if stub.got.Type != "openai" || stub.got.Host != "http://moved:9000" || stub.got.APIKey != "sk-primary" {
		t.Errorf("provider section = %+v, want the primary row's endpoint", stub.got)
	}
	if work, ok := stub.got.Instances["work"]; !ok || work.Host != "http://work:9000" || work.APIKey != "sk-work" {
		t.Errorf("provider section lost the work row: %+v", stub.got.Instances)
	}
	if captioner.calls != 1 || captioner.model != "work:vision-model" {
		t.Errorf("vision lane = %q after %d pushes, want the saved slot", captioner.model, captioner.calls)
	}
	if channel.model != "work:title-model" {
		t.Errorf("title lane = %q, want the saved slot", channel.model)
	}
	// a CLEARED knob reaches the wire too (the setter is idempotent)
	cfg.VisionModel = ""
	cfg.TitleModel = ""
	hotApply(cfg, cfg.Server.DefaultWorkspace, pctx, nil, nil, nil, nil)
	if captioner.model != "" || channel.model != "" {
		t.Errorf("cleared knobs did not reach the lanes: %q %q", captioner.model, channel.model)
	}
}

// TestDesktopInstancesConfigValidation pins the hand-edit door: the config validator and
// the /instances route pass the same rows through core.NormalizeInstances.
func TestDesktopInstancesConfigValidation(t *testing.T) {
	valid := "provider:\n  model_name: test-model\ndesktop:\n  instances:\n    - name: laptop\n      url: http://127.0.0.1:8099\n"
	if _, err := LoadConfig(writeTestConfig(t, valid)); err != nil {
		t.Fatalf("a valid list must load: %v", err)
	}

	tooMany := "provider:\n  model_name: test-model\ndesktop:\n  instances:\n"
	for i := 0; i <= core.MaxSavedInstances; i++ {
		tooMany += fmt.Sprintf("    - name: n%d\n      url: http://h%d.test\n", i, i)
	}
	longName := "provider:\n  model_name: test-model\ndesktop:\n  instances:\n    - name: " + strings.Repeat("n", core.MaxInstanceNameRunes+1) + "\n      url: http://127.0.0.1:8099\n"

	cases := []struct{ name, body, want string }{
		{"bad scheme", "provider:\n  model_name: test-model\ndesktop:\n  instances:\n    - name: x\n      url: ftp://127.0.0.1:8099\n", "scheme must be http or https"},
		{"empty name", "provider:\n  model_name: test-model\ndesktop:\n  instances:\n    - name: \"  \"\n      url: http://127.0.0.1:8099\n", "name is required"},
		{"duplicate url", "provider:\n  model_name: test-model\ndesktop:\n  instances:\n    - name: a\n      url: http://127.0.0.1:8099\n    - name: b\n      url: http://127.0.0.1:8099/\n", "listed twice"},
		{"over the cap", tooMany, "row cap"},
		{"name too long", longName, "exceeds"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := LoadConfig(writeTestConfig(t, tc.body))
			if err == nil {
				t.Fatalf("a %s list loaded, want a config error", tc.name)
			}
			if !strings.Contains(err.Error(), "desktop.instances") || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q must name desktop.instances and %q", err, tc.want)
			}
		})
	}
}

// TestOmegaSettingsInstancesRoundTrip pins the host's seam: SaveInstances writes through
// the one atomic writer and Instances reads the same rows back, normalized.
func TestOmegaSettingsInstancesRoundTrip(t *testing.T) {
	path := writeTestConfig(t, testConfigYAML)
	s := &omegaSettings{path: path}

	if list, err := s.Instances(); err != nil || len(list) != 0 {
		t.Fatalf("fresh config instances = %+v, %v; want empty", list, err)
	}

	want := []core.SavedInstance{
		{Name: " laptop ", URL: "HTTP://127.0.0.1:8099/"},
		{Name: "pi", URL: "https://omega.example.test"},
	}
	if err := s.SaveInstances(want); err != nil {
		t.Fatalf("save: %v", err)
	}

	got, err := s.Instances()
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if len(got) != 2 || got[0] != (core.SavedInstance{Name: "laptop", URL: "http://127.0.0.1:8099"}) || got[1] != want[1] {
		t.Fatalf("instances = %+v, want the normalized list", got)
	}

	// The file is the receipt: desktop.instances landed in config.yaml.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "desktop:") || !strings.Contains(string(data), "url: http://127.0.0.1:8099") {
		t.Fatalf("config.yaml lost the saved list:\n%s", data)
	}

	// A refused list writes nothing: the file keeps the rows it had.
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SaveInstances([]core.SavedInstance{{Name: "x", URL: "ftp://nope.test"}}); err == nil {
		t.Fatal("an unsupported scheme saved, want a refusal")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("a refused save rewrote config.yaml")
	}
}

// TestDesktopInstancesKnobShape pins the settings pane's desktop group: the knob is the
// list editor's own type, its value is the file's rows in file order, and its default is
// the SAME renderer on the defaults - never a hand-typed literal.
func TestDesktopInstancesKnobShape(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Desktop.Instances = []core.SavedInstance{
		{Name: "laptop", URL: "http://127.0.0.1:8099"},
		{Name: "pi", URL: "https://omega.example.test"},
	}
	def := defaultConfig()

	var knob *core.SettingsKnob
	for _, g := range settingGroups(&cfg) {
		if g.Key != "desktop" {
			continue
		}
		for i := range g.Knobs {
			if g.Knobs[i].Key == "desktop.instances" {
				knob = &g.Knobs[i]
			}
		}
	}
	if knob == nil {
		t.Fatal("settingGroups carries no desktop.instances knob")
	}
	if knob.Type != "instances" {
		t.Fatalf("type = %q, want instances", knob.Type)
	}
	if !knob.Live {
		t.Error("desktop.instances must apply live")
	}
	want := []map[string]any{
		{"name": "laptop", "url": "http://127.0.0.1:8099"},
		{"name": "pi", "url": "https://omega.example.test"},
	}
	if !reflect.DeepEqual(knob.Value, want) {
		t.Fatalf("value = %#v, want the file rows in file order", knob.Value)
	}
	if !reflect.DeepEqual(knob.Default, desktopInstancesKnob(&def)) {
		t.Fatalf("default = %#v, want the same renderer on the defaults", knob.Default)
	}
	if !reflect.DeepEqual(knob.Default, []map[string]any{}) {
		t.Fatalf("default = %#v, want the empty list", knob.Default)
	}
}

// TestDesktopWindowKnobs pins the pane's desktop group: the list editor plus the three
// window toggles, one section, and the defaults the shell honors - an untouched config
// reads false/false/true, so the close keeps hiding.
func TestDesktopWindowKnobs(t *testing.T) {
	cfg := DefaultConfig()
	var keys []string
	for _, g := range settingGroups(&cfg) {
		if g.Key != "desktop" {
			continue
		}
		for _, k := range g.Knobs {
			keys = append(keys, k.Key)
			if k.Key == "desktop.instances" {
				continue
			}
			if k.Type != "toggle" {
				t.Errorf("%s is a %q knob, want a toggle", k.Key, k.Type)
			}
		}
	}
	want := []string{
		"desktop.instances",
		"desktop.start_minimized",
		"desktop.minimize_to_tray",
		"desktop.close_to_tray",
	}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("desktop knobs = %v, want %v", keys, want)
	}

	def := defaultConfig()
	if def.Desktop.StartMinimized || def.Desktop.MinimizeToTray || !def.Desktop.CloseToTray {
		t.Fatalf("desktop defaults = %+v, want start_minimized false, minimize_to_tray false, close_to_tray true",
			def.Desktop)
	}
}

// TestDesktopWindowOptionsRoundTrip saves each window toggle through the app's own store -
// the door the embedded window's pane writes through - and reads each back from the file.
func TestDesktopWindowOptionsRoundTrip(t *testing.T) {
	path := writeTestConfig(t, testConfigYAML)
	store := &omegaSettings{path: path}

	// A YAML that never named the keys loads the defaults.
	options, err := store.WindowOptions()
	if err != nil {
		t.Fatalf("window options: %v", err)
	}
	if options.StartMinimized || options.MinimizeToTray || !options.CloseToTray {
		t.Fatalf("a file without the keys = %+v, want false/false/true", options)
	}

	for _, tc := range []struct {
		key  string
		on   bool
		want DesktopConfig
	}{
		{"start_minimized", true, DesktopConfig{StartMinimized: true, CloseToTray: true}},
		{"minimize_to_tray", true, DesktopConfig{StartMinimized: true, MinimizeToTray: true, CloseToTray: true}},
		{"close_to_tray", false, DesktopConfig{StartMinimized: true, MinimizeToTray: true}},
	} {
		if err := store.SaveWindowOption(tc.key, tc.on); err != nil {
			t.Fatalf("save %s=%v: %v", tc.key, tc.on, err)
		}
		got, err := store.WindowOptions()
		if err != nil {
			t.Fatalf("read %s back: %v", tc.key, err)
		}
		got.Instances = nil
		if !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("after saving %s=%v the file answers %+v, want %+v", tc.key, tc.on, got, tc.want)
		}
	}

	// The file is the receipt, and it carries all three keys.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"start_minimized: true", "minimize_to_tray: true", "close_to_tray: false"} {
		if !strings.Contains(string(data), key) {
			t.Fatalf("config.yaml lost %q:\n%s", key, data)
		}
	}

	// The four row names are the only window options the door admits; the registration is
	// not a config key.
	if err := store.SaveWindowOption("start_with_system", true); err == nil {
		t.Fatal("the autostart row saved a config key, want a refusal")
	}
}

// TestDesktopWindowOptionsSettingsDoor pins the browser tab's door: the same three knobs
// over PUT /settings, one writer, the same file.
func TestDesktopWindowOptionsSettingsDoor(t *testing.T) {
	path := writeTestConfig(t, testConfigYAML)
	pane, err := saveSettings(path, nil, nil, nil, nil, nil, map[string]any{
		"desktop.minimize_to_tray": true,
		"desktop.close_to_tray":    false,
	})
	if err != nil {
		t.Fatalf("pane save: %v", err)
	}
	knob, ok := pane.Knob("desktop.minimize_to_tray")
	if !ok {
		t.Fatal("the refreshed payload lost desktop.minimize_to_tray")
	}
	if knob.Value != true {
		t.Fatalf("minimize_to_tray = %#v, want true", knob.Value)
	}
	if knob, ok = pane.Knob("desktop.close_to_tray"); !ok || knob.Value != false {
		t.Fatalf("close_to_tray = %#v (present %v), want false", knob.Value, ok)
	}

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Desktop.MinimizeToTray || cfg.Desktop.CloseToTray {
		t.Fatalf("config = %+v, want minimize on and close off", cfg.Desktop)
	}
}

// TestDesktopInstancesUnverifiedFlag pins the hatch's flag through every door: the pane's
// JSON payload, a Go caller's typed slice, the knob the pane reads back, and the file.
func TestDesktopInstancesUnverifiedFlag(t *testing.T) {
	path := writeTestConfig(t, testConfigYAML)
	var out strings.Builder
	rows := `[{"name":"pi","url":"pibtw:8099","unverified":true},{"name":"desk","url":"winbtw:8099"}]`
	if err := settingsSet(path, "desktop.instances", rows, &out); err != nil {
		t.Fatalf("settings set: %v", err)
	}

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	want := []core.SavedInstance{
		{Name: "pi", URL: "http://pibtw:8099", Unverified: true},
		{Name: "desk", URL: "http://winbtw:8099"},
	}
	if !reflect.DeepEqual(cfg.Desktop.Instances, want) {
		t.Fatalf("config rows = %+v, want %+v", cfg.Desktop.Instances, want)
	}
	// the file is the receipt: the flag is persisted, and only on the row that carries it.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(data), "unverified: true"); got != 1 {
		t.Fatalf("config.yaml carries %d unverified markers, want exactly the hatch row:\n%s", got, data)
	}
	// the pane's own value: the flag rides only where it is set, so a verified row cannot
	// read dirty against a payload that omits it.
	knob := desktopInstancesKnob(&cfg)
	wantKnob := []map[string]any{
		{"name": "pi", "url": "http://pibtw:8099", "unverified": true},
		{"name": "desk", "url": "http://winbtw:8099"},
	}
	if !reflect.DeepEqual(knob, wantKnob) {
		t.Fatalf("knob = %#v, want %#v", knob, wantKnob)
	}

	// the typed-slice door carries it too (the desktop host's SaveInstances shape).
	typed := DefaultConfig()
	if err := applyDesktopInstances(&typed, "desktop.instances", []core.SavedInstance{
		{Name: "mac", URL: "macbtw:8099", Unverified: true},
	}); err != nil {
		t.Fatalf("typed slice: %v", err)
	}
	if len(typed.Desktop.Instances) != 1 || !typed.Desktop.Instances[0].Unverified {
		t.Fatalf("typed rows = %+v, want the flag carried", typed.Desktop.Instances)
	}

	// a flag that is not a boolean is refused, never read as true.
	err = settingsSet(path, "desktop.instances", `[{"name":"x","url":"h:1","unverified":"yes"}]`, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "unverified") {
		t.Fatalf("bad flag error = %v, want a refusal naming unverified", err)
	}
}

// TestSettingsSetDesktopInstances pins the CLI door: `omega settings set` lands the rows
// through the same writer, a re-read shows the normalized list, and a bad row is refused
// with the validator's own sentence without touching the file.
func TestSettingsSetDesktopInstances(t *testing.T) {
	path := writeTestConfig(t, testConfigYAML)
	var out strings.Builder
	rows := `[{"name":"laptop","url":"127.0.0.1:8099"},{"name":" pi ","url":"HTTPS://Omega.Example.Test/"}]`
	if err := settingsSet(path, "desktop.instances", rows, &out); err != nil {
		t.Fatalf("settings set: %v", err)
	}
	if !strings.Contains(out.String(), `"url":"http://127.0.0.1:8099"`) {
		t.Fatalf("answer %q did not carry the normalized row", out.String())
	}

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	want := []core.SavedInstance{
		{Name: "laptop", URL: "http://127.0.0.1:8099"},
		{Name: "pi", URL: "https://omega.example.test"},
	}
	if !reflect.DeepEqual(cfg.Desktop.Instances, want) {
		t.Fatalf("config rows = %+v, want the normalized list", cfg.Desktop.Instances)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "url: http://127.0.0.1:8099") {
		t.Fatalf("config.yaml lost the saved list:\n%s", data)
	}

	// a bad row is the VALIDATOR's refusal, and the file keeps its rows
	before := string(data)
	err = settingsSet(path, "desktop.instances", `[{"name":"x","url":"ftp://nope.test"}]`, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "scheme must be http or https") {
		t.Fatalf("bad row error = %v, want the validator's own sentence", err)
	}
	if after, readErr := os.ReadFile(path); readErr != nil || string(after) != before {
		t.Fatalf("a refused row rewrote config.yaml (err %v)", readErr)
	}

	// a payload that is not an array of objects is refused BEFORE the writer, naming the key
	for _, bad := range []string{`{"name":"x"}`, `null`, `["x"]`} {
		err := settingsSet(path, "desktop.instances", bad, &strings.Builder{})
		if err == nil || !strings.Contains(err.Error(), "desktop.instances") {
			t.Fatalf("%s: error = %v, want a refusal naming the key", bad, err)
		}
	}
}

// TestDesktopInstancesOneWriter pins that a settings-pane save and the CLI land the same
// bytes: one writer, one validator, no second config write.
func TestDesktopInstancesOneWriter(t *testing.T) {
	cliPath := writeTestConfig(t, testConfigYAML)
	rows := `[{"name":"laptop","url":"127.0.0.1:8099"},{"name":" pi ","url":"HTTPS://Omega.Example.Test/"}]`
	if err := settingsSet(cliPath, "desktop.instances", rows, &strings.Builder{}); err != nil {
		t.Fatalf("settings set: %v", err)
	}

	panePath := writeTestConfig(t, testConfigYAML)
	pane, err := saveSettings(panePath, nil, nil, nil, nil, nil, map[string]any{
		"desktop.instances": []any{
			map[string]any{"name": "laptop", "url": "127.0.0.1:8099"},
			map[string]any{"name": " pi ", "url": "HTTPS://Omega.Example.Test/"},
		},
	})
	if err != nil {
		t.Fatalf("pane save: %v", err)
	}
	knob, ok := pane.Knob("desktop.instances")
	if !ok {
		t.Fatal("the refreshed payload lost desktop.instances")
	}
	want := []map[string]any{
		{"name": "laptop", "url": "http://127.0.0.1:8099"},
		{"name": "pi", "url": "https://omega.example.test"},
	}
	if !reflect.DeepEqual(knob.Value, want) {
		t.Fatalf("pane knob = %#v, want the normalized rows", knob.Value)
	}

	cliData, err := os.ReadFile(cliPath)
	if err != nil {
		t.Fatal(err)
	}
	paneData, err := os.ReadFile(panePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(cliData) != string(paneData) {
		t.Fatalf("one writer drifted:\nCLI:\n%s\npane:\n%s", cliData, paneData)
	}
}

// TestSystemPromptKeyIsRetired pins the card's rule: a config that still carries text
// under the retired system_prompt key fails to load, and the error names soul.md. A
// config with the key empty or absent loads as before. The settings tree carries no
// system_prompt knob: the agent's own text lives in soul.md in the omega home.
func TestSystemPromptKeyIsRetired(t *testing.T) {
	path := writeTestConfig(t, "provider:\n  model_name: test-model\nsystem_prompt: hand-written prompt\n")

	_, err := LoadConfig(path)
	if err == nil {
		t.Fatal("LoadConfig passed on text under system_prompt, want a refusal that names soul.md")
	}
	if !strings.Contains(err.Error(), "system_prompt") || !strings.Contains(err.Error(), "soul.md") {
		t.Fatalf("LoadConfig error = %q, want it to name system_prompt and soul.md", err)
	}

	// The settings tree is read from a clean config: a config with text under the old key
	// is refused above and never reaches the tree.
	schema, err := settingsSchema(writeTestConfig(t, "provider:\n  model_name: test-model\n"))
	if err != nil {
		t.Fatalf("settingsSchema: %v", err)
	}
	if _, ok := schema.Knob("system_prompt"); ok {
		t.Error("the settings tree still advertises system_prompt - the agent's own text lives in soul.md")
	}

	for _, body := range []string{
		"provider:\n  model_name: test-model\n",
		"provider:\n  model_name: test-model\nsystem_prompt: \"\"\n",
	} {
		p := writeTestConfig(t, body)
		if _, err := LoadConfig(p); err != nil {
			t.Errorf("LoadConfig(%q) = %v, want a clean load: the key is empty or absent", body, err)
		}
	}
}

// --- the page "What omega sends" -------------------------------------------------

// outboundCall matches what a non-test Go file uses to send data off this computer:
// an HTTP client, a request, a send through a client, or a websocket dial. A .Do( on a
// sync.Once takes a func literal and is skipped by outboundCallIn.
var outboundCall = regexp.MustCompile(`http\.(?:NewRequest|NewRequestWithContext|Get|Post|Head|PostForm)\(|http\.Client\{|http\.DefaultClient|websocket\.(?:Dialer\{|Dial\(|DefaultDialer)|\.Do\(`)

// outboundCallIn reports whether src holds an outbound call: a match of outboundCall
// that is not a sync.Once closure (`.Do(func() { ... })`).
func outboundCallIn(src []byte) bool {
	for _, loc := range outboundCall.FindAllIndex(src, -1) {
		if !bytes.HasSuffix(src[:loc[1]], []byte(".Do(")) {
			return true
		}
		if !bytes.HasPrefix(bytes.TrimSpace(src[loc[1]:]), []byte("func(")) {
			return true
		}
	}
	return false
}

// TestOutboundCallCensusShapes holds the census's teeth: every client shape the code
// can send with counts, the once.Do closure does not.
func TestOutboundCallCensusShapes(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{"http.Get", `resp, err := http.Get(u)`, true},
		{"http request", `req, err := http.NewRequestWithContext(ctx, "GET", u, nil)`, true},
		{"http client", `c := &http.Client{Timeout: time.Second}`, true},
		{"default client", `resp, err := http.DefaultClient.Do(req)`, true},
		{"client.Do with any name", `resp, err := c.Do(request)`, true},
		{"websocket dialer", `d := &websocket.Dialer{HandshakeTimeout: 10 * time.Second}`, true},
		{"websocket dial", `conn, _, err := websocket.Dial(u, nil)`, true},
		{"websocket default dialer", `conn, _, err := websocket.DefaultDialer.Dial(u, nil)`, true},
		{"once closure", `s.once.Do(func() { s.c = 1 })`, false},
		{"plain code", `fmt.Fprintf(w, "hello")`, false},
	}
	for _, tc := range cases {
		if got := outboundCallIn([]byte(tc.src)); got != tc.want {
			t.Errorf("%s: outboundCallIn = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// moduleRoot walks up from the test's working directory to the directory holding go.mod.
func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above the test's working directory")
		}
		dir = parent
	}
}

// outboundCallFiles is the census's input: every non-test Go file under the module's
// Go roots with an outbound call, as slash paths from the module root.
func outboundCallFiles(t *testing.T, root string) map[string]bool {
	t.Helper()
	found := map[string]bool{}
	for _, top := range []string{"agent", "api", "cmd", "core", "harness", "llm"} {
		dir := filepath.Join(root, top)
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, werr error) error {
			if werr != nil {
				return werr
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			data, rerr := os.ReadFile(path)
			if rerr != nil {
				return rerr
			}
			if outboundCallIn(data) {
				rel, rerr := filepath.Rel(root, path)
				if rerr != nil {
					return rerr
				}
				found[filepath.ToSlash(rel)] = true
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
	}
	return found
}

// TestEveryOutboundCallHasARow is the page's census: a non-test Go file that can send
// an HTTP request is named by one row of whatOmegaSends, or by localOnlyCalls with a
// reason. A call site with neither fails the test.
func TestEveryOutboundCallHasARow(t *testing.T) {
	root := moduleRoot(t)
	files := outboundCallFiles(t, root)
	covered := map[string]string{}
	keys := map[string]bool{}
	for _, row := range whatOmegaSends() {
		if row.Key == "" || row.Short == "" {
			t.Errorf("row %q: a key and a short line are required", row.Key)
		}
		if keys[row.Key] {
			t.Errorf("row key %q appears twice", row.Key)
		}
		keys[row.Key] = true
		if len(row.Sources) == 0 {
			t.Errorf("row %q names no source file", row.Key)
		}
		for _, src := range row.Sources {
			if prev, dup := covered[src]; dup {
				t.Errorf("%s: named by row %q and row %q", src, prev, row.Key)
			}
			covered[src] = row.Key
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(src))); err != nil {
				t.Errorf("row %q names %s, which is not a file in the tree", row.Key, src)
				continue
			}
			if !files[src] {
				t.Errorf("row %q names %s, which makes no outbound call any more - drop the source or the row", row.Key, src)
			}
		}
	}
	for src, why := range localOnlyCalls {
		if strings.TrimSpace(why) == "" {
			t.Errorf("localOnlyCalls[%s] carries no reason", src)
		}
		if row, dup := covered[src]; dup {
			t.Errorf("%s: named by row %q and by localOnlyCalls", src, row)
		}
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(src))); err != nil {
			t.Errorf("localOnlyCalls names %s, which is not a file in the tree", src)
		}
	}
	var uncovered []string
	for src := range files {
		if _, ok := covered[src]; ok {
			continue
		}
		if _, ok := localOnlyCalls[src]; ok {
			continue
		}
		uncovered = append(uncovered, src)
	}
	sort.Strings(uncovered)
	for _, src := range uncovered {
		t.Errorf("%s makes an outbound HTTP call and has no row on the page \"What omega sends\" - add a row to whatOmegaSends or a reason to localOnlyCalls", src)
	}
}

// thePageSendsRows reads the page's own row table back out of the SFC: the keys of
// SENDS_ROWS, so the webui test and this one can hold the two tables together.
func thePageSendsRows(t *testing.T, root string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "webui", "app", "components", "settings", "WhatOmegaSends.vue"))
	if err != nil {
		t.Fatalf("read the page: %v", err)
	}
	return string(data)
}

// TestThePageListsEveryRow pins the page table against this list: every row here has a
// row in WhatOmegaSends.vue with the same key, so the page cannot go silent about a
// service the census covers.
func TestThePageListsEveryRow(t *testing.T) {
	page := thePageSendsRows(t, moduleRoot(t))
	start := strings.Index(page, "const SENDS_ROWS")
	if start < 0 {
		t.Fatal("WhatOmegaSends.vue carries no SENDS_ROWS table")
	}
	end := strings.Index(page[start:], "];")
	if end < 0 {
		t.Fatal("SENDS_ROWS has no closing ]")
	}
	table := page[start : start+end]
	keyRe := regexp.MustCompile(`key:\s*"([a-z0-9_-]+)"`)
	have := map[string]bool{}
	for _, m := range keyRe.FindAllStringSubmatch(table, -1) {
		have[m[1]] = true
	}
	for _, row := range whatOmegaSends() {
		if !have[row.Key] {
			t.Errorf("the page has no row for %q - add it to SENDS_ROWS in WhatOmegaSends.vue", row.Key)
		}
		delete(have, row.Key)
	}
	for key := range have {
		t.Errorf("the page lists %q, which is not a row of whatOmegaSends", key)
	}
}

// TestFirstStartAsksAboutSendsOnce drives the wizard: the first start shows the short
// list, asks once and stores the answer; the next start does not ask again. A no is an
// answer too.
func TestFirstStartAsksAboutSendsOnce(t *testing.T) {
	t.Setenv("OMEGA_HOME", t.TempDir())
	withStubProvider(t, stubLister{models: []string{"qwen3:8b"}})

	runWizard := func(input string) string {
		t.Helper()
		out := &bytes.Buffer{}
		s := setupSession{in: bufio.NewReader(strings.NewReader(input)), out: out}
		if err := s.Run(); err != nil {
			t.Fatalf("setup run: %v", err)
		}
		return out.String()
	}

	first := runWizard("y\n1\n\n1\ny\n")
	if !strings.Contains(first, "what omega sends") || !strings.Contains(first, "is that all right?") {
		t.Fatalf("first start did not show the list and the question:\n%s", first)
	}
	if strings.Index(first, "is that all right?") > strings.Index(first, "which provider?") {
		t.Errorf("the question comes after the provider prompt:\n%s", first)
	}
	for _, row := range whatOmegaSends() {
		if !strings.Contains(first, row.Short) {
			t.Errorf("first start did not show the %q line:\n%s", row.Key, first)
		}
	}
	record, err := os.ReadFile(sendsRecordPath())
	if err != nil {
		t.Fatalf("the answer was not stored: %v", err)
	}
	if !strings.Contains(string(record), "answer: yes") {
		t.Errorf("stored answer = %q, want yes", string(record))
	}

	second := runWizard("1\n\n1\ny\n")
	if strings.Contains(second, "is that all right?") {
		t.Errorf("the second start asked again:\n%s", second)
	}
	again, err := os.ReadFile(sendsRecordPath())
	if err != nil || string(again) != string(record) {
		t.Errorf("the second start rewrote the stored answer: %q", string(again))
	}

	// a no is stored too, and that home is not asked again either
	if err := os.Remove(sendsRecordPath()); err != nil {
		t.Fatal(err)
	}
	refused := runWizard("n\n1\n\n1\ny\n")
	if !strings.Contains(refused, "is that all right?") {
		t.Fatalf("a home with no record was not asked:\n%s", refused)
	}
	record, err = os.ReadFile(sendsRecordPath())
	if err != nil {
		t.Fatalf("the no answer was not stored: %v", err)
	}
	if !strings.Contains(string(record), "answer: no") {
		t.Errorf("stored answer = %q, want no", string(record))
	}
	fourth := runWizard("1\n\n1\ny\n")
	if strings.Contains(fourth, "is that all right?") {
		t.Errorf("a home that answered no was asked again:\n%s", fourth)
	}
}
