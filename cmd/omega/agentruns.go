package main

// agentruns.go: the host's per-agent run factory. Mounting is startup work, never per
// turn - the result is cached per agent name for the process lifetime, and its handles
// (store, logger) stay with it.

import (
	"context"
	"fmt"
	"sync"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// agentHomeRun is one agent home's built run config plus the mount it owns.
type agentHomeRun struct {
	agent  *agent.Agent
	logger agent.LoggerProvider
	reg    *agent.Registry
	ctx    *core.Context
}

// agentRuns is the per-name build cache. The daemon never closes it -
// the handles live as long as the process serves those homes; the
// factory's test does, so a temp home can be removed on windows.
type agentRuns struct {
	mu            sync.Mutex
	built         map[string]*agentHomeRun
	configPath    string
	appendPrompts []string
	trust         trustFlags
}

// agentRunFactory returns the AgentRunFactory closure the api server holds.
func agentRunFactory(configPath string, appendPrompts []string, trust trustFlags) func(context.Context, string) (*agent.Agent, error) {
	return newAgentRuns(configPath, appendPrompts, trust).agent
}

// newAgentRuns builds the per-name cache. The host wires both its run factory and its
// one-name release (the delete route's hook) from one cache.
func newAgentRuns(configPath string, appendPrompts []string, trust trustFlags) *agentRuns {
	return &agentRuns{configPath: configPath, appendPrompts: appendPrompts, trust: trust}
}

// agent builds (once) and returns the run agent for one agent home. A
// config the home's layer cannot parse is a hard error - running on half
// of one agent's config is worse than a loud stop.
func (c *agentRuns) agent(_ context.Context, name string) (*agent.Agent, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if run, ok := c.built[name]; ok {
		return run.agent, nil
	}
	cfg, err := LoadConfig(resolveConfigPath(c.configPath))
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	if err := resolveHomePaths(&cfg); err != nil {
		return nil, err
	}
	if err := ApplyAgentLayer(&cfg, omegaHome(), name); err != nil {
		return nil, fmt.Errorf("agent layer %s: %w", name, err)
	}
	ag, st, logger, pctx, reg, _, _, _, _, _, err := newAgent(cfg, c.configPath, c.appendPrompts, c.trust)
	if err != nil {
		return nil, fmt.Errorf("mount agent %s: %w", name, err)
	}
	// The fence: only the observability capture writer starts here. A capsule's own
	// handle (cron's runner, terminal's sessions) belongs to the daemon boot: some
	// resolve process-wide homes and would run a second copy beside the daemon's.
	if err := pctx.RunGroup().StartAll(context.Background(), core.StartDeps{
		Ctx:   pctx,
		Agent: ag,
		Store: st,
		Run:   context.Background(),
	}, "observability"); err != nil {
		_ = agent.DismountAll(reg, pctx)
		if logger != nil {
			logger.Close()
		}
		if st != nil && pctx.Services().Owner("store") == "host" {
			if closer, ok := st.(interface{ Close() error }); ok {
				_ = closer.Close()
			}
		}
		return nil, fmt.Errorf("start agent %s module lifecycle: %w", name, err)
	}
	if c.built == nil {
		c.built = map[string]*agentHomeRun{}
	}
	c.built[name] = &agentHomeRun{agent: ag, logger: logger, reg: reg, ctx: pctx}
	return ag, nil
}

// runInterruptedText is the result an unanswered call of a saved wire lands when a helper
// follow-up resumes it: the same wording the chat's boot sweep gives a result a restart
// lost.
const runInterruptedText = "[interrupted: the tool result was lost to a restart - the call never reported; inspect its effects and retry if needed]"

// createHelperSession records a helper's chat in the store the named agent opens. The
// session is the agent's own listed chat (the same door the agent roster's new chat uses):
// the store binds it to the agent name when it carries that surface.
func createHelperSession(ctx context.Context, st agent.StoreProvider, id, agentName string) error {
	if as, ok := st.(agent.AgentSessionStore); ok {
		if err := as.CreateAgentSession(ctx, id, "", "", agentName); err != nil {
			return fmt.Errorf("run: create helper session: %w", err)
		}
		return nil
	}
	if err := st.CreateSession(ctx, id, "", ""); err != nil {
		return fmt.Errorf("run: create helper session: %w", err)
	}
	return nil
}

// unfinishedResumeCalls is the helper's resume route: the saved wire's last assistant
// message asks for calls no result answered (the run that made them died mid-turn). Each
// call lands the interrupted result the chat's boot sweep gives a lost call, so the
// follow-up continues the same turn instead of handing the provider an unanswered call.
func unfinishedResumeCalls(history []core.Message) []agent.ResumeCall {
	answered := map[string]bool{}
	for _, msg := range history {
		switch m := msg.(type) {
		case core.ToolResult:
			answered[m.ToolCallID] = true
		case core.YieldResult:
			answered[m.ToolCallID] = true
		}
	}
	for i := len(history) - 1; i >= 0; i-- {
		a, ok := history[i].(core.Assistant)
		if !ok || len(a.ToolCalls) == 0 {
			continue
		}
		var out []agent.ResumeCall
		for _, call := range a.ToolCalls {
			if call.ID == "" || answered[call.ID] {
				continue
			}
			res := core.NewToolResult(runInterruptedText, call.ID, true)
			out = append(out, agent.ResumeCall{ToolCall: call, Result: &res})
		}
		return out
	}
	return nil
}

// close dismounts every home this cache built - the store handles, the
// module registrations and the goroutine fence go back to the unmounted
// census. Only a caller that owns a process-lifetime boundary needs it
// (the daemon's handles live as long as it serves the homes).
func (c *agentRuns) close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	var first error
	for name, run := range c.built {
		if err := c.teardown(name, run); err != nil && first == nil {
			first = err
		}
		delete(c.built, name)
	}
	return first
}

// release dismounts ONE home this cache built and drops its entry: the same teardown
// close gives every entry, on a name the delete route is about to remove. A name the
// cache never built is a no-op.
func (c *agentRuns) release(name string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	run, ok := c.built[name]
	if !ok {
		return nil
	}
	delete(c.built, name)
	return c.teardown(name, run)
}

// teardown stops one entry's lifecycle, dismounts its modules and closes the handles
// the host owns (the log writer and the store supply).
func (c *agentRuns) teardown(name string, run *agentHomeRun) error {
	var first error
	if run.ctx != nil {
		if err := run.ctx.RunGroup().StopAll("observability"); err != nil && first == nil {
			first = fmt.Errorf("stop agent %s module lifecycle: %w", name, err)
		}
	}
	if err := agent.DismountAll(run.reg, run.ctx); err != nil && first == nil {
		first = fmt.Errorf("dismount agent %s: %w", name, err)
	}
	// The log handle is host-owned too (the module teardown never closes data).
	if run.logger != nil {
		if err := run.logger.Close(); err != nil && first == nil {
			first = fmt.Errorf("close agent %s log: %w", name, err)
		}
	}
	if run.ctx != nil && run.ctx.Services().Owner("store") == "host" {
		if closer, ok := run.ctx.Services().Resolve("store").(interface{ Close() error }); ok {
			if err := closer.Close(); err != nil && first == nil {
				first = fmt.Errorf("close agent %s store supply: %w", name, err)
			}
		}
	}
	return first
}
