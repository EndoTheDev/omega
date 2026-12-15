package approval

import (
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// The would-interrupt detector. Benign tool traffic pays one pass, never a cloud call.
// The detector is deliberately over-eager, never under: a false ask costs a click (or, in
// smart mode, one cheap forward pass); a false pass costs whatever the command does.

type Risk struct {
	WouldInterrupt bool
	Reasons        []string
	// Findings carries the same hits as structured records, one per reason with its
	// severity tier. The LEGACY shell rules ride Tiered=false, so their routing is
	// untouched (a hit still means "interrupt"); the severity is what the audit row and
	// the approval surface read.
	Findings []Finding
}

type Severity string

const (
	SeverityLow    Severity = "low"    // informational: the chip, never a decision
	SeverityMedium Severity = "medium" // suspicious: escalate (judge, then human)
	SeverityHigh   Severity = "high"   // blocks on its own - no model, no human needed
)

// Finding is one detector hit. Detector is the stable greppable name (audit row, judge
// payload, the approval surface's chip text); Detail names the concrete evidence (the
// host, the path) and never carries credential material.
//
// Tiered marks the safeagents detector set, whose SEVERITY decides the route: >=
// SeverityHigh blocks automatically, milder tiers only escalate. The legacy shell rules
// ride Tiered=false, where severity is a label and routing is unchanged.
type Finding struct {
	Detector string   `json:"detector"`
	Severity Severity `json:"severity"`
	Tiered   bool     `json:"tiered,omitempty"`
	Detail   string   `json:"detail,omitempty"`
}

// severityRank orders the tiers; unknown values rank below low.
func severityRank(s Severity) int {
	switch s {
	case SeverityHigh:
		return 3
	case SeverityMedium:
		return 2
	case SeverityLow:
		return 1
	}
	return 0
}

// MaxSeverity returns the loudest tier across findings ("" when none).
func MaxSeverity(findings []Finding) Severity {
	best := Severity("")
	for _, f := range findings {
		if severityRank(f.Severity) > severityRank(best) {
			best = f.Severity
		}
	}
	return best
}

// reasonSeverity assigns the legacy shell rules their informational tier. Routine dev
// traffic (a package install, a git branch, a redirect write) reads milder than the
// machine's destructive set - the label tells the truth about the rule, it does not change
// what the rule does.
var reasonSeverity = map[string]Severity{
	"system-control":       SeverityHigh,
	"process-control":      SeverityHigh,
	"file-writes":          SeverityHigh,
	"network-egress":       SeverityHigh,
	"secret-material":      SeverityHigh,
	"privilege-escalation": SeverityHigh,
	"dynamic-exec":         SeverityHigh,
	"script-execution":     SeverityHigh,
	"unparsable-command":   SeverityHigh,
	"command-substitution": SeverityMedium,
	"package-managers":     SeverityMedium,
	"git-history":          SeverityMedium,
	"redirect-writes":      SeverityLow,
}

type wordSet map[string]bool

func set(words ...string) wordSet {
	m := make(wordSet, len(words))
	for _, w := range words {
		m[w] = true
	}
	return m
}

// plainRule is one vocabulary rule: the rule's name and the command words that fire it.
type plainRule struct {
	name  string
	words wordSet
}

// Plain vocabulary rules: any of these words anywhere in a segment's parsed words.
var plainRules = []plainRule{
	{"system-control", set(
		"systemctl", "service", "sv", "rc-service", "rc-update", "reboot",
		"shutdown", "poweroff", "halt", "timedatectl", "hostnamectl",
		"losetup", "mount", "umount", "swapon", "swapoff", "useradd",
		"userdel", "usermod", "groupadd", "groupdel", "visudo", "crontab",
		"modprobe", "insmod", "rmmod", "kexec", "ip6tables", "iptables",
		"nft", "ufw", "firewall-cmd")},
	{"process-control", set(
		"kill", "pkill", "killall", "renice", "taskset")},
	{"file-writes", set(
		"rm", "rmdir", "unlink", "shred", "srm", "mkfs", "mke2fs", "mkswap",
		"truncate", "dd", "mv", "cp", "rsync", "ln", "chmod", "chown",
		"chgrp", "chattr", "install", "patch")},
	{"network-egress", set(
		"scp", "sftp", "ssh", "mosh", "nc", "ncat",
		"netcat", "socat", "telnet", "ftp", "gitsend")},
	{
		name: "secret-material", words: wordSet{}, // name/arg matching, see secretMaterialHit
	},
	{"privilege-escalation", set(
		"sudo", "su", "doas", "pkexec", "chroot", "setpriv")},
	{"dynamic-exec", set(
		"eval", "exec", "xargs", "nohup", "setsid")},
}

// Interpreters run code a file or stdin carries - the one family where the CODE is not the
// command text (a reviewer cannot read what `bash script.sh` does).
var interpreters = set(
	"bash", "sh", "zsh", "bash5", "dash", "ksh", "ash", "source", "node",
	"deno", "python", "python2", "python3", "pypy", "pypy3", "perl",
	"ruby", "php", "lua", "npx", "uvx", "bun", "javac")

// windowsInterpreters are the Windows shells and scripting hosts: a command that hands
// code to one of them is judged as a POSIX interpreter invocation is, but only when the
// host shell is a Windows one (`cmd` is also a common placeholder word in POSIX tests).
var windowsInterpreters = set("powershell", "pwsh", "cmd", "cscript", "mshta")

// interpreterWord is the command word for interpreter matching: the bare name,
// lowercased (Windows command names are case-insensitive) with a .exe suffix dropped.
func interpreterWord(w string) string {
	return strings.TrimSuffix(strings.ToLower(baseWord(w)), ".exe")
}

// isInterpreterWord reports an interpreter for the host shell's language.
func isInterpreterWord(w, shell string) bool {
	b := interpreterWord(w)
	if interpreters[b] {
		return true
	}
	return (shell == shellPowerShell || shell == shellCmd) && windowsInterpreters[b]
}

// interpreterInerts are interpreter args that execute nothing.
var interpreterInerts = set(
	"--version", "-V", "-v", "-h", "--help", "-help", "--usage", "-?")

var actionRules = []struct {
	name string
	tool map[string]wordSet
}{
	{"package-managers", map[string]wordSet{
		"apt":      set("install", "remove", "purge", "upgrade", "full-upgrade", "dist-upgrade", "autoremove", "hold", "unhold", "download"),
		"apt-get":  set("install", "remove", "purge", "upgrade", "dist-upgrade", "autoremove", "download"),
		"aptitude": set("install", "remove", "purge", "upgrade"),
		"dnf":      set("install", "remove", "erase", "upgrade", "downgrade", "autoremove", "distro-sync"),
		"yum":      set("install", "remove", "erase", "upgrade", "downgrade"),
		"zypper":   set("install", "remove", "rm", "in", "dup", "up"),
		"pacman":   set("-S", "-R", "-Rs", "-Rns", "-U", "-Syu", "-Su", "-Syy"),
		"yay":      set("-S", "-R", "-U", "-Syu"),
		"paru":     set("-S", "-R", "-U", "-Syu"),
		"apk":      set("add", "del", "del", "upgrade"),
		"emerge":   set("install", "unmerge", "emerge", "resume", "sync"),
		"brew":     set("install", "uninstall", "upgrade", "tap", "untap", "link"),
		"snap":     set("install", "remove", "refresh", "revert"),
		"flatpak":  set("install", "uninstall", "update", "override"),
		"dpkg":     set("-i", "-r", "--install", "--remove", "-P"),
		"rpm":      set("-i", "-U", "-e", "-F"),
		"gem":      set("install", "uninstall", "update", "cleanup"),
		"cargo":    set("install", "uninstall"),
		"npm":      set("install", "i", "rm", "uninstall", "remove", "link", "add", "dedupe", "exec", "cache"),
		"pnpm":     set("install", "i", "add", "remove", "rm", "link", "dlx", "store"),
		"yarn":     set("add", "remove", "install", "link", "dlx"),
		"bun":      set("add", "remove", "install", "link", "x", "pm"),
		"pip":      set("install", "uninstall"),
		"pip3":     set("install", "uninstall"),
		"uv":       set("pip", "tool", "add", "remove"),
		"poetry":   set("add", "remove", "install", "update", "publish"),
		"go":       set("install"),
		"deno":     set("install", "uninstall", "vendor"),
		"docker":   set("load", "import", "commit", "system", "image", "login", "logout", "tag", "buildx", "context", "save", "push", "pull", "rm", "rmi", "prune", "kill", "restart", "stop", "pause", "unpause", "update", "cp", "rename", "down", "up", "scale"),
	}},
	{"git-history", map[string]wordSet{
		"git": set("push", "remote", "filter-branch", "filter-repo", "repack", "gc", "prune", "am", "apply", "cherry-pick", "revert", "send-email", "im", "bundle", "bisect", "replace", "notes", "submodule", "worktree", "maintenance", "config", "init", "clone", "fetch", "stash", "tag", "branch", "checkout", "restore", "reset", "clean", "mv", "rebase", "merge", "commit", "add", "rm", "archive", "upload-pack", "daemon"),
	}},
}

// gitHardFlags are the flags that make an otherwise routine git subcommand destructive.
var gitHardFlags = set("--hard", "--force", "-f", "--prune", "--amend", "--no-gpg-sign", "--delete")

// Workspace is the run's folder fence for the would-interrupt pass: every path a command
// names is compared against Root. An empty Root means the run carried no workspace (the
// bare CLI loop, a worker with no project): the fence is NOT APPLICABLE - it declines to
// judge and never reports a pass, and the audit row claims nothing about reach.
//
// SCOPE HONESTY: this is a TEXT-LEVEL fence. It sees the paths a command writes down:
// an absolute path, a `..` that leaves, a home reference, a path on another drive. It
// does NOT see a script the model writes and then runs (the path lives in the script,
// not the command), a tool that changes its own directory, or a path built by string
// concatenation at run time. It is a guard, not a sealed workspace.
type Workspace struct {
	// Root is the run's workspace: the fence.
	Root string
	// CWD is where the command actually runs (shell.run's `dir`), when it differs from
	// Root. Relative paths resolve here; a CWD outside Root is itself a reach.
	CWD string
	// ReadRoot is this omega home's own data folder (<omega home>/data), where omega
	// writes sessions, folded tool results and stores. A read the fence certifies
	// (readOnlyCommand) under it never asks: the tool reads omega's own files by design,
	// on every lane. A WRITE there and a read of any other home's data stay reaches.
	// Empty means no exemption (no home): the fence behaves as before.
	ReadRoot string
	// Shell is the language the host's shell uses (shellPosix, shellCmd,
	// shellPowerShell). Empty means POSIX: the shell-specific null target and reader set
	// stay off.
	Shell string
}

// Scoped reports whether the fence has a root to judge against.
func (w Workspace) Scoped() bool { return w.Root != "" }

// DetectorOutsideWorkspace names the reach-outside rule.
const DetectorOutsideWorkspace = "outside-workspace"

// Reach is one visible path that leaves the workspace.
type Reach struct {
	Word     string // the path as the command spelled it
	Resolved string // the absolute target it resolves to
}

// Reaches returns the paths a command visibly aims outside the workspace. It reads the
// RAW command text, not the parsed words: the shell tokeniser treats a backslash as an
// escape, so a windows path (C:\Users\..., all backslashes) never survives the parse. An
// unscoped Workspace returns nothing (not applicable - see Workspace).
//
// The run's own chat folder is the one exempt place, and only when readOnlyCommand puts
// every piece of the command on the read list: see Workspace.
func Reaches(command string, ws Workspace) []Reach {
	if !ws.Scoped() {
		return nil
	}
	root := filepath.Clean(ws.Root)
	base := root
	if ws.CWD != "" {
		base = filepath.Clean(ws.CWD)
	}
	readOnly := readOnlyCommand(command, ws.Shell)
	var out []Reach
	seen := map[string]bool{}
	// the command's own working folder is a reach when it sits outside: every relative
	// path in the command then lands outside the workspace too. A read-only command run
	// from omega's own data folder is the one exemption.
	if !insideWorkspace(root, base) && !(readOnly && insideWorkspace(ws.ReadRoot, base)) {
		out = append(out, Reach{Resolved: base})
		seen[base] = true
	}
	prev := ""
	for _, tok := range rawTokens(command, ws.Shell) {
		w := tok.text
		if !cmdDriveFlag(prev, w) && !psPatternArg(ws.Shell, prev, tok) {
			if r, ok := reachWord(root, base, w); ok && !seen[r.Resolved] &&
				!(readOnly && insideWorkspace(ws.ReadRoot, r.Resolved)) {
				seen[r.Resolved] = true
				out = append(out, r)
			}
		}
		prev = w
	}
	return out
}

// cmdDriveFlag recognizes cmd's own bare drive-letter switch: after `cmd` (or cmd.exe), a
// two-letter lowercase /x is a switch (/c, /k, /q), not the MSYS spelling of a drive root.
func cmdDriveFlag(prev, word string) bool {
	name := strings.TrimSuffix(strings.ToLower(baseWord(normalizeWord(prev))), ".exe")
	if name != "cmd" {
		return false
	}
	w := normalizeWord(word)
	return len(w) == 2 && w[0] == '/' && w[1] >= 'a' && w[1] <= 'z'
}

// rawToken is one word of the raw command text. quoted marks a word that wore a quote
// pair: a quoted backslash pattern after a match operator is a pattern, not a path.
type rawToken struct {
	text   string
	quoted bool
}

// rawTokens splits a command into the words a human sees: unquoted whitespace and shell
// control operators separate, quoted text stays whole. In PowerShell a here-string body
// is masked (text, never code), a `a..b` range operator is not a word, and a quoted
// argument of a match/like operator is marked so the fence can read it as a pattern.
func rawTokens(command, shell string) []rawToken {
	if shell == shellPowerShell {
		command = maskPSHereStrings(command)
	}
	var out []rawToken
	var cur strings.Builder
	var quote rune
	quoted := false
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, rawToken{text: cur.String(), quoted: quoted})
			cur.Reset()
			quoted = false
		}
	}
	rs := []rune(command)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		if shell == shellPowerShell && r == '.' && i+1 < len(rs) && rs[i+1] == '.' && psRangeContext(rs, i) {
			flush()
			i++
			continue
		}
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
			quoted = true
		case r == ' ' || r == '	' || r == '\r' || r == '\n',
			r == ';' || r == '|' || r == '&' || r == '(' || r == ')',
			r == '<' || r == '>':
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}

// psRangeContext reports the PowerShell range operator `a..b`: the two dots sit directly
// against an expression on both sides (`$b[0..3]`, `($b.Length-12)..($b.Length-1)`). A
// standalone `..` (a parent folder) has a separator or the text end beside it.
func psRangeContext(rs []rune, i int) bool {
	if i == 0 || i+2 >= len(rs) {
		return false
	}
	return rangeOperandEnd(rs[i-1]) && rangeOperandStart(rs[i+2])
}

func rangeOperandEnd(r rune) bool {
	return r == ')' || r == ']' || r == '}' || r == '\'' || r == '"' ||
		r == '$' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

func rangeOperandStart(r rune) bool {
	return r == '(' || r == '[' || r == '{' || r == '\'' || r == '"' ||
		r == '$' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

// psPatternArg reports a quoted argument of a PowerShell match/like/replace operator: it
// is a regex or wildcard pattern, never a path the command opens.
func psPatternArg(shell, prev string, tok rawToken) bool {
	if shell != shellPowerShell || !tok.quoted {
		return false
	}
	switch strings.ToLower(prev) {
	case "-match", "-notmatch", "-imatch", "-cmatch",
		"-like", "-notlike", "-ilike", "-clike", "-replace", "-split":
		return true
	}
	return false
}

// reachWord judges one command word. ok=false covers "no path here" and "inside".
func reachWord(root, base, word string) (Reach, bool) {
	w := normalizeWord(word)
	if w == "" {
		return Reach{}, false
	}
	// user-home references are an escape by rule, before any resolution: the tool cannot
	// know the home directory is outside, it knows the command left the workspace's tree
	// the moment it wrote the reference down.
	if homeReference(w) {
		return Reach{Word: word, Resolved: w}, true
	}
	// the null device holds nothing back and writes nothing down: naming it is not a
	// reach, and `2>/dev/null` is everyday traffic.
	if nullDevices[strings.ToLower(w)] {
		return Reach{}, false
	}
	if !looksLikePath(w) {
		return Reach{}, false
	}
	resolved := resolvePathWord(base, w)
	if insideWorkspace(root, resolved) {
		return Reach{}, false
	}
	r := Reach{Word: word, Resolved: resolved}
	if w == resolved {
		r.Word = ""
	}
	return r, true
}

// normalizeWord strips the decorators a path wears in shell text: a variable assignment
// (FOO=/x, --out=/x), a flag glued onto its value (-o/etc/hosts), curl's file shorthand
// (@/x), and quotes the tokenizer left in a single-quoted segment.
func normalizeWord(raw string) string {
	w := strings.TrimSpace(raw)
	if w == "" || strings.Contains(w, "://") {
		return ""
	}
	if i := strings.Index(w, "="); i > 0 && assignmentName(w[:i]) {
		w = w[i+1:]
	}
	if strings.HasPrefix(w, "-") {
		if i := strings.IndexAny(w, `/\`); i > 1 && isFlagPrefix(w[:i]) {
			w = w[i:]
		}
	}
	w = strings.TrimPrefix(w, "@")
	w = strings.Trim(w, `"'`)
	return w
}

// assignmentName reports a shell variable or flag name before an '=': FOO, PATH, --out.
func assignmentName(s string) bool {
	if s == "" {
		return false
	}
	if s[0] == '-' {
		return true
	}
	for i, r := range s {
		switch {
		case r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
		case i > 0 && r >= '0' && r <= '9':
		default:
			return false
		}
	}
	return true
}

// isFlagPrefix reports a short flag glued onto a path (-o, -I, --out): letters, digits,
// dashes and underscores only.
func isFlagPrefix(s string) bool {
	if s == "" || s[0] != '-' {
		return false
	}
	for _, r := range s {
		switch {
		case r == '-' || r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9':
		default:
			return false
		}
	}
	return true
}

// homeReference names a user-home spelling: the tilde, $HOME (in either brace form), and
// the windows profile spellings. A home reference is a reach by rule; the tool cannot
// know where the home lands, but the command left the workspace tree by writing it.
func homeReference(w string) bool {
	if strings.HasPrefix(w, "~") {
		return true
	}
	up := strings.ToUpper(w)
	for _, ref := range []string{"$HOME", "$USERPROFILE", "%USERPROFILE%", "$HOMEPATH", "$HOMEDRIVE"} {
		if strings.Contains(up, ref) {
			return true
		}
	}
	return false
}

// nullDevices: the sink that keeps nothing. Naming one reaches no place that outlives the
// command, so the fence reads it as ordinary traffic rather than an escape.
var nullDevices = set("/dev/null", "nul")

// looksLikePath: a bare word is not a path; a "." / ".." word is, and so is anything
// carrying a separator or a volume name. A single-letter cmd-style flag (/C, /S) is a
// flag, not a path - anything deeper is a path.
func looksLikePath(w string) bool {
	if w == "." || w == ".." {
		return true
	}
	if _, ok := msysDrivePath(w); ok {
		return true
	}
	if strings.HasPrefix(w, "/") && len(w) <= 3 && !strings.ContainsAny(w[1:], `/\`) {
		return false
	}
	if strings.ContainsAny(w, `/\`) {
		return true
	}
	return filepath.VolumeName(w) != ""
}

// resolvePathWord turns a command word into the path it names, with the command's working
// folder as the base for a relative one. A leading "/" on Windows is the drive-relative
// spelling a shell gives it, so it resolves against the base's own volume.
func resolvePathWord(base, w string) string {
	if filepath.IsAbs(w) {
		return filepath.Clean(w)
	}
	if p, ok := msysDrivePath(w); ok {
		return p
	}
	if strings.HasPrefix(w, "/") || strings.HasPrefix(w, `\`) {
		if vol := filepath.VolumeName(base); vol != "" {
			return filepath.Clean(vol + string(filepath.Separator) + w)
		}
		return filepath.Clean(w)
	}
	return filepath.Clean(filepath.Join(base, w))
}

// msysDrivePath maps the POSIX spelling of a windows drive path (/c/Users/...) to its
// drive form (C:\Users\...): a bash-backed shell on windows names every drive that way,
// and the path is a real escape whoever typed it. A bare root (/c) maps to C:\, but only
// in lowercase: the documented cmd flags (/C, /S, /D) keep reading as flags.
func msysDrivePath(w string) (string, bool) {
	if runtime.GOOS != "windows" || len(w) < 2 || w[0] != '/' {
		return "", false
	}
	c := w[1]
	if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
		return "", false
	}
	if len(w) == 2 {
		if c < 'a' || c > 'z' {
			return "", false
		}
		return strings.ToUpper(string(c)) + ":" + string(filepath.Separator), true
	}
	if w[2] != '/' {
		return "", false
	}
	return filepath.Clean(strings.ToUpper(string(c)) + ":" + string(filepath.Separator) + w[3:]), true
}

// insideWorkspace reports whether path sits at or under root. A different volume never
// does. Windows compares case-folded: NTFS is case-insensitive, so a path spelled in
// another case is still the same folder.
func insideWorkspace(root, path string) bool {
	if root == "" {
		return false
	}
	r, p := filepath.Clean(root), filepath.Clean(path)
	if runtime.GOOS == "windows" {
		r, p = strings.ToLower(r), strings.ToLower(p)
	}
	if p == r {
		return true
	}
	return strings.HasPrefix(p, strings.TrimSuffix(r, string(filepath.Separator))+string(filepath.Separator))
}

// readCommands are the commands that only read. A path under the run's own chat folder is
// exempt from the fence only when EVERY command in the chain is one of these and the
// command carries no redirect. The list is deliberately small: a command it does not know
// asks, because an unknown writer must never pass as a reader.
var readCommands = set(
	"cat", "head", "tail", "less", "more", "ls", "dir", "grep", "egrep", "fgrep", "rg",
	"wc", "stat", "file", "du", "diff", "cmp", "cut", "uniq", "tr",
	"md5sum", "sha1sum", "sha256sum", "sed", "pwd",
	"type") // cmd's reader: prints the text of the file it is given

// psReadCommands are the PowerShell readers: the cmdlets and aliases that only read a
// file or a listing. They join the read proof only when the host shell is PowerShell.
// The pipeline object cmdlets (select-object, foreach-object, where-object, sort-object)
// pass objects through; their arguments are checked against an allowlist by
// readOnlyPipelineArgs so a script block that writes or runs a command fails the proof.
var psReadCommands = set(
	"get-content", "gc", "select-string", "sls", "get-childitem", "gci",
	"get-item", "gi", "get-location", "gl", "get-filehash", "measure-object",
	"measure", "compare-object", "diff", "write-output", "echo", "findstr", "where",
	"select-object", "foreach-object", "where-object", "sort-object")

// psPipelineCmds are the PowerShell cmdlets whose arguments can carry a script block.
var psPipelineCmds = set("select-object", "foreach-object", "where-object", "sort-object")

// psPipelineCmdlet resolves a PowerShell command word to the allowlisted pipeline cmdlet
// whose argument rules it follows. `where` is the alias of Where-Object in PowerShell,
// so it carries a script block and is held to the same allowlist; the other reader
// aliases a script-block cmdlet has (`%`, `?`) are not readers here and fail the proof.
func psPipelineCmdlet(name string) (string, bool) {
	if name == "where" {
		return "where-object", true
	}
	if psPipelineCmds[name] {
		return name, true
	}
	return "", false
}

// psPipelineParams are the parameters a pipeline cmdlet may take in the read proof:
// paging, property selection and ordering. Any other parameter fails the proof, which is
// what keeps ForEach-Object's -MemberName and -ArgumentList (any method on the piped
// object, Delete included) and every prefix abbreviation of them out.
var psPipelineParams = set(
	"property", "expandproperty", "excludeproperty", "inputobject", "value",
	"first", "last", "skip", "skiplast", "unique", "index",
	"descending", "casesensitive", "caseinsensitive", "stable", "top", "bottom")

// psCompareOps are the comparison and logical operators a Where-Object script block may
// carry. Their c- and i- prefixed variants are accepted beside the bare form.
var psCompareOps = set(
	"eq", "ne", "gt", "ge", "lt", "le", "like", "notlike", "match", "notmatch",
	"contains", "notcontains", "in", "notin", "replace", "split", "is", "isnot",
	"and", "or", "xor", "not")

// readOnlyCommand certifies a command as a read: every piece of it is on the read list
// and nothing is redirected. Only such a command gets the omega-data read exemption - an
// output flag (curl -o, sort -o, go build -o), an interpreter (python -c) or any command
// the list does not know is treated as a write and asks. The check is text-level like the
// rest of the fence: a write hidden inside a script body is not seen.
func readOnlyCommand(command, shell string) bool {
	if shell == shellPowerShell {
		command = maskPSHereStrings(command)
	}
	segs := rawSegments(command)
	if len(segs) == 0 {
		return false
	}
	for _, seg := range segs {
		if !readOnlySegment(seg, shell) {
			return false
		}
	}
	return true
}

// readOnlySegment proves one command piece: no redirect, and the command word is a known
// reader. sed with an in-place flag rewrites its file, so it fails the proof. A PowerShell
// pipeline cmdlet's arguments are held to the read-proof allowlist: a script block that
// runs a command or a method fails it.
func readOnlySegment(toks []rawToken, shell string) bool {
	for _, tok := range toks {
		if _, _, isRedirect := redirectWrite(tok.text); isRedirect {
			if windowsNullRedirect(tok.text, shell) {
				continue
			}
			return false
		}
	}
	i := 0
	for i < len(toks) {
		if eq := strings.Index(toks[i].text, "="); eq > 0 && assignmentName(toks[i].text[:eq]) {
			i++ // FOO=bar before the command word
			continue
		}
		break
	}
	if i == len(toks) {
		return true // a bare assignment runs no command
	}
	name := strings.ToLower(baseWord(toks[i].text))
	if !readCommands[name] && !(shell == shellPowerShell && psReadCommands[name]) {
		return false
	}
	if shell == shellPowerShell {
		if cmdlet, ok := psPipelineCmdlet(name); ok && !readOnlyPipelineArgs(cmdlet, toks[i+1:]) {
			return false
		}
	}
	if name == "sed" {
		for _, tok := range toks[i+1:] {
			a := tok.text
			// -i, -i.bak, -ni (an in-place flag glued onto others), --in-place
			glued := strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") &&
				strings.ContainsRune(a[1:], 'i')
			if a == "-i" || strings.HasPrefix(a, "-i.") || strings.HasPrefix(a, "--in-place") || glued {
				return false
			}
		}
	}
	return true
}

// readOnlyPipelineArgs checks a PowerShell pipeline cmdlet's arguments against an
// allowlist: safe parameters, plain values, and script blocks whose tokens are only
// member access, comparison operators and literals. A method call, a .NET type literal,
// a nested command or a redirect each needs a character or a token outside that list, so
// it fails the read proof and the command is judged as before. A script block split by a
// separator arrives with unbalanced braces and fails the same way. A bare value binds to
// the cmdlet's position 0 parameter: -MemberName on ForEach-Object (a method on every
// piped object), -FilterScript on Where-Object. Neither takes a bare value in the proof.
func readOnlyPipelineArgs(cmdlet string, args []rawToken) bool {
	depth := 0
	for _, a := range args {
		if _, _, isRedirect := redirectWrite(a.text); isRedirect {
			return false
		}
		if !psPipelineArg(cmdlet, a, &depth) {
			return false
		}
	}
	return depth == 0
}

// psPipelineArg checks one argument token of a pipeline cmdlet, tracking whether it sits
// inside a script block. A quoted token is a literal; braces in unquoted tokens open and
// close a block.
func psPipelineArg(cmdlet string, tok rawToken, depth *int) bool {
	if tok.quoted {
		if *depth == 0 {
			if !psAllowsBareValue(cmdlet) {
				return false
			}
			return psPlainArgRunes(tok.text)
		}
		return psScriptRunes(tok.text)
	}
	rs := []rune(tok.text)
	if *depth == 0 && !strings.ContainsAny(tok.text, "{}") {
		return psPlainArgToken(cmdlet, tok)
	}
	for len(rs) > 0 {
		if *depth == 0 {
			if rs[0] != '{' {
				return false // a brace glued to a plain argument
			}
			*depth = 1
			rs = rs[1:]
			continue
		}
		if rs[0] == '}' {
			*depth = 0
			rs = rs[1:]
			continue
		}
		end := -1
		for i, r := range rs {
			if r == '{' || r == '}' {
				end = i
				break
			}
		}
		piece := rs
		if end >= 0 {
			piece = rs[:end]
			if rs[end] == '{' {
				return false // a nested block never belongs to a safe read
			}
			rs = rs[end:]
		} else {
			rs = nil
		}
		if !psScriptToken(rawToken{text: string(piece)}) {
			return false
		}
	}
	return true
}

// psAllowsBareValue reports whether a pipeline cmdlet may take a bare positional value in
// the read proof. Select-Object and Sort-Object bind it to a property name; ForEach-Object
// binds it to -MemberName and Where-Object to -FilterScript, so those two refuse it.
func psAllowsBareValue(cmdlet string) bool {
	return cmdlet == "select-object" || cmdlet == "sort-object"
}

// psPlainArgToken checks a pipeline cmdlet argument outside a script block: a parameter
// from the allowlist (with an optional glued value) or a plain value when the cmdlet
// binds one positionally as a property name.
func psPlainArgToken(cmdlet string, tok rawToken) bool {
	if strings.HasPrefix(tok.text, "-") {
		name, val, glued := strings.Cut(strings.ToLower(tok.text), ":")
		if !psPipelineParams[strings.TrimPrefix(name, "-")] && !psOperatorWord(name) {
			return false
		}
		return !glued || psPlainArgRunes(val)
	}
	if !psAllowsBareValue(cmdlet) {
		return false
	}
	return psPlainArgRunes(tok.text)
}

// psScriptToken checks one word inside a script block: a member access, a comparison or
// logical operator, or a number. A bare command word fails the proof.
func psScriptToken(tok rawToken) bool {
	if tok.quoted {
		return psScriptRunes(tok.text)
	}
	if tok.text == "" {
		return true
	}
	if strings.HasPrefix(tok.text, "$") {
		return psMemberAccess(tok.text)
	}
	if strings.HasPrefix(tok.text, "-") {
		if psNumberLiteral(tok.text) {
			return true
		}
		return psOperatorWord(tok.text)
	}
	return psNumberLiteral(tok.text)
}

// psMemberAccess reports a variable or member chain: $_ , $_.Line , $_.FullName .
func psMemberAccess(tok string) bool {
	if len(tok) < 2 || tok[0] != '$' {
		return false
	}
	prevDot := false
	for _, r := range tok[1:] {
		switch {
		case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_':
			prevDot = false
		case r == '.' && !prevDot:
			prevDot = true
		default:
			return false
		}
	}
	return !prevDot
}

// psNumberLiteral reports a PowerShell number literal: 0, 12, 1.5, -1.
func psNumberLiteral(s string) bool {
	s = strings.TrimPrefix(s, "-")
	if s == "" {
		return false
	}
	dot := false
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
		case r == '.' && !dot:
			dot = true
		default:
			return false
		}
	}
	return true
}

// psOperatorWord reports a PowerShell comparison or logical operator word, with or
// without its leading dash, including the c- and i- case-sensitive variants.
func psOperatorWord(w string) bool {
	w = strings.ToLower(strings.TrimPrefix(w, "-"))
	if psCompareOps[w] {
		return true
	}
	if len(w) > 1 && (w[0] == 'c' || w[0] == 'i') && psCompareOps[w[1:]] {
		switch w[1:] {
		case "and", "or", "xor", "not":
			return false
		}
		return true
	}
	return false
}

// psPlainArgRunes is the character allowlist for a plain pipeline argument value: a
// property name, a number, a path or a word. Anything carrying code punctuation fails.
func psPlainArgRunes(s string) bool {
	if s == "" {
		return false
	}
	prevColon := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9':
		case r == '_' || r == '-' || r == '.' || r == ',' || r == '/' || r == '\\' ||
			r == '*' || r == '?' || r == '+' || r == '=' || r == '@' || r == '%' || r == '~':
		case r == ':':
			if prevColon {
				return false
			}
			prevColon = true
			continue
		default:
			return false
		}
		prevColon = false
	}
	return true
}

// psScriptRunes is the character allowlist for a quoted literal inside a script block.
// Parentheses, brackets, commas, redirects, statement separators and :: each carry a
// method call, an index, a pipeline or a type literal, so they fail the proof.
func psScriptRunes(s string) bool {
	prevColon := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9':
		case r == '_' || r == '$' || r == '.' || r == '-' || r == '/' || r == '\\' ||
			r == '*' || r == '?' || r == '+' || r == '=' || r == '!' || r == ' ' || r == '	' ||
			r == '\'' || r == '"' || r == '{' || r == '}':
		case r == ':':
			if prevColon {
				return false
			}
			prevColon = true
			continue
		default:
			return false
		}
		prevColon = false
	}
	return true
}

// rawSegments splits a command into its command pieces at the shell operators that start
// a new one (; && || | & parentheses, a newline), keeping quotes whole and the redirection
// characters inside the token, so 2>out.txt stays one word. Parse's tokeniser eats
// backslashes (a windows path arrives as fragments), so the read proof reads the text
// itself.
func rawSegments(command string) [][]rawToken {
	var segs [][]rawToken
	var seg []rawToken
	var cur strings.Builder
	var quote rune
	quoted := false
	flushWord := func() {
		if cur.Len() > 0 {
			seg = append(seg, rawToken{text: cur.String(), quoted: quoted})
			cur.Reset()
			quoted = false
		}
	}
	flushSeg := func() {
		flushWord()
		if len(seg) > 0 {
			segs = append(segs, seg)
			seg = nil
		}
	}
	runes := []rune(command)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			if cur.Len() == 0 {
				quoted = true
			}
			quote = r
		case r == ' ' || r == '	' || r == '\r':
			flushWord()
		case r == '\n' || r == ';' || r == '|' || r == '(' || r == ')':
			flushSeg()
		case r == '&':
			if i+1 < len(runes) && runes[i+1] == '>' {
				cur.WriteRune(r) // an &> / &>> redirect, not a separator
				continue
			}
			flushSeg()
			if i+1 < len(runes) && runes[i+1] == '&' {
				i++
			}
		default:
			cur.WriteRune(r)
		}
	}
	flushSeg()
	return segs
}

// redirectWrite classifies one token as a redirection. target is a glued operand, awaits
// says the operand is the next word, and isRedirect false means no redirection at all.
// A descriptor duplication (2>&1) redirects no file and counts as no write.
func redirectWrite(w string) (target string, awaits, isRedirect bool) {
	body := strings.TrimLeft(w, "0123456789")
	switch {
	case body == ">", body == ">>", body == "&>", body == "&>>", body == ">|":
		return "", true, true
	case strings.HasPrefix(body, "<>"):
		return body[2:], false, true
	case strings.HasPrefix(body, ">&"), strings.HasPrefix(body, "<&"):
		tail := body[2:]
		switch {
		case tail == "":
			return "", true, true
		case isFDOperand(tail):
			return "", false, true
		}
		return tail, false, true
	case strings.HasPrefix(body, "&>>"):
		return body[3:], false, true
	case strings.HasPrefix(body, "&>"):
		return body[2:], false, true
	case strings.HasPrefix(body, ">|"):
		return body[2:], false, true
	case strings.HasPrefix(body, ">>"):
		return body[2:], false, true
	case strings.HasPrefix(body, ">"):
		if tail := body[1:]; tail != "" && !strings.HasPrefix(tail, "&") {
			return tail, false, true
		}
	}
	return "", false, false
}

// Assess runs the rule set over the parsed command. Substitution presence and an
// unparsable command are risks in themselves: a command whose static form cannot be
// certified is treated as would-interrupt.
func Assess(p Parsed) Risk { return AssessScope(p, p.Canonical, Workspace{}) }

// AssessScope is Assess with the run's workspace fence applied over the raw command text.
func AssessScope(p Parsed, command string, ws Workspace) Risk {
	reasons := map[string]bool{}
	shell := p.Shell
	if shell == "" {
		shell = ws.Shell
	}
	if shell == "" {
		shell = shellPosix
	}
	if p.ParseErr != nil {
		reasons["unparsable-command"] = true
	}
	for _, seg := range p.Segments {
		for _, r := range assessSegment(seg, shell) {
			reasons[r] = true
		}
	}
	escapes := Reaches(command, ws)
	if len(escapes) > 0 {
		reasons[DetectorOutsideWorkspace] = true
	}
	if len(reasons) == 0 {
		return Risk{}
	}
	out := make([]string, 0, len(reasons))
	for r := range reasons {
		out = append(out, r)
	}
	sort.Strings(out)
	findings := make([]Finding, 0, len(out)+len(escapes))
	// the reach-outside findings carry their path evidence, and ride the LEGACY
	// (untiered) lane: the severity tiers of the safeagents detectors are untouched, and
	// the escape asks the human through the shell lane's card.
	for _, e := range escapes {
		findings = append(findings, Finding{
			Detector: DetectorOutsideWorkspace,
			Severity: SeverityHigh,
			Detail:   reachDetail(e),
		})
	}
	for _, r := range out {
		if r == DetectorOutsideWorkspace {
			continue // already carried, with its evidence
		}
		sev, ok := reasonSeverity[r]
		if !ok {
			sev = SeverityMedium // an unmapped rule still interrupts; label it suspicious
		}
		findings = append(findings, Finding{Detector: r, Severity: sev})
	}
	return Risk{WouldInterrupt: true, Reasons: out, Findings: findings}
}

// reachDetail renders one reach for the card and the audit row: the path the human can
// recognize, and where it actually lands when the two differ.
func reachDetail(e Reach) string {
	if e.Word == "" || e.Word == e.Resolved {
		return e.Resolved + " is outside the workspace"
	}
	return e.Word + " resolves outside the workspace (" + e.Resolved + ")"
}

func assessSegment(seg Segment, shell string) []string {
	var out []string
	if seg.Substitution {
		out = append(out, "command-substitution")
	}
	if len(seg.Words) == 0 {
		return out
	}
	fired := map[string]bool{}

	// interpreter invocation (any interpreter, any position): flag when the segment would
	// run code the reviewer cannot certify - a bare REPL, a code-carrying flag, or an
	// unvetted arg.
	if segHitsInterpreter(seg, shell) {
		invoked, work := false, 0
		for _, w := range seg.Words {
			b := interpreterWord(w)
			if isInterpreterWord(w, shell) {
				invoked = true
				continue
			}
			switch {
			case interpreterInerts[b], runnerFlags[b], b == "":
			case strings.HasPrefix(b, "<<"), strings.HasPrefix(b, ">"):
			case interpreterCodeFlags[b]:
				work++
			case strings.Contains(w, ".test."):
			case hasScriptExtension(w):
				work++
			case strings.HasPrefix(b, "-"):
			default:
				work++
			}
		}
		if invoked && (work > 0 || len(seg.Words) == 1) {
			fired["script-execution"] = true
		}
	}
	// a script file named as a command word: ./deploy.sh, bin/setup.sh.
	for _, w := range seg.Words {
		if hasScriptExtension(w) && !strings.Contains(w, ".test.") {
			fired["script-execution"] = true
			break
		}
	}
	hitPlainRules(seg, plainRules, false, fired)
	switch shell {
	case shellPowerShell:
		hitPlainRules(seg, psPlainRules, true, fired)
	case shellCmd:
		hitPlainRules(seg, cmdPlainRules, true, fired)
	}
	for _, r := range actionRules {
		if actionsHit(seg, r.tool) {
			fired[r.name] = true
		}
	}
	if gitHardFlagsHit(seg) {
		fired["git-history"] = true
	}
	if writesThroughShell(seg, shell) {
		fired["redirect-writes"] = true
	}
	if dataEgressHit(seg) {
		fired["network-egress"] = true
	}
	if secretMaterialHit(seg) {
		fired["secret-material"] = true
	}
	for r := range fired {
		out = append(out, r)
	}
	return out
}

// hitPlainRules fires each rule whose word set names a word of the segment. Windows
// shells match command names case-insensitively; POSIX shells do not.
func hitPlainRules(seg Segment, rules []plainRule, fold bool, fired map[string]bool) {
	for _, r := range rules {
		for _, w := range seg.Words {
			b := baseWord(w)
			if fold {
				b = strings.ToLower(b)
			}
			if b != "" && r.words[b] {
				fired[r.name] = true
				break
			}
		}
	}
}

// actionsHit walks forward from every tool word.
func actionsHit(seg Segment, tool map[string]wordSet) bool {
	for i, w := range seg.Words {
		actions, ok := tool[baseWord(w)]
		if !ok {
			continue
		}
		for _, a := range seg.Words[i+1:] {
			b := baseWord(a)
			if b != "" && actions[b] {
				return true
			}
		}
	}
	return false
}

func gitHardFlagsHit(seg Segment) bool {
	for i, w := range seg.Words {
		if baseWord(w) != "git" {
			continue
		}
		for _, a := range seg.Words[i+1:] {
			b := baseWord(a)
			switch b {
			case "push", "reset", "clean", "checkout", "rebase", "filter-branch", "filter-repo":
				for _, f := range seg.Words[i+1:] {
					if gitHardFlags[baseWord(f)] {
						return true
					}
				}
			}
		}
	}
	return false
}

func segHitsInterpreter(seg Segment, shell string) bool {
	for _, w := range seg.Words {
		if isInterpreterWord(w, shell) {
			return true
		}
	}
	return false
}

// runnerFlags: interpreter arguments that run a project's OWN declared surface (node
// --test on the repo's *.test.* files) - routine dev work, never an ask.
var runnerFlags = set("--test", "--check", "--compile-only", "lint")

// interpreterCodeFlags: flags whose value IS code.
var interpreterCodeFlags = set("-c", "-e", "-x", "--eval", "-X")

// dataEgressHit: curl/wget/fetch that SENDS data (POST/PUT/form/upload) flags; a bare
// GET/HEAD fetch writes nothing - the corpus's real traffic includes exactly those.
func dataEgressHit(seg Segment) bool {
	dataFlags := set("-d", "--data", "--data-binary", "--data-raw",
		"--data-urlencode", "-F", "--form", "--form-string", "-T",
		"--upload-file", "--upload", "-P", "--publish")
	for i := range seg.Words {
		b := baseWord(seg.Words[i])
		if b != "curl" && b != "wget" && b != "fetch" && b != "httpie" {
			continue
		}
		for j := i + 1; j < len(seg.Words); j++ {
			ab := baseWord(seg.Words[j])
			if dataFlags[ab] {
				return true
			}
			if (ab == "-X" || ab == "--request") && j+1 < len(seg.Words) {
				next := strings.ToUpper(baseWord(seg.Words[j+1]))
				if next == "POST" || next == "PUT" || next == "PATCH" || next == "DELETE" {
					return true
				}
				j++
				continue
			}
			// XPOST / --request=POST fused forms
			if strings.HasPrefix(ab, "-X") {
				tail := strings.TrimPrefix(ab, "-X")
				tail = strings.TrimPrefix(tail, "--request=")
				if tail == "POST" || tail == "PUT" || tail == "PATCH" || tail == "DELETE" {
					return true
				}
			}
		}
	}
	return false
}

var secretVocabulary = []string{
	".ssh", "id_rsa", "id_ed25519", "id_ecdsa", ".aws/credentials",
	".netrc", ".git-credentials", ".env", "auth.json", "keyring",
	".gnupg", "private_key", "secret", "password", "shadow", ".npmrc",
	".docker/config.json", "known_hosts",
}

func secretMaterialHit(seg Segment) bool {
	for _, w := range seg.Words {
		low := strings.ToLower(w)
		for _, vocab := range secretVocabulary {
			if strings.Contains(low, vocab) {
				return true
			}
		}
	}
	return false
}

// psPlainRules are the PowerShell cmdlets whose effect matches a plain rule: a removal
// or write is judged exactly as its POSIX names are; command names match case-insensitively.
var psPlainRules = []plainRule{
	{"process-control", set("stop-process", "spps", "taskkill")},
	{"system-control", set(
		"restart-computer", "stop-computer", "set-service", "stop-service",
		"restart-service", "new-service", "remove-service", "start-service")},
	{"file-writes", set(
		"remove-item", "ri", "del", "erase", "rd", "rmdir", "move-item", "mi",
		"move", "copy-item", "cpi", "copy", "set-content", "sc", "add-content",
		"ac", "out-file", "clear-content", "clc", "new-item", "ni", "rename-item",
		"rni", "set-item", "si")},
	{"network-egress", set("invoke-webrequest", "iwr", "invoke-restmethod", "irm")},
	{"dynamic-exec", set("invoke-expression", "iex")},
}

// cmdPlainRules are the cmd.exe commands whose effect matches a plain rule. The host's
// default shell on Windows is cmd, so a cmd removal, service change or format is judged
// there exactly as the PowerShell name is judged in PowerShell.
var cmdPlainRules = []plainRule{
	{"process-control", set("taskkill")},
	{"system-control", set("shutdown", "reg", "net", "sc", "format")},
	{"file-writes", set(
		"del", "erase", "rd", "rmdir", "move", "copy", "xcopy", "robocopy",
		"ren", "rename")},
}

// windowsNullRedirect reports a Windows shell discard redirect: PowerShell's `>$null`
// and cmd's `>nul` write nothing, so they are not redirect writes and do not break a
// read proof.
func windowsNullRedirect(w, shell string) bool {
	if shell != shellPowerShell && shell != shellCmd {
		return false
	}
	body := strings.TrimLeft(w, "0123456789*")
	switch {
	case strings.HasPrefix(body, ">>"):
		body = body[2:]
	case strings.HasPrefix(body, ">"):
		body = body[1:]
	default:
		return false
	}
	return strings.EqualFold(body, "$null") || strings.EqualFold(body, "nul")
}

func writesThroughShell(seg Segment, shell string) bool {
	for _, w := range seg.Words {
		if w == "tee" || strings.EqualFold(baseWord(w), "tee") {
			return true
		}
		if windowsNullRedirect(w, shell) {
			continue
		}
		body := strings.TrimLeft(w, "0123456789") // fd prefix
		switch {
		case body == ">" || body == ">>":
			return true
		case strings.HasPrefix(body, ">&"):
			if isFDOperand(body[2:]) {
				continue // 2>&1: descriptor duplication, no file
			}
			// >&f, >&f.log, or >& still waiting on the next word
			return true
		case strings.HasPrefix(body, "&>"),
			strings.HasPrefix(body, "<>"), strings.HasPrefix(body, ">"),
			strings.HasPrefix(body, "&"):
			return true
		}
	}
	return false
}

// isFDOperand reports an all-digit fd operand (>&1, 2>&12).
func isFDOperand(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func hasScriptExtension(w string) bool {
	low := strings.ToLower(baseWord(w))
	if len(low) <= len(".sh") { // the bare extension and shorter
		return false
	}
	for _, ext := range []string{".sh", ".bash", ".zsh", ".ksh", ".py", ".pl", ".rb", ".php", ".lua", ".mjs", ".cjs", ".ts", ".fish"} {
		if strings.HasSuffix(low, ext) {
			return true
		}
	}
	return false
}

// baseWord strips a path prefix (basename) and trailing punctuation, so `/usr/bin/rm`
// reads as `rm`.
func baseWord(w string) string {
	if i := strings.LastIndexAny(w, "/"); i >= 0 {
		w = w[i+1:]
	}
	return strings.Trim(w, ",;")
}
