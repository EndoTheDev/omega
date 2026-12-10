package main

// supply_test.go: the three-layer sessions law's ACCEPTANCE test (the shell-ring. The
// law: layer 1 the store NEED (conversation existence, compaction continuity) -
// substrate, untouched layer 2 the default SUPPLY (sqlite, omega.db) - substrate-class
// default layer 3 session MANAGEMENT (browse, resume, export, list) - capsule, moved
// The boot with the store capsule ABSENT (the scratch build's deleted capsule: no
// "store" offer on the mount) must resolve the DEFAULT SUPPLY - the same omega.db file
// the capsule's own mount resolves never:memory: (the pre-wave fallback): a fresh chat
// boots, persists, and SURVIVES A RESTART with the capsule gone. The route-level 404s
// ride the agent/api floor tests (the base set never carried the capsule patterns) and
// the SPA manifest proof rides the webui suite.

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/store"
)

// mountedContextSansStore is the removed-capsule mount: the Context a
// boot sees when the store capsule never offered (the capsule-deleted
// scratch build's shape - the mount journal replays nothing for it).
func mountedContextSansStore() *agent.Context {
	return &agent.Context{Configs: map[string]any{}}
}

func TestDefaultSupplyOpensTheCapsuleFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	pctx := mountedContextSansStore()
	st, err := openDefaultSupply(pctx, nil)
	if err != nil {
		t.Fatalf("supply fallback: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	if pctx.Services().Owner("store") != "host" {
		t.Fatalf("store seam owner = %q, want host (the capsule owns the offer on a full mount, the host on the supply fallback)", pctx.Services().Owner("store"))
	}
	if got, want := store.DefaultSupplyPath(), filepath.Join(home, "data", "omega.db"); got != want {
		t.Fatalf("DefaultSupplyPath = %q, want %q (the same file the capsule's mount resolves)", got, want)
	}
}

// TestFreshChatPersistsAcrossRestart is the acceptance itself.
func TestFreshChatPersistsAcrossRestart(t *testing.T) {
	t.Setenv("OMEGA_HOME", t.TempDir())

	pctx1 := mountedContextSansStore()
	st1, err := openDefaultSupply(pctx1, nil)
	if err != nil {
		t.Fatalf("boot 1: %v", err)
	}
	s1, ok := st1.(*store.Store)
	if !ok {
		t.Fatalf("boot 1 store = %T, want *store.Store (the default supply is the sqlite supply)", st1)
	}
	if err := s1.CreateSession(context.Background(), "sess-accept", "", "the surviving chat"); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := s1.AppendMessage(context.Background(), "sess-accept", core.NewUser("persist me")); err != nil {
		t.Fatalf("append boot 1: %v", err)
	}
	if err := s1.Close(); err != nil {
		t.Fatalf("close boot 1 supply: %v", err)
	}

	pctx2 := mountedContextSansStore()
	st2, err := openDefaultSupply(pctx2, nil)
	if err != nil {
		t.Fatalf("boot 2: %v", err)
	}
	t.Cleanup(func() { st2.Close() })
	sess, err := st2.GetSession(context.Background(), "sess-accept")
	if err != nil {
		t.Fatalf("restart read: %v", err)
	}
	if sess.Label != "the surviving chat" {
		t.Fatalf("restarted session = %+v, want the persisted label", sess)
	}
	msgs, err := st2.GetActiveMessages(context.Background(), "sess-accept")
	if err != nil {
		t.Fatalf("restart messages: %v", err)
	}
	if len(msgs) != 1 {
		t.Fatalf("restarted messages = %d, want 1 (the persisted user turn)", len(msgs))
	}
	if u, ok := msgs[0].(core.User); !ok || u.Content != "persist me" {
		t.Fatalf("restarted message[0] = %T, want the user turn", msgs[0])
	}
}

// TestCapsuleDeletedRoutesDieWithIt: the MANAGEMENT face mounts and dies with the
// capsule. No store capsule = no management routes on the serving mux (the newRoutes
// face never registers) - the deleted capsule's 404 law; nothing to 404-guard in the
// base set.
func TestCapsuleDeletedRoutesDieWithIt(t *testing.T) {
	pctx := mountedContextSansStore()
	// the boot's mount has no store offer: the management face never mounts.
	if pctx.Services().Resolve("store") != nil {
		t.Fatal("the removed mount resolved a capsule store offer - the fixture is broken")
	}
	if got := pctx.Services().Owner("store"); got != "" {
		t.Fatalf("no-offer mount owner = %q, want empty (the base set never re-registers a dead face)", got)
	}
}

// storeDataSnapshot fingerprints the store's own files under <home>/data (omega.db and
// its sidecars, plus the session JSONL files): a boot with the store module off must
// leave them untouched. Sibling capsules' databases (kanban, notifications) are their
// own.
func storeDataSnapshot(t *testing.T, home string) string {
	t.Helper()
	root := filepath.Join(home, "data")
	var lines []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		if rel == "." || info.IsDir() {
			return nil
		}
		if !strings.HasPrefix(rel, "omega.db") && !strings.HasPrefix(rel, "sessions") {
			return nil
		}
		lines = append(lines, fmt.Sprintf("%s|%d|%d", rel, info.Size(), info.ModTime().UnixNano()))
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

// TestMemorySupplyKeepsTheChatOffDisk: the CLI loop's module-off stand-in runs a real
// store in memory, so a conversation still works while nothing lands under <home>/data.
func TestMemorySupplyKeepsTheChatOffDisk(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)

	st, err := memorySupply()
	if err != nil {
		t.Fatalf("memory supply: %v", err)
	}
	if err := st.CreateSession(context.Background(), "sess-mem", "", "unsaved"); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := st.AppendMessage(context.Background(), "sess-mem", core.NewUser("not on disk")); err != nil {
		t.Fatalf("append: %v", err)
	}
	msgs, err := st.GetActiveMessages(context.Background(), "sess-mem")
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if len(msgs) != 1 {
		t.Fatalf("memory store holds %d turns, want 1", len(msgs))
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	dataDir := filepath.Join(home, "data")
	var files []string
	walkErr := filepath.Walk(dataDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if !info.IsDir() {
			files = append(files, path)
		}
		return nil
	})
	if walkErr != nil {
		t.Fatalf("walk %s: %v", dataDir, walkErr)
	}
	if len(files) != 0 {
		t.Fatalf("the memory store wrote to disk: %v", files)
	}
}

// TestBootWithStoreDisabledKeepsTheStoreOff pins the boot path: a capsule switched off
// in config.yaml resolves nil exactly like a build that carries no store capsule, so
// the host default SUPPLY must not stand in for it. The chat floor then refuses a saved
// session by name, answers an ephemeral turn, and /health reports database.state off.
func TestBootWithStoreDisabledKeepsTheStoreOff(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)

	// The saved session the module-off boot is asked to continue.
	seed, err := store.Open(store.DefaultSupplyPath())
	if err != nil {
		t.Fatalf("seed store: %v", err)
	}
	if err := seed.CreateSession(context.Background(), "saved-boot-off", "", "the saved chat"); err != nil {
		t.Fatalf("seed session: %v", err)
	}
	if err := seed.AppendMessage(context.Background(), "saved-boot-off", core.NewUser("before the switch")); err != nil {
		t.Fatalf("seed turn: %v", err)
	}
	if err := seed.Close(); err != nil {
		t.Fatalf("close seed store: %v", err)
	}
	before := storeDataSnapshot(t, home)

	// The exact toggle-off config a runtime PUT writes: the store and its dependents.
	port := freeDesktopPort(t)
	cfgPath := writeTempConfig(t, fmt.Sprintf(`provider:
  model_name: mock-model
  type: mock
server:
  port: %d
disabled:
  modules: [continuous, store, trust]
`, port))
	cfg, _, err := desktopConfig(cfgPath)
	if err != nil {
		t.Fatalf("desktopConfig: %v", err)
	}
	rt, err := startRuntime(cfg, cfgPath, nil, trustFlags{})
	if err != nil {
		t.Fatalf("startRuntime: %v", err)
	}
	defer rt.shutdown()

	client := &http.Client{Timeout: 10 * time.Second}

	health, err := healthBody(client, rt.URL)
	if err != nil {
		t.Fatalf("GET /health: %v", err)
	}
	if !strings.Contains(health, `"database":{"state":"off"`) {
		t.Fatalf("/health = %q, want database.state off (a switched-off capsule must not be stood in for)", health)
	}

	res, err := client.Post(rt.URL+"/chat", "application/json", strings.NewReader(
		`{"session_id":"saved-boot-off","messages":[{"role":"user","content":"write me"}]}`))
	if err != nil {
		t.Fatalf("POST /chat (saved session): %v", err)
	}
	saved, readErr := io.ReadAll(res.Body)
	res.Body.Close()
	if readErr != nil {
		t.Fatalf("read saved-session answer: %v", readErr)
	}
	if res.StatusCode != http.StatusNotImplemented || !strings.Contains(string(saved), "store module is off") {
		t.Fatalf("saved-session /chat = %d %q, want 501 \"store module is off\"", res.StatusCode, saved)
	}

	res, err = client.Post(rt.URL+"/chat", "application/json", strings.NewReader(
		`{"ephemeral":true,"messages":[{"role":"user","content":"no persist"}]}`))
	if err != nil {
		t.Fatalf("POST /chat (ephemeral): %v", err)
	}
	eph, readErr := io.ReadAll(res.Body)
	res.Body.Close()
	if readErr != nil {
		t.Fatalf("read ephemeral answer: %v", readErr)
	}
	if res.StatusCode != http.StatusOK || !strings.Contains(string(eph), "eph-") {
		t.Fatalf("ephemeral /chat = %d %q, want 200 with an eph- id", res.StatusCode, eph)
	}

	if after := storeDataSnapshot(t, home); after != before {
		t.Fatalf("the store data changed while the module is off:\nbefore:\n%s\nafter:\n%s", before, after)
	}

	st, err := store.Open(store.DefaultSupplyPath())
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer st.Close()
	msgs, err := st.GetActiveMessages(context.Background(), "saved-boot-off")
	if err != nil {
		t.Fatalf("read saved turns: %v", err)
	}
	if len(msgs) != 1 {
		t.Fatalf("saved session holds %d turns, want 1 (a chat persisted while the module is off)", len(msgs))
	}

	// The runtime re-enable path (the boot above left the seam nil): the capsule mounts,
	// the live seam resolves, and a saved chat reads AND writes again.
	req, err := http.NewRequest(http.MethodPut, rt.URL+"/modules/store", strings.NewReader(`{"enabled":true}`))
	if err != nil {
		t.Fatalf("build module toggle request: %v", err)
	}
	res, err = client.Do(req)
	if err != nil {
		t.Fatalf("PUT /modules/store: %v", err)
	}
	toggled, readErr := io.ReadAll(res.Body)
	res.Body.Close()
	if readErr != nil {
		t.Fatalf("read toggle answer: %v", readErr)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("PUT /modules/store = %d %q, want 200", res.StatusCode, toggled)
	}

	health, err = healthBody(client, rt.URL)
	if err != nil {
		t.Fatalf("GET /health after the toggle: %v", err)
	}
	if !strings.Contains(health, `"database":{"state":"on"`) {
		t.Fatalf("/health = %q, want database.state on after the re-enable", health)
	}

	res, err = client.Post(rt.URL+"/chat", "application/json", strings.NewReader(
		`{"session_id":"saved-boot-off","messages":[{"role":"user","content":"after the switch"}]}`))
	if err != nil {
		t.Fatalf("POST /chat after the re-enable: %v", err)
	}
	rechat, readErr := io.ReadAll(res.Body)
	res.Body.Close()
	if readErr != nil {
		t.Fatalf("read re-enabled answer: %v", readErr)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("saved-session /chat after the re-enable = %d %q, want 200", res.StatusCode, rechat)
	}
	// The run persists detached; poll to a hang deadline, never to time correctness.
	landed := func() bool {
		msgs, err = st.GetActiveMessages(context.Background(), "saved-boot-off")
		if err != nil {
			t.Fatalf("read saved turns after the re-enable: %v", err)
		}
		for _, m := range msgs {
			if u, ok := m.(core.User); ok && strings.Contains(u.Content, "after the switch") {
				return true
			}
		}
		return false
	}
	deadline := time.Now().Add(10 * time.Second)
	for !landed() && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if !landed() {
		var dump []string
		for _, m := range msgs {
			dump = append(dump, fmt.Sprintf("%T:%v", m, m))
		}
		t.Fatalf("the re-enabled chat's user turn never landed: %d turns %q", len(msgs), dump)
	}
}

// TestAgentLayerWithoutStoreToggleKeepsTheSupply pins the fold boundary. An agent layer
// folds every capsule its definition does not name into ALWAYS OFF - `store` among them,
// since a scaffold names no toggles - and that fold is not the user's switch. The
// continuous wake child (OMEGA_AGENT=<name>, `run --session <name>-canonical`) opens its
// own agents/<name>/data/omega.db through the default supply and nothing else: a nil
// store here refuses the row the carrier just seeded.
func TestAgentLayerWithoutStoreToggleKeepsTheSupply(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	t.Setenv("OMEGA_AGENT", "coder")
	if err := agent.ScaffoldAgent(home, "coder", "wake duty"); err != nil {
		t.Fatalf("scaffold coder: %v", err)
	}

	agentDB := filepath.Join(home, "agents", "coder", "data", "omega.db")
	if got := store.DefaultSupplyPath(); canonPath(got) != canonPath(agentDB) {
		t.Fatalf("supply path under OMEGA_AGENT = %q, want the agent's own %q", got, agentDB)
	}
	seed, err := store.Open(agentDB)
	if err != nil {
		t.Fatalf("seed store: %v", err)
	}
	if err := seed.CreateSession(context.Background(), "coder-canonical", "", "the wake chat"); err != nil {
		t.Fatalf("seed session: %v", err)
	}
	if err := seed.Close(); err != nil {
		t.Fatalf("close seed store: %v", err)
	}

	cfgPath := writeTempConfig(t, "provider:\n  model_name: mock-model\n  type: mock\n")
	cfg, _, err := desktopConfig(cfgPath)
	if err != nil {
		t.Fatalf("desktopConfig: %v", err)
	}
	if err := ApplyAgentLayer(&cfg, home, "coder"); err != nil {
		t.Fatalf("apply agent layer: %v", err)
	}
	if slices.Contains(cfg.Disabled.Modules, "store") {
		t.Fatalf("premise broken: the config switch names store (%v)", cfg.Disabled.Modules)
	}

	_, st, logger, pctx, reg, _, _, _, _, _, err := newAgent(cfg, cfgPath, nil, trustFlags{})
	if err != nil {
		t.Fatalf("newAgent: %v", err)
	}
	// The mounted capsules close what they opened (the finished-things store keeps a
	// sqlite handle). Without the teardown TempDir cleanup meets the live file on Windows.
	t.Cleanup(func() { _ = agent.DismountAll(reg, pctx) })
	if logger != nil {
		t.Cleanup(func() { logger.Close() })
	}
	if st == nil {
		t.Fatal("the agent layer left the store seam nil - the wake child cannot reach its own canonical session")
	}
	if _, err := st.GetSession(context.Background(), "coder-canonical"); err != nil {
		st.Close()
		t.Fatalf("the seeded canonical session is unreadable through the supply: %v", err)
	}
	if err := st.AppendMessage(context.Background(), "coder-canonical", core.NewUser("wake turn")); err != nil {
		st.Close()
		t.Fatalf("append through the supply: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close the supply: %v", err)
	}

	// The turn landed in the agent's own store, and nothing wrote the home root's.
	if _, err := os.Stat(filepath.Join(home, "data", "omega.db")); !os.IsNotExist(err) {
		t.Fatalf("the supply opened the home root's store (stat: %v) - an agent child must stay isolated", err)
	}
	check, err := store.Open(agentDB)
	if err != nil {
		t.Fatalf("reopen the agent store: %v", err)
	}
	defer check.Close()
	msgs, err := check.GetActiveMessages(context.Background(), "coder-canonical")
	if err != nil {
		t.Fatalf("read the wake turn: %v", err)
	}
	if len(msgs) != 1 {
		t.Fatalf("agent store holds %d turns, want 1 (the wake turn through the supply)", len(msgs))
	}
}
