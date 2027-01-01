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
// knows where a part begins (most carry no heading to scan for), so the capture reads this
// list instead of re-deriving boundaries. Every part, the builder's own prose and the
// capsules' sections alike, takes its seat from core's one fixed list, and the parts render
// in seat order. The part texts concatenated are the returned prompt, byte for byte.
func (b *PromptBuilder) BuildPromptParts(_ context.Context, opts core.PromptBuildOptions) (string, []core.PromptPart, bool) {
	var built []core.PromptPart
	// add seats one part: its text, or nothing when the run sends nothing for it.
	add := func(name string, order int, text string) {
		if text == "" {
			return
		}
		built = append(built, core.PromptPart{Name: name, Order: order, Text: text})
	}
	// The posture line is the one identity the model has when soul, user and memory are
	// empty, so it opens the prompt alone.
	add("basic instructions", core.PartBasicInstructions, posture(opts))
	if opts.ProjectContext != "" {
		add("project instructions", core.PartProjectInstructions, "\n## Project Context\n"+opts.ProjectContext+"\n")
	}
	if opts.SoulText != "" {
		add("soul", core.PartSoul, "\n"+opts.SoulText+"\n")
	}
	for _, sec := range b.sections(opts) {
		if sec.Title != "" {
			add(partName(sec), sec.Order, "\n## "+sec.Title+"\n"+sec.Body)
		} else {
			add(partName(sec), sec.Order, "\n"+sec.Body+"\n")
		}
	}
	// The environment lines describe a world only a shell or a file reader can reach.
	// With neither on the wire they tell the model about a machine it cannot touch.
	if opts.ToolsEnabled("shell.run", "files.read", "files.grep", "files.glob") {
		var env strings.Builder
		fmt.Fprintf(&env, "CWD: %s\n", opts.CWD)
		fmt.Fprintf(&env, "OS: %s\n", runtime.GOOS)
		fmt.Fprintf(&env, "Shell: %s\n", b.shellName())
		add("environment", core.PartEnvironment, "\n## Environment\n"+env.String())
	}
	if opts.Custom != "" {
		add("custom instructions", core.PartCustom, "\n"+opts.Custom+"\n")
	}
	for _, extra := range opts.Append {
		add("appended prompt", core.PartAppend, "\n"+extra+"\n")
	}

	// Equal seats are legal (the appended prompts share one): a stable sort keeps the
	// build's order between them, so two runs with the same inputs build the same prompt.
	sort.SliceStable(built, func(i, j int) bool { return built[i].Order < built[j].Order })
	var sb strings.Builder
	for _, p := range built {
		sb.WriteString(p.Text)
	}
	return sb.String(), built, true
}

// sections collects the PromptSections every contributing capsule offers this run, sorted
// by seat. A fold that switches a tool off reaches the sectioners through the options, so
// a capsule that describes that tool renders nothing.
func (b *PromptBuilder) sections(opts core.PromptBuildOptions) []core.PromptSection {
	if b.pctx == nil {
		return nil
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
	return sections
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
