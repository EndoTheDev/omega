package api

// server_agentrun_test.go: per-agent run config.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/datadir"
	"github.com/EndoTheDev/omega/harness/store"
)

// captureLoop records the LoopOptions a run was built with.
type captureLoop struct {
	seen *agent.LoopOptions
}

func (c captureLoop) Run(ctx context.Context, opts agent.LoopOptions) error {
	*c.seen = opts
	return testLoop{}.Run(ctx, opts)
}

// agentHomeServer builds one daemon home with an agent-owned session and a main.
func agentHomeServer(t *testing.T) (home string, srv *Server, ts *httptest.Server, daemonSeen, scoutSeen *agent.LoopOptions) {
	t.Helper()
	ctx := context.Background()
	home = t.TempDir()

	main, err := store.Open(datadir.DBPath(home, "omega.db"))
	if err != nil {
		t.Fatalf("open main store: %v", err)
	}
	main.SetHome(home)
	t.Cleanup(func() { main.Close() })
	if err := main.CreateSession(ctx, "sess-main", "", ""); err != nil {
		t.Fatalf("create main session: %v", err)
	}
	if err := main.SetSessionTitle(ctx, "sess-main", "Main session", true); err != nil {
		t.Fatalf("title main session: %v", err)
	}
	if err := main.SetSessionDescription(ctx, "sess-main", "Main chat description", 0); err != nil {
		t.Fatalf("describe main session: %v", err)
	}

	scout, err := store.Open(datadir.DBPath(filepath.Join(home, "agents", "scout"), "omega.db"))
	if err != nil {
		t.Fatalf("open scout store: %v", err)
	}
	if err := scout.CreateSession(ctx, "sess-scout-2", "", ""); err != nil {
		t.Fatalf("create scout session: %v", err)
	}
	if err := scout.SetSessionTitle(ctx, "sess-scout-2", "Scout session", true); err != nil {
		t.Fatalf("title scout session: %v", err)
	}
	if err := scout.SetSessionDescription(ctx, "sess-scout-2", "Scout chat description", 0); err != nil {
		t.Fatalf("describe scout session: %v", err)
	}
	if err := scout.AppendMessage(ctx, "sess-scout-2", core.NewUser("probe one")); err != nil {
		t.Fatalf("append scout history: %v", err)
	}
	if err := scout.Close(); err != nil {
		t.Fatalf("close scout store: %v", err)
	}

	script := []core.ProviderStreamEvent{
		core.ResponseChunk{Type: "response_chunk", Content: "answer"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	}
	daemonSeen, scoutSeen = &agent.LoopOptions{}, &agent.LoopOptions{}
	daemonAgent := agent.NewAgent(newMockProvider("daemon-model", script), nil, 0)
	daemonAgent.SetLoopProvider(captureLoop{seen: daemonSeen})
	daemonAgent.SetPromptCustom("daemon-prompt")
	daemonAgent.SetMaxTurns(3)

	scoutAgent := agent.NewAgent(newMockProvider("scout-model", script), nil, 0)
	scoutAgent.SetLoopProvider(captureLoop{seen: scoutSeen})
	scoutAgent.SetPromptCustom("scout-prompt")
	scoutAgent.SetMaxTurns(7)

	srv = NewServer(daemonAgent, nil, main, nil, nil, nil)
	srv.SetAgentRunFactory(func(_ context.Context, name string) (*agent.Agent, error) {
		if name != "scout" {
			t.Errorf("factory asked for %q, want the session owner", name)
		}
		return scoutAgent, nil
	})
	ts = httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	// Declared AFTER ts.Close so LIFO runs the drain first: a detached title or
	// description writer still holding the scout home's store would otherwise outlive
	// main.Close and reopen agents/scout/data/omega.db under t.TempDir's RemoveAll.
	t.Cleanup(srv.DrainDetached)
	return home, srv, ts, daemonSeen, scoutSeen
}

func TestAgentOwnedSessionReadsAndRunsOnItsHome(t *testing.T) {
	ctx := context.Background()
	home, srv, ts, daemonSeen, scoutSeen := agentHomeServer(t)

	res, err := http.Get(ts.URL + "/sessions/sess-scout-2/transcript")
	if err != nil {
		t.Fatalf("transcript: %v", err)
	}
	var body struct {
		Items []transcriptItem `json:"items"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatalf("decode transcript: %v", err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("transcript status = %d, want 200", res.StatusCode)
	}
	if len(body.Items) == 0 {
		t.Fatal("transcript has no items for the agent-owned session")
	}
	res2, err := http.Get(ts.URL + "/sessions/sess-scout-2")
	if err != nil {
		t.Fatalf("session row: %v", err)
	}
	res2.Body.Close()
	if res2.StatusCode != http.StatusOK {
		t.Fatalf("session row status = %d, want 200", res2.StatusCode)
	}

	// RUN config: the send runs on the agent home's agent.
	postChatAndWait(t, srv, ts, "sess-scout-2")

	if got := scoutSeen.Provider.ModelName(); got != "scout-model" {
		t.Fatalf("agent-owned run used model %q, want %q", got, "scout-model")
	}
	if scoutSeen.PromptCustom != "scout-prompt" || scoutSeen.MaxTurns != 7 {
		t.Fatalf("agent-owned run used prompt %q / max_turns %d, want %q / 7",
			scoutSeen.PromptCustom, scoutSeen.MaxTurns, "scout-prompt")
	}
	if daemonSeen.Provider != nil {
		t.Fatal("daemon agent served an agent-owned session")
	}

	// WRITE routing: the turn persisted into the agent's own file.
	waitFor(t, "the agent-owned turn to persist", func() bool {
		msgs, err := srv.store.GetMessages(ctx, "sess-scout-2")
		return err == nil && len(msgs) >= 3
	})
	cold, err := store.Open(datadir.DBPath(filepath.Join(home, "agents", "scout"), "omega.db"))
	if err != nil {
		t.Fatalf("reopen scout store: %v", err)
	}
	defer cold.Close()
	coldMsgs, err := cold.GetMessages(ctx, "sess-scout-2")
	if err != nil {
		t.Fatalf("cold scout messages: %v", err)
	}
	if len(coldMsgs) != 3 {
		t.Fatalf("cold scout history has %d messages, want 3 (probe one, hi, answer)", len(coldMsgs))
	}
	daemonDB, err := store.Open(datadir.DBPath(home, "omega.db"))
	if err != nil {
		t.Fatalf("reopen daemon store: %v", err)
	}
	defer daemonDB.Close()
	daemonMsgs, err := daemonDB.GetMessages(ctx, "sess-scout-2")
	if err != nil {
		t.Fatalf("daemon messages: %v", err)
	}
	if len(daemonMsgs) != 0 {
		t.Fatalf("daemon store holds %d rows of the agent turn, want 0", len(daemonMsgs))
	}
}

func TestDaemonOwnedSessionKeepsItsAgent(t *testing.T) {
	ctx := context.Background()
	_, srv, ts, daemonSeen, scoutSeen := agentHomeServer(t)

	postChatAndWait(t, srv, ts, "sess-main")

	if got := daemonSeen.Provider.ModelName(); got != "daemon-model" {
		t.Fatalf("daemon run used model %q, want %q", got, "daemon-model")
	}
	if daemonSeen.PromptCustom != "daemon-prompt" || daemonSeen.MaxTurns != 3 {
		t.Fatalf("daemon run used prompt %q / max_turns %d, want %q / 3",
			daemonSeen.PromptCustom, daemonSeen.MaxTurns, "daemon-prompt")
	}
	if scoutSeen.Provider != nil {
		t.Fatal("the agent home's agent served a daemon-owned session")
	}
	waitFor(t, "the daemon turn to persist", func() bool {
		msgs, err := srv.store.GetMessages(ctx, "sess-main")
		return err == nil && len(msgs) >= 2
	})
	if got := srv.store.(agent.SessionOwnerStore).SessionOwner("sess-main"); got != "" {
		t.Fatalf("sess-main owner = %q, want empty (daemon)", got)
	}
}

// TestAgentOwnedSessionIgnoresTheDaemonModelPin pins the wire the webui actually sends.
func TestAgentOwnedSessionIgnoresTheDaemonModelPin(t *testing.T) {
	ctx := context.Background()
	_, srv, ts, daemonSeen, scoutSeen := agentHomeServer(t)

	body, _ := json.Marshal(map[string]any{
		"messages":   []map[string]any{{"role": "user", "content": "hi"}},
		"session_id": "sess-scout-2",
		// exactly what the composer sends for an unpinned tab
		"model":    "daemon-model",
		"provider": "daemon-instance",
	})
	res, err := http.Post(ts.URL+"/chat", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("post chat: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("chat status = %d, want 200", res.StatusCode)
	}
	started, ended := "", false
	rd := bufio.NewReader(res.Body)
	for !ended {
		frame, ok := nextFrame(t, rd)
		if !ok {
			t.Fatal("stream closed before agent_end")
		}
		if frame.event == "agent_start" {
			var start struct {
				ModelName string `json:"model_name"`
			}
			if err := json.Unmarshal(frame.data, &start); err != nil {
				t.Fatalf("decode agent_start: %v", err)
			}
			started = start.ModelName
		}
		ended = frame.event == "agent_end"
	}
	// The frame loop ends the REQUEST, not the run.
	waitRunSettled(t, srv, "sess-scout-2")

	if started != "scout-model" {
		t.Fatalf("agent_start model_name = %q, want the home's %q", started, "scout-model")
	}
	if got := scoutSeen.Provider.ModelName(); got != "scout-model" {
		t.Fatalf("agent-owned run used model %q, want %q", got, "scout-model")
	}
	if daemonSeen.Provider != nil {
		t.Fatal("the daemon's agent served an agent-owned session")
	}
	// The pick must not stick on the row either.
	sess, err := srv.store.GetSession(ctx, "sess-scout-2")
	if err != nil {
		t.Fatalf("read scout session: %v", err)
	}
	if sess.Model != "" || sess.ProviderName != "" {
		t.Fatalf("session pinned model %q / provider %q, want both empty (the home owns them)",
			sess.Model, sess.ProviderName)
	}
}

// TestAgentOwnedChatDescriptionStaysWithItsOwner pins SPEC 5: a description is made and
// kept for the chat whichever agent owns it - the open hook routes to the owner's home
// and its agent, never the daemon's.
func TestAgentOwnedChatDescriptionStaysWithItsOwner(t *testing.T) {
	ctx := context.Background()
	_, srv, ts, daemonSeen, scoutSeen := agentHomeServer(t)
	if err := srv.store.SetSessionDescription(ctx, "sess-scout-2", "", 0); err != nil {
		t.Fatalf("clear scout description: %v", err)
	}

	body := bytes.NewReader([]byte(`{"read":true}`))
	req, err := http.NewRequest(http.MethodPatch, ts.URL+"/sessions/sess-scout-2", body)
	if err != nil {
		t.Fatalf("build patch: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("patch read: %v", err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("patch status = %d, want 200", res.StatusCode)
	}
	waitFor(t, "the agent-owned chat description", func() bool {
		sess, err := srv.store.GetSession(ctx, "sess-scout-2")
		return err == nil && sess.Description == "answer"
	})
	if scoutSeen.Provider == nil || scoutSeen.Provider.ModelName() != "scout-model" {
		t.Fatalf("description call served by %v, want the scout home's agent", scoutSeen.Provider)
	}
	if daemonSeen.Provider != nil {
		t.Fatal("the daemon's agent served the agent-owned description call")
	}
}

// postChatAndWait sends one turn and waits for the run to finish persisting.
func postChatAndWait(t *testing.T, srv *Server, ts *httptest.Server, sessionID string) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{
		"messages":   []map[string]any{{"role": "user", "content": "hi"}},
		"session_id": sessionID,
	})
	res, err := http.Post(ts.URL+"/chat", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("post chat: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("chat status = %d, want 200", res.StatusCode)
	}
	rd := bufio.NewReader(res.Body)
	for {
		frame, ok := nextFrame(t, rd)
		if !ok {
			t.Fatalf("stream closed before agent_end (session %s)", sessionID)
		}
		if frame.event == "agent_end" {
			waitRunSettled(t, srv, sessionID)
			return
		}
	}
}

// waitRunSettled blocks until the session's detached run has fully unwound. agent_end
// is broadcast from inside the run's event loop (runs.go), BEFORE the run persists its
// usage and last-run stats and before the goroutine's deferred hub release - so a test
// that returns on the last frame leaves that write in flight, and t.TempDir's RemoveAll
// can hit the home's data dir mid-write: "directory not empty" on a cold runner.
// The run slot frees right after the persistence epilogue, but persistAssistant spawns
// the detached title/description call inside it (goDetached, server.go), and that writer
// outlives the slot: the wait also covers every tracked background call, so a returned
// test has no writer left that could open the agent home's store after cleanup closes it.
func waitRunSettled(t *testing.T, srv *Server, sessionID string) {
	t.Helper()
	waitFor(t, "the run to finish persisting (session "+sessionID+")", func() bool {
		return !srv.runs.active(sessionID) && !detachedActive(srv)
	})
}

// detachedActive reports whether the server still has a tracked background call
// (title/description) running. trackDetached records every one before its goroutine
// starts, so a zero count means no detached writer can still touch a store.
func detachedActive(srv *Server) bool {
	srv.bgMu.Lock()
	defer srv.bgMu.Unlock()
	return len(srv.bgCancels) > 0
}
