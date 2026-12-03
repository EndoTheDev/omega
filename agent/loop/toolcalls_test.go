package loop

// The toolcalls surface, driven end to end through the loop: a flip answers with the ack
// (call id, owning tool, the one guidance line) on the wire and never persists it, and the
// turn preamble counts the async lane only while something runs.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/testutil"
	"github.com/EndoTheDev/omega/core"
)

// TestLoopFlipAckShape drives one turn with an inline call beside an immediate-yield
// call: the flipped call answers with the fixed-format ack, the ack rides the next turn's
// wire (the turn continues on the inline half), the preamble names the running call, and
// nothing of the ack is persisted - the settled result takes that slot instead.
func TestLoopFlipAckShape(t *testing.T) {
	provider := testutil.NewScripts[agent.Provider]("test",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "quick", Arguments: map[string]any{}}},
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c2", Name: "later", Arguments: map[string]any{}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "ok"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	ledger := agent.NewMemYieldLedger()
	board := agent.NewYieldBoard(ledger)
	rec := &wakeRecorder{}
	sink := &memSink{}
	opts := agent.LoopOptions{
		Provider: provider,
		Messages: []core.Message{core.NewUser("go")},
		Tools: map[string]core.Tool{
			"quick": {
				Description: "answers inline",
				Run:         func(context.Context, map[string]any) (string, error) { return "now", nil },
			},
			"later": {
				Description: "answers later",
				Yield:       true,
				Run:         func(context.Context, map[string]any) (string, error) { return "later:done", nil },
			},
		},
		YieldLedger: ledger,
		YieldBoard:  board,
		YieldWake:   rec.add,
	}
	ctx := agent.WithTurnSink(agent.WithSessionID(context.Background(), "s1"), sink)
	_, end := runLoop(t, ctx, opts)
	if end.finish != "stop" || end.turns != 2 {
		t.Fatalf("end = %+v, want stop after 2 turns (the inline half kept the turn alive)", end)
	}
	if provider.Calls() != 2 {
		t.Fatalf("provider calls = %d, want 2", provider.Calls())
	}

	ack, preamble := "", ""
	for _, m := range provider.LastMessages {
		switch v := m.(type) {
		case core.ToolResult:
			if v.ToolCallID == "c2" {
				ack = v.Content
			}
		case core.System:
			preamble = v.Content
		}
	}
	for _, want := range []string{
		"[pending: later",
		"call_id=c2",
		"toolcalls.wait",
		"toolcalls.get",
		"toolcalls.list",
		"Do NOT re-run, re-dispatch, or work around it",
	} {
		if !strings.Contains(ack, want) {
			t.Errorf("ack lost %q: %q", want, ack)
		}
	}
	if preamble != "1 tool call running, 0 settled since last turn." {
		t.Errorf("preamble = %q, want the running-lane line", preamble)
	}
	for _, m := range sink.msgs {
		if tr, ok := m.(core.ToolResult); ok && tr.ToolCallID == "c2" {
			t.Errorf("the ack was persisted - a settled call would then carry two answers: %q", tr.Content)
		}
	}

	waitForWakes(t, rec, 1)
	if res := rec.snapshot()[0]; res.ToolCallID != "c2" || res.Content != "later:done" {
		t.Errorf("wake = %+v, want the one c2 result", res)
	}
	if left := ledger.All(); len(left) != 0 {
		t.Errorf("ledger still holds %d rows after settle: %+v", len(left), left)
	}
	if row, ok := board.Lookup("s1", "c2"); !ok || row.State != "settled" || row.Content != "later:done" {
		t.Errorf("board lookup after settle = %+v ok=%v", row, ok)
	}

	// The settled count the preamble reports: one result settled after the last turn
	// consumed the counter.
	settled := 0
	deadline := time.Now().Add(testWaitTimeout)
	for time.Now().Before(deadline) && settled == 0 {
		settled = board.TakeSettledSince("s1")
		if settled == 0 {
			time.Sleep(5 * time.Millisecond)
		}
	}
	if settled != 1 {
		t.Errorf("settled-since-last-turn = %d, want 1", settled)
	}
}
