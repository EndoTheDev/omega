package observability

import (
	"context"
	"fmt"
	"net/http"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// Plugin is the observability capsule: BOTH logging directions under one registration.
// One module means one row in /modules and one ledger entry, and it is ALWAYS ON, so it
// carries no Toggleable opt-in - a host cannot disable the machinery that records what it
// did.
type Plugin struct {
	logger   agent.LoggerProvider
	ring     *Ring
	rec      *Recorder
	captures *CaptureRing
	capRec   *CaptureRecorder
	routes   *Routes
}

var _ agent.Plugin = (*Plugin)(nil)

func NewPlugin() *Plugin { return &Plugin{} }

func (p *Plugin) Name() string { return "observability" }

func (p *Plugin) Description() string {
	return "observability: file logging (OMEGA_HOME/omega.log) + the structured run-event ring and the omega.log tail (read-only)"
}

func (p *Plugin) ConfigKey() string { return "logging" }

// Provides implements agent.Plugin: the logger seam dependents (delegate,
// skills, verdict) hold their `logger` edge against.
func (p *Plugin) Provides() []string { return []string{"logger"} }

func (p *Plugin) Requires() []string { return nil }

// MountWithAPI implements agent.APIPlugin. The observer set on the Context is not part
// of the mount journal (AddSessionEventObserver is a Context method, not an
// ExtensionAPI registration), so a dismount cannot literally remove this closure; Stop
// flips the recorder's active flag instead, which costs a dead observer one atomic read
// per event and writes nothing. Recording starts ON at construction so a host that
// never arms lifecycle handles still gets a populated ring.
func (p *Plugin) MountWithAPI(ctx *core.Context, api *agent.ExtensionAPI) error {
	cfg := Default()
	if c, ok := ctx.Configs["logging"].(Config); ok {
		cfg = c
	}
	logger, err := NewLogger(cfg)
	if err != nil {
		return fmt.Errorf("observability: %w", err)
	}
	p.logger = logger
	if err := api.Offer("logger", logger); err != nil {
		return err
	}
	if err := api.RegisterCommand("/logs", "tail omega.log", []string{}, logsHandler(ctx)); err != nil {
		return err
	}

	p.ring = NewRing(RingCap)
	p.rec = NewRecorder(p.ring)
	p.captures = NewCaptureRing(CaptureRingCap)
	p.capRec = NewCaptureRecorder(ctx, p.captures)
	p.routes = newRoutes(ctx, p.ring, p.captures)
	ctx.AddSessionEventObserver(p.rec.Observe)
	// The capture observer rides the same spine: always on, so a dump exists before anyone
	// goes looking. The settings switch only shows or hides the panel that reads it.
	ctx.AddSessionEventObserver(p.capRec.Observe)
	for _, route := range []struct {
		pattern string
		h       func(http.ResponseWriter, *http.Request)
	}{
		{"GET /observability/events", p.routes.handleEvents},
		{"GET /observability/logs", p.routes.handleLogs},
		{"GET /observability/captures", p.routes.handleCaptures},
		{"GET /observability/requests", p.routes.handleRequests},
		{"GET /observability/approvals", p.routes.handleApprovals},
		{"GET /observability/env", p.routes.handleEnv},
	} {
		if err := api.RegisterRoute(route.pattern, route.h); err != nil {
			return fmt.Errorf("observability: register %s: %w", route.pattern, err)
		}
	}
	return api.RegisterLifecycle("ring",
		func(ctx context.Context, deps core.StartDeps) error {
			p.rec.Start()
			p.capRec.Start()
			return nil
		},
		func() error {
			p.rec.Stop()
			p.capRec.Stop()
			return nil
		})
}
