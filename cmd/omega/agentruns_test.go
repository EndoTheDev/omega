package main

// agentruns_test.go: the host's per-agent run factory.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/testutil"
	"github.com/EndoTheDev/omega/core"
)

func TestAgentRunFactoryLayersTheHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	t.Setenv("OMEGA_AGENT", "")
	t.Setenv("OMEGA_MODEL", "")

	if err := os.MkdirAll(filepath.Join(home, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "config", "config.yaml"), []byte(
		"provider:\n  type: ollama\n  model_name: daemon-model\n"+
			"max_turns: 3\nserver:\n  port: 8099\n",
	), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "soul.md"), []byte("daemon prompt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := agent.ScaffoldAgent(home, "scout", "probe duty"); err != nil {
		t.Fatalf("scaffold scout: %v", err)
	}
	if err := os.WriteFile(agent.AgentConfigPath(home, "scout"), []byte(
		"provider:\n  model_name: scout-model\nmax_turns: 9\n",
	), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "agents", "scout", "soul.md"), []byte("scout prompt"), 0o644); err != nil {
		t.Fatal(err)
	}

	build := &agentRuns{}
	ag, err := build.agent(context.Background(), "scout")
	if err != nil {
		t.Fatalf("build scout agent: %v", err)
	}
	defer func() {
		if err := build.close(); err != nil {
			t.Fatalf("close agent mounts: %v", err)
		}
	}()
	if got := ag.ModelName(); got != "scout-model" {
		t.Fatalf("agent model = %q, want the layer's scout-model", got)
	}
	if got := ag.MaxTurns(); got != 9 {
		t.Fatalf("agent max_turns = %d, want the layer's 9", got)
	}

	again, err := build.agent(context.Background(), "scout")
	if err != nil {
		t.Fatalf("second build: %v", err)
	}
	if again != ag {
		t.Fatal("the factory rebuilt the agent instead of serving the cached one")
	}

	base, err := LoadConfig(resolveConfigPath(""))
	if err != nil {
		t.Fatalf("reload base config: %v", err)
	}
	if base.Provider.ModelName != "daemon-model" || base.MaxTurns != 3 {
		t.Fatalf("base config = %q / %d, want the daemon's own values",
			base.Provider.ModelName, base.MaxTurns)
	}
}

// scoutTestHome lands a temp omega home with the daemon config and one scaffolded agent
// whose layer names its own model, and answers the config file's path.
func scoutTestHome(t *testing.T) (home, configPath string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	t.Setenv("OMEGA_AGENT", "")
	t.Setenv("OMEGA_MODEL", "")
	t.Setenv("OMEGA_DB_PATH", "")
	if err := os.MkdirAll(filepath.Join(home, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	configPath = filepath.Join(home, "config", "config.yaml")
	if err := os.WriteFile(configPath, []byte(
		"provider:\n  type: ollama\n  model_name: daemon-model\n"+
			"max_turns: 3\nserver:\n  port: 8099\n",
	), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "soul.md"), []byte("daemon prompt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := agent.ScaffoldAgent(home, "scout", "probe duty"); err != nil {
		t.Fatalf("scaffold scout: %v", err)
	}
	if err := os.WriteFile(agent.AgentConfigPath(home, "scout"), []byte(
		"provider:\n  model_name: scout-model\nmax_turns: 9\n",
	), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "agents", "scout", "soul.md"), []byte("scout prompt"), 0o644); err != nil {
		t.Fatal(err)
	}
	return home, configPath
}

// TestCronToggledAgentStartsNoCronRunner pins the fence scope: a cron-toggled agent
// mounts cron's capsule, but its runner handle stays unarmed on the per-agent context.
// The daemon's runner already owns every home's crons; a second one would double-fire.
func TestCronToggledAgentStartsNoCronRunner(t *testing.T) {
	scoutTestHome(t)
	if err := os.WriteFile(agent.AgentConfigPath(omegaHome(), "scout"), []byte(
		"provider:\n  model_name: scout-model\nmax_turns: 9\ntoggles: [cron]\n",
	), 0o644); err != nil {
		t.Fatal(err)
	}

	build := &agentRuns{}
	if _, err := build.agent(context.Background(), "scout"); err != nil {
		t.Fatalf("build scout agent: %v", err)
	}
	t.Cleanup(func() {
		if err := build.close(); err != nil {
			t.Errorf("close agent mounts: %v", err)
		}
	})
	run := build.built["scout"]
	if got := run.ctx.Services().Owner("cron"); got != "cron" {
		t.Fatalf("cron service owner = %q, want the mounted cron capsule", got)
	}
	var sawRing, sawCronRunner bool
	for _, h := range run.ctx.RunGroup().Snapshot() {
		if h.Owner == "cron" && h.Name == "runner" {
			sawCronRunner = true
			if h.Started {
				t.Fatal("a cron-toggled agent started cron/runner on its per-agent context - the daemon owns the cron table")
			}
		}
		if h.Owner == "observability" && h.Name == "ring" && h.Started {
			sawRing = true
		}
	}
	if !sawRing {
		t.Fatal("the per-agent observability ring handle did not start")
	}
	if !sawCronRunner {
		t.Fatal("the cron capsule mounted no runner handle to inspect")
	}
}

type capturesBody struct {
	Source   string              `json:"source"`
	Captures []core.ModelCapture `json:"captures"`
	Returned int                 `json:"returned"`
}

// TestScoutCapturesReachTheDeveloperRoute is the end-to-end receipt: a chat of a
// secondary agent runs on the per-agent agent and its record lands in the agent home's
// records file; the developer route on the daemon answers that record under the chat's
// session id, and no other chat leaks into the answer.
func TestScoutCapturesReachTheDeveloperRoute(t *testing.T) {
	home, configPath := scoutTestHome(t)
	ctx := context.Background()

	build := &agentRuns{}
	ag, err := build.agent(ctx, "scout")
	if err != nil {
		t.Fatalf("build scout agent: %v", err)
	}
	t.Cleanup(func() {
		if err := build.close(); err != nil {
			t.Errorf("close agent mounts: %v", err)
		}
	})
	run := build.built["scout"]
	st, ok := run.ctx.Services().Resolve("store").(agent.StoreProvider)
	if !ok || st == nil {
		t.Fatal("the scout context offers no store")
	}
	as, ok := st.(agent.AgentSessionStore)
	if !ok {
		t.Fatal("the scout store cannot create an agent session")
	}
	const sessID = "sess-scout-chat"
	const otherID = "sess-scout-other"
	if err := as.CreateAgentSession(ctx, sessID, "", "", "scout"); err != nil {
		t.Fatalf("create scout session: %v", err)
	}
	if err := as.CreateAgentSession(ctx, otherID, "", "", "scout"); err != nil {
		t.Fatalf("create other scout session: %v", err)
	}
	appender, ok := st.(interface {
		AppendCapture(context.Context, string, core.ModelCapture) error
	})
	if !ok {
		t.Fatal("the scout store cannot append a capture")
	}
	if err := appender.AppendCapture(ctx, otherID, core.ModelCapture{
		ID: "cap-other", Session: otherID, At: core.NowISO(), Status: "ok",
	}); err != nil {
		t.Fatalf("append other chat's capture: %v", err)
	}

	// One real loop turn on the per-agent agent, attributed to the chat.
	prov := testutil.New[agent.Provider]("scout-model",
		core.ResponseChunk{Type: "response_chunk", Content: "scout answer"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	)
	runCtx := agent.WithSessionID(ctx, sessID)
	for range ag.RunWithProvider(runCtx, prov, []core.Message{core.NewUser("hello scout")}, nil) {
	}

	// The per-agent run must leave its durable copy in the agent home's records file:
	// the writer goroutine is the per-agent context's own lifecycle.
	recordsFile := filepath.Join(home, "agents", "scout", "data", "records", sessID+".jsonl")
	deadline := time.Now().Add(30 * time.Second)
	for {
		if _, serr := os.Stat(recordsFile); serr == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the per-agent run wrote no record to %s - the writer goroutine never started", recordsFile)
		}
		time.Sleep(50 * time.Millisecond)
	}

	// The daemon's own mount: its store is the router and its developer capsule serves
	// the panel's read.
	cfg, err := LoadConfig(configPath)
	if err != nil {
		t.Fatalf("load daemon config: %v", err)
	}
	if err := resolveHomePaths(&cfg); err != nil {
		t.Fatalf("resolve home paths: %v", err)
	}
	_, dstore, dlogger, dpctx, dreg, _, _, _, _, _, err := newAgent(cfg, configPath, nil, trustFlags{})
	if err != nil {
		t.Fatalf("mount daemon: %v", err)
	}
	t.Cleanup(func() { _ = agent.DismountAll(dreg, dpctx) })
	if dlogger != nil {
		t.Cleanup(func() { dlogger.Close() })
	}
	if dstore != nil {
		t.Cleanup(func() { _ = dstore.Close() })
	}
	var handler http.HandlerFunc
	for _, rt := range dpctx.ModuleRoutes {
		if rt.Pattern == "GET /developer/captures" {
			handler = rt.Handler
			break
		}
	}
	if handler == nil {
		t.Fatal("the daemon mount registered no developer captures route")
	}
	ask := func(session string) capturesBody {
		t.Helper()
		rec := httptest.NewRecorder()
		handler(rec, httptest.NewRequest(http.MethodGet, "/developer/captures?session="+session, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /developer/captures?session=%s = %d: %s", session, rec.Code, rec.Body.String())
		}
		var body capturesBody
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode captures body: %v", err)
		}
		return body
	}

	deadline = time.Now().Add(30 * time.Second)
	for {
		body := ask(sessID)
		if body.Returned == 1 && len(body.Captures) == 1 && body.Captures[0].Session == sessID {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the developer route never answered the scout chat's record: %+v (home %s)", body, home)
		}
		time.Sleep(50 * time.Millisecond)
	}
	got := ask(sessID)
	if got.Source != "session" {
		t.Fatalf("source = %q, want the chat's durable copy", got.Source)
	}
	for _, c := range got.Captures {
		if c.Session != sessID {
			t.Fatalf("the scout chat's list carried another chat's record: %+v", c)
		}
		if c.ID == "cap-other" {
			t.Fatal("the other chat's record leaked into this chat's list")
		}
	}
	other := ask(otherID)
	if other.Returned != 1 || other.Captures[0].ID != "cap-other" {
		t.Fatalf("other chat's list = %+v, want its own one record", other)
	}
	ghost := ask("sess-ghost")
	if ghost.Returned != 0 {
		t.Fatalf("an unknown session answered %d records, want none", ghost.Returned)
	}
}

// TestAgentRunsReleaseClosesOneHome pins the delete route's one-name release: after
// release, that home's store and log writer are closed and the folder removes on
// Windows, while another cached home stays built.
func TestAgentRunsReleaseClosesOneHome(t *testing.T) {
	home, configPath := scoutTestHome(t)
	if err := os.WriteFile(configPath, []byte(
		"provider:\n  type: ollama\n  model_name: daemon-model\n"+
			"max_turns: 3\nserver:\n  port: 8099\n"+
			"logging:\n  enabled: true\n",
	), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "soul.md"), []byte("daemon prompt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := agent.ScaffoldAgent(home, "pilot", "second duty"); err != nil {
		t.Fatalf("scaffold pilot: %v", err)
	}
	if err := os.WriteFile(agent.AgentConfigPath(home, "pilot"), []byte(
		"provider:\n  model_name: pilot-model\nmax_turns: 4\n",
	), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "agents", "pilot", "soul.md"), []byte("pilot prompt"), 0o644); err != nil {
		t.Fatal(err)
	}

	build := &agentRuns{}
	if _, err := build.agent(context.Background(), "scout"); err != nil {
		t.Fatalf("build scout: %v", err)
	}
	if _, err := build.agent(context.Background(), "pilot"); err != nil {
		t.Fatalf("build pilot: %v", err)
	}
	t.Cleanup(func() {
		if err := build.close(); err != nil {
			t.Errorf("close agent mounts: %v", err)
		}
	})
	// The built scout holds its own store and log writer open.
	for _, rel := range []string{"data/omega.db", "scout.log"} {
		if _, err := os.Stat(filepath.Join(agent.AgentDir(home, "scout"), filepath.FromSlash(rel))); err != nil {
			t.Fatalf("built scout holds no %s: %v", rel, err)
		}
	}

	if err := build.release("scout"); err != nil {
		t.Fatalf("release scout: %v", err)
	}
	if _, ok := build.built["scout"]; ok {
		t.Fatal("release left the scout entry in the cache")
	}
	if _, ok := build.built["pilot"]; !ok {
		t.Fatal("release dropped an unrelated cached agent")
	}
	if err := agent.DeleteAgentHome(home, "scout"); err != nil {
		t.Fatalf("delete scout after release: %v (a handle stayed open)", err)
	}
	if _, err := os.Stat(agent.AgentDir(home, "scout")); !os.IsNotExist(err) {
		t.Fatalf("scout home survived the delete (err = %v)", err)
	}
}

// systemContentOf returns the first system message the provider saw: the prompt the run
// built for it.
func systemContentOf(t *testing.T, msgs []core.Message) string {
	t.Helper()
	for _, m := range msgs {
		if s, ok := m.(core.System); ok {
			return s.Content
		}
	}
	t.Fatal("the provider request carried no system message")
	return ""
}

// TestSecondaryAgentPromptNamesTheAgent pins the prompt a secondary agent receives on the
// chat path: its opening sentence is its own folder name, before its operator prompt. The
// main agent's mount keeps today's opening sentence byte for byte.
func TestSecondaryAgentPromptNamesTheAgent(t *testing.T) {
	_, configPath := scoutTestHome(t)
	ctx := context.Background()

	build := &agentRuns{}
	scout, err := build.agent(ctx, "scout")
	if err != nil {
		t.Fatalf("build scout agent: %v", err)
	}
	t.Cleanup(func() {
		if err := build.close(); err != nil {
			t.Errorf("close agent mounts: %v", err)
		}
	})

	scoutProv := testutil.New[agent.Provider]("scout-model",
		core.ResponseChunk{Type: "response_chunk", Content: "Hi."},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	)
	for range scout.RunWithProvider(ctx, scoutProv, []core.Message{core.NewUser("hi.")}, nil) {
	}
	scoutSys := systemContentOf(t, scoutProv.LastMessages)
	const wantScout = "You are scout, an agent of Endo, running on omega. You are an AI assistant and coding agent."
	if !strings.HasPrefix(scoutSys, wantScout+"\n") {
		t.Fatalf("scout prompt opening = %q, want %q", firstLine(scoutSys), wantScout)
	}
	customAt := strings.Index(scoutSys, "scout prompt")
	if customAt < 0 {
		t.Fatalf("scout prompt missing the soul.md text:\n%s", scoutSys)
	}
	if customAt < len(wantScout) {
		t.Fatalf("scout operator prompt stands before the named sentence:\n%s", scoutSys)
	}

	cfg, err := LoadConfig(configPath)
	if err != nil {
		t.Fatalf("load daemon config: %v", err)
	}
	if err := resolveHomePaths(&cfg); err != nil {
		t.Fatalf("resolve home paths: %v", err)
	}
	mainAg, st, logger, pctx, reg, _, _, _, _, _, err := newAgent(cfg, configPath, nil, trustFlags{})
	if err != nil {
		t.Fatalf("mount daemon: %v", err)
	}
	t.Cleanup(func() {
		_ = agent.DismountAll(reg, pctx)
		if logger != nil {
			logger.Close()
		}
		if st != nil {
			_ = st.Close()
		}
	})
	if got := mainAg.AgentName(); got != "" {
		t.Fatalf("main agent name = %q, want empty", got)
	}
	mainProv := testutil.New[agent.Provider]("daemon-model",
		core.ResponseChunk{Type: "response_chunk", Content: "Hi."},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	)
	for range mainAg.RunWithProvider(ctx, mainProv, []core.Message{core.NewUser("hi.")}, nil) {
	}
	mainSys := systemContentOf(t, mainProv.LastMessages)
	if !strings.HasPrefix(mainSys, "You are an AI coding agent with access to tools.\n") {
		t.Fatalf("main prompt opening = %q, want today's sentence", firstLine(mainSys))
	}
	if strings.Contains(mainSys, "an agent of Endo") {
		t.Fatalf("main prompt claimed a secondary agent name:\n%s", mainSys)
	}
	if !strings.Contains(mainSys, "daemon prompt") {
		t.Fatalf("main prompt missing the soul.md text:\n%s", mainSys)
	}
}

// firstLine returns the opening line of a prompt for failure messages.
func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
