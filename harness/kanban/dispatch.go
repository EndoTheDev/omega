package kanban

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/EndoTheDev/omega/core"
)

// spawnStarter is the consumer-owned face on the delegate service: what kanban.dispatch
// needs to start one worker, and nothing about the delegate's own types.
type spawnStarter interface {
	Start(ctx context.Context, args delegateStartArgs) (startedRun, error)
}

// delegateStartArgs mirrors the delegate's StartArgs by value: a face the consumer owns.
type delegateStartArgs struct {
	Prompt       string
	Agent        string
	Model        string
	Dir          string
	SystemPrompt []string
	Env          []string
	Session      string
	TaskID       string
	Timeout      int
}

// startedRun is one started worker: wait for its end and read its report.
type startedRun interface {
	Wait() error
	Result() string
	Session() string
}

// workerState is what the card's row says about its worker.
const (
	workerStarted = "started"
	workerRunning = "running"
	workerDone    = "done"
	workerStopped = "stopped"
	workerStalled = "stalled"
)

// beatInterval is how often a running worker writes its progress line.
const beatInterval = time.Minute

// stalledAfter is the silent beats a worker may miss before the card marks it stalled.
const stalledAfter = 3

// dispatcher owns the card workers: the cap, the worktrees and the beats.
type dispatcher struct {
	mu      sync.Mutex
	workers map[string]*worker
	// resolve finds the delegate service at call time; nil means the delegate is off.
	resolve func() spawnStarter
	// models finds the provider service at call time, for the model refusal.
	models func() modelLister
}

type worker struct {
	cardID string
	board  string
	run    startedRun
	// last is the last progress line the beat wrote.
	last string
	// quiet is the beats the worker has been silent for.
	quiet int
	// done closes when the worker ends.
	done chan struct{}
	// cancel stops the beat goroutine.
	cancel context.CancelFunc
}

func newDispatcher(resolve func() spawnStarter, models func() modelLister) *dispatcher {
	return &dispatcher{workers: make(map[string]*worker), resolve: resolve, models: models}
}

// branchName is the card's branch, the implement-it law: wt/<card id>.
func branchName(cardID string) string { return "wt/" + cardID }

// worktreePath is the card's worktree under the workspace.
func worktreePath(workspace, cardID string) string {
	return filepath.Join(workspace, ".worktrees", cardID)
}

// ensureWorktree cuts the card's worktree from dev when missing, and reuses it when present.
// ensureWorktree cuts the card's worktree from the workspace, under the workspace's own
// .worktrees folder, and reuses it when present.
func ensureWorktree(ctx context.Context, workspace, cardID string) (string, error) {
	path := worktreePath(workspace, cardID)
	if _, err := os.Stat(filepath.Join(path, ".git")); err == nil {
		return path, nil
	}
	cmd := exec.CommandContext(ctx, "git", "worktree", "add", "-b", branchName(cardID), path, "dev")
	cmd.Dir = workspace
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("worktree: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return path, nil
}

// workerLine is the system line the worker reads: the rules of the run, never the task.
func workerLine(maxTurns int) string {
	return fmt.Sprintf("You are working on one kanban card in your own worktree. The card's text is your first message and your whole task. "+
		"Commit on your branch only: never merge, never push, never cut a tag. "+
		"You have at most %d turns. Near the end, commit what is whole and proven, then write your result as one comment on the card with kanban.comment: the commit, the files, the proof and what was left out. "+
		"Never ask a person a question: every request you make is answered no at once.", maxTurns)
}

// firstMessage is the worker's first message: the card's title and body, nothing else.
func firstMessage(t KanbanTask) string {
	return t.Title + "\n\n" + t.Body
}

// model picks the worker's model: the call wins, then the card's field, then the agent's
// own, which means no model is named for the spawn.
func model(call, cardField string) string {
	if strings.TrimSpace(call) != "" {
		return strings.TrimSpace(call)
	}
	return strings.TrimSpace(cardField)
}

// modelLister is the consumer-owned face on the provider service: the models the serving
// provider can reach, for the refusal that names what it can pick.
type modelLister interface {
	ListModels() ([]string, error)
}

// refuseUnreachableModel stops a dispatch before a spawn when the serving provider cannot
// reach the named model. The answer lists the models it can reach, so the next call is
// right. A provider that cannot be asked is not a refusal: the check is skipped.
func (d *dispatcher) refuseUnreachableModel(name string) error {
	if strings.TrimSpace(name) == "" {
		return nil
	}
	if d.models == nil {
		return nil
	}
	lister := d.models()
	if lister == nil {
		return nil
	}
	names, err := lister.ListModels()
	if err != nil {
		return nil
	}
	for _, n := range names {
		if n == name {
			return nil
		}
	}
	return fmt.Errorf("kanban.dispatch refused: the serving provider cannot reach model %q. Its models are: %s", name, strings.Join(names, ", "))
}


// resolveWorkspace is the three-link rule. The workspace named on the card wins, else the
// folder of the chat the call was made from, else a refusal that names the fix. The folder
// the process stands in is never a fallback: on an installed app it is the disk root.
func resolveWorkspace(card, chat string) (string, error) {
	if w := strings.TrimSpace(card); w != "" {
		return w, nil
	}
	if c := strings.TrimSpace(chat); c != "" {
		return c, nil
	}
	return "", fmt.Errorf("kanban.dispatch refused: this card has no workspace and the call came from no chat folder. Set the card's workspace, or dispatch from a chat that has one")
}

// dispatch starts one worker on a card. The card must be in ready, the worker cap must hold,
// and the delegate service must be up.
func (d *dispatcher) dispatch(ctx context.Context, b KanbanProvider, board, cardID, agentName, modelCall string, cfg DispatchConfig) (string, error) {
	starter := d.resolve()
	if starter == nil {
		return "", fmt.Errorf("kanban.dispatch refused: the delegate capsule is off, and a worker runs as a delegate run")
	}
	t, err := b.GetTask(ctx, board, cardID)
	if err != nil {
		return "", err
	}
	workspace, err := resolveWorkspace(t.Workspace, core.RunWorkspace(ctx))
	if err != nil {
		return "", err
	}
	agentRun := strings.TrimSpace(agentName)
	if agentRun == "" {
		agentRun = strings.TrimSpace(t.Agent)
	}
	modelRun := model(modelCall, t.Model)
	if err := d.refuseUnreachableModel(modelRun); err != nil {
		return "", err
	}
	d.mu.Lock()
	if d.workers == nil {
		d.workers = make(map[string]*worker)
	}
	if _, running := d.workers[cardID]; running {
		d.mu.Unlock()
		return "", fmt.Errorf("kanban.dispatch refused: card %s already has a worker", cardID)
	}
	if len(d.workers) >= cfg.MaxWorkers {
		d.mu.Unlock()
		return "", fmt.Errorf("kanban.dispatch refused: %d workers are already running, the cap is %d", len(d.workers), cfg.MaxWorkers)
	}
	d.workers[cardID] = &worker{cardID: cardID, board: board, done: make(chan struct{})}
	d.mu.Unlock()

	path, err := ensureWorktree(ctx, workspace, cardID)
	if err != nil {
		d.mu.Lock()
		delete(d.workers, cardID)
		d.mu.Unlock()
		return "", err
	}
	runCtx, cancel := context.WithCancel(context.Background())
	run, err := starter.Start(runCtx, delegateStartArgs{
		Prompt:       firstMessage(t),
		Agent:        agentRun,
		Model:        modelRun,
		Dir:          path,
		SystemPrompt: []string{workerLine(cfg.MaxTurns)},
		Env:          []string{fmt.Sprintf("OMEGA_MAX_TURNS=%d", cfg.MaxTurns)},
		Session:      "kanban:" + cardID,
		TaskID:       cardID,
	})
	if err != nil {
		cancel()
		d.mu.Lock()
		delete(d.workers, cardID)
		d.mu.Unlock()
		// The card never left ready: nothing ran, so nothing was started.
		if _, cErr := b.AddComment(ctx, board, cardID, "worker", "worker could not start: "+err.Error()); cErr != nil {
			return "", fmt.Errorf("%v (comment: %v)", err, cErr)
		}
		return "", err
	}
	// The spawn holds: the worker's row is written under the lock before any goroutine
	// reads it, and only then does the card move.
	d.mu.Lock()
	w := d.workers[cardID]
	w.run = run
	w.cancel = cancel
	d.mu.Unlock()
	if _, err := b.UpdateTask(ctx, board, cardID, KanbanPatch{Status: StatusRunning}); err != nil {
		cancel()
		return "", fmt.Errorf("worker started but the card did not move to running: %w", err)
	}
	if _, err := b.AddComment(ctx, board, cardID, "worker", fmt.Sprintf("worker %s on %s, branch %s, worktree %s", workerStarted, modelRun, branchName(cardID), path)); err != nil {
		return "", err
	}
	go d.watch(ctx, b, w)
	return fmt.Sprintf("worker started on card %s in %s", cardID, path), nil
}

// watch waits for the worker's end, writes the beat while it runs, and lands the result.
func (d *dispatcher) watch(ctx context.Context, b KanbanProvider, w *worker) {
	defer close(w.done)
	go func() {
		tick := time.NewTicker(beatInterval)
		defer tick.Stop()
		for {
			select {
			case <-w.done:
				return
			case <-tick.C:
				d.beat(ctx, b, w)
			}
		}
	}()
	err := w.run.Wait()
	if w.cancel != nil {
		w.cancel()
	}
	d.mu.Lock()
	delete(d.workers, w.cardID)
	d.mu.Unlock()
	d.finish(ctx, b, w, err)
}

// beat writes one progress line, and marks a silent worker stalled. The line comes from
// the worker's own session record: its row count, and the time of its last row. A record
// whose last row is older than three beats means a silent worker.
func (d *dispatcher) beat(ctx context.Context, b KanbanProvider, w *worker) {
	rows, lastAt, err := sessionProgress(w.run.Session())
	if err != nil || rows == 0 {
		w.quiet++
	} else if time.Since(lastAt) > beatInterval*stalledAfter {
		w.quiet++
	} else {
		w.quiet = 0
	}
	line := fmt.Sprintf("%d rows, last row %s ago", rows, time.Since(lastAt).Round(time.Second))
	if rows == 0 {
		line = "no session record yet"
	}
	d.lastBeat(ctx, b, w, line, w.quiet)
}

// sessionProgress reads a session record's row count and its last row's time.
func sessionProgress(session string) (int, time.Time, error) {
	if session == "" {
		return 0, time.Time{}, nil
	}
	home := os.Getenv("OMEGA_HOME")
	if home == "" {
		return 0, time.Time{}, nil
	}
	f, err := os.Open(filepath.Join(home, "data", "sessions", session+".jsonl"))
	if err != nil {
		return 0, time.Time{}, err
	}
	defer f.Close()
	rows := 0
	var last time.Time
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		rows++
		var row struct {
			At string `json:"at"`
		}
		if json.Unmarshal(sc.Bytes(), &row) == nil && row.At != "" {
			if t, perr := time.Parse(time.RFC3339Nano, row.At); perr == nil {
				last = t
			}
		}
	}
	return rows, last, sc.Err()
}

// lastBeat writes the line, and marks the worker stalled after three silent beats.
func (d *dispatcher) lastBeat(ctx context.Context, b KanbanProvider, w *worker, line string, quiet int) {
	text := "worker " + workerRunning + ", " + line
	if quiet >= stalledAfter {
		text = "worker " + workerStalled + ": silent for " + fmt.Sprint(quiet) + " beats. Nothing happens until Endo gives the word."
	}
	if _, err := b.AddComment(ctx, w.board, w.cardID, "worker", text); err != nil {
		return
	}
	if quiet >= stalledAfter {
		_, _ = b.UpdateTask(ctx, w.board, w.cardID, KanbanPatch{Status: StatusBlocked})
	}
}

// finish lands the result: one comment, and the card in review.
func (d *dispatcher) finish(ctx context.Context, b KanbanProvider, w *worker, runErr error) {
	body := "worker " + workerDone + "."
	if runErr != nil {
		body = "worker " + workerStopped + ": " + runErr.Error()
	}
	report := strings.TrimSpace(w.run.Result())
	if report != "" {
		body += "\n\n" + report
	}
	if _, err := b.AddComment(ctx, w.board, w.cardID, "worker", body); err != nil {
		return
	}
	// The run's whole answer may already have landed the card in review; a stopped worker
	// leaves the card where it is.
	if runErr == nil {
		_, _ = b.UpdateTask(ctx, w.board, w.cardID, KanbanPatch{Status: StatusReview})
	}
}

// running is the count of workers in flight, for the cap's answer.
func (d *dispatcher) running() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.workers)
}
