package api

// server_compact_say_test.go: the compact's four moments as a human meets them (chat line
// and log line from ONE decision), the queue around a running compact, the unsaved chat's
// in-memory compact and the carry a later save inherits.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// TestCompactSpeaksDoneAndSkipInChatAndLog pins two of the four moments end to end: the
// dispatch answer (the chat line) and omega.log (the log line) quote the same numbers, and
// the X they quote is the count the start line logged - one baseline, never two scales.
func TestCompactSpeaksDoneAndSkipInChatAndLog(t *testing.T) {
	s, st := newTestServerWithStore(t)
	logs := &captureLogger{}
	mountCompactorWithLog(t, s, &compactCompactor{answer: agent.CompactAnswer{
		Summary: "the middle of it", Keep: 1, ReadTokens: 200, SummaryTokens: 60,
	}}, logs)
	row := strings.Repeat("one two three ", 27) // 28 * 3 rows of 364 chars ~ 273 tokens
	seedSession(t, s, st, "s-1", row, row, row)
	base := s.compactBefore(context.Background(), "s-1")
	if base <= 0 {
		t.Fatalf("baseline = %d, want a real count to pin against", base)
	}

	code, got, body := compactCall(t, s, "s-1")
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", code, body)
	}
	if want := fmt.Sprintf("Done: from %d to ", base); !strings.HasPrefix(got.Text, want) {
		t.Fatalf("chat line = %q, want it to open %q (the number the start line logged)", got.Text, want)
	}
	if got.Compact == nil || got.Compact.State != agent.CompactStateDone || got.Compact.Before != base {
		t.Fatalf("report = %+v, want done with the start line's count", got.Compact)
	}
	if !logs.contains(fmt.Sprintf("compact: start, %d tokens before", base)) {
		t.Fatalf("log = %q, want the start line with the same %d", logs.lines(), base)
	}
	if !logs.contains(fmt.Sprintf("compact: done, from %d to %d", base, got.Compact.After)) {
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

// TestCompactGateAdmitsOneWaiterAtATime pins the review's first finding: after a waiter
// wakes it re-reads the mark, so two compacts can never run beside each other on one
// session, and busy() stays true until the LAST release.
func TestCompactGateAdmitsOneWaiterAtATime(t *testing.T) {
	var g compactGate
	first, ok := g.enter(context.Background(), "s-1")
	if !ok {
		t.Fatal("the first compact was refused")
	}
	inside := make(chan struct{}, 3)
	releases := make(chan func(), 3)
	for i := 0; i < 2; i++ {
		go func() {
			release, admitted := g.enter(context.Background(), "s-1")
			if !admitted {
				return
			}
			inside <- struct{}{}
			releases <- release
		}()
	}
	// Neither waiter gets in while the first holds the mark.
	select {
	case <-inside:
		t.Fatal("a compact entered while another one held the session")
	case <-time.After(150 * time.Millisecond):
	}
	if !g.busy("s-1") {
		t.Fatal("busy = false while a compact held the session")
	}

	first()
	// Exactly one waiter takes the freed mark.
	select {
	case <-inside:
	case <-time.After(testWaitTimeout):
		t.Fatal("no waiter entered after the first released")
	}
	second := <-releases
	// The other waiter is still outside, and the session still reads busy.
	select {
	case <-inside:
		t.Fatal("two compacts ran at once on one session")
	case <-time.After(150 * time.Millisecond):
	}
	if !g.busy("s-1") {
		t.Fatal("busy went false while a compact still ran")
	}

	second()
	select {
	case <-inside:
	case <-time.After(testWaitTimeout):
		t.Fatal("the last waiter never entered")
	}
	third := <-releases
	if !g.busy("s-1") {
		t.Fatal("busy went false before the last release")
	}
	third()
	if g.busy("s-1") {
		t.Fatal("busy stayed true after the last release")
	}
}

// TestAnUnsavedChatsRunCarriesItsCompactRecorder pins the review's second finding: an eph
// run's turn sink is its own compact recorder, so the automatic arm's block lands in the
// record and the NEXT run derives the shortened wire.
func TestAnUnsavedChatsRunCarriesItsCompactRecorder(t *testing.T) {
	s, _ := newTestServerWithStore(t)
	const id = "eph-run"
	s.eph.create(id)
	row := strings.Repeat("one two three ", 27)
	for i := 0; i < 3; i++ {
		s.eph.appendHistory(id, core.NewUser(row), time.Now())
	}
	ctx := agent.WithTurnSink(context.Background(), s.turnSinkFor(chatRequest{Ephemeral: true, SessionID: id}))
	rec := agent.CompactRecorderFromContext(ctx)
	if rec == nil {
		t.Fatal("an unsaved chat's run has no compact recorder: the automatic arm's block cannot land")
	}
	block, err := rec.RecordCompact(ctx, "the middle of it", 1, agent.CompactNums{Before: 273, After: 60})
	if err != nil {
		t.Fatalf("RecordCompact: %v", err)
	}
	if block.ID == "" || block.From == 0 || block.To == 0 || block.Before != 273 {
		t.Fatalf("block = %+v, want a real span carrying the numbers", block)
	}
	wire := s.eph.history(id)
	if len(wire) != 4 {
		t.Fatalf("derived wire = %d messages, want 4 (head + carrier pair + kept tail)", len(wire))
	}
	if !agent.IsCarrierResult(wire[2]) || agent.MessageText(wire[2]) != "the middle of it" {
		t.Fatalf("wire[2] = %#v, want the summary carrier the next run reads", wire[2])
	}
}

// TestASendDuringACompactWaitsThenGoesOut pins ruling 4's first half: while the compact
// holds the session the send parks (202 + a visible row), and it goes out against the
// shortened chat once the compact is done.
func TestASendDuringACompactWaitsThenGoesOut(t *testing.T) {
	s, st := newTestServerWithStore(t)
	seedSession(t, s, st, "s-1", "one", "two", "three")

	release, ok := s.compacts.enter(context.Background(), "s-1")
	if !ok {
		t.Fatal("the compact gate refused a free session")
	}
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
	row := strings.Repeat("one two three ", 27)
	for i := 0; i < 3; i++ {
		s.eph.appendHistory(id, core.NewUser(row), time.Now())
		s.eph.appendUser(id, []core.Message{core.NewUser(row)}, time.Now())
	}
	mountCompactor(t, s, &compactCompactor{answer: agent.CompactAnswer{
		Summary: "the middle of it", Keep: 1, ReadTokens: 200, SummaryTokens: 20,
	}})
	base := s.compactBefore(context.Background(), id)
	if base <= 0 {
		t.Fatalf("baseline = %d, want a real count", base)
	}

	code, got, body := compactCall(t, s, id)
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", code, body)
	}
	if want := fmt.Sprintf("Done: from %d to ", base); !strings.HasPrefix(got.Text, want) {
		t.Fatalf("chat line = %q, want the unsaved chat to compact for real (%q)", got.Text, want)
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
	if _, blocks, ok := s.eph.compactionCarry(id); !ok || len(blocks) != 1 || blocks[0].Before != base {
		t.Fatalf("carry = %+v, want the record to hold its compaction with the baseline %d", blocks, base)
	}
}

// TestAnUnsavedChatsCompactionTravelsWhenSaved pins the save-later carry: the blocks an
// unsaved chat made land on the session a save writes, and the derived wire keeps the
// summary instead of replaying the folded rows.
func TestAnUnsavedChatsCompactionTravelsWhenSaved(t *testing.T) {
	s, st := newTestServerWithStore(t)
	const id = "eph-carry"
	s.eph.create(id)
	row := strings.Repeat("one two three ", 27)
	for i := 0; i < 4; i++ {
		s.eph.appendHistory(id, core.NewUser(row), time.Now())
	}
	mountCompactor(t, s, &compactCompactor{answer: agent.CompactAnswer{
		Summary: "carried summary", Keep: 1, ReadTokens: 250, SummaryTokens: 30,
	}})
	base := s.compactBefore(context.Background(), id)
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
	if len(carried) != 1 || carried[0].Before != base {
		t.Fatalf("saved blocks = %+v, want the carried compact with the baseline %d", carried, base)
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
