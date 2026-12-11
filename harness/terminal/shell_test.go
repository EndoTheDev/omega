package terminal

import (
	"runtime"
	"testing"
)

// The shell preference's shared contract: one word both faces read, detected options and
// a loud refusal for a word this machine cannot run.

// TestShellDisplayNameNamesEveryPick pins the prose word each Settings pick carries: the
// prompt's environment line reads this table, so a pick can never reach the model as
// another shell's name. The three Windows picks are named on every platform (a home
// carried between machines keeps its word).
func TestShellDisplayNameNamesEveryPick(t *testing.T) {
	for id, want := range map[string]string{
		"cmd":        "cmd",
		"powershell": "PowerShell",
		"git-bash":   "git bash",
		"sh":         "sh",
		"bash":       "bash",
		"zsh":        "zsh",
		"fish":       "fish",
	} {
		if got := ShellDisplayName(id); got != want {
			t.Errorf("ShellDisplayName(%q) = %q, want %q", id, got, want)
		}
	}
	// An unset pick keeps the words omega always printed; an unknown word answers itself
	// rather than borrowing a default.
	def := "bash"
	if runtime.GOOS == "windows" {
		def = "cmd.exe"
	}
	if got := ShellDisplayName(""); got != def {
		t.Errorf("ShellDisplayName(\"\") = %q, want %q", got, def)
	}
	if got := ShellDisplayName("elvish"); got != "elvish" {
		t.Errorf("ShellDisplayName(unknown) = %q, want the word itself", got)
	}
}

func TestDefaultShellChoice(t *testing.T) {
	want := "sh"
	if runtime.GOOS == "windows" {
		want = "cmd"
	}
	if got := DefaultShellChoice(); got != want {
		t.Fatalf("DefaultShellChoice: %q, want %q - the default must stay what the code ran before the setting existed", got, want)
	}
}

func TestShellChoicesIncludeTheDefault(t *testing.T) {
	choices := ShellChoices()
	if len(choices) == 0 {
		t.Fatal("no shells detected")
	}
	seen := map[string]bool{}
	hasDefault := false
	for _, c := range choices {
		if c.ID == "" || c.Label == "" {
			t.Fatalf("a choice must carry an id and a label: %+v", c)
		}
		if seen[c.ID] {
			t.Fatalf("duplicate choice id %q", c.ID)
		}
		seen[c.ID] = true
		if _, ok := resolveShell(c.ID); !ok {
			t.Fatalf("offered %q but this machine cannot resolve it", c.ID)
		}
		if c.ID == DefaultShellChoice() {
			hasDefault = true
		}
	}
	if !hasDefault {
		t.Fatalf("the platform default %q is missing from the detected set %v", DefaultShellChoice(), choiceIDs(choices))
	}
}

func TestSetShellRejectsUnknown(t *testing.T) {
	t.Cleanup(func() { _ = SetShell("") })
	if err := SetShell("no-such-shell-xyz"); err == nil {
		t.Fatal("an id this machine cannot resolve must be refused")
	}
	if got := ShellPreference(); got != "" {
		t.Fatalf("a refused pick must leave the preference untouched, got %q", got)
	}
}

func TestSetShellRoundTrip(t *testing.T) {
	t.Cleanup(func() { _ = SetShell("") })
	if err := SetShell(""); err != nil {
		t.Fatalf("clear: %v", err)
	}
	for _, c := range ShellChoices() {
		if c.ID == DefaultShellChoice() {
			continue
		}
		if err := SetShell(c.ID); err != nil {
			t.Fatalf("SetShell(%q): %v", c.ID, err)
		}
		if got := ShellPreference(); got != c.ID {
			t.Fatalf("ShellPreference: %q, want %q", got, c.ID)
		}
		spec, err := selectedShell()
		if err != nil {
			t.Fatalf("selectedShell: %v", err)
		}
		if spec.id != c.ID || !fileExists(spec.path) {
			t.Fatalf("selectedShell: %+v, want id %q and an existing path", spec, c.ID)
		}
	}
}
