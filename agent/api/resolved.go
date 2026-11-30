package api

// GET /config/resolved: the machine's effective config truth, rendered read-only - the
// post-normalize pick, the masked stack and the seat words beside the raw file's hash, so
// normalize-vs-written drift is one screen instead of a code read. There is no write half.

import (
	"net/http"
)

// resolvedReader is the channel's own face on the host's resolved-config read, riding the
// settings implementation: a host without it answers 501, the instances face's floor.
type resolvedReader interface {
	ResolvedConfig() (*ResolvedConfig, error)
}

// ResolvedConfig is GET /config/resolved's body.
type ResolvedConfig struct {
	ConfigPath string `json:"config_path"`
	// Serving is provider.serving verbatim: a row NAME, "" when nothing is picked.
	Serving string `json:"serving"`
	// ServingRow is the row the pick names; null when the pick names no row (removed or
	// renamed away, or an empty stack) - the run then fails loudly, never a fallback.
	ServingRow   *ResolvedProviderRow  `json:"serving_row"`
	ProviderRows []ResolvedProviderRow `json:"provider_rows"`
	// The per-subsystem model slots, as the config resolves them.
	Seats []ResolvedSeat `json:"seats"`
	// EffectiveHash is sha256 of the normalized config re-serialized (the bytes one save
	// writes); RawHash is sha256 of config.yaml as it sits on disk. Equal hashes mean the
	// file IS what the machine serves; a difference is normalization or a hand edit.
	EffectiveHash string `json:"effective_hash"`
	RawHash       string `json:"raw_hash"`
}

// ResolvedProviderRow is one provider stack row. The api key never rides the wire: only
// the mask shape, and only when a key is configured.
type ResolvedProviderRow struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	Host       string `json:"host"`
	APIKeyMask string `json:"api_key_mask"`
	Serving    bool   `json:"serving"`
}

// ResolvedSeat is one model slot. Model is the configured word: "" and "default" are
// resolution states the surface renders as words, never as an invented model name.
type ResolvedSeat struct {
	Seat  string `json:"seat"`
	Key   string `json:"key"`
	Model string `json:"model"`
}

// handleConfigResolved serves GET /config/resolved.
func (s *Server) handleConfigResolved(w http.ResponseWriter, r *http.Request) {
	if !getOnly(w, r) {
		return
	}
	reader, ok := s.settings.(resolvedReader)
	if !ok {
		http.Error(w, "resolved config not configured", http.StatusNotImplemented)
		return
	}
	payload, err := reader.ResolvedConfig()
	if err != nil {
		http.Error(w, "load resolved config: "+err.Error(), http.StatusInternalServerError)
		return
	}
	writeSettingsJSON(w, payload)
}
