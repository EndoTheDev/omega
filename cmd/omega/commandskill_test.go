package main

// commandskill_test.go: the generated command skill's contract.
//
//   - coverage: every command record of the table (built-ins plus the mounted capsules)
//     is named in the index and described in its category sub-skill, and an entry that
//     names a command nobody registered fails by name.
//   - rebuild: changing a command record rewrites the skill text; a second run of the
//     same records writes nothing.
//   - frontmatter and mode: every generated SKILL.md carries `author: generated` and the
//     skills service therefore loads the set in one-tool mode only.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/harness/skills"
)

// commandSkillIndexEntry matches one command line of the generated index:
// "- `omega <name>` - <summary>".
var commandSkillIndexEntry = regexp.MustCompile("(?m)^- `omega ([a-z0-9][a-z0-9-]*)` - ")

// commandSkillSection matches one command heading of a generated sub-skill:
// "## omega <name>".
var commandSkillSection = regexp.MustCompile("(?m)^## omega ([a-z0-9][a-z0-9-]*)$")

// commandSkillCoverage checks a generated set against the command records: every record
// is named in the index and described under its category sub-skill, and every entry the
// skill names is a record that exists. It returns one problem line per miss, so a test
// fails by name.
func commandSkillCoverage(records []commandSkillDoc, index string, subskills map[string]string) []string {
	var problems []string
	real := make(map[string]bool, len(records))
	for _, r := range records {
		real[r.Doc.Name] = true
	}
	indexed := map[string]bool{}
	for _, m := range commandSkillIndexEntry.FindAllStringSubmatch(index, -1) {
		indexed[m[1]] = true
		if !real[m[1]] {
			problems = append(problems, fmt.Sprintf("index names command %q, which is not a command record", m[1]))
		}
	}
	described := map[string]bool{}
	for file, body := range subskills {
		for _, m := range commandSkillSection.FindAllStringSubmatch(body, -1) {
			described[m[1]] = true
			if !real[m[1]] {
				problems = append(problems, fmt.Sprintf("%s describes command %q, which is not a command record", file, m[1]))
			}
		}
	}
	for _, r := range records {
		d := r.Doc
		if !indexed[d.Name] {
			problems = append(problems, fmt.Sprintf("command %q is missing from the index", d.Name))
		}
		if !described[d.Name] {
			problems = append(problems, fmt.Sprintf("command %q is not described in a category sub-skill", d.Name))
			continue
		}
		body, ok := subskills[commandSkillCategoryFor(r).SkillName()]
		if !ok {
			problems = append(problems, fmt.Sprintf("command %q has no sub-skill %q", d.Name, commandSkillCategoryFor(r).SkillName()))
			continue
		}
		for _, want := range append([]string{d.Summary, d.Example}, d.Usage...) {
			if !strings.Contains(body, want) {
				problems = append(problems, fmt.Sprintf("command %q sub-skill is missing %q", d.Name, want))
			}
		}
	}
	sort.Strings(problems)
	return problems
}

// readSkillText reads one SKILL.md, failing the test with the path on error.
func readSkillText(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(raw)
}

// readGeneratedSubskills reads every generated category sub-skill by skill name.
func readGeneratedSubskills(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir %s: %v", dir, err)
	}
	out := map[string]string{}
	for _, e := range entries {
		if !e.IsDir() || e.Name() == commandSkillName || !strings.HasPrefix(e.Name(), commandSkillName+"-") {
			continue
		}
		out[e.Name()] = readSkillText(t, filepath.Join(dir, e.Name(), "SKILL.md"))
	}
	return out
}

// generatedSkillNames lists the generated skill folders on disk.
func generatedSkillNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir %s: %v", dir, err)
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), commandSkillName) {
			names = append(names, e.Name())
		}
	}
	return names
}

// mountCommandSkill mounts the full capsule set in a fresh home and returns the mounted
// registry, the context, the generated set's folder and the module subcommands. The
// mount itself runs the rebuild and the contribution, which is the path every boot takes.
func mountCommandSkill(t *testing.T, cfg Config) (*agent.Registry, *agent.Context, string, []agent.Subcommand) {
	t.Helper()
	commandHome(t)
	reg, pctx, err := mountRegistry(cfg)
	if err != nil {
		t.Fatalf("mount: %v", err)
	}
	t.Cleanup(func() { _ = agent.DismountAll(reg, pctx) })
	dir := commandSkillDir()
	if _, err := os.Stat(filepath.Join(dir, commandSkillName, "SKILL.md")); err != nil {
		t.Fatalf("the mount did not rebuild the generated set at %s: %v", dir, err)
	}
	subs := reg.Subcommands()
	if len(subs) == 0 {
		t.Fatal("no module command registered: the generated set would cover only built-ins")
	}
	return reg, pctx, dir, subs
}

// TestGeneratedCommandSkillCoversEveryCommand walks the real command records and the
// generated files on disk: every command is in the index and described under its category
// sub-skill with its summary, usage and example; an entry for a command that does not
// exist and a command missing from the skill both fail by name.
func TestGeneratedCommandSkillCoversEveryCommand(t *testing.T) {
	cfg := DefaultConfig()
	_, _, dir, subs := mountCommandSkill(t, cfg)
	records := commandSkillRecords(cfg, subs)
	index := readSkillText(t, filepath.Join(dir, commandSkillName, "SKILL.md"))
	subskills := readGeneratedSubskills(t, dir)

	if problems := commandSkillCoverage(records, index, subskills); len(problems) > 0 {
		t.Fatalf("generated command skill coverage:\n%s", strings.Join(problems, "\n"))
	}
	// The records are the real table: every built-in command and every mounted capsule
	// command is present.
	byName := map[string]commandSkillDoc{}
	for _, r := range records {
		byName[r.Doc.Name] = r
	}
	for _, d := range builtinCommands {
		if _, ok := byName[d.Name]; !ok {
			t.Errorf("built-in command %q is missing from the generated records", d.Name)
		}
	}
	for _, s := range subs {
		if _, ok := byName[s.Name]; !ok {
			t.Errorf("module command %q is missing from the generated records", s.Name)
		}
	}
	// Every non-empty category has a sub-skill, the index names it, and the body carries
	// the generated note.
	for _, c := range commandSkillOrder() {
		body, ok := subskills[c.SkillName()]
		if !ok {
			for _, r := range records {
				if commandSkillCategoryFor(r).Slug == c.Slug {
					t.Errorf("category %q has command %q but no sub-skill", c.Slug, r.Doc.Name)
				}
			}
			continue
		}
		if !strings.Contains(index, c.SkillName()) {
			t.Errorf("index does not name sub-skill %q", c.SkillName())
		}
		if !strings.Contains(body, commandSkillGeneratedLine) {
			t.Errorf("sub-skill %q does not carry the generated note", c.SkillName())
		}
	}

	// The checker itself: a command dropped from the index fails by name, and so does an
	// index entry that names a command nobody registered.
	first := records[0].Doc
	broken := strings.Replace(index, "- `omega "+first.Name+"` - ", "- `omega renamedentry` - ", 1)
	problems := commandSkillCoverage(records, broken, subskills)
	if !hasProblem(problems, `command "`+first.Name+`" is missing from the index`) {
		t.Errorf("coverage did not report the dropped index entry %q:\n%s", first.Name, strings.Join(problems, "\n"))
	}
	if !hasProblem(problems, `index names command "renamedentry", which is not a command record`) {
		t.Errorf("coverage did not report the phantom index entry:\n%s", strings.Join(problems, "\n"))
	}
	phantom := index + "\n- `omega ghost` - a command that does not exist\n"
	if problems := commandSkillCoverage(records, phantom, subskills); !hasProblem(problems, `index names command "ghost", which is not a command record`) {
		t.Errorf("coverage did not report the phantom command ghost:\n%s", strings.Join(problems, "\n"))
	}
	// A command missing from its sub-skill also fails by name.
	cat := commandSkillCategoryFor(records[0])
	undescribed := map[string]string{}
	for k, v := range subskills {
		undescribed[k] = v
	}
	undescribed[cat.SkillName()] = strings.Replace(undescribed[cat.SkillName()], "## omega "+first.Name+"\n", "## omega renamedentry\n", 1)
	if problems := commandSkillCoverage(records, index, undescribed); !hasProblem(problems, `command "`+first.Name+`" is not described in a category sub-skill`) {
		t.Errorf("coverage did not report %q missing from its sub-skill:\n%s", first.Name, strings.Join(problems, "\n"))
	}
}

func hasProblem(problems []string, want string) bool {
	for _, p := range problems {
		if strings.Contains(p, want) {
			return true
		}
	}
	return false
}

// modeSkillService is the consumer-owned face the mode test reads the skills service
// through: the host never names the capsule's provider type.
type modeSkillService interface {
	LoadSkills(dir string) ([]skills.Skill, error)
	SetMode(mode string)
	ReadSkill(name string) (skills.Skill, error)
}

// TestGeneratedCommandSkillRebuildsOnlyOnChange changes one command record, runs the
// rebuild again and confirms the skill text follows; a second rebuild of the same records
// writes nothing.
func TestGeneratedCommandSkillRebuildsOnlyOnChange(t *testing.T) {
	cfg := DefaultConfig()
	_, pctx, dir, subs := mountCommandSkill(t, cfg)
	records := commandSkillRecords(cfg, subs)

	// Pick a module command in a family category and change its summary.
	target := -1
	for i, s := range subs {
		if commandSkillCategoryFor(commandSkillDoc{Doc: s.CommandDoc, Module: s.Module}).Slug != commandSkillBuiltin.Slug {
			target = i
			break
		}
	}
	if target < 0 {
		t.Fatal("no module command in a family category to change")
	}
	changed := append([]agent.Subcommand(nil), subs...)
	original := changed[target].Summary
	probe := "probe summary from the rebuild test"
	if original == probe {
		t.Fatal("the probe summary equals the original: the test proves nothing")
	}
	changed[target].Summary = probe

	cat := commandSkillCategoryFor(commandSkillDoc{Doc: changed[target].CommandDoc, Module: changed[target].Module})
	subFile := filepath.Join(dir, cat.SkillName(), "SKILL.md")
	indexFile := filepath.Join(dir, commandSkillName, "SKILL.md")
	if !strings.Contains(readSkillText(t, subFile), original) {
		t.Fatalf("%s does not carry the original summary %q before the change", cat.SkillName(), original)
	}

	rep, err := refreshCommandSkill(cfg, changed, pctx)
	if err != nil {
		t.Fatalf("refreshCommandSkill after change: %v", err)
	}
	if !slices.Contains(rep.Written, cat.SkillName()) || !slices.Contains(rep.Written, commandSkillName) {
		t.Errorf("rebuild after change wrote %v, want the sub-skill and the index", rep.Written)
	}
	if body := readSkillText(t, subFile); !strings.Contains(body, probe) || strings.Contains(body, original) {
		t.Errorf("%s did not follow the changed summary:\n%s", cat.SkillName(), body)
	}
	if body := readSkillText(t, indexFile); !strings.Contains(body, probe) || strings.Contains(body, original) {
		t.Errorf("the index did not follow the changed summary:\n%s", body)
	}

	// Same records again: no rewrite. The mtime probe is the proof - a rewritten file
	// gets now back.
	past := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(subFile, past, past); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	rep, err = refreshCommandSkill(cfg, changed, pctx)
	if err != nil {
		t.Fatalf("refreshCommandSkill with no change: %v", err)
	}
	if len(rep.Written) != 0 || len(rep.Removed) != 0 {
		t.Errorf("rebuild with no change wrote %v removed %v, want nothing", rep.Written, rep.Removed)
	}
	st, err := os.Stat(subFile)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if !st.ModTime().Equal(past) {
		t.Errorf("mtime moved from %v to %v: the unchanged file was rewritten", past, st.ModTime())
	}

	// Dropping a command removes its text from the set: the category sub-skill follows.
	without := make([]commandSkillDoc, 0, len(records))
	for _, r := range records {
		if r.Doc.Name == changed[target].Name {
			continue
		}
		without = append(without, r)
	}
	set := commandSkillSet(without)
	gotrep, err := skills.WriteGeneratedSkills(dir, commandSkillName, set)
	if err != nil {
		t.Fatalf("write set without the command: %v", err)
	}
	if !slices.Contains(gotrep.Written, cat.SkillName()) {
		t.Errorf("dropping a command did not rewrite its category sub-skill: %v", gotrep.Written)
	}
	if body := readSkillText(t, subFile); strings.Contains(body, "## omega "+changed[target].Name) {
		t.Errorf("the dropped command's section survived in %s:\n%s", cat.SkillName(), body)
	}
}

// TestGeneratedCommandSkillIsMarkedGeneratedAndFollowsTheMode pins the frontmatter marker
// and the mode rule on the mounted skills service: every generated SKILL.md carries
// `author: generated`, the service loads the set in one-tool mode and leaves it off in
// normal mode.
func TestGeneratedCommandSkillIsMarkedGeneratedAndFollowsTheMode(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Mode = agent.ModeOneTool
	_, pctx, dir, _ := mountCommandSkill(t, cfg)
	names := generatedSkillNames(t, dir)
	if len(names) < 2 {
		t.Fatalf("generated set has %d skills, want the index plus sub-skills", len(names))
	}
	for _, name := range names {
		raw := readSkillText(t, filepath.Join(dir, name, "SKILL.md"))
		if !strings.HasPrefix(raw, "---\n") {
			t.Errorf("%s: SKILL.md does not open with a frontmatter fence", name)
		}
		if !strings.Contains(raw, "\nauthor: generated\n") {
			t.Errorf("%s: SKILL.md frontmatter does not carry author: generated", name)
		}
		if !strings.HasPrefix(raw, "---\ndescription: ") {
			t.Errorf("%s: SKILL.md frontmatter carries no description", name)
		}
	}

	sp, ok := pctx.Services().Resolve("skills").(modeSkillService)
	if !ok {
		t.Fatal("the mount offered no skills service with the mode faces")
	}
	// One-tool: every generated skill is in the loaded set and carries the marker.
	sp.SetMode(agent.ModeOneTool)
	loaded, err := sp.LoadSkills("")
	if err != nil {
		t.Fatalf("LoadSkills one-tool: %v", err)
	}
	got := map[string]bool{}
	for _, s := range loaded {
		if s.Author == skills.AuthorGenerated {
			got[s.Name] = true
		}
	}
	for _, name := range names {
		if !got[name] {
			t.Errorf("one-tool mode did not load generated skill %q", name)
		}
	}
	if _, err := sp.ReadSkill(commandSkillName + "-agents"); err != nil {
		t.Errorf("one-tool: generated sub-skill unreadable: %v", err)
	}

	// Normal mode: the generated set is off.
	sp.SetMode(agent.ModeNormal)
	loaded, err = sp.LoadSkills("")
	if err != nil {
		t.Fatalf("LoadSkills normal: %v", err)
	}
	for _, s := range loaded {
		if strings.HasPrefix(s.Name, commandSkillName) {
			t.Errorf("normal mode loaded generated skill %q", s.Name)
		}
	}
	if _, err := sp.ReadSkill(commandSkillName + "-agents"); err == nil {
		t.Error("normal mode: generated sub-skill readable, want it refused")
	}
}
