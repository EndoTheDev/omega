package api

// Ephemeral session tests: the no-persist contract. A store-backed server answers /chat
// {ephemeral:true} with an `eph-` id that never becomes a store row - context
// accumulates in the registry, the transcript/detail endpoints serve server memory,
// close deletes, and every store-derived surface stays blind to it.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// stubTool is a minimal core.Tool value for registry-shape assertions.
func stubTool() core.Tool {
	return core.Tool{Description: "stub"}
}

// ephemeralChatBody builds an /chat ephemeral wire body.
func ephemeralChatBody(t *testing.T, sessionID string, content string, extra map[string]any) []byte {
	t.Helper()
	body := map[string]any{
		"ephemeral": true,
		"messages":  []map[string]any{{"role": "user", "content": content}},
	}
	if sessionID != "" {
		body["session_id"] = sessionID
	}
	for k, v := range extra {
		body[k] = v
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	return raw
}

// ephemeralChat runs one ephemeral /chat send and resolves the session id.
func ephemeralChat(t *testing.T, s *Server, sessionID string, content string, extra map[string]any) (string, []sseFrame) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/chat", bytes.NewReader(ephemeralChatBody(t, sessionID, content, extra)))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %q, want 200", rec.Code, rec.Body.String())
	}
	events := parseSSE(t, rec.Body.String())
	if sessionID == "" {
		if len(events) == 0 || events[0].event != "session" {
			t.Fatalf("first frame = %v, want a leading session frame", events)
		}
		var frame struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(events[0].data, &frame); err != nil {
			t.Fatalf("decode session frame: %v", err)
		}
		if !strings.HasPrefix(frame.ID, "eph-") {
			t.Fatalf("session id = %q, want the eph- namespace", frame.ID)
		}
		return frame.ID, events
	}
	return sessionID, events
}

func TestChatEphemeralNeverTouchesTheStore(t *testing.T) {
	s, st := newTestServerWithStore(t)

	id, _ := ephemeralChat(t, s, "", "hello ephemeral", nil)

	session, err := st.GetSession(t.Context(), id)
	if err == nil {
		t.Fatalf("ephemeral session %q materialized in the store: %+v", id, session)
	}
	sessions, err := st.ListSessions(t.Context())
	if err != nil {
		t.Fatalf("list sessions: %v", err)
	}
	if len(sessions) != 0 {
		t.Fatalf("list = %+v, want empty (the eph session exists in memory only)", sessions)
	}

	history := s.eph.history(id)
	if len(history) != 2 {
		t.Fatalf("history len = %d, want 2 (user + assistant)", len(history))
	}
	req := httptest.NewRequest(http.MethodGet, "/sessions/"+id+"/transcript", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("transcript status = %d, want 200", rec.Code)
	}
	var detail struct {
		Session  map[string]any   `json:"session"`
		Items    []map[string]any `json:"items"`
		Running  bool             `json:"running"`
		Variants *json.RawMessage `json:"variants"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("decode transcript: %v", err)
	}
	if len(detail.Items) != 2 {
		t.Fatalf("items = %+v, want 2 (user + message)", detail.Items)
	}
	if detail.Items[0]["kind"] != "user" || detail.Items[1]["kind"] != "message" {
		t.Fatalf("items kinds = %v/%v, want user/message", detail.Items[0]["kind"], detail.Items[1]["kind"])
	}
	if detail.Variants != nil {
		t.Fatalf("variants present on an ephemeral transcript - the store tree never existed")
	}
	if detail.Session["id"] != id {
		t.Fatalf("session id = %v, want %q", detail.Session["id"], id)
	}

	// detail from the registry too, and the sessions LIST stays blind
	req = httptest.NewRequest(http.MethodGet, "/sessions/"+id, nil)
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("detail status = %d, want 200", rec.Code)
	}
}

// The store-off lane: with no store module the ephemeral registry is the run's only
// home, so the assistant rows must land there too - the chat panel and the transcript
// render from it.
func TestChatEphemeralAccumulatesRowsWithoutTheStore(t *testing.T) {
	s := newTestServer()
	id, _ := ephemeralChat(t, s, "", "hello without a store", nil)

	items := s.eph.snapshotItems(id)
	if len(items) != 2 {
		t.Fatalf("items = %+v, want 2 (user + message)", items)
	}
	if items[0].Kind != "user" || items[1].Kind != "message" {
		t.Fatalf("kinds = %q/%q, want user/message", items[0].Kind, items[1].Kind)
	}
}

func TestChatEphemeralAccumulatesContext(t *testing.T) {
	s, _ := newTestServerWithStore(t)
	id, _ := ephemeralChat(t, s, "", "first", nil)
	_, _ = ephemeralChat(t, s, id, "second", nil)

	history := s.eph.history(id)
	if len(history) != 4 {
		t.Fatalf("history len = %d, want 4 (two exchanges)", len(history))
	}
	if _, ok := history[0].(core.User); !ok {
		t.Fatalf("history[0] = %T, want core.User", history[0])
	}
	if _, ok := history[1].(core.Assistant); !ok {
		t.Fatalf("history[1] = %T, want core.Assistant", history[1])
	}

	if !s.eph.drop(id) {
		t.Fatalf("drop(%q) = false, want the record present", id)
	}
	if s.eph.get(id) != nil {
		t.Fatalf("record survived drop")
	}
}

func TestChatEphemeralGuards(t *testing.T) {
	s, _ := newTestServerWithStore(t)

	req := httptest.NewRequest(http.MethodPost, "/chat", bytes.NewReader(ephemeralChatBody(t, "", "m", map[string]any{"retry": true})))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("retry status = %d, want 400", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/chat", bytes.NewReader(ephemeralChatBody(t, "", "m", map[string]any{"fork": "row-id"})))
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("fork status = %d, want 400", rec.Code)
	}

	// continue-on-id never resurrects: an unknown eph id is a 404
	req = httptest.NewRequest(http.MethodPost, "/chat", bytes.NewReader(ephemeralChatBody(t, "eph-gone", "m", nil)))
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown eph id status = %d, want 404", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/chat", bytes.NewReader([]byte(`{"session_id":"eph-x","messages":[{"role":"user","content":"m"}]}`)))
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound && rec.Code != http.StatusBadRequest {
		t.Fatalf("flagless eph id status = %d, want 400 or 404", rec.Code)
	}
}

func TestEphemeralCloseDropsTheRecord(t *testing.T) {
	s, _ := newTestServerWithStore(t)
	id, _ := ephemeralChat(t, s, "", "hello", nil)

	req := httptest.NewRequest(http.MethodDelete, "/sessions/"+id, nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d, want 204", rec.Code)
	}

	// transcript + detail are gone WITH the record
	req = httptest.NewRequest(http.MethodGet, "/sessions/"+id+"/transcript", nil)
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("transcript after close status = %d, want 404", rec.Code)
	}
	req = httptest.NewRequest(http.MethodGet, "/sessions/"+id, nil)
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("detail after close status = %d, want 404", rec.Code)
	}
}

func TestEphemeralInvisibleToStoreSurfaces(t *testing.T) {
	s, _ := newTestServerWithStore(t)
	ephID, _ := ephemeralChat(t, s, "", "ephemeral hello", nil)

	req := httptest.NewRequest(http.MethodPatch, "/sessions/"+ephID, bytes.NewReader([]byte(`{"read":true}`)))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("read-stamp status = %d, want 204", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPut, "/sessions/"+ephID, bytes.NewReader([]byte(`{"label":"no"}`)))
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("rename status = %d, want 400", rec.Code)
	}
}

func TestWithoutMemoryTools(t *testing.T) {
	s := newTestServer()
	s.tools = map[string]core.Tool{
		"memory.add":     stubTool(),
		"memory.replace": stubTool(),
		"memory.remove":  stubTool(),
		"memory.batch":   stubTool(),
		"files.read":     stubTool(),
	}
	out := withoutMemoryTools(s.tools)
	if _, has := out["memory.add"]; has {
		t.Fatalf("memory.add survived the withoutMemoryTools copy")
	}
	for _, name := range []string{"memory.replace", "memory.remove", "memory.batch"} {
		if _, has := out[name]; has {
			t.Fatalf("%s survived the withoutMemoryTools copy", name)
		}
	}
	if _, has := out["files.read"]; !has {
		t.Fatalf("files.read vanished from the copy")
	}
	// the caller's map is untouched (the run gets a copy)
	if _, has := s.tools["memory.add"]; !has {
		t.Fatalf("withoutMemoryTools mutated the caller's registry")
	}
	// a stray flat `memory` name (an extension re-adding the old identity) strips too.
	s.tools = map[string]core.Tool{"memory": stubTool(), "files.read": stubTool()}
	out = withoutMemoryTools(s.tools)
	if _, has := out["memory"]; has {
		t.Fatalf("the flat memory name survived the withoutMemoryTools copy")
	}
	if _, has := out["files.read"]; !has {
		t.Fatalf("files.read vanished from the copy")
	}
	s.tools = map[string]core.Tool{"files.read": stubTool()}
	if got := withoutMemoryTools(s.tools); got == nil {
		t.Fatalf("withoutMemoryTools returned nil for a memory-free registry")
	}
}

// TestBothSurfacesFoldThreeCompactionsToOneSummary pins the block law on the unsaved chat:
// the in-run recorder's Tier-1 write is reconciled against the record's block list, exactly
// as the store's append resolves it. Three automatic compactions over a growing chat leave
// ONE live summary at tier 2 and a five-message wire on either surface, so the model never
// reads the folded content twice.
func TestBothSurfacesFoldThreeCompactionsToOneSummary(t *testing.T) {
	s, st := newTestServerWithStore(t)
	ctx := context.Background()
	const (
		savedID = "saved-fold"
		ephID   = "eph-fold"
	)
	if err := st.CreateSession(ctx, savedID, "", "fold"); err != nil {
		t.Fatalf("create session: %v", err)
	}
	s.eph.create(ephID)

	row := 0
	grow := func(n int) {
		t.Helper()
		for i := 0; i < n; i++ {
			msg := core.NewUser(fmt.Sprintf("row %d %s", row, strings.Repeat("x", 40)))
			row++
			if err := st.AppendMessage(ctx, savedID, msg); err != nil {
				t.Fatalf("append saved row %d: %v", row-1, err)
			}
			s.eph.appendHistory(ephID, msg, time.Now())
		}
	}
	saved := agent.CompactRecorderFromContext(agent.WithTurnSink(ctx, agent.NewStoreTurnSink(st, savedID, "")))
	eph := agent.CompactRecorderFromContext(agent.WithTurnSink(ctx, s.turnSinkFor(chatRequest{Ephemeral: true, SessionID: ephID})))
	if saved == nil || eph == nil {
		t.Fatal("a run surface has no compact recorder, so the automatic arm cannot land its block")
	}
	compact := func(summary string) {
		t.Helper()
		if _, err := saved.RecordCompact(ctx, summary, 2, agent.CompactNums{Before: 900, After: 100}); err != nil {
			t.Fatalf("saved RecordCompact(%q): %v", summary, err)
		}
		if _, err := eph.RecordCompact(ctx, summary, 2, agent.CompactNums{Before: 900, After: 100}); err != nil {
			t.Fatalf("ephemeral RecordCompact(%q): %v", summary, err)
		}
	}

	grow(4)
	compact("summary one")
	grow(2)
	compact("summary two")
	grow(2)
	compact("summary three")

	savedBlocks, err := st.ContextBlocks(ctx, savedID)
	if err != nil {
		t.Fatalf("saved blocks: %v", err)
	}
	ephPlan, ok := s.eph.EphPlan(ctx, ephID)
	if !ok {
		t.Fatal("the ephemeral record vanished")
	}
	if len(savedBlocks) != 3 || len(ephPlan.Blocks) != 3 {
		t.Fatalf("blocks saved=%d eph=%d, want the three compacts recorded on both", len(savedBlocks), len(ephPlan.Blocks))
	}
	if live := core.LiveBlocks(savedBlocks); len(live) != 1 || live[0].Tier != 2 {
		t.Fatalf("saved live blocks = %+v, want one tier-2 summary", live)
	}
	if live := core.LiveBlocks(ephPlan.Blocks); len(live) != 1 || live[0].Tier != 2 {
		t.Fatalf("ephemeral live blocks = %+v, want one tier-2 summary", live)
	}

	savedWire, err := agent.SessionContext(ctx, st, savedID)
	if err != nil {
		t.Fatalf("saved context: %v", err)
	}
	ephWire := s.eph.history(ephID)
	// Both surfaces keep the kept start rows, then the carrier pair, then the tail.
	if len(savedWire) != 7 || len(ephWire) != 7 {
		t.Fatalf("wire lengths saved=%d eph=%d, want 7 on both (kept start rows + carrier pair + kept tail)", len(savedWire), len(ephWire))
	}
	for i := range savedWire {
		if got, want := agent.MessageText(ephWire[i]), agent.MessageText(savedWire[i]); got != want {
			t.Fatalf("wire[%d] eph = %q, saved = %q", i, got, want)
		}
	}
}
