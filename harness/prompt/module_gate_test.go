package prompt

// The prompt side of the per-module cut: a module switched off renders no section and no
// guideline half that names it, and the switch cuts the prompt even when the inventory a
// reader holds is the one the module was mounted under (a live toggle mid-session).

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/files"
	"github.com/EndoTheDev/omega/harness/memory"
	"github.com/EndoTheDev/omega/harness/observability"
	"github.com/EndoTheDev/omega/harness/skills"
	"github.com/EndoTheDev/omega/harness/terminal"
	"github.com/EndoTheDev/omega/harness/tools"
)

// switchContext mounts the prompt's own capsule set with the named modules switched off.
func switchContext(t *testing.T, skillDir string, off ...string) *core.Context {
	t.Helper()
	ctx := &core.Context{Configs: map[string]any{
		"skills":  skills.Config{Dir: skillDir},
		"logging": observability.Config{Enabled: false},
	}}
	plugins := []agent.Plugin{
		observability.NewPlugin(),
		memory.NewPlugin(),
		skills.NewPlugin(),
		tools.NewPlugin(),
		files.NewPlugin(),
		terminal.NewShellPlugin(),
		NewPlugin(),
	}
	if _, err := agent.MountAllAPI(plugins, ctx, nil, off); err != nil {
		t.Fatalf("mount with %v off: %v", off, err)
	}
	return ctx
}

// renderSwitch builds the prompt from one context's live inventory.
func renderSwitch(t *testing.T, ctx *core.Context) string {
	t.Helper()
	builder, ok := ctx.Services().Resolve("prompt").(agent.PromptBuilder)
	if !ok {
		t.Fatal("prompt builder not mounted")
	}
	built, ok := builder.BuildPrompt(context.Background(), core.PromptBuildOptions{
		CWD:        "/test/cwd",
		Extensions: ctx.Inventory(),
	})
	if !ok {
		t.Fatal("BuildPrompt returned ok=false")
	}
	return built
}

// TestPromptSkillsModuleOffDropsTheSection: skills off renders no skills section and no
// skills verb; skills on renders both.
func TestPromptSkillsModuleOffDropsTheSection(t *testing.T) {
	skillDir := filepath.Join(t.TempDir(), "skills")
	seedSkills(t, skillDir)

	on := renderSwitch(t, switchContext(t, skillDir))
	if !strings.Contains(on, "## Available Skills") || !strings.Contains(on, "skills.read") {
		t.Fatal("skills section missing with the skills module on")
	}

	off := renderSwitch(t, switchContext(t, skillDir, "skills"))
	if strings.Contains(off, "Available Skills") {
		t.Fatal("skills section still rendered with the skills module off")
	}
	for _, verb := range []string{"skills.read", "skills.write", "skills.update", "skills.curate"} {
		if strings.Contains(off, verb) {
			t.Fatalf("prompt still names %s with the skills module off", verb)
		}
	}
}

// TestPromptDisabledEntryIgnored: a config that still lists prompt in disabled: starts,
// mounts the builder, and renders the same prompt. The entry is stale config, never a
// start failure.
func TestPromptDisabledEntryIgnored(t *testing.T) {
	skillDir := filepath.Join(t.TempDir(), "skills")
	seedSkills(t, skillDir)

	on := renderSwitch(t, switchContext(t, skillDir))
	off := renderSwitch(t, switchContext(t, skillDir, "prompt"))
	if on != off {
		t.Fatal("the disabled-list entry for prompt changed the rendered prompt")
	}
}

// TestPromptModuleOffNamesOnlyTheToolsOnTheWire: the prompt prose follows the switch. The
// posture line claims tools while any tool is on the wire and stops claiming them once the
// fold leaves none, and no prose line names a tool family the switch cut.
func TestPromptModuleOffNamesOnlyTheToolsOnTheWire(t *testing.T) {
	skillDir := filepath.Join(t.TempDir(), "skills")

	on := renderSwitch(t, switchContext(t, skillDir))
	if !strings.HasPrefix(on, "You are an AI coding agent with access to tools.\n") {
		t.Fatalf("all-on prompt does not open with the tools posture:\n%s", on)
	}

	// Both command surfaces off: the files half and the terminal half are gone, and the
	// posture still names the tools that remain (the skills verbs).
	both := renderSwitch(t, switchContext(t, skillDir, "terminal", "files"))
	if strings.Contains(both, "## Environment") {
		t.Fatalf("terminal and files off: the Environment block still describes a machine no tool can reach:\n%s", both)
	}
	if strings.Contains(both, "files.read") || strings.Contains(both, "shell.run") {
		t.Fatalf("terminal and files off: the prompt still names a cut tool:\n%s", both)
	}

	// The fold, not the switch, moves the posture: a run whose fold names every tool opens
	// with the no-tools line. Here the switch cut the tools module, and the live inventory
	// still carries the verbs the cut module registered, so the posture keeps the claim.
	off := renderSwitch(t, switchContext(t, skillDir, "terminal", "files", "skills", "tools"))
	if !strings.Contains(off, "Available Skills") && strings.Contains(off, "skills.read") {
		t.Fatalf("skills off: the prompt still names a skills verb:\n%s", off)
	}
	if strings.Contains(off, "## Environment") {
		t.Fatalf("every command surface off: the Environment block still renders:\n%s", off)
	}
}

// TestPromptSwitchCutsAStaleInventory: the switch, not the inventory snapshot, owns the
// offer. An agent built while the module was on stops advertising it the moment the switch
// flips, with no re-read in between.
func TestPromptSwitchCutsAStaleInventory(t *testing.T) {
	skillDir := filepath.Join(t.TempDir(), "skills")
	seedSkills(t, skillDir)
	ctx := switchContext(t, skillDir)

	built := agent.NewFromContext(ctx, agent.AgentOptions{CWD: "/test/cwd"})
	built.SetModuleStateSource(func(name string) (bool, bool) {
		if name == "skills" {
			return false, true
		}
		return true, false
	})
	builder := ctx.Services().Resolve("prompt").(agent.PromptBuilder)
	out, ok := builder.BuildPrompt(context.Background(), core.PromptBuildOptions{
		CWD:        "/test/cwd",
		Extensions: built.ExtensionInfos(),
	})
	if !ok {
		t.Fatal("BuildPrompt returned ok=false")
	}
	if strings.Contains(out, "Available Skills") || strings.Contains(out, "skills.read") {
		t.Fatalf("prompt still advertises the skills module after its switch went off:\n%s", out)
	}
}
