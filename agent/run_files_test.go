package agent

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/EndoTheDev/omega/core"
)

// TestRunFilesRecordsWorkspacePaths pins the record's shape: absolute paths under the
// run workspace become workspace-relative slash paths, duplicates collapse, the read
// is sorted, and a path outside the workspace is not a workspace change.
func TestRunFilesRecordsWorkspacePaths(t *testing.T) {
	ws := t.TempDir()
	rec := NewRunFiles()
	rec.Add(ws, filepath.Join(ws, "src", "app.ts"))
	rec.Add(ws, filepath.Join(ws, "docs", "readme.md"))
	rec.Add(ws, filepath.Join(ws, "src", "app.ts")) // the same file twice is one path
	rec.Add(ws, filepath.Join(t.TempDir(), "outside.txt"))
	rec.Add(ws, "")

	want := []string{"docs/readme.md", "src/app.ts"}
	if got := rec.Paths(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Paths() = %v, want %v", got, want)
	}
	if got := (&RunFiles{}).Paths(); got != nil {
		t.Fatalf("empty record Paths() = %v, want nil", got)
	}
}

// TestRunFilesRecordedThroughContext is the tool-facing floor: RecordRunFile reads the
// record and the workspace off the run context, and a context without a recorder
// records nothing (the CLI loop and one-shot hosts keep no record).
func TestRunFilesRecordedThroughContext(t *testing.T) {
	ws := t.TempDir()
	rec := NewRunFiles()
	ctx := core.WithRunWorkspace(context.Background(), ws, "")
	ctx = WithRunFiles(ctx, rec)
	RecordRunFile(ctx, filepath.Join(ws, "a.txt"))
	RecordRunFile(context.Background(), filepath.Join(ws, "b.txt"))

	if got, want := rec.Paths(), []string{"a.txt"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Paths() = %v, want %v (a recorder-less run must record nothing)", got, want)
	}
}

func TestWorkspaceRelRefusesEscapes(t *testing.T) {
	ws := t.TempDir()
	for _, p := range []string{"..", "../evil.txt", filepath.Join(ws, "..", "evil.txt")} {
		if rel, ok := workspaceRel(ws, p); ok {
			t.Fatalf("workspaceRel(%q) = %q, true; want refused", p, rel)
		}
	}
	if rel, ok := workspaceRel(ws, filepath.Join(ws, "sub", "ok.txt")); !ok || rel != "sub/ok.txt" {
		t.Fatalf("workspaceRel(in-tree) = %q, %v; want sub/ok.txt, true", rel, ok)
	}
}
