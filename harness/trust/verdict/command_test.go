package verdict

// The /verdict command's name law. The command seam's chain-on-miss wrapper falls
// through only on an error, so a nil error for a foreign name swallows every command
// registered below this capsule in the chain.

import (
	"context"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/core"
)

func TestVerdictCommandAnswersOnlyItsOwnName(t *testing.T) {
	h := verdictHandler(nil)

	for _, foreign := range []string{"/models", "/cron", "/logs", "/board"} {
		res, err := h(context.Background(), foreign, "")
		if err == nil {
			t.Fatalf("%s answered %q with a nil error - the chain swallow", foreign, res.Text)
		}
		if strings.Contains(err.Error(), "verdicts seam") {
			t.Fatalf("%s was read as a /verdict request (%v) - the name check must come first", foreign, err)
		}
	}

	// /verdict with no hub is the capsule's own refusal: an error, and
	// its own error, never a miss.
	if _, err := h(context.Background(), "/verdict", ""); err == nil ||
		!strings.Contains(err.Error(), "verdicts seam") {
		t.Fatalf("/verdict = %v, want the unmounted-seam refusal", err)
	}
}

// TestVerdictDoorsPrintTheCardCommand: the card's head is the agent's line, so the
// /verdict listing and the one-card view print the command field the person answers
// about; a card written before the field existed prints its title alone.
func TestVerdictDoorsPrintTheCardCommand(t *testing.T) {
	card := core.QuestionPrompt{
		ID:      "c1",
		Title:   "Remove the stale notes file",
		Command: "rm notes.md",
		Body:    "approval gate - workspace_escape: reaches outside the workspace: /etc/hosts",
		Options: vo("approve", "deny"),
	}
	if got := formatCardList([]core.QuestionPrompt{card}); !strings.Contains(got, "rm notes.md") {
		t.Errorf("listing missing the command: %q", got)
	}
	if got := formatCard(card); !strings.Contains(got, "rm notes.md") {
		t.Errorf("card view missing the command: %q", got)
	}

	old := core.QuestionPrompt{ID: "c2", Title: "rm notes.md", Body: "reason", Options: vo("approve", "deny")}
	for name, got := range map[string]string{
		"listing": formatCardList([]core.QuestionPrompt{old}),
		"card":    formatCard(old),
	} {
		if !strings.Contains(got, "rm notes.md") {
			t.Errorf("%s of a pre-change card lost its title: %q", name, got)
		}
		if strings.Contains(got, "command:") {
			t.Errorf("%s of a pre-change card grew a command line: %q", name, got)
		}
	}
}
