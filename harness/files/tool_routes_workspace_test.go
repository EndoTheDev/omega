package files

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The request workspace is the root a sessionless tab names: a new unsaved chat (or no
// chat in focus) sends the folder its status bar shows. The law under test is the wire's:
// the folder is resolved by the same validator the session picker's own write path uses
// (core.ResolveWorkspaceDir), a saved session's row still outranks it, and a folder that
// validator refuses is a loud 400 - never a silent fallback to the default root.

func requestFilesBrowse(t *testing.T, s *http.ServeMux, query url.Values) (int, string, string, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/files/browse?"+query.Encode(), nil)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	res := rec.Result()
	var body struct {
		Root    string      `json:"root"`
		Source  string      `json:"source"`
		Error   string      `json:"error"`
		Entries []fileEntry `json:"entries"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatalf("decode response body: %v", err)
	}
	return res.StatusCode, body.Root, body.Source, body.Error
}

func sameDir(t *testing.T, a, b string) bool {
	t.Helper()
	fa, err := os.Stat(a)
	if err != nil {
		t.Fatalf("stat %q: %v", a, err)
	}
	fb, err := os.Stat(b)
	if err != nil {
		t.Fatalf("stat %q: %v", b, err)
	}
	return os.SameFile(fa, fb)
}

func TestFilesRootRequestWorkspaceListsThatFolder(t *testing.T) {
	s, _, _, setDefault := filesRootServer(t)
	// The default carries a marker the request's folder must never show: a fallback would
	// leak it into the listing.
	def := t.TempDir()
	_ = os.MkdirAll(filepath.Join(def, "default-marker"), 0o755) // setup
	setDefault(def)
	picked := t.TempDir()
	_ = os.MkdirAll(filepath.Join(picked, "picked-marker"), 0o755) // setup
	_ = os.WriteFile(filepath.Join(picked, "notes.txt"), []byte("hello"), 0o644)

	status, root, source, msg := requestFilesBrowse(t, s, url.Values{"workspace": {picked}})
	if status != http.StatusOK || source != filesSourceWorkspace {
		t.Fatalf("workspace browse: status=%d source=%q err=%q; want 200 %q",
			status, source, msg, filesSourceWorkspace)
	}
	if !sameDir(t, root, picked) {
		t.Fatalf("workspace browse root=%q; want %q", root, picked)
	}

	req := httptest.NewRequest(http.MethodGet,
		"/files/browse?"+url.Values{"path": {"picked-marker"}, "workspace": {picked}}.Encode(), nil)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Result().StatusCode != http.StatusOK {
		t.Fatalf("sub-listing under the request workspace: status=%d", rec.Result().StatusCode)
	}

	// the read half runs the same resolution: the file is served from the picked folder
	// while the default stays the root of a sessionless request without the field.
	req = httptest.NewRequest(http.MethodGet,
		"/files/read?"+url.Values{"path": {"notes.txt"}, "workspace": {picked}}.Encode(), nil)
	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Result().StatusCode != http.StatusOK {
		t.Fatalf("read under the request workspace: status=%d", rec.Result().StatusCode)
	}
	var read struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(rec.Result().Body).Decode(&read); err != nil {
		t.Fatalf("decode read: %v", err)
	}
	if read.Content != "hello" {
		t.Fatalf("read content=%q; want the picked folder's file", read.Content)
	}
	if _, root, source, _ = requestFilesBrowse(t, s, url.Values{}); source != filesSourceDefault || !sameDir(t, root, def) {
		t.Fatalf("bare browse after the workspace read: root=%q source=%q; want the default", root, source)
	}
}

func TestFilesRootWriteLandsInRequestWorkspace(t *testing.T) {
	s, _, _, setDefault := filesRootServer(t)
	def := t.TempDir()
	setDefault(def)
	picked := t.TempDir()

	body := fmt.Sprintf(`{"path":"made.txt","content":"y","workspace":%q}`, picked)
	req := httptest.NewRequest(http.MethodPost, "/files/write", strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Result().StatusCode != http.StatusOK {
		t.Fatalf("write under the request workspace: status=%d body=%s",
			rec.Result().StatusCode, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(picked, "made.txt")); err != nil {
		t.Fatalf("the write missed the request workspace: %v", err)
	}
	if _, err := os.Stat(filepath.Join(def, "made.txt")); err == nil {
		t.Fatalf("the write landed in the default workspace instead")
	}
}

func TestFilesRootSessionRowOutranksRequestWorkspace(t *testing.T) {
	s, _, st, _ := filesRootServer(t)
	pinned := t.TempDir()
	picked := t.TempDir()
	id := createWorkspaceSession(t, st, pinned)

	status, root, source, msg := requestFilesBrowse(t, s,
		url.Values{"session": {id}, "workspace": {picked}})
	if status != http.StatusOK || source != filesSourceSession {
		t.Fatalf("session+workspace browse: status=%d source=%q err=%q; want 200 %q",
			status, source, msg, filesSourceSession)
	}
	if !sameDir(t, root, pinned) {
		t.Fatalf("root=%q; want the session row %q", root, pinned)
	}
}

func TestFilesRootRefusedRequestWorkspaceIs400(t *testing.T) {
	s, cwd, _, setDefault := filesRootServer(t)
	def := t.TempDir()
	_ = os.MkdirAll(filepath.Join(def, "default-marker"), 0o755) // setup
	setDefault(def)
	file := filepath.Join(cwd, "plain.txt")
	_ = os.WriteFile(file, []byte("x"), 0o644) // setup

	cases := []struct {
		name      string
		workspace string
	}{
		{"relative", "not/absolute"},
		{"missing", filepath.Join(cwd, "no-such-folder")},
		{"a file, not a directory", file},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, root, _, msg := requestFilesBrowse(t, s, url.Values{"workspace": {tc.workspace}})
			if status != http.StatusBadRequest {
				t.Fatalf("status=%d root=%q source-fallback err=%q; want 400", status, root, msg)
			}
			if msg == "" {
				t.Fatalf("a refused workspace must answer the validator's reason")
			}
			if root != "" && sameDir(t, root, def) {
				t.Fatalf("a refused workspace fell back to the default root")
			}
		})
	}

	// the write half answers the same refusal instead of touching the default root
	body := fmt.Sprintf(`{"path":"made.txt","content":"y","workspace":%q}`, "not/absolute")
	req := httptest.NewRequest(http.MethodPost, "/files/write", strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Result().StatusCode != http.StatusBadRequest {
		t.Fatalf("write with a refused workspace: status=%d; want 400", rec.Result().StatusCode)
	}
	if _, err := os.Stat(filepath.Join(def, "made.txt")); err == nil {
		t.Fatalf("a refused workspace write landed in the default root")
	}
}
