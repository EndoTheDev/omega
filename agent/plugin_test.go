package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/llm"
)

// stubProvider satisfies Provider for testing.
type stubProvider struct{ name string }

func (s *stubProvider) Stream(_ context.Context, _ []core.Message, _ []llm.ToolSchema) <-chan core.ProviderStreamEvent {
	return nil
}
func (s *stubProvider) ModelName() string { return s.name }
func (s *stubProvider) WithModel(model string) Provider {
	cp := *s
	cp.name = model
	return &cp
}
func (s *stubProvider) SetThinkingLevel(level string) {}
func (s *stubProvider) WithThinkingLevel(string) Provider {
	return s
}
func (s *stubProvider) ListModels() ([]string, error)     { return nil, nil }
func (s *stubProvider) ModelInfo() (llm.ModelInfo, error) { return llm.ModelInfo{}, nil }

// stubCompactor satisfies CompactionProvider for testing.
type stubCompactor struct{}

func (stubCompactor) Compact(_ context.Context, msgs []core.Message) ([]core.Message, error) {
	return msgs, nil
}

// stubToolProvider satisfies core.ToolProvider for testing.
type stubToolProvider struct{ tools map[string]core.Tool }

func (s stubToolProvider) Tools() map[string]core.Tool { return s.tools }

// testPlugin is a configurable Plugin for testing MountAll.
type testPlugin struct {
	name       string
	provides   []string
	requires   []string
	mount      func(*Context) error
	toggleable bool
}

func (p testPlugin) Name() string                                       { return p.name }
func (p testPlugin) Provides() []string                                 { return p.provides }
func (p testPlugin) Requires() []string                                 { return p.requires }
func (p testPlugin) MountWithAPI(ctx *Context, api *ExtensionAPI) error { return p.mount(ctx) }

// Toggleable pins the tier-law opt-in for the disable-list proofs.
func (p testPlugin) Toggleable() bool { return p.toggleable }

func TestMountAllOrdering(t *testing.T) {
	var order []string
	mk := func(name string, provides, requires []string) testPlugin {
		return testPlugin{
			name:     name,
			provides: provides,
			requires: requires,
			mount: func(ctx *Context) error {
				order = append(order, name)
				return nil
			},
		}
	}

	// compactor requires provider — must mount.
	plugins := []Plugin{
		mk("compactor", []string{"compactor"}, []string{"provider"}),
		mk("provider", []string{"provider"}, nil),
	}

	ctx := &Context{}
	if _, err := MountAllAPI(plugins, ctx, nil, nil); err != nil {
		t.Fatalf("MountAll: %v", err)
	}
	if order[0] != "provider" {
		t.Fatalf("provider should mount first, got %q", order[0])
	}
	if order[1] != "compactor" {
		t.Fatalf("compactor should mount second, got %q", order[1])
	}
}

// TestMountAllRequiresEdgeForcesOrder proves a Requires edge forces mount order. The
// notifications-shaped consumer is listed before its producer in the slice; topoSort
// must still mount the producer first.
func TestMountAllRequiresEdgeForcesOrder(t *testing.T) {
	var order []string
	mk := func(name string, provides, requires []string) testPlugin {
		return testPlugin{
			name:     name,
			provides: provides,
			requires: requires,
			mount: func(ctx *Context) error {
				order = append(order, name)
				return nil
			},
		}
	}

	plugins := []Plugin{
		mk("consumer", []string{"tools"}, []string{"notifications"}),
		mk("independent", []string{"independent"}, nil),
		mk("notifications", []string{"notifications"}, nil),
	}

	ctx := &Context{}
	if _, err := MountAllAPI(plugins, ctx, nil, nil); err != nil {
		t.Fatalf("MountAll: %v", err)
	}
	seen := map[string]int{}
	for i, name := range order {
		seen[name] = i
	}
	if seen["notifications"] > seen["consumer"] {
		t.Fatalf("notifications must mount before its consumer, got order %v", order)
	}
}

// TestMountAllMissingDep covers the fault-injected Requires edge.
func TestMountAllMissingDep(t *testing.T) {
	p := testPlugin{
		name:     "compactor",
		provides: []string{"compactor"},
		requires: []string{"provider"},
		mount:    func(ctx *Context) error { return nil },
	}

	_, err := MountAllAPI([]Plugin{p}, &Context{}, nil, nil)
	if err == nil {
		t.Fatal("expected missing dep error")
	}
	if !strings.Contains(err.Error(), "requires seam") {
		t.Fatalf("expected missing dep error, got %v", err)
	}
}

// TestMountAllDisabledDepRefuses is the second fault-injected Requires proof:
// the dependency is present in the build but disabled via the config.yaml
// disabled: list - the boot must still refuse, naming the seam, the dependent and its
// disabled provider, with the fix-it in the message. The silent variant (silently mount
// without the dep) is exactly what the refusal forbids.
func TestMountAllDisabledDepRefuses(t *testing.T) {
	p := testPlugin{
		name:     "compactor",
		provides: []string{"compactor"},
		requires: []string{"provider"},
		mount:    func(ctx *Context) error { return nil },
	}
	off := testPlugin{
		name:       "provider",
		provides:   []string{"provider"},
		mount:      func(ctx *Context) error { return nil },
		toggleable: true,
	}

	if _, err := MountAllAPI([]Plugin{off, p}, &Context{}, nil, nil); err != nil {
		t.Fatalf("full set refuses: %v", err)
	}
	_, err := MountAllAPI([]Plugin{off, p}, &Context{}, nil, []string{"provider"})
	if err == nil {
		t.Fatal("disabled provider: expected the Q3 refusal, got a silent mount")
	}
	for _, want := range []string{"requires seam", "provider", "disabled module", "re-enable"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("Q3 refusal lost %q: %v", want, err)
		}
	}
}

// TestDisabledListFoldsRetiredNames: a disabled: list that still names a module by its
// old name (the names omega 0.19.5 had) keeps that module off, and the start prints the
// rename (Endo's word 2026-12-13: the update must not break an older disabled: list).
func TestDisabledListFoldsRetiredNames(t *testing.T) {
	var lines, mounted []string
	old := warnIgnoredDisabled
	warnIgnoredDisabled = func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	defer func() { warnIgnoredDisabled = old }()
	for _, name := range []string{"verdict", "continuous"} {
		warnedRenames.Delete(name)
	}
	trust := testPlugin{name: "trust", provides: []string{"trust"}, toggleable: true,
		mount: func(*Context) error { mounted = append(mounted, "trust"); return nil }}
	agents := testPlugin{name: "agents", provides: []string{"agents"}, toggleable: true,
		mount: func(*Context) error { mounted = append(mounted, "agents"); return nil }}
	if _, err := MountAllAPI([]Plugin{trust, agents}, &Context{}, nil, []string{"verdict", "continuous"}); err != nil {
		t.Fatalf("old module names in the disabled list must not stop the start: %v", err)
	}
	if len(mounted) != 0 {
		t.Fatalf("both modules must stay off, mounted %q", mounted)
	}
	for _, want := range []struct{ gone, now string }{{"verdict", "trust"}, {"continuous", "agents"}} {
		found := false
		for _, l := range lines {
			if strings.Contains(l, fmt.Sprintf("%q", want.gone)) && strings.Contains(l, fmt.Sprintf("%q", want.now)) {
				found = true
			}
		}
		if !found {
			t.Fatalf("the start must print the rename %s to %s, got %q", want.gone, want.now, lines)
		}
	}
	if _, err := MountAllAPI([]Plugin{trust, agents}, &Context{}, nil, []string{"nosuch"}); err == nil {
		t.Fatal("an unknown module name must still stop the start")
	}
}

// alwaysOnPlugin is the shape the always-on tier's capsules have: a Plugin with no
// Toggleable opt-in.
type alwaysOnPlugin struct {
	name     string
	provides []string
}

func (p alwaysOnPlugin) Name() string                               { return p.name }
func (p alwaysOnPlugin) Provides() []string                         { return p.provides }
func (p alwaysOnPlugin) Requires() []string                         { return nil }
func (p alwaysOnPlugin) MountWithAPI(*Context, *ExtensionAPI) error { return nil }

// TestDisabledListIgnoresAlwaysOn: a config that still carries an always-on module in
// the disabled: list starts, mounts that module, and logs exactly one line. A stale entry
// is ignored config, never a start failure.
func TestDisabledListIgnoresAlwaysOn(t *testing.T) {
	var lines []string
	old := warnIgnoredDisabled
	warnIgnoredDisabled = func(format string, args ...any) {
		lines = append(lines, fmt.Sprintf(format, args...))
	}
	defer func() { warnIgnoredDisabled = old }()

	ctx := &Context{}
	plugins := []Plugin{
		alwaysOnPlugin{name: "prompt", provides: []string{"prompt"}},
		testPlugin{name: "kanban", mount: func(*Context) error { return nil }, toggleable: true},
	}
	reg, err := MountAllAPI(plugins, ctx, nil, []string{"prompt"})
	if err != nil {
		t.Fatalf("a stale always-on entry killed the start: %v", err)
	}
	state := ""
	for _, m := range reg.Modules() {
		if m.Name == "prompt" {
			state = m.State
		}
	}
	if state != "mounted" {
		t.Fatalf("prompt state = %q, want mounted (the entry is ignored, not applied)", state)
	}
	if len(lines) != 1 {
		t.Fatalf("want exactly one boot line, got %v", lines)
	}
	for _, want := range []string{`"prompt"`, "always-on tier", "stays on"} {
		if !strings.Contains(lines[0], want) {
			t.Fatalf("the boot line lost %q: %s", want, lines[0])
		}
	}
}

// TestDisabledListIgnoresNotifications: the finished-things store is in the always-on
// tier, so a stale `disabled:` entry naming it is ignored with one boot line and the
// module still mounts - the dock chip, the approval gate and cron keep their seam. Cron
// mounts with it, because the seam its Requires edge names never went away.
func TestDisabledListIgnoresNotifications(t *testing.T) {
	var lines []string
	old := warnIgnoredDisabled
	warnIgnoredDisabled = func(format string, args ...any) {
		lines = append(lines, fmt.Sprintf(format, args...))
	}
	defer func() { warnIgnoredDisabled = old }()

	plugins := []Plugin{
		alwaysOnPlugin{name: "notifications", provides: []string{"notifications"}},
		testPlugin{name: "cron", requires: []string{"notifications"}, mount: func(*Context) error { return nil }, toggleable: true},
	}
	reg, err := MountAllAPI(plugins, &Context{}, nil, []string{"notifications"})
	if err != nil {
		t.Fatalf("a stale always-on entry killed the start: %v", err)
	}
	states := map[string]string{}
	for _, m := range reg.Modules() {
		states[m.Name] = m.State
	}
	if states["notifications"] != "mounted" {
		t.Fatalf("notifications state = %q, want mounted (the entry is ignored, not applied)", states["notifications"])
	}
	if states["cron"] != "mounted" {
		t.Fatalf("cron state = %q, want mounted (its required seam is still on)", states["cron"])
	}
	if len(lines) != 1 {
		t.Fatalf("want exactly one boot line, got %v", lines)
	}
	for _, want := range []string{`"notifications"`, "always-on tier", "stays on"} {
		if !strings.Contains(lines[0], want) {
			t.Fatalf("the boot line lost %q: %s", want, lines[0])
		}
	}
}

// TestDisabledListStillRefusesUnknownNonToggleable: only the tier's names are ignored.
// Any other plugin without the Toggleable opt-in stays a loud boot error.
func TestDisabledListStillRefusesUnknownNonToggleable(t *testing.T) {
	_, err := MountAllAPI([]Plugin{alwaysOnPlugin{name: "store", provides: []string{"store"}}}, &Context{}, nil, []string{"store"})
	if err == nil {
		t.Fatal("a non-tier non-toggleable name was accepted into the disable list")
	}
	if !strings.Contains(err.Error(), "not toggleable") {
		t.Fatalf("the refusal lost its reason: %v", err)
	}
}

// TestAlwaysOffDisabled pins the ALWAYS OFF law's runtime half.
func TestAlwaysOffDisabled(t *testing.T) {
	noop := func(c *Context) error { return nil }
	plugins := []Plugin{
		testPlugin{name: "provider", provides: []string{"provider"}, mount: noop},
		testPlugin{name: "store", provides: []string{"store"}, mount: noop},
		testPlugin{name: "tools", provides: []string{"tools"}, mount: noop},
		testPlugin{name: "kanban", mount: noop, toggleable: true},
		testPlugin{name: "notifications", provides: []string{"notifications"}, mount: noop, toggleable: true},
		testPlugin{name: "cron", requires: []string{"notifications"}, mount: noop, toggleable: true},
	}

	off, err := AlwaysOffDisabled(plugins, nil)
	if err != nil {
		t.Fatalf("empty enabled set: %v", err)
	}
	if strings.Join(off, ",") != "cron,kanban,notifications" {
		t.Fatalf("always-off set = %v, want every toggleable capsule", off)
	}

	off, err = AlwaysOffDisabled(plugins, []string{"cron"})
	if err != nil {
		t.Fatalf("enable cron: %v", err)
	}
	if strings.Join(off, ",") != "kanban" {
		t.Fatalf("always-off set = %v, want only kanban (cron + its notifications seam on)", off)
	}

	if _, err := AlwaysOffDisabled(plugins, []string{"provider"}); err == nil {
		t.Fatal("toggling provider was accepted - the locked pair is always on")
	}
	if _, err := AlwaysOffDisabled(plugins, []string{"ghost"}); err == nil {
		t.Fatal("an unknown capsule was accepted")
	}
}

func TestMountAllConflict(t *testing.T) {
	p1 := testPlugin{name: "p1", provides: []string{"provider"}, mount: func(c *Context) error { return nil }}
	p2 := testPlugin{name: "p2", provides: []string{"provider"}, mount: func(c *Context) error { return nil }}

	_, err := MountAllAPI([]Plugin{p1, p2}, &Context{}, nil, nil)
	if err == nil {
		t.Fatal("expected conflict error")
	}
	if !strings.Contains(err.Error(), "both") {
		t.Fatalf("expected conflict error mentioning both plugins, got %v", err)
	}
}

func TestMountAllAdditiveTools(t *testing.T) {
	p1 := testPlugin{
		name:     "tools-a",
		provides: []string{"tools"},
		mount: func(ctx *Context) error {
			ctx.ToolProviders = append(ctx.ToolProviders, stubToolProvider{
				tools: map[string]core.Tool{"a": {Description: "tool a"}},
			})
			return nil
		},
	}
	p2 := testPlugin{
		name:     "tools-b",
		provides: []string{"tools"},
		mount: func(ctx *Context) error {
			ctx.ToolProviders = append(ctx.ToolProviders, stubToolProvider{
				tools: map[string]core.Tool{"b": {Description: "tool b"}},
			})
			return nil
		},
	}

	ctx := &Context{}
	if _, err := MountAllAPI([]Plugin{p1, p2}, ctx, nil, nil); err != nil {
		t.Fatalf("MountAll: %v", err)
	}
	if len(ctx.ToolProviders) != 2 {
		t.Fatalf("expected 2 tool providers, got %d", len(ctx.ToolProviders))
	}
}

func TestMountAllMountError(t *testing.T) {
	p := testPlugin{
		name:     "broken",
		provides: []string{"provider"},
		mount:    func(ctx *Context) error { return errors.New("boom") },
	}

	_, err := MountAllAPI([]Plugin{p}, &Context{}, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("expected mount error, got %v", err)
	}
}

func TestMountAllPopulatesSlots(t *testing.T) {
	prov := &stubProvider{name: "test-model"}
	p := testPlugin{
		name:     "provider",
		provides: []string{"provider"},
		mount: func(ctx *Context) error {
			ctx.ApplyOffer("provider", "test", prov)
			return nil
		},
	}

	ctx := &Context{}
	if _, err := MountAllAPI([]Plugin{p}, ctx, nil, nil); err != nil {
		t.Fatalf("MountAll: %v", err)
	}
	if ctx.Services().Resolve("provider") == nil {
		t.Fatal("Provider slot not populated")
	}
	offered, ok := ctx.Services().Resolve("provider").(Provider)
	if !ok {
		t.Fatal("offered provider does not satisfy the loop's Provider need")
	}
	if offered.ModelName() != "test-model" {
		t.Fatalf("expected model name %q, got %q", "test-model", offered.ModelName())
	}
	if infos := ctx.Inventory(); len(infos) != 1 || infos[0].Name != "provider" {
		t.Fatalf("expected 1 info entry for provider, got %v", infos)
	}
}

func TestMountAllCircularDep(t *testing.T) {
	a := testPlugin{name: "a", provides: []string{"a"}, requires: []string{"b"}, mount: func(c *Context) error { return nil }}
	b := testPlugin{name: "b", provides: []string{"b"}, requires: []string{"a"}, mount: func(c *Context) error { return nil }}

	_, err := MountAllAPI([]Plugin{a, b}, &Context{}, nil, nil)
	if err == nil {
		t.Fatal("expected circular dependency error")
	}
	if !strings.Contains(err.Error(), "circular") {
		t.Fatalf("expected circular dependency error, got %v", err)
	}
}

// TestMountAllPopulatesInfos verifies that MountAll fills.
func TestMountAllPopulatesInfos(t *testing.T) {
	p1 := testPlugin{
		name:     "tools-ext",
		provides: []string{"tools"},
		mount: func(ctx *Context) error {
			ctx.ToolProviders = append(ctx.ToolProviders, stubToolProvider{
				tools: map[string]core.Tool{
					"alpha": {Description: "alpha tool"},
					"beta":  {Description: "beta tool"},
				},
			})
			return nil
		},
	}
	p2 := testPlugin{
		name:     "cmd-ext",
		provides: []string{"cmd"},
		mount: func(ctx *Context) error {
			ctx.Commands = append(ctx.Commands,
				core.ExtensionCommand{Name: "/foo", Description: "foo command"},
				core.ExtensionCommand{Name: "/bar", Description: "bar command"},
			)
			return nil
		},
	}

	ctx := &Context{}
	if _, err := MountAllAPI([]Plugin{p1, p2}, ctx, nil, nil); err != nil {
		t.Fatalf("MountAll: %v", err)
	}

	infos := ctx.Inventory()
	if len(infos) != 2 {
		t.Fatalf("expected 2 infos, got %d", len(infos))
	}

	ti := infos[0]
	if ti.Name != "tools-ext" {
		t.Fatalf("expected tools-ext, got %q", ti.Name)
	}
	if ti.Tools != 2 {
		t.Fatalf("expected 2 tools, got %d", ti.Tools)
	}
	if ti.Commands != 0 {
		t.Fatalf("expected 0 commands, got %d", ti.Commands)
	}
	if len(ti.ToolList) != 2 {
		t.Fatalf("expected 2 tool entries, got %d", len(ti.ToolList))
	}
	if ti.ToolList[0].Name != "alpha" || ti.ToolList[0].Description != "alpha tool" {
		t.Fatalf("unexpected tool entry: %+v", ti.ToolList[0])
	}

	ci := infos[1]
	if ci.Name != "cmd-ext" {
		t.Fatalf("expected cmd-ext, got %q", ci.Name)
	}
	if ci.Tools != 0 {
		t.Fatalf("expected 0 tools, got %d", ci.Tools)
	}
	if ci.Commands != 2 {
		t.Fatalf("expected 2 commands, got %d", ci.Commands)
	}
}

// keyPlugin is a testPlugin that also declares a config section.
type keyPlugin struct {
	testPlugin
	desc string
	key  string
}

func (p keyPlugin) Description() string { return p.desc }
func (p keyPlugin) ConfigKey() string   { return p.key }

// mapSource is a ConfigSource backed by a plain map.
type mapSource map[string]any

func (m mapSource) ConfigSection(name string) (any, bool) {
	v, ok := m[name]
	return v, ok
}

// TestRouteConfigs covers the config router contract. Sections the host does not
// provide stay absent, plugins without a key or without the Describer capability
// contribute nothing, and a nil source routes nothing instead of panicking.
func TestRouteConfigs(t *testing.T) {
	src := mapSource{
		"store":  "store-section",
		"memory": "memory-section",
	}
	plugins := []Plugin{
		keyPlugin{testPlugin{name: "store", provides: []string{"store"}}, "sessions", "store"},
		keyPlugin{testPlugin{name: "memory", provides: []string{"memory"}}, "recalls", "memory"},
		keyPlugin{testPlugin{name: "notifications", provides: []string{"notifications"}}, "bell", "notifications"},
		keyPlugin{testPlugin{name: "tools", provides: []string{"tools"}}, "core tools", ""},
		testPlugin{name: "plain", mount: func(*Context) error { return nil }},
	}

	got := RouteConfigs(plugins, src)
	want := map[string]any{
		"store":  "store-section",
		"memory": "memory-section",
	}
	if len(got) != len(want) {
		t.Fatalf("RouteConfigs routed %d sections (%v), want %d", len(got), got, len(want))
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("RouteConfigs[%q] = %v, want %v", k, got[k], v)
		}
	}

	// A nil source routes nothing rather than panicking.
	if got := RouteConfigs(plugins, nil); len(got) != 0 {
		t.Fatalf("RouteConfigs(nil source) = %v, want empty", got)
	}
	// No plugins: empty map, no panic.
	if got := RouteConfigs(nil, src); len(got) != 0 {
		t.Fatalf("RouteConfigs(nil plugins) = %v, want empty", got)
	}
}
