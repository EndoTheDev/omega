package store

// resume.go: the durable question read a restart needs. A question capsule keeps its cards
// in process memory, so the transcript is the only place a restart can find them. This file
// turns the verdict_card / verdict rows back into the cards whose call has no result yet -
// the unanswered ones, and the ones answered in a process that died before the answer's
// result landed.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

var _ agent.QuestionStore = (*Store)(nil)

// DurableQuestions lists every card the home's transcripts hold whose tool call no result
// answered (agent.QuestionStore). A store that is its home's main handle reports the agent
// homes' cards too: a question asked in an agent chat is the same human's question.
func (s *Store) DurableQuestions(ctx context.Context) ([]agent.DurableQuestion, error) {
	var out []agent.DurableQuestion
	for _, st := range s.homeStores() {
		qs, err := st.durableQuestions(ctx)
		if err != nil {
			return out, err
		}
		out = append(out, qs...)
	}
	return out, nil
}

// homeStores returns this store plus every agent home that already holds data (the same
// discovery route uses; a home with no store yet has no sessions to answer for).
func (s *Store) homeStores() []*Store {
	out := []*Store{s}
	if !s.isRouter() {
		return out
	}
	entries, err := os.ReadDir(filepath.Join(s.home, "agents"))
	if err != nil {
		return out
	}
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
			continue
		}
		if agent.ValidAgentName(name) != nil {
			continue
		}
		if st := s.homeStore(name); st != nil && st != s {
			out = append(out, st)
		}
	}
	return out
}

// durableQuestions is one store's read. Cards and answers are rare rows (one per human
// question), so both load whole and match in memory; the result check is the only per-card
// query, and a card with a result needs no rejoin at all.
func (s *Store) durableQuestions(ctx context.Context) ([]agent.DurableQuestion, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT session_id, role, payload FROM messages
		 WHERE role IN ('verdict_card','verdict') ORDER BY session_id, id`)
	if err != nil {
		return nil, err
	}
	type sessionCards struct {
		cards   []core.QuestionCard
		answers map[string]core.QuestionRecord
	}
	bySession := map[string]*sessionCards{}
	var order []string
	for rows.Next() {
		var sessionID, role string
		var payload []byte
		if err := rows.Scan(&sessionID, &role, &payload); err != nil {
			continue
		}
		sc := bySession[sessionID]
		if sc == nil {
			sc = &sessionCards{answers: map[string]core.QuestionRecord{}}
			bySession[sessionID] = sc
			order = append(order, sessionID)
		}
		msg, err := core.DecodeMessage(role, payload)
		if err != nil {
			continue
		}
		switch m := msg.(type) {
		case core.QuestionCard:
			sc.cards = append(sc.cards, m)
		case core.QuestionRecord:
			sc.answers[m.CardID] = m
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	var out []agent.DurableQuestion
	for _, sessionID := range order {
		sc := bySession[sessionID]
		for _, card := range sc.cards {
			if card.CardID == "" {
				continue
			}
			rec, answered := sc.answers[card.CardID]
			if answered && card.CallID != "" && s.callAnswered(ctx, sessionID, card.CallID) {
				// The answer's tool result landed: the transcript holds the whole exchange,
				// so a restart has nothing to rejoin.
				continue
			}
			dq := agent.DurableQuestion{
				SessionID: sessionID,
				Prompt: core.QuestionPrompt{
					ID:        card.CardID,
					SessionID: sessionID,
					Title:     card.Title,
					Body:      card.Body,
					Options:   card.Options,
					Multi:     card.Multi,
					AllowText: card.AllowText,
					// No timer: a question that survived a restart never expires. The
					// configured timer stays the rule for a question asked in a live session.
					TimeoutS: 0,
					CallID:   card.CallID,
					IssuedAt: parseCardTime(card.Timestamp),
				},
			}
			if answered {
				answer := core.QuestionAnswer{
					CardID:        rec.CardID,
					OptionIndex:   rec.OptionIndex,
					Option:        rec.Option,
					OptionIndexes: rec.OptionIndexes,
					Options:       rec.Options,
					Text:          rec.Text,
					Skipped:       rec.Skipped,
					Expired:       rec.Expired,
				}
				dq.Answer = &answer
			}
			out = append(out, dq)
		}
	}
	return out, nil
}

// callAnswered reports whether the session's transcript holds a result row for callID.
func (s *Store) callAnswered(ctx context.Context, sessionID, callID string) bool {
	var one int
	err := s.db.QueryRowContext(ctx,
		`SELECT 1 FROM messages WHERE session_id = ? AND role IN ('tool','yield_result')
		 AND payload LIKE ? LIMIT 1`,
		sessionID, "%\"tool_call_id\":\""+callID+"\"%").Scan(&one)
	return err == nil
}

// parseCardTime reads a card row's timestamp. An unparsable one leaves the zero time, which
// the answering surfaces render as "no time" rather than a fabricated one.
func parseCardTime(ts string) time.Time {
	if ts == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, ts); err == nil {
			return t
		}
	}
	return time.Time{}
}
