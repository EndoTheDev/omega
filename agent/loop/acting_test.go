package loop

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/testutil"
	"github.com/EndoTheDev/omega/core"
)

// actingTools is the small tool set the acting tests drive: one read-only tool, one that
// changes something, and the shell pair the one-tool mode knows.
func actingTools(ranMut, ranRead *int32) map[string]core.Tool {
	return map[string]core.Tool{
		"files.read": {
			Description: "read a file",
			ReadOnly:    true,
			Parameters:  map[string]any{"type": "object"},
			Run: func(context.Context, map[string]any) (string, error) {
				atomic.AddInt32(ranRead, 1)
				return "read ok", nil
			},
		},
		"files.write": {
			Description: "write a file",
			Parameters:  map[string]any{"type": "object"},
			Run: func(context.Context, map[string]any) (string, error) {
				atomic.AddInt32(ranMut, 1)
				return "wrote", nil
			},
		},
		"shell.run": {
			Description: "run a command",
			Parameters:  map[string]any{"type": "object"},
			Run: func(_ context.Context, args map[string]any) (string, error) {
				atomic.AddInt32(ranMut, 1)
				cmd, _ := args["command"].(string)
				return "ran " + cmd, nil
			},
		},
		"shell.list": {
			Description: "list shells",
			ReadOnly:    true,
			Parameters:  map[string]any{"type": "object"},
			Run: func(context.Context, map[string]any) (string, error) {
				atomic.AddInt32(ranRead, 1)
				return "listed", nil
			},
		},
	}
}

func actingSchemaNames(tools []core.ToolSchema) []string {
	names := make([]string, 0, len(tools))
	for _, t := range tools {
		names = append(names, t.Name)
	}
	sort.Strings(names)
	return names
}

// TestExplainOnlyNeverRunsAChangingTool: explain-only offers only the read-only tools,
// refuses a call that would change something with the reason, and lets a read-only tool
// run. It also says so when it cannot act.
func TestExplainOnlyNeverRunsAChangingTool(t *testing.T) {
	var ranMut, ranRead int32
	provider := testutil.NewScripts[agent.Provider]("fake",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "files.write", Arguments: map[string]any{"path": "x"}}},
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c2", Name: "files.read", Arguments: map[string]any{"path": "x"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "I can only explain; I cannot write the file."},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	events := runLoopEvents(t, context.Background(), agent.LoopOptions{
		Provider:   provider,
		Messages:   []core.Message{core.NewUser("write x")},
		Tools:      actingTools(&ranMut, &ranRead),
		ActingMode: agent.ActingExplainOnly,
	})

	if atomic.LoadInt32(&ranMut) != 0 {
		t.Fatalf("explain-only ran a changing tool %d time(s)", ranMut)
	}
	if atomic.LoadInt32(&ranRead) != 1 {
		t.Fatalf("explain-only read-only tool ran %d time(s), want 1", ranRead)
	}
	// The wire offers only the read-only tools; the mutating ones are cut.
	if got := strings.Join(actingSchemaNames(provider.LastTools), ","); got != "files.read,shell.list" {
		t.Errorf("explain-only offered [%s], want [files.read,shell.list]", got)
	}
	var refusal string
	for _, e := range events {
		if tr, ok := e.(core.ToolResultEvent); ok && tr.Message.ToolCallID == "c1" {
			refusal = tr.Message.Content
			if !tr.Message.IsError {
				t.Errorf("the refused call is not an error result")
			}
		}
	}
	if !strings.Contains(refusal, "explain-only mode") || !strings.Contains(refusal, "files.write") {
		t.Errorf("refusal = %q, want it to name explain-only and the tool", refusal)
	}
}

// planGate is a gate that can show a dry-run plan; release decides the operator's click.
type planGate struct {
	asked     chan string
	release   chan bool
	gateCalls int32
	planCalls int32
	mu        sync.Mutex
	plan      string
}

func (g *planGate) Gate(context.Context, string, map[string]any) (string, error) {
	atomic.AddInt32(&g.gateCalls, 1)
	return "", nil
}

func (g *planGate) ApprovePlan(_ context.Context, plan string) error {
	atomic.AddInt32(&g.planCalls, 1)
	g.mu.Lock()
	g.plan = plan
	g.mu.Unlock()
	g.asked <- plan
	if ok := <-g.release; !ok {
		return fmt.Errorf("dry run plan not started (human_card): the user refused")
	}
	return nil
}

func (g *planGate) Plan() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.plan
}

// TestDryRunShowsPlanAndRunsOnlyAfterTheClick: dry run plans the calls, runs nothing
// before the operator's click, then runs the calls with the approval check guarding each
// step. A refused click leaves every call unrun.
func TestDryRunShowsPlanAndRunsOnlyAfterTheClick(t *testing.T) {
	for _, click := range []bool{true, false} {
		name := "clicked"
		if !click {
			name = "refused"
		}
		t.Run(name, func(t *testing.T) {
			var ranMut, ranRead int32
			provider := testutil.NewScripts[agent.Provider]("fake",
				[]core.ProviderStreamEvent{
					core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "shell.run", Arguments: map[string]any{"command": "echo hello"}}},
					core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
				},
				[]core.ProviderStreamEvent{
					core.ResponseChunk{Type: "response_chunk", Content: "done"},
					core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
				},
			)
			gate := &planGate{asked: make(chan string, 1), release: make(chan bool, 1)}
			events := make(chan core.Event, 256)
			done := make(chan struct{})
			go func() {
				defer close(events)
				defer close(done)
				Loop{}.Run(context.Background(), agent.LoopOptions{
					Provider:   provider,
					Messages:   []core.Message{core.NewUser("say hello")},
					Tools:      actingTools(&ranMut, &ranRead),
					ActingMode: agent.ActingDryRun,
					Approvals:  gate,
					Events:     events,
				})
			}()

			var plan string
			select {
			case plan = <-gate.asked:
			case <-time.After(testWaitTimeout):
				t.Fatal("the dry-run plan never reached the operator")
			}
			if !strings.Contains(plan, "shell.run") || !strings.Contains(plan, "echo hello") {
				t.Errorf("plan = %q, want the tool and the command it would run", plan)
			}
			if atomic.LoadInt32(&ranMut) != 0 {
				t.Fatalf("a dry-run call ran before the operator's click")
			}
			gate.release <- click

			var results []core.ToolResult
			for e := range events {
				if tr, ok := e.(core.ToolResultEvent); ok {
					results = append(results, tr.Message)
				}
			}
			<-done

			if len(results) != 1 {
				t.Fatalf("tool results = %d, want 1", len(results))
			}
			if click {
				if atomic.LoadInt32(&ranMut) != 1 {
					t.Fatalf("after the click the command ran %d time(s), want 1", ranMut)
				}
				if got := atomic.LoadInt32(&gate.gateCalls); got != 1 {
					t.Errorf("approval gate guarded the started step %d time(s), want 1", got)
				}
				if results[0].Content != "ran echo hello" {
					t.Errorf("result = %q, want the command's output", results[0].Content)
				}
			} else {
				if atomic.LoadInt32(&ranMut) != 0 {
					t.Fatalf("a refused plan ran the command %d time(s), want 0", ranMut)
				}
				if !results[0].IsError || !strings.Contains(results[0].Content, "not started") {
					t.Errorf("refused result = %+v, want an error saying the plan did not start", results[0])
				}
			}
		})
	}
}

// TestDryRunOneClickStartsTheWholeRun: a run whose plan spans two tool-call batches asks
// the operator once. After the one click both batches run, and the ordinary approval
// check guards every call; no second plan card is raised.
func TestDryRunOneClickStartsTheWholeRun(t *testing.T) {
	var ranMut, ranRead int32
	provider := testutil.NewScripts[agent.Provider]("fake",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "shell.run", Arguments: map[string]any{"command": "echo one"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c2", Name: "shell.run", Arguments: map[string]any{"command": "echo two"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "both steps ran"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	gate := &planGate{asked: make(chan string, 2), release: make(chan bool, 1)}
	events := make(chan core.Event, 256)
	done := make(chan struct{})
	go func() {
		defer close(events)
		defer close(done)
		Loop{}.Run(context.Background(), agent.LoopOptions{
			Provider:   provider,
			Messages:   []core.Message{core.NewUser("say one then two")},
			Tools:      actingTools(&ranMut, &ranRead),
			ActingMode: agent.ActingDryRun,
			Approvals:  gate,
			Events:     events,
		})
	}()

	var plan string
	select {
	case plan = <-gate.asked:
	case <-time.After(testWaitTimeout):
		t.Fatal("the dry-run plan never reached the operator")
	}
	if !strings.Contains(plan, "echo one") {
		t.Errorf("plan = %q, want the first step's command", plan)
	}
	if atomic.LoadInt32(&ranMut) != 0 {
		t.Fatalf("a dry-run call ran before the operator's click")
	}
	gate.release <- true

	var results []core.ToolResult
	deadline := time.After(testWaitTimeout)
drain:
	for {
		select {
		case e, ok := <-events:
			if !ok {
				break drain
			}
			if tr, ok := e.(core.ToolResultEvent); ok {
				results = append(results, tr.Message)
			}
		case extra := <-gate.asked:
			t.Errorf("a second plan card was raised in the same run: %q", extra)
			gate.release <- false
		case <-deadline:
			t.Fatal("the run never finished after the plan was approved")
		}
	}
	<-done

	if got := atomic.LoadInt32(&gate.planCalls); got != 1 {
		t.Errorf("plan cards raised = %d, want 1 for the whole run", got)
	}
	if atomic.LoadInt32(&ranMut) != 2 {
		t.Errorf("commands ran %d time(s) after the one click, want 2", ranMut)
	}
	if got := atomic.LoadInt32(&gate.gateCalls); got != 2 {
		t.Errorf("approval gate guarded %d call(s), want 2 - one per step", got)
	}
	if len(results) != 2 {
		t.Fatalf("tool results = %d, want 2", len(results))
	}
	if results[0].Content != "ran echo one" || results[1].Content != "ran echo two" {
		t.Errorf("results = [%q, %q], want both commands' output", results[0].Content, results[1].Content)
	}
}

// TestAgentWithoutActingModeActsAsTodayAndTheGateStillGuards: an empty acting mode is act
// - the tool runs exactly as before and the approval check is consulted on every step.
func TestAgentWithoutActingModeActsAsTodayAndTheGateStillGuards(t *testing.T) {
	var ranMut, ranRead int32
	provider := testutil.NewScripts[agent.Provider]("fake",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "shell.run", Arguments: map[string]any{"command": "echo today"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "done"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	gate := &planGate{asked: make(chan string, 1), release: make(chan bool, 1)}
	events := runLoopEvents(t, context.Background(), agent.LoopOptions{
		Provider: provider,
		Messages: []core.Message{core.NewUser("run")},
		Tools:    actingTools(&ranMut, &ranRead),
		// no ActingMode: the behaviour of every agent before the setting existed
		Approvals: gate,
	})
	if atomic.LoadInt32(&ranMut) != 1 {
		t.Fatalf("an agent with no acting mode ran the tool %d time(s), want 1", ranMut)
	}
	if got := atomic.LoadInt32(&gate.gateCalls); got != 1 {
		t.Errorf("approval check consulted %d time(s), want 1", got)
	}
	if len(gate.asked) != 0 {
		t.Error("an act run asked for a dry-run plan")
	}
	_ = events
}

// TestActingModeNeverChangesTheOneToolCut: the one-tool mode still cuts to the shell
// family + view exactly as before when the acting mode is act, and explain-only does not
// narrow a normal agent to the shell family.
func TestActingModeNeverChangesTheOneToolCut(t *testing.T) {
	var ranMut, ranRead int32
	tools := actingTools(&ranMut, &ranRead)
	tools[agent.ViewToolName] = core.Tool{Description: "view", ReadOnly: true, Parameters: map[string]any{"type": "object"}, Run: func(context.Context, map[string]any) (string, error) { return "", nil }}

	cases := []struct {
		name   string
		mode   string
		acting string
		want   string
	}{
		{"one-tool stays the shell family", agent.ModeOneTool, agent.ActingAct, "shell.list,shell.run,view"},
		{"one-tool + explain-only is the read-only half of it", agent.ModeOneTool, agent.ActingExplainOnly, "shell.list,view"},
		{"normal + explain-only keeps a read-only file tool", agent.ModeNormal, agent.ActingExplainOnly, "files.read,shell.list,view"},
		{"normal + act offers everything", agent.ModeNormal, agent.ActingAct, "files.read,files.write,shell.list,shell.run,view"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			provider := testutil.New[agent.Provider]("fake",
				core.ResponseChunk{Type: "response_chunk", Content: "ok"},
				core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
			)
			runLoop(t, context.Background(), agent.LoopOptions{
				Provider:   provider,
				Messages:   []core.Message{core.NewUser("hi")},
				Tools:      tools,
				Mode:       tc.mode,
				ActingMode: tc.acting,
			})
			if got := strings.Join(actingSchemaNames(provider.LastTools), ","); got != tc.want {
				t.Errorf("offered [%s], want [%s]", got, tc.want)
			}
		})
	}
}
