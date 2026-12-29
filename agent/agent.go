package agent

import (
	"context"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/EndoTheDev/omega/core"
)

// OneToolTools is the exact tool family a one-tool run offers: the terminal capsule's
// shell tools (harness/terminal/shelltool.go). The view tool joins this list when it
// lands in the terminal-less view capsule.
var OneToolTools = []string{"shell.run", "shell.list", "shell.read", "shell.kill"}

// Agent runs the multi-turn conversation loop between a provider and a set of tools.
// The loop is not set by default — the host must wire one (e.g. via the agent-loop
// plugin in agent/loop/).
type Agent struct {
	provider      Provider
	tools         map[string]core.Tool
	toolProviders []core.ToolProvider
	// tpMu guards toolProviders and extensionInfos: a live module toggle swaps
	// both sets mid-process while concurrent runs and the /tools and /extensions
	// inventories read them under the loop.
	tpMu             sync.RWMutex
	tpLive           bool                                    // NewFromContext built this agent from a mounted Context
	moduleState      func(name string) (mounted, known bool) // live mount truth (tpMu-guarded); nil = every module reads as mounted
	disabledTools    map[string]bool
	toolDescriptions map[string]string // the agent config's tool_descriptions overrides (tpMu-guarded)
	mode             string            // the agent mode: normal or one-tool (tpMu-guarded)
	actingMode       string            // the mode of acting: act, explain-only or dry-run (tpMu-guarded)
	store            StoreProvider     // session store for the chat's recorded mode (tpMu-guarded)
	approvals        ApprovalProvider  // smart-approval seam snapshot (tpMu-guarded)
	maxTurns         int
	compactor        CompactionProvider
	maxToolOutput    int
	maxResultTokens  int
	chatFiles        ChatFilesResolver
	cwd              string
	promptCustom     string
	promptAppend     []string
	promptContext    string
	agentName        string // secondary agent home's folder name; empty = main
	promptBuilder    PromptBuilder
	extensionInfos   []core.ExtensionInfo
	captioner        core.Captioner
	userInput        chan string
	loop             LoopProvider
	logger           LoggerProvider
	// The yield harness: the pending-calls table, the wake injector and the dispatched.
	// All nil-safe - a host without the harness runs every tool loop-back (see
	// LoopOptions.YieldLedger).
	yieldLedger  YieldLedger
	yieldBoard   *YieldBoard
	yieldWake    func(sessionID string, res core.YieldResult)
	yieldTimeout time.Duration
	// eventObserverSource reads the Context's spine subscriptions at each Run. Nil-safe:
	// an Agent built without NewFromContext runs observer-free.
	eventObserverSource func() []core.EventObserver
	// sessionObserverSource is the session-attributed spine subscriptions: same
	// snapshot-per-run rule, and the forward goroutine hands each observer the run's
	// session id alongside the event. Nil-safe like the plain source.
	sessionObserverSource func() []core.SessionEventObserver
}

// EventObservers returns the agent's spine snapshot source; nil is the empty.
func (a *Agent) eventObservers() []core.EventObserver {
	if a.eventObserverSource == nil {
		return nil
	}
	return a.eventObserverSource()
}

// SetEventObserverSource wires the Context's spine subscriptions (a snapshot per run -
// a live toggle's remount re-reads it on the next run, never mid-run).
func (a *Agent) SetEventObserverSource(src func() []core.EventObserver) {
	a.eventObserverSource = src
}

// sessionEventObservers returns the session-attributed spine snapshot source.
func (a *Agent) sessionEventObservers() []core.SessionEventObserver {
	if a.sessionObserverSource == nil {
		return nil
	}
	return a.sessionObserverSource()
}

// SetSessionEventObserverSource wires the Context's session-attributed spine.
func (a *Agent) SetSessionEventObserverSource(src func() []core.SessionEventObserver) {
	a.sessionObserverSource = src
}

// NewAgent creates an Agent. The agent starts with no loop — the host must wire one via
// SetLoopProvider or by mounting the agent-loop plugin.
func NewAgent(provider Provider, tools map[string]core.Tool, maxTurns int) *Agent {
	return &Agent{
		provider: provider,
		tools:    tools,
		maxTurns: maxTurns,
	}
}

// SetCompactionProvider installs the compactor. A nil value disables compaction.
func (a *Agent) SetCompactionProvider(c CompactionProvider) {
	a.compactor = c
}

// SetMaxToolOutput sets the maximum tool result length in characters.
func (a *Agent) SetMaxToolOutput(n int) {
	a.maxToolOutput = n
}

// SetMaxToolResultTokens sets the token limit above which a tool result is written to the
// chat's own folder and replaced by a pointer. 0 turns the limit off.
func (a *Agent) SetMaxToolResultTokens(n int) {
	a.maxResultTokens = n
}

// SetChatFilesResolver installs the store's per-chat folder resolver. Nil (no store
// mounted) leaves every run without a folder, so large results stay shortened in the chat.
func (a *Agent) SetChatFilesResolver(r ChatFilesResolver) {
	a.chatFiles = r
}

// SetMaxTurns swaps the per-run turn cap live.
func (a *Agent) SetMaxTurns(n int) {
	a.tpMu.Lock()
	defer a.tpMu.Unlock()
	a.maxTurns = n
}

// SetCWD sets the working directory passed to extension-built prompts.
func (a *Agent) SetCWD(dir string) {
	a.cwd = dir
}

// SetPromptCustom stores the user-supplied custom prompt from config.
func (a *Agent) SetPromptCustom(s string) {
	a.tpMu.Lock()
	defer a.tpMu.Unlock()
	a.promptCustom = s
}

// SetAgentName names the secondary agent home this agent runs as. Empty = main: the
// prompt keeps the main agent's opening line.
func (a *Agent) SetAgentName(name string) {
	a.agentName = name
}

// AgentName returns the secondary agent home's folder name, or empty for main.
func (a *Agent) AgentName() string {
	return a.agentName
}

// PromptCustom returns the live custom prompt snapshot.
func (a *Agent) PromptCustom() string {
	a.tpMu.RLock()
	defer a.tpMu.RUnlock()
	return a.promptCustom
}

// MaxTurns returns the live per-run turn cap snapshot.
func (a *Agent) MaxTurns() int {
	a.tpMu.RLock()
	defer a.tpMu.RUnlock()
	return a.maxTurns
}

// SetPromptAppend stores extra prompts from --append-system-prompt.
func (a *Agent) SetPromptAppend(prompts []string) {
	a.promptAppend = prompts
}

// SetPromptContext stores the trust-gated AGENTS.md project context.
func (a *Agent) SetPromptContext(s string) {
	a.promptContext = s
}

// SetToolProviders installs additional tool providers (from extensions). The
// live-toggle path calls this mid-process; concurrent runs read it under the
// tpMu lock - the loop always receives a snapshot taken under the same lock.
func (a *Agent) SetToolProviders(tps []core.ToolProvider) {
	a.tpMu.Lock()
	defer a.tpMu.Unlock()
	a.toolProviders = tps
}

// RefreshToolProviders re-reads the tool set from the mounted Context the agent was.
func (a *Agent) RefreshToolProviders(ctx *Context) {
	a.tpMu.Lock()
	defer a.tpMu.Unlock()
	if !a.tpLive || ctx == nil {
		return
	}
	providers := make([]core.ToolProvider, len(ctx.ToolProviders))
	copy(providers, ctx.ToolProviders)
	a.toolProviders = providers
}

// toolUnion copies the registry union Run loops with. The copy is defensive: callers
// can never mutate the agent's underlying maps. The disabled fold is NOT applied here -
// the caller decides (Tools filters, ToolsWithDisabled ships the fold alongside).
func (a *Agent) toolUnion() map[string]core.Tool {
	a.tpMu.RLock()
	providers := liveProviders(a.moduleState, a.toolProviders)
	overrides := a.toolDescriptions
	a.tpMu.RUnlock()
	size := len(a.tools)
	for _, tp := range providers {
		if tp != nil {
			size += len(tp.Tools())
		}
	}
	tools := make(map[string]core.Tool, size)
	for name, t := range a.tools {
		tools[name] = t
	}
	for _, tp := range providers {
		if tp == nil {
			continue
		}
		for name, t := range tp.Tools() {
			if _, exists := tools[name]; !exists {
				tools[name] = t
			}
		}
	}
	return core.ApplyToolDescriptions(tools, overrides)
}

// Tools returns a snapshot of the agent's executable tool registry. The tools module's
// master cut is read here: while that module is off the registry serves nothing.
func (a *Agent) Tools() map[string]core.Tool {
	if !a.ToolsOffered() {
		return map[string]core.Tool{}
	}
	tools, disabled := a.ToolsWithDisabled()
	for n := range disabled {
		delete(tools, n)
	}
	return tools
}

// ToolsWithDisabled is the fold-aware management read. Tools stays the executable
// registry the loop and the bare GET /tools serve: the model must not see disabled
// tools. A module switched off owns no rows in either read; the tools master cut above
// empties the executable read alone. A tool whose gate module is off rides this read's
// fold too: the registry pane names why it is gone, and Tools subtracts it like any
// folded name.
func (a *Agent) ToolsWithDisabled() (tools map[string]core.Tool, disabled map[string]bool) {
	a.tpMu.RLock()
	fold := a.disabledTools
	src := a.moduleState
	a.tpMu.RUnlock()
	tools = a.toolUnion()
	out := make(map[string]bool, len(fold))
	for n := range fold {
		out[n] = true
	}
	for n, t := range tools {
		if t.GatedBy != "" && moduleOff(src, t.GatedBy) {
			out[n] = true
		}
	}
	return tools, out
}

// SetMode installs the agent's mode (normal or one-tool). An empty value is normal.
func (a *Agent) SetMode(mode string) {
	a.tpMu.Lock()
	defer a.tpMu.Unlock()
	a.mode = ModeOrDefault(mode)
}

// Mode returns the agent's current mode.
func (a *Agent) Mode() string {
	a.tpMu.RLock()
	defer a.tpMu.RUnlock()
	if a.mode == "" {
		return ModeNormal
	}
	return a.mode
}

// SetActingMode installs the agent's mode of acting (act, explain-only or dry-run). An
// empty value is act, the behaviour every agent had before the setting existed.
func (a *Agent) SetActingMode(mode string) {
	a.tpMu.Lock()
	defer a.tpMu.Unlock()
	a.actingMode = ActingModeOrDefault(mode)
}

// ActingMode returns the agent's current mode of acting.
func (a *Agent) ActingMode() string {
	a.tpMu.RLock()
	defer a.tpMu.RUnlock()
	if a.actingMode == "" {
		return ActingAct
	}
	return a.actingMode
}

// SetSessionStore installs the store a run reads its session's recorded mode from.
func (a *Agent) SetSessionStore(st StoreProvider) {
	a.tpMu.Lock()
	defer a.tpMu.Unlock()
	a.store = st
}

// runMode resolves the mode for one run: a session's recorded mode wins, and a run
// with no session (or one recorded before modes existed) uses the agent's current mode.
func (a *Agent) runMode(ctx context.Context) string {
	mode := a.Mode()
	id := SessionIDFromContext(ctx)
	if id == "" {
		return mode
	}
	if recorded := a.sessionMode(ctx, id); recorded != "" {
		return recorded
	}
	return mode
}

// sessionMode reads the mode one session recorded at creation, empty when absent.
func (a *Agent) sessionMode(ctx context.Context, sessionID string) string {
	a.tpMu.RLock()
	st := a.store
	a.tpMu.RUnlock()
	if st == nil {
		if sink, ok := RunTurnSink(ctx).(*storeTurnSink); ok && sink != nil {
			st = sink.store
		}
	}
	if st == nil {
		return ""
	}
	reader, ok := st.(SessionModeStore)
	if !ok {
		return ""
	}
	mode, err := reader.SessionMode(ctx, sessionID)
	if err != nil {
		return ""
	}
	mode = strings.TrimSpace(mode)
	if !ValidMode(mode) {
		return ""
	}
	return mode
}

// SetDisabledTools installs the config.yaml disabled.tools opt-out.
func (a *Agent) SetDisabledTools(names []string) {
	a.tpMu.Lock()
	defer a.tpMu.Unlock()
	if len(names) == 0 {
		a.disabledTools = nil
		return
	}
	out := make(map[string]bool, len(names))
	for _, n := range names {
		out[n] = true
	}
	a.disabledTools = out
}

// SetModuleStateSource installs the live mount-state read the agent's master cuts consult.
// The source answers one module's state: mounted, and whether the catalog carries the module
// at all. A module the catalog does not carry has no switch and never cuts - removing a
// capsule from the build leaves the capability it charged intact. Nil = no toggle seam:
// every module reads as mounted, the boot posture.
func (a *Agent) SetModuleStateSource(src func(name string) (mounted, known bool)) {
	a.tpMu.Lock()
	defer a.tpMu.Unlock()
	a.moduleState = src
}

// ModuleToolProvider is a tool provider bound to the capsule that landed it. The mount
// surface wraps every capsule registration this way (static and runtime alike), so the
// offering side can name the module a tool set belongs to. A provider that carries no
// module is the host's own and never answers to a module switch.
type ModuleToolProvider interface {
	core.ToolProvider
	Module() string
}

// moduleOff reads one module's live state off the source captured under tpMu. A nil source
// (no toggle seam), the empty name and a module the catalog does not carry never cut:
// removing a capsule from the build leaves its capability intact.
func moduleOff(src func(name string) (mounted, known bool), name string) bool {
	if src == nil || name == "" {
		return false
	}
	mounted, known := src(name)
	return known && !mounted
}

// gatedToolNames answers the tools on this run's map whose gate module is switched off:
// name -> gate module. The loop turns a call on one of them into the gate's refusal instead
// of "unknown tool", so the answer names WHY the tool is gone.
func gatedToolNames(src func(name string) (mounted, known bool), tools map[string]core.Tool) map[string]string {
	if src == nil || len(tools) == 0 {
		return nil
	}
	var out map[string]string
	for name, t := range tools {
		if t.GatedBy != "" && moduleOff(src, t.GatedBy) {
			if out == nil {
				out = make(map[string]string)
			}
			out[name] = t.GatedBy
		}
	}
	return out
}

// providerOff reports whether the module that landed one provider is switched off.
func providerOff(src func(name string) (mounted, known bool), tp core.ToolProvider) bool {
	mp, ok := tp.(ModuleToolProvider)
	return ok && moduleOff(src, mp.Module())
}

// liveProviders drops the providers whose owning module is off, in registration order. The
// cut reads mount truth at the OFFERING boundary, never the snapshot: a switch flipped since
// the agent's last re-read cannot keep serving a tool the module no longer makes possible.
func liveProviders(src func(name string) (mounted, known bool), providers []core.ToolProvider) []core.ToolProvider {
	if src == nil {
		return providers // no toggle seam: every module reads as mounted
	}
	out := make([]core.ToolProvider, 0, len(providers))
	for _, tp := range providers {
		if tp == nil || providerOff(src, tp) {
			continue
		}
		out = append(out, tp)
	}
	return out
}

// liveInfos drops the inventory rows of switched-off modules: the prompt's offered verdict
// (ToolEnabled, HasTools) reads those rows, so a cut module cannot leave its tools looking
// offered to the model.
func liveInfos(src func(name string) (mounted, known bool), infos []core.ExtensionInfo) []core.ExtensionInfo {
	if src == nil || len(infos) == 0 {
		return infos // no toggle seam, or nothing to walk
	}
	out := make([]core.ExtensionInfo, 0, len(infos))
	for _, info := range infos {
		if moduleOff(src, info.Name) {
			continue
		}
		out = append(out, info)
	}
	return out
}

// moduleMounted answers one module's live mount state: false only when the catalog carries
// the module and it is not mounted.
func (a *Agent) moduleMounted(name string) bool {
	a.tpMu.RLock()
	src := a.moduleState
	a.tpMu.RUnlock()
	return !moduleOff(src, name)
}

// ToolsOffered reports whether the tools module is mounted. It is the master cut over tool
// OFFERING: while that module is off no tool from any module reaches the model, the
// executable registry serves nothing, and the loop's built-ins go dark with the rest. The
// per-module cut below rides the same read one rung down, and the per-tool fold
// (disabled.tools) stays the finer switch inside a module that is on.
func (a *Agent) ToolsOffered() bool { return a.moduleMounted("tools") }

// SetToolDescriptions installs the agent config's tool_descriptions map: name -> description
// overrides the loop applies to the manifest and the prompt's Tools section. Nil/empty =
// every tool speaks its registered text.
func (a *Agent) SetToolDescriptions(overrides map[string]string) {
	a.tpMu.Lock()
	defer a.tpMu.Unlock()
	if len(overrides) == 0 {
		a.toolDescriptions = nil
		return
	}
	out := make(map[string]string, len(overrides))
	for name, desc := range overrides {
		out[name] = desc
	}
	a.toolDescriptions = out
}

// SetApprovals installs the approval-gate seam snapshot. A nil value means the gate is
// absent (mode off or no module): the loop pays nothing.
func (a *Agent) SetApprovals(ap ApprovalProvider) {
	a.tpMu.Lock()
	defer a.tpMu.Unlock()
	a.approvals = ap
}

// RefreshApprovals re-reads the approval seam from the mounted Context the agent was.
func (a *Agent) RefreshApprovals(ctx *Context) {
	a.tpMu.Lock()
	defer a.tpMu.Unlock()
	if !a.tpLive || ctx == nil {
		return
	}
	a.approvals = bindNeed[ApprovalProvider](ctx, "approvals")
}

// RefreshDisabledTools re-reads the disable list from the mounted Context the agent was
// built from (NewFromContext): the host updates ctx.DisabledTools on every registry
// toggle, and a serving surface that re-reads after every successful toggle
// (core.LiveSeams, the same law as RefreshToolProviders) never serves a tool the fold
// says is off.
func (a *Agent) RefreshDisabledTools(ctx *Context) {
	a.tpMu.Lock()
	defer a.tpMu.Unlock()
	if !a.tpLive || ctx == nil {
		return
	}
	a.disabledTools = nil
	if len(ctx.DisabledTools) > 0 {
		out := make(map[string]bool, len(ctx.DisabledTools))
		for _, n := range ctx.DisabledTools {
			out[n] = true
		}
		a.disabledTools = out
	}
}

// disabledToolList flattens the disable set for LoopOptions.
func disabledToolList(set map[string]bool) []string {
	if len(set) == 0 {
		return nil
	}
	names := make([]string, 0, len(set))
	for n := range set {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// SetPromptBuilder installs the prompt builder for system prompt assembly.
func (a *Agent) SetPromptBuilder(pb PromptBuilder) {
	a.promptBuilder = pb
}

// ExtensionInfos returns the metadata about loaded extensions, with the rows of modules the
// live switch has turned off dropped: a reader that lists or gates on this inventory never
// sees a capability the process no longer serves.
func (a *Agent) ExtensionInfos() []core.ExtensionInfo {
	a.tpMu.RLock()
	infos := a.extensionInfos
	src := a.moduleState
	a.tpMu.RUnlock()
	return liveInfos(src, infos)
}

// SetExtensionInfos sets the metadata about loaded extensions, used for prompt.
func (a *Agent) SetExtensionInfos(infos []core.ExtensionInfo) {
	a.tpMu.Lock()
	defer a.tpMu.Unlock()
	a.extensionInfos = infos
}

// RefreshExtensionInfos re-reads the extension metadata from the mounted Context, re-stamping
// every module-backed entry from its providers first: a capsule whose tool set is
// configuration (an mcp reload) is followed here, never left on a mount-time snapshot.
func (a *Agent) RefreshExtensionInfos(ctx *Context) {
	a.tpMu.Lock()
	defer a.tpMu.Unlock()
	if !a.tpLive || ctx == nil {
		return
	}
	// One locked read-modify-write over the Context's inventory: a mount or dismount
	// committing on the journal lane is never lost between the re-stamp's read and its
	// write-back, and no prompt build reads a half-rebuilt list.
	a.extensionInfos = ctx.UpdateInfos(func(infos []core.ExtensionInfo) []core.ExtensionInfo {
		return restampRuntimeInfos(infos, ctx.ToolProviders)
	})
}

// restampRuntimeInfos rewrites every module-backed entry's tool list from the providers
// bound to that module. Copy-on-write: a reader holding the previous inventory keeps a whole
// list, never a half-rebuilt one, and an unchanged set leaves the Context's slice untouched.
// A provider that serves nothing leaves its entry with an empty ToolList - the section renders
// no block for it, the fold an empty set means.
func restampRuntimeInfos(infos []core.ExtensionInfo, providers []core.ToolProvider) []core.ExtensionInfo {
	live := make(map[string][]core.ToolProvider, len(providers))
	for _, tp := range providers {
		if mv, ok := tp.(ModuleToolProvider); ok {
			live[mv.Module()] = append(live[mv.Module()], mv)
		}
	}
	if len(live) == 0 {
		return infos
	}
	out := make([]core.ExtensionInfo, len(infos))
	copy(out, infos)
	changed := false
	for i := range out {
		bound, ok := live[out[i].Name]
		if !ok {
			continue
		}
		list := mergeToolInfos(bound)
		if sameToolList(out[i].ToolList, list) {
			continue
		}
		out[i].ToolList = list
		out[i].Tools = len(list)
		changed = true
	}
	if !changed {
		return infos
	}
	return out
}

// mergeToolInfos stamps every provider bound to one module into one sorted list - the union
// the mount journal stamps, so a capsule that registers static and runtime tools keeps both.
func mergeToolInfos(providers []core.ToolProvider) []core.ToolInfo {
	var list []core.ToolInfo
	for _, tp := range providers {
		list = append(list, ToolInfos(tp.Tools())...)
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list
}

// sameToolList compares two stamped lists row by row. Both are sorted by name, so position is
// the key; the disable flag is a per-read fold and never lives on the stored list.
func sameToolList(a, b []core.ToolInfo) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Name != b[i].Name || a[i].Description != b[i].Description || !slices.Equal(a[i].Actions, b[i].Actions) {
			return false
		}
	}
	return true
}

// SetCaptioner installs the image captioner (agent/caption.go). Nil = images untouched.
func (a *Agent) SetCaptioner(c core.Captioner) {
	a.captioner = c
}

// SetLoopProvider installs a custom agent loop. A nil value clears
// the loop; Run will return an error if called without a loop set.
func (a *Agent) SetLoopProvider(loop LoopProvider) {
	a.loop = loop
}

// SetUserInput sets a channel for receiving user messages while the agent loop runs.
// One-shot mode (omega run) leaves it nil.
func (a *Agent) SetUserInput(ch chan string) {
	a.userInput = ch
}

// SetYieldLedger installs the pending-calls table. Nil = the harness is off:
// yield-class tools run loop-back (the degradation documented on
// LoopOptions.YieldLedger). A non-nil table also arms the navigation board
// (toolcalls.list/get/wait/cancel) over it - one board per ledger, shared by every run
// the host starts.
func (a *Agent) SetYieldLedger(l YieldLedger) {
	a.yieldLedger = l
	if l == nil {
		a.yieldBoard = nil
		return
	}
	a.yieldBoard = NewYieldBoard(l)
}

// YieldBoard returns the navigation board installed with the ledger, or nil.
func (a *Agent) YieldBoard() *YieldBoard { return a.yieldBoard }

// SetYieldWake installs the wake injector the dispatched executor hands a settled
// result to. Nil = the harness is off.
func (a *Agent) SetYieldWake(wake func(sessionID string, res core.YieldResult)) {
	a.yieldWake = wake
}

// SetYieldTimeout sets a dispatched call's wall-clock cap.
func (a *Agent) SetYieldTimeout(d time.Duration) {
	a.yieldTimeout = d
}

// SetLogger installs a logger for the agent loop. A nil value disables logging.
func (a *Agent) SetLogger(l LoggerProvider) {
	a.logger = l
}

// AgentOptions carries the host-level settings NewFromContext cannot get.
type AgentOptions struct {
	MaxTurns      int
	MaxToolOutput int
	PromptCustom  string
	PromptAppend  []string
	PromptContext string
	CWD           string
}

// NewFromContext creates a fully-wired Agent from a mounted Context.
func NewFromContext(ctx *Context, opts AgentOptions) *Agent {
	ag := NewAgent(bindNeed[Provider](ctx, "provider"), nil, opts.MaxTurns)
	ag.SetMode(ModeOrDefault(ctx.AgentMode))
	ag.SetActingMode(ActingModeOrDefault(ctx.AgentActingMode))
	ag.SetAgentName(ctx.AgentName)
	ag.SetToolProviders(ctx.ToolProviders)
	ag.SetDisabledTools(ctx.DisabledTools)
	ag.SetToolDescriptions(ctx.ToolDescriptions)
	ag.tpLive = true // the Context stays the source of truth: live toggles re-read it
	ag.SetLoopProvider(bindNeed[LoopProvider](ctx, "loop"))
	ag.SetPromptBuilder(bindNeed[PromptBuilder](ctx, "prompt"))
	ag.SetExtensionInfos(ctx.Inventory())
	ag.SetLogger(bindNeed[LoggerProvider](ctx, "logger"))
	ag.SetMaxToolOutput(opts.MaxToolOutput)
	// The tool-result limit rides the compactor's routed config, the one section the host
	// already fills from the compaction knobs. No compactor config = the limit stays off.
	if c, ok := ctx.Configs["compactor"].(CompactionConfig); ok {
		ag.SetMaxToolResultTokens(c.MaxToolResultTokens)
	}
	// The per-chat folder is the store's truth: a chat with no stored session answers
	// empty, and the loop then keeps its shortened result in the chat.
	if st := bindNeed[StoreProvider](ctx, "store"); st != nil {
		ag.SetSessionStore(st)
		if r, ok := st.(ChatFilesResolver); ok {
			ag.SetChatFilesResolver(r)
		}
	}
	ag.SetPromptCustom(opts.PromptCustom)
	ag.SetPromptAppend(opts.PromptAppend)
	ag.SetPromptContext(opts.PromptContext)
	ag.SetCWD(opts.CWD)
	ag.SetEventObserverSource(ctx.EventObservers)
	ag.SetSessionEventObserverSource(ctx.SessionEventObservers)
	ag.SetCompactionProvider(bindNeed[CompactionProvider](ctx, "compactor"))
	// The smart-approval seam: nil rides as nil.
	ag.SetApprovals(bindNeed[ApprovalProvider](ctx, "approvals"))
	if ctx.Captioner != nil {
		ag.SetCaptioner(ctx.Captioner)
	}
	return ag
}

// Provider returns the agent's base provider, so callers can derive per-run copies.
func (a *Agent) Provider() Provider {
	return a.provider
}

// ModelInfo returns the current model's metadata (context window).
func (a *Agent) ModelInfo() (core.ModelInfo, error) {
	return a.provider.ModelInfo()
}

// ModelName returns the name of the model the agent's provider serves.
func (a *Agent) ModelName() string {
	return a.provider.ModelName()
}

// ListModels returns the models available from the agent's provider.
func (a *Agent) ListModels() ([]string, error) {
	return a.provider.ListModels()
}

// ListModelEntries returns the provider's model list with capability flags.
func (a *Agent) ListModelEntries() ([]core.ModelEntry, error) {
	if lp, ok := a.provider.(ModelCapabilitiesProvider); ok {
		return lp.ListModelEntries()
	}
	names, err := a.provider.ListModels()
	if err != nil {
		return nil, err
	}
	entries := make([]core.ModelEntry, len(names))
	for i, name := range names {
		entries[i] = core.ModelEntry{Name: name}
	}
	return entries, nil
}

// Run executes the conversation loop and returns a channel of events. A non-nil tools
// map overrides the agent's registered tools for this run. Run affinity: each run
// drains its own events channel; loop state rides LoopOptions, so concurrent runs share
// no result plumbing.
func (a *Agent) Run(ctx context.Context, messages []core.Message, tools map[string]core.Tool) <-chan core.Event {
	return a.RunWithProvider(ctx, a.provider, messages, tools)
}

// RunWithProvider starts a run on the given provider.
func (a *Agent) RunWithProvider(ctx context.Context, provider Provider, messages []core.Message, tools map[string]core.Tool) <-chan core.Event {
	inner := make(chan core.Event)
	events := inner
	// Session attribution default: a run persisting into a session IS that session's run,
	// even when its host never wrapped WithSessionID - the http channel and the CLI loop
	// wrap it, but a cron fire (harness/cron agentTurn) and `omega run --session` set only
	// the turn sink. The context's session id is what the approval gate's evidence ledger
	// (and every other run-attributed record) reads; without this default its rows lose
	// the session exactly on the background origins. The store sink never exists without a
	// session id (NewStoreTurnSink turns an empty one away), and a host that already
	// wrapped one wins here.
	if SessionIDFromContext(ctx) == "" {
		if st, ok := RunTurnSink(ctx).(*storeTurnSink); ok {
			ctx = WithSessionID(ctx, st.sessionID)
		}
	}
	// The tool-result shape reaches the loop through the run context: the token limit and
	// the chat's folder are both per-run facts (a live limit change never rewrites a run
	// already started, and the folder is resolved for THIS session id).
	ctx = WithToolResultTokens(ctx, a.maxResultTokens)
	resolver := a.chatFiles
	if resolver == nil {
		// A host supply stands in for an absent store capsule; the turn sink still holds
		// the store the run writes through, so the folder rides it.
		if sink, ok := RunTurnSink(ctx).(*storeTurnSink); ok && sink.store != nil {
			if r, ok := sink.store.(ChatFilesResolver); ok {
				resolver = r
			}
		}
	}
	if resolver != nil {
		if id := SessionIDFromContext(ctx); id != "" {
			ctx = WithChatFilesDir(ctx, resolver.ChatFilesDir(id))
		}
	}
	// The tools module's master cut, read at the request boundary: with that module off the
	// run is toolless, so no merged provider tool or loop built-in reaches the provider and
	// the prompt fold names every tool. One decision, read where the tool set is assembled.
	if !a.ToolsOffered() {
		ctx = WithToolless(ctx)
	}
	mode := a.runMode(ctx)
	// The event spine: a snapshot of the registered observers forwards every event.
	// Inline, never buffered: a slow observer slows the run (the contract says cheap), but
	// an event can NEVER be delivered to the host before the observers saw it. The
	// session-attributed subscribers ride the same forward goroutine: the run's session id
	// is already settled above (the attribution default), so this is the one place a
	// consumer can learn WHICH conversation an event belongs to.
	obs := a.eventObservers()
	sessObs := a.sessionEventObservers()
	if len(obs) > 0 || len(sessObs) > 0 {
		forwarded := make(chan core.Event)
		events = forwarded
		sessionID := SessionIDFromContext(ctx)
		origin := core.RunOriginFromContext(ctx)
		go func() {
			defer close(forwarded)
			for e := range inner {
				for _, o := range obs {
					o(e)
				}
				for _, o := range sessObs {
					o(sessionID, origin, e)
				}
				forwarded <- e
			}
		}()
	}
	go func() {
		defer close(inner)
		if a.loop == nil {
			inner <- core.AgentEnd{Type: "agent_end", FinishReason: "error", Error: "no loop configured — mount the agent-loop plugin or call SetLoopProvider"}
			return
		}
		// Image captioning (vision_model knob): captioned copies go to the loop, the caller's
		// messages stay original.
		messages, err := a.applyCaptions(ctx, provider, messages)
		if err != nil {
			inner <- core.AgentEnd{Type: "agent_end", FinishReason: "error", Error: err.Error()}
			return
		}
		runTools := tools
		if runTools == nil {
			runTools = a.tools
		}
		// Per-run scope override: a session rooted in a workspace folder serves its CWD.
		runCWD, runPromptContext := a.cwd, a.promptContext
		if dir := core.RunWorkspace(ctx); dir != "" {
			runCWD = dir
		}
		if pc := core.RunPromptContext(ctx); pc != "" {
			runPromptContext = pc
		}
		a.tpMu.RLock()
		toolProviders := a.toolProviders
		disabledTools := a.disabledTools
		toolDescriptions := a.toolDescriptions
		approvals := a.approvals
		// maxTurns and the custom prompt are hot-apply knobs now - the run reads them under
		// the same lock the settings save writes them through, never racy.
		maxTurns := a.maxTurns
		promptCustom := a.promptCustom
		soulText, _ := SoulTextFor(a.agentName)
		yieldLedger := a.yieldLedger
		yieldBoard := a.yieldBoard
		yieldWake := a.yieldWake
		// The inventory snapshot rides the same read: a live re-read (a reload, a toggle)
		// swaps it whole under the write side of this lock.
		extensionInfos := a.extensionInfos
		moduleState := a.moduleState
		a.tpMu.RUnlock()
		// The per-module cut at the request boundary: a module switched off offers neither its
		// tools nor its inventory row, whatever the agent's last re-read saw. The tools
		// master cut above empties the whole block; this one empties one module's share.
		toolProviders = liveProviders(moduleState, toolProviders)
		extensionInfos = liveInfos(moduleState, extensionInfos)
		// The gate cut: a tool whose GatedBy module is off is off the wire - out of the
		// model's tool block and marked folded for the prompt, while the gate map keeps the
		// refusal text for a call that names one.
		gatedTools := gatedToolNames(moduleState, runTools)
		if len(gatedTools) > 0 {
			cut := make(map[string]core.Tool, len(runTools))
			for n, t := range runTools {
				if _, gated := gatedTools[n]; !gated {
					cut[n] = t
				}
			}
			runTools = cut
		}
		// Provider-landed tools are not on runTools yet: the loop re-reads the same live
		// state on its finished set, so a tool a ToolProvider lands is cut there too.
		gateOff := func(name string) bool { return moduleOff(moduleState, name) }
		disabledList := disabledToolList(disabledTools)
		for name := range gatedTools {
			disabledList = append(disabledList, name)
		}
		// The navigation surface: the loop's own built-ins over the ledger it runs. Their
		// schemas ride the tools[] block like any capsule's, so the model can call them
		// without a prompt of their own; the Tools section gains one row naming the domain.
		if yieldBoard != nil {
			merged := make(map[string]core.Tool, len(runTools)+4)
			for name, tool := range runTools {
				merged[name] = tool
			}
			for name, tool := range yieldBoard.Tools() {
				merged[name] = tool
			}
			runTools = merged
			infos := make([]core.ExtensionInfo, 0, len(extensionInfos)+1)
			infos = append(infos, extensionInfos...)
			infos = append(infos, core.ExtensionInfo{
				Name:        "toolcalls",
				Description: "background tool calls: list, get, wait, cancel",
				Tools:       4,
				ToolList:    yieldBoard.ToolInfos(),
			})
			extensionInfos = infos
		}
		a.loop.Run(ctx, LoopOptions{
			Provider:           provider,
			Messages:           messages,
			Tools:              runTools,
			Mode:               mode,
			ActingMode:         a.ActingMode(),
			Captioner:          a.captioner,
			ToolProviders:      toolProviders,
			DisabledTools:      disabledList,
			GatedTools:         gatedTools,
			GateOff:            gateOff,
			ToolDescriptions:   toolDescriptions,
			CompactionProvider: a.compactor,
			PromptBuilder:      a.promptBuilder,
			// The registry entry's disable flag rides the prompt build: the Tools section lists
			// what the model can actually call, never a tool the fold switched off.
			ExtensionInfos: core.StampDisabledTools(extensionInfos, disabledList),
			MaxTurns:       maxTurns,
			MaxToolOutput:  a.maxToolOutput,
			CWD:            runCWD,
			PromptCustom:   promptCustom,
			SoulText:       soulText,
			PromptAppend:   a.promptAppend,
			PromptContext:  runPromptContext,
			AgentName:      a.agentName,
			Events:         inner,
			UserInput:      a.userInput,
			Approvals:      approvals,
			Logger:         a.logger,
			YieldLedger:    yieldLedger,
			YieldBoard:     yieldBoard,
			YieldWake:      yieldWake,
			YieldTimeout:   a.yieldTimeout,
			Stop:           core.RunStopFrom(ctx),
			// The host's live-turn input queue (the http channel's steer rows). Absent = the
			// run takes no mid-turn message, exactly like a one-shot host.
			Steer: SteerFeedFromContext(ctx),
			// The saved wire a restart left unanswered (the resume lane, agent/resume.go).
			ResumeCalls: ResumeCallsFromContext(ctx),
		})
	}()
	return events
}
