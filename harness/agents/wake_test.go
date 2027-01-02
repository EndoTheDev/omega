package agents

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/delegate"
)

// testWaitTimeout bounds every poll-until-true wait in this package's tests. It exists
// to catch a HANG, not to time correctness: a healthy condition can take seconds when
// the full suite runs packages in parallel and starves the goroutine under test.
const testWaitTimeout = 30 * time.Second

// stubExeScript writes an executable child script that records its argv, cwd,.
// Windows gets a.bat (CreateProcess cannot run a shebang script), posix keeps the sh
// stub.
func stubExeScript(t *testing.T, outPath string) func() (string, error) {
	t.Helper()
	if runtime.GOOS == "windows" {
		if stubExePath == "" {
			t.Fatal("wake stub exe missing (TestMain build failed?)")
		}
		t.Setenv("WAKE_STUB_OUT", outPath)
		return func() (string, error) { return stubExePath, nil }
	}
	script := filepath.Join(t.TempDir(), "wake-child")
	body := fmt.Sprintf(`#!/bin/sh
{
echo "ARGV:$*"
echo "PWD:$PWD"
env | grep '^OMEGA_' | sort
echo "DONE"
} >> %q
sleep 30
`, outPath)
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return func() (string, error) { return script, nil }
}

// wireEngine hands a machine the engine, with the stub script as the binary the engine
// starts. A wake on this machine runs through the engine, as it does when omega serves,
// and the stub records what the started child received.
func wireEngine(t *testing.T, m *Machine, home, outPath string) {
	t.Helper()
	stub := stubExeScript(t, outPath)
	path, err := stub()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("OMEGA_BIN", path)
	// The engine loads a named agent from the home setting, as it does when omega serves.
	// There the wake's home and the engine's are one. In a test the scratch home is not
	// the agent's, so the setting names the test's own home for this test.
	t.Setenv("OMEGA_HOME", home)
	m.SetStarterResolver(func() core.WorkerStarter { return delegate.NewDelegate() })
}

// waitFile polls outPath until the child finished writing (the DONE sentinel) and the

// predicate succeeds, or the deadline passes (the spawn is asynchronous by contract).
func waitFile(t *testing.T, outPath string, pred func(string) bool) string {
	t.Helper()
	deadline := time.Now().Add(testWaitTimeout)
	var data string
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(outPath); err == nil {
			data = string(b)
			if strings.Contains(data, "DONE") && pred(data) {
				return data
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("spawn marker never matched; captured:\n%s", data)
	return ""
}

func testAgent(t *testing.T, home string) agent.Profile {
	t.Helper()
	if err := agent.ScaffoldAgent(home, "scout", "test agent"); err != nil {
		t.Fatal(err)
	}
	p, err := agent.LoadProfile(home, "scout")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestWakeSpawnContract(t *testing.T) {
	home := testHome(t)
	p := testAgent(t, home)
	out := filepath.Join(t.TempDir(), "child.out")
	m := NewMachine(home, Config{WakeTurnBudget: 7, WakeTimeoutSeconds: 300})
	wireEngine(t, m, home, out)
	if err := m.Wake("scout", "patrol now", ""); err != nil {
		t.Fatalf("Wake: %v", err)
	}
	data := waitFile(t, out, func(d string) bool { return strings.Contains(d, "ARGV:run") })
	// Args: the run is bound to the canonical chat (the M5 contract),.
	if !strings.Contains(data, "--session "+CanonicalSessionIDFor("scout")) {
		t.Errorf("child not bound to the agent's canonical chat:\n%s", data)
	}
	if !strings.Contains(data, "OMEGA_AGENT=scout") {
		t.Errorf("OMEGA_AGENT missing:\n%s", data)
	}
	if !strings.Contains(data, "OMEGA_HOME="+home+"\n") {
		t.Errorf("OMEGA_HOME must be the ROOT home:\n%s", data)
	}
	if !strings.Contains(data, "OMEGA_MAX_TURNS=7") {
		t.Errorf("per-wake budget missing:\n%s", data)
	}
	// The child cwd is the agent home; the shell reports its getcwd spelling, which on
	// macOS is the real path under /private/var while p.Dir keeps the /var symlink.
	agentHome := p.Dir
	if real, err := filepath.EvalSymlinks(p.Dir); err == nil {
		agentHome = real
	}
	// Windows reports the env's own spelling (a temp path may carry an 8.3 short
	// component such as RUNNER~1); macOS reports the real path. Both name one dir.
	if !strings.Contains(data, "PWD:"+p.Dir+"\n") && !strings.Contains(data, "PWD:"+agentHome+"\n") {
		t.Errorf("child cwd = agent home expected (as %s or its real path %s):\n%s", p.Dir, agentHome, data)
	}
	wakeSleep(t, m, "scout")
}

func TestWakeOneLiveGuardAndSleep(t *testing.T) {
	home := testHome(t)
	testAgent(t, home)
	out := filepath.Join(t.TempDir(), "child.out")
	m := NewMachine(home, Default())
	wireEngine(t, m, home, out)
	if err := m.Wake("scout", "hello", ""); err != nil {
		t.Fatal(err)
	}
	// The child armed (the DONE sentinel proves the stub fully wrote its record).
	waitFile(t, out, func(d string) bool { return strings.Contains(d, "OMEGA_AGENT=scout") })
	// A second wake while the child lives is refused, never queued.
	if err := m.Wake("scout", "again", ""); !errors.Is(err, ErrAwake) {
		t.Fatalf("second wake = %v, want ErrAwake", err)
	}
	wakeSleep(t, m, "scout")
	m.Sleep("scout")
}

// A wake's child keeps the mark it always had: it is not a subagent and carries no
// worker stamp, so an agent's chat can still start a background run of its own.
func TestWakeChildIsNotMarkedAsASubagent(t *testing.T) {
	home := testHome(t)
	testAgent(t, home)
	out := filepath.Join(t.TempDir(), "child.out")
	m := NewMachine(home, Default())
	wireEngine(t, m, home, out)
	if err := m.Wake("scout", "hello", ""); err != nil {
		t.Fatalf("Wake: %v", err)
	}
	data := waitFile(t, out, func(d string) bool { return strings.Contains(d, "OMEGA_AGENT=scout") })
	if strings.Contains(data, "OMEGA_SUBAGENT") {
		t.Errorf("a wake's child was marked as a subagent:\n%s", data)
	}
	if strings.Contains(data, "OMEGA_WORKER") {
		t.Errorf("a wake's child carries a worker stamp:\n%s", data)
	}
	if !strings.Contains(data, "OMEGA_RUN_ORIGIN=agent") {
		t.Errorf("a wake's child does not read as an agent run:\n%s", data)
	}
	wakeSleep(t, m, "scout")
}

// A wake ends when its child ends. The child here ends at once and the timer is far
// away, so the agent leaves the live list on its own, and a second wake is allowed.
func TestWakeEndsWithItsChild(t *testing.T) {
	home := testHome(t)
	testAgent(t, home)
	out := filepath.Join(t.TempDir(), "child.out")
	m := NewMachine(home, Config{WakeTimeoutSeconds: 300})
	// A child that writes its mark and ends, unlike the shared stub, which sleeps.
	path := filepath.Join(t.TempDir(), "wake-child-quick")
	body := fmt.Sprintf("#!/bin/sh\necho DONE >> %q\nexit 0\n", out)
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OMEGA_BIN", path)
	t.Setenv("OMEGA_HOME", home)
	m.SetStarterResolver(func() core.WorkerStarter { return delegate.NewDelegate() })
	if err := m.Wake("scout", "hello", ""); err != nil {
		t.Fatalf("Wake: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) && m.LiveWake("scout") {
		time.Sleep(50 * time.Millisecond)
	}
	if m.LiveWake("scout") {
		t.Fatal("the agent is still listed as awake after its child ended, with the timer far away")
	}
	if err := m.Wake("scout", "again", ""); err != nil {
		t.Fatalf("a second wake after the child ended was refused: %v", err)
	}
	for time.Now().Before(deadline) && m.LiveWake("scout") {
		time.Sleep(50 * time.Millisecond)
	}
	if m.LiveWake("scout") {
		t.Fatal("the second wake is still listed after its child ended")
	}
}

// With no engine mounted, a wake is refused with a reason. A wake runs only through the
// engine, as every background run does.
func TestWakeWithNoEngineIsRefused(t *testing.T) {
	home := testHome(t)
	testAgent(t, home)
	m := NewMachine(home, Default())
	m.SetStarterResolver(func() core.WorkerStarter { return nil })
	if err := m.Wake("scout", "hello", ""); err != nil {
		t.Fatalf("the wake itself is taken: %v", err)
	}
	// The refusal lands in the wake's own log line, and no child runs: the wake clears
	// at once.
	deadline := time.Now().Add(testWaitTimeout)
	for time.Now().Before(deadline) && m.LiveWake("scout") {
		time.Sleep(20 * time.Millisecond)
	}
	if m.LiveWake("scout") {
		t.Fatal("a wake with no engine stayed live")
	}
}

// A wake's output goes to the agent's own log file, as the wake's own start wrote it.
func TestWakeOutputGoesToTheAgentsLog(t *testing.T) {
	home := testHome(t)
	p := testAgent(t, home)
	// A child that prints to its output, since the log takes what a child prints.
	echoStub := filepath.Join(t.TempDir(), "echo-child")
	if err := os.WriteFile(echoStub, []byte("#!/bin/sh\necho wake-output-line\nsleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := NewMachine(home, Default())
	t.Setenv("OMEGA_BIN", echoStub)
	m.SetStarterResolver(func() core.WorkerStarter { return delegate.NewDelegate() })
	t.Setenv("OMEGA_HOME", home)
	if err := m.Wake("scout", "hello", ""); err != nil {
		t.Fatalf("Wake: %v", err)
	}
	logPath := filepath.Join(p.Dir, "scout.log")
	deadline := time.Now().Add(testWaitTimeout)
	var logData []byte
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(logPath); err == nil && len(b) > 0 {
			logData = b
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(logData) == 0 {
		t.Fatalf("the agent's log file is empty: %s", logPath)
	}
	if !strings.Contains(string(logData), "wake-output-line") {
		t.Fatalf("the agent's log holds other text than the child's output: %q", logData)
	}
	wakeSleep(t, m, "scout")
}

func TestWakeMainNeverSpawns(t *testing.T) {
	home := testHome(t)
	m := NewMachine(home, Default())
	if err := m.Wake("default", "", ""); err == nil {
		t.Fatal("main accepted a subprocess wake")
	}
	if err := m.Wake("nobody", "", ""); err == nil {
		t.Fatal("unknown agent accepted a wake")
	}
}

// TestWakeModelOverrideRidesEnv: a cron job's per-fire model rides OMEGA_MODEL.
func TestWakeModelOverrideRidesEnv(t *testing.T) {
	home := testHome(t)
	testAgent(t, home)
	out := filepath.Join(t.TempDir(), "model.out")
	m := NewMachine(home, Default())
	wireEngine(t, m, home, out)
	if err := m.Wake("scout", "hello", "override-model"); err != nil {
		t.Fatal(err)
	}
	waitFile(t, out, func(d string) bool { return strings.Contains(d, "OMEGA_MODEL=override-model") })

	out2 := filepath.Join(t.TempDir(), "inherit.out")
	m2 := NewMachine(home, Default())
	wireEngine(t, m2, home, out2)
	if err := m2.Wake("scout", "hello", ""); err != nil {
		t.Fatal(err)
	}
	data := waitFile(t, out2, func(d string) bool { return strings.Contains(d, "OMEGA_AGENT=scout") })
	if strings.Contains(data, "OMEGA_MODEL=") {
		t.Errorf("empty model must inherit, env carries an override:\n%s", data)
	}
	wakeSleep(t, m, "scout")
	wakeSleep(t, m2, "scout")
}

func TestTickObserverDispatchesAndSkips(t *testing.T) {
	home := testHome(t)
	testAgent(t, home)
	out := filepath.Join(t.TempDir(), "child.out")
	m := NewMachine(home, Default())
	wireEngine(t, m, home, out)
	obs := m.tickObserver()

	obs(core.AgentStart{})
	obs(core.TickEvent{Module: "chat", Kind: "wake", Payload: json.RawMessage(`{"agent":"scout"}`)})
	if m.LiveWake("scout") {
		t.Fatal("foreign tick woke an agent")
	}
	// Malformed payloads are skipped, never invented.
	obs(core.TickEvent{Module: "cron", Kind: "wake", Payload: json.RawMessage(`not-json`)})
	obs(core.TickEvent{Module: "cron", Kind: "wake", Payload: nil})
	obs(core.TickEvent{Module: "cron", Kind: "wake", Payload: json.RawMessage(`{}`)})
	if m.LiveWake("scout") {
		t.Fatal("malformed tick woke an agent")
	}
	payload, err := json.Marshal(wakeTickPayload{Agent: "scout", Job: "wake", Prompt: "tick patrol"})
	if err != nil {
		t.Fatal(err)
	}
	obs(core.TickEvent{Module: "cron", Kind: "wake", Payload: payload})
	waitFile(t, out, func(d string) bool { return strings.Contains(d, "tick patrol") })
	wakeSleep(t, m, "scout")
}
