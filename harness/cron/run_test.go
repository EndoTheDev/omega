package cron

// run.go's roundtrip: Run now starts one fire the schedule did not order, Stop run cancels
// the live one, and both routes answer the fresh job set (running carries the live mark).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/harness/delegate"
)

// waitUntil is the package's bounded wait: it catches a HANG, never correctness (the
// gate law's test-wait rule).
func waitUntil(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(testWaitTimeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not reached within " + testWaitTimeout.String())
}

// blockingRunner hands back a runner whose fire starts a child that stays running until
// it is stopped. The child is a separate process, so it tells the test it started by a
// line in the mark file.
func blockingRunner(t *testing.T) (*Runner, *atomic.Int32, chan struct{}, chan string) {
	t.Helper()
	r := newTestRunner(t, t.TempDir(), Job{Name: "pulse", Schedule: "0 8 * * *", Prompt: "p"})
	mark := filepath.Join(t.TempDir(), "started.mark")
	engineStubMarked(t, r, mark)
	var calls atomic.Int32
	started := make(chan struct{}, 4)
	canceled := make(chan string, 4)
	go func() {
		waitMark(t, mark)
		calls.Add(1)
		started <- struct{}{}
		// The child's end is seen by the fire clearing, and the name is sent then.
		// A job can leave the list while its fire runs, so a row is read only when one is
		// there.
		deadline := time.Now().Add(testWaitTimeout)
		for time.Now().Before(deadline) {
			rows := r.Jobs()
			if len(rows) == 0 || !rows[0].Running {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		canceled <- "pulse"
	}()
	return r, &calls, started, canceled
}

// waitCleared polls until the job's row is no longer running: the sign that the child
// was stopped.
func waitCleared(t *testing.T, r *Runner) {
	t.Helper()
	waitUntil(t, func() bool { return len(r.Jobs()) == 1 && !r.Jobs()[0].Running })
}

// A fire shows in the run history while it runs, with the running status and no end,
// and the same row is filled in when the fire ends. A reader between the two writes
// sees a running row, never a missing one.
func TestRunHistoryShowsAFireWhileItRuns(t *testing.T) {
	r := newTestRunner(t, t.TempDir(), Job{Name: "live", Schedule: "0 8 * * *", Prompt: "p"})
	mark := filepath.Join(t.TempDir(), "started.mark")
	engineStubMarked(t, r, mark)
	if err := r.RunNow("live"); err != nil {
		t.Fatalf("RunNow: %v", err)
	}
	waitMark(t, mark)
	runs, err := r.Runs("live")
	if err != nil {
		t.Fatalf("Runs while running: %v", err)
	}
	if len(runs) != 1 {
		t.Fatalf("runs while running = %d, want 1", len(runs))
	}
	running := runs[0]
	if running.Status != "running" {
		t.Fatalf("status while running = %q, want running", running.Status)
	}
	if running.Finished != "" {
		t.Fatalf("a running row has an end: %q", running.Finished)
	}
	if err := r.StopRun("live"); err != nil {
		t.Fatalf("StopRun: %v", err)
	}
	waitUntil(t, func() bool { return !r.isRunning("live") })
	after, err := r.Runs("live")
	if err != nil {
		t.Fatalf("Runs after the stop: %v", err)
	}
	if len(after) != 1 {
		t.Fatalf("runs after the stop = %d, want the same one row", len(after))
	}
	if after[0].ID != running.ID {
		t.Fatalf("the stopped fire's row changed id: %q, want %q", after[0].ID, running.ID)
	}
	if after[0].Status != "stopped" {
		t.Fatalf("the stopped fire's status = %q, want stopped. A stop a person asked for is not a failed run.", after[0].Status)
	}
	if after[0].Error != "stopped by a request" {
		t.Fatalf("the stopped fire's note = %q, want stopped by a request", after[0].Error)
	}
}

// A fire ended by a shutdown is not recorded as stopped. The scheduler's context
// ends when omega stops, and every fire's context ends with it, but nobody asked for
// that stop. The record then reads as an error with the kill's reason, never as a stop
// by a request.
func TestAFireEndedByAShutdownIsNotRecordedAsStopped(t *testing.T) {
	r := newTestRunner(t, t.TempDir(), Job{Name: "shutdown", Schedule: "0 8 * * *", Prompt: "p"})
	mark := filepath.Join(t.TempDir(), "started.mark")
	engineStubMarked(t, r, mark)
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.fire(parent, r.jobsSnapshot()[0], r.now())
	waitMark(t, mark)
	// The shutdown ends the parent context, with no call to the stop door.
	cancel()
	waitUntil(t, func() bool { return !r.isRunning("shutdown") })
	runs, err := r.Runs("shutdown")
	if err != nil {
		t.Fatalf("Runs: %v", err)
	}
	if len(runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(runs))
	}
	if runs[0].Status == "stopped" {
		t.Fatalf("a fire ended by a shutdown is recorded as stopped: %+v", runs[0])
	}
	if runs[0].Error == "stopped by a request" {
		t.Fatalf("a fire ended by a shutdown carries the stop note: %+v", runs[0])
	}
}

func TestRunNowStartsOneFireAndStopCancelsIt(t *testing.T) {
	r, calls, started, _ := blockingRunner(t)

	if err := r.RunNow("pulse"); err != nil {
		t.Fatalf("RunNow: %v", err)
	}
	select {
	case <-started:
	case <-time.After(testWaitTimeout):
		t.Fatal("RunNow never started a fire")
	}
	// the live mark rides the job row the console renders
	waitUntil(t, func() bool {
		rows := r.Jobs()
		return len(rows) == 1 && rows[0].Running
	})

	// a second run-now while the fire is in flight is a loud refusal, never a queue
	if err := r.RunNow("pulse"); !errors.Is(err, ErrJobRunning) {
		t.Fatalf("second RunNow = %v, want ErrJobRunning", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("runTurn calls = %d, want 1", calls.Load())
	}

	if err := r.StopRun("pulse"); err != nil {
		t.Fatalf("StopRun: %v", err)
	}
	// A stop is proven by the fire clearing, by no live record being left, and by the
	// child itself being gone: a child left alive would hold the job's next fire. The
	// engine lists its live children by process, so a stopped one leaves that list.
	waitCleared(t, r)
	waitUntil(t, func() bool { return len(r.Live()) == 0 })
	waitUntil(t, func() bool { return len(delegate.NewDelegate().Running()) == 0 })

	// the stopped fire still landed its last-status record (the row's voice)
	if row := r.Jobs()[0]; row.Status == "" {
		t.Fatalf("stopped fire left no status record: %+v", row)
	}
	if err := r.StopRun("pulse"); !errors.Is(err, ErrJobNotRunning) {
		t.Fatalf("StopRun on an idle job = %v, want ErrJobNotRunning", err)
	}
}

func TestRunNowBypassesTheEnabledFlag(t *testing.T) {
	off := false
	r := newTestRunner(t, t.TempDir(), Job{Name: "paused", Schedule: "0 8 * * *", Prompt: "p", Enabled: &off})
	// A fire that reached its child left the child's answer in the run record.
	engineStub(t, r, "answer", "done")
	if err := r.RunNow("paused"); err != nil {
		t.Fatalf("RunNow on a paused job: %v", err)
	}
	waitUntil(t, func() bool {
		runs, err := r.Runs("paused")
		return err == nil && len(runs) == 1
	})
	if err := r.RunNow("ghost"); err == nil {
		t.Fatal("RunNow on an unknown key answered nil")
	}
	// The turn ending is not the fire ending: cronstate.json is written after it. Wait
	// for the guard, the last handle the fire releases, so TempDir cleanup never races.
	waitUntil(t, func() bool { return !r.isRunning("paused") })
}

func TestCronRunRoutesRoundtrip(t *testing.T) {
	r, _, started, _ := blockingRunner(t)
	p := &Plugin{runner: r}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/cron/run", bytes.NewBufferString(`{"key":"pulse"}`))
	p.handleRun(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /cron/run = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	var rows []JobInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
		t.Fatalf("run answer decode: %v", err)
	}
	if len(rows) != 1 || !rows[0].Running {
		t.Fatalf("run answer = %+v, want one running row", rows)
	}
	select {
	case <-started:
	case <-time.After(testWaitTimeout):
		t.Fatal("the route never started the fire")
	}

	// stop answers the fresh set with the live mark gone
	stop := httptest.NewRecorder()
	p.handleStop(stop, httptest.NewRequest(http.MethodPost, "/cron/stop", bytes.NewBufferString(`{"key":"pulse"}`)))
	if stop.Code != http.StatusOK {
		t.Fatalf("POST /cron/stop = %d (%s), want 200", stop.Code, stop.Body.String())
	}
	// A stop only cancels: the fire lands its last-status and run record after the route
	// returns. Wait for the goroutine to exit, or TempDir cleanup races that write.
	waitUntil(t, func() bool { return !r.isRunning("pulse") })

	// refusals: unknown key 404, missing key 400, GET 405, idle stop 409
	idle := httptest.NewRecorder()
	p.handleStop(idle, httptest.NewRequest(http.MethodPost, "/cron/stop", bytes.NewBufferString(`{"key":"pulse"}`)))
	if idle.Code != http.StatusConflict {
		t.Fatalf("idle stop = %d, want 409", idle.Code)
	}
	ghost := httptest.NewRecorder()
	p.handleRun(ghost, httptest.NewRequest(http.MethodPost, "/cron/run", bytes.NewBufferString(`{"key":"ghost"}`)))
	if ghost.Code != http.StatusNotFound {
		t.Fatalf("unknown key run = %d, want 404", ghost.Code)
	}
	missing := httptest.NewRecorder()
	p.handleRun(missing, httptest.NewRequest(http.MethodPost, "/cron/run", bytes.NewBufferString(`{}`)))
	if missing.Code != http.StatusBadRequest {
		t.Fatalf("missing key run = %d, want 400", missing.Code)
	}
	nope := httptest.NewRecorder()
	p.handleRun(nope, httptest.NewRequest(http.MethodGet, "/cron/run", nil))
	if nope.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /cron/run = %d, want 405", nope.Code)
	}
	unmounted := httptest.NewRecorder()
	(&Plugin{}).handleRun(unmounted, httptest.NewRequest(http.MethodPost, "/cron/run", bytes.NewBufferString(`{"key":"pulse"}`)))
	if unmounted.Code != http.StatusNotImplemented {
		t.Fatalf("unmounted run = %d, want 501", unmounted.Code)
	}
}

// TestLiveFiresListAndStopByKey pins the omega ps/stop face of the runner: a fire in
// flight is listed with its key and owning pid, StopFire cancels it here, and the live
// list is empty once the fire has ended.
func TestLiveFiresListAndStopByKey(t *testing.T) {
	r, _, started, canceled := blockingRunner(t)
	if len(r.Live()) != 0 {
		t.Fatalf("idle runner listed live fires: %+v", r.Live())
	}
	if err := r.RunNow("pulse"); err != nil {
		t.Fatalf("RunNow: %v", err)
	}
	select {
	case <-started:
	case <-time.After(testWaitTimeout):
		t.Fatal("RunNow never started a fire")
	}
	fires := r.Live()
	if len(fires) != 1 || fires[0].Key != "pulse" || fires[0].OwnerPID != os.Getpid() || fires[0].StartedAt == 0 {
		t.Fatalf("Live() = %+v, want the pulse fire owned by this process", fires)
	}
	if err := r.StopFire("pulse"); err != nil {
		t.Fatalf("StopFire: %v", err)
	}
	select {
	case <-canceled:
	case <-time.After(testWaitTimeout):
		t.Fatal("StopFire never cancelled the live turn")
	}
	// The live record leaves before the fire's last handles; wait for the guard so the
	// StopFire refusals below read an idle runner.
	waitUntil(t, func() bool { return len(r.Live()) == 0 && !r.isRunning("pulse") })
	if err := r.StopFire("pulse"); !errors.Is(err, ErrJobNotRunning) {
		t.Fatalf("StopFire on an idle job = %v, want ErrJobNotRunning", err)
	}
	if err := r.StopFire("ghost"); !errors.Is(err, ErrJobNotRunning) {
		t.Fatalf("StopFire on an unknown key = %v, want ErrJobNotRunning", err)
	}
}

// TestStopRequestFromAnotherOmegaReachesTheOwner pins the cross-process stop: a runner
// that does not own the fire queues a stop request on the shared home, the owning
// runner's poll drains it and cancels the live turn, and the request is gone afterwards.
// A request addressed to a different live owner is left alone by other runners.
func TestStopRequestFromAnotherOmegaReachesTheOwner(t *testing.T) {
	owner, _, started, canceled := blockingRunner(t)
	if err := owner.RunNow("pulse"); err != nil {
		t.Fatalf("RunNow: %v", err)
	}
	select {
	case <-started:
	case <-time.After(testWaitTimeout):
		t.Fatal("RunNow never started a fire")
	}

	other := NewRunner(&Config{Jobs: []Job{{Name: "pulse", Schedule: "0 8 * * *", Prompt: "p"}}}, owner.home)
	if fires := other.Live(); len(fires) != 1 || fires[0].Key != "pulse" {
		t.Fatalf("the other omega did not list the fire: %+v", fires)
	}
	// A request addressed to another live owner must survive a foreign drain untouched
	// and leave the fire running.
	if err := other.writeStopRequest("pulse", os.Getppid()); err != nil {
		t.Fatalf("writeStopRequest (other owner): %v", err)
	}
	other.applyStopRequests()
	select {
	case <-canceled:
		t.Fatal("a foreign owner's stop request cancelled the fire")
	case <-time.After(100 * time.Millisecond):
	}
	if entries, err := os.ReadDir(other.stopRequestDir()); err != nil || len(entries) != 1 {
		t.Fatalf("a foreign owner's stop request was dropped (err %v, entries %v)", err, entries)
	}

	if err := other.writeStopRequest("pulse", os.Getpid()); err != nil {
		t.Fatalf("writeStopRequest: %v", err)
	}
	owner.applyStopRequests()
	select {
	case <-canceled:
	case <-time.After(testWaitTimeout):
		t.Fatal("the owner never cancelled on the queued stop request")
	}
	waitUntil(t, func() bool { return len(other.Live()) == 0 })
	entries, err := os.ReadDir(other.stopRequestDir())
	if err == nil && len(entries) != 0 {
		t.Fatalf("the queued stop request survived the drain: %v", entries)
	}
}

// TestStopFireOnRemovedJob pins omega stop on a fire whose job was removed from
// crons.yaml while it ran: the fire stays listed, StopFire cancels it by key alone,
// and StopRun (the HTTP route) keeps its unknown-job refusal.
func TestStopFireOnRemovedJob(t *testing.T) {
	r, _, started, canceled := blockingRunner(t)
	if err := r.RunNow("pulse"); err != nil {
		t.Fatalf("RunNow: %v", err)
	}
	select {
	case <-started:
	case <-time.After(testWaitTimeout):
		t.Fatal("RunNow never started a fire")
	}
	r.applyReload(context.Background(), &Config{})
	if fires := r.Live(); len(fires) != 1 || fires[0].Key != "pulse" {
		t.Fatalf("after job removal Live() = %+v, want the pulse fire still listed", fires)
	}
	var unknown UnknownJobError
	if err := r.StopRun("pulse"); !errors.As(err, &unknown) {
		t.Fatalf("StopRun on a removed job = %v, want UnknownJobError", err)
	}
	if err := r.StopFire("pulse"); err != nil {
		t.Fatalf("StopFire on a removed job: %v", err)
	}
	select {
	case <-canceled:
	case <-time.After(testWaitTimeout):
		t.Fatal("StopFire on a removed job never cancelled the live turn")
	}
	waitUntil(t, func() bool { return len(r.Live()) == 0 })
}

// TestStopRequestForARemovedJobStillCancels pins the cross-process omega stop on a
// removed job: the owning runner's drain cancels the fire by key alone.
func TestStopRequestForARemovedJobStillCancels(t *testing.T) {
	owner, _, started, canceled := blockingRunner(t)
	if err := owner.RunNow("pulse"); err != nil {
		t.Fatalf("RunNow: %v", err)
	}
	select {
	case <-started:
	case <-time.After(testWaitTimeout):
		t.Fatal("RunNow never started a fire")
	}
	owner.applyReload(context.Background(), &Config{})
	other := NewRunner(&Config{}, owner.home)
	if err := other.writeStopRequest("pulse", os.Getpid()); err != nil {
		t.Fatalf("writeStopRequest: %v", err)
	}
	owner.applyStopRequests()
	select {
	case <-canceled:
	case <-time.After(testWaitTimeout):
		t.Fatal("the owner never cancelled the removed job's fire on the queued stop")
	}
	waitUntil(t, func() bool { return len(other.Live()) == 0 })
	entries, err := os.ReadDir(other.stopRequestDir())
	if err == nil && len(entries) != 0 {
		t.Fatalf("the queued stop request survived the drain: %v", entries)
	}
}

// TestLiveRecordRemovedAfterReaderReleases pins both halves of live-record cleanup: a
// reader holding the record open while the fire unwinds cannot strand the row, and a
// stale record this runner wrote with no fire in flight is dropped from Live().
func TestLiveRecordRemovedAfterReaderReleases(t *testing.T) {
	r, _, started, canceled := blockingRunner(t)
	if err := r.RunNow("pulse"); err != nil {
		t.Fatalf("RunNow: %v", err)
	}
	select {
	case <-started:
	case <-time.After(testWaitTimeout):
		t.Fatal("RunNow never started a fire")
	}
	path := r.livePath("pulse", os.Getpid())
	held, err := os.Open(path)
	if err != nil {
		t.Fatalf("open live record: %v", err)
	}
	if err := r.StopFire("pulse"); err != nil {
		_ = held.Close()
		t.Fatalf("StopFire: %v", err)
	}
	select {
	case <-canceled:
	case <-time.After(testWaitTimeout):
		_ = held.Close()
		t.Fatal("StopFire never cancelled the live turn")
	}
	// keep the record open across the fire's unwind so removeLive has to retry
	time.Sleep(300 * time.Millisecond)
	_ = held.Close()
	waitUntil(t, func() bool {
		_, statErr := os.Stat(path)
		return errors.Is(statErr, os.ErrNotExist)
	})
	// The guard releases last: wait it out, or the fresh record below is listed as a
	// live fire because the runner still reads the key as running.
	waitUntil(t, func() bool { return len(r.Live()) == 0 && !r.isRunning("pulse") })

	r.writeLive("pulse", Job{Name: "pulse"})
	if _, statErr := os.Stat(path); statErr != nil {
		t.Fatalf("stale live record was not written: %v", statErr)
	}
	if fires := r.Live(); len(fires) != 0 {
		t.Fatalf("Live() listed a stale own-process record: %+v", fires)
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("Live() left the stale record on disk (err %v)", statErr)
	}
}
