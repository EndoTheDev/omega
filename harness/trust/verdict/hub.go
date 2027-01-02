// Package verdict implements verdict cards v1. Whichever surface answers first wins -
// the second answerer is rejected with a reason, never double-applied.
package verdict

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// DefaultTimeout is the per-card default deadline: twenty minutes. It is the floor a
// hub built with no config runs on; the host pushes the configured timer at mount.
const DefaultTimeout = 20 * time.Minute

// cardHub is the consumer-side face the tool provider holds (part 3 seam constitution).
// Timeout reports the configured auto-verdict timer (zero = none): the tool's own
// description states the hold a card really gets, so the model reads the live timer's
// truth at the moment it decides to ask, never a prompt line that could promise an
// expiry the hub will not fire.
type cardHub interface {
	Ask(ctx context.Context, card core.QuestionPrompt) (core.QuestionAnswer, error)
	Timeout() time.Duration
}

// answerSink is the consumer-side face of the CLI loop's busy-time answering surface.
type answerSink interface {
	Answer(sessionID, cardID string, v core.QuestionAnswer) (core.QuestionAnswer, error)
	Pending(sessionID string) []core.QuestionPrompt
}

// The run-origin values the issuer gate compares.
const (
	originScheduled = "cron"
	originSubagent  = "delegate"
	// The three origins a consumer names when it asks the engine for a child. Each is a
	// run with no person, and the verdict tool is refused in each, as in a cron fire.
	originKanban        = "kanban"
	originSubagentChild = "subagent"
	originAgent         = "agent"
)

type Hub struct {
	store    agent.StoreProvider
	logger   agent.LoggerProvider
	deadline time.Duration

	mu        sync.Mutex
	cards     []*cardState
	listeners []func(core.QuestionPrompt)
	// answered are the listeners told when a card settles with NO live Ask waiter - the
	// asking run died with the process. The host runs the work the answer releases.
	answered []func(core.QuestionPrompt, core.QuestionAnswer)
	// hydrateOnce marks the one-time read of the store's durable cards (the restart lane).
	hydrateOnce sync.Once
}

// cardState is one card's identity plus its answer race: exactly one resolution.
type cardState struct {
	prompt       core.QuestionPrompt
	answer       chan core.QuestionAnswer
	settled      bool // answered, skipped, or expired
	expired      bool
	skipped      bool
	option       string
	optionIx     int
	optionIxs    []int
	optionLabels []string
	text         string
	// resolved holds a durable card's recorded answer once it settles. A re-ask (the resume
	// run executing the same call) reads it instead of waiting and instead of asking again.
	resolved *core.QuestionAnswer
	// waiting marks a live Ask parked on this card. An answer with no waiter settled a
	// question whose asking run is gone.
	waiting bool
	// durable marks a card rehydrated from the store: it carries no timer, so a question
	// that survived a restart never expires.
	durable bool
}

func NewHub(store agent.StoreProvider, logger agent.LoggerProvider) *Hub {
	return &Hub{store: store, logger: logger, deadline: DefaultTimeout}
}

// SetDeadline applies the configured auto-verdict timer. Zero (or negative) means NO
// TIMER: an issued card never expires and waits for a human - a first-class value, not a
// fallback to DefaultTimeout. Cards already pending keep the deadline they were issued
// with; the next Ask reads the new one.
func (h *Hub) SetDeadline(d time.Duration) {
	h.mu.Lock()
	h.deadline = d
	h.mu.Unlock()
}

// Timeout reports the configured timer (zero = none) for the prompt guidance, which must
// not promise an expiry the hub will never fire.
func (h *Hub) Timeout() time.Duration {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.deadline
}

// deadlineFor resolves one card's deadline: an explicit per-card override wins, else the
// configured timer. Zero means the card carries no timer at all.
func (h *Hub) deadlineFor(cardTimeoutS int) time.Duration {
	if cardTimeoutS > 0 {
		return time.Duration(cardTimeoutS) * time.Second
	}
	return h.Timeout()
}

// OnCardRegistered registers an issuance notification. Issuance only: Answer and expiry
// do not notify - the tool result on the answer path already hints the shell. Listeners
// are called on the Ask goroutine outside the hub lock, in registration order; a slow
// listener delays that Ask's pause, so keep them cheap (the shell's publish is one
// marshalled fan-out).
func (h *Hub) OnCardRegistered(fn func(core.QuestionPrompt)) {
	if fn == nil {
		return
	}
	h.mu.Lock()
	h.listeners = append(h.listeners, fn)
	h.mu.Unlock()
}

func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, c := range h.cards {
		if !c.settled && !c.durable {
			c.settled = true
			close(c.answer) // waiter sees zero Verdict + closed
		}
	}
}

// OnCardAnswered registers the surface that runs the work an answer releases when no live
// Ask is waiting on the card - the asking run died with the process, and a restart must not
// turn the human's decision into a lost one. Listeners run on the answering goroutine,
// outside the hub's lock, in registration order; keep them cheap (the host launches a run).
func (h *Hub) OnCardAnswered(fn func(core.QuestionPrompt, core.QuestionAnswer)) {
	if fn == nil {
		return
	}
	h.mu.Lock()
	h.answered = append(h.answered, fn)
	h.mu.Unlock()
}

// hydrate reads the store's durable cards once. A card the transcript holds with no answer
// becomes a pending card of this process: answerable again, with no timer, keeping its
// original issued time. A card the transcript holds WITH an answer (the process died before
// the answer's result landed) becomes a settled card, so the re-ask reads the decision the
// human already made instead of asking again.
func (h *Hub) hydrate() {
	h.hydrateOnce.Do(func() {
		store := h.store
		if store == nil {
			return
		}
		qs, ok := store.(agent.QuestionStore)
		if !ok {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cards, err := qs.DurableQuestions(ctx)
		if err != nil {
			if h.logger != nil {
				h.logger.Errorf("verdict: read the durable cards: %v", err)
			}
			return
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, dq := range cards {
			// A card with no call behind it cannot be answered into any work: an old row
			// (written before cards carried the link) would sit pending forever and an
			// answer to it would run nothing.
			if dq.SessionID == "" || dq.Prompt.ID == "" || dq.Prompt.CallID == "" || h.byIDLocked(dq.Prompt.ID) != nil {
				continue
			}
			state := &cardState{
				prompt:  dq.Prompt,
				answer:  make(chan core.QuestionAnswer, 1),
				durable: true,
			}
			if dq.Answer != nil {
				v := *dq.Answer
				v.CardID = dq.Prompt.ID
				state.settled = true
				state.skipped = v.Skipped
				state.expired = v.Expired
				state.resolved = &v
			}
			h.cards = append(h.cards, state)
		}
		if len(cards) > 0 && h.logger != nil {
			h.logger.Printf("verdict: %d durable card(s) rehydrated from the transcript", len(cards))
		}
	})
}

// join answers a re-ask through the card the human already saw: the resume run executes the
// same tool call, so the hub must not mint a second question for it. A settled card answers
// from its record (the decision stands - nothing is re-checked); a pending one blocks for the
// answer, exactly like the live turn did.
func (h *Hub) join(ctx context.Context, callID, sessionID string) (core.QuestionAnswer, bool, error) {
	h.mu.Lock()
	for _, c := range h.cards {
		if c.prompt.CallID != callID || c.prompt.SessionID != sessionID {
			continue
		}
		if c.settled {
			v := core.QuestionAnswer{CardID: c.prompt.ID}
			if c.resolved != nil {
				v = *c.resolved
			}
			h.mu.Unlock()
			return v, true, nil
		}
		c.waiting = true
		answer := c.answer
		h.mu.Unlock()
		select {
		case v, ok := <-answer:
			if !ok {
				return core.QuestionAnswer{}, true, fmt.Errorf("verdict cancelled: the hub closed mid-question")
			}
			return v, true, nil
		case <-ctx.Done():
			h.mu.Lock()
			if !c.settled {
				c.waiting = false
			}
			h.mu.Unlock()
			return core.QuestionAnswer{}, true, ctx.Err()
		}
	}
	h.mu.Unlock()
	return core.QuestionAnswer{}, false, nil
}

func (h *Hub) Ask(ctx context.Context, card core.QuestionPrompt) (core.QuestionAnswer, error) {
	h.hydrate()
	// The restart lane: a call that already asked the human rejoins its card.
	if card.CallID != "" && card.SessionID != "" {
		if v, joined, err := h.join(ctx, card.CallID, card.SessionID); joined {
			return v, err
		}
	}
	if card.ID == "" {
		id, err := agent.NewSessionID()
		if err != nil {
			return core.QuestionAnswer{}, fmt.Errorf("mint card id: %w", err)
		}
		card.ID = id
	}
	if card.IssuedAt.IsZero() {
		card.IssuedAt = time.Now()
	}
	timeout := h.deadlineFor(card.TimeoutS)
	if timeout > 0 {
		card.ExpiresAt = time.Now().Add(timeout)
	}

	state := &cardState{prompt: card, answer: make(chan core.QuestionAnswer, 1), waiting: true}

	// Persist the card BEFORE the pause. The session is card.SessionID (persistAs never
	// scans); best effort, the question itself never fails on a persistence problem.
	row := core.NewQuestionCard(card.ID, card.CallID, card.Title, card.Body, card.Options, card.Multi, card.AllowText, card.TimeoutS)
	row.Kind = card.Kind
	row.Intent = card.Intent
	row.Command = card.Command
	row.Facts = card.Facts
	h.persistAs(card.SessionID, row)

	h.mu.Lock()
	h.cards = append(h.cards, state)
	listeners := slices.Clone(h.listeners)
	h.mu.Unlock()

	// Issuance notification, OUTSIDE the lock. Fired before the pause below - Ask cannot
	// answer itself, so a listener that reads Pending finds this card.
	for _, fn := range listeners {
		fn(card)
	}

	// No timer (0 = wait for a human) means no expiry goroutine at all.
	if timeout > 0 {
		timer := time.AfterFunc(timeout, func() { h.expire(card.ID) })
		defer timer.Stop()
	}

	select {
	case v, ok := <-state.answer:
		if !ok {
			return core.QuestionAnswer{}, fmt.Errorf("verdict cancelled: the hub closed mid-question")
		}
		return v, nil
	case <-ctx.Done():
		h.mu.Lock()
		state.settled = true
		state.waiting = false
		h.mu.Unlock()
		return core.QuestionAnswer{}, ctx.Err()
	}
}

// expire fires the card's safe answer (deny / no-pick). A card that was answered first
// is untouched (the timer lost the race).
func (h *Hub) expire(cardID string) {
	h.mu.Lock()
	c := h.byIDLocked(cardID)
	if c == nil || c.settled {
		h.mu.Unlock()
		return
	}
	c.settled = true
	c.expired = true
	expiredAnswer := core.QuestionAnswer{CardID: cardID, Expired: true}
	c.resolved = &expiredAnswer
	record := core.NewVerdictRecord(cardID, nil, nil, "", false, true)
	h.mu.Unlock()

	// The record persists before Ask wakes: same contract as Answer.
	h.persist(record)
	c.answer <- core.QuestionAnswer{CardID: cardID, Expired: true}

	if h.logger != nil {
		h.logger.Printf("verdict card %s expired with no answer", cardID)
	}
}

// Answer implements core.VerdictsProvider. cardID empty means the session's OLDEST
// pending card (one run per session, so the common case is exactly one; ambiguous cases
// name the count in the error and leave the choice to the caller).
func (h *Hub) Answer(sessionID, cardID string, v core.QuestionAnswer) (core.QuestionAnswer, error) {
	h.hydrate()
	h.mu.Lock()
	var c *cardState
	if cardID == "" {
		// oldest pending card for the session (one run per session, so
		// the common case is exactly one; ambiguous cases name the
		// count in the error and leave the choice to the caller)
		if sessionID == "" {
			h.mu.Unlock()
			return core.QuestionAnswer{}, fmt.Errorf("answer is ambiguous: no session and no card given")
		}
		for _, cand := range h.cards {
			if !cand.settled && cand.prompt.SessionID == sessionID {
				c = cand
				break
			}
		}
		if c == nil {
			h.mu.Unlock()
			return core.QuestionAnswer{}, fmt.Errorf("no pending verdict card in session %s", sessionID)
		}
		cardID = c.prompt.ID
	} else {
		c = h.byIDLocked(cardID)
		if c == nil {
			h.mu.Unlock()
			return core.QuestionAnswer{}, fmt.Errorf("no pending verdict card %s", cardID)
		}
		// session boundary: a known card from another session cannot be answered through.
		if sessionID != "" && c.prompt.SessionID != sessionID {
			h.mu.Unlock()
			return core.QuestionAnswer{}, fmt.Errorf("verdict card %s belongs to a different session", cardID)
		}
	}
	if c.settled {
		h.mu.Unlock()
		if c.expired {
			return core.QuestionAnswer{}, fmt.Errorf("verdict card %s already expired", cardID)
		}
		if c.skipped {
			return core.QuestionAnswer{}, fmt.Errorf("verdict card %s already skipped", cardID)
		}
		return core.QuestionAnswer{}, fmt.Errorf("verdict card %s already answered", cardID)
	}

	// Validations per card shape: a pick must land on real option(s); free text only when
	// the card allows it; a skip is always allowed and is recorded, never silent.
	switch {
	case v.Skipped:
	case len(v.OptionIndexes) > 0:
		if !c.prompt.Multi {
			h.mu.Unlock()
			return core.QuestionAnswer{}, fmt.Errorf("card %s takes a single pick (1..%d), not a multi-select answer", cardID, len(c.prompt.Options))
		}
		labels := make([]string, 0, len(v.OptionIndexes))
		for _, ix := range v.OptionIndexes {
			if ix < 1 || ix > len(c.prompt.Options) {
				h.mu.Unlock()
				return core.QuestionAnswer{}, fmt.Errorf("option %d is out of range: the card has %d options", ix, len(c.prompt.Options))
			}
			labels = append(labels, c.prompt.Options[ix-1].Label)
		}
		v.Options = labels
		v.OptionIndex = v.OptionIndexes[0]
		v.Option = labels[0]
	case v.OptionIndex > 0:
		if v.OptionIndex > len(c.prompt.Options) {
			h.mu.Unlock()
			return core.QuestionAnswer{}, fmt.Errorf("option %d is out of range: the card has %d options", v.OptionIndex, len(c.prompt.Options))
		}
		if c.prompt.Multi {
			h.mu.Unlock()
			return core.QuestionAnswer{}, fmt.Errorf("card %s is multi-select: answer with option_indexes (1..%d)", cardID, len(c.prompt.Options))
		}
		v.Option = c.prompt.Options[v.OptionIndex-1].Label
	case v.Text != "":
		if len(c.prompt.Options) > 0 && !c.prompt.AllowText {
			h.mu.Unlock()
			return core.QuestionAnswer{}, fmt.Errorf("card %s takes an option, not free text", cardID)
		}
	default:
		if len(c.prompt.Options) > 0 {
			h.mu.Unlock()
			return core.QuestionAnswer{}, fmt.Errorf("card %s needs an option pick (1..%d) or a skip", cardID, len(c.prompt.Options))
		}
		h.mu.Unlock()
		return core.QuestionAnswer{}, fmt.Errorf("card %s needs free text or a skip", cardID)
	}

	c.settled = true
	c.skipped = v.Skipped
	c.option = v.Option
	c.optionIx = v.OptionIndex
	c.optionIxs = v.OptionIndexes
	c.optionLabels = v.Options
	c.text = v.Text
	v.CardID = cardID
	// a single pick rides OptionIndex/Option; a multi pick rides OptionIndexes/Options.
	ixs, labels := v.OptionIndexes, v.Options
	if ixs == nil && v.OptionIndex > 0 {
		ixs = []int{v.OptionIndex}
	}
	if labels == nil && v.Option != "" {
		labels = []string{v.Option}
	}
	record := core.NewVerdictRecord(cardID, ixs, labels, v.Text, v.Skipped, false)
	resolved := v
	c.resolved = &resolved
	waiting := c.waiting
	prompt := c.prompt
	h.mu.Unlock()

	// The record persists before Ask wakes (the seam contract): the first answer returns -
	// and the blocked turn resumes - only after its audit row exists, so the transcript
	// can never read [verdict, verdict_card].
	h.persist(record)
	c.answer <- v
	if !waiting {
		// No live Ask held this card: the asking run died with the process. The answer still
		// has to run the command the human was shown, so the host is told to resume the call.
		h.fireAnswered(prompt, resolved)
	}
	return v, nil
}

// fireAnswered tells the registered surfaces that a card settled with no live waiter.
func (h *Hub) fireAnswered(prompt core.QuestionPrompt, v core.QuestionAnswer) {
	h.mu.Lock()
	fns := append([]func(core.QuestionPrompt, core.QuestionAnswer){}, h.answered...)
	h.mu.Unlock()
	for _, fn := range fns {
		fn(prompt, v)
	}
}

// Pending implements core.VerdictsProvider: unanswered, unexpired cards, the nearest
// deadline first. A card with no timer (a zero ExpiresAt) never expires and sorts last.
func (h *Hub) Pending(sessionID string) []core.QuestionPrompt {
	h.hydrate()
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	out := make([]core.QuestionPrompt, 0, len(h.cards))
	for _, c := range h.cards {
		if c.settled {
			continue
		}
		if sessionID != "" && c.prompt.SessionID != sessionID {
			continue
		}
		if !c.prompt.ExpiresAt.IsZero() && now.After(c.prompt.ExpiresAt) {
			continue
		}
		out = append(out, c.prompt)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ExpiresAt.IsZero() != out[j].ExpiresAt.IsZero() {
			return out[j].ExpiresAt.IsZero()
		}
		return out[i].ExpiresAt.Before(out[j].ExpiresAt)
	})
	return out
}

// Resolved reports the settled card and the answer a human gave for one call, if any (the
// restart lane's read: the gate runs a decided call on that decision instead of re-checking
// it, and a tool that is not the gate reads it for its own re-ask).
func (h *Hub) Resolved(sessionID, callID string) (core.QuestionPrompt, core.QuestionAnswer, bool) {
	if callID == "" {
		return core.QuestionPrompt{}, core.QuestionAnswer{}, false
	}
	h.hydrate()
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, c := range h.cards {
		if c.prompt.CallID != callID || c.prompt.SessionID != sessionID {
			continue
		}
		if c.settled && c.resolved != nil {
			return c.prompt, *c.resolved, true
		}
	}
	return core.QuestionPrompt{}, core.QuestionAnswer{}, false
}

// byIDLocked finds one card by id. Callers hold h.mu.
func (h *Hub) byIDLocked(cardID string) *cardState {
	for _, c := range h.cards {
		if c.prompt.ID == cardID {
			return c
		}
	}
	return nil
}

// persist appends one record to the session transcript when the hub has a store.
// Best effort: a persistence failure logs and moves on - the question itself must not
// fail because the audit row could not be written.
func (h *Hub) persist(msg core.Message) {
	if h.store == nil {
		return
	}
	cardID := cardOf(msg)
	if cardID == "" {
		return
	}
	h.mu.Lock()
	session := ""
	for _, c := range h.cards {
		if c.prompt.ID == cardID {
			session = c.prompt.SessionID
			break
		}
	}
	h.mu.Unlock()
	h.persistAs(session, msg)
}

func (h *Hub) persistAs(session string, msg core.Message) {
	cardID := cardOf(msg)
	if h.store == nil || session == "" || cardID == "" {
		return
	}
	// Ephemeral sessions (the `eph-` namespace minted by the HTTP channel) live in. A card
	// issued there must keep its records out of the store: an `eph-` row on disk is a
	// durable transcript under an id no store read serves - it would never be read back
	// and never be deleted (the ephemeral nothing-on-disk law).
	if strings.HasPrefix(session, "eph-") {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := h.store.AppendMessage(ctx, session, msg); err != nil && h.logger != nil {
		h.logger.Errorf("verdict %s: persist %s record: %v", cardID, core.MessageRole(msg), err)
	}
}

func cardOf(msg core.Message) string {
	switch m := msg.(type) {
	case core.QuestionCard:
		return m.CardID
	case core.QuestionRecord:
		return m.CardID
	}
	return ""
}

// resultMap is the wire shape the verdict TOOL RESULT carries back to the model.
func resultMap(v core.QuestionAnswer) string {
	out := map[string]any{
		"card_id": v.CardID,
		"verdict": v.Kind(),
	}
	if len(v.OptionIndexes) > 0 {
		out["option_indexes"] = v.OptionIndexes
		out["options"] = v.Options
	}
	if v.OptionIndex > 0 {
		out["option_index"] = v.OptionIndex
		out["option"] = v.Option
	}
	if v.Text != "" {
		out["text"] = v.Text
	}
	if v.Skipped {
		out["skipped"] = true
	}
	if v.Expired {
		out["expired"] = true
	}
	b, err := json.Marshal(out)
	if err != nil {
		return fmt.Sprintf("verdict: %s", v.Kind())
	}
	return string(b)
}
