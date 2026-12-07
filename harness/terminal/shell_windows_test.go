//go:build windows

package terminal

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"strings"
	"testing"
	"unicode/utf16"
)

// The windows adapter table: each pick's raw line must reach the child byte-exact - cmd
// through its raw command line, PowerShell through its encoded script, git bash through
// one argv element.

func TestCMDAdapterKeepsTheRawLine(t *testing.T) {
	t.Cleanup(func() { _ = SetShell("") })
	if err := SetShell(""); err != nil {
		t.Fatalf("clear: %v", err)
	}
	line := `echo "a b" & echo %PATH%`
	c, err := detachedShellCommand(line)
	if err != nil {
		t.Fatalf("detachedShellCommand: %v", err)
	}
	if c.SysProcAttr == nil || c.SysProcAttr.CmdLine != "cmd /C "+line {
		t.Fatalf("cmd must carry the line byte-for-byte on a raw command line, got %q", c.SysProcAttr.CmdLine)
	}
	if len(c.Args) != 1 {
		t.Fatalf("cmd's argv must stay re-quote-free, got %v", c.Args)
	}
}

func TestPowerShellAdapterSurvivesVariables(t *testing.T) {
	if _, ok := resolveShell("powershell"); !ok {
		t.Skip("no PowerShell on this machine")
	}
	t.Cleanup(func() { _ = SetShell("") })
	if err := SetShell("powershell"); err != nil {
		t.Fatalf("set: %v", err)
	}
	script := `$x = 5; Write-Output "x=$x"`
	c, err := detachedShellCommand(script)
	if err != nil {
		t.Fatalf("detachedShellCommand: %v", err)
	}
	encoded := c.Args[len(c.Args)-1]
	decoded, derr := base64.StdEncoding.DecodeString(encoded)
	if derr != nil {
		t.Fatalf("the encoded command is not base64: %v", derr)
	}
	if len(decoded)%2 != 0 {
		t.Fatalf("the encoded command is not UTF-16LE (odd byte count %d)", len(decoded))
	}
	units := make([]uint16, len(decoded)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(decoded[i*2:])
	}
	if got := string(utf16.Decode(units)); got != powerShellPreamble+script {
		t.Fatalf("the script must survive byte-for-byte after the progress preamble: got %q, want %q", got, powerShellPreamble+script)
	}
	// The live proof: the $ survives PowerShell's own parser, not just the encoder.
	c.Dir = t.TempDir()
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("run: %v\nout: %q", err, out)
	}
	if !strings.Contains(string(out), "x=5") {
		t.Fatalf("the variable did not expand in the child: %q", out)
	}
	if strings.Contains(string(out), "CLIXML") {
		t.Fatalf("the first-use progress record leaked into the log: %q", out)
	}
}

func TestGitBashAdapterSurvivesQuoting(t *testing.T) {
	if _, ok := resolveShell("git-bash"); !ok {
		t.Skip("no git bash on this machine")
	}
	t.Cleanup(func() { _ = SetShell("") })
	if err := SetShell("git-bash"); err != nil {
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

// TestShellRunEchoDollarZero walks the detected shells through Registry.Spawn - the exact
// path shell.run takes - and reads each log back. The outputs are the receipt: cmd prints
// the literal $0, bash names itself, PowerShell expands the undefined $0 to nothing.
func TestShellRunEchoDollarZero(t *testing.T) {
	t.Cleanup(func() { _ = SetShell("") })
	r := testRegistry(t)
	want := map[string]func(string) bool{
		"cmd":        func(out string) bool { return strings.TrimSpace(out) == "$0" },
		"git-bash":   func(out string) bool { return strings.HasSuffix(strings.TrimSpace(out), "bash") },
		"powershell": func(out string) bool { return strings.TrimSpace(out) == "" && !strings.Contains(out, "CLIXML") },
	}
	for _, choice := range ShellChoices() {
		check, ok := want[choice.ID]
		if !ok {
			continue
		}
		if err := SetShell(choice.ID); err != nil {
			t.Fatalf("set %s: %v", choice.ID, err)
		}
		e, err := r.Spawn(context.Background(), "echo $0", "dollar-"+choice.ID, "")
		if err != nil {
			t.Fatalf("%s: spawn: %v", choice.ID, err)
		}
		waitFor(t, testWaitTimeout, choice.ID+" exit", func() bool {
			cur, found := r.Find(e.ID)
			return found && cur.Exited
		})
		out, _, _, err := r.Read(e.ID, 50)
		if err != nil {
			t.Fatalf("%s: read: %v", choice.ID, err)
		}
		t.Logf("%s echo $0 -> %q", choice.ID, out)
		if !check(out) {
			t.Fatalf("%s: echo $0 output %q does not match the shell's own semantics", choice.ID, out)
		}
	}
}
