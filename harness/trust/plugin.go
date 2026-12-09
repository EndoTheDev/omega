package trust

import (
	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/trust/approval"
	"github.com/EndoTheDev/omega/harness/trust/verdict"
)

// Plugin is the trust module: one switch over three parts - the gate (per-folder levels
// and the AGENTS.md context), the approval guard (risky shell commands) and the verdict
// cards (the human picks an answer).
type Plugin struct {
	hub *verdict.Hub
}

func NewPlugin() *Plugin { return &Plugin{} }

func (p *Plugin) Name() string { return "trust" }

// Description implements agent.Describer.
func (p *Plugin) Description() string {
	return "trust: what the agent may do without asking, what it must ask about, and how it asks you - trust levels, the approval guard, verdict cards"
}

// ConfigKey names the config section this plugin reads from ctx.Configs.
func (p *Plugin) ConfigKey() string { return "trust" }

// Provides: the gate seam plus the two capsule-service seams the parts offer (approvals,
// verdicts), and the tools/prompt sections the cards and the guard ship.
func (p *Plugin) Provides() []string {
	return []string{"trust", "approvals", "verdicts", "tools", "prompt_sections"}
}

// Requires store and logger: the verdict hub captures both at mount.
func (p *Plugin) Requires() []string { return []string{"store", "logger"} }

// MountWithAPI registers the module's whole surface in one switch: the trust seam the
// host's entry paths read (ResolveContext gates the AGENTS.md project context, State feeds
// the webui status bar), the verdict hub with its tool, command, REST routes and prompt
// section, and the approval guard with its gate seam and prompt section. Off, none of it
// exists - and the shell family declares the module as its gate, so no acting tool is
// offered either.
func (p *Plugin) MountWithAPI(ctx *core.Context, api *agent.ExtensionAPI) error {
	cfg, ok := ctx.Configs["trust"].(Config)
	if !ok {
		cfg = Default()
	}
	if err := api.Offer("trust", NewProviderAt(cfg.Home, cfg.LevelsFile)); err != nil {
		return err
	}
	hub, err := verdict.Mount(ctx, api, cfg.Verdict)
	if err != nil {
		return err
	}
	p.hub = hub
	if _, err := approval.Mount(ctx, api, cfg.Approval); err != nil {
		return err
	}
	return nil
}

// Toggleable marks this capsule (the config.yaml disabled: list may name it).
func (p *Plugin) Toggleable() bool { return true }
