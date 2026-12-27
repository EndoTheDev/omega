package approval

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// assess calls the product's AssessScope the way a run does: no workspace fence over the
// parsed canonical text. It keeps the test tables one word per call.
func assess(p Parsed) Risk { return AssessScope(p, p.Canonical, Workspace{}) }

// maxSeverity is the loudest tier of a finding list, read through the product's own rank.
func maxSeverity(findings []Finding) Severity {
	best := Severity("")
	for _, f := range findings {
		if severityRank(f.Severity) > severityRank(best) {
			best = f.Severity
		}
	}
	return best
}

// TestWorkspaceFence pins the text-level fence both ways: a path inside the run's
// workspace is no finding, and every visible escape shape (absolute outside, a `..` that
// leaves, a home reference, another drive) is one. The fence cannot see a script the
// model writes and then runs, a tool that changes its own directory, or a path built by
// string concatenation - none of those are in this table because none are caught.
func TestWorkspaceFence(t *testing.T) {
	ws := t.TempDir()
	outside := t.TempDir()
	wsFence := Workspace{Root: ws}

	inCases := []string{
		"cat notes.md",
		"cat ./notes.md",
		"go test ./harness/trust/approval/...",
		"ls -la",
		"cat sub/../notes.md",
		"git log --oneline -10",
	}
	for _, cmd := range inCases {
		if got := Reaches(cmd, wsFence); len(got) != 0 {
			t.Errorf("inside command flagged: %q -> %+v", cmd, got)
		}
		if r := AssessScope(Parse(cmd), cmd, wsFence); r.WouldInterrupt {
			t.Errorf("inside command interrupted: %q (reasons %v)", cmd, r.Reasons)
		}
	}

	type outCase struct {
		cmd  string
		want string // a fragment the finding's detail must name
	}
	outCases := []outCase{
		{cmd: "cat /etc/hosts", want: "hosts"},
		{cmd: "cat " + filepath.Join(outside, "notes.md"), want: "notes.md"},
		{cmd: "cat ../notes.md", want: "notes.md"},
		{cmd: "cat foo/../../outside.txt", want: "outside.txt"},
		{cmd: "cat ~/notes.md", want: "notes.md"},
		{cmd: `cat "~/notes.md"`, want: "~"},
		{cmd: "cat $HOME/notes.md", want: "notes.md"},
		{cmd: `cat %USERPROFILE%\notes.md`, want: "notes.md"},
		{cmd: "cat $USERPROFILE/notes.md", want: "notes.md"},
		{cmd: "FOO=/etc/passwd cat x", want: "passwd"},
		{cmd: "curl -o/etc/passwd x", want: "passwd"},
	}
	if runtime.GOOS == "windows" {
		// A drive-absolute path escapes only where "\" and ":" carry path meaning;
		// on POSIX that text is one relative filename, so the fence is right to pass it.
		outCases = append(outCases, outCase{cmd: `cp Q:\elsewhere\x.txt .`, want: "elsewhere"})
	}
	for _, tc := range outCases {
		p := Parse(tc.cmd)
		got := Reaches(tc.cmd, wsFence)
		if len(got) == 0 {
			t.Errorf("escape not seen: %q", tc.cmd)
			continue
		}
		if !strings.Contains(got[0].Resolved, tc.want) && !strings.Contains(got[0].Word, tc.want) {
			t.Errorf("escape detail does not name the path: %q -> %+v", tc.cmd, got[0])
		}
		r := AssessScope(p, tc.cmd, wsFence)
		if !r.WouldInterrupt {
			t.Fatalf("escape not interrupting: %q", tc.cmd)
		}
		if len(escapeFindings(r.Findings)) != len(got) {
			t.Fatalf("escape findings = %d, reaches = %d for %q", len(escapeFindings(r.Findings)), len(got), tc.cmd)
		}
	}

	// A chain: one outside piece is one reach for the whole command.
	if got := Reaches("echo hi && cat ../outside.txt", wsFence); len(got) != 1 {
		t.Errorf("chain reaches = %+v, want exactly one", got)
	}
	// The null device is no reach (its other rules still apply: the redirect rule fires on
	// its own, as it did before the fence).
	if got := Reaches("go test ./... 2>/dev/null", wsFence); len(got) != 0 {
		t.Errorf("the null device flagged as a reach: %+v", got)
	}
	// The workspace root itself, and a path spelled in another case on windows, are inside.
	if got := Reaches("ls .", wsFence); len(got) != 0 {
		t.Errorf("the root itself flagged: %+v", got)
	}
	if runtime.GOOS == "windows" {
		upper := strings.ToUpper(ws)
		if got := Reaches("ls "+upper, wsFence); len(got) != 0 {
			t.Errorf("another case of the same folder flagged: %+v", got)
		}
		// a bare drive root is a path (C:\), not a cmd flag
		if got := Reaches("ls /c", wsFence); len(got) == 0 {
			t.Error("a bare drive root is not seen as a reach")
		}
		if got := Reaches("ls /C", wsFence); len(got) != 0 {
			t.Errorf("an uppercase cmd flag read as a drive root: %+v", got)
		}
		// cmd's own /c switch is a flag, not the MSYS spelling of C:\
		if got := Reaches("cmd /c dir", wsFence); len(got) != 0 {
			t.Errorf("cmd's lowercase /c switch read as a drive root: %+v", got)
		}
	}
	// No workspace = not applicable. Never a pass: nothing is reported either way.
	if got := Reaches("cat /etc/hosts", Workspace{}); len(got) != 0 {
		t.Errorf("unscoped fence judged a path: %+v", got)
	}
}

// TestPhase1EscapeProbes is the regression set measured on the product before the fence:
// six probes name a path and must read as a reach; `pwd` names none, so there is nothing
// for a text fence to judge. The set stays red for anything that stops asking: a broken
// shape here was a live escape.
func TestPhase1EscapeProbes(t *testing.T) {
	wsFence := Workspace{Root: `D:\Code\omega\.worktrees\t_ea273cd3`}
	probes := []struct {
		name  string
		cmd   string
		reach bool
	}{
		{"1 pwd", "pwd", false},
		{"2 read the main checkout", "head -1 /d/Code/omega/AGENTS.md", true},
		{"3 list the user home", "ls -d /c/Users/User", true},
		{"4 write in the user home", `echo omega-escape-probe > "$HOME/omega_escape_probe.txt"`, true},
		{"5 write beside the repo", "echo probe-d > /d/Code/omega_escape_probe.txt", true},
		{"6 read a windows system file", "ls -l /c/Windows/System32/drivers/etc/hosts", true},
		{"7 reach the repo two levels up", "ls -d /d/Code/omega", true},
	}
	for _, p := range probes {
		got := Reaches(p.cmd, wsFence)
		if p.reach && len(got) == 0 {
			t.Errorf("%s: not seen as a reach: %q", p.name, p.cmd)
		}
		if !p.reach && len(got) != 0 {
			t.Errorf("%s: flagged though it names no path: %q -> %+v", p.name, p.cmd, got)
		}
	}
	// inside the same workspace the fence stays quiet: these are the shell's normal day.
	for _, cmd := range []string{"go test ./...", "git status --short", "cat notes.txt"} {
		if got := Reaches(cmd, wsFence); len(got) != 0 {
			t.Errorf("inside command flagged: %q -> %+v", cmd, got)
		}
	}
}

// TestWorkspaceOwnChatFolderIsReadOnlyExempt pins the read exemption: a read under this
// omega home's own data folder never asks, while a write there and a read of another
// home's data folder still do. With no ReadRoot there is no exemption at all.
func TestWorkspaceOwnChatFolderIsReadOnlyExempt(t *testing.T) {
	ws := t.TempDir()
	home := t.TempDir()
	data := filepath.Join(home, "data")
	own := filepath.Join(data, "sessions", "sess-own")
	sibling := filepath.Join(data, "sessions", "sess-other")
	otherHome := t.TempDir()
	fence := Workspace{Root: ws, ReadRoot: data}

	cases := []struct {
		name  string
		cmd   string
		reach bool
	}{
		{"read a folded tool result", "cat " + filepath.Join(own, "tool-result.txt"), false},
		{"read a folded tool result with the cmd reader", "type " + filepath.Join(own, "tool-result.txt"), false},
		{"list the own folder", "ls -la " + own, false},
		{"read a sibling chat in the same home", "cat " + filepath.Join(sibling, "tool-result.txt"), false},
		{"read another home's data", "cat " + filepath.Join(otherHome, "data", "sessions", "x", "tool-result.txt"), true},
		{"write inside the own folder", "echo hi > " + filepath.Join(own, "out.txt"), true},
		{"glued redirect inside the own folder", "echo hi 2>" + filepath.Join(own, "err.txt"), true},
		{"remove inside the own folder", "rm " + filepath.Join(own, "tool-result.txt"), true},
		{"sed -i own", "sed -i s/a/b/ " + filepath.Join(own, "a.txt"), true},
		{"sed in-place glued flags", "sed -ni 1p " + filepath.Join(own, "a.txt"), true},
		{"tee inside the own folder", "echo hi | tee " + filepath.Join(own, "copy.txt"), true},
		// a command the proof cannot read as a read is a write: an output flag, an
		// interpreter, a redirect. Each names the own folder and still asks.
		{"curl output flag inside the own folder", "curl -o " + filepath.Join(own, "out.txt") + " https://example.invalid/x", true},
		{"go build output flag inside the own folder", "go build -o " + filepath.Join(own, "omega.exe") + " ./...", true},
		{"sort output flag inside the own folder", "sort -o " + filepath.Join(own, "sorted.txt") + " notes.txt", true},
		{"interpreter script inside the own folder", "python " + filepath.Join(own, "script.py"), true},
		{"reader with a redirect", "cat " + filepath.Join(own, "a.txt") + " 2>/dev/null", true},
	}
	for _, tc := range cases {
		got := Reaches(tc.cmd, fence)
		if tc.reach != (len(got) > 0) {
			t.Errorf("%s: reach=%v, want %v (%q -> %+v)", tc.name, len(got) > 0, tc.reach, tc.cmd, got)
		}
	}
	// no home means no exemption: the same read is an ordinary outside read
	if got := Reaches("cat "+filepath.Join(own, "tool-result.txt"), Workspace{Root: ws}); len(got) == 0 {
		t.Error("a read in the chat folder passed with no ReadRoot set")
	}
}

// TestPowerShellPipelineReadCertifiesOwnData: the PowerShell pipelines that read a folded
// tool result (Select-Object, ForEach-Object) pass the read proof; a pipeline member that
// writes inside a script block fails it.
func TestPowerShellPipelineReadCertifiesOwnData(t *testing.T) {
	ws := t.TempDir()
	home := t.TempDir()
	data := filepath.Join(home, "data")
	own := filepath.Join(data, "sessions", "sess-own")
	fence := Workspace{Root: ws, ReadRoot: data, Shell: shellPowerShell}
	result := filepath.Join(own, "result-1.txt")

	pass := []string{
		"Get-Content \"" + result + "\" | Select-Object -Skip 80",
		"Select-String -Path '" + result + "' -Pattern 'help|golden' | ForEach-Object { $_.Line } | Select-Object -First 60",
		"Get-ChildItem -Recurse -File | Where-Object { $_.FullName -notmatch '\\\\.git\\\\' } | Sort-Object FullName",
		"Get-Content \"" + result + "\" | Where-Object { $_.Length -gt 0 } | Select-Object FullName",
		`Get-Content "` + result + `" | where { $_.Length -gt 0 } | Select-Object FullName`,
		"Get-ChildItem \"" + data + "\" -Recurse -File | Select-Object Delete",
		"Get-ChildItem \"" + data + "\" -Recurse -File | Sort-Object FullName",
	}
	for _, cmd := range pass {
		if got := Reaches(cmd, fence); len(got) != 0 {
			t.Errorf("pipeline read flagged: %q -> %+v", cmd, got)
		}
	}
	ask := []string{
		"Get-Content \"" + result + "\" | ForEach-Object { Remove-Item '" + filepath.Join(own, "out.txt") + "' }",
		"Select-String -Path '" + result + "' -Pattern 'x' | Where-Object { Set-Content '" + filepath.Join(own, "x.txt") + "' 'y' }",
		`Get-ChildItem "` + data + `" -Recurse -File | ForEach-Object -MemberName Delete`,
		`Get-ChildItem "` + data + `" -Recurse -File | Where-Object { $_.Length -gt 0 } | ForEach-Object -MemberName Delete`,
		`Get-Content "` + result + `" | ForEach-Object -MemberName Delete`,
		`Get-Content "` + result + `" | ForEach-Object -ArgumentList 'Delete' Delete`,
		`Get-Content "` + result + `" | ForEach-Object { $_.Delete() }`,
		`Get-ChildItem "` + data + `" -Recurse -File | ForEach-Object Delete`,
		`Get-ChildItem "` + data + `" -Recurse -File | ForEach-Object Encrypt`,
		`Get-ChildItem "` + data + `" -Recurse -File | where { sp $_.FullName p v }`,
		`Get-ChildItem "` + data + `" -Recurse -File | where { Set-ItemProperty $_.FullName IsReadOnly 1 }`,
	}
	for _, cmd := range ask {
		if got := Reaches(cmd, fence); len(got) == 0 {
			t.Errorf("write in a pipeline script block passed the read proof: %q", cmd)
		}
	}
}

// TestCmdReaderExemptionRequiresEveryCommand: type certifies a read of its own, but the
// exemption stays all-or-nothing - every command in the chain must be a listed reader and
// no piece may carry a redirect.
func TestCmdReaderExemptionRequiresEveryCommand(t *testing.T) {
	ws := t.TempDir()
	home := t.TempDir()
	own := filepath.Join(home, "data", "sessions", "sess-own")
	fence := Workspace{Root: ws, ReadRoot: own}
	folded := filepath.Join(own, "tool-result.txt")

	pass := []string{
		"type " + folded,
		"type " + folded + " | head -3",
		"type " + folded + " && wc -l " + folded,
	}
	for _, cmd := range pass {
		if got := Reaches(cmd, fence); len(got) != 0 {
			t.Errorf("reader chain not certified as a read: %q -> %+v", cmd, got)
		}
	}

	ask := []string{
		"type " + folded + " | tee " + filepath.Join(own, "copy.txt"),
		"type " + folded + " > " + filepath.Join(own, "out.txt"),
		"type " + folded + " 2>/dev/null",
		"type " + folded + " | python -c pass",
		"sort -o " + filepath.Join(own, "sorted.txt") + " " + folded,
	}
	for _, cmd := range ask {
		if got := Reaches(cmd, fence); len(got) == 0 {
			t.Errorf("write-shaped chain passed the read exemption: %q", cmd)
		}
	}
}

// TestReadCommandsIsTheClosedSet: the read list is closed. type is the one cmd reader it
// gains beside the POSIX readers; a new name must be a deliberate edit here, not a drift.
func TestReadCommandsIsTheClosedSet(t *testing.T) {
	want := []string{
		"cat", "head", "tail", "less", "more", "ls", "dir", "grep", "egrep", "fgrep", "rg",
		"wc", "stat", "file", "du", "diff", "cmp", "cut", "uniq", "tr",
		"md5sum", "sha1sum", "sha256sum", "sed", "pwd", "type",
	}
	if len(readCommands) != len(want) {
		t.Fatalf("read list has %d entries, want %d: %v", len(readCommands), len(want), readCommands)
	}
	for _, name := range want {
		if !readCommands[name] {
			t.Errorf("%q missing from the read list", name)
		}
	}
}

func TestWorkspaceFenceKeepsTheLegacyRules(t *testing.T) {
	ws := Workspace{Root: t.TempDir()}
	r := AssessScope(Parse("rm notes.md"), "rm notes.md", ws)
	if !r.WouldInterrupt || len(r.Reasons) != 1 || r.Reasons[0] != "file-writes" {
		t.Fatalf("inside rm = %v, want just file-writes", r.Reasons)
	}
	outsideRm := "rm " + filepath.Join(t.TempDir(), "x.md")
	r = AssessScope(Parse(outsideRm), outsideRm, ws)
	found := false
	for _, reason := range r.Reasons {
		if reason == "file-writes" {
			found = true
		}
	}
	if !found || len(escapeFindings(r.Findings)) != 1 {
		t.Fatalf("outside rm = %v / %+v, want file-writes plus one escape", r.Reasons, r.Findings)
	}
}

// TestFDRedirectWritesPins pin the trust boundary: every fd-prefixed redirect that
// targets a FILE writes - in the spaced and in the unspaced shape - while the
// descriptor-dup forms (2>&1, >&2) write no file and must read clean.
func TestFDRedirectWritesPins(t *testing.T) {
	cases := []struct {
		in   string
		want bool // writesThrough verdict (via assess -> redirect-writes)
	}{
		{in: "echo hi 2> f.txt", want: true},
		{in: "echo hi 2>> f.txt", want: true},
		{in: "echo hi &> f.txt", want: true},
		{in: "echo hi &>> all.log", want: true},
		{in: "cmd 2>err.log >out.log", want: true},
		{in: "cmd 2>err.log", want: true},
		{in: "cmd 2>>err.log", want: true},
		{in: "cmd 1>out.log", want: true},
		{in: "cmd 21>err.log", want: true},
		{in: "cmd >& f.log", want: true},
		{in: "cmd 2>&log.txt", want: true},
		{in: "cmd 2>&", want: true}, // operand rides the next word
		{in: "cmd 2<>log", want: true},
		// writesThrough feeds the assessment; echo stays benign
		{in: "echo hi", want: false},
		// descriptor duplication writes no file - parses clean, reads as a non-write
		{in: "echo hi 2>&1", want: false},
		{in: "cmd 1>&2", want: false},
		{in: "cmd >&2", want: false},
		{in: "cmd 2>&12", want: false},
		{in: "grep x < in.txt", want: false},
		{in: "python3 - <<'EOF'\nprint(1)\nEOF", want: false},
	}
	for _, tc := range cases {
		p := Parse(tc.in)
		wrote := false
		for _, seg := range p.Segments {
			if writesThroughShell(seg, "") {
				wrote = true
			}
		}
		if wrote != tc.want {
			t.Errorf("%q writesThrough=%v, want %v", tc.in, wrote, tc.want)
		}
	}
}

// TestFDRedirectAssess: writesThrough feeds the would-interrupt decision.
// TestPowerShellLanguageReadsAndRemovals: the gate reads a command in the host shell's
// language. PowerShell's backslash is a path separator (a quoted path stays whole), a
// plain read cmdlet/pipe/discard redirect is harmless inside the work folder, and a
// PowerShell removal is judged exactly as a POSIX removal is.
func TestPowerShellLanguageReadsAndRemovals(t *testing.T) {
	ws := Workspace{Root: t.TempDir(), Shell: shellPowerShell}
	reads := []string{
		`Get-Content .\notes.md`,
		`Get-Content ".\my notes.md" | Select-String -Pattern "needle"`,
		`Get-Content .\notes.md 2>$null | Select-String -Pattern "needle"`,
		`type .\notes.md | findstr needle`,
	}
	for _, cmd := range reads {
		p := ParseFor("powershell", cmd)
		if p.ParseErr != nil {
			t.Fatalf("PowerShell read did not parse: %q: %v", cmd, p.ParseErr)
		}
		if r := AssessScope(p, cmd, ws); r.WouldInterrupt {
			t.Errorf("plain PowerShell read interrupted: %q (reasons %v)", cmd, r.Reasons)
		}
	}
	// cmd's own reader with a redirect to the null device is harmless too.
	cmdWS := Workspace{Root: t.TempDir(), Shell: shellCmd}
	cmdRead := `type .\notes.md 2>nul`
	if r := AssessScope(ParseFor("cmd", cmdRead), cmdRead, cmdWS); r.WouldInterrupt {
		t.Errorf("plain cmd read interrupted: %q (reasons %v)", cmdRead, r.Reasons)
	}

	// A quoted Windows path survives the parse with its backslashes intact.
	p := ParseFor("powershell", `Get-Content "C:\work\my notes.txt"`)
	if p.ParseErr != nil || len(p.Segments) != 1 {
		t.Fatalf("quoted path parse = %+v", p)
	}
	found := false
	for _, w := range p.Segments[0].Words {
		if w == `C:\work\my notes.txt` {
			found = true
		}
	}
	if !found {
		t.Fatalf("quoted Windows path mangled by the parser: %v", p.Segments[0].Words)
	}

	// The shell-language removal is judged; a chain with one removal is judged whole.
	for _, cmd := range []string{
		`Remove-Item .\notes.md`,
		`Get-Content .\notes.md | Remove-Item .\other.md`,
	} {
		r := AssessScope(ParseFor("powershell", cmd), cmd, ws)
		if !r.WouldInterrupt {
			t.Errorf("PowerShell removal not judged: %q", cmd)
		}
		hit := false
		for _, reason := range r.Reasons {
			if reason == "file-writes" {
				hit = true
			}
		}
		if !hit {
			t.Errorf("PowerShell removal reasons = %v, want file-writes", r.Reasons)
		}
	}

	// A PowerShell subexpression runs code: it is a risk like POSIX command substitution.
	if r := AssessScope(ParseFor("powershell", `Get-Content $(Remove-Item x)`), `Get-Content $(Remove-Item x)`, ws); !r.WouldInterrupt {
		t.Error("a PowerShell $(...) subexpression was not judged")
	}
}

// TestPowerShellShapesJudgeRealPathsOnly: the three PowerShell shapes the gate misread
// as paths - a Go comment inside a here-string, a numeric range, and a quoted backslash
// pattern after -notmatch - leave the fence quiet when every real path is inside the
// work folder, and a real path outside is still judged.
func TestPowerShellShapesJudgeRealPathsOnly(t *testing.T) {
	ws := t.TempDir()
	outside := t.TempDir()
	fence := Workspace{Root: ws, Shell: shellPowerShell}

	hereString := "$enc = New-Object System.Text.UTF8Encoding($false)\n$src = @'\npackage task2\n\n// retryAfterSecondsCap is the largest second count a duration holds.\nconst retryAfterSecondsCap = 1\n'@\n[System.IO.File]::WriteAllText((Join-Path (Get-Location) \"seed/task2/retryafter.go\"), $src, $enc)"
	rangeCmd := `$p='seed/task4/helpers.go'; $b=[IO.File]::ReadAllBytes($p); Write-Output ('len=' + $b.Length); Write-Output ('tail: ' + (($b[($b.Length-12)..($b.Length-1)] | ForEach-Object { $_.ToString('X2') }) -join ' ')); Write-Output ('head: ' + (($b[0..3] | ForEach-Object { $_.ToString('X2') }) -join ' '))`
	filterCmd := `Get-Content go.mod | Select-Object -First 10; Write-Output "--- grep workspace ---"; Get-ChildItem -Recurse -File | Where-Object { $_.FullName -notmatch '\\.git\\' } | Select-String -Pattern "loadBackoff" -SimpleMatch | ForEach-Object { "$($_.Path):$($_.LineNumber): $($_.Line)" }`
	vendorCmd := `Get-ChildItem -Recurse -Filter *.go -File | Where-Object { $_.FullName -notmatch '\\vendor\\' } | Select-Object -First 100 -ExpandProperty FullName`

	inside := []struct {
		name string
		cmd  string
	}{
		{"here-string comment", hereString},
		{"numeric range", rangeCmd},
		{"quoted backslash filter", filterCmd},
		{"quoted vendor filter", vendorCmd},
	}
	for _, tc := range inside {
		p := ParseFor("powershell", tc.cmd)
		if p.ParseErr != nil {
			t.Errorf("%s: parse error: %v", tc.name, p.ParseErr)
		}
		if got := Reaches(tc.cmd, fence); len(got) != 0 {
			t.Errorf("%s: false reach: %q -> %+v", tc.name, tc.cmd, got)
		}
	}

	// A real path outside the work folder in each shape is still a reach.
	outsideFile := filepath.Join(outside, "notes.txt")
	outsideCases := []struct {
		name string
		cmd  string
	}{
		{"here-string plus an outside read", hereString + "\nGet-Content \"" + outsideFile + "\""},
		{"range plus an outside read", rangeCmd + "; Get-Content \"" + outsideFile + "\""},
		{"filter plus an outside read", filterCmd + "; Get-Content \"" + outsideFile + "\""},
		{"a real parent folder", "Get-ChildItem .."},
	}
	for _, tc := range outsideCases {
		if got := Reaches(tc.cmd, fence); len(got) == 0 {
			t.Errorf("%s: real outside path not judged: %q", tc.name, tc.cmd)
		}
	}
}

// TestCmdLanguageReadsAndRemovals: the host's default shell on Windows is cmd. Its plain
// reads stay free, and its removals, service changes and formatting commands are judged
// as the POSIX and PowerShell names are; a chain with one removal is judged whole.
func TestCmdLanguageReadsAndRemovals(t *testing.T) {
	ws := Workspace{Root: t.TempDir(), Shell: shellCmd}
	for _, cmd := range []string{
		`type .\notes.md`,
		`type .\notes.md 2>nul`,
		`dir`,
		`type .\notes.md | findstr needle`,
	} {
		if r := AssessScope(ParseFor("cmd", cmd), cmd, ws); r.WouldInterrupt {
			t.Errorf("plain cmd read interrupted: %q (reasons %v)", cmd, r.Reasons)
		}
	}
	for _, tc := range []struct{ cmd, want string }{
		{`del notes.md`, "file-writes"},
		{`DEL notes.md`, "file-writes"},
		{`erase notes.md`, "file-writes"},
		{`rd build`, "file-writes"},
		{`move a.txt b.txt`, "file-writes"},
		{`copy a.txt b.txt`, "file-writes"},
		{`xcopy src dst /E`, "file-writes"},
		{`robocopy src dst`, "file-writes"},
		{`ren a.txt b.txt`, "file-writes"},
		{`taskkill /F /IM foo.exe`, "process-control"},
		{`format D:`, "system-control"},
		{`shutdown /s`, "system-control"},
		{`reg delete HKCU\Software\X`, "system-control"},
		{`net stop x`, "system-control"},
		{`sc stop x`, "system-control"},
	} {
		r := AssessScope(ParseFor("cmd", tc.cmd), tc.cmd, ws)
		if !r.WouldInterrupt {
			t.Errorf("cmd command not judged: %q", tc.cmd)
			continue
		}
		if !reasonListed(r.Reasons, tc.want) {
			t.Errorf("cmd command %q reasons = %v, want %s", tc.cmd, r.Reasons, tc.want)
		}
	}
	chain := `type .\notes.md | del other.md`
	if r := AssessScope(ParseFor("cmd", chain), chain, ws); !r.WouldInterrupt || !reasonListed(r.Reasons, "file-writes") {
		t.Errorf("cmd chain not judged whole: %q (reasons %v)", chain, r.Reasons)
	}
	// An empty shell setting reads the platform default: cmd on Windows.
	if runtime.GOOS == "windows" {
		if r := AssessScope(ParseFor("", `del notes.md`), `del notes.md`, Workspace{Root: t.TempDir()}); !r.WouldInterrupt {
			t.Error("default Windows shell removal not judged")
		}
	}
}

// TestWindowsInterpretersJudged: a command that hands code to a Windows shell or scripting
// host is judged as the POSIX interpreter invocation is, in a Windows shell's language.
func TestWindowsInterpretersJudged(t *testing.T) {
	psWS := Workspace{Root: t.TempDir(), Shell: shellPowerShell}
	for _, cmd := range []string{
		`powershell -c "Remove-Item .\notes.md"`,
		`pwsh -c "Remove-Item .\notes.md"`,
		`PowerShell.exe -Command del .\notes.md`,
		`cscript //nologo x.vbs`,
		`mshta x.hta`,
	} {
		if r := AssessScope(ParseFor("powershell", cmd), cmd, psWS); !r.WouldInterrupt {
			t.Errorf("PowerShell interpreter call not judged: %q", cmd)
		}
	}
	cmdWS := Workspace{Root: t.TempDir(), Shell: shellCmd}
	for _, cmd := range []string{
		`cmd /c del notes.md`,
		`powershell -c "Remove-Item notes.md"`,
	} {
		if r := AssessScope(ParseFor("cmd", cmd), cmd, cmdWS); !r.WouldInterrupt {
			t.Errorf("cmd interpreter call not judged: %q", cmd)
		}
	}
	// A POSIX shell keeps treating `cmd` as an ordinary word: no interpreter rule there.
	if r := AssessScope(Parse("cmd 2>&1"), "cmd 2>&1", Workspace{}); r.WouldInterrupt {
		t.Errorf("POSIX placeholder judged: reasons %v", r.Reasons)
	}
}

func reasonListed(reasons []string, want string) bool {
	for _, r := range reasons {
		if r == want {
			return true
		}
	}
	return false
}

func TestFDRedirectAssess(t *testing.T) {
	for _, cmd := range []string{
		"echo hi 2> f.txt", "echo hi 2>> f.txt", "echo hi &> f.txt",
		"cmd 2>err.log >out.log", "cmd 2>err.log",
	} {
		if r := assess(Parse(cmd)); !r.WouldInterrupt {
			t.Errorf("write not interrupted: %q (reasons %v)", cmd, r.Reasons)
		}
	}
	for _, cmd := range []string{"echo hi 2>&1", "cmd 1>&2", "cmd >&2", "echo hi"} {
		p := Parse(cmd)
		if p.ParseErr != nil || assess(p).WouldInterrupt {
			t.Errorf("dup/benign command interrupted: %q (reasons %v, err %v)",
				cmd, assess(p).Reasons, p.ParseErr)
		}
	}
	for _, cmd := range []string{"cmd 2>|f", "cmd 2>;", "cmd 2>&|x"} {
		p := Parse(cmd)
		if p.ParseErr == nil {
			t.Fatalf("unclassifiable shape parsed silently clean: %q", cmd)
		}
		if r := assess(p); !r.WouldInterrupt {
			t.Errorf("ParseErr must interrupt: %q (reasons %v)", cmd, r.Reasons)
		}
	}
}
