package tools

// tool_descriptions_test.go: the agent-side rewrite door. The card is the gate - an unapproved
// rewrite writes nothing, an approved one writes exactly the named tool, and a process with no
// gate mounted refuses instead of writing.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
	"gopkg.in/yaml.v3"
)

type stubWriteGate struct {
	err                     error
	calls                   int
	caller, subject, detail string
}

func (g *stubWriteGate) ApproveWrite(_ context.Context, caller, subject, detail string) error {
	g.calls++
	g.caller, g.subject, g.detail = caller, subject, detail
	return g.err
}

// describeFixture is a mounted-context stand-in: the inventory the tool validates against and
// a scratch home the write lands in.
func describeFixture(t *testing.T) (*core.Context, string) {
	t.Helper()
	t.Setenv("OMEGA_AGENT", "")
	pctx := &core.Context{}
	pctx.AddInfo(core.ExtensionInfo{Name: "files", ToolList: []core.ToolInfo{
		{Name: "files.read"}, {Name: "files.write"},
	}})
	return pctx, t.TempDir()
}

func seedHomeConfig(t *testing.T, home string) string {
	t.Helper()
	path := filepath.Join(home, "config", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "# hand-owned home config\nprovider:\n  model_name: probe-model\ntool_descriptions:\n  files.write: keep me\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func callRewrite(pctx *core.Context, home, tool, description string) (string, error) {
	return rewriteToolDescription(context.Background(), pctx, home,
		map[string]any{"tool": tool, "description": description})
}

// TestRewriteWritesNothingWithoutApproval: the gate refuses, so the config file never appears
// and the prompt named the tool and the text.
func TestRewriteWritesNothingWithoutApproval(t *testing.T) {
	pctx, home := describeFixture(t)
	gate := &stubWriteGate{err: errors.New("approval denied, command not executed (human_card): the user refused")}
	pctx.ApplyOffer("approvals", "approval", gate)

	_, err := callRewrite(pctx, home, "files.read", "new read text")
	if err == nil {
		t.Fatal("an unapproved rewrite returned nil")
	}
	if !strings.Contains(err.Error(), "nothing written") {
		t.Fatalf("the refusal does not say nothing was written: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(home, "config", "config.yaml")); !os.IsNotExist(statErr) {
		t.Fatalf("an unapproved rewrite wrote the config file (stat err %v)", statErr)
	}
	if gate.caller != describeToolName || gate.subject != "files.read" || gate.detail != "new read text" {
		t.Fatalf("the prompt did not name the caller/tool/text: %+v", gate)
	}
}

// TestApprovedRewriteWritesExactlyTheNamedTool: approve = the entry lands, the sibling entry
// and every neighbouring key keep their bytes.
func TestApprovedRewriteWritesExactlyTheNamedTool(t *testing.T) {
	pctx, home := describeFixture(t)
	path := seedHomeConfig(t, home)
	gate := &stubWriteGate{}
	pctx.ApplyOffer("approvals", "approval", gate)

	if _, err := callRewrite(pctx, home, "files.read", "home read text"); err != nil {
		t.Fatalf("approved rewrite: %v", err)
	}
	if gate.calls != 1 {
		t.Fatalf("the gate was consulted %d times, want exactly 1", gate.calls)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "# hand-owned home config") {
		t.Fatalf("the write dropped the file's comment:\n%s", data)
	}
	var raw struct {
		Provider         map[string]any    `yaml:"provider"`
		ToolDescriptions map[string]string `yaml:"tool_descriptions"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if raw.ToolDescriptions["files.read"] != "home read text" {
		t.Fatalf("the named tool was not rewritten: %v", raw.ToolDescriptions)
	}
	if raw.ToolDescriptions["files.write"] != "keep me" {
		t.Fatalf("the rewrite touched a sibling entry: %v", raw.ToolDescriptions)
	}
	if raw.Provider["model_name"] != "probe-model" {
		t.Fatalf("the rewrite touched a neighbouring key: %v", raw.Provider)
	}
}

// TestRewriteRefusesWithoutAGate: an off/absent gate is a refusal, never a write.
func TestRewriteRefusesWithoutAGate(t *testing.T) {
	pctx, home := describeFixture(t)
	_, err := callRewrite(pctx, home, "files.read", "new read text")
	if err == nil || !strings.Contains(err.Error(), "no approval gate is mounted") {
		t.Fatalf("a gate-less process must refuse, got %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(home, "config", "config.yaml")); !os.IsNotExist(statErr) {
		t.Fatalf("a gate-less rewrite wrote the config file (stat err %v)", statErr)
	}
}

// TestRewriteRefusesAnUnknownTool: the map never gains a name this run cannot call - the card
// is not even raised for a typo.
func TestRewriteRefusesAnUnknownTool(t *testing.T) {
	pctx, home := describeFixture(t)
	gate := &stubWriteGate{}
	pctx.ApplyOffer("approvals", "approval", gate)
	_, err := callRewrite(pctx, home, "files.nope", "text")
	if err == nil || !strings.Contains(err.Error(), "carries no tool named") {
		t.Fatalf("an unknown tool must be refused, got %v", err)
	}
	if gate.calls != 0 {
		t.Fatalf("the gate was consulted for an unknown tool (%d calls)", gate.calls)
	}
}

// TestRewriteRefusesItself: the gate tool is not a rewrite target - its text is the user's
// to author, and an agent cannot re-word the prompt that asks the human to approve writes.
func TestRewriteRefusesItself(t *testing.T) {
	pctx, home := describeFixture(t)
	gate := &stubWriteGate{}
	pctx.ApplyOffer("approvals", "approval", gate)
	_, err := callRewrite(pctx, home, describeToolName, "text")
	if err == nil || !strings.Contains(err.Error(), "cannot rewrite its own description") {
		t.Fatalf("self-rewrite must be refused, got %v", err)
	}
	if gate.calls != 0 {
		t.Fatalf("the gate was consulted for a self-rewrite (%d calls)", gate.calls)
	}
}

// TestRewriteUsesTheServingAgentLayer: a secondary agent's rewrite lands in ITS layer, never the
// home config.
func TestRewriteUsesTheServingAgentLayer(t *testing.T) {
	pctx, home := describeFixture(t)
	if err := agent.ScaffoldAgent(home, "scout", "probe duty"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OMEGA_AGENT", "scout")
	gate := &stubWriteGate{}
	pctx.ApplyOffer("approvals", "approval", gate)

	if _, err := callRewrite(pctx, home, "files.read", "scout read text"); err != nil {
		t.Fatalf("rewrite: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(home, "config", "config.yaml")); !os.IsNotExist(statErr) {
		t.Fatalf("the rewrite touched the home config instead of the agent layer (stat err %v)", statErr)
	}
	data, err := os.ReadFile(agent.AgentConfigPath(home, "scout"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "scout read text") {
		t.Fatalf("the agent layer does not carry the rewrite:\n%s", data)
	}
}
