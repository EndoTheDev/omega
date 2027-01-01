package trust

import (
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/trust/verdict"
)

type stubLogger struct{}

func (stubLogger) Printf(format string, args ...any) {}
func (stubLogger) Warnf(format string, args ...any)  {}
func (stubLogger) Errorf(format string, args ...any) {}
func (stubLogger) Close() error                      { return nil }

type seamPlugin struct {
	name string
	key  string
	svc  any
}

func (p seamPlugin) Name() string       { return p.name }
func (p seamPlugin) Provides() []string { return []string{p.key} }
func (p seamPlugin) Requires() []string { return nil }
func (p seamPlugin) MountWithAPI(ctx *core.Context, api *agent.ExtensionAPI) error {
	return api.Offer(p.key, p.svc)
}

func mountAll(t *testing.T) (*agent.Registry, *core.Context) {
	t.Helper()
	ctx := &core.Context{Configs: map[string]any{"trust": Default()}}
	reg, err := agent.MountAllAPI([]agent.Plugin{
		NewPlugin(),
		seamPlugin{name: "logging", key: "logger", svc: stubLogger{}},
		seamPlugin{name: "store", key: "store", svc: stubStore{}},
	}, ctx, nil, nil)
	if err != nil {
		t.Fatalf("api mount: %v", err)
	}
	return reg, ctx
}

// stubStore carries the store face without a store: every method rides the nil embedded
// interface and is never called by these mount-shape tests.
type stubStore struct{ agent.StoreProvider }

var _ agent.StoreProvider = stubStore{}

// TestMountWithAPIShape pins the merged mount: one plugin, three parts - the gate seam plus
// the guard seam and the cards seam, and the cards' tool. The prompt carries no trust
// section: the gate's rule is read in the tool's own error and the intent field's help, the
// card's contract in the verdict tool's own description.
func TestMountWithAPIShape(t *testing.T) {
	p := NewPlugin()
	ctx := &core.Context{}
	plugins := []agent.Plugin{
		seamPlugin{name: "logging", key: "logger", svc: stubLogger{}},
		seamPlugin{name: "store", key: "store", svc: stubStore{}},
		p,
	}
	if _, err := agent.MountAllAPI(plugins, ctx, nil, nil); err != nil {
		t.Fatalf("api mount: %v", err)
	}
	if ctx.Services().Resolve("trust") == nil {
		t.Fatal("seam mismatch: the trust offer is nil after the api mount")
	}
	if _, ok := ctx.Services().Resolve("trust").(*Provider); !ok {
		t.Fatal("unexpected trust seam implementation")
	}
	if ctx.Services().Resolve("verdicts") == nil {
		t.Fatal("the verdict cards part did not mount: no verdicts offer")
	}
	if ctx.Services().Resolve("approvals") == nil {
		t.Fatal("the approval guard part did not mount: no approvals offer")
	}
	names := map[string]bool{}
	for _, tp := range ctx.ToolProviders {
		for name := range tp.Tools() {
			names[name] = true
		}
	}
	if !names["verdict.request"] || len(names) != 1 {
		t.Fatalf("tools = %v, want exactly verdict.request", names)
	}
	if len(ctx.PromptSectioners) != 0 {
		t.Fatalf("prompt sectioners = %d, want none: the trust capsule teaches the model through its tools", len(ctx.PromptSectioners))
	}
}

// TestDefaultIsOneSwitch pins the module's floor: the manual guard and the hub's documented
// default timer, so a host that routes no section behaves like the shipped config.
func TestDefaultIsOneSwitch(t *testing.T) {
	d := Default()
	if d.Approval.NormalizedMode() != "manual" {
		t.Fatalf("default approval mode = %q, want manual", d.Approval.NormalizedMode())
	}
	if got, want := d.Verdict.TimeoutSeconds, int(verdict.DefaultTimeout.Seconds()); got != want {
		t.Fatalf("default verdict timer = %ds, want the hub's %v", got, verdict.DefaultTimeout)
	}
}
