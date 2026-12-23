package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/store"
)

func newAgentsFixture(t *testing.T) (*httptest.Server, *store.Store, string) {
	t.Helper()
	return newAgentsFixtureWithMint(t, nil)
}

// newAgentsFixtureWithMint is newAgentsFixture with the id seam pinned; nil keeps
// agent.NewSessionID.
func newAgentsFixtureWithMint(t *testing.T, mint func() (string, error)) (*httptest.Server, *store.Store, string) {
	t.Helper()
	home := t.TempDir()
	if err := agent.ScaffoldAgent(home, "scout", "probe duty"); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := &core.Context{}
	ctx.ApplyOffer("store", "test", st)
	machine := NewMachine(home, Default())
	machine.SetStoreResolver(func() agent.StoreProvider { return st })
	ar := &agentRoutes{home: home, ctx: ctx, machine: machine, newSessionID: mint}
	mux := http.NewServeMux()
	for _, row := range ar.registrationRows() {
		mux.HandleFunc(row.pattern, row.handler)
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, st, home
}

func getJSON(t *testing.T, url string) (int, []byte) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, body
}

func postAny(t *testing.T, url string, payload any) (int, error) {
	t.Helper()
	data, err := json.Marshal(payload)
	if err != nil {
		return 0, err
	}
	res, err := http.Post(url, "application/json", bytes.NewReader(data))
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	return res.StatusCode, nil
}

func putAny(t *testing.T, url string, payload any) (int, string) {
	t.Helper()
	data, err := json.Marshal(payload)
	if err != nil {
		return 0, err.Error()
	}
	req, err := http.NewRequest(http.MethodPut, url, bytes.NewReader(data))
	if err != nil {
		return 0, err.Error()
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err.Error()
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	return res.StatusCode, string(body)
}

func TestAgentsListEndpoint(t *testing.T) {
	srv, _, _ := newAgentsFixture(t)
	code, body := getJSON(t, srv.URL+"/agents")
	if code != http.StatusOK {
		t.Fatalf("status %d: %s", code, body)
	}
	var profiles []agent.Profile
	if err := json.Unmarshal(body, &profiles); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(profiles) != 2 {
		t.Fatalf("profiles = %d, want default+scout", len(profiles))
	}
	if profiles[0].Name != agent.DefaultAgentName || profiles[1].Name != "scout" {
		t.Errorf("order = %v, want default first, then scout", profiles)
	}
	if profiles[1].Description != "probe duty" {
		t.Errorf("scout description = %q", profiles[1].Description)
	}
	for _, p := range profiles {
		if p.MemorySize != 0 {
			t.Errorf("%s carries phantom memory %d", p.Name, p.MemorySize)
		}
	}
}

func TestScaffoldEndpoint(t *testing.T) {
	srv, _, home := newAgentsFixture(t)
	res, _ := postAny(t, srv.URL+"/agents", map[string]any{"name": "writer", "description": "docs agent"})
	if res != http.StatusCreated {
		t.Fatalf("scaffold status = %d", res)
	}
	if _, err := os.Stat(filepath.Join(home, "agents", "writer", "config", "config.yaml")); err != nil {
		t.Fatalf("scaffold dir missing: %v", err)
	}
	// duplicate: 409.
	if res, _ := postAny(t, srv.URL+"/agents", map[string]any{"name": "writer"}); res != http.StatusConflict {
		t.Errorf("duplicate scaffold status = %d, want 409", res)
	}
	// hostile name: 409 too (the scaffold error), never a write.
	if res, _ := postAny(t, srv.URL+"/agents", map[string]any{"name": "../evil"}); res != http.StatusConflict {
		t.Errorf("hostile name status = %d, want 4xx", res)
	}
}

func TestCloneEndpoint(t *testing.T) {
	srv, st, home := newAgentsFixture(t)
	ctx := context.Background()
	if err := st.CreateAgentSession(ctx, "scout-sess", "", "probe", "scout"); err != nil {
		t.Fatal(err)
	}
	scoutData := filepath.Join(agent.AgentDir(home, "scout"), "data")
	if err := os.MkdirAll(scoutData, 0o755); err != nil {
		t.Fatal(err)
	}
	src, err := store.Open(filepath.Join(scoutData, "omega.db"))
	if err != nil {
		t.Fatalf("open source store: %v", err)
	}
	if err := src.CreateAgentSession(ctx, "scout-sess", "", "probe", "scout"); err != nil {
		t.Fatal(err)
	}
	if err := src.AppendMessage(ctx, "scout-sess", core.NewUser("wake prompt")); err != nil {
		t.Fatal(err)
	}
	if err := src.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agent.AgentDir(home, "scout"), "memory.md"), []byte("scout memory"), 0o644); err != nil {
		t.Fatal(err)
	}
	skillDir := filepath.Join(agent.AgentDir(home, "scout"), "skills", "alpha")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# alpha"), 0o644); err != nil {
		t.Fatal(err)
	}

	if res, err := postAny(t, srv.URL+"/agents", map[string]any{
		"name": "probe", "inherit_from": "scout",
	}); err != nil || res != http.StatusCreated {
		t.Fatalf("clone status = %d (%v), want 201", res, err)
	}
	for _, want := range []string{"config/config.yaml", "memory.md", filepath.Join("skills", "alpha", "SKILL.md"), filepath.Join("data", "omega.db")} {
		if _, err := os.Stat(filepath.Join(agent.AgentDir(home, "probe"), want)); err != nil {
			t.Errorf("clone missing %s: %v", want, err)
		}
	}
	// The copied rows read as the CLONE's sessions.
	sessions, err := os.ReadFile(filepath.Join(agent.AgentDir(home, "probe"), "data", "omega.db"))
	if err != nil || len(sessions) == 0 {
		t.Fatalf("cloned store unreadable: %v", err)
	}
	code, body := getJSON(t, srv.URL+"/agents/probe/sessions")
	if code != http.StatusOK {
		t.Fatalf("clone sessions status = %d: %s", code, body)
	}
	if !strings.Contains(string(body), "scout-sess") {
		t.Errorf("the cloned session never arrived under the clone: %s", body)
	}
	// cloning a ghost source is the 409 lane, never a half-built home.
	if res, _ := postAny(t, srv.URL+"/agents", map[string]any{"name": "nope", "inherit_from": "ghost"}); res != http.StatusConflict {
		t.Errorf("ghost source status = %d, want 409", res)
	}
}

// TestCloneEndpointRetagFailureLeavesNoPhantom: a copy that lands and then fails to
// re-tag its rows must not leave a registered folder
// behind - the source's rows would read as the source's session AND the roster would
// list an agent nobody finished creating.
func TestCloneEndpointRetagFailureLeavesNoPhantom(t *testing.T) {
	srv, _, home := newAgentsFixture(t)
	prev := retagAgentSessions
	retagAgentSessions = func(string, string, ...string) error {
		return io.ErrUnexpectedEOF
	}
	t.Cleanup(func() { retagAgentSessions = prev })

	res, err := postAny(t, srv.URL+"/agents", map[string]any{"name": "probe", "inherit_from": "scout"})
	if err != nil {
		t.Fatal(err)
	}
	if res != http.StatusInternalServerError {
		t.Errorf("re-tag failure status = %d, want 500", res)
	}
	if _, statErr := os.Stat(agent.AgentDir(home, "probe")); !os.IsNotExist(statErr) {
		t.Errorf("a failed clone left a registered phantom agent (%v)", statErr)
	}
	retagAgentSessions = prev
	if res, _ := postAny(t, srv.URL+"/agents", map[string]any{"name": "probe", "inherit_from": "scout"}); res != http.StatusCreated {
		t.Errorf("retry after the failed clone = %d, want 201", res)
	}
}

func TestAgentDetailEndpoint(t *testing.T) {
	srv, _, _ := newAgentsFixture(t)
	code, body := getJSON(t, srv.URL+"/agents/scout")
	if code != http.StatusOK {
		t.Fatalf("status %d: %s", code, body)
	}
	var p agent.Profile
	if err := json.Unmarshal(body, &p); err != nil {
		t.Fatal(err)
	}
	if p.Name != "scout" {
		t.Errorf("detail name = %q", p.Name)
	}
	if code, _ := getJSON(t, srv.URL+"/agents/ghost"); code != http.StatusNotFound {
		t.Errorf("ghost status = %d, want 404", code)
	}
}

func TestAgentSessionsEndpoint(t *testing.T) {
	srv, st, _ := newAgentsFixture(t)

	res, err := postAny(t, srv.URL+"/agents/scout/sessions", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if res != http.StatusCreated {
		t.Fatalf("create session status = %d", res)
	}

	code, body := getJSON(t, srv.URL+"/agents/scout/sessions")
	if code != http.StatusOK {
		t.Fatalf("scout sessions status %d", code)
	}
	var sessions []core.Session
	if err := json.Unmarshal(body, &sessions); err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 1 || sessions[0].Agent != "scout" {
		t.Fatalf("scout sessions = %+v", sessions)
	}

	// THE list-scoping law: the default list never shows it.
	def, err := st.ListSessions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(def) != 0 {
		t.Errorf("default list leaked scout sessions: %v", def)
	}

	if res, _ := postAny(t, srv.URL+"/agents/ghost/sessions", map[string]any{}); res != http.StatusNotFound {
		t.Errorf("ghost create status = %d, want 404", res)
	}
}

// TestAgentSessionCreateKeepsBothListsHonest pins the visibility rule
// on POST /agents/{name}/sessions: a session created AS the default agent
// is the maintainer's own conversation and keeps its sidebar row; a
// session created AS a named agent lands in that home's own store, which
// the sidebar never reads. No row from this door is machinery-owned - the
// canonical chat has its own door. The pin reds if the default branch ever
// seeds the canonical (listed = 0) bit: that erases a conversation from
// the list the human started it in.
func TestAgentSessionCreateKeepsBothListsHonest(t *testing.T) {
	srv, st, _ := newAgentsFixture(t)
	ctx := context.Background()

	if res, err := postAny(t, srv.URL+"/agents/"+agent.DefaultAgentName+"/sessions",
		map[string]any{"id": "main-owned"}); err != nil || res != http.StatusCreated {
		t.Fatalf("create default-agent session: status %d err %v", res, err)
	}
	rows, err := st.ListSessions(ctx)
	if err != nil {
		t.Fatalf("list main sessions: %v", err)
	}
	var found *core.Session
	for i := range rows {
		if rows[i].ID == "main-owned" {
			found = &rows[i]
		}
	}
	if found == nil {
		t.Fatalf("the default-agent create left the human's own list: %+v", rows)
	}
	if found.MachineOwned {
		t.Error("the default-agent create is machine-owned - it would vanish from the maintainer's own sessions list")
	}
	if found.Agent != agent.DefaultAgentName {
		t.Errorf("agent = %q, want the %q binding", found.Agent, agent.DefaultAgentName)
	}

	// The named-agent branch stays out of the main list: that row is the
	// roster's inspection material, never a sidebar row.
	if res, err := postAny(t, srv.URL+"/agents/scout/sessions",
		map[string]any{"id": "scout-owned"}); err != nil || res != http.StatusCreated {
		t.Fatalf("create scout session: status %d err %v", res, err)
	}
	rows, err = st.ListSessions(ctx)
	if err != nil {
		t.Fatalf("list main sessions: %v", err)
	}
	for _, sess := range rows {
		if sess.ID == "scout-owned" {
			t.Fatalf("a named agent's session entered the human's list: %+v", sess)
		}
	}
}

// TestAgentSessionCreateMintFailure: the roster's create mints the id at a
// store-writing trust boundary, so a mint error answers 500 and writes no row -
// a silent timestamp fallback would hand the store a predictable id.
func TestAgentSessionCreateMintFailure(t *testing.T) {
	srv, st, _ := newAgentsFixtureWithMint(t, func() (string, error) {
		return "", errors.New("entropy source failed")
	})
	res, err := postAny(t, srv.URL+"/agents/"+agent.DefaultAgentName+"/sessions", map[string]any{})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	if res != http.StatusInternalServerError {
		t.Fatalf("mint failure status = %d, want 500", res)
	}
	rows, err := st.ListSessions(context.Background())
	if err != nil {
		t.Fatalf("list sessions: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("mint failure wrote %d row(s): %+v", len(rows), rows)
	}
}

// TestAgentSessionsEmptyListEmitsArray pins the list contract: a freshly scaffolded
// agent has zero sessions, the store returns a nil slice, and the endpoint must still
// answer literal [] with 200 - the webui session read crashes on a null.length body.
func TestAgentSessionsEmptyListEmitsArray(t *testing.T) {
	srv, _, _ := newAgentsFixture(t)
	code, body := getJSON(t, srv.URL+"/agents/scout/sessions")
	if code != http.StatusOK {
		t.Fatalf("scout sessions status %d", code)
	}
	if string(body) != "[]\n" {
		t.Fatalf("empty agent sessions body = %q, want \"[]\" (null crashes the webui render)", body)
	}
}

func TestAgentsListCarriesSessionCounts(t *testing.T) {
	srv, _, _ := newAgentsFixture(t)
	if res, err := postAny(t, srv.URL+"/agents/scout/sessions", map[string]any{}); err != nil || res != 201 {
		t.Fatalf("create session: %d %v", res, err)
	}
	_, body := getJSON(t, srv.URL+"/agents")
	var profiles []struct {
		Name         string `json:"name"`
		SessionCount int    `json:"session_count"`
	}
	if err := json.Unmarshal(body, &profiles); err != nil {
		t.Fatal(err)
	}
	var scoutCount int
	for _, p := range profiles {
		if p.Name == "scout" {
			scoutCount = p.SessionCount
		}
	}
	if scoutCount != 1 {
		t.Errorf("scout session_count = %d, want 1", scoutCount)
	}
}

func TestAgentSessionCountSkipsCronChats(t *testing.T) {
	got := countHumanSessions([]core.Session{
		{ID: "cron-1", Label: "cron:backup"},
		{ID: "cron-2", Label: "cron:nightly"},
		{ID: "chat-1", Label: "deploy notes"},
		{ID: "chat-2"},
	})
	if got != 2 {
		t.Fatalf("countHumanSessions = %d, want 2 (cron-labelled chats do not count)", got)
	}
}

func TestAgentUpdateEndpoint(t *testing.T) {
	srv, _, home := newAgentsFixture(t)
	seedHostProviders(t, home)

	if res, _ := putAny(t, srv.URL+"/agents/scout", map[string]any{
		"description":       "night watch",
		"model_name":        "claude-4",
		"provider_instance": "work",
	}); res != http.StatusOK {
		t.Fatalf("update status = %d", res)
	}
	code, body := getJSON(t, srv.URL+"/agents/scout")
	if code != http.StatusOK {
		t.Fatalf("re-read status %d: %s", code, body)
	}
	var p agent.Profile
	if err := json.Unmarshal(body, &p); err != nil {
		t.Fatal(err)
	}
	if p.Description != "night watch" || p.ModelName != "claude-4" || p.ProviderInstance != "work" {
		t.Fatalf("after update: %+v", p)
	}

	// nil fields untouched: an empty update is an honest no-op.
	if res, _ := putAny(t, srv.URL+"/agents/scout", map[string]any{}); res != http.StatusOK {
		t.Errorf("empty update status = %d", res)
	}
	if _, body := getJSON(t, srv.URL+"/agents/scout"); len(body) == 0 {
		t.Errorf("empty update broke the profile")
	}

	// the DEFAULT agent: this capsule route serves agent homes; the default agent's form
	// save rides the settings path in the shell (PUT /agents/default), and a direct call
	// here reaches the layer writer, which refuses the home config itself.
	if res, body := putAny(t, srv.URL+"/agents/default", map[string]any{"description": "x"}); res != http.StatusConflict {
		t.Fatalf("default update status = %d (%s), want the layer writer's refusal", res, body)
	}
	if res, _ := putAny(t, srv.URL+"/agents/ghost", map[string]any{"description": "x"}); res != http.StatusNotFound {
		t.Errorf("ghost update status = %d, want 404", res)
	}
	for _, retired := range []string{"provider_type", "host", "api_key"} {
		res, body := putAny(t, srv.URL+"/agents/scout", map[string]any{retired: "x"})
		if res != http.StatusBadRequest {
			t.Errorf("%s status = %d (%s), want 400", retired, res, body)
		}
	}
	if res, body := putAny(t, srv.URL+"/agents/scout", map[string]any{"provider_instance": "nope"}); res != http.StatusBadRequest {
		t.Errorf("unknown instance status = %d (%s), want 400", res, body)
	}
}

func seedHostProviders(t *testing.T, home string) {
	t.Helper()
	body := "provider:\n  type: ollama\n  model_name: glm\nproviders:\n  work:\n    type: openai\n    host: http://localhost:9000\n    api_key: sk-test\n"
	if err := os.MkdirAll(filepath.Join(home, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "config", "config.yaml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAgentUpdateEndpointMaxTurns(t *testing.T) {
	srv, _, home := newAgentsFixture(t)

	if res, body := putAny(t, srv.URL+"/agents/scout", map[string]any{"max_turns": 42}); res != http.StatusOK {
		t.Fatalf("max_turns update status = %d (%s)", res, body)
	}
	lay, err := agent.ReadAgentConfigLayer(home, "scout")
	if err != nil {
		t.Fatal(err)
	}
	if lay.MaxTurns == nil || *lay.MaxTurns != 42 {
		t.Fatalf("layer max_turns = %v, want 42", lay.MaxTurns)
	}
	body, err := os.ReadFile(agent.AgentConfigPath(home, "scout"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "max_turns: 42") {
		t.Fatalf("layer file:\n%s", body)
	}

	if res, body := putAny(t, srv.URL+"/agents/scout", map[string]any{"max_turns": 0}); res != http.StatusOK {
		t.Fatalf("max_turns 0 status = %d (%s)", res, body)
	}
	lay, err = agent.ReadAgentConfigLayer(home, "scout")
	if err != nil {
		t.Fatal(err)
	}
	if lay.MaxTurns == nil || *lay.MaxTurns != 0 {
		t.Fatalf("layer max_turns = %v, want the explicit 0", lay.MaxTurns)
	}

	// Refusals: negative (config.go's floor) and a string (the wire
	// says JSON number - "42" must never reach the layer).
	if res, body := putAny(t, srv.URL+"/agents/scout", map[string]any{"max_turns": -1}); res != http.StatusBadRequest {
		t.Errorf("negative max_turns status = %d (%s), want 400", res, body)
	}
	if res, body := putAny(t, srv.URL+"/agents/scout", map[string]any{"max_turns": "42"}); res != http.StatusBadRequest {
		t.Errorf("string max_turns status = %d (%s), want 400", res, body)
	}
}

func TestAgentUpdateEndpointUnset(t *testing.T) {
	srv, _, home := newAgentsFixture(t)

	if res, body := putAny(t, srv.URL+"/agents/scout", map[string]any{
		"system_prompt":     "be terse",
		"max_turns":         42,
		"model_name":        "claude-4",
		"provider_instance": agent.DefaultProviderInstance,
	}); res != http.StatusOK {
		t.Fatalf("seed update status = %d (%s)", res, body)
	}

	if res, body := putAny(t, srv.URL+"/agents/scout", map[string]any{
		"unset": []string{"system_prompt", "max_turns"},
	}); res != http.StatusOK {
		t.Fatalf("unset status = %d (%s)", res, body)
	}
	lay, err := agent.ReadAgentConfigLayer(home, "scout")
	if err != nil {
		t.Fatal(err)
	}
	if lay.SystemPrompt.Set || lay.MaxTurns != nil {
		t.Fatalf("after unset the layer still overrides: %+v", lay)
	}
	if !lay.ModelName.Set || lay.ModelName.Value != "claude-4" {
		t.Fatalf("provider.model_name was not left alone: %+v", lay.ModelName)
	}

	if res, body := putAny(t, srv.URL+"/agents/scout", map[string]any{
		"unset": []string{"provider.model_name"},
	}); res != http.StatusOK {
		t.Fatalf("unset model_name status = %d (%s)", res, body)
	}
	lay, err = agent.ReadAgentConfigLayer(home, "scout")
	if err != nil {
		t.Fatal(err)
	}
	if lay.ModelName.Set {
		t.Fatalf("model_name still overridden after its unset: %+v", lay.ModelName)
	}
	if !lay.ProviderInstance.Set || lay.ProviderInstance.Value != agent.DefaultProviderInstance {
		t.Fatalf("provider.instance was collateral damage: %+v", lay.ProviderInstance)
	}

	for name, payload := range map[string]map[string]any{
		"unknown unset name":           {"unset": []string{"provider.model"}},
		"group name is not a knob":     {"unset": []string{"provider"}},
		"set and unset in one request": {"system_prompt": "x", "unset": []string{"system_prompt"}},
		"masked api_key":               {"api_key": agent.MaskedSecretPlaceholder},
	} {
		if res, body := putAny(t, srv.URL+"/agents/scout", payload); res != http.StatusBadRequest {
			t.Errorf("%s: status = %d (%s), want 400", name, res, body)
		}
	}

	// The default agent's layer write stays refused here whatever the body: its form save
	// is the settings door in the shell, never this capsule's layer writer.
	if res, body := putAny(t, srv.URL+"/agents/default", map[string]any{"unset": []string{"max_turns"}}); res != http.StatusConflict {
		t.Errorf("default agent unset status = %d (%s), want 409", res, body)
	}
}

// TestAgentsRosterCanonicalChat pins the field the Agents tab binds a chat to: every
// roster row carries the agent's CANONICAL chat - one stable conversation, never the
// most recent session - and the DEFAULT (main) agent rides the same roster with
// Wake clear. A home with no live canonical omits the field: the click mints one,
// so the absence never makes a row unclickable.
func TestAgentsRosterCanonicalChat(t *testing.T) {
	srv, st, home := newAgentsFixture(t)

	// The store that OWNS scout's sessions: the agent home's own db (per-agent data
	// isolation - the daemon's store never holds them after the boot migration).
	scoutStore, err := store.Open(filepath.Join(home, "agents", "scout", "data", "omega.db"))
	if err != nil {
		t.Fatalf("open scout store: %v", err)
	}
	t.Cleanup(func() { scoutStore.Close() })

	type row struct {
		Name         string `json:"name"`
		SessionCount int    `json:"session_count"`
		Canonical    string `json:"canonical_session_id"`
		LastReport   string `json:"last_report"`
		LastReportAt string `json:"last_report_at"`
		Wake         bool   `json:"wake"`
	}
	roster := func() map[string]row {
		t.Helper()
		code, body := getJSON(t, srv.URL+"/agents")
		if code != http.StatusOK {
			t.Fatalf("roster status %d: %s", code, body)
		}
		var rows []row
		if err := json.Unmarshal(body, &rows); err != nil {
			t.Fatalf("decode: %v", err)
		}
		out := make(map[string]row, len(rows))
		for _, r := range rows {
			out[r.Name] = r
		}
		return out
	}
	mint := func(name string) (int, row) {
		t.Helper()
		res, err := http.Post(srv.URL+"/agents/"+name+"/canonical", "application/json", nil)
		if err != nil {
			t.Fatalf("POST canonical %s: %v", name, err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		var one row
		_ = json.Unmarshal(body, &one)
		return res.StatusCode, one
	}

	first := roster()
	main, ok := first[agent.DefaultAgentName]
	if !ok {
		t.Fatalf("default agent missing from the roster: %+v", first)
	}
	if main.Wake {
		t.Errorf("default wake = true, want false - Wake marks a WAKE home; the main marker is the name (the webui's DefaultAgentName)")
	}
	if scout := first["scout"]; !scout.Wake {
		t.Errorf("scout wake = false, want true (an agents/<name> wake home)")
	}
	if main.Canonical != "" {
		t.Errorf("default canonical = %q before any mint, want empty", main.Canonical)
	}
	if scout := first["scout"]; scout.Canonical != "" {
		t.Errorf("scout canonical = %q with no canonical chat, want empty", scout.Canonical)
	}

	// The click MINTS on a home that holds none.
	if code, _ := mint("scout"); code != http.StatusOK {
		t.Fatalf("mint scout canonical status %d, want 200", code)
	}
	minted := roster()["scout"].Canonical
	if minted != "scout-canonical" {
		t.Fatalf("scout canonical = %q, want scout-canonical (the seeded stable id)", minted)
	}
	// .and a second click opens the SAME conversation: no re-mint.
	if code, _ := mint("scout"); code != http.StatusOK {
		t.Fatalf("second mint status %d, want 200", code)
	}
	if again := roster()["scout"].Canonical; again != minted {
		t.Errorf("canonical moved on a second click: %q -> %q", minted, again)
	}

	ctx := context.Background()
	if err := scoutStore.CreateAgentSession(ctx, "sess-run", "", "", "scout"); err != nil {
		t.Fatal(err)
	}
	if err := scoutStore.UpdateSession(ctx, "sess-run", "worker run"); err != nil {
		t.Fatal(err)
	}
	if got := roster()["scout"].Canonical; got != minted {
		t.Fatalf("canonical = %q after a worker run, want %q (most-recent is dead as a rule)", got, minted)
	}

	if err := scoutStore.AppendMessage(ctx, minted, core.NewAssistant("patrol complete,\n0 anomalies")); err != nil {
		t.Fatal(err)
	}
	scout := roster()["scout"]
	if scout.LastReport != "patrol complete, 0 anomalies" {
		t.Errorf("last_report = %q, want the reply collapsed to ONE line", scout.LastReport)
	}
	if scout.LastReportAt == "" {
		t.Error("last_report_at is empty - the preview line carries no age")
	}

	// ARCHIVE = RETIRE: the retired canonical leaves the roster and the next click mints.
	if err := scoutStore.SetSessionArchived(ctx, minted, true); err != nil {
		t.Fatal(err)
	}
	if got := roster()["scout"].Canonical; got != "" {
		t.Fatalf("canonical = %q after archiving it, want empty (the roster never resurrects a retired chat)", got)
	}
	if code, _ := mint("scout"); code != http.StatusOK {
		t.Fatalf("mint after retire status %d, want 200", code)
	}
	if got := roster()["scout"].Canonical; got != "scout-canonical-2" {
		t.Errorf("canonical after retire = %q, want scout-canonical-2", got)
	}
	old, err := scoutStore.GetSession(ctx, minted)
	if err != nil {
		t.Fatalf("retired row: %v", err)
	}
	if !old.Archived {
		t.Error("the retired canonical is not archived - retire means it stays archived")
	}

	// The main agent binds too - and its canonical is MACHINERY-owned, so it never joins.
	if code, _ := mint(agent.DefaultAgentName); code != http.StatusOK {
		t.Fatalf("mint main canonical status %d, want 200", code)
	}
	if got := roster()[agent.DefaultAgentName].Canonical; got != CanonicalSessionID {
		t.Errorf("default canonical = %q, want the bare id", got)
	}
	if err := st.CreateSession(ctx, "sess-main", "", ""); err != nil {
		t.Fatal(err)
	}
	listed, err := st.ListSessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, sess := range listed {
		if sess.ID == CanonicalSessionID {
			t.Error("main's canonical chat is in the human's session list - the roster's chat must stay out of it")
		}
	}
	if got := roster()[agent.DefaultAgentName].Canonical; got != CanonicalSessionID {
		t.Errorf("default canonical moved when a human session landed: got %q", got)
	}

	// GET /agents/{name} answers the same row shape.
	code, body := getJSON(t, srv.URL+"/agents/scout")
	if code != http.StatusOK {
		t.Fatalf("detail status %d: %s", code, body)
	}
	var one row
	if err := json.Unmarshal(body, &one); err != nil {
		t.Fatal(err)
	}
	if one.Canonical != "scout-canonical-2" {
		t.Errorf("detail canonical = %q, want scout-canonical-2", one.Canonical)
	}
}

// TestCreateHomeSeedsTheRosterCanonical pins the seed on the path a real agent takes.
func TestCreateHomeSeedsTheRosterCanonical(t *testing.T) {
	home := t.TempDir()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := &core.Context{}
	ctx.ApplyOffer("store", "test", st)
	machine := NewMachine(home, Default())
	machine.SetStoreResolver(func() agent.StoreProvider { return st })
	mux := http.NewServeMux()
	mux.HandleFunc("POST /agents/wake", createHandler(machine))
	mux.HandleFunc("/agents", (&agentRoutes{home: home, ctx: ctx, machine: machine}).handleAgents)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	res, err := http.Post(srv.URL+"/agents/wake", "application/json",
		strings.NewReader(`{"name":"runner","directive":"watch the door","schedule":"*/5 * * * *"}`))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("create status %d: %s", res.StatusCode, body)
	}

	code, rosterBody := getJSON(t, srv.URL+"/agents")
	if code != http.StatusOK {
		t.Fatalf("roster status %d: %s", code, rosterBody)
	}
	var rows []struct {
		Name      string `json:"name"`
		Canonical string `json:"canonical_session_id"`
	}
	if err := json.Unmarshal(rosterBody, &rows); err != nil {
		t.Fatalf("decode roster: %v", err)
	}
	found := false
	for _, row := range rows {
		if row.Name != "runner" {
			continue
		}
		found = true
		if row.Canonical != "runner-canonical" {
			t.Errorf("runner canonical = %q, want the seeded runner-canonical", row.Canonical)
		}
	}
	if !found {
		t.Fatalf("created agent missing from the roster: %s", rosterBody)
	}

	ast, err := store.Open(filepath.Join(agent.AgentDir(home, "runner"), "data", "omega.db"))
	if err != nil {
		t.Fatalf("runner store: %v", err)
	}
	defer ast.Close()
	row, err := ast.GetSession(context.Background(), "runner-canonical")
	if err != nil {
		t.Fatalf("seeded canonical: %v", err)
	}
	if !row.MachineOwned {
		t.Error("the created agent's chat is not machine-owned - /new would fork it instead of compacting it")
	}
	if sessions, err := ast.ListSessions(context.Background()); err != nil || len(sessions) != 0 {
		t.Errorf("created agent's store lists %d sessions, %v - its chat belongs to the roster, not the sidebar", len(sessions), err)
	}
}

func TestAgentsDeleteRemovesTheWholeHome(t *testing.T) {
	srv, _, home := newAgentsFixture(t)
	// two sessions in the agent's OWN store, the rows the delete takes
	for i := 0; i < 2; i++ {
		if res, err := postAny(t, srv.URL+"/agents/scout/sessions", map[string]any{}); err != nil || res != http.StatusCreated {
			t.Fatalf("seed session %d = %d, %v", i, res, err)
		}
	}
	req, err := http.NewRequest(http.MethodDelete, srv.URL+"/agents/scout", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	if res.StatusCode != http.StatusOK {
		t.Fatalf("delete scout = %d: %s", res.StatusCode, body)
	}
	var receipt struct {
		Deleted  string `json:"deleted"`
		Sessions int    `json:"sessions"`
	}
	if err := json.Unmarshal(body, &receipt); err != nil {
		t.Fatalf("decode receipt %s: %v", body, err)
	}
	if receipt.Deleted != "scout" || receipt.Sessions != 2 {
		t.Fatalf("receipt = %+v, want {scout 2}", receipt)
	}
	// The home is gone and the roster no longer lists it - no orphan row.
	if _, err := os.Stat(agent.AgentDir(home, "scout")); !os.IsNotExist(err) {
		t.Fatalf("the agent home survived the DELETE (stat err = %v)", err)
	}
	code, roster := getJSON(t, srv.URL+"/agents")
	if code != http.StatusOK {
		t.Fatalf("roster after delete = %d", code)
	}
	if strings.Contains(string(roster), `"scout"`) {
		t.Fatalf("the deleted agent still rides the roster: %s", roster)
	}
	// Refusals: the main agent's home is the daemon's home (409), a second delete.
	del := func(name string) int {
		req, err := http.NewRequest(http.MethodDelete, srv.URL+"/agents/"+name, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		return res.StatusCode
	}
	if got := del("default"); got != http.StatusConflict {
		t.Fatalf("delete default = %d, want 409", got)
	}
	if got := del("scout"); got != http.StatusNotFound {
		t.Fatalf("delete of an already-deleted agent = %d, want 404", got)
	}
}

// forgetRecorder is a store that remembers the delete verb's release call. The routing
// handle is what locks an agent home's files, so the delete verb must release it before
// removing the directory - asserted here without depending on the host's file locking.
type forgetRecorder struct {
	*store.Store
	forgot []string
}

func (f *forgetRecorder) ForgetHome(name string) bool {
	f.forgot = append(f.forgot, name)
	return true
}

func TestAgentsDeleteReleasesTheHomeHandle(t *testing.T) {
	home := t.TempDir()
	if err := agent.ScaffoldAgent(home, "scout", "probe duty"); err != nil {
		t.Fatal(err)
	}
	inner, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { inner.Close() })
	rec := &forgetRecorder{Store: inner}
	ctx := &core.Context{}
	ctx.ApplyOffer("store", "test", rec)
	mux := http.NewServeMux()
	for _, row := range (&agentRoutes{home: home, ctx: ctx}).registrationRows() {
		mux.HandleFunc(row.pattern, row.handler)
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	req, err := http.NewRequest(http.MethodDelete, srv.URL+"/agents/scout", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("delete scout = %d", res.StatusCode)
	}
	if len(rec.forgot) != 1 || rec.forgot[0] != "scout" {
		t.Fatalf("ForgetHome calls = %v, want [scout] (the delete must release the home's store handle first)", rec.forgot)
	}
	if _, err := os.Stat(agent.AgentDir(home, "scout")); !os.IsNotExist(err) {
		t.Fatalf("the agent home survived the DELETE (stat err = %v)", err)
	}
}

// TestAgentUpdateEndpointModeAndSwitches pins the mode and per-feature switches on the
// agents API: PUT writes them, the roster row carries them with the feature names, and
// an invalid mode or unknown feature is refused without touching the layer.
func TestAgentUpdateEndpointModeAndSwitches(t *testing.T) {
	srv, _, home := newAgentsFixture(t)
	seedHostProviders(t, home)

	if res, body := putAny(t, srv.URL+"/agents/scout", map[string]any{
		"mode":     "one-tool",
		"switches": map[string]bool{"the board": false},
	}); res != http.StatusOK {
		t.Fatalf("mode/switches update status = %d (%s)", res, body)
	}
	code, body := getJSON(t, srv.URL+"/agents/scout")
	if code != http.StatusOK {
		t.Fatalf("re-read status %d: %s", code, body)
	}
	var p agent.Profile
	if err := json.Unmarshal(body, &p); err != nil {
		t.Fatal(err)
	}
	if p.Mode != "one-tool" {
		t.Errorf("profile mode = %q, want one-tool", p.Mode)
	}
	if on, ok := p.Switches["the board"]; !ok || on {
		t.Errorf("profile switches = %v, want the board off", p.Switches)
	}
	hasFeatures := false
	for _, name := range p.Features {
		if name == "the board" {
			hasFeatures = true
		}
	}
	if !hasFeatures {
		t.Errorf("roster row features = %v, want the board listed", p.Features)
	}

	// The roster list carries the same data.
	code, listBody := getJSON(t, srv.URL+"/agents")
	if code != http.StatusOK {
		t.Fatalf("roster status %d: %s", code, listBody)
	}
	var rows []agent.Profile
	if err := json.Unmarshal(listBody, &rows); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range rows {
		if row.Name != "scout" {
			continue
		}
		found = true
		if row.Mode != "one-tool" || row.Switches["the board"] {
			t.Errorf("roster row = mode %q switches %v", row.Mode, row.Switches)
		}
	}
	if !found {
		t.Fatal("roster list has no scout row")
	}

	before, err := os.ReadFile(agent.AgentConfigPath(home, "scout"))
	if err != nil {
		t.Fatal(err)
	}
	if res, body := putAny(t, srv.URL+"/agents/scout", map[string]any{"mode": "bogus"}); res != http.StatusBadRequest {
		t.Errorf("invalid mode status = %d (%s), want 400", res, body)
	}
	if res, body := putAny(t, srv.URL+"/agents/scout", map[string]any{"switches": map[string]bool{"no such feature": true}}); res != http.StatusBadRequest {
		t.Errorf("unknown feature status = %d (%s), want 400", res, body)
	}
	after, err := os.ReadFile(agent.AgentConfigPath(home, "scout"))
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Errorf("a refused PUT changed the layer:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// TestAgentCreateEndpointCarriesModeAndSwitches pins the create-time definition fields on
// POST /agents: a create writes mode, feature switches and model through the same layer
// PUT writes; an invalid mode or an unknown feature is refused before a home exists; and
// the old create body (name + description only) still works unchanged.
func TestAgentCreateEndpointCarriesModeAndSwitches(t *testing.T) {
	srv, _, home := newAgentsFixture(t)
	seedHostProviders(t, home)

	if code, err := postAny(t, srv.URL+"/agents", map[string]any{
		"name":        "pilot",
		"description": "one tool",
		"model_name":  "glm-5.3",
		"mode":        "one-tool",
		"switches":    map[string]bool{"the board": false},
	}); code != http.StatusCreated {
		t.Fatalf("create with mode status = %d (%v)", code, err)
	}
	p, err := agent.LoadProfile(home, "pilot")
	if err != nil {
		t.Fatal(err)
	}
	if p.Mode != agent.ModeOneTool {
		t.Errorf("created mode = %q, want one-tool", p.Mode)
	}
	if p.ModelName != "glm-5.3" {
		t.Errorf("created model_name = %q", p.ModelName)
	}
	if on, ok := p.Switches["the board"]; !ok || on {
		t.Errorf("created switches = %v, want the board off", p.Switches)
	}
	if p.Description != "one tool" {
		t.Errorf("created description = %q", p.Description)
	}

	// The old body still creates an agent that reads normal with every feature on.
	if code, err := postAny(t, srv.URL+"/agents", map[string]any{"name": "plain", "description": "compat"}); code != http.StatusCreated {
		t.Fatalf("plain create status = %d (%v)", code, err)
	}
	plain, err := agent.LoadProfile(home, "plain")
	if err != nil {
		t.Fatal(err)
	}
	if plain.Mode != agent.ModeNormal || len(plain.Switches) != 0 {
		t.Errorf("plain create = mode %q switches %v, want normal and none", plain.Mode, plain.Switches)
	}

	// A refused create leaves no home behind.
	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{"bogus-mode", map[string]any{"name": "badmode", "mode": "bogus"}},
		{"unknown-feature", map[string]any{"name": "badfeat", "switches": map[string]bool{"no such feature": false}}},
	} {
		if code, err := postAny(t, srv.URL+"/agents", tc.body); code != http.StatusBadRequest {
			t.Errorf("%s status = %d (%v), want 400", tc.name, code, err)
		}
	}
	for _, name := range []string{"badmode", "badfeat"} {
		if _, err := os.Stat(agent.AgentDir(home, name)); err == nil {
			t.Errorf("a refused create left the %s home on disk", name)
		}
	}
}

// TestAgentsDeleteWhileAwakeClosesHandlesAndRemoves is the Windows receipt: the agent's
// machine is awake (the wake child holds a handle on the log) and the host's run cache
// holds the agent's store and log writer open. The delete must release all three and
// remove the folder in one 200 answer.
func TestAgentsDeleteWhileAwakeClosesHandlesAndRemoves(t *testing.T) {
	home := t.TempDir()
	if err := agent.ScaffoldAgent(home, "scout", "probe duty"); err != nil {
		t.Fatal(err)
	}
	dir := agent.AgentDir(home, "scout")
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The run cache's store handle on the agent home.
	st, err := store.Open(filepath.Join(dir, "data", "omega.db"))
	if err != nil {
		t.Fatalf("open agent store: %v", err)
	}
	// The run cache's log writer on the agent home.
	logf, err := os.OpenFile(filepath.Join(dir, "scout.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	var closed bool
	closeRun := func() {
		if closed {
			return
		}
		closed = true
		_ = logf.Close()
		_ = st.Close()
	}
	t.Cleanup(closeRun)

	machine := NewMachine(home, Default())
	out := filepath.Join(t.TempDir(), "child.out")
	machine.setSpawnExe(stubExeScript(t, out))
	var released []string
	machine.SetRunReleaser(func(name string) error {
		released = append(released, name)
		closeRun()
		return nil
	})
	if err := machine.Wake("scout", "patrol", ""); err != nil {
		t.Fatalf("Wake: %v", err)
	}
	waitFile(t, out, func(d string) bool { return strings.Contains(d, "OMEGA_AGENT=scout") })
	if !machine.LiveWake("scout") {
		t.Fatal("the wake child never armed")
	}
	t.Cleanup(func() { machine.StopForDelete("scout") })

	ctx := &core.Context{}
	ar := &agentRoutes{home: home, ctx: ctx, machine: machine}
	mux := http.NewServeMux()
	for _, row := range ar.registrationRows() {
		mux.HandleFunc(row.pattern, row.handler)
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	req, err := http.NewRequest(http.MethodDelete, srv.URL+"/agents/scout", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("delete while awake = %d: %s", res.StatusCode, body)
	}
	if len(released) != 1 || released[0] != "scout" {
		t.Fatalf("run-cache release calls = %v, want [scout] (the delete must release the agent's store and log first)", released)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("the agent home survived the delete (stat err = %v)", err)
	}
	if machine.LiveWake("scout") {
		t.Fatal("the wake child survived the delete")
	}
}

// TestAgentsDeleteHeldByAnotherProgramKeepsTheHomeWhole: a file another program holds
// blocks the whole delete; the answer names the file and the agent stays whole.
func TestAgentsDeleteHeldByAnotherProgramKeepsTheHomeWhole(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows-only lock behavior: elsewhere an open file does not block a folder rename")
	}
	home := t.TempDir()
	if err := agent.ScaffoldAgent(home, "scout", "probe duty"); err != nil {
		t.Fatal(err)
	}
	dir := agent.AgentDir(home, "scout")
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	held := filepath.Join(dir, "data", "omega.db")
	if err := os.WriteFile(held, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	holder, err := os.OpenFile(held, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { holder.Close() })

	ctx := &core.Context{}
	machine := NewMachine(home, Default())
	ar := &agentRoutes{home: home, ctx: ctx, machine: machine}
	mux := http.NewServeMux()
	for _, row := range ar.registrationRows() {
		mux.HandleFunc(row.pattern, row.handler)
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	req, err := http.NewRequest(http.MethodDelete, srv.URL+"/agents/scout", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusConflict {
		t.Fatalf("delete with a held file = %d: %s, want 409", res.StatusCode, body)
	}
	var answer struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		t.Fatalf("decode delete answer: %v (%s)", err, body)
	}
	if !strings.Contains(answer.Error, held) {
		t.Fatalf("answer does not name the held file %s: %s", held, body)
	}
	if !strings.Contains(answer.Error, "in use by another program") {
		t.Fatalf("answer does not say another program holds it: %s", body)
	}
	// Whole, not half deleted: the agent still loads and its files are all there.
	if _, err := agent.LoadProfile(home, "scout"); err != nil {
		t.Fatalf("the agent stopped loading after a refused delete: %v", err)
	}
	for _, rel := range []string{filepath.Join("config", "config.yaml"), filepath.Join("data", "omega.db")} {
		if _, err := os.Stat(filepath.Join(dir, rel)); err != nil {
			t.Fatalf("%s went missing from the refused delete: %v", rel, err)
		}
	}
}

// TestAgentFormSettingsRoundTrip pins the wire of the group "Settings of this agent": the
// four overridable scope knobs ride PUT /agents/{name} as the agent's own value and the
// unset verb hands them back to main.
func TestAgentFormSettingsRoundTrip(t *testing.T) {
	srv, _, home := newAgentsFixture(t)
	seedHostProviders(t, home)

	code, body := putAny(t, srv.URL+"/agents/scout", map[string]any{
		"description":       "patrol duty",
		"system_prompt":     "you patrol",
		"provider_instance": "work",
		"model_name":        "scout-model",
		"max_turns":         9,
	})
	if code != http.StatusOK {
		t.Fatalf("update status = %d (%s)", code, body)
	}
	lay, err := agent.ReadAgentConfigLayer(home, "scout")
	if err != nil {
		t.Fatalf("ReadAgentConfigLayer: %v", err)
	}
	if lay.SystemPrompt.Value != "you patrol" || !lay.SystemPrompt.Set {
		t.Errorf("system_prompt layer = %+v, want you patrol", lay.SystemPrompt)
	}
	if lay.MaxTurns == nil || *lay.MaxTurns != 9 {
		t.Errorf("max_turns layer = %v, want 9", lay.MaxTurns)
	}
	if lay.ProviderInstance.Value != "work" || lay.ModelName.Value != "scout-model" || lay.Description.Value != "patrol duty" {
		t.Errorf("layer after update = %+v", lay)
	}

	code, body = putAny(t, srv.URL+"/agents/scout", map[string]any{
		"unset": []string{"description", "system_prompt", "provider.instance", "provider.model_name", "max_turns"},
	})
	if code != http.StatusOK {
		t.Fatalf("unset status = %d (%s)", code, body)
	}
	lay, err = agent.ReadAgentConfigLayer(home, "scout")
	if err != nil {
		t.Fatalf("ReadAgentConfigLayer after unset: %v", err)
	}
	if lay.SystemPrompt.Set || lay.MaxTurns != nil || lay.ProviderInstance.Set || lay.ModelName.Set || lay.Description.Set {
		t.Errorf("layer after the inherit verb still names a setting: %+v", lay)
	}
}
