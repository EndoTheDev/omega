package api

// The restart lane at the server: a boot changes no chat and starts no run, the chat asks
// whether it holds a cut run, Continue starts the run, and an answer still starts the work.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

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

// cutChatSeed names the four traces a cut run can leave behind. A zero ID skips that trace.
type cutChatSeed struct {
	inline  core.ToolCall // an inline call the process died inside: the wire's open tail
	waiting core.ToolCall // a call whose question card nobody answered
	decided core.ToolCall // a call answered before the restart; its result never landed
	ledger  core.ToolCall // a pending_calls ledger row
}

// seedCutChat writes one chat with the named cut-run traces into the store.
func seedCutChat(t *testing.T, st *store.Store, id string, seed cutChatSeed) {
	t.Helper()
	ctx := context.Background()
	if err := st.CreateSession(ctx, id, "", ""); err != nil {
		t.Fatalf("create session %s: %v", id, err)
	}
	muteTitles(t, st, id)
	if err := st.AppendMessage(ctx, id, core.NewUser("run the checks")); err != nil {
		t.Fatalf("append user: %v", err)
	}
	var calls []core.ToolCall
	for _, c := range []core.ToolCall{seed.inline, seed.waiting, seed.decided, seed.ledger} {
		if c.ID != "" {
			calls = append(calls, c)
		}
	}
	if err := st.AppendMessage(ctx, id, core.Assistant{Content: "", ToolCalls: calls}); err != nil {
		t.Fatalf("append assistant: %v", err)
	}
	if seed.waiting.ID != "" {
		if err := st.AppendMessage(ctx, id, core.NewQuestionCard("cardW", seed.waiting.ID, "the gate", "approval gate", nil, false, false, 0)); err != nil {
			t.Fatalf("append waiting card: %v", err)
		}
	}
	if seed.decided.ID != "" {
		if err := st.AppendMessage(ctx, id, core.NewQuestionCard("cardD", seed.decided.ID, "the decision", "approval gate", nil, false, false, 0)); err != nil {
			t.Fatalf("append decided card: %v", err)
		}
		if err := st.AppendMessage(ctx, id, core.NewVerdictRecord("cardD", []int{1}, []string{"approve"}, "", false, false)); err != nil {
			t.Fatalf("append verdict record: %v", err)
		}
	}
	if seed.ledger.ID != "" {
		if err := st.Register(agent.PendingCall{
			SessionID:    id,
			CallID:       seed.ledger.ID,
			ToolName:     seed.ledger.Name,
			Arguments:    `{}`,
			DispatchedAt: core.NowISO(),
		}); err != nil {
			t.Fatalf("seed ledger row: %v", err)
		}
	}
}

// postContinue sends the operator's Continue click (POST /sessions/{id}/resume).
func postContinue(t *testing.T, ts *httptest.Server, sessionID string) (int, string) {
	t.Helper()
	resp, err := http.Post(ts.URL+"/sessions/"+sessionID+"/resume", "application/json", nil)
	if err != nil {
		t.Fatalf("post resume: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, strings.TrimSpace(string(body))
}

// getCutRun asks the server's read-only cut-run question (GET /sessions/{id}/resume).
func getCutRun(t *testing.T, ts *httptest.Server, sessionID string) bool {
	t.Helper()
	resp, err := http.Get(ts.URL + "/sessions/" + sessionID + "/resume")
	if err != nil {
		t.Fatalf("get resume: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /sessions/%s/resume answered %d, want 200", sessionID, resp.StatusCode)
	}
	var body struct {
		CutRun bool `json:"cut_run"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode cut_run: %v", err)
	}
	return body.CutRun
}

// countResumeNotes counts the resume note rows the chat holds.
func countResumeNotes(msgs []core.Message) int {
	n := 0
	for _, m := range msgs {
		if u, ok := m.(core.User); ok && strings.Contains(u.Content, resumeNoteText) {
			n++
		}
	}
	return n
}

// probeTools returns counting tools for the named probe calls.
func probeTools(ran map[string]*atomic.Int32, names ...string) map[string]core.Tool {
	tools := map[string]core.Tool{}
	for _, name := range names {
		counter := &atomic.Int32{}
		ran[name] = counter
		tools[name] = core.Tool{
			Description: "probe " + name,
			Run: func(context.Context, map[string]any) (string, error) {
				counter.Add(1)
				return "ran", nil
			},
		}
	}
	return tools
}

// TestBootSweepChangesNoChatAndRunsNothing: a chat that holds a cut run (a ledger row, an
// open wire tail, a waiting question and a decided question) is found by the boot sweep
// without a single write: same chat file bytes, zero model calls, no tool run, same ledger.
func TestBootSweepChangesNoChatAndRunsNothing(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "omega.db")
	st, err := store.Open(dsn)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	seedCutChat(t, st, "s1", cutChatSeed{
		inline:  core.ToolCall{ID: "cInline", Name: "probe.inline", Arguments: map[string]any{"n": "1"}},
		waiting: core.ToolCall{ID: "cWaiting", Name: "probe.waiting", Arguments: map[string]any{"n": "2"}},
		decided: core.ToolCall{ID: "cDecided", Name: "probe.decided", Arguments: map[string]any{"n": "3"}},
		ledger:  core.ToolCall{ID: "cLedger", Name: "probe.ledger", Arguments: map[string]any{"n": "4"}},
	})
	chatFile := filepath.Join(filepath.Dir(dsn), "sessions", "s1.jsonl")
	before, err := os.ReadFile(chatFile)
	if err != nil {
		t.Fatalf("read chat file before boot: %v", err)
	}

	ran := map[string]*atomic.Int32{}
	tools := probeTools(ran, "probe.inline", "probe.waiting", "probe.decided", "probe.ledger")
	prov := newWakeScripted("step", [][]core.ProviderStreamEvent{finalStep("continued")})
	a := agent.NewAgent(prov, nil, 0)
	a.SetLoopProvider(loop.Loop{})
	s := NewServer(a, tools, st, nil, nil, nil)

	if got := prov.calls.Load(); got != 0 {
		t.Errorf("boot made %d model calls, want 0", got)
	}
	for name, counter := range ran {
		if got := counter.Load(); got != 0 {
			t.Errorf("boot ran tool %s %d time(s), want 0", name, got)
		}
	}
	if n := s.wakeLaunchCount("s1"); n != 0 {
		t.Errorf("boot launched %d runs, want 0", n)
	}
	left := s.yieldLedger.All()
	if len(left) != 1 || left[0].CallID != "cLedger" {
		t.Errorf("ledger after boot = %+v, want only the cLedger row untouched", left)
	}
	after, err := os.ReadFile(chatFile)
	if err != nil {
		t.Fatalf("read chat file after boot: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Errorf("boot changed the chat file (%d -> %d bytes)", len(before), len(after))
	}
	if !s.cutRun("s1") {
		t.Error("the cut-run question answered false after boot")
	}
	found := false
	for _, id := range s.cutRunSessions() {
		if id == "s1" {
			found = true
		}
	}
	if !found {
		t.Error("the boot sweep did not find the session with a cut run")
	}
}

// TestResumeLineAnswersCutRunQuestion: the read-only question behind the chat's line. A chat
// with a cut run gets it; a clean chat, a chat with only a waiting question and an ephemeral
// chat do not - and asking writes nothing.
func TestResumeLineAnswersCutRunQuestion(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()

	seedCutChat(t, st, "sCut", cutChatSeed{
		inline: core.ToolCall{ID: "cCut", Name: "probe.inline"},
	})
	if err := st.CreateSession(ctx, "sClean", "", ""); err != nil {
		t.Fatalf("create clean session: %v", err)
	}
	if err := st.AppendMessage(ctx, "sClean", core.NewUser("hi")); err != nil {
		t.Fatalf("append clean user: %v", err)
	}
	if err := st.AppendMessage(ctx, "sClean", core.Assistant{Content: "done"}); err != nil {
		t.Fatalf("append clean reply: %v", err)
	}
	if err := st.CreateSession(ctx, "sWait", "", ""); err != nil {
		t.Fatalf("create waiting session: %v", err)
	}
	if err := st.AppendMessage(ctx, "sWait", core.NewUser("ask")); err != nil {
		t.Fatalf("append waiting user: %v", err)
	}
	if err := st.AppendMessage(ctx, "sWait", core.Assistant{ToolCalls: []core.ToolCall{{ID: "cWait", Name: "probe.ask"}}}); err != nil {
		t.Fatalf("append waiting call: %v", err)
	}
	if err := st.AppendMessage(ctx, "sWait", core.NewQuestionCard("cardW", "cWait", "the gate", "approval gate", nil, false, false, 0)); err != nil {
		t.Fatalf("append waiting card: %v", err)
	}

	prov := newWakeScripted("step", nil)
	a := agent.NewAgent(prov, nil, 0)
	a.SetLoopProvider(loop.Loop{})
	s := NewServer(a, nil, st, nil, nil, nil)
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)

	if err := s.yieldLedger.Register(agent.PendingCall{SessionID: "eph-x", CallID: "cEph", ToolName: "probe", Arguments: `{}`, DispatchedAt: core.NowISO()}); err != nil {
		t.Fatalf("seed ephemeral ledger row: %v", err)
	}

	if !getCutRun(t, ts, "sCut") {
		t.Error("a chat with a cut run answered no line")
	}
	if getCutRun(t, ts, "sClean") {
		t.Error("a chat without a cut run answered a line")
	}
	if getCutRun(t, ts, "sWait") {
		t.Error("a chat with only a waiting question answered a line")
	}
	if getCutRun(t, ts, "eph-x") {
		t.Error("an ephemeral chat answered a line")
	}
	if left := s.yieldLedger.Pending("eph-x"); len(left) != 1 {
		t.Errorf("the cut-run question changed the ephemeral ledger: %+v", left)
	}
	if left := s.yieldLedger.Pending("sWait"); len(left) != 0 {
		t.Errorf("the cut-run question wrote a ledger row for the waiting question: %+v", left)
	}
}

// TestContinueStartsTheCutRun: the click runs launchResume. The lost results land first in the
// wire's order, the decided call carries its decision and never runs again, the note lands
// after the results and before the model decides, and the ledger rows settle after the run.
func TestContinueStartsTheCutRun(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	seedCutChat(t, st, "s1", cutChatSeed{
		inline:  core.ToolCall{ID: "cInline", Name: "probe.inline", Arguments: map[string]any{"n": "1"}},
		decided: core.ToolCall{ID: "cDecided", Name: "probe.decided", Arguments: map[string]any{"n": "2"}},
		ledger:  core.ToolCall{ID: "cLedger", Name: "probe.ledger", Arguments: map[string]any{"n": "3"}},
	})

	ran := map[string]*atomic.Int32{}
	tools := probeTools(ran, "probe.inline", "probe.decided", "probe.ledger")
	prov := newWakeScripted("step", [][]core.ProviderStreamEvent{finalStep("continued")})
	a := agent.NewAgent(prov, nil, 0)
	a.SetLoopProvider(loop.Loop{})
	s := NewServer(a, tools, st, nil, nil, nil)
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)

	if n := s.wakeLaunchCount("s1"); n != 0 {
		t.Fatalf("boot launched %d runs, want 0 until Continue", n)
	}
	code, body := postContinue(t, ts, "s1")
	if code != http.StatusOK {
		t.Fatalf("POST /sessions/s1/resume answered %d %q, want 200", code, body)
	}
	if n := s.wakeLaunchCount("s1"); n != 1 {
		t.Fatalf("Continue launched %d runs, want 1", n)
	}
	if left := s.yieldLedger.All(); len(left) != 0 {
		t.Fatalf("ledger after Continue = %+v, want every row settled", left)
	}
	waitFor(t, "the resume run finished", func() bool { return !s.runs.active("s1") })
	waitFor(t, "the resume note persisted", func() bool {
		msgs, err := st.GetMessages(context.Background(), "s1")
		return err == nil && countResumeNotes(msgs) == 1
	})

	msgs, err := st.GetMessages(context.Background(), "s1")
	if err != nil {
		t.Fatalf("read messages: %v", err)
	}
	var resultOrder []string
	var resultText = map[string]string{}
	firstResultIdx, noteIdx := -1, -1
	for i, m := range msgs {
		switch v := m.(type) {
		case core.ToolResult:
			if firstResultIdx == -1 {
				firstResultIdx = i
			}
			resultOrder = append(resultOrder, v.ToolCallID)
			resultText[v.ToolCallID] = v.Content
		case core.User:
			if noteIdx == -1 && strings.Contains(v.Content, resumeNoteText) {
				noteIdx = i
			}
		}
	}
	if len(resultOrder) != 3 {
		t.Fatalf("results = %v, want three lost results", resultOrder)
	}
	if resultOrder[0] != "cInline" {
		t.Errorf("first result = %s, want cInline (the wire's first open call)", resultOrder[0])
	}
	if !strings.Contains(resultText["cInline"], "interrupted") || !strings.Contains(resultText["cLedger"], "interrupted") {
		t.Errorf("lost results = %+v, want the interrupted wording", resultText)
	}
	if !strings.Contains(resultText["cDecided"], "interrupted") || !strings.Contains(resultText["cDecided"], "approve") {
		t.Errorf("decided result = %q, want the interrupted wording carrying the decision", resultText["cDecided"])
	}
	if firstResultIdx == -1 || noteIdx == -1 || noteIdx < firstResultIdx {
		t.Errorf("order: first result at %d, resume note at %d - the lost results land first", firstResultIdx, noteIdx)
	}
	for name, counter := range ran {
		if got := counter.Load(); got != 0 {
			t.Errorf("tool %s ran %d time(s), want 0 - lost calls never run again", name, got)
		}
	}
	if got := prov.calls.Load(); got != 1 {
		t.Errorf("model calls after Continue = %d, want 1", got)
	}
	if getCutRun(t, ts, "s1") {
		t.Error("the cut-run question still answers true after Continue")
	}
}

// TestContinueRefusedWhileLiveRunHoldsTheChat: the click does nothing and says so - no
// second run, no model call, no ledger write, no result.
func TestContinueRefusedWhileLiveRunHoldsTheChat(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	seedCutChat(t, st, "s1", cutChatSeed{
		inline: core.ToolCall{ID: "cInline", Name: "probe.inline"},
		ledger: core.ToolCall{ID: "cLedger", Name: "probe.ledger"},
	})
	prov := newWakeScripted("step", [][]core.ProviderStreamEvent{finalStep("continued")})
	a := agent.NewAgent(prov, nil, 0)
	a.SetLoopProvider(loop.Loop{})
	s := NewServer(a, nil, st, nil, nil, nil)
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)

	if n := s.wakeLaunchCount("s1"); n != 0 {
		t.Fatalf("boot launched %d runs, want 0 until Continue", n)
	}
	run, live := s.runs.start("s1")
	if !live {
		t.Fatal("the test could not take the session's live run slot")
	}
	msgsBefore, err := st.GetMessages(context.Background(), "s1")
	if err != nil {
		t.Fatalf("read messages before: %v", err)
	}
	code, body := postContinue(t, ts, "s1")
	s.runs.finish(run)
	if code != http.StatusConflict {
		t.Fatalf("POST /sessions/s1/resume while live answered %d %q, want 409", code, body)
	}
	if !strings.Contains(body, "already running") {
		t.Errorf("refusal = %q, want it to say the chat holds a live run", body)
	}
	if n := s.wakeLaunchCount("s1"); n != 0 {
		t.Errorf("a refused Continue launched %d runs, want 0", n)
	}
	if got := prov.calls.Load(); got != 0 {
		t.Errorf("a refused Continue made %d model calls, want 0", got)
	}
	if left := s.yieldLedger.All(); len(left) != 1 || left[0].CallID != "cLedger" {
		t.Errorf("a refused Continue changed the ledger: %+v", left)
	}
	msgsAfter, err := st.GetMessages(context.Background(), "s1")
	if err != nil {
		t.Fatalf("read messages after: %v", err)
	}
	if len(msgsAfter) != len(msgsBefore) {
		t.Errorf("a refused Continue appended %d row(s)", len(msgsAfter)-len(msgsBefore))
	}
}

// TestBootSweepKeepsAQuestionWaiting: a card whose call never reached the ledger (an inline
// call blocked in the gate when the process died) is not resumed at boot and the sweep writes
// nothing: no run, no ledger row, no result, and no Continue line - the question keeps waiting.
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
	if pending := s.yieldLedger.Pending("s1"); len(pending) != 0 {
		t.Fatalf("boot sweep wrote ledger rows for the waiting question: %+v", pending)
	}
	if s.cutRun("s1") {
		t.Error("a waiting question alone answered a Continue line")
	}
	if got := prov.calls.Load(); got != 0 {
		t.Errorf("boot sweep made %d model calls, want 0", got)
	}
	if msgs, err := st.GetMessages(context.Background(), "s1"); err == nil {
		for _, m := range msgs {
			if r, ok := m.(core.ToolResult); ok && r.ToolCallID == "cLost" {
				t.Fatalf("the boot sweep landed a result for the waiting question: %+v", r)
			}
		}
	}
	if _, ok := s.durableQuestions()[questionKey("s1", "cLost")]; !ok {
		t.Error("the waiting question card did not survive the boot")
	}
}

// TestResumeAfterTheAnswerRunsTheCallOnce: the answer resumes the run, the call runs with the
// wire's own arguments (found on the wire - the sweep no longer registers it), and the call
// that already ran is never in the batch.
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

// TestContinueLandsTheDecidedCallsInterruptedResult: the answer landed in a process that died
// before the result did. The boot sweep starts nothing; the operator's Continue lands the
// interrupted result that carries the decision, and nothing runs a second time.
func TestContinueLandsTheDecidedCallsInterruptedResult(t *testing.T) {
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
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)

	if n := s.wakeLaunchCount("s1"); n != 0 {
		t.Fatalf("boot sweep launched %d runs, want 0 until Continue", n)
	}
	if got := ran.Load(); got != 0 {
		t.Fatalf("the decided call ran %d time(s) at boot, want 0", got)
	}
	if !getCutRun(t, ts, "s1") {
		t.Fatal("the decided call's chat answered no cut run")
	}
	if code, body := postContinue(t, ts, "s1"); code != http.StatusOK {
		t.Fatalf("POST /sessions/s1/resume answered %d %q, want 200", code, body)
	}
	waitFor(t, "the resume run finished", func() bool { return !s.runs.active("s1") })
	if n := s.wakeLaunchCount("s1"); n != 1 {
		t.Errorf("resume launches = %d, want 1", n)
	}
	if got := ran.Load(); got != 0 {
		t.Errorf("the decided call ran %d time(s) after Continue, want 0 - it may already have run", got)
	}
	if left := s.yieldLedger.Pending("s1"); len(left) != 0 {
		t.Errorf("the ledger still holds %+v after Continue", left)
	}

	msgs, err := st.GetMessages(ctx, "s1")
	if err != nil {
		t.Fatalf("read messages: %v", err)
	}
	results := 0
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
		}
	}
	if results != 1 {
		t.Errorf("results for the decided call = %d, want exactly 1", results)
	}
	if notes := countResumeNotes(msgs); notes != 1 {
		t.Errorf("resume notes = %d, want one", notes)
	}
}

// TestContinueStartsARunCutInsideAnInlineCall: a non-gated call executing when the process
// died leaves no ledger row and no card - only the wire's unanswered call. The boot sweep
// starts nothing; Continue lands the interrupted result and resumes the run, and the call
// itself never runs again.
func TestContinueStartsARunCutInsideAnInlineCall(t *testing.T) {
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
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)

	if n := s.wakeLaunchCount("s1"); n != 0 {
		t.Fatalf("boot sweep launched %d runs, want 0 until Continue", n)
	}
	if got := ran.Load(); got != 0 {
		t.Fatalf("the cut-off call ran %d time(s) at boot, want 0", got)
	}
	if code, body := postContinue(t, ts, "s1"); code != http.StatusOK {
		t.Fatalf("POST /sessions/s1/resume answered %d %q, want 200", code, body)
	}
	waitFor(t, "the resume run finished", func() bool { return !s.runs.active("s1") })
	if n := s.wakeLaunchCount("s1"); n != 1 {
		t.Errorf("Continue launches = %d, want 1", n)
	}
	if got := ran.Load(); got != 0 {
		t.Errorf("the cut-off call ran %d time(s) after the restart, want 0", got)
	}

	msgs, err := st.GetMessages(ctx, "s1")
	if err != nil {
		t.Fatalf("read messages: %v", err)
	}
	results := 0
	for _, m := range msgs {
		if v, ok := m.(core.ToolResult); ok && v.ToolCallID == "cInline" {
			results++
			if !strings.Contains(v.Content, "interrupted") {
				t.Errorf("the landed result = %q, want the interrupted wording", v.Content)
			}
		}
	}
	if results != 1 {
		t.Errorf("results for the cut-off call = %d, want exactly 1", results)
	}
	if notes := countResumeNotes(msgs); notes != 1 {
		t.Errorf("resume notes = %d, want one", notes)
	}
}

// settleOrderStore wraps a file-backed store and flags a run's first result write that
// lands while the Continue click's ledger settle is in flight. The settle holds for a
// short window: an ordered launch never writes during that hold, so the window runs out.
type settleOrderStore struct {
	*store.Store
	settling   atomic.Bool
	overlap    atomic.Bool
	appendSeen chan struct{}
	appendOnce sync.Once
}

// settleOverlapWindow bounds the settle's hold: the unordered run's first write lands in
// milliseconds and ends the hold early.
const settleOverlapWindow = 300 * time.Millisecond

func (p *settleOrderStore) Settle(sessionID, callID string) error {
	p.settling.Store(true)
	defer p.settling.Store(false)
	select {
	case <-p.appendSeen:
	case <-time.After(settleOverlapWindow):
	}
	return p.Store.Settle(sessionID, callID)
}

func (p *settleOrderStore) AppendMessage(ctx context.Context, sessionID string, msg core.Message) error {
	if r, ok := msg.(core.ToolResult); ok && r.ToolCallID == "cShell" {
		if p.settling.Load() {
			p.overlap.Store(true)
		}
		p.appendOnce.Do(func() { close(p.appendSeen) })
	}
	return p.Store.AppendMessage(ctx, sessionID, msg)
}

// TestContinueSettlesTheLedgerBeforeTheRunWrites: the Continue click's ledger settle and
// the resume run's first result write are two writers on one file-backed store. Concurrent,
// the index write loses with SQLITE_BUSY under WAL on Linux and the result line rolls back
// with it. The settle therefore lands before the run starts, so the result always persists.
func TestContinueSettlesTheLedgerBeforeTheRunWrites(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "omega.db")
	base, err := store.Open(dsn)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { base.Close() })
	seedCutChat(t, base, "s1", cutChatSeed{
		ledger: core.ToolCall{ID: "cShell", Name: "shell.run"},
	})
	probe := &settleOrderStore{Store: base, appendSeen: make(chan struct{})}
	var ran atomic.Int32
	tools := map[string]core.Tool{"shell.run": {Description: "runs", Run: func(context.Context, map[string]any) (string, error) {
		ran.Add(1)
		return "unreachable", nil
	}}}
	prov := newWakeScripted("step", [][]core.ProviderStreamEvent{finalStep("recovered")})
	a := agent.NewAgent(prov, nil, 0)
	a.SetLoopProvider(loop.Loop{})
	s := NewServer(a, tools, probe, nil, nil, nil)
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)

	if code, body := postContinue(t, ts, "s1"); code != http.StatusOK {
		t.Fatalf("POST /sessions/s1/resume answered %d %q, want 200", code, body)
	}
	waitFor(t, "the resume run finished", func() bool { return !s.runs.active("s1") })
	waitFor(t, "the interrupted result persists", func() bool {
		msgs, err := base.GetMessages(context.Background(), "s1")
		if err != nil {
			return false
		}
		for _, m := range msgs {
			if r, ok := m.(core.ToolResult); ok && r.ToolCallID == "cShell" {
				if !r.IsError || !strings.Contains(r.Content, "interrupted") {
					t.Errorf("recovered result = %+v, want the interrupted shape", r)
				}
				return true
			}
		}
		return false
	})
	if probe.overlap.Load() {
		t.Error("the run's first result write landed while the Continue ledger settle was in flight")
	}
	if got := ran.Load(); got != 0 {
		t.Errorf("the cut call ran %d time(s), want 0", got)
	}
}

// liveStopLoop is a run live at a clean stop: the assistant message with one tool call is
// on the wire, the call is running, and the loop waits. It never cancels or unwinds - a
// clean stop ends a live run by the process ending, never by a result landing.
type liveStopLoop struct {
	mu      sync.Mutex
	started map[string]chan struct{}
	release chan struct{}
}

func newLiveStopLoop(sessions ...string) *liveStopLoop {
	l := &liveStopLoop{started: map[string]chan struct{}{}, release: make(chan struct{})}
	for _, id := range sessions {
		l.started[id] = make(chan struct{})
	}
	return l
}

func (l *liveStopLoop) Run(ctx context.Context, opts agent.LoopOptions) error {
	sessionID := agent.SessionIDFromContext(ctx)
	call := core.ToolCall{ID: "cLive", Name: "probe.hang", Arguments: map[string]any{"n": "1"}}
	opts.Events <- core.AgentStart{Type: "agent_start"}
	opts.Events <- core.TurnStart{Type: "turn_start", Turn: 1}
	opts.Events <- core.StreamEvent{Event: core.ResponseChunk{Type: "response_chunk", Content: "working"}}
	opts.Events <- core.StreamEvent{Event: core.ToolCallEvent{Type: "tool_call", ToolCall: call}}
	opts.Events <- core.StreamEvent{Event: core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"}}
	if sink := agent.RunTurnSink(ctx); sink != nil {
		persistCtx := context.WithoutCancel(ctx)
		for _, msg := range agent.PersistInput(ctx) {
			_ = sink.AppendTurnMessage(persistCtx, msg)
		}
		_ = sink.AppendTurnMessage(persistCtx, core.Assistant{Content: "working", ToolCalls: []core.ToolCall{call}})
	}
	l.mu.Lock()
	ch := l.started[sessionID]
	l.mu.Unlock()
	if ch != nil {
		close(ch)
	}
	<-l.release
	return nil
}

func (l *liveStopLoop) waitStarted(t *testing.T, sessionID string) {
	t.Helper()
	l.mu.Lock()
	ch := l.started[sessionID]
	l.mu.Unlock()
	if ch == nil {
		t.Fatalf("liveStopLoop has no start channel for %s", sessionID)
	}
	select {
	case <-ch:
	case <-time.After(testWaitTimeout):
		t.Fatalf("timed out waiting for the live run on %s", sessionID)
	}
}

// readLiveRuns decodes the clean-stop marker (nil when the file is absent).
func readLiveRuns(t *testing.T, home string) *liveRunsMarker {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, liveRunsFileName))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("read %s: %v", liveRunsFileName, err)
	}
	var m liveRunsMarker
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("decode %s: %v (%s)", liveRunsFileName, err, data)
	}
	return &m
}

// writeLiveRuns writes the clean-stop marker a clean stop leaves in the home.
func writeLiveRuns(t *testing.T, home string, sessions ...string) {
	t.Helper()
	data, err := json.Marshal(liveRunsMarker{Sessions: sessions})
	if err != nil {
		t.Fatalf("encode marker: %v", err)
	}
	if err := os.WriteFile(filepath.Join(home, liveRunsFileName), data, 0o600); err != nil {
		t.Fatalf("write marker: %v", err)
	}
}

// markerGone reports whether the clean-stop marker file is gone.
func markerGone(home string) bool {
	_, err := os.Stat(filepath.Join(home, liveRunsFileName))
	return os.IsNotExist(err)
}

// startLiveRuns opens the clean-stop test's store and home, starts one chat run per
// session on a live loop, and leaves every run mid-tool on the wire.
func startLiveRuns(t *testing.T, home string, sessions ...string) (*store.Store, *Server, *liveStopLoop) {
	t.Helper()
	t.Setenv("OMEGA_HOME", home)
	dsn := filepath.Join(home, "data", "omega.db")
	st, err := store.Open(dsn)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	live := newLiveStopLoop(sessions...)
	prov := newStepProvider("step")
	a := agent.NewAgent(prov, nil, 0)
	a.SetLoopProvider(live)
	ran := map[string]*atomic.Int32{}
	tools := probeTools(ran, "probe.hang")
	s := NewServer(a, tools, st, nil, nil, nil)
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)

	var chans []struct {
		cancel context.CancelFunc
		resp   *http.Response
	}
	for _, id := range sessions {
		if err := st.CreateSession(context.Background(), id, "", ""); err != nil {
			t.Fatalf("create session %s: %v", id, err)
		}
		muteTitles(t, st, id)
		resp, cancel, _ := postChatStream(t, ts, id)
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			cancel()
			t.Fatalf("chat %s status = %d, want 200", id, resp.StatusCode)
		}
		live.waitStarted(t, id)
		chans = append(chans, struct {
			cancel context.CancelFunc
			resp   *http.Response
		}{cancel, resp})
	}
	for _, c := range chans {
		detachClient(c.cancel, c.resp)
	}
	for _, id := range sessions {
		waitFor(t, "run live in the hub for "+id, func() bool { return s.runs.active(id) })
		if !s.cutRun(id) {
			t.Fatalf("session %s holds no cut run on the wire after its live run started", id)
		}
	}
	return st, s, live
}

// TestCleanStopResumesTheLiveRunsAndAnotherCutChatWaits: a clean stop names the sessions
// that held a live run; the next start resumes them by themselves through the Continue
// path (the lost results land first, the note lands, the model decides), the marker is gone
// and a chat the stop did not name keeps its Continue line and runs nothing.
func TestCleanStopResumesTheLiveRunsAndAnotherCutChatWaits(t *testing.T) {
	home := t.TempDir()
	st, s1, _ := startLiveRuns(t, home, "s1", "s2")
	seedCutChat(t, st, "s3", cutChatSeed{
		inline: core.ToolCall{ID: "cOld", Name: "probe.old", Arguments: map[string]any{"n": "9"}},
	})
	chatFile := filepath.Join(home, "data", "sessions", "s3.jsonl")
	s3Before, err := os.ReadFile(chatFile)
	if err != nil {
		t.Fatalf("read s3 chat file: %v", err)
	}

	s1.CleanStop()
	marker := readLiveRuns(t, home)
	if marker == nil {
		t.Fatalf("clean stop wrote no %s marker", liveRunsFileName)
	}
	if len(marker.Sessions) != 2 || marker.Sessions[0] != "s1" || marker.Sessions[1] != "s2" {
		t.Fatalf("clean-stop marker = %v, want the two live sessions [s1 s2]", marker.Sessions)
	}

	// The start after the stop: a fresh server over the same store and home.
	ran := map[string]*atomic.Int32{}
	tools := probeTools(ran, "probe.hang", "probe.old")
	prov := newWakeScripted("step", [][]core.ProviderStreamEvent{finalStep("continued"), finalStep("continued")})
	a := agent.NewAgent(prov, nil, 0)
	a.SetLoopProvider(loop.Loop{})
	s2 := NewServer(a, tools, st, nil, nil, nil)
	logs := &captureLogger{}
	s2.BindInspectSeams(logs)
	s2.BootResume()

	if !markerGone(home) {
		t.Errorf("the clean-stop marker survived the start - it is used once")
	}
	waitFor(t, "both resumed runs finished", func() bool {
		return s2.wakeLaunchCount("s1") == 1 && s2.wakeLaunchCount("s2") == 1 &&
			!s2.runs.active("s1") && !s2.runs.active("s2")
	})
	for _, id := range []string{"s1", "s2"} {
		id := id
		waitFor(t, "the resume note persisted in "+id, func() bool {
			msgs, err := st.GetMessages(context.Background(), id)
			return err == nil && countResumeNotes(msgs) == 1
		})
		msgs, err := st.GetMessages(context.Background(), id)
		if err != nil {
			t.Fatalf("read %s messages: %v", id, err)
		}
		firstResult, note := -1, -1
		results := 0
		for i, m := range msgs {
			switch v := m.(type) {
			case core.ToolResult:
				if v.ToolCallID != "cLive" {
					continue
				}
				results++
				if firstResult == -1 {
					firstResult = i
				}
				if !strings.Contains(v.Content, "interrupted") {
					t.Errorf("%s lost result = %q, want the interrupted wording", id, v.Content)
				}
			case core.User:
				if note == -1 && strings.Contains(v.Content, resumeNoteText) {
					note = i
				}
			}
		}
		if results != 1 {
			t.Errorf("%s lost results for cLive = %d, want 1", id, results)
		}
		if firstResult == -1 || note == -1 || note < firstResult {
			t.Errorf("%s order: first lost result at %d, note at %d - the lost results land first", id, firstResult, note)
		}
	}
	if got := prov.calls.Load(); got != 2 {
		t.Errorf("model calls after the start = %d, want 2 (one per resumed run)", got)
	}
	for name, counter := range ran {
		if got := counter.Load(); got != 0 {
			t.Errorf("tool %s ran %d time(s), want 0", name, got)
		}
	}

	// The chat the clean stop did not name: the Continue line, nothing run, same chat file.
	if s2.wakeLaunchCount("s3") != 0 {
		t.Errorf("the unnamed cut chat launched %d runs, want 0", s2.wakeLaunchCount("s3"))
	}
	if !s2.cutRun("s3") {
		t.Errorf("the unnamed cut chat lost its Continue line")
	}
	if msgs, err := st.GetMessages(context.Background(), "s3"); err == nil && countResumeNotes(msgs) != 0 {
		t.Errorf("the unnamed cut chat got %d resume notes, want 0", countResumeNotes(msgs))
	}
	s3After, err := os.ReadFile(chatFile)
	if err != nil {
		t.Fatalf("read s3 chat file after the start: %v", err)
	}
	if !bytes.Equal(s3Before, s3After) {
		t.Errorf("the start changed the unnamed cut chat's file (%d -> %d bytes)", len(s3Before), len(s3After))
	}
	line := logs.lines()
	if !strings.Contains(line, "resumed after the clean stop: s1, s2") {
		t.Errorf("boot log does not name both resumed sessions: %s", line)
	}
	if !strings.Contains(line, "waiting for Continue: s3") {
		t.Errorf("boot log does not name the waiting session: %s", line)
	}
}

// TestBootResumeWithoutTheMarkerResumesNothing: a start with no clean-stop marker (a
// crash, a power cut, a kill) starts nothing; every cut chat keeps its Continue line.
func TestBootResumeWithoutTheMarkerResumesNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	dsn := filepath.Join(home, "data", "omega.db")
	st, err := store.Open(dsn)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	seedCutChat(t, st, "s1", cutChatSeed{
		inline: core.ToolCall{ID: "cCut", Name: "probe.inline"},
	})
	ran := map[string]*atomic.Int32{}
	tools := probeTools(ran, "probe.inline")
	prov := newWakeScripted("step", [][]core.ProviderStreamEvent{finalStep("continued")})
	a := agent.NewAgent(prov, nil, 0)
	a.SetLoopProvider(loop.Loop{})
	s := NewServer(a, tools, st, nil, nil, nil)
	logs := &captureLogger{}
	s.BindInspectSeams(logs)

	s.BootResume()

	if got := s.wakeLaunchCount("s1"); got != 0 {
		t.Errorf("a start with no marker launched %d run(s), want 0", got)
	}
	if got := prov.calls.Load(); got != 0 {
		t.Errorf("a start with no marker made %d model call(s), want 0", got)
	}
	if got := ran["probe.inline"].Load(); got != 0 {
		t.Errorf("a start with no marker ran the cut tool %d time(s), want 0", got)
	}
	if !s.cutRun("s1") {
		t.Error("the cut chat lost its Continue line")
	}
	if msgs, err := st.GetMessages(context.Background(), "s1"); err == nil && countResumeNotes(msgs) != 0 {
		t.Errorf("the cut chat got %d resume note(s), want 0", countResumeNotes(msgs))
	}
	if line := logs.lines(); !strings.Contains(line, "resumed after the clean stop: none") || !strings.Contains(line, "waiting for Continue: s1") {
		t.Errorf("boot log does not name the waiting session: %s", line)
	}
}

// TestBootResumeOffSettingStartsNothing: the start setting turns the resuming off for one
// start. The sessions in the marker are found, nothing runs, no model call and no tool
// happens, every chat file keeps its bytes, and one log line says so.
func TestBootResumeOffSettingStartsNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	t.Setenv(resumeOnStartEnv, "0")
	dsn := filepath.Join(home, "data", "omega.db")
	st, err := store.Open(dsn)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	seedCutChat(t, st, "s1", cutChatSeed{
		inline: core.ToolCall{ID: "cOne", Name: "probe.inline"},
	})
	seedCutChat(t, st, "s2", cutChatSeed{
		ledger: core.ToolCall{ID: "cTwo", Name: "probe.ledger"},
	})
	writeLiveRuns(t, home, "s1", "s2")
	sessions := filepath.Join(home, "data", "sessions")
	before := map[string][]byte{}
	for _, id := range []string{"s1", "s2"} {
		b, err := os.ReadFile(filepath.Join(sessions, id+".jsonl"))
		if err != nil {
			t.Fatalf("read %s chat file: %v", id, err)
		}
		before[id] = b
	}

	ran := map[string]*atomic.Int32{}
	tools := probeTools(ran, "probe.inline", "probe.ledger")
	prov := newWakeScripted("step", [][]core.ProviderStreamEvent{finalStep("continued")})
	a := agent.NewAgent(prov, nil, 0)
	a.SetLoopProvider(loop.Loop{})
	s := NewServer(a, tools, st, nil, nil, nil)
	logs := &captureLogger{}
	s.BindInspectSeams(logs)

	s.BootResume()

	if !markerGone(home) {
		t.Error("the marker survived the start with the resuming off - it is used once")
	}
	for _, id := range []string{"s1", "s2"} {
		if got := s.wakeLaunchCount(id); got != 0 {
			t.Errorf("%s launched %d run(s) with the resuming off, want 0", id, got)
		}
		after, err := os.ReadFile(filepath.Join(sessions, id+".jsonl"))
		if err != nil {
			t.Fatalf("read %s chat file after the start: %v", id, err)
		}
		if !bytes.Equal(before[id], after) {
			t.Errorf("%s chat file changed with the resuming off (%d -> %d bytes)", id, len(before[id]), len(after))
		}
	}
	if got := prov.calls.Load(); got != 0 {
		t.Errorf("the setting made %d model call(s), want 0", got)
	}
	for name, counter := range ran {
		if got := counter.Load(); got != 0 {
			t.Errorf("tool %s ran %d time(s) with the resuming off, want 0", name, got)
		}
	}
	line := logs.lines()
	if !strings.Contains(line, resumeOnStartEnv) || !strings.Contains(line, "resumed by themselves: none") {
		t.Errorf("the boot log does not say the resuming is off: %s", line)
	}
}

// TestBootResumeNeverResumesAnEphemeralSession: an ephemeral id in the marker never
// resumes; the marker is still read and removed at the start.
func TestBootResumeNeverResumesAnEphemeralSession(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	dsn := filepath.Join(home, "data", "omega.db")
	st, err := store.Open(dsn)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	writeLiveRuns(t, home, "eph-run", "sNotCut")

	prov := newWakeScripted("step", [][]core.ProviderStreamEvent{finalStep("continued")})
	a := agent.NewAgent(prov, nil, 0)
	a.SetLoopProvider(loop.Loop{})
	s := NewServer(a, nil, st, nil, nil, nil)
	s.BootResume()

	if got := s.wakeLaunchCount("eph-run"); got != 0 {
		t.Errorf("the ephemeral session launched %d run(s), want 0", got)
	}
	if got := prov.calls.Load(); got != 0 {
		t.Errorf("the ephemeral marker entry made %d model call(s), want 0", got)
	}
	if s.runs.count() != 0 {
		t.Errorf("the start left %d live run(s), want 0", s.runs.count())
	}
	if !markerGone(home) {
		t.Error("the marker survived the start")
	}
}

// TestCleanStopReplacesAnEarlierMarker: the marker is replaced at every stop, so a stop
// with no live run never leaves an older stop's sessions behind.
func TestCleanStopReplacesAnEarlierMarker(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	writeLiveRuns(t, home, "sOld")
	s := NewServer(nil, nil, nil, nil, nil, nil)

	s.CleanStop()

	marker := readLiveRuns(t, home)
	if marker == nil {
		t.Fatalf("clean stop wrote no %s marker", liveRunsFileName)
	}
	if len(marker.Sessions) != 0 {
		t.Errorf("marker after a stop with no live run = %v, want empty", marker.Sessions)
	}
}
