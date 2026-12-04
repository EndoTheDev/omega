// The read-only git surface behind the webui's git pane: the working tree's changed
// files (porcelain XY rows) and one path's unified diff. Nothing here writes - the
// terminal capsule still owns commit/push/pull, and no route touches the index.
package files

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/EndoTheDev/omega/core"
)

const (
	// gitDiffCap is the diff body's cap: a lockfile-sized delta truncates at a line
	// boundary and says so, instead of streaming megabytes into the pane.
	gitDiffCap = 256 * 1024
	// gitCommandTimeout bounds one git invocation so a wedged process cannot hold a
	// request (or the pane's fetch) open forever.
	gitCommandTimeout = 10 * time.Second
)

// gitStatusRow is one changed path: the porcelain XY code plus, for a rename or copy,
// the source path it came from.
type gitStatusRow struct {
	Path string `json:"path"`
	Code string `json:"code"`
	Orig string `json:"orig,omitempty"`
}

// gitCommand builds one read-only git invocation in dir. HideConsole is load-bearing:
// git.exe is a console child, and a console-less parent gives it a visible one.
func gitCommand(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", args...)
	core.HideConsole(cmd)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0", // a server never answers a credential prompt
		"GIT_OPTIONAL_LOCKS=0",  // a read takes no lock
		"LC_ALL=C",              // porcelain and diff hunk headers are machine contracts
	)
	return cmd
}

// runGit runs one read-only git command in dir and returns stdout. A non-zero exit is
// an error carrying git's stderr; a caller that tolerates a documented exit code
// (diff --no-index answers 1 for "differences found") matches it with exitCodeIs.
func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := gitCommand(ctx, dir, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return stdout.String(), fmt.Errorf("%w: %s", err, msg)
	}
	return stdout.String(), nil
}

// exitCodeIs reports whether err is a git exit with this code.
func exitCodeIs(err error, code int) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == code
}

// gitRepoRoot resolves root's repository toplevel plus the root's own prefix inside it
// ("" when the working directory IS the toplevel). Both ends are symlink-resolved, so a
// checkout reached through a link still compares equal; a working directory git places
// outside its own toplevel is refused rather than served.
func gitRepoRoot(ctx context.Context, root string) (top, prefix string, err error) {
	out, err := runGit(ctx, root, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", "", err
	}
	top = strings.TrimSpace(out)
	if top == "" {
		return "", "", errors.New("not a git repository")
	}
	realTop, terr := filepath.EvalSymlinks(top)
	if terr != nil {
		return "", "", terr
	}
	realRoot, rerr := filepath.EvalSymlinks(root)
	if rerr != nil {
		return "", "", rerr
	}
	rel, rerr := filepath.Rel(realTop, realRoot)
	if rerr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", errors.New("the working directory is outside the repository root")
	}
	if rel == "." {
		rel = ""
	}
	return filepath.ToSlash(realTop), filepath.ToSlash(rel), nil
}

// containStatusPath maps a toplevel-relative status path into working-directory form.
// git reports every row from the toplevel, so a repository whose root sits ABOVE the
// working directory yields rows the pane may not show; ok=false drops them.
func containStatusPath(prefix, topRel string) (string, bool) {
	if prefix == "" {
		clean := path.Clean(topRel)
		if clean == ".." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) {
			return "", false
		}
		return clean, true
	}
	rel, found := strings.CutPrefix(topRel, prefix+"/")
	if !found {
		return "", false
	}
	clean := path.Clean(rel)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", false
	}
	return clean, true
}

// parseGitStatus parses `git status --porcelain=v1 -z` output: NUL-separated
// "XY PATH" records, where a rename or copy record is followed by its source path as
// the next field. Paths arrive unquoted, so a name carrying spaces or a newline is
// ordinary data.
func parseGitStatus(raw string) []gitStatusRow {
	rows := make([]gitStatusRow, 0, 8)
	fields := strings.Split(raw, "\x00")
	for i := 0; i < len(fields); i++ {
		field := fields[i]
		// "XY " plus at least one path byte; anything else is not a porcelain row
		if len(field) < 4 || field[2] != ' ' {
			continue
		}
		row := gitStatusRow{Code: field[:2], Path: field[3:]}
		if row.Code[0] == 'R' || row.Code[0] == 'C' {
			if i+1 < len(fields) && fields[i+1] != "" {
				row.Orig = fields[i+1]
				i++
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// diffIsBinary reports whether git answered with a binary marker instead of a text
// delta; the pane renders the named placeholder, never a decoded byte soup.
func diffIsBinary(raw string) bool {
	if strings.ContainsRune(raw, 0) {
		return true
	}
	for _, line := range strings.Split(raw, "\n") {
		if strings.HasPrefix(line, "Binary files ") || strings.HasPrefix(line, "GIT binary patch") {
			return true
		}
	}
	return false
}

// capDiff cuts raw at the cap on a line boundary and reports whether it cut.
func capDiff(raw string) (string, bool) {
	if len(raw) <= gitDiffCap {
		return raw, false
	}
	cut := raw[:gitDiffCap]
	if i := strings.LastIndexByte(cut, '\n'); i >= 0 {
		cut = cut[:i+1]
	}
	return cut, true
}

// handleGitStatus serves GET /files/git/status?session=<id>: the working directory's
// changed paths against the session workspace root resolution law.
func (r *Routes) handleGitStatus(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	root, source, err := r.resolveFilesRoot(req.Context(), req.URL.Query().Get("session"))
	if err != nil {
		fileError(w, http.StatusInternalServerError, "resolve working directory: "+err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), gitCommandTimeout)
	defer cancel()
	top, prefix, err := gitRepoRoot(ctx, root)
	if err != nil {
		fileError(w, http.StatusBadRequest, "git status: "+err.Error())
		return
	}
	pathspec := "."
	if prefix != "" {
		pathspec = prefix
	}
	out, err := runGit(ctx, top, "status", "--porcelain=v1", "-z", "--", pathspec)
	if err != nil {
		fileError(w, http.StatusInternalServerError, "git status: "+err.Error())
		return
	}
	rows := make([]gitStatusRow, 0, 16)
	for _, row := range parseGitStatus(out) {
		p, ok := containStatusPath(prefix, row.Path)
		if !ok {
			continue
		}
		row.Path = p
		if row.Orig != "" {
			if orig, ook := containStatusPath(prefix, row.Orig); ook {
				row.Orig = orig
			} else {
				row.Orig = ""
			}
		}
		rows = append(rows, row)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"entries": rows,
		"root":    root,
		"repo":    top,
		"source":  source,
	})
}

// handleGitDiff serves GET /files/git/diff?path=<rel>&session=<id>: one path's unified
// diff (working tree + index against HEAD), capped and binary-aware. The path rides the
// read surface's segment rules, so no request can name a path above the working
// directory. An untracked path has no HEAD entry, so it renders through git's own
// no-index lane as a new-file diff.
func (r *Routes) handleGitDiff(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	rel, err := validateRelPath(req.URL.Query().Get("path"))
	if err != nil {
		fileError(w, http.StatusBadRequest, err.Error())
		return
	}
	if rel == "" {
		fileError(w, http.StatusBadRequest, "path is required")
		return
	}
	root, _, err := r.resolveFilesRoot(req.Context(), req.URL.Query().Get("session"))
	if err != nil {
		fileError(w, http.StatusInternalServerError, "resolve working directory: "+err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), gitCommandTimeout)
	defer cancel()
	top, prefix, err := gitRepoRoot(ctx, root)
	if err != nil {
		fileError(w, http.StatusBadRequest, "git diff: "+err.Error())
		return
	}
	topRel := rel
	if prefix != "" {
		topRel = prefix + "/" + rel
	}
	args := []string{"diff", "--no-color", "--no-ext-diff", "-U3"}
	// an unborn HEAD has no revision to diff against; the index-vs-worktree read is
	// then the whole truth.
	if _, verr := runGit(ctx, top, "rev-parse", "--verify", "--quiet", "HEAD"); verr == nil {
		args = append(args, "HEAD")
	}
	args = append(args, "--", topRel)
	out, derr := runGit(ctx, top, args...)
	if derr != nil {
		fileError(w, http.StatusInternalServerError, "git diff: "+derr.Error())
		return
	}
	if strings.TrimSpace(out) == "" {
		out, derr = runGit(ctx, top, "diff", "--no-color", "--no-index", "--", os.DevNull, topRel)
		if derr != nil && !exitCodeIs(derr, 1) {
			fileError(w, http.StatusInternalServerError, "git diff: "+derr.Error())
			return
		}
	}
	binary := diffIsBinary(out)
	if binary {
		out = ""
	}
	text, truncated := capDiff(out)
	writeJSON(w, http.StatusOK, map[string]any{
		"path":      rel,
		"diff":      text,
		"truncated": truncated,
		"binary":    binary,
	})
}
