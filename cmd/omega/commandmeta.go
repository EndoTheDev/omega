package main

// commandmeta.go: the built-in commands as data, the one place their help and their
// `--json` answer come from. Each record carries the one-line description, its usage, ONE
// example and its verbs; help renders from the record and nothing else. This table is
// also where a later per-agent feature switch lands: one check over the record, before
// the handler runs, instead of one check per command.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// builtinCommands is the whole built-in command set. `run`'s switch, the global help and
// `omega <command> --help` all read it, and TestEveryBuiltinSwitchCaseHasADoc keeps the
// switch and the table from drifting apart.
var builtinCommands = []agent.CommandDoc{
	{
		Name:    "setup",
		Summary: "write the first config (provider, model, api key)",
		Usage:   []string{"omega setup"},
		Example: "omega setup",
		Notes: []string{
			"The wizard writes <home>/config/config.yaml: provider, model and api key.",
			"It is interactive - run it at a terminal; --json answers a refusal for that",
			"reason. An existing config is never overwritten without a y answer.",
		},
	},
	{
		Name:    "serve",
		Summary: "start the HTTP server (SSE streaming; serves the webui)",
		Usage:   []string{"omega serve [--config <path>]"},
		Example: "omega serve",
		Notes: []string{
			"Binds loopback only by default; server.bind is the opt-in for a wider bind.",
			"A running serve is a snapshot of its build: a rebuilt binary needs a restart.",
		},
	},
	{
		Name:    "desktop",
		Summary: "open the desktop window over the home's agent (starts one; windowless double-clicks land here)",
		Usage:   []string{"omega desktop", "omega desktop --headless-health"},
		Example: "omega desktop",
		Notes: []string{
			"--headless-health boots the runtime, prints the /health body and exits (the",
			"release-gate probe). A home with no config opens the setup wizard first.",
		},
	},
	{
		Name:    "run",
		Summary: "run one prompt to stdout, or one task as a named agent",
		Usage:   []string{"omega run <prompt> [flags]", "omega run <task> <agent> [<id>] [flags]"},
		Example: `omega run "summarize the open cards" vera`,
		Notes: []string{
			"--session <id> persists the run into an existing session (the wake contract).",
			"A run without --session or a named agent persists nothing.",
			"The last word is an agent name when it names a configured agent (`omega agents",
			"list`); without one the whole argument list is the prompt, as before. An agent",
			"run is a helper: its chat is saved, its session id rides the answer (stderr in",
			"the plain answer, the session field with --json), and a word after the agent",
			"is the id a follow-up continues. An agent run names the agent on stderr and",
			"keeps the tail of a long answer: its last 40 lines.",
		},
	},
	{
		Name:    "export",
		Summary: "export a session as JSONL",
		Usage:   []string{"omega export <session-id-or-label> [output-path]"},
		Example: "omega export daily-notes chat.jsonl",
		Notes: []string{
			"output-path '-' writes to stdout; the default is <session>.jsonl.",
		},
	},
	{
		Name:    "insights",
		Summary: "show session usage analytics (default: 30 days)",
		Usage:   []string{"omega insights [--days N]"},
		Example: "omega insights --days 7",
	},
	{
		Name:    "agents",
		Summary: "list agents; `omega agents create <name>` scaffolds one",
		Usage:   []string{"omega agents [list]", "omega agents create <name> [description]"},
		Example: `omega agents create reviewer "reviews incoming cards"`,
		Verbs: []agent.VerbDoc{
			{Name: "list", Summary: "every agent home with model, skill and memory counts", Usage: "omega agents list", Example: "omega agents list"},
			{Name: "create", Summary: "scaffold a new agent directory", Usage: "omega agents create <name> [description]", Example: `omega agents create reviewer "reviews incoming cards"`},
		},
	},
	{
		Name:    "tools",
		Summary: "list wire tools; `omega tools disable <name>` takes one off the model",
		Usage:   []string{"omega tools [list]", "omega tools enable <name>", "omega tools disable <name>"},
		Example: "omega tools disable terminal.run",
		Verbs: []agent.VerbDoc{
			{Name: "list", Summary: "every tool with its state, extension and description", Usage: "omega tools list", Example: "omega tools list"},
			{Name: "enable", Summary: "put the tool back on the wire", Usage: "omega tools enable <name>", Example: "omega tools enable terminal.run"},
			{Name: "disable", Summary: "take the tool off the wire", Usage: "omega tools disable <name>", Example: "omega tools disable terminal.run"},
		},
		Notes: []string{
			"The state lives in config.yaml's disabled.tools fold - the same key the",
			"settings tab writes, so the terminal and the tab never disagree.",
		},
	},
	{
		Name:    "settings",
		Summary: "read config knobs (all, or one dotted key)",
		Usage:   []string{"omega settings [get [<key>]]", "omega settings set <key> <value>"},
		Example: "omega settings get provider.model_name",
		Verbs: []agent.VerbDoc{
			{Name: "get", Summary: "every knob, or one knob's value", Usage: "omega settings get [<key>]", Example: "omega settings get server.port"},
			{Name: "set", Summary: "write one knob through the settings seam", Usage: "omega settings set <key> <value>", Example: "omega settings set server.port 8099"},
		},
		Notes: []string{
			"Keys are the dotted yaml paths the webui settings pane uses",
			"(provider.model_name, server.port, compaction.enabled, ...).",
			"Values: true/false (yes/no, on/off) for a toggle, a number for a number, a",
			"JSON array for provider.instances, text otherwise. A write validates exactly",
			"like a pane save; server.bind stays config.yaml's door, and so does a stored",
			"instance's host and secret. A refusal writes nothing.",
		},
	},
	{
		Name:    "update",
		Summary: "report N versions behind + prompt y/N; nothing installs without an explicit y (or --yes)",
		Usage:   []string{"omega update [flags]"},
		Example: "omega update --nightly",
		Notes: []string{
			"--nightly             nightly channel: newest prerelease tag",
			"--allow-downgrade     permit installing a lower version",
			"--yes                 auto-accept the install prompt",
			"--rollback            same as omega rollback",
		},
	},
	{
		Name:    "rollback",
		Summary: "same as omega update --rollback",
		Usage:   []string{"omega rollback [--force]"},
		Example: "omega rollback",
		Notes:   []string{"--force skips the busy check where the swap allows it."},
	},
	{
		Name:    "health",
		Summary: "check the server at the configured port",
		Usage:   []string{"omega health [--config <path>]"},
		Example: "omega health",
		Notes:   []string{"OMEGA_HEALTH_HOST names the host to probe (default localhost)."},
	},
	{
		Name:    "doctor",
		Summary: "check what omega needs and say what is missing, with the way to fix it",
		Usage:   []string{"omega doctor [--config <path>]"},
		Example: "omega doctor",
		Notes: []string{
			"Each line is found, missing or old; a line that is not found says how to fix",
			"it. Exit 0 when every check is found, 1 otherwise. It changes nothing and",
			"sends one short request to the version service.",
		},
	},
	{
		Name:    "ps",
		Summary: "list everything omega runs: background shells, helper agents, scheduled jobs",
		Usage:   []string{"omega ps"},
		Example: "omega ps --json",
		Notes: []string{
			"Each row carries id, kind, age and the log file; an item with no log prints",
			"\"(no log)\". --json answers the same rows in one object.",
		},
	},
	{
		Name:    "stop",
		Summary: "stop one running item by its id (omega ps lists the ids)",
		Usage:   []string{"omega stop <id>"},
		Example: "omega stop sh-1734300000-1",
		Notes: []string{
			"A shell is killed (TERM, then KILL after the grace), a helper agent's child is",
			"ended, and a scheduled job's fire in flight is cancelled - its schedule stays.",
		},
	},
	{
		Name:    "chat",
		Summary: "start the interactive CLI loop (the legacy alias for a bare `omega`)",
		Usage:   []string{"omega chat [--config <path>]"},
		Example: "omega chat",
		Notes: []string{
			"The bare `omega` starts the same loop. The session owns stdout, so --json",
			"answers a refusal: use `omega run --json` for one structured answer.",
		},
	},
}

// moduleCommandNames is every command name a capsule may own. It is the offline half of
// the module command set: the mounted registry is the online half, and
// TestModuleCommandNamesCoverTheRegistry holds the two together both ways. A name here
// whose capsule is switched off answers "not available", never a folder; a capsule's
// removal prunes its name here, and that test fails until it does.
var moduleCommandNames = []string{"crons", "curator", "kanban", "mcp", "memory", "skills"}

// appFeature is one feature of the app and the command that reaches it. The list is data
// so more than one reader can hold the same truth: the every-feature-has-a-command test
// today, and later the per-agent feature switch and the generated skill.
type appFeature struct {
	Name    string
	Command string // empty: the feature has no command yet, and the test names why
}

// appFeatures is every feature a person reaches from the app, with the command that
// reaches it. A feature with no Command is a named exception in feature_commands_test.go;
// adding a line here without a command fails that test.
var appFeatures = []appFeature{
	{Name: "memory", Command: "memory"},
	{Name: "mcp servers", Command: "mcp"},
	{Name: "the board", Command: "kanban"},
	{Name: "skills", Command: "skills"},
	{Name: "scheduled jobs", Command: "crons"},
	{Name: "agents", Command: "agents"},
	{Name: "settings", Command: "settings"},
	{Name: "run", Command: "run"},
	{Name: "update", Command: "update"},
	{Name: "export", Command: "export"},
	{Name: "insights", Command: "insights"},
	{Name: "health", Command: "health"},
	{Name: "web"},
	{Name: "chat search"},
}

func init() {
	agent.SetKnownFeatures(featureNames())
}

// featureNames lists the feature names of appFeatures in table order.
func featureNames() []string {
	out := make([]string, 0, len(appFeatures))
	for _, f := range appFeatures {
		out = append(out, f.Name)
	}
	return out
}

// featureForCommand answers the feature whose command is command.
func featureForCommand(command string) (appFeature, bool) {
	for _, f := range appFeatures {
		if f.Command != "" && f.Command == command {
			return f, true
		}
	}
	return appFeature{}, false
}

// featureForModule answers the feature that owns a capsule's module name. The cron
// capsule's module is "cron" while its command is "crons"; the rest match by command.
func featureForModule(module string) (appFeature, bool) {
	if module == "" {
		return appFeature{}, false
	}
	for _, f := range appFeatures {
		if f.Command == module || (f.Name == module && f.Command != "") {
			return f, true
		}
	}
	if module == "cron" {
		return featureForCommand("crons")
	}
	if f, ok := featureByName("web"); ok && module == "web" {
		return f, true
	}
	return appFeature{}, false
}

// featureByName answers one feature by its list name.
func featureByName(name string) (appFeature, bool) {
	for _, f := range appFeatures {
		if f.Name == name {
			return f, true
		}
	}
	return appFeature{}, false
}

// featureTools maps each tool-backed feature to the built-in tool names that belong to
// it. The weak level of the switch reads this map: the feature is off when every one of
// its tools is disabled in settings.
var featureTools = map[string][]string{
	"memory":    {"memory.add", "memory.replace", "memory.remove", "memory.batch"},
	"the board": {"kanban.list", "kanban.create", "kanban.update", "kanban.complete", "kanban.comment", "kanban.delete", "kanban.batch"},
	"skills":    {"skills.read", "skills.write", "skills.update", "skills.curate"},
	"web":       {"web.search", "web.fetch"},
}

// featureModuleName answers the capsule module that backs a feature's command.
func featureModuleName(f appFeature) string {
	if f.Command == "crons" {
		return "cron"
	}
	if f.Command != "" {
		return f.Command
	}
	if f.Name == "web" {
		return "web"
	}
	return ""
}

// featureSwitches resolves the three switch levels for one config: the settings file,
// the agent's own switches, and the single tools.
func featureSwitches(cfg Config) agent.FeatureSwitches {
	host := map[string]bool{}
	for _, name := range cfg.Disabled.Features {
		host[name] = false
	}
	for _, f := range appFeatures {
		module := featureModuleName(f)
		if module != "" && slices.Contains(cfg.Disabled.Modules, module) {
			host[f.Name] = false
		}
	}
	agentLevel := map[string]bool{}
	source := cfg.Switches
	if cfg.agentName != "" {
		source = cfg.agentSwitches
	}
	for feature, on := range source {
		agentLevel[feature] = on
	}
	toolsLevel := map[string]bool{}
	for feature, names := range featureTools {
		if len(names) == 0 {
			continue
		}
		allOff := true
		for _, name := range names {
			if !slices.Contains(cfg.Disabled.Tools, name) {
				allOff = false
				break
			}
		}
		toolsLevel[feature] = !allOff
	}
	return agent.FeatureSwitches{Host: host, Agent: agentLevel, Tools: toolsLevel}
}

// commandEnabled reports whether a command is available for the running agent: the one
// predicate the CLI gate, the help renderer and the generated command skill read. A
// command that names no feature is always available.
func commandEnabled(cfg Config, command string) bool {
	f, ok := featureForCommand(command)
	if !ok {
		return true
	}
	return featureSwitches(cfg).Enabled(f.Name)
}

// featureOffRefusal is the clear refusal for a command whose feature is off.
func featureOffRefusal(command string) error {
	f, ok := featureForCommand(command)
	if ok {
		return usageRefusal(fmt.Errorf("%s is not available: the %q feature is switched off for this agent", command, f.Name))
	}
	return usageRefusal(fmt.Errorf("%s is not available", command))
}

// gateCommand refuses a command whose feature is off before its handler runs. A
// capsule command switched off in settings keeps the settings message.
func gateCommand(cfg Config, command string) error {
	if commandEnabled(cfg, command) {
		return nil
	}
	f, _ := featureForCommand(command)
	if slices.Contains(cfg.Disabled.Modules, featureModuleName(f)) && isModuleCommandName(command) {
		return switchedOffCommand(command)
	}
	return featureOffRefusal(command)
}

// gateCommandFromArgs resolves the config for this invocation and gates the command.
func gateCommandFromArgs(args []string, command string) error {
	if _, ok := featureForCommand(command); !ok {
		return nil
	}
	cfg, err := LoadConfig(resolveConfigPath(parseConfigFlag(args)))
	if err != nil {
		return nil // a config that does not load fails later, with its own error
	}
	if err := resolveHomePaths(&cfg); err != nil {
		return nil
	}
	if name := resolveAgentName(); name != "" {
		if err := ApplyAgentLayer(&cfg, omegaHome(), name); err != nil {
			return nil // a broken layer fails on the command's own path, with its own error
		}
	}
	return gateCommand(cfg, command)
}

// gateModuleRoutes wraps every capsule route whose feature is off for this config: the
// request is refused before the capsule handler runs.
func gateModuleRoutes(cfg Config, ctx *core.Context) {
	if ctx == nil {
		return
	}
	switches := featureSwitches(cfg)
	for i := range ctx.ModuleRoutes {
		rt := &ctx.ModuleRoutes[i]
		f, ok := featureForModule(rt.Module)
		if !ok || switches.Enabled(f.Name) {
			continue
		}
		message := fmt.Sprintf("the %q feature is switched off for this agent", f.Name)
		rt.Handler = func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
		}
	}
}

// gateModuleCommands withdraws every capsule slash command whose feature is off for this
// config and refuses the handler call for it. The loop's dispatch and its /help listing
// read ctx.Commands, so an off feature's command is unavailable there too, not only on
// the command line.
func gateModuleCommands(cfg Config, ctx *core.Context) {
	if ctx == nil {
		return
	}
	switches := featureSwitches(cfg)
	off := map[string]string{}
	for _, info := range ctx.Inventory() {
		f, ok := featureForModule(info.Name)
		if !ok || switches.Enabled(f.Name) {
			continue
		}
		for _, name := range info.CommandNames {
			off[name] = f.Name
		}
	}
	if len(off) == 0 {
		return
	}
	kept := make([]core.ExtensionCommand, 0, len(ctx.Commands))
	for _, c := range ctx.Commands {
		if _, isOff := off[c.Name]; isOff {
			continue
		}
		kept = append(kept, c)
	}
	ctx.Commands = kept
	prev := ctx.CommandHandler
	ctx.CommandHandler = func(c context.Context, name, args string) (core.CommandResult, error) {
		if feature, isOff := off[name]; isOff {
			return core.CommandResult{}, fmt.Errorf("%s is not available: the %q feature is switched off for this agent",
				strings.TrimPrefix(name, "/"), feature)
		}
		if prev == nil {
			return core.CommandResult{}, core.CommandMiss(name)
		}
		return prev(c, name, args)
	}
}

// helpHead is the part of the global help that is not a command line.
const helpHead = `omega - a Go event-stream agent (Pi/Tau port)

Usage:
  omega                 interactive CLI loop (first run: walks you through setup)
  omega <path>          start the loop in <path> (chdir first)
`

// helpTail is the flag reference; it names no command.
const helpTail = `
Flags:
  --config <path>       config file (default: <home>/config.yaml, or <home>/config/config.yaml)
  --append-system-prompt <text>   append to system prompt (repeatable)
  --approve             trust the current project's AGENTS.md
  --no-approve          skip the current project's AGENTS.md
  --json                one JSON answer instead of a table or a line of text
  --version, -v         print version
  --help, -h            show this help

Update flags:
  --nightly             nightly channel: newest prerelease tag
  --allow-downgrade     permit installing a lower version (a stale mirror must never quietly revert a box)
  --yes                 auto-accept the install prompt (a non-tty stdin or EOF always declines a bare update)
`

// helpLineWidth is the width a rendered help line may not pass. help_test pins it, and
// the index uses it to decide when a row keeps the summary column.
const helpLineWidth = 118

// helpSummaryCol is the column the command index starts a summary at. A row whose padded
// summary would pass the width keeps a single gap instead, which is why the longest
// entries sit flush.
const helpSummaryCol = 32

// helpText is the global help: the fixed head, one line per built-in read from the
// table, the flag reference, and (appended by printHelp) the mounted module commands.
// Module names never appear here: that list is registry introspection.
var helpText = renderGlobalHelp()

// renderGlobalHelp is the global help: the fixed head, one line per built-in read from
// the table, the flag reference, and (appended by printHelp) the mounted module commands.
func renderGlobalHelp() string {
	return renderGlobalHelpFor(DefaultConfig())
}

// renderGlobalHelpFor renders the global help with the commands whose feature is off
// omitted: a command that is unavailable is not listed.
func renderGlobalHelpFor(cfg Config) string {
	var b strings.Builder
	b.WriteString(helpHead)
	for _, d := range builtinCommands {
		if !commandEnabled(cfg, d.Name) {
			continue
		}
		line := "  " + d.Usage[0]
		gap := "  "
		if w := utf8.RuneCountInString(line); w < helpSummaryCol {
			gap = strings.Repeat(" ", helpSummaryCol-w)
		}
		if utf8.RuneCountInString(line+gap+d.Summary) > helpLineWidth {
			gap = "  "
		}
		b.WriteString(line + gap + d.Summary + "\n")
	}
	b.WriteString(helpTail)
	return b.String()
}

// builtinDoc returns the record of a built-in command.
func builtinDoc(name string) (agent.CommandDoc, bool) {
	for _, d := range builtinCommands {
		if d.Name == name {
			return d, true
		}
	}
	return agent.CommandDoc{}, false
}

// builtinHelp is the rendered help of a built-in command. A name that is absent renders
// nothing: TestTheWalkerFindsEveryCommand keeps the table honest, and a helper shared by
// four commands must not panic a terminal over a table edit.
func builtinHelp(name string) string {
	if doc, ok := builtinDoc(name); ok {
		return doc.HelpText()
	}
	return ""
}

// helpTokenIndex returns the index of a help token in args, or -1. The token is a flag
// only: `help` is a verb of the capsule CLIs and of settings/agents, never a root word,
// so a prompt that reads "help" is still a prompt.
func helpTokenIndex(args []string) int {
	for i, a := range args {
		if a == "--help" || a == "-h" {
			return i
		}
	}
	return -1
}

// printCommandHelp answers the help request in argv for a built-in command: the verb's
// help when the argv names one, the command's own help otherwise. It reports whether it
// answered, so run can fall through to the dispatch.
func printCommandHelp(sub string, rest []string) bool {
	doc, ok := builtinDoc(sub)
	if !ok {
		return false
	}
	for _, a := range rest {
		if strings.HasPrefix(a, "-") {
			continue
		}
		if v, found := doc.FindVerb(a); found {
			fmt.Print(doc.VerbHelpText(v))
			return true
		}
		break
	}
	fmt.Print(doc.HelpText())
	return true
}

// isModuleCommandName reports whether word names a capsule command.
func isModuleCommandName(word string) bool {
	for _, n := range moduleCommandNames {
		if n == word {
			return true
		}
	}
	return false
}

// exitCodeError is an error that names the process exit code it must produce. main reads
// it, so a usage refusal answers 2 while a failed command stays 1.
type exitCodeError struct {
	err  error
	code int
}

func (e *exitCodeError) Error() string { return e.err.Error() }
func (e *exitCodeError) Unwrap() error { return e.err }
func (e *exitCodeError) ExitCode() int { return e.code }

// usageRefusal wraps err as a code-2 answer.
func usageRefusal(err error) error { return &exitCodeError{err: err, code: 2} }

// exitCodeOf answers the process exit code an error demands.
func exitCodeOf(err error) int {
	var coded interface{ ExitCode() int }
	if errors.As(err, &coded) {
		return coded.ExitCode()
	}
	return 1
}

// switchedOffCommand is the answer for a command whose capsule is disabled in settings:
// one line, code 2, and never a folder.
func switchedOffCommand(name string) error {
	return usageRefusal(fmt.Errorf("%s is not available: it is switched off in settings (disabled.modules)", name))
}

// unknownWord is the answer for a word that is neither a command nor a directory.
func unknownWord(word string) error {
	return usageRefusal(fmt.Errorf("%q is not a command or a directory - run `omega --help` for every command", word))
}

// jsonAnswer is this process's --json switch. run sets it once from the argv; a command
// reads it at the point where it would print, so the plain path stays byte-identical.
// It is process state for the same reason omegaVersion is: one CLI invocation prints
// exactly one answer.
var jsonAnswer bool

// emitJSON prints the one `--json` answer and hands err back unchanged, so the exit code
// stays the one the plain path would give.
func emitJSON(command string, result any, err error) error {
	return agent.AnswerJSON(os.Stdout, command, result, err)
}

// jsonGuard runs one command under the `--json` promise: exactly one answer object on
// stdout. A handler (or a capsule) that printed the answer itself keeps it; a handler that
// refused before reaching one gets the host's answer, ok false with the error; a handler
// with no record answer answers its captured text, so the family shape holds without
// inventing fields.
func jsonGuard(command string, fn func() error) error {
	if !jsonAnswer {
		return fn()
	}
	out, err := captureAnswerText(fn)
	if isAnswerObject(out) {
		fmt.Print(out)
		return err
	}
	if err != nil {
		return emitJSON(command, nil, err)
	}
	return emitJSON(command, struct {
		Text string `json:"text"`
	}{Text: out}, nil)
}

// isAnswerObject reports whether out already carries the one answer: a JSON object that
// names its command.
func isAnswerObject(out string) bool {
	var probe struct {
		Command *string `json:"command"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &probe); err != nil {
		return false
	}
	return probe.Command != nil
}

// captureAnswerText runs fn with stdout diverted to a temp file and returns what it wrote.
// A file, not a pipe: an answer can outgrow a pipe's buffer, and a pipe is only drained
// after the run.
func captureAnswerText(fn func() error) (string, error) {
	f, err := os.CreateTemp("", "omega-answer-")
	if err != nil {
		return "", err
	}
	name := f.Name()
	defer os.Remove(name)
	old := os.Stdout
	os.Stdout = f
	runErr := fn()
	os.Stdout = old
	if _, err := f.Seek(0, 0); err != nil {
		f.Close()
		return "", err
	}
	body, readErr := io.ReadAll(f)
	f.Close()
	if readErr != nil {
		return "", readErr
	}
	return string(body), runErr
}
