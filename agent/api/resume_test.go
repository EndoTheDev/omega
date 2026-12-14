package api

// The restart lane at the server: a question waits through a restart, and the answer runs
// exactly the call the human was shown while the calls that already ran are left alone.

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/loop"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/store"
)

// seedQuestionWire writes the wire an interrupted approval leaves: the user turn, the
// assistant message with its calls, the results that already landed, and the card that waits.
func seedQuestionWire(t *testing.T, st *store.Store, answered []core.ToolCall, waiting core.ToolCall) {
	t.Helper()
	ctx := context.Background()
	if err := st.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	muteTitles(t, st, "s1")
	if err := st.AppendMessage(ctx, "s1", core.NewUser("run the checks")); err != nil {
		t.Fatalf("append user: %v", err)
	}
	calls := append(append([]core.ToolCall(nil), answered...), waiting)
	if err := st.AppendMessage(ctx, "s1", core.Assistant{Content: "", ToolCalls: calls}); err != nil {
		t.Fatalf("append assistant: %v", err)
	}
	for _, call := range answered {
		if err := st.AppendMessage(ctx, "s1", core.NewToolResult("already ran", call.ID, false)); err != nil {
			t.Fatalf("append result %s: %v", call.ID, err)
		}
	}
	if err := st.AppendMessage(ctx, "s1", core.NewQuestionCard("card1", waiting.ID, "the command", "approval gate", nil, false, false, 0)); err != nil {
		t.Fatalf("append card: %v", err)
	}
}

// TestBootSweepKeepsAQuestionWaiting: a card whose call never reached the ledger (an inline
// call blocked in the gate when the process died) is not resumed at boot - it waits, and the
// call is registered so the wire keeps its placeholder and the answer can find it.
func TestBootSweepKeepsAQuestionWaiting(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	seedQuestionWire(t, st,
		nil,
		core.ToolCall{ID: "cLost", Name: "shell.run", Arguments: map[string]any{"command": "echo hi"}},
	)

	prov := newWakeScripted("step", [][]core.ProviderStreamEvent{finalStep("done")})
	a := agent.NewAgent(prov, nil, 0)
	a.SetLoopProvider(loop.Loop{})
	s := NewServer(a, nil, st, nil, nil, nil)

	if n := s.wakeLaunchCount("s1"); n != 0 {
		t.Fatalf("boot sweep launched %d runs for an unanswered question, want 0", n)
	}
	pending := s.yieldLedger.Pending("s1")
	if len(pending) != 1 || pending[0].CallID != "cLost" {
		t.Fatalf("pending calls after boot = %+v, want the waiting question's call", pending)
	}
	if pending[0].ToolName != "shell.run" || !strings.Contains(pending[0].Arguments, "\"command\":\"echo hi\"") {
		t.Errorf("registered call = %+v, want the wire's own arguments", pending[0])
	}
	if msgs, err := st.GetMessages(context.Background(), "s1"); err == nil {
		for _, m := range msgs {
			if r, ok := m.(core.ToolResult); ok && r.ToolCallID == "cLost" {
				t.Fatalf("the boot sweep landed a result for the waiting question: %+v", r)
			}
		}
	}
}

// TestResumeAfterTheAnswerRunsTheCallOnce: the answer resumes the run, the call runs with the
// wire's own arguments, and the call that already ran is never in the batch.
func TestResumeAfterTheAnswerRunsTheCallOnce(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	seedQuestionWire(t, st,
		[]core.ToolCall{{ID: "cDone", Name: "probe.done", Arguments: map[string]any{"n": "1"}}},
		core.ToolCall{ID: "cLost", Name: "probe.ask", Arguments: map[string]any{"n": "2"}},
	)

	var ranDone, ranAsk atomic.Int32
	tools := map[string]core.Tool{
		"probe.done": {Description: "already ran", Run: func(context.Context, map[string]any) (string, error) {
			ranDone.Add(1)
			return "done", nil
		}},
		"probe.ask": {Description: "waited for the human", Run: func(_ context.Context, args map[string]any) (string, error) {
			ranAsk.Add(1)
			n, _ := args["n"].(string)
			return "ran with " + n, nil
		}},
	}
	prov := newWakeScripted("step", [][]core.ProviderStreamEvent{finalStep("continued")})
	a := agent.NewAgent(prov, nil, 0)
	a.SetLoopProvider(loop.Loop{})
	s := NewServer(a, tools, st, nil, nil, nil)

	if n := s.wakeLaunchCount("s1"); n != 0 {
		t.Fatalf("boot sweep launched %d runs, want 0 while the question waits", n)
	}
	s.resumeAnswered(core.QuestionPrompt{SessionID: "s1", CallID: "cLost", Title: "the command"}, core.QuestionAnswer{OptionIndex: 1})

	waitFor(t, "the resume run finished", func() bool { return !s.runs.active("s1") })
	if got := ranAsk.Load(); got != 1 {
		t.Errorf("the answered call ran %d time(s), want exactly 1", got)
	}
	if got := ranDone.Load(); got != 0 {
		t.Errorf("the already-answered call ran %d time(s), want 0 - nothing runs twice", got)
	}
	if left := s.yieldLedger.Pending("s1"); len(left) != 0 {
		t.Errorf("the ledger still holds %+v after the resume", left)
	}

	msgs, err := st.GetMessages(context.Background(), "s1")
	if err != nil {
		t.Fatalf("read messages: %v", err)
	}
	results := map[string]int{}
	notes := 0
	for _, m := range msgs {
		switch v := m.(type) {
		case core.ToolResult:
			results[v.ToolCallID]++
			if v.ToolCallID == "cLost" && !strings.Contains(v.Content, "ran with 2") {
				t.Errorf("the resumed call answered %q, want its own arguments' output", v.Content)
			}
		case core.User:
			if strings.Contains(v.Content, resumeNoteText) {
				notes++
			}
		}
	}
	if results["cDone"] != 1 || results["cLost"] != 1 {
		t.Errorf("results per call = %v, want exactly one answer for each", results)
	}
	if notes != 1 {
		t.Errorf("resume notes = %d, want one", notes)
	}
}

// TestResumeAnsweredWhileDownLandsTheInterruptedResult: the answer landed in a process that
// died before the result did. The record persists BEFORE the gate wakes the command, so the
// call may already have run: the boot sweep lands the interrupted result that carries the
// decision, and nothing runs a second time.
func TestResumeAnsweredWhileDownLandsTheInterruptedResult(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.CreateSession(context.Background(), "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	muteTitles(t, st, "s1")
	ctx := context.Background()
	call := core.ToolCall{ID: "cLost", Name: "probe.ask", Arguments: map[string]any{"n": "7"}}
	if err := st.AppendMessage(ctx, "s1", core.NewUser("go")); err != nil {
		t.Fatalf("append user: %v", err)
	}
	if err := st.AppendMessage(ctx, "s1", core.Assistant{ToolCalls: []core.ToolCall{call}}); err != nil {
		t.Fatalf("append assistant: %v", err)
	}
	card := core.NewQuestionCard("card1", "cLost", "go?", "", nil, false, false, 0)
	card.Kind = core.QuestionKindVerdict
	if err := st.AppendMessage(ctx, "s1", card); err != nil {
		t.Fatalf("append card: %v", err)
	}
	if err := st.AppendMessage(ctx, "s1", core.NewVerdictRecord("card1", []int{1}, []string{"approve"}, "", false, false)); err != nil {
		t.Fatalf("append verdict: %v", err)
	}

	var ran atomic.Int32
	tools := map[string]core.Tool{"probe.ask": {Description: "runs", Run: func(context.Context, map[string]any) (string, error) {
		ran.Add(1)
		return "approved run", nil
	}}}
	prov := newWakeScripted("step", [][]core.ProviderStreamEvent{finalStep("continued")})
	a := agent.NewAgent(prov, nil, 0)
	a.SetLoopProvider(loop.Loop{})
	s := NewServer(a, tools, st, nil, nil, nil)

	waitFor(t, "the resume run finished", func() bool { return !s.runs.active("s1") })
	if n := s.wakeLaunchCount("s1"); n != 1 {
		t.Errorf("resume launches = %d, want 1", n)
	}
	if got := ran.Load(); got != 0 {
		t.Errorf("the decided call ran %d time(s) after the restart, want 0 - it may already have run", got)
	}
	if left := s.yieldLedger.Pending("s1"); len(left) != 0 {
		t.Errorf("the ledger still holds %+v after the resume", left)
	}

	msgs, err := st.GetMessages(ctx, "s1")
	if err != nil {
		t.Fatalf("read messages: %v", err)
	}
	results, notes := 0, 0
	for _, m := range msgs {
		switch v := m.(type) {
		case core.ToolResult:
			if v.ToolCallID != "cLost" {
				continue
			}
			results++
			if !strings.Contains(v.Content, "interrupted") || !strings.Contains(v.Content, "approve") {
				t.Errorf("the landed result = %q, want the interrupted wording carrying the decision", v.Content)
			}
		case core.User:
			if strings.Contains(v.Content, resumeNoteText) {
				notes++
			}
		}
	}
	if results != 1 {
		t.Errorf("results for the decided call = %d, want exactly 1", results)
	}
	if notes != 1 {
		t.Errorf("resume notes = %d, want one", notes)
	}
}

// TestBootSweepResumesARunCutInsideAnInlineCall: a non-gated call executing when the process
// died leaves no ledger row and no card - only the wire's unanswered call. The sweep finds the
// session, lands the interrupted result and resumes the run; the call itself never runs again.
func TestBootSweepResumesARunCutInsideAnInlineCall(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.CreateSession(context.Background(), "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	muteTitles(t, st, "s1")
	ctx := context.Background()
	call := core.ToolCall{ID: "cInline", Name: "probe.inline", Arguments: map[string]any{"n": "3"}}
	if err := st.AppendMessage(ctx, "s1", core.NewUser("fetch it")); err != nil {
		t.Fatalf("append user: %v", err)
	}
	if err := st.AppendMessage(ctx, "s1", core.Assistant{ToolCalls: []core.ToolCall{call}}); err != nil {
		t.Fatalf("append assistant: %v", err)
	}

	var ran atomic.Int32
	tools := map[string]core.Tool{"probe.inline": {Description: "runs", Run: func(context.Context, map[string]any) (string, error) {
		ran.Add(1)
		return "unreachable", nil
	}}}
	prov := newWakeScripted("step", [][]core.ProviderStreamEvent{finalStep("continued")})
	a := agent.NewAgent(prov, nil, 0)
	a.SetLoopProvider(loop.Loop{})
	s := NewServer(a, tools, st, nil, nil, nil)

	waitFor(t, "the resume run finished", func() bool { return !s.runs.active("s1") })
	if n := s.wakeLaunchCount("s1"); n != 1 {
		t.Errorf("resume launches = %d, want 1", n)
	}
	if got := ran.Load(); got != 0 {
		t.Errorf("the cut-off call ran %d time(s) after the restart, want 0", got)
	}

	msgs, err := st.GetMessages(ctx, "s1")
	if err != nil {
		t.Fatalf("read messages: %v", err)
	}
	results, notes := 0, 0
	for _, m := range msgs {
		switch v := m.(type) {
		case core.ToolResult:
			if v.ToolCallID != "cInline" {
				continue
			}
			results++
			if !strings.Contains(v.Content, "interrupted") {
				t.Errorf("the landed result = %q, want the interrupted wording", v.Content)
			}
		case core.User:
			if strings.Contains(v.Content, resumeNoteText) {
				notes++
			}
		}
	}
	if results != 1 {
		t.Errorf("results for the cut-off call = %d, want exactly 1", results)
	}
	if notes != 1 {
		t.Errorf("resume notes = %d, want one", notes)
	}
}
