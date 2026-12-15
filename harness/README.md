# omega Harness

The harness is the opinions tier: in-process Go capsules that provide
capabilities to omega. Each module implements the `Plugin` interface
from `agent/plugin.go` and mounts into a shared `Context`. The SDK
contract, the mount lifecycle and a worked capsule:
[docs/sdk.md](../docs/sdk.md).

## Reading rule

A NEED lives with its consumer; an IMPLEMENTATION lives in harness/
(that is the part-3 seam constitution - the design record is
docs/architecture.md's seam-constitution section). The loop machinery
declares its need faces in `agent/seams.go`; the substrate `core/`
carries no seam types at all; every other consumer (a capsule, the
serving surface, the host) declares its own private local interface
for what it calls and resolves the service by its key from the
universal registry. The deletability test strengthened accordingly:
`rm -r harness/cron` removes cron from source AND binary - zero
cron-shaped vocabulary survives outside the folder, because the only
things naming it are the owner and the consumers' resolve-by-key
strings. `agent/` and `agent/loop` are constitutional (no loop, no
product); every harness capsule is removable by design (the
three-tier restructure). Note the one legal edge the
older grammar had: harness -> harness imports stay CORRECT opinions
reading other opinions (prompt -> tools, agents -> store), and
sharing a service without the import goes through
`api.Offer(key, svc)` + the consumer's own face - never through a
substrate-named type.

Two load-bearing facts, settled and not open for re-litigation:

- **harness -> harness imports are LEGAL.** prompt -> tools,
  agents -> store are correct opinions reading other opinions.
  The forbidden edge is the reverse: harness is below agent and llm
  and never imported by them (the agent import-law test reds on any
  `omega/harness/...` import).
- **store is a load-bearing harness capsule.** Harness capsules read
  it (agents, tools; more in tests and cmd), every session table
  lives under it; the need face is the consumer's (agent.StoreProvider
  and its local sub-faces), the sqlite
  implementation here is a choice. Removing store removes every
  capsule that stores something - it exits the binary only with them;
  the host falls back to an in-memory store it offers under the same
  "store" key (cmd/omega/main.go).

## How it works

1. The host collects plugins from compiled-in packages.
2. `agent.MountAllAPI` sorts plugins by dependencies (`Requires()`,
   topology is the only ordering) and mounts each through the typed
   `agent.ExtensionAPI` registration surface (`MountWithAPI`) - the
   only mount path (v0.12 phase F retired the classic seam-assignment
   `Mount` and its adapters). Every registration is journaled; the
   dismount replays it backward.
3. The loop resolves its needs from the registry at bind and asserts
   shape there (wrong shape = loud boot failure naming the need) -
   zero IPC, no substrate-named types, the consumers own their faces.

## Plugin interface

```go
type Plugin interface {
    Name() string
    Provides() []string              // seam names: "provider", "store", etc.
    Requires() []string              // seam names this plugin needs first
    MountWithAPI(ctx *Context,       // the one typed registration
                 api *agent.ExtensionAPI) error // surface (*)
}
```

(*) `MountWithAPI` is the ONLY mount method. Every seam claim,
    additive append, tool, command, panel, route and emitter is a
    journaled `api.Register*` call inside it - see the census table
    in the `agent/extensionapi.go` header and the capsule table below
    for what each registration builds.
```

## Seams (the part-3 grammar: Offer/Resolve, not slots)

One universal seam mechanism. A capsule does not fill a named
slot - it OFFERS services under a key (`api.Offer(key, svc)` at
`MountWithAPI`, journaled like every registration; one owner per
key, a different tenant on a held key is a boot error,
`core.ErrSeamForeignTenant`). The consumer declares its OWN private
interface for what it calls and resolves the key. Two closed
namespaces (proposing a new key is a design event, argued in a
card):

### Need keys (7; the loop's shopping list, `agent/seams.go` faces)

Resolved + shape-asserted at bind; missing supply = the documented
floor (nil-safe degradation), wrong shape = loud boot failure naming
the need:

| Key         | Need                       | Supplying capsule |
| ----------- | -------------------------- | ------------------- |
| `provider`  | the model client           | `provider/`     |
| `store`     | session persistence        | `store/` (the host offers an in-memory fallback when the capsule is absent) |
| `loop`      | the multi-turn loop        | `agent/loop` is the default supply, offered under the key like any capsule's |
| `logger`    | operational logging        | `observability/` (the folded logging half) |
| `compactor` | context compaction         | `compactor/`    |
| `prompt`    | system prompt + guidelines | `prompt/`       |
| `approvals` | the smart approval gate    | `trust/`        |

### Capsule-service keys (7; owner-offered sharing)

| Key              | Service                                    | Example consumers |
| ---------------- | ------------------------------------------ | ------------------ |
| `skills`         | Skill loading                              | the serving surface (registry browser), the prompt sections |
| `memory`         | Persistent memory (two-file store)         | `cron/` for deliver=memory jobs (`memoryStore` face) |
| `trust`          | Project trust gate (AGENTS.md context)     | the host (`cmd/omega/trust.go` need faces), the prompt context path |
| `cron`           | Scheduled prompts (crons.yaml)             | the jobs surface |
| `notifications`  | Finished-things store (SQLite)             | `cron/`, `delegate/`, `kanban/` (the finished-notifier faces) |
| `verdicts`       | Verdict cards (the blocking `verdict.request` tool) | the trust module's own approval guard (the manual-mode card), the verdict routes |
| `chat-runs`      | Live-run state for a session (the shell offers this one at mount, `api/http_channel.go`; no capsule owns it) | `store/`'s session list (its own `ChatRunsReader` face) |

### The additive rails (multiple tenants, appended)

`tools` (RegisterTool / RegisterRuntimeTools), `channel`
(RegisterChannel), `prompt_sections` (RegisterPromptSectioner),
panels (RegisterPanelProvider), module REST routes (RegisterRoute),
commands (RegisterCommand / the `ctx.CommandHandler` chain),
subcommands (RegisterSubcommand), delegation (RegisterDelegation),
emitters (RegisterEmitter), lifecycle handles (RunGroup). The
machine-facing names are namespaced strings ("module.verb"); the
registry records the owner and refuses a cross-tenant claim.
`kanban`'s Provides() `"kanban"` string is a mount-order claim only -
nothing is offered under it.

## Module-owned surfaces

A module's surface is whatever it registers or offers at Mount:
service offers (the closed keys above), tools,
slash commands (`ctx.Commands` via the extension command seam), REST
routes (`api.RegisterRoute`, served by the live registry), webui UI
(`harness/<name>/ui/`), canvas panels. Removing the module removes the
feature whole; the removal proofs under each capsule pin the claim.

## Available modules

The table below lists the toggleable capsules in `harness/`. Note the
web search/fetch tool pair: it dissolved into the serving
`http_channel` package in v0.13 (shell law 1) and is built-in vocabulary
now - natural names `web.search`/`web.fetch`, always mounted, never in
the disable list. No web module exists.

| Package         | Offers          | Description                                          |
| --------------- | --------------- | ---------------------------------------------------- |
| `provider/`     | provider       | Ollama, OpenAI, Anthropic streaming                  |
| `store/`        | store, tools   | SQLite session store + sessions.search tool. The three-layer sessions law's MANAGEMENT face (wave 2): `GET /sessions`, `GET /sessions/search`, `POST /sessions/{id}/branch`, `/sessions/{id}/export`, `GET /insights` ride the capsule's `routes.go`. When the capsule is absent the host's default supply opens `<home>/data/omega.db` itself (never :memory:) - a fresh chat boots and persists, only the management face is gone; in the every-capsule-removed proof build the fallback is the host's in-memory proof supply (`cmd/omega/proofstore.go`) |
| `skills/`       | skills, tools, prompt_sections | Skill loading + the skills tool set (`skills.read`/`skills.write`/`skills.update`/`skills.curate`, phase-2 split) + /skills command + the Available Skills section (the learning law rides it: scan-and-load, the finish-gate, save-after-iteration) + the skills content view's REST (`/skills/content`, wave 3) |
| `compactor/`    | compactor      | Context compaction (keep-first/last + LLM summarize) |
| `observability/` | logger        | OPERATIONAL LOGGING + the run-event view, one module since the 0.17.3 fold: the file logger behind the `logger` seam (the `logging:` config section stays the operator's) + the /logs module command, and the read-only observability face (the structured event ring, 1024 records, fed from the session-attributed spine, and the omega.log tail over `GET /observability/events` (`?session=`, `?level=error\|warn`, `?limit=`) + `GET /observability/logs` (`?lines=`)). It also carries the ALWAYS-ON model-call recording: the records-file copy of every provider call (`capture.go`, one record per call in `data/records/<chat>.jsonl`), so a model call is on record whether or not the developer panel is mounted. ALWAYS ON - it carries no Toggleable opt-in. Nothing is exported (no OTLP; `TestNoTelemetryDependency` holds the door) |
| `memory/`       | memory, tools, prompt_sections | Persistent memory (the `memory.add`/`memory.replace`/`memory.remove`/`memory.batch` tool set, phase-2 split; two-file store) + snapshot block. The born-capsule: seam + tool + prompt section all ship from the same Mount; no command, REST route or canvas panel exists. Removal proof `TestMemoryRemovalProof` - arc 6 capsule |
| `prompt/`       | prompt         | Generic prompt assembler (sections from owning modules) |
| `tools/`        | tools, prompt_sections | The tools registry (tool claim + conflict law, the /tools command, the ToolsList panel, the Tools prompt section). The tool verbs live in the capsules that own them - the file and shell tools ride `files/` and `terminal/`; ships `ui/ToolsList.vue` (webui inspector panel from GET /tool-registry) |
| `files/`        | tools          | The file domain (shell-ring shrink wave 1): the file tool set (`files.read`/`files.write`/`files.edit`/`files.batch`, phase-2 split; the `files.grep`/`files.glob` search pair) + the explorer REST (`/files/browse`, `/files/read`, `/files/raw`, `POST /files/write`, `POST /files/mkdir`) + the workspace picker (`/workspaces/browse`, `/workspaces/files`, wave 3) + its webui dock tab |
| `agents/`       | -              | Wake-agent machinery: agent homes, the wake subprocess, the canonical chats, the evidence ledger; wave 2 moved the roster here - `/agents`, `/agents/{name}`, `/agents/{name}/sessions` REST riding the capsule's `agentsrest.go` (not `routes.go`: this capsule splits its handler file by topic) |
| `mcp/`          | tools          | MCP bridge (stdio + Streamable HTTP servers, MCP_SERVERS env or mcp.yaml). The additive born-capsule: the bridge tool provider - every discovered server tool ships server-qualified from the single Mount - plus its management face, which is the rest of the surface: five REST routes (`GET /mcp/servers` is the inventory the MCP inspector tab lists; `POST /mcp/reload` re-reads the config and swaps the live bridge, and `POST /mcp/toggle`, `POST /mcp/save`, `POST /mcp/delete` persist their mcp.yaml edit then ride the same swap - a yaml edit goes live with no server restart), the `omega mcp list\|add\|edit\|delete` subcommand (the terminal face of the same entry CRUD - every write rides the wire handlers' saveServerAndReload/deleteServerAndReload), and the `ui/McpServers.vue` webui tab (the shell's dockables registry opens it, the panel body is the capsule's). No slash command, no skills offer, no canvas panel. Removal proof `TestMCPRemovalProof` - arc 6 capsule |
| `delegate/`     | tools          | Subagent delegation (`delegate.task` + `delegate.status`, notifications emitter). The wired born-capsule: tool + emitter capture ship from the same Mount; no command, REST route, skills or canvas panel exists. Removal proof `TestDelegateRemovalProof` - arc 6 capsule. Gap-close: the recursion guard has a mount face (a child with OMEGA_SUBAGENT set registers NO delegate tools - depth stays at one level), children ride stored sessions (host pre-creates `delegate:<task>`, parented to the caller session, child inherits via `run --session`; `delegate.status` shows the handle), the report is a capped summary-shaped tool result (stdout only, named cut marker, short failure line on error), and `delegate.task` takes optional `agent`/`model` fields under the defaulting law (empty = default agent / session provider model, explicit model = OMEGA_MODEL, re-asserted over persona layers in cmdRun). Phase 2: `delegate.task` is YIELD-CLASS - the report re-enters as the call's tool result through the loop's wake machinery (the ctx.InjectedMessages/PendingDelegations seam retired), done tasks expose their answer through `delegate.status` (id/status/session ref/120-rune prompt digest rows, full prompt never re-enters) |
| `datadir/`      | -              | Database directory layout (data/ folder + boot-time migration of legacy home-root dbs) |
| `kanban/`       | kanban, tools  | Task board (SQLite store, /tasks endpoints, the Provides "kanban" mount-order claim + the seven dotted kanban.* wire tools - list/create/update/complete/comment/delete/batch, Board.vue webui tab) |
| `notifications/` | notifications, panels | Finished-things store (SQLite; the dock's Notifications tab chip is the surface - the bell is dead) + the first module capsule: list panel with row mark-read actions through the action pipe, the toast as a canvas event, emitter wiring via the same registration (arc 4b). The REST face (`/notifications`, `/notifications/read`, `/notifications/events`) rides the capsule's `routes.go` (wave 3; the tests ride it in `routes_test.go`) |
| `terminal/`      | tools          | The `terminal` module (the package dir, the plugin name and the webui's dockable id are ONE identity - the 0.17.3 fold had named it `shell`, which the dock's runtime module gate could not join against the manifest id) - OPT-IN toggleable. The agent tool family and the pane are ONE registration; the `/terminal` routes and the `shell.*` tool names did not move (the tool names ride the built-in vocabulary rail, `api.RegisterBuiltinTool`). The webui terminal pane: a PTY in the bottom host over the ws channel; the dockable rides the shell registry, journey 95. It also hosts the ONE shell domain: `shell.run`/`list`/`read`/`kill` over the detached registry - shell.run starts its command in its own process group with a state row (`<home>/data/process.json`, the historical file name) and a readable per-shell log (`<home>/logs/process/<time>-<command>-<seq>.log`; the id stays the addressing key), no flags and no modes. A fast command runs inline in the turn; a long one converts at the loop's inline budget to a pending call and its result re-enters as the background summary through the loop's wake machinery (the static Yield class is retired), while the child keeps running. A shell command that outlived its call wakes its chat once when it ends with the last 20 log lines, the exit code and the log path (one `core.YieldResult` message, the wake shape a settled background tool call uses). The retention sweep runs on tool use at most once a day (no goroutine at mount). `shell.list` is the addressing surface (id, command, age, log path), `shell.read` tails one shell's log live and keeps answering after the exit (post-mortem retention), `shell.kill` does TERM-then-KILL after the grace. One cancellation kills the child with the call: the user's hard stop (the run stop latch) - every other interruption leaves it detached. The retired process capsule's machinery lives here; deletion proof `TestShellDomainIsTheOnlyCommandSurface` |
| `browser/`      | -              | The webui browser pane: any-origin iframe tab, GET/PUT /browser/last resume URL + GET /browser/frameable embed probe, journey 96 |
| `trust/`        | trust, approvals, verdicts, tools, prompt_sections | What the agent may do without asking, what it must ask about, and how it asks you - one switch over three parts: the gate (`trust.yaml` per-folder levels, the AGENTS.md project context, `State` for the status bar), the approval guard (risky shell commands reach the decision model and the deterministic ladder, or a verdict card in manual mode; the "approvals" need key the loop consults at boot, see [docs/approvals.md](../docs/approvals.md)) and the verdict cards (the blocking `verdict.request` tool, /verdict command + Verdict Cards prompt section, the answer surface `/verdicts` + `/sessions/{id}/verdicts` on the capsule's `routes.go`). The host reads the gate through nil-guarded wrappers (cmd/omega/trust.go). Off, no shell tool is offered (the shell family declares this module as its gate) and no card can be raised. Removal proof `TestTrustRemovalProof` - arc 6 capsule |
| `developer/`    | -              | The developer panel as its own switchable capsule: four read-only views (received: the exact prompt wire and tool feature list with per-section token counts, the history turns and the reply replay of the call; step details; request log; environment check) + the four module REST reads (`GET /developer/captures`, `/developer/requests`, `/developer/approvals`, `/developer/env`) + the live capture ring its views read (`capture.go`: 64 captures, 256 KB of text each, a visible truncation marker). The webui tab is SHELL-mounted (app.vue imports `ui/developer/DeveloperPanel.vue`; `ui/dockable.json` names it Developer) and gated by the Settings developer switch AND this module's own toggle. OFF: no tab, no reads, and the ring stops filling; the model-call recording stays - the records-file copy rides the always-on `observability/` capsule. Home arrives from the host (`NewPlugin(home)`) because the approvals view reads the trust capsule's verdict trail by its path. Toggleable |
| `cron/`         | cron, panels   | Scheduled prompts (crons.yaml, cron:<name> sessions, CronJobs.vue + /cron module command, the jobs canvas panel - arc 6 capsule; POST /cron/toggle /cron/save /cron/delete) |

### Authored skill files

The `skills/` module reads one directory per skill, the file always
named `SKILL.md` (`<skills-dir>/<skill-name>/SKILL.md`) - the skill
name is the FOLDER name, never frontmatter (only `description` is
read from it; reference layout: the prod home's `skills/` and the
dev home's `bin/skills/`). A directory holding `<name>.md` without
`SKILL.md` is invisible to discovery and gets one boot warning
naming the skill + "rename the file to SKILL.md" - no
auto-migration, the rename is the fix.

## Writing a module

1. Create a directory under `harness/<name>/`.
2. Implement the module logic as a struct.
3. Create a `plugin.go` with a `NewPlugin(...)` function returning
   a `Plugin` implementation.
4. `MountWithAPI` declares the surface and offers the supply:
   - additive surfaces via `api.Register*` (tools, commands, routes,
     panels, prompt sections, channels, emitters, lifecycle handles);
   - a service other consumers resolve by key via
     `api.Offer("<key>", svc)` - one owner per key;
   - a need the loop fills? offer under a need key (`provider`,
     `store`, `logger`, ...) - the bind asserts your shape at boot
     and dies loud naming the need on a mismatch.
5. Consume other capsules through your OWN local interface: declare
   the few methods you call, resolve their key and type-assert
   (`ctx.Services().Resolve("memory").(memoryStore)`, the cron
   capsule's shape), nil-handle absence. Deleting the owner capsule
   leaves your need statement plus nil handling - nothing else. Never
   rely on a substrate-named type; never import a consumer of yours.
6. Subscribe to events (core/events.go) the loop raises per turn -
   the notifications and agents capsules are the reference.
7. Register the plugin in `buildPlugins()` in `cmd/omega/main.go` -
   an unregistered plugin never mounts.
8. Leave `<name>_test.go` behind - each non-trivial package carries
   a self-check.

Never create an `AGENTS.md` for a module - the root `AGENTS.md` is
the single worker map; worker-facing rules for a new module land in
the root map's module laws and in `docs/architecture.md`.

### Module-owned UI

UI for module X lives in `harness/X/ui/`; shell components live in
`webui/app/components/<area>/`; components only move to a module
when the module owns the domain. The registration is a directory: put
top-level `.vue` components there (e.g. the tools module's
`ui/ToolsList.vue`) and the webui build (webui/nuxt.config.ts)
discovers them - no manifest, no registry. Each file becomes one panel
in the shell's inspector, and the module name is the namespace prefix,
so module and shell component names never collide. A module's UI is
tested there and reviewed as part of the module.

Modules the shell hosts as DOCK TABS - not inspector
panels - also live here (the tab capsules: `harness/terminal/ui/`,
`harness/browser/ui/`, `harness/notifications/ui/`). A tab module
ships exactly ONE .vue view; the build carries it in
`module-tabs.generated.ts` (the shell's dock outlets bind from that
manifest - never a hardcoded shell import), the composition decision
(which modules are tabs, their order and pinned roots) stays the
shell's in `dockables.ts` (`TAB_MODULES`).

Example:

```go
package myext

import (
    "agent"
    "core"
)

type Plugin struct{}

func (p *Plugin) Name() string       { return "my-module" }
func (p *Plugin) Provides() []string { return []string{"tools"} }
func (p *Plugin) Requires() []string { return nil }
func (p *Plugin) MountWithAPI(ctx *core.Context, api *agent.ExtensionAPI) error {
    // declare: additive rails
    if err := api.RegisterTool("my-module.ping", myTool{}); err != nil {
        return err
    }
    // offer: a service consumers resolve by key
    return api.Offer("my-service", p.service{})
}

func NewPlugin() *Plugin { return &Plugin{} }
```

A consumer elsewhere reads it back through its OWN face - no import,
no shared type:

```go
// somewhere else: myservice consumer (its own private interface)
type service interface {
    Do(string) string
}
svc, _ := ctx.Services().Resolve("my-service")
if s, ok := svc.(service); ok {
    _ = s
}
```
