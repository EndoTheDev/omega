// Command omega is the single binary entry point for the omega agent.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/loop"
	"github.com/EndoTheDev/omega/api"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/agents"
	browserModule "github.com/EndoTheDev/omega/harness/browser"
	"github.com/EndoTheDev/omega/harness/compactor"
	"github.com/EndoTheDev/omega/harness/cron"
	"github.com/EndoTheDev/omega/harness/datadir"
	"github.com/EndoTheDev/omega/harness/delegate"
	"github.com/EndoTheDev/omega/harness/developer"
	"github.com/EndoTheDev/omega/harness/files"
	kanbanModule "github.com/EndoTheDev/omega/harness/kanban"
	"github.com/EndoTheDev/omega/harness/mcp"
	"github.com/EndoTheDev/omega/harness/memory"
	"github.com/EndoTheDev/omega/harness/notifications"
	"github.com/EndoTheDev/omega/harness/observability"
	"github.com/EndoTheDev/omega/harness/prompt"
	"github.com/EndoTheDev/omega/harness/provider"
	"github.com/EndoTheDev/omega/harness/skills"
	"github.com/EndoTheDev/omega/harness/store"
	"github.com/EndoTheDev/omega/harness/terminal"
	"github.com/EndoTheDev/omega/harness/tools"
	"github.com/EndoTheDev/omega/harness/trust"
	"github.com/EndoTheDev/omega/harness/web"
	"github.com/EndoTheDev/omega/llm"
)

func main() {
	// First statement: a terminal launch must reclaim the caller's console before any
	// subcommand writes to it, and the bare-launch routing reads the same answer.
	attachCallerConsole()
	home := omegaHome()
	// Stray guard (finding C5): a home that IS a checkout root gets one visible warning.
	// Hint, never a block - home resolution is unchanged.
	exeDir := ""
	if exe, err := os.Executable(); err == nil {
		exeDir = filepath.Dir(exe)
	}
	printRepoHomeHint(home, exeDir)
	if bootstrapWanted(os.Args[1:]) {
		bootstrapHome(home)
	}
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "omega:", err)
		os.Exit(exitCodeOf(err))
	}
}

// bootstrapWanted reports whether this invocation may seed the home with the example
// configs. `omega doctor` answers what is missing without changing anything, so the
// seed stays off for it even on a fresh home; every other command keeps the seed.
func bootstrapWanted(args []string) bool {
	sub, _ := splitSubcommand(args)
	return sub != "doctor"
}

// repoHomeHint is the first-user stray guard (finding C5). The default resolution stays
// exactly as it is: a release-folder home beside the binary is legitimate, so this only
// warns. home == exe dir excludes an explicit OMEGA_HOME (an operator who points home
// at a checkout chose that), and home holding.git excludes the dev lane's bin/ home
// (inside the work tree, never its root) and every prod home.
func repoHomeHint(home, exeDir string) string {
	if home == "" || exeDir == "" {
		return ""
	}
	if !strings.EqualFold(canonPath(home), canonPath(exeDir)) {
		return ""
	}
	if _, err := os.Stat(filepath.Join(home, ".git")); err != nil {
		return ""
	}
	return fmt.Sprintf("omega: home is the repo checkout root (%s) - omega writes its db, log and config examples there, dirtying the tree.\n"+
		"omega: build into bin/ instead (go build -o bin/omega.exe ./cmd/omega), or set OMEGA_HOME to move the home.", canonPath(home))
}

// printRepoHomeHint writes repoHomeHint to stderr, once per process
// (main is the only caller).
func printRepoHomeHint(home, exeDir string) {
	if hint := repoHomeHint(home, exeDir); hint != "" {
		fmt.Fprintln(os.Stderr, hint)
	}
}

// run parses the subcommand and dispatches.
func run(args []string) error {
	home := omegaHome()
	os.Setenv("OMEGA_HOME", home)
	// Agent-home migration: the retired agents/default profile's persona files move UP.
	// Exactly once, before anything reads them. Doctor stays read-only: it skips both
	// migrations so every file in the home is left as it was.
	sub, rest := splitSubcommand(args)
	if sub != "doctor" {
		if err := agent.MigrateAgentHomes(home); err != nil {
			return err
		}
		if err := migrateAgentStores(home); err != nil {
			return err
		}
	}
	// Set OMEGA_SKILLS_DIR so the skills extension can read skills.
	os.Setenv("OMEGA_SKILLS_DIR", home+"/skills")
	// Set OMEGA_BIN so the delegate extension can spawn subagents.
	if exe, err := os.Executable(); err == nil {
		os.Setenv("OMEGA_BIN", exe)
	}
	lead := args
	for i, a := range args {
		if !strings.HasPrefix(a, "-") {
			lead = args[:i]
			break
		}
	}
	// The --json switch: one switch for every command. A built-in is dispatched by the
	// host, so the host strips it here and no handler parses a flag it does not know; a
	// module subcommand owns its whole argv, so its capsule answers the switch itself.
	jsonAnswer = hasFlag(args, "--json")
	_, isBuiltin := builtinDoc(sub)
	args, _ = agent.SplitJSONFlag(args)
	if sub != "" && isBuiltin {
		rest, _ = agent.SplitJSONFlag(rest)
	}
	if sub != "" {
		if err := gateCommandFromArgs(args, sub); err != nil {
			if jsonAnswer {
				return emitJSON(sub, nil, err)
			}
			return err
		}
	}
	if sub == "" {
		if helpTokenIndex(args) >= 0 {
			printHelp(args)
			return nil
		}
	} else if isRootSubcommand(sub) {
		// A built-in whose argv the root parses: a help token anywhere in the tail is
		// this command's own help (its verb's, when the argv names one).
		if helpTokenIndex(args) >= 0 {
			if !printCommandHelp(sub, rest) {
				printHelp(args)
			}
			return nil
		}
	} else if helpTokenIndex(lead) >= 0 {
		// A module subcommand owns its tail: only a flag BEFORE the name is the root's.
		printHelp(args)
		return nil
	}
	versionScope := args
	if sub != "" && !isRootSubcommand(sub) {
		versionScope = lead
	}
	if hasFlag(versionScope, "--version") || hasFlag(versionScope, "-v") {
		fmt.Println("omega", omegaVersion)
		return nil
	}
	appendPrompts := parseAppendPrompts(rest)
	trust := parseTrustArgs(rest)
	configPath := parseConfigFlag(rest)
	return dispatchCommand(sub, args, rest, appendPrompts, trust, configPath)
}

// dispatchCommand answers the command named by sub: the built-in cases first, then
// the capsule CLIs and the documented path form. It reads the --json state that run set.
func dispatchCommand(sub string, args, rest, appendPrompts []string, trust trustFlags, configPath string) error {
	switch sub {
	case "setup":
		if jsonAnswer {
			// The wizard's prompts are the answer, and it blocks on stdin: under the
			// switch it would answer a transcript nobody saw. One refusal keeps the
			// one-object promise.
			return emitJSON("setup", nil, errors.New("setup is interactive - run it without --json"))
		}
		return cmdSetup()
	case "serve":
		if err := requireConfig(configPath); err != nil {
			if jsonAnswer {
				return emitJSON("serve", nil, err)
			}
			return err
		}
		return cmdServe(parseConfigFlag(rest), appendPrompts, trust)
	case "desktop":
		if jsonAnswer {
			return emitJSON("desktop", desktopRecord{
				Mode:     "desktop",
				Headless: hasFlag(rest, "--headless-health"),
			}, cmdDesktop(rest))
		}
		return cmdDesktop(rest)
	case "run":
		return jsonGuard("run", func() error {
			if err := requireConfig(configPath); err != nil {
				return err
			}
			return cmdRun(parseConfigFlag(rest), rest, trust)
		})
	case "health":
		return jsonGuard("health", func() error { return cmdHealth(parseConfigFlag(rest)) })
	case "doctor":
		return jsonGuard("doctor", func() error { return cmdDoctor(parseConfigFlag(rest)) })
	case "ps":
		return jsonGuard("ps", func() error { return cmdPS(parseConfigFlag(rest), rest) })
	case "stop":
		return jsonGuard("stop", func() error { return cmdStop(parseConfigFlag(rest), rest) })
	case "export":
		return jsonGuard("export", func() error { return cmdExport(parseConfigFlag(rest), rest) })
	case "insights":
		return jsonGuard("insights", func() error { return cmdInsights(parseConfigFlag(rest), rest) })
	case "agents":
		return jsonGuard("agents", func() error { return cmdAgents(rest) })
	case "tools":
		// `omega tools` owns its own argv, `--help` included.
		return jsonGuard("tools", func() error { return cmdTools(rest) })
	case "settings":
		return jsonGuard("settings", func() error { return cmdSettings(parseConfigFlag(rest), rest) })
	case "update":
		return jsonGuard("update", func() error { return cmdUpdate(rest) })
	case "rollback":
		// Alias for `omega update --rollback` - same one-generation swap back.
		return jsonGuard("rollback", func() error { return cmdRollback(hasFlag(rest, "--force")) })
	case "chat", "":
		// The chat subcommand is a legacy alias for the CLI loop. A bare SHELL launch
		// (a double-click or a file-manager open, with no parent console to attach to)
		// is the desktop: the window guarantees an instance instead of a terminal
		// nobody can see. Every argument launch stays the CLI loop, so no script or
		// service can land in a GUI.
		if sub == "" && len(args) == 0 && desktopForBareLaunch() {
			return cmdDesktop(nil)
		}
		if jsonAnswer {
			// The session owns stdout for as long as it runs, so a start record would be
			// one value followed by the session's own text. One refusal instead.
			return emitJSON("chat", nil, errors.New("the interactive loop owns stdout - run `omega run --json` for one structured answer"))
		}
		return cmdLoop(parseConfigFlag(rest), appendPrompts, trust)
	default:
		// A word that names a capsule command is a command or nothing: its capsule
		// switched off answers "not available", never a folder of that name.
		if isModuleCommandName(sub) {
			return jsonGuard(sub, func() error {
				if handled, err := dispatchModuleCLI(args, sub, rest); handled {
					return err
				}
				return switchedOffCommand(sub)
			})
		}
		// The documented path form: a word that names an existing directory starts the
		// loop there.
		if info, serr := os.Stat(sub); serr == nil && info.IsDir() {
			if err := os.Chdir(sub); err != nil {
				return fmt.Errorf("chdir %s: %w", sub, err)
			}
			return cmdLoop(parseConfigFlag(rest), appendPrompts, trust)
		}
		// A capsule command the static name list does not know (a capsule added after
		// this table) still dispatches.
		return jsonGuard(sub, func() error {
			if handled, err := dispatchModuleCLI(args, sub, rest); handled {
				return err
			}
			return unknownWord(sub)
		})
	}
}

// desktopRecord is the `--json` answer of `omega desktop`: the mode the process took.
type desktopRecord struct {
	Mode     string `json:"mode"`
	Headless bool   `json:"headless"`
}

// rootSubcommands is the built-in set whose trailing argv the root parses - the switch's
// cases minus `tools`. The table is data so a test can hold it against the command docs;
// `tools` is deliberately ABSENT: it carries a module subcommand's flag contract (its own
// `--help`, its own argv parse) while living in cmd/omega, where the one config.yaml
// writer (writeDisabled) already sits.
var rootSubcommands = []string{
	"setup", "serve", "desktop", "run", "health", "doctor", "export", "insights",
	"agents", "settings", "update", "rollback", "chat", "ps", "stop",
}

// isRootSubcommand reports whether sub is a built-in switch case in run.
func isRootSubcommand(sub string) bool {
	return slices.Contains(rootSubcommands, sub)
}

// printHelp prints the static help plus the module-owned subcommand lines. The mount is
// best effort: help never fails, a broken home just loses the module section (the
// static part always prints first).
func printHelp(args []string) {
	cfg := configForCLI(args)
	if err := resolveHomePaths(&cfg); err == nil {
		if name := resolveAgentName(); name != "" {
			if err := ApplyAgentLayer(&cfg, omegaHome(), name); err != nil {
				cfg = configForCLI(args)
			}
		}
	}
	fmt.Print(renderGlobalHelpFor(cfg))
	subs := []agent.Subcommand{}
	if reg, pctx, err := mountRegistry(configForCLI(args)); err == nil {
		defer agent.DismountAll(reg, pctx)
		subs = reg.Subcommands()
	}
	printModuleSubcommands(filterModuleSubcommands(subs, cfg), os.Stdout)
}

// filterModuleSubcommands drops the capsule commands whose feature is off for this agent.
func filterModuleSubcommands(subs []agent.Subcommand, cfg Config) []agent.Subcommand {
	out := make([]agent.Subcommand, 0, len(subs))
	for _, s := range subs {
		if !commandEnabled(cfg, s.Name) {
			continue
		}
		out = append(out, s)
	}
	return out
}

// printModuleSubcommands renders the module section of the global help - one line per
// registered subcommand, name-sorted. An empty table prints no section: a binary with
// no module CLIs looks exactly like the pre-phase-D help.
func printModuleSubcommands(subs []agent.Subcommand, w io.Writer) {
	if len(subs) == 0 {
		return
	}
	sort.Slice(subs, func(i, j int) bool { return subs[i].Name < subs[j].Name })
	width := len("kanban") + 2 // minimum: the description starts past the longest name today
	for _, s := range subs {
		if len(s.Name)+2 > width {
			width = len(s.Name) + 2
		}
	}
	fmt.Fprintf(w, "\nModule subcommands (a removed module's subcommand vanishes):\n")
	for _, s := range subs {
		fmt.Fprintf(w, "  omega %-*s %s\n", width, s.Name, s.Summary)
	}
}

// mountRegistry builds and mounts the plugin set with the API mount, returning the
// registry and the mounted context. The context is returned so a caller can drain
// seams; the CLI dispatch only needs the registry.
func mountRegistry(cfg Config) (*agent.Registry, *agent.Context, error) {
	plugins, err := buildPlugins(cfg)
	if err != nil {
		return nil, nil, fmt.Errorf("build plugins: %w", err)
	}
	pctx := &agent.Context{
		CWD:     cwd(),
		Configs: agent.RouteConfigs(plugins, cfg),
		// The disabled.tools fold rides the borrowed mount exactly as it rides the serve.
		DisabledTools: cfg.Disabled.Tools,
		AgentMode:     cfg.Mode,
		// The acting mode rides the same mount: every agent built off this Context
		// runs in the same mode of acting.
		AgentActingMode: cfg.ActingMode,
		// The description overrides ride the same mount: the loop applies them to the
		// manifest it materialises for this process's agent.
		ToolDescriptions: cfg.ToolDescriptions,
	}
	reg, err := agent.MountAllAPI(plugins, pctx, nil, cfg.Disabled.Modules)
	if err != nil {
		return nil, nil, fmt.Errorf("mount extensions: %w", err)
	}
	// The generated command skill follows the mounted command table; a failed write is a
	// warning here, never a failed help or dispatch (the next mount retries).
	if _, serr := refreshCommandSkill(cfg, reg.Subcommands(), pctx); serr != nil {
		fmt.Fprintf(os.Stderr, "omega: command skill: %v\n", serr)
	}
	return reg, pctx, nil
}

// configForCLI resolves the config for a module CLI dispatch. A module subcommand keeps
// the old CLI contract - it never required a (valid) config.yaml, the capsules run on
// their own config sections - so a missing home or a broken global config falls back to
// the defaults instead of failing the dispatch.
func configForCLI(args []string) Config {
	cfg, err := LoadConfig(resolveConfigPath(parseConfigFlag(args)))
	if err != nil {
		return DefaultConfig()
	}
	return cfg
}

// dispatchModuleCLI mounts the capsules and dispatches a module-owned CLI subcommand.
func dispatchModuleCLI(args []string, sub string, rest []string) (bool, error) {
	reg, pctx, err := mountRegistry(configForCLI(args))
	if err != nil {
		return false, err
	}
	handled, derr := dispatchSubcommand(reg, sub, rest)
	// The mount is borrowed for one dispatch. The command result is the contract; the
	// teardown's error never eats it.
	_ = agent.DismountAll(reg, pctx)
	return handled, derr
}

// dispatchSubcommand consults the registry's cli table.
func dispatchSubcommand(reg *agent.Registry, sub string, rest []string) (bool, error) {
	for _, c := range reg.Subcommands() {
		if c.Name == sub {
			return true, c.Handler(rest)
		}
	}
	return false, nil
}

// splitSubcommand returns the first non-flag argument as the subcommand and every other
// argument as rest - leading flags included, so --config/--approve/--no-approve work
// before a subcommand or project path exactly as the help text promises. With no
// subcommand at all (the bare REPL entry) rest is the full flag list: the bare entry
// must parse trust flags identically to subcommand paths.
func splitSubcommand(args []string) (string, []string) {
	for i, a := range args {
		if !strings.HasPrefix(a, "-") {
			rest := make([]string, 0, len(args)-1)
			rest = append(rest, args[:i]...)
			rest = append(rest, args[i+1:]...)
			return a, rest
		}
	}
	return "", args
}

// parseConfigFlag extracts the value of --config from args, or "" if absent.
func parseConfigFlag(args []string) string {
	for i, a := range args {
		if a == "--config" && i+1 < len(args) {
			return args[i+1]
		}
		if strings.HasPrefix(a, "--config=") {
			return strings.TrimPrefix(a, "--config=")
		}
	}
	return ""
}

// stripConfigFlag removes --config and its value from args, so the remaining.
func stripConfigFlag(args []string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] == "--config" {
			i++ // skip the value
			continue
		}
		if strings.HasPrefix(args[i], "--config=") {
			continue
		}
		out = append(out, args[i])
	}
	return out
}

// parseAppendPrompts extracts all --append-system-prompt values from args.
func parseAppendPrompts(args []string) []string {
	var prompts []string
	for i := 0; i < len(args); i++ {
		if args[i] == "--append-system-prompt" && i+1 < len(args) {
			prompts = append(prompts, args[i+1])
			i++
			continue
		}
		if strings.HasPrefix(args[i], "--append-system-prompt=") {
			prompts = append(prompts, strings.TrimPrefix(args[i], "--append-system-prompt="))
		}
	}
	return prompts
}

// stripAppendPrompts removes --append-system-prompt and its values from args,.
func stripAppendPrompts(args []string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] == "--append-system-prompt" {
			i++ // skip the value
			continue
		}
		if strings.HasPrefix(args[i], "--append-system-prompt=") {
			continue
		}
		out = append(out, args[i])
	}
	return out
}

// canonPath is the boundary's separator policy. Explicitly configured values pass
// through untouched: the boundary canonizes what it builds, never what the operator
// wrote.
func canonPath(p string) string {
	return filepath.ToSlash(p)
}

// omegaHome returns the omega home directory.
func omegaHome() string {
	exePath := ""
	if exe, err := os.Executable(); err == nil {
		exePath = exe
	}
	userHome, _ := os.UserHomeDir()
	return canonPath(homeForExe(os.Getenv("OMEGA_HOME"), exePath, userHome))
}

// resolveConfigPath returns the --config value, or the home config.yaml when it exists,
// or "" to skip YAML entirely.
func resolveConfigPath(flagPath string) string {
	if flagPath != "" {
		return flagPath
	}
	home := omegaHome()
	for _, p := range []string{home + "/config.yaml", home + "/config/config.yaml"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// requireConfig is the setup gate.
func requireConfig(configPath string) error {
	path := resolveConfigPath(configPath)
	if path == "" {
		return fmt.Errorf("no config found in %s - run `omega setup` first", omegaHome())
	}
	if _, err := LoadConfig(path); err != nil {
		return fmt.Errorf("%s: %w - fix it or run `omega setup`", path, err)
	}
	return nil
}

// resolveHomePaths fills in home-relative defaults for DBPath and Skills.Dir.
// Returns an error if the home directory cannot be created.
func resolveHomePaths(cfg *Config) error {
	home := omegaHome()
	if cfg.Store.DBPath == "omega.db" {
		cfg.Store.DBPath = canonPath(datadir.DBPath(home, "omega.db"))
	}
	if cfg.Kanban.DBPath == "kanban.db" {
		// one kanban.db owns all boards.
		cfg.Kanban.DBPath = canonPath(datadir.DBPath(home, "kanban.db"))
	}
	if cfg.Skills.Dir == "skills" {
		cfg.Skills.Dir = home + "/skills"
	}
	if cfg.Memory.File == "memory.md" {
		cfg.Memory.File = home + "/memory.md"
	}
	if cfg.Memory.UserProfileFile == "user.md" {
		cfg.Memory.UserProfileFile = home + "/user.md"
	}
	if cfg.Logging.File == "" || cfg.Logging.File == "omega.log" {
		// "" is the construction default. Both mean the home-rooted log - never a
		// CWD-relative file.
		cfg.Logging.File = home + "/omega.log"
	}
	if err := os.MkdirAll(home, 0755); err != nil {
		return fmt.Errorf("create omega home %s: %w", home, err)
	}
	return nil
}

// buildPlugins creates the list of in-process extensions from config.
func buildPlugins(cfg Config) ([]agent.Plugin, error) {
	mcpPlugin, err := mcp.NewPluginFromEnv()
	if err != nil {
		fmt.Fprintf(os.Stderr, "omega: mcp bridge: %v\n", err)
		mcpPlugin = mcp.NewPlugin(nil)
	}
	return []agent.Plugin{
		observability.NewPlugin(),
		loop.NewPlugin(),
		&provider.Plugin{},
		store.NewPlugin(),
		skills.NewPlugin(),
		compactor.NewPlugin(),
		memory.NewPlugin(),
		// mount order is declared data - the notifications consumers (delegate, kanban, cron)
		// carry Requires edges naming the seam, and agent.MountAllAPI's topoSort is the only
		// ordering.
		notifications.NewPlugin(),
		prompt.NewPlugin(),
		tools.NewPlugin(),
		files.NewPlugin(),
		// The shell capsule: ONE registration for both faces of the shell domain.
		terminal.NewPlugin(cwd(), cfg.Server.DefaultWorkspace),
		// The web capsule: the web.search/web.fetch pair behind its own switch.
		web.NewPlugin(),
		mcpPlugin,
		delegate.NewPlugin(),
		api.NewPlugin(),
		// The trust capsule: the gate, the approval guard and the verdict cards behind one
		// switch.
		trust.NewPlugin(),
		cron.NewPlugin(),
		kanbanModule.NewPlugin(),
		// The browser capsule: the tab's last-URL memory, the only server surface.
		browserModule.NewPlugin(),
		// The developer capsule: the developer panel, its four read-only views and the
		// live capture ring they read. Toggleable; the model-call recording itself stays
		// in the always-on observability capsule. The host hands it the omega home the
		// approvals view reads the trust trail from.
		developer.NewPlugin(omegaHome()),
		// The agents capsule: agent homes, the wake subprocess, the canonical chats. The
		// home passes through the host - exe-dir resolution is cmd/omega business, the
		// capsule never re-guesses it.
		agents.NewPluginWithHome(omegaHome()),
	}, nil
}

// newAgent wires config into a provider, agent, store, and extensions via the mount
// surface. The store and plugin context are returned so the caller can close the store
// and start channels.
func newAgent(cfg Config, configPath string, appendPrompts []string, trust trustFlags) (*agent.Agent, agent.StoreProvider, agent.LoggerProvider, *agent.Context, *agent.Registry, func([]string), func(string), func(string), func(string), func(string, int), error) {
	plugins, err := buildPlugins(cfg)
	if err != nil {
		return nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("build plugins: %w", err)
	}
	// The shell pick is the process-wide state both shell faces read; install it before
	// the mount so the first pty claim and the first shell.run already see it.
	if err := terminal.SetShell(cfg.Shell); err != nil {
		return nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("shell: %w", err)
	}
	ctx := &agent.Context{
		CWD:             cwd(),
		Configs:         agent.RouteConfigs(plugins, cfg),
		DisabledTools:   cfg.Disabled.Tools,
		AgentMode:       cfg.Mode,
		AgentActingMode: cfg.ActingMode,
		// The secondary agent home's folder name; empty for main, whose prompt keeps
		// its main opening line.
		AgentName: cfg.agentName,
		// The same per-agent manifest edit the CLI dispatch carries.
		ToolDescriptions: cfg.ToolDescriptions,
		// The prompt's environment line names the shell shell.run actually spawns: the
		// pick is process-wide state read live, so a Settings save reaches the next
		// build without a restart.
		ShellName: func() string { return terminal.ShellDisplayName(terminal.ShellPreference()) },
	}
	// The API mount honors the config.yaml disabled.modules toggle list.
	// ALWAYS OFF: an agent home mounts the locked pair plus exactly the capsules its
	// definition enables - everything else toggleable is off, whether or not main runs it.
	// The host's own fold still applies (the subset law: an agent can never enable more
	// than the host).
	disabledModules := cfg.Disabled.Modules
	if cfg.agentName != "" {
		alwaysOff, err := agent.AlwaysOffDisabled(plugins, cfg.agentToggles)
		if err != nil {
			return nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("agent %s toggles: %w", cfg.agentName, err)
		}
		disabledModules = append(append([]string{}, disabledModules...), alwaysOff...)
	}
	reg, err := agent.MountAllAPI(plugins, ctx, nil, disabledModules)
	if err != nil {
		return nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("mount extensions: %w", err)
	}
	// The per-feature switch refuses a capsule's server routes when its feature is off
	// for this agent, not only hiding its surface.
	gateModuleRoutes(cfg, ctx)
	// The same switch withdraws the capsule's slash commands from the loop's context.
	gateModuleCommands(cfg, ctx)
	// The generated command skill is rebuilt on every runtime boot from the same table
	// help renders; a failed write warns and never blocks the boot.
	if _, serr := refreshCommandSkill(cfg, reg.Subcommands(), ctx); serr != nil {
		fmt.Fprintf(os.Stderr, "omega: command skill: %v\n", serr)
	}
	// The registry-toggle adapter needs the one agents plugin instance the mount. The
	// hook threads as a func, never as the capsule's type - the nm-purity scrub deletes
	// the whole strand when the capsule leaves, and the host keeps a nil hook (nm-purity
	// scrub shape).
	var setAgents func([]string)
	var setFilesWorkspace func(string)
	// setChatWorkspace is the HTTP channel plugin's default-workspace hot knob.
	var setChannelWorkspace func(string)
	// setTerminalWorkspace is the terminal capsule's default-workspace hot knob.
	var setTerminalWorkspace func(string)
	// setAgentPromptHook is the HTTP channel plugin's serving-agent hot knob.
	var setAgentPromptHook func(string, int)
	// The host's per-agent run cache: the api server builds each home's run through it,
	// and the agents capsule releases one name through it before a delete removes the
	// home's folder (the cache holds the store and log handles).
	runs := newAgentRuns(configPath, appendPrompts, trust)
	for _, p := range plugins {
		if cp, ok := p.(*agents.Plugin); ok {
			setAgents = cp.SetDisabledAgents
			cp.SetRunReleaser(runs.release)
		}
		if fp, ok := p.(*files.Plugin); ok {
			setFilesWorkspace = fp.SetDefaultWorkspace
		}
		if hp, ok := p.(*api.Plugin); ok {
			setChannelWorkspace = hp.SetDefaultWorkspace
			setAgentPromptHook = hp.SetAgentPromptConfig
			hp.SetAgentRunFactory(runs.agent)
		}
		if tp, ok := p.(*terminal.Plugin); ok {
			setTerminalWorkspace = tp.SetDefaultWorkspace
		}
	}

	// The store resolves BEFORE the agent is built.
	logger, _ := ctx.Services().Resolve("logger").(agent.LoggerProvider)
	if logger != nil {
		// A persona file over its limit earns one log line naming it, in the operator's
		// log. Reading the file is the agent's job; owning the log is this host's.
		agent.SetPersonaCutLog(logger.Printf)
	}
	st2 := agent.StoreProvider(nil)
	if svc := ctx.Services().Resolve("store"); svc != nil {
		st, ok := svc.(agent.StoreProvider)
		if !ok {
			return nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("seam \"store\": the offered service (%T) does not satisfy the store need (wrong shape) - fix the offering capsule", svc)
		}
		st2 = st
	}
	// The supply stands in for an ABSENT capsule only, and only while the user's switch is
	// on: a capsule switched off in config.yaml must leave the seam nil, or the chat floor
	// reads a live store while /modules reports the module off. The gate is the config
	// list, never disabledModules - an agent layer folds every capsule its definition does
	// not name into ALWAYS OFF (`store` among them, a scaffold names no toggles), and the
	// supply is the only thing that opens a wake child's own agents/<name>/data/omega.db.
	if st2 == nil && !slices.Contains(cfg.Disabled.Modules, "store") {
		// The supply opens the store the run's config resolves: the home's own
		// data/omega.db normally, an agent home's own under an agent layer. A raw
		// unresolved default keeps the datadir resolution so an absolute path never rides
		// the process cwd.
		supplyDSN := cfg.Store.DBPath
		if supplyDSN == "" || supplyDSN == "omega.db" {
			supplyDSN = store.DefaultSupplyPath()
		}
		if supplyDSN == store.DefaultSupplyPath() {
			st2, err = openDefaultSupply(ctx, logger)
		} else {
			st2, err = openStoreSupply(ctx, logger, supplyDSN)
		}
		if err != nil {
			return nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, err
		}
	}
	wireCaptioner(cfg, ctx)

	ag := agent.NewFromContext(ctx, agent.AgentOptions{
		MaxTurns:      cfg.MaxTurns,
		MaxToolOutput: cfg.Compaction.MaxToolOutput,
		PromptAppend:  appendPrompts,
		PromptContext: trustGate(ctx, cwd(), trust, false),
		CWD:           cwd(),
	})
	// The module master cuts (the tools switch first) read the live mount truth: a module
	// toggled off in the running process offers nothing on the next run.
	ag.SetModuleStateSource(reg.MountState)
	ag.SetMode(agent.ModeOrDefault(cfg.Mode))
	ag.SetActingMode(agent.ActingModeOrDefault(cfg.ActingMode))

	// setAgentConfig is the runtime-knob hot hook: ONE closure covers BOTH agents a
	// settings save of system_prompt / max_turns must reach - the host-owned agent here
	// (cron and the agents carriers ride it via StartDeps) and every mounted HTTP
	// bind's serving agent (the channel builds its own agent with empty AgentOptions, so
	// the boot values reach it only through the wire-time push the serve boot calls
	// below); the channel store doubles as the boot bake for a late wire.
	setAgentConfig := func(prompt string, maxTurns int) {
		if setAgentPromptHook != nil {
			setAgentPromptHook(prompt, maxTurns)
		}
		ag.SetPromptCustom(prompt)
		ag.SetMaxTurns(maxTurns)
	}

	return ag, st2, logger, ctx, reg, setAgents, setFilesWorkspace, setChannelWorkspace, setTerminalWorkspace, setAgentConfig, nil
}

// wireCaptioner builds the image captioner (vision_model knob) onto the context. It is
// installed UNCONDITIONALLY as of - the settings save flips the knob live through
// Captioner.SetModel, and a captioner with no model is simply off (CaptioningEnabled
// false, the agent skips the aux hop exactly like a nil one).
func wireCaptioner(cfg Config, pctx *agent.Context) {
	if pctx == nil {
		return
	}
	resolve := func(key string) any { return pctx.Services().Resolve(key) }
	var sink agent.CaptionStore
	if cs, ok := resolve("store").(agent.CaptionStore); ok {
		sink = cs
	}
	var prov agent.Provider
	if p, ok := resolve("provider").(agent.Provider); ok {
		prov = p
	}
	var lg agent.LoggerProvider
	if l, ok := resolve("logger").(agent.LoggerProvider); ok {
		lg = l
	}
	pctx.Captioner = provider.NewCaptioner(prov, cfg.VisionModel, sink, lg)
	if cfg.VisionModel != "" && sink == nil && lg != nil {
		lg.Warnf("omega: vision_model set but the store does not support captions - captions cache in-process only")
	}
}

func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// memorySupply is the CLI loop's store when the store module is switched off: the
// conversation still runs and nothing reaches disk, the same unsaved-chat shape the
// serving floor gives an ephemeral session.
func memorySupply() (agent.StoreProvider, error) {
	s, err := store.Open(":memory:")
	if err != nil {
		return nil, fmt.Errorf("open memory store: %w", err)
	}
	return s, nil
}

// openDefaultSupply opens the substrate-class default SUPPLY when no store capsule. The
// capsule's mount resolves the same file its own way (config DBPath - datadir.AgentHome
// / DBPath); the supply fallback opens the same <home>/data/omega.db, never:memory: - a
// fresh chat boots and persists across a restart through this supply, only the
// management face (the capsule's tab + routes) is gone. The handle offers back under
// "store"/"host": the chat floor reads it exactly like a capsule-opened store, and the
// owner ledger records which side answered.
func openDefaultSupply(pctx *agent.Context, logger agent.LoggerProvider) (agent.StoreProvider, error) {
	return openStoreSupply(pctx, logger, store.DefaultSupplyPath())
}

// openStoreSupply opens the substrate store supply at dsn. A host that runs a named agent
// without the store capsule reaches the agent's own data/omega.db through the config's
// store path; a wake child without one falls back to the datadir resolution.
func openStoreSupply(pctx *agent.Context, logger agent.LoggerProvider, dsn string) (agent.StoreProvider, error) {
	if logger != nil {
		logger.Printf("omega: no store capsule loaded - serving the default supply (%s)", dsn)
	}
	s, err := store.Open(dsn)
	if err != nil {
		return nil, fmt.Errorf("open default supply (%s): %w", dsn, err)
	}
	s.SetHome(omegaHome())
	pctx.ApplyOffer("store", "host", s)
	return s, nil
}

// serveBinds renders the resolved HTTP bind strings for the startup banner.
func serveBinds(cfg Config) []string {
	port := cfg.Server.Port
	binds := cfg.Server.Bind
	if len(binds) == 0 {
		binds = []string{"127.0.0.1"}
	}
	out := make([]string, 0, len(binds))
	for _, b := range binds {
		out = append(out, net.JoinHostPort(b, strconv.Itoa(port)))
	}
	return out
}

// dialableBind folds a wildcard bind to loopback for an in-process probe: Windows refuses
// a dial to 0.0.0.0 or :: (WSAEADDRNOTAVAIL), and a bare :port names no host at all. An
// exact bind stays exact - a loopback dial would find no listener on that address.
func dialableBind(addr string) string {
	i := strings.LastIndex(addr, ":")
	if i < 0 {
		return addr
	}
	switch host := addr[:i]; host {
	case "", "0.0.0.0", "::", "[::]":
		return net.JoinHostPort("127.0.0.1", addr[i+1:])
	}
	return addr
}

// serveBanner is the boot line a person can read.
func serveBanner(version string, channels int, binds []string, configPath, dataDir, model string) string {
	return fmt.Sprintf("omega %s · serving %d channel(s) on %s · config %s · data %s · model %s",
		version, channels, strings.Join(binds, ", "), configPath, dataDir, model)
}

// serveRuntime is one booted serve: the live plugin mount, the started channels and
// module fence, and the handle that tears every one of them down.
type serveRuntime struct {
	URL      string
	ctx      context.Context
	stop     context.CancelFunc
	errs     chan error
	pctx     *agent.Context
	reg      *agent.Registry
	channels []core.Channel
	logger   agent.LoggerProvider
	store    agent.StoreProvider
	updater  *updateManager
	once     sync.Once
}

// terminalBootWait is the first-boot health wait for a serve a person started at a
// terminal: a fast answer for a fast failure.
const terminalBootWait = 5 * time.Second

// startRuntime boots everything a serve does after config load, and returns once
// /health answers ok. The caller owns the runtime and must shutdown it. The wait is the
// desktop's when the launcher marked this serve, else the terminal's.
func startRuntime(cfg Config, configPath string, appendPrompts []string, trust trustFlags) (*serveRuntime, error) {
	return startRuntimeWithin(cfg, configPath, appendPrompts, trust, bootWait())
}

// bootWait is the first-boot health wait: the value the desktop launcher set for the
// serve it spawned, when it is a sound duration, else the terminal's. A bad value is
// ignored and the terminal wait is used. A sound value above the launcher's own budget
// is cut to that budget: no first boot waits longer than the desktop would wait for it.
func bootWait() time.Duration {
	v, err := time.ParseDuration(os.Getenv(instanceBootWaitEnv))
	if err != nil || v <= 0 {
		return terminalBootWait
	}
	if v > instanceHealthBudget {
		return instanceHealthBudget
	}
	return v
}

// startRuntimeWithin is startRuntime with an explicit health deadline: a probe run
// unattended may allow a slower first boot than a person waiting on a terminal.
func startRuntimeWithin(cfg Config, configPath string, appendPrompts []string, trust trustFlags, healthTimeout time.Duration) (*serveRuntime, error) {
	llm.SetHTTPTimeout(cfg.HTTPTimeout)
	ag, store, logger, pctx, reg, setAgents, setFilesWorkspace, setChannelWorkspace, setTerminalWorkspace, setAgentConfig, err := newAgent(cfg, configPath, appendPrompts, trust)
	if err != nil {
		return nil, err
	}

	ctx, stop := signalContext()
	rt := &serveRuntime{ctx: ctx, stop: stop, pctx: pctx, reg: reg, logger: logger, store: store}
	if len(pctx.Channels) == 0 {
		rt.shutdown()
		return nil, fmt.Errorf("no channels configured - mount a channel extension (e.g. server)")
	}
	configFile := resolveConfigPath(configPath)
	if configFile == "" {
		// Fresh install, no config.yaml anywhere.
		configFile = omegaHome() + "/config/config.yaml"
	}
	// The module-toggle surface: the registry behind the seam, arming the fence
	// handles exactly like the boot-time StartAll below, persisting the toggle list to the
	// config.yaml disabled: key boot reads. The registry-toggle seam rides next to it:
	// the skills/tools/agents namespaces of the same fold, one shared live fold
	// pointer so a module toggle and a registry toggle can never clobber each other's
	// namespaces.
	fold := &DisabledNamespaces{
		Modules:    cfg.Disabled.Modules,
		SkillNames: cfg.Disabled.SkillNames,
		Tools:      cfg.Disabled.Tools,
		Agents:     cfg.Disabled.Agents,
		Features:   cfg.Disabled.Features,
	}
	// one mutex for BOTH toggle surfaces.
	foldMu := &sync.Mutex{}
	mods := &omegaModules{
		pctx:       pctx,
		reg:        reg,
		fold:       fold,
		mu:         foldMu,
		deps:       core.StartDeps{Ctx: pctx, Agent: ag, Store: store, Run: ctx},
		configPath: configFile,
		logger:     logger,
	}
	mods.setConfig(cfg)
	registries := &omegaRegistries{
		pctx:       pctx,
		reg:        reg,
		fold:       fold,
		mu:         foldMu,
		configPath: configFile,
		home:       omegaHome(),
		setAgents:  setAgents,
		logger:     logger,
	}
	watchWorkspace := cfg.Server.DefaultWorkspace
	WatchConfig(configFile, func(newCfg Config) {
		hotApply(newCfg, watchWorkspace, pctx, setFilesWorkspace, setChannelWorkspace, setTerminalWorkspace, setAgentConfig)
		watchWorkspace = newCfg.Server.DefaultWorkspace
		mods.setConfig(newCfg)           // the feature gate follows a hand edit
		registries.Sync(newCfg.Disabled) // hand edits follow the toggle path
	})
	if setAgentConfig != nil {
		setAgentConfig("", cfg.MaxTurns)
	}
	// The cron fire's cap, boot half: the scheduler bounds a hung turn with
	// server.run_timeout and cannot see the config file THIS process booted on (an
	// explicit --config path, or an exe-dir home without OMEGA_HOME), so the host pushes
	// its resolution before the fence starts the runner.
	pushRunTimeout(pctx, cfg)
	pushHeartbeatTimeout(pctx, cfg)
	rt.errs = make(chan error, len(pctx.Channels))
	binds := serveBinds(cfg)
	// The update engine: ONE per serving process, behind the shell's /updates routes. The
	// graceful stop is the runtime's own shutdown, so a finalize releases the port and the
	// store before the platform mechanism restarts the binary.
	updater := newUpdateManager(configFile, "http://"+dialableBind(binds[0]), rt.shutdown)
	rt.updater = updater
	for _, ch := range pctx.Channels {
		deps := core.ChannelDeps{
			Ctx:        pctx,
			Store:      store,
			Settings:   &omegaSettings{path: configFile, pctx: pctx, setFilesWorkspace: setFilesWorkspace, setChannelWorkspace: setChannelWorkspace, setTerminalWorkspace: setTerminalWorkspace, setAgentConfig: setAgentConfig, maxTurns: ag.MaxTurns},
			Modules:    mods,
			Registries: registries,
			Version:    omegaVersion,
			Update:     updater,
		}
		go func(c core.Channel) {
			rt.errs <- c.Start(ctx, deps)
		}(ch)
	}
	rt.channels = pctx.Channels
	// The quiet check's live half: the serving channel owns the run hub.
	for _, ch := range rt.channels {
		if counter, ok := ch.(interface{ ActiveRuns() int }); ok {
			updater.activeRuns = counter.ActiveRuns
			break
		}
	}

	// The fence: module background work starts here, after the mount commit.
	if err := pctx.RunGroup().StartAll(ctx, core.StartDeps{
		Ctx:   pctx,
		Agent: ag,
		Store: store,
		Run:   ctx,
	}, ""); err != nil {
		rt.shutdown()
		return nil, fmt.Errorf("start module lifecycle: %w", err)
	}

	rt.URL = "http://" + dialableBind(binds[0])
	banner := serveBanner(omegaVersion, len(pctx.Channels), binds,
		configFile, canonPath(datadir.Dir(omegaHome())), ag.ModelName())
	// The --json answer owns stdout: the banner would be a second value.
	if !jsonAnswer {
		fmt.Println(banner)
	}
	if logger != nil {
		logger.Printf("%s", banner)
	}
	// The auto-check ladder is host work, started after the fence: it reads the same
	// manager the routes serve.
	go updater.runAutoUpdates(ctx)
	return waitHealthy(rt, dialableBind(binds[0]), healthTimeout)
}

// waitHealthy polls /health until the body reports status ok, or a channel fails, or
// the deadline passes. A boot that never answers is torn down before the error returns.
func waitHealthy(rt *serveRuntime, addr string, timeout time.Duration) (*serveRuntime, error) {
	client := &http.Client{Timeout: time.Second}
	deadline := time.Now().Add(timeout)
	lastErr := errors.New("no answer")
	for {
		select {
		case cerr := <-rt.errs:
			rt.shutdown()
			if cerr == nil {
				cerr = errors.New("channel exited without an error")
			}
			return nil, fmt.Errorf("serve %s: %w", addr, cerr)
		default:
		}
		body, err := healthBody(client, rt.URL)
		if err == nil && strings.Contains(body, `"status":"ok"`) {
			return rt, nil
		}
		if err != nil {
			lastErr = err
		}
		if time.Now().After(deadline) {
			rt.shutdown()
			return nil, fmt.Errorf("serve %s: /health not ok within %s: %w", addr, timeout, lastErr)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// healthBody reads one /health body.
func healthBody(client *http.Client, url string) (string, error) {
	req, err := http.NewRequest(http.MethodGet, url+"/health", nil)
	if err != nil {
		return "", err
	}
	if h := probeHost(url); h != "" {
		req.Host = h
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return string(body), fmt.Errorf("/health answered %s", resp.Status)
	}
	return string(body), nil
}

// probeHost is the Host an in-process probe sends: the machine's own name on the serve's
// port when the dial is loopback, "" for any other target. The guard derives that name for
// every bind shape, while a wildcard bind answers a loopback Host with 403 - so the folded
// dial alone would still be refused.
func probeHost(origin string) string {
	host, port, err := net.SplitHostPort(hostPort(origin))
	if err != nil || !isLoopbackHost(host) {
		return ""
	}
	return selfHost(port)
}

// selfHost is the machine's own Host identity: the OS name lowercased, on this port. It
// needs no config entry and no DNS lookup because the guard derives the same name.
func selfHost(port string) string {
	name, err := os.Hostname()
	if err != nil {
		return ""
	}
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return ""
	}
	return net.JoinHostPort(name, port)
}

func isLoopbackHost(host string) bool {
	switch host {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

// shutdown tears the runtime down: channel Stop, cron Stop, the module dismount (the
// capsules close what they opened - the kanban and notifications stores, the agents
// ledger), logger Close, store Close. Idempotent - a failed boot and the caller's defer
// may both reach it.
func (rt *serveRuntime) shutdown() {
	rt.once.Do(func() {
		rt.stop()
		for _, ch := range rt.channels {
			if err := ch.Stop(); err != nil {
				fmt.Fprintf(os.Stderr, "omega: channel stop error: %v\n", err)
			}
		}
		if rt.pctx != nil {
			if cron, ok := rt.pctx.Services().Resolve("cron").(interface{ Stop() error }); ok {
				if err := cron.Stop(); err != nil {
					fmt.Fprintf(os.Stderr, "omega: cron stop error: %v\n", err)
				}
			}
			// Drain the channels' detached work before the dismount rewrites the Context
			// contribution lists: the background goroutines outlive their request and
			// still read those lists.
			rt.pctx.DrainBackground()
			if rt.reg != nil {
				if err := agent.DismountAll(rt.reg, rt.pctx); err != nil {
					fmt.Fprintf(os.Stderr, "omega: dismount error: %v\n", err)
				}
			}
		}
		if rt.logger != nil {
			rt.logger.Close()
		}
		if rt.store != nil {
			rt.store.Close()
		}
	})
}

// cmdServe loads config, wires the agent, and starts all mounted channels.
func cmdServe(configPath string, appendPrompts []string, trust trustFlags) error {
	cfgPath := resolveConfigPath(configPath)
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		return err
	}
	if err := resolveHomePaths(&cfg); err != nil {
		return err
	}
	rt, err := startRuntime(cfg, configPath, appendPrompts, trust)
	if err != nil {
		return err
	}
	defer rt.shutdown()
	if jsonAnswer {
		// The serve keeps running: the switch answers the boot, and stdout carries no
		// second value after it.
		if err := emitJSON("serve", serveRecord{URL: rt.URL, Config: resolveConfigPath(configPath)}, nil); err != nil {
			return err
		}
	}

	select {
	case <-rt.ctx.Done():
	case err := <-rt.errs:
		if err != nil && rt.ctx.Err() == nil {
			return fmt.Errorf("channel error: %w", err)
		}
	}
	// A finalize owns the process fate from here: the Windows parent is the supervisor, so
	// main must not return out from under the health window.
	if rt.updater != nil {
		rt.updater.waitFinalize()
	}
	return nil
}

// parseRunSession lifts the --session <id> flag out of the run argv. A missing or empty
// value is an error - a wake pointing at no session must fail the spawn, not fork a new
// chat.
func parseRunSession(args []string) (string, []string, error) {
	sessionID := ""
	clean := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] == "--session" {
			if i+1 >= len(args) {
				return "", nil, fmt.Errorf("run: --session requires a session id")
			}
			sessionID = strings.TrimSpace(args[i+1])
			if sessionID == "" {
				return "", nil, fmt.Errorf("run: --session requires a session id")
			}
			i++
			continue
		}
		clean = append(clean, args[i])
	}
	return sessionID, clean, nil
}

// cmdRun loads config and runs the agent once with the given prompt, printing. Without a
// named agent or --session the run persists nothing, exactly. A trailing word that names
// a configured agent runs the prompt as that agent and makes the run a helper: its chat
// is a saved session, created on the first run and continued by the id after the agent.
func cmdRun(configPath string, args []string, trust trustFlags) error {
	sessionID, args, err := parseRunSession(args)
	if err != nil {
		return err
	}
	appendPrompts := parseAppendPrompts(args)
	args = stripAppendPrompts(stripTrustArgs(stripConfigFlag(args)))

	cfgPath := resolveConfigPath(configPath)
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		return err
	}
	if err := resolveHomePaths(&cfg); err != nil {
		return err
	}
	// The agent the run is as. The delegated child's OMEGA_AGENT comes first and takes
	// the argv verbatim - a child's prompt is never re-read for an agent name, and its
	// answer is unchanged. Otherwise a trailing word that names a configured agent is the
	// agent, an id after it continues that helper chat, and the answer keeps its tail a
	// person can read.
	agentName, namedAgent := "", false
	if name := resolveAgentName(); name != "" {
		agentName = name
		if err := applyAgentRunLayer(&cfg, name); err != nil {
			return err
		}
	} else {
		name, id, rest, splitErr := splitRunHelper(&cfg, args)
		if splitErr != nil {
			return splitErr
		}
		if name != "" {
			agentName, namedAgent, args = name, true, rest
			if id != "" {
				if sessionID != "" {
					return fmt.Errorf("run: --session %s and the session id %s both bind a session", sessionID, id)
				}
				sessionID = id
			}
			if err := applyAgentRunLayer(&cfg, name); err != nil {
				return err
			}
		}
	}

	prompt, images, err := parseFileArgs(args)
	if err != nil {
		return err
	}
	if prompt == "" && len(images) == 0 {
		return fmt.Errorf("run requires a prompt argument")
	}
	llm.SetHTTPTimeout(cfg.HTTPTimeout)
	ag, store, logger, pctx, reg, _, _, _, _, _, err := newAgent(cfg, configPath, appendPrompts, trust)
	if err != nil {
		return err
	}
	// The mount is borrowed for this one run: the capsules' handles (notifications,
	// kanban, the store) close on the way out, or a one-shot run leaves their files locked.
	if reg != nil && pctx != nil {
		defer func() { _ = agent.DismountAll(reg, pctx) }()
	}
	if store != nil {
		defer store.Close()
	}
	if logger != nil {
		defer logger.Close()
	}

	ctx, stop := signalContext()
	defer stop()

	// Subagent origin: a delegated `omega run` child sets OMEGA_SUBAGENT=1. The verdict
	// tool refuses to issue from any non-interactive origin - a subagent must not
	// hard-pause waiting for a click its parent surface would have to surface. The
	// engine stamps the surface that asked for the child on OMEGA_RUN_ORIGIN; a child
	// without it keeps the subagent origin.
	if origin := os.Getenv("OMEGA_RUN_ORIGIN"); origin != "" {
		ctx = core.WithRunOrigin(ctx, origin)
	} else if os.Getenv("OMEGA_SUBAGENT") != "" {
		ctx = core.WithRunOrigin(ctx, "delegate")
	} else {
		ctx = core.WithRunOrigin(ctx, "interactive")
	}

	// A helper run (the argv named the agent) is a saved chat. The first run creates the
	// session; a follow-up loads the session's saved context so the helper answers with
	// everything it knew before. --session without a named agent keeps the wake contract:
	// persist into an existing session, nothing loaded.
	var history []core.Message
	if namedAgent {
		if store == nil {
			return fmt.Errorf("run: agent %s: the store module is off in %s - a helper run saves its chat; enable the store module to run it", agentName, cfgPath)
		}
		if sessionID == "" {
			id, idErr := agent.NewSessionID()
			if idErr != nil {
				return fmt.Errorf("run: create helper session: %w", idErr)
			}
			if err := createHelperSession(ctx, store, id, agentName); err != nil {
				return err
			}
			sessionID = id
		} else {
			if _, err := store.GetSession(ctx, sessionID); err != nil {
				return fmt.Errorf("run: session %s: %w", sessionID, err)
			}
			msgs, herr := agent.SessionContext(ctx, store, sessionID)
			if herr != nil {
				return fmt.Errorf("run: session %s: %w", sessionID, herr)
			}
			history = msgs
		}
	} else if sessionID != "" {
		// session <id>: persist the run into the existing session (the wake contract). The
		// session must exist - a typo'd id must fail loud, not fork a new one.
		if store == nil {
			return fmt.Errorf("run: --session %s: the store module is off in %s - enable it to persist a run", sessionID, cfgPath)
		}
		if _, err := store.GetSession(context.Background(), sessionID); err != nil {
			return fmt.Errorf("run: --session %s: %w", sessionID, err)
		}
	}

	var userMsg core.Message
	if len(images) > 0 {
		userMsg = core.NewUserWithImages(prompt, images)
	} else {
		userMsg = core.NewUser(prompt)
	}
	messages := make([]core.Message, 0, len(history)+1)
	if len(history) > 0 {
		// A saved wire an interrupted run left with an unanswered call resumes in this run:
		// the call lands the interrupted result the chat's boot sweep gives a lost result,
		// so the follow-up continues the turn instead of sending a dangling wire.
		if resumed := unfinishedResumeCalls(history); len(resumed) > 0 {
			ctx = agent.WithResumeCalls(ctx, resumed)
		}
		messages = append(messages, history...)
	}
	messages = append(messages, userMsg)
	if sessionID != "" {
		ctx = agent.WithSessionID(ctx, sessionID)
		ctx = agent.WithTurnSink(ctx, agent.NewStoreTurnSink(store, sessionID, ""))
		ctx = agent.WithTurnSink(ctx, agents.WrapWakeSink(agent.RunTurnSink(ctx)))
		ctx = agent.WithPersistInput(ctx, []core.Message{userMsg})
	}
	var response strings.Builder
	for event := range ag.Run(ctx, messages, nil) {
		switch e := event.(type) {
		case core.StreamEvent:
			if chunk, ok := e.Event.(core.ResponseChunk); ok {
				response.WriteString(chunk.Content)
			}
		case core.AgentEnd:
			if e.Error != "" {
				err := fmt.Errorf("agent: %s", e.Error)
				if jsonAnswer {
					return emitJSON("run", nil, err)
				}
				return err
			}
		}
	}
	return printRunAnswer(agentName, response.String(), sessionID, namedAgent)
}

// runTailLines is how much of a shell-named agent run's answer a terminal keeps: the end
// of a long answer is the part a person reads, and the whole of it stays in the session.
const runTailLines = 40

// printRunAnswer prints one run's answer. Without a named agent - the prompt form, and
// every delegated child - it prints exactly what it printed before: the text, one
// newline, no header. A named agent's run names the agent and its saved session on stderr
// (so stdout stays the answer a pipe reads) and keeps the tail of a long answer.
func printRunAnswer(agentName, text, sessionID string, named bool) error {
	if !named {
		if jsonAnswer {
			return emitJSON("run", runRecord{Response: text, Session: sessionID}, nil)
		}
		fmt.Print(text)
		if text != "" && !strings.HasSuffix(text, "\n") {
			fmt.Println()
		}
		return nil
	}
	tail, cut := tailCut(text)
	if jsonAnswer {
		return emitJSON("run", runRecord{
			Agent: agentName, Response: tail, Session: sessionID, Cut: cut,
		}, nil)
	}
	fmt.Fprintf(os.Stderr, "[omega] running as agent %s\n", agentName)
	if sessionID != "" {
		fmt.Fprintf(os.Stderr, "[omega] session %s\n", sessionID)
	}
	if cut {
		fmt.Fprintf(os.Stderr, "[omega] result cut to its last %d lines\n", runTailLines)
	}
	fmt.Print(tail)
	if tail != "" && !strings.HasSuffix(tail, "\n") {
		fmt.Println()
	}
	return nil
}

// tailCut returns the last runTailLines lines of text, and whether it cut anything.
func tailCut(text string) (string, bool) {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(lines) <= runTailLines {
		return text, false
	}
	return strings.Join(lines[len(lines)-runTailLines:], "\n") + "\n", true
}

// splitRunAgent lifts a trailing agent name out of run's positional argv. The last word
// names an agent when it is a configured profile (`omega agents list`): the rest is the
// prompt. A word that names an agent home but no configured profile - a switched-off or
// half-created agent - answers a usage refusal naming the configured agents, so it never
// silently runs the prompt on the home agent. Any other last word is part of the prompt,
// exactly as before.
func splitRunAgent(cfg *Config, args []string) (string, []string, error) {
	if len(args) < 2 {
		return "", args, nil // a lone argument is the prompt, agent name or not
	}
	name := args[len(args)-1]
	names := configuredAgentNames(cfg)
	if containsString(names, name) {
		return name, args[:len(args)-1], nil
	}
	if agentHomeExists(omegaHome(), name) {
		return "", nil, usageRefusal(fmt.Errorf("run: agent %q is not configured - the agents are: %s",
			name, strings.Join(names, ", ")))
	}
	return "", args, nil
}

// splitRunHelper reads a helper run's agent and session id out of the positional argv:
//
//	omega run <task...> <agent>        the first run: the agent only
//	omega run <task...> <agent> <id>   a follow-up: the agent and the chat it continues
//
// The trailing word is read by splitRunAgent's rule first (a configured agent, or the
// switched-off-agent usage refusal). When the last word names no agent, the word before
// it is read as the agent of the id form, so `<agent> <typo'd id>` fails loud as an
// unknown session instead of running the prompt on the home agent. A word there that
// names an agent home but no configured profile answers the same usage refusal.
func splitRunHelper(cfg *Config, args []string) (name, id string, rest []string, err error) {
	if agentName, r, splitErr := splitRunAgent(cfg, args); splitErr != nil {
		return "", "", nil, splitErr
	} else if agentName != "" {
		return agentName, "", r, nil
	}
	if len(args) >= 2 {
		word := args[len(args)-2]
		if containsString(configuredAgentNames(cfg), word) {
			return word, strings.TrimSpace(args[len(args)-1]), args[:len(args)-2], nil
		}
		if agentHomeExists(omegaHome(), word) {
			return "", "", nil, usageRefusal(fmt.Errorf("run: agent %q is not configured - the agents are: %s",
				word, strings.Join(configuredAgentNames(cfg), ", ")))
		}
	}
	return "", "", args, nil
}

// configuredAgentNames is the roster a run may name: every agent home with a valid
// profile, minus the settings disabled.agents fold.
func configuredAgentNames(cfg *Config) []string {
	var names []string
	for _, p := range agent.LoadProfiles(omegaHome()) {
		if containsString(cfg.Disabled.Agents, p.Name) {
			continue
		}
		names = append(names, p.Name)
	}
	return names
}

// agentHomeExists reports whether word names a directory under the home's agents/: the
// shape of an agent that is switched off or badly configured, never of a prompt word.
func agentHomeExists(home, word string) bool {
	if word == "" || word == "." || word == ".." || strings.ContainsAny(word, `/\`) {
		return false
	}
	info, err := os.Stat(filepath.Join(home, "agents", word))
	return err == nil && info.IsDir()
}

// applyAgentRunLayer overlays agents/<name> onto cfg exactly as the delegated-child path
// does: the layer, then the caller-intent env re-asserts. The model override wins because
// layers apply AFTER applyEnv, so an agent layer defining provider.model would otherwise
// clobber it; the store pin is caller intent too (the delegate child).
func applyAgentRunLayer(cfg *Config, name string) error {
	if err := ApplyAgentLayer(cfg, omegaHome(), name); err != nil {
		return fmt.Errorf("agent layer %s: %w", name, err)
	}
	applyModelEnvOverride(cfg)
	applyDBPathEnvOverride(cfg)
	return nil
}

// omegaVersion is set via ldflags at build time:
//
// go build -ldflags "-X main.omegaVersion=v0.9.1-3c2ab0db"./cmd/omega
//
// go install builds carry no ldflags, so init falls back to the module
// version Go stamps into module-built binaries (debug.ReadBuildInfo),
// already trimmed to the short tag-hash shape.
var omegaVersion = ""

func init() {
	if omegaVersion == "" {
		omegaVersion = resolveVersionFromBuildInfo()
	}
}

// versionShapeRe is the one shape a version string may take.
var versionShapeRe = regexp.MustCompile(`^(v[0-9.]+(-nightly\.[0-9]+)?)(-[0-9a-f]{8})?$`)

// tagShapeRe is versionShapeRe without the hash suffix.
var tagShapeRe = regexp.MustCompile(`^(v[0-9]+\.[0-9]+\.[0-9]+)(-nightly\.[0-9]+)?$`)

// pseudoVersionRe matches the pseudo-versions the go command stamps into module-built.
var pseudoVersionRe = regexp.MustCompile(`^(v[0-9]+\.[0-9]+\.[0-9]+(?:-nightly\.[0-9]+)?)\.[0-9]+\.[0-9]+-([0-9a-f]+)$`)

// shortBuildVersion trims a version to the short shape (tag-hash).
func shortBuildVersion(v string) string {
	if m := pseudoVersionRe.FindStringSubmatch(v); m != nil && len(m[2]) >= 8 {
		return m[1] + "-" + m[2][:8]
	}
	if tagShapeRe.MatchString(v) {
		return v
	}
	return "dev"
}

// resolveVersionFromBuildInfo picks the module version for go install builds, trimmed.
func resolveVersionFromBuildInfo() string {
	if bi, ok := debug.ReadBuildInfo(); ok {
		if v := bi.Main.Version; v != "" && v != "(devel)" {
			return shortBuildVersion(v)
		}
	}
	return "dev"
}

// cmdHealth checks whether the server is reachable at the configured port.
func cmdHealth(configPath string) error {
	cfg, err := LoadConfig(resolveConfigPath(configPath))
	if err != nil {
		return err
	}
	host := os.Getenv("OMEGA_HEALTH_HOST")
	if host == "" {
		host = "localhost"
	}
	url := fmt.Sprintf("http://%s/health", net.JoinHostPort(host, strconv.Itoa(cfg.Server.Port)))
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		err = fmt.Errorf("server not reachable at %s: %w", url, err)
		if jsonAnswer {
			return emitJSON("health", healthRecord{URL: url, Status: "unreachable"}, err)
		}
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("server at %s returned %s", url, resp.Status)
		if jsonAnswer {
			return emitJSON("health", healthRecord{URL: url, Status: resp.Status}, err)
		}
		return err
	}
	if jsonAnswer {
		return emitJSON("health", healthRecord{URL: url, Status: "ok"}, nil)
	}
	fmt.Printf("ok: %s\n", url)
	return nil
}

// healthRecord is the `--json` answer of `omega health`.
type healthRecord struct {
	URL    string `json:"url"`
	Status string `json:"status"`
}

// serveRecord is the `--json` answer of `omega serve`: the boot it reached.
type serveRecord struct {
	URL    string `json:"url"`
	Config string `json:"config,omitempty"`
}

// runRecord is the `--json` answer of `omega run`: the assistant text, the session the
// run persisted into (the --session id, the helper chat it created or continued, or empty
// when it persisted nothing), and, when the argv named the agent, the agent it ran as.
// Cut says the text is the tail of a longer answer.
type runRecord struct {
	Agent    string `json:"agent,omitempty"`
	Response string `json:"response"`
	Session  string `json:"session,omitempty"`
	Cut      bool   `json:"cut,omitempty"`
}
