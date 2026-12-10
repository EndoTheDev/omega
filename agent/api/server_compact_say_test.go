package api

// server_compact_say_test.go: the compact's four moments as a human meets them (chat line
// and log line from ONE decision), the queue around a running compact, the unsaved chat's
// in-memory compact and the carry a later save inherits.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// TestCompactSpeaksDoneAndSkipInChatAndLog pins two of the four moments end to end: the
// dispatch answer (the chat line) and omega.log (the log line) quote the same numbers.
func TestCompactSpeaksDoneAndSkipInChatAndLog(t *testing.T) {
	s, st := newTestServerWithStore(t)
	logs := &captureLogger{}
	mountCompactorWithLog(t, s, &compactCompactor{answer: agent.CompactAnswer{
		Summary: "the middle of it", Keep: 1, ReadTokens: 4000, SummaryTokens: 60,
	}}, logs)
	seedSession(t, s, st, "s-1", "one", "two", "three")

	code, got, body := compactCall(t, s, "s-1")
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", code, body)
	}
	if !strings.HasPrefix(got.Text, "Done: from 4001 to ") {
		t.Fatalf("chat line = %q, want the model's own 4000 read plus the retained 1", got.Text)
	}
	if got.Compact == nil || got.Compact.State != agent.CompactStateDone || got.Compact.Before != 4001 {
		t.Fatalf("report = %+v, want done with the before number", got.Compact)
	}
	if !logs.contains("compact: start,") {
		t.Fatalf("log = %q, want the start line", logs.lines())
	}
	if !logs.contains("compact: done, from 4001 to") {
		t.Fatalf("log = %q, want the done line with the same numbers the chat got", logs.lines())
	}

	// The skipped moment: too little to compact, one line in each place.
	seedSession(t, s, st, "s-2", "only one row")
	code, got, body = compactCall(t, s, "s-2")
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", code, body)
	}
	if got.Text != "Skipped: too little to compact" {
		t.Fatalf("chat line = %q, want the skipped wording", got.Text)
	}
	if got.Compact == nil || got.Compact.State != agent.CompactStateSkipped {
		t.Fatalf("report = %+v, want the skipped state", got.Compact)
	}
	if !logs.contains("compact: skipped,") {
		t.Fatalf("log = %q, want the skipped line", logs.lines())
	}
}

// TestASendDuringACompactWaitsThenGoesOut pins ruling 4's first half: while the compact
// holds the session the send parks (202 + a visible row), and it goes out against the
// shortened chat once the compact is done.
func TestASendDuringACompactWaitsThenGoesOut(t *testing.T) {
	s, st := newTestServerWithStore(t)
	seedSession(t, s, st, "s-1", "one", "two", "three")

	release := s.compacts.enter(context.Background(), "s-1")
	body := `{"session_id":"s-1","messages":[{"role":"user","content":"typed while compacting"}]}`
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/chat", strings.NewReader(body)))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (the send parked) - %s", rec.Code, rec.Body)
	}
	var parked struct {
		Queued []queuedRow `json:"queued"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &parked); err != nil {
		t.Fatalf("decode: %v (%s)", err, rec.Body)
	}
	if len(parked.Queued) != 1 || parked.Queued[0].Content != "typed while compacting" {
		t.Fatalf("queued = %+v, want the parked row the human typed", parked.Queued)
	}
	if s.runs.active("s-1") {
		t.Fatal("a run started while the compact held the session")
	}

	release()
	s.drainQueue("s-1")

	// The row left the queue and became a turn: wait for the run to settle, then read the
	// transcript the send wrote.
	deadline := time.Now().Add(testWaitTimeout)
	for time.Now().Before(deadline) {
		if len(s.steers.listSteers("s-1")) == 0 && !s.runs.active("s-1") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	msgs, err := st.GetMessages(context.Background(), "s-1")
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	found := false
	for _, m := range msgs {
		if u, ok := m.(core.User); ok && strings.Contains(u.Content, "typed while compacting") {
			found = true
		}
	}
	if !found {
		t.Fatalf("the parked message never went out: %d rows, none carrying it", len(msgs))
	}
}

// TestACompactWaitsForTheAnsweringRun pins ruling 4's second half: a compact requested while
// the model is answering does not race the answer - it starts once the run is done.
func TestACompactWaitsForTheAnsweringRun(t *testing.T) {
	s, st := newTestServerWithStore(t)
	seedSession(t, s, st, "s-1", "one", "two", "three")
	c := &compactCompactor{answer: agent.CompactAnswer{Summary: "the middle", Keep: 1}}
	mountCompactor(t, s, c)

	run, ok := s.runs.start("s-1")
	if !ok {
		t.Fatal("could not take the run slot")
	}
	done := make(chan struct{})
	go func() {
		_, _ = s.runCompact(context.Background(), "s-1")
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("the compact ran while the model was still answering")
	case <-time.After(150 * time.Millisecond):
	}
	s.runs.finish(run)
	select {
	case <-done:
	case <-time.After(testWaitTimeout):
		t.Fatal("the compact never resumed after the run finished")
	}
	if c.calls != 1 {
		t.Fatalf("compactor ran %d times, want the one queued compact", c.calls)
	}
}

// TestAnUnsavedChatCompactsInMemory pins ruling 5: an eph- chat compacts with no store row,
// the summary lives in the record, and the messages stay visible.
func TestAnUnsavedChatCompactsInMemory(t *testing.T) {
	s, _ := newTestServerWithStore(t)
	const id = "eph-inmemory"
	s.eph.create(id)
	for _, row := range []string{"one", "two", "three"} {
		s.eph.appendHistory(id, core.NewUser(row), time.Now())
		s.eph.appendUser(id, []core.Message{core.NewUser(row)}, time.Now())
	}
	mountCompactor(t, s, &compactCompactor{answer: agent.CompactAnswer{
		Summary: "the middle of it", Keep: 1, ReadTokens: 300, SummaryTokens: 20,
	}})

	code, got, body := compactCall(t, s, id)
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", code, body)
	}
	if !strings.HasPrefix(got.Text, "Done: from 301 to ") {
		t.Fatalf("chat line = %q, want the unsaved chat to compact for real", got.Text)
	}
	wire := s.eph.history(id)
	if len(wire) != 4 {
		t.Fatalf("derived wire = %d messages, want 4 (head + carrier pair + kept tail)", len(wire))
	}
	if !agent.IsCarrierResult(wire[2]) || agent.MessageText(wire[2]) != "the middle of it" {
		t.Fatalf("wire[2] = %#v, want the summary carrier", wire[2])
	}
	if items := s.eph.snapshotItems(id); len(items) != 3 {
		t.Fatalf("visible messages = %d, want the original 3 (a compact moves the context, never the chat)", len(items))
	}
	if _, blocks, ok := s.eph.compactionCarry(id); !ok || len(blocks) != 1 || blocks[0].Before != 301 {
		t.Fatalf("carry = %+v, want the record to hold its compaction with its numbers", blocks)
	}
}

// TestAnUnsavedChatsCompactionTravelsWhenSaved pins the save-later carry: the blocks an
// unsaved chat made land on the session a save writes, and the derived wire keeps the
// summary instead of replaying the folded rows.
func TestAnUnsavedChatsCompactionTravelsWhenSaved(t *testing.T) {
	s, st := newTestServerWithStore(t)
	const id = "eph-carry"
	s.eph.create(id)
	for _, row := range []string{"one", "two", "three", "four"} {
		s.eph.appendHistory(id, core.NewUser(row), time.Now())
	}
	mountCompactor(t, s, &compactCompactor{answer: agent.CompactAnswer{
		Summary: "carried summary", Keep: 1, ReadTokens: 700, SummaryTokens: 30,
	}})
	if code, _, body := compactCall(t, s, id); code != http.StatusOK {
		t.Fatalf("compact: %d (%s)", code, body)
	}

	rows, blocks, ok := s.eph.compactionCarry(id)
	if !ok || len(blocks) != 1 {
		t.Fatalf("carry = %d rows / %d blocks, want the one compact", len(rows), len(blocks))
	}

	ctx := context.Background()
	if err := st.CreateSession(ctx, "saved", "", ""); err != nil {
		t.Fatalf("create: %v", err)
	}
	sink := agent.NewStoreTurnSink(st, "saved", "")
	saved := agent.CarryRows(rows, blocks)
	for _, r := range saved {
		if err := sink.AppendTurnMessage(ctx, r.Message); err != nil {
			t.Fatalf("append: %v", err)
		}
	}
	view, err := st.GetActiveView(ctx, "saved")
	if err != nil {
		t.Fatalf("view: %v", err)
	}
	if len(view.Path) != len(saved) {
		t.Fatalf("saved rows = %d, want %d", len(view.Path), len(saved))
	}
	renamed := func(old int64) int64 {
		for i, r := range saved {
			if r.ID == old {
				return view.Path[i].ID
			}
		}
		return 0
	}
	for _, w := range agent.CarryCompacts(rows, blocks, renamed) {
		if _, err := st.AppendCompact(ctx, "saved", w); err != nil {
			t.Fatalf("append compact: %v", err)
		}
	}
	carried, err := st.ContextBlocks(ctx, "saved")
	if err != nil {
		t.Fatalf("blocks: %v", err)
	}
	if len(carried) != 1 || carried[0].Before != 701 {
		t.Fatalf("saved blocks = %+v, want the carried compact with its numbers", carried)
	}
	wire, err := agent.SessionContext(ctx, st, "saved")
	if err != nil {
		t.Fatalf("context: %v", err)
	}
	if len(wire) != 4 {
		t.Fatalf("saved wire = %d messages, want 4 (head + carrier pair + kept tail)", len(wire))
	}
	if !agent.IsCarrierResult(wire[2]) || agent.MessageText(wire[2]) != "carried summary" {
		t.Fatalf("wire[2] = %#v, want the carried summary", wire[2])
	}
}

// TestAutomaticCompactNoticeReachesTheChatAndTheLog pins the automatic arm's single emit
// point: one call writes omega.log and pushes the chat frame with the same words.
func TestAutomaticCompactNoticeReachesTheChatAndTheLog(t *testing.T) {
	s, _ := newTestServerWithStore(t)
	logs := &captureLogger{}
	offerServices(t, s, map[string]any{"logger": logs})

	run, ok := s.runs.start("s-1")
	if !ok {
		t.Fatal("could not take the run slot")
	}
	sub := s.runs.subscribe(run)
	defer s.runs.unsubscribe(run, sub)

	s.compactNotice(run)(agent.CompactSay(agent.CompactOutcome{
		Compacted: true, Rows: 12, Kept: 4, Before: 5000, After: 800, Block: "blk-1",
	}))

	select {
	case f := <-sub:
		if f.event != "compact_notice" {
			t.Fatalf("frame event = %q, want compact_notice", f.event)
		}
		var payload struct {
			Type  string `json:"type"`
			State string `json:"state"`
			Text  string `json:"text"`
		}
		if err := json.Unmarshal(f.data, &payload); err != nil {
			t.Fatalf("decode frame: %v", err)
		}
		if payload.Type != "compact_notice" || payload.State != agent.CompactStateDone {
			t.Fatalf("payload = %+v, want a done compact_notice", payload)
		}
		if payload.Text != "Done: from 5000 to 800 tokens, 12 messages folded" {
			t.Fatalf("chat line = %q, want the same numbers the log carries", payload.Text)
		}
	case <-time.After(testWaitTimeout):
		t.Fatal("no chat frame for the automatic compact")
	}
	if !logs.contains("compact: done, from 5000 to 800 tokens, 12 messages folded") {
		t.Fatalf("log = %q, want the automatic compact's line", logs.lines())
	}
}

// TestACompactOutlivesTheRequestThatAskedForIt pins ruling 7: the compact runs on a context
// detached from the dispatch request, so a client that walks away (or a request whose one
// minute cap has passed) cannot cancel the work half way. The request here is cancelled
// before the handler even reads it, and the block still lands.
func TestACompactOutlivesTheRequestThatAskedForIt(t *testing.T) {
	s, st := newTestServerWithStore(t)
	seedSession(t, s, st, "s-1", "one", "two", "three")
	mountCompactor(t, s, &compactCompactor{answer: agent.CompactAnswer{
		Summary: "the middle", Keep: 1, ReadTokens: 50, SummaryTokens: 5,
	}})

	reqCtx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodPost, "/commands/dispatch",
		strings.NewReader(`{"name":"/compact","session_id":"s-1"}`)).WithContext(reqCtx)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 even though the request context is dead (%s)", rec.Code, rec.Body)
	}

	blocks, err := st.ContextBlocks(context.Background(), "s-1")
	if err != nil {
		t.Fatalf("blocks: %v", err)
	}
	if len(blocks) != 1 {
		t.Fatalf("blocks = %d, want the compact the dead request asked for", len(blocks))
	}
}

