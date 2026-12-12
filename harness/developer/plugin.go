package developer

import (
	"context"
	"fmt"
	"net/http"
	"sync"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// Plugin is the developer capsule: the developer panel, its four read-only views and the
// live capture ring those views read. It is TOGGLEABLE - off removes the panel, its routes
// and the ring. The model-call recording itself is not here: the observability capsule
// writes the session-file copy always on, so a model call is on record with this module
// off.
//
// Home is the omega home the host resolves: the approvals view reads the trust capsule's
// verdict trail by its path (no module imports another), and the host is the one place
// that knows the home.
type Plugin struct {
	home   string
	ring   *CaptureRing
	obs    *captureObserver
	routes *Routes
	once   sync.Once
}

var _ agent.Plugin = (*Plugin)(nil)

func NewPlugin(home string) *Plugin {
	ring := NewCaptureRing(CaptureRingCap)
	return &Plugin{home: home, ring: ring, obs: newCaptureObserver(ring)}
}

func (p *Plugin) Name() string { return "developer" }

func (p *Plugin) Description() string {
	return "developer: the developer panel (received wire, step details, request log, environment) and the live capture ring its views read"
}

func (p *Plugin) ConfigKey() string { return "" }

func (p *Plugin) Provides() []string { return nil }

func (p *Plugin) Requires() []string { return nil }

func (p *Plugin) Toggleable() bool { return true }

// MountWithAPI implements agent.APIPlugin. The ring observer is a Context subscription,
// which carries no undo: it is registered ONCE per plugin (a runtime re-enable remounts
// this same instance) and the lifecycle handle arms and disarms the fill, so a dismounted
// module's leftover closure costs one atomic read per event and writes nothing.
func (p *Plugin) MountWithAPI(ctx *core.Context, api *agent.ExtensionAPI) error {
	p.routes = newRoutes(ctx, p.ring, p.home)
	p.once.Do(func() { ctx.AddSessionEventObserver(p.obs.Observe) })
	for _, route := range []struct {
		pattern string
		h       func(http.ResponseWriter, *http.Request)
	}{
		{"GET /developer/captures", p.routes.handleCaptures},
		{"GET /developer/requests", p.routes.handleRequests},
		{"GET /developer/approvals", p.routes.handleApprovals},
		{"GET /developer/env", p.routes.handleEnv},
	} {
		if err := api.RegisterRoute(route.pattern, route.h); err != nil {
			return fmt.Errorf("developer: register %s: %w", route.pattern, err)
		}
	}
	return api.RegisterLifecycle("captures",
		func(context.Context, core.StartDeps) error {
			p.obs.Arm()
			return nil
		},
		func() error {
			p.obs.Disarm()
			return nil
		})
}
