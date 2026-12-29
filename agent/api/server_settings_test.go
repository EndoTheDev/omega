package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/core"
)

// fakeSettings records the values a PUT carried and replays them into the schema.
type fakeSettings struct {
	schemaErr    error
	saveErr      error
	saved        map[string]any
	defaultValue any
	rawText      string
	rawErr       error
	savedRaw     string
	rawSaveErr   error
	resets       int
	resetErr     error
	scopes       []core.SettingsScope
	// defaultScope seeds the default agent's own values (?default=1); nil leaves the
	// optional face unimplemented for the fake that stands in for a host without it.
	defaultScope *core.SettingsScope
}

// DefaultAgentScope answers the default agent's values, the optional face
// GET /settings?default=1 reads (the resolvedReader discipline).
func (f *fakeSettings) DefaultAgentScope() (core.SettingsScope, error) {
	if f.defaultScope == nil {
		return core.SettingsScope{}, errors.New("no default scope")
	}
	return *f.defaultScope, nil
}

func (f *fakeSettings) Schema() (*core.SettingsSchema, error) {
	if f.schemaErr != nil {
		return nil, f.schemaErr
	}
	return &core.SettingsSchema{
		Groups: []core.SettingsGroup{{
			Key:   "compaction",
			Label: "compaction",
			Knobs: []core.SettingsKnob{
				{
					Key:   "compaction.enabled",
					Label: "enabled",
					Type:  "toggle",
					Value: f.current("compaction.enabled"),
				},
			},
		}},
		Scopes: f.scopes,
	}, nil
}

func (f *fakeSettings) Save(values map[string]any) (*core.SettingsSchema, error) {
	if f.saveErr != nil {
		return nil, f.saveErr
	}
	if f.saved == nil {
		f.saved = map[string]any{}
	}
	for k, v := range values {
		f.saved[k] = v
	}
	return f.Schema()
}

// Raw replays the document the fake was seeded.
func (f *fakeSettings) Raw() (string, error) {
	if f.rawErr != nil {
		return "", f.rawErr
	}
	return f.rawText, nil
}

// SaveRaw records the submitted document and refreshes the schema, the way.
func (f *fakeSettings) SaveRaw(text string) (*core.SettingsSchema, error) {
	if f.rawSaveErr != nil {
		return nil, f.rawSaveErr
	}
	f.savedRaw = text
	return f.Schema()
}

// Reset records the call and answers the refreshed schema.
func (f *fakeSettings) Reset() (*core.SettingsSchema, error) {
	if f.resetErr != nil {
		return nil, f.resetErr
	}
	f.resets++
	return f.Schema()
}

func (f *fakeSettings) current(key string) any {
	if v, ok := f.saved[key]; ok {
		return v
	}
	return f.defaultValue
}

// settingsServer wires a server with a fake seam.
func settingsServer(s core.Settings) *httptest.Server {
	return httptest.NewServer(NewServer(nil, nil, nil, s, nil, nil).Handler())
}

func TestSettingsGET(t *testing.T) {
	ts := settingsServer(&fakeSettings{defaultValue: true})
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/settings")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("cache-control %q, want no-store (stale GET after save shows dead values)", cc)
	}
	var payload struct {
		Groups []struct {
			Key   string `json:"key"`
			Knobs []struct {
				Key   string `json:"key"`
				Type  string `json:"type"`
				Value any    `json:"value"`
			} `json:"knobs"`
		} `json:"groups"`
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Groups) != 1 || payload.Groups[0].Key != "compaction" {
		t.Fatalf("unexpected groups: %+v", payload)
	}
	if len(payload.Groups[0].Knobs) != 1 {
		t.Errorf("knob count = %d, want the one usable knob: %+v", len(payload.Groups[0].Knobs), payload.Groups[0].Knobs)
	}
	if payload.Groups[0].Knobs[0].Value != true {
		t.Errorf("knob value %v, want true", payload.Groups[0].Knobs[0].Value)
	}
}

// TestSettingsGETScopesSlice pins the lazy scopes read.
func TestSettingsGETScopesSlice(t *testing.T) {
	host := &fakeSettings{
		defaultValue: true,
		scopes: []core.SettingsScope{{
			Name: "scout",
			Groups: []core.SettingsScopeGroup{{
				Key:        "provider",
				Overridden: true,
				Knobs:      []core.SettingsScopeKnob{{Key: "provider.model_name", Value: "m", Overridden: true}},
			}},
		}},
	}
	ts := settingsServer(host)
	defer ts.Close()

	read := func(path string) (groups int, scopes int) {
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d", path, resp.StatusCode)
		}
		var payload struct {
			Groups []json.RawMessage `json:"groups"`
			Scopes []struct {
				Name string `json:"name"`
			} `json:"scopes"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		return len(payload.Groups), len(payload.Scopes)
	}

	if g, s := read("/settings?scopes=1"); g != 0 || s != 1 {
		t.Fatalf("slice read groups=%d scopes=%d, want 0/1 (the pane's refresh pays for scopes only)", g, s)
	}
	if g, s := read("/settings"); g != 1 || s != 1 {
		t.Fatalf("full read groups=%d scopes=%d, want 1/1 - the slice must not change the document read", g, s)
	}
}

// TestSettingsGETOneKey pins the one-knob read.
func TestSettingsGETOneKey(t *testing.T) {
	ts := settingsServer(&fakeSettings{defaultValue: true})
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/settings?key=compaction.enabled")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("cache-control %q, want no-store", cc)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var knob struct {
		Key   string   `json:"key"`
		Label string   `json:"label"`
		Type  string   `json:"type"`
		Value any      `json:"value"`
		Min   *float64 `json:"min"`
	}
	if err := json.Unmarshal(body, &knob); err != nil {
		t.Fatalf("decode knob %q: %v", body, err)
	}
	if knob.Key != "compaction.enabled" || knob.Type != "toggle" || knob.Value != true {
		t.Errorf("knob = %+v, want the compaction.enabled toggle true", knob)
	}
	if strings.Contains(string(body), `"groups"`) {
		t.Errorf("?key= answered the full payload: %s", body)
	}
}

// TestSettingsGETUnknownKey: a typo is a 404 naming the key - never a full payload.
func TestSettingsGETUnknownKey(t *testing.T) {
	ts := settingsServer(&fakeSettings{defaultValue: true})
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/settings?key=nope.nope")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status %d, want 404", resp.StatusCode)
	}
	b, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(b), "unknown setting: nope.nope") {
		t.Errorf("body %q omits the key", string(b))
	}
}

func TestSettingsPUTRoundTripsAndRefreshes(t *testing.T) {
	fake := &fakeSettings{defaultValue: true}
	ts := settingsServer(fake)
	defer ts.Close()
	body := `{"values": {"compaction.enabled": false}}`
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/settings", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if fake.saved["compaction.enabled"] != false {
		t.Errorf("seam received %+v", fake.saved)
	}
	var payload struct {
		Groups []struct {
			Knobs []struct {
				Value any `json:"value"`
			} `json:"knobs"`
		} `json:"groups"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload.Groups[0].Knobs[0].Value != false {
		t.Errorf("refreshed payload value %v, want false", payload.Groups[0].Knobs[0].Value)
	}
}

func TestSettingsNilSeamGives501(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		req, _ := http.NewRequest(method, "/settings", nil)
		rec := httptest.NewRecorder()
		NewServer(nil, nil, nil, nil, nil, nil).Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusNotImplemented {
			t.Errorf("%s: code %d, want 501", method, rec.Code)
		}
	}
}

func TestSettingsPUTRejectsBadBodies(t *testing.T) {
	cases := []struct {
		name string
		body string
		want int
	}{
		{"empty values", `{"values": {}}`, http.StatusBadRequest},
		{"missing values", `{}`, http.StatusBadRequest},
		{"garbage json", `not json`, http.StatusBadRequest},
	}
	ts := settingsServer(&fakeSettings{})
	defer ts.Close()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := http.NewRequest(http.MethodPut, ts.URL+"/settings", bytes.NewReader([]byte(tc.body)))
			if err != nil {
				t.Fatal(err)
			}
			resp.Header.Set("Content-Type", "application/json")
			got := httptest.NewRecorder()
			NewServer(nil, nil, nil, &fakeSettings{}, nil, nil).Handler().ServeHTTP(got, resp)
			if got.Code != tc.want {
				t.Errorf("code %d, want %d", got.Code, tc.want)
			}
		})
	}
}

func TestSettingsPUTSurfacesSeamErrors(t *testing.T) {
	fake := &fakeSettings{saveErr: errors.New("config: server.port must be > 0, got 0")}
	ts := settingsServer(fake)
	defer ts.Close()
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/settings",
		strings.NewReader(`{"values": {"server.port": 0}}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status %d, want 400", resp.StatusCode)
	}
	b, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(b), "server.port") {
		t.Errorf("error body %q omits the knob message", string(b))
	}
}

func TestSettingsMethodsRestricted(t *testing.T) {
	for _, method := range []string{http.MethodPost, http.MethodDelete} {
		req, _ := http.NewRequest(method, "/settings", nil)
		rec := httptest.NewRecorder()
		NewServer(nil, nil, nil, &fakeSettings{}, nil, nil).Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s: code %d, want 405", method, rec.Code)
		}
	}
}

// the whole-document door --------------------

// TestSettingsRawGET pins the export read.
func TestSettingsRawGET(t *testing.T) {
	fake := &fakeSettings{rawText: "provider:\n  model_name: m\n  api_key: " + "****" + "\n"}
	ts := settingsServer(fake)
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/settings/raw")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/yaml") {
		t.Errorf("content-type %q, want application/yaml", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("cache-control %q, want no-store", cc)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != fake.rawText {
		t.Errorf("body %q, want the host's document %q", body, fake.rawText)
	}
}

// TestSettingsRawPUTCarriesTheDocument: the submitted text reaches the seam verbatim.
func TestSettingsRawPUTCarriesTheDocument(t *testing.T) {
	fake := &fakeSettings{defaultValue: true}
	ts := settingsServer(fake)
	defer ts.Close()
	doc := "provider:\n  model_name: other\n"
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/settings/raw", strings.NewReader(doc))
	req.Header.Set("Content-Type", "application/yaml")
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if fake.savedRaw != doc {
		t.Errorf("seam received %q, want %q", fake.savedRaw, doc)
	}
	var payload struct {
		Groups []struct {
			Key string `json:"key"`
		} `json:"groups"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("refreshed payload: %v", err)
	}
	if len(payload.Groups) != 1 {
		t.Errorf("refreshed payload carried %d groups, want the schema", len(payload.Groups))
	}
}

// TestSettingsRawPUTRefusals: an empty body is the caller's mistake
// (400) and a document the host rejects is a 400 carrying the host's
// own sentence - never a 500 that reads as a server fault.
func TestSettingsRawPUTRefusals(t *testing.T) {
	fake := &fakeSettings{rawSaveErr: errors.New("config: provider.model_name is required")}
	ts := settingsServer(fake)
	defer ts.Close()
	resp, err := http.NewRequest(http.MethodPut, ts.URL+"/settings/raw", strings.NewReader("   \n"))
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	NewServer(nil, nil, nil, fake, nil, nil).Handler().ServeHTTP(rec, resp)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("empty body: code %d, want 400", rec.Code)
	}

	bad, _ := http.NewRequest(http.MethodPut, ts.URL+"/settings/raw", strings.NewReader("not: [valid"))
	r, err := ts.Client().Do(bad)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusBadRequest {
		t.Fatalf("refused document: status %d, want 400", r.StatusCode)
	}
	b, _ := io.ReadAll(r.Body)
	if !strings.Contains(string(b), "provider.model_name") {
		t.Errorf("error body %q omits the host's sentence", string(b))
	}
}

// TestSettingsRawPUTRejectsOverCapBodies pins the cap as a REFUSAL. A truncating read
// would hand the host a YAML PREFIX, and a prefix cut at a top-level key boundary can
// still parse and validate - a silently partial config persisted and hot-applied. So an
// over-cap body is 413 and never reaches the seam, while a body inside the cap is the
// caller's document.
func TestSettingsRawPUTRejectsOverCapBodies(t *testing.T) {
	fake := &fakeSettings{}
	rec := httptest.NewRecorder()
	over := strings.Repeat("# padding\n", maxRawConfigBytes/10+1)
	if len(over) <= maxRawConfigBytes {
		t.Fatalf("fixture is %d bytes, want more than the %d-byte cap", len(over), maxRawConfigBytes)
	}
	req, _ := http.NewRequest(http.MethodPut, "/settings/raw", strings.NewReader(over))
	NewServer(nil, nil, nil, fake, nil, nil).Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("over-cap body: code %d, want 413", rec.Code)
	}
	if fake.savedRaw != "" {
		t.Errorf("the seam received %d bytes - an over-cap body must never reach SaveRaw", len(fake.savedRaw))
	}

	doc := "provider:\n  model_name: m\n"
	atCap := doc + strings.Repeat("# pad\n", (maxRawConfigBytes-len(doc))/6)
	rec2 := httptest.NewRecorder()
	req2, _ := http.NewRequest(http.MethodPut, "/settings/raw", strings.NewReader(atCap))
	NewServer(nil, nil, nil, fake, nil, nil).Handler().ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("a %d-byte body (inside the %d-byte cap): code %d, want 200", len(atCap), maxRawConfigBytes, rec2.Code)
	}
	if fake.savedRaw != atCap {
		t.Errorf("the seam received %d bytes, want the %d-byte document", len(fake.savedRaw), len(atCap))
	}
}

// TestSettingsRawMethodsRestricted: the document door has exactly GET and PUT.
func TestSettingsRawMethodsRestricted(t *testing.T) {
	for _, method := range []string{http.MethodPost, http.MethodDelete} {
		req, _ := http.NewRequest(method, "/settings/raw", nil)
		rec := httptest.NewRecorder()
		NewServer(nil, nil, nil, &fakeSettings{}, nil, nil).Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s: code %d, want 405", method, rec.Code)
		}
	}
}

// TestSettingsResetPOST: the pane's reset action rides the host's own defaults - the
// request carries no body, so a client can never invent them.
func TestSettingsResetPOST(t *testing.T) {
	fake := &fakeSettings{defaultValue: true}
	ts := settingsServer(fake)
	defer ts.Close()
	resp, err := ts.Client().Post(ts.URL+"/settings/reset", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if fake.resets != 1 {
		t.Errorf("seam resets = %d, want 1", fake.resets)
	}
	var payload struct {
		Groups []struct {
			Knobs []struct {
				Value any `json:"value"`
			} `json:"knobs"`
		} `json:"groups"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("refreshed payload: %v", err)
	}
	if len(payload.Groups) == 0 || payload.Groups[0].Knobs[0].Value != true {
		t.Errorf("refreshed payload %+v, want the schema", payload)
	}
}

// TestSettingsResetRestricted: GET on the reset route is not a read.
func TestSettingsResetRestricted(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		req, _ := http.NewRequest(method, "/settings/reset", nil)
		rec := httptest.NewRecorder()
		NewServer(nil, nil, nil, &fakeSettings{}, nil, nil).Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s: code %d, want 405", method, rec.Code)
		}
	}
}

// TestDefaultAgentPUTRefusesTheRetiredSystemPromptKey pins the card's rule: a form body
// that still carries system_prompt is refused with a 400 that names soul.md, and the
// seam receives no write. A silent drop would leave the form saying saved for a text
// that never lands.
func TestDefaultAgentPUTRefusesTheRetiredSystemPromptKey(t *testing.T) {
	fake := &fakeSettings{defaultValue: true}
	rec := httptest.NewRecorder()
	body := `{"model_name": "gpt-5", "system_prompt": "be brief"}`
	req := httptest.NewRequest(http.MethodPut, "/agents/default", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	NewServer(nil, nil, nil, fake, nil, nil).Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("PUT /agents/default = %d: %s, want 400", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "soul.md") {
		t.Errorf("the 400 names no soul.md: %q", rec.Body.String())
	}
	if len(fake.saved) != 0 {
		t.Errorf("the seam received a write for a refused body: %+v", fake.saved)
	}
}

// TestDefaultAgentPUTMapsTheFormOntoTheSettingsPath: the default agent's form save
// (PUT /agents/default, the same body PUT /agents/{name} takes) rides the settings seam
// - one value, one write path - with each form field on its home config key.
func TestDefaultAgentPUTMapsTheFormOntoTheSettingsPath(t *testing.T) {
	fake := &fakeSettings{defaultValue: true}
	rec := httptest.NewRecorder()
	body := `{
		"description": "the main agent",
		"provider_instance": "work",
		"model_name": "gpt-5",
		"max_turns": 9,
		"mode": "one-tool",
		"acting_mode": "explain-only",
		"switches": {"memory": false}
	}`
	req := httptest.NewRequest(http.MethodPut, "/agents/default", strings.NewReader(body))
	NewServer(nil, nil, nil, fake, nil, nil).Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /agents/default = %d: %s", rec.Code, rec.Body.String())
	}
	want := map[string]any{
		"description":         "the main agent",
		"provider.serving":    "work",
		"provider.model_name": "gpt-5",
		"max_turns":           9,
		"mode":                "one-tool",
		"acting_mode":         "explain-only",
		"switches":            map[string]bool{"memory": false},
	}
	if len(fake.saved) != len(want) {
		t.Fatalf("seam received %+v, want %+v", fake.saved, want)
	}
	for key, value := range want {
		got := fake.saved[key]
		if key == "switches" {
			if m, ok := got.(map[string]bool); !ok || m["memory"] || len(m) != 1 {
				t.Errorf("seam %s = %#v, want %#v", key, got, value)
			}
			continue
		}
		if fmt.Sprint(got) != fmt.Sprint(value) {
			t.Errorf("seam %s = %#v, want %#v", key, got, value)
		}
	}

	// an empty provider instance is the reserved default row; an unset max_turns is the
	// no-cap 0 (the default agent has no layer above it to inherit from).
	fake = &fakeSettings{}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, "/agents/default",
		strings.NewReader(`{"provider_instance": "", "unset": ["max_turns"]}`))
	NewServer(nil, nil, nil, fake, nil, nil).Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("default instance/turns = %d: %s", rec.Code, rec.Body.String())
	}
	if fake.saved["provider.serving"] != "default" || fmt.Sprint(fake.saved["max_turns"]) != "0" {
		t.Errorf("seam received %+v, want provider.serving=default and max_turns=0", fake.saved)
	}
}

// TestDefaultAgentPUTRefusals: the default agent is the source - it has no inherit and
// no per-agent tools/skills list (its tools and skills are the host's, in settings), the
// secret knobs stay refused, and an empty save or an unknown unset is the caller's miss.
func TestDefaultAgentPUTRefusals(t *testing.T) {
	cases := []struct {
		name string
		body string
		want int
	}{
		{"empty body", `{}`, http.StatusBadRequest},
		{"inherit", `{"inherit": {"skills": true}}`, http.StatusBadRequest},
		{"toggles", `{"toggles": ["cron"]}`, http.StatusBadRequest},
		{"skills allow", `{"skills_allow": ["x"]}`, http.StatusBadRequest},
		{"retired api_key", `{"api_key": "sk-x"}`, http.StatusBadRequest},
		{"retired host", `{"host": "http://x"}`, http.StatusBadRequest},
		{"retired provider_type", `{"provider_type": "openai"}`, http.StatusBadRequest},
		{"unknown unset", `{"unset": ["description"]}`, http.StatusBadRequest},
		{"garbage json", `not json`, http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPut, "/agents/default", strings.NewReader(tc.body))
			NewServer(nil, nil, nil, &fakeSettings{}, nil, nil).Handler().ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Errorf("code %d, want %d: %s", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
	// the seam's own refusal is a 400 carrying its sentence, like PUT /settings
	fake := &fakeSettings{saveErr: errors.New("config: provider.model_name is required")}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/agents/default", strings.NewReader(`{"model_name": ""}`))
	NewServer(nil, nil, nil, fake, nil, nil).Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "provider.model_name") {
		t.Errorf("seam refusal = %d %q, want 400 naming the key", rec.Code, rec.Body.String())
	}
	// no settings seam: 501, like the settings door
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, "/agents/default", strings.NewReader(`{"model_name": "m"}`))
	NewServer(nil, nil, nil, nil, nil, nil).Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotImplemented {
		t.Errorf("nil seam code %d, want 501", rec.Code)
	}
	// the route is PUT only
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
		rec = httptest.NewRecorder()
		req = httptest.NewRequest(method, "/agents/default", nil)
		NewServer(nil, nil, nil, &fakeSettings{}, nil, nil).Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s code %d, want 405", method, rec.Code)
		}
	}
}

// TestSettingsGETDefaultAgentScope: ?default=1 answers the default agent's own values as
// one scope named default, beside the knob groups the form reads (the provider
// instances); the plain payload keeps its agent scopes only (the pane shows no default tab).
func TestSettingsGETDefaultAgentScope(t *testing.T) {
	scope := core.SettingsScope{
		Name: "default",
		Groups: []core.SettingsScopeGroup{{
			Key:        "provider",
			Overridden: true,
			Knobs:      []core.SettingsScopeKnob{{Key: "provider.model_name", Value: "m", Overridden: true}},
		}},
	}
	fake := &fakeSettings{defaultValue: true, defaultScope: &scope}
	ts := settingsServer(fake)
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/settings?default=1")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	var payload struct {
		Groups []json.RawMessage `json:"groups"`
		Scopes []struct {
			Name string `json:"name"`
		} `json:"scopes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(payload.Groups) != 1 {
		t.Errorf("groups = %d, want the schema groups beside the default scope", len(payload.Groups))
	}
	if len(payload.Scopes) != 1 || payload.Scopes[0].Name != "default" {
		t.Errorf("scopes = %+v, want the one default scope", payload.Scopes)
	}

	// the plain payload never carries the default scope
	resp2, err := http.Get(ts.URL + "/settings")
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	var plain struct {
		Scopes []json.RawMessage `json:"scopes"`
	}
	if err := json.NewDecoder(resp2.Body).Decode(&plain); err != nil {
		t.Fatal(err)
	}
	if len(plain.Scopes) != 0 {
		t.Errorf("plain payload scopes = %d, want none (the default scope rides ?default=1 only)", len(plain.Scopes))
	}

	// a host without the face answers 501
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/settings?default=1", nil)
	NewServer(nil, nil, nil, bareSettings{}, nil, nil).Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotImplemented {
		t.Errorf("host without the default scope code %d, want 501", rec.Code)
	}
}

// bareSettings is a settings seam WITHOUT the optional default-agent face (the
// degradation the ?default=1 read and PUT /agents/default must answer).
type bareSettings struct{}

func (bareSettings) Schema() (*core.SettingsSchema, error) {
	return &core.SettingsSchema{}, nil
}
func (bareSettings) Save(map[string]any) (*core.SettingsSchema, error) {
	return &core.SettingsSchema{}, nil
}
func (bareSettings) Raw() (string, error) { return "", nil }
func (bareSettings) SaveRaw(string) (*core.SettingsSchema, error) {
	return &core.SettingsSchema{}, nil
}
func (bareSettings) Reset() (*core.SettingsSchema, error) { return &core.SettingsSchema{}, nil }

// TestSettingsRawAndResetNilSeam: a host with no settings seam answers 501 on the new.
func TestSettingsRawAndResetNilSeam(t *testing.T) {
	cases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/settings/raw"},
		{http.MethodPut, "/settings/raw"},
		{http.MethodPost, "/settings/reset"},
	}
	for _, tc := range cases {
		req, _ := http.NewRequest(tc.method, tc.path, strings.NewReader("provider: {}\n"))
		rec := httptest.NewRecorder()
		NewServer(nil, nil, nil, nil, nil, nil).Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusNotImplemented {
			t.Errorf("%s %s: code %d, want 501", tc.method, tc.path, rec.Code)
		}
	}
}
