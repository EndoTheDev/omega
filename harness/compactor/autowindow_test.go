package compactor

import (
	"context"
	"testing"

	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/testutil"
	"github.com/EndoTheDev/omega/llm"
)

// contextWindowProvider wraps a provider with a forced ModelInfo result.
type contextWindowProvider struct {
	agent.Provider
	info  llm.ModelInfo
	err   error
	calls int
}

func (p *contextWindowProvider) ModelInfo() (llm.ModelInfo, error) {
	p.calls++
	return p.info, p.err
}

func autoTestCompactor(p *contextWindowProvider, threshold float64) *Compactor {
	return &Compactor{
		provider:   p,
		config:     agent.CompactionConfig{Enabled: true, Threshold: threshold, KeepLast: 1},
		autoWindow: 100000,
	}
}

// Auto probe feeds the budget.
var autoMsgs = []core.Message{
	core.NewUser("first padded message: the live head"),
	core.NewUser(strings_repeat("middle filler ", 700)),
	core.NewUser("middle filler two padded"),
	core.NewUser("last padded message to survive keep_last"),
}

func strings_repeat(s string, n int) string {
	out := ""
	for i := 0; i < n; i++ {
		out += s
	}
	return out
}

func TestAutoWindowDrivesBudget(t *testing.T) {
	c := autoTestCompactor(&contextWindowProvider{}, 0.6)
	if w := c.window(); w != 100000 {
		t.Fatalf("window() = %d, want 100000 (manual > 0 wins)", w)
	}
	if got := c.config.BudgetWith(c.window()); got != 50169 {
		t.Fatalf("budget against probed window = %d, want 50169", got)
	}
}

func TestManualOverrideWins(t *testing.T) {
	c := autoTestCompactor(&contextWindowProvider{}, 0.6)
	c.config.ContextWindow = 32768
	if w := c.window(); w != 32768 {
		t.Fatalf("window() = %d, want 32768", w)
	}
	if got := c.config.BudgetWith(c.window()); got != 9830 {
		// 32768 - 16384 = 16384; 16384 * 0.6 = 9830.4 -> 9830 (trunc)
		t.Fatalf("budget = %d, want 9830", got)
	}
}

func TestAutoWindowZeroFallsBack(t *testing.T) {
	c := autoTestCompactor(&contextWindowProvider{}, 0.6)
	c.autoWindow = 0 // probe found nothing
	if w := c.window(); w != 0 {
		t.Fatalf("window() = %d, want 0", w)
	}
	// BudgetWith falls back to DefaultContextWindow 32768; reserve 16384 eats exactly.
	if got := c.config.BudgetWith(c.window()); got != 9830 {
		t.Fatalf("budget = %d, want 9830", got)
	}
}

func TestSetConfigKeepsAutoWindow(t *testing.T) {
	c := autoTestCompactor(&contextWindowProvider{}, 0.6)
	c.SetConfig(agent.CompactionConfig{Enabled: true, Threshold: 1})
	if c.AutoWindow() != 100000 {
		t.Fatalf("AutoWindow changed by SetConfig: %d", c.AutoWindow())
	}
	if w := c.window(); w != 100000 {
		t.Fatalf("window() after SetConfig = %d, want 100000", w)
	}
}

func TestCompactUsesProbedWindow(t *testing.T) {
	summary := "summary text"
	provider := &contextWindowProvider{
		Provider: testutil.New[agent.Provider]("test",
			core.ResponseChunk{Type: "response_chunk", Content: summary},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		),
	}
	c := &Compactor{
		provider:   provider,
		config:     agent.CompactionConfig{Enabled: true, Threshold: 1.0, KeepLast: 1},
		autoWindow: 3000,
	}
	msgs := []core.Message{
		core.NewUser("head message kept"),
		core.NewUser(strings_repeat("filler ", 1200)),
		core.NewUser("middle filler two"),
		core.NewUser("tail message kept"),
	}
	out, err := c.Compact(context.Background(), msgs)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 4 {
		t.Fatalf("expected compacted 4 messages (head + carrier pair + kept tail), got %d", len(out))
	}
	if !agent.IsCarrierResult(out[2]) || agent.MessageText(out[2]) != summary {
		t.Fatalf("out[2] = %q, want the summary carrier", agent.MessageText(out[2]))
	}
}

func TestMountProbesAutoWindowOnlyWhenConfigZero(t *testing.T) {
	p := &contextWindowProvider{info: llm.ModelInfo{ContextWindow: 123456}}
	ctx := &core.Context{Configs: map[string]any{"compactor": agent.CompactionConfig{ContextWindow: 0}}}
	ctx.ApplyOffer("provider", "provider", p)

	plugin := &Plugin{}
	if _, err := agent.MountAllAPI([]agent.Plugin{stubProvides{plugin: plugin, seam: "provider"}, plugin}, ctx, nil, nil); err != nil {
		t.Fatal(err)
	}
	c, ok := ctx.Services().Resolve("compactor").(*Compactor)
	if !ok {
		t.Fatal("Mount did not install the compactor")
	}
	if c.AutoWindow() != 123456 || p.calls != 1 {
		t.Fatalf("auto probe: AutoWindow=%d calls=%d, want 123456/1", c.AutoWindow(), p.calls)
	}

	p2 := &contextWindowProvider{info: llm.ModelInfo{ContextWindow: 999999}}
	ctx2 := &core.Context{Configs: map[string]any{"compactor": agent.CompactionConfig{ContextWindow: 32768}}}
	ctx2.ApplyOffer("provider", "provider", p2)
	if _, err := agent.MountAllAPI([]agent.Plugin{stubProvides{plugin: &Plugin{}, seam: "provider"}, &Plugin{}}, ctx2, nil, nil); err != nil {
		t.Fatal(err)
	}
	c2, ok := ctx2.Services().Resolve("compactor").(*Compactor)
	if !ok {
		t.Fatal("compactor offer missing")
	}
	if c2.AutoWindow() != 0 || p2.calls != 0 {
		t.Fatalf("manual config probed: AutoWindow=%d calls=%d, want 0/0", c2.AutoWindow(), p2.calls)
	}
}

func TestMountProbeFailureStillBoots(t *testing.T) {
	p := &contextWindowProvider{err: context.DeadlineExceeded}
	ctx := &core.Context{Configs: map[string]any{"compactor": agent.CompactionConfig{ContextWindow: 0}}}
	ctx.ApplyOffer("provider", "provider", p)
	if _, err := agent.MountAllAPI([]agent.Plugin{stubProvides{plugin: &Plugin{}, seam: "provider"}, &Plugin{}}, ctx, nil, nil); err != nil {
		t.Fatalf("Mount must not fail on probe error: %v", err)
	}
	c := ctx.Services().Resolve("compactor").(*Compactor)
	if c.AutoWindow() != 0 {
		t.Fatalf("AutoWindow = %d, want 0", c.AutoWindow())
	}
	// Budget resolves through the DefaultContextWindow fallback.
	if got := c.config.BudgetWith(c.window()); got != 0 {
		t.Fatalf("budget = %d, want 0", got)
	}
}
