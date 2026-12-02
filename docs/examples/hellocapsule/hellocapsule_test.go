package hellocapsule_test

import (
	"context"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/docs/examples/hellocapsule"
)

// mount is the testing recipe: hand the capsule to agent.MountAllAPI and read the live
// surface off the returned Context.
func mount(t *testing.T) (*agent.Registry, *core.Context) {
	t.Helper()
	ctx := &core.Context{}
	reg, err := agent.MountAllAPI([]agent.Plugin{hellocapsule.NewPlugin("hello")}, ctx, nil, nil)
	if err != nil {
		t.Fatalf("mount hellocapsule: %v", err)
	}
	return reg, ctx
}

func dismount(t *testing.T, reg *agent.Registry, ctx *core.Context) {
	t.Helper()
	if err := agent.DismountAll(reg, ctx); err != nil {
		t.Fatalf("dismount: %v", err)
	}
}

func toolByName(t *testing.T, ctx *core.Context, name string) core.Tool {
	t.Helper()
	for _, tp := range ctx.ToolProviders {
		if tool, ok := tp.Tools()[name]; ok {
			return tool
		}
	}
	t.Fatalf("tool %q is in no mounted provider", name)
	return core.Tool{}
}

func TestToolRoundTripsThroughTheMount(t *testing.T) {
	reg, ctx := mount(t)
	defer dismount(t, reg, ctx)

	out, err := toolByName(t, ctx, "hellocapsule.greet").Run(context.Background(), map[string]any{"name": "omega"})
	if err != nil {
		t.Fatalf("run greet: %v", err)
	}
	if want := "hello, omega!"; out != want {
		t.Fatalf("greet = %q, want %q", out, want)
	}

	if _, err := toolByName(t, ctx, "hellocapsule.greet").Run(context.Background(), map[string]any{}); err == nil {
		t.Fatal("greet with no name: want an error, got nil")
	}
}

func TestCommandAnswersThroughTheChain(t *testing.T) {
	reg, ctx := mount(t)
	defer dismount(t, reg, ctx)

	res, err := ctx.CommandHandler(context.Background(), "/hello", "omega")
	if err != nil {
		t.Fatalf("dispatch /hello: %v", err)
	}
	if want := "hello, omega!"; res.Text != want {
		t.Fatalf("/hello = %q, want %q", res.Text, want)
	}
}

func TestOfferedServiceResolvesUnderItsKey(t *testing.T) {
	reg, ctx := mount(t)
	defer dismount(t, reg, ctx)

	face, ok := ctx.Services().Resolve("logger").(interface{ Lines() []string })
	if !ok {
		t.Fatalf("logger offer does not satisfy the consumer face: %T", ctx.Services().Resolve("logger"))
	}
	if _, err := toolByName(t, ctx, "hellocapsule.greet").Run(context.Background(), map[string]any{"name": "ada"}); err != nil {
		t.Fatalf("run greet: %v", err)
	}
	lines := face.Lines()
	if len(lines) != 1 || !strings.Contains(lines[0], "ada") {
		t.Fatalf("logger lines = %v, want one line naming ada", lines)
	}
}

func TestDismountRemovesTheWholeSurface(t *testing.T) {
	reg, ctx := mount(t)
	dismount(t, reg, ctx)

	if got := ctx.Services().Resolve("logger"); got != nil {
		t.Fatalf("logger still offered after dismount: %T", got)
	}
	if len(ctx.ToolProviders) != 0 {
		t.Fatalf("tool providers left after dismount: %d", len(ctx.ToolProviders))
	}
	if len(ctx.Commands) != 0 {
		t.Fatalf("commands left after dismount: %d", len(ctx.Commands))
	}
}
