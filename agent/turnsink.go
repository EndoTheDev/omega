package agent

import (
	"context"

	"github.com/EndoTheDev/omega/core"
)

// TurnSink is the completed-turn persistence seam. Channels fetch and render from the
// store; they never append turn content. A nil sink (title runs, one-shot CLI, tests)
// means the run persists nothing.
type TurnSink interface {
	// AppendTurnMessage persists one finished message in run order.
	AppendTurnMessage(ctx context.Context, msg core.Message) error
}

// WithTurnSink returns a child context carrying the run's TurnSink.
// Callers wrap their own run context, so parallel runs never share one. A sink that can
// record a compact also installs the run's compact recorder: a run that compacts must leave
// the block where the next run reads it, or the context is compacted again from scratch.
func WithTurnSink(ctx context.Context, sink TurnSink) context.Context {
	if sink == nil {
		return ctx
	}
	ctx = context.WithValue(ctx, turnSinkKey{}, sink)
	if rec := compactRecorderFor(sink); rec != nil {
		ctx = WithCompactRecorder(ctx, rec)
	}
	return ctx
}

// TurnSinkWrapper is a sink that forwards to another one (a wake note). The compact
// recorder is decided by the sink that actually persists, never by the wrapper.
type TurnSinkWrapper interface {
	InnerTurnSink() TurnSink
}

// compactRecorderFor resolves the recorder behind a sink, unwrapping a wrapper.
func compactRecorderFor(sink TurnSink) CompactRecorder {
	switch st := sink.(type) {
	case CompactRecorder:
		return st
	case *storeTurnSink:
		return &storeCompactRecorder{store: st.store, sessionID: st.sessionID}
	case TurnSinkWrapper:
		return compactRecorderFor(st.InnerTurnSink())
	}
	return nil
}

// RunTurnSink returns the run's TurnSink, or nil when the run has no persistence seam.
func RunTurnSink(ctx context.Context) TurnSink {
	sink, _ := ctx.Value(turnSinkKey{}).(TurnSink)
	return sink
}

// WithPersistInput tags the run context with the messages the caller is adding.
// The loop persists them through the TurnSink before the first turn; the already
// persisted history in Messages is never rewritten.
func WithPersistInput(ctx context.Context, messages []core.Message) context.Context {
	if len(messages) == 0 {
		return ctx
	}
	return context.WithValue(ctx, persistInputKey{}, append([]core.Message(nil), messages...))
}

// PersistInput returns the run's new input messages, or nil.
func PersistInput(ctx context.Context) []core.Message {
	msgs, _ := ctx.Value(persistInputKey{}).([]core.Message)
	return msgs
}

type turnSinkKey struct{}

type persistInputKey struct{}

// NewStoreTurnSink adapts a StoreProvider as a run's TurnSink. Head pinning lives here:
// when headParentID is set - fork of a user turn, /retry - the run's FIRST
// conversation-carrying assistant is parented to it explicitly, because the store's
// derived leaf still points at the PREVIOUS run and the sibling-variant hop is caller
// knowledge. An all-empty assistant (blank stream before an error end) writes nothing -
// the message the provider never produced has no transcript row.
func NewStoreTurnSink(store StoreProvider, sessionID, headParentID string) TurnSink {
	if store == nil || sessionID == "" {
		return nil
	}
	return &storeTurnSink{store: store, sessionID: sessionID, headParentID: headParentID}
}

type storeTurnSink struct {
	store        StoreProvider
	sessionID    string
	headParentID string
	headPinned   bool
}

// IsEmptyAssistant reports whether a completion carries nothing.
func IsEmptyAssistant(a core.Assistant) bool {
	return a.Content == "" &&
		(a.Thinking == nil || *a.Thinking == "") &&
		len(a.ToolCalls) == 0
}

func (s *storeTurnSink) AppendTurnMessage(ctx context.Context, msg core.Message) error {
	a, isAssistant := msg.(core.Assistant)
	if isAssistant && IsEmptyAssistant(a) {
		return nil
	}
	if isAssistant && !s.headPinned {
		if s.headParentID != "" {
			msg = core.WithParentID(msg, s.headParentID)
		}
		s.headPinned = true
	}
	return s.store.AppendMessage(ctx, s.sessionID, msg)
}

// IsBusySaveError hands the busy question to the store the sink writes through.
func (s *storeTurnSink) IsBusySaveError(err error) bool {
	c, ok := s.store.(StoreSaveClassifier)
	return ok && c.IsBusySaveError(err)
}
