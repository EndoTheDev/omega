package approval

import (
	"context"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/core"
)

// TestApprovePlanOneClickStartsAndDenyRefuses pins the dry-run plan card: one click on
// approve starts the plan, a deny or an expiry refuses it, and a background run never
// blocks on a person.
func TestApprovePlanOneClickStartsAndDenyRefuses(t *testing.T) {
	g := newTestGate(t, ModeManual)
	fv := &fakeVerdicts{answers: core.QuestionAnswer{OptionIndex: 1, Option: "approve"}}
	g.verdicts = func() verdictHub { return fv }
	ctx := interactiveCtx()
	plan := "1. shell.run: echo hello"
	if err := g.ApprovePlan(ctx, plan); err != nil {
		t.Fatalf("approved plan refused: %v", err)
	}
	if fv.asks != 1 {
		t.Fatalf("plan card asked %d time(s), want 1", fv.asks)
	}
	if fv.card.Title != "dry run plan" || !strings.Contains(fv.card.Body, "echo hello") {
		t.Errorf("plan card = %+v, want the plan in the body", fv.card)
	}
	if fv.card.Kind != core.QuestionKindApproval {
		t.Errorf("plan card kind = %q, want approval", fv.card.Kind)
	}
	if len(fv.card.Options) < 2 || fv.card.Options[0].Label != "approve" || fv.card.Options[1].Label != "deny" {
		t.Errorf("plan card options = %+v, want approve/deny", fv.card.Options)
	}

	// Deny refuses the plan and says so.
	deny := &fakeVerdicts{answers: core.QuestionAnswer{OptionIndex: 2, Option: "deny"}}
	g.verdicts = func() verdictHub { return deny }
	err := g.ApprovePlan(ctx, plan)
	if err == nil || !strings.Contains(err.Error(), "not started") {
		t.Errorf("deny error = %v, want a not-started refusal", err)
	}
	if deny.asks != 1 {
		t.Errorf("deny card asked %d time(s), want 1", deny.asks)
	}

	// Expiry fail-closes: nothing runs and the card was asked once.
	expired := &fakeVerdicts{answers: core.QuestionAnswer{Expired: true}}
	g.verdicts = func() verdictHub { return expired }
	if err := g.ApprovePlan(ctx, plan); err == nil {
		t.Error("an expired plan card started the plan")
	}

	// A background run (cron) never reaches a person and never runs the plan.
	bg := &fakeVerdicts{answers: core.QuestionAnswer{OptionIndex: 1, Option: "approve"}}
	g.verdicts = func() verdictHub { return bg }
	cronCtx := core.WithRunOrigin(context.Background(), "cron")
	if err := g.ApprovePlan(cronCtx, plan); err == nil || !strings.Contains(err.Error(), "not started") {
		t.Errorf("cron plan error = %v, want a not-started refusal", err)
	}
	if bg.asks != 0 {
		t.Errorf("a cron run asked a person %d time(s), want 0", bg.asks)
	}
}
