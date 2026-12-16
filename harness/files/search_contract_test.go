package files

import (
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// The files capsule ships the whole file domain: the read/write/edit/batch set plus the
// grep + glob search pair. The tools capsule ships none of them - a tool lives with the
// capsule that owns its verbs.

func TestRegistryMountRegistersTheFileToolSet(t *testing.T) {
	p := NewPlugin()
	ctx := &core.Context{}
	if _, err := agent.MountAllAPI([]agent.Plugin{p}, ctx, nil, nil); err != nil {
		t.Fatalf("api mount: %v", err)
	}
	if len(ctx.ToolProviders) != 1 {
		t.Fatalf("ToolProviders len = %d, want 1 (one provider per module)", len(ctx.ToolProviders))
	}
	tools := ctx.ToolProviders[0].Tools()
	if len(tools) != 7 {
		t.Fatalf("capsule ships %d tools, want 7 (read/write/edit/batch + glob + grep + view)", len(tools))
	}
	for _, name := range []string{"files.read", "files.write", "files.edit", "files.batch", "files.glob", "files.grep", "view"} {
		if tools[name].Run == nil {
			t.Fatalf("tool %q missing from the mounted registry", name)
		}
	}
}

func TestSearchToolsShape(t *testing.T) {
	p := NewSearchProvider(nil)
	tools := p.Tools()
	for _, name := range []string{"files.grep", "files.glob"} {
		tl, ok := tools[name]
		if !ok {
			t.Fatalf("tool %q missing from the provider map", name)
		}
		if tl.Description == "" {
			t.Fatalf("tool %q has no description", name)
		}
		if tl.Run == nil {
			t.Fatalf("tool %q has no run func", name)
		}
		if len(tl.Actions) != 0 {
			t.Fatalf("tool %q carries sub-actions; the settled cut is one verb per tool", name)
		}
		params, ok := tl.Parameters["properties"].(map[string]any)
		if !ok {
			t.Fatalf("tool %q has no properties schema", name)
		}
		if _, ok := params["pattern"]; !ok {
			t.Fatalf("tool %q is missing its pattern parameter", name)
		}
	}
}
