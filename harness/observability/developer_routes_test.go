package observability

// developer_routes_test.go: the three read-only reads behind the developer panel.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/core"
)

func decodeBody[T any](t *testing.T, res *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %q: %v", res.Body.String(), err)
	}
	return out
}

func TestCapturesRouteServesTheLiveRing(t *testing.T) {
	captures := NewCaptureRing(0)
	captures.Append(sampleCapture("cap-1", "s1", 40))
	captures.Append(sampleCapture("cap-2", "s2", 40))
	rt := newRoutes(nil, NewRing(8), captures)

	res := httptest.NewRecorder()
	rt.handleCaptures(res, httptest.NewRequest(http.MethodGet, "/observability/captures", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.Code)
	}
	got := decodeBody[capturesResponse](t, res)
	if got.Source != "live" || len(got.Captures) != 2 || got.Returned != 2 {
		t.Fatalf("payload = %+v, want both live captures", got)
	}
	if got.CapacityBytes != CaptureLiveMax {
		t.Fatalf("capacity_bytes = %d, want %d", got.CapacityBytes, CaptureLiveMax)
	}

	res = httptest.NewRecorder()
	rt.handleCaptures(res, httptest.NewRequest(http.MethodPost, "/observability/captures", nil))
	if res.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d, want 405 (read-only)", res.Code)
	}
}

func TestCapturesRoutePrefersTheSessionCopy(t *testing.T) {
	ctx := &core.Context{}
	store := &fakeCaptureStore{}
	ctx.ApplyOffer("store", "store", store)
	_ = store.AppendCapture(nil, "s1", sampleCapture("cap-1", "s1", 24))

	rt := newRoutes(ctx, NewRing(8), NewCaptureRing(0))
	res := httptest.NewRecorder()
	rt.handleCaptures(res, httptest.NewRequest(http.MethodGet, "/observability/captures?session=s1", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.Code)
	}
	got := decodeBody[capturesResponse](t, res)
	if got.Source != "session" || len(got.Captures) != 1 || got.Captures[0].ID != "cap-1" {
		t.Fatalf("payload = %+v, want the session copy", got)
	}
}

func TestRequestsRouteReadsNewestFirstWithoutTheWireText(t *testing.T) {
	captures := NewCaptureRing(0)
	for i := 0; i < 3; i++ {
		c := sampleCapture([]string{"cap-1", "cap-2", "cap-3"}[i], "s1", 40)
		c.Status = "ok"
		c.Usage = core.CaptureUsage{PromptTokens: 10 + i}
		captures.Append(c)
	}
	rt := newRoutes(nil, NewRing(8), captures)
	res := httptest.NewRecorder()
	rt.handleRequests(res, httptest.NewRequest(http.MethodGet, "/observability/requests", nil))
	got := decodeBody[requestsResponse](t, res)
	if len(got.Requests) != 3 {
		t.Fatalf("rows = %d, want 3", len(got.Requests))
	}
	if got.Requests[0].ID != "cap-3" || got.Requests[2].ID != "cap-1" {
		t.Fatalf("order = %s..%s, want newest first", got.Requests[0].ID, got.Requests[2].ID)
	}
	if strings.Contains(res.Body.String(), strings.Repeat("p", 40)) {
		t.Fatal("the request log leaked section text")
	}
}

func TestEnvRouteNamesSecretKindsOnly(t *testing.T) {
	const secret = "sk-test-DO-NOT-LEAK-424242"
	t.Setenv("OMEGA_TEST_API_KEY", secret)

	ctx := &core.Context{}
	ctx.AddInfo(core.ExtensionInfo{Name: "observability", Tools: 0, CommandNames: []string{"logs"}})
	ctx.ApplyOffer("trust", "trust", fakeTrust{state: "trusted"})

	rt := newRoutes(ctx, NewRing(8), NewCaptureRing(0))
	res := httptest.NewRecorder()
	rt.handleEnv(res, httptest.NewRequest(http.MethodGet, "/observability/env", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.Code)
	}
	body := res.Body.String()
	if strings.Contains(body, secret) {
		t.Fatalf("the environment check leaked a secret value: %s", body)
	}
	got := decodeBody[envResponse](t, res)
	found := false
	for _, s := range got.Secrets {
		if s.Kind == "api key" && s.Count >= 1 {
			found = true
		}
	}
	if !found {
		t.Fatalf("secrets = %+v, want the planted api key kind", got.Secrets)
	}
	if got.Trust != "trusted" {
		t.Fatalf("trust = %q, want the offered state", got.Trust)
	}
	if len(got.Modules) != 1 || got.Modules[0].Name != "observability" || got.Commands[0] != "/logs" {
		t.Fatalf("env = %+v, want the mounted module and its command", got)
	}
	if got.WorkspaceRoot == "" {
		t.Fatal("workspace_root is empty; the test runs inside the repo, which carries AGENTS.md")
	}
	if got.BoundarySource != "process cwd" {
		t.Fatalf("boundary_source = %q, want process cwd without a session", got.BoundarySource)
	}
}

// TestEnvRouteDescribesTheSessionWorkspace pins the boundary row to the directory a
// command of that session runs in: the session's workspace pin, never the server's cwd.
func TestEnvRouteDescribesTheSessionWorkspace(t *testing.T) {
	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, ".env"), []byte("NAME=value\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx := &core.Context{}
	ctx.ApplyOffer("store", "store", fakeSessionStore{sess: core.Session{ID: "s1", Workspace: workspace}})
	ctx.ApplyOffer("trust", "trust", fakeTrust{state: "trusted"})

	rt := newRoutes(ctx, NewRing(8), NewCaptureRing(0))
	res := httptest.NewRecorder()
	rt.handleEnv(res, httptest.NewRequest(http.MethodGet, "/observability/env?session=s1", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.Code)
	}
	got := decodeBody[envResponse](t, res)
	if got.Boundary != workspace {
		t.Fatalf("boundary = %q, want the session workspace %q", got.Boundary, workspace)
	}
	if got.BoundarySource != "session workspace" {
		t.Fatalf("boundary_source = %q, want session workspace", got.BoundarySource)
	}
	dotenv := false
	for _, s := range got.Secrets {
		if s.Kind == "dotenv file" {
			dotenv = true
		}
	}
	if !dotenv {
		t.Fatalf("secrets = %+v, want the workspace dotenv probed", got.Secrets)
	}
	if got.Trust != "trusted" {
		t.Fatalf("trust = %q, want the state asked about the session workspace", got.Trust)
	}
	if cwd, err := os.Getwd(); err == nil {
		if got.Boundary == cwd || got.WorkspaceRoot == cwd {
			t.Fatalf("the body named the process cwd %q: %s", cwd, res.Body.String())
		}
	}
}

// TestEnvRouteFallsBackWhenTheSessionHasNoWorkspace: an unpinned session names the
// process cwd and says so, rather than pretending it described the pin.
func TestEnvRouteFallsBackWhenTheSessionHasNoWorkspace(t *testing.T) {
	ctx := &core.Context{}
	ctx.ApplyOffer("store", "store", fakeSessionStore{sess: core.Session{ID: "s1"}})

	rt := newRoutes(ctx, NewRing(8), NewCaptureRing(0))
	res := httptest.NewRecorder()
	rt.handleEnv(res, httptest.NewRequest(http.MethodGet, "/observability/env?session=s1", nil))
	got := decodeBody[envResponse](t, res)
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if got.Boundary != cwd || got.BoundarySource != "process cwd" {
		t.Fatalf("boundary = %q (%s), want the process cwd fallback", got.Boundary, got.BoundarySource)
	}
}

type fakeTrust struct{ state string }

func (f fakeTrust) State(string, bool, bool) string { return f.state }

type fakeSessionStore struct {
	sess core.Session
	err  error
}

func (f fakeSessionStore) GetSession(context.Context, string) (core.Session, error) {
	if f.err != nil {
		return core.Session{}, f.err
	}
	return f.sess, nil
}
