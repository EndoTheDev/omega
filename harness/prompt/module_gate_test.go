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

// TestPromptModuleOffSplitsTheGuideline: the line that names two modules keeps only the
// half still on the wire.
func TestPromptModuleOffSplitsTheGuideline(t *testing.T) {
	const whole = "Use tools to read files and run commands before making assumptions."
	const readOnly = "Use tools to read files before making assumptions."
	const shellOnly = "Use tools to run commands before making assumptions."

	skillDir := filepath.Join(t.TempDir(), "skills")
	if got := renderSwitch(t, switchContext(t, skillDir)); !strings.Contains(got, whole) {
		t.Fatalf("all-on prompt lost the whole guideline:\n%s", got)
	}

	noShell := renderSwitch(t, switchContext(t, skillDir, "terminal"))
	if !strings.Contains(noShell, readOnly) || strings.Contains(noShell, "run commands") {
		t.Fatalf("terminal off: want the files half only:\n%s", noShell)
	}

	noFiles := renderSwitch(t, switchContext(t, skillDir, "files"))
	if !strings.Contains(noFiles, shellOnly) || strings.Contains(noFiles, "read files") {
		t.Fatalf("files off: want the shell half only:\n%s", noFiles)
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
