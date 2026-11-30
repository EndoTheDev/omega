package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// fakeResolved is the settings seam plus the host's read-only resolved face - the shape
// omegaSettings ships (core.Settings + ResolvedConfig).
type fakeResolved struct {
	*fakeSettings
	payload *ResolvedConfig
	err     error
}

func (f *fakeResolved) ResolvedConfig() (*ResolvedConfig, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.payload, nil
}

// resolvedFixture is one stack: two rows, one pick, one secret, both hashes present.
func resolvedFixture() *ResolvedConfig {
	work := ResolvedProviderRow{
		Name: "work", Type: "openai", Host: "http://work:1234", APIKeyMask: "****", Serving: true,
	}
	return &ResolvedConfig{
		ConfigPath:    "/home/config/config.yaml",
		Serving:       "work",
		ServingRow:    &work,
		ProviderRows: []ResolvedProviderRow{
			work,
			{Name: "local", Type: "ollama", Host: "http://localhost:11434"},
		},
		Seats: []ResolvedSeat{
			{Seat: "main", Key: "provider.model_name", Model: "gpt-5"},
			{Seat: "compaction", Key: "provider.compaction_model", Model: ""},
		},
		EffectiveHash: strings.Repeat("a", 64),
		RawHash:       strings.Repeat("b", 64),
	}
}

// TestConfigResolvedPinsThePayloadShape: the serving pick, the stack rows with the key
// masked (never the key), the seats, and both hashes ride the wire - and no method but
// GET reaches the surface.
func TestConfigResolvedPinsThePayloadShape(t *testing.T) {
	ts := settingsServer(&fakeResolved{fakeSettings: &fakeSettings{}, payload: resolvedFixture()})
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/config/resolved")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	var raw json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		t.Fatalf("decode: %v", err)
	}
	var body struct {
		ConfigPath  string `json:"config_path"`
		Serving     string `json:"serving"`
		ServingRow  *struct {
			Name       string `json:"name"`
			Type       string `json:"type"`
			Host       string `json:"host"`
			APIKeyMask string `json:"api_key_mask"`
			Serving    bool   `json:"serving"`
		} `json:"serving_row"`
		ProviderRows []struct {
			Name       string `json:"name"`
			APIKeyMask string `json:"api_key_mask"`
			Serving    bool   `json:"serving"`
		} `json:"provider_rows"`
		Seats         []struct{ Seat, Key, Model string } `json:"seats"`
		EffectiveHash string                              `json:"effective_hash"`
		RawHash       string                              `json:"raw_hash"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if body.Serving != "work" {
		t.Errorf("serving = %q, want the pick \"work\"", body.Serving)
	}
	if body.ServingRow == nil || body.ServingRow.Name != "work" || body.ServingRow.Host != "http://work:1234" {
		t.Errorf("serving_row = %+v, want the work row's name and host", body.ServingRow)
	}
	if len(body.ProviderRows) != 2 {
		t.Fatalf("provider_rows = %d, want 2", len(body.ProviderRows))
	}
	if body.ProviderRows[0].APIKeyMask != "****" {
		t.Errorf("work api_key_mask = %q, want the mask shape", body.ProviderRows[0].APIKeyMask)
	}
	if body.ProviderRows[1].APIKeyMask != "" {
		t.Errorf("local api_key_mask = %q, want empty (no key configured)", body.ProviderRows[1].APIKeyMask)
	}
	if !body.ProviderRows[0].Serving || body.ProviderRows[1].Serving {
		t.Error("serving flags do not mark exactly the picked row")
	}
	if len(body.Seats) != 2 || body.Seats[0].Seat != "main" || body.Seats[0].Model != "gpt-5" {
		t.Errorf("seats = %+v, want main=gpt-5 first", body.Seats)
	}
	if len(body.EffectiveHash) != 64 || len(body.RawHash) != 64 {
		t.Errorf("hashes = %q / %q, want two sha256 hex digests", body.EffectiveHash, body.RawHash)
	}
	if strings.Contains(string(raw), "sk-") {
		t.Errorf("payload carries a credential-shaped string: %s", raw)
	}

	req, err := http.NewRequest(http.MethodPost, ts.URL+"/config/resolved", nil)
	if err != nil {
		t.Fatal(err)
	}
	refused, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	refused.Body.Close()
	if refused.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST status = %d, want 405 (the surface is read-only)", refused.StatusCode)
	}
}

// TestConfigResolvedDegradesWithoutTheFace: a settings host that does not implement the
// resolved read answers 501 - the same floor every optional seam keeps.
func TestConfigResolvedDegradesWithoutTheFace(t *testing.T) {
	ts := settingsServer(&fakeSettings{})
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/config/resolved")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotImplemented {
		t.Errorf("status = %d, want 501", resp.StatusCode)
	}
}
