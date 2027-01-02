package cron

// The quiet mark: a fire in flight reports progress (its heartbeat); a fire that stops
// reporting ages that mark, and the mark is all the console reads to paint the row orange.
// Nothing here stops, blocks or requeues a fire - the mark is advisory by construction.

import (
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// fakeClock is a wall clock the test moves by hand, so a silent fire can age without the
// test sleeping through the window.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func TestSilentFireAgesItsHeartbeat(t *testing.T) {
	r := newTestRunner(t, t.TempDir(), Job{Name: "pulse", Schedule: "0 8 * * *", Prompt: "p"})
	clock := &fakeClock{t: time.Date(2026, 11, 11, 9, 0, 0, 0, time.Local)}
	r.now = clock.now
	r.SetHeartbeatTimeout(30 * time.Second)

	// The fire's child is a separate process that stays running until the test stops it,
	// until the test stops it.
	mark := filepath.Join(t.TempDir(), "started.mark")
	engineStubMarked(t, r, mark)

	if err := r.RunNow("pulse"); err != nil {
		t.Fatalf("RunNow: %v", err)
	}
	waitMark(t, mark)

	row := func() JobInfo {
		t.Helper()
		rows := r.Jobs()
		if len(rows) != 1 {
			t.Fatalf("rows = %d, want 1", len(rows))
		}
		return rows[0]
	}

	first := row()
	if !first.Running {
		t.Fatal("the live fire is not marked running")
	}
	if first.HeartbeatTimeout != 30 {
		t.Fatalf("heartbeat_timeout = %d, want the pushed 30", first.HeartbeatTimeout)
	}
	if want := clock.now().Format(time.RFC3339); first.Heartbeat != want {
		t.Fatalf("heartbeat = %q, want the fire's start tick %q", first.Heartbeat, want)
	}

	// The turn reports nothing: no event, no tick. The mark stays where the fire started,
	// so its age is the silence - which is exactly what the console reads.
	clock.advance(45 * time.Second)
	aged := row()
	if aged.Heartbeat != first.Heartbeat {
		t.Fatalf("the heartbeat advanced with no tick: %q -> %q", first.Heartbeat, aged.Heartbeat)
	}
	at, err := time.ParseInLocation(time.RFC3339, aged.Heartbeat, time.Local)
	if err != nil {
		t.Fatalf("parse heartbeat %q: %v", aged.Heartbeat, err)
	}
	if age := clock.now().Sub(at); age != 45*time.Second {
		t.Fatalf("aged heartbeat reads %s of silence, want 45s", age)
	}
	if age := clock.now().Sub(at); age <= time.Duration(aged.HeartbeatTimeout)*time.Second {
		t.Fatalf("a %s silence does not exceed the %ds window", age, aged.HeartbeatTimeout)
	}

	// A tick moves the mark: the same field a turn event advances mid-fire.
	r.touchHeartbeat("pulse")
	if fresh := row().Heartbeat; fresh != clock.now().Format(time.RFC3339) {
		t.Fatalf("after a tick heartbeat = %q, want %q", fresh, clock.now().Format(time.RFC3339))
	}

	if err := r.StopRun("pulse"); err != nil {
		t.Fatalf("StopRun: %v", err)
	}
	waitUntil(t, func() bool { return !row().Running })
	if hb := row().Heartbeat; hb != "" {
		t.Fatalf("an ended fire left its heartbeat behind: %q", hb)
	}
}

// A fire whose child runs long beats its heartbeat on its own, so its age never grows
// past the quiet window while the fire is alive. The beat's period is the runner's own
// every, made short here so the test can see it move.
func TestLongFireBeatsItsHeartbeat(t *testing.T) {
	r := newTestRunner(t, t.TempDir(), Job{Name: "long", Schedule: "0 8 * * *", Prompt: "p"})
	mark := filepath.Join(t.TempDir(), "started.mark")
	engineStubMarked(t, r, mark)
	r.SetHeartbeatTimeout(30 * time.Second)
	// The test runner's clock is fixed, so a beat would write the same time again.
	// This test reads the real clock, since a beat is about time passing.
	r.now = time.Now
	r.heartbeatEveryFn = 2 * time.Second
	if err := r.RunNow("long"); err != nil {
		t.Fatalf("RunNow: %v", err)
	}
	waitMark(t, mark)
	rows := r.Jobs()
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	first := rows[0].Heartbeat
	// The quiet window is 30s, so the beat is about every 10s. Wait past it.
	time.Sleep(12 * time.Second)
	fresh := r.Jobs()[0].Heartbeat
	if fresh == first {
		t.Fatalf("a live fire's heartbeat never moved in 12s: %q", fresh)
	}
	at, err := time.ParseInLocation(time.RFC3339, fresh, time.Local)
	if err != nil {
		t.Fatalf("parse heartbeat %q: %v", fresh, err)
	}
	if age := time.Now().Sub(at); age > 30*time.Second {
		t.Fatalf("a live fire reads %s of silence, past the 30s window", age)
	}
	if err := r.StopRun("long"); err != nil {
		t.Fatalf("StopRun: %v", err)
	}
	waitUntil(t, func() bool { return !r.Jobs()[0].Running })
}

func TestQuietThresholdFallsBackToTheDefault(t *testing.T) {
	r := newTestRunner(t, t.TempDir(), Job{Name: "nightly", Schedule: "0 8 * * *", Prompt: "p"})
	if got := r.quietThreshold(); got != heartbeatTimeoutDefault {
		t.Fatalf("quietThreshold with no push = %s, want %s", got, heartbeatTimeoutDefault)
	}
	r.SetHeartbeatTimeout(0)
	if got := r.quietThreshold(); got != heartbeatTimeoutDefault {
		t.Fatalf("quietThreshold after a zero push = %s, want the default %s", got, heartbeatTimeoutDefault)
	}
	r.SetHeartbeatTimeout(90 * time.Second)
	if got := r.quietThreshold(); got != 90*time.Second {
		t.Fatalf("quietThreshold after a push = %s, want 90s", got)
	}
	// the row carries the window, so the console needs no second source of truth; an idle
	// row carries no heartbeat at all
	rows := r.Jobs()
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	if rows[0].HeartbeatTimeout != 90 {
		t.Fatalf("row heartbeat_timeout = %d, want 90", rows[0].HeartbeatTimeout)
	}
	if rows[0].Heartbeat != "" {
		t.Fatalf("an idle row carried a heartbeat: %q", rows[0].Heartbeat)
	}
}
