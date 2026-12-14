package verdict

// The restart lane of the hub: a card the transcript holds is answerable again after a
// restart, a re-ask joins it instead of minting a second question, and an answer nobody is
// parked on is reported to the host that runs the work it releases.

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// durableStore is a store whose transcript is one prepared card list.
type durableStore struct {
	agent.StoreProvider
	cards    []agent.DurableQuestion
	mu       sync.Mutex
	appended []core.Message
}

func (s *durableStore) DurableQuestions(context.Context) ([]agent.DurableQuestion, error) {
	return s.cards, nil
}

func (s *durableStore) AppendMessage(_ context.Context, _ string, msg core.Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.appended = append(s.appended, msg)
	return nil
}

func (s *durableStore) rows() []core.Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]core.Message(nil), s.appended...)
}

func durableCard(issued time.Time) agent.DurableQuestion {
	return agent.DurableQuestion{
		SessionID: "s1",
		Prompt: core.QuestionPrompt{
			ID:        "card1",
			SessionID: "s1",
			Title:     "rm -rf build",
			Body:      "approval gate - manual: the command writes",
			Options: []core.QuestionOption{
				{Label: "approve", Description: "run the command"},
				{Label: "deny", Description: "refuse"},
			},
			AllowText: true,
			CallID:    "call1",
			IssuedAt:  issued,
		},
	}
}

// TestDurableQuestionSurvivesAndAnswers: the card the transcript holds is pending again,
// with its ORIGINAL time and no timer, and answering it releases the parked re-ask.
func TestDurableQuestionSurvivesAndAnswers(t *testing.T) {
	issued := time.Now().Add(-3 * time.Hour)
	st := &durableStore{cards: []agent.DurableQuestion{durableCard(issued)}}
	h := NewHub(st, nil)
	h.SetDeadline(20 * time.Minute)

	pending := h.Pending("s1")
	if len(pending) != 1 || pending[0].ID != "card1" {
		t.Fatalf("pending after a restart = %+v, want the durable card", pending)
	}
	if !pending[0].IssuedAt.Equal(issued) {
		t.Errorf("issued at = %s, want the original %s", pending[0].IssuedAt, issued)
	}
	if !pending[0].ExpiresAt.IsZero() {
		t.Errorf("a durable card carries an expiry (%s) - it must never expire", pending[0].ExpiresAt)
	}

	// The resume run executes the same call: Ask joins the card instead of asking again.
	answer := make(chan core.QuestionAnswer, 1)
	go func() {
		v, err := h.Ask(context.Background(), core.QuestionPrompt{SessionID: "s1", CallID: "call1", Title: "rm -rf build"})
		if err != nil {
			t.Errorf("joined ask: %v", err)
		}
		answer <- v
	}()
	waitForJoin(t, h, "call1")

	if _, err := h.Answer("s1", "card1", core.QuestionAnswer{OptionIndex: 1}); err != nil {
		t.Fatalf("answer the durable card: %v", err)
	}
	select {
	case v := <-answer:
		if v.Option == "" && v.OptionIndex != 1 {
			t.Errorf("joined answer = %+v, want the recorded approve", v)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the joined ask never returned the answer")
	}
	if n := h.Pending("s1"); len(n) != 0 {
		t.Errorf("a settled card is still pending: %+v", n)
	}
	// One card row is all the transcript holds: the re-ask minted no second question.
	cards := 0
	for _, m := range st.rows() {
		if _, ok := m.(core.QuestionCard); ok {
			cards++
		}
	}
	if cards != 0 {
		t.Errorf("the re-ask persisted %d new card row(s), want 0", cards)
	}
}

// TestDurableAnsweredCardAnswersTheReAsk: the process died between the answer record and the
// tool result. The card is settled from its record, so the resumed call executes the decision
// the human already made - nothing is asked again and nothing is re-checked.
func TestDurableAnsweredCardAnswersTheReAsk(t *testing.T) {
	dq := durableCard(time.Now().Add(-time.Hour))
	record := core.NewVerdictRecord("card1", []int{2}, []string{"deny"}, "", false, false)
	answer := core.QuestionAnswer{
		CardID: "card1", OptionIndex: record.OptionIndex, Option: record.Option,
		OptionIndexes: record.OptionIndexes, Options: record.Options,
	}
	dq.Answer = &answer
	st := &durableStore{cards: []agent.DurableQuestion{dq}}
	h := NewHub(st, nil)

	if p := h.Pending("s1"); len(p) != 0 {
		t.Fatalf("an answered card lists as pending: %+v", p)
	}
	v, err := h.Ask(context.Background(), core.QuestionPrompt{SessionID: "s1", CallID: "call1"})
	if err != nil {
		t.Fatalf("re-ask: %v", err)
	}
	if v.OptionIndex != 2 || v.Option != "deny" || v.CardID != "card1" {
		t.Errorf("re-ask answer = %+v, want the recorded deny on card1", v)
	}
	if len(st.rows()) != 0 {
		t.Errorf("the re-ask persisted %d row(s), want 0", len(st.rows()))
	}
}

// TestAnswerWithoutWaiterReports: a card answered with no Ask parked on it (the asking run
// died) reports the answer to the host, which runs the work it releases.
func TestAnswerWithoutWaiterReports(t *testing.T) {
	st := &durableStore{cards: []agent.DurableQuestion{durableCard(time.Now())}}
	h := NewHub(st, nil)
	var got []core.QuestionPrompt
	var mu sync.Mutex
	h.OnCardAnswered(func(c core.QuestionPrompt, v core.QuestionAnswer) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, c)
	})
	if _, err := h.Answer("s1", "card1", core.QuestionAnswer{OptionIndex: 1}); err != nil {
		t.Fatalf("answer: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || got[0].CallID != "call1" {
		t.Fatalf("reported answers = %+v, want the one card with its call id", got)
	}
}

// TestAnsweredLiveCardIsNotReported: an answer a live turn is parked on belongs to that turn
// (the gate reads it and continues), never to the restart lane.
func TestAnsweredLiveCardIsNotReported(t *testing.T) {
	st := &durableStore{}
	h := NewHub(st, nil)
	h.SetDeadline(0)
	reported := false
	h.OnCardAnswered(func(core.QuestionPrompt, core.QuestionAnswer) { reported = true })

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		if _, err := h.Ask(context.Background(), core.QuestionPrompt{SessionID: "s2", CallID: "c9", Title: "q"}); err != nil {
			t.Errorf("ask: %v", err)
		}
	}()
	waitForJoin(t, h, "c9")
	if _, err := h.Answer("s2", "", core.QuestionAnswer{Text: "yes"}); err != nil {
		t.Fatalf("answer: %v", err)
	}
	wg.Wait()
	if reported {
		t.Error("a live answer fired the restart lane")
	}
}

// TestFreshAskMintsItsOwnCard: a call with no durable card asks normally - the join never
// swallows a first question.
func TestFreshAskMintsItsOwnCard(t *testing.T) {
	st := &durableStore{}
	h := NewHub(st, nil)
	h.SetDeadline(0)
	go func() {
		_, _ = h.Ask(context.Background(), core.QuestionPrompt{SessionID: "s3", CallID: "cNew", Title: "new"})
	}()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(h.Pending("s3")) == 1 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the fresh ask never registered a card")
}

// TestCallLessLegacyCardIsNotRehydrated: a card written before cards carried the call link
// cannot be answered into any work, so the hub does not show it as a pending question.
func TestCallLessLegacyCardIsNotRehydrated(t *testing.T) {
	dq := durableCard(time.Now().Add(-time.Hour))
	dq.Prompt.CallID = ""
	st := &durableStore{cards: []agent.DurableQuestion{dq}}
	h := NewHub(st, nil)

	if p := h.Pending("s1"); len(p) != 0 {
		t.Fatalf("a call-less legacy card came back as pending: %+v", p)
	}
}

// TestDurableCardKeepsItsKind: the tag the asking capsule wrote survives the rehydration, so a
// decision re-read after a restart still knows whose question it answered.
func TestDurableCardKeepsItsKind(t *testing.T) {
	dq := durableCard(time.Now().Add(-time.Hour))
	dq.Prompt.Kind = core.QuestionKindApproval
	st := &durableStore{cards: []agent.DurableQuestion{dq}}
	h := NewHub(st, nil)

	p := h.Pending("s1")
	if len(p) != 1 || p[0].Kind != core.QuestionKindApproval {
		t.Fatalf("rehydrated cards = %+v, want the approval kind", p)
	}
}

// waitForJoin waits until the card is parked on, so the answer cannot win the race.
func waitForJoin(t *testing.T, h *Hub, callID string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		h.mu.Lock()
		parked := false
		for _, c := range h.cards {
			if c.prompt.CallID == callID && c.waiting {
				parked = true
			}
		}
		h.mu.Unlock()
		if parked {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("no Ask ever parked on call %s", callID)
}
