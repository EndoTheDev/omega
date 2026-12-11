package agent

import "context"

func SessionIDFromContext(ctx context.Context) string {
	id, _ := ctx.Value(sessionIDKey{}).(string)
	return id
}

// ChatFilesResolver is the store-offered shape behind a chat's own folder: the directory
// beside the chat's session file that holds its companion files. The interface belongs to
// this consumer; the store satisfies it structurally. An empty answer means the chat is
// not stored, so nothing may be written for it.
type ChatFilesResolver interface {
	ChatFilesDir(sessionID string) string
}

// WithChatFilesDir returns a child context carrying the folder that holds this chat's
// companion files (<omega home>/data/sessions/<chat id>). Empty = no stored chat.
func WithChatFilesDir(ctx context.Context, dir string) context.Context {
	if dir == "" {
		return ctx
	}
	return context.WithValue(ctx, chatFilesDirKey{}, dir)
}

// ChatFilesDirFromContext returns the run's chat folder, or "" when the chat has none.
func ChatFilesDirFromContext(ctx context.Context) string {
	dir, _ := ctx.Value(chatFilesDirKey{}).(string)
	return dir
}

// WithToolResultTokens returns a child context carrying the run's tool-result token limit.
// 0 = the limit is off (the loop keeps the older character truncation alone).
func WithToolResultTokens(ctx context.Context, limit int) context.Context {
	return context.WithValue(ctx, toolResultTokensKey{}, limit)
}

// ToolResultTokensFromContext returns the run's tool-result token limit, 0 when off.
func ToolResultTokensFromContext(ctx context.Context) int {
	limit, _ := ctx.Value(toolResultTokensKey{}).(int)
	return limit
}

// WithSessionID returns a child context carrying the session id for this run. Values are
// run-scoped: each RunWithProvider caller wraps its own context, so parallel runs never share.
func WithSessionID(ctx context.Context, sessionID string) context.Context {
	if sessionID == "" {
		return ctx
	}
	return context.WithValue(ctx, sessionIDKey{}, sessionID)
}

// WithDeniedTools names the tools the current run must not execute (ephemeral sessions: the
// memory tool never runs - nothing it writes would outlive the session's in-memory contract).
func WithDeniedTools(ctx context.Context, names ...string) context.Context {
	if len(names) == 0 {
		return ctx
	}
	// copy: callers may reuse the slice between runs
	return context.WithValue(ctx, deniedToolsKey{}, append([]string(nil), names...))
}

func DeniedTools(ctx context.Context) map[string]bool {
	names, _ := ctx.Value(deniedToolsKey{}).([]string)
	if len(names) == 0 {
		return nil
	}
	set := make(map[string]bool, len(names))
	for _, n := range names {
		set[n] = true
	}
	return set
}

// WithToolless marks the run as deliberately toolless: the fully merged registry (the
// caller's map plus every tool provider's contribution) is replaced with an empty map, so the
// model sees no schemas and no dispatch entry exists - a stray tool call is an error result,
// never an execution. Explicit beats a deny list: a new side-effectful module cannot
// resurrect an execution path for a toolless run by registering a fresh name.
func WithToolless(ctx context.Context) context.Context {
	return context.WithValue(ctx, toollessKey{}, true)
}

func Toolless(ctx context.Context) bool {
	v, _ := ctx.Value(toollessKey{}).(bool)
	return v
}

type deniedToolsKey struct{}

type toollessKey struct{}

type sessionIDKey struct{}

type chatFilesDirKey struct{}

type toolResultTokensKey struct{}
