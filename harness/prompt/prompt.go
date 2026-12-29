// Package prompt builds the omega system prompt.
package prompt

import (
	"context"
	"fmt"
	"runtime"
	"sort"
	"strings"

	"github.com/EndoTheDev/omega/core"
)

// PromptBuilder is the in-process system prompt builder. It reads no clock: the date
// rides the day's first user message (agent.StampUserDay), so the built prompt is a pure
// function of the fold and a session's warm prefix survives midnight.
type PromptBuilder struct {
	pctx *core.Context
}

// NewPromptBuilder creates a PromptBuilder.
func NewPromptBuilder(ctx *core.Context) *PromptBuilder {
	return &PromptBuilder{pctx: ctx}
}

// BuildPrompt assembles the full system prompt from the build options.
func (b *PromptBuilder) BuildPrompt(ctx context.Context, opts core.PromptBuildOptions) (string, bool) {
	text, _, ok := b.BuildPromptParts(ctx, opts)
	return text, ok
}

// BuildPromptParts assembles the prompt and reports the parts it wrote, in render order:
// the list the developer panel's received view splits the prompt into. Only the builder
// knows where a part begins (three of the nine carry no heading to scan for), so the
// capture reads this list instead of re-deriving boundaries. The part texts concatenated
// are the returned prompt, byte for byte.
func (b *PromptBuilder) BuildPromptParts(_ context.Context, opts core.PromptBuildOptions) (string, []core.PromptPart, bool) {
	var sb strings.Builder
	var parts []core.PromptPart
	// emit renders one part into its own buffer first, so the part's text IS the prompt's
	// slice of it: the joined parts equal the prompt by construction, never by a second
	// render that could drift.
	emit := func(name string, order int, write func(*strings.Builder)) {
		var pb strings.Builder
		write(&pb)
		if pb.Len() == 0 {
			return
		}
		text := pb.String()
		sb.WriteString(text)
		parts = append(parts, core.PromptPart{Name: name, Order: order, Text: text})
	}

	emit("basic instructions", core.PartBasicInstructions, func(w *strings.Builder) {
		w.WriteString(posture(opts))
		w.WriteString("\n## Guidelines\n")
		for _, g := range b.Guidelines(opts) {
			fmt.Fprintf(w, "- %s\n", g)
		}
	})

	if opts.ProjectContext != "" {
		emit("project instructions", core.PartProjectInstructions, func(w *strings.Builder) {
			w.WriteString("\n## Project Context\n")
			w.WriteString(opts.ProjectContext)
			w.WriteString("\n")
		})
	}

	b.writeSections(emit, opts)

	// The environment lines describe a world only a shell or a file reader can reach.
	// With neither on the wire they tell the model about a machine it cannot touch.
	if opts.ToolsEnabled("shell.run", "files.read", "files.grep", "files.glob") {
		emit("environment", core.PartEnvironment, func(w *strings.Builder) {
			w.WriteString("\n## Environment\n")
			fmt.Fprintf(w, "CWD: %s\n", opts.CWD)
			fmt.Fprintf(w, "OS: %s\n", runtime.GOOS)
			fmt.Fprintf(w, "Shell: %s\n", b.shellName())
		})
	}

	if opts.SoulText != "" {
		emit("soul", core.PartSoul, func(w *strings.Builder) {
			w.WriteString("\n")
			w.WriteString(opts.SoulText)
			w.WriteString("\n")
		})
	}
	if opts.Custom != "" {
		emit("custom instructions", core.PartCustom, func(w *strings.Builder) {
			w.WriteString("\n")
			w.WriteString(opts.Custom)
			w.WriteString("\n")
		})
	}
	for _, extra := range opts.Append {
		emit("appended prompt", core.PartAppend, func(w *strings.Builder) {
			w.WriteString("\n")
			w.WriteString(extra)
			w.WriteString("\n")
		})
	}

	return sb.String(), parts, true
}

// shellName names the shell the run's command tool spawns: the host's live reader of the
// Settings pick, or the words omega always printed while nothing is picked.
func (b *PromptBuilder) shellName() string {
	if b.pctx != nil && b.pctx.ShellName != nil {
		if name := b.pctx.ShellName(); name != "" {
			return name
		}
	}
	if runtime.GOOS == "windows" {
		return "cmd.exe"
	}
	return "bash"
}

// writeSections collects PromptSections from every contributing capsule and renders them,
// one prompt part each.
func (b *PromptBuilder) writeSections(emit func(name string, order int, write func(*strings.Builder)), opts core.PromptBuildOptions) {
	if b.pctx == nil {
		return
	}

	var sections []core.PromptSection
	for _, s := range b.pctx.PromptSectioners {
		if s == nil {
			continue
		}
		sections = append(sections, s.PromptSections(opts)...)
	}
	sort.SliceStable(sections, func(i, j int) bool {
		return sections[i].Order < sections[j].Order
	})

	for _, sec := range sections {
		sec := sec
		emit(partName(sec), sec.Order, func(sb *strings.Builder) {
			if sec.Title != "" {
				fmt.Fprintf(sb, "\n## %s\n", sec.Title)
				sb.WriteString(sec.Body)
			} else {
				sb.WriteString("\n")
				sb.WriteString(sec.Body)
				sb.WriteString("\n")
			}
		})
	}
}

// partName is the received view's name for a contributed section: the capsule's own word,
// else its rendered title lowercased, so every part carries a name.
func partName(sec core.PromptSection) string {
	if sec.Name != "" {
		return sec.Name
	}
	if sec.Title != "" {
		return strings.ToLower(sec.Title)
	}
	return "untitled section"
}

// posture is the prompt's opening line. A secondary agent opens with its own name and
// stands before the posture of the main agent; the named line claims no tool access, so
// it is true with tools and without. The unnamed posture never claims a capability the
// run cannot execute: a fold that leaves no callable tool drops the "access to tools"
// claim and states only who the agent is.
func posture(opts core.PromptBuildOptions) string {
	if opts.AgentName != "" {
		return "You are " + opts.AgentName + ", an agent of Endo, running on omega. You are an AI assistant and coding agent.\n"
	}
	if opts.HasTools() {
		return "You are an AI coding agent with access to tools.\n"
	}
	return "You are omega, an AI assistant and coding agent.\n"
}

// Guidelines returns the default guideline lines rendered under "## Guidelines", gated by
// the run's fold: a line that names a capability the wire does not carry never renders, so
// the prose cannot advertise what the tools block left out. A line that names two modules'
// capabilities splits to name only the ones still on: the files module and the terminal
// module switch on their own, so the all-on sentence stays whole and a cut one leaves no
// half-sentence standing.
func (b *PromptBuilder) Guidelines(opts core.PromptBuildOptions) []string {
	var out []string
	readFiles := opts.ToolsEnabled("files.read", "files.grep", "files.glob")
	runCommands := opts.ToolEnabled("shell.run")
	switch {
	case readFiles && runCommands:
		out = append(out, "Use tools to read files and run commands before making assumptions.")
	case readFiles:
		out = append(out, "Use tools to read files before making assumptions.")
	case runCommands:
		out = append(out, "Use tools to run commands before making assumptions.")
	}
	out = append(out, "Prefer the simplest solution that works. Avoid unnecessary abstraction.")
	if opts.ToolsEnabled("files.edit", "files.write", "files.batch") {
		out = append(out, "When editing files, match the existing style and conventions.")
	}
	if opts.ToolsEnabled("sessions.search", "sessions.hygiene") {
		out = append(out, "Never open omega.db directly - the store tools are the interface to the database.")
	}
	return append(out,
		"Report what you did concisely. Do not repeat file contents back.",
		"If something fails, report the error honestly rather than guessing.",
	)
}
