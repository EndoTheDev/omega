// Package hellocapsule is the worked capsule from docs/sdk.md: one tool, one command
// and one offered service. It sits under docs/examples so it never joins the capsule
// registry or the nm-purity rotation; go build ./... still compiles it, so it cannot
// rot silently.
package hellocapsule

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// Plugin implements agent.Plugin.
type Plugin struct {
	greeting string
	logger   *memLogger
}

var _ agent.Plugin = (*Plugin)(nil)

// NewPlugin builds the capsule with the greeting every surface answers with.
func NewPlugin(greeting string) *Plugin {
	return &Plugin{greeting: greeting, logger: &memLogger{}}
}

func (*Plugin) Name() string { return "hellocapsule" }

// Provides lists the seams this capsule mounts: its tools, and the logger need it
// supplies.
func (*Plugin) Provides() []string { return []string{"tools", "logger"} }

// Requires names seams that must mount before this one. The capsule reads nothing, so
// the list is empty.
func (*Plugin) Requires() []string { return nil }

// MountWithAPI declares the surface and offers the supply. No background work starts
// here: anything that runs on its own goroutine rides api.RegisterLifecycle.
func (p *Plugin) MountWithAPI(ctx *core.Context, api *agent.ExtensionAPI) error {
	if err := api.RegisterTool("hellocapsule.greet", p.greetTool()); err != nil {
		return err
	}
	if err := api.RegisterCommand("/hello", "greet from the example capsule", nil, p.hello); err != nil {
		return err
	}
	return api.Offer("logger", p.logger)
}

func (p *Plugin) greetTool() core.Tool {
	return core.Tool{
		Description: "Greet a person by name.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name": map[string]any{
					"type":        "string",
					"description": "who to greet",
				},
			},
			"required": []string{"name"},
		},
		Run: func(ctx context.Context, args map[string]any) (string, error) {
			name, _ := args["name"].(string)
			name = strings.TrimSpace(name)
			if name == "" {
				return "", fmt.Errorf("hellocapsule.greet: name is required")
			}
			p.logger.Printf("greet name=%s", name)
			return p.greeting + ", " + name + "!", nil
		},
	}
}

func (p *Plugin) hello(ctx context.Context, name, args string) (core.CommandResult, error) {
	if name != "/hello" {
		return core.CommandResult{}, core.ErrCommandMiss
	}
	who := strings.TrimSpace(args)
	if who == "" {
		who = "world"
	}
	p.logger.Printf("hello args=%q", who)
	return core.CommandResult{Text: p.greeting + ", " + who + "!"}, nil
}

// memLogger satisfies agent.LoggerProvider structurally. It is offered under the
// "logger" need, so the loop's bind accepts it as the consumer face - the capsule never
// names that face.
type memLogger struct {
	mu    sync.Mutex
	lines []string
}

var _ agent.LoggerProvider = (*memLogger)(nil)

func (l *memLogger) Printf(format string, args ...any) { l.record("info", format, args...) }
func (l *memLogger) Warnf(format string, args ...any)  { l.record("warn", format, args...) }
func (l *memLogger) Errorf(format string, args ...any) { l.record("error", format, args...) }
func (l *memLogger) Close() error                      { return nil }

func (l *memLogger) record(level, format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, level+": "+fmt.Sprintf(format, args...))
}

// Lines returns a copy of the recorded lines, the surface the example test reads the
// offer through - the same way any consumer reads a service behind its own face.
func (l *memLogger) Lines() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.lines...)
}
