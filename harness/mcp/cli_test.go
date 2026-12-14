package mcp

// cli_test.go: the mcp subcommand. The CLI rides saveServerAndReload /
// deleteServerAndReload - the very write law POST /mcp/save and POST /mcp/delete use -
// so these tests pin the CLI's own contract (verbs, flag application, refusals) and one
// end-to-end round trip against a real home, asserting the landed file and the listing
// each step.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const cliSeedMCP = `# the human-authored file
servers:
  - name: docs   # the owner's note
    url: http://127.0.0.1:9/mcp
`

func newCLIPlugin(t *testing.T, seed string) (*Plugin, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	t.Setenv("MCP_SERVERS", "")
	if seed != "" {
		path := filepath.Join(home, "config", "mcp.yaml")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p, err := NewPluginFromEnv()
	if err != nil {
		t.Fatalf("NewPluginFromEnv: %v", err)
	}
	return p, home
}

func mcpConfigPath(home string) string { return filepath.Join(home, "config", "mcp.yaml") }

func TestMCPCLIRoundTrip(t *testing.T) {
	p, home := newCLIPlugin(t, cliSeedMCP)
	cmd := cmdMCP(p)
	srv := mockMCPServer(t, "cli-session")

	if err := cmd([]string{"add", "mock", "--url", srv.URL, "--header", "X-Key:v"}); err != nil {
		t.Fatalf("add: %v", err)
	}
	text := readFileString(t, mcpConfigPath(home))
	for _, want := range []string{"name: mock", "url: " + srv.URL, "X-Key: v", "# the human-authored file"} {
		if !strings.Contains(text, want) {
			t.Fatalf("after add, mcp.yaml missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "# the owner's note") {
		t.Fatalf("an entry comment survived the canonical write:\n%s", text)
	}

	var buf bytes.Buffer
	if err := mcpList(p, &buf, false); err != nil {
		t.Fatalf("list: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "mock") || !strings.Contains(out, "mock.echo") || !strings.Contains(out, "docs") {
		t.Fatalf("list output missing rows:\n%s", out)
	}

	if err := cmd([]string{"edit", "mock", "--enabled=false"}); err != nil {
		t.Fatalf("edit: %v", err)
	}
	entry, ok := p.ServerEntry("mock")
	if !ok {
		t.Fatal("after edit, mock missing from the live config")
	}
	if entry.URL != srv.URL || entry.isEnabled() {
		t.Fatalf("edit clobbered unpassed fields: %+v", entry)
	}
	if text := readFileString(t, mcpConfigPath(home)); !strings.Contains(text, "enabled: false") {
		t.Fatalf("edit did not land enabled: false:\n%s", text)
	}

	if err := cmd([]string{"edit", "mock"}); err == nil || !strings.Contains(err.Error(), "nothing to change") {
		t.Fatalf("edit with no flags: got %v", err)
	}

	if err := cmd([]string{"delete", "mock"}); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if got := readFileString(t, mcpConfigPath(home)); strings.Contains(got, "mock") || !strings.Contains(got, "# the human-authored file") {
		t.Fatalf("file not back to the seed state:\n%s", got)
	}
	cfg, _, err := loadConfig()
	if err != nil {
		t.Fatalf("loadConfig after delete: %v", err)
	}
	if len(cfg.Servers) != 1 || cfg.Servers[0].Name != "docs" {
		t.Fatalf("servers after delete: %+v", cfg.Servers)
	}
	buf.Reset()
	if err := mcpList(p, &buf, false); err != nil {
		t.Fatalf("list after delete: %v", err)
	}
	if strings.Contains(buf.String(), "mock") || !strings.Contains(buf.String(), "docs") {
		t.Fatalf("listing not back to the starting state:\n%s", buf.String())
	}
}

func TestMCPCLIAddBootstraps(t *testing.T) {
	p, home := newCLIPlugin(t, "")
	cmd := cmdMCP(p)
	if err := cmd([]string{"add", "local", "--command", "cat"}); err != nil {
		t.Fatalf("add: %v", err)
	}
	if text := readFileString(t, mcpConfigPath(home)); !strings.Contains(text, "command: cat") {
		t.Fatalf("bootstrap file:\n%s", text)
	}
}

func TestMCPCLIRefusals(t *testing.T) {
	p, _ := newCLIPlugin(t, cliSeedMCP)
	cmd := cmdMCP(p)
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"frobnicate"}, "unknown mcp subcommand"},
		{[]string{"add", "--url", "http://x/mcp"}, "the server name comes first"},
		{[]string{"add", "local", "--command", "cat", "--env", "oops"}, "expected KEY=VALUE"},
		{[]string{"add", "local", "--command", "cat", "extra"}, "only the name is positional"},
		{[]string{"edit", "ghost", "--enabled=false"}, "no server"},
		{[]string{"delete", "ghost"}, "no mcp server named"},
		{[]string{"delete", "docs", "extra"}, "only the name is positional"},
		{[]string{"list", "extra"}, "unexpected argument"},
	}
	for _, c := range cases {
		err := cmd(c.args)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%v: got %v, want error containing %q", c.args, err, c.want)
		}
	}
}

func TestMCPCLIHelp(t *testing.T) {
	p, _ := newCLIPlugin(t, "")
	if err := cmdMCP(p)([]string{"--help"}); err != nil {
		t.Fatalf("--help: %v", err)
	}
	if !strings.Contains(mcpHelp, "omega mcp add <name> [flags]") {
		t.Fatal("help text missing the add grammar")
	}
	if !strings.Contains(mcpDoc.Summary, "list, add, edit, delete") {
		t.Fatalf("summary: %q", mcpDoc.Summary)
	}
}

// captureMCPStdout runs one command with stdout captured in a temp file: an answer can
// outgrow a pipe's buffer, and a pipe is only drained after the run.
func captureMCPStdout(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatalf("temp stdout: %v", err)
	}
	old := os.Stdout
	os.Stdout = f
	runErr := fn()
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

// mcpExitCode is the code the host reads off a refusal.
func mcpExitCode(err error) int {
	var coded interface{ ExitCode() int }
	if errors.As(err, &coded) {
		return coded.ExitCode()
	}
	return 1
}

// addFakeStdioServer configures the suite's fake stdio server under the given name.
func addFakeStdioServer(t *testing.T, p *Plugin, name string) {
	t.Helper()
	script := writeFakeServer(t)
	if err := cmdMCP(p)([]string{"add", name, "--command", pythonBin(), "--arg", script}); err != nil {
		t.Fatalf("add %s: %v", name, err)
	}
}

func TestMCPCLIServerToolsAndCall(t *testing.T) {
	p, _ := newCLIPlugin(t, "")
	addFakeStdioServer(t, p, "fake")
	cmd := cmdMCP(p)

	out, err := captureMCPStdout(t, func() error { return cmd([]string{"fake", "list"}) })
	if err != nil {
		t.Fatalf("fake list: %v\n%s", err, out)
	}
	for _, want := range []string{"echo", "Echo tool", "(1 tool(s) on fake)"} {
		if !strings.Contains(out, want) {
			t.Fatalf("fake list is missing %q:\n%s", want, out)
		}
	}

	out, err = captureMCPStdout(t, func() error { return cmd([]string{"call", "fake", "echo", `{"msg":"hi"}`}) })
	if err != nil {
		t.Fatalf("call: %v\n%s", err, out)
	}
	if got := strings.TrimSpace(out); got != `echoed:{"msg": "hi"}` {
		t.Fatalf("call printed %q, want the server's answer", got)
	}

	// The old bare listing still answers the server table: the server-first form did not
	// take the verb's meaning away.
	out, err = captureMCPStdout(t, func() error { return cmd([]string{"list"}) })
	if err != nil {
		t.Fatalf("list: %v\n%s", err, out)
	}
	if !strings.Contains(out, "fake") || !strings.Contains(out, "NAME") {
		t.Fatalf("bare list is not the server table:\n%s", out)
	}

	// A server name with no verb behind it is a usage answer, not a guess.
	if _, err := captureMCPStdout(t, func() error { return cmd([]string{"fake"}) }); err == nil ||
		!strings.Contains(err.Error(), "omega mcp fake list") {
		t.Fatalf("bare server name: got %v, want the usage line", err)
	}
	// A tool argument that is not a JSON object is refused before any connection opens.
	if _, err := captureMCPStdout(t, func() error { return cmd([]string{"call", "fake", "echo", "not-json"}) }); err == nil ||
		!strings.Contains(err.Error(), "must be a JSON object") {
		t.Fatalf("bad arg: got %v, want the JSON-object refusal", err)
	}
}

func TestMCPCLIUnconfiguredServer(t *testing.T) {
	p, _ := newCLIPlugin(t, cliSeedMCP)
	cmd := cmdMCP(p)

	for _, argv := range [][]string{
		{"ghost", "list"},
		{"call", "ghost", "echo", "{}"},
	} {
		out, err := captureMCPStdout(t, func() error { return cmd(argv) })
		if err == nil {
			t.Fatalf("%v: answered no error (stdout %q)", argv, out)
		}
		if !strings.Contains(err.Error(), "docs") {
			t.Errorf("%v: error %q does not name the configured server", argv, err)
		}
		if code := mcpExitCode(err); code != 2 {
			t.Errorf("%v: exit code = %d, want 2", argv, code)
		}
	}
	// The word that is no verb and no server still says so, and names what it could have
	// meant.
	err := cmd([]string{"frobnicate"})
	if err == nil || !strings.Contains(err.Error(), "unknown mcp subcommand") || !strings.Contains(err.Error(), "docs") {
		t.Fatalf("frobnicate: got %v, want the unknown-subcommand answer naming the servers", err)
	}
	if code := mcpExitCode(err); code != 2 {
		t.Fatalf("frobnicate: exit code = %d, want 2", code)
	}
}

func TestMCPCLISwitchedOffServer(t *testing.T) {
	p, _ := newCLIPlugin(t, "")
	if err := cmdMCP(p)([]string{"add", "off", "--url", "http://127.0.0.1:9/mcp", "--enabled=false"}); err != nil {
		t.Fatalf("add off: %v", err)
	}
	cmd := cmdMCP(p)
	for _, argv := range [][]string{
		{"off", "list"},
		{"call", "off", "echo", "{}"},
	} {
		out, err := captureMCPStdout(t, func() error { return cmd(argv) })
		if err == nil {
			t.Fatalf("%v: answered no error (stdout %q)", argv, out)
		}
		if !strings.Contains(err.Error(), "off is not available: it is switched off") {
			t.Errorf("%v: error = %v, want the not-available answer", argv, err)
		}
		if code := mcpExitCode(err); code != 2 {
			t.Errorf("%v: exit code = %d, want 2", argv, code)
		}
	}
}

func TestMCPCLIServerVerbsJSON(t *testing.T) {
	p, _ := newCLIPlugin(t, "")
	addFakeStdioServer(t, p, "fake")
	cmd := cmdMCP(p)

	out, err := captureMCPStdout(t, func() error { return cmd([]string{"fake", "list", "--json"}) })
	if err != nil {
		t.Fatalf("fake list --json: %v\n%s", err, out)
	}
	var listAns struct {
		Command string `json:"command"`
		OK      bool   `json:"ok"`
		Result  struct {
			Server string       `json:"server"`
			Tools  []mcpToolRow `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(out), &listAns); err != nil {
		t.Fatalf("fake list --json is not one JSON value: %v\n%q", err, out)
	}
	if listAns.Command != "mcp fake list" || !listAns.OK {
		t.Fatalf("fake list answer = %+v", listAns)
	}
	if listAns.Result.Server != "fake" || len(listAns.Result.Tools) != 1 ||
		listAns.Result.Tools[0].Name != "echo" || listAns.Result.Tools[0].Description != "Echo tool" {
		t.Fatalf("fake list result = %+v", listAns.Result)
	}

	out, err = captureMCPStdout(t, func() error { return cmd([]string{"call", "fake", "echo", `{"msg":"hi"}`, "--json"}) })
	if err != nil {
		t.Fatalf("call --json: %v\n%s", err, out)
	}
	var callAns struct {
		Command string        `json:"command"`
		OK      bool          `json:"ok"`
		Result  mcpCallAnswer `json:"result"`
	}
	if err := json.Unmarshal([]byte(out), &callAns); err != nil {
		t.Fatalf("call --json is not one JSON value: %v\n%q", err, out)
	}
	if callAns.Command != "mcp call" || !callAns.OK {
		t.Fatalf("call answer = %+v", callAns)
	}
	if callAns.Result.Server != "fake" || callAns.Result.Tool != "echo" ||
		callAns.Result.Text != `echoed:{"msg": "hi"}` {
		t.Fatalf("call result = %+v", callAns.Result)
	}

	// An early refusal prints nothing: the host's jsonGuard answers it, the way it
	// answers every capsule refusal that never reached its own answer.
	out, err = captureMCPStdout(t, func() error { return cmd([]string{"call", "ghost", "echo", "{}", "--json"}) })
	if err == nil {
		t.Fatalf("call on a missing server --json answered no error:\n%s", out)
	}
	if out != "" {
		t.Fatalf("an early refusal printed %q, want the host's answer to carry it", out)
	}
	if !strings.Contains(err.Error(), "no configured server") {
		t.Fatalf("failed call: %v", err)
	}
}
