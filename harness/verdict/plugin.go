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

// Plugin mounts the verdicts seam and its surfaces. The hub is built once and shared by the
// tool (the blocking Ask), the HTTP channel (the answer POSTs) and the /verdict command -
// that one object is the single-answer race.
type Plugin struct {
	hub    *Hub
	routes *Routes
}

var _ agent.Plugin = (*Plugin)(nil)

func (p *Plugin) Name() string { return "verdict" }

func (p *Plugin) Description() string {
	return "verdict cards: the request action hard-pauses a turn until the user answers by click or type"
}

func (p *Plugin) ConfigKey() string { return "verdicts" }

// Provides: verdicts (exclusive) plus the tools and prompt sections this capsule ships.
// Requires store and logger (the hub captures the logger offer at Mount).
func (p *Plugin) Provides() []string { return []string{"verdicts", "tools", "prompt_sections"} }
func (p *Plugin) Requires() []string { return []string{"store", "logger"} }

// MountWithAPI builds the hub from the seams the mount reads in place. Capsule posture:
// this registration is the module's whole surface - the seam, the blocking verdict tool,
// the /verdict command, the /verdicts REST routes and the prompt section. The CLI loop's
// busy-time answer path reads the same seam and is nil-guarded: no mount, no answering.
func (p *Plugin) MountWithAPI(ctx *core.Context, api *agent.ExtensionAPI) error {
	p.hub = NewHub(seam[agent.StoreProvider](ctx, "store"), seam[agent.LoggerProvider](ctx, "logger"))
	// The configured timer lands before anything can issue a card. An absent section (a
	// host that routes none) keeps the hub's own default.
	if cfg, ok := ctx.Configs["verdicts"].(Config); ok {
		p.hub.SetDeadline(time.Duration(cfg.TimeoutSeconds) * time.Second)
	}
	p.routes = newRoutes(p.hub)
	if err := api.Offer("verdicts", p.hub); err != nil {
		return err
	}
	// The answer surface is the capsule's REST face: the pending listing and the
	// answering POST mount and die with the hub.
	for _, r := range []struct {
		pattern string
		h       func(http.ResponseWriter, *http.Request)
	}{
		{"/verdicts", p.routes.handleVerdicts},
		{"/sessions/{id}/verdicts", p.routes.handleVerdicts},
	} {
		if err := api.RegisterRoute(r.pattern, r.h); err != nil {
			return err
		}
	}
	for name, tool := range (&verdictToolProvider{hub: p.hub}).Tools() {
		if err := api.RegisterTool(name, tool); err != nil {
			return err
		}
	}
	if err := api.RegisterCommand("/verdict",
		"list pending verdict cards / answer one: /verdict <N> <num|1,3|y|n|skip|text>",
		[]string{}, verdictHandler(p)); err != nil {
		return err
	}
	return api.RegisterPromptSectioner(p)
}

func NewPlugin() *Plugin { return &Plugin{} }

const promptSectionOrder = 35 // after memory (10), skills (20), tools (30)

// PromptSections renders the model guidance for the verdict tool: when to ask (the
// agent decides, no gate or config) and the block/answer contract. The contract is the
// verdict.request tool's, so it renders only while that tool is on the wire.
func (p *Plugin) PromptSections(opts core.PromptBuildOptions) []core.PromptSection {
	if !opts.ToolEnabled("verdict.request") {
		return nil
	}
	// The expiry clause is the LIVE timer's truth: with no timer configured the card
	// never expires, and the guidance must not promise an auto-verdict that will not fire.
	hold := "until they answer or the run is cancelled (no timer is set: the card waits for a human)"
	if p.hub != nil {
		if d := p.hub.Timeout(); d > 0 {
			hold = fmt.Sprintf("until they answer, the card expires (%s default), or the run is cancelled", timerWords(d))
		}
	}
	body := "- verdict: ask the user when a decision materially affects them and you cannot proceed without their input - approval (two options, \"yes\" / \"no\"), a pick between options, a multi-select, or free text (allow_text). It BLOCKS the turn " + hold + " - so ask only when you cannot proceed without them, and decide autonomously for everything else.\n- Prefer concrete options over open questions; give each option a one-line description when the choice needs explaining. Options render as a list, one per row.\n- The verdict returns as JSON: {verdict:\"answer\",option,option_index} | {verdict:\"answer\",options,option_indexes} (multi) | {verdict:\"skip\"} | {verdict:\"expired\"}. Act on it through your normal tools; the card itself executes nothing.\n"
	return []core.PromptSection{
		{Title: "Verdict Cards", Body: body, Order: promptSectionOrder},
	}
}

func (p *Plugin) Toggleable() bool { return true }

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
