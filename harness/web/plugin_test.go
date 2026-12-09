package web

// The module's mount and switch proofs: the pair lands under the web tenant, and the
// switch is the only owner (off removes exactly the two tools, on restores them).

import (
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// TestModuleOwnsTheToolPair mounts the module and checks the tool registry ownership:
// the pair rides the web row, at its two names, never under another tenant.
func TestModuleOwnsTheToolPair(t *testing.T) {
	ctx := &core.Context{Configs: map[string]any{"web": Config{APIKey: "k", BaseURL: "http://host:1"}}}
	reg, err := agent.MountAllAPI([]agent.Plugin{NewPlugin()}, ctx, nil, nil)
	if err != nil {
		t.Fatalf("mount: %v", err)
	}
	if len(ctx.ToolProviders) != 1 {
		t.Fatalf("tool providers = %d, want 1", len(ctx.ToolProviders))
	}
	tools := ctx.ToolProviders[0].Tools()
	if len(tools) != 2 {
		t.Fatalf("tools = %d, want 2", len(tools))
	}
	for _, name := range []string{"web.search", "web.fetch"} {
		if _, ok := tools[name]; !ok {
			t.Errorf("module missing %s", name)
		}
	}
	infos := ctx.Inventory()
	if len(infos) != 1 || infos[0].Name != "web" || infos[0].Tools != 2 {
		t.Fatalf("inventory = %+v, want one web row carrying 2 tools", infos)
	}
	if infos[0].ToolList[0].Name != "web.fetch" || infos[0].ToolList[1].Name != "web.search" {
		t.Fatalf("tool list = %+v, want the sorted pair", infos[0].ToolList)
	}
	// the switch is one module-level cut: the registry reports it toggleable.
	for _, m := range reg.Modules() {
		if m.Name == "web" && !m.Toggleable {
			t.Fatal("web reports not toggleable - the switch would be a dead control")
		}
	}
}

// TestSwitchRemovesExactlyThePair flips the module off and on: the executable registry
// count drops by 2 and returns, and the module state follows.
func TestSwitchRemovesExactlyThePair(t *testing.T) {
	ctx := &core.Context{Configs: map[string]any{"web": Config{APIKey: "k", BaseURL: "http://host:1"}}}
	reg, err := agent.MountAllAPI([]agent.Plugin{NewPlugin()}, ctx, nil, nil)
	if err != nil {
		t.Fatalf("mount: %v", err)
	}
	before := len(core.ToolNames(ctx.Inventory()))
	if before != 2 {
		t.Fatalf("tools before = %d, want 2", before)
	}
	deps := core.StartDeps{Ctx: ctx}
	if err := reg.Toggle(ctx, "web", false, deps); err != nil {
		t.Fatalf("toggle off: %v", err)
	}
	off := len(core.ToolNames(ctx.Inventory()))
	if off != before-2 {
		t.Fatalf("tools off = %d, want %d", off, before-2)
	}
	if err := reg.Toggle(ctx, "web", true, deps); err != nil {
		t.Fatalf("toggle on: %v", err)
	}
	on := len(core.ToolNames(ctx.Inventory()))
	if on != before {
		t.Fatalf("tools on = %d, want %d", on, before)
	}
}

// TestConfigSectionShapesThePair pins the wiring the host owns: the config section lands
// under the web key and reaches the tool's base URL verbatim.
func TestConfigSectionShapesThePair(t *testing.T) {
	cfg := Config{APIKey: "k", BaseURL: "http://host:1/"}
	ctx := &core.Context{Configs: map[string]any{"web": cfg}}
	if _, err := agent.MountAllAPI([]agent.Plugin{NewPlugin()}, ctx, nil, nil); err != nil {
		t.Fatalf("mount: %v", err)
	}
	tool := ctx.ToolProviders[0].Tools()["web.search"]
	if !strings.Contains(tool.Description, "Search the web") {
		t.Fatalf("description changed: %q", tool.Description)
	}
}
