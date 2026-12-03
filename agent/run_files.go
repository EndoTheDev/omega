package agent

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/EndoTheDev/omega/core"
)

// RunFiles is the run's write record: every workspace path its tools wrote, in one
// deduped set. The file tools report each successful write as it lands, so the set is
// the tool layer's own account of the run - never a diff read back afterwards.
type RunFiles struct {
	mu    sync.Mutex
	paths map[string]struct{}
}

// NewRunFiles returns an empty record.
func NewRunFiles() *RunFiles {
	return &RunFiles{paths: map[string]struct{}{}}
}

// Add records one written path. The path is stored workspace-relative and slash
// separated; a path outside the workspace is not a workspace change and is dropped.
func (f *RunFiles) Add(workspace, path string) {
	if f == nil || strings.TrimSpace(path) == "" {
		return
	}
	rel, ok := workspaceRel(workspace, path)
	if !ok {
		return
	}
	f.mu.Lock()
	f.paths[rel] = struct{}{}
	f.mu.Unlock()
}

// Paths returns the record as a sorted copy; nil when the run wrote nothing.
func (f *RunFiles) Paths() []string {
	if f == nil {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.paths) == 0 {
		return nil
	}
	out := make([]string, 0, len(f.paths))
	for p := range f.paths {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// workspaceRel maps one written path under the run workspace. A relative path is
// rooted at the workspace (the file tools resolve the same way); an absolute path
// outside it, or a different volume, has no workspace-relative form and is refused.
func workspaceRel(workspace, p string) (string, bool) {
	root := workspace
	if root == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", false
		}
		root = wd
	} else if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	abs := p
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(root, p)
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil {
		return "", false
	}
	rel = filepath.ToSlash(rel)
	if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || strings.HasPrefix(rel, "/") {
		return "", false
	}
	return rel, true
}

type runFilesKey struct{}

// WithRunFiles returns a child context carrying the run's write record.
func WithRunFiles(ctx context.Context, f *RunFiles) context.Context {
	if f == nil {
		return ctx
	}
	return context.WithValue(ctx, runFilesKey{}, f)
}

// RunFilesFrom returns the run's write record, or nil when the host keeps none.
func RunFilesFrom(ctx context.Context) *RunFiles {
	f, _ := ctx.Value(runFilesKey{}).(*RunFiles)
	return f
}

// RecordRunFile reports one successful tool write into the run's record. A run with no
// recorder (the CLI loop, one-shot hosts, tests) is the no-op floor.
func RecordRunFile(ctx context.Context, path string) {
	f := RunFilesFrom(ctx)
	if f == nil {
		return
	}
	f.Add(core.RunWorkspace(ctx), path)
}
