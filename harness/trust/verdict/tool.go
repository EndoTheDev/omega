package verdict

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

type verdictToolProvider struct {
	hub cardHub
}

func (p *verdictToolProvider) Tools() map[string]core.Tool {
	return map[string]core.Tool{
		"verdict.request": {
			Description: description(p.hub),
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"title":      map[string]any{"type": "string", "description": "Short question header, one line (required)."},
					"body":       map[string]any{"type": "string", "description": "Optional context: one or two lines explaining what the answer decides."},
					"options":    map[string]any{"type": "array", "items": map[string]any{"type": "object", "properties": map[string]any{"label": map[string]any{"type": "string", "description": "The row's pick label."}, "description": map[string]any{"type": "string", "description": "Optional one-line explanation, rendered under the label."}}, "required": []string{"label"}}, "description": "Labeled pick list, one row per option. Empty (with allow_text) for an open question. Approval is the 2-option case."},
					"multi":      map[string]any{"type": "boolean", "description": "Allow selecting several options; every selected index comes back in the answer. Defaults false."},
					"allow_text": map[string]any{"type": "boolean", "description": "Also offer a type-your-own-answer row. Accepts a typed answer on top of the options, or alone for an open question. Defaults false."},
					"timeout_s":  map[string]any{"type": "integer", "description": "Per-card override of the configured auto-verdict timer, in seconds. The safe answer (deny / no pick) fires on expiry and the run is told the card expired."},
				},
				"required": []string{"title"},
			},
			Run: p.run,
		},
	}
}

// holdWords states the wait a card really gets: the configured timer's number, or that
// no timer is set and the card waits for a human. The expiry clause was the one truth the
// prompt's section carried alone; the description carries it now, read from the live hub
// at the moment the model decides to ask.
func holdWords(h cardHub) string {
	if h == nil {
		return "until they answer or the run is cancelled"
	}
	if d := h.Timeout(); d > 0 {
		return "until they answer, the card expires (" + timerWords(d) + " default), or the run is cancelled"
	}
	return "until they answer or the run is cancelled (no timer is set: the card waits for a human)"
}

// description is the verdict.request tool's own contract: when to ask, the kinds of card,
// the wait, and the answer shapes. The model reads it with the tool, at the moment of use.
func description(h cardHub) string {
	return "Pause the conversation and present a choice card when a decision materially affects the user - " +
		"ask when you cannot proceed without them, and decide autonomously for everything else. " +
		"Cards: approval (two options, \"yes\" / \"no\"), a pick between options, a multi-select (multi), or free text (allow_text). " +
		"Prefer concrete options over open questions; give each option a one-line description when the choice needs explaining. " +
		"The call BLOCKS the turn " + holdWords(h) + ". " +
		"Never call this from a cron or delegated run; it only works in interactive turns. " +
		"Returns the verdict as JSON: {verdict:\"answer\",option,option_index} | {verdict:\"answer\",options,option_indexes} when multi | {verdict:\"skip\"} | {verdict:\"expired\"}. Act on it through your normal tools; the card itself executes nothing."
}

// timerWords renders the configured timer for prose: whole minutes read as minutes,
// anything else as seconds.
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

// minTimeout floors a per-card override so a model error (0 or tiny)
// does not instantly expire a card the user never saw.
const minTimeout = 5

// run executes verdict.request. A block here pauses the whole agent turn - the webui
// stream idles until the user answers, exactly the design's hard pause.
func (p *verdictToolProvider) run(ctx context.Context, args map[string]any) (string, error) {
	if p.hub == nil {
		return "", fmt.Errorf("verdict: the verdicts seam is not mounted on this host")
	}
	return p.runRequest(ctx, args)
}

func (p *verdictToolProvider) runRequest(ctx context.Context, args map[string]any) (string, error) {
	// Issuer gate: cron fires and delegate subagents never hard-pause.
	switch core.RunOriginFromContext(ctx) {
	case originScheduled, originSubagent, originKanban, originSubagentChild, originAgent:
		return "", fmt.Errorf("verdict is not available in background turns (origin %q) - decide without the user or surface the question in the transcript",
			core.RunOriginFromContext(ctx))
	}

	title, _ := args["title"].(string)
	title = strings.TrimSpace(title)
	if title == "" {
		return "", fmt.Errorf("verdict: title is required")
	}
	body, _ := args["body"].(string)
	options := argOptions(args, "options")
	multi, _ := args["multi"].(bool)
	allowText, _ := args["allow_text"].(bool)
	timeoutS := 0
	if v, ok := args["timeout_s"].(float64); ok {
		timeoutS = int(v)
	}
	if timeoutS > 0 && timeoutS < minTimeout {
		timeoutS = minTimeout
	}

	// A pure pick list must have at least one option.
	if len(options) == 0 && !allowText {
		return "", fmt.Errorf("verdict: a card needs at least one option or allow_text=true")
	}

	card := core.QuestionPrompt{
		SessionID: agent.SessionIDFromContext(ctx),
		// The durable link: the resume run executes this same call, and the hub joins the
		// card the human already saw instead of asking a second time.
		CallID:    core.ToolCallIDFromContext(ctx),
		Kind:      core.QuestionKindVerdict,
		Title:     title,
		Body:      body,
		Options:   options,
		Multi:     multi,
		AllowText: allowText,
		TimeoutS:  timeoutS,
	}
	verdict, err := p.hub.Ask(ctx, card)
	if err != nil {
		return "", fmt.Errorf("verdict: %w", err)
	}
	return resultMap(verdict), nil
}

func argOptions(args map[string]any, key string) []core.QuestionOption {
	raw, ok := args[key].([]any)
	if !ok {
		return nil
	}
	out := make([]core.QuestionOption, 0, len(raw))
	for _, v := range raw {
		switch o := v.(type) {
		case string:
			if s := strings.TrimSpace(o); s != "" {
				out = append(out, core.QuestionOption{Label: s})
			}
		case map[string]any:
			label, _ := o["label"].(string)
			label = strings.TrimSpace(label)
			if label == "" {
				continue
			}
			desc, _ := o["description"].(string)
			out = append(out, core.QuestionOption{Label: label, Description: strings.TrimSpace(desc)})
		}
	}
	return out
}
