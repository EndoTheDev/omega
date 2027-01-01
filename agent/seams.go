package agent

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/EndoTheDev/omega/core"
)

// The tool-side run seams. The loop stamps them on the per-call context before the tool
// runs, so a tool that outlives its turn can hand its result back to the chat that
// started it and can tell that the loop flipped it to a background dispatch.
type yieldWakeKey struct{}

// WithYieldWake stamps the run's wake injector on the tool context. A tool that starts
// work which outlives the call reads it and delivers its settled result through the same
// injector a settled background tool call uses.
func WithYieldWake(ctx context.Context, wake func(sessionID string, res core.YieldResult)) context.Context {
	if wake == nil {
		return ctx
	}
	return context.WithValue(ctx, yieldWakeKey{}, wake)
}

// YieldWakeFromContext returns the run's wake injector, or nil.
func YieldWakeFromContext(ctx context.Context) func(sessionID string, res core.YieldResult) {
	wake, _ := ctx.Value(yieldWakeKey{}).(func(sessionID string, res core.YieldResult))
	return wake
}

// ToolBackground is the one-way flip from an inline call to a background dispatch: the
// loop marks it when the call converts at the inline budget (or is dispatched at once), so
// the tool can shape its eventual result as a background result rather than an inline one.
type ToolBackground struct {
	on atomic.Bool
}

// Flip marks the call background. Safe to call more than once.
func (b *ToolBackground) Flip() {
	if b != nil {
		b.on.Store(true)
	}
}

// On reports whether the call was flipped to background.
func (b *ToolBackground) On() bool { return b != nil && b.on.Load() }

type toolBackgroundKey struct{}

// WithToolBackground installs the call's background flag on its context and returns the
// flag the loop flips on conversion.
func WithToolBackground(ctx context.Context) (context.Context, *ToolBackground) {
	bg := &ToolBackground{}
	return context.WithValue(ctx, toolBackgroundKey{}, bg), bg
}

// ToolIsBackground reports whether the running call outlived its inline window.
func ToolIsBackground(ctx context.Context) bool {
	bg, _ := ctx.Value(toolBackgroundKey{}).(*ToolBackground)
	return bg.On()
}

// The agent's need declarations. In Go the interface belongs to the CONSUMER: each
// describes what the loop machinery needs, never what a supplier is. Capsules satisfy them
// structurally and offer supply under the need keys through the universal registry; the
// consumer resolves at bind and asserts the shape there, so a wrong-shaped offer dies at
// boot naming the need, never as a silent nil mid-turn. Suppliers never import these names.

type LoopProvider interface {
	Run(ctx context.Context, opts LoopOptions) error
}

type LoopOptions struct {
	Provider      Provider
	Messages      []core.Message
	Tools         map[string]core.Tool
	ToolProviders []core.ToolProvider // additive tool sources (extensions)
	// DisabledTools is the config.yaml disabled.tools opt-out, filtered AFTER the merge: a
	// name no built-in occupies drops, a built-in keeps its seat (existence only).
	DisabledTools []string
	// GatedTools names the tools whose gate module is off right now: name -> module. Such a
	// tool is not in Tools; a call naming it answers the gate ("the <module> module is off:
	// <tool> is not offered") instead of the unknown-tool loop-back.
	GatedTools map[string]string
	// GateOff is the live "is this module off" read the loop consults on the FINISHED tool
	// set, after ToolProviders merge: a provider-landed tool carries GatedBy on itself, and
	// only here is the whole run set known. Nil = no gate predicate (the caller pre-cut).
	GateOff func(module string) bool
	// ToolDescriptions is the agent config's tool_descriptions map, applied to the merged set
	// before the manifest is computed; unmapped names keep their registered description.
	ToolDescriptions map[string]string
	// Mode is the run's agent mode (normal or one-tool). One-tool cuts the finished
	// tool set to the shell family after the deny and gate cuts.
	Mode string
	// ActingMode is the run's mode of acting (act, explain-only or dry-run). Empty
	// means act. Explain-only keeps only read-only tools on the wire and refuses a
	// call that changes anything; dry-run asks the gate to show the plan and waits
	// for the operator's one click before running it under the normal approval check.
	ActingMode string
	// Captioner is the run's image captioner (the vision_model knob). A blind main model
	// with an active captioner gets each view-staged image described instead of pixels;
	// nil or switched off leaves images untouched.
	Captioner          core.Captioner
	CompactionProvider CompactionProvider
	PromptBuilder      PromptBuilder
	ExtensionInfos     []core.ExtensionInfo
	MaxTurns           int
	MaxToolOutput      int
	CWD                string
	PromptCustom       string
	SoulText           string
	PromptAppend       []string
	PromptContext      string // trust-gated AGENTS.md project context
	AgentName          string // secondary agent home's folder name; empty = main
	Events             chan<- core.Event
	// UserInput is the user messages while running (nil for one-shot mode).
	UserInput <-chan string
	// Approvals is the smart-approval seam. Nil = no gate: tools execute unchanged.
	// Non-nil, the loop consults it before every tool run and turns a non-nil error into the
	// tool result (the command never executes).
	Approvals ApprovalProvider
	Logger    LoggerProvider

	// The yield harness. EITHER nil = the whole harness is off: every tool blocks to
	// completion inline - the documented degradation for hosts that cannot re-enter a run.
	YieldLedger YieldLedger
	// YieldBoard is the navigation half installed over YieldLedger (call handles, the
	// settled cache, the settled-since-last-turn count). Nil while a ledger is present
	// still flips, acks and wakes; only the toolcalls.* surface and the preamble's M
	// count go quiet.
	YieldBoard   *YieldBoard
	YieldWake    func(sessionID string, res core.YieldResult)
	YieldTimeout time.Duration
	// Stop is the run's user-stop latch, read off the run context by agent.Run. A dispatched
	// call drops the run context's cancellation (it outlives the turn by design) but NOT
	// this latch: a user stop cancels it with core.ErrUserStopped, so a settled result never
	// wakes a home the human just killed. Nil = a run no human can stop.
	Stop *core.RunStop

	// Steer drains the session's queued input at each turn boundary. Nil = no live-turn
	// input (one-shot hosts): the run never takes mid-turn messages.
	Steer SteerFeed

	// ResumeCalls is the saved wire's unanswered calls (agent.WithResumeCalls). The loop
	// executes them as its first turn, before any provider call, and an entry carrying a
	// Result lands that result instead of running the call - the run a restart interrupted.
	ResumeCalls []ResumeCall
}

// CompactionProvider compacts history when the budget is exceeded; nil means compaction is
// off.
type CompactionProvider interface {
	Compact(ctx context.Context, messages []core.Message) ([]core.Message, error)
}

type StoreProvider interface {
	Open(dsn string) error
	Close() error
	CreateSession(ctx context.Context, id, parentID, label string) error
	GetSession(ctx context.Context, id string) (core.Session, error)
	ListSessions(ctx context.Context) ([]core.Session, error)
	DeleteSession(ctx context.Context, id string) error
	UpdateSession(ctx context.Context, id, label string) error
	AppendMessage(ctx context.Context, sessionID string, msg core.Message) error
	GetMessages(ctx context.Context, sessionID string) ([]core.Message, error)

	GetMessagesWithTimes(ctx context.Context, sessionID string) ([]core.StoredMessage, error)

	GetActiveView(ctx context.Context, sessionID string) (core.ActiveView, error)

	GetActiveMessages(ctx context.Context, sessionID string) ([]core.Message, error)

	GetSessionTree(ctx context.Context) ([]*core.SessionNode, error)
	GetAncestorMessages(ctx context.Context, sessionID string) ([]core.Message, error)
	SearchMessages(ctx context.Context, query string) ([]core.SearchResult, error)

	SearchSessions(ctx context.Context, query string) ([]core.SearchResult, error)
	ComputeInsights(ctx context.Context, days int) (*core.Insights, error)
	CountMessages(ctx context.Context, sessionID string) (int, error)

	SessionCounts(ctx context.Context) (map[string]core.SessionCounts, error)

	AddSessionTokens(ctx context.Context, sessionID string, prompt, completion int) error

	// SetSessionLastRun writes the last-run stats block, or clears it with nil.
	SetSessionLastRun(ctx context.Context, sessionID string, stats *core.LastRunStats) error

	SetSessionPinned(ctx context.Context, sessionID string, pinned bool) error

	SetSessionRead(ctx context.Context, sessionID string) error

	SetSessionArchived(ctx context.Context, sessionID string, archived bool) error

	// SetSessionTitle writes a generated label with its title-state transition; a session
	// already at 2 - including every pre-title-state row that carried a label - is never
	// touched.
	SetSessionTitle(ctx context.Context, sessionID string, title string, final bool) error

	// SetSessionDescription writes the chat's short description and the operator-message
	// count it was built from; it is independent of the title state machine.
	SetSessionDescription(ctx context.Context, sessionID string, description string, userCount int) error

	SessionModels(ctx context.Context) (map[string]string, error)
}

// AgentSessionStore is the optional agent-scoped surface; a session never switches agents.
type AgentSessionStore interface {
	// CreateAgentSession binds a session to agentName; unknown names are the caller's
	// problem - the store knows only rows.
	CreateAgentSession(ctx context.Context, id, parentID, label, agentName string) error
	ListAgentSessions(ctx context.Context, agentName string) ([]core.Session, error)
}

// SessionOwnerStore answers which agent home owns a session id.
type SessionOwnerStore interface {
	SessionOwner(sessionID string) string
}

// SessionModeStore is the optional chat-mode read: the mode a session recorded at
// creation. A store without this face leaves runs on the agent's current mode.
type SessionModeStore interface {
	SessionMode(ctx context.Context, sessionID string) (string, error)
}

// AgentHomeForgetter is the optional release surface the roster's DELETE verb asks.
type AgentHomeForgetter interface {
	ForgetHome(agentName string) bool
}

// SessionContextStore's setters are user-list concerns: none of them touches updated_at.
type SessionContextStore interface {
	SetSessionModel(ctx context.Context, sessionID, model string) error
	SetSessionProvider(ctx context.Context, sessionID, provider string) error
	SetSessionWorkspace(ctx context.Context, sessionID, workspace string) error
}

// DelegateSessionStore is the optional delegate-lineage surface. Delegate children NEVER
// inherit their caller's context: a delegate child's row records its spawner in
// delegate_parent while parent_id stays NULL (parent_id is the FORK lineage - the ancestor
// merge reads only that).
type DelegateSessionStore interface {
	CreateDelegateSession(ctx context.Context, id, delegateParent, label string) error
}

// StorePinger is the optional store health surface. Ping is a liveness read the caller
// bounds with ctx - a pooled round trip, never a full-file scan.
type StorePinger interface {
	Ping(ctx context.Context) error
}

// StoreSaveClassifier is the optional surface that says whether a failed save is only a
// lock wait. The loop ends a run on a failed save; a busy or locked store is not damage,
// so a save that failed on it logs and goes on, and every other failure ends the run.
type StoreSaveClassifier interface {
	// IsBusySaveError reports whether err is a store lock refusal (busy or locked).
	IsBusySaveError(err error) bool
}

// DurableQuestion is one question card a session's transcript holds, with the answer the
// transcript recorded beside it (nil = the card still waits). Prompt carries the card's
// ORIGINAL issued time and the CallID of the tool call that asked, so a restarted host can
// rejoin the card to the call instead of asking a second time.
type DurableQuestion struct {
	SessionID string
	Prompt    core.QuestionPrompt
	Answer    *core.QuestionAnswer
}

// QuestionStore is the optional store upgrade the durable-question round reads: the
// question cards a restart must still honour. A store that cannot answer serves nothing,
// and the host degrades to the pre-change behaviour.
type QuestionStore interface {
	// DurableQuestions lists the cards whose call has no result row yet - an unanswered
	// card, or one answered in a process that died before the answer's result landed.
	DurableQuestions(ctx context.Context) ([]DurableQuestion, error)
}

// UnfinishedRunStore is the optional store upgrade the restart sweep reads beside
// QuestionStore: the sessions whose saved wire ends in tool calls no result answered. A
// store that cannot answer serves nothing, and the sweep falls back to the ledger and the
// durable questions.
type UnfinishedRunStore interface {
	// UnfinishedRuns lists the sessions whose last assistant message asks for calls that
	// nothing answered - the wire a run cut short by a restart leaves behind.
	UnfinishedRuns(ctx context.Context) ([]string, error)
}

type LoggerProvider interface {
	Printf(format string, args ...any)
	Warnf(format string, args ...any)
	Errorf(format string, args ...any)
	Close() error
}

// LoggerLastError is the optional logger upgrade behind the health popover.
type LoggerLastError interface {
	LastError() (message string, at time.Time, ok bool)
}

type PromptBuilder interface {
	BuildPrompt(ctx context.Context, opts core.PromptBuildOptions) (string, bool)
}

// PromptPartBuilder is the optional upgrade a prompt builder implements when it can name
// the parts its render consists of: only the builder knows where a part begins, so a
// capture's split reads this list and never scans headings. The part texts, in render
// order, join to exactly the string BuildPrompt returned.
type PromptPartBuilder interface {
	BuildPromptParts(ctx context.Context, opts core.PromptBuildOptions) (string, []core.PromptPart, bool)
}

type Provider interface {
	Stream(ctx context.Context, messages []core.Message, tools []core.ToolSchema) <-chan core.ProviderStreamEvent
	ModelName() string
	SetThinkingLevel(level string)
	// WithModel returns a copy serving the given model; the receiver is left unchanged, so
	// callers derive per-run providers without mutating shared state. WithThinkingLevel holds
	// the same copy discipline.
	WithModel(model string) Provider
	WithThinkingLevel(level string) Provider
	ListModels() ([]string, error)
	ModelInfo() (core.ModelInfo, error)
}

// ProviderInstances is the optional upgrade for provider seams that carry NAMED instances.
// An unknown name (the instance was removed from config) fails the run loudly - never a
// silent fallback to the default.
type ProviderInstances interface {
	// Instance resolves one named instance; it must not mutate the receiver.
	Instance(name string) (Provider, bool)
}

type ModelCapabilitiesProvider interface {
	ListModelEntries() ([]core.ModelEntry, error)
}

type ProviderInstanceNames interface {
	InstanceNames() []string
}

// ProviderServing is the optional upgrade for provider seams that carry an explicit
// serving row. The shell asks for it before every run: (nil, false) is the honest answer
// for a stack with no pick (or a pick whose row was removed), and the run then fails
// loudly - never a silent fallback to another row.
type ProviderServing interface {
	Serving() (Provider, bool)
}

// ApprovalProvider is the smart-approval seam: the implementation may consult a decision
// model, but the returned contract is the deterministic outcome.
type ApprovalProvider interface {
	// Gate returns (line, nil) when the call may execute, or (line, err) naming the
	// refusal. It must be safe for concurrent calls: the loop executes a turn's tool calls
	// in parallel goroutines.
	Gate(ctx context.Context, toolName string, args map[string]any) (string, error)
}

// GateProvenance is the optional upgrade to ApprovalProvider: a gate that judges a call's
// PROVENANCE needs the conversation the call belongs to, and the loop is the one place
// that holds it. The loop hands the run's message snapshot with every gated call; what
// COUNTS as provenance is the gate's own law (the approval capsule reads human-authored
// turns only - a host the model wrote earlier is no more sourced than one it writes now).
// A gate that does not implement this keeps the plain consult, the documented floor.
type GateProvenance interface {
	GateWithConversation(ctx context.Context, toolName string, args map[string]any, conversation []core.Message) (string, error)
}

// PlanApprover is the optional upgrade to ApprovalProvider a dry-run agent needs: the
// gate shows the plan and blocks until the operator starts it with one click, then the
// loop runs the calls through the ordinary approval check. A gate that does not implement
// it leaves a dry-run plan unstarted - nothing runs.
type PlanApprover interface {
	ApprovePlan(ctx context.Context, plan string) error
}

// bindNeed resolves one offer under key and asserts the consumer face against it. Absence
// is the documented floor (nil rides, the loop's nil-safe degradation applies); a PRESENT
// offer of the wrong shape is the loud boot failure naming the need - never a silent nil
// found mid-turn, never a lazy resolve.
func bindNeed[T any](ctx *Context, key string) T {
	svc := ctx.Services().Resolve(key)
	if svc == nil {
		var zero T
		return zero
	}
	need, ok := svc.(T)
	if !ok {
		panic(fmt.Sprintf("seam %q: the offered service (%T) does not satisfy the %q need (wrong shape) - fix the offering capsule", key, svc, key))
	}
	return need
}
