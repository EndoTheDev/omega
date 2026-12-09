package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHealth(t *testing.T) {
	s := newTestServer()
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body struct {
		Status        string `json:"status"`
		Version       string `json:"version"`
		UptimeSeconds int    `json:"uptime_seconds"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Status != "ok" {
		t.Fatalf("status field = %q, want ok", body.Status)
	}
	if body.UptimeSeconds < 0 {
		t.Fatalf("uptime_seconds = %d, want >= 0", body.UptimeSeconds)
	}
	if body.Version != "" {
		t.Fatalf("version = %q, want absent without a host build tag", body.Version)
	}
}

// TestHealthVersion: the host build tag rides the health payload. The
// version field must match exactly what the host supplied.
func TestHealthVersion(t *testing.T) {
	s := newTestServer()
	s.version = "v0.5.0-test"
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)

	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body["version"] != "v0.5.0-test" {
		t.Fatalf("version = %v, want v0.5.0-test", body["version"])
	}
	if body["uptime_seconds"] == nil {
		t.Fatalf("uptime_seconds missing")
	}
}

func TestStaticIndex(t *testing.T) {
	s := newTestServer()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	// works for the committed placeholder AND a synced real build
	if !strings.Contains(rec.Body.String(), "<!DOCTYPE html") {
		t.Fatalf("index body missing doctype")
	}
}

// TestSPAFallback pins the history-mode fallback.
func TestSPAFallback(t *testing.T) {
	s := newTestServer()
	h := s.Handler()

	req := httptest.NewRequest(http.MethodGet, "/chat/anything", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("/chat/anything status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "<!DOCTYPE html") {
		t.Fatalf("/chat/anything body missing SPA shell doctype")
	}

	// asset miss under /_nuxt/ -> 404, never the shell
	req = httptest.NewRequest(http.MethodGet, "/_nuxt/missing.js", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("/_nuxt/missing.js status = %d, want 404", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/index.html", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusMovedPermanently {
		t.Fatalf("/index.html status = %d, want 301", rec.Code)
	}
}

// TestMissingAPIRouteJSON: the catch-all answers a missed API read with a 404 JSON body
// naming the path, and still serves the app to a navigation. The split keeps a panel
// from parsing the shell's own page as data when its module is off.
func TestMissingAPIRouteJSON(t *testing.T) {
	s := newTestServer()
	h := s.Handler()

	req := httptest.NewRequest(http.MethodGet, "/agents", nil)
	req.Header.Set("Accept", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("/agents (json) status = %d, want 404", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("/agents (json) content-type = %q, want application/json", ct)
	}
	var body struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode /agents (json): %v", err)
	}
	if body.Error != "no route: /agents" {
		t.Fatalf("/agents (json) error = %q, want %q", body.Error, "no route: /agents")
	}

	// the same path as a browser navigation: the app still opens
	req = httptest.NewRequest(http.MethodGet, "/agents", nil)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("/agents (navigation) status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("/agents (navigation) content-type = %q, want text/html", ct)
	}
	if !strings.Contains(rec.Body.String(), "<!DOCTYPE html") {
		t.Fatalf("/agents (navigation) body is not the SPA shell")
	}

	// fetch()'s own default accept is a page, not an API read
	req = httptest.NewRequest(http.MethodGet, "/agents", nil)
	req.Header.Set("Accept", "*/*")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "<!DOCTYPE html") {
		t.Fatalf("/agents (*/*) body is not the SPA shell")
	}
}

// TestSettingsPathTwoDoorContract pins the split the settings deep link rides: the BARE
// noun is the knob API (agent/api registers it exactly), and the TRAILING-SLASH path
// belongs to the SPA - it misses every API pattern and the catch-all hands it to
// spaHandler, the same door /board/ uses. The shell writes the SPA form into the
// address bar for exactly this reason: a copied or bookmarked URL must land the app,
// never the JSON.
func TestSettingsPathTwoDoorContract(t *testing.T) {
	s := newTestServer()
	h := s.Handler()

	req := httptest.NewRequest(http.MethodGet, "/settings/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("/settings/ status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("/settings/ content-type = %q, want text/html", ct)
	}
	if !strings.Contains(rec.Body.String(), "<!DOCTYPE html") {
		t.Fatalf("/settings/ body is not the SPA shell")
	}

	// the API's door: unchanged, and never the shell. The JSON payload with
	// a live seam is TestSettingsGET's pin (agent/api); this harness carries
	// no settings seam, so the shape asserted here is the one the deep link
	// depends on - the bare noun is the route, never the app
	req = httptest.NewRequest(http.MethodGet, "/settings", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if ct := rec.Header().Get("Content-Type"); strings.HasPrefix(ct, "text/html") {
		t.Fatalf("/settings content-type = %q, want the API's own answer", ct)
	}
	if strings.Contains(rec.Body.String(), "<!DOCTYPE html") {
		t.Fatalf("/settings answered the SPA shell, want the knob API")
	}
}

func TestHealthMethodNotAllowed(t *testing.T) {
	s := newTestServer()
	req := httptest.NewRequest(http.MethodPost, "/health", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}
