package store

// The durable-question read: the transcript is the only place a restart finds the cards a
// process held in memory. This pins which rows answer as live questions and which do not.

import (
	"context"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/core"
)

func TestDurableQuestionsReadsTheTranscript(t *testing.T) {
	st, err := Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()
	if err := st.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	issued := "2026-01-02T03:04:05Z"

	// 1. an unanswered card on a call: the question a restart must keep asking
	if err := st.AppendMessage(ctx, "s1", core.QuestionCard{
		CardID: "c-open", CallID: "call-open", Title: "rm -rf build", Timestamp: issued,
		Options: []core.QuestionOption{{Label: "approve"}, {Label: "deny"}}, AllowText: true,
	}); err != nil {
		t.Fatalf("append open card: %v", err)
	}
	// 2. an answered card whose result never landed (the process died between them)
	if err := st.AppendMessage(ctx, "s1", core.QuestionCard{
		CardID: "c-answered", CallID: "call-answered", Title: "deploy", Timestamp: issued,
	}); err != nil {
		t.Fatalf("append answered card: %v", err)
	}
	if err := st.AppendMessage(ctx, "s1", core.NewVerdictRecord("c-answered", []int{2}, []string{"deny"}, "", false, false)); err != nil {
		t.Fatalf("append verdict: %v", err)
	}
	// 3. an answered card whose result DID land: nothing to rejoin
	if err := st.AppendMessage(ctx, "s1", core.QuestionCard{
		CardID: "c-done", CallID: "call-done", Title: "ls", Timestamp: issued,
	}); err != nil {
		t.Fatalf("append done card: %v", err)
	}
	if err := st.AppendMessage(ctx, "s1", core.NewVerdictRecord("c-done", []int{1}, []string{"yes"}, "", false, false)); err != nil {
		t.Fatalf("append done verdict: %v", err)
	}
	if err := st.AppendMessage(ctx, "s1", core.NewToolResult("ok", "call-done", false)); err != nil {
		t.Fatalf("append done result: %v", err)
	}

	got, err := st.DurableQuestions(ctx)
	if err != nil {
		t.Fatalf("durable questions: %v", err)
	}
	byID := map[string]bool{}
	for _, dq := range got {
		byID[dq.Prompt.ID] = true
		if dq.SessionID != "s1" {
			t.Errorf("card %s names session %q", dq.Prompt.ID, dq.SessionID)
		}
		if dq.Prompt.TimeoutS != 0 {
			t.Errorf("card %s carries a timer (%ds) - a restarted question never expires", dq.Prompt.ID, dq.Prompt.TimeoutS)
		}
		if dq.Prompt.IssuedAt.IsZero() {
			t.Errorf("card %s lost its issued time", dq.Prompt.ID)
		}
		if dq.Answer != nil && dq.Prompt.ID == "c-answered" && dq.Answer.OptionIndex != 2 {
			t.Errorf("answered card carries %+v, want the recorded deny", dq.Answer)
		}
	}
	if !byID["c-open"] {
		t.Error("the unanswered card is missing from the durable read")
	}
	if !byID["c-answered"] {
		t.Error("the answered card with no result row is missing - its answer would be lost")
	}
	if byID["c-done"] {
		t.Error("a card whose answer and result both landed came back as durable")
	}
	want := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, dq := range got {
		if dq.Prompt.ID == "c-open" && !dq.Prompt.IssuedAt.Equal(want) {
			t.Errorf("issued at = %s, want the card's own %s", dq.Prompt.IssuedAt, want)
		}
	}
}

// TestUnfinishedRunsReadsTheWireTail: the sessions a run cut short leaves behind are the ones
// whose newest ASSISTANT row asks for calls; a turn whose results landed, or a session that
// ended on an answer, is finished and answers nothing.
func TestUnfinishedRunsReadsTheWireTail(t *testing.T) {
	st, err := Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()

	// cut: the process died inside the last call - no result landed.
	if err := st.CreateSession(ctx, "cut", "", ""); err != nil {
		t.Fatalf("create cut session: %v", err)
	}
	if err := st.AppendMessage(ctx, "cut", core.NewUser("run it")); err != nil {
		t.Fatalf("append user: %v", err)
	}
	if err := st.AppendMessage(ctx, "cut", core.Assistant{ToolCalls: []core.ToolCall{{ID: "c1", Name: "shell.run"}}}); err != nil {
		t.Fatalf("append assistant: %v", err)
	}

	// done: every call answered, the turn completed with a text answer.
	if err := st.CreateSession(ctx, "done", "", ""); err != nil {
		t.Fatalf("create done session: %v", err)
	}
	if err := st.AppendMessage(ctx, "done", core.NewUser("run it")); err != nil {
		t.Fatalf("append user: %v", err)
	}
	if err := st.AppendMessage(ctx, "done", core.Assistant{ToolCalls: []core.ToolCall{{ID: "c2", Name: "shell.run"}}}); err != nil {
		t.Fatalf("append assistant: %v", err)
	}
	if err := st.AppendMessage(ctx, "done", core.NewToolResult("ok", "c2", false)); err != nil {
		t.Fatalf("append result: %v", err)
	}
	if err := st.AppendMessage(ctx, "done", core.Assistant{Content: "all finished"}); err != nil {
		t.Fatalf("append answer: %v", err)
	}

	// idle: a user turn the process never answered - no call was ever executed, so there is
	// no unfinished call to land.
	if err := st.CreateSession(ctx, "idle", "", ""); err != nil {
		t.Fatalf("create idle session: %v", err)
	}
	if err := st.AppendMessage(ctx, "idle", core.NewUser("hello")); err != nil {
		t.Fatalf("append idle user: %v", err)
	}

	ids, err := st.UnfinishedRuns(ctx)
	if err != nil {
		t.Fatalf("unfinished runs: %v", err)
	}
	if len(ids) != 1 || ids[0] != "cut" {
		t.Fatalf("unfinished runs = %v, want exactly the session whose wire ends in a call", ids)
	}
}

// TestDurableQuestionsKeepCardFields: a card row written with the intent line, the command
// and the facts comes back with them after a restart, so the rehydrated card still shows
// the line, the facts and the command.
func TestDurableQuestionsKeepCardFields(t *testing.T) {
	st, err := Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()
	if err := st.CreateSession(ctx, "s1", "", ""); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := st.AppendMessage(ctx, "s1", core.QuestionCard{
		CardID: "c1", CallID: "call-1", Title: "Remove the build folder",
		Intent:  "Remove the build folder",
		Command: "rm -rf build",
		Facts:   "write - runs in /repo (inside the workspace)",
	}); err != nil {
		t.Fatalf("append card: %v", err)
	}
	got, err := st.DurableQuestions(ctx)
	if err != nil {
		t.Fatalf("durable questions: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("durable questions = %d, want 1", len(got))
	}
	p := got[0].Prompt
	if p.Intent != "Remove the build folder" || p.Command != "rm -rf build" || p.Facts != "write - runs in /repo (inside the workspace)" {
		t.Fatalf("rehydrated prompt = %+v, want intent, command and facts kept", p)
	}
	if p.Title != "Remove the build folder" {
		t.Fatalf("rehydrated title = %q, want the agent's line", p.Title)
	}
}
