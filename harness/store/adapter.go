// Package store provides the session persistence seam (agent.StoreProvider).
package store

import (
	"context"
	"fmt"
	"github.com/EndoTheDev/omega/agent"
	"strings"

	"github.com/EndoTheDev/omega/core"
)

type searchToolProvider struct {
	store agent.StoreProvider
}

func (p *searchToolProvider) Tools() map[string]core.Tool {
	return map[string]core.Tool{
		"sessions.search": {
			Description: "Search past session messages by keyword. Returns matching sessions with snippets of the matching content. Snippets are verbatim stored-content excerpts - no highlight markers are inserted (match positions ride structured metadata: the /sessions/search REST shape's matches field, byte offsets) - so a snippet is safe to compare against stored content byte-for-byte.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{
						"type":        "string",
						"description": "Search query (FTS5 syntax: words, phrases, OR, NOT)",
					},
				},
				"required": []string{"query"},
			},
			Run:      p.runSearch,
			ReadOnly: true,
		},
	}
}

func (p *searchToolProvider) runSearch(ctx context.Context, args map[string]any) (string, error) {
	query, _ := args["query"].(string)
	results, err := p.store.SearchMessages(ctx, query)
	if err != nil {
		return "", err
	}
	if len(results) == 0 {
		return "no results", nil
	}
	var out string
	for _, r := range results {
		label := r.SessionID
		if sess, err := p.store.GetSession(ctx, r.SessionID); err == nil && sess.Label != "" {
			label = sess.Label
		}
		out += fmt.Sprintf("[%s] %s\n", label, r.Snippet)
	}
	return out, nil
}

type hygieneToolProvider struct {
	store *Store
	// providerFn is the live provider reader, wired at mount.
	providerFn func() agent.Provider
}

func (p *hygieneToolProvider) provider() agent.Provider {
	if p.providerFn == nil {
		return nil
	}
	return p.providerFn()
}

func (p *hygieneToolProvider) Tools() map[string]core.Tool {
	return map[string]core.Tool{
		"sessions.hygiene": {
			Description: "Run the session hygiene pass: summarize settled sessions that lack a summary " +
				"(one LLM call each, at most 5 per run), prune sessions past the retention window " +
				"(pinned sessions are exempt), and vacuum the SQLite database (WAL checkpoint + " +
				"incremental vacuum). Returns a counts report.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"enum":        []string{"run", "summarize", "prune", "vacuum"},
						"description": "Pass step to run. Default (empty) = run, the whole pass in order.",
					},
				},
			},
			Run: p.runHygiene,
		},
	}
}

func (p *hygieneToolProvider) runHygiene(ctx context.Context, args map[string]any) (string, error) {
	if p.store == nil {
		return "", fmt.Errorf("sessions.hygiene: no store")
	}
	cfg := p.hygiene()
	action, _ := args["action"].(string)
	action = strings.TrimSpace(strings.ToLower(action))
	switch action {
	case "", "run":
		rep, err := p.store.RunHygiene(ctx, p.provider(), cfg)
		if err != nil {
			return formatHygieneReport(rep), err
		}
		return formatHygieneReport(rep) + p.consultLine(cfg), nil
	case "summarize":
		rep, err := p.store.RunSummarizer(ctx, p.provider(), cfg.SummarizerModel, cfg.SummarizeAfterHours)
		if err != nil {
			return formatHygieneReport(rep), err
		}
		return formatHygieneReport(rep) + p.consultLine(cfg), nil
	case "prune":
		ids, err := p.store.PruneSessions(ctx, cfg.RetentionDays)
		if err != nil {
			return "", err
		}
		return formatHygieneReport(HygieneReport{Pruned: len(ids), PrunedIDs: ids}), nil
	case "vacuum":
		beforeDB, beforeWAL := p.store.DBFileSizes()
		if err := p.store.RunVacuum(ctx); err != nil {
			return "", err
		}
		afterDB, afterWAL := p.store.DBFileSizes()
		return fmt.Sprintf("vacuum: db %d -> %d bytes, WAL %d -> %d bytes",
			beforeDB, afterDB, beforeWAL, afterWAL), nil
	default:
		return "", fmt.Errorf("unknown action %q - run | summarize | prune | vacuum", action)
	}
}

func (p *hygieneToolProvider) hygiene() HygieneConfig {
	return p.store.HygieneConfig()
}

func (p *hygieneToolProvider) consultLine(cfg HygieneConfig) string {
	slot := cfg.SummarizerModel
	if slot == "" {
		prov := p.provider()
		if prov != nil {
			slot = prov.ModelName()
		}
	}
	if slot == "" {
		return "\nsummarizer model: (none - no provider mounted)"
	}
	return "\nsummarizer model: " + slot
}

func formatHygieneReport(rep HygieneReport) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "hygiene: %d summarized, %d pending, %d pruned, vacuum %v",
		rep.Summarized, rep.Pending, rep.Pruned, rep.Vacuumed)
	if rep.DBSizeBytes > 0 {
		fmt.Fprintf(&sb, "\ndb: %d bytes, WAL %d bytes", rep.DBSizeBytes, rep.WALSizeBytes)
	}
	for _, id := range rep.PrunedIDs {
		sb.WriteString("\npruned: " + id)
	}
	for _, s := range rep.Skipped {
		sb.WriteString("\nskipped: " + s)
	}
	return sb.String()
}
