package api

import (
	"net/http"
	"strings"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// sessionContextInfo is one GET /sessions/{id}/context answer: the numbers the status
// bar's context piece and the model-switch dialog decide on - the live context estimate
// of the session's ACTIVE PATH wire, the window of the model a pick would switch TO, and
// the active path's latest completed run. The estimate is agent.EstimateTokens over
// agent.DeriveWire, the same pair the compaction machinery budgets with, so the dialog
// can never quote a number the compactor disagrees with.
type sessionContextInfo struct {
	Tokens int `json:"tokens"`
	// RunTokens is the ACTIVE branch's latest completed run: that run's own
	// provider-reported prompt plus completion, read off the newest stamped assistant
	// record on the active path. No estimate lands here. 0 means no stamped run answers
	// this path (a session whose runs predate the stamp); the client falls back to Tokens.
	RunTokens int `json:"run_tokens"`
	// Calls is how many provider calls the active path's stamped assistant records hold:
	// every record carrying a provider report is one call, so a tool-using run contributes
	// one per round. The hover's call count rides it; 0 means no record on the path
	// carries a report.
	Calls         int    `json:"calls"`
	ContextWindow int    `json:"context_window"`
	Model         string `json:"model,omitempty"`
}

// stampedUsage walks a path from its tail and answers the newest stamped assistant's
// provider-reported usage - the closing call's report of the latest run. The walk is
// what follows a variant switch: the ACTIVE sibling's own record answers, never the
// retry that lost the selection. Zero and zero means no record on the path carries a
// report (runs that predate the stamp).
func stampedUsage(msgs []core.Message) (prompt, completion int) {
	for i := len(msgs) - 1; i >= 0; i-- {
		if a, ok := msgs[i].(core.Assistant); ok && (a.PromptTokens > 0 || a.CompletionTokens > 0) {
			return a.PromptTokens, a.CompletionTokens
		}
	}
	return 0, 0
}

// stampedCalls counts the provider calls the ACTIVE path's reports came from: an
// assistant record carrying a prompt or completion report is one call. A tool-using run
// writes one record per call, so the count is the run's calls, not its turns. A call
// that persisted no record (a stream error, or a retried-away sibling) is not counted -
// the count names the reports the conversation actually holds.
func stampedCalls(msgs []core.Message) int {
	calls := 0
	for _, msg := range msgs {
		if a, ok := msg.(core.Assistant); ok && (a.PromptTokens > 0 || a.CompletionTokens > 0) {
			calls++
		}
	}
	return calls
}

// pathMessages maps a stored path onto its message payloads for stampedUsage.
func pathMessages(path []core.StoredMessage) []core.Message {
	msgs := make([]core.Message, len(path))
	for i, row := range path {
		msgs[i] = row.Message
	}
	return msgs
}

// contextWindowFor resolves one model slot to its provider's context window, probing once
// per slot per process (the same cache /models reads). A provider that cannot report a
// window answers 0 here; callers apply the DefaultContextWindow floor.
func (s *Server) contextWindowFor(slot string) int {
	slot = strings.TrimSpace(slot)
	if slot == "" || s.agent == nil {
		return 0
	}
	s.ctxMu.Lock()
	if window, cached := s.ctxWindow[slot]; cached {
		s.ctxMu.Unlock()
		return window
	}
	s.ctxMu.Unlock()
	prov := s.agent.Provider()
	window := 0
	if prov != nil {
		p, model := agent.ResolveModelSlot(prov, slot)
		if model != "" {
			p = p.WithModel(model)
		}
		if info, err := p.ModelInfo(); err == nil {
			window = info.ContextWindow
		}
	}
	s.ctxMu.Lock()
	s.ctxWindow[slot] = window
	s.ctxMu.Unlock()
	return window
}

// handleSessionContext serves GET /sessions/{id}/context?model=<slot>. The model query
// is the PICK's target slot; absent, the session's own pin (then the daemon's model)
// answers. A switch to a window smaller than tokens is the dialog's trigger - the
// arithmetic lives in the client (modelSwitch.ts) so the rule is pinned by unit tests.
func (s *Server) handleSessionContext(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	id := r.PathValue("id")
	if id == "" {
		http.Error(w, "missing session id", http.StatusBadRequest)
		return
	}
	slot := strings.TrimSpace(r.URL.Query().Get("model"))
	var wire []core.Message
	if isEphemeralID(id) {
		wire = s.eph.history(id)
		if wire == nil {
			http.Error(w, "ephemeral session not found: expired or restarted", http.StatusNotFound)
			return
		}
	} else {
		store := s.Store()
		if store == nil {
			s.storeOffRefusal(w)
			return
		}
		row, err := store.GetSession(r.Context(), id)
		if err != nil {
			http.Error(w, "session not found: "+err.Error(), http.StatusNotFound)
			return
		}
		if slot == "" {
			slot = row.Model
		}
		view, err := store.GetActiveView(r.Context(), id)
		if err != nil {
			http.Error(w, "load history: "+err.Error(), http.StatusInternalServerError)
			return
		}
		blocks, err := s.contextBlocks(r.Context(), id)
		if err != nil {
			http.Error(w, "load context blocks: "+err.Error(), http.StatusInternalServerError)
			return
		}
		wire = agent.DeriveWire(view.Path, blocks, row)
	}
	if slot == "" && s.agent != nil {
		slot = s.agent.ModelName()
	}
	window := s.contextWindowFor(slot)
	if window <= 0 {
		window = agent.DefaultContextWindow
	}
	runPrompt, runCompletion := stampedUsage(wire)
	writeJSON(w, http.StatusOK, sessionContextInfo{
		Tokens:        agent.EstimateTokens(wire),
		RunTokens:     runPrompt + runCompletion,
		Calls:         stampedCalls(wire),
		ContextWindow: window,
		Model:         slot,
	})
}
