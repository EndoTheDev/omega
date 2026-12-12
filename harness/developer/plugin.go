package developer

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"net/http"
	"sync"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// skillFS carries the omega-development rule set: the main skill and its six parts,
// plain markdown, offered through the skills service at mount.
//
//go:embed all:skills
var skillFS embed.FS

// skillContributor is the consumer-owned face of the skills service. A capsule that
// brings skills is named only by this interface, so no core type carries the contract.
type skillContributor interface {
	ContributeSkills(module string, root fs.FS) error
	WithdrawSkills(module string)
}

// Plugin is the developer capsule: the developer panel, its four read-only views, the
// live capture ring those views read and the omega-development skill set. It is
// TOGGLEABLE - off removes the panel, its routes, the ring and the skill set. The
// model-call recording itself is not here: the observability capsule writes the
// session-file copy always on, so a model call is on record with this module off.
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
	return "developer: the developer panel (received wire, step details, request log, environment), the live capture ring its views read and the omega-development skill set"
}

func (p *Plugin) ConfigKey() string { return "" }

func (p *Plugin) Provides() []string { return nil }

// Requires names the skills seam: the mount hands that service the skill folder below,
// so the edge is what puts skills ahead of this capsule in the mount order.
func (p *Plugin) Requires() []string { return []string{"skills"} }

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
	if err := p.contributeSkills(ctx); err != nil {
		return err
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

// contributeSkills hands the skills service this capsule's rule set. The seam is required
// (Requires), so an offer that carries no contribution face is a boot failure naming it.
func (p *Plugin) contributeSkills(ctx *core.Context) error {
	svc, ok := ctx.Services().Resolve("skills").(skillContributor)
	if !ok {
		return fmt.Errorf(`seam "skills": the offer carries no skill contribution face`)
	}
	root, err := fs.Sub(skillFS, "skills")
	if err != nil {
		return fmt.Errorf("developer: skill tree: %w", err)
	}
	if err := svc.ContributeSkills(p.Name(), root); err != nil {
		return fmt.Errorf("developer: contribute skills: %w", err)
	}
	return nil
}

// Dismount withdraws the rule set, so a module that is switched off takes its skills with
// it. The service is resolved live: a skills capsule that went first leaves nothing to
// withdraw.
func (p *Plugin) Dismount(ctx *core.Context) error {
	if svc, ok := ctx.Services().Resolve("skills").(skillContributor); ok {
		svc.WithdrawSkills(p.Name())
	}
	return nil
}
