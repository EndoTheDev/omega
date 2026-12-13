package api

// resume.go: the runs a restart cut short.
//
// A run leaves two durable traces behind: the pending_calls ledger (a call that had already
// turned into a background dispatch) and the transcript's question cards (a card that waits
// for the human). This sweep reads them at boot and picks the run back up from the SAVED
// WIRE: the calls the wire left unanswered execute as the resume run's first turn, and the
// calls that already ran are not in the batch, so nothing runs twice.
//
// A call with a question card never ran past the gate - the gate asks before the tool runs -
// so it is safe to execute again, and its tool capsule joins the card the human already saw.
// A question without an answer stays a question: nothing runs until the human answers, and
// the answer arrives through the hub's OnCardAnswered report (resumeAnswered) because no
// live Ask waiter survived the restart.

import (
	"context"
	"encoding/json"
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
// row it consumes. A question with no answer keeps its ledger row (the wire's placeholder and
// the answering path both read it) and contributes no plan.
func (s *Server) resumePlans(sessionID string, pending []agent.PendingCall, questions map[string]agent.DurableQuestion) []agent.ResumeCall {
	lgr := s.Logger()
	var plans []agent.ResumeCall
	seen := map[string]bool{}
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
			// Answered in a process that died before the result landed: run the call the human
			// decided, and the tool capsule answers with the recorded decision.
			plans = append(plans, agent.ResumeCall{ToolCall: call})
			continue
		}
		if lgr != nil {
			lgr.Printf("boot recovery: pending call %s (%s, session %s) lands the interrupted result", pc.ToolName, pc.CallID, sessionID)
		}
		plans = append(plans, agent.ResumeCall{ToolCall: call, Result: interruptedResult(call)})
	}

	// The questions whose call never reached the ledger: an inline call blocked in the gate
	// when the process died. The wire is the only record of the call itself.
	tail := s.unansweredTail(sessionID)
	for key, q := range questions {
		session, callID := splitQuestionKey(key)
		if session != sessionID || callID == "" || seen[callID] {
			continue
		}
		call, ok := tail[callID]
		if !ok {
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
		plans = append(plans, agent.ResumeCall{ToolCall: call})
	}
	return plans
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
	if err := s.yieldLedger.Settle(card.SessionID, card.CallID); err != nil && lgr != nil {
		lgr.Errorf("answer settle %s (%s): %v", call.Name, call.ID, err)
	}
	s.steers.push(card.SessionID, queuedWake, []core.Message{core.NewUser(resumeNoteText)})
	if _, err := s.launchResume(card.SessionID, []agent.ResumeCall{{ToolCall: call}}); err != nil {
		if lgr != nil {
			lgr.Errorf("resume after the answer to %s: %v", call.ID, err)
		}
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

// unansweredTail returns the session's active-wire calls that no result answered, by call id.
func (s *Server) unansweredTail(sessionID string) map[string]core.ToolCall {
	out := map[string]core.ToolCall{}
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
					out[call.ID] = call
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
