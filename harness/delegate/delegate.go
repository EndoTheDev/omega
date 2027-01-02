// Package delegate provides the delegate.task and delegate.status tools.
package delegate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/datadir"
)

// finishedThings is the consumer-side face of the finished-things store.
type finishedThings interface {
	Emit(n core.Notice) (core.Notice, error)
}

// Delegate manages background subagent tasks.
type Delegate struct {
	mu          sync.Mutex
	tasks       map[string]*delegateTask
	taskCounter int64
	logger      agent.LoggerProvider
	// notifier is the finished-things consumers face, wired by the plugin at mount.
	// Nil-safe: no capsule, no notification.
	notifier finishedThings
	// store is the session-persistence seam, captured from the mount Context.
	store agent.StoreProvider
	// storeDBPath is the caller's store file, pinned onto the child env as OMEGA_DB_PATH.
	storeDBPath string
	// spawnable reports the recursion guard's mount verdict: false
	// inside a subagent child (OMEGA_SUBAGENT set) - delegate.task
	// never registers there, so depth stays at one level.
	spawnable bool
	// trusted reports whether the trust module is mounted, resolved per call. Nil = no live
	// source (tests): the spawn is never gated.
	trusted func() bool
	// home is the omega home the live-helper records live under. "" (a bare test
	// Delegate, or an unmounted capsule) keeps the state in the tasks map only.
	home string
	// ownerTag scopes this capsule's live records: the owner pid plus an instance
	// counter, so two omega processes on one home (or two Delegates in one process)
	// never write two helpers to the same record.
	ownerTag string
}

// helperOwnerSeq distinguishes delegate instances inside one process; the pid already
// separates processes.
var helperOwnerSeq int64

type delegateTask struct {
	id      string
	prompt  string
	session string // child --session id ("" when no store seam) - the stored, searchable surface
	cmd     *exec.Cmd
	pid     int
	started int64    // unix seconds the child started
	origin  string   // the surface that asked for the child, as the request named it
	logFile *os.File // a caller's log file, closed when the child ends
	// cancel ends the child and its process group (the spawn's context cancel).
	cancel context.CancelFunc
	out    strings.Builder // child stdout only: the final answer, never stderr noise
	errOut strings.Builder // child stderr, kept on the task for status depth
	mu     sync.Mutex
	done   bool
	result string // the report render (renderResult) a done task keeps for delegate.status
	// exited closes once the spawn's own Wait returned, and waitErr is what it returned.
	// The consumer face's Wait reads these and never calls cmd.Wait a second time.
	exited  chan struct{}
	waitErr error
}

// RunningTask is one helper in flight: the record omega ps lists and omega stop
// addresses by id. ID is unique on the home: the owner tag (owner pid and capsule
// instance) prefixes the delegate task id, so two omega processes that both name their
// first helper task-1 still list two rows. The child carries no log file of its own (its
// answer lives in the task), so nothing here names one.
type RunningTask struct {
	ID        string `json:"id"`
	OwnerPID  int    `json:"owner_pid"`
	PID       int    `json:"pid"`
	Session   string `json:"session,omitempty"`
	StartedAt int64  `json:"started_at"`
	// Origin names the surface that asked for the child. Empty when none was named.
	Origin string `json:"origin,omitempty"`
}

// helperStopWait bounds how long Stop waits for a helper that was just signalled to
// settle before it answers.
const helperStopWait = 5 * time.Second

// WithTrustOff hands back an engine whose trust check says off, as a host with the
// trust module switched off mounts it. It is for tests of the doors that must stay open
// with trust off, such as a cron fire.
func (d *Delegate) WithTrustOff() *Delegate {
	off := NewDelegate()
	off.store = d.store
	off.storeDBPath = d.storeDBPath
	off.trusted = func() bool { return false }
	return off
}

// NewDelegate creates a Delegate ready to mount.
func NewDelegate() *Delegate {
	return &Delegate{
		tasks:     make(map[string]*delegateTask),
		spawnable: os.Getenv("OMEGA_SUBAGENT") == "",
		ownerTag:  fmt.Sprintf("%d-%d", os.Getpid(), atomic.AddInt64(&helperOwnerSeq, 1)),
	}
}

// The result cap: the caller's context stays small however chatty the child ran. Head
// keeps the answer's shape, tail keeps the closing verdict, the marker names the cut so
// the turn never reads like a truncated sentence.
const (
	summaryCap  = 6000
	summaryHead = 3500
	summaryTail = 1500
)

const stderrTailCap = 2000

const (
	delegateTaskDesc   = "Spawn a subagent to work on a task in the background. The result re-enters as this call's tool result when the subagent finishes."
	delegateStatusDesc = "Check the status of running and completed subagent tasks."
)

// statusSummaryClip bounds the prompt digest a status row carries: the FULL prompt never
// re-enters on a poll - a prompt-sized line every poll is the payload bloat.
const statusSummaryClip = 120

func (d *Delegate) Tools() map[string]core.Tool {
	taskParams := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"prompt": map[string]any{
				"type":        "string",
				"description": "Self-contained task prompt for the subagent (required).",
			},
			"timeout": map[string]any{
				"type":        "integer",
				"description": "Max seconds to wait (default 300).",
			},
			"agent": map[string]any{
				"type":        "string",
				"description": "Registered agent profile to run the subtask as (action task): its config, skills, memory and logs. Defaulting law: empty = the default agent.",
			},
			"model": map[string]any{
				"type":        "string",
				"description": "Provider model for the child run (rides OMEGA_MODEL). Defaulting law: empty = inherit the session provider model (= the child's own config), never an error.",
			},
		},
		"required": []string{"prompt"},
	}
	return map[string]core.Tool{
		// A wakeless host (the CLI loop, a bare run) runs the tool loop-back instead: the
		// blocking wait the one-shot shape always had.
		"delegate.task": {
			Description: delegateTaskDesc,
			Yield:       true,
			Parameters:  taskParams,
			Run: func(ctx context.Context, args map[string]any) (string, error) {
				args["action"] = "task"
				return d.runDelegate(ctx, args)
			},
		},
		"delegate.status": {
			Description: delegateStatusDesc,
			Parameters: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
				"required":   []string{},
			},
			Run: func(ctx context.Context, args map[string]any) (string, error) {
				args["action"] = "status"
				return d.runDelegate(ctx, args)
			},
			ReadOnly: true,
		},
	}
}

func (d *Delegate) runDelegate(ctx context.Context, args map[string]any) (string, error) {
	action, _ := args["action"].(string)
	switch action {
	case "task":
		return d.runDelegateTask(ctx, args)
	case "status":
		return d.runDelegateStatus(ctx, args)
	default:
		return "", fmt.Errorf("action is required: one of task, status")
	}
}

// resolveAgent applies the defaulting law to delegate.task's agent field.
func resolveAgent(field string) string {
	name := strings.TrimSpace(field)
	if name == "" || name == agent.DefaultAgentName {
		return agent.DefaultAgentName
	}
	return name
}

// resolveModel applies the defaulting law's model half to delegate.task's model field:
// empty = the session provider model, never an error. The parent never re-guesses the
// model value the child would resolve; only an explicit field becomes an OMEGA_MODEL
// override.
func resolveModel(field string) string {
	return strings.TrimSpace(field)
}

// childEnv builds the child process deltas over os.Environ. The dbPath delta carries
// the CALLER's store into the child: the child runs AS the target agent, so its own
// config resolution would point the store at the agent's data dir and the `--session
// <id>` row the host just created would be invisible to it. Pinning the path makes the
// spawned run and a manual run in the caller's own store the same run.
func childEnv(agentName, model, dbPath string) []string {
	env := []string{"OMEGA_SUBAGENT=1"}
	if name := resolveAgent(agentName); name != agent.DefaultAgentName {
		env = append(env, "OMEGA_AGENT="+name)
	}
	if model := resolveModel(model); model != "" {
		env = append(env, "OMEGA_MODEL="+model)
	}
	if dbPath != "" {
		env = append(env, "OMEGA_DB_PATH="+dbPath)
	}
	return env
}

// childEnvForHome stamps a child that runs in a home of its own: no store path is pinned,
// because the child's home holds its own store, and a pinned path would point the child
// at a store it does not own.
func childEnvForHome(agentName, model string) []string {
	// No subagent mark: a child in its own home is the wake of an agent, which never carried
	// the mark and keeps its own rules. The caller writes its own home line.
	env := []string{}
	if name := resolveAgent(agentName); name != agent.DefaultAgentName {
		env = append(env, "OMEGA_AGENT="+name)
	}
	if model := resolveModel(model); model != "" {
		env = append(env, "OMEGA_MODEL="+model)
	}
	return env
}

// childEnvForHomeWithOrigin stamps a child in a home of its own with the origin the
// caller named, when it named one.
func childEnvForHomeWithOrigin(agentName, model, origin string) []string {
	env := childEnvForHome(agentName, model)
	if origin != "" {
		env = append(env, "OMEGA_RUN_ORIGIN="+origin)
	}
	return env
}

// runOrigins is the closed list of origins a consumer may hand a child. A word outside
// it is refused at the start, so a stray word never reaches the gate.
var runOrigins = map[string]bool{"cron": true, "kanban": true, "subagent": true, "agent": true}

// childEnv stamps the child's environment: the subagent mark, the agent, the model and
// the store path. The origin rides it when the consumer named one.
func childEnvWithOrigin(agentName, model, dbPath, origin string) []string {
	env := childEnv(agentName, model, dbPath)
	if origin != "" {
		env = append(env, "OMEGA_RUN_ORIGIN="+origin)
	}
	return env
}

// workerStamp builds the machine-fence env deltas for a delegate child.
func workerStamp(taskID, omegaBin string) []string {
	env := []string{"OMEGA_WORKER=1", "OMEGA_WORKER_CARD=" + taskID}
	if dir := fenceShimDir(omegaBin); dir != "" {
		env = append(env, "PATH="+dir+":"+os.Getenv("PATH"))
	}
	return env
}

// fenceShimDir returns the bin/shims dir next to the omega binary, or "" -
// an installed instance never fakes a fence.
func fenceShimDir(omegaBin string) string {
	if omegaBin == "" {
		return ""
	}
	dir := filepath.Join(filepath.Dir(omegaBin), "shims")
	fi, err := os.Stat(filepath.Join(dir, "git"))
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0o111 == 0 {
		return ""
	}
	return dir
}

// runDelegateTask spawns the child and waits it out. Under the yield engine the call
// runs on the dispatched executor's goroutine - the conversation is never parked: the
// turn (and run) end, the user messages enter the home freely, and this return value
// re-enters as the call's tool result.
func (d *Delegate) runDelegateTask(ctx context.Context, args map[string]any) (string, error) {
	if !d.spawnable {
		return "", fmt.Errorf("delegate: spawn refused - this process is itself a subagent (OMEGA_SUBAGENT), depth stays at one level")
	}
	// The trust precondition, named: with the module off no verdict card can be raised, so
	// the spawned worker could not ask a human anything - refuse the spawn, not the turn.
	if d.trusted != nil && !d.trusted() {
		return "", fmt.Errorf("delegate: the trust module is off: no verdict cards, no review flow - spawn refused")
	}
	prompt, _ := args["prompt"].(string)
	agentName, _ := args["agent"].(string)
	model, _ := args["model"].(string)
	timeoutSec := 300
	if t, ok := args["timeout"].(float64); ok && t > 0 {
		timeoutSec = int(t)
	}

	if name := resolveAgent(agentName); name != agent.DefaultAgentName {
		home := os.Getenv("OMEGA_HOME")
		if _, err := agent.LoadProfile(home, name); err != nil {
			return "", fmt.Errorf("delegate: unknown agent %q - register it first (%s)", name, agent.AgentDir(home, name))
		}
	}

	taskID := fmt.Sprintf("task-%d", atomic.AddInt64(&d.taskCounter, 1))
	omegaBin := d.findOmegaBinary()
	if omegaBin == "" {
		return "error: could not find omega binary (OMEGA_BIN not set)", fmt.Errorf("omega binary not found")
	}

	// The child session: the host pre-creates the session through the store seam - label
	// delegate:<task>, lineage = the calling session when the run context carries one -
	// and the child inherits it via run --session, which makes the child persist its
	// prompt, report and tool results into the store (the --session persist contract). Nil
	// store or a failed create degrades to the old shape: a plain run child, nothing
	// persisted. Bonus, never a hard dependency.
	childArgs := []string{"run"}
	session := ""
	if d.store != nil {
		if sid, err := agent.NewSessionID(); err == nil {
			label := "delegate:" + taskID
			// Fresh context is the rule: the child's lineage rides delegate_parent, never parent_id.
			var createErr error
			if ds, ok := d.store.(agent.DelegateSessionStore); ok {
				createErr = ds.CreateDelegateSession(ctx, sid, agent.SessionIDFromContext(ctx), label)
			} else {
				createErr = d.store.CreateSession(ctx, sid, "", label)
			}
			if createErr == nil {
				childArgs = append(childArgs, "--session", sid)
				session = sid
			} else if d.logger != nil {
				d.logger.Errorf("delegate: create child session for %s: %v - degrading to a non-persisted run", taskID, createErr)
			}
		}
	}
	childArgs = append(childArgs, prompt)

	taskCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSec)*time.Second)
	defer cancel()
	cmd := exec.CommandContext(taskCtx, omegaBin, childArgs...)
	cmd.Env = append(os.Environ(), childEnv(agentName, model, d.storeDBPath)...)
	cmd.Env = append(cmd.Env, workerStamp(taskID, omegaBin)...)
	agent.SetupProcessGroupKill(cmd)

	task := &delegateTask{id: taskID, prompt: prompt, session: session, cmd: cmd, cancel: cancel, started: time.Now().Unix()}
	cmd.Stdout = &task.out
	cmd.Stderr = &task.errOut

	d.mu.Lock()
	d.tasks[taskID] = task
	d.mu.Unlock()

	// Start + Wait, not Run: the live record needs the child's pid while it runs so
	// omega ps in another process lists it and omega stop can reach it.
	var runErr error
	if startErr := cmd.Start(); startErr != nil {
		runErr = startErr
	} else {
		task.mu.Lock()
		task.pid = cmd.Process.Pid
		task.mu.Unlock()
		d.writeLive(task)
		runErr = cmd.Wait()
		d.removeLive(taskID)
	}
	task.mu.Lock()
	task.done = true
	task.result = task.renderResult(runErr)
	task.mu.Unlock()

	// The finished-things record: verdict ok on a clean exit, failed on error. The
	// notification title is metadata only (the dispatch id); prompt and output never enter
	// it.
	if d.notifier != nil {
		verdict := "ok"
		if runErr != nil {
			verdict = "failed"
		}
		_, _ = d.notifier.Emit(core.Notice{
			Kind:     "chat",
			SourceID: taskID,
			Title:    "chat " + taskID + " finished",
			Verdict:  verdict,
		})
	}

	return task.result, nil
}

// renderResult renders the report-shaped tool result. The child's stdout stays out of
// the failure (it is the answer lane, never the diagnostic lane).
func (t *delegateTask) renderResult(runErr error) string {
	if runErr != nil {
		return fmt.Sprintf("error: delegate task %s failed: %v%s", t.id, runErr, stderrReport(t.errOut.String()))
	}
	out := strings.TrimSpace(t.out.String())
	if out == "" {
		// A clean exit with nothing printed is still a turn, but a
		// silent one - the shape never goes blank on the caller.
		return fmt.Sprintf("delegate %s: finished without output", t.id)
	}
	return clipSummary(out)
}

// stderrReport renders the child's stderr as the failure detail block. A cut never
// splits a UTF-8 sequence.
func stderrReport(stderr string) string {
	s := strings.TrimSpace(stderr)
	if s == "" {
		return ""
	}
	if len(s) > stderrTailCap {
		cut := len(s) - stderrTailCap
		for cut < len(s) && !utf8.RuneStart(s[cut]) {
			cut++
		}
		s = fmt.Sprintf("...[delegate: stderr cut to the last %d bytes]...\n", stderrTailCap) + s[cut:]
	}
	return "\nstderr:\n" + s
}

// clipSummary bounds an injected result at summaryCap runes, cutting the middle.
func clipSummary(s string) string {
	runes := []rune(s)
	if len(runes) <= summaryCap {
		return s
	}
	omitted := len(runes) - summaryHead - summaryTail
	return string(runes[:summaryHead]) +
		fmt.Sprintf("\n...[delegate: %d chars omitted]...\n", omitted) +
		string(runes[len(runes)-summaryTail:])
}

// runDelegateStatus renders the task listing. The FULL prompt never enters the payload;
// the digest identifies, the child session holds the prompt.
func (d *Delegate) runDelegateStatus(ctx context.Context, args map[string]any) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	type taskInfo struct {
		id      string
		prompt  string
		session string
		status  string
		answer  string
	}

	var infos []taskInfo
	running, done := 0, 0
	for _, t := range d.tasks {
		t.mu.Lock()
		status := "running"
		if t.done {
			status = "done"
			done++
		} else {
			running++
		}
		infos = append(infos, taskInfo{id: t.id, prompt: t.prompt, session: t.session, status: status, answer: t.result})
		t.mu.Unlock()
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "Running: %d, Done: %d\n", running, done)
	if len(infos) == 0 {
		sb.WriteString("No tasks.\n")
		return sb.String(), nil
	}
	for _, t := range infos {
		line := fmt.Sprintf("- %s [%s]", t.id, t.status)
		if t.session != "" {
			line += fmt.Sprintf(" (session %s)", t.session)
		}
		line += " " + taskSummary(t.prompt)
		sb.WriteString(line + "\n")
		if t.answer != "" {
			sb.WriteString("  answer: " + t.answer + "\n")
		}
	}
	return sb.String(), nil
}

// taskSummary renders the status row's prompt digest.
func taskSummary(prompt string) string {
	line := strings.Join(strings.Fields(strings.TrimSpace(prompt)), " ")
	runes := []rune(line)
	if len(runes) > statusSummaryClip {
		return string(runes[:statusSummaryClip]) + "..."
	}
	return line
}

// liveDir is the per-task live record directory: <home>/data/helpers. The record of one
// task is its own file, so two omega processes never rewrite each other's rows.
func (d *Delegate) liveDir() string {
	if d.home == "" {
		return ""
	}
	return datadir.DBPath(d.home, "helpers")
}

// liveID is the ps-facing id of one helper on this home: the capsule's owner tag (pid
// and instance counter) prefixes the delegate task id, so two omega processes, or two
// Delegates in one process, that both name their first helper task-1 still list and stop
// as two items.
func (d *Delegate) liveID(taskID string) string {
	return d.ownerTag + "-" + taskID
}

// livePath answers the live record file for one ps-facing helper id ("" when there is no
// home to write under, or the id is not a filename).
func (d *Delegate) livePath(id string) string {
	dir := d.liveDir()
	if dir == "" || id == "" || strings.ContainsAny(id, `/\`) {
		return ""
	}
	return filepath.Join(dir, id+".json")
}

// writeLive lands the running task's record so another omega process can list it and
// stop its pid. Best effort: a failed write costs cross-process visibility, never the task.
func (d *Delegate) writeLive(t *delegateTask) {
	scoped := d.liveID(t.id)
	path := d.livePath(scoped)
	if path == "" {
		return
	}
	t.mu.Lock()
	pid := t.pid
	t.mu.Unlock()
	data, err := json.MarshalIndent(RunningTask{ID: scoped, OwnerPID: os.Getpid(), PID: pid, Session: t.session, StartedAt: t.started, Origin: t.origin}, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "omega delegate: live record dir: %v\n", err)
		return
	}
	if err := agent.WriteFileAtomic(path, data, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "omega delegate: live record %s: %v\n", path, err)
	}
}

// removeLive drops one helper's live record; the task that wrote it owns the removal.
func (d *Delegate) removeLive(taskID string) {
	if path := d.livePath(d.liveID(taskID)); path != "" {
		_ = os.Remove(path)
	}
}

// Running answers the helpers in flight: this process's live tasks plus the records
// other omega processes wrote into the home. A record whose child pid is gone is stale
// (the owner died mid-wait) and is dropped.
func (d *Delegate) Running() []RunningTask {
	byID := map[string]RunningTask{}
	if dir := d.liveDir(); dir != "" {
		entries, err := os.ReadDir(dir)
		if err == nil {
			for _, e := range entries {
				if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
					continue
				}
				path := filepath.Join(dir, e.Name())
				data, rerr := os.ReadFile(path)
				var rec RunningTask
				if rerr != nil || json.Unmarshal(data, &rec) != nil || rec.ID == "" {
					continue
				}
				if !pidAlive(rec.PID) {
					_ = os.Remove(path)
					continue
				}
				byID[rec.ID] = rec
			}
		}
	}
	d.mu.Lock()
	myPID := os.Getpid()
	for id, t := range d.tasks {
		t.mu.Lock()
		done, pid := t.done, t.pid
		t.mu.Unlock()
		if done {
			continue
		}
		scoped := d.liveID(id)
		if _, ok := byID[scoped]; ok {
			continue
		}
		byID[scoped] = RunningTask{ID: scoped, OwnerPID: myPID, PID: pid, Session: t.session, StartedAt: t.started}
	}
	d.mu.Unlock()
	out := make([]RunningTask, 0, len(byID))
	for _, rec := range byID {
		out = append(out, rec)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Stop stops one running helper by its ps-facing id: a task this process owns is
// cancelled (its context kill ends the child and its process group), and a helper another
// omega process spawned is killed by the pid its live record names. The task's live
// record and the child go together.
func (d *Delegate) Stop(id string) error {
	d.mu.Lock()
	var owned *delegateTask
	for taskID, t := range d.tasks {
		if d.liveID(taskID) == id {
			owned = t
			break
		}
	}
	d.mu.Unlock()
	if owned != nil {
		owned.mu.Lock()
		done := owned.done
		owned.mu.Unlock()
		if done {
			return fmt.Errorf("helper %q already finished", id)
		}
		if owned.cancel != nil {
			owned.cancel()
		} else if owned.cmd != nil && owned.cmd.Process != nil {
			_ = owned.cmd.Process.Kill()
		}
		waitUntil(owned.isDone, helperStopWait)
		d.removeLive(owned.id)
		return nil
	}
	path := d.livePath(id)
	if path == "" {
		return fmt.Errorf("no running helper with id %q", id)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("no running helper with id %q", id)
	}
	var rec RunningTask
	if err := json.Unmarshal(data, &rec); err != nil || rec.ID != id || !pidAlive(rec.PID) {
		_ = os.Remove(path)
		return fmt.Errorf("no running helper with id %q", id)
	}
	proc, err := os.FindProcess(rec.PID)
	if err != nil {
		_ = os.Remove(path)
		return fmt.Errorf("no running helper with id %q (pid %d is gone)", id, rec.PID)
	}
	if kerr := proc.Kill(); kerr != nil && !errors.Is(kerr, os.ErrProcessDone) {
		return fmt.Errorf("stop helper %q (pid %d): %w", id, rec.PID, kerr)
	}
	// The kill is the stop: the record goes at once so the next omega ps never lists the
	// helper the stop was asked for. The owning process's own task end clears its side.
	_ = os.Remove(path)
	return nil
}

func (t *delegateTask) isDone() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.done
}

// waitUntil polls cond until it holds or the bound passes. The wait finds a hang; the
// caller decides the outcome either way.
func waitUntil(cond func() bool, bound time.Duration) bool {
	deadline := time.Now().Add(bound)
	for {
		if cond() {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// pidAlive reports whether pid names a live process. Unix answers with signal 0; on
// windows FindProcess's OpenProcess already proved the pid exists (a non-Kill signal is
// unsupported there, so its error carries no liveness).
func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	if err := p.Signal(syscall.Signal(0)); err != nil {
		return errors.Is(err, syscall.EPERM)
	}
	return true
}

func (d *Delegate) findOmegaBinary() string {
	if bin := os.Getenv("OMEGA_BIN"); bin != "" {
		if _, err := os.Stat(bin); err == nil {
			return bin
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	dir := filepath.Dir(exe)
	for _, name := range []string{"omega", "omega.exe"} {
		p := filepath.Join(filepath.Dir(dir), name)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// Start runs one child through the core worker contract: a consumer hands the shared
// request, and gets the run back through the shared face. The delegate owns the process.

// Start runs one child through the same spawn as delegate.task: the same env stamps, the
// same binary, the same record keeping. A consumer (kanban.dispatch) owns the card, the
// worktree and the beat; this is only the process.
func (d *Delegate) Start(ctx context.Context, start core.WorkerStart) (core.WorkerRun, error) {
	args := start

	if !d.spawnable {
		return nil, fmt.Errorf("delegate: spawn refused - this process is itself a subagent (OMEGA_SUBAGENT), depth stays at one level")
	}
	// The origin word is checked first, so a word outside the closed list names its
	// own reason, whatever the trust module says.
	if args.Origin != "" && !runOrigins[args.Origin] {
		return nil, fmt.Errorf("delegate: unknown run origin %q", args.Origin)
	}
	// With the trust module off there are no verdict cards, so a run that may ask a
	// person is not started. A run that names an origin never asks one, so it starts.
	if d.trusted != nil && !d.trusted() && args.Origin == "" {
		return nil, fmt.Errorf("delegate: the trust module is off: no verdict cards, no review flow - spawn refused")
	}
	name := resolveAgent(args.Agent)
	if name != agent.DefaultAgentName {
		home := os.Getenv("OMEGA_HOME")
		if _, err := agent.LoadProfile(home, name); err != nil {
			return nil, fmt.Errorf("delegate: unknown agent %q - register it first (%s)", name, agent.AgentDir(home, name))
		}
	}
	omegaBin := d.findOmegaBinary()
	if omegaBin == "" {
		return nil, fmt.Errorf("omega binary not found: set OMEGA_BIN")
	}
	taskID := args.TaskID
	if taskID == "" {
		taskID = fmt.Sprintf("task-%d", atomic.AddInt64(&d.taskCounter, 1))
	}
	childArgs := []string{"run"}
	session := ""
	if args.SessionID != "" {
		// A session the caller owns is passed as it is. The engine makes none, so the
		// child's run writes into the caller's own chat.
		childArgs = append(childArgs, "--session", args.SessionID)
		session = args.SessionID
	} else if d.store != nil {
		sid, err := agent.NewSessionID()
		if err == nil {
			label := "kanban:" + taskID
			if args.Session != "" {
				label = args.Session
			}
			var createErr error
			if ds, ok := d.store.(agent.DelegateSessionStore); ok {
				createErr = ds.CreateDelegateSession(ctx, sid, agent.SessionIDFromContext(ctx), label)
			} else {
				createErr = d.store.CreateSession(ctx, sid, "", label)
			}
			if createErr == nil {
				childArgs = append(childArgs, "--session", sid)
				session = sid
			} else if d.logger != nil {
				d.logger.Errorf("delegate: create child session for %s: %v - degrading to a non-persisted run", taskID, createErr)
			}
		}
	}
	for _, line := range args.SystemPrompt {
		childArgs = append(childArgs, "--append-system-prompt", line)
	}
	childArgs = append(childArgs, args.Prompt)
	// The cancel lives as long as the child runs, so it is released when the child exits
	// and not when Start returns. A deferred cancel here killed every child at the
	// instant it started.
	taskCtx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(taskCtx, omegaBin, childArgs...)
	cmd.Dir = args.Dir
	if args.Home != "" {
		// A child in its own home keeps that home's store. No store path is pinned,
		// since a pinned path would point it at a store it does not own.
		cmd.Env = append(os.Environ(), childEnvForHomeWithOrigin(args.Agent, args.Model, args.Origin)...)
	} else {
		cmd.Env = append(os.Environ(), childEnvWithOrigin(args.Agent, args.Model, d.storeDBPath, args.Origin)...)
	}
	if args.MaxTurns > 0 {
		cmd.Env = append(cmd.Env, fmt.Sprintf("OMEGA_MAX_TURNS=%d", args.MaxTurns))
	}
	if args.Home == "" && args.Origin != "cron" {
		// The worker stamp marks a subagent or a card worker. A child in its own home
		// carries neither, and a cron fire's child carries none: what a fire may do is
		// the agent's policy, not the way the run was started.
		cmd.Env = append(cmd.Env, workerStamp(taskID, omegaBin)...)
	}
	cmd.Env = append(cmd.Env, args.Env...)
	agent.SetupProcessGroupKill(cmd)

	task := &delegateTask{id: taskID, prompt: args.Prompt, session: session, cmd: cmd, cancel: cancel, started: time.Now().Unix(), exited: make(chan struct{}), origin: args.Origin}
	if args.LogFile != "" {
		// A caller's log file takes the child's output, appended.
		lf, lerr := os.OpenFile(args.LogFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if lerr != nil {
			cancel()
			return nil, fmt.Errorf("delegate: log file %s: %w", args.LogFile, lerr)
		}
		// The log takes the child's output, and so does the run's report, since a caller
		// may read both.
		task.logFile = lf
		cmd.Stdout = io.MultiWriter(lf, &task.out)
		cmd.Stderr = lf
	} else {
		cmd.Stdout = &task.out
		cmd.Stderr = &task.errOut
	}

	d.mu.Lock()
	if d.tasks == nil {
		d.tasks = make(map[string]*delegateTask)
	}
	d.tasks[taskID] = task
	d.mu.Unlock()

	if startErr := cmd.Start(); startErr != nil {
		task.mu.Lock()
		task.done = true
		task.result = task.renderResult(startErr)
		task.waitErr = startErr
		task.mu.Unlock()
		// A failed start never reaches the wait, so the log file is closed here.
		if task.logFile != nil {
			_ = task.logFile.Close()
		}
		cancel()
		d.removeLive(taskID)
		close(task.exited)
		return task, startErr
	}
	task.mu.Lock()
	task.pid = cmd.Process.Pid
	task.mu.Unlock()
	d.writeLive(task)
	go func() {
		runErr := cmd.Wait()
		if task.logFile != nil {
			_ = task.logFile.Close()
		}
		cancel()
		d.removeLive(taskID)
		task.mu.Lock()
		task.done = true
		task.result = task.renderResult(runErr)
		task.waitErr = runErr
		task.mu.Unlock()
		// The result is written before the channel closes: a consumer that wakes on
		// exited reads a finished report, never a half-written one.
		close(task.exited)
		if d.notifier != nil {
			verdict := "ok"
			if runErr != nil {
				verdict = "failed"
			}
			_, _ = d.notifier.Emit(core.Notice{
				Kind:     "chat",
				SourceID: taskID,
				Title:    "chat " + taskID + " finished",
				Verdict:  verdict,
			})
		}
	}()
	return task, nil
}

// Wait blocks until the child exits, and returns the run's error. It reads the exit the
// spawn's own goroutine recorded, and never calls the command's Wait a second time.
func (t *delegateTask) Wait() error {
	if t.exited == nil {
		return nil
	}
	<-t.exited
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.waitErr
}

// Result returns the report the finished run keeps.
func (t *delegateTask) Result() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.result
}

// Output returns the child's whole standard output, as it was written, with only the
// trailing whitespace cut.
func (t *delegateTask) Output() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(t.out.String())
}

// Session returns the child's stored session id.
func (t *delegateTask) Session() string {
	return t.session
}
