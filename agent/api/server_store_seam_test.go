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
