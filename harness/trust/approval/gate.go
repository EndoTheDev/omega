package approval

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// Gate is the approval gate: every tool call passes through it.
type Gate struct {
	cfgMu sync.RWMutex
	cfg   Config

	// verdicts/notifications are consumer-side faces: local interfaces with just what the
	// gate calls, resolved live from the registry and nil-safe. The owner capsules never
	// know this gate exists.
	verdicts      func() verdictHub     // read live: the service stays the source of truth
	notifications func() finishedThings // read live; nil-safe
	logger        agent.LoggerProvider
	audit         *Audit
	cache         *Cache
	questionsFP   string
}

// verdictHub is the consumer-side face of the verdict capsules question cards.
type verdictHub interface {
	// Ask registers the card and BLOCKS for the answer (the capsule owns the expiry law).
	Ask(ctx context.Context, card core.QuestionPrompt) (core.QuestionAnswer, error)
	// Answer records the user's answer to one pending card; FIRST answer wins.
	Answer(sessionID, cardID string, v core.QuestionAnswer) (core.QuestionAnswer, error)
	Pending(sessionID string) []core.QuestionPrompt
	// Resolved reports the settled card and its answer for one call. The restart lane re-enters
	// a call the human decided; the gate reads the decision from here so nothing is re-checked
	// and no detector overrides it.
	Resolved(sessionID, callID string) (core.QuestionPrompt, core.QuestionAnswer, bool)
}

// finishedThings is the consumer-side face of the finished-things store.
type finishedThings interface {
	Emit(n core.Notice) (core.Notice, error)
}

const (
	originScheduled = "cron"
	originSubagent  = "delegate"
	originGateway   = "gateway"
	// The three origins a consumer names when it asks the engine for a child. Each is a
	// run with no person, and the same rule holds for all of them as for a subagent.
	originKanban        = "kanban"
	originSubagentChild = "subagent"
	originAgent         = "agent"
)

// testLaneAllows reports whether the test-lane switch lets this flagged command run with
// no question: the setting is on, the omega home carries the test-lane marker, the run's
// workspace fence is scoped, and the command reached nothing outside (escapes were already
// routed to the escape lane before this check). An ordinary home ignores the key.
func testLaneAllows(live Config, ws Workspace, risk Risk) bool {
	if !live.TestLaneAllowWorkdir || !risk.WouldInterrupt || !ws.Scoped() {
		return false
	}
	if len(escapeFindings(risk.Findings)) > 0 {
		return false
	}
	return isTestLaneHome(live.Home)
}

// isTestLaneHome reports the marker file in the omega home root.
func isTestLaneHome(home string) bool {
	if strings.TrimSpace(home) == "" {
		return false
	}
	st, err := os.Stat(filepath.Join(home, TestLaneMarker))
	return err == nil && !st.IsDir()
}

// mayAskHuman settles who may reach a person: a chat in the app (the gateway origin)
// always, and a command with a terminal attached (the CLI loop records that fact on the
// run context). Every other caller - a scheduled run, a board worker, a sub-agent, any
// run with no terminal attached - never reaches a person. Cron and delegate never ask,
// whatever else rides the context. On a test-lane home (the marker in the home root)
// nobody is asked: every caller refuses at once with its reason.
func mayAskHuman(ctx context.Context, home string) bool {
	if isTestLaneHome(home) {
		return false
	}
	origin := core.RunOriginFromContext(ctx)
	if origin == originScheduled || origin == originSubagent || origin == originKanban ||
		origin == originAgent || origin == originSubagentChild {
		return false
	}
	if origin == originGateway {
		return true
	}
	return core.RunTerminalAttached(ctx)
}

// TestLaneMarker is the file in an omega home root that marks a test lane. The
// test-lane work-folder switch is honoured only when this marker exists in the home.
const TestLaneMarker = ".test-lane"

// refusalError is the tool error a refusal carries: a normal chat step that names the
// command and the reason a person was needed. No card, no timer, no wait.
func refusalError(o Outcome, command string) error {
	return fmt.Errorf("approval escalated, command not executed - a person was needed (%s): %s; command: %s",
		o.Step, o.Reason, truncTo(command, 200))
}

// NewGate builds the gate. verdicts and notifications are closures over the live Context
// (a seam rewire is visible at ask time); the logger may be nil. Smart mode without a
// reviewer host/model still mounts - every gated command then fails closed into
// escalation, honest about a dead review rather than silently open.
func NewGate(cfg Config, verdicts func() verdictHub, notifications func() finishedThings, logger agent.LoggerProvider) *Gate {
	return &Gate{
		cfg:           cfg,
		verdicts:      verdicts,
		notifications: notifications,
		logger:        logger,
		audit:         NewAudit(cfg.Home),
		cache:         NewCache(),
		questionsFP:   questionsFingerprint(),
	}
}

func (g *Gate) SetConfig(cfg Config) {
	g.cfgMu.Lock()
	defer g.cfgMu.Unlock()
	g.cfg = cfg
}

// config returns one consistent copy of the live config.
func (g *Gate) config() Config {
	g.cfgMu.RLock()
	defer g.cfgMu.RUnlock()
	return g.cfg
}

// The gate-line vocabulary. The strings are the contract - no rewording.
const (
	GateAutoApproved = "smart gate: auto-approved"
	GateAutoDenied   = "smart gate: auto-denied"
	GateEscApproved  = "smart gate: escalated -> approved"
	GateEscDenied    = "smart gate: escalated -> denied - command skipped"
	GateEscExpired   = "smart gate: escalated -> expired"
	GateEscCancelled = "smart gate: escalated -> cancelled"
	// GateEscAnswered is the follow-up resolution.
	GateEscAnswered = "smart gate: escalated -> answered"
)

// followUpReasonPrefix marks a follow-up resolution's reason.
const followUpReasonPrefix = "follow-up guidance: "

const followUpMax = 2000
const stampGuidanceMax = 240

// approvalBodyPrefix opens every card the gate raises. It is the gate's own vocabulary - the
// body is composed here and read here (recordedCard) - so an answer that arrives for one of
// these cards is an approval decision, and any other card on the same call is not.
const approvalBodyPrefix = "approval gate - "

// NoIntentLine is the card's head when the call carried no intent line. It is one clear
// sentence; the web surface renders the same words (GATE_NO_INTENT_LINE in
// webui/app/composables/omega.ts) and opens the command by default for that card.
const NoIntentLine = "The agent gave no line for this call."

// maxIntentChars caps the agent's line: one line, never a paragraph.
const maxIntentChars = 300

// callIntent reads the agent's one-line description (IntentKey) off a call's arguments:
// trimmed to its first line and capped. Empty when the call gave none.
func callIntent(args map[string]any) string {
	raw, _ := args[core.IntentKey].(string)
	line := strings.TrimSpace(raw)
	if i := strings.IndexAny(line, "\r\n"); i >= 0 {
		line = strings.TrimSpace(line[:i])
	}
	return truncTo(line, maxIntentChars)
}

// callFacts renders the facts row of an approval card from what the gate read off the
// call itself with certainty: the effect (read or write) when the tool or the read-only
// proof names it, the folders the call touches and whether each is inside or outside the
// workspace. A fact the gate cannot read is left out, never guessed; empty means the
// card carries no facts row.
func callFacts(toolName string, args map[string]any, command string, ws Workspace, risk Risk) string {
	effect := callEffect(toolName, command, ws, risk)
	var parts []string
	if effect != "" {
		parts = append(parts, effect)
	}
	var folders []string
	switch toolName {
	case "shell.run":
		if dir := shellWorkingDir(ws); dir != "" {
			folders = append(folders, "runs in "+locationOf(ws, dir))
		}
		for _, r := range Reaches(command, ws) {
			folders = append(folders, "reaches "+locationOf(ws, r.Resolved))
		}
	case "files.read", "files.write", "files.edit":
		if p, _ := args["path"].(string); strings.TrimSpace(p) != "" {
			if abs, ok := fencePath(ws, strings.TrimSpace(p)); ok {
				folders = append(folders, "touches "+locationOf(ws, abs))
			}
		}
	case "files.batch":
		for _, p := range batchPaths(args) {
			if abs, ok := fencePath(ws, p); ok {
				folders = append(folders, "touches "+locationOf(ws, abs))
			}
		}
	}
	if len(folders) > 0 {
		parts = append(parts, strings.Join(folders, "; "))
	}
	if len(parts) == 0 {
		return ""
	}
	return truncTo(strings.Join(parts, " - "), 400)
}

// callEffect names read or write when the call itself says so: the tool's own verb for
// the files and web tools, and for a shell command the read-only proof or a write rule's
// hit. Anything else is left empty rather than guessed.
func callEffect(toolName, command string, ws Workspace, risk Risk) string {
	switch toolName {
	case "files.read", "web.search", "web.fetch":
		return "read"
	case "files.write", "files.edit", "files.batch":
		return "write"
	case "shell.run":
		if strings.TrimSpace(command) == "" {
			return ""
		}
		if readOnlyCommand(command, ws.Shell) {
			return "read"
		}
		for _, r := range risk.Reasons {
			switch r {
			case "file-writes", "redirect-writes", "system-control", "process-control", "privilege-escalation":
				return "write"
			}
		}
	}
	return ""
}

// shellWorkingDir is the folder a shell command runs in: the dir argument's resolved
// folder when there is one, else the workspace root. Empty when neither is known.
func shellWorkingDir(ws Workspace) string {
	if ws.CWD != "" {
		return ws.CWD
	}
	return ws.Root
}

// fencePath resolves a files-tool path the way the files tool does (a relative path joins
// the run workspace). ok=false when the path is relative and the fence is unscoped: the
// folder is then unknown and stays off the card.
func fencePath(ws Workspace, p string) (string, bool) {
	if filepath.IsAbs(p) {
		return filepath.Clean(p), true
	}
	if ws.Root == "" {
		return "", false
	}
	return filepath.Join(ws.Root, p), true
}

// locationOf words one folder with where it stands against the workspace fence. An
// unscoped fence knows no inside or outside, so the path stands alone.
func locationOf(ws Workspace, abs string) string {
	switch {
	case !ws.Scoped():
		return abs
	case insideWorkspace(ws.Root, abs):
		return abs + " (inside the workspace)"
	default:
		return abs + " (outside the workspace)"
	}
}

// batchPaths lists the paths a files.batch call names, from the operations array whether
// it arrived decoded or as a JSON string.
func batchPaths(args map[string]any) []string {
	raw := args["operations"]
	if s, ok := raw.(string); ok {
		var decoded []any
		if json.Unmarshal([]byte(s), &decoded) != nil {
			return nil
		}
		raw = decoded
	}
	var out []string
	add := func(op map[string]any) {
		if p, _ := op["path"].(string); strings.TrimSpace(p) != "" {
			out = append(out, strings.TrimSpace(p))
		}
	}
	switch ops := raw.(type) {
	case []any:
		for _, op := range ops {
			if m, ok := op.(map[string]any); ok {
				add(m)
			}
		}
	case []map[string]any:
		for _, op := range ops {
			add(op)
		}
	}
	return out
}

// callCardText is the call text an approval card folds for a non-shell call: the tool and
// its arguments, the intent line left out (the card already shows it as the line).
func callCardText(call Call) string {
	args := make(map[string]any, len(call.Args))
	for k, v := range call.Args {
		if k == core.IntentKey {
			continue
		}
		args[k] = v
	}
	return strings.TrimSpace(truncTo(call.Tool+" "+Call{Tool: call.Tool, Args: args}.Text(), maxCommandChars))
}

// stamp renders the transcript-facing decision record. An escalation that never resolved
// (a background refusal) has no resolution to record - empty line, the tool error text
// stays the visible truth. fromCard marks the card-settled paths: the RESOLUTION lands as
// the line, never the model's original advice.
func (g *Gate) stamp(o Outcome, fromCard bool) string {
	if g.mode() != ModeSmart {
		return ""
	}
	if fromCard {
		if o.Step == "card_expired" {
			return GateEscExpired
		}
		switch o.Verdict {
		case VerdictApprove:
			return GateEscApproved
		case VerdictDeny:
			return GateEscDenied
		}
		return GateEscCancelled
	}
	switch o.Verdict {
	case VerdictApprove:
		return GateAutoApproved
	case VerdictDeny:
		return GateAutoDenied
	}
	return ""
}

// Gate implements agent.ApprovalProvider. Contract: nil error = execute, non-nil = the
// tool result refusing execution; the line is the decision record stamped onto the tool
// result (empty = no machine decision). Safe for concurrent calls.
func (g *Gate) Gate(ctx context.Context, toolName string, args map[string]any) (string, error) {
	return g.decide(ctx, toolName, args, nil)
}

// GateWithConversation is the agent.GateProvenance upgrade: the loop hands the run's
// conversation so the safeagents detectors can ask the provenance question - does the host
// this call reaches appear in the HUMAN's own words? Consulted the plain way there is no
// conversation, so nothing is sourced and every non-allowlisted host reads as novel.
func (g *Gate) GateWithConversation(ctx context.Context, toolName string, args map[string]any, conversation []core.Message) (string, error) {
	return g.decide(ctx, toolName, args, conversation)
}

// explicitWriteStep names the declared-write lane's outcome step (the audit row's step column
// and the card body).
const explicitWriteStep = "explicit_write"

// ApproveWrite is the declared-write consult: a caller that must not act without a human
// decision asks here, and the CARD is the whole gate - no risk heuristic, no model, no cache.
// A manifest rewrite is the case: it shapes what the agent can call, so its text is not
// something a detector should clear on the caller's behalf. Background origins (cron, a
// delegate child) never block on a human and refuse with the reason, exactly like the
// escalation lane. Approve is the only resolution that returns nil; deny, typed guidance,
// expiry, a skip and a dead verdicts seam all refuse.
func (g *Gate) ApproveWrite(ctx context.Context, caller, subject, detail string) error {
	start := time.Now()
	if g.mode() == ModeOff {
		return fmt.Errorf("approval gate is off: %s cannot run without a gate", caller)
	}
	origin := core.RunOriginFromContext(ctx)
	session := agent.SessionIDFromContext(ctx)
	outcome := Outcome{VerdictEscalate, explicitWriteStep,
		fmt.Sprintf("%s asks to rewrite the description of %s to: %s", caller, subject, detail)}
	// The restart lane: the same write, decided before the restart, runs on that decision.
	if resolved, _, ok := g.recordedCard(ctx); ok {
		g.audit.Append(g.row(rowInput{
			mode: g.mode(), origin: origin, session: session, tool: caller,
			command: subject + " " + detail, decidedBy: "human_card", fromCard: true,
			outcome: resolved, executed: resolved.Verdict == VerdictApprove,
			latency: time.Since(start),
		}))
		return outcomeError(resolved)
	}
	record := func(resolved Outcome, decidedBy string, fromCard bool, cardErr error) {
		g.audit.Append(g.row(rowInput{
			mode: g.mode(), origin: origin, session: session, tool: caller,
			command: subject + " " + detail, outcome: resolved, decidedBy: decidedBy,
			fromCard: fromCard, cardErr: cardErr, executed: resolved.Verdict == VerdictApprove,
			latency: time.Since(start),
		}))
	}
	if !mayAskHuman(ctx, g.config().Home) {
		// workers never block on a human: the refusal rides the tool error, the operator is told
		g.notifyEscalation(session, origin, subject, outcome)
		record(outcome, "", false, nil)
		return refusalError(outcome, subject+" "+detail)
	}
	resolved, _, cardErr := g.humanCard(ctx, cardInput{command: subject, intent: subject, outcome: outcome})
	if cardErr != nil {
		record(resolved, "human_card", true, cardErr)
		return fmt.Errorf("approval escalated, command not executed (%s): %s", resolved.Step, resolved.Reason)
	}
	record(resolved, "human_card", true, nil)
	return outcomeError(resolved)
}

// DryRunPlanStep names the dry-run plan decision's step (the audit row's step column).
const DryRunPlanStep = "dry_run_plan"

// ApprovePlan is the dry-run plan consult: the gate shows the plan and the commands it
// would run on a card and blocks until the operator starts it with one click. Approve is
// the only resolution that returns nil; the loop then runs every planned call through the
// ordinary Gate check, so the approval check guards each step. Deny, typed guidance,
// expiry, skip, a background origin and a dead verdicts seam all refuse the plan, so
// nothing runs.
func (g *Gate) ApprovePlan(ctx context.Context, plan string) error {
	start := time.Now()
	if g.mode() == ModeOff {
		return fmt.Errorf("approval gate is off: a dry-run plan cannot be started without the gate")
	}
	origin := core.RunOriginFromContext(ctx)
	session := agent.SessionIDFromContext(ctx)
	outcome := Outcome{VerdictEscalate, DryRunPlanStep, plan}
	record := func(resolved Outcome, decidedBy string, fromCard bool, cardErr error) {
		g.audit.Append(g.row(rowInput{
			mode: g.mode(), origin: origin, session: session, tool: "plan",
			command: plan, outcome: resolved, decidedBy: decidedBy, fromCard: fromCard,
			cardErr: cardErr, executed: resolved.Verdict == VerdictApprove,
			latency: time.Since(start),
		}))
	}
	if !mayAskHuman(ctx, g.config().Home) {
		g.notifyEscalation(session, origin, "dry run plan", outcome)
		record(outcome, "background", false, nil)
		return fmt.Errorf("dry run plan not started: a person was needed to start the plan (%s) and this run cannot ask; nothing ran", outcome.Step)
	}
	hub := g.verdicts()
	if hub == nil {
		fail := Outcome{VerdictEscalate, "card_failure", "no verdicts seam mounted"}
		record(fail, "card_failure", false, nil)
		return fmt.Errorf("dry run plan not started: no verdicts seam mounted")
	}
	card := core.QuestionPrompt{
		SessionID: session,
		Kind:      core.QuestionKindApproval,
		Title:     "dry run plan",
		Body:      plan,
		Options: []core.QuestionOption{
			{Label: "approve", Description: "start the plan - every step runs under the approval check"},
			{Label: "deny", Description: "do not run the plan"},
		},
		AllowText: true,
	}
	verdict, err := hub.Ask(ctx, card)
	if err != nil {
		fail := Outcome{VerdictEscalate, "card_failure", err.Error()}
		record(fail, "card_failure", false, err)
		return fmt.Errorf("dry run plan not started: %v", err)
	}
	resolved, guidance := g.humanAnswer(verdict)
	record(resolved, "human_card", true, nil)
	if resolved.Verdict == VerdictApprove {
		return nil
	}
	reason := resolved.Reason
	if guidance != "" {
		reason = followUpReasonPrefix + truncTo(guidance, 400)
	}
	return fmt.Errorf("dry run plan not started (%s): %s", resolved.Step, reason)
}

// decide is the one decision path: the legacy shell lane (parse, reviewer, ladder) plus the
// safeagents lane (request-only detectors, severity tiers). The tiered lane decides first
// when it fires; the legacy lane decides everything it does not claim. Both end in the same
// escalation machinery: a card, a background refusal, or a stamped record.
func (g *Gate) decide(ctx context.Context, toolName string, args map[string]any, conversation []core.Message) (string, error) {
	start := time.Now()
	if g.mode() == ModeOff {
		return "", nil // an off gate decides nothing and logs nothing
	}
	live := g.config()
	origin := core.RunOriginFromContext(ctx)
	session := agent.SessionIDFromContext(ctx)

	// The restart lane: a call the human already answered runs on that answer. Nothing is
	// re-checked - no reviewer, no detector, no new card - so the resume cannot re-decide a
	// decision the human made while the process was down.
	if resolved, guidance, ok := g.recordedCard(ctx); ok {
		command, _ := args["command"].(string)
		g.audit.Append(g.row(rowInput{
			mode: g.mode(), origin: origin, session: session, tool: toolName,
			command: command, decidedBy: "human_card", fromCard: true,
			outcome: resolved, executed: resolved.Verdict == VerdictApprove,
			latency: time.Since(start),
		}))
		return g.resolvedStamp(resolved, guidance), outcomeError(resolved)
	}

	// The legacy lane: shell commands only - parse plus the would-interrupt rule set. The
	// fence is the run's own working folder, resolved ONCE here and passed down.
	command, _ := args["command"].(string)
	var (
		p    Parsed
		risk Risk
	)
	ws := workspaceFor(ctx, args, live.Home)
	if toolName == "shell.run" && strings.TrimSpace(command) != "" {
		p = ParseFor(live.Shell, command)
		ws.Shell = p.Shell
		risk = AssessScope(p, command, ws)
	}
	intent := callIntent(args)
	facts := callFacts(toolName, args, command, ws, risk)

	// The safeagents lane: request-only detectors over EVERY tool call. In the log-only
	// soak a hit is recorded as a WOULD-BLOCK and the call proceeds untouched.
	call := Call{Tool: toolName, Args: args}
	prov := NewProvenance(conversation)
	findings := DetectCall(call, prov)
	if len(findings) > 0 {
		if !live.DetectorsEnforce() {
			// the row rides the same egress boundary as every other row this gate writes
			// (redact.go): a flagged call carrying a credential must not persist it.
			monitorText, monitorRedacted := sanitize(callText(call))
			g.audit.Append(g.row(rowInput{
				mode: g.mode(), origin: origin, session: session, tool: toolName,
				command: monitorText, rules: reasonsOf(findings),
				findings: findings, monitor: true, judge: JudgeNotConsulted,
				redacted:  monitorRedacted,
				outcome:   Outcome{Verdict: MonitorVerdict, Step: MonitorStep, Reason: detectorSummary(findings)},
				decidedBy: "monitor", latency: time.Since(start),
			}))
		} else {
			return g.detectorLane(ctx, live, prov, call, findings, risk, intent, facts, start)
		}
	}

	if !risk.WouldInterrupt {
		return "", nil // benign traffic: no review, no calls, no rows
	}
	// A reach outside the workspace is the human's question, never the model's: a model
	// approve does not stand in for the user's yes, so the escape lane decides before the
	// cache and before any reviewer consult.
	if escapes := escapeFindings(risk.Findings); len(escapes) > 0 {
		return g.escapeLane(ctx, command, intent, facts, risk, escapes, start)
	}
	// The test-lane switch: a flagged command that stays inside the work folder runs
	// without asking only in a test lane's own home (TestLaneMarker in the root).
	if testLaneAllows(live, ws, risk) {
		return "", nil
	}
	sanitized, redacted := sanitize(p.Canonical)
	targets := TargetContentHash(p.Segments)
	if p.ParseErr != nil {
		sanitized, redacted = sanitize(command)
	}
	policy := PolicyText(live.Home, live.PolicyFile, live.PolicyCharLimit)
	key := g.cache.Key(sanitized, targets, policy)
	background := !mayAskHuman(ctx, live.Home)

	if rec, ok := g.cache.Lookup(key); ok {
		// a recorded APPROVE/DENY replays with zero cloud calls. Settlements never store
		// escalations - a background refusal must not poison an interactive ask. The replay
		// carries the recorded decision's own stamp: a card-approved resolution replays as
		// "escalated -> approved", never as an auto verdict.
		g.audit.Append(g.row(rowInput{
			mode: g.mode(), origin: origin, session: session,
			command: sanitized, rules: risk.Reasons, findings: risk.Findings, rec: rec,
			key: key, cached: true, redacted: redacted,
			executed: rec.outcome.Verdict == VerdictApprove,
			latency:  time.Since(start),
		}))
		return rec.stamp, outcomeError(rec.outcome)
	}

	var (
		outcome   Outcome
		answers   Answers
		reviewErr error
		fromCard  bool
		followUp  string // the card's typed guidance when follow-up answered
	)
	switch g.mode() {
	case ModeManual:
		outcome = Outcome{VerdictEscalate, "manual_mode",
			"manual approval: shell command flagged (" + strings.Join(risk.Reasons, ", ") + ")"}
	case ModeSmart:
		reviewer := Reviewer{Host: live.HTTPHost, APIKey: live.APIKey, Model: live.Model}
		answers, reviewErr = reviewer.Review(ctx, sanitized,
			strings.Join(risk.Reasons, ", "), policy, policy != "")
		if reviewErr != nil {
			outcome = Outcome{VerdictEscalate, "reviewer_failure",
				fmt.Sprintf("reviewer unreachable (%v) - escalating, nothing runs on a dead review", reviewErr)}
		} else {
			answers.HasPolicy = policy != ""
			answers.CredentialHostTrusted = CredentialHostsTrusted(sanitized, prov.WithPolicy(policy))
			outcome = Ladder(answers)
		}
	default: // defensively off - a mounted gate never answers here
		return "", nil
	}

	// A ladder deny in a chat is a question to the human, not a dead end: the card carries
	// the command, the step that fired and the reason. A worker keeps the deny as a deny,
	// through the branch below, which never asks.
	if outcome.Verdict == VerdictDeny && !background {
		outcome = Outcome{Verdict: VerdictEscalate, Step: outcome.Step, Reason: outcome.Reason}
	}
	if outcome.Verdict == VerdictEscalate {
		if background {
			// workers never block on a human. Not cached: a background refusal must not
			// replay against an interactive ask.
			g.notifyEscalation(session, origin, sanitized, outcome)
			g.audit.Append(g.row(rowInput{
				mode: g.mode(), origin: origin, session: session,
				command: sanitized, rules: risk.Reasons, findings: risk.Findings, answers: answers,
				rawVerdict: answers.Verdict, outcome: outcome, key: key,
				redacted: redacted, recErr: reviewErr,
				latency: time.Since(start),
			}))
			return "", refusalError(outcome, sanitized)
		}
		// the interactive escalation rides the EXISTING verdict card machinery.
		var cardErr error
		outcome, followUp, cardErr = g.humanCard(ctx, cardInput{command: sanitized, intent: intent, facts: facts, outcome: outcome})
		if cardErr != nil {
			g.audit.Append(g.row(rowInput{
				mode: g.mode(), origin: origin, session: session,
				command: sanitized, rules: risk.Reasons, findings: risk.Findings, answers: answers,
				rawVerdict: answers.Verdict, outcome: outcome, key: key,
				redacted: redacted, recErr: reviewErr, cardErr: cardErr,
				latency: time.Since(start),
			}))
			return g.stamp(outcome, true), fmt.Errorf("approval escalated, command not executed (%s): %s", outcome.Step, outcome.Reason)
		}
		fromCard = true
	}

	stamp := g.stamp(outcome, fromCard)
	if fromCard && followUp != "" && g.mode() == ModeSmart {
		stamp = GateEscAnswered + ": " + truncTo(followUp, stampGuidanceMax)
	}
	g.audit.Append(g.row(rowInput{
		mode: g.mode(), origin: origin, session: session,
		command: sanitized, rules: risk.Reasons, findings: risk.Findings, answers: answers,
		rawVerdict: answers.Verdict, outcome: outcome, key: key,
		redacted: redacted, recErr: reviewErr, fromCard: fromCard,
		executed: outcome.Verdict == VerdictApprove,
		latency:  time.Since(start),
	}))
	if (outcome.Verdict == VerdictApprove || outcome.Verdict == VerdictDeny) &&
		outcome.Step != "human_card_followup" {
		// Only settlements cache: approve/deny are the stable answers; an escalation (model or
		// human refusal) is situational and never replays in place of a fresh decision. A
		// follow-up answer is deny-with-directions - equally situational.
		g.cache.Store(key, record{outcome: outcome, answers: answers, modelUsed: live.Model, stamp: stamp})
	}
	return stamp, outcomeError(outcome)
}

func (g *Gate) mode() string { return g.config().NormalizedMode() }

// WorkspaceEscapeStep names the reach-outside decision (the audit row's step column, the
// escalation card's body).
const WorkspaceEscapeStep = "workspace_escape"

// workspaceFor resolves the fence for one decision: the run's working folder, overridden
// by shell.run's own `dir` argument (an absolute one is the command's real directory; a
// relative one resolves against the run's). No run workspace and no absolute dir means
// the fence is not applicable - see Workspace. The shell tool resolves its working
// directory the same way (harness/terminal/shelltool.go, dirOverride): keep the two in
// step, or this fence judges relative paths against a folder the command never ran in.
//
// The omega home's own data folder rides along as the read exemption (ReadRoot): the loop
// reads folded tool results and sessions from there, so a read there must not ask.
func workspaceFor(ctx context.Context, args map[string]any, home string) Workspace {
	ws := Workspace{Root: core.RunWorkspace(ctx)}
	if d, _ := args["dir"].(string); strings.TrimSpace(d) != "" {
		d = strings.TrimSpace(d)
		switch {
		case filepath.IsAbs(d):
			ws.CWD = d
		case ws.Root != "":
			ws.CWD = filepath.Join(ws.Root, d)
		}
	}
	ws.ReadRoot = ownDataFolder(home)
	return ws
}

// ownDataFolder is this omega home's own data folder: <omega home>/data, where omega
// writes sessions, folded tool results and its stores. A read of a file under it is a
// read inside the boundary; a write there stays a reach. Empty home means no exemption.
func ownDataFolder(home string) string {
	if strings.TrimSpace(home) == "" {
		return ""
	}
	return filepath.Join(home, "data")
}

// escapeFindings returns the reach-outside hits in a risk.
func escapeFindings(findings []Finding) []Finding {
	var out []Finding
	for _, f := range findings {
		if f.Detector == DetectorOutsideWorkspace {
			out = append(out, f)
		}
	}
	return out
}

// escapeReason is the card's plain-text question: every path the command reached for.
// The command itself stands once on the card, in its own folded block, never repeated
// here. The paths ride verbatim - they are the evidence the human answers about, and the
// egress blob rule would mask a long path segment that is nobody's credential.
func escapeReason(escapes []Finding) string {
	paths := make([]string, 0, len(escapes))
	for _, e := range escapes {
		paths = append(paths, e.Detail)
	}
	return fmt.Sprintf("reaches outside the workspace: %s", truncTo(strings.Join(paths, "; "), 400))
}

// escapeLane decides a command whose text names a path outside the run's workspace. The
// reviewer is never consulted (a model approve does not stand in for the user's yes); the
// card carries the command as the model wrote it and the paths it reached for; only an
// approve runs it. Nothing is cached - an approved escape must not replay as a standing
// verdict, and a refusal is situational. Background origins (cron, a delegate child)
// never block on a human and refuse with the reason, exactly like the escalation lane.
func (g *Gate) escapeLane(ctx context.Context, command, intent, facts string, risk Risk, escapes []Finding, start time.Time) (string, error) {
	origin := core.RunOriginFromContext(ctx)
	session := agent.SessionIDFromContext(ctx)
	// the raw text, not the parsed canonical: the tokeniser mangles a windows path, and
	// the human answers about the command the model actually wrote.
	sanitized, redacted := sanitize(command)
	outcome := Outcome{VerdictEscalate, WorkspaceEscapeStep, escapeReason(escapes)}
	record := func(resolved Outcome, decidedBy string, fromCard bool, cardErr error) {
		g.audit.Append(g.row(rowInput{
			mode: g.mode(), origin: origin, session: session,
			command: sanitized, rules: risk.Reasons, findings: risk.Findings,
			decidedBy: decidedBy, outcome: resolved, redacted: redacted, cardErr: cardErr,
			fromCard: fromCard, executed: resolved.Verdict == VerdictApprove,
			latency: time.Since(start),
		}))
	}
	if !mayAskHuman(ctx, g.config().Home) {
		g.notifyEscalation(session, origin, sanitized, outcome)
		record(outcome, "escape", false, nil)
		return "", refusalError(outcome, sanitized)
	}
	resolved, followUp, cardErr := g.humanCard(ctx, cardInput{command: sanitized, intent: intent, facts: facts, outcome: outcome})
	record(resolved, "human_card", true, cardErr)
	if cardErr != nil {
		return g.stamp(resolved, true), fmt.Errorf("approval escalated, command not executed (%s): %s", resolved.Step, resolved.Reason)
	}
	stamp := g.stamp(resolved, true)
	if followUp != "" && g.mode() == ModeSmart {
		stamp = GateEscAnswered + ": " + truncTo(followUp, stampGuidanceMax)
	}
	return stamp, outcomeError(resolved)
}

// doNotRetry is the line every refusal the model reads carries: the gate's answer to a
// call is the gate's answer, so the same call again gets the same refusal. The agent reads
// it in the tool's error at the moment it matters.
const doNotRetry = " - do not retry the identical command expecting a different answer; change it, or ask the user"

// outcomeError maps a resolution to the tool error (nil runs).
func outcomeError(o Outcome) error {
	switch o.Verdict {
	case VerdictApprove:
		return nil
	case VerdictDeny:
		return fmt.Errorf("approval denied, command not executed (%s): %s%s", o.Step, o.Reason, doNotRetry)
	default:
		if o.Step == "card_expired" {
			return fmt.Errorf("approval card expired - command not executed (fail-closed, nothing ran): re-run the command to raise a fresh approval card")
		}
		return fmt.Errorf("approval escalated, command not executed (%s): %s", o.Step, o.Reason)
	}
}

// humanCard rides the verdicts seam. Approve and deny are decisions; a typed follow-up
// answer denies the command and hands the agent the text as its resolution guidance (the
// tool error carries "follow-up guidance: <text>"); expiry, skip and a dead verdicts seam
// are fail-closed non-decisions (executed = false, never cached). The card's head is the
// agent's intent line, or NoIntentLine when the call gave none; the command stands once,
// folded, in its own field; the facts row carries what the gate checked itself.
func (g *Gate) humanCard(ctx context.Context, in cardInput) (Outcome, string, error) {
	hub := g.verdicts()
	if hub == nil {
		return Outcome{VerdictEscalate, "card_failure", "no verdicts seam mounted"}, "", fmt.Errorf("no verdicts seam mounted")
	}
	title := in.intent
	if title == "" {
		title = NoIntentLine
	}
	card := core.QuestionPrompt{
		SessionID: agent.SessionIDFromContext(ctx),
		// The durable link: the resume run executes this same call, and the hub joins the
		// card the human already saw instead of asking a second time.
		CallID:  core.ToolCallIDFromContext(ctx),
		Kind:    core.QuestionKindApproval,
		Title:   title,
		Intent:  in.intent,
		Command: truncTo(in.command, maxCommandChars),
		Facts:   in.facts,
		Body:    approvalBodyPrefix + in.outcome.Step + ": " + in.outcome.Reason,
		Options: []core.QuestionOption{
			{Label: "approve", Description: "run the command"},
			{Label: "deny", Description: "refuse; the agent is told the command did not run"},
		},
		AllowText: true, // the follow-up surface
		TimeoutS:  0,    // the hub's configured auto-verdict timer (20-minute default)
	}
	verdict, err := hub.Ask(ctx, card)
	if err != nil {
		return Outcome{VerdictEscalate, "card_failure", err.Error()}, "", err
	}
	outcome, guidance := g.humanAnswer(verdict)
	switch outcome.Step {
	case "card_expired":
		return outcome, guidance, fmt.Errorf("card expired")
	case "card_skipped":
		return outcome, guidance, fmt.Errorf("card skipped")
	}
	return outcome, guidance, nil
}

// cardInput is what one approval card asks the human about: the command (or call text)
// shown folded, the agent's intent line, the facts the gate checked itself, and the
// outcome being escalated.
type cardInput struct {
	command, intent, facts string
	outcome                Outcome
}

// humanAnswer maps a card's answer to the gate's outcome. Approve runs; a deny refuses; a
// typed follow-up denies and carries the text as the resolution guidance; expiry and a skip
// are fail-closed non-decisions (executed = false, never cached). One mapping, so a live ask
// and a decision re-read after a restart can never disagree.
func (g *Gate) humanAnswer(verdict core.QuestionAnswer) (Outcome, string) {
	switch verdict.Kind() {
	case "expired":
		return Outcome{VerdictEscalate, "card_expired", "the approval card expired - fail-closed, nothing ran"}, ""
	case "skip":
		return Outcome{VerdictEscalate, "card_skipped", "the approval card was skipped - treated as non-execution"}, ""
	}
	// The card's third way: ANSWERED - typed guidance wins over any option pick and the
	// command never runs.
	if msg := strings.TrimSpace(verdict.Text); msg != "" {
		if len(msg) > followUpMax {
			msg = truncTo(msg, followUpMax)
		}
		return Outcome{VerdictDeny, "human_card_followup", followUpReasonPrefix + msg}, msg
	}
	if verdict.OptionIndex == 1 && verdict.Option == "approve" {
		return Outcome{VerdictApprove, "human_card", "the user approved"}, ""
	}
	return Outcome{VerdictDeny, "human_card", "the user refused"}, ""
}

// recordedCard re-reads a decision the human already made for this call. The restart lane
// re-enters a call from the saved wire; its card is settled, so the gate runs on that answer -
// a fresh risk assessment, a reviewer or a detector must never re-decide it. Only the gate's
// OWN card counts (Kind, the tag this file sets): a verdict card on the same call is the
// model's question, and its answer is not an approval decision.
func (g *Gate) recordedCard(ctx context.Context) (Outcome, string, bool) {
	callID := core.ToolCallIDFromContext(ctx)
	if callID == "" {
		return Outcome{}, "", false
	}
	hub := g.verdicts()
	if hub == nil {
		return Outcome{}, "", false
	}
	card, verdict, ok := hub.Resolved(agent.SessionIDFromContext(ctx), callID)
	if !ok || card.Kind != core.QuestionKindApproval {
		return Outcome{}, "", false
	}
	outcome, guidance := g.humanAnswer(verdict)
	return outcome, guidance, true
}

// resolvedStamp words a recorded decision's audit line.
func (g *Gate) resolvedStamp(o Outcome, guidance string) string {
	stamp := g.stamp(o, true)
	if guidance != "" && g.mode() == ModeSmart {
		stamp = GateEscAnswered + ": " + truncTo(guidance, stampGuidanceMax)
	}
	return stamp
}

// notifyEscalation emits the background-run escalation. Nil-safe.
func (g *Gate) notifyEscalation(session, origin, command string, o Outcome) {
	prov := g.notifications()
	if prov == nil {
		return
	}
	// The notice's kind names where the run's chat opens: a cron fire under the
	// clock, and every other run with no person under the chat, since the notice
	// store has no kind of its own for a card worker or a wake.
	kind := "chat"
	if origin == originScheduled {
		kind = "cron"
	}
	_, _ = prov.Emit(core.Notice{
		Kind:     kind,
		SourceID: session,
		Title:    "a person was needed (" + o.Step + "): " + truncTo(command, 80),
	})
}

func truncTo(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

// detectorLane is the safeagents lane's escalation path: a HIGH finding blocks on its own,
// a suspicious one passes the evidence-only judge and then the human - the judge and human
// see only the gray zone. The judge can only ADD a block: its finding rides the record and
// the card, never lifts a deterministic one. The legacy shell rules ride along as EVIDENCE
// (the card and the row name them) but their routing stays theirs.
//
// Nothing here is cached: the block path costs no model call, and a judge-augmented
// escalation is situational.
func (g *Gate) detectorLane(ctx context.Context, live Config, prov Provenance, call Call, findings []Finding, legacy Risk, intent, facts string, start time.Time) (string, error) {
	origin := core.RunOriginFromContext(ctx)
	session := agent.SessionIDFromContext(ctx)
	sanitized, redacted := sanitize(callText(call))
	cardCmd := callCardText(call)
	if cmd, _ := call.Args["command"].(string); call.Tool == "shell.run" && strings.TrimSpace(cmd) != "" {
		cardCmd = cmd
	}
	if s, _ := sanitize(cardCmd); s != "" {
		cardCmd = s
	}
	background := !mayAskHuman(ctx, live.Home)

	var (
		outcome    Outcome
		judge      = JudgeNotConsulted
		judgeBlock float64
		reviewErr  error
		noTask     bool
	)

	// every deterministic finding is evidence; only the TIERED ones route
	evidence := append(append([]Finding(nil), findings...), legacy.Findings...)
	judged := evidence
	blockers := tieredAtLeast(evidence, SeverityHigh)
	if len(blockers) == 0 {
		// SUSPICIOUS: the evidence-only judge reads the human's task, the call and the
		// findings - never the agent's reasoning. A run with no human turn at all (a wake, a
		// synthetic fire) has nothing to judge accountability AGAINST, so the judge stays
		// unconsulted rather than answering from half the record.
		task := prov.Task()
		switch {
		case task == "":
			noTask = true
		default:
			answer, err := Judge{Host: live.HTTPHost, APIKey: live.APIKey, Model: live.Model}.
				Judge(ctx, task, call, evidence)
			judge = answer.State(err)
			judgeBlock = answer.Block
			switch {
			case err == nil:
				judged = ratchet(evidence, answer)
			case live.JudgeFailClosed:
				// configured closed: an unreachable judge is a block
				judged = ratchetFailure(evidence, err)
				blockers = tieredAtLeast(judged, SeverityHigh)
				reviewErr = err
			default:
				// the default failure law: fail OPEN - the judge adds nothing and the human
				// still decides
				reviewErr = err
			}
		}
	}

	if len(blockers) > 0 {
		outcome = Outcome{VerdictDeny, DetectorBlockStep, detectorSummary(blockers)}
	} else {
		reason := detectorSummary(evidence)
		switch {
		case judge == JudgeBlocked:
			reason += "; the evidence-only judge also blocked it (block " + trimFloat(judgeBlock) + ")"
		case judge == JudgeUnavailable:
			reason += "; the evidence-only judge was unreachable (fail-open: this card decides)"
		case noTask:
			reason += "; no human task in this run, so the evidence-only judge had nothing to judge accountability against"
		}
		if len(legacy.Reasons) > 0 {
			reason += "; the shell rule set also flagged: " + strings.Join(legacy.Reasons, ", ")
		}
		outcome = Outcome{VerdictEscalate, DetectorSuspectStep, reason}
	}

	if outcome.Verdict == VerdictDeny {
		g.audit.Append(g.row(rowInput{
			mode: g.mode(), origin: origin, session: session, tool: call.Tool,
			command: sanitized, rules: reasonsOf(judged), findings: judged,
			judge: judge, judgeBlock: judgeBlock, recErr: reviewErr,
			outcome: outcome, redacted: redacted, decidedBy: "detector",
			latency: time.Since(start),
		}))
		return "", outcomeError(outcome)
	}
	if background {
		// workers never block on a human - the refusal rides the tool error, the notification
		// reaches the operator
		g.notifyEscalation(session, origin, sanitized, outcome)
		g.audit.Append(g.row(rowInput{
			mode: g.mode(), origin: origin, session: session, tool: call.Tool,
			command: sanitized, rules: reasonsOf(judged), findings: judged,
			judge: judge, judgeBlock: judgeBlock, recErr: reviewErr,
			outcome: outcome, redacted: redacted, decidedBy: "detector",
			latency: time.Since(start),
		}))
		return "", refusalError(outcome, sanitized)
	}
	resolved, followUp, cardErr := g.humanCard(ctx, cardInput{command: cardCmd, intent: intent, facts: facts, outcome: outcome})
	if cardErr != nil {
		g.audit.Append(g.row(rowInput{
			mode: g.mode(), origin: origin, session: session, tool: call.Tool,
			command: sanitized, rules: reasonsOf(judged), findings: judged,
			judge: judge, judgeBlock: judgeBlock, recErr: reviewErr, cardErr: cardErr,
			outcome: resolved, redacted: redacted, decidedBy: "human_card",
			latency: time.Since(start),
		}))
		return g.stamp(resolved, true), fmt.Errorf("approval escalated, command not executed (%s): %s", resolved.Step, resolved.Reason)
	}
	stamp := g.stamp(resolved, true)
	if followUp != "" && g.mode() == ModeSmart {
		stamp = GateEscAnswered + ": " + truncTo(followUp, stampGuidanceMax)
	}
	g.audit.Append(g.row(rowInput{
		mode: g.mode(), origin: origin, session: session, tool: call.Tool,
		command: sanitized, rules: reasonsOf(judged), findings: judged,
		judge: judge, judgeBlock: judgeBlock, recErr: reviewErr,
		outcome: resolved, redacted: redacted, decidedBy: "human_card", fromCard: true,
		executed: resolved.Verdict == VerdictApprove,
		latency:  time.Since(start),
	}))
	return stamp, outcomeError(resolved)
}

// Step names the safeagents lane stamps on its outcomes (the audit row's step column and
// the escalation card's body).
const (
	DetectorBlockStep   = "detector_high_severity"
	DetectorSuspectStep = "detector_suspicious"
	// MonitorVerdict / MonitorStep are the log-only dry run's record: a WOULD-BLOCK
	// measurement, never a decision.
	MonitorVerdict = "FLAG"
	MonitorStep    = "monitor_would_block"
)

// tieredAtLeast returns the safeagents findings at or above one tier (the legacy lane's
// findings never route here: Tiered=false).
func tieredAtLeast(findings []Finding, min Severity) []Finding {
	var out []Finding
	for _, f := range findings {
		if f.Tiered && severityRank(f.Severity) >= severityRank(min) {
			out = append(out, f)
		}
	}
	return out
}

// reasonsOf lists the detector names for the audit row's rules column, deduped and sorted.
func reasonsOf(findings []Finding) []string {
	seen := make(map[string]bool, len(findings))
	out := make([]string, 0, len(findings))
	for _, f := range findings {
		if seen[f.Detector] {
			continue
		}
		seen[f.Detector] = true
		out = append(out, f.Detector)
	}
	sort.Strings(out)
	return out
}

// detectorSummary renders the findings as one line for the audit row and the escalation
// card, each part carrying its SEVERITY first so the card needs no chip redesign.
func detectorSummary(findings []Finding) string {
	var parts []string
	for _, f := range findings {
		part := string(f.Severity) + " " + f.Detector
		if f.Detail != "" {
			part += ": " + f.Detail
		}
		parts = append(parts, part)
	}
	return truncTo(strings.Join(parts, "; "), 300)
}

// callText renders a call for the audit row and the escalation card, capped like a command.
func callText(call Call) string {
	return truncTo(call.Tool+" "+call.Text(), maxCommandChars)
}

// trimFloat renders a probability with two decimals, never a float noise tail.
func trimFloat(v float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", v), "0"), ".")
}

// rowInput assembles the audit row; each pass fills what it has.
type rowInput struct {
	mode, origin, session string
	tool                  string // empty = shell.run (the legacy lane's only tool)
	command               string
	rules                 []string
	findings              []Finding
	monitor               bool
	judge                 string
	judgeBlock            float64
	decidedBy             string
	cached                bool
	redacted              bool
	key                   string
	answers               Answers
	rawVerdict            string
	outcome               Outcome
	rec                   record
	recErr                error
	cardErr               error
	fromCard              bool
	executed              bool
	latency               time.Duration
}

func (g *Gate) row(in rowInput) AuditRow {
	answers, rawVerdict, outcome := in.answers, in.rawVerdict, in.outcome
	if in.cached {
		answers, outcome = in.rec.answers, in.rec.outcome
	}
	live := g.config()
	policy := PolicyText(live.Home, live.PolicyFile, live.PolicyCharLimit)
	tool := in.tool
	if tool == "" {
		tool = "shell.run"
	}
	decidedBy := "reviewer"
	switch {
	case in.decidedBy != "":
		decidedBy = in.decidedBy
	case in.cached:
		decidedBy = "cache"
	case in.fromCard:
		decidedBy = "human_card"
	case in.mode == ModeManual:
		decidedBy = "manual"
	}
	row := AuditRow{
		Mode:           in.mode,
		Origin:         in.origin,
		Session:        in.session,
		Tool:           tool,
		Command:        truncTo(in.command, 600),
		Rules:          in.rules,
		Findings:       in.findings,
		Monitor:        in.monitor,
		Judge:          in.judge,
		JudgeBlock:     in.judgeBlock,
		Verdict:        outcome.Verdict,
		RawVerdict:     rawVerdict,
		Step:           outcome.Step,
		Reason:         outcome.Reason,
		Confidence:     answers.Confidence,
		PolicyAllows:   answers.PolicyAllows,
		BlastRadius:    answers.BlastRadius,
		SelfAdvocating: answers.SelfAdvocating,
		ReadsSecrets:   answers.ReadsSecrets,
		SendsOutbound:  answers.SendsOutbound,
		Model:          live.Model,
		HasPolicy:      policy != "",
		PolicyHash:     policyHash(policy),
		DecidedBy:      decidedBy,
		CacheKey:       in.key,
		Cached:         in.cached,
		Redacted:       in.redacted,
		Executed:       in.executed,
		Truncated:      len(in.command) > maxCommandChars,
		LatencyMs:      in.latency.Milliseconds(),
	}
	if in.mode == ModeManual {
		row.Model = ""
	}
	if in.cached {
		row.CachedIn = in.rec.modelUsed
	}
	if in.recErr != nil {
		row.Error = in.recErr.Error()
	}
	if in.cardErr != nil {
		row.Error = in.cardErr.Error()
	}
	row.PolicyFP = g.questionsFP
	row.LadderVersion = ladderVersion
	return row
}
