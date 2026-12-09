package api

// Inspector-surface helpers for the base-package tests.

import (
	"net/http"
	httptest "net/http/httptest"
	"testing"

	"github.com/EndoTheDev/omega/core"
)

// offerServices offers the fake supplies into a fresh Context and rewires the server.
// The server's boot store rides along: a live Context IS the seam registry, so a test
// server constructed with a store must offer it, or the server correctly reads the
// store seam as off.
func offerServices(t *testing.T, s *Server, offers map[string]any) {
	t.Helper()
	ctx := &core.Context{}
	for k, v := range offers {
		ctx.ApplyOffer(k, "fake", v)
	}
	if _, ok := offers["store"]; !ok && s.store != nil {
		ctx.ApplyOffer("store", "fake", s.store)
	}
	if err := s.RewireSeams(ctx, nil, nil); err != nil {
		t.Fatalf("rewire: %v", err)
	}
}

func inspectorServer(t *testing.T) *Server {
	t.Helper()
	return NewServer(nil, nil, nil, nil, nil, nil)
}

func serveInspector(t *testing.T, s *Server) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return ts
}

var _ = http.StatusOK
