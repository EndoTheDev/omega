# Configuration

All values can be set in `config.yaml` or overridden by environment
variables. omega looks for its configuration - `config.yaml`, `mcp.yaml`,
`crons.yaml` - in its home: the binary's directory for release-folder
installs, `~/.omega` when the binary lives in a PATH bin directory
(`~/go/bin`, `~/.local/bin`), or `OMEGA_HOME` when set. `memory.md`,
`user.md`, `skills/`, `themes/`, and log files live at the home root;
the databases (`omega.db`, `kanban.db`, plus their SQLite `-wal`/`-shm`
sidecars) live in a `data/` subdirectory of the home (2026-10-20
layout), where the three infrastructure yaml files live in a `config/`
subdirectory (2026-10-18 layout). On first run omega writes the
example configs into `<home>/config/`. **Existing installs keep working
unchanged** - a legacy home-root database is moved (renamed, never
copied) into `data/` automatically on the first boot of the new
version. The working directory is used only
for AGENTS.md project context and tool file operations.

## config.yaml

```yaml
provider:
  model_name: # required - e.g. llama3, gpt-4o, claude-sonnet-4-20250514
  # The row the agent serves, picked by name from the stack below. Empty =
  # no serving provider: the next run fails loudly ("no provider
  # configured"). Every row is free - any name, any count, zero included.
  serving: default
  instances:
    - name: default
      type: ollama # ollama, openai, anthropic, or mock (deterministic, no network - tests and journeys)
      host: http://localhost:11434 # use https://ollama.com for Ollama Cloud
      api_key: # required for Ollama Cloud, OpenAI, and Anthropic
    - name: backup # instance id (lowercase letters, digits, - or _)
      type: openai
      host: https://api.openai.com/v1
      api_key: sk-...
```

> **YAML indentation matters.** The keys under `provider:` must be
> indented 2 spaces. If they are at the root level, omega will not
> find them and report "provider.model_name is required".

**Provider instances.** Every provider is one row of `provider.instances`
(name, type, host, api_key) - the stack is free: any name, any count, and
zero rows is a legal state (no provider configured; the next run fails
loudly). No row name is magic. `provider.serving` names the row the agent
serves - an explicit pick, the same name reference the model slots speak.
Removing (or renaming) the picked row leaves no serving provider; nothing
falls back to another row. `model_name` stays on the `provider:` section -
it is the model the agent serves, not a property of a row. Adding a
provider is adding a row.

Older configs keep loading: the pre-merge flat trio (`provider.type`,
`provider.host`, `provider.api_key`) and the pre-merge top-level
`providers:` map are folded into the instance list in memory, and a config
without a `serving:` key picks the row named `default` when that row exists

- no config breaks on upgrade. Nothing renames or reorders user rows on
  load.

The settings pane maintains the list through the `provider.instances`
editor (rows can be added, renamed, retyped and removed - the serving row
and the last row included; a row's name is the instance id) and picks the
serving row with the `provider.serving` selector. A row's host is free text
the operator owns - whatever it names is the endpoint omega calls, no scheme
forced - and its api key is write-only: a saved key renders only as a mask
(`****`), typing a new value replaces it, and an empty cell keeps the stored
key. A session pinned to an instance that is later removed fails its next
send LOUDLY (400, "not configured") - it never falls back silently to the
default; clearing the pin restores the serving provider. Send a run through
an instance with the `/chat` `provider` field (see [api.md](api.md)). A
provider save re-points the running server on the spot - the list and the
pick are live, no restart.

## The first-start question (sends.yaml)

`omega setup` shows the short list of what omega sends (`whatOmegaSends` in
`cmd/omega/settings.go`) and asks once: is that all right? The question comes
before the provider prompts, because the provider's live model list is the
first thing that sends the API key off this computer. The answer lands in
`<home>/config/sends.yaml`:

    answer: yes
    at: 2026-01-01T00:00:00Z

The file's presence is the record: a home that carries it is not asked again,
whatever the answer. The question sends nothing. The full page is in the
settings pane: What omega sends.

## Module toggles

The opinionated capsules (kanban, cron, delegate, mcp, trust,
notifications, memory, agents, and since the 0.17.3 tier
re-law store, skills, compactor, prompt, tools and terminal) are
toggleable: the webui settings pane's MODULES section flips them, or
you can name them in config.yaml directly:

```yaml
disabled:
  - kanban
  - cron
```

A `disabled:` entry skips that capsule at boot (its routes answer 404).
The always-on tier (server, agent-loop, provider, observability,
notifications and the prompt builder) has no switch: an entry naming one
of those is ignored at boot with one line, so a stale list never fails the
start. The notifications module is plumbing: the settings dock's
Inbox chip, the approval gate and cron read it, and cron cannot
mount without it. The v0.12 `omega.json` sidecar is folded into this key at
boot and deleted; an unknown entry fails the boot naming it.

## The desktop window

`omega desktop` (and a bare `omega` started from a shell or a dock click) honors four
window options, all in one settings section. Three are config keys; the fourth is the OS
autostart registration, which the pane and the tray both flip and neither copies into
config.

```yaml
desktop:
  instances: # the saved connections the status bar lists and switches to
    - name: pi
      url: http://pibtw:8099
  start_minimized: false # launch to the tray: the window is created without a show
  minimize_to_tray: false # the caption's minimize press hides the window
  close_to_tray: true # a close hides the window; off lets the close exit the process
```

An untouched config keeps today's behavior: the window opens on launch, a minimize is the
taskbar's, and a close hides to the tray. `start_minimized` is read once at launch;
`minimize_to_tray` and `close_to_tray` are read at each press, so a settings save applies
at once. Inside an embedded desktop window the pane writes these three to the app's own
`config.yaml` - the file the window was launched from - and reads the registration from
the OS; a browser tab writes the serving server's copy through `PUT /settings`, which a
desktop launched from that home reads at its next launch.

## Reference

| Key                               | Env var                                           | Default                                                 | Description                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| --------------------------------- | ------------------------------------------------- | ------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --- |
| -                                 | `OMEGA_HOME`                                      | Binary directory                                        | Omega home: config, db, skills, modules live here                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `provider.instances`              | `OMEGA_PROVIDER` / `OMEGA_HOST` / `OMEGA_API_KEY` | one `default` row: `ollama` at `http://localhost:11434` | The named provider rows (`name`, `type`, `host`, `api_key`) - the stack is free: any name, any count, zero rows allowed. Types: `ollama`, `openai`, `anthropic`, `mock`. The three env vars re-point the SERVING row's type/host/key (an unpicked stack materializes a `default` row for them); `OMEGA_API_KEY` falls back to `OPENAI_API_KEY` / `ANTHROPIC_API_KEY`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| `provider.serving`                | -                                                 | `default` (the default row)                             | The name of the row the agent serves. Empty = no serving provider (the next run fails loudly with "no provider configured"), never a fallback to another row. A legacy config without this key picks the row named `default` when that row exists. Applies live                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `provider.model_name`             | `OMEGA_MODEL`                                     | (required)                                              | Model name                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `server.port`                     | `OMEGA_PORT`                                      | `8099`                                                  | HTTP listen port                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| `server.bind`                     | -                                                 | `127.0.0.1`                                             | Addresses to listen on (one channel each). Loopback only by default - the API is unauthenticated; extra addresses (e.g. a Tailscale IP) are an explicit opt-in for reverse-proxy routing. An IPv6 literal is written bare (`::1`); omega adds the brackets |     |
| `server.public_hosts`             | -                                                 | `[]`                                                    | Identities the Host/Origin guard answers off the bind (a tunnel/proxy domain). Exact match, no wildcards. A wildcard bind (`0.0.0.0`, `::`) trusts ONLY this list and refuses to start when it is empty - docs/api.md carries the full guard law                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |     |
| `server.run_timeout`              | -                                                 | `1800`                                                  | Wall-clock cap per detached chat run and per cron fire, in seconds. A hung tool call ends the run instead of holding the session's run slot until restart; a chat run takes a change on restart, a cron fire on its next fire (the host pushes its resolved value to the scheduler, so a `--config` path or an exe-dir home is never misread)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |     |
| `server.default_workspace`        | -                                                 | (unset)                                                 | The folder workspace-less sessions run their tools against: shell, files and process root here, `@`-mentions expand from it, and the webui's workspace chip mirrors it. A pinned session workspace wins; a vanished folder degrades to the unset case. Freshly spawned terminal panes start here too (the focused session's pinned root wins, else this knob, else the process cwd)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |     |
| `server.cron_heartbeat_timeout`   | -                                                 | `600`                                                   | The cron console's quiet window, in seconds. A fire in flight reports progress (its heartbeat: the fire's start, every turn event, its deliver and its outcome); a live row whose heartbeat is older than this window paints its dot ORANGE and carries the silence in the tooltip. A flag only - nothing stops, disables, blocks or requeues the fire, and the fire still ends at `server.run_timeout`. The host pushes a change to the scheduler at once (no restart, no next-fire wait)                                                                                                                                                                                                                                                                                                                                                     |     |
| `store.db_path`                   | `OMEGA_DB_PATH`                                   | `<home>/data/omega.db`                                  | Derived session index path. Sessions themselves are JSONL files in `sessions/` beside it (the truth); the database is rebuilt from them on open. Relative defaults resolve to `<home>/data/` and a legacy home-root db is migrated there on boot, sessions included                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| `desktop.instances`               | -                                                 | `[]`                                                    | The saved connections the status bar panel lists and switches to (name + address rows). The desktop window keeps its own copy in its home's config.yaml, hand-editable there; a browser tab edits the serving server's copy                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| `desktop.start_minimized`         | -                                                 | `false`                                                 | Launch the desktop to the tray: the window is created without a show, so a launch is the tray icon alone until a tray click opens it. Read once at launch (applies on the next desktop launch)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| `desktop.minimize_to_tray`        | -                                                 | `false`                                                 | The caption's minimize press hides the window instead of minimizing it to the taskbar; a tray click restores it. Read per press (applies at once)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `desktop.close_to_tray`           | -                                                 | `true`                                                  | A close hides the window and keeps the agent running; off lets the close through and the desktop exits (a spawned agent dies with it). Read per close (applies at once)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `compaction.enabled`              | `OMEGA_COMPACTION_ENABLED`                        | `true`                                                  | Enable context compaction                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| `compaction.threshold`            | `OMEGA_COMPACTION_THRESHOLD`                      | `0.6`                                                   | Fraction of context window that triggers compaction. The pressure signal the growth gate paces: a compact fires only when the context is over this budget, the context grew at least ~50K tokens (or half the budget on a small window) since the last compact, and the compact recovers at least max(5000, 1% of the window) tokens - a session first seen already over budget compacts at once. `/compact` outranks the gate.                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `compaction.context_window`       | `OMEGA_COMPACTION_CONTEXT_WINDOW`                 | `32768`                                                 | Model context window in tokens. Fallback when the provider doesn't auto-discover it (Ollama auto-discovers via `/api/show`)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| `compaction.keep_last`            | `OMEGA_COMPACTION_KEEP_LAST`                      | `10`                                                    | Turns kept word for word at the end of the chat after a compact. A turn is one request and everything the model answered with                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| `compaction.keep_first`           | `OMEGA_COMPACTION_KEEP_FIRST`                    | `3`                                                     | Turns kept word for word at the start of the chat after a compact. The first turns hold the task itself. 0 keeps no start
| `compaction.reserve_tokens`       | `OMEGA_COMPACTION_RESERVE_TOKENS`                 | `16384`                                                 | Tokens reserved for the model response                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| `compaction.max_tool_output`      | `OMEGA_COMPACTION_MAX_TOOL_OUTPUT`                | `32768`                                                 | Maximum bytes of tool output before truncation                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| `skills.dir`                      | `OMEGA_SKILLS_DIR`                                | `<home>/skills`                                         | Skills directory                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| `memory.enabled`                  | `OMEGA_MEMORY_ENABLED`                            | `true`                                                  | Enable persistent memory                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| `memory.user_profile_enabled`     | `OMEGA_USER_PROFILE_ENABLED`                      | `true`                                                  | Enable user profile memory                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `memory.char_limit`               | `OMEGA_MEMORY_CHAR_LIMIT`                         | `2200`                                                  | Max characters for memory entries                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `memory.user_char_limit`          | `OMEGA_USER_CHAR_LIMIT`                           | `2200`                                                  | Max characters for user profile entries                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `memory.file`                     | -                                                 | `<home>/memory.md`                                      | Memory file path                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| `memory.user_file`                | -                                                 | `<home>/user.md`                                        | User profile file path                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| `logging.enabled`                 | `OMEGA_LOGGING_ENABLED`                           | `true`                                                  | Enable operational logging                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `logging.file`                    | `OMEGA_LOGGING_FILE`                              | `<home>/omega.log`                                      | Log file path                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| `http_timeout`                    | `OMEGA_HTTP_TIMEOUT`                              | `300`                                                   | HTTP timeout for provider requests (seconds)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| `max_turns`                       | `OMEGA_MAX_TURNS`                                 | `100`                                                   | Maximum tool-call turns per run (applies live - the next run reads it)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| `shell`                           | -                                                 | `cmd` (Windows) / `sh` (Unix)                           | The shell BOTH shell faces run, per home: the terminal tab's pty and the `shell.run` tool read this one pick, so they always agree. The value is a DETECTED id the settings pane offers: Windows - `cmd`, `powershell`, and `git-bash` when a Git install is found; Unix - `sh`, `bash`, `zsh`, and `fish` when installed, with the login shell (`$SHELL`) offered FIRST as "your login shell" - offered, never applied automatically. Empty = the platform default omega always ran (`cmd` / `sh`). A word this machine cannot run fails the config load (a pick never decays into a different shell). The command language follows the pick: a cmd line is not PowerShell syntax and vice versa. Applies live - a running terminal keeps its shell; the next pane and the next `shell.run` read the pick |
| `soul.md` (a file, not a key)    | -                                                 | `soul.md` in the omega home                               | The agent's own text, read into the prompt at each run. The old key `system_prompt` was removed: a config with text under it fails to load |
| `web.base_url`                    | -                                                 | provider host (trailing `/v1` stripped)                 | Override for the web tools' endpoint host (`web.search` / `web.fetch` ride the provider mirror with the same auth as every other call when unset)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `kanban.db_path`                  | -                                                 | `<home>/data/kanban.db`                                 | Task-board SQLite path; relative defaults resolve against the home like `store.db_path`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `vision_model`                    | `OMEGA_VISION_MODEL`                              | -                                                       | Captioner model for image messages: when the SELECTED main model is vision-capable (the model registry's `vision` capability flag), the pixels go to the main model directly and this knob is not consulted. Otherwise images are described once (persisted, content-addressed) and the main model sees the caption as text. `default` = follow the model the current chat runs (the composer's model chip), resolved per caption call - the word persists as chosen, so a main-model switch carries the aux lane with it (settings key `provider.vision_model`, offered as the picker's first entry). Useful only when that model can see images: the caption hop exists for a blind main model, so `default` on a blind one sends the image there and the run fails on the caption call. Empty = images ride to the main model unchanged (a model that cannot see them fails loudly). Applies on restart |
| `title_model`                     | `OMEGA_TITLE_MODEL`                               | -                                                       | Cheap model for session-title generation (provisional + final). Empty = the main model. `default` = the model the current chat runs, resolved per title call (settings key `provider.title_model`, offered as the picker's `default` entry). Applies on restart                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `compaction_model`                | -                                                 | the session model                                       | Model the compaction summarizer consults (settings key `provider.compaction_model`). `instance:model` routes the consult through a named provider instance. Empty or `default` = the session provider model, resolved per consult (the picker offers `default`). Applies live                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| `summarizer_model`                | -                                                 | the session model                                       | Model the hygiene summarizer consults (settings key `provider.summarizer_model`). `instance:model` routes the consult through a named provider instance. Empty or `default` = the session provider model, resolved per sweep (the picker offers `default`). Applies live - the next sweep consults it                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| `skills_model`                    | -                                                 | the session model                                       | Model the weekly skills curator consults for merge/distill proposals (settings key `provider.skills_model`). `instance:model` routes the consult through a named provider instance. Empty or `default` = the session provider model, resolved per consult (the picker offers `default`). Applies live - the next curator action consults it                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| `approvals_model`                 | -                                                 | -                                                       | Decision model the smart approval gate consults (settings key `provider.approvals_model`; full story in [approvals.md](approvals.md)). Empty = fail-closed (every gated command escalates). Applies live. NO `default` entry: an approval decision is a deliberate choice, not an inherited one                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `disabled`                        | -                                                 | (empty)                                                 | Toggleable capsules to keep off (e.g. `- kanban`). The webui MODULES pane writes the same key; an unknown name fails the boot. Legacy `omega.json` sidecars fold into this key on first boot and are deleted                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| `tool_descriptions`               | -                                                 | (empty)                                                 | Per-tool description overrides for this agent's manifest: tool name -> replacement text. Unmapped tools keep the text their capsule registered, and a name the run never carries is dropped. Rides the agent definition layer like every sibling field, so a secondary agent's `config/config.yaml` shapes that agent only; `PUT /agents/{name}` writes the same key. See [Tool description overrides](#tool-description-overrides)                                                                                                                                                                                                                                                                    |
| `mode`                            | -                                                 | `normal`                                                | The agent mode: `normal` (many tools) or `one-tool` (the shell tool family alone, plus the generated command-line skills). The field lives on the agent definition layer; an agent without it is normal. See [Agent modes and feature switches](#agent-modes-and-feature-switches)                                                                                                                                                                                                                                                                                                                                                                                            |
| `acting_mode`                     | -                                                 | `act`                                                   | The agent's mode of acting: `act` (acts; the approval check guards as today), `explain-only` (answers in words, only read-only tools may run) or `dry-run` (shows the plan; nothing runs until the operator starts it, then the approval check guards each step). A second field beside `mode`, never an overload of it; absent means `act`, so every existing agent keeps its behaviour. See [Modes of acting](#modes-of-acting)                                                                                                                                                                                                                                    |
| `switches`                        | -                                                 | (empty)                                                 | Per-feature switches block: feature name -> `true`/`false`. Absent means on unless a stronger level (the settings file's `disabled.features` / `disabled.modules`) says off. One entry per name in `appFeatures`; an unknown feature name is refused on write. See [Agent modes and feature switches](#agent-modes-and-feature-switches)                                                                                                                                                                                                                                                                                                                                   |
| `agents.wake_turn_budget`         | -                                                 | `0`                                                     | Per-wake turn budget a wake agent's spawned loop gets (mapped onto `OMEGA_MAX_TURNS` in the child). 0 = the config's own `max_turns` (ruling 17: the ONLY budget - no daily cap, no wallet)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `agents.wake_timeout_seconds`     | -                                                 | `1800`                                                  | Wall-clock fence per wake subprocess: a wedged wake is killed, never queued (crash isolation ruling 9)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| `sessions.retention_days`         | -                                                 | `90`                                                    | The hygiene job deletes sessions inactive longer than this many days (pinned sessions are exempt). 0 = never prune. Applies live - the section rides the same hot-apply push as `summarizer_model`.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| `sessions.summarize_after_hours`  | -                                                 | `24`                                                    | Settled sessions without a summary get an LLM-written one (one short paragraph, searchable) once idle at least this many hours. 0 = the default. Applies on restart                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |

## Tool description overrides

A tool's description is the text the model reads when it decides whether to call
that tool, and the manifest is whatever each capsule registered. `tool_descriptions`
rewrites that text per agent, from config and from the agent itself:

```yaml
tool_descriptions:
  files.read: "Read one file's body. Prefer this over shell.run for reading."
```

- **The manifest only.** An override replaces the description string in the `tools[]`
  block and in the prompt's Tools section. Tool names and parameter schemas are not
  editable here.
- **Per agent, one layer.** The key rides the agent definition layer: the home
  `config/config.yaml` shapes the default agent, `agents/<name>/config/config.yaml`
  shapes that agent only - the layer's entries overlay the home map one tool name at a
  time, so a key the layer does not name stays inherited from the home config
  (`PUT /agents/{name}` writes it with the other agent fields). `unset:
  ["tool_descriptions"]` clears the block; `unset: ["tool_descriptions.<tool>"]` removes
  one entry.
- **Unmapped tools keep their registered text**, and an override naming a tool the run
  never carries is dropped - the manifest never gains a row from config.
- **The map is edited from outside a run.** The agent carries no rewrite tool, so a run
  cannot re-word its own manifest. A hand edit or `PUT /agents/{name}` lands on disk and
  reaches the manifest the next time that agent starts: a spawned agent (a wake, a
  delegate child, `omega run`) reads the layer on its next start, and a serving process
  picks a hand edit up at its next restart (a run's `tools[]` block is computed once, so
  the running turn keeps the text it started with).
  For the default agent the edit lands in the home `config/config.yaml`; the agents
  surface keeps that file read-only, so a webui edit there is the hand-edit door only.

## Agent modes and feature switches

An agent runs in one of two modes, set by `mode` in the agent definition layer
(the home `config/config.yaml` for the default agent, `agents/<name>/config/config.yaml`
for a secondary agent):

- `normal` (the default when the field is absent): the run's tool list is the one
  the agent's tool selection produces today.
- `one-tool`: the run offers exactly the shell tool family (`shell.run`,
  `shell.list`, `shell.read`, `shell.kill`) plus the `view` tool, whatever the agent's
  tool selection says. The mode cut happens on the finished tool set after the deny and
  gate cuts, so the prompt and the wire see the same list. `view` opens an image, a PDF
  or a video for the model and answers one line when the selected model cannot take the
  file's kind.

The mode is snapshotted per chat: a new session records the mode its agent had at
creation, a run against an existing session uses the chat's recorded mode, and a
run with no session uses the agent's current mode. Changing the agent's mode later
never rewrites an existing chat.

Skills marked `author: generated` in their SKILL.md frontmatter are command-line
skills. In `one-tool` mode they load even when the agent's skills allowlist is
empty or does not name them; in `normal` mode they are off for the run. Ordinary
skills keep following the allowlist rules in both modes.

## Modes of acting

`acting_mode` in the agent definition layer says how much an agent may do on its
own. It is a second field beside `mode` (the tool-set shape) and never an overload
of it: the two settings resolve independently.

- `act` (the default when the field is absent): the agent acts, and the approval
  check guards every tool call as it does today. Every existing agent and every
  new agent starts here.
- `explain-only`: the agent answers in words. Only tools that declare themselves
  read-only (file reads, search, the view tool, shell log reads, web reads, the
  board/session/skill/delegate read verbs) stay on the wire. A call that would
  change something never runs and answers with the reason, and the agent is told
  to say so when it cannot act.
- `dry-run`: the agent shows its plan and the commands it would run. Nothing
  runs: the run's plan is held behind one plan card, and the operator starts
  it with one click (approve). After that click every step of the run goes
  through the approval check of today; a later batch in the same run raises no
  second card. The latch is per run, not per chat: a run that yields to a
  background dispatch re-enters as a fresh run and asks for its plan once more.
  Deny, typed guidance, expiry, skip, a
  scheduled or delegated run, and an unmounted or switched-off approval gate all
  leave the plan unstarted and nothing runs (fail-closed).

The agent form in the webui shows the acting mode beside the one-tool switch
(`harness/agents/ui/AgentsPanel.vue`). The left bar shows the agent's mode in one
word beside its name (`harness/store/ui/AgentChatList.vue`): `act`,
`explain-only` or `dry-run`. A secondary agent never inherits the main agent's
acting mode: an absent key is `act`. The field is separate from a chat's recorded
`mode` snapshot - the acting mode is a property of the agent, not of one chat.

### Feature switches

Each agent can switch features on or off one by one in the `switches` block (one
entry per name in the command table's feature list). Three levels resolve a
feature from strongest to weakest:

1. the settings file: `disabled.features` (or `disabled.modules` for a capsule
   feature) switches the feature off for every agent;
2. the agent's own `switches` block;
3. the single tools: `disabled.tools` switches a feature off when every tool it
   owns is disabled.

The strongest level that names the feature decides, so a lower level never
overrides a higher one. A feature that is off has no available command: `omega
<command>` refuses before the handler runs with a non-zero exit, `omega --help`
omits it, and a capsule whose feature is off refuses its server routes. A mode or
a feature switch only hides a feature; the safety boundary stays the workspace
boundary and trust.

## The system prompt

The prompt is built per run, never stored. Its parts, in order: the posture line,
the Project Context (trust-gated AGENTS.md files), the agent's own text from
`soul.md` in the omega home, read at each run, then the capsule sections in seat
order: the user profile, the memory, the Environment block, the tools and the
skills.
config.yaml is its only editor for the other parts: there is no in-agent dump of the assembled prompt.

## Session hygiene

The hygiene pass (a cron job's agent turn calling the
`sessions.hygiene` tool, one job definition in `crons.yaml.example`,
seeded `enabled: false`) is the end-of-life service for the session
store: it summarizes settled sessions that lack a summary (one LLM call
per session, at most 5 per pass - the backlog clears across runs),
deletes sessions past `sessions.retention_days` (by last activity,
pinned exempt, children cascade), and reclaims disk: a WAL
`TRUNCATE` checkpoint plus the incremental auto-vacuum conversion on
the first pass. Session summaries ride the unified search
(`/sessions/search`, the `summary` hit class alongside label and
content) and the session list payload. The pass's counts and the
resulting db + WAL file sizes surface in insights. The compactor is a
different organ - in-context compaction is untouched.

## Wake agents

Module capsules own their config sections; the agents capsule's
knobs sit in the reference table above. The rest of the shape is
file-based, not config: agent homes live at `<home>/agents/<name>/`
(folder presence is registration - there is no registry file), each
holding its own `config/` (a config.yaml layer over the home config
plus that agent's own `crons.yaml` - the agent has no tool
that touches it, ruling 15; only the webui toggle writes the per-job
`enabled:` flag (POST /cron/toggle), `data/` (its own session, notification,
board, and evidence-ledger stores), `skills/`, `soul.md`, `user.md`,
`memory.md`, and `<name>.log`. The layer is the agent's DEFINITION: a
provider INSTANCE reference (never a secret), an enabled-capsule list
that starts empty, an explicit skills allowlist, and the per-tool
description overrides (`tool_descriptions`, see the section above) - see
`docs/architecture.md` and `docs/api.md` (`PUT /agents/{name}`) for the
laws. The subset law binds both lists at write time: a capsule the host
switched off, and a skill the host's `disabled.skills` fold switched
off, are both refused loudly rather than accepted and dropped at wake.
A folder agent with no own soul.md, user.md or memory.md reads main's
file at each read, with no copy and no switch; an empty own file is its
own, and the agent reads it as empty on purpose. Each file is cut on
read at its limit (soul 2200, memory 2200, user 2200, policy 4400).
Creating an agent "from" another copies that home whole (config
directory, skills, persona files, every store in `data/`) - see
`docs/api.md`; clone-then-delete is the rename path, so the copy must
not leave schedules or stores behind. Data isolation re-points an
unset store at the agent's
own `data/omega.db`; an env-set `OMEGA_DB_PATH` is caller intent and is
never re-pointed (the delegate child's store pin, see `docs/cli.md`
`omega run --session`). Schedules ride the cron module's WHEN; the wake
subprocess and the report shape live in the agents module. The
webui roster pane + detail strip (ruling 18) ride the module's REST
face: `GET /agents/roster`, `GET|POST /agents/{name}/chat`,
`GET /agents/{name}/evidence`, `POST /agents/{name}/sleep`,
`POST /agents/wake` (create a wake home).

## Cron jobs (crons.yaml)

`<home>/config/crons.yaml` holds the scheduled jobs; an agent home
carries its own copy in `agents/<name>/config/`. Every job runs its
prompt as a full agent turn in a session labeled `cron:<name>`.

| Field      | Meaning                                                                                                                                  |
| ---------- | ---------------------------------------------------------------------------------------------------------------------------------------- |
| `name`     | required, unique, `[a-z0-9-]`                                                                                                            |
| `kind`     | `cron` (default) or `interval`                                                                                                           |
| `schedule` | required iff kind `cron` - the 5-field cron grammar (minute hour day month weekday), server-local time; no seconds, no `@descriptors`    |
| `minutes`  | required iff kind `interval` - integer >= 1; the job fires every N minutes on the minute grid                                            |
| `agent`    | optional - the agent home the fire runs under                                                                                            |
| `model`    | optional - the provider model for this fire                                                                                              |
| `prompt`   | required, the user message the run sends                                                                                                 |
| `skills`   | optional list of skill names - their bodies ride the fire prompt ahead of the prompt (main-home jobs only; agent homes reject the field) |
| `deliver`  | `new-session` (default) \| `continuous-agent` \| `append-to-file`                                                                        |
| `file`     | the append-to-file target (home-relative); empty = the journal naming                                                                    |
| `enabled`  | default true                                                                                                                             |

**The defaulting law**: an empty `agent` runs the fire
under the default agent; an empty `model` uses the session's provider
model. Empty = inherit, never an error. A bad agent name is a clear
fire-time error in the job log - the scheduler keeps standing.

**The inheritance chain** is that law read as two links,
and the Cron tab's editor shows where each value comes from: an empty
`agent` inherits the main agent, an empty `model` inherits the model of
the agent the fire runs under (a wake child's own config layer answers
first, and a layer that names no model inherits the main agent's, the
model this omega runs). The editor marks an inherited field with an
`inherited` chip plus the source link, and never writes the resolved
value back into the file - an absent field is the inherit, so the chain
keeps following the main agent. Two write-face rules fall out of it:
an authored `agent: default` is written as an absent field (it means
exactly what the absence means), and a `continuous-agent` job with no
`agent` is refused at save with the reason - the main agent is the
daemon and never wakes as a subprocess, so that job would persist and
never fire.

Deliver targets: `new-session` is a fresh session (the default);
`continuous-agent` is a wake through the event spine into an agent's
existing canonical chat (set `agent: <name>`); `append-to-file`
appends the run's final message to `file`. Legacy values
(`none`, `journal`, `memory`) still parse but are deprecated.

omega runs the scheduler at serve; jobs hot-reload from the file.
The webui Cron tab edits every field through `POST /cron/save` +
`/cron/delete` (schema-validated upserts) and the row toggle via
`POST /cron/toggle`, which writes only the per-job `enabled:` flag
(one click).
An agent-home wake job is refused by the editor (the cross-home law);
the refusal reads the row's `agent_owned` mark, so a main-home job
that authors its own `agent:` stays editable.
The create dialog refuses a name the main home already uses (edit the
row to change it); the edit row keeps the in-place replace.
omega can propose jobs in conversation but never writes the file
itself.

**Last status**: every fire records its outcome
(`ok` / `error` with the capped message) into `cronstate.json`, keyed
on the same `<agent>/<name>` state keys. The GET `/cron/jobs` rows, the
Cron tab and the `/cron` table carry `status`, `last` (the completion
wall clock, RFC3339) and `status_note`; the record survives restarts.
A never-fired job carries no status. A pinned skill the skills capsule
cannot read is a fire-time error - no run on a half-set table, the
scheduler keeps standing.

**Run records**: the same write lands the fire's own record under
`runs` - its start and finish stamps, status, manual mark and the run's
final message, capped at the last 8 KiB. The ring keeps the 20 most
recent fires per job (newest first) and drops a removed job's records
with the rest of its state. The console's run rows read them through
GET `/cron/runs` + `/cron/run`; nothing else writes the file.

**The quiet mark**: a fire in flight reports progress (its heartbeat
advances at the fire's start, on every event its turn streams, at its
deliver and at its outcome). A live row whose heartbeat is older than
`server.cron_heartbeat_timeout` (default 600s) carries `heartbeat` +
`heartbeat_timeout` and paints its console dot ORANGE, the silence in
the tooltip. The flag is advisory: nothing stops, disables or blocks the
fire for it, and a fire that never reports again still ends at
`server.run_timeout`.

## The trust module

`trust` is ONE module with three parts: the per-folder gate (`trust.yaml`),
the approval guard and the verdict cards. `disabled: [trust]` turns all
three off - no AGENTS.md context, no approval check, no verdict card, and
the shell family leaves the wire. The config section:

```yaml
trust:
  levels_file: ""        # the per-folder level store; empty = the home's trust.yaml
  approval:
    mode: manual
    smart_policy: ""
    monitor: log-only
    judge_fail_closed: false
  verdict:
    timeout_s: 1200
```

A top-level `approvals:` or `verdicts:` section is retired and fails the
load with a message naming the new key (the same law as
`http_channel:` -> `server:`).

The approval guard (ship-dark default `manual`) takes four knobs (full
story: [approvals.md](approvals.md)); the decision model rides the
provider settings (the `approvals_model` slot, above):

| Key                             | Default    | Meaning                                                                                                                    |
| ------------------------------- | ---------- | -------------------------------------------------------------------------------------------------------------------------- |
| `trust.approval.mode`           | `manual`   | `off` \| `manual` \| `smart`. Empty = manual                                                                               |
| `trust.approval.policy_file`     | `policy.md` | The file in the omega home that holds the operator policy text the reviewer reads (never command text) |
| `trust.approval.policy_char_limit` | `4400`      | The most characters of the policy file the reviewer reads. The text is cut at the limit. Env: `OMEGA_POLICY_CHAR_LIMIT` |
| `trust.approval.monitor`        | `log-only` | `log-only` \| `enforce`. The request-only detector set's rollout: log-only records WOULD-BLOCK and never blocks (the soak) |
| `trust.approval.judge_fail_closed` | `false` | The evidence-only judge unreachable: `false` fails open (the human still decides), `true` refuses the call                 |

The verdict cards' auto-verdict timer caps the wait: on expiry the card
settles with the safe answer (deny / no pick) and the run is told it
expired. One knob, in the settings pane's `trust` page:

| Key                        | Default | Meaning                                                                                                                                                                                                                  |
| -------------------------- | ------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `trust.verdict.timeout_s`  | `1200`  | Seconds a card waits before it auto-expires. `0` = NO TIMER: the card never fires on its own, it waits for a human - a first-class value, not a fallback. Applies live; a card already pending keeps its issued deadline |

A per-card `timeout_s` (the `verdict.request` tool argument) still
overrides the knob for that one card, whatever the config says.

## The shell registry

There is ONE shell domain: `shell.run` starts a
command DETACHED under the shell registry (the machinery the retired
process capsule was built on), so a call that runs past the loop's
inline budget converts to a pending call and the child keeps running -
it survives the turn, and it survives an omega restart. There are no
modes and no background flag: everything is `shell.run`.

Addressing is by id, and `shell.list` is the list that makes ids cheap:

| Verb         | What it answers                                                    |
| ------------ | ------------------------------------------------------------------ |
| `shell.run`  | Start a command (optional `dir`); its output returns as the result |
| `shell.list` | Running shells: id, command, age, log path                         |
| `shell.read` | Tail one shell's log by id - live, and after it exits              |
| `shell.kill` | Stop one shell by id: SIGTERM, then SIGKILL after the grace        |

A forever-server is just a call that never settles - permanently
pending, listed, readable, killable. Anything that finishes in the
inline window returns inline with zero overhead.

State: `<home>/data/process.json`; log: one readable log file per shell
at `<home>/logs/process/`, named from the command and the start time
(`<date>_<time>.<ms>-<command-slug>-<seq>.log`); the shell `id` stays
the addressing key. The state keeps its historical name; a pid gone at
boot = exited.

Log retention (stated loud): the log SURVIVES the
shell - `shell.read` works after the kill or the exit (the post-mortem
path, the main reason to read a log). A finished log is trimmed to
`process.log_max_bytes` once at exit (the TAIL is kept - read serves
the tail). Re-using an exited id rotates the old log to
`<old-log>.log.1` (one generation back) and starts a fresh file. An
exited entry and its logs are dropped automatically a week after the
shell finished; the sweep runs at most once a day on tool use (no
background goroutine at mount) - it is the registry's only GC (there is
no removal verb; deleting a cron is not vocabulary a tool needs).

A background command wakes its chat when it ends: a command whose
`shell.run` call outlived its turn (or was cut short while the command
kept running) re-enters its chat as one wake message carrying the last
20 lines of its log, its exit code and the log path.

Two config.yaml knobs (absent section = the defaults; `0` or unset
means the DEFAULT, never "disabled" - the same zero semantics as
`compaction.context_window: 0 = auto`). The section keeps its historical
name `process:` because it is the shell registry's knob row:

| Key                          | Default   | Meaning                                                                   |
| ---------------------------- | --------- | ------------------------------------------------------------------------- |
| `process.log_max_bytes`      | `5242880` | Size cap for one finished log (5 MB), enforced at exit - the tail is kept |
| `process.kill_grace_seconds` | `10`      | How long a SIGTERM kill waits before escalating to SIGKILL                |

## Providers

| Provider       | Type        | Requires      | Default Host                   |
| -------------- | ----------- | ------------- | ------------------------------ |
| Ollama (local) | `ollama`    | Local install | `http://localhost:11434`       |
| Ollama Cloud   | `ollama`    | API key       | `https://ollama.com`           |
| OpenAI         | `openai`    | API key       | `https://api.openai.com/v1`    |
| Anthropic      | `anthropic` | API key       | `https://api.anthropic.com/v1` |

Ollama supports three connection modes:

- **Local** - Default. Set `host: http://localhost:11434`, leave
  `api_key` empty.
- **Cloud via local proxy** - Keep `host` as localhost. Your local
  Ollama instance handles cloud auth transparently (e.g.
  `ollama run gpt-oss:120b-cloud`).
- **Cloud direct** - Set `host: https://ollama.com` and
  `api_key: <your-key>`. omega sends a Bearer token in the
  Authorization header.

Provider rows (`provider.instances`) and the serving pick (`provider.serving`),
like the model slots, apply live: a settings save re-points the running
provider, the captioner and the title lane on the spot. Per-run model changes ride
the webui: the composer's model chip and each `/chat` request's
`model` field build a provider copy for that run - the running
sessions never share model state (see [api.md](api.md)).
