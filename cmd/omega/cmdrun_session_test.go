package main

// cmdrun_session_test.go: the wake persistence flag and the helper's session id. The
// spawn contract is `omega run --session <id>` (the parser is the whole host-visible
// surface); the helper contract is `omega run <task> <agent> [<id>]`: the first run
// creates a saved chat and answers its id, a follow-up with that id continues the chat
// with everything the helper knew before.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/store"
)

func TestParseRunSession(t *testing.T) {
	id, rest, err := parseRunSession([]string{"--session", "canonical", "hello"})
	if err != nil || id != "canonical" || len(rest) != 1 || rest[0] != "hello" {
		t.Errorf("prefix form = %q %q %v", id, rest, err)
	}
	id, rest, err = parseRunSession([]string{"do", "a thing", "--session", "canonical"})
	if err != nil || id != "canonical" || rest[0] != "do" {
		t.Errorf("suffix form = %q %q %v", id, rest, err)
	}
	id, rest, err = parseRunSession([]string{"wake", "prompt"})
	if err != nil || id != "" || len(rest) != 2 {
		t.Errorf("absent form = %q %q %v", id, rest, err)
	}
	if _, _, err := parseRunSession([]string{"--session"}); err == nil {
		t.Errorf("dangling --session accepted")
	}
	if _, _, err := parseRunSession([]string{"--session", "   "}); err == nil {
		t.Errorf("blank --session value accepted")
	}
}

// recordingProvider is the test's OpenAI-compatible endpoint: it records every request
// body (so a test can read the wire a run sent) and answers each with the next scripted
// reply.
type recordingProvider struct {
	mu       sync.Mutex
	requests []string
	replies  []string
}

func (p *recordingProvider) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	p.mu.Lock()
	idx := len(p.requests)
	p.requests = append(p.requests, string(body))
	reply := "ok"
	if len(p.replies) > 0 {
		reply = p.replies[len(p.replies)-1]
		if idx < len(p.replies) {
			reply = p.replies[idx]
		}
	}
	p.mu.Unlock()
	chunk, _ := json.Marshal(map[string]any{
		"choices": []any{map[string]any{"delta": map[string]any{"content": reply}}},
	})
	w.Header().Set("Content-Type", "text/event-stream")
	fmt.Fprintf(w, "data: %s\n\n", chunk)
	fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
	fmt.Fprint(w, "data: [DONE]\n\n")
}

func (p *recordingProvider) bodies() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.requests...)
}

// helperHome lands a temp omega home wired to the recording endpoint, with one scaffolded
// agent. extraConfig rides the same config.yaml (the store-off test names its switch
// there).
func helperHome(t *testing.T, extraConfig string, replies ...string) (string, *recordingProvider) {
	t.Helper()
	prov := &recordingProvider{replies: replies}
	srv := httptest.NewServer(http.HandlerFunc(prov.serve))
	t.Cleanup(srv.Close)
	home := runTestHome(t, "scout")
	cfg := fmt.Sprintf("provider:\n  model_name: test-model\n  instances:\n    - name: default\n      type: openai\n      host: %s\n      api_key: test-key\n", srv.URL) + extraConfig
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return home, prov
}

// helperStore opens the agent's own data store the way a new omega start would.
func helperStore(t *testing.T, home string) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(home, "agents", "scout", "data", "omega.db"))
	if err != nil {
		t.Fatalf("open scout store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

type helperRunResult struct {
	Agent    string `json:"agent"`
	Response string `json:"response"`
	Session  string `json:"session"`
}

// decodeHelperRun decodes one `omega run --json` answer and returns its run record.
func decodeHelperRun(t *testing.T, out string) helperRunResult {
	t.Helper()
	ans := decodeAnswer(t, out)
	if ans.Command != "run" || !ans.OK {
		t.Fatalf("answer = %+v", ans)
	}
	var rec helperRunResult
	if err := json.Unmarshal(ans.Result, &rec); err != nil {
		t.Fatalf("result: %v", err)
	}
	return rec
}

// TestHelperRunReturnsSessionIDAndFollowUpContinuesIt is the first ACCEPTANCE line: the
// first run gives back a session id, a run with that id continues the same session, and
// the --json answer carries the id.
func TestHelperRunReturnsSessionIDAndFollowUpContinuesIt(t *testing.T) {
	defer func() { jsonAnswer = false }()
	home, prov := helperHome(t, "", "noted, the word is alpha", "you told me alpha")

	out, err := runCaptured(t, "run", "remember the word alpha", "scout", "--json")
	if err != nil {
		t.Fatalf("first run: %v\n%s", err, out)
	}
	first := decodeHelperRun(t, out)
	if first.Agent != "scout" || first.Session == "" {
		t.Fatalf("first run record = %+v, want the agent and a session id", first)
	}
	if first.Response != "noted, the word is alpha" {
		t.Fatalf("first answer = %q", first.Response)
	}
	bodies := prov.bodies()
	if len(bodies) != 1 || !strings.Contains(bodies[0], "remember the word alpha") {
		t.Fatalf("first request did not carry the prompt: %d request(s)", len(bodies))
	}

	// The session is the agent's own saved chat, bound to the agent and listed.
	st := helperStore(t, home)
	sess, err := st.GetSession(context.Background(), first.Session)
	if err != nil {
		t.Fatalf("helper session: %v", err)
	}
	if sess.Agent != "scout" || sess.MachineOwned {
		t.Fatalf("helper session binding = agent %q machine-owned %v, want scout / a listed chat", sess.Agent, sess.MachineOwned)
	}

	// The follow-up names the same agent and the id after it.
	out, err = runCaptured(t, "run", "what was the word?", "scout", first.Session, "--json")
	if err != nil {
		t.Fatalf("follow-up: %v\n%s", err, out)
	}
	second := decodeHelperRun(t, out)
	if second.Agent != "scout" || second.Session != first.Session {
		t.Fatalf("follow-up record = %+v, want the same session %s", second, first.Session)
	}
	if second.Response != "you told me alpha" {
		t.Fatalf("follow-up answer = %q", second.Response)
	}
	bodies = prov.bodies()
	if len(bodies) != 2 {
		t.Fatalf("requests = %d, want 2", len(bodies))
	}
	// "The helper answers with everything it knew before": the second request carried the
	// first exchange.
	for _, want := range []string{"remember the word alpha", "noted, the word is alpha", "what was the word?"} {
		if !strings.Contains(bodies[1], want) {
			t.Errorf("follow-up request does not carry %q", want)
		}
	}

	// A typo'd id fails loud and runs nothing.
	out, err = runCaptured(t, "run", "hello again", "scout", "0123456789abcdef0123456789abcdef", "--json")
	if err == nil {
		t.Fatalf("a typo'd id answered no error: %s", out)
	}
	if !strings.Contains(err.Error(), "session 0123456789abcdef0123456789abcdef") {
		t.Errorf("typo'd id error = %v, want it to name the session", err)
	}
	if got := len(prov.bodies()); got != 2 {
		t.Errorf("a typo'd id ran the provider (%d requests, want 2)", got)
	}
}

// TestHelperSessionExistsAfterRestartAndKeepsItsKnowledge is the second ACCEPTANCE line: a
// helper session exists after omega is started again, and a follow-up after the restart
// answers with what the helper knew before. Each run builds a fresh agent and store (a new
// start); the disk is the only thing the two share.
func TestHelperSessionExistsAfterRestartAndKeepsItsKnowledge(t *testing.T) {
	defer func() { jsonAnswer = false }()
	home, prov := helperHome(t, "", "the word is alpha", "the word is still alpha")

	out, err := runCaptured(t, "run", "remember the word alpha", "scout", "--json")
	if err != nil {
		t.Fatalf("first run: %v\n%s", err, out)
	}
	first := decodeHelperRun(t, out)
	if first.Session == "" {
		t.Fatalf("first run gave no session id: %s", out)
	}

	// "Omega started again": a fresh store handle reads the helper chat off the disk.
	st := helperStore(t, home)
	sess, err := st.GetSession(context.Background(), first.Session)
	if err != nil {
		t.Fatalf("helper session after restart: %v", err)
	}
	if sess.Agent != "scout" {
		t.Fatalf("helper session agent = %q, want scout", sess.Agent)
	}
	msgs, err := st.GetActiveMessages(context.Background(), first.Session)
	if err != nil {
		t.Fatalf("helper messages: %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("helper session holds %d messages, want the saved turn pair", len(msgs))
	}

	// A fresh process continues it from the saved chat.
	out, err = runCaptured(t, "run", "what was the word?", "scout", first.Session, "--json")
	if err != nil {
		t.Fatalf("follow-up after restart: %v\n%s", err, out)
	}
	second := decodeHelperRun(t, out)
	if second.Session != first.Session || second.Response != "the word is still alpha" {
		t.Fatalf("follow-up after restart = %+v, want session %s and the scripted answer", second, first.Session)
	}
	bodies := prov.bodies()
	if len(bodies) != 2 || !strings.Contains(bodies[1], "the word is alpha") {
		t.Fatalf("the follow-up after restart did not carry what the helper knew before")
	}
}

// TestHelperPlainAnswerCarriesTheSessionID: the plain answer names the session on stderr
// with the agent line, and stdout stays the answer a pipe reads.
func TestHelperPlainAnswerCarriesTheSessionID(t *testing.T) {
	defer func() { jsonAnswer = false }()
	home, _ := helperHome(t, "", "plain answer")

	stdout, stderr, err := captureRunIO(t, func() error {
		return run([]string{"run", "hello scout", "scout"})
	})
	if err != nil {
		t.Fatalf("plain helper run: %v\n%s", err, stderr)
	}
	if stdout != "plain answer\n" {
		t.Errorf("stdout = %q, want the answer alone", stdout)
	}
	if !strings.Contains(stderr, "[omega] running as agent scout") {
		t.Errorf("stderr = %q, want the agent line", stderr)
	}
	line := ""
	for _, l := range strings.Split(stderr, "\n") {
		if strings.HasPrefix(l, "[omega] session ") {
			line = strings.TrimSpace(strings.TrimPrefix(l, "[omega] session "))
		}
	}
	if line == "" {
		t.Fatalf("stderr = %q, want the session line", stderr)
	}
	if _, err := helperStore(t, home).GetSession(context.Background(), line); err != nil {
		t.Fatalf("the printed session %q is not in the store: %v", line, err)
	}
}

// TestPlainRunStillPersistsNothing guards the unchanged prompt form: without a named agent
// or --session the run saves nothing and answers no session id.
func TestPlainRunStillPersistsNothing(t *testing.T) {
	defer func() { jsonAnswer = false }()
	home, _ := helperHome(t, "", "just a prompt answer")

	out, err := runCaptured(t, "run", "hello", "--json")
	if err != nil {
		t.Fatalf("plain run: %v\n%s", err, out)
	}
	rec := decodeHelperRun(t, out)
	if rec.Session != "" || rec.Agent != "" {
		t.Fatalf("plain run record = %+v, want no session and no agent", rec)
	}
	if strings.Contains(out, `"session"`) {
		t.Errorf("plain run answer names a session: %s", out)
	}
	st, err := store.Open(filepath.Join(home, "data", "omega.db"))
	if err != nil {
		t.Fatalf("open main store: %v", err)
	}
	defer st.Close()
	sessions, err := st.ListSessions(context.Background())
	if err != nil {
		t.Fatalf("list sessions: %v", err)
	}
	if len(sessions) != 0 {
		t.Fatalf("a plain run saved %d session(s): %+v", len(sessions), sessions)
	}
}

// TestHelperRunStoreOffRefusesAndRunsNothing is the ACCEPTANCE line for a feature switched
// off, in this card's surface: the store module is off, so the helper cannot save its
// chat - the run answers clearly and nothing runs.
func TestHelperRunStoreOffRefusesAndRunsNothing(t *testing.T) {
	defer func() { jsonAnswer = false }()
	home, prov := helperHome(t, "disabled: [store]\n", "must not be called")

	out, err := runCaptured(t, "run", "hello", "scout", "--json")
	if err == nil {
		t.Fatalf("a helper run with the store off answered no error: %s", out)
	}
	if !strings.Contains(err.Error(), "store module is off") || !strings.Contains(err.Error(), "scout") {
		t.Errorf("error = %v, want the store-off refusal naming the agent", err)
	}
	if ans := decodeAnswer(t, out); ans.OK || !strings.Contains(ans.Error, "store module is off") {
		t.Errorf("json answer = %+v", ans)
	}
	if got := len(prov.bodies()); got != 0 {
		t.Errorf("the refused helper run reached the provider (%d requests)", got)
	}
	if _, err := os.Stat(filepath.Join(home, "agents", "scout", "data", "omega.db")); err == nil {
		t.Errorf("the refused helper run wrote a store")
	}
}

// TestHelperFollowUpResumesAnUnfinishedRun: an interrupted helper run left the saved wire
// with an unanswered tool call; the follow-up lands the interrupted result (the chat's
// boot sweep wording) and continues the turn instead of sending a dangling wire.
func TestHelperFollowUpResumesAnUnfinishedRun(t *testing.T) {
	defer func() { jsonAnswer = false }()
	home, prov := helperHome(t, "", "carried on after the restart")

	// The run a restart cut short: its last assistant message asks for a call no result
	// ever answered.
	st := helperStore(t, home)
	id := "0123456789abcdef0123456789abcdef"
	if err := st.CreateAgentSession(context.Background(), id, "", "", "scout"); err != nil {
		t.Fatalf("seed session: %v", err)
	}
	if err := st.AppendMessage(context.Background(), id, core.NewUser("start the long task")); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	cut := core.NewAssistant("")
	cut.ToolCalls = []core.ToolCall{{ID: "call_cut", Name: "shell.run", Arguments: map[string]any{"command": "echo hi"}}}
	if err := st.AppendMessage(context.Background(), id, cut); err != nil {
		t.Fatalf("seed assistant: %v", err)
	}

	out, err := runCaptured(t, "run", "carry on", "scout", id, "--json")
	if err != nil {
		t.Fatalf("follow-up on the cut run: %v\n%s", err, out)
	}
	rec := decodeHelperRun(t, out)
	if rec.Session != id || rec.Response != "carried on after the restart" {
		t.Fatalf("follow-up record = %+v", rec)
	}
	bodies := prov.bodies()
	if len(bodies) != 1 {
		t.Fatalf("requests = %d, want 1", len(bodies))
	}
	for _, want := range []string{runInterruptedText, "call_cut", "carry on"} {
		if !strings.Contains(bodies[0], want) {
			t.Errorf("the resumed wire does not carry %q", want)
		}
	}
	// The interrupted result is persisted in the helper's chat, so a later run reads a
	// clean wire.
	msgs, err := st.GetActiveMessages(context.Background(), id)
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	found := false
	for _, m := range msgs {
		if tr, ok := m.(core.ToolResult); ok && tr.ToolCallID == "call_cut" && tr.Content == runInterruptedText {
			found = true
		}
	}
	if !found {
		t.Errorf("the interrupted result did not land in the saved chat: %d messages", len(msgs))
	}
}

// TestUnfinishedResumeCallsReadsTheSavedWire pins the resume route's pure shape: only the
// last assistant message's unanswered calls are resumed; answered ones and a clean wire
// answer nothing.
func TestUnfinishedResumeCallsReadsTheSavedWire(t *testing.T) {
	clean := []core.Message{
		core.NewUser("hi"),
		core.NewAssistant("hello"),
		core.NewUser("again"),
	}
	if got := unfinishedResumeCalls(clean); len(got) != 0 {
		t.Fatalf("a clean wire produced %d resume call(s)", len(got))
	}

	answered := []core.Message{
		core.NewUser("hi"),
		func() core.Message {
			a := core.NewAssistant("")
			a.ToolCalls = []core.ToolCall{{ID: "c1", Name: "shell.run"}}
			return a
		}(),
		core.NewToolResult("done", "c1", false),
		core.NewAssistant("finished"),
	}
	if got := unfinishedResumeCalls(answered); len(got) != 0 {
		t.Fatalf("an answered call produced %d resume call(s)", len(got))
	}

	cut := []core.Message{
		core.NewUser("hi"),
		func() core.Message {
			a := core.NewAssistant("")
			a.ToolCalls = []core.ToolCall{{ID: "c1", Name: "shell.run"}, {ID: "c2", Name: "shell.read"}}
			return a
		}(),
		core.NewToolResult("done", "c1", false),
	}
	got := unfinishedResumeCalls(cut)
	if len(got) != 1 || got[0].ToolCall.ID != "c2" || got[0].Result == nil || got[0].Result.Content != runInterruptedText {
		t.Fatalf("resume calls = %+v, want c2 with the interrupted result", got)
	}
}

// TestSplitRunHelperReadsTheAgentBeforeTheID pins the argv shape: the agent of the id form
// sits before the id, an unknown last word behind an agent is that id (never a home-agent
// prompt), and a switched-off agent home there answers the usage refusal.
func TestSplitRunHelperReadsTheAgentBeforeTheID(t *testing.T) {
	home := runTestHome(t, "scout")
	if err := os.MkdirAll(filepath.Join(home, "agents", "ghost"), 0o755); err != nil {
		t.Fatalf("mkdir ghost: %v", err)
	}
	cfg := DefaultConfig()
	cfg.Disabled.Agents = []string{"ghost"}

	name, id, rest, err := splitRunHelper(&cfg, []string{"summarize", "the", "cards", "scout"})
	if err != nil || name != "scout" || id != "" || strings.Join(rest, " ") != "summarize the cards" {
		t.Errorf("first-run form = agent %q id %q rest %q err %v", name, id, rest, err)
	}

	const sid = "0123456789abcdef0123456789abcdef"
	name, id, rest, err = splitRunHelper(&cfg, []string{"what", "did", "you", "find", "scout", sid})
	if err != nil || name != "scout" || id != sid || strings.Join(rest, " ") != "what did you find" {
		t.Errorf("follow-up form = agent %q id %q rest %q err %v", name, id, rest, err)
	}

	// The id position is the agent's: a word behind an agent is the id, so the caller
	// fails loud as an unknown session instead of running the prompt on the home agent.
	name, id, _, err = splitRunHelper(&cfg, []string{"follow", "up", "scout", "typo"})
	if err != nil || name != "scout" || id != "typo" {
		t.Errorf("typo'd id form = agent %q id %q err %v, want the id read as the id", name, id, err)
	}

	// A prompt that names no agent stays the prompt, byte for byte.
	args := []string{"tell", "vera", "hello"}
	name, id, rest, err = splitRunHelper(&cfg, args)
	if err != nil || name != "" || id != "" || strings.Join(rest, " ") != strings.Join(args, " ") {
		t.Errorf("prompt form = agent %q id %q rest %q err %v", name, id, rest, err)
	}

	// A switched-off agent home before the last word is the same usage refusal as the
	// trailing form - never a home-agent prompt.
	_, _, _, err = splitRunHelper(&cfg, []string{"follow", "up", "ghost", sid})
	if err == nil {
		t.Fatal("a switched-off agent before the id answered no error")
	}
	if code := exitCodeOf(err); code != 2 {
		t.Errorf("exit code = %d, want 2", code)
	}
	if !strings.Contains(err.Error(), `"ghost"`) {
		t.Errorf("error = %v, want it to name the agent", err)
	}
}
