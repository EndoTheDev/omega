package approval

import (
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// stubLoggerPlugin offers the logger seam the mount reads.
type stubLoggerPlugin struct{}

func (stubLoggerPlugin) Name() string       { return "logging" }
func (stubLoggerPlugin) Provides() []string { return []string{"logger"} }
func (stubLoggerPlugin) Requires() []string { return nil }
func (stubLoggerPlugin) MountWithAPI(ctx *core.Context, api *agent.ExtensionAPI) error {
	return api.Offer("logger", stubLogger{})
}

type stubLogger struct{}

func (stubLogger) Printf(format string, args ...any) {}
func (stubLogger) Warnf(format string, args ...any)  {}
func (stubLogger) Errorf(format string, args ...any) {}
func (stubLogger) Close() error                      { return nil }

// TestMountRegistersNoPromptSection pins where the model reads the gate: in the tool's
// own error at the moment a call is refused, never in a prompt section. The mount offers
// the gate and registers no sectioner.
func TestMountRegistersNoPromptSection(t *testing.T) {
	ctx := &core.Context{}
	guard := mountPlugin{cfg: Default()}
	if _, err := agent.MountAllAPI([]agent.Plugin{stubLoggerPlugin{}, guard}, ctx, nil, nil); err != nil {
		t.Fatalf("api mount: %v", err)
	}
	if ctx.Services().Resolve("approvals") == nil {
		t.Fatal("the approval guard part did not mount: no approvals offer")
	}
	if len(ctx.PromptSectioners) != 0 {
		t.Fatalf("prompt sectioners = %d, want none: the gate teaches the model through its refusal text", len(ctx.PromptSectioners))
	}
}

// mountPlugin mounts the guard the way the trust plugin does: one Mount call.
type mountPlugin struct{ cfg Config }

func (mountPlugin) Name() string       { return "trust" }
func (mountPlugin) Provides() []string { return []string{"approvals"} }
func (mountPlugin) Requires() []string { return nil }
func (p mountPlugin) MountWithAPI(ctx *core.Context, api *agent.ExtensionAPI) error {
	_, err := Mount(ctx, api, p.cfg)
	return err
}

// TestDeniedCardTellsTheAgentNotToRetry pins the refusal the model reads: a card the human
// denies comes back as "approval denied, command not executed" with the step and the
// reason, and the do-not-retry line rides the same error.
func TestDeniedCardTellsTheAgentNotToRetry(t *testing.T) {
	g := newTestGate(t, ModeManual)
	g.verdicts = func() verdictHub { return &fakeVerdicts{answers: core.QuestionAnswer{OptionIndex: 2, Option: "deny"}} }
	_, err := g.Gate(interactiveCtx(), "shell.run", map[string]any{"command": "rm note.md"})
	if err == nil {
		t.Fatal("a denied card ran the command")
	}
	if !strings.HasPrefix(err.Error(), "approval denied, command not executed") {
		t.Fatalf("denial = %q, want it to open with the denied text", err.Error())
	}
	if !strings.Contains(err.Error(), "do not retry the identical command") {
		t.Fatalf("denial = %q, want the do-not-retry line", err.Error())
	}
}
