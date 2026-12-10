package api

import (
	"encoding/json"
	"net/http"
	"sort"
	"time"

	"github.com/EndoTheDev/omega/core"
)

// The module-toggle surface. A host without the seam (nil modules) answers
// 501 so the pane can hide the list.

// alwaysOnModules is the always-on tier. Those modules are what the process cannot
// serve without - the server that answers this very request, the loop, the provider, the
// logger, the system prompt builder and the finished-things store (the dock's
// Notifications chip, the approval gate and cron all read it, and cron cannot mount
// without it) - so the toggle endpoint refuses them AT THE SEAM.
// The refusal is the guard; the UI's non-toggleable row only mirrors it. (The frontend
// reads the tier off the introspection's toggleable flag; it never carries a second copy
// of this list.) agent.AlwaysOnAgentModules is the same tier under the agent's names; a
// test pins the two sets equal.
var alwaysOnModules = map[string]bool{
	"server":        true,
	"agent-loop":    true,
	"provider":      true,
	"observability": true,
	"notifications": true,
	"prompt":        true,
}

// orderModules is the ONE module-list order: the always-on rows first, then the
// switchable rows, each block name-ascending by code point (< on the name). The mark is
// the wire's toggleable flag - the same flag the settings row reads - so the payload
// order and the pane's row order cannot diverge. A new module needs no list edit here.
func orderModules(mods []core.ModuleStatus) []core.ModuleStatus {
	out := append([]core.ModuleStatus(nil), mods...)
	sort.SliceStable(out, func(i, j int) bool {
		ai, aj := !out[i].Toggleable, !out[j].Toggleable
		if ai != aj {
			return ai
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// handleModules serves GET.
func (s *Server) handleModules(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.ModuleToggles() == nil {
		http.Error(w, "module toggles not configured", http.StatusNotImplemented)
		return
	}
	mods := orderModules(s.ModuleToggles().Modules())
	payload := &modulesPayload{Modules: mods, Refusals: refusalsTail(s.ModuleToggles())}
	writeSettingsJSON(w, payload)
}

// modulesPayload is the GET /modules wire shape.
type modulesPayload struct {
	Modules  []core.ModuleStatus `json:"modules"`
	Refusals []refusalRow        `json:"refusals,omitempty"`
}

// refusalRow is one ledger entry on the wire.
type refusalRow struct {
	Module    string `json:"module"`
	Predicate string `json:"predicate"`
	Err       string `json:"err"`
	At        string `json:"at"`
}

// refusalsTail renders the last 20 ledger entries, newest last.
func refusalsTail(sink core.ModuleToggles) []refusalRow {
	entries := sink.Refusals()
	if len(entries) == 0 {
		return nil
	}
	if len(entries) > 20 {
		entries = entries[len(entries)-20:]
	}
	out := make([]refusalRow, 0, len(entries))
	for _, e := range entries {
		msg := ""
		if e.Err != nil {
			msg = e.Err.Error()
		}
		out = append(out, refusalRow{Module: e.Module, Predicate: e.Predicate, Err: msg, At: e.At.Format(time.RFC3339)})
	}
	return out
}

// handleModuleToggle applies PUT /modules/{name}.
func (s *Server) handleModuleToggle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.ModuleToggles() == nil {
		http.Error(w, "module toggles not configured", http.StatusNotImplemented)
		return
	}
	name := r.PathValue("name")
	if name == "" {
		http.Error(w, "missing module name", http.StatusBadRequest)
		return
	}
	// the load-bearing tier is locked here, not in the UI.
	if alwaysOnModules[name] {
		http.Error(w, "module "+name+" is always on", http.StatusBadRequest)
		return
	}
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&body); err != nil {
		http.Error(w, "invalid request: "+err.Error(), http.StatusBadRequest)
		return
	}
	if body.Enabled == nil {
		http.Error(w, "invalid request: enabled is required", http.StatusBadRequest)
		return
	}
	if err := s.ModuleToggles().Toggle(r.Context(), name, *body.Enabled); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeSettingsJSON(w, &modulesPayload{Modules: orderModules(s.ModuleToggles().Modules()), Refusals: refusalsTail(s.ModuleToggles())})
}
