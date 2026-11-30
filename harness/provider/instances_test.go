package provider

import (
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// TestInstanceResolution: the resolver serves the serving row as the receiver and every
// other configured row by name; an unknown name answers (nil, false) - the shell turns
// that into a loud failure, never a fallback to another row.
func TestInstanceResolution(t *testing.T) {
	prov := (&Plugin{}).mountForTest(t, Config{
		Type:      "ollama",
		ModelName: "main",
		Serving:   "home",
		Instances: map[string]Config{
			"backup": {Type: "openai", Host: "https://api.openai.example", APIKey: "k"},
		},
	})
	inst, ok := prov.(agent.ProviderInstances)
	if !ok {
		t.Fatal("mounted provider must satisfy agent.ProviderInstances")
	}
	backup, ok := inst.Instance("backup")
	if !ok {
		t.Fatal("configured instance did not resolve")
	}
	if backup.ModelName() != "" {
		t.Fatalf("instance model = %q, want empty (named endpoints carry no model)", backup.ModelName())
	}
	if backup, _ := inst.Instance("backup"); backup.ModelName() != "" {
		t.Fatal("second resolution must return the same named instance")
	}
	if got, ok := inst.Instance("gone"); ok || got != nil {
		t.Fatal("unknown instance must answer (nil, false) - the shell turns that into a loud failure")
	}
	// the serving row resolves to the receiver itself
	if self, ok := inst.Instance("home"); !ok || self == nil || self.ModelName() != "main" {
		t.Fatal("the serving row must resolve to the base provider")
	}
	// the run gate: a served stack answers the base
	served, ok := prov.(agent.ProviderServing)
	if !ok {
		t.Fatal("mounted provider must satisfy agent.ProviderServing")
	}
	if got, ok := served.Serving(); !ok || got == nil || got.ModelName() != "main" {
		t.Fatalf("Serving() = %v, %v; want the base provider", got, ok)
	}
	copied, ok := prov.WithModel("other").(agent.ProviderInstances)
	if !ok {
		t.Fatal("WithModel copy lost the instances resolver shape")
	}
	if inst2, ok := copied.Instance("backup"); !ok || inst2.ModelName() != "" {
		t.Fatal("derived copy does not resolve the named instance")
	}
	// InstanceNames: the serving row first, then the named rows sorted
	names, ok := prov.(agent.ProviderInstanceNames)
	if !ok {
		t.Fatal("mounted provider must satisfy agent.ProviderInstanceNames")
	}
	if got := names.InstanceNames(); len(got) != 2 || got[0] != "home" || got[1] != "backup" {
		t.Fatalf("InstanceNames() = %v, want [home backup]", got)
	}
}

// A row literally named "default" is an ordinary row - the name is not magic. Only the
// config's pick decides what serves.
func TestDefaultNameIsNotMagic(t *testing.T) {
	prov := (&Plugin{}).mountForTest(t, Config{
		Type:    "ollama",
		Serving: "work",
		Instances: map[string]Config{
			"default": {Type: "openai", Host: "https://api.openai.example", APIKey: "k"},
		},
	})
	inst := prov.(agent.ProviderInstances)
	named, ok := inst.Instance("default")
	if !ok || named == nil || named.ModelName() != "" {
		t.Fatal("a row named default must resolve as the named row, not the receiver")
	}
	if self, ok := inst.Instance("work"); !ok || self == nil {
		t.Fatal("the picked row must resolve to the receiver")
	}
	if names := prov.(agent.ProviderInstanceNames).InstanceNames(); len(names) != 2 || names[0] != "work" || names[1] != "default" {
		t.Fatalf("InstanceNames() = %v, want [work default]", names)
	}
}

// A stack with no pick has no serving provider: Serving() answers false, the named rows
// still list for the pickers, and a stream fails loudly instead of calling an endpoint.
func TestNoServingPickFailsLoudly(t *testing.T) {
	prov := (&Plugin{}).mountForTest(t, Config{
		Type: "ollama",
		Instances: map[string]Config{
			"backup": {Type: "openai", Host: "https://api.openai.example"},
		},
	})
	if _, ok := prov.(agent.ProviderServing).Serving(); ok {
		t.Fatal("an unpicked stack must answer Serving() false")
	}
	if names := prov.(agent.ProviderInstanceNames).InstanceNames(); len(names) != 1 || names[0] != "backup" {
		t.Fatalf("InstanceNames() = %v, want [backup] (the stack still lists)", names)
	}
	if inst, ok := prov.(agent.ProviderInstances).Instance("backup"); !ok || inst == nil {
		t.Fatal("a named row must stay resolvable with no pick")
	}
	var end core.StreamEnd
	for ev := range prov.Stream(t.Context(), nil, nil) {
		if e, ok := ev.(core.StreamEnd); ok {
			end = e
		}
	}
	if end.FinishReason != "error" || end.Error != "no provider configured" {
		t.Fatalf("unserved stream end = %+v, want the loud no-provider error", end)
	}
}

// A zero-row stack: nothing serves, nothing lists, and the picker sees no provider.
func TestEmptyStackHasNoServingProvider(t *testing.T) {
	prov := (&Plugin{}).mountForTest(t, Config{Type: "ollama"})
	if _, ok := prov.(agent.ProviderServing).Serving(); ok {
		t.Fatal("an empty stack must answer Serving() false")
	}
	if names := prov.(agent.ProviderInstanceNames).InstanceNames(); len(names) != 0 {
		t.Fatalf("InstanceNames() = %v, want none", names)
	}
}

// mountForTest mounts through agent.MountAllAPI.
func (p *Plugin) mountForTest(t *testing.T, cfg Config) agent.Provider {
	t.Helper()
	ctx := &core.Context{Configs: map[string]any{"provider": cfg}}
	if _, err := agent.MountAllAPI([]agent.Plugin{p}, ctx, nil, nil); err != nil {
		t.Fatalf("api mount: %v", err)
	}
	return ctx.Services().Resolve("provider").(agent.Provider)
}
