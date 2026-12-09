package api

// The store seam follows the module switch: the seam a request reads is the CURRENT
// offer, so a store toggled off and on again serves chat with no restart.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// seamStore is one store capsule's handle. The embedded interface stands for the reads
// this test never takes; CreateSession, GetSession, Ping and Close are the four the
// toggle contract rests on.
type seamStore struct {
	agent.StoreProvider
	mu       sync.Mutex
	sessions []string
	pending  []agent.PendingCall
	regs     int
	closed   bool
	pingErr  error
}

var errClosedDB = errors.New("sql: database is closed")

func (s *seamStore) CreateSession(_ context.Context, id, _, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errClosedDB
	}
	s.sessions = append(s.sessions, id)
	return nil
}

func (s *seamStore) GetSession(_ context.Context, id string) (core.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return core.Session{}, errClosedDB
	}
	return core.Session{ID: id}, nil
}

func (s *seamStore) Ping(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errClosedDB
	}
	return s.pingErr
}

func (s *seamStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	return nil
}

func (s *seamStore) created() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.sessions...)
}

// The pending-calls lane (agent.YieldLedger): the second store reader the switch reaches.
func (s *seamStore) Register(pc agent.PendingCall) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.regs++
	if s.closed {
		return errClosedDB
	}
	s.pending = append(s.pending, pc)
	return nil
}

func (s *seamStore) registerCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.regs
}

func (s *seamStore) Settle(sessionID, callID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errClosedDB
	}
	kept := s.pending[:0]
	for _, pc := range s.pending {
		if pc.SessionID != sessionID || pc.CallID != callID {
			kept = append(kept, pc)
		}
	}
	s.pending = kept
	return nil
}

func (s *seamStore) Pending(sessionID string) []agent.PendingCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	var out []agent.PendingCall
	for _, pc := range s.pending {
		if pc.SessionID == sessionID {
			out = append(out, pc)
		}
	}
	return out
}

func (s *seamStore) All() []agent.PendingCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	return append([]agent.PendingCall(nil), s.pending...)
}

// serve runs one request through the server's real handler.
func serve(s *Server, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	return rec
}

// TestStoreSeamFollowsTheSwitch pins the whole contract of a live store switch:
// off means a nil seam and a by-name refusal for saved sessions, and on again means the
// NEW store, serving a session create at once - no restart anywhere.
func TestStoreSeamFollowsTheSwitch(t *testing.T) {
	s := newTestServer()
	ctx := &core.Context{}
	if err := s.RewireSeams(ctx, nil, nil); err != nil {
		t.Fatalf("rewire: %v", err)
	}
	if got := s.Store(); got != nil {
		t.Fatalf("seam = %T with the store module unmounted, want nil", got)
	}

	first := &seamStore{}
	ctx.ApplyOffer("store", "store", first)
	if err := s.RewireSeams(ctx, nil, nil); err != nil {
		t.Fatalf("rewire: %v", err)
	}
	if got := s.Store(); got != first {
		t.Fatalf("seam = %T, want the offered store", got)
	}
	rec := serve(s, http.MethodPost, "/sessions", `{"id":"s-on"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create with the module on = %d (%s), want 201", rec.Code, rec.Body.String())
	}

	// Switch OFF: the capsule's dismount closes the handle and the journal drops the
	// offer. The channel's own re-read is the whole notification path.
	_ = first.Close()
	ctx.DropOffer("store", "store")
	if err := s.RewireSeams(ctx, nil, nil); err != nil {
		t.Fatalf("rewire: %v", err)
	}
	if got := s.Store(); got != nil {
		t.Fatalf("seam = %T after the switch-off, want nil", got)
	}
	for _, call := range []struct{ method, path, body string }{
		{http.MethodPost, "/sessions", `{"id":"s-off"}`},
		{http.MethodPost, "/chat", `{"session_id":"s-on","messages":[{"role":"user","content":"hi"}]}`},
		{http.MethodGet, "/sessions/s-on", ""},
	} {
		rec := serve(s, call.method, call.path, call.body)
		if rec.Code != http.StatusNotImplemented {
			t.Fatalf("%s %s with the module off = %d (%s), want 501", call.method, call.path, rec.Code, rec.Body.String())
		}
		if body := rec.Body.String(); !strings.Contains(body, storeOffMessage) {
			t.Fatalf("%s %s body = %q, want %q", call.method, call.path, body, storeOffMessage)
		}
		if body := rec.Body.String(); strings.Contains(body, "database is closed") {
			t.Fatalf("%s %s leaked the closed handle: %q", call.method, call.path, body)
		}
	}

	// The pending-calls table is the second store reader: while the module is off its
	// durable lane has no store, so a saved session's row lands in memory (it settles, and
	// the closed handle is never touched).
	offCall := agent.PendingCall{SessionID: "s-on", CallID: "c-off", ToolName: "probe", DispatchedAt: core.NowISO()}
	if err := s.yieldLedger.Register(offCall); err != nil {
		t.Fatalf("register with the module off = %v, want the in-memory lane", err)
	}
	if got := s.yieldLedger.Pending("s-on"); len(got) != 1 || got[0].CallID != "c-off" {
		t.Fatalf("pending with the module off = %+v, want the in-memory row", got)
	}
	if err := s.yieldLedger.Settle("s-on", "c-off"); err != nil {
		t.Fatalf("settle with the module off = %v", err)
	}
	if got := first.registerCount(); got != 0 {
		t.Fatalf("the closed store saw %d pending registers while the module was off, want 0", got)
	}

	// Switch ON: the remount builds a new store and offers it. The seam is that store,
	// and a session create lands on it - the boot-time handle is gone for good.
	fresh := &seamStore{}
	ctx.ApplyOffer("store", "store", fresh)
	if err := s.RewireSeams(ctx, nil, nil); err != nil {
		t.Fatalf("rewire: %v", err)
	}
	if got := s.Store(); got != fresh {
		t.Fatalf("seam = %T after the switch-on, want the remounted store", got)
	}
	rec = serve(s, http.MethodPost, "/sessions", `{"id":"s-again"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create after the switch-on = %d (%s), want 201", rec.Code, rec.Body.String())
	}
	if got := fresh.created(); len(got) != 1 || got[0] != "s-again" {
		t.Fatalf("remounted store created %v, want [s-again]", got)
	}
	if got := first.created(); len(got) != 1 || got[0] != "s-on" {
		t.Fatalf("dismounted store created %v, want only its own row", got)
	}

	// The pending-calls table follows the switch too: after the remount a saved session's
	// register settles on the FRESH store, and the closed handle is never touched.
	onCall := agent.PendingCall{SessionID: "s-again", CallID: "c1", ToolName: "probe", DispatchedAt: core.NowISO()}
	if err := s.yieldLedger.Register(onCall); err != nil {
		t.Fatalf("register after the switch-on = %v, want the remounted store", err)
	}
	if got := fresh.Pending("s-again"); len(got) != 1 || got[0].CallID != "c1" {
		t.Fatalf("remounted store pending = %+v, want the registered call", got)
	}
	if got := first.registerCount(); got != 0 {
		t.Fatalf("the closed store saw %d pending registers after the remount, want 0", got)
	}
	if err := s.yieldLedger.Settle("s-again", "c1"); err != nil {
		t.Fatalf("settle after the switch-on = %v", err)
	}
	if got := fresh.All(); len(got) != 0 {
		t.Fatalf("remounted store kept the settled call: %+v", got)
	}
}

// TestStoreSeamNilChatStillServesUnsaved: with the store module off a chat that asks for
// no saved session still answers - the legacy no-store path the nil seam exposes.
func TestStoreSeamNilChatStillServesUnsaved(t *testing.T) {
	s := newTestServer()
	ctx := &core.Context{}
	if err := s.RewireSeams(ctx, nil, nil); err != nil {
		t.Fatalf("rewire: %v", err)
	}
	rec := serve(s, http.MethodPost, "/chat", `{"messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("unsaved chat with the module off = %d (%s), want the legacy 200 stream", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "hello") {
		t.Fatalf("unsaved chat body = %q, want the provider's answer", rec.Body.String())
	}
}
