package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// Config-knob surface for the webui settings pane. A host without the seam (nil
// settings) answers 501 so the pane can fall back to its client-side settings only.

// handleSettings dispatches GET (read the schema + values, or one knob by ?key=).
func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		if s.settings == nil {
			http.Error(w, "settings not configured", http.StatusNotImplemented)
			return
		}
		payload, err := s.settings.Schema()
		if err != nil {
			http.Error(w, "load settings: "+err.Error(), http.StatusInternalServerError)
			return
		}
		// One-knob read: ?key=<dotted path> answers the knob object exactly as it rides.
		if key := r.URL.Query().Get("key"); key != "" {
			knob, ok := payload.Knob(key)
			if !ok {
				http.Error(w, "unknown setting: "+key, http.StatusNotFound)
				return
			}
			writeSettingsJSON(w, knob)
			return
		}
		// The SCOPES slice: the settings pane's scope refresh needs the per-agent scopes.
		if r.URL.Query().Get("scopes") == "1" {
			writeSettingsJSON(w, &core.SettingsSchema{
				Groups: []core.SettingsGroup{},
				Scopes: payload.Scopes,
			})
			return
		}
		// The default agent's own values: the home config is its definition layer, and
		// its form reads them from here (the settings page shows no agent value).
		if r.URL.Query().Get("default") == "1" {
			reader, ok := s.settings.(defaultAgentScopeReader)
			if !ok {
				http.Error(w, "default agent scope not configured", http.StatusNotImplemented)
				return
			}
			scope, err := reader.DefaultAgentScope()
			if err != nil {
				http.Error(w, "load default agent: "+err.Error(), http.StatusInternalServerError)
				return
			}
			writeSettingsJSON(w, &core.SettingsSchema{
				Groups: payload.Groups,
				Scopes: []core.SettingsScope{scope},
			})
			return
		}
		writeSettingsJSON(w, payload)
	case http.MethodPut:
		if s.settings == nil {
			http.Error(w, "settings not configured", http.StatusNotImplemented)
			return
		}
		var body struct {
			Values map[string]any `json:"values"`
		}
		dec := json.NewDecoder(r.Body)
		if err := dec.Decode(&body); err != nil {
			http.Error(w, "invalid request: "+err.Error(), http.StatusBadRequest)
			return
		}
		if len(body.Values) == 0 {
			http.Error(w, "invalid request: values is empty", http.StatusBadRequest)
			return
		}
		payload, err := s.settings.Save(body.Values)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeSettingsJSON(w, payload)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// defaultAgentScopeReader is the settings seam's optional face for the default agent's
// own values: the home config is its definition layer, so the seam reads it as a scope
// named default. A host without the face answers 501 (the resolvedReader discipline).
type defaultAgentScopeReader interface {
	DefaultAgentScope() (core.SettingsScope, error)
}

// handleDefaultAgentUpdate serves PUT /agents/default: the default agent's form save.
// Its values ARE the home config, so the save rides the settings seam (Save - the writer
// PUT /settings uses: one value, one write path). The body is the agent form's own diff,
// the same shape PUT /agents/{name} takes for every other agent; each field maps onto
// its home config key. The name is fixed and the agent never deletes (DELETE
// /agents/default stays refused by the agents capsule).
func (s *Server) handleDefaultAgentUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.settings == nil {
		http.Error(w, "settings not configured", http.StatusNotImplemented)
		return
	}
	var req struct {
		Description      *string          `json:"description"`
		ProviderInstance *string          `json:"provider_instance"`
		ModelName        *string          `json:"model_name"`
		SystemPrompt     *string          `json:"system_prompt"`
		MaxTurns         *int             `json:"max_turns"`
		Mode             *string          `json:"mode"`
		ActingMode       *string          `json:"acting_mode"`
		Toggles          *[]string        `json:"toggles"`
		SkillsAllow      *[]string        `json:"skills_allow"`
		Switches         *map[string]bool `json:"switches"`
		Inherit          *json.RawMessage `json:"inherit"`
		Unset            []string         `json:"unset"`
		ProviderType     *string          `json:"provider_type"`
		Host             *string          `json:"host"`
		APIKey           *string          `json:"api_key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request: "+err.Error(), http.StatusBadRequest)
		return
	}
	for key, value := range map[string]*string{
		"provider_type": req.ProviderType, "host": req.Host, "api_key": req.APIKey,
	} {
		if value != nil {
			http.Error(w, fmt.Sprintf("%s is not an agent field - agent configs are secret-free: provider type, host and api_key are defined once in settings", key), http.StatusBadRequest)
			return
		}
	}
	if req.Inherit != nil {
		http.Error(w, "the default agent is the source - it has no inherit", http.StatusBadRequest)
		return
	}
	if req.Toggles != nil || req.SkillsAllow != nil {
		http.Error(w, "the default agent's tools and skills are the host's modules and skills - change them in settings", http.StatusBadRequest)
		return
	}
	values := map[string]any{}
	if req.Description != nil {
		values["description"] = *req.Description
	}
	if req.ProviderInstance != nil {
		instance := strings.TrimSpace(*req.ProviderInstance)
		if instance == "" {
			instance = agent.DefaultProviderInstance
		}
		values["provider.serving"] = instance
	}
	if req.ModelName != nil {
		values["provider.model_name"] = *req.ModelName
	}
	if req.SystemPrompt != nil {
		// The retired key: the agent's own text lives in soul.md in the omega home. A body
		// that still carries it is refused by name, never silently dropped.
		http.Error(w, "system_prompt was removed: the agent's own text lives in soul.md in the omega home", http.StatusBadRequest)
		return
	}
	if req.MaxTurns != nil {
		values["max_turns"] = *req.MaxTurns
	}
	if req.Mode != nil {
		values["mode"] = *req.Mode
	}
	if req.ActingMode != nil {
		values["acting_mode"] = *req.ActingMode
	}
	if req.Switches != nil {
		values["switches"] = *req.Switches
	}
	for _, key := range req.Unset {
		if key != "max_turns" {
			http.Error(w, fmt.Sprintf("unset %q: the default agent has no layer above it to inherit from", key), http.StatusBadRequest)
			return
		}
		values["max_turns"] = 0 // the main agent's empty turns field is the no-cap value
	}
	if len(values) == 0 {
		http.Error(w, "invalid request: values is empty", http.StatusBadRequest)
		return
	}
	payload, err := s.settings.Save(values)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeSettingsJSON(w, payload)
}

// handleSettingsRaw is the whole-document door beside the knob door.
func (s *Server) handleSettingsRaw(w http.ResponseWriter, r *http.Request) {
	if s.settings == nil {
		http.Error(w, "settings not configured", http.StatusNotImplemented)
		return
	}
	switch r.Method {
	case http.MethodGet:
		text, err := s.settings.Raw()
		if err != nil {
			http.Error(w, "load config: "+err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(text))
	case http.MethodPut:
		// The cap REJECTS, it never truncates: a YAML document cut at a top-level key
		// boundary still parses, so a truncated body can pass Validate and be persisted as a
		// silently PARTIAL config (a JSON body cannot - truncation always breaks the parse,
		// which is why the house truncating reads are safe). Read one byte past the cap to
		// tell "exactly at the cap" from "over it".
		body, err := io.ReadAll(io.LimitReader(r.Body, maxRawConfigBytes+1))
		if err != nil {
			http.Error(w, "invalid request: "+err.Error(), http.StatusBadRequest)
			return
		}
		if len(body) > maxRawConfigBytes {
			http.Error(w, fmt.Sprintf("config document exceeds %d bytes", maxRawConfigBytes), http.StatusRequestEntityTooLarge)
			return
		}
		if len(bytes.TrimSpace(body)) == 0 {
			http.Error(w, "invalid request: body is empty", http.StatusBadRequest)
			return
		}
		payload, err := s.settings.SaveRaw(string(body))
		if err != nil {
			// a document that will not parse or validate is the caller's text, not a server
			// fault: 400 with the host's own sentence, exactly like the knob save
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeSettingsJSON(w, payload)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// maxRawConfigBytes caps the raw-config PUT body.
const maxRawConfigBytes = 1 << 20

// handleSettingsReset restores the config defaults through the host's Settings seam.
// POST because it is a non-idempotent-looking write with no body: the defaults belong
// to the host, so the client never assembles them.
func (s *Server) handleSettingsReset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.settings == nil {
		http.Error(w, "settings not configured", http.StatusNotImplemented)
		return
	}
	payload, err := s.settings.Reset()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeSettingsJSON(w, payload)
}

// writeSettingsJSON emits the schema payload with no-store caching.
func writeSettingsJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(payload)
}
