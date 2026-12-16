package skills

// generated_test.go: the generated skill set writer's contract - the author: generated
// frontmatter, the compare-before-write rule (no change, no rewrite), and the stale
// cleanup that owns only folders of the set.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestComposeGeneratedSkillCarriesTheMarker(t *testing.T) {
	raw := ComposeGeneratedSkill("one line\nsecond line", "body line\n\n")
	if !strings.HasPrefix(raw, "---\ndescription: one line second line\nauthor: generated\n---\n") {
		t.Fatalf("frontmatter shape:\n%s", raw)
	}
	s, err := parseSkill("probe/SKILL.md", raw)
	if err != nil {
		t.Fatalf("parseSkill: %v", err)
	}
	if s.Author != AuthorGenerated || !s.CommandLine() {
		t.Errorf("parsed author = %q, want the command-line marker", s.Author)
	}
	if s.Description != "one line second line" {
		t.Errorf("parsed description = %q, want the collapsed one-line description", s.Description)
	}
	if s.Content != "body line" {
		t.Errorf("parsed body = %q, want the trimmed body", s.Content)
	}
}

func TestWriteGeneratedSkillsSyncsOnlyOnChange(t *testing.T) {
	dir := t.TempDir()
	set := []GeneratedSkill{
		{Name: "gen-index", Content: ComposeGeneratedSkill("index", "index body")},
		{Name: "gen-one", Content: ComposeGeneratedSkill("one", "one body")},
	}
	rep, err := WriteGeneratedSkills(dir, "gen-", set)
	if err != nil {
		t.Fatalf("first write: %v", err)
	}
	if len(rep.Written) != 2 || len(rep.Removed) != 0 {
		t.Fatalf("first write = %+v, want both skills written", rep)
	}

	// Second run of the same set writes nothing: the mtime probe proves the file was not
	// rewritten, not merely that the report is quiet.
	file := filepath.Join(dir, "gen-one", "SKILL.md")
	past := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(file, past, past); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	rep, err = WriteGeneratedSkills(dir, "gen-", set)
	if err != nil {
		t.Fatalf("second write: %v", err)
	}
	if len(rep.Written) != 0 || len(rep.Removed) != 0 {
		t.Errorf("unchanged sync = %+v, want nothing written or removed", rep)
	}
	st, err := os.Stat(file)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if !st.ModTime().Equal(past) {
		t.Errorf("mtime moved from %v to %v: the unchanged file was rewritten", past, st.ModTime())
	}

	// A changed text rewrites exactly the changed skill.
	set[1].Content = ComposeGeneratedSkill("one", "one body changed")
	rep, err = WriteGeneratedSkills(dir, "gen-", set)
	if err != nil {
		t.Fatalf("changed write: %v", err)
	}
	if len(rep.Written) != 1 || rep.Written[0] != "gen-one" {
		t.Errorf("changed sync wrote %v, want only gen-one", rep.Written)
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.Contains(string(raw), "one body changed") {
		t.Errorf("changed text did not land:\n%s", raw)
	}

	// A member dropped from the set is removed from disk; a folder of the set's prefix
	// that belongs to someone else (not marked generated) and a generated folder outside
	// the prefix are both left alone.
	foreign := filepath.Join(dir, "gen-user", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(foreign), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(foreign, []byte("---\ndescription: user skill\nauthor: agent\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(dir, "other-generated", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(outside), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outside, []byte("---\ndescription: other\nauthor: generated\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err = WriteGeneratedSkills(dir, "gen-", set[:1])
	if err != nil {
		t.Fatalf("shrink write: %v", err)
	}
	if len(rep.Removed) != 1 || rep.Removed[0] != "gen-one" {
		t.Errorf("shrink removed %v, want gen-one only", rep.Removed)
	}
	if _, err := os.Stat(filepath.Join(dir, "gen-one")); !os.IsNotExist(err) {
		t.Errorf("stale generated folder gen-one survived (stat err %v)", err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("stale generated SKILL.md survived")
	}
	for _, keep := range []string{foreign, outside} {
		if _, err := os.Stat(keep); err != nil {
			t.Errorf("sync removed a folder it does not own: %s (%v)", keep, err)
		}
	}
}

func TestWriteGeneratedSkillsRefusals(t *testing.T) {
	dir := t.TempDir()
	good := GeneratedSkill{Name: "gen-one", Content: ComposeGeneratedSkill("one", "body")}
	cases := []struct {
		name   string
		dir    string
		prefix string
		set    []GeneratedSkill
		want   string
	}{
		{"no dir", "", "gen-", []GeneratedSkill{good}, "no directory"},
		{"no prefix", dir, "", []GeneratedSkill{good}, "folder prefix"},
		{"invalid name", dir, "gen-", []GeneratedSkill{{Name: "../escape", Content: good.Content}}, "invalid skill folder name"},
		{"outside prefix", dir, "gen-", []GeneratedSkill{{Name: "other-one", Content: good.Content}}, "outside the set prefix"},
		{"duplicate", dir, "gen-", []GeneratedSkill{good, good}, "duplicate skill"},
	}
	for _, c := range cases {
		_, err := WriteGeneratedSkills(c.dir, c.prefix, c.set)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
}
