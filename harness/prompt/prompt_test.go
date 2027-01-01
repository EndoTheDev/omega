package prompt

import (
	"context"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/testutil"

	"github.com/EndoTheDev/omega/agent/loop"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/terminal"
)

var (
	_ agent.PromptBuilder = (*PromptBuilder)(nil)
	_ agent.Plugin        = (*Plugin)(nil)
)

// TestPluginIsAlwaysOn pins the tier law for the builder: a run without it carries no
// system message, and switching it off changed nothing the model received, so the module
// has no switch at all.
func TestPluginIsAlwaysOn(t *testing.T) {
	if _, ok := any(NewPlugin()).(agent.Toggleable); ok {
		t.Fatal("the prompt builder is toggleable - it belongs to the always-on tier")
	}
}

// stubSectioner contributes canned sections.
type stubSectioner struct {
	sections []core.PromptSection
}

func (s *stubSectioner) PromptSections(opts core.PromptBuildOptions) []core.PromptSection {
	return s.sections
}

// TestPluginMetadata checks Name/Provides/Requires return expected values.
func TestPluginMetadata(t *testing.T) {
	p := NewPlugin()
	if p.Name() != "prompt" {
		t.Errorf("Name() = %q, want %q", p.Name(), "prompt")
	}
	provides := p.Provides()
	if len(provides) != 1 || provides[0] != "prompt" {
		t.Errorf("Provides() = %v, want [prompt]", provides)
	}
	if req := p.Requires(); len(req) != 0 {
		t.Errorf("Requires() = %v, want none (sections are read at build time)", req)
	}
}

// TestMountSetsPromptBuilder verifies Mount populates ctx.PromptBuilder.
func TestMountSetsPromptBuilder(t *testing.T) {
	p := NewPlugin()
	ctx := &core.Context{}
	if _, err := agent.MountAllAPI([]agent.Plugin{p}, ctx, nil, nil); err != nil {
		t.Fatalf("api mount: %v", err)
	}
	if ctx.Services().Resolve("prompt") == nil {
		t.Fatal("ctx.PromptBuilder is nil after Mount")
	}
}

// TestBuildPrompt verifies the core structure of the assembled prompt.
func TestBuildPrompt(t *testing.T) {
	b := NewPromptBuilder(&core.Context{})
	opts := core.PromptBuildOptions{
		CWD:            "/test/cwd",
		ProjectContext: "This is a test project.",
		Custom:         "Be extra careful.",
		Append:         []string{"Extra line 1."},
	}

	prompt, ok := b.BuildPrompt(context.Background(), opts)
	if !ok {
		t.Fatal("BuildPrompt returned ok=false")
	}

	for _, want := range []string{
		"You are an AI coding agent",
		"## Project Context",
		"This is a test project.",
		"## Environment",
		"CWD: /test/cwd",
		"Be extra careful.",
		"Extra line 1.",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q\n--- prompt ---\n%s", want, prompt)
		}
	}
}

// TestBuildPromptNoSections verifies no "## Tools" heading leaks from the assembler.
func TestBuildPromptNoSections(t *testing.T) {
	b := NewPromptBuilder(&core.Context{})
	prompt, _ := b.BuildPrompt(context.Background(), core.PromptBuildOptions{
		CWD:        "/test/cwd",
		Extensions: []core.ExtensionInfo{{Name: "tools", ToolList: []core.ToolInfo{{Name: "shell", Description: "Run it.\nMore."}}}},
	})
	if strings.Contains(prompt, "## Tools") {
		t.Errorf("prompt renders Tools with no contributing module:\n%s", prompt)
	}
}

// TestBuildPromptSections pins the section rendering rules: titled
// sections render under "\n## <Title>\n", untitled ones as raw blocks,
// and sections sort by Order with the contributing order as tiebreak.
func TestBuildPromptSections(t *testing.T) {
	ctx := &core.Context{
		PromptSectioners: []core.PromptSectioner{
			&stubSectioner{sections: []core.PromptSection{
				{Title: "Second", Body: "second body\n", Order: core.PartSkills},
				{Title: "Third", Body: "third body\n", Order: core.PartSkills},
			}},
			&stubSectioner{sections: []core.PromptSection{
				{Body: "raw block\n", Order: core.PartMemory},
			}},
		},
	}
	b := NewPromptBuilder(ctx)
	prompt, ok := b.BuildPrompt(context.Background(), core.PromptBuildOptions{CWD: "/test/cwd"})
	if !ok {
		t.Fatal("BuildPrompt returned ok=false")
	}

	for _, want := range []string{
		"\nraw block\n\n",
		"\n## Second\nsecond body\n",
		"\n## Third\nthird body\n",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q\n--- prompt ---\n%s", want, prompt)
		}
	}

	// The seats interleave: the memory seat (20) stands before the Environment block
	// (30), which stands before the two skills-seat sections (40, tiebreak by mount).
	rawIdx := strings.Index(prompt, "raw block")
	secondIdx := strings.Index(prompt, "## Second")
	thirdIdx := strings.Index(prompt, "## Third")
	envIdx := strings.Index(prompt, "## Environment")
	if !(rawIdx < envIdx && envIdx < secondIdx && secondIdx < thirdIdx) {
		t.Errorf("section order wrong:\n%s", prompt)
	}
}

// TestBuildPromptPartsJoinToThePrompt is the parts pin: the builder reports what it wrote,
// in the order the agent reads it, and the part texts joined are the prompt byte for byte.
// The received view splits the REAL prompt - never a second render that could drift.
func TestBuildPromptPartsJoinToThePrompt(t *testing.T) {
	ctx := &core.Context{
		PromptSectioners: []core.PromptSectioner{
			&stubSectioner{sections: []core.PromptSection{
				{Name: "memory", Body: "memory body\n", Order: core.PartMemory},
			}},
			&stubSectioner{sections: []core.PromptSection{
				{Name: "user profile", Body: "profile body\n", Order: core.PartUserProfile},
			}},
			&stubSectioner{sections: []core.PromptSection{
				{Title: "Second", Body: "second body\n", Order: core.PartSkills},
			}},
		},
	}
	b := NewPromptBuilder(ctx)
	opts := core.PromptBuildOptions{
		CWD:            "/test/cwd",
		ProjectContext: "# AGENTS.md\n\nproject rules\n",
		SoulText:       "Soul line.",
		Custom:         "Tone: terse.",
		Append:         []string{"first extra", "second extra"},
		Extensions:     optsWithTools("shell.run").Extensions,
	}
	prompt, parts, ok := b.BuildPromptParts(context.Background(), opts)
	if !ok {
		t.Fatal("BuildPromptParts returned ok=false")
	}
	var joined strings.Builder
	last := -1 << 30
	for _, p := range parts {
		joined.WriteString(p.Text)
		// Equal orders are legal (the appended prompts share a seat); a part may never
		// move backwards.
		if p.Order < last {
			t.Errorf("part %q at %d runs before order %d", p.Name, p.Order, last)
		}
		last = p.Order
		if p.Text == "" {
			t.Errorf("part %q carries no text", p.Name)
		}
	}
	if joined.String() != prompt {
		t.Fatalf("the parts rejoin to %d bytes, the prompt is %d - the split is not byte-identical", joined.Len(), len(prompt))
	}
	// The order is the fixed list's: the posture, the project rules, soul, the parts that
	// describe the agent (user profile, memory), then the machine and the toolset
	// (environment, skills), then the operator's text. `second` is the fallback name a
	// titled section gets.
	want := []string{"basic instructions", "project instructions", "soul", "user profile", "memory", "environment", "second", "custom instructions", "appended prompt", "appended prompt"}
	got := make([]string, 0, len(parts))
	for _, p := range parts {
		got = append(got, p.Name)
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("part order = %v, want %v", got, want)
	}
	// The project instructions sit straight after the posture line: the folder's rules are
	// read first, before any part that describes the agent.
	if got := indexOfPart(parts, "project instructions"); got != indexOfPart(parts, "basic instructions")+1 {
		t.Errorf("project instructions at %d, want straight after the posture line", got)
	}
	// Every part's text is the prompt's own slice, at its seat.
	at := 0
	for _, p := range parts {
		if !strings.HasPrefix(prompt[at:], p.Text) {
			t.Fatalf("part %q is not the prompt's bytes at offset %d", p.Name, at)
		}
		at += len(p.Text)
	}
}

func indexOfPart(parts []core.PromptPart, name string) int {
	for i, p := range parts {
		if p.Name == name {
			return i
		}
	}
	return -1
}

// TestBuildPromptPartsOmitWhatTheRunDoesNotSend pins the empty-part law: a chat with no
// project instructions carries no project part, and the prompt carries no heading for it.
func TestBuildPromptPartsOmitWhatTheRunDoesNotSend(t *testing.T) {
	b := NewPromptBuilder(&core.Context{})
	prompt, parts, ok := b.BuildPromptParts(context.Background(), core.PromptBuildOptions{CWD: "/test/cwd"})
	if !ok {
		t.Fatal("BuildPromptParts returned ok=false")
	}
	if strings.Contains(prompt, "## Project Context") {
		t.Fatalf("a prompt with no project context rendered the heading:\n%s", prompt)
	}
	for _, p := range parts {
		if p.Name == "project instructions" || p.Order == core.PartProjectInstructions {
			t.Fatalf("a run with no project context reported the part: %+v", p)
		}
	}
}

// TestEnvironmentNamesThePickedShell pins the shell line: the three Settings picks each
// reach the environment block under their own word, and an unset pick keeps the words
// omega always printed.
func TestEnvironmentNamesThePickedShell(t *testing.T) {
	for _, pick := range []string{"cmd", "powershell", "git-bash"} {
		pick := pick
		b := NewPromptBuilder(&core.Context{ShellName: func() string { return terminal.ShellDisplayName(pick) }})
		prompt, ok := b.BuildPrompt(context.Background(), core.PromptBuildOptions{CWD: "/test/cwd"})
		if !ok {
			t.Fatalf("pick %q: BuildPrompt returned ok=false", pick)
		}
		want := "Shell: " + terminal.ShellDisplayName(pick) + "\n"
		if !strings.Contains(prompt, want) {
			t.Errorf("pick %q: prompt wants %q, got %q", pick, want, shellLine(prompt))
		}
	}
	unset := NewPromptBuilder(&core.Context{})
	prompt, _ := unset.BuildPrompt(context.Background(), core.PromptBuildOptions{CWD: "/test/cwd"})
	want := "Shell: bash\n"
	if runtime.GOOS == "windows" {
		want = "Shell: cmd.exe\n"
	}
	if !strings.Contains(prompt, want) {
		t.Errorf("unset pick: prompt wants %q, got %q", want, shellLine(prompt))
	}
}

// shellLine pulls the rendered Shell line out of a prompt, for the failure message.
func shellLine(prompt string) string {
	for _, line := range strings.Split(prompt, "\n") {
		if strings.HasPrefix(line, "Shell: ") {
			return line
		}
	}
	return "(no Shell line)"
}

// TestBuildPromptNilContext verifies the builder tolerates a nil Context.
func TestBuildPromptNilContext(t *testing.T) {
	b := &PromptBuilder{}
	prompt, ok := b.BuildPrompt(context.Background(), core.PromptBuildOptions{CWD: "/test/cwd"})
	if !ok {
		t.Fatal("BuildPrompt returned ok=false")
	}
	if !strings.HasPrefix(prompt, "You are an AI coding agent with access to tools.\n") {
		t.Errorf("prompt does not open with the posture line:\n%s", prompt)
	}
	if strings.Contains(prompt, "## Tools") {
		t.Error("prompt renders Tools with nil context")
	}
}

// TestBuildPromptNoDate pins the Environment block without the date: it is the one
// self-moving byte the prompt used to carry, and its absence is what makes the built
// prompt a pure function of the fold (a warm prefix survives midnight).
func TestBuildPromptNoDate(t *testing.T) {
	b := NewPromptBuilder(&core.Context{})
	prompt, ok := b.BuildPrompt(context.Background(), core.PromptBuildOptions{CWD: "/test/cwd"})
	if !ok {
		t.Fatal("BuildPrompt returned ok=false")
	}
	if dateLine.MatchString(prompt) {
		t.Errorf("prompt still carries a Date line:\n%s", prompt)
	}
	if dateAnywhere.MatchString(prompt) {
		t.Errorf("prompt carries a calendar date, so the prefix root is not fold-stable:\n%s", prompt)
	}
}

var (
	dateLine     = regexp.MustCompile(`(?m)^Date: `)
	dateAnywhere = regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}\b`)
)

// TestBuildPromptFoldedPosture pins the posture's half of the fold law: a fold that
// leaves no callable tool drops the "access to tools" claim, and the prompt carries no
// guideline line that could name a tool the run cannot call.
func TestBuildPromptFoldedPosture(t *testing.T) {
	b := NewPromptBuilder(&core.Context{})
	exts := []core.ExtensionInfo{{
		Name: "tools",
		ToolList: []core.ToolInfo{
			{Name: "files.read", Description: "Read a file."},
			{Name: "shell.run", Description: "Run a command."},
		},
	}}
	fold := []string{"files.read", "shell.run"}
	prompt, ok := b.BuildPrompt(context.Background(), core.PromptBuildOptions{
		CWD:           "/test/cwd",
		Extensions:    core.StampDisabledTools(exts, fold),
		DisabledTools: fold,
	})
	if !ok {
		t.Fatal("BuildPrompt returned ok=false")
	}
	if !strings.HasPrefix(prompt, "You are omega, an AI assistant and coding agent.\n") {
		t.Errorf("fully folded prompt does not open with the no-tools posture:\n%s", prompt)
	}
	if strings.Contains(prompt, "## Environment") {
		t.Errorf("fully folded prompt still carries the Environment section:\n%s", prompt)
	}
	if strings.Contains(prompt, "Use tools to") {
		t.Errorf("fully folded prompt still tells the model to use tools:\n%s", prompt)
	}
}

// TestDefaultBuilderReachesTheWireUnchanged pins the composition across both layers: a
// run through the loop sends the default builder's prompt as the system message, and
// nothing else lands on the wire - no block of the loop's own, no second copy of a line.
func TestDefaultBuilderReachesTheWireUnchanged(t *testing.T) {
	b := NewPromptBuilder(&core.Context{})
	provider := testutil.New[agent.Provider]("test",
		core.ResponseChunk{Type: "response_chunk", Content: "ok"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	)
	events := make(chan core.Event, 64)
	go func() {
		defer close(events)
		loop.Loop{}.Run(context.Background(), agent.LoopOptions{
			Provider:      provider,
			Messages:      []core.Message{core.NewUser("hi")},
			PromptBuilder: b,
			Events:        events,
		})
	}()
	var end *core.AgentEnd
	for e := range events {
		if v, ok := e.(core.AgentEnd); ok {
			end = &v
		}
	}
	if end == nil {
		t.Fatal("no agent_end event")
	}
	if end.FinishReason != "stop" {
		t.Fatalf("FinishReason = %q, want stop", end.FinishReason)
	}
	if len(provider.LastMessages) == 0 {
		t.Fatal("no messages recorded by the provider")
	}
	sys, ok := provider.LastMessages[0].(core.System)
	if !ok {
		t.Fatalf("first message = %T, want core.System", provider.LastMessages[0])
	}
	built, _, ok := b.BuildPromptParts(context.Background(), core.PromptBuildOptions{})
	if !ok {
		t.Fatal("BuildPromptParts returned ok=false")
	}
	if sys.Content != built {
		t.Errorf("the wire's system text differs from the built prompt:\n--- wire ---\n%s\n--- built ---\n%s", sys.Content, built)
	}
	if !strings.HasPrefix(sys.Content, "You are an AI coding agent with access to tools.\n") {
		t.Errorf("the wire's system text does not open with the posture line:\n%s", sys.Content)
	}
	if strings.Contains(sys.Content, "## Guidelines") || strings.Contains(sys.Content, "## Extension Guidelines") {
		t.Errorf("a guidelines block reached the wire:\n%s", sys.Content)
	}
}

// TestPromptStableAcrossDays pins the arc's claim end to end: the same fold through the
// loop on two different days yields a byte-identical system prompt. Only the day's first
// user message moves, and it is message content - so no midnight invalidates the prefix.
func TestPromptStableAcrossDays(t *testing.T) {
	b := NewPromptBuilder(&core.Context{})
	build := func(day time.Time) (string, string) {
		provider := testutil.New[agent.Provider]("test",
			core.ResponseChunk{Type: "response_chunk", Content: "ok"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		)
		ctx := agent.WithDateStampClock(context.Background(), func() time.Time { return day })
		events := make(chan core.Event, 64)
		go func() {
			defer close(events)
			loop.Loop{}.Run(ctx, agent.LoopOptions{
				Provider:      provider,
				Messages:      []core.Message{core.NewUser("hi")},
				PromptBuilder: b,
				Events:        events,
			})
		}()
		for range events {
		}
		if len(provider.LastMessages) == 0 {
			t.Fatal("the provider saw no messages")
		}
		sys, ok := provider.LastMessages[0].(core.System)
		if !ok {
			t.Fatalf("first message = %T, want core.System", provider.LastMessages[0])
		}
		user, ok := provider.LastMessages[len(provider.LastMessages)-1].(core.User)
		if !ok {
			t.Fatalf("last message = %T, want core.User", provider.LastMessages[len(provider.LastMessages)-1])
		}
		return sys.Content, user.Content
	}

	day1, user1 := build(time.Date(2026, 11, 23, 23, 58, 0, 0, time.UTC))
	day2, user2 := build(time.Date(2026, 11, 24, 0, 2, 0, 0, time.UTC))
	if day1 != day2 {
		t.Errorf("system prompt moved across midnight - the prefix is not fold-stable:\n--- day 1 ---\n%s\n--- day 2 ---\n%s", day1, day2)
	}
	if !strings.HasPrefix(user1, "[2026-11-23] hi") {
		t.Errorf("day 1 message = %q, want the day-1 stamp", user1)
	}
	if !strings.HasPrefix(user2, "[2026-11-24] hi") {
		t.Errorf("day 2 message = %q, want the day-2 stamp", user2)
	}
}

// TestPostureSecondaryAgentNamesTheAgent pins the secondary agent's opening line: its
// own name from the folder, before the operator's own prompt.
func TestPostureSecondaryAgentNamesTheAgent(t *testing.T) {
	b := NewPromptBuilder(&core.Context{})
	const named = "You are bob, an agent of Endo, running on omega. You are an AI assistant and coding agent."
	withTools := core.PromptBuildOptions{
		CWD:        "/test/cwd",
		AgentName:  "bob",
		Custom:     "Operator prompt lines.",
		Extensions: []core.ExtensionInfo{{Name: "tools", ToolList: []core.ToolInfo{{Name: "files.read", Description: "Read a file."}}}},
	}
	prompt, ok := b.BuildPrompt(context.Background(), withTools)
	if !ok {
		t.Fatal("BuildPrompt returned ok=false")
	}
	if !strings.HasPrefix(prompt, named+"\n") {
		t.Fatalf("secondary agent prompt does not open with its name:\n%s", prompt)
	}
	customAt := strings.Index(prompt, "Operator prompt lines.")
	if customAt < 0 {
		t.Fatalf("operator prompt missing:\n%s", prompt)
	}
	if customAt < strings.Index(prompt, named) {
		t.Fatalf("operator prompt stands before the named sentence:\n%s", prompt)
	}

	noTools := withTools
	noTools.ToolsOff = true
	off, ok := b.BuildPrompt(context.Background(), noTools)
	if !ok {
		t.Fatal("BuildPrompt returned ok=false")
	}
	if !strings.HasPrefix(off, named+"\n") {
		t.Fatalf("toolless secondary agent prompt does not open with its name:\n%s", off)
	}
	if strings.Contains(off, "access to tools") {
		t.Fatalf("toolless secondary agent prompt claims tool access:\n%s", off)
	}
}

// TestPostureMainAgentStaysUnchanged pins the main agent's opening line with and without
// tools: an empty agent name keeps today's exact sentence.
func TestPostureMainAgentStaysUnchanged(t *testing.T) {
	b := NewPromptBuilder(&core.Context{})
	withTools, ok := b.BuildPrompt(context.Background(), core.PromptBuildOptions{
		CWD:        "/test/cwd",
		Extensions: []core.ExtensionInfo{{Name: "tools", ToolList: []core.ToolInfo{{Name: "files.read", Description: "Read a file."}}}},
	})
	if !ok {
		t.Fatal("BuildPrompt returned ok=false")
	}
	if !strings.HasPrefix(withTools, "You are an AI coding agent with access to tools.\n") {
		t.Fatalf("main agent prompt opening moved:\n%s", withTools)
	}
	noTools, ok := b.BuildPrompt(context.Background(), core.PromptBuildOptions{CWD: "/test/cwd", ToolsOff: true})
	if !ok {
		t.Fatal("BuildPrompt returned ok=false")
	}
	if !strings.HasPrefix(noTools, "You are omega, an AI assistant and coding agent.\n") {
		t.Fatalf("main toolless prompt opening moved:\n%s", noTools)
	}
}

// TestLoopCarriesTheAgentNameToThePrompt pins the ride through the loop: the run's
// agent name reaches the prompt builder's opening sentence for a secondary agent, and an
// empty name keeps the main agent's sentence.
func TestLoopCarriesTheAgentNameToThePrompt(t *testing.T) {
	b := NewPromptBuilder(&core.Context{})
	run := func(name, custom string) string {
		provider := testutil.New[agent.Provider]("test",
			core.ResponseChunk{Type: "response_chunk", Content: "ok"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		)
		events := make(chan core.Event, 64)
		go func() {
			defer close(events)
			loop.Loop{}.Run(context.Background(), agent.LoopOptions{
				Provider:      provider,
				Messages:      []core.Message{core.NewUser("hi.")},
				PromptBuilder: b,
				AgentName:     name,
				PromptCustom:  custom,
				Events:        events,
			})
		}()
		for range events {
		}
		sys, ok := provider.LastMessages[0].(core.System)
		if !ok {
			t.Fatalf("first message = %T, want core.System", provider.LastMessages[0])
		}
		return sys.Content
	}
	const want = "You are bob, an agent of Endo, running on omega. You are an AI assistant and coding agent.\n"
	bob := run("bob", "Operator prompt.")
	if !strings.HasPrefix(bob, want) {
		t.Fatalf("named run opening = %q, want the named sentence", bob[:min(len(bob), 120)])
	}
	if strings.Index(bob, "Operator prompt.") < len(want) {
		t.Errorf("operator prompt stands before the named sentence:\n%s", bob)
	}
	main := run("", "Operator prompt.")
	if !strings.HasPrefix(main, "You are an AI coding agent with access to tools.\n") {
		t.Fatalf("main run opening moved:\n%s", main)
	}
}
