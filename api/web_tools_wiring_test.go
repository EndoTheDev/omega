package api

// TestServerMountCarriesNoTools, the shell half of the ownership move.

import (
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// TestServerMountCarriesNoTools verifies the API server mounts zero tools. The
// web.search/web.fetch pair moved to its own toggleable module (harness/web), which is
// the tool's tenant; the server is always on and owns no model-facing surface.
func TestServerMountCarriesNoTools(t *testing.T) {
	p := NewPlugin()
	ctx := &core.Context{Configs: map[string]any{"server": Config{Port: 1}}}
	if _, err := agent.MountAllAPI([]agent.Plugin{p}, ctx, nil, nil); err != nil {
		t.Fatalf("api mount failed: %v", err)
	}
	if len(ctx.ToolProviders) != 0 {
		t.Fatalf("expected 0 tool providers, got %d", len(ctx.ToolProviders))
	}
	for _, info := range ctx.Inventory() {
		if info.Name == "server" && info.Tools != 0 {
			t.Fatalf("server row carries %d tools, want 0", info.Tools)
		}
	}
	if _, toggleable := agent.Plugin(p).(agent.Toggleable); toggleable {
		t.Error("the server must stay always on (not Toggleable)")
	}
}
