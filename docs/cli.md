# CLI Reference

`omega` is a single binary. One global help covers all subcommands
(`omega --help`); per-subcommand help appears as the subcommands gain
flags. Everything below is generated from the parser in `cmd/omega` -
if a flag is not in the code, it is not in this document.

## Usage

```txt
omega                 start the CLI agent loop (first run: walks you through setup)
omega <path>          start the loop in <path> (chdir first)
omega chat            explicit alias for the CLI loop
omega setup           the first-run wizard: provider, model, api key; writes config.yaml
omega run <prompt>    run one prompt to stdout
omega run <task> <agent> [<id>]     run one task as a named agent; the helper chat id continues it
omega run --session <id> <prompt>   run bound to an existing session (the wake contract)
omega serve           start the HTTP server (SSE streaming)
omega export <id|label> [output]   export a session as JSONL
omega insights [--days N]          session usage analytics (default: 30 days)
omega agents                       list registered agents; `omega agents create <name>` scaffolds one
omega tools                        list wire tools; `omega tools disable <name>` takes one off the model
omega settings [get [<key>]]       config knobs: all, or one dotted key
omega settings set <key> <value>   write one knob (the webui's own validation)
omega update              report N versions behind + prompt y/N
omega update --yes        install the latest stable without a prompt
omega update --rollback   restore the store snapshot, swap back to omega.bak + health-verify
omega rollback            alias for omega update --rollback
omega health          check the server at the configured port
omega doctor          check what omega needs and say what is missing, with the way to fix it
omega ps              list everything omega runs: background shells, helper agents, scheduled jobs
omega stop <id>       stop one running item by id (omega ps lists the ids)
omega kanban          the task board registry (see: omega kanban --help)
omega crons           scheduled prompts: list, add, edit, delete (see: omega crons --help)
omega skills          the skills registry: list, read, write, delete (see: omega skills --help)
omega mcp            MCP server entries: list, add, edit, delete (see: omega mcp --help)
```

## Subcommands

Module-owned subcommands (v0.12 phase D): the dispatch table is the
mount registry. A capsule registers its own name + handler at mount,
parses its own argv (including its own `--help`), and the global
`omega --help` lists module subcommands by registry introspection.
Deleting a module removes its registration: the subcommand vanishes
from `omega --help` and an argument that matches nothing falls back to
the project-path behavior.

### `omega` / `omega chat` (the CLI agent loop)

No argument, `chat`, or a non-subcommand argument launches the CLI
agent loop - plain readline in, streaming ANSI out, `ollama run`
mental model. The loop never owns the screen (no alt-screen, no panes,
no mouse); anything screen-shaped is the webui's job. A non-subcommand
first argument is treated as a project path: omega chdirs there first,
so project context (AGENTS.md walk) and file tools resolve relative to
that directory.

```bash
omega                       # loop in the current directory
omega ~/dev/omega           # loop rooted at a project
```

The setup gate is the law: with no config, serve and run refuse and
bare `omega` runs the setup wizard first. Loop commands: `/exit`,
`/help`, `/session [id|new]`, `/workspace [dir]`, plus every mounted
module command (`/logs`, `/verdict`, `/cron`, ...) and a `"""`
multiline input block. On exit the loop prints the webui URL - the
browser is the app; the loop is the fallback.

### `omega serve`

Loads config, wires the extensions, starts all mounted channels (HTTP,
etc.) and the cron runner until SIGINT/SIGTERM. Config file changes are
polled every 5 s and non-disruptive knobs (http timeout, compaction)
hot-apply without restart.

```bash
omega serve --config ~/.omega/config/config.yaml
```

The HTTP channel serves the embedded webui at `/` plus the JSON/SSE API
([api.md](api.md)) on `server.port` (default 8099).

### `omega desktop`

A Wails v3 window over the home's agent. The desktop is a CLIENT: it guarantees one
instance exists and connects to it - it never runs a second core on the home. The
desktop app ships for Windows and macOS (arm64 and amd64). Linux releases carry one
cgo-free binary: it serves the webui, and the linux window is a from-source build
(`go build -tags "desktop,gtk3"`).

```bash
omega desktop                     # connect, starting the agent when none answers
omega desktop --headless-health   # boot, print /health, shut down, exit 0/1
```

- Boot: probe `/health` on `server.port`. A live instance means the window loads its
  own origin - nothing restarts. Nothing answering means `omega serve` is spawned from
  the same binary and tied to the desktop's lifetime (no PATH lookup, no second
  executable), and the window waits a bounded 15 s for `/health`. A port another
  process holds is named in a dialog and the launch exits 1: no silent "not ready"
  loop, no fallback port.
- Lifetime follows ownership. A server this launch started dies with the desktop
  process - tray Quit, a crash, a hard kill: on Windows one Job Object carries
  kill-on-close; on linux the server leads its own session and receives one SIGTERM to
  the group, so the next launch starts a fresh one; on macOS, which has no job object, the
  agent leads its own session and the app's shutdown path signals that process group, so
  quitting omega stops it - a hard kill (`kill -9`) cannot, and the next launch then finds
  the agent alive and connects to it like any other running instance. A server the launch
  found running is connected to and never touched. Closing the window hides it to the tray
  by default (`desktop.close_to_tray`, on) so a running turn survives; with that key off
  the close goes through and the desktop exits. `desktop.minimize_to_tray` routes the
  caption's minimize press through the same hide (a tray click restores the window) instead
  of the OS minimize, and `desktop.start_minimized` makes the launch a tray icon
  alone: the window is created without a show and never draws. The four window options
  - start with system, start minimized, minimize to tray, close to tray - sit in one
    settings section; inside the window the desktop answers them from its own
    config.yaml, and the tray keeps its row ("Start with Windows" / "Start at login",
    which Wails registers as the Run key on Windows and a login item on macOS). A boot
    launch arrives as `omega desktop`.
- A second launch focuses the running window (one instance lock) and starts nothing.
- The tray's toasts follow the window: the notice consumer subscribes to the ACTIVE
  instance's push channel (`/ws`, see [api.md](api.md)), so a saved remote's notes
  ("a card landed", a finished cron, a chat) surface in native toasts exactly like the
  home's. A connection switch re-dials within a second, and a remote that goes down and
  comes back reconnects on its own - the tray never needs an app restart.
- Window chrome: Windows and linux open frameless with omega's own header as the title
  bar (the page publishes its caption regions, the backend does the hit test). macOS keeps
  AppKit's title bar - the SPA sets no Wails drag marker, so a frameless mac window could
  not be moved - and the caption cells in the header name their actions to the shell as
  they do on Windows. Both windows floor at 340x480.
- Release asset: `omega-vX.Y.Z-windows_amd64.zip`. Every tag ships that one Windows
  archive: the GUI-subsystem `omega.exe` (the app on a double-click, the CLI in a
  terminal) plus `install.ps1`, which copies to `%LOCALAPPDATA%\Programs\omega`, adds a
  Start Menu shortcut that runs `omega desktop`, and writes the HKCU uninstall entry;
  `uninstall.ps1` removes all three. The archive is copy-booted before publish: the
  installed exe answers `--version` and serves a copy of a seeded home through
  `--headless-health`, or the release is not shipped ([pipeline.md](pipeline.md)).
- macOS asset: `omega-vX.Y.Z-desktop-darwin-<arm64|amd64>.zip` carries a real `omega.app`
  (`Contents/MacOS/omega`, `Info.plist` with `dev.omega.desktop` as the bundle id,
  `Resources/icon.icns`), plus `install.txt`, `uninstall.sh` and the example configs.
  Apple Silicon takes the `arm64` asset, Intel Macs the `amd64` one. The bundle's own
  executable is copy-booted against a seeded home through `--headless-health` on the
  release runner before publish.
- macOS first launch: the app is UNSIGNED - there is no Apple developer account behind
  it and nothing is codesigned or notarized - so Gatekeeper blocks a plain double-click
  the first time. In Finder, right-click `omega.app`, choose Open, then Open in the
  dialog. Every later launch is a normal double-click. If that dialog offers only
  Cancel, clear the download quarantine once:
  `xattr -dr com.apple.quarantine /Applications/omega.app`. `install.txt` in the archive
  carries the same steps; `uninstall.sh` removes the app and the login item.
- The Windows exe links GUI-subsystem, so a shell double-click never paints a console.
  On startup `omega` attaches to its launcher's console: success means a terminal
  launch and the CLI loop keeps running in that terminal; failure means a shell launch
  (Explorer, a file manager) and a bare `omega` opens this window instead. Every
  argument launch is untouched - no script or service can land in a GUI. A scheduled
  task or service that runs bare `omega` with no parent console also fails the attach
  and opens the window; give automation an argument (`omega serve`, `omega run`) to
  keep it on the CLI. One image serves both faces since 0.19.6: the console twin the
  release used to ship (`omega.com`, what PATHEXT resolved the typed word to) is
  retired, and an install that still carries one loses it on the next `omega update` or
  `install.ps1`. cmd.exe and PowerShell do not wait for a GUI-subsystem child, so a
  typed `omega` prints in place but the prompt returns before the loop exits - a script
  that needs the exit code runs `start /wait omega ...` from cmd.exe or
  `Start-Process -Wait` from PowerShell, and bash/git-bash wait as usual.
- On linux and macOS the discriminator is stdin: a terminal launch has a character device
  behind it and keeps the CLI loop; a launcher start (the app menu, `omega.desktop`, a
  Finder or Dock launch) has none and a bare `omega` opens the window. A service or cron
  start reads as a launcher too, so give automation an argument (`omega serve`, `omega
run`).
- No `config.yaml`: the launch spawns `omega setup` in a new console (Windows), in a
  terminal emulator (linux, `$TERMINAL` first) or in Terminal via osascript (macOS, with
  an alert naming `omega setup` if Terminal automation is refused) and exits 0. With no
  terminal emulator to spawn, the linux launch says so and exits 1.
- `--headless-health` is the release-gate surface: it boots the runtime in-process,
  prints the `/health` body, shuts down, and exits 0 (exit 1 when the boot is not
  healthy within 15 s). It carries no window, so it runs on every platform.

### `omega run`

One prompt, final response to stdout. Takes `--append-system-prompt`
(repeatable), image file paths (attached to the message), and the
global `--config`/trust flags. A run with no prompt argument is an
error.

```bash
omega run "explain the build failure in build.log"
omega run --append-system-prompt "Be terse." --append-system-prompt "Cite files." "what changed"
omega run fix this @docs/cli.md    # file args ride along as context/images
```

Exit code is 1 and `omega: agent: <error>` prints to stderr when the
run ends with an error event.

#### Helper runs: `omega run <task> <agent> [<id>]`

A trailing word that names a configured agent (`omega agents list`) runs the
prompt as that agent. An agent run is a helper: it is a saved chat, and the
answer returns that chat's session id.

The first run, `omega run <task> <agent>`, creates a session for the helper in
the agent's own store (`agents/<name>/data/omega.db`, bound to the agent and
listed in its chat list) and persists every finished message through a
TurnSink - its steps included - like any saved chat. The answer carries the
session id: `[omega] session <id>` on stderr beside the
`[omega] running as agent <agent>` line, and the `session` field of the
`--json` record. stdout stays the answer alone.

```bash
omega run "summarize the open cards" scout                # a new helper chat; prints its id
omega run "what did you find in card 12?" scout 9f2c...   # follow up on that chat
omega run --json "summarize the open cards" scout         # {"session": "<id>", ...}
```

A follow-up puts the session id after the agent: `omega run <task> <agent>
<id>`. The run loads the saved chat (its compact blocks included), answers
with everything the helper knew before, and appends the new turn to the same
session. The id may point at any existing session the agent's store holds; a
typo'd id errors rather than starting a new chat. The agent of the id form is
read before the id, so a word behind a named agent is that id - never prompt
text run on the home agent. `--session <id>` keeps its own contract: it binds
an existing session and persists the run, without loading the chat's history.

A helper is kept until its chat is deleted: there is no helper timer. The
session survives a restart, and an unfinished helper run (the process died
mid tool call) continues on the next follow-up: the call the saved wire left
unanswered lands the interrupted result the chat's boot sweep uses, and the
turn carries on.

The store module is the helper's chat. With the store module switched off,
`omega run <task> <agent>` refuses before anything runs and names the switch.

`--session <id>` binds the run to an EXISTING session: the run persists
every finished message through a TurnSink - input included, provider-
correct order - instead of printing and dropping. A typo'd id errors
rather than forking a new session. Inside a `continuous-agent` wake the
run's closing message is shaped before it lands: an unbacked or
contradicted claim sentence strips, a verified one gains its evidence
ledger citation (a claim over a URL is backed by the run's own ok
fetch of that URL; the verifier's cheap check stays the file stat),
and the runtime evidence tail closes the report. Any
run outside a wake child persists through the sink untouched.

A `--session` run spawned by `delegate.task` also carries `OMEGA_DB_PATH`
pointing at the CALLER's store. The child runs as an agent profile, and
the agent layer's data isolation would otherwise open that agent's own
`data/omega.db` - a different database than the one the caller
pre-created the child session in - so the run died `run: --session <id>:
session not found` (exit 1) before the loop. An env-set `OMEGA_DB_PATH`
is caller intent and survives the agent layer.

```bash
omega run --session canonical "check the deploy queue"   # the wake child's shape
```

An agent-home wake child binds the home's OWN chat id, `canonical` for
the default agent and `<agent>-canonical` for every other home
(`CanonicalSessionIDFor`): the daemon serves all agent sessions through
one store handle that resolves an id across the homes, so a bare id in
two homes would answer the wrong agent's chat.

That chat is one conversation with generations. Archiving it RETIRES
it: the retired row stays archived and unreachable from the agents
roster, and the next roster click mints `<agent>-canonical-2` (then
`-3`, ...) in its place. `omega run --session canonical` always binds
the base id - a wake that must land in a retired chat's successor
names the generation explicitly.

`/new` inside an agent chat does not fork the relationship: the webui
compacts that conversation's context (the transcript stays whole; the
summary rides a compress tool call and its result at the tail, and the
next run derives its context from that block) and the session id never
changes.

### `omega export`

Writes a session's messages as JSONL (one `{"role","content"}` object
per line). The argument resolves first as an exact session ID, then as
a case-insensitive label prefix; ambiguous prefixes error. Output is
`<arg>.jsonl` unless a second path (`-` for stdout) is given.

```bash
omega export 77f2 session.jsonl
omega export "fix the gate" -        # label prefix match, dump to stdout
```

### `omega insights`

Aggregates session usage over the last N days (sessions, tool calls,
tokens). Nothing in the window prints "No sessions in the last N days."

```bash
omega insights --days 90
```

### `omega agents`

Lists the registered agent homes (name, description, model, skill
count, memory size, directory). Main is the home root itself: its
`memory.md`/`user.md` live at `~/.omega/` (boot retires the former
`agents/default/` profile and moves its persona files UP, exactly
once). `create` scaffolds a wake agent home `~/.omega/agents/<name>/`
holding `config/config.yaml` (a commented layer over the home config),
`data/` (the agent's own stores - full data isolation), and an empty
`skills/`; `user.md`, `memory.md`, and `<name>.log` are created on
first use. Wake schedules live in the agent's own `config/crons.yaml`.

```bash
omega agents
omega agents create scout "fast probe agent"
omega agents create                    # fails: name required
```

### `omega crons`

The terminal face of the webui's Cron tab, on the same job set and the
same writer: every verb below rides `Runner.SaveJob` /
`Runner.DeleteJob`, the functions `POST /cron/save` and
`POST /cron/delete` call. An `omega crons add` and an editor save land
identically in the main home's `crons.yaml` (yaml.Node splice: the
file's header comment and untouched siblings survive; every write lands
the canonical block layout - one job per line, fixed field order, no
comments inside an entry). Validation is the loader's own schema law - a missing prompt,
a malformed schedule, a schedule on an interval job are refused before
anything reaches the disk. An agent home's wake job belongs to
`<home>/agents/<name>/config/crons.yaml` and is refused here, naming
that file.

The job name is the one positional and it comes FIRST; leftover
positionals are a usage error, never a guess.

```bash
omega crons                                   # same as `omega crons list`
omega crons list                              # name, cadence, agent, last fire, next fire
omega crons add nightly-ship --schedule "0 3 * * *" --prompt "ship the release"
omega crons add pulse --kind interval --minutes 15 --prompt "tick"
omega crons edit nightly-ship --enabled=false  # only the flags you pass apply
omega crons delete pulse
```

Flags (add/edit): `--schedule`, `--kind`, `--minutes`, `--prompt`,
`--deliver`, `--file`, `--agent`, `--model`, `--skills`, `--enabled`.
`edit` applies only the flags actually passed, so a one-scalar flip
never rewrites the prompt or the schedule.

### `omega tools`

The wire tool registry with its enable flag. Bare `omega tools` and
`omega tools list` print every registered tool with its state, the
extension that owns it, and its one-line description. `disable <name>`
takes a tool off the wire: it leaves every tool union the loop builds,
so the model is never offered it, and the system prompt's sub-verb
section (the only tool prose the prompt carries - plain tools ride the
JSON schema) drops it too. `enable <name>` puts it back. A disabled tool
keeps its listing row - the row is how the name is found again - and
carries `[disabled]` (the `/tools` command in the loop shows the same
shape).

State lives in `config.yaml`'s `disabled.tools` fold, written by the
same writer the settings tab's tools toggle (`PUT /disabled/tools`)
uses: a CLI toggle and a tab toggle land on one key, and a running
server picks the CLI's change up through its config watch within a few
seconds. Disabling an unknown name is refused loudly and writes
nothing; re-enabling never validates, so a name whose tool has left the
registry can still be cleaned out of the fold.

`view` is registered by the files capsule and named in the same
registry. It opens one file for the model's vision: an image (png,
jpeg, gif, webp, bmp) rides the model's context as image content, and
a PDF or a video rides it as a path reference when the selected model
declares that input. The capability question goes to the provider's
model registry, never a fixed model list. A blind main model still gets
an image described when a captioner is active (`vision_model`): the
injected image message is captioned before the provider call. When the
file's kind cannot reach the model (no vision and no captioner, no
video, no documents), the tool answers one line and the run continues.
The path passes the approval gate and the file explorer's root jail over
the run's workspace - stricter than `files.read`, which resolves an
absolute path as given. In the agent's `one-tool` mode the offered tools
are the shell family plus `view`.

```bash
omega tools                            # tool table, name-sorted
omega tools disable files.write        # off the wire; absent from the model's tool list
omega tools enable files.write         # back on
omega tools disable no.such.tool       # refused: no such tool in the registry
```

### `omega skills`

The terminal face of the webui's Skills tab, on the same folders and
the same writer: `list` renders the `/skills` command's own table, and
the verbs ride this capsule's provider faces rather than a second
implementation - `read` calls `ReadSkill` (the seam behind
`GET /skills/content`), `write` rides `SaveSkill` (the tab's one
writer, `POST /skills/save`) and `delete` rides the same removal law
`DeleteSkill` delegates to (`POST /skills/delete`), with the ledger's
actor naming `cli`. An `omega skills write` and a tab
save compose the identical `SKILL.md` (the description in the
frontmatter fence, the markdown body under it; an update rewrites the
body and the description line and leaves every other frontmatter key
byte-true). A delete backs the whole folder up into
`.curator/backups` with a ledger row before removing it - a removal is
receipted, never a silent `rm`. Every file the curator owns (usage
state, ledger, backups) lives inside the one `.curator/` dir beside the
skills, so a dev checkout whose home is the repo's `bin/` shows no
untracked skills noise.

The skill name is the one positional and it comes FIRST; leftover
positionals are a usage error, never a guess. Every verb enforces the
loader's name law - one folder component, no separators, no leading
dot - so a traversal-shaped name is refused by `read` exactly as it is
by `write`, `delete` and the HTTP handlers.

```bash
omega skills                              # same as `omega skills list`
omega skills list                         # NAME / DESCRIPTION table
omega skills read deploy                  # one SKILL.md body (no frontmatter)
omega skills write deploy --description "ship it" --file deploy.md
omega skills write deploy                 # body on stdin; description kept
omega skills delete deploy
```

Flags (`write`): `--description`, `--file` (`-` = stdin), `--content`.
With neither `--file` nor `--content` the body is read from stdin. A
name present in both the shared and the agent's own skills directory
resolves to the shared copy - the same winner the tab edits.

`omega skills` is a module subcommand: the name comes from the skills
capsule's mount registration, so it vanishes from `omega --help` (and
stops dispatching) when the module is disabled. An existing `skills/`
directory in the current directory still wins as a project path - the
dispatch checks directories before the module table, so run the
subcommand from outside your omega home.

The capsule ships one skill of its own: `chat-search`, contributed at
mount under the `skills` module (read-only, no folder in `skills/`), so
every home has it in the registry. Its body tells the agent to search the
saved chats - `<home>/data/sessions/<chat-id>.jsonl`, one JSONL line per
message - with the shell tool, and its `grep` command prints the matching
lines with the chat file name. It is an ordinary skill: the agent's
skills allowlist decides whether a run sees it, and a user skill named
`chat-search` in `skills/` wins the name.

### `omega settings`

The terminal face of the webui's Settings pane. Reads and writes ride
the same host seam the pane uses - the same schema (`settingsSchema`),
the same setter and validator (`saveSettings` -> `cfg.Validate`), the
same config.yaml writer - so a CLI write and a pane save land
identically, and every refusal is the seam's own sentence, never a
second validator.

Keys are the dotted paths the pane shows (`provider.model_name`,
`server.port`, `compaction.enabled`, ...), including the non-literal
aliases (`provider.vision_model` / `provider.title_model` and the four
`provider.*_model` subsystem slots). Values coerce to the knob's type:
`yes/no`, `on/off`, `true/false` for a toggle, a decimal for a number,
a JSON array for `provider.instances` and `desktop.instances`, text
otherwise. Provider rows read masked (`****`) like the pane;
`server.bind` stays config.yaml's door, and so does a stored row's host
and secret - a write is refused and nothing is written. A live host
(`omega serve`) applies every provider knob on the spot - the instance
list included - and picks the rest up through its config watch; every
other process reads at boot.

```bash
omega settings                                  # every knob, grouped
omega settings get provider.model_name          # one value, unquoted
omega settings set server.port 18432
omega settings set compaction.enabled off
omega settings set provider.instances '[{"name":"default","type":"ollama"},{"name":"work","type":"openai"}]'
omega settings set server.bind 0.0.0.0           # fails: config.yaml only
```

### `omega update`

Downloads a release from GitHub (`EndoTheDev/omega` releases), verifies
the archive against the release's `checksums.txt` when present, and
replaces the running binary in place, preserving the replaced binary as
`omega.bak` (one generation). Data files (`extensions/` payloads) and
the `.example` config seeds copy into `config/` without overwriting anything
that exists.

`checksums.txt` (generated by `scripts/release-checksums.sh`) lists exactly
the release assets: one sha256sum-format line per published archive, under
the name the release serves, so `sha256sum -c checksums.txt` runs clean in
the directory the assets land in. No bare platform tag (`windows_amd64`)
appears - an entry that names no file breaks that check, and the generator
refuses to write one. The update path matches an entry by the asset
filename; an install older than v0.7.0 looks a bare tag up by suffix, finds
no entry, and is replaced by hand. The shape is pinned by
`scripts/release-checksums_test.sh` and `cmd/omega/checksum_test.go`.

Every published archive is one pre-built binary per OS: `omega-V-windows_amd64.zip`,
the per-arch linux and darwin tarballs, and the macOS desktop zips. The
`-windows-desktop` and `-desktop-linux` archives retired at 0.19.6 - a binary older than
that asks for a name the release no longer serves, and the miss names the collapse and
points at the releases page instead of retrying the dead name.

```bash
omega update                      # report N versions behind, then prompt y/N
omega update --yes                # install without a prompt
omega update --nightly            # newest -nightly.* prerelease (same prompt contract)
omega update --allow-downgrade    # permit installing a lower version
omega update --rollback           # restore the store snapshot, then swap back to omega.bak
omega update --rollback --force   # the same, under a live run
omega rollback                    # same restore + swap
```

Prompt contract: a bare update never installs silently. It fetches,
prints how far behind it is (version/tag distance over the channel's
release list), then asks y/N. Only an explicit y installs. A non-tty
stdin or an EOF declines immediately with a hint to run
`omega update --yes` - an unattended bare update never replaces the
binary; `--yes` is the scripted path and consults no terminal.

Downgrade protection: an offered tag older than the running version is
refused (a stale mirror must never quietly revert a box) unless
`--allow-downgrade` is passed. Rollback is one operation with two
halves, store first: it restores `<data>/.pre-<version>` (omega.db and
config.yaml, the one generation the finalize retained), and only then
swaps `omega.bak` into the executable slot and verifies it by
executing `omega --version`. A home with no retained snapshot gets the
binary swap alone, with a warning that the store was not restored. A
failed store restore stops before the swap. The path refuses a live run
(the finalize's own quiet gate, bypassed by `--force`) and refuses the
store half while an `omega serve` answers on the configured port - stop
it first, since it holds the sqlite handle. Unknown flags after
`update` are errors, not silent falls through to a plain update.

Version resolution: builds carry the version via ldflags
(`-X main.omegaVersion=<tag>-<shorthash>`, per build.sh); `go install`
builds fall back to the module version Go stamps, already collapsed to
the same short tag-hash shape (`v0.9.1-nightly.20261022-c268097e`); a
bare `go build` reports `dev`.

#### The update channel in `omega serve`

`serve` carries the same release channel as a staged pipeline: check ->
stage -> pre-flight copy-boot -> finalize -> supervised restart. The
command above keeps its direct fetch/verify/replace contract unchanged;
both read the same release rules (channel resolution, downgrade refusal,
checksum handling).

- Check reads the release list. Nothing is downloaded.
- Stage downloads the channel's asset for `GOOS_GOARCH`, verifies it
  against `checksums.txt` when the release carries one (a warning and a
  skip when it does not), and writes the staged binary beside the running
  one as `<exe>.staged`.
- Pre-flight copy-boot is the never-finalize guard: the staged binary
  boots against a snapshot of the store in a throwaway home and must
  answer `/health` with the new version. A migration failure refuses the
  update, the staged artifact is discarded, and the running process is
  untouched.
- Finalize checkpoints the store's WAL, copies `omega.db` and
  `config.yaml` into `<data>/.pre-<version>` (retention one: older
  snapshots are deleted in the same step), stops the runtime, then hands
  off to the platform mechanism. Unix execs the new binary in place (pid
  stays). Windows renames the running exe into `omega.bak`, copies the
  staged one into place, spawns it detached, and supervises the window
  from the parent before exiting.
- The window is 30 s of `/health` ok AND version equal to the new release.
  A pass keeps the snapshot as the retained backup. A failure restores the
  snapshot, restores `omega.bak`, respawns the old binary, and records the
  receipt (version, why, what was restored) beside the store as
  `.update-receipt.json`.
- `omega update --rollback` stays the manual one-generation undo: it
  restores the retained snapshot (store and config), then swaps
  `omega.bak` back. That path costs the writes since the snapshot, so roll
  forward is always preferred.

Config knobs (`config.yaml`, live unless noted):

| key                   | default  | meaning                                                                                                                                                                                           |
| --------------------- | -------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `updates.channel`     | `stable` | `stable` follows the latest stable release, `nightly` the newest `-nightly.*` prerelease (a nightly sorts below its stable target, so switching back never reads as a downgrade)                  |
| `updates.auto_check`  | `true`   | read the channel every six hours                                                                                                                                                                  |
| `updates.auto_update` | `false`  | install and restart when the system is quiet (no active runs); with a run live the release stays staged and the pane asks                                                                         |
| `updates.managed`     | `auto`   | release-managed scope: `auto` derives it from the build stamp (a release tag with no local build hash is managed), `on` and `off` declare it. A dev build never self-updates - the tick builds it |

The settings pane, the status bar chip and the desktop tray drive this
same engine over `/updates` ([api.md](api.md)). There is no second
updater over one binary.

### `omega health`

GETs `<host>:<port>/health` with a 5 s client timeout. `ok: <url>` on
200; exit 1 with the failure otherwise. The host comes from
`OMEGA_HEALTH_HOST` (default `localhost`), the port from config - so
`omega health --config <path>` checks the config's install, not
whatever is on 8098.

```bash
OMEGA_HEALTH_HOST=127.0.0.1 omega health
```

### `omega doctor`

One read-only pass over what omega needs: the home, the settings file, the model key
(and the keypool front it may ride), the lane answering on `server.port`, the version
against the newest release, and the desktop app's permissions when omega runs as the
desktop app. Each check prints one line starting with `found`, `missing` or `old`; a
line that is not found ends with one sentence saying how to fix it.

`omega doctor` changes nothing - no file, no port - and sends one short request, to the
version service (`/releases/latest`). Exit code 0 when every check is found, 1
otherwise. `--json` answers the same checks as one object (`checks`, each with `name`,
`state`, `detail` and, when not found, `fix`).

```bash
omega doctor
omega doctor --config ~/.omega/config/config.yaml
```

### `omega ps` and `omega stop`

`omega ps` lists everything omega is running right now: background shell commands
(`shell.run`), helper agents (`delegate.task`), and scheduled jobs with a fire in
flight. Each row carries the id, the kind (`shell`, `helper` or `cron`), the age
and the log file - the shell's log path; a helper or a cron fire has no log of
its own, and the row prints `(no log)` rather than invent a path. `--json`
answers the same rows in one object (`rows`, each row `id`, `kind`, `age`, `log`).
Nothing running prints `no running items`.

`omega stop <id>` stops the listed item that carries the id: a background shell
through the terminal registry's kill (TERM, then KILL after the grace), a helper
agent through the delegate capsule (its child is ended), and a scheduled job
through the cron capsule - the fire in flight is cancelled, the schedule stays
and the next scheduled time still fires. An unknown id refuses with exit code 2.

Both commands exist in every configuration and need no feature switch: a module
switched off in settings (`disabled.modules`) owns no items, so its rows simply
do not appear, and a stop naming an id from such a module refuses like any
unknown id. The live state is shared across omega processes through the home
(the shell registry's state file, a live record per running helper child, and a
live record per running job), so `omega ps` run as a shell command sees what a
serving omega runs. A helper's id carries its owning omega's pid before the
task id (`<pid>-<instance>-task-N`), so two omega processes on one home that
both name their first helper `task-1` still list and stop as two items.

```bash
omega ps
omega ps --json
omega stop sh-1734300000-1
omega stop 4020-1-task-1
```

### `omega mcp` (MCP server entries)

`omega mcp list|add|edit|delete` is the terminal face of the MCP dock
tab's editor. Entries live in the `mcp.yaml` the loader reads
(`<home>/mcp.yaml` legacy location first, then `<home>/config/mcp.yaml`)

- the file is the store, and every write is the same law the wire
  rides: validate, splice the one entry at the `yaml.Node` level, write
  atomically, then swap the live bridge. Every write lands the canonical
  block layout (one entry per line, fixed field order, comments only
  above the top-level keys). No restart, and a removed or disabled
  server's connections close in the swap. Two entries sharing a name are
  a load error naming both lines - the bridge resolves one name.

```bash
omega mcp                                      # same as `omega mcp list`
omega mcp list                                 # name, transport, enabled, state, tools, error
omega mcp add docs --url http://127.0.0.1:27123/mcp/ --header "Authorization:Bearer x"
omega mcp add fs --command npx --arg -y --arg @modelcontextprotocol/server-filesystem --arg /home/me
omega mcp edit docs --enabled=false            # only the flags you pass are applied
omega mcp delete fs
```

Entry flags: `--command` (stdio) and `--url` (Streamable HTTP) are
exclusive; `--arg`, `--env KEY=VALUE` belong to stdio and `--header
KEY:VALUE` to http; `--arg`/`--env`/`--header` repeat. On `edit`,
`--arg` replaces the whole argument list while `--env`/`--header` merge
key by key. `--enabled=false` keeps the entry listed but unconnected.

A home with no `mcp.yaml` gets `<home>/config/mcp.yaml` on the first
add; deleting the last entry from such an auto-created file removes the
file again. Legacy sources stay read-only: with `MCP_SERVERS` set, or
when the config came from `mcp.json`, every write is refused with the
reason (edit that source directly). The HTTP face is
`GET /mcp/servers`, `POST /mcp/save`, `POST /mcp/delete`, `POST
/mcp/toggle`, `POST /mcp/reload` - each write answers the fresh server
listing, so one response carries the state it landed - plus `GET/PUT
/mcp/yaml`, the whole-document door the settings pane's edit-as-YAML tab
rides (masked values on the read, mask-restored and atomically written on
the save).

## Global flags

Accepted before or after the subcommand:

| Flag                            | Meaning                                                                                              |
| ------------------------------- | ---------------------------------------------------------------------------------------------------- |
| `--config <path>`               | Config file (default: `<home>/config.yaml`, then `<home>/config/config.yaml`; legacy home-root wins) |
| `--append-system-prompt <text>` | Append to the system prompt; repeatable; `run`/loop only                                             |
| `--approve`                     | Trust the current project's AGENTS.md                                                                |
| `--no-approve`                  | Skip the current project's AGENTS.md                                                                 |
| `--version`, `-v`               | Print version                                                                                        |
| `--help`, `-h`                  | Print the global help                                                                                |

`--config` is the only flag with a value; both `--config <p>` and
`--config=<p>` forms work. No subcommand has its own `--help` -
flags are per-subcommand documented here.

## Feature gate

A command whose feature is switched off for the running agent (by the settings
file, the agent's `switches` block, or the single tools) is not available: `omega
<command>` refuses with a clear message and exit code 2 before the handler runs,
and `omega --help` omits the command (module commands included). `OMEGA_AGENT`
selects the agent whose switches apply. The chat loop follows the same gate: a
capsule slash command for an off feature is withdrawn from `/help` and refused
on dispatch. The same predicate drives the generated command skill. A runtime
module toggle cannot switch an off feature back on: `PUT /modules/{name}` refuses
to enable a capsule whose feature is off, and a successful toggle re-applies the
gates before the channel re-wires. The safety boundary stays the workspace
boundary and trust; a mode or a feature switch only hides a feature.

## Home resolution

omega runs everything out of one **home** directory (config, databases,
skills, themes, memory files, logs). Resolution order:

1. `OMEGA_HOME` when set.
2. The binary's own directory for **release-folder installs** -
   self-contained unpacks (also a repo checkout's `bin/`).
3. `~/.omega` for **PATH-bin installs** - when the binary lives in a
   known shared bin dir (`~/go/bin`, `~/.local/bin`, `~/bin`,
   `/usr/local/bin`), so config/db don't scatter among other programs'
   binaries.
4. `~/.omega` inside a **macOS app bundle** (`omega.app/Contents/MacOS`):
   the bundle is the program, and a downloaded one runs from a read-only
   translocated copy of itself, so nothing is ever written into it.

Inside the home: `config/` holds the yaml files (`config.yaml`,
`mcp.yaml`, `crons.yaml`), `data/` holds the databases (`omega.db`,
`kanban.db`) - a legacy home-root database moves into `data/` on first
boot of the new version. `memory.md`, `user.md`, `skills/`, `themes/`,
and the log live at the home root. First run seeds `config/` with the
embedded `.example` files (never overwritten).

The working directory is used only for AGENTS.md project context and
tool file operations.

## Environment variables

### Config overrides

Applied after config.yaml, before validation. Booleans accept `1`/`true`;
integers below their minimum are ignored (the YAML/default value stays).

| Env var                            | Config key                                    | Default                  |
| ---------------------------------- | --------------------------------------------- | ------------------------ |
| `OMEGA_PROVIDER`                   | `provider.instances` (the serving row's type) | `ollama`                 |
| `OMEGA_API_KEY`                    | `provider.instances` (the serving row's key)  | (empty)                  |
| `OMEGA_MODEL`                      | `provider.model_name`                         | (required)               |
| `OMEGA_HOST`                       | `provider.instances` (the serving row's host) | `http://localhost:11434` |
| `OMEGA_VISION_MODEL`               | `vision_model`                                | (empty)                  |
| `OMEGA_TITLE_MODEL`                | `title_model`                                 | (empty)                  |
| `OMEGA_DB_PATH`                    | `store.db_path`                               | `<home>/data/omega.db`   |
| `OMEGA_SKILLS_DIR`                 | `skills.dir`                                  | `<home>/skills`          |
| `OMEGA_LOGGING_FILE`               | `logging.file`                                | `<home>/omega.log`       |
| `OMEGA_COMPACTION_ENABLED`         | `compaction.enabled`                          | `true`                   |
| `OMEGA_MEMORY_ENABLED`             | `memory.enabled`                              | `true`                   |
| `OMEGA_USER_PROFILE_ENABLED`       | `memory.user_profile_enabled`                 | `true`                   |
| `OMEGA_LOGGING_ENABLED`            | `logging.enabled`                             | `true`                   |
| `OMEGA_PORT`                       | `server.port`                                 | `8099`                   |
| `OMEGA_COMPACTION_CONTEXT_WINDOW`  | `compaction.context_window`                   | `32768` (0 = auto-probe) |
| `OMEGA_COMPACTION_KEEP_LAST`       | `compaction.keep_last`                        | `10`                     |
| `OMEGA_COMPACTION_RESERVE_TOKENS`  | `compaction.reserve_tokens`                   | `16384`                  |
| `OMEGA_COMPACTION_MAX_TOOL_OUTPUT` | `compaction.max_tool_output`                  | `32768`                  |
| `OMEGA_HTTP_TIMEOUT`               | `http_timeout`                                | `300` (seconds)          |
| `OMEGA_MAX_TURNS`                  | `max_turns`                                   | `100`                    |
| `OMEGA_MEMORY_CHAR_LIMIT`          | `memory.char_limit`                           | `2200`                   |
| `OMEGA_USER_CHAR_LIMIT`            | `memory.user_char_limit`                      | `1375`                   |
| `OMEGA_COMPACTION_THRESHOLD`       | `compaction.threshold`                        | `0.6` (0 < t <= 1)       |

### Plumbing (set or read by the binary itself)

| Env var                 | Direction | Meaning                                                                                                                       |
| ----------------------- | --------- | ----------------------------------------------------------------------------------------------------------------------------- |
| `OMEGA_HOME`            | read      | Overrides home resolution (see above); re-exported by the binary so child processes inherit it                                |
| `OMEGA_SKILLS_DIR`      | set       | Re-exported every boot as `<home>/skills` for the skills extension                                                            |
| `OMEGA_BIN`             | set       | The binary's own path, for the delegate extension's subagent spawns                                                           |
| `OMEGA_HEALTH_HOST`     | read      | Host for `omega health` (default `localhost`)                                                                                 |
| `OMEGA_UPDATE_API_BASE` | read      | Test seam: overrides the GitHub API base during `omega update` and `omega doctor` (`https://api.github.com` by default). Never set in production |
| `OMEGA_MAX_RETRIES`     | read      | Provider retry budget (`llm/retry.go`), default `3` - HTTP 429/5xx and Ollama `done_reason: load` retried with backoff        |

## Related

- [configuration.md](configuration.md) - full config.yaml reference
- [api.md](api.md) - the HTTP surface `omega serve` exposes
