# The omega SDK

omega ships no separate SDK package, npm module or pip wheel. The repository is the
library: `github.com/EndoTheDev/omega` is one Go module, and the extension seam it uses
on itself is the SDK you program against. This page takes you from zero to a mounted
capsule and to an embedding program that drives one turn. Every identifier named here
exists in the tree, and the worked example compiles and tests as part of `go build ./...`
and `go test ./...`.

## 1. What "the SDK" is

| Package       | What you get                                                                  |
| ------------- | ----------------------------------------------------------------------------- |
| `core/`       | wire types, events, messages, the mount machinery and the `Services` registry |
| `agent/`      | the `Plugin` contract, `MountAllAPI`, `ExtensionAPI`, the loop runtime        |
| `llm/`        | shared provider transport (SSE, retry, think levels)                          |
| `agent/loop/` | the default multi-turn loop, offered under the `loop` need                    |
| `harness/*/`  | the capsules: one `agent.Plugin` each, the reference implementations          |

There is no versioned "SDK surface" beyond the module itself. The contract is
`agent.Plugin` plus the universal mount surface (`agent.ExtensionAPI`, reached through
`MountWithAPI`). Everything else - tool names, prompt sections, REST routes, services -
is registered through that surface and journaled, so a capsule can be mounted,
dismounted and remounted without leaving residue behind.

Read [architecture.md](architecture.md) for the layer map and the seam constitution, and
[glossary.md](glossary.md) for the vocabulary this page uses (capsule, seam, offer,
need, mount).

## 2. The two doors

| Door        | You are                             | You write                                            | This page               |
| ----------- | ----------------------------------- | ---------------------------------------------------- | ----------------------- |
| **Capsule** | extending omega from inside         | an in-process `agent.Plugin` under `harness/<name>/` | the full worked example |
| **Embed**   | driving omega from your own program | a `main` that mounts a plugin set and runs a turn    | the short quickstart    |

The capsule door is omega's own extension mechanism: every capability the binary ships
(beyond the shell) is a capsule mounted through it. The embed door is thinner: you get
the loop, the tool registry and the provider plumbing, and you own the host.

## 3. The capsule door

### 3.1 The contract

`agent.Plugin` (in `agent/plugin.go`) is four methods:

```go
type Plugin interface {
	Name() string
	Provides() []string // seam names this capsule mounts
	Requires() []string // seam names that must mount before it
	MountWithAPI(ctx *Context, api *agent.ExtensionAPI) error
}
```

- `Name` is the capsule's identity. Machine-facing names it registers must carry it as
  the namespace: a tool registered by `hellocapsule` is `hellocapsule.greet`, and a
  name with any other namespace is refused at registration.
- `Provides` lists the seams the capsule mounts (`"tools"`, `"prompt_sections"`, a
  capsule-service key, a need key). The mount uses the list for the one-owner ledger
  and the dependency sort; it is declared data, so keep it true.
- `Requires` declares mount order. If `MountWithAPI` resolves another capsule's
  service, name that seam here: `MountAllAPI` topologically sorts on this edge. Slice
  order in your plugin list is a tiebreak only.
- `MountWithAPI` is the only mount method. Every registration is a journaled
  `api.Register*` or `api.Offer` call; dismount replays the journal backwards.

`MountWithAPI` receives the shared `*core.Context` (`agent.Context` is an alias) and one
capsule-scoped `*agent.ExtensionAPI`. The additive rails are
`RegisterTool`/`RegisterRuntimeTools`, `RegisterCommand`, `RegisterPromptSectioner`,
`RegisterPanelProvider`, `RegisterChannel`, `RegisterRoute`, `RegisterSubcommand`,
`RegisterEmitter` and `RegisterLifecycle`. The `ExtensionAPI` header in
`agent/extensionapi.go` is the census of what each one builds.

### 3.2 The mount lifecycle

1. **Sort.** `MountAllAPI` builds the seam-to-capsule map from every `Provides`, checks
   `Requires` edges, and topologically sorts. A missing edge is a boot error naming the
   capsule, never a silent reorder.
2. **Mount.** Your `MountWithAPI` runs. Each registration lands on the live Context and
   is recorded in the capsule's journal; a same-tenant re-registration replaces, a
   different tenant on a taken name is `core.ErrSeamForeignTenant`.
3. **Declare the surface.** Register tools, commands, prompt sections, panels, routes,
   emitters, subcommands - anything the model or a human surface can reach.
4. **Offer the supply.** `api.Offer(key, svc)` publishes a service under one of the
   closed keys (section 5). One owner per key per mount.
5. **Consume other capsules.** Resolve the key and assert to your OWN local interface,
   never a shared type: `if m, ok := ctx.Services().Resolve("memory").(memoryStore); ok
{ ... }`. A missing offer resolves nil, and nil is handled.
6. **Do not start background work in Mount.** Register a lifecycle handle instead:

   ```go
   api.RegisterLifecycle("mycapsule.worker",
       func(ctx context.Context, deps core.StartDeps) error { /* start; never block */ },
       func() error { /* stop */ })
   ```

   The host calls `StartAll` after the mount commits and `StopAll` walks the handles in
   reverse. A blocking `Start` is a fence violation.

7. **Mount end and teardown.** After every capsule mounts, `MountAllAPI` delivers
   emitter hooks against the live notifications service. `agent.DismountAll(reg, ctx)`
   (or a single `reg.Dismount(ctx, name)`) replays each journal backwards: tools leave
   their provider, offers drop, commands unchain, the inventory row disappears.

### 3.3 The worked example, line by line

The example lives in
[docs/examples/hellocapsule/hellocapsule.go](examples/hellocapsule/hellocapsule.go)
with its test beside it. It sits under `docs/` on purpose: it is compiled and tested,
but it never joins `buildPlugins()` or the removal rotation.

**The package and the plugin.** The `Plugin` struct holds the greeting and a logger.
`var _ agent.Plugin = (*Plugin)(nil)` makes the contract a compile-time check rather
than a convention. Everything else hangs off the four methods:

```go
func (*Plugin) Name() string       { return "hellocapsule" }
func (*Plugin) Provides() []string { return []string{"tools", "logger"} }
func (*Plugin) Requires() []string { return nil }
func (p *Plugin) MountWithAPI(ctx *core.Context, api *agent.ExtensionAPI) error {
	if err := api.RegisterTool("hellocapsule.greet", p.greetTool()); err != nil {
		return err
	}
	if err := api.RegisterCommand("/hello", "greet from the example capsule", nil, p.hello); err != nil {
		return err
	}
	return api.Offer("logger", p.logger)
}
```

- `RegisterTool` takes the model-facing name and a `core.Tool`. `core.Tool` is a plain
  struct (`Description`, `Parameters`, `Run`); `Run` returns `(string, error)` and the
  error becomes an error-shaped tool result. The name must be `hellocapsule.<verb>`.
- `RegisterCommand` takes the leading-slash name, a one-line description, optional
  argument hints and a handler with the signature
  `func(ctx context.Context, name, args string) (core.CommandResult, error)`. The mount
  chains the handler onto `ctx.CommandHandler`: return `core.ErrCommandMiss` for a name
  you do not own, and the previous handler answers.
- `Offer` publishes the logger under the `logger` need key. A capsule-service key would
  be offered the same way; the shared-service keys are owned (section 5), which is why
  this example supplies a need instead.

**The tool body.** The greet tool declares a JSON-schema `Parameters` map and a `Run`
closure. It validates its own arguments and returns a plain string; nothing about the
agent loop is visible from inside it. Tool output over the run's budget is truncated by
the loop, not by you.

**The command body.** The handler ignores names it does not own and answers
`/hello` with a `core.CommandResult{Text: ...}`. A host surface renders `Text`; a
`CmdAction` would ask the host for a typed action instead.

**The offered service.** `memLogger` implements `Printf`, `Warnf`, `Errorf` and
`Close`, exactly the shape the loop binds for `logger`
(`agent.LoggerProvider` in `agent/seams.go`). The capsule does not import that
interface to satisfy it; the compile-time assertion
`var _ agent.LoggerProvider = (*memLogger)(nil)` exists to make a shape drift fail at
build time rather than at boot. Consumers read the service back through their own
face: the test resolves `"logger"` and asserts
`interface{ Lines() []string }`.

### 3.4 The testing recipe

[docs/examples/hellocapsule/hellocapsule_test.go](examples/hellocapsule/hellocapsule_test.go)
shows the whole recipe against a bare `&core.Context{}`:

1. `agent.MountAllAPI([]agent.Plugin{hellocapsule.NewPlugin("hello")}, ctx, nil, nil)`
   returns the registry; the Context you passed now carries the live surface.
2. Find the tool in `ctx.ToolProviders` and call `tool.Run` directly; the same call the
   model would trigger.
3. Dispatch the command through `ctx.CommandHandler`.
4. Resolve the offer through `ctx.Services().Resolve` and assert the consumer face.
5. `agent.DismountAll(reg, ctx)` and assert the surface is gone: no offer, no tool
   provider, no command.

That test needs no provider, no network and no home directory. For a capsule that
consumes another service, mount both plugins and let `MountAllAPI` sort them.

## 4. The embed door

`go get github.com/EndoTheDev/omega@latest`, then mount the pieces you want and run:

```go
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/loop"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/prompt"
	"github.com/EndoTheDev/omega/harness/provider"
)

func main() {
	key := os.Getenv("OPENAI_API_KEY")
	ctx := &core.Context{
		CWD: ".",
		Configs: map[string]any{
			"provider": provider.Config{
				Type:      "openai",
				ModelName: "gpt-4o-mini",
				Host:      "https://api.openai.com/v1",
				APIKey:    key,
			},
		},
	}
	if _, err := agent.MountAllAPI([]agent.Plugin{
		loop.NewPlugin(),
		&provider.Plugin{},
		prompt.NewPlugin(),
	}, ctx, nil, nil); err != nil {
		panic(err)
	}

	ag := agent.NewFromContext(ctx, agent.AgentOptions{MaxTurns: 8})
	for ev := range ag.Run(context.Background(), []core.Message{core.NewUser("Say hello in five words.")}, nil) {
		switch e := ev.(type) {
		case core.StreamEvent:
			if chunk, ok := e.Event.(core.ResponseChunk); ok {
				fmt.Print(chunk.Content)
			}
		case core.AgentEnd:
			fmt.Println()
			if e.Error != "" {
				fmt.Fprintln(os.Stderr, "run failed:", e.Error)
			}
		}
	}
}
```

What each step is:

- **Config.** `ctx.Configs` is the per-capsule config map, keyed by capsule name. The
  omega binary builds it from `config.yaml` through `agent.RouteConfigs`; an embedder
  builds it by hand. The provider capsule accepts `provider.Config`
  (`Type`/`ModelName`/`Host`/`APIKey`).
- **Mount.** `agent.MountAllAPI(plugins, ctx, refusals, disabled)`. `nil` refusals means
  the default in-process ledger; `nil` disabled mounts everything you passed. Add your
  own capsule to this slice and it is live for the run.
- **Bind.** `agent.NewFromContext` resolves every need the loop machinery declares.
- **Run.** `Run` returns a channel; drain it. Text arrives as `core.StreamEvent`
  wrapping `core.ResponseChunk`, and `core.AgentEnd` closes the run with `Error` set on
  failure. Each run drains a fresh channel; reuse panics.

### The floor when a need has no supply

`NewFromContext` binds six needs. A missing supply is a documented floor, never a
lazy nil discovered mid-turn; a wrong-shaped offer panics at bind naming the need.

| Need        | No supply means                                                                               |
| ----------- | --------------------------------------------------------------------------------------------- |
| `provider`  | the run ends at once with `AgentEnd.Error == "no provider configured"`                        |
| `loop`      | the run ends with `"no loop configured"` - mount `loop.NewPlugin()` or call `SetLoopProvider` |
| `prompt`    | no system prompt is built; the model sees the conversation only                               |
| `logger`    | nothing is logged                                                                             |
| `compactor` | no compaction; an overlong context surfaces the provider's own overflow error                 |
| `approvals` | no gate; tools execute unchanged                                                              |

`store` is not in that list: `NewFromContext` does not bind it. Persistence is the
host's job. Mount `harness/store` and wire the session faces yourself if you want
sessions, and read the store capsule's own config section.

## 5. The service keys

Two closed namespaces. A key outside them is a design event argued in a card, not a
line a capsule adds silently; `agent/seams_test.go` scans every `Offer` and
`ApplyOffer` call site against the list below.

**Need keys** - the loop's shopping list, declared as interfaces in
`agent/seams.go`, resolved and shape-asserted at bind:

| Key         | The need                   | Supplied by                                                                                                      |
| ----------- | -------------------------- | ---------------------------------------------------------------------------------------------------------------- |
| `provider`  | the model client           | `harness/provider`                                                                                               |
| `store`     | session persistence        | `harness/store` (with the capsule absent, the host opens a disk-backed default supply at `<home>/data/omega.db`) |
| `loop`      | the multi-turn loop        | `agent/loop` (replaceable)                                                                                       |
| `logger`    | operational logging        | `harness/observability`                                                                                          |
| `compactor` | context compaction         | `harness/compactor`                                                                                              |
| `prompt`    | system prompt + guidelines | `harness/prompt`                                                                                                 |
| `approvals` | the smart approval gate    | `harness/trust/approval`                                                                                         |

**Capsule-service keys** - capsule-to-capsule sharing, reached through the consumer's
own local interface:

| Key             | Service                      | Owned by                                  |
| --------------- | ---------------------------- | ----------------------------------------- |
| `skills`        | skill loading                | `harness/skills`                          |
| `memory`        | persistent memory            | `harness/memory`                          |
| `trust`         | project trust gate           | `harness/trust`                           |
| `cron`          | scheduled prompts            | `harness/cron`                            |
| `notifications` | the finished-things store    | `harness/notifications`                   |
| `verdicts`      | verdict cards                | `harness/trust/verdict`                   |
| `chat-runs`     | live-run state for a session | the serving shell (`api/`), not a capsule |

Fourteen keys, one owner each. `harness/README.md` is the authoring guide for the
capsules that own them; this table is the flat view.

A capsule that brings skills reaches the `skills` service at mount with its own local
interface - `ContributeSkills(module string, root fs.FS) error` and
`WithdrawSkills(module string)` - and withdraws them in its `Dismount`.
[modules.md](modules.md) has the folder shape and the read/write law.

## 6. The removal proof

The contract's teeth are mechanical, not editorial:

- `scripts/nm-purity.sh` builds the binary with a capsule stripped from the source tree
  and asserts none of its nouns survive. It runs the `kanban` canary on every push and
  the full rotation (`--all`, driven by `scripts/nm-purity.modules`) on the nightly.
- Per-capsule removal tests (`cmd/omega/removal_test.go`: `TestKanbanRemovalProof`,
  `TestMemoryRemovalProof`, `TestTrustRemovalProof` and the rest of the set) prove
  source deletion, binary deletion and the survivor set in one run.
- `agent/seams_test.go` and `core/importability_test.go` hold the static half: no
  capsule noun in `core/`, need faces declared only in `agent/seams.go`, consumer
  interfaces owned by consumers, and every offer inside the closed key list.

What this means for a capsule author: your capsule must be deletable. Keep its types in
its own package, declare what it needs as a private local interface, nil-handle an
absent offer, and never push a capsule-shaped type down into `core/` or `llm/`. If
removing your folder would leave a dangling noun, the proof reds and the design is
wrong, not the proof. [removing-a-module.md](removing-a-module.md) and
[migrating-a-module.md](migrating-a-module.md) are the recipes.

## 7. What is not promised

- **This is a moving tree.** A change avoids a breaking change when it can, and marks
  each one with `!` after the commit type; the commit body says what breaks. A setting in
  `config.yaml`, an HTTP route, a command or a flag of the command line, or a stored session
  counts as a breaking change. Names inside the code do not. The module has no compatibility
  shim, and identifiers on this page match a commit, not a release series.
- **No stability tier below the module.** `core/`, `agent/` and `harness/` are exported
  because the tree needs them to compile, not because they are frozen. Pin a commit or
  vendor the module if you need a fixed target.
- **No separate SDK release.** New capsule capability ships as tree changes; there is
  no SDK changelog beyond the repository's own history.
- **The webui is not part of the SDK.** The shell SPA is omega's product surface;
  embedding gives you the agent, not the UI.

## Where to go next

- [architecture.md](architecture.md) - layer map, universal mount, seam constitution
- [glossary.md](glossary.md) - capsule, seam, offer, need, mount, run
- [../harness/README.md](../harness/README.md) - the capsule authoring guide and module table
- [removing-a-module.md](removing-a-module.md) - the removal recipe and its proofs
- [migrating-a-module.md](migrating-a-module.md) - moving a module onto the universal mount
- [examples/hellocapsule/hellocapsule.go](examples/hellocapsule/hellocapsule.go) - the worked capsule and its test
