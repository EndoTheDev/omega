package api

// Ephemeral yield-lane tests. The `eph-` lane rides the same dispatch + wake machinery
// over a MEMORY-backed pending-calls table (sessionTypedLedger) - an ephemeral
// session's pending call never lands in the store, restart eats its results (the mode's
// own contract, pinned here as boot-recovery behavior), and a home that closed mid-call
// drops the settled result instead of re-queueing it forever.

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/loop"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/store"
)

// ephSpyStore wraps the real store and records every pending-call Register that names.
// A row that never reaches the store cannot be asserted off the table (Settle would
// have deleted it), so the CALL is the pin.
type ephSpyStore struct {
	*store.Store
	mu          sync.Mutex
	ephRegister []agent.PendingCall
}

func (s *ephSpyStore) Register(pc agent.PendingCall) error {
	if isEphemeralID(pc.SessionID) {
		s.mu.Lock()
		s.ephRegister = append(s.ephRegister, pc)
		s.mu.Unlock()
	}
	return s.Store.Register(pc)
}

// TestEphemeralYieldSliceEndToEnd: the session-type parity pin. One ephemeral /chat
// whose completion calls a yield-class tool: the turn ends yielded (loop-back
// degradation is gone for eph runs), the settled result re-enters through the wake path
// as a second run bound to the eph session, the result lands in the registry's history
// AFTER the assistant that carries the call (flush-before-result), and the DURABLE
// store never receives the pending call - the eph lane is memory-backed.
//
// The probe is GATED: it settles only once the send's stream has closed, so the
// natural-end boundary always sees the call outstanding. That boundary has two legal
// ends - an outstanding call yields and its result re-enters as a wake run, a result
// that already settled joins the live turn and the run ends "stop" (one delivery law;
// agent/loop's TestWakeResultAtRunEndJoinsTheRun). Which one wins is a settle-timing
// race, so an ungated probe makes a "yielded is the only end" pin a coin flip.
func TestEphemeralYieldSliceEndToEnd(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	spy := &ephSpyStore{Store: st}
	prov := newWakeScripted("step", [][]core.ProviderStreamEvent{
		{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{
				ID: "c1", Name: "probe", Arguments: map[string]any{"msg": "hi"},
			}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		finalStep("done"),
	})
	started := make(chan struct{})
	release := make(chan struct{})
	var startedOnce, releaseOnce sync.Once
	releaseNow := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseNow)
	tools := map[string]core.Tool{"probe": {
		Description: "probe (yield-class)",
		Yield:       true,
		Run: func(_ context.Context, args map[string]any) (string, error) {
			startedOnce.Do(func() { close(started) })
			<-release
			msg, _ := args["msg"].(string)
			return "async:" + msg, nil
		},
	}}
	a := agent.NewAgent(prov, nil, 0)
	a.SetLoopProvider(loop.Loop{})
	s := NewServer(a, tools, spy, nil, nil, nil)

	id, events := ephemeralChat(t, s, "", "hello ephemeral", nil)
	yielded := false
	for _, f := range events {
		if f.event == "agent_end" {
			var end struct {
				FinishReason string `json:"finish_reason"`
			}
			if err := json.Unmarshal(f.data, &end); err != nil {
				t.Fatalf("decode agent_end: %v", err)
			}
			if end.FinishReason != "yielded" {
				t.Errorf("agent_end finish_reason = %q, want yielded (no loop-back degrade for eph runs)", end.FinishReason)
			}
			yielded = true
		}
	}
	if !yielded {
		t.Fatal("no agent_end frame in the send's stream")
	}

	select {
	case <-started:
	case <-time.After(testWaitTimeout):
		t.Fatal("the yield-class call was never dispatched")
	}
	// The stream is over: the call can settle now and only the wake path is left.
	releaseNow()

	deadline := time.Now().Add(testWaitTimeout)
	seen := false
	for time.Now().Before(deadline) && !seen {
		seen = hasYieldResult(s.eph.history(id), "c1", core.YieldResult{Content: "async:hi"})
		time.Sleep(10 * time.Millisecond)
	}
	if !seen {
		t.Fatalf("the wake run never landed the probe result in the eph registry (id %s)", id)
	}
	answered := func(want string) bool {
		for _, m := range s.eph.history(id) {
			if a, ok := m.(core.Assistant); ok && strings.Contains(a.Content, want) {
				return true
			}
		}
		return false
	}
	waitFor(t, "the wake run landed its answer", func() bool { return answered("done") })
	callIdx, resultIdx := -1, -1
	for i, m := range s.eph.history(id) {
		if as, ok := m.(core.Assistant); ok {
			for _, c := range as.ToolCalls {
				if c.ID == "c1" {
					callIdx = i
				}
			}
		}
		if y, ok := m.(core.YieldResult); ok && y.ToolCallID == "c1" {
			resultIdx = i
		}
	}
	if callIdx == -1 || resultIdx == -1 || callIdx > resultIdx {
		t.Errorf("order broken: assistant(call) index %d, yield_result index %d", callIdx, resultIdx)
	}

	// The result re-entered as a SECOND run: a wake launch, not the run that dispatched
	// the call. (An absorbed settle would show the same history but zero wake launches.)
	if n := s.wakeLaunchCount(id); n != 1 {
		t.Errorf("wake launches = %d, want 1 (the settled result re-entered as a wake run)", n)
	}

	// The routing law: no pending call for the eph home ever reached the durable table.
	spy.mu.Lock()
	leaks := append([]agent.PendingCall(nil), spy.ephRegister...)
	spy.mu.Unlock()
	if len(leaks) != 0 {
		for _, pc := range leaks {
			t.Errorf("eph pending call reached the durable store: %+v", pc)
		}
	}
	if left := s.ephLedger.All(); len(left) != 0 {
		t.Errorf("eph ledger holds unsettled rows: %+v", left)
	}
	if left := st.All(); len(left) != 0 {
		t.Errorf("durable ledger holds unsettled rows: %+v", left)
	}
	waitFor(t, "wake run finished", func() bool { return !s.runs.active(id) })
	if s.wakes.parkedNow(id) {
		t.Error("a 1-wake eph slice parked the home")
	}
}

// TestSessionTypedLedgerRoutesByNamespace: the composite.
func TestSessionTypedLedgerRoutesByNamespace(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	eph := agent.NewMemYieldLedger()
	l := sessionTypedLedger{durable: func() agent.YieldLedger { return st }, ephemeral: eph}

	if err := l.Register(agent.PendingCall{SessionID: "eph-x1", CallID: "ce", ToolName: "probe", DispatchedAt: core.NowISO()}); err != nil {
		t.Fatalf("register eph: %v", err)
	}
	if err := l.Register(agent.PendingCall{SessionID: "s1", CallID: "cd", ToolName: "probe", DispatchedAt: core.NowISO()}); err != nil {
		t.Fatalf("register durable: %v", err)
	}

	if got := st.Pending("eph-x1"); len(got) != 0 {
		t.Errorf("eph entry in the durable lane: %+v", got)
	}
	if got := eph.Pending("s1"); len(got) != 0 {
		t.Errorf("durable entry in the eph lane: %+v", got)
	}
	if got := l.Pending("eph-x1"); len(got) != 1 || got[0].CallID != "ce" {
		t.Errorf("Pending(eph) = %+v, want the one eph call", got)
	}
	if got := l.Pending("s1"); len(got) != 1 || got[0].CallID != "cd" {
		t.Errorf("Pending(durable) = %+v, want the one durable call", got)
	}
	if all := l.All(); len(all) != 2 {
		t.Errorf("All() = %+v, want both lanes' entries", all)
	}

	if err := l.Settle("eph-x1", "ce"); err != nil {
		t.Fatalf("settle eph: %v", err)
	}
	if got := l.Pending("eph-x1"); len(got) != 0 {
		t.Errorf("eph entry survived its settle: %+v", got)
	}
	if got := l.Pending("s1"); len(got) != 1 {
		t.Errorf("durable entry eaten by the eph settle: %+v", got)
	}
}

// TestBootSweepLeavesEphemeralResidue: the restart-loss contract. The eph lane is
// memory-backed, so a boot never carries its entries; the one durable shape that can still
// name an `eph-` session is upgrade residue from a pre-split build. The sweep changes
// nothing at all: both ledger rows stay as they are, no run starts, the eph id answers no
// cut run and no eph home wakes.
func TestBootSweepLeavesEphemeralResidue(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.CreateSession(context.Background(), "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := st.Register(agent.PendingCall{SessionID: "eph-residue", CallID: "cE", ToolName: "probe", Arguments: `{}`, DispatchedAt: core.NowISO()}); err != nil {
		t.Fatalf("seed eph residue: %v", err)
	}
	if err := st.Register(agent.PendingCall{SessionID: "s1", CallID: "cD", ToolName: "probe", Arguments: `{}`, DispatchedAt: core.NowISO()}); err != nil {
		t.Fatalf("seed durable row: %v", err)
	}

	scripts := [][]core.ProviderStreamEvent{finalStep("recovering")}
	prov := newWakeScripted("step", scripts)
	a := agent.NewAgent(prov, nil, 0)
	a.SetLoopProvider(loop.Loop{})
	s := NewServer(a, nil, st, nil, nil, nil)

	left := s.yieldLedger.All()
	if len(left) != 2 {
		t.Fatalf("boot sweep changed the ledger: %+v, want both rows untouched", left)
	}
	seen := map[string]bool{}
	for _, pc := range left {
		seen[pc.SessionID+"\x00"+pc.CallID] = true
	}
	if !seen["eph-residue\x00cE"] || !seen["s1\x00cD"] {
		t.Errorf("boot sweep rows = %+v, want eph-residue/cE and s1/cD", left)
	}
	if n := s.wakeLaunchCount("s1"); n != 0 {
		t.Errorf("boot sweep launched %d durable wake runs, want 0 until Continue", n)
	}
	if got := prov.calls.Load(); got != 0 {
		t.Errorf("boot sweep made %d model calls, want 0", got)
	}
	if s.cutRun("eph-residue") {
		t.Error("an ephemeral session answered a cut run - its chat gets no Continue line")
	}
	if !s.cutRun("s1") {
		t.Error("the durable sibling answered no cut run")
	}

	// The residue never woke: no run ever took its id, and nothing sits re-queued in
	// its FIFO waiting for a home that will never exist.
	s.wakes.mu.Lock()
	ghost := s.wakes.byID["eph-residue"]
	s.wakes.mu.Unlock()
	if len(ghost) != 0 {
		t.Errorf("eph residue re-queued for a dead home: %+v", ghost)
	}
	if s.eph.get("eph-residue") != nil {
		t.Error("boot sweep resurrected an eph home")
	}
}

// TestWakeDroppedWhenEphemeralHomeGone: a result settling after its eph home closed (or
// the process restarted around it) is dropped at the launch gate - the re-entry
// contract died with the home. The queue must not hold it forever; a parked-style note
// is pointless (there is no transcript to pin it to).
func TestWakeDroppedWhenEphemeralHomeGone(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	prov := newWakeScripted("step", [][]core.ProviderStreamEvent{finalStep("never")})
	a := agent.NewAgent(prov, nil, 0)
	a.SetLoopProvider(loop.Loop{})
	s := NewServer(a, nil, st, nil, nil, nil)

	s.wakeHome("eph-gone", core.YieldResult{ToolCallID: "c1", ToolName: "probe", Content: "late"})

	s.wakes.mu.Lock()
	left := s.wakes.byID["eph-gone"]
	s.wakes.mu.Unlock()
	if len(left) != 0 {
		t.Errorf("settled result for a gone eph home re-queued: %+v", left)
	}
	if s.runs.active("eph-gone") {
		t.Error("a wake run launched against a gone eph home")
	}
}

// TestEphemeralLedgerKeepsPendingThroughSettle: the eph lane's rows are readable while
// the call is still outstanding (the compactor's never-compact law and the wake turn's
// sibling placeholders read the same table), and settle-then-inject leaves it empty.
func TestEphemeralLedgerKeepsPendingThroughSettle(t *testing.T) {
	s, _ := newTestServerWithStore(t)
	pc := agent.PendingCall{SessionID: "eph-live", CallID: "c1", ToolName: "probe", DispatchedAt: core.NowISO()}
	if err := s.yieldLedger.Register(pc); err != nil {
		t.Fatalf("register: %v", err)
	}
	if got := s.yieldLedger.Pending("eph-live"); len(got) != 1 || got[0].CallID != "c1" {
		t.Fatalf("eph lane Pending = %+v, want the registered call", got)
	}
	if err := s.yieldLedger.Settle("eph-live", "c1"); err != nil {
		t.Fatalf("settle: %v", err)
	}
	if got := s.yieldLedger.Pending("eph-live"); len(got) != 0 {
		t.Errorf("eph lane holds a settled row: %+v", got)
	}
}
