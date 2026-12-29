package agent

// agent/configedit.go: the agents DEFINITION LAYER. The
// agents/<name>/config/config.yaml file is the whole definition of an
// agent; this file is its read, its write, and the laws both enforce:
//
//  1. FIELD SET - name (the directory, identity set at create),
//     description, provider, model name, max turns,
//     toggles, skills, tool_descriptions, mode, acting_mode, switches.
//     Nothing else is agent state. tool_descriptions is a map of tool
//     name -> replacement text: the manifest edit. A name the run does not
//     carry is dropped, so a typo can never invent a tool row. mode is
//     the agent mode (normal or one-tool, absent means normal).
//     acting_mode is the mode of acting (act, explain-only or dry-run,
//     absent means act) - a second field, never an overload of mode.
//     switches is the per-feature switch block keyed by feature name
//     (absent means on unless a stronger level says off).
//  2. SECRET-FREE PROVIDER - an agent names a provider INSTANCE that
//     settings already defines (type, host and api_key live there,
//     once). provider.instance is the only provider reference an agent
//     file may carry: a host, an api_key or a type written into an
//     agent file is refused on write and refused at wake. The unset
//     verb still deletes the three legacy keys, so a file written
//     before this law can be scrubbed without an editor.
//  3. ALWAYS OFF - the toggles list is the ENABLED set, and an empty
//     list enables nothing. A secondary agent never inherits main's
//     feature set. The locked pair (agent-loop + provider) is not a
//     toggle at all: it is not in the toggleable tier, so no agent can
//     turn it off, and naming it in toggles is refused as noise.
//  4. SUBSET - an agent can only enable what its host has enabled.
//     Enabling a capsule the host's disabled: fold names is refused;
//     the runtime mount intersects the two sets anyway.
//  5. SKILLS ARE AN EXPLICIT ALLOWLIST over the visible registry, and
//     empty means NO skills. Never silently inherited.
//  6. INHERIT-AS-DISABLED - main's skills, soul, user.md and memory.md
//     are VISIBLE to a secondary agent but inert until the agent
//     enables that kind. Enabling MATERIALIZES a copy into the agent
//     home (the clone law's philosophy: no live links), and never
//     clobbers a file the agent already owns.
//  7. SOUL.MD - a personality/behaviour file beside user.md and
//     memory.md, one per agent (profiles.go owns the home shape).
//  8. CLONE - a materialized full copy at birth (profiles.go).
//  9. NAME - identity, set at create; there is no rename machinery.
// 10. DELETE = delete the HOME - the definition, the persona files, the
//     agent's own skills and its own session store go together, so no
//     half-deleted folder keeps registering an agent. The main agent's
//     home is the daemon's home and never deletes.
//
// The write is node-preserving: the file is parsed as a yaml.Node and
// only the named fields are upserted, so comments, quoting and keys this
// layer does not own survive byte-intact.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"
)

// The two agent modes.
const (
	ModeNormal  = "normal"
	ModeOneTool = "one-tool"
)

// ValidMode reports whether value names an agent mode.
func ValidMode(value string) bool { return value == ModeNormal || value == ModeOneTool }

// ModeOrDefault maps an absent or empty mode to the normal default.
func ModeOrDefault(value string) string {
	if strings.TrimSpace(value) == "" {
		return ModeNormal
	}
	return strings.TrimSpace(value)
}

// The three modes of acting: how much an agent may do on its own.
const (
	ActingAct         = "act"
	ActingExplainOnly = "explain-only"
	ActingDryRun      = "dry-run"
)

// ValidActingMode reports whether value names a mode of acting.
func ValidActingMode(value string) bool {
	v := strings.TrimSpace(value)
	return v == ActingAct || v == ActingExplainOnly || v == ActingDryRun
}

// ActingModeOrDefault maps an absent or empty acting mode to act, which is the
// behaviour every agent had before the setting existed.
func ActingModeOrDefault(value string) string {
	v := strings.TrimSpace(value)
	if v == "" {
		return ActingAct
	}
	return v
}

// KnownFeatures is the closed feature-name vocabulary the switches block accepts. The
// host command table (cmd/omega appFeatures) is the source and assigns this list at
// boot; the default mirrors it so the layer validates on its own.
var KnownFeatures = []string{
	"memory", "mcp servers", "the board", "skills", "scheduled jobs", "agents",
	"settings", "run", "update", "export", "insights", "health", "web", "chat search",
}

// KnownFeature reports whether name is a feature on the list.
func KnownFeature(name string) bool { return slices.Contains(KnownFeatures, name) }

// SetKnownFeatures installs the host command table's feature names.
func SetKnownFeatures(names []string) {
	KnownFeatures = append([]string(nil), names...)
}

// FeatureSwitches is the three-level feature switch state for one agent, strongest
// level first: the settings file, the agent's own switches, the single tools. The
// strongest level that names a feature decides, so a lower level never overrides a
// higher one.
type FeatureSwitches struct {
	Host  map[string]bool
	Agent map[string]bool
	Tools map[string]bool
}

// Enabled resolves one feature. An absent entry at every level leaves the feature on.
func (f FeatureSwitches) Enabled(name string) bool {
	for _, level := range []map[string]bool{f.Host, f.Agent, f.Tools} {
		if on, set := level[name]; set {
			return on
		}
	}
	return true
}

// ErrAgentConfigLocked marks the DEFAULT agent's read-only config: the layer file is
// the home config itself (the daemon's brain), so the agents surface must never write
// it.
var ErrAgentConfigLocked = errors.New("the default agent's config is the home config - it is not editable from the agents surface")

// ErrAgentHomeLocked marks the main agent's DELETE.
var ErrAgentHomeLocked = errors.New("the main agent's home is the daemon's home - it cannot be deleted; delete a secondary agent home instead")

// ErrAgentHomeInUse marks a delete that a file lock blocked after every retry. The
// home is left whole; the error names the file another program holds.
var ErrAgentHomeInUse = errors.New("is in use by another program")

// ErrAgentNotExist marks a delete whose target home is not on disk. The
// endpoint maps it to 404 - an unknown agent is the caller's miss, never
// a server fault, and deleting an absent home is not "already done".
var ErrAgentNotExist = errors.New("unknown agent")

// AgentConfigScaffoldError marks a caller's-mistake field.
type AgentConfigScaffoldError struct{ Message string }

func (e *AgentConfigScaffoldError) Error() string { return e.Message }

// MaskedSecretPlaceholder is the mask the read lanes put in place of a stored. The
// agent package cannot import the host's constant (layer law), so the literal is
// mirrored here and a cmd/omega test pins the two strings equal.
const MaskedSecretPlaceholder = "****"

// DefaultProviderInstance is the reserved instance id that names the host's own. It
// mirrors the reserved name the host config refuses as a NAMED instance (cmd/omega
// Config.Validate), so one word cannot mean two endpoints.
const DefaultProviderInstance = "default"

// AlwaysOnAgentModules is the always-on tier, under the names the mount machinery uses.
// None is in the toggleable tier (agent/plugin.go), so none can be switched off by an
// agent or by the host - the law is structural - and naming one in toggles is refused so
// a file never claims a choice it does not have. The prompt builder rides here because a
// run without it carries no system message at all, and its switch changes nothing the
// model receives. The finished-things store rides here because it is plumbing: the dock's
// Notifications chip, the approval gate and cron read it, and cron cannot mount without
// it.
var AlwaysOnAgentModules = []string{"server", "agent-loop", "provider", "observability", "notifications", "prompt"}

// AlwaysOnTierText renders the tier for the refusal messages. Every message formats from
// this one list, so no message can name a subset of the real members.
func AlwaysOnTierText() string { return strings.Join(AlwaysOnAgentModules, ", ") }

// AgentInherit is the inherit-as-disabled block.
type AgentInherit struct {
	Skills bool `yaml:"skills" json:"skills"`
	Soul   bool `yaml:"soul" json:"soul"`
	User   bool `yaml:"user" json:"user"`
	Memory bool `yaml:"memory" json:"memory"`
}

// Any reports whether at least one artifact kind is enabled.
func (i AgentInherit) Any() bool { return i.Skills || i.Soul || i.User || i.Memory }

// AgentConfigUpdates is the PUT /agents/{name} write set, one field per item of the
// request. A nil field is untouched - the endpoint writes only what the request
// carries. MaxTurns
// writes a yaml INT node: the layer's max_turns is unmarshalled straight into
// Config.MaxTurns int at the next wake, so a quoted "42" would be a boot error, and 0
// ("no cap") is a real value: nil is what means unset.
type AgentConfigUpdates struct {
	Description      *string
	ProviderInstance *string
	ModelName        *string
	MaxTurns         *int
	Mode             *string
	ActingMode       *string
	Toggles          *[]string
	SkillsAllow      *[]string
	Switches         *map[string]bool
	Inherit          *AgentInherit
	// ToolDescriptions REPLACES the layer's tool_descriptions map (name -> text); an empty
	// map clears it. A tool the map does not name keeps the description its capsule
	// registered.
	ToolDescriptions *map[string]string
	Unset            []string

	ProviderType *string
	Host         *string
	APIKey       *string
}

// ScaffoldUnsetKeys is the dotted vocabulary `unset` accepts. An entry outside it is
// refused - the wire names a real layer key, never a guess at one.
var ScaffoldUnsetKeys = []string{
	"description",
	"provider.instance",
	"provider.model_name",
	"provider.type",
	"provider.host",
	"provider.api_key",
	"max_turns",
	"mode",
	"acting_mode",
	"toggles",
	"skills.allow",
	"switches",
	"inherit",
	"tool_descriptions",
}

// updatesSetKey reports whether this request also SETS the dotted key. A key both
// written and deleted in one request has two answers and no ordering that is obviously
// right, so it is refused loudly rather than resolved silently.
func updatesSetKey(u AgentConfigUpdates, key string) bool {
	switch key {
	case "description":
		return u.Description != nil
	case "provider.instance":
		return u.ProviderInstance != nil
	case "provider.model_name":
		return u.ModelName != nil
	case "provider.type":
		return u.ProviderType != nil
	case "provider.host":
		return u.Host != nil
	case "provider.api_key":
		return u.APIKey != nil
	case "max_turns":
		return u.MaxTurns != nil
	case "mode":
		return u.Mode != nil
	case "acting_mode":
		return u.ActingMode != nil
	case "toggles":
		return u.Toggles != nil
	case "skills.allow":
		return u.SkillsAllow != nil
	case "switches":
		return u.Switches != nil
	case "inherit":
		return u.Inherit != nil
	case "tool_descriptions":
		return u.ToolDescriptions != nil
	}
	if strings.HasPrefix(key, "tool_descriptions.") {
		return u.ToolDescriptions != nil
	}
	if strings.HasPrefix(key, "switches.") {
		return u.Switches != nil
	}
	return false
}

// HostDefinition is what the HOST allows an agent to reference: the named provider
// instances settings defines, and the host's own disabled: fold (the enabled set an
// agent's toggles must stay inside).
type HostDefinition struct {
	ProviderInstances []string
	DisabledModules   []string
	DisabledSkills    []string
	DisabledTools     []string
	DisabledAgents    []string
	DisabledFeatures  []string
}

// HostEnabledModule is the subset law's single predicate.
func (h HostDefinition) HostEnabledModule(name string) bool {
	return !slices.Contains(h.DisabledModules, name)
}

// HostEnabledSkill reports whether the host has a skill switched.
func (h HostDefinition) HostEnabledSkill(name string) bool {
	return !slices.Contains(h.DisabledSkills, name)
}

// HostConfigPath resolves the host's config file for the home.
func HostConfigPath(home string) string {
	for _, p := range []string{
		filepath.Join(home, "config", "config.yaml"),
		filepath.Join(home, "config.yaml"),
	} {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	return ""
}

// hostConfigSections is the slice of the host config LoadHostDefinition reads.
type hostConfigSections struct {
	Provider hostProviderSection `yaml:"provider"`
	// Providers is the pre-merge top-level map: the load-time fold turns it into
	// provider.instances, and a deployed config that still carries it must validate an
	// agent's provider.instance reference too.
	Providers map[string]hostProviderRow `yaml:"providers"`
	Disabled  yaml.Node                  `yaml:"disabled"`
}

// hostProviderSection is the config provider: section's instance list.
type hostProviderSection struct {
	Instances []hostProviderRow `yaml:"instances"`
}

// hostProviderRow is one provider instance row as the host config spells it.
type hostProviderRow struct {
	Name   string `yaml:"name"`
	Type   string `yaml:"type"`
	Host   string `yaml:"host"`
	APIKey string `yaml:"api_key"`
}

// LoadHostDefinition reads the host config's provider instances and disabled: fold. A
// home with no config file answers the zero definition: validation then refuses every
// instance reference loudly, which is the truth - an agent cannot reference settings
// that do not exist.
func LoadHostDefinition(home string) (HostDefinition, error) {
	var host HostDefinition
	path := HostConfigPath(home)
	if path == "" {
		return host, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return host, fmt.Errorf("read host config: %w", err)
	}
	var raw hostConfigSections
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return host, fmt.Errorf("parse host config: %w", err)
	}
	seen := map[string]bool{DefaultProviderInstance: true}
	for _, inst := range raw.Provider.Instances {
		if inst.Name != "" {
			seen[inst.Name] = true
		}
	}
	for name := range raw.Providers {
		seen[name] = true
	}
	for name := range seen {
		host.ProviderInstances = append(host.ProviderInstances, name)
	}
	slices.Sort(host.ProviderInstances)
	// The disabled: fold carries two legal shapes (cmd/omega's DisabledNamespaces).
	if raw.Disabled.Kind != 0 {
		modules, skills, tools, agents, features, err := parseDisabledFold(&raw.Disabled)
		if err != nil {
			return host, fmt.Errorf("host config %s: %w", path, err)
		}
		host.DisabledModules, host.DisabledSkills, host.DisabledTools, host.DisabledAgents = modules, skills, tools, agents
		host.DisabledFeatures = features
	}
	return host, nil
}

// disabledFold is the namespaced shape of the host config's disabled: fold.
type disabledFold struct {
	Modules  []string `yaml:"modules"`
	Skills   []string `yaml:"skills"`
	Tools    []string `yaml:"tools"`
	Agents   []string `yaml:"agents"`
	Features []string `yaml:"features"`
}

// parseDisabledFold decodes one disabled: node in either shape. A node of neither
// shape, or one that will not decode, is an ERROR: a fold that silently reads as
// "nothing disabled" would validate agent writes against a phantom everything-enabled
// host - the wrong direction for a law that refuses what the host has switched off.
func parseDisabledFold(node *yaml.Node) (modules, skills, tools, agents, features []string, err error) {
	if node.Kind == yaml.SequenceNode {
		var flat []string
		if err := node.Decode(&flat); err != nil {
			return nil, nil, nil, nil, nil, fmt.Errorf("disabled fold: %w", err)
		}
		return flat, nil, nil, nil, nil, nil
	}
	if node.Kind != yaml.MappingNode {
		return nil, nil, nil, nil, nil, fmt.Errorf("disabled fold: node kind %d is neither a mapping nor a sequence", node.Kind)
	}
	var fold disabledFold
	if err := node.Decode(&fold); err != nil {
		return nil, nil, nil, nil, nil, fmt.Errorf("disabled fold: %w", err)
	}
	return fold.Modules, fold.Skills, fold.Tools, fold.Agents, fold.Features, nil
}

// LayerValue is one string knob as the layer file gives it.
type LayerValue struct {
	Value string
	Set   bool
}

// AgentConfigLayer is the presence-aware read of one agent's layer file.
type AgentConfigLayer struct {
	Description      LayerValue
	ProviderInstance LayerValue
	ModelName        LayerValue
	Mode             LayerValue
	ActingMode       LayerValue
	MaxTurns         *int
	// Toggles is the ENABLED capsule set. Empty (or absent) is the
	// always-off default, never "inherit main's set".
	Toggles        []string
	TogglesSet     bool
	SkillsAllow    []string
	SkillsAllowSet bool
	Switches       map[string]bool
	SwitchesSet    bool
	Inherit        AgentInherit
	InheritSet     bool
	// LegacySecrets names the secret keys this file still carries. The VALUES never leave
	// the read: the lane reports the law violation, never the secret.
	LegacySecrets []string
}

// SecretFree reports whether the file honors the secret-free provider law.
func (l AgentConfigLayer) SecretFree() bool { return len(l.LegacySecrets) == 0 }

// agentLayerFile is the presence-aware decode of one agent layer file. Pointers carry
// presence: nil = the key is absent, a pointer to "" = the file explicitly set the knob
// empty. MaxTurns is decoded loosely on purpose: a hand-quoted "42" must not make the
// whole layer unreadable - the write path exists to correct exactly that node. It is a
// NAMED type, never an inline `var raw struct {. A named type's symbol is its name, so
// the tags never reach the binary.
type agentLayerFile struct {
	Description *string                  `yaml:"description"`
	Mode        *string                  `yaml:"mode"`
	ActingMode  *string                  `yaml:"acting_mode"`
	MaxTurns    any                      `yaml:"max_turns"`
	Provider    *agentLayerProviderBlock `yaml:"provider"`
	Toggles     *[]string                `yaml:"toggles"`
	Skills      *agentLayerSkillsBlock   `yaml:"skills"`
	Switches    map[string]bool          `yaml:"switches"`
	Inherit     *AgentInherit            `yaml:"inherit"`
}

// agentLayerProviderBlock is the layer's provider block: the instance reference this
// law allows, its model name, and the three RETIRED secret keys, read for PRESENCE only
// - their values never leave the read.
type agentLayerProviderBlock struct {
	Instance  *string `yaml:"instance"`
	ModelName *string `yaml:"model_name"`
	Type      *string `yaml:"type"`
	Host      *string `yaml:"host"`
	APIKey    *string `yaml:"api_key"`
}

// agentLayerSkillsBlock is the layer's skills block.
type agentLayerSkillsBlock struct {
	Allow *[]string `yaml:"allow"`
}

// RefuseRetiredSystemPrompt fails a config that still carries text under the retired
// system_prompt key. The agent's own text lives in soul.md in its home. An empty or
// absent key loads as before. A broken file is left to the main decode, which reports it.
func RefuseRetiredSystemPrompt(data []byte) error {
	var doc struct {
		SystemPrompt *string `yaml:"system_prompt"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil
	}
	if doc.SystemPrompt == nil || strings.TrimSpace(*doc.SystemPrompt) == "" {
		return nil
	}
	return fmt.Errorf("config: system_prompt was removed: the agent's own text now lives in soul.md in its home. Move the text there, then start again")
}

// ReadAgentConfigLayer reads one agent's layer with presence.
func ReadAgentConfigLayer(home, name string) (AgentConfigLayer, error) {
	var lay AgentConfigLayer
	if name == DefaultAgentName {
		return lay, fmt.Errorf("read agent config: %q is the main agent - its config is the home config, not an agent scope", name)
	}
	data, err := os.ReadFile(AgentConfigPath(home, name))
	if err != nil {
		if os.IsNotExist(err) {
			return lay, nil
		}
		return lay, fmt.Errorf("read agent config %s: %w", name, err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return lay, nil
	}
	// The retired prompt key: a folder agent config with text under it fails to load,
	// by name, exactly like the home config. Never a silent drop.
	if err := RefuseRetiredSystemPrompt(data); err != nil {
		return lay, fmt.Errorf("agent config %s: %w", name, err)
	}
	var raw agentLayerFile
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return lay, fmt.Errorf("parse agent config %s: %w", name, err)
	}
	// The write lane trims every value (upsertScalar), so the read
	// trims too: the payload must show what the write path would store.
	set := func(dst *LayerValue, v *string) {
		if v == nil {
			return
		}
		dst.Value, dst.Set = strings.TrimSpace(*v), true
	}
	set(&lay.Description, raw.Description)
	set(&lay.Mode, raw.Mode)
	set(&lay.ActingMode, raw.ActingMode)
	if raw.Provider != nil {
		set(&lay.ProviderInstance, raw.Provider.Instance)
		set(&lay.ModelName, raw.Provider.ModelName)
		for key, present := range map[string]bool{
			"provider.api_key": raw.Provider.APIKey != nil,
			"provider.host":    raw.Provider.Host != nil,
			"provider.type":    raw.Provider.Type != nil,
		} {
			if present {
				lay.LegacySecrets = append(lay.LegacySecrets, key)
			}
		}
		slices.Sort(lay.LegacySecrets)
	}
	lay.MaxTurns = coerceTurns(raw.MaxTurns)
	if raw.Toggles != nil {
		lay.Toggles, lay.TogglesSet = normalizeNames(*raw.Toggles), true
	}
	if raw.Skills != nil && raw.Skills.Allow != nil {
		lay.SkillsAllow, lay.SkillsAllowSet = normalizeNames(*raw.Skills.Allow), true
	}
	if raw.Switches != nil {
		lay.Switches = make(map[string]bool, len(raw.Switches))
		for name, on := range raw.Switches {
			lay.Switches[name] = on
		}
		lay.SwitchesSet = true
	}
	if raw.Inherit != nil {
		lay.Inherit, lay.InheritSet = *raw.Inherit, true
	}
	return lay, nil
}

// coerceTurns reads max_turns from its decoded YAML value.
func coerceTurns(v any) *int {
	switch t := v.(type) {
	case int:
		return &t
	case int64:
		n := int(t)
		return &n
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(t)); err == nil {
			return &n
		}
	}
	return nil
}

// normalizeNames trims, drops empties and duplicates, and sorts - the
// toggles list and the skills allowlist are SETS, so two files that name
// the same entries read byte-identically.
func normalizeNames(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	slices.Sort(out)
	return out
}

// validateAgentModeAndSwitches refuses a bad mode value and an unknown feature name
// in the switches block.
func validateAgentModeAndSwitches(u AgentConfigUpdates) error {
	if u.Mode != nil {
		mode := strings.TrimSpace(*u.Mode)
		if !ValidMode(mode) {
			return &AgentConfigScaffoldError{Message: fmt.Sprintf("mode %q is not a mode (want %q or %q)", *u.Mode, ModeNormal, ModeOneTool)}
		}
	}
	if u.ActingMode != nil {
		acting := strings.TrimSpace(*u.ActingMode)
		if !ValidActingMode(acting) {
			return &AgentConfigScaffoldError{Message: fmt.Sprintf("acting_mode %q is not a mode of acting (want %q, %q or %q)", *u.ActingMode, ActingAct, ActingExplainOnly, ActingDryRun)}
		}
	}
	if u.Switches != nil {
		for name := range *u.Switches {
			if !KnownFeature(name) {
				return &AgentConfigScaffoldError{Message: fmt.Sprintf("switches names unknown feature %q (want one of: %s)", name, strings.Join(KnownFeatures, ", "))}
			}
		}
	}
	return nil
}

// validateAgentUpdates is the refusal lane: every caller's-mistake field answers
// AgentConfigScaffoldError (the endpoint's 400), never a half write. host is the
// settings truth the request must respect; visible is the skill registry the agent can
// see (own + shared + main's own when inherit.skills is on).
func validateAgentUpdates(u AgentConfigUpdates, host HostDefinition, visible []string) error {
	// The secret-free law: a secret written into an agent file is a law violation.
	// Name the endpoint that actually owns it so the caller has a next step.
	for _, retired := range []struct {
		key   string
		value *string
	}{
		{"provider.type", u.ProviderType},
		{"provider.host", u.Host},
		{"provider.api_key", u.APIKey},
	} {
		if retired.value == nil {
			continue
		}
		if strings.TrimSpace(*retired.value) == MaskedSecretPlaceholder && retired.key == "provider.api_key" {
			return &AgentConfigScaffoldError{Message: fmt.Sprintf("%s is the read mask, not a secret - agent configs hold no secrets at all", retired.key)}
		}
		return &AgentConfigScaffoldError{Message: fmt.Sprintf("%s is not an agent field - agent configs are secret-free: provider type, host and api_key are defined once in settings; reference an instance with provider.instance (unset: [\"%s\"] scrubs a legacy value)", retired.key, retired.key)}
	}
	if u.ProviderInstance != nil {
		inst := strings.TrimSpace(*u.ProviderInstance)
		if inst != "" && inst != DefaultProviderInstance && !slices.Contains(host.ProviderInstances, inst) {
			known := "none configured"
			if len(host.ProviderInstances) > 0 {
				known = strings.Join(host.ProviderInstances, ", ")
			}
			return &AgentConfigScaffoldError{Message: fmt.Sprintf("provider instance %q is not defined in settings (want one of: %s, or %q for the host's own provider)", inst, known, DefaultProviderInstance)}
		}
	}
	if u.MaxTurns != nil && *u.MaxTurns < 0 {
		return &AgentConfigScaffoldError{Message: fmt.Sprintf("max_turns %d is negative (want >= 0; 0 means no cap, omit the knob to inherit)", *u.MaxTurns)}
	}
	if err := validateAgentModeAndSwitches(u); err != nil {
		return err
	}
	if u.Toggles != nil {
		for _, name := range *u.Toggles {
			name = strings.TrimSpace(name)
			if name == "" {
				return &AgentConfigScaffoldError{Message: "toggles holds an empty name"}
			}
			if slices.Contains(AlwaysOnAgentModules, name) {
				return &AgentConfigScaffoldError{Message: fmt.Sprintf("%q is in the always-on tier (%s) - it is always on and cannot be toggled", name, AlwaysOnTierText())}
			}
			if err := ValidAgentName(name); err != nil {
				return &AgentConfigScaffoldError{Message: fmt.Sprintf("toggle %q is not a capsule name: %v", name, err)}
			}
			if !host.HostEnabledModule(name) {
				return &AgentConfigScaffoldError{Message: fmt.Sprintf("toggle %q is off on the host - an agent can only enable what its host has enabled (subset law)", name)}
			}
		}
	}
	// The allowlist names real, visible skills: a typo must not silently
	// enable nothing forever, and the subset law binds here exactly as it
	// does for toggles - a skill the host switched off is refused loudly
	// at write, never accepted and then silently dropped at wake.
	if u.SkillsAllow != nil {
		for _, name := range *u.SkillsAllow {
			name = strings.TrimSpace(name)
			if name == "" {
				return &AgentConfigScaffoldError{Message: "skills.allow holds an empty name"}
			}
			if !slices.Contains(visible, name) {
				known := "none visible"
				if len(visible) > 0 {
					known = strings.Join(visible, ", ")
				}
				return &AgentConfigScaffoldError{Message: fmt.Sprintf("skill %q is not in this agent's visible registry (want one of: %s)", name, known)}
			}
			if !host.HostEnabledSkill(name) {
				return &AgentConfigScaffoldError{Message: fmt.Sprintf("skill %q is off on the host - an agent can only enable what its host has enabled (subset law)", name)}
			}
		}
	}
	if u.ToolDescriptions != nil {
		for name, text := range *u.ToolDescriptions {
			trimmed := strings.TrimSpace(name)
			if trimmed == "" || strings.ContainsAny(trimmed, " 	\r\n") {
				return &AgentConfigScaffoldError{Message: fmt.Sprintf("tool_descriptions key %q is not a tool name (a manifest row is a dotted name with no spaces)", name)}
			}
			if strings.TrimSpace(text) == "" {
				return &AgentConfigScaffoldError{Message: fmt.Sprintf("tool_descriptions[%q] is empty - a tool keeps its registered description unless the map names replacement text (unset \"tool_descriptions.%s\" removes an override)", trimmed, trimmed)}
			}
		}
	}
	for _, key := range u.Unset {
		switch {
		case key == "tool_descriptions":
		case strings.HasPrefix(key, "tool_descriptions."):
			if strings.TrimSpace(strings.TrimPrefix(key, "tool_descriptions.")) == "" {
				return &AgentConfigScaffoldError{Message: "tool_descriptions. names no tool - want tool_descriptions.<tool name> (or tool_descriptions to clear the whole map)"}
			}
		case strings.HasPrefix(key, "switches."):
			name := strings.TrimSpace(strings.TrimPrefix(key, "switches."))
			if !KnownFeature(name) {
				return &AgentConfigScaffoldError{Message: fmt.Sprintf("unset %q names unknown feature %q (want one of: %s)", key, name, strings.Join(KnownFeatures, ", "))}
			}
		default:
			if !slices.Contains(ScaffoldUnsetKeys, key) {
				return &AgentConfigScaffoldError{Message: fmt.Sprintf("unknown unset key %q (want one of: %s, or tool_descriptions.<tool>)", key, strings.Join(ScaffoldUnsetKeys, ", "))}
			}
		}
		if updatesSetKey(u, key) {
			return &AgentConfigScaffoldError{Message: fmt.Sprintf("%q is both set and unset in one request", key)}
		}
	}
	return nil
}

// UpdateAgentConfigLayer upserts the definition layer into
// agents/<name>/config/config.yaml (the agent's own layer - NEVER the home config: the
// DEFAULT agent refuses here, its config IS the home config and the agents surface
// renders it read-only). The write is atomic; untouched keys keep their comments.
// Enabling an inherit kind materializes main's artifact into the agent home, so the
// flag can never read as on while the artifact is missing.
func UpdateAgentConfigLayer(home, name string, u AgentConfigUpdates) error {
	if name == DefaultAgentName {
		return ErrAgentConfigLocked
	}
	host, err := LoadHostDefinition(home)
	if err != nil {
		return err
	}
	current, err := ReadAgentConfigLayer(home, name)
	if err != nil {
		return err
	}
	inherit := current.Inherit
	if u.Inherit != nil {
		inherit = *u.Inherit
	}
	if err := validateAgentUpdates(u, host, VisibleSkillNames(home, name, inherit.Skills)); err != nil {
		return err
	}

	path := AgentConfigPath(home, name)
	root := &yaml.Node{}
	if data, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(data))) > 0 {
		if err := yaml.Unmarshal(data, root); err != nil {
			return fmt.Errorf("parse agent config %s: %w", name, err)
		}
	} else if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("read agent config %s: %w", name, err)
	}

	mapping := rootMapping(root)
	if mapping == nil {
		root = docOf(mappingNode())
		mapping = rootMapping(root)
	}
	if u.Description != nil {
		upsertScalar(mapping, "description", strings.TrimSpace(*u.Description))
	}
	if u.ProviderInstance != nil || u.ModelName != nil {
		prov := ensureMapping(mapping, "provider")
		if u.ProviderInstance != nil {
			upsertScalar(prov, "instance", strings.TrimSpace(*u.ProviderInstance))
		}
		if u.ModelName != nil {
			upsertScalar(prov, "model_name", strings.TrimSpace(*u.ModelName))
		}
	}
	if u.MaxTurns != nil {
		// An INT node, never a string.
		upsertInt(mapping, "max_turns", *u.MaxTurns)
	}
	if u.Mode != nil {
		upsertScalar(mapping, "mode", strings.TrimSpace(*u.Mode))
	}
	if u.ActingMode != nil {
		upsertScalar(mapping, "acting_mode", strings.TrimSpace(*u.ActingMode))
	}
	if u.Toggles != nil {
		upsertSequence(mapping, "toggles", normalizeNames(*u.Toggles))
	}
	if u.Switches != nil {
		upsertSwitches(mapping, *u.Switches)
	}
	if u.SkillsAllow != nil {
		skillsMap := ensureMapping(mapping, "skills")
		upsertSequence(skillsMap, "allow", normalizeNames(*u.SkillsAllow))
	}
	if u.Inherit != nil {
		block := ensureMapping(mapping, "inherit")
		upsertBool(block, "skills", u.Inherit.Skills)
		upsertBool(block, "soul", u.Inherit.Soul)
		upsertBool(block, "user", u.Inherit.User)
		upsertBool(block, "memory", u.Inherit.Memory)
	}
	if u.ToolDescriptions != nil {
		upsertToolDescriptions(mapping, *u.ToolDescriptions)
	}
	for _, key := range u.Unset {
		unsetLayerKey(mapping, key)
	}

	out, err := yaml.Marshal(root)
	if err != nil {
		return fmt.Errorf("render agent config %s: %w", name, err)
	}
	if err := WriteFileAtomic(path, out, 0o644); err != nil {
		return err
	}
	final, err := ReadAgentConfigLayer(home, name)
	if err != nil {
		return err
	}
	return MaterializeInheritance(home, name, final)
}

// upsertSwitches replaces the layer's switches block wholesale, keys sorted so two
// writes of the same map render byte-identically. An empty map removes the block:
// absent means every feature stays on.
func upsertSwitches(mapping *yaml.Node, values map[string]bool) {
	if len(values) == 0 {
		deleteKey(mapping, "switches")
		return
	}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	slices.Sort(names)
	block := ensureMapping(mapping, "switches")
	block.Content = nil
	for _, name := range names {
		upsertBool(block, name, values[name])
	}
}

// upsertToolDescriptions replaces the layer's tool_descriptions map wholesale, keys sorted so
// two writes of the same map render byte-identically.
func upsertToolDescriptions(mapping *yaml.Node, values map[string]string) {
	block := ensureMapping(mapping, "tool_descriptions")
	block.Content = nil
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, strings.TrimSpace(name))
	}
	slices.Sort(names)
	for _, name := range names {
		upsertScalar(block, name, strings.TrimSpace(values[name]))
	}
}

// DeleteAgentHome removes one secondary agent's HOME as one verb. A name with no home
// answers ErrAgentNotExist, and a malformed name answers AgentConfigScaffoldError (the
// 400 lane) - the target is re-derived from AgentDir and asserted to sit exactly at
// <home>/agents/<name>, because a delete verb is the one place a path bug cannot be
// undone. Callers that need the session count for their confirm dialog read it BEFORE
// calling this (the counts are store business, and this package stays store-free -
// profiles.go).
func DeleteAgentHome(home, name string) error {
	if name == DefaultAgentName {
		return ErrAgentHomeLocked
	}
	if err := ValidAgentName(name); err != nil {
		return &AgentConfigScaffoldError{Message: fmt.Sprintf("delete agent: %v", err)}
	}
	dir := AgentDir(home, name)
	// Containment: the target must be a DIRECT child of <home>/agents/, named exactly.
	root := filepath.Join(home, "agents")
	if filepath.Dir(dir) != root || filepath.Base(dir) != name {
		return &AgentConfigScaffoldError{Message: fmt.Sprintf("delete agent %q: refusing a target outside %s", name, root)}
	}
	fi, err := os.Stat(dir)
	if err != nil || !fi.IsDir() {
		return ErrAgentNotExist
	}
	if err := RemoveAgentDir(dir); err != nil {
		return fmt.Errorf("delete agent %q: %w", name, err)
	}
	return nil
}

const (
	removeAttempts  = 5
	removeRetryWait = 150 * time.Millisecond
)

// RemoveAgentDir removes one agent home directory whole-or-gone. The home is first
// renamed to a hidden sibling: Windows refuses that rename while any file inside is
// open, so a locked home is never half deleted (the original folder stays untouched).
// A lock error waits briefly and retries, up to five tries. After the last try the error
// wraps ErrAgentHomeInUse and names the file another program holds.
func RemoveAgentDir(dir string) error {
	if _, err := os.Stat(dir); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	staging := filepath.Join(filepath.Dir(dir), "."+filepath.Base(dir)+".deleting")
	// A staging folder from an interrupted delete never registers as an agent; drop it
	// so the rename can land.
	_ = os.RemoveAll(staging)
	var last error
	for attempt := 0; attempt < removeAttempts; attempt++ {
		err := os.Rename(dir, staging)
		if err == nil {
			if rmErr := os.RemoveAll(staging); rmErr != nil {
				if back := os.Rename(staging, dir); back != nil {
					return fmt.Errorf("%w (and the staging folder %s could not be put back: %v - remove it by hand)", rmErr, staging, back)
				}
				return rmErr
			}
			return nil
		}
		last = err
		if !lockErr(err) {
			return err
		}
		if attempt < removeAttempts-1 {
			time.Sleep(removeRetryWait)
		}
	}
	if runtime.GOOS == "windows" {
		if held := lockedFileIn(dir); held != "" {
			return fmt.Errorf("%s %w", held, ErrAgentHomeInUse)
		}
	}
	return last
}

// lockErr reports whether err is a sharing or busy refusal: on Windows the directory
// rename answers access denied or a sharing violation, on POSIX EBUSY/ETXTBSY.
func lockErr(err error) bool {
	if err == nil {
		return false
	}
	if runtime.GOOS == "windows" {
		return errors.Is(err, syscall.Errno(5)) || errors.Is(err, syscall.Errno(32)) || errors.Is(err, syscall.Errno(33))
	}
	return errors.Is(err, syscall.EBUSY) || errors.Is(err, syscall.ETXTBSY)
}

// lockedFileIn answers the first file under dir another program holds open. The probe
// renames the file to a temporary sibling and back: it neither deletes nor reads the
// file, and the sharing violation names the file (a directory rename on Windows only
// says access denied).
func lockedFileIn(dir string) string {
	var held string
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		probe := path + ".omega-lockprobe"
		if rerr := os.Rename(path, probe); rerr != nil {
			if lockErr(rerr) {
				held = path
				return filepath.SkipAll
			}
			return nil
		}
		_ = os.Rename(probe, path)
		return nil
	})
	return held
}

// rootMapping resolves the working yamlnode mapping under a parsed document.
func rootMapping(root *yaml.Node) *yaml.Node {
	switch root.Kind {
	case 0, yaml.DocumentNode:
		if len(root.Content) == 0 {
			return nil
		}
		if inner := root.Content[0]; inner.Kind == yaml.MappingNode {
			return inner
		}
		return nil
	case yaml.MappingNode:
		return root
	default:
		return nil
	}
}

// docOf seats m inside a fresh document node.
func docOf(m *yaml.Node) *yaml.Node {
	return &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{m}}
}

func mappingNode() *yaml.Node { return &yaml.Node{Kind: yaml.MappingNode} }

// upsertScalar sets (or appends) a scalar string value under key, mutating.
func upsertScalar(m *yaml.Node, key, value string) { upsertTagged(m, key, "!!str", value) }

// upsertBool sets (or appends) a BOOL value under key.
func upsertBool(m *yaml.Node, key string, value bool) {
	upsertTagged(m, key, "!!bool", strconv.FormatBool(value))
}

// upsertInt sets (or appends) an INT value under key. The tag is what
// makes the rendered node `max_turns: 42` rather than `max_turns: "42"`
// - the value's quoting style is cleared too, since a hand-quoted
// string sitting where the int belongs must not survive the write.
func upsertInt(m *yaml.Node, key string, value int) {
	upsertTagged(m, key, "!!int", strconv.Itoa(value))
	if in := findScalar(m, key); in != nil {
		in.Style = 0
	}
}

// upsertSequence replaces (or appends) a string sequence under key.
func upsertSequence(m *yaml.Node, key string, values []string) {
	replacement := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle}
	for _, v := range values {
		replacement.Content = append(replacement.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v})
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if k := m.Content[i]; k.Kind == yaml.ScalarNode && k.Value == key {
			v := m.Content[i+1]
			v.Kind, v.Tag, v.Value = yaml.SequenceNode, "!!seq", ""
			v.Content, v.Style = replacement.Content, replacement.Style
			return
		}
	}
	m.Content = append(m.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		replacement)
}

// upsertTagged is the shared upsert. A hand-edited value node of the wrong KIND (a
// sequence where the int belongs, say) is replaced - leaving it would make the write
// silently do nothing and the wake's own parse fail at the next boot.
func upsertTagged(m *yaml.Node, key, tag, value string) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		k, v := m.Content[i], m.Content[i+1]
		if k.Kind == yaml.ScalarNode && k.Value == key {
			if v.Kind == yaml.ScalarNode {
				v.Value = value
				v.Tag = tag
				return
			}
			v.Kind = yaml.ScalarNode
			v.Content = nil
			v.Style = 0
			v.Value = value
			v.Tag = tag
			return
		}
	}
	m.Content = append(m.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: value})
}

// findScalar returns the value node stored under key.
func findScalar(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		k, v := m.Content[i], m.Content[i+1]
		if k.Kind == yaml.ScalarNode && k.Value == key && v.Kind == yaml.ScalarNode {
			return v
		}
	}
	return nil
}

// deleteKey removes key's key/value pair from mapping m, reporting whether the key.
// Every other pair - and its comments and quoting - stays byte-identical: the reset
// verb deletes, it never rewrites the neighbours.
func deleteKey(m *yaml.Node, key string) bool {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if k := m.Content[i]; k.Kind == yaml.ScalarNode && k.Value == key {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
			return true
		}
	}
	return false
}

// unsetLayerKey removes one dotted knob from the layer mapping. A sub-key removal
// prunes its parent mapping when the last sub-key goes: the layer must never carry an
// empty `provider:` block into the next wake (an empty mapping would override the home
// provider with nothing).
func unsetLayerKey(mapping *yaml.Node, key string) {
	parent, leaf, dotted := strings.Cut(key, ".")
	if !dotted {
		deleteKey(mapping, key)
		return
	}
	var sub *yaml.Node
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		k, v := mapping.Content[i], mapping.Content[i+1]
		if k.Kind == yaml.ScalarNode && k.Value == parent && v.Kind == yaml.MappingNode {
			sub = v
			break
		}
	}
	if sub == nil {
		return
	}
	deleteKey(sub, leaf)
	if len(sub.Content) == 0 {
		deleteKey(mapping, parent)
	}
}

// ensureMapping returns the mapping under key, creating it.
func ensureMapping(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		k, v := m.Content[i], m.Content[i+1]
		if k.Kind == yaml.ScalarNode && k.Value == key {
			if v.Kind == yaml.MappingNode {
				return v
			}
			replace := mappingNode()
			v.Kind = yaml.MappingNode
			v.Tag = ""
			v.Value = ""
			v.Content = replace.Content
			return v
		}
	}
	prov := mappingNode()
	m.Content = append(m.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		prov)
	return prov
}
