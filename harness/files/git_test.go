package files

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// gitFixture builds a throwaway repository with one committed file and returns its
// path. The capsule's git surface runs the real binary here: the parser alone cannot
// prove the route's jail or its diff shape.
func gitFixture(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not on PATH")
	}
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", ".")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatalf("seed a.txt: %v", err)
	}
	gitRun(t, dir, "add", "a.txt")
	gitRun(t, dir, "-c", "user.name=omega", "-c", "user.email=omega@local", "commit", "-qm", "one")
	return dir
}

func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// gitRoute drives one GET through the capsule's real mount.
func gitRoute(t *testing.T, root, query string) (int, map[string]any) {
	t.Helper()
	mux, routes, _, _ := filesRouteMuxWithStore(t)
	routes.SetDefaultWorkspace(root)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/files/git/"+query, nil))
	res := rec.Result()
	var body map[string]any
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	return res.StatusCode, body
}

func TestParseGitStatus(t *testing.T) {
	// -z records: "XY path" NUL, and a rename carries its source as the NEXT field
	raw := " M a.txt\x00?? new file.txt\x00RM b.txt\x00a.txt\x00"
	rows := parseGitStatus(raw)
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3: %+v", len(rows), rows)
	}
	if rows[0].Code != " M" || rows[0].Path != "a.txt" || rows[0].Orig != "" {
		t.Errorf("modified row = %+v", rows[0])
	}
	if rows[1].Code != "??" || rows[1].Path != "new file.txt" {
		t.Errorf("untracked row keeps its spaces: %+v", rows[1])
	}
	if rows[2].Code != "RM" || rows[2].Path != "b.txt" || rows[2].Orig != "a.txt" {
		t.Errorf("rename row = %+v", rows[2])
	}
	if got := parseGitStatus(""); len(got) != 0 {
		t.Errorf("empty status = %+v, want none", got)
	}
	if got := parseGitStatus("garbage\x00"); len(got) != 0 {
		t.Errorf("a non-porcelain field is skipped, got %+v", got)
	}
}

func TestContainStatusPath(t *testing.T) {
	// a repository rooted at the working directory: relative rows ride through
	for _, in := range []string{"a.txt", "dir/b.txt"} {
		if got, ok := containStatusPath("", in); !ok || got != in {
			t.Errorf("toplevel %q = %q, %v", in, got, ok)
		}
	}
	for _, in := range []string{"../outside.txt", "dir/../../outside.txt", "/etc/passwd"} {
		if got, ok := containStatusPath("", in); ok {
			t.Errorf("escaping path %q was accepted as %q", in, got)
		}
	}
	// a working directory under the toplevel: only its own subtree shows
	if got, ok := containStatusPath("sub/dir", "sub/dir/a.txt"); !ok || got != "a.txt" {
		t.Errorf("nested row = %q, %v", got, ok)
	}
	if _, ok := containStatusPath("sub/dir", "elsewhere/a.txt"); ok {
		t.Error("a sibling subtree row was accepted")
	}
	if _, ok := containStatusPath("sub/dir", "sub/dir/../../escape.txt"); ok {
		t.Error("a traversing nested row was accepted")
	}
}

func TestGitStatusRoute(t *testing.T) {
	dir := gitFixture(t)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatalf("modify: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("fresh\n"), 0o644); err != nil {
		t.Fatalf("untracked: %v", err)
	}
	code, body := gitRoute(t, dir, "status")
	if code != http.StatusOK {
		t.Fatalf("status = %d (%v)", code, body)
	}
	entries, _ := body["entries"].([]any)
	got := map[string]string{}
	for _, e := range entries {
		row := e.(map[string]any)
		got[row["path"].(string)] = row["code"].(string)
	}
	if got["a.txt"] != " M" || got["new.txt"] != "??" {
		t.Fatalf("entries = %v", got)
	}
	if body["repo"] == "" {
		t.Error("the response names the repository root")
	}
}

func TestGitStatusRefusesANonRepository(t *testing.T) {
	dir := t.TempDir()
	code, body := gitRoute(t, dir, "status")
	if code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (%v)", code, body)
	}
	if msg, _ := body["error"].(string); !strings.Contains(msg, "git") {
		t.Errorf("error = %q, want a git verdict", msg)
	}
}

func TestGitDiffRoute(t *testing.T) {
	dir := gitFixture(t)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatalf("modify: %v", err)
	}
	code, body := gitRoute(t, dir, "diff?path=a.txt")
	if code != http.StatusOK {
		t.Fatalf("status = %d (%v)", code, body)
	}
	text, _ := body["diff"].(string)
	if !strings.Contains(text, "@@ ") || !strings.Contains(text, "+two") {
		t.Fatalf("diff = %q, want a hunk carrying the added line", text)
	}
	if body["binary"] == true || body["truncated"] == true {
		t.Errorf("a small text diff is neither binary nor truncated: %v", body)
	}

	// an untracked path has no HEAD entry: the no-index lane renders it as a new file
	if err := os.WriteFile(filepath.Join(dir, "fresh.txt"), []byte("fresh\n"), 0o644); err != nil {
		t.Fatalf("untracked: %v", err)
	}
	code, body = gitRoute(t, dir, "diff?path=fresh.txt")
	if code != http.StatusOK {
		t.Fatalf("untracked status = %d (%v)", code, body)
	}
	if text, _ := body["diff"].(string); !strings.Contains(text, "+fresh") || !strings.Contains(text, "new file mode") {
		t.Fatalf("untracked diff = %q, want a new-file delta", text)
	}
}

func TestGitDiffFlagsBinary(t *testing.T) {
	dir := gitFixture(t)
	if err := os.WriteFile(filepath.Join(dir, "blob.bin"), []byte{0x00, 0x01, 0x02}, 0o644); err != nil {
		t.Fatalf("seed binary: %v", err)
	}
	gitRun(t, dir, "add", "blob.bin")
	gitRun(t, dir, "-c", "user.name=omega", "-c", "user.email=omega@local", "commit", "-qm", "blob")
	if err := os.WriteFile(filepath.Join(dir, "blob.bin"), []byte{0x00, 0xff, 0x02}, 0o644); err != nil {
		t.Fatalf("modify binary: %v", err)
	}
	code, body := gitRoute(t, dir, "diff?path=blob.bin")
	if code != http.StatusOK {
		t.Fatalf("status = %d (%v)", code, body)
	}
	if body["binary"] != true {
		t.Errorf("binary = %v, want true", body["binary"])
	}
	if text, _ := body["diff"].(string); text != "" {
		t.Errorf("a binary delta renders no text, got %q", text)
	}
}

func TestGitDiffRefusesEscapingPaths(t *testing.T) {
	dir := gitFixture(t)
	// the segment rules refuse the path before git is consulted at all
	for _, q := range []string{"diff?path=../../etc/passwd", "diff?path=/etc/passwd", "diff?path=.", "diff"} {
		code, body := gitRoute(t, dir, q)
		if code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400 (%v)", q, code, body)
		}
	}
}

func TestCapDiff(t *testing.T) {
	small := strings.Repeat("x\n", 4)
	if got, cut := capDiff(small); cut || got != small {
		t.Errorf("a body under the cap is untouched")
	}
	big := strings.Repeat(strings.Repeat("y", 99)+"\n", gitDiffCap/100+10)
	got, cut := capDiff(big)
	if !cut {
		t.Fatal("an oversized body reports the cut")
	}
	if len(got) > gitDiffCap || !strings.HasSuffix(got, "\n") {
		t.Errorf("the cut lands on a line boundary under the cap: %d bytes", len(got))
	}
}

func TestDiffIsBinary(t *testing.T) {
	if diffIsBinary("diff --git a/x b/x\n@@ -1 +1 @@\n-a\n+b\n") {
		t.Error("a text delta is not binary")
	}
	for _, raw := range []string{
		"Binary files a/x and b/x differ\n",
		"GIT binary patch\nliteral 3\n",
		"@@\n\x00\x01",
	} {
		if !diffIsBinary(raw) {
			t.Errorf("%q reads as binary", raw)
		}
	}
}
