package main

import (
	"bufio"
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/terminal"
)

func TestParseTrustArgs(t *testing.T) {
	tests := []struct {
		args []string
		want trustFlags
	}{
		{[]string{"hello"}, trustFlags{}},
		{[]string{"--approve"}, trustFlags{approve: true}},
		{[]string{"--no-approve"}, trustFlags{noApprove: true}},
		{[]string{"--approve", "--no-approve"}, trustFlags{approve: true, noApprove: true}},
	}
	for _, tt := range tests {
		got := parseTrustArgs(tt.args)
		if got != tt.want {
			t.Errorf("parseTrustArgs(%v) = %+v, want %+v", tt.args, got, tt.want)
		}
	}
}

func TestStripTrustArgs(t *testing.T) {
	got := stripTrustArgs([]string{"--approve", "what", "--no-approve", "is", "up"})
	want := []string{"what", "is", "up"}
	if len(got) != len(want) {
		t.Fatalf("stripTrustArgs = %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("got[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

// TestSplitSubcommandBareFlags is the pin: the bare REPL entry must parse trust flags.
// It used to return an empty rest, so `omega --approve` reached the loop with
// approve=false and the documented flag was dead (warning printed, no trust.yaml
// written).
func TestSplitSubcommandBareFlags(t *testing.T) {
	sub, rest := splitSubcommand([]string{"--approve"})
	if sub != "" {
		t.Fatalf("sub = %q, want empty (bare entry)", sub)
	}
	if got := parseTrustArgs(rest); !got.approve {
		t.Fatalf("parseTrustArgs(rest) = %+v, want approve=true (bare entry must honor --approve)", got)
	}
	sub, rest = splitSubcommand([]string{"--no-approve", "--approve"})
	if sub != "" {
		t.Fatalf("sub = %q, want empty (bare entry)", sub)
	}
	got := parseTrustArgs(rest)
	if !got.approve || !got.noApprove {
		t.Fatalf("parseTrustArgs(rest) = %+v, want both flags parsed (ResolveContext owns precedence)", got)
	}
}

// TestSplitSubcommandLeadingFlagsBeforePath: trust flags also survive when they sit.
func TestSplitSubcommandLeadingFlagsBeforePath(t *testing.T) {
	sub, rest := splitSubcommand([]string{"--approve", "D:/proj"})
	if sub != "D:/proj" {
		t.Fatalf("sub = %q, want D:/proj", sub)
	}
	if got := parseTrustArgs(rest); !got.approve {
		t.Fatalf("parseTrustArgs(rest) = %+v, want approve=true", got)
	}
}

// TestSplitSubcommandTrailingFlagsBeforeSub: flags after the subcommand keep parsing.
func TestSplitSubcommandTrailingFlagsBeforeSub(t *testing.T) {
	sub, rest := splitSubcommand([]string{"run", "prompt", "--approve"})
	if sub != "run" {
		t.Fatalf("sub = %q, want run", sub)
	}
	if got := parseTrustArgs(rest); !got.approve {
		t.Fatalf("parseTrustArgs(rest) = %+v, want approve=true", got)
	}
	found := false
	for _, a := range rest {
		if a == "prompt" {
			found = true
		}
	}
	if !found {
		t.Fatalf("rest lost the run prompt: %v", rest)
	}
}

// TestApprovalSectionCarriesShellAndTestLaneSwitch: the loader reads the `shell` key and
// the trust.approval.test_lane_allow_workdir key into the approval section, and the
// test-lane switch is not an app settings row (it lives only in a test lane's settings
// file).
func TestApprovalSectionCarriesShellAndTestLaneSwitch(t *testing.T) {
	choices := terminal.ShellChoices()
	t.Logf("host shell choices: %v (default %q)", choices, terminal.DefaultShellChoice())
	shellID := terminal.DefaultShellChoice()
	if len(choices) > 0 {
		shellID = choices[0].ID
	}
	if shellID == "" {
		t.Fatal("host offers no shell id")
	}
	t.Logf("shell id used by the test: %q", shellID)
	path := writeTestConfig(t, "provider:\n  model_name: test-model\nshell: "+shellID+"\ntrust:\n  approval:\n    mode: smart\n    test_lane_allow_workdir: true\n")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.Shell != shellID {
		t.Fatalf("shell = %q, want %q", cfg.Shell, shellID)
	}
	if !cfg.Trust.Approval.TestLaneAllowWorkdir {
		t.Fatal("trust.approval.test_lane_allow_workdir did not load")
	}
	sec := approvalSection(cfg)
	if sec.Shell != shellID {
		t.Fatalf("approval shell = %q, want %q", sec.Shell, shellID)
	}
	if !sec.TestLaneAllowWorkdir {
		t.Fatal("approvalSection dropped the test-lane switch")
	}
	for _, g := range settingGroups(&cfg) {
		for _, k := range g.Knobs {
			if k.Key == "trust.approval.test_lane_allow_workdir" {
				t.Fatal("the test-lane switch must not be an app settings row")
			}
		}
	}
}

// TestTerminalFactRequiresCharDevice: a piped stdin or a redirected stdout is a run with
// no terminal, so the loop records no terminal fact and the gate refuses instead of
// asking a person (approval's terminal-attached test holds the refusal side).
func TestTerminalFactRequiresCharDevice(t *testing.T) {
	in, inW, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	defer in.Close()
	defer inW.Close()
	outR, out, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	defer outR.Close()
	defer out.Close()
	if terminalAttached(in, out) {
		t.Fatal("a pipe pair must not count as an attached terminal")
	}
	f, err := os.CreateTemp(t.TempDir(), "redirect")
	if err != nil {
		t.Fatalf("temp file: %v", err)
	}
	defer f.Close()
	if terminalAttached(f, f) {
		t.Fatal("a regular file must not count as an attached terminal")
	}
	ctx := core.WithRunOrigin(context.Background(), "interactive")
	if core.RunTerminalAttached(ctx) {
		t.Fatal("the terminal fact must not be present without the stamp")
	}
}

// TestPrintApprovalCard: the approval question appears in the terminal with the command,
// the reason and the two answers the person types.
func TestPrintApprovalCard(t *testing.T) {
	var buf bytes.Buffer
	lo := &cliLoop{out: bufio.NewWriter(&buf)}
	lo.printApprovalCard(core.QuestionPrompt{
		Kind:  core.QuestionKindApproval,
		Title: "approve shell.run",
		Body:  "reason: file removal outside the work folder",
	})
	got := buf.String()
	for _, want := range []string{"approval needed", "approve shell.run", "file removal outside the work folder", "to approve", "to deny"} {
		if !strings.Contains(got, want) {
			t.Errorf("approval card output missing %q: %q", want, got)
		}
	}
}

// TestPrintApprovalCardShowsTheCommand: the card's head is the agent's line, so the
// terminal prints the command field the person is approving; a card written before the
// field existed keeps its title as the head with no second line.
func TestPrintApprovalCardShowsTheCommand(t *testing.T) {
	var buf bytes.Buffer
	lo := &cliLoop{out: bufio.NewWriter(&buf)}
	lo.printApprovalCard(core.QuestionPrompt{
		Kind:    core.QuestionKindApproval,
		Title:   "Remove the stale notes file",
		Command: "rm notes.md",
		Body:    "approval gate - workspace_escape: reaches outside the workspace: /etc/hosts",
	})
	got := buf.String()
	for _, want := range []string{"Remove the stale notes file", "rm notes.md", "to approve"} {
		if !strings.Contains(got, want) {
			t.Errorf("approval card output missing %q: %q", want, got)
		}
	}

	buf.Reset()
	lo.printApprovalCard(core.QuestionPrompt{
		Kind:  core.QuestionKindApproval,
		Title: "rm notes.md",
		Body:  "reason: file removal outside the work folder",
	})
	old := buf.String()
	if !strings.Contains(old, "rm notes.md") {
		t.Errorf("a pre-change card must still print its title: %q", old)
	}
	if strings.Contains(old, "command:") {
		t.Errorf("a pre-change card must not grow a command line: %q", old)
	}
}
