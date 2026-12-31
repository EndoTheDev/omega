# Architecture

```txt
webui (Nuxt SPA, embedded) -> HTTP channel -> agent (loop + tools) -> llm (provider streaming)
```

| Layer   | Package     | Responsibility                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| ------- | ----------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Core    | `core`      | Zero-behavior contract layer: wire vocabulary (`QuestionPrompt`/`QuestionAnswer`, `Notice`), channel + mount machinery interfaces, the `Services` registry, Context, canvas panel types, captioner, universal-mount vocabulary (`api.go`: Refusal/RefusalSink, ModulePanicError); zero capsule nouns (the noun tests)                                                                                                                                                                                     |
| Agent   | `agent`     | Multi-turn loop machinery + the loop's need-face declarations (`agent/seams.go`), Plugin system (Context alias, MountAllAPI, RouteConfigs), the ExtensionAPI registration surface (the universal mount, v0.12), TurnSink seam, canvas runtime, insights/caption/compaction helpers                                                                                                                                                                                                                        |
| LLM     | `llm`       | Shared provider infra: SSE streaming client, retry, the think-level ladder, image sniffing; the core wire-shape aliases (`llm.ToolSchema`, `llm.ModelInfo`) - it carries no provider contract (consumers declare their own faces)                                                                                                                                                                                                                                                                         |
| CLI     | `cmd/omega` | Entry point, CLI loop + setup, project context, trust gate, config loading (YAML + env + defaults), hot-reload                                                                                                                                                                                                                                                                                                                                                                                            |
| Desktop | `cmd/omega` | `omega desktop`: a Wails v3 window that guarantees one agent instance exists and connects to its origin (detached `omega serve` when none answers; the shell never runs a core). Windows, macOS and linux assets (linux builds with `-tags "desktop,gtk3"`; the plain linux build has no window); `--headless-health` is the portable gate surface. See [adr/0010](adr/0010-embedded-core-desktop-shell.md)                                                                                               |
| Modules | `harness/`  | In-process Go packages: provider, store, datadir, skills, compactor, observability (logging + the run-event ring, the 0.17.3 fold), memory, prompt, tools, files (the files tool + the /files explorer routes, split out of tools), mcp, delegate, cron, agents (agent homes, wake subprocesses, canonical chats, the evidence ledger), notifications, terminal (module `terminal` - the dir, the plugin name and the dockable id agree; it carries shell.run/list/read/kill + the terminal pane), browser, kanban, trust (one module: the gate, the approval guard and the verdict cards live in `harness/trust`, `harness/trust/approval`, `harness/trust/verdict`) + `datadir` (the imported leaf) |

### Import direction

The tree splits three ways, and `scripts/gate-deps.sh` enforces the split
(self-tested by `scripts/gate-deps_test.sh`; the gate runs in `build.sh` and
the train battery):

| Tier             | Paths                          | Import rule                                                        |
| ---------------- | ------------------------------ | ------------------------------------------------------------------ |
| Framework        | `core/` `agent/` `llm/` `api/` | never imports `harness/*`, directly or transitively                |
| Opinion          | `harness/*`                    | imports the framework, and other capsules (`harness` -> `harness`) |
| Composition root | `cmd/omega`                    | the one place that names a capsule                                 |

The framework tier is the census floor: what remains when every capsule is
deleted (`agent/api/api_census_test.go`). `harness` -> `harness` edges are
legal opinions reading other opinions (browser -> datadir, agents ->
store + datadir, files -> store + datadir, kanban -> datadir), stated in
`harness/README.md`; the gate allows them explicitly, never by accident.

No layer skips another. Events are typed structs, dispatched via type
switch. The provider layer emits events on a channel. The agent layer
consumes them and runs the tool loop. The HTTP channel exposes
everything over HTTP and serves the embedded webui SPA (built by
webui/scripts/build.sh, committed in api/static/,
baked in at compile time). Mutating routes ride the Host/Origin guard: a
write from a foreign origin answers 403. Config and
capsule writes are atomic - a temp file plus rename, so a killed
process never leaves a half-written yaml - and shared toggle state
sits behind one mutex.

## Project Structure

```txt
cmd/omega/        Single binary entry point (serve, run, health, chat, update)
cmd/omega/examples/  Config templates, embedded for first-run bootstrap
core/             Zero-behavior contracts: wire vocabulary (QuestionPrompt,
                  Notice), channel/mount machinery, the Services registry,
                  Context, canvas panel types, captioner
llm/               Shared provider infra (SSE client, retry, think-level
                  ladder, image sniffing); wire-shape aliases only - no
                  provider contract (consumers declare their own faces)
agent/            Multi-turn loop machinery + the loop's need-face
                  declarations (agent/seams.go), Plugin system, TurnSink
                  seam, canvas runtime, insights/caption/compaction helpers
                  (agent/loop/attachments.go renders non-image attachment
                  references into the model-facing turn context)
harness/          In-process module packages (21 packages: 20 plugins +
                  datadir, an imported leaf; every capsule removable -
                  compiled into omega)
  harness/agents  Wake-agent machinery: agent homes (folder-as-
                  registration under agents/), wake subprocesses, the
                  canonical chat, the evidence ledger, the roster REST + webui pane
api/static/  Built webui SPA (tracked, embedded via go:embed)
webui        webui - Nuxt 4 SPA (see docs/webui.md); built output embedded into the binary
docs/             User documentation (cli.md, api.md, webui.md,
                  configuration.md, architecture.md, troubleshooting.md)
scripts/deploy/   Install artifacts (omega.service systemd unit)
.agents/          Commit conventions (COMMIT.md)
build.sh          Build script (Linux/macOS): vet + test + build
build.bat         Build script (Windows): vet + test + build
bin/              Build output + local runtime (gitignored; skills/ templates tracked)
  omega           Built binary
  config/         Config + trust state (config.yaml, trust.yaml, *.example seeds; legacy root trust.yaml still wins)
    config.yaml   Personal configuration (gitignored)
    trust.yaml    Trust state (gitignored)
  data/           Databases (boot migration moves legacy home-root dbs here)
    omega.db      Session database (gitignored)
    kanban.db      Task board database (gitignored)
  live-runs.json  Clean-stop marker: the sessions that held a live run (one-shot; the next start resumes them)
  user.md/memory.md/soul.md  Main persona files (the home root IS the main agent)
  skills/         Skill files
  agents/         Wake-agent homes (folder presence = registration)
    <name>/
      config/     The agent's config.yaml layer + its own crons.yaml
      data/       The agent's stores (omega.db, notifications.db, kanban.db, ledger.db)
      skills/     The agent's own skills
      soul.md     Persona file (behaviour/personality, one per agent), read into the prompt at each run, cut at 2200 characters
      user.md     Persona file
      memory.md   The agent's memory
      <name>.log  The agent's wake log (stdout+stderr of wake children)
```

An agent's `config/config.yaml` is its DEFINITION layer: the field set
is the whole agent (name = the directory, description,
provider instance, model name, max turns, toggles, skills), and the
laws are enforced on write. The provider is a REFERENCED instance -
type, host and api_key live once in the home settings -
so an agent file holds no secret, ever. Toggles are the ENABLED set and
start empty: a secondary agent mounts the locked pair (agent-loop +
provider) plus exactly the capsules it names, and only ones the host
itself has enabled (the subset law). Skills are an explicit allowlist
(empty = none), and main's skills are visible but inert until the agent
enables them, which MATERIALIZES a copy into its own home. The persona
files are read live: an agent with no own soul.md, user.md or memory.md
reads main's file at each read, and an empty own file is the agent's own,
so it reads as empty on purpose. Creating an agent "from" another materializes
a full clone - the whole `config/` directory (definition layer plus its
hand-owned `crons.yaml`), the skill tree, persona files and every store
in `data/`. A session store clones as its session FILES plus the index,
and the index half is copied through SQLite rather than as files, so a
live WAL database cannot yield a torn copy. Copy, never link, so
clone-then-delete is the rename path; a clone that fails mid-copy
removes its half-built home, because folder presence is registration.

A clone of main copies its skills, persona files, schedules and stores
but not the home config: that file carries the provider secret, and an
agent file holds none. Main's `crons.yaml` is copied only when it is
agent-home-legal - a job authoring `agent:` or carrying a `deliver:`
target is refused by name, since the cron loader refuses such a file
inside an agent home at boot.

An agent home's config is read once, at build time, and the built agent
is cached for the process lifetime: hand-editing
`agents/<name>/config/config.yaml` while the daemon runs leaves the
running agent on its old values - restart the daemon for the edit to
take effect.

A released/installed copy is self-contained: the binary, config/,
omega.db, memory files, and skills live in one home directory - the
executable's directory for release-folder installs, or `~/.omega` when
the binary is installed into a PATH bin directory (`~/go/bin`,
`~/.local/bin`) or lives inside a macOS app bundle. `OMEGA_HOME`
overrides all of them.

## Development

```bash
./build.sh        # vet + test + build to bin/ (or build.bat on Windows)
```

Each package includes test files with no external test framework -
just the Go testing package. Tests are deterministic via a fake
provider that scripts stream events.

## Universal mount (v0.12)

The registration surface is the ONLY mount path. Every capsule
implements `agent.Plugin`'s `MountWithAPI(ctx, api)` and mounts through
the typed `agent.ExtensionAPI` view; the classic seam-assignment
`Mount` and `agent.MountAll` retired in phase F (the adapters, the
dual-mount parity tests and the fail-loud stubs went with them):

- identity is a namespaced string the tenant half must match
  ("kanban.view"); the registry enforces one name one tenant (a
  cross-tenant claim is a boot error, core.ErrSeamForeignTenant), and
  same-tenant re-registration replaces (clean-idempotent remount)
- machine-facing names (tool names, panel action ids) carry the
  prefix; user-facing names (slash commands, route patterns) keep
  their natural shape and are owner-recorded
- payloads crossing a registration are raw JSON; the canvas action
  seam refuses unknown modules or action ids at dispatch - module
  handlers own their payload shapes (binary purity), the ledger
  (module, seam, failed predicate) records toggle-level refusals

The registration census and its mapping table live in the header of
`agent/extensionapi.go`; the vocabulary types
(Refusal, RefusalSink, ModulePanicError) live in
`core/api.go`. Hosts call `agent.MountAllAPI` (it returns the
registry: claims, module routes, the refusal ledger) - every host
does, including the binary and the shell. Module REST rides
`core.ModuleRoute` declarations (`core/routes.go`) registered through
`RegisterRoute`; `api/module_routes.go` serves exactly what
the live registry carries, so a disabled capsule's routes answer 404
and a re-enabled one's return, through the same RewireSeams re-read
every other served seam follows. A registered literal additionally
exact-matches ahead of the base mux (`moduleLiterals`, agent/api): the
base's fixed wildcards would otherwise shadow a literal route behind
the catch-all. Binary purity is machine law:
`scripts/nm-purity.sh` proves a capsule leaves the binary whole
(kanban canary every push, full rotation on the nightly).

## The seam constitution (part 3)

One universal seam mechanism; the substrate follows the capsules'
grammar. At mount every extension runs the same moves:

```txt
mount -> declare surface (the additive rails, api.Register*) ->
offer services under a key (api.Offer) -> consume others' services
by resolving the key and asserting the consumer's OWN local
interface -> subscribe to events.
```

core carries zero domain or capsule nouns: wire types (the shapes
every consumer and the serving surface marshal identically), mount
machinery, the `Services` registry. Deleting a capsule deletes every
owner-shaped type, register and consult site with it; the consumer
keeps its own need statement (a private local interface) plus
nil handling. Offers ride the same one-name-one-tenant law as every
claim: a key held by another tenant is a boot error
(`core.ErrSeamForeignTenant`, `core/registry.go`). Import law
unchanged: harness -> agent -> llm -> core.

### The need-key namespace (the closed list, 7)

The loop machinery declares its needs in `agent/seams.go` (Go
implicit interfaces - the interface belongs to the consumer), and
resolves + asserts every need at bind: a missing supply is the
documented floor, a wrong-shaped offer is a loud boot failure naming
the need. Never a silent nil discovered mid-turn, never a lazy
resolve. Capsules offer supplies under these keys; proposing a key
outside the list is a design event, argued in a card:

| Key         | The need                   | Supplying capsule                                    |
| ----------- | -------------------------- | ---------------------------------------------------- |
| `provider`  | the model client           | `harness/provider`                                   |
| `store`     | session persistence        | `harness/store`                                      |
| `loop`      | the multi-turn loop        | `agent/loop` (the default; a capsule may replace it) |
| `logger`    | operational logging        | `harness/observability` (the folded logging half)    |
| `compactor` | context compaction         | `harness/compactor`                                  |
| `prompt`    | system prompt + guidelines | `harness/prompt`                                     |
| `approvals` | the smart approval gate    | `harness/trust/approval` (a part of the trust module) |

Floor detail: `provider` refuses the boot upstream (the unconfigured
host posture). The host binds `store` itself (`cmd/omega/main.go`,
newAgent): a wrong shape is the loud named-need boot failure, and a
MISSING store capsule makes the host offer its own in-memory fallback
under the same key ("host" tenant, sessions will not persist). The
rest degrade to nil-safe floors: no logging, no compaction (context
overflow surfaces a friendly error), no system prompt, no
gate.

### The day stamp (the fold-stable prefix)

The system prompt carries no clock: the Environment block has no `Date`
line, so the built prompt is a pure function of the fold and a
session's warm prefix cache survives midnight. Instead the day's first
user message carries a `[YYYY-MM-DD]` prefix (`agent.StampUserDay`, the
per-session ledger in `agent/datestamp.go`; the loop applies it in
`agent/loop/datestamp.go` before the turn sink persists anything). The
stamp is message CONTENT: it lands on the arriving message, the
transcript keeps it byte-identically and history is never rewritten. A
message that already carries a stamp is a replay (retry, fork, wake
re-entry) and is left alone; a run with no session id keeps no ledger,
so its own fold decides. Every later message that day rides unstamped.
Cron and wake fires take the same path - their first synthetic user
turn of the day is stamped, no special case. A metadata turn (session
title generation) is marked off and carries no date at all. The ledger
seeds itself from the fold on first sight of a session, so a process
restart mid-day does not stamp the day twice.

### Yield-class calls (the async loop; escalation)

A tool registered with `core.Tool.Yield = true` is IMMEDIATE-yield
(reserved for calls that are minutes by nature - `delegate.task`): the
call ends the turn without any inline attempt. The model is never
told - the registry decides silently. Every OTHER tool call executes
inline under the loop's inline budget (2s, a named value in
`agent/loop`, not a config knob): finish inside it and the result
lands in-turn exactly as the fast path always did (zero overhead -
previously EVERY `shell.run` paid the yield round trip); run past it
and the RUNNING call converts to a pending dispatch mid-flight - the
executor keeps executing out-of-band (never restarted, never
duplicated), the turn ends, and the settled result re-enters on
settle. The loop (agent/loop) flushes the assistant message + call
and registers the call in the durable pending-calls table
(`agent.YieldLedger`; the store capsule's `pending_calls` SQLite table
backs it, `agent.NewMemYieldLedger` is the in-memory floor) before any
result can arrive, and the run ends with
`finish_reason: "yielded"` - no conversation goroutine parks. The
table is session-typed: the store capsule's
`pending_calls` SQLite table backs durable sessions, the `eph-`
namespace is memory-backed beside the ephRegistry (restart eats its
pending results - the ephemeral mode's own contract;
`agent.NewMemYieldLedger` is the whole table's floor when the store
carries no surface); the composite surface is
`sessionTypedLedger` (agent/api/wakes.go). The
settled result re-enters as a first-class `core.YieldResult` synthetic
input message through the serving shell's wake path
(`agent/api/wakes.go`): per-home FIFO, wake on each arrival, the
runaway guard parks a home after 25 consecutive synthetic wakes (a
user message resets); a result whose `eph-` home closed or restarted
away is dropped, never re-queued. The clean stop writes one marker in the
omega home (`<home>/live-runs.json`): the ids of the sessions that held a live
run at that moment (the server's hub), replaced at every stop before the runs
end. The next start reads it and removes it (`agent/api/resume.go`): the named
sessions that hold a cut run go on by themselves through the Continue path -
the lost results land first, the note lands, and the agent decides - and the
boot logs one line naming every session that goes on by itself and every
session that waits. A start without the marker (a crash, a power cut, a kill)
resumes nothing: every cut run waits, and the boot writes no chat row, no
ledger row and starts no run. `OMEGA_RESUME_ON_START=0` turns the resuming off
for one start (the deploy script's copy-boot step sets it) and logs one line
that says so. Ephemeral sessions never resume. The chat asks
`GET /sessions/{id}/resume` (`{"cut_run": bool}`)
from the same traces - the pending-calls ledger, the last assistant message's
calls that no result answered, and the question cards; a question that waits
for an answer alone makes no line, and an ephemeral chat gets none. The
operator's Continue click (`POST /sessions/{id}/resume`) starts the run from
the saved wire (`agent.ResumeCall`): the calls of the transcript's last
assistant message that no result answered land first as the resume run's first
turn, so nothing runs twice, and a click while a live run holds the chat
answers 409 and starts nothing. Two shapes of unanswered call are never
executed again: one the human already answered (the record persists before the
gate wakes, so the work may have run once) and one with no card at all (an
inline call the process died inside); both land the interrupted result
instead, and the answered one carries the decision it stands on. A call whose
question card the human has not answered waits; the card survives the restart
with its original time and no timer, and answering it runs the command the
human was shown (the answer reads the call from the wire when no ledger row
exists). One `[the run resumed after a restart]` note lands in the chat where
the run continues. A turn with pending calls is never folded (the compactor's
never-compact law). A host without the harness runs every tool loop-back:
nil-safe by construction. The pending marker the model sees on a still-pending
call is unmistakable: it names the tool and forbids re-running, re-dispatching,
or working around it.

The async lane is navigable while it runs. Every flip answers its call
with that one ephemeral marker row (never persisted: the settled result
takes the slot, so a call never carries two answers), and the turn
carries the preamble `N tool calls running, M settled since last turn.`
- rendered only while N is non-zero. The four `toolcalls.list/get/wait/cancel`
verbs are the loop's own built-ins over the same pending-calls table
(`agent.YieldBoard`, installed beside the ledger): the call ids ARE the
ledger ids, `wait` returns the settled subset, and a settled id is
refused by `cancel` with a structured error instead of a silent drop.
Queued results re-enter in ONE wake run, one `yield_result` row per
call. Wire detail: `docs/api.md` ("Yielded turns").

### The push channel (`/ws`)

The transport-only arc that retired browser polling: ONE websocket per
browser connection (`GET /ws`), every update a typed topic on it. The
split runs along the import law -
`agent/api/sockets.go` owns the fan-out (`SocketHub`: attach, per
connection topic set, publish, nothing else) and `api/ws.go` owns the
upgrade and the two loops, because a websocket library is an external
module and `agent/api` admits none.

The broadcast hooks sit at seams that already existed, so no producer
learned a new call:

- **chat** - `emitRunFrame` wraps `RunHub.broadcast`: every run frame
  (`launchRun`, `persistRun`) rides the SSE subscribers and the socket
  with the same bytes. Wake turns launch through `launchRun` like any
  user send, so a yielded result streams on the same topic - the wake
  seam has no separate fan-out and needed none.
- **chips** - two halves. The live tail comes from the run output tap
  (`core.WithRunOutputTap`, installed per run in `launchRun`, fed by
  the shell's capped buffer through `core.EmitToolOutput`; the loop
  stamps the call identity on the per-call ctx with
  `core.WithToolCall`). The fill comes from `wakeHome`, the one settle
  entry point.
- **canvas** - `CanvasEmit` publishes the panel delta it already fans
  to live run streams. This is also the frame that closes
  `broadcastAll`'s blind spot: a toast or board change emitted between
  runs now reaches the page.
- **runs** - the slot's two edges: taken in `prepareRun` (the single
  run-slot truth), released in `launchRun`'s finish hook (plus every
  early slot-release path).
- **health** - a heartbeat started by `Serve` (never at mount: the
  goroutine fence), carrying the same body `GET /health` serves.

Delivery law: no queue server-side, no replay. A subscriber that falls
behind is cut (authoritative topics) or loses frames (the one lossy
topic, `chips`) and reconnects; catch-up is a refetch of the visible
panes through the GET routes plus one `GET /health`, because events are
hints and state is truth. The GET API stays complete and authoritative.

### The capsule-service namespace (the closed list, 7)

`skills`, `memory`, `trust`, `cron`, `notifications`, `verdicts`,
`chat-runs` - services one capsule (or, for `chat-runs`, the serving
shell - the first shell-offered key) owns and
others (capsules, the serving surface, the host) consume: resolve the
key, assert to the consumer's own 1-2 method local interface (e.g. the
host's `trustResolver` in `cmd/omega/trust.go`, the store capsule's
`ChatRunsReader` in `harness/store/routes.go`), nil-handle absence.
The owner never knows its consumers; deleting it removes the service
whole. The census flags each mounted key: `core/census.go`'s slot list
(the 15 keys above, plus the host-built captioner - not an offer).
`harness/kanban`'s `"kanban"` Provides() string is a mount-order
claim only; nothing is offered under it.

#### Enforcement

- `agent/seams_test.go`: the substrate noun scan (core/ + llm/ carry
  no capsule name - comments and string keys never trip, the scan is
  `go/ast` identifier-level), the consumer-home pin (each need face
  declared in `agent/seams.go`), the deletability scan (the Class B
  owner faces dead in core, llm, agent, api, cmd), and the
  closed-list scan (every `api.Offer` call site inside the 8 + 6,
  and every need key actually supplied).
- `core/importability_test.go`: the substrate's own leg - no capsule
  noun in core/, beside the stdlib-only import law. If a name
  returns, the recipe's stop signal fires in the test, not in
  production.
- `scripts/nm-purity.sh`: the same removal at binary level (kanban
  canary every push, full rotation on the nightly).

The residual trace (the honest ceiling of the grammar): a consumer's
resolve call keeps the string key - one inert, nil-handled data
trace per consumer. Strings are data, not type-system vocabulary.

## The shell-ring census (shrink wave 3)

The executable sentence (ADR
Workshop/omega-shell-ring-shrink.md): **remove every capsule and what
remains is a usable agent with a chat face.** `agent/api` is the
serving shell's BASE set - chat + canvas + settings - and carries no
capsule opinion surface. Every production file there carries a census
verdict; the table below IS the verdict table, pinned in
`agent/api/api_census_test.go` (a new production file either gets a
verdict or moves to its feature's capsule's `routes.go` through
`api.RegisterRoute`). Every wave-1/2/3 mover carries a tombstone in
the same test - the moved files cannot come back.

Verdict principle: serves chat + canvas directly = base; everything
else = opinion, moves with its capsule. Trivial opinion surface with
no capsule home rides the closest capsule (disclosed, not invented
into a new package).

| File                    | Verdict                                                                                                                                                                                                                              |
| ----------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `chat_panel.go`         | chat - the composer panel + the /chat turn handling                                                                                                                                                                                  |
| `runs.go`               | chat - the live run: the RunHub, detached runs, the SSE run frames + the store floor guards                                                                                                                                          |
| `server.go`             | chat - the chat floor: /models, /chat, the session-existence floor (POST /sessions, /sessions/{id}), /tools, the command palette, canvas wiring                                                                                      |
| `server_atmention.go`   | chat - the @-mention expansion on the submit path (the browser never expands; /chat does)                                                                                                                                            |
| `server_agentrun.go`    | chat - the per-agent run config: a session owned by an agent home runs on THAT home's provider, model, system prompt and max_turns                                                                                                   |
| `server_attachments.go` | chat - the composer attach surface for non-image files: /attach-file writes into the session upload dir and /chat carries the typed reference (kind, name, size, path); the model-facing render lives in `agent/loop/attachments.go` |
| `server_canvas.go`      | canvas - the transport: GET /ui/canvas snapshot + POST /ui/actions, deltas fan out on the run streams                                                                                                                                |
| `server_commands.go`    | chat - the command palette's server surface (GET /commands + POST /commands/dispatch, the composer's slash-command face over the universal registration seam)                                                                        |
| `server_ephemeral.go`   | chat - ephemeral sessions: the no-persist chat mode of /chat (in-memory, eph- ids, gone at restart)                                                                                                                                  |
| `server_images.go`      | chat - image serving + /attach-image (chat renders images)                                                                                                                                                                           |
| `server_settings.go`    | settings - the third shell-ring face (GET/PUT /settings)                                                                                                                                                                             |
| `server_transcript.go`  | chat - the transcript serving (live + store-backed restore)                                                                                                                                                                          |
| `server_variants.go`    | chat - message variants on the live run (regenerate/branch selection)                                                                                                                                                                |
| `sockets.go`            | chat - the push channel's fan-out: the `/ws` hub, the typed topic set, the broadcast hooks at the run/wake/canvas seams                                                                                                              |
| `web_tools.go`          | chat - the web.search/web.fetch tool pair: built-in shell vocabulary since v0.13 (shell law 1), always mounted                                                                                                                       |

The movers' tombstones (the capsule their surface rides):

| File                   | Rides                                            |
| ---------------------- | ------------------------------------------------ |
| `server_files.go`      | harness/files (tool + explorer endpoints)        |
| `server_sessions.go`   | harness/store (the session MANAGEMENT surface)   |
| `server_branch.go`     | harness/store (/sessions/{id}/branch)            |
| `server_insights.go`   | harness/store (GET /insights)                    |
| `server_agents.go`     | harness/agents (the roster)                      |
| `server_workspaces.go` | harness/files (the workspaces picker)            |
| `server_verdicts.go`   | harness/trust (the verdict cards' answer surface)|
| `server_notify.go`     | harness/notifications (the finished-things face) |
| `server_skills.go`     | harness/skills (the skills content view)         |

Machine-enforced in the same gate as the webui noun check:
`agent/api/api_census_test.go` (the pin + the tombstones + the
production-filename noun scan) and
`webui/test/capsule-noun.test.ts` (capsule names must not appear under
`webui/app/components/`, beside the agent/api production-filename walk

- `/tools` is base vocabulary there: the inventory endpoint serves the
  chat loop).

## The three-layer sessions law (shrink wave 2)

A session's surface exists in exactly one of three layers:

1. **The chat floor** - `agent/api` base (the census above): session
   EXISTENCE. POST /sessions (create + read-back), /sessions/{id}
   detail/delete, the transcript the restore path serves, the
   ephemeral registry. Everything a live chat touches.
2. **The management face** - the store capsule: the roster
   (list/search/pin/archive/read-stamps/counts), /sessions/search,
   /sessions/{id}/branch, /sessions/{id}/export, GET /insights. List-
   row concerns never touch `updated_at`.
3. **The host's default supply** - when no store capsule offers the
   `store` seam, the host opens `<home>/data/omega.db` itself
   (`openDefaultSupply` in cmd/omega/main.go; never :memory:) and
   offers the same handle back under `store`/`host`: a fresh chat
   boots and persists, only the management face is gone. In the
   every-capsule-removed proof build the sqlite driver rides the
   capsule package out entirely, so the fallback is the host's
   in-memory proof supply (`cmd/omega/proofstore.go`): the chat face
   answers, persistence is the store capsule's opinion and rides out
   with it.

## The session store: JSONL files, derived index

Sessions are FILES. Each one lives at
`<home>/data/sessions/<session id>.jsonl`, append-only, one JSON object
per line, and every line names its session (the lineage). Three line
kinds:

- `session` - the header, written once at creation: the fork and
  delegate lineage, the agent binding, list visibility, `created_at`.
- `message` - one stored message: the role discriminator, the encoded
  payload exactly as the message codec wrote it, its store-wide id, its
  timestamp.
- `meta` - a metadata change (label, pin, archive, title state,
  summary, model/provider/workspace, token deltas), naming only the
  fields it changed.

Reading is a FOLD: header, meta lines in order, message lines in file
order. Nothing is ever rewritten, so the fold is the whole
reconstruction rule. All mutation - appends, catch-up, rebuild, delete,
rename - serializes on one write lock, so no pass ever reads a file a
write is landing in and only the append path ever touches a byte.

A crash mid-append can leave a torn final line. Readers drop it, and
the boot pass before the store is shared cuts it off, so the next append
lands on a line boundary. Nothing else cuts a file: a tail seen by a
pre-search catch-up belongs to a line still being written, and the index
path is the wrong place to decide otherwise.

`<home>/data/omega.db` is DEMOTED to a derived index over those files:
the folded session rows, the message rows, both FTS tables, the image
captions and the pending-calls ledger. Delete the database and the next
open rebuilds it from the files; `POST /sessions/reindex` (the
`/reindex` command) is the same rebuild on demand, the
corruption-recovery path. Freshness is a per-file indexed-byte
watermark: boot and pre-search catch-up read only the bytes a file grew
by, and a file that shrank is re-read whole. Message ids come from the
files the same way - the ceiling is learned from them at boot and only
moves forward, never from a `MAX(id)` over the index, which an append
can outrun.

The one-way migration out of a pre-JSONL store is guarded by read-back:
every session is written to its file and then read back through the
store's own fold, compared field by field and byte for byte against the
rows it came from. Nothing counts as migrated until the whole store
passes, and only then is the old database archived as ONE dated
`.bak` beside the index (kept for the rollback window, deleted at the
next stable tag). Image captions and pending calls are not session
content and move forward into the fresh index.

Ephemeral sessions (`eph-` ids) never reach the store; they stay
memory-backed and a restart eats them, unchanged.
