# AGENTS.md - omega

## Purpose

omega is an AI assistant that reads files, runs commands and edits code. `README.md` describes omega for users: the faces, the modules and the quick start.

- The code must read as a textbook: three layers, one job each, and events are the contract.
- This file is the single worker map. The rules of each module live here and in `docs/`.

## Ownership

- **Repository:** `github.com/EndoTheDev/omega`. The installed instance lives in `~/.omega`.
- **Language:** Go. The `go` line of `go.mod` gives the version.
- **Module path:** `github.com/EndoTheDev/omega`.
- **Dependencies:** Add a dependency when a layer requires it. Before that, use the standard library or a dependency in `go.mod`.
- **Entry point:** The binary is `omega`. Its commands are `setup`, `run`, `serve`, `desktop`, `export`, `insights`, `agents`, `tools`, `settings`, `update`, `rollback`, `health`, `crons`, `curator`, `kanban`, `mcp` and `skills`.
- **CLI reference:** `docs/cli.md` holds the commands and their law.

## Never-violate rules

- **No layer skipping.** Each layer imports only from the layer directly below it.
- **In-process streaming.** `chat` imports internal packages to stream in the process. `serve` exposes everything over HTTP.
- **External clients use HTTP only.** They talk to the HTTP channel and to nothing else.
- **No re-exports.** A type is imported from the layer that defines it.
- **Model reference names.** The config key is `provider.model_name`. The Go field is `ModelName`. Do not name them `model` or `provider_model`.
- **Model key on the wire.** The request to a provider and the JSON answers of the API use the key `model`, because the other side requires it.
- **Tool errors are structured returns.** A tool returns `(string, error)`. The error becomes an `IsError` tool result message. A tool does not panic into the agent.
- **No lint suppressions.** `//nolint`, `eslint-disable` and `@ts-ignore` are review findings, not repairs. Correct the error, or discard it explicitly (`_ = f()`) with a reason.
- **Suppressions assert nothing.** No errcheck step runs in this pipeline. A suppression therefore reports a check that does not exist.
- **Avoid breaking changes.** Keep a setting, an HTTP route, a command line command or flag, or a stored session stable when a change permits it.
- **Mark each breaking change.** When a change breaks one of these, put `!` after the type of the commit (example: `feat(api)!:`). The body of the commit says what breaks. `.agents/COMMIT.md` has the form.
- **Secrets are never committed.** `.env` and the home `config/*.yaml` files are in `.gitignore`.
- **Extensions are in-process.** Each extension is a Go package below `harness/`. There is no stdio, no IPC and no runtime loading.
- **One mount path.** The host calls `MountAllAPI` at startup. It is the only mount path, and the agent loop reads from `Context`.
- **The agent loop executes all tools.** The HTTP channel and the CLI loop send each tool call through the agent.
- **Fresh events channel.** Each run drains a new events channel. A second write to a used channel causes a panic.
- **Bind loopback only by default.** The HTTP channel has no authentication, and `/chat` reaches the shell tools.
- **A wider bind is an opt-in.** `server.bind` is the opt-in. The Host/Origin check guards it; it is a CSRF heuristic, not authentication.
- **One map.** A new `AGENTS.md` outside the repository root is a review finding. Move its content to its home in this map.

## Module laws

These are the operating rules of the modules. `docs/` has the layer references. `harness/README.md` is the guide for extension authors.

- **Plugin contract.** Each extension implements `agent.Plugin`: `Name`, `Provides`, `Requires` and `MountWithAPI`.
- **Surface and services.** At mount, a capsule declares its surface (`api.Register*`) and offers its services (`api.Offer(key, svc)`, one tenant per key on `Services`).
- **Need keys.** The closed list is `provider`, `store`, `loop`, `logger`, `compactor`, `prompt` and `approvals`. The faces are in `agent/seams.go`.
- **Need resolution.** The host resolves each need at bind and checks its shape. A missing supply gives the documented floor. A wrong shape stops the start and names the need.
- **New need key.** A need key outside the list is a design event. Argue it in a card.
- **Service keys.** The closed list is `skills`, `memory`, `trust`, `cron`, `notifications` and `verdicts`.
- **Local interfaces for services.** A consumer declares its own interface for a service. No type in `core` names a service, and the owner capsule does not know its consumers.
- **Namespace tests.** `agent/seams_test.go` and `core/importability_test.go` hold the service namespace.
- **Commands.** A command registers with `ctx.Commands` and `ctx.CommandHandler`. Chain the previous handler when a command is unknown.
- **Command results.** A handler returns a `CommandResult` with optional `CmdAction` directives. The host interprets the directives; an extension declares only its intent.
- **Mount order.** Mount order is declared data. A plugin whose `Mount()` reads a seam of another plugin needs a `Requires()` edge for that seam.
- **Topological sort.** The `topoSort` of `MountAllAPI` is the only order. The slice position in `buildPlugins()` is a tiebreak only; it has no dependency meaning.
- **Goroutine fence.** A module registers its Start and Stop handles on `Context.RunGroup`. `Mount` does not start background work.
- **Lifecycle order.** The host calls `Start` after the mount commit. `StopAll` walks the handles in reverse order. A blocking `Start` is a fence violation.
- **Import law.** A module imports `core/` for contracts: wire types, events, mount machinery and messagetree.
- **Agent imports.** A module imports `agent/` only for the loop runtime and its helpers: `Plugin`, `MountAllAPI`, `TurnSink`, profiles, `NewSessionID` and the persona reader `PersonaText`.
- **No module imports another module.** Shared shapes are in `core/`. `api/` is the shell ring, thus a module can import it.
- **New extension recipe.** Create `harness/<name>/` with `<name>.go`, `plugin.go` and `<name>_test.go`. Register it in `buildPlugins()` in `cmd/omega/main.go`. The full steps are in `harness/README.md`.
- **Tool merge.** Extension tools merge into the registry at run time. A built-in tool wins on a name conflict.
- **Binary purity.** `core` has no module noun. Module-shaped types are in their capsules. `scripts/nm-purity.sh` enforces this; `scripts/nm-purity.modules` lists the capsules with removal dependencies.
- **Module REST.** A capsule registers its routes with `api.RegisterRoute` on a `core.ModuleRoute`. `api/module_routes.go` serves them from the live `Context`.
- **Module route misses.** A route below a module root that does not exist answers 404. A path of an absent module goes to the SPA catch-all. Only store and settings keep a 501 answer.
- **http_channel.** The persistence order is user -> assistant (text, thinking, calls) -> tool results -> assistant. Never rewrite old baked sessions.
- **List rows.** A change of pinned, read or archived does not touch `updated_at`.
- **Detached runs.** A run continues when its request disconnects. A send during a turn becomes a steer row (202).
- **Run limits.** A session holds one live run for run starts. `server.run_timeout` ends a run that hangs. Title generation is detached; when it fails, the last write wins and no error appears.
- **Test files.** Pure logic tests are in `server_pure_test.go`; handler tests are in `server_test.go`.
- **Webui output.** A change that affects the SPA ships the built `static/` output from `webui/scripts/build.sh` in the same change. `scripts/embed-lane.sh` owns the `static/` commits at merge time.
- **Serve restart.** A rebuilt `server.go` needs a restart of `serve`: the binary is a snapshot of its build time.
- **Attachments.** The row, the transcript and the wire hold an attachment as a reference. At each provider call, the turn content names it: name, type, size and path.
- **Inline attachments.** `.md`, `.txt`, `.csv` and `.json` files below 8 KB are inline in the turn content. Other attachments stay references.
- **webui.** `docs/webui.md` is the product reference: geometry, tokens, dock model, test law, embed lane and bundle diagnosis. Examine what the server sends, not source strings.
- **Narrow module UI.** A module component measures its own container. Below `NARROW_MAX_PX=360` it sets its narrow class. Each module has its own copy; module UI does not import shell code. `modulenarrow.test.ts` checks the threshold.
- **First run.** `omega setup` is the mandatory first-run wizard. An unconfigured `serve` or `run` exits with code 1 and points to it. The bare loop runs the wizard first.
- **Bare loop.** `omega` without a subcommand starts the streaming CLI loop (`cmd/omega/loop.go`). A leading `/` is a command, `"""` opens a multiline block, and a trailing backslash continues the line.
- **Two faces.** The webui is the app. The terminal is for setup and configuration.
- **Context window.** The priority is provider probe > compaction config > `core.DefaultContextWindow` (32768). `ModelInfo` uses a `WithModel` copy for each lookup.
- **ai.** A provider failure is a stream event, not a Go error: `StreamEnd` with `FinishReason="error"` and `Error` set. The stream channel always closes.
- **Closed interfaces.** Messages and events are closed interfaces. The code identifies them by a type switch on the concrete types.
- **Retries.** HTTP calls use `RetryHTTP`. A 429 or 5xx answer retries with backoff up to `OMEGA_MAX_RETRIES`; other 4xx answers and a cancellation return immediately.
- **Cold load.** An answer that ends with `done_reason: "load"` retries with the same budget. It then becomes a loud stream error, never a silent empty turn.
- **New provider.** Add a `streamX` function and a case in the `Stream` switch in `harness/provider/`.
- **Tool call deltas.** Fragmented tool-call deltas (OpenAI, Anthropic) accumulate by index and flush in order after the stream.
- **Tool results fold.** Consecutive Anthropic `ToolResult`s are one user message. `FakeProvider` scripts deterministic stream events for the tests of the agent loop.
- **Subcommands.** Subcommands are the only entry surface. A module subcommand owns its full argument list and prints its own help (`omega kanban --help`). `omega tools` does the same.
- **Global flags.** `--help`, `-h`, `--version` and `-v` in the arguments of a built-in subcommand print the root help or the root version before dispatch. `agents` and `settings` have a `help` verb. `docs/cli.md` has the rule.
- **No subcommand.** `omega` without a subcommand starts the CLI loop; an unconfigured home runs `omega setup` first. An argument that is not a subcommand is a project path: change to it, then start the loop. A subcommand name wins against a same-named directory.
- **Config order.** `resolveHomePaths` runs after `LoadConfig` and before the store opens.
- **Secrets at runtime.** `/settings` hides `provider.api_key`. It rejects a hot PUT of `provider.api_key` or `server.bind`: `config.yaml` is their only door.
- **Trust unit.** The trust unit is the nearest directory above `cwd` that contains an `AGENTS.md`. Decisions are in `<home>/config/trust.yaml` (`exact` or `parent` levels).
- **Trust overrides.** `--approve` and `--no-approve` are CLI-only overrides; `--no-approve` wins.
- **Untrusted surfaces.** An untrusted surface skips the project context and writes a warning to stderr. The surfaces are the CLI loop, `run`, `serve` and the `/workspace` command.
- **cron file.** omega changes only the `enabled` flag of a job in `crons.yaml`, through `POST /cron/toggle`. All other content is owned by hand. The boot seeds only `crons.yaml.example`.
- **Cron fires.** A fire that arrives while its job runs is skipped and logged, not queued. Different jobs run in parallel. A failed fire keeps its session.
- **Cron delivery.** A deliver target gets only a non-empty final assistant message. Old `cronstate.json` entries are ignored.

## Gate law

These are the operating rules of the review gate. `docs/release-gate.md` has the full contract and the templates.

- **Gate rounds.** A card has a maximum of 3 gate rounds. Do not start a 4th round: stop and card the approach question for the maintainer.
- **Re-review scope.** From round 3, a re-review examines the new diff only: the changed lines against the diff of the last round.
- **Finding tags.** Each finding has one tag at post. `Important` stops the merge. `Nit` does not stop a merge. `Pre-existing` was at the merge-base; it is not the blame of the card author and does not stop a merge.
- **One post per finding.** Do not repeat a finding from an earlier round in a later round. The first post stands until the finding is resolved.
- **Incidents become evals.** Each red that hit a lane once enters the named regression set `scripts/journeys/regression.list` and stays there.
- **Regression runs.** The gate runs `scripts/journeys/run.sh --regression`; the nightly runs the full suite.
- **Recipe or test.** Use a recipe when only the browser sees the behaviour. Use a test when the shape is known at compile time. A deliberately-broken shape must stay red.

## Wide-angle map

| Area | What it is | Docs |
| --- | --- | --- |
| `llm/` | Shared provider infrastructure: streaming client, retry, think-level ladder, image sniffing, wire-shape aliases. It has no provider contract. | `docs/api.md` |
| `agent/` | The loop machinery, its need faces (`agent/seams.go`), the `Plugin` system (`Context`, `MountAllAPI`), the registration surface, events, shared types | `docs/architecture.md` |
| `core/` | Wire types, events, mount machinery, the `Services` registry, message vocabulary, messagetree. No capsule noun (the noun tests); standard library only (`core/importability_test.go`). | `docs/architecture.md` |
| `api/` + `agent/api/` | Shell ring, always on: listener, hostguard, module routes, static embed, themes, and the base endpoints (chat, canvas, settings). Without the capsules, a usable agent with a chat face remains (`agent/api/api_census_test.go`). | `docs/api.md` |
| `harness/` | The extension packages, one `agent.Plugin` each. A capsule is switchable unless it is always on (observability, prompt, notifications). Each capsule registers its own module REST. New extensions go here, not into the shell ring. | `docs/architecture.md`, `harness/README.md` |
| `webui/` | Shell SPA, always on: Nuxt 4 source at the repository root; the embed lane puts the built output into the binary. | `docs/webui.md` |
| `cmd/omega/` | The single-binary entry point: config, home resolution, self-update | `docs/cli.md` |
| `cmd/omega/loop.go` + `setup.go` | The CLI agent loop and the first-run setup wizard | `docs/cli.md` |
| `harness/cron/` | Scheduled prompts (`crons.yaml`, `cron:<name>` sessions) | `docs/cli.md` (`/cron`) |
| `harness/trust/` | Project trust gate (`trust.yaml`, loading of `AGENTS.md`) | `docs/project-trust.md` |
| `docs/` | Documentation for users and workers | start at `docs/architecture.md` |

## Read path

1. `.agents/COMMIT.md` gives the commit convention and the voice. `.agents/REVIEW.md` gives the reviewer law: failure definitions, finding tags and the security lens. `.agents/DESIGN.md` gives the design laws. Workers and reviewers read all three.
2. Read this map for the layer that you change. Then read its entry in `docs/`.

## Update after editing

- **Sync the docs.** A rename of a symbol does not go into `docs/` automatically. When a doc names the symbol, update the doc in the same change.
- **Run tests before done.** Run the applicable tests before you declare the work done.

## Verification

- **Tests are necessary.** Each non-trivial package has a `_test.go` file. Use a test framework only when there is a reason for one.

```bash
go test ./...   # all layer tests
go build ./...  # all packages compile
go vet ./...    # no suspicious constructs
```

- **Binary build.** `./build.sh` runs vet, the tests and the dependency law, then builds the binary with its version stamp. Use it. A bare `go build` makes a binary without the stamp.
- **Webui tests.** `cd webui && npm test` runs the webui test suite.
- **Document checks.** The CI job "Dash law" checks the dashes. `scripts/docs-health.sh` checks the links and the freshness of the documents.
- **No `-count=1` in a gate.** It bypasses the test cache: about 3 minutes against about 25 seconds warm, four to six gate runs per card. The nightly finds flakes; a gate trusts the cache.
- **Bounded waits.** A test that waits for a condition bounds the wait to find a hang, not to check timing. The suite runs packages in parallel. Use the package `testWaitTimeout` (30s); let a separate signal decide the failure.

## Pointers

- `docs/cli.md` - subcommands, flags, home resolution, OMEGA\_\* environment variables
- `docs/api.md` - HTTP routes, `/chat` SSE semantics, provider quirks on the wire
- `docs/webui.md` - webui reference: geometry, tokens, dock, test law, embed lane
- `docs/architecture.md` - layer table and project structure
- `docs/configuration.md` - `config.yaml` settings
- `docs/troubleshooting.md` - known failure modes
- `docs/project-trust.md` - trust gate
- `docs/pipeline.md` - the landing pipeline (merge train)
- `docs/release-gate.md` - the review gate law: rounds, tags, the lens brief, the regression set
- `docs/removing-a-module.md` - the module removal recipe
- `docs/migrating-a-module.md` - the module migration recipe
- `harness/README.md` - guide for extension authors
- `.agents/COMMIT.md` - commit convention and voice
- `.agents/REVIEW.md` - the reviewer law: per-area failure definitions, finding tags, the security lens
- `.agents/DESIGN.md` - the design system: colors, icons, components, composer, accessibility, architecture
- `docs/glossary.md` - the domain vocabulary: one definition for each term; read it before you name anything in code, docs or UI text
- `docs/adr/` - the records of settled decisions: read the applicable ADR before you remove or change a settled mechanism

## Style

- **Markdown links.** Put a bare URL in angle brackets: `<https://example.com>`.
- **No diary in this file.** Do not put diary entries or TODO comments in this file. Keep it factual and contract-focused.
- **A comment earns its line.** Keep a comment only when it prevents a break: an invariant, a non-obvious reason, a hazard, or a contract with another file.
- **Remove these comments.** Remove narration of the next line, text over self-explaining struct fields or yaml keys, section banners and commented-out code. The test: can a competent reader break the code without the comment?
- **No history in source comments.** Do not put card ids (`t_xxxxxxxx`), dates, incident stories or "proven" and "ruling" citations in a source comment. Commit messages, card bodies and the vault log own that record.
- **Machine input is exempt.** `//go:build`, `//go:embed`, shebangs and tool pragmas are not comments in this sense.
- **Comment density.** The target is about 10% of the non-blank lines in the repository, near zero in config code. Measure it with `python3 scripts/comment-census.py`; `--marks` lists forbidden history marks. `docs/release-gate.md` has the full law.
- **No emoji and no long dashes.** Use a plain hyphen (`-`), never an em dash or an en dash. This is a standing rule for public documents (README, CONTRIBUTING, all of `docs/`), and for each agent that changes them.
- **Public API names.** Use descriptive names in public APIs. Short names are acceptable for local variables.
