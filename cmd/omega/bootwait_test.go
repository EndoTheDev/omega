package main

import (
	"testing"
	"time"
)

// TestBootWaitReadsTheDesktopMark: the first-boot wait is the launcher's value when the
// launcher marked this serve with a sound duration, and the terminal's otherwise. A bad
// value never widens the wait.
func TestBootWaitReadsTheDesktopMark(t *testing.T) {
	cases := []struct {
		name  string
		value string
		want  time.Duration
	}{
		{"the launcher's mark", "15s", 15 * time.Second},
		{"a mark above the launcher's budget", "30s", instanceHealthBudget},
		{"a mark far above the budget", "100h", instanceHealthBudget},
		{"no mark", "", terminalBootWait},
		{"a word, not a duration", "soon", terminalBootWait},
		{"zero", "0s", terminalBootWait},
		{"a negative", "-5s", terminalBootWait},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(instanceBootWaitEnv, tc.value)
			if got := bootWait(); got != tc.want {
				t.Errorf("bootWait() with %q = %s, want %s", tc.value, got, tc.want)
			}
		})
	}
}
