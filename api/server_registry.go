package api

// server_registry.go: the registry-browser toggle surface. A host without the
// seam (nil) answers 501 so the tabs can hide their toggles.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// disabledLists is the /disabled wire shape: always three lists - a namespace with no
// entries is [] on the wire, never absent or null.
type disabledLists struct {
	Skills []string `json:"skills"`
	Tools  []string `json:"tools"`
	Agents []string `json:"agents"`
}

// handleDisabled serves GET /disabled.
func (s *Server) handleDisabled(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.Registries() == nil {
		http.Error(w, "registry toggles not configured", http.StatusNotImplemented)
		return
	}
	writeSettingsJSON(w, disabledPayload(s.Registries().Disabled()))
}

// handleDisabledSkills PUTs one disabled.skills entry.
func (s *Server) handleDisabledSkills(w http.ResponseWriter, r *http.Request) {
	s.handleDisabledToggle(w, r, s.Registries().ToggleSkill)
}

// handleDisabledTools PUTs one disabled.tools entry. The seam carries
// the built-in-wins merge law: a built-in tool cannot be disabled and
// names no seat - the request errors instead of writing a dead key.
func (s *Server) handleDisabledTools(w http.ResponseWriter, r *http.Request) {
	s.handleDisabledToggle(w, r, s.Registries().ToggleTool)
}

// handleDisabledAgents PUTs one disabled.agents entry (the soft toggle. The DEFAULT
// agent's refusal is seated HERE, in the handler, ahead of the seam - a curl must hit
// the same wall the UI's locked pill renders, and the fold stays untouched.
func (s *Server) handleDisabledAgents(w http.ResponseWriter, r *http.Request) {
	s.handleDisabledToggle(w, r, guardDefaultAgent(s.Registries()))
}

// guardDefaultAgent wraps the agents toggle seam with the locked default agent: the
// disable direction never reaches the seam.
func guardDefaultAgent(rt core.RegistryToggles) func(name string, enabled bool) error {
	return func(name string, enabled bool) error {
		if !enabled && name == agent.DefaultAgentName {
			return fmt.Errorf("agents toggle refused: the default agent cannot be disabled - it must always be on")
		}
		return rt.ToggleAgent(name, enabled)
	}
}

// handleDisabledToggle is the one PUT body all three namespaces share.
func (s *Server) handleDisabledToggle(w http.ResponseWriter, r *http.Request, toggle func(name string, enabled bool) error) {
	if r.Method != http.MethodPut {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.Registries() == nil {
		http.Error(w, "registry toggles not configured", http.StatusNotImplemented)
		return
	}
	var req struct {
		Name    string `json:"name"`
		Enabled bool   `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request: "+err.Error(), http.StatusBadRequest)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		http.Error(w, "invalid request: name is required", http.StatusBadRequest)
		return
	}
	if err := toggle(req.Name, req.Enabled); err != nil {
		http.Error(w, err.Error(), statusForToggleRefusal(err))
		return
	}
	if s.Agent() != nil {
		s.Agent().SetDisabledTools(s.Registries().Disabled().Tools)
	}
	writeSettingsJSON(w, disabledPayload(s.Registries().Disabled()))
}

// disabledPayload renders the wire shape: nil lists become [], and each list rides
// name-ascending by code point - the registry panels render these in wire order, and the
// fold behind them is a set with no order of its own.
func disabledPayload(out core.DisabledNames) disabledLists {
	return disabledLists{Skills: sortedNames(out.Skills), Tools: sortedNames(out.Tools), Agents: sortedNames(out.Agents)}
}

// sortedNames is the list's one order, and never lets null ride the wire: a nil list is [].
func sortedNames(names []string) []string {
	out := append([]string{}, names...)
	sort.Strings(out)
	return out
}

// statusForToggleRefusal maps a toggle error to its status: unknown
// registry entries answer 404 (loud refusal - a silently persisted
// unknown name is invisible forever), everything else 409.
func statusForToggleRefusal(err error) int {
	var unknown interface{ Unknown() bool }
	if errors.As(err, &unknown) && unknown.Unknown() {
		return http.StatusNotFound
	}
	return http.StatusConflict
}
