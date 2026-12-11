package verdict

import (
	"fmt"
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
	if err := api.RegisterPromptSectioner(&verdictSectioner{hub: hub}); err != nil {
		return nil, err
	}
	return hub, nil
}

const promptSectionOrder = core.PartVerdictCards // core's fixed list seats it after the tools help

type verdictSectioner struct{ hub *Hub }

// PromptSections renders the model guidance for the verdict tool: when to ask (the
// agent decides, no gate or config) and the block/answer contract. The contract is the
// verdict.request tool's, so it renders only while that tool is on the wire.
func (s *verdictSectioner) PromptSections(opts core.PromptBuildOptions) []core.PromptSection {
	if !opts.ToolEnabled("verdict.request") {
		return nil
	}
	// The expiry clause is the LIVE timer's truth: with no timer configured the card
	// never expires, and the guidance must not promise an auto-verdict that will not fire.
	hold := "until they answer or the run is cancelled (no timer is set: the card waits for a human)"
	if s.hub != nil {
		if d := s.hub.Timeout(); d > 0 {
			hold = fmt.Sprintf("until they answer, the card expires (%s default), or the run is cancelled", timerWords(d))
		}
	}
	body := "- verdict: ask the user when a decision materially affects them and you cannot proceed without their input - approval (two options, \"yes\" / \"no\"), a pick between options, a multi-select, or free text (allow_text). It BLOCKS the turn " + hold + " - so ask only when you cannot proceed without them, and decide autonomously for everything else.\n- Prefer concrete options over open questions; give each option a one-line description when the choice needs explaining. Options render as a list, one per row.\n- The verdict returns as JSON: {verdict:\"answer\",option,option_index} | {verdict:\"answer\",options,option_indexes} (multi) | {verdict:\"skip\"} | {verdict:\"expired\"}. Act on it through your normal tools; the card itself executes nothing.\n"
	return []core.PromptSection{
		{Name: "verdict cards", Title: "Verdict Cards", Body: body, Order: promptSectionOrder},
	}
}

// timerWords renders the configured timer for prompt prose: whole minutes read as
// minutes, anything else as seconds.
func timerWords(d time.Duration) string {
	if d >= time.Minute && d%time.Minute == 0 {
		m := int(d / time.Minute)
		if m == 1 {
			return "1 minute"
		}
		return fmt.Sprintf("%d minutes", m)
	}
	s := int(d / time.Second)
	if s == 1 {
		return "1 second"
	}
	return fmt.Sprintf("%d seconds", s)
}
