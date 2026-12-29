package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeSoul writes a soul file into one agent home of a test home and fails the test on error.
func writeSoul(t *testing.T, home, agentName, text string) {
	t.Helper()
	if agentName == "" {
		// The test names main with an empty string, like the run does. The file goes to
		// the home root, where the reader looks for it.
		agentName = DefaultAgentName
	}
	dir := AgentDir(home, agentName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, SoulFileName), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// soulHome makes a test home with one folder agent in it, and points the run at that home.
func soulHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	if err := ScaffoldAgent(home, "scout", "probe duty"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OMEGA_HOME", home)
	return home
}

func TestSoulTextForMainReadsTheHomeRootFile(t *testing.T) {
	home := soulHome(t)
	writeSoul(t, home, "", "be direct\n")
	if text, exists := SoulTextFor(""); text != "be direct" || !exists {
		t.Errorf("SoulTextFor(\"\") = %q exists %v, want the home root file's text", text, exists)
	}
	if text, exists := SoulTextFor(DefaultAgentName); text != "be direct" || !exists {
		t.Errorf("SoulTextFor(%q) = %q exists %v, want the same file", DefaultAgentName, text, exists)
	}
}

func TestSoulTextForMainWithNoFile(t *testing.T) {
	home := soulHome(t)
	if text, exists := SoulTextFor(""); text != "" || exists {
		t.Errorf("SoulTextFor(\"\") with no file = %q exists %v, want no text and no file", text, exists)
	}
	// the main agent must never read a folder agent's file
	writeSoul(t, home, "scout", "scout soul\n")
	if text, exists := SoulTextFor(""); text != "" || exists {
		t.Errorf("main read a folder agent's soul: %q exists %v", text, exists)
	}
}

func TestSoulTextTrimsTheFile(t *testing.T) {
	home := soulHome(t)
	writeSoul(t, home, "", "\n\n  one line  \n\n")
	if text, _ := SoulTextFor(""); text != "one line" {
		t.Errorf("SoulTextFor(\"\") = %q, want the trimmed text", text)
	}
}

func TestSoulTextForFolderAgentReadsItsOwnFile(t *testing.T) {
	home := soulHome(t)
	writeSoul(t, home, "", "main soul\n")
	writeSoul(t, home, "scout", "scout soul\n")
	if text, exists := SoulTextFor("scout"); text != "scout soul" || !exists {
		t.Errorf("SoulTextFor(scout) = %q exists %v, want its own file's text", text, exists)
	}
}

func TestSoulTextForFolderAgentReadsMainLive(t *testing.T) {
	home := soulHome(t)
	writeSoul(t, home, "", "main soul\n")
	if text, exists := SoulTextFor("scout"); text != "main soul" || !exists {
		t.Errorf("SoulTextFor(scout) with no own file = %q exists %v, want main's text", text, exists)
	}
	// an edit of main's file reaches the next read, with no switch and no restart
	writeSoul(t, home, "", "edited soul\n")
	if text, _ := SoulTextFor("scout"); text != "edited soul" {
		t.Errorf("SoulTextFor(scout) after main's edit = %q, want the edited text", text)
	}
}

func TestSoulTextForEmptyOwnFileIsItsOwn(t *testing.T) {
	home := soulHome(t)
	writeSoul(t, home, "", "main soul\n")
	writeSoul(t, home, "scout", "   \n")
	if text, exists := SoulTextFor("scout"); text != "" || !exists {
		t.Errorf("SoulTextFor(scout) with an empty own file = %q exists %v, want empty text and its own file", text, exists)
	}
}

func TestSoulTextForNoFileAnywhere(t *testing.T) {
	soulHome(t)
	if text, exists := SoulTextFor("scout"); text != "" || exists {
		t.Errorf("SoulTextFor(scout) with no file anywhere = %q exists %v, want no text and no file", text, exists)
	}
}

func TestSoulTextCutsAtTheLimit(t *testing.T) {
	home := soulHome(t)
	writeSoul(t, home, "", strings.Repeat("a", SoulSize))
	if text, _ := SoulTextFor(""); len(text) != SoulSize {
		t.Errorf("a file of exactly %d letters came back %d long, want it whole", SoulSize, len(text))
	}
	writeSoul(t, home, "", strings.Repeat("a", SoulSize+800))
	if text, _ := SoulTextFor(""); len(text) != SoulSize {
		t.Errorf("a file of %d letters came back %d long, want it cut at %d", SoulSize+800, len(text), SoulSize)
	}
	// blank lines around the text do not count toward the limit: the text is trimmed first
	writeSoul(t, home, "", "\n\n"+strings.Repeat("a", SoulSize)+"\n\n")
	if text, _ := SoulTextFor(""); len(text) != SoulSize {
		t.Errorf("a trimmed file of exactly %d letters came back %d long, want it whole", SoulSize, len(text))
	}
}
