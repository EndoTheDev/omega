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
	return gate, nil
}
