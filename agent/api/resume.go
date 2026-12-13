package api

// resume.go: the runs a restart cut short.
//
// A run leaves three durable traces behind: the pending_calls ledger (a call that had already
// turned into a background dispatch), the transcript's question cards (a card that waits for
// the human) and the wire itself (the last assistant message's calls that no result answered).
// This sweep reads them at boot and picks the run back up from the SAVED WIRE: the calls the
// wire left unanswered execute as the resume run's first turn, and the calls that already ran
// are not in the batch, so nothing runs twice.
//
// What the traces say about a call decides what happens to it:
//   - a call with an UNANSWERED card ran no further than the gate (the gate asks before the
//     tool runs), so it stays a question and nothing executes until the human answers;
//   - a call the human already ANSWERED and no result answered back may have run - the record
//     persists before the gate wakes and the command starts at once - so it lands the
//     interrupted result that carries the decision, and is never run again;
//   - a call with no card at all may have run too (an inline call the process died inside), so
//     it lands the interrupted result as well.
//
// A question stays answerable across the restart through the hub's own rehydration, and its
// answer runs the call the human was shown (resumeAnswered) because no live Ask waiter
// survived the process.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// resumeNoteText is the one line the operator reads in the chat when a restart picks a run
// back up. One note per restart, never a note per call.
const resumeNoteText = "[the run resumed after a restart]"

// interruptedText is the result a call whose answer was lost gets. The wording is the boot
// recovery sweep's long-standing contract - the agent is told the truth and decides.
const interruptedText = "[interrupted: the tool result was lost to a restart - the call never reported; inspect its effects and retry if needed]"

// answerNotStartedText tells the human in the chat that an answer could not be applied
// because the session holds another run. The call stays pending, so a later boot still owns
// the decision.
const answerNotStartedText = "[the answer could not start the interrupted run: the chat is busy with another run - the call stays pending]"

// recoverInterruptedRuns is the boot sweep. It replaces the pre-change recoverPendingCalls:
// the ledger is still the first trace it reads, but a call that waits on a human is no
// longer closed with an interrupted result - it keeps waiting, and the answer runs it.
func (s *Server) recoverInterruptedRuns() {
	l := s.yieldLedger
	lgr := s.Logger()
	batches := map[string][]agent.PendingCall{}
	var order []string
	add := func(pc agent.PendingCall) {
		if _, seen := batches[pc.SessionID]; !seen {
			order = append(order, pc.SessionID)
		}
		batches[pc.SessionID] = append(batches[pc.SessionID], pc)
	}
	for _, pc := range l.All() {
		if isEphemeralID(pc.SessionID) {
			// Restart-loss contract: the eph lane is memory-backed, so a fresh boot holds none.
			// Residue from a lane that did carry a row settles and drops - its home died with
			// the restart, so a launch against it would re-queue forever.
			if lgr != nil {
				lgr.Printf("boot recovery: pending call %s (%s) belongs to the ephemeral namespace - settled, dropped (restart ate its home)", pc.ToolName, pc.CallID)
			}
			if err := l.Settle(pc.SessionID, pc.CallID); err != nil && lgr != nil {
				lgr.Errorf("boot settle %s (%s): %v", pc.ToolName, pc.CallID, err)
			}
			continue
		}
		add(pc)
	}

	questions := s.durableQuestions()
	for key := range questions {
		sessionID, _ := splitQuestionKey(key)
		if _, seen := batches[sessionID]; !seen {
			order = append(order, sessionID)
			batches[sessionID] = nil
		}
	}

	// The wire's own trace: a session whose last assistant message asks for calls no result
	// answered. A call the process died inside an inline tool leaves neither a ledger row nor
	// a card, so the transcript is the only place that names it.
	for _, sessionID := range s.unfinishedRuns() {
		if isEphemeralID(sessionID) {
			continue
		}
		if _, seen := batches[sessionID]; !seen {
			order = append(order, sessionID)
			batches[sessionID] = nil
		}
	}

	for _, sessionID := range order {
		plans := s.resumePlans(sessionID, batches[sessionID], questions)
		if len(plans) == 0 {
			continue
		}
		// The note rides the run: it is queued for delivery at the first turn boundary, so it
		// lands where the run continues rather than between a tool call and its result.
		s.steers.push(sessionID, queuedWake, []core.Message{core.NewUser(resumeNoteText)})
		if _, err := s.launchResume(sessionID, plans); err != nil && lgr != nil {
			lgr.Errorf("boot recovery: resume %s: %v", sessionID, err)
		}
	}
}

// resumePlans turns one session's durable traces into the resume batch, settling every ledger
// row it consumes, in the wire's own call order. An unanswered question contributes no plan;
// a call the human decided lands the decision as an interrupted result, never a re-run.
func (s *Server) resumePlans(sessionID string, pending []agent.PendingCall, questions map[string]agent.DurableQuestion) []agent.ResumeCall {
	lgr := s.Logger()
	tailCalls := s.unansweredTail(sessionID)
	tail := make(map[string]core.ToolCall, len(tailCalls))
	for _, c := range tailCalls {
		tail[c.ID] = c
	}
	plans := map[string]agent.ResumeCall{}
	seen := map[string]bool{}
	var planned []string
	plan := func(call core.ToolCall, result *core.ToolResult) {
		if _, dup := plans[call.ID]; dup {
			return
		}
		plans[call.ID] = agent.ResumeCall{ToolCall: call, Result: result}
		planned = append(planned, call.ID)
	}

	for _, pc := range pending {
		call := core.ToolCall{ID: pc.CallID, Name: pc.ToolName}
		if pc.Arguments != "" {
			if args, err := decodeArguments(pc.Arguments); err == nil {
				call.Arguments = args
			}
		}
		seen[pc.CallID] = true
		q, asked := questions[questionKey(sessionID, pc.CallID)]
		if asked && q.Answer == nil {
			continue // a question that waits: the human has not answered yet
		}
		if err := s.yieldLedger.Settle(sessionID, pc.CallID); err != nil && lgr != nil {
			lgr.Errorf("boot settle %s (%s): %v", pc.ToolName, pc.CallID, err)
		}
		if asked {
			// Decided in a process that died before the result landed. The record persists
			// before the gate wakes, so the call may have run: the decision stands, and the
			// agent is told its result was lost instead of the work running a second time.
			if lgr != nil {
				lgr.Printf("boot recovery: answered call %s (%s, session %s) lands the interrupted result", pc.ToolName, pc.CallID, sessionID)
			}
			plan(call, decidedInterruptedResult(call, *q.Answer))
			continue
		}
		if lgr != nil {
			lgr.Printf("boot recovery: pending call %s (%s, session %s) lands the interrupted result", pc.ToolName, pc.CallID, sessionID)
		}
		plan(call, interruptedResult(call))
	}

	// The questions whose call never reached the ledger: an inline call blocked in the gate
	// when the process died. The wire is the only record of the call itself.
	for key, q := range questions {
		session, callID := splitQuestionKey(key)
		if session != sessionID || callID == "" || seen[callID] {
			continue
		}
		seen[callID] = true
		call, onWire := tail[callID]
		if !onWire {
			continue
		}
		if q.Answer == nil {
			// Keep the call pending so the wire keeps its placeholder and the answering path
			// finds it, then wait for the human.
			args := ""
			if b, err := encodeArguments(call.Arguments); err == nil {
				args = b
			}
			if err := s.yieldLedger.Register(agent.PendingCall{
				SessionID:    sessionID,
				CallID:       call.ID,
				ToolName:     call.Name,
				Arguments:    args,
				DispatchedAt: core.NowISO(),
			}); err != nil && lgr != nil {
				lgr.Errorf("boot recovery: keep %s (%s) pending: %v", call.Name, call.ID, err)
			}
			continue
		}
		if lgr != nil {
			lgr.Printf("boot recovery: answered call %s (%s, session %s) lands the interrupted result", call.Name, call.ID, sessionID)
		}
		plan(call, decidedInterruptedResult(call, *q.Answer))
	}

	// Every other call of the wire's tail: the process died inside it. No ledger row and no
	// card named it, so it may have run - it lands the interrupted result and never a re-run.
	for _, call := range tailCalls {
		if seen[call.ID] {
			continue
		}
		seen[call.ID] = true
		if lgr != nil {
			lgr.Printf("boot recovery: %s (%s, session %s) was cut off by the restart - lands the interrupted result", call.Name, call.ID, sessionID)
		}
		plan(call, interruptedResult(call))
	}

	// The wire's order first (a provider wants the results in the order its calls came), then
	// any call the wire's tail no longer carries.
	out := make([]agent.ResumeCall, 0, len(planned))
	for _, call := range tailCalls {
		if p, ok := plans[call.ID]; ok {
			out = append(out, p)
			delete(plans, call.ID)
		}
	}
	for _, callID := range planned {
		if p, ok := plans[callID]; ok {
			out = append(out, p)
			delete(plans, callID)
		}
	}
	return out
}

// resumeAnswered runs the work an answer releases when the asking run is gone (the hub's
// OnCardAnswered). The card is settled, so the call's gate joins it and the tool runs exactly
// what the human was shown - nothing is re-checked.
func (s *Server) resumeAnswered(card core.QuestionPrompt, _ core.QuestionAnswer) {
	if card.SessionID == "" || card.CallID == "" || isEphemeralID(card.SessionID) {
		return
	}
	lgr := s.Logger()
	var call core.ToolCall
	found := false
	for _, pc := range s.yieldLedger.Pending(card.SessionID) {
		if pc.CallID != card.CallID {
			continue
		}
		call = core.ToolCall{ID: pc.CallID, Name: pc.ToolName}
		if args, err := decodeArguments(pc.Arguments); err == nil {
			call.Arguments = args
		}
		found = true
		break
	}
	if !found {
		// The call was not left pending (no boot trace registered it): nothing to resume, and a
		// run invented here would re-run a call nobody tracked.
		if lgr != nil {
			lgr.Printf("verdict answer for %s (%s): no pending call to resume", card.Title, card.CallID)
		}
		return
	}
	if s.runs.active(card.SessionID) {
		// A run the human started after the restart holds the session: this answer cannot
		// start its own, so the chat says so and the call stays pending for a later boot.
		s.steers.push(card.SessionID, queuedWake, []core.Message{core.NewUser(answerNotStartedText)})
		if lgr != nil {
			lgr.Printf("resume after the answer to %s: the session holds a live run - the call stays pending", call.ID)
		}
		return
	}
	s.steers.push(card.SessionID, queuedWake, []core.Message{core.NewUser(resumeNoteText)})
	if _, err := s.launchResume(card.SessionID, []agent.ResumeCall{{ToolCall: call}}); err != nil {
		// The decision did not start: say it in the chat and keep the ledger row, so the next
		// boot still owns the call instead of the answer vanishing into a log line.
		s.steers.push(card.SessionID, queuedWake, []core.Message{core.NewUser(answerNotStartedText)})
		if lgr != nil {
			lgr.Errorf("resume after the answer to %s: %v", call.ID, err)
		}
		return
	}
	if err := s.yieldLedger.Settle(card.SessionID, card.CallID); err != nil && lgr != nil {
		lgr.Errorf("answer settle %s (%s): %v", call.Name, call.ID, err)
	}
}

// launchResume starts a run from the saved wire whose first turn executes plans.
func (s *Server) launchResume(sessionID string, plans []agent.ResumeCall) (bool, error) {
	ctx := context.WithoutCancel(s.bootCtx)
	req := chatRequest{SessionID: sessionID, wake: true, resumeCalls: plans}
	cr, err := s.prepareRun(ctx, &req, nil)
	if err != nil {
		return false, err
	}
	s.launchRun(ctx, cr.run, cr.prov, cr.messages, cr.tools, req)
	return true, nil
}

// durableQuestions reads the store's question cards, keyed by (session, call). A store that
// cannot answer the read reports no cards: the pre-change behaviour, never a failed boot.
func (s *Server) durableQuestions() map[string]agent.DurableQuestion {
	out := map[string]agent.DurableQuestion{}
	store := s.Store()
	if store == nil {
		return out
	}
	qs, ok := store.(agent.QuestionStore)
	if !ok {
		return out
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cards, err := qs.DurableQuestions(ctx)
	if err != nil {
		if lgr := s.Logger(); lgr != nil {
			lgr.Errorf("boot recovery: read the durable questions: %v", err)
		}
		return out
	}
	for _, dq := range cards {
		if dq.Prompt.CallID == "" {
			continue
		}
		out[questionKey(dq.SessionID, dq.Prompt.CallID)] = dq
	}
	return out
}

// unfinishedRuns reads the sessions whose wire ends in unanswered calls. A store that cannot
// answer the read reports none: the pre-change behaviour, never a failed boot.
func (s *Server) unfinishedRuns() []string {
	store := s.Store()
	if store == nil {
		return nil
	}
	us, ok := store.(agent.UnfinishedRunStore)
	if !ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ids, err := us.UnfinishedRuns(ctx)
	if err != nil {
		if lgr := s.Logger(); lgr != nil {
			lgr.Errorf("boot recovery: read the unfinished runs: %v", err)
		}
		return nil
	}
	return ids
}

// unansweredTail returns the session's active-wire calls that no result answered, in the
// order the assistant message asked for them.
func (s *Server) unansweredTail(sessionID string) []core.ToolCall {
	var out []core.ToolCall
	store := s.Store()
	if store == nil || sessionID == "" {
		return out
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	msgs, err := store.GetActiveMessages(ctx, sessionID)
	if err != nil {
		return out
	}
	answered := map[string]bool{}
	for _, msg := range msgs {
		switch m := msg.(type) {
		case core.ToolResult:
			answered[m.ToolCallID] = true
		case core.YieldResult:
			answered[m.ToolCallID] = true
		}
	}
	// The LAST assistant message owns the wire's open calls; an earlier unanswered call the
	// loop already moved past is not this run's business.
	for i := len(msgs) - 1; i >= 0; i-- {
		if a, ok := msgs[i].(core.Assistant); ok && len(a.ToolCalls) > 0 {
			for _, call := range a.ToolCalls {
				if call.ID != "" && !answered[call.ID] {
					out = append(out, call)
				}
			}
			break
		}
	}
	return out
}

// interruptedResult is the result a call whose work was lost gets: a tool row saying so, so
// the model inspects the effects instead of assuming the call never happened.
func interruptedResult(call core.ToolCall) *core.ToolResult {
	res := core.NewToolResult(interruptedText, call.ID, true)
	return &res
}

// decidedInterruptedResult is the result of a call the human decided whose execution a restart
// cut off. The decision stands and the command is NOT run again: the record persists before the
// gate wakes, so the work may already have run once. The agent is told which decision it was and
// that the outcome is unknown.
func decidedInterruptedResult(call core.ToolCall, answer core.QuestionAnswer) *core.ToolResult {
	decision := "the human answered"
	switch {
	case answer.Expired:
		decision = "the card expired, so nothing was approved"
	case answer.Skipped:
		decision = "the human skipped the card"
	case strings.TrimSpace(answer.Text) != "":
		decision = "the human answered: " + truncate(strings.TrimSpace(answer.Text), 200)
	case answer.Option != "":
		decision = "the human chose " + answer.Option
	case answer.OptionIndex > 0:
		decision = "the human picked option " + fmt.Sprint(answer.OptionIndex)
	}
	text := "[interrupted: " + decision + " for " + call.Name + ", and the restart lost its result - the work may have run once; inspect its effects and do not repeat it blindly]"
	res := core.NewToolResult(text, call.ID, true)
	return &res
}

func questionKey(sessionID, callID string) string { return sessionID + "\x00" + callID }

func splitQuestionKey(key string) (sessionID, callID string) {
	for i := 0; i < len(key); i++ {
		if key[i] == 0 {
			return key[:i], key[i+1:]
		}
	}
	return key, ""
}

func decodeArguments(raw string) (map[string]any, error) {
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	return out, nil
}

func encodeArguments(args map[string]any) (string, error) {
	b, err := json.Marshal(args)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
