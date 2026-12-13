package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/api"
	"github.com/EndoTheDev/omega/harness/memory"
	"github.com/EndoTheDev/omega/harness/observability"
	"github.com/EndoTheDev/omega/harness/provider"
	"github.com/EndoTheDev/omega/harness/skills"
	"github.com/EndoTheDev/omega/harness/store"
	"github.com/EndoTheDev/omega/harness/trust"
	"github.com/EndoTheDev/omega/harness/web"
)

// TestRunChdirError verifies a non-subcommand argument that is not a directory.
func TestRunChdirError(t *testing.T) {
	t.Setenv("OMEGA_HOME", t.TempDir())
	err := run([]string{"/nonexistent/path/xyz"})
	if err == nil {
		t.Fatal("expected chdir error for nonexistent path")
	}
}

// TestRunHelp verifies --help and -h print help and exit cleanly, even when combined.
func TestRunHelp(t *testing.T) {
	t.Setenv("OMEGA_HOME", t.TempDir())
	for _, args := range [][]string{
		{"--help"},
		{"-h"},
		{"serve", "--help"},
		{"run", "-h"},
	} {
		if err := run(args); err != nil {
			t.Errorf("run(%v) = %v, want nil", args, err)
		}
	}
}

// TestRunVersion verifies --version and -v print the version and exit cleanly.
func TestRunVersion(t *testing.T) {
	for _, args := range [][]string{
		{"--version"},
		{"-v"},
	} {
		if err := run(args); err != nil {
			t.Errorf("run(%v) = %v, want nil", args, err)
		}
	}
}

// TestServeBanner pins the boot line's shape and the zero-hardcoding law: every value
// arrives as a parameter and the rendered line carries exactly the resolved boot shape.
func TestServeBanner(t *testing.T) {
	got := serveBanner("v0.14.0-ca8e1142", 2,
		[]string{"127.0.0.1:8098", "100.108.38.32:8098"},
		"bin/config/config.yaml", "C:/omega/data", "glm-5.3")
	want := "omega v0.14.0-ca8e1142 · serving 2 channel(s) on 127.0.0.1:8098, 100.108.38.32:8098" +
		" · config bin/config/config.yaml · data C:/omega/data · model glm-5.3"
	if got != want {
		t.Fatalf("serveBanner =\n%q\nwant\n%q", got, want)
	}
}

// TestServeBinds: an unset bind list resolves to the loopback default the api capsule.
func TestServeBinds(t *testing.T) {
	cfg := DefaultConfig() // port 8099, no bind list
	if got := serveBinds(cfg); !reflect.DeepEqual(got, []string{"127.0.0.1:8099"}) {
		t.Fatalf("serveBinds(default) = %v, want [127.0.0.1:8099]", got)
	}
	cfg.Server.Port = 8098
	cfg.Server.Bind = []string{"127.0.0.1", "100.108.38.32"}
	want := []string{"127.0.0.1:8098", "100.108.38.32:8098"}
	if got := serveBinds(cfg); !reflect.DeepEqual(got, want) {
		t.Fatalf("serveBinds = %v, want %v", got, want)
	}
	cfg.Server.Bind = []string{"::1"}
	want = []string{"[::1]:8098"}
	if got := serveBinds(cfg); !reflect.DeepEqual(got, want) {
		t.Fatalf("serveBinds(ipv6) = %v, want %v", got, want)
	}
}

func TestParseConfigFlag(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"space form", []string{"--config", "my.yaml"}, "my.yaml"},
		{"equals form", []string{"--config=my.yaml"}, "my.yaml"},
		{"absent", []string{"chat"}, ""},
		{"at end without value", []string{"chat", "--config"}, ""},
		{"among other args", []string{"chat", "--config", "x.yaml", "hello"}, "x.yaml"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseConfigFlag(tt.args); got != tt.want {
				t.Errorf("parseConfigFlag(%v) = %q, want %q", tt.args, got, tt.want)
			}
		})
	}
}

func TestStripConfigFlag(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"space form removed", []string{"--config", "x.yaml", "chat"}, []string{"chat"}},
		{"equals form removed", []string{"--config=x.yaml", "chat"}, []string{"chat"}},
		{"no config unchanged", []string{"chat", "hello"}, []string{"chat", "hello"}},
		{"config in middle", []string{"run", "--config", "x.yaml", "do", "stuff"}, []string{"run", "do", "stuff"}},
		{"config equals in middle", []string{"run", "--config=x.yaml", "do"}, []string{"run", "do"}},
		{"at end without value", []string{"chat", "--config"}, []string{"chat"}},
		{"empty args", []string{}, []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := stripConfigFlag(tt.args)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("stripConfigFlag(%v) = %v, want %v", tt.args, got, tt.want)
			}
		})
	}
}

func TestParseAppendPrompts(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"single space form", []string{"--append-system-prompt", "be brief"}, []string{"be brief"}},
		{"single equals form", []string{"--append-system-prompt=be brief"}, []string{"be brief"}},
		{"multiple flags", []string{
			"--append-system-prompt", "one",
			"--append-system-prompt=two",
		}, []string{"one", "two"}},
		{"mixed with other args", []string{
			"run", "--append-system-prompt", "hi", "prompt",
		}, []string{"hi"}},
		{"no flags", []string{"chat", "hello"}, nil},
		{"at end without value", []string{"chat", "--append-system-prompt"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseAppendPrompts(tt.args)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("parseAppendPrompts(%v) = %v, want %v", tt.args, got, tt.want)
			}
		})
	}
}

func TestStripAppendPrompts(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"space form removed", []string{"--append-system-prompt", "hi", "chat"}, []string{"chat"}},
		{"equals form removed", []string{"--append-system-prompt=hi", "chat"}, []string{"chat"}},
		{"multiple removed", []string{
			"--append-system-prompt", "one",
			"--append-system-prompt=two",
			"chat",
		}, []string{"chat"}},
		{"mixed with regular args", []string{
			"run", "--append-system-prompt", "x", "do", "--append-system-prompt=y", "stuff",
		}, []string{"run", "do", "stuff"}},
		{"no flags unchanged", []string{"chat", "hello"}, []string{"chat", "hello"}},
		{"at end without value", []string{"chat", "--append-system-prompt"}, []string{"chat"}},
		{"empty args", []string{}, []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := stripAppendPrompts(tt.args)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("stripAppendPrompts(%v) = %v, want %v", tt.args, got, tt.want)
			}
		})
	}
}

// TestResolveConfigPath verifies --config wins outright, the home config.yaml is the
// fallback.
func TestResolveConfigPath(t *testing.T) {
	t.Run("explicit flag path wins", func(t *testing.T) {
		t.Setenv("OMEGA_HOME", t.TempDir())
		if got := resolveConfigPath("my.yaml"); got != "my.yaml" {
			t.Errorf("resolveConfigPath(\"my.yaml\") = %q, want %q", got, "my.yaml")
		}
	})

	t.Run("home config.yaml exists", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("OMEGA_HOME", home)
		if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte("x: 1"), 0o644); err != nil {
			t.Fatal(err)
		}
		want := filepath.ToSlash(filepath.Join(home, "config.yaml"))
		if got := resolveConfigPath(""); got != want {
			t.Errorf("resolveConfigPath(\"\") = %q, want %q", got, want)
		}
	})

	t.Run("no home config.yaml", func(t *testing.T) {
		t.Setenv("OMEGA_HOME", t.TempDir())
		if got := resolveConfigPath(""); got != "" {
			t.Errorf("resolveConfigPath(\"\") = %q, want \"\"", got)
		}
	})

	t.Run("config subdir fallback", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("OMEGA_HOME", home)
		if err := os.MkdirAll(filepath.Join(home, "config"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, "config", "config.yaml"), []byte("x: 1"), 0o644); err != nil {
			t.Fatal(err)
		}
		want := filepath.ToSlash(filepath.Join(home, "config", "config.yaml"))
		if got := resolveConfigPath(""); got != want {
			t.Errorf("resolveConfigPath(\"\") = %q, want %q", got, want)
		}
	})

	t.Run("root wins over config subdir", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("OMEGA_HOME", home)
		if err := os.MkdirAll(filepath.Join(home, "config"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, "config", "config.yaml"), []byte("x: subdir"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte("x: root"), 0o644); err != nil {
			t.Fatal(err)
		}
		want := filepath.ToSlash(filepath.Join(home, "config.yaml"))
		if got := resolveConfigPath(""); got != want {
			t.Errorf("resolveConfigPath(\"\") = %q, want root %q (legacy wins)", got, want)
		}
	})
}

// TestResolveHomePaths verifies only relative defaults are rewritten to home-relative.
func TestResolveHomePaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)

	cfg := DefaultConfig()
	resolveHomePaths(&cfg)

	wantDB := filepath.ToSlash(filepath.Join(home, "data", "omega.db"))
	if cfg.Store.DBPath != wantDB {
		t.Errorf("DBPath = %q, want %q", cfg.Store.DBPath, wantDB)
	}
	wantSkills := filepath.ToSlash(filepath.Join(home, "skills"))
	if cfg.Skills.Dir != wantSkills {
		t.Errorf("Skills.Dir = %q, want %q", cfg.Skills.Dir, wantSkills)
	}
	if fi, err := os.Stat(home); err != nil || !fi.IsDir() {
		t.Errorf("home dir not created: err=%v", err)
	}

	custom := DefaultConfig()
	custom.Store.DBPath = "custom.db"
	custom.Skills.Dir = "custom-skills"
	resolveHomePaths(&custom)
	if custom.Store.DBPath != "custom.db" {
		t.Errorf("custom DBPath = %q, want unchanged", custom.Store.DBPath)
	}
	if custom.Skills.Dir != "custom-skills" {
		t.Errorf("custom Skills.Dir = %q, want unchanged", custom.Skills.Dir)
	}
}

// TestConfigSectionTable pins every plugin's config section routing: for each mounted
// plugin the ConfigKey declaration matches its routing row, and the host's
// ConfigSection provides every section a plugin owns except notifications (the host
// never routes it; the plugin defaults).
func TestConfigSectionTable(t *testing.T) {
	plugins, err := buildPlugins(DefaultConfig())
	if err != nil {
		t.Fatalf("buildPlugins returned error: %v", err)
	}

	tests := []struct{ plugin, section string }{
		{"observability", "logging"},
		{"agent-loop", ""},
		{"provider", "provider"},
		{"store", "store"},
		{"skills", "skills"},
		{"compactor", "compactor"},
		{"memory", "memory"},
		{"notifications", "notifications"},
		{"prompt", ""},
		{"tools", ""},
		{"mcp", ""},
		{"delegate", ""},
		{"server", "server"},
		{"web", "web"},
		{"trust", "trust"},
		{"cron", ""},
		{"kanban", "kanban"},
	}
	byName := make(map[string]string, len(plugins))
	seen := make(map[string]bool, len(plugins))
	for _, p := range plugins {
		d, ok := p.(agent.Describer)
		if !ok {
			t.Errorf("plugin %q does not implement agent.Describer", p.Name())
			continue
		}
		byName[p.Name()] = d.ConfigKey()
		seen[p.Name()] = true
	}
	for _, tc := range tests {
		if !seen[tc.plugin] {
			t.Errorf("routing row %q: plugin missing from buildPlugins", tc.plugin)
			continue
		}
		if got := byName[tc.plugin]; got != tc.section {
			t.Errorf("plugin %q ConfigKey = %q, want %q", tc.plugin, got, tc.section)
		}
	}

	// Every declared section must be routable via ConfigSection.
	cfg := DefaultConfig()
	for _, p := range plugins {
		key := byName[p.Name()]
		if key == "" || key == "notifications" {
			continue
		}
		if _, ok := cfg.ConfigSection(key); !ok {
			t.Errorf("plugin %q declares section %q but Config does not provide it", p.Name(), key)
		}
	}
	if _, ok := cfg.ConfigSection("notifications"); ok {
		t.Errorf("Config provides a notifications section; the default host must not")
	}
}

// TestBuildConfigs verifies the config router routes every Config sub-section.
func TestBuildConfigs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)

	cfg := DefaultConfig()
	// Customize the fields the router is expected to propagate so a wrong mapping.
	cfg.Store.DBPath = "/tmp/store-test.db"
	cfg.setServingInstance(ProviderInstance{
		Name:   LegacyProviderInstance,
		Type:   "ollama",
		Host:   "http://unit-host:1234",
		APIKey: "secret-key",
	})
	cfg.Provider.ModelName = "unit-model"
	cfg.Server.Port = 7000
	cfg.Skills.Dir = "/tmp/skills-test"
	cfg.Memory.Enabled = false
	cfg.Memory.CharLimit = 999
	cfg.Memory.File = "mem-test.md"
	cfg.Memory.UserProfileFile = "user-test.md"
	cfg.Logging.Enabled = false
	cfg.Logging.File = "log-test.log"
	cfg.Compaction = agent.CompactionConfig{
		Enabled:       true,
		Threshold:     0.42,
		ContextWindow: 4096,
		KeepLast:      8,
		ReserveTokens: 2048,
		MaxToolOutput: 8192,
	}

	plugins, err := buildPlugins(cfg)
	if err != nil {
		t.Fatalf("buildPlugins returned error: %v", err)
	}
	configs := agent.RouteConfigs(plugins, cfg)

	// All 14 expected keys must be present.
	wantKeys := []string{
		"store", "provider", "server", "web", "skills",
		"memory", "logging", "compactor", "trust",
		"kanban", "agents", "process", "files",
	}
	for _, k := range wantKeys {
		if _, ok := configs[k]; !ok {
			t.Fatalf("buildConfigs: missing key %q", k)
		}
	}
	if len(configs) != len(wantKeys) {
		t.Errorf("buildConfigs returned %d keys, want %d", len(configs), len(wantKeys))
	}

	// store: store.Config{DBPath}
	sc, ok := configs["store"].(store.Config)
	if !ok {
		t.Fatalf("store config is %T, want store.Config", configs["store"])
	}
	if sc.DBPath != cfg.Store.DBPath {
		t.Errorf("store.DBPath = %q, want %q", sc.DBPath, cfg.Store.DBPath)
	}

	// provider: provider.Config{Type, ModelName, Host, APIKey}.
	pc, ok := configs["provider"].(provider.Config)
	if !ok {
		t.Fatalf("provider config is %T, want provider.Config", configs["provider"])
	}
	want := primaryOf(cfg)
	if pc.Type != want.Type {
		t.Errorf("provider.Type = %q, want %q", pc.Type, want.Type)
	}
	if pc.ModelName != cfg.Provider.ModelName {
		t.Errorf("provider.ModelName = %q, want %q", pc.ModelName, cfg.Provider.ModelName)
	}
	if pc.Host != want.Host {
		t.Errorf("provider.Host = %q, want %q", pc.Host, want.Host)
	}
	if pc.APIKey != want.APIKey {
		t.Errorf("provider.APIKey = %q, want %q", pc.APIKey, want.APIKey)
	}

	// server: api.Config{Port}; web: web.Config{APIKey, BaseURL}
	hc, ok := configs["server"].(api.Config)
	if !ok {
		t.Fatalf("server config is %T, want api.Config", configs["server"])
	}
	if hc.Port != cfg.Server.Port {
		t.Errorf("api.Port = %d, want %d", hc.Port, cfg.Server.Port)
	}
	wc, ok := configs["web"].(web.Config)
	if !ok {
		t.Fatalf("web config is %T, want web.Config", configs["web"])
	}
	if wc.APIKey != want.APIKey {
		t.Errorf("web.APIKey = %q, want %q", wc.APIKey, want.APIKey)
	}
	if wc.BaseURL != want.Host {
		t.Errorf("web.BaseURL = %q, want %q", wc.BaseURL, want.Host)
	}

	// skills: skills.Config{Dir}
	sk, ok := configs["skills"].(skills.Config)
	if !ok {
		t.Fatalf("skills config is %T, want skills.Config", configs["skills"])
	}
	if sk.Dir != cfg.Skills.Dir {
		t.Errorf("skills.Dir = %q, want %q", sk.Dir, cfg.Skills.Dir)
	}

	// memory: memory.Config{Enabled, UserProfileEnabled, CharLimit.
	mc, ok := configs["memory"].(memory.Config)
	if !ok {
		t.Fatalf("memory config is %T, want memory.Config", configs["memory"])
	}
	if mc.Enabled != cfg.Memory.Enabled {
		t.Errorf("memory.Enabled = %v, want %v", mc.Enabled, cfg.Memory.Enabled)
	}
	if mc.CharLimit != cfg.Memory.CharLimit {
		t.Errorf("memory.CharLimit = %d, want %d", mc.CharLimit, cfg.Memory.CharLimit)
	}
	if mc.File != cfg.Memory.File {
		t.Errorf("memory.File = %q, want %q", mc.File, cfg.Memory.File)
	}
	if mc.UserProfileFile != cfg.Memory.UserProfileFile {
		t.Errorf("memory.UserProfileFile = %q, want %q", mc.UserProfileFile, cfg.Memory.UserProfileFile)
	}

	// logging: logging.Config{Enabled, File}
	lc, ok := configs["logging"].(observability.Config)
	if !ok {
		t.Fatalf("logging config is %T, want observability.Config", configs["logging"])
	}
	if lc.Enabled != cfg.Logging.Enabled {
		t.Errorf("logging.Enabled = %v, want %v", lc.Enabled, cfg.Logging.Enabled)
	}
	if lc.File != cfg.Logging.File {
		t.Errorf("logging.File = %q, want %q", lc.File, cfg.Logging.File)
	}

	// compactor: agent.CompactionConfig (value equality via reflect.DeepEqual)
	cc, ok := configs["compactor"].(agent.CompactionConfig)
	if !ok {
		t.Fatalf("compactor config is %T, want agent.CompactionConfig", configs["compactor"])
	}
	if !reflect.DeepEqual(cc, cfg.Compaction) {
		t.Errorf("compactor = %+v, want %+v", cc, cfg.Compaction)
	}

	// trust: trust.Config{Home, Approval, Verdict} - one section for the merged module.
	tc, ok := configs["trust"].(trust.Config)
	if !ok {
		t.Fatalf("trust config is %T, want trust.Config", configs["trust"])
	}
	if tc.Home != filepath.ToSlash(home) {
		t.Errorf("trust.Home = %q, want %q (omegaHome)", tc.Home, filepath.ToSlash(home))
	}
	if tc.Verdict.TimeoutSeconds != cfg.Trust.Verdict.TimeoutS {
		t.Errorf("trust.Verdict.TimeoutSeconds = %d, want %d", tc.Verdict.TimeoutSeconds, cfg.Trust.Verdict.TimeoutS)
	}
	if tc.Approval.Mode != cfg.Trust.Approval.Mode {
		t.Errorf("trust.Approval.Mode = %q, want %q", tc.Approval.Mode, cfg.Trust.Approval.Mode)
	}
	// The retired sections: no approvals:/verdicts: section rides the route map any more.
	if _, ok := configs["approvals"]; ok {
		t.Error("a separate approvals section is still routed - the trust module owns it")
	}
	if _, ok := configs["verdicts"]; ok {
		t.Error("a separate verdicts section is still routed - the trust module owns it")
	}
}

// TestWebBaseURL verifies the web endpoint host selection.
func TestWebBaseURL(t *testing.T) {
	host := "http://127.0.0.1:11435"
	if got := webBaseURL("", host); got != host {
		t.Errorf("derived = %q, want %q", got, host)
	}
	if got := webBaseURL("", host+"/v1"); got != host {
		t.Errorf("derived with /v1 = %q, want %q", got, host)
	}
	want := "https://ollama.com/api-mirror"
	got := webBaseURL(want, host)
	if got != want {
		t.Errorf("override = %q, want %q", got, want)
	}
	if got := webBaseURL("", ""); got != "" {
		t.Errorf("unset host = %q, want empty", got)
	}
}

// TestRepoHomeHint is the C5 regression.
func TestRepoHomeHint(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Run("checkout root home warns", func(t *testing.T) {
		hint := repoHomeHint(repo, repo)
		if hint == "" {
			t.Fatal("want a stray hint for a home that is the checkout root")
		}
		for _, want := range []string{filepath.ToSlash(repo), "bin/", "OMEGA_HOME"} {
			if !strings.Contains(hint, want) {
				t.Errorf("hint does not mention %q: %s", want, hint)
			}
		}
	})

	t.Run("git worktree root (.git file) warns", func(t *testing.T) {
		wt := t.TempDir()
		if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: /elsewhere/.git/worktrees/x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if repoHomeHint(wt, wt) == "" {
			t.Fatal("want a stray hint for a worktree root home")
		}
	})

	t.Run("dev lane bin home stays quiet", func(t *testing.T) {
		bin := filepath.Join(repo, "bin")
		if err := os.MkdirAll(bin, 0o755); err != nil {
			t.Fatal(err)
		}
		if got := repoHomeHint(bin, bin); got != "" {
			t.Errorf("bin/ lane home warned: %s", got)
		}
	})

	t.Run("prod home stays quiet", func(t *testing.T) {
		prod := t.TempDir()
		if err := os.MkdirAll(filepath.Join(prod, "bin"), 0o755); err != nil {
			t.Fatal(err)
		}
		if got := repoHomeHint(prod, filepath.Join(prod, "bin")); got != "" {
			t.Errorf("prod home warned: %s", got)
		}
	})

	t.Run("explicit OMEGA_HOME at the repo root stays quiet", func(t *testing.T) {
		bin := filepath.Join(repo, "bin")
		if err := os.MkdirAll(bin, 0o755); err != nil {
			t.Fatal(err)
		}
		if got := repoHomeHint(repo, bin); got != "" {
			t.Errorf("an explicit OMEGA_HOME at the checkout root warned: %s", got)
		}
	})
}

// TestPrintRepoHomeHint verifies the hint reaches stderr exactly once on the warned.
func TestPrintRepoHomeHint(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	out := captureStderr(t, func() { printRepoHomeHint(repo, repo) })
	if n := strings.Count(out, "home is the repo checkout root"); n != 1 {
		t.Errorf("hint printed %d times, want exactly 1: %q", n, out)
	}

	prod := t.TempDir()
	if out := captureStderr(t, func() { printRepoHomeHint(prod, prod) }); out != "" {
		t.Errorf("normal home printed %q, want nothing", out)
	}
}

// TestLoadConfigFoldsRetiredSections: a config.yaml written for an older omega still
// starts. Each retired top-level section moves to its new home for this start, the value
// arrives there, and the start prints the rename (Endo's word 2026-12-13: the update must
// not break a config built from the example file). The file itself stays as the operator
// wrote it.
func TestLoadConfigFoldsRetiredSections(t *testing.T) {
	for _, tc := range []struct {
		name, stale, want string
		check             func(Config) bool
	}{
		{"http_channel", "http_channel:\n  port: 8099\n", "\"server\"", func(c Config) bool { return c.Server.Port == 8099 }},
		{"approvals", "approvals:\n  mode: smart\n", "\"trust.approval\"", func(c Config) bool { return c.Trust.Approval.Mode == "smart" }},
		{"verdicts", "verdicts:\n  timeout_s: 60\n", "\"trust.verdict\"", func(c Config) bool { return c.Trust.Verdict.TimeoutS == 60 }},
		{"continuous", "continuous:\n  wake_timeout_seconds: 60\n", "\"agents\"", func(c Config) bool {
			return c.AgentsModule.WakeTimeoutSeconds == 60
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var lines []string
			old := warnRetiredSection
			warnRetiredSection = func(gone, now string) { lines = append(lines, gone+" "+now) }
			defer func() { warnRetiredSection = old }()
			warnedRetired.Delete(tc.name)
			path := filepath.Join(t.TempDir(), "config.yaml")
			stale := "provider:\n  model_name: test-model\n" + tc.stale
			if err := os.WriteFile(path, []byte(stale), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg, err := LoadConfig(path)
			if err != nil {
				t.Fatalf("a config with the retired %s section did not start: %v", tc.name, err)
			}
			if !tc.check(cfg) {
				t.Fatalf("the retired %s section did not arrive at %s", tc.name, tc.want)
			}
			if got, _ := os.ReadFile(path); string(got) != stale {
				t.Fatalf("the start rewrote config.yaml:\n%s", got)
			}
			want := strings.Trim(tc.want, `"`)
			if len(lines) != 1 || !strings.Contains(lines[0], want) {
				t.Fatalf("the start must print one rename line naming %s, got %q", want, lines)
			}
		})
	}
}

// TestLoadConfigRefusesTwoNamesAlive: when the retired section and its new home are both
// set, the start is refused and the message names the new home - omega cannot know which
// one the operator means.
func TestLoadConfigRefusesTwoNamesAlive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	both := "provider:\n  model_name: test-model\napprovals:\n  mode: smart\ntrust:\n  approval:\n    mode: manual\n"
	if err := os.WriteFile(path, []byte(both), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := LoadConfig(path)
	if err == nil || !strings.Contains(err.Error(), "trust.approval") || !strings.Contains(err.Error(), "approvals.") {
		t.Fatalf("two names alive must refuse and name both, got %v", err)
	}
}

// TestLoadConfigAcceptsTheMergedTrustSection is the positive half: the merged section
// loads and reaches the trust config with both parts.
func TestLoadConfigAcceptsTheMergedTrustSection(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	merged := "provider:\n  model_name: test-model\ntrust:\n  approval:\n    mode: smart\n  verdict:\n    timeout_s: 45\n"
	if err := os.WriteFile(path, []byte(merged), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("the merged trust section did not load: %v", err)
	}
	if cfg.Trust.Approval.Mode != "smart" || cfg.Trust.Verdict.TimeoutS != 45 {
		t.Fatalf("trust section = %+v, want smart / 45s", cfg.Trust)
	}
}

// TestLoadConfigAcceptsAgentsSection is the positive half of the module rename: the
// agents: section loads and reaches the capsule's config.
func TestLoadConfigAcceptsAgentsSection(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	fresh := "provider:\n  model_name: test-model\nagents:\n  wake_timeout_seconds: 120\n"
	if err := os.WriteFile(path, []byte(fresh), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("a config with agents: failed: %v", err)
	}
	if cfg.AgentsModule.WakeTimeoutSeconds != 120 {
		t.Fatalf("agents.wake_timeout_seconds = %d, want 120", cfg.AgentsModule.WakeTimeoutSeconds)
	}
}

// TestLoadConfigAcceptsServerSection is the positive half: the renamed section loads and
// reaches the server config.
func TestLoadConfigAcceptsServerSection(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	fresh := "provider:\n  model_name: test-model\nserver:\n  port: 8097\n"
	if err := os.WriteFile(path, []byte(fresh), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("a config with server: failed: %v", err)
	}
	if cfg.Server.Port != 8097 {
		t.Fatalf("server.port = %d, want 8097", cfg.Server.Port)
	}
}

// TestShippedConfigsLoad is the repo's own config fixture: every tracked config the
// loader or a harness reads must pass LoadConfig. A retired section left in one of
// them fails here instead of at a user's first boot.
func TestShippedConfigsLoad(t *testing.T) {
	// Keep the legacy omega.json fold out of the real home.
	t.Setenv("OMEGA_HOME", t.TempDir())

	t.Run("shipped example", func(t *testing.T) {
		// The example ships provider.model_name blank - the operator fills it - so the
		// loader's own override stands in for the required field.
		t.Setenv("OMEGA_MODEL", "fixture-model")
		if _, err := LoadConfig(filepath.Join("examples", "config.yaml.example")); err != nil {
			t.Fatalf("the shipped example config does not load: %v", err)
		}
	})

	t.Run("bench image config", func(t *testing.T) {
		if _, err := LoadConfig(filepath.Join("..", "..", "scripts", "bench", "bench-config.yaml")); err != nil {
			t.Fatalf("the bench image config does not load: %v", err)
		}
	})
}
