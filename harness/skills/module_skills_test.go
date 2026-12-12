package skills

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// skillContributor is the consumer-owned face of the skills service: a capsule that
// brings skills declares this inside its own package and type-asserts the "skills"
// offer to it. Nothing here is a core type, so no seam shape is exported.
type skillContributor interface {
	ContributeSkills(module string, root fs.FS) error
	WithdrawSkills(module string)
}

// probeSkillModule is this card's test capsule: it offers one skill and one part below
// it at mount, and withdraws the set in its Dismount the way a real capsule does.
type probeSkillModule struct {
	root fs.FS
}

func (m *probeSkillModule) Name() string       { return "probe-module" }
func (m *probeSkillModule) Provides() []string { return nil }
func (m *probeSkillModule) Requires() []string { return []string{"skills"} }
func (m *probeSkillModule) Toggleable() bool   { return true }

func (m *probeSkillModule) MountWithAPI(ctx *core.Context, api *agent.ExtensionAPI) error {
	c, ok := ctx.Services().Resolve("skills").(skillContributor)
	if !ok {
		return fmt.Errorf(`seam "skills": the offer carries no skill contribution face`)
	}
	return c.ContributeSkills(m.Name(), m.root)
}

func (m *probeSkillModule) Dismount(ctx *core.Context) error {
	if c, ok := ctx.Services().Resolve("skills").(skillContributor); ok {
		c.WithdrawSkills(m.Name())
	}
	return nil
}

func probeTree() fs.FS {
	return fstest.MapFS{
		"probe/SKILL.md":      {Data: []byte("---\ndescription: brought by the probe module\n---\nprobe body\n")},
		"probe/part/SKILL.md": {Data: []byte("---\ndescription: a part of the probe module's skill\n---\npart body\n")},
	}
}

func mountProbe(t *testing.T, userDir string) (*core.Context, *agent.Registry, *probeSkillModule, *SkillsProvider) {
	t.Helper()
	ctx := &core.Context{Configs: map[string]any{"skills": Config{Dir: userDir}}}
	ctx.ApplyOffer("logger", "logging", &captureLogger{})
	mod := &probeSkillModule{root: probeTree()}
	reg, err := agent.MountAllAPI([]agent.Plugin{stubProvides{seam: "logger"}, stubProviderPlugin{}, NewPlugin(), mod}, ctx, nil, nil)
	if err != nil {
		t.Fatalf("api mount: %v", err)
	}
	sp, ok := ctx.Services().Resolve("skills").(*SkillsProvider)
	if !ok {
		t.Fatalf("skills offer has shape %T", ctx.Services().Resolve("skills"))
	}
	return ctx, reg, mod, sp
}

// skillsCLI drives the `omega skills` verbs through their real dispatch, the way the
// binary's subcommand does.
func skillsCLI(t *testing.T, sp *SkillsProvider, args ...string) (string, error) {
	t.Helper()
	var buf bytes.Buffer
	err := runSkillsCLI(sp, args, &buf, strings.NewReader(""))
	return buf.String(), err
}

func skillsTable(t *testing.T, sp *SkillsProvider) string {
	t.Helper()
	out, err := skillsCLI(t, sp, "list")
	if err != nil {
		t.Fatalf("skills list: %v", err)
	}
	return out
}

// promptPart is the "Available Skills" part of the system prompt.
func promptPart(t *testing.T, sp *SkillsProvider) string {
	t.Helper()
	for _, s := range sp.PromptSections(core.PromptBuildOptions{}) {
		if s.Title == "Available Skills" {
			return s.Body
		}
	}
	return ""
}

func TestModuleSkillsStandInTheReadFacesUntilTheModuleGoesOff(t *testing.T) {
	userDir := t.TempDir()
	writeSkill(t, userDir, "user-skill", "the user's own skill")
	ctx, reg, mod, sp := mountProbe(t, userDir)
	read := func(name string) (string, error) {
		return sp.Tools()["skills.read"].Run(context.Background(), map[string]any{"name": name})
	}

	// Face 1: `omega skills list`, beside the user's own skill.
	list := skillsTable(t, sp)
	for _, want := range []string{"probe", "brought by the probe module", "part", "a part of the probe module's skill", "user-skill"} {
		if !strings.Contains(list, want) {
			t.Fatalf("skills list with the module on lacks %q:\n%s", want, list)
		}
	}

	// Face 2: skills.read, the skill and the part below it.
	out, err := read("probe")
	if err != nil {
		t.Fatalf("skills.read probe: %v", err)
	}
	if !strings.Contains(out, "probe body") || !strings.Contains(out, "module probe-module") {
		t.Fatalf("skills.read probe = %q, want the body and the owning module", out)
	}
	if out, err = read("part"); err != nil || !strings.Contains(out, "part body") {
		t.Fatalf("skills.read part = %q / %v, want the part body", out, err)
	}
	// The CLI read face prints the body only.
	if cliOut, err := skillsCLI(t, sp, "read", "probe"); err != nil || !strings.Contains(cliOut, "probe body") {
		t.Fatalf("omega skills read probe = %q / %v, want the body", cliOut, err)
	}

	// Face 3: the Available Skills part of the system prompt.
	if part := promptPart(t, sp); !strings.Contains(part, "- probe: brought by the probe module") {
		t.Fatalf("Available Skills with the module on = %q", part)
	}

	// Refusals: both write verbs name the module, and no user folder shadows it.
	_, err = sp.Tools()["skills.write"].Run(context.Background(), map[string]any{
		"name": "probe", "description": "mine now", "body": "hijacked",
	})
	if err == nil || !strings.Contains(err.Error(), "probe-module") {
		t.Fatalf("skills.write on a module skill = %v, want a refusal naming probe-module", err)
	}
	_, err = sp.Tools()["skills.update"].Run(context.Background(), map[string]any{
		"name": "probe", "old_text": "probe body", "new_text": "hijacked",
	})
	if err == nil || !strings.Contains(err.Error(), "probe-module") {
		t.Fatalf("skills.update on a module skill = %v, want a refusal naming probe-module", err)
	}
	if _, err := sp.SaveSkill("probe", "mine now", "hijacked\n"); err == nil || !strings.Contains(err.Error(), "probe-module") {
		t.Fatalf("tab save on a module skill = %v, want a refusal naming probe-module", err)
	}
	err = runSkillsCLI(sp, []string{"write", "probe", "--description", "mine now", "--content", "hijacked"}, io.Discard, strings.NewReader(""))
	if err == nil || !strings.Contains(err.Error(), "probe-module") {
		t.Fatalf("skills write CLI on a module skill = %v, want a refusal naming probe-module", err)
	}
	if _, err := os.Stat(filepath.Join(userDir, "probe")); !os.IsNotExist(err) {
		t.Fatalf("a refused write left a user folder behind: %v", err)
	}

	// The switch: off drops the whole set from all three faces.
	if err := reg.Toggle(ctx, mod.Name(), false, core.StartDeps{}); err != nil {
		t.Fatalf("switch the module off: %v", err)
	}
	list = skillsTable(t, sp)
	if strings.Contains(list, "probe") {
		t.Fatalf("skills list after the switch still names the module's skill:\n%s", list)
	}
	if !strings.Contains(list, "user-skill") {
		t.Fatalf("the user's own skill left with the module:\n%s", list)
	}
	if _, err := read("probe"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("skills.read after the switch = %v, want not found", err)
	}
	if part := promptPart(t, sp); strings.Contains(part, "probe") {
		t.Fatalf("Available Skills after the switch still names the module's skill: %q", part)
	}
}

func TestUserSkillWinsTheNameAModuleBrought(t *testing.T) {
	userDir := t.TempDir()
	writeSkill(t, userDir, "probe", "the user's own probe")
	_, _, _, sp := mountProbe(t, userDir)

	list := skillsTable(t, sp)
	if !strings.Contains(list, "the user's own probe") || strings.Contains(list, "brought by the probe module") {
		t.Fatalf("the user's skill must win the name in the list:\n%s", list)
	}
	out, err := sp.Tools()["skills.read"].Run(context.Background(), map[string]any{"name": "probe"})
	if err != nil || !strings.Contains(out, "body of probe") {
		t.Fatalf("skills.read probe = %q / %v, want the user's file", out, err)
	}
	// The user's file keeps its write door: only a module-owned name is refused.
	if _, err := sp.SaveSkill("probe", "rewritten by its owner", "# probe\n\nnew body\n"); err != nil {
		t.Fatalf("the user's own skill became read-only: %v", err)
	}
}

func TestContributeSkillsLaws(t *testing.T) {
	sp := NewSkillsProvider(t.TempDir())
	if err := sp.ContributeSkills("bad/name", probeTree()); err == nil {
		t.Fatal("a module name with a separator must be refused")
	}
	if err := sp.ContributeSkills("probe-module", nil); err == nil {
		t.Fatal("a contribution without an fs must be refused")
	}
	rootLevel := fstest.MapFS{"SKILL.md": {Data: []byte("---\ndescription: too deep\n---\nbody\n")}}
	if err := sp.ContributeSkills("probe-module", rootLevel); err == nil {
		t.Fatal("a SKILL.md at the contribution root must be refused, not skipped")
	}
	if err := sp.ContributeSkills("probe-module", probeTree()); err != nil {
		t.Fatalf("ContributeSkills: %v", err)
	}
	skills, err := sp.LoadSkills("")
	if err != nil || len(skills) != 2 {
		t.Fatalf("LoadSkills with a contribution = %v / %v, want the skill and its part", names(skills), err)
	}
	sp.WithdrawSkills("probe-module")
	if skills, _ = sp.LoadSkills(""); len(skills) != 0 {
		t.Fatalf("LoadSkills after WithdrawSkills = %v, want none", names(skills))
	}
}
