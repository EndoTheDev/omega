package agent

// commanddoc.go: the one description of a CLI command - what it is, how it is called,
// one example a reader can copy, and the verbs it declares. Help renders from this data
// and nothing else, and the `--json` answer prints the one shape below, so a command
// added without a description or an example fails the walker test rather than shipping
// a bare word.

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// VerbDoc is one subcommand a command declares: the verb's own description, usage and
// single example, plus the verbs below it (the kanban board tree is the only one today).
type VerbDoc struct {
	Name    string
	Summary string
	Usage   string
	Example string
	Notes   []string
	Subs    []VerbDoc
}

// CommandDoc is one command's documentation. It is the single source of the help text
// and the seam a later per-agent feature switch reads: a command that an agent does not
// use answers from the same record that prints its help.
type CommandDoc struct {
	Name    string
	Summary string   // one line: the `omega --help` entry
	Usage   []string // usage lines, printed one per line under "Usage:"
	Example string   // exactly one example command line
	Notes   []string // free-form flag or caveat lines, printed verbatim
	Verbs   []VerbDoc
}

// Validate is the walker's law in one place: a command carries a name, one line of
// description, at least one usage line and exactly one example, and so does every verb
// below it.
func (d CommandDoc) Validate() error {
	if strings.TrimSpace(d.Name) == "" {
		return fmt.Errorf("command: missing name")
	}
	if strings.TrimSpace(d.Summary) == "" {
		return fmt.Errorf("%s: missing description", d.Name)
	}
	if len(d.Usage) == 0 {
		return fmt.Errorf("%s: missing usage", d.Name)
	}
	for _, u := range d.Usage {
		if strings.TrimSpace(u) == "" {
			return fmt.Errorf("%s: empty usage line", d.Name)
		}
	}
	if strings.TrimSpace(d.Example) == "" {
		return fmt.Errorf("%s: missing example", d.Name)
	}
	for _, v := range d.Verbs {
		if err := v.validate(d.Name); err != nil {
			return err
		}
	}
	return nil
}

func (v VerbDoc) validate(parent string) error {
	path := parent + " " + v.Name
	if strings.TrimSpace(v.Name) == "" {
		return fmt.Errorf("%s: verb with no name", parent)
	}
	if strings.TrimSpace(v.Summary) == "" {
		return fmt.Errorf("%s: missing description", path)
	}
	if strings.TrimSpace(v.Usage) == "" {
		return fmt.Errorf("%s: missing usage", path)
	}
	if strings.TrimSpace(v.Example) == "" {
		return fmt.Errorf("%s: missing example", path)
	}
	for _, sub := range v.Subs {
		if err := sub.validate(path); err != nil {
			return err
		}
	}
	return nil
}

// HelpText renders the command's own help: description, usage, the one example, the
// declared verbs and the free-form notes.
func (d CommandDoc) HelpText() string {
	var b strings.Builder
	fmt.Fprintf(&b, "omega %s - %s\n", d.Name, d.Summary)
	b.WriteString("\nUsage:\n")
	for _, u := range d.Usage {
		fmt.Fprintf(&b, "  %s\n", u)
	}
	fmt.Fprintf(&b, "\nExample:\n  %s\n", d.Example)
	if len(d.Verbs) > 0 {
		b.WriteString("\nSubcommands:\n")
		writeVerbTable(&b, d.Verbs)
	}
	if len(d.Notes) > 0 {
		b.WriteString("\n")
		for _, n := range d.Notes {
			b.WriteString(n + "\n")
		}
	}
	fmt.Fprintf(&b, "\nRun `omega --help` for every command.\n")
	return b.String()
}

// VerbHelpText renders one declared verb's help, including the verbs below it.
func (d CommandDoc) VerbHelpText(v VerbDoc) string {
	return d.VerbPathHelpText(nil, v)
}

// VerbPathHelpText renders a verb's help below the verbs that lead to it, so a nested
// command (`omega kanban board list`) names its whole path.
func (d CommandDoc) VerbPathHelpText(path []string, v VerbDoc) string {
	var b strings.Builder
	title := "omega " + d.Name
	if len(path) > 0 {
		title += " " + strings.Join(path, " ")
	}
	fmt.Fprintf(&b, "%s %s - %s\n", title, v.Name, v.Summary)
	b.WriteString("\nUsage:\n")
	fmt.Fprintf(&b, "  %s\n", v.Usage)
	fmt.Fprintf(&b, "\nExample:\n  %s\n", v.Example)
	if len(v.Subs) > 0 {
		b.WriteString("\nSubcommands:\n")
		writeVerbTable(&b, v.Subs)
	}
	if len(v.Notes) > 0 {
		b.WriteString("\n")
		for _, n := range v.Notes {
			b.WriteString(n + "\n")
		}
	}
	fmt.Fprintf(&b, "\nRun `omega %s --help` for every verb.\n", d.Name)
	return b.String()
}

// FindSubVerb returns the verb below v with the given name.
func (v VerbDoc) FindSubVerb(name string) (VerbDoc, bool) {
	for _, sub := range v.Subs {
		if sub.Name == name {
			return sub, true
		}
	}
	return VerbDoc{}, false
}

// FindVerb returns the verb with the given name.
func (d CommandDoc) FindVerb(name string) (VerbDoc, bool) {
	for _, v := range d.Verbs {
		if v.Name == name {
			return v, true
		}
	}
	return VerbDoc{}, false
}

func writeVerbTable(b *strings.Builder, verbs []VerbDoc) {
	width := 0
	for _, v := range verbs {
		if len(v.Name) > width {
			width = len(v.Name)
		}
	}
	for _, v := range verbs {
		fmt.Fprintf(b, "  %-*s  %s\n", width, v.Name, v.Summary)
	}
}

// CommandResult is the one `--json` answer shape: which command answered, whether it
// succeeded, and its result or its error. Every command prints exactly one.
type CommandResult struct {
	Command string `json:"command"`
	OK      bool   `json:"ok"`
	Result  any    `json:"result,omitempty"`
	Error   string `json:"error,omitempty"`
}

// AnswerJSON prints one `--json` answer and hands err back unchanged, so the process
// exit code stays the one the plain path would give.
func AnswerJSON(w io.Writer, command string, result any, err error) error {
	res := CommandResult{Command: command, OK: err == nil}
	if err != nil {
		res.Error = err.Error()
	} else {
		res.Result = result
	}
	if encErr := json.NewEncoder(w).Encode(res); encErr != nil {
		return encErr
	}
	return err
}

// SplitJSONFlag peels the --json switch out of a command's argv.
func SplitJSONFlag(argv []string) ([]string, bool) {
	out := make([]string, 0, len(argv))
	found := false
	for _, a := range argv {
		if a == "--json" {
			found = true
			continue
		}
		out = append(out, a)
	}
	return out, found
}

// IsHelpToken reports whether arg asks for help.
func IsHelpToken(arg string) bool { return arg == "--help" || arg == "-h" || arg == "help" }
