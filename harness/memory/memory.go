// Package memory provides the persistent memory seam (core.MemoryProvider).
package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// entrySep is the delimiter between entries in the memory files.
const entrySep = "§"

const (
	targetMemory = "memory"
	targetUser   = "user"
)

// FileMemory implements core.MemoryProvider using two markdown files.
// It is safe for concurrent use.
type FileMemory struct {
	mu sync.Mutex

	memoryFile    string
	userFile      string
	memoryLimit   int
	userLimit     int
	memoryEnabled bool
	userEnabled   bool
	// home and agentName carry the prompt read's live inherit: the sections read a folder
	// agent's own file and, with none, main's file at each build.
	home      string
	agentName string
}

// NewFileMemory creates a FileMemory from config.
func NewFileMemory(cfg Config) *FileMemory {
	return &FileMemory{
		memoryFile:    cfg.File,
		userFile:      cfg.UserProfileFile,
		memoryLimit:   cfg.CharLimit,
		userLimit:     cfg.UserProfileCharLimit,
		memoryEnabled: cfg.Enabled,
		userEnabled:   cfg.UserProfileEnabled,
		home:          cfg.Home,
		agentName:     cfg.AgentName,
	}
}

// Snapshot returns the formatted prompt block for system prompt injection: the same two
// sections PromptSections renders, joined.
func (fm *FileMemory) Snapshot() string {
	var sections []string
	if mem := fm.formatSection("MEMORY", "your personal notes", fm.promptText(targetMemory), fm.memoryLimit, fm.memoryEnabled); mem != "" {
		sections = append(sections, mem)
	}
	if usr := fm.formatSection("USER PROFILE", "who the user is", fm.promptText(targetUser), fm.userLimit, fm.userEnabled); usr != "" {
		sections = append(sections, usr)
	}
	return strings.Join(sections, "\n\n")
}

// promptSectionOrder seats the memory store where the agent reads it (core's fixed list).
const promptSectionOrder = core.PartMemory

// PromptSections renders memory and the user profile as TWO parts: two blocks in the
// developer panel's received view, one unbroken body in the prompt. An untitled section
// renders as "\n" + body + "\n", so the pair joins to exactly the single snapshot the two
// used to share - the model reads the same bytes either way.
func (fm *FileMemory) PromptSections(opts core.PromptBuildOptions) []core.PromptSection {
	var out []core.PromptSection
	if mem := fm.formatSection("MEMORY", "your personal notes", fm.promptText(targetMemory), fm.memoryLimit, fm.memoryEnabled); mem != "" {
		out = append(out, core.PromptSection{Name: "memory", Body: mem, Order: core.PartMemory})
	}
	if usr := fm.formatSection("USER PROFILE", "who the user is", fm.promptText(targetUser), fm.userLimit, fm.userEnabled); usr != "" {
		out = append(out, core.PromptSection{Name: "user profile", Body: usr, Order: core.PartUserProfile})
	}
	return out
}

// promptText is the store's text as the prompt reads it: the agent's own file, else main's
// file live at the same read (PersonaText owns the inherit), trimmed and cut at the store's
// limit. The memory tool's own writes stay under the same limit, so a file reaches the cut
// only when it was edited by hand. A store with no home in its config is the memory tool's
// own read, unmounted from any agent home.
func (fm *FileMemory) promptText(target string) string {
	if fm.home == "" {
		return fm.load(target)
	}
	if text, exists := agent.PersonaText(fm.home, fm.agentName, fm.targetFile(target), fm.targetLimit(target)); exists {
		return text
	}
	// The reader reached no file at either home: a path the config names that lives
	// somewhere else is still the store's own file, read as the tool reads it.
	return fm.load(target)
}

// Add appends a new entry to the target store.
func (fm *FileMemory) Add(target, content string) (string, error) {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	if !fm.targetEnabled(target) {
		return "", fmt.Errorf("%s store is disabled", target)
	}
	if content == "" {
		return "", fmt.Errorf("content is required")
	}

	entries := fm.loadEntries(target)

	for _, e := range entries {
		if e == content {
			usage := fm.usage(target, entries)
			return fmt.Sprintf("no duplicate added (%s)", usage), nil
		}
	}

	limit := fm.targetLimit(target)
	entries = append(entries, content)
	total := fm.entriesChars(entries)
	if total > limit {
		usage := fm.usageStr(fm.entriesChars(entries[:len(entries)-1]), limit)
		return "", fmt.Errorf("%s at %s. Adding this entry (%d chars) would exceed the limit. Consolidate now: use 'replace' to merge overlapping entries into shorter ones or 'remove' stale or less important entries (see current_entries below), then retry this add.", fm.targetName(target), usage, len(content))
	}

	if err := fm.saveEntries(target, entries); err != nil {
		return "", err
	}
	return fm.usage(target, entries), nil
}

// Replace finds the entry matching oldText (unique substring) and replaces it.
func (fm *FileMemory) Replace(target, oldText, content string) (string, error) {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	if !fm.targetEnabled(target) {
		return "", fmt.Errorf("%s store is disabled", target)
	}
	if oldText == "" {
		return "", fmt.Errorf("old_text is required")
	}
	if content == "" {
		return "", fmt.Errorf("content is required")
	}

	entries := fm.loadEntries(target)
	idx, err := fm.findEntry(entries, oldText)
	if err != nil {
		return "", err
	}

	oldEntry := entries[idx]
	entries[idx] = content

	limit := fm.targetLimit(target)
	total := fm.entriesChars(entries)
	if total > limit {
		entries[idx] = oldEntry // revert
		usage := fm.usageStr(total-len(content)+len(oldEntry), limit)
		return "", fmt.Errorf("%s at %s. Replacing with this entry (%d chars) would exceed the limit. Shorten the new content or remove another entry first.", fm.targetName(target), usage, len(content))
	}

	if err := fm.saveEntries(target, entries); err != nil {
		return "", err
	}
	return fm.usage(target, entries), nil
}

// Remove finds the entry matching oldText (unique substring) and deletes it.
func (fm *FileMemory) Remove(target, oldText string) (string, error) {
	fm.mu.Lock()
	defer fm.mu.Unlock()

	if !fm.targetEnabled(target) {
		return "", fmt.Errorf("%s store is disabled", target)
	}
	if oldText == "" {
		return "", fmt.Errorf("old_text is required")
	}

	entries := fm.loadEntries(target)
	idx, err := fm.findEntry(entries, oldText)
	if err != nil {
		return "", err
	}

	entries = append(entries[:idx], entries[idx+1:]...)
	if err := fm.saveEntries(target, entries); err != nil {
		return "", err
	}
	return fm.usage(target, entries), nil
}

// snapshotFiles reads the current bytes of both store files and returns a restore.
func (fm *FileMemory) snapshotFiles() func() {
	type fileSnap struct {
		path string
		data []byte
	}
	var pre []fileSnap
	for _, t := range []string{targetMemory, targetUser} {
		path := fm.targetFile(t)
		if data, err := os.ReadFile(path); err == nil {
			pre = append(pre, fileSnap{path: path, data: data})
		}
	}
	return func() {
		for _, s := range pre {
			if err := os.WriteFile(s.path, s.data, 0644); err != nil {
				return // best effort; leave the first write visible
			}
		}
		for _, t := range []string{targetMemory, targetUser} {
			path := fm.targetFile(t)
			existed := false
			for _, s := range pre {
				if s.path == path {
					existed = true
					break
				}
			}
			if !existed {
				_ = os.Remove(path) // snapshot semantics
			}
		}
	}
}

// List returns all entries for the target.
func (fm *FileMemory) List(target string) ([]string, error) {
	fm.mu.Lock()
	defer fm.mu.Unlock()
	return fm.loadEntries(target), nil
}

func (fm *FileMemory) load(target string) string {
	path := fm.targetFile(target)
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// loadEntries reads the file and splits into §-delimited entries.
// The split matches the writer EXACTLY ("\\n§\\n"): a bare-§ split
// tore any entry containing a § into phantom entries on next load.
func (fm *FileMemory) loadEntries(target string) []string {
	raw := fm.load(target)
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, "\n"+entrySep+"\n")
	var entries []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			entries = append(entries, p)
		}
	}
	return entries
}

// saveEntries writes entries back to the file with § delimiters. Atomic (temp +
// rename): a crash mid-save must not truncate accumulated memory in place.
func (fm *FileMemory) saveEntries(target string, entries []string) error {
	path := fm.targetFile(target)
	content := strings.Join(entries, "\n"+entrySep+"\n")
	if content != "" {
		content += "\n"
	}
	return agent.WriteFileAtomic(path, []byte(content), 0o644)
}

// findEntry finds the index of the entry containing oldText as a substring.
func (fm *FileMemory) findEntry(entries []string, oldText string) (int, error) {
	idx := -1
	for i, e := range entries {
		if strings.Contains(e, oldText) {
			if idx != -1 {
				return -1, fmt.Errorf("old_text %q matches multiple entries — use a more specific substring", oldText)
			}
			idx = i
		}
	}
	if idx == -1 {
		return -1, fmt.Errorf("no entry matching %q", oldText)
	}
	return idx, nil
}

// entriesChars returns the total character count of all entries plus delimiters.
func (fm *FileMemory) entriesChars(entries []string) int {
	if len(entries) == 0 {
		return 0
	}
	total := 0
	for _, e := range entries {
		total += len(e)
	}
	total += (len(entries) - 1) * 3
	return total
}

func (fm *FileMemory) targetFile(target string) string {
	switch target {
	case targetMemory:
		return fm.memoryFile
	case targetUser:
		return fm.userFile
	}
	return fm.memoryFile
}

func (fm *FileMemory) targetLimit(target string) int {
	switch target {
	case targetMemory:
		return fm.memoryLimit
	case targetUser:
		return fm.userLimit
	}
	return fm.memoryLimit
}

func (fm *FileMemory) targetEnabled(target string) bool {
	switch target {
	case targetMemory:
		return fm.memoryEnabled
	case targetUser:
		return fm.userEnabled
	}
	return false
}

func (fm *FileMemory) targetName(target string) string {
	switch target {
	case targetMemory:
		return "Memory"
	case targetUser:
		return "User profile"
	}
	return "Memory"
}

func (fm *FileMemory) usage(target string, entries []string) string {
	return fm.usageStr(fm.entriesChars(entries), fm.targetLimit(target))
}

// usageStr formats a usage string like "1,474/2,200 chars".
func (fm *FileMemory) usageStr(used, limit int) string {
	return fmt.Sprintf("%s/%s chars", agent.FormatNumber(used), agent.FormatNumber(limit))
}

// formatSection renders a store's snapshot as a formatted prompt block.
func (fm *FileMemory) formatSection(title, subtitle, snapshot string, limit int, enabled bool) string {
	if !enabled || snapshot == "" {
		return ""
	}
	used := len(snapshot)
	pct := 0
	if limit > 0 {
		pct = used * 100 / limit
	}
	border := strings.Repeat("═", 48)
	header := fmt.Sprintf("%s (%s) [%d%% — %s/%s chars]", title, subtitle, pct, agent.FormatNumber(used), agent.FormatNumber(limit))
	return fmt.Sprintf("%s\n%s\n%s\n%s", border, header, border, snapshot)
}

type memoryToolProvider struct {
	mem *FileMemory
}

// memoryVerbs is the memory verb set: the batch contract's per-op action enum derives.
var memoryVerbs = []string{"add", "replace", "remove"}

// buildMemoryTools assembles the dotted memory wire: one tool per verb, each schema
// carrying ONLY its own args (required lists are exactly its own), plus memory.batch
// for the atomic operations array.
func (p *memoryToolProvider) buildMemoryTools() map[string]core.Tool {
	target := map[string]any{
		"type":        "string",
		"enum":        []string{"memory", "user"},
		"description": "Which store: 'memory' (agent notes) or 'user' (user profile).",
	}
	store := "Persistent memory that survives across sessions and is injected into the system prompt every session."
	// The routing law sits here because this is where the decision is made: what a run
	// learned about HOW to do a task belongs to the skill that guides it, so it loads only
	// when that task comes up; memory costs every session's context.
	const routing = "Procedures, pitfalls, and corrections learned during a task belong in a skill (skills.write / skills.update), not here; memory is the narrow exception for facts that apply to every session, whatever the task."
	return map[string]core.Tool{
		"memory.add": {
			Description: "Append a new entry to persistent memory. " + store + " " + routing + " Targets: 'memory' (agent notes) and 'user' (user profile).",
			Parameters: object(map[string]any{
				"target":  target,
				"content": prop("string", "The entry text."),
			}, "target", "content"),
			Run: p.verbRunner("add"),
		},
		"memory.replace": {
			Description: "Find the entry matching old_text (unique substring) and replace it with content. " + store + " " + routing,
			Parameters: object(map[string]any{
				"target":   target,
				"content":  prop("string", "The replacement entry text."),
				"old_text": prop("string", "Unique substring identifying the entry to replace."),
			}, "target", "content", "old_text"),
			Run: p.verbRunner("replace"),
		},
		"memory.remove": {
			Description: "Find the entry matching old_text (unique substring) and delete it. " + store + " " + routing,
			Parameters: object(map[string]any{
				"target":   target,
				"old_text": prop("string", "Unique substring identifying the entry to remove."),
			}, "target", "old_text"),
			Run: p.verbRunner("remove"),
		},
		"memory.batch": {
			Description: "Atomic multi-change: array of {action, target, content?, old_text?} operations against persistent memory. Char limit checked on final result only; any failure rolls the whole batch back. " + routing,
			Parameters: object(map[string]any{
				"operations": map[string]any{
					"type":        "array",
					"description": "Array of {action, target, content?, old_text?} operations, applied atomically - any failure rolls the whole batch back.",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"action":   map[string]any{"type": "string", "enum": memoryVerbs},
							"target":   map[string]any{"type": "string", "enum": []string{"memory", "user"}},
							"content":  map[string]any{"type": "string"},
							"old_text": map[string]any{"type": "string"},
						},
						"required": []string{"action", "target"},
					},
				},
			}, "operations"),
			Run: p.runBatchTool,
		},
	}
}

func prop(typ, desc string) map[string]any {
	return map[string]any{"type": typ, "description": desc}
}

// object assembles the tool's JSON object schema. required names the args THIS verb
// cannot run without - its own list, never another.
func object(props map[string]any, required ...string) map[string]any {
	schema := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

// Tools returns the dotted memory wire tools.
func (p *memoryToolProvider) Tools() map[string]core.Tool {
	return p.buildMemoryTools()
}

// memoryOp is one operation in a batch.
type memoryOp struct {
	Action  string `json:"action"`
	Target  string `json:"target"`
	Content string `json:"content"`
	OldText string `json:"old_text"`
}

// memoryResult is the JSON response from the memory tool.
type memoryResult struct {
	Success        bool     `json:"success"`
	Target         string   `json:"target,omitempty"`
	Usage          string   `json:"usage,omitempty"`
	Error          string   `json:"error,omitempty"`
	CurrentEntries []string `json:"current_entries,omitempty"`
}

// verbRunner binds one verb of the dotted surface. Results stay the tool's JSON
// contract (success/error shapes ride the payload, not Go errors).
func (p *memoryToolProvider) verbRunner(action string) func(context.Context, map[string]any) (string, error) {
	return func(ctx context.Context, args map[string]any) (string, error) {
		target, _ := args["target"].(string)
		if target == "" {
			return marshalResult(memoryResult{Success: false, Error: "target is required: 'memory' (agent notes) or 'user' (user profile)"}), nil
		}
		content, _ := args["content"].(string)
		oldText, _ := args["old_text"].(string)
		return p.runSingle(action, target, content, oldText), nil
	}
}

// runBatchTool is memory.batch's Run: parse the operations array (its own per-op action
// contract), then hand it to the atomic batch engine.
func (p *memoryToolProvider) runBatchTool(ctx context.Context, args map[string]any) (string, error) {
	ops, err := parseOperations(args["operations"])
	if err != nil {
		return marshalResult(memoryResult{Success: false, Error: err.Error()}), nil
	}
	return p.runBatch(ops), nil
}

func (p *memoryToolProvider) runSingle(action, target, content, oldText string) string {
	var usage string
	var err error
	switch action {
	case "add":
		usage, err = p.mem.Add(target, content)
	case "replace":
		usage, err = p.mem.Replace(target, oldText, content)
	case "remove":
		usage, err = p.mem.Remove(target, oldText)
	default:
		return marshalResult(memoryResult{Success: false, Error: "unknown action: " + action})
	}
	if err != nil {
		return p.errResult(target, err, usage)
	}
	return marshalResult(memoryResult{Success: true, Target: target, Usage: usage})
}

// errResult builds a failure result with current entries for context.
func (p *memoryToolProvider) errResult(target string, err error, usage string) string {
	entries, _ := p.mem.List(target)
	return marshalResult(memoryResult{
		Success:        false,
		Error:          err.Error(),
		CurrentEntries: entries,
		Usage:          usage,
	})
}

func (p *memoryToolProvider) execOp(op memoryOp) (string, error) {
	switch op.Action {
	case "add":
		return p.mem.Add(op.Target, op.Content)
	case "replace":
		return p.mem.Replace(op.Target, op.OldText, op.Content)
	case "remove":
		return p.mem.Remove(op.Target, op.OldText)
	}
	return "", fmt.Errorf("unknown action: %s", op.Action)
}

// runBatch executes a batch of operations atomically.
func (p *memoryToolProvider) runBatch(ops []memoryOp) string {
	restore := p.mem.snapshotFiles()
	var lastUsage string
	var lastTarget string
	for _, op := range ops {
		usage, err := p.execOp(op)
		if err != nil {
			restore()
			entries, _ := p.mem.List(op.Target)
			return marshalResult(memoryResult{
				Success:        false,
				Error:          fmt.Sprintf("batch failed at %s: %s (rolled back)", op.Action, err.Error()),
				CurrentEntries: entries,
				Usage:          usage,
			})
		}
		lastUsage = usage
		lastTarget = op.Target
	}
	return marshalResult(memoryResult{Success: true, Target: lastTarget, Usage: lastUsage})
}

func parseOperations(raw any) ([]memoryOp, error) {
	data, err := json.Marshal(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid operations: %v", err)
	}
	var ops []memoryOp
	if err := json.Unmarshal(data, &ops); err != nil {
		return nil, fmt.Errorf("invalid operations: %v", err)
	}
	if len(ops) == 0 {
		return nil, fmt.Errorf("operations array is empty")
	}
	return ops, nil
}

func marshalResult(r memoryResult) string {
	b, _ := json.Marshal(r)
	return string(b)
}
