package loop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/llm"
)

// defaultMaxTurns caps the conversation loop when no explicit cap is set.
const defaultMaxTurns = 100

const maxOverflowRetries = 1

// Loop is the standard turn-based conversation loop.
type Loop struct{}

// Run executes the conversation loop; the caller closes the events channel.
func (Loop) Run(ctx context.Context, opts agent.LoopOptions) error {
	tools := opts.Tools
	if tools == nil {
		tools = map[string]core.Tool{}
	}

	// Merge tool providers: existing tools win over provider tools, provider tools over
	// extension tools.
	for _, tp := range opts.ToolProviders {
		if tp == nil {
			continue
		}
		extTools := tp.Tools()
		merged := make(map[string]core.Tool, len(tools)+len(extTools))
		for name, t := range tools {
			merged[name] = t
		}
		for name, t := range extTools {
			if _, exists := merged[name]; !exists {
				merged[name] = t
			}
		}
		tools = merged
	}

	// Run-scoped deny (agent.WithDeniedTools) plus the config opt-out, filtered into a FRESH
	// map: a deny must never shrink a map the caller still owns.
	denied := agent.DeniedTools(ctx)
	if len(opts.DisabledTools) > 0 {
		if len(denied) == 0 {
			denied = make(map[string]bool)
		}
		for _, name := range opts.DisabledTools {
			denied[name] = true
		}
	}
	if len(denied) > 0 {
		filtered := make(map[string]core.Tool, len(tools))
		for name, t := range tools {
			if !denied[name] {
				filtered[name] = t
			}
		}
		tools = filtered
	}

	// The gate cut on the FINISHED set: a provider-landed tool declares its gate module on
	// the tool itself, and the provider merge above is the first place that tool exists.
	// GatedTools carries the names a caller pre-cut from its own map; GateOff reads live
	// mount truth for everything the provider merge added. Both feed the refusal map and
	// the prompt fold, so the wire and the registry read say the same thing.
	gated := make(map[string]string, len(opts.GatedTools))
	for name, mod := range opts.GatedTools {
		gated[name] = mod
	}
	if opts.GateOff != nil {
		for name, t := range tools {
			if t.GatedBy != "" && opts.GateOff(t.GatedBy) {
				gated[name] = t.GatedBy
			}
		}
	}
	if len(gated) > 0 {
		cut := make(map[string]core.Tool, len(tools))
		for name, t := range tools {
			if _, off := gated[name]; !off {
				cut[name] = t
			}
		}
		tools = cut
	}

	// The mode cut on the FINISHED set: a one-tool run offers exactly the shell family
	// plus the view tool, whatever the deny fold, the gate or the tool selection left.
	// Names cut here join the prompt fold below, so a tool the model cannot call is
	// never advertised.
	var modeFold []string
	if opts.Mode == agent.ModeOneTool {
		keep := append(append([]string(nil), agent.OneToolTools...), agent.ViewToolName)
		kept := make(map[string]core.Tool, len(keep))
		for _, name := range keep {
			if t, ok := tools[name]; ok {
				kept[name] = t
			}
		}
		seen := make(map[string]bool, len(tools))
		for name := range tools {
			seen[name] = true
			if _, ok := kept[name]; !ok {
				modeFold = append(modeFold, name)
			}
		}
		for _, name := range core.ToolNames(opts.ExtensionInfos) {
			if !seen[name] {
				seen[name] = true
				if _, ok := kept[name]; !ok {
					modeFold = append(modeFold, name)
				}
			}
		}
		sort.Strings(modeFold)
		tools = kept
	}

	// Description overrides ride the FINISHED set: an override can rename a built-in, a
	// capsule tool or a provider-supplied one without any of them re-registering. The
	// helper copies, so the caller's registry stays untouched.
	tools = core.ApplyToolDescriptions(tools, opts.ToolDescriptions)

	if agent.Toolless(ctx) {
		tools = map[string]core.Tool{}
	}

	// The acting-mode cut on the FINISHED set: explain-only keeps only the tools that
	// declare themselves read-only. Every cut name rides the prompt fold, and a call
	// naming one still answers the mode's refusal instead of "unknown tool".
	acting := agent.ActingModeOrDefault(opts.ActingMode)
	// One click per run: the first approved plan latches, so later batches of the same
	// run go straight through the ordinary approval check instead of raising a new card.
	dryRunApproved := false
	var actingFold []string
	var actingCut map[string]bool
	if acting == agent.ActingExplainOnly {
		kept := make(map[string]core.Tool, len(tools))
		actingCut = make(map[string]bool, len(tools))
		for name, t := range tools {
			if t.ReadOnly {
				kept[name] = t
				continue
			}
			actingCut[name] = true
			actingFold = append(actingFold, name)
		}
		sort.Strings(actingFold)
		tools = kept
	}

	// The tools block is computed ONCE per run, off the finished registry, and two laws ride
	// here. toolSchemas SORTS by name, so the serialized tools[] is byte-identical on every
	// call - a map's range order is randomized, and unsorted the block reshuffled each turn.
	// The tool set is fixed for the run (ToolProviders are consulted once, above), so one
	// computation serves every turn; anything that varies with the MESSAGES belongs after it.
	// Why it matters on the wire: prefix caches (ollama cloud, every OpenAI-compatible prompt
	// cache) reuse only a byte-identical prompt PREFIX and re-prefill from the first differing
	// token, so a reshuffled tools[] collapsed the cached prefix to the system prompt alone and
	// re-prefilled the tools block plus the resent history every turn.
	schemas := toolSchemas(tools)

	maxTurns := opts.MaxTurns
	if maxTurns <= 0 {
		maxTurns = defaultMaxTurns
	}

	messages := opts.Messages

	prompt := ""
	var promptParts []core.PromptPart
	if opts.PromptBuilder != nil {
		// The prompt carries the SAME fold the wire carries: a section or guideline that
		// describes a tool the run cannot call is a lie the model acts on. A toolless run
		// is the extreme case of the fold - every known tool off - so its prompt cannot
		// advertise the registry the loop just emptied.
		fold := opts.DisabledTools
		if agent.Toolless(ctx) {
			fold = core.ToolNames(opts.ExtensionInfos)
		} else if len(gated) > 0 || len(modeFold) > 0 || len(actingFold) > 0 {
			// The gate cut and the mode cuts ride the prompt fold too: a tool the run
			// cannot call must not render as offered in the Tools section.
			fold = append([]string{}, fold...)
			for name := range gated {
				fold = append(fold, name)
			}
			fold = append(fold, modeFold...)
			fold = append(fold, actingFold...)
		}
		appendPrompts := opts.PromptAppend
		if line := actingPromptLine(acting); line != "" {
			appendPrompts = append(append([]string(nil), opts.PromptAppend...), line)
		}
		build := core.PromptBuildOptions{
			CWD:            opts.CWD,
			Messages:       messages,
			Extensions:     core.StampDisabledTools(core.StampToolDescriptions(opts.ExtensionInfos, opts.ToolDescriptions), fold),
			ProjectContext: opts.PromptContext,
			Custom:         opts.PromptCustom,
			SoulText:       opts.SoulText,
			Append:         appendPrompts,
			AgentName:      opts.AgentName,
			DisabledTools:  fold,
		}
		// A builder that can name its parts reports them beside the text; the capture
		// splits the system block by that list, never by scanning headings. A builder
		// without the upgrade keeps the whole-prompt block the panel always showed.
		if pb, upgraded := opts.PromptBuilder.(agent.PromptPartBuilder); upgraded {
			if extPrompt, extParts, built := pb.BuildPromptParts(ctx, build); built {
				prompt, promptParts = extPrompt, extParts
			}
		} else if extPrompt, built := opts.PromptBuilder.BuildPrompt(ctx, build); built {
			prompt = extPrompt
		}
	}
	if prompt != "" {
		messages = append([]core.Message{core.NewSystem(prompt)}, messages...)
	}

	start := core.AgentStart{Type: "agent_start", ModelName: ""}
	if opts.Provider != nil {
		start.ModelName = opts.Provider.ModelName()
	}
	opts.Events <- start
	if opts.Logger != nil {
		opts.Logger.Printf("agent loop starting, model=%s, turns=%d", start.ModelName, maxTurns)
	}

	// Publish the ledger on the run ctx: downstream consumers (the compactor's never-compact
	// law) read the same live table.
	if opts.YieldLedger != nil {
		ctx = agent.WithYieldLedger(ctx, opts.YieldLedger)
	}

	turns := 0
	overflowRetries := 0
	// The latest provider call's own reported usage. Each call re-sends the same wire,
	// so a call's report IS the run's context; summing across calls would bill the
	// context once per tool round. Every persisted assistant record carries the latest
	// call's pair, so the run's LAST record carries the closing call's report - the
	// number the context meter shows.
	callPrompt, callCompletion := 0, 0
	var callCached *int

	// The run's home id: yield-class calls dispatch only for a run with a HOME. Store-backed
	// sessions re-enter through the durable table, `eph-` homes through the serving shell's
	// memory lane (restart eats their pending results - the eph contract), agent homes through
	// their own wake machinery. A sessionless run still degrades every yield tool to loop-back:
	// blocking beats a result with nowhere to go.
	sessionID := agent.SessionIDFromContext(ctx)
	yieldReady := opts.YieldLedger != nil && opts.YieldWake != nil && sessionID != ""
	if opts.YieldWake != nil && sessionID != "" {
		ctx = agent.WithYieldWake(ctx, opts.YieldWake)
	}

	// The day's first user message carries the date: the stamp lands on the arriving
	// message before persistence, so the fold keeps it byte-identically and the system
	// prompt carries no clock at all.
	messages, ctx = stampDayInput(ctx, messages, sessionID)

	// Turn-copy persistence: the run's new input persists here first, then each assistant
	// message. A sink without input persists turns only. A failed save ends the run: a dead
	// store must not serve a live run.
	sink := agent.RunTurnSink(ctx)
	for _, msg := range agent.PersistInput(ctx) {
		if err := persistTurnMessage(ctx, sink, opts.Logger, msg, "user input"); err != nil {
			opts.Events <- core.AgentEnd{Type: "agent_end", FinishReason: "error", Error: err.Error()}
			return nil
		}
	}

	// The resume lane (agent/resume.go): calls the saved wire left unanswered. They run as
	// this run's first turn, before the wire is re-sent.
	resumeCalls := append([]agent.ResumeCall(nil), opts.ResumeCalls...)

	for {
		if ctx.Err() != nil {
			end := core.AgentEnd{Type: "agent_end", Turns: turns, FinishReason: "cancelled", Error: ctx.Err().Error()}
			opts.Events <- end
			return nil
		}
		if turns >= maxTurns {
			if opts.Logger != nil {
				opts.Logger.Printf("max turns reached (%d)", maxTurns)
			}
			end := core.AgentEnd{Type: "agent_end", Turns: turns, FinishReason: "max_turns"}
			opts.Events <- end
			return nil
		}

		// A restart left the wire's last assistant message with calls no result answered. They
		// execute here, as the first turn, before any provider call: a call that already ran is
		// not in the batch (its result is history), so nothing runs twice; a question that
		// waited is executed again through the same tool, whose capsule joins the card the
		// human already saw - and if the human has not answered yet, the gate blocks exactly
		// like the live turn did.
		if len(resumeCalls) > 0 {
			batch := resumeCalls
			resumeCalls = nil
			calls := make([]core.ToolCall, len(batch))
			plans := make([]*core.ToolResult, len(batch))
			for i, rc := range batch {
				calls[i] = rc.ToolCall
				plans[i] = rc.Result
			}
			turns++
			opts.Events <- core.TurnStart{Type: "turn_start", Turn: turns}
			if opts.Logger != nil {
				opts.Logger.Printf("resume: landing %d unanswered call(s) from the saved wire", len(calls))
			}
			var landed, outstanding int
			var saveErr error
			messages, landed, outstanding, saveErr = executeCalls(ctx, opts, sink, tools, gated, sessionID, yieldReady, callBatch{calls: calls, pre: plans}, newPhaseMeter(), messages, turns, actingCut, &dryRunApproved)
			if saveErr != nil {
				opts.Events <- core.AgentEnd{Type: "agent_end", Turns: turns, FinishReason: "error", Error: saveErr.Error()}
				return nil
			}
			if landed == 0 && outstanding > 0 {
				// Every call converted to a background dispatch: this run re-enters when the
				// first result settles, exactly like a live turn whose calls all flipped.
				opts.Events <- core.AgentEnd{Type: "agent_end", Turns: turns, FinishReason: "yielded"}
				return nil
			}
			continue
		}

		if opts.CompactionProvider != nil {
			compacted, err := opts.CompactionProvider.Compact(ctx, messages)
			if err != nil {
				end := core.AgentEnd{Type: "agent_end", Turns: turns, FinishReason: "error", Error: err.Error()}
				opts.Events <- end
				return nil
			}
			if len(compacted) < len(messages) {
				if opts.Logger != nil {
					opts.Logger.Printf("compaction triggered")
				}
			}
			messages = compacted
		}

		// Still-pending sibling placeholders: until a yielded call re-enters, the provider
		// context must not show its assistant call unanswered - strict wires reject the pairing.
		// The placeholder is EPHEMERAL (never persisted, re-derived every turn; durable state is
		// the pending-calls table) and idempotent - an answered id never gets a second row.
		if opts.YieldLedger != nil && sessionID != "" {
			messages = appendPendingPlaceholders(messages, opts.YieldLedger.Pending(sessionID))
		}

		// The boundary (one delivery law): everything entering a live turn - a steer the
		// human typed mid-turn, a result that settled mid-turn - lands HERE, after the
		// previous turn's batch, so the agent adjusts in the SAME turn. Placed after the
		// placeholders so a settled result can take its placeholder's slot instead of
		// appending a duplicate answer for one call.
		if opts.Steer != nil {
			next, _, err := deliverSteers(ctx, opts, sink, messages)
			messages = next
			if err != nil {
				opts.Events <- core.AgentEnd{Type: "agent_end", Turns: turns, FinishReason: "error", Error: err.Error()}
				return nil
			}
		}

		turns++
		turnStart := core.TurnStart{Type: "turn_start", Turn: turns}
		opts.Events <- turnStart

		meter := newPhaseMeter()
		var content, thinking strings.Builder
		var toolCalls []core.ToolCall
		finishReason := "stop"
		streamErr := ""
		// The repetition guard watches this call's answer. On a hit, the per-call context
		// is cancelled so the provider goroutine unwinds and closes its channel; the run
		// context stays whole, so the user's stop latch is untouched and a cut never reads
		// as a cancel. The text up to the cut is the answer.
		guard := newRepetitionGuard()
		guardCut := repetitionCut{}
		cut := false
		streamCtx, cancelStream := context.WithCancelCause(ctx)
		defer cancelStream(nil)

		if opts.Provider == nil {
			end := core.AgentEnd{Type: "agent_end", Turns: turns, FinishReason: "error", Error: "no provider configured"}
			opts.Events <- end
			return nil
		}

		wire := AttachmentContext(messages)
		if line := turnPreamble(opts, sessionID); line != "" {
			// Fresh slice: AttachmentContext may hand back the run's own history, and the
			// preamble is wire-only (never persisted).
			fresh := make([]core.Message, len(wire), len(wire)+1)
			copy(fresh, wire)
			wire = append(fresh, core.NewSystem(line))
		}
		// The capture is always on: one record per model call, before the call, so a dump
		// exists even for a call that never returns. The observability capsule stores it;
		// the settings switch only shows or hides the panel that reads it.
		capture := buildCapture(sessionID, turns, opts.Provider.ModelName(), messages, wire, schemas, promptParts)
		opts.Events <- core.ModelRequestEvent{Type: "model_request", Capture: capture}
		callStarted := time.Now()
		for event := range opts.Provider.Stream(streamCtx, wire, schemas) {
			if cut {
				// The provider is unwinding: its remaining chunks are the repeated text.
				// Its end event still lands, because that is where the call's token report rides.
				if e, ok := event.(core.StreamEnd); ok {
					callPrompt, callCompletion = 0, 0
					callCached = nil
					if e.PromptEvalCount != nil {
						callPrompt = *e.PromptEvalCount
					}
					if e.EvalCount != nil {
						callCompletion = *e.EvalCount
					}
					if e.CachedCount != nil {
						cached := *e.CachedCount
						callCached = &cached
					}
				}
				continue
			}
			switch e := event.(type) {
			case core.ResponseChunk:
				meter.response(time.Now())
				content.WriteString(e.Content)
				if c, ok := guard.feed(e.Content); ok {
					guardCut, cut = c, true
					cancelStream(core.ErrRepetitionCut)
					continue
				}
			case core.ThinkingChunk:
				meter.thinking(time.Now())
				thinking.WriteString(e.Content)
			case core.ToolCallEvent:
				meter.toolCall(e.ToolCall.ID, time.Now())
				toolCalls = append(toolCalls, e.ToolCall)
			case core.StreamEnd:
				finishReason = e.FinishReason
				streamErr = e.Error
				// Replace, never accumulate: this call's report is the context. The
				// reset first means a call reporting none leaves the pair empty, so
				// its record goes unstamped and the meter walks back to the call
				// before it - the last report the provider actually made.
				callPrompt, callCompletion = 0, 0
				callCached = nil
				if e.PromptEvalCount != nil {
					callPrompt = *e.PromptEvalCount
				}
				if e.EvalCount != nil {
					callCompletion = *e.EvalCount
				}
				if e.CachedCount != nil {
					cached := *e.CachedCount
					callCached = &cached
				}
			}
			opts.Events <- core.StreamEvent{Event: event}
		}
		if !cut {
			if c, ok := guard.finish(); ok {
				guardCut, cut = c, true
			}
		}
		if cut {
			kept := content.String()[:guardCut.cutAt]
			content.Reset()
			content.WriteString(kept)
		}
		if cut && streamErr == "" {
			// The stream closed on the cut, not on the provider's own end: a provider that
			// returns before its stream_end leaves no error to report.
			opts.Events <- core.RepetitionCutEvent{Type: "repetition_cut", Kept: content.Len()}
			if opts.Logger != nil {
				opts.Logger.Printf("repetition cut: the model repeated itself, the answer was cut at %d bytes", content.Len())
			}
		}

		status := "ok"
		if streamErr != "" {
			status = "error"
		}
		opts.Events <- core.ModelResponseEvent{
			Type:             "model_response",
			CaptureID:        capture.ID,
			Status:           status,
			FinishReason:     finishReason,
			Error:            streamErr,
			DurationMs:       time.Since(callStarted).Milliseconds(),
			PromptTokens:     callPrompt,
			CompletionTokens: callCompletion,
			CachedTokens:     callCached,
			// The answer rides the event so the capture's response half holds it. It is
			// rendered as the next call's history renders it (text plus this call's tool
			// calls), so a call that answered with a call is not a blank step. It never
			// enters the wire: messages are built from `content`, not from this event.
			Answer: renderAssistant(core.Assistant{Content: content.String(), ToolCalls: toolCalls}),
		}

		if streamErr != "" {
			if opts.Logger != nil {
				opts.Logger.Errorf("stream error: %s", streamErr)
			}
			// A context overflow triggers one auto-compaction and retry of the turn, skipped when
			// content was already streamed: the user saw it and a retry would duplicate it. The
			// compact is FORCED: the provider already said the request does not fit, so the
			// growth gate's pacing is not what may refuse it.
			if isOverflowError(streamErr) && opts.CompactionProvider != nil && overflowRetries < maxOverflowRetries && content.Len() == 0 {
				overflowRetries++
				if opts.Logger != nil {
					opts.Logger.Printf("context overflow, retrying (attempt %d/%d)", overflowRetries, maxOverflowRetries)
				}
				compacted, err := opts.CompactionProvider.Compact(agent.WithCompactForced(ctx), messages)
				if err != nil {
					end := core.AgentEnd{Type: "agent_end", Turns: turns, FinishReason: "error", Error: err.Error()}
					opts.Events <- end
					return nil
				}
				messages = compacted
				continue
			}
			errMsg := streamErr
			if isOverflowError(streamErr) && opts.CompactionProvider == nil {
				errMsg = "context full — start a new session (/new)"
				if opts.Logger != nil {
					opts.Logger.Errorf("context full, no compactor loaded")
				}
			}
			end := core.AgentEnd{Type: "agent_end", Turns: turns, FinishReason: "error", Error: errMsg}
			opts.Events <- end
			return nil
		}

		assistant := core.NewAssistant(content.String())
		if thinking.Len() > 0 {
			text := thinking.String()
			assistant.Thinking = &text
		}
		assistant.ToolCalls = toolCalls
		if callPrompt > 0 || callCompletion > 0 {
			assistant.PromptTokens = callPrompt
			assistant.CompletionTokens = callCompletion
		}
		if thinkMs, respMs := meter.spans(); thinkMs > 0 || respMs > 0 {
			assistant.Timing = &core.Timing{ThinkingMs: thinkMs, ResponseMs: respMs}
		}
		saveErr := persistTurnMessage(ctx, sink, opts.Logger, assistant, "assistant")
		messages = append(messages, assistant)
		assistantEvent := core.AssistantMessageEvent{Type: "assistant_message", Message: assistant}
		opts.Events <- assistantEvent
		if saveErr != nil {
			opts.Events <- core.AgentEnd{Type: "agent_end", Turns: turns, FinishReason: "error", Error: saveErr.Error()}
			return nil
		}

		if cut {
			// The run ends on the cut: no call of the cut answer runs, and no steer is
			// taken, since the answer the human reads was not the model's whole turn. The
			// stop latch was not touched, so the end is a cut and never a cancel.
			opts.Events <- core.AgentEnd{Type: "agent_end", Turns: turns, FinishReason: "repetition_cut", Message: assistant}
			return nil
		}

		var landed, outstanding int
		var callsSaveErr error
		messages, landed, outstanding, callsSaveErr = executeCalls(ctx, opts, sink, tools, gated, sessionID, yieldReady, callBatch{calls: toolCalls}, meter, messages, turns, actingCut, &dryRunApproved)
		if callsSaveErr != nil {
			opts.Events <- core.AgentEnd{Type: "agent_end", Turns: turns, FinishReason: "error", Error: callsSaveErr.Error()}
			return nil
		}

		if landed == 0 {
			// The turn produced no calls to re-enter on, so this is the run's natural end -
			// unless the boundary still carries input. A steer typed while the last response
			// streamed (or a result that settled as it finished) takes the same boundary law:
			// the run CONTINUES with it rather than ending and relaunching, so the human's
			// words never wait for a second run slot.
			if opts.Steer != nil {
				next, delivered, err := deliverSteers(ctx, opts, sink, messages)
				if err != nil {
					opts.Events <- core.AgentEnd{Type: "agent_end", Turns: turns, FinishReason: "error", Error: err.Error()}
					return nil
				}
				if delivered > 0 {
					messages = next
					continue
				}
			}
			end := core.AgentEnd{Type: "agent_end", Turns: turns, FinishReason: finishReason, Message: assistant}
			if outstanding > 0 {
				end.FinishReason = "yielded"
			}
			opts.Events <- end
			if opts.Logger != nil {
				if finishReason == "error" || finishReason == "cancelled" {
					opts.Logger.Errorf("agent ended: %s", finishReason)
				} else {
					opts.Logger.Printf("agent ended after %d turns", turns)
				}
			}
			return nil
		}
	}
}

// callBatch is one turn's tool-call batch: the calls to run, and for a resume turn the
// results already decided (index-aligned, nil = run the call).
type callBatch struct {
	calls []core.ToolCall
	pre   []*core.ToolResult
}

// holdActingCalls decides which of a turn's tool calls the acting mode holds back
// before the ordinary dispatch, and returns the pre-filled results (index-aligned with
// the calls, nil = run the call). Explain only refuses every call whose tool would
// change something: the tool is off the wire, and a call naming it lands the refusal
// instead of running. Dry run raises one plan card for the run's planned calls and
// holds every one until the operator's click; a refused plan lands its refusal on each
// planned call, a started plan latches for the rest of the run. Held calls ride the
// lane-1 pre path, so nothing executes and the run still answers.
func holdActingCalls(ctx context.Context, opts agent.LoopOptions, toolCalls []core.ToolCall, pre []*core.ToolResult, acting string, actingCut map[string]bool, approved *bool) []*core.ToolResult {
	if acting == agent.ActingExplainOnly {
		if pre == nil {
			pre = make([]*core.ToolResult, len(toolCalls))
		}
		for i, call := range toolCalls {
			if pre[i] != nil || !actingCut[call.Name] {
				continue
			}
			refusal := core.NewToolResult(explainOnlyRefusal(call.Name), call.ID, true)
			pre[i] = &refusal
		}
		return pre
	}
	if acting != agent.ActingDryRun || *approved {
		return pre
	}
	var planned []core.ToolCall
	var plannedIdx []int
	for i, call := range toolCalls {
		if i < len(pre) && pre[i] != nil {
			continue
		}
		planned = append(planned, call)
		plannedIdx = append(plannedIdx, i)
	}
	if len(planned) == 0 {
		return pre
	}
	plan := dryRunPlanText(planned)
	var planErr error
	if pa, ok := opts.Approvals.(agent.PlanApprover); ok {
		planErr = pa.ApprovePlan(ctx, plan)
	} else {
		planErr = fmt.Errorf("dry-run: no approval gate is mounted to start the plan - nothing ran")
	}
	if planErr == nil {
		*approved = true
		return pre
	}
	if pre == nil {
		pre = make([]*core.ToolResult, len(toolCalls))
	}
	for _, i := range plannedIdx {
		refusal := core.NewToolResult(planErr.Error(), toolCalls[i].ID, true)
		pre[i] = &refusal
	}
	if opts.Logger != nil {
		opts.Logger.Printf("dry-run plan not started: %v", planErr)
	}
	return pre
}

// executeCalls runs one turn's tool calls and lands their results. Immediate-yield calls
// (yield=true - delegate.task, minutes by nature) END the turn: registered in the durable
// pending-calls table and dispatched on their own goroutines, they never block this run
// again. Every other call executes INLINE under the inline budget: finishes in budget, the
// result lands in-turn exactly as the fast path always did, zero overhead; over budget, the
// RUNNING call converts to a pending dispatch (the executor keeps executing out-of-band, the
// turn ends, the result re-enters on settle) - the conversion never restarts or duplicates
// the call. A resume batch may carry a decided result per call: that call does not run and
// the result lands in its place.
//
// Returns the conversation with the results appended, how many calls landed in-turn (0 = the
// turn re-enters on nothing), how many are still pending (converted or dispatched), and the
// error of a save the store could not take, which ends the run at the caller. The approval
// gate reads this turn's conversation snapshot: a detector judging CALL PROVENANCE needs
// the human's own words, and this is the one place that has them.
func executeCalls(ctx context.Context, opts agent.LoopOptions, sink agent.TurnSink, tools map[string]core.Tool, gated map[string]string, sessionID string, yieldReady bool, batch callBatch, meter *phaseMeter, messages []core.Message, turn int, actingCut map[string]bool, dryRunApproved *bool) ([]core.Message, int, int, error) {
	acting := agent.ActingModeOrDefault(opts.ActingMode)
	toolCalls := batch.calls
	conversation := conversationSnapshot(messages)
	results := make([]core.ToolResult, len(toolCalls))
	completed := make([]time.Time, len(toolCalls))
	lane := make([]int8, len(toolCalls))
	batch.pre = holdActingCalls(ctx, opts, toolCalls, batch.pre, acting, actingCut, dryRunApproved)
	var inlineExecs []*inlineExec
	var pending []yieldItem
	// Partition the completion's calls. Immediate-yield calls (yield=true - delegate.task,
	// minutes by nature) END the turn (rule 1): registered in the durable pending-calls
	// table and dispatched on their own goroutines, they never block this run again. Every
	// other call executes INLINE under the inline budget: finishes in budget, the result
	// lands in-turn exactly as the fast path always did, zero overhead; over budget, the
	// RUNNING call converts to a pending dispatch (the executor keeps executing out-of-band,
	// the turn ends, the result re-enters on settle) - the conversion never restarts or
	// duplicates the call.
	//
	// The approval gate reads this turn's conversation snapshot: a detector judging CALL
	// PROVENANCE needs the human's own words, and this is the one place that has them.
	for i, call := range toolCalls {
		if i < len(batch.pre) && batch.pre[i] != nil {
			results[i] = *batch.pre[i]
			lane[i] = 1
			continue
		}
		tool, ok := tools[call.Name]
		if !ok {
			// A gated tool names its gate module: the switch, not a typo, took it off the
			// wire. Every other miss is the old hallucination loop-back.
			if mod := gated[call.Name]; mod != "" {
				results[i] = core.NewToolResult("the "+mod+" module is off: "+call.Name+" is not offered", call.ID, true)
				lane[i] = 1
				continue
			}
			// Unknown tools keep today's loop-back error-inject: a hallucinated call costs one
			// extra completion, never a stuck conversation.
			results[i] = core.NewToolResult("unknown tool: "+call.Name, call.ID, true)
			lane[i] = 1
			continue
		}
		if tool.Yield {
			if !yieldReady || call.ID == "" {
				if opts.Logger != nil {
					if call.ID == "" {
						opts.Logger.Printf("tool %s is yield-class but the provider minted no call id - executing loop-back (a background call needs an id to be addressable)", call.Name)
					} else {
						opts.Logger.Printf("tool %s is yield-class but the run has no wake harness - executing loop-back", call.Name)
					}
				}
			} else {
				pending = append(pending, yieldItem{call, tool})
				lane[i] = 2
				continue
			}
		}
		ex := &inlineExec{
			idx:          i,
			call:         call,
			tool:         tool,
			opts:         opts,
			sessionID:    sessionID,
			conversation: conversation,
			view:         &agent.ViewBox{},
			done:         make(chan bool, 1),
		}
		if yieldReady {
			ex.budget = inlineToolBudget
			ex.edge = inlineBudgetEdge
		}
		inlineExecs = append(inlineExecs, ex)
	}

	// Register the pending calls in the durable table BEFORE the run can end; a Register
	// failure degrades that call back to loop-back - blocking beats a result with no home.
	if len(pending) > 0 {
		var registered []yieldItem
		for _, item := range pending {
			args, _ := json.Marshal(item.call.Arguments)
			pc := agent.PendingCall{
				SessionID:    sessionID,
				CallID:       item.call.ID,
				ToolName:     item.call.Name,
				Arguments:    string(args),
				DispatchedAt: core.NowISO(),
			}
			if err := opts.YieldLedger.Register(pc); err != nil {
				if opts.Logger != nil {
					opts.Logger.Errorf("pending-call table rejected %s (%s): %v - executing loop-back", item.call.Name, item.call.ID, err)
				}
				ex := &inlineExec{
					idx:          indexOfToolCall(toolCalls, item.call.ID),
					call:         item.call,
					tool:         item.tool,
					opts:         opts,
					sessionID:    sessionID,
					conversation: conversation,
					view:         &agent.ViewBox{},
					done:         make(chan bool, 1),
				}
				if yieldReady {
					ex.budget = inlineToolBudget
					ex.edge = inlineBudgetEdge
				}
				inlineExecs = append(inlineExecs, ex)
				continue
			}
			registered = append(registered, item)
		}
		pending = registered
	}

	// Execute the inline half. Without the yield harness the call blocks to completion (the
	// documented degradation - no budget, no conversion). With it, the per-call ctx is
	// detached from the run's cancellation and capped by the yield timeout (a converted call
	// must outlive the run - the dispatched law), while a run stop still cancels every
	// STILL-INLINE call through the watcher. Converted calls are dispatched law from their
	// conversion on: a run end must not eat them.
	var watchDone chan struct{}
	for _, ex := range inlineExecs {
		if yieldReady {
			yieldTimeout := opts.YieldTimeout
			if yieldTimeout <= 0 {
				yieldTimeout = defaultYieldTimeout
			}
			ex.ctx, ex.cancel = context.WithTimeout(context.WithoutCancel(ctx), yieldTimeout)
			ex.yieldTimeout = yieldTimeout
			if opts.YieldBoard != nil {
				// The navigation handle: toolcalls.cancel stops this call wherever it is,
				// inline or converted. Released when the executor finishes.
				ex.releaseCancel = opts.YieldBoard.RegisterCancel(sessionID, ex.call.ID, ex.cancel)
			}
		} else {
			ex.ctx = ctx
		}
		// Call identity for the run output tap: the tool streams live output via
		// core.EmitToolOutput, and only the loop knows which call a chunk belongs to.
		ex.ctx = core.WithToolCall(ex.ctx, ex.call.ID, ex.call.Name)
		ex.ctx, ex.bg = agent.WithToolBackground(ex.ctx)
		// The call's provider, captioner and view collector: a tool asks the selected
		// model's capabilities through the one, whether a blind model can still receive
		// an image through the second, and stages media for the model on the third.
		ex.ctx = agent.WithRunProvider(ex.ctx, opts.Provider)
		ex.ctx = agent.WithRunCaptioner(ex.ctx, opts.Captioner)
		ex.ctx = agent.WithViewBox(ex.ctx, ex.view)
		if ex.cancel != nil {
			// The user-stop latch cuts this call too, and stays registered past the run's end:
			// an escalated call is a pending dispatch by then, and a human stop must still kill
			// the work it started.
			ex.offStop = opts.Stop.OnStop(ex.cancel)
		}
		go ex.run()
	}
	if yieldReady && len(inlineExecs) > 0 {
		watchDone = make(chan struct{})
		go func() {
			select {
			case <-ctx.Done():
				for _, ex := range inlineExecs {
					ex.stopInline()
				}
			case <-watchDone:
			}
		}()
	}

	escalated := 0
	viewMedia := make([][]agent.ViewMedia, len(toolCalls))
	for _, ex := range inlineExecs {
		if inline := <-ex.done; !inline {
			escalated++
			lane[ex.idx] = 2
			continue
		}
		lane[ex.idx] = 1
		results[ex.idx] = ex.result
		completed[ex.idx] = ex.finishedAt
		viewMedia[ex.idx] = ex.view.Take()
	}
	if watchDone != nil {
		close(watchDone)
	}
	var loopback []int
	for i := range toolCalls {
		if lane[i] == 1 {
			loopback = append(loopback, i)
		}
	}

	executed := 0
	// One row per call, in call order: the inline half answers with its result, the
	// flipped half with the ack - every call gets exactly one real response.
	// The ack is EPHEMERAL like the pending placeholder it replaces: the settled result
	// takes its slot on re-entry and only the result persists, so a call never carries
	// two answers in the stored transcript.
	for i := range toolCalls {
		switch lane[i] {
		case 1:
			msg := results[i]
			// Wall-clock the tool ran: dispatch (the call event) to completion; unknown
			// tools never ran and report none.
			if start, ok := meter.callStart(toolCalls[i].ID); ok && !completed[i].IsZero() {
				msg.Timing = &core.Timing{ElapsedMs: completed[i].Sub(start).Milliseconds()}
			}
			saveErr := persistTurnMessage(ctx, sink, opts.Logger, msg, "tool result")
			messages = append(messages, msg)
			toolResultEvent := core.ToolResultEvent{Type: "tool_result", Message: msg}
			opts.Events <- toolResultEvent
			executed++
			if saveErr != nil {
				// The calls this batch set aside for the background were promised to the
				// chat as pending: they start before the run ends on the failed save.
				dispatchPending(ctx, opts, pending, sessionID, conversation)
				return messages, 0, 0, saveErr
			}
		case 2:
			messages = append(messages, core.NewToolResult(agent.BackgroundAckRow(toolCalls[i].ID, toolCalls[i].Name), toolCalls[i].ID, false))
		}
	}
	// One injected user message per turn, after every tool result in the batch: the
	// provider wire folds consecutive tool results, so the media message must not land
	// between two of them. core.User.Images is the shape the wire turns into image
	// blocks. Wire-only - the tool result rows are the durable record.
	messages = appendViewUser(ctx, messages, opts, viewMedia)

	// Dispatch the pending calls OUTSIDE the turn, each on its own goroutine outliving this
	// run.
	dispatchPending(ctx, opts, pending, sessionID, conversation)

	outstanding := len(pending) + escalated
	opts.Events <- core.TurnEnd{Type: "turn_end", Turn: turn, ToolCalls: executed, PendingCalls: outstanding}
	return messages, len(loopback), outstanding, nil
}

// yieldItem is one call a batch set aside for the background, with the tool that runs it.
type yieldItem struct {
	call core.ToolCall
	tool core.Tool
}

// dispatchPending starts the calls a batch set aside for the background, each on its own
// goroutine that outlives the run. A run that ends on a failed save calls it too: a call the
// chat was told is pending must not be dropped on the way out.
func dispatchPending(ctx context.Context, opts agent.LoopOptions, pending []yieldItem, sessionID string, conversation []core.Message) {
	for _, item := range pending {
		if item.call.ID == "" {
			continue
		}
		yieldTimeout := opts.YieldTimeout
		if yieldTimeout <= 0 {
			yieldTimeout = defaultYieldTimeout
		}
		go dispatchYieldCall(ctx, item.call, item.tool, sessionID, yieldTimeout, opts, conversation)
	}
}

// deliverSteers takes everything the host queued for this live turn and folds it into the
// conversation AT the boundary: a user message appends, a settled call's result takes the
// slot its pending placeholder held (appending it would leave that placeholder standing as
// a second, unanswered answer for one call). Each delivery persists through the run's sink
// and reports itself on the event stream, so the surface retires the queue row it came
// from; the transcript itself carries no marker (a delivered steer is an ordinary user
// message). A save the store could not take comes back as the error, and the run ends on
// it at the caller.
func deliverSteers(ctx context.Context, opts agent.LoopOptions, sink agent.TurnSink, messages []core.Message) ([]core.Message, int, error) {
	deliveries := opts.Steer()
	delivered := 0
	for _, d := range deliveries {
		if d.Message == nil {
			continue
		}
		if y, ok := d.Message.(core.YieldResult); ok {
			at, answered := answerSlot(messages, y.ToolCallID)
			if at >= 0 && answered {
				// The call already has its answer (a double settle, a reaped call): a second
				// row would be an answer the wire never asked for. The delivery still retires
				// the queue row - the result is delivered, into the answer it already has.
				if opts.Logger != nil {
					opts.Logger.Printf("yield result for %s (%s) dropped: the call is already answered", y.ToolName, y.ToolCallID)
				}
				opts.Events <- core.SteerDeliveredEvent{Type: "steer_delivered", ID: d.ID, Message: y}
				delivered++
				continue
			}
			if at >= 0 {
				// Copy-on-write: the caller's slice is not ours to mutate in place.
				next := make([]core.Message, len(messages))
				copy(next, messages)
				next[at] = y
				if err := persistTurnMessage(ctx, sink, opts.Logger, y, "steer result"); err != nil {
					return messages, delivered, err
				}
				messages = next
				opts.Events <- core.SteerDeliveredEvent{Type: "steer_delivered", ID: d.ID, Message: y}
				delivered++
				continue
			}
			// No row at all: the ledger settled before a placeholder ever materialized, so
			// appending is what answers the call - and the only thing that can.
		}
		if u, ok := d.Message.(core.User); ok {
			// A steer is an arriving user message too: the first one of a new day carries
			// the date, and the stamped copy is what the transcript keeps.
			d.Message = agent.StampUserDay(ctx, agent.SessionIDFromContext(ctx), messages, u)
		}
		messages = append(messages, d.Message)
		if err := persistTurnMessage(ctx, sink, opts.Logger, d.Message, "steer"); err != nil {
			return messages, delivered, err
		}
		opts.Events <- core.SteerDeliveredEvent{Type: "steer_delivered", ID: d.ID, Message: d.Message}
		delivered++
	}
	return messages, delivered, nil
}

// answerSlot finds the row that answers callID and reports whether it is already the
// answer: (index, false) = a still-pending placeholder the result takes over, (index, true)
// = the row already carries an answer, (-1, _) = the call has no row at all.
func answerSlot(messages []core.Message, toolCallID string) (int, bool) {
	if toolCallID == "" {
		return -1, false
	}
	for i, msg := range messages {
		switch m := msg.(type) {
		case core.ToolResult:
			if m.ToolCallID != toolCallID {
				continue
			}
			return i, !strings.HasPrefix(m.Content, "[pending: ")
		case core.YieldResult:
			if m.ToolCallID == toolCallID {
				return i, true
			}
		}
	}
	return -1, false
}

// defaultYieldTimeout caps a dispatched yield-class call's wall clock when the host carries no
// override: a hung call must never outlive the process's interest in it.
const defaultYieldTimeout = 15 * time.Minute

// inlineToolBudget is the inline window a tool call gets before the RUNNING call converts.
var inlineToolBudget = 2 * time.Second

// budgetEdgeFn arms one RUNNING call's inline budget edge: fire runs when the window
// lapses, and the returned func disarms it. The call id is the edge's address - the id the
// ledger and the logs use - so a test can fire one call's edge without touching its siblings'.
type budgetEdgeFn func(callID string, window time.Duration, fire func()) (disarm func())

// inlineBudgetEdge arms the budget on the wall clock. It is a SEAM: a test fires the edge on
// a signal from the call itself, because the wall clock decides WHEN a real box converts a
// call, never WHETHER an inline-vs-escalate pin's claim holds - load delays a timer, it must
// not red a correct loop.
var inlineBudgetEdge budgetEdgeFn = func(_ string, window time.Duration, fire func()) func() {
	t := time.AfterFunc(window, fire)
	return func() { t.Stop() }
}

// inlineExec is one tool call executing inline under the inline budget. The run goroutine
// executes the gate and the tool; the budget timer (armed when execution starts, so a gate's
// human deliberation never escalates) may convert the RUNNING call mid-flight. The mutex is
// the conversion boundary: registration into the pending-calls ledger happens under it and the
// executor takes it on completion, so a converted call is durable in the table before any
// result can arrive (the flush-before-result law), and the conversion never restarts or
// duplicates the call - the already running goroutine IS the dispatched executor.
type inlineExec struct {
	idx          int
	call         core.ToolCall
	tool         core.Tool
	opts         agent.LoopOptions
	sessionID    string
	bg           *agent.ToolBackground
	budget       time.Duration // 0 = degraded run: block to completion, no conversion
	edge         budgetEdgeFn  // arms this call's budget edge; read in the run goroutine
	yieldTimeout time.Duration // the converted call's wall-clock cap
	ctx          context.Context
	cancel       context.CancelFunc
	start        time.Time

	mu         sync.Mutex
	finished   bool // the result landed inline
	converted  bool // the budget converted the call to a pending dispatch
	result     core.ToolResult
	finishedAt time.Time

	// conversation is this turn's message snapshot, the approval gate's provenance input,
	// copied before the execs start so a later turn's append can never race the gate's read.
	conversation []core.Message

	// view gathers the media the call stages for the model (the view tool). The loop
	// drains it once the turn's results are in and appends one injected user message.
	view *agent.ViewBox

	// done receives exactly one resolution: true = inline result, false = converted to a
	// pending dispatch (the wake carries the result later).
	done chan bool
	// offStop deregisters the user-stop hook attached to this call's detached ctx. It stays
	// registered for the call's whole life - a converted call outlives the run, and the human's
	// stop must still cut it.
	offStop func()
	// releaseCancel retires this call's toolcalls.cancel handle when the executor finishes.
	releaseCancel func()
}

// toolArgumentsCopy detaches a call's arguments from the map its tool-call event carries.
// The event reaches consumers (the SSE encoder marshals it) on another goroutine, while
// tools legitimately stamp their own args - delegate and web set "action" in place. Handing
// the event's map to Run races that encoder, so the loop passes a copy instead.
func toolArgumentsCopy(args map[string]any) map[string]any {
	if args == nil {
		return nil
	}
	out := make(map[string]any, len(args))
	for k, v := range args {
		out[k] = copyArgValue(v)
	}
	return out
}

func copyArgValue(v any) any {
	switch val := v.(type) {
	case map[string]any:
		return toolArgumentsCopy(val)
	case []any:
		cp := make([]any, len(val))
		for i, item := range val {
			cp[i] = copyArgValue(item)
		}
		return cp
	default:
		return v
	}
}

// run executes the call: the smart-approval gate, then the tool under the per-call ctx.
func (ex *inlineExec) run() {
	if ex.releaseCancel != nil {
		defer ex.releaseCancel()
	}
	if ex.offStop != nil {
		defer ex.offStop()
	}
	var gateLine string
	args := toolArgumentsCopy(ex.call.Arguments)
	if ex.opts.Approvals != nil {
		line, gerr := gateCall(ex.ctx, ex.opts.Approvals, ex.call.Name, args, ex.conversation)
		if gerr != nil {
			res := core.NewToolResult(gerr.Error(), ex.call.ID, true)
			res.Gate = line
			ex.commitInline(res)
			if ex.opts.Logger != nil {
				ex.opts.Logger.Errorf("tool %s gated: %v", ex.call.Name, gerr)
			}
			return
		}
		gateLine = line
	}
	if ex.budget > 0 {
		disarm := ex.edge(ex.call.ID, ex.budget, ex.convert)
		defer disarm()
	}
	ex.start = time.Now()
	result, err := ex.tool.Run(ex.ctx, args)

	content, isErr := result, false
	if err != nil {
		content, isErr = err.Error(), true
		if ex.opts.Logger != nil {
			ex.opts.Logger.Errorf("tool %s error: %v", ex.call.Name, err)
		}
	} else {
		content = shapeToolResult(ex.ctx, ex.opts, content)
	}
	res := core.NewToolResult(content, ex.call.ID, isErr)
	res.Gate = gateLine

	ex.mu.Lock()
	if ex.converted {
		ex.mu.Unlock()
		ex.settleOut(result, err, gateLine)
		return
	}
	ex.finished = true
	ex.result = res
	ex.finishedAt = time.Now()
	ex.mu.Unlock()
	ex.done <- true
}

// convert is the budget's expiry edge: the RUNNING call becomes a pending dispatch.
// Registration happens under the mutex the executor takes on completion, so the row is
// durable before any result can arrive (flush-before-result); a Register failure leaves the
// call inline - blocking beats a result with nowhere to go.
func (ex *inlineExec) convert() {
	ex.mu.Lock()
	if ex.finished {
		ex.mu.Unlock()
		return
	}
	if ex.call.ID == "" {
		// No id, no address: a converted call the model cannot name (toolcalls.get/wait/
		// cancel all address ids) must finish inline - blocking beats an unreachable job.
		ex.mu.Unlock()
		if ex.opts.Logger != nil {
			ex.opts.Logger.Printf("tool %s ran past the inline budget but the provider minted no call id - staying inline", ex.call.Name)
		}
		return
	}
	args, _ := json.Marshal(ex.call.Arguments)
	pc := agent.PendingCall{
		SessionID:    ex.sessionID,
		CallID:       ex.call.ID,
		ToolName:     ex.call.Name,
		Arguments:    string(args),
		DispatchedAt: core.NowISO(),
	}
	if err := ex.opts.YieldLedger.Register(pc); err != nil {
		ex.mu.Unlock()
		if ex.opts.Logger != nil {
			ex.opts.Logger.Errorf("pending-call table rejected %s (%s): %v - staying inline", ex.call.Name, ex.call.ID, err)
		}
		return
	}
	ex.converted = true
	ex.bg.Flip()
	ex.mu.Unlock()
	if ex.opts.Logger != nil {
		ex.opts.Logger.Printf("tool %s (%s) ran past the inline budget - converted to a pending dispatch", ex.call.Name, ex.call.ID)
	}
	ex.done <- false
}

// appendViewUser appends ONE injected view message per turn holding every file the
// turn's view calls staged, in call order. A blind main model with an active captioner
// gets the caption instead of the pixels (agent.CaptionUser); a captioner failure is
// logged and named on the message so the run goes on. No staged media = no message.
func appendViewUser(ctx context.Context, messages []core.Message, opts agent.LoopOptions, media [][]agent.ViewMedia) []core.Message {
	var all []agent.ViewMedia
	for _, m := range media {
		all = append(all, m...)
	}
	user, ok := agent.ViewMessage(all)
	if !ok {
		return messages
	}
	captioned, err := agent.CaptionUser(ctx, opts.Captioner, opts.Provider, user)
	if err != nil {
		if opts.Logger != nil {
			opts.Logger.Errorf("view captioner: %v", err)
		}
		captioned = core.NewUser(user.Content + "\n[view] the captioner could not describe the image: " + err.Error())
	}
	return append(messages, captioned)
}

// settleOut delivers a converted call's completion through the dispatched executor's
// settle-then-inject path (no second executor): the ledger row the conversion registered
// leaves FIRST, then the wake injects the result - a crash between the two loses one
// re-entry, never a duplicate injection on the next boot.
func (ex *inlineExec) settleOut(result string, err error, gateLine string) {
	content, isErr, timedOut := result, false, false
	switch {
	case err != nil && ex.ctx.Err() == context.DeadlineExceeded:
		timedOut, isErr = true, true
		content = fmt.Sprintf("yield call timed out after %s: %v", ex.yieldTimeout, err)
	case err != nil:
		content, isErr = err.Error(), true
	default:
		content = shapeToolResult(ex.ctx, ex.opts, content)
	}
	// A converted call settles as text outside the turn: media it staged cannot ride the
	// wire, so the settled answer says so instead of claiming a delivery.
	if media := ex.view.Take(); len(media) > 0 {
		content += "\n" + agent.ViewUndelivered(media)
	}
	res := core.YieldResult{
		ToolCallID: ex.call.ID,
		ToolName:   ex.call.Name,
		Content:    content,
		IsError:    isErr,
		Timeout:    timedOut,
		Gate:       gateLine,
		Timing:     &core.Timing{ElapsedMs: time.Since(ex.start).Milliseconds()},
		Timestamp:  core.NowISO(),
	}
	deliverYieldResult(ex.opts, ex.sessionID, res)
}

// commitInline lands a completed call's result in this turn (the gate-error path - the budget
// is not armed yet, so there is no conversion race).
func (ex *inlineExec) commitInline(res core.ToolResult) {
	ex.mu.Lock()
	ex.finished = true
	ex.result = res
	ex.finishedAt = time.Now()
	ex.mu.Unlock()
	ex.done <- true
}

// stopInline forwards a run stop to a still-inline call; converted calls are dispatched law,
// so a run end must not eat them.
func (ex *inlineExec) stopInline() {
	ex.mu.Lock()
	defer ex.mu.Unlock()
	if !ex.finished && !ex.converted && ex.cancel != nil {
		ex.cancel()
	}
}

// pendingPlaceholderContent fills the still-pending sibling slot on the provider wire. It
// is the ack's own row (agent.BackgroundAckRow) so the shape never drifts between the
// dispatching turn and later turn preps: id, owning tool, running state, the do-not-work-
// around law and the one toolcalls guidance line. The earlier "dispatched, result
// re-enters" wording got a live agent to consult a skill and MANUALLY SPAWN A DUPLICATE of
// a call already running, so the marker names the tool and forbids that workaround in
// plain words.
func pendingPlaceholderContent(callID, tool string) string {
	return agent.BackgroundAckRow(callID, tool)
}

// turnPreamble is the model-facing async-lane line for this turn: how many calls run now
// and how many settled since the last turn. It consumes the settled counter whether or
// not the line renders, so a count can never leak forward as a false "since last turn".
// Empty while nothing runs (the cost discipline).
func turnPreamble(opts agent.LoopOptions, sessionID string) string {
	if opts.YieldLedger == nil || sessionID == "" {
		return ""
	}
	running := len(opts.YieldLedger.Pending(sessionID))
	settled := 0
	if opts.YieldBoard != nil {
		settled = opts.YieldBoard.TakeSettledSince(sessionID)
	}
	return agent.TurnPreamble(running, settled)
}

// conversationSnapshot copies the run's message history for the approval gate: the gate judges
// a call's PROVENANCE against the human's own words, and the loop is the one place that has
// them. A copy, because the run goroutine keeps appending while the gate reads.
func conversationSnapshot(messages []core.Message) []core.Message {
	return append([]core.Message(nil), messages...)
}

// gateCall consults the approval seam. A gate that judges provenance (agent.GateProvenance)
// receives the conversation snapshot; one that does not keeps the plain consult - no
// provenance, every non-allowlisted host reads as novel.
func gateCall(ctx context.Context, ap agent.ApprovalProvider, name string, args map[string]any, conversation []core.Message) (string, error) {
	if gp, ok := ap.(agent.GateProvenance); ok {
		return gp.GateWithConversation(ctx, name, args, conversation)
	}
	return ap.Gate(ctx, name, args)
}

// dispatchYieldCall runs ONE yield-class call outside any turn (rule 2): the loop already
// flushed the assistant message and registered the call durably, and this goroutine outlives
// the run on purpose - its ctx is the run context with the cancellation removed (a run end
// must not eat a dispatched call) plus the call's own wall clock. On settling, the
// pending-calls entry leaves FIRST, then the synthetic core.YieldResult enters the home's
// input path (the wake): settle-then-inject, so a crash loses one re-entry, never duplicates.
func dispatchYieldCall(runCtx context.Context, call core.ToolCall, tool core.Tool, sessionID string, timeout time.Duration, opts agent.LoopOptions, conversation []core.Message) {
	// A dispatched call outlives the RUN on purpose (the turn ended by dispatching it), so its
	// ctx drops the run context's cancellation - but NOT the user's stop: the run's stop latch
	// cuts the call too, with core.ErrUserStopped as the cause. Without it a stopped turn left
	// its shell running to settle into a wake turn minutes later.
	callCtx, cancelCall := context.WithCancelCause(context.WithoutCancel(runCtx))
	defer cancelCall(nil)
	if off := opts.Stop.OnStop(func() { cancelCall(core.ErrUserStopped) }); off != nil {
		defer off()
	}
	ctx, cancel := context.WithTimeout(callCtx, timeout)
	defer cancel()
	ctx = core.WithToolCall(ctx, call.ID, call.Name)
	ctx = agent.WithRunProvider(ctx, opts.Provider)
	ctx = agent.WithRunCaptioner(ctx, opts.Captioner)
	ctx, bg := agent.WithToolBackground(ctx)
	bg.Flip()
	if opts.YieldBoard != nil {
		// toolcalls.cancel's handle for a dispatched call: a distinct cause, so the call
		// ends without the user-stop latch's semantics.
		release := opts.YieldBoard.RegisterCancel(sessionID, call.ID, func() { cancelCall(core.ErrCallCancelled) })
		defer release()
	}
	start := time.Now()

	content, isErr, timedOut, gateLine := "", false, false, ""
	args := toolArgumentsCopy(call.Arguments)
	if opts.Approvals != nil {
		line, gerr := gateCall(ctx, opts.Approvals, call.Name, args, conversation)
		gateLine = line
		if gerr != nil {
			content, isErr = gerr.Error(), true
			if opts.Logger != nil {
				opts.Logger.Errorf("yield tool %s gated: %v", call.Name, gerr)
			}
		}
	}
	if !isErr {
		result, err := tool.Run(ctx, args)
		switch {
		case err != nil && ctx.Err() == context.DeadlineExceeded:
			timedOut, isErr = true, true
			content = fmt.Sprintf("yield call timed out after %s: %v", timeout, err)
		case err != nil && errors.Is(context.Cause(ctx), core.ErrCallCancelled):
			// toolcalls.get on a cancelled call reads the intent, not the tool's raw
			// context-canceled error.
			content, isErr = core.ErrCallCancelled.Error(), true
		case err != nil:
			content, isErr = err.Error(), true
		default:
			content = shapeToolResult(ctx, opts, result)
		}
	}

	res := core.YieldResult{
		ToolCallID: call.ID,
		ToolName:   call.Name,
		Content:    content,
		IsError:    isErr,
		Timeout:    timedOut,
		Gate:       gateLine,
		Timing:     &core.Timing{ElapsedMs: time.Since(start).Milliseconds()},
		Timestamp:  core.NowISO(),
	}
	deliverYieldResult(opts, sessionID, res)
}

// deliverYieldResult hands one settled out-of-band call's result to the wake: the pending-calls
// ledger row leaves FIRST, then the wake injects the result - a crash between the two loses one
// re-entry, never a duplicate injection on the next boot. THE one delivery path for dispatched
// (immediate-yield) and converted calls alike - never a second executor.
func deliverYieldResult(opts agent.LoopOptions, sessionID string, res core.YieldResult) {
	var err error
	wake := true
	if opts.YieldBoard != nil {
		wake, err = opts.YieldBoard.Settle(sessionID, res)
	} else if opts.YieldLedger != nil {
		err = opts.YieldLedger.Settle(sessionID, res.ToolCallID)
	}
	if err != nil && opts.Logger != nil {
		opts.Logger.Errorf("pending-call settle %s (%s): %v", res.ToolName, res.ToolCallID, err)
	}
	if !wake {
		// The turn that asked toolcalls.cancel already has its answer: the call settles
		// into the board's cache (toolcalls.get/wait still serve it) and never wakes a turn
		// the model did not ask for.
		if opts.Logger != nil {
			opts.Logger.Printf("yield result for %s (%s) cancelled by toolcalls.cancel - no wake", res.ToolName, res.ToolCallID)
		}
		return
	}
	if opts.Stop.Stopped() {
		// The user ended this turn, so the settled call is an ORPHAN: its result never re-enters,
		// because a wake turn would resurrect the conversation the human just stopped. The row is
		// settled FIRST so the never-compact law and the pending placeholders both see a dry home.
		if opts.Logger != nil {
			opts.Logger.Printf("yield result for %s (%s) discarded: the run was stopped by the user", res.ToolName, res.ToolCallID)
		}
		return
	}
	if opts.Logger != nil {
		opts.Logger.Printf("yield result for %s (%s) re-enters session %s", res.ToolName, res.ToolCallID, sessionID)
	}
	opts.YieldWake(sessionID, res)
}

// pendingPlaceholders returns ephemeral tool-result rows for pending calls.
// Idempotent by answered-id scan, so it is safe to call every turn prep.
func appendPendingPlaceholders(messages []core.Message, pending []agent.PendingCall) []core.Message {
	if len(pending) == 0 {
		return messages
	}
	answered := map[string]bool{}
	for _, msg := range messages {
		switch m := msg.(type) {
		case core.ToolResult:
			answered[m.ToolCallID] = true
		case core.YieldResult:
			answered[m.ToolCallID] = true
		}
	}
	for _, pc := range pending {
		if pc.CallID == "" || answered[pc.CallID] {
			continue
		}
		messages = append(messages, core.NewToolResult(pendingPlaceholderContent(pc.CallID, pc.ToolName), pc.CallID, false))
	}
	return messages
}

func indexOfToolCall(calls []core.ToolCall, id string) int {
	for i, c := range calls {
		if c.ID == id {
			return i
		}
	}
	return -1
}

// isOverflowError reports whether a provider error says the context window was exceeded.
func isOverflowError(err string) bool {
	lower := strings.ToLower(err)
	for _, phrase := range []string{"context length", "context_length", "too long", "token limit", "maximum context"} {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	return false
}

// persistTurnMessage writes one finished message through the run's TurnSink. A failed
// save comes back to the caller: the run ends on it, and the chat shows the failure. The
// one exception is a lock refusal, which the store answers for: the save is logged and
// that one message is not written, and the run goes on to its next save.
func persistTurnMessage(ctx context.Context, sink agent.TurnSink, logger agent.LoggerProvider, msg core.Message, stage string) error {
	if sink == nil {
		return nil
	}
	// Persistence outlives the run context: a stop or cancel must not eat the turn copy.
	err := sink.AppendTurnMessage(context.WithoutCancel(ctx), msg)
	if err == nil {
		return nil
	}
	if logger != nil {
		logger.Errorf("persist %s: %v", stage, err)
	}
	if busySave(sink, err) {
		return nil
	}
	return fmt.Errorf("persist %s: %w", stage, err)
}

// busySave asks the store behind the sink whether a failed save is only a lock wait.
func busySave(sink agent.TurnSink, err error) bool {
	var classifier agent.StoreSaveClassifier
	for s := sink; s != nil; {
		if c, ok := s.(agent.StoreSaveClassifier); ok {
			classifier = c
			break
		}
		w, ok := s.(agent.TurnSinkWrapper)
		if !ok {
			break
		}
		s = w.InnerTurnSink()
	}
	if classifier == nil {
		return false
	}
	return classifier.IsBusySaveError(err)
}

type phaseMeter struct {
	lastThink, lastResp, openAt time.Time
	callStarts                  map[string]time.Time
	thinkDur, respDur           time.Duration
}

func newPhaseMeter() *phaseMeter {
	return &phaseMeter{openAt: time.Now()}
}

func (m *phaseMeter) thinking(now time.Time) {
	m.thinkDur += m.delta(m.lastThink, now)
	m.lastThink = now
	m.openAt = now
}
func (m *phaseMeter) response(now time.Time) {
	m.respDur += m.delta(m.lastResp, now)
	m.lastResp = now
	m.openAt = now
}

// toolCall records a call's dispatch instant and closes both stream spans.
func (m *phaseMeter) toolCall(id string, now time.Time) {
	m.lastThink, m.lastResp, m.openAt = time.Time{}, time.Time{}, time.Time{}
	if m.callStarts == nil {
		m.callStarts = map[string]time.Time{}
	}
	if id != "" {
		m.callStarts[id] = now
	}
}

func (m *phaseMeter) callStart(id string) (time.Time, bool) {
	if m.callStarts == nil {
		return time.Time{}, false
	}
	t, ok := m.callStarts[id]
	return t, ok
}

// spans returns the turn's accumulated thinking and response durations.
func (m *phaseMeter) spans() (thinkMs, respMs int64) {
	return m.thinkDur.Milliseconds(), m.respDur.Milliseconds()
}

// delta returns the wall clock the chunk bills into its span.
func (m *phaseMeter) delta(last, now time.Time) time.Duration {
	if !last.IsZero() {
		return now.Sub(last)
	}
	if !m.openAt.IsZero() {
		return now.Sub(m.openAt)
	}
	return 0
}

// actingPromptLine is the one system-prompt line an acting mode adds. act adds nothing:
// the behaviour is the one every agent had before the setting existed.
func actingPromptLine(acting string) string {
	switch acting {
	case agent.ActingExplainOnly:
		return "Acting mode: explain only. You may call only read-only tools. Never run a tool that changes anything. Answer in words, and say plainly when you cannot act."
	case agent.ActingDryRun:
		return "Acting mode: dry run. Show your plan and the exact commands you would run. Nothing runs until the operator starts the plan; after that the approval check guards every step."
	default:
		return ""
	}
}

// explainOnlyRefusal is the tool result an explain-only run gives a call that would
// change something: the call never executes and the text says why.
func explainOnlyRefusal(name string) string {
	return fmt.Sprintf("explain-only mode: %s changes something and cannot run here. Answer in words and say what you would do instead.", name)
}

// dryRunPlanText renders the plan a dry-run turn would execute: one numbered line per
// call, with the command when the call carries one and the argument JSON otherwise.
func dryRunPlanText(calls []core.ToolCall) string {
	var b strings.Builder
	for i, call := range calls {
		if i > 0 {
			b.WriteString("\n")
		}
		if cmd, ok := call.Arguments["command"].(string); ok && strings.TrimSpace(cmd) != "" {
			fmt.Fprintf(&b, "%d. %s: %s", i+1, call.Name, strings.TrimSpace(cmd))
			continue
		}
		args, _ := json.Marshal(call.Arguments)
		fmt.Fprintf(&b, "%d. %s %s", i+1, call.Name, string(args))
	}
	return b.String()
}

// toolSchemas converts a tools map to the provider schema list, SORTED by tool name. The sort
// is load-bearing, not cosmetic: a map's range order is randomized, so an unsorted list
// serializes the tools[] block differently on every call and a prefix cache re-prefills from
// the first differing token onward. Sorted, the block is a stable prefix.
func toolSchemas(tools map[string]core.Tool) []llm.ToolSchema {
	if len(tools) == 0 {
		return nil
	}
	result := make([]llm.ToolSchema, 0, len(tools))
	for name, tool := range tools {
		result = append(result, llm.ToolSchema{
			Name:        name,
			Description: tool.Description,
			Parameters:  tool.SchemaParameters(),
		})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result
}

// shapeToolResult is the one place a tool result is bounded before it enters the chat.
// Above the run's token limit the full result goes to a file in the chat's own folder and
// the chat keeps only a pointer; at or below it the older character truncation still
// applies. A chat with no stored folder (no store, or an unsaved chat) writes nothing and
// falls back to that truncation.
func shapeToolResult(ctx context.Context, opts agent.LoopOptions, content string) string {
	limit := agent.ToolResultTokensFromContext(ctx)
	if limit > 0 && agent.EstimateTextTokens(content) > limit {
		if dir := agent.ChatFilesDirFromContext(ctx); dir != "" {
			path, err := writeToolResultFile(dir, content)
			if err == nil {
				return toolResultPointer(path, len(content), lineCount(content))
			}
			if opts.Logger != nil {
				opts.Logger.Errorf("tool result file: %v", err)
			}
		}
	}
	if opts.MaxToolOutput > 0 && len(content) > opts.MaxToolOutput {
		return truncateToolOutput(content, opts.MaxToolOutput)
	}
	return content
}

// writeToolResultFile stores one full tool result as result-N.txt in the chat's folder.
// O_EXCL picks the names, so parallel calls never share a file and need no lock.
func writeToolResultFile(dir, content string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	n := resultFileCount(dir)
	for i := 0; i < 1000; i++ {
		path := filepath.Join(dir, fmt.Sprintf("result-%d.txt", n))
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			n++
			continue
		}
		if err != nil {
			return "", err
		}
		_, werr := f.WriteString(content)
		cerr := f.Close()
		if werr != nil {
			return "", werr
		}
		if cerr != nil {
			return "", cerr
		}
		return path, nil
	}
	return "", fmt.Errorf("no free result file slot in %s", dir)
}

// resultFileCount returns one past the number of result-N.txt names already in the folder,
// so a new write starts after them instead of probing from 1 each time.
func resultFileCount(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 1
	}
	n := 1
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, "result-") && strings.HasSuffix(name, ".txt") {
			n++
		}
	}
	return n
}

// toolResultPointer is all the chat keeps of an oversized result: where the file is, how
// big it is, and how many lines it holds - the count is what lets the model pick a slice
// instead of guessing. The last line is the next step, in words: read the file in parts by
// line, and never run the same call again.
func toolResultPointer(path string, size, lines int) string {
	lineWord := "lines"
	if lines == 1 {
		lineWord = "line"
	}
	return fmt.Sprintf("[tool result written to a file: %s (%d bytes, %d %s) - read the part you need with files.read, offset set to the first line; do not run the same call again, its output is in this file]",
		path, size, lines, lineWord)
}
