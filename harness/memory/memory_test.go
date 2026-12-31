package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/agent"
)

// newTestMemory creates a FileMemory with temp files and small limits.
func newTestMemory(t *testing.T) *FileMemory {
	t.Helper()
	dir := t.TempDir()
	cfg := Config{
		Enabled:              true,
		UserProfileEnabled:   true,
		CharLimit:            200,
		UserProfileCharLimit: 100,
		File:                 filepath.Join(dir, "memory.md"),
		UserProfileFile:      filepath.Join(dir, "user.md"),
	}
	return NewFileMemory(cfg)
}

func TestFileMemoryAddLoad(t *testing.T) {
	fm := newTestMemory(t)

	if _, err := fm.Add(targetMemory, "Project uses Go 1.26."); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if _, err := fm.Add(targetMemory, "Build with go build ./..."); err != nil {
		t.Fatalf("Add 2: %v", err)
	}

	entries, err := fm.List(targetMemory)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(entries))
	}
	if entries[0] != "Project uses Go 1.26." {
		t.Errorf("entry[0] = %q", entries[0])
	}
	if entries[1] != "Build with go build ./..." {
		t.Errorf("entry[1] = %q", entries[1])
	}

	data, _ := os.ReadFile(fm.memoryFile)
	if !strings.Contains(string(data), "§") {
		t.Errorf("file does not contain § delimiter: %s", string(data))
	}
}

func TestFileMemoryAddUserTarget(t *testing.T) {
	fm := newTestMemory(t)

	if _, err := fm.Add(targetUser, "Prefers concise responses."); err != nil {
		t.Fatalf("Add user: %v", err)
	}

	entries, err := fm.List(targetUser)
	if err != nil {
		t.Fatalf("List user: %v", err)
	}
	if len(entries) != 1 || entries[0] != "Prefers concise responses." {
		t.Fatalf("unexpected user entries: %v", entries)
	}
}

func TestFileMemoryReplace(t *testing.T) {
	fm := newTestMemory(t)
	fm.Add(targetMemory, "User prefers dark mode in all editors")
	fm.Add(targetMemory, "Project uses Python 3.12")

	if _, err := fm.Replace(targetMemory, "dark mode", "User prefers light mode in VS Code, dark mode in terminal"); err != nil {
		t.Fatalf("Replace: %v", err)
	}

	entries, _ := fm.List(targetMemory)
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(entries))
	}
	if !strings.Contains(entries[0], "light mode") {
		t.Errorf("entry[0] not replaced: %q", entries[0])
	}
	if entries[1] != "Project uses Python 3.12" {
		t.Errorf("entry[1] changed: %q", entries[1])
	}
}

func TestFileMemoryReplaceAmbiguous(t *testing.T) {
	fm := newTestMemory(t)
	fm.Add(targetMemory, "User likes Go")
	fm.Add(targetMemory, "User likes Go a lot")

	_, err := fm.Replace(targetMemory, "User likes Go", "User loves Go")
	if err == nil {
		t.Fatal("expected ambiguous match error")
	}
	if !strings.Contains(err.Error(), "multiple entries") {
		t.Errorf("expected 'multiple entries' error, got: %v", err)
	}
}

func TestFileMemoryReplaceNotFound(t *testing.T) {
	fm := newTestMemory(t)
	fm.Add(targetMemory, "Some fact")

	_, err := fm.Replace(targetMemory, "nonexistent", "new fact")
	if err == nil {
		t.Fatal("expected not found error")
	}
	if !strings.Contains(err.Error(), "no entry matching") {
		t.Errorf("expected 'no entry matching' error, got: %v", err)
	}
}

func TestFileMemoryRemove(t *testing.T) {
	fm := newTestMemory(t)
	fm.Add(targetMemory, "Keep this")
	fm.Add(targetMemory, "Delete this")
	fm.Add(targetMemory, "Also keep")

	if _, err := fm.Remove(targetMemory, "Delete this"); err != nil {
		t.Fatalf("Remove: %v", err)
	}

	entries, _ := fm.List(targetMemory)
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(entries))
	}
	if entries[0] != "Keep this" || entries[1] != "Also keep" {
		t.Errorf("unexpected entries: %v", entries)
	}
}

func TestFileMemoryCharLimit(t *testing.T) {
	fm := newTestMemory(t) // limit 200 chars

	long := strings.Repeat("x", 180)
	if _, err := fm.Add(targetMemory, long); err != nil {
		t.Fatalf("Add: %v", err)
	}

	_, err := fm.Add(targetMemory, strings.Repeat("y", 50))
	if err == nil {
		t.Fatal("expected char limit error")
	}
	if !strings.Contains(err.Error(), "exceed the limit") {
		t.Errorf("expected 'exceed the limit' error, got: %v", err)
	}
	if !strings.Contains(err.Error(), "Consolidate") {
		t.Errorf("expected error to mention Consolidate, got: %v", err)
	}
}

func TestFileMemoryDuplicate(t *testing.T) {
	fm := newTestMemory(t)
	fm.Add(targetMemory, "User prefers Go")

	usage, err := fm.Add(targetMemory, "User prefers Go")
	if err != nil {
		t.Fatalf("Add duplicate should not error: %v", err)
	}
	if !strings.Contains(usage, "no duplicate") {
		t.Errorf("expected 'no duplicate' message, got: %q", usage)
	}

	entries, _ := fm.List(targetMemory)
	if len(entries) != 1 {
		t.Errorf("expected 1 entry, got %d", len(entries))
	}
}

func TestFileMemoryBatch(t *testing.T) {
	fm := newTestMemory(t)
	tp := &memoryToolProvider{mem: fm}

	result := tp.runBatch([]memoryOp{
		{Action: "add", Target: targetMemory, Content: "First entry"},
		{Action: "add", Target: targetMemory, Content: "Second entry"},
		{Action: "remove", Target: targetMemory, OldText: "First"},
	})

	var res memoryResult
	if err := json.Unmarshal([]byte(result), &res); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !res.Success {
		t.Fatalf("batch failed: %s", res.Error)
	}

	entries, _ := fm.List(targetMemory)
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry after batch, got %d", len(entries))
	}
	if entries[0] != "Second entry" {
		t.Errorf("expected 'Second entry', got %q", entries[0])
	}
}

// TestFileMemoryBatchRollback is the atomicity gate: a failing [remove, add] batch must
// leave the remove rolled back, not applied.
func TestFileMemoryBatchRollback(t *testing.T) {
	fm := newTestMemory(t)
	if _, err := fm.Add(targetMemory, "Keep me"); err != nil {
		t.Fatalf("seed add: %v", err)
	}
	tp := &memoryToolProvider{mem: fm}

	// remove succeeds, then the add fails on its own terms (empty
	// content). The remove must be rolled back.
	result := tp.runBatch([]memoryOp{
		{Action: "remove", Target: targetMemory, OldText: "Keep me"},
		{Action: "add", Target: targetMemory, Content: ""},
	})

	var res memoryResult
	if err := json.Unmarshal([]byte(result), &res); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if res.Success {
		t.Fatalf("batch unexpectedly succeeded: %s", result)
	}
	if !strings.Contains(res.Error, "rolled back") {
		t.Errorf("error should report rollback: %s", res.Error)
	}
	entries, _ := fm.List(targetMemory)
	if len(entries) != 1 || entries[0] != "Keep me" {
		t.Fatalf("remove not rolled back, entries = %v", entries)
	}
}

// TestFileMemoryBatchRollbackCharLimit covers the subtler failure: [add, add oversized]
// - the second add trips the char limit and the first add must vanish too.
func TestFileMemoryBatchRollbackCharLimit(t *testing.T) {
	fm := newTestMemory(t)
	tp := &memoryToolProvider{mem: fm}

	result := tp.runBatch([]memoryOp{
		{Action: "add", Target: targetMemory, Content: "small entry"},
		{Action: "add", Target: targetMemory, Content: strings.Repeat("x", fm.targetLimit(targetMemory)+10)},
	})

	var res memoryResult
	if err := json.Unmarshal([]byte(result), &res); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if res.Success {
		t.Fatalf("batch unexpectedly succeeded: %s", result)
	}
	entries, _ := fm.List(targetMemory)
	if len(entries) != 0 {
		t.Fatalf("first add not rolled back, entries = %v", entries)
	}
}

func TestFileMemorySnapshot(t *testing.T) {
	fm := newTestMemory(t)
	fm.Add(targetMemory, "Test fact one")
	fm.Add(targetMemory, "Test fact two")
	fm.Add(targetUser, "User preference")

	snap := fm.Snapshot()

	if !strings.Contains(snap, "MEMORY") {
		t.Error("snapshot missing MEMORY section")
	}
	if !strings.Contains(snap, "USER PROFILE") {
		t.Error("snapshot missing USER PROFILE section")
	}
	if !strings.Contains(snap, "Test fact one") {
		t.Error("snapshot missing entry content")
	}
	if !strings.Contains(snap, "chars") {
		t.Error("snapshot missing usage info")
	}
}

func TestFileMemorySnapshotEmpty(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{
		Enabled:              true,
		UserProfileEnabled:   true,
		CharLimit:            200,
		UserProfileCharLimit: 100,
		File:                 filepath.Join(dir, "memory.md"),
		UserProfileFile:      filepath.Join(dir, "user.md"),
	}
	fm := NewFileMemory(cfg)

	snap := fm.Snapshot()
	if snap != "" {
		t.Errorf("expected empty snapshot for no files, got %q", snap)
	}
}

func TestFileMemorySnapshotDisabledStore(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{
		Enabled:              true,
		UserProfileEnabled:   false,
		CharLimit:            200,
		UserProfileCharLimit: 100,
		File:                 filepath.Join(dir, "memory.md"),
		UserProfileFile:      filepath.Join(dir, "user.md"),
	}
	fm := NewFileMemory(cfg)
	fm.Add(targetMemory, "Some fact")
	os.WriteFile(filepath.Join(dir, "user.md"), []byte("Hidden fact\n"), 0644)

	snap := fm.Snapshot()

	if !strings.Contains(snap, "MEMORY") {
		t.Error("expected MEMORY section")
	}
	if strings.Contains(snap, "USER PROFILE") {
		t.Error("did not expect USER PROFILE section when disabled")
	}
	if strings.Contains(snap, "Hidden fact") {
		t.Error("disabled store content leaked into snapshot")
	}
}

func TestFileMemoryAddDisabled(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{
		Enabled:              false,
		UserProfileEnabled:   true,
		CharLimit:            200,
		UserProfileCharLimit: 100,
		File:                 filepath.Join(dir, "memory.md"),
		UserProfileFile:      filepath.Join(dir, "user.md"),
	}
	fm := NewFileMemory(cfg)

	_, err := fm.Add(targetMemory, "test")
	if err == nil {
		t.Fatal("expected error adding to disabled store")
	}
	if !strings.Contains(err.Error(), "disabled") {
		t.Errorf("expected 'disabled' error, got: %v", err)
	}
}

func TestFileMemoryConcurrentWrite(t *testing.T) {
	fm := newTestMemory(t)

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			fm.Add(targetMemory, string(rune('a'+n)))
		}(i)
	}
	wg.Wait()

	entries, _ := fm.List(targetMemory)
	if len(entries) != 10 {
		t.Errorf("expected 10 entries, got %d", len(entries))
	}
}

func TestMemoryToolAdd(t *testing.T) {
	fm := newTestMemory(t)
	tp := &memoryToolProvider{mem: fm}

	result, _ := tp.Tools()["memory.add"].Run(context.Background(), map[string]any{
		"target":  "memory",
		"content": "Test via tool",
	})

	var res memoryResult
	if err := json.Unmarshal([]byte(result), &res); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !res.Success {
		t.Fatalf("tool add failed: %s", res.Error)
	}
	if !strings.Contains(res.Usage, "chars") {
		t.Errorf("expected usage in result, got %q", res.Usage)
	}

	entries, _ := fm.List(targetMemory)
	if len(entries) != 1 || entries[0] != "Test via tool" {
		t.Errorf("unexpected entries: %v", entries)
	}
}

func TestMemoryToolRemove(t *testing.T) {
	fm := newTestMemory(t)
	fm.Add(targetMemory, "Remove me")
	fm.Add(targetMemory, "Keep me")
	tp := &memoryToolProvider{mem: fm}

	result, _ := tp.Tools()["memory.remove"].Run(context.Background(), map[string]any{
		"target":   "memory",
		"old_text": "Remove",
	})

	var res memoryResult
	if err := json.Unmarshal([]byte(result), &res); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !res.Success {
		t.Fatalf("tool remove failed: %s", res.Error)
	}

	entries, _ := fm.List(targetMemory)
	if len(entries) != 1 || entries[0] != "Keep me" {
		t.Errorf("unexpected entries: %v", entries)
	}
}

func TestMemoryToolReplace(t *testing.T) {
	fm := newTestMemory(t)
	fm.Add(targetMemory, "Old value")
	tp := &memoryToolProvider{mem: fm}

	result, _ := tp.Tools()["memory.replace"].Run(context.Background(), map[string]any{
		"target":   "memory",
		"old_text": "Old",
		"content":  "New value",
	})

	var res memoryResult
	if err := json.Unmarshal([]byte(result), &res); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !res.Success {
		t.Fatalf("tool replace failed: %s", res.Error)
	}

	entries, _ := fm.List(targetMemory)
	if len(entries) != 1 || entries[0] != "New value" {
		t.Errorf("unexpected entries: %v", entries)
	}
}

func TestMemoryToolBatch(t *testing.T) {
	fm := newTestMemory(t)
	tp := &memoryToolProvider{mem: fm}

	result, _ := tp.Tools()["memory.batch"].Run(context.Background(), map[string]any{
		"operations": []any{
			map[string]any{"action": "add", "target": "memory", "content": "First"},
			map[string]any{"action": "add", "target": "memory", "content": "Second"},
			map[string]any{"action": "remove", "target": "memory", "old_text": "First"},
		},
	})

	var res memoryResult
	if err := json.Unmarshal([]byte(result), &res); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !res.Success {
		t.Fatalf("batch failed: %s", res.Error)
	}

	entries, _ := fm.List(targetMemory)
	if len(entries) != 1 || entries[0] != "Second" {
		t.Errorf("unexpected entries: %v", entries)
	}
}

func TestMemoryToolMissingTarget(t *testing.T) {
	fm := newTestMemory(t)
	tp := &memoryToolProvider{mem: fm}

	result, _ := tp.Tools()["memory.add"].Run(context.Background(), map[string]any{
		"content": "orphan",
	})

	var res memoryResult
	if err := json.Unmarshal([]byte(result), &res); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if res.Success {
		t.Error("expected failure with missing target")
	}
}

// TestDottedWirePin pins the registry shape: exactly the four dotted memory tools.
func TestDottedWirePin(t *testing.T) {
	tp := &memoryToolProvider{mem: newTestMemory(t)}
	tools := tp.Tools()
	want := []string{"memory.add", "memory.replace", "memory.remove", "memory.batch"}
	if len(tools) != len(want) {
		t.Fatalf("provider ships %d tools, want %v: %v", len(tools), want, tools)
	}
	for _, name := range want {
		tl, ok := tools[name]
		if !ok {
			t.Fatalf("%s missing from the provider map", name)
		}
		if len(tl.Actions) != 0 {
			t.Fatalf("%s carries Actions %v - the verb is the name, no action protocol", name, tl.Actions)
		}
		props := tl.Parameters["properties"].(map[string]any)
		if _, has := props["action"]; has {
			t.Fatalf("%s schema carries an action property - the verb IS the name", name)
		}
	}
	if _, has := tools["memory"]; has {
		t.Fatal("the flat `memory` tool must be gone (registry unification phase 2)")
	}
	// each verb's required list is exactly its own
	req := func(name string) []string {
		r, _ := tools[name].Parameters["required"].([]string)
		return r
	}
	if !reflect.DeepEqual(req("memory.add"), []string{"target", "content"}) {
		t.Fatalf("memory.add required = %v, want [target content]", req("memory.add"))
	}
	if !reflect.DeepEqual(req("memory.replace"), []string{"target", "content", "old_text"}) {
		t.Fatalf("memory.replace required = %v, want [target content old_text]", req("memory.replace"))
	}
	if !reflect.DeepEqual(req("memory.remove"), []string{"target", "old_text"}) {
		t.Fatalf("memory.remove required = %v, want [target old_text]", req("memory.remove"))
	}
	if !reflect.DeepEqual(req("memory.batch"), []string{"operations"}) {
		t.Fatalf("memory.batch required = %v, want [operations]", req("memory.batch"))
	}
}

func TestPluginImplementsInterface(t *testing.T) {
	var _ agent.Plugin = (*Plugin)(nil)
}

func TestPluginMetadata(t *testing.T) {
	p := NewPlugin()
	if p.Name() != "memory" {
		t.Errorf("Name() = %q, want %q", p.Name(), "memory")
	}
	provides := p.Provides()
	if len(provides) != 3 {
		t.Fatalf("Provides() = %v, want 3 items", provides)
	}
	if provides[0] != "memory" || provides[1] != "tools" || provides[2] != "prompt_sections" {
		t.Errorf("Provides() = %v, want [memory tools prompt_sections]", provides)
	}
	if len(p.Requires()) != 0 {
		t.Errorf("Requires() = %v, want empty", p.Requires())
	}
}

func TestErrResultAddEmptyContent(t *testing.T) {
	fm := newTestMemory(t)
	fm.Add(targetMemory, "Existing fact") // seed so CurrentEntries is populated
	tp := &memoryToolProvider{mem: fm}

	result := tp.runSingle("add", targetMemory, "", "")
	var res memoryResult
	if err := json.Unmarshal([]byte(result), &res); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if res.Success {
		t.Error("expected Success=false for empty content add")
	}
	if res.Error == "" {
		t.Error("expected non-empty Error")
	}
	if len(res.CurrentEntries) == 0 {
		t.Error("expected CurrentEntries populated on error")
	}
}

func TestErrResultReplaceNotFound(t *testing.T) {
	fm := newTestMemory(t)
	fm.Add(targetMemory, "Keep this")
	tp := &memoryToolProvider{mem: fm}

	result := tp.runSingle("replace", targetMemory, "does not exist", "new content")
	var res memoryResult
	if err := json.Unmarshal([]byte(result), &res); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if res.Success {
		t.Error("expected Success=false for replace with non-existent old_text")
	}
	if res.Error == "" {
		t.Error("expected non-empty Error")
	}
	if len(res.CurrentEntries) == 0 {
		t.Error("expected CurrentEntries populated on error")
	}
}

func TestErrResultRemoveEmptyOldText(t *testing.T) {
	fm := newTestMemory(t)
	fm.Add(targetMemory, "Keep this")
	tp := &memoryToolProvider{mem: fm}

	result := tp.runSingle("remove", targetMemory, "", "")
	var res memoryResult
	if err := json.Unmarshal([]byte(result), &res); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if res.Success {
		t.Error("expected Success=false for remove with empty old_text")
	}
	if res.Error == "" {
		t.Error("expected non-empty Error")
	}
	if len(res.CurrentEntries) == 0 {
		t.Error("expected CurrentEntries populated on error")
	}
}

func TestExecOpUnknownAction(t *testing.T) {
	fm := newTestMemory(t)
	tp := &memoryToolProvider{mem: fm}

	_, err := tp.execOp(memoryOp{Action: "frobnicate", Target: targetMemory})
	if err == nil {
		t.Fatal("expected error for unknown action")
	}
	if !strings.Contains(err.Error(), "unknown action") {
		t.Errorf("expected error containing 'unknown action', got: %v", err)
	}
}

func TestRunSingleUnknownAction(t *testing.T) {
	fm := newTestMemory(t)
	tp := &memoryToolProvider{mem: fm}

	result := tp.runSingle("frobnicate", targetMemory, "content", "")
	var res memoryResult
	if err := json.Unmarshal([]byte(result), &res); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if res.Success {
		t.Error("expected Success=false for unknown action")
	}
	if !strings.Contains(res.Error, "unknown action") {
		t.Errorf("expected Error containing 'unknown action', got: %q", res.Error)
	}
}

func TestRunBatchError(t *testing.T) {
	fm := newTestMemory(t)
	fm.Add(targetMemory, "Existing entry")
	tp := &memoryToolProvider{mem: fm}

	result := tp.runBatch([]memoryOp{
		{Action: "add", Target: targetMemory, Content: "Batch entry"},
		{Action: "replace", Target: targetMemory, OldText: "nonexistent", Content: "fail"},
	})

	var res memoryResult
	if err := json.Unmarshal([]byte(result), &res); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if res.Success {
		t.Error("expected Success=false for batch with failing operation")
	}
	if res.Error == "" {
		t.Error("expected non-empty Error for failed batch")
	}
}

func TestPluginMount(t *testing.T) {
	dir := t.TempDir()
	cfg := Default()
	cfg.File = filepath.Join(dir, "memory.md")
	cfg.UserProfileFile = filepath.Join(dir, "user.md")

	p := NewPlugin()
	ctx := &core.Context{Configs: map[string]any{"memory": cfg}}
	if _, err := agent.MountAllAPI([]agent.Plugin{p}, ctx, nil, nil); err != nil {
		t.Fatalf("api mount: %v", err)
	}
	if ctx.Services().Resolve("memory") == nil {
		t.Fatal("the memory offer is nil after Mount")
	}

	tps := ctx.ToolProviders
	if len(tps) != 1 {
		t.Fatalf("expected 1 tool provider, got %d", len(tps))
	}
	tools := tps[0].Tools()
	for _, name := range []string{"memory.add", "memory.replace", "memory.remove", "memory.batch"} {
		if _, ok := tools[name]; !ok {
			t.Fatalf("%s not registered", name)
		}
	}
	if _, ok := tools["memory"]; ok {
		t.Fatal("the flat `memory` tool must be gone after the split")
	}
}

// TestPromptSections verifies FileMemory contributes memory and the user profile as TWO
// parts: separate blocks in the received view, one unbroken body in the prompt.
func TestPromptSections(t *testing.T) {
	fm := newTestMemory(t)
	fm.Add(targetMemory, "Test fact one")

	secs := fm.PromptSections(core.PromptBuildOptions{})
	if len(secs) != 1 {
		t.Fatalf("expected 1 section with no user profile, got %d", len(secs))
	}
	if secs[0].Title != "" {
		t.Errorf("Title = %q, want empty (untitled block)", secs[0].Title)
	}
	if secs[0].Name != "memory" {
		t.Errorf("Name = %q, want memory", secs[0].Name)
	}
	if secs[0].Order != promptSectionOrder {
		t.Errorf("Order = %d, want %d", secs[0].Order, promptSectionOrder)
	}
	if secs[0].Body != fm.Snapshot() {
		t.Error("the memory-only section body does not match Snapshot()")
	}

	// Both stores: two parts on their own seats, and the pair renders to exactly the
	// single snapshot the split replaced - the model reads the same bytes.
	fm.Add(targetUser, "Test user fact")
	both := fm.PromptSections(core.PromptBuildOptions{})
	if len(both) != 2 {
		t.Fatalf("expected 2 sections with both stores, got %d", len(both))
	}
	if both[0].Name != "memory" || both[0].Order != core.PartMemory {
		t.Errorf("first part = %q at %d, want memory at %d", both[0].Name, both[0].Order, core.PartMemory)
	}
	if both[1].Name != "user profile" || both[1].Order != core.PartUserProfile {
		t.Errorf("second part = %q at %d, want the user profile at %d", both[1].Name, both[1].Order, core.PartUserProfile)
	}
	rendered := "\n" + both[0].Body + "\n" + "\n" + both[1].Body + "\n"
	if want := "\n" + fm.Snapshot() + "\n"; rendered != want {
		t.Errorf("the two parts do not join to the old snapshot:\n got %q\nwant %q", rendered, want)
	}

	empty := NewFileMemory(Config{
		Enabled:              true,
		UserProfileEnabled:   true,
		CharLimit:            200,
		UserProfileCharLimit: 100,
		File:                 filepath.Join(t.TempDir(), "memory.md"),
		UserProfileFile:      filepath.Join(t.TempDir(), "user.md"),
	})
	if got := empty.PromptSections(core.PromptBuildOptions{}); got != nil {
		t.Errorf("expected nil sections for empty stores, got %v", got)
	}
}

// TestFileMemoryImplementsPromptSectioner verifies the seam contract.
func TestFileMemoryImplementsPromptSectioner(t *testing.T) {
	var _ core.PromptSectioner = (*FileMemory)(nil)
}

// TestFileMemoryEntrySepRoundTrip pins the delimiter contract: an entry CONTAINING a §
// must survive a save/load round-trip as one entry.
func TestFileMemoryEntrySepRoundTrip(t *testing.T) {
	fm := newTestMemory(t)

	plain := "Budget runs out in March."
	spicy := "Budget § 500 - the section sign stays inside the entry."
	if _, err := fm.Add(targetMemory, plain); err != nil {
		t.Fatalf("Add plain: %v", err)
	}
	if _, err := fm.Add(targetMemory, spicy); err != nil {
		t.Fatalf("Add spicy: %v", err)
	}

	entries, err := fm.List(targetMemory)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("entries = %d (%q), want 2", len(entries), entries)
	}
	if entries[1] != spicy {
		t.Fatalf("entry 1 = %q, want the § entry intact", entries[1])
	}
}

// TestPromptSectionsCutAndReadMainLive pins the two prompt sections on the one persona
// reader: an over-limit file is cut at the store's limit (with one line naming it), and a
// folder agent with no own file reads main's file at each build.
func TestPromptSectionsCutAndReadMainLive(t *testing.T) {
	home := t.TempDir()
	var mu sync.Mutex
	var lines []string
	agent.SetPersonaCutLog(func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		lines = append(lines, fmt.Sprintf(format, args...))
	})
	t.Cleanup(func() { agent.SetPersonaCutLog(nil) })
	cut := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), lines...)
	}

	if err := os.MkdirAll(filepath.Join(home, "agents", "scout"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	cfg := Config{
		Enabled: true, UserProfileEnabled: true,
		CharLimit: 60, UserProfileCharLimit: 20,
		File: "memory.md", UserProfileFile: "user.md",
		Home: home, AgentName: "scout",
	}
	fm := NewFileMemory(cfg)

	// No file anywhere: no section at all.
	if got := fm.PromptSections(core.PromptBuildOptions{}); len(got) != 0 {
		t.Fatalf("no file anywhere gave %d sections, want none", len(got))
	}

	// main's file over the limit: the agent reads it live, cut at its own store limit, and
	// the cut names the file main owns.
	writeFile(filepath.Join(home, "memory.md"), strings.Repeat("m", 100))
	secs := fm.PromptSections(core.PromptBuildOptions{})
	if len(secs) != 1 || secs[0].Name != "memory" {
		t.Fatalf("memory sections = %v, want the one memory block", secs)
	}
	if !strings.Contains(secs[0].Body, "60/60 chars") {
		t.Errorf("the memory body does not quote the cut at 60 chars: %.160q", secs[0].Body)
	}
	if got := cut(); len(got) != 1 || !strings.Contains(got[0], filepath.Join(home, "memory.md")) {
		t.Errorf("cut lines = %v, want one naming main's memory.md", got)
	}

	// The agent's own empty file is its own: no memory section, and no fallback to main.
	writeFile(filepath.Join(home, "agents", "scout", "memory.md"), "\n")
	if got := fm.PromptSections(core.PromptBuildOptions{}); len(got) != 0 {
		t.Errorf("an agent's empty own file gave %d sections: %v", len(got), got)
	}

	// The user profile follows the same path: main's file, read live.
	writeFile(filepath.Join(home, "user.md"), "who the user is\n")
	secs = fm.PromptSections(core.PromptBuildOptions{})
	if len(secs) != 1 || secs[0].Name != "user profile" {
		t.Fatalf("user sections = %v, want the one user profile block", secs)
	}
	if !strings.Contains(secs[0].Body, "who the user is") {
		t.Errorf("the user profile body lost main's text: %.160q", secs[0].Body)
	}
}

// TestMemoryWriteFromAFolderAgentLandsInItsOwnFile: a folder agent's instance is given the
// memory files of its own home, so its write lands in its own memory.md. Main's memory.md is
// the file every inheriting folder agent reads, so a write must never change it.
func TestMemoryWriteFromAFolderAgentLandsInItsOwnFile(t *testing.T) {
	home := t.TempDir()
	mainFile := filepath.Join(home, "memory.md")
	ownDir := filepath.Join(home, "agents", "scout")
	ownFile := filepath.Join(ownDir, "memory.md")
	mainText := "main's note\n"
	if err := os.MkdirAll(ownDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mainFile, []byte(mainText), 0o644); err != nil {
		t.Fatal(err)
	}

	// The folder agent's instance: its own files, as its server start sets them.
	cfg := Config{
		Enabled:         true,
		CharLimit:       200,
		File:            ownFile,
		UserProfileFile: filepath.Join(ownDir, "user.md"),
		Home:            home,
		AgentName:       "scout",
	}
	fm := NewFileMemory(cfg)
	if _, err := fm.Add(targetMemory, "scout's own note"); err != nil {
		t.Fatalf("add: %v", err)
	}

	own, err := os.ReadFile(ownFile)
	if err != nil {
		t.Fatalf("the write did not create the agent's own file: %v", err)
	}
	if !strings.Contains(string(own), "scout's own note") {
		t.Errorf("the agent's own file = %q, want it to hold the note", own)
	}
	main, err := os.ReadFile(mainFile)
	if err != nil {
		t.Fatalf("main's file: %v", err)
	}
	if string(main) != mainText {
		t.Errorf("main's file = %q, want it unchanged as %q", main, mainText)
	}

	// The write is what the agent's own prompt reads back: its own note, not main's.
	secs := fm.PromptSections(core.PromptBuildOptions{})
	if len(secs) != 1 || secs[0].Name != "memory" {
		t.Fatalf("memory sections = %v, want the one memory block", secs)
	}
	if !strings.Contains(secs[0].Body, "scout's own note") {
		t.Errorf("the agent's prompt does not read its own note: %.160q", secs[0].Body)
	}
	if strings.Contains(secs[0].Body, "main's note") {
		t.Errorf("the agent's prompt reads main's note after its own write: %.160q", secs[0].Body)
	}
}
