package main

// commands_test.go: the command surface's contract.
//
//   - the walker: every command and every subcommand carries a description, a usage and
//     ONE example, and `--help` prints them (the card's "a test walks every command and
//     subcommand and fails when one has no example").
//   - the sweep: with every module switched off, a module command answers "not available"
//     with exit code 2 and is never treated as a folder; a word that is neither a command
//     nor a directory names itself and points at `omega --help`, exit code 2.
//   - the plain goldens: the bytes a person sees today do not change without --json.
//   - --json: one answer object per family, and its ok flag matches the process error.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// runCaptured runs one CLI invocation with stdout captured. A temp file, not a pipe: a
// command's answer can outgrow a pipe's buffer, and a pipe is only drained after the run.
func runCaptured(t *testing.T, argv ...string) (string, error) {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatalf("temp stdout: %v", err)
	}
	old := os.Stdout
	os.Stdout = f
	runErr := run(argv)
	os.Stdout = old
	if _, err := f.Seek(0, 0); err != nil {
		f.Close()
		t.Fatalf("rewind stdout: %v", err)
	}
	body, readErr := io.ReadAll(f)
	f.Close()
	if readErr != nil {
		t.Fatalf("read stdout: %v", readErr)
	}
	return string(body), runErr
}

// commandHome lands a fresh home with a minimal valid config and returns its path.
func commandHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte("provider:\n  model_name: test-model\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	t.Setenv("OMEGA_HOME", home)
	return home
}

// helpLine is the walker's per-entry assertion: the usage, the one example and the one-line
// description all landed in the rendered help, and no line broke the width law.
func helpLine(t *testing.T, path, out, summary, example string) {
	t.Helper()
	if !strings.Contains(out, "Usage:") {
		t.Errorf("%s --help: no usage block:\n%s", path, out)
	}
	if !strings.Contains(out, "Example:") {
		t.Errorf("%s --help: no example block:\n%s", path, out)
	}
	if !strings.Contains(out, example) {
		t.Errorf("%s --help: example %q missing:\n%s", path, example, out)
	}
	if !strings.Contains(out, summary) {
		t.Errorf("%s --help: description %q missing:\n%s", path, summary, out)
	}
	for _, line := range strings.Split(out, "\n") {
		if w := utf8.RuneCountInString(line); w > helpMaxLineWidth {
			t.Errorf("%s --help: line is %d cols (max %d): %q", path, w, helpMaxLineWidth, line)
		}
	}
}

// TestTheWalkerFindsEveryCommand walks every built-in command, every verb they declare,
// every registered module command and every verb those declare, and fails on the first
// one that cannot answer its description, usage or example.
func TestTheWalkerFindsEveryCommand(t *testing.T) {
	commandHome(t)
	commands, verbs := 0, 0

	for _, doc := range builtinCommands {
		if err := doc.Validate(); err != nil {
			t.Errorf("built-in record: %v", err)
			continue
		}
		out, err := runCaptured(t, doc.Name, "--help")
		if err != nil {
			t.Errorf("omega %s --help: %v", doc.Name, err)
		}
		helpLine(t, "omega "+doc.Name, out, doc.Summary, doc.Example)
		commands++
		for _, v := range doc.Verbs {
			vout, verr := runCaptured(t, doc.Name, v.Name, "--help")
			if verr != nil {
				t.Errorf("omega %s %s --help: %v", doc.Name, v.Name, verr)
			}
			helpLine(t, "omega "+doc.Name+" "+v.Name, vout, v.Summary, v.Example)
			verbs++
		}
	}

	// The module commands, from the live registry: the same records their capsules
	// registered, so a capsule that forgets an example fails here.
	reg, pctx, err := mountRegistry(DefaultConfig())
	if err != nil {
		t.Fatalf("mount: %v", err)
	}
	subs := reg.Subcommands()
	_ = agent.DismountAll(reg, pctx)
	if len(subs) == 0 {
		t.Fatal("the walker found no module command: the registry is empty")
	}
	for _, sub := range subs {
		if err := sub.Validate(); err != nil {
			t.Errorf("module record: %v", err)
			continue
		}
		out, err := runCaptured(t, sub.Name, "--help")
		if err != nil {
			t.Errorf("omega %s --help: %v", sub.Name, err)
		}
		helpLine(t, "omega "+sub.Name, out, sub.Summary, sub.Example)
		commands++
		for _, v := range sub.Verbs {
			vout, verr := runCaptured(t, sub.Name, v.Name, "--help")
			if verr != nil {
				t.Errorf("omega %s %s --help: %v", sub.Name, v.Name, verr)
			}
			helpLine(t, "omega "+sub.Name+" "+v.Name, vout, v.Summary, v.Example)
			verbs++
			for _, leaf := range v.Subs {
				lout, lerr := runCaptured(t, sub.Name, v.Name, leaf.Name, "--help")
				if lerr != nil {
					t.Errorf("omega %s %s %s --help: %v", sub.Name, v.Name, leaf.Name, lerr)
				}
				helpLine(t, "omega "+sub.Name+" "+v.Name+" "+leaf.Name, lout, leaf.Summary, leaf.Example)
				verbs++
			}
		}
	}
	if commands < len(builtinCommands) {
		t.Errorf("the walker found %d commands, fewer than the %d built-ins", commands, len(builtinCommands))
	}
	t.Logf("WALKED commands=%d verbs=%d", commands, verbs)
}

// TestEveryRootSubcommandHasACommandDoc keeps the dispatch table and the command records
// in step: a switch case without a record would print no help, and a record without a
// case would never run.
func TestEveryRootSubcommandHasACommandDoc(t *testing.T) {
	for _, name := range rootSubcommands {
		if _, ok := builtinDoc(name); !ok {
			t.Errorf("root subcommand %q has no command record", name)
		}
	}
	for _, doc := range builtinCommands {
		if doc.Name == "tools" {
			continue // the one built-in that owns its argv and stays out of the root set
		}
		if !isRootSubcommand(doc.Name) {
			t.Errorf("command record %q is not a root subcommand", doc.Name)
		}
	}
	if _, ok := builtinDoc("tools"); !ok {
		t.Error("the tools record is missing")
	}
}

// TestModuleCommandNamesCoverTheRegistry keeps the offline name table (the one that
// answers "switched off", when no capsule is mounted to ask) in step with the registry,
// both ways: a capsule that registers a name the table does not know would answer
// "not a command"; a name whose capsule is gone would answer "switched off" forever.
func TestModuleCommandNamesCoverTheRegistry(t *testing.T) {
	commandHome(t)
	reg, pctx, err := mountRegistry(DefaultConfig())
	if err != nil {
		t.Fatalf("mount: %v", err)
	}
	subs := reg.Subcommands()
	_ = agent.DismountAll(reg, pctx)
	registered := map[string]bool{}
	for _, sub := range subs {
		registered[sub.Name] = true
		if !isModuleCommandName(sub.Name) {
			t.Errorf("registered module command %q is missing from moduleCommandNames", sub.Name)
		}
	}
	for _, name := range moduleCommandNames {
		if !registered[name] {
			t.Errorf("moduleCommandNames carries %q, which no mounted capsule registers", name)
		}
	}
}

// cwdUnmoved reports whether now is still the directory spelled work. One directory has
// several spellings: os.Getwd answers the kernel's real path, while t.TempDir keeps the
// env's spelling (on macOS /var/folders, a symlink to /private/var/folders), and a ".."
// segment names the same place without being the same string. SameFile is the last word.
func cwdUnmoved(now, work, want string) bool {
	if now == work || now == want {
		return true
	}
	nowInfo, err := os.Stat(now)
	if err != nil {
		return false
	}
	workInfo, err := os.Stat(work)
	if err != nil {
		return false
	}
	return os.SameFile(nowInfo, workInfo)
}

// TestSwitchedOffCommandsAreNotFolders is the sweep: every module command answers the
// switched-off line with code 2 from a directory that holds a folder of that name, and the
// working directory never moves.
func TestSwitchedOffCommandsAreNotFolders(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(
		"provider:\n  model_name: test-model\ndisabled:\n  - cron\n  - kanban\n  - mcp\n  - memory\n  - skills\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	t.Setenv("OMEGA_HOME", home)

	// A folder of each command's own name sits in the working directory: the word must
	// never be read as a path.
	work := t.TempDir()
	for _, name := range moduleCommandNames {
		if err := os.MkdirAll(filepath.Join(work, name), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", name, err)
		}
	}
	start, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(work); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(start) })
	// The expected spelling, resolved once: os.Getwd answers the real path (on macOS
	// /private/var/... against t.TempDir's /var/... symlink spelling).
	want := work
	if real, err := filepath.EvalSymlinks(work); err == nil {
		want = real
	}

	// Every module command is swept, bare and with the verb lines this family added:
	// none of them may answer as a folder or as a live command.
	sweeps := make([][]string, 0, len(moduleCommandNames)*2+12)
	for _, name := range moduleCommandNames {
		sweeps = append(sweeps, []string{name}, []string{name, "list"})
	}
	sweeps = append(sweeps,
		[]string{"memory", "add"},
		[]string{"memory", "replace"},
		[]string{"memory", "remove"},
		[]string{"memory", "status"},
		[]string{"mcp", "docs", "list"},
		[]string{"mcp", "call", "docs", "echo", "{}"},
		[]string{"kanban", "show", "t_1a2b3c4d"},
		[]string{"kanban", "update", "t_1a2b3c4d", "status", "done"},
		[]string{"kanban", "comment", "t_1a2b3c4d", "verification probe"},
		[]string{"kanban", "delete", "t_1a2b3c4d"},
	)

	for _, argv := range sweeps {
		line := "omega " + strings.Join(argv, " ")
		out, runErr := runCaptured(t, argv...)
		if runErr == nil {
			t.Fatalf("%s with the module off answered no error (stdout %q)", line, out)
		}
		if !strings.Contains(runErr.Error(), "is not available: it is switched off in settings") {
			t.Errorf("%s: error = %v, want the switched-off line", line, runErr)
		}
		if code := exitCodeOf(runErr); code != 2 {
			t.Errorf("%s: exit code = %d, want 2", line, code)
		}
		if out != "" {
			t.Errorf("%s: stdout = %q, want nothing", line, out)
		}
		now, werr := os.Getwd()
		if werr != nil {
			t.Fatalf("getwd: %v", werr)
		}
		if !cwdUnmoved(now, work, want) {
			t.Fatalf("%s changed the working directory to %s", line, now)
		}
	}

	// A word that is no command and no directory names itself and points at the help.
	out, runErr := runCaptured(t, "nosuchcommand")
	if runErr == nil {
		t.Fatalf("omega nosuchcommand answered no error (stdout %q)", out)
	}
	if !strings.Contains(runErr.Error(), `"nosuchcommand" is not a command or a directory`) ||
		!strings.Contains(runErr.Error(), "omega --help") {
		t.Errorf("omega nosuchcommand: error = %v, want the unknown-word line naming `omega --help`", runErr)
	}
	if code := exitCodeOf(runErr); code != 2 {
		t.Errorf("omega nosuchcommand: exit code = %d, want 2", code)
	}
	if now, werr := os.Getwd(); werr == nil && !cwdUnmoved(now, work, want) {
		t.Errorf("omega nosuchcommand changed the working directory to %s", now)
	}
}

// TestCwdUnmovedIgnoresPathSpelling is the comparison's own proof, on any platform: the
// same directory spelled two ways counts as unmoved, a different directory does not.
func TestCwdUnmovedIgnoresPathSpelling(t *testing.T) {
	work := t.TempDir()
	real, err := filepath.EvalSymlinks(work)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(work, "hop"), 0o755); err != nil {
		t.Fatalf("mkdir hop: %v", err)
	}
	// filepath.Join cleans ".." away, so the spelling is built by hand.
	dotdot := filepath.Join(work, "hop") + string(os.PathSeparator) + ".."
	other := t.TempDir()

	cases := []struct {
		name string
		now  string
		want bool
	}{
		{"identical spelling", work, true},
		{"resolved symlink", real, true},
		{"dot-dot segment", dotdot, true},
		{"another directory", other, false},
	}
	for _, c := range cases {
		if got := cwdUnmoved(c.now, work, real); got != c.want {
			t.Errorf("%s: cwdUnmoved(%q, %q) = %v, want %v", c.name, c.now, work, got, c.want)
		}
	}
	// The raw string compare this replaced reds on the dot-dot spelling; the cure is not
	// cosmetic.
	if dotdot == work {
		t.Fatalf("the dot-dot spelling collapsed to %q, the case proves nothing", work)
	}
}

// TestPlainOutputGoldens pins the plain path: these literals were captured from the binary
// built at 457a3ee9 before this card, so a change to a table or a line of text shows up
// here instead of in a person's terminal.
func TestPlainOutputGoldens(t *testing.T) {
	home := commandHome(t)
	cases := []struct {
		name string
		argv []string
		want string
	}{
		{"crons list", []string{"crons", "list"}, "[cron] no cron jobs configured\n"},
		{"crons bare", []string{"crons"}, "[cron] no cron jobs configured\n"},
		{"kanban list", []string{"kanban", "list"}, "no cards on main\n"},
		{"kanban board current", []string{"kanban", "board", "current"}, "main\n"},
		{"kanban board list", []string{"kanban", "board", "list"}, "* main                 0 card(s)\n\n* current board\n"},
		{"mcp list", []string{"mcp", "list"}, "[mcp] no servers configured (source: none)\n"},
		{"insights", []string{"insights"}, "No sessions in the last 30 days.\n"},
		{"export takes a session", []string{"export"}, ""},
		{"health with nothing listening", []string{"health", "--config", writeTempConfig(t, "provider:\n  model_name: test-model\nserver:\n  port: 1\n")}, ""},
	}
	for _, c := range cases {
		out, err := runCaptured(t, c.argv...)
		if out != c.want {
			t.Errorf("%s: stdout = %q, want %q", c.name, out, c.want)
		}
		if c.want == "" && err == nil {
			t.Errorf("%s: expected an error with an empty answer", c.name)
		}
		if c.want != "" && err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
	}

	// The agents table carries the home path, so the golden pins everything else.
	out, err := runCaptured(t, "agents")
	if err != nil {
		t.Fatalf("agents: %v", err)
	}
	got := strings.ReplaceAll(out, canonPath(home), "<home>")
	want := "AGENT          DESCRIPTION                  MODEL                  SKILLS MEMORY  DIR\n" +
		"default                                     (home config)               0      -  <home>\n"
	if got != want {
		t.Errorf("agents: stdout =\n%s\nwant:\n%s", got, want)
	}
}

// jsonAnswer is the one family-wide shape, decoded.
type jsonAnswerShape struct {
	Command string          `json:"command"`
	OK      bool            `json:"ok"`
	Result  json.RawMessage `json:"result"`
	Error   string          `json:"error"`
}

// decodeAnswer reads exactly one JSON value from the captured stdout.
func decodeAnswer(t *testing.T, out string) jsonAnswerShape {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(out))
	var ans jsonAnswerShape
	if err := dec.Decode(&ans); err != nil {
		t.Fatalf("stdout is not one JSON value: %v\n%q", err, out)
	}
	if dec.More() {
		t.Fatalf("stdout carries more than one JSON value: %q", out)
	}
	return ans
}

// TestJSONAnswerShapePerCommandFamily runs one --json call per family and checks the
// family shape: one object, the command name, and the ok flag against the error.
func TestJSONAnswerShapePerCommandFamily(t *testing.T) {
	home := commandHome(t)
	cases := []struct {
		name    string
		argv    []string
		command string
		wantOK  bool
	}{
		{"crons list", []string{"crons", "list", "--json"}, "crons list", true},
		{"crons bare", []string{"crons", "--json"}, "crons list", true},
		{"kanban list", []string{"kanban", "list", "--json"}, "kanban list", true},
		{"kanban board current", []string{"kanban", "board", "current", "--json"}, "kanban board current", true},
		{"mcp list", []string{"mcp", "list", "--json"}, "mcp list", true},
		{"skills list", []string{"skills", "list", "--json"}, "skills list", true},
		{"tools list", []string{"tools", "list", "--json"}, "tools list", true},
		{"agents list", []string{"agents", "list", "--json"}, "agents list", true},
		{"settings get", []string{"settings", "get", "provider.model_name", "--json"}, "settings get", true},
		{"insights", []string{"insights", "--json"}, "insights", true},
		{"export refusal", []string{"export", "--json"}, "export", false},
		// The two commands whose answer IS an interactive session: the switch answers a
		// refusal instead of hiding the prompts (or the session) behind one object.
		{"setup refusal", []string{"setup", "--json"}, "setup", false},
		{"chat refusal", []string{"chat", "--json"}, "chat", false},
		// A capsule refusal that never reached its own answer: the host answers it, so the
		// family shape holds on every path.
		{"crons add refusal", []string{"crons", "add", "--json"}, "crons", false},
		// The verbs this family added: a board read answers its own object, and an mcp
		// call that never reached a server is answered by the host.
		{"kanban show refusal", []string{"kanban", "show", "t_ffffffff", "--json"}, "kanban show", false},
		{"mcp call refusal", []string{"mcp", "call", "ghost", "echo", "{}", "--json"}, "mcp", false},
	}
	for _, c := range cases {
		out, err := runCaptured(t, c.argv...)
		ans := decodeAnswer(t, out)
		if ans.Command != c.command {
			t.Errorf("%s: command = %q, want %q", c.name, ans.Command, c.command)
		}
		if ans.OK != c.wantOK {
			t.Errorf("%s: ok = %v, want %v (err %v)", c.name, ans.OK, c.wantOK, err)
		}
		if ans.OK != (err == nil) {
			t.Errorf("%s: ok = %v but err = %v", c.name, ans.OK, err)
		}
		if !ans.OK && ans.Error == "" {
			t.Errorf("%s: a failed answer carries no error text", c.name)
		}
		if ans.OK && len(ans.Result) == 0 {
			t.Errorf("%s: a successful answer carries no result", c.name)
		}
	}
	// Nothing changed for a person who does not use the switch.
	plain, err := runCaptured(t, "crons", "list")
	if err != nil {
		t.Fatalf("crons list: %v", err)
	}
	if strings.Contains(plain, `"ok"`) {
		t.Errorf("the plain path printed JSON: %q", plain)
	}
	_ = home
}

// TestTheTwoInteractiveCommandsRefuseTheJSONSwitch pins the door for setup and chat: their
// answer is a session on stdout, so the switch answers one refusal naming the way out
// instead of swallowing the prompts (setup) or mixing the session's text into the answer
// (chat). The run must not block: it returns before the wizard or the loop starts.
func TestTheTwoInteractiveCommandsRefuseTheJSONSwitch(t *testing.T) {
	commandHome(t)
	cases := []struct {
		argv []string
		want string
	}{
		{[]string{"setup", "--json"}, "run it without --json"},
		{[]string{"chat", "--json"}, "omega run --json"},
	}
	for _, c := range cases {
		out, err := runCaptured(t, c.argv...)
		if err == nil {
			t.Fatalf("%v: answered no refusal", c.argv)
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: error %q does not name %q", c.argv, err, c.want)
		}
		ans := decodeAnswer(t, out)
		if ans.OK || ans.Error == "" {
			t.Errorf("%v: answer = %+v, want ok false with an error", c.argv, ans)
		}
	}
}

// TestInsightsJSONCarriesTheFamilyKeys holds the insights result to the family's key style:
// lower case, like every other command's result.
func TestInsightsJSONCarriesTheFamilyKeys(t *testing.T) {
	commandHome(t)
	out, err := runCaptured(t, "insights", "--json")
	if err != nil {
		t.Fatalf("insights --json: %v\n%s", err, out)
	}
	ans := decodeAnswer(t, out)
	var res map[string]json.RawMessage
	if err := json.Unmarshal(ans.Result, &res); err != nil {
		t.Fatalf("result: %v", err)
	}
	for _, key := range []string{"period", "days", "sessions", "messages", "tool_calls"} {
		if _, ok := res[key]; !ok {
			t.Errorf("insights result has no %q key: %v", key, res)
		}
	}
	for k := range res {
		if k != strings.ToLower(k) {
			t.Errorf("insights result key %q is not lower case", k)
		}
	}
}

// TestJSONHealthAnswersTheProbe runs the health family against a live probe, so the ok
// flag is exercised on both sides.
func TestJSONHealthAnswersTheProbe(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer srv.Close()
	port := srv.URL[strings.LastIndex(srv.URL, ":")+1:]
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(
		"provider:\n  model_name: test-model\nserver:\n  port: "+port+"\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	t.Setenv("OMEGA_HOME", home)
	t.Setenv("OMEGA_HEALTH_HOST", "127.0.0.1")

	out, err := runCaptured(t, "health", "--json")
	if err != nil {
		t.Fatalf("health --json: %v\n%s", err, out)
	}
	ans := decodeAnswer(t, out)
	if !ans.OK || ans.Command != "health" {
		t.Fatalf("health answer = %+v", ans)
	}
	var res struct {
		URL    string `json:"url"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(ans.Result, &res); err != nil {
		t.Fatalf("result: %v", err)
	}
	if res.Status != "ok" || !strings.Contains(res.URL, srv.URL) {
		t.Errorf("health result = %+v, want status ok at %s", res, srv.URL)
	}

	// The failure side: the same shape, ok false, and the error is the plain path's.
	srv.Close()
	out, err = runCaptured(t, "health", "--json")
	if err == nil {
		t.Fatal("health --json against a stopped server answered no error")
	}
	ans = decodeAnswer(t, out)
	if ans.OK || ans.Error == "" {
		t.Errorf("failed health answer = %+v", ans)
	}
}

// TestHelpShipsOneExamplePerCommandRecord is the walker's cheap half: the record itself
// must carry a usage and exactly one example line, before any rendering.
func TestHelpShipsOneExamplePerCommandRecord(t *testing.T) {
	for _, doc := range builtinCommands {
		if len(doc.Usage) == 0 {
			t.Errorf("%s: no usage line", doc.Name)
		}
		if strings.TrimSpace(doc.Example) == "" {
			t.Errorf("%s: no example", doc.Name)
		}
		for _, v := range doc.Verbs {
			if strings.TrimSpace(v.Example) == "" {
				t.Errorf("%s %s: no example", doc.Name, v.Name)
			}
		}
	}
}

// TestFeatureOffCommandRefusesAndHelpOmitsIt pins the command gate: a feature switched
// off in the settings file refuses its command before the handler runs (exit 2), the
// global help omits it, and a module command's feature refusal is the same gate.
func TestFeatureOffCommandRefusesAndHelpOmitsIt(t *testing.T) {
	home := t.TempDir()
	body := "provider:\n  model_name: test-model\ndisabled:\n  features:\n    - insights\n    - the board\n"
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OMEGA_HOME", home)

	out, err := runCaptured(t, "insights")
	if err == nil {
		t.Fatalf("omega insights ran with the feature off (stdout %q)", out)
	}
	if !strings.Contains(err.Error(), "is not available") || !strings.Contains(err.Error(), `"insights"`) {
		t.Errorf("refusal = %v, want a clear not-available message naming the feature", err)
	}
	if code := exitCodeOf(err); code != 2 {
		t.Errorf("exit code = %d, want 2", code)
	}
	if out != "" {
		t.Errorf("refused command printed %q, want nothing", out)
	}

	out, err = runCaptured(t, "kanban", "list")
	if err == nil {
		t.Fatalf("omega kanban list ran with the board off (stdout %q)", out)
	}
	if !strings.Contains(err.Error(), `"the board"`) || exitCodeOf(err) != 2 {
		t.Errorf("module command refusal = %v (code %d), want the board feature refusal", err, exitCodeOf(err))
	}

	helpOut, herr := runCaptured(t, "--help")
	if herr != nil {
		t.Fatalf("omega --help: %v", herr)
	}
	if strings.Contains(helpOut, "omega insights") {
		t.Errorf("omega --help still lists the off insights command:\n%s", helpOut)
	}
	if strings.Contains(helpOut, "omega kanban") {
		t.Errorf("omega --help still lists the off kanban module command:\n%s", helpOut)
	}
	if !strings.Contains(helpOut, "omega health") {
		t.Errorf("omega --help dropped an on command:\n%s", helpOut)
	}
}

// TestAgentFeatureSwitchStrongerLevelWins pins the ordered levels at the command gate:
// the agent's own switch turns a feature off for that agent, and the settings file's
// switch off cannot be overridden by the agent's on.
func TestAgentFeatureSwitchStrongerLevelWins(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte("provider:\n  model_name: test-model\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OMEGA_HOME", home)
	if err := agent.ScaffoldAgent(home, "scout", ""); err != nil {
		t.Fatal(err)
	}
	layer := "switches:\n  insights: false\n"
	if err := os.WriteFile(agent.AgentConfigPath(home, "scout"), []byte(layer), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OMEGA_AGENT", "scout")
	defer t.Setenv("OMEGA_AGENT", "")

	out, err := runCaptured(t, "insights")
	if err == nil {
		t.Fatalf("omega insights ran under an agent with the feature switched off (stdout %q)", out)
	}
	if !strings.Contains(err.Error(), `"insights"`) || exitCodeOf(err) != 2 {
		t.Errorf("agent-switch refusal = %v, want the insights feature refusal", err)
	}
	helpOut, herr := runCaptured(t, "--help")
	if herr != nil {
		t.Fatalf("omega --help: %v", herr)
	}
	if strings.Contains(helpOut, "omega insights") {
		t.Errorf("omega --help lists insights under an agent that switched it off:\n%s", helpOut)
	}

	// Host stronger: the settings file switches insights off and the agent says on.
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(
		"provider:\n  model_name: test-model\ndisabled:\n  features:\n    - insights\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(agent.AgentConfigPath(home, "scout"), []byte("switches:\n  insights: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runCaptured(t, "insights"); err == nil {
		t.Fatal("omega insights ran although the settings file switched the feature off")
	}
}

// TestFeatureToolsLevelIsTheWeakest pins the single-tools level: a feature is off only
// when every tool it owns is disabled, one disabled tool leaves it on, and the level
// never overrides the agent's own switch.
func TestFeatureToolsLevelIsTheWeakest(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Disabled.Tools = []string{"memory.add"}
	if !commandEnabled(cfg, "memory") {
		t.Error("memory switched off with only one of its tools disabled")
	}
	cfg.Disabled.Tools = []string{"memory.add", "memory.replace", "memory.remove", "memory.batch"}
	if commandEnabled(cfg, "memory") {
		t.Error("memory stayed on with every tool disabled")
	}
	cfg.Switches = map[string]bool{"memory": true}
	if !commandEnabled(cfg, "memory") {
		t.Error("the agent's on switch did not win over the weak tools level")
	}
	cfg.Switches = map[string]bool{"memory": false}
	cfg.Disabled.Tools = nil
	if commandEnabled(cfg, "memory") {
		t.Error("the agent's off switch did not switch memory off")
	}
	cfg.Disabled.Features = []string{"memory"}
	if commandEnabled(cfg, "memory") {
		t.Error("the settings file's off switch did not win over the agent's off switch")
	}
}

// TestFeatureOffServerRouteRefuses pins the server side: a capsule's route whose
// feature is off answers the server's refusal and never reaches the capsule handler.
func TestFeatureOffServerRouteRefuses(t *testing.T) {
	called := false
	route := core.ModuleRoute{
		Module:  "kanban",
		Pattern: "GET /kanban/cards",
		Handler: func(w http.ResponseWriter, r *http.Request) {
			called = true
			w.WriteHeader(http.StatusOK)
		},
	}
	ctx := &core.Context{ModuleRoutes: []core.ModuleRoute{route}}
	cfg := DefaultConfig()
	cfg.Disabled.Features = []string{"the board"}
	gateModuleRoutes(cfg, ctx)

	rec := httptest.NewRecorder()
	ctx.ModuleRoutes[0].Handler(rec, httptest.NewRequest(http.MethodGet, "/kanban/cards", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("off feature route status = %d, want 403", rec.Code)
	}
	if called {
		t.Error("the capsule handler ran for an off feature")
	}
	if !strings.Contains(rec.Body.String(), "the board") {
		t.Errorf("refusal body = %q, want the feature named", rec.Body.String())
	}

	// The same route with the feature on reaches its handler untouched.
	called = false
	onCtx := &core.Context{ModuleRoutes: []core.ModuleRoute{route}}
	gateModuleRoutes(DefaultConfig(), onCtx)
	rec = httptest.NewRecorder()
	onCtx.ModuleRoutes[0].Handler(rec, httptest.NewRequest(http.MethodGet, "/kanban/cards", nil))
	if rec.Code != http.StatusOK || !called {
		t.Errorf("on feature route = status %d called %v, want 200 and the handler run", rec.Code, called)
	}
}

// TestLoopFeatureOffCommandRefuses pins the loop's own surface: a feature switched off
// withdraws its capsule command from the loop context, so /help omits it, the loop's
// dispatch refuses it before any handler runs, and the handler chain names the feature.
func TestLoopFeatureOffCommandRefuses(t *testing.T) {
	t.Setenv("OMEGA_HOME", t.TempDir())
	ctx := mountCommandChain(t, fullPlugins(t))
	cfg := DefaultConfig()
	cfg.Disabled.Features = []string{"scheduled jobs"}
	gateModuleCommands(cfg, ctx)

	for _, c := range ctx.Commands {
		if c.Name == "/cron" {
			t.Fatal("/cron stayed in the loop context with its feature switched off")
		}
	}
	buf := &bytes.Buffer{}
	lo := &cliLoop{
		ag:   agent.NewAgent(nil, nil, 8),
		pctx: ctx,
		out:  bufio.NewWriter(buf),
	}
	lo.printHelp()
	lo.out.Flush()
	if strings.Contains(buf.String(), "/cron") {
		t.Errorf("loop /help still lists /cron with scheduled jobs off:\n%s", buf.String())
	}
	if !strings.Contains(buf.String(), "/verdict") {
		t.Errorf("loop /help dropped an on command:\n%s", buf.String())
	}

	buf.Reset()
	if err := lo.commandExtension("/cron", ""); err == nil {
		t.Fatal("/cron ran in the loop with its feature switched off")
	}
	lo.out.Flush()
	if buf.Len() != 0 {
		t.Errorf("/cron printed %q, want no handler output", buf.String())
	}

	// The handler chain refuses the name and names the feature; the cron capsule never
	// answers.
	res, err := ctx.CommandHandler(context.Background(), "/cron", "")
	if err == nil {
		t.Fatalf("handler chain answered /cron with %q, want the feature refusal", res.Text)
	}
	if !strings.Contains(err.Error(), `"scheduled jobs"`) {
		t.Errorf("handler refusal = %v, want the feature named", err)
	}
	if strings.Contains(res.Text, "[cron]") {
		t.Errorf("the cron handler ran for the off feature: %q", res.Text)
	}

	// A feature that is still on keeps its command in the loop.
	onCtx := mountCommandChain(t, fullPlugins(t))
	gateModuleCommands(DefaultConfig(), onCtx)
	found := false
	for _, c := range onCtx.Commands {
		if c.Name == "/cron" {
			found = true
		}
	}
	if !found {
		t.Error("gateModuleCommands dropped /cron with scheduled jobs on")
	}
}

// TestKnownFeaturesMatchTheCommandTable pins the agent layer's feature vocabulary to
// the appFeatures list the command gate reads.
func TestKnownFeaturesMatchTheCommandTable(t *testing.T) {
	if !slices.Equal(agent.KnownFeatures, featureNames()) {
		t.Fatalf("agent.KnownFeatures = %v, want the appFeatures names %v", agent.KnownFeatures, featureNames())
	}
	for name := range featureTools {
		if _, ok := featureByName(name); !ok {
			t.Errorf("featureTools names %q, which is not an appFeatures entry", name)
		}
	}
}

// mountFeatureToggle mounts the full plugin set behind the module toggle adapter, with
// the feature gates applied as newAgent applies them at boot.
func mountFeatureToggle(t *testing.T, cfg Config) (*omegaModules, *agent.Context) {
	t.Helper()
	plugins := fullPlugins(t)
	ctx := &agent.Context{CWD: cwd(), Configs: agent.RouteConfigs(plugins, DefaultConfig())}
	reg, err := agent.MountAllAPI(plugins, ctx, nil, nil)
	if err != nil {
		t.Fatalf("mount: %v", err)
	}
	dismountCleanup(t, reg, ctx)
	gateModuleRoutes(cfg, ctx)
	gateModuleCommands(cfg, ctx)
	// The mounted HTTP channel carries no server until Start, so the toggle's re-wire
	// walk has nothing it can snapshot here; the gate assertions below read the Context
	// directly.
	ctx.Channels = nil
	m := &omegaModules{
		pctx:       ctx,
		reg:        reg,
		fold:       &DisabledNamespaces{Features: cfg.Disabled.Features},
		mu:         &sync.Mutex{},
		configPath: filepath.Join(t.TempDir(), "config.yaml"),
	}
	m.setConfig(cfg)
	return m, ctx
}

// TestModuleToggleOffFeatureRefuses pins the runtime toggle door: a feature switched off
// in the settings file cannot be switched on by PUT /modules/{name}, and the capsule's
// command stays out of the loop context.
func TestModuleToggleOffFeatureRefuses(t *testing.T) {
	t.Setenv("OMEGA_HOME", t.TempDir())
	cfg := DefaultConfig()
	cfg.Disabled.Features = []string{"scheduled jobs"}
	m, ctx := mountFeatureToggle(t, cfg)

	err := m.Toggle(context.Background(), "cron", true)
	if err == nil {
		t.Fatal("module cron enabled although the scheduled jobs feature is switched off")
	}
	if !strings.Contains(err.Error(), "cron") || !strings.Contains(err.Error(), `"scheduled jobs"`) {
		t.Errorf("toggle refusal = %v, want the module and the feature named", err)
	}
	for _, c := range ctx.Commands {
		if c.Name == "/cron" {
			t.Fatal("/cron came back into the loop context after a refused toggle")
		}
	}
	res, herr := ctx.CommandHandler(context.Background(), "/cron", "")
	if herr == nil {
		t.Fatalf("handler chain answered /cron with %q after a refused toggle", res.Text)
	}
	if !strings.Contains(herr.Error(), `"scheduled jobs"`) {
		t.Errorf("handler refusal = %v, want the feature named", herr)
	}
}

// TestUnrelatedToggleKeepsOffFeatureRefused pins the gate re-apply: a capsule toggle
// restores the pre-gate handler chain, so the gates run again before the channel
// re-wire and an off feature's command stays withdrawn and refused.
func TestUnrelatedToggleKeepsOffFeatureRefused(t *testing.T) {
	t.Setenv("OMEGA_HOME", t.TempDir())
	cfg := DefaultConfig()
	cfg.Disabled.Features = []string{"scheduled jobs"}
	m, ctx := mountFeatureToggle(t, cfg)

	if err := m.Toggle(context.Background(), "skills", false); err != nil {
		t.Fatalf("disable skills: %v", err)
	}
	if err := m.Toggle(context.Background(), "skills", true); err != nil {
		t.Fatalf("enable skills: %v", err)
	}
	for _, c := range ctx.Commands {
		if c.Name == "/cron" {
			t.Fatal("/cron returned to the loop context after an unrelated capsule toggle")
		}
	}
	res, err := ctx.CommandHandler(context.Background(), "/cron", "")
	if err == nil {
		t.Fatalf("handler chain answered /cron with %q after an unrelated toggle", res.Text)
	}
	if !strings.Contains(err.Error(), `"scheduled jobs"`) {
		t.Errorf("handler refusal = %v, want the feature named (not a dropped chain)", err)
	}
	cronRoutes := 0
	for _, rt := range ctx.ModuleRoutes {
		if rt.Module != "cron" {
			continue
		}
		cronRoutes++
		rec := httptest.NewRecorder()
		rt.Handler(rec, httptest.NewRequest(http.MethodGet, "/cron/runs?job=probe", nil))
		if rec.Code != http.StatusForbidden {
			t.Errorf("cron route %s after an unrelated toggle = %d, want 403 (body %q)", rt.Pattern, rec.Code, rec.Body.String())
		}
	}
	if cronRoutes == 0 {
		t.Error("no cron module route registered to check")
	}
}

// TestModuleToggleOnStaysPossibleWhenFeatureIsOn pins the other side: the toggle IS the
// settings-file door for disabled.modules, so disabling a capsule and enabling it again
// still works while its feature is on.
func TestModuleToggleOnStaysPossibleWhenFeatureIsOn(t *testing.T) {
	t.Setenv("OMEGA_HOME", t.TempDir())
	m, ctx := mountFeatureToggle(t, DefaultConfig())

	if err := m.Toggle(context.Background(), "cron", false); err != nil {
		t.Fatalf("disable cron: %v", err)
	}
	if err := m.Toggle(context.Background(), "cron", true); err != nil {
		t.Fatalf("re-enable cron with its feature on: %v", err)
	}
	found := false
	for _, c := range ctx.Commands {
		if c.Name == "/cron" {
			found = true
		}
	}
	if !found {
		t.Error("/cron missing from the loop context after re-enabling cron with its feature on")
	}
}
