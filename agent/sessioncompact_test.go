package agent

// sessioncompact_test.go: the context model's pins. A compact appends a compress call and
// its result at the TAIL; the wire is derived from the blocks; nothing before the carrier
// changes bytes. One implementation, one wording, both hosts.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/core"
)

// compactStore is the session shape a compact needs: a session row, an active path, the
// blocks already recorded, and a recorder for the append. A refusal must write NOTHING, so
// every test can prove that from writes.
type compactStore struct {
	fakeStore
	row    core.Session
	path   []core.StoredMessage
	blocks []core.ContextBlock
	writes []core.CompactWrite
}

func (s *compactStore) GetSession(context.Context, string) (core.Session, error) { return s.row, nil }
func (s *compactStore) GetActiveView(context.Context, string) (core.ActiveView, error) {
	return core.ActiveView{Path: s.path}, nil
}
func (s *compactStore) ContextBlocks(context.Context, string) ([]core.ContextBlock, error) {
	return s.blocks, nil
}
func (s *compactStore) AppendCompact(_ context.Context, _ string, req core.CompactWrite) (core.ContextBlock, error) {
	call := int64(100 + 2*len(s.writes))
	s.writes = append(s.writes, req)
	callMsg, resultMsg := CarrierMessages(req.Summary, req.From, req.To)
	block := core.ContextBlock{
		ID: fmt.Sprintf("blk-%d", call), Tier: req.Tier, From: req.From, To: req.To,
		Keep: req.Keep, Call: call, Carrier: call + 1, Sources: req.Sources,
		// Poisoned numbers: the outcome must come from its own reads, never from here.
		Before: 4242, After: 7,
	}
	s.path = append(s.path,
		core.StoredMessage{ID: call, Message: callMsg},
		core.StoredMessage{ID: call + 1, Message: resultMsg},
	)
	s.blocks = append(s.blocks, block)
	return block, nil
}

// compactFace is the capsule's compact face: a fixed answer, and the request it was handed.
type compactFace struct {
	answer CompactAnswer
	err    error
	got    CompactRequest
	calls  int
}

func (f *compactFace) PlanCompact(context.Context, CompactRequest) CompactPlan {
	return CompactPlan{Fire: true, Keep: f.answer.Keep}
}

func (f *compactFace) CompactNow(_ context.Context, req CompactRequest) (CompactAnswer, error) {
	f.got = req
	f.calls++
	return f.answer, f.err
}

// userRows seeds n user rows with store ids 1..n.
func userRows(n int) []core.StoredMessage {
	out := make([]core.StoredMessage, 0, n)
	for i := 1; i <= n; i++ {
		out = append(out, core.StoredMessage{ID: int64(i), Message: core.NewUser(fmt.Sprintf("row %d", i))})
	}
	return out
}

// carrierRows appends a compact's carrier pair to rows, keeping ids in sequence.
func carrierRows(rows []core.StoredMessage, summary string) ([]core.StoredMessage, int64, int64) {
	var maxID int64
	for _, sm := range rows {
		if sm.ID > maxID {
			maxID = sm.ID
		}
	}
	callID := maxID + 1
	call, result := CarrierMessages(summary, 2, maxID)
	call.ParentID = core.MsgID(maxID)
	result.ParentID = core.MsgID(callID)
	return append(rows,
		core.StoredMessage{ID: callID, Message: call},
		core.StoredMessage{ID: callID + 1, Message: result},
	), callID, callID + 1
}

// TestCompactSessionAppendsTheCarrier pins the compact: the summary rides a compress call +
// result at the tail, the block names the span, and the outcome carries the real numbers.
func TestCompactSessionAppendsTheCarrier(t *testing.T) {
	st := &compactStore{path: userRows(5)}
	c := &compactFace{answer: CompactAnswer{Summary: "the middle", Keep: 1}}
	out, err := CompactSessionAt(context.Background(), st, nil, c, "s-1", 0)
	if err != nil {
		t.Fatalf("CompactSessionAt: %v", err)
	}
	if !out.Compacted || out.Rows != 3 || out.Kept != 1 {
		t.Fatalf("outcome = %+v, want compacted rows=3 kept=1", out)
	}
	if len(st.writes) != 1 {
		t.Fatalf("writes = %d, want one block", len(st.writes))
	}
	w := st.writes[0]
	if w.From != 2 || w.To != 5 || w.Keep != 5 || w.Tier != 1 || w.Summary != "the middle" {
		t.Fatalf("block = %+v, want from=2 to=5 keep=5 tier=1", w)
	}
	if len(c.got.Wire) != 5 || c.got.LiveStart != 1 {
		t.Fatalf("compactor handed %d messages (live start %d), want the 5-row wire starting at 1", len(c.got.Wire), c.got.LiveStart)
	}
	if out.Before <= 0 || out.After <= 0 {
		t.Fatalf("outcome = %+v, want the compact's two token numbers", out)
	}
	want := CompactDoneLine(out.Before, out.After, 3, out.First, out.Kept)
	if got := CompactSay(out).Text; got != want {
		t.Fatalf("line = %q, want %q", got, want)
	}
}

// TestDeriveWireKeepsTheFirstTurns pins the rebuild's kept start against the rule a
// compact applies: a stored chat with one compact keeps its first turns word for word,
// before the summary carrier, and a folded turn never rides the rebuilt wire.
func TestDeriveWireKeepsTheFirstTurns(t *testing.T) {
	rows := userRows(30)
	rows, callID, carrierID := carrierRows(rows, "the middle")
	block := core.ContextBlock{ID: "blk-1", Tier: 1, From: 4, To: 20, Keep: 21, Call: callID, Carrier: carrierID}
	wire := DeriveWire(rows, []core.ContextBlock{block}, core.Session{})

	var users []string
	for _, m := range wire {
		if u, ok := m.(core.User); ok {
			users = append(users, u.Content)
		}
	}
	// The first three rows ride before the carrier, then the tail from row 21.
	wantHead := []string{"row 1", "row 2", "row 3"}
	if len(users) < len(wantHead) {
		t.Fatalf("the rebuilt wire holds %d user rows, want at least %d: %q", len(users), len(wantHead), users)
	}
	for i, want := range wantHead {
		if users[i] != want {
			t.Fatalf("the rebuilt wire's start = %q, want it to begin %q", users[:min(len(users), 6)], wantHead)
		}
	}
	for _, u := range users {
		if u == "row 4" || u == "row 19" || u == "row 20" {
			t.Fatalf("a folded turn rode the rebuilt wire: %q", users)
		}
	}
}

// firstCarrier answers the wire's summary carrier, found by its shape and never by a
// position: the kept start moves the carrier when the wire grows.
func firstCarrier(t *testing.T, wire []core.Message) core.Message {
	t.Helper()
	for _, m := range wire {
		if IsCarrierResult(m) {
			return m
		}
	}
	t.Fatalf("no summary carrier in the wire")
	return nil
}

// TestDeriveWireKeepsThePrefix is the carrier law: a compact never rewrites a byte the
// provider already saw. The wire before the compact and after it share the pre-carrier
// prefix verbatim, and the carrier rides the tail.
func TestDeriveWireKeepsThePrefix(t *testing.T) {
	rows := userRows(5)
	before := DeriveWire(rows, nil, core.Session{})
	rows, callID, carrierID := carrierRows(rows, "the middle")
	block := core.ContextBlock{ID: "blk-1", Tier: 1, From: 2, To: 5, Keep: 5, Call: callID, Carrier: carrierID}
	after := DeriveWire(rows, []core.ContextBlock{block}, core.Session{})

	// The kept start keeps the first 3 user rows, so two more rows ride before the carrier.
	if len(after) != 6 {
		t.Fatalf("wire after compact = %d messages, want 6 (3 kept start rows + carrier pair + kept tail)", len(after))
	}
	if !sameMessage(before[0], after[0]) {
		t.Fatalf("the pre-carrier prefix changed: %#v -> %#v", before[0], after[0])
	}
	call, ok := after[3].(core.Assistant)
	if !ok || len(call.ToolCalls) != 1 || call.ToolCalls[0].Name != core.CompressToolName {
		t.Fatalf("message after the kept start = %#v, want the compress tool call", after[3])
	}
	// The wire is rows 1 to 3, the carrier pair at 3 and 4, then the retained row.
	result, ok := after[4].(core.ToolResult)
	if !ok || result.Content != "the middle" {
		t.Fatalf("fifth message = %#v, want the summary carrier", after[4])
	}
	if MessageText(after[5]) != "row 5" {
		t.Fatalf("tail = %q, want the retained row", MessageText(after[5]))
	}
	// The first user message is never pruned: it is the wire's legal head.
	if MessageText(after[0]) != "row 1" {
		t.Fatalf("head = %q, want the first user message", MessageText(after[0]))
	}
}

// TestDeriveWireForkBeforeTheCompact pins the truncated-path law: a fork or retry hands a
// prefix of the active path, and a block whose span reaches past it (or whose carrier rows
// are absent) is never applied - the branch replays its own rows instead of collapsing to
// the bare head.
func TestDeriveWireForkBeforeTheCompact(t *testing.T) {
	rows := userRows(6)
	rows, call, carrier := carrierRows(rows, "the summary")
	rows = append(rows, core.StoredMessage{ID: 9, Message: core.NewAssistant("later answer")})
	blocks := []core.ContextBlock{{ID: "blk-1", Tier: 1, From: 1, To: 6, Call: call, Carrier: carrier}}

	full := DeriveWire(rows, blocks, core.Session{})
	if len(full) != 6 {
		t.Fatalf("full wire = %d messages, want 6 (3 kept start rows + carrier pair + tail)", len(full))
	}
	forked := DeriveWire(rows[:3], blocks, core.Session{})
	if len(forked) != 3 {
		t.Fatalf("fork wire = %d messages, want the branch's 3 rows", len(forked))
	}
	for i, want := range []string{"row 1", "row 2", "row 3"} {
		if got := MessageText(forked[i]); got != want {
			t.Fatalf("fork wire[%d] = %q, want %q", i, got, want)
		}
	}
	plan := planFromRows(rows[:3], blocks, core.Session{})
	if len(plan.Blocks) != 0 {
		t.Fatalf("truncated plan carries %d blocks, want none applied", len(plan.Blocks))
	}
}

// TestDeriveWireForkAfterTheCompactKeepsTheCarrier pins the other half: a fork whose prefix
// reaches the carrier rows still derives the compacted shape, head and carrier included.
func TestDeriveWireForkAfterTheCompactKeepsTheCarrier(t *testing.T) {
	rows := userRows(6)
	rows, call, carrier := carrierRows(rows, "the summary")
	rows = append(rows,
		core.StoredMessage{ID: 9, Message: core.NewUser("row 9")},
		core.StoredMessage{ID: 10, Message: core.NewUser("row 10")},
	)
	blocks := []core.ContextBlock{{ID: "blk-1", Tier: 1, From: 1, To: 6, Call: call, Carrier: carrier}}

	forked := DeriveWire(rows[:9], blocks, core.Session{})
	if len(forked) != 6 {
		t.Fatalf("fork wire = %d messages, want 6 (3 kept start rows + carrier pair + fork row)", len(forked))
	}
	if c := firstCarrier(t, forked); MessageText(c) != "the summary" {
		t.Fatalf("fork carrier = %q, want the summary carrier", MessageText(c))
	}
	if got := MessageText(forked[5]); got != "row 9" {
		t.Fatalf("fork wire[5] = %q, want the fork row after the 3 kept rows and the carrier pair", got)
	}
	// A prefix that ends between a carrier's call and its result applies no block at all:
	// a half-carrier is never a wire.
	half := DeriveWire(rows[:call], blocks, core.Session{})
	if len(half) != int(call) {
		t.Fatalf("half-carrier wire = %d messages, want the %d whole rows", len(half), call)
	}
	for _, m := range half {
		if IsCarrierResult(m) {
			t.Fatalf("half-carrier wire carries a summary result: %#v", m)
		}
	}
}

// TestDeriveWireTruncatedKeepsOnlyCoveredBlocks pins the stacked case: a prefix that stops
// before the second compact keeps the first block applied and the second one out.
func TestDeriveWireTruncatedKeepsOnlyCoveredBlocks(t *testing.T) {
	rows := userRows(5)
	rows, call1, carrier1 := carrierRows(rows, "first summary")
	for i := 8; i <= 10; i++ {
		rows = append(rows, core.StoredMessage{ID: int64(i), Message: core.NewUser(fmt.Sprintf("row %d", i))})
	}
	rows, call2, carrier2 := carrierRows(rows, "second summary")
	blocks := []core.ContextBlock{
		{ID: "blk-1", Tier: 1, From: 2, To: 5, Call: call1, Carrier: carrier1},
		{ID: "blk-2", Tier: 1, From: 8, To: 10, Call: call2, Carrier: carrier2},
	}

	// Prefix through row 9: the first compact applies, the second one's carriers are absent.
	wire := DeriveWire(rows[:9], blocks, core.Session{})
	// The kept start keeps the first 3 user rows, so two more rows ride before the carrier.
	if len(wire) != 7 {
		t.Fatalf("wire = %d messages, want 7 (3 kept start rows + first carrier + rows 8-9)", len(wire))
	}
	if MessageText(firstCarrier(t, wire)) != "first summary" {
		t.Fatalf("first carrier = %q, want the first summary", MessageText(firstCarrier(t, wire)))
	}
	if got := MessageText(wire[len(wire)-1]); got != "row 9" {
		t.Fatalf("wire tail = %q, want row 9", got)
	}
	for _, m := range wire {
		if IsCarrierResult(m) && MessageText(m) == "second summary" {
			t.Fatal("a block the prefix cannot carry was applied")
		}
	}
}

// sameMessage compares two messages by their encoded shape.
func sameMessage(a, b core.Message) bool {
	ra, pa, errA := core.EncodeMessage(a)
	rb, pb, errB := core.EncodeMessage(b)
	return errA == nil && errB == nil && ra == rb && string(pa) == string(pb)
}

// TestDeriveWireStacksCarriers pins the tiered shape: every compact's carrier stays in the
// head in order, so a second compact does not rewrite the first one's bytes.
func TestDeriveWireStacksCarriers(t *testing.T) {
	rows := userRows(5)
	rows, call1, carrier1 := carrierRows(rows, "first summary")
	blocks := []core.ContextBlock{{ID: "blk-1", Tier: 1, From: 2, To: 5, Keep: 5, Call: call1, Carrier: carrier1}}
	for i := 8; i <= 10; i++ {
		rows = append(rows, core.StoredMessage{ID: int64(i), Message: core.NewUser(fmt.Sprintf("row %d", i))})
	}
	rows, call2, carrier2 := carrierRows(rows, "second summary")
	blocks = append(blocks, core.ContextBlock{ID: "blk-2", Tier: 1, From: 8, To: 10, Keep: 10, Call: call2, Carrier: carrier2})

	wire := DeriveWire(rows, blocks, core.Session{})
	if len(wire) != 8 {
		t.Fatalf("wire = %d messages, want 8 (3 kept start rows + two carriers + kept tail)", len(wire))
	}
	if MessageText(wire[0]) != "row 1" || MessageText(wire[4]) != "first summary" || MessageText(wire[6]) != "second summary" {
		t.Fatalf("wire = %#v, want the head and both carriers in order", wire)
	}
	if got := MessageText(wire[7]); got != "row 10" {
		t.Fatalf("wire[7] = %q, want the retained tail row after the 3 kept rows and two carrier pairs", got)
	}
}

// TestCompactSessionRefusals pins every honest no-op: each names its own reason and writes
// no block - a compact that drops the middle and keeps nothing in its place is worse than
// no compact at all.
func TestCompactSessionRefusals(t *testing.T) {
	cases := []struct {
		name string
		id   string
		st   *compactStore
		c    ContextCompactor
		want string
	}{
		{"no session", "", &compactStore{path: userRows(3)}, &compactFace{}, "Skipped: no session is bound to this chat yet"},
		{"ephemeral without a memory surface", "eph-live", &compactStore{path: userRows(3)}, &compactFace{}, "Skipped: this chat isn't saved yet"},
		{"empty conversation", "s-1", &compactStore{}, &compactFace{}, "Skipped: too little to compact"},
		{"no compactor", "s-1", &compactStore{path: userRows(3)}, nil, "Skipped: the compaction module is not mounted"},
		{"nothing to summarize", "s-1", &compactStore{path: userRows(3)}, &compactFace{}, "Skipped: too little to compact"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			out, err := CompactSessionAt(context.Background(), tt.st, nil, tt.c, tt.id, 0)
			if err != nil {
				t.Fatalf("CompactSessionAt: %v", err)
			}
			if out.Compacted {
				t.Fatalf("outcome = %+v, want a refusal", out)
			}
			if got := CompactSay(out).Text; got != tt.want {
				t.Fatalf("line = %q, want %q", got, tt.want)
			}
			if len(tt.st.writes) != 0 {
				t.Fatalf("a refused compact wrote %d blocks", len(tt.st.writes))
			}
		})
	}
}

// TestCompactSessionNeedsABlockSurface pins the capability gap as a typed sentinel: the
// HTTP dispatch answers 501 on it, the CLI prints its error - neither invents a result.
func TestCompactSessionNeedsABlockSurface(t *testing.T) {
	_, err := CompactSessionAt(context.Background(), fakeStore{}, nil, &compactFace{}, "s-1", 0)
	if !errors.Is(err, ErrNoSessionContext) {
		t.Fatalf("err = %v, want ErrNoSessionContext", err)
	}
}

// TestCompactSessionSurfacesTheCompactorError pins the failure lane: a dead upstream is the
// caller's error to name, and it writes no block.
func TestCompactSessionSurfacesTheCompactorError(t *testing.T) {
	st := &compactStore{path: userRows(3)}
	_, err := CompactSessionAt(context.Background(), st, nil, &compactFace{err: errors.New("compactor: upstream is down")}, "s-1", 0)
	if err == nil || !strings.Contains(err.Error(), "upstream is down") {
		t.Fatalf("err = %v, want the upstream's own failure", err)
	}
	if len(st.writes) != 0 {
		t.Fatalf("a failed compact wrote %d blocks", len(st.writes))
	}
}

// TestSessionContextReadsTheBlocks proves the derivation both hosts share: after a compact
// the session reads back with its tiers, lineage and carrier, never as the raw path.
func TestSessionContextReadsTheBlocks(t *testing.T) {
	rows, call, carrier := carrierRows(userRows(4), "the middle")
	st := &compactStore{path: rows, blocks: []core.ContextBlock{
		{ID: "blk-1", Tier: 1, From: 2, To: 4, Keep: 4, Call: call, Carrier: carrier},
	}}
	msgs, err := SessionContext(context.Background(), st, "s-1")
	if err != nil {
		t.Fatalf("SessionContext: %v", err)
	}
	if len(msgs) != 6 {
		t.Fatalf("context = %d messages, want 6 (3 kept start rows + carrier + kept tail)", len(msgs))
	}
	// The 3 kept start rows ride first, then the carrier pair.
	if _, ok := msgs[3].(core.Assistant); !ok {
		t.Fatalf("msgs[3] = %T, want the carrier's call", msgs[3])
	}
	if MessageText(msgs[4]) != "the middle" {
		t.Fatalf("msgs[4] = %q, want the summary", MessageText(msgs[4]))
	}
}

// TestSessionContextKeepsTheLegacyShape pins the pre-block session: no blocks, but a
// boundary and a summary, reads exactly as it always did - the migration is not a rewrite.
func TestSessionContextKeepsTheLegacyShape(t *testing.T) {
	st := &compactStore{
		row:  core.Session{ContextStart: "3", ContextSummary: "the middle"},
		path: userRows(4),
	}
	msgs, err := SessionContext(context.Background(), st, "s-1")
	if err != nil {
		t.Fatalf("SessionContext: %v", err)
	}
	if len(msgs) != 3 {
		t.Fatalf("context = %d messages, want the summary plus the kept tail (3)", len(msgs))
	}
	sys, ok := msgs[0].(core.System)
	if !ok || sys.Content != core.ContextCompactPrefix+"the middle"+core.ContextCompactSuffix {
		t.Fatalf("head = %#v, want the legacy summary", msgs[0])
	}
}

// TestCompactSpanNeedsAMiddle pins the span arithmetic: a keep that swallows everything the
// compact could take answers false, so the caller refuses instead of writing an empty block.
func TestCompactSpanNeedsAMiddle(t *testing.T) {
	plan := ContextPlan{Wire: StoredMessages(userRows(3)), IDs: []int64{1, 2, 3}, LiveStart: 1}
	if _, _, _, _, ok := CompactSpan(plan, 2); ok {
		t.Fatal("a keep of 2 over a 3-row wire left no middle, want ok=false")
	}
	from, to, keepID, rows, ok := CompactSpan(plan, 1)
	if !ok || from != 2 || to != 3 || keepID != 3 || rows != 1 {
		t.Fatalf("span = (%d,%d,%d,%d,%v), want (2,3,3,1,true)", from, to, keepID, rows, ok)
	}
}

// TestCarrierMessagesRoundTrip pins the pair the compact appends: one compress call, its
// result, and the detectors both the derivation and the loop read.
func TestCarrierMessagesRoundTrip(t *testing.T) {
	call, result := CarrierMessages("a summary", 4, 9)
	if !IsCarrierCall(call) {
		t.Fatal("the carrier's call does not read as a compress call")
	}
	if !IsCarrierResult(result) {
		t.Fatal("the carrier's result does not read as a compress result")
	}
	if got := call.ToolCalls[0].Arguments["messages"]; got != int64(6) {
		t.Fatalf("messages argument = %v, want 6", got)
	}
	wire := CarrierWire([]core.Message{core.NewUser("a"), core.NewUser("b"), core.NewUser("c")}, 1, 2, "s", 4, 9)
	if len(wire) != 4 {
		t.Fatalf("carrier wire = %d messages, want 4", len(wire))
	}
	if MessageText(wire[0]) != "a" || MessageText(wire[3]) != "c" {
		t.Fatalf("carrier wire = %#v, want head + carrier + tail", wire)
	}
}

// TestCompactSayIsTheOneWording pins the four moments: each state words the CHAT line and
// the LOG line from one decision, so the two surfaces cannot disagree.
func TestCompactSayIsTheOneWording(t *testing.T) {
	cases := []struct {
		name  string
		words CompactWords
		state string
		text  string
		log   string
	}{
		{
			name:  "start",
			words: CompactStartWords(4100),
			state: CompactStateStart,
			text:  "Compacting...",
			log:   "compact: start, 4100 tokens before",
		},
		{
			name:  "skipped",
			words: CompactSay(CompactOutcome{Why: "the compactor had nothing to summarize (a short conversation, or compaction is off)"}),
			state: CompactStateSkipped,
			text:  "Skipped: too little to compact",
			log:   "compact: skipped, the compactor had nothing to summarize (a short conversation, or compaction is off)",
		},
		{
			name:  "done",
			words: CompactSay(CompactOutcome{Compacted: true, Rows: 24, Kept: 10, Before: 12000, After: 900, Block: "blk-7"}),
			state: CompactStateDone,
			text:  "Done: from about 12000 to about 900 tokens, 24 rows folded, 0 kept at the start, 10 kept unchanged.",
			log:   "compact: done, from 12000 to 900 tokens, 24 rows folded, 0 kept at the start, 10 kept verbatim, block blk-7",
		},
		{
			name:  "failed",
			words: CompactFailedWords(errors.New("summarize: upstream is down")),
			state: CompactStateFailed,
			text:  "Compacting failed, your chat is unchanged",
			log:   "compact: failed, summarize: upstream is down",
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			if tt.words.State != tt.state {
				t.Fatalf("state = %q, want %q", tt.words.State, tt.state)
			}
			if tt.words.Text != tt.text {
				t.Fatalf("chat line = %q, want %q", tt.words.Text, tt.text)
			}
			if tt.words.Log != tt.log {
				t.Fatalf("log line = %q, want %q", tt.words.Log, tt.log)
			}
		})
	}
}

// TestCompactDoneLineRoundsBigNumbers pins the display rule: a value of a thousand or more
// rounds to the nearest hundred, a smaller one prints exactly, and the line names the kept
// count beside the folded one.
func TestCompactDoneLineRoundsBigNumbers(t *testing.T) {
	cases := []struct {
		before, after, folded, first, kept int
		want                               string
	}{
		{83791, 5343, 123, 3, 6, "Done: from about 83800 to about 5300 tokens, 123 rows folded, 3 kept at the start, 6 kept unchanged."},
		{1049, 999, 12, 3, 1, "Done: from about 1000 to about 999 tokens, 12 rows folded, 3 kept at the start, 1 kept unchanged."},
		{1000, 1050, 2, 0, 0, "Done: from about 1000 to about 1100 tokens, 2 rows folded, 0 kept at the start, 0 kept unchanged."},
	}
	for _, tt := range cases {
		if got := CompactDoneLine(tt.before, tt.after, tt.folded, tt.first, tt.kept); got != tt.want {
			t.Fatalf("line = %q, want %q", got, tt.want)
		}
	}
}

// TestCompactNumbersKeepOneBaseline pins the ruled measure: the start is the count the start
// line logged for this conversation; the end is what the kept wire costs on the estimate
// scale, plus the summary's own text. The summarizer's read count never enters the
// arithmetic - it bills the retained tail and its own instruction too.
func TestCompactNumbersKeepOneBaseline(t *testing.T) {
	answer := CompactAnswer{Summary: strings.Repeat("s", 800), ReadTokens: 9000, SummaryTokens: 200}
	kept := []core.Message{core.NewUser(strings.Repeat("k", 1200))} // 300 estimated tokens
	before, after := CompactNumbers(12000, answer, kept)
	if before != 12000 {
		t.Fatalf("before = %d, want the baseline the start line logged", before)
	}
	if want := 300 + SummaryTokens(answer.Summary); after != want {
		t.Fatalf("after = %d, want %d (the kept wire's estimate plus the summary)", after, want)
	}

	// The provider's own read count moves nothing: it also covers the head, the retained
	// tail and the summarizer's instruction, and trusting it is what drove a long compact's
	// end number to zero.
	loud := CompactAnswer{Summary: answer.Summary, ReadTokens: 11900, SummaryTokens: 5000}
	if _, after := CompactNumbers(12000, loud, kept); after != 300+SummaryTokens(answer.Summary) {
		t.Fatalf("after = %d, want the kept wire's estimate, never the model's read count", after)
	}

	// Nothing kept and no summary bills nothing, so the end never reads below zero.
	if _, after := CompactNumbers(10, CompactAnswer{Summary: "x"}, nil); after != 0 {
		t.Fatalf("after = %d, want the floor at 0", after)
	}
}

// TestCompactEndNumberSurvivesAnAlmostWhollyFoldedChat is his lane's case: the fold takes
// nearly the whole conversation. The end number stays above zero and lands on the part the
// compact kept - the head, the retained tail and the summary.
func TestCompactEndNumberSurvivesAnAlmostWhollyFoldedChat(t *testing.T) {
	const perMessage = 400 // 1600 characters, 400 estimated tokens
	head := []core.Message{core.NewUser(strings.Repeat("h", 4*300))}
	folded := make([]core.Message, 0, 123)
	for i := 0; i < 123; i++ {
		folded = append(folded, core.NewToolResult(strings.Repeat("f", 4*perMessage), fmt.Sprintf("c%d", i), false))
	}
	tail := make([]core.Message, 0, 6)
	for i := 0; i < 6; i++ {
		tail = append(tail, core.NewAssistant(strings.Repeat("t", 4*perMessage)))
	}
	base := EstimateTokens(append(append(append([]core.Message(nil), head...), folded...), tail...))
	answer := CompactAnswer{Summary: strings.Repeat("s", 4*1000), ReadTokens: base, SummaryTokens: 1000}

	kept := append(append([]core.Message(nil), head...), tail...)
	before, after := CompactNumbers(base, answer, kept)
	if before != base || after <= 0 {
		t.Fatalf("numbers = %d -> %d, want a positive end number under the %d before", before, after, base)
	}
	if want := EstimateTokens(head) + EstimateTokens(tail) + SummaryTokens(answer.Summary); after != want {
		t.Fatalf("after = %d, want %d - the context the compact left behind", after, want)
	}
	if after >= base/10 {
		t.Fatalf("after = %d of %d, want the end number near what was kept, not near the start", after, base)
	}
}

// TestCompactEndNumberHoldsOnAStampedWire is the case that read zero on the lane: the newest
// assistant carries the provider's own count (100000 + 500), while the chat is mostly folded.
// The end number stays above zero and lands within a quarter of the number the context route
// reports for the post-compact wire.
func TestCompactEndNumberHoldsOnAStampedWire(t *testing.T) {
	const perMessage = 400 // 1600 characters, 400 estimated tokens
	head := core.NewUser(strings.Repeat("h", 4*300))
	rows := []core.StoredMessage{{ID: 1, Message: head}}
	for i := 0; i < 123; i++ {
		rows = append(rows, core.StoredMessage{
			ID:      int64(2 + i),
			Message: core.NewToolResult(strings.Repeat("f", 4*perMessage), fmt.Sprintf("c%d", i), false),
		})
	}
	stamped := core.NewAssistant(strings.Repeat("t", 4*perMessage))
	stamped.PromptTokens = 100000
	stamped.CompletionTokens = 500
	rows = append(rows, core.StoredMessage{ID: 200, Message: stamped})
	for i := 0; i < 5; i++ {
		rows = append(rows, core.StoredMessage{ID: int64(201 + i), Message: core.NewAssistant(strings.Repeat("t", 4*perMessage))})
	}

	st := &compactStore{path: rows}
	summary := strings.Repeat("s", 4*1000)
	c := &compactFace{answer: CompactAnswer{Summary: summary, Keep: 6}}
	out, err := CompactSessionAt(context.Background(), st, nil, c, "s-1", 0)
	if err != nil {
		t.Fatalf("CompactSessionAt: %v", err)
	}
	if !out.Compacted {
		t.Fatalf("outcome = %+v, want a compact", out)
	}
	if out.Before != 100500 {
		t.Fatalf("before = %d, want the provider's own count 100500", out.Before)
	}
	if out.After <= 0 {
		t.Fatalf("after = %d, want a positive end number on a stamped wire", out.After)
	}
	route, err := PlanContext(context.Background(), st, "s-1")
	if err != nil {
		t.Fatalf("PlanContext after the compact: %v", err)
	}
	want := EstimateTokens(route.Wire)
	if out.After > want+want/4 || out.After < want-want/4 {
		t.Fatalf("after = %d, want within a quarter of the context route's %d", out.After, want)
	}
}

// idRows builds n user rows with the given store ids.
func idRows(ids ...int64) []core.StoredMessage {
	out := make([]core.StoredMessage, 0, len(ids))
	for _, id := range ids {
		out = append(out, core.StoredMessage{ID: id, Message: core.NewUser(fmt.Sprintf("row %d", id))})
	}
	return out
}

// TestFoldTargetKeepsTwoLevels pins the block law on its own: two live summaries and a
// third compact fold into one summary one level higher; a folded block is not live again,
// so the wire never shows more than two levels.
func TestFoldTargetKeepsTwoLevels(t *testing.T) {
	if tier, sources := core.FoldTarget(nil); tier != 1 || len(sources) != 0 {
		t.Fatalf("an empty structure resolved to tier %d sources %v, want tier 1 and nothing folded", tier, sources)
	}
	first := core.ContextBlock{ID: "blk-1", Tier: 1}
	if tier, sources := core.FoldTarget([]core.ContextBlock{first}); tier != 1 || len(sources) != 0 {
		t.Fatalf("one live summary resolved to tier %d sources %v, want tier 1 and nothing folded", tier, sources)
	}
	second := core.ContextBlock{ID: "blk-2", Tier: 1}
	tier, sources := core.FoldTarget([]core.ContextBlock{first, second})
	if tier != 2 || len(sources) != 2 || sources[0] != "blk-1" || sources[1] != "blk-2" {
		t.Fatalf("two live summaries resolved to tier %d sources %v, want tier 2 folding both", tier, sources)
	}
	third := core.ContextBlock{ID: "blk-3", Tier: 2, Sources: sources}
	blocks := []core.ContextBlock{first, second, third}
	if live := core.LiveBlocks(blocks); len(live) != 1 || live[0].ID != "blk-3" {
		t.Fatalf("live blocks = %+v, want only the level-two summary", live)
	}
	// One live summary at level 2 leaves the next compact at level 1: the wire then holds
	// two levels, and the compact after that folds both into level 3.
	fourth := core.ContextBlock{ID: "blk-4", Tier: 1}
	if tier, sources := core.FoldTarget(blocks); tier != 1 || len(sources) != 0 {
		t.Fatalf("one live summary resolved to tier %d sources %v, want tier 1 and nothing folded", tier, sources)
	}
	if live := core.LiveBlocks(append(blocks, fourth)); len(live) != 2 {
		t.Fatalf("live blocks = %+v, want the level-two summary plus the new level-one one", live)
	}
	if tier, sources := core.FoldTarget(append(blocks, fourth)); tier != 3 || len(sources) != 2 {
		t.Fatalf("two live levels resolved to tier %d sources %v, want tier 3 folding both", tier, sources)
	}
}

// TestCompactSessionFoldsTheOldestSummariesAtTheThirdCompact is the ruling: three compacts
// never leave three summaries in the chat. The third block lands one level higher, names
// the two live summaries it folds, and the derivation shows one carrier where it used to
// show two.
func TestCompactSessionFoldsTheOldestSummariesAtTheThirdCompact(t *testing.T) {
	ctx := context.Background()
	st := &compactStore{path: userRows(5)}
	c := &compactFace{answer: CompactAnswer{Summary: "first summary", Keep: 1}}
	if _, err := CompactSessionAt(ctx, st, nil, c, "s-1", 0); err != nil {
		t.Fatalf("first compact: %v", err)
	}
	st.path = append(st.path, idRows(6, 7)...)
	c.answer = CompactAnswer{Summary: "second summary", Keep: 1}
	if _, err := CompactSessionAt(ctx, st, nil, c, "s-1", 0); err != nil {
		t.Fatalf("second compact: %v", err)
	}
	st.path = append(st.path, idRows(8, 9)...)
	c.answer = CompactAnswer{Summary: "folded summary", Keep: 1}
	out, err := CompactSessionAt(ctx, st, nil, c, "s-1", 0)
	if err != nil {
		t.Fatalf("third compact: %v", err)
	}
	if !out.Compacted {
		t.Fatalf("third compact refused: %v", out.Why)
	}
	for _, b := range st.blocks {
		t.Logf("block %s: tier %d, carrier row %d, folds %v", b.ID, b.Tier, b.Carrier, b.Sources)
	}
	if len(st.writes) != 3 {
		t.Fatalf("writes = %d, want one block per compact", len(st.writes))
	}
	third := st.writes[2]
	if third.Tier != 2 {
		t.Fatalf("third block tier = %d, want 2 (one level above the summaries it folds)", third.Tier)
	}
	if len(third.Sources) != 2 || third.Sources[0] != st.blocks[0].ID || third.Sources[1] != st.blocks[1].ID {
		t.Fatalf("third block sources = %v, want the two live summaries %s and %s", third.Sources, st.blocks[0].ID, st.blocks[1].ID)
	}

	// What the model reads: the opening head, one level-two summary, the kept tail.
	msgs, err := SessionContext(ctx, st, "s-1")
	if err != nil {
		t.Fatalf("SessionContext: %v", err)
	}
	var summaries []string
	levels := map[int]bool{}
	for _, m := range msgs {
		if IsCarrierResult(m) {
			summaries = append(summaries, MessageText(m))
		}
	}
	for _, b := range core.LiveBlocks(st.blocks) {
		levels[b.Tier] = true
	}
	if len(summaries) != 1 || summaries[0] != "folded summary" {
		t.Fatalf("wire summaries = %v, want the one folded summary", summaries)
	}
	if len(levels) > 2 {
		t.Fatalf("wire holds %d summary levels, want at most two", len(levels))
	}
	// The kept start keeps rows 1 to 3, then the carrier pair, then the kept row 9.
	if len(msgs) != 6 || MessageText(msgs[0]) != "row 1" || MessageText(msgs[5]) != "row 9" {
		t.Fatalf("wire = %d messages, want the 3 kept start rows + one carrier pair + kept row 9", len(msgs))
	}

	// The two older summaries were the summarizer's material: the fold is what puts them
	// inside the level-two summary.
	fold := FoldMaterial(c.got.Wire)
	if len(fold) != 2 || MessageText(fold[0]) != "first summary" || MessageText(fold[1]) != "second summary" {
		t.Fatalf("fold material = %v, want the two live summaries the third compact replaces", messageTexts(fold))
	}

	// The done line keeps its wording and its real numbers: the baseline is the pre-compact
	// wire's own count, and the end is the kept wire's estimate plus the summary. A number
	// taken from the stored block would read 4242 to 7 here.
	if out.Before != ContextTokens(c.got.Wire) {
		t.Fatalf("before = %d, want the wire's own count %d", out.Before, ContextTokens(c.got.Wire))
	}
	if out.After <= 0 || out.After >= out.Before {
		t.Fatalf("after = %d, want a smaller positive count than the %d before", out.After, out.Before)
	}
	want := CompactDoneLine(out.Before, out.After, out.Rows, out.First, out.Kept)
	if got := CompactSay(out).Text; got != want {
		t.Fatalf("line = %q, want %q", got, want)
	}
}

// messageTexts is the plain text of a message list, for failure output.
func messageTexts(msgs []core.Message) []string {
	out := make([]string, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, MessageText(m))
	}
	return out
}
