package api

// The /modules handler tests bind at the wire shape the settings pane consumes:
// the always-on server appears with no switch, the pane's toggle applies through the
// seam, and a rejection comes back 400 carrying the ledger text.

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/EndoTheDev/omega/agent"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/core"
)

// fakeModules records the toggle calls and plays a canned answer.
type fakeModules struct {
	mods     []core.ModuleStatus
	refusals []core.Refusal
	err      error
	toggled  []string // "name:true"/"name:false" in call order
}

func (f *fakeModules) Modules() []core.ModuleStatus { return f.mods }
func (f *fakeModules) Toggle(_ context.Context, name string, enabled bool) error {
	f.toggled = append(f.toggled, name+":"+boolWord(enabled))
	return f.err
}
func (f *fakeModules) Refusals() []core.Refusal { return f.refusals }

func boolWord(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// fakeModule builds one introspection entry.
func fakeModule(name, state string, toggleable bool) core.ModuleStatus {
	return core.ModuleStatus{Name: name, State: state, Provides: []string{name}, Toggleable: toggleable}
}

// contains reports whether the body carries substr.
func contains(body, substr string) bool { return strings.Contains(body, substr) }

// stringBody wraps a JSON literal in an io.Reader for httptest.
func stringBody(s string) io.Reader { return strings.NewReader(s) }

func TestModulesListCarriesServerAlwaysOn(t *testing.T) {
	// The API server is always on and now appears in the list: the settings row mirrors
	// the seam's refusal (toggleable false), never a switch.
	fm := &fakeModules{mods: []core.ModuleStatus{
		fakeModule("kanban", "mounted", true),
		fakeModule("server", "mounted", false),
		fakeModule("store", "mounted", true),
	}}
	s := NewServer(nil, nil, nil, nil, fm, nil)
	req := httptest.NewRequest(http.MethodGet, "/modules", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /modules answered %d", rec.Code)
	}
	var payload modulesPayload
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode /modules: %v", err)
	}
	var found *core.ModuleStatus
	for i := range payload.Modules {
		if payload.Modules[i].Name == "server" {
			found = &payload.Modules[i]
		}
	}
	if found == nil {
		t.Fatalf("the module list lost server: %s", rec.Body.String())
	}
	if found.Toggleable {
		t.Fatal("server reports toggleable - the row would wear a dead switch")
	}
	if found.State != "mounted" {
		t.Fatalf("server state = %q, want mounted", found.State)
	}
}

func TestModulesListCarriesRefusals(t *testing.T) {
	fm := &fakeModules{
		refusals: []core.Refusal{{Module: "kanban", Seam: "toggle", Predicate: "toggle.enable", Err: errors.New("module \"kanban\" panicked: boom"), At: time.Now()}},
	}
	s := NewServer(nil, nil, nil, nil, fm, nil)
	req := httptest.NewRequest(http.MethodGet, "/modules", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	body := rec.Body.String()
	if !contains(body, "toggle.enable") || !contains(body, "kanban") {
		t.Fatalf("the refusal tail is missing: %s", body)
	}
	if !contains(body, "boom") {
		t.Fatalf("the refusal error must ride the wire as text: %s", body)
	}
}

func TestModuleToggleAppliesThroughSeam(t *testing.T) {
	fm := &fakeModules{mods: []core.ModuleStatus{fakeModule("kanban", "mounted", true)}}
	s := NewServer(nil, nil, nil, nil, fm, nil)
	req := httptest.NewRequest(http.MethodPut, "/modules/kanban", stringBody(`{"enabled":false}`))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT answered %d: %s", rec.Code, rec.Body.String())
	}
	if len(fm.toggled) != 1 || fm.toggled[0] != "kanban:false" {
		t.Fatalf("the seam saw %v, want [kanban:false]", fm.toggled)
	}
	if !contains(rec.Body.String(), `"state":"mounted"`) {
		t.Fatalf("the refresh payload must carry the refreshed list: %s", rec.Body.String())
	}
}

func TestModuleToggleRejectionCarriesLedgerText(t *testing.T) {
	fm := &fakeModules{mods: []core.ModuleStatus{fakeModule("kanban", "disabled", true)}, err: errors.New(`module "kanban" panicked: boom (hint: add "kanban" to "disabled" in config.yaml)`)}
	s := NewServer(nil, nil, nil, nil, fm, nil)
	req := httptest.NewRequest(http.MethodPut, "/modules/kanban", stringBody(`{"enabled":true}`))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("the rejection must answer 400, got %d", rec.Code)
	}
	if !contains(rec.Body.String(), "panicked") || !contains(rec.Body.String(), "config.yaml") {
		t.Fatalf("the rejection text lost the ModulePanicError shape: %s", rec.Body.String())
	}
}

func TestModulesServerToggleRejected(t *testing.T) {
	fm := &fakeModules{mods: []core.ModuleStatus{fakeModule("server", "mounted", false)}}
	s := NewServer(nil, nil, nil, nil, fm, nil)
	req := httptest.NewRequest(http.MethodPut, "/modules/server", stringBody(`{"enabled":false}`))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("toggling the server must reject, got %d", rec.Code)
	}
	if len(fm.toggled) != 0 {
		t.Fatal("the always-on rejection must not reach the seam")
	}
	if !contains(rec.Body.String(), "module server is always on") {
		t.Fatalf("the tier-law rejection must name itself: %s", rec.Body.String())
	}
}

func TestModulesAlwaysOnTierRejectedAtTheSeam(t *testing.T) {
	// The refusal lives HERE - the settings row is a
	// mirror, never the gate - so both directions are refused before the seam is called
	// and the body names the reason.
	tier := []string{"server", "agent-loop", "provider", "observability", "notifications", "prompt"}
	for _, name := range tier {
		for _, body := range []string{`{"enabled":false}`, `{"enabled":true}`} {
			fm := &fakeModules{mods: []core.ModuleStatus{fakeModule(name, "mounted", false)}}
			s := NewServer(nil, nil, nil, nil, fm, nil)
			req := httptest.NewRequest(http.MethodPut, "/modules/"+name, stringBody(body))
			rec := httptest.NewRecorder()
			s.Handler().ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("%s %s answered %d, want 400", name, body, rec.Code)
			}
			if len(fm.toggled) != 0 {
				t.Fatalf("%s %s reached the seam: %v", name, body, fm.toggled)
			}
			if want := "module " + name + " is always on"; !contains(rec.Body.String(), want) {
				t.Fatalf("%s %s refusal must name itself (%q): %s", name, body, want, rec.Body.String())
			}
		}
	}
	// the tier is NOT the shell ring.
	fm := &fakeModules{mods: []core.ModuleStatus{
		fakeModule("server", "mounted", false),
		fakeModule("agent-loop", "mounted", false),
		fakeModule("provider", "mounted", false),
		fakeModule("observability", "mounted", false),
		fakeModule("notifications", "mounted", false),
		fakeModule("prompt", "mounted", false),
	}}
	s := NewServer(nil, nil, nil, nil, fm, nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modules", nil))
	for _, name := range tier {
		if !contains(rec.Body.String(), `"name":"`+name+`"`) {
			t.Fatalf("the always-on tier must stay visible in the list: %s", rec.Body.String())
		}
	}
}

// TestModulesPayloadOrder pins the one module order: the always-on rows first, then the
// switchable rows, each block name-ascending by code point. An upper-case name leads its
// block ("Alpha" before "beta") - a locale compare would flip that - and a disabled row
// keeps its slot, so a toggle never moves a row.
func TestModulesPayloadOrder(t *testing.T) {
	fm := &fakeModules{mods: []core.ModuleStatus{
		fakeModule("zeta", "mounted", true),
		fakeModule("server", "mounted", false),
		fakeModule("Alpha", "mounted", true),
		fakeModule("provider", "mounted", false),
		fakeModule("kanban", "mounted", true),
		fakeModule("prompt", "mounted", false),
		fakeModule("agent-loop", "mounted", false),
		fakeModule("beta", "disabled", true),
		fakeModule("observability", "mounted", false),
	}}
	s := NewServer(nil, nil, nil, nil, fm, nil)
	order := func(rec *httptest.ResponseRecorder) string {
		if rec.Code != http.StatusOK {
			t.Fatalf("answered %d: %s", rec.Code, rec.Body.String())
		}
		var payload modulesPayload
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode: %v", err)
		}
		names := make([]string, 0, len(payload.Modules))
		for _, m := range payload.Modules {
			names = append(names, m.Name)
		}
		return strings.Join(names, " ")
	}
	const want = "agent-loop observability prompt provider server Alpha beta kanban zeta"
	get := httptest.NewRecorder()
	s.Handler().ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/modules", nil))
	if got := order(get); got != want {
		t.Fatalf("GET /modules order = %q, want %q", got, want)
	}
	put := httptest.NewRecorder()
	s.Handler().ServeHTTP(put, httptest.NewRequest(http.MethodPut, "/modules/kanban", stringBody(`{"enabled":false}`)))
	if got := order(put); got != want {
		t.Fatalf("PUT /modules/kanban order = %q, want %q", got, want)
	}
}

// TestAlwaysOnTierListsAgree pins VERIFY 4: the api seam's map and the agent tier list
// name the same modules. A member present in one only is either a switch the UI offers
// and the seam refuses, or a module the refusal text calls always on while a config can
// shut it off.
func TestAlwaysOnTierListsAgree(t *testing.T) {
	fromAgent := map[string]bool{}
	for _, name := range agent.AlwaysOnAgentModules {
		if fromAgent[name] {
			t.Fatalf("agent.AlwaysOnAgentModules holds %q twice", name)
		}
		fromAgent[name] = true
	}
	if len(fromAgent) != len(alwaysOnModules) {
		t.Fatalf("tier sizes differ: agent %v, api %v", agent.AlwaysOnAgentModules, alwaysOnModules)
	}
	for name := range alwaysOnModules {
		if !fromAgent[name] {
			t.Fatalf("the /modules seam refuses %q but agent.AlwaysOnAgentModules does not name it: %v", name, agent.AlwaysOnAgentModules)
		}
	}
	for name := range fromAgent {
		if !alwaysOnModules[name] {
			t.Fatalf("agent.AlwaysOnAgentModules names %q but the /modules seam does not refuse it", name)
		}
	}
	if !alwaysOnModules["prompt"] {
		t.Fatal("prompt is not in the always-on tier: the settings row would wear a dead switch")
	}
}

// TestNotificationsAlwaysOn pins the tier's newest member: the finished-things store is
// plumbing - the dock's Notifications chip, the approval gate and cron read it, and cron
// cannot mount without its seam - so introspection reports it non-toggleable and the
// toggle is refused at the seam in both directions.
func TestNotificationsAlwaysOn(t *testing.T) {
	fm := &fakeModules{mods: []core.ModuleStatus{
		fakeModule("notifications", "mounted", false),
		fakeModule("cron", "mounted", false),
	}}
	s := NewServer(nil, nil, nil, nil, fm, nil)

	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modules", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /modules = %d: %s", rec.Code, rec.Body.String())
	}
	var payload modulesPayload
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	var got *core.ModuleStatus
	for i := range payload.Modules {
		if payload.Modules[i].Name == "notifications" {
			got = &payload.Modules[i]
		}
	}
	if got == nil {
		t.Fatalf("the notifications row is missing from the payload: %s", rec.Body.String())
	}
	if got.Toggleable {
		t.Fatal("notifications is reported toggleable: the settings row would offer a switch the seam refuses")
	}
	if got.State != "mounted" {
		t.Fatalf("notifications state = %q, want mounted (the module is always on)", got.State)
	}

	for _, body := range []string{`{"enabled":false}`, `{"enabled":true}`} {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/modules/notifications", stringBody(body)))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("PUT /modules/notifications %s = %d, want 400", body, rec.Code)
		}
		if !contains(rec.Body.String(), "module notifications is always on") {
			t.Fatalf("the refusal must name the tier: %s", rec.Body.String())
		}
	}
	if len(fm.toggled) != 0 {
		t.Fatalf("an always-on toggle reached the seam: %v", fm.toggled)
	}
}

func TestModulesMissingSeam501(t *testing.T) {
	s := NewServer(nil, nil, nil, nil, nil, nil)
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/modules"},
		{http.MethodPut, "/modules/kanban"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, stringBody(`{"enabled":true}`))
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusNotImplemented {
			t.Fatalf("%s %s answered %d, want 501", tc.method, tc.path, rec.Code)
		}
	}
}

func TestModuleToggleMalformedBody(t *testing.T) {
	fm := &fakeModules{mods: []core.ModuleStatus{fakeModule("kanban", "mounted", true)}}
	s := NewServer(nil, nil, nil, nil, fm, nil)
	req := httptest.NewRequest(http.MethodPut, "/modules/kanban", stringBody(`{"enabled":"yes"}`))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("a malformed body must answer 400, got %d", rec.Code)
	}
	// Missing enabled is the same lie the diff-only settings PUT rejects.
	req = httptest.NewRequest(http.MethodPut, "/modules/kanban", stringBody(`{}`))
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || len(fm.toggled) != 0 {
		t.Fatalf("an absent enabled must not toggle: %d %v", rec.Code, fm.toggled)
	}
}

func TestRewireSeamsFollowsTheContext(t *testing.T) {
	s := NewServer(nil, nil, nil, nil, nil, nil)
	served := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	ctx := &core.Context{ModuleRoutes: []core.ModuleRoute{{Module: "kanban", Pattern: "GET /tasks", Handler: served}}}

	if err := s.rewireSeams(ctx); err != nil {
		t.Fatalf("rewire (mounted): %v", err)
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/tasks", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /tasks after wire = %d", rec.Code)
	}

	// the disable cascade removed the route: one rewire, the shell holds nothing
	// module-shaped - the path falls through to the SPA shell like any unknown browser
	// route (the phase-F law: the route surface lives exactly while its module mounts; the
	// modules inventory, not a 404 guard, is what tells the API caller)
	ctx.ModuleRoutes = nil
	if err := s.rewireSeams(ctx); err != nil {
		t.Fatalf("rewire (dismounted): %v", err)
	}
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/tasks", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /tasks after dismount rewire = %d, want the SPA fallthrough", rec.Code)
	}

	if err := s.rewireSeams(&core.Context{ModuleRoutes: []core.ModuleRoute{{Module: "kanban", Pattern: "GET /tasks", Handler: served}}}); err != nil {
		t.Fatalf("rewire (remounted): %v", err)
	}
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/tasks", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /tasks after remount rewire = %d", rec.Code)
	}
}

// TestRewireRefreshesToolInventory pins the agent half: the /tools
// inventory is the union the loop runs with, so a module's tools must
// vanish from it when the module toggles off and return when it
// toggles back - the agent re-reads the Context on every rewire.
func TestRewireRefreshesToolInventory(t *testing.T) {
	provider := &fakeToolProvider{tools: map[string]core.Tool{
		"kanban.create": {Description: "create a card"},
	}}
	ctx := &core.Context{ToolProviders: []core.ToolProvider{provider}}
	ag := agent.NewFromContext(ctx, agent.AgentOptions{})
	s := NewServer(ag, nil, nil, nil, nil, nil)
	if err := s.rewireSeams(ctx); err != nil {
		t.Fatalf("rewire: %v", err)
	}
	assertToolsListed(t, s, "kanban.create", true)

	ctx.ToolProviders = nil
	if err := s.rewireSeams(ctx); err != nil {
		t.Fatalf("rewire after disable: %v", err)
	}
	assertToolsListed(t, s, "kanban.create", false)

	ctx.ToolProviders = []core.ToolProvider{provider}
	if err := s.rewireSeams(ctx); err != nil {
		t.Fatalf("rewire after enable: %v", err)
	}
	assertToolsListed(t, s, "kanban.create", true)
}

type fakeToolProvider struct{ tools map[string]core.Tool }

func (f *fakeToolProvider) Tools() map[string]core.Tool { return f.tools }

// assertToolsListed reads the /tools inventory the webui's ToolsList renders.
func assertToolsListed(t *testing.T, s *Server, name string, want bool) {
	t.Helper()
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/tools", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /tools = %d", rec.Code)
	}
	if want != contains(rec.Body.String(), name) {
		t.Fatalf("tool %q listed=%v, want %v (%s)", name, contains(rec.Body.String(), name), want, rec.Body.String())
	}
}
