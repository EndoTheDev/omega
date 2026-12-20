package agent

// The toolcalls surface: the navigation half of the yield harness. agent/yield.go is the
// durability half - the pending-calls table says WHAT is outstanding; this board says what
// is running NOW, what settled, and how to stop one. Calls are addressed by the ledger's
// own call ids; the board mints no second id space.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/EndoTheDev/omega/core"
)

const (
	// settledCacheLimit bounds the per-session settled cache: get/wait serve the last N
	// results, a settled call older than that reads as unknown (the store transcript owns
	// the durable record).
	settledCacheLimit = 32

	// DefaultWaitTimeout and MaxWaitTimeout bound toolcalls.wait.
	DefaultWaitTimeout = 30 * time.Second
	MaxWaitTimeout     = 10 * time.Minute
)

// BackgroundAckRow is the ONE model-facing row a background call carries until it
// settles: the dispatching turn's ack and every later turn's pending placeholder are
// this same text, so the shape never drifts. It carries the call id, the owning tool, the
// running state and the one guidance line (navigate with toolcalls, never re-run).
func BackgroundAckRow(callID, tool string) string {
	if tool == "" {
		tool = "the tool"
	}
	id := callID
	if id == "" {
		id = "(no id)"
	}
	return "[pending: " + tool + " call_id=" + id + " is running in the background. Do NOT re-run, re-dispatch, or work around it - the result arrives as a new message. Wait with toolcalls.wait, read it with toolcalls.get, list everything with toolcalls.list.]"
}

// TurnPreamble renders the turn's async-lane line. Empty when nothing runs: the preamble
// costs prompt tokens, so a quiet lane says nothing at all. The settled count is always
// rendered beside the running count - one fixed shape, never two.
func TurnPreamble(running, settled int) string {
	if running <= 0 {
		return ""
	}
	calls := "tool calls"
	if running == 1 {
		calls = "tool call"
	}
	return fmt.Sprintf("%d %s running, %d settled since last turn.", running, calls, settled)
}

// YieldBoard is the process-level navigation state over one pending-calls table: the live
// cancel handle per in-flight call, the bounded settled cache get/wait serve, the
// settled-since-last-turn counter the preamble reads, and the broadcast waiters block on.
// It is shared by every run that carries the same ledger, which is what makes a call
// dispatched by an earlier run addressable by the next one.
type YieldBoard struct {
	ledger YieldLedger

	mu        sync.Mutex
	settled   map[string][]core.YieldResult // session -> bounded settled results, oldest first
	cancels   map[string]func()             // "session\x00call" -> live cancellation handle
	cancelled map[string]bool               // "session\x00call" -> cancel requested, wake suppressed
	sinceTurn map[string]int                // session -> settled since the last preamble
	watch     chan struct{}                 // closed and replaced on every settle
}

// NewYieldBoard returns the navigation board over ledger. A nil ledger yields a board that
// still serves the settled cache and the cancel handles (the in-memory floor tests use).
func NewYieldBoard(ledger YieldLedger) *YieldBoard {
	return &YieldBoard{
		ledger:    ledger,
		settled:   map[string][]core.YieldResult{},
		cancels:   map[string]func(){},
		cancelled: map[string]bool{},
		sinceTurn: map[string]int{},
		watch:     make(chan struct{}),
	}
}

// RegisterCancel arms the cancellation handle for one in-flight call and returns its
// release. The release is idempotent; call ids are unique per call, so it never clobbers a
// newer call's handle.
func (b *YieldBoard) RegisterCancel(sessionID, callID string, cancel func()) func() {
	if b == nil || callID == "" || cancel == nil {
		return func() {}
	}
	key := ledgerKey(sessionID, callID)
	b.mu.Lock()
	b.cancels[key] = cancel
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		delete(b.cancels, key)
		b.mu.Unlock()
	}
}

// Settle records one settled call: the result lands in the recent cache (get/wait serve
// it), the settled-since-last-turn counter ticks, waiters wake, and the ledger row leaves.
// Reports whether the result should WAKE the home: a call cancelled through
// toolcalls.cancel settles silently - the turn that cancelled already has its answer.
func (b *YieldBoard) Settle(sessionID string, res core.YieldResult) (bool, error) {
	key := ledgerKey(sessionID, res.ToolCallID)
	b.mu.Lock()
	cancelled := b.cancelled[key]
	delete(b.cancelled, key)
	delete(b.cancels, key)
	b.recordLocked(sessionID, res)
	if !cancelled {
		b.sinceTurn[sessionID]++
	}
	b.closeWatchLocked()
	b.mu.Unlock()
	var err error
	if b.ledger != nil {
		err = b.ledger.Settle(sessionID, res.ToolCallID)
	}
	return !cancelled, err
}

// TakeSettledSince reports and clears the session's settled-since-last-turn count - the
// preamble's M. Consumed once per turn whether or not the line renders.
func (b *YieldBoard) TakeSettledSince(sessionID string) int {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	n := b.sinceTurn[sessionID]
	delete(b.sinceTurn, sessionID)
	return n
}

// CallRefusal is the structured refusal every refused navigation answers with: a stable
// code, the id, and the one line the model acts on. Never a silent drop.
type CallRefusal struct {
	Code    string `json:"error"`
	CallID  string `json:"call_id"`
	Tool    string `json:"tool,omitempty"`
	Message string `json:"message"`
}

func (r *CallRefusal) Error() string {
	out, err := json.Marshal(r)
	if err != nil {
		return r.Message
	}
	return string(out)
}

// Cancel stops one in-flight call by its ledger id and answers what happened: a running
// call reports its cancelled snapshot, an already-settled id reports the finished result
// (the same body toolcalls.get returns) with no error - a late cancel learns the outcome,
// it made no mistake. A call this process holds no live handle for (another process owns
// it, or it predates this boot) is still refused with a structured error.
func (b *YieldBoard) Cancel(sessionID, callID string) (CallSnapshot, error) {
	if callID == "" {
		return CallSnapshot{}, &CallRefusal{Code: "missing_id", Message: "cancel needs a call id; toolcalls.list names every running call"}
	}
	key := ledgerKey(sessionID, callID)
	b.mu.Lock()
	if res, ok := b.settledLocked(sessionID, callID); ok {
		b.mu.Unlock()
		return snapSettled(res), nil
	}
	var pendingTool string
	if b.ledger != nil {
		for _, pc := range b.ledger.Pending(sessionID) {
			if pc.CallID == callID {
				pendingTool = pc.ToolName
				break
			}
		}
	}
	cancel := b.cancels[key]
	if pendingTool == "" && cancel == nil {
		b.mu.Unlock()
		return CallSnapshot{}, &CallRefusal{Code: "unknown_call", CallID: callID, Message: "no running call with id " + callID + " in this session; toolcalls.list names every running call"}
	}
	if cancel == nil {
		b.mu.Unlock()
		return CallSnapshot{}, &CallRefusal{
			Code:    "no_handle",
			CallID:  callID,
			Tool:    pendingTool,
			Message: "call " + callID + " has no live handle in this process (another process owns it, or it predates this boot); it settles or times out on its own",
		}
	}
	b.cancelled[key] = true
	b.mu.Unlock()
	cancel()
	row, ok := b.Lookup(sessionID, callID)
	if !ok {
		row = CallSnapshot{CallID: callID, Tool: pendingTool}
	}
	row.State = "cancelled"
	return row, nil
}

// Snapshot is one call's model-facing state.
type CallSnapshot struct {
	CallID       string `json:"call_id"`
	Tool         string `json:"tool,omitempty"`
	State        string `json:"state"` // running, settled
	DispatchedAt string `json:"dispatched_at,omitempty"`
	Content      string `json:"content,omitempty"`
	IsError      bool   `json:"is_error,omitempty"`
	ElapsedMs    int64  `json:"elapsed_ms,omitempty"`
}

// Lookup returns one call's state: the settled result when the cache holds it, else the
// ledger row, else false.
func (b *YieldBoard) Lookup(sessionID, callID string) (CallSnapshot, bool) {
	if b == nil || callID == "" {
		return CallSnapshot{}, false
	}
	b.mu.Lock()
	if res, ok := b.settledLocked(sessionID, callID); ok {
		b.mu.Unlock()
		return snapSettled(res), true
	}
	b.mu.Unlock()
	if b.ledger == nil {
		return CallSnapshot{}, false
	}
	for _, pc := range b.ledger.Pending(sessionID) {
		if pc.CallID == callID {
			return CallSnapshot{CallID: pc.CallID, Tool: pc.ToolName, State: "running", DispatchedAt: pc.DispatchedAt}, true
		}
	}
	return CallSnapshot{}, false
}

// Running lists the session's still-running calls in dispatch order.
func (b *YieldBoard) Running(sessionID string) []CallSnapshot {
	if b == nil || b.ledger == nil {
		return nil
	}
	pending := b.ledger.Pending(sessionID)
	out := make([]CallSnapshot, 0, len(pending))
	for _, pc := range pending {
		out = append(out, CallSnapshot{CallID: pc.CallID, Tool: pc.ToolName, State: "running", DispatchedAt: pc.DispatchedAt})
	}
	return out
}

// Wait blocks until every named call is settled or the timeout lapses, then returns what
// settled plus what is still running and which ids were never known. An empty ids list
// waits on everything running when the wait begins.
func (b *YieldBoard) Wait(ctx context.Context, sessionID string, ids []string, timeout time.Duration) ([]core.YieldResult, []string, []string) {
	if b == nil {
		return nil, nil, ids
	}
	if timeout <= 0 {
		timeout = DefaultWaitTimeout
	}
	if timeout > MaxWaitTimeout {
		timeout = MaxWaitTimeout
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		b.mu.Lock()
		settled, running, unknown, watch := b.snapshotLocked(sessionID, ids)
		b.mu.Unlock()
		if len(running) == 0 {
			return settled, running, unknown
		}
		select {
		case <-ctx.Done():
			return settled, running, unknown
		case <-timer.C:
			return settled, running, unknown
		case <-watch:
		}
	}
}

// snapshotLocked classifies the asked ids under the board lock.
func (b *YieldBoard) snapshotLocked(sessionID string, ids []string) (settled []core.YieldResult, running, unknown []string, watch <-chan struct{}) {
	pending := map[string]bool{}
	if b.ledger != nil {
		for _, pc := range b.ledger.Pending(sessionID) {
			pending[pc.CallID] = true
		}
	}
	asked := ids
	if len(asked) == 0 {
		asked = make([]string, 0, len(pending))
		for id := range pending {
			asked = append(asked, id)
		}
		sort.Strings(asked)
	}
	for _, id := range asked {
		if res, ok := b.settledLocked(sessionID, id); ok {
			settled = append(settled, res)
			continue
		}
		if pending[id] {
			running = append(running, id)
			continue
		}
		unknown = append(unknown, id)
	}
	return settled, running, unknown, b.watch
}

func (b *YieldBoard) settledLocked(sessionID, callID string) (core.YieldResult, bool) {
	list := b.settled[sessionID]
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].ToolCallID == callID {
			return list[i], true
		}
	}
	return core.YieldResult{}, false
}

func (b *YieldBoard) recordLocked(sessionID string, res core.YieldResult) {
	list := append(b.settled[sessionID], res)
	if len(list) > settledCacheLimit {
		list = list[len(list)-settledCacheLimit:]
	}
	b.settled[sessionID] = list
}

func (b *YieldBoard) closeWatchLocked() {
	close(b.watch)
	b.watch = make(chan struct{})
}

func snapSettled(res core.YieldResult) CallSnapshot {
	row := CallSnapshot{CallID: res.ToolCallID, Tool: res.ToolName, State: "settled", Content: res.Content, IsError: res.IsError}
	if res.Timing != nil {
		row.ElapsedMs = res.Timing.ElapsedMs
	}
	return row
}

// BuiltinTool is one loop built-in as a surface reads it: the name the model calls and the
// description its schema carries.
type BuiltinTool struct {
	Name        string
	Description string
}

// builtinTools is the ONE built-in table. Tools materialises it into the executable set the
// loop ships, so a registry surface reading BuiltinTools can never name a built-in the model
// cannot call - and a description changes in exactly one place.
var builtinTools = []BuiltinTool{
	{Name: "toolcalls.list", Description: "List the tool calls still running in this session (background calls and calls that outlived their turn)."},
	{Name: "toolcalls.get", Description: "Read one tool call by its call id: the result when it settled, or its running state."},
	{Name: "toolcalls.wait", Description: "Wait for background tool calls to settle, returning what finished and what still runs. Blocks up to timeout_s (default 30, cap 600)."},
	{Name: "toolcalls.cancel", Description: "Cancel one running tool call by its call id. Cancelling a finished call returns its result."},
}

// BuiltinTools returns the built-in table, name-sorted, never nil. It is the read half of
// the one table: the executable half is Tools.
func BuiltinTools() []BuiltinTool {
	out := make([]BuiltinTool, len(builtinTools))
	copy(out, builtinTools)
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Tools returns the navigation verbs. They are the loop's own built-ins: the call ids, the
// session and the ledger all live here, and no capsule can see them.
func (b *YieldBoard) Tools() map[string]core.Tool {
	if b == nil {
		return nil
	}
	out := make(map[string]core.Tool, len(builtinTools))
	for _, spec := range builtinTools {
		params, run := b.builtinCall(spec.Name)
		if run == nil {
			continue
		}
		out[spec.Name] = core.Tool{
			Description: spec.Description,
			Parameters:  params,
			Run:         run,
			// list and get only read the ledger; wait blocks and cancel changes a call.
			ReadOnly: spec.Name == "toolcalls.list" || spec.Name == "toolcalls.get",
		}
	}
	return out
}

// builtinCall is the executable half of one table row: its parameter schema and its
// executor. A name the table does not carry answers nil, and Tools skips the row.
func (b *YieldBoard) builtinCall(name string) (map[string]any, func(context.Context, map[string]any) (string, error)) {
	switch name {
	case "toolcalls.list":
		return callObject(map[string]any{}), b.runList
	case "toolcalls.get":
		return callObject(map[string]any{"id": callProp("string", "Call id, as named by the ack or toolcalls.list.")}, "id"), b.runGet
	case "toolcalls.wait":
		return callObject(map[string]any{
			"ids":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Call ids to wait for; omit to wait on everything running."},
			"timeout_s": callProp("number", "Seconds to wait (default 30, cap 600)."),
		}), b.runWait
	case "toolcalls.cancel":
		return callObject(map[string]any{"id": callProp("string", "Call id of the running call to cancel.")}, "id"), b.runCancel
	}
	return nil, nil
}

// ToolInfos is the prompt inventory row for the domain.
func (b *YieldBoard) ToolInfos() []core.ToolInfo {
	tools := b.Tools()
	names := make([]string, 0, len(tools))
	for name := range tools {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]core.ToolInfo, 0, len(names))
	for _, name := range names {
		out = append(out, core.ToolInfo{Name: name, Description: tools[name].Description})
	}
	return out
}

func (b *YieldBoard) runList(ctx context.Context, _ map[string]any) (string, error) {
	sessionID, err := boardSession(ctx)
	if err != nil {
		return "", err
	}
	running := b.Running(sessionID)
	if running == nil {
		running = []CallSnapshot{}
	}
	return marshalRow(map[string]any{"running": running})
}

func (b *YieldBoard) runGet(ctx context.Context, args map[string]any) (string, error) {
	sessionID, err := boardSession(ctx)
	if err != nil {
		return "", err
	}
	id := stringArg(args, "id")
	if id == "" {
		return "", &CallRefusal{Code: "missing_id", Message: "get needs a call id; toolcalls.list names every running call"}
	}
	row, ok := b.Lookup(sessionID, id)
	if !ok {
		return "", &CallRefusal{Code: "unknown_call", CallID: id, Message: "no call with id " + id + " in this session; toolcalls.list names every running call"}
	}
	return marshalRow(row)
}

func (b *YieldBoard) runWait(ctx context.Context, args map[string]any) (string, error) {
	sessionID, err := boardSession(ctx)
	if err != nil {
		return "", err
	}
	ids := stringSliceArg(args, "ids")
	timeout := DefaultWaitTimeout
	if secs, ok := floatArg(args, "timeout_s"); ok && secs > 0 {
		timeout = time.Duration(secs * float64(time.Second))
	}
	settled, running, unknown := b.Wait(ctx, sessionID, ids, timeout)
	rows := make([]CallSnapshot, 0, len(settled))
	for _, res := range settled {
		rows = append(rows, snapSettled(res))
	}
	if running == nil {
		running = []string{}
	}
	if unknown == nil {
		unknown = []string{}
	}
	return marshalRow(map[string]any{"settled": rows, "running": running, "unknown": unknown})
}

func (b *YieldBoard) runCancel(ctx context.Context, args map[string]any) (string, error) {
	sessionID, err := boardSession(ctx)
	if err != nil {
		return "", err
	}
	row, err := b.Cancel(sessionID, stringArg(args, "id"))
	if err != nil {
		return "", err
	}
	return marshalRow(row)
}

func boardSession(ctx context.Context) (string, error) {
	sessionID := SessionIDFromContext(ctx)
	if sessionID == "" {
		return "", errors.New(`{"error":"no_session","message":"tool calls belong to a session; this run has none"}`)
	}
	return sessionID, nil
}

func marshalRow(v any) (string, error) {
	out, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func callProp(typ, desc string) map[string]any {
	return map[string]any{"type": typ, "description": desc}
}

func callObject(props map[string]any, required ...string) map[string]any {
	schema := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func stringArg(args map[string]any, key string) string {
	s, _ := args[key].(string)
	return strings.TrimSpace(s)
}

func stringSliceArg(args map[string]any, key string) []string {
	raw, ok := args[key].([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, strings.TrimSpace(s))
		}
	}
	return out
}

func floatArg(args map[string]any, key string) (float64, bool) {
	switch v := args[key].(type) {
	case float64:
		return v, true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	}
	return 0, false
}
