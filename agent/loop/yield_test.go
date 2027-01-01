package loop

// The async agent loop's behavior tests.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/testutil"

	"github.com/EndoTheDev/omega/core"
)

// testWaitTimeout bounds every poll-until-true wait in this package's tests. It exists
// to catch a HANG, not to time correctness: a healthy condition can take seconds when
// the full suite runs packages in parallel and starves the goroutine under test.
const testWaitTimeout = 30 * time.Second

// yieldEcho is the reference yield-class tool.
func yieldEcho() core.Tool {
	return core.Tool{
		Description: "Echo later",
		Yield:       true,
		Run: func(_ context.Context, args map[string]any) (string, error) {
			msg, _ := args["msg"].(string)
			return "async:" + msg, nil
		},
	}
}

// loopbackEcho is the reference loop-back tool.
func loopbackEcho() core.Tool {
	return core.Tool{
		Description: "Echo now",
		Run: func(_ context.Context, args map[string]any) (string, error) {
			msg, _ := args["msg"].(string)
			return msg, nil
		},
	}
}

// agentEnd sums up the assertion-relevant shapes of a finished Run.
type agentEnd struct {
	turns   int
	finish  string
	pending int
}

// runLoop runs one Run to completion and collects the event count plus
// the AgentEnd. The events channel is buffered large enough that the
// loop never blocks on an unread event.
func runLoop(t *testing.T, ctx context.Context, opts agent.LoopOptions) (int, agentEnd) {
	t.Helper()
	events := make(chan core.Event, 256)
	opts.Events = events
	end := agentEnd{}
	go func() {
		defer close(events)
		Loop{}.Run(ctx, opts)
	}()
	n := 0
	for e := range events {
		n++
		if endV, ok := e.(core.AgentEnd); ok {
			end.turns, end.finish = endV.Turns, endV.FinishReason
		}
		if turnEnd, ok := e.(core.TurnEnd); ok {
			end.pending = turnEnd.PendingCalls
		}
	}
	return n, end
}

// wakeRecorder is the mutex-guarded wake sink the tests inject - the
// dispatched executor goroutines race the readers.
type wakeRecorder struct {
	mu   sync.Mutex
	list []core.YieldResult
}

func (w *wakeRecorder) add(_ string, res core.YieldResult) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.list = append(w.list, res)
}

func (w *wakeRecorder) lenSync() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.list)
}

func (w *wakeRecorder) snapshot() []core.YieldResult {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]core.YieldResult(nil), w.list...)
}

// waitForWakes blocks until the recorder holds n wakes or the deadline lapses.
func waitForWakes(t *testing.T, rec *wakeRecorder, n int) {
	t.Helper()
	deadline := time.Now().Add(testWaitTimeout)
	for time.Now().Before(deadline) && rec.lenSync() < n {
		time.Sleep(5 * time.Millisecond)
	}
	if rec.lenSync() != n {
		t.Fatalf("wakes = %d, want %d", rec.lenSync(), n)
	}
}

// memSink collects the messages a run persisted through its TurnSink.
type memSink struct {
	mu   sync.Mutex
	msgs []core.Message
}

func (s *memSink) AppendTurnMessage(_ context.Context, msg core.Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.msgs = append(s.msgs, msg)
	return nil
}

func yieldOpts(provider agent.Provider, tools map[string]core.Tool, ledger agent.YieldLedger, wake func(string, core.YieldResult)) agent.LoopOptions {
	return agent.LoopOptions{
		Provider:     provider,
		Tools:        tools,
		YieldLedger:  ledger,
		YieldWake:    wake,
		YieldTimeout: 2 * time.Second,
	}
}

// TestLoopYieldCallEndsTurn: one yield-class call ends the turn and the
// run - the second script never plays, no conversation goroutine parks
// (provider calls stay at one, FinishReason is yielded, the wake
// carries the settled result, the ledger settled before injecting).
func TestLoopYieldCallEndsTurn(t *testing.T) {
	provider := testutil.NewScripts[agent.Provider]("test",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "echo", Arguments: map[string]any{"msg": "hi"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "never"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	ledger := agent.NewMemYieldLedger()
	rec := &wakeRecorder{}
	opts := yieldOpts(provider,
		map[string]core.Tool{"echo": yieldEcho()},
		ledger,
		rec.add)
	opts.Messages = []core.Message{core.NewUser("go")}

	_, end := runLoop(t, agent.WithSessionID(context.Background(), "s1"), opts)

	if end.finish != "yielded" {
		t.Errorf("finish = %q, want yielded", end.finish)
	}
	if end.turns != 1 {
		t.Errorf("turns = %d, want 1 (the turn ended on the yield call)", end.turns)
	}
	if end.pending != 1 {
		t.Errorf("TurnEnd pending = %d, want 1", end.pending)
	}
	if provider.Calls() != 1 {
		t.Errorf("provider calls = %d, want 1 - the run ended on the yield call", provider.Calls())
	}
	waitForWakes(t, rec, 1)
	if res := rec.snapshot()[0]; res.ToolCallID != "c1" || res.Content != "async:hi" || res.IsError || res.Timeout {
		t.Errorf("wake = %+v", res)
	}
	if left := ledger.All(); len(left) != 0 {
		t.Errorf("ledger still holds %d entries after settle-then-inject: %+v", len(left), left)
	}
}

// TestLoopYieldResultStartsNewTurn: the settled result re-enters the home input path.
func TestLoopYieldResultStartsNewTurn(t *testing.T) {
	provider := testutil.NewScripts[agent.Provider]("test",
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "woke up"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	ledger := agent.NewMemYieldLedger()
	sink := &memSink{}
	opts := yieldOpts(provider, map[string]core.Tool{"echo": yieldEcho()}, ledger, nil)
	opts.Messages = []core.Message{
		core.NewUser("go"),
		core.NewYieldResult("async:hi", "c1", false, false),
	}
	ctx := agent.WithTurnSink(agent.WithSessionID(context.Background(), "s1"), sink)
	ctx = agent.WithPersistInput(ctx, opts.Messages)

	_, end := runLoop(t, ctx, opts)

	if end.finish != "stop" {
		t.Errorf("finish = %q, want stop", end.finish)
	}
	sink.mu.Lock()
	defer sink.mu.Unlock()
	found := false
	for _, m := range sink.msgs {
		if _, ok := m.(core.YieldResult); ok {
			role, _, err := core.EncodeMessage(m)
			if err != nil {
				t.Fatalf("encode yield_result: %v", err)
			}
			if role != "yield_result" {
				t.Errorf("persisted role = %q, want yield_result", role)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("the re-entry message never persisted")
	}
	sawTool := false
	for _, m := range provider.LastMessages {
		if y, ok := m.(core.YieldResult); ok && y.ToolCallID == "c1" {
			sawTool = true
		}
	}
	if !sawTool {
		t.Errorf("re-entry message missing from provider context: %+v", provider.LastMessages)
	}
}

// TestLoopTwoPendingWakeIndependently: two yield-class calls in one completion.
func TestLoopTwoPendingWakeIndependently(t *testing.T) {
	provider := testutil.New[agent.Provider]("test",
		core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "echo", Arguments: map[string]any{"msg": "a"}}},
		core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c2", Name: "echo", Arguments: map[string]any{"msg": "b"}}},
		core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
	)
	ledger := agent.NewMemYieldLedger()
	rec := &wakeRecorder{}
	opts := yieldOpts(provider,
		map[string]core.Tool{"echo": yieldEcho()},
		ledger,
		rec.add)
	opts.Messages = []core.Message{core.NewUser("go")}

	_, end := runLoop(t, agent.WithSessionID(context.Background(), "s1"), opts)

	if end.finish != "yielded" || end.pending != 2 {
		t.Errorf("end = %+v, want yielded with 2 pending", end)
	}
	waitForWakes(t, rec, 2)
	ids := map[string]bool{}
	for _, w := range rec.snapshot() {
		ids[w.ToolCallID] = true
	}
	if !ids["c1"] || !ids["c2"] {
		t.Errorf("wakes = %+v, want one per call", rec.snapshot())
	}
	if left := ledger.All(); len(left) != 0 {
		t.Errorf("ledger settled = %+v, want empty", left)
	}
}

// TestLoopYieldMixedWithLoopback: a completion mixing loop-back and yield calls runs.
func TestLoopYieldMixedWithLoopback(t *testing.T) {
	provider := testutil.NewScripts[agent.Provider]("test",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "fast", Name: "fast", Arguments: map[string]any{"msg": "now"}}},
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "slow", Name: "slow", Arguments: map[string]any{"msg": "later"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "final"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	ledger := agent.NewMemYieldLedger()
	tools := map[string]core.Tool{"fast": loopbackEcho(), "slow": yieldEcho()}
	rec := &wakeRecorder{}

	opts := yieldOpts(provider, tools, ledger, rec.add)
	opts.Messages = []core.Message{core.NewUser("go")}
	sawSecondTurn := false
	events := make(chan core.Event, 256)
	opts.Events = events
	go func() {
		defer close(events)
		Loop{}.Run(agent.WithSessionID(context.Background(), "s1"), opts)
	}()
	for e := range events {
		if v, ok := e.(core.TurnStart); ok && v.Turn == 2 {
			sawSecondTurn = true
		}
	}
	if !sawSecondTurn {
		t.Error("the mixed turn never continued for the loop-back result")
	}
	waitForWakes(t, rec, 1)
	if res := rec.snapshot()[0]; res.ToolCallID != "slow" {
		t.Errorf("wakes = %+v, want exactly the yield call", rec.snapshot())
	}
}

// TestLoopYieldWithoutHarnessRunsLoopBack: no ledger, no wake, no
// session - every degradation (each nil) keeps the tool loop-back, so
// one-shot hosts and the CLI stay exactly what they were.
func TestLoopYieldWithoutHarnessRunsLoopBack(t *testing.T) {
	provider := testutil.NewScripts[agent.Provider]("test",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "echo", Arguments: map[string]any{"msg": "hi"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "done"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	tools := map[string]core.Tool{"echo": yieldEcho()}
	opts := agent.LoopOptions{
		Provider: provider,
		Tools:    tools,
		Messages: []core.Message{core.NewUser("go")},
	}
	sawResult := false
	ended := ""
	events := make(chan core.Event, 256)
	opts.Events = events
	go func() {
		defer close(events)
		Loop{}.Run(context.Background(), opts)
	}()
	for e := range events {
		switch v := e.(type) {
		case core.ToolResultEvent:
			sawResult = true
			// Degraded execution runs the yield tool INLINE.
			if v.Message.Content != "async:hi" || v.Message.IsError {
				t.Errorf("result = %+v, want the tool's inline content", v.Message)
			}
		case core.AgentEnd:
			ended = v.FinishReason
		}
	}
	if !sawResult || ended != "stop" {
		t.Errorf("loop-back degraded run: result=%v finish=%q", sawResult, ended)
	}
}

// TestLoopYieldDispatchesForEphemeralHome: the session-type parity pin. The loop's
// dispatch gate reads the home id, not the backing, so an ephemeral chat's yield call
// ends the turn yielded (never the loop-back degrade) and the settled result wakes
// re-entry through whatever home input path the host owns.
func TestLoopYieldDispatchesForEphemeralHome(t *testing.T) {
	provider := testutil.NewScripts[agent.Provider]("test",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "echo", Arguments: map[string]any{"msg": "hi"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "never"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	ledger := agent.NewMemYieldLedger()
	rec := &wakeRecorder{}
	opts := yieldOpts(provider,
		map[string]core.Tool{"echo": yieldEcho()},
		ledger,
		rec.add,
	)
	opts.Messages = []core.Message{core.NewUser("go")}

	_, end := runLoop(t, agent.WithSessionID(context.Background(), "eph-1a2b3c"), opts)

	if end.finish != "yielded" {
		t.Errorf("finish = %q, want yielded - an eph home must not degrade to loop-back", end.finish)
	}
	if end.pending != 1 {
		t.Errorf("TurnEnd pending = %d, want 1", end.pending)
	}
	waitForWakes(t, rec, 1)
	if res := rec.snapshot()[0]; res.ToolCallID != "c1" || res.Content != "async:hi" {
		t.Errorf("wake = %+v", res)
	}
	if left := ledger.All(); len(left) != 0 {
		t.Errorf("ledger still holds %d entries after settle-then-inject: %+v", len(left), left)
	}
}

// TestLoopPendingPlaceholders: the still-pending sibling placeholder answers exactly
// the unanswered pending calls, once per call, and never duplicates - the answered-id
// scan covers a placeholder from an earlier turn prep, and a real re-entry result
// suppresses the placeholder for good.
func TestLoopPendingPlaceholders(t *testing.T) {
	pending := []agent.PendingCall{{SessionID: "s", CallID: "c2", ToolName: "echo"}}
	messages := []core.Message{core.NewUser("go")}
	out := appendPendingPlaceholders(messages, pending)
	if len(out) != 2 {
		t.Fatalf("placeholders = %d appended, want 1 (2 messages total)", len(out))
	}
	if tr, ok := out[1].(core.ToolResult); !ok || tr.ToolCallID != "c2" || tr.Content != pendingPlaceholderContent("c2", "echo") {
		t.Errorf("placeholder = %+v", out[1])
	}
	out2 := appendPendingPlaceholders(out, pending)
	if len(out2) != 2 {
		t.Errorf("second prep appended %d more - placeholders duplicated", len(out2)-len(out))
	}
	out3 := append(append([]core.Message(nil), messages...), core.NewYieldResult("done", "c2", false, false))
	out4 := appendPendingPlaceholders(out3, pending)
	if len(out4) != 2 {
		t.Errorf("placeholder appended beside the real result (%d messages)", len(out4))
	}
}

// inlineEdges swaps the inline budget's wall-clock edge for a test-driven registry: the loop
// still arms one edge per RUNNING call and the edge still converts that call, but the test
// fires it by call id. A loaded box then delays nothing a pin asserts - the inline window is
// a signal in these tests, never a stopwatch.
func inlineEdges(t *testing.T) *edgeRegistry {
	t.Helper()
	reg := &edgeRegistry{fires: map[string]func(){}}
	old := inlineBudgetEdge
	inlineBudgetEdge = func(callID string, _ time.Duration, fire func()) func() {
		reg.mu.Lock()
		reg.fires[callID] = fire
		reg.mu.Unlock()
		return func() {}
	}
	t.Cleanup(func() { inlineBudgetEdge = old })
	return reg
}

// edgeRegistry holds each call's armed budget edge. Disarming is deliberately a no-op here:
// a late fire must still reach convert() so a pin can prove the finished guard holds.
type edgeRegistry struct {
	mu    sync.Mutex
	fires map[string]func()
}

// pastWindow fires the call's budget edge - the "this call outlived its inline window"
// signal a test tool raises for itself. The poll bounds a MISSING arm (a hang); it never
// times a claim, because the edge is armed before the tool runs.
func (r *edgeRegistry) pastWindow(t *testing.T, callID string) {
	t.Helper()
	deadline := time.Now().Add(testWaitTimeout)
	for time.Now().Before(deadline) {
		r.mu.Lock()
		fire := r.fires[callID]
		r.mu.Unlock()
		if fire != nil {
			fire()
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Errorf("call %q never armed its inline budget edge", callID)
}

// echoAfter returns a tool that raises the call's "outlived the window" signal first, then
// answers - the only clock left is the tool's own report.
func echoAfter(t *testing.T, edges *edgeRegistry, callID string, runs *int32) core.Tool {
	return core.Tool{
		Description: "Echo slowly",
		Run: func(_ context.Context, args map[string]any) (string, error) {
			edges.pastWindow(t, callID)
			if runs != nil {
				atomic.AddInt32(runs, 1)
			}
			msg, _ := args["msg"].(string)
			return "slow:" + msg, nil
		},
	}
}

// TestLoopEscalationConvertsRunningCall: a tool call that runs past the inline budget
// escalates - the RUNNING call converts to a pending dispatch mid-flight (never
// restarted, never duplicated: the execution count stays 1), the turn ends, one
// yield_result re-enters through the wake, and the ledger is empty after the
// settle-then-inject.
func TestLoopEscalationConvertsRunningCall(t *testing.T) {
	edges := inlineEdges(t)
	provider := testutil.NewScripts[agent.Provider]("test",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "slow", Arguments: map[string]any{"msg": "hi"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "never"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	ledger := agent.NewMemYieldLedger()
	rec := &wakeRecorder{}
	var runs int32
	opts := yieldOpts(provider,
		map[string]core.Tool{"slow": echoAfter(t, edges, "c1", &runs)},
		ledger,
		rec.add)
	opts.Messages = []core.Message{core.NewUser("go")}

	_, end := runLoop(t, agent.WithSessionID(context.Background(), "s1"), opts)

	if end.finish != "yielded" {
		t.Errorf("finish = %q, want yielded", end.finish)
	}
	if end.turns != 1 {
		t.Errorf("turns = %d, want 1 (the turn ended on the escalation)", end.turns)
	}
	if end.pending != 1 {
		t.Errorf("TurnEnd pending = %d, want 1", end.pending)
	}
	if provider.Calls() != 1 {
		t.Errorf("provider calls = %d, want 1 - the run ended on the escalated call", provider.Calls())
	}
	waitForWakes(t, rec, 1)
	if res := rec.snapshot()[0]; res.ToolCallID != "c1" || res.Content != "slow:hi" || res.IsError || res.Timeout {
		t.Errorf("wake = %+v", res)
	}
	if runs != 1 {
		t.Errorf("executions = %d, want 1 - the conversion must not restart or duplicate the call", runs)
	}
	if left := ledger.All(); len(left) != 0 {
		t.Errorf("ledger still holds %d entries after settle-then-inject: %+v", len(left), left)
	}
}

// TestLoopEscalationWallClockEdgeFires is the one pin that keeps the PRODUCTION budget
// edge: a real time.AfterFunc arm converts the RUNNING call, and nothing here swaps
// inlineBudgetEdge. The window decides WHEN the conversion happens, never WHETHER this
// pin's claim holds - the tool blocks until the conversion's ledger row exists, so the
// edge wins the race even on a box starved past the window. A budget edge that never
// fires leaves the call inline and reds this pin.
func TestLoopEscalationWallClockEdgeFires(t *testing.T) {
	old := inlineToolBudget
	inlineToolBudget = 20 * time.Millisecond
	t.Cleanup(func() { inlineToolBudget = old })

	provider := testutil.NewScripts[agent.Provider]("test",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "slow", Arguments: map[string]any{"msg": "hi"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "never"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	ledger := agent.NewMemYieldLedger()
	rec := &wakeRecorder{}
	var runs int32
	opts := yieldOpts(provider,
		map[string]core.Tool{"slow": {
			Description: "Runs until the wall-clock edge converts it",
			Run: func(ctx context.Context, args map[string]any) (string, error) {
				atomic.AddInt32(&runs, 1)
				deadline := time.Now().Add(testWaitTimeout)
				for time.Now().Before(deadline) {
					if len(ledger.Pending("s1")) > 0 {
						msg, _ := args["msg"].(string)
						return "slow:" + msg, nil
					}
					select {
					case <-ctx.Done():
						return "", ctx.Err()
					case <-time.After(time.Millisecond):
					}
				}
				return "", fmt.Errorf("the inline budget edge never registered the call")
			},
		}},
		ledger,
		rec.add)
	// The converted call's cap is the hang bound: no shorter deadline decides this pin.
	opts.YieldTimeout = testWaitTimeout
	opts.Messages = []core.Message{core.NewUser("go")}

	_, end := runLoop(t, agent.WithSessionID(context.Background(), "s1"), opts)

	if end.finish != "yielded" {
		t.Errorf("finish = %q, want yielded", end.finish)
	}
	if end.turns != 1 {
		t.Errorf("turns = %d, want 1 (the wall-clock edge ended the turn)", end.turns)
	}
	if end.pending != 1 {
		t.Errorf("TurnEnd pending = %d, want 1", end.pending)
	}
	if provider.Calls() != 1 {
		t.Errorf("provider calls = %d, want 1 - the run ended on the converted call", provider.Calls())
	}
	waitForWakes(t, rec, 1)
	if res := rec.snapshot()[0]; res.ToolCallID != "c1" || res.Content != "slow:hi" || res.IsError || res.Timeout {
		t.Errorf("wake = %+v", res)
	}
	if runs != 1 {
		t.Errorf("executions = %d, want 1 - the conversion must not restart or duplicate the call", runs)
	}
	if left := ledger.All(); len(left) != 0 {
		t.Errorf("ledger still holds %d entries after settle-then-inject: %+v", len(left), left)
	}
}

// TestLoopFastToolRunsInlineZeroOverhead: a call that finishes inside the budget is
// exactly today's fast path.
func TestLoopFastToolRunsInlineZeroOverhead(t *testing.T) {
	edges := inlineEdges(t)
	provider := testutil.NewScripts[agent.Provider]("test",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "fast", Name: "fast", Arguments: map[string]any{"msg": "now"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "done"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	ledger := agent.NewMemYieldLedger()
	rec := &wakeRecorder{}
	var runs int32
	opts := yieldOpts(provider,
		map[string]core.Tool{"fast": {
			Description: "Echo now, counting runs",
			Run: func(_ context.Context, args map[string]any) (string, error) {
				atomic.AddInt32(&runs, 1)
				msg, _ := args["msg"].(string)
				return "fast:" + msg, nil
			},
		}},
		ledger,
		rec.add)
	opts.Messages = []core.Message{core.NewUser("go")}

	_, end := runLoop(t, agent.WithSessionID(context.Background(), "s1"), opts)

	// The call finished before its window closed. The edge arriving late must be a no-op:
	// a converted-but-finished call would register a ledger row and end the turn.
	edges.pastWindow(t, "fast")

	if end.finish != "stop" || end.turns != 2 {
		t.Errorf("end = %+v, want stop after 2 turns (the fast call ran inline)", end)
	}
	if end.pending != 0 {
		t.Errorf("TurnEnd pending = %d, want 0", end.pending)
	}
	if rec.lenSync() != 0 {
		t.Errorf("wakes = %d, want 0 - a fast call never re-enters", rec.lenSync())
	}
	if left := ledger.All(); len(left) != 0 {
		t.Errorf("ledger holds %d entries, want 0 - nothing escalated", len(left))
	}
	if runs != 1 {
		t.Errorf("executions = %d, want 1", runs)
	}
}

// TestLoopEscalatedPendingMarkerWording: the marker the model sees on a still-pending
// call is unmistakable - a scripted-provider pin that the next turn's context carries
// the do-not-work-around instruction for the escalated call (the old "dispatched"
// wording sent a live agent to spawn a duplicate).
func TestLoopEscalatedPendingMarkerWording(t *testing.T) {
	edges := inlineEdges(t)
	provider := testutil.NewScripts[agent.Provider]("test",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "fast", Name: "fast", Arguments: map[string]any{"msg": "now"}}},
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "slow", Name: "slow", Arguments: map[string]any{"msg": "later"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "final"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	ledger := agent.NewMemYieldLedger()
	rec := &wakeRecorder{}
	opts := yieldOpts(provider,
		map[string]core.Tool{
			"fast": loopbackEcho(),
			"slow": echoAfter(t, edges, "slow", nil),
		},
		ledger,
		rec.add)
	opts.Messages = []core.Message{core.NewUser("go")}

	_, end := runLoop(t, agent.WithSessionID(context.Background(), "s1"), opts)

	if end.finish != "stop" || end.turns != 2 {
		t.Errorf("end = %+v, want stop after 2 turns (the inline half continued)", end)
	}
	waitForWakes(t, rec, 1)
	if res := rec.snapshot()[0]; res.ToolCallID != "slow" || res.Content != "slow:later" {
		t.Errorf("wake = %+v, want exactly the escalated call's result", res)
	}
	marker, inline := "", false
	for _, m := range provider.LastMessages {
		switch v := m.(type) {
		case core.ToolResult:
			if v.ToolCallID == "slow" {
				marker = v.Content
			}
			if v.ToolCallID == "fast" && v.Content == "now" {
				inline = true
			}
		}
	}
	if marker != pendingPlaceholderContent("slow", "slow") {
		t.Errorf("pending marker = %q, want %q", marker, pendingPlaceholderContent("slow", "slow"))
	}
	if !strings.Contains(marker, "Do NOT re-run, re-dispatch, or work around it") {
		t.Errorf("marker lost the do-not-work-around instruction: %q", marker)
	}
	if !inline {
		t.Errorf("the fast call's inline result missing from the provider context: %+v", provider.LastMessages)
	}
}

// TestLoopStopCancelsStillInlineCall: a run stop inside the inline window still kills. The
// window itself never closes here - the stop is the only edge that fires, and it fires after
// the call reports it is running, so no wall-clock margin decides the outcome.
func TestLoopStopCancelsStillInlineCall(t *testing.T) {
	inlineEdges(t)
	provider := testutil.NewScripts[agent.Provider]("test",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "slow", Arguments: map[string]any{"msg": "hi"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "never"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	ledger := agent.NewMemYieldLedger()
	rec := &wakeRecorder{}
	started := make(chan struct{})
	var startOnce sync.Once
	opts := yieldOpts(provider,
		map[string]core.Tool{"slow": {
			Description: "Echo slowly, ctx-aware",
			Run: func(ctx context.Context, _ map[string]any) (string, error) {
				startOnce.Do(func() { close(started) })
				select {
				case <-ctx.Done():
					return "", ctx.Err()
				case <-time.After(testWaitTimeout):
					return "", fmt.Errorf("the run stop never reached the inline call")
				}
			},
		}},
		ledger,
		rec.add)
	opts.Messages = []core.Message{core.NewUser("go")}

	ctx, cancel := context.WithCancel(agent.WithSessionID(context.Background(), "s1"))
	defer cancel()
	sawInlineErr := false
	events := make(chan core.Event, 256)
	opts.Events = events
	go func() {
		defer close(events)
		Loop{}.Run(ctx, opts)
	}()
	select {
	case <-started:
	case <-time.After(testWaitTimeout):
		t.Fatal("the inline call never started")
	}
	cancel()
	finish := ""
	for e := range events {
		if tr, ok := e.(core.ToolResultEvent); ok && tr.Message.ToolCallID == "c1" {
			if !tr.Message.IsError || !strings.Contains(tr.Message.Content, "context canceled") {
				t.Errorf("inline result = %+v, want the ctx error", tr.Message)
			}
			sawInlineErr = true
		}
		if v, ok := e.(core.AgentEnd); ok {
			finish = v.FinishReason
		}
	}
	if !sawInlineErr {
		t.Error("the stopped call never completed inline")
	}
	if finish != "cancelled" {
		t.Errorf("finish = %q, want cancelled", finish)
	}
	if rec.lenSync() != 0 {
		t.Errorf("wakes = %d, want 0 - a stopped call never escalates", rec.lenSync())
	}
	if left := ledger.All(); len(left) != 0 {
		t.Errorf("ledger holds %d entries, want 0", len(left))
	}
}

// failingRegisterLedger wraps the in-memory floor with a Register that always fails.
type failingRegisterLedger struct {
	agent.YieldLedger
}

func (f failingRegisterLedger) Register(_ agent.PendingCall) error {
	return fmt.Errorf("table full")
}

// TestLoopEscalationRegisterFailureStaysInline: a conversion whose ledger registration
// fails stays inline - blocking beats a result with nowhere to go.
func TestLoopEscalationRegisterFailureStaysInline(t *testing.T) {
	edges := inlineEdges(t)
	provider := testutil.NewScripts[agent.Provider]("test",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "slow", Arguments: map[string]any{"msg": "hi"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "done"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	ledger := failingRegisterLedger{agent.NewMemYieldLedger()}
	rec := &wakeRecorder{}
	var runs int32
	opts := yieldOpts(provider,
		map[string]core.Tool{"slow": echoAfter(t, edges, "c1", &runs)},
		ledger,
		rec.add)
	opts.Messages = []core.Message{core.NewUser("go")}

	_, end := runLoop(t, agent.WithSessionID(context.Background(), "s1"), opts)

	if end.finish != "stop" || end.turns != 2 {
		t.Errorf("end = %+v, want stop after 2 turns (the call blocked inline)", end)
	}
	if end.pending != 0 {
		t.Errorf("TurnEnd pending = %d, want 0 - the conversion was rejected", end.pending)
	}
	if rec.lenSync() != 0 {
		t.Errorf("wakes = %d, want 0", rec.lenSync())
	}
	if runs != 1 {
		t.Errorf("executions = %d, want 1", runs)
	}
}

// TestLoopFailedSaveStillStartsSetAsideCalls: a batch holds one call that answers in the
// turn and one set aside for the background. The in-turn result's save fails, so the run
// ends on it, and the call the chat was told is pending still runs and reports back.
func TestLoopFailedSaveStillStartsSetAsideCalls(t *testing.T) {
	provider := testutil.NewScripts[agent.Provider]("test",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "now", Name: "inline", Arguments: map[string]any{"msg": "a"}}},
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "later", Name: "echo", Arguments: map[string]any{"msg": "b"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "never"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	ledger := agent.NewMemYieldLedger()
	rec := &wakeRecorder{}
	opts := yieldOpts(provider,
		map[string]core.Tool{"echo": yieldEcho(), "inline": loopbackEcho()},
		ledger, rec.add)
	sink := &toolResultFailingSink{err: errors.New("disk I/O error")}
	ctx := agent.WithTurnSink(agent.WithSessionID(context.Background(), "s1"), sink)
	_, end := runLoop(t, ctx, opts)
	if end.finish != "error" {
		t.Fatalf("finish = %q, want error: the failed save ends the run", end.finish)
	}
	waitForWakes(t, rec, 1)
	res := rec.list[0]
	if res.ToolCallID != "later" || res.Content != "async:b" {
		t.Errorf("the set-aside call did not run: %+v", res)
	}
}
