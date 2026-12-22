// Package testutil carries the scripted provider fake the suites share. It
// parameterizes the fake on the provider interface its consumer passes rather
// than importing that package: agent's own tests could not import a package
// that imports agent (import cycle), and both sides need the same fake.
package testutil

import (
	"context"
	"sync"
	"time"

	"github.com/EndoTheDev/omega/core"
)

// Fake is a provider that replays a scripted event sequence. P is the
// consumer's provider interface (agent.Provider); the copy methods return it,
// which is what the parameter is for.
type Fake[P any] struct {
	// mu guards the mutable fields and the exported Last* snapshots: a live run's
	// Stream writes them while a probe copies the provider through WithModel.
	mu                 sync.Mutex
	modelName          string
	script             []core.ProviderStreamEvent
	scripts            [][]core.ProviderStreamEvent // per-call scripts; the last repeats
	delay              time.Duration
	calls              int
	lastRequestedLevel string
	LastMessages       []core.Message
	// LastTools is the tool schema list the last Stream call carried: the request boundary
	// proof - a run with no offered tools sends an empty block.
	LastTools []core.ToolSchema
	// instances carries the named fakes the Instance resolver serves. Nil = no instances;
	// a nil-map copy in WithModel/WithThinkingLevel keeps resolving the same set.
	instances map[string]P
}

// New creates a Fake that replays script in order on each Stream.
func New[P any](model string, script ...core.ProviderStreamEvent) *Fake[P] {
	return &Fake[P]{modelName: model, script: script}
}

// NewScripts creates a Fake that replays each script in order.
func NewScripts[P any](model string, scripts ...[]core.ProviderStreamEvent) *Fake[P] {
	return &Fake[P]{modelName: model, scripts: scripts}
}

// WithDelay returns a copy of the provider that sleeps delay before emitting.
// The copy is built under the lock field by field: a separate provider, not a
// view of the original's mutable fields.
func (p *Fake[P]) WithDelay(delay time.Duration) *Fake[P] {
	p.mu.Lock()
	defer p.mu.Unlock()
	return &Fake[P]{
		modelName:          p.modelName,
		script:             p.script,
		scripts:            p.scripts,
		delay:              delay,
		calls:              p.calls,
		lastRequestedLevel: p.lastRequestedLevel,
		LastMessages:       p.LastMessages,
		LastTools:          p.LastTools,
		instances:          p.instances,
	}
}

// Calls returns the number of Stream calls made. Safe to read after the caller has
// drained a stream channel: the counter increments before the channel closes.
func (p *Fake[P]) Calls() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

// ModelName returns the model name used by this provider.
func (p *Fake[P]) ModelName() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.modelName
}

// SetThinkingLevel is a mutating setter for live toggles.
func (p *Fake[P]) SetThinkingLevel(level string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lastRequestedLevel = level
}

// ThinkingLevel returns the level this provider (or the copy it came from) carries.
func (p *Fake[P]) ThinkingLevel() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lastRequestedLevel
}

// WithModel returns a copy of the provider serving model, taken under the lock.
func (p *Fake[P]) WithModel(model string) P {
	p.mu.Lock()
	defer p.mu.Unlock()
	return any(&Fake[P]{
		modelName:          model,
		script:             p.script,
		scripts:            p.scripts,
		delay:              p.delay,
		calls:              p.calls,
		lastRequestedLevel: p.lastRequestedLevel,
		LastMessages:       p.LastMessages,
		LastTools:          p.LastTools,
		instances:          p.instances,
	}).(P)
}

// WithThinkingLevel returns a copy of the provider at the given thinking level,
// taken under the lock.
func (p *Fake[P]) WithThinkingLevel(level string) P {
	p.mu.Lock()
	defer p.mu.Unlock()
	return any(&Fake[P]{
		modelName:          p.modelName,
		script:             p.script,
		scripts:            p.scripts,
		delay:              p.delay,
		calls:              p.calls,
		lastRequestedLevel: level,
		LastMessages:       p.LastMessages,
		LastTools:          p.LastTools,
		instances:          p.instances,
	}).(P)
}

// Instance returns the named instance fake, implementing agent.ProviderInstances.
func (p *Fake[P]) Instance(name string) (P, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	inst, ok := p.instances[name]
	return inst, ok
}

// SetInstances installs named instance fakes for the Instance resolver.
func (p *Fake[P]) SetInstances(byName map[string]P) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.instances = byName
}

// ListModels returns a hardcoded list for testing.
func (p *Fake[P]) ListModels() ([]string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return []string{p.modelName, "other-model"}, nil
}

// ModelInfo returns a fixed context window for testing.
func (p *Fake[P]) ModelInfo() (core.ModelInfo, error) {
	return core.ModelInfo{ContextWindow: 8192}, nil
}

// Stream replays the scripted events on a channel, respecting context cancellation.
func (p *Fake[P]) Stream(ctx context.Context, messages []core.Message, tools []core.ToolSchema) <-chan core.ProviderStreamEvent {
	p.mu.Lock()
	p.LastMessages = messages
	p.LastTools = tools
	script := p.script
	if p.scripts != nil {
		index := p.calls
		if index >= len(p.scripts) {
			index = len(p.scripts) - 1
		}
		if index >= 0 {
			script = p.scripts[index]
		}
	}
	delay := p.delay
	p.mu.Unlock()
	events := make(chan core.ProviderStreamEvent)
	go func() {
		defer close(events)
		for _, event := range script {
			if delay > 0 {
				select {
				case <-ctx.Done():
					return
				case <-time.After(delay):
				}
			}
			select {
			case <-ctx.Done():
				return
			case events <- event:
			}
		}
		p.mu.Lock()
		p.calls++
		p.mu.Unlock()
	}()
	return events
}
