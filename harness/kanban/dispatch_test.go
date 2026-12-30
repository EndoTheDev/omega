package kanban

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeStarter records the spawn it is asked for, and hands back a fake run.
type fakeStarter struct {
	mu    sync.Mutex
	calls []delegateStartArgs
	err   error
	run   *fakeRun
}

func (f *fakeStarter) Start(ctx context.Context, args delegateStartArgs) (startedRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, args)
	if f.err != nil {
		return nil, f.err
	}
	if f.run == nil {
		f.run = &fakeRun{release: make(chan struct{})}
	}
	return f.run, nil
}

func (f *fakeStarter) last() delegateStartArgs {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 {
		return delegateStartArgs{}
	}
	return f.calls[len(f.calls)-1]
}

// fakeRun ends when the test releases it, and reports what the test set.
type fakeRun struct {
	mu      sync.Mutex
	release chan struct{}
	report  string
	err     error
	session string
}

func (r *fakeRun) Wait() error {
	<-r.release
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.err
}

func (r *fakeRun) Result() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.report
}

func (r *fakeRun) Session() string { return r.session }

func (r *fakeRun) setReport(text string) {
	r.mu.Lock()
	r.report = text
	r.mu.Unlock()
}

// gitRepo makes a real git repo with one commit on a dev branch: what the worktree cut
// reads.
func gitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init", "-b", "dev")
	run("config", "user.email", "test@example.invalid")
	run("config", "user.name", "test")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("fixture\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	run("add", "README.md")
	run("commit", "-m", "fixture")
	return dir
}

// dispatchFixture is a board with one ready card, and a dispatcher on a fake starter and
// a real git repo.
func dispatchFixture(t *testing.T) (*ToolProvider, *fakeStarter, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	s := openRegistryStore(t, home)
	ctx := context.Background()
	card, err := s.CreateTask(ctx, DefaultBoardName, KanbanTask{Title: "a small card", Body: "WHY:\na reason.\n\nCHANGE:\none line.", Status: StatusReady})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	st := &fakeStarter{}
	tp := &ToolProvider{board: s, dispatch: newDispatcher(func() spawnStarter { return st }, gitRepo(t)),
		dispatchConfig: DefaultDispatch()}
	return tp, st, card.ID
}

// runDispatchTool calls kanban.dispatch through the fixture's provider, so the tool
// reads the dispatcher and the config the mount would have handed it.
func runDispatchTool(t *testing.T, tp *ToolProvider, args map[string]any) (string, error) {
	t.Helper()
	tool, ok := tp.Tools()["kanban.dispatch"]
	if !ok {
		t.Fatalf("no tool kanban.dispatch")
	}
	return tool.Run(context.Background(), args)
}

// release lets the fixture's fake run end.
func release(st *fakeStarter) {
	if st.run != nil {
		st.run.release <- struct{}{}
	}
}

func TestDispatchStartsOneWorkerWithTheCardAsFirstMessage(t *testing.T) {
	tp, st, cardID := dispatchFixture(t)
	defer release(st)
	out, err := runDispatchTool(t, tp, map[string]any{"id": cardID})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if !strings.Contains(out, "worker started") {
		t.Fatalf("answer %q", out)
	}
	got := st.last()
	if got.Prompt != "a small card\n\nWHY:\na reason.\n\nCHANGE:\none line." {
		t.Errorf("first message is not the card's title and body: %q", got.Prompt)
	}
	if len(got.SystemPrompt) != 1 || !strings.Contains(got.SystemPrompt[0], "You have at most 100 turns") {
		t.Errorf("system line wrong: %q", got.SystemPrompt)
	}
	if got.Dir == "" || !strings.HasSuffix(got.Dir, ".worktrees/"+cardID) {
		t.Errorf("the worker was not given the card's worktree: %q", got.Dir)
	}
	want := "OMEGA_MAX_TURNS=100"
	found := false
	for _, e := range got.Env {
		if e == want {
			found = true
		}
	}
	if !found {
		t.Errorf("env lacks %s: %v", want, got.Env)
	}
}

func TestDispatchModelChoiceInAllThreeCases(t *testing.T) {
	for _, tc := range []struct {
		name    string
		setting string
		call    string
		want    string
	}{
		{name: "nothing named", setting: "", call: "", want: ""},
		{name: "the setting alone", setting: "deepseek-v4.1-flash", call: "", want: "deepseek-v4.1-flash"},
		{name: "the call wins", setting: "deepseek-v4.1-flash", call: "glm-5.4", want: "glm-5.4"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tp, st, cardID := dispatchFixture(t)
			defer release(st)
			tp.dispatchConfig = DispatchConfig{Model: tc.setting, MaxWorkers: 3, MaxTurns: 100}
			if _, err := runDispatchTool(t, tp, map[string]any{"id": cardID, "model": tc.call}); err != nil {
				t.Fatalf("dispatch: %v", err)
			}
			if got := st.last().Model; got != tc.want {
				t.Errorf("model %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDispatchRefusedWhenTheDelegateIsOff(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	s := openRegistryStore(t, home)
	card, err := s.CreateTask(context.Background(), DefaultBoardName, KanbanTask{Title: "x", Status: StatusReady})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	tp := &ToolProvider{board: s, dispatch: newDispatcher(func() spawnStarter { return nil }, t.TempDir()), dispatchConfig: DefaultDispatch()}
	_, err = runDispatchTool(t, tp, map[string]any{"id": card.ID})
	if err == nil || !strings.Contains(err.Error(), "delegate capsule is off") {
		t.Fatalf("want the delegate-off refusal, got %v", err)
	}
}

func TestDispatchWorkerCapRefusesAFourthWorker(t *testing.T) {
	tp, st, _ := dispatchFixture(t)
	s := tp.board.(*Store)
	ctx := context.Background()
	ids := make([]string, 4)
	for i := range ids {
		c, err := s.CreateTask(ctx, DefaultBoardName, KanbanTask{Title: "cap card", Status: StatusReady})
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		ids[i] = c.ID
	}
	// the runs never end, so three fill the cap
	for i := 0; i < 3; i++ {
		if _, err := runDispatchTool(t, tp, map[string]any{"id": ids[i]}); err != nil {
			t.Fatalf("dispatch %d: %v", i, err)
		}
	}
	_, err := runDispatchTool(t, tp, map[string]any{"id": ids[3]})
	if err == nil || !strings.Contains(err.Error(), "the cap is 3") {
		t.Fatalf("want the cap refusal, got %v", err)
	}
	for i := 0; i < 3; i++ {
		release(st)
	}
}

func TestDispatchWorkerWithoutSessionRecordIsMarkedStalled(t *testing.T) {
	tp, st, cardID := dispatchFixture(t)
	s := tp.board.(*Store)
	if _, err := runDispatchTool(t, tp, map[string]any{"id": cardID}); err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	defer release(st)
	tp.dispatch.mu.Lock()
	w := tp.dispatch.workers[cardID]
	tp.dispatch.mu.Unlock()
	if w == nil {
		t.Fatalf("no worker on the card")
	}
	st.run.mu.Lock()
	st.run.session = ""
	st.run.mu.Unlock()
	for i := 0; i < 3; i++ {
		tp.dispatch.beat(context.Background(), s, w)
	}
	card, err := s.GetTask(context.Background(), DefaultBoardName, cardID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if card.Status != StatusBlocked {
		t.Errorf("a silent worker leaves the card %q, want blocked", card.Status)
	}
	comments, _ := s.GetTaskComments(context.Background(), DefaultBoardName, cardID)
	if len(comments) == 0 || !strings.Contains(comments[len(comments)-1].Body, "stalled") {
		t.Errorf("no stall comment among %d comments", len(comments))
	}
}

// TestDispatchFailedStartLeavesTheCardReady pins the fix for review finding C: the card
// moves to running only after the spawn holds, so a failed spawn leaves it in ready with
// one comment that says why.
func TestDispatchFailedStartLeavesTheCardReady(t *testing.T) {
	tp, st, cardID := dispatchFixture(t)
	st.err = errors.New("omega binary not found: set OMEGA_BIN")
	_, err := runDispatchTool(t, tp, map[string]any{"id": cardID})
	if err == nil || !strings.Contains(err.Error(), "could not start") == false && !strings.Contains(err.Error(), "OMEGA_BIN") {
		t.Fatalf("want the spawn's error, got %v", err)
	}
	s := tp.board.(*Store)
	card, getErr := s.GetTask(context.Background(), DefaultBoardName, cardID)
	if getErr != nil {
		t.Fatalf("get: %v", getErr)
	}
	if card.Status != StatusReady {
		t.Errorf("a failed start leaves the card %q, want ready: nothing ran", card.Status)
	}
	comments, _ := s.GetTaskComments(context.Background(), DefaultBoardName, cardID)
	last := ""
	if len(comments) > 0 {
		last = comments[len(comments)-1].Body
	}
	if !strings.Contains(last, "could not start") {
		t.Errorf("the last comment %q does not say the start failed", last)
	}
	tp.dispatch.mu.Lock()
	_, still := tp.dispatch.workers[cardID]
	tp.dispatch.mu.Unlock()
	if still {
		t.Errorf("the worker row stays after a failed start")
	}
}

func TestDispatchLandsTheResultCommentAndMovesTheCardToReview(t *testing.T) {
	tp, st, cardID := dispatchFixture(t)
	s := tp.board.(*Store)
	if _, err := runDispatchTool(t, tp, map[string]any{"id": cardID}); err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	st.run.setReport("commit abc123, one file, its test passes")
	release(st)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		card, err := s.GetTask(context.Background(), DefaultBoardName, cardID)
		if err == nil && card.Status == StatusReview {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	card, _ := s.GetTask(context.Background(), DefaultBoardName, cardID)
	if card.Status != StatusReview {
		t.Errorf("card %q, want review", card.Status)
	}
	comments, _ := s.GetTaskComments(context.Background(), DefaultBoardName, cardID)
	landed := false
	for _, c := range comments {
		if strings.Contains(c.Body, "commit abc123") {
			landed = true
		}
	}
	if !landed {
		t.Errorf("the result comment never landed among %d comments", len(comments))
	}
}

var _ = errors.New
