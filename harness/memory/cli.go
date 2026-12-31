package memory

// cli.go: the memory subcommand. Four verbs over the two stores the memory tools already
// own - add, replace, remove and status - with --target naming the store: `memory` (the
// default, the agent's notes) or `user` (the user profile). Every write calls the same
// FileMemory method the tool calls, against the same file, so a change made from a shell
// is a change the model reads on its next session, and the other way round. The store's
// own checks (the unique-substring rule of replace and remove, the character limit) are
// the ones a refused command reports: nothing here reaches around them.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/harness/datadir"
)

// memoryDoc is the command's whole description: the one line the global help shows, the
// usage, ONE example and the verbs. Help renders from it and the registry carries the
// same record, so `omega memory --help`, the walker and the later generated skill read
// one entry.
var memoryDoc = agent.CommandDoc{
	Name:    "memory",
	Summary: "persistent memory: add, replace, remove, status (see: omega memory --help)",
	Usage: []string{
		"omega memory add <content> [--target memory|user]",
		"omega memory replace --old <text> <content> [--target memory|user]",
		"omega memory remove --old <text> [--target memory|user]",
		"omega memory status [--target memory|user]",
	},
	Example: `omega memory add --target user "prefers short answers"`,
	Verbs: []agent.VerbDoc{
		{Name: "add", Summary: "append one entry to a store", Usage: "omega memory add [--target memory|user] <content>", Example: `omega memory add "the deploy lane needs a reboot"`},
		{Name: "replace", Summary: "swap the entry matching --old for new content", Usage: "omega memory replace --old <text> [--target memory|user] <content>", Example: `omega memory replace --old "deploy lane" "the deploy lane needs a reboot"`},
		{Name: "remove", Summary: "delete the entry matching --old", Usage: "omega memory remove --old <text> [--target memory|user]", Example: `omega memory remove --old "the deploy lane needs a reboot"`},
		{Name: "status", Summary: "the store's state: target, enabled, limit, usage", Usage: "omega memory status [--target memory|user]", Example: "omega memory status --target user"},
	},
	Notes: []string{
		"--target names the store: 'memory' (agent notes, the default) or 'user'",
		"(the user profile).",
		"",
		"The verbs write the files the memory.add, memory.replace and memory.remove",
		"tools write, under the same character limit; replace and remove match one",
		"entry on a unique substring, exactly as the tools do.",
	},
}

// memoryHelp is the command's own help: `omega memory --help` prints it.
var memoryHelp = memoryDoc.HelpText()

// memorySubcommand is the registration: one record, one handler.
func memorySubcommand(cfg Config) agent.Subcommand {
	return agent.Subcommand{CommandDoc: memoryDoc, Handler: cmdMemory(cfg)}
}

// cmdMemory dispatches one memory verb. The argv after the command name is the capsule's
// own: --json and every verb flag are read here, in any position.
func cmdMemory(cfg Config) func([]string) error {
	return func(argv []string) error {
		args, jsonMode := agent.SplitJSONFlag(argv)
		if len(args) == 0 {
			if jsonMode {
				return agent.AnswerJSON(os.Stdout, "memory", nil,
					fmt.Errorf("omega memory takes a verb: add, replace, remove or status"))
			}
			fmt.Print(memoryHelp)
			return nil
		}
		verb, rest := args[0], args[1:]
		if agent.IsHelpToken(verb) {
			fmt.Print(memoryHelp)
			return nil
		}
		if v, ok := memoryDoc.FindVerb(verb); ok && len(rest) > 0 && agent.IsHelpToken(rest[0]) {
			fmt.Print(memoryDoc.VerbHelpText(v))
			return nil
		}
		fm, buildErr := cliMemory(cfg)
		if buildErr != nil {
			return buildErr
		}
		switch verb {
		case "add", "replace", "remove":
			return memoryWrite(fm, verb, rest, jsonMode)
		case "status":
			return memoryStatus(fm, rest, jsonMode)
		default:
			fmt.Fprint(os.Stderr, memoryHelp)
			return fmt.Errorf("unknown memory subcommand %q (want add, replace, remove or status)", verb)
		}
	}
}

// memoryAnswer is the `--json` result of a write: the store the verb changed, its usage
// after the change and how many entries it now holds.
type memoryAnswer struct {
	Target  string `json:"target"`
	Usage   string `json:"usage"`
	Entries int    `json:"entries"`
}

// memoryStatusAnswer is the `--json` result of status: the store read and its state.
type memoryStatusAnswer struct {
	Target  string `json:"target"`
	Enabled bool   `json:"enabled"`
	Limit   int    `json:"limit"`
	Used    int    `json:"used"`
	Usage   string `json:"usage"`
}

// memoryWrite runs one write verb: the target, then the old_text for the verbs that match
// an entry, then the content as the remaining words.
func memoryWrite(fm *FileMemory, verb string, args []string, jsonMode bool) error {
	target, args, err := takeMemoryOpt(args, "--target", targetMemory)
	if err != nil {
		return err
	}
	if err := validTarget(target); err != nil {
		return err
	}
	oldText := ""
	if verb != "add" {
		oldText, args, err = takeMemoryOpt(args, "--old", "")
		if err != nil {
			return err
		}
	}
	if err := noStrayFlags("memory "+verb, args); err != nil {
		return err
	}
	content := strings.Join(args, " ")

	var usage string
	switch verb {
	case "add":
		usage, err = fm.Add(target, content)
	case "replace":
		usage, err = fm.Replace(target, oldText, content)
	case "remove":
		usage, err = fm.Remove(target, oldText)
	}
	if err != nil {
		// The store's own refusal, verbatim: a limit, a missing entry, an ambiguous
		// substring, a switched-off store. The plain path prints it as the command's
		// error; the switch answers the same text as an ok-false object.
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "memory "+verb, memoryAnswer{Target: target}, err)
		}
		return err
	}
	entries, _ := fm.List(target)
	if jsonMode {
		return agent.AnswerJSON(os.Stdout, "memory "+verb, memoryAnswer{
			Target: target, Usage: usage, Entries: len(entries),
		}, nil)
	}
	fmt.Printf("[memory] %s: %s\n", target, usage)
	return nil
}

// memoryStatus reports the store it read: whether it is enabled, its character limit and
// its current usage.
func memoryStatus(fm *FileMemory, args []string, jsonMode bool) error {
	target, args, err := takeMemoryOpt(args, "--target", targetMemory)
	if err != nil {
		return err
	}
	if err := validTarget(target); err != nil {
		return err
	}
	if len(args) != 0 {
		return fmt.Errorf("memory status: unexpected argument %q (omega memory status --help)", args[0])
	}
	entries, _ := fm.List(target)
	used, limit := fm.entriesChars(entries), fm.targetLimit(target)
	ans := memoryStatusAnswer{
		Target:  target,
		Enabled: fm.targetEnabled(target),
		Limit:   limit,
		Used:    used,
		Usage:   fm.usageStr(used, limit),
	}
	if jsonMode {
		return agent.AnswerJSON(os.Stdout, "memory status", ans, nil)
	}
	fmt.Printf("target:  %s\n", ans.Target)
	fmt.Printf("enabled: %v\n", ans.Enabled)
	fmt.Printf("limit:   %s chars\n", agent.FormatNumber(ans.Limit))
	fmt.Printf("usage:   %s\n", ans.Usage)
	return nil
}

// takeMemoryOpt lifts one value flag (--target, --old) out of a verb's argv wherever it
// sits, so `omega memory add --target user "..."` and `omega memory add "..." --target
// user` are one command. A flag with no value is its own error, never the next word.
func takeMemoryOpt(args []string, flag, fallback string) (string, []string, error) {
	value := fallback
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == flag:
			if i+1 >= len(args) {
				return "", nil, fmt.Errorf("%s requires a value", flag)
			}
			value = args[i+1]
			i++
		case strings.HasPrefix(args[i], flag+"="):
			value = strings.TrimPrefix(args[i], flag+"=")
		default:
			out = append(out, args[i])
		}
	}
	return value, out, nil
}

// validTarget keeps a typo'd store from silently reading the other one.
func validTarget(target string) error {
	if target != targetMemory && target != targetUser {
		return fmt.Errorf("--target %q: want %s or %s", target, targetMemory, targetUser)
	}
	return nil
}

// noStrayFlags refuses an unknown long flag instead of folding it into the content: a
// typo in --target must fail loud, not save the flag as memory. A word that merely starts
// with one dash is content (a negative number is a fact like any other).
func noStrayFlags(verb string, args []string) error {
	for _, a := range args {
		if strings.HasPrefix(a, "--") {
			return fmt.Errorf("%s: unknown flag %q (omega %s --help lists them)", verb, a, verb)
		}
	}
	return nil
}

// cliMemory builds the store a terminal command reads and writes. The paths resolve the
// way the host resolves them for the tools - the two default file names rooted at the
// omega home - so a command and the memory tools touch one file. An explicit path in
// config.yaml passes through untouched.
func cliMemory(cfg Config) (*FileMemory, error) {
	home := datadir.Home()
	if home == "" {
		return nil, fmt.Errorf("memory: omega home not determinable - set OMEGA_HOME")
	}
	def := Default()
	if cfg.File == "" {
		cfg.File = def.File
	}
	if cfg.UserProfileFile == "" {
		cfg.UserProfileFile = def.UserProfileFile
	}
	if cfg.File == def.File {
		cfg.File = filepath.Join(home, def.File)
	}
	if cfg.UserProfileFile == def.UserProfileFile {
		cfg.UserProfileFile = filepath.Join(home, def.UserProfileFile)
	}
	// The command reads and writes main's files at the home root: the pair rides the
	// config so a status line and a prompt section agree on which file they mean.
	cfg.Home = home
	return NewFileMemory(cfg), nil
}
