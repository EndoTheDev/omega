package cron

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/testutil"

	"github.com/EndoTheDev/omega/agent/loop"
	"github.com/EndoTheDev/omega/core"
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
		Job{Name: "slow", Schedule: "0 8 * * *", Prompt: "p"},
		Job{Name: "fast", Schedule: "0 9 * * *", Prompt: "p"},
	)

	entered := make(chan string, 4)
	release := make(chan struct{})
	r.runTurn = func(ctx context.Context, sessionID string, job Job, prompt string) (string, error) {
		entered <- job.Name
		<-release
		return "done " + job.Name, nil
	}

	ctx := context.Background()
	var fired sync.WaitGroup
	fired.Add(1)
	go func() { // slow begins
		defer fired.Done()
		r.fire(ctx, r.jobsSnapshot()[0], time.Now())
	}()
	if got := <-entered; got != "slow" {
		t.Fatalf("first fire = %s, want slow", got)
	}

	// Second fire of the same job skips, logged, never queued.
	r.fire(ctx, r.jobsSnapshot()[0], time.Now())

	fired.Add(1)
	go func() {
		defer fired.Done()
		r.fire(ctx, r.jobsSnapshot()[1], time.Now())
	}()
	if got := <-entered; got != "fast" {
		t.Fatalf("parallel fire = %s, want fast", got)
	}

	close(release)
	// Fires write cronstate.json into the TempDir; wait them out so cleanup never races.
	fired.Wait()
}

func TestFireGuardLogsSkip(t *testing.T) {
	rec := newLogRecorder()
	home := t.TempDir()
	r := newTestRunner(t, home, Job{Name: "busy", Schedule: "0 8 * * *", Prompt: "p"})
	r.logger = rec

	release := make(chan struct{})
	r.runTurn = func(ctx context.Context, sessionID string, job Job, prompt string) (string, error) {
		<-release
		return "ok", nil
	}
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
	close(release)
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

	var fired []time.Time
	r.runTurn = func(ctx context.Context, sessionID string, job Job, prompt string) (string, error) {
		fired = append(fired, r.now())
		return "ok", nil
	}

	now := r.now()
	r.catchUp(context.Background(), now)
	if len(fired) != 1 {
		t.Fatalf("catch-up fired %d times, want 1", len(fired))
	}

	prev := mustLocal(2026, 10, 17, 7, 30)
	got, _ := r.lastFireOf("daily")
	if got != prev.Unix() {
		t.Fatalf("state = %d, want missed scheduled time %d", got, prev.Unix())
	}

	r.catchUp(context.Background(), now)
	if len(fired) != 1 {
		t.Fatalf("second catch-up fired again (%d total), want 1", len(fired))
	}
}

func TestCatchUpSkipsOlderThan24h(t *testing.T) {
	home := t.TempDir()
	r := newTestRunner(t, home, Job{Name: "weekly", Schedule: "0 9 * * 0", Prompt: "p"})

	last := mustLocal(2026, 10, 9, 9, 0)
	r.lastFire["weekly"] = last.Unix()

	fired := false
	r.runTurn = func(ctx context.Context, sessionID string, job Job, prompt string) (string, error) {
		fired = true
		return "ok", nil
	}
	r.catchUp(context.Background(), r.now())
	if fired {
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

	fired := false
	r.runTurn = func(ctx context.Context, sessionID string, job Job, prompt string) (string, error) {
		fired = true
		return "ok", nil
	}
	r.catchUp(context.Background(), r.now())
	if fired {
		t.Fatal("disabled job catch-up fired")
	}
}

func TestCatchUpSkipsNeverFiredJob(t *testing.T) {
	r := newTestRunner(t, t.TempDir(), Job{Name: "fresh", Schedule: "30 7 * * *", Prompt: "p"})
	fired := false
	r.runTurn = func(ctx context.Context, sessionID string, job Job, prompt string) (string, error) {
		fired = true
		return "ok", nil
	}
	r.catchUp(context.Background(), r.now())
	if fired {
		t.Fatal("job with no recorded last fire catch-up fired")
	}
}

func TestFirePersistsSessionAndState(t *testing.T) {
	home := t.TempDir()
	r := newTestRunner(t, home, Job{Name: "jt", Schedule: "0 8 * * *", Prompt: "hello", Deliver: "none"})
	st, err := store.Open(filepath.Join(home, "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	r.store = st

	script := []core.ProviderStreamEvent{
		core.ResponseChunk{Type: "response_chunk", Content: "thinking"},
		core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "nop"}},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	}
	final := []core.ProviderStreamEvent{
		core.ResponseChunk{Type: "response_chunk", Content: "final answer"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	}
	// WithDelay spaces the scripted events so the phase meters measure real wall-clock.
	prov := testutil.NewScripts[agent.Provider]("test", script, final).WithDelay(5 * time.Millisecond)
	r.ag = agent.NewAgent(prov, map[string]core.Tool{
		"nop": {
			Description: "test no-op",
			Run:         func(_ context.Context, _ map[string]any) (string, error) { return "ok", nil },
		},
	}, 0)
	r.ag.SetLoopProvider(loop.Loop{})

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
	msgs, err := st.GetMessages(context.Background(), sessions[0].ID)
	if err != nil {
		t.Fatalf("get messages: %v", err)
	}
	if len(msgs) != 4 {
		t.Fatalf("want prompt+assistant+result+answer persisted, got %d messages", len(msgs))
	}
	if u, ok := msgs[0].(core.User); !ok || !stampedPrompt(u.Content, "hello") {
		t.Fatalf("first message not the prompt: %v", msgs[0])
	}
	// The history law: the row read back from the store is byte-identical to the message
	// the model saw, stamp included.
	sawUser := ""
	for _, m := range prov.LastMessages {
		if u, ok := m.(core.User); ok {
			sawUser = u.Content
		}
	}
	if got := msgs[0].(core.User).Content; sawUser != got {
		t.Fatalf("wire user message = %q, store row = %q - the stamp did not survive read-back", sawUser, got)
	}
	a, isAssistant := msgs[1].(core.Assistant)
	if !isAssistant || len(a.ToolCalls) != 1 {
		t.Fatalf("second message not the assistant-with-calls: %v", msgs[1])
	}
	if _, ok := msgs[2].(core.ToolResult); !ok {
		t.Fatalf("third message not the tool result: %v", msgs[2])
	}
	if b, ok := msgs[3].(core.Assistant); !ok || agent.MessageText(b) != "final answer" {
		t.Fatalf("fourth message not the answer: %v", msgs[3])
	}
	if a.Timing == nil {
		t.Fatalf("assistant-with-calls carries no timing")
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
func TestFireReadsTheStoreSeamLive(t *testing.T) {
	r := newTestRunner(t, t.TempDir(), Job{Name: "live", Schedule: "0 8 * * *", Prompt: "hello", Deliver: "none"})
	ctx := &core.Context{}
	r.ctx = ctx

	first := &fakeStore{}
	ctx.ApplyOffer("store", "store", first)

	prov := testutil.NewScripts[agent.Provider]("test", []core.ProviderStreamEvent{
		core.ResponseChunk{Type: "response_chunk", Content: "answer"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	})
	r.ag = agent.NewAgent(prov, nil, 0)
	r.ag.SetLoopProvider(loop.Loop{})

	job := r.jobsSnapshot()[0]
	r.fire(context.Background(), job, r.now())
	if created, appends, tokens := first.counts(); created != 1 || appends == 0 || tokens != 1 {
		t.Fatalf("first store saw create=%d append=%d tokens=%d, want 1/nonzero/1", created, appends, tokens)
	}

	// Store off: the fire still runs, and the dropped handle is never touched.
	ctx.DropOffer("store", "store")
	r.fire(context.Background(), job, r.now())
	if created, _, _ := first.counts(); created != 1 {
		t.Fatalf("the store-off fire wrote to the dropped handle: create=%d", created)
	}

	// Store on again, a new handle: the next fire saves its transcript there.
	second := &fakeStore{}
	ctx.ApplyOffer("store", "store", second)
	r.fire(context.Background(), job, r.now())
	if created, appends, tokens := second.counts(); created != 1 || appends == 0 || tokens != 1 {
		t.Fatalf("the fire after the toggle did not see the live handle: create=%d append=%d tokens=%d", created, appends, tokens)
	}
}

func TestDeliverJournalCreatesFileAndAppends(t *testing.T) {
	home := t.TempDir()
	r := newTestRunner(t, home, Job{Name: "daily-journal", Schedule: "0 8 * * *", Prompt: "p", Deliver: "journal"})
	r.now = func() time.Time { return mustLocal(2026, 10, 17, 8, 0) }
	r.runTurn = func(ctx context.Context, sessionID string, job Job, prompt string) (string, error) {
		return "journal body", nil
	}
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
	r.runTurn = func(ctx context.Context, sessionID string, job Job, prompt string) (string, error) {
		return "second entry", nil
	}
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
	r.runTurn = func(ctx context.Context, sessionID string, job Job, prompt string) (string, error) {
		return "memory note", nil
	}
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
	r.runTurn = func(ctx context.Context, sessionID string, job Job, prompt string) (string, error) {
		return "ignored", nil
	}
	r.fire(context.Background(), r.jobsSnapshot()[0], r.now())
	if _, err := os.Stat(filepath.Join(home, "journal")); !os.IsNotExist(err) {
		t.Fatalf("journal dir created under deliver none: %v", err)
	}
}

func TestDeliverSkipsEmptyFinal(t *testing.T) {
	home := t.TempDir()
	r := newTestRunner(t, home, Job{Name: "e", Schedule: "0 8 * * *", Prompt: "p", Deliver: "journal"})
	r.runTurn = func(ctx context.Context, sessionID string, job Job, prompt string) (string, error) {
		return "", fmt.Errorf("provider down")
	}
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

// TestFireTurnCapUsesConfiguredRunTimeout pins the turn's wall-clock cap.
func TestFireTurnCapUsesConfiguredRunTimeout(t *testing.T) {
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

			var got time.Duration
			var hasDeadline bool
			r.runTurn = func(ctx context.Context, sessionID string, job Job, prompt string) (string, error) {
				deadline, ok := ctx.Deadline()
				if ok {
					got = time.Until(deadline)
				}
				hasDeadline = ok
				return "ok", nil
			}
			r.fire(context.Background(), r.jobsSnapshot()[0], time.Now())

			if !hasDeadline {
				t.Fatalf("fire ran the turn with no deadline; want the %s cap", tc.want)
			}
			// The deadline is stamped microseconds before the turn starts;
			// a second of slack either way keeps the pin about the VALUE,
			// never about scheduling jitter (the waitFor law).
			if got < tc.want-time.Second || got > tc.want+time.Second {
				t.Fatalf("turn cap = %s, want %s", got.Round(time.Millisecond), tc.want)
			}
		})
	}
}

// TestFireTurnCapHostPushWins pins the host push: the fire's cap is the value the HOST
// resolved from the config file it actually booted on - an explicit `--config
// <elsewhere>` path, or the exe-dir home an install without OMEGA_HOME resolves - which
// this module cannot re-derive from its own home candidates.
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
	if got := firedTurnCap(t, r); !withinASecond(got, 45*time.Second) {
		t.Fatalf("turn cap = %s, want the host-pushed 45s (the push must beat the home-candidate read)", got.Round(time.Millisecond))
	}
	// A later push lands too: the settings lane re-sends the knob on
	// every save, and the next fire must follow it.
	r.SetRunTimeout(2 * time.Minute)
	if got := firedTurnCap(t, r); !withinASecond(got, 2*time.Minute) {
		t.Fatalf("turn cap after re-push = %s, want 2m", got.Round(time.Millisecond))
	}
	r.SetRunTimeout(0)
	if got := firedTurnCap(t, r); !withinASecond(got, 9999*time.Second) {
		t.Fatalf("turn cap after clearing the push = %s, want the file's 9999s", got.Round(time.Minute))
	}
	bare := newTestRunner(t, t.TempDir(), Job{Name: "capped", Schedule: "0 8 * * *", Prompt: "p"})
	bare.SetRunTimeout(0)
	if got := firedTurnCap(t, bare); !withinASecond(got, turnCapDefault) {
		t.Fatalf("turn cap with nothing set = %s, want %s", got.Round(time.Second), turnCapDefault)
	}
}

func firedTurnCap(t *testing.T, r *Runner) time.Duration {
	t.Helper()
	var got time.Duration
	var hasDeadline bool
	r.runTurn = func(ctx context.Context, sessionID string, job Job, prompt string) (string, error) {
		deadline, ok := ctx.Deadline()
		if ok {
			got = time.Until(deadline)
		}
		hasDeadline = ok
		return "ok", nil
	}
	r.fire(context.Background(), r.jobsSnapshot()[0], time.Now())
	if !hasDeadline {
		t.Fatalf("fire ran the turn with no deadline; want the configured cap")
	}
	return got
}

// withinASecond keeps a cap pin about the VALUE, never about scheduling jitter.
func withinASecond(got, want time.Duration) bool {
	return got >= want-time.Second && got <= want+time.Second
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
