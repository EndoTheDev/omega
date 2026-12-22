package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/loop"
	"github.com/EndoTheDev/omega/agent/testutil"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/store"
)

// sessionContextOf drives GET /sessions/{id}/context and decodes the answer.
func sessionContextOf(t *testing.T, s *Server, path string) (int, sessionContextInfo) {
	t.Helper()
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	var out sessionContextInfo
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: status = %d (body: %s)", path, rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s: decode: %v", path, err)
	}
	return rec.Code, out
}

// TestSessionContextProbe: the model-switch dialog's two numbers - the live context
// estimate of the session's active path and the TARGET slot's window, probed through the
// provider instance the slot names. A provider that cannot report a window floors at
// DefaultContextWindow, exactly like /models.
func TestSessionContextProbe(t *testing.T) {
	s, st, backup, _ := newInstanceTestServer(t)
	backup.contextWindow = 4096
	ctx := context.Background()
	if err := st.CreateSession(ctx, "ctx1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	// 20000 chars at the estimate's 4 chars/token = 5000 tokens of live context.
	if err := st.AppendMessage(ctx, "ctx1", core.NewUser(strings.Repeat("x", 20000))); err != nil {
		t.Fatalf("append message: %v", err)
	}

	_, base := sessionContextOf(t, s, "/sessions/ctx1/context")
	if base.Tokens != 5000 {
		t.Fatalf("tokens = %d, want 5000 (the active-path estimate)", base.Tokens)
	}
	if base.Calls != 0 {
		t.Fatalf("calls = %d, want 0 - no assistant record on the path carries a report", base.Calls)
	}
	if base.ContextWindow != agent.DefaultContextWindow {
		t.Fatalf("window = %d, want the DefaultContextWindow floor for a silent provider",
			base.ContextWindow)
	}

	_, picked := sessionContextOf(t, s, "/sessions/ctx1/context?model=backup:backup-model")
	if picked.ContextWindow != 4096 {
		t.Fatalf("window = %d, want 4096 (the picked instance's own model)", picked.ContextWindow)
	}
	if picked.Model != "backup:backup-model" {
		t.Fatalf("model = %q, want the picked slot echoed", picked.Model)
	}
	if picked.Tokens != base.Tokens {
		t.Fatalf("tokens changed with the target model: %d -> %d", base.Tokens, picked.Tokens)
	}

	// No query: the session's own pin answers the window.
	if err := st.SetSessionModel(ctx, "ctx1", "backup:backup-model"); err != nil {
		t.Fatalf("pin model: %v", err)
	}
	_, pinned := sessionContextOf(t, s, "/sessions/ctx1/context")
	if pinned.ContextWindow != 4096 || pinned.Model != "backup:backup-model" {
		t.Fatalf("pinned probe = %+v, want the session's own slot", pinned)
	}

	// An unknown session is a 404, never a zeroed answer.
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sessions/nope/context", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown session status = %d, want 404", rec.Code)
	}

	// An unknown ephemeral id is a 404 too (expired or never minted).
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sessions/eph-missing/context", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown ephemeral status = %d, want 404", rec.Code)
	}
}

// TestSessionContextProbeMethodGuard: the probe is a read.
func TestSessionContextProbeMethodGuard(t *testing.T) {
	s, _, _, _ := newInstanceTestServer(t)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/sessions/ctx1/context", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}

// TestSessionContextRunTokensIsOneRun: the meter's number is the ACTIVE branch's LATEST
// run, never the session lifetime sum. Two turns report 100+20 then 140+25: the endpoint
// answers turn 2's 165 while the row keeps adding to 240+45 - the ledger is not reset.
func TestSessionContextRunTokensIsOneRun(t *testing.T) {
	prov := testutil.NewScripts[agent.Provider]("fake",
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "one"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop",
				PromptEvalCount: ptrInt(100), EvalCount: ptrInt(20)},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "two"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop",
				PromptEvalCount: ptrInt(140), EvalCount: ptrInt(25)},
		},
	)
	a := agent.NewAgent(prov, nil, 0)
	a.SetLoopProvider(loop.Loop{})
	s := NewServer(a, nil, nil, nil, nil, nil)
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	s.store = st
	ctx := context.Background()
	if err := st.CreateSession(ctx, "rk1", "", "labeled"); err != nil {
		t.Fatalf("create session: %v", err)
	}

	if code := postChat(s, "rk1"); code != http.StatusOK {
		t.Fatalf("turn 1 status = %d, want 200", code)
	}
	if code := postChat(s, "rk1"); code != http.StatusOK {
		t.Fatalf("turn 2 status = %d, want 200", code)
	}

	_, info := sessionContextOf(t, s, "/sessions/rk1/context")
	if info.RunTokens != 165 {
		t.Fatalf("run_tokens = %d, want 165 (turn 2's own report, never the two-turn sum)", info.RunTokens)
	}
	if info.Calls != 2 {
		t.Fatalf("calls = %d, want 2 - one provider call per turn, both reports on the path", info.Calls)
	}
	if info.Tokens == 0 || info.Tokens == info.RunTokens {
		t.Fatalf("tokens = %d, want the wire estimate beside the reported number", info.Tokens)
	}

	sess, err := st.GetSession(ctx, "rk1")
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if sess.PromptTokens != 240 || sess.CompletionTokens != 45 {
		t.Fatalf("ledger = %d/%d, want 240/45 - the lifetime sum still adds across runs",
			sess.PromptTokens, sess.CompletionTokens)
	}
	if sess.LastRun == nil || sess.LastRun.PromptTokens != 140 || sess.LastRun.CompletionTokens != 25 {
		t.Fatalf("last_run = %+v, want the row's own run usage 140/25", sess.LastRun)
	}
}

// TestSessionContextProbeWhileStreaming: the model-switch probe resolves a slot's window
// through WithModel on the same provider a detached run is streaming with. The copy must
// not race the stream's request snapshot and call-count writes.
func TestSessionContextProbeWhileStreaming(t *testing.T) {
	prov := testutil.New[agent.Provider]("fake",
		core.ResponseChunk{Type: "response_chunk", Content: "hi"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	).WithDelay(20 * time.Millisecond)
	a := agent.NewAgent(prov, nil, 0)
	s := NewServer(a, nil, nil, nil, nil, nil)
	streaming := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		ch := prov.Stream(context.Background(), []core.Message{core.NewUser("hi")}, nil)
		close(streaming)
		for range ch {
		}
	}()
	<-streaming
	if got := s.contextWindowFor("other-model"); got != 8192 {
		t.Fatalf("contextWindowFor = %d, want 8192", got)
	}
	<-done
}

// TestSessionContextRunTokensToolRound: a tool-using run makes one provider call per
// tool round, and every call re-sends the same wire - so the run's CONTEXT is the
// closing call's report, never the sum over calls (that is the cost ledger's figure,
// which the row keeps adding). One run, one echo round, calls reporting 7000+20 then
// 7040+100.
func TestSessionContextRunTokensToolRound(t *testing.T) {
	prov := testutil.NewScripts[agent.Provider]("fake",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call",
				ToolCall: core.ToolCall{ID: "c1", Name: "echo", Arguments: map[string]any{"msg": "hi"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call",
				PromptEvalCount: ptrInt(7000), EvalCount: ptrInt(20)},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "done"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop",
				PromptEvalCount: ptrInt(7040), EvalCount: ptrInt(100)},
		},
	)
	tools := map[string]core.Tool{
		"echo": {
			Description: "Echo back",
			Parameters:  map[string]any{"type": "object", "properties": map[string]any{"msg": map[string]any{"type": "string"}}},
			Run: func(_ context.Context, args map[string]any) (string, error) {
				msg, _ := args["msg"].(string)
				return msg, nil
			},
		},
	}
	a := agent.NewAgent(prov, tools, 0)
	a.SetLoopProvider(loop.Loop{})
	s := NewServer(a, nil, nil, nil, nil, nil)
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	s.store = st
	ctx := context.Background()
	if err := st.CreateSession(ctx, "rk3", "", "labeled"); err != nil {
		t.Fatalf("create session: %v", err)
	}

	if code := postChat(s, "rk3"); code != http.StatusOK {
		t.Fatalf("run status = %d, want 200", code)
	}

	_, info := sessionContextOf(t, s, "/sessions/rk3/context")
	if info.RunTokens != 7140 {
		t.Fatalf("run_tokens = %d, want 7140 (the closing call's own report, never the two-call sum)",
			info.RunTokens)
	}
	if info.Calls != 2 {
		t.Fatalf("calls = %d, want 2 - the tool round and the closing call each wrote a stamped record",
			info.Calls)
	}

	sess, err := st.GetSession(ctx, "rk3")
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if sess.PromptTokens != 14040 || sess.CompletionTokens != 120 {
		t.Fatalf("ledger = %d/%d, want 14040/120 - the lifetime sum keeps summing every call",
			sess.PromptTokens, sess.CompletionTokens)
	}
	if sess.LastRun == nil || sess.LastRun.PromptTokens != 7040 || sess.LastRun.CompletionTokens != 100 {
		t.Fatalf("last_run = %+v, want the row's own figure 7040/100 - the row agrees with run_tokens",
			sess.LastRun)
	}
}

// TestSessionContextRunTokensFollowsVariant: a retry sibling set answers with ONE run's
// usage, and a variant switch moves it to the selected branch's own latest run - the
// session row's last_run follows the same read.
func TestSessionContextRunTokensFollowsVariant(t *testing.T) {
	s, st, _, _ := newInstanceTestServer(t)
	ctx := context.Background()
	if err := st.CreateSession(ctx, "rk2", "", "labeled"); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := st.AppendMessage(ctx, "rk2", core.NewUser("hi")); err != nil {
		t.Fatalf("append user: %v", err)
	}
	view, err := st.GetActiveView(ctx, "rk2")
	if err != nil || len(view.Path) != 1 {
		t.Fatalf("view = %+v, %v; want the one user row", view.Path, err)
	}
	userID := core.MsgID(view.Path[0].ID)
	first := core.NewAssistant("first answer")
	first.PromptTokens, first.CompletionTokens = 1000, 100
	if err := st.AppendMessage(ctx, "rk2", core.WithParentID(first, userID)); err != nil {
		t.Fatalf("append first run: %v", err)
	}
	second := core.NewAssistant("second answer")
	second.PromptTokens, second.CompletionTokens = 2000, 200
	if err := st.AppendMessage(ctx, "rk2", core.WithParentID(second, userID)); err != nil {
		t.Fatalf("append second run: %v", err)
	}

	// The newest sibling is active with no selector recorded: one run's usage, not 3300.
	_, info := sessionContextOf(t, s, "/sessions/rk2/context")
	if info.RunTokens != 2200 {
		t.Fatalf("run_tokens = %d, want 2200 (the active sibling's own run)", info.RunTokens)
	}

	// Select the FIRST sibling: the meter and the row both move to that branch's run.
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/sessions/rk2/variants",
		strings.NewReader(`{"message_id": "`+userID+`", "select": 0}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("variant select status = %d (body: %s)", rec.Code, rec.Body.String())
	}
	_, picked := sessionContextOf(t, s, "/sessions/rk2/context")
	if picked.RunTokens != 1100 {
		t.Fatalf("run_tokens after switch = %d, want 1100 (the selected branch's run)", picked.RunTokens)
	}
	if picked.Calls != 1 {
		t.Fatalf("calls after switch = %d, want 1 - the selected branch's one stamped record", picked.Calls)
	}
	sess, err := st.GetSession(ctx, "rk2")
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if sess.LastRun == nil || sess.LastRun.PromptTokens != 1000 || sess.LastRun.CompletionTokens != 100 {
		t.Fatalf("last_run after switch = %+v, want the selected branch's 1000/100", sess.LastRun)
	}
}

// TestSessionContextCallsCountsStampedRecords: the hover's call count is the number of
// assistant records on the active path that carry a provider report. An unstamped
// record (a call that reported no usage) is not a counted call, and a stamped one is
// one call - the count is not the message count.
func TestSessionContextCallsCountsStampedRecords(t *testing.T) {
	s, st, _, _ := newInstanceTestServer(t)
	ctx := context.Background()
	if err := st.CreateSession(ctx, "ck1", "", "labeled"); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := st.AppendMessage(ctx, "ck1", core.NewUser("hi")); err != nil {
		t.Fatalf("append user: %v", err)
	}
	stamped := core.NewAssistant("first answer")
	stamped.PromptTokens, stamped.CompletionTokens = 7000, 20
	if err := st.AppendMessage(ctx, "ck1", stamped); err != nil {
		t.Fatalf("append stamped run: %v", err)
	}
	if err := st.AppendMessage(ctx, "ck1", core.NewAssistant("a call that reported nothing")); err != nil {
		t.Fatalf("append unstamped run: %v", err)
	}
	closing := core.NewAssistant("second answer")
	closing.PromptTokens, closing.CompletionTokens = 7040, 100
	if err := st.AppendMessage(ctx, "ck1", closing); err != nil {
		t.Fatalf("append closing run: %v", err)
	}

	_, info := sessionContextOf(t, s, "/sessions/ck1/context")
	if info.Calls != 2 {
		t.Fatalf("calls = %d, want 2 - the unstamped record is not a reported call", info.Calls)
	}
	if info.RunTokens != 7140 {
		t.Fatalf("run_tokens = %d, want 7140 (the newest stamped report)", info.RunTokens)
	}
}
