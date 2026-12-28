package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// commandDispatchTimeout caps one extension-command dispatch.
const commandDispatchTimeout = time.Minute

// The command palette's server surface. The old shell ran slash commands locally -
// "slash commands run locally and never hit the agent"; the webui palette dispatches
// them through the SAME registration seams: ctx.Commands + the chain-on-miss
// ctx.CommandHandler (rewired at boot and on every live toggle), and the skills list
// for /<skill-name>.

// commandListing is one GET /commands row.
type commandListing struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Args        []string `json:"args,omitempty"`
}

// commandDispatchRequest is one POST /commands/dispatch body. It is optional: a caller
// that binds no session (the terminal loop) keeps resolving from args.
type commandDispatchRequest struct {
	Name      string `json:"name"`
	Args      string `json:"args,omitempty"`
	SessionID string `json:"session_id,omitempty"`
}

// commandDispatchResponse announces WHAT ran.
type commandDispatchResponse struct {
	Kind    string           `json:"kind"` // "command" | "skill"
	Text    string           `json:"text,omitempty"`
	Name    string           `json:"name,omitempty"`
	Content string           `json:"content,omitempty"`
	Actions []core.CmdAction `json:"actions,omitempty"`
	// Compact is the compact's own outcome, when the command was /compact: the client
	// renders the state and the numbers it was told, never a guess.
	Compact *compactReport `json:"compact,omitempty"`
}

// compactReport is one compact's answer on the wire: the state, the numbers, and - on the
// done state - the summary the block shows when it is opened and the folded file behind it.
type compactReport struct {
	State   string `json:"state"`
	Before  int    `json:"before,omitempty"`
	After   int    `json:"after,omitempty"`
	Folded  int    `json:"folded,omitempty"`
	Summary string `json:"summary,omitempty"`
	File    string `json:"file,omitempty"`
}

// compactAction is the /compact intent, declared once in core so both hosts read the same
// name. The capsule declares it (it owns the summarizer, no store); the host holding the
// session runs it through agent.CompactSessionAt.
const compactAction = core.CmdRunCompact

// compactRunTimeout bounds one /compact end to end. It is deliberately not the command
// route's one-minute dispatch cap: a compact summarizes a whole context through the same
// model, and a long conversation legitimately outruns a minute. The work runs on a
// context detached from the request, so a client that gives up does not kill the compact.
const compactRunTimeout = 10 * time.Minute

// compactGate serializes compacts per session and tells the send path when to park. One
// compact at a time, never in parallel with the answering run (rule 4).
type compactGate struct {
	mu     sync.Mutex
	active map[string]bool
	done   map[string]chan struct{}
}

// enter waits for the session's compacts ahead of it to finish, then marks this one running.
// The admission is a loop, not a single wait: several compacts can queue behind one, and the
// first to finish closes only ITS channel - a waiter that returned on a stale channel would
// otherwise run beside the compact that took the mark. admitted=false means the context died
// while waiting and the caller must not run.
func (g *compactGate) enter(ctx context.Context, sessionID string) (release func(), admitted bool) {
	g.mu.Lock()
	if g.active == nil {
		g.active = map[string]bool{}
		g.done = map[string]chan struct{}{}
	}
	for g.active[sessionID] {
		wait := g.done[sessionID]
		g.mu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
			return func() {}, false
		}
		g.mu.Lock()
	}
	ch := make(chan struct{})
	g.active[sessionID] = true
	g.done[sessionID] = ch
	g.mu.Unlock()
	return func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		if current, ok := g.done[sessionID]; ok && current == ch {
			close(ch)
			delete(g.done, sessionID)
			delete(g.active, sessionID)
		}
	}, true
}

// busy reports whether a compact holds the session right now (a send parks).
func (g *compactGate) busy(sessionID string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.active[sessionID]
}

// runCompact compacts the session a dispatch names and answers with what the compact
// actually did. One decision words both lines (agent.CompactSay): the log line and the
// chat line the caller renders cannot disagree.
func (s *Server) runCompact(ctx context.Context, sessionID string) (agent.CompactWords, error) {
	// A compact waits for the answering run, then for the compacts ahead of it: the
	// shortened history must be the one the next turn reads, never one racing an answer
	// already in flight or a second summary of the same span.
	s.waitForIdleRun(ctx, sessionID)
	release, admitted := s.compacts.enter(ctx, sessionID)
	if !admitted {
		words := agent.CompactFailedWords(ctx.Err())
		s.logCompact(words)
		return words, nil
	}
	defer func() {
		release()
		// A message typed while the compact ran goes out now, against the shortened chat.
		s.drainQueue(sessionID)
	}()
	// The "before" count is measured HERE, when the compact really starts: the same number
	// the done line quotes, so a compact queued behind a long answer never logs a stale one.
	base := s.compactBefore(ctx, sessionID)
	s.logCompact(agent.CompactStartWords(base))
	out, err := agent.CompactSessionAt(ctx, s.Store(), &s.eph, s.manualCompactor(), sessionID, base)
	if err != nil {
		if errors.Is(err, errNoCompactFace) {
			return agent.CompactWords{}, err
		}
		// The chat is unchanged and the human is told so; a compact that failed the
		// model's own request is not a 500 the surface renders as "command failed".
		words := agent.CompactFailedWords(err)
		s.logCompact(words)
		return words, nil
	}
	words := agent.CompactSay(out)
	s.logCompact(words)
	if out.Compacted {
		s.repaintChatPanel(sessionID)
	}
	return words, nil
}

// repaintChatPanel re-declares the chat panel from the store after a compact appended its
// compress step. The canvas answers its CACHED state, and the open panes render from that
// panel: without this push the step a reload shows would wait for one.
func (s *Server) repaintChatPanel(sessionID string) {
	if s.chat == nil || sessionID == "" {
		return
	}
	s.chat.Push(s.chat.buildPanel(sessionID, false))
}

// logCompact writes one compact line to omega.log.
func (s *Server) logCompact(words agent.CompactWords) {
	if l := s.Logger(); l != nil {
		l.Printf("%s", words.Log)
	}
}

// compactNotice is the automatic arm's sink: the log line plus a chat frame, from the same
// words the human's /compact uses. Words with no chat text (the growth gate's refusal) go
// to the log alone.
func (s *Server) compactNotice(run *activeRun) agent.CompactNoticeFunc {
	return func(words agent.CompactWords) {
		s.logCompact(words)
		if run == nil || words.Text == "" {
			return
		}
		data, err := json.Marshal(map[string]any{
			"type":    "compact_notice",
			"state":   words.State,
			"text":    words.Text,
			"summary": words.Summary,
			"file":    words.File,
		})
		if err != nil {
			return
		}
		s.emitRunFrame(run, runFrame{event: "compact_notice", data: data})
	}
}

// waitForIdleRun holds a compact until the session's live run finishes.
func (s *Server) waitForIdleRun(ctx context.Context, sessionID string) {
	if sessionID == "" || !s.runs.active(sessionID) {
		return
	}
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for s.runs.active(sessionID) {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// compactBefore is the context's token count at the moment a compact starts: the newest
// provider-reported run on the path when one exists, else the text estimate. agent's
// ContextTokens is the one measure, so this equals the context counter's number.
func (s *Server) compactBefore(ctx context.Context, sessionID string) int {
	var wire []core.Message
	if isEphemeralID(sessionID) {
		wire = s.eph.history(sessionID)
	} else if store := s.Store(); store != nil && sessionID != "" {
		if plan, err := agent.PlanContext(ctx, store, sessionID); err == nil {
			wire = plan.Wire
		}
	}
	return agent.ContextTokens(wire)
}

// drainQueue starts the turn that delivers rows parked while a compact ran. A compact that
// took the gate while the releasing compact's defer ran owns the drain: its own release
// drains the row, so a parked send never starts its run beside a compact.
func (s *Server) drainQueue(sessionID string) {
	if s.compacts.busy(sessionID) {
		return
	}
	batch := s.steers.take(sessionID)
	if len(batch) == 0 {
		return
	}
	if !s.launchQueued(sessionID, batch) {
		// A launch that could not prepare hands the rows back; nothing is eaten.
		s.steers.returnInflight(sessionID)
	}
}

func (s *Server) handleCommands(w http.ResponseWriter, r *http.Request) {
	if !getOnly(w, r) {
		return
	}
	s.seams.mu.RLock()
	cmds := s.seams.commands
	s.seams.mu.RUnlock()
	out := make([]commandListing, 0, len(cmds))
	for _, c := range cmds {
		out = append(out, commandListing{Name: c.Name, Description: c.Description, Args: c.Args})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCommandDispatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req commandDispatchRequest
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil || json.Unmarshal(body, &req) != nil || req.Name == "" {
		http.Error(w, "invalid request: name is required", http.StatusBadRequest)
		return
	}
	if !strings.HasPrefix(req.Name, "/") {
		http.Error(w, "invalid request: name must be a slash command", http.StatusBadRequest)
		return
	}

	s.seams.mu.RLock()
	cmds := s.seams.commands
	handler := s.seams.commandHandler
	s.seams.mu.RUnlock()

	for _, c := range cmds {
		if c.Name != req.Name {
			continue
		}
		if handler == nil {
			http.Error(w, "no command handler mounted", http.StatusNotImplemented)
			return
		}
		// the dispatch runs under a hard timeout: a module command
		// handler that never returned previously pinned the HTTP request forever - now the
		// wire answers 500 and the client walks away the invoking surface's session rides the
		// context: a session-scoped command resolves it with core.CommandSession instead of
		// demanding the id in args
		ctx, cancel := context.WithTimeout(core.WithCommandSession(r.Context(), req.SessionID), commandDispatchTimeout)
		defer cancel()
		result, dErr := handler(ctx, req.Name, req.Args)
		if dErr != nil {
			// A miss is "nobody owns this name" - the same answer the not-registered path gives.
			if errors.Is(dErr, core.ErrCommandMiss) {
				http.Error(w, "unknown command: "+req.Name, http.StatusNotFound)
				return
			}
			http.Error(w, "command failed: "+dErr.Error(), http.StatusInternalServerError)
			return
		}
		text := result.Text
		var report *compactReport
		// The host interprets the directive: a capsule owns the summarizer and no store,
		// so /compact declares the compact and this surface - which owns session shape - runs
		// it. The action is consumed here; nothing downstream has an executor for it.
		actions := make([]core.CmdAction, 0, len(result.Actions))
		runCompaction := false
		for _, a := range result.Actions {
			if a.Type == compactAction {
				runCompaction = true
				continue
			}
			actions = append(actions, a)
		}
		if runCompaction {
			// A compact summarizes the whole context through the model, so it gets its own
			// clock and survives the client walking away: the dispatch cap is one minute,
			// the compact's work is not.
			cctx, ccancel := context.WithTimeout(context.WithoutCancel(ctx), compactRunTimeout)
			words, fErr := s.runCompact(cctx, req.SessionID)
			ccancel()
			if fErr != nil {
				// A store with no boundary surface is a missing capability, the same 501 the
				// sibling handlers answer; every other compact failure is a 500.
				status := http.StatusInternalServerError
				if errors.Is(fErr, errNoCompactFace) {
					status = http.StatusNotImplemented
				}
				http.Error(w, "command failed: "+fErr.Error(), status)
				return
			}
			text = words.Text
			report = &compactReport{
				State:   words.State,
				Before:  words.Before,
				After:   words.After,
				Folded:  words.Folded,
				Summary: words.Summary,
				File:    words.File,
			}
		}
		writeJSON(w, http.StatusOK, commandDispatchResponse{Kind: "command", Text: text, Actions: actions, Compact: report})
		return
	}

	if strings.TrimPrefix(req.Name, "/") != "" {
		name := strings.TrimPrefix(req.Name, "/")
		if sk := s.skills(); sk != nil {
			_, contents, listErr := sk.SkillsEntries()
			if listErr != nil {
				http.Error(w, "list skills: "+listErr.Error(), http.StatusInternalServerError)
				return
			}
			if content, ok := contents[name]; ok {
				writeJSON(w, http.StatusOK, commandDispatchResponse{Kind: "skill", Name: name, Content: content})
				return
			}
		}
	}
	http.Error(w, "unknown command: "+req.Name, http.StatusNotFound)
}
