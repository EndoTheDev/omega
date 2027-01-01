package verdict

import (
	"net/http"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// Config is the host's verdicts section: the auto-verdict timer. TimeoutSeconds 0 is NO
// TIMER - the card never expires, it waits for a human.
type Config struct {
	TimeoutSeconds int
}

// Mount registers the verdict cards - one PART of the trust module: the verdicts offer,
// the blocking verdict.request tool, the /verdict command, the /verdicts REST routes and
// the prompt section. The hub it returns is built once and shared by all of them, so it
// is still the single-answer race.
func Mount(ctx *core.Context, api *agent.ExtensionAPI, cfg Config) (*Hub, error) {
	hub := NewHub(seam[agent.StoreProvider](ctx, "store"), seam[agent.LoggerProvider](ctx, "logger"))
	// The configured timer lands before anything can issue a card. Zero is a real setting:
	// no timer, the card waits for a human.
	hub.SetDeadline(time.Duration(cfg.TimeoutSeconds) * time.Second)
	routes := newRoutes(hub)
	if err := api.Offer("verdicts", hub); err != nil {
		return nil, err
	}
	// The answer surface is the capsule's REST face: the pending listing and the
	// answering POST mount and die with the hub.
	for _, r := range []struct {
		pattern string
		h       func(http.ResponseWriter, *http.Request)
	}{
		{"/verdicts", routes.handleVerdicts},
		{"/sessions/{id}/verdicts", routes.handleVerdicts},
	} {
		if err := api.RegisterRoute(r.pattern, r.h); err != nil {
			return nil, err
		}
	}
	// The tool rides the built-in vocabulary rail: its model-facing name stays
	// verdict.request (the prompt, the transcripts and the fold all address it), while the
	// offering module is trust - the /tool-registry row the switch reads is trust's.
	for name, tool := range (&verdictToolProvider{hub: hub}).Tools() {
		if err := api.RegisterBuiltinTool(name, tool); err != nil {
			return nil, err
		}
	}
	if err := api.RegisterCommand("/verdict",
		"list pending verdict cards / answer one: /verdict <N> <num|1,3|y|n|skip|text>",
		[]string{}, verdictHandler(hub)); err != nil {
		return nil, err
	}
	return hub, nil
}
