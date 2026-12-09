package verdict

import (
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
	if len(ctx.PromptSectioners) != 1 {
		t.Fatalf("prompt sectioners = %d, want the Verdict Cards contributor", len(ctx.PromptSectioners))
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

// TestPromptSectionObeysTheFold pins the prose law: the Verdict Cards section is the
// verdict.request tool's contract, so a fold that switches that tool off takes the
// contract with it - the model must not be taught a card it cannot raise.
func TestPromptSectionObeysTheFold(t *testing.T) {
	s := &verdictSectioner{hub: NewHub(nil, nil)}

	on := s.PromptSections(core.PromptBuildOptions{})
	if len(on) != 1 || on[0].Title != "Verdict Cards" {
		t.Fatalf("unfolded: sections = %+v, want one Verdict Cards", on)
	}

	off := s.PromptSections(core.PromptBuildOptions{DisabledTools: []string{"verdict.request"}})
	if len(off) != 0 {
		t.Fatalf("verdict.request folded: sections = %+v, want none", off)
	}

	// A fold that names other tools leaves the section alone.
	other := s.PromptSections(core.PromptBuildOptions{DisabledTools: []string{"shell.run", "files.read"}})
	if len(other) != 1 || other[0].Title != "Verdict Cards" {
		t.Fatalf("other tools folded: sections = %+v, want Verdict Cards kept", other)
	}
}
