package main

// The CLI agent loop: bare `omega` is a plain readline-in, ANSI-out conversation. No
// alt screen, no panes, no mouse, no layout: the loop never owns the screen, and
// anything that needs one belongs in the webui (the regression guard is the law).

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/trust/verdict"
	"github.com/EndoTheDev/omega/llm"
)

// ANSI basics only - the loop law caps the palette here.
const (
	ansiReset  = "\x1b[0m"
	ansiBold   = "\x1b[1m"
	ansiDim    = "\x1b[2m"
	ansiRed    = "\x1b[31m"
	ansiGreen  = "\x1b[32m"
	ansiCyan   = "\x1b[36m"
	ansiYellow = "\x1b[33m"
)

// loopPersona is the loop's fixed setup-support voice. It shapes HOW the agent talks -
// patient, terminal-plain, setup-aware - but never carries the knowledge itself: what
// each setting means and how providers are configured belongs to the omega-dev skill,
// which the CLI loads via the skill port, not a duplicated file.
func loopPersona() string {
	return "You are omega's terminal companion and you act as tech support. " +
		"Many people reach you while setting omega up: walk them through " +
		"providers, the config.yaml keys, and what `omega setup` and " +
		"`omega serve` do, like a patient support rep. " +
		"Reply in short plain-text lines that survive a dumb terminal: " +
		"no markdown tables, no banners, no layout - the terminal scrolls like paper. " +
		"Point at `omega setup`, config.yaml.example, and `omega serve`'s webui when they help."
}

// cliLoop is the interactive loop state.
type cliLoop struct {
	ag       *agent.Agent
	pctx     *agent.Context
	store    agent.StoreProvider
	out      *bufio.Writer
	in       *bufio.Reader
	cfg      Config
	trust    trustFlags
	cwd      string
	ansi     bool
	storeOff bool

	sessionID string
	history   []core.Message
	queued    []string
	sig       <-chan os.Signal
	// cards receives the verdict hub's issued approval cards so the question appears in
	// this terminal (the person answers with y/n on the same busy-time line).
	cards chan core.QuestionPrompt
	// logger is the observability seam the interactive loop writes its compact lines to:
	// the same file the serving host writes, so both surfaces log the same four lines.
	logger agent.LoggerProvider
}

// cmdLoop is the loop entry (bare `omega` and the legacy `chat` alias). A home without
// config drops into the setup wizard first - the wizard is the gate, never an error you
// must decode.
func cmdLoop(configPath string, appendPrompts []string, trust trustFlags) error {
	cfgPath := resolveConfigPath(configPath)
	if cfgPath == "" {
		fmt.Println("omega: no config yet - running setup first")
		if err := runnableSetup(); err != nil {
			return err
		}
		s := setupSession{in: bufio.NewReader(os.Stdin), out: os.Stdout}
		if err := s.Run(); err != nil {
			return err
		}
		cfgPath = resolveConfigPath(configPath)
		if cfgPath == "" {
			return fmt.Errorf("setup wrote no config - check %s", omegaHome())
		}
	}
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		return fmt.Errorf("%s: %w - fix the config or run `omega setup`", cfgPath, err)
	}
	if err := resolveHomePaths(&cfg); err != nil {
		return err
	}
	llm.SetHTTPTimeout(cfg.HTTPTimeout)
	if name := resolveAgentName(); name != "" {
		if err := ApplyAgentLayer(&cfg, omegaHome(), name); err != nil {
			return fmt.Errorf("agent layer %s: %w", name, err)
		}
	}
	appendPrompts = append(appendPrompts, loopPersona())

	ag, store, logger, pctx, _, _, _, _, _, _, err := newAgent(cfg, configPath, appendPrompts, trust)
	if err != nil {
		return err
	}
	// The store module off leaves the seam nil; the loop keeps its own transcript, so
	// it runs on a memory store instead - the same unsaved chat the serving floor gives
	// an ephemeral session, never a write into a module the user switched off.
	storeOff := store == nil
	if storeOff {
		store, err = memorySupply()
		if err != nil {
			return err
		}
	}
	defer store.Close()
	if logger != nil {
		defer logger.Close()
	}

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)

	lo := &cliLoop{
		ag:       ag,
		pctx:     pctx,
		store:    store,
		storeOff: storeOff,
		out:      bufio.NewWriter(os.Stdout),
		in:       bufio.NewReader(os.Stdin),
		cfg:      cfg,
		trust:    trust,
		cwd:      cwd(),
		ansi:     loopColor(),
		sig:      sig,
		logger:   logger,
		cards:    make(chan core.QuestionPrompt, 8),
	}
	lo.watchApprovalCards()
	// One-shot mode blocks waiting for late subagent results; the loop is interactive and
	// never blocks, so carry the flag.
	ag.SetUserInput(make(chan string, 1))
	lo.banner()
	return lo.run()
}

// isCharDevice reports whether f is attached to a terminal rather than a pipe or a file.
func isCharDevice(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

// terminalAttached reports whether this loop has a keyboard and a screen: the fact the
// approval gate uses to ask a person a question here. A piped stdin or a redirected
// stdout means no terminal, so no question can be put to a person on this run.
func terminalAttached(in, out *os.File) bool {
	return isCharDevice(in) && isCharDevice(out)
}

// loopColor decides the ANSI question once.
func loopColor() bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	return isCharDevice(os.Stdout)
}

func (lo *cliLoop) banner() {
	if lo.storeOff {
		lo.printf("%sstore module is off - this chat is not saved%s\n\n", lo.s(ansiDim), lo.s(ansiReset))
	}
	lo.printf("%somega%s  %smodel %s%s\n\n",
		lo.s(ansiBold), lo.s(ansiReset), lo.s(ansiDim), lo.ag.ModelName(), lo.s(ansiReset))
	lo.printf("%sthe full app lives at %s - /help for command%s\n\n",
		lo.s(ansiDim), lo.webURL(), lo.s(ansiReset))
}

// webURL builds the webui URL from the resolved config.
func (lo *cliLoop) webURL() string {
	return fmt.Sprintf("http://localhost:%d/", lo.cfg.Server.Port)
}

// run is the input half. One stdin reader goroutine owns stdin for the whole session
// and feeds the `lines` channel; this loop is its only receiver - between runs it
// services the channel itself, mid-run the send drain does.
func (lo *cliLoop) run() error {
	sctx, scancel := context.WithCancel(context.Background())
	defer scancel()
	lines := lo.startStdinReader(sctx)
	for {
		lo.prompt()
		var line string
		select {
		case <-lo.sig:
			lo.printf("%s(Ctrl-C: exiting)%s\n", lo.s(ansiDim), lo.s(ansiReset))
			lo.printExitLine()
			return nil
		case l, ok := <-lines:
			if !ok {
				lo.printf("\n")
				lo.printExitLine()
				return nil
			}
			line = l
		}
		if line == "" {
			continue
		}
		for strings.HasSuffix(line, "\\") && !strings.HasSuffix(line, "\\\\") {
			nl, ok := <-lines
			if !ok {
				line = line[:len(line)-1]
				break
			}
			line = line[:len(line)-1] + " " + nl
		}
		if line == `"""` {
			line = lo.readMultiline(lines)
			if strings.TrimSpace(line) == "" {
				continue
			}
		}
		if strings.HasPrefix(line, "/") {
			stop := lo.dispatch(line)
			lo.out.Flush()
			if stop {
				lo.printExitLine()
				return nil
			}
			continue
		}
		if err := lo.send(line, lines); err != nil {
			lo.printf("%serror: %v%s\n", lo.s(ansiRed), err, lo.s(ansiReset))
			lo.out.Flush()
		}
		for len(lo.queued) > 0 {
			q := lo.queued[0]
			lo.queued = lo.queued[1:]
			lo.printf("%s%s%s\n", lo.s(ansiDim), q, lo.s(ansiReset))
			if strings.HasPrefix(q, "/") {
				if stop := lo.dispatch(q); stop {
					lo.printExitLine()
					return nil
				}
				continue
			}
			if err := lo.send(q, lines); err != nil {
				lo.printf("%serror: %v%s\n", lo.s(ansiRed), err, lo.s(ansiReset))
			}
		}
	}
}

// readMultiline collects a `"""` block until the closing `"""` line arrives.
func (lo *cliLoop) readMultiline(lines <-chan string) string {
	lo.printf("%s(multiline: finish with \"\"\" on its own line)%s\n", lo.s(ansiDim), lo.s(ansiReset))
	var block []string
	for {
		select {
		case <-lo.sig:
			return strings.Join(block, "\n")
		default:
		}
		l, ok := <-lines
		if !ok {
			break
		}
		if l == `"""` {
			break
		}
		block = append(block, l)
	}
	return strings.Join(block, "\n")
}

func (lo *cliLoop) prompt() {
	lo.printf("%s>%s ", lo.s(ansiBold), lo.s(ansiReset))
	lo.out.Flush()
}

func (lo *cliLoop) s(code string) string {
	if !lo.ansi {
		return ""
	}
	return code
}

func (lo *cliLoop) printf(format string, args ...any) {
	fmt.Fprintf(lo.out, format, args...)
}

// printExitLine is the motivated-into-webui door.
func (lo *cliLoop) printExitLine() {
	if lo.sessionID != "" {
		lo.printf("session saved: %s\n", lo.sessionID)
	}
	lo.printf("full app: %s\n", lo.webURL())
	lo.out.Flush()
}

// dispatch runs one slash command.
func (lo *cliLoop) dispatch(line string) bool {
	name, args := splitCommand(line)
	switch name {
	case "/exit", "/quit", "/q", "/bye":
		return true
	case "/help", "/?":
		lo.printHelp()
		return false
	case "/session":
		if err := lo.commandSession(args); err != nil {
			lo.printf("%s%s%s\n", lo.s(ansiRed), err.Error(), lo.s(ansiReset))
		}
		return false
	case "/workspace":
		if err := lo.commandWorkspace(args); err != nil {
			lo.printf("%s%s%s\n", lo.s(ansiRed), err.Error(), lo.s(ansiReset))
		}
		return false
	default:
		if err := lo.commandExtension(name, args); err != nil {
			lo.printf("%s%s%s\n", lo.s(ansiRed), err.Error(), lo.s(ansiReset))
		}
		return false
	}
}

func splitCommand(line string) (string, string) {
	fields := strings.SplitN(strings.TrimRight(line, " \t"), " ", 2)
	name := fields[0]
	rest := ""
	if len(fields) == 2 {
		rest = strings.TrimSpace(fields[1])
	}
	return name, rest
}

func (lo *cliLoop) printHelp() {
	lo.printf("commands:\n")
	lo.printf("  /exit      leave (also /quit, /q)\n")
	lo.printf("  /help      this list\n")
	lo.printf("  /session [id|new]   show, switch to, or start a session on disk\n")
	lo.printf("  /workspace [dir]    show, or change the working directory\n")
	lo.printf("  \"\"\"        multiline input block (closing \"\"\" submits)\n")
	for _, c := range lo.pctx.Commands {
		lo.printf("  %-9s %s\n", c.Name, c.Description)
	}
	lo.out.Flush()
}

// commandSession shows or switches the persisted session.
func (lo *cliLoop) commandSession(args string) error {
	if args == "" {
		if lo.sessionID == "" {
			lo.printf("no session yet - one is created on the first message\n")
			return nil
		}
		lo.printf("session: %s\n", lo.sessionID)
		return nil
	}
	if args == "new" {
		lo.sessionID = ""
		lo.history = nil
		lo.printf("fresh session - created on the next message\n")
		return nil
	}
	msgs, err := agent.SessionContext(context.Background(), lo.store, args)
	if err != nil {
		return fmt.Errorf("session %s: %w", args, err)
	}
	lo.sessionID = args
	lo.history = msgs
	lo.printf("session %s: %d messages loaded\n", args, len(msgs))
	return nil
}

// commandWorkspace shows or changes the loop's working directory.
func (lo *cliLoop) commandWorkspace(args string) error {
	if args == "" {
		lo.printf("workspace: %s\n", lo.cwd)
		return nil
	}
	if fi, err := os.Stat(args); err != nil || !fi.IsDir() {
		return fmt.Errorf("%s is not a directory", args)
	}
	abs, err := filepath.Abs(args)
	if err != nil {
		return err
	}
	lo.cwd = abs
	lo.ag.SetCWD(abs)
	lo.ag.SetPromptContext(trustGate(lo.pctx, abs, lo.trust, false))
	lo.printf("workspace: %s\n", lo.cwd)
	return nil
}

// commandExtension runs a module-owned command (provider, verdict, cron, logs,.).
func (lo *cliLoop) commandExtension(name, args string) error {
	known := false
	for _, c := range lo.pctx.Commands {
		if c.Name == name {
			known = true
			break
		}
	}
	if !known {
		return fmt.Errorf("%s is not a command - /help lists them", name)
	}
	// The invoking surface's session rides the dispatch, exactly like the HTTP palette's
	// does: a session-scoped command resolves it with core.CommandSession instead of
	// demanding the id in args, and the actions it declares can name this conversation.
	ctx := core.WithCommandSession(context.Background(), lo.sessionID)
	res, err := lo.pctx.CommandHandler(ctx, name, args)
	if err != nil {
		return err
	}
	if res.Text != "" {
		lo.printf("%s\n", res.Text)
	}
	for _, a := range res.Actions {
		if err := lo.hostAction(ctx, a); err != nil {
			return err
		}
	}
	lo.out.Flush()
	return nil
}

// hostAction executes one host action a command declared. The CLI loop owns a session and
// the mounted compactor, so `run_compact` runs the SAME compact the HTTP dispatch runs and
// prints the same line (agent.CompactSay); an action this surface cannot execute says so
// instead of vanishing: silence is the defect this path exists to fix.
func (lo *cliLoop) hostAction(ctx context.Context, a core.CmdAction) error {
	switch a.Type {
	case core.CmdRunCompact:
		// The count is measured once, here, and handed to the compact: the start line and
		// the done line quote the same conversation.
		base := lo.compactBefore()
		lo.printCompact(agent.CompactStartWords(base))
		// The compact's own words go through the same notifier the automatic arm uses, so
		// the terminal prints exactly what the log records.
		runCtx := agent.WithCompactNotice(ctx, lo.printCompact)
		out, err := agent.CompactSessionAt(runCtx, lo.store, nil, lo.compactor(), lo.sessionID, base)
		if err != nil {
			words := agent.CompactFailedWords(err)
			lo.printCompact(words)
			return nil
		}
		lo.printCompact(agent.CompactSay(out))
		if out.Compacted {
			// The loop sends its own history, so the boundary it just wrote only reaches
			// the next run when the in-memory context is rebuilt from the store.
			if err := lo.loadHistory(); err != nil {
				return fmt.Errorf("compacted, but reloading the context failed: %w", err)
			}
		}
		return nil
	}
	lo.printf("%s(%s: this surface has no executor - nothing ran)%s\n",
		lo.s(ansiDim), a.Type, lo.s(ansiReset))
	return nil
}

// printCompact is the terminal's one compact sink: the chat line on stdout and the log line
// in omega.log, both from the words the shared helper decided.
func (lo *cliLoop) printCompact(words agent.CompactWords) {
	if words.Text != "" {
		lo.printf("%s\n", words.Text)
	}
	if lo.logger != nil {
		lo.logger.Printf("%s", words.Log)
	}
	lo.out.Flush()
}

// compactBefore is the count a compact starts with: the newest provider-reported run on
// the loop's own context, else the text estimate (agent's one measure).
func (lo *cliLoop) compactBefore() int {
	return agent.ContextTokens(lo.history)
}

// compactor is the mounted compact face. The capsule owns the summarizer, the loop owns
// the session: the two meet at agent.CompactSessionAt, never at a second implementation.
func (lo *cliLoop) compactor() agent.ContextCompactor {
	if lo.pctx == nil {
		return nil
	}
	c, _ := lo.pctx.Services().Resolve("compactor").(agent.ContextCompactor)
	return c
}

// loadHistory refreshes the in-memory context from the store, honouring the session's
// compact blocks - the CLI sends this list itself, so a compact only takes effect when the
// derivation is applied here (the HTTP dispatch applies the same one per request).
func (lo *cliLoop) loadHistory() error {
	if lo.sessionID == "" {
		return nil
	}
	msgs, err := agent.SessionContext(context.Background(), lo.store, lo.sessionID)
	if err != nil {
		return err
	}
	lo.history = msgs
	return nil
}

// ensureSession creates the on-disk session before the first send.
func (lo *cliLoop) ensureSession() error {
	if lo.sessionID != "" {
		return nil
	}
	id, err := agent.NewSessionID()
	if err != nil {
		return err
	}
	if err := lo.store.CreateSession(context.Background(), id, "", ""); err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	lo.sessionID = id
	return nil
}

// send runs one user message through the loop, streaming the reply.
func (lo *cliLoop) send(text string, lines <-chan string) error {
	if err := lo.ensureSession(); err != nil {
		return err
	}
	userMsg := core.NewUser(text)
	lo.history = append(lo.history, userMsg)

	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runCtx = agent.WithSessionID(runCtx, lo.sessionID)
	runCtx = core.WithRunOrigin(runCtx, "interactive")
	// The terminal fact only when a terminal is really attached: a piped stdin or a
	// redirected stdout has no person to answer, so the gate refuses instead of asking.
	if terminalAttached(os.Stdin, os.Stdout) {
		runCtx = core.WithRunTerminal(runCtx)
	}
	runCtx = agent.WithTurnSink(runCtx, agent.NewStoreTurnSink(lo.store, lo.sessionID, ""))
	runCtx = agent.WithPersistInput(runCtx, []core.Message{userMsg})
	// The automatic compact speaks on this surface too: the terminal prints the same line
	// the log records.
	runCtx = agent.WithCompactNotice(runCtx, lo.printCompact)

	render := &loopRenderer{lo: lo}
	events := lo.ag.Run(runCtx, lo.history, nil)

	drain := true
	for drain {
		select {
		case ev, ok := <-events:
			if !ok {
				drain = false
				break
			}
			render.event(ev)
		case line, ok := <-lines:
			if !ok {
				lines = nil
				break
			}
			if !lo.answerPendingVerdict(line) {
				lo.queued = append(lo.queued, line)
				lo.printf("%s(queued: %s)%s\n", lo.s(ansiDim), line, lo.s(ansiReset))
			}
		case card := <-lo.cards:
			lo.printApprovalCard(card)
		case <-lo.sig:
			cancel()
			lo.printf("%s(cancelled)%s\n", lo.s(ansiDim), lo.s(ansiReset))
		}
	}
	cancel()
	// non-blocking drain of the reader's buffered leftovers: a verdict
	// card can outlive its blocking call, chat waits in the queue.
	for {
		select {
		case l, ok := <-lines:
			if !ok {
				lines = nil
				break
			}
			if !lo.answerPendingVerdict(l) {
				lo.queued = append(lo.queued, l)
			}
			continue
		default:
		}
		break
	}
	lo.out.Flush()

	// The turn is persisted; rebuild the in-memory context from the store so the next run
	// rides the session's compact boundary (and its summary) instead of a stale copy.
	if err := lo.loadHistory(); err != nil {
		lo.printf("%s(context reload failed: %v)%s\n", lo.s(ansiDim), err, lo.s(ansiReset))
	}
	return nil
}

// startStdinReader owns stdin for the whole session - exactly one reader goroutine, so
// no second goroutine ever races the bufio.
func (lo *cliLoop) startStdinReader(ctx context.Context) chan string {
	lines := make(chan string, 16)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			default:
			}
			line, rerr := lo.in.ReadString('\n')
			if rerr != nil {
				close(lines)
				return
			}
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				continue
			}
			select {
			case <-ctx.Done():
				return
			case lines <- line:
			}
		}
	}()
	return lines
}

// verdictSink is the CLI loop's own need face of the verdicts capsule - the key is
// data; the owner capsule never knows a loop exists.
type verdictSink interface {
	Pending(sessionID string) []core.QuestionPrompt
	Answer(sessionID, cardID string, v core.QuestionAnswer) (core.QuestionAnswer, error)
}

// cardIssuer is the verdicts capsule's issuance notification, the loop's local face.
type cardIssuer interface {
	OnCardRegistered(fn func(core.QuestionPrompt))
}

// watchApprovalCards registers the terminal's card listener once: an approval question
// is handed to the send loop and printed there, in this terminal, with its head, command
// and reason. A non-approval card is another surface's business.
func (lo *cliLoop) watchApprovalCards() {
	if lo.pctx == nil || lo.cards == nil {
		return
	}
	hub, ok := lo.pctx.Services().Resolve("verdicts").(cardIssuer)
	if !ok {
		return
	}
	hub.OnCardRegistered(func(card core.QuestionPrompt) {
		if card.Kind != core.QuestionKindApproval {
			return
		}
		select {
		case lo.cards <- card:
		default:
			if lo.logger != nil {
				lo.logger.Warnf("approval card dropped: terminal card queue full: %s", card.Title)
			}
		}
	})
}

// printApprovalCard puts one approval question in the terminal: the card's head (the
// agent's line or the no-line sentence), the command the person approves, the reason and
// the two answers they type. A card from before the command field, or one not about a
// tool call, prints its title alone as it always did.
func (lo *cliLoop) printApprovalCard(card core.QuestionPrompt) {
	lo.printf("\n%sapproval needed%s: %s\n", lo.s(ansiYellow), lo.s(ansiReset), card.Title)
	if card.Command != "" {
		lo.printf("%scommand%s: %s\n", lo.s(ansiDim), lo.s(ansiReset), card.Command)
	}
	lo.printf("%s%s%s\n%sanswer %sy%s to approve or %sn%s to deny%s\n> ",
		lo.s(ansiDim), card.Body, lo.s(ansiReset),
		lo.s(ansiBold), lo.s(ansiGreen), lo.s(ansiReset), lo.s(ansiRed), lo.s(ansiReset), lo.s(ansiReset))
	lo.out.Flush()
}

// answerPendingVerdict hands one busy-time line to the verdict module's inline. The
// named return is load-bearing for the purity law (scripts/nm-purity.sh): the scrubber
// deletes the module wire as one line and never deletes a host function, so the loop
// must still compile and answer false with the module gone - the plain `return
// verdict.AnswerInline(.)` shape strands a missing return.
func (lo *cliLoop) answerPendingVerdict(line string) (handled bool) {
	if lo.pctx == nil {
		return false
	}
	vp, ok := lo.pctx.Services().Resolve("verdicts").(verdictSink)
	if !ok {
		return false
	}
	handled = verdict.AnswerInline(vp, lo.sessionID, line, lo.printf)
	return handled
}

// loopRenderer turns the run's event stream into plain ANSI text.
type loopRenderer struct {
	lo        *cliLoop
	inText    bool
	inThink   bool
	toolNames map[string]string // tool_call_id -> tool name
}

func (r *loopRenderer) open(kind string) {
	if kind == "think" && !r.inThink {
		r.lo.printf("%s", r.lo.s(ansiDim))
		r.inThink = true
		r.inText = false
	}
}

func (r *loopRenderer) closeBlock() {
	if r.inThink {
		r.lo.printf("%s\n", r.lo.s(ansiReset))
		r.inThink = false
	}
	if r.inText {
		r.lo.printf("\n")
		r.inText = false
	}
}

func (r *loopRenderer) event(ev core.Event) {
	switch e := ev.(type) {
	case core.AgentStart:
	case core.StreamEvent:
		switch chunk := e.Event.(type) {
		case core.ThinkingChunk:
			r.open("think")
			r.lo.printf("%s", chunk.Content)
		case core.ResponseChunk:
			if r.inThink {
				r.lo.printf("%s\n", r.lo.s(ansiReset))
				r.inThink = false
			}
			r.inText = true
			r.lo.printf("%s", chunk.Content)
		case core.StreamEnd:
			if chunk.Error != "" {
				r.closeBlock()
				r.lo.printf("%s%s%s\n", r.lo.s(ansiRed), chunk.Error, r.lo.s(ansiReset))
			}
		case core.ToolCallEvent:
			r.closeBlock()
			tc := chunk.ToolCall
			if r.toolNames == nil {
				r.toolNames = map[string]string{}
			}
			r.toolNames[tc.ID] = tc.Name
			r.lo.printf("%s> %s%s%s %s%s%s\n",
				r.lo.s(ansiCyan), r.lo.s(ansiCyan), tc.Name, r.lo.s(ansiReset),
				r.lo.s(ansiDim), compactToolArgs(tc.Arguments), r.lo.s(ansiReset))
		}
	case core.ToolResultEvent:
		tail := "ok"
		color := r.lo.s(ansiGreen)
		if e.Message.IsError {
			tail = "error"
			color = r.lo.s(ansiRed)
		}
		name := r.toolNames[e.Message.ToolCallID]
		r.lo.printf("%s< %s%s%s (%d chars, %s)%s\n",
			r.lo.s(ansiDim), r.lo.s(ansiDim), name, r.lo.s(ansiReset),
			len(e.Message.Content), color+tail+r.lo.s(ansiReset)+r.lo.s(ansiDim), r.lo.s(ansiReset))
	case core.AgentEnd:
		r.closeBlock()
		if e.Error != "" {
			r.lo.printf("%serror: %s%s\n", r.lo.s(ansiRed), e.Error, r.lo.s(ansiReset))
		}
	}
	r.lo.out.Flush()
}

// compactToolArgs renders tool arguments as one short line.
func compactToolArgs(args map[string]any) string {
	if len(args) == 0 {
		return ""
	}
	var b strings.Builder
	first := true
	for _, k := range sortedKeys(args) {
		v := args[k]
		vs := ""
		switch t := v.(type) {
		case string:
			vs = t
		default:
			j, _ := json.Marshal(t)
			vs = string(j)
		}
		vs = strings.ReplaceAll(vs, "\n", " ")
		if len(vs) > 60 {
			vs = vs[:57] + "..."
		}
		if !first {
			b.WriteString(" ")
		}
		first = false
		if vs == "" {
			b.WriteString(k)
		} else {
			fmt.Fprintf(&b, "%s=%s", k, vs)
		}
	}
	return b.String()
}

func sortedKeys(m map[string]any) []string {
	return slices.Sorted(maps.Keys(m))
}
