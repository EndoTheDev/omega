package kanban

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/agent"
)

// mountAt mounts a fresh plugin on an existing home (OMEGA_HOME must point there).
func mountAt(t *testing.T, home string) *Plugin {
	t.Helper()
	t.Setenv("OMEGA_HOME", home)
	p := NewPlugin()
	ctx := &core.Context{Configs: map[string]any{"kanban": Sections{Store: Config{DBPath: "kanban.db"}}}}
	if _, err := agent.MountAllAPI([]agent.Plugin{p}, ctx, nil, nil); err != nil {
		t.Fatalf("api mount: %v", err)
	}
	t.Cleanup(func() { p.store.Close() })
	return p
}

// mountPlugin makes a fresh home and mounts on it.
func mountPlugin(t *testing.T) (*Plugin, *core.Context, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	ctx := &core.Context{Configs: map[string]any{"kanban": Sections{Store: Config{DBPath: "kanban.db"}}}}
	p := NewPlugin()
	if _, err := agent.MountAllAPI([]agent.Plugin{p}, ctx, nil, nil); err != nil {
		t.Fatalf("api mount: %v", err)
	}
	t.Cleanup(func() { p.store.Close() })
	return p, ctx, home
}

func TestMountWithAPIShape(t *testing.T) {
	_, ctx, _ := mountPlugin(t)
	patterns := map[string]bool{}
	for _, rt := range ctx.ModuleRoutes {
		if rt.Module != "kanban" {
			t.Fatalf("route %q foreign-tenanted: %q", rt.Pattern, rt.Module)
		}
		patterns[rt.Pattern] = true
	}
	for _, want := range []string{"GET /tasks", "POST /tasks", "GET /tasks/{id}", "PATCH /tasks/{id}", "DELETE /tasks/{id}", "POST /tasks/{id}/comments", "GET /boards", "POST /boards", "DELETE /boards/{name}", "PUT /boards/{name}/lanes/{status}"} {
		if !patterns[want] {
			t.Fatalf("route %q not registered: %v", want, patterns)
		}
	}
	// the tool registry: exactly the seven dotted kanban.* tools
	names := map[string]int{}
	for _, tp := range ctx.ToolProviders {
		for name := range tp.Tools() {
			names[name]++
		}
	}
	if len(names) != len(dottedToolNames) {
		t.Fatalf("tool registry = %v, want the dotted kanban.* tools", names)
	}
	for _, want := range dottedToolNames {
		if names[want] != 1 {
			t.Fatalf("tool %q registered %d times, want exactly once (registry %v)", want, names[want], names)
		}
	}
	var cmds []string
	for _, c := range ctx.Commands {
		cmds = append(cmds, c.Name)
	}
	if fmt.Sprint(cmds) != "[/board /boards]" {
		t.Fatalf("commands = %v", cmds)
	}
	res, err := ctx.CommandHandler(context.Background(), "/board", "")
	if err != nil || !strings.HasPrefix(res.Text, "board:") {
		t.Fatalf("/board via chain: %q %v", res.Text, err)
	}
	if _, err := ctx.CommandHandler(context.Background(), "/boards", ""); err != nil {
		t.Fatalf("/boards via chain: %v", err)
	}
	if _, err := ctx.CommandHandler(context.Background(), "/notes", ""); err == nil ||
		!strings.Contains(fmt.Sprint(err), "no handler for /notes") {
		t.Fatalf("foreign command must fall through to the miss error, got %v", err)
	}
	if len(ctx.PanelProviders) != 1 {
		t.Fatalf("panel providers = %d", len(ctx.PanelProviders))
	}
	panels := ctx.PanelProviders[0].Panels()
	if len(panels) != 2 {
		t.Fatalf("panels = %d, want the task list and the switcher", len(panels))
	}
	for _, panel := range panels {
		if panel.ID != listPanelID && panel.ID != boardsPanelID {
			t.Fatalf("panel id %q: not the capsule's", panel.ID)
		}
		for _, a := range panel.Actions {
			if a.Module != "kanban" {
				t.Fatalf("panel %q action %q module = %q", panel.ID, a.ID, a.Module)
			}
			if _, _, perr := core.ParseSeamName(a.ID); perr != nil {
				t.Fatalf("panel %q action id %q is not a namespaced pair: %v", panel.ID, a.ID, perr)
			}
		}
	}
}

func TestMountSeesCurrentBoard(t *testing.T) {
	home := t.TempDir()
	p := mountAt(t, home)
	if err := p.store.CreateBoardRow("alpha"); err != nil {
		t.Fatal(err)
	}
	if err := p.store.SetCurrentBoard("alpha"); err != nil {
		t.Fatal(err)
	}

	// the flag moves; the FIRST mount's "" resolution reads the registry live.
	t.Setenv("OMEGA_HOME", home)
	p2 := NewPlugin()
	ctx := &core.Context{Configs: map[string]any{"kanban": Sections{Store: Config{DBPath: "kanban.db"}}}}
	if _, err := agent.MountAllAPI([]agent.Plugin{p2}, ctx, nil, nil); err != nil {
		t.Fatalf("remount: %v", err)
	}
	t.Cleanup(func() { p2.store.Close() })
	if cur, err := p2.store.CurrentBoard(); err != nil || cur != "alpha" {
		t.Fatalf("current = %q err %v, want alpha", cur, err)
	}
	out, _, err := p2.tools.runTaskOp(context.Background(), p2.tools.board, map[string]any{"action": "create", "title": "alpha-born"})
	if err != nil || !strings.HasPrefix(out, "created t_") {
		t.Fatalf("create on alpha: %q %v", out, err)
	}
	if tests, err := p.store.ListTasks(context.Background(), "", ""); err != nil || len(tests) != 1 {
		t.Fatalf("first mount default tasks = %d %v", len(tests), err)
	}
	if tests, err := p.store.ListTasks(context.Background(), "alpha", ""); err != nil || len(tests) != 1 {
		t.Fatalf("alpha named = %d %v", len(tests), err)
	}
}

func TestBoardCommandSwitchesSessionBoard(t *testing.T) {
	p, _, _ := mountPlugin(t)
	if err := p.store.CreateBoardRow("alpha"); err != nil {
		t.Fatal(err)
	}

	res, err := p.handleCommand("/boards", "")
	if err != nil || !strings.Contains(res.Text, "main") {
		t.Fatalf("/boards: %q %v", res.Text, err)
	}

	if res, err := p.handleCommand("/board", "alpha"); err != nil || res.Text != "board: alpha" {
		t.Fatalf("/board alpha: %q %v", res.Text, err)
	}
	if got := p.sessionBoard(); got != "alpha" {
		t.Fatalf("session board = %q", got)
	}
	out, _, err := p.tools.runTaskOp(context.Background(), p.tools.board, map[string]any{
		"action": "create", "title": "flows through",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "created t_") {
		t.Fatalf("create: %q", out)
	}
	tasks, err := p.store.ListTasks(context.Background(), "alpha", "")
	if err != nil || len(tasks) != 1 {
		t.Fatalf("alpha tasks = %d %v", len(tasks), err)
	}
	if tasks, err = p.store.ListTasks(context.Background(), "", ""); err != nil || len(tasks) != 0 {
		t.Fatalf("default leak: %d cards %v", len(tasks), err)
	}

	if _, _, err := p.tools.runTaskOp(context.Background(), p.tools.board, map[string]any{
		"action": "create", "title": "explicit", "board": "main",
	}); err != nil {
		t.Fatal(err)
	}
	if tasks, err = p.store.ListTasks(context.Background(), "", ""); err != nil || len(tasks) != 1 {
		t.Fatalf("main override leak: %d %v", len(tasks), err)
	}

	if _, err := p.handleCommand("/board", DefaultBoardName); err != nil {
		t.Fatal(err)
	}
	if got := p.sessionBoard(); got != DefaultBoardName {
		t.Fatalf("reset board = %q", got)
	}

	if _, err := p.handleCommand("/board", "gamma"); err == nil {
		t.Fatal("unknown board accepted")
	}
	if _, err := p.handleCommand("/board", "A B"); err == nil {
		t.Fatal("illegal name accepted")
	}
}

func TestCommandChainDelegates(t *testing.T) {
	p, ctx, _ := mountPlugin(t)
	if ctx == nil {
		t.Fatal("nil context from mount")
	}
	ctx.CommandHandler = func(c context.Context, name, args string) (core.CommandResult, error) {
		return core.CommandResult{}, fmt.Errorf("unreachable: %s", name)
	}
	kanbanOnly := func(c context.Context, name, args string) (core.CommandResult, error) {
		if name == "/board" || name == "/boards" {
			return p.handleCommand(name, args)
		}
		if prev := ctx.CommandHandler; prev != nil {
			return prev(c, name, args)
		}
		return core.CommandResult{}, core.CommandMiss(name)
	}
	if _, err := kanbanOnly(context.Background(), "/other", ""); err == nil {
		t.Fatal("prev fallback did not run")
	}
	res, err := kanbanOnly(context.Background(), "/board", "")
	if err != nil || !strings.HasPrefix(res.Text, "board:") {
		t.Fatalf("/board on chain: %q %v", res.Text, err)
	}
}

// TestMountReadsTheDispatchSettingsUnderTheModulesOwnKey proves the real mount reads the
// section the host sends under the module's own key. The cap the tool answers is the cap
// the operator set, never a zero that refuses every call.
func TestMountReadsTheDispatchSettingsUnderTheModulesOwnKey(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	p := NewPlugin()
	ctx := &core.Context{Configs: map[string]any{"kanban": Sections{
		Store:    Config{DBPath: "kanban.db"},
		Dispatch: DispatchConfig{MaxWorkers: 2, MaxTurns: 40},
	}}}
	if _, err := agent.MountAllAPI([]agent.Plugin{p}, ctx, nil, nil); err != nil {
		t.Fatalf("api mount: %v", err)
	}
	t.Cleanup(func() { p.store.Close() })
	if p.dispatchConfig.MaxWorkers != 2 || p.dispatchConfig.MaxTurns != 40 {
		t.Errorf("mounted dispatch config = %+v, want the operator's 2 workers and 40 turns", p.dispatchConfig)
	}
	if p.tools.dispatchConfig.MaxWorkers != 2 {
		t.Errorf("the tool's cap = %d, want 2: the tool must answer the mounted value", p.tools.dispatchConfig.MaxWorkers)
	}
}

// TestMountOnAnAbsentDispatchSectionKeepsTheDefaultCap proves the absent-key path: a mount
// with no dispatch settings still answers the default cap, never a zero.
func TestMountOnAnAbsentDispatchSectionKeepsTheDefaultCap(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	p := NewPlugin()
	ctx := &core.Context{Configs: map[string]any{"kanban": Sections{Store: Config{DBPath: "kanban.db"}}}}
	if _, err := agent.MountAllAPI([]agent.Plugin{p}, ctx, nil, nil); err != nil {
		t.Fatalf("api mount: %v", err)
	}
	t.Cleanup(func() { p.store.Close() })
	if p.tools.dispatchConfig.MaxWorkers != DefaultDispatchMaxWorkers {
		t.Errorf("the tool's cap on an absent section = %d, want the default %d", p.tools.dispatchConfig.MaxWorkers, DefaultDispatchMaxWorkers)
	}
}

// TestMountOnAnAbsentKanbanKeyKeepsTheDefaultCap proves the path the reviewer found: a mount
// where the host sends nothing under the module's key still answers the default cap.
func TestMountOnAnAbsentKanbanKeyKeepsTheDefaultCap(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	p := NewPlugin()
	if _, err := agent.MountAllAPI([]agent.Plugin{p}, &core.Context{}, nil, nil); err != nil {
		t.Fatalf("api mount: %v", err)
	}
	t.Cleanup(func() { p.store.Close() })
	if p.tools.dispatchConfig.MaxWorkers != DefaultDispatchMaxWorkers {
		t.Errorf("the tool's cap on an absent key = %d, want the default %d", p.tools.dispatchConfig.MaxWorkers, DefaultDispatchMaxWorkers)
	}
}
