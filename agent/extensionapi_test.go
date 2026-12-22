package agent

// The registration-surface tests: the identity law (namespaced machine-facing
// names), the one-tenant rule, clean-idempotent replacement, the census
// enforcement (every seam maps to a registration), the CLI subcommand law, the
// emitter handoff and the subcommand registry.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"sync"
	"testing"

	"github.com/EndoTheDev/omega/core"
)

// - shared fixture: one capsule's capability set ----------------

func echoTool() core.Tool {
	return core.Tool{
		Description: "echoes its args",
		Parameters:  map[string]any{"type": "object"},
		Run: func(ctx context.Context, args map[string]any) (string, error) {
			b, _ := json.Marshal(args)
			return string(b), nil
		},
	}
}

type plugNotifier struct{}

func (plugNotifier) Emit(n core.Notice) (core.Notice, error) { return n, nil }
func (plugNotifier) List(ctx context.Context, unreadOnly bool, limit, offset int) ([]core.Notice, int, error) {
	return nil, 0, nil
}
func (plugNotifier) MarkRead(ctx context.Context, id int64) error { return nil }
func (plugNotifier) MarkAllRead(ctx context.Context) error        { return nil }
func (plugNotifier) Subscribe() (<-chan core.Notice, func()) {
	ch := make(chan core.Notice)
	return ch, func() { close(ch) }
}

// noticeEmit is the test's own consumer face.
type noticeEmit interface {
	Emit(n core.Notice) (core.Notice, error)
}

// fakeStore satisfies the full StoreProvider seam with no-ops - parity
// compares the identity and inventory of the reference, the store
// itself never runs.
type fakeStore struct{}

func (fakeStore) Open(dsn string) error                                               { return nil }
func (fakeStore) Close() error                                                        { return nil }
func (fakeStore) CreateSession(ctx context.Context, id, parentID, label string) error { return nil }
func (fakeStore) GetSession(ctx context.Context, id string) (core.Session, error) {
	return core.Session{}, nil
}
func (fakeStore) ListSessions(ctx context.Context) ([]core.Session, error)  { return nil, nil }
func (fakeStore) DeleteSession(ctx context.Context, id string) error        { return nil }
func (fakeStore) UpdateSession(ctx context.Context, id, label string) error { return nil }
func (fakeStore) AppendMessage(ctx context.Context, sessionID string, msg core.Message) error {
	return nil
}
func (fakeStore) GetMessages(ctx context.Context, sessionID string) ([]core.Message, error) {
	return nil, nil
}
func (fakeStore) GetMessagesWithTimes(ctx context.Context, sessionID string) ([]core.StoredMessage, error) {
	return nil, nil
}
func (fakeStore) GetActiveView(ctx context.Context, sessionID string) (core.ActiveView, error) {
	return core.ActiveView{}, nil
}
func (fakeStore) GetActiveMessages(ctx context.Context, sessionID string) ([]core.Message, error) {
	return nil, nil
}
func (fakeStore) GetSessionTree(ctx context.Context) ([]*core.SessionNode, error) { return nil, nil }
func (fakeStore) GetAncestorMessages(ctx context.Context, sessionID string) ([]core.Message, error) {
	return nil, nil
}
func (fakeStore) SearchMessages(ctx context.Context, query string) ([]core.SearchResult, error) {
	return nil, nil
}
func (fakeStore) SearchSessions(ctx context.Context, query string) ([]core.SearchResult, error) {
	return nil, nil
}
func (fakeStore) ComputeInsights(ctx context.Context, days int) (*core.Insights, error) {
	return &core.Insights{}, nil
}
func (fakeStore) CountMessages(ctx context.Context, sessionID string) (int, error) { return 0, nil }
func (fakeStore) SessionCounts(ctx context.Context) (map[string]core.SessionCounts, error) {
	return nil, nil
}
func (fakeStore) AddSessionTokens(ctx context.Context, sessionID string, prompt, completion int) error {
	return nil
}
func (fakeStore) SetSessionLastRun(ctx context.Context, sessionID string, stats *core.LastRunStats) error {
	return nil
}
func (fakeStore) SetSessionPinned(ctx context.Context, sessionID string, pinned bool) error {
	return nil
}
func (fakeStore) SetSessionRead(ctx context.Context, sessionID string) error { return nil }
func (fakeStore) SetSessionArchived(ctx context.Context, sessionID string, archived bool) error {
	return nil
}
func (fakeStore) SetSessionTitle(ctx context.Context, sessionID, title string, final bool) error {
	return nil
}
func (fakeStore) SetSessionDescription(ctx context.Context, sessionID, description string, userCount int) error {
	return nil
}
func (fakeStore) SessionModels(ctx context.Context) (map[string]string, error) { return nil, nil }

var emitterSeen noticeEmit

// TestNamespaceEnforcement pins the identity law: a machine-facing registration must
// carry its own namespace.
func TestNamespaceEnforcement(t *testing.T) {
	var ctx Context
	reg, err := MountAllAPI([]Plugin{badNamespace{}}, &ctx, nil, nil)
	if reg != nil {
		t.Errorf("a failed mount returns no registry")
	}
	if err == nil {
		t.Fatalf("the foreign-prefix registration must fail the mount")
	}
}

type badNamespace struct{ seen error }

func (badNamespace) Name() string       { return "plug" }
func (badNamespace) Provides() []string { return nil }
func (badNamespace) Requires() []string { return nil }
func (b badNamespace) MountWithAPI(ctx *Context, api *ExtensionAPI) error {
	if err := api.RegisterTool("evil.echo", echoTool()); err == nil {
		return fmt.Errorf("foreign-prefix tool name accepted")
	}
	if err := api.RegisterTool("nodot", echoTool()); err == nil {
		return fmt.Errorf("un-namespaced tool name accepted")
	}
	return fmt.Errorf("all namespace violations were rejected (this error fails the mount on purpose, Q5 fail-loud)")
}

// TestOneTenant pins the one-tenant rule: a seam mounted by one module cannot be
// claimed by another.
func TestOneTenant(t *testing.T) {
	var ctxA Context
	_, err := MountAllAPI([]Plugin{classicStore{}, apiStoreClaimer{}}, &ctxA, nil, nil)
	if err == nil {
		t.Fatalf("an api capsule claiming a classic-mounted seam must fail the mount")
	}
	if !errors.Is(err, core.ErrSeamForeignTenant) {
		t.Errorf("error chain must carry ErrSeamForeignTenant: %v", err)
	}
	// api claim first, classic provides after: the api claim is first, and the (already
	// conflict-checked) classic capsule mounts second - the registry ledger still holds
	// the api tenant, the provides sweep recorded the classic one first, so the api claim
	// fails loud before any silent overwrite.
	var ctxB Context
	_, err = MountAllAPI([]Plugin{apiStoreClaimer{}, classicStore{}}, &ctxB, nil, nil)
	if err == nil {
		t.Fatalf("a classic capsule claiming behind an api tenant must fail the mount")
	}
	if !errors.Is(err, core.ErrSeamForeignTenant) {
		t.Errorf("error chain must carry ErrSeamForeignTenant: %v", err)
	}
	var ctxC Context
	_, err = MountAllAPI([]Plugin{apiStoreClaimer{}, secondStore{}}, &ctxC, nil, nil)
	if err == nil {
		t.Fatalf("a second module's store claim must fail the mount")
	}
	if !errors.Is(err, core.ErrSeamForeignTenant) {
		t.Errorf("error chain must carry ErrSeamForeignTenant: %v", err)
	}
}

// classicStore claims the store seam the classic way.
type classicStore struct{}

func (classicStore) Name() string       { return "classic" }
func (classicStore) Provides() []string { return []string{"store"} }
func (classicStore) Requires() []string { return nil }
func (classicStore) MountWithAPI(ctx *Context, api *ExtensionAPI) error {
	ctx.ApplyOffer("store", "test", fakeStore{})
	return nil
}

// apiStoreClaimer claims the store seam through the api, declaring no provides.
type apiStoreClaimer struct{}

func (apiStoreClaimer) Name() string       { return "claimant" }
func (apiStoreClaimer) Provides() []string { return nil }
func (apiStoreClaimer) Requires() []string { return nil }
func (apiStoreClaimer) MountWithAPI(ctx *Context, api *ExtensionAPI) error {
	return api.Offer("store", fakeStore{})
}

// secondStore mounts the store seam through the api.
type secondStore struct{}

func (secondStore) Name() string       { return "second" }
func (secondStore) Provides() []string { return []string{"store"} }
func (secondStore) Requires() []string { return nil }
func (secondStore) MountWithAPI(ctx *Context, api *ExtensionAPI) error {
	return api.Offer("store", fakeStore{})
}

// TestSameTenantReplace pins clean-idempotent replacement: the same capsule
// re-registering its own name replaces the entry, so mount stays clean.
func TestSameTenantReplace(t *testing.T) {
	var ctx Context
	reg, err := MountAllAPI([]Plugin{replaceCapsule{}}, &ctx, nil, nil)
	if err != nil {
		t.Fatalf("same-tenant replacement must not error: %v", err)
	}
	tools := ctx.ToolProviders[0].Tools()
	if len(tools) != 1 {
		t.Fatalf("re-registered tool must replace, got %d tools", len(tools))
	}
	if tools["plug.echo"].Description != "second" {
		t.Errorf("the replacement must win: %q", tools["plug.echo"].Description)
	}
	routes := reg.Routes()
	if len(routes) != 1 {
		t.Fatalf("re-registered route must replace, got %d", len(routes))
	}
}

type replaceCapsule struct{}

func (replaceCapsule) Name() string       { return "plug" }
func (replaceCapsule) Provides() []string { return nil }
func (replaceCapsule) Requires() []string { return nil }
func (replaceCapsule) MountWithAPI(ctx *Context, api *ExtensionAPI) error {
	first := echoTool()
	first.Description = "first"
	if err := api.RegisterTool("plug.echo", first); err != nil {
		return err
	}
	second := echoTool()
	second.Description = "second"
	if err := api.RegisterTool("plug.echo", second); err != nil {
		return err
	}
	if err := api.RegisterRoute("GET /plug", func(w http.ResponseWriter, r *http.Request) {}); err != nil {
		return err
	}
	return api.RegisterRoute("GET /plug", func(w http.ResponseWriter, r *http.Request) {})
}

// TestEmitterHandoffNilSafe: with the notifications module absent the emitter hook
// receives nil - the same deal the classic nil-guard capture has.
func TestEmitterHandoffNilSafe(t *testing.T) {
	var ctx Context
	emitterSeen = nil
	if _, err := MountAllAPI([]Plugin{nilEmitterCapsule{}}, &ctx, nil, nil); err != nil {
		t.Fatalf("mount: %v", err)
	}
	if svc := ctx.Services().Resolve("notifications"); svc != nil {
		t.Fatalf("no notifications plugin mounted, got %T", svc)
	}
	if emitterSeen != nil {
		t.Errorf("the hook must receive nil when the seam is absent, got %T", emitterSeen)
	}
}

type nilEmitterCapsule struct{}

func (nilEmitterCapsule) Name() string             { return "plug" }
func (nilEmitterCapsule) Provides() []string       { return nil }
func (nilEmitterCapsule) Requires() []string       { return nil }
func (nilEmitterCapsule) Mount(ctx *Context) error { return nil }
func (nilEmitterCapsule) MountWithAPI(ctx *Context, api *ExtensionAPI) error {
	return api.RegisterEmitter(func(svc any) { emitterSeen, _ = svc.(noticeEmit) })
}

// TestCensusEnforcement walks the registration surface and demands the census.
func TestCensusEnforcement(t *testing.T) {
	want := map[string]bool{
		"RegisterTool":            true,
		"RegisterPanelProvider":   true,
		"RegisterRoute":           true,
		"RegisterCommand":         true,
		"RegisterEmitter":         true,
		"RegisterPromptSectioner": true,
		"RegisterChannel":         true,
		"Offer":                   true,
	}
	got := map[string]bool{}
	typ := reflect.TypeOf(&ExtensionAPI{})
	for i := 0; i < typ.NumMethod(); i++ {
		got[typ.Method(i).Name] = true
	}
	for name := range want {
		if !got[name] {
			t.Errorf("the census is broken: %q is missing from the registration surface", name)
		}
	}
}

// TestSubcommandRegistration pins the phase-D CLI law. subCapsule carries one subcommand
// record, so the mount sees the whole doc the registry stores.
type subCapsule struct {
	name    string
	summary string
	handler func(argv []string) error
}

func (p *subCapsule) Name() string       { return p.name }
func (p *subCapsule) Provides() []string { return nil }
func (p *subCapsule) Requires() []string { return nil }
func (p *subCapsule) MountWithAPI(ctx *Context, api *ExtensionAPI) error {
	handler := p.handler
	if handler == nil {
		handler = func(argv []string) error { return nil }
	}
	summary := p.summary
	if summary == "" {
		summary = "greets by name"
	}
	return api.RegisterSubcommand(Subcommand{
		CommandDoc: CommandDoc{
			Name:    "greet",
			Summary: summary,
			Usage:   []string{"omega greet <name>"},
			Example: "omega greet world",
		},
		Handler: handler,
	})
}

func TestSubcommandRegistration(t *testing.T) {
	greeted := ""
	var ctx Context
	reg, err := MountAllAPI([]Plugin{
		&subCapsule{name: "greeter", summary: "greets by name", handler: func(argv []string) error {
			greeted = argv[0]
			return nil
		}},
	}, &ctx, nil, nil)
	if err != nil {
		t.Fatalf("mount: %v", err)
	}
	subs := reg.Subcommands()
	if len(subs) != 1 || subs[0].Name != "greet" || subs[0].Module != "greeter" || subs[0].Summary != "greets by name" {
		t.Fatalf("registry table: %+v", subs)
	}
	if err := subs[0].Handler([]string{"world"}); err != nil {
		t.Fatalf("handler: %v", err)
	}
	if greeted != "world" {
		t.Fatalf("handler argv: %q", greeted)
	}

	// cross-tenant: a second module claiming `greet` fails the mount
	var ctx2 Context
	_, err = MountAllAPI([]Plugin{&subCapsule{name: "greeter"}, &subCapsule{name: "other"}}, &ctx2, nil, nil)
	if err == nil {
		t.Fatalf("a cross-tenant subcommand claim must fail the mount")
	}
	if !errors.Is(err, core.ErrSeamForeignTenant) {
		t.Errorf("error chain must carry ErrSeamForeignTenant: %v", err)
	}

	shape := func(name string) error {
		api := &ExtensionAPI{module: "shape", ctx: &Context{}, reg: newRegistry(nil)}
		return api.RegisterSubcommand(Subcommand{
			CommandDoc: CommandDoc{
				Name:    name,
				Summary: "a shape probe",
				Usage:   []string{"omega probe"},
				Example: "omega probe",
			},
			Handler: func(argv []string) error { return nil },
		})
	}
	for _, bad := range []string{"", " spaced ", "-flag", "/slash"} {
		if err := shape(bad); err == nil {
			t.Errorf("subcommand %q accepted, want refusal", bad)
		}
	}

	// same tenant remount: a fresh registry is clean-idempotent
	var ctx3 Context
	reg3, err := MountAllAPI([]Plugin{
		&subCapsule{name: "greeter", summary: "greets by name"},
	}, &ctx3, nil, nil)
	if err != nil {
		t.Fatalf("remount: %v", err)
	}
	if len(reg3.Subcommands()) != 1 {
		t.Fatalf("remount table: %+v", reg3.Subcommands())
	}
}

// - the chain-on-miss law ---------------------

// chainInner owns one command and mounts FIRST, so every other capsule in the chain.
type chainInner struct{}

func (chainInner) Name() string       { return "inner" }
func (chainInner) Provides() []string { return nil }
func (chainInner) Requires() []string { return nil }
func (chainInner) MountWithAPI(_ *Context, api *ExtensionAPI) error {
	return api.RegisterCommand("/inner-answer", "the chain's innermost probe", nil,
		func(_ context.Context, name, _ string) (core.CommandResult, error) {
			if name != "/inner-answer" {
				return core.CommandResult{}, core.CommandMiss(name)
			}
			return core.CommandResult{Text: "[inner] answered"}, nil
		})
}

// chainOuter owns /outer-refuse and answers it with an honest refusal.
type chainOuter struct{}

func (chainOuter) Name() string       { return "outer" }
func (chainOuter) Provides() []string { return nil }
func (chainOuter) Requires() []string { return nil }
func (chainOuter) MountWithAPI(_ *Context, api *ExtensionAPI) error {
	return api.RegisterCommand("/outer-refuse", "refuses without a session", nil,
		func(_ context.Context, name, _ string) (core.CommandResult, error) {
			if name != "/outer-refuse" {
				return core.CommandResult{}, core.CommandMiss(name)
			}
			return core.CommandResult{}, errors.New("no active session to refuse for")
		})
}

// TestCommandChainFallsThroughOnlyOnAMiss is the miss sentinel's law at the real.
// Before it, ANY error fell through: an owner's refusal was skipped and the caller was
// told the command did not exist.
func TestCommandChainFallsThroughOnlyOnAMiss(t *testing.T) {
	var ctx Context
	if _, err := MountAllAPI([]Plugin{chainInner{}, chainOuter{}}, &ctx, nil, nil); err != nil {
		t.Fatalf("mount: %v", err)
	}
	// an owner's refusal stops the chain and keeps its own words - the
	// innermost capsule is never consulted for a name this owner took
	_, err := ctx.CommandHandler(context.Background(), "/outer-refuse", "")
	if err == nil || err.Error() != "no active session to refuse for" {
		t.Fatalf("/outer-refuse answered %v, want the owner's own refusal", err)
	}
	if errors.Is(err, core.ErrCommandMiss) {
		t.Fatalf("/outer-refuse read as a miss: an honest refusal must never look like an unclaimed name")
	}
	res, err := ctx.CommandHandler(context.Background(), "/inner-answer", "")
	if err != nil || res.Text != "[inner] answered" {
		t.Fatalf("/inner-answer = %q, %v: a miss must fall through", res.Text, err)
	}
	_, err = ctx.CommandHandler(context.Background(), "/nobody", "")
	if err == nil || !errors.Is(err, core.ErrCommandMiss) {
		t.Fatalf("/nobody = %v, want a core.ErrCommandMiss", err)
	}
	if err.Error() != "no handler for /nobody" {
		t.Fatalf("/nobody text = %q, want the historical phrase", err)
	}
}

// TestConcurrentOfferKeepsEveryJournalEntry: one ExtensionAPI is shared by every bind,
// and a multi-bind serve wires them concurrently. Two concurrent offers must both land
// their claim and their slot write in the journal; the undo then removes both.
func TestConcurrentOfferKeepsEveryJournalEntry(t *testing.T) {
	var ctx Context
	ctx.InitServices()
	reg := newRegistry(nil)
	j := newJournal("racer")
	api := &ExtensionAPI{module: "racer", ctx: &ctx, reg: reg, j: j, live: true}
	const perWorker = 25
	keys := make([]string, 0, 2*perWorker)
	for w := 0; w < 2; w++ {
		for i := 0; i < perWorker; i++ {
			keys = append(keys, fmt.Sprintf("svc-%d-%d", w, i))
		}
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	for w := 0; w < 2; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			<-start
			for i := 0; i < perWorker; i++ {
				key := fmt.Sprintf("svc-%d-%d", w, i)
				if err := api.Offer(key, struct{}{}); err != nil {
					t.Errorf("offer %s: %v", key, err)
					return
				}
			}
		}(w)
	}
	close(start)
	wg.Wait()

	if got, want := len(j.entries), 4*perWorker; got != want {
		t.Fatalf("journal entries = %d, want %d (each offer journals its claim and its slot write)", got, want)
	}
	for _, key := range keys {
		if ctx.Services().Resolve(key) == nil {
			t.Fatalf("service %q missing from the live context", key)
		}
	}
	j.undo(&ctx, reg)
	for _, key := range keys {
		if ctx.Services().Resolve(key) != nil {
			t.Fatalf("service %q survived the journal undo: its offer was not journaled", key)
		}
		if owner, ok := reg.owner[key]; ok {
			t.Fatalf("claim %q survived the journal undo (owner %q)", key, owner)
		}
	}
}
