package files

import (
	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/datadir"
	"github.com/EndoTheDev/omega/harness/store"
)

type Config struct {
	DefaultWorkspace string
}

type Plugin struct {
	routes *Routes
}

func (p *Plugin) Name() string { return "files" }

func (p *Plugin) Description() string {
	return "Files: the consolidated file tool (read/write/edit/batch, the grep/glob search pair), the view tool (images, PDF, video for the model) and the webui's file explorer"
}

func (p *Plugin) ConfigKey() string { return "files" }

func (p *Plugin) Provides() []string { return []string{"tools"} }

// Requires lists seam names that must be mounted first. The files
// tool needs nothing - the store seam is resolved per request (the
// root resolution law reads the workspaces live), never pinned.
func (p *Plugin) Requires() []string { return nil }

func (p *Plugin) Toggleable() bool { return true }

func (p *Plugin) MountWithAPI(ctx *core.Context, api *agent.ExtensionAPI) error {
	cfg := Config{}
	if c, ok := ctx.Configs["files"].(Config); ok {
		cfg = c
	}
	// The db-door guard needs the instance db's path (the store mount's config). Nil and
	// zero-value guards are pass-through.
	var guard *datadir.Guard
	if c, ok := ctx.Configs["store"].(store.Config); ok {
		guard = datadir.NewGuard(c.DBPath)
	} else {
		guard = datadir.NewGuard("")
	}
	provider := &FileProvider{guard: guard}
	search := NewSearchProvider(guard)
	p.routes = newRoutes(ctx)

	steps := []func() error{
		func() error {
			for name, t := range provider.Tools() {
				if err := api.RegisterTool(name, t); err != nil {
					return err
				}
			}
			return nil
		},
		func() error {
			for name, t := range search.Tools() {
				if err := api.RegisterTool(name, t); err != nil {
					return err
				}
			}
			return nil
		},
		// The view tool's name is builtin vocabulary ("view", no module prefix): the
		// one-tool mode offers it beside the shell family, so it rides the built-in
		// vocabulary rail like the shell.* names.
		func() error { return api.RegisterBuiltinTool(agent.ViewToolName, provider.ViewTool()) },
		func() error { return api.RegisterRoute("/files/browse", p.routes.handleFilesBrowse) },
		func() error { return api.RegisterRoute("/files/read", p.routes.handleFilesRead) },
		func() error { return api.RegisterRoute("/files/raw", p.routes.handleFilesRaw) },
		func() error { return api.RegisterRoute("/files/git/status", p.routes.handleGitStatus) },
		func() error { return api.RegisterRoute("/files/git/diff", p.routes.handleGitDiff) },
		func() error { return api.RegisterRoute("POST /files/write", p.routes.handleFilesWrite) },
		func() error { return api.RegisterRoute("POST /files/mkdir", p.routes.handleFilesMkdir) },
		func() error { return api.RegisterRoute("POST /files/rename", p.routes.handleFilesRename) },
		func() error { return api.RegisterRoute("POST /files/delete", p.routes.handleFilesDelete) },
		func() error { return api.RegisterRoute("/workspaces/browse", p.routes.handleWorkspacesBrowse) },
		func() error { return api.RegisterRoute("/workspaces/files", p.routes.handleWorkspaceFiles) },
		func() error { p.routes.SetDefaultWorkspace(cfg.DefaultWorkspace); return nil },
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

func NewPlugin() *Plugin { return &Plugin{} }

func (p *Plugin) SetDefaultWorkspace(ws string) {
	if p.routes != nil {
		p.routes.SetDefaultWorkspace(ws)
	}
}
