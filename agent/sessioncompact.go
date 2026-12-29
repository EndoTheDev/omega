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
	"strconv"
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
// the tail to retain, and - when it refuses - the reason in one clause. Gate carries the
// refusal's log line with its numbers, empty when the plan fires.
type CompactPlan struct {
	Fire bool
	Keep int
	Why  string
	Gate CompactWords
}

// CompactAnswer is what the summarizer produced: the summary text (empty = there was
// nothing to summarize) and the tail it left verbatim. ReadTokens and SummaryTokens are
// the model's OWN report of the call (prompt it read, completion it wrote); zero means the
// provider reported no usage. SummaryTokens counts hidden thinking too, so the compact's
// arithmetic bills the summary's text, never this number: thinking never rides the next
// request. File is the folded section this compact wrote, empty when it wrote none.
type CompactAnswer struct {
	Summary       string
	Keep          int
	First         int
	ReadTokens    int
	SummaryTokens int
	File          string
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
	First     int    // messages kept at the start of the chat, before the summary
	Summary   string // the text the compact wrote, shown when the block is opened
	File      string // the folded section it wrote, empty when it wrote none
	// Before is the conversation's token count when the compact started (the number the
	// start line logged); After is the estimate of what the fold leaves in place - the head,
	// the live carriers and the retained tail - plus the summary's own text.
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
	// The done moment's opened block: the summary the compact wrote, and the folded file
	// it left behind (empty when there is none). Both ride the notice to the chat.
	Summary string
	File    string
}

// CompactGateWords words the automatic arm's refusal: the gate's reason with the numbers it
// decided on. Provider is the newest run's own count on the wire, 0 when the wire carries
// none. Growth is the tokens added since the last compact; growthKnown false omits it, for
// a refusal decided before the gate looked at the session's baseline.
// The line goes to the log only: the chat stays as it was for a gate that stayed silent.
func CompactGateWords(why string, estimate, provider, budget, window, growth int, growthKnown bool) CompactWords {
	nums := fmt.Sprintf("estimate %d, provider %d, budget %d, window %d",
		estimate, provider, budget, window)
	if growthKnown {
		nums += fmt.Sprintf(", growth %d", growth)
	}
	return CompactWords{
		State: CompactStateSkipped,
		Text:  "",
		Log:   "compact: skipped, " + why + " (" + nums + ")",
	}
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
		State:   CompactStateDone,
		Text:    CompactDoneLine(out.Before, out.After, out.Rows, out.First, out.Kept),
		Log:     fmt.Sprintf("compact: done, from %d to %d tokens, %d rows folded, %d kept at the start, %d kept verbatim, block %s", out.Before, out.After, out.Rows, out.First, out.Kept, out.Block),
		Before:  out.Before,
		After:   out.After,
		Folded:  out.Rows,
		Summary: out.Summary,
		File:    out.File,
	}
}

// CompactDoneLine words the done moment's chat line. The two ends are different measures on
// purpose - the start is the count the start line logged, the end is the estimate of what the
// fold left in place - so the line says "about" on both; a value of a thousand or more is
// rounded to the nearest hundred, a smaller one is printed exactly. first is the row count
// kept at the start of the chat; kept is the row count kept at its end.
func CompactDoneLine(before, after, folded, first, kept int) string {
	return fmt.Sprintf("Done: from about %s to about %s tokens, %d rows folded, %d kept at the start, %d kept unchanged.",
		compactTokenWord(before), compactTokenWord(after), folded, first, kept)
}

// compactTokenWord renders one estimate as a human reads it.
func compactTokenWord(n int) string {
	if n < 0 {
		n = 0
	}
	if n >= 1000 {
		n = (n + 50) / 100 * 100
	}
	return strconv.Itoa(n)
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

// CompactNumbers is the pair a finished compact reports, and its two ends sit on two
// measures on purpose. The start is the count the start line logged: the context counter's
// number, provider usage when the wire carries a stamp and the text estimate otherwise. The
// end is what the kept wire - the head, the live carriers and the retained tail, the wire
// the compact leaves in place - costs on that text estimate, plus the summary's own text;
// that is the number the context route reports once the compact has landed. Subtracting the
// folded span from the start mixed the measures, so a stamped chat ended far off the route
// and a compact that folded most of the chat fell to zero. The summarizer's read count never
// enters this arithmetic: it also bills the retained tail and its own instruction.
func CompactNumbers(base int, answer CompactAnswer, kept []core.Message) (before, after int) {
	if base < 0 {
		base = 0
	}
	after = EstimateTokens(kept) + SummaryTokens(answer.Summary)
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
	wire, ids, applied := deriveFromBlocks(rows, blocks, keepFirstOf(sess))
	return ContextPlan{Wire: wire, IDs: ids, Blocks: applied}.withLiveStart()
}

// DefaultKeepFirst is the kept start for a derivation that holds no compactor: the
// product default, so a wire built outside a compact keeps the same turns a compact
// with the default would.
const DefaultKeepFirst = 3

// keepFirstOf answers the kept start for a session row. A row carries no compaction
// config, so the product default stands in.
func keepFirstOf(core.Session) int { return DefaultKeepFirst }

// deriveFromBlocks is the block derivation: first user message, then every carrier in
// compact order, then the rows the last compact left live. Only the blocks the handed rows
// can carry apply; with none of them the rows replay whole (a fork or a retry at a row that
// predates the compact hands a truncated path, and its block summarizes rows the branch
// never saw).
func deriveFromBlocks(rows []core.StoredMessage, blocks []core.ContextBlock, keepFirst int) ([]core.Message, []int64, []core.ContextBlock) {
	byID := make(map[int64]core.StoredMessage, len(rows))
	for _, sm := range rows {
		byID[sm.ID] = sm
	}
	blocks = coveredBlocks(rows, blocks, byID)
	if len(blocks) == 0 {
		return StoredMessages(rows), rowIDs(rows), nil
	}
	// A fold replaces the older summaries it carries: their carriers stop riding the wire,
	// while their rows stay stored. Only a folder the rows can carry does the hiding, so a
	// truncated branch keeps the summaries its own path still holds.
	folded := make(map[string]bool, len(blocks))
	for _, b := range blocks {
		for _, s := range b.Sources {
			folded[s] = true
		}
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
	keptTurns := 0
	keptRows := make(map[int64]bool, 8)
	for _, sm := range rows {
		if _, ok := sm.Message.(core.User); !ok {
			continue
		}
		keptTurns++
		keptRows[sm.ID] = true
		add(sm.ID, sm.Message)
		if keptTurns == keepFirst {
			break
		}
	}
	for _, b := range blocks {
		if b.ID != "" && folded[b.ID] {
			continue
		}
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
		if carrier[sm.ID] || keptRows[sm.ID] {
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

// HeadEnd is the index right after the wire's opening head: the first user message. A fold
// replaces the carrier pairs that follow the head, so the wire it leaves splices from here.
func HeadEnd(wire []core.Message) int {
	for i, m := range wire {
		if _, ok := m.(core.User); ok {
			return i + 1
		}
	}
	return 0
}

// FoldMaterial is the live summaries a compact folds into its own: the carrier results
// between the head and the live rows, oldest first. Two of them mean the new summary
// carries them forward at one level higher, exactly as core.FoldTarget decides from the
// blocks; fewer mean nothing folds. The summaries ride the wire as messages, so the
// summarizer reads the same text the model read.
func FoldMaterial(wire []core.Message) []core.Message {
	var out []core.Message
	// The kept start can hold the first turns ahead of the carriers, so the walk passes
	// over plain rows until it meets the first carrier pair.
	i := HeadEnd(wire)
	for i+1 < len(wire) && !IsCarrierCall(wire[i]) {
		i++
	}
	for ; i+1 < len(wire) && IsCarrierCall(wire[i]) && IsCarrierResult(wire[i+1]); i += 2 {
		out = append(out, wire[i+1])
	}
	if len(out) < 2 {
		return nil
	}
	return out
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

// CarrierWire is the wire after a compact: the kept start up to first, the carrier pair
// for the summary, then the retained tail from end. It is what an in-run compact hands
// back to the loop; the store's derivation lands on the same shape.
func CarrierWire(wire []core.Message, first, end int, summary string, from, to int64) []core.Message {
	call, result := CarrierMessages(summary, from, to)
	out := make([]core.Message, 0, len(wire)-(end-first)+2)
	out = append(out, wire[:first]...)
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

// CompactSessionAt compacts a session because a human asked (/compact), with the host's own
// "before" count: the number its start line already logged (the same one the context counter
// shows), so the done line's X and the start line cannot disagree. baseline <= 0 measures the
// wire here. The session PERSISTS - a compact moves the context, it never starts a new
// conversation. Nothing is written when there is no summary to write: a boundary that drops
// the middle and keeps nothing in its place is worse than no compact at all.
func CompactSessionAt(ctx context.Context, store StoreProvider, eph EphBlockStore, compactor ContextCompactor, sessionID string, baseline int) (CompactOutcome, error) {
	return compactSessionKeep(ctx, store, eph, compactor, sessionID, -1, baseline)
}

// CompactSessionKeep is CompactSessionAt with the retained tail forced (keep >= 0): /new on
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
	// The tier and the folded sources ride this same append as block data: the summary a
	// third compact writes lands one level higher and names the live summaries it carries,
	// so the next derivation shows one carrier where the chat used to show two.
	tier, sources := core.FoldTarget(plan.Blocks)
	// The kept wire is what the derived context holds once this block lands: the kept start,
	// the carriers that stay live, and the retained tail. A fold collapses the older carrier
	// pairs into the new one, so they leave the wire and stop counting here.
	// The kept start is the answer's, the same number the compactor's own arm keeps, so the
	// two arms of a compact agree on what the wire holds.
	first := answer.First
	keptWire := make([]core.Message, 0, first+keep)
	keptWire = append(keptWire, plan.Wire[:first]...)
	keptWire = append(keptWire, plan.Wire[tailStart:]...)
	before, after := CompactNumbers(baseline, answer, keptWire)
	kept := len(plan.Wire) - plan.LiveStart - rows
	line := CompactDoneLine(before, after, rows, first, kept)
	block, err := appendCompact(core.CompactWrite{
		Summary: answer.Summary,
		From:    from,
		To:      to,
		Keep:    keepID,
		Tier:    tier,
		Before:  before,
		After:   after,
		Sources: sources,
		// The line and the folded file ride the durable carrier too: a reload renders the
		// same block from the stored pair, never a second, thinner one.
		Text: line,
		File: answer.File,
	})
	if err != nil {
		return CompactOutcome{}, err
	}
	return CompactOutcome{
		Compacted: true,
		Block:     block.ID,
		Carrier:   fmt.Sprintf("%s-%d", core.CompressToolName, block.Call),
		Rows:      rows,
		First:     first,
		Kept:      kept,
		Before:    before,
		After:     after,
		Summary:   answer.Summary,
		File:      answer.File,
	}, nil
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
