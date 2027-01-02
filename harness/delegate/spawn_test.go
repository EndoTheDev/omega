package delegate

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/core"
)

func writeStub(t *testing.T, name, out string, code int) string {
	t.Helper()
	bin := t.TempDir() + "/" + name
	var body string
	if runtime.GOOS == "windows" {
		bin += ".bat"
		body = "@echo off\r\necho " + out + "\r\necho subagent=%OMEGA_SUBAGENT%\r\nif defined OMEGA_RUN_ORIGIN echo origin=%OMEGA_RUN_ORIGIN%\r\nexit /b " + strconv.Itoa(code) + "\r\n"
	} else {
		bin += ".sh"
		body = "#!/bin/sh\necho " + out + "\necho \"subagent=$OMEGA_SUBAGENT\"\n[ -n \"$OMEGA_RUN_ORIGIN\" ] && echo \"origin=$OMEGA_RUN_ORIGIN\"\nexit " + strconv.Itoa(code) + "\n"
	}
	if err := os.WriteFile(bin, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

func TestRunDelegateTaskMissingBinary(t *testing.T) {
	t.Setenv("OMEGA_BIN", "")
	d := NewDelegate()
	out, err := d.runDelegateTask(context.Background(), map[string]any{"prompt": "do a thing"})
	if err == nil {
		t.Fatalf("expected error when omega binary missing, got output %q", out)
	}
	if !strings.Contains(out, "error: could not find omega binary") {
		t.Fatalf("expected binary-not-found message, got %q", out)
	}
}

// TestRunDelegateTaskExplicitBinary verifies the full spawn path. The subagent=1
// assertion pins the recursion guard: the host must set OMEGA_SUBAGENT=1 on the child
// env.
func TestRunDelegateTaskExplicitBinary(t *testing.T) {
	bin := writeStub(t, "stub-omega", "stub-result", 0)
	t.Setenv("OMEGA_BIN", bin)

	d := NewDelegate()
	out, err := d.runDelegateTask(context.Background(), map[string]any{
		"prompt":  "summarize the logs",
		"timeout": 30,
	})
	if err != nil {
		t.Fatalf("runDelegateTask: %v", err)
	}
	text := strings.ReplaceAll(out, "\r\n", "\n")
	if got := strings.TrimSpace(text); got != "stub-result\nsubagent=1" {
		t.Fatalf("tool result = %q, want the child's final answer", got)
	}

	status, err := d.runDelegateStatus(context.Background(), nil)
	if err != nil {
		t.Fatalf("runDelegateStatus: %v", err)
	}
	if !strings.Contains(status, "Running: 0, Done: 1") {
		t.Fatalf("expected done counters, got %q", status)
	}
	if !strings.Contains(status, "[done]") {
		t.Fatalf("expected done status, got %q", status)
	}
	if !strings.Contains(status, "answer: stub-result") {
		t.Fatalf("done task must expose the final answer text, got %q", status)
	}
}

// DELEGATE-STATUS SHAPE: every row carries id, status, the session reference and a
// prompt DIGEST - never the full prompt - and a done row re-enters the task's final
// answer as the queryable home.
func TestDelegateStatusPayloadShape(t *testing.T) {
	longPrompt := strings.Repeat("the very long prompt the model sent ", 20)
	running := &delegateTask{id: "task-1", prompt: longPrompt, session: "sess-running"}
	done := &delegateTask{id: "task-2", prompt: "short prompt", session: "sess-done", done: true,
		result: "the final answer text"}
	d := NewDelegate()
	d.tasks["task-1"] = running
	d.tasks["task-2"] = done
	status, err := d.runDelegateStatus(context.Background(), nil)
	if err != nil {
		t.Fatalf("runDelegateStatus: %v", err)
	}
	if !strings.Contains(status, "Running: 1, Done: 1") {
		t.Fatalf("counters = %q", status)
	}
	if !strings.Contains(status, "- task-1 [running] (session sess-running) ") {
		t.Fatalf("running row lost its identity triple: %q", status)
	}
	// The digest clip: the running row ends in the named cut, and the
	// 120-rune digest never carries the full prompt.
	rowStart := strings.Index(status, "- task-1 [running]")
	rowEnd := strings.Index(status[rowStart:], "\n")
	row := status[rowStart : rowStart+rowEnd]
	if !strings.HasSuffix(row, "...") {
		t.Fatalf("digest row never got clipped: %q", row)
	}
	digest := row[strings.LastIndex(row, ")")+2:]
	if len(digest) > statusSummaryClip+3 {
		t.Fatalf("digest row %d chars, want <= %d: %q", len(digest), statusSummaryClip+3, row)
	}
	if !strings.Contains(status, "- task-2 [done] (session sess-done) short prompt\n") {
		t.Fatalf("done row shape: %q", status)
	}
	if !strings.Contains(status, "  answer: the final answer text\n") {
		t.Fatalf("done row lost its answer line: %q", status)
	}
}

// TestRunDelegateTaskFailingBinary verifies the failure shape: a child
// that exits non-zero still delivers its tool result, but a SHORT
// failure line only - the child's output stays in its session and the
// task record, never spammed into the caller's context.
func TestRunDelegateTaskFailingBinary(t *testing.T) {
	bin := writeStub(t, "stub-fail", "boom", 3)
	t.Setenv("OMEGA_BIN", bin)

	d := NewDelegate()
	out, err := d.runDelegateTask(context.Background(), map[string]any{"prompt": "fail please"})
	if err != nil {
		t.Fatalf("runDelegateTask: %v", err)
	}
	wanted := "error: delegate task task-1 failed: exit status 3"
	if strings.ReplaceAll(out, "\r\n", "\n") != wanted {
		t.Fatalf("expected short failure line %q, got %q", wanted, out)
	}
	if strings.Contains(out, "boom") {
		t.Fatalf("failure line leaked child output: %q", out)
	}
	status, _ := d.runDelegateStatus(context.Background(), nil)
	if !strings.Contains(status, "answer: error: delegate task task-1 failed") {
		t.Fatalf("failed task's answer line wrong: %q", status)
	}
}

// writeEnvStub echoes the child env pin + argv marker: the spawn-shape witness for the
// caller-store pin.
func writeEnvStub(t *testing.T, name string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), name)
	var body string
	if runtime.GOOS == "windows" {
		bin += ".bat"
		body = "@echo off\r\necho db=%OMEGA_DB_PATH%\r\necho args=%*\r\nexit /b 0\r\n"
	} else {
		bin += ".sh"
		body = "#!/bin/sh\necho \"db=$OMEGA_DB_PATH\"\necho args=\"$*\"\nexit 0\n"
	}
	if err := os.WriteFile(bin, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

// TestSpawnPinsCallerStore pins the spawn env shape: with a store mounted, the child
// carries OMEGA_DB_PATH = the caller's store file, so its `run --session <id>` opens
// the database the host pre-created the session.
func TestSpawnPinsCallerStore(t *testing.T) {
	bin := writeEnvStub(t, "stub-env-omega")
	t.Setenv("OMEGA_BIN", bin)
	callerDB := filepath.Join(t.TempDir(), "data", "omega.db")

	d := NewDelegate()
	d.store = &stubStore{}
	d.storeDBPath = callerDB
	out, err := d.runDelegateTask(context.Background(), map[string]any{"prompt": "do a thing", "timeout": 30})
	if err != nil {
		t.Fatalf("runDelegateTask: %v", err)
	}
	text := strings.ReplaceAll(out, "\r\n", "\n")
	if !strings.Contains(text, "db="+callerDB) {
		t.Fatalf("child did not receive the caller's store pin: %q", text)
	}
	if !strings.Contains(text, "--session") {
		t.Fatalf("child argv lost --session: %q", text)
	}

	d2 := NewDelegate()
	out2, err := d2.runDelegateTask(context.Background(), map[string]any{"prompt": "do a thing", "timeout": 30})
	if err != nil {
		t.Fatalf("runDelegateTask (no pin): %v", err)
	}
	text2 := strings.ReplaceAll(out2, "\r\n", "\n")
	if !strings.Contains(text2, "db=\n") && !strings.Contains(text2, "db=args=") && !strings.HasPrefix(strings.TrimSpace(text2), "db=") {
		t.Fatalf("stub did not echo an empty db pin: %q", text2)
	}
	if strings.Contains(text2, callerDB) {
		t.Fatalf("unpinned spawn carried a stale store path: %q", text2)
	}
}

// writeStderrStub writes the given lines to STDERR and exits with code.
func writeStderrStub(t *testing.T, name string, lines []string, code int) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), name)
	var b strings.Builder
	if runtime.GOOS == "windows" {
		bin += ".bat"
		b.WriteString("@echo off\r\n")
		for _, l := range lines {
			b.WriteString("echo " + l + " 1>&2\r\n")
		}
		b.WriteString("exit /b " + strconv.Itoa(code) + "\r\n")
	} else {
		bin += ".sh"
		b.WriteString("#!/bin/sh\n")
		for _, l := range lines {
			b.WriteString("echo \"" + l + "\" 1>&2\n")
		}
		b.WriteString("exit " + strconv.Itoa(code) + "\n")
	}
	if err := os.WriteFile(bin, []byte(b.String()), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

// TestFailureResultCarriesStderrTail pins the fail-loud law. "exit status 1" alone made
// the prod failure undiagnosable; the child's stdout still stays out (the answer lane,
// never the diagnostic lane).
func TestFailureResultCarriesStderrTail(t *testing.T) {
	diag := "omega: run: --session abc123: session not found"
	bin := writeStderrStub(t, "stub-stderr-omega", []string{diag}, 1)
	t.Setenv("OMEGA_BIN", bin)

	d := NewDelegate()
	out, err := d.runDelegateTask(context.Background(), map[string]any{"prompt": "explode"})
	if err != nil {
		t.Fatalf("runDelegateTask: %v", err)
	}
	text := strings.ReplaceAll(out, "\r\n", "\n")
	if !strings.Contains(text, "error: delegate task task-1 failed: exit status 1") {
		t.Fatalf("failure line lost its verdict: %q", text)
	}
	if !strings.Contains(text, "stderr:") || !strings.Contains(text, diag) {
		t.Fatalf("child stderr never reached the result: %q", text)
	}
}

// TestFailureStderrTailTruncates pins the tail bound: an over-long stderr keeps its
// LAST 2000 bytes (the failing lines) behind a named cut, never the head.
func TestFailureStderrTailTruncates(t *testing.T) {
	lines := []string{"FIRST-LINE-SHOULD-BE-CUT"}
	for i := 0; i < 300; i++ {
		lines = append(lines, fmt.Sprintf("filler-%03d-aaaaaaaaaaaaaaaaaaaa", i))
	}
	lines = append(lines, "LAST-LINE-KEPT")
	bin := writeStderrStub(t, "stub-stderr-long-omega", lines, 1)
	t.Setenv("OMEGA_BIN", bin)

	d := NewDelegate()
	out, err := d.runDelegateTask(context.Background(), map[string]any{"prompt": "explode"})
	if err != nil {
		t.Fatalf("runDelegateTask: %v", err)
	}
	text := strings.ReplaceAll(out, "\r\n", "\n")
	if !strings.Contains(text, "LAST-LINE-KEPT") {
		t.Fatalf("the stderr tail (the failing lines) was cut: %q", text[len(text)-200:])
	}
	if strings.Contains(text, "FIRST-LINE-SHOULD-BE-CUT") {
		t.Fatalf("stderr head survived the cap: the result must keep the tail")
	}
	if !strings.Contains(text, "stderr cut to the last") {
		t.Fatalf("a cut must be named, not silent: %q", text[:200])
	}
	if tail := text[strings.Index(text, "stderr:"):]; len(tail) > stderrTailCap+200 {
		t.Fatalf("stderr block = %d bytes, want <= %d", len(tail), stderrTailCap+200)
	}
}

func TestFindOmegaBinary(t *testing.T) {
	t.Setenv("OMEGA_BIN", "")
	d := NewDelegate()
	if got := d.findOmegaBinary(); got != "" {
		t.Fatalf("expected empty binary path in test env, got %q", got)
	}

	bin := writeStub(t, "real-omega", "x", 0)
	t.Setenv("OMEGA_BIN", bin)
	if got := d.findOmegaBinary(); got != bin {
		t.Fatalf("expected env override %q, got %q", bin, got)
	}
}

// TestRealDelegateSatisfiesTheWorkerContract proves the real delegate satisfies core's
// worker face, and that one run starts and ends through it.
// A consumer that names an origin outside the closed list is refused at the start, so a
// stray word never reaches the gate through a child's context.
func TestStartRefusesAnOriginNotOnTheList(t *testing.T) {
	t.Setenv("OMEGA_BIN", writeStub(t, "omega-stub", "worker answer", 0))
	for _, bad := range []string{"wake", "interactive", "Cron"} {
		_, err := NewDelegate().Start(context.Background(), core.WorkerStart{Prompt: "p", Origin: bad})
		if err == nil || !strings.Contains(err.Error(), "unknown run origin") {
			t.Fatalf("origin %q: want the unknown origin refusal, got %v", bad, err)
		}
	}
}

// The origin a consumer names rides the child's environment, where the run command reads
// it and stamps it on the run's context.
func TestStartStampsTheNamedOriginOnTheChild(t *testing.T) {
	t.Setenv("OMEGA_BIN", writeStub(t, "omega-stub", "started", 0))
	run, err := NewDelegate().Start(context.Background(), core.WorkerStart{Prompt: "p", Origin: "cron"})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := run.Wait(); err != nil {
		t.Fatalf("wait: %v", err)
	}
	if !strings.Contains(run.Result(), "origin=cron") {
		t.Errorf("the child's report lacks the origin stamp: %q", run.Result())
	}
}

// A consumer that names no origin leaves the variable out of the child's environment, so
// the child keeps the subagent origin of before the field.
func TestStartWithNoOriginStampsNothing(t *testing.T) {
	t.Setenv("OMEGA_BIN", writeStub(t, "omega-stub", "started", 0))
	run, err := NewDelegate().Start(context.Background(), core.WorkerStart{Prompt: "p"})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := run.Wait(); err != nil {
		t.Fatalf("wait: %v", err)
	}
	if strings.Contains(run.Result(), "origin=") {
		t.Errorf("a child with no named origin carries one anyway: %q", run.Result())
	}
}

// A session the caller owns is passed to the child as it is, and the engine makes none.
func TestStartPassesACallersSessionAndMakesNone(t *testing.T) {
	t.Setenv("OMEGA_BIN", writeStartStub(t))
	store := &stubStore{}
	d := NewDelegate()
	d.store = store
	run, err := d.Start(context.Background(), core.WorkerStart{Prompt: "p", SessionID: "wake-chat-1"})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := run.Wait(); err != nil {
		t.Fatalf("wait: %v", err)
	}
	if !strings.Contains(run.Result(), "args=run --session wake-chat-1 p") {
		t.Errorf("the child's arguments lack the caller's session: %q", run.Result())
	}
	if len(store.created) != 0 {
		t.Errorf("the engine made a session when the caller owned one: %v", store.created)
	}
}

// A child in its own home is pinned to no store, and carries no subagent mark: its home
// holds its own store, and the caller that owns it writes its own home line.
func TestStartWithAHomePinsNoStore(t *testing.T) {
	t.Setenv("OMEGA_BIN", writeStartStub(t))
	d := NewDelegate()
	d.store = &stubStore{}
	d.storeDBPath = filepath.Join(t.TempDir(), "data", "store-file")
	run, err := d.Start(context.Background(), core.WorkerStart{Prompt: "p", Home: filepath.Join(t.TempDir(), "an-agent-home")})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := run.Wait(); err != nil {
		t.Fatalf("wait: %v", err)
	}
	out := run.Result()
	if !strings.Contains(out, "db=\n") {
		t.Errorf("a child in its own home was pinned to a store: %q", out)
	}
	if strings.Contains(out, d.storeDBPath) {
		t.Errorf("the serving store's path reached a child in its own home: %q", out)
	}
}

// A turn cap the caller names reaches the child.
func TestStartPassesTheCallersTurnCap(t *testing.T) {
	t.Setenv("OMEGA_BIN", writeStartStub(t))
	run, err := NewDelegate().Start(context.Background(), core.WorkerStart{Prompt: "p", MaxTurns: 7})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := run.Wait(); err != nil {
		t.Fatalf("wait: %v", err)
	}
	if !strings.Contains(run.Result(), "cap=7") {
		t.Errorf("the child's turn cap was not passed: %q", run.Result())
	}
}

// A caller that sets none of the three fields gets the child it had before: the
// serving store's pin, and a session the engine made.
func TestStartWithNoNewFieldKeepsTheOldChild(t *testing.T) {
	t.Setenv("OMEGA_BIN", writeStartStub(t))
	store := &stubStore{}
	d := NewDelegate()
	d.store = store
	d.storeDBPath = filepath.Join(t.TempDir(), "data", "store-file")
	run, err := d.Start(context.Background(), core.WorkerStart{Prompt: "p"})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := run.Wait(); err != nil {
		t.Fatalf("wait: %v", err)
	}
	out := run.Result()
	if !strings.Contains(out, "db="+d.storeDBPath) {
		t.Errorf("the serving store's pin is missing: %q", out)
	}
	if len(store.created) != 1 {
		t.Errorf("the engine did not make the one session it always made: %v", store.created)
	}
}

// A run with a log file keeps its whole output in its report too. The log takes the
// output, and a caller that reads both gets the same text from each.
func TestStartWithALogFileKeepsTheReport(t *testing.T) {
	t.Setenv("OMEGA_BIN", writeStartStub(t))
	logPath := filepath.Join(t.TempDir(), "child.log")
	d := NewDelegate()
	run, err := d.Start(context.Background(), core.WorkerStart{Prompt: "p", LogFile: logPath})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := run.Wait(); err != nil {
		t.Fatalf("wait: %v", err)
	}
	out := run.Output()
	if !strings.Contains(out, "db=") {
		t.Errorf("the report is empty of the child's lines: %q", out)
	}
	logData, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	// The report is the output with its end space trimmed, as the face rules it.
	if strings.TrimSpace(string(logData)) != out {
		t.Errorf("the log and the report differ. log %q, report %q", logData, out)
	}
	// The log file is closed when the child ends. The task's own handle is read for
	// that, since a closed handle fails on any further use.
	task := engineTask(t, run)
	if task.logFile == nil {
		t.Fatal("the run holds no log file handle")
	}
	if _, err := task.logFile.Stat(); err == nil {
		t.Error("the log file is still open after the child ended")
	}
}

// A log file opened for a child that then fails to start is closed. That path never
// reaches the wait, so its close is the start's own. The child binary here is a file
// that cannot run, so the open succeeds and the launch fails.
func TestStartWithALogFileClosesItWhenTheChildFailsToLaunch(t *testing.T) {
	stub := filepath.Join(t.TempDir(), "not-a-program")
	if err := os.WriteFile(stub, []byte("not a program"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OMEGA_BIN", stub)
	logPath := filepath.Join(t.TempDir(), "child.log")
	d := NewDelegate()
	run, err := d.Start(context.Background(), core.WorkerStart{Prompt: "p", LogFile: logPath})
	if err == nil {
		t.Fatal("a child that cannot run started anyway")
	}
	task, ok := run.(*delegateTask)
	if !ok {
		t.Fatalf("the run is not the engine's own task: %T", run)
	}
	if task.logFile == nil {
		t.Fatal("the run holds no log file handle")
	}
	if _, serr := task.logFile.Stat(); serr == nil {
		t.Error("the log file is still open after the child failed to start")
	}
}

// engineTask hands back the run as the engine's own task type, for a test that reads
// the task's fields.
func engineTask(t *testing.T, run core.WorkerRun) *delegateTask {
	t.Helper()
	task, ok := run.(*delegateTask)
	if !ok {
		t.Fatalf("the run is not the engine's own task: %T", run)
	}
	return task
}

// With the trust module off, a run that names an origin still starts, since such a run
// never asks a person. A run with no origin is still refused, as before: it may ask one,
// and with no verdict cards nobody would answer.
func TestStartWithTrustOffRunsANamedOriginAndRefusesNone(t *testing.T) {
	t.Setenv("OMEGA_BIN", writeStartStub(t))
	off := NewDelegate()
	off.trusted = func() bool { return false }

	named, err := off.Start(context.Background(), core.WorkerStart{Prompt: "p", Origin: "cron"})
	if err != nil {
		t.Fatalf("a start with an origin was refused with trust off: %v", err)
	}
	if err := named.Wait(); err != nil {
		t.Fatalf("wait: %v", err)
	}
	if _, err := off.Start(context.Background(), core.WorkerStart{Prompt: "p"}); err == nil {
		t.Fatal("a start with no origin must be refused with trust off")
	} else if !strings.Contains(err.Error(), "trust module is off") {
		t.Fatalf("the refusal names another cause: %v", err)
	}
	// A word outside the closed list names its own reason, with trust off too.
	if _, err := off.Start(context.Background(), core.WorkerStart{Prompt: "p", Origin: "not-a-word"}); err == nil {
		t.Fatal("a start with a word outside the list must be refused")
	} else if !strings.Contains(err.Error(), "unknown run origin") {
		t.Fatalf("the refusal names another cause: %v", err)
	}
}

// A cron fire's child carries no worker stamp. What a fire may do is the agent's
// policy, not the way the run was started, so the stamp, and the git fence it puts on
// the child's path, stay with a subagent and a card worker. The stub prints its whole
// environment, so the mark is read from what the child really received.
func TestStartOfACronFireStampsNoWorkerMark(t *testing.T) {
	out := startAndReadEnv(t, "cron", "cron-job")
	if strings.Contains(out, "OMEGA_WORKER") {
		t.Errorf("a cron fire's child carries a worker mark:\n%s", out)
	}
	if !strings.Contains(out, "OMEGA_RUN_ORIGIN=cron") {
		t.Errorf("a cron fire's child does not read as a cron run:\n%s", out)
	}
}

// A card worker's child keeps its stamp, as before.
func TestStartOfACardWorkerKeepsTheWorkerMark(t *testing.T) {
	out := startAndReadEnv(t, "kanban", "card-1")
	if !strings.Contains(out, "OMEGA_WORKER=1") || !strings.Contains(out, "OMEGA_WORKER_CARD=card-1") {
		t.Errorf("a card worker's child lost its worker mark:\n%s", out)
	}
}

// startAndReadEnv starts one child with the given origin and task id through the
// engine, on a stub that prints its environment, and hands the text back.
func startAndReadEnv(t *testing.T, origin, taskID string) string {
	t.Helper()
	outPath := filepath.Join(t.TempDir(), "child-env.txt")
	body := "#!/bin/sh\nenv > \"" + outPath + "\"\nexit 0\n"
	stub := filepath.Join(t.TempDir(), "omega-stub-env")
	if err := os.WriteFile(stub, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OMEGA_BIN", stub)
	d := NewDelegate()
	d.store = &stubStore{}
	d.storeDBPath = filepath.Join(t.TempDir(), "data", "store-file")
	run, err := d.Start(context.Background(), core.WorkerStart{Prompt: "p", Origin: origin, TaskID: taskID})
	if err != nil {
		t.Fatalf("start (origin %s): %v", origin, err)
	}
	if err := run.Wait(); err != nil {
		t.Fatalf("wait: %v", err)
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read the child's environment: %v", err)
	}
	return string(data)
}

// writeStartStub is the binary a started child runs in the tests above. It prints what the
// child received: its store pin, its home, its turn cap and its arguments, one per line.
// The home is the value a shell reads last for a name, so it is the one the engine wrote.
func writeStartStub(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "start-stub-omega")
	body := "#!/bin/sh\necho \"db=$OMEGA_DB_PATH\"\necho \"home=$OMEGA_HOME\"\necho \"cap=$OMEGA_MAX_TURNS\"\necho args=\"$*\"\nexit 0\n"
	if err := os.WriteFile(bin, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

func TestRealDelegateSatisfiesTheWorkerContract(t *testing.T) {
	t.Setenv("OMEGA_BIN", writeStub(t, "omega-stub", "worker answer", 0))
	d := NewDelegate()
	var face core.WorkerStarter = d
	run, err := face.Start(context.Background(), core.WorkerStart{Prompt: "a card's text", SystemPrompt: []string{"one rule"}})
	if err != nil {
		t.Fatalf("Start through the shared face: %v", err)
	}
	if err := run.Wait(); err != nil {
		t.Fatalf("wait: %v", err)
	}
	if !strings.Contains(run.Result(), "worker answer") {
		t.Errorf("the run's report lacks the stub's answer: %q", run.Result())
	}
}
