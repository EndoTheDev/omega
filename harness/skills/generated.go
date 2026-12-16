package skills

// generated.go: the filesystem side of a generated skill set. The command skill derives
// its text from the command records; this file owns only what is needed to keep that
// text on disk: one SKILL.md per skill, compared byte for byte and rewritten only when it
// differs, plus the removal of stale members of the set. The frontmatter carries
// `author: generated`, the command-line skill marker the mode rule reads.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// GeneratedSkill is one generated SKILL.md: the folder name (the skill name) and the
// whole file text, frontmatter included.
type GeneratedSkill struct {
	Name    string
	Content string
}

// GeneratedSync reports what one WriteGeneratedSkills call changed.
type GeneratedSync struct {
	Written []string // skill folders written: new, or text that differed
	Removed []string // stale generated folders removed
}

// ComposeGeneratedSkill builds one generated SKILL.md: the frontmatter carries the
// one-line description and the `author: generated` marker, then the body.
func ComposeGeneratedSkill(description, body string) string {
	description = strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(description))
	body = strings.TrimRight(body, "\n")
	return fmt.Sprintf("---\ndescription: %s\nauthor: %s\n---\n%s\n", description, AuthorGenerated, body)
}

// WriteGeneratedSkills syncs dir with set. Each skill's SKILL.md is compared with the
// text on disk and written only when it differs, so a second sync of the same set writes
// nothing. A stale folder - a folder in dir whose name has prefix and whose SKILL.md
// carries `author: generated` and which is not in set - is removed: the set is the whole
// truth and no old text may outlive it. Any other folder belongs to the user and is left
// alone.
func WriteGeneratedSkills(dir, prefix string, set []GeneratedSkill) (GeneratedSync, error) {
	var rep GeneratedSync
	if strings.TrimSpace(dir) == "" {
		return rep, fmt.Errorf("generated skills: no directory configured")
	}
	if prefix == "" {
		return rep, fmt.Errorf("generated skills: a generated set names its folder prefix")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return rep, fmt.Errorf("generated skills: create %s: %w", dir, err)
	}
	want := make(map[string]bool, len(set))
	for _, s := range set {
		if !validSkillName(s.Name) {
			return rep, fmt.Errorf("generated skills: invalid skill folder name %q", s.Name)
		}
		if !strings.HasPrefix(s.Name, prefix) {
			return rep, fmt.Errorf("generated skills: skill %q is outside the set prefix %q", s.Name, prefix)
		}
		if want[s.Name] {
			return rep, fmt.Errorf("generated skills: duplicate skill %q", s.Name)
		}
		want[s.Name] = true
		skillDir := filepath.Join(dir, s.Name)
		skillFile := filepath.Join(skillDir, "SKILL.md")
		if raw, err := os.ReadFile(skillFile); err == nil && string(raw) == s.Content {
			continue
		}
		if err := os.MkdirAll(skillDir, 0o755); err != nil {
			return rep, fmt.Errorf("generated skills: create %s: %w", skillDir, err)
		}
		if err := os.WriteFile(skillFile, []byte(s.Content), 0o644); err != nil {
			return rep, fmt.Errorf("generated skills: write %s: %w", skillFile, err)
		}
		rep.Written = append(rep.Written, s.Name)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return rep, fmt.Errorf("generated skills: scan %s: %w", dir, err)
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || want[e.Name()] || !strings.HasPrefix(e.Name(), prefix) {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name(), "SKILL.md"))
		if err != nil {
			continue
		}
		s, perr := parseSkill(e.Name()+"/SKILL.md", string(raw))
		if perr != nil || s.Author != AuthorGenerated {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return rep, fmt.Errorf("generated skills: remove stale %s: %w", e.Name(), err)
		}
		rep.Removed = append(rep.Removed, e.Name())
	}
	sort.Strings(rep.Written)
	sort.Strings(rep.Removed)
	return rep, nil
}
