package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/EndoTheDev/omega/harness/kanban"
	"gopkg.in/yaml.v3"
)

// writeTempConfig writes content to a temp file and returns its path.
func writeTempConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write temp config: %v", err)
	}
	return path
}

func TestLoadConfigDefaults(t *testing.T) {
	cfg := DefaultConfig()
	primary := primaryOf(cfg)
	if primary.Host != "http://localhost:11434" {
		t.Errorf("default host = %q, want http://localhost:11434", primary.Host)
	}
	if primary.Name != LegacyProviderInstance {
		t.Errorf("default row name = %q, want %q", primary.Name, LegacyProviderInstance)
	}
	if cfg.Server.Port != 8099 {
		t.Errorf("default port = %d, want 8099", cfg.Server.Port)
	}
	if cfg.Store.DBPath != "omega.db" {
		t.Errorf("default db_path = %q, want omega.db", cfg.Store.DBPath)
	}
}

// TestLoadConfigFromYAML is the COMPAT contract.
func TestLoadConfigFromYAML(t *testing.T) {
	path := writeTempConfig(t, `
provider:
  type: openai
  model_name: gpt-4o
  host: http://openai-proxy:8080
  api_key: sk-test
server:
  port: 9000
store:
  db_path: /tmp/omega.db
`)
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	primary, ok := cfg.Provider.instance(LegacyProviderInstance)
	if !ok {
		t.Fatalf("the flat trio did not normalize to the %q instance: %+v", LegacyProviderInstance, cfg.Provider.Instances)
	}
	if primary.Type != "openai" {
		t.Errorf("type = %q, want openai", primary.Type)
	}
	if cfg.Provider.ModelName != "gpt-4o" {
		t.Errorf("model_name = %q, want gpt-4o", cfg.Provider.ModelName)
	}
	if primary.Host != "http://openai-proxy:8080" {
		t.Errorf("host = %q, want http://openai-proxy:8080", primary.Host)
	}
	if primary.APIKey != "sk-test" {
		t.Errorf("api_key = %q, want sk-test", primary.APIKey)
	}
	if len(cfg.Provider.Instances) != 1 {
		t.Errorf("instances = %+v, want the one default row", cfg.Provider.Instances)
	}
	if cfg.Server.Port != 9000 {
		t.Errorf("port = %d, want 9000", cfg.Server.Port)
	}
	if cfg.Store.DBPath != "/tmp/omega.db" {
		t.Errorf("db_path = %q, want /tmp/omega.db", cfg.Store.DBPath)
	}
}

// TestFirstSaveWritesInstancesShape: a pre-merge config.yaml loads.
func TestFirstSaveWritesInstancesShape(t *testing.T) {
	path := writeTempConfig(t, `
provider:
  type: openai
  model_name: gpt-4o
  host: http://openai-proxy:8080
  api_key: sk-test
providers:
  work:
    type: ollama
    host: http://work-host:11434
  home:
    type: ollama
    host: http://home-host:11434
`)
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if _, ok := cfg.Provider.instance(LegacyProviderInstance); !ok {
		t.Fatalf("the flat trio did not normalize to the %q row: %+v", LegacyProviderInstance, cfg.Provider.Instances)
	}

	if err := writeConfigFile(path, &cfg); err != nil {
		t.Fatalf("write: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved struct {
		Provider struct {
			ModelName string             `yaml:"model_name"`
			Type      string             `yaml:"type"`
			Host      string             `yaml:"host"`
			APIKey    string             `yaml:"api_key"`
			Instances []ProviderInstance `yaml:"instances"`
		} `yaml:"provider"`
		Providers map[string]any `yaml:"providers"`
	}
	if err := yaml.Unmarshal(data, &saved); err != nil {
		t.Fatalf("the saved document does not parse: %v\n%s", err, data)
	}
	if saved.Provider.Type != "" || saved.Provider.Host != "" || saved.Provider.APIKey != "" {
		t.Errorf("the flat trio survived the save: %+v\n%s", saved.Provider, data)
	}
	if len(saved.Providers) != 0 {
		t.Errorf("the legacy providers map survived the save: %+v\n%s", saved.Providers, data)
	}
	names := make([]string, 0, len(saved.Provider.Instances))
	for _, inst := range saved.Provider.Instances {
		names = append(names, inst.Name)
	}
	if got := strings.Join(names, ","); got != "default,home,work" {
		t.Errorf("saved rows = %s, want default,home,work\n%s", got, data)
	}

	reloaded, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	primary := primaryOf(reloaded)
	if primary.Name != LegacyProviderInstance || primary.Type != "openai" ||
		primary.Host != "http://openai-proxy:8080" || primary.APIKey != "sk-test" {
		t.Errorf("reloaded primary = %+v, want the flat trio's endpoint", primary)
	}
	if work, ok := reloaded.Provider.instance("work"); !ok || work.Host != "http://work-host:11434" {
		t.Errorf("reloaded work row = %+v (ok=%v)", work, ok)
	}
}

func TestLoadConfigProviderTypeEnv(t *testing.T) {
	path := writeTempConfig(t, `
provider:
  model_name: llama3
`)
	t.Setenv("OMEGA_PROVIDER", "anthropic")
	t.Setenv("OMEGA_API_KEY", "sk-ant-test")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	primary := primaryOf(cfg)
	if primary.Type != "anthropic" {
		t.Errorf("type = %q, want anthropic (env override)", primary.Type)
	}
	if primary.APIKey != "sk-ant-test" {
		t.Errorf("api_key = %q, want sk-ant-test (env override)", primary.APIKey)
	}
}

func TestLoadConfigEnvOverridesYAML(t *testing.T) {
	path := writeTempConfig(t, `
provider:
  model_name: llama3
  host: http://ollama:11434
server:
  port: 9000
store:
  db_path: /tmp/omega.db
`)
	t.Setenv("OMEGA_MODEL", "qwen2.5")
	t.Setenv("OMEGA_HOST", "http://env-host:11434")
	t.Setenv("OMEGA_PORT", "7777")
	t.Setenv("OMEGA_DB_PATH", "/env/omega.db")

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Provider.ModelName != "qwen2.5" {
		t.Errorf("model_name = %q, want qwen2.5 (env override)", cfg.Provider.ModelName)
	}
	if host := primaryOf(cfg).Host; host != "http://env-host:11434" {
		t.Errorf("host = %q, want env override", host)
	}
	if cfg.Server.Port != 7777 {
		t.Errorf("port = %d, want 7777 (env override)", cfg.Server.Port)
	}
	if cfg.Store.DBPath != "/env/omega.db" {
		t.Errorf("db_path = %q, want /env/omega.db (env override)", cfg.Store.DBPath)
	}
}

func TestLoadConfigEnvFillsMissingYAML(t *testing.T) {
	path := writeTempConfig(t, `
provider:
  model_name: llama3
`)
	t.Setenv("OMEGA_HOST", "http://env-host:11434")
	t.Setenv("OMEGA_PORT", "7000")
	t.Setenv("OMEGA_DB_PATH", "/env/omega.db")

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if host := primaryOf(cfg).Host; host != "http://env-host:11434" {
		t.Errorf("host = %q, want env value", host)
	}
	if cfg.Server.Port != 7000 {
		t.Errorf("port = %d, want 7000", cfg.Server.Port)
	}
	if cfg.Store.DBPath != "/env/omega.db" {
		t.Errorf("db_path = %q, want /env/omega.db", cfg.Store.DBPath)
	}
}

func TestValidateRequiresModelName(t *testing.T) {
	path := writeTempConfig(t, `
server:
  port: 8099
`)
	if _, err := LoadConfig(path); err == nil {
		t.Fatal("expected error for missing model_name, got nil")
	}
}

// /: the named provider instances - Validate law.
func TestValidateProviderInstances(t *testing.T) {
	base := `
provider:
  model_name: llama3
`
	cases := []struct {
		name    string
		footer  string
		wantErr string
	}{
		{"legacy map row", `
providers:
  backup:
    type: openai
    host: https://api.openai.example
`, ""},
		{"legacy map row with key", `
providers:
  backup:
    type: openai
    api_key: sk-test
    host: https://api.openai.example
`, ""},
		{"a stack with no default row", `
  instances:
    - name: backup
      type: openai
      host: https://api.openai.example
`, ""},
		{"merged list with the primary", `
  instances:
    - name: default
      type: ollama
    - name: backup
      type: openai
      host: https://api.openai.example
`, ""},
		{"bad name", `
  instances:
    - name: default
    - name: "My Account"
      type: openai
`, "invalid"},
		{"duplicate name", `
  instances:
    - name: default
    - name: default
      type: openai
`, "defined twice"},
		{"bad type", `
  instances:
    - name: default
    - name: backup
      type: azure
`, "not recognized"},
		{"free-text host", `
  instances:
    - name: default
      host: "://nope"
    - name: backup
      host: 10.0.0.9:8080/v1
    - name: weird
      host: not a url at all
`, ""},
	}
	for _, tc := range cases {
		path := writeTempConfig(t, base+tc.footer)
		_, err := LoadConfig(path)
		if tc.wantErr == "" {
			if err != nil {
				t.Errorf("%s: unexpected error: %v", tc.name, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("%s: expected error matching %q, got nil", tc.name, tc.wantErr)
			continue
		}
		if !strings.Contains(err.Error(), tc.wantErr) {
			t.Errorf("%s: error = %v, want it to name %q", tc.name, err, tc.wantErr)
		}
	}
}

func TestValidateRejectsNonPositivePort(t *testing.T) {
	path := writeTempConfig(t, `
provider:
  model_name: llama3
server:
  port: 0
`)
	if _, err := LoadConfig(path); err == nil {
		t.Fatal("expected error for port 0, got nil")
	}
}

func TestCompactionDefaults(t *testing.T) {
	cfg := DefaultConfig()
	if !cfg.Compaction.Enabled {
		t.Error("compaction.enabled default = false, want true")
	}
	if cfg.Compaction.Threshold != 0.6 {
		t.Errorf("compaction.threshold default = %v, want 0.6", cfg.Compaction.Threshold)
	}
	if cfg.Compaction.KeepLast != 10 {
		t.Errorf("compaction.keep_last default = %d, want 10", cfg.Compaction.KeepLast)
	}
	if cfg.Compaction.MaxToolResultTokens != 4000 {
		t.Errorf("compaction.max_tool_result_tokens default = %d, want 4000", cfg.Compaction.MaxToolResultTokens)
	}
}

func TestCompactionEnvOverride(t *testing.T) {
	path := writeTempConfig(t, `
provider:
  model_name: llama3
`)
	t.Setenv("OMEGA_COMPACTION_THRESHOLD", "0.5")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Compaction.Threshold != 0.5 {
		t.Errorf("compaction.threshold = %v, want 0.5 (env override)", cfg.Compaction.Threshold)
	}
}

func TestApplyEnvCompaction(t *testing.T) {
	path := writeTempConfig(t, `
provider:
  model_name: llama3
`)
	t.Setenv("OMEGA_COMPACTION_ENABLED", "false")
	t.Setenv("OMEGA_COMPACTION_CONTEXT_WINDOW", "65536")
	t.Setenv("OMEGA_COMPACTION_KEEP_LAST", "20")
	t.Setenv("OMEGA_COMPACTION_RESERVE_TOKENS", "8192")
	t.Setenv("OMEGA_COMPACTION_MAX_TOOL_OUTPUT", "16384")
	t.Setenv("OMEGA_COMPACTION_MAX_TOOL_RESULT_TOKENS", "9000")

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Compaction.Enabled {
		t.Errorf("compaction.enabled = true, want false (env override)")
	}
	if cfg.Compaction.ContextWindow != 65536 {
		t.Errorf("compaction.context_window = %d, want 65536", cfg.Compaction.ContextWindow)
	}
	if cfg.Compaction.KeepLast != 20 {
		t.Errorf("compaction.keep_last = %d, want 20", cfg.Compaction.KeepLast)
	}
	if cfg.Compaction.ReserveTokens != 8192 {
		t.Errorf("compaction.reserve_tokens = %d, want 8192", cfg.Compaction.ReserveTokens)
	}
	if cfg.Compaction.MaxToolOutput != 16384 {
		t.Errorf("compaction.max_tool_output = %d, want 16384", cfg.Compaction.MaxToolOutput)
	}
	if cfg.Compaction.MaxToolResultTokens != 9000 {
		t.Errorf("compaction.max_tool_result_tokens = %d, want 9000", cfg.Compaction.MaxToolResultTokens)
	}
}

func TestApplyEnvCompactionEnabledTrue(t *testing.T) {
	path := writeTempConfig(t, `
provider:
  model_name: llama3
compaction:
  enabled: false
`)
	t.Setenv("OMEGA_COMPACTION_ENABLED", "1")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if !cfg.Compaction.Enabled {
		t.Errorf("compaction.enabled = false, want true (env override with '1')")
	}
}

func TestApplyEnvMisc(t *testing.T) {
	path := writeTempConfig(t, `
provider:
  model_name: llama3
`)
	t.Setenv("OMEGA_SKILLS_DIR", "/custom/skills")
	t.Setenv("OMEGA_HTTP_TIMEOUT", "600")
	t.Setenv("OMEGA_MAX_TURNS", "200")

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Skills.Dir != "/custom/skills" {
		t.Errorf("skills.dir = %q, want /custom/skills", cfg.Skills.Dir)
	}
	if cfg.HTTPTimeout != 600 {
		t.Errorf("http_timeout = %d, want 600", cfg.HTTPTimeout)
	}
	if cfg.MaxTurns != 200 {
		t.Errorf("max_turns = %d, want 200", cfg.MaxTurns)
	}
}

func TestApplyEnvMemory(t *testing.T) {
	path := writeTempConfig(t, `
provider:
  model_name: llama3
`)
	t.Setenv("OMEGA_MEMORY_ENABLED", "false")
	t.Setenv("OMEGA_USER_PROFILE_ENABLED", "0")
	t.Setenv("OMEGA_MEMORY_CHAR_LIMIT", "5000")
	t.Setenv("OMEGA_USER_CHAR_LIMIT", "3000")

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Memory.Enabled {
		t.Errorf("memory.enabled = true, want false (env override)")
	}
	if cfg.Memory.UserProfileEnabled {
		t.Errorf("memory.user_profile_enabled = true, want false (env override)")
	}
	if cfg.Memory.CharLimit != 5000 {
		t.Errorf("memory.char_limit = %d, want 5000", cfg.Memory.CharLimit)
	}
	if cfg.Memory.UserProfileCharLimit != 3000 {
		t.Errorf("memory.user_char_limit = %d, want 3000", cfg.Memory.UserProfileCharLimit)
	}
}

func TestApplyEnvMemoryEnabledTrue(t *testing.T) {
	path := writeTempConfig(t, `
provider:
  model_name: llama3
memory:
  enabled: false
  user_profile_enabled: false
`)
	t.Setenv("OMEGA_MEMORY_ENABLED", "true")
	t.Setenv("OMEGA_USER_PROFILE_ENABLED", "true")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if !cfg.Memory.Enabled {
		t.Errorf("memory.enabled = false, want true (env override)")
	}
	if !cfg.Memory.UserProfileEnabled {
		t.Errorf("memory.user_profile_enabled = false, want true (env override)")
	}
}

func TestApplyEnvLogging(t *testing.T) {
	path := writeTempConfig(t, `
provider:
  model_name: llama3
`)
	t.Setenv("OMEGA_LOGGING_ENABLED", "false")
	t.Setenv("OMEGA_LOGGING_FILE", "/var/log/omega.log")

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Logging.Enabled {
		t.Errorf("logging.enabled = true, want false (env override)")
	}
	if cfg.Logging.File != "/var/log/omega.log" {
		t.Errorf("logging.file = %q, want /var/log/omega.log", cfg.Logging.File)
	}
}

func TestApplyEnvLoggingEnabledTrue(t *testing.T) {
	path := writeTempConfig(t, `
provider:
  model_name: llama3
logging:
  enabled: false
`)
	t.Setenv("OMEGA_LOGGING_ENABLED", "1")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if !cfg.Logging.Enabled {
		t.Errorf("logging.enabled = false, want true (env override with '1')")
	}
}

func TestApplyEnvInvalidValues(t *testing.T) {
	path := writeTempConfig(t, `
provider:
  model_name: llama3
`)
	t.Setenv("OMEGA_PORT", "not-a-number")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Server.Port != 8099 {
		t.Errorf("port = %d, want default 8099 (invalid env skipped)", cfg.Server.Port)
	}
}

func TestApplyEnvInvalidCompactionThreshold(t *testing.T) {
	path := writeTempConfig(t, `
provider:
  model_name: llama3
`)
	t.Setenv("OMEGA_COMPACTION_THRESHOLD", "-0.5")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Compaction.Threshold != 0.6 {
		t.Errorf("threshold = %v, want default 0.6 (invalid env skipped)", cfg.Compaction.Threshold)
	}
}

func TestApplyEnvInvalidCompactionThresholdOverOne(t *testing.T) {
	path := writeTempConfig(t, `
provider:
  model_name: llama3
`)
	t.Setenv("OMEGA_COMPACTION_THRESHOLD", "1.5")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Compaction.Threshold != 0.6 {
		t.Errorf("threshold = %v, want default 0.6 (invalid env skipped)", cfg.Compaction.Threshold)
	}
}

func TestApplyEnvZeroCompactionContextWindow(t *testing.T) {
	path := writeTempConfig(t, `
provider:
  model_name: llama3
`)
	// Zero context window is now valid: 0 = auto (probed from the
	// provider at startup), so it must pass through, not be skipped.
	t.Setenv("OMEGA_COMPACTION_CONTEXT_WINDOW", "0")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Compaction.ContextWindow != 0 {
		t.Errorf("context_window = %d, want 0 (auto)", cfg.Compaction.ContextWindow)
	}
}

func TestApplyEnvNegativeCompactionContextWindow(t *testing.T) {
	path := writeTempConfig(t, `
provider:
  model_name: llama3
`)
	t.Setenv("OMEGA_COMPACTION_CONTEXT_WINDOW", "-100")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Compaction.ContextWindow != 32768 {
		t.Errorf("context_window = %d, want default 32768 (invalid env skipped)", cfg.Compaction.ContextWindow)
	}
}

// TestLoadConfigLegacyPathNamesNewLocation is the C1 regression: reading the pre-v0.8
// home-root config.yaml used to surface only the raw OS message ("The system cannot
// find the file specified").
func TestLoadConfigLegacyPathNamesNewLocation(t *testing.T) {
	t.Run("moved config is named", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("OMEGA_HOME", home)
		cfgDir := filepath.Join(home, "config")
		if err := os.MkdirAll(cfgDir, 0o755); err != nil {
			t.Fatal(err)
		}
		moved := filepath.Join(cfgDir, "config.yaml")
		if err := os.WriteFile(moved, []byte("provider:\n  model_name: llama3\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		_, err := LoadConfig(filepath.Join(home, "config.yaml"))
		if err == nil {
			t.Fatal("LoadConfig(legacy home config.yaml) = nil error, want a missing-file error")
		}
		wantMoved := filepath.ToSlash(moved)
		if !strings.Contains(err.Error(), wantMoved) {
			t.Errorf("error does not name the moved config %q: %v", wantMoved, err)
		}
		if !strings.Contains(err.Error(), "--config "+wantMoved) {
			t.Errorf("error does not show the reachable --config form: %v", err)
		}
	})

	t.Run("location named even before setup wrote one", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("OMEGA_HOME", home)

		_, err := LoadConfig(filepath.Join(home, "config.yaml"))
		if err == nil {
			t.Fatal("LoadConfig(legacy home config.yaml) = nil error, want a missing-file error")
		}
		wantMoved := filepath.ToSlash(filepath.Join(home, "config", "config.yaml"))
		if !strings.Contains(err.Error(), wantMoved) {
			t.Errorf("error does not name the live location %q: %v", wantMoved, err)
		}
		if !strings.Contains(err.Error(), "omega setup") {
			t.Errorf("error does not point at the setup wizard: %v", err)
		}
	})

	t.Run("unrelated missing path keeps the plain error", func(t *testing.T) {
		t.Setenv("OMEGA_HOME", t.TempDir())
		missing := filepath.Join(t.TempDir(), "config.yaml")

		_, err := LoadConfig(missing)
		if err == nil {
			t.Fatal("LoadConfig(missing) = nil error, want a missing-file error")
		}
		if strings.Contains(err.Error(), "v0.8 layout") {
			t.Errorf("an unrelated missing config got a relocation hint: %v", err)
		}
	})
}

// TestTransientRenameClassification pins the retry set: a held target's access
// denied retries; a missing file does not (three attempts would only delay the
// answer). The sharing-violation errno retries on Windows only - elsewhere the
// same number names an unrelated failure.
func TestTransientRenameClassification(t *testing.T) {
	if !transientRename(&os.LinkError{Op: "rename", Old: "tmp", New: "config.yaml", Err: os.ErrPermission}) {
		t.Error("access denied did not classify as transient")
	}
	if transientRename(&os.LinkError{Op: "rename", Old: "tmp", New: "config.yaml", Err: os.ErrNotExist}) {
		t.Error("a missing file classified as transient")
	}
	if transientRename(nil) {
		t.Error("nil error classified as transient")
	}
	sharing := &os.LinkError{Op: "rename", Old: "tmp", New: "config.yaml", Err: syscall.Errno(32)}
	if got, want := transientRename(sharing), runtime.GOOS == "windows"; got != want {
		t.Errorf("sharing violation transient = %v on %s, want %v", got, runtime.GOOS, want)
	}
}

// TestDispatchSectionAbsentAnswerTheDefaults is the absent-key law for the dispatch
// section: a config with no dispatch block loads the worker cap and the turn cap from the
// defaults, and the model stays empty, which means the agent's own model.
func TestDispatchSectionAbsentAnswerTheDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("provider:\n  name: test\n  model_name: gpt-4o\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Dispatch.MaxWorkers != kanban.DefaultDispatchMaxWorkers {
		t.Errorf("max_workers = %d, want %d", cfg.Dispatch.MaxWorkers, kanban.DefaultDispatchMaxWorkers)
	}
	if cfg.Dispatch.MaxTurns != kanban.DefaultDispatchMaxTurns {
		t.Errorf("max_turns = %d, want %d", cfg.Dispatch.MaxTurns, kanban.DefaultDispatchMaxTurns)
	}
	if cfg.Dispatch.Model != "" {
		t.Errorf("model = %q, want empty, the agent's own model", cfg.Dispatch.Model)
	}
}
