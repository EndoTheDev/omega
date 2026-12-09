// Package web is the web tools module: the web.search and web.fetch tool pair.
// The module owns the pair, so the settings switch owns it too - off, the model is
// offered neither tool.
package web

import (
	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// Plugin adapts the web tools into omega's plugin system.
type Plugin struct{}

var _ agent.Plugin = (*Plugin)(nil)

// NewPlugin returns a web Plugin instance.
func NewPlugin() *Plugin { return &Plugin{} }

func (p *Plugin) Name() string { return "web" }

// Description implements agent.Describer.
func (p *Plugin) Description() string {
	return "web: web search and page fetch over the configured provider"
}

// ConfigKey names the config section this plugin reads from ctx.Configs.
func (p *Plugin) ConfigKey() string { return "web" }

// Provides lists the seams this plugin mounts.
func (p *Plugin) Provides() []string { return nil }

// Requires lists seams that must be mounted before this plugin.
func (p *Plugin) Requires() []string { return nil }

// Toggleable marks the web module: the switch owns both tools.
func (p *Plugin) Toggleable() bool { return true }

// MountWithAPI registers the pair on the extension surface. The mount journal owns both
// registrations, so a dismount removes exactly them.
func (p *Plugin) MountWithAPI(ctx *core.Context, api *agent.ExtensionAPI) error {
	cfg := Default()
	if c, ok := ctx.Configs["web"].(Config); ok {
		cfg = c
	}
	wt := newWebTools(cfg)
	for name, tool := range wt.Tools() {
		if err := api.RegisterTool(name, tool); err != nil {
			return err
		}
	}
	return nil
}
