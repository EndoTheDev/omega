package main

// ps.go: omega ps and omega stop - the list of everything omega runs and the one command
// that stops any of it. The list is the live state of the capsules that own running work:
// the terminal shell registry (background commands), the delegate capsule (helper
// agents) and the cron capsule (scheduled jobs in flight). A module switched off in
// settings is not mounted, so its items do not appear and a stop naming one refuses.

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/harness/cron"
	"github.com/EndoTheDev/omega/harness/delegate"
	"github.com/EndoTheDev/omega/harness/terminal"
)

const (
	psKindShell  = "shell"
	psKindHelper = "helper"
	psKindCron   = "cron"
)

// psNoLog is the plain table's word for an item with no log file: the row says so and
// never invents a path.
const psNoLog = "(no log)"

// psRow is one running item: the plain table row and the --json row are the same record.
type psRow struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Age  string `json:"age"`
	Log  string `json:"log"`
}

// psShellFace is the terminal capsule face ps and stop read.
type psShellFace interface {
	List() []terminal.Entry
	Kill(id string) (string, error)
}

// psHelperFace is the delegate capsule face ps and stop read.
type psHelperFace interface {
	Running() []delegate.RunningTask
	Stop(id string) error
}

// psCronFace is the cron capsule face ps and stop read: Live lists the fires in flight
// (not the schedule) and StopFire ends one.
type psCronFace interface {
	Live() []cron.LiveFire
	StopFire(key string) error
}

// psSources are the live-item faces of the capsules that own running work. A capsule
// that is switched off or absent leaves its face nil: its items do not appear.
type psSources struct {
	shells  psShellFace
	helpers psHelperFace
	jobs    psCronFace
}

// mountPSSources mounts the capsule set for cfg and answers the live-item faces, with
// the dismount handle the caller defers. The disabled modules stay unmounted, so a
// switched-off capsule has no face here.
func mountPSSources(cfg Config) (psSources, func(), error) {
	plugins, err := buildPlugins(cfg)
	if err != nil {
		return psSources{}, func() {}, fmt.Errorf("build plugins: %w", err)
	}
	pctx := &agent.Context{
		CWD:              cwd(),
		Configs:          agent.RouteConfigs(plugins, cfg),
		DisabledTools:    cfg.Disabled.Tools,
		AgentMode:        cfg.Mode,
		ToolDescriptions: cfg.ToolDescriptions,
	}
	reg, err := agent.MountAllAPI(plugins, pctx, nil, cfg.Disabled.Modules)
	if err != nil {
		return psSources{}, func() {}, fmt.Errorf("mount extensions: %w", err)
	}
	var src psSources
	for _, p := range plugins {
		if pl, ok := p.(*terminal.Plugin); ok {
			if r := pl.Registry(); r != nil {
				src.shells = r
			}
		}
		if pl, ok := p.(*delegate.Plugin); ok {
			if d := pl.Delegate(); d != nil {
				src.helpers = d
			}
		}
		if pl, ok := p.(*cron.Plugin); ok {
			if r := pl.Runner(); r != nil {
				src.jobs = r
			}
		}
	}
	cleanup := func() { _ = agent.DismountAll(reg, pctx) }
	return src, cleanup, nil
}

// psKindRank orders the table by kind: shell commands, then helper agents, then
// scheduled jobs.
func psKindRank(kind string) int {
	switch kind {
	case psKindShell:
		return 0
	case psKindHelper:
		return 1
	case psKindCron:
		return 2
	}
	return 3
}

// psAge renders how long an item has been running.
func psAge(started, now time.Time) string {
	if started.IsZero() || started.Unix() <= 0 {
		return "-"
	}
	d := now.Sub(started)
	if d < 0 {
		d = 0
	}
	return d.Round(time.Second).String()
}

// psRows gathers every live item from the sources, one row per item: id, kind, age and
// the log file (empty when the item has none).
func psRows(src psSources, now time.Time) []psRow {
	rows := []psRow{}
	if src.shells != nil {
		for _, e := range src.shells.List() {
			if e.Exited {
				continue
			}
			rows = append(rows, psRow{
				ID:   e.ID,
				Kind: psKindShell,
				Age:  psAge(time.Unix(e.StartedAt, 0), now),
				Log:  e.LogPath,
			})
		}
	}
	if src.helpers != nil {
		for _, t := range src.helpers.Running() {
			rows = append(rows, psRow{
				ID:   t.ID,
				Kind: psKindHelper,
				Age:  psAge(time.Unix(t.StartedAt, 0), now),
			})
		}
	}
	if src.jobs != nil {
		for _, f := range src.jobs.Live() {
			rows = append(rows, psRow{
				ID:   f.Key,
				Kind: psKindCron,
				Age:  psAge(time.Unix(f.StartedAt, 0), now),
			})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if ri, rj := psKindRank(rows[i].Kind), psKindRank(rows[j].Kind); ri != rj {
			return ri < rj
		}
		return rows[i].ID < rows[j].ID
	})
	return rows
}

// renderPSTable renders the rows as the plain answer: a header, one line per item, and a
// plain sentence when nothing runs.
func renderPSTable(rows []psRow) string {
	if len(rows) == 0 {
		return "no running items\n"
	}
	idW, kindW, ageW := len("ID"), len("KIND"), len("AGE")
	for _, r := range rows {
		if len(r.ID) > idW {
			idW = len(r.ID)
		}
		if len(r.Kind) > kindW {
			kindW = len(r.Kind)
		}
		if len(r.Age) > ageW {
			ageW = len(r.Age)
		}
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "%-*s  %-*s  %-*s  %s\n", idW, "ID", kindW, "KIND", ageW, "AGE", "LOG")
	for _, r := range rows {
		logText := r.Log
		if logText == "" {
			logText = psNoLog
		}
		fmt.Fprintf(&sb, "%-*s  %-*s  %-*s  %s\n", idW, r.ID, kindW, r.Kind, ageW, r.Age, logText)
	}
	return sb.String()
}

// psListResult is the --json result of omega ps: the structured rows, same fields.
type psListResult struct {
	Rows []psRow `json:"rows"`
}

// psStopResult is the --json result of omega stop.
type psStopResult struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Message string `json:"message"`
}

// psConfig resolves the config for ps and stop: a missing or unreadable config falls
// back to the defaults, so the two commands answer on any home (they are not a feature
// and never need the provider config).
func psConfig(configPath string) Config {
	cfg, err := LoadConfig(resolveConfigPath(configPath))
	if err != nil {
		return DefaultConfig()
	}
	return cfg
}

// cmdPS handles `omega ps`: everything omega runs, as a table or with --json.
func cmdPS(configPath string, args []string) error {
	rest := stripConfigFlag(stripTrustArgs(args))
	if len(rest) > 0 {
		return usageRefusal(fmt.Errorf("ps takes no arguments (got %q)", rest[0]))
	}
	src, cleanup, err := mountPSSources(psConfig(configPath))
	if err != nil {
		return err
	}
	defer cleanup()
	rows := psRows(src, time.Now())
	if jsonAnswer {
		return emitJSON("ps", psListResult{Rows: rows}, nil)
	}
	fmt.Print(renderPSTable(rows))
	return nil
}

// cmdStop handles `omega stop <id>`: stop one running item by the id omega ps prints.
func cmdStop(configPath string, args []string) error {
	rest := stripConfigFlag(stripTrustArgs(args))
	var id string
	var extra []string
	for _, a := range rest {
		if strings.HasPrefix(a, "-") {
			return usageRefusal(fmt.Errorf("stop does not take the flag %q - omega stop <id>", a))
		}
		if id == "" {
			id = a
			continue
		}
		extra = append(extra, a)
	}
	if id == "" {
		return usageRefusal(fmt.Errorf("usage: omega stop <id> - omega ps lists the running ids"))
	}
	if len(extra) > 0 {
		return usageRefusal(fmt.Errorf("stop takes one id (got %q after %q)", extra[0], id))
	}
	src, cleanup, err := mountPSSources(psConfig(configPath))
	if err != nil {
		return err
	}
	defer cleanup()
	kind, msg, err := stopItem(src, id, time.Now())
	if err != nil {
		return err
	}
	if jsonAnswer {
		return emitJSON("stop", psStopResult{ID: id, Kind: kind, Message: msg}, nil)
	}
	fmt.Println(msg)
	return nil
}

// stopItem stops the running item with this id: a shell through the registry's Kill, a
// helper through the delegate capsule, a scheduled job's fire through the cron capsule.
// An id no live item carries refuses, naming the switched-off-module case.
func stopItem(src psSources, id string, now time.Time) (kind, message string, err error) {
	for _, row := range psRows(src, now) {
		if row.ID != id {
			continue
		}
		switch row.Kind {
		case psKindShell:
			msg, kerr := src.shells.Kill(id)
			if kerr != nil {
				return "", "", kerr
			}
			return row.Kind, msg, nil
		case psKindHelper:
			if derr := src.helpers.Stop(id); derr != nil {
				return "", "", derr
			}
			return row.Kind, fmt.Sprintf("helper %q stopped", id), nil
		case psKindCron:
			if cerr := src.jobs.StopFire(id); cerr != nil {
				return "", "", cerr
			}
			return row.Kind, fmt.Sprintf("cron job %q stopped: the fire in flight was cancelled, the schedule stays", id), nil
		}
	}
	return "", "", usageRefusal(fmt.Errorf(
		"no running item with id %q - run `omega ps` for the running ids; an item of a module switched off in settings is not listed and cannot be stopped", id))
}
