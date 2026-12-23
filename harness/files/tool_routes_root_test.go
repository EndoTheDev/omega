package files

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/agent"
)

// Every root-resolution test here drives the HTTP handlers, never the resolver alone -
// the law lives on the wire (resolveFilesRoot carries it).

func filesRootServer(t *testing.T) (*http.ServeMux, string, agent.StoreProvider, func(string)) {
	t.Helper()
	mux, r, st, cwd := filesRouteMuxWithStore(t)
	return mux, cwd, st, filesDefaultSetter(r)
}

func createWorkspaceSession(t *testing.T, st agent.StoreProvider, dir string) string {
	t.Helper()
	sst, ok := st.(interface {
		CreateSession(context.Context, string, string, string) error
		SetSessionWorkspace(context.Context, string, string) error
	})
	if !ok {
		t.Fatalf("store does not expose the workspace seam")
	}
	id := "sess-root-law"
	ctx := context.Background()
	if err := sst.CreateSession(ctx, id, "", "root law"); err != nil {
		if !strings.Contains(err.Error(), "exists") && !strings.Contains(err.Error(), "unique") {
			t.Fatalf("create session: %v", err)
		}
	}
	if err := sst.SetSessionWorkspace(ctx, id, dir); err != nil {
		t.Fatalf("set session workspace: %v", err)
	}
	return id
}

func browseRoot(t *testing.T, s *http.ServeMux, url string) (int, string, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, url, nil)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	res := rec.Result()
	var body map[string]any
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatalf("decode response body: %v", err)
	}
	root, _ := body["root"].(string)
	source, _ := body["source"].(string)
	return res.StatusCode, root, source
}

func TestFilesRootResolutionChain(t *testing.T) {
	s, cwd, st, setDefault := filesRootServer(t)
	// The cwd root comes from os.Getwd, which reports the real path; on macOS that is
	// /private/var/... while the fixture's t.TempDir() keeps the /var symlink spelling.
	if real, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = real
	}

	status, root, source := browseRoot(t, s, "/files/browse")
	// The server may answer the env's own spelling (an 8.3 short temp path on a
	// hosted Windows runner); compare real paths on both sides.
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	// SameFile is the last word: on Windows a directory has one identity and several spellings.
	if fi, err := os.Stat(root); err == nil {
		if want, err := os.Stat(cwd); err == nil && os.SameFile(fi, want) {
			root = cwd
		}
	}
	if status != http.StatusOK || root != cwd || source != filesSourceCwd {
		t.Fatalf("bare browse: status=%d root=%q source=%q; want 200 %q %q",
			status, root, source, cwd, filesSourceCwd)
	}

	ws := t.TempDir()
	_ = os.MkdirAll(filepath.Join(ws, "marker"), 0o755) // setup
	setDefault(ws)
	_, root, source = browseRoot(t, s, "/files/browse")
	if source != filesSourceDefault || root != ws {
		t.Fatalf("default-only browse: root=%q source=%q; want %q %q", root, source, ws, filesSourceDefault)
	}

	sessDir := t.TempDir()
	id := createWorkspaceSession(t, st, sessDir)
	_, root, source = browseRoot(t, s, fmt.Sprintf("/files/browse?session=%s", id))
	if source != filesSourceSession || root != sessDir {
		t.Fatalf("session browse: root=%q source=%q; want %q %q", root, source, sessDir, filesSourceSession)
	}
}

func TestFilesRootSessionOutranksDefault(t *testing.T) {
	// Direct check of the same ordering the chain test walks, at the sub-listing level:
	// the session workspace's marker dir lists, the default workspace's never does.
	s, _, st, setDefault := filesRootServer(t)
	ws := t.TempDir()
	sessDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(sessDir, "sess-marker"), 0o755) // setup
	_ = os.MkdirAll(filepath.Join(ws, "default-marker"), 0o755)   // setup
	setDefault(ws)
	id := createWorkspaceSession(t, st, sessDir)

	req := httptest.NewRequest(http.MethodGet, "/files/browse?session="+id, nil)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	var body struct {
		Entries []fileEntry `json:"entries"`
		Root    string      `json:"root"`
		Source  string      `json:"source"`
	}
	if err := json.NewDecoder(rec.Result().Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Source != filesSourceSession || body.Root != sessDir {
		t.Fatalf("root=%q source=%q; want %q %q", body.Root, body.Source, sessDir, filesSourceSession)
	}
	found := false
	for _, e := range body.Entries {
		if e.Name == "sess-marker" {
			found = true
		}
		if e.Name == "default-marker" {
			t.Fatalf("default workspace's entries leaked into a session-rooted listing")
		}
	}
	if !found {
		t.Fatalf("session workspace's listing missing its marker: %+v", body.Entries)
	}
}

func TestFilesRootUnknownSessionFallsToDefault(t *testing.T) {
	// The law: an unknown session id falls through (no 404 on browse) -
	// a draft tab or a lost id must not break the files surface.
	s, _, _, setDefault := filesRootServer(t)
	setDefault(t.TempDir())
	status, _, source := browseRoot(t, s, "/files/browse?session=eph-nope")
	if status != http.StatusOK || source != filesSourceDefault {
		t.Fatalf("unknown session: status=%d source=%q; want 200 %q", status, source, filesSourceDefault)
	}
	s2 := filesRouteMux(t)
	cwd2, _ := os.Getwd()
	status, root, source := browseRoot(t, s2, "/files/browse?session=eph-nope")
	if status != http.StatusOK || root != cwd2 || source != filesSourceCwd {
		t.Fatalf("unknown session, no default: status=%d root=%q source=%q; want 200 %q %q",
			status, root, source, cwd2, filesSourceCwd)
	}
}

func TestFilesConfinementUnderSessionRoot(t *testing.T) {
	// TRUST BOUNDARY: with the tree rooted on a session workspace AWAY from the process
	// cwd, a relative path must still be jailed to the RESOLVED root - browse inside
	// works, traversal and writes through symlinks out die on the same rules as ever.
	s, cwd, st, _ := filesRootServer(t)
	sessDir := t.TempDir()
	id := createWorkspaceSession(t, st, sessDir)
	_ = os.WriteFile(filepath.Join(sessDir, "notes.txt"), []byte("hello"), 0o644) // setup

	req := httptest.NewRequest(http.MethodGet, "/files/read?path=notes.txt&session="+id, nil)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Result().StatusCode != http.StatusOK {
		t.Fatalf("read inside session root: status=%d", rec.Result().StatusCode)
	}

	cwdFile := filepath.Join(cwd, "only-in-cwd.txt")
	_ = os.WriteFile(cwdFile, []byte("x"), 0o644) // setup
	req = httptest.NewRequest(http.MethodGet, "/files/read?path=only-in-cwd.txt&session="+id, nil)
	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Result().StatusCode != http.StatusNotFound {
		t.Fatalf("read of a cwd file through a session-rooted request: status=%d; want 404",
			rec.Result().StatusCode)
	}

	// write into the session root lands THERE, never in cwd
	sessionParam := id
	req = httptest.NewRequest(http.MethodPost, "/files/write",
		strings.NewReader(fmt.Sprintf(`{"path":"made.txt","content":"y","session":%q}`, sessionParam)))
	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Result().StatusCode != http.StatusOK {
		t.Fatalf("write under session root: status=%d", rec.Result().StatusCode)
	}
	if _, err := os.Stat(filepath.Join(sessDir, "made.txt")); err != nil {
		t.Fatalf("wrote file missing from the session workspace: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cwd, "made.txt")); err == nil {
		t.Fatalf("the write landed in the process cwd - root confinement broken")
	}

	req = httptest.NewRequest(http.MethodGet, "/files/browse?path=..&session="+id, nil)
	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Result().StatusCode != http.StatusBadRequest {
		t.Fatalf("traversal under session root: status=%d; want 400", rec.Result().StatusCode)
	}
}

func TestFilesReadUnderWorkspaceRoot(t *testing.T) {
	// The settings pane's "open the config file" link: config_path is the absolute path of
	// <home>/config/config.yaml, outside any focused workspace. The viewer ref carries the
	// config folder as the request workspace and the bare file name as the relative path.
	s, _, _, _ := filesRootServer(t)
	cfgDir := filepath.Join(t.TempDir(), "config")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatalf("mkdir config dir: %v", err)
	}
	body := "provider:\n  model_name: demo\n"
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yaml"), []byte(body), 0o644); err != nil {
		t.Fatalf("write config.yaml: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet,
		"/files/read?path=config.yaml&workspace="+url.QueryEscape(cfgDir), nil)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Result().StatusCode != http.StatusOK {
		t.Fatalf("read under the config workspace root: status=%d body=%s",
			rec.Result().StatusCode, rec.Body.String())
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode read response: %v", err)
	}
	if content, _ := got["content"].(string); content != body {
		t.Fatalf("content=%q; want %q", content, body)
	}

	// the absolute-path spelling the old link sent stays refused
	req = httptest.NewRequest(http.MethodGet,
		"/files/read?path="+url.QueryEscape(filepath.Join(cfgDir, "config.yaml")), nil)
	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Result().StatusCode != http.StatusBadRequest {
		t.Fatalf("absolute config path: status=%d; want 400", rec.Result().StatusCode)
	}
	if !strings.Contains(rec.Body.String(), "absolute paths are not allowed") {
		t.Fatalf("absolute config path: body=%s", rec.Body.String())
	}
}
