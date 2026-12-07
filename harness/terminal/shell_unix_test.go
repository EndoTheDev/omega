//go:build !windows

package terminal

import (
	"path/filepath"
	"strings"
	"testing"
)

// The unix adapter table: sh keeps its plain -c, bash/zsh/fish take the line as ONE
// argv element with -lc, so quoting survives byte-exact.

func TestShAdapterKeepsItsShape(t *testing.T) {
	t.Cleanup(func() { _ = SetShell("") })
	if err := SetShell(""); err != nil {
		t.Fatalf("clear: %v", err)
	}
	line := `printf '%s\n' "a b" | tr a-z A-Z`
	c, err := detachedShellCommand(line)
	if err != nil {
		t.Fatalf("detachedShellCommand: %v", err)
	}
	if len(c.Args) != 3 || filepath.Base(c.Args[0]) != "sh" || c.Args[1] != "-c" || c.Args[2] != line {
		t.Fatalf("sh must keep its -c shape and take the line verbatim, got %v", c.Args)
	}
}

func TestBashAdapterSurvivesQuoting(t *testing.T) {
	if _, ok := resolveShell("bash"); !ok {
		t.Skip("no bash on this machine")
	}
	t.Cleanup(func() { _ = SetShell("") })
	if err := SetShell("bash"); err != nil {
		t.Fatalf("set: %v", err)
	}
	line := `printf '%s\n' "a b"`
	c, err := detachedShellCommand(line)
	if err != nil {
		t.Fatalf("detachedShellCommand: %v", err)
	}
	if len(c.Args) != 3 || c.Args[1] != "-lc" || c.Args[2] != line {
		t.Fatalf("bash must take the line as ONE argv element, got %v", c.Args)
	}
	c.Dir = t.TempDir()
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("run: %v\nout: %q", err, out)
	}
	if !strings.Contains(string(out), "a b") {
		t.Fatalf("the quoted string did not survive bash: %q", out)
	}
}

// TestUnixLoginShellIsOfferedNotApplied pins the $SHELL rule: the login shell leads the
// picker and an unset key still runs sh, never $SHELL.
func TestUnixLoginShellIsOfferedNotApplied(t *testing.T) {
	t.Setenv("SHELL", "/bin/zsh")
	if _, ok := lookShell("zsh"); !ok {
		t.Skip("no zsh on this machine")
	}
	choices := ShellChoices()
	if len(choices) == 0 || choices[0].ID != "zsh" || !strings.Contains(choices[0].Label, "login shell") {
		t.Fatalf("the login shell must lead the offers: %+v", choices)
	}
	t.Cleanup(func() { _ = SetShell("") })
	if err := SetShell(""); err != nil {
		t.Fatalf("clear: %v", err)
	}
	spec, err := selectedShell()
	if err != nil {
		t.Fatalf("selectedShell: %v", err)
	}
	if spec.id != "sh" {
		t.Fatalf("an unset key must run sh, got %q - $SHELL is offered, never applied", spec.id)
	}
}
