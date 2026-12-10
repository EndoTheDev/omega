package agent

// sessioncompact.go: the context model. A session's context is tiered blocks; a compact
// appends a compress tool call and its result at the TAIL of the session and records the
// block they form. The provider wire is DERIVED from the blocks, so a provider replaying
// the history sees the bytes it already saw before the compact landed - the summary never
// rides a mid-stream system message (the two-carrier law). Both hosts (the CLI loop and
// the HTTP dispatch) derive and compact through this file, so the one thing a human reads
// cannot drift between surfaces.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/EndoTheDev/omega/core"
)

// ErrNoSessionContext: the store cannot hold a context block.
var ErrNoSessionContext = errors.New("session store has no session-context surface")

// CompactRequest is what a compact is asked to look at: the live wire, where the head ends
// (the first user message and every earlier carrier stay live), and how many trailing
// messages to retain verbatim (-1 = the compactor's configured default).
type CompactRequest struct {
	Wire      []core.Message
	LiveStart int
	Keep      int
}

// CompactPlan is the growth gate's answer for the automatic arm: whether to compact now,
// the tail to retain, and - when it refuses - the reason in one clause.
type CompactPlan struct {
	Fire bool
	Keep int
	Why  string
}

// CompactAnswer is what the summarizer produced: the summary text (empty = there was
// nothing to summarize) and the tail it left verbatim. ReadTokens and SummaryTokens are
// the model's OWN report of the call (prompt it read, completion it wrote); zero means the
// provider reported no usage and the caller falls back to the text estimate. SummaryTokens
// counts hidden thinking too, so the compact's arithmetic bills the summary's text, never
// this number: thinking never rides the next request.
type CompactAnswer struct {
	Summary       string
	Keep          int
	ReadTokens    int
	SummaryTokens int
}

// ContextCompactor is the compaction face a host resolves from the mounted capsules: the
// growth-gated plan for the automatic arm, the summary for whichever arm asked.
type ContextCompactor interface {
	PlanCompact(ctx context.Context, req CompactRequest) CompactPlan
	CompactNow(ctx context.Context, req CompactRequest) (CompactAnswer, error)
}

// SessionBlockStore is the context-block surface: the tier structure a session's wire is
// derived from, and the one append that grows it.
type SessionBlockStore interface {
	ContextBlocks(ctx context.Context, sessionID string) ([]core.ContextBlock, error)
	AppendCompact(ctx context.Context, sessionID string, req core.CompactWrite) (core.ContextBlock, error)
}

// ContextPlan is a session's live context with the stored row behind every message (0 for
// a synthesized row) and the block structure it was derived from.
type ContextPlan struct {
	Wire      []core.Message
	IDs       []int64
	Blocks    []core.ContextBlock
	LiveStart int
}

// CompactOutcome is what a compact actually did.
type CompactOutcome struct {
	Compacted bool
	Block     string // the block the compact recorded
	Carrier   string // the compress tool call that carries its summary
	Rows      int    // messages the compact removed from the live context
	Kept      int    // messages the next context keeps verbatim
	// Before is the token count the summarizer reported READING (the model's own number,
	// not a text estimate); After is the context the compact left behind: the summary it
	// wrote plus the retained tail and the opening head.
	Before int
	After  int
	Why    string // the refusal, when Compacted is false
}

// The four moments a compact shows a human. Start, Done and Failed are per compact;
// Skipped is a compact that decided there was nothing to fold.
const (
	CompactStateStart   = "start"
	CompactStateSkipped = "skipped"
	CompactStateDone    = "done"
	CompactStateFailed  = "failed"
)

// CompactWords is one compact's two lines: the chat line a human reads in the transcript
// and the log line an operator reads in omega.log. Both come from ONE decision
// (CompactSay), so the two surfaces cannot tell different stories.
type CompactWords struct {
	State string
	Text  string // the chat line
	Log   string // the log line
	// The numbers the two lines both quote; zero on start/skip/failed where none exist.
	Before int
	After  int
	Folded int
}

// CompactSay words a finished compact. Refusals that mean "too little to fold" say so;
// every other refusal carries its own reason.
func CompactSay(out CompactOutcome) CompactWords {
	if !out.Compacted {
		return CompactWords{
			State: CompactStateSkipped,
			Text:  "Skipped: " + compactSkipReason(out.Why),
			Log:   "compact: skipped, " + out.Why,
		}
	}
	return CompactWords{
		State: CompactStateDone,
		Text:  fmt.Sprintf("Done: from %d to %d tokens, %d messages folded", out.Before, out.After, out.Rows),
		Log: fmt.Sprintf("compact: done, from %d to %d tokens, %d messages folded, %d kept verbatim, block %s",
			out.Before, out.After, out.Rows, out.Kept, out.Block),
		Before: out.Before,
		After:  out.After,
		Folded: out.Rows,
	}
}

// CompactStartWords words the moment a compact begins, with the count the context held.
func CompactStartWords(before int) CompactWords {
	return CompactWords{
		State: CompactStateStart,
		Text:  "Compacting...",
		Log:   fmt.Sprintf("compact: start, %d tokens before", before),
	}
}

// CompactFailedWords words a compact whose summarizer (or store write) failed: the chat is
// unchanged, and the log keeps the reason.
func CompactFailedWords(err error) CompactWords {
	reason := "unknown error"
	if err != nil {
		reason = err.Error()
	}
	return CompactWords{
		State: CompactStateFailed,
		Text:  "Compacting failed, your chat is unchanged",
		Log:   "compact: failed, " + reason,
	}
}

// compactSkipReason shortens a refusal to the phrase a human reads. The three refusals
// that mean "nothing worth folding" share one wording; the rest speak for themselves.
func compactSkipReason(why string) string {
	switch why {
	case "this conversation has no messages yet",
		"the compactor had nothing to summarize (a short conversation, or compaction is off)",
		"nothing between the head and the retained tail to summarize",
		"this conversation is all head and retained tail":
		return "too little to compact"
	}
	if why == "" {
		return "nothing to compact"
	}
	return why
}

// CompactNoticeFunc receives every compact's words (the manual arm and the automatic one).
type CompactNoticeFunc func(CompactWords)

type compactNoticeKey struct{}

// WithCompactNotice installs the surface's compact notice sink: the run path installs the
// chat frame and the log line, the CLI prints both. No sink = no notice, never a panic.
func WithCompactNotice(ctx context.Context, fn CompactNoticeFunc) context.Context {
	if fn == nil {
		return ctx
	}
	return context.WithValue(ctx, compactNoticeKey{}, fn)
}

// EmitCompactNotice hands one compact's words to the installed sink, if any.
func EmitCompactNotice(ctx context.Context, words CompactWords) {
	if fn, ok := ctx.Value(compactNoticeKey{}).(CompactNoticeFunc); ok && fn != nil {
		fn(words)
	}
}

// CompactNumbers is the pair a finished compact reports, on ONE scale: the conversation's
// token count at the moment the compact started - the number the start line logged and the
// context counter shows. The delta is the compact's own move: the summarizer read the folded
// span (ReadTokens, or its text estimate when the provider reported no usage) and the span is
// replaced by the summary's TEXT - never the provider's completion count, which bills the
// hidden thinking that no provider ever puts on the next request. The retained messages, the
// opening head and the summarizer's instruction therefore cancel out of the delta, so "from X
// to Y" measures the same conversation the start line named.
func CompactNumbers(base int, answer CompactAnswer, material []core.Message) (before, after int) {
	if base < 0 {
		base = 0
	}
	read := answer.ReadTokens
	if read <= 0 {
		read = EstimateTokens(material)
	}
	written := SummaryTokens(answer.Summary)
	after = base - read + written
	if after < 0 {
		after = 0
	}
	return base, after
}

// EphBlockStore is the unsaved chat's context surface: the same block structure the store
// keeps, held in server memory and gone when the chat closes. A host that offers it lets
// an ephemeral session compact; a host without it keeps the old refusal.
type EphBlockStore interface {
	EphPlan(ctx context.Context, sessionID string) (ContextPlan, bool)
	AppendEphCompact(ctx context.Context, sessionID string, req core.CompactWrite) (core.ContextBlock, error)
}

// PlanContext derives a session's provider-facing context together with the store rows
// behind it. A store that cannot hold blocks serves the legacy boundary shape, and a
// session with neither serves its whole active path.
func PlanContext(ctx context.Context, store StoreProvider, sessionID string) (ContextPlan, error) {
	sess, err := store.GetSession(ctx, sessionID)
	if err != nil {
		return ContextPlan{}, err
	}
	view, err := store.GetActiveView(ctx, sessionID)
	if err != nil {
		return ContextPlan{}, err
	}
	return planFromRows(view.Path, contextBlocksOf(ctx, store, sessionID), sess), nil
}

// SessionContext assembles a session's provider-facing history. A host that sends history
// itself (the CLI loop) must send THIS.
func SessionContext(ctx context.Context, store StoreProvider, sessionID string) ([]core.Message, error) {
	plan, err := PlanContext(ctx, store, sessionID)
	if err != nil {
		return nil, err
	}
	return plan.Wire, nil
}

// DeriveWire is the provider-facing context of an active path. With blocks the wire is the
// first user message, every compact carrier in order, then the live rows after the last
// compact - nothing before a carrier ever changes bytes. Without blocks a session keeps
// the legacy shape (its boundary plus a summary head), so old conversations read exactly
// as they always did until a carrier replaces them.
func DeriveWire(rows []core.StoredMessage, blocks []core.ContextBlock, sess core.Session) []core.Message {
	return planFromRows(rows, blocks, sess).Wire
}

// PlanRows is the same derivation for a host that holds its rows itself (an unsaved chat's
// in-memory conversation): the plan a compact needs, with the ids and the head boundary.
func PlanRows(rows []core.StoredMessage, blocks []core.ContextBlock, sess core.Session) ContextPlan {
	return planFromRows(rows, blocks, sess)
}

// CarryCompacts maps an unsaved chat's compacts onto the rows a LATER save writes: renames
// answers the new id of each old row, and each block's span follows the rename. The summary
// rides the carrier row itself, so nothing but the rows and the blocks is needed.
//
// The save writes CarryRows, never the carrier pair: AppendCompact re-creates the pair under
// the saved ids, and a pair written twice would replay the summary twice.
func CarryCompacts(rows []core.StoredMessage, blocks []core.ContextBlock, renamed func(int64) int64) []core.CompactWrite {
	if renamed == nil {
		return nil
	}
	summaryOf := make(map[int64]string, len(rows))
	for _, sm := range rows {
		if carrier, ok := sm.Message.(core.ToolResult); ok {
			summaryOf[sm.ID] = carrier.Content
		}
	}
	out := make([]core.CompactWrite, 0, len(blocks))
	for _, b := range blocks {
		summary, ok := summaryOf[b.Carrier]
		if !ok || summary == "" {
			continue // a block whose carrier is not in the rows had nothing to carry
		}
		out = append(out, core.CompactWrite{
			Summary: summary,
			From:    renamed(b.From),
			To:      renamed(b.To),
			Keep:    renamed(b.Keep),
			Tier:    b.Tier,
			Before:  b.Before,
			After:   b.After,
			Sources: b.Sources,
		})
	}
	return out
}

// CarryRows is the row set a save writes for an unsaved chat: every row except the carrier
// pair each block names. AppendCompact writes that pair again under the saved ids.
func CarryRows(rows []core.StoredMessage, blocks []core.ContextBlock) []core.StoredMessage {
	if len(blocks) == 0 {
		return append([]core.StoredMessage(nil), rows...)
	}
	carrier := make(map[int64]bool, 2*len(blocks))
	for _, b := range blocks {
		if b.Call != 0 {
			carrier[b.Call] = true
		}
		if b.Carrier != 0 {
			carrier[b.Carrier] = true
		}
	}
	out := make([]core.StoredMessage, 0, len(rows))
	for _, sm := range rows {
		if carrier[sm.ID] {
			continue
		}
		out = append(out, sm)
	}
	return out
}

// contextBlocksOf is the block read, tolerant of a store without the surface.
func contextBlocksOf(ctx context.Context, store StoreProvider, sessionID string) []core.ContextBlock {
	blocks, ok := store.(SessionBlockStore)
	if !ok {
		return nil
	}
	out, err := blocks.ContextBlocks(ctx, sessionID)
	if err != nil {
		return nil
	}
	return out
}

// planFromRows is DeriveWire with the ids and the head boundary a compact needs.
func planFromRows(rows []core.StoredMessage, blocks []core.ContextBlock, sess core.Session) ContextPlan {
	if len(blocks) == 0 && sess.ContextSummary == "" && sess.ContextStart == "" {
		return ContextPlan{Wire: StoredMessages(rows), IDs: rowIDs(rows), LiveStart: 0}.withLiveStart()
	}
	if len(blocks) == 0 {
		plan := ContextPlan{Blocks: blocks}
		plan.Wire = append(plan.Wire, CompactSummaryPrefix(sess.ContextSummary)...)
		for range plan.Wire {
			plan.IDs = append(plan.IDs, 0)
		}
		for _, sm := range CompactPath(rows, sess.ContextStart) {
			plan.Wire = append(plan.Wire, sm.Message)
			plan.IDs = append(plan.IDs, sm.ID)
		}
		return plan.withLiveStart()
	}
	wire, ids, applied := deriveFromBlocks(rows, blocks)
	return ContextPlan{Wire: wire, IDs: ids, Blocks: applied}.withLiveStart()
}

// deriveFromBlocks is the block derivation: first user message, then every carrier in
// compact order, then the rows the last compact left live. Only the blocks the handed rows
// can carry apply; with none of them the rows replay whole (a fork or a retry at a row that
// predates the compact hands a truncated path, and its block summarizes rows the branch
// never saw).
func deriveFromBlocks(rows []core.StoredMessage, blocks []core.ContextBlock) ([]core.Message, []int64, []core.ContextBlock) {
	byID := make(map[int64]core.StoredMessage, len(rows))
	for _, sm := range rows {
		byID[sm.ID] = sm
	}
	blocks = coveredBlocks(rows, blocks, byID)
	if len(blocks) == 0 {
		return StoredMessages(rows), rowIDs(rows), nil
	}
	carrier := make(map[int64]bool, 2*len(blocks))
	for _, b := range blocks {
		if b.Call != 0 {
			carrier[b.Call] = true
		}
		if b.Carrier != 0 {
			carrier[b.Carrier] = true
		}
	}
	var wire []core.Message
	var ids []int64
	add := func(id int64, msg core.Message) {
		wire = append(wire, msg)
		ids = append(ids, id)
	}
	var firstUser int64
	for _, sm := range rows {
		if _, ok := sm.Message.(core.User); ok {
			firstUser = sm.ID
			add(sm.ID, sm.Message)
			break
		}
	}
	for _, b := range blocks {
		for _, id := range []int64{b.Call, b.Carrier} {
			if id == 0 {
				continue
			}
			if sm, ok := byID[id]; ok {
				add(id, sm.Message)
			}
		}
	}
	last := blocks[len(blocks)-1]
	for _, sm := range rows {
		if carrier[sm.ID] || (firstUser != 0 && sm.ID == firstUser) {
			continue
		}
		if last.Keep > 0 {
			if sm.ID < last.Keep {
				continue
			}
		} else if sm.ID <= last.To {
			continue
		}
		add(sm.ID, sm.Message)
	}
	return wire, ids, blocks
}

// coveredBlocks keeps the blocks a row set can carry: the block's span must end inside the
// rows, and both carrier rows must be in them. A truncated view predates the compact, so
// its block is dropped and the branch replays its own rows rather than a cut that would
// leave it with nothing.
func coveredBlocks(rows []core.StoredMessage, blocks []core.ContextBlock, byID map[int64]core.StoredMessage) []core.ContextBlock {
	if len(rows) == 0 {
		return nil
	}
	var last int64
	for _, sm := range rows {
		if sm.ID > last {
			last = sm.ID
		}
	}
	out := make([]core.ContextBlock, 0, len(blocks))
	for _, b := range blocks {
		if b.To > last {
			continue
		}
		if b.Call != 0 {
			if _, ok := byID[b.Call]; !ok {
				continue
			}
		}
		if b.Carrier != 0 {
			if _, ok := byID[b.Carrier]; !ok {
				continue
			}
		}
		out = append(out, b)
	}
	return out
}

// withLiveStart stamps where the head ends: the first user message and every compress
// carrier that follows it are never raw material.
func (p ContextPlan) withLiveStart() ContextPlan {
	p.LiveStart = liveStart(p.Wire)
	return p
}

// LiveStart is the index in a provider wire where a compact's raw material may begin.
func LiveStart(wire []core.Message) int { return liveStart(wire) }

// liveStart is the index of the first message a compact may take: right after the first
// user message and every carrier pair that follows it.
func liveStart(wire []core.Message) int {
	head := -1
	for i, m := range wire {
		if _, ok := m.(core.User); ok {
			head = i
			break
		}
	}
	i := 0
	if head >= 0 {
		i = head + 1
	}
	for i+1 < len(wire) && IsCarrierCall(wire[i]) && IsCarrierResult(wire[i+1]) {
		i += 2
	}
	return i
}

// IsCarrierCall reports a compact's compress tool call.
func IsCarrierCall(msg core.Message) bool {
	a, ok := msg.(core.Assistant)
	if !ok || a.Content != "" {
		return false
	}
	return len(a.ToolCalls) == 1 && a.ToolCalls[0].Name == core.CompressToolName
}

// IsCarrierResult reports a compact's summary carrier: the tool result answering the
// compress call.
func IsCarrierResult(msg core.Message) bool {
	tr, ok := msg.(core.ToolResult)
	if !ok || tr.IsError {
		return false
	}
	return strings.HasPrefix(tr.ToolCallID, core.CompressToolName+"-")
}

// CarrierMessages builds the pair a compact appends: the compress call and its result.
func CarrierMessages(summary string, from, to int64) (core.Assistant, core.ToolResult) {
	callID := fmt.Sprintf("%s-%s-%s", core.CompressToolName, core.MsgID(from), core.MsgID(to))
	call := core.NewAssistant("")
	call.ToolCalls = []core.ToolCall{{
		ID:   callID,
		Name: core.CompressToolName,
		Arguments: map[string]any{
			"from":     core.MsgID(from),
			"to":       core.MsgID(to),
			"messages": to - from + 1,
		},
	}}
	return call, core.NewToolResult(summary, callID, false)
}

// CarrierWire is the wire after a compact: the head, the carrier pair, then the retained
// tail. It is what an in-run compact hands back to the loop; the store's derivation lands
// on the same shape.
func CarrierWire(wire []core.Message, start, end int, summary string, from, to int64) []core.Message {
	call, result := CarrierMessages(summary, from, to)
	out := make([]core.Message, 0, len(wire)-(end-start)+2)
	out = append(out, wire[:start]...)
	out = append(out, call, result)
	return append(out, wire[end:]...)
}

// CompactSpan maps "retain the last keep live messages" onto stored row ids: From is the
// first row the summary replaces, To the last row that existed when the compact landed,
// Keep the first row the context keeps verbatim (0 = it keeps no tail).
func CompactSpan(plan ContextPlan, keep int) (from, to, keepID int64, rows int, ok bool) {
	n := len(plan.Wire)
	if keep < 0 {
		keep = 0
	}
	if keep > n {
		keep = n
	}
	end := n - keep
	start := plan.LiveStart
	if end <= start {
		return 0, 0, 0, 0, false
	}
	for _, id := range plan.IDs[start:end] {
		if id > 0 {
			from = id
			break
		}
	}
	for i := len(plan.IDs) - 1; i >= 0; i-- {
		if plan.IDs[i] > 0 {
			to = plan.IDs[i]
			break
		}
	}
	if from == 0 || to == 0 || to < from {
		return 0, 0, 0, 0, false
	}
	if keep > 0 {
		for _, id := range plan.IDs[end:] {
			if id > 0 {
				keepID = id
				break
			}
		}
		if keepID == 0 || keepID <= from {
			return 0, 0, 0, 0, false
		}
	}
	return from, to, keepID, end - start, true
}

// CompactSession compacts a session because a human asked (/compact). The session
// PERSISTS - a compact moves the context, it never starts a new conversation. Nothing is
// written when there is no summary to write: a boundary that drops the middle and keeps
// nothing in its place is worse than no compact at all.
func CompactSession(ctx context.Context, store StoreProvider, compactor ContextCompactor, sessionID string) (CompactOutcome, error) {
	return compactSessionKeep(ctx, store, nil, compactor, sessionID, -1, 0)
}

// CompactSessionWithEph is CompactSession for a host that also holds an unsaved chat
// registry: an `eph-` id compacts IN MEMORY there instead of being refused.
func CompactSessionWithEph(ctx context.Context, store StoreProvider, eph EphBlockStore, compactor ContextCompactor, sessionID string) (CompactOutcome, error) {
	return compactSessionKeep(ctx, store, eph, compactor, sessionID, -1, 0)
}

// CompactSessionAt is CompactSessionWithEph with the host's own "before" count: the number
// its start line already logged (the same one the context counter shows), so the done line's
// X and the start line cannot disagree. baseline <= 0 measures the wire here.
func CompactSessionAt(ctx context.Context, store StoreProvider, eph EphBlockStore, compactor ContextCompactor, sessionID string, baseline int) (CompactOutcome, error) {
	return compactSessionKeep(ctx, store, eph, compactor, sessionID, -1, baseline)
}

// CompactSessionKeep is CompactSession with the retained tail forced (keep >= 0): /new on
// a machinery-owned conversation keeps one row as a foothold, never zero.
func CompactSessionKeep(ctx context.Context, store StoreProvider, compactor ContextCompactor, sessionID string, keep int) (CompactOutcome, error) {
	return compactSessionKeep(ctx, store, nil, compactor, sessionID, keep, 0)
}

func compactSessionKeep(ctx context.Context, store StoreProvider, eph EphBlockStore, compactor ContextCompactor, sessionID string, keep, baseline int) (CompactOutcome, error) {
	if sessionID == "" {
		return CompactOutcome{Why: "no session is bound to this chat yet"}, nil
	}
	var plan ContextPlan
	var appendCompact func(core.CompactWrite) (core.ContextBlock, error)
	switch {
	case IsEphemeralID(sessionID):
		// An unsaved chat compacts in MEMORY: its blocks live in the server's record and
		// vanish with the chat, exactly like the messages they summarize.
		if eph == nil {
			return CompactOutcome{Why: "this chat isn't saved yet"}, nil
		}
		p, found := eph.EphPlan(ctx, sessionID)
		if !found {
			return CompactOutcome{Why: "this chat isn't saved yet"}, nil
		}
		plan = p
		appendCompact = func(req core.CompactWrite) (core.ContextBlock, error) {
			return eph.AppendEphCompact(ctx, sessionID, req)
		}
	default:
		if store == nil {
			return CompactOutcome{}, ErrNoSessionContext
		}
		blocks, ok := store.(SessionBlockStore)
		if !ok {
			return CompactOutcome{}, ErrNoSessionContext
		}
		p, err := PlanContext(ctx, store, sessionID)
		if err != nil {
			return CompactOutcome{}, err
		}
		plan = p
		appendCompact = func(req core.CompactWrite) (core.ContextBlock, error) {
			return blocks.AppendCompact(ctx, sessionID, req)
		}
	}
	if len(plan.Wire) == 0 {
		return CompactOutcome{Why: "this conversation has no messages yet"}, nil
	}
	if compactor == nil {
		return CompactOutcome{Why: "the compaction module is not mounted"}, nil
	}
	answer, err := compactor.CompactNow(ctx, CompactRequest{Wire: plan.Wire, LiveStart: plan.LiveStart, Keep: keep})
	if err != nil {
		return CompactOutcome{}, err
	}
	if answer.Summary == "" {
		return CompactOutcome{Why: "the compactor had nothing to summarize (a short conversation, or compaction is off)"}, nil
	}
	if keep < 0 {
		keep = answer.Keep
	}
	from, to, keepID, rows, ok := CompactSpan(plan, keep)
	if !ok {
		return CompactOutcome{Why: "nothing between the head and the retained tail to summarize"}, nil
	}
	tailStart := len(plan.Wire) - keep
	if tailStart < 0 {
		tailStart = 0
	}
	// The "before" count is measured on the wire this compact is about to fold, at the
	// moment of compacting. A host that already logged that count hands it over so both
	// lines quote one number; without one the same measure runs here.
	if baseline <= 0 {
		baseline = ContextTokens(plan.Wire)
	}
	before, after := CompactNumbers(baseline, answer, plan.Wire[plan.LiveStart:tailStart])
	block, err := appendCompact(core.CompactWrite{
		Summary: answer.Summary,
		From:    from,
		To:      to,
		Keep:    keepID,
		Tier:    1,
		Before:  before,
		After:   after,
	})
	if err != nil {
		return CompactOutcome{}, err
	}
	return CompactOutcome{
		Compacted: true,
		Block:     block.ID,
		Carrier:   fmt.Sprintf("%s-%d", core.CompressToolName, block.Call),
		Rows:      rows,
		Kept:      len(plan.Wire) - plan.LiveStart - rows,
		Before:    before,
		After:     after,
	}, nil
}

// CompactLine is the one wording of a compact's answer: the compact's real numbers, or the
// real refusal. Hosts print this verbatim - never a hand-rolled variant.
func CompactLine(out CompactOutcome) string {
	return CompactSay(out).Text
}

// CompactPath cuts the active path at a legacy compacted conversation's context boundary.
func CompactPath(path []core.StoredMessage, start string) []core.StoredMessage {
	if start == "" {
		return path
	}
	for i, sm := range path {
		if core.MsgID(sm.ID) == start {
			return path[i:]
		}
	}
	return path
}

// CompactSummaryPrefix heads a legacy compacted conversation's context with its summary.
func CompactSummaryPrefix(summary string) []core.Message {
	if summary == "" {
		return nil
	}
	return []core.Message{core.NewSystem(core.ContextCompactPrefix + summary + core.ContextCompactSuffix)}
}

// StoredMessages strips a tree view down to plain provider context.
func StoredMessages(path []core.StoredMessage) []core.Message {
	out := make([]core.Message, 0, len(path))
	for _, sm := range path {
		out = append(out, sm.Message)
	}
	return out
}

// rowIDs is the store row behind each message, in the same order.
func rowIDs(path []core.StoredMessage) []int64 {
	out := make([]int64, 0, len(path))
	for _, sm := range path {
		out = append(out, sm.ID)
	}
	return out
}
