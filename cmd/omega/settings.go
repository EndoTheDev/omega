package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/compactor"
	"github.com/EndoTheDev/omega/harness/provider"
	"github.com/EndoTheDev/omega/harness/store"
	"github.com/EndoTheDev/omega/harness/terminal"
	"github.com/EndoTheDev/omega/harness/trust/approval"
	"github.com/EndoTheDev/omega/llm"
	"gopkg.in/yaml.v3"
)

// settings.go exposes the config.yaml knobs to the webui settings pane. The schema here is
// the single source of truth: one entry per Config field, grouped in config-file order - no
// new config keys, no duplicates.
//
// The knob/group shapes are core.SettingsKnob / core.SettingsGroup / core.SettingsSchema -
// the seam is typed end to end, so cmd/omega and http_channel cannot drift apart on the
// wire shape. maskedSecret stands in for a secret knob's value everywhere the schema is
// served (GET and save refreshes alike): the pane treats
// api_key as write-only (diff-only saves), so the plain text never rides the wire.
const maskedSecret = "****"

// maskSecret renders a secret knob's value for the wire.
func maskSecret(v string) any {
	if v == "" {
		return ""
	}
	return maskedSecret
}

// settingsSchema loads the live config and renders it as groups of
// knobs. Values come from the same LoadConfig path the server booted
// with (file + env overrides + defaults), so the pane always shows the
// effective values.
func settingsSchema(path string) (*core.SettingsSchema, error) {
	return settingsPayload(path, nil)
}

// settingsPayload renders the whole GET payload: the knob groups plus the agent scopes.
// runtimeMaxTurns is the serving agents' LIVE turn cap; nil means no serving agent (the
// CLI, a save refresh) and the loaded config's own value stands in - after a save the
// hot-apply has just pushed exactly that value, so the two lanes agree there by
// construction.
func settingsPayload(path string, runtimeMaxTurns func() int) (*core.SettingsSchema, error) {
	cfg, err := LoadConfig(path)
	if err != nil {
		return nil, err
	}
	// the whole payload is headed for the unauthenticated /settings GET
	return &core.SettingsSchema{
		Groups: settingGroups(&cfg),
		Scopes: settingsScopes(settingsScopeHome(path), &cfg, runtimeMaxTurns),
	}, nil
}

// defaultAgentScope renders the default agent's own values as a settings scope: the home
// config is its definition layer, so every knob is its own (Overridden true - there is no
// inherit above the default agent). The groups are the four an agent can set on its own;
// the form of the default agent reads them.
func defaultAgentScope(cfg *Config) core.SettingsScope {
	own := func(key string, value any) core.SettingsScopeKnob {
		return core.SettingsScopeKnob{Key: key, Value: value, Overridden: true}
	}
	instance := strings.TrimSpace(cfg.Provider.Serving)
	if instance == "" {
		instance = agent.DefaultProviderInstance
	}
	return core.SettingsScope{
		Name: agent.DefaultAgentName,
		Groups: []core.SettingsScopeGroup{
			{Key: scopeGroupKeys[0], Overridden: true, Knobs: []core.SettingsScopeKnob{
				own("provider.instance", instance),
				own("provider.model_name", cfg.Provider.ModelName),
			}},
			{Key: scopeGroupKeys[1], Overridden: true, Knobs: []core.SettingsScopeKnob{
				own("description", cfg.Description),
			}},
			{Key: scopeGroupKeys[2], Overridden: true, Knobs: []core.SettingsScopeKnob{
				own("max_turns", cfg.MaxTurns),
			}},
		},
	}
}

// DefaultAgentScope answers GET /settings?default=1: the default agent's own values,
// read from the home config it is defined by. The shell reads this optional face through
// its own local interface (the resolvedReader / instanceLister discipline).
func (s *omegaSettings) DefaultAgentScope() (core.SettingsScope, error) {
	cfg, err := LoadConfig(s.path)
	if err != nil {
		return core.SettingsScope{}, err
	}
	return defaultAgentScope(&cfg), nil
}

// settingsScopeHome anchors the agent-scope scan to the config file.
func settingsScopeHome(configPath string) string {
	dir := filepath.Dir(configPath)
	if filepath.Base(dir) == "config" {
		return filepath.Dir(dir)
	}
	return dir
}

// scopeGroupKeys is the R2 vocabulary in render order.
var scopeGroupKeys = []string{"provider", "description", "max_turns"}

// settingsScopes renders one scope per agent home under <home>/agents/. The scope NAMES
// come from agent.LoadProfiles - the roster scan the agents tab already reads, so the
// two surfaces can never disagree on which dirs are agents (main's home is the root, so
// it is never a scope; dot/underscore and malformed dirs are skipped there and here).
// R8 empty world: no agent dirs = an empty, non-nil list.
func settingsScopes(home string, cfg *Config, runtimeMaxTurns func() int) []core.SettingsScope {
	scopes := []core.SettingsScope{}
	if home == "" || cfg == nil {
		return scopes
	}
	inheritedTurns := cfg.MaxTurns
	if runtimeMaxTurns != nil {
		inheritedTurns = runtimeMaxTurns()
	}
	for _, p := range agent.LoadProfiles(home) {
		if p.Name == agent.DefaultAgentName {
			continue // main's home is the home root - not a scope (R5)
		}
		lay, err := agent.ReadAgentConfigLayer(home, p.Name)
		scope := core.SettingsScope{
			Name:   p.Name,
			Groups: scopeGroups(cfg, lay, inheritedTurns),
		}
		if err != nil {
			// The dir IS a scope (R8: no special-casing), so it rides with inherited values.
			scope.Error = err.Error()
		}
		scopes = append(scopes, scope)
	}
	return scopes
}

// scopeGroups renders the four groups for one scope. A knob whose layer entry is absent
// inherits the main value and answers overridden=false; a knob the layer NAMES - even
// with an empty value - answers the layer's value and overridden=true (the write lane
// stores an empty string as an override, so the flag must agree with it).
func scopeGroups(cfg *Config, lay agent.AgentConfigLayer, inheritedTurns int) []core.SettingsScopeGroup {
	value := func(key string, own agent.LayerValue, inherited string) core.SettingsScopeKnob {
		if own.Set {
			return core.SettingsScopeKnob{Key: key, Value: own.Value, Overridden: true}
		}
		return core.SettingsScopeKnob{Key: key, Value: inherited}
	}
	provider := []core.SettingsScopeKnob{
		// The secret-free provider law: an agent names an INSTANCE, and the type, host and
		// api_key live in settings exactly once. The scope payload therefore shows two knobs,
		// never a secret.
		value("provider.instance", lay.ProviderInstance, agent.DefaultProviderInstance),
		value("provider.model_name", lay.ModelName, cfg.Provider.ModelName),
	}
	turns := core.SettingsScopeKnob{Key: "max_turns", Value: inheritedTurns}
	if lay.MaxTurns != nil {
		turns = core.SettingsScopeKnob{Key: "max_turns", Value: *lay.MaxTurns, Overridden: true}
	}
	return []core.SettingsScopeGroup{
		{Key: scopeGroupKeys[0], Overridden: anyOverridden(provider), Knobs: provider},
		{Key: scopeGroupKeys[1], Overridden: lay.Description.Set, Knobs: []core.SettingsScopeKnob{
			value("description", lay.Description, ""),
		}},
		{Key: scopeGroupKeys[2], Overridden: turns.Overridden, Knobs: []core.SettingsScopeKnob{turns}},
	}
}

// anyOverridden is the group roll-up.
func anyOverridden(knobs []core.SettingsScopeKnob) bool {
	for _, k := range knobs {
		if k.Overridden {
			return true
		}
	}
	return false
}

// defaultConfig returns the config layer BENEATH the file: the built-in defaults
// (DefaultConfig) with the OMEGA_* environment overrides applied - exactly the value
// LoadConfig gives a knob whose key config.yaml does not name. The file itself is
// deliberately excluded: writeConfigFile marshals the whole Config, so one settings
// save materializes EVERY key, and a file-derived "default" would equal every current
// value - the settings pane's modified-dot could never light. Every knob's Default
// reads a field of this struct, never a hand-typed literal, so a Config rename breaks
// the build instead of silently drifting from the schema.
func defaultConfig() Config {
	cfg := DefaultConfig()
	applyEnv(&cfg)
	return cfg
}

// shellGroup renders the shell section from the capsule's detected list: the options are
// the ids detected now, the labels their display text, and the value the stored pick (the
// platform default when config.yaml names none).
func shellGroup(cfg *Config, choices []terminal.ShellChoice) core.SettingsGroup {
	ids := make([]string, 0, len(choices))
	labels := make(map[string]string, len(choices))
	for _, choice := range choices {
		ids = append(ids, choice.ID)
		labels[choice.ID] = choice.Label
	}
	return core.SettingsGroup{
		Key:   "shell",
		Label: "shell",
		Knobs: []core.SettingsKnob{
			{Key: "shell", Label: "Shell for commands", Type: "select",
				Value:   cfg.Shell,
				Default: defaultConfig().Shell,
				Options: ids,
				Labels:  labels,
				Live:    true,
				Help:    "The program that runs the terminal and the shell tool; the next shell reads it."},
		},
	}
}

// sendsRow is one row on the settings page "What omega sends": one service that
// receives data from this computer. The page's own words live beside its rendering
// (webui/app/components/settings/WhatOmegaSends.vue); this table is what the
// first-start question prints (Short) and what the outbound census holds against the
// code (Sources). Key is the row's id, shared with the page's table.
type sendsRow struct {
	Key     string
	Short   string
	Sources []string
}

// whatOmegaSends lists every place omega sends data off this computer, one row per
// service. TestEveryOutboundCallHasARow fails when a Go file with an outbound HTTP
// call is named by neither a row's Sources nor localOnlyCalls, and when a row names a
// file that makes no outbound call any more.
func whatOmegaSends() []sendsRow {
	return []sendsRow{
		{
			Key:   "model",
			Short: "your messages, the files the agent reads and the system prompt go to the model provider you configured",
			Sources: []string{
				"harness/provider/openai.go",
				"harness/provider/anthropic.go",
				"harness/provider/ollama.go",
				"harness/provider/provider.go",
			},
		},
		{
			Key:   "approval",
			Short: "a flagged command and your operator policy go to the approval check's decision model, credentials masked",
			Sources: []string{
				"harness/trust/approval/reviewer.go",
				"harness/trust/approval/judge.go",
			},
		},
		{
			Key:     "web",
			Short:   "a web search query or a page address goes to the web tools host you configured",
			Sources: []string{"harness/web/web_tools.go"},
		},
		{
			Key:     "browser",
			Short:   "a page address you open in the browser pane gets one request from omega",
			Sources: []string{"harness/browser/browser.go"},
		},
		{
			Key:     "mcp",
			Short:   "a tool call to an HTTP MCP server you added goes to that server",
			Sources: []string{"harness/mcp/mcp.go"},
		},
		{
			Key:   "updates",
			Short: "an update check or install talks to github.com",
			Sources: []string{
				"cmd/omega/update.go",
				"cmd/omega/update_stage.go",
				"cmd/omega/checksum.go",
				"cmd/omega/doctor.go",
			},
		},
		{
			Key:     "attach",
			Short:   "an image address you paste is fetched from that address",
			Sources: []string{"agent/api/server_images.go"},
		},
		{
			Key:   "instances",
			Short: "a saved omega connection gets a health request; the desktop tray keeps one live socket to the instance the window shows, and a window switched to a saved remote sends its chats and tool runs there",
			Sources: []string{
				"agent/api/server_instances.go",
				"cmd/omega/desktop_notify.go",
			},
		},
	}
}

// localOnlyCalls names the non-test Go files that make HTTP calls on this computer
// only: omega's own server on loopback, and the shared client the rows above ride.
// Nothing leaves through them, so no row carries them. The map is the census's
// allowlist; a file earns its line by its reason.
var localOnlyCalls = map[string]string{
	"cmd/omega/main.go":            "the boot health poll and `omega health`, to the omega server on this computer",
	"cmd/omega/desktop.go":         "the desktop window's health read of the home's own server",
	"cmd/omega/desktop_updates.go": "the tray's read of the home's own /updates channel",
	"cmd/omega/update_finalize.go": "the updater's own /updates/status read on the computer that runs it",
	"llm/provider.go":              "the shared HTTP client every row rides; it makes no call of its own",
	"llm/retry.go":                 "the shared retry wrapper every row rides; it makes no call of its own",
}

// settingGroups builds the full knob inventory from a config.
func settingGroups(cfg *Config) []core.SettingsGroup {
	def := defaultConfig()
	return []core.SettingsGroup{
		{
			Key:   "provider",
			Label: "provider",
			Knobs: []core.SettingsKnob{
				// the connection subgroup and the instances subgroup MERGED.
				{Key: "provider.instances", Label: "provider instances", Type: "providers",
					Value: providerInstancesKnob(cfg),
					// The default is the same single row rendered through the same function, so the
					// shapes (and the modified-dot comparison) cannot drift.
					Default: providerInstancesKnob(&def), Live: true,
					Help: "every provider is a named instance: the name is the instance id the model pickers and slots speak (instance:model), so two accounts of one type are two rows. Rows carry a name, a type, a host and an api key, all editable here: the host is free text the operator owns (no scheme forced), and the api key is write-only - a saved key shows as a mask, typing a new one replaces it, an empty cell keeps it. Every row is free: any name, any count, rename or remove any row at any time - the last one included. Changes apply live"},
				{Key: "provider.serving", Label: "serving provider", Type: "select",
					Value:   cfg.Provider.Serving,
					Default: def.Provider.Serving,
					Options: providerServingOptions(cfg),
					Live:    true,
					Help:    "the provider the agent serves: one row of the stack, picked by name. the pick is a free reference - rename or remove any row and the pick follows nothing; a pick whose row is gone (or an empty stack) leaves no serving provider and the next run fails loudly, never a silent fallback. applies live"},
				{Key: "provider.model_name", Label: "model name", Type: "model",
					Value: cfg.Provider.ModelName,
					Help:  "default model the agent serves; the webui model picker overrides per chat; applies on restart"},
				{Key: "provider.vision_model", Label: "vision model", Type: "model", Filter: "vision", DefaultOption: true,
					Value:   cfg.VisionModel,
					Default: def.VisionModel, Live: true,
					Help: "auxiliary captioner model for image messages; \"default\" follows the model the current chat runs (the composer's chip), resolved per call - useful only when that model can see images (the caption hop exists for a blind main model, so \"default\" on a blind one sends the image there and the run fails on the caption); the dropdown lists vision-capable models only; empty = images reach the main model unchanged and may fail loudly; applies live"},
				{Key: "provider.title_model", Label: "title model", Type: "model", DefaultOption: true,
					Value:   cfg.TitleModel,
					Default: def.TitleModel, Live: true,
					Help: "cheap model for session titles; empty or \"default\" = the model this chat runs (resolved per call); applies live"},
				{Key: "provider.compaction_model", Label: "compaction model", Type: "model", Slot: true, DefaultOption: true,
					Value:   cfg.CompactionModel,
					Default: def.CompactionModel, Live: true,
					Help: "model the compaction summarizer consults; instance:model rides a named provider instance (empty or \"default\" = the session provider model, resolved per call); applies live"},
				{Key: "provider.summarizer_model", Label: "summarizer model", Type: "model", Slot: true, DefaultOption: true,
					Value:   cfg.SummarizerModel,
					Default: def.SummarizerModel, Live: true,
					Help: "model the hygiene job consults for session summaries; instance:model rides a named provider instance (empty or \"default\" = the session provider model, resolved per call); applies live - the next sweep consults it (the report names the slot)"},
				{Key: "provider.skills_model", Label: "skills curator model", Type: "model", Slot: true, DefaultOption: true,
					Value:   cfg.SkillsModel,
					Default: def.SkillsModel, Live: true,
					Help: "model the weekly skills curator consults for merge/distill proposals; instance:model rides a named provider instance (empty or \"default\" = the session provider model, resolved per call); applies live - the next curator action consults it"},
				{Key: "provider.approvals_model", Label: "approval decision model", Type: "model", Slot: true, Filter: "decision",
					Value:   cfg.ApprovalsModel,
					Default: def.ApprovalsModel, Live: true,
					Help: "decision model the smart approval gate consults; instance:model routes the consult through a named provider instance (empty = fail-closed, every gated command escalates); applies live"},
			},
		},
		shellGroup(cfg, terminal.ShellChoices()),
		{
			Key:   "desktop",
			Label: "desktop",
			Knobs: []core.SettingsKnob{
				{Key: "desktop.instances", Label: "Saved connections", Type: "instances",
					Value: desktopInstancesKnob(cfg), Default: desktopInstancesKnob(&def), Live: true,
					Help: "The omega addresses the status bar lists and switches to, one name and address each; applies at once."},
				{Key: "desktop.start_minimized", Label: "Start omega in the tray", Type: "toggle",
					Value: cfg.Desktop.StartMinimized, Default: def.Desktop.StartMinimized,
					Help: "The window starts hidden and only the tray icon shows until you open it; applies at the next launch."},
				{Key: "desktop.minimize_to_tray", Label: "Minimize to the tray", Type: "toggle",
					Value: cfg.Desktop.MinimizeToTray, Default: def.Desktop.MinimizeToTray, Live: true,
					Help: "The minimize button hides the window to the tray instead of the taskbar; applies at once."},
				{Key: "desktop.close_to_tray", Label: "Close to the tray", Type: "toggle",
					Value: cfg.Desktop.CloseToTray, Default: def.Desktop.CloseToTray, Live: true,
					Help: "Closing the window keeps omega running in the tray, and off exits and stops agents with it."},
			},
		},
		{
			Key:   "server",
			Label: "server",
			Knobs: []core.SettingsKnob{
				{Key: "server.port", Label: "Port", Type: "number",
					Min: ptrF(1), Max: ptrF(math.MaxUint16), Step: ptrF(1),
					Value:   cfg.Server.Port,
					Default: def.Server.Port,
					Help:    "The port omega listens on for the web page; applies on restart."},
				{Key: "server.bind", Label: "Addresses omega answers", Type: "bindlist",
					Value:   strings.Join(cfg.Server.Bind, ", "),
					Default: strings.Join(def.Server.Bind, ", "),
					Help:    "The addresses omega listens on; empty answers only this computer."},
				{Key: "server.run_timeout", Label: "Longest run", Type: "number",
					Min: ptrF(1), Step: ptrF(1),
					Value:   cfg.Server.RunTimeout,
					Default: def.Server.RunTimeout,
					Help:    "Seconds a run may take before omega stops it; chat runs read it on restart and scheduled jobs on their next fire."},
				{Key: "server.cron_heartbeat_timeout", Label: "When a silent job is marked orange", Type: "number",
					Min: ptrF(1), Step: ptrF(1),
					Value:   cfg.Server.CronHeartbeatTimeout,
					Default: def.Server.CronHeartbeatTimeout,
					Live:    true,
					Help:    "Seconds a scheduled job may go quiet before its row turns orange; it only warns and never stops the job."},
				{Key: "server.default_workspace", Label: "Start folder", Type: "text",
					Value: cfg.Server.DefaultWorkspace, Live: true,
					Default: def.Server.DefaultWorkspace,
					Help:    "The folder new chats work in; empty uses the folder omega was started from."},
			},
		},
		{
			Key:   "store",
			Label: "store",
			Knobs: []core.SettingsKnob{
				{Key: "store.db_path", Label: "Database file", Type: "text",
					Value:   cfg.Store.DBPath,
					Default: def.Store.DBPath,
					Help:    "The SQLite file that holds your chats, relative to the folder omega runs in; applies on restart."},
			},
		},
		{
			Key:   "updates",
			Label: "updates",
			Knobs: []core.SettingsKnob{
				{Key: "updates.channel", Label: "Update channel", Type: "select",
					Options: []string{"stable", "nightly"},
					Value:   cfg.Updates.Channel, Live: true,
					Default: def.Updates.Channel,
					Help:    "Stable gets finished releases and nightly gets the newest pre-release build; the next update check reads it."},
				{Key: "updates.auto_check", Label: "Look for updates", Type: "toggle",
					Value: cfg.Updates.AutoCheck, Live: true,
					Default: def.Updates.AutoCheck,
					Help:    "Omega asks GitHub for a new version every six hours; it only reads the list and never downloads or installs."},
				{Key: "updates.auto_update", Label: "Install updates by itself", Type: "toggle",
					Value: cfg.Updates.AutoUpdate, Live: true,
					Default: def.Updates.AutoUpdate,
					Help:    "A new version installs and omega restarts when no run is live; with a run live it waits until you say so."},
				{Key: "updates.managed", Label: "Who installs updates", Type: "select",
					Options: []string{ManagedAuto, ManagedOn, ManagedOff},
					Value:   cfg.Updates.Managed, Live: true,
					Default: def.Updates.Managed,
					Help:    "Auto lets a release build update itself and a dev build never; on or off declares that choice for you."},
			},
		},
		{
			Key:   "sessions",
			Label: "sessions",
			Knobs: []core.SettingsKnob{
				{Key: "sessions.retention_days", Label: "Keep chats for this many days", Type: "number",
					Min: ptrF(0), Step: ptrF(1),
					Value: cfg.Sessions.RetentionDays, Live: true,
					Default: def.Sessions.RetentionDays,
					Help:    "A chat unused for longer than this many days is deleted on the next clean-up and pinned chats stay; 0 keeps every chat."},
				{Key: "sessions.summarize_after_hours", Label: "Summarize a chat after this many hours", Type: "number",
					Min: ptrF(0), Step: ptrF(1),
					Value: cfg.Sessions.SummarizeAfterHours, Live: true,
					Default: def.Sessions.SummarizeAfterHours,
					Help:    "A quiet chat without a summary gets one after this many idle hours; 0 uses the 24-hour default."},
				// The summarizer's model moved to provider settings: provider.summarizer_model.
			},
		},
		{
			Key:    "compaction",
			Label:  "compaction",
			Module: "compactor",
			Knobs:  compactionKnobs(cfg, &def),
		},
		{
			Key:   "runtime",
			Label: "runtime",
			Knobs: []core.SettingsKnob{
				{Key: "http_timeout", Label: "How long omega waits for the model", Type: "number",
					Min: ptrF(1), Step: ptrF(1),
					Value:   cfg.HTTPTimeout,
					Default: def.HTTPTimeout,
					Help:    "Seconds a model call may take before omega stops it; applies at once.", Live: true},
				{Key: "max_turns", Label: "max turns", Type: "number",
					Min: ptrF(0), Step: ptrF(1),
					Value: cfg.MaxTurns, Live: true,
					Default: def.MaxTurns,
					Help:    "tool-loop turn cap per chat; applies live - the next run reads it (0 = the 100 default)"},
				{Key: "dispatch.max_workers", Label: "workers at once", Type: "number",
					Min: ptrF(1), Step: ptrF(1),
					Value: cfg.Dispatch.MaxWorkers,
					Default: def.Dispatch.MaxWorkers,
					Help:    "workers allowed to run at once, and a dispatch past the cap is refused."},
				{Key: "dispatch.max_turns", Label: "worker turn cap", Type: "number",
					Min: ptrF(1), Step: ptrF(1),
					Value: cfg.Dispatch.MaxTurns,
					Default: def.Dispatch.MaxTurns,
					Help:    "turns one dispatched worker may take, and at the cap the run ends."},
			},
		},
		{
			Key:   "tools",
			Label: "tools",
			Knobs: toolsKnobs(cfg, &def),
		},
		{
			Key:    "skills",
			Label:  "skills",
			Module: "skills",
			Knobs: []core.SettingsKnob{
				{Key: "skills.dir", Label: "skills directory", Type: "text",
					Value:   cfg.Skills.Dir,
					Default: def.Skills.Dir,
					Help:    "loaded at startup; applies on restart"},
				// The curator's model moved to provider settings: provider.skills_model.
			},
		},
		{
			Key:    "memory",
			Label:  "memory",
			Module: "memory",
			Knobs: []core.SettingsKnob{
				{Key: "memory.enabled", Label: "enabled", Type: "toggle",
					Value:   cfg.Memory.Enabled,
					Default: def.Memory.Enabled,
					Help:    "persistent memory system; applies on restart"},
				{Key: "memory.user_profile_enabled", Label: "user profile enabled", Type: "toggle",
					Value:   cfg.Memory.UserProfileEnabled,
					Default: def.Memory.UserProfileEnabled,
					Help:    "user-profile memory file; applies on restart"},
				{Key: "memory.char_limit", Label: "char limit", Type: "number",
					Min: ptrF(1), Step: ptrF(1),
					Value:   cfg.Memory.CharLimit,
					Default: def.Memory.CharLimit,
					Help:    "memory file budget in characters; applies on restart"},
				{Key: "memory.user_char_limit", Label: "user profile char limit", Type: "number",
					Min: ptrF(1), Step: ptrF(1),
					Value:   cfg.Memory.UserProfileCharLimit,
					Default: def.Memory.UserProfileCharLimit,
					Help:    "user-profile budget in characters; applies on restart"},
				{Key: "memory.file", Label: "memory file", Type: "text",
					Value:   cfg.Memory.File,
					Default: def.Memory.File, Help: "applies on restart"},
				{Key: "memory.user_file", Label: "user profile file", Type: "text",
					Value:   cfg.Memory.UserProfileFile,
					Default: def.Memory.UserProfileFile, Help: "applies on restart"},
			},
		},
		{
			Key:   "logging",
			Label: "logging",
			Knobs: []core.SettingsKnob{
				{Key: "logging.enabled", Label: "Write a log file", Type: "toggle",
					Value:   cfg.Logging.Enabled,
					Default: def.Logging.Enabled,
					Help:    "Omega writes its own log file next to its data; applies on restart."},
				{Key: "logging.file", Label: "Log file", Type: "text",
					Value:   cfg.Logging.File,
					Default: def.Logging.File,
					Help:    "The name of the log file; empty uses the name omega picks, applies on restart."},
			},
		},
		{
			Key:    "trust",
			Label:  "trust",
			Module: "trust",
			Knobs: []core.SettingsKnob{
				// The levels part: the per-folder gate store. Empty = the documented resolution (the
				// home-root trust.yaml when it exists, else config/trust.yaml).
				{Key: "trust.levels_file", Label: "File of the trust levels", Type: "text",
					Value:   cfg.Trust.LevelsFile,
					Default: def.Trust.LevelsFile,
					Help:    "The file that lists folder trust levels; empty uses the home's own trust.yaml."},
				{Key: "trust.approval.mode", Label: "When omega asks before it acts", Type: "select",
					Options: []string{"off", "manual", "smart"},
					Value:   cfg.Trust.Approval.Mode, Live: true,
					Default: def.Trust.Approval.Mode,
					Help:    "Manual asks you before a risky command, smart lets a judge decide first, and off turns the gate off."},
				// The decision model moved to provider settings: provider.approvals_model.
				{Key: "trust.approval.policy_file", Label: "Policy file", Type: "text",
					Value: cfg.Trust.Approval.PolicyFile, Live: true,
					Default: def.Trust.Approval.PolicyFile,
					Help:    "The file in the omega home that holds your words for the judge, read again at each decision without a restart."},
				{Key: "trust.approval.policy_char_limit", Label: "Policy char limit", Type: "number",
					Value: cfg.Trust.Approval.PolicyCharLimit, Live: true,
					Default: def.Trust.Approval.PolicyCharLimit,
					Help:    "The most characters of the policy file the judge reads, cut at the limit."},
				// The safeagents detector set's rollout. New detectors ship in the log-only
				// soak: findings land in the audit log as WOULD-BLOCK and no call is touched
				// until a real-run soak shows no false-positive pile.
				{Key: "trust.approval.monitor", Label: "What omega records about new detectors", Type: "select",
					Options: []string{approval.MonitorLogOnly, approval.MonitorEnforce},
					Value:   cfg.Trust.Approval.Monitor, Live: true,
					Default: def.Trust.Approval.Monitor,
					Help:    "Log-only records what the new detectors would block, while enforce blocks high risks and asks you on milder ones."},
				{Key: "trust.approval.judge_fail_closed", Label: "Stop when the judge cannot be reached", Type: "toggle",
					Value: cfg.Trust.Approval.JudgeFailClosed, Live: true,
					Default: def.Trust.Approval.JudgeFailClosed,
					Help:    "On refuses the command when the judge is offline, and off lets it through to your card."},
				// 0 is a first-class value here: no timer, the card waits for a human. The
				// label and the help both say it, so the zero never reads as "unset".
				{Key: "trust.verdict.timeout_s", Label: "How long a verdict card waits (0 = no timer)", Type: "number",
					Min: ptrF(0), Step: ptrF(1),
					Value: cfg.Trust.Verdict.TimeoutS, Live: true,
					Default: def.Trust.Verdict.TimeoutS,
					Help:    "Seconds a verdict card waits for your answer before it expires and the run gets the safe answer; 0 = NO TIMER, it waits for you."},
			},
		},
	}
}

// compactionKnobs renders the agent.CompactionConfig section.
func compactionKnobs(cfg, def *Config) []core.SettingsKnob {
	c := &cfg.Compaction
	d := &def.Compaction
	return []core.SettingsKnob{
		{Key: "compaction.enabled", Label: "enabled", Type: "toggle",
			Value:   c.Enabled,
			Default: d.Enabled,
			Help:    "summarize history when the token budget is exceeded", Live: true},
		{Key: "compaction.threshold", Label: "threshold", Type: "number",
			Min: ptrF(0.05), Max: ptrF(1), Step: ptrF(0.05),
			Value:   c.Threshold,
			Default: d.Threshold,
			Help:    "fraction of the context window that triggers compaction", Live: true},
		{Key: "compaction.context_window", Label: "context window", Type: "number",
			Min: ptrF(0), Step: ptrF(1),
			Value:   c.ContextWindow,
			Default: d.ContextWindow,
			Help:    "model context window in tokens the budget is measured against; 0 = auto (probed from the provider at startup)", Live: true},
		{Key: "compaction.keep_first", Label: "keep first", Type: "number",
			Min: ptrF(0), Step: ptrF(1),
			Value:   c.KeepFirst,
			Default: d.KeepFirst,
			Help:    "turns kept word for word at the start of the chat, 0 keeps no start", Live: true},
		{Key: "compaction.keep_last", Label: "keep last", Type: "number",
			Min: ptrF(0), Step: ptrF(1),
			Value:   c.KeepLast,
			Default: d.KeepLast,
			Help:    "turns kept word for word at the end of the chat", Live: true},
		{Key: "compaction.reserve_tokens", Label: "reserve tokens", Type: "number",
			Min: ptrF(1), Step: ptrF(1),
			Value:   c.ReserveTokens,
			Default: d.ReserveTokens,
			Help:    "tokens reserved for the summary response", Live: true},
	}
}

// toolsKnobs renders the two limits on a tool result. They keep their compaction.* keys so
// an old config still loads, but they are no limit OF a compact: every tool result passes
// them, whether a compact ever runs in the chat or not.
func toolsKnobs(cfg, def *Config) []core.SettingsKnob {
	c := &cfg.Compaction
	d := &def.Compaction
	return []core.SettingsKnob{
		{Key: "compaction.max_tool_output", Label: "Longest tool result kept", Type: "number",
			Min: ptrF(1), Step: ptrF(1),
			Value:   c.MaxToolOutput,
			Default: d.MaxToolOutput,
			Help:    "The most characters of one tool result that enter the chat; a longer result keeps its start and its end and drops the middle, and this cap holds for every tool result, compact or not."},
		{Key: "compaction.max_tool_result_tokens", Label: "When a tool result goes to a file", Type: "number",
			Min: ptrF(1), Step: ptrF(1),
			Value:   c.MaxToolResultTokens,
			Default: d.MaxToolResultTokens,
			Help:    "A tool result above this many estimated tokens is written whole to a file in the chat's folder and the chat keeps a pointer with its size and line count; it holds for every tool result, compact or not."},
	}
}

func ptrF(n float64) *float64 { return &n }

// providerInstancesKnob renders the provider instances as the list editor's value. The
// list order is the config.yaml order, so the pane never reshuffles its rows between
// reloads.
func providerInstancesKnob(cfg *Config) []map[string]any {
	out := make([]map[string]any, 0, len(cfg.Provider.Instances))
	for _, inst := range cfg.Provider.Instances {
		out = append(out, map[string]any{
			"name":    inst.Name,
			"type":    strings.ToLower(inst.Type),
			"host":    inst.Host,
			"api_key": maskSecret(inst.APIKey),
		})
	}
	return out
}

// providerServingOptions lists the stack's row names for the serving picker: one option
// per row, in config order. The stored value is a row NAME - the same reference shape the
// auxiliary model slots speak, so renaming a row is renaming the pick's target.
func providerServingOptions(cfg *Config) []string {
	names := make([]string, 0, len(cfg.Provider.Instances))
	for _, inst := range cfg.Provider.Instances {
		names = append(names, inst.Name)
	}
	return names
}

// desktopInstancesKnob renders the saved connections as the list editor's value. The
// list order is the config.yaml order, so the pane never reshuffles its rows between
// reloads and a save cannot reorder the file.
func desktopInstancesKnob(cfg *Config) []map[string]any {
	out := make([]map[string]any, 0, len(cfg.Desktop.Instances))
	for _, inst := range cfg.Desktop.Instances {
		row := map[string]any{
			"name": inst.Name,
			"url":  inst.URL,
		}
		// the flag rides only when set: a verified row and an absent flag are one row, so a
		// pane round trip can never dirty a list that did not change.
		if inst.Unverified {
			row["unverified"] = true
		}
		out = append(out, row)
	}
	return out
}

// applyDesktopInstances sets the saved-connection list from the switcher's PUT payload
// (JSON objects) or a Go caller's typed slice.
func applyDesktopInstances(cfg *Config, key string, raw any) error {
	var rows []core.SavedInstance
	switch list := raw.(type) {
	case []core.SavedInstance:
		rows = list
	case []any:
		rows = make([]core.SavedInstance, 0, len(list))
		for i, item := range list {
			obj, ok := item.(map[string]any)
			if !ok {
				return fmt.Errorf("%s: entry %d: expected an object, got %T", key, i, item)
			}
			name, err := asTrimmedString(obj["name"])
			if err != nil {
				return fmt.Errorf("%s: entry %d: name: %w", key, i, err)
			}
			url, err := asTrimmedString(obj["url"])
			if err != nil {
				return fmt.Errorf("%s: entry %d: url: %w", key, i, err)
			}
			// optional: a hand edit that omits the flag means verified, and a payload that is
			// not a boolean is refused rather than read as true.
			unverified := false
			if flag, ok := obj["unverified"]; ok && flag != nil {
				b, ok := flag.(bool)
				if !ok {
					return fmt.Errorf("%s: entry %d: unverified: expected true or false, got %T", key, i, flag)
				}
				unverified = b
			}
			rows = append(rows, core.SavedInstance{Name: name, URL: url, Unverified: unverified})
		}
	default:
		return fmt.Errorf("%s: expected a list of instance objects, got %T", key, raw)
	}
	// Normalized on the way in, so the file and every later read carry the same rows.
	normalized, err := core.NormalizeInstances(rows)
	if err != nil {
		return fmt.Errorf("%s: %v", key, err)
	}
	cfg.Desktop.Instances = normalized
	return nil
}

// saveSettings applies values (dotted yaml path -> value), validates, and writes.
func saveSettings(path string, pctx *agent.Context, setFilesWorkspace func(string), setChannelWorkspace func(string), setTerminalWorkspace func(string), setAgentConfig func(string, int), values map[string]any) (*core.SettingsSchema, error) {
	cfg, err := LoadConfig(path)
	if err != nil {
		return nil, err
	}
	// the resolved values before the save: the merged writer diffs against them, so only
	// the keys this save changed land in the file (comments and unknown keys stay).
	prev, err := yaml.Marshal(&cfg)
	if err != nil {
		return nil, fmt.Errorf("encode config: %w", err)
	}
	prevWorkspace := cfg.Server.DefaultWorkspace
	if err := applySettingValues(&cfg, values); err != nil {
		return nil, err
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if err := writeConfigFileMerged(path, prev, &cfg); err != nil {
		return nil, err
	}
	hotApply(cfg, prevWorkspace, pctx, setFilesWorkspace, setChannelWorkspace, setTerminalWorkspace, setAgentConfig)
	// the refreshed payload carries the scopes too, or the pane would lose its agent. nil
	// runtime getter: the hot-apply above just pushed cfg.MaxTurns onto the serving
	// agents, so the file lane IS the runtime lane for this response.
	return &core.SettingsSchema{
		Groups: settingGroups(&cfg),
		Scopes: settingsScopes(settingsScopeHome(path), &cfg, nil),
	}, nil
}

// applySettingValues routes each submitted value into the Config by
// dotted yaml path. Unknown paths are rejected — the schema is the
// contract, typos must fail, not silently do nothing.
func applySettingValues(cfg *Config, values map[string]any) error {
	for key, raw := range values {
		var err error
		switch key {
		case "provider.model_name", "provider.vision_model", "provider.title_model":
			err = setStringField(cfg, key, raw)
		case "provider.instances":
			// The provider instances: the ONE list every provider lives in, any count down to zero.
			err = applyProviderInstances(cfg, key, raw)
		case "provider.serving":
			// The serving pick: a name reference into the stack. The instances apply clears it
			// when this save drops the row it names, so the two knobs agree whichever order
			// they arrive in (the values map is unordered).
			err = setStringField(cfg, key, raw)
		case "desktop.instances":
			// The connection switcher's list. The rows are validated by cfg.Validate on the
			// same stroke (one validator with a hand edit of config.yaml).
			err = applyDesktopInstances(cfg, key, raw)
		case "provider.api_key", "server.bind":
			// gated knobs: config.yaml is the only door - bind is the escalation lever for the
			// whole LAN surface, api_key is the provider credential.
			err = fmt.Errorf("%s: config.yaml is the only door for this knob - not settable over the API", key)
		case "description":
			// the default agent's own definition fields: its form is their door.
			err = setStringField(cfg, key, raw)
		case "mode":
			err = setString(&cfg.Mode, key, raw, trim)
		case "acting_mode":
			err = setString(&cfg.ActingMode, key, raw, trim)
		case "switches":
			err = applySwitches(cfg, key, raw)
		case "server.port":
			err = setInt(&cfg.Server.Port, key, raw, 1, math.MaxUint16)
		case "server.run_timeout":
			err = setInt(&cfg.Server.RunTimeout, key, raw, 1, math.MaxInt32)
		case "server.cron_heartbeat_timeout":
			err = setInt(&cfg.Server.CronHeartbeatTimeout, key, raw, 1, math.MaxInt32)
		case "server.default_workspace":
			// empty clears (the law's cwd fallback stands); anything else must be absolute and
			// an existing directory - the same shape a session workspace pin validates,
			// validated HERE so a typo never silently roots nothing.
			v, verr := asTrimmedString(raw)
			if verr != nil {
				err = fmt.Errorf("%s: %w", key, verr)
				break
			}
			if v == "" {
				cfg.Server.DefaultWorkspace = ""
				break
			}
			if !filepath.IsAbs(v) && !strings.HasPrefix(v, "/") && !strings.HasPrefix(v, `\`) {
				err = fmt.Errorf("%s: must be an absolute path, got %q", key, v)
				break
			}
			abs, aerr := filepath.EvalSymlinks(filepath.Clean(v))
			if aerr != nil {
				// One not-exist message on every OS: the windows stat answers "The system cannot.
				if os.IsNotExist(aerr) {
					err = fmt.Errorf("%s: no such file or directory: %s", key, v)
				} else {
					err = fmt.Errorf("%s: %w", key, aerr)
				}
				break
			}
			info, serr2 := os.Stat(abs)
			if serr2 != nil {
				err = fmt.Errorf("%s: %w", key, serr2)
				break
			}
			if !info.IsDir() {
				err = fmt.Errorf("%s: not a directory: %s", key, abs)
				break
			}
			cfg.Server.DefaultWorkspace = canonPath(abs)
		case "store.db_path", "theme", "shell",
			"skills.dir", "memory.file", "memory.user_file", "logging.file":
			err = setStringField(cfg, key, raw)
		case "sessions.retention_days":
			err = setInt(&cfg.Sessions.RetentionDays, key, raw, 0, math.MaxInt32) // 0 = never prune
		case "sessions.summarize_after_hours":
			err = setInt(&cfg.Sessions.SummarizeAfterHours, key, raw, 0, math.MaxInt32) // 0 = the default
		case "compaction.enabled", "memory.enabled", "memory.user_profile_enabled",
			"logging.enabled", "trust.approval.judge_fail_closed",
			"updates.auto_check", "updates.auto_update",
			"desktop.start_minimized", "desktop.minimize_to_tray", "desktop.close_to_tray":
			err = setBool(cfg, key, raw)
		case "compaction.threshold":
			err = setFloat(&cfg.Compaction.Threshold, key, raw, 0.05, 1)
		case "compaction.context_window":
			err = setInt(&cfg.Compaction.ContextWindow, key, raw, 0, math.MaxInt32) // 0 = auto
		case "compaction.keep_last":
			err = setInt(&cfg.Compaction.KeepLast, key, raw, 0, math.MaxInt32)
		case "compaction.keep_first":
			err = setInt(&cfg.Compaction.KeepFirst, key, raw, 0, math.MaxInt32)
		case "compaction.reserve_tokens":
			err = setInt(&cfg.Compaction.ReserveTokens, key, raw, 1, math.MaxInt32)
		case "compaction.max_tool_output":
			err = setInt(&cfg.Compaction.MaxToolOutput, key, raw, 1, math.MaxInt32)
		case "compaction.max_tool_result_tokens":
			err = setInt(&cfg.Compaction.MaxToolResultTokens, key, raw, 1, math.MaxInt32)
		case "http_timeout":
			err = setInt(&cfg.HTTPTimeout, key, raw, 1, math.MaxInt32)
		case "max_turns":
			err = setInt(&cfg.MaxTurns, key, raw, 0, math.MaxInt32)
		case "dispatch.max_workers":
			err = setInt(&cfg.Dispatch.MaxWorkers, key, raw, 1, math.MaxInt32)
		case "dispatch.max_turns":
			err = setInt(&cfg.Dispatch.MaxTurns, key, raw, 1, math.MaxInt32)
		case "memory.char_limit":
			err = setInt(&cfg.Memory.CharLimit, key, raw, 1, math.MaxInt32)
		case "memory.user_char_limit":
			err = setInt(&cfg.Memory.UserProfileCharLimit, key, raw, 1, math.MaxInt32)
		case "trust.approval.mode":
			var m string
			if err = setString(&m, key, raw, trim); err != nil {
				return err
			}
			if !approval.ValidMode(m) {
				return fmt.Errorf("%s: must be off, manual, or smart, got %q", key, m)
			}
			cfg.Trust.Approval.Mode = m
		case "trust.approval.policy_file":
			err = setStringField(cfg, key, raw)
		case "trust.approval.policy_char_limit":
			err = setInt(&cfg.Trust.Approval.PolicyCharLimit, key, raw, 1, math.MaxInt32)
		case "trust.verdict.timeout_s":
			err = setInt(&cfg.Trust.Verdict.TimeoutS, key, raw, 0, math.MaxInt32) // 0 = no timer
		case "trust.approval.monitor":
			var m string
			if err = setString(&m, key, raw, trim); err != nil {
				return err
			}
			if !approval.ValidMonitor(m) {
				return fmt.Errorf("%s: must be log-only or enforce, got %q", key, m)
			}
			cfg.Trust.Approval.Monitor = m
		case "trust.levels_file":
			// The level store's path: empty is the documented resolution, so the setter is
			// the plain string field.
			err = setStringField(cfg, key, raw)
		case "updates.channel":
			var c string
			if err = setString(&c, key, raw, trim); err != nil {
				return err
			}
			if c != "stable" && c != "nightly" {
				return fmt.Errorf("%s: must be stable or nightly, got %q", key, c)
			}
			cfg.Updates.Channel = c
		case "updates.managed":
			var m string
			if err = setString(&m, key, raw, trim); err != nil {
				return err
			}
			switch m {
			case ManagedAuto, ManagedOn, ManagedOff:
			default:
				return fmt.Errorf("%s: must be auto, on, or off, got %q", key, m)
			}
			cfg.Updates.Managed = m
		case "provider.compaction_model", "provider.summarizer_model",
			"provider.skills_model", "provider.approvals_model":
			// the per-subsystem model slots live in the provider group.
			err = setStringField(cfg, key, raw)
		default:
			err = fmt.Errorf("unknown setting: %s", key)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// applySwitches sets the main agent's feature switch block (feature -> on/off). A nil
// value clears the block (every feature back on). Feature names are validated by
// Config.Validate on the same save.
func applySwitches(cfg *Config, key string, raw any) error {
	if raw == nil {
		cfg.Switches = nil
		return nil
	}
	if mb, ok := raw.(map[string]bool); ok {
		out := make(map[string]bool, len(mb))
		for feature, on := range mb {
			out[strings.TrimSpace(feature)] = on
		}
		cfg.Switches = out
		return nil
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return fmt.Errorf("%s: want an object of feature: true|false", key)
	}
	out := make(map[string]bool, len(m))
	for feature, v := range m {
		on, ok := v.(bool)
		if !ok {
			return fmt.Errorf("%s: feature %q: want true or false", key, feature)
		}
		out[strings.TrimSpace(feature)] = on
	}
	cfg.Switches = out
	return nil
}

// setStringField applies a plain string knob, dispatching on the path.
// Small and total: every text path the schema advertises is handled
// here, so the schema and the setter can never drift apart silently.
func setStringField(cfg *Config, key string, raw any) error {
	v, err := asTrimmedString(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", key, err)
	}
	switch key {
	case "description":
		cfg.Description = v
	case "provider.model_name":
		cfg.Provider.ModelName = v
	case "provider.serving":
		cfg.Provider.Serving = v
	case "provider.vision_model":
		cfg.VisionModel = v
	case "provider.title_model":
		cfg.TitleModel = v
	case "provider.compaction_model":
		cfg.CompactionModel = v
	case "provider.summarizer_model":
		cfg.SummarizerModel = v
	case "provider.skills_model":
		cfg.SkillsModel = v
	case "provider.approvals_model":
		cfg.ApprovalsModel = v
	case "store.db_path":
		cfg.Store.DBPath = v
	case "shell":
		cfg.Shell = v
	case "skills.dir":
		cfg.Skills.Dir = v
	case "memory.file":
		cfg.Memory.File = v
	case "memory.user_file":
		cfg.Memory.UserProfileFile = v
	case "logging.file":
		cfg.Logging.File = v
	case "trust.approval.policy_file":
		cfg.Trust.Approval.PolicyFile = v
	case "trust.approval.policy_char_limit":
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return fmt.Errorf("invalid value for %s: %v", key, err)
		}
		if n <= 0 {
			return fmt.Errorf("%s must be > 0", key)
		}
		cfg.Trust.Approval.PolicyCharLimit = n
	case "trust.levels_file":
		cfg.Trust.LevelsFile = v
	default:
		return fmt.Errorf("unknown setting: %s", key)
	}
	return nil
}

// trim normalizes plain string inputs: surrounding whitespace is never significant.
func trim(s string) string { return strings.TrimSpace(s) }

// applyProviderInstances applies the instances knob. The PRIMARY is the row named
// "default": the list must carry it (a list without it would leave the agent with no
// provider to serve), and it can be retyped like any row but not renamed away. The host
// is the operator's free text - no scheme forced, no validation wall: whatever the row
// names is the endpoint omega calls, and a bad one fails at the request, loudly. The
// api_key is write-only: the mask or an empty cell keeps the entry's EXISTING secret, a
// plain value OVERWRITES it, and a row whose name is new either carries its own key or
// inherits the one instance this save drops (a rename). Unknown types, illegal names and
// duplicate ids fail through apply + cfg.Validate in saveSettings - the schema is the
// contract and a typo must be loud, never silently dropped.
func applyProviderInstances(cfg *Config, key string, raw any) error {
	list, ok := raw.([]any)
	if !ok {
		return fmt.Errorf("%s: expected a list of instance objects, got %T", key, raw)
	}
	// the submitted names, pre-computed in full: a name missing from this set is a row the
	// save drops, and a masked key on a new name may only inherit from one of those.
	sent := make(map[string]bool, len(list))
	for _, item := range list {
		if obj, ok := item.(map[string]any); ok {
			if n, e := asTrimmedString(obj["name"]); e == nil && n != "" {
				sent[n] = true
			}
		}
	}
	instances := make([]ProviderInstance, 0, len(list))
	seen := make(map[string]bool, len(list))
	for i, item := range list {
		obj, ok := item.(map[string]any)
		if !ok {
			return fmt.Errorf("%s: entry %d: expected an object, got %T", key, i, item)
		}
		name, err := asTrimmedString(obj["name"])
		if err != nil {
			return fmt.Errorf("%s: entry %d: name: %w", key, i, err)
		}
		if name == "" {
			return fmt.Errorf("%s: entry %d: name is required", key, i)
		}
		if seen[name] {
			return fmt.Errorf("%s: entry %d: duplicate name %q", key, i, name)
		}
		seen[name] = true
		if v, err := asTrimmedString(obj["model_name"]); err == nil && v != "" {
			return fmt.Errorf("%s: %s.model_name is no longer settable - providers are named endpoints only, pick the model in the model picker (instance:model)", key, name)
		}
		inst := ProviderInstance{Name: name}
		if inst.Type, err = asTrimmedString(obj["type"]); err != nil {
			return fmt.Errorf("%s: %s.type: %w", key, name, err)
		}
		inst.Type = strings.ToLower(inst.Type)
		// verbatim: the operator decides the shape of an endpoint, so no scheme is forced
		// and none is stripped here.
		if inst.Host, err = asTrimmedString(obj["host"]); err != nil {
			return fmt.Errorf("%s: %s.host: %w", key, name, err)
		}
		if inst.APIKey, err = asTrimmedString(obj["api_key"]); err != nil {
			return fmt.Errorf("%s: %s.api_key: %w", key, name, err)
		}
		existing, has := cfg.Provider.instance(name)
		switch {
		case inst.APIKey == "":
			// an empty cell KEEPS the stored secret: the pane never renders the key, so an
			// untouched row round-trips it as "" and must never wipe it.
			if has {
				inst.APIKey = existing.APIKey
			}
		case inst.APIKey == maskedSecret:
			if has {
				inst.APIKey = existing.APIKey
			} else {
				// a mask on a name the config does not carry: the row was RENAMED, so the key
				// rides over from the one instance this save drops - exactly one source, else
				// the secret has no legal origin and the operator types it.
				inherited, distinct := removedKey(cfg, sent)
				switch {
				case distinct == 0:
					return fmt.Errorf("%s: %s.api_key is masked and no dropped instance carries a secret to inherit - type the key", key, name)
				case distinct > 1:
					return fmt.Errorf("%s: %s.api_key is masked and %d dropped instances carry secrets - the source is ambiguous; type the key", key, name, distinct)
				default:
					inst.APIKey = inherited
				}
			}
		default:
			// a plain value OVERWRITES the stored secret.
		}
		instances = append(instances, inst)
	}
	// Every row is a free member, zero rows included: the list is the whole stack, kept in
	// the submitted order. A pick whose row this save removes (a rename, a delete) clears -
	// no serving provider, never a fallback to another row.
	cfg.Provider.Instances = instances
	if cfg.Provider.Serving != "" && !seen[cfg.Provider.Serving] {
		cfg.Provider.Serving = ""
	}
	return nil
}

// removedKey finds the secret a masked round-trip on a NEW name inherits: the single
// stored instance this save drops that carries a key.
func removedKey(cfg *Config, submitted map[string]bool) (string, int) {
	keys := map[string]bool{}
	for _, inst := range cfg.Provider.Instances {
		if submitted[inst.Name] || inst.APIKey == "" {
			continue
		}
		keys[inst.APIKey] = true
	}
	if len(keys) != 1 {
		return "", len(keys)
	}
	for k := range keys {
		return k, 1
	}
	return "", 0
}

// asTrimmedString coerces a submitted JSON value into a trimmed string.
func asTrimmedString(raw any) (string, error) {
	switch v := raw.(type) {
	case string:
		return strings.TrimSpace(v), nil
	case nil:
		return "", nil
	case float64:
		// JS number-to-string without a scientific-notation detour
		return strings.TrimSpace(fmt.Sprintf("%v", v)), nil
	default:
		return "", fmt.Errorf("expected a string, got %T", raw)
	}
}

// setString applies a string knob through a normalizer.
func setString(dst *string, key string, raw any, norm func(string) string) error {
	s, err := asTrimmedString(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", key, err)
	}
	*dst = norm(s)
	return nil
}

// asInt coerces a submitted JSON value into an int. JSON decodes every number as
// float64; integral values round-trip exactly, non-integral ones are rejected.
func asInt(raw any) (int, bool) {
	switch v := raw.(type) {
	case float64:
		if v != math.Trunc(v) {
			return 0, false
		}
		return int(v), true
	case int:
		return v, true
	case int64:
		return int(v), true
	case bool:
		return 0, false
	default:
		return 0, false
	}
}

// setInt applies an integer knob within [min, max].
func setInt(dst *int, key string, raw any, min, max int) error {
	v, ok := asInt(raw)
	if !ok {
		return fmt.Errorf("%s: expected a whole number, got %v", key, raw)
	}
	if v < min || v > max {
		return fmt.Errorf("%s: %d out of range [%d, %d]", key, v, min, max)
	}
	*dst = v
	return nil
}

// setFloat applies a float knob within [min, max].
func setFloat(dst *float64, key string, raw any, min, max float64) error {
	v, ok := raw.(float64)
	if !ok {
		return fmt.Errorf("%s: expected a number, got %v", key, raw)
	}
	if v < min || v > max {
		return fmt.Errorf("%s: %v out of range [%v, %v]", key, v, min, max)
	}
	*dst = v
	return nil
}

// setBool applies a toggle knob.
func setBool(cfg *Config, key string, raw any) error {
	b, ok := raw.(bool)
	if !ok {
		return fmt.Errorf("%s: expected true or false, got %v", key, raw)
	}
	switch key {
	case "compaction.enabled":
		cfg.Compaction.Enabled = b
	case "memory.enabled":
		cfg.Memory.Enabled = b
	case "memory.user_profile_enabled":
		cfg.Memory.UserProfileEnabled = b
	case "logging.enabled":
		cfg.Logging.Enabled = b
	case "trust.approval.judge_fail_closed":
		cfg.Trust.Approval.JudgeFailClosed = b
	case "updates.auto_check":
		cfg.Updates.AutoCheck = b
	case "updates.auto_update":
		cfg.Updates.AutoUpdate = b
	case "desktop.start_minimized":
		cfg.Desktop.StartMinimized = b
	case "desktop.minimize_to_tray":
		cfg.Desktop.MinimizeToTray = b
	case "desktop.close_to_tray":
		cfg.Desktop.CloseToTray = b
	default:
		return fmt.Errorf("unknown setting: %s", key)
	}
	return nil
}

// writeConfigFile persists the config as YAML, atomically (temp file + rename).
func writeConfigFile(path string, cfg *Config) error {
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	return writeConfigBytes(path, data)
}

// writeConfigBytes is the atomic lane both writers share: the existing file's mode
// survives, a temp file lands beside it and is renamed over it.
func writeConfigBytes(path string, data []byte) error {
	mode := os.FileMode(0600)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode()
	}
	tmp := path + ".omega-settings.tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp) // best-effort cleanup
		return fmt.Errorf("replace config: %w", err)
	}
	return nil
}

// writeConfigFileMerged persists cfg after a settings save: only the values that
// changed against prev (the resolved config before the save) are written into the
// document on disk, so comments, key order and keys Config does not name - a module's
// own section, a hand-written line - stay byte-intact. A file that does not exist yet
// is written whole.
func writeConfigFileMerged(path string, prev []byte, cfg *Config) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return writeConfigFile(path, cfg)
		}
		return fmt.Errorf("read config: %w", err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return writeConfigFile(path, cfg)
	}
	var fileDoc, oldDoc, newDoc yaml.Node
	if err := yaml.Unmarshal(data, &fileDoc); err != nil {
		return fmt.Errorf("parse config: %w", err)
	}
	if err := yaml.Unmarshal(prev, &oldDoc); err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	next, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	if err := yaml.Unmarshal(next, &newDoc); err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	if len(fileDoc.Content) == 0 || len(oldDoc.Content) == 0 || len(newDoc.Content) == 0 {
		return writeConfigFile(path, cfg)
	}
	if !mergeYAMLMapping(fileDoc.Content[0], oldDoc.Content[0], newDoc.Content[0]) {
		return nil // nothing changed: the file stays exactly as it was
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(yamlIndent(data))
	if err := enc.Encode(&fileDoc); err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	if err := enc.Close(); err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	return writeConfigBytes(path, buf.Bytes())
}

// yamlIndent reads the document's own indentation step from its first indented line,
// so the merged write keeps the file's two-space or four-space shape.
func yamlIndent(data []byte) int {
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimLeft(line, " ")
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if n := len(line) - len(trimmed); n > 0 && n <= 9 {
			return n
		}
	}
	return 4
}

// mergeYAMLMapping writes the changed leaves of old -> new into the file's mapping
// node and reports whether anything changed. A key the save did not change keeps the
// file's node (comments included); a key that changed takes the new value with the file
// node's own comments kept; a key the save cleared (absent in new) leaves the file; a
// key the save added (absent in old, present in new) is appended. A key the file carries
// that neither old nor new names is never visited.
func mergeYAMLMapping(file, old, new *yaml.Node) bool {
	if file == nil || old == nil || new == nil ||
		file.Kind != yaml.MappingNode || old.Kind != yaml.MappingNode || new.Kind != yaml.MappingNode {
		return false
	}
	changed := false
	for i := 0; i+1 < len(old.Content); i += 2 {
		key := old.Content[i].Value
		if _, ok := mappingValue(new, key); ok {
			continue
		}
		if j := mappingIndex(file, key); j >= 0 {
			file.Content = append(file.Content[:j], file.Content[j+2:]...)
			changed = true
		}
	}
	for i := 0; i+1 < len(new.Content); i += 2 {
		keyNode, newVal := new.Content[i], new.Content[i+1]
		oldVal, hadOld := mappingValue(old, keyNode.Value)
		j := mappingIndex(file, keyNode.Value)
		if j < 0 {
			if hadOld && yamlNodesEqual(oldVal, newVal) {
				continue // unchanged and absent from the file: nothing to add
			}
			file.Content = append(file.Content, keyNode, newVal)
			changed = true
			continue
		}
		if !hadOld || yamlNodesEqual(oldVal, newVal) {
			continue
		}
		fileVal := file.Content[j+1]
		if fileVal.Kind == yaml.MappingNode && oldVal.Kind == yaml.MappingNode && newVal.Kind == yaml.MappingNode {
			if mergeYAMLMapping(fileVal, oldVal, newVal) {
				changed = true
			}
			continue
		}
		replaceYAMLValue(fileVal, newVal)
		changed = true
	}
	return changed
}

func mappingIndex(m *yaml.Node, key string) int {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i
		}
	}
	return -1
}

func mappingValue(m *yaml.Node, key string) (*yaml.Node, bool) {
	if i := mappingIndex(m, key); i >= 0 {
		return m.Content[i+1], true
	}
	return nil, false
}

func yamlNodesEqual(a, b *yaml.Node) bool {
	if a == nil || b == nil {
		return a == b
	}
	ab, errA := yaml.Marshal(a)
	bb, errB := yaml.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(ab, bb)
}

// replaceYAMLValue takes the new value while keeping the file node's own comments.
func replaceYAMLValue(dst, src *yaml.Node) {
	head, line, foot := dst.HeadComment, dst.LineComment, dst.FootComment
	*dst = *src
	dst.HeadComment, dst.LineComment, dst.FootComment = head, line, foot
}

// hotApply runs the knobs the running process can use without a restart.
func hotApply(cfg Config, prevWorkspace string, pctx *agent.Context, setFilesWorkspace func(string), setChannelWorkspace func(string), setTerminalWorkspace func(string), setAgentConfig func(string, int)) {
	llm.SetHTTPTimeout(cfg.HTTPTimeout)
	// The shell pick reaches the next spawn on both faces (no restart: a running pty
	// keeps its shell, the next pane and the next shell.run read the pick). A hand edit
	// that names a vanished shell keeps the previous one and says so - a save was
	// validated, so this arm is the config-watch lane.
	if err := terminal.SetShell(cfg.Shell); err != nil {
		fmt.Fprintf(os.Stderr, "omega: shell: %v - keeping the previous shell\n", err)
	}
	if pctx == nil {
		return
	}
	// default_workspace rides the files capsule's knob hook.
	// The hook is a bare func threaded from the mount (the agents capsule's setAgents
	// shape): nil means no files capsule is mounted and the knob stays where it was.
	if cfg.Server.DefaultWorkspace != prevWorkspace {
		if setFilesWorkspace != nil {
			setFilesWorkspace(cfg.Server.DefaultWorkspace)
		}
		// The same knob re-roots the tools' fallback workdir on the HTTP channel.
		if setChannelWorkspace != nil {
			setChannelWorkspace(cfg.Server.DefaultWorkspace)
		}
		if setTerminalWorkspace != nil {
			setTerminalWorkspace(cfg.Server.DefaultWorkspace)
		}
	}
	svc := pctx.Services().Resolve("compactor")
	if c, ok := svc.(*compactor.Compactor); ok {
		c.SetConfig(compactionSection(cfg))
	}
	// Approvals goes live: the smart approval gate re-reads its config per decision,.
	// Not mounted (mode off at boot) = a nil resolve, no-op: re-mounting stays out of
	// scope.
	if a, ok := pctx.Services().Resolve("approvals").(*approval.Gate); ok {
		a.SetConfig(approvalSection(cfg))
	}
	if pp, ok := pctx.Services().Resolve("provider").(providerConfigSetter); ok {
		pp.SetConfig(providerSection(cfg))
	}
	// vision_model goes live on the SAME stroke.
	if c, ok := pctx.Captioner.(visionModelSetter); ok {
		c.SetModel(cfg.VisionModel)
	}
	// title_model rides the channel's own setter. The push is unconditional - a CLEARED
	// knob must reach the wire too, and the setter is idempotent.
	for _, ch := range pctx.Channels {
		if tm, ok := ch.(titleModelSetter); ok {
			tm.SetTitleModel(cfg.TitleModel)
		}
	}
	// The store's hygiene pass goes live. Unmounted store (the host's own supply) = a nil
	// resolve, no-op.
	if s, ok := pctx.Services().Resolve("store").(*store.Store); ok {
		s.SetHygieneConfig(sessionsSection(cfg))
	}
	// The skills curator does the same for its consult slot. Consumer law (the noun test):
	// the host declares its own local face, the capsule's type name never leaves harness/.
	if sp, ok := pctx.Services().Resolve("skills").(curatorSlotSetter); ok {
		sp.SetCuratorModel(skillsSection(cfg).CuratorModel)
	}
	// The runtime knobs land on the AGENTS. Nil hook = the surface is not mounted (host
	// fallback supply, tests).
	if setAgentConfig != nil {
		setAgentConfig("", cfg.MaxTurns)
	}
	pushRunTimeout(pctx, cfg)
	pushHeartbeatTimeout(pctx, cfg)
	pushVerdictTimer(pctx, cfg)
}

// verdictTimerSetter is the host's consumer-owned face for the verdict capsule's
// auto-verdict timer: hotApply declares its need here, the hub satisfies it with
// SetDeadline - the owner name never leaves harness/.
type verdictTimerSetter interface {
	SetDeadline(time.Duration)
}

// pushVerdictTimer hands the verdict hub the configured timer. Zero is a real setting
// (no timer, the card waits for a human), so the push is unconditional; an unmounted
// verdict capsule is a no-op.
func pushVerdictTimer(pctx *agent.Context, cfg Config) {
	if pctx == nil {
		return
	}
	if v, ok := pctx.Services().Resolve("verdicts").(verdictTimerSetter); ok {
		v.SetDeadline(time.Duration(cfg.Trust.Verdict.TimeoutS) * time.Second)
	}
}

// runTimeoutSetter is the host's consumer-owned face for the cron capsule's fire cap:
// hotApply declares its need here, the capsule satisfies it with SetRunTimeout - the
// owner name never leaves harness/ (the curatorSlotSetter discipline).
type runTimeoutSetter interface {
	SetRunTimeout(time.Duration)
}

// pushRunTimeout hands the cron runner the server.run_timeout this host resolved. A nil
// context or an unmounted cron capsule is a no-op: the fire keeps its own
// home-candidate read, then the 30-minute default.
func pushRunTimeout(pctx *agent.Context, cfg Config) {
	if pctx == nil {
		return
	}
	if rt, ok := pctx.Services().Resolve("cron").(runTimeoutSetter); ok {
		rt.SetRunTimeout(time.Duration(cfg.Server.RunTimeout) * time.Second)
	}
}

// heartbeatTimeoutSetter is the host's consumer-owned face for the cron capsule's quiet
// window: the row's dot turns orange past it. Same discipline as runTimeoutSetter - the
// owner name never leaves harness/.
type heartbeatTimeoutSetter interface {
	SetHeartbeatTimeout(time.Duration)
}

// pushHeartbeatTimeout hands the cron runner the server.cron_heartbeat_timeout this host
// resolved. A nil context or an unmounted cron capsule is a no-op: the runner keeps its
// own default.
func pushHeartbeatTimeout(pctx *agent.Context, cfg Config) {
	if pctx == nil {
		return
	}
	if hb, ok := pctx.Services().Resolve("cron").(heartbeatTimeoutSetter); ok {
		hb.SetHeartbeatTimeout(time.Duration(cfg.Server.CronHeartbeatTimeout) * time.Second)
	}
}

// curatorSlotSetter is the host's consumer-owned face for the skills capsule's live
// consult slot: hotApply declares its need here, the capsule satisfies it with
// SetCuratorModel - the owner name never leaves harness/ (the noun test holds the
// namespace).
type curatorSlotSetter interface {
	SetCuratorModel(model string)
}

// providerConfigSetter is the host's consumer-owned face for the provider.
type providerConfigSetter interface {
	SetConfig(provider.Config)
}

// visionModelSetter is the captioner's live lane.
type visionModelSetter interface {
	SetModel(model string)
}

// titleModelSetter is the HTTP channel's live title lane.
type titleModelSetter interface {
	SetTitleModel(configured string)
}

// omegaSettings implements core.Settings for the serve host.
type omegaSettings struct {
	path                 string
	pctx                 *agent.Context
	setFilesWorkspace    func(string)      // the files capsule's hot knob, nil when it is not mounted
	setChannelWorkspace  func(string)      // the HTTP channel's default-workspace hot knob, nil when unset
	setTerminalWorkspace func(string)      // the terminal capsule's default-workspace hot knob, nil when unset
	setAgentConfig       func(string, int) // the serving agents' runtime-knob hot hook
	maxTurns             func() int        // the serving agents' LIVE turn cap, the agent scopes' inherited max_turns
}

func (s *omegaSettings) Schema() (*core.SettingsSchema, error) {
	schema, err := settingsPayload(s.path, s.maxTurns)
	if err != nil {
		return nil, err
	}
	if s.pctx == nil {
		return schema, nil
	}
	c, ok := s.pctx.Services().Resolve("compactor").(*compactor.Compactor)
	if !ok {
		return schema, nil
	}
	if w := c.AutoWindow(); w > 0 {
		for _, g := range schema.Groups {
			for ki, k := range g.Knobs {
				if k.Key == "compaction.context_window" {
					g.Knobs[ki].Help = fmt.Sprintf("%s; auto resolves to %d", k.Help, w)
				}
			}
		}
	}
	return schema, nil
}

func (s *omegaSettings) Save(values map[string]any) (*core.SettingsSchema, error) {
	return saveSettings(s.path, s.pctx, s.setFilesWorkspace, s.setChannelWorkspace, s.setTerminalWorkspace, s.setAgentConfig, values)
}

// Instances reads this home's saved connections. The config file is the only home, so a
// hand edit lands on the next read rather than on a restart. The desktop host is the one
// caller that answers a PAGE from here: it is the app's own list, whatever server that
// page was served by.
func (s *omegaSettings) Instances() ([]core.SavedInstance, error) {
	cfg, err := LoadConfig(s.path)
	if err != nil {
		return nil, err
	}
	// Normalized on the read too: a hand-edited row answers the wire in the same shape a
	// PUT would have produced.
	return core.NormalizeInstances(cfg.Desktop.Instances)
}

// SaveInstances writes the list through saveSettings: the same atomic writer, the same
// validation pass and the same hot-apply as every other knob.
func (s *omegaSettings) SaveInstances(list []core.SavedInstance) error {
	_, err := s.Save(map[string]any{"desktop.instances": list})
	return err
}

// WindowOptions reads the app's own window options. The desktop host answers the pane's
// window rows from here, so an embedded window shows its own config.yaml whatever server
// served the page; a hand edit lands on the next read.
func (s *omegaSettings) WindowOptions() (DesktopConfig, error) {
	cfg, err := LoadConfig(s.path)
	if err != nil {
		return DesktopConfig{}, err
	}
	return cfg.Desktop, nil
}

// SaveWindowOption writes one window option THROUGH saveSettings: the same atomic writer,
// the same validation pass, the same materialized file as every other knob. The keys are
// the pane rows' own names, so the door and the schema cannot drift.
func (s *omegaSettings) SaveWindowOption(key string, on bool) error {
	switch key {
	case desktopOptionStartMinimized, desktopOptionMinimizeToTray, desktopOptionCloseToTray:
	default:
		return fmt.Errorf("%s is not a desktop window option", key)
	}
	_, err := s.Save(map[string]any{"desktop." + key: on})
	return err
}

// Raw returns the config FILE as YAML text for the pane's export and edit-as-YAML. The
// bytes are the operator's own document - comments, key order and style included - with
// each api_key VALUE replaced by the pane's mask: the config file is a credential's
// only home, so the unauthenticated wire never carries one. A file that will not parse
// answers the parse error instead of its text (an unmaskable document is a leak, not a
// read).
func (s *omegaSettings) Raw() (string, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return "", err
	}
	return maskConfigSecrets(string(data))
}

// SaveRaw validates a whole YAML document and persists it through the same path a knob
// save rides: the same LoadConfig layer (built-in defaults + the document + OMEGA_*
// overrides), the same Validate, the same atomic writer, the same hot-apply. A
// submitted mask at a secret path KEEPS the value already on disk (the
// provider.instances round-trip law), so opening the editor from an export and saving
// it back can never destroy a credential.
func (s *omegaSettings) SaveRaw(text string) (*core.SettingsSchema, error) {
	prev, err := LoadConfig(s.path)
	if err != nil {
		return nil, err
	}
	cfg, err := configFromYAML(text)
	if err != nil {
		return nil, err
	}
	doc, err := documentConfig(text)
	if err != nil {
		return nil, err
	}
	// the credential config.yaml will hold. An unreadable on-disk document is a REFUSAL,
	// never a skip: with nothing to keep, a submitted mask would be persisted as the
	// literal credential.
	if err := settleSecretsFromDisk(s.path, &cfg, &doc); err != nil {
		return nil, err
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if err := writeConfigFile(s.path, &cfg); err != nil {
		return nil, err
	}
	hotApply(cfg, prev.Server.DefaultWorkspace, s.pctx, s.setFilesWorkspace, s.setChannelWorkspace, s.setTerminalWorkspace, s.setAgentConfig)
	return &core.SettingsSchema{
		Groups: settingGroups(&cfg),
		Scopes: settingsScopes(settingsScopeHome(s.path), &cfg, nil),
	}, nil
}

// Reset restores every knob that HAS a default to it through saveSettings - the pane's
// own PUT path, so the write validates, persists and hot-applies exactly like a hand
// save.
func (s *omegaSettings) Reset() (*core.SettingsSchema, error) {
	values, err := resetValues()
	if err != nil {
		return nil, err
	}
	return saveSettings(s.path, s.pctx, s.setFilesWorkspace, s.setChannelWorkspace, s.setTerminalWorkspace, s.setAgentConfig, values)
}

// resetGated are the knob paths a reset never writes: config.yaml is
// their only door (provider.api_key, server.bind), and the instances
// list carries rows and secrets a reset would delete outright. A reset
// must never delete a value the same API cannot put back.
var resetGated = map[string]bool{"provider.api_key": true,
	"server.bind":        true,
	"provider.instances": true,
}

// resetValues is the write map the reset-to-default action ships.
func resetValues() (map[string]any, error) {
	def := defaultConfig()
	values := map[string]any{}
	for _, g := range settingGroups(&def) {
		for _, k := range g.Knobs {
			if k.Default == nil || resetGated[k.Key] {
				continue
			}
			values[k.Key] = k.Default
		}
	}
	if len(values) == 0 {
		return nil, fmt.Errorf("reset: the schema carries no default")
	}
	raw, err := json.Marshal(values)
	if err != nil {
		return nil, fmt.Errorf("encode defaults: %w", err)
	}
	var wire map[string]any
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, fmt.Errorf("decode defaults: %w", err)
	}
	return wire, nil
}

// fileConfig loads the config FILE alone.
func fileConfig(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	return documentConfig(string(data))
}

// documentConfig parses ONE YAML document over the built-in defaults, with no.
func documentConfig(text string) (Config, error) {
	cfg := DefaultConfig()
	if err := yaml.Unmarshal([]byte(text), &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	return cfg, nil
}

// configFromYAML parses a submitted document exactly the way LoadConfig parses.
// Validate is the caller's, so the layer order stays in one place.
func configFromYAML(text string) (Config, error) {
	cfg, err := documentConfig(text)
	if err != nil {
		return Config{}, err
	}
	applyEnv(&cfg)
	return cfg, nil
}

// settleSecretsFromDisk pins the credential layer a raw save writes against the
// document on disk. An unreadable document is an ERROR and never a skip: with nothing
// to keep, a submitted mask ("****") would be written out as the literal credential.
func settleSecretsFromDisk(path string, cfg *Config, doc *Config) error {
	onDisk, err := fileConfig(path)
	if err != nil {
		return fmt.Errorf("save config: cannot read the document on disk to resolve a masked secret: %w", err)
	}
	settleSecrets(cfg, doc, &onDisk)
	return nil
}

// settleSecrets pins the credential layer a raw save writes: the document's own value
// wins (a literal key typed in the editor), the mask keeps what the file already holds,
// and an OMEGA_*-supplied secret never lands in config.yaml - the variable is its
// source, and a copy in the file would outlive it.
func settleSecrets(cfg *Config, doc *Config, onDisk *Config) {
	instances := make([]ProviderInstance, 0, len(cfg.Provider.Instances))
	for _, inst := range cfg.Provider.Instances {
		docKey, diskKey := "", ""
		if d, ok := doc.Provider.instance(inst.Name); ok {
			docKey = d.APIKey
		}
		if d, ok := onDisk.Provider.instance(inst.Name); ok {
			diskKey = d.APIKey
		}
		inst.APIKey = secretLayerValue(docKey, diskKey)
		instances = append(instances, inst)
	}
	cfg.Provider.Instances = instances
}

// secretLayerValue is the one rule.
func secretLayerValue(docValue, diskValue string) string {
	if docValue == maskedSecret {
		return diskValue
	}
	return docValue
}

// maskConfigSecrets renders a config document with every api_key value masked, every
// other byte (comments, order, flow/block style) kept. The walk is BY NAME, not by
// path: an api_key is a credential wherever it sits, so a provider-shaped section added
// later cannot introduce an unmasked one.
func maskConfigSecrets(text string) (string, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return "", fmt.Errorf("parse config: %w", err)
	}
	if len(doc.Content) == 0 {
		return text, nil // no document, no secret
	}
	maskSecretNodes(doc.Content[0])
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2) // the config file's own nesting: 2 spaces per level
	if err := enc.Encode(doc.Content[0]); err != nil {
		return "", fmt.Errorf("encode config: %w", err)
	}
	if err := enc.Close(); err != nil {
		return "", fmt.Errorf("encode config: %w", err)
	}
	return buf.String(), nil
}

// maskSecretNodes masks every populated api_key scalar under n.
func maskSecretNodes(n *yaml.Node) {
	switch n.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			if k.Value == "api_key" && v.Kind == yaml.ScalarNode && v.Value != "" {
				v.Value = maskedSecret
				v.Tag = "!!str"
				v.Style = 0
				continue
			}
			maskSecretNodes(v)
		}
	case yaml.DocumentNode, yaml.SequenceNode:
		for _, c := range n.Content {
			maskSecretNodes(c)
		}
	}
}

// Compile-time assertion that omegaSettings implements core.Settings.
var _ core.Settings = (*omegaSettings)(nil)

// omega settings: the terminal face of the settings pane. Reads call settingsSchema
// (the same function the pane's GET rides) and writes call saveSettings (the same
// function the pane's PUT rides) - one schema, one setter, one validator, one writer,
// so a CLI save and a pane save land byte-identically in config.yaml and every refusal
// (unknown knob, out-of-range value, a config.yaml-only door) is the seam's own
// sentence.

// settingsUsage is the command's own help, read from the built-in command table; it is
// printed on a bad verb too.
var settingsUsage = builtinHelp("settings")

// cmdSettings dispatches the settings verbs.
func cmdSettings(configPath string, rest []string) error {
	args := settingsArgs(rest)
	if len(args) == 0 {
		return settingsList(configPath)
	}
	switch args[0] {
	case "get":
		if len(args) > 2 {
			return fmt.Errorf("usage: omega settings get [<key>]")
		}
		if len(args) == 2 {
			return settingsGet(configPath, args[1], os.Stdout)
		}
		return settingsList(configPath)
	case "set":
		if len(args) != 3 {
			return fmt.Errorf("usage: omega settings set <key> <value>")
		}
		return settingsSet(configPath, args[1], args[2], os.Stdout)
	case "--help", "-h", "help":
		fmt.Print(settingsUsage)
		return nil
	default:
		fmt.Fprint(os.Stderr, settingsUsage)
		return fmt.Errorf("unknown settings subcommand %q", args[0])
	}
}

// settingsArgs drops the --config pair (the file selector, already parsed by the
// caller) from the verb argv.
func settingsArgs(rest []string) []string {
	out := make([]string, 0, len(rest))
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		switch {
		case a == "--config":
			i++ // skip the value
		case strings.HasPrefix(a, "--config="):
		default:
			out = append(out, a)
		}
	}
	return out
}

// settingsConfigPath resolves the file both verbs read and write. The bare home without
// a config is the setup gate's refusal - a write against no file would have to invent
// one, and the seam never creates config from nothing.
func settingsConfigPath(flagPath string) (string, error) {
	path := resolveConfigPath(flagPath)
	if path == "" {
		return "", fmt.Errorf("no config found in %s - run `omega setup` first", omegaHome())
	}
	return path, nil
}

// settingsList prints every knob group. Strings are quoted so an empty value is
// visible; secrets ride masked exactly as the pane's GET masks them.
func settingsList(configPath string) error {
	path, err := settingsConfigPath(configPath)
	if err != nil {
		return err
	}
	schema, err := settingsSchema(path)
	if err != nil {
		return err
	}
	if jsonAnswer {
		return emitJSON("settings list", settingsKnobsResult{Groups: schema.Groups}, nil)
	}
	for i, g := range schema.Groups {
		if i > 0 {
			fmt.Fprintln(os.Stdout)
		}
		fmt.Fprintln(os.Stdout, g.Key)
		for _, k := range g.Knobs {
			fmt.Fprintf(os.Stdout, "  %s = %s\n", k.Key, settingsValueText(k))
		}
	}
	return nil
}

// settingsKnobsResult is the `--json` answer of a settings read: the knob groups, the
// very payload the settings pane renders.
type settingsKnobsResult struct {
	Groups []core.SettingsGroup `json:"groups"`
}

// settingsKnobResult is the `--json` answer of one knob read or written.
type settingsKnobResult struct {
	Key   string `json:"key"`
	Value any    `json:"value"`
}

// settingsGet prints one knob's value, unquoted so a script reads it straight.
func settingsGet(configPath, key string, w io.Writer) error {
	if strings.HasPrefix(key, "-") {
		return fmt.Errorf("usage: omega settings get [<key>]")
	}
	path, err := settingsConfigPath(configPath)
	if err != nil {
		return err
	}
	schema, err := settingsSchema(path)
	if err != nil {
		return err
	}
	knob, ok := schema.Knob(key)
	if !ok {
		return fmt.Errorf("unknown setting: %s", key)
	}
	if jsonAnswer {
		return emitJSON("settings get", settingsKnobResult{Key: key, Value: knob.Value}, nil)
	}
	fmt.Fprintln(w, settingsRawText(*knob))
	return nil
}

// settingsSet writes one knob through the seam the pane's PUT rides.
func settingsSet(configPath, key, raw string, w io.Writer) error {
	if strings.HasPrefix(key, "-") {
		return fmt.Errorf("usage: omega settings set <key> <value>")
	}
	path, err := settingsConfigPath(configPath)
	if err != nil {
		return err
	}
	schema, err := settingsSchema(path)
	if err != nil {
		return err
	}
	knob, ok := schema.Knob(key)
	if !ok {
		return fmt.Errorf("unknown setting: %s", key)
	}
	value, err := coerceSettingValue(*knob, raw)
	if err != nil {
		return err
	}
	refreshed, err := saveSettings(path, nil, nil, nil, nil, nil, map[string]any{key: value})
	if err != nil {
		return err
	}
	applied, ok := refreshed.Knob(key)
	if !ok {
		return fmt.Errorf("%s: saved, but the refreshed schema does not carry the knob", key)
	}
	if jsonAnswer {
		return emitJSON("settings set", settingsKnobResult{Key: key, Value: applied.Value}, nil)
	}
	fmt.Fprintf(w, "%s = %s\n", key, settingsValueText(*applied))
	return nil
}

// coerceSettingValue turns the operator's text into the JSON-shaped value the webui sends.
// This is an input adapter, never a second validator: ranges, enum membership,
// absolute-path checks, the config.yaml-only doors and every cross-field rule stay
// behind saveSettings (applySettingValues + cfg.Validate), so the CLI can never accept
// what the pane refuses or refuse what the pane accepts. The one guard added here is
// finiteness: JSON cannot carry NaN/Inf, so the pane can never submit them while the
// CLI text can - and the seam's range test would let NaN through.
func coerceSettingValue(k core.SettingsKnob, raw string) (any, error) {
	switch k.Type {
	case "toggle":
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "true", "1", "yes", "on":
			return true, nil
		case "false", "0", "no", "off":
			return false, nil
		}
		return nil, fmt.Errorf("%s: expected true or false, got %q", k.Key, raw)
	case "number":
		v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, fmt.Errorf("%s: expected a finite number, got %q", k.Key, raw)
		}
		return v, nil
	case "providers":
		var list []any
		if err := json.Unmarshal([]byte(raw), &list); err != nil {
			return nil, fmt.Errorf("%s: expected a JSON array of instances, got %q", k.Key, raw)
		}
		return list, nil
	case "instances":
		// Only the SHAPE is decoded here: names, addresses, duplicates and the row cap
		// stay applyDesktopInstances/NormalizeInstances' call, so the CLI can never
		// refuse a row the pane would keep.
		var list []any
		if err := json.Unmarshal([]byte(raw), &list); err != nil || list == nil {
			return nil, fmt.Errorf("%s: expected a JSON array of instance objects, got %q", k.Key, raw)
		}
		for _, item := range list {
			if _, ok := item.(map[string]any); !ok {
				return nil, fmt.Errorf("%s: expected a JSON array of instance objects, got %q", k.Key, raw)
			}
		}
		return list, nil
	default:
		return raw, nil
	}
}

func settingsValueText(k core.SettingsKnob) string {
	switch v := k.Value.(type) {
	case string:
		return strconv.Quote(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	case int:
		return strconv.Itoa(v)
	case nil:
		return `""`
	}
	if b, err := json.Marshal(k.Value); err == nil {
		return string(b)
	}
	return fmt.Sprintf("%v", k.Value)
}

// settingsRawText renders a single knob's value for script consumption.
func settingsRawText(k core.SettingsKnob) string {
	if s, ok := k.Value.(string); ok {
		return s
	}
	return settingsValueText(k)
}
