package main

// cmd/omega/settings_scope_test.go: the agent-scope read payload
// . The pins:
//
// the scope list is the agent homes under <home>/agents/ (the same
//     roster scan the agents tab reads), main is never a scope, and an
//     empty agents/ answers an empty list (R8);
// a knob the layer names is overridden and carries the layer's
//     value, a knob it does not name inherits MAIN - asserted against
//     the payload's OWN main knob, so the two surfaces cannot drift;
// inherited max_turns comes from the serving agent's runtime knob,
//     not the yaml file.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	agentapi "github.com/EndoTheDev/omega/agent/api"
	"github.com/EndoTheDev/omega/core"
	"gopkg.in/yaml.v3"
)

// scopeHome lays out a settled home.
func scopeHome(t *testing.T, mainConfig string, agents map[string]string) string {
	t.Helper()
	home := t.TempDir()
	writeScopeFile(t, filepath.Join(home, "config", "config.yaml"), mainConfig)
	for name, body := range agents {
		writeScopeFile(t, filepath.Join(home, "agents", name, "config", "config.yaml"), body)
	}
	return home
}

func writeScopeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// scopeByName returns one scope's payload (fatal on a miss - a missing
// scope is the failure under test, never a silent zero value).
func scopeByName(t *testing.T, schema *core.SettingsSchema, name string) core.SettingsScope {
	t.Helper()
	for _, s := range schema.Scopes {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("scope %q missing from the payload (have %v)", name, scopeNames(schema))
	return core.SettingsScope{}
}

func scopeNames(schema *core.SettingsSchema) []string {
	names := make([]string, 0, len(schema.Scopes))
	for _, s := range schema.Scopes {
		names = append(names, s.Name)
	}
	return names
}

// scopeKnob locates one knob inside a scope by its dotted key.
func scopeKnob(t *testing.T, scope core.SettingsScope, key string) core.SettingsScopeKnob {
	t.Helper()
	for _, g := range scope.Groups {
		for _, k := range g.Knobs {
			if k.Key == key {
				return k
			}
		}
	}
	t.Fatalf("scope %q carries no knob %q", scope.Name, key)
	return core.SettingsScopeKnob{}
}

// scopeGroup locates one group inside a scope.
func scopeGroup(t *testing.T, scope core.SettingsScope, key string) core.SettingsScopeGroup {
	t.Helper()
	for _, g := range scope.Groups {
		if g.Key == key {
			return g
		}
	}
	t.Fatalf("scope %q carries no group %q", scope.Name, key)
	return core.SettingsScopeGroup{}
}

// mainKnob reads a knob off the MAIN payload.
func mainKnob(t *testing.T, schema *core.SettingsSchema, key string) core.SettingsKnob {
	t.Helper()
	k, ok := schema.Knob(key)
	if !ok {
		t.Fatalf("main payload carries no knob %q", key)
	}
	return *k
}

const scopeMainConfig = `provider:
  type: ollama
  model_name: main-model
  host: http://main-host:11434
  api_key: main-secret
providers:
  work:
    type: openai
    host: http://work-host:9000
    api_key: work-secret
system_prompt: main prompt
max_turns: 55
`

// alpha overrides: provider.instance, system_prompt, description, max_turns. It leaves
// provider.model_name INHERITED - the mixed shape a group roll-up must catch.
const scopeAlphaConfig = `description: alpha agent
provider:
  instance: work
system_prompt: alpha prompt
max_turns: 7
`

func TestSettingsScopesListsAgentHomes(t *testing.T) {
	home := scopeHome(t, scopeMainConfig, map[string]string{
		"alpha": scopeAlphaConfig,
		"beta":  "# provider:\n#   model_name: glm\n# system_prompt: \"\"\n",
	})
	schema, err := settingsSchema(filepath.Join(home, "config", "config.yaml"))
	if err != nil {
		t.Fatalf("settingsSchema: %v", err)
	}
	if got := scopeNames(schema); strings.Join(got, ",") != "alpha,beta" {
		t.Fatalf("scopes = %v, want [alpha beta]", got)
	}

	alpha := scopeByName(t, schema, "alpha")
	var groupKeys []string
	for _, g := range alpha.Groups {
		groupKeys = append(groupKeys, g.Key)
	}
	if strings.Join(groupKeys, ",") != "provider,system_prompt,description,max_turns" {
		t.Fatalf("alpha groups = %v, want the four R2 groups in order", groupKeys)
	}
	if k := scopeKnob(t, alpha, "provider.instance"); k.Value != "work" || !k.Overridden {
		t.Errorf("provider.instance = %+v, want work/overridden", k)
	}
	inherited := scopeKnob(t, alpha, "provider.model_name")
	if inherited.Overridden {
		t.Errorf("provider.model_name flagged overridden for a layer that does not name it")
	}
	if want := mainKnob(t, schema, "provider.model_name").Value; inherited.Value != want {
		t.Errorf("provider.model_name = %v, want main's %v", inherited.Value, want)
	}
	// The secret-free law on the wire: a scope carries the instance
	// reference and the model, never a type, host or key.
	for _, gone := range []string{"provider.type", "provider.host", "provider.api_key"} {
		for _, g := range alpha.Groups {
			for _, k := range g.Knobs {
				if k.Key == gone {
					t.Errorf("scope payload still carries %q - agent scopes are secret-free", gone)
				}
			}
		}
	}
	if k := scopeKnob(t, alpha, "system_prompt"); k.Value != "alpha prompt" || !k.Overridden {
		t.Errorf("system_prompt = %+v, want alpha prompt/overridden", k)
	}
	if k := scopeKnob(t, alpha, "description"); k.Value != "alpha agent" || !k.Overridden {
		t.Errorf("description = %+v, want alpha agent/overridden", k)
	}
	if k := scopeKnob(t, alpha, "max_turns"); k.Value != 7 || !k.Overridden {
		t.Errorf("max_turns = %+v, want the layer's 7", k)
	}
	// Group roll-ups: provider overridden (type + api_key), all four groups.
	for _, key := range []string{"provider", "system_prompt", "description", "max_turns"} {
		if !scopeGroup(t, alpha, key).Overridden {
			t.Errorf("group %q not flagged overridden for a layer that names its knob", key)
		}
	}

	beta := scopeByName(t, schema, "beta")
	for _, g := range beta.Groups {
		if g.Overridden {
			t.Errorf("beta group %q flagged overridden for a fully commented layer", g.Key)
		}
		for _, k := range g.Knobs {
			if k.Overridden {
				t.Errorf("beta knob %q flagged overridden for a fully commented layer", k.Key)
			}
		}
	}
	for _, key := range []string{"provider.model_name", "max_turns"} {
		if got, want := scopeKnob(t, beta, key).Value, mainKnob(t, schema, key).Value; got != want {
			t.Errorf("beta %s = %v, want main's %v", key, got, want)
		}
	}
	// system_prompt has no main knob to compare with - the main pane inspects the prompt
	// instead of editing it - so the inherited base is the config key itself.
	if k := scopeKnob(t, beta, "system_prompt"); k.Value != "main prompt" || k.Overridden {
		t.Errorf("beta system_prompt = %+v, want the inherited config key / not overridden", k)
	}
	// main has no instance of its own: an agent that names none reads the reserved word,
	// which is exactly what ApplyAgentLayer resolves to the host's provider: section.
	if k := scopeKnob(t, beta, "provider.instance"); k.Value != "default" || k.Overridden {
		t.Errorf("beta provider.instance = %+v, want the reserved default / not overridden", k)
	}
	if k := scopeKnob(t, beta, "description"); k.Value != "" {
		t.Errorf("beta description = %v, want the empty inherited base (main has no description knob)", k.Value)
	}
}

func TestSettingsScopesEmptyWorld(t *testing.T) {
	home := t.TempDir()
	homeConfig := filepath.Join(home, "config", "config.yaml")
	writeScopeFile(t, homeConfig, scopeMainConfig)

	schema, err := settingsSchema(homeConfig)
	if err != nil {
		t.Fatalf("settingsSchema: %v", err)
	}
	if schema.Scopes == nil {
		t.Fatalf("scopes = nil, want an empty list (the pane distinguishes null from none)")
	}
	if len(schema.Scopes) != 0 {
		t.Fatalf("scopes = %v, want none", scopeNames(schema))
	}
	// The wire carries the field as [] - never null, never absent.
	body, err := json.Marshal(schema)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(body), `"scopes":[]`) {
		t.Errorf("wire payload carries no empty scopes list: %s", body)
	}

	if err := os.MkdirAll(filepath.Join(home, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	schema, err = settingsSchema(homeConfig)
	if err != nil {
		t.Fatalf("settingsSchema (empty agents/): %v", err)
	}
	if len(schema.Scopes) != 0 {
		t.Fatalf("scopes = %v, want none for an empty agents/", scopeNames(schema))
	}
}

func TestSettingsScopesRuntimeMaxTurns(t *testing.T) {
	home := scopeHome(t, scopeMainConfig, map[string]string{
		"alpha": scopeAlphaConfig, // sets max_turns: 7
		"beta":  "# nothing set\n",
	})
	mainConfig := filepath.Join(home, "config", "config.yaml")

	// The serving agent's LIVE knob (42) differs from the file (55):
	// the inherited value must be the runtime one.
	schema, err := settingsPayload(mainConfig, func() int { return 42 })
	if err != nil {
		t.Fatalf("settingsPayload: %v", err)
	}
	if k := scopeKnob(t, scopeByName(t, schema, "beta"), "max_turns"); k.Value != 42 || k.Overridden {
		t.Errorf("beta max_turns = %+v, want the runtime knob's 42, inherited", k)
	}
	if k := scopeKnob(t, scopeByName(t, schema, "alpha"), "max_turns"); k.Value != 7 || !k.Overridden {
		t.Errorf("alpha max_turns = %+v, want the layer's 7, overridden", k)
	}
	// No serving agent (CLI, a save refresh): the file lane stands.
	schema, err = settingsSchema(mainConfig)
	if err != nil {
		t.Fatalf("settingsSchema: %v", err)
	}
	if got, want := scopeKnob(t, scopeByName(t, schema, "beta"), "max_turns").Value, mainKnob(t, schema, "max_turns").Value; got != want {
		t.Errorf("beta max_turns = %v, want the file lane's %v", got, want)
	}
}

func TestSettingsScopesSkipsMainAndMalformedDirs(t *testing.T) {
	home := scopeHome(t, scopeMainConfig, map[string]string{
		"alpha":       scopeAlphaConfig,
		"default":     "description: the retired default home\n",
		"Bad_Name":    "description: malformed\n",
		".hidden":     "description: hidden\n",
		"_scratch":    "description: scratch\n",
		"no-config-a": "", // a valid dir with a config file (the map writes one)
	})
	schema, err := settingsSchema(filepath.Join(home, "config", "config.yaml"))
	if err != nil {
		t.Fatalf("settingsSchema: %v", err)
	}
	for _, s := range schema.Scopes {
		switch s.Name {
		case "default":
			t.Error("agents/default rode as a scope - main's home is the root (R5)")
		case "Bad_Name", ".hidden", "_scratch":
			t.Errorf("malformed/hidden dir %q rode as a scope", s.Name)
		}
	}
	if err := os.Remove(filepath.Join(home, "agents", "no-config-a", "config", "config.yaml")); err != nil {
		t.Fatal(err)
	}
	schema, err = settingsSchema(filepath.Join(home, "config", "config.yaml"))
	if err != nil {
		t.Fatalf("settingsSchema (deleted layer): %v", err)
	}
	scope := scopeByName(t, schema, "no-config-a")
	if scope.Error != "" {
		t.Errorf("missing layer reported as an error: %s", scope.Error)
	}
	for _, g := range scope.Groups {
		if g.Overridden {
			t.Errorf("group %q overridden with no layer file", g.Key)
		}
	}
}

func TestSettingsScopesReportsUnparsableLayer(t *testing.T) {
	home := scopeHome(t, scopeMainConfig, map[string]string{
		"broken": "description:\n  nested: true\n",
	})
	schema, err := settingsSchema(filepath.Join(home, "config", "config.yaml"))
	if err != nil {
		t.Fatalf("settingsSchema: %v", err)
	}
	scope := scopeByName(t, schema, "broken")
	if scope.Error == "" {
		t.Fatal("unparsable layer answered no error - the override flags would be a silent guess")
	}
	if k := scopeKnob(t, scope, "provider.model_name"); k.Overridden || k.Value != mainKnob(t, schema, "provider.model_name").Value {
		t.Errorf("broken layer's provider.model_name = %+v, want inherited from main", k)
	}
}

func TestSettingsScopeHome(t *testing.T) {
	cases := []struct{ configPath, want string }{
		// the settled layout: <home>/config/config.yaml
		{filepath.Join("/home", "u", ".omega", "config", "config.yaml"), filepath.Join("/home", "u", ".omega")},
		// the legacy layout: <home>/config.yaml
		{filepath.Join("/home", "u", ".omega", "config.yaml"), filepath.Join("/home", "u", ".omega")},
	}
	for _, c := range cases {
		if got := settingsScopeHome(c.configPath); got != c.want {
			t.Errorf("settingsScopeHome(%q) = %q, want %q", c.configPath, got, c.want)
		}
	}
}

func TestSettingsScopesEmptyInstanceStaysEmpty(t *testing.T) {
	home := scopeHome(t, scopeMainConfig, map[string]string{
		"alpha": "provider:\n  instance: \"\"\n",
	})
	schema, err := settingsSchema(filepath.Join(home, "config", "config.yaml"))
	if err != nil {
		t.Fatalf("settingsSchema: %v", err)
	}
	if k := scopeKnob(t, scopeByName(t, schema, "alpha"), "provider.instance"); k.Value != "" || !k.Overridden {
		t.Errorf("provider.instance = %+v, want empty + overridden", k)
	}
}

// --- the default agent's form: its values are the home config ---

const defaultAgentHomeConfig = `provider:
  model_name: main-model
  serving: work
  instances:
    - name: default
      type: ollama
    - name: work
      type: openai
      host: http://work-host:9000
system_prompt: main prompt
description: the main agent
max_turns: 55
`

// TestDefaultAgentScopeReadsTheHomeConfig pins the default agent's four groups: the
// home config is its definition layer, every knob is its own (Overridden), and a hand
// edit of the file answers on the next read (spec 7).
func TestDefaultAgentScopeReadsTheHomeConfig(t *testing.T) {
	home := scopeHome(t, defaultAgentHomeConfig, nil)
	path := filepath.Join(home, "config", "config.yaml")
	scope, err := (&omegaSettings{path: path}).DefaultAgentScope()
	if err != nil {
		t.Fatalf("DefaultAgentScope: %v", err)
	}
	if scope.Name != agent.DefaultAgentName {
		t.Fatalf("scope name = %q, want %q", scope.Name, agent.DefaultAgentName)
	}
	for _, tc := range []struct {
		key  string
		want any
	}{
		{"provider.instance", "work"},
		{"provider.model_name", "main-model"},
		{"system_prompt", "main prompt"},
		{"description", "the main agent"},
		{"max_turns", 55},
	} {
		knob := scopeKnob(t, scope, tc.key)
		if fmt.Sprint(knob.Value) != fmt.Sprint(tc.want) || !knob.Overridden {
			t.Errorf("%s = %+v, want %v (its own value)", tc.key, knob, tc.want)
		}
	}

	// A hand edit of the home config: the next read answers the file's values.
	writeScopeFile(t, path, `provider:
  model_name: edited-model
system_prompt: edited prompt
description: edited agent
max_turns: 7
`)
	scope, err = (&omegaSettings{path: path}).DefaultAgentScope()
	if err != nil {
		t.Fatalf("DefaultAgentScope after hand edit: %v", err)
	}
	if k := scopeKnob(t, scope, "provider.model_name"); k.Value != "edited-model" {
		t.Errorf("provider.model_name = %v, want the hand-edited value", k.Value)
	}
	if k := scopeKnob(t, scope, "system_prompt"); k.Value != "edited prompt" {
		t.Errorf("system_prompt = %v, want the hand-edited value", k.Value)
	}
	if k := scopeKnob(t, scope, "description"); k.Value != "edited agent" {
		t.Errorf("description = %v, want the hand-edited value", k.Value)
	}
	if k := scopeKnob(t, scope, "max_turns"); fmt.Sprint(k.Value) != "7" {
		t.Errorf("max_turns = %v, want the hand-edited 7", k.Value)
	}
	// no serving pick in the file: the reserved default word answers.
	if k := scopeKnob(t, scope, "provider.instance"); k.Value != agent.DefaultProviderInstance {
		t.Errorf("provider.instance = %v, want the reserved %q", k.Value, agent.DefaultProviderInstance)
	}
}

// TestSaveSettingsKeepsLinesTheFormDoesNotKnow pins spec 6: a save writes its changed
// value into the home config and leaves alone every line it does not know - a comment,
// a module key, a value the form has no field for.
func TestSaveSettingsKeepsLinesTheFormDoesNotKnow(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "config", "config.yaml")
	writeScopeFile(t, path, `# a hand-written comment the save must keep
provider:
  model_name: old-model # the model's own comment
  serving: default
system_prompt: old prompt
max_turns: 12
kanban:
  db_path: custom/kanban.db # a module key
keep_me:
  answer: 42
`)
	if _, err := (&omegaSettings{path: path}).Save(map[string]any{"provider.model_name": "new-model"}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, keep := range []string{
		"# a hand-written comment the save must keep",
		"# the model's own comment",
		"kanban:",
		"db_path: custom/kanban.db",
		"# a module key",
		"keep_me:",
		"answer: 42",
	} {
		if !strings.Contains(text, keep) {
			t.Errorf("the save dropped %q:\n%s", keep, text)
		}
	}
	var saved Config
	if err := yaml.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Provider.ModelName != "new-model" {
		t.Errorf("model_name on disk = %q, want new-model", saved.Provider.ModelName)
	}
	if saved.Kanban.DBPath != "custom/kanban.db" {
		t.Errorf("the module's key changed: %q", saved.Kanban.DBPath)
	}
}

// TestDefaultAgentFormSaveReachesTheHomeConfig pins the default agent's form save end to
// end on a private home: the shell route (PUT /agents/default) maps the form's diff onto
// the settings path, the home config file carries the new values, the default agent
// answers them (GET /settings?default=1) and an agent on inherit runs with them.
func TestDefaultAgentFormSaveReachesTheHomeConfig(t *testing.T) {
	home := t.TempDir()
	if err := agent.ScaffoldAgent(home, "scout", "probe duty"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, "config", "config.yaml")
	writeScopeFile(t, path, `# keep this comment
provider:
  model_name: old-model
  serving: default
system_prompt: old prompt
max_turns: 12
`)
	srv := agentapi.NewServer(nil, nil, nil, &omegaSettings{path: path}, nil, nil)

	body := `{"model_name":"new-model","system_prompt":"new prompt","description":"the main agent","max_turns":9,"provider_instance":"default","mode":"one-tool","acting_mode":"explain-only","switches":{"memory":false}}`
	req := httptest.NewRequest(http.MethodPut, "/agents/default", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /agents/default = %d: %s", rec.Code, rec.Body.String())
	}

	// the home config file carries the values
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Provider.ModelName != "new-model" || cfg.Description != "the main agent" ||
		cfg.SystemPrompt != "new prompt" || cfg.MaxTurns != 9 ||
		cfg.Mode != agent.ModeOneTool || cfg.ActingMode != agent.ActingExplainOnly {
		t.Fatalf("home config after the save = %+v", cfg)
	}
	if on, set := cfg.Switches["memory"]; !set || on {
		t.Errorf("switches[memory] = %v (set %v), want false", on, set)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "# keep this comment") {
		t.Errorf("the save dropped the file's comment:\n%s", data)
	}

	// the default agent answers with the new values
	req = httptest.NewRequest(http.MethodGet, "/settings?default=1", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /settings?default=1 = %d: %s", rec.Code, rec.Body.String())
	}
	var payload core.SettingsSchema
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode default agent payload: %v", err)
	}
	if len(payload.Scopes) != 1 || payload.Scopes[0].Name != agent.DefaultAgentName {
		t.Fatalf("default agent scopes = %+v, want the default scope", payload.Scopes)
	}
	for _, tc := range []struct {
		key  string
		want string
	}{
		{"provider.model_name", "new-model"},
		{"system_prompt", "new prompt"},
		{"description", "the main agent"},
		{"max_turns", "9"},
		{"provider.instance", "default"},
	} {
		if got := scopeKnob(t, payload.Scopes[0], tc.key).Value; fmt.Sprint(got) != tc.want {
			t.Errorf("default agent %s = %v, want %s", tc.key, got, tc.want)
		}
	}

	// an agent on inherit works with the new value of the default agent
	runCfg := cfg
	if err := ApplyAgentLayer(&runCfg, home, "scout"); err != nil {
		t.Fatalf("ApplyAgentLayer: %v", err)
	}
	if runCfg.Provider.ModelName != "new-model" {
		t.Errorf("inheriting agent model = %q, want the default agent's new-model", runCfg.Provider.ModelName)
	}
	if runCfg.SystemPrompt != "new prompt" {
		t.Errorf("inheriting agent system_prompt = %q, want new prompt", runCfg.SystemPrompt)
	}
	if runCfg.MaxTurns != 9 {
		t.Errorf("inheriting agent max_turns = %d, want 9", runCfg.MaxTurns)
	}

	// the default agent's own profile answers the new mode, acting mode and switches
	p, err := agent.LoadProfile(home, agent.DefaultAgentName)
	if err != nil {
		t.Fatalf("LoadProfile(default): %v", err)
	}
	if p.Mode != agent.ModeOneTool || p.ActingMode != agent.ActingExplainOnly {
		t.Errorf("default profile mode = %q/%q, want one-tool/explain-only", p.Mode, p.ActingMode)
	}
	if on, set := p.Switches["memory"]; !set || on {
		t.Errorf("default profile switches[memory] = %v (set %v), want false", on, set)
	}
}

// --- the settings of one agent live in the form of the agent (the rehome) ---

// agentOwnValues is the five knobs the four overridable scope groups carry: the values
// one agent can have on its own today.
type agentOwnValues struct {
	Instance    string
	Model       string
	Prompt      string
	Description string
	Turns       string
}

// readScopeOwnValues reads one agent's effective values from the settings scope payload.
func readScopeOwnValues(t *testing.T, schema *core.SettingsSchema, name string) agentOwnValues {
	t.Helper()
	s := scopeByName(t, schema, name)
	return agentOwnValues{
		Instance:    fmt.Sprint(scopeKnob(t, s, "provider.instance").Value),
		Model:       fmt.Sprint(scopeKnob(t, s, "provider.model_name").Value),
		Prompt:      fmt.Sprint(scopeKnob(t, s, "system_prompt").Value),
		Description: fmt.Sprint(scopeKnob(t, s, "description").Value),
		Turns:       fmt.Sprint(scopeKnob(t, s, "max_turns").Value),
	}
}

// readRunOwnValues reads the same agent's values the way a run sees them: the home config
// with the agent's layer applied through ApplyAgentLayer.
func readRunOwnValues(t *testing.T, home, name string) agentOwnValues {
	t.Helper()
	cfg, err := LoadConfig(filepath.Join(home, "config", "config.yaml"))
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if err := ApplyAgentLayer(&cfg, home, name); err != nil {
		t.Fatalf("ApplyAgentLayer(%s): %v", name, err)
	}
	instance := cfg.Provider.Serving
	if instance == "" {
		instance = agent.DefaultProviderInstance
	}
	return agentOwnValues{
		Instance:    instance,
		Model:       cfg.Provider.ModelName,
		Prompt:      cfg.SystemPrompt,
		Description: cfg.Description,
		Turns:       fmt.Sprint(cfg.MaxTurns),
	}
}

// TestAgentFormWriteSetsTheAgentsOwnValues pins the mapping spec 1 asks for: every knob of
// the four overridable scope groups has a field in the agent form, and the form's write
// path (PUT /agents/{name} -> UpdateAgentConfigLayer) sets it as the agent's own value;
// the unset verb hands it back to main.
func TestAgentFormWriteSetsTheAgentsOwnValues(t *testing.T) {
	home := scopeHome(t, scopeMainConfig, map[string]string{"scout": "# nothing set yet\n"})
	path := filepath.Join(home, "config", "config.yaml")
	turns := 9
	updates := agent.AgentConfigUpdates{
		Description:      strPtr("scout desc"),
		SystemPrompt:     strPtr("scout prompt"),
		ProviderInstance: strPtr("work"),
		ModelName:        strPtr("scout-model"),
		MaxTurns:         &turns,
	}
	if err := agent.UpdateAgentConfigLayer(home, "scout", updates); err != nil {
		t.Fatalf("UpdateAgentConfigLayer: %v", err)
	}
	schema, err := settingsSchema(path)
	if err != nil {
		t.Fatalf("settingsSchema: %v", err)
	}
	want := agentOwnValues{
		Instance:    "work",
		Model:       "scout-model",
		Prompt:      "scout prompt",
		Description: "scout desc",
		Turns:       "9",
	}
	if got := readScopeOwnValues(t, schema, "scout"); got != want {
		t.Errorf("scope values after the form save = %+v, want %+v", got, want)
	}
	if got := readRunOwnValues(t, home, "scout"); got != want {
		t.Errorf("run values after the form save = %+v, want %+v", got, want)
	}
	for _, key := range []string{"provider.instance", "provider.model_name", "system_prompt", "description", "max_turns"} {
		if k := scopeKnob(t, scopeByName(t, schema, "scout"), key); !k.Overridden {
			t.Errorf("%s not marked overridden after the form saved it", key)
		}
	}

	// the form's inherit verb (unset) deletes the layer key: main's value answers again.
	if err := agent.UpdateAgentConfigLayer(home, "scout", agent.AgentConfigUpdates{
		Unset: []string{"provider.instance", "provider.model_name", "system_prompt", "description", "max_turns"},
	}); err != nil {
		t.Fatalf("UpdateAgentConfigLayer (unset): %v", err)
	}
	schema, err = settingsSchema(path)
	if err != nil {
		t.Fatalf("settingsSchema (after unset): %v", err)
	}
	inherited := agentOwnValues{
		Instance:    agent.DefaultProviderInstance,
		Model:       "main-model",
		Prompt:      "main prompt",
		Description: "",
		Turns:       "55",
	}
	if got := readScopeOwnValues(t, schema, "scout"); got != inherited {
		t.Errorf("scope values after the inherit verb = %+v, want main's %+v", got, inherited)
	}
	scout := scopeByName(t, schema, "scout")
	for _, key := range []string{"provider.instance", "provider.model_name", "system_prompt", "description", "max_turns"} {
		if k := scopeKnob(t, scout, key); k.Overridden {
			t.Errorf("%s still marked overridden after the inherit verb", key)
		}
	}
}

// TestAgentEffectiveValuesStayTheSameAfterTheFormSave is spec 7's proof: the values each
// agent works with are the same before and after the settings rehome. The snapshot reads
// the scope payload and the run lane (ApplyAgentLayer) for an agent that owns every knob
// and one that inherits them all, pins the values, then saves an unrelated form field and
// reads both lanes again.
func TestAgentEffectiveValuesStayTheSameAfterTheFormSave(t *testing.T) {
	home := scopeHome(t, scopeMainConfig, map[string]string{
		"alpha": "description: alpha agent\nprovider:\n  instance: work\n  model_name: alpha-model\nsystem_prompt: alpha prompt\nmax_turns: 7\n",
		"beta":  "# inherits every setting\n",
	})
	path := filepath.Join(home, "config", "config.yaml")

	want := map[string]agentOwnValues{
		"alpha": {Instance: "work", Model: "alpha-model", Prompt: "alpha prompt", Description: "alpha agent", Turns: "7"},
		"beta":  {Instance: "default", Model: "main-model", Prompt: "main prompt", Description: "", Turns: "55"},
	}
	snapshot := func() (scope, run map[string]agentOwnValues) {
		schema, err := settingsSchema(path)
		if err != nil {
			t.Fatalf("settingsSchema: %v", err)
		}
		scope = map[string]agentOwnValues{}
		run = map[string]agentOwnValues{}
		for name := range want {
			scope[name] = readScopeOwnValues(t, schema, name)
			run[name] = readRunOwnValues(t, home, name)
		}
		return scope, run
	}
	beforeScope, beforeRun := snapshot()
	for name, w := range want {
		if beforeScope[name] != w {
			t.Errorf("before: %s scope values = %+v, want %+v", name, beforeScope[name], w)
		}
		if beforeRun[name] != w {
			t.Errorf("before: %s run values = %+v, want %+v", name, beforeRun[name], w)
		}
	}

	// a form save that touches none of the five settings (the mode only)
	if err := agent.UpdateAgentConfigLayer(home, "alpha", agent.AgentConfigUpdates{Mode: strPtr(agent.ModeOneTool)}); err != nil {
		t.Fatalf("UpdateAgentConfigLayer: %v", err)
	}
	afterScope, afterRun := snapshot()
	for name := range want {
		if afterScope[name] != beforeScope[name] {
			t.Errorf("%s scope values changed: before %+v, after %+v", name, beforeScope[name], afterScope[name])
		}
		if afterRun[name] != beforeRun[name] {
			t.Errorf("%s run values changed: before %+v, after %+v", name, beforeRun[name], afterRun[name])
		}
	}
}

// TestNewAgentStartsOnInherit pins spec 9: a freshly created agent names none of the
// overridable knobs in its layer, so its scope marks them inherited and its run reads
// main's values.
func TestNewAgentStartsOnInherit(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "config", "config.yaml")
	writeScopeFile(t, path, scopeMainConfig)
	if err := agent.ScaffoldAgent(home, "fresh", ""); err != nil {
		t.Fatalf("ScaffoldAgent: %v", err)
	}
	schema, err := settingsSchema(path)
	if err != nil {
		t.Fatalf("settingsSchema: %v", err)
	}
	fresh := scopeByName(t, schema, "fresh")
	for _, key := range []string{"provider.instance", "provider.model_name", "system_prompt", "max_turns"} {
		if k := scopeKnob(t, fresh, key); k.Overridden {
			t.Errorf("a new agent's %s is marked overridden (value %v) - it must start on inherit", key, k.Value)
		}
	}
	want := agentOwnValues{
		Instance:    agent.DefaultProviderInstance,
		Model:       "main-model",
		Prompt:      "main prompt",
		Description: "",
		Turns:       "55",
	}
	if got := readScopeOwnValues(t, schema, "fresh"); got != want {
		t.Errorf("new agent scope values = %+v, want main's %+v", got, want)
	}
	if got := readRunOwnValues(t, home, "fresh"); got != want {
		t.Errorf("new agent run values = %+v, want main's %+v", got, want)
	}
}
