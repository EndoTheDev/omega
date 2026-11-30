package main

// The one-line help law: a help entry never wraps, and no rendered line
// passes 118 cols.

import (
	"strings"
	"testing"
	"unicode/utf8"
)

const helpMaxLineWidth = 118

func TestHelpEntriesRenderOneLineEach(t *testing.T) {
	t.Setenv("OMEGA_HOME", t.TempDir())
	out, err := captureStdout(t, func() error {
		printHelp(nil)
		return nil
	})
	if err != nil {
		t.Fatalf("help: %v", err)
	}
	lines := strings.Split(out, "\n")
	for _, line := range lines {
		if w := utf8.RuneCountInString(line); w > helpMaxLineWidth {
			t.Errorf("help line is %d cols (max %d): %q", w, helpMaxLineWidth, line)
		}
	}
	// A re-wrapped entry can still fit the width, so the ruling names the four
	// entries: their whole text must sit on one line.
	for _, want := range []string{
		"open the desktop window over the home's agent (starts one; windowless double-clicks land here)",
		"report N versions behind + prompt y/N; nothing installs without an explicit y (or --yes)",
		"permit installing a lower version (a stale mirror must never quietly revert a box)",
		"auto-accept the install prompt (a non-tty stdin or EOF always declines a bare update)",
	} {
		found := false
		for _, line := range lines {
			if strings.HasSuffix(line, want) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("help entry is not one line: %q", want)
		}
	}
}
