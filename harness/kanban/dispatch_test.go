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

	"github.com/EndoTheDev/omega/core"
)

// fakeStarter records the spawn it is asked for, and hands back a fake run.
type fakeStarter struct {
	mu    sync.Mutex
	calls []core.WorkerStart
	err   error
	run   *fakeRun
}

func (f *fakeStarter) Start(ctx context.Context, args core.WorkerStart) (core.WorkerRun, error) {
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

func (f *fakeStarter) last() core.WorkerStart {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 {
		return core.WorkerStart{}
	}
	return f.calls[len(f.calls)-1]
}

// fakeModelLister answers the model list the test sets, the face the dispatcher refuses on.
type fakeModelLister struct {
	mu    sync.Mutex
	names []string
	err   error
}

func (f *fakeModelLister) ListModels() ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.names, f.err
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

func (r *fakeRun) Output() string {
	return r.Result()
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
	repo := gitRepo(t)
	card, err := s.CreateTask(ctx, DefaultBoardName, KanbanTask{Title: "a small card", Body: "WHY:\na reason.\n\nCHANGE:\none line.", Status: StatusReady, Workspace: repo})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	st := &fakeStarter{}
	ml := &fakeModelLister{}
	tp := &ToolProvider{board: s, dispatch: newDispatcher(func() core.WorkerStarter { return st }, func() modelLister { return ml }),
		dispatchConfig: DefaultDispatch()}
	_ = repo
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

// A card worker tells the gate and the audit that a kanban card started it.
func TestDispatchNamesItsOrigin(t *testing.T) {
	tp, st, cardID := dispatchFixture(t)
	defer release(st)
	if _, err := runDispatchTool(t, tp, map[string]any{"id": cardID}); err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if got := st.last().Origin; got != "kanban" {
		t.Errorf("a card worker's origin is %q, want kanban", got)
	}
}

func TestDispatchModelChoiceInAllThreeCases(t *testing.T) {
	for _, tc := range []struct {
		name string
		card string
		call string
		want string
	}{
		{name: "nothing named", card: "", call: "", want: ""},
		{name: "the card's field alone", card: "deepseek-v4.1-flash", call: "", want: "deepseek-v4.1-flash"},
		{name: "the call wins", card: "deepseek-v4.1-flash", call: "glm-5.4", want: "glm-5.4"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tp, st, cardID := dispatchFixture(t)
			defer release(st)
			tp.dispatch.models().(*fakeModelLister).names = []string{"deepseek-v4.1-flash", "glm-5.4"}
			if tc.card != "" {
				if _, err := tp.board.UpdateTask(context.Background(), DefaultBoardName, cardID, KanbanPatch{Model: &tc.card}); err != nil {
					t.Fatalf("set the card's model: %v", err)
				}
			}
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
	tp := &ToolProvider{board: s, dispatch: newDispatcher(func() core.WorkerStarter { return nil }, func() modelLister { return nil }), dispatchConfig: DefaultDispatch()}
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
	repo := gitRepo(t)
	for i := range ids {
		c, err := s.CreateTask(ctx, DefaultBoardName, KanbanTask{Title: "cap card", Status: StatusReady, Workspace: repo})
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

// A fixture whose card has no workspace, for the refusal's own test.
func noWorkspaceFixture(t *testing.T) (*ToolProvider, *fakeStarter, *fakeModelLister, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	s := openRegistryStore(t, home)
	card, err := s.CreateTask(context.Background(), DefaultBoardName, KanbanTask{Title: "no place", Status: StatusReady})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	st := &fakeStarter{}
	ml := &fakeModelLister{}
	tp := &ToolProvider{board: s, dispatch: newDispatcher(func() core.WorkerStarter { return st }, func() modelLister { return ml }),
		dispatchConfig: DefaultDispatch()}
	return tp, st, ml, card.ID
}

func TestDispatchUsesTheCardWorkspace(t *testing.T) {
	tp, st, cardID := dispatchFixture(t)
	defer release(st)
	if _, err := runDispatchTool(t, tp, map[string]any{"id": cardID}); err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	card, _ := tp.board.GetTask(context.Background(), DefaultBoardName, cardID)
	got := st.last().Dir
	want := filepath.Join(card.Workspace, ".worktrees", cardID)
	if got != want {
		t.Errorf("worker dir %q, want a worktree cut from the card's workspace %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(got, "README.md")); err != nil {
		t.Errorf("the worktree holds no file of the card's workspace repo: %v", err)
	}
}

func TestDispatchRefusesACardWithNoWorkspace(t *testing.T) {
	tp, st, ml, cardID := noWorkspaceFixture(t)
	ml.names = []string{"deepseek-v4.1-flash"}
	if _, err := runDispatchTool(t, tp, map[string]any{"id": cardID, "model": "deepseek-v4.1-flash"}); err == nil {
		t.Fatalf("a card with no workspace and no chat folder started a worker")
	} else if !strings.Contains(err.Error(), "no workspace") {
		t.Fatalf("want the workspace refusal, got %v", err)
	}
	if len(st.calls) != 0 {
		t.Errorf("the refusal came after a spawn: %d calls", len(st.calls))
	}
	card, _ := tp.board.GetTask(context.Background(), DefaultBoardName, cardID)
	if card.Status != StatusReady {
		t.Errorf("the refused card moved to %q, want ready", card.Status)
	}
}

func TestDispatchUsesTheChatFolderWhenTheCardHasNone(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	s := openRegistryStore(t, home)
	card, err := s.CreateTask(context.Background(), DefaultBoardName, KanbanTask{Title: "no place", Status: StatusReady})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	st := &fakeStarter{}
	ml := &fakeModelLister{}
	tp := &ToolProvider{board: s, dispatch: newDispatcher(func() core.WorkerStarter { return st }, func() modelLister { return ml }),
		dispatchConfig: DefaultDispatch()}
	defer release(st)
	chat := gitRepo(t)
	ctx := core.WithRunWorkspace(context.Background(), chat, "")
	tool := tp.Tools()["kanban.dispatch"]
	if _, err := tool.Run(ctx, map[string]any{"id": card.ID}); err != nil {
		t.Fatalf("dispatch from a chat folder: %v", err)
	}
	got := st.last().Dir
	want := filepath.Join(chat, ".worktrees", card.ID)
	if got != want {
		t.Errorf("worker dir %q, want the chat's folder %q", got, want)
	}
}

func TestDispatchRefusesAModelTheProviderCannotReach(t *testing.T) {
	tp, st, cardID := dispatchFixture(t)
	ml := tp.dispatch.models().(*fakeModelLister)
	ml.names = []string{"deepseek-v4.1-flash", "glm-5.3-flash"}
	_, err := runDispatchTool(t, tp, map[string]any{"id": cardID, "model": "glm-5.4"})
	if err == nil || !strings.Contains(err.Error(), "cannot reach model") {
		t.Fatalf("want the model refusal, got %v", err)
	}
	if !strings.Contains(err.Error(), "deepseek-v4.1-flash") {
		t.Errorf("the refusal does not list the models it can reach: %v", err)
	}
	if len(st.calls) != 0 {
		t.Errorf("the refusal came after a spawn: %d calls", len(st.calls))
	}
}

func TestDispatchRefusesAProcessOutsideAnyRepo(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	s := openRegistryStore(t, home)
	// A card whose workspace is a folder that is no git repo, the shape a process that
	// stands at the disk root would cut from.
	empty := t.TempDir()
	card, err := s.CreateTask(context.Background(), DefaultBoardName, KanbanTask{Title: "no repo", Status: StatusReady, Workspace: empty})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	st := &fakeStarter{}
	tp := &ToolProvider{board: s, dispatch: newDispatcher(func() core.WorkerStarter { return st }, func() modelLister { return nil }),
		dispatchConfig: DefaultDispatch()}
	if _, err := runDispatchTool(t, tp, map[string]any{"id": card.ID}); err == nil {
		t.Fatalf("a workspace that is no git repo started a worker")
	} else if !strings.Contains(err.Error(), "worktree") {
		t.Fatalf("want the worktree refusal naming the git fault, got %v", err)
	}
	if len(st.calls) != 0 {
		t.Errorf("the refusal came after a spawn: %d calls", len(st.calls))
	}
}

func TestKanbanCardStoresItsWorkspaceAgentAndModel(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	s := openRegistryStore(t, home)
	ctx := context.Background()
	ws, ag, md := "/tmp/a-project", "builder", "deepseek-v4.1-flash"
	card, err := s.CreateTask(ctx, DefaultBoardName, KanbanTask{Title: "placed", Status: StatusReady})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := s.UpdateTask(ctx, DefaultBoardName, card.ID, KanbanPatch{Workspace: &ws, Agent: &ag, Model: &md}); err != nil {
		t.Fatalf("update: %v", err)
	}
	got, err := s.GetTask(ctx, DefaultBoardName, card.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Workspace != ws || got.Agent != ag || got.Model != md {
		t.Errorf("stored %q %q %q, want %q %q %q", got.Workspace, got.Agent, got.Model, ws, ag, md)
	}
	// an empty patch field leaves the stored value alone
	empty := ""
	if _, err := s.UpdateTask(ctx, DefaultBoardName, card.ID, KanbanPatch{Agent: &empty}); err != nil {
		t.Fatalf("clear: %v", err)
	}
	got, _ = s.GetTask(ctx, DefaultBoardName, card.ID)
	if got.Agent != "" || got.Model != md || got.Workspace != ws {
		t.Errorf("clearing one field moved another: %q %q %q", got.Workspace, got.Agent, got.Model)
	}
	// a card made before the three fields existed still loads
	old, err := s.q.ExecContext(ctx, `UPDATE tasks SET workspace='', agent='', model='' WHERE id=?`, card.ID)
	if err != nil {
		t.Fatalf("age the row: %v", err)
	}
	_ = old
	got, err = s.GetTask(ctx, DefaultBoardName, card.ID)
	if err != nil {
		t.Fatalf("get after aging: %v", err)
	}
	if got.Workspace != "" {
		t.Errorf("an empty stored workspace read back %q", got.Workspace)
	}
}

// TestKanbanUpdateToolCarriesWorkspaceAgentAndModel proves the hand door: the update
// tool sets the three dispatch fields on a card, and clearing one leaves the others.
func TestKanbanUpdateToolCarriesWorkspaceAgentAndModel(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	s := openRegistryStore(t, home)
	ctx := context.Background()
	card, err := s.CreateTask(ctx, DefaultBoardName, KanbanTask{Title: "by hand", Status: StatusReady})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	p := &ToolProvider{board: s}
	for _, args := range []map[string]any{
		{"id": card.ID, "workspace": "/tmp/a-project"},
		{"id": card.ID, "agent": "builder"},
		{"id": card.ID, "model": "deepseek-v4.1-flash"},
	} {
		tool, ok := p.Tools()["kanban.update"]
		if !ok {
			t.Fatalf("no tool kanban.update")
		}
		if _, err := tool.Run(ctx, args); err != nil {
			t.Fatalf("update %v: %v", args, err)
		}
	}
	got, err := s.GetTask(ctx, DefaultBoardName, card.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Workspace != "/tmp/a-project" || got.Agent != "builder" || got.Model != "deepseek-v4.1-flash" {
		t.Fatalf("after three updates = %q %q %q", got.Workspace, got.Agent, got.Model)
	}
	// clearing one field leaves the other two
	tool := p.Tools()["kanban.update"]
	if _, err := tool.Run(ctx, map[string]any{"id": card.ID, "agent": ""}); err != nil {
		t.Fatalf("clear agent: %v", err)
	}
	got, _ = s.GetTask(ctx, DefaultBoardName, card.ID)
	if got.Agent != "" || got.Workspace != "/tmp/a-project" || got.Model != "deepseek-v4.1-flash" {
		t.Errorf("clearing agent moved the others: %q %q %q", got.Workspace, got.Agent, got.Model)
	}
}

// A service offered in a shape the worker contract does not know. It satisfies no face.
type notAStarter struct{}

// TestDispatchNamesAWrongShapedService proves the second answer: a delegate service of
// the wrong shape is refused with a reason that names the shape, never read as an absent
// capsule. The two answers have different fixes.
func TestDispatchNamesAWrongShapedService(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	s := openRegistryStore(t, home)
	card, err := s.CreateTask(context.Background(), DefaultBoardName, KanbanTask{Title: "shape", Status: StatusReady, Workspace: gitRepo(t)})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	tp := &ToolProvider{board: s, dispatch: newDispatcher(func() core.WorkerStarter {
		return wrongShapedStarter{offered: notAStarter{}}
	}, func() modelLister { return nil }), dispatchConfig: DefaultDispatch()}
	_, err = runDispatchTool(t, tp, map[string]any{"id": card.ID})
	if err == nil || !strings.Contains(err.Error(), "offered in a shape") {
		t.Fatalf("want the wrong-shape refusal, got %v", err)
	}
	if strings.Contains(err.Error(), "capsule is off") {
		t.Errorf("a wrong-shaped service was answered as an absent capsule: %v", err)
	}
}

// TestDispatchAbsentServiceSaysTheCapsuleIsOff keeps the nil answer's meaning: a service
// that was never offered is the capsule that is off.
func TestDispatchAbsentServiceSaysTheCapsuleIsOff(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	s := openRegistryStore(t, home)
	card, err := s.CreateTask(context.Background(), DefaultBoardName, KanbanTask{Title: "absent", Status: StatusReady, Workspace: gitRepo(t)})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	tp := &ToolProvider{board: s, dispatch: newDispatcher(func() core.WorkerStarter { return nil }, func() modelLister { return nil }), dispatchConfig: DefaultDispatch()}
	_, err = runDispatchTool(t, tp, map[string]any{"id": card.ID})
	if err == nil || !strings.Contains(err.Error(), "capsule is off") {
		t.Fatalf("want the capsule-off answer, got %v", err)
	}
}
