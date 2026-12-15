package terminal

// The background shell command wake tests: a cancelled shell.run's shell that ends
// later wakes the chat once with the summary; a shell that ends after its call converted
// delivers the same summary through the call's wake; a loaded entry from a previous omega
// wakes nothing.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/api"
	"github.com/EndoTheDev/omega/agent/loop"
	"github.com/EndoTheDev/omega/agent/testutil"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/store"
)

// wakeRowsCommand prints 25 numbered rows, waits, and exits with code. On Windows the
// shell is cmd; elsewhere sh.
func wakeRowsCommand(seconds, code int) string {
	if runtime.GOOS == "windows" {
		return fmt.Sprintf("(for /L %%i in (1,1,25) do @echo row %%i) & ping -n %d 127.0.0.1 > nul & exit /b %d",
			seconds+1, code)
	}
	return fmt.Sprintf(`i=1; while [ $i -le 25 ]; do echo "row $i"; i=$((i+1)); done; sleep %d; exit %d`, seconds, code)
}

// wakeEchoCommand prints one line and waits, then exits 0.
func wakeEchoCommand() string {
	if runtime.GOOS == "windows" {
		return "echo wake-line & ping -n 2 127.0.0.1 > nul"
	}
	return "echo wake-line; sleep 1"
}

// TestBackgroundShellEndWakesTheChatWithTailExitCodeAndLogPath: a shell.run command
// that runs past the inline window converts to a background dispatch; when the command
// ends the chat gets one new turn whose message carries the last 20 log lines, the exit
// code and the log path.
func TestBackgroundShellEndWakesTheChatWithTailExitCodeAndLogPath(t *testing.T) {
	reg := testRegistry(t)
	tools := NewShellProvider(nil, reg).Tools()
	prov := testutil.NewScripts[agent.Provider]("fake",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{
				ID: "call_bg_1", Name: "shell.run",
				Arguments: map[string]any{"command": wakeRowsCommand(4, 7)},
			}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "wake handled"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	a := agent.NewAgent(prov, nil, 0)
	a.SetLoopProvider(loop.Loop{})
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	s := api.NewServer(a, tools, st, nil, nil, nil)
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)

	sessionBody, _ := json.Marshal(map[string]any{"id": "chat-bg"})
	sresp, err := http.Post(ts.URL+"/sessions", "application/json", bytes.NewReader(sessionBody))
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	sresp.Body.Close()
	if sresp.StatusCode != http.StatusCreated {
		t.Fatalf("create session status = %d, want 201", sresp.StatusCode)
	}
	if err := st.SetSessionTitle(context.Background(), "chat-bg", "", true); err != nil {
		t.Fatalf("mute titles: %v", err)
	}
	chatBody, _ := json.Marshal(map[string]any{
		"messages":   []map[string]any{{"role": "user", "content": "run the long command"}},
		"session_id": "chat-bg",
	})
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/chat", bytes.NewReader(chatBody))
	if err != nil {
		t.Fatalf("chat request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	cresp, err := (&http.Client{}).Do(req)
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	cresp.Body.Close()

	deadline := time.Now().Add(testWaitTimeout)
	var msgs []core.Message
	for time.Now().Before(deadline) {
		if list, gerr := st.GetMessages(context.Background(), "chat-bg"); gerr == nil {
			msgs = list
			for _, m := range msgs {
				if as, ok := m.(core.Assistant); ok && as.Content == "wake handled" {
					goto woke
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("timed out waiting for the wake turn after the background command ended")

woke:
	var results []core.YieldResult
	var assistants []string
	for _, m := range msgs {
		switch v := m.(type) {
		case core.YieldResult:
			if v.ToolCallID == "call_bg_1" {
				results = append(results, v)
			}
		case core.Assistant:
			if v.Content != "" {
				assistants = append(assistants, v.Content)
			}
		}
	}
	if len(results) != 1 {
		t.Fatalf("wake results for call_bg_1 = %d, want 1", len(results))
	}
	if len(assistants) != 1 || assistants[0] != "wake handled" {
		t.Fatalf("assistant turns = %v, want one new turn [wake handled]", assistants)
	}
	res := results[0]
	if res.ToolName != "shell.run" {
		t.Errorf("wake tool = %q, want shell.run", res.ToolName)
	}
	if !res.IsError {
		t.Error("wake IsError = false, want true for exit code 7")
	}
	content := res.Content
	if !strings.Contains(content, "exit code 7 (failed)") {
		t.Errorf("wake message lost the exit code: %q", content)
	}
	logPath := ""
	for _, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, "log: ") {
			logPath = strings.TrimSpace(strings.TrimPrefix(line, "log: "))
		}
	}
	if logPath == "" {
		t.Fatalf("wake message carries no log path: %q", content)
	}
	if _, err := os.Stat(logPath); err != nil {
		t.Fatalf("wake log path %q is missing: %v", logPath, err)
	}
	if filepath.Dir(logPath) != reg.logsDir() {
		t.Errorf("log path %q is not under the registry logs dir %q", logPath, reg.logsDir())
	}
	raw, err := os.ReadFile(logPath)
	if err != nil || !strings.Contains(string(raw), "row 25") {
		t.Fatalf("log file %q did not carry the command output: %v", logPath, err)
	}
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	start := -1
	for i, line := range lines {
		if line == "last 20 lines:" {
			start = i + 1
			break
		}
	}
	if start < 0 {
		t.Fatalf("wake message has no tail section: %q", content)
	}
	tail := lines[start:]
	if len(tail) != 20 {
		t.Fatalf("wake tail has %d lines, want 20 (%q)", len(tail), tail)
	}
	if tail[0] != "row 6" || tail[19] != "row 25" {
		t.Fatalf("wake tail = %q..%q, want row 6..row 25", tail[0], tail[19])
	}
	t.Logf("chat=chat-bg command=%q exit=7 log=%s wake=%q", wakeRowsCommand(4, 7), logPath, content)
}

// TestCancelledShellRunWakesOnceWhenTheCommandEnds: a shell.run call cut short returns
// "still running"; the shell keeps going, and when it ends the chat gets exactly one wake
// with the summary.
func TestCancelledShellRunWakesOnceWhenTheCommandEnds(t *testing.T) {
	p := testShellProvider(t)
	var mu sync.Mutex
	var wakes []core.YieldResult
	var sessionIDs []string
	base := context.Background()
	base = agent.WithSessionID(base, "chat-cancel")
	base = agent.WithYieldWake(base, func(sessionID string, res core.YieldResult) {
		mu.Lock()
		sessionIDs = append(sessionIDs, sessionID)
		wakes = append(wakes, res)
		mu.Unlock()
	})
	base = core.WithToolCall(base, "call_cancel_1", "shell.run")
	ctx, cancel := context.WithCancel(base)
	defer cancel()

	done := make(chan error, 1)
	go func() {
		_, err := p.RunShell(ctx, map[string]any{"command": wakeEchoCommand()})
		done <- err
	}()
	id := ""
	waitFor(t, testWaitTimeout, "the shell to start", func() bool {
		for _, e := range p.reg.List() {
			if !e.Exited {
				id = e.ID
				return true
			}
		}
		return false
	})
	cancel()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "still running") {
			t.Fatalf("cancelled RunShell err = %v, want the still-running answer", err)
		}
	case <-time.After(testWaitTimeout):
		t.Fatal("RunShell did not return after the cancel")
	}

	waitFor(t, testWaitTimeout, "the shell-end wake", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(wakes) == 1
	})
	time.Sleep(250 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(wakes) != 1 {
		t.Fatalf("wakes = %d, want exactly 1", len(wakes))
	}
	if sessionIDs[0] != "chat-cancel" {
		t.Errorf("wake session = %q, want chat-cancel", sessionIDs[0])
	}
	res := wakes[0]
	if res.ToolCallID != "call_cancel_1" || res.ToolName != "shell.run" {
		t.Errorf("wake identity = %q/%q, want call_cancel_1/shell.run", res.ToolCallID, res.ToolName)
	}
	for _, want := range []string{"wake-line", "exit code 0 (succeeded)", "log: ", "last 20 lines:"} {
		if !strings.Contains(res.Content, want) {
			t.Errorf("wake content missing %q: %q", want, res.Content)
		}
	}
	e, ok := p.reg.Find(id)
	if !ok {
		t.Fatalf("shell %q vanished after its wake", id)
	}
	if !strings.Contains(res.Content, e.LogPath) {
		t.Errorf("wake content %q does not name the log path %q", res.Content, e.LogPath)
	}
}

// TestLoadedEntryWakesNothing: a shell entry loaded from a previous omega carries no live
// reaper and no wake function; reconcile marks it exited-unknown and nothing wakes.
func TestLoadedEntryWakesNothing(t *testing.T) {
	home := t.TempDir()
	r := NewRegistry(RegistryConfig{Home: home, KillGraceSeconds: 1, LogMaxBytes: DefaultLogMaxBytes})
	logPath := filepath.Join(r.logsDir(), "2026-01-01_00-00-00.000-old-command-1.log")
	if err := os.MkdirAll(r.logsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logPath, []byte("old output\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	seedState(t, r.statePath(), []Entry{{
		ID: "old", Command: "old command", PID: 1 << 30,
		StartedAt: time.Now().Add(-time.Hour).Unix(),
		LogPath:   logPath, SessionID: "chat-old",
	}})

	fresh := NewRegistry(RegistryConfig{Home: home, KillGraceSeconds: 1, LogMaxBytes: DefaultLogMaxBytes})
	fresh.mu.Lock()
	fresh.load()
	e := fresh.entries["old"]
	if e == nil {
		fresh.mu.Unlock()
		t.Fatal("state did not load")
	}
	if e.SessionID != "chat-old" {
		fresh.mu.Unlock()
		t.Fatalf("loaded session = %q, want chat-old", e.SessionID)
	}
	if e.wake != nil {
		fresh.mu.Unlock()
		t.Fatal("a loaded entry carries a wake function")
	}
	fresh.reconcileLocked(e)
	woke := e.wake != nil
	exited, unknownCode := e.Exited, e.ExitCode == nil
	fresh.mu.Unlock()
	if woke {
		t.Fatal("reconcile armed a wake on a loaded entry")
	}
	if !exited || !unknownCode {
		t.Fatalf("reconcile result: exited=%v code-unknown=%v", exited, unknownCode)
	}
	list := fresh.List()
	got, ok := findByName(list, "old")
	if !ok || !got.Exited || got.ExitCode != nil {
		t.Fatalf("loaded entry after reconcile = %+v", got)
	}
}
