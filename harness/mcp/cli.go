package mcp

// cli.go: the mcp subcommand. The capsule registers the name at mount, exactly like
// crons and skills. Every write rides saveServerAndReload / deleteServerAndReload - the
// SAME law POST /mcp/save and POST /mcp/delete ride (validate, node splice, atomic
// write, bridge swap). The CLI adds no second writer: `omega mcp add` and a wire save
// land byte-identically in mcp.yaml. The bare word lists; the name is the first
// positional of every write verb (Go's flag package stops at the first non-flag
// argument, so a trailing name would swallow the flags), edit applies only the flags
// actually passed, and a leading-dash first argument is a usage error - never a guessed
// name. The two read verbs are one server deep: `omega mcp <server> list` opens one
// connection and lists that server's tools, `omega mcp call` runs one of them, both
// through the mcpListTools / mcpCallTool pair the bridge's tool surface uses.

import (
	"context"
	"encoding/json"
	"errors"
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
	Summary: "mcp servers: list, add, edit, delete, one server's tools, call",
	Usage: []string{
		"omega mcp [list]",
		"omega mcp <server> list",
		"omega mcp call <server> <tool> <arg-json>",
		"omega mcp add <name> [flags]",
		"omega mcp edit <name> [flags]",
		"omega mcp delete <name>",
	},
	Example: "omega mcp docs list",
	Verbs: []agent.VerbDoc{
		{Name: "list", Summary: "one server's tools, or every server's state", Usage: "omega mcp list | omega mcp <server> list", Example: "omega mcp list"},
		{Name: "call", Summary: "call one tool on one server", Usage: "omega mcp call <server> <tool> <arg-json>", Example: `omega mcp call docs echo '{"text":"hi"}'`},
		{Name: "add", Summary: "create a server entry", Usage: "omega mcp add <name> [flags]", Example: "omega mcp add docs --command /usr/local/bin/mcp-docs"},
		{Name: "edit", Summary: "change the named entry (only the flags you pass)", Usage: "omega mcp edit <name> [flags]", Example: "omega mcp edit docs --enabled=false"},
		{Name: "delete", Summary: "remove an entry (its connections close on the swap)", Usage: "omega mcp delete <name>", Example: "omega mcp delete docs"},
	},
	Notes: []string{
		"`omega mcp <server> list` names one configured server's tools; `omega mcp",
		"call` runs one of them. The first word is a verb when it names one and a",
		"server otherwise, so a bare `omega mcp list` stays the server table.",
		"",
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
		case "call":
			return mcpCall(p, rest, jsonMode)
		case "add":
			return mcpAdd(p, rest, jsonMode)
		case "edit":
			return mcpEdit(p, rest, jsonMode)
		case "delete":
			return mcpDelete(p, rest, jsonMode)
		default:
			// The first word of `omega mcp <server> list` is a configured server, not a
			// verb. A word that is neither answers one refusal naming the servers it
			// could have meant: an unconfigured name is not a silent miss.
			if _, ok := p.ServerEntry(sub); ok {
				return mcpServerTools(p, sub, rest, jsonMode)
			}
			fmt.Fprint(os.Stderr, mcpHelp)
			if names := mcpConfiguredNames(p); len(names) > 0 {
				return mcpUsage(fmt.Errorf("unknown mcp subcommand %q - configured servers: %s", sub, strings.Join(names, ", ")))
			}
			return mcpUsage(fmt.Errorf("unknown mcp subcommand %q - no servers configured (omega mcp add <name> ...)", sub))
		}
	}
}

// mcpRefusal is a usage refusal that names its own exit code, so an unknown server or a
// switched-off entry answers 2 like the host's other usage answers without this capsule
// importing the host.
type mcpRefusal struct{ err error }

func (e *mcpRefusal) Error() string { return e.err.Error() }
func (e *mcpRefusal) Unwrap() error { return e.err }
func (e *mcpRefusal) ExitCode() int { return 2 }

func mcpUsage(err error) error { return &mcpRefusal{err: err} }

// mcpServerOff is the not-available answer for an entry switched off in mcp.yaml: the
// shape the host uses for a module switched off in settings, and the same exit code. A
// switched-off server is not available, not a server that fails.
func mcpServerOff(name string) error {
	return mcpUsage(fmt.Errorf("%s is not available: it is switched off (enabled: false in mcp.yaml)", name))
}

// mcpConfiguredNames is the configured roster, for the refusal that names what a mistyped
// server could have been.
func mcpConfiguredNames(p *Plugin) []string {
	var names []string
	if active := p.activeBridge(); active != nil {
		for _, s := range active.Status().Servers {
			names = append(names, s.Name)
		}
	}
	return names
}

// mcpCLIEntry resolves one configured server for a read verb. A name the config does not
// carry and an entry switched off are both refusals with exit code 2.
func mcpCLIEntry(p *Plugin, label, name string) (serverConfig, error) {
	sc, ok := p.ServerEntry(name)
	if !ok {
		if names := mcpConfiguredNames(p); len(names) > 0 {
			return serverConfig{}, mcpUsage(fmt.Errorf("%s: no configured server %q (configured: %s)", label, name, strings.Join(names, ", ")))
		}
		return serverConfig{}, mcpUsage(fmt.Errorf("%s: no configured server %q (no servers configured - omega mcp add <name> ...)", label, name))
	}
	if !sc.isEnabled() {
		return serverConfig{}, mcpServerOff(name)
	}
	return sc, nil
}

// dialServer opens one fresh connection to a configured entry, the same two constructors
// the bridge's connect uses. The verb closes it: a command never outlives its answer and
// never holds a server open.
func dialServer(sc serverConfig) (MCPConn, error) {
	switch {
	case sc.URL != "":
		return newHTTPServer(sc.Name, sc.URL, sc.Headers)
	case sc.Command != "":
		return newStdioServer(sc.Name, sc.Command, sc.Args, sc.Env)
	}
	return nil, fmt.Errorf("server %q carries neither a command nor a url - fix it with `omega mcp edit %s`", sc.Name, sc.Name)
}

// mcpToolRow is one tool in the `--json` answer of a server's tool list.
type mcpToolRow struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// mcpServerToolsResult is the `--json` answer of `omega mcp <server> list`.
type mcpServerToolsResult struct {
	Server string       `json:"server"`
	Tools  []mcpToolRow `json:"tools"`
}

// mcpCallAnswer is the `--json` answer of `omega mcp call`: the tool's answer as text.
type mcpCallAnswer struct {
	Server string `json:"server"`
	Tool   string `json:"tool"`
	Text   string `json:"text"`
}

// mcpServerTools lists one configured server's tools: the name and the one-line
// description the server reports.
func mcpServerTools(p *Plugin, name string, rest []string, jsonMode bool) error {
	if len(rest) != 1 || rest[0] != "list" {
		return mcpUsage(fmt.Errorf("usage: omega mcp %s list (omega mcp --help lists every form)", name))
	}
	sc, err := mcpCLIEntry(p, "mcp "+name+" list", name)
	if err != nil {
		return err
	}
	conn, err := dialServer(sc)
	if err != nil {
		return fmt.Errorf("mcp %s list: %w", name, err)
	}
	defer conn.close()
	tools, err := mcpListTools(context.Background(), conn)
	if err != nil {
		return fmt.Errorf("mcp %s list: %w", name, err)
	}
	if jsonMode {
		rows := make([]mcpToolRow, 0, len(tools))
		for _, t := range tools {
			rows = append(rows, mcpToolRow{Name: t.Name, Description: t.Description})
		}
		return agent.AnswerJSON(os.Stdout, "mcp "+name+" list", mcpServerToolsResult{Server: name, Tools: rows}, nil)
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "TOOL	DESCRIPTION")
	for _, t := range tools {
		desc := t.Description
		if desc == "" {
			desc = "-"
		}
		fmt.Fprintf(tw, "%s	%s\n", t.Name, desc)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	fmt.Printf("(%d tool(s) on %s)\n", len(tools), name)
	return nil
}

// mcpCall runs one tool on one configured server and prints the server's answer. The
// argument is a JSON object, the shape tools/call takes on the wire; a tool that answers
// isError is the verb's error, the same reading the bridge's tool surface takes.
func mcpCall(p *Plugin, args []string, jsonMode bool) error {
	const grammar = "usage: omega mcp call <server> <tool> <arg-json> (omega mcp --help)"
	if len(args) < 3 {
		return mcpUsage(errors.New(grammar))
	}
	if len(args) > 3 {
		return mcpUsage(fmt.Errorf("mcp call: unexpected argument %q (%s)", args[3], grammar))
	}
	name, tool := args[0], args[1]
	sc, err := mcpCLIEntry(p, "mcp call", name)
	if err != nil {
		return err
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(args[2]), &payload); err != nil {
		return mcpUsage(fmt.Errorf("mcp call: the argument must be a JSON object: %v (%s)", err, grammar))
	}
	conn, err := dialServer(sc)
	if err != nil {
		return fmt.Errorf("mcp call %s %s: %w", name, tool, err)
	}
	defer conn.close()
	text, isErr, err := mcpCallTool(context.Background(), conn, tool, payload)
	if err != nil {
		return fmt.Errorf("mcp call %s %s: %w", name, tool, err)
	}
	if isErr {
		toolErr := errors.New(text)
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "mcp call", nil, toolErr)
		}
		return toolErr
	}
	if jsonMode {
		return agent.AnswerJSON(os.Stdout, "mcp call", mcpCallAnswer{Server: name, Tool: tool, Text: text}, nil)
	}
	fmt.Println(strings.TrimRight(text, "\n"))
	return nil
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
