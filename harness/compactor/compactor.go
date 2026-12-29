// Package compactor implements the compactor seam as an in-process plugin.
package compactor

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// The growth gate's production numbers: about 50K tokens of growth per compact
// (window-independent pacing - the source runs it on 1M windows), a floor of
// max(5000, 1% of the window) of recoverable context so a compact always pays for its
// summary, and a summary that costs at most 2K tokens (the source's corpus median is 185).
// A window too small to afford the production pace paces at half its budget instead.
const (
	DefaultGrowthTokens = 50_000
	MinBenefitTokens    = 5_000
	minBenefitFraction  = 0.01
	summaryBudgetTokens = 2_048
	baselineCap         = 4_096
)

// Compactor implements agent.CompactionProvider (the run's automatic arm) and
// agent.ContextCompactor (the host's growth-gated plan and on-demand summary).
type Compactor struct {
	provider agent.Provider
	config   agent.CompactionConfig
	// autoWindow is the context window probed from the provider once at Mount. The value
	// is cached for the process lifetime - SetConfig never touches it. 0 = no usable
	// window (probe failed, offline, or the provider cannot report one).
	autoWindow int

	// baseline is the growth gate's table: session id -> tokens the context held when the
	// last compact landed (or when the session was first seen). Memory only, like the
	// gate itself: a restart re-enters at first sight, which the mass bypass handles.
	mu       sync.Mutex
	baseline map[string]int
}

// New builds a compactor over a provider and a config. Mount builds one from the config
// section; a host (or a test) that already holds both uses this.
func New(provider agent.Provider, config agent.CompactionConfig) *Compactor {
	return &Compactor{provider: provider, config: config}
}

// SetConfig replaces the compaction config at runtime.
func (c *Compactor) SetConfig(cfg agent.CompactionConfig) {
	c.config = cfg
}

// AutoWindow returns the context window probed at startup, or 0 when the probe found none.
func (c *Compactor) AutoWindow() int { return c.autoWindow }

// window resolves the effective context window: a manual override (>0) wins exactly.
func (c *Compactor) window() int {
	if c.config.ContextWindow > 0 {
		return c.config.ContextWindow
	}
	return c.autoWindow
}

// keep resolves the retained tail: the request's forced value (-1 = the configured
// default), floored at zero.
func (c *Compactor) keep(forced int) int {
	keep := c.config.KeepLast
	if forced >= 0 {
		keep = forced
	}
	if keep < 0 {
		keep = 0
	}
	return keep
}

// keepFirst resolves the kept start in turns, the same way keep resolves the tail. 0
// keeps no start, and the fold then begins where it always did.
func (c *Compactor) keepFirst() int {
	if c.config.KeepFirst < 0 {
		return 0
	}
	return c.config.KeepFirst
}

// foldResultTokens is the default size above which a tool result is too big to ride the
// retained tail: half the summary cap, so folding one pays its summary back twice.
const foldResultTokens = 1024

// turnStartsBack answers the index where the n last turns begin: the user message that
// opens the oldest kept turn. A turn opens at a user message and holds everything the
// model answered with until the next one. The cut sits on a user message, never inside a
// turn. A wire that holds n turns or fewer keeps every turn and answers 0.
func turnStartsBack(wire []core.Message, n int) int {
	seen := 0
	for i := len(wire) - 1; i >= 0; i-- {
		if _, ok := wire[i].(core.User); !ok {
			continue
		}
		seen++
		if seen == n {
			// The nth user message from the end opens the oldest kept turn. Its own
			// index is the cut, so the turn is kept whole.
			return i
		}
	}
	// Fewer turns than n: every turn is kept.
	return 0
}

// turnEndsAfter answers the index right after the first n turns of the wire, counted from
// from: the cut where a kept start ends, always at a turn's opening or the end of the
// wire. A wire with fewer turns than n answers its own length.
func turnEndsAfter(wire []core.Message, from, n int) int {
	if n <= 0 {
		// No start is kept: the material begins where it always did.
		return from
	}
	seen := 0
	for i := from; i < len(wire); i++ {
		if _, ok := wire[i].(core.User); ok {
			seen++
			if seen == n {
				for j := i + 1; j < len(wire); j++ {
					if _, ok := wire[j].(core.User); ok {
						return j
					}
				}
				return len(wire)
			}
		}
	}
	return len(wire)
}

// materialEnd is where a compact's raw material stops: the retained tail, then the least
// valuable content inside that tail (the fold-first rule), clamped at the newest user
// message and at a pending turn (the never-compact law - a turn whose calls have not
// settled is never summarized away).
func (c *Compactor) materialEnd(ctx context.Context, wire []core.Message, keep int) int {
	end := turnStartsBack(wire, keep)
	if end < 0 {
		end = 0
	}
	if fold := c.tailFoldEnd(wire, end); fold > end {
		end = fold
	}
	if ledger := agent.YieldLedgerFromContext(ctx); ledger != nil {
		if sid := agent.SessionIDFromContext(ctx); sid != "" {
			if idx := agent.PendingAssistantIndex(wire, ledger.Pending(sid)); idx > 0 && idx < end {
				end = idx
			}
		}
	}
	return end
}

// tailFoldEnd walks the retained tail and answers where the fold stops once the least
// valuable content goes first: the last tool result above the size limit, or the last tool
// result that repeats one before it. Everything the walk takes sits older than the messages
// it keeps, so the newest turns never leave the tail before the cheapest content does. The
// walk stops at the newest user message: the live turn rides verbatim.
func (c *Compactor) tailFoldEnd(wire []core.Message, end int) int {
	limit := liveTurnStart(wire)
	if limit <= end {
		return end
	}
	calls := toolCallsByID(wire)
	seen := make(map[string]bool, 8)
	for i := 0; i < end; i++ {
		if sig := resultSignature(wire[i], calls); sig != "" {
			seen[sig] = true
		}
	}
	budget := c.foldTokenLimit()
	best := end
	for i := end; i < limit; i++ {
		tr, ok := wire[i].(core.ToolResult)
		if !ok {
			continue
		}
		sig := resultSignature(wire[i], calls)
		if sig != "" && seen[sig] {
			best = i + 1
		} else if agent.EstimateTextTokens(tr.Content) > budget {
			best = i + 1
		}
		if sig != "" {
			seen[sig] = true
		}
	}
	if best > end {
		best = wholeCallRows(wire, best, limit, end, callRowIndex(wire))
	}
	return best
}

// wholeCallRows moves a fold end forward over the rest of a call row the fold already
// took. A retained tail must never open on a tool result whose call row went into the
// summary, or the next request carries a tool_use_id no message names. A row that can
// only be completed by taking the live turn leaves the fold at its base end instead.
func wholeCallRows(wire []core.Message, best, limit, base int, rows map[string]int) int {
	for best < len(wire) {
		tr, ok := wire[best].(core.ToolResult)
		if !ok {
			return best
		}
		row, known := rows[tr.ToolCallID]
		if !known || row >= best {
			return best
		}
		next := best + 1
		for next < len(wire) {
			sibling, ok := wire[next].(core.ToolResult)
			if !ok {
				break
			}
			if r, known := rows[sibling.ToolCallID]; !known || r != row {
				break
			}
			next++
		}
		if next > limit {
			return base
		}
		best = next
	}
	return best
}

// foldTokenLimit is the size above which a tail result folds ahead of the tail: the same
// limit the entry guard files a result above, or the default when that guard is off.
func (c *Compactor) foldTokenLimit() int {
	if c.config.MaxToolResultTokens > 0 {
		return c.config.MaxToolResultTokens
	}
	return foldResultTokens
}

// liveTurnStart is where the turn in progress begins: the newest user message. Nothing from
// there on is raw material. A wire with no user message keeps its newest message verbatim.
func liveTurnStart(wire []core.Message) int {
	for i := len(wire) - 1; i >= 0; i-- {
		if _, ok := wire[i].(core.User); ok {
			return i
		}
	}
	return len(wire) - 1
}

// toolCallsByID indexes every tool call on the wire by its id. A result with no entry
// gets no signature, so only its size can judge it.
func toolCallsByID(wire []core.Message) map[string]core.ToolCall {
	calls := make(map[string]core.ToolCall, 8)
	for _, m := range wire {
		a, ok := m.(core.Assistant)
		if !ok {
			continue
		}
		for _, call := range a.ToolCalls {
			if call.ID != "" {
				calls[call.ID] = call
			}
		}
	}
	return calls
}

// callRowIndex maps a call id to the index of the assistant row that carries it: a result
// and its siblings are recognised as one row by the call rows they answer.
func callRowIndex(wire []core.Message) map[string]int {
	rows := make(map[string]int, 8)
	for i, m := range wire {
		a, ok := m.(core.Assistant)
		if !ok {
			continue
		}
		for _, call := range a.ToolCalls {
			if call.ID != "" {
				rows[call.ID] = i
			}
		}
	}
	return rows
}

// resultSignature is a duplicate read's whole identity: the tool, its canonical arguments
// and the result's content. The encoder sorts map keys at every level, so key order in the
// model's own JSON cannot make two signatures for one call. Empty means the terms cannot be
// proven for this result (no call row, or arguments the encoder rejects), so it is judged
// by size alone. A result the entry guard filed away is compared by its pointer text, which
// names the file and its size; two identical reads written to two files do not match,
// because their content never rides the wire.
func resultSignature(m core.Message, calls map[string]core.ToolCall) string {
	tr, ok := m.(core.ToolResult)
	if !ok {
		return ""
	}
	call, ok := calls[tr.ToolCallID]
	if !ok {
		return ""
	}
	args, err := json.Marshal(call.Arguments)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%s\x00%s\x00%x", call.Name, args, sha256.Sum256([]byte(tr.Content)))
}

// summaryBudget is what a summary may cost: the doctrine's 2K cap, never more than a
// quarter of the material it replaces (a summary that large is not a compact).
func summaryBudget(material int) int {
	budget := material / 4
	if budget > summaryBudgetTokens {
		budget = summaryBudgetTokens
	}
	return budget
}

// PlanCompact is the growth gate: the nudge decides (the context is over its budget), the
// gate paces (enough growth since the last compact), and the benefit floor guarantees the
// summary pays for itself. A session first seen already over budget is the mass bypass -
// it compacts at once instead of waiting for growth it will never survive.
func (c *Compactor) PlanCompact(ctx context.Context, req agent.CompactRequest) agent.CompactPlan {
	keep := c.keep(req.Keep)
	end := c.materialEnd(ctx, req.Wire, keep)
	if end <= req.LiveStart {
		return agent.CompactPlan{Why: "this conversation is all head and retained tail"}
	}
	forced := agent.CompactForced(ctx)
	if !c.config.Enabled {
		return agent.CompactPlan{Why: "compaction is off"}
	}
	// The gate reads the provider's count, the same number the chat shows. The material and
	// the benefit floor below stay on the estimate: they describe the fold, not the request.
	tokens := agent.ContextTokens(req.Wire)
	window := c.window()
	budget := c.config.BudgetWith(window)
	floor := MinBenefitTokens
	if fraction := int(float64(window) * minBenefitFraction); fraction > floor {
		floor = fraction
	}
	if budget > 0 && floor > budget {
		// The floor guards a compact; it can never exceed what a compact could recover.
		floor = budget
	}
	material := agent.EstimateTokens(req.Wire[req.LiveStart:end])
	benefit := material - summaryBudget(material)
	if benefit < floor {
		return agent.CompactPlan{Why: fmt.Sprintf("the compact would recover %d tokens, under the %d it must pay for", benefit, floor)}
	}
	if !forced {
		if tokens <= budget {
			return agent.CompactPlan{Why: "the context is under the token budget", Gate: c.gateWords("the context is under the token budget", req.Wire, agent.EstimateTokens(req.Wire), tokens, budget, window, 0, false)}
		}
		seen, base := c.note(ctx, tokens)
		if !seen {
			return agent.CompactPlan{Fire: true, Keep: keep}
		}
		pace := DefaultGrowthTokens
		if half := budget / 2; half > 0 && half < pace {
			pace = half
		}
		if tokens-base < pace {
			why := "growth since the last compact has not reached the pace"
			return agent.CompactPlan{Why: why, Gate: c.gateWords(why, req.Wire, agent.EstimateTokens(req.Wire), tokens, budget, window, tokens-base, true)}
		}
	}
	return agent.CompactPlan{Fire: true, Keep: keep}
}

// gateWords words one refusal of the growth gate for the log.
func (c *Compactor) gateWords(why string, wire []core.Message, estimate, tokens, budget, window, growth int, growthKnown bool) agent.CompactWords {
	return agent.CompactGateWords(why, estimate, providerCount(wire), budget, window, growth, growthKnown)
}

// providerCount is the newest run's own count on the wire, 0 when no run stamped one.
func providerCount(wire []core.Message) int {
	for i := len(wire) - 1; i >= 0; i-- {
		if a, ok := wire[i].(core.Assistant); ok && (a.PromptTokens > 0 || a.CompletionTokens > 0) {
			return a.PromptTokens + a.CompletionTokens
		}
	}
	return 0
}

// CompactNow summarizes the material a request covers and answers the summary plus the
// tail it left verbatim. The user trigger runs through here with the gate out of the way:
// an explicit compact outranks the nudge's veto. The live summaries the wire still shows
// are material too: a third compact folds them into its own summary, one level higher.
func (c *Compactor) CompactNow(ctx context.Context, req agent.CompactRequest) (agent.CompactAnswer, error) {
	if !c.config.Enabled {
		return agent.CompactAnswer{}, nil
	}
	start := req.LiveStart
	// The kept start and the kept tail hold the first and the last turns word for word. The
	// material is the middle between them.
	first := turnEndsAfter(req.Wire, start, c.keepFirst())
	// A fold that carries older summaries replaces their carriers: the kept start then ends
	// right after the opening request, before the first carrier, so the replaced carriers
	// leave the wire and the new summary stands alone. The material begins where it did.
	if len(agent.FoldMaterial(req.Wire)) > 0 {
		first = agent.HeadEnd(req.Wire)
	}
	end := c.materialEnd(ctx, req.Wire, c.keep(req.Keep))
	if end <= first {
		return agent.CompactAnswer{}, nil
	}
	summary, file, read, written, err := c.summarize(ctx, agent.FoldMaterial(req.Wire), req.Wire[first:end])
	if err != nil {
		return agent.CompactAnswer{}, fmt.Errorf("compactor: %w", err)
	}
	c.reset(ctx, agent.EstimateTokens(req.Wire[:first])+agent.SummaryTokens(summary)+agent.EstimateTokens(req.Wire[end:]))
	// The answer names the tail that is ACTUALLY retained: a pending turn can push it past
	// the configured keep, and the caller's span arithmetic must see the same number.
	return agent.CompactAnswer{Summary: summary, Keep: len(req.Wire) - end, First: first, ReadTokens: read, SummaryTokens: written, File: file}, nil
}

// Compact is the loop's automatic arm and its overflow emergency. The gate decides whether
// the proactive compact runs; a forced context (the provider already answered "overflow")
// skips it. The returned wire carries the summary at the TAIL, so the next request shares
// every byte before the carrier with the one that came before it.
func (c *Compactor) Compact(ctx context.Context, messages []core.Message) ([]core.Message, error) {
	req := agent.CompactRequest{Wire: messages, LiveStart: agent.LiveStart(messages), Keep: -1}
	plan := c.PlanCompact(ctx, req)
	if !plan.Fire {
		if plan.Gate.Log != "" {
			agent.EmitCompactNotice(ctx, plan.Gate)
		}
		return messages, nil
	}
	// The same start line the human's /compact logs: the count is measured here, on the
	// wire this compact is about to fold.
	base := agent.ContextTokens(messages)
	agent.EmitCompactNotice(ctx, agent.CompactStartWords(base))
	answer, err := c.CompactNow(ctx, agent.CompactRequest{Wire: messages, LiveStart: req.LiveStart, Keep: plan.Keep})
	if err != nil {
		// The automatic arm speaks the same four lines the human's /compact does: a compact
		// that failed the model's own request is not a silent turn.
		agent.EmitCompactNotice(ctx, agent.CompactFailedWords(err))
		return messages, err
	}
	if answer.Summary == "" {
		agent.EmitCompactNotice(ctx, agent.CompactSay(agent.CompactOutcome{
			Why: "the compactor had nothing to summarize (a short conversation, or compaction is off)",
		}))
		return messages, nil
	}
	end := len(messages) - answer.Keep
	if end < req.LiveStart {
		end = req.LiveStart
	}
	// The kept wire is what the spliced wire holds: the head, the carriers that stay live,
	// and the retained tail. The end number bills that estimate plus the summary's text.
	kept := make([]core.Message, 0, answer.First+2+answer.Keep)
	kept = append(kept, messages[:answer.First]...)
	kept = append(kept, messages[end:]...)
	before, after := agent.CompactNumbers(base, answer, kept)
	// The line the block shows rides the durable write too, so the reopened chat renders
	// the block it saw live instead of a second, thinner one.
	nums := agent.CompactNums{
		Before: before,
		After:  after,
		Text:   agent.CompactDoneLine(before, after, end-answer.First, answer.First, answer.Keep),
		File:   answer.File,
	}
	// A compact nobody can record is a compact the NEXT run pays for again. The in-memory
	// wire still goes back to the caller (the emergency shape), but the human hears the
	// failed words instead of a Done the durable history does not back.
	rec := agent.CompactRecorderFromContext(ctx)
	if rec == nil {
		agent.EmitCompactNotice(ctx, agent.CompactFailedWords(fmt.Errorf("no compact recorder: the summary would not survive this run")))
		return agent.CarrierWire(messages, answer.First, end, answer.Summary, 0, 0), nil
	}
	block, rerr := rec.RecordCompact(ctx, answer.Summary, answer.Keep, nums)
	if rerr != nil {
		agent.EmitCompactNotice(ctx, agent.CompactFailedWords(fmt.Errorf("record compact: %w", rerr)))
		return agent.CarrierWire(messages, answer.First, end, answer.Summary, 0, 0), nil
	}
	agent.EmitCompactNotice(ctx, agent.CompactSay(agent.CompactOutcome{
		Compacted: true,
		Rows:      end - req.LiveStart,
		Kept:      answer.Keep,
		Before:    before,
		After:     after,
		Block:     block.ID,
		Summary:   answer.Summary,
		File:      answer.File,
	}))
	return agent.CarrierWire(messages, answer.First, end, answer.Summary, block.From, block.To), nil
}

// note records the session's first sight and answers whether it was seen before.
func (c *Compactor) note(ctx context.Context, tokens int) (seen bool, baseline int) {
	session := agent.SessionIDFromContext(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.baseline == nil {
		c.baseline = make(map[string]int, 8)
	}
	base, ok := c.baseline[session]
	if !ok && len(c.baseline) >= baselineCap {
		// The gate is pacing, not truth: dropping the table costs one first sight per
		// session, which is exactly the mass bypass.
		c.baseline = make(map[string]int, 8)
	}
	if !ok {
		c.baseline[session] = tokens
	}
	return ok, base
}

// reset moves the session's baseline to the compacted size: growth is counted from the
// context the compact left behind.
func (c *Compactor) reset(ctx context.Context, tokens int) {
	session := agent.SessionIDFromContext(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.baseline == nil {
		c.baseline = make(map[string]int, 8)
	}
	if len(c.baseline) >= baselineCap {
		c.baseline = make(map[string]int, 8)
	}
	c.baseline[session] = tokens
}

// summaryInstruction is the summary doctrine: the one prompt a compact hands the model.
// The summary is the only thing that survives a compact, so the list below tells the model
// what must not be lost and what must not be spent. A rewrite that drops a KEEP or DROP
// class goes red in the tests, which search this text clause by clause.
const summaryInstruction = "Summarize the conversation below for a context compaction. " +
	"The summary is the only thing that survives a compaction; messages outside the ones below ride along verbatim, so everything below must be represented in the summary.\n" +
	"\n" +
	"Write a lean list, not a transcript.\n" +
	"\n" +
	"KEEP VERBATIM:\n" +
	"- file paths with line numbers\n" +
	"- function/type signatures and load-bearing code lines\n" +
	"- exact error strings\n" +
	"- decisions WITH their rationale\n" +
	"- exact values (names, ids, versions, flags)\n" +
	"- open tasks, and what blocks each one\n" +
	"- references to earlier turns by their position, so a later human can find the original\n" +
	"\n" +
	"DROP:\n" +
	"- verbose tool output and long logs once their result is captured\n" +
	"- duplicate reads of the same content\n" +
	"- dead-end exploration - but keep the LESSON of the dead end (what was tried and why it failed)\n" +
	"- commit lists and long lists of ids: keep the one id a later turn acts on, never the run of them\n" +
	"- greetings, screenshots and time-check turns\n" +
	"- descriptions of the system prompt: the model already receives it\n" +
	"\n" +
	"STRUCTURE: order the summary to match the conversation's chronology; one line per item; " +
	"no commentary about the summarization itself; output only the summary.\n" +
	"READING FOLDED FILES: read a folded file only when the summary is not enough for the next step, and never right after a compact. If the file is gone, say so instead of guessing.\n"

// foldInstruction is the extra paragraph a summary of summaries carries.
const foldInstruction = "EARLIER SUMMARIES: the summaries below fold into this one. They replaced older turns and will not ride the conversation again, so carry every load-bearing fact they hold into your summary.\n"

// foldedFileName is the pattern of a folded section inside the chat's own folder: folded-N.md,
// N counting the chat's folds from one.
const foldedFileName = "folded-%d.md"

// writeFoldedSection stores the turns a compact is about to fold in the chat's folder, so a
// later turn can read them back with the read tool it already has. O_EXCL picks the names,
// so parallel compacts never share a file and need no lock.
func writeFoldedSection(dir string, fold, middle []core.Message) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	n := foldedSectionCount(dir)
	for i := 0; i < 1000; i++ {
		path := filepath.Join(dir, fmt.Sprintf(foldedFileName, n))
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			n++
			continue
		}
		if err != nil {
			return "", err
		}
		_, werr := f.WriteString(renderFoldedSection(fold, middle))
		cerr := f.Close()
		if werr != nil {
			return "", werr
		}
		if cerr != nil {
			return "", cerr
		}
		return path, nil
	}
	return "", fmt.Errorf("no free folded file slot in %s", dir)
}

// foldedSectionCount returns one past the highest folded-N.md already in the folder, so the
// chat's first fold is folded-1.md.
func foldedSectionCount(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 1
	}
	highest := 0
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "folded-") || !strings.HasSuffix(name, ".md") {
			continue
		}
		if n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(name, "folded-"), ".md")); err == nil && n > highest {
			highest = n
		}
	}
	return highest + 1
}

// renderFoldedSection is the file a compact leaves behind: the earlier summaries it folds
// first, then the messages it summarized, in the order the chat held them. An assistant turn
// carries its calls too, so a folded tool row keeps the call that produced it.
func renderFoldedSection(fold, middle []core.Message) string {
	var b strings.Builder
	b.WriteString("# folded section\n\n")
	for _, m := range fold {
		b.WriteString("## [summary]\n\n")
		b.WriteString(agent.MessageText(m))
		b.WriteString("\n\n")
	}
	for _, m := range middle {
		b.WriteString("## [")
		switch v := m.(type) {
		case core.System:
			b.WriteString("system")
		case core.User:
			b.WriteString("user")
		case core.Assistant:
			b.WriteString("assistant")
			b.WriteString("]\n\n")
			b.WriteString(v.Content)
			b.WriteString(renderCalls(v.ToolCalls))
			b.WriteString("\n\n")
			continue
		case core.ToolResult:
			b.WriteString("tool")
		}
		b.WriteString("]\n\n")
		b.WriteString(agent.MessageText(m))
		b.WriteString("\n\n")
	}
	return b.String()
}

// renderCalls writes a folded assistant turn's tool calls, one per line.
func renderCalls(calls []core.ToolCall) string {
	if len(calls) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n")
	for _, call := range calls {
		args, err := json.Marshal(call.Arguments)
		if err != nil {
			args = []byte("{}")
		}
		fmt.Fprintf(&b, "tool call: %s %s\n", call.Name, args)
	}
	return b.String()
}

// foldedFilePointer names the written file to the summarizer and asks it to say where a
// detail a later turn needs came from - the path, and the turn of the file that holds it.
func foldedFilePointer(path string) string {
	return "FOLDED FILE: the messages below are also written to " + path + ", in their original order. " +
		"Name that path in the summary wherever a later turn may need a detail the summary only sketches, and say which turn of the file holds it.\n"
}

// discardFolded removes a folded file whose compact landed no summary: nothing in the chat
// would ever point at it.
func discardFolded(path string) {
	if path == "" {
		return
	}
	_ = os.Remove(path)
}

// summarize asks the model for a compact's summary and answers it with the folded section
// it wrote (empty when the chat has no folder, the write failed, or the summary never
// landed and the file was discarded), plus the model's own read and write counts.
func (c *Compactor) summarize(ctx context.Context, fold, middle []core.Message) (string, string, int, int, error) {
	instruction := summaryInstruction
	foldedPath := ""
	// The chat's folder comes from the run context (agent.ChatFilesDirFromContext): a chat
	// with no stored file has none, so nothing is written for it. A failed write is not a
	// failed compact - the summary still lands, without the pointer.
	if dir := agent.ChatFilesDirFromContext(ctx); dir != "" {
		if path, err := writeFoldedSection(dir, fold, middle); err == nil {
			foldedPath = path
			instruction += foldedFilePointer(path)
		}
	}
	if len(fold) > 0 {
		instruction += foldInstruction
	}
	var b strings.Builder
	b.WriteString(instruction)
	b.WriteString("\n")
	for _, m := range fold {
		b.WriteString("- [summary] ")
		b.WriteString(agent.MessageText(m))
		b.WriteString("\n")
	}
	for _, m := range middle {
		b.WriteString("- [")
		switch m.(type) {
		case core.System:
			b.WriteString("system")
		case core.User:
			b.WriteString("user")
		case core.Assistant:
			b.WriteString("assistant")
		case core.ToolResult:
			b.WriteString("tool")
		}
		b.WriteString("] ")
		b.WriteString(agent.MessageText(m))
		b.WriteString("\n")
	}

	prov, model := agent.ResolveModelSlot(c.provider, c.config.Model)
	if model != "" {
		prov = prov.WithModel(model)
	}

	events := prov.Stream(ctx, []core.Message{core.NewUser(b.String())}, nil)
	var summary strings.Builder
	var read, written int
	for ev := range events {
		switch e := ev.(type) {
		case core.ResponseChunk:
			summary.WriteString(e.Content)
		case core.StreamEnd:
			if e.FinishReason == "error" {
				discardFolded(foldedPath)
				return "", "", 0, 0, fmt.Errorf("summarize: %s", e.Error)
			}
			if e.PromptEvalCount != nil {
				read = *e.PromptEvalCount
			}
			if e.EvalCount != nil {
				written = *e.EvalCount
			}
		}
	}

	s := strings.TrimSpace(summary.String())
	if s == "" {
		discardFolded(foldedPath)
		return "", "", 0, 0, fmt.Errorf("summarize: empty summary")
	}
	// The reported prompt counts the instruction too. The human's "before" number is what
	// the compact read OF THE CONVERSATION, so the doctrine's own size comes off here -
	// never off the material, which is the part the number is about.
	if overhead := agent.EstimateTokens([]core.Message{core.NewUser(instruction)}); read > overhead {
		read -= overhead
	} else {
		read = 0
	}
	return s, foldedPath, read, written, nil
}
