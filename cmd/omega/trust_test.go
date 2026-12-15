package main

import "testing"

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
	path := writeTestConfig(t, "provider:\n  model_name: test-model\nshell: powershell\ntrust:\n  approval:\n    mode: smart\n    test_lane_allow_workdir: true\n")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.Shell != "powershell" {
		t.Fatalf("shell = %q, want powershell", cfg.Shell)
	}
	if !cfg.Trust.Approval.TestLaneAllowWorkdir {
		t.Fatal("trust.approval.test_lane_allow_workdir did not load")
	}
	sec := approvalSection(cfg)
	if sec.Shell != "powershell" {
		t.Fatalf("approval shell = %q, want powershell", sec.Shell)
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
