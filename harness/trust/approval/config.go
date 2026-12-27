package approval

type Config struct {
	Mode  string `yaml:"mode"`
	Model string `yaml:"model"`
	// PolicyFile names the file in the omega home that holds the operator policy text the
	// reviewer reads. The file is read at each decision, so an edit reaches the next
	// decision. The text is trusted config, never command text.
	PolicyFile string `yaml:"policy_file"`
	// PolicyCharLimit caps the policy text the reviewer reads. The text is cut at the
	// limit.
	PolicyCharLimit int `yaml:"policy_char_limit"`
	// Monitor is the safeagents detector set's rollout mode: "log-only" (or empty) records
	// WOULD-BLOCK findings in the audit log and never blocks - the soak every new detector
	// ships through; "enforce" lets the severity tiers decide.
	Monitor string `yaml:"monitor"`
	// JudgeFailClosed flips the evidence-only judge's failure law: false (the default) fails
	// OPEN - an unreachable judge adds nothing and the human still decides; true fails
	// CLOSED - the call is refused.
	JudgeFailClosed bool `yaml:"judge_fail_closed"`
	// TestLaneAllowWorkdir lets a flagged shell command that stays inside the work folder
	// run without asking. It is honoured only when the omega home carries the test-lane
	// marker (TestLaneMarker in the home root); an ordinary home ignores the key.
	TestLaneAllowWorkdir bool `yaml:"test_lane_allow_workdir"`

	HTTPHost string `yaml:"-"`
	APIKey   string `yaml:"-"`
	Home     string `yaml:"-"`
	// Shell is the home's configured shell id (`shell` in config.yaml); the gate reads a
	// command in that shell's language. Empty = the platform default.
	Shell string `yaml:"-"`
}

const (
	ModeOff    = "off"
	ModeManual = "manual"
	ModeSmart  = "smart"
)

func Default() Config {
	return Config{Mode: ModeManual, Monitor: MonitorLogOnly, PolicyFile: DefaultPolicyFile, PolicyCharLimit: DefaultPolicyCharLimit}
}

const (
	// DefaultPolicyFile is the operator policy file in the omega home, beside memory.md
	// and user.md.
	DefaultPolicyFile = "policy.md"
	// DefaultPolicyCharLimit is the default cap on the policy text.
	DefaultPolicyCharLimit = 4400
)

func (c Config) NormalizedMode() string {
	if c.Mode == "" {
		return ModeManual
	}
	return c.Mode
}

func ValidMode(m string) bool {
	return m == "" || m == ModeOff || m == ModeManual || m == ModeSmart
}

// Detector modes: the safeagents detector set's
// rollout. Empty = MonitorLogOnly - a new detector ships dark, soaks
// on real runs, and only then flips.
const (
	MonitorLogOnly = "log-only"
	MonitorEnforce = "enforce"
)

func (c Config) NormalizedMonitor() string {
	if c.Monitor == MonitorEnforce {
		return MonitorEnforce
	}
	return MonitorLogOnly
}

// DetectorsEnforce reports whether the safeagents detector set may
// block or escalate. False (the default) is the log-only soak: findings
// are audited as WOULD-BLOCK and the call proceeds untouched.
func (c Config) DetectorsEnforce() bool { return c.NormalizedMonitor() == MonitorEnforce }

func ValidMonitor(m string) bool {
	return m == "" || m == MonitorLogOnly || m == MonitorEnforce
}
