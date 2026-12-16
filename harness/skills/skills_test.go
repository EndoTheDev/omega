package skills

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/testutil"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/terminal"
)

var (
	_ core.ToolProvider = (*SkillsProvider)(nil)
	_ agent.Plugin      = (*Plugin)(nil)
)

func makeSkillDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	skillDir := filepath.Join(dir, "test-skill")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\nname: Not The Folder\ndescription: A test skill\n---\nThis is the body.\n"
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLoadSkills(t *testing.T) {
	dir := makeSkillDir(t)
	sp := NewSkillsProvider(dir)
	skills, err := sp.LoadSkills(dir)
	if err != nil {
		t.Fatalf("LoadSkills: %v", err)
	}
	if len(skills) != 1 {
		t.Fatalf("expected 1 skill, got %d", len(skills))
	}
	if skills[0].Name != "test-skill" {
		t.Fatalf("expected name %q, got %q", "test-skill", skills[0].Name)
	}
	if skills[0].Description != "A test skill" {
		t.Fatalf("expected description %q, got %q", "A test skill", skills[0].Description)
	}
	if skills[0].Content != "This is the body." {
		t.Fatalf("expected content %q, got %q", "This is the body.", skills[0].Content)
	}
}

func TestLoadSkillsMissingDir(t *testing.T) {
	sp := NewSkillsProvider("/nonexistent")
	skills, err := sp.LoadSkills("/nonexistent")
	if err != nil {
		t.Fatalf("missing dir should return empty, got error: %v", err)
	}
	if skills != nil {
		t.Fatalf("expected nil skills for missing dir, got %v", skills)
	}
}

func TestLoadSkillsLegacyShapeNotLoaded(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "old-skill", "old-skill.md")
	if err := os.MkdirAll(filepath.Dir(legacy), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, []byte("---\ndescription: legacy shape\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeProperSkill(t, dir, "new-skill")

	sp := NewSkillsProvider(dir)
	skills, err := sp.LoadSkills(dir)
	if err != nil {
		t.Fatalf("LoadSkills: %v", err)
	}
	if len(skills) != 1 {
		t.Fatalf("expected 1 skill (legacy folder invisible), got %d: %+v", len(skills), skills)
	}
	if skills[0].Name != "new-skill" {
		t.Fatalf("expected new-skill, got %q", skills[0].Name)
	}
}

func TestWarnLegacyShape(t *testing.T) {
	dir := t.TempDir()
	writeProperSkill(t, dir, "proper-skill")
	legacyDir := filepath.Join(dir, "old-skill")
	if err := os.MkdirAll(legacyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "old-skill.md"), []byte("body\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	sp := NewSkillsProvider(dir)
	log := &captureLogger{}
	warned := sp.WarnLegacyShape(log)
	if len(warned) != 1 || warned[0] != "old-skill" {
		t.Fatalf("warned = %v, want [old-skill]", warned)
	}
	if len(log.msgs) != 1 {
		t.Fatalf("expected 1 log warning, got %d: %v", len(log.msgs), log.msgs)
	}
	if !strings.Contains(log.msgs[0], `skill "old-skill"`) || !strings.Contains(log.msgs[0], "rename the file to SKILL.md") {
		t.Fatalf("warning must name the skill and the rename, got: %q", log.msgs[0])
	}

	clean := NewSkillsProvider(makeSkillDir(t))
	log2 := &captureLogger{}
	if got := clean.WarnLegacyShape(log2); len(got) != 0 || len(log2.msgs) != 0 {
		t.Fatalf("proper shape must warn nothing, got %v / %v", got, log2.msgs)
	}
}

func TestPluginMountWarnsLegacyShape(t *testing.T) {
	dir := t.TempDir()
	legacyDir := filepath.Join(dir, "old-skill")
	if err := os.MkdirAll(legacyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "old-skill.md"), []byte("body\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	log := &captureLogger{}
	ctx := &core.Context{Configs: map[string]any{
		"skills": Config{Dir: dir},
	}}
	ctx.ApplyOffer("logger", "logging", log)
	if _, err := agent.MountAllAPI([]agent.Plugin{stubProvides{seam: "logger"}, stubProviderPlugin{}, NewPlugin()}, ctx, nil, nil); err != nil {
		t.Fatalf("api mount: %v", err)
	}
	if len(log.msgs) != 1 {
		t.Fatalf("expected 1 boot warning, got %d: %v", len(log.msgs), log.msgs)
	}
	if !strings.Contains(log.msgs[0], "old-skill") {
		t.Fatalf("boot warning must name the skill, got: %q", log.msgs[0])
	}
}

func writeProperSkill(t *testing.T, dir, name string) {
	t.Helper()
	skillDir := filepath.Join(dir, name)
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\nname: " + name + "\ndescription: the " + name + " skill\n---\nbody of " + name + "\n"
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

type captureLogger struct {
	msgs []string
}

func (c *captureLogger) Printf(format string, args ...any) {
	c.msgs = append(c.msgs, fmt.Sprintf(format, args...))
}

func (c *captureLogger) Warnf(format string, args ...any) {
	c.msgs = append(c.msgs, "WARN: "+fmt.Sprintf(format, args...))
}

func (c *captureLogger) Errorf(format string, args ...any) {
	c.msgs = append(c.msgs, "ERROR: "+fmt.Sprintf(format, args...))
}

func (c *captureLogger) Close() error { return nil }

func TestToolsRead(t *testing.T) {
	dir := makeSkillDir(t)
	sp := NewSkillsProvider(dir)
	tools := sp.Tools()
	if _, ok := tools["skills.read"]; !ok {
		t.Fatal("expected skills.read")
	}
	out, err := tools["skills.read"].Run(context.Background(), map[string]any{"name": "test-skill"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out == "" {
		t.Fatal("expected non-empty output")
	}
}

func TestToolsReadMissingName(t *testing.T) {
	sp := NewSkillsProvider(t.TempDir())
	tools := sp.Tools()
	_, err := tools["skills.read"].Run(context.Background(), map[string]any{"name": ""})
	if err == nil {
		t.Fatal("expected error for missing name")
	}
}

func TestHandleCommandSkills(t *testing.T) {
	dir := makeSkillDir(t)
	sp := NewSkillsProvider(dir)
	out, err := sp.HandleCommand(context.Background(), "/skills", "")
	if err != nil {
		t.Fatalf("HandleCommand: %v", err)
	}
	if out == "" {
		t.Fatal("expected non-empty command output")
	}
}

func TestHandleCommandUnknown(t *testing.T) {
	sp := NewSkillsProvider(t.TempDir())
	_, err := sp.HandleCommand(context.Background(), "/unknown", "")
	if err == nil {
		t.Fatal("expected error for unknown command")
	}
}

func TestPluginMount(t *testing.T) {
	dir := makeSkillDir(t)
	p := NewPlugin()
	log := &captureLogger{}
	ctx := &core.Context{CWD: dir}
	ctx.ApplyOffer("logger", "logging", log)
	if _, err := agent.MountAllAPI([]agent.Plugin{stubProvides{seam: "logger"}, stubProviderPlugin{}, p}, ctx, nil, nil); err != nil {
		t.Fatalf("api mount: %v", err)
	}
	if ctx.Services().Resolve("skills") == nil {
		t.Fatal("the skills offer is not populated")
	}
	if len(ctx.ToolProviders) != 1 {
		t.Fatalf("expected 1 tool provider, got %d", len(ctx.ToolProviders))
	}
	if len(ctx.Commands) != 2 {
		t.Fatalf("expected 2 commands (skills + curator), got %d", len(ctx.Commands))
	}
	if ctx.CommandHandler == nil {
		t.Fatal("CommandHandler not set")
	}
}

func TestPluginMountWithConfig(t *testing.T) {
	// The Configs map routes per-extension config. The nil-Configs path is covered above;
	// the config path is exercised in integration. This test just verifies Mount doesn't
	// panic with a nil Config.
	p := NewPlugin()
	log := &captureLogger{}
	ctx := &core.Context{}
	ctx.ApplyOffer("logger", "logging", log)
	if _, err := agent.MountAllAPI([]agent.Plugin{stubProvides{seam: "logger"}, stubProviderPlugin{}, p}, ctx, nil, nil); err != nil {
		t.Fatalf("api mount with nil config: %v", err)
	}
}

func TestRunReadDirNotConfigured(t *testing.T) {
	sp := &SkillsProvider{Dir: ""}
	tools := sp.Tools()
	_, err := tools["skills.read"].Run(context.Background(), map[string]any{"name": "whatever"})
	if err == nil {
		t.Fatal("expected error when skills directory not configured")
	}
	if !strings.Contains(err.Error(), "skills directory not configured") {
		t.Fatalf("expected 'skills directory not configured' error, got: %v", err)
	}
}

func TestRunReadSkillNotFound(t *testing.T) {
	dir := makeSkillDir(t)
	sp := NewSkillsProvider(dir)
	tools := sp.Tools()
	_, err := tools["skills.read"].Run(context.Background(), map[string]any{"name": "nonexistent"})
	if err == nil {
		t.Fatal("expected error for nonexistent skill")
	}
	if !strings.Contains(err.Error(), `skill "nonexistent" not found`) {
		t.Fatalf("expected 'not found' error, got: %v", err)
	}
	if !strings.Contains(err.Error(), "test-skill") {
		t.Fatalf("expected available listing to contain 'test-skill', got: %v", err)
	}
}

func TestRunReadSkillNotFoundEmptyDir(t *testing.T) {
	dir := t.TempDir()
	sp := NewSkillsProvider(dir)
	tools := sp.Tools()
	_, err := tools["skills.read"].Run(context.Background(), map[string]any{"name": "nonexistent"})
	if err == nil {
		t.Fatal("expected error for nonexistent skill")
	}
	if !strings.Contains(err.Error(), `skill "nonexistent" not found`) {
		t.Fatalf("expected 'not found' error, got: %v", err)
	}
}

func TestRunReadNonNotExistError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission-based tests are unreliable on Windows")
	}
	dir := t.TempDir()
	skillName := "badskill"
	skillDir := filepath.Join(dir, skillName)
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mdPath := filepath.Join(skillDir, "SKILL.md")
	if err := os.MkdirAll(mdPath, 0o755); err != nil {
		t.Fatal(err)
	}
	// SKILL.md here is a directory, not a file: revoke read on it so the open fails
	// with something other than IsNotExist.
	if err := os.Chmod(mdPath, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(mdPath, 0o755)
	})

	sp := NewSkillsProvider(dir)
	tools := sp.Tools()
	_, err := tools["skills.read"].Run(context.Background(), map[string]any{"name": skillName})
	if err == nil {
		t.Fatal("expected error for non-NotExist loadSkill failure")
	}
	if strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected non-NotExist error, got 'not found': %v", err)
	}
}

func TestScanSkillsNonNotExistError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission-based tests are unreliable on Windows")
	}
	dir := t.TempDir()
	// Create a subdirectory, then revoke all permissions on the parent so ReadDir fails.
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(dir, 0o755)
	})

	_, err := scanSkills(dir)
	if err == nil {
		t.Fatal("expected error from scanSkills with unreadable dir")
	}
	if os.IsNotExist(err) {
		t.Fatalf("expected non-NotExist error, got: %v", err)
	}
}

func TestScanSkillsLoadSkillNonNotExistError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission-based tests are unreliable on Windows")
	}
	dir := t.TempDir()
	skillName := "badload"
	skillDir := filepath.Join(dir, skillName)
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mdPath := filepath.Join(skillDir, "SKILL.md")
	if err := os.MkdirAll(mdPath, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(mdPath, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(mdPath, 0o755)
	})

	_, err := scanSkills(dir)
	if err == nil {
		t.Fatal("expected error from scanSkills with unreadable skill file")
	}
	if os.IsNotExist(err) {
		t.Fatalf("expected non-NotExist error, got: %v", err)
	}
	if !strings.Contains(err.Error(), skillName) {
		t.Fatalf("expected error to contain skill name %q, got: %v", skillName, err)
	}
}

func TestLoadSkillNoFrontmatter(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nofrontmatter.md")
	content := "This is just markdown.\nNo frontmatter here.\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := loadSkill(path)
	if err != nil {
		t.Fatalf("loadSkill: %v", err)
	}
	if s.Name != "" {
		t.Fatalf("expected empty name for no-frontmatter file, got %q", s.Name)
	}
	if s.Description != "" {
		t.Fatalf("expected empty description for no-frontmatter file, got %q", s.Description)
	}
	if !strings.Contains(s.Content, "This is just markdown.") {
		t.Fatalf("expected content to contain body text, got %q", s.Content)
	}
}

func TestLoadSkillLongLineFails(t *testing.T) {
	long := strings.Repeat("x", 70*1024)
	cases := map[string]string{
		"body":        "---\ndescription: long line\n---\n" + long + "\n",
		"first line":  long + "\nplain body\n",
		"frontmatter": "---\ndescription: " + long + "\n---\nbody\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "SKILL.md")
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			s, err := loadSkill(path)
			if err == nil {
				t.Fatalf("expected a line over 64 KB to fail the parse, got a %d-byte body", len(s.Content))
			}
			if !strings.Contains(err.Error(), path) {
				t.Fatalf("expected the error to name %s, got: %v", path, err)
			}
		})
	}
}

func TestParseSkillNormalUnchanged(t *testing.T) {
	s, err := parseSkill("x/SKILL.md", "---\ndescription: A skill\nauthor: agent\n---\nline one\nline two\n")
	if err != nil {
		t.Fatalf("parseSkill: %v", err)
	}
	if s.Description != "A skill" || s.Author != "agent" {
		t.Fatalf("expected description %q and author %q, got %q and %q", "A skill", "agent", s.Description, s.Author)
	}
	if s.Content != "line one\nline two" {
		t.Fatalf("expected content %q, got %q", "line one\nline two", s.Content)
	}
}

func TestHandleCommandEmptySkills(t *testing.T) {
	dir := t.TempDir()
	sp := NewSkillsProvider(dir)
	out, err := sp.HandleCommand(context.Background(), "/skills", "")
	if err != nil {
		t.Fatalf("HandleCommand: %v", err)
	}
	if !strings.Contains(out, "[no skills loaded]") {
		t.Fatalf("expected '[no skills loaded]' output, got %q", out)
	}
}

func TestPluginMountWithDirConfig(t *testing.T) {
	dir := makeSkillDir(t)
	p := NewPlugin()
	log := &captureLogger{}
	ctx := &core.Context{
		Configs: map[string]any{
			"skills": Config{Dir: dir},
		},
	}
	ctx.ApplyOffer("logger", "logging", log)
	if _, err := agent.MountAllAPI([]agent.Plugin{stubProvides{seam: "logger"}, stubProviderPlugin{}, p}, ctx, nil, nil); err != nil {
		t.Fatalf("api mount with config: %v", err)
	}
	if ctx.Services().Resolve("skills") == nil {
		t.Fatal("the skills offer is not populated")
	}
	sp, ok := ctx.Services().Resolve("skills").(*SkillsProvider)
	if !ok {
		t.Fatal("expected *SkillsProvider")
	}
	if sp.Dir != dir {
		t.Fatalf("expected Dir %q, got %q", dir, sp.Dir)
	}
	skills, err := sp.LoadSkills(dir)
	if err != nil {
		t.Fatalf("LoadSkills: %v", err)
	}
	if got := skillNames(skills); len(got) != 2 || !strings.Contains(strings.Join(got, ","), "test-skill") || !strings.Contains(strings.Join(got, ","), "chat-search") {
		t.Fatalf("LoadSkills(dir) = %v, want the configured skill beside the shipped chat-search skill", got)
	}
}

func TestPromptSections(t *testing.T) {
	sp := NewSkillsProvider(makeSkillDir(t))
	secs := sp.PromptSections(core.PromptBuildOptions{})
	if len(secs) != 1 {
		t.Fatalf("expected 1 section, got %d", len(secs))
	}
	s := secs[0]
	if s.Title != "Available Skills" {
		t.Errorf("Title = %q, want %q", s.Title, "Available Skills")
	}
	if s.Order != promptSectionOrder {
		t.Errorf("Order = %d, want %d", s.Order, promptSectionOrder)
	}
	want := "Call skills.read with a skill name to load its full content; skills.write creates a new skill and skills.update patches an existing one.\n" +
		"Before acting, consult this registry: load any skill whose description matches the task.\n" +
		"If a skill you used was missing steps, had wrong commands, or needed a pitfall you discovered mid-run, update it before you finish the turn.\n" +
		"After a difficult or iterative turn, offer to save a new skill.\n\n" +
		"- test-skill: A test skill\n"
	if s.Body != want {
		t.Errorf("Body = %q, want %q", s.Body, want)
	}

	empty := NewSkillsProvider(t.TempDir())
	if got := empty.PromptSections(core.PromptBuildOptions{Extensions: nil}); got != nil {
		t.Errorf("expected nil sections with no skills, got %v", got)
	}
}

// TestPromptSectionsObeyTheFold pins the prose law on the skills inventory: the lead
// sentence names the skills verbs, so a folded verb never renders, and an inventory whose
// every verb the fold switched off drops with them (a list nothing can load is a lie).
func TestPromptSectionsObeyTheFold(t *testing.T) {
	sp := NewSkillsProvider(makeSkillDir(t))

	// Reading off, writing on: the sentence keeps the writer and drops the reader.
	got := sp.PromptSections(core.PromptBuildOptions{DisabledTools: []string{"skills.read"}})
	if len(got) != 1 {
		t.Fatalf("read folded: sections = %v, want the inventory kept for skills.write", got)
	}
	// Reading off, writing on: the sentence keeps the writer and drops the reader, and each
	// law line leaves with its own verb.
	want := "skills.write creates a new skill and skills.update patches an existing one.\n" +
		"If a skill you used was missing steps, had wrong commands, or needed a pitfall you discovered mid-run, update it before you finish the turn.\n" +
		"After a difficult or iterative turn, offer to save a new skill.\n\n" +
		"- test-skill: A test skill\n"
	if got[0].Body != want {
		t.Errorf("read folded: Body = %q, want %q", got[0].Body, want)
	}

	// Only the writer left.
	got = sp.PromptSections(core.PromptBuildOptions{DisabledTools: []string{"skills.read", "skills.update"}})
	if len(got) != 1 {
		t.Fatalf("write only: sections = %v, want one", got)
	}
	want = "skills.write creates a new skill.\n" +
		"After a difficult or iterative turn, offer to save a new skill.\n\n" +
		"- test-skill: A test skill\n"
	if got[0].Body != want {
		t.Errorf("write only: Body = %q, want %q", got[0].Body, want)
	}

	// Every verb off: no section at all.
	if got := sp.PromptSections(core.PromptBuildOptions{DisabledTools: []string{"skills.read", "skills.write", "skills.update"}}); got != nil {
		t.Errorf("every verb folded: sections = %v, want none", got)
	}
}

func TestSkillsProviderImplementsPromptSectioner(t *testing.T) {
	var _ core.PromptSectioner = (*SkillsProvider)(nil)
}

func TestListSkillsSortedAndLive(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"bb", "aa"} {
		skillDir := filepath.Join(dir, name)
		if err := os.MkdirAll(skillDir, 0o755); err != nil {
			t.Fatal(err)
		}
		content := "---\nname: " + name + "\ndescription: the " + name + " skill\n---\nbody\n"
		if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sp := NewSkillsProvider(dir)
	skills, err := sp.ListSkills()
	if err != nil {
		t.Fatalf("ListSkills: %v", err)
	}
	if len(skills) != 2 || skills[0].Name != "aa" || skills[1].Name != "bb" {
		t.Fatalf("skills = %+v, want sorted [aa bb]", skills)
	}
}

func TestListSkillsMissingDirIsEmpty(t *testing.T) {
	sp := NewSkillsProvider(t.TempDir())
	skills, err := sp.ListSkills()
	if err != nil || len(skills) != 0 {
		t.Fatalf("ListSkills missing dir = (%v, %v), want empty, nil", skills, err)
	}
}

func TestSkillsProviderImplementsSkillsLister(t *testing.T) {
	var _ interface {
		SkillsEntries() (index map[string]string, contents map[string]string, err error)
	} = (*SkillsProvider)(nil)
}

func TestToolsWriteCreatesSkill(t *testing.T) {
	dir := t.TempDir()
	sp := NewSkillsProvider(dir)
	tools := sp.Tools()
	out, err := tools["skills.write"].Run(context.Background(), map[string]any{
		"name":        "fresh-skill",
		"description": "A fresh skill",
		"body":        "# fresh\n\nDo the thing.\n",
	})
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	if !strings.Contains(out, "created skill fresh-skill") {
		t.Fatalf("write out = %q", out)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "fresh-skill", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	content := string(raw)
	if !strings.HasPrefix(content, "---\ndescription: A fresh skill\nauthor: agent\n---\n") {
		t.Fatalf("SKILL.md frontmatter = %q", content)
	}
	skills, err := sp.LoadSkills("")
	if err != nil {
		t.Fatal(err)
	}
	if len(skills) != 1 || skills[0].Name != "fresh-skill" || skills[0].Description != "A fresh skill" {
		t.Fatalf("LoadSkills = %+v", skills)
	}
}

func TestToolsWriteRefusals(t *testing.T) {
	dir := t.TempDir()
	sp := NewSkillsProvider(dir)
	tools := sp.Tools()
	write := func(args map[string]any) error {
		full := map[string]any{"name": "s", "description": "d", "body": "b"}
		for k, v := range args {
			full[k] = v
		}
		_, err := tools["skills.write"].Run(context.Background(), full)
		return err
	}
	if err := write(map[string]any{"name": "a/b"}); err == nil || !strings.Contains(err.Error(), "single folder component") {
		t.Fatalf("path separator: %v", err)
	}
	if err := write(map[string]any{"name": ".hidden"}); err == nil || !strings.Contains(err.Error(), "single folder component") {
		t.Fatalf("dot dir: %v", err)
	}
	if err := write(map[string]any{"name": ""}); err == nil || !strings.Contains(err.Error(), "single folder component") {
		t.Fatalf("empty name: %v", err)
	}
	if err := write(map[string]any{"description": ""}); err == nil || !strings.Contains(err.Error(), "description is required") {
		t.Fatalf("empty description: %v", err)
	}
	if err := write(map[string]any{"description": "two\nlines"}); err == nil || !strings.Contains(err.Error(), "must be one line") {
		t.Fatalf("multiline description: %v", err)
	}
	if err := write(map[string]any{"body": ""}); err == nil || !strings.Contains(err.Error(), "body is required") {
		t.Fatalf("empty body: %v", err)
	}
	if err := write(map[string]any{"body": "---\nevil\n---\n"}); err == nil || !strings.Contains(err.Error(), `must not start with a "---" fence`) {
		t.Fatalf("fenced body: %v", err)
	}
	if err := write(map[string]any{"name": "s"}); err != nil {
		t.Fatalf("first write: %v", err)
	}
	if err := write(map[string]any{"name": "s"}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("duplicate write: %v", err)
	}
}

func TestToolsUpdateReplacesOnce(t *testing.T) {
	dir := makeSkillDir(t)
	sp := NewSkillsProvider(dir)
	tools := sp.Tools()
	out, err := tools["skills.update"].Run(context.Background(), map[string]any{
		"name": "test-skill", "old_text": "This is the body.", "new_text": "This is the NEW body.",
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if !strings.Contains(out, "replaced one occurrence") {
		t.Fatalf("update out = %q", out)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "test-skill", "SKILL.md"))
	if !strings.Contains(string(raw), "This is the NEW body.") {
		t.Fatalf("SKILL.md after update = %q", string(raw))
	}
	// the description survives (the replace never touched frontmatter)
	skills, _ := sp.LoadSkills("")
	if len(skills) != 1 || skills[0].Description != "A test skill" {
		t.Fatalf("LoadSkills after update = %+v", skills)
	}
}

func TestToolsUpdateFailurePaths(t *testing.T) {
	dir := makeSkillDir(t)
	sp := NewSkillsProvider(dir)
	tools := sp.Tools()
	update := func(args map[string]any) error {
		full := map[string]any{"name": "test-skill", "old_text": "x", "new_text": "y"}
		for k, v := range args {
			full[k] = v
		}
		_, err := tools["skills.update"].Run(context.Background(), full)
		return err
	}
	if err := update(map[string]any{"old_text": ""}); err == nil || !strings.Contains(err.Error(), `are required`) {
		t.Fatalf("missing old_text: %v", err)
	}
	if err := update(map[string]any{"old_text": "absent text"}); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("absent old_text: %v", err)
	}
	if err := update(map[string]any{"name": "nope"}); err == nil || !strings.Contains(err.Error(), `skill "nope" not found`) {
		t.Fatalf("unknown skill: %v", err)
	}
	if err := update(map[string]any{"old_text": "is", "new_text": "IS"}); err == nil || !strings.Contains(err.Error(), "must be unique") {
		t.Fatalf("ambiguous old_text: %v", err)
	}
	// the frontmatter guard: a replace that eats the opening fence dies.
	raw0, _ := os.ReadFile(filepath.Join(dir, "test-skill", "SKILL.md"))
	if err := update(map[string]any{"old_text": "-\nname", "new_text": "-gone"}); err == nil || !strings.Contains(err.Error(), "break the frontmatter") {
		t.Fatalf("frontmatter guard: %v", err)
	}
	raw1, _ := os.ReadFile(filepath.Join(dir, "test-skill", "SKILL.md"))
	if string(raw0) != string(raw1) {
		t.Fatal("the refused update must not have written the file")
	}
}

func TestToolsUpdatePatchesSharedWinner(t *testing.T) {
	shared := t.TempDir()
	own := t.TempDir()
	// same skill name in both: shared wins the merge law, so the update action must land.
	writeSKILL := func(base string) {
		if err := os.MkdirAll(filepath.Join(base, "dup-skill"), 0o755); err != nil {
			t.Fatal(err)
		}
		content := "---\ndescription: shared winner\n---\nshared body\n"
		if err := os.WriteFile(filepath.Join(base, "dup-skill", "SKILL.md"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeSKILL(shared)
	if err := os.MkdirAll(filepath.Join(own, "dup-skill"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(own, "dup-skill", "SKILL.md"), []byte("---\ndescription: own\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sp := &SkillsProvider{Dir: own, SharedDir: shared}
	tools := sp.Tools()
	out, err := tools["skills.update"].Run(context.Background(), map[string]any{
		"name": "dup-skill", "old_text": "shared body", "new_text": "patched",
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if !strings.Contains(out, "replaced one occurrence") {
		t.Fatalf("out = %q", out)
	}
	raw, _ := os.ReadFile(filepath.Join(shared, "dup-skill", "SKILL.md"))
	if !strings.Contains(string(raw), "patched") {
		t.Fatalf("shared SKILL.md after update = %q", string(raw))
	}
	ownRaw, _ := os.ReadFile(filepath.Join(own, "dup-skill", "SKILL.md"))
	if strings.Contains(string(ownRaw), "patched") {
		t.Fatal("the own copy must not be patched (shared wins the merge)")
	}
}

func TestDottedWirePin(t *testing.T) {
	sp := NewSkillsProvider(t.TempDir())
	tools := sp.Tools()
	want := []string{"skills.read", "skills.write", "skills.update", "skills.curate"}
	if len(tools) != len(want) {
		t.Fatalf("provider ships %d tools, want %v: %v", len(tools), want, tools)
	}
	for _, name := range want {
		tl, ok := tools[name]
		if !ok {
			t.Fatalf("%s missing from the provider map", name)
		}
		if len(tl.Actions) != 0 {
			t.Fatalf("%s carries Actions %v - the verb is the name, no action protocol", name, tl.Actions)
		}
		props := tl.Parameters["properties"].(map[string]any)
		if _, has := props["action"]; has {
			t.Fatalf("%s schema carries an action property - the verb IS the name", name)
		}
	}
	if _, has := tools["skills"]; has {
		t.Fatal("the flat `skills` tool must be gone (registry unification phase 2)")
	}
	// each verb's required list is exactly its own
	req := func(name string) []string {
		r, _ := tools[name].Parameters["required"].([]string)
		return r
	}
	if !reflect.DeepEqual(req("skills.read"), []string{"name"}) {
		t.Fatalf("skills.read required = %v, want [name]", req("skills.read"))
	}
	if !reflect.DeepEqual(req("skills.write"), []string{"name", "description", "body"}) {
		t.Fatalf("skills.write required = %v", req("skills.write"))
	}
	if !reflect.DeepEqual(req("skills.update"), []string{"name", "old_text", "new_text"}) {
		t.Fatalf("skills.update required = %v", req("skills.update"))
	}
	if r := req("skills.curate"); r != nil {
		t.Fatalf("skills.curate required = %v, want none (the bare call is the default pass)", r)
	}
}

type stubProvides struct {
	plugin agent.Plugin
	seam   string
}

func (s stubProvides) Name() string       { return "stub-" + s.seam }
func (s stubProvides) Provides() []string { return []string{s.seam} }
func (s stubProvides) Requires() []string { return nil }

func (s stubProvides) MountWithAPI(ctx *core.Context, api *agent.ExtensionAPI) error {
	_ = s.plugin
	return nil
}

type stubProviderPlugin struct{ prov agent.Provider }

func (stubProviderPlugin) Name() string       { return "stub-provider" }
func (stubProviderPlugin) Provides() []string { return []string{"provider"} }
func (stubProviderPlugin) Requires() []string { return nil }

func (s stubProviderPlugin) MountWithAPI(ctx *core.Context, api *agent.ExtensionAPI) error {
	if s.prov == nil {
		s.prov = testutil.New[agent.Provider]("test-model")
	}
	return api.Offer("provider", s.prov)
}

// Mount is a deliberate no-op: the stub never registers and is never dispatched
// (the API mount wins).
func (s stubProvides) Mount(ctx *core.Context) error { return nil }

// writeTestSkill writes one SKILL.md folder under root.
func writeTestSkill(t *testing.T, root, name, frontmatter string) {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "---\ndescription: " + name + " skill\n" + frontmatter + "---\nbody of " + name + "\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func skillNames(list []Skill) []string {
	out := make([]string, 0, len(list))
	for _, s := range list {
		out = append(out, s.Name)
	}
	return out
}

// TestCommandLineSkillsFollowTheMode pins the author: generated marker and the mode
// rule around it: one-tool turns the command-line skills on even when the allowlist is
// empty or does not name them; normal turns them off; a skill without the marker keeps
// following the normal allowlist rules in both modes.
func TestCommandLineSkillsFollowTheMode(t *testing.T) {
	dir := t.TempDir()
	writeTestSkill(t, dir, "plain", "author: agent\n")
	writeTestSkill(t, dir, "omega-cli", "author: generated\n")

	sp := NewSkillsProvider(dir)
	sp.AllowSet = true
	sp.Allow = nil // empty allowlist: no ordinary skills
	sp.SetMode(agent.ModeOneTool)
	loaded, err := sp.LoadSkills("")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got := skillNames(loaded); len(got) != 1 || got[0] != "omega-cli" {
		t.Fatalf("one-tool, empty allowlist: skills = %v, want [omega-cli]", got)
	}
	if _, err := sp.ReadSkill("omega-cli"); err != nil {
		t.Errorf("one-tool: ReadSkill(omega-cli) = %v, want the command-line skill readable", err)
	}

	sp.SetMode(agent.ModeNormal)
	loaded, err = sp.LoadSkills("")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got := skillNames(loaded); len(got) != 0 {
		t.Fatalf("normal, empty allowlist: skills = %v, want none (command-line skills off)", got)
	}
	if _, err := sp.ReadSkill("omega-cli"); err == nil {
		t.Error("normal: ReadSkill(omega-cli) succeeded, want the command-line skill refused")
	}

	// A non-marked skill follows the allowlist in both modes, unaffected by the mode.
	sp.Allow = []string{"plain"}
	for _, mode := range []string{agent.ModeOneTool, agent.ModeNormal} {
		sp.SetMode(mode)
		loaded, err = sp.LoadSkills("")
		if err != nil {
			t.Fatalf("load %s: %v", mode, err)
		}
		got := skillNames(loaded)
		want := []string{"plain"}
		if mode == agent.ModeOneTool {
			want = []string{"omega-cli", "plain"}
		}
		sort.Strings(got)
		sort.Strings(want)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("mode %s with allow=[plain]: skills = %v, want %v", mode, got, want)
		}
		if _, err := sp.ReadSkill("plain"); err != nil {
			t.Errorf("mode %s: plain skill unreadable: %v", mode, err)
		}
	}
}

// mountSkillsPlugin mounts the real skills capsule over dir and returns its provider.
func mountSkillsPlugin(t *testing.T, dir string) *SkillsProvider {
	t.Helper()
	ctx := &core.Context{Configs: map[string]any{"skills": Config{Dir: dir}}}
	ctx.ApplyOffer("logger", "logging", &captureLogger{})
	if _, err := agent.MountAllAPI([]agent.Plugin{stubProvides{seam: "logger"}, stubProviderPlugin{}, NewPlugin()}, ctx, nil, nil); err != nil {
		t.Fatalf("api mount: %v", err)
	}
	sp, ok := ctx.Services().Resolve("skills").(*SkillsProvider)
	if !ok {
		t.Fatal("the skills offer has the wrong shape")
	}
	return sp
}

// TestChatSearchSkillIsDiscoverableInTheRegistry: the skills capsule ships chat-search at
// mount, and the skill is an ordinary skill: it names itself in the registry and follows
// the agent's skills allowlist instead of the command-line marker.
func TestChatSearchSkillIsDiscoverableInTheRegistry(t *testing.T) {
	sp := mountSkillsPlugin(t, t.TempDir())

	list, err := sp.LoadSkills("")
	if err != nil {
		t.Fatalf("LoadSkills: %v", err)
	}
	var found *Skill
	for i := range list {
		if list[i].Name == "chat-search" {
			found = &list[i]
		}
	}
	if found == nil {
		t.Fatalf("chat-search missing from the registry: %v", skillNames(list))
	}
	if strings.TrimSpace(found.Description) == "" {
		t.Error("chat-search carries no description")
	}
	if found.Module != "skills" {
		t.Errorf("chat-search module = %q, want %q", found.Module, "skills")
	}
	if found.CommandLine() {
		t.Error("chat-search is a hand-written skill and must not carry the command-line marker")
	}
	if !strings.Contains(found.Content, "shell tool") {
		t.Error("chat-search body does not name the shell tool")
	}
	for _, other := range []string{"skills.", "files.", "store.", "web.", "process.", "view"} {
		if strings.Contains(found.Content, other) {
			t.Errorf("chat-search body names another tool (%q); it may name only the shell tool", other)
		}
	}

	// A normal skill: an allowlist that does not name it hides it; one that names it keeps it.
	sp.Allow, sp.AllowSet = []string{"something-else"}, true
	if got, err := sp.LoadSkills(""); err != nil || strings.Contains(strings.Join(skillNames(got), ","), "chat-search") {
		t.Fatalf("with an allowlist that omits chat-search: skills = %v, err = %v", skillNames(got), err)
	}
	sp.Allow = []string{"chat-search"}
	if got, err := sp.LoadSkills(""); err != nil || !strings.Contains(strings.Join(skillNames(got), ","), "chat-search") {
		t.Fatalf("with an allowlist naming chat-search: skills = %v, err = %v", skillNames(got), err)
	}
}

var chatSearchGrepLine = regexp.MustCompile(`(?m)^grep -rn .*$`)

// chatSearchCommand returns the search command line out of the shipped SKILL.md, so the
// shell test runs exactly the command the skill tells the agent to run.
func chatSearchCommand(t *testing.T) string {
	t.Helper()
	raw, err := fs.ReadFile(chatSearchSkillFS, "chat-search/SKILL.md")
	if err != nil {
		t.Fatalf("read shipped SKILL.md: %v", err)
	}
	body := strings.ReplaceAll(string(raw), "\r\n", "\n")
	lines := chatSearchGrepLine.FindAllString(body, -1)
	if len(lines) != 1 {
		t.Fatalf("SKILL.md holds %d grep -rn lines, want one search command", len(lines))
	}
	if !strings.Contains(lines[0], "WORD") {
		t.Fatalf("SKILL.md search command %q has no WORD placeholder", lines[0])
	}
	return lines[0]
}

// TestChatSearchSkillCommandFindsAWordThroughTheShell: a small JSONL session file in a
// test home, searched through the shell tool with the skill's own command, finds the
// word and names the chat file.
func TestChatSearchSkillCommandFindsAWordThroughTheShell(t *testing.T) {
	home := t.TempDir()
	sessions := filepath.Join(home, "data", "sessions")
	if err := os.MkdirAll(sessions, 0o755); err != nil {
		t.Fatal(err)
	}
	writeSessionFile(t, sessions, "chat-a", []string{
		`{"v":1,"kind":"session","session":"chat-a","created_at":"2026-12-01T00:00:00Z"}`,
		`{"v":1,"kind":"message","session":"chat-a","id":1,"role":"user","payload":{"role":"user","content":"remember the pineapple"},"at":"2026-12-01T00:00:01Z"}`,
	})
	writeSessionFile(t, sessions, "chat-b", []string{
		`{"v":1,"kind":"session","session":"chat-b","created_at":"2026-12-01T00:00:00Z"}`,
		`{"v":1,"kind":"message","session":"chat-b","id":1,"role":"assistant","payload":{"role":"assistant","content":"nothing to see here"},"at":"2026-12-01T00:00:02Z"}`,
	})
	t.Setenv("OMEGA_HOME", home)

	if runtime.GOOS == "windows" {
		// The skill's search command is POSIX sh; the shell tool's Windows default is cmd.
		t.Cleanup(func() { _ = terminal.SetShell("") })
		if err := terminal.SetShell("git-bash"); err != nil {
			t.Skipf("chat-search command needs a POSIX shell: %v", err)
		}
	}
	command := strings.Replace(chatSearchCommand(t), "WORD", "pineapple", 1)
	reg := terminal.NewRegistry(terminal.RegistryConfig{Home: t.TempDir(), KillGraceSeconds: 1})
	t.Cleanup(reg.Close)
	out, err := terminal.NewShellProvider(nil, reg).RunShell(context.Background(), map[string]any{"command": command})
	if err != nil {
		t.Fatalf("shell.run %q: %v (output %q)", command, err, out)
	}
	if !strings.Contains(out, "pineapple") {
		t.Fatalf("search output %q does not carry the matching line", out)
	}
	if !strings.Contains(out, "chat-a.jsonl") {
		t.Fatalf("search output %q does not name the chat file chat-a.jsonl", out)
	}
	if strings.Contains(out, "chat-b.jsonl") {
		t.Fatalf("search output %q names chat-b.jsonl, which holds no match", out)
	}
}

func writeSessionFile(t *testing.T, dir, id string, lines []string) {
	t.Helper()
	path := filepath.Join(dir, id+".jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}
