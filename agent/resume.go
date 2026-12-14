package agent

// The resume lane: a run a restart interrupted is re-entered from the SAVED WIRE. The host
// loads the transcript, works out which tool calls of its last assistant message no result
// answered, and hands them here. The loop executes those calls before it re-sends the wire,
// exactly as it would have executed them in the live turn, so a call that already ran is
// never run twice and a question that waited is asked once, not again.

import (
	"context"

	"github.com/EndoTheDev/omega/core"
)

// ResumeCall is one unanswered call of the saved wire. Result non-nil is a decision the host
// already owns (a call whose result was lost): the loop lands it without running anything.
// Result nil means the call never ran past the human, so the loop executes it under the
// ordinary gate, and a question capsule joins the card the human already saw.
type ResumeCall struct {
	ToolCall core.ToolCall
	Result   *core.ToolResult
}

type resumeCallsKey struct{}

// WithResumeCalls returns a child context carrying the run's resume batch.
func WithResumeCalls(ctx context.Context, calls []ResumeCall) context.Context {
	if len(calls) == 0 {
		return ctx
	}
	return context.WithValue(ctx, resumeCallsKey{}, calls)
}

// ResumeCallsFromContext returns the run's resume batch, or nil.
func ResumeCallsFromContext(ctx context.Context) []ResumeCall {
	calls, _ := ctx.Value(resumeCallsKey{}).([]ResumeCall)
	return calls
}
