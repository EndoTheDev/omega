package agent

import (
	"context"
	"testing"

	"github.com/EndoTheDev/omega/core"
)

// TestActingModeDefaultsToActAndDoesNotTouchMode pins the acting mode ride on the agent:
// an agent with no acting mode runs as today (act), the acting mode reaches the loop, and
// setting it never changes what the existing mode field (normal | one-tool) does.
func TestActingModeDefaultsToActAndDoesNotTouchMode(t *testing.T) {
	ag := NewAgent(NewFakeProvider("fake"), nil, 0)
	loop := &modeCaptureLoop{}
	ag.SetLoopProvider(loop)
	if ag.ActingMode() != ActingAct {
		t.Fatalf("a fresh agent's acting mode = %q, want act", ag.ActingMode())
	}

	ag.SetMode(ModeOneTool)
	collect(t, ag.Run(context.Background(), []core.Message{core.NewUser("hi")}, nil))
	if loop.mode != ModeOneTool || loop.acting != ActingAct {
		t.Fatalf("run with no acting mode = mode %q acting %q, want one-tool/act", loop.mode, loop.acting)
	}

	// The acting mode is a second field: changing it leaves the one-tool cut's input alone.
	ag.SetActingMode(ActingDryRun)
	if ag.Mode() != ModeOneTool {
		t.Fatalf("SetActingMode changed Mode() to %q, want one-tool", ag.Mode())
	}
	collect(t, ag.Run(context.Background(), []core.Message{core.NewUser("hi")}, nil))
	if loop.mode != ModeOneTool || loop.acting != ActingDryRun {
		t.Fatalf("run = mode %q acting %q, want one-tool/dry-run", loop.mode, loop.acting)
	}

	// An empty value is act again.
	ag.SetActingMode("")
	if ag.ActingMode() != ActingAct {
		t.Errorf("empty acting mode = %q, want act", ag.ActingMode())
	}
}

// TestNewFromContextCarriesActingMode pins the host stamp: the Context's acting mode
// reaches the agent built from it, and an absent one is act.
func TestNewFromContextCarriesActingMode(t *testing.T) {
	one := NewFromContext(&Context{AgentActingMode: ActingExplainOnly}, AgentOptions{})
	if one.ActingMode() != ActingExplainOnly {
		t.Errorf("Context AgentActingMode explain-only -> agent acting %q", one.ActingMode())
	}
	absent := NewFromContext(&Context{}, AgentOptions{})
	if absent.ActingMode() != ActingAct {
		t.Errorf("absent Context AgentActingMode -> agent acting %q, want act", absent.ActingMode())
	}
}
