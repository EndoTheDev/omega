package loop

// The repetition guard's tests, in isolation: the shapes that must cut, the shapes
// that must not, and the cut point.

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/testutil"

	"github.com/EndoTheDev/omega/core"
)

// guardVerdict feeds text in one chunk and returns the hit and the kept prefix.
func guardVerdict(text string) (bool, string) {
	cut, ok := newRepetitionGuard().feed(text)
	if !ok {
		return false, ""
	}
	return true, strings.TrimRight(text[:cut.cutAt], " \n")
}

// guardStreamed feeds text in small chunks the way a provider streams, ends the
// stream with finish the way the loop does, and returns the first hit's cut offset,
// or -1.
func guardStreamed(text string, chunk int) int {
	g := newRepetitionGuard()
	for at := 0; at < len(text); at += chunk {
		end := min(at+chunk, len(text))
		if cut, ok := g.feed(text[at:end]); ok {
			return cut.cutAt
		}
	}
	if cut, ok := g.finish(); ok {
		return cut.cutAt
	}
	return -1
}

// legalLines builds n lines that share no words with their neighbours, so no two
// of them fold onto one block.
func legalLines(n int) string {
	words := []string{"alpha", "bravo", "charlie", "delta", "echo", "foxtrot", "golf", "hotel",
		"india", "juliet", "kilo", "lima", "mike", "november", "oscar", "papa", "quebec", "romeo"}
	var b strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "%s %s %s writes line %d with its own words.\n", words[i%len(words)], words[(i/3+1)%len(words)], words[(i/7+5)%len(words)], i)
	}
	return b.String()
}

func TestGuardCutsARepeatedBlockAndKeepsTheFirstStatement(t *testing.T) {
	const line = "I will now check the file again and report what I find.\n"
	ok, kept := guardVerdict(strings.Repeat(line, 30))
	if !ok {
		t.Fatal("a line repeated 30 times was not cut")
	}
	if want := strings.TrimRight(line, "\n"); kept != want {
		t.Fatalf("kept %q, want the one statement %q", kept, want)
	}
}

func TestGuardCutsACounterLoop(t *testing.T) {
	text := ""
	for i := 0; i < 30; i++ {
		text += fmt.Sprintf("Attempt %d: running the build. Attempt %d failed with code %d.\n", i, i, i%3)
	}
	ok, kept := guardVerdict(text)
	if !ok {
		t.Fatal("a loop with a counter was not cut")
	}
	if want := "Attempt 0: running the build. Attempt 0 failed with code 0."; kept != want {
		t.Fatalf("kept %q, want the first attempt %q", kept, want)
	}
}

func TestGuardCutsAProseLoopInsideOneParagraph(t *testing.T) {
	ok, kept := guardVerdict(strings.Repeat("I will now check the file. Then I report. ", 40))
	if !ok {
		t.Fatal("a loop inside one paragraph was not cut")
	}
	if want := "I will now check the file. Then I report."; kept != want {
		t.Fatalf("kept %q, want %q", kept, want)
	}
}

func TestGuardCutsAFewCopiesOfALongBlock(t *testing.T) {
	block := strings.Repeat("A long paragraph of the plan that the model keeps rewriting in full. ", 20) + "\n"
	ok, kept := guardVerdict(strings.Repeat(block, 4))
	if !ok {
		t.Fatal("four copies of a long block were not cut")
	}
	if want := strings.TrimRight(block, " \n"); kept != want {
		t.Fatalf("kept %d bytes, want the one block of %d", len(kept), len(want))
	}
}

func TestGuardCutsALoopThatStartsAfterALongAnswer(t *testing.T) {
	long := legalLines(400)
	loop := strings.Repeat("I will now check the file again and report what I find.\n", 300)
	ok, kept := guardVerdict(long + loop)
	if !ok {
		t.Fatal("a loop after a long legal answer was not cut")
	}
	if want := strings.TrimRight(long, "\n") + "\nI will now check the file again and report what I find."; kept != want {
		t.Fatalf("kept %d bytes, want %d: the long answer and the one statement", len(kept), len(want))
	}
}

func TestGuardSeesTheSameCutWhenTheAnswerStreams(t *testing.T) {
	long := legalLines(400)
	loopAt := len(long)
	loop := strings.Repeat("I will now check the file again and report what I find.\n", 300)
	want := loopAt + len("I will now check the file again and report what I find.\n")
	if got := guardStreamed(long+loop, 37); got != want {
		t.Fatalf("streamed cut at %d, want %d", got, want)
	}
}

func TestGuardRunsOnTheLast64kCharacters(t *testing.T) {
	// An answer far past the window: the cut offset still lands in the whole answer,
	// past the window's start.
	long := legalLines(4000)
	loop := strings.Repeat("I will now check the file again and report what I find.\n", 300)
	got := guardStreamed(long+loop, 4096)
	if got <= len(long) || got > len(long)+len(loop) {
		t.Fatalf("cut at %d, want inside the loop after the long answer (%d)", got, len(long))
	}
}

func TestGuardKeepsALegalAnswerWithItsOwnRepeats(t *testing.T) {
	legal := map[string]string{
		"a short list of equal steps":        "Plan:\n" + strings.Repeat("- run the tests and read the output\n", 11) + "That is all.\n",
		"a code block with a repeated guard": "```go\n" + strings.Repeat("if err != nil { return err }\n", 6) + "```\n",
		"a number table":                     "intro text explaining the table below.\n\n" + strings.Repeat("| 1 | item 2 | 4 |\n", 60),
		"prose with its own words":           legalLines(40),
	}
	for name, text := range legal {
		if ok, _ := guardVerdict(text); ok {
			t.Errorf("%s was cut", name)
		}
	}
}

func TestGuardWaitsForCadenceAndKeepsAShortRepeat(t *testing.T) {
	// Below the examination cadence nothing is examined yet; a short legal answer with
	// a small repeat stays whole at any size.
	if ok, _ := guardVerdict(strings.Repeat("Checking the file now.\n", 12)); ok {
		t.Fatal("12 short repeats under the cadence were examined and cut")
	}
	if ok, _ := guardVerdict(strings.Repeat("Checking the file now.\n", 11) + legalLines(60)); ok {
		t.Fatal("a legal answer with a short repeat was cut")
	}
}

func TestGuardMatchesOneSmallDifferenceAndRefusesALargeOne(t *testing.T) {
	if !unitMatch(foldDigits("Error: the build failed with code 12"), foldDigits("Error: the build failed with code 13")) {
		t.Fatal("one changed digit did not match")
	}
	if unitMatch(foldDigits("Error: the build failed with code 12"), foldDigits("Warning: the tests passed in time")) {
		t.Fatal("different sentences matched")
	}
	if unitMatch("ab", "ab ") {
		t.Fatal("a tiny pair matched on a fuzzy rule")
	}
}

func TestGuardCutsACorruptedRebuildLoop(t *testing.T) {
	text := ""
	for i := 0; i < 30; i++ {
		text += "I will now run the shell command to build the project: go build ./...\n"
	}
	ok, kept := guardVerdict(text)
	if !ok {
		t.Fatal("a repeated rebuild was not cut")
	}
	if want := "I will now run the shell command to build the project: go build ./..."; kept != want {
		t.Fatalf("kept %q, want %q", kept, want)
	}
}

// --- the loop's wiring ---------------------------------------------------------------

// streamedText is the answer text the run streamed before its end, from the forwarded
// response chunks.
func streamedText(events []core.Event) string {
	var b strings.Builder
	for _, e := range events {
		if se, ok := e.(core.StreamEvent); ok {
			if c, ok := se.Event.(core.ResponseChunk); ok {
				b.WriteString(c.Content)
			}
		}
	}
	return b.String()
}

// loopScript streams text in token-sized chunks the way a provider does, then its own
// stream_end.
func loopScript(text string, chunk int, finish string) []core.ProviderStreamEvent {
	events := make([]core.ProviderStreamEvent, 0, len(text)/chunk+2)
	for at := 0; at < len(text); at += chunk {
		end := min(at+chunk, len(text))
		events = append(events, core.ResponseChunk{Type: "response_chunk", Content: text[at:end]})
	}
	return append(events, core.StreamEnd{Type: "stream_end", FinishReason: finish})
}

// endOf returns the run's end event.
func endOf(t *testing.T, events []core.Event) core.AgentEnd {
	t.Helper()
	for _, e := range events {
		if end, ok := e.(core.AgentEnd); ok {
			return end
		}
	}
	t.Fatal("the run emitted no agent_end")
	return core.AgentEnd{}
}

// TestLoopCutsARepeatingStream: a provider that loops on its answer is cut. The run ends
// with repetition_cut, the answer kept is the one statement before the repeat, no chunk
// past the cut reaches a consumer, and the user's stop latch was never fired.
func TestLoopCutsARepeatingStream(t *testing.T) {
	const line = "I will now check the file again and report what I find.\n"
	provider := testutil.New[agent.Provider]("test", loopScript(strings.Repeat(line, 60), 8, "stop")...)
	stop := core.NewRunStop()
	opts := yieldOpts(provider, nil, nil, nil)
	opts.Stop = stop
	opts.Messages = []core.Message{core.NewUser("go")}
	runCtx := core.WithRunStop(agent.WithSessionID(context.Background(), "s-cut"), stop)

	events := runLoopEvents(t, runCtx, opts)
	end := endOf(t, events)
	if end.FinishReason != "repetition_cut" {
		t.Fatalf("finish = %q, want repetition_cut", end.FinishReason)
	}
	// The kept answer is the one statement, its line end with it: the guard keeps whole
	// units, and a trailing blank line is the unit separator, never part of the answer.
	want := line
	if got := end.Message.Content; got != want {
		t.Fatalf("the kept answer = %q, want the one statement %q", got, want)
	}
	// The guard examines on a cadence and a repeat must reach its own count before it
	// fires, so some of the repeat reaches a consumer before the hit; the cut event then
	// names the kept length and the hub trims its live record to it. What the guard bounds
	// is the whole window: a hit always comes inside one window of the repeat's start,
	// and more streamed than that means the loop kept streaming past a hit.
	if streamed := len(streamedText(events)); streamed > guardWindow {
		t.Fatalf("the streamed text = %d bytes, want at most one window (%d): the loop streamed past the hit", streamed, guardWindow)
	}
	if got := end.Turns; got != 1 {
		t.Fatalf("turns = %d, want 1", got)
	}
	if stop.Stopped() {
		t.Fatal("the cut fired the user's stop latch: a cut would read as a cancel")
	}
	// The cut event names the kept length for a consumer that accumulated the chunks.
	cuts := 0
	for _, e := range events {
		if c, ok := e.(core.RepetitionCutEvent); ok {
			cuts++
			if c.Kept != len(want) {
				t.Fatalf("repetition_cut kept = %d, want %d", c.Kept, len(want))
			}
		}
	}
	if cuts != 1 {
		t.Fatalf("repetition_cut events = %d, want 1", cuts)
	}
}

// TestLoopCutKeepsTheCallTokenReport: a cut stops the text, and the provider's end event
// still lands while the stream unwinds, so the call's token report is kept. A cut call
// that reported none would undercount what the session spent.
func TestLoopCutKeepsTheCallTokenReport(t *testing.T) {
	const line = "I will now check the file again and report what I find.\n"
	script := loopScript(strings.Repeat(line, 60), 8, "stop")
	// The end event is the call's report: a real provider sends its counts on it.
	reportPrompt, reportCompletion := 4321, 77
	script[len(script)-1] = core.StreamEnd{Type: "stream_end", FinishReason: "stop",
		PromptEvalCount: &reportPrompt, EvalCount: &reportCompletion}
	provider := testutil.New[agent.Provider]("test", script...)
	opts := yieldOpts(provider, nil, nil, nil)
	opts.Stop = core.NewRunStop()
	opts.Messages = []core.Message{core.NewUser("go")}
	runCtx := core.WithRunStop(agent.WithSessionID(context.Background(), "s-cut-usage"), opts.Stop)

	events := runLoopEvents(t, runCtx, opts)
	end := endOf(t, events)
	if end.FinishReason != "repetition_cut" {
		t.Fatalf("finish = %q, want repetition_cut", end.FinishReason)
	}
	// The call's report rides the model_response event: the capture's record of the call.
	reports := 0
	for _, e := range events {
		if r, ok := e.(core.ModelResponseEvent); ok && r.Status == "ok" {
			reports++
			if r.PromptTokens != 4321 || r.CompletionTokens != 77 {
				t.Fatalf("the cut call's report = %d/%d tokens, want 4321/77: the end event was dropped with the text",
					r.PromptTokens, r.CompletionTokens)
			}
		}
	}
	if reports != 1 {
		t.Fatalf("model_response events = %d, want 1", reports)
	}
}

// TestLoopCutWithNoReportKeepsNoNumber: when the cancel wins the race, the provider's end
// event never lands and the cut call has no token report. The loop records no number for
// it, and never invents one. This is the honest unknown, and it is named here so a later
// change cannot fill it with a guess.
func TestLoopCutWithNoReportKeepsNoNumber(t *testing.T) {
	const line = "I will now check the file again and report what I find.\n"
	// A provider shaped like the real HTTP one on its last send: once the stream context
	// is cancelled it returns without sending its end event, so the report is lost.
	provider := &silentEndProvider{script: loopScript(strings.Repeat(line, 60), 8, "stop")}
	opts := yieldOpts(provider, nil, nil, nil)
	opts.Stop = core.NewRunStop()
	opts.Messages = []core.Message{core.NewUser("go")}
	runCtx := core.WithRunStop(agent.WithSessionID(context.Background(), "s-cut-noreport"), opts.Stop)

	events := runLoopEvents(t, runCtx, opts)
	end := endOf(t, events)
	if end.FinishReason != "repetition_cut" {
		t.Fatalf("finish = %q, want repetition_cut", end.FinishReason)
	}
	for _, e := range events {
		if r, ok := e.(core.ModelResponseEvent); ok && r.Status == "ok" {
			if r.PromptTokens != 0 || r.CompletionTokens != 0 {
				t.Fatalf("the cut call's report = %d/%d tokens, want 0/0: no report arrived, so no number",
					r.PromptTokens, r.CompletionTokens)
			}
			return
		}
	}
	t.Fatal("no model_response event for the cut call")
}

// silentEndProvider sends its script and then returns without its end event once the
// context is cancelled: the shape of a real HTTP provider whose final send races the
// cancel and loses. Its counts ride only that lost end event.
type silentEndProvider struct {
	script []core.ProviderStreamEvent
}

func (p *silentEndProvider) Stream(ctx context.Context, _ []core.Message, _ []core.ToolSchema) <-chan core.ProviderStreamEvent {
	events := make(chan core.ProviderStreamEvent)
	go func() {
		defer close(events)
		for _, event := range p.script {
			select {
			case <-ctx.Done():
				return // no end event: the report is lost with it
			case events <- event:
			}
		}
	}()
	return events
}

func (p *silentEndProvider) ModelName() string                       { return "silent-end" }
func (p *silentEndProvider) SetThinkingLevel(string)                 {}
func (p *silentEndProvider) WithModel(string) agent.Provider         { return p }
func (p *silentEndProvider) WithThinkingLevel(string) agent.Provider { return p }
func (p *silentEndProvider) ListModels() ([]string, error)           { return []string{"silent-end"}, nil }
func (p *silentEndProvider) ModelInfo() (core.ModelInfo, error) {
	return core.ModelInfo{ContextWindow: 8192}, nil
}

// TestLoopCutUnwindsTheProviderGoroutine: the cancel the guard raises reaches the
// provider's stream, whose goroutine returns and closes its channel; the run then ends
// on its own, with no error from the unwound stream.
func TestLoopCutUnwindsTheProviderGoroutine(t *testing.T) {
	const line = "I will now check the file again and report what I find.\n"
	inner := testutil.New[agent.Provider]("test", loopScript(strings.Repeat(line, 2000), 16, "stop")...)
	provider := &unwoundProvider{Provider: inner, done: make(chan struct{}, 64)}
	opts := yieldOpts(provider, nil, nil, nil)
	opts.Messages = []core.Message{core.NewUser("go")}
	runCtx := agent.WithSessionID(context.Background(), "s-unwind")

	events := runLoopEvents(t, runCtx, opts)
	end := endOf(t, events)
	if end.FinishReason != "repetition_cut" {
		t.Fatalf("finish = %q, want repetition_cut", end.FinishReason)
	}
	if end.Error != "" {
		t.Fatalf("the cut reported an error: %q", end.Error)
	}
	select {
	case <-provider.done:
	case <-time.After(testWaitTimeout):
		t.Fatal("the provider's stream goroutine never returned after the cut: a leak")
	}
}

// unwoundProvider wraps a provider and signals when one Stream goroutine's channel is
// closed, the drain of the stream after its last event.
type unwoundProvider struct {
	agent.Provider
	done chan struct{}
}

func (p *unwoundProvider) Stream(ctx context.Context, messages []core.Message, tools []core.ToolSchema) <-chan core.ProviderStreamEvent {
	inner := p.Provider.Stream(ctx, messages, tools)
	out := make(chan core.ProviderStreamEvent)
	go func() {
		defer close(out)
		defer func() { p.done <- struct{}{} }()
		for e := range inner {
			out <- e
		}
	}()
	return out
}

// TestLoopKeepsALongAnswerWithLegalRepeats: a long, legal answer that carries a small
// list and a short repeat of its own runs whole to its stop.
func TestLoopKeepsALongAnswerWithLegalRepeats(t *testing.T) {
	text := legalLines(300) +
		"Plan:\n" + strings.Repeat("- run the tests and read the output\n", 11) +
		"That is all.\n"
	provider := testutil.New[agent.Provider]("test", loopScript(text, 8, "stop")...)
	opts := yieldOpts(provider, nil, nil, nil)
	opts.Messages = []core.Message{core.NewUser("go")}
	runCtx := agent.WithSessionID(context.Background(), "s-legal")

	events := runLoopEvents(t, runCtx, opts)
	end := endOf(t, events)
	if end.FinishReason != "stop" {
		t.Fatalf("finish = %q, want stop: a legal answer was cut", end.FinishReason)
	}
	if got := end.Message.Content; got != text {
		t.Fatalf("the answer changed: %d bytes, want the %d the model sent", len(got), len(text))
	}
	for _, e := range events {
		if _, ok := e.(core.RepetitionCutEvent); ok {
			t.Fatal("a legal answer raised repetition_cut")
		}
	}
}

// TestLoopCutRunsNoCallOfTheCutAnswer: a call that arrives in the cut answer never runs;
// the run ends on the cut before any tool round.
func TestLoopCutRunsNoCallOfTheCutAnswer(t *testing.T) {
	const line = "I will now check the file again and report what I find.\n"
	ran := false
	tools := map[string]core.Tool{"echo": {Description: "echo", Run: func(context.Context, map[string]any) (string, error) {
		ran = true
		return "ran", nil
	}}}
	provider := testutil.NewScripts[agent.Provider]("test",
		loopScript(strings.Repeat(line, 60), 8, "stop"),
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "echo", Arguments: map[string]any{}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
	)
	opts := yieldOpts(provider, tools, nil, nil)
	opts.Messages = []core.Message{core.NewUser("go")}
	runCtx := agent.WithSessionID(context.Background(), "s-nocall")

	events := runLoopEvents(t, runCtx, opts)
	end := endOf(t, events)
	if end.FinishReason != "repetition_cut" {
		t.Fatalf("finish = %q, want repetition_cut", end.FinishReason)
	}
	if ran {
		t.Fatal("a tool ran after the cut")
	}
	if got := provider.Calls(); got != 1 {
		t.Fatalf("provider calls = %d, want 1: the cut answer started a tool round", got)
	}
}
