package memory

// cli_test.go: the memory command against a temp home. The contract the card states is
// the one tested here: the verbs change the file the memory tools read, status names the
// store it read, --target user writes the user file while the default writes the memory
// file, and every verb answers the family's --json shape.

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// cliTestHome lands a temp omega home, so the command's default file names resolve
// inside it and no test touches the real stores.
func cliTestHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	return home
}

// captureStdout runs one command with stdout diverted and returns what it printed.
func captureStdout(t *testing.T, fn func() error) (string, error) {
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

// runMemoryCLI runs one memory argv and returns its stdout.
func runMemoryCLI(t *testing.T, argv ...string) (string, error) {
	t.Helper()
	cmd := cmdMemory(Default())
	return captureStdout(t, func() error { return cmd(argv) })
}

// answerShape is the family's one `--json` object.
type answerShape struct {
	Command string          `json:"command"`
	OK      bool            `json:"ok"`
	Result  json.RawMessage `json:"result"`
	Error   string          `json:"error"`
}

// decodeOneAnswer reads exactly one JSON value from out.
func decodeOneAnswer(t *testing.T, out string) answerShape {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(out))
	var ans answerShape
	if err := dec.Decode(&ans); err != nil {
		t.Fatalf("stdout is not one JSON value: %v\n%q", err, out)
	}
	if dec.More() {
		t.Fatalf("stdout carries more than one JSON value: %q", out)
	}
	return ans
}

// TestMemoryCLIAddStatusRemove is the card's probe: add to the default store, see it in
// status, remove it, and the file is byte-identical to where it started.
func TestMemoryCLIAddStatusRemove(t *testing.T) {
	home := cliTestHome(t)
	memFile := filepath.Join(home, "memory.md")
	before := readOrAbsent(t, memFile)

	if _, err := runMemoryCLI(t, "add", "probe entry from card verification"); err != nil {
		t.Fatalf("add: %v", err)
	}
	// The tools read the same file: their constructor, pointed at the home the host
	// resolves, lists the entry the command wrote.
	tools := NewFileMemory(Config{
		Enabled: true, UserProfileEnabled: true,
		CharLimit: 2200, UserProfileCharLimit: 1375,
		File: memFile, UserProfileFile: filepath.Join(home, "user.md"),
	})
	entries, err := tools.List(targetMemory)
	if err != nil {
		t.Fatalf("tools list: %v", err)
	}
	if len(entries) != 1 || entries[0] != "probe entry from card verification" {
		t.Fatalf("the memory tool does not read the entry the command wrote: %v", entries)
	}

	out, err := runMemoryCLI(t, "status")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	for _, want := range []string{"target:  memory", "enabled: true", "limit:   2,200 chars"} {
		if !strings.Contains(out, want) {
			t.Errorf("status does not name %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "usage:   ") || strings.Contains(out, "usage:   0/2,200") {
		t.Errorf("status does not report the entry's usage:\n%s", out)
	}

	if _, err := runMemoryCLI(t, "remove", "--old", "probe entry from card verification"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if after := readOrAbsent(t, memFile); after != before {
		t.Errorf("the probe did not restore the file:\nbefore %q\nafter  %q", before, after)
	}
}

// TestMemoryCLIUserTargetWritesTheUserFile pins the two stores apart: --target user
// writes the profile, the default writes the agent's notes, and status names which one
// it read.
func TestMemoryCLIUserTargetWritesTheUserFile(t *testing.T) {
	home := cliTestHome(t)
	memFile := filepath.Join(home, "memory.md")
	userFile := filepath.Join(home, "user.md")

	// The flag works after the content too: one command, one meaning.
	if _, err := runMemoryCLI(t, "add", "prefers short answers", "--target", "user"); err != nil {
		t.Fatalf("add --target user: %v", err)
	}
	if got := readOrAbsent(t, userFile); !strings.Contains(got, "prefers short answers") {
		t.Errorf("the user file does not hold the entry: %q", got)
	}
	if got := readOrAbsent(t, memFile); got != "" {
		t.Errorf("the default store was written by a user-target command: %q", got)
	}

	out, err := runMemoryCLI(t, "status", "--target", "user")
	if err != nil {
		t.Fatalf("status --target user: %v", err)
	}
	if !strings.Contains(out, "target:  user") {
		t.Errorf("status --target user does not name the user target:\n%s", out)
	}
	if strings.Contains(out, "target:  memory") {
		t.Errorf("status --target user named the memory target:\n%s", out)
	}

	out, err = runMemoryCLI(t, "status")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if !strings.Contains(out, "target:  memory") {
		t.Errorf("the default status does not name the memory target:\n%s", out)
	}
}

// TestMemoryCLIReplaceSwapsTheMatchingEntry is the third write verb: replace finds the
// entry by unique substring and the store holds the new text.
func TestMemoryCLIReplaceSwapsTheMatchingEntry(t *testing.T) {
	home := cliTestHome(t)
	if _, err := runMemoryCLI(t, "add", "the deploy lane needs a reboot"); err != nil {
		t.Fatalf("add: %v", err)
	}
	if _, err := runMemoryCLI(t, "replace", "--old", "deploy lane", "the deploy lane is restarted by hand"); err != nil {
		t.Fatalf("replace: %v", err)
	}
	got := readOrAbsent(t, filepath.Join(home, "memory.md"))
	if !strings.Contains(got, "restarted by hand") || strings.Contains(got, "needs a reboot") {
		t.Errorf("the entry was not replaced: %q", got)
	}
	// The store's own refusal, verbatim: an ambiguous or missing match is an error.
	if _, err := runMemoryCLI(t, "remove", "--old", "no such entry"); err == nil {
		t.Error("remove of a missing entry answered no error")
	}
}

// TestMemoryCLIRefusesAnUnknownTarget keeps a typo'd store from silently reading the
// other one.
func TestMemoryCLIRefusesAnUnknownTarget(t *testing.T) {
	cliTestHome(t)
	_, err := runMemoryCLI(t, "add", "x", "--target", "profile")
	if err == nil || !strings.Contains(err.Error(), "want memory or user") {
		t.Errorf("unknown target = %v, want a usage refusal naming the two stores", err)
	}
	if _, err := runMemoryCLI(t, "add", "--target"); err == nil {
		t.Error("a dangling --target answered no error")
	}
}

// TestMemoryCLISwitchedOffStoreRefuses is the store's own check, not the command's: a
// disabled store refuses a write exactly as the tool does.
func TestMemoryCLISwitchedOffStoreRefuses(t *testing.T) {
	cliTestHome(t)
	off := Default()
	off.Enabled = false
	cmd := cmdMemory(off)
	_, err := captureStdout(t, func() error { return cmd([]string{"add", "x"}) })
	if err == nil || !strings.Contains(err.Error(), "memory store is disabled") {
		t.Errorf("add to a disabled store = %v, want the store's disabled refusal", err)
	}
}

// TestMemoryCLIJSONAnswers is the family shape for every verb: one object, the command
// name, the ok flag against the error, and the store plus its usage in the result.
func TestMemoryCLIJSONAnswers(t *testing.T) {
	cliTestHome(t)
	cases := []struct {
		name       string
		argv       []string
		wantCmd    string
		wantOK     bool
		wantTarget string
	}{
		{"add", []string{"add", "probe entry", "--json"}, "memory add", true, "memory"},
		{"replace", []string{"replace", "--old", "probe entry", "probe entry two", "--json"}, "memory replace", true, "memory"},
		{"status", []string{"status", "--json"}, "memory status", true, "memory"},
		{"status user", []string{"status", "--target", "user", "--json"}, "memory status", true, "user"},
		{"remove", []string{"remove", "--old", "probe entry two", "--json"}, "memory remove", true, "memory"},
	}
	for _, c := range cases {
		out, err := runMemoryCLI(t, c.argv...)
		ans := decodeOneAnswer(t, out)
		if ans.Command != c.wantCmd {
			t.Errorf("%s: command = %q, want %q", c.name, ans.Command, c.wantCmd)
		}
		if ans.OK != c.wantOK || ans.OK != (err == nil) {
			t.Errorf("%s: ok = %v (err %v), want %v", c.name, ans.OK, err, c.wantOK)
		}
		if !ans.OK {
			if ans.Error == "" {
				t.Errorf("%s: a failed answer carries no error text", c.name)
			}
			continue
		}
		var res struct {
			Target string `json:"target"`
			Usage  string `json:"usage"`
		}
		if err := json.Unmarshal(ans.Result, &res); err != nil {
			t.Fatalf("%s: result: %v", c.name, err)
		}
		if res.Target != c.wantTarget {
			t.Errorf("%s: result.target = %q, want %q", c.name, res.Target, c.wantTarget)
		}
		if res.Usage == "" {
			t.Errorf("%s: result carries no usage", c.name)
		}
	}

	// A failure the command refuses before it reaches the store: the host's jsonGuard
	// answers it (ok false, the message) exactly as it does for every capsule verb, so
	// the command itself reports the plain error and no second object.
	if out, err := runMemoryCLI(t, "add", "x", "--target", "bogus", "--json"); err == nil || out != "" {
		t.Errorf("bad target under --json: stdout %q, err %v - want the plain refusal for the host to answer", out, err)
	}
}

// TestMemoryCLIHelpIsTheRecord keeps the capsule's help on the one record: description,
// usage, the one example and every verb.
func TestMemoryCLIHelpIsTheRecord(t *testing.T) {
	cliTestHome(t)
	if err := memoryDoc.Validate(); err != nil {
		t.Fatalf("memory record: %v", err)
	}
	out, err := runMemoryCLI(t, "--help")
	if err != nil {
		t.Fatalf("--help: %v", err)
	}
	for _, want := range []string{"Usage:", "Example:", memoryDoc.Example, memoryDoc.Summary} {
		if !strings.Contains(out, want) {
			t.Errorf("help is missing %q:\n%s", want, out)
		}
	}
	for _, v := range memoryDoc.Verbs {
		if !strings.Contains(out, v.Name) {
			t.Errorf("help does not list the %q verb:\n%s", v.Name, out)
		}
	}
	vout, err := runMemoryCLI(t, "add", "--help")
	if err != nil {
		t.Fatalf("add --help: %v", err)
	}
	v, _ := memoryDoc.FindVerb("add")
	if !strings.Contains(vout, v.Example) || !strings.Contains(vout, "Usage:") {
		t.Errorf("omega memory add --help is not the verb record:\n%s", vout)
	}
}

// readOrAbsent returns the file's bytes, or "" when it does not exist: a probe starts and
// ends at the same state, absent included.
func readOrAbsent(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return ""
		}
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}
