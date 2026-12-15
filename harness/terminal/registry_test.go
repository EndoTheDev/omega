package terminal

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
)

// skipOnWindows: the TERM/KILL escalation and group-kill semantics are POSIX contracts.
func skipOnWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("SIGTERM/SIGKILL escalation is a unix contract")
	}
}

// testRegistry builds a registry over a fresh temp home with a fast kill grace.
// Close is registered AFTER t.TempDir's cleanup, so LIFO runs the fence first: every
// reaper is joined and no child survives before the TempDir's RemoveAll - the CI fence
// for the cleanup race.
func testRegistry(t *testing.T) *Registry {
	t.Helper()
	r := NewRegistry(RegistryConfig{Home: t.TempDir(), KillGraceSeconds: 1, LogMaxBytes: DefaultLogMaxBytes})
	t.Cleanup(r.Close)
	return r
}

// ownedReapers counts the registry's live reaper goroutines.
func ownedReapers(r *Registry) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.reapers)
}

// waitFor polls condition until it holds or fails the test.
func waitFor(t *testing.T, deadline time.Duration, what string, cond func() bool) {
	t.Helper()
	end := time.Now().Add(deadline)
	for time.Now().Before(end) {
		if cond() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// stateEntry is a read helper: Find + require found.
func stateEntry(t *testing.T, r *Registry, name string) Entry {
	t.Helper()
	e, ok := r.Find(name)
	if !ok {
		t.Fatalf("registry lost %q", name)
	}
	return e
}

// TestSpawnReadKill is the happy path.
func TestSpawnReadKill(t *testing.T) {
	skipOnWindows(t)
	r := testRegistry(t)
	e, err := r.Spawn(context.Background(), "echo out-line; sleep 120", "worker", "")
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}
	if e.ID != "worker" || e.Exited {
		t.Fatalf("spawn entry: %+v", e)
	}
	waitFor(t, testWaitTimeout, "log line", func() bool {
		tail, _, _, err := r.Read("worker", 100)
		return err == nil && strings.Contains(tail, "out-line")
	})
	if e := stateEntry(t, r, "worker"); e.Exited || e.PID <= 0 || e.LogPath == "" {
		t.Fatalf("live entry shape: %+v", e)
	}
	got, err := r.Kill("worker")
	if err != nil {
		t.Fatalf("kill: %v", err)
	}
	if !strings.Contains(got, "stopped") {
		t.Fatalf("kill reply: %s", got)
	}
	if e := stateEntry(t, r, "worker"); !e.Exited || e.FinishedAt == 0 {
		t.Fatalf("post-kill entry: %+v", e)
	}
	again, err := r.Kill("worker")
	if err != nil || !strings.Contains(again, "already exited") {
		t.Fatalf("second kill: %s err=%v", again, err)
	}
}

// TestExitCodeRecorded proves a normal exit carries its real code, including zero.
func TestExitCodeRecorded(t *testing.T) {
	skipOnWindows(t)
	r := testRegistry(t)
	if _, err := r.Spawn(context.Background(), "sleep 0.3; exit 7", "boom", ""); err != nil {
		t.Fatalf("spawn: %v", err)
	}
	waitFor(t, testWaitTimeout, "boom to exit", func() bool {
		e, ok := r.Find("boom")
		return ok && e.Exited
	})
	e := stateEntry(t, r, "boom")
	if !strings.Contains(stateOf(&e), "code=7") {
		t.Fatalf("exit state missing code 7: %s", stateOf(&e))
	}
	if e.ExitCode == nil || *e.ExitCode != 7 || e.FinishedAt == 0 {
		t.Fatalf("exit record incomplete: %+v", e)
	}
	if _, err := r.Spawn(context.Background(), "sleep 0.2; exit 0", "quiet", ""); err != nil {
		t.Fatalf("spawn: %v", err)
	}
	waitFor(t, testWaitTimeout, "quiet to exit", func() bool {
		e, ok := r.Find("quiet")
		return ok && e.Exited
	})
	if e := stateEntry(t, r, "quiet"); e.ExitCode == nil || *e.ExitCode != 0 {
		t.Fatalf("zero exit stored as non-zero: %+v", e)
	}
}

// TestFindLeavesReaperOwnedExit is the deterministic pin for the reconcile race: a
// child's pid dies before cmd.Wait returns, so a Find landing in that gap must leave the
// entry to the reaper that owns its exit, never record exited-unknown over the real code.
func TestFindLeavesReaperOwnedExit(t *testing.T) {
	skipOnWindows(t)
	r := NewRegistry(RegistryConfig{Home: t.TempDir(), KillGraceSeconds: 1, LogMaxBytes: DefaultLogMaxBytes})
	// A pid no kernel hands out, so the liveness check must see it as gone.
	const deadPID = 1 << 30
	e := &Entry{
		ID: "owned", Command: "exit 7", PID: deadPID, StartedAt: time.Now().Unix(),
		LogPath: filepath.Join(r.logsDir(), "owned.log"), done: make(chan struct{}),
	}
	r.mu.Lock()
	r.entries[e.ID] = e
	r.reapers[e.PID] = &reaper{done: e.done} // live watcher: the exit is still in flight
	r.mu.Unlock()

	got, ok := r.Find("owned")
	if !ok {
		t.Fatal("registry lost the owned entry")
	}
	if got.Exited || got.ExitCode != nil || got.FinishedAt != 0 {
		t.Fatalf("Find reconciled a reaper-owned entry: %+v", got)
	}
	// The reaper's verdict is the one that lands.
	code := 7
	r.mu.Lock()
	e.Exited, e.ExitCode, e.FinishedAt = true, &code, time.Now().Unix()
	close(e.done)
	delete(r.reapers, e.PID)
	r.mu.Unlock()
	if e := stateEntry(t, r, "owned"); !strings.Contains(stateOf(&e), "code=7") {
		t.Fatalf("reaper verdict lost: %s", stateOf(&e))
	}
}

// TestKillWaitsForReaperOnGoneGroup is the deterministic pin for the second signal-refusal
// shape: the group is fully gone (ESRCH), not merely refusing (EPERM), and a Kill landing
// in that window must wait for its own reaper's verdict instead of answering the raw
// kernel error. The seeded pid is a group no kernel hands out, so the term really answers
// "no such process" without a process to arrange; the reaper stays live until the test
// records the verdict, so an unfixed Kill (which never waits) answers at once.
func TestKillWaitsForReaperOnGoneGroup(t *testing.T) {
	skipOnWindows(t) // the refusal shapes are the POSIX group-signal contract
	r := NewRegistry(RegistryConfig{Home: t.TempDir(), KillGraceSeconds: 1, LogMaxBytes: DefaultLogMaxBytes})
	const gonePID = 1 << 30
	e := &Entry{
		ID: "gone", Command: "sleep 30 & wait", PID: gonePID, StartedAt: time.Now().Unix(),
		LogPath: filepath.Join(r.logsDir(), "gone.log"), done: make(chan struct{}),
	}
	r.mu.Lock()
	r.entries[e.ID] = e
	r.reapers[e.PID] = &reaper{done: e.done}
	r.mu.Unlock()

	replied := make(chan struct{})
	var reply string
	var killErr error
	go func() {
		reply, killErr = r.Kill("gone")
		close(replied)
	}()

	// The reaper owns this pid and has not recorded yet, so Kill has no honest answer
	// to give and must wait. A Kill that surfaces the kernel error does it here, at once.
	select {
	case <-replied:
		t.Fatalf("Kill answered while its own reaper was live: %q err=%v", reply, killErr)
	case <-time.After(100 * time.Millisecond):
	}

	// The verdict the reaper would record.
	code := 0
	r.mu.Lock()
	e.Exited, e.ExitCode, e.FinishedAt = true, &code, time.Now().Unix()
	close(e.done)
	delete(r.reapers, e.PID)
	r.mu.Unlock()

	<-replied
	if killErr != nil {
		t.Fatalf("Kill surfaced the kernel error instead of the reaper's verdict: %v", killErr)
	}
	if !strings.Contains(reply, "stopped") && !strings.Contains(reply, "already exited") {
		t.Fatalf("Kill reply: %q", reply)
	}
}

// TestKillRefusalAnswersUnchangedForUnowned is the other side of the rule: an entry no
// reaper owns keeps the raw signal answer - there is no verdict coming to wait for. pid 1
// is alive on every host and refused before any signal is sent (not one child's group),
// so the error is the honest one with nothing to arrange.
func TestKillRefusalAnswersUnchangedForUnowned(t *testing.T) {
	skipOnWindows(t)
	r := NewRegistry(RegistryConfig{Home: t.TempDir(), KillGraceSeconds: 1, LogMaxBytes: DefaultLogMaxBytes})
	e := &Entry{
		ID: "orphan", Command: "init", PID: 1, StartedAt: time.Now().Unix(),
		LogPath: filepath.Join(r.logsDir(), "orphan.log"), done: make(chan struct{}),
	}
	r.mu.Lock()
	r.entries[e.ID] = e
	r.mu.Unlock()

	start := time.Now()
	reply, err := r.Kill("orphan")
	if err == nil || !strings.Contains(err.Error(), "TERM pid 1") {
		t.Fatalf("an unowned entry must answer the raw signal error, got %q err=%v", reply, err)
	}
	if elapsed := time.Since(start); elapsed >= termSettle {
		t.Fatalf("an unowned entry waited for a verdict nobody owns: %v", elapsed)
	}
}

// TestKillEscalation proves the TERM-then-KILL contract.
func TestKillEscalation(t *testing.T) {
	skipOnWindows(t)
	r := testRegistry(t) // 1 s grace
	if _, err := r.Spawn(context.Background(), `trap "" TERM; sleep 300`, "stubborn", ""); err != nil {
		t.Fatalf("spawn: %v", err)
	}
	waitFor(t, testWaitTimeout, "stubborn to be live", func() bool {
		_, _, _, err := r.Read("stubborn", 5)
		return err == nil
	})
	got, err := r.Kill("stubborn")
	if err != nil {
		t.Fatalf("kill: %v", err)
	}
	if !strings.Contains(got, "killed") && !strings.Contains(got, "stopped") {
		t.Fatalf("kill reply: %s", got)
	}
	if e := stateEntry(t, r, "stubborn"); !e.Exited {
		t.Fatalf("stubborn survived: %+v", e)
	}
}

// TestReadTailCaps proves read returns the tail only: the line cap and the hard byte.
func TestReadTailCaps(t *testing.T) {
	skipOnWindows(t)
	r := testRegistry(t)
	if _, err := r.Spawn(context.Background(),
		`i=1; while [ $i -le 120 ]; do echo "line-$i"; i=$((i+1)); done; sleep 120`, "writer", ""); err != nil {
		t.Fatalf("spawn: %v", err)
	}
	waitFor(t, testWaitTimeout, "log completion", func() bool {
		tail, _, _, err := r.Read("writer", 5)
		return err == nil && strings.Contains(tail, "line-120")
	})
	tail, size, cut, err := r.Read("writer", 10)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	got := strings.Split(tail, "\n")
	if len(got) != 10 || got[0] != "line-111" || got[9] != "line-120" {
		t.Fatalf("tail 10: len=%d first=%q last=%q", len(got), got[0], got[len(got)-1])
	}
	if !cut || size == 0 {
		t.Fatalf("truncation not recorded: cut=%v size=%d", cut, size)
	}
	if _, _, _, err := r.Read("writer", 999999); err != nil {
		t.Fatalf("clamped read: %v", err)
	}
	if _, _, _, err := r.Read("missing", 5); err == nil {
		t.Fatal("read of unknown name must error")
	}
}

// TestSpawnNameRules proves the handle contract.
func TestSpawnNameRules(t *testing.T) {
	skipOnWindows(t)
	r := testRegistry(t)
	if _, err := r.Spawn(context.Background(), "sleep 300", "  b@d name$$  ", ""); err != nil {
		t.Fatalf("spawn: %v", err)
	}
	e := stateEntry(t, r, "bdname") // spaces dropped, junk chars dropped
	if e.ID != "bdname" {
		t.Fatalf("sanitized handle: %+v", e)
	}
	if _, err := r.Spawn(context.Background(), "", "empty", ""); err == nil {
		t.Fatal("empty command must be refused")
	}
	if _, err := r.Spawn(context.Background(), "sleep 300", "worker", ""); err != nil {
		t.Fatalf("spawn: %v", err)
	}
	if _, err := r.Spawn(context.Background(), "echo x", "worker", ""); err == nil {
		t.Fatal("reusing a RUNNING name must be refused")
	}
	generated, err := r.Spawn(context.Background(), "sleep 0.5; echo done", "", "")
	if err != nil || generated.ID == "" {
		t.Fatalf("generated name: %+v err=%v", generated, err)
	}
}

// TestReplaceExitedRotatesLog proves a reused name gets a fresh log and one.
func TestReplaceExitedRotatesLog(t *testing.T) {
	skipOnWindows(t)
	r := testRegistry(t)
	if _, err := r.Spawn(context.Background(), "echo gen-one", "rot", ""); err != nil {
		t.Fatalf("spawn: %v", err)
	}
	waitFor(t, testWaitTimeout, "rot to exit", func() bool {
		e, ok := r.Find("rot")
		return ok && e.Exited
	})
	oldLog := stateEntry(t, r, "rot").LogPath
	if _, err := r.Spawn(context.Background(), "echo gen-two; sleep 0.3", "rot", ""); err != nil {
		t.Fatalf("re-spawn: %v", err)
	}
	gen1, err := os.ReadFile(oldLog + ".1")
	if err != nil || !strings.Contains(string(gen1), "gen-one") {
		t.Fatalf("rotated log: %v content=%q", err, string(gen1))
	}
	waitFor(t, testWaitTimeout, "gen-two in the live log", func() bool {
		tail, _, _, err := r.Read("rot", 100)
		return err == nil && strings.Contains(tail, "gen-two")
	})
}

// TestRestartPidRecheck proves the restart contract.
func TestRestartPidRecheck(t *testing.T) {
	skipOnWindows(t)
	home := t.TempDir()
	r1 := NewRegistry(RegistryConfig{Home: home, KillGraceSeconds: 1, LogMaxBytes: DefaultLogMaxBytes})
	t.Cleanup(r1.Close) // joins the sleep 300 reaper before the TempDir teardown
	if _, err := r1.Spawn(context.Background(), "sleep 300", "longop", ""); err != nil {
		t.Fatalf("spawn: %v", err)
	}
	r2 := NewRegistry(RegistryConfig{Home: home, KillGraceSeconds: 1, LogMaxBytes: DefaultLogMaxBytes})
	list := r2.List()
	found, ok := findByName(list, "longop")
	if !ok || found.Exited {
		t.Fatalf("restart lost the live process: %+v", list)
	}
	got, err := r2.Kill("longop")
	if err != nil {
		t.Fatalf("kill from the rebooted registry: %v", err)
	}
	if !strings.Contains(got, "stopped") {
		t.Fatalf("orphan kill reply: %s", got)
	}
	probe := NewRegistry(RegistryConfig{Home: home, KillGraceSeconds: 1, LogMaxBytes: DefaultLogMaxBytes})
	t.Cleanup(probe.Close) // the fast-exit spawn's reaper must not outlive the TempDir
	if _, err := probe.Spawn(context.Background(), "exit 0", "dead-pid-source", ""); err != nil {
		t.Fatalf("spawn: %v", err)
	}
	waitFor(t, testWaitTimeout, "the reaper to record the exit", func() bool {
		e, _ := probe.Find("dead-pid-source")
		return e.Exited
	})
	ghost := stateEntry(t, probe, "dead-pid-source")
	ghost.ID = "ghost"
	ghost.Command = "echo ghost"
	ghost.Exited = false
	ghost.ExitCode = nil
	ghost.FinishedAt = 0
	seedState(t, filepath.Join(home, "data", "process.json"), []Entry{ghost})
	r3 := NewRegistry(RegistryConfig{Home: home, KillGraceSeconds: 1, LogMaxBytes: DefaultLogMaxBytes})
	for _, e := range r3.List() {
		if e.ID == "ghost" && (!e.Exited || e.ExitCode != nil || e.FinishedAt == 0) {
			t.Fatalf("a gone pid must reconcile to exited-unknown: %+v", e)
		}
	}
}

// TestCloseJoinsReapers is the CI fence. Run with -count=10; the race is runner timing,
// the fence makes it impossible.
func TestCloseJoinsReapers(t *testing.T) {
	skipOnWindows(t)
	r := testRegistry(t)
	if _, err := r.Spawn(context.Background(), "exit 0", "fast", ""); err != nil {
		t.Fatalf("spawn: %v", err)
	}
	r.Close() // the fence the TempDir cleanup would otherwise race
	// Terminal state, whichever way it landed. Either way the reaper recorded before Close
	// returned - the invariant TempDir cleanup relies.
	e := stateEntry(t, r, "fast")
	if !e.Exited || e.ExitCode == nil || (*e.ExitCode != 0 && *e.ExitCode != -1) {
		t.Fatalf("fast exit must be terminal after the fence: %+v", e)
	}
	if n := ownedReapers(r); n != 0 {
		t.Fatalf("reapers left unjoined after Close: %d", n)
	}
}

// TestSpawnReturnsBeforeExit exercises the same fence through test lifetime instead:
// the test returns with a RUNNING child (the shape TestToolFace's sleep 120 had), and
// t.Cleanup's Close must kill the child and join the reaper before the TempDir teardown
// - no late save, no leftover sleep outliving the test.
func TestSpawnReturnsBeforeExit(t *testing.T) {
	skipOnWindows(t)
	r := testRegistry(t)
	if _, err := r.Spawn(context.Background(), "echo left-behind; sleep 120", "leaver", ""); err != nil {
		t.Fatalf("spawn: %v", err)
	}
}

// TestCorruptStateIgnored proves a corrupt state file starts empty instead.
func TestCorruptStateIgnored(t *testing.T) {
	skipOnWindows(t)
	r := testRegistry(t)
	if err := os.MkdirAll(filepath.Dir(r.statePath()), 0o755); err != nil {
		t.Fatalf("seed dir: %v", err)
	}
	if err := os.WriteFile(r.statePath(), []byte("{not json"), 0o644); err != nil {
		t.Fatalf("seed corrupt state: %v", err)
	}
	if list := r.List(); len(list) != 0 {
		t.Fatalf("corrupt state must start empty: %+v", list)
	}
	if _, err := r.Spawn(context.Background(), "echo alive", "survivor", ""); err != nil {
		t.Fatalf("tools work after a corrupt state: %v", err)
	}
}

// seedState writes a hand-made state file (the reboot simulator's input).
func seedState(t *testing.T, path string, entries []Entry) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("seed dir: %v", err)
	}
	data, err := json.Marshal(entries)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write state: %v", err)
	}
}

// findByName finds one list row by name.
func findByName(entries []Entry, name string) (Entry, bool) {
	for _, e := range entries {
		if e.ID == name {
			return e, true
		}
	}
	return Entry{}, false
}

// The serializer's regression pins. The windows SysProcAttr.CmdLine pin lives in
// process_windows_test.go behind a build tag: the field exists only on windows, so a
// runtime guard cannot make the read compile on linux.
func TestBuildShellRawCommandLine(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the raw command-line pin is a windows contract (process_windows_test.go)")
	}
	command := `powershell -NoProfile -Command "$x=5; Write-Output $x"`
	c, err := detachedShellCommand(command)
	if err != nil {
		t.Fatalf("detachedShellCommand: %v", err)
	}
	// unix: the argv contract is correct, sh -c takes the command verbatim.
	if len(c.Args) != 3 || filepath.Base(c.Args[0]) != "sh" || c.Args[1] != "-c" || c.Args[2] != command {
		t.Fatalf("unix shell shape drifted: %v", c.Args)
	}
}

func TestBuildShellPowerShellQuotedScript(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("the mangling class is a windows cmd /C contract")
	}
	cases := []struct{ command, want, never string }{
		{`powershell -NoProfile -Command "Write-Output hello-from-ps"`, "hello-from-ps", `"Write-Output`},
		{`powershell -NoProfile -Command "$x=5; Write-Output $x"`, "5", "=5;"},
	}
	for _, tc := range cases {
		c, cerr := detachedShellCommand(tc.command)
		if cerr != nil {
			t.Fatalf("%s: %v", tc.command, cerr)
		}
		c.Dir = t.TempDir()
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\nout: %q", tc.command, err, out)
		}
		got := string(out)
		if !strings.Contains(got, tc.want) {
			t.Fatalf("%s: the script did not execute (want %q inside output, got %q)", tc.command, tc.want, got)
		}
		if strings.Contains(got, tc.never) {
			t.Fatalf("%s: the mangling class is back (the echoed literal leaked: %q)", tc.command, got)
		}
	}
}

// TestBuildShellChainRedirectTiming pins the `>` chain behavior with its only honest.
// The delay segment must actually run (the pre-fix report claimed the redirect segment
// died instantly and silently).
func TestBuildShellChainRedirectTiming(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("ping -n timing is the windows delay idiom")
	}
	start := time.Now()
	c, err := detachedShellCommand("echo chain-done & ping -n 2 127.0.0.1 >nul")
	if err != nil {
		t.Fatalf("detachedShellCommand: %v", err)
	}
	c.Dir = t.TempDir()
	out, err := c.CombinedOutput()
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("chain with redirect: %v\nout: %q", err, out)
	}
	if !strings.Contains(string(out), "chain-done") {
		t.Fatalf("chain segments must all run, got %q", out)
	}
	if elapsed < 900*time.Millisecond {
		t.Fatalf("the delay segment did not actually run (elapsed %v)", elapsed)
	}
}

// TestPostMortemRead: the log survives the process.
func TestPostMortemRead(t *testing.T) {
	r := testRegistry(t)
	if _, err := r.Spawn(context.Background(), "echo post-mortem-ok", "gone", ""); err != nil {
		t.Fatalf("spawn: %v", err)
	}
	waitFor(t, testWaitTimeout, "gone to exit", func() bool {
		ee, ok := r.Find("gone")
		return ok && ee.Exited
	})
	e := stateEntry(t, r, "gone")
	if _, err := os.Stat(e.LogPath); err != nil {
		t.Fatalf("the finished log vanished: %v", err)
	}
	tail, _, _, err := r.Read("gone", 100)
	if err != nil || !strings.Contains(tail, "post-mortem-ok") {
		t.Fatalf("post-mortem read: %q err=%v", tail, err)
	}
}

// TestReadRotatedGenerationFallback: an entry rotated by a pre-fix registry (its.log
// gone, the.1 surviving) still reads - the legacy state the retention contract must not
// orphan.
func TestReadRotatedGenerationFallback(t *testing.T) {
	r := testRegistry(t)
	e := Entry{
		ID:         "legacy",
		Command:    "echo x",
		PID:        1,
		StartedAt:  time.Now().Add(-time.Minute).Unix(),
		FinishedAt: time.Now().Unix(),
		Exited:     true,
		LogPath:    filepath.Join(r.logsDir(), "legacy.log"),
	}
	if err := os.MkdirAll(r.logsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.LogPath+".1", []byte("generation-one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	seedState(t, r.statePath(), []Entry{e})
	tail, _, _, err := r.Read("legacy", 10)
	if err != nil || !strings.Contains(tail, "generation-one") {
		t.Fatalf("rotated-generation read: %q err=%v", tail, err)
	}
}

// TestCapExitedLog: process.log_max_bytes is enforced at exit.
func TestCapExitedLog(t *testing.T) {
	r := testRegistry(t)
	r.cfg.LogMaxBytes = 4096
	var sb strings.Builder
	for i := 0; i < 1000; i++ {
		fmt.Fprintf(&sb, "line-%04d\n", i) // 10 KB total
	}
	logPath := filepath.Join(r.logsDir(), "fat.log")
	if err := os.MkdirAll(r.logsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logPath, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	r.capExited(&Entry{ID: "fat", LogPath: logPath, Exited: true})
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 4096 {
		t.Fatalf("capped size = %d, want 4096", len(data))
	}
	if !strings.Contains(string(data), "line-0999") {
		t.Fatal("the cap must keep the TAIL (the last line survived the trim?)")
	}
	if strings.Contains(string(data), "line-0000") {
		t.Fatal("the cap must drop the head (the first line is still there)")
	}
	small := filepath.Join(r.logsDir(), "thin.log")
	if err := os.WriteFile(small, []byte("tiny"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.capExited(&Entry{ID: "thin", LogPath: small, Exited: true})
	if data, err := os.ReadFile(small); err != nil || len(data) != 4 {
		t.Fatalf("a sub-cap log must be untouched: %q err=%v", data, err)
	}
}

// TestRetainSweepGC: the registry GC.
func TestRetainSweepGC(t *testing.T) {
	home := t.TempDir()
	r := NewRegistry(RegistryConfig{Home: home, KillGraceSeconds: 1, LogMaxBytes: DefaultLogMaxBytes})
	week := 7 * 24 * time.Hour
	mk := func(name string, age time.Duration) Entry {
		return Entry{
			ID:         name,
			Command:    "echo " + name,
			PID:        1,
			StartedAt:  time.Now().Add(-age - time.Minute).Unix(),
			FinishedAt: time.Now().Add(-age).Unix(),
			Exited:     true,
			ExitCode:   new(int),
			LogPath:    filepath.Join(r.logsDir(), name+".log"),
		}
	}
	ancient, fresh := mk("ancient", week+24*time.Hour), mk("fresh", time.Hour)
	if err := os.MkdirAll(r.logsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, e := range []Entry{ancient, fresh} {
		if err := os.WriteFile(e.LogPath, []byte("log-"+e.ID), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	seedState(t, r.statePath(), []Entry{ancient, fresh})
	list := r.List() // load + sweep
	if _, ok := findByName(list, "ancient"); ok {
		t.Fatal("an entry a week past exit must be swept")
	}
	if _, ok := findByName(list, "fresh"); !ok {
		t.Fatal("a recent exited entry must survive the sweep")
	}
	if _, err := os.Stat(ancient.LogPath); !os.IsNotExist(err) {
		t.Fatal("the swept entry's log survived")
	}
	if _, err := os.Stat(fresh.LogPath); err != nil {
		t.Fatalf("the surviving entry's log vanished: %v", err)
	}
}

// TestDailySweepRunsOnceADayKeepsRetention: the retention stays a week and the sweep
// runs on tool use once a day instead of only when omega starts.
func TestDailySweepRunsOnceADayKeepsRetention(t *testing.T) {
	home := t.TempDir()
	r := NewRegistry(RegistryConfig{Home: home, KillGraceSeconds: 1, LogMaxBytes: DefaultLogMaxBytes})
	base := time.Now()
	now := base
	r.now = func() time.Time { return now }
	week := 7 * 24 * time.Hour
	mk := func(name string, finished time.Time) Entry {
		code := 0
		return Entry{
			ID: name, Command: "echo " + name, PID: 1,
			StartedAt:  finished.Add(-time.Minute).Unix(),
			FinishedAt: finished.Unix(),
			Exited:     true, ExitCode: &code,
			LogPath: filepath.Join(r.logsDir(), name+".log"),
		}
	}
	tooOld := mk("too-old", base.Add(-week-24*time.Hour))
	midday := mk("midday", base.Add(-week+11*time.Hour))
	recent := mk("recent", base.Add(-5*24*time.Hour))
	if err := os.MkdirAll(r.logsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	seeded := []Entry{tooOld, midday, recent}
	for i := range seeded {
		if err := os.WriteFile(seeded[i].LogPath, []byte("log-"+seeded[i].ID), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	seedState(t, r.statePath(), seeded)

	// Run 1 (first use of this omega): the 8-day entry is dropped; the 6.5-day and
	// 5-day entries stay inside the week.
	list := r.List()
	if _, ok := findByName(list, "too-old"); ok {
		t.Fatal("first sweep kept an entry beyond the week")
	}
	if _, ok := findByName(list, "midday"); !ok {
		t.Fatal("first sweep dropped a 6.5-day entry inside the week")
	}
	if _, ok := findByName(list, "recent"); !ok {
		t.Fatal("first sweep dropped a 5-day entry")
	}
	if _, err := os.Stat(tooOld.LogPath); !os.IsNotExist(err) {
		t.Fatal("the swept log survived the sweep")
	}
	t.Logf("run1 at base: kept=[midday recent] dropped=[too-old]")

	// Run 2 (12h later): midday is past the week now, but a day has not passed since the
	// last sweep, so the sweep is not due and the entry and its log stay.
	now = base.Add(12 * time.Hour)
	list = r.List()
	if _, ok := findByName(list, "midday"); !ok {
		t.Fatal("the sweep ran before a day had passed (daily cadence broken)")
	}
	if _, err := os.Stat(midday.LogPath); err != nil {
		t.Fatalf("a log dropped before the daily sweep: %v", err)
	}
	t.Logf("run2 at +12h: kept=[midday recent] (sweep not due even though midday is past the week)")

	// Run 3 (a day and a minute later): the daily sweep fires; midday is dropped and the
	// 6-day entry stays inside the week.
	now = base.Add(24*time.Hour + time.Minute)
	list = r.List()
	if _, ok := findByName(list, "midday"); ok {
		t.Fatal("the daily sweep did not drop the now-stale entry")
	}
	if _, ok := findByName(list, "recent"); !ok {
		t.Fatal("the daily sweep changed the retention window")
	}
	if _, err := os.Stat(midday.LogPath); !os.IsNotExist(err) {
		t.Fatal("the stale log survived the daily sweep")
	}
	if _, err := os.Stat(recent.LogPath); err != nil {
		t.Fatalf("the recent log vanished: %v", err)
	}
	t.Logf("run3 at +24h1m: kept=[recent] dropped=[midday] (daily sweep fired, 7-day retention kept)")
}

// TestTwoCommandsGetReadableDistinctLogNames: every background command gets its own log
// file named from the command and the time; the id stays the addressing key.
func TestTwoCommandsGetReadableDistinctLogNames(t *testing.T) {
	r := testRegistry(t)
	cmds := []string{"echo alpha-one; sleep 0.4", "echo beta-two; sleep 0.4"}
	entries := make([]Entry, 0, len(cmds))
	for _, cmd := range cmds {
		e, err := r.Spawn(context.Background(), cmd, "", "")
		if err != nil {
			t.Fatalf("spawn %q: %v", cmd, err)
		}
		entries = append(entries, *e)
	}
	if entries[0].ID == entries[1].ID {
		t.Fatalf("two commands shared the addressing id %q", entries[0].ID)
	}
	if entries[0].LogPath == entries[1].LogPath {
		t.Fatalf("two commands shared the log path %q", entries[0].LogPath)
	}
	t.Logf("log files: %s | %s", filepath.Base(entries[0].LogPath), filepath.Base(entries[1].LogPath))
	nameRE := regexp.MustCompile(`^\d{4}-\d{2}-\d{2}_\d{2}-\d{2}-\d{2}\.\d{3}-[A-Za-z0-9._-]+-\d+\.log$`)
	words := []string{"alpha", "beta"}
	for i := range entries {
		name := filepath.Base(entries[i].LogPath)
		if !nameRE.MatchString(name) {
			t.Errorf("log name %q is not a readable time-command name", name)
		}
		if name == entries[i].ID+".log" {
			t.Errorf("log name %q is still the raw id", name)
		}
		if !strings.Contains(name, words[i]) {
			t.Errorf("log name %q does not carry the command word %q", name, words[i])
		}
	}
	// The same command twice at the same moment still gets two different names.
	a, err := r.Spawn(context.Background(), "echo same-command; sleep 0.4", "", "")
	if err != nil {
		t.Fatalf("spawn a: %v", err)
	}
	b, err := r.Spawn(context.Background(), "echo same-command; sleep 0.4", "", "")
	if err != nil {
		t.Fatalf("spawn b: %v", err)
	}
	if a.LogPath == b.LogPath {
		t.Fatalf("two identical commands started together shared %q", a.LogPath)
	}
	t.Logf("same-command log files: %s | %s", filepath.Base(a.LogPath), filepath.Base(b.LogPath))
	for _, e := range []*Entry{&entries[0], &entries[1], a, b} {
		id := e.ID
		waitFor(t, testWaitTimeout, "the shell to exit", func() bool {
			cur, ok := r.Find(id)
			return ok && cur.Exited
		})
		if _, err := os.Stat(e.LogPath); err != nil {
			t.Fatalf("log %q is missing: %v", e.LogPath, err)
		}
	}
	if tail, _, _, err := r.Read(entries[0].ID, 10); err != nil || !strings.Contains(tail, "alpha-one") {
		t.Fatalf("shell.read by the addressing id lost the log: %q err=%v", tail, err)
	}
}
