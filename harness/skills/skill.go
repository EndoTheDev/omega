package skills

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

type Skill struct {
	Name        string
	Description string
	Author      string
	Content     string
	Dir         string
	// Module names the capsule that brought the skill. Empty on a user skill; a
	// module skill is read-only and lives inside the module, so it has no Dir.
	Module string
}

// AuthorGenerated marks a command-line skill: a skill whose SKILL.md frontmatter carries
// `author: generated`. The one-tool mode switches this class on; normal mode switches it
// off. That marker is the only thing that makes a skill a command-line skill.
const AuthorGenerated = "generated"

// CommandLine reports whether the skill belongs to the command-line class.
func (s Skill) CommandLine() bool { return s.Author == AuthorGenerated }

// ContributeSkills registers one module's skill tree: root is walked for folders that
// hold a SKILL.md, and each is one skill named by its folder (the main folder first,
// then its parts, both in walk order). The content is read once, here - the set is a
// snapshot, and a second call from the same module replaces its set (the clean-
// idempotent remount). The owning module withdraws the set in its own Dismount.
func (sp *SkillsProvider) ContributeSkills(module string, root fs.FS) error {
	if module == "" || strings.ContainsAny(module, `/\`) || strings.TrimSpace(module) != module {
		return fmt.Errorf("skills contribution: a module brings skills under its own bare name, got %q", module)
	}
	if root == nil {
		return fmt.Errorf("skills contribution %q: a contribution carries its skill folder", module)
	}
	set, err := readSkillTree(module, root)
	if err != nil {
		return fmt.Errorf("skills contribution %q: %w", module, err)
	}
	sp.moduleMu.Lock()
	defer sp.moduleMu.Unlock()
	if sp.moduleSets == nil {
		sp.moduleSets = map[string][]Skill{}
	}
	if _, known := sp.moduleSets[module]; !known {
		sp.moduleOrder = append(sp.moduleOrder, module)
	}
	sp.moduleSets[module] = set
	return nil
}

// WithdrawSkills removes one module's set. The module calls it from its Dismount, so a
// module that is switched off takes its skills with it.
func (sp *SkillsProvider) WithdrawSkills(module string) {
	sp.moduleMu.Lock()
	defer sp.moduleMu.Unlock()
	if _, known := sp.moduleSets[module]; !known {
		return
	}
	delete(sp.moduleSets, module)
	for i, m := range sp.moduleOrder {
		if m == module {
			sp.moduleOrder = append(sp.moduleOrder[:i], sp.moduleOrder[i+1:]...)
			break
		}
	}
}

// contributedSkills snapshots every module's set in mount order.
func (sp *SkillsProvider) contributedSkills() []Skill {
	sp.moduleMu.RLock()
	defer sp.moduleMu.RUnlock()
	var out []Skill
	for _, m := range sp.moduleOrder {
		out = append(out, sp.moduleSets[m]...)
	}
	return out
}

// moduleSkill resolves a name against the contributed sets: the skill and its module.
func (sp *SkillsProvider) moduleSkill(name string) (Skill, string, bool) {
	for _, s := range sp.contributedSkills() {
		if s.Name == name {
			return s, s.Module, true
		}
	}
	return Skill{}, "", false
}

// moduleOwner names the module whose skill answers the name. A user skill of the same
// name wins the name (the merge law LoadSkills and ReadSkill apply), so the answer is
// empty then: the user's own file stays writable.
func (sp *SkillsProvider) moduleOwner(name string) string {
	if _, err := sp.resolveSkillFile(name); err == nil {
		return ""
	}
	if _, owner, ok := sp.moduleSkill(name); ok {
		return owner
	}
	return ""
}

// refuseModuleOwned is the write-face guard for the verbs that create or patch a file:
// a module skill has no file to write, so the answer names the module instead of the
// verb's own confusing "not found".
func (sp *SkillsProvider) refuseModuleOwned(verb, name string) error {
	if owner := sp.moduleOwner(name); owner != "" {
		return fmt.Errorf("%s: skill %q belongs to module %q - a module skill is read-only; switch the module off to drop it", verb, name, owner)
	}
	return nil
}

// readSkillTree loads every SKILL.md folder under root. A SKILL.md AT the root is a
// mount-time error, never a silent skip: the root is the container of skills, and a
// module pointing it one level too deep would otherwise contribute nothing.
func readSkillTree(module string, root fs.FS) ([]Skill, error) {
	var out []Skill
	err := fs.WalkDir(root, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if p != "." && (strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), "_")) {
			return fs.SkipDir
		}
		raw, rerr := fs.ReadFile(root, path.Join(p, "SKILL.md"))
		if rerr != nil {
			if errors.Is(rerr, fs.ErrNotExist) {
				return nil
			}
			return rerr
		}
		if p == "." {
			return fmt.Errorf("the skill folder itself holds a SKILL.md - point at the folder that CONTAINS the skill folders")
		}
		s, serr := parseSkill(path.Join(p, "SKILL.md"), string(raw))
		if serr != nil {
			return serr
		}
		s.Name = d.Name()
		s.Module = module
		out = append(out, s)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// parseSkill reads one SKILL.md, named by file for the error. The folder name is the
// skill name, so a name line in the frontmatter never renames a skill; only description
// and author are read. A line over the scanner's token ceiling stops the scan, so the
// body would load silently short: that error names the file instead.
func parseSkill(file, raw string) (Skill, error) {
	var s Skill
	scanner := bufio.NewScanner(strings.NewReader(raw))
	if !scanner.Scan() || strings.TrimSpace(scanner.Text()) != "---" {
		first := scanner.Text()
		body, err := readRemaining(scanner)
		if err != nil {
			return Skill{}, fmt.Errorf("skills: parse %s: %w", file, err)
		}
		s.Content = first + "\n" + body
		return s, nil
	}
	for scanner.Scan() {
		line := scanner.Text()
		if strings.TrimSpace(line) == "---" {
			break
		}
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.TrimSpace(parts[0])
		val := strings.TrimSpace(parts[1])
		if key == "description" {
			s.Description = val
		}
		if key == "author" {
			s.Author = val
		}
	}
	body, err := readRemaining(scanner)
	if err != nil {
		return Skill{}, fmt.Errorf("skills: parse %s: %w", file, err)
	}
	s.Content = body
	return s, nil
}
