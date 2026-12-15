package cron

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/loop"
	"github.com/EndoTheDev/omega/agent/testutil"
	"github.com/EndoTheDev/omega/core"
)

// TestCronReportSaysAPersonWasNeededOnGateRefusal: the approval gate's refusal is a
// normal tool step; when it lands in a scheduled turn, the job's delivered report says
// that a person was needed.
func TestCronReportSaysAPersonWasNeededOnGateRefusal(t *testing.T) {
	r := newTestRunner(t, t.TempDir(), Job{Name: "gate", Schedule: "0 8 * * *", Prompt: "do work", Deliver: "none"})
	ctx := &core.Context{}
	r.ctx = ctx
	ctx.ApplyOffer("store", "store", &fakeStore{})

	script := []core.ProviderStreamEvent{
		core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "denied"}},
		core.StreamEnd{Type: "stream_end", FinishReason: "tool_calls"},
	}
	final := []core.ProviderStreamEvent{
		core.ResponseChunk{Type: "response_chunk", Content: "the job could not run"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	}
	prov := testutil.NewScripts[agent.Provider]("test", script, final)
	r.ag = agent.NewAgent(prov, map[string]core.Tool{
		"denied": {
			Description: "refuses like the approval gate",
			Run: func(context.Context, map[string]any) (string, error) {
				return "", fmt.Errorf("approval escalated, command not executed - a person was needed (manual_mode): manual approval: shell command flagged (file-writes); command: rm notes.md")
			},
		},
	}, 0)
	r.ag.SetLoopProvider(loop.Loop{})

	got, err := r.agentTurn(context.Background(), "sess-gate", r.jobsSnapshot()[0], "do work")
	if err != nil {
		t.Fatalf("agentTurn: %v", err)
	}
	if !strings.Contains(got, "the job could not run") {
		t.Fatalf("the agent's own report was lost: %q", got)
	}
	if !strings.Contains(got, "A person was needed") {
		t.Fatalf("the delivered report does not say that a person was needed: %q", got)
	}
}

func TestPersonNeededReport(t *testing.T) {
	if got := personNeededReport(""); got != "A person was needed to approve a command; it was not executed." {
		t.Fatalf("empty report = %q", got)
	}
	got := personNeededReport("did what it could\n")
	if !strings.HasPrefix(got, "did what it could\n\n") || !strings.Contains(got, "A person was needed") {
		t.Fatalf("report = %q", got)
	}
}
