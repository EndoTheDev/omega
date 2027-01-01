package verdict

import (
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

type stubLogger struct{}

func (stubLogger) Printf(format string, args ...any) {}
func (stubLogger) Warnf(format string, args ...any)  {}
func (stubLogger) Errorf(format string, args ...any) {}
func (stubLogger) Close() error                      { return nil }

type stubLoggerPlugin struct{}

func (stubLoggerPlugin) Name() string       { return "logging" }
func (stubLoggerPlugin) Provides() []string { return []string{"logger"} }
func (stubLoggerPlugin) Requires() []string { return nil }
func (stubLoggerPlugin) MountWithAPI(ctx *core.Context, api *agent.ExtensionAPI) error {
	ctx.ApplyOffer("logger", "logging", stubLogger{})
	return nil
}

// mountPlugin mounts the verdict part the way the trust plugin does: one Mount call, on the
// trust tenant.
type mountPlugin struct {
	hub *Hub
	cfg Config
}

var _ agent.Plugin = (*mountPlugin)(nil)

func (p *mountPlugin) Name() string       { return "trust" }
func (p *mountPlugin) Provides() []string { return []string{"verdicts"} }
func (p *mountPlugin) Requires() []string { return nil }
func (p *mountPlugin) MountWithAPI(ctx *core.Context, api *agent.ExtensionAPI) error {
	h, err := Mount(ctx, api, p.cfg)
	p.hub = h
	return err
}

func TestMountWithAPIShape(t *testing.T) {
	p := &mountPlugin{}
	ctx := &core.Context{}
	if _, err := agent.MountAllAPI([]agent.Plugin{stubLoggerPlugin{}, p}, ctx, nil, nil); err != nil {
		t.Fatalf("api mount: %v", err)
	}
	if p.hub == nil {
		t.Fatal("the hub was not built")
	}
	if ctx.Services().Resolve("verdicts") == nil {
		t.Fatal("seam mismatch: the verdicts offer is nil after the api mount")
	}
	names := map[string]int{}
	for _, tp := range ctx.ToolProviders {
		for name := range tp.Tools() {
			names[name]++
		}
	}
	if len(names) != 1 || names["verdict.request"] != 1 {
		t.Fatalf("tool registry = %v, want {verdict.request: 1}", names)
	}
	if len(ctx.PromptSectioners) != 0 {
		t.Fatalf("prompt sectioners = %d, want none: the card's contract is the tool's own description", len(ctx.PromptSectioners))
	}
}

// TestMountOwnsTheToolAsTrust pins the merged ownership: the tool name stays verdict.request
// while the offering module is trust, the row the /tool-registry switch reads.
func TestMountOwnsTheToolAsTrust(t *testing.T) {
	p := &mountPlugin{}
	ctx := &core.Context{}
	if _, err := agent.MountAllAPI([]agent.Plugin{stubLoggerPlugin{}, p}, ctx, nil, nil); err != nil {
		t.Fatalf("api mount: %v", err)
	}
	for _, tp := range ctx.ToolProviders {
		mp, ok := tp.(agent.ModuleToolProvider)
		if !ok {
			continue
		}
		if _, has := tp.Tools()["verdict.request"]; has && mp.Module() != "trust" {
			t.Fatalf("verdict.request owner = %q, want trust", mp.Module())
		}
	}
}

// TestMountNamesNoPromptSection pins where the model reads the card's contract: the
// verdict.request tool's own description, never a prompt section. A fold that switches
// the tool off takes the contract with it, because the tool carries it.
func TestMountNamesNoPromptSection(t *testing.T) {
	p := &mountPlugin{}
	ctx := &core.Context{}
	if _, err := agent.MountAllAPI([]agent.Plugin{stubLoggerPlugin{}, p}, ctx, nil, nil); err != nil {
		t.Fatalf("api mount: %v", err)
	}
	for _, tp := range ctx.ToolProviders {
		tool, has := tp.Tools()["verdict.request"]
		if !has {
			continue
		}
		for _, want := range []string{"ask when you cannot proceed without them", "BLOCKS the turn", "{verdict:\"expired\"}"} {
			if !strings.Contains(tool.Description, want) {
				t.Errorf("verdict.request description missing %q:\n%s", want, tool.Description)
			}
		}
		return
	}
	t.Fatal("verdict.request is not on the registry")
}
