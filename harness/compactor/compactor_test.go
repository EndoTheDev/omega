package compactor

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/testutil"
	"github.com/EndoTheDev/omega/harness/files"

	"github.com/EndoTheDev/omega/core"
)

var _ agent.CompactionProvider = (*Compactor)(nil)
var _ agent.ContextCompactor = (*Compactor)(nil)
var _ agent.Plugin = (*Plugin)(nil)

// sessionCtx is a run context with a session id: the growth gate keys its baseline by it.
func sessionCtx(id string) context.Context {
	return agent.WithSessionID(context.Background(), id)
}

// longWire builds a wire a compact is worth running on: a first user message, then n
// messages of size characters each. 4 chars = 1 token (agent.EstimateTokens).
func longWire(n, size int) []core.Message {
	out := []core.Message{core.NewUser("the opening request")}
	for i := 0; i < n; i++ {
		out = append(out, core.NewUser(strings.Repeat("x", size)))
	}
	return out
}

func summarizer(summary string) *testutil.Fake[agent.Provider] {
	return testutil.New[agent.Provider]("test",
		core.ResponseChunk{Type: "response_chunk", Content: summary},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	)
}

// summarizerPrompt returns the single user prompt the compactor handed its provider.
func summarizerPrompt(t *testing.T, provider *testutil.Fake[agent.Provider]) string {
	t.Helper()
	if len(provider.LastMessages) != 1 {
		t.Fatalf("expected 1 message to the summarizer, got %d", len(provider.LastMessages))
	}
	user, ok := provider.LastMessages[0].(core.User)
	if !ok {
		t.Fatalf("expected user message to the summarizer, got %T", provider.LastMessages[0])
	}
	return user.Content
}

func TestCompactDisabled(t *testing.T) {
	c := &Compactor{provider: summarizer("a summary"), config: agent.CompactionConfig{Enabled: false}}
	msgs := longWire(10, 6000)
	out, err := c.Compact(sessionCtx("s"), msgs)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != len(msgs) {
		t.Fatalf("disabled compact = %d messages, want the %d untouched", len(out), len(msgs))
	}
}

func TestCompactUnderBudget(t *testing.T) {
	c := &Compactor{
		provider: summarizer("a summary"),
		config: agent.CompactionConfig{
			Enabled: true, Threshold: 0.6, ContextWindow: 32768, KeepLast: 1,
		},
	}
	msgs := []core.Message{core.NewUser("short")}
	out, err := c.Compact(sessionCtx("s"), msgs)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 {
		t.Fatalf("expected 1 message (under budget), got %d", len(out))
	}
}

// TestCompactCarriesTheSummaryAtTheTail is the carrier law: the compact answers the head, a
// compress call + its result, then the retained tail - never a rewritten head.
func TestCompactCarriesTheSummaryAtTheTail(t *testing.T) {
	c := &Compactor{
		provider: summarizer("This is a summary."),
		config: agent.CompactionConfig{
			Enabled: true, Threshold: 0.6, ContextWindow: 32768, KeepLast: 2,
		},
	}
	msgs := longWire(10, 6000)
	out, err := c.Compact(sessionCtx("s"), msgs)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 5 {
		t.Fatalf("compact = %d messages, want 5 (head + carrier pair + kept tail)", len(out))
	}
	if !agent.IsCarrierCall(out[1]) {
		t.Fatalf("out[1] = %T, want the compress call", out[1])
	}
	if !agent.IsCarrierResult(out[2]) {
		t.Fatalf("out[2] = %T, want the summary carrier", out[2])
	}
	if got := agent.MessageText(out[2]); got != "This is a summary." {
		t.Fatalf("summary = %q, want the provider's answer", got)
	}
	if got := agent.MessageText(out[4]); got != agent.MessageText(msgs[len(msgs)-1]) {
		t.Fatalf("tail = %q, want the last message verbatim", got)
	}
}

// TestGrowthGatePaces pins the pacing: a context that did not grow since the last compact
// is not compacted again, and a grown one is.
func TestGrowthGatePaces(t *testing.T) {
	c := &Compactor{
		provider: summarizer("a summary"),
		config: agent.CompactionConfig{
			Enabled: true, Threshold: 0.6, ContextWindow: 32768, KeepLast: 2,
		},
	}
	ctx := sessionCtx("pace")
	msgs := longWire(10, 6000)
	if out, err := c.Compact(ctx, msgs); err != nil || len(out) >= len(msgs) {
		t.Fatalf("first sight did not compact: %d messages, err %v", len(out), err)
	}
	// Pace on a 32K window: budget/2 = 4915 tokens of growth. A context over budget whose
	// baseline is close enough that the growth stays under the pace is left alone.
	wire := longWire(10, 6000)
	tokens := agent.EstimateTokens(wire)
	c.mu.Lock()
	c.baseline = map[string]int{"pace": tokens - 3000}
	c.mu.Unlock()
	if plan := c.PlanCompact(ctx, agent.CompactRequest{Wire: wire, LiveStart: 1, Keep: -1}); plan.Fire {
		t.Fatalf("a 3000-token growth earned a compact: %+v", plan)
	}
	c.mu.Lock()
	c.baseline = map[string]int{"pace": tokens - 6000}
	c.mu.Unlock()
	if plan := c.PlanCompact(ctx, agent.CompactRequest{Wire: wire, LiveStart: 1, Keep: -1}); !plan.Fire {
		t.Fatalf("a 6000-token growth did not earn a compact: %s", plan.Why)
	}
}

// TestFirstSightMassBypass pins the bypass: a session never seen before that is already
// over budget compacts on the first decision instead of waiting for growth.
func TestFirstSightMassBypass(t *testing.T) {
	c := &Compactor{
		provider: summarizer("a summary"),
		config: agent.CompactionConfig{
			Enabled: true, Threshold: 0.6, ContextWindow: 32768, KeepLast: 2,
		},
	}
	plan := c.PlanCompact(sessionCtx("fresh"), agent.CompactRequest{Wire: longWire(10, 6000), LiveStart: 1, Keep: -1})
	if !plan.Fire {
		t.Fatalf("first sight over budget refused: %s", plan.Why)
	}
}

// TestBenefitFloor pins the zero-yield guard: a context over budget whose compactable
// middle is too small to pay for its summary never compacts - it would churn the cache and
// save nothing.
func TestBenefitFloor(t *testing.T) {
	c := &Compactor{
		provider: summarizer("a summary"),
		config: agent.CompactionConfig{
			Enabled: true, Threshold: 0.01, ContextWindow: 100, KeepLast: 1, ReserveTokens: 1,
		},
	}
	// 3 messages of 4 tokens each: the middle is 4 tokens, far under the 5000 floor.
	msgs := []core.Message{core.NewUser("aaaa"), core.NewUser("bbbb"), core.NewUser("cccc")}
	plan := c.PlanCompact(sessionCtx("tiny"), agent.CompactRequest{Wire: msgs, LiveStart: 1, Keep: -1})
	if plan.Fire {
		t.Fatalf("a 4-token middle earned a compact: %+v", plan)
	}
	if !strings.Contains(plan.Why, "under the") {
		t.Fatalf("refusal = %q, want the benefit floor named", plan.Why)
	}
}

// TestCompactNowIgnoresTheGate pins the user trigger: an explicit compact outranks the
// nudge's veto, so the same short conversation the gate leaves alone still compacts.
func TestCompactNowIgnoresTheGate(t *testing.T) {
	provider := summarizer("manual summary")
	c := &Compactor{
		provider: provider,
		config:   agent.CompactionConfig{Enabled: true, Threshold: 0.6, ContextWindow: 32768, KeepLast: 2},
	}
	msgs := []core.Message{
		core.NewUser("one"), core.NewAssistant("two"), core.NewUser("three"),
		core.NewAssistant("four"), core.NewUser("five"),
		core.NewUser("six"), core.NewAssistant("seven"), core.NewUser("eight"),
		core.NewAssistant("nine"), core.NewUser("ten"),
	}
	auto, err := c.Compact(sessionCtx("m"), msgs)
	if err != nil {
		t.Fatal(err)
	}
	if len(auto) != len(msgs) {
		t.Fatalf("automatic compact = %d rows, want the budget to leave all %d alone", len(auto), len(msgs))
	}

	answer, err := c.CompactNow(context.Background(), agent.CompactRequest{Wire: msgs, LiveStart: 1, Keep: -1})
	if err != nil {
		t.Fatalf("CompactNow: %v", err)
	}
	// A keep of 2 is 2 turns, and the last 2 turns of this wire hold 3 rows.
	if answer.Summary != "manual summary" || answer.Keep != 3 {
		t.Fatalf("answer = %+v, want the summary and the 3 rows of the 2 kept turns", answer)
	}
	prompt := summarizerPrompt(t, provider)
	for _, want := range []string{"- [assistant] two", "- [user] three", "- [assistant] four", "- [user] six", "- [assistant] seven"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the compact left %q out of the summary\nprompt:\n%s", want, prompt)
		}
	}
	for _, banned := range []string{"- [user] one", "- [user] eight", "- [user] ten"} {
		if strings.Contains(prompt, banned) {
			t.Errorf("%q is head or kept verbatim, so it must not be summarized\nprompt:\n%s", banned, prompt)
		}
	}
}

// TestCompactNowFloor pins the refusal: a conversation that is all head and retained tail
// has no middle, so there is no summary to be had.
func TestCompactNowFloor(t *testing.T) {
	c := &Compactor{
		provider: summarizer("a summary"),
		config:   agent.CompactionConfig{Enabled: true, KeepLast: 2},
	}
	answer, err := c.CompactNow(context.Background(), agent.CompactRequest{
		Wire:      []core.Message{core.NewUser("one"), core.NewAssistant("two"), core.NewUser("three")},
		LiveStart: 1, Keep: -1,
	})
	if err != nil {
		t.Fatalf("CompactNow: %v", err)
	}
	if answer.Summary != "" {
		t.Fatalf("summary = %q, want nothing to summarize (1 head + 2 kept)", answer.Summary)
	}
}

// TestCompactNowDisabled pins the switched-off compactor: no summary, so no compact.
func TestCompactNowDisabled(t *testing.T) {
	c := &Compactor{provider: summarizer("a summary"), config: agent.CompactionConfig{Enabled: false, KeepLast: 1}}
	answer, err := c.CompactNow(context.Background(), agent.CompactRequest{
		Wire:      []core.Message{core.NewUser("one"), core.NewAssistant("two"), core.NewUser("three")},
		LiveStart: 1, Keep: -1,
	})
	if err != nil {
		t.Fatalf("CompactNow: %v", err)
	}
	if answer.Summary != "" {
		t.Fatalf("summary = %q, want nothing (compaction is off)", answer.Summary)
	}
}

// fakeRecorder stands in for the store half: it records what the run hands it.
type fakeRecorder struct {
	summary string
	keep    int
	calls   int
	block   core.ContextBlock
	err     error
}

func (f *fakeRecorder) RecordCompact(_ context.Context, summary string, keep int, nums agent.CompactNums) (core.ContextBlock, error) {
	f.calls++
	f.summary, f.keep = summary, keep
	f.block.Before, f.block.After = nums.Before, nums.After
	return f.block, f.err
}

// TestCompactRecordsThroughTheRecorder pins the durable half of an in-run compact: the
// block lands in the store, and the in-memory carrier carries its real span.
func TestCompactRecordsThroughTheRecorder(t *testing.T) {
	rec := &fakeRecorder{block: core.ContextBlock{ID: "blk-9", From: 2, To: 9}}
	ctx := agent.WithCompactRecorder(sessionCtx("rec"), rec)
	c := &Compactor{
		provider: summarizer("a summary"),
		config:   agent.CompactionConfig{Enabled: true, Threshold: 0.6, ContextWindow: 32768, KeepLast: 2},
	}
	out, err := c.Compact(ctx, longWire(10, 6000))
	if err != nil {
		t.Fatal(err)
	}
	if rec.calls != 1 || rec.summary != "a summary" || rec.keep != 2 {
		t.Fatalf("recorder saw %d calls (summary %q, keep %d), want one compact with keep 2", rec.calls, rec.summary, rec.keep)
	}
	call := out[1].(core.Assistant)
	if got := call.ToolCalls[0].Arguments["from"]; got != core.MsgID(2) {
		t.Fatalf("carrier from = %v, want the block's real span", got)
	}
}

// TestSummarizeDoctrinePrompt pins the KEEP/DROP doctrine. The doctrine is the
// deliverable - the controlled evidence credited it with ~62% of the re-fetch reduction -
// so a rewrite that silently drops a KEEP/DROP class or leaks the fill percentage must go
// red HERE, not in production summaries.
func TestSummarizeDoctrinePrompt(t *testing.T) {
	provider := summarizer("compacted.")
	c := &Compactor{
		provider: provider,
		config: agent.CompactionConfig{
			Enabled: true, Threshold: 0.6, ContextWindow: 32768, KeepLast: 1, ReserveTokens: 1,
		},
	}
	msgs := []core.Message{
		core.NewUser("first message long enough to exceed tiny budget"),
		core.NewUser("middle alpha"),
		core.NewUser("middle beta"),
		core.NewUser("last message also long enough"),
	}
	if _, err := c.CompactNow(sessionCtx("doctrine"), agent.CompactRequest{Wire: msgs, LiveStart: 1, Keep: -1}); err != nil {
		t.Fatal(err)
	}

	prompt := summarizerPrompt(t, provider)
	idx := strings.Index(prompt, "- [user]")
	if idx < 0 {
		t.Fatalf("prompt carries no compacted message lines: %q", prompt)
	}
	header := prompt[:idx]

	for _, want := range []string{
		"Summarize the conversation below for a context compaction",
		"the only thing that survives a compaction",
		"KEEP VERBATIM:",
		"file paths with line numbers",
		"signatures and load-bearing code lines",
		"exact error strings",
		"decisions WITH their rationale",
		"exact values (names, ids, versions, flags)",
		"references to earlier turns by their position",
		"DROP:",
		"verbose tool output and long logs once their result is captured",
		"duplicate reads of the same content",
		"dead-end exploration",
		"LESSON of the dead end",
		"commit lists",
		"greetings",
		"time-check turns",
		"descriptions of the system prompt",
		"STRUCTURE:",
		"order the summary to match the conversation's chronology",
		"output only the summary",
	} {
		if !strings.Contains(header, want) {
			t.Errorf("doctrine prompt lost %q\nheader:\n%s", want, header)
		}
	}

	// The no-fill-percentage rule: the prompt must never disclose how full the context is.
	if strings.ContainsRune(header, '%') {
		t.Errorf("doctrine prompt discloses a percentage\nheader:\n%s", header)
	}
	for _, banned := range []string{"fill", "context window", "tokens used"} {
		if strings.Contains(strings.ToLower(header), banned) {
			t.Errorf("doctrine prompt mentions %q\nheader:\n%s", banned, header)
		}
	}

	for _, want := range []string{"- [user] middle alpha", "- [user] middle beta"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt lost summarized line %q\nprompt:\n%s", want, prompt)
		}
	}
}

// TestLeanSummaryKeepsDecisionsAndDropsNoise is the lean-list ruling on a real-shaped chat:
// a greeting, a time check, a decision with its reason, a path with a line number, an exact
// error message and a commit list. The test decides "kept" and "dropped" by searching TEXT:
//   - kept: the fact itself appears in the material half of the prompt (the part after the
//     first "- [" line), so the model receives it, AND the instruction half carries the
//     clause that names its class in KEEP VERBATIM;
//   - dropped: the prompt half before the first "- [" line carries the clause that names
//     the class in DROP. The material still carries the greeting and the commit list -
//     the compact hands the model everything; the instruction is what tells it what a
//     summary keeps.
//
// A substring search is the witness here because the summary text comes from the scripted
// provider: the doctrine string is the deliverable the compact actually ships.
func TestLeanSummaryKeepsDecisionsAndDropsNoise(t *testing.T) {
	provider := summarizer("a lean summary")
	c := &Compactor{
		provider: provider,
		config:   agent.CompactionConfig{Enabled: true, KeepLast: 1},
	}
	commits := "6f2b1a4 fix the retry loop\n9c3d8e2 wire the backoff\n1a4b5c6 bump the version"
	wire := []core.Message{
		core.NewUser("the opening request"),
		core.NewUser("hi"),
		core.NewAssistant("Hello. What can I do for you?"),
		core.NewUser("what time is it"),
		core.NewAssistant("It is 12:03."),
		core.NewAssistant("Decision: keep the 2s backoff, because the upstream 429 window is 2s."),
		core.NewAssistant("The failure is at harness/compactor/compactor.go:261 with compactor: empty summary."),
		core.NewToolResult(commits, "c1", false),
		core.NewUser("continue"),
	}
	answer, err := c.CompactNow(sessionCtx("lean"), agent.CompactRequest{Wire: wire, LiveStart: 1, Keep: -1})
	if err != nil {
		t.Fatalf("CompactNow: %v", err)
	}
	if answer.Summary != "a lean summary" {
		t.Fatalf("summary = %q, want the provider's one answer", answer.Summary)
	}
	prompt := summarizerPrompt(t, provider)
	idx := strings.Index(prompt, "- [")
	if idx < 0 {
		t.Fatalf("prompt carries no material lines: %q", prompt)
	}
	instruction, material := prompt[:idx], prompt[idx:]

	// Kept: every load-bearing fact reached the summarizer and its KEEP clause exists.
	kept := []struct{ clause, fact string }{
		{"decisions WITH their rationale", "keep the 2s backoff, because the upstream 429 window is 2s"},
		{"file paths with line numbers", "harness/compactor/compactor.go:261"},
		{"exact error strings", "compactor: empty summary"},
		{"exact values (names, ids, versions, flags)", "2s"},
	}
	for _, k := range kept {
		if !strings.Contains(instruction, k.clause) {
			t.Errorf("the instruction lost the KEEP clause %q\ninstruction:\n%s", k.clause, instruction)
		}
		if !strings.Contains(material, k.fact) {
			t.Errorf("the compact left %q out of the material it hands the model\nmaterial:\n%s", k.fact, material)
		}
	}
	// Dropped: the two classes the ruling names carry their own DROP clause.
	for _, clause := range []string{"commit lists", "greetings, screenshots and time-check turns"} {
		if !strings.Contains(instruction, clause) {
			t.Errorf("the instruction lost the DROP clause %q\ninstruction:\n%s", clause, instruction)
		}
	}
	// The noise really is in front of the model, so it is the clause that drops it, not the
	// span arithmetic.
	for _, noise := range []string{"what time is it", "6f2b1a4 fix the retry loop"} {
		if !strings.Contains(material, noise) {
			t.Errorf("the test chat lost its noise line %q\nmaterial:\n%s", noise, material)
		}
	}
	// The instruction still asks for the summary only, and never for commentary about itself.
	for _, want := range []string{"no commentary about the summarization itself", "output only the summary"} {
		if !strings.Contains(instruction, want) {
			t.Errorf("the instruction lost %q\ninstruction:\n%s", want, instruction)
		}
	}
}

func TestPluginInterface(t *testing.T) {
	p := NewPlugin()
	if p.Name() != "compactor" {
		t.Fatalf("expected name %q, got %q", "compactor", p.Name())
	}
	if len(p.Provides()) != 1 || p.Provides()[0] != "compactor" {
		t.Fatalf("unexpected provides: %v", p.Provides())
	}
	if len(p.Requires()) != 1 || p.Requires()[0] != "provider" {
		t.Fatalf("unexpected requires: %v", p.Requires())
	}
}

// TestCompactCommand verifies /compact is registered and returns a run_compact.
func TestCompactCommand(t *testing.T) {
	p := NewPlugin()
	ctx := &core.Context{}
	ctx.ApplyOffer("provider", "test", testutil.New[agent.Provider]("test"))
	if _, err := agent.MountAllAPI([]agent.Plugin{stubProvides{plugin: p, seam: "provider"}, p}, ctx, nil, nil); err != nil {
		t.Fatalf("api mount: %v", err)
	}

	found := false
	for _, c := range ctx.Commands {
		if c.Name == "/compact" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("/compact command not registered")
	}

	result, err := ctx.CommandHandler(context.Background(), "/compact", "")
	if err != nil {
		t.Fatalf("CommandHandler: %v", err)
	}
	if len(result.Actions) != 1 || result.Actions[0].Type != "run_compact" {
		t.Fatalf("expected run_compact action, got %+v", result.Actions)
	}
}

// stubProvides satisfies a Requires edge in the mount set without registering anything.
type stubProvides struct {
	plugin agent.Plugin
	seam   string
}

func (s stubProvides) Name() string       { return "stub-" + s.seam }
func (s stubProvides) Provides() []string { return []string{s.seam} }
func (s stubProvides) Requires() []string { return nil }
func (s stubProvides) MountWithAPI(ctx *core.Context, api *agent.ExtensionAPI) error {
	_ = s.plugin
	return nil
}

// Mount satisfies the interface and registers nothing: the stub is never dispatched
// (the API mount wins).
func (s stubProvides) Mount(ctx *core.Context) error { return nil }

// numberedSummarizer is the summarizer with the model's own usage report: what it read and
// what it wrote, exactly as a real provider reports them.
func numberedSummarizer(summary string, read, written int) *testutil.Fake[agent.Provider] {
	return testutil.New[agent.Provider]("test",
		core.ResponseChunk{Type: "response_chunk", Content: summary},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop", PromptEvalCount: &read, EvalCount: &written},
	)
}

// TestCompactNowAnswersTheModelsOwnNumbers pins ruling 2 at the source: the compact reports
// the prompt the model READ and the completion it WROTE, never the text estimate.
func TestCompactNowAnswersTheModelsOwnNumbers(t *testing.T) {
	c := &Compactor{
		provider: numberedSummarizer("a summary", 4321, 77),
		config:   agent.CompactionConfig{Enabled: true, KeepLast: 2},
	}
	answer, err := c.CompactNow(sessionCtx("s"), agent.CompactRequest{Wire: longWire(10, 200), LiveStart: 1, Keep: -1})
	if err != nil {
		t.Fatalf("CompactNow: %v", err)
	}
	if answer.ReadTokens <= 0 || answer.ReadTokens >= 4321 {
		t.Fatalf("answer = %+v, want the provider's 4321 read count minus the instruction it also read", answer)
	}
	if answer.SummaryTokens != 77 {
		t.Fatalf("answer.SummaryTokens = %d, want the provider's reported 77", answer.SummaryTokens)
	}
}

// gateNotices runs the automatic arm on the wire and answers the notices it emitted.
func gateNotices(t *testing.T, c *Compactor, ctx context.Context, wire []core.Message) []agent.CompactWords {
	t.Helper()
	var got []agent.CompactWords
	ctx = agent.WithCompactNotice(ctx, func(w agent.CompactWords) {
		got = append(got, w)
	})
	if _, err := c.Compact(ctx, wire); err != nil {
		t.Fatalf("Compact: %v", err)
	}
	return got
}

// TestGateRefusalGoesToTheLog pins the refusal's one line: a wire under the budget emits a
// skipped notice that names the reason and the numbers, with no chat text.
func TestGateRefusalGoesToTheLog(t *testing.T) {
	c := &Compactor{
		provider: summarizer("a summary"),
		config:   agent.CompactionConfig{Enabled: true, Threshold: 0.6, ContextWindow: 32768, KeepLast: 2},
	}
	// Under the 9830 budget, and its middle pays over the 5000 floor: the budget check is reached.
	wire := longWire(32, 1000)
	tokens := agent.EstimateTokens(wire)
	got := gateNotices(t, c, sessionCtx("under"), wire)
	if len(got) != 1 {
		t.Fatalf("notices = %+v, want one skipped line", got)
	}
	w := got[0]
	if w.State != agent.CompactStateSkipped || w.Text != "" {
		t.Fatalf("notice = %+v, want skipped with no chat text", w)
	}
	want := fmt.Sprintf("compact: skipped, the context is under the token budget (estimate %d, provider 0, budget 9830, window 32768)", tokens)
	if w.Log != want {
		t.Fatalf("log = %q, want %q", w.Log, want)
	}
}

// turnWire builds n plain turns after the opening request: one user message each, so a
// turn count is a count of user messages.
func turnWire(n int) []core.Message {
	out := []core.Message{core.NewUser("the opening request")}
	for i := 1; i <= n; i++ {
		out = append(out, core.NewUser(fmt.Sprintf("turn %d", i)))
	}
	return out
}

// TestCompactKeepsFirstAndLastTurns pins the two ends: with keep_first 3 and keep_last 10,
// a wire of 30 turns hands the model only the turns between them as material, and keeps
// the first and the last turns word for word.
func TestCompactKeepsFirstAndLastTurns(t *testing.T) {
	provider := numberedSummarizer("a summary", 0, 0)
	c := &Compactor{
		provider: provider,
		config:   agent.CompactionConfig{Enabled: true, Threshold: 0.6, ContextWindow: 32768, KeepLast: 10, KeepFirst: 3},
	}
	wire := turnWire(30)
	answer, err := c.CompactNow(sessionCtx("ends"), agent.CompactRequest{Wire: wire, LiveStart: agent.LiveStart(wire), Keep: -1})
	if err != nil || answer.Summary == "" {
		t.Fatalf("compact: %v, answer %+v", err, answer)
	}
	// The wire is the opening request at index 0, then turn 1 to turn 30. The last 10 turns
	// are turn 21 to turn 30, and the cut lands on turn 21, which is message 21.
	if want := 21; len(wire)-answer.Keep != want {
		t.Fatalf("the kept tail begins at message %d, want %d", len(wire)-answer.Keep, want)
	}
	// The opening request is the first turn. With keep_first 3, the kept start is the
	// opening request and turn 1 and turn 2 and turn 3, so the fold begins at turn 4.
	// Each row is matched whole, so turn 1 cannot match turn 10.
	row := func(turn int) string { return fmt.Sprintf("- [user] turn %d\n", turn) }
	prompt := summarizerPrompt(t, provider) + "\n"
	for _, turn := range []int{1, 2, 3, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30} {
		if strings.Contains(prompt, row(turn)) {
			t.Errorf("kept turn %d was handed to the summarizer", turn)
		}
	}
	for _, turn := range []int{4, 5, 19, 20} {
		if !strings.Contains(prompt, row(turn)) {
			t.Errorf("folded turn %d was not handed to the summarizer", turn)
		}
	}
}

// TestCompactKeepsAShortChatWhole pins the floor: fewer turns than keep_first plus keep_last
// leaves the wire as it is, and nothing is handed to the summarizer.
func TestCompactKeepsAShortChatWhole(t *testing.T) {
	provider := numberedSummarizer("a summary", 0, 0)
	c := &Compactor{
		provider: provider,
		config:   agent.CompactionConfig{Enabled: true, Threshold: 0.6, ContextWindow: 32768, KeepLast: 10, KeepFirst: 3},
	}
	wire := turnWire(12)
	answer, err := c.CompactNow(sessionCtx("short"), agent.CompactRequest{Wire: wire, LiveStart: agent.LiveStart(wire), Keep: -1})
	if err != nil {
		t.Fatal(err)
	}
	if answer.Summary != "" {
		t.Fatalf("a 12-turn chat was folded: %+v", answer)
	}
}

// TestGateFiresOnTheProviderCount pins the gate's read: a wire far under the budget by
// the estimate, whose newest run stamped a count far over it, fires. The same wire with
// no stamp stays under the budget.
func TestGateFiresOnTheProviderCount(t *testing.T) {
	c := &Compactor{
		provider: summarizer("a summary"),
		config:   agent.CompactionConfig{Enabled: true, Threshold: 0.6, ContextWindow: 32768, KeepLast: 2},
	}
	a := core.NewAssistant("a short answer")
	a.PromptTokens, a.CompletionTokens = 400000, 500
	stamped := append(longWire(32, 1000), core.NewUser("next"), a, core.NewUser("and now"))
	if plan := c.PlanCompact(sessionCtx("fresh"), agent.CompactRequest{Wire: stamped, LiveStart: 1, Keep: -1}); !plan.Fire {
		t.Fatalf("stamped wire did not fire: %+v", plan)
	}
	plain := append(longWire(32, 1000), core.NewUser("next"), core.NewAssistant("a short answer"), core.NewUser("and now"))
	plan := c.PlanCompact(sessionCtx("fresh"), agent.CompactRequest{Wire: plain, LiveStart: 1, Keep: -1})
	if plan.Fire {
		t.Fatalf("unstamped wire fired: %+v", plan)
	}
	if !strings.Contains(plan.Why, "under the token budget") {
		t.Fatalf("unstamped wire refused for another reason: %q", plan.Why)
	}
}

// TestGateRefusalNamesTheProviderCount pins the second number: a wire whose newest run
// stamped its own count shows it beside the estimate, so the two can be compared. The
// gate reads that count, so this wire is over the budget. A session seen before with
// almost no growth since its last compact is refused, and the refusal names both numbers.
func TestGateRefusalNamesTheProviderCount(t *testing.T) {
	c := &Compactor{
		provider: summarizer("a summary"),
		config:   agent.CompactionConfig{Enabled: true, Threshold: 0.6, ContextWindow: 32768, KeepLast: 2},
	}
	wire := longWire(32, 1000)
	a := core.NewAssistant("a short answer")
	a.PromptTokens, a.CompletionTokens = 400000, 500
	wire = append(wire, core.NewUser("next"), a, core.NewUser("and now"))
	tokens := agent.EstimateTokens(wire)
	// Seen before, 100 tokens ago on the gate's own count: over the budget, under the pace.
	c.mu.Lock()
	c.baseline = map[string]int{"stamped": 400500 - 100}
	c.mu.Unlock()
	got := gateNotices(t, c, sessionCtx("stamped"), wire)
	if len(got) != 1 {
		t.Fatalf("notices = %+v, want one skipped line", got)
	}
	w := got[0]
	if w.State != agent.CompactStateSkipped || w.Text != "" {
		t.Fatalf("notice = %+v, want skipped with no chat text", w)
	}
	want := fmt.Sprintf("compact: skipped, growth since the last compact has not reached the pace (estimate %d, provider 400500, budget 9830, window 32768, growth 100)", tokens)
	if w.Log != want {
		t.Fatalf("log = %q, want %q", w.Log, want)
	}
}

// TestGateRefusalNamesTheGrowth pins the pace refusal: a session seen before, over the
// budget, with too little growth since its last compact, says the growth it measured.
func TestGateRefusalNamesTheGrowth(t *testing.T) {
	c := &Compactor{
		provider: summarizer("a summary"),
		config:   agent.CompactionConfig{Enabled: true, Threshold: 0.6, ContextWindow: 32768, KeepLast: 2},
	}
	wire := longWire(10, 6000)
	tokens := agent.EstimateTokens(wire)
	c.mu.Lock()
	c.baseline = map[string]int{"pace-log": tokens - 3000}
	c.mu.Unlock()
	got := gateNotices(t, c, sessionCtx("pace-log"), wire)
	if len(got) != 1 {
		t.Fatalf("notices = %+v, want one skipped line", got)
	}
	if got[0].State != agent.CompactStateSkipped || got[0].Text != "" {
		t.Fatalf("notice = %+v, want skipped with no chat text", got[0])
	}
	if want := "compact: skipped, growth since the last compact has not reached the pace"; !strings.HasPrefix(got[0].Log, want) {
		t.Fatalf("log = %q, want the pace refusal", got[0].Log)
	}
	if !strings.Contains(got[0].Log, "growth 3000)") {
		t.Fatalf("log = %q, want growth 3000", got[0].Log)
	}
}

// TestFiringGateStaysSilent pins the other side: a wire the gate compacts emits the start
// and the done line, and no skipped line.
func TestFiringGateStaysSilent(t *testing.T) {
	c := &Compactor{
		provider: numberedSummarizer("a summary", 14000, 120),
		config:   agent.CompactionConfig{Enabled: true, Threshold: 0.6, ContextWindow: 32768, KeepLast: 2},
	}
	rec := &fakeRecorder{block: core.ContextBlock{ID: "blk-1", From: 2, To: 10}}
	got := gateNotices(t, c, agent.WithCompactRecorder(sessionCtx("fire"), rec), longWire(10, 6000))
	if len(got) != 2 {
		t.Fatalf("notices = %+v, want a start and a done line", got)
	}
	for _, w := range got {
		if w.State == agent.CompactStateSkipped {
			t.Fatalf("a firing gate emitted a skipped line: %q", w.Log)
		}
	}
}

// TestAutomaticCompactSpeaksTheSameLine pins the automatic arm's one wording: a compact the
// program ran on its own emits the SAME start and done words the human's /compact prints -
// chat text and log line from CompactStartWords/CompactSay, on the one baseline.
func TestAutomaticCompactSpeaksTheSameLine(t *testing.T) {
	c := &Compactor{
		provider: numberedSummarizer("a summary", 14000, 120),
		config:   agent.CompactionConfig{Enabled: true, Threshold: 0.6, ContextWindow: 32768, KeepLast: 2},
	}
	rec := &fakeRecorder{block: core.ContextBlock{ID: "blk-1", From: 2, To: 10}}
	var got []agent.CompactWords
	ctx := agent.WithCompactNotice(agent.WithCompactRecorder(sessionCtx("s"), rec), func(w agent.CompactWords) {
		got = append(got, w)
	})
	wire := longWire(10, 6000)
	base := agent.ContextTokens(wire)
	if _, err := c.Compact(ctx, wire); err != nil {
		t.Fatalf("Compact: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("notices = %+v, want a start line and a done line", got)
	}
	if got[0].State != agent.CompactStateStart {
		t.Fatalf("first notice = %+v, want the start line", got[0])
	}
	if want := "compact: start, " + fmt.Sprint(base) + " tokens before"; got[0].Log != want {
		t.Fatalf("start log = %q, want %q", got[0].Log, want)
	}
	w := got[1]
	if w.State != agent.CompactStateDone {
		t.Fatalf("state = %q, want done", w.State)
	}
	if want := "Done: from about "; !strings.HasPrefix(w.Text, want) {
		t.Fatalf("chat line = %q, want it to open %q", w.Text, want)
	}
	if w.Before != base || w.After <= 0 || w.After >= base || w.Folded == 0 {
		t.Fatalf("numbers = %+v, want the start count and a smaller after", w)
	}
	if want := fmt.Sprintf("compact: done, from %d to %d", base, w.After); !strings.HasPrefix(w.Log, want) {
		t.Fatalf("log line = %q, want the same numbers the chat got", w.Log)
	}
}

// TestAutomaticCompactFailureSpeaks pins the automatic arm's failure: the model's own error
// is the failed line (after the start line), and the run still returns its wire unchanged.
func TestAutomaticCompactFailureSpeaks(t *testing.T) {
	prov := testutil.New[agent.Provider]("test",
		core.StreamEnd{Type: "stream_end", FinishReason: "error", Error: "upstream is down"},
	)
	c := &Compactor{
		provider: prov,
		config:   agent.CompactionConfig{Enabled: true, Threshold: 0.6, ContextWindow: 32768, KeepLast: 2},
	}
	var got []agent.CompactWords
	ctx := agent.WithCompactNotice(sessionCtx("s"), func(w agent.CompactWords) {
		got = append(got, w)
	})
	if _, err := c.Compact(ctx, longWire(10, 6000)); err == nil {
		t.Fatal("a dead summarizer must surface as an error to the loop")
	}
	if len(got) != 2 || got[1].State != agent.CompactStateFailed {
		t.Fatalf("notices = %+v, want a start line then one failed line", got)
	}
	if !strings.Contains(got[1].Log, "upstream is down") {
		t.Fatalf("log line = %q, want the model's own reason", got[1].Log)
	}
}

// TestAnUnrecordableAutomaticCompactSaysFailed pins the review's finding: a compact whose
// block cannot land must never say Done, or the chat reads shortened while the next run
// replays the whole history. No recorder and a failing recorder are the same verdict.
func TestAnUnrecordableAutomaticCompactSaysFailed(t *testing.T) {
	cfg := agent.CompactionConfig{Enabled: true, Threshold: 0.6, ContextWindow: 32768, KeepLast: 2}
	cases := []struct {
		name string
		ctx  context.Context
		want string
	}{
		{name: "no recorder", ctx: sessionCtx("no-rec"), want: "no compact recorder"},
		{
			name: "recorder refuses",
			ctx:  agent.WithCompactRecorder(sessionCtx("rec-fails"), &fakeRecorder{err: errors.New("store is down")}),
			want: "record compact: store is down",
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			c := &Compactor{provider: numberedSummarizer("a summary", 14000, 120), config: cfg}
			var got []agent.CompactWords
			ctx := agent.WithCompactNotice(tt.ctx, func(w agent.CompactWords) {
				got = append(got, w)
			})
			if _, err := c.Compact(ctx, longWire(10, 6000)); err != nil {
				t.Fatalf("Compact: %v", err)
			}
			if len(got) != 2 {
				t.Fatalf("notices = %+v, want a start line and one outcome", got)
			}
			last := got[len(got)-1]
			if last.State != agent.CompactStateFailed {
				t.Fatalf("state = %q, want failed - nothing durable landed", last.State)
			}
			if !strings.Contains(last.Log, tt.want) {
				t.Fatalf("log line = %q, want it to carry %q", last.Log, tt.want)
			}
		})
	}
}

// toolCall builds the assistant message that carries one call.
func toolCall(id, name string, args map[string]any) core.Assistant {
	a := core.NewAssistant("")
	a.ToolCalls = []core.ToolCall{{ID: id, Name: name, Arguments: args}}
	return a
}

// measuredWire is a conversation shaped like the lane's measured chats: three large tool
// results, one of them read twice, then a few small turns.
func measuredWire() []core.Message {
	big := func(ch string, n int) string { return strings.Repeat(ch, n) }
	return []core.Message{
		core.NewUser("the opening request"),                       // 0 head
		toolCall("c1", "search", map[string]any{"q": "alpha"}),    // 1
		core.NewToolResult(big("a", 120_000), "c1", false),        // 2 large
		toolCall("c2", "read", map[string]any{"path": "main.go"}), // 3
		core.NewToolResult(big("b", 100_000), "c2", false),        // 4 large
		core.NewAssistant("read it"),                              // 5
		toolCall("c3", "search", map[string]any{"q": "alpha"}),    // 6 same call as c1
		core.NewToolResult(big("a", 120_000), "c3", false),        // 7 repeat of 2
		toolCall("c4", "read", map[string]any{"path": "util.go"}), // 8
		core.NewToolResult(big("d", 90_000), "c4", false),         // 9 large
		core.NewAssistant("short answer"),                         // 10 small turn
		core.NewUser("and now the next question"),                 // 11 live turn
	}
}

// TestFoldTakesBigResultsAndDuplicatesBeforeTheTail is the ruling: on the measured shape the
// compact folds the large results and the repeated read first, and the newest turns ride
// verbatim. It also reads the before and after counts off the done line.
func TestFoldTakesBigResultsAndDuplicatesBeforeTheTail(t *testing.T) {
	provider := numberedSummarizer("a summary", 100_000, 120)
	c := &Compactor{
		provider: provider,
		config: agent.CompactionConfig{
			Enabled: true, Threshold: 0.6, ContextWindow: 32768, KeepLast: 6,
			MaxToolResultTokens: 4000,
		},
	}
	wire := measuredWire()
	var got []agent.CompactWords
	ctx := agent.WithCompactNotice(
		agent.WithCompactRecorder(sessionCtx("fold-first"), &fakeRecorder{block: core.ContextBlock{ID: "blk-1"}}),
		func(w agent.CompactWords) { got = append(got, w) },
	)

	out, err := c.Compact(ctx, wire)
	if err != nil {
		t.Fatalf("Compact: %v", err)
	}
	if len(got) != 2 || got[1].State != agent.CompactStateDone {
		t.Fatalf("notices = %+v, want a start line and one done line", got)
	}
	done := got[1]
	t.Logf("done line: %q (before %d, after %d)", done.Text, done.Before, done.After)
	if done.Before != agent.ContextTokens(wire) || done.After <= 0 || done.After >= done.Before {
		t.Fatalf("done line numbers = %+v, want the measured before and a smaller after", done)
	}

	// The retained tail is the two newest messages, and nothing large rides in it.
	if len(out) != 5 {
		t.Fatalf("compact = %d messages, want head + carrier pair + the 2 newest: %s", len(out), messageDump(out))
	}
	if got := agent.MessageText(out[3]); got != "short answer" {
		t.Fatalf("out[3] = %q, want the small turn that follows the large results", got)
	}
	if got := agent.MessageText(out[4]); got != "and now the next question" {
		t.Fatalf("out[4] = %q, want the live turn verbatim", got)
	}
	for i, m := range out {
		if n := agent.EstimateTextTokens(agent.MessageText(m)); n > 100 {
			t.Fatalf("out[%d] holds %d tokens: a large result survived the fold", i, n)
		}
	}

	// The large results and the repeat were summarized, not deleted: the summarizer read them.
	prompt := summarizerPrompt(t, provider)
	for _, want := range []string{
		"- [tool] " + strings.Repeat("a", 100),
		"- [tool] " + strings.Repeat("b", 100),
		"- [tool] " + strings.Repeat("d", 100),
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the fold left the large result starting %q out of the summary", want[:12])
		}
	}
	if !strings.Contains(prompt, "- [tool] "+strings.Repeat("a", 120_000)) {
		t.Error("the folded span lost the repeated read")
	}
	// The fold order is arithmetic, never a second model call.
	if provider.Calls() != 1 {
		t.Fatalf("provider saw %d calls, want the one summarize call", provider.Calls())
	}
}

// TestFoldNeverCrossesTheLiveTurn: a large result the live turn owns rides verbatim. The
// fold stops at the newest user message, so the answer being computed keeps its evidence.
func TestFoldNeverCrossesTheLiveTurn(t *testing.T) {
	provider := numberedSummarizer("a summary", 9000, 90)
	c := &Compactor{
		provider: provider,
		config: agent.CompactionConfig{
			Enabled: true, Threshold: 0.6, ContextWindow: 32768, KeepLast: 3,
			MaxToolResultTokens: 4000,
		},
	}
	live := strings.Repeat("z", 60_000)
	// Older turns sit before the live one. The fold takes the oldest of them and stops well
	// before the live turn, whose own rows ride verbatim.
	wire := []core.Message{
		core.NewUser("the opening request"),
		core.NewAssistant("an older answer"),
		core.NewUser("a second older request"), core.NewAssistant("a second older answer"),
		core.NewUser("a third older request"), core.NewAssistant("a third older answer"),
		core.NewUser("a fourth older request"), core.NewAssistant("a fourth older answer"),
		core.NewUser("the question I am asking now"),
		toolCall("c1", "read", map[string]any{"path": "big.txt"}),
		core.NewToolResult(live, "c1", false),
	}
	out := compactWire(t, c, sessionCtx("live-turn"), wire)
	// The tail keeps the live turn, and the older turns are folded: the carrier pair, then the live turn.
	// The head row, the carrier pair, then the 7 rows the tail keeps.
	if len(out) != 10 {
		t.Fatalf("compact = %d messages, want the head row, the carrier pair and the 7 kept rows: %s", len(out), messageDump(out))
	}
	if got := agent.MessageText(out[len(out)-1]); got != live {
		t.Fatalf("the live turn's result did not ride verbatim: %d chars", len(got))
	}
	prompt := summarizerPrompt(t, provider)
	if strings.Contains(prompt, live) {
		t.Fatal("the fold summarized the live turn's own result")
	}
	if !strings.Contains(prompt, "a second older request") {
		t.Fatalf("the fold skipped the older turn it was meant to take:\n%s", prompt)
	}
}

// TestFoldStopsAtAPendingTurn: the fold-first extension never crosses a turn whose calls are
// still pending, even when a large result sits before it.
func TestFoldStopsAtAPendingTurn(t *testing.T) {
	ledger := agent.NewMemYieldLedger()
	if err := ledger.Register(agent.PendingCall{
		SessionID: "s1", CallID: "c2", ToolName: "probe", DispatchedAt: core.NowISO(),
	}); err != nil {
		t.Fatalf("register pending: %v", err)
	}
	provider := summarizer("summary of the fold before the pending turn")
	c := &Compactor{
		provider: provider,
		config: agent.CompactionConfig{
			Enabled: true, Threshold: 0.6, ContextWindow: 10, KeepLast: 5, ReserveTokens: 1,
			MaxToolResultTokens: 4000,
		},
	}
	first := strings.Repeat("x", 60_000)
	live := strings.Repeat("y", 60_000)
	wire := []core.Message{
		core.NewUser("the opening request"),
		toolCall("c1", "read", map[string]any{"path": "big.txt"}),
		core.NewToolResult(first, "c1", false),
		pendingAnchor("c2"),
		core.NewAssistant("a small turn after the pending call"),
		toolCall("c3", "read", map[string]any{"path": "other.txt"}),
		core.NewToolResult(live, "c3", false),
		core.NewUser("and now the next question"),
	}
	out := compactWire(t, c, pendingCtx("s1", ledger), wire)
	if len(out) != 8 {
		t.Fatalf("compact = %d messages, want head + carrier pair + everything from the pending turn: %s", len(out), messageDump(out))
	}
	if as, ok := out[3].(core.Assistant); !ok || len(as.ToolCalls) == 0 || as.ToolCalls[0].ID != "c2" {
		t.Fatalf("the pending turn left the wire: %s", messageDump(out))
	}
	if got := agent.MessageText(out[6]); got != live {
		t.Fatalf("a result after the pending turn was folded across it: %d chars", len(got))
	}
	prompt := summarizerPrompt(t, provider)
	if strings.Contains(prompt, live) {
		t.Fatalf("the fold summarized a result that sits after the pending turn:\n%s", prompt)
	}
	if !strings.Contains(prompt, first) {
		t.Fatalf("the fold skipped the large result before the pending turn:\n%s", prompt)
	}
}

// parallelCallRow builds the assistant row that carries several calls at once.
func parallelCallRow(calls ...core.ToolCall) core.Assistant {
	a := core.NewAssistant("")
	a.ToolCalls = calls
	return a
}

// TestFoldKeepsAParallelCallRowWhole: a large result in a row of parallel calls must not
// leave its small sibling at the head of the retained tail. Such a tail would open on a
// result whose call row went into the summary, and the next request would carry a
// tool_use_id that no message names.
func TestFoldKeepsAParallelCallRowWhole(t *testing.T) {
	provider := numberedSummarizer("a summary", 9000, 90)
	c := &Compactor{
		provider: provider,
		config: agent.CompactionConfig{
			Enabled: true, Threshold: 0.6, ContextWindow: 32768, KeepLast: 5,
			MaxToolResultTokens: 4000,
		},
	}
	big := strings.Repeat("p", 60_000)
	// The protected turn sits early, after enough older turns that a fold reaches it.
	wire := []core.Message{
		core.NewUser("the opening request"),
		core.NewUser("an older request"), core.NewAssistant("an older answer"),
		core.NewUser("another older request"), core.NewAssistant("another older answer"),
		parallelCallRow(
			core.ToolCall{ID: "c1", Name: "read", Arguments: map[string]any{"path": "big.txt"}},
			core.ToolCall{ID: "c2", Name: "read", Arguments: map[string]any{"path": "tiny.txt"}},
		),
		core.NewToolResult(big, "c1", false),
		core.NewToolResult("tiny", "c2", false),
		core.NewAssistant("done"),
		core.NewUser("next"),
	}
	out := compactWire(t, c, sessionCtx("parallel-row"), wire)
	if len(out) != 5 {
		t.Fatalf("compact = %d messages, want head + carrier pair + the 2 newest: %s", len(out), messageDump(out))
	}
	tail := out[len(out)-2:]
	if _, ok := tail[0].(core.ToolResult); ok {
		t.Fatalf("the retained tail opens on a tool result: %s", messageDump(out))
	}
	if got := agent.MessageText(tail[0]); got != "done" {
		t.Fatalf("tail[0] = %q, want the turn after the parallel row", got)
	}
	prompt := summarizerPrompt(t, provider)
	for _, want := range []struct{ name, text string }{
		{"the large result", big},
		{"its small sibling", "tiny"},
	} {
		if !strings.Contains(prompt, want.text) {
			t.Errorf("the summary lost %s of the parallel row", want.name)
		}
	}
	if provider.Calls() != 1 {
		t.Fatalf("provider saw %d calls, want the one summarize call", provider.Calls())
	}
}

// TestDuplicateSignatureNeedsToolArgumentsAndResult pins how a repeat is recognised: same
// tool, same arguments, same result. Any one of the three differing is a different read.
func TestDuplicateSignatureNeedsToolArgumentsAndResult(t *testing.T) {
	wire := []core.Message{
		toolCall("c1", "search", map[string]any{"q": "alpha", "limit": 5}),
		core.NewToolResult("hits", "c1", false),
		toolCall("c2", "search", map[string]any{"limit": 5, "q": "alpha"}),
		core.NewToolResult("hits", "c2", false),
		toolCall("c3", "search", map[string]any{"q": "beta", "limit": 5}),
		core.NewToolResult("hits", "c3", false),
		toolCall("c4", "fetch", map[string]any{"q": "alpha", "limit": 5}),
		core.NewToolResult("hits", "c4", false),
		toolCall("c5", "search", map[string]any{"q": "alpha", "limit": 5}),
		core.NewToolResult("other hits", "c5", false),
		core.NewToolResult("hits", "no-call-row", false),
	}
	calls := toolCallsByID(wire)
	first := resultSignature(wire[1], calls)
	if first == "" {
		t.Fatal("a result with a call row got no signature")
	}
	if same := resultSignature(wire[3], calls); same != first {
		t.Errorf("same tool, same arguments and same result signatures differ: %q vs %q", first, same)
	}
	for _, i := range []int{5, 7, 9} {
		if got := resultSignature(wire[i], calls); got == first {
			t.Errorf("result %d matched: a different arguments set, tool or result must not", i)
		}
	}
	if got := resultSignature(wire[10], calls); got != "" {
		t.Errorf("a result with no call row got a signature: %q", got)
	}
}

// foldedWire is a conversation the model already read: the opening head, the summary
// carriers earlier compacts left, then n live rows of size characters each.
func foldedWire(summaries []string, n, size int) []core.Message {
	out := []core.Message{core.NewUser("the opening request")}
	for _, s := range summaries {
		call, result := agent.CarrierMessages(s, 2, 3)
		out = append(out, call, result)
	}
	for i := 0; i < n; i++ {
		out = append(out, core.NewUser(strings.Repeat("x", size)))
	}
	return out
}

// TestCompactNowReadsTheFoldedSummaries is the summary-of-summaries half on the summarizer:
// a compact landing on two live summaries hands BOTH to the model as material, so the one
// summary it writes carries them, and the call stays one.
func TestCompactNowReadsTheFoldedSummaries(t *testing.T) {
	provider := summarizer("the level-two summary")
	c := &Compactor{
		provider: provider,
		config:   agent.CompactionConfig{Enabled: true, KeepLast: 1},
	}
	wire := foldedWire([]string{"first summary", "second summary"}, 4, 200)
	answer, err := c.CompactNow(context.Background(), agent.CompactRequest{
		Wire: wire, LiveStart: agent.LiveStart(wire), Keep: -1,
	})
	if err != nil {
		t.Fatalf("CompactNow: %v", err)
	}
	if answer.Summary != "the level-two summary" {
		t.Fatalf("summary = %q, want the provider's one answer", answer.Summary)
	}
	prompt := summarizerPrompt(t, provider)
	if !strings.Contains(prompt, "EARLIER SUMMARIES") {
		t.Fatalf("the prompt does not say it folds earlier summaries:\n%s", prompt)
	}
	for _, want := range []string{"- [summary] first summary", "- [summary] second summary"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the compact left %q out of the fold material\nprompt:\n%s", want, prompt)
		}
	}
	if !strings.Contains(prompt, "- [user] "+strings.Repeat("x", 100)) {
		t.Errorf("the compact skipped the live material it still has to summarize\nprompt:\n%s", prompt)
	}
	if provider.Calls() != 1 {
		t.Fatalf("provider saw %d calls, want the one summarize call", provider.Calls())
	}
}

// TestCompactCollapsesTheFoldedCarriers is the same ruling on the wire the run keeps: after
// a fold the returned wire carries the one higher summary in place of the two it replaced,
// so the model never reads three levels in the same run.
func TestCompactCollapsesTheFoldedCarriers(t *testing.T) {
	provider := numberedSummarizer("the level-two summary", 20000, 120)
	c := &Compactor{
		provider: provider,
		config: agent.CompactionConfig{
			Enabled: true, Threshold: 0.6, ContextWindow: 32768, KeepLast: 2,
		},
	}
	wire := foldedWire([]string{"first summary", "second summary"}, 16, 6000)
	rec := &fakeRecorder{block: core.ContextBlock{ID: "blk-3", From: 2, To: 9}}
	var got []agent.CompactWords
	ctx := agent.WithCompactNotice(
		agent.WithCompactRecorder(sessionCtx("second-level"), rec),
		func(w agent.CompactWords) { got = append(got, w) },
	)

	out, err := c.Compact(ctx, wire)
	if err != nil {
		t.Fatalf("Compact: %v", err)
	}
	if len(out) != 5 {
		t.Fatalf("compact = %d messages, want head + one carrier pair + the 2 newest: %s", len(out), messageDump(out))
	}
	if !agent.IsCarrierResult(out[2]) || agent.MessageText(out[2]) != "the level-two summary" {
		t.Fatalf("out[2] = %q, want the one higher summary", agent.MessageText(out[2]))
	}
	for _, m := range out {
		for _, old := range []string{"first summary", "second summary"} {
			if agent.MessageText(m) == old {
				t.Fatalf("the folded carrier %q still rides the wire: %s", old, messageDump(out))
			}
		}
	}
	if rec.calls != 1 {
		t.Fatalf("recorder saw %d calls, want one compact", rec.calls)
	}
	if len(got) != 2 || got[1].State != agent.CompactStateDone {
		t.Fatalf("notices = %+v, want a start line and one done line", got)
	}
	// The done line still reports the conversation's own move: the whole wire's count, then
	// the kept wire's estimate plus the one summary.
	base := agent.ContextTokens(wire)
	if got[1].Before != base || got[1].After <= 0 || got[1].After >= base {
		t.Fatalf("done line numbers = %+v, want from %d to a smaller count", got[1], base)
	}
	if !strings.HasPrefix(got[1].Text, "Done: from about ") {
		t.Fatalf("done line = %q, want the same wording and numbers as before", got[1].Text)
	}
	if provider.Calls() != 1 {
		t.Fatalf("provider saw %d calls, want the one summarize call", provider.Calls())
	}
}

// chatFolderCtx is a run context shaped like a stored chat's: the session id, and the folder
// agent.RunWithProvider resolves for it (agent/agent.go:717-721).
func chatFolderCtx(t *testing.T, dir string) context.Context {
	t.Helper()
	return agent.WithChatFilesDir(sessionCtx("chat-1"), dir)
}

// foldedWire is a chat a compact folds: an opening head, the turns that become the folded
// section (with one tool call row, so the file keeps the call), then the live turn.
func foldSectionWire() []core.Message {
	call := core.Assistant{
		Content: "FOLDED-TWO the page holds the answer",
		ToolCalls: []core.ToolCall{{
			ID: "c1", Name: "files.read", Arguments: map[string]any{"path": "/tmp/page.md"},
		}},
	}
	return []core.Message{
		core.NewUser("the opening request"),
		core.NewUser("FOLDED-ONE the search returned a page"),
		call,
		core.NewToolResult("FOLDED-THREE the file body", "c1", false),
		core.NewUser("the live turn"),
	}
}

// TestCompactLeavesTheFoldedSectionAndTheSummaryNamesIt is the card's shape: a compact writes
// the folded turns, in order, to folded-N.md in the chat's folder, the summarizer is told to
// name that file where a later turn needs a detail, and the summary the compact lands carries
// the name. The provider is scripted, so the summary text is the one a model that followed
// the instruction writes; the instruction itself is the part the compact ships.
func TestCompactLeavesTheFoldedSectionAndTheSummaryNamesIt(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "chat-1")
	path := filepath.Join(dir, "folded-1.md")
	provider := summarizer("a lean summary - the page body is in " + path + ", the tool turn")
	c := &Compactor{provider: provider, config: agent.CompactionConfig{Enabled: true, KeepLast: 1}}

	answer, err := c.CompactNow(chatFolderCtx(t, dir), agent.CompactRequest{Wire: foldSectionWire(), LiveStart: 1, Keep: -1})
	if err != nil {
		t.Fatal(err)
	}

	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v (folder: %v)", path, err, listDir(dir))
	}
	got := string(body)
	one := strings.Index(got, "FOLDED-ONE")
	two := strings.Index(got, "FOLDED-TWO")
	three := strings.Index(got, "FOLDED-THREE")
	if one < 0 || two < 0 || three < 0 {
		t.Fatalf("folded section lost a turn:\n%s", got)
	}
	if !(one < two && two < three) {
		t.Fatalf("folded section is out of order (%d, %d, %d):\n%s", one, two, three, got)
	}
	if !strings.Contains(got, "tool call: files.read") {
		t.Errorf("folded section dropped the assistant turn's call:\n%s", got)
	}
	if strings.Contains(got, "the live turn") {
		t.Errorf("folded section took the retained live turn:\n%s", got)
	}
	if !strings.Contains(answer.Summary, path) {
		t.Errorf("summary %q does not name %q", answer.Summary, path)
	}
	// The block names the file it left behind; the write and the answer are one decision.
	if answer.File != path {
		t.Errorf("answer.File = %q, want the folded section %q", answer.File, path)
	}
	// The summarizer was told where the file is and asked to say which turn holds a detail.
	prompt := summarizerPrompt(t, provider)
	for _, want := range []string{
		"FOLDED FILE: the messages below are also written to " + path,
		"Name that path in the summary wherever a later turn may need a detail the summary only sketches",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("instruction lost %q:\n%s", want, prompt)
		}
	}
	// A later turn gets the content back with the read tool it already has: no new tool.
	fp := files.FileProvider{}
	read, err := fp.Tools()["files.read"].Run(context.Background(), map[string]any{"path": path})
	if err != nil {
		t.Fatalf("read the folded section back: %v", err)
	}
	for _, want := range []string{"FOLDED-ONE", "FOLDED-TWO", "FOLDED-THREE"} {
		if !strings.Contains(read, want) {
			t.Errorf("read-back lost %q:\n%s", want, read)
		}
	}
}

// TestFoldedSectionNumberingAdvances pins N: the chat's second fold is folded-2.md.
func TestFoldedSectionNumberingAdvances(t *testing.T) {
	c := &Compactor{provider: summarizer("a lean summary"), config: agent.CompactionConfig{Enabled: true, KeepLast: 1}}
	ctx := chatFolderCtx(t, filepath.Join(t.TempDir(), "chat-1"))
	for i := 0; i < 2; i++ {
		if _, err := c.CompactNow(ctx, agent.CompactRequest{Wire: foldSectionWire(), LiveStart: 1, Keep: -1}); err != nil {
			t.Fatalf("compact %d: %v", i+1, err)
		}
	}
	for _, name := range []string{"folded-1.md", "folded-2.md"} {
		if _, err := os.Stat(filepath.Join(agent.ChatFilesDirFromContext(ctx), name)); err != nil {
			t.Errorf("%s missing: %v", name, err)
		}
	}
}

// TestFoldedFileGoneAnswersPlainly is the stale-pointer case: the read tool the model already
// has opens the path and answers with a not-exist error, and the instruction tells the model
// to say the file is gone instead of guessing at its content.
func TestFoldedFileGoneAnswersPlainly(t *testing.T) {
	c := &Compactor{provider: summarizer("a lean summary"), config: agent.CompactionConfig{Enabled: true, KeepLast: 1}}
	dir := filepath.Join(t.TempDir(), "chat-1")
	if _, err := c.CompactNow(chatFolderCtx(t, dir), agent.CompactRequest{Wire: foldSectionWire(), LiveStart: 1, Keep: -1}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "folded-1.md")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	// files.read is the tool the model already has; nothing new is registered for this.
	provider := files.FileProvider{}
	read := provider.Tools()["files.read"]
	content, err := read.Run(context.Background(), map[string]any{"path": path})
	if err == nil {
		t.Fatalf("read of a gone folded file answered %q, want an error", content)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("read of a gone folded file = %v, want fs.ErrNotExist", err)
	}
	if content != "" {
		t.Errorf("read of a gone folded file answered content %q, want none", content)
	}
	if !strings.Contains(summaryInstruction, "If the file is gone, say so instead of guessing.") {
		t.Error("instruction does not tell the model what a missing file means")
	}
}

// TestUnsavedChatWritesNoFoldedFile: a chat with no stored folder writes nothing and the
// summary the compact lands is exactly the provider's text.
func TestUnsavedChatWritesNoFoldedFile(t *testing.T) {
	provider := summarizer("a lean summary")
	c := &Compactor{provider: provider, config: agent.CompactionConfig{Enabled: true, KeepLast: 1}}
	answer, err := c.CompactNow(sessionCtx("unsaved"), agent.CompactRequest{Wire: foldSectionWire(), LiveStart: 1, Keep: -1})
	if err != nil {
		t.Fatal(err)
	}
	if answer.Summary != "a lean summary" {
		t.Errorf("summary = %q, want the provider's text alone", answer.Summary)
	}
	if answer.File != "" {
		t.Errorf("answer.File = %q, want no file for a chat with no folder", answer.File)
	}
	if prompt := summarizerPrompt(t, provider); strings.Contains(prompt, "FOLDED FILE:") {
		t.Errorf("instruction names a folded file for an unstored chat:\n%s", prompt)
	}
}

// TestDiscardedFoldedSectionReportsNoFile: a summary that never landed takes its folded file
// with it, and the answer says there is none - a block must not point at a file the chat
// cannot read.
func TestDiscardedFoldedSectionReportsNoFile(t *testing.T) {
	upstream := testutil.New[agent.Provider]("test",
		core.StreamEnd{Type: "stream_end", FinishReason: "error", Error: "upstream is down"},
	)
	c := &Compactor{provider: upstream, config: agent.CompactionConfig{Enabled: true, KeepLast: 1}}
	dir := filepath.Join(t.TempDir(), "chat-1")
	answer, err := c.CompactNow(chatFolderCtx(t, dir), agent.CompactRequest{Wire: foldSectionWire(), LiveStart: 1, Keep: -1})
	if err == nil {
		t.Fatalf("compact = %+v, want the summary failure", answer)
	}
	if answer.File != "" {
		t.Errorf("answer.File = %q, want none when the file was discarded", answer.File)
	}
	if _, err := os.Stat(filepath.Join(dir, "folded-1.md")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("folded-1.md still on disk (%v), want the discarded file gone", err)
	}
}

// TestSummaryInstructionCarriesTheFoldedFileRule: the one rule the card adds, searched as a
// substring of the doctrine string and of the instruction half (before the material lines).
func TestSummaryInstructionCarriesTheFoldedFileRule(t *testing.T) {
	rule := "read a folded file only when the summary is not enough for the next step, and never right after a compact"
	if !strings.Contains(summaryInstruction, rule) {
		t.Fatalf("doctrine lost the folded-file rule %q:\n%s", rule, summaryInstruction)
	}
	provider := summarizer("a lean summary")
	c := &Compactor{provider: provider, config: agent.CompactionConfig{Enabled: true, KeepLast: 1}}
	if _, err := c.CompactNow(sessionCtx("doctrine"), agent.CompactRequest{Wire: foldSectionWire(), LiveStart: 1, Keep: -1}); err != nil {
		t.Fatal(err)
	}
	prompt := summarizerPrompt(t, provider)
	header := prompt[:strings.Index(prompt, "- [user]")]
	if !strings.Contains(header, rule) {
		t.Errorf("the rule rides the material half, not the instruction half:\n%s", header)
	}
}

// listDir is a test failure aid: the names a folder holds, or why it could not be read.
func listDir(dir string) any {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err.Error()
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}
