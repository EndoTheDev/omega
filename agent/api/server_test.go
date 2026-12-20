package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/store"
	"github.com/EndoTheDev/omega/llm"
)

// mockProvider is a scripted Provider for http_channel tests. Each call
// returns the next scripted stream; the final script repeats so loops
// that must keep going stay alive. The call counter lives behind a
// mutex - title generation streams concurrently with the main run.
type mockProvider struct {
	modelName     string
	scripts       [][]core.ProviderStreamEvent
	mu            *sync.Mutex
	calls         *int
	thinkingLevel string
	seenLevels    *[]string
	seenModels    *[]string
	// contextWindow is what ModelInfo reports; 0 = "cannot report one", the shape a few
	// real providers answer and every caller floors at DefaultContextWindow.
	contextWindow int
}

// sseFrame is one parsed SSE frame.
type sseFrame struct {
	event string
	data  []byte
}

func newMockProvider(modelName string, scripts ...[]core.ProviderStreamEvent) *mockProvider {
	calls := 0
	levels := []string{}
	models := []string{}
	return &mockProvider{
		modelName:  modelName,
		scripts:    scripts,
		mu:         &sync.Mutex{},
		calls:      &calls,
		seenLevels: &levels,
		seenModels: &models,
	}
}

func (m *mockProvider) ModelName() string { return m.modelName }

func (m *mockProvider) SetThinkingLevel(level string) { m.thinkingLevel = level }

// WithThinkingLevel returns a copy at the given thinking level under
// the same lock-free value-copy discipline as WithModel: the receiver
// is untouched, so concurrent derivations stay isolated. thinkingLevel
// is read by tests; Stream itself never touches it.
func (m *mockProvider) WithThinkingLevel(level string) agent.Provider {
	cp := *m
	cp.thinkingLevel = level
	return &cp
}

func (m *mockProvider) WithModel(model string) agent.Provider {
	cp := *m
	cp.modelName = model
	return &cp
}

func (m *mockProvider) ListModels() ([]string, error) {
	return []string{"test-model", "other-model"}, nil
}

func (m *mockProvider) ModelInfo() (llm.ModelInfo, error) {
	return llm.ModelInfo{ContextWindow: m.contextWindow}, nil
}

func (m *mockProvider) Stream(_ context.Context, _ []core.Message, _ []llm.ToolSchema) <-chan core.ProviderStreamEvent {
	m.mu.Lock()
	*m.seenLevels = append(*m.seenLevels, m.thinkingLevel)
	*m.seenModels = append(*m.seenModels, m.modelName)
	m.mu.Unlock()
	events := make(chan core.ProviderStreamEvent)
	go func() {
		defer close(events)
		index := m.nextIndex()
		if index >= len(m.scripts) {
			index = len(m.scripts) - 1
		}
		if index >= 0 {
			for _, e := range m.scripts[index] {
				events <- e
			}
		}
	}()
	return events
}

// nextIndex hands out the next script index under the lock. The increment happens here,
// not after streaming, so concurrent callers cannot claim the same script.
func (m *mockProvider) nextIndex() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	index := *m.calls
	*m.calls++
	return index
}

// servedModelNames copies the model behind every Stream call.
func (m *mockProvider) servedModelNames() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), *m.seenModels...)
}

func scripted(events ...core.ProviderStreamEvent) []core.ProviderStreamEvent { return events }

func newTestServer() *Server {
	provider := newMockProvider("mock",
		scripted(
			core.ResponseChunk{Type: "response_chunk", Content: "hello"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		),
	)
	a := agent.NewAgent(provider, nil, 0)
	a.SetLoopProvider(testLoop{})
	return NewServer(a, nil, nil, nil, nil, nil)
}

// testLoop is a minimal loop for http_channel tests. It mirrors the real loop's event
// sequence AND its turn-copy persistence: the caller's PersistInput writes first, then
// the streamed turn's assistant record - built from the content the provider actually
// sent, the same shape the real loop persists.
type testLoop struct{}

// testToolProvider is a stub ToolProvider for the /tools inventory test.
type testToolProvider struct{ tools map[string]core.Tool }

func (p testToolProvider) Tools() map[string]core.Tool { return p.tools }

func (testLoop) Run(ctx context.Context, opts agent.LoopOptions) error {
	sink := agent.RunTurnSink(ctx)
	persistCtx := context.WithoutCancel(ctx)
	persist := func(msg core.Message) {
		if sink == nil {
			return
		}
		_ = sink.AppendTurnMessage(persistCtx, msg)
	}
	for _, msg := range agent.PersistInput(ctx) {
		persist(msg)
	}
	start := core.AgentStart{Type: "agent_start", ModelName: ""}
	if opts.Provider != nil {
		start.ModelName = opts.Provider.ModelName()
	}
	opts.Events <- start
	opts.Events <- core.TurnStart{Type: "turn_start", Turn: 1}
	if opts.Provider == nil {
		opts.Events <- core.AgentEnd{Type: "agent_end", FinishReason: "error", Error: "no provider configured"}
		return nil
	}
	var content strings.Builder
	persisted := false
	for event := range opts.Provider.Stream(ctx, opts.Messages, nil) {
		if chunk, ok := event.(core.ResponseChunk); ok {
			content.WriteString(chunk.Content)
		}
		opts.Events <- core.StreamEvent{Event: event}
		if end, ok := event.(core.StreamEnd); ok && end.FinishReason == "stop" {
			// Persist BEFORE the event, like the real loop: a reload mid-run must find.
			assistant := core.NewAssistant(content.String())
			persist(assistant)
			persisted = true
			opts.Events <- core.AssistantMessageEvent{Type: "assistant_message", Message: assistant}
			opts.Events <- core.TurnEnd{Type: "turn_end", Turn: 1, ToolCalls: 0}
			opts.Events <- core.AgentEnd{Type: "agent_end", Turns: 1, FinishReason: "stop", Message: assistant}
		}
	}
	// The stream unwound without a stop StreamEnd.
	if !persisted && content.Len() > 0 {
		persist(core.NewAssistant(content.String()))
	}
	return nil
}

// newTestServerWithStore returns a server with an in-memory store and a handle.
func newTestServerWithStore(t *testing.T) (*Server, *store.Store) {
	t.Helper()
	s := newTestServer()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	s.store = st
	return s, st
}

func TestModels(t *testing.T) {
	s := newTestServer()
	req := httptest.NewRequest(http.MethodGet, "/models", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body struct {
		Current      string              `json:"current"`
		Models       []string            `json:"models"`
		Capabilities map[string][]string `json:"capabilities"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Current != "mock" {
		t.Fatalf("current = %q, want mock", body.Current)
	}
	if len(body.Models) != 2 || body.Models[0] != "test-model" || body.Models[1] != "other-model" {
		t.Fatalf("models = %v, want [test-model, other-model]", body.Models)
	}
	if len(body.Capabilities) != 0 {
		t.Fatalf("capabilities = %v, want absent for a name-only provider", body.Capabilities)
	}
}

// noWindowProvider reports no context window: the keypool/ollama-cloud shape.
type noWindowProvider struct{ modelName string }

func (p *noWindowProvider) ModelName() string                       { return p.modelName }
func (p *noWindowProvider) SetThinkingLevel(string)                 {}
func (p *noWindowProvider) WithModel(m string) agent.Provider       { return &noWindowProvider{modelName: m} }
func (p *noWindowProvider) WithThinkingLevel(string) agent.Provider { return p }
func (p *noWindowProvider) ListModels() ([]string, error)           { return []string{p.modelName}, nil }
func (p *noWindowProvider) ModelInfo() (llm.ModelInfo, error)       { return llm.ModelInfo{}, nil }
func (p *noWindowProvider) Stream(context.Context, []core.Message, []llm.ToolSchema) <-chan core.ProviderStreamEvent {
	ch := make(chan core.ProviderStreamEvent)
	close(ch)
	return ch
}

// TestModelsUnknownContextWindow: a provider that cannot report a window answers the
// named unknown sentinel, never a fabricated 32k the picker would show as truth.
func TestModelsUnknownContextWindow(t *testing.T) {
	a := agent.NewAgent(&noWindowProvider{modelName: "silent-window"}, nil, 0)
	a.SetLoopProvider(testLoop{})
	s := NewServer(a, nil, nil, nil, nil, nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/models", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body struct {
		ContextWindow *int `json:"context_window"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.ContextWindow == nil {
		t.Fatal("context_window missing from the /models payload")
	}
	if *body.ContextWindow != unknownContextWindow {
		t.Fatalf("context_window = %d, want the unknown sentinel %d", *body.ContextWindow, unknownContextWindow)
	}
}

// TestSessionCreateMintFailure: a failed id mint refuses the create with a 500 and writes
// no row - never a predictable fallback id at the trust boundary. The seam is the only way
// to reach the path: the platform CSPRNG behind agent.NewSessionID does not fail on its own.
func TestSessionCreateMintFailure(t *testing.T) {
	s, st := newTestServerWithStore(t)
	s.newSessionID = func() (string, error) { return "", fmt.Errorf("entropy source failed") }

	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/sessions", strings.NewReader("{}")))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 (body: %s)", rec.Code, rec.Body.String())
	}
	rows, err := st.ListSessions(context.Background())
	if err != nil {
		t.Fatalf("list sessions: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("mint failure wrote %d session rows, want 0", len(rows))
	}

	// The same seam's happy path still creates the row the minter named.
	s.newSessionID = func() (string, error) { return "minted-by-seam", nil }
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/sessions", strings.NewReader("{}")))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (body: %s)", rec.Code, rec.Body.String())
	}
	if _, err := st.GetSession(context.Background(), "minted-by-seam"); err != nil {
		t.Fatalf("minted session not in the store: %v", err)
	}
}

// TestChatAutoCreateMintFailure: the /chat empty-id lane mints its id at the same trust
// boundary as POST /sessions - a failed mint refuses the request with a 500 before any row
// write, never a predictable fallback id.
func TestChatAutoCreateMintFailure(t *testing.T) {
	s, st := newTestServerWithStore(t)
	s.newSessionID = func() (string, error) { return "", fmt.Errorf("entropy source failed") }

	body, _ := json.Marshal(map[string]any{
		"messages": []map[string]any{{"role": "user", "content": "hi"}},
	})
	rec := postChatBody(s, body)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 (body: %s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "mint session id") {
		t.Fatalf("body = %q, want the mint failure named", rec.Body.String())
	}
	rows, err := st.ListSessions(context.Background())
	if err != nil {
		t.Fatalf("list sessions: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("mint failure wrote %d session rows, want 0", len(rows))
	}

	// The same seam's happy path still creates the row the minter named and runs the turn.
	s.newSessionID = func() (string, error) { return "chat-minted", nil }
	rec = postChatBody(s, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if _, err := st.GetSession(context.Background(), "chat-minted"); err != nil {
		t.Fatalf("the auto-created session is not in the store: %v", err)
	}
}

// capsProvider is mockProvider with the ListModelEntries upgrade.
type capsProvider struct {
	*mockProvider
}

func (p *capsProvider) ListModelEntries() ([]core.ModelEntry, error) {
	return []core.ModelEntry{
		{Name: "clef:27b", Capabilities: []string{"decision", "vision"}},
		{Name: "test-model", Capabilities: []string{"completion", "tools"}},
		{Name: "blank-caps"}, // caps-less entries ride plain
	}, nil
}

// TestModelsCapabilities: the upgraded provider's capability flags ride the /models.
func TestModelsCapabilities(t *testing.T) {
	provider := &capsProvider{newMockProvider("mock",
		scripted(
			core.ResponseChunk{Type: "response_chunk", Content: "hi"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		),
	)}
	a := agent.NewAgent(provider, nil, 0)
	a.SetLoopProvider(testLoop{})
	s := NewServer(a, nil, nil, nil, nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/models", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body struct {
		Models       []string            `json:"models"`
		Capabilities map[string][]string `json:"capabilities"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if !reflect.DeepEqual(body.Models, []string{"clef:27b", "test-model", "blank-caps"}) {
		t.Fatalf("models = %v, want all three names in order", body.Models)
	}
	want := map[string][]string{
		"clef:27b":   {"decision", "vision"},
		"test-model": {"completion", "tools"},
	}
	if !reflect.DeepEqual(body.Capabilities, want) {
		t.Fatalf("capabilities = %v, want %v", body.Capabilities, want)
	}
}

func TestChatSSE(t *testing.T) {
	s := newTestServer()
	body, _ := json.Marshal(map[string]any{
		"messages": []map[string]any{{"role": "user", "content": "hi"}},
	})
	req := httptest.NewRequest(http.MethodPost, "/chat", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("content-type = %q, want text/event-stream", ct)
	}

	events := parseSSE(t, rec.Body.String())
	types := make([]string, 0, len(events))
	for _, e := range events {
		types = append(types, e.event)
	}
	want := []string{"agent_start", "turn_start", "response_chunk", "stream_end", "assistant_message", "turn_end", "agent_end"}
	if strings.Join(types, ",") != strings.Join(want, ",") {
		t.Fatalf("event types = %v, want %v", types, want)
	}

	// The response_chunk data must carry the streamed content.
	var chunk core.ResponseChunk
	if err := json.Unmarshal(events[2].data, &chunk); err != nil {
		t.Fatalf("decode response_chunk: %v", err)
	}
	if chunk.Content != "hello" {
		t.Fatalf("content = %q, want hello", chunk.Content)
	}
}

// chatThinking is a /chat POST body with one user message and the given.
func chatThinking(t *testing.T, level int) []byte {
	t.Helper()
	msg := map[string]any{
		"messages": []map[string]any{{"role": "user", "content": "hi"}},
	}
	if level != -1 {
		msg["thinking_level"] = level
	}
	body, _ := json.Marshal(msg)
	return body
}

// postChatBody runs one stateless /chat against s and returns the recorder.
func postChatBody(s *Server, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/chat", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

// TestChatThinkingLevel threads the ladder index into a per-run provider copy.
func TestChatThinkingLevel(t *testing.T) {
	s := newTestServer()
	base := s.agent.Provider().(*mockProvider)

	rec := postChatBody(s, chatThinking(t, 6)) // "high" on the ladder
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := *base.seenLevels; len(got) != 1 || got[0] != "high" {
		t.Fatalf("streamed levels = %v, want [high]", got)
	}
	if base.thinkingLevel != "" {
		t.Fatalf("base mutated: thinkingLevel = %q, want empty", base.thinkingLevel)
	}
}

// TestChatThinkingLevelDefault: index 0 ("none") and an omitted field both leave.
func TestChatThinkingLevelDefault(t *testing.T) {
	s := newTestServer()
	base := s.agent.Provider().(*mockProvider)

	rec := postChatBody(s, chatThinking(t, 0))
	if rec.Code != http.StatusOK {
		t.Fatalf("status(0) = %d, want 200", rec.Code)
	}
	rec = postChatBody(s, chatThinking(t, -1))
	if rec.Code != http.StatusOK {
		t.Fatalf("status(omitted) = %d, want 200", rec.Code)
	}
	if got := *base.seenLevels; len(got) != 2 || got[0] != "" || got[1] != "" {
		t.Fatalf("streamed levels = %v, want two empty (no override)", got)
	}
}

// TestChatThinkingLevelInvalid: out-of-ladder indexes are a 400.
func TestChatThinkingLevelInvalid(t *testing.T) {
	s := newTestServer()
	rec := postChatBody(s, chatThinking(t, len(llm.ThinkingLevels)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	rec = postChatBody(s, chatThinking(t, -3))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

// TestChatThinkingLevelConcurrent is the concurrency law for the thinking level.
func TestChatThinkingLevelConcurrent(t *testing.T) {
	s := newTestServer()
	base := s.agent.Provider().(*mockProvider)

	var wg sync.WaitGroup
	for _, level := range []int{2, 7} { // "on", "extra high"
		wg.Add(1)
		go func(level int) {
			defer wg.Done()
			if rec := postChatBody(s, chatThinking(t, level)); rec.Code != http.StatusOK {
				t.Errorf("status(%d) = %d, want 200", level, rec.Code)
			}
		}(level)
	}
	wg.Wait()

	levels := *base.seenLevels
	sort.Strings(levels)
	if !reflect.DeepEqual(levels, []string{"extra high", "on"}) {
		t.Fatalf("streamed levels = %v, want [extra high, on]", levels)
	}
	if base.thinkingLevel != "" {
		t.Fatalf("base mutated: thinkingLevel = %q", base.thinkingLevel)
	}
}

func TestChatBadRequest(t *testing.T) {
	s := newTestServer()
	req := httptest.NewRequest(http.MethodPost, "/chat", strings.NewReader("not json"))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestChatUnknownRole(t *testing.T) {
	s := newTestServer()
	body, _ := json.Marshal(map[string]any{
		"messages": []map[string]any{{"role": "wizard", "content": "hi"}},
	})
	req := httptest.NewRequest(http.MethodPost, "/chat", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestSessionsCRUD(t *testing.T) {
	s, st := newTestServerWithStore(t)
	h := s.Handler()

	// POST /sessions creates a session.
	body, _ := json.Marshal(map[string]string{"id": "s1"})
	req := httptest.NewRequest(http.MethodPost, "/sessions", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want 201", rec.Code)
	}
	var created core.Session
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	if created.ID != "s1" {
		t.Fatalf("created id = %q, want s1", created.ID)
	}

	// GET /sessions lists it.

	// GET /sessions/s1 returns session + empty messages.
	req = httptest.NewRequest(http.MethodGet, "/sessions/s1", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d, want 200", rec.Code)
	}
	var detail struct {
		Session  core.Session   `json:"session"`
		Messages []core.Message `json:"messages"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("decode get: %v", err)
	}
	if detail.Session.ID != "s1" || len(detail.Messages) != 0 {
		t.Fatalf("detail = %+v, want s1 with no messages", detail)
	}

	if err := st.CreateDelegateSession(context.Background(), "kid", "s1", "delegate:task-1"); err != nil {
		t.Fatalf("create delegate child: %v", err)
	}
	req = httptest.NewRequest(http.MethodGet, "/sessions/kid", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get delegate child status = %d, want 200", rec.Code)
	}
	var kid struct {
		Session core.Session `json:"session"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &kid); err != nil {
		t.Fatalf("decode delegate child: %v", err)
	}
	if kid.Session.DelegateParent != "s1" || kid.Session.ParentID != "" {
		t.Fatalf("delegate child wire = parent_id %q, delegate_parent %q; want \"\" and s1",
			kid.Session.ParentID, kid.Session.DelegateParent)
	}

	// DELETE /sessions/s1 removes it.
	req = httptest.NewRequest(http.MethodDelete, "/sessions/s1", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d, want 204", rec.Code)
	}

	// GET now returns 404.
	req = httptest.NewRequest(http.MethodGet, "/sessions/s1", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("get after delete status = %d, want 404", rec.Code)
	}
}

func TestSessionMessagesCarryCreatedAt(t *testing.T) {
	s, store := newTestServerWithStore(t)
	ctx := context.Background()
	if err := store.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := store.AppendMessage(ctx, "s1", core.NewUser("hi")); err != nil {
		t.Fatalf("append message: %v", err)
	}
	if err := store.AppendMessage(ctx, "s1", core.NewAssistant("hello")); err != nil {
		t.Fatalf("append message: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/sessions/s1", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body struct {
		Messages []map[string]any `json:"messages"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Messages) != 2 {
		t.Fatalf("len = %d, want 2", len(body.Messages))
	}
	for i, m := range body.Messages {
		role, _ := m["role"].(string)
		createdAt, _ := m["created_at"].(string)
		if createdAt == "" {
			t.Fatalf("messages[%d] (role %q) has no created_at", i, role)
		}
		if _, err := time.Parse(time.RFC3339Nano, createdAt); err != nil {
			t.Fatalf("messages[%d].created_at = %q, not RFC3339: %v", i, createdAt, err)
		}
	}
	if body.Messages[0]["role"] != "user" || body.Messages[1]["role"] != "assistant" {
		t.Fatalf("roles = %v/%v, want user/assistant",
			body.Messages[0]["role"], body.Messages[1]["role"])
	}
}

func TestSessionsNoStore(t *testing.T) {
	s := newTestServer()
	req := httptest.NewRequest(http.MethodPost, "/sessions", strings.NewReader(`{"id":"x1"}`))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501", rec.Code)
	}
}

func TestSessionTokensPersistAndAccumulate(t *testing.T) {
	// Provider scripts stream a response and report usage numbers; each
	// chat turn consumes exactly one script (the session's label is set
	// first so the detached title run never fires).
	provider := newMockProvider("mock",
		scripted(
			core.ResponseChunk{Type: "response_chunk", Content: "one"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop",
				PromptEvalCount: ptrInt(100), EvalCount: ptrInt(20)},
		),
		scripted(
			core.ResponseChunk{Type: "response_chunk", Content: "two"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop",
				PromptEvalCount: ptrInt(40), EvalCount: ptrInt(5)},
		),
	)
	a := agent.NewAgent(provider, nil, 0)
	a.SetLoopProvider(testLoop{})
	s := NewServer(a, nil, nil, nil, nil, nil)
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	s.store = st

	ctx := context.Background()
	if err := st.CreateSession(ctx, "s1", "", "labeled"); err != nil {
		t.Fatalf("create session: %v", err)
	}

	if code := postChat(s, "s1"); code != http.StatusOK {
		t.Fatalf("turn 1 status = %d, want 200", code)
	}
	sess, err := st.GetSession(ctx, "s1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if sess.PromptTokens != 100 || sess.CompletionTokens != 20 {
		t.Fatalf("turn 1 totals = %d/%d, want 100/20", sess.PromptTokens, sess.CompletionTokens)
	}

	if code := postChat(s, "s1"); code != http.StatusOK {
		t.Fatalf("turn 2 status = %d, want 200", code)
	}
	sess, err = st.GetSession(ctx, "s1")
	if err != nil {
		t.Fatalf("reget: %v", err)
	}
	if sess.PromptTokens != 140 || sess.CompletionTokens != 25 {
		t.Fatalf("turn 2 totals = %d/%d, want 140/25 (accumulated)", sess.PromptTokens, sess.CompletionTokens)
	}

	// The totals land on the row the session store serves.
	sess, err = st.GetSession(ctx, "s1")
	if err != nil {
		t.Fatalf("reget totals: %v", err)
	}
	if sess.PromptTokens != 140 || sess.CompletionTokens != 25 {
		t.Fatalf("row totals = %d/%d, want 140/25 (accumulated)", sess.PromptTokens, sess.CompletionTokens)
	}
}

func ptrInt(n int) *int { return &n }

func postChat(s *Server, sessionID string) int {
	body, _ := json.Marshal(map[string]any{
		"session_id": sessionID,
		"messages":   []map[string]any{{"role": "user", "content": "hi"}},
	})
	req := httptest.NewRequest(http.MethodPost, "/chat", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec.Code
}

func TestChatWithSessionPersists(t *testing.T) {
	s, store := newTestServerWithStore(t)
	ctx := context.Background()
	if err := store.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}

	body, _ := json.Marshal(map[string]any{
		"session_id": "s1",
		"messages":   []map[string]any{{"role": "user", "content": "hi"}},
	})
	req := httptest.NewRequest(http.MethodPost, "/chat", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}

	messages, err := store.GetMessages(ctx, "s1")
	if err != nil {
		t.Fatalf("get messages: %v", err)
	}
	if len(messages) != 2 {
		t.Fatalf("len = %d, want 2 (user + assistant)", len(messages))
	}
	if _, ok := messages[0].(core.User); !ok {
		t.Fatalf("messages[0] = %T, want core.User", messages[0])
	}
	assistant, ok := messages[1].(core.Assistant)
	if !ok {
		t.Fatalf("messages[1] = %T, want core.Assistant", messages[1])
	}
	if assistant.Content != "hello" {
		t.Fatalf("assistant content = %q, want hello", assistant.Content)
	}
}

func TestChatWithSessionMissing(t *testing.T) {
	s, _ := newTestServerWithStore(t)
	body, _ := json.Marshal(map[string]any{
		"session_id": "nope",
		"messages":   []map[string]any{{"role": "user", "content": "hi"}},
	})
	req := httptest.NewRequest(http.MethodPost, "/chat", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

// TestChatWithoutSessionAutoCreates pins the Endo contract.
func TestChatWithoutSessionAutoCreates(t *testing.T) {
	s, store := newTestServerWithStore(t)
	body, _ := json.Marshal(map[string]any{
		"messages": []map[string]any{{"role": "user", "content": "hi"}},
	})
	req := httptest.NewRequest(http.MethodPost, "/chat", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}

	events := parseSSE(t, rec.Body.String())
	if len(events) < 2 || events[0].event != "session" {
		t.Fatalf("first frames = %v, want a leading session frame", events)
	}
	var sessFrame struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(events[0].data, &sessFrame); err != nil {
		t.Fatalf("decode session frame: %v", err)
	}
	if sessFrame.ID == "" {
		t.Fatalf("session frame id empty")
	}

	ctx := context.Background()
	messages, err := store.GetMessages(ctx, sessFrame.ID)
	if err != nil {
		t.Fatalf("get messages: %v", err)
	}
	if len(messages) != 2 {
		t.Fatalf("len = %d, want 2 (user + assistant)", len(messages))
	}
	if _, ok := messages[1].(core.Assistant); !ok {
		t.Fatalf("messages[1] = %T, want core.Assistant", messages[1])
	}

	sessions, err := store.ListSessions(ctx)
	if err != nil {
		t.Fatalf("list sessions: %v", err)
	}
	if len(sessions) != 1 || sessions[0].ID != sessFrame.ID {
		t.Fatalf("list = %+v, want exactly the created session %q", sessions, sessFrame.ID)
	}
}

// TestChatNoSessionConcurrent pins the no-collision property.
func TestChatNoSessionConcurrent(t *testing.T) {
	s, store := newTestServerWithStore(t)
	body, _ := json.Marshal(map[string]any{
		"messages": []map[string]any{{"role": "user", "content": "hi"}},
	})
	const n = 12
	ids := make(chan string, n)
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		go func() {
			req := httptest.NewRequest(http.MethodPost, "/chat", bytes.NewReader(body))
			rec := httptest.NewRecorder()
			s.Handler().ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				errs <- fmt.Errorf("status = %d", rec.Code)
				return
			}
			events := parseSSE(t, rec.Body.String())
			if len(events) == 0 || events[0].event != "session" {
				errs <- fmt.Errorf("no leading session frame")
				return
			}
			var frame struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(events[0].data, &frame); err != nil {
				errs <- fmt.Errorf("decode: %v", err)
				return
			}
			ids <- frame.ID
		}()
	}
	seen := map[string]bool{}
	for i := 0; i < n; i++ {
		select {
		case err := <-errs:
			t.Fatalf("concurrent chat: %v", err)
		case id := <-ids:
			if seen[id] {
				t.Fatalf("session id %q reused across concurrent chats", id)
			}
			seen[id] = true
		}
	}
	sessions, err := store.ListSessions(context.Background())
	if err != nil {
		t.Fatalf("list sessions: %v", err)
	}
	if len(sessions) != n {
		t.Fatalf("list has %d sessions, want %d", len(sessions), n)
	}
	for _, sess := range sessions {
		messages, err := store.GetMessages(context.Background(), sess.ID)
		if err != nil {
			t.Fatalf("get messages: %v", err)
		}
		if len(messages) != 2 {
			t.Fatalf("session %s has %d messages, want 2", sess.ID, len(messages))
		}
	}
}

// parseSSE parses "event: <type>\ndata: <json>\n\n" frames.
func parseSSE(t *testing.T, raw string) []sseFrame {
	t.Helper()
	var out []sseFrame
	scanner := bufio.NewScanner(strings.NewReader(raw))
	var current sseFrame
	haveEvent := false
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case line == "":
			if haveEvent {
				out = append(out, current)
				current = sseFrame{}
				haveEvent = false
			}
		case strings.HasPrefix(line, "event: "):
			current.event = strings.TrimPrefix(line, "event: ")
			haveEvent = true
		case strings.HasPrefix(line, "data: "):
			current.data = []byte(strings.TrimPrefix(line, "data: "))
			haveEvent = true
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan SSE: %v", err)
	}
	return out
}

func TestModelsMethodNotAllowed(t *testing.T) {
	s := newTestServer()
	req := httptest.NewRequest(http.MethodPost, "/models", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}

func TestSessionsMethodNotAllowed(t *testing.T) {
	s, _ := newTestServerWithStore(t)
	req := httptest.NewRequest(http.MethodPut, "/sessions", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}

func TestSessionsPostInvalidJSON(t *testing.T) {
	s, _ := newTestServerWithStore(t)
	req := httptest.NewRequest(http.MethodPost, "/sessions", strings.NewReader("not json"))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestSessionByIDNoStore(t *testing.T) {
	s := newTestServer()
	req := httptest.NewRequest(http.MethodGet, "/sessions/abc", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501", rec.Code)
	}
}

func TestSessionByIDMethodNotAllowed(t *testing.T) {
	s, _ := newTestServerWithStore(t)
	req := httptest.NewRequest(http.MethodPost, "/sessions/abc", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}

// TestSessionPatchPinned covers the pin round-trip through the API.
func TestSessionPatchPinned(t *testing.T) {
	s, st := newTestServerWithStore(t)
	ctx := context.Background()
	if err := st.CreateSession(ctx, "s1", "", "labeled"); err != nil {
		t.Fatalf("create session: %v", err)
	}

	patch := func(t *testing.T, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPatch, "/sessions/s1", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		return rec
	}

	rec := patch(t, `{"pinned": true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var sess core.Session
	if err := json.Unmarshal(rec.Body.Bytes(), &sess); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !sess.Pinned {
		t.Fatalf("patch response pinned = false, want true")
	}

	if pinned, _ := st.GetSession(ctx, "s1"); !pinned.Pinned {
		t.Fatalf("row pinned = false after the pin PATCH, want true")
	}

	rec = patch(t, `{"pinned": false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("unpin status = %d, want 200", rec.Code)
	}
	if after, _ := st.GetSession(ctx, "s1"); after.Pinned {
		t.Fatalf("pinned = true after unpin, want false")
	}

	rec = patch(t, `not json`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad body status = %d, want 400", rec.Code)
	}
	rec = patch(t, `{}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing pinned status = %d, want 400", rec.Code)
	}
}

// TestSessionPatchArchived covers the archive round-trip through the API: PATCH
// {"archived": true} persists the flag, the default GET /sessions excludes the row,
// archived=include returns it, unarchive brings it back, and updated_at never moves.
func TestSessionPatchArchived(t *testing.T) {
	s, st := newTestServerWithStore(t)
	ctx := context.Background()
	if err := st.CreateSession(ctx, "s1", "", "labeled"); err != nil {
		t.Fatalf("create session: %v", err)
	}

	patch := func(t *testing.T, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPatch, "/sessions/s1", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		return rec
	}

	rec := patch(t, `{"archived": true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var sess core.Session
	if err := json.Unmarshal(rec.Body.Bytes(), &sess); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !sess.Archived {
		t.Fatalf("patch response archived = false, want true")
	}
	updatedAt := sess.UpdatedAt

	if archived, _ := st.GetSession(ctx, "s1"); !archived.Archived {
		t.Fatalf("row archived = false after the archive PATCH, want true")
	}
	if got, _ := st.GetSession(ctx, "s1"); got.UpdatedAt != updatedAt {
		t.Fatalf("archive moved updated_at: %q -> %q", updatedAt, got.UpdatedAt)
	}

	rec = patch(t, `{"archived": false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("unarchive status = %d, want 200", rec.Code)
	}
	if after, _ := st.GetSession(ctx, "s1"); after.Archived {
		t.Fatalf("archived = true after unarchive, want false")
	}

	rec = patch(t, `not json`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad body status = %d, want 400", rec.Code)
	}
	rec = patch(t, `{}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing archived status = %d, want 400", rec.Code)
	}
}

// TestSessionPatchRead covers the mark-read round-trip through the API.
func TestSessionPatchRead(t *testing.T) {
	s, st := newTestServerWithStore(t)
	ctx := context.Background()
	if err := st.CreateSession(ctx, "s1", "", "label"); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := st.AppendMessage(ctx, "s1", core.NewUser("hi")); err != nil {
		t.Fatalf("append message: %v", err)
	}
	// Park the description so the open hook makes no model call on this session.
	if err := st.SetSessionDescription(ctx, "s1", "existing description", 1); err != nil {
		t.Fatalf("park description: %v", err)
	}

	patch := func(t *testing.T, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPatch, "/sessions/s1", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		return rec
	}

	before, _ := st.GetSession(ctx, "s1")
	rec := patch(t, `{"read": true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if read, _ := st.GetSession(ctx, "s1"); agent.SessionUnread(read) {
		t.Fatalf("row after mark-read unread = true, want false")
	}
	// Reading is not activity: updated_at is untouched.
	after, _ := st.GetSession(ctx, "s1")
	if after.UpdatedAt != before.UpdatedAt {
		t.Fatalf("read moved updated_at: %q -> %q", before.UpdatedAt, after.UpdatedAt)
	}
	if after.LastReadAt == "" {
		t.Fatalf("mark-read left last_read_at empty")
	}

	req := httptest.NewRequest(http.MethodGet, "/sessions/s1", nil)
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	var detail map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	if unread, ok := detail["unread"].(bool); !ok || unread {
		t.Fatalf("detail unread = %v, want false", detail["unread"])
	}

	rec = patch(t, `not json`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad body status = %d, want 400", rec.Code)
	}
	rec = patch(t, `{}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing flag status = %d, want 400", rec.Code)
	}
	rec = patch(t, `{"read": false}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("read-false status = %d, want 400", rec.Code)
	}
}

func TestSessionByIDPutLabel(t *testing.T) {
	s, _ := newTestServerWithStore(t)
	req := httptest.NewRequest(http.MethodPost, "/sessions", strings.NewReader(`{"id":"t-put"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d", rec.Code)
	}
	req = httptest.NewRequest(http.MethodPut, "/sessions/t-put", strings.NewReader(`{"label":"my title"}`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("put status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var sess core.Session
	if err := json.Unmarshal(rec.Body.Bytes(), &sess); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if sess.Label != "my title" {
		t.Fatalf("label = %q, want %q", sess.Label, "my title")
	}
	req = httptest.NewRequest(http.MethodPut, "/sessions/t-put", strings.NewReader(`{"label":""}`))
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty label status = %d, want 400", rec.Code)
	}
}

// TestMaybeTitleSessionTitleModelRouting pins the title_model knob.
func TestMaybeTitleSessionTitleModelRouting(t *testing.T) {
	ctx := context.Background()
	s, st, prov := newTitleTestServerWithStore(t)
	if err := st.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	s.titleModel = "gemcheap"
	s.maybeTitleSession(ctx, prov, titleChatRequest("s1"), "", false)
	if models := prov.mockProvider.servedModelNames(); len(models) != 1 || models[0] != "gemcheap" {
		t.Fatalf("provisional call served by %v, want [gemcheap]", models)
	}
	if sess, _ := st.GetSession(ctx, "s1"); sess.TitleState != 1 {
		t.Fatalf("title state = %d, want provisional (1)", sess.TitleState)
	}

	s, st, prov = newTitleTestServerWithStore(t)
	if err := st.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	s.maybeTitleSession(ctx, prov, titleChatRequest("s1"), "", false)
	if models := prov.mockProvider.servedModelNames(); len(models) != 1 || models[0] != "mock" {
		t.Fatalf("no-knob call served by %v, want [mock]", models)
	}
}

// TestMaybeTitleSessionToolless pins the live defect. The run reaching the provider
// must be marked toolless: no schema, no dispatch entry, present or future.
func TestMaybeTitleSessionToolless(t *testing.T) {
	ctx := context.Background()
	s, st, prov := newTitleTestServerWithStore(t)
	if err := st.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	req := chatRequest{
		SessionID: "s1",
		Messages:  []json.RawMessage{json.RawMessage(`{"role":"user","content":"Use the delegate.task tool to spawn a research subagent while you read the title."}`)},
	}
	s.maybeTitleSession(ctx, prov, req, "", false)

	prov.mu.Lock()
	defer prov.mu.Unlock()
	if len(prov.toollessRun) != 1 {
		t.Fatalf("title stream calls = %d, want exactly one title turn", len(prov.toollessRun))
	}
	if !prov.toollessRun[0] {
		t.Fatal("title turn reached the provider with a live tool table (agent.Toolless(ctx) = false)")
	}
}

func TestSessionByIDNotFound(t *testing.T) {
	s, _ := newTestServerWithStore(t)
	req := httptest.NewRequest(http.MethodGet, "/sessions/nonexistent", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

// captureProvider wraps mockProvider and records the user prompt sent to every Stream.
type captureProvider struct {
	mockProvider
	mu          sync.Mutex
	prompts     []string
	toollessRun []bool // agent.Toolless(ctx) of each Stream call
}

func newCaptureProvider(scripts ...[]core.ProviderStreamEvent) *captureProvider {
	return &captureProvider{mockProvider: *newMockProvider("mock", scripts...)}
}

func (c *captureProvider) Stream(ctx context.Context, msgs []core.Message, tools []llm.ToolSchema) <-chan core.ProviderStreamEvent {
	c.mu.Lock()
	for _, m := range msgs {
		if core.MessageRole(m) == "user" {
			if u, ok := m.(core.User); ok {
				c.prompts = append(c.prompts, u.Content)
			}
		}
	}
	c.toollessRun = append(c.toollessRun, agent.Toolless(ctx))
	c.mu.Unlock()
	return c.mockProvider.Stream(ctx, msgs, tools)
}

func (c *captureProvider) streamPromptCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.prompts)
}

func (c *captureProvider) streamPrompt(i int) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.prompts[i]
}

// newTitleTestServerWithStore builds a server whose title calls stream "prov title".
func newTitleTestServerWithStore(t *testing.T) (*Server, *store.Store, *captureProvider) {
	t.Helper()
	prov := newCaptureProvider(
		scripted(
			core.ResponseChunk{Type: "response_chunk", Content: "prov title"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		),
		scripted(
			core.ResponseChunk{Type: "response_chunk", Content: "final title"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		),
	)
	a := agent.NewAgent(prov, nil, 0)
	a.SetLoopProvider(testLoop{})
	s := NewServer(a, nil, nil, nil, nil, nil)
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	s.store = st
	return s, st, prov
}

func titleChatRequest(sessionID string) chatRequest {
	return chatRequest{
		SessionID: sessionID,
		Messages:  []json.RawMessage{json.RawMessage(`{"role":"user","content":"greetings friend"}`)},
	}
}

// TestMaybeTitleSessionStateGates walks the title state machine through
// maybeTitleSession synchronously: provisional only from 0, final from
// 0 or 1, both blocked at 2, and a manually set label never overwritten.
func TestMaybeTitleSessionStateGates(t *testing.T) {
	ctx := context.Background()
	s, st, prov := newTitleTestServerWithStore(t)
	if err := st.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	req := titleChatRequest("s1")

	s.maybeTitleSession(ctx, s.agent.Provider(), req, "", false)
	sess, err := st.GetSession(ctx, "s1")
	if err != nil {
		t.Fatalf("get s1: %v", err)
	}
	if sess.Label != "prov title" || sess.TitleState != 1 {
		t.Fatalf("after provisional: %+v", sess)
	}
	if prov.streamPromptCount() != 1 {
		t.Fatalf("title calls = %d, want 1", prov.streamPromptCount())
	}
	if p := prov.streamPrompt(0); strings.Contains(p, "\nAssistant: ") || !strings.Contains(p, "User: greetings friend") {
		t.Fatalf("provisional prompt shape: %q", p)
	}

	s.maybeTitleSession(ctx, s.agent.Provider(), req, "", false)
	if sess, _ := st.GetSession(ctx, "s1"); sess.Label != "prov title" || sess.TitleState != 1 {
		t.Fatalf("second provisional overwrote: %+v", sess)
	}
	if prov.streamPromptCount() != 1 {
		t.Fatalf("title calls = %d, want 1 (blocked at provisional)", prov.streamPromptCount())
	}

	s.maybeTitleSession(ctx, s.agent.Provider(), req, "assistant reply text", true)
	if sess, _ := st.GetSession(ctx, "s1"); sess.Label != "final title" || sess.TitleState != 2 {
		t.Fatalf("after final: %+v", sess)
	}
	if p := prov.streamPrompt(1); !strings.Contains(p, "\nAssistant: assistant reply text") {
		t.Fatalf("final prompt shape: %q", p)
	}

	// Both are blocked at 2; a second exchange never retitles.
	s.maybeTitleSession(ctx, s.agent.Provider(), req, "assistant reply text", true)
	s.maybeTitleSession(ctx, s.agent.Provider(), req, "", false)
	if sess, _ := st.GetSession(ctx, "s1"); sess.Label != "final title" || sess.TitleState != 2 {
		t.Fatalf("state-2 write overwrote: %+v", sess)
	}
	if prov.streamPromptCount() != 2 {
		t.Fatalf("title calls = %d, want 2 (blocked at final)", prov.streamPromptCount())
	}

	if err := st.CreateSession(ctx, "s2", "", ""); err != nil {
		t.Fatalf("create s2: %v", err)
	}
	if err := st.UpdateSession(ctx, "s2", "manual label"); err != nil {
		t.Fatalf("set manual label: %v", err)
	}
	req2 := titleChatRequest("s2")
	s.maybeTitleSession(ctx, s.agent.Provider(), req2, "", false)
	s.maybeTitleSession(ctx, s.agent.Provider(), req2, "reply", true)
	if sess, _ := st.GetSession(ctx, "s2"); sess.Label != "manual label" || sess.TitleState != 0 {
		t.Fatalf("manual label overwritten: %+v", sess)
	}

	// A provisionally-titled session is never re-provisioned at state 1, but the final.
	if err := st.CreateSession(ctx, "s3", "", ""); err != nil {
		t.Fatalf("create s3: %v", err)
	}
	if err := st.SetSessionTitle(ctx, "s3", "early prov", false); err != nil {
		t.Fatalf("early provisional: %v", err)
	}
	req3 := titleChatRequest("s3")
	s.maybeTitleSession(ctx, s.agent.Provider(), req3, "", false)
	if sess, _ := st.GetSession(ctx, "s3"); sess.Label != "early prov" || sess.TitleState != 1 {
		t.Fatalf("state-1 reprovisioned: %+v", sess)
	}
	s.maybeTitleSession(ctx, s.agent.Provider(), req3, "reply", true)
	if sess, _ := st.GetSession(ctx, "s3"); sess.Label != "final title" || sess.TitleState != 2 {
		t.Fatalf("final from 1 failed: %+v", sess)
	}
}

// TestMaybeTitleSessionPublishesChatTitleFrame: each landed title write sends one
// session_title frame on the chat topic - provisional then final, last frame wins - with
// only the session id and the title. A refused or guarded write publishes nothing.
func TestMaybeTitleSessionPublishesChatTitleFrame(t *testing.T) {
	ctx := context.Background()
	s, st, prov := newTitleTestServerWithStore(t)
	if err := st.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	sub := s.Sockets().Attach()
	defer sub.Close()
	sub.Subscribe([]string{TopicChat})

	req := titleChatRequest("s1")
	s.maybeTitleSession(ctx, prov, req, "", false)
	provFrame := recvFrame(t, sub)
	if provFrame.Topic != TopicChat || provFrame.Session != "s1" || provFrame.Event != sessionTitleEvent {
		t.Fatalf("provisional frame = %+v, want chat/s1/%s", provFrame, sessionTitleEvent)
	}
	if got := decodeSessionTitleFrame(t, provFrame); got.SessionID != "s1" || got.Title != "prov title" {
		t.Fatalf("provisional payload = %+v, want s1/prov title", got)
	}
	if keys := rawFrameKeys(t, provFrame); len(keys) != 2 || keys["session_id"] != true || keys["title"] != true {
		t.Fatalf("payload keys = %v, want only session_id and title", keys)
	}

	s.maybeTitleSession(ctx, prov, req, "assistant reply text", true)
	finalFrame := recvFrame(t, sub)
	if finalFrame.Topic != TopicChat || finalFrame.Session != "s1" || finalFrame.Event != sessionTitleEvent {
		t.Fatalf("final frame = %+v, want chat/s1/%s", finalFrame, sessionTitleEvent)
	}
	if got := decodeSessionTitleFrame(t, finalFrame); got.SessionID != "s1" || got.Title != "final title" {
		t.Fatalf("final payload = %+v, want s1/final title", got)
	}
	if finalFrame.Seq <= provFrame.Seq {
		t.Fatalf("seq did not advance: %d then %d", provFrame.Seq, finalFrame.Seq)
	}

	// the state machine now refuses every write: no frame
	s.maybeTitleSession(ctx, prov, req, "assistant reply text", true)
	s.maybeTitleSession(ctx, prov, req, "", false)
	expectNoFrame(t, sub)

	// a manually labelled session is never retitled: no frame
	if err := st.CreateSession(ctx, "s2", "", ""); err != nil {
		t.Fatalf("create s2: %v", err)
	}
	if err := st.UpdateSession(ctx, "s2", "manual label"); err != nil {
		t.Fatalf("set manual label: %v", err)
	}
	req2 := titleChatRequest("s2")
	s.maybeTitleSession(ctx, prov, req2, "", false)
	s.maybeTitleSession(ctx, prov, req2, "reply", true)
	expectNoFrame(t, sub)
}

// newTitleServerWithScript builds a server over an in-memory store whose Stream calls
// answer the given scripts (the last one repeats), for the description tests.
func newTitleServerWithScript(t *testing.T, scripts ...[]core.ProviderStreamEvent) (*Server, *store.Store, *captureProvider) {
	t.Helper()
	prov := newCaptureProvider(scripts...)
	a := agent.NewAgent(prov, nil, 0)
	a.SetLoopProvider(testLoop{})
	s := NewServer(a, nil, nil, nil, nil, nil)
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	s.store = st
	return s, st, prov
}

// TestMaybeTitleSessionWritesDescriptionTogether pins SPEC 1 and SPEC 2: the final title
// call returns the title and the description in one model answer, the description is cut
// to at most 50 words, the store keeps both, and the description rides its own frame.
func TestMaybeTitleSessionWritesDescriptionTogether(t *testing.T) {
	ctx := context.Background()
	long := strings.Repeat("word ", 60)
	s, st, prov := newTitleServerWithScript(t, scripted(
		core.ResponseChunk{Type: "response_chunk", Content: "Title: nightly runner fix\nDescription: " + long},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	))
	if err := st.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := st.AppendMessage(ctx, "s1", core.NewUser("the nightly runner is red")); err != nil {
		t.Fatalf("append user: %v", err)
	}
	if err := st.AppendMessage(ctx, "s1", core.NewAssistant("fixed the missing chmod on the runner")); err != nil {
		t.Fatalf("append assistant: %v", err)
	}
	sub := s.Sockets().Attach()
	defer sub.Close()
	sub.Subscribe([]string{TopicChat})

	req := chatRequest{
		SessionID: "s1",
		Messages:  []json.RawMessage{json.RawMessage(`{"role":"user","content":"the nightly runner is red"}`)},
	}
	s.maybeTitleSession(ctx, prov, req, "fixed the missing chmod on the runner", true)

	if n := prov.streamPromptCount(); n != 1 {
		t.Fatalf("model calls = %d, want one call carrying title and description", n)
	}
	if p := prov.streamPrompt(0); !strings.Contains(p, "Description: at most 50 words") {
		t.Fatalf("title prompt never asked for a description: %q", p)
	}
	sess, err := st.GetSession(ctx, "s1")
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if sess.Label != "nightly runner fix" || sess.TitleState != 2 {
		t.Fatalf("title = %q state %d, want nightly runner fix at 2", sess.Label, sess.TitleState)
	}
	if got := len(strings.Fields(sess.Description)); got == 0 || got > 50 {
		t.Fatalf("description words = %d, want 1..50 (%q)", got, sess.Description)
	}
	if sess.DescriptionUserCount != 1 {
		t.Fatalf("description user count = %d, want 1", sess.DescriptionUserCount)
	}

	titleFrame := recvFrame(t, sub)
	if titleFrame.Event != sessionTitleEvent {
		t.Fatalf("first frame = %s, want %s", titleFrame.Event, sessionTitleEvent)
	}
	descFrame := recvFrame(t, sub)
	if descFrame.Topic != TopicChat || descFrame.Session != "s1" || descFrame.Event != sessionDescriptionEvent {
		t.Fatalf("description frame = %+v, want chat/s1/%s", descFrame, sessionDescriptionEvent)
	}
	var got sessionDescriptionFrame
	if err := json.Unmarshal(descFrame.Data, &got); err != nil {
		t.Fatalf("decode description frame: %v", err)
	}
	if got.SessionID != "s1" || got.Description != sess.Description {
		t.Fatalf("description frame = %+v, want s1/%q", got, sess.Description)
	}
	if keys := rawFrameKeys(t, descFrame); len(keys) != 2 || !keys["session_id"] || !keys["description"] {
		t.Fatalf("description payload keys = %v, want only session_id and description", keys)
	}
}

// TestParseTitleReply pins the answer parser: the plain two-line shape, markdown
// emphasis around a label or a value (a small title model's usual shape), the
// title-only pre-description reply, quotes and the 50-word cut.
func TestParseTitleReply(t *testing.T) {
	long := strings.Repeat("word ", 60)
	cases := []struct {
		name    string
		raw     string
		title   string
		wantDes string
	}{
		{
			name:    "plain two lines",
			raw:     "Title: nightly runner fix\nDescription: the nightly was red on a missing chmod.",
			title:   "nightly runner fix",
			wantDes: "the nightly was red on a missing chmod.",
		},
		{
			name:    "bold label and value",
			raw:     "**Title:** nightly runner fix\n**Description:** the nightly was red",
			title:   "nightly runner fix",
			wantDes: "the nightly was red",
		},
		{
			name:    "bold label before the colon",
			raw:     "**Title**: nightly runner fix\n**Description**: the nightly was red",
			title:   "nightly runner fix",
			wantDes: "the nightly was red",
		},
		{
			name:    "bold value after the colon",
			raw:     "Title: **nightly runner fix**\nDescription: **the nightly was red**",
			title:   "nightly runner fix",
			wantDes: "the nightly was red",
		},
		{
			name:    "underscore emphasis and bullet",
			raw:     "- __Title:__ nightly runner fix\n- __Description:__ the nightly was red",
			title:   "nightly runner fix",
			wantDes: "the nightly was red",
		},
		{
			name:    "quoted title",
			raw:     "Title: \"nightly runner fix\"\nDescription: \"the nightly was red\"",
			title:   "nightly runner fix",
			wantDes: "the nightly was red",
		},
		{
			name:    "wrapped quote inside emphasis",
			raw:     "Title: **\"nightly runner fix\"**\nDescription: the nightly was red",
			title:   "nightly runner fix",
			wantDes: "the nightly was red",
		},
		{
			name:    "title only keeps the old shape",
			raw:     "**nightly runner fix**",
			title:   "nightly runner fix",
			wantDes: "",
		},
		{
			name:    "description cut at 50 words",
			raw:     "Title: nightly runner fix\nDescription: " + long,
			title:   "nightly runner fix",
			wantDes: strings.TrimSpace(strings.Repeat("word ", 50)),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			title, desc := parseTitleReply(tc.raw)
			if title != tc.title || desc != tc.wantDes {
				t.Fatalf("parseTitleReply(%q) = %q / %q, want %q / %q", tc.raw, title, desc, tc.title, tc.wantDes)
			}
		})
	}
}

// failingTitleProvider answers a normal chat turn and a loud error for the metadata
// (toolless) calls: the reply must stand and the chat keeps no description.
type failingTitleProvider struct {
	mockProvider
}

func (p *failingTitleProvider) Stream(ctx context.Context, msgs []core.Message, tools []llm.ToolSchema) <-chan core.ProviderStreamEvent {
	if agent.Toolless(ctx) {
		events := make(chan core.ProviderStreamEvent, 1)
		events <- core.StreamEnd{Type: "stream_end", FinishReason: "error", Error: "metadata model down"}
		close(events)
		return events
	}
	return p.mockProvider.Stream(ctx, msgs, tools)
}

// TestFailingDescriptionCallKeepsTheReply pins SPEC 8: when the title/description call
// fails, the chat reply still lands and the chat has no description.
func TestFailingDescriptionCallKeepsTheReply(t *testing.T) {
	ctx := context.Background()
	prov := &failingTitleProvider{mockProvider: *newMockProvider("mock",
		scripted(
			core.ResponseChunk{Type: "response_chunk", Content: "the reply stands"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		),
	)}
	a := agent.NewAgent(prov, nil, 0)
	a.SetLoopProvider(testLoop{})
	s := NewServer(a, nil, nil, nil, nil, nil)
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	s.store = st
	if err := st.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}

	if code := postChat(s, "s1"); code != http.StatusOK {
		t.Fatalf("chat status = %d, want 200 with the metadata call failing", code)
	}
	waitFor(t, "the reply to persist", func() bool {
		msgs, _ := st.GetMessages(ctx, "s1")
		for _, m := range msgs {
			if a, ok := m.(core.Assistant); ok && a.Content == "the reply stands" {
				return true
			}
		}
		return false
	})
	time.Sleep(150 * time.Millisecond) // let the detached metadata call unwind
	sess, err := st.GetSession(ctx, "s1")
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if sess.Description != "" {
		t.Fatalf("description = %q, want none after a failing metadata call", sess.Description)
	}
}

// TestMaybeDescribeSessionRefreshesAfterTenOperatorMessages pins SPEC 3: fewer than ten
// new operator messages make no call; the tenth new one refreshes the description in
// one call that reads the stored chat.
func TestMaybeDescribeSessionRefreshesAfterTenOperatorMessages(t *testing.T) {
	ctx := context.Background()
	s, st, prov := newTitleServerWithScript(t, scripted(
		core.ResponseChunk{Type: "response_chunk", Content: "fresh description of the long chat"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	))
	if err := st.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := st.SetSessionTitle(ctx, "s1", "long chat", true); err != nil {
		t.Fatalf("title: %v", err)
	}
	if err := st.SetSessionDescription(ctx, "s1", "old description", 1); err != nil {
		t.Fatalf("seed description: %v", err)
	}
	if err := st.AppendMessage(ctx, "s1", core.NewUser("turn 1")); err != nil {
		t.Fatalf("append seed user: %v", err)
	}
	for i := 0; i < 9; i++ {
		if err := st.AppendMessage(ctx, "s1", core.NewUser(fmt.Sprintf("turn %d", i+2))); err != nil {
			t.Fatalf("append user: %v", err)
		}
	}
	s.maybeDescribeSession(ctx, prov, "s1")
	if n := prov.streamPromptCount(); n != 0 {
		t.Fatalf("calls at 9 new messages = %d, want 0", n)
	}
	if err := st.AppendMessage(ctx, "s1", core.NewUser("turn 11")); err != nil {
		t.Fatalf("append tenth new user: %v", err)
	}
	sub := s.Sockets().Attach()
	defer sub.Close()
	sub.Subscribe([]string{TopicChat})
	s.maybeDescribeSession(ctx, prov, "s1")
	if n := prov.streamPromptCount(); n != 1 {
		t.Fatalf("calls at 10 new messages = %d, want 1", n)
	}
	if p := prov.streamPrompt(0); !strings.Contains(p, "User: turn 2") || !strings.Contains(p, "User: turn 11") {
		t.Fatalf("refresh prompt never read the chat: %q", p)
	}
	sess, err := st.GetSession(ctx, "s1")
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if sess.Description != "fresh description of the long chat" || sess.DescriptionUserCount != 11 {
		t.Fatalf("description = %q/%d, want the refreshed text at 11", sess.Description, sess.DescriptionUserCount)
	}
	frame := recvFrame(t, sub)
	if frame.Event != sessionDescriptionEvent || frame.Session != "s1" {
		t.Fatalf("frame = %+v, want chat/s1/%s", frame, sessionDescriptionEvent)
	}
	// a second pass right away is not due: no new call
	s.maybeDescribeSession(ctx, prov, "s1")
	if n := prov.streamPromptCount(); n != 1 {
		t.Fatalf("calls after refresh = %d, want still 1", n)
	}
}

// TestSessionPatchReadDescribesAnOldChat pins SPEC 6: an old chat with no description
// gets one made from its stored conversation the next time it is opened (the read
// stamp the shell sends when a chat tab opens).
func TestSessionPatchReadDescribesAnOldChat(t *testing.T) {
	ctx := context.Background()
	s, st, _ := newTitleServerWithScript(t, scripted(
		core.ResponseChunk{Type: "response_chunk", Content: "old chat about the runner"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	))
	if err := st.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := st.SetSessionTitle(ctx, "s1", "old chat", true); err != nil {
		t.Fatalf("title: %v", err)
	}
	if err := st.AppendMessage(ctx, "s1", core.NewUser("why is the runner red")); err != nil {
		t.Fatalf("append user: %v", err)
	}
	if err := st.AppendMessage(ctx, "s1", core.NewAssistant("a stale lock file")); err != nil {
		t.Fatalf("append assistant: %v", err)
	}
	req := httptest.NewRequest(http.MethodPatch, "/sessions/s1", strings.NewReader(`{"read": true}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch status = %d, want 200", rec.Code)
	}
	waitFor(t, "the old chat's description", func() bool {
		sess, err := st.GetSession(ctx, "s1")
		return err == nil && sess.Description == "old chat about the runner"
	})
	sess, _ := st.GetSession(ctx, "s1")
	if sess.DescriptionUserCount != 1 {
		t.Fatalf("description user count = %d, want 1", sess.DescriptionUserCount)
	}
}

func decodeSessionTitleFrame(t *testing.T, msg SocketMessage) sessionTitleFrame {
	t.Helper()
	var f sessionTitleFrame
	if err := json.Unmarshal(msg.Data, &f); err != nil {
		t.Fatalf("decode session title frame: %v", err)
	}
	return f
}

func rawFrameKeys(t *testing.T, msg SocketMessage) map[string]bool {
	t.Helper()
	var raw map[string]any
	if err := json.Unmarshal(msg.Data, &raw); err != nil {
		t.Fatalf("decode raw payload: %v", err)
	}
	out := map[string]bool{}
	for k := range raw {
		out[k] = true
	}
	return out
}

// TestChatFiresProvisionalThenFinalOnce exercises the full /chat flow.
func TestChatFiresProvisionalThenFinalOnce(t *testing.T) {
	ctx := context.Background()
	s, st := newTestServerWithStore(t)
	if err := st.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}

	if code := postChat(s, "s1"); code != http.StatusOK {
		t.Fatalf("first chat status = %d, want 200", code)
	}
	settle := func(wantTitleState int) bool {
		deadline := time.Now().Add(testWaitTimeout)
		for time.Now().Before(deadline) {
			if sess, _ := st.GetSession(ctx, "s1"); sess.TitleState == wantTitleState {
				return true
			}
			time.Sleep(10 * time.Millisecond)
		}
		return false
	}
	if !settle(2) {
		sess, _ := st.GetSession(ctx, "s1")
		t.Fatalf("session never reached final title state: %+v", sess)
	}
	sess, _ := st.GetSession(ctx, "s1")
	if sess.Label == "" {
		t.Fatalf("label empty after first exchange: %+v", sess)
	}

	label := sess.Label
	// Second exchange: no provisional at request start, no final at
	// persist end - the title never changes again.
	if code := postChat(s, "s1"); code != http.StatusOK {
		t.Fatalf("second chat status = %d, want 200", code)
	}
	time.Sleep(300 * time.Millisecond)
	if sess, _ := st.GetSession(ctx, "s1"); sess.Label != label || sess.TitleState != 2 {
		t.Fatalf("second exchange retitled: %+v (was label %q)", sess, label)
	}
}

// TestTools: GET /tools lists the registry as {name, description}, sorted by name; a
// bare server (nil registry) answers []; any other method is 405.
func TestTools(t *testing.T) {
	a := agent.NewAgent(newMockProvider("mock"), nil, 0)
	a.SetLoopProvider(testLoop{})
	s := NewServer(a, map[string]core.Tool{
		"shell.run":   {Description: "run a shell command"},
		"files.read":  {Description: "read a file"},
		"files.write": {Description: "write a file"},
	}, nil, nil, nil, nil)

	req := httptest.NewRequest(http.MethodGet, "/tools", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var got []toolListing
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("tools = %+v, want 3 rows", got)
	}
	if got[0].Name != "files.read" || got[1].Name != "files.write" || got[2].Name != "shell.run" {
		t.Fatalf("tools = %+v, want sorted by name", got)
	}
	if got[0].Description != "read a file" {
		t.Fatalf("description = %q, want 'read a file'", got[0].Description)
	}

	// the real registry comes from the agent's ToolProviders (the loop
	// merges those with the server set) - /tools must show them too
	a.SetToolProviders([]core.ToolProvider{testToolProvider{tools: map[string]core.Tool{
		"web.search": {Description: "search the web"},
	}}})
	rec4 := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec4, httptest.NewRequest(http.MethodGet, "/tools", nil))
	var got4 []toolListing
	if err := json.Unmarshal(rec4.Body.Bytes(), &got4); err != nil {
		t.Fatalf("decode provider body: %v", err)
	}
	if len(got4) != 4 {
		t.Fatalf("tools = %+v, want 4 rows (server set + provider set)", got4)
	}
	if got4[0].Name != "files.read" || got4[3].Name != "web.search" {
		t.Fatalf("tools = %+v, want provider tools in the sorted union", got4)
	}

	a.SetToolProviders([]core.ToolProvider{testToolProvider{tools: map[string]core.Tool{
		"memory": {
			Description: "domain tool",
			Actions:     []core.ToolAction{{Name: "add", Description: "append"}, {Name: "remove", Description: "delete"}},
		},
		"files.read": {Description: "legacy shim", AliasOf: "files"},
	}}})
	rec6 := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec6, httptest.NewRequest(http.MethodGet, "/tools", nil))
	var got6 []toolListing
	if err := json.Unmarshal(rec6.Body.Bytes(), &got6); err != nil {
		t.Fatalf("decode actions body: %v", err)
	}
	var mem, legacyFound *toolListing
	for i := range got6 {
		switch got6[i].Name {
		case "memory":
			mem = &got6[i]
		case "files.read":
			legacyFound = &got6[i]
		}
	}
	if legacyFound != nil {
		t.Fatalf("alias shim leaked into the inventory: %+v", got6)
	}
	if mem == nil || len(mem.Actions) != 2 || mem.Actions[0].Name != "add" || mem.Actions[0].Description != "append" {
		t.Fatalf("memory row missing actions metadata: %+v", mem)
	}

	// empty registry: [] on the wire, never null
	bare := newTestServer()
	rec2 := httptest.NewRecorder()
	bare.Handler().ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/tools", nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("bare status = %d, want 200", rec2.Code)
	}
	if body := rec2.Body.String(); body != "[]\n" {
		t.Fatalf("bare body = %q, want []", body)
	}

	rec3 := httptest.NewRecorder()
	bare.Handler().ServeHTTP(rec3, httptest.NewRequest(http.MethodPost, "/tools", nil))
	if rec3.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d, want 405", rec3.Code)
	}
}

// named provider instances

// instancesProvider wraps an agent.Provider with the named-instance resolver.
type instancesProvider struct {
	agent.Provider
	instances map[string]agent.Provider
}

func (p *instancesProvider) Instance(name string) (agent.Provider, bool) {
	inst, ok := p.instances[name]
	return inst, ok
}

// InstanceNames implements agent.ProviderInstanceNames.
func (p *instancesProvider) InstanceNames() []string {
	names := make([]string, 0, len(p.instances))
	for n := range p.instances {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// scriptOne is the one-script stream every provider in the tests below replays.
func scriptOne() []core.ProviderStreamEvent {
	return scripted(
		core.ResponseChunk{Type: "response_chunk", Content: "hello"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	)
}

// newInstanceTestServer builds a server whose base provider resolves "backup".
func newInstanceTestServer(t *testing.T) (*Server, *store.Store, *mockProvider, map[string]agent.Provider) {
	t.Helper()
	base := newMockProvider("mock", scriptOne())
	backup := newMockProvider("backup-model", scriptOne())
	byName := map[string]agent.Provider{"backup": backup}
	a := agent.NewAgent(&instancesProvider{Provider: base, instances: byName}, nil, 0)
	a.SetLoopProvider(testLoop{})
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	s := NewServer(a, nil, nil, nil, nil, nil)
	s.store = st
	return s, st, backup, byName
}

// chatBody builds one /chat POST body.
func chatBody(sessionID, provider string) []byte {
	msg := map[string]any{
		"messages": []map[string]any{{"role": "user", "content": "hi"}},
	}
	if sessionID != "" {
		msg["session_id"] = sessionID
	}
	if provider != "" {
		msg["provider"] = provider
	}
	body, _ := json.Marshal(msg)
	return body
}

// quiesce waits until the session has no live run (the detached run
// finished), bounded, so the next POST below cannot trip the 409 slot.
func quiesce(s *Server, sessionID string) {
	deadline := time.Now().Add(testWaitTimeout)
	for time.Now().Before(deadline) {
		if !s.runs.active(sessionID) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestChatProviderInstanceResolution: the wire provider name resolves the named
// instance (the run streams through its model), an unknown name is a loud 400 (never
// the default silently), and an upgrade-less provider refuses any name - the default is
// never picked up as a fallback for a named run.
func TestChatProviderInstanceResolution(t *testing.T) {
	s, _, backup, _ := newInstanceTestServer(t)

	rec := postChatBody(s, chatBody("", "backup"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	names := backup.servedModelNames()
	if len(names) == 0 {
		t.Fatal("no stream served - the named instance never got the run")
	}
	// The named instance served at least this run (its model name rode
	// the wire), and the default NEVER served behind it.
	served := false
	for _, n := range names {
		if n == "backup-model" {
			served = true
		}
	}
	if !served {
		t.Fatalf("streamed models = %v, want backup-model among them", names)
	}
	ip := s.agent.Provider().(*instancesProvider)
	if names := ip.Provider.(*mockProvider).servedModelNames(); len(names) != 0 {
		t.Fatalf("default provider served %v - a named run must never fall back silently", names)
	}

	rec = postChatBody(s, chatBody("", "gone"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (unknown instance must fail loudly)", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, "not configured") {
		t.Fatalf("body = %q, want the loud not-configured message", body)
	}

	bare := newTestServer()
	rec = postChatBody(bare, chatBody("", "x"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (provider carries no named instances)", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, "carries no named instances") {
		t.Fatalf("body = %q, want the no-named-instances message", body)
	}
}

// TestChatProviderSessionPin: a wire provider name WINS and sticks on the session (the
// model pin's shape); the next send resolves the pinned name with no wire field - and
// when the instance is removed from the resolver, the stranded session's next send
// fails LOUDLY (400) - never a silent fallback to the default instance.
func TestChatProviderSessionPin(t *testing.T) {
	ctx := context.Background()
	s, st, _, byName := newInstanceTestServer(t)
	if err := st.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	scx := agent.SessionContextStore(st)

	rec := postChatBody(s, chatBody("s1", "backup"))
	quiesce(s, "s1")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	sess, err := st.GetSession(ctx, "s1")
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if sess.ProviderName != "backup" {
		t.Fatalf("pinned provider = %q, want backup (the wire wins and sticks)", sess.ProviderName)
	}

	rec = postChatBody(s, chatBody("s1", ""))
	quiesce(s, "s1")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}

	// Removal: the instance vanishes, the session strands LOUDLY.
	delete(byName, "backup")
	rec = postChatBody(s, chatBody("s1", ""))
	quiesce(s, "s1")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (a removed instance must strand its session loudly, body: %s)", rec.Code, rec.Body.String())
	}
	if body := rec.Body.String(); !strings.Contains(body, "not configured") {
		t.Fatalf("body = %q, want the loud not-configured message", body)
	}

	if err := scx.SetSessionProvider(ctx, "s1", ""); err != nil {
		t.Fatalf("clear pin: %v", err)
	}
	rec = postChatBody(s, chatBody("s1", ""))
	quiesce(s, "s1")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
}

// the grouped model catalog

// TestModelsGroupedSections: the /models payload carries one section per provider - the
// default first with its own listing, then the named instances (sorted, the config map
// iterates unordered). An instance whose provider carries no listing still renders the
// section with the error named, never a silent drop; the flat fields stay for the
// settings pickers.
func TestModelsGroupedSections(t *testing.T) {
	s, _, _, _ := newInstanceTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/models", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body struct {
		Models    []string `json:"models"`
		Providers []struct {
			Name   string   `json:"name"`
			Models []string `json:"models"`
			Error  string   `json:"error"`
		} `json:"providers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if len(body.Providers) != 2 {
		t.Fatalf("sections = %v, want two (default + backup)", body.Providers)
	}
	if body.Providers[0].Name != "default" || body.Providers[1].Name != "backup" {
		t.Fatalf("section order = %s, %s - the default leads, named follow sorted",
			body.Providers[0].Name, body.Providers[1].Name)
	}
	if len(body.Providers[0].Models) == 0 {
		t.Fatalf("default section models = %v, want the base listing", body.Providers[0].Models)
	}
	if body.Providers[0].Error != "" {
		t.Fatalf("default section error = %q", body.Providers[0].Error)
	}
	if len(body.Providers[1].Models) == 0 || body.Providers[1].Error != "" {
		t.Fatalf("instance section must carry the instance's own listing, got %v / %q",
			body.Providers[1].Models, body.Providers[1].Error)
	}
}

// TestChatModelSlotPickerGrammar: the picker's slot grammar rides the MODEL field.
func TestChatModelSlotPickerGrammar(t *testing.T) {
	s, st, backup, _ := newInstanceTestServer(t)
	ctx := context.Background()
	if err := st.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}

	send := func(model string) string {
		body, _ := json.Marshal(map[string]any{
			"session_id": "s1",
			"messages":   []map[string]any{{"role": "user", "content": "hi"}},
			"model":      model,
		})
		rec := postChatBody(s, body)
		quiesce(s, "s1")
		if rec.Code != http.StatusOK {
			t.Fatalf("send %q: status = %d (body: %s)", model, rec.Code, rec.Body.String())
		}
		sess, err := st.GetSession(ctx, "s1")
		if err != nil {
			t.Fatalf("get session: %v", err)
		}
		return sess.ProviderName
	}

	if pin := send("backup:slot-model"); pin != "backup" {
		t.Fatalf("provider pin = %q, want backup (the slot prefix wins and sticks)", pin)
	}
	if names := backup.servedModelNames(); len(names) == 0 || names[len(names)-1] != "slot-model" {
		t.Fatalf("instance served %v, want slot-model among the served names", names)
	}

	if pin := send("default:plain"); pin != "" {
		t.Fatalf("provider pin after default pick = %q, want empty (the sticky pin must not survive)", pin)
	}
	base := s.agent.Provider().(*instancesProvider).Provider.(*mockProvider)
	if names := base.servedModelNames(); len(names) == 0 || names[len(names)-1] != "plain" {
		t.Fatalf("base served %v, want plain among the served names", names)
	}

	// a bare model with a colon that names no configured instance stays a bare model.
	if pin := send("qwen2.5:7b"); pin != "" {
		t.Fatalf("provider pin = %q, want empty (family:tag names stay bare)", pin)
	}
}
