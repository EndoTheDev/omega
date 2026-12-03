package cron

// The quiet mark: a fire in flight reports progress (its heartbeat); a fire that stops
// reporting ages that mark, and the mark is all the console reads to paint the row orange.
// Nothing here stops, blocks or requeues a fire - the mark is advisory by construction.

import (
	"context"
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

	started := make(chan struct{})
	release := make(chan struct{})
	r.runTurn = func(ctx context.Context, sessionID string, job Job, prompt string) (string, error) {
		close(started)
		<-release
		return "", nil
	}

	if err := r.RunNow("pulse"); err != nil {
		t.Fatalf("RunNow: %v", err)
	}
	select {
	case <-started:
	case <-time.After(testWaitTimeout):
		t.Fatal("the fire never reached its turn")
	}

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

	close(release)
	waitUntil(t, func() bool { return !row().Running })
	if hb := row().Heartbeat; hb != "" {
		t.Fatalf("an ended fire left its heartbeat behind: %q", hb)
	}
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
