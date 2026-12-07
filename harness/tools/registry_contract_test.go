package tools

import (
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// The registry's contract: the tools capsule is the panel and the /tools command. The
// tool verbs live in the capsules that own them (files ships read/write/edit/batch and
// the grep/glob search pair).

func TestPluginContract(t *testing.T) {
	p := NewPlugin()
	if p.Name() != "tools" {
		t.Fatalf("Name = %q, want %q", p.Name(), "tools")
	}
	if len(p.Requires()) != 0 {
		t.Fatalf("Requires = %v, want empty", p.Requires())
	}
	provides := p.Provides()
	want := []string{"prompt_sections", "tools"}
	if len(provides) != len(want) {
		t.Fatalf("Provides = %v, want %v", provides, want)
	}
	for i, w := range want {
		if provides[i] != w {
			t.Fatalf("Provides = %v, want %v", provides, want)
		}
	}
}

func TestRegistryMountShipsNoTools(t *testing.T) {
	p := NewPlugin()
	ctx := &core.Context{}
	if _, err := agent.MountAllAPI([]agent.Plugin{p}, ctx, nil, nil); err != nil {
		t.Fatalf("api mount: %v", err)
	}
	if len(ctx.ToolProviders) != 0 {
		t.Fatalf("ToolProviders len = %d, want 0 (the tools capsule ships no tool verbs)", len(ctx.ToolProviders))
	}
	if len(ctx.PromptSectioners) != 1 {
		t.Fatalf("PromptSectioners len = %d, want 1", len(ctx.PromptSectioners))
	}
}

