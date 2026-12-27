package approval

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The operator policy lives in a file. These pin what the gate reads: a missing file is
// an empty policy, an edit is read at the next call, and the text is cut at the limit.
func TestPolicyText(t *testing.T) {
	home := t.TempDir()
	if got := PolicyText(home, DefaultPolicyFile, DefaultPolicyCharLimit); got != "" {
		t.Fatalf("a missing policy file gave %q, want an empty policy", got)
	}
	path := filepath.Join(home, DefaultPolicyFile)
	if err := os.WriteFile(path, []byte("  one line\n\n"), 0o600); err != nil {
		t.Fatalf("write policy: %v", err)
	}
	if got, want := PolicyText(home, DefaultPolicyFile, DefaultPolicyCharLimit), "one line"; got != want {
		t.Fatalf("PolicyText = %q, want %q", got, want)
	}
	if err := os.WriteFile(path, []byte("an edit"), 0o600); err != nil {
		t.Fatalf("rewrite policy: %v", err)
	}
	if got, want := PolicyText(home, DefaultPolicyFile, DefaultPolicyCharLimit), "an edit"; got != want {
		t.Fatalf("an edit was not read at the next call: got %q, want %q", got, want)
	}
	long := strings.Repeat("a", 30)
	if err := os.WriteFile(path, []byte(long), 0o600); err != nil {
		t.Fatalf("write long policy: %v", err)
	}
	if got := PolicyText(home, DefaultPolicyFile, 10); len(got) != 10 {
		t.Fatalf("a policy over the limit gave %d characters, want the limit of 10", len(got))
	}
	if got := PolicyText(home, "other.md", 10); got != "" {
		t.Fatalf("a named file that is missing gave %q, want an empty policy", got)
	}
}
