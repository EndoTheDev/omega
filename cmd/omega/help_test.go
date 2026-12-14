package main

// The one-line help law: a help entry never wraps, and no rendered line
// passes 118 cols.

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/EndoTheDev/omega/agent"
)

const helpMaxLineWidth = helpLineWidth

// TestEveryCommandHelpHoldsTheOneLineLaw renders every command's help and every verb's
// help from the tables and holds each line to the same width: a command added to the table
// cannot break the terminal's shape without failing here.
func TestEveryCommandHelpHoldsTheOneLineLaw(t *testing.T) {
	render := func(path, text string) {
		for _, line := range strings.Split(text, "\n") {
			if w := utf8.RuneCountInString(line); w > helpMaxLineWidth {
				t.Errorf("%s help: line is %d cols (max %d): %q", path, w, helpMaxLineWidth, line)
			}
		}
		if !strings.Contains(text, "Usage:") || !strings.Contains(text, "Example:") {
			t.Errorf("%s help: missing Usage: or Example:", path)
		}
	}
	for _, doc := range builtinCommands {
		render("omega "+doc.Name, doc.HelpText())
		for _, v := range doc.Verbs {
			render("omega "+doc.Name+" "+v.Name, doc.VerbHelpText(v))
		}
	}
	for _, doc := range moduleCommandDocs() {
		render("omega "+doc.Name, doc.HelpText())
		for _, v := range doc.Verbs {
			render("omega "+doc.Name+" "+v.Name, doc.VerbHelpText(v))
			for _, leaf := range v.Subs {
				render("omega "+doc.Name+" "+v.Name+" "+leaf.Name, doc.VerbPathHelpText([]string{v.Name}, leaf))
			}
		}
	}
}

// moduleCommandDocs mounts the plugin set and answers the module command records, the same
// records the capsules registered.
func moduleCommandDocs() []agent.CommandDoc {
	reg, pctx, err := mountRegistry(DefaultConfig())
	if err != nil {
		return nil
	}
	defer func() { _ = agent.DismountAll(reg, pctx) }()
	subs := reg.Subcommands()
	docs := make([]agent.CommandDoc, 0, len(subs))
	for _, sub := range subs {
		docs = append(docs, sub.CommandDoc)
	}
	return docs
}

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
