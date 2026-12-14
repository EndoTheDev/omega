package mcp

// cli.go: the mcp subcommand. The capsule registers the name at mount, exactly like
// crons and skills. Every write rides saveServerAndReload / deleteServerAndReload - the
// SAME law POST /mcp/save and POST /mcp/delete ride (validate, node splice, atomic
// write, bridge swap). The CLI adds no second writer: `omega mcp add` and a wire save
// land byte-identically in mcp.yaml. The bare word lists; the name is the first
// positional of every write verb (Go's flag package stops at the first non-flag
// argument, so a trailing name would swallow the flags), edit applies only the flags
// actually passed, and a leading-dash first argument is a usage error - never a guessed
// name.

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/EndoTheDev/omega/agent"
)

// mcpDoc is the command's whole description: the one line the global help shows, the
// usage, ONE example and the verbs. Help renders from it and the registry carries the
// same record.
var mcpDoc = agent.CommandDoc{
	Name:    "mcp",
	Summary: "mcp servers: list, add, edit, delete (see: omega mcp --help)",
	Usage: []string{
		"omega mcp [list]",
		"omega mcp add <name> [flags]",
		"omega mcp edit <name> [flags]",
		"omega mcp delete <name>",
	},
	Example: "omega mcp add docs --command /usr/local/bin/mcp-docs",
	Verbs: []agent.VerbDoc{
		{Name: "list", Summary: "server table: name, transport, state, tools, error", Usage: "omega mcp list", Example: "omega mcp list"},
		{Name: "add", Summary: "create a server entry", Usage: "omega mcp add <name> [flags]", Example: "omega mcp add docs --command /usr/local/bin/mcp-docs"},
		{Name: "edit", Summary: "change the named entry (only the flags you pass)", Usage: "omega mcp edit <name> [flags]", Example: "omega mcp edit docs --enabled=false"},
		{Name: "delete", Summary: "remove an entry (its connections close on the swap)", Usage: "omega mcp delete <name>", Example: "omega mcp delete docs"},
	},
	Notes: []string{
		"Entry flags (add/edit):",
		"  --command <path>     stdio transport: the MCP server executable",
		"  --arg <value>        one stdio argument (repeat the flag; replaces the list on edit)",
		"  --env <KEY=VALUE>    one stdio env var (repeat; edit merges key by key)",
		"  --url <url>          http transport: the Streamable HTTP endpoint (http/https)",
		"  --header <K:V>       one http header (repeat; edit merges key by key)",
		"  --enabled[=false]    whether the bridge connects this server (add default: true)",
		"",
		"A command entry and a url entry are exclusive; args/env belong to stdio,",
		"headers to http. Writes land in the mcp.yaml the loader reads under the",
		"canonical layout (block style, fixed field order, comments only above the",
		"top-level keys), atomically, then the live bridge swaps - no",
		"restart. Adding on a home with no mcp.yaml creates <home>/config/mcp.yaml.",
	},
}

// mcpHelp is the command's own help: `omega mcp --help` prints it.
var mcpHelp = mcpDoc.HelpText()

// mcpSubcommand is the registration: one record, one handler.
func mcpSubcommand(p *Plugin) agent.Subcommand {
	return agent.Subcommand{CommandDoc: mcpDoc, Handler: cmdMCP(p)}
}

func cmdMCP(p *Plugin) func([]string) error {
	return func(argv []string) error {
		args, jsonMode := agent.SplitJSONFlag(argv)
		if len(args) == 0 {
			return mcpList(p, os.Stdout, jsonMode)
		}
		sub, rest := args[0], args[1:]
		if agent.IsHelpToken(sub) {
			fmt.Print(mcpHelp)
			return nil
		}
		if v, ok := mcpDoc.FindVerb(sub); ok && len(rest) > 0 && agent.IsHelpToken(rest[0]) {
			fmt.Print(mcpDoc.VerbHelpText(v))
			return nil
		}
		switch sub {
		case "list":
			if len(rest) != 0 {
				return fmt.Errorf("mcp list: unexpected argument %q (list takes none, omega mcp --help lists them)", rest[0])
			}
			return mcpList(p, os.Stdout, jsonMode)
		case "add":
			return mcpAdd(p, rest, jsonMode)
		case "edit":
			return mcpEdit(p, rest, jsonMode)
		case "delete":
			return mcpDelete(p, rest, jsonMode)
		default:
			fmt.Fprint(os.Stderr, mcpHelp)
			return fmt.Errorf("unknown mcp subcommand %q", sub)
		}
	}
}

func mcpList(p *Plugin, w io.Writer, jsonMode bool) error {
	rep := StatusReport{Source: "none", Servers: []ServerStatus{}}
	if active := p.activeBridge(); active != nil {
		rep = active.Status()
	}
	if jsonMode {
		return agent.AnswerJSON(w, "mcp list", rep, nil)
	}
	if len(rep.Servers) == 0 {
		fmt.Fprintf(w, "[mcp] no servers configured (source: %s)\n", rep.Source)
		return nil
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tTRANSPORT\tENABLED\tSTATE\tTOOLS\tERROR")
	for _, s := range rep.Servers {
		state := "connected"
		switch {
		case !s.Enabled:
			state = "disabled"
		case s.Error != "":
			state = "error"
		}
		tools := "-"
		if len(s.Tools) != 0 {
			tools = strings.Join(s.Tools, ",")
		}
		errText := s.Error
		if errText == "" {
			errText = "-"
		}
		fmt.Fprintf(tw, "%s\t%s\t%v\t%s\t%s\t%s\n", s.Name, s.Transport, s.Enabled, state, tools, errText)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(w, "(%d server(s), source: %s)\n", len(rep.Servers), rep.Source)
	return nil
}

type listValue []string

func (l *listValue) String() string { return strings.Join(*l, ",") }

func (l *listValue) Set(v string) error {
	*l = append(*l, v)
	return nil
}

type mcpFlags struct {
	command string
	args    listValue
	env     listValue
	url     string
	headers listValue
	enabled bool
}

func parseMCPArgs(args []string) (*mcpFlags, []string, *flag.FlagSet, error) {
	f := &mcpFlags{enabled: true}
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.StringVar(&f.command, "command", "", "stdio server executable")
	fs.Var(&f.args, "arg", "stdio argument (repeatable)")
	fs.Var(&f.env, "env", "stdio env var KEY=VALUE (repeatable)")
	fs.StringVar(&f.url, "url", "", "http endpoint (http/https)")
	fs.Var(&f.headers, "header", "http header K:V (repeatable)")
	fs.BoolVar(&f.enabled, "enabled", true, "whether the bridge connects this server")
	err := fs.Parse(args)
	if err != nil {
		return nil, nil, nil, err
	}
	return f, fs.Args(), fs, nil
}

func serverName(verb string, args []string) (string, []string, error) {
	if len(args) == 0 {
		return "", nil, fmt.Errorf("usage: omega mcp %s <name> [flags] (omega mcp --help lists them)", verb)
	}
	if strings.HasPrefix(args[0], "-") {
		return "", nil, fmt.Errorf("usage: omega mcp %s <name> [flags] - the server name comes first", verb)
	}
	return args[0], args[1:], nil
}

// splitPairs turns repeated KEY=VALUE / K:V flags into a map. A value without the
// separator is a usage error naming the flag - never a silent drop.
func splitPairs(flagName, sep string, values []string) (map[string]string, error) {
	if len(values) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(values))
	for _, v := range values {
		k, val, ok := strings.Cut(v, sep)
		k = strings.TrimSpace(k)
		if !ok || k == "" {
			return nil, fmt.Errorf("--%s %q: expected KEY%sVALUE", flagName, v, sep)
		}
		out[k] = val
	}
	return out, nil
}

func mcpAdd(p *Plugin, args []string, jsonMode bool) error {
	name, flagArgs, err := serverName("add", args)
	if err != nil {
		return err
	}
	f, pos, _, err := parseMCPArgs(flagArgs)
	if err != nil {
		return err
	}
	if len(pos) != 0 {
		return fmt.Errorf("mcp add: unexpected argument %q (only the name is positional)", pos[0])
	}
	env, err := splitPairs("env", "=", f.env)
	if err != nil {
		return err
	}
	headers, err := splitPairs("header", ":", f.headers)
	if err != nil {
		return err
	}
	enabled := f.enabled
	sc := serverConfig{
		Name:    name,
		Command: f.command,
		Args:    f.args,
		Env:     env,
		URL:     f.url,
		Headers: headers,
		Enabled: &enabled,
	}
	rep, writeErr, reloadErr := p.saveServerAndReload(sc)
	if writeErr != nil {
		err := fmt.Errorf("mcp add %s: %w", name, writeErr)
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "mcp add", nil, err)
		}
		return err
	}
	if reloadErr != nil {
		err := fmt.Errorf("mcp add %s: reload: %w", name, reloadErr)
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "mcp add", nil, err)
		}
		return err
	}
	if jsonMode {
		return agent.AnswerJSON(os.Stdout, "mcp add", mcpSavedResult(rep, name), nil)
	}
	printMCPSaved(rep, name)
	return nil
}

// mcpEdit changes the named entry. The current definition is the base - only flags the
// operator actually passed are applied, so `omega mcp edit docs --enabled=false` never
// rewrites the command or the args.
func mcpEdit(p *Plugin, args []string, jsonMode bool) error {
	name, flagArgs, err := serverName("edit", args)
	if err != nil {
		return err
	}
	f, pos, fs, err := parseMCPArgs(flagArgs)
	if err != nil {
		return err
	}
	if len(pos) != 0 {
		return fmt.Errorf("mcp edit: unexpected argument %q (only the name is positional)", pos[0])
	}
	existing, ok := p.ServerEntry(name)
	if !ok {
		return fmt.Errorf("mcp edit: no server %q in the live config", name)
	}
	sc := existing
	changed := false
	var editErr error
	fs.Visit(func(fl *flag.Flag) {
		changed = true
		switch fl.Name {
		case "command":
			sc.Command = f.command
		case "arg":
			sc.Args = append([]string(nil), f.args...)
		case "env":
			env, err := splitPairs("env", "=", f.env)
			if err != nil {
				editErr = err
				return
			}
			merged := make(map[string]string, len(sc.Env)+len(env))
			for k, v := range sc.Env {
				merged[k] = v
			}
			for k, v := range env {
				merged[k] = v
			}
			sc.Env = merged
		case "url":
			sc.URL = f.url
		case "header":
			headers, err := splitPairs("header", ":", f.headers)
			if err != nil {
				editErr = err
				return
			}
			merged := make(map[string]string, len(sc.Headers)+len(headers))
			for k, v := range sc.Headers {
				merged[k] = v
			}
			for k, v := range headers {
				merged[k] = v
			}
			sc.Headers = merged
		case "enabled":
			enabled := f.enabled
			sc.Enabled = &enabled
		}
	})
	if editErr != nil {
		return editErr
	}
	if !changed {
		return fmt.Errorf("mcp edit %s: nothing to change - pass at least one entry flag (omega mcp --help lists them)", name)
	}
	rep, writeErr, reloadErr := p.saveServerAndReload(sc)
	if writeErr != nil {
		err := fmt.Errorf("mcp edit %s: %w", name, writeErr)
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "mcp edit", nil, err)
		}
		return err
	}
	if reloadErr != nil {
		err := fmt.Errorf("mcp edit %s: reload: %w", name, reloadErr)
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "mcp edit", nil, err)
		}
		return err
	}
	if jsonMode {
		return agent.AnswerJSON(os.Stdout, "mcp edit", mcpSavedResult(rep, name), nil)
	}
	printMCPSaved(rep, name)
	return nil
}

func mcpDelete(p *Plugin, args []string, jsonMode bool) error {
	name, rest, err := serverName("delete", args)
	if err != nil {
		return err
	}
	if len(rest) != 0 {
		return fmt.Errorf("mcp delete: unexpected argument %q (only the name is positional)", rest[0])
	}
	rep, writeErr, reloadErr := p.deleteServerAndReload(name)
	if writeErr != nil {
		err := fmt.Errorf("mcp delete %s: %w", name, writeErr)
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "mcp delete", nil, err)
		}
		return err
	}
	if reloadErr != nil {
		err := fmt.Errorf("mcp delete %s: reload: %w", name, reloadErr)
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "mcp delete", nil, err)
		}
		return err
	}
	if jsonMode {
		return agent.AnswerJSON(os.Stdout, "mcp delete", mcpDeletedResult{Deleted: name, Remaining: len(rep.Servers)}, nil)
	}
	fmt.Printf("deleted server %q; %d server(s) remain\n", name, len(rep.Servers))
	return nil
}

// savedMCPResult is the add/edit answer: the landed row plus the server count.
type savedMCPResult struct {
	Server *ServerStatus `json:"server,omitempty"`
	Name   string        `json:"name"`
	Count  int           `json:"servers"`
}

// mcpDeletedResult is the delete answer.
type mcpDeletedResult struct {
	Deleted   string `json:"deleted"`
	Remaining int    `json:"servers"`
}

func mcpSavedResult(rep StatusReport, name string) savedMCPResult {
	res := savedMCPResult{Name: name, Count: len(rep.Servers)}
	for _, s := range rep.Servers {
		if s.Name == name {
			row := s
			res.Server = &row
			break
		}
	}
	return res
}

// printMCPSaved reports the landed row (the same truth the HTTP route answers).
func printMCPSaved(rep StatusReport, name string) {
	for _, s := range rep.Servers {
		if s.Name != name {
			continue
		}
		state := "connected"
		switch {
		case !s.Enabled:
			state = "disabled"
		case s.Error != "":
			state = "error: " + s.Error
		}
		fmt.Printf("saved server %q: transport=%s, enabled=%v, state=%s, tools=%d\n",
			s.Name, s.Transport, s.Enabled, state, len(s.Tools))
		return
	}
	fmt.Printf("saved server %q\n", name)
}
