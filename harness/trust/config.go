package trust

import (
	"time"

	"github.com/EndoTheDev/omega/harness/trust/approval"
	"github.com/EndoTheDev/omega/harness/trust/verdict"
)

// Config is the trust module's `trust:` section: the gate's level store path plus the two
// parts that carry knobs. The levels themselves are trust.yaml's own data.
type Config struct {
	// Home is the omega home the gate's trust.yaml resolves under.
	Home string
	// LevelsFile overrides the level store path. Empty = the documented resolution: the
	// home-root trust.yaml when it exists, else config/trust.yaml.
	LevelsFile string
	// Approval is the approval guard (a top-level `approvals:` section is retired: it
	// fails the load naming trust.approval).
	Approval approval.Config
	// Verdict is the verdict cards' timer (a top-level `verdicts:` section is retired: it
	// fails the load naming trust.verdict).
	Verdict verdict.Config
}

// Default is the floor a host that routes no trust section gets: the manual guard with no
// gate tuning, and the verdict hub's own default timer (never zero, never a frozen copy).
func Default() Config {
	return Config{
		Approval: approval.Default(),
		Verdict:  verdict.Config{TimeoutSeconds: int(verdict.DefaultTimeout / time.Second)},
	}
}
