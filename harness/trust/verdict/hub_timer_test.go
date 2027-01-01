package verdict

// The auto-verdict timer knob: a zero deadline is NO TIMER - the card waits for a human.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// TestZeroDeadlineNeverExpires pins 0 = no timer at the verdict path: the card carries no
// expiry at all, it stays pending, and only a human answer settles it. The positive
// control beside it proves a timer set on a hub DOES expire a card the same hub machinery
// issues - so the no-timer card sits still because there is no timer, not because the
// timer never works.
func TestZeroDeadlineNeverExpires(t *testing.T) {
	h := NewHub(nil, nil)
	h.SetDeadline(0)
	if got := h.Timeout(); got != 0 {
		t.Fatalf("Timeout() = %v, want 0 (no timer)", got)
	}

	ch := askAsync(t, h, core.QuestionPrompt{ID: "c1", SessionID: "s1", Title: "q", Options: vo("yes", "no")})
	cards := waitForPending(t, h, "s1", 1)
	if !cards[0].ExpiresAt.IsZero() {
		t.Fatalf("ExpiresAt = %v, want the zero time (no timer)", cards[0].ExpiresAt)
	}

	timed := NewHub(nil, nil)
	timed.SetDeadline(10 * time.Millisecond)
	timedCh := askAsync(t, timed, core.QuestionPrompt{ID: "c2", SessionID: "s1", Title: "q", Options: vo("yes")})
	waitForPending(t, timed, "s1", 1)
	if r := drainWithTimeout(t, timedCh, testWaitTimeout); r.err != nil || !r.v.Expired {
		t.Fatalf("timed card verdict = %+v (err %v), want expired", r.v, r.err)
	}

	// The timer fired next door; the no-timer card is untouched and still answerable.
	pending := h.Pending("s1")
	if len(pending) != 1 || pending[0].ID != "c1" {
		t.Fatalf("no-timer card pending = %+v, want c1 still waiting", pending)
	}
	if _, err := h.Answer("s1", "c1", core.QuestionAnswer{OptionIndex: 1}); err != nil {
		t.Fatalf("Answer: %v", err)
	}
	if r := drain(t, ch); r.err != nil || r.v.Expired || r.v.Option != "yes" {
		t.Fatalf("verdict = %+v (err %v), want the human's 'yes' pick, never expired", r.v, r.err)
	}
}

// TestZeroDeadlineKeepsPerCardOverride pins the precedence: the config timer off does not
// disable an explicit per-card timeout_s - that cap is the card's own request.
func TestZeroDeadlineKeepsPerCardOverride(t *testing.T) {
	h := NewHub(nil, nil)
	h.SetDeadline(0)
	ch := askAsync(t, h, core.QuestionPrompt{ID: "c1", SessionID: "s1", Title: "q", Options: vo("yes"), TimeoutS: 1})
	if cards := waitForPending(t, h, "s1", 1); cards[0].ExpiresAt.IsZero() {
		t.Fatal("a per-card timeout_s must still stamp ExpiresAt with no config timer")
	}
	if r := drainWithTimeout(t, ch, 5*time.Second); r.err != nil || !r.v.Expired {
		t.Fatalf("verdict = %+v (err %v), want expired by the per-card cap", r.v, r.err)
	}
}

// TestSetDeadlineDoesNotRetrofitPendingCards pins the live-apply contract the settings
// knob advertises: a card already pending keeps the deadline it was issued with.
func TestSetDeadlineDoesNotRetrofitPendingCards(t *testing.T) {
	h := NewHub(nil, nil)
	h.SetDeadline(time.Hour)
	ch := askAsync(t, h, core.QuestionPrompt{ID: "c1", SessionID: "s1", Title: "q", Options: vo("yes")})
	issued := waitForPending(t, h, "s1", 1)[0].ExpiresAt
	h.SetDeadline(0)
	if got := h.Pending("s1")[0].ExpiresAt; !got.Equal(issued) {
		t.Fatalf("pending card ExpiresAt = %v, want the issued %v", got, issued)
	}
	if _, err := h.Answer("s1", "c1", core.QuestionAnswer{OptionIndex: 1}); err != nil {
		t.Fatalf("Answer: %v", err)
	}
	_ = drain(t, ch)
}

// TestNoTimerGuidanceNeverPromisesAnExpiry pins the tool's description against the live
// timer: with no timer the model is told the card waits for a human, and with a timer it
// is told the number the hub actually fires.
func TestNoTimerGuidanceNeverPromisesAnExpiry(t *testing.T) {
	off := NewHub(nil, nil)
	off.SetDeadline(0)
	got := (&verdictToolProvider{hub: off}).Tools()["verdict.request"].Description
	if !strings.Contains(got, "no timer is set: the card waits for a human") || strings.Contains(got, "expires (") {
		t.Fatalf("no-timer guidance promises an expiry: %q", got)
	}

	on := NewHub(nil, nil)
	on.SetDeadline(60 * time.Second)
	got = (&verdictToolProvider{hub: on}).Tools()["verdict.request"].Description
	if !strings.Contains(got, "the card expires (1 minute default)") {
		t.Fatalf("60s guidance = %q, want the live timer named", got)
	}

	ninety := NewHub(nil, nil)
	ninety.SetDeadline(90 * time.Second)
	got = (&verdictToolProvider{hub: ninety}).Tools()["verdict.request"].Description
	if !strings.Contains(got, "the card expires (90 seconds default)") {
		t.Fatalf("90s guidance = %q, want the live timer named", got)
	}
}

// TestMountAppliesTheConfiguredTimer pins the config section the host routes at mount:
// the hub the capsule offers carries the configured timer, and 0 stays 0 - never the
// 20-minute default.
func TestMountAppliesTheConfiguredTimer(t *testing.T) {
	for _, tc := range []struct {
		name string
		cfg  Config
		want time.Duration
	}{
		{"zero is no timer", Config{TimeoutSeconds: 0}, 0},
		{"configured seconds", Config{TimeoutSeconds: 600}, 10 * time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &mountPlugin{cfg: tc.cfg}
			ctx := &core.Context{}
			if _, err := agent.MountAllAPI([]agent.Plugin{stubLoggerPlugin{}, p}, ctx, nil, nil); err != nil {
				t.Fatalf("api mount: %v", err)
			}
			if got := p.hub.Timeout(); got != tc.want {
				t.Fatalf("hub timer = %v, want %v", got, tc.want)
			}
		})
	}
	_ = context.Background()
}
