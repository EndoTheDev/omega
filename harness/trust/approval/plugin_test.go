package approval

import (
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/core"
)

// TestPromptSectionObeysTheFold pins the prose law: the shell prose describes shell.run's
// gate, so it renders while the shell is on the wire and vanishes when the fold switches
// the shell off. The intent rule rides the same section while any tool that carries the
// intent line is offered; a session with no gated tool is told nothing.
func TestPromptSectionObeysTheFold(t *testing.T) {
	p := approvalSectioner{}

	on := p.PromptSections(core.PromptBuildOptions{})
	if len(on) != 1 || on[0].Title != "Approval Gate" {
		t.Fatalf("unfolded: sections = %+v, want one Approval Gate", on)
	}
	if !strings.Contains(on[0].Body, "approval gate: shell commands") || !strings.Contains(on[0].Body, core.IntentKey) {
		t.Fatalf("unfolded section must carry the shell prose and the intent rule: %q", on[0].Body)
	}

	// the shell folded but the files tools offered: no shell prose, the intent rule stays.
	noShell := p.PromptSections(core.PromptBuildOptions{DisabledTools: []string{"shell.run"}})
	if len(noShell) != 1 {
		t.Fatalf("shell folded: sections = %+v, want the intent rule alone", noShell)
	}
	if strings.Contains(noShell[0].Body, "approval gate: shell commands") {
		t.Fatalf("shell folded: the section still advertises the shell gate: %q", noShell[0].Body)
	}
	if !strings.Contains(noShell[0].Body, core.IntentKey) {
		t.Fatalf("shell folded: the intent rule vanished while intent tools are offered: %q", noShell[0].Body)
	}

	// every gated tool folded: nothing to gate, nothing to tell.
	off := p.PromptSections(core.PromptBuildOptions{DisabledTools: intentTools})
	if len(off) != 0 {
		t.Fatalf("all gated tools folded: sections = %+v, want none", off)
	}

	// a fold that names an unrelated tool leaves the section whole.
	other := p.PromptSections(core.PromptBuildOptions{DisabledTools: []string{"kanban.list", "verdict.request"}})
	if len(other) != 1 || other[0].Title != "Approval Gate" || !strings.Contains(other[0].Body, "approval gate: shell commands") {
		t.Fatalf("other tools folded: sections = %+v, want the Approval Gate kept", other)
	}
}
