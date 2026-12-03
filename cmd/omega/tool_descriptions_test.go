package main

// tool_descriptions_test.go: the per-agent tool description overrides. Three legs: the agent
// layer carries the map to THIS agent only, the map reaches the provider manifest the model
// reads, and the write doors (the agents PUT and the agent-side tools.describe entry) land in
// the same config file.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/loop"
	"github.com/EndoTheDev/omega/agent/testutil"
	"github.com/EndoTheDev/omega/core"
	"gopkg.in/yaml.v3"
)

// manifestProvider records the tools[] block of the Stream call it is handed - the exact wire
// shape toolSchemas builds - and replays a scripted stream so the run ends.
type manifestProvider struct {
	*testutil.Fake[agent.Provider]
	mu   sync.Mutex
	last []core.ToolSchema
}

func (p *manifestProvider) Stream(ctx context.Context, messages []core.Message, tools []core.ToolSchema) <-chan core.ProviderStreamEvent {
	p.mu.Lock()
	p.last = append([]core.ToolSchema(nil), tools...)
	p.mu.Unlock()
	return p.Fake.Stream(ctx, messages, tools)
}

// runManifest drives a real run through the real loop and returns the wire manifest.
func runManifest(t *testing.T, overrides map[string]string) []core.ToolSchema {
	t.Helper()
	prov := &manifestProvider{Fake: testutil.New[agent.Provider]("probe",
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"})}
	ag := agent.NewAgent(prov, map[string]core.Tool{
		"files.read":  {Description: "registered read text"},
		"files.write": {Description: "registered write text"},
	}, 0)
	ag.SetLoopProvider(loop.Loop{})
	ag.SetToolDescriptions(overrides)
	ag.SetCWD(t.TempDir())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range ag.Run(context.Background(), []core.Message{core.NewUser("go")}, nil) {
		}
	}()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("run did not finish")
	}
	prov.mu.Lock()
	defer prov.mu.Unlock()
	if prov.last == nil {
		t.Fatal("the provider saw no tools[] block")
	}
	return prov.last
}

// descriptionOf reads one name out of a captured manifest.
func descriptionOf(t *testing.T, manifest []core.ToolSchema, name string) string {
	t.Helper()
	for _, schema := range manifest {
		if schema.Name == name {
			return schema.Description
		}
	}
	t.Fatalf("manifest carries no %q: %v", name, manifest)
	return ""
}

func dumpManifest(t *testing.T, label string, manifest []core.ToolSchema) {
	t.Helper()
	var sb strings.Builder
	sb.WriteString(label + " manifest:\n")
	for _, schema := range manifest {
		sb.WriteString("  " + schema.Name + " -> " + schema.Description + "\n")
	}
	t.Log(sb.String())
}

// TestToolDescriptionOverrideReachesTheManifest is the wire leg: a mapped description is the
// text the provider receives, an unmapped tool keeps its registered text, and the registry the
// caller still owns is never mutated.
func TestToolDescriptionOverrideReachesTheManifest(t *testing.T) {
	registry := map[string]core.Tool{
		"files.read":  {Description: "registered read text"},
		"files.write": {Description: "registered write text"},
	}
	before := runManifest(t, nil)
	after := runManifest(t, map[string]string{"files.read": "the agent's own read text"})

	if got := descriptionOf(t, before, "files.read"); got != "registered read text" {
		t.Fatalf("before override: files.read = %q, want the registered text", got)
	}
	if got := descriptionOf(t, after, "files.read"); got != "the agent's own read text" {
		t.Fatalf("after override: files.read = %q, want the mapped text", got)
	}
	if got := descriptionOf(t, after, "files.write"); got != "registered write text" {
		t.Fatalf("unmapped tool lost its registered text: %q", got)
	}
	if registry["files.read"].Description != "registered read text" {
		t.Fatal("the override mutated the caller's registry map")
	}
	dumpManifest(t, "before (registered texts)", before)
	dumpManifest(t, "after (files.read overridden)", after)
}

// TestToolDescriptionsRideTheAgentLayerPerAgent is the config leg: the map lands through the
// agent's config.yaml layer and only that agent's manifest changes. The home agent keeps the
// registered text because its config never named the map.
func TestToolDescriptionsRideTheAgentLayerPerAgent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	if err := agent.ScaffoldAgent(home, "scout", "probe duty"); err != nil {
		t.Fatal(err)
	}
	layer := "tool_descriptions:\n  files.read: \"scout reads a file and returns its body\"\n"
	if err := os.WriteFile(agent.AgentConfigPath(home, "scout"), []byte(layer), 0o644); err != nil {
		t.Fatal(err)
	}
	mainCfg := agentLayerBase()
	if err := resolveHomePaths(&mainCfg); err != nil {
		t.Fatal(err)
	}
	// The home map is what LoadConfig populated; the scout layer overlays onto it. Merge is
	// the law: a home-only entry survives into the scout manifest, and a name both maps
	// carry takes the layer text.
	scoutCfg := agentLayerBase()
	scoutCfg.ToolDescriptions = map[string]string{"files.write": "home write text"}
	if err := resolveHomePaths(&scoutCfg); err != nil {
		t.Fatal(err)
	}
	if err := ApplyAgentLayer(&scoutCfg, home, "scout"); err != nil {
		t.Fatalf("apply layer: %v", err)
	}
	if got := scoutCfg.ToolDescriptions["files.read"]; got != "scout reads a file and returns its body" {
		t.Fatalf("scout layer map = %q, want the mapped text", got)
	}
	if got := scoutCfg.ToolDescriptions["files.write"]; got != "home write text" {
		t.Fatalf("the layer dropped an inherited entry: files.write = %q, want the home text", got)
	}
	if len(mainCfg.ToolDescriptions) != 0 {
		t.Fatalf("the agent layer leaked into the home config: %v", mainCfg.ToolDescriptions)
	}

	homeManifest := runManifest(t, mainCfg.ToolDescriptions)
	scoutManifest := runManifest(t, scoutCfg.ToolDescriptions)
	if got := descriptionOf(t, homeManifest, "files.read"); got != "registered read text" {
		t.Fatalf("home agent files.read = %q, want the registered text", got)
	}
	if got := descriptionOf(t, scoutManifest, "files.read"); got != "scout reads a file and returns its body" {
		t.Fatalf("scout files.read = %q, want the layer text", got)
	}
	if got := descriptionOf(t, scoutManifest, "files.write"); got != "home write text" {
		t.Fatalf("scout files.write = %q, want the inherited home text", got)
	}
	dumpManifest(t, "home agent (no map)", homeManifest)
	dumpManifest(t, "scout (agent layer map)", scoutManifest)
}

// TestAgentConfigUpdateWritesTheMap is the user write door: the same PUT /agents/{name} field
// set that carries every other agent field writes and clears tool_descriptions, and the file
// round-trips through the layer read.
func TestAgentConfigUpdateWritesTheMap(t *testing.T) {
	home := t.TempDir()
	if err := agent.ScaffoldAgent(home, "scout", "probe duty"); err != nil {
		t.Fatal(err)
	}
	values := map[string]string{"files.read": "one", "shell.run": "two"}
	if err := agent.UpdateAgentConfigLayer(home, "scout", agent.AgentConfigUpdates{ToolDescriptions: &values}); err != nil {
		t.Fatalf("write map: %v", err)
	}
	cfg := agentLayerBase()
	if err := resolveHomePaths(&cfg); err != nil {
		t.Fatal(err)
	}
	if err := ApplyAgentLayer(&cfg, home, "scout"); err != nil {
		t.Fatalf("apply layer: %v", err)
	}
	if cfg.ToolDescriptions["files.read"] != "one" || cfg.ToolDescriptions["shell.run"] != "two" {
		t.Fatalf("map after write = %v", cfg.ToolDescriptions)
	}

	// unset one entry: exactly that key goes, its sibling stays.
	if err := agent.UpdateAgentConfigLayer(home, "scout", agent.AgentConfigUpdates{Unset: []string{"tool_descriptions.files.read"}}); err != nil {
		t.Fatalf("unset one: %v", err)
	}
	data, err := os.ReadFile(agent.AgentConfigPath(home, "scout"))
	if err != nil {
		t.Fatal(err)
	}
	var raw struct {
		ToolDescriptions map[string]string `yaml:"tool_descriptions"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw.ToolDescriptions["files.read"]; ok {
		t.Fatalf("unset left the entry behind: %v", raw.ToolDescriptions)
	}
	if raw.ToolDescriptions["shell.run"] != "two" {
		t.Fatalf("unset took its sibling too: %v", raw.ToolDescriptions)
	}

	// the whole-map unset clears the block.
	if err := agent.UpdateAgentConfigLayer(home, "scout", agent.AgentConfigUpdates{Unset: []string{"tool_descriptions"}}); err != nil {
		t.Fatalf("unset block: %v", err)
	}
	data, err = os.ReadFile(agent.AgentConfigPath(home, "scout"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "tool_descriptions") {
		t.Fatalf("whole-map unset left the block:\n%s", data)
	}
}

// TestSetToolDescriptionKeepsTheRestOfTheFile is the agent-side door: one entry, written into
// whichever config owns the agent (the home config for the default agent), comments intact.
func TestSetToolDescriptionKeepsTheRestOfTheFile(t *testing.T) {
	home := t.TempDir()
	cfgPath := filepath.Join(home, "config", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	original := "# hand-owned home config\nprovider:\n  model_name: glm-5.3\n"
	if err := os.WriteFile(cfgPath, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := agent.SetToolDescription(home, agent.DefaultAgentName, "files.read", "home read text"); err != nil {
		t.Fatalf("set description: %v", err)
	}
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "# hand-owned home config") {
		t.Fatalf("the node write dropped the file's comment:\n%s", data)
	}
	var raw struct {
		Provider         map[string]any    `yaml:"provider"`
		ToolDescriptions map[string]string `yaml:"tool_descriptions"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if raw.ToolDescriptions["files.read"] != "home read text" {
		t.Fatalf("entry not written: %v", raw.ToolDescriptions)
	}
	if raw.Provider["model_name"] != "glm-5.3" {
		t.Fatalf("neighbouring key lost: %v", raw.Provider)
	}
	// a second write adds a second entry, keeping the first.
	if err := agent.SetToolDescription(home, agent.DefaultAgentName, "shell.run", "home shell text"); err != nil {
		t.Fatalf("second set: %v", err)
	}
	if err := yaml.Unmarshal(mustRead(t, cfgPath), &raw); err != nil {
		t.Fatal(err)
	}
	if raw.ToolDescriptions["files.read"] != "home read text" || raw.ToolDescriptions["shell.run"] != "home shell text" {
		t.Fatalf("second write lost a sibling: %v", raw.ToolDescriptions)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
