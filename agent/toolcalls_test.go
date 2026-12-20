package agent_test

// The toolcalls surface's behavior pins at the board/tool seam: wait returns the settled
// subset and wakes on settle, cancel of an already-settled id answers the finished result
// (the get body) instead of an error, a cancelled call settles without waking, and the
// preamble renders only while something runs. The loop-driven flip/ack shape lives where
// the loop lives (agent/loop): agent/ may not import its downstream.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// testWaitTimeout bounds poll-until-true waits: it catches a HANG, not a slow machine.
const testWaitTimeout = 30 * time.Second

// TestToolcallListAndGetAreReadOnly: list and get only read the ledger; wait blocks and
// cancel changes a call, so they are not marked read-only.
func TestToolcallListAndGetAreReadOnly(t *testing.T) {
	board := agent.NewYieldBoard(agent.NewMemYieldLedger())
	tools := board.Tools()
	for name, want := range map[string]bool{
		"toolcalls.list":   true,
		"toolcalls.get":    true,
		"toolcalls.wait":   false,
		"toolcalls.cancel": false,
	} {
		if got := tools[name].ReadOnly; got != want {
			t.Errorf("%s ReadOnly = %v, want %v", name, got, want)
		}
	}
}

// TestToolcallsWaitReturnsSettledSubset: wait returns what settled and names what still
// runs; it holds the line until the timeout when a call has not settled yet.
func TestToolcallsWaitReturnsSettledSubset(t *testing.T) {
	ledger := agent.NewMemYieldLedger()
	board := agent.NewYieldBoard(ledger)
	for _, pc := range []agent.PendingCall{
		{SessionID: "s1", CallID: "c1", ToolName: "shell.run"},
		{SessionID: "s1", CallID: "c2", ToolName: "shell.run"},
	} {
		if err := ledger.Register(pc); err != nil {
			t.Fatalf("register %s: %v", pc.CallID, err)
		}
	}
	if _, err := board.Settle("s1", core.YieldResult{ToolCallID: "c1", ToolName: "shell.run", Content: "one"}); err != nil {
		t.Fatalf("settle c1: %v", err)
	}

	wait := board.Tools()["toolcalls.wait"]
	ctx := agent.WithSessionID(context.Background(), "s1")
	start := time.Now()
	out, err := wait.Run(ctx, map[string]any{"ids": []any{"c1", "c2"}, "timeout_s": 0.2})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	var payload struct {
		Settled []struct {
			CallID  string `json:"call_id"`
			Content string `json:"content"`
		} `json:"settled"`
		Running []string `json:"running"`
		Unknown []string `json:"unknown"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("wait output is not JSON (%v): %s", err, out)
	}
	if len(payload.Settled) != 1 || payload.Settled[0].CallID != "c1" || payload.Settled[0].Content != "one" {
		t.Errorf("settled = %+v, want the one c1 result", payload.Settled)
	}
	if len(payload.Running) != 1 || payload.Running[0] != "c2" {
		t.Errorf("running = %v, want [c2]", payload.Running)
	}
	if len(payload.Unknown) != 0 {
		t.Errorf("unknown = %v, want none", payload.Unknown)
	}
	if elapsed < 150*time.Millisecond {
		t.Errorf("wait returned in %s, want it to hold until the 0.2s timeout", elapsed)
	}
}

// TestToolcallsWaitWakesOnSettle: the wait blocks on the board's broadcast and returns the
// moment the last asked call settles - not on the timeout.
func TestToolcallsWaitWakesOnSettle(t *testing.T) {
	ledger := agent.NewMemYieldLedger()
	board := agent.NewYieldBoard(ledger)
	if err := ledger.Register(agent.PendingCall{SessionID: "s1", CallID: "c1", ToolName: "shell.run"}); err != nil {
		t.Fatalf("register: %v", err)
	}
	wait := board.Tools()["toolcalls.wait"]
	ctx := agent.WithSessionID(context.Background(), "s1")

	type res struct {
		out string
		err error
	}
	done := make(chan res, 1)
	go func() {
		out, err := wait.Run(ctx, map[string]any{"ids": []any{"c1"}, "timeout_s": 30.0})
		done <- res{out, err}
	}()
	time.Sleep(50 * time.Millisecond)
	if _, err := board.Settle("s1", core.YieldResult{ToolCallID: "c1", ToolName: "shell.run", Content: "late"}); err != nil {
		t.Fatalf("settle: %v", err)
	}
	select {
	case got := <-done:
		if got.err != nil {
			t.Fatalf("wait: %v", got.err)
		}
		if !strings.Contains(got.out, `"content":"late"`) {
			t.Errorf("wait output lost the settled payload: %s", got.out)
		}
	case <-time.After(testWaitTimeout):
		t.Fatal("wait never woke on the settle - the board's broadcast is dead")
	}
}

// TestToolcallsCancelReturnsSettledResult: cancel of an already-settled id answers the
// finished result - the exact body toolcalls.get returns - with no error code, so a late
// cancel never costs the model a second read.
func TestToolcallsCancelReturnsSettledResult(t *testing.T) {
	ledger := agent.NewMemYieldLedger()
	board := agent.NewYieldBoard(ledger)
	if err := ledger.Register(agent.PendingCall{SessionID: "s1", CallID: "c1", ToolName: "shell.run"}); err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, err := board.Settle("s1", core.YieldResult{ToolCallID: "c1", ToolName: "shell.run", Content: "one"}); err != nil {
		t.Fatalf("settle: %v", err)
	}
	tools := board.Tools()
	ctx := agent.WithSessionID(context.Background(), "s1")
	getOut, err := tools["toolcalls.get"].Run(ctx, map[string]any{"id": "c1"})
	if err != nil {
		t.Fatalf("get: %v", err)
	}

	out, err := tools["toolcalls.cancel"].Run(ctx, map[string]any{"id": "c1"})
	if err != nil {
		t.Fatalf("cancel of a settled call errored: %v", err)
	}
	if out != getOut {
		t.Errorf("cancel body = %s, want the get body %s", out, getOut)
	}
	var decoded map[string]any
	if jsonErr := json.Unmarshal([]byte(out), &decoded); jsonErr != nil {
		t.Fatalf("cancel output is not JSON (%v): %s", jsonErr, out)
	}
	if _, hasError := decoded["error"]; hasError {
		t.Errorf("cancel wire carries an error code: %s", out)
	}
	if decoded["state"] != "settled" || decoded["content"] != "one" {
		t.Errorf("cancel wire = %v, want state=settled with content=one", decoded)
	}
}

// TestToolcallsCancelStopsRunningCall: cancel fires the registered handle and the settle
// that follows it records the result WITHOUT waking a turn.
func TestToolcallsCancelStopsRunningCall(t *testing.T) {
	ledger := agent.NewMemYieldLedger()
	board := agent.NewYieldBoard(ledger)
	if err := ledger.Register(agent.PendingCall{SessionID: "s1", CallID: "c1", ToolName: "shell.run"}); err != nil {
		t.Fatalf("register: %v", err)
	}
	stopped := make(chan struct{})
	release := board.RegisterCancel("s1", "c1", func() { close(stopped) })
	defer release()

	cancel := board.Tools()["toolcalls.cancel"]
	ctx := agent.WithSessionID(context.Background(), "s1")
	out, err := cancel.Run(ctx, map[string]any{"id": "c1"})
	if err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if !strings.Contains(out, `"state":"cancelled"`) {
		t.Errorf("cancel output = %s, want state=cancelled", out)
	}
	select {
	case <-stopped:
	case <-time.After(testWaitTimeout):
		t.Fatal("the registered handle never fired")
	}
	wake, err := board.Settle("s1", core.YieldResult{ToolCallID: "c1", ToolName: "shell.run", Content: "context canceled", IsError: true})
	if err != nil {
		t.Fatalf("settle: %v", err)
	}
	if wake {
		t.Error("a cancelled call woke the home - the cancelling turn already has its answer")
	}
	if row, ok := board.Lookup("s1", "c1"); !ok || row.State != "settled" {
		t.Errorf("cancelled call is not readable through get: %+v ok=%v", row, ok)
	}
}

// TestTurnPreambleGatesOnRunning: the line renders only while something runs.
func TestTurnPreambleGatesOnRunning(t *testing.T) {
	if got := agent.TurnPreamble(0, 4); got != "" {
		t.Errorf("quiet lane rendered %q, want nothing", got)
	}
	if got := agent.TurnPreamble(1, 0); got != "1 tool call running, 0 settled since last turn." {
		t.Errorf("singular = %q", got)
	}
	if got := agent.TurnPreamble(2, 1); got != "2 tool calls running, 1 settled since last turn." {
		t.Errorf("plural = %q", got)
	}
}
