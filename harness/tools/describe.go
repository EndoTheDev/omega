package tools

// tools.describe: the agent-side half of the tool_descriptions map. The user half rides the
// config layer (config.yaml / PUT /agents/{name}); this tool writes the SAME map from inside a
// run, one entry at a time, and never without a human: the approval card IS the gate, and a
// process with no gate mounted (mode off, capsule disabled) refuses instead of writing.

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/datadir"
)

const describeToolName = "tools.describe"

// writeGate is the consumer-owned face of the approval gate: the one method a declared write
// needs. The supplier never learns this name - the gate satisfies it structurally.
type writeGate interface {
	// ApproveWrite blocks on a human decision for one declared write; nil = approved.
	ApproveWrite(ctx context.Context, caller, subject, detail string) error
}

func describeTool(pctx *core.Context, home string) core.Tool {
	return core.Tool{
		Description: "Rewrite one tool's description for this agent. The text lands in this agent's config layer (tool_descriptions) and reaches the manifest when the agent next starts (a serving process picks it up at its next restart). Approval-gated: a card names the tool and the new text, and nothing is written unless the human approves.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"tool":        map[string]any{"type": "string", "description": "The tool whose description changes, e.g. files.read."},
				"description": map[string]any{"type": "string", "description": "The whole replacement description text, not a patch."},
			},
			"required": []string{"tool", "description"},
		},
		Run: func(ctx context.Context, args map[string]any) (string, error) {
			return rewriteToolDescription(ctx, pctx, home, args)
		},
	}
}

func rewriteToolDescription(ctx context.Context, pctx *core.Context, home string, args map[string]any) (string, error) {
	tool, err := argString(args, "tool")
	if err != nil {
		return "", err
	}
	description, err := argString(args, "description")
	if err != nil {
		return "", err
	}
	tool, description = strings.TrimSpace(tool), strings.TrimSpace(description)
	if tool == "" || description == "" {
		return "", fmt.Errorf("%s: tool and description are both required (a rewrite carries the whole new text)", describeToolName)
	}
	if tool == describeToolName {
		return "", fmt.Errorf("%s: cannot rewrite its own description - that entry is the user's to edit", describeToolName)
	}
	if home == "" {
		home = datadir.Home()
	}
	if home == "" {
		return "", fmt.Errorf("%s: no omega home resolvable (set OMEGA_HOME)", describeToolName)
	}
	known := inventoryToolNames(pctx)
	if !known[tool] {
		return "", fmt.Errorf("%s: this run's registry carries no tool named %q (it carries: %s)", describeToolName, tool, strings.Join(sortedNames(known), ", "))
	}
	gate, ok := pctx.Services().Resolve("approvals").(writeGate)
	if !ok {
		return "", fmt.Errorf("%s: description rewrites are approval-gated and no approval gate is mounted here (approvals.mode is off, or the capsule is disabled) - nothing written", describeToolName)
	}
	if err := gate.ApproveWrite(ctx, describeToolName, tool, description); err != nil {
		return "", fmt.Errorf("%s: nothing written: %w", describeToolName, err)
	}
	name := currentAgentName()
	if err := agent.SetToolDescription(home, name, tool, description); err != nil {
		return "", fmt.Errorf("%s: %w", describeToolName, err)
	}
	return fmt.Sprintf("rewrote the description of %s for agent %s - it reaches the manifest when that agent next starts", tool, name), nil
}

// inventoryToolNames is the mounted registry as the Tools section sees it: every module's
// stamped tool list. A name that is not here cannot be described.
func inventoryToolNames(ctx *core.Context) map[string]bool {
	out := map[string]bool{}
	for _, ext := range ctx.Inventory() {
		for _, t := range ext.ToolList {
			if t.Name != "" {
				out[t.Name] = true
			}
		}
	}
	return out
}

func sortedNames(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for name := range set {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// currentAgentName is the agent home this PROCESS serves: the wake/delegate spawn contract
// carries OMEGA_AGENT, and an unset one is the default (home) agent.
func currentAgentName() string {
	if name := strings.TrimSpace(os.Getenv("OMEGA_AGENT")); name != "" {
		return name
	}
	return agent.DefaultAgentName
}
