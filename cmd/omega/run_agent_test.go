package main

// run_agent_test.go: `omega run <task> <agent>`. The trailing word names a configured
// agent (the layer applies as the delegated child's does, the answer keeps its tail);
// any other argv is the prompt run, byte for byte as before; a word that names an agent
// home but no configured profile answers code 2 naming the configured agents.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/agent"
)

// runTestHome lands a temp omega home with one scaffolded agent, and clears the env the
// layer re-asserts so a developer's shell cannot leak into the assertions.
func runTestHome(t *testing.T, names ...string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	t.Setenv("OMEGA_AGENT", "")
	t.Setenv("OMEGA_MODEL", "")
	t.Setenv("OMEGA_DB_PATH", "")
	for _, name := range names {
		if err := agent.ScaffoldAgent(home, name, "probe duty"); err != nil {
			t.Fatalf("scaffold %s: %v", name, err)
		}
	}
	return home
}

// captureRunIO runs fn with stdout and stderr diverted, so one answer's two streams can
// be asserted apart.
func captureRunIO(t *testing.T, fn func() error) (stdout, stderr string, err error) {
	t.Helper()
	dir := t.TempDir()
	outFile, cerr := os.Create(filepath.Join(dir, "stdout"))
	if cerr != nil {
		t.Fatalf("temp stdout: %v", cerr)
	}
	errFile, cerr := os.Create(filepath.Join(dir, "stderr"))
	if cerr != nil {
		t.Fatalf("temp stderr: %v", cerr)
	}
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = outFile, errFile
	runErr := fn()
	os.Stdout, os.Stderr = oldOut, oldErr
	stdout, stderr = readTemp(t, outFile), readTemp(t, errFile)
	return stdout, stderr, runErr
}

func readTemp(t *testing.T, f *os.File) string {
	t.Helper()
	name := f.Name()
	f.Close()
	body, err := os.ReadFile(name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(body)
}

// TestSplitRunAgentTakesAConfiguredLastWord is part (a): the configured agent moves out
// of the prompt and the rest runs as it.
func TestSplitRunAgentTakesAConfiguredLastWord(t *testing.T) {
	runTestHome(t, "scout")
	cfg := DefaultConfig()

	name, rest, err := splitRunAgent(&cfg, []string{"summarize", "the", "open", "cards", "scout"})
	if err != nil {
		t.Fatalf("split: %v", err)
	}
	if name != "scout" {
		t.Errorf("agent = %q, want scout", name)
	}
	if got := strings.Join(rest, " "); got != "summarize the open cards" {
		t.Errorf("prompt = %q, want the argv without the agent", got)
	}

	// One argument is never an agent: it is the prompt, even when an agent shares the name.
	if name, rest, err := splitRunAgent(&cfg, []string{"scout"}); name != "" || err != nil || len(rest) != 1 {
		t.Errorf("lone arg: agent %q rest %v err %v", name, rest, err)
	}
}

// TestSplitRunAgentLeavesThePromptAlone is part (b) at the parse seam: a last word that
// names no agent keeps the whole argument list, so the run is today's run.
func TestSplitRunAgentLeavesThePromptAlone(t *testing.T) {
	runTestHome(t) // no agents/ at all
	cfg := DefaultConfig()

	args := []string{"summarize", "the", "open", "cards"}
	name, rest, err := splitRunAgent(&cfg, args)
	if err != nil {
		t.Fatalf("split: %v", err)
	}
	if name != "" {
		t.Errorf("agent = %q, want none", name)
	}
	if strings.Join(rest, " ") != strings.Join(args, " ") || len(rest) != len(args) {
		t.Errorf("prompt changed: %v -> %v", args, rest)
	}

	// A configured agent elsewhere does not capture a word that is not its name.
	runTestHome(t, "scout")
	if name, _, _ := splitRunAgent(&cfg, []string{"tell", "vera", "hello"}); name != "" {
		t.Errorf("agent = %q, want none: vera is not a configured agent", name)
	}
}

// TestSplitRunAgentRefusesAnUnconfiguredAgent is part (c): a word that names an agent home
// but not a configured profile - switched off, or a malformed directory - answers code 2
// naming the agent and the configured roster, instead of running the prompt on the home
// agent.
func TestSplitRunAgentRefusesAnUnconfiguredAgent(t *testing.T) {
	home := runTestHome(t, "scout")
	if err := os.MkdirAll(filepath.Join(home, "agents", "ghost"), 0o755); err != nil {
		t.Fatalf("mkdir ghost: %v", err)
	}
	cfg := DefaultConfig()
	cfg.Disabled.Agents = []string{"ghost"}

	_, _, err := splitRunAgent(&cfg, []string{"summarize", "the", "cards", "ghost"})
	if err == nil {
		t.Fatal("a switched-off agent answered no error")
	}
	if code := exitCodeOf(err); code != 2 {
		t.Errorf("exit code = %d, want 2", code)
	}
	for _, want := range []string{`"ghost"`, "scout"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}
	if strings.Contains(err.Error(), "ghost,") {
		t.Errorf("error %q names the switched-off agent as configured", err)
	}
}

// TestSplitRunAgentRefusesAMalformedAgentHome is the other half of (c): an agents/ entry
// the profile scan skips (an invalid name) is still an agent home, never a prompt word.
func TestSplitRunAgentRefusesAMalformedAgentHome(t *testing.T) {
	home := runTestHome(t)
	if err := os.MkdirAll(filepath.Join(home, "agents", "Bad_Name"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	cfg := DefaultConfig()
	_, _, err := splitRunAgent(&cfg, []string{"summarize", "the", "cards", "Bad_Name"})
	if err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("malformed agent home = %v, want the not-configured refusal", err)
	}
	if code := exitCodeOf(err); code != 2 {
		t.Errorf("exit code = %d, want 2", code)
	}
}

// TestApplyAgentRunLayerAppliesTheProfile is part (a)'s layer half: the same overlay the
// delegated child gets, applied by the CLI-named path.
func TestApplyAgentRunLayerAppliesTheProfile(t *testing.T) {
	home := runTestHome(t, "scout")
	layer := "provider:\n  model_name: qwen3-coder\nsystem_prompt: \"You are scout.\"\n"
	if err := os.WriteFile(agent.AgentConfigPath(home, "scout"), []byte(layer), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := agentLayerBase()
	if err := resolveHomePaths(&cfg); err != nil {
		t.Fatal(err)
	}
	if err := applyAgentRunLayer(&cfg, "scout"); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if cfg.agentName != "scout" {
		t.Errorf("cfg.agentName = %q, want scout", cfg.agentName)
	}
	if cfg.Provider.ModelName != "qwen3-coder" {
		t.Errorf("model = %q, want the layer's", cfg.Provider.ModelName)
	}
	if cfg.SystemPrompt != "You are scout." {
		t.Errorf("system_prompt = %q", cfg.SystemPrompt)
	}
	// The agent's own memory file, not the home's: the layer the tools read.
	if want := canonPath(filepath.Join(home, "agents", "scout", "memory.md")); cfg.Memory.File != want {
		t.Errorf("memory file = %q, want %q", cfg.Memory.File, want)
	}
}

// TestTailCutKeepsTheTail pins the cut line: the last 40 lines, and nothing when the
// answer is short enough.
func TestTailCutKeepsTheTail(t *testing.T) {
	var b strings.Builder
	for i := 1; i <= 100; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	tail, cut := tailCut(b.String())
	if !cut {
		t.Fatal("a 100-line answer was not cut")
	}
	lines := strings.Split(strings.TrimSuffix(tail, "\n"), "\n")
	if len(lines) != runTailLines {
		t.Errorf("kept %d lines, want %d", len(lines), runTailLines)
	}
	if lines[0] != "line 61" || lines[len(lines)-1] != "line 100" {
		t.Errorf("kept %q..%q, want the tail", lines[0], lines[len(lines)-1])
	}
	short := "one\ntwo\n"
	if got, cut := tailCut(short); cut || got != short {
		t.Errorf("short answer = (%q, %v), want it unchanged", got, cut)
	}
}

// TestPrintRunAnswerPromptFormIsByteIdentical is part (b) at the print seam: without an
// agent the bytes are the ones run printed before.
func TestPrintRunAnswerPromptFormIsByteIdentical(t *testing.T) {
	jsonAnswer = false
	defer func() { jsonAnswer = false }() // the package's other handlers expect the plain path

	cases := []struct{ in, want string }{
		{"three colors", "three colors\n"},   // no trailing newline: one is added
		{"three colors\n", "three colors\n"}, // already terminated: none added
		{"", ""},                             // an empty answer prints nothing
	}
	for _, c := range cases {
		out, errOut, err := captureRunIO(t, func() error { return printRunAnswer("", c.in, "", false) })
		if err != nil {
			t.Fatalf("print: %v", err)
		}
		if out != c.want {
			t.Errorf("stdout = %q, want %q", out, c.want)
		}
		if errOut != "" {
			t.Errorf("stderr = %q, want nothing on the prompt form", errOut)
		}
	}
}

// TestPrintRunAnswerAgentFormNamesTheAgent is part (a)'s answer half: the agent line and
// the cut line go to stderr, and stdout carries only the tail.
func TestPrintRunAnswerAgentFormNamesTheAgent(t *testing.T) {
	jsonAnswer = false
	defer func() { jsonAnswer = false }() // the package's other handlers expect the plain path

	var b strings.Builder
	for i := 1; i <= 50; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	out, errOut, err := captureRunIO(t, func() error { return printRunAnswer("scout", b.String(), "", true) })
	if err != nil {
		t.Fatalf("print: %v", err)
	}
	if !strings.Contains(errOut, "running as agent scout") {
		t.Errorf("stderr does not name the agent: %q", errOut)
	}
	if !strings.Contains(errOut, "result cut to its last 40 lines") {
		t.Errorf("stderr does not name the cut: %q", errOut)
	}
	if strings.Contains(out, "line 1\n") || !strings.Contains(out, "line 50") {
		t.Errorf("stdout is not the tail: %q", out)
	}
	if got := strings.Count(out, "\n"); got != runTailLines {
		t.Errorf("stdout holds %d lines, want %d", got, runTailLines)
	}
}

// TestPrintRunAnswerNamesTheHelperSession is the plain answer's session half: a named
// agent's run names its saved chat on stderr with the agent line, while stdout stays the
// answer; a delegated child (named false) prints no session line.
func TestPrintRunAnswerNamesTheHelperSession(t *testing.T) {
	jsonAnswer = false
	defer func() { jsonAnswer = false }()

	out, errOut, err := captureRunIO(t, func() error { return printRunAnswer("scout", "the answer\n", "sess-helper", true) })
	if err != nil {
		t.Fatalf("print: %v", err)
	}
	if out != "the answer\n" {
		t.Errorf("stdout = %q, want the answer alone", out)
	}
	if !strings.Contains(errOut, "[omega] session sess-helper") {
		t.Errorf("stderr = %q, want the session line", errOut)
	}

	_, errOut, err = captureRunIO(t, func() error { return printRunAnswer("scout", "done\n", "sess-1", false) })
	if err != nil {
		t.Fatalf("print delegated: %v", err)
	}
	if strings.Contains(errOut, "session") {
		t.Errorf("a non-helper answer printed a session line: %q", errOut)
	}
}

// TestPrintRunAnswerDelegatedChildIsUnchanged pins the wake contract: a child runs as the
// agent OMEGA_AGENT names, not as a word of its argv, so its answer stays exactly what it
// was - the whole text, no header, no cut.
func TestPrintRunAnswerDelegatedChildIsUnchanged(t *testing.T) {
	jsonAnswer = false
	defer func() { jsonAnswer = false }()

	var b strings.Builder
	for i := 1; i <= 80; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	out, errOut, err := captureRunIO(t, func() error { return printRunAnswer("scout", b.String(), "", false) })
	if err != nil {
		t.Fatalf("print: %v", err)
	}
	if out != b.String() {
		t.Errorf("the delegated child's answer changed: %d bytes, want %d", len(out), b.Len())
	}
	if errOut != "" {
		t.Errorf("the delegated child wrote to stderr: %q", errOut)
	}
}

// TestPrintRunAnswerJSONCarriesTheAgent is part (e) for run: one family object carrying
// the agent and the result text.
func TestPrintRunAnswerJSONCarriesTheAgent(t *testing.T) {
	jsonAnswer = true
	defer func() { jsonAnswer = false }() // the package's other handlers expect the plain path

	out, _, err := captureRunIO(t, func() error { return printRunAnswer("scout", "blue\n", "sess-1", true) })
	if err != nil {
		t.Fatalf("print: %v", err)
	}
	ans := decodeAnswer(t, out)
	if ans.Command != "run" || !ans.OK {
		t.Fatalf("answer = %+v", ans)
	}
	var res struct {
		Agent    string `json:"agent"`
		Response string `json:"response"`
		Session  string `json:"session"`
		Cut      bool   `json:"cut"`
	}
	if err := json.Unmarshal(ans.Result, &res); err != nil {
		t.Fatalf("result: %v", err)
	}
	if res.Agent != "scout" || res.Response != "blue\n" || res.Session != "sess-1" || res.Cut {
		t.Errorf("result = %+v", res)
	}

	// The prompt form's answer keeps the fields it had, and no agent name.
	out, _, err = captureRunIO(t, func() error { return printRunAnswer("", "blue\n", "", false) })
	if err != nil {
		t.Fatalf("print: %v", err)
	}
	var plain map[string]json.RawMessage
	if err := json.Unmarshal(decodeAnswer(t, out).Result, &plain); err != nil {
		t.Fatalf("result: %v", err)
	}
	if _, ok := plain["agent"]; ok {
		t.Errorf("the prompt form's answer names an agent: %v", plain)
	}
}

// TestMemoryCommandThroughTheRootDispatch is the module wire end to end: the memory
// command reaches its capsule through run, answers --json in the family shape, and is a
// command of the built-in name table.
func TestMemoryCommandThroughTheRootDispatch(t *testing.T) {
	home := commandHome(t)
	// The other tests in this package call command handlers directly and expect the plain
	// path; run() leaves the switch set, so hand it back off.
	defer func() { jsonAnswer = false }()
	if !isModuleCommandName("memory") {
		t.Fatal("memory is not in the module command name table")
	}

	out, err := runCaptured(t, "memory", "add", "probe entry", "--json")
	if err != nil {
		t.Fatalf("memory add --json: %v\n%s", err, out)
	}
	ans := decodeAnswer(t, out)
	if ans.Command != "memory add" || !ans.OK {
		t.Fatalf("answer = %+v", ans)
	}

	out, err = runCaptured(t, "memory", "status", "--json")
	if err != nil {
		t.Fatalf("memory status --json: %v\n%s", err, out)
	}
	ans = decodeAnswer(t, out)
	if ans.Command != "memory status" || !ans.OK {
		t.Fatalf("answer = %+v", ans)
	}
	var status struct {
		Target  string `json:"target"`
		Enabled bool   `json:"enabled"`
		Usage   string `json:"usage"`
	}
	if err := json.Unmarshal(ans.Result, &status); err != nil {
		t.Fatalf("result: %v", err)
	}
	if status.Target != "memory" || !status.Enabled || status.Usage == "" {
		t.Errorf("status result = %+v", status)
	}

	// The store is the home's: the command wrote the file the tools read.
	if _, err := os.Stat(filepath.Join(home, "memory.md")); err != nil {
		t.Errorf("the command did not write the home's memory file: %v", err)
	}

	// Plain status names the target it read.
	plain, err := runCaptured(t, "memory", "status")
	if err != nil {
		t.Fatalf("memory status: %v", err)
	}
	if !strings.Contains(plain, "target:  memory") {
		t.Errorf("plain status = %q", plain)
	}

	// A bare command under the switch answers one ok-false object, not a help transcript.
	out, err = runCaptured(t, "memory", "--json")
	if err == nil {
		t.Fatal("a bare memory --json answered no error")
	}
	if ans := decodeAnswer(t, out); ans.OK || ans.Error == "" {
		t.Errorf("bare answer = %+v", ans)
	}
}
