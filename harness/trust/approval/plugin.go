package approval

import (
	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// Mount registers the approval guard - one PART of the trust module, not a module of its
// own. The trust plugin calls it from its MountWithAPI, so every registration lands on the
// trust tenant and the module switch that cuts trust cuts the guard with it.
func Mount(ctx *core.Context, api *agent.ExtensionAPI, cfg Config) (*Gate, error) {
	if cfg.NormalizedMode() == ModeOff {
		return nil, nil // the documented floor: no gate, tools run unchanged
	}
	// One hub per Context is the single-answer race; the resolve is lazy so the cards
	// mount may land after this one inside the same plugin.
	verdicts := func() verdictHub {
		h, _ := ctx.Services().Resolve("verdicts").(verdictHub)
		return h
	}
	notes := func() finishedThings {
		n, _ := ctx.Services().Resolve("notifications").(finishedThings)
		return n
	}
	gate := NewGate(cfg, verdicts, notes, seam[agent.LoggerProvider](ctx, "logger"))
	if err := api.Offer("approvals", gate); err != nil {
		return nil, err
	}
	if err := api.RegisterPromptSectioner(approvalSectioner{}); err != nil {
		return nil, err
	}
	return gate, nil
}

const promptSectionOrder = core.PartApprovalRule // core's fixed list seats it after the verdict cards

type approvalSectioner struct{}

// PromptSections tells the agent (both origins) how the gate behaves: which commands
// flag, what an escalation looks like in its context, and that an escalated command
// never executed. The section is prose about shell.run, so it renders only while shell.run
// is on the wire - a session whose fold switched the shell off has nothing to gate and
// must not be told it does.
func (approvalSectioner) PromptSections(opts core.PromptBuildOptions) []core.PromptSection {
	if !opts.ToolEnabled("shell.run") {
		return nil
	}
	body := "- approval gate: shell commands with write, network or system effects pass an approval check before they run. Read-only and inspecting commands are unaffected.\n" +
		"- In smart mode a decision model reviews flagged commands: APPROVE/DENY decide automatically, ESCALATE rises as a verdict card (interactive) or a tool error + notification (cron runs). A DENY or escalation means the command never executed - do not retry the identical command expecting a different answer; change it, or ask the user.\n" +
		"- In manual mode every flagged command asks you to approve via a card. Keep ordinary operations in files tools and routine commands; batch related shell work into fewer commands.\n"
	return []core.PromptSection{{Name: "approval rule", Title: "Approval Gate", Body: body, Order: promptSectionOrder}}
}
