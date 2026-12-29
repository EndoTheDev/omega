package agent

// agent/configedit_test.go: the definition layer's laws. What is pinned here:
//
// the node-preserving write (comments and unknown keys survive);
// SECRET-FREE: no host, api_key or type can be written, and the
//	  read lane reports a legacy one without leaking its value;
// PROVIDER = a referenced instance, validated against settings;
// ALWAYS OFF + SUBSET: toggles are the enabled set, the locked pair
//	  cannot be toggled, and a capsule the host has off is refused;
// SKILLS = explicit allowlist over the visible registry;
// INHERIT-AS-DISABLED materializes a copy and never clobbers.

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func strPtr(s string) *string { return &s }

// homeConfig seeds the host config the definition layer validates against.
func homeConfig(t *testing.T, home string) {
	t.Helper()
	body := "provider:\n  type: ollama\n  model_name: glm-5.3\n" +
		"providers:\n  work:\n    type: openai\n    host: http://localhost:9000\n    api_key: sk-live\n  home:\n    type: ollama\n    host: http://localhost:11434\n" +
		"disabled:\n  modules: [cron]\n  skills: [old-skill]\n"
	if err := WriteFileAtomic(AgentConfigPath(home, DefaultAgentName), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// seedSkill writes one <dir>/<name>/SKILL.md tree.
func seedSkill(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name, "SKILL.md"), []byte("# "+name+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readConfigBody(t *testing.T, home, name string) string {
	t.Helper()
	body, err := os.ReadFile(AgentConfigPath(home, name))
	if err != nil {
		t.Fatalf("read %s layer: %v", name, err)
	}
	return string(body)
}

// TestUpdateAgentConfigLayerUpsertsAndPreserves pins the write law: a
// commented scaffold layer keeps its comments and gains the fields, and
// the provider reference lands as an INSTANCE, never a secret.
func TestUpdateAgentConfigLayerUpsertsAndPreserves(t *testing.T) {
	home := t.TempDir()
	homeConfig(t, home)
	if err := ScaffoldAgent(home, "scout", "probe duty"); err != nil {
		t.Fatal(err)
	}
	seeds := "description: \"probe duty\"\n# keep this comment\nprovider:\n  # model comment\n  model_name: glm-5.3\n"
	path := AgentConfigPath(home, "scout")
	if err := WriteFileAtomic(path, []byte(seeds), 0o644); err != nil {
		t.Fatal(err)
	}

	err := UpdateAgentConfigLayer(home, "scout", AgentConfigUpdates{
		Description:      strPtr("night watch"),
		ModelName:        strPtr("claude-4"),
		ProviderInstance: strPtr("work"),
	})
	if err != nil {
		t.Fatal(err)
	}
	body := readConfigBody(t, home, "scout")
	for _, want := range []string{"night watch", "model_name: claude-4", "instance: work", "keep this comment", "model comment"} {
		if !strings.Contains(body, want) {
			t.Errorf("layer lost %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "api_key") || strings.Contains(body, "host:") {
		t.Errorf("a secret or endpoint was written into an agent file:\n%s", body)
	}

	p := loadProfile(home, "scout")
	if p.Description != "night watch" || p.ModelName != "claude-4" || p.ProviderInstance != "work" {
		t.Errorf("profile after edit: %+v", p)
	}
}

// TestReadAgentConfigLayerRefusesTheRetiredSystemPromptKey pins the card's rule for a
// folder agent's config: text under the retired key fails the read by name, like the
// home config. An empty or absent key loads as before.
func TestReadAgentConfigLayerRefusesTheRetiredSystemPromptKey(t *testing.T) {
	home := t.TempDir()
	homeConfig(t, home)
	if err := ScaffoldAgent(home, "scout", "probe duty"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		body string
		want string // "" = the read must pass
	}{
		{"text under the key", "provider:\n  model_name: scout-model\nsystem_prompt: be terse\n", "system_prompt"},
		{"empty key", "provider:\n  model_name: scout-model\nsystem_prompt: \"\"\n", ""},
		{"absent key", "provider:\n  model_name: scout-model\n", ""},
	} {
		if err := WriteFileAtomic(AgentConfigPath(home, "scout"), []byte(tc.body), 0o644); err != nil {
			t.Fatal(err)
		}
		lay, err := ReadAgentConfigLayer(home, "scout")
		if tc.want == "" {
			if err != nil {
				t.Errorf("%s: ReadAgentConfigLayer = %v, want a clean load", tc.name, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("%s: ReadAgentConfigLayer passed, want a refusal", tc.name)
			continue
		}
		if !strings.Contains(err.Error(), "system_prompt") || !strings.Contains(err.Error(), "soul.md") {
			t.Errorf("%s: error = %q, want it to name the key and soul.md", tc.name, err)
		}
		if lay.Description.Set || lay.ModelName.Set {
			t.Errorf("%s: a refused file still filled the layer: %+v", tc.name, lay)
		}
	}
}

// TestUpdateAgentConfigLayerFreshFile writes a missing layer file.
func TestUpdateAgentConfigLayerFreshFile(t *testing.T) {
	home := t.TempDir()
	homeConfig(t, home)
	if err := ScaffoldAgent(home, "writer", ""); err != nil {
		t.Fatal(err)
	}
	path := AgentConfigPath(home, "writer")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := UpdateAgentConfigLayer(home, "writer", AgentConfigUpdates{
		ProviderInstance: strPtr(DefaultProviderInstance),
	}); err != nil {
		t.Fatal(err)
	}
	body := readConfigBody(t, home, "writer")
	if !strings.Contains(body, "instance: default") {
		t.Errorf("fresh layer body:\n%s", body)
	}
}

// TestUpdateAgentConfigLayerRefusals pins the refusal lanes: the default agent never.
func TestUpdateAgentConfigLayerRefusals(t *testing.T) {
	home := t.TempDir()
	homeConfig(t, home)
	if err := ScaffoldAgent(home, "scout", ""); err != nil {
		t.Fatal(err)
	}
	sentinel := readConfigBody(t, home, DefaultAgentName)
	err := UpdateAgentConfigLayer(home, DefaultAgentName, AgentConfigUpdates{Description: strPtr("x")})
	if !errors.Is(err, ErrAgentConfigLocked) {
		t.Fatalf("default edit err = %v, want ErrAgentConfigLocked", err)
	}
	if after := readConfigBody(t, home, DefaultAgentName); after != sentinel {
		t.Errorf("the default agent's config was written")
	}
	for _, tc := range []struct {
		name string
		u    AgentConfigUpdates
		want string
	}{
		{"host", AgentConfigUpdates{Host: strPtr("http://x")}, "secret-free"},
		{"api_key", AgentConfigUpdates{APIKey: strPtr("sk-x")}, "secret-free"},
		{"type", AgentConfigUpdates{ProviderType: strPtr("openai")}, "secret-free"},
		{"masked", AgentConfigUpdates{APIKey: strPtr(MaskedSecretPlaceholder)}, "read mask"},
		{"instance", AgentConfigUpdates{ProviderInstance: strPtr("nope")}, "not defined in settings"},
		{"negative turns", AgentConfigUpdates{MaxTurns: func() *int { n := -1; return &n }()}, "negative"},
		{"unknown unset", AgentConfigUpdates{Unset: []string{"provider.model"}}, "unknown unset key"},
		{"set and unset", AgentConfigUpdates{Description: strPtr("x"), Unset: []string{"description"}}, "both set and unset"},
		{"toggling the always-on tier", AgentConfigUpdates{Toggles: &[]string{"provider"}}, "always-on tier"},
		{"toggling the prompt builder", AgentConfigUpdates{Toggles: &[]string{"prompt"}}, "always-on tier"},
		{"toggling a host-off capsule", AgentConfigUpdates{Toggles: &[]string{"cron"}}, "subset law"},
		{"unknown skill", AgentConfigUpdates{SkillsAllow: &[]string{"ghost"}}, "visible registry"},
	} {
		err := UpdateAgentConfigLayer(home, "scout", tc.u)
		var scaffold *AgentConfigScaffoldError
		if !errors.As(err, &scaffold) {
			t.Errorf("%s: err = %v, want AgentConfigScaffoldError", tc.name, err)
			continue
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want it to name %q", tc.name, err, tc.want)
		}
	}
}

// TestUpdateAgentConfigLayerMaxTurns pins the int-node law: the knob
// lands UNQUOTED, a hand-written quoted string is corrected, and 0 is a
// real value ("no cap") - nil is what means unset.
func TestUpdateAgentConfigLayerMaxTurns(t *testing.T) {
	home := t.TempDir()
	homeConfig(t, home)
	if err := ScaffoldAgent(home, "scout", "probe duty"); err != nil {
		t.Fatal(err)
	}
	path := AgentConfigPath(home, "scout")
	if err := WriteFileAtomic(path, []byte("max_turns: \"42\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	turns := 42
	if err := UpdateAgentConfigLayer(home, "scout", AgentConfigUpdates{MaxTurns: &turns}); err != nil {
		t.Fatal(err)
	}
	body := readConfigBody(t, home, "scout")
	if strings.Contains(body, `"42"`) || !strings.Contains(body, "max_turns: 42") {
		t.Errorf("max_turns is not an int node:\n%s", body)
	}
	zero := 0
	if err := UpdateAgentConfigLayer(home, "scout", AgentConfigUpdates{MaxTurns: &zero}); err != nil {
		t.Fatal(err)
	}
	if lay, err := ReadAgentConfigLayer(home, "scout"); err != nil || lay.MaxTurns == nil || *lay.MaxTurns != 0 {
		t.Errorf("zero max_turns read back as %+v (err %v) - 0 is a real value", lay.MaxTurns, err)
	}
}

// TestUpdateAgentConfigLayerUnset pins the reset verb.
func TestUpdateAgentConfigLayerUnset(t *testing.T) {
	home := t.TempDir()
	homeConfig(t, home)
	if err := ScaffoldAgent(home, "scout", "probe duty"); err != nil {
		t.Fatal(err)
	}
	legacy := "description: probe duty\nprovider:\n  type: ollama\n  host: http://x\n  api_key: sk-old\n  model_name: glm\n"
	if err := WriteFileAtomic(AgentConfigPath(home, "scout"), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	lay, err := ReadAgentConfigLayer(home, "scout")
	if err != nil {
		t.Fatal(err)
	}
	if lay.SecretFree() {
		t.Fatal("a legacy secret file read as secret-free")
	}
	if len(lay.LegacySecrets) != 3 {
		t.Errorf("legacy secrets = %v, want type/host/api_key", lay.LegacySecrets)
	}
	if err := UpdateAgentConfigLayer(home, "scout", AgentConfigUpdates{
		Unset: []string{"provider.api_key", "provider.host", "provider.type", "provider.model_name"},
	}); err != nil {
		t.Fatal(err)
	}
	body := readConfigBody(t, home, "scout")
	if hasYAMLKey(body, "  api_key") || strings.Contains(body, "sk-old") || strings.Contains(body, "host:") || strings.Contains(body, "type:") {
		t.Errorf("legacy secret keys survived the scrub:\n%s", body)
	}
	if strings.Contains(body, "provider:") {
		t.Errorf("the emptied provider mapping was not pruned:\n%s", body)
	}
}

// hasYAMLKey reports whether body carries an UNCOMMENTED key line.
func hasYAMLKey(body, key string) bool {
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimLeft(line, " \t")
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, key+":") || strings.HasPrefix(trimmed, strings.TrimSpace(key)+":") {
			return true
		}
	}
	return false
}

// TestUpdateAgentConfigLayerToggles pins ALWAYS OFF: toggles is the enabled set,
// written as a sorted set, and an empty request writes the explicit zero state.
func TestUpdateAgentConfigLayerToggles(t *testing.T) {
	home := t.TempDir()
	homeConfig(t, home)
	if err := ScaffoldAgent(home, "scout", ""); err != nil {
		t.Fatal(err)
	}
	enabled := []string{"kanban", "memory", "kanban"}
	if err := UpdateAgentConfigLayer(home, "scout", AgentConfigUpdates{Toggles: &enabled}); err != nil {
		t.Fatal(err)
	}
	lay, err := ReadAgentConfigLayer(home, "scout")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(lay.Toggles, ",") != "kanban,memory" || !lay.TogglesSet {
		t.Errorf("toggles = %v (set %v), want the sorted pair", lay.Toggles, lay.TogglesSet)
	}
	// A scaffolded agent that never enabled anything reads empty.
	if err := ScaffoldAgent(home, "quiet", ""); err != nil {
		t.Fatal(err)
	}
	quiet, err := ReadAgentConfigLayer(home, "quiet")
	if err != nil {
		t.Fatal(err)
	}
	if len(quiet.Toggles) != 0 {
		t.Errorf("a fresh agent starts with toggles %v, want none", quiet.Toggles)
	}
	empty := []string{}
	if err := UpdateAgentConfigLayer(home, "scout", AgentConfigUpdates{Toggles: &empty}); err != nil {
		t.Fatal(err)
	}
	if body := readConfigBody(t, home, "scout"); !strings.Contains(body, "toggles: []") {
		t.Errorf("an explicit zero toggle state did not render as `toggles: []`:\n%s", body)
	}
}

// TestUpdateAgentConfigLayerSkillsAllowlist pins the allowlist: names must exist.
func TestUpdateAgentConfigLayerSkillsAllowlist(t *testing.T) {
	home := t.TempDir()
	homeConfig(t, home)
	if err := ScaffoldAgent(home, "scout", ""); err != nil {
		t.Fatal(err)
	}
	seedSkill(t, filepath.Join(AgentDir(home, "scout"), "skills"), "omega-dev")
	seedSkill(t, filepath.Join(home, "skills", "shared"), "ponytail")
	allow := []string{"ponytail", "omega-dev"}
	if err := UpdateAgentConfigLayer(home, "scout", AgentConfigUpdates{SkillsAllow: &allow}); err != nil {
		t.Fatal(err)
	}
	lay, err := ReadAgentConfigLayer(home, "scout")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(lay.SkillsAllow, ",") != "omega-dev,ponytail" || !lay.SkillsAllowSet {
		t.Errorf("allowlist = %v (set %v)", lay.SkillsAllow, lay.SkillsAllowSet)
	}
	if p := loadProfile(home, "scout"); len(p.SkillsAllow) != 2 {
		t.Errorf("profile allowlist = %v", p.SkillsAllow)
	}
	empty := []string{}
	if err := UpdateAgentConfigLayer(home, "scout", AgentConfigUpdates{SkillsAllow: &empty}); err != nil {
		t.Fatal(err)
	}
	if body := readConfigBody(t, home, "scout"); !strings.Contains(body, "allow: []") {
		t.Errorf("empty allowlist did not render explicitly:\n%s", body)
	}
}

// TestInheritMaterializesACopy pins INHERIT-AS-DISABLED.
func TestInheritCopiesMemoryAndSkillsAndReadsSoulLive(t *testing.T) {
	home := t.TempDir()
	homeConfig(t, home)
	if err := ScaffoldAgent(home, "scout", ""); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, SoulFileName), []byte("main soul\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "memory.md"), []byte("main memory\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	seedSkill(t, filepath.Join(home, "skills"), "grill-me")
	// the agent's own memory must survive
	own := filepath.Join(AgentDir(home, "scout"), "memory.md")
	if err := os.WriteFile(own, []byte("agent memory\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(AgentDir(home, "scout"), SoulFileName)); !os.IsNotExist(err) {
		t.Fatal("a fresh agent already carries a soul - inherit is supposed to be off")
	}
	allow := []string{"grill-me"}
	if err := UpdateAgentConfigLayer(home, "scout", AgentConfigUpdates{
		Inherit:     &AgentInherit{Skills: true, Soul: true, Memory: true},
		SkillsAllow: &allow,
	}); err != nil {
		t.Fatal(err)
	}
	// soul is a live read, never a copy: the agent owns no soul file after the switch...
	if _, err := os.Stat(filepath.Join(AgentDir(home, "scout"), SoulFileName)); !os.IsNotExist(err) {
		t.Errorf("inherit materialized a soul copy - soul is read live from main, err %v", err)
	}
	// ...and each read answers main's text while it has none of its own.
	t.Setenv("OMEGA_HOME", home)
	if text, exists := SoulTextFor("scout"); text != "main soul" || !exists {
		t.Errorf("SoulTextFor(scout) = %q exists %v, want main's live text", text, exists)
	}
	// An edit of main's file reaches the next read, no restart.
	if err := os.WriteFile(filepath.Join(home, SoulFileName), []byte("edited soul\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if text, _ := SoulTextFor("scout"); text != "edited soul" {
		t.Errorf("SoulTextFor(scout) after the edit = %q, want the edited text", text)
	}
	// An empty own file is the agent's own, on purpose: no inherit reaches it.
	ownSoul := filepath.Join(AgentDir(home, "scout"), SoulFileName)
	if err := os.WriteFile(ownSoul, []byte("   \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if text, exists := SoulTextFor("scout"); text != "" || !exists {
		t.Errorf("SoulTextFor(scout) with an empty own file = %q exists %v, want empty and its own", text, exists)
	}
	if got, _ := os.ReadFile(own); string(got) != "agent memory\n" {
		t.Errorf("the agent's own memory.md was clobbered: %q", got)
	}
	if _, err := os.Stat(filepath.Join(AgentDir(home, "scout"), "skills", "grill-me", "SKILL.md")); err != nil {
		t.Errorf("an allowlisted main skill was not materialized: %v", err)
	}
	lay, err := ReadAgentConfigLayer(home, "scout")
	if err != nil {
		t.Fatal(err)
	}
	if !lay.Inherit.Soul || !lay.Inherit.Skills || lay.Inherit.User {
		t.Errorf("inherit block read back as %+v", lay.Inherit)
	}
}

// TestLoadHostDefinition pins the settings truth.
func TestLoadHostDefinition(t *testing.T) {
	home := t.TempDir()
	homeConfig(t, home)
	host, err := LoadHostDefinition(home)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(host.ProviderInstances, ",") != "default,home,work" {
		t.Errorf("instances = %v", host.ProviderInstances)
	}
	if host.HostEnabledModule("cron") || !host.HostEnabledModule("kanban") {
		t.Errorf("disabled modules misread: %v", host.DisabledModules)
	}
	if host.HostEnabledSkill("old-skill") {
		t.Errorf("disabled skills misread: %v", host.DisabledSkills)
	}
	legacy := t.TempDir()
	if err := WriteFileAtomic(AgentConfigPath(legacy, DefaultAgentName), []byte("disabled: [kanban, cron]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	hostLegacy, err := LoadHostDefinition(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(hostLegacy.DisabledModules, ",") != "kanban,cron" {
		t.Errorf("legacy fold = %v", hostLegacy.DisabledModules)
	}
}

// TestMalformedDisabledFoldIsLoud pins the loud parse: a fold that will not parse
// must not read as "nothing is disabled".
func TestMalformedDisabledFoldIsLoud(t *testing.T) {
	home := t.TempDir()
	body := "providers:\n  work:\n    type: openai\ndisabled:\n  modules: not-a-list\n"
	if err := WriteFileAtomic(AgentConfigPath(home, DefaultAgentName), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadHostDefinition(home); err == nil {
		t.Fatalf("a malformed disabled fold loaded as an empty fold - the subset law would validate against a phantom host")
	}
	scalar := t.TempDir()
	if err := WriteFileAtomic(AgentConfigPath(scalar, DefaultAgentName), []byte("disabled: yes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadHostDefinition(scalar); err == nil {
		t.Fatalf("a scalar disabled fold loaded as an empty fold")
	}
}

// TestSkillsAllowlistRefusesAHostDisabledSkill pins the subset law: skills bind
// exactly as toggles do. A host-disabled
// skill used to be accepted 200 into the allowlist and then silently
// dropped at wake - an enabled skill that never loads.
func TestSkillsAllowlistRefusesAHostDisabledSkill(t *testing.T) {
	home := t.TempDir()
	homeConfig(t, home) // disabled.skills: [old-skill]
	if err := ScaffoldAgent(home, "scout", ""); err != nil {
		t.Fatal(err)
	}
	// The skill is on disk and VISIBLE to the agent - the host fold is the only thing that
	// switches it off, which is exactly the pair the write lane must catch.
	seedSkill(t, filepath.Join(home, "skills", "shared"), "old-skill")
	allow := []string{"old-skill"}
	err := UpdateAgentConfigLayer(home, "scout", AgentConfigUpdates{SkillsAllow: &allow})
	var refusal *AgentConfigScaffoldError
	if !errors.As(err, &refusal) {
		t.Fatalf("host-disabled skill in the allowlist = %v, want an AgentConfigScaffoldError", err)
	}
	if !strings.Contains(refusal.Message, "subset law") {
		t.Errorf("refusal message = %q, want the subset-law wording the toggle lane uses", refusal.Message)
	}
	if body := readConfigBody(t, home, "scout"); strings.Contains(body, "old-skill") {
		t.Errorf("the refused allowlist reached disk:\n%s", body)
	}
}

// TestDeleteAgentHomeTakesTheWholeHome pins delete verb.
func TestDeleteAgentHomeTakesTheWholeHome(t *testing.T) {
	home := t.TempDir()
	homeConfig(t, home)
	if err := ScaffoldAgent(home, "scout", "probe duty"); err != nil {
		t.Fatal(err)
	}
	dir := AgentDir(home, "scout")
	// every part of the home the delete must take with it
	for _, rel := range []string{"memory.md", "user.md", SoulFileName, filepath.Join("data", "omega.db")} {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	seedSkill(t, filepath.Join(dir, "skills"), "probe")

	if err := DeleteAgentHome(home, "scout"); err != nil {
		t.Fatalf("delete scout: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("the home survived the delete (stat err = %v)", err)
	}
	for _, p := range LoadProfiles(home) {
		if p.Name == "scout" {
			t.Fatalf("a deleted agent still reads as a profile row")
		}
	}
	// The parent agents/ dir is NOT the agent's to delete - the next scaffold must land.
	if fi, err := os.Stat(filepath.Join(home, "agents")); err != nil || !fi.IsDir() {
		t.Fatalf("the agents/ root went with the home (err = %v)", err)
	}
}

// TestDeleteAgentHomeRefusals pins the verb's three refusal lanes: the
// main agent's home is the daemon's home, an absent home is not a
// no-op success, and a malformed name never becomes a path.
func TestDeleteAgentHomeRefusals(t *testing.T) {
	home := t.TempDir()
	homeConfig(t, home)
	if err := ScaffoldAgent(home, "scout", ""); err != nil {
		t.Fatal(err)
	}
	if err := DeleteAgentHome(home, DefaultAgentName); !errors.Is(err, ErrAgentHomeLocked) {
		t.Fatalf("deleting the main agent = %v, want ErrAgentHomeLocked", err)
	}
	if _, err := os.Stat(AgentConfigPath(home, DefaultAgentName)); err != nil {
		t.Fatalf("the main agent's config went missing after the refused delete: %v", err)
	}
	if err := DeleteAgentHome(home, "ghost"); !errors.Is(err, ErrAgentNotExist) {
		t.Fatalf("deleting an absent home = %v, want ErrAgentNotExist", err)
	}
	for _, bad := range []string{"../evil", "Scout", "with space", ""} {
		var refusal *AgentConfigScaffoldError
		if err := DeleteAgentHome(home, bad); !errors.As(err, &refusal) {
			t.Fatalf("deleting %q = %v, want an AgentConfigScaffoldError", bad, err)
		}
	}
	if _, err := os.Stat(AgentDir(home, "scout")); err != nil {
		t.Fatalf("a refused delete took the surviving home: %v", err)
	}
}

// TestUpdateAgentConfigLayerModeAndSwitches pins the mode and switches fields on the
// definition layer: both round-trip through the read/write lanes, land on the roster
// row, and unset cleanly.
func TestUpdateAgentConfigLayerModeAndSwitches(t *testing.T) {
	home := t.TempDir()
	homeConfig(t, home)
	if err := ScaffoldAgent(home, "scout", ""); err != nil {
		t.Fatal(err)
	}
	switches := map[string]bool{"the board": false, "memory": true}
	if err := UpdateAgentConfigLayer(home, "scout", AgentConfigUpdates{
		Mode:     strPtr(ModeOneTool),
		Switches: &switches,
	}); err != nil {
		t.Fatalf("write mode/switches: %v", err)
	}
	lay, err := ReadAgentConfigLayer(home, "scout")
	if err != nil {
		t.Fatal(err)
	}
	if !lay.Mode.Set || lay.Mode.Value != ModeOneTool || ModeOrDefault(lay.Mode.Value) != ModeOneTool {
		t.Errorf("layer mode = %+v (effective %q), want one-tool", lay.Mode, ModeOrDefault(lay.Mode.Value))
	}
	if !lay.SwitchesSet || lay.Switches["the board"] || !lay.Switches["memory"] {
		t.Errorf("layer switches = %v (set %v)", lay.Switches, lay.SwitchesSet)
	}
	p, err := LoadProfile(home, "scout")
	if err != nil {
		t.Fatal(err)
	}
	if p.Mode != ModeOneTool || p.Switches["the board"] || !p.Switches["memory"] {
		t.Errorf("roster row = mode %q switches %v", p.Mode, p.Switches)
	}
	if len(p.Features) != len(KnownFeatures) {
		t.Errorf("roster row features = %v, want every known feature", p.Features)
	}
	// An agent without the field reads normal.
	if q, _ := LoadProfile(home, DefaultAgentName); q.Mode != ModeNormal {
		t.Errorf("default agent mode with no field = %q, want normal", q.Mode)
	}

	if err := UpdateAgentConfigLayer(home, "scout", AgentConfigUpdates{
		Unset: []string{"mode", "switches.the board"},
	}); err != nil {
		t.Fatalf("unset: %v", err)
	}
	lay, err = ReadAgentConfigLayer(home, "scout")
	if err != nil {
		t.Fatal(err)
	}
	if lay.Mode.Set || ModeOrDefault(lay.Mode.Value) != ModeNormal {
		t.Errorf("mode after unset = %+v (effective %q), want absent/normal", lay.Mode, ModeOrDefault(lay.Mode.Value))
	}
	if _, ok := lay.Switches["the board"]; ok {
		t.Errorf("switches after unset still holds the board: %v", lay.Switches)
	}
	if !lay.Switches["memory"] {
		t.Errorf("unsetting one switch dropped another: %v", lay.Switches)
	}
	if err := UpdateAgentConfigLayer(home, "scout", AgentConfigUpdates{Unset: []string{"switches"}}); err != nil {
		t.Fatalf("unset switches: %v", err)
	}
	lay, err = ReadAgentConfigLayer(home, "scout")
	if err != nil {
		t.Fatal(err)
	}
	if lay.SwitchesSet || len(lay.Switches) != 0 {
		t.Errorf("switches block survived the unset: %v (set %v)", lay.Switches, lay.SwitchesSet)
	}
}

// TestUpdateAgentConfigLayerRefusesInvalidModeAndUnknownFeature pins the refusal lane:
// an invalid mode or an unknown feature name is an AgentConfigScaffoldError and nothing
// reaches the file.
func TestUpdateAgentConfigLayerRefusesInvalidModeAndUnknownFeature(t *testing.T) {
	home := t.TempDir()
	homeConfig(t, home)
	if err := ScaffoldAgent(home, "scout", ""); err != nil {
		t.Fatal(err)
	}
	before := readConfigBody(t, home, "scout")

	var refusal *AgentConfigScaffoldError
	if err := UpdateAgentConfigLayer(home, "scout", AgentConfigUpdates{Mode: strPtr("bogus")}); !errors.As(err, &refusal) {
		t.Fatalf("invalid mode error = %v, want AgentConfigScaffoldError", err)
	}
	bad := map[string]bool{"no such feature": false}
	if err := UpdateAgentConfigLayer(home, "scout", AgentConfigUpdates{Switches: &bad}); !errors.As(err, &refusal) {
		t.Fatalf("unknown feature error = %v, want AgentConfigScaffoldError", err)
	}
	if err := UpdateAgentConfigLayer(home, "scout", AgentConfigUpdates{Unset: []string{"switches.no such feature"}}); !errors.As(err, &refusal) {
		t.Fatalf("unknown unset feature error = %v, want AgentConfigScaffoldError", err)
	}
	if after := readConfigBody(t, home, "scout"); after != before {
		t.Errorf("a refused write changed the layer:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	lay, err := ReadAgentConfigLayer(home, "scout")
	if err != nil {
		t.Fatal(err)
	}
	if lay.Mode.Set || lay.SwitchesSet {
		t.Errorf("a refused write stored mode=%+v switches=%v", lay.Mode, lay.Switches)
	}
}

// TestFeatureSwitchesResolveInOrder pins the three-level resolver: the strongest level
// that names a feature decides, and a weaker level can never override a stronger one.
func TestFeatureSwitchesResolveInOrder(t *testing.T) {
	cases := []struct {
		name string
		sw   FeatureSwitches
		want bool
	}{
		{"all absent is on", FeatureSwitches{}, true},
		{
			"host off, agent and tools say on",
			FeatureSwitches{Host: map[string]bool{"memory": false}, Agent: map[string]bool{"memory": true}, Tools: map[string]bool{"memory": true}},
			false,
		},
		{
			"host on, agent says off",
			FeatureSwitches{Host: map[string]bool{"memory": true}, Agent: map[string]bool{"memory": false}},
			true,
		},
		{
			"agent off, tools say on",
			FeatureSwitches{Agent: map[string]bool{"memory": false}, Tools: map[string]bool{"memory": true}},
			false,
		},
		{
			"agent on, tools say off",
			FeatureSwitches{Agent: map[string]bool{"memory": true}, Tools: map[string]bool{"memory": false}},
			true,
		},
		{
			"tools alone say off",
			FeatureSwitches{Tools: map[string]bool{"memory": false}},
			false,
		},
	}
	for _, tc := range cases {
		if got := tc.sw.Enabled("memory"); got != tc.want {
			t.Errorf("%s: Enabled(memory) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestDeleteAgentHomeLockedKeepsTheHomeWhole pins the retry-then-name lane of the
// delete verb: a file another program holds stops the whole delete, the error names the
// file, and every file of the home stays.
func TestDeleteAgentHomeLockedKeepsTheHomeWhole(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows-only lock behavior: elsewhere an open file does not block a folder rename")
	}
	home := t.TempDir()
	homeConfig(t, home)
	if err := ScaffoldAgent(home, "scout", "probe duty"); err != nil {
		t.Fatal(err)
	}
	dir := AgentDir(home, "scout")
	held := filepath.Join(dir, "data", "omega.db")
	if err := os.MkdirAll(filepath.Dir(held), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(held, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	holder, err := os.OpenFile(held, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { holder.Close() })

	err = DeleteAgentHome(home, "scout")
	if !errors.Is(err, ErrAgentHomeInUse) {
		t.Fatalf("delete with a held file = %v, want ErrAgentHomeInUse", err)
	}
	if !strings.Contains(err.Error(), held) {
		t.Fatalf("error does not name the held file %s: %v", held, err)
	}
	for _, rel := range []string{filepath.Join("config", "config.yaml"), filepath.Join("data", "omega.db")} {
		if _, serr := os.Stat(filepath.Join(dir, rel)); serr != nil {
			t.Fatalf("%s went missing from the refused delete: %v", rel, serr)
		}
	}
	if _, lerr := LoadProfile(home, "scout"); lerr != nil {
		t.Fatalf("the agent stopped loading after a refused delete: %v", lerr)
	}
}

// TestActingModeLayerAndExistingAgents pins the acting_mode field: a layer without it
// reads act (every existing agent keeps today's behaviour), writing it leaves the
// existing mode field untouched, an invalid value is refused without a write, and unset
// removes it again.
func TestActingModeLayerAndExistingAgents(t *testing.T) {
	home := t.TempDir()
	homeConfig(t, home)
	if err := ScaffoldAgent(home, "scout", "probe duty"); err != nil {
		t.Fatal(err)
	}
	// An existing agent: a mode field only, no acting_mode.
	if err := os.WriteFile(AgentConfigPath(home, "scout"), []byte("mode: one-tool\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lay, err := ReadAgentConfigLayer(home, "scout")
	if err != nil {
		t.Fatal(err)
	}
	if lay.ActingMode.Set {
		t.Errorf("existing agent acting_mode = %+v, want absent", lay.ActingMode)
	}
	if got := ActingModeOrDefault(lay.ActingMode.Value); got != ActingAct {
		t.Errorf("existing agent acting mode = %q, want act", got)
	}
	p, err := LoadProfile(home, "scout")
	if err != nil {
		t.Fatal(err)
	}
	if p.ActingMode != ActingAct || p.Mode != ModeOneTool {
		t.Errorf("existing agent profile = acting %q mode %q, want act/one-tool", p.ActingMode, p.Mode)
	}
	// Editing another field of an existing agent leaves acting_mode absent and mode alone.
	if err := UpdateAgentConfigLayer(home, "scout", AgentConfigUpdates{Description: strPtr("night watch")}); err != nil {
		t.Fatalf("update description: %v", err)
	}
	if body := readConfigBody(t, home, "scout"); strings.Contains(body, "acting_mode") {
		t.Errorf("a description edit invented acting_mode:\n%s", body)
	}
	p, _ = LoadProfile(home, "scout")
	if p.ActingMode != ActingAct || p.Mode != ModeOneTool {
		t.Errorf("after description edit profile = acting %q mode %q, want act/one-tool", p.ActingMode, p.Mode)
	}
	// Writing acting_mode never changes what the mode field does.
	if err := UpdateAgentConfigLayer(home, "scout", AgentConfigUpdates{ActingMode: strPtr(ActingDryRun)}); err != nil {
		t.Fatalf("write acting_mode: %v", err)
	}
	lay, _ = ReadAgentConfigLayer(home, "scout")
	if !lay.ActingMode.Set || lay.ActingMode.Value != ActingDryRun {
		t.Errorf("acting_mode = %+v, want dry-run", lay.ActingMode)
	}
	if !lay.Mode.Set || lay.Mode.Value != ModeOneTool {
		t.Errorf("acting_mode write changed the mode field: %+v", lay.Mode)
	}
	p, _ = LoadProfile(home, "scout")
	if p.ActingMode != ActingDryRun || p.Mode != ModeOneTool {
		t.Errorf("profile after acting write = acting %q mode %q, want dry-run/one-tool", p.ActingMode, p.Mode)
	}
	// An invalid acting mode is refused and nothing lands on disk.
	var refusal *AgentConfigScaffoldError
	err = UpdateAgentConfigLayer(home, "scout", AgentConfigUpdates{ActingMode: strPtr("bogus")})
	if !errors.As(err, &refusal) {
		t.Fatalf("invalid acting_mode error = %v, want AgentConfigScaffoldError", err)
	}
	if body := readConfigBody(t, home, "scout"); strings.Contains(body, "bogus") || !strings.Contains(body, "acting_mode: dry-run") {
		t.Errorf("a refused acting_mode write changed the file:\n%s", body)
	}
	// unset removes the key and the agent is back to act.
	if err := UpdateAgentConfigLayer(home, "scout", AgentConfigUpdates{Unset: []string{"acting_mode"}}); err != nil {
		t.Fatalf("unset acting_mode: %v", err)
	}
	lay, _ = ReadAgentConfigLayer(home, "scout")
	if lay.ActingMode.Set || ActingModeOrDefault(lay.ActingMode.Value) != ActingAct {
		t.Errorf("acting_mode after unset = %+v, want absent/act", lay.ActingMode)
	}
	// main's home config without acting_mode reads act too.
	q, err := LoadProfile(home, DefaultAgentName)
	if err != nil {
		t.Fatal(err)
	}
	if q.ActingMode != ActingAct {
		t.Errorf("default agent absent acting_mode = %q, want act", q.ActingMode)
	}
}
