package verdict

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

func toolRun(t *testing.T, p *verdictToolProvider, ctx context.Context, args map[string]any) <-chan toolResult {
	t.Helper()
	ch := make(chan toolResult, 1)
	go func() {
		s, err := p.Tools()["verdict.request"].Run(ctx, args)
		ch <- toolResult{s: s, err: err}
	}()
	return ch
}

type toolResult struct {
	s   string
	err error
}

func drainTool(t *testing.T, ch <-chan toolResult) toolResult {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(2 * time.Second):
		t.Fatal("tool did not return within 2s")
		return toolResult{}
	}
}

func interactiveCtx(session string) context.Context {
	ctx := context.Background()
	ctx = core.WithRunOrigin(ctx, "interactive")
	if session != "" {
		ctx = agent.WithSessionID(ctx, session)
	}
	return ctx
}

func requestArgs(extra map[string]any) map[string]any {
	args := map[string]any{"title": "q"}
	for k, v := range extra {
		args[k] = v
	}
	return args
}

// TestDottedWirePin pins the registry shape: exactly one dotted verdict tool.
func TestDottedWirePin(t *testing.T) {
	p := &verdictToolProvider{hub: NewHub(nil, nil)}
	tools := p.Tools()
	if len(tools) != 1 {
		t.Fatalf("provider ships %d tools, want exactly verdict.request: %v", len(tools), tools)
	}
	tl, ok := tools["verdict.request"]
	if !ok {
		t.Fatal("verdict.request missing from the provider map")
	}
	if _, has := tools["verdict"]; has {
		t.Fatal("the flat `verdict` tool must be gone (registry unification phase 2)")
	}
	if len(tl.Actions) != 0 {
		t.Fatalf("verdict.request carries Actions %v - the verb is the name, no action protocol", tl.Actions)
	}
	if !reflect.DeepEqual(tl.Parameters["required"], []string{"title"}) {
		t.Fatalf("required = %v, want [title] and nothing else", tl.Parameters["required"])
	}
	props := tl.Parameters["properties"].(map[string]any)
	if _, has := props["action"]; has {
		t.Fatal("verdict.request schema carries an action property - the verb IS the name")
	}
}

func TestToolRefusesBackgroundOrigins(t *testing.T) {
	h := NewHub(nil, nil)
	p := &verdictToolProvider{hub: h}
	args := requestArgs(map[string]any{"options": []any{"y"}})

	for _, origin := range []string{"cron", "delegate", "kanban", "subagent", "agent"} {
		// A run that should refuse must refuse at once. An origin the gate misses
		// opens a card instead, and waits for a person who is not there, so a short
		// deadline turns that wait into a clear failure.
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		ctx = core.WithRunOrigin(ctx, origin)
		done := make(chan error, 1)
		go func() {
			_, err := p.Tools()["verdict.request"].Run(ctx, args)
			done <- err
		}()
		select {
		case err := <-done:
			// The refusal must be the background one. Any other error means the tool
			// went past the issuer gate, and a deadline only ends the wait it caused.
			if err == nil || !strings.Contains(err.Error(), "not available in background turns") {
				t.Fatalf("origin %q must refuse the verdict tool for its background origin, got %v", origin, err)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("origin %q did not refuse the verdict tool: it waited instead", origin)
		}
		cancel()
	}
}

func TestToolRequiresTitleAndShape(t *testing.T) {
	h := NewHub(nil, nil)
	p := &verdictToolProvider{hub: h}

	cases := []struct {
		name string
		args map[string]any
		want string
	}{
		{"no title", map[string]any{"options": []any{"y"}}, "title is required"},
		{"blank title", requestArgs(map[string]any{"title": "   ", "options": []any{"y"}}), "title is required"},
		{"no options no allowtext", requestArgs(nil), "at least one option or allow_text"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := p.Tools()["verdict.request"].Run(interactiveCtx("s1"), tc.args)
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if !containsStr(err.Error(), tc.want) {
				t.Fatalf("err = %v, want containing %q", err, tc.want)
			}
		})
	}
}

func TestToolBlocksAndReturnsVerdictJSON(t *testing.T) {
	h := NewHub(nil, nil)
	p := &verdictToolProvider{hub: h}
	args := requestArgs(map[string]any{"title": "Approve?", "body": "ship it", "options": []any{"yes", "no"}})
	ch := toolRun(t, p, interactiveCtx("s1"), args)

	cards := waitForPending(t, h, "s1", 1)
	if cards[0].Title != "Approve?" {
		t.Fatalf("Pending = %+v, want one Approve? card", cards)
	}
	if _, err := h.Answer("s1", "", core.QuestionAnswer{OptionIndex: 1}); err != nil {
		t.Fatalf("Answer: %v", err)
	}
	r := drainTool(t, ch)
	if r.err != nil {
		t.Fatalf("tool error: %v", r.err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(r.s), &got); err != nil {
		t.Fatalf("tool result not JSON: %v (raw: %q)", err, r.s)
	}
	if got["verdict"] != "answer" || got["option"] != "yes" || got["option_index"] != float64(1) {
		t.Fatalf("tool result = %v, want verdict=answer option=yes option_index=1", got)
	}
}

func TestToolParsesDescribedOptionsAndMulti(t *testing.T) {
	h := NewHub(nil, nil)
	p := &verdictToolProvider{hub: h}
	args := requestArgs(map[string]any{
		"title": "Which lanes?",
		"options": []any{
			map[string]any{"label": "Ship", "description": "merge now"},
			map[string]any{"label": "Hold"},
			"Stop",
		},
		"multi":      true,
		"allow_text": true,
	})
	ch := toolRun(t, p, interactiveCtx("s1"), args)
	cards := waitForPending(t, h, "s1", 1)
	if len(cards[0].Options) != 3 {
		t.Fatalf("parsed options = %+v, want 3 rows", cards[0].Options)
	}
	if cards[0].Options[0].Label != "Ship" || cards[0].Options[0].Description != "merge now" {
		t.Fatalf("first option = %+v, want label Ship description merge-now", cards[0].Options[0])
	}
	if cards[0].Options[2].Label != "Stop" {
		t.Fatalf("string pick = %+v, want a label-only Stop row", cards[0].Options[2])
	}
	if !cards[0].Multi || !cards[0].AllowText {
		t.Fatalf("card flags multi=%v allow_text=%v, want both true", cards[0].Multi, cards[0].AllowText)
	}
	if _, err := h.Answer("s1", cards[0].ID, core.QuestionAnswer{OptionIndexes: []int{1, 3}}); err != nil {
		t.Fatalf("Answer: %v", err)
	}
	r := drainTool(t, ch)
	if r.err != nil {
		t.Fatalf("tool error: %v", r.err)
	}
	var got map[string]any
	_ = json.Unmarshal([]byte(r.s), &got)
	ixs, ok := got["option_indexes"].([]any)
	if !ok || len(ixs) != 2 || ixs[0] != float64(1) || ixs[1] != float64(3) {
		t.Fatalf("tool result indexes = %v, want [1 3]", got["option_indexes"])
	}
	opts, _ := got["options"].([]any)
	if len(opts) != 2 || opts[0] != "Ship" || opts[1] != "Stop" {
		t.Fatalf("tool result labels = %v, want [Ship Stop]", got["options"])
	}
}

func TestToolTimeoutFloorClampsTinyOverride(t *testing.T) {
	h := NewHub(nil, nil)
	p := &verdictToolProvider{hub: h}
	args := requestArgs(map[string]any{"options": []any{"y"}, "timeout_s": float64(2)})
	ch := toolRun(t, p, interactiveCtx("s1"), args)
	cards := waitForPending(t, h, "s1", 1)
	if cards[0].TimeoutS != minTimeout {
		t.Fatalf("clamped TimeoutS = %d, want %d (the floor)", cards[0].TimeoutS, minTimeout)
	}
	_, _ = h.Answer("s1", cards[0].ID, core.QuestionAnswer{OptionIndex: 1})
	_ = drainTool(t, ch)
}

func TestToolAllowTextOnlyCard(t *testing.T) {
	h := NewHub(nil, nil)
	p := &verdictToolProvider{hub: h}
	args := requestArgs(map[string]any{"title": "Name it", "allow_text": true})
	ch := toolRun(t, p, interactiveCtx("s1"), args)
	waitForPending(t, h, "s1", 1)
	_, _ = h.Answer("s1", "", core.QuestionAnswer{Text: "omega"})
	r := drainTool(t, ch)
	if r.err != nil {
		t.Fatalf("tool error: %v", r.err)
	}
	var got map[string]any
	_ = json.Unmarshal([]byte(r.s), &got)
	if got["verdict"] != "answer" || got["text"] != "omega" {
		t.Fatalf("tool result = %v, want verdict=answer text=omega", got)
	}
}

func TestToolRefusesWithoutSeam(t *testing.T) {
	p := &verdictToolProvider{hub: nil}
	_, err := p.Tools()["verdict.request"].Run(interactiveCtx("s1"), requestArgs(map[string]any{"options": []any{"y"}}))
	if err == nil {
		t.Fatal("tool must refuse when the seam is not mounted")
	}
}
