package cron

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/datadir"
	"github.com/robfig/cron/v3"
	"gopkg.in/yaml.v3"
)

const catchUpWindow = 24 * time.Hour

const cronStateFileName = "cronstate.json"

// stateFileName is the job source watched for hot reload.
const stateFileName = "crons.yaml"

const runOriginScheduled = "cron"

// cronState is the on-disk shape of cronstate.json. Jobs keys the
// covered scheduled times (the catch-up contract); Last keys the most
// recent fire's outcome (the next-run row's sibling: status + when);
// Runs keys the bounded per-fire records the console opens.
type cronState struct {
	Jobs map[string]int64       `json:"jobs"` // name -> last covered scheduled time (unix)
	Last map[string]fireOutcome `json:"last,omitempty"`
	Runs map[string][]runRecord `json:"runs,omitempty"`
	// Sessions keys each same-session job's chat by the job's state key. The chat's
	// label names it for a reader; the id is the link a fire follows.
	Sessions map[string]string `json:"sessions,omitempty"`
}

type fireOutcome struct {
	At    int64  `json:"at"` // completion wall clock (unix)
	Ok    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

const statusNoteCap = 512

// Runner is the scheduler. Safe for concurrent use.
type Runner struct {
	home   string
	cfg    *Config // initial jobs, from Mount
	logger agent.LoggerProvider
	// memory is the consumer-side face of the memory capsule's store (part 3). Nil-safe:
	// no capsule, no delivery (the loop logs and continues).
	memory memoryStore
	// store is the handle wired at Start. It is the fallback for a Runner started without
	// a Context (tests); a started Runner reads the seam live through liveStore, because a
	// store toggle in settings closes this handle's replacement under it.
	store agent.StoreProvider
	// ctx is the seam source, captured at Start. The offer behind it swaps under the
	// Runner; the pointer to the Context never does.
	ctx *core.Context
	// notifier is the finished-things emitter face, resolved from the universal registry.
	// Nil-safe: no capsule, no emission.
	notifier finishedThings
	// skills is the consumer-side face of the skills capsule (part 3). Nil-safe: no
	// capsule, no pinning (a job with skills errors at fire, the scheduler keeps standing
	// - the same posture a bad agent name gets).
	skills skillReader
	// tickEmit is the event-spine wake-tick emitter, wired from deps.Ctx at Start. Nil =
	// the spine has no emitter (never started, or no Context): agent wakes go inert.
	tickEmit func(wakeTickPayload)

	// panels is the capsule's canvas surface, set by the plugin at
	// Mount (arc 6). Nil-safe: no canvas, no push - a reload still
	// works, frontends catch up on their next snapshot.
	panels *capsule

	// runTimeout is the host-pushed server.run_timeout, in nanoseconds. Atomic: the host
	// pushes at boot and on every settings save while fires read it on their own
	// goroutine.
	runTimeout atomic.Int64

	// heartbeatTimeout is the host-pushed server.cron_heartbeat_timeout, in nanoseconds:
	// the quiet window past which a live fire's row reads stale. Atomic for the same
	// reason as runTimeout.
	heartbeatTimeout atomic.Int64
	heartbeatEveryFn time.Duration // a test's own beat period; zero means the runner's rule

	mu        sync.Mutex
	saveMu    sync.Mutex             // serializes the state save's write-and-swap; never taken under mu
	running   map[string]bool        // per-job fire guard
	jobs      []Job                  // current job set
	sched     *cron.Cron             // active schedule; nil until started
	lastFire  map[string]int64       // state from cronstate.json + this run
	last      map[string]fireOutcome // state: the most recent fire's outcome
	runs      map[string][]runRecord // state: the bounded per-fire records, newest first
	sessions  map[string]string      // state: a same-session job's state key -> its chat's id
	runSeq    int64                  // monotonic mark for the run ids (mu-guarded)
	scheduled map[string]bool        // names currently scheduled (for logs/tests)
	stop      chan struct{}          // closed by Stop() to end Start

	// heartbeats (mu-guarded) is the per-fire progress tick, keyed like running: it
	// advances while a fire reports work and is cleared when the fire ends, so an idle row
	// never carries one. This is the liveness the row's stale mark reads - advisory,
	// nothing acts on it.
	heartbeats map[string]time.Time

	// cancels holds the live fire's cancel handle per state key: the run-now/stop routes
	// reach one fire by it, never by a job name main's yaml may not own.
	cancels map[string]context.CancelFunc
	stopped map[string]bool // set by the stop door for a fire it stopped

	// liveOwned records the live-record paths this runner wrote, so Live drops only its
	// own stale records and never another runner's record that shares the process.
	liveOwned map[string]bool

	// starterFn resolves the engine a fire hands its run to, at call time. Nil = no
	// engine mounted: a fire ends at once with a reason, since a fire runs only through
	// the engine.
	starterFn func() core.WorkerStarter

	// Test hooks. now isolates time-dependent logic.
	now          func() time.Time
	pollInterval time.Duration
}

// NewRunner creates the cron Runner for a parsed config and an omega home directory.
func NewRunner(cfg *Config, home string) *Runner {
	jobs := cfg.Jobs
	if jobs == nil {
		jobs = []Job{}
	}
	r := &Runner{
		home:         home,
		cfg:          cfg,
		jobs:         jobs,
		running:      map[string]bool{},
		heartbeats:   map[string]time.Time{},
		cancels:      map[string]context.CancelFunc{},
		liveOwned:    map[string]bool{},
		lastFire:     map[string]int64{},
		last:         map[string]fireOutcome{},
		runs:         map[string][]runRecord{},
		scheduled:    map[string]bool{},
		stop:         make(chan struct{}),
		now:          time.Now,
		pollInterval: 5 * time.Second,
	}
	return r
}

type runnerDeps struct {
	Ctx   *core.Context
	Store agent.StoreProvider
}

type memoryStore interface {
	Add(target, content string) (usage string, err error)
}

type finishedThings interface {
	Emit(n core.Notice) (core.Notice, error)
}

type skillReader interface {
	SkillRead(name string) (description, content string, err error)
}

// Start runs the scheduler until the context is cancelled or Stop is called.
func (r *Runner) Start(ctx context.Context, deps runnerDeps) error {
	if deps.Ctx != nil {
		r.memory, _ = deps.Ctx.Services().Resolve("memory").(memoryStore)
		if r.logger == nil && deps.Ctx.Services().Resolve("logger") != nil {
			if lg, ok := deps.Ctx.Services().Resolve("logger").(agent.LoggerProvider); ok {
				r.logger = lg
			}
		}
		// The wake-tick emitter rides the Context's event spine. Nil observer set = empty
		// spine, the wake goes inert by construction.
		r.tickEmit = func(p wakeTickPayload) {
			deps.Ctx.EmitTick("cron", "wake", p)
		}
	}
	if deps.Ctx != nil {
		// The engine, resolved per fire: a fire's child starts through it, as every
		// background run does.
		r.starterFn = func() core.WorkerStarter {
			st, _ := deps.Ctx.Services().Resolve("delegate").(core.WorkerStarter)
			return st
		}
	}
	r.store = deps.Store
	r.ctx = deps.Ctx
	if deps.Ctx != nil {
		r.notifier, _ = deps.Ctx.Services().Resolve("notifications").(finishedThings)
		// The pinned-skills face: resolved live at Start like every other registry consumer.
		// Wrong shape = nil (the shape panic lives behind the mount's own seam asserts; a
		// resolved -but-non-conforming offer degrades to "no skills face" and jobs with a
		// pinned list error at fire, loudly, in the log).
		r.skills, _ = deps.Ctx.Services().Resolve("skills").(skillReader)
	}

	r.loadCronState()
	// The state GC rule: sweep stale entries BEFORE catch-up reads them - a phantom
	// catch-up for a removed actor is exactly the drift the sweep exists to kill.
	r.sweepStaleState()
	r.catchUp(ctx, r.now())
	r.scheduleEnabled(ctx)
	if r.sched != nil {
		r.sched.Start()
	}

	var watcher sync.WaitGroup
	watcher.Add(1)
	go func() {
		defer watcher.Done()
		r.watchJobsFile(ctx)
	}()

	select {
	case <-ctx.Done():
	case <-r.stop:
	}
	r.stopScheduler()
	watcher.Wait()
	return nil
}

// liveStore resolves the store seam at each use, never the handle captured at Start: a
// store toggle in settings closes the old handle and offers a new one under the Runner,
// and the next fire must see it without a restart. A Runner started without a Context
// (tests) answers the wired handle. Nil-safe: the store module off means no transcript save.
func (r *Runner) liveStore() agent.StoreProvider {
	if r.ctx != nil {
		st, _ := r.ctx.Services().Resolve("store").(agent.StoreProvider)
		return st
	}
	return r.store
}

func (r *Runner) Stop() error {
	select {
	case <-r.stop:
	default:
		close(r.stop)
	}
	return nil
}

func (r *Runner) logf(format string, args ...any) {
	if r.logger != nil {
		r.logger.Printf("cron: "+format, args...)
	} else {
		fmt.Fprintf(os.Stderr, "cron: "+format+"\n", args...)
	}
}

func (r *Runner) errorf(format string, args ...any) {
	if r.logger != nil {
		r.logger.Errorf("cron: "+format, args...)
	} else {
		fmt.Fprintf(os.Stderr, "cron: "+format+"\n", args...)
	}
}

// tryAcquire performs the single-instance-per-job check-and-set.
func (r *Runner) tryAcquire(key string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.running[key] {
		return false
	}
	r.running[key] = true
	return true
}

func (r *Runner) release(key string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.running[key] = false
}

// setCancel records the live fire's cancel handle: the run-now/stop routes reach one
// fire by its state key, never by a job name main's yaml may not own.
func (r *Runner) setCancel(key string, cancel context.CancelFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cancels[key] = cancel
}

func (r *Runner) clearCancel(key string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.cancels, key)
}

// takeStopped reads and clears the stop mark the stop door left for this fire. A fire
// ended by a shutdown, or by the time cap, carries no mark.
func (r *Runner) clearStopped(key string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.stopped, key)
}

func (r *Runner) takeStopped(key string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.stopped[key] {
		return false
	}
	delete(r.stopped, key)
	return true
}

func (r *Runner) isRunning(key string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running[key]
}

// touchHeartbeat records one progress tick for a fire in flight. Every fire stage calls
// it - the start, each turn event, the deliver, the outcome - so a row that has stopped
// reporting is a fire that has stopped making progress, not a fire that ended (the end
// clears the mark).
func (r *Runner) touchHeartbeat(key string) {
	r.mu.Lock()
	if r.heartbeats == nil {
		r.heartbeats = map[string]time.Time{}
	}
	r.heartbeats[key] = r.now()
	r.mu.Unlock()
}

func (r *Runner) clearHeartbeat(key string) {
	r.mu.Lock()
	delete(r.heartbeats, key)
	r.mu.Unlock()
}

func (r *Runner) heartbeatOf(key string) (time.Time, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	at, ok := r.heartbeats[key]
	return at, ok
}

// heartbeatTimeoutDefault is the quiet window when the host pushed no
// server.cron_heartbeat_timeout: ten minutes of silence from a live fire is past every
// legitimate stall (a long tool call, a slow provider) and well inside the 30-minute
// turn cap, so a wedged fire flags before its cap would end it.
const heartbeatTimeoutDefault = 10 * time.Minute

// SetHeartbeatTimeout is the host's push for the quiet window. Zero or negative restores
// the default - the mark is advisory and must never disappear on a bad value.
func (r *Runner) SetHeartbeatTimeout(d time.Duration) {
	if d < 0 {
		d = 0
	}
	r.heartbeatTimeout.Store(int64(d))
}

// quietThreshold resolves the window the row's stale mark reads.
func (r *Runner) quietThreshold() time.Duration {
	if pushed := time.Duration(r.heartbeatTimeout.Load()); pushed > 0 {
		return pushed
	}
	return heartbeatTimeoutDefault
}

// fire runs one SCHEDULED job occurrence at time `when` (the scheduled time for catch-up
// fires). A fire arriving while the same job is still running is skipped - logged, never
// queued. Agent jobs never turn in-process: they are WAKES, one tick through the event
// spine (payload law: raw JSON); the agents capsule owns what the tick means.
func (r *Runner) fire(ctx context.Context, job Job, when time.Time) {
	if !job.IsEnabled() {
		return
	}
	if ctx.Err() != nil {
		return
	}
	key := job.StateKey()
	if !r.tryAcquire(key) {
		r.logf("job %s: skipped, previous fire still running", key)
		return
	}
	r.fireHeld(ctx, job, when, false)
}

// fireRun carries one fire's accounting: the start stamp, the turn's final message and
// the closing error, so the two records that end a fire (the row's last-status line and
// the console's run record) agree on one clock and land in one state write.
type fireRun struct {
	r        *Runner
	job      Job
	id       string
	stopped  bool
	started  time.Time
	finished time.Time
	manual   bool
	output   string
	err      error
}

// end closes the fire.
func (f *fireRun) end(err error) {
	f.err = err
	f.finished = f.r.now()
	f.r.finishFire(f)
}

// fireHeld runs one fire whose per-key guard the CALLER already holds; it always releases
// the guard and the cancel handle. A manual run passes manual=true, which bypasses the
// enabled flag (the operator asked for this one fire) and leaves the catch-up ledger
// alone - a hand-run is not a covered scheduled time.
func (r *Runner) fireHeld(ctx context.Context, job Job, when time.Time, manual bool) {
	key := job.StateKey()
	fireCtx, cancel := context.WithCancel(ctx)
	r.setCancel(key, cancel)
	r.touchHeartbeat(key)
	f := &fireRun{r: r, job: job, started: r.now(), manual: manual}
	r.writeLive(key, job)
	// The running row writes two maps the runner's lock guards, the run list and the
	// sequence, so the lock is taken here, as the finished record takes it.
	r.mu.Lock()
	r.recordRunningLocked(job, f)
	r.mu.Unlock()
	defer func() {
		r.removeLive(key)
		r.clearHeartbeat(key)
		r.clearCancel(key)
		r.clearStopped(key)
		cancel()
		r.release(key)
	}()

	if job.IsAgent() {
		wakeErr := r.fireAgentWake(job, job.Agent, key)
		if !manual {
			r.recordFire(job, when)
		}
		f.end(wakeErr)
		return
	}
	if job.DeliverTarget() == deliverContinuousAgent {
		// A main-home job naming deliver. The wake validation is FIRE-TIME by law: agent
		// homes are dynamic, so a bad or non-agent name is a clear logged error - the
		// scheduler keeps standing and the schedule survives (the acceptance law: bad agent
		// name never crashes the runner).
		name := job.ResolveAgent()
		prof, err := agent.LoadProfile(r.home, name)
		if err != nil {
			r.errorf("job %s: agent %q unknown: %v", key, name, err)
			if !manual {
				r.recordFire(job, when)
			}
			f.end(fmt.Errorf("agent %q unknown: %v", name, err))
			return
		}
		if !prof.Wake {
			r.errorf("job %s: agent %q has no canonical chat (main never wakes); deliver continuous-agent needs an agent home", key, name)
			if !manual {
				r.recordFire(job, when)
			}
			f.end(fmt.Errorf("agent %q has no canonical chat", name))
			return
		}
		wakeErr := r.fireAgentWake(job, name, key)
		if !manual {
			r.recordFire(job, when)
		}
		f.end(wakeErr)
		return
	}
	// In-process targets run under the default agent. A job naming a non-default agent
	// with an in-process deliver is a wrong-target reference, not a crash: clear error in
	// the job log, the run never starts under the wrong persona, the schedule survives.
	if name := job.ResolveAgent(); name != agent.DefaultAgentName {
		r.errorf("job %s: agent %q: deliver %q runs in-process as the default agent; use deliver: continuous-agent to fire agent %s", key, name, job.DeliverTarget(), name)
		if !manual {
			r.recordFire(job, when)
		}
		f.end(fmt.Errorf("deliver %q runs in-process as the default agent; agent %q needs deliver: continuous-agent", job.DeliverTarget(), name))
		return
	}

	sessionID := ""
	madeSession := true
	if job.SameSession {
		// A job that keeps one chat fires into the chat an earlier fire made. The job's
		// saved state holds that chat's id, so the link is the id itself and two jobs with
		// one name never share a chat. A missing or unreadable chat makes a new one, and
		// the job forgets the id, so a cleared chat never stops a fire.
		if st := r.liveStore(); st != nil {
			r.mu.Lock()
			kept := r.sessions[job.StateKey()]
			r.mu.Unlock()
			if kept != "" {
				if _, gerr := st.GetSession(fireCtx, kept); gerr == nil {
					sessionID = kept
					madeSession = false
				} else {
					r.mu.Lock()
					delete(r.sessions, job.StateKey())
					r.mu.Unlock()
				}
			}
		}
	}
	if sessionID == "" {
		id, err := agent.NewSessionID()
		if err != nil {
			r.errorf("job %s: session id: %v", job.Name, err)
			f.end(fmt.Errorf("session id: %v", err))
			return
		}
		sessionID = id
	}

	// The pinned skills resolve BEFORE the session exists (the bad-agent posture, now for
	// skills): a half-set table never opens a session, the error lands in the log and in
	// the last-status record, the scheduler keeps standing.
	promptText, pinErr := r.pinnedPrompt(job)
	if pinErr != nil {
		r.errorf("%v", pinErr)
		f.end(pinErr)
		return
	}

	if st := r.liveStore(); st != nil {
		// A reused chat exists already, so it is created only when this fire made its id.
		if madeSession {
			if err := st.CreateSession(fireCtx, sessionID, "", "cron:"+job.Name); err != nil {
				r.errorf("job %s: create session: %v", job.Name, err)
			} else if job.SameSession {
				r.mu.Lock()
				if r.sessions == nil {
					r.sessions = map[string]string{}
				}
				r.sessions[job.StateKey()] = sessionID
				r.mu.Unlock()
			}
		}
	}

	// Wall-clock cap on the child itself: without it, one hung tool call (shell sleep,
	// wedged provider) never returns, every later fire logs "skipped, previous fire
	// still running", and the job's delivery stops until a process restart.
	cappedCtx, turnCancel := context.WithTimeout(fireCtx, r.turnCap())
	defer turnCancel()
	// The fire's child runs through the engine, in a session the fire owns. The child
	// gets the capped context, so a hung child is cut off and the job fires again.
	cappedCtx = core.WithRunOrigin(cappedCtx, runOriginScheduled)
	// A runner with no engine, or one whose engine is off, refuses the fire here. The
	// seam itself is checked first, since a runner can be started with none.
	var starter core.WorkerStarter
	if r.starterFn != nil {
		starter = r.starterFn()
	}
	if starter == nil {
		r.errorf("job %s: no engine mounted, so no fire can start", job.Name)
		if !manual {
			r.recordFire(job, when)
		}
		f.end(fmt.Errorf("no engine mounted"))
		return
	}
	run, startErr := starter.Start(cappedCtx, core.WorkerStart{
		Prompt:    promptText,
		Model:     job.Model,
		SessionID: sessionID,
		Origin:    "cron",
		MaxTurns:  job.MaxTurns,
		TaskID:    "cron-" + key,
	})
	if startErr != nil {
		r.errorf("job %s: start failed: %v", job.Name, startErr)
		if !manual {
			r.recordFire(job, when)
		}
		f.end(startErr)
		return
	}
	// The engine hands back the child's answer when it ends, with no events, so the
	// heartbeat beats on its own while the child runs. Without it a long fire reads
	// stale, since the console paints a row orange past the quiet window.
	done := make(chan struct{})
	go func() {
		tick := time.NewTicker(r.heartbeatEvery())
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				r.touchHeartbeat(key)
			}
		}
	}()
	waitErr := run.Wait()
	close(done)
	final := run.Output()
	// The approval gate's refusal is a normal step: when the child's answer carries its
	// wording, the delivered report says that a person was needed.
	if strings.Contains(strings.ToLower(final), personNeededMarker) {
		final = personNeededReport(final)
	}
	f.output = final
	// The stop door leaves a mark for the fire it stopped, and only a stop leaves it: a
	// failed child, the time cap and a shutdown end a fire with no mark. So the mark says
	// whether this fire was stopped by a request, and a stopped child's kill error is not
	// a failure.
	if r.takeStopped(key) && waitErr != nil {
		f.stopped = true
		waitErr = nil
		r.logf("job %s: stopped after %s", job.Name, sinceStart(f.started, r.now()))
	} else if waitErr != nil {
		// The child's report says why it failed, where its whole output does not. The
		// exit line alone says only that it did, so the fire's error carries both.
		waitErr = fmt.Errorf("%s: %s", waitErr, run.Result())
		r.errorf("job %s: run failed after %s: %v", job.Name, sinceStart(f.started, r.now()), waitErr)
	} else {
		r.logf("job %s: fired, session %s, done in %s", job.Name, shortID(sessionID), sinceStart(f.started, r.now()))
	}
	// the child ended: the deliver is this fire's next stage, so its tick lands here
	r.touchHeartbeat(key)

	r.applyDeliver(fireCtx, job, final)
	if !manual {
		r.recordFire(job, when)
	}
	f.end(waitErr)
	r.emitFinished(job.Name, waitErr == nil)
}

const turnCapDefault = 30 * time.Minute

// heartbeatEvery is how often a fire beats its heartbeat while its child runs: a third
// of the quiet window, and never more often than once a minute. So a live fire stays
// fresh while the quiet window is three minutes or more, and a shorter window can read
// stale between two beats. A test may set its own period, since a minute is too long to
// wait for.
func (r *Runner) heartbeatEvery() time.Duration {
	if every := r.heartbeatEveryFn; every > 0 {
		return every
	}
	every := r.quietThreshold() / 3
	if every < time.Minute {
		every = time.Minute
	}
	return every
}

// serverRunTimeout is the ONE host knob a fire reads out of config.yaml.
type serverRunTimeout struct {
	Server struct {
		RunTimeout int `yaml:"run_timeout"`
	} `yaml:"server"`
}

// SetRunTimeout is the host's push for the fire's wall-clock cap. The host is the only
// component that knows which config file it booted on - an explicit `--config
// <elsewhere>` path, or the exe-dir home an install without OMEGA_HOME resolves - and a
// module cannot re-derive that (its own home candidates point at $HOME/.omega).
func (r *Runner) SetRunTimeout(d time.Duration) {
	if d < 0 {
		d = 0
	}
	r.runTimeout.Store(int64(d))
}

// turnCap resolves one fire's wall-clock cap. The file read below is the fallback, not
// the truth: it cannot see a `--config` path or an exe-dir home, which is why the host
// hands its resolution over through SetRunTimeout.
func (r *Runner) turnCap() time.Duration {
	if pushed := time.Duration(r.runTimeout.Load()); pushed > 0 {
		return pushed
	}
	if r.home == "" {
		return turnCapDefault // no home: nothing to read, never a relative-path hit
	}
	for _, path := range []string{
		filepath.Join(r.home, "config.yaml"),
		filepath.Join(r.home, "config", "config.yaml"),
	} {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var cfg serverRunTimeout
		if err := yaml.Unmarshal(data, &cfg); err != nil {
			// A malformed config.yaml already failed the host's own boot parse.
			return turnCapDefault
		}
		if cfg.Server.RunTimeout > 0 {
			return time.Duration(cfg.Server.RunTimeout) * time.Second
		}
		return turnCapDefault
	}
	return turnCapDefault
}

// emitFinished records one finished-things record for the fire. Metadata only - the job
// name goes in the title, never prompt or run content. Agent wakes never ride this:
// bans cross-home notification writes and unasked messaging - the wake report lands in
// the agent's own chat, the roster's unread flag is the human's signal.
func (r *Runner) emitFinished(jobName string, ok bool) {
	if r.notifier == nil {
		return
	}
	verdict := "ok"
	if !ok {
		verdict = "failed"
	}
	_, _ = r.notifier.Emit(core.Notice{
		Kind:     "cron",
		SourceID: jobName,
		Title:    "cron " + jobName + " finished",
		Verdict:  verdict,
	})
}

// wakeTickPayload is the raw-JSON shape of cron's wake ticks.
type wakeTickPayload struct {
	Agent  string `json:"agent"`
	Job    string `json:"job"`
	Prompt string `json:"prompt"`
	Model  string `json:"model,omitempty"`
}

// fireAgentWake is the agent-wake fire body. The error return feeds the fire's
// last-status record: nil tickEmit = the agents capsule is toggled off - the tick
// lands on an empty spine, the wake goes inert (the log names it), the schedule keeps
// its own cadence.
func (r *Runner) fireAgentWake(job Job, target string, key string) error {
	if r.tickEmit == nil {
		r.logf("wake %s: agents not mounted, wake inert", key)
		return fmt.Errorf("agents not mounted, wake inert")
	}
	r.tickEmit(wakeTickPayload{Agent: target, Job: job.Name, Prompt: job.Prompt, Model: job.Model})
	r.logf("wake %s: tick emitted", key)
	return nil
}

// pinnedPrompt builds the fire's user message. A pinned name the skills capsule cannot
// read (unknown, unmounted, unreadable) is an error the fire records - no run on a
// half-set table, the scheduler keeps standing (the bad-agent posture).
func (r *Runner) pinnedPrompt(job Job) (string, error) {
	if len(job.Skills) == 0 {
		return job.Prompt, nil
	}
	if r.skills == nil {
		return "", fmt.Errorf("job %s: skills pinned but the skills module is not mounted", job.Name)
	}
	var sb strings.Builder
	sb.WriteString("<pinned-skills>\n")
	for _, name := range job.Skills {
		_, content, err := r.skills.SkillRead(name)
		if err != nil {
			return "", fmt.Errorf("job %s: pinned skill %q: %w", job.Name, name, err)
		}
		sb.WriteString("<skill name=\"" + name + "\">\n")
		sb.WriteString(strings.TrimRight(content, "\n"))
		sb.WriteString("\n</skill>\n")
	}
	sb.WriteString("</pinned-skills>\n\n")
	return sb.String() + job.Prompt, nil
}

// personNeededMarker is the approval gate's refusal wording the report echoes.
const personNeededMarker = "a person was needed"

// personNeededReport adds the one line a scheduled job's delivered report owes when a
// command was refused because it needed a person: the agent's own report ends with it.
func personNeededReport(final string) string {
	const line = "A person was needed to approve a command; it was not executed."
	final = strings.TrimRight(final, "\n")
	if final == "" {
		return line
	}
	return final + "\n\n" + line
}

func (r *Runner) recordFire(job Job, when time.Time) {
	r.mu.Lock()
	r.lastFire[job.StateKey()] = when.Unix()
	r.mu.Unlock()
	if err := r.saveCronState(); err != nil {
		r.errorf("job %s: save state: %v", job.Name, err)
	}
}

// finishFire lands the fire's last-status record - ok, or error with the message - and
// its bounded run record in ONE state write. Every fire return path calls it, so the
// tab's status line never lies about the last run and the console always has a row to
// open for it.
func (r *Runner) finishFire(f *fireRun) {
	job := f.job
	r.mu.Lock()
	if r.last == nil {
		r.last = map[string]fireOutcome{}
	}
	r.last[job.StateKey()] = fireOutcome{
		At:    f.finished.Unix(),
		Ok:    f.err == nil,
		Error: truncateNote(f.err),
	}
	r.recordRunLocked(job, f)
	r.mu.Unlock()
	if serr := r.saveCronState(); serr != nil {
		r.errorf("job %s: save state: %v", job.Name, serr)
	}
}

func truncateNote(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if len(msg) > statusNoteCap {
		msg = msg[:statusNoteCap]
	}
	return msg
}

func (r *Runner) applyDeliver(ctx context.Context, job Job, final string) {
	if strings.TrimSpace(final) == "" {
		if job.DeliverTarget() != deliverNone {
			r.logf("job %s: no final message, deliver target %q skipped", job.Name, job.DeliverTarget())
		}
		return
	}
	switch job.DeliverTarget() {
	case deliverAppendToFile:
		if err := appendDeliverFile(r.home, job, r.now(), final); err != nil {
			r.errorf("job %s: file append: %v", job.Name, err)
		} else {
			r.logf("job %s: file updated", job.Name)
		}
	case deliverMemory:
		if r.memory == nil {
			r.errorf("job %s: deliver memory but no memory extension loaded", job.Name)
			return
		}
		if _, err := r.memory.Add("memory", final); err != nil {
			r.errorf("job %s: memory store: %v", job.Name, err)
		} else {
			r.logf("job %s: memory updated", job.Name)
		}
	default:
	}
}

func appendDeliverFile(home string, job Job, when time.Time, final string) error {
	name := job.File
	if name == "" {
		name = filepath.Join("journal", when.Format("2006-01-02")+".md")
	}
	path := filepath.Join(home, filepath.FromSlash(name))
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create dir %s: %w", dir, err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("open file: %w", err)
	}
	defer f.Close()
	_, err = fmt.Fprintf(f, "## %s - %s\n\n%s\n\n", job.Name, when.Format("2006-01-02 15:04"), final)
	return err
}

// catchUp fires missed jobs at startup. A job with no recorded last fire (new or never
// fired) gets no catch-up.
func (r *Runner) catchUp(ctx context.Context, now time.Time) {
	for _, job := range r.jobsSnapshot() {
		if !job.IsEnabled() {
			continue // a missed fire of a disabled job never fires
		}
		last, ok := r.lastFireOf(job.StateKey())
		if !ok {
			r.logf("job %s: no recorded last fire, no catch-up", job.Name)
			continue
		}
		sched, err := scheduleFor(job)
		if err != nil {
			continue // validated at load; unreachable on a fresh parse
		}
		prev := schedulePrev(sched, now)
		if prev.IsZero() || prev.Unix() <= last {
			continue // nothing missed
		}
		if now.Sub(prev) > catchUpWindow {
			r.logf("job %s: missed fire %s skipped (older than 24h)", job.Name, prev.Format(time.RFC3339))
			continue
		}
		r.logf("job %s: catch-up for missed fire %s", job.Name, prev.Format(time.RFC3339))
		r.fire(ctx, job, prev)
	}
}

func schedulePrev(sched cron.Schedule, now time.Time) time.Time {
	start := now.Add(-7 * 24 * time.Hour).Truncate(time.Minute)
	prev := time.Time{}
	t := start
	for i := 0; i < 7*24*60; i++ {
		next := sched.Next(t)
		if next.IsZero() || next.After(now) {
			break
		}
		prev = next
		t = next
	}
	return prev
}

func scheduleFor(job Job) (cron.Schedule, error) {
	if job.KindResolved() == kindInterval {
		return everySchedule{minutes: job.Minutes}, nil
	}
	return scheduleParser.Parse(job.Schedule)
}

// everySchedule fires on minute multiples of N aligned to the epoch. Next always
// returns a time STRICTLY after t (the robfig contract).
type everySchedule struct{ minutes int }

func (s everySchedule) Next(t time.Time) time.Time {
	dur := time.Duration(s.minutes) * time.Minute
	if t.Truncate(dur).Equal(t) {
		return t.Add(dur)
	}
	return t.Truncate(dur).Add(dur)
}

func (r *Runner) scheduleEnabled(ctx context.Context) {
	c := cron.New(cron.WithParser(scheduleParser))
	r.mu.Lock()
	r.scheduled = make(map[string]bool)
	for _, job := range r.jobs {
		if !job.IsEnabled() {
			continue
		}
		run := cron.FuncJob(func() { r.fire(ctx, job, time.Now()) })
		if job.KindResolved() == kindInterval {
			// Interval jobs are their own cron.Schedule: the live scheduler cannot tell.
			c.Schedule(everySchedule{minutes: job.Minutes}, run)
		} else {
			if _, err := c.AddJob(job.Schedule, run); err != nil {
				r.errorf("job %s: schedule: %v (validated at load, unexpected)", job.Name, err)
				continue
			}
		}
		r.scheduled[job.StateKey()] = true
	}
	r.sched = c
	r.mu.Unlock()
	c.Start()
}

func (r *Runner) stopScheduler() {
	r.mu.Lock()
	sched := r.sched
	r.sched = nil
	r.mu.Unlock()
	if sched != nil {
		sched.Stop()
	}
}

func (r *Runner) scheduledNames() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	names := make([]string, 0, len(r.scheduled))
	for name := range r.scheduled {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (r *Runner) jobsSnapshot() []Job {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Job(nil), r.jobs...)
}

// Jobs is the read-only inspector snapshot: every job in the current config with its
// enablement and next fire time in RFC3339 local time, sorted by name.
func (r *Runner) Jobs() []JobInfo {
	jobs := r.jobsSnapshot()
	now := r.now()
	out := make([]JobInfo, 0, len(jobs))
	for _, j := range jobs {
		row := JobInfo{
			Name:     j.Name,
			Kind:     j.KindResolved(),
			Schedule: j.Schedule,
			Minutes:  j.Minutes,
			Deliver:  j.DeliverTarget(),
			Agent:    j.Agent,
			// the ownership mark, never Agent alone.
			AgentOwned:  j.IsAgent(),
			Model:       j.Model,
			SameSession: j.SameSession,
			MaxTurns:    j.MaxTurns,
			File:        j.File,
			Prompt:      j.Prompt,
			Skills:      j.Skills,
			Enabled:     j.IsEnabled(),
			Running:     r.isRunning(j.StateKey()),
		}
		// the quiet mark: a live fire's latest progress tick, plus the window past which
		// it reads stale. The threshold rides every row (one global knob); the heartbeat
		// exists only while a fire is in flight.
		row.HeartbeatTimeout = int(r.quietThreshold() / time.Second)
		if hb, ok := r.heartbeatOf(j.StateKey()); ok {
			row.Heartbeat = hb.Local().Format(time.RFC3339)
		}
		if last, ok := r.outcomeOf(j.StateKey()); ok {
			row.Last = time.Unix(last.At, 0).Local().Format(time.RFC3339)
			if last.Ok {
				row.Status = "ok"
			} else {
				row.Status = "error"
				row.StatusNote = last.Error
			}
		}
		if row.Enabled {
			if sched, err := scheduleFor(j); err == nil {
				if next := sched.Next(now); !next.IsZero() {
					row.Next = next.Format(time.RFC3339)
				}
			}
		}
		out = append(out, row)
	}
	// one order for the list: name-ascending by code point, whatever the row's home. An
	// agent-owned row is marked on its own line; it is not a block, so it does not group
	// the list - the console and the CLI read the same sequence.
	sort.SliceStable(out, func(i, k int) bool { return out[i].Name < out[k].Name })
	return out
}

// sweepStaleState is the cronstate.json GC rule. The sweep is conservative by
// construction: a job that still declares itself keeps its state whatever its
// enablement ("never drop a job that still declares itself"), and it only ever runs
// against a job set that loaded clean (Start's config and applyReload's reload both
// arrive post-validation; a failed reload keeps the previous jobs and never reaches
// here). Runs at Start (before catch-up - a stale entry must not drive a phantom
// catch-up) and on every hot reload (the watcher's poll reaches this the moment an
// agent home disappears).
func (r *Runner) sweepStaleState() {
	r.mu.Lock()
	declared := make(map[string]bool, len(r.jobs))
	for _, j := range r.jobs {
		declared[j.StateKey()] = true
	}
	var droppedFire, droppedLast, droppedRuns, droppedSessions, droppedStopped []string
	for k := range r.lastFire {
		if !declared[k] {
			droppedFire = append(droppedFire, k)
		}
	}
	for k := range r.last {
		if !declared[k] {
			droppedLast = append(droppedLast, k)
		}
	}
	for k := range r.runs {
		if !declared[k] {
			droppedRuns = append(droppedRuns, k)
		}
	}
	for k := range r.sessions {
		if !declared[k] {
			droppedSessions = append(droppedSessions, k)
		}
	}
	for k := range r.stopped {
		if !declared[k] {
			droppedStopped = append(droppedStopped, k)
		}
	}
	if len(droppedFire) == 0 && len(droppedLast) == 0 && len(droppedRuns) == 0 && len(droppedSessions) == 0 && len(droppedStopped) == 0 {
		r.mu.Unlock()
		return
	}
	for _, k := range droppedFire {
		delete(r.lastFire, k)
	}
	for _, k := range droppedLast {
		delete(r.last, k)
	}
	for _, k := range droppedRuns {
		delete(r.runs, k)
	}
	for _, k := range droppedSessions {
		delete(r.sessions, k)
	}
	for _, k := range droppedStopped {
		delete(r.stopped, k)
	}
	r.mu.Unlock()
	for _, k := range droppedFire {
		r.logf("cronstate GC: dropped stale fire record %q (job not declared in any crons.yaml)", k)
	}
	for _, k := range droppedLast {
		r.logf("cronstate GC: dropped stale fire outcome %q (job not declared in any crons.yaml)", k)
	}
	for _, k := range droppedRuns {
		r.logf("cronstate GC: dropped stale run records %q (job not declared in any crons.yaml)", k)
	}
	for _, k := range droppedSessions {
		r.logf("cronstate GC: dropped stale chat id %q (job not declared in any crons.yaml)", k)
	}
	if err := r.saveCronState(); err != nil {
		r.errorf("cronstate GC: save state: %v", err)
	}
}

// loadCronState reads cronstate.json. A missing or corrupt file is a fresh state - no
// catch-up, regular schedule unaffected. The Last map is optional (older state files
// carry jobs only): absent outcomes read as the job never fired.
func (r *Runner) loadCronState() {
	r.mu.Lock()
	r.lastFire = map[string]int64{}
	r.last = map[string]fireOutcome{}
	r.runs = map[string][]runRecord{}
	r.sessions = map[string]string{}
	r.mu.Unlock()
	data, err := os.ReadFile(filepath.Join(r.home, cronStateFileName))
	if err != nil {
		return
	}
	var st cronState
	if err := json.Unmarshal(data, &st); err != nil {
		r.errorf("read %s: corrupt state ignored: %v", cronStateFileName, err)
		return
	}
	r.mu.Lock()
	r.lastFire = st.Jobs
	if r.lastFire == nil {
		r.lastFire = map[string]int64{}
	}
	r.last = st.Last
	if r.last == nil {
		r.last = map[string]fireOutcome{}
	}
	r.runs = st.Runs
	if r.runs == nil {
		r.runs = map[string][]runRecord{}
	}
	r.sessions = st.Sessions
	if r.sessions == nil {
		r.sessions = map[string]string{}
	}
	r.endRowsCutByACrashLocked()
	r.mu.Unlock()
}

// endRowsCutByACrashLocked ends every run row that was saved while its fire was
// still running. A row like that can only be read after a crash or a stop, since a
// live fire writes its own end, so each one is ended here as cut off, with the start
// it had and no answer. Without this a row would pulse in the panel for a fire that
// is gone. The caller holds r.mu.
func (r *Runner) endRowsCutByACrashLocked() {
	for key, list := range r.runs {
		changed := false
		for i := range list {
			if list[i].Status != "running" {
				continue
			}
			list[i].Status = "error"
			list[i].Finished = list[i].Started
			list[i].Error = "cut off before the fire ended"
			changed = true
		}
		if changed {
			r.runs[key] = list
			r.logf("cronstate: ended a run row left running by a crash, job %s", key)
		}
	}
}

// saveCronState atomically writes cronstate.json. saveMu is taken BEFORE the snapshot, so
// the snapshot and its write are one critical section: taken the other way round, two
// saves snapshot in one order and write in another, the older copy lands last, and the
// last-fire stamps a crash must see stay off disk. r.mu is released before any file I/O,
// so state readers never wait on the disk. Lock order is saveMu, then mu; no path takes
// them the other way. Each save writes its own temp file, so a save that fails removes
// only its own and can never disturb a runner-up's.
func (r *Runner) saveCronState() error {
	r.saveMu.Lock()
	defer r.saveMu.Unlock()
	r.mu.Lock()
	st := cronState{
		Jobs:     make(map[string]int64, len(r.lastFire)),
		Last:     make(map[string]fireOutcome, len(r.last)),
		Runs:     make(map[string][]runRecord, len(r.runs)),
		Sessions: make(map[string]string, len(r.sessions)),
	}
	for k, v := range r.lastFire {
		st.Jobs[k] = v
	}
	for k, v := range r.last {
		st.Last[k] = v
	}
	for k, v := range r.runs {
		st.Runs[k] = append([]runRecord(nil), v...)
	}
	for k, v := range r.sessions {
		st.Sessions[k] = v
	}
	r.mu.Unlock()
	saveSnapshotHook()
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(r.home, cronStateFileName)
	tmp, err := os.CreateTemp(r.home, cronStateFileName+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	// A failure below removes this save's own temp file and returns the original error: a
	// cleanup miss leaves an inert file, never another save's.
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := swapStateFile(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// swapStateFile is the save's rename step. swapFile is the production path; a test
// replaces it to fail one chosen save without waiting out the retry budget.
var swapStateFile = swapFile

// saveSnapshotHook is the save's test seam: it runs with saveMu held, immediately after
// the snapshot and before the write, so a test can hold one save between those two steps
// and prove a competing save cannot land older state last. Production leaves it inert.
var saveSnapshotHook = func() {}

const (
	swapRetryDelay  = 20 * time.Millisecond
	swapRetryBudget = 200 * time.Millisecond
)

// swapFile renames tmp over path, waiting out a reader that holds one of the two files.
// On Windows a rename needs DELETE access on both; a handle opened without share-delete
// (a status read, an editor, an indexer, a concurrent save's tmp writer) fails the swap
// while it stays open. Such a reader lets go within moments, so the swap retries inside a
// fixed budget; the last error returns when the budget runs out, so a file held for good
// fails as loudly as one held for a moment would have.
func swapFile(tmp, path string) error {
	deadline := time.Now().Add(swapRetryBudget)
	for {
		err := os.Rename(tmp, path)
		if err == nil || !fileHeld(err) || time.Now().Add(swapRetryDelay).After(deadline) {
			return err
		}
		time.Sleep(swapRetryDelay)
	}
}

// fileHeld reports whether a rename error means another handle still holds the file.
// Windows answers access denied for a held destination and a sharing violation for a
// held source. The violation's syscall constant is Windows-only, its number is not.
// Elsewhere no reader blocks a rename, so a permission error is final and the retry
// budget is spent on nothing.
func fileHeld(err error) bool {
	return errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.Errno(32))
}

func (r *Runner) lastFireOf(name string) (int64, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.lastFire[name]
	return v, ok
}

func (r *Runner) outcomeOf(key string) (fireOutcome, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	o, ok := r.last[key]
	return o, ok
}

func (r *Runner) cronFiles() map[string]string {
	paths := map[string]string{}
	if p := homeFile(r.home); p != "" {
		paths[p] = "main"
	}
	for _, prof := range agent.LoadProfiles(r.home) {
		if !prof.Wake {
			continue
		}
		paths[filepath.Join(prof.Dir, "config", stateFileName)] = prof.Name
	}
	return paths
}

func (r *Runner) watchJobsFile(ctx context.Context) {
	last := map[string]time.Time{}
	snapshot := func() map[string]time.Time {
		now := map[string]time.Time{}
		for path := range r.cronFiles() {
			if fi, err := os.Stat(path); err == nil {
				now[path] = fi.ModTime()
			}
		}
		return now
	}
	last = snapshot()
	r.applyStopRequests()
	ticker := time.NewTicker(r.pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-r.stop:
			return
		case <-ticker.C:
		}
		r.applyStopRequests()
		nowSig := snapshot()
		if sameMtimes(last, nowSig) {
			continue
		}
		last = nowSig
		cfg, err := loadAllConfigsForReload(r.home)
		if err != nil {
			r.errorf("crons reload failed (keeping previous jobs): %v", err)
			continue
		}
		r.applyReload(ctx, cfg)
	}
}

func sameMtimes(a, b map[string]time.Time) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || !v.Equal(w) {
			return false
		}
	}
	return true
}

func (r *Runner) applyReload(ctx context.Context, cfg *Config) {
	old := r.jobsSnapshot()
	r.mu.Lock()
	r.jobs = cfg.Jobs
	if r.jobs == nil {
		r.jobs = []Job{}
	}
	r.mu.Unlock()

	oldSet := make(map[string]Job, len(old))
	for _, j := range old {
		oldSet[j.StateKey()] = j
	}
	newJobs := cfg.Jobs
	newSet := make(map[string]Job, len(newJobs))
	for _, j := range newJobs {
		newSet[j.StateKey()] = j
	}
	for _, j := range newJobs {
		prev, existed := oldSet[j.StateKey()]
		switch {
		case !existed:
			r.logf("reload: job added: %s (%s)", j.StateKey(), j.Schedule)
		case !prev.IsEnabled() && j.IsEnabled():
			r.logf("reload: job enabled: %s", j.StateKey())
		case prev.IsEnabled() && !j.IsEnabled():
			r.logf("reload: job disabled: %s", j.StateKey())
		}
	}
	for _, j := range old {
		if _, ok := newSet[j.StateKey()]; !ok {
			r.logf("reload: job removed: %s", j.StateKey())
		}
	}

	// The state GC rule: a reload means the declared set changed. The watcher's 5s poll
	// makes an agent-home removal reach this path live (the journey recipe that rm -rf's
	// the home never writes cronstate.json - the runner owns the file, the runner reaps
	// it).
	r.sweepStaleState()

	r.stopScheduler()
	r.scheduleEnabled(ctx)
	// The panel refresh rides the same reload. Nil-safe; a failed push never fails the
	// reload - the job set is already rescheduled, the snapshot is the catch-up.
	r.panels.push()
}

func sinceStart(start, end time.Time) string {
	return end.Sub(start).Round(100 * time.Millisecond).String()
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// LiveFire is one cron fire in flight as omega ps lists it. A fire writes no log file of
// its own - its turn persists into the session store - so nothing here names a log.
type LiveFire struct {
	Key       string `json:"key"`
	Job       string `json:"job"`
	StartedAt int64  `json:"started_at"` // unix seconds, wall clock
	OwnerPID  int    `json:"owner_pid"`  // the omega process running the fire
}

// stopFireWait bounds how long StopFire waits for the owning omega to apply a queued
// stop request (its runner polls every few seconds).
const stopFireWait = 10 * time.Second

// liveDir is the live-fire record directory: <home>/data/cron-live. One file per fire,
// so two omega processes never rewrite each other's rows.
func (r *Runner) liveDir() string {
	if r.home == "" {
		return ""
	}
	return datadir.DBPath(r.home, "cron-live")
}

// stopRequestDir is where `omega stop` in another process queues the stop of a live fire:
// the owning runner applies it on its next poll tick.
func (r *Runner) stopRequestDir() string {
	if r.home == "" {
		return ""
	}
	return datadir.DBPath(r.home, "cron-stop")
}

// keyToken is the filename component of a job key: an agent job's StateKey carries "/",
// so the key is hashed rather than used raw.
func keyToken(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:6])
}

func (r *Runner) livePath(key string, pid int) string {
	dir := r.liveDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, fmt.Sprintf("%d-%s.json", pid, keyToken(key)))
}

// writeLive lands the fire's live record so another omega process can list it and ask
// the owner to stop it. Best effort: a failed write costs cross-process visibility,
// never the fire.
func (r *Runner) writeLive(key string, job Job) {
	path := r.livePath(key, os.Getpid())
	if path == "" {
		return
	}
	data, err := json.MarshalIndent(LiveFire{Key: key, Job: job.Name, StartedAt: time.Now().Unix(), OwnerPID: os.Getpid()}, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		r.errorf("job %s: live record dir: %v", key, err)
		return
	}
	if err := agent.WriteFileAtomic(path, data, 0o644); err != nil {
		r.errorf("job %s: live record: %v", key, err)
		return
	}
	r.markLiveOwned(path)
}

const (
	liveRemoveRetryWait  = 2 * time.Second
	liveRemoveRetryPause = 20 * time.Millisecond
)

func (r *Runner) markLiveOwned(path string) {
	r.mu.Lock()
	if r.liveOwned == nil {
		r.liveOwned = map[string]bool{}
	}
	r.liveOwned[path] = true
	r.mu.Unlock()
}

func (r *Runner) clearLiveOwned(path string) {
	r.mu.Lock()
	delete(r.liveOwned, path)
	r.mu.Unlock()
}

func (r *Runner) ownsLive(path string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.liveOwned[path]
}

// removeLive drops this process's live record for one fire; the fire that wrote it owns
// the removal. A concurrent reader can hold the file open across os.Remove on Windows,
// so the removal retries for a short bound before it is logged as failed.
func (r *Runner) removeLive(key string) {
	path := r.livePath(key, os.Getpid())
	if path == "" {
		return
	}
	deadline := time.Now().Add(liveRemoveRetryWait)
	for {
		err := os.Remove(path)
		if err == nil || errors.Is(err, fs.ErrNotExist) {
			r.clearLiveOwned(path)
			return
		}
		if !time.Now().Before(deadline) {
			r.errorf("job %s: live record %s: %v", key, path, err)
			return
		}
		time.Sleep(liveRemoveRetryPause)
	}
}

// Live answers every cron fire in flight on this home: this process's fires and those of
// any other live omega. A record whose owning pid is gone is dropped - the fire was a
// goroutine in that process and died with it.
func (r *Runner) Live() []LiveFire {
	dir := r.liveDir()
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := make([]LiveFire, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		data, rerr := os.ReadFile(path)
		var rec LiveFire
		if rerr != nil || json.Unmarshal(data, &rec) != nil || rec.Key == "" {
			continue
		}
		if !pidAlive(rec.OwnerPID) {
			_ = os.Remove(path)
			continue
		}
		if rec.OwnerPID == os.Getpid() && r.ownsLive(path) && !r.isRunning(rec.Key) {
			if err := os.Remove(path); err == nil || errors.Is(err, fs.ErrNotExist) {
				r.clearLiveOwned(path)
			}
			continue
		}
		out = append(out, rec)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// fireOwner answers the pid of the process running the fire for key.
func (r *Runner) fireOwner(key string) (int, bool) {
	for _, f := range r.Live() {
		if f.Key == key {
			return f.OwnerPID, true
		}
	}
	return 0, false
}

// fireListed reports whether any omega process still lists a live fire for key.
func (r *Runner) fireListed(key string) bool {
	_, ok := r.fireOwner(key)
	return ok
}

// StopFire stops the fire in flight for key: cancels it here when this process owns it,
// otherwise queues a stop request the owning omega's runner applies on its next poll
// tick and waits for the fire to leave the live list.
func (r *Runner) StopFire(key string) error {
	if r.cancelByKey(key) == nil {
		return nil
	}
	owner, listed := r.fireOwner(key)
	if !listed || owner == os.Getpid() {
		return ErrJobNotRunning
	}
	if err := r.writeStopRequest(key, owner); err != nil {
		return fmt.Errorf("cron job %q runs in omega pid %d: %w", key, owner, err)
	}
	if waitBound(func() bool { return !r.fireListed(key) }, stopFireWait) {
		return nil
	}
	return fmt.Errorf("cron job %q runs in omega pid %d: the stop request is queued there, the fire is still running after %s",
		key, owner, stopFireWait)
}

// writeStopRequest queues one stop for the owning runner. The owner pid rides the record
// so a request the owner never drains cannot cancel a later fire of the same job in
// another omega. Two stops of one key can collide on the rename, and the owner can be
// draining the file while a stop replaces it; a record already on disk is the same stop,
// and a transient collision is retried.
func (r *Runner) writeStopRequest(key string, ownerPID int) error {
	dir := r.stopRequestDir()
	if dir == "" {
		return fmt.Errorf("this home has no stop-request directory")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(struct {
		Key      string `json:"key"`
		OwnerPID int    `json:"owner_pid"`
	}{Key: key, OwnerPID: ownerPID})
	if err != nil {
		return err
	}
	path := filepath.Join(dir, keyToken(key)+".json")
	var werr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			time.Sleep(10 * time.Millisecond)
		}
		if werr = agent.WriteFileAtomic(path, data, 0o644); werr == nil {
			return nil
		}
		if existing, rerr := os.ReadFile(path); rerr == nil && string(existing) == string(data) {
			return nil
		}
	}
	return werr
}

// applyStopRequests drains the queued stops addressed to this process: one request
// cancels the local fire in flight for its key, and the request is removed. A request
// for another live omega is left for its owner; one whose owner is gone is stale and
// dropped. The watcher calls this every poll tick.
func (r *Runner) applyStopRequests() {
	dir := r.stopRequestDir()
	if dir == "" {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	myPID := os.Getpid()
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			continue
		}
		var req struct {
			Key      string `json:"key"`
			OwnerPID int    `json:"owner_pid"`
		}
		if json.Unmarshal(data, &req) != nil || req.Key == "" {
			_ = os.Remove(path)
			continue
		}
		if req.OwnerPID != 0 && req.OwnerPID != myPID {
			if pidAlive(req.OwnerPID) {
				continue
			}
			_ = os.Remove(path)
			continue
		}
		_ = r.cancelByKey(req.Key)
		_ = os.Remove(path)
	}
}

// waitBound polls cond until it holds or the bound passes.
func waitBound(cond func() bool, bound time.Duration) bool {
	deadline := time.Now().Add(bound)
	for {
		if cond() {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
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
