package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/api"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/agents"
	files "github.com/EndoTheDev/omega/harness/files"
	kanbanModule "github.com/EndoTheDev/omega/harness/kanban"
	"github.com/EndoTheDev/omega/harness/memory"
	"github.com/EndoTheDev/omega/harness/observability"
	"github.com/EndoTheDev/omega/harness/provider"
	"github.com/EndoTheDev/omega/harness/skills"
	"github.com/EndoTheDev/omega/harness/store"
	"github.com/EndoTheDev/omega/harness/terminal"
	"github.com/EndoTheDev/omega/harness/trust"
	"github.com/EndoTheDev/omega/harness/trust/approval"
	"github.com/EndoTheDev/omega/harness/trust/verdict"
	"github.com/EndoTheDev/omega/harness/web"
	"gopkg.in/yaml.v3"
)

type Config struct {
	Provider   ProviderConfig                  `yaml:"provider"`
	Providers  map[string]legacyProviderConfig `yaml:"providers,omitempty"`
	Server     ServerConfig                    `yaml:"server"`
	Store      StoreConfig                     `yaml:"store"`
	Compaction agent.CompactionConfig          `yaml:"compaction"`
	// Description is the main agent's one-line description: the home config is the
	// default agent's definition layer, and description is one of its fields.
	Description string `yaml:"description,omitempty"`
	// Shell is the shell BOTH shell faces run - the agent's shell.run tool and the
	// terminal tab's pty - per home. The word is a detected id (cmd / powershell /
	// git-bash, sh / bash / zsh / fish); empty means the platform default omega always
	// ran (cmd on windows, sh on unix). A word this machine cannot resolve fails the
	// load: the pick never decays into another shell.
	Shell string `yaml:"shell"`
	// VisionModel is the auxiliary captioner (vision_model knob). The special value
	// "default" (provider.DefaultAuxModel) follows whichever model the current run serves
	// and persists as the literal word, never a frozen model name. Empty = images ride to
	// the main provider, and a model that cannot see them fails loudly.
	VisionModel string `yaml:"vision_model"`
	TitleModel  string `yaml:"title_model"`
	// The four per-subsystem model slots: top-level knobs (provider.*_model), one settings
	// home, no per-section duplicates.
	CompactionModel string         `yaml:"compaction_model"`
	SummarizerModel string         `yaml:"summarizer_model"`
	SkillsModel     string         `yaml:"skills_model"`
	ApprovalsModel  string         `yaml:"approvals_model"`
	HTTPTimeout     int            `yaml:"http_timeout"`
	MaxTurns        int            `yaml:"max_turns"`
	Skills          SkillsConfig   `yaml:"skills"`
	Sessions        SessionsConfig `yaml:"sessions"`
	Memory          MemoryConfig   `yaml:"memory"`
	Logging         LoggingConfig  `yaml:"logging"`
	Web             WebConfig      `yaml:"web"`
	Kanban          KanbanConfig   `yaml:"kanban"`
	// Dispatch is the kanban.dispatch tool's section: the model a worker runs on when the
	// call names none (empty = the agent's model), the worker cap and the turn cap.
	Dispatch         DispatchConfig `yaml:"dispatch"`
	// AgentsModule is the agents module's section (agents: in config.yaml). The name keeps
	// the word apart from DisabledNamespaces.Agents, which holds agent NAMES: one word,
	// two meanings, and the removal scrub keys on field names.
	AgentsModule agents.Config `yaml:"agents"`
	// Trust is the whole trust module's section: the approval guard and the verdict cards
	// live under it, and levels_file names the per-folder level store (empty = trust.yaml
	// beside this file).
	Trust   TrustConfig   `yaml:"trust"`
	Process ProcessConfig `yaml:"process"`
	// Updates is the update channel: one engine, release-managed installs only.
	Updates UpdatesConfig `yaml:"updates"`
	// Desktop is the desktop shell's own config: the saved connection list the webui's
	// switcher renders. Everything else the window needs is the serve config beside it.
	Desktop  DesktopConfig      `yaml:"desktop"`
	Disabled DisabledNamespaces `yaml:"disabled"`

	// Mode is the agent mode (normal or one-tool): the home config is the main agent's
	// definition layer, and ApplyAgentLayer overlays a secondary agent's mode here.
	Mode string `yaml:"mode"`
	// ActingMode is the agent's mode of acting (act, explain-only or dry-run): the same
	// definition layer carries it, and an absent key means act.
	ActingMode string `yaml:"acting_mode"`
	// Switches is the per-feature switches block (feature name -> on/off). Absent means
	// on unless a stronger level says off.
	Switches map[string]bool `yaml:"switches,omitempty"`

	// ToolDescriptions is the per-agent manifest edit: tool name -> description text. A tool
	// the map does not name keeps the description its capsule registered, and a name the run
	// never carries is dropped. It rides the agent layer like every sibling field, so a
	// secondary agent's config.yaml overrides only that agent's manifest.
	ToolDescriptions map[string]string `yaml:"tool_descriptions,omitempty"`

	// agentName and agentToggles are the applied agent layer's runtime facts, never config
	// file state (unexported: yaml.Marshal skips them, so a settings save can never
	// persist them).
	agentName           string
	agentToggles        []string
	agentSkillsAllow    []string
	agentSkillsAllowSet bool
	agentSwitches       map[string]bool
	agentSwitchesSet    bool
}

// UnmarshalYAML decodes the document over whatever value the caller already holds.
func (c *Config) UnmarshalYAML(node *yaml.Node) error {
	// The alias type carries no UnmarshalYAML, so this cannot recurse.
	type plain Config
	decoded := plain(*c)
	if err := node.Decode(&decoded); err != nil {
		return err
	}
	next := Config(decoded)
	next.foldLegacyProviders()
	*c = next
	return nil
}

func (c *Config) foldLegacyProviders() {
	if len(c.Providers) == 0 {
		return
	}
	names := make([]string, 0, len(c.Providers))
	for name := range c.Providers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if _, ok := c.Provider.instance(name); ok {
			continue
		}
		legacy := c.Providers[name]
		c.Provider.setInstance(ProviderInstance{
			Name:   name,
			Type:   legacy.Type,
			Host:   legacy.Host,
			APIKey: legacy.APIKey,
		})
	}
	c.Providers = nil
}

// DisabledNamespaces is the config.yaml `disabled:` fold shape. An all-off namespace is
// never written: an empty list carries no state, and the all-empty key omits itself.
type DisabledNamespaces struct {
	Modules    []string `yaml:"modules"`
	SkillNames []string `yaml:"skills"`
	Tools      []string `yaml:"tools"`
	Agents     []string `yaml:"agents"`
	Features   []string `yaml:"features"`
}

// empty reports whether every namespace is nil. The skills namespace guards
// early-return so its scrub deletes a whole statement block, never a boolean operand
// inside the return expression (nm-purity scrub shape).
func (d DisabledNamespaces) empty() bool {
	if len(d.SkillNames) > 0 {
		return false
	}
	return len(d.Modules) == 0 && len(d.Tools) == 0 && len(d.Agents) == 0 && len(d.Features) == 0
}

// UnmarshalYAML accepts both shapes the config.yaml `disabled:` key has ever carried.
// Anything else fails loud: a shape the toggle writer did not produce must not decode
// to silence.
func (d *DisabledNamespaces) UnmarshalYAML(node *yaml.Node) error {
	switch {
	case node.Kind == yaml.DocumentNode && len(node.Content) == 1:
		return d.UnmarshalYAML(node.Content[0])
	case node.Kind == yaml.SequenceNode:
		var flat []string
		if err := node.Decode(&flat); err != nil {
			return err
		}
		*d = DisabledNamespaces{Modules: flat}
		return nil
	case node.Kind == yaml.MappingNode:
		// zero-value first: a re-used decode target must not inherit an earlier fold.
		type fold DisabledNamespaces
		*d = DisabledNamespaces{}
		var f fold
		if err := node.Decode(&f); err != nil {
			return err
		}
		*d = DisabledNamespaces(f)
		return nil
	case node.Tag == "!!null":
		*d = DisabledNamespaces{}
		return nil
	}
	return fmt.Errorf("config: disabled: must be a list (legacy module fold) or a key fold - got a %s", yamlDocKind(node))
}

func yamlDocKind(node *yaml.Node) string {
	switch node.Kind {
	case yaml.DocumentNode:
		return "document"
	case yaml.SequenceNode:
		return "sequence"
	case yaml.MappingNode:
		return "mapping"
	case yaml.ScalarNode:
		return "scalar"
	default:
		return "unknown"
	}
}

// sortedCopy returns a sorted copy of ns (stable yaml output); a nil slice stays nil.
func sortedCopy(names []string) []string {
	if len(names) == 0 {
		return nil
	}
	out := append([]string(nil), names...)
	sort.Strings(out)
	return out
}

// cleanNamespaces returns the fold state an empty namespace never keeps: empty lists
// become nil (the writer omits empty namespaces, the all-empty key omits itself).
func cleanNamespaces(d DisabledNamespaces) DisabledNamespaces {
	return DisabledNamespaces{
		Modules:    sortedCopy(d.Modules),
		SkillNames: sortedCopy(d.SkillNames),
		Tools:      sortedCopy(d.Tools),
		Agents:     sortedCopy(d.Agents),
		Features:   sortedCopy(d.Features),
	}
}

type WebConfig struct {
	BaseURL string `yaml:"base_url"`
}

type SkillsConfig struct {
	Dir       string `yaml:"dir"`
	SharedDir string `yaml:"shared_dir"`
}

type MemoryConfig struct {
	Enabled              bool   `yaml:"enabled"`
	UserProfileEnabled   bool   `yaml:"user_profile_enabled"`
	CharLimit            int    `yaml:"char_limit"`
	UserProfileCharLimit int    `yaml:"user_char_limit"`
	File                 string `yaml:"file"`
	UserProfileFile      string `yaml:"user_file"`
}

type LoggingConfig struct {
	Enabled bool   `yaml:"enabled"`
	File    string `yaml:"file"`
}

type ProviderConfig struct {
	ModelName string `yaml:"model_name"`
	// Serving names the row the agent serves through: a free pick into Instances, and
	// empty is the legal no-provider state. A legacy document without the key migrates
	// to the row named "default" when that row exists.
	Serving string `yaml:"serving"`
	// Instances is the whole provider stack: any name, any count, zero allowed. No
	// omitempty - an empty list is a real state and must reload as one.
	Instances []ProviderInstance `yaml:"instances"`
}

type ProviderInstance struct {
	Name   string `yaml:"name"`
	Type   string `yaml:"type"`
	Host   string `yaml:"host"`
	APIKey string `yaml:"api_key"`
}

// LegacyProviderInstance is the row name the pre-pick shapes materialize as: the flat
// provider trio, an env override on a stack with no pick, and a legacy config's serving
// row. It names a row; it is not magic - a row with any other name serves just as well.
const LegacyProviderInstance = "default"

type legacyProviderConfig struct {
	ModelName string             `yaml:"model_name"`
	Serving   *string            `yaml:"serving"`
	Instances []ProviderInstance `yaml:"instances"`
	Type      string             `yaml:"type"`
	Host      string             `yaml:"host"`
	APIKey    string             `yaml:"api_key"`
}

// UnmarshalYAML reads a provider. A flat trio becomes the "default" row; an absent
// instances key keeps whatever the value already held (the caller decoded over
// DefaultConfig, so a config that sets only provider.model_name keeps the default
// instance). An ABSENT serving key is a legacy document: it picks the row named
// "default" when that row exists, so no upgrade strands the agent. A PRESENT serving
// key - even empty - is the operator's pick and is never overridden, so removing the
// picked row can never silently fall back to another one.
func (p *ProviderConfig) UnmarshalYAML(node *yaml.Node) error {
	prev := *p
	var raw legacyProviderConfig
	if err := node.Decode(&raw); err != nil {
		return err
	}
	out := ProviderConfig{ModelName: raw.ModelName, Instances: prev.Instances}
	// An absent model_name keeps the value already held: the caller decodes.
	if out.ModelName == "" {
		out.ModelName = prev.ModelName
	}
	if raw.Instances != nil {
		out.Instances = raw.Instances
	}
	if raw.Type != "" || raw.Host != "" || raw.APIKey != "" {
		out.setInstance(ProviderInstance{
			Name:   LegacyProviderInstance,
			Type:   raw.Type,
			Host:   raw.Host,
			APIKey: raw.APIKey,
		})
	}
	switch {
	case raw.Serving != nil:
		out.Serving = *raw.Serving
	case out.instanceIndex(LegacyProviderInstance) >= 0:
		out.Serving = LegacyProviderInstance
	default:
		out.Serving = ""
	}
	*p = out
	return nil
}

func (p ProviderConfig) instanceIndex(name string) int {
	for i, inst := range p.Instances {
		if inst.Name == name {
			return i
		}
	}
	return -1
}

func (p ProviderConfig) instance(name string) (ProviderInstance, bool) {
	if i := p.instanceIndex(name); i >= 0 {
		return p.Instances[i], true
	}
	return ProviderInstance{}, false
}

// setInstance replaces the row with inst's name, or appends it. Row order is the
// operator's: nothing is moved.
func (p *ProviderConfig) setInstance(inst ProviderInstance) {
	if i := p.instanceIndex(inst.Name); i >= 0 {
		p.Instances[i] = inst
		return
	}
	p.Instances = append(p.Instances, inst)
}

// servingInstance is the row the agent serves through, and whether one exists. The pick
// is a name reference: a removed (or renamed) row leaves no serving provider, never a
// fallback to a neighbour.
func (c Config) servingInstance() (ProviderInstance, bool) {
	if c.Provider.Serving == "" {
		return ProviderInstance{}, false
	}
	return c.Provider.instance(c.Provider.Serving)
}

// setServingInstance points the serving pick at inst's endpoint: an existing row keeps
// its name, an env override on a stack with no pick materializes the legacy row, and
// otherwise the current pick's row takes the fields.
func (c *Config) setServingInstance(inst ProviderInstance) {
	switch {
	case inst.Name != "" && c.Provider.instanceIndex(inst.Name) >= 0:
		c.Provider.Serving = inst.Name
	case c.Provider.Serving == "":
		c.Provider.Serving = LegacyProviderInstance
		inst.Name = LegacyProviderInstance
	default:
		inst.Name = c.Provider.Serving
	}
	c.Provider.setInstance(inst)
}

func validInstanceName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-', c == '_':
		default:
			return false
		}
	}
	return name[0] >= 'a' && name[0] <= 'z' || name[0] >= '0' && name[0] <= '9'
}

// ServerConfig configures the HTTP listener(s). Additional addresses (the Tailscale IP so
// Traefik can route to omega) are an explicit opt-in, never a default. RunTimeout caps each
// detached /chat run's wall-clock time in seconds: a hung tool call must not brick the
// session's run slot until restart. CronHeartbeatTimeout is the cron row's quiet window in
// seconds: a live fire that reports nothing for that long paints its console row orange -
// a flag only, nothing stops or blocks the fire.
type ServerConfig struct {
	Port       int      `yaml:"port"`
	Bind       []string `yaml:"bind"`
	RunTimeout int      `yaml:"run_timeout"`
	// CronHeartbeatTimeout (config key cron_heartbeat_timeout) is read by the cron capsule
	// through the host's push, like run_timeout.
	CronHeartbeatTimeout int `yaml:"cron_heartbeat_timeout"`
	// PublicHosts (config key public_hosts) declares the public identities this serve
	// answers to - a tunnel forwards the browser's Host, which never matches the bind, so
	// without the declaration the Host guard refuses it.
	PublicHosts      []string `yaml:"public_hosts"`
	DefaultWorkspace string   `yaml:"default_workspace"`
}

// DesktopConfig is the desktop shell's config. Ruling 15: there is no desktop port - the
// window loads the instance's own origin (server.port). The instance list is the
// connection switcher's durable home; the store's index is derived and would be rebuilt.
// The three window options are the shell's own behavior: a tray-only launch, what the
// caption's minimize press does, and whether a close hides the window.
type DesktopConfig struct {
	Instances []core.SavedInstance `yaml:"instances,omitempty"`
	// StartMinimized creates the window without showing it: the launch is a tray icon and
	// nothing else until a tray click opens the window. Read once at launch.
	StartMinimized bool `yaml:"start_minimized"`
	// MinimizeToTray routes the caption's minimize press through the hide path instead of
	// the OS minimize. Decided per press.
	MinimizeToTray bool `yaml:"minimize_to_tray"`
	// CloseToTray hides the window on close and keeps the process alive. Off lets the
	// close through; a spawned agent dies with the process (the job object). Decided per
	// close, and on by default.
	CloseToTray bool `yaml:"close_to_tray"`
}

// UpdatesConfig is the update channel's own config. managed declares release-managed:
// "auto" (the default) derives it from the build stamp, so a release build is managed and
// a dev build (tag + local hash) never self-updates.
type UpdatesConfig struct {
	Channel    string `yaml:"channel"`
	AutoCheck  bool   `yaml:"auto_check"`
	AutoUpdate bool   `yaml:"auto_update"`
	Managed    string `yaml:"managed"`
}

// ManagedAuto is the managed knob's derive-from-the-build-stamp value.
const ManagedAuto = "auto"

// ManagedOn and ManagedOff are the explicit declarations.
const (
	ManagedOn  = "on"
	ManagedOff = "off"
)

type StoreConfig struct {
	DBPath string `yaml:"db_path"`
}

type SessionsConfig struct {
	// RetentionDays prunes sessions older than this. 0 = never prune.
	RetentionDays int `yaml:"retention_days"`

	SummarizeAfterHours int `yaml:"summarize_after_hours"`
}

type KanbanConfig struct {
	DBPath string `yaml:"db_path"`
}

// DispatchConfig is the kanban.dispatch tool's section. MaxWorkers bounds the workers in
// flight at once; MaxTurns bounds one worker's run. A worker's model is named on the card
// or in the call, never here.
type DispatchConfig struct {
	MaxWorkers int `yaml:"max_workers"`
	MaxTurns   int `yaml:"max_turns"`
}

// TrustConfig is the trust module's section: the approval guard and the verdict cards.
// The module is ONE switch (disabled: [trust]); a top-level approvals: or verdicts:
// section is retired and fails the load naming these keys.
type TrustConfig struct {
	// LevelsFile is the per-folder level store. Empty = the documented resolution: the
	// home-root trust.yaml when it exists (the trusted-on-upgrade law), else config/trust.yaml.
	LevelsFile string         `yaml:"levels_file"`
	Approval   ApprovalConfig `yaml:"approval"`
	Verdict    VerdictsConfig `yaml:"verdict"`
}

type ApprovalConfig struct {
	Mode string `yaml:"mode"`
	// PolicyFile names the operator policy file in the omega home (default: policy.md).
	PolicyFile string `yaml:"policy_file"`
	// PolicyCharLimit caps the policy text the reviewer reads (default: 4400).
	PolicyCharLimit int `yaml:"policy_char_limit"`
	// Monitor is the safeagents detector set's rollout: "log-only" (or empty) reports
	// WOULD-BLOCK findings and never blocks - the soak; "enforce" lets the severity tiers
	// decide.
	Monitor string `yaml:"monitor"`
	// JudgeFailClosed flips the evidence-only judge's failure law: false (the default)
	// fails open - the human still decides; true refuses the call.
	JudgeFailClosed bool `yaml:"judge_fail_closed"`
	// TestLaneAllowWorkdir lets flagged shell commands that stay inside the work folder run
	// without asking. Honoured only when the omega home carries the test-lane marker
	// (.test-lane in the home root); an ordinary home ignores the key. No settings row.
	TestLaneAllowWorkdir bool `yaml:"test_lane_allow_workdir"`
}

// VerdictsConfig is the trust module's verdict part: the auto-verdict timer.
type VerdictsConfig struct {
	// TimeoutS is how long a verdict card waits for an answer before it expires with the
	// safe answer (deny / no pick). 0 = NO TIMER: the card never auto-fires and waits for
	// a human - a first-class value, not a fallback to the default.
	TimeoutS int `yaml:"timeout_s"`
}

type ProcessConfig struct {
	LogMaxBytes      int64 `yaml:"log_max_bytes"`
	KillGraceSeconds int   `yaml:"kill_grace_seconds"`
}

// shellDefault is the per-platform default the `shell` key falls back to: the shells
// omega ran before the setting existed. Pinned against the capsule's own default by a
// test, so the two can never drift.
func shellDefault() string {
	if runtime.GOOS == "windows" {
		return "cmd"
	}
	return "sh"
}

func DefaultConfig() Config {
	return Config{
		Provider: ProviderConfig{
			Serving: LegacyProviderInstance,
			Instances: []ProviderInstance{{
				Name: LegacyProviderInstance,
				Host: "http://localhost:11434",
			}},
		},
		Server: ServerConfig{
			Port:                 8099,
			RunTimeout:           1800,
			CronHeartbeatTimeout: 600,
		},
		Store: StoreConfig{
			DBPath: "omega.db",
		},
		Sessions: SessionsConfig{
			RetentionDays:       store.DefaultHygiene().RetentionDays,
			SummarizeAfterHours: store.DefaultHygiene().SummarizeAfterHours,
		},
		Kanban: KanbanConfig{
			DBPath: "kanban.db",
		},
		Dispatch: DispatchConfig{
			MaxWorkers: kanbanModule.DefaultDispatchMaxWorkers,
			MaxTurns:   kanbanModule.DefaultDispatchMaxTurns,
		},
		Updates: UpdatesConfig{
			Channel:   "stable",
			AutoCheck: true, // reads are safe; an install stays the user's opt-in
			Managed:   ManagedAuto,
		},
		Compaction: agent.CompactionConfig{
			Enabled:             true,
			Threshold:           0.6,
			ContextWindow:       32768,
			KeepLast:            10,
			KeepFirst:           3,
			ReserveTokens:       16384,
			MaxToolOutput:       32768,
			MaxToolResultTokens: 4000,
		},
		Skills: SkillsConfig{
			Dir: "skills",
		},
		Memory: MemoryConfig{
			Enabled:              true,
			UserProfileEnabled:   true,
			CharLimit:            2200,
			UserProfileCharLimit: 2200,
			File:                 "memory.md",
			UserProfileFile:      "user.md",
		},
		Logging: LoggingConfig{
			Enabled: true,
			File:    "",
		},
		HTTPTimeout: 300,
		MaxTurns:    100,
		// the ship-dark default: manual IS the explicit default - the knob render reads the
		// field directly, no helper.
		Trust: TrustConfig{
			Approval: ApprovalConfig{
				Mode:            "manual",
				Monitor:         approval.MonitorLogOnly,
				PolicyFile:      approval.DefaultPolicyFile,
				PolicyCharLimit: approval.DefaultPolicyCharLimit,
			},
			// The verdict timer's default IS the hub's own floor, read from one constant so
			// a config-less hub and a default config can never disagree.
			Verdict: VerdictsConfig{TimeoutS: int(verdict.DefaultTimeout / time.Second)},
		},
		// The desktop window options: today's behavior is the default, so an untouched
		// config keeps hiding on close and never launches to the tray.
		Desktop: DesktopConfig{CloseToTray: true},
		// The shell both shell faces run when config.yaml names none: what omega always
		// ran before the setting existed.
		Shell: shellDefault(),
	}
}

// retiredSection names a top-level section an older omega read and where it lives now.
// An empty parent means the new name is a top-level section; else the section folds under
// parent.key.
type retiredSection struct {
	old, parent, key string
}

var retiredSections = []retiredSection{
	{old: "http_channel", key: "server"},
	{old: "approvals", parent: "trust", key: "approval"},
	{old: "verdicts", parent: "trust", key: "verdict"},
	{old: "continuous", key: "agents"},
}

func (r retiredSection) now() string {
	if r.parent == "" {
		return r.key
	}
	return r.parent + "." + r.key
}

// warnedRetired holds each retired name already reported in this process, so one name
// gets one boot line however often the config is read.
var warnedRetired sync.Map

// warnRetiredSection prints the one boot line a moved section gets. It is a var so a test
// can capture the lines.
var warnRetiredSection = func(old, now string) {
	fmt.Fprintf(os.Stderr, "omega: config: the top-level %q section is retired - omega read it as %q for this start; rename it in config.yaml\n", old+".", now)
}

// mappingKey returns the content index of key in a mapping node, or -1.
// refuseRetiredPolicyKey fails a config that still carries text under the retired
// operator policy key. The policy text lives in the file named by
// trust.approval.policy_file. An empty or absent old key loads as before.
func refuseRetiredPolicyKey(data []byte) error {
	var doc struct {
		Trust struct {
			Approval struct {
				SmartPolicy *string `yaml:"smart_policy"`
			} `yaml:"approval"`
		} `yaml:"trust"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil // the main decode reports a broken file
	}
	if doc.Trust.Approval.SmartPolicy == nil || strings.TrimSpace(*doc.Trust.Approval.SmartPolicy) == "" {
		return nil
	}
	return fmt.Errorf("config: trust.approval.smart_policy was removed: the operator policy now lives in the file named by trust.approval.policy_file (default: policy.md in the omega home). Move the text there, then start again")
}

func mappingKey(m *yaml.Node, key string) int {
	for k := 0; k+1 < len(m.Content); k += 2 {
		if m.Content[k].Value == key {
			return k
		}
	}
	return -1
}

// foldRetiredSections moves each retired top-level section to its new home in the parsed
// document, so a config.yaml written for an older omega still starts (Endo's word
// 2026-12-13: the update must not break a config built from the example file). The file is
// not written: the start reads the old name and prints the rename. When the old section
// and its new home are both set, the config is refused: two names alive, and omega cannot
// know which one the operator means.
func foldRetiredSections(data []byte) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return data, nil // the caller's own unmarshal reports the parse failure once
	}
	root := doc.Content[0]
	if root == nil || root.Kind != yaml.MappingNode {
		return data, nil
	}
	moved := false
	for _, r := range retiredSections {
		i := mappingKey(root, r.old)
		if i < 0 {
			continue
		}
		block := root.Content[i+1]
		home := root
		if r.parent != "" {
			home = nil
			if k := mappingKey(root, r.parent); k >= 0 && root.Content[k+1].Kind == yaml.MappingNode {
				home = root.Content[k+1]
			}
			if home == nil {
				root.Content = append(root.Content,
					&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: r.parent},
					&yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"})
				home = root.Content[len(root.Content)-1]
			}
		}
		if mappingKey(home, r.key) >= 0 {
			return nil, fmt.Errorf("config: the top-level %q section is retired and %q is set too - keep only %q: move what the old section still says, then delete it", r.old+".", r.now(), r.now())
		}
		home.Content = append(home.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: r.key}, block)
		root.Content = append(root.Content[:i], root.Content[i+2:]...)
		// the config is read more than once at a start: one name, one line
		if _, dup := warnedRetired.LoadOrStore(r.old, true); !dup {
			warnRetiredSection(r.old, r.now())
		}
		moved = true
	}
	if !moved {
		return data, nil
	}
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return nil, fmt.Errorf("config: move a retired section: %w", err)
	}
	enc.Close()
	return out.Bytes(), nil
}

// LoadConfig reads and validates config.yaml.
func LoadConfig(path string) (Config, error) {
	cfg := DefaultConfig()

	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return Config{}, configReadError(path, err)
		}
		data, err = foldRetiredSections(data)
		if err != nil {
			return Config{}, err
		}
		if err := yaml.Unmarshal(data, &cfg); err != nil {
			return Config{}, fmt.Errorf("parse config: %w", err)
		}
		if err := refuseRetiredPolicyKey(data); err != nil {
			return Config{}, err
		}
		if err := agent.RefuseRetiredSystemPrompt(data); err != nil {
			return Config{}, err
		}
	}

	applyEnv(&cfg)

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	folded, foldTarget, err := foldOmegaJSON(path)
	if err != nil {
		return Config{}, err
	}
	if path == "" {
		path = resolveConfigPath("")
		if path == "" && len(folded) > 0 {
			path = foldTarget
		}
	}

	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return Config{}, configReadError(path, err)
		}
		data, err = foldRetiredSections(data)
		if err != nil {
			return Config{}, err
		}
		if err := yaml.Unmarshal(data, &cfg); err != nil {
			return Config{}, fmt.Errorf("parse config: %w", err)
		}
	}

	applyEnv(&cfg)

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// configReadError wraps a failed config read. When the read hit the pre-v0.8 home-root
// location, the relocation hint rides along: a first user pointing --config at
// <home>/config.yaml used to see only the raw OS message ("The system cannot find the
// file specified") and no sign the file had moved.
func configReadError(path string, err error) error {
	if !os.IsNotExist(err) {
		return fmt.Errorf("read config: %w", err)
	}
	return fmt.Errorf("read config: %w%s", err, legacyConfigHint(path))
}

func legacyConfigHint(path string) string {
	if filepath.Base(path) != "config.yaml" {
		return ""
	}
	home := omegaHome()
	if !strings.EqualFold(canonPath(filepath.Dir(path)), home) {
		return ""
	}
	moved := home + "/config/config.yaml"
	if _, err := os.Stat(moved); err == nil {
		return fmt.Sprintf(" - the config moved to %s (v0.8 layout); pass --config %s", moved, moved)
	}
	return fmt.Sprintf(" - config.yaml lives at %s now (v0.8 layout); run `omega setup` to write one", moved)
}

// foldOmegaJSON migrates the legacy omega.json module toggle list into config.yaml. Entries
// a config.yaml that already carries the key would also name are reported in the boot
// warning but never double-written.
func foldOmegaJSON(configPath string) ([]string, string, error) {
	home := omegaHome()
	dirs := []string{}
	if configPath != "" {
		dirs = append(dirs, filepath.Dir(configPath))
	}
	dirs = append(dirs, home+"/config", home)

	var entries []string
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		path := filepath.Join(dir, "omega.json")
		data, err := os.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, "", fmt.Errorf("read omega.json: %w", err)
		}
		var doc struct {
			Disabled []string `json:"disabled"`
		}
		if err := json.Unmarshal(data, &doc); err != nil {
			return nil, "", fmt.Errorf("parse omega.json: %w", err)
		}
		if len(doc.Disabled) == 0 {
			if err := os.Remove(path); err != nil {
				return nil, "", fmt.Errorf("delete omega.json: %w", err)
			}
			continue
		}
		for _, name := range doc.Disabled {
			if !slices.Contains(entries, name) {
				entries = append(entries, name)
			}
		}
		if err := os.Remove(path); err != nil {
			return nil, "", fmt.Errorf("delete omega.json: %w", err)
		}
	}
	if len(entries) == 0 {
		return nil, "", nil
	}
	target := configPath
	if target == "" {
		target = resolveConfigPath("")
		if target == "" {
			target = home + "/config/config.yaml"
		}
	}
	if err := writeDisabled(target, DisabledNamespaces{Modules: entries}); err != nil {
		return nil, "", err
	}
	// Boot warning, loud, naming the folded entries.
	fmt.Fprintf(os.Stderr, "omega: folded module disable list %v from omega.json into %s (disabled: key, v0.13 shell law 3)\n", entries, target)
	return entries, target, nil
}

// writeDisabled writes the config.yaml `disabled:` toggle fold: parse, modify, marshal at
// the yaml node level, so comments, key order and unknown keys survive (the struct-marshal
// settings-save path normalizes; this one must not). The fold is one `disabled:` mapping, a
// namespace key per registry; an empty namespace is never written, and an all-empty fold
// drops the whole key. A legacy flat sequence under `disabled:` is REPLACED on the first
// write: the caller's fold is the authoritative full state, and a partial write would
// re-shape history it did not read. A malformed config.yaml fails loud - a write that
// destroys the file boot must parse is worse than a failed toggle.
func writeDisabled(path string, fold DisabledNamespaces) error {
	fold = cleanNamespaces(fold)
	var mapping yaml.Node
	data, err := os.ReadFile(path)
	switch {
	case os.IsNotExist(err):
		if fold.empty() {
			return nil // nothing to say, nowhere to say it
		}
		mapping = yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	case err != nil:
		return fmt.Errorf("read config: %w", err)
	default:
		if strings.TrimSpace(string(data)) != "" {
			var doc yaml.Node
			if err := yaml.Unmarshal(data, &doc); err != nil {
				return fmt.Errorf("parse config: %w", err)
			}
			if doc.Kind == yaml.DocumentNode && len(doc.Content) == 1 {
				mapping = *doc.Content[0]
			} else {
				mapping = doc
			}
		} else {
			mapping = yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		}
	}
	if mapping.Kind != yaml.MappingNode {
		return fmt.Errorf("config: top-level document is not a mapping - cannot write the disabled: key into %s", path)
	}

	// disabledSeq renders the `disabled:` value node from the fold: a mapping whose
	// namespace keys are the NON-EMPTY lists (an empty list never persists). Every empty
	// fold returns nil - the key goes away, an all-on home carries no toggle state.
	disabledSeq := func() *yaml.Node {
		if fold.empty() {
			return nil
		}
		sub := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		for _, ns := range []struct {
			key   string
			names []string
		}{
			{"modules", fold.Modules},
			{"skills", fold.SkillNames},
			{"tools", fold.Tools},
			{"agents", fold.Agents},
			{"features", fold.Features},
		} {
			if len(ns.names) == 0 {
				continue
			}
			seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
			for _, name := range ns.names {
				seq.Content = append(seq.Content,
					&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name})
			}
			sub.Content = append(sub.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: ns.key}, seq)
		}
		return sub
	}

	idx := -1
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Kind != yaml.ScalarNode {
			continue
		}
		if mapping.Content[i].Value == "disabled" {
			idx = i
			break
		}
	}
	val := disabledSeq()
	switch {
	case val == nil && idx >= 0:
		mapping.Content = append(mapping.Content[:idx], mapping.Content[idx+2:]...)
	case val != nil && idx >= 0:
		// The fold replaces whatever shape the key carried (a legacy
		// flat sequence included): the caller's fold is the full state.
		mapping.Content[idx+1] = val
	case val != nil:
		mapping.Content = append(mapping.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "disabled"}, val)
	}
	out, err := yaml.Marshal(&mapping)
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	mode := os.FileMode(0600)
	if fi, statErr := os.Stat(path); statErr == nil {
		mode = fi.Mode()
	}
	tmp := path + ".omega-disabled.tmp"
	if err := os.WriteFile(tmp, out, mode); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	if err := replaceConfigFile(tmp, path); err != nil {
		_ = os.Remove(tmp) // best-effort cleanup: the retried replace still owns its tmp
		return fmt.Errorf("replace config: %w", err)
	}
	return nil
}

// renameAttempts bounds the replace retry: a Windows handle held by an AV scan,
// indexer or editor makes os.Rename fail for a few hundred milliseconds, and
// three attempts ride that out without hiding a real failure.
const renameAttempts = 3

// renameBackoff spaces the retries (20ms, then 40ms): long enough for a
// transient handle to clear, short enough to answer a genuine failure promptly.
var renameBackoff = 20 * time.Millisecond

// renameFile is os.Rename behind a seam: the transient-replace test drives the
// failure path by wrapping it, production always calls os.Rename.
var renameFile = os.Rename

// transientRename reports the errors a held target raises on Windows: access
// denied, which Go maps to fs.ErrPermission, plus the sharing and lock
// violations, which do not map and are matched numerically on Windows only
// (the same numbers name unrelated failures elsewhere).
func transientRename(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, fs.ErrPermission) {
		return true
	}
	if runtime.GOOS != "windows" {
		return false
	}
	var errno syscall.Errno
	return errors.As(err, &errno) && (errno == 32 || errno == 33)
}

// replaceConfigFile renames tmp onto path, retrying the transient Windows
// handle errors. One log line per retry keeps the transient rate visible; the
// happy path stays silent. The caller still removes tmp when every attempt fails.
func replaceConfigFile(tmp, path string) error {
	var err error
	for attempt := 1; attempt <= renameAttempts; attempt++ {
		if err = renameFile(tmp, path); err == nil {
			return nil
		}
		if attempt == renameAttempts || !transientRename(err) {
			return err
		}
		fmt.Fprintf(os.Stderr, "omega: config replace retried after a transient file handle (attempt %d/%d): %v\n", attempt, renameAttempts, err)
		time.Sleep(renameBackoff * time.Duration(attempt))
	}
	return err
}

func applyEnv(cfg *Config) {
	serving, _ := cfg.servingInstance()
	envProvider := serving
	overridden := false
	if v := os.Getenv("OMEGA_PROVIDER"); v != "" {
		envProvider.Type = v
		overridden = true
	}
	if v := os.Getenv("OMEGA_API_KEY"); v != "" {
		envProvider.APIKey = v
		overridden = true
	}
	if v := os.Getenv("OMEGA_HOST"); v != "" {
		envProvider.Host = v
		overridden = true
	}
	if overridden {
		cfg.setServingInstance(envProvider)
	}

	for _, s := range []struct {
		env    string
		target *string
	}{
		{"OMEGA_MODEL", &cfg.Provider.ModelName},
		{"OMEGA_VISION_MODEL", &cfg.VisionModel},
		{"OMEGA_TITLE_MODEL", &cfg.TitleModel},
		{"OMEGA_DB_PATH", &cfg.Store.DBPath},
		{"OMEGA_SKILLS_DIR", &cfg.Skills.Dir},
		{"OMEGA_LOGGING_FILE", &cfg.Logging.File},
		{"OMEGA_DEFAULT_WORKSPACE", &cfg.Server.DefaultWorkspace},
		{"OMEGA_APPROVALS_MODE", &cfg.Trust.Approval.Mode},
	} {
		if v := os.Getenv(s.env); v != "" {
			*s.target = v
		}
	}

	for _, b := range []struct {
		env    string
		target *bool
	}{
		{"OMEGA_COMPACTION_ENABLED", &cfg.Compaction.Enabled},
		{"OMEGA_MEMORY_ENABLED", &cfg.Memory.Enabled},
		{"OMEGA_USER_PROFILE_ENABLED", &cfg.Memory.UserProfileEnabled},
		{"OMEGA_LOGGING_ENABLED", &cfg.Logging.Enabled},
	} {
		if v := os.Getenv(b.env); v != "" {
			*b.target = v == "1" || strings.EqualFold(v, "true")
		}
	}

	for _, n := range []struct {
		env    string
		target *int
		min    int
	}{
		{"OMEGA_PORT", &cfg.Server.Port, math.MinInt32},
		{"OMEGA_COMPACTION_CONTEXT_WINDOW", &cfg.Compaction.ContextWindow, 0},
		{"OMEGA_COMPACTION_KEEP_LAST", &cfg.Compaction.KeepLast, 0},
		{"OMEGA_COMPACTION_KEEP_FIRST", &cfg.Compaction.KeepFirst, 0},
		{"OMEGA_COMPACTION_RESERVE_TOKENS", &cfg.Compaction.ReserveTokens, 1},
		{"OMEGA_COMPACTION_MAX_TOOL_OUTPUT", &cfg.Compaction.MaxToolOutput, 1},
		{"OMEGA_COMPACTION_MAX_TOOL_RESULT_TOKENS", &cfg.Compaction.MaxToolResultTokens, 1},
		{"OMEGA_HTTP_TIMEOUT", &cfg.HTTPTimeout, 1},
		{"OMEGA_MAX_TURNS", &cfg.MaxTurns, 1},
		{"OMEGA_MEMORY_CHAR_LIMIT", &cfg.Memory.CharLimit, 1},
		{"OMEGA_POLICY_CHAR_LIMIT", &cfg.Trust.Approval.PolicyCharLimit, 1},
		{"OMEGA_USER_CHAR_LIMIT", &cfg.Memory.UserProfileCharLimit, 1},
	} {
		if v := os.Getenv(n.env); v != "" {
			if i, err := strconv.Atoi(v); err == nil && i >= n.min {
				*n.target = i
			}
		}
	}

	if v := os.Getenv("OMEGA_COMPACTION_THRESHOLD"); v != "" {
		if threshold, err := strconv.ParseFloat(v, 64); err == nil && threshold > 0 && threshold <= 1 {
			cfg.Compaction.Threshold = threshold
		}
	}
}

func (c Config) Validate() error {
	if c.Provider.ModelName == "" {
		return fmt.Errorf("config: provider.model_name is required")
	}
	if c.Server.Port <= 0 {
		return fmt.Errorf("config: server.port must be > 0, got %d", c.Server.Port)
	}
	// The provider INSTANCES: every provider is a free row of the stack - any name, any
	// count, zero allowed. The serving row is an explicit pick, so no name is required
	// here; a config whose pick names no row simply has no provider to serve and fails
	// loudly at the next run, never with a silent fallback.
	providerTypes := map[string]string{
		"ollama": "ollama", "openai": "openai", "anthropic": "anthropic", "mock": "mock",
	}
	seenInstances := make(map[string]bool, len(c.Provider.Instances))
	for _, inst := range c.Provider.Instances {
		if !validInstanceName(inst.Name) {
			return fmt.Errorf("config: provider instance name %q is invalid (want lowercase letters, digits, - or _)", inst.Name)
		}
		if seenInstances[inst.Name] {
			return fmt.Errorf("config: provider instance %q is defined twice", inst.Name)
		}
		seenInstances[inst.Name] = true
		if strings.ToLower(inst.Type) != "" && providerTypes[strings.ToLower(inst.Type)] == "" {
			return fmt.Errorf("config: provider %s.type %q is not recognized (want ollama, openai, anthropic, or mock)", inst.Name, inst.Type)
		}
		// the host is free text: no scheme forced, no URL shape required - the operator
		// decides the endpoint, and a host nothing answers fails at the request, loudly.
	}
	if c.Memory.Enabled && c.Memory.CharLimit <= 0 {
		return fmt.Errorf("config: memory.char_limit must be > 0 when memory is enabled")
	}
	if c.Memory.UserProfileEnabled && c.Memory.UserProfileCharLimit <= 0 {
		return fmt.Errorf("config: memory.user_char_limit must be > 0 when user profile is enabled")
	}
	if c.Trust.Approval.PolicyCharLimit <= 0 {
		return fmt.Errorf("config: trust.approval.policy_char_limit must be > 0")
	}
	if c.MaxTurns < 0 {
		return fmt.Errorf("config: max_turns must be >= 0, got %d", c.MaxTurns)
	}
	if c.HTTPTimeout < 0 {
		return fmt.Errorf("config: http_timeout must be >= 0, got %d", c.HTTPTimeout)
	}
	if !approval.ValidMode(c.Trust.Approval.Mode) {
		return fmt.Errorf("config: trust.approval.mode must be off, manual, or smart, got %q", c.Trust.Approval.Mode)
	}
	if !approval.ValidMonitor(c.Trust.Approval.Monitor) {
		return fmt.Errorf("config: trust.approval.monitor must be log-only or enforce, got %q", c.Trust.Approval.Monitor)
	}
	if err := terminal.ResolveShellID(c.Shell); err != nil {
		return fmt.Errorf("config: shell: %w", err)
	}
	if c.Trust.Verdict.TimeoutS < 0 {
		return fmt.Errorf("config: trust.verdict.timeout_s must be >= 0 (0 = no timer), got %d", c.Trust.Verdict.TimeoutS)
	}
	// The update channel: two channels, and the managed declaration is one of the three
	// words - a typo must fail here, never silently read as "off".
	if c.Updates.Channel != "" && c.Updates.Channel != "stable" && c.Updates.Channel != "nightly" {
		return fmt.Errorf("config: updates.channel must be stable or nightly, got %q", c.Updates.Channel)
	}
	switch strings.ToLower(c.Updates.Managed) {
	case "", ManagedAuto, ManagedOn, ManagedOff:
	default:
		return fmt.Errorf("config: updates.managed must be auto, on, or off, got %q", c.Updates.Managed)
	}
	// The saved connection list: one validator for a hand edit and the /instances PUT.
	if _, err := core.NormalizeInstances(c.Desktop.Instances); err != nil {
		return fmt.Errorf("config: desktop.instances: %v", err)
	}
	if strings.TrimSpace(c.Mode) != "" && !agent.ValidMode(strings.TrimSpace(c.Mode)) {
		return fmt.Errorf("config: mode must be %q or %q, got %q", agent.ModeNormal, agent.ModeOneTool, c.Mode)
	}
	if strings.TrimSpace(c.ActingMode) != "" && !agent.ValidActingMode(c.ActingMode) {
		return fmt.Errorf("config: acting_mode must be %q, %q or %q, got %q", agent.ActingAct, agent.ActingExplainOnly, agent.ActingDryRun, c.ActingMode)
	}
	for feature := range c.Switches {
		if !agent.KnownFeature(feature) {
			return fmt.Errorf("config: switches names unknown feature %q (want one of: %s)", feature, strings.Join(agent.KnownFeatures, ", "))
		}
	}
	return nil
}

// WatchConfig polls the config file at path for modification-time changes and calls
// onChange. A failed reload (a file briefly empty during an atomic save) is logged and the
// old config stays in effect. Runs until the caller's goroutine exits.
func WatchConfig(path string, onChange func(Config)) {
	go func() {
		var lastMod time.Time
		for range time.Tick(5 * time.Second) {
			fi, err := os.Stat(path)
			if err != nil {
				continue
			}
			if fi.ModTime().Equal(lastMod) {
				continue
			}
			lastMod = fi.ModTime()
			cfg, err := LoadConfig(path)
			if err == nil {
				onChange(cfg)
			} else {
				fmt.Fprintf(os.Stderr, "omega: config reload failed (keeping old config): %v\n", err)
			}
		}
	}()
}

func (c Config) ConfigSection(name string) (any, bool) {
	switch name {
	case "store":
		return store.Config{DBPath: c.Store.DBPath, Home: omegaHome()}, true
	case "sessions":
		return sessionsSection(c), true
	case "provider":
		return providerSection(c), true
	case "server":
		return api.Config{Port: c.Server.Port, Bind: c.Server.Bind, RunTimeout: c.Server.RunTimeout, DefaultWorkspace: c.Server.DefaultWorkspace, TitleModel: c.TitleModel, PublicHosts: c.Server.PublicHosts}, true
	case "web":
		serving, _ := c.servingInstance()
		return web.Config{APIKey: serving.APIKey, BaseURL: webBaseURL(c.Web.BaseURL, serving.Host)}, true
	case "skills":
		return skillsSection(c), true
	case "memory":
		// Home and AgentName carry the live inherit: a folder agent whose home has no file
		// of its own reads main's file at each prompt build. The file names stay as they are
		// when the layer set them, so a custom path still reads what it names.
		return memory.Config{Enabled: c.Memory.Enabled, UserProfileEnabled: c.Memory.UserProfileEnabled, CharLimit: c.Memory.CharLimit, UserProfileCharLimit: c.Memory.UserProfileCharLimit, File: c.Memory.File, UserProfileFile: c.Memory.UserProfileFile, Home: omegaHome(), AgentName: c.agentName}, true
	case "logging":
		return observability.Config{Enabled: c.Logging.Enabled, File: c.Logging.File, Home: omegaHome()}, true
	case "compactor":
		return compactionSection(c), true
	case "trust":
		return trust.Config{
			Home:       omegaHome(),
			LevelsFile: c.Trust.LevelsFile,
			Approval:   approvalSection(c),
			Verdict:    verdict.Config{TimeoutSeconds: c.Trust.Verdict.TimeoutS},
		}, true
	case "files":
		return files.Config{DefaultWorkspace: c.Server.DefaultWorkspace}, true
	case "kanban":
		return kanbanModule.Sections{Store: kanbanModule.Config{DBPath: c.Kanban.DBPath},
			Dispatch: kanbanModule.DispatchConfig{MaxWorkers: c.Dispatch.MaxWorkers, MaxTurns: c.Dispatch.MaxTurns}}, true
	case "agents":
		ag := c.AgentsModule
		ag.Disabled = slices.Clone(c.Disabled.Agents) // the disabled.agents fold rides the section
		return ag, true
	case "process":
		return terminal.RegistryConfig{
			Home:             omegaHome(),
			LogMaxBytes:      c.Process.LogMaxBytes,
			KillGraceSeconds: c.Process.KillGraceSeconds,
		}, true
	}
	return nil, false
}

func providerSection(c Config) provider.Config {
	serving, has := c.servingInstance()
	instances := make(map[string]provider.Config, len(c.Provider.Instances))
	for _, inst := range c.Provider.Instances {
		if has && inst.Name == serving.Name {
			continue // the serving row IS the base provider
		}
		instances[inst.Name] = provider.Config{
			Type:   inst.Type,
			Host:   inst.Host,
			APIKey: inst.APIKey,
		}
	}
	return provider.Config{
		Type:      serving.Type,
		ModelName: c.Provider.ModelName,
		Host:      serving.Host,
		APIKey:    serving.APIKey,
		// the pick rides as the row NAME only when that row exists: a dangling pick has
		// no serving provider, and the shell fails the next run loudly.
		Serving:   pickOrEmpty(has, serving.Name),
		Instances: instances,
	}
}

// pickOrEmpty answers the row name when the pick resolved, "" otherwise.
func pickOrEmpty(resolved bool, name string) string {
	if !resolved {
		return ""
	}
	return name
}

func approvalSection(c Config) approval.Config {
	host, key, model := approvalSlot(c)
	return approval.Config{
		Mode:                 c.Trust.Approval.Mode,
		Model:                model,
		PolicyFile:           c.Trust.Approval.PolicyFile,
		PolicyCharLimit:      c.Trust.Approval.PolicyCharLimit,
		Monitor:              c.Trust.Approval.Monitor,
		JudgeFailClosed:      c.Trust.Approval.JudgeFailClosed,
		TestLaneAllowWorkdir: c.Trust.Approval.TestLaneAllowWorkdir,
		HTTPHost:             host,
		APIKey:               key,
		Home:                 omegaHome(),
		Shell:                c.Shell,
	}
}

func sessionsSection(c Config) store.HygieneConfig {
	return store.HygieneConfig{
		RetentionDays:       c.Sessions.RetentionDays,
		SummarizeAfterHours: c.Sessions.SummarizeAfterHours,
		SummarizerModel:     c.SummarizerModel,
	}
}

func skillsSection(c Config) skills.Config {
	return skills.Config{Dir: c.Skills.Dir, SharedDir: c.Skills.SharedDir, Disabled: slices.Clone(c.Disabled.SkillNames), CuratorModel: c.SkillsModel,
		Allow: slices.Clone(c.agentSkillsAllow), AllowSet: c.agentSkillsAllowSet, Mode: agent.ModeOrDefault(c.Mode)}
}

func webBaseURL(baseURL, providerHost string) string {
	if baseURL != "" {
		return baseURL
	}
	return strings.TrimSuffix(providerHost, "/v1")
}

func compactionSection(c Config) agent.CompactionConfig {
	comp := c.Compaction
	comp.Model = c.CompactionModel
	return comp
}

func approvalSlot(c Config) (host, key, model string) {
	serving, _ := c.servingInstance()
	host = serving.Host
	key = serving.APIKey
	model = c.ApprovalsModel
	name, m := agent.ParseModelSlot(c.ApprovalsModel)
	if name == "" || name == agent.DefaultModelSlot {
		// a bare slot (or the inherit word) rides the serving wiring; the inherit word
		// with a model part keeps that model.
		if name != "" {
			model = m
		}
		return host, key, model
	}
	if inst, ok := c.Provider.instance(name); ok {
		// A prefix with no model part names an ENDPOINT only (an instance carries no model of
		// its own): the consult has no model to ask, so the slot fails closed and the gate
		// escalates, exactly like an empty one.
		host = inst.Host
		key = inst.APIKey
		model = m
	}
	return host, key, model
}
