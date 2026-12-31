package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// captureCuts records the persona cut lines of one test and restores the sink after it.
func captureCuts(t *testing.T) func() []string {
	t.Helper()
	var mu sync.Mutex
	var lines []string
	SetPersonaCutLog(func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		lines = append(lines, fmt.Sprintf(format, args...))
	})
	t.Cleanup(func() { SetPersonaCutLog(nil) })
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), lines...)
	}
}

// writePersona writes one persona file into one agent home of a test home.
func writePersona(t *testing.T, home, agentName, file, text string) {
	t.Helper()
	if agentName == "" {
		agentName = DefaultAgentName
	}
	dir := AgentDir(home, agentName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// personaHome makes a test home with one folder agent in it.
func personaHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	if err := ScaffoldAgent(home, "scout", "probe duty"); err != nil {
		t.Fatal(err)
	}
	return home
}

func TestPersonaTextUnderTheLimitIsWholeAndSilent(t *testing.T) {
	cuts := captureCuts(t)
	home := personaHome(t)
	writePersona(t, home, "", "memory.md", "one line\n")
	if text, exists := PersonaText(home, "", "memory.md", 2200); text != "one line" || !exists {
		t.Errorf("PersonaText = %q exists %v, want the whole trimmed text", text, exists)
	}
	if lines := cuts(); len(lines) != 0 {
		t.Errorf("a file under its limit wrote %d log lines: %v", len(lines), lines)
	}
}

func TestPersonaTextOverTheLimitIsCutAndNamed(t *testing.T) {
	cuts := captureCuts(t)
	home := personaHome(t)
	writePersona(t, home, "", "user.md", strings.Repeat("a", 1400))
	text, exists := PersonaText(home, "", "user.md", 1375)
	if !exists || len(text) != 1375 {
		t.Fatalf("a file over its limit read %d bytes exists %v, want the limit of 1375", len(text), exists)
	}
	lines := cuts()
	if len(lines) != 1 {
		t.Fatalf("a cut file wrote %d log lines, want exactly one: %v", len(lines), lines)
	}
	if !strings.Contains(lines[0], filepath.Join(home, "user.md")) {
		t.Errorf("the cut line does not name the file it cut: %q", lines[0])
	}
}

func TestPersonaTextEmptyAndMissingDiffer(t *testing.T) {
	cuts := captureCuts(t)
	home := personaHome(t)
	if text, exists := PersonaText(home, "", "user.md", 1375); text != "" || exists {
		t.Errorf("a missing file answered %q exists %v, want no text and no file", text, exists)
	}
	writePersona(t, home, "", "user.md", "   \n")
	if text, exists := PersonaText(home, "", "user.md", 1375); text != "" || !exists {
		t.Errorf("an empty file answered %q exists %v, want empty text and its own file", text, exists)
	}
	if lines := cuts(); len(lines) != 0 {
		t.Errorf("an empty file wrote %d log lines: %v", len(lines), lines)
	}
}

func TestPersonaTextFolderAgentReadsMainLive(t *testing.T) {
	captureCuts(t)
	home := personaHome(t)
	writePersona(t, home, "", "memory.md", "main notes\n")
	if text, exists := PersonaText(home, "scout", "memory.md", 2200); text != "main notes" || !exists {
		t.Errorf("an agent with no own file read %q exists %v, want main's text", text, exists)
	}
	// an edit of main's file reaches the next read, with no restart
	writePersona(t, home, "", "memory.md", "edited notes\n")
	if text, _ := PersonaText(home, "scout", "memory.md", 2200); text != "edited notes" {
		t.Errorf("after main's edit the agent read %q, want the edited text", text)
	}
}

func TestPersonaTextEmptyOwnFileBeatsInherit(t *testing.T) {
	captureCuts(t)
	home := personaHome(t)
	writePersona(t, home, "", "memory.md", "main notes\n")
	writePersona(t, home, "scout", "memory.md", "\n")
	if text, exists := PersonaText(home, "scout", "memory.md", 2200); text != "" || !exists {
		t.Errorf("an empty own file read %q exists %v, want empty text on purpose", text, exists)
	}
}

func TestPersonaTextOwnFileBeatsMain(t *testing.T) {
	captureCuts(t)
	home := personaHome(t)
	writePersona(t, home, "", "memory.md", "main notes\n")
	writePersona(t, home, "scout", "memory.md", "scout notes\n")
	if text, _ := PersonaText(home, "scout", "memory.md", 2200); text != "scout notes" {
		t.Errorf("an agent with its own file read %q, want its own text", text)
	}
}

// TestPersonaTextInheritFlagDoesNotMatter pins the live rule for every persona file: the
// inherit switches are off in this layer, and the read still follows main's file for an
// agent with none of its own - the switch has no part in it.
func TestPersonaTextInheritFlagDoesNotMatter(t *testing.T) {
	captureCuts(t)
	home := personaHome(t)
	if err := os.WriteFile(AgentConfigPath(home, "scout"), []byte("description: probe duty\ninherit:\n  skills: false\n  soul: false\n  user: false\n  memory: false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{SoulFileName, "memory.md", "user.md"} {
		writePersona(t, home, "", file, "main "+file+"\n")
		if text, _ := PersonaText(home, "scout", file, 2200); text != "main "+file {
			t.Errorf("with inherit off, %s read %q, want main's text", file, text)
		}
	}
}

// TestMaterializeInheritanceTouchesSkillsOnly pins the cut: the three persona switches on
// copy nothing, and only the skills the allowlist names land in the agent's own tree.
func TestMaterializeInheritanceTouchesSkillsOnly(t *testing.T) {
	home := personaHome(t)
	for _, file := range []string{"memory.md", "user.md", SoulFileName} {
		writePersona(t, home, "", file, "main "+file+"\n")
	}
	skill := filepath.Join(home, "skills", "omega-dev")
	if err := os.MkdirAll(skill, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("---\ndescription: probe\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lay := AgentConfigLayer{
		Inherit:     AgentInherit{Skills: true, Soul: true, User: true, Memory: true},
		SkillsAllow: []string{"omega-dev"},
	}
	if err := MaterializeInheritance(home, "scout", lay); err != nil {
		t.Fatalf("MaterializeInheritance: %v", err)
	}
	dir := AgentDir(home, "scout")
	for _, file := range []string{"memory.md", "user.md", SoulFileName} {
		if _, err := os.Stat(filepath.Join(dir, file)); err == nil {
			t.Errorf("%s was copied into the agent home - the persona inherit is a live read", file)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "skills", "omega-dev", "SKILL.md")); err != nil {
		t.Errorf("the allowlisted skill was not copied: %v", err)
	}
}

// TestPersonaTextUnreadableOwnFileDoesNotReadMain pins the fallback to a missing file
// alone: an agent's own file that fails to read is its own file, so the read returns
// an error rather than main's text.
func TestPersonaTextUnreadableOwnFileDoesNotReadMain(t *testing.T) {
	captureCuts(t)
	home := personaHome(t)
	writePersona(t, home, "", "memory.md", "main notes\n")
	writePersona(t, home, "scout", "memory.md", "scout notes\n")
	own := filepath.Join(home, "agents", "scout", "memory.md")
	if err := os.Chmod(own, 0o000); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(own, 0o644) })
	if text, ok := PersonaText(home, "scout", "memory.md", 2200); ok || text != "" {
		t.Errorf("an agent with an unreadable own file read %q, exists %v; want no text and exists false", text, ok)
	}
}
