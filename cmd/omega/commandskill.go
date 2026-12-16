package main

// commandskill.go: the generated skill set for the command line. It is derived from the
// command records and nothing else - the built-ins in commandmeta.go and the records the
// mounted capsules register - so a command that exists is described and a command that
// does not is not. One index skill names every command; one sub-skill per category
// carries the full entry (summary, usage, example, verbs, notes). The files live in the
// home's skills directory, rewritten only when the records change, and carry
// `author: generated` so the agent mode rule loads them in one-tool mode only.

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/harness/skills"
)

const (
	// commandSkillName is the index skill's folder; every category sub-skill folder is
	// commandSkillName + "-" + slug. It is also the folder prefix the writer owns, so a
	// generated folder outside the set is removed and a user folder is never touched.
	commandSkillName = "omega-commands"
	// commandSkillModule is the name the set is contributed under at the skills service;
	// a contributed set is read-only and the loader applies the mode rule to its
	// author: generated records like any other command-line skill.
	commandSkillModule = "omega-commands"
)

// commandSkillCategory is one category of the generated set: the folder suffix and the
// family name the index prints.
type commandSkillCategory struct {
	Slug  string
	Title string
}

func (c commandSkillCategory) SkillName() string { return commandSkillName + "-" + c.Slug }

// commandSkillFamily ties one generated category to the feature name the command table
// already carries (appFeatures). The family list is the category set: it adds no command
// names, only which feature name maps to which sub-skill.
type commandSkillFamily struct {
	Category commandSkillCategory
	Feature  string
}

// commandSkillFamilies is the category set, in index order. The web feature has no
// command today (it is a named exception in feature_commands_test.go) and is reached
// through `omega mcp call`, so it contributes no sub-skill.
var commandSkillFamilies = []commandSkillFamily{
	{commandSkillCategory{Slug: "agents", Title: "agents"}, "agents"},
	{commandSkillCategory{Slug: "scheduled-jobs", Title: "scheduled jobs"}, "scheduled jobs"},
	{commandSkillCategory{Slug: "the-board", Title: "the board"}, "the board"},
	{commandSkillCategory{Slug: "mcp", Title: "mcp"}, "mcp servers"},
	{commandSkillCategory{Slug: "memory", Title: "memory"}, "memory"},
	{commandSkillCategory{Slug: "skills", Title: "skills"}, "skills"},
}

// commandSkillBuiltin is the category of every command outside the family list: the
// remaining built-in commands.
var commandSkillBuiltin = commandSkillCategory{Slug: "builtin", Title: "built-in commands"}

// commandSkillDescriptionWord is the family word the sub-skill title and description
// print: the built-in family already carries "commands", so it prints "built-in" and the
// title reads "omega built-in commands", not "omega built-in commands commands".
func commandSkillDescriptionWord(c commandSkillCategory) string {
	if c.Slug == commandSkillBuiltin.Slug {
		return "built-in"
	}
	return c.Title
}

// commandSkillDoc is one command record with the capsule that registered it (empty for a
// built-in). The category rule reads the record's name and the capsule's name; the text
// comes from the record alone.
type commandSkillDoc struct {
	Doc    agent.CommandDoc
	Module string
}

// commandSkillCategoryFor assigns one command to its category: the family whose feature
// owns the command (appFeatures), else the family whose feature owns the registering
// capsule, else the built-in commands.
func commandSkillCategoryFor(e commandSkillDoc) commandSkillCategory {
	if f, ok := featureForCommand(e.Doc.Name); ok {
		if c, ok := commandSkillFamilyForFeature(f.Name); ok {
			return c
		}
	}
	if e.Module != "" {
		if f, ok := featureForModule(e.Module); ok {
			if c, ok := commandSkillFamilyForFeature(f.Name); ok {
				return c
			}
		}
	}
	return commandSkillBuiltin
}

// commandSkillFamilyForFeature answers the family a feature name maps to.
func commandSkillFamilyForFeature(feature string) (commandSkillCategory, bool) {
	for _, fam := range commandSkillFamilies {
		if fam.Feature == feature {
			return fam.Category, true
		}
	}
	return commandSkillCategory{}, false
}

// commandSkillOrder is the category order of the generated set: the family list, then
// the built-in commands.
func commandSkillOrder() []commandSkillCategory {
	out := make([]commandSkillCategory, 0, len(commandSkillFamilies)+1)
	for _, fam := range commandSkillFamilies {
		out = append(out, fam.Category)
	}
	return append(out, commandSkillBuiltin)
}

// commandSkillRecords is the command table the skill generates from: the built-in
// records plus the mounted capsules' records, with the commands the running config
// switches off left out - the same predicate `omega --help` reads.
func commandSkillRecords(cfg Config, subs []agent.Subcommand) []commandSkillDoc {
	out := make([]commandSkillDoc, 0, len(builtinCommands)+len(subs))
	for _, d := range builtinCommands {
		if !commandEnabled(cfg, d.Name) {
			continue
		}
		out = append(out, commandSkillDoc{Doc: d})
	}
	for _, s := range subs {
		if !commandEnabled(cfg, s.Name) {
			continue
		}
		out = append(out, commandSkillDoc{Doc: s.CommandDoc, Module: s.Module})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Doc.Name < out[j].Doc.Name })
	return out
}

// commandSkillSet renders the whole generated set from the records: the index skill
// first, then one sub-skill per non-empty category.
func commandSkillSet(records []commandSkillDoc) []skills.GeneratedSkill {
	byCategory := make(map[string][]commandSkillDoc, len(commandSkillFamilies)+1)
	for _, r := range records {
		c := commandSkillCategoryFor(r)
		byCategory[c.Slug] = append(byCategory[c.Slug], r)
	}
	set := []skills.GeneratedSkill{{
		Name:    commandSkillName,
		Content: skills.ComposeGeneratedSkill(commandSkillIndexDescription, renderCommandSkillIndex(records, byCategory)),
	}}
	for _, c := range commandSkillOrder() {
		members := byCategory[c.Slug]
		if len(members) == 0 {
			continue
		}
		set = append(set, skills.GeneratedSkill{
			Name:    c.SkillName(),
			Content: skills.ComposeGeneratedSkill(commandSkillCategoryDescription(c, members), renderCommandSkillCategory(c, members)),
		})
	}
	return set
}

const commandSkillIndexDescription = "index of every omega command, one sub-skill per category"

// commandSkillCategoryDescription is the sub-skill's one-line frontmatter description:
// the family and its commands.
func commandSkillCategoryDescription(c commandSkillCategory, members []commandSkillDoc) string {
	names := make([]string, 0, len(members))
	for _, m := range members {
		names = append(names, "omega "+m.Doc.Name)
	}
	return fmt.Sprintf("omega %s commands: %s", commandSkillDescriptionWord(c), strings.Join(names, ", "))
}

// commandSkillGeneratedLine is the note every generated body carries.
const commandSkillGeneratedLine = "Generated from omega's command records. Do not edit by hand: the next boot rewrites this file when a command changes."

// renderCommandSkillIndex renders the index skill's body: every command, grouped by
// category, with its summary, usage and example, and the sub-skill to load for its verbs
// and notes.
func renderCommandSkillIndex(records []commandSkillDoc, byCategory map[string][]commandSkillDoc) string {
	var b strings.Builder
	b.WriteString("# omega command line\n\n")
	b.WriteString(commandSkillGeneratedLine + "\n\n")
	b.WriteString("Every command of `omega --help` is named below. Load the sub-skill under a\n")
	b.WriteString("category for its verbs and notes.\n")
	for _, c := range commandSkillOrder() {
		members := byCategory[c.Slug]
		if len(members) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n## %s - skill `%s`\n\n", c.Title, c.SkillName())
		for _, m := range members {
			d := m.Doc
			fmt.Fprintf(&b, "- `omega %s` - %s\n", d.Name, d.Summary)
			fmt.Fprintf(&b, "  - usage: %s\n", usageList(d.Usage))
			fmt.Fprintf(&b, "  - example: %s\n", inlineCode(d.Example))
		}
	}
	if len(records) == 0 {
		b.WriteString("\nNo command is available for this configuration.\n")
	}
	return b.String()
}

// renderCommandSkillCategory renders one sub-skill's body: the full entry of every
// command in the category.
func renderCommandSkillCategory(c commandSkillCategory, members []commandSkillDoc) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# omega %s commands\n\n", commandSkillDescriptionWord(c))
	b.WriteString(commandSkillGeneratedLine + "\n")
	for _, m := range members {
		d := m.Doc
		fmt.Fprintf(&b, "\n## omega %s\n\n%s\n", d.Name, d.Summary)
		b.WriteString("\nUsage:\n")
		for _, u := range d.Usage {
			fmt.Fprintf(&b, "- %s\n", inlineCode(u))
		}
		fmt.Fprintf(&b, "\nExample:\n\n%s\n", fencedCode(d.Example))
		if len(d.Verbs) > 0 {
			b.WriteString("\nVerbs:\n")
			writeCommandVerbs(&b, d.Name, nil, d.Verbs)
		}
		if notes := trimNotes(d.Notes); len(notes) > 0 {
			b.WriteString("\nNotes:\n\n")
			for _, n := range notes {
				b.WriteString(n + "\n")
			}
		}
		fmt.Fprintf(&b, "\nRun `omega %s --help` for the same record.\n", d.Name)
	}
	return b.String()
}

// writeCommandVerbs renders one verb level: the verb, its usage and example, then its
// own verbs below it.
func writeCommandVerbs(b *strings.Builder, command string, path []string, verbs []agent.VerbDoc) {
	for _, v := range verbs {
		full := command + " " + strings.Join(append(append([]string{}, path...), v.Name), " ")
		fmt.Fprintf(b, "- `%s` - %s\n", full, v.Summary)
		fmt.Fprintf(b, "  - usage: %s\n", inlineCode(v.Usage))
		fmt.Fprintf(b, "  - example: %s\n", inlineCode(v.Example))
		if len(v.Subs) > 0 {
			writeCommandVerbs(b, command, append(append([]string{}, path...), v.Name), v.Subs)
		}
	}
}

// usageList joins a command's usage lines for one index row.
func usageList(usage []string) string {
	out := make([]string, 0, len(usage))
	for _, u := range usage {
		out = append(out, inlineCode(u))
	}
	return strings.Join(out, "; ")
}

// inlineCode wraps one line in a markdown code span.
func inlineCode(text string) string {
	return "`" + strings.ReplaceAll(text, "`", "'") + "`"
}

// fencedCode wraps one example in a markdown code block.
func fencedCode(text string) string {
	return "```\n" + text + "\n```"
}

// trimNotes drops the trailing blank lines a record may carry, so the rendered block
// ends clean.
func trimNotes(notes []string) []string {
	end := len(notes)
	for end > 0 && strings.TrimSpace(notes[end-1]) == "" {
		end--
	}
	return notes[:end]
}

// commandSkillDir is the generated set's home: <home>/generated/skills, beside the user's
// own skills folder and never inside it. Keeping it out of <home>/skills keeps the
// generated text out of the user's skill inventory: the curator's staleness pass, the
// SKILLS column of `omega agents` and the normal-mode skill list count the user's skills
// only, and the set is loaded through the skills service (one-tool mode only).
func commandSkillDir() string {
	return filepath.Join(omegaHome(), "generated", "skills")
}

// commandSkillContributor is the skills service face the host contributes the generated
// set through - the consumer-owned interface the developer capsule uses, so no core type
// names the skills capsule.
type commandSkillContributor interface {
	ContributeSkills(module string, root fs.FS) error
}

// contributeCommandSkill hands the freshly rebuilt set to the mounted skills service. A
// mount with no skills service (the capsule is off) contributes nothing: no skills
// service means no command skill, which is the same as no skills at all.
func contributeCommandSkill(pctx *agent.Context, dir string) error {
	if pctx == nil {
		return nil
	}
	svc, ok := pctx.Services().Resolve("skills").(commandSkillContributor)
	if !ok {
		return nil
	}
	return svc.ContributeSkills(commandSkillModule, os.DirFS(dir))
}

// refreshCommandSkill rebuilds the generated command skill files from the live command
// records and hands the set to the mounted skills service. It returns the writer's
// report, so a caller can tell a rewrite from an unchanged set.
func refreshCommandSkill(cfg Config, subs []agent.Subcommand, pctx *agent.Context) (skills.GeneratedSync, error) {
	dir := commandSkillDir()
	set := commandSkillSet(commandSkillRecords(cfg, subs))
	rep, err := skills.WriteGeneratedSkills(dir, commandSkillName, set)
	if err != nil {
		return rep, err
	}
	if err := contributeCommandSkill(pctx, dir); err != nil {
		return rep, fmt.Errorf("contribute command skill: %w", err)
	}
	return rep, nil
}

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
