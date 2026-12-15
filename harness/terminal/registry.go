// The shell registry: every shell.run call starts its command DETACHED. Detachment is
// the design: the child is never tied to omega's lifetime. The log retention contract:
// the log SURVIVES the shell - post-mortem reads are the point of a log, so a finished
// log stays at its readable name (readable through shell.read), trimmed to at most
// log_max_bytes (the tail is kept - read serves the tail).
package terminal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/datadir"
)

const DefaultLogMaxBytes = 5 * 1024 * 1024

const DefaultKillGraceSeconds = 10

// termSettle is how long a refused group signal waits for this registry's own reaper to
// say whether the child is gone. Bounded: a real refusal costs this once, then errors.
const termSettle = 2 * time.Second

// retainExited is how long an exited entry (and its log generations) survive after the
// process finished: one week, then the daily sweep drops them - the registry GC, so
// shell.list must not accumulate every command the instance ever spawned.
const retainExited = 7 * 24 * time.Hour

// sweepEvery is how often the retention sweep runs while omega stays up. The sweep rides
// tool use (the registry's own calls) rather than a background goroutine, so mounting the
// capsule still starts no work.
const sweepEvery = 24 * time.Hour

// shellWakeLines is how many trailing log lines a finished background command's wake
// carries.
const shellWakeLines = 20

// MaxTailLines caps a single read regardless of the requested count -
// the context-cost law: the agent reads the tail, never the whole log.
const MaxTailLines = 2000

const DefaultTailLines = 100

const maxTailBytes = 128 * 1024

const idMaxLen = 64

type RegistryConfig struct {
	Home             string
	LogMaxBytes      int64
	KillGraceSeconds int
}

func (c RegistryConfig) WithDefaults() RegistryConfig {
	if c.Home == "" {
		c.Home = datadir.Home()
	}
	if c.LogMaxBytes <= 0 {
		c.LogMaxBytes = DefaultLogMaxBytes
	}
	if c.KillGraceSeconds <= 0 {
		c.KillGraceSeconds = DefaultKillGraceSeconds
	}
	return c
}

type Entry struct {
	ID         string `json:"id"`
	Command    string `json:"command"`
	PID        int    `json:"pid"`
	StartedAt  int64  `json:"started_at"`  // unix seconds
	FinishedAt int64  `json:"finished_at"` // unix seconds, 0 while running
	LogPath    string `json:"log_path"`
	Exited     bool   `json:"exited"`
	// SessionID is the chat that started the command. Runtime wake eligibility is not
	// serialized: an entry loaded from disk belongs to a previous omega and can never
	// wake.
	SessionID string `json:"session_id,omitempty"`
	// ExitCode is nil for an exited-unknown shell.
	ExitCode *int `json:"exit_code"`

	// done closes when this lifetime's reaper has recorded the exit. Never serialized: an
	// entry loaded from disk belongs to a previous omega, so nobody here can wait for it
	// (liveness is the pid recheck).
	done chan struct{}

	// The wake hand-off, runtime-only. waiting is true while the shell.run call that
	// spawned the entry is still blocked on it; Release clears it when the call returns.
	// A call that returns while the shell still runs leaves the wake armed for the reaper.
	// A loaded entry carries no wake function, so it never wakes.
	callID       string
	wake         func(sessionID string, res core.YieldResult)
	waiting      bool
	wakeConsumed bool
}

type reaper struct {
	done chan struct{}
	tree treeKiller
}

type Registry struct {
	cfg       RegistryConfig
	mu        sync.Mutex
	entries   map[string]*Entry
	reapers   map[int]*reaper
	loaded    bool
	lastSweep time.Time
	// now is the clock the daily sweep reads; nil = time.Now. A test seam only.
	now func() time.Time
}

func (r *Registry) clock() time.Time {
	if r.now != nil {
		return r.now()
	}
	return time.Now()
}

// NewRegistry builds a registry for cfg. The state file is read lazily on the first
// operation - Mount never touches the filesystem (the goroutine fence: mounting starts
// no background work; reapers and all writes belong to tool calls).
func NewRegistry(cfg RegistryConfig) *Registry {
	return &Registry{
		cfg:     cfg.WithDefaults(),
		entries: map[string]*Entry{},
		reapers: map[int]*reaper{},
	}
}

func (r *Registry) statePath() string {
	return datadir.DBPath(r.cfg.Home, "process.json")
}

func (r *Registry) logsDir() string {
	return filepath.Join(r.cfg.Home, "logs", "process")
}

// load reads the state file once. Callers hold mu.
func (r *Registry) load() {
	if r.loaded {
		return
	}
	r.loaded = true
	data, err := os.ReadFile(r.statePath())
	if err != nil {
		return // fresh home: nothing to load
	}
	var entries []Entry
	if err := json.Unmarshal(data, &entries); err != nil {
		// A corrupt registry must not brick the tools: start empty and
		// let the next save overwrite the bad file.
		fmt.Fprintf(os.Stderr, "omega shell: corrupt %s ignored: %v\n", r.statePath(), err)
		return
	}
	for i := range entries {
		if entries[i].ID == "" {
			continue
		}
		r.entries[entries[i].ID] = &entries[i]
	}
	r.sweepDueLocked()
}

// sweepDueLocked runs the retention sweep when a day has passed since the last one (or on
// the first call of this registry lifetime). Callers hold mu; every tool-facing operation
// calls it, so a long-lived omega drops aged logs without a background goroutine.
func (r *Registry) sweepDueLocked() {
	now := r.clock()
	if !r.lastSweep.IsZero() && now.Sub(r.lastSweep) < sweepEvery {
		return
	}
	r.lastSweep = now
	r.sweepLocked()
}

// sweepLocked drops exited entries older than the retention window, log generations.
// Callers hold mu; sweepDueLocked says when it is due.
func (r *Registry) sweepLocked() {
	cutoff := r.clock().Add(-retainExited).Unix()
	changed := false
	for name, e := range r.entries {
		if e.Exited && e.FinishedAt > 0 && e.FinishedAt < cutoff {
			delete(r.entries, name)
			_ = os.Remove(e.LogPath)
			_ = os.Remove(e.LogPath + ".1")
			changed = true
		}
	}
	if changed {
		r.saveNote()
	}
}

func (r *Registry) save() error {
	names := make([]string, 0, len(r.entries))
	for name := range r.entries {
		names = append(names, name)
	}
	sort.Strings(names)
	entries := make([]Entry, 0, len(names))
	for _, name := range names {
		entries = append(entries, *r.entries[name])
	}
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(r.statePath()), 0o755); err != nil {
		return err
	}
	return agent.WriteFileAtomic(r.statePath(), data, 0o644)
}

// saveNote is the best-effort save: a failed disk write is logged, never fatal.
func (r *Registry) saveNote() {
	if err := r.save(); err != nil {
		fmt.Fprintf(os.Stderr, "omega shell: save: %v\n", err)
	}
}

// reconcileLocked marks a not-yet-exited entry whose pid is gone as exited-unknown.
// This is the restart contract: a process that died while omega was down (or before the
// reaper was set) still reaches a terminal state. An entry owned by a live reaper is
// exempt: the pid dies moments before cmd.Wait returns, so reconciling there would
// overwrite the real exit code the reaper is about to write. Callers hold mu.
func (r *Registry) reconcileLocked(e *Entry) {
	if e.Exited || groupAlive(e.PID) {
		return
	}
	// Ownership is identity, not just the pid: an entry loaded from disk carries no done
	// channel, and a reaper belongs to exactly one entry lifetime.
	if w, ok := r.reapers[e.PID]; ok && e.done != nil && w.done == e.done {
		return
	}
	e.Exited = true
	e.ExitCode = nil
	e.FinishedAt = time.Now().Unix()
	r.saveNote()
}

// rotateExited renames a finished entry's live log to <name>.log.1 once the child is
// gone. A RUNNING process's file is never touched mid-flight - the fd would keep
// appending to the renamed inode and the tail read would go stale. The finished log now
// stays at <name>.log (the retention contract) and the size cap is enforced by
// capExited at exit.
func rotateExited(e *Entry) {
	info, err := os.Stat(e.LogPath)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return
	}
	log1 := e.LogPath + ".1"
	_ = os.Remove(log1)
	_ = os.Rename(e.LogPath, log1)
}

// capExited trims a finished entry's log to at most LogMaxBytes, keeping the TAIL.
// Best-effort: a failed trim leaves the full log on disk, never a half-written one.
func (r *Registry) capExited(e *Entry) {
	if err := trimLogTail(e.LogPath, r.cfg.LogMaxBytes); err != nil {
		fmt.Fprintf(os.Stderr, "omega shell: log trim %s: %v\n", e.LogPath, err)
	}
}

func trimLogTail(path string, keep int64) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() <= keep {
		return nil
	}
	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer src.Close() // double Close is harmless; the rename path closes first
	tmp, err := os.CreateTemp(filepath.Dir(path), ".cap-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	abort := func(cause error) error {
		tmp.Close()
		os.Remove(tmpName)
		return cause
	}
	buf := make([]byte, 64*1024)
	pos := info.Size() - keep
	for {
		n, rerr := src.ReadAt(buf, pos)
		if n > 0 {
			if _, werr := tmp.Write(buf[:n]); werr != nil {
				return abort(werr)
			}
			pos += int64(n)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return abort(rerr)
		}
	}
	src.Close()
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, path)
}

// shellSeq makes generated ids unique within one omega: a turn can dispatch several
// shell.run calls in the same millisecond (the loop runs the inline batch
// concurrently), and a colliding id would be refused as "already in use".
var shellSeq atomic.Uint64

// logSeq keeps two commands started in the same millisecond from sharing a log name.
var logSeq atomic.Uint64

// logName builds a readable log file name from the command and the start time. The entry
// id stays the addressing key (shell.list/read/kill); this name is for a person looking
// at the log directory. Shape: <date>_<time>.<ms>-<command-slug>-<seq>.log.
func logName(command string, at time.Time, seq uint64) string {
	return fmt.Sprintf("%s-%s-%d.log", at.Format("2006-01-02_15-04-05.000"), commandSlug(command), seq)
}

// commandSlug reduces a command to a short filename-safe fragment. Letters, digits, dots
// and underscores survive; every other run becomes one hyphen; the result is capped so a
// long command cannot blow the path length.
func commandSlug(command string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.TrimSpace(command) {
		keep := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '.' || r == '_'
		if keep {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
		if b.Len() >= 48 {
			break
		}
	}
	slug := strings.Trim(b.String(), "-_.")
	if slug == "" {
		return "command"
	}
	return slug
}

func shellID(id string) string {
	var clean strings.Builder
	for _, ch := range strings.TrimSpace(id) {
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') ||
			(ch >= '0' && ch <= '9') || ch == '.' || ch == '_' || ch == '-' {
			clean.WriteRune(ch)
		}
		if clean.Len() >= idMaxLen {
			break
		}
	}
	if clean.Len() == 0 {
		return fmt.Sprintf("sh-%d-%d", time.Now().UnixMilli(), shellSeq.Add(1))
	}
	if clean.Len() < len(id) {
		fmt.Fprintf(os.Stderr, "omega shell: sanitized id %q -> %q\n", id, clean.String())
	}
	return clean.String()
}

func (r *Registry) Spawn(ctx context.Context, command, id, dir string) (*Entry, error) {
	if strings.TrimSpace(command) == "" {
		return nil, fmt.Errorf("command must not be empty")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.load()
	r.sweepDueLocked()
	id = shellID(id)
	if e, ok := r.entries[id]; ok {
		r.reconcileLocked(e)
		if !e.Exited {
			return nil, fmt.Errorf("shell id %q is already in use by pid %d (still running); kill it or pick another id", id, e.PID)
		}
		rotateExited(e)
	}

	now := time.Now()
	logPath := filepath.Join(r.logsDir(), logName(command, now, logSeq.Add(1)))
	if err := os.MkdirAll(r.logsDir(), 0o755); err != nil {
		return nil, fmt.Errorf("create log dir: %w", err)
	}
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open shell log: %w", err)
	}

	cmd, err := detachedShellCommand(command)
	if err != nil {
		logFile.Close()
		return nil, err
	}
	tree := detachChild(cmd)
	cmd.Dir = core.RunWorkspace(ctx)
	if dir != "" {
		if !filepath.IsAbs(dir) {
			if root := core.RunWorkspace(ctx); root != "" {
				dir = filepath.Join(root, dir)
			} else if abs, aerr := filepath.Abs(dir); aerr == nil {
				dir = abs
			}
		}
		cmd.Dir = dir
	}
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		logFile.Close()
		tree.close()
		return nil, fmt.Errorf("spawn failed: %w", err)
	}
	tree.attach(cmd)
	logFile.Close() // the child holds its own copy of the fd

	e := &Entry{
		ID:        id,
		Command:   command,
		PID:       cmd.Process.Pid,
		StartedAt: now.Unix(),
		LogPath:   logPath,
		SessionID: agent.SessionIDFromContext(ctx),
		done:      make(chan struct{}),
		waiting:   true,
		callID:    core.ToolCallIDFromContext(ctx),
	}
	if e.SessionID != "" {
		e.wake = agent.YieldWakeFromContext(ctx)
	}
	watcher := &reaper{done: e.done, tree: tree}
	r.reapers[e.PID] = watcher
	r.entries[id] = e
	// The log contract: the file survives the shell (post-mortem reads), rotates only when
	// THIS id is re-used (above), and is trimmed to log_max_bytes once at exit - the cap
	// never binds mid-flight, and reads never exceed the tail cap regardless: a runaway
	// log cannot flood the context through shell.read.
	r.saveNote()
	go func() {
		waitErr := cmd.Wait()
		// Release the tree guard before the entry lands: the job
		// close (windows) kills the grandchildren the shell left
		// behind, so the log trim below never races a live handle.
		tree.close()
		var fire func()
		r.mu.Lock()
		live, ok := r.entries[id]
		if ok && live == e {
			code := exitCodeOf(waitErr)
			e.Exited = true
			e.ExitCode = &code
			e.FinishedAt = time.Now().Unix()
			r.capExited(e)
			r.saveNote()
			// A shell that outlived its call wakes the chat once, when it settles. A
			// shell whose call is still waiting delivers its result through the call
			// itself instead (one wake, never two).
			if !e.wakeConsumed && !e.waiting && e.wake != nil && e.SessionID != "" {
				e.wakeConsumed = true
				snap := *e
				wake := e.wake
				fire = func() { wake(snap.SessionID, shellEndWake(snap)) }
			}
		}
		delete(r.reapers, e.PID)
		if fire == nil {
			close(watcher.done)
			r.mu.Unlock()
			return
		}
		r.mu.Unlock()
		fire()
		close(watcher.done)
	}()
	return e, nil
}

// Release marks the shell.run call that spawned e as returned (or gone). If the entry is
// still running, the wake stays armed for the reaper; if it already exited, the call
// delivered the result itself and the reaper keeps quiet.
func (r *Registry) Release(e *Entry) {
	if e == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.entries[e.ID] != e {
		return
	}
	e.waiting = false
	if e.Exited {
		e.wakeConsumed = true
	}
}

// shellEndWake is the one message a finished background command wakes with: its last
// shellWakeLines log lines, its exit code and where the log lies.
func shellEndWake(e Entry) core.YieldResult {
	tail := readTailLines(e.LogPath, shellWakeLines)
	callID := e.callID
	if callID == "" {
		callID = e.ID
	}
	return core.YieldResult{
		ToolCallID: callID,
		ToolName:   "shell.run",
		Content:    shellEndText(e, tail),
		IsError:    e.ExitCode != nil && *e.ExitCode != 0,
		Timestamp:  core.NowISO(),
	}
}

// shellEndText is the wake wording shared by the reaper's wake and a background call's
// own settled result.
func shellEndText(e Entry, tail string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "shell %s ended: ", e.ID)
	switch {
	case e.ExitCode == nil:
		b.WriteString("exit code unknown (omega was down at its exit)")
	case *e.ExitCode == 0:
		b.WriteString("exit code 0 (succeeded)")
	case *e.ExitCode > 0:
		fmt.Fprintf(&b, "exit code %d (failed)", *e.ExitCode)
	default:
		b.WriteString("exit code unknown (killed by signal)")
	}
	fmt.Fprintf(&b, "\nlog: %s\n", e.LogPath)
	if tail == "" {
		b.WriteString("last 20 lines: (the log is empty)")
		return b.String()
	}
	b.WriteString("last 20 lines:\n")
	b.WriteString(tail)
	return b.String()
}

// readTailLines returns the last n lines of path, reading at most maxTailBytes from the
// end. A missing or unreadable log is empty output, never an error.
func readTailLines(path string, n int) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return ""
	}
	size := info.Size()
	start := size - maxTailBytes
	if start < 0 {
		start = 0
	}
	buf := make([]byte, size-start)
	if _, err := f.ReadAt(buf, start); err != nil && err != io.EOF {
		return ""
	}
	text := strings.TrimRight(strings.ReplaceAll(string(buf), "\r\n", "\n"), "\n")
	if start > 0 {
		if i := strings.IndexByte(text, '\n'); i >= 0 {
			text = text[i+1:]
		} else {
			return ""
		}
	}
	lines := strings.Split(text, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	out := strings.Join(lines, "\n")
	if len(out) > maxTailBytes {
		out = out[len(out)-maxTailBytes:]
	}
	return out
}

// Close is the test-visible shutdown fence: it kills every child this registry still
// owns and joins every reaper goroutine, so no reaper write can land after the caller
// releases the home - a t.TempDir teardown must never race a late save. Production
// never calls it: reapers are detached by design, and the per-handle Kill contract
// already covers shutdown needs. Bounded: a reaper that misses the cap is logged on
// stderr, never a hang.
func (r *Registry) Close() {
	r.mu.Lock()
	live := make([]*reaper, 0, len(r.reapers))
	for pid, watcher := range r.reapers {
		_ = watcher.tree.kill(pid)
		live = append(live, watcher)
	}
	r.mu.Unlock()
	deadline := time.After(10 * time.Second)
	for _, watcher := range live {
		select {
		case <-watcher.done:
		case <-deadline:
			fmt.Fprintf(os.Stderr, "omega shell: close: %d reaper(s) not joined within the cap\n", len(live))
			return
		}
	}
}

func (r *Registry) List() []Entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.load()
	r.sweepDueLocked()
	ids := make([]string, 0, len(r.entries))
	for id := range r.entries {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]Entry, 0, len(ids))
	for _, id := range ids {
		e := r.entries[id]
		r.reconcileLocked(e)
		out = append(out, *e)
	}
	return out
}

func (r *Registry) Find(id string) (Entry, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.load()
	r.sweepDueLocked()
	e, ok := r.entries[id]
	if !ok {
		return Entry{}, false
	}
	r.reconcileLocked(e)
	return *e, true
}

func (r *Registry) Read(id string, lines int) (string, int64, bool, error) {
	if lines <= 0 {
		lines = DefaultTailLines
	}
	if lines > MaxTailLines {
		lines = MaxTailLines
	}
	e, ok := r.Find(id)
	if !ok {
		return "", 0, false, fmt.Errorf("no shell with id %q (see shell.list)", id)
	}
	data, err := os.ReadFile(e.LogPath)
	if os.IsNotExist(err) && e.Exited {
		// Legacy state: a reaper-era registry rotated a finished log to <id>.log.1 at exit.
		data, err = os.ReadFile(e.LogPath + ".1")
	}
	if os.IsNotExist(err) {
		return fmt.Sprintf("no log yet for shell %q", id), 0, false, nil
	}
	if err != nil {
		return "", 0, false, fmt.Errorf("read log: %w", err)
	}
	text := strings.TrimRight(string(data), "\n")
	if text == "" {
		return "", int64(len(data)), false, nil
	}
	all := strings.Split(text, "\n")
	cut := 0
	if len(all) > lines {
		cut = len(all) - lines
		all = all[len(all)-lines:]
	}
	out := strings.Join(all, "\n")
	if len(out) > maxTailBytes {
		out = "..." + out[len(out)-maxTailBytes+3:]
		cut = 1
	}
	return out, int64(len(data)), cut > 0, nil
}

// Kill stops one shell by id: TERM first, KILL after the grace. A process spawned this
// lifetime is reaped by its watcher goroutine (real exit code); an orphan (spawned by a
// previous omega, or merely known to the state file) is confirmed dead by pid liveness
// and recorded as exited-unknown.
func (r *Registry) Kill(id string) (string, error) {
	r.mu.Lock()
	r.load()
	r.sweepDueLocked()
	e, ok := r.entries[id]
	if !ok {
		r.mu.Unlock()
		return "", fmt.Errorf("no shell with id %q (see shell.list)", id)
	}
	r.reconcileLocked(e)
	if e.Exited {
		r.mu.Unlock()
		return fmt.Sprintf("shell %q already exited (%s)", id, stateOf(e)), nil
	}
	pid := e.PID
	watcher, owned := r.reapers[pid]
	grace := time.Duration(r.cfg.KillGraceSeconds) * time.Second
	termErr := signalTerm(pid)
	if owned {
		termErr = watcher.tree.term(pid)
	}
	r.mu.Unlock()
	if termErr != nil && owned && signalRefused(termErr) {
		// A group signal the kernel refused is not proof the shell still runs: darwin
		// answers EPERM when nobody in the group can take it (a zombie leader, an empty
		// group), and a group already fully gone answers ESRCH - the exact window where
		// the reaper is about to record the real exit. The reaper is this registry's
		// authority on its own child, so a refusal waits for that verdict before it can
		// become a failure. An unowned entry has no such authority: there the raw signal
		// error is the honest answer.
		select {
		case <-watcher.done:
			termErr = nil
		case <-time.After(termSettle):
		}
	}
	if termErr != nil {
		if cur, ok := r.Find(id); ok && cur.Exited {
			return fmt.Sprintf("shell %q already exited before the TERM landed (%s)", id, stateOf(&cur)), nil
		}
		return "", fmt.Errorf("TERM pid %d: %w", pid, termErr)
	}
	if owned {
		select {
		case <-watcher.done: // the reaper records before it closes
		case <-time.After(grace):
			_ = watcher.tree.kill(pid)
			select {
			case <-watcher.done:
			case <-time.After(3 * time.Second):
			}
		}
	} else {
		if err := waitForDeath(pid, grace); err != nil {
			if killErr := signalKill(pid); killErr != nil {
				return "", fmt.Errorf("KILL pid %d: %w", pid, killErr)
			}
			if waitErr := waitForDeath(pid, 3*time.Second); waitErr != nil {
				return "", fmt.Errorf("pid %d survived TERM and KILL: %w", pid, waitErr)
			}
		}
	}
	if groupAlive(pid) {
		return "", fmt.Errorf("pid %d still alive after TERM and KILL", pid)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	current, ok := r.entries[id]
	if !ok || current != e {
		return fmt.Sprintf("%q (pid %d) killed; the id was replaced meanwhile", id, pid), nil
	}
	if !current.Exited {
		current.Exited = true
		current.ExitCode = nil
		current.FinishedAt = time.Now().Unix()
		r.saveNote()
	}
	return fmt.Sprintf("%q (pid %d) stopped (%s)", id, current.PID, stateOf(current)), nil
}

func stateOf(e *Entry) string {
	if !e.Exited {
		return "running"
	}
	switch {
	case e.ExitCode == nil:
		return "exited, code unknown (omega was down at its exit)"
	case *e.ExitCode == 0:
		return "exited code=0"
	case *e.ExitCode > 0:
		return fmt.Sprintf("exited code=%d", *e.ExitCode)
	default:
		return "exited (killed by signal)"
	}
}

func exitCodeOf(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return -1
}

func waitForDeath(pid int, budget time.Duration) error {
	deadline := time.Now().Add(budget)
	for {
		if !groupAlive(pid) {
			return nil
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("pid %d still alive after the grace period", pid)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
