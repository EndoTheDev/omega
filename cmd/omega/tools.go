package main

// cmd/omega/tools.go: the tools subcommand.

import (
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// toolsHelp is the command's own help, read from the built-in command table.
var toolsHelp = builtinHelp("tools")

// cmdTools is the subcommand handler.
func cmdTools(args []string) error {
	sub, rest := "list", args
	named := false
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub, rest = args[0], args[1:]
		named = true
	}
	// A verb named before the help token gets its own help; a bare --help is the
	// command's.
	if named && len(rest) > 0 && helpTokenIndex(rest) == 0 {
		if doc, ok := builtinDoc("tools"); ok {
			if v, found := doc.FindVerb(sub); found {
				fmt.Print(doc.VerbHelpText(v))
				return nil
			}
		}
		fmt.Print(toolsHelp)
		return nil
	}
	if helpTokenIndex(args) >= 0 {
		fmt.Print(toolsHelp)
		return nil
	}
	switch sub {
	case "list":
		return toolsList(rest, os.Stdout)
	case "enable":
		return toolsToggle(rest, true, os.Stdout)
	case "disable":
		return toolsToggle(rest, false, os.Stdout)
	case "help":
		fmt.Print(toolsHelp)
		return nil
	default:
		fmt.Fprint(os.Stderr, toolsHelp)
		return fmt.Errorf("unknown tools subcommand %q", sub)
	}
}

// toolRow is one listing row.
type toolRow struct {
	Name     string
	State    string
	Origin   string
	Brief    string
	Disabled bool
}

// toolRows renders the fold-aware inventory: every registered tool with its enable flag
// stamped from the fold, name-sorted. The input is the mount Context's extension
// inventory (the full registry, before the fold filters the loop's union), so a
// disabled tool keeps its row - exactly the law GET /tools?disabled=1 follows.
func toolRows(infos []core.ExtensionInfo, disabled []string) []toolRow {
	var rows []toolRow
	for _, info := range core.StampDisabledTools(infos, disabled) {
		for _, t := range info.ToolList {
			state := "enabled"
			if t.Disabled {
				state = "disabled"
			}
			rows = append(rows, toolRow{
				Name:     t.Name,
				State:    state,
				Origin:   info.Name,
				Brief:    toolBrief(t.Description),
				Disabled: t.Disabled,
			})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	return rows
}

// toolBrief is the one-line listing form of a description.
func toolBrief(desc string) string {
	for _, line := range strings.Split(desc, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if len(line) > 60 {
			return line[:57] + "..."
		}
		return line
	}
	return ""
}

// toolsListResult is the `--json` answer of `omega tools list`.
type toolsListResult struct {
	Tools    []toolJSONRow `json:"tools"`
	Disabled int           `json:"disabled"`
}

// toolJSONRow is one tool in a `--json` answer.
type toolJSONRow struct {
	Name        string `json:"name"`
	State       string `json:"state"`
	Extension   string `json:"extension"`
	Description string `json:"description,omitempty"`
}

// toolsList prints the inventory.
func toolsList(args []string, w io.Writer) error {
	if extra := stripConfigFlag(args); len(extra) > 0 {
		return fmt.Errorf("tools list takes no arguments (got %q)", extra[0])
	}
	cfgPath := resolveConfigPath(parseConfigFlag(args))
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		return fmt.Errorf("%s: %w", cfgPath, err)
	}
	reg, pctx, err := mountRegistry(cfg)
	if err != nil {
		return err
	}
	rows := toolRows(core.StampToolDescriptions(pctx.Inventory(), pctx.ToolDescriptions), pctx.DisabledTools)
	_ = agent.DismountAll(reg, pctx)

	if jsonAnswer {
		out := toolsListResult{Tools: make([]toolJSONRow, 0, len(rows))}
		for _, r := range rows {
			if r.Disabled {
				out.Disabled++
			}
			out.Tools = append(out.Tools, toolJSONRow{Name: r.Name, State: r.State, Extension: r.Origin, Description: r.Brief})
		}
		return emitJSON("tools list", out, nil)
	}
	if len(rows) == 0 {
		fmt.Fprintln(w, "[no tools registered]")
		return nil
	}
	nameWidth, originWidth := 0, len("EXTENSION")
	for _, r := range rows {
		if len(r.Name) > nameWidth {
			nameWidth = len(r.Name)
		}
		if len(r.Origin) > originWidth {
			originWidth = len(r.Origin)
		}
	}
	fmt.Fprintf(w, "%-*s  %-8s  %-*s  %s\n", nameWidth, "TOOL", "STATE", originWidth, "EXTENSION", "DESCRIPTION")
	disabled := 0
	for _, r := range rows {
		if r.Disabled {
			disabled++
		}
		fmt.Fprintf(w, "%-*s  %-8s  %-*s  %s\n", nameWidth, r.Name, r.State, originWidth, r.Origin, r.Brief)
	}
	fmt.Fprintf(w, "\n%d tools, %d disabled. omega tools disable <name> | omega tools enable <name>\n", len(rows), disabled)
	return nil
}

// toolsToggle applies one enable/disable. Disabling validates the name against the
// mounted registry (an unknown name would persist a dead fold entry that no listing
// could ever show); enabling never validates - a name whose registry entry has moved on
// must still be cleanable out of the fold by hand-typed name.
func toolsToggle(args []string, enabled bool, w io.Writer) error {
	pos := stripConfigFlag(args)
	if len(pos) == 0 {
		return fmt.Errorf("usage: omega tools %s <name>", stateVerb(enabled))
	}
	if len(pos) > 1 {
		return fmt.Errorf("omega tools %s takes one tool name (got %q)", stateVerb(enabled), strings.Join(pos, " "))
	}
	name := pos[0]
	if strings.HasPrefix(name, "-") {
		return fmt.Errorf("omega tools %s: %q is a flag, not a tool name", stateVerb(enabled), name)
	}
	cfgPath := resolveConfigPath(parseConfigFlag(args))
	if cfgPath == "" {
		return fmt.Errorf("no config found in %s - run `omega setup` first", omegaHome())
	}
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		return fmt.Errorf("%s: %w", cfgPath, err)
	}
	if _, changed := toggleToolFold(cfg.Disabled.Tools, name, enabled); !changed {
		if jsonAnswer {
			return emitJSON("tools "+stateVerb(enabled), toolStateResult{Tool: name, State: stateWord(enabled), Changed: false}, nil)
		}
		fmt.Fprintf(w, "tool %s is already %s\n", name, stateWord(enabled))
		return nil
	}
	if !enabled {
		reg, pctx, err := mountRegistry(cfg)
		if err != nil {
			return err
		}
		known := toolInInfos(pctx.Inventory(), name)
		_ = agent.DismountAll(reg, pctx)
		if !known {
			return fmt.Errorf("tools disable refused: no tool named %q in the registry", name)
		}
	}
	if _, err := persistToolFold(cfgPath, cfg.Disabled, name, enabled); err != nil {
		return err
	}
	if jsonAnswer {
		return emitJSON("tools "+stateVerb(enabled), toolStateResult{Tool: name, State: stateWord(enabled), Changed: true}, nil)
	}
	fmt.Fprintf(w, "tool %s %s (config.yaml disabled.tools)\n", name, stateWord(enabled))
	return nil
}

// toolStateResult is the `--json` answer of an enable or a disable.
type toolStateResult struct {
	Tool    string `json:"tool"`
	State   string `json:"state"`
	Changed bool   `json:"changed"`
}

// persistToolFold applies one fold edit through the one writer (writeDisabled).
func persistToolFold(cfgPath string, fold DisabledNamespaces, name string, enabled bool) (bool, error) {
	next, changed := toggleToolFold(fold.Tools, name, enabled)
	if !changed {
		return false, nil
	}
	fold.Tools = next
	if err := writeDisabled(cfgPath, fold); err != nil {
		return false, err
	}
	return true, nil
}

// toggleToolFold returns the next sorted fold list and whether it changed.
func toggleToolFold(cur []string, name string, enabled bool) ([]string, bool) {
	next := slices.Clone(cur)
	if enabled {
		if !slices.Contains(next, name) {
			return cur, false
		}
		return slices.DeleteFunc(next, func(n string) bool { return n == name }), true
	}
	if slices.Contains(next, name) {
		return cur, false
	}
	next = append(next, name)
	sort.Strings(next)
	return next, true
}

// toolInInfos reports whether the mounted inventory registers name. The
// check is the full registry (every extension's ToolList), never the
// fold-filtered union - a disabled tool must stay disable-able/known.
func toolInInfos(infos []core.ExtensionInfo, name string) bool {
	for _, info := range infos {
		for _, t := range info.ToolList {
			if t.Name == name {
				return true
			}
		}
	}
	return false
}

// stateWord is the printed state of an enable flag.
func stateWord(enabled bool) string {
	if enabled {
		return "enabled"
	}
	return "disabled"
}

// stateVerb is the verb that produces that state.
func stateVerb(enabled bool) string {
	if enabled {
		return "enable"
	}
	return "disable"
}
