package agent

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The turn-copy persistence law: the agent run loop is the ONLY writer of turn copies.
// `AppendMessage` calls outside the storage packages (agent/ owns the TurnSink seam,
// harness/store/ is the store implementation itself) must be tree operations, session
// metadata entries, or extension-owned audit records - never user / assistant /
// tool-result copies of a run. Channels fetch and render; they do not append turn
// content.

var turnCopyAppendAllowlist = map[string]string{
	"agent/api/server_branch.go":   "tree operation - branch summary System marker on the child session",
	"agent/api/server_variants.go": "tree operation - core.NewVariantSelect marker",
	"harness/trust/verdict/hub.go": "verdict audit records (QuestionCard/Verdict) - extension-owned Q&A records, not model turns",
}

var appendMessageCall = regexp.MustCompile(`\.AppendMessage\(`)

// TestTurnCopyPersistenceLaw walks the repository source and fails on any.
func TestTurnCopyPersistenceLaw(t *testing.T) {
	root := repoRootForLaws(t)
	var violations []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			switch name {
			case ".git", ".worktrees", "static", "node_modules", "ui":
				// Webui build trees, VCS internals, and co-worker worktree copies. SkipDir prunes
				// only this subtree (SkipAll would end the whole walk - a nested <module>/ui would
				// silently hide every later path).
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "agent" || strings.HasPrefix(rel, "agent/") ||
			rel == "harness/store" || strings.HasPrefix(rel, "harness/store/") {
			return nil
		}
		if _, allowed := turnCopyAppendAllowlist[rel]; allowed {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, line := range strings.Split(string(data), "\n") {
			if appendMessageCall.MatchString(line) {
				violations = append(violations, rel+": "+strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	if len(violations) > 0 {
		t.Fatalf("turn-copy persistence law violated - the agent loop is the only writer of turn copies:\n%s",
			strings.Join(violations, "\n"))
	}
}

// repoRootForLaws walks up from the package directory until go.mod.
func repoRootForLaws(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("go.mod not found upward from %s", dir)
		}
		dir = parent
	}
}

// lockedAnswerStore is a store face with one method set: it answers only a locked error.
// The face is embedded, so every other method stays unset and is never called.
type lockedAnswerStore struct {
	StoreProvider
}

func (lockedAnswerStore) IsBusySaveError(err error) bool {
	return err != nil && strings.Contains(err.Error(), "locked")
}

// TestStoreTurnSinkAnswersTheBusyQuestion: the real sink hands the busy question to the
// store it writes through. The loop asks the sink after a failed save, and without this
// answer every failed save reads as damage and a locked store ends a live run.
func TestStoreTurnSinkAnswersTheBusyQuestion(t *testing.T) {
	sink := NewStoreTurnSink(lockedAnswerStore{}, "session", "")
	c, ok := sink.(StoreSaveClassifier)
	if !ok {
		t.Fatalf("the store sink does not answer the busy question: %T", sink)
	}
	if !c.IsBusySaveError(errors.New("database is locked (5)")) {
		t.Fatal("the sink did not hand a locked error to its store")
	}
	if c.IsBusySaveError(errors.New("disk I/O error")) {
		t.Fatal("the sink answered a damaged save as a lock wait without asking its store")
	}
}
