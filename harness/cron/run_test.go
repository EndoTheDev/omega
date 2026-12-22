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
	"sync/atomic"
	"testing"
	"time"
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

func blockingRunner(t *testing.T) (*Runner, *atomic.Int32, chan struct{}, chan string) {
	t.Helper()
	r := newTestRunner(t, t.TempDir(), Job{Name: "pulse", Schedule: "0 8 * * *", Prompt: "p"})
	var calls atomic.Int32
	started := make(chan struct{}, 4)
	canceled := make(chan string, 4)
	r.runTurn = func(ctx context.Context, sessionID string, job Job, prompt string) (string, error) {
		calls.Add(1)
		started <- struct{}{}
		<-ctx.Done()
		canceled <- job.Name
		return "", ctx.Err()
	}
	return r, &calls, started, canceled
}

func TestRunNowStartsOneFireAndStopCancelsIt(t *testing.T) {
	r, calls, started, canceled := blockingRunner(t)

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
	select {
	case name := <-canceled:
		if name != "pulse" {
			t.Fatalf("canceled job = %q, want pulse", name)
		}
	case <-time.After(testWaitTimeout):
		t.Fatal("StopRun never canceled the live turn")
	}
	waitUntil(t, func() bool {
		rows := r.Jobs()
		return len(rows) == 1 && !rows[0].Running
	})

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
	var ran atomic.Bool
	r.runTurn = func(context.Context, string, Job, string) (string, error) {
		ran.Store(true)
		return "done", nil
	}
	if err := r.RunNow("paused"); err != nil {
		t.Fatalf("RunNow on a paused job: %v", err)
	}
	waitUntil(t, ran.Load)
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
