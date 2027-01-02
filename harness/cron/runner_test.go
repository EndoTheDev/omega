package cron

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/agent"

	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/delegate"
	"github.com/EndoTheDev/omega/harness/store"
)

func newTestRunner(t *testing.T, home string, jobs ...Job) *Runner {
	t.Helper()
	r := NewRunner(&Config{Jobs: jobs}, home)
	r.now = func() time.Time { return mustLocal(2026, 10, 17, 10, 0) }
	return r
}

// stampedPrompt reports whether content is the day-stamped form of prompt: a fire's
// first synthetic user turn carries [YYYY-MM-DD] like any other day's first message.
func stampedPrompt(content, prompt string) bool {
	if !strings.HasSuffix(content, prompt) {
		return false
	}
	head := content[:len(content)-len(prompt)]
	return len(head) == len("[2006-01-02] ") && head[0] == '[' && strings.HasSuffix(head, "] ")
}

// fakeMemory records Add calls (core.MemoryProvider).
type fakeMemory struct {
	mu    sync.Mutex
	added []string
}

func (f *fakeMemory) Snapshot() string { return "" }
func (f *fakeMemory) Add(target, content string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.added = append(f.added, target+":"+content)
	return "", nil
}
func (f *fakeMemory) Replace(target, oldText, content string) (string, error) { return "", nil }
func (f *fakeMemory) Remove(target, oldText string) (string, error)           { return "", nil }
func (f *fakeMemory) List(target string) ([]string, error)                    { return nil, nil }

// recordingLogger captures cron's log lines so a reload test can wait
// for the reload EVENT itself instead of sleeping a fixed duration (the
// waitFor law: a bounded wait catches a hang, never correctness).
type recordingLogger struct {
	mu    sync.Mutex
	lines []string
}

func (l *recordingLogger) add(format string, args ...any) {
	l.mu.Lock()
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
	l.mu.Unlock()
}

func (l *recordingLogger) Printf(format string, args ...any) { l.add(format, args...) }
func (l *recordingLogger) Warnf(format string, args ...any)  { l.add(format, args...) }
func (l *recordingLogger) Errorf(format string, args ...any) { l.add(format, args...) }
func (l *recordingLogger) Close() error                      { return nil }

func (l *recordingLogger) has(substr string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, line := range l.lines {
		if strings.Contains(line, substr) {
			return true
		}
	}
	return false
}

// noop is the waitFor trigger for a wait that only observes.
func noop() error { return nil }

func TestFireGuardSkipsConcurrentSameJobOthersStillRun(t *testing.T) {
	r := newTestRunner(t, t.TempDir(),
		// The two jobs carry their own names as prompts, so a child tells the test which
		// fire it is by the last word it was handed.
		Job{Name: "slow", Schedule: "0 8 * * *", Prompt: "slow"},
		Job{Name: "fast", Schedule: "0 9 * * *", Prompt: "fast"},
	)

	// Each fire's child is a separate process that stays running until the test stops
	// it, and tells the test which job it is by the prompt it was handed.
	mark := filepath.Join(t.TempDir(), "fired.mark")
	engineStubMarkedNamed(t, r, mark)

	ctx := context.Background()
	var fired sync.WaitGroup
	fired.Add(1)
	go func() { // slow begins
		defer fired.Done()
		r.fire(ctx, r.jobsSnapshot()[0], time.Now())
	}()
	waitMarkNamed(t, mark, "slow")

	// Second fire of the same job skips, logged, never queued.
	r.fire(ctx, r.jobsSnapshot()[0], time.Now())

	fired.Add(1)
	go func() {
		defer fired.Done()
		r.fire(ctx, r.jobsSnapshot()[1], time.Now())
	}()
	waitMarkNamed(t, mark, "fast")

	// Both children ran at once, which is the rule under test. Both fires are stopped
	// here, until the test stops it.
	if err := r.StopRun("slow"); err != nil {
		t.Fatalf("StopRun slow: %v", err)
	}
	if err := r.StopRun("fast"); err != nil {
		t.Fatalf("StopRun fast: %v", err)
	}
	// Fires write cronstate.json into the TempDir; wait them out so cleanup never races.
	fired.Wait()
}

func TestFireGuardLogsSkip(t *testing.T) {
	rec := newLogRecorder()
	home := t.TempDir()
	r := newTestRunner(t, home, Job{Name: "busy", Schedule: "0 8 * * *", Prompt: "p"})
	r.logger = rec

	// The fire's child stays running until the test stops it, as a real fire does
	// on a channel until the test released it.
	mark := filepath.Join(t.TempDir(), "started.mark")
	engineStubMarked(t, r, mark)
	ctx := context.Background()
	var fired sync.WaitGroup
	fired.Add(1)
	go func() {
		defer fired.Done()
		r.fire(ctx, r.jobsSnapshot()[0], time.Now())
	}()

	// Wait until the job is actually running (guard held), then a synchronous fire must.
	r.mu.Lock()
	for !r.running["busy"] {
		r.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
		r.mu.Lock()
	}
	r.mu.Unlock()
	r.fire(ctx, r.jobsSnapshot()[0], time.Now())

	if !rec.waitContains("skipped, previous fire still running", 2*time.Second) {
		t.Fatalf("skip not logged: %v", rec.snapshot())
	}
	if err := r.StopRun("busy"); err != nil {
		t.Fatalf("StopRun: %v", err)
	}
	// Fires write cronstate.json into the TempDir home; wait the background fire out so
	// cleanup never races a straggler write (same law as TestFireGuard above).
	fired.Wait()
}

type logRecorder struct {
	mu   sync.Mutex
	logs []string
}

func newLogRecorder() *logRecorder { return &logRecorder{} }

func (l *logRecorder) Printf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.logs = append(l.logs, fmt.Sprintf(format, args...))
}
func (l *logRecorder) Warnf(format string, args ...any)  { l.Printf(format, args...) }
func (l *logRecorder) Errorf(format string, args ...any) { l.Printf(format, args...) }
func (l *logRecorder) Close() error                      { return nil }
func (l *logRecorder) snapshot() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.logs...)
}
func (l *logRecorder) waitContains(sub string, limit time.Duration) bool {
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		for _, line := range l.snapshot() {
			if strings.Contains(line, sub) {
				return true
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func TestCatchUpFiresOnceWithin24h(t *testing.T) {
	home := t.TempDir()
	r := newTestRunner(t, home, Job{Name: "daily", Schedule: "30 7 * * *", Prompt: "p"})

	last := mustLocal(2026, 10, 16, 4, 0)
	r.lastFire["daily"] = last.Unix()

	// A fire that reached its child leaves a run record.
	engineStub(t, r, "answer", "ok")
	runs := func() int {
		rows, err := r.Runs("daily")
		if err != nil {
			return 0
		}
		return len(rows)
	}

	now := r.now()
	r.catchUp(context.Background(), now)
	waitUntil(t, func() bool { return runs() == 1 })

	prev := mustLocal(2026, 10, 17, 7, 30)
	got, _ := r.lastFireOf("daily")
	if got != prev.Unix() {
		t.Fatalf("state = %d, want missed scheduled time %d", got, prev.Unix())
	}

	r.catchUp(context.Background(), now)
	if got := runs(); got != 1 {
		t.Fatalf("second catch-up fired again (%d total), want 1", got)
	}
}

func TestCatchUpSkipsOlderThan24h(t *testing.T) {
	home := t.TempDir()
	r := newTestRunner(t, home, Job{Name: "weekly", Schedule: "0 9 * * 0", Prompt: "p"})

	last := mustLocal(2026, 10, 9, 9, 0)
	r.lastFire["weekly"] = last.Unix()

	// A fire that started its child leaves its start mark.
	mark := filepath.Join(t.TempDir(), "fired.mark")
	engineStubMarked(t, r, mark)
	r.catchUp(context.Background(), r.now())
	waitUntil(t, func() bool { return !r.isRunning("weekly") })
	if _, err := os.Stat(mark); !os.IsNotExist(err) {
		t.Fatal("missed fire older than 24h fired at startup")
	}
}

func TestCatchUpNeverFiresDisabledJob(t *testing.T) {
	home := t.TempDir()
	disabled := Job{Name: "off", Schedule: "30 7 * * *", Prompt: "p"}
	off := false
	disabled.Enabled = &off
	r := newTestRunner(t, home, disabled)
	r.lastFire["off"] = mustLocal(2026, 10, 16, 4, 0).Unix()

	mark := filepath.Join(t.TempDir(), "fired.mark")
	engineStubMarked(t, r, mark)
	r.catchUp(context.Background(), r.now())
	waitUntil(t, func() bool { return !r.isRunning("off") })
	if _, err := os.Stat(mark); !os.IsNotExist(err) {
		t.Fatal("disabled job catch-up fired")
	}
}

func TestCatchUpSkipsNeverFiredJob(t *testing.T) {
	r := newTestRunner(t, t.TempDir(), Job{Name: "fresh", Schedule: "30 7 * * *", Prompt: "p"})
	mark := filepath.Join(t.TempDir(), "fired.mark")
	engineStubMarked(t, r, mark)
	r.catchUp(context.Background(), r.now())
	waitUntil(t, func() bool { return !r.isRunning("fresh") })
	if _, err := os.Stat(mark); !os.IsNotExist(err) {
		t.Fatal("job with no recorded last fire catch-up fired")
	}
}

// TestFireCreatesItsSessionAndHandsItToTheChild pins what the fire does with a session
// before its child runs: it creates one, labelled for the job, and the child's start
// carries that same id. A stand-in between the fire and the engine reads the start
// request, since the stub child cannot report the id it was handed.
func TestFireCreatesItsSessionAndHandsItToTheChild(t *testing.T) {
	home := t.TempDir()
	r := newTestRunner(t, home, Job{Name: "jt", Schedule: "0 8 * * *", Prompt: "hello", Deliver: "none"})
	st, err := store.Open(filepath.Join(home, "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	r.store = st
	engineStub(t, r, "answer", "final answer")
	// The stub child cannot report the session it was handed. A stand-in between the
	// fire and the engine reads the start request, which carries the session id.
	var handed string
	real := r.starterFn()
	r.starterFn = func() core.WorkerStarter {
		return sessionSpy{inner: real, handed: &handed}
	}

	fireTime := r.now()
	r.fire(context.Background(), r.jobsSnapshot()[0], fireTime)

	sessions, err := st.ListSessions(context.Background())
	if err != nil {
		t.Fatalf("list sessions: %v", err)
	}
	if len(sessions) != 1 {
		t.Fatalf("want 1 session, got %d", len(sessions))
	}
	if sessions[0].Label != "cron:jt" {
		t.Fatalf("label = %q, want cron:jt", sessions[0].Label)
	}
	if handed != sessions[0].ID {
		t.Fatalf("the child was handed session %q, want the one the fire made (%q)", handed, sessions[0].ID)
	}
	// The child was started with the session the fire made: its answer is the fire's
	// output, delivered into the record of the run the fire owns.
	detail, err := r.Run("jt", r.runs["jt"][0].ID)
	if err != nil {
		t.Fatalf("run record: %v", err)
	}
	if detail.Output != "final answer" {
		t.Fatalf("the fire's output = %q, want the child's answer", detail.Output)
	}
	if got, _ := r.lastFireOf("jt"); got != fireTime.Unix() {
		t.Fatalf("state not persisted: %d != %d", got, fireTime.Unix())
	}
	if _, err := os.Stat(filepath.Join(home, "cronstate.json")); err != nil {
		t.Fatalf("cronstate.json not written: %v", err)
	}
}

// fakeStore is the store seam a fire sees: it records the sessions, persisted messages and
// token writes it is handed. The embedded StoreProvider is nil on purpose - a fire that
// reaches past this surface panics in the test instead of passing silently.
type fakeStore struct {
	agent.StoreProvider
	mu      sync.Mutex
	created []string
	appends int
	tokens  int
}

func (f *fakeStore) CreateSession(_ context.Context, id, _, label string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.created = append(f.created, id+":"+label)
	return nil
}

func (f *fakeStore) AppendMessage(_ context.Context, _ string, _ core.Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.appends++
	return nil
}

func (f *fakeStore) AddSessionTokens(_ context.Context, _ string, _, _ int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tokens++
	return nil
}

func (f *fakeStore) counts() (created, appends, tokens int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.created), f.appends, f.tokens
}

// TestFireReadsTheStoreSeamLive pins the fire-time resolve: a store toggle - off, then on
// with a new handle - reaches the next fire without a restart. A mount-time handle would
// keep writing to the closed first store and never see the second.
// TestFireReadsTheStoreSeamLive pins that a fire reads the store seam live: the session
// is created through the handle mounted at that moment, and never through a handle that
// was dropped.
//
// sessionSpy stands between a fire and the engine and notes the session id each start
// was handed, then hands the start on.
type sessionSpy struct {
	inner  core.WorkerStarter
	handed *string
	all    *[]string
}

func (s sessionSpy) Start(ctx context.Context, start core.WorkerStart) (core.WorkerRun, error) {
	if s.handed != nil {
		*s.handed = start.SessionID
	}
	if s.all != nil {
		*s.all = append(*s.all, start.SessionID)
	}
	return s.inner.Start(ctx, start)
}

// A job with the same-session mark fires into one chat. The first fire makes the chat,
// and the second follows the chat id the job's state saved and hands the same id to its
// child, so the store holds one chat for the job and not one per fire.
func TestFireWithTheSameSessionMarkKeepsOneChat(t *testing.T) {
	home := t.TempDir()
	job := Job{Name: "kept", Schedule: "0 8 * * *", Prompt: "hello", Deliver: "none", SameSession: true}
	r := newTestRunner(t, home, job)
	st, err := store.Open(filepath.Join(home, "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	r.store = st
	engineStub(t, r, "answer", "final answer")
	var handed []string
	real := r.starterFn()
	r.starterFn = func() core.WorkerStarter {
		return sessionSpy{inner: real, all: &handed}
	}
	fire := func() {
		r.fire(context.Background(), r.jobsSnapshot()[0], r.now())
		waitUntil(t, func() bool { return !r.isRunning("kept") })
	}
	fire()
	fire()
	sessions, err := st.ListSessions(context.Background())
	if err != nil {
		t.Fatalf("list sessions: %v", err)
	}
	if len(sessions) != 1 {
		t.Fatalf("want 1 session for a same-session job, got %d: %+v", len(sessions), sessions)
	}
	if len(handed) != 2 {
		t.Fatalf("want 2 starts, got %d", len(handed))
	}
	if handed[0] == "" || handed[0] != sessions[0].ID {
		t.Fatalf("first fire handed %q, want the chat it made (%q)", handed[0], sessions[0].ID)
	}
	if handed[1] != sessions[0].ID {
		t.Fatalf("second fire handed %q, want the first fire's chat (%q)", handed[1], sessions[0].ID)
	}
}

// A job that keeps one chat leaves its chat id in the saved state. When the job is
// not declared any more, the stale state sweep drops that id, as it drops the job's
// other state, so a removed or renamed job leaves no chat id behind.
// A run row saved while its fire was running does not load as running. Omega can stop
// or crash while a fire runs, and the row it saved then would pulse in the panel for a
// fire that is gone. At load the row is ended as cut off, with its own start.
func TestARunRowLeftRunningByACrashIsEndedAtLoad(t *testing.T) {
	home := t.TempDir()
	r := newTestRunner(t, home, Job{Name: "crashed", Schedule: "0 8 * * *", Prompt: "p"})
	started := r.now().Unix()
	state := cronState{
		Runs: map[string][]runRecord{
			"crashed": {{
				ID: "cut-1", Started: started, Status: "running",
			}},
		},
	}
	data, err := json.Marshal(state)
	if err != nil {
		t.Fatalf("marshal state: %v", err)
	}
	if err := os.WriteFile(filepath.Join(home, cronStateFileName), data, 0o644); err != nil {
		t.Fatalf("write state: %v", err)
	}
	r.loadCronState()
	runs, err := r.Runs("crashed")
	if err != nil {
		t.Fatalf("Runs: %v", err)
	}
	if len(runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(runs))
	}
	if runs[0].Status != "error" {
		t.Fatalf("the cut row's status = %q, want error. A row left running by a crash must not run forever.", runs[0].Status)
	}
	if runs[0].Error != "cut off before the fire ended" {
		t.Fatalf("the cut row's note = %q, want cut off before the fire ended", runs[0].Error)
	}
	if !strings.HasSuffix(runs[0].Started, time.Unix(started, 0).Local().Format(time.RFC3339)[11:]) {
		t.Fatalf("the cut row lost its own start: %q", runs[0].Started)
	}
}

// A stop mark that no fire read is cleared with the fire it was meant for. A stop can
// land while a fire is on an early path that ends before the engine's child runs, and
// that fire never reads the mark. Left behind, it would write the job's next failed
// fire as stopped. The cleanup clears it, so the next failure reads as a failure.
func TestAStopMarkNoFireReadIsCleared(t *testing.T) {
	home := t.TempDir()
	job := Job{Name: "early", Schedule: "0 8 * * *", Prompt: "p", Deliver: "none"}
	r := newTestRunner(t, home, job)
	// A fire with no engine ends on an early return, before any child runs.
	fireCtx, cancel := context.WithCancel(context.Background())
	r.setCancel(job.StateKey(), cancel)
	// The stop door's own mark, as a stop during that early path would leave it.
	r.mu.Lock()
	if r.stopped == nil {
		r.stopped = map[string]bool{}
	}
	r.stopped[job.StateKey()] = true
	r.mu.Unlock()
	r.fireHeld(fireCtx, r.jobsSnapshot()[0], r.now(), true)
	cancel()
	// The next fire fails on its own, and its record must say so.
	engineStub(t, r, "fail", "the child failed")
	if err := r.RunNow("early"); err != nil {
		t.Fatalf("RunNow: %v", err)
	}
	waitUntil(t, func() bool { return !r.isRunning("early") })
	runs, err := r.Runs("early")
	if err != nil {
		t.Fatalf("Runs: %v", err)
	}
	if len(runs) == 0 {
		t.Fatal("no run row was written")
	}
	if runs[0].Status != "error" {
		t.Fatalf("the failed fire's status = %q, want error. A stale stop mark wrote it as stopped.", runs[0].Status)
	}
}

// A state file saved while a fire runs holds a running row, and a fresh runner that
// loads that file ends the row. The file here is written by the real save path, not by
// hand: a fire starts and is still running when the save runs, as it does when another
// job fires during it.
func TestAStateSavedDuringAFireLoadsWithItsRunningRowEnded(t *testing.T) {
	home := t.TempDir()
	job := Job{Name: "saved", Schedule: "0 8 * * *", Prompt: "p"}
	r := newTestRunner(t, home, job)
	mark := filepath.Join(t.TempDir(), "started.mark")
	engineStubMarked(t, r, mark)
	go r.fire(context.Background(), r.jobsSnapshot()[0], r.now())
	waitMark(t, mark)
	// The fire is running now, so its running row is on the list. A save here is the
	// real path: it writes the row as running.
	if err := r.saveCronState(); err != nil {
		t.Fatalf("save state during a fire: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(home, cronStateFileName))
	if err != nil {
		t.Fatalf("read state: %v", err)
	}
	if !strings.Contains(string(data), `"running"`) {
		t.Fatalf("the state saved during a fire holds no running row:\n%s", data)
	}
	// A fire's end saves the state again, so the file as it was during the fire is
	// kept in a home of its own, and a fresh runner loads that copy, as it would load
	// the file a crash leaves behind.
	copied := t.TempDir()
	if err := os.WriteFile(filepath.Join(copied, cronStateFileName), data, 0o644); err != nil {
		t.Fatalf("copy state: %v", err)
	}
	if err := r.StopRun("saved"); err != nil {
		t.Fatalf("StopRun: %v", err)
	}
	waitUntil(t, func() bool { return !r.isRunning("saved") })
	fresh := newTestRunner(t, copied, job)
	fresh.loadCronState()
	runs, err := fresh.Runs("saved")
	if err != nil {
		t.Fatalf("Runs: %v", err)
	}
	if len(runs) != 1 || runs[0].Status != "error" {
		t.Fatalf("the row saved during a fire loaded as %+v, want one error row", runs)
	}
	if runs[0].Error != "cut off before the fire ended" {
		t.Fatalf("the cut row's note = %q, want cut off before the fire ended", runs[0].Error)
	}
}

func TestStaleStateSweepDropsAChatIdOfAnUndeclaredJob(t *testing.T) {
	home := t.TempDir()
	job := Job{Name: "gone", Schedule: "0 8 * * *", Prompt: "p", Deliver: "none", SameSession: true}
	r := newTestRunner(t, home, job)
	engineStub(t, r, "answer", "final answer")
	// The state is written as a fire leaves it: one chat id for the job's key.
	r.mu.Lock()
	if r.sessions == nil {
		r.sessions = map[string]string{}
	}
	r.sessions[job.StateKey()] = "chat-of-gone"
	r.mu.Unlock()
	if err := r.saveCronState(); err != nil {
		t.Fatalf("save state: %v", err)
	}
	// The job is gone from the list, and the sweep runs as it does on a reload.
	r.mu.Lock()
	r.jobs = nil
	r.mu.Unlock()
	r.sweepStaleState()
	if err := r.saveCronState(); err != nil {
		t.Fatalf("save state after the sweep: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(home, cronStateFileName))
	if err != nil {
		t.Fatalf("read state: %v", err)
	}
	if strings.Contains(string(data), "chat-of-gone") {
		t.Errorf("the removed job's chat id stayed in the saved state:\n%s", data)
	}
}

func TestFireReadsTheStoreSeamLive(t *testing.T) {
	r := newTestRunner(t, t.TempDir(), Job{Name: "live", Schedule: "0 8 * * *", Prompt: "hello", Deliver: "none"})
	ctx := &core.Context{}
	r.ctx = ctx
	engineStub(t, r, "answer", "answer")

	first := &fakeStore{}
	ctx.ApplyOffer("store", "store", first)
	job := r.jobsSnapshot()[0]
	r.fire(context.Background(), job, r.now())
	if created, _, _ := first.counts(); created != 1 {
		t.Fatalf("first store saw create=%d, want 1", created)
	}

	// Store off: the fire still runs, and the dropped handle is never touched.
	ctx.DropOffer("store", "store")
	r.fire(context.Background(), job, r.now())
	if created, _, _ := first.counts(); created != 1 {
		t.Fatalf("the store-off fire wrote to the dropped handle: create=%d", created)
	}

	// Store on again, a new handle: the next fire creates its session there.
	second := &fakeStore{}
	ctx.ApplyOffer("store", "store", second)
	r.fire(context.Background(), job, r.now())
	if created, _, _ := second.counts(); created != 1 {
		t.Fatalf("the fire after the toggle did not see the live handle: create=%d", created)
	}
}

func TestDeliverJournalCreatesFileAndAppends(t *testing.T) {
	home := t.TempDir()
	r := newTestRunner(t, home, Job{Name: "daily-journal", Schedule: "0 8 * * *", Prompt: "p", Deliver: "journal"})
	r.now = func() time.Time { return mustLocal(2026, 10, 17, 8, 0) }
	engineStub(t, r, "answer", "journal body")
	r.fire(context.Background(), r.jobsSnapshot()[0], r.now())

	path := filepath.Join(home, "journal", "2026-10-17.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("journal file: %v", err)
	}
	text := string(data)
	if !strings.Contains(text, "## daily-journal - 2026-10-17 08:00") || !strings.Contains(text, "journal body") {
		t.Fatalf("journal content wrong: %q", text)
	}
	// Second fire appends, does not overwrite.
	engineStub(t, r, "answer", "second entry")
	r.fire(context.Background(), r.jobsSnapshot()[0], r.now())
	data, _ = os.ReadFile(path)
	text = string(data)
	if !strings.Contains(text, "journal body") || !strings.Contains(text, "second entry") {
		t.Fatalf("second fire not appended: %q", text)
	}
}

func TestDeliverMemoryStoresFinalViaMemorySeam(t *testing.T) {
	r := newTestRunner(t, t.TempDir(), Job{Name: "m", Schedule: "0 8 * * *", Prompt: "p", Deliver: "memory"})
	fm := &fakeMemory{}
	r.memory = fm
	engineStub(t, r, "answer", "memory note")
	r.fire(context.Background(), r.jobsSnapshot()[0], r.now())
	fm.mu.Lock()
	defer fm.mu.Unlock()
	if len(fm.added) != 1 || fm.added[0] != "memory:memory note" {
		t.Fatalf("memory deliver wrong: %v", fm.added)
	}
}

func TestDeliverNoneWritesNothing(t *testing.T) {
	home := t.TempDir()
	r := newTestRunner(t, home, Job{Name: "n", Schedule: "0 8 * * *", Prompt: "p"})
	engineStub(t, r, "answer", "ignored")
	r.fire(context.Background(), r.jobsSnapshot()[0], r.now())
	if _, err := os.Stat(filepath.Join(home, "journal")); !os.IsNotExist(err) {
		t.Fatalf("journal dir created under deliver none: %v", err)
	}
}

func TestDeliverSkipsEmptyFinal(t *testing.T) {
	home := t.TempDir()
	r := newTestRunner(t, home, Job{Name: "e", Schedule: "0 8 * * *", Prompt: "p", Deliver: "journal"})
	engineStub(t, r, "fail", "provider down")
	r.fire(context.Background(), r.jobsSnapshot()[0], r.now())
	if _, err := os.Stat(filepath.Join(home, "journal")); !os.IsNotExist(err) {
		t.Fatalf("journal written for empty final message: %v", err)
	}
}

func TestHotReloadAddsAndDisablesWithoutRestart(t *testing.T) {
	home := t.TempDir()
	r := newTestRunner(t, home, Job{Name: "starter", Schedule: "0 5 1 * *", Prompt: "p"})
	log := &recordingLogger{}
	r.logger = log
	cfgPath := filepath.Join(home, "crons.yaml")
	if err := os.WriteFile(cfgPath, []byte("jobs:\n  - name: starter\n    schedule: \"0 5 1 * *\"\n    prompt: p\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.pollInterval = 10 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var watcher sync.WaitGroup
	watcher.Add(1)
	go func() {
		defer watcher.Done()
		r.watchJobsFile(ctx)
	}()
	defer func() {
		cancel()
		watcher.Wait()
	}()

	updated := `
jobs:
  - name: starter
    schedule: "0 5 1 * *"
    prompt: p
    enabled: false
  - name: added
    schedule: "0 6 1 * *"
    prompt: p
`
	waitFor(t, testWaitTimeout, func() bool {
		return contains(r.scheduledNames(), "added") && !contains(r.scheduledNames(), "starter")
	}, func() error {
		if err := os.WriteFile(cfgPath, []byte(updated), 0o644); err != nil {
			return err
		}
		return nil
	})

	names := r.scheduledNames()
	if len(names) != 1 || names[0] != "added" {
		t.Fatalf("scheduled = %v, want [added]", names)
	}

	broken := []byte("jobs:\n  - name: broken\n    schedule: \"oops\"\n    prompt: p\n")
	waitFor(t, testWaitTimeout, func() bool {
		return log.has("crons reload failed (keeping previous jobs)")
	}, func() error {
		return os.WriteFile(cfgPath, broken, 0o644)
	})
	if got := r.scheduledNames(); len(got) != 1 || got[0] != "added" {
		t.Fatalf("failed reload dropped previous jobs: %v", got)
	}
	if jobs := r.jobsSnapshot(); len(jobs) != 2 || jobs[0].Name != "starter" {
		t.Fatalf("internal job set wrongly replaced: %v", jobNames(jobs))
	}
}

// TestHotReloadShortReadKeepsPreviousJobs pins the truncated-write law: a non-atomic
// save shortens crons.yaml before it writes, and a poll landing in that window reads a
// zero-byte file. Empty content parses as a valid EMPTY config, so nothing errors - the
// reload must refuse it anyway, because applying it drops every live job.
func TestHotReloadShortReadKeepsPreviousJobs(t *testing.T) {
	home := t.TempDir()
	r := newTestRunner(t, home, Job{Name: "starter", Schedule: "0 5 1 * *", Prompt: "p"})
	log := &recordingLogger{}
	r.logger = log
	cfgPath := filepath.Join(home, "crons.yaml")
	initial := "jobs:\n  - name: starter\n    schedule: \"0 5 1 * *\"\n    prompt: p\n"
	if err := os.WriteFile(cfgPath, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}
	r.pollInterval = time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	var watcher sync.WaitGroup
	watcher.Add(1)
	go func() {
		defer watcher.Done()
		r.watchJobsFile(ctx)
	}()
	defer func() {
		cancel()
		watcher.Wait()
	}()

	// Land a clean reload first, so the live set is provably non-empty and the empty.
	waitFor(t, testWaitTimeout, func() bool {
		return contains(r.scheduledNames(), "starter")
	}, func() error {
		return os.WriteFile(cfgPath, []byte(initial), 0o644)
	})

	// The non-atomic save: shorten the file, let a poll read the window, then write.
	if err := os.Truncate(cfgPath, 0); err != nil {
		t.Fatal(err)
	}
	// The window was SEEN by the watcher: prove it changed nothing.
	waitFor(t, testWaitTimeout, func() bool {
		return log.has("empty content") || len(r.jobsSnapshot()) == 0
	}, noop)
	if !log.has("empty content") {
		t.Fatalf("a zero-byte read applied as an empty job set: %v", r.scheduledNames())
	}
	if got := r.scheduledNames(); len(got) != 1 || got[0] != "starter" {
		t.Fatalf("short read emptied the schedule: %v", got)
	}
	if log.has("reload: job removed: starter") {
		t.Fatal("a zero-byte read applied as an empty job set")
	}

	updated := "jobs:\n  - name: starter\n    schedule: \"0 5 1 * *\"\n    prompt: p\n  - name: added\n    schedule: \"0 6 1 * *\"\n    prompt: p\n"
	waitFor(t, testWaitTimeout, func() bool {
		return contains(r.scheduledNames(), "added") && contains(r.scheduledNames(), "starter")
	}, func() error {
		return os.WriteFile(cfgPath, []byte(updated), 0o644)
	})
}

// TestHotReloadAppliesJobsEmpty pins the other half of the law: an operator who removes
// every job writes `jobs: []` (or a comment-only file), and that EMPTY PARSED SET
// applies - only a zero-byte / whitespace-only read is refused.
func TestHotReloadAppliesJobsEmpty(t *testing.T) {
	home := t.TempDir()
	r := newTestRunner(t, home, Job{Name: "starter", Schedule: "0 5 1 * *", Prompt: "p"})
	cfgPath := filepath.Join(home, "crons.yaml")
	if err := os.WriteFile(cfgPath, []byte("jobs:\n  - name: starter\n    schedule: \"0 5 1 * *\"\n    prompt: p\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.pollInterval = time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	var watcher sync.WaitGroup
	watcher.Add(1)
	go func() {
		defer watcher.Done()
		r.watchJobsFile(ctx)
	}()
	defer func() {
		cancel()
		watcher.Wait()
	}()

	waitFor(t, testWaitTimeout, func() bool {
		return contains(r.scheduledNames(), "starter")
	}, func() error {
		return os.WriteFile(cfgPath, []byte("jobs:\n  - name: starter\n    schedule: \"0 5 1 * *\"\n    prompt: p\n"), 0o644)
	})

	waitFor(t, testWaitTimeout, func() bool {
		return len(r.jobsSnapshot()) == 0 && len(r.scheduledNames()) == 0
	}, func() error {
		return os.WriteFile(cfgPath, []byte("jobs: []\n"), 0o644)
	})
}

// TestReloadRefusesEmptyContent pins the loader half of the truncated-write law.
func TestReloadRefusesEmptyContent(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "crons.yaml")
	if err := os.WriteFile(path, []byte("  \n\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadAllConfigsForReload(home); err == nil {
		t.Fatal("reload accepted a whitespace-only crons.yaml as an empty job set")
	} else if !strings.Contains(err.Error(), "empty content") {
		t.Fatalf("reload error missing the empty-content verdict: %v", err)
	}
	if cfg, err := LoadAllConfigs(home); err != nil || len(cfg.Jobs) != 0 {
		t.Fatalf("lenient load of a whitespace-only crons.yaml = %v, %v", cfg, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if cfg, err := loadAllConfigsForReload(home); err != nil || len(cfg.Jobs) != 0 {
		t.Fatalf("reload of a deleted crons.yaml = %v, %v (deleting the file means no jobs)", cfg, err)
	}
	if err := os.WriteFile(path, []byte("jobs: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if cfg, err := loadAllConfigsForReload(home); err != nil || len(cfg.Jobs) != 0 {
		t.Fatalf("reload of jobs: [] = %v, %v (removing every job must apply)", cfg, err)
	}
}

func jobNames(jobs []Job) []string {
	out := make([]string, 0, len(jobs))
	for _, j := range jobs {
		out = append(out, j.Name)
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// waitFor retries cond until true, retrying the (idempotent) trigger each interval.
func waitFor(t *testing.T, limit time.Duration, cond func() bool, trigger func() error) {
	t.Helper()
	deadline := time.Now().Add(limit)
	_ = trigger()
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		_ = trigger()
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("condition not reached within %s", limit)
}

// notificationsPlugin provides the presence the cron Requires edge declares (Q3).
type notificationsPlugin struct{}

func (notificationsPlugin) Name() string                                                  { return "notifications" }
func (notificationsPlugin) Provides() []string                                            { return []string{"notifications"} }
func (notificationsPlugin) Requires() []string                                            { return nil }
func (notificationsPlugin) MountWithAPI(ctx *core.Context, api *agent.ExtensionAPI) error { return nil }

func TestPluginMountSetsCronSeam(t *testing.T) {
	p := NewPluginWithConfig(&Config{Jobs: []Job{{Name: "a", Schedule: "0 8 * * *", Prompt: "p"}}}, t.TempDir())
	ctx := &core.Context{}
	if _, err := agent.MountAllAPI([]agent.Plugin{notificationsPlugin{}, p}, ctx, nil, nil); err != nil {
		t.Fatalf("api mount: %v", err)
	}
	if ctx.Services().Resolve("cron") == nil {
		t.Fatal("the cron offer is not populated")
	}
	if p.Provides()[0] != "cron" {
		t.Fatalf("provides = %v", p.Provides())
	}
}

// TestCronSeamCarriesTheHostRunTimeoutPush pins the whole hop the host takes. A renamed
// offer key or a drifted signature would compile on both ends and leave the push a
// silent no-op - the fire would fall back to a home it never booted.
func TestCronSeamCarriesTheHostRunTimeoutPush(t *testing.T) {
	p := NewPluginWithConfig(&Config{Jobs: []Job{{Name: "capped", Schedule: "0 8 * * *", Prompt: "p"}}}, t.TempDir())
	ctx := &core.Context{}
	if _, err := agent.MountAllAPI([]agent.Plugin{notificationsPlugin{}, p}, ctx, nil, nil); err != nil {
		t.Fatalf("api mount: %v", err)
	}
	// The host's own face, declared here exactly as cmd/omega declares it.
	type runTimeoutSetter interface{ SetRunTimeout(time.Duration) }
	svc := ctx.Services().Resolve("cron")
	setter, ok := svc.(runTimeoutSetter)
	if !ok {
		t.Fatalf("the cron seam value %T does not satisfy the host's SetRunTimeout face", svc)
	}
	setter.SetRunTimeout(90 * time.Second)
	if got := p.runner.turnCap(); got != 90*time.Second {
		t.Fatalf("turnCap after the host push = %s, want 90s", got)
	}
}

func TestPluginMountInvalidConfigIsError(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "crons.yaml"), []byte("jobs:\n  - name: bad\n    schedule: \"oops\"\n    prompt: p\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := NewPluginWithConfig(nil, home)
	ctx := &core.Context{}
	if _, err := agent.MountAllAPI([]agent.Plugin{notificationsPlugin{}, p}, ctx, nil, nil); err == nil {
		t.Fatal("invalid crons.yaml mounted silently")
	} else if !strings.Contains(err.Error(), `job "bad"`) {
		t.Fatalf("mount error missing job name: %v", err)
	}
}

// enabledOff returns the disabled flag a crons.yaml `enabled: false` decodes.
func enabledOff() *bool {
	b := false
	return &b
}

var _ = (*Runner)(nil)

func TestJobsInspectorSnapshot(t *testing.T) {
	r := newTestRunner(t, t.TempDir(),
		Job{Name: "zz-daily", Schedule: "0 8 * * *", Prompt: "p"},
		Job{Name: "aa-minute", Schedule: "*/5 * * * *", Prompt: "p", Enabled: enabledOff()},
	)
	jobs := r.Jobs()
	if len(jobs) != 2 {
		t.Fatalf("jobs = %d, want 2", len(jobs))
	}
	if jobs[0].Name != "aa-minute" || jobs[1].Name != "zz-daily" {
		t.Fatalf("order = %s,%s, want aa-minute,zz-daily", jobs[0].Name, jobs[1].Name)
	}
	if jobs[0].Enabled || jobs[0].Next != "" {
		t.Fatalf("disabled job = %+v", jobs[0])
	}
	if !jobs[1].Enabled {
		t.Fatalf("enabled job flag missing: %+v", jobs[1])
	}
	next, err := time.Parse(time.RFC3339, jobs[1].Next)
	if err != nil {
		t.Fatalf("next not RFC3339: %q", jobs[1].Next)
	}
	if !next.After(mustLocal(2026, 10, 17, 10, 0)) {
		t.Fatalf("next %s not after now", jobs[1].Next)
	}
}

func TestJobsInspectorEmptyConfig(t *testing.T) {
	r := newTestRunner(t, t.TempDir())
	jobs := r.Jobs()
	if len(jobs) != 0 {
		t.Fatalf("jobs = %+v, want empty", jobs)
	}
}

// TestFireTurnCapReadsTheConfiguredRunTimeout pins where a fire's wall-clock cap comes
// from: the config file, then the default. The old test read the cap off the fire's
// context inside its turn; the fire now hands that same context to the engine, so the
// value is read from the runner itself.
func TestFireTurnCapReadsTheConfiguredRunTimeout(t *testing.T) {
	cases := []struct {
		name string
		file string // config.yaml body; empty = no file at all
		want time.Duration
	}{
		{"configured", "server:\n  run_timeout: 120\n", 120 * time.Second},
		{"zero falls back", "server:\n  run_timeout: 0\n", 30 * time.Minute},
		{"absent key falls back", "server:\n  port: 8099\n", 30 * time.Minute},
		{"no config file", "", 30 * time.Minute},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			if tc.file != "" {
				if err := os.MkdirAll(filepath.Join(home, "config"), 0o755); err != nil {
					t.Fatalf("mkdir config: %v", err)
				}
				if err := os.WriteFile(filepath.Join(home, "config", "config.yaml"), []byte(tc.file), 0o644); err != nil {
					t.Fatalf("write config.yaml: %v", err)
				}
			}
			r := newTestRunner(t, home, Job{Name: "capped", Schedule: "0 8 * * *", Prompt: "p"})
			if got := r.turnCap(); got != tc.want {
				t.Fatalf("turn cap = %s, want %s", got, tc.want)
			}
		})
	}
}

// TestFireTurnCapHostPushWins pins the host push: the fire's cap is the value the HOST
// resolved from the config file it actually booted on, which this module cannot
// re-derive from its own home candidates. A later push lands too, and a cleared push
// falls back to the file and then to the default.
func TestFireTurnCapHostPushWins(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "config"), 0o755); err != nil {
		t.Fatalf("mkdir config: %v", err)
	}
	// The module's own candidate: a home this process never booted.
	const moduleFile = "server:\n  run_timeout: 9999\n"
	if err := os.WriteFile(filepath.Join(home, "config", "config.yaml"), []byte(moduleFile), 0o644); err != nil {
		t.Fatalf("write config.yaml: %v", err)
	}
	r := newTestRunner(t, home, Job{Name: "capped", Schedule: "0 8 * * *", Prompt: "p"})

	r.SetRunTimeout(45 * time.Second)
	if got := r.turnCap(); got != 45*time.Second {
		t.Fatalf("turn cap = %s, want the host-pushed 45s (the push must beat the home-candidate read)", got)
	}
	r.SetRunTimeout(2 * time.Minute)
	if got := r.turnCap(); got != 2*time.Minute {
		t.Fatalf("turn cap after re-push = %s, want 2m", got)
	}
	r.SetRunTimeout(0)
	if got := r.turnCap(); got != 9999*time.Second {
		t.Fatalf("turn cap after clearing the push = %s, want the file's 9999s", got)
	}
	bare := newTestRunner(t, t.TempDir(), Job{Name: "capped", Schedule: "0 8 * * *", Prompt: "p"})
	bare.SetRunTimeout(0)
	if got := bare.turnCap(); got != turnCapDefault {
		t.Fatalf("turn cap with nothing set = %s, want %s", got, turnCapDefault)
	}
}

// TestFireCutOffHungChildAtTheCap proves the cap by its effect, which the old test could
// not: a child that hangs is cut off when the fire's cap ends, and the job can fire
// again.
// A job with a turn cap hands that cap to its child, and the child's env carries it. The
// stub child prints the cap it received, and the fire's run record holds that line.
func TestFireHandsTheJobsTurnCapToTheChild(t *testing.T) {
	home := t.TempDir()
	job := Job{Name: "capped", Schedule: "0 8 * * *", Prompt: "p", Deliver: "none", MaxTurns: 7}
	r := newTestRunner(t, home, job)
	t.Setenv("OMEGA_BIN", stubPrintingEnv(t))
	r.starterFn = func() core.WorkerStarter { return delegate.NewDelegate() }
	if err := r.RunNow("capped"); err != nil {
		t.Fatalf("RunNow: %v", err)
	}
	waitUntil(t, func() bool { return !r.isRunning("capped") })
	runs, err := r.Runs("capped")
	if err != nil {
		t.Fatalf("Runs: %v", err)
	}
	if len(runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(runs))
	}
	detail, err := r.Run("capped", runs[0].ID)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.Contains(detail.Output, "cap=7") {
		t.Errorf("the job's turn cap did not reach the child: output %q", detail.Output)
	}
}

// stubPrintingEnv is a child script that prints the turn cap it received, so a test
// reads from the run record what the engine handed on.
func stubPrintingEnv(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "omega-stub-cap")
	body := "#!/bin/sh\necho \"cap=$OMEGA_MAX_TURNS\"\nexit 0\n"
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// A cron fire with the trust module off still runs, and its outcome lands in the run
// history. The fire names its origin, so the engine starts it even with trust off: a
// fire never asks a person, and the verdict cards the trust module gates are never used.
func TestFireWithTrustOffStillRuns(t *testing.T) {
	home := t.TempDir()
	job := Job{Name: "notrust", Schedule: "0 8 * * *", Prompt: "p", Deliver: "none"}
	r := newTestRunner(t, home, job)
	engineStub(t, r, "answer", "final answer")
	mounted := delegate.NewDelegate()
	r.starterFn = func() core.WorkerStarter { return mounted.WithTrustOff() }
	if err := r.RunNow("notrust"); err != nil {
		t.Fatalf("RunNow: %v", err)
	}
	waitUntil(t, func() bool { return !r.isRunning("notrust") })
	runs, err := r.Runs("notrust")
	if err != nil {
		t.Fatalf("Runs: %v", err)
	}
	if len(runs) != 1 || runs[0].Status != "ok" {
		t.Fatalf("runs = %+v, want one ok fire. A fire was refused for a trust gate it never uses.", runs)
	}
}

func TestFireCutOffHungChildAtTheCap(t *testing.T) {
	r := newTestRunner(t, t.TempDir(), Job{Name: "hung", Schedule: "0 8 * * *", Prompt: "p"})
	mark := filepath.Join(t.TempDir(), "started.mark")
	engineStubMarked(t, r, mark)
	r.SetRunTimeout(2 * time.Second)
	if err := r.RunNow("hung"); err != nil {
		t.Fatalf("RunNow: %v", err)
	}
	waitMark(t, mark)
	started := time.Now()
	waitUntil(t, func() bool { return !r.isRunning("hung") })
	if took := time.Since(started); took > 10*time.Second {
		t.Fatalf("a hung child was not cut off at the 2s cap, the fire cleared after %s", took)
	}
	if rec, err := r.Run("hung", r.runs["hung"][0].ID); err == nil && rec.Status != "error" {
		t.Errorf("a cut-off fire is recorded as %q, want error", rec.Status)
	}
}

// The host reaches the push hook through the offered seam (Services "cron"), typed by
// its OWN consumer-owned face (cmd/omega's runTimeoutSetter) - the capsule's type name
// never crosses. A signature drift on either side would compile on both ends and
// silently stop the push, so the match is pinned here.
var _ interface {
	SetRunTimeout(time.Duration)
} = (*Runner)(nil)

// stateTmps lists the save temp files in home: the names the atomic write stages before
// its rename.
func stateTmps(t *testing.T, home string) []string {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(home, cronStateFileName+".tmp*"))
	if err != nil {
		t.Fatal(err)
	}
	return names
}

// Parallel job fires and the sweep reach saveCronState at the same moment. The saves take
// turns inside the process, each with its own temp file, so every one lands: no save
// errors, the state file parses, and the last flush holds the final writes. The probe's
// shape: N goroutines x M saves on ONE Runner.
func TestSaveCronStateSerializesParallelSaves(t *testing.T) {
	const (
		writers = 16
		saves   = 75
	)
	home := t.TempDir()
	r := NewRunner(&Config{}, home)

	errs := make([]error, writers)
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < saves; j++ {
				r.mu.Lock()
				r.lastFire[fmt.Sprintf("job-%d", i)] = int64(j)
				r.mu.Unlock()
				if err := r.saveCronState(); err != nil {
					errs[i] = fmt.Errorf("writer %d, save %d: %w", i, j, err)
					return
				}
			}
		}(i)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}

	// The writes raced the same file but never mixed: whatever landed last parses.
	if st := readState(t, home); len(st.Jobs) == 0 || len(st.Jobs) > writers {
		t.Fatalf("state after %d parallel saves carries %d job keys, want 1..%d", writers*saves, len(st.Jobs), writers)
	}
	// One flush after the racing writes must hold every writer's last value.
	if err := r.saveCronState(); err != nil {
		t.Fatalf("final save: %v", err)
	}
	st := readState(t, home)
	if len(st.Jobs) != writers {
		t.Fatalf("final state carries %d job keys, want %d", len(st.Jobs), writers)
	}
	for i := 0; i < writers; i++ {
		key := fmt.Sprintf("job-%d", i)
		if got := st.Jobs[key]; got != saves-1 {
			t.Fatalf("final state %s = %d, want %d", key, got, saves-1)
		}
	}
	if left := stateTmps(t, home); len(left) != 0 {
		t.Fatalf("temp files left behind after the saves: %v", left)
	}
}
