package api

// resume.go: the runs a restart cut short.
//
// A run leaves three durable traces behind: the pending_calls ledger (a call that had already
// turned into a background dispatch), the transcript's question cards (a card that waits for
// the human) and the wire itself (the last assistant message's calls that no result answered).
// The boot sweep reads them but changes nothing: no chat row, no ledger row and no run. The
// chat asks GET /sessions/{id}/resume whether it holds a cut run, and its Continue click
// (POST /sessions/{id}/resume) starts the run from the SAVED WIRE: the calls the wire left
// unanswered execute as the resume run's first turn, and the calls that already ran are not
// in the batch, so nothing runs twice.
//
// What the traces say about a call decides what happens to it at Continue:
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
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// resumeNoteText is the one line the operator reads in the chat when a restart picks a run
// back up. One note per restart, never a note per call.
const resumeNoteText = "[the run resumed after a restart]"

// liveRunsFileName is the clean-stop marker in the omega home: the ids of the sessions
// that held a live run when omega stopped. The next start reads it and removes it - one
// stop, one start. A start without the file (a crash, a power cut, a kill) resumes nothing.
const liveRunsFileName = "live-runs.json"

// resumeOnStartEnv turns the boot resume off for one start (0, false, off or no). The
// deploy script's copy-boot step sets it so a boot against a copy of the live data changes
// no chat file.
const resumeOnStartEnv = "OMEGA_RESUME_ON_START"

// liveRunsMarker is the clean-stop file's shape.
type liveRunsMarker struct {
	Sessions []string `json:"sessions"`
}

// interruptedText is the result a call whose answer was lost gets. The wording is the boot
// recovery sweep's long-standing contract - the agent is told the truth and decides.
const interruptedText = "[interrupted: the tool result was lost to a restart - the call never reported; inspect its effects and retry if needed]"

// answerNotStartedText tells the human in the chat that an answer could not be applied
// because the session holds another run. The call stays pending, so a later boot still owns
// the decision.
const answerNotStartedText = "[the answer could not start the interrupted run: the chat is busy with another run - the call stays pending]"

// liveRunsFilePath resolves <home>/live-runs.json from OMEGA_HOME, which the binary
// exports before any command runs. A process with no OMEGA_HOME (an embedding, a unit
// test) writes and reads no marker.
func liveRunsFilePath() string {
	home := os.Getenv("OMEGA_HOME")
	if home == "" {
		return ""
	}
	return filepath.Join(home, liveRunsFileName)
}

// resumeOnStart reports whether this start resumes the sessions the clean stop named.
func resumeOnStart() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(resumeOnStartEnv))) {
	case "0", "false", "off", "no":
		return false
	}
	return true
}

// CleanStop is the clean stop's hook, called before the runs end: it writes the marker
// naming the sessions that hold a live run now, replacing the file an earlier stop wrote.
// It does not cancel the runs - the process ending is what ends them. A cancelled run lands
// a result for the call it was inside, and the next start would find nothing to resume.
func (s *Server) CleanStop() {
	lgr := s.Logger()
	ids := s.runs.sessionIDs()
	path := liveRunsFilePath()
	if path == "" {
		return
	}
	data, err := json.Marshal(liveRunsMarker{Sessions: ids})
	if err != nil {
		if lgr != nil {
			lgr.Errorf("clean stop: encode %s: %v", liveRunsFileName, err)
		}
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		if lgr != nil {
			lgr.Errorf("clean stop: write %s: %v", path, err)
		}
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		if lgr != nil {
			lgr.Errorf("clean stop: replace %s: %v", path, err)
		}
		return
	}
	if lgr != nil && len(ids) > 0 {
		lgr.Printf("clean stop: marked %d live session(s) for the next start: %s", len(ids), joinSessions(ids))
	}
}

// takeLiveRuns reads the clean-stop marker and removes it: the file is used once, so a
// later start finds none. The rename is the claim - two binds starting together race for
// one file and only one wins. It reports whether the marker existed.
func (s *Server) takeLiveRuns() ([]string, bool) {
	lgr := s.Logger()
	path := liveRunsFilePath()
	if path == "" {
		return nil, false
	}
	claimed := path + ".take"
	if err := os.Rename(path, claimed); err != nil {
		if !os.IsNotExist(err) && lgr != nil {
			lgr.Errorf("boot recovery: claim %s: %v", path, err)
		}
		return nil, false
	}
	defer os.Remove(claimed)
	data, err := os.ReadFile(claimed)
	if err != nil {
		if lgr != nil {
			lgr.Errorf("boot recovery: read %s: %v", claimed, err)
		}
		return nil, true
	}
	var m liveRunsMarker
	if err := json.Unmarshal(data, &m); err != nil {
		if lgr != nil {
			lgr.Errorf("boot recovery: decode %s: %v", path, err)
		}
		return nil, true
	}
	return m.Sessions, true
}

// BootResume is the start's one recovery step: read the clean-stop marker and remove it,
// resume the named sessions that hold a cut run by themselves through the Continue path,
// and log one line naming every session that goes on by itself and every session that
// waits. Every other cut run waits for the operator's Continue click; an ephemeral session
// never resumes, and a session with no cut run gets nothing.
func (s *Server) BootResume() {
	lgr := s.Logger()
	live, hadMarker := s.takeLiveRuns()
	allCut := s.cutRunSessions()

	if !resumeOnStart() {
		if lgr != nil && (hadMarker || len(allCut) > 0) {
			lgr.Printf("boot recovery: %s is set - resumed by themselves: none (the clean stop named %s); waiting for Continue: %s",
				resumeOnStartEnv, joinSessions(live), joinSessions(allCut))
		}
		return
	}

	cut := make(map[string]bool, len(allCut))
	for _, id := range allCut {
		cut[id] = true
	}
	var resumed []string
	seen := map[string]bool{}
	for _, id := range live {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if isEphemeralID(id) || !cut[id] || s.runs.active(id) {
			continue
		}
		if err := s.startResume(id); err != nil {
			if lgr != nil {
				lgr.Errorf("boot recovery: resume %s: %v", id, err)
			}
			continue
		}
		resumed = append(resumed, id)
		delete(cut, id)
	}
	if lgr == nil || (len(resumed) == 0 && len(cut) == 0 && !hadMarker) {
		return
	}
	var waiting []string
	for _, id := range allCut {
		if cut[id] {
			waiting = append(waiting, id)
		}
	}
	lgr.Printf("boot recovery: resumed after the clean stop: %s; waiting for Continue: %s",
		joinSessions(resumed), joinSessions(waiting))
}

// joinSessions renders a session list for the log: comma-separated, "none" when empty.
func joinSessions(ids []string) string {
	if len(ids) == 0 {
		return "none"
	}
	return strings.Join(ids, ", ")
}

// cutRunSessions lists the saved sessions that hold a cut run, in discovery order: the
// pending-calls ledger first, then the durable question cards, then the wire's open tails.
// Ephemeral ids are not saved sessions and never appear. Read-only.
func (s *Server) cutRunSessions() []string {
	pending := map[string][]agent.PendingCall{}
	var order []string
	add := func(sessionID string) {
		if sessionID == "" || isEphemeralID(sessionID) {
			return
		}
		if _, seen := pending[sessionID]; !seen {
			order = append(order, sessionID)
			pending[sessionID] = nil
		}
	}
	for _, pc := range s.yieldLedger.All() {
		if isEphemeralID(pc.SessionID) {
			continue
		}
		if _, seen := pending[pc.SessionID]; !seen {
			order = append(order, pc.SessionID)
		}
		pending[pc.SessionID] = append(pending[pc.SessionID], pc)
	}

	questions := s.durableQuestions()
	for key := range questions {
		sessionID, _ := splitQuestionKey(key)
		add(sessionID)
	}
	for _, sessionID := range s.unfinishedRuns() {
		add(sessionID)
	}

	var out []string
	for _, sessionID := range order {
		if len(s.planResume(sessionID, pending[sessionID], questions).calls) > 0 {
			out = append(out, sessionID)
		}
	}
	return out
}

// cutRun reports whether one saved session holds a run a restart cut off: the read-only
// question behind the chat's Continue line. It reads the same traces the boot sweep reads
// (the ledger, the wire's unanswered tail and the question cards) and writes nothing. A
// question that waits for an answer alone is not a cut run.
func (s *Server) cutRun(sessionID string) bool {
	if sessionID == "" || isEphemeralID(sessionID) {
		return false
	}
	plan := s.planResume(sessionID, s.yieldLedger.Pending(sessionID), s.durableQuestions())
	return len(plan.calls) > 0
}

// resumePlan is one session's resume answer, computed read-only: the calls the run lands and
// the ledger writes the Continue click applies once the run has started.
type resumePlan struct {
	calls    []agent.ResumeCall
	settle   []agent.PendingCall
	register []agent.PendingCall
}

// planResume turns one session's durable traces into the resume batch, in the wire's own
// call order, without touching the ledger. An unanswered question contributes no plan; a call
// the human decided lands the decision as an interrupted result, never a re-run.
func (s *Server) planResume(sessionID string, pending []agent.PendingCall, questions map[string]agent.DurableQuestion) resumePlan {
	tailCalls := s.unansweredTail(sessionID)
	tail := make(map[string]core.ToolCall, len(tailCalls))
	for _, c := range tailCalls {
		tail[c.ID] = c
	}
	plans := map[string]agent.ResumeCall{}
	seen := map[string]bool{}
	var planned []string
	var out resumePlan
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
		out.settle = append(out.settle, pc)
		if asked {
			// Decided in a process that died before the result landed. The record persists
			// before the gate wakes, so the call may have run: the decision stands, and the
			// agent is told its result was lost instead of the work running a second time.
			plan(call, decidedInterruptedResult(call, *q.Answer))
			continue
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
			out.register = append(out.register, agent.PendingCall{
				SessionID:    sessionID,
				CallID:       call.ID,
				ToolName:     call.Name,
				Arguments:    args,
				DispatchedAt: core.NowISO(),
			})
			continue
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
		plan(call, interruptedResult(call))
	}

	// The wire's order first (a provider wants the results in the order its calls came), then
	// any call the wire's tail no longer carries.
	out.calls = make([]agent.ResumeCall, 0, len(planned))
	for _, call := range tailCalls {
		if p, ok := plans[call.ID]; ok {
			out.calls = append(out.calls, p)
			delete(plans, call.ID)
		}
	}
	for _, callID := range planned {
		if p, ok := plans[callID]; ok {
			out.calls = append(out.calls, p)
			delete(plans, callID)
		}
	}
	return out
}

// applyResumePlan applies a Continue's ledger writes once the run slot is taken, before
// the run starts: the consumed rows leave and an inline waiting question's call stays
// pending for the answering path.
func (s *Server) applyResumePlan(sessionID string, plan resumePlan) {
	lgr := s.Logger()
	for _, pc := range plan.settle {
		if err := s.yieldLedger.Settle(sessionID, pc.CallID); err != nil && lgr != nil {
			lgr.Errorf("resume settle %s (%s): %v", pc.ToolName, pc.CallID, err)
		}
	}
	for _, pc := range plan.register {
		if err := s.yieldLedger.Register(pc); err != nil && lgr != nil {
			lgr.Errorf("resume keep %s (%s) pending: %v", pc.ToolName, pc.CallID, err)
		}
	}
}

// handleSessionResume serves the restart lane's one read and one action:
//
//	GET  /sessions/{id}/resume -> {"cut_run": bool}: the read-only question behind the chat's
//	                              Continue line; it reads the ledger, the wire tail and the
//	                              question cards and writes nothing.
//	POST /sessions/{id}/resume -> Continue: starts the run the restart cut off, so the lost
//	                              results land first and the resume note lands at the first
//	                              turn boundary. 409 while a live run holds the chat, or when
//	                              nothing is cut off.
func (s *Server) handleSessionResume(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		http.Error(w, "missing session id", http.StatusBadRequest)
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"cut_run": s.cutRun(id)})
	case http.MethodPost:
		s.continueRun(w, id)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// continueRun starts the cut run on the operator's Continue click: launchResume lands the
// lost results first and the queued note reaches the agent at the run's first turn boundary.
func (s *Server) continueRun(w http.ResponseWriter, id string) {
	if err := s.startResume(id); err != nil {
		var re *runError
		if errors.As(err, &re) {
			http.Error(w, re.msg, re.code)
		} else {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"started": true})
}

// startResume starts one session's cut run through the Continue path: the lost results
// land first, the note lands at the first turn boundary, and the ledger settles once the
// run slot is taken and before the run starts. The Continue click and the boot resume
// share it.
func (s *Server) startResume(id string) error {
	lgr := s.Logger()
	if isEphemeralID(id) {
		return &runError{http.StatusNotFound, "ephemeral sessions hold no interrupted run"}
	}
	// A live run holds the session: nothing starts and nothing is written.
	if s.runs.active(id) {
		return &runError{http.StatusConflict, "session already running"}
	}
	plan := s.planResume(id, s.yieldLedger.Pending(id), s.durableQuestions())
	if len(plan.calls) == 0 {
		return &runError{http.StatusConflict, "no interrupted run to continue"}
	}
	if lgr != nil {
		lgr.Printf("resume: session %s continues %d cut call(s)", id, len(plan.calls))
	}
	// The note rides the run: queued once the run slot is taken and before the run starts,
	// so it lands at the first turn boundary, after the lost results the first turn persists.
	settle := func() {
		s.steers.push(id, queuedWake, []core.Message{core.NewUser(resumeNoteText)})
		s.applyResumePlan(id, plan)
	}
	if _, err := s.launchResume(id, plan.calls, settle); err != nil {
		return err
	}
	return nil
}

// resumeCallFor locates the call a stale answer belongs to: the pending-calls ledger first,
// then the saved wire's unanswered tail, because the boot sweep no longer registers an inline
// waiting question's call.
func (s *Server) resumeCallFor(sessionID, callID string) (core.ToolCall, bool) {
	for _, pc := range s.yieldLedger.Pending(sessionID) {
		if pc.CallID != callID {
			continue
		}
		call := core.ToolCall{ID: pc.CallID, Name: pc.ToolName}
		if args, err := decodeArguments(pc.Arguments); err == nil {
			call.Arguments = args
		}
		return call, true
	}
	for _, call := range s.unansweredTail(sessionID) {
		if call.ID == callID && callID != "" {
			return call, true
		}
	}
	return core.ToolCall{}, false
}

// resumeAnswered runs the work an answer releases when the asking run is gone (the hub's
// OnCardAnswered). The card is settled, so the call's gate joins it and the tool runs exactly
// what the human was shown - nothing is re-checked.
func (s *Server) resumeAnswered(card core.QuestionPrompt, _ core.QuestionAnswer) {
	if card.SessionID == "" || card.CallID == "" || isEphemeralID(card.SessionID) {
		return
	}
	lgr := s.Logger()
	call, found := s.resumeCallFor(card.SessionID, card.CallID)
	if !found {
		// The call was not left pending (no ledger row and no wire tail entry): nothing to
		// resume, and a run invented here would re-run a call nobody tracked.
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
	settle := func() {
		if err := s.yieldLedger.Settle(card.SessionID, card.CallID); err != nil && lgr != nil {
			lgr.Errorf("answer settle %s (%s): %v", call.Name, call.ID, err)
		}
	}
	if _, err := s.launchResume(card.SessionID, []agent.ResumeCall{{ToolCall: call}}, settle); err != nil {
		// The decision did not start: say it in the chat and keep the ledger row, so the next
		// boot still owns the call instead of the answer vanishing into a log line.
		s.steers.push(card.SessionID, queuedWake, []core.Message{core.NewUser(answerNotStartedText)})
		if lgr != nil {
			lgr.Errorf("resume after the answer to %s: %v", call.ID, err)
		}
		return
	}
}

// launchResume starts a run from the saved wire whose first turn executes plans. settle
// (nil = none) runs once the run slot is taken and BEFORE the run starts: the run's first
// result write and a handler write are two SQLite writers on one store file, and concurrent
// they lose with SQLITE_BUSY under WAL (the result line is rolled back and the turn's
// result vanishes). A prepare that fails writes nothing, so the ledger rows stay pending
// for the next boot.
func (s *Server) launchResume(sessionID string, plans []agent.ResumeCall, settle func()) (bool, error) {
	ctx := context.WithoutCancel(s.bootCtx)
	req := chatRequest{SessionID: sessionID, wake: true, resumeCalls: plans}
	cr, err := s.prepareRun(ctx, &req, nil)
	if err != nil {
		return false, err
	}
	if settle != nil {
		settle()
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
