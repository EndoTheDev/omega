package api

// The batched-wake pin: results that settle before the drain runs re-enter in ONE
// wake turn, each row attributed by its own call id - never one run per result.

import (
	"context"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/loop"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/store"
)

func TestWakeBatchesSettledResults(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.CreateSession(context.Background(), "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	muteTitles(t, st, "s1")

	prov := newWakeScripted("step", [][]core.ProviderStreamEvent{finalStep("batched")})
	a := agent.NewAgent(prov, nil, 0)
	a.SetLoopProvider(loop.Loop{})
	s := NewServer(a, nil, st, nil, nil, nil)

	// Hold the drain so both settlements are queued before either can launch: the two
	// wakeHome calls enqueue and then block inside drainWakes on drainMu.
	s.wakes.drainMu.Lock()
	queued := func() int {
		s.wakes.mu.Lock()
		defer s.wakes.mu.Unlock()
		return len(s.wakes.byID["s1"])
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		s.wakeHome("s1", core.YieldResult{ToolCallID: "c1", ToolName: "shell.run", Content: "one"})
	}()
	go func() {
		defer wg.Done()
		s.wakeHome("s1", core.YieldResult{ToolCallID: "c2", ToolName: "files.grep", Content: "two"})
	}()
	waitFor(t, "both results queued behind the held drain", func() bool { return queued() == 2 })
	s.wakes.drainMu.Unlock()
	wg.Wait()

	if n := s.wakeLaunchCount("s1"); n != 1 {
		t.Fatalf("wake launches = %d, want 1 - the batch must re-enter in one turn", n)
	}
	waitFor(t, "both rows in one wake turn", func() bool {
		msgs, err := st.GetMessages(context.Background(), "s1")
		if err != nil {
			return false
		}
		return hasYieldResult(msgs, "c1", core.YieldResult{Content: "one"}) &&
			hasYieldResult(msgs, "c2", core.YieldResult{Content: "two"})
	})
	waitFor(t, "wake run finished", func() bool { return !s.runs.active("s1") })
	if n := s.wakeLaunchCount("s1"); n != 1 {
		t.Fatalf("wake launches after the run = %d, want still 1", n)
	}
}

// TestContinueBatchesOneWake: a restart that carried two lost calls of one home waits at
// boot (the ledger rows stay, no run starts) and the operator's Continue re-enters both in
// ONE wake run - the resume lane is the same batched lane.
func TestContinueBatchesOneWake(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.CreateSession(context.Background(), "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	muteTitles(t, st, "s1")
	for _, pc := range []agent.PendingCall{
		{SessionID: "s1", CallID: "cLost1", ToolName: "shell.run", Arguments: `{}`, DispatchedAt: core.NowISO()},
		{SessionID: "s1", CallID: "cLost2", ToolName: "files.grep", Arguments: `{}`, DispatchedAt: core.NowISO()},
	} {
		if err := st.Register(pc); err != nil {
			t.Fatalf("seed pending call %s: %v", pc.CallID, err)
		}
	}

	prov := newWakeScripted("step", [][]core.ProviderStreamEvent{finalStep("recovering")})
	a := agent.NewAgent(prov, nil, 0)
	a.SetLoopProvider(loop.Loop{})
	s := NewServer(a, nil, st, nil, nil, nil)
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)

	if n := s.wakeLaunchCount("s1"); n != 0 {
		t.Fatalf("boot sweep launched %d wakes, want 0 until Continue", n)
	}
	if left := s.yieldLedger.All(); len(left) != 2 {
		t.Fatalf("boot sweep changed the ledger: %+v, want both rows untouched", left)
	}
	if code, body := postContinue(t, ts, "s1"); code != 200 {
		t.Fatalf("POST /sessions/s1/resume answered %d %q, want 200", code, body)
	}
	if n := s.wakeLaunchCount("s1"); n != 1 {
		t.Fatalf("Continue launched %d wakes, want 1 - the lost calls batch into one turn", n)
	}
	waitFor(t, "both interrupted rows in the one resume turn", func() bool {
		msgs, err := st.GetMessages(context.Background(), "s1")
		if err != nil {
			return false
		}
		return hasInterruptedResult(msgs, "cLost1") && hasInterruptedResult(msgs, "cLost2")
	})
	waitFor(t, "resume run finished", func() bool { return !s.runs.active("s1") })
	if left := s.yieldLedger.All(); len(left) != 0 {
		t.Fatalf("ledger after Continue = %+v, want both rows settled", left)
	}
}

// hasInterruptedResult reports whether the wire holds the interrupted result for callID.
func hasInterruptedResult(msgs []core.Message, callID string) bool {
	for _, m := range msgs {
		if r, ok := m.(core.ToolResult); ok && r.ToolCallID == callID {
			return r.IsError && strings.Contains(r.Content, "interrupted")
		}
	}
	return false
}
