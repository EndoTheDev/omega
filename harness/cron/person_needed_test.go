package cron

import (
	"context"
	"strings"
	"testing"
)

// TestCronReportSaysAPersonWasNeededOnGateRefusal: when a fire's answer carries the
// approval gate's refusal wording, the delivered report says that a person was needed.
// The old test ran a scripted agent inside the fire to produce that wording; a fire's
// child is a separate run now, so its answer is the child's output, and the report is
// built from that.
func TestCronReportSaysAPersonWasNeededOnGateRefusal(t *testing.T) {
	r := newTestRunner(t, t.TempDir(), Job{Name: "gate", Schedule: "0 8 * * *", Prompt: "do work", Deliver: "none"})
	// The gate's refusal as a child would echo it: the marker the report reads.
	engineStub(t, r, "answer", "approval escalated, command not executed - a person was needed (manual_mode): the job could not run")

	r.fire(context.Background(), r.jobsSnapshot()[0], r.now())
	waitUntil(t, func() bool { return !r.isRunning("gate") })
	detail, err := r.Run("gate", r.runs["gate"][0].ID)
	if err != nil {
		t.Fatalf("run record: %v", err)
	}
	if !strings.Contains(detail.Output, "the job could not run") {
		t.Fatalf("the agent's own report was lost: %q", detail.Output)
	}
	if !strings.Contains(detail.Output, "A person was needed") {
		t.Fatalf("the delivered report does not say that a person was needed: %q", detail.Output)
	}
}

func TestPersonNeededReport(t *testing.T) {
	if got := personNeededReport(""); got != "A person was needed to approve a command; it was not executed." {
		t.Fatalf("empty report = %q", got)
	}
	got := personNeededReport("did what it could\n")
	if !strings.HasPrefix(got, "did what it could\n\n") || !strings.Contains(got, "A person was needed") {
		t.Fatalf("report = %q", got)
	}
}
