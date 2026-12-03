package files

import (
	"context"
	"reflect"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// TestRunRecordsWrittenFilesOnly pins the card's run shapes: a run that writes two files
// records exactly those two (workspace-relative), a batch records every op it applied,
// and a run that only reads records none.
func TestRunRecordsWrittenFilesOnly(t *testing.T) {
	ws := t.TempDir()
	rec := agent.NewRunFiles()
	ctx := core.WithRunWorkspace(context.Background(), ws, "")
	ctx = agent.WithRunFiles(ctx, rec)
	p := &FileProvider{}

	if _, err := p.RunWriteFile(ctx, map[string]any{"path": "src/a.ts", "content": "a"}); err != nil {
		t.Fatalf("write a: %v", err)
	}
	if _, err := p.RunWriteFile(ctx, map[string]any{"path": "docs/b.md", "content": "b"}); err != nil {
		t.Fatalf("write b: %v", err)
	}
	if _, err := p.RunReadFile(ctx, map[string]any{"path": "src/a.ts"}); err != nil {
		t.Fatalf("read a: %v", err)
	}
	if _, err := p.RunEdit(ctx, map[string]any{"path": "src/a.ts", "old_string": "a", "new_string": "aa"}); err != nil {
		t.Fatalf("edit a: %v", err)
	}

	want := []string{"docs/b.md", "src/a.ts"}
	if got := rec.Paths(); !reflect.DeepEqual(got, want) {
		t.Fatalf("recorded %v, want %v", got, want)
	}

	// A read-only run records nothing.
	reads := agent.NewRunFiles()
	readCtx := core.WithRunWorkspace(context.Background(), ws, "")
	readCtx = agent.WithRunFiles(readCtx, reads)
	if _, err := p.RunReadFile(readCtx, map[string]any{"path": "src/a.ts"}); err != nil {
		t.Fatalf("read: %v", err)
	}
	if got := reads.Paths(); got != nil {
		t.Fatalf("read-only run recorded %v, want none", got)
	}
}

// TestRunRecordsBatchOnlyAfterCommit pins the rollback edge: a batch that fails midway
// restores its files and must leave no path in the record.
func TestRunRecordsBatchOnlyAfterCommit(t *testing.T) {
	ws := t.TempDir()
	rec := agent.NewRunFiles()
	ctx := core.WithRunWorkspace(context.Background(), ws, "")
	ctx = agent.WithRunFiles(ctx, rec)
	p := &FileProvider{}

	batch := p.Tools()["files.batch"]
	if _, err := batch.Run(ctx, map[string]any{"operations": []map[string]any{
		{"action": "write", "path": "one.txt", "content": "1"},
		{"action": "write", "path": "two.txt", "content": "2"},
	}}); err != nil {
		t.Fatalf("batch: %v", err)
	}
	if got, want := rec.Paths(), []string{"one.txt", "two.txt"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("batch recorded %v, want %v", got, want)
	}

	rolled := agent.NewRunFiles()
	failCtx := core.WithRunWorkspace(context.Background(), t.TempDir(), "")
	failCtx = agent.WithRunFiles(failCtx, rolled)
	if _, err := batch.Run(failCtx, map[string]any{"operations": []map[string]any{
		{"action": "write", "path": "kept.txt", "content": "x"},
		{"action": "edit", "path": "missing.txt", "old_string": "a", "new_string": "b"},
	}}); err == nil {
		t.Fatal("batch with a missing edit target succeeded, want the rollback error")
	}
	if got := rolled.Paths(); got != nil {
		t.Fatalf("rolled-back batch recorded %v, want none", got)
	}
}
