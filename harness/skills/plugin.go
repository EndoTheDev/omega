package skills

import (
	"context"
	"embed"
	"fmt"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// chatSearchSkillFS carries the chat-search skill: the recipe for searching the saved
// session files with the shell tool.
//
//go:embed chat-search
var chatSearchSkillFS embed.FS

func NewSkillsProvider(dir string) *SkillsProvider {
	return &SkillsProvider{Dir: dir}
}

type Plugin struct {
	routes *Routes
	sp     *SkillsProvider
}

func NewPlugin() *Plugin { return &Plugin{} }

func (p *Plugin) Name() string { return "skills" }

func (p *Plugin) Description() string {
	return "skills: reusable procedure files agents can invoke in a sub-agent"
}

func (p *Plugin) ConfigKey() string { return "skills" }

func (p *Plugin) Provides() []string { return []string{"skills", "tools", "prompt_sections"} }

// Requires names the logger seam: Mount runs WarnLegacyShape, which
// resolves the logging offer to mirror the legacy-format boot warning
// into the log file. Logging must mount first or the edge is meaningless.
func (p *Plugin) Requires() []string { return []string{"logger"} }

func (p *Plugin) Toggleable() bool { return true }

func (p *Plugin) MountWithAPI(ctx *core.Context, api *agent.ExtensionAPI) error {
	cfg := Default()
	if c, ok := ctx.Configs["skills"].(Config); ok {
		cfg = c
	}
	dir := cfg.Dir
	if dir == "" {
		dir = "skills"
	}

	sp := NewSkillsProvider(dir)
	sp.SharedDir = cfg.SharedDir
	sp.SetDisabled(cfg.Disabled)
	sp.Allow, sp.AllowSet = cfg.Allow, cfg.AllowSet
	sp.SetMode(cfg.Mode)
	// The curator reads the provider seam LIVE at consult time.
	sp.SetProviderFn(func() agent.Provider { return seam[agent.Provider](ctx, "provider") })
	sp.SetCuratorModel(cfg.CuratorModel)
	// The shipped chat-search skill rides the capsule's own mount: the provider owns
	// the set, so it goes in without a service lookup.
	if err := sp.ContributeSkills(p.Name(), chatSearchSkillFS); err != nil {
		return fmt.Errorf("skills: contribute chat-search: %w", err)
	}
	p.sp = sp
	// Legacy-format visibility: a folder holding <name>.md without SKILL.md is invisible
	// to discovery - one boot warning per hit, never a silent skip.
	sp.WarnLegacyShape(seam[agent.LoggerProvider](ctx, "logger"))

	steps := []func() error{
		func() error { return api.Offer("skills", sp) },
		func() error {
			p.routes = newRoutes(sp)
			return api.RegisterRoute("/skills/content", p.routes.handleSkillsContent)
		},
		func() error { return api.RegisterRoute("POST /skills/save", p.routes.handleSkillsSave) },
		func() error { return api.RegisterRoute("POST /skills/delete", p.routes.handleSkillsDelete) },
		func() error { return api.RegisterRoute("POST /skills/archive", p.routes.handleSkillsArchive) },
		func() error { return api.RegisterRoute("/skills/export", p.routes.handleSkillsExport) },
		func() error { return p.registerCuratorCLI(api, sp) },
		func() error { return p.registerSkillsCLI(api, sp) },
		func() error {
			for name, t := range sp.Tools() {
				if err := api.RegisterTool(name, t); err != nil {
					return err
				}
			}
			return nil
		},
		func() error { return api.RegisterPromptSectioner(sp) },
		func() error {
			for _, c := range sp.Commands() {
				cmd := c
				if err := api.RegisterCommand(cmd.Name, cmd.Description, cmd.Args,
					func(c context.Context, name, args string) (core.CommandResult, error) {
						if name != cmd.Name {
							return core.CommandResult{}, core.CommandMiss(name)
						}
						out, err := sp.HandleCommand(c, name, args)
						if err == nil {
							return core.CommandResult{Text: out}, nil
						}
						return core.CommandResult{Text: out}, err
					}); err != nil {
					return err
				}
			}
			return nil
		},
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

// Dismount withdraws the shipped skill set, so a disabled skills capsule takes its
// contributed skills with it.
func (p *Plugin) Dismount(ctx *core.Context) error {
	if p.sp != nil {
		p.sp.WithdrawSkills(p.Name())
	}
	return nil
}
