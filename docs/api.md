# HTTP API Reference

The surface `omega serve` exposes: SSE chat streaming, session CRUD +
tree operations, the settings/theming/files/tasks surfaces, and the
embedded webui SPA at `/`. This is the only network surface omega has and
it is **unauthenticated** - there is no login, no token, no auth
middleware anywhere in the tree. **Loopback only by default**; extra
binds (e.g. a Tailscale IP for Traefik) are an explicit `server.bind`
opt-in and stay unauthenticated, so whatever sits beyond loopback is
exposed to whoever can reach the port. The only gate is the Host/Origin
heuristic in `api/hostguard.go`, which stops cross-site browser writes -
it is not authentication.

Routes are registered in `api/server.go`. Anything
documented below that is not in that mux is not real.

**The Host/Origin guard**: the
unauthenticated surface is loopback-local, so cross-origin writes ride the
browser's own rules - the `hostGuard` wraps the whole mux and refuses with
403 any request whose Host is not a trusted identity (reads included: a
rebinding GET carries no Origin, and `/files/read` answers bytes), and any
mutating request (anything but GET/HEAD/OPTIONS) whose Origin the request
Host does not own. The guard covers the fixed routes AND the module capsule
routes.

The identity set follows the bind shape. A loopback bind trusts the loopback
names on its port; an exact non-loopback bind trusts that address; a
wildcard bind (`0.0.0.0`, `::`, a bare `:port`) cannot be enumerated, so it
trusts ONLY the operator's `server.public_hosts` declaration - and refuses to
start when that list is empty, naming both fields in the error. Two Origin
rules follow from the same split: an absent Origin is exempt on a loopback
bind only (so a local `curl` keeps working), and a non-loopback bind requires
one, because a no-Origin LAN client is unattributable. Host/Origin equality
alone never authorises a write off loopback - that pair is exactly the
DNS-rebinding shape. Loopback-only installs need no declaration and are
unchanged.

EVERY bind also answers to the machine's own name, bare and with its port:
`os.Hostname()`, plus its first label when the OS reports a dotted name. That
is what makes a tailnet short name (`winbtw`, `pibtw`, `macbtw`) work end to
end - a saved connection stored as typed reaches the box it names, and that
box's own guard accepts the Host header. Keys compare lowercased, because a
Host header may arrive uppercased. A wildcard bind still refuses to start
without `server.public_hosts`; the own name rides in addition to the
declaration, never instead of it. The tailnet FQDN
(`pibtw.tailec55f3.ts.net`) is NOT derived - declare it in
`server.public_hosts` if a connection needs it. The guard remains a
rebinding heuristic, not authentication: a page cannot forge Host, and a
rebinding attacker's Host is its own domain, not the machine's name.

| Route                                      | Methods            | Notes                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| ------------------------------------------ | ------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `/health`                                  | GET                | liveness                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| `/ws`                                      | GET                | the push channel (one websocket, typed topics)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| `/models`                                  | GET                | model list + context window                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| `/chat`                                    | POST               | SSE streaming chat                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `/attach-image`                            | POST               | server-side URL fetch -> chat image                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| `/attach-file`                             | POST               | multipart file upload -> session upload dir reference                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `/sessions`                                | GET, POST          | list / create                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| `/sessions/search?q=`                      | GET                | FTS5 content+label search                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| `/sessions/reindex`                        | POST               | rebuild the derived index from the session files (the corruption-recovery verb)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| `/sessions/{id}`                           | GET, PATCH, DELETE | detail / flags / remove                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| `/sessions/{id}/events`                    | GET                | SSE reattach to a live run                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `/sessions/{id}/stop`                      | POST               | hard stop: cancel the run, kill its spawned shells, abandon its pending calls                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| `/sessions/{id}/transcript`                | GET                | render-ready items (restore + live contract)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `/sessions/{id}/variants`                  | GET, POST, PATCH   | branch points + active-variant select                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `/sessions/{id}/queue`                     | GET                | the live turn's waiting steer rows (`{"queued": [{id, content, at}]}`)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| `/sessions/{id}/queue/{row}`               | DELETE             | drop one queued row before delivery (204; 404 when it is unknown or already delivered)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| `/sessions/{id}/new`                       | POST               | `/new` on one conversation: `{"kind":"fork"}` opens a fresh tab for the human's own row; `{"kind":"compacted"}` compacts a machinery-owned one in place (same id; the next run derives its context from the compact's carrier)                                                                                                                                                                                                                                                                                                                                        |
| `/sessions/{id}/branch`                    | POST               | fork a child session (store-linked)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| `/sessions/{id}/export`                    | GET                | active path as JSONL attachment                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| `/sessions/{id}/verdicts`                  | GET, POST          | one session's verdict cards / the answer POST                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| `/verdicts`                                | GET                | cross-session pending verdict cards (the Notifications tab's card rows)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| `/agents`                                  | GET                | agent homes (roster rows; each row carries `canonical_session_id` - the one conversation its click opens - plus `last_report`/`last_report_at`, the newest reply and its time)                                                                                                                                                                                                                                                                                                                                                                                        |
| `/agents/{name}`                           | GET, PUT, DELETE   | detail / the node-preserving config layer editor / delete the home, sessions included                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `/agents/{name}/canonical`                 | POST               | the roster row's click: answer the agent's canonical chat, MINTING the next generation when the home holds none (a fresh agent, or a retired canonical)                                                                                                                                                                                                                                                                                                                                                                                                               |
| `/agents/{name}/sessions`                  | GET, POST          | the agent's session list / create one bound to it (the expanded row's inspection surface; a NAMED agent's rows stay in its own home store, never in the human's list - a POST as the DEFAULT agent creates the caller's own sidebar-listed conversation: `POST /sessions` again)                                                                                                                                                                                                                                                                                      |
| `/disabled`                                | GET                | the registry-browser folded state (skills/tools/agents namespaces)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `/disabled/skills`, `/disabled/tools`      | PUT                | registry-browser toggle fold (one entry per name)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| `/disabled/agents`                         | PUT                | registry-browser toggle; the DEFAULT agent answers 409 (it must always be on)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| `/modules`                                 | GET                | mounted module capsules (introspection)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| `/modules/{name}`                          | PUT                | the live module toggle (`disabled:` fold); the always-on tier - `agent-loop`, `provider` and `observability` (the folded logging module) - answers 400 "module <name> is always on" (the seam's guard)                                                                                                                                                                                                                                                                                                                                                                |
| `/themes`                                  | GET                | user theme tokens (`<home>/themes/*.yaml`)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `/insights`                                | GET                | session usage analytics                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| `/workspaces/browse`, `/workspaces/files`  | GET                | the workspace surface (browsers + Files tab root)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| `/boards`                                  | GET, POST          | board registry (multi-board, current flagged) / create                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| `/tasks`                                   | GET, POST          | kanban board (list/create, `?board=` picker)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `/tasks/{id}`                              | GET, PATCH         | task detail (task+comments+events) / edits                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `/tasks/{id}/comments`                     | POST               | add a comment (author default: `web`)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `/notifications`                           | GET, DELETE        | finished-things list + unread (`?unread=1`, `?limit/?offset`) / clear-all (every record drops; the reply carries `cleared`)                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| `/notifications/{id}`                      | DELETE             | clear ONE record by id; a ghost id answers 404, the reply carries `cleared: 1`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| `/notifications/read`                      | POST               | mark one (`{"id": N}`) or all (`{"all": true}`)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| `/notifications/events`                    | GET                | SSE record stream (the public API surface; the webui's toasts ride the canvas)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| `/files/browse`, `/files/read`             | GET                | read-only working-dir surface for the inspector; read carries `mime`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| `POST /files/write`, `POST /files/mkdir`   | POST               | the toolbar's write half: add file / add folder (same root jail)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| `POST /files/rename`, `POST /files/delete` | POST               | the row's rename (`{path, name}`: one leaf, same directory, 409 on an existing target) and delete (`{path}`: file or folder, the root refused) - same root jail                                                                                                                                                                                                                                                                                                                                                                                                       |
| `/files/raw`                               | GET                | raw bytes under the read surface's root jail: `image/*` + `application/pdf` render, `?download=1` serves ANY file as a `Content-Disposition: attachment` never rendered                                                                                                                                                                                                                                                                                                                                                                                               |
| `/tools`                                   | GET                | tool inventory (bare = executable registry; `?disabled=1` = fold-aware management read)                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| `/mcp/servers`                             | GET                | configured MCP servers (name, transport, command/url, args, env and headers, connection state, recorded failure, server-qualified tools) over the live bridge; env and header VALUES ride masked (`****`)                                                                                                                                                                                                                                                                                                                                                             |
| `/mcp/reload`                              | POST               | re-read mcp.yaml/MCP_SERVERS, swap the live bridge (mcp.yaml edits go live on the MCP tab's refresh - no restart) and re-wire the live channels so the mcp inventory snapshot (Tools section, `/extensions`) names the new server set; returns the fresh server list                                                                                                                                                                                                                                                                                                  |
| `/mcp/toggle`                              | POST               | the live MCP toggle through the module seam                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| `/mcp/save`                                | POST               | upsert one full MCP server entry into mcp.yaml (schema-validated, node-spliced, atomic), swap the live bridge; returns the fresh server list. A submitted `****` env/header value KEEPS the value on disk (a mask with nothing to keep is 400, never a mask written out as the credential)                                                                                                                                                                                                                                                                            |
| `/mcp/delete`                              | POST               | remove one MCP server entry from mcp.yaml and swap the bridge (the removed entry's connections close in the swap); unknown name 404                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| `/mcp/yaml`                                | GET, PUT           | the whole mcp.yaml document, for the settings pane's edit-as-YAML tab: GET answers `{path, source, writable, reason?, text}` with every env/header VALUE masked (`****`) and comments intact, or `writable: false` + `reason` when the live config is not a writable file (MCP_SERVERS, mcp.json); PUT takes the document as raw text (1 MiB cap, 413 above it), parse-checks it with the loader's own parser, restores submitted masks from the file, writes atomically and swaps the bridge - a document the loader cannot read is 400 and the file stays untouched |
| `/cron/jobs`                               | GET                | cron job list (empty when unmounted - not 501); rows carry the authored `prompt`, the fire-pinned `skills`, the last fire's `status` + `last` + `status_note`, and `agent_owned` (the file-ownership mark: true only on an agent home's own wake row)                                                                                                                                                                                                                                                                                                                 |
| `/cron/save`                               | POST               | upsert one full job definition into the main crons.yaml (schema-validated, hot-reloaded); returns the fresh job set. A body carrying the create intent (`expect_new: true`) over a name the main home already owns is 400 with the file untouched - the edit row sends no intent and still replaces in place                                                                                                                                                                                                                                                          |
| `/cron/delete`                             | POST               | remove one job from the main crons.yaml; unknown name 404                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| `/cron/toggle`                             | POST               | the row's toggle commit: writes the per-job `enabled:` flag only                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| `/cron/run`, `/cron/stop`                  | POST               | manual fire control: `{"key": ...}` starts one fire now (409 while one is in flight, 404 on an unknown key) / cancels the fire in flight (409 when idle); both answer the fresh job set with `running`                                                                                                                                                                                                                                                                                                                                                                |
| `/cron/yaml`                               | GET, PUT           | the whole crons.yaml document as text (comments and key order included) - the settings tab's edit-as-yaml door. PUT parse-checks with the loader's own law, writes atomically, hot-reloads the runner and answers the text that landed; a document the loader would reject (or an empty one) is 400 with the file byte-identical, over 1 MiB is 413. A file that will not parse reads back `writable: false` with the reason and no text                                                                                                                              |
| `/skills`                                  | GET                | loaded skills (name + description only)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| `/skills/content`                          | GET                | one skill's SKILL.md body for the viewer tab (64 KiB cap)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| `/skills/save`                             | POST               | the skills tab editor's upsert: a new name composes `<dir>/<name>/SKILL.md` (frontmatter composed, loader-parsed), an existing name rewrites the body under the fence while the operator's other frontmatter keys stay byte-true; answers the fresh listing                                                                                                                                                                                                                                                                                                           |
| `/skills/delete`                           | POST               | remove one skill: backed up to `.curator/backups`, ledger row at `.curator/ledger.jsonl` (`actor: webui`), folder removed; unknown name 404                                                                                                                                                                                                                                                                                                                                                                                                                           |
| `/skills/archive`                          | POST               | the reversible exit: `{"name": ...}` backs the folder up, appends an `archive` ledger row and moves it into `<skills>/.archive/<stamp>-<name>`; answers the fresh listing                                                                                                                                                                                                                                                                                                                                                                                             |
| `/skills/export`                           | GET                | `?name=` serves the whole skill folder as a `application/gzip` tar.gz attachment (`<name>.tar.gz`)                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `/browser/last`, `/browser/frameable`      | GET, PUT           | module REST (browser capsule): the resume URL + the embed-permission probe                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `/commands`                                | GET                | extension command registry (palette rows)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| `/commands/dispatch`                       | POST               | run one command/skill locally - never the agent                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| `/logs?lines=N`                            | GET                | omega.log tail (default 200, clamped 1..2000)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| `/observability/events`                    | GET                | structured run-event ring: `?session=`, `?level=error\|warn`, `?limit=` (newest N, oldest-first); 1024-record in-process cap                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `/observability/logs`                      | GET                | omega.log tail from the observability capsule (`?lines=`, default 200, cap 2000); 404 without a log file                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| `/settings`                                | GET, PUT           | config knobs schema / diff-only save (`GET ?key=<dotted path>` = one knob, 404 on a miss; `GET ?scopes=1` = the per-agent scopes with the knob groups empty)                                                                                                                                                                                                                                                                                                                                                                                                          |
| `/settings/raw`                            | GET, PUT           | the config file as YAML, secrets masked / write a whole document through the same validator + writer + hot-apply                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| `/settings/reset`                          | POST               | restore the host's defaults for every knob that has one (the config.yaml-only doors are kept)                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| `/config/resolved`                         | GET                | the resolved-state surface, read-only: the post-normalize config truth - `serving` (the pick's row name, "" when none) + `serving_row` (null when the pick names no row), `provider_rows` (name/type/host, keys reduced to `****`/empty), `seats` (the model slots as resolved), and `effective_hash` (sha256 of the normalized config re-serialized) beside `raw_hash` (sha256 of config.yaml as written) - equal hashes mean the file IS what the machine serves, a difference is drift; no-store, no write half, 501 without the host's resolved face              |
| `/instances`                               | GET, PUT           | the connection switcher's saved-instance list (`config.yaml desktop.instances`): `{"instances":[{name,url}]}`, PUT replaces it whole and answers the normalized list; 400 on a bad row, 501 without the host's list face                                                                                                                                                                                                                                                                                                                                              |
| `/instances/probe`                         | GET                | the add-time check: `?url=<address>` answers one JSON envelope - `{ok:true,url,state:"omega",facts}` or `{ok:false,url,failure,reason}` with `failure` in `syntax\|unreachable\|not-omega\|guard`; never writes, never caches                                                                                                                                                                                                                                                                                                                                         |
| `/instances/status`                        | GET                | the list's dot batch: `?urls=<a>&urls=<b>` answers `{"rows":[{url,state,failure?,reason?,facts?}]}` with `state` in `healthy\|warning\|error` (the pane softens an unanswered hatched row to `unverified`), one row per unique address in ask order, four probes in flight, no-store, never writes                                                                                                                                                                                                                                                                    |
| `/themes`                                  | GET                | user theme tokens (`<home>/themes/*.yaml`)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `/`                                        | GET                | embedded SPA catch-all (history-mode fallback)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |

Optional seams degrade with a status code, never a panic: no store ->
`/sessions*` and `/sessions/search` answer 501; no settings seam ->
`/settings` answers 501 (with no resolved face beside it,
`/config/resolved` does too). Module REST (`/tasks*`, `/boards`) is
capsule-registered (v0.12 phase F): the shell serves it from the live
registry (`module_routes.go`) - a registered-pattern miss answers 404,
and with the module absent its paths fall to the SPA catch-all (the
shell holds no knowledge of the module's roots - that ignorance is
the binary-purity law). A capsule's literal pattern also exact-matches
ahead of the base mux dispatch (the `moduleLiterals` rescue lane in
`agent/api`): ServeMux has no precedence view across muxes, so the
base's own fixed wildcard (`/sessions/{id}`) would otherwise out-specify
a literal like `GET /sessions/search` living behind the catch-all - the
50-sessions-reload nightly red (2026-11-05).

Session titles generate on first exchange via a detached second agent
run (`context.WithoutCancel`); failures are silent and rapid first
messages resolve last-write-wins. Titles are cosmetic - a missing one
is not an error state.

## POST /chat

Body: `{"messages": [...], "session_id": "...?", "model": "...?",
"provider": "...?", "thinking_level": 0..9, "tools": ["name", ...],
"retry": bool, "fork": "msg_id"}`.

- **`messages` is REQUIRED.** Each entry carries a `role` discriminator
  (`system`, `user`, `assistant`, or `tool`) plus its payload. A
  content-only payload (`{"content": "..."}` with no role) decodes to
  nothing and produces an empty turn - Ollama ends it with
  `done_reason "load"` (the load-without-generate path), which rides
  through to the client as `finish_reason: "load"`. Send real
  `{role, content}` entries.
- **session_id semantics**: empty + a mounted store = the server
  AUTO-CREATES the session (generates the id, opens the run, persists
  everything - the new id rides the first SSE `session` frame, so the
  create-then-send dance is dead). With `session_id` set, the
  conversation persists into that session. Without a store, runs stay
  ephemeral.
- **Retry**: `{"retry": true, "session_id": ...}` re-runs the session's
  LAST user turn as a SIBLING VARIANT - no messages accepted on the
  wire (400), the persisted history itself is the replay; nothing is
  appended, the fresh response heads to the same user message, and the
  prior response stays as a selectable variant.
- **Fork**: `{"fork": "<message_id>", "session_id": ...}` re-plays at
  an arbitrary branch point. A user-turn target behaves like a retry
  pinned there (no messages); an assistant/tool target CONTINUES FROM
  it - it takes the fork's user message and runs. Mutually exclusive
  with `retry` (400). The replayed context is the branch's own rows: a
  compact that landed after the fork point is not applied to it (its
  span and carriers are not on the branch), so the branch neither
  collapses nor receives a summary of turns it never saw.
- **`provider`**: the named provider
  INSTANCE the run serves through (a `provider.instances` row; the webui
  provider picker sends it). Empty = the serving row the config picks
  (`provider.serving`); a stack with no pick runs nothing and answers the
  loud "no provider configured" error. An unknown name - the
  instance was removed, or never existed - is a loud 400, NEVER a
  silent fallback to the default. A wire name WINS and sticks on the
  session like the model pin: the next send resolves the pinned name
  with no wire field, so removing the pin's instance strands the
  session (its next send 400s) until a new instance is selected.
- **model**: per-run override via a provider copy - concurrent chats
  keep their own model, the default stays untouched. A session owned by
  an agent home is the exception: its home's config layer names the
  provider and model, so a wire `model`/`provider` pick (and one
  remembered on the row) is ignored for that run - resolving a
  daemon-catalog name against another home's provider would answer as
  the wrong agent.
- **thinking_level**: indexes the shared thinking ladder (0 = none = no
  thinking parameter sent; unset = provider default).
- **tools**: optional allowlist; empty enables the full server
  registry.
- **Workspace rooting**: every tool run executes in the session's
  workspace - the folder pinned on the session, or the
  `server.default_workspace` knob for workspace-less sessions
  (a vanished folder degrades to the unset case, the process cwd).
  The webui's workspace chip mirrors the effective folder. Per-call
  override: `shell.run` accepts an optional `dir` argument - absolute,
  or relative to the run's workspace; a missing
  or non-directory path is a named tool error, never a cryptic
  chdir failure.
- **Images**: any user message rides AI image content (base64), capped
  at 10 MB decoded per image (400 above it, checked before anything
  runs).
- **@-mentions expand server-side**: the LAST user
  message runs through the one `core.ExpandAtMentions` law
  (`core/atmention.go`) before the run starts. Relative
  paths root at the session's workspace; `@file.png` attaches, text
  files and `@glob` patterns inline, `@session:<id>` injects that
  session's history, `@skill:<name>` injects skill content;
  unresolvable tokens stay literal in the persisted message. The
  browser never reads or expands files.

**One live run per session, and a mid-turn send is a steer.** A second
`/chat` for a session with a live run is NOT refused: the send parks as a
steer row and the run takes it at its next batch boundary (after the
current tool batch), so the agent adjusts in the SAME turn. The response
is `202` with `{"queued": [{"id", "content", "at"}]}` and no stream; the
row renders in the composer's queue until it is delivered or deleted
(rules in `docs/glossary.md`, "steer"/"queue"). A result settling while a
turn is live rides the same queue and joins that turn; with no turn live
it launches its own wake turn. Replay turns (`retry`/`fork`) are never
steered - they address the persisted tree and keep their own gates.

Runs are DETACHED from the request (runHub): a client
disconnect never cancels the run, and `server.run_timeout` (default
1800 s) walls off hung runs. Repeat `POST /sessions/{id}/stop` while a
run winds down is a clean 200; stop is 404 when idle, 409 in the rare
pre-launch window.

**The queue is session-held.** Rows outlive the run that parked them: a
turn that dies on a provider error (or a crashed turn) hands its
undelivered rows to the next turn, which delivers them first. A launch
that fails before its turn runs hands the rows it had taken back the same
way - the `202` is a receipt for delivery, never for loss. The queue
is process-local (never persisted): a server restart drops it.

- `GET /sessions/{id}/queue` - `{"queued": [{id, content, at}]}`, in
  delivery order. Answers for any session; an idle one is empty. Only the
  human's own rows appear: a settled result waiting for the live turn is
  machinery for that turn, never a row.
- `DELETE /sessions/{id}/queue/{row}` - `204` when the row leaves the
  queue, `404` when it is unknown, already delivered, or not a row the
  surface shows (a result the live turn is waiting on is refused the same
  way: the surface's row is stale and the truth is the queue read).

**Stop is a hard stop, not a stopped stream.** The endpoint latches the
session's run stop (`core.RunStop`), then cancels the run context. The
latch is what carries the human's intent to the work the run left in
motion: a dispatched yield call outlives its turn by design, so its
context drops the run's cancellation - but not the latch, which cancels
the call itself. A `shell.run` cut by the latch KILLS the shell it
spawned (the one exception to the detachment contract, which still
holds for every other interruption); the call's result is discarded
rather than re-entering. The session's pending calls are abandoned
(settled without a result) and its queued wake results dropped, so a
cancelled home launches no wake turn - not from a result that settled
before the cancel, not from one that settles afterwards, and not from
a call the stop killed. Only a human send re-arms the latch; a wake
launch never does. A stopped wake run also leaves no "send a message to
continue" note on the transcript: it was answered, by the stop.

### SSE event stream

Response is `text/event-stream`; frames are `event: <name>\ndata:
<json>\n\n`, flushed as written:

| Event               | Carries                                                                                                                                                                                                                    |
| ------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `session`           | `{"id": "<session id>"}` - first frame, the durable handle                                                                                                                                                                 |
| `agent_start`       | run start                                                                                                                                                                                                                  |
| `turn_start`        | one agent turn begins                                                                                                                                                                                                      |
| `thinking_chunk`    | incremental reasoning text                                                                                                                                                                                                 |
| `response_chunk`    | incremental response text                                                                                                                                                                                                  |
| `tool_call`         | name + arguments                                                                                                                                                                                                           |
| `tool_result`       | the tool's result                                                                                                                                                                                                          |
| `stream_end`        | `finish_reason` (`stop`, `tool_call`, provider string, `cancelled`, `error`), usage counts when reported                                                                                                                   |
| `turn_end`          | turn complete (`pending_calls` counts outstanding calls - immediate-yield dispatches and inline-budget escalations - that ended the turn)                                                                                  |
| `agent_end`         | terminal state (`finish_reason`, incl. `cancelled` from a stop and `yielded` - the run ended on an outstanding call (immediate-yield or escalated past the inline budget); its result re-enters as a wake turn, see below) |
| `assistant_message` | the assembled assistant message                                                                                                                                                                                            |
| `view_model_delta`  | one canvas panel descriptor (arc 3b): a module updated its panel state; dispatch on this frame, then merge the panel                                                                                                       |
| `steer_delivered`   | one queued row reached the live turn at its batch boundary: `{"id": "<queue row id>", "message": {...}}`. The row leaves the queue; the message itself persists as ordinary turn content (no transcript badge)             |
| `error`             | the error text (failures are events, not Go errors)                                                                                                                                                                        |

The delta rides every live run stream (the chat's origin stream and
`/sessions/{id}/events` alike) - panel state is global, not per-session,
and there is no second channel. A delta emitted between runs has no
stream to ride: the catch-up is the snapshot below.

## Sessions

### GET /sessions

List rows (`sessionPayload`): the session row plus read-time computed
fields - `message_count` + `tool_count` (SQL counts at read time, no
counters), `prompt_tokens` + `completion_tokens` (real usage persisted
per turn; 0 for pre-usage sessions), `model` (last model change,
omitted when none), `unread` (read-time from `updated_at` vs
`last_read_at`), and `running` (from the run registry - the backend's
single truth for "streaming"; ALWAYS present, true or false, and
survives page reloads). Archived sessions drop out of the default list;
`GET /sessions?archived=include` returns them (the sidebar's archived
toggle).

### POST /sessions

Creates the session **first** (server-generated id, persisted before
the chat) and answers 201 with the same shape a detail GET returns.
The pre-created id is what `/chat` and the SSE reattach then use.

### GET /sessions/{id}

Full history + the same live state the rows carry. GET-response
messages additionally carry `created_at` (store-level write time).

### PATCH /sessions/{id}

List concerns only - accepts `{"pinned": true|false}`, `{"read":
true}`, `{"archived": true|false}`. All write the row WITHOUT touching
`updated_at` (pinning, reading, archiving are not activity; the time
buckets read `updated_at`). Pinned flag also via the row-actions;
branch/rename/export round-trip through `/branch`, PUT label, and
`/export`.

### DELETE /sessions/{id}

Removes the session and its messages (the webui confirms first).

### GET /sessions/{id}/events

SSE subscribe to the session's live run. **404 when not active** (never
started or finished - the client renders settled history). Live-only:
a subscriber attaching mid-run receives frames from attach time on;
what already happened is readable from the history/transcript
endpoints. Headers go out on attach, not on the first frame, so an
attach landing between two frames doesn't hang the fetch.

### GET /sessions/{id}/transcript

The render-ready item stream - the backend's final answer to "what
does this session look like": items (user, assistant, thinking, tool
blocks) already ordered, thinking merged, tool results attached. The
client's restore path is "render items"; no reload-side
reconstruction. Items carry the message's store row id (as a string)
to address branch points; live-tail items carry none.

Durations are the server's own measurements: a settled segment carries
`response_ms` (answer) or `thinking_ms` (reasoning), and an in-flight
one carries `elapsed_ms`, its elapsed-so-far. A client that remounts
mid-stream (tab switch, reload) counts on from the anchor instead of
restarting the meter at the mount moment; a running tool line has
always carried the same field, and a tool call emits no event of its
own, so the snapshot's age is added back to it on the way out - the
served anchor is the call's true elapsed-so-far, never the call-open
anchor the last event baked. A text segment a tool call FOLLOWS is
finished, so it ships settled - measured span, no running bit - for the
whole of the call even though the record is still open for the result:
the tool's wall clock bills to nobody, and a
remounted row must not tick off a window the accumulator closed.

An UNANSWERED tool line (the running call, and the yielded call whose
result re-enters as a later wake turn) also carries `started_at`, the
call's open wall clock (RFC 3339, UTC). A duration only describes the
instant the payload was built, and a yielded call emits nothing between
its conversion and its wake - the pane keeps that payload, so every
rebuild measured from the payload's build instant restarted the meter.
`started_at` cannot go stale: the reader derives `now - started_at` at
paint time (a reader whose clock sits behind the server's clamps at 0
rather than rendering a negative meter). Answered calls carry their
final durations and no stamp.

### GET /sessions/{id}/variants (+ POST/PATCH)

Branch-point metadata for the variant switcher; the select action sets
the active variant server-side (persisted via a `variant_select`
bookkeeping entry - survives reload). The body's `message_id` is either
a branch point (a message carrying sibling runs; an optional 0-based
`select` picks that sibling) or any conversation message (then the
selection resolves to the message's own run). Sessions without any
multi-variant point return an EMPTY list, not an absent key.

### POST /sessions/{id}/branch

Creates a child session through the store's branch machinery, then
appends one summary system row into the child. Read-time
the child inherits the whole ancestor chain as its active-path prefix.
501 without a store, 404 on an unknown parent, 201 with the child
session.

### GET /sessions/{id}/export

The session's ACTIVE PATH as JSONL - one `{"role","content"}` line per
message, identical shape to `omega export`. Served as an attachment
named `<session id>.jsonl`.

### GET /sessions/search?q=<term>

Unified FTS5 search over session labels, hygiene summaries AND message
content, deduped to ONE hit per session (label hits ranked first, then
summary hits, then content - each hit carries `title` or `summary` when
it matched that index). The term is
wrapped as the phrase-with-prefix
`"term"*` per FTS5 string rules - progressive typing keeps hitting
`"fib"` finds `"fibonacci"`). `200 []` on a missing/empty `q`; **400**
when FTS5 rejects the query itself; 501 without a store. Archived
sessions are excluded by default; `archived=include` keeps them (the
same param the list takes).

Each content/summary hit's `snippet` is a VERBATIM excerpt of the
stored content - a contiguous substring, byte-for-byte what the store
holds, with no highlight markers or synthetic `...` inserted. Where the matched terms sit inside the
excerpt rides
structured metadata: each hit may carry `matches` - byte offsets
(`{start, end}`) into the snippet. A verbatim consumer can therefore
strip nothing and trust the string; a canary/echo check against an
exact token compares the snippet (or `snippet[m.start:m.end]`) against
stored content directly. The same contract holds for the agent-facing
`sessions.search` tool: its output lines are a `[label]` prefix
(presentation formatting) followed by the snippet text - literal
stored content, brackets included only when the stored content really
has them.

## Config and board surfaces

### GET/PUT /settings

GET returns the knob schema + effective values (`agent.SettingsSchema`
groups: provider, server, store, compaction, runtime, skills, memory,
logging, approvals - the same surface the settings pane renders;
model slots ride typed pickers, approvals.mode is a select; no-store
cache headers). Every row of `provider.instances` rides with its
`api_key` MASKED (`****`) and never round-trips plain text.

Every knob also carries `default`: the value it takes when config.yaml
names no key - the built-in defaults with the `OMEGA_*` environment
overrides applied (the file itself is not consulted: a settings save
materializes every key, so a file-derived value would never differ from
the current one). The field is always present; `null` means no default is
known, which today is only `provider.model_name` (config requires it).
The settings pane's modified-dot and reset-to-default compare against
this field (settings tier 2a/2b).

`GET /settings?key=<dotted path>` answers ONE knob - the same knob
object as it rides inside its group - so a script client reads a
single value without decoding the group envelope. An unknown key is
404 `unknown setting: <key>`; an empty `key` param is ignored (the
full payload answers). The one-knob read is the same masked schema
the full read serves (`provider.instances` rows still ride `****`).

`GET /settings?scopes=1` answers the SCOPES half alone: the same
`SettingsSchema` envelope with `scopes` populated and `groups` empty,
so a client that re-reads the per-agent scopes after an edit pays for
that slice instead of the whole knob document. It is the SAME
structure cut at the wire - one `Settings` seam call, no second
registry - and the bare `/settings` read is unchanged. `?key=` wins
when both are present. Both slices exist because the launch reads one
value (`server.default_workspace`) and the settings pane's scope
refresh reads one list; neither renders the rest.

#### agent scopes (`scopes`, settings tier 3a)

The payload also carries `scopes`: one entry per agent home under
`<home>/agents/`, for the pane's agent tabs. The list always rides the
wire and is never null - an empty list (no agent dirs) means the pane
renders no scope strip at all. The main agent is never a scope: its
home is the home root and its config stays locked (the agents REST
edit endpoint answers 409 for it).

Each scope is `{name, groups[], error?}`. `groups` is the four
overridable knob groups in render order - `provider`,
`system_prompt`, `description`, `max_turns` - each with a roll-up
`overridden` and its `knobs[]`. Each knob is
`{key, value, overridden}`: `key` is the same dotted path the main
payload's knob uses, `value` is the EFFECTIVE value (the agent layer's
own when the layer names the key, main's otherwise, secrets masked
exactly like the main payload), and `overridden` is structural - the
agent's `config/config.yaml` names the key (a commented-out scaffold
line is not an override). A knob marked `overridden: false` inherits
the main group's knob with the same key, which is the pane's
differs-from-main base for its dot.

`max_turns` follows the runtime lane: the inherited value is the
serving agent's live turn cap, not the yaml file's, because a run is
capped by the live knob (the same hot-apply the settings pane's own
`max_turns` save rides). `error` is present only on a layer file that
could not be read or parsed; the scope then carries inherited values
and no override flags, and the field says so.

The write path does not live here: every scope write goes through the
agents REST edit endpoint (`PUT /agents/{name}`), unchanged.

PUT applies a **diff-only** values map keyed by the schema's dotted
knob paths (`provider.instances`, `compaction.keep_last`, ...) - note
these are not all literal yaml paths (the vision/title models are root
yaml keys exposed as `provider.vision_model` / `provider.title_model`,
and the four per-subsystem model slots - compaction, summarizer,
skills curator, approvals - are the same shape as
`provider.*_model`);
unknown keys are 400; `server.bind` and the agent scope's
`provider.api_key` are gated - config.yaml is their only door. A
`provider.instances` row's host is free text (no scheme forced, no URL
shape required) and its api key is write-only: the mask (`****`) or an
empty cell keeps the stored secret, a plain value overwrites it, and a
row renamed to a new name inherits the one dropped row's key. The
list itself REPLACES the config's rows on a save - any count, zero
included; `provider.serving` names the row the agent serves, and a save
that drops the picked row clears the pick (no serving provider - the next
run fails loudly, never a fallback). Knob
help lines note which apply on
restart vs hot-apply live (the provider rows, the http timeout and
compaction hot-apply; context
window help reports what startup auto-probed).

#### the config-file doors (`/settings/raw`, `/settings/reset`)

The whole-document pair the settings band's `config` chip drives - both
ride the SAME host `Settings` seam the knob endpoints do, so there is one
schema, one validator and one writer:

- `GET /settings/raw` - the config file as YAML (`application/yaml`,
  no-store). Every `api_key` VALUE is MASKED (`****`), by NAME anywhere
  in the document, and every other byte is the operator's own file:
  comments, key order, flow/block style. A file that will not parse
  answers the parse error rather than its text (an unmaskable document
  is a leak, not a read). This is the export surface.
- `PUT /settings/raw` - body: a whole YAML document, capped at 1 MiB
  (**413** above the cap, rejected before it is parsed or written: the
  cap refuses, it never truncates, because a YAML document cut at a
  top-level key boundary can still parse and would persist as a
  silently partial config). It is
  parsed exactly as `config.yaml` is parsed (built-in defaults, then the
  document, then `OMEGA_*`), validated by the same `Validate`, persisted
  by the same atomic mode-preserving writer, and hot-applied. Answers
  the refreshed knob payload (the `/settings` PUT shape). A submitted
  `****` at a secret path KEEPS the value on disk (the
  `provider.instances` round-trip law) - and a save whose on-disk
  document cannot be read is **400**, never a mask written out as the
  credential - and an `OMEGA_*`-supplied secret
  never lands in the file - clearing the line clears the credential, the
  way a text editor would. Because the writer marshals the whole
  `Config`, a raw save is normalized like every other settings save:
  comments and key order are not preserved. A document that will not
  parse or validate is **400** with the host's own sentence and leaves
  the file untouched.
- `POST /settings/reset` - restores the config defaults. The request
  carries NO body: the defaults are the host's (each knob's `default`,
  the same field the pane's per-knob reset compares against), so a
  client can never ship a second default set. Every knob that HAS a
  default is written through the knob save path, and the
  config.yaml-only doors are KEPT - `server.bind`,
  `provider.instances` (a reset would delete its rows and the secrets
  they carry) and `provider.model_name` (required, so it has no
  default). Answers the refreshed knob payload.

A host with no settings seam answers **501** on all three, like
`/settings`.

### GET /config/resolved (the resolved-state surface)

The read-only mirror of the config the serve actually runs: what a human
otherwise learns only by reading `config.yaml`, `LoadConfig` and the
provider capsule side by side. One GET, no write half, `Cache-Control:
no-store`; the webui's state tab renders it and re-reads on focus.

```json
{
  "config_path": "/home/omega/config/config.yaml",
  "serving": "work",
  "serving_row": {
    "name": "work",
    "type": "openai",
    "host": "http://work:1234",
    "api_key_mask": "****",
    "serving": true
  },
  "provider_rows": [
    {
      "name": "work",
      "type": "openai",
      "host": "http://work:1234",
      "api_key_mask": "****",
      "serving": true
    },
    {
      "name": "local",
      "type": "ollama",
      "host": "http://localhost:11434",
      "api_key_mask": "",
      "serving": false
    }
  ],
  "seats": [
    { "seat": "main", "key": "provider.model_name", "model": "gpt-5" },
    { "seat": "vision", "key": "provider.vision_model", "model": "" }
  ],
  "effective_hash": "<sha256 hex>",
  "raw_hash": "<sha256 hex>"
}
```

- `serving` is `provider.serving` verbatim (a row NAME); `serving_row` is
  the row it names, `null` when the pick names no row (removed or renamed
  away, or an empty stack) - the state in which the next run fails loudly.
- `provider_rows` is the whole stack in config order. `api_key_mask` is
  the mask token (`****`) when a credential is set and `""` when none;
  the key itself never rides this wire.
- `seats` lists the model slots as the config resolves them (`main`,
  `vision`, `title`, `compaction`, `summarizer`, `skills`, `approvals`).
  `model` is the configured word: `""` means the seat inherits (the
  surface renders each seat's own meaning), `"default"` means it follows
  the model the run serves - neither is a missing value.
- `effective_hash` is sha256 over the normalized config re-serialized
  through the same encoder a settings save writes; `raw_hash` is sha256
  over `config.yaml` as it sits on disk. Equal hashes mean the file IS
  what the machine serves; a difference is normalization, an `OMEGA_*`
  env override, or a hand edit - the drift a code read cannot see.

A host whose settings implementation carries no resolved face answers
**501** (`resolved config not configured`) - the same optional-seam floor
as `/instances` and `/settings`.

### GET/PUT /mcp/yaml (the servers document)

The MCP dock tab's form and the settings pane's MCP section are two doors
onto ONE file: `mcp.yaml` (`<home>/mcp.yaml`, else
`<home>/config/mcp.yaml`). `/mcp/yaml` is the text door, so a tab can
edit the document as YAML with no schema standing between the operator
and the fields.

- `GET /mcp/yaml` - answers `{path, source, writable, reason?, text}`.
  `text` is the file parsed to YAML nodes and re-rendered with every
  `env`/`headers` VALUE under `servers` masked (`****`): the top-level
  keys and the file header comments survive, entries render in the
  canonical block layout, and the unauthenticated wire never carries a
  token.
  `writable: false` + `reason` means there is no mcp.yaml to write -
  `MCP_SERVERS` supplies the list from the environment, or the config
  came from `mcp.json` (edit that source directly). A file that will not
  parse answers the reason with NO text (an unmaskable document is a
  leak, not a read); fix it in an editor, then reload. A home with no
  mcp.yaml answers an empty document and the path the first save will
  create.
- `PUT /mcp/yaml` - body: the whole document as raw text, capped at
  1 MiB (**413** above the cap, refused before it is parsed). It is
  parsed with the loader's own parser (what `omega mcp list` could not
  read is **400**, and the file stays untouched), every submitted `****`
  is swapped for the value the file holds now (a mask with nothing to
  keep is **400** - the mask is never written as the credential), and
  the document is written atomically and hot-swapped into the live
  bridge. Answers the re-read document, so the editor adopts what
  actually landed. Like every mcp.yaml write, the save lands the
  canonical layout: block style, the fixed field order (name, enabled,
  command/url, env, headers), and comments only above the top-level
  keys. A submitted document with two servers sharing a name is **400**
  (the loader's duplicate-name law), file untouched.

### /updates (the update channel)

One engine serves the CLI, the webui's settings pane, the status bar chip
and the desktop tray; these routes are its only wire face. A host that
mounts no engine answers **501**.

| route                    | body                                                                       | answer                                                                                                                |
| ------------------------ | -------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------- |
| `GET /updates/status`    | -                                                                          | the status body below                                                                                                 |
| `POST /updates/check`    | `{"channel":"stable"\|"nightly"}` (optional; the config channel otherwise) | the status after the release read                                                                                     |
| `POST /updates/stage`    | same optional channel                                                      | **200** with `state: "staging"`; the download keeps running in the background                                         |
| `POST /updates/finalize` | `{"force":true}` (optional)                                                | **202** and the process restarts itself; **409** `{"error":..., "state":...}` when nothing is staged or a run is live |
| `POST /updates/discard`  | -                                                                          | drops the staged artifact, back to `idle`                                                                             |

```json
{
  "state": "ready",
  "current": "v0.19.0",
  "available": "v0.20.0",
  "channel": "stable",
  "managed": true,
  "auto_check": true,
  "auto_update": false,
  "behind": 1,
  "progress": 100,
  "staged_version": "v0.20.0",
  "active_runs": 0,
  "receipt": {
    "version": "v0.20.0",
    "outcome": "rollback",
    "why": "health window failed after 30s: ...",
    "restored": ["omega.db", "config.yaml"],
    "at": 1780000000
  }
}
```

`state` walks `idle` -> `checking` -> `up-to-date` or `available` ->
`staging` -> `preflight` -> `ready` -> `finalizing`. `ready` means the
staged binary already passed its pre-flight copy-boot (health ok and
migrations green on a copy of the store), so finalize is legal. A pass
ends the process and the new build serves. A window failure reverts to the
old binary, and the receipt (persisted at `<data>/.update-receipt.json`)
names the version, the cause and what was restored.

`active_runs` is the live detached-run count. Finalize refuses without
`force` while it is non-zero: an opted-in auto-update never restarts a busy
home.

### GET/PUT /instances (the connection switcher's list)

The saved connection list the webui's status bar panel renders: the
bottom-left health dot carries the connected instance's name, and one
click opens the panel with that instance marked and the saved rows one
click away. It works in a plain browser against any `serve`, so it lives
in the shell ring, not in the desktop shell. The rows' durable home is
`config.yaml` under `desktop.instances` (the store's index is DERIVED - a
`/reindex` would throw a table there away), and the host writes them
through the same `Settings` implementation (`omegaSettings.Instances` /
`SaveInstances`), so there is one atomic writer, one validation pass and
one hot-apply.

A DESKTOP WINDOW does not read this endpoint. The window's own list is
the app's: its local home's `config.yaml`, answered over the raw message
channel (`{"omega":"instances:get"|"instances:save"|"instances:switch"}`)
and emitted back on the `omega:instances` event as
`{"instances":[...],"error":"","home":"<the local home's origin>"}`. That
is what keeps a page served by an older build - one with no switcher of
its own - listing and switching the app's connections, and it is why a
switch inside the window is the host's `SetURL` rather than the page's
navigation. A plain browser tab still reads `GET /instances` from the
serve it came from, and that body keeps its exact shape: a tab's own
origin is its home, so nothing is added. In both cases the
`omega.instances` localStorage cache is a paint-first copy of that one
source: a successful origin fetch never rewrites it, so a page on
another origin cannot replace the app's list with a server's empty one.

The page's SOURCE is decided once, by the injected runtime shim, not by a
mount-time read: an armed page reads the app's answer for its whole life
and an armed answer that fails or is refused keeps the cache (the panel
says the list is stale) - it never falls back to the serving server's
rows. A page the shim never reached reads `GET /instances`, as before.

`instances:switch` keeps its member name and its `url` field, but the
value is a row KEY, never a destination. The host resolves it against the
SHELL's own set - the saved list plus home - by exact normalized address
first, then by origin, and moves the window to the member's own spelling;
a miss (an address outside the set, a lookalike home, a non-http scheme)
answers the refusal on `omega:instances` with `error` set and the list
unchanged, and navigates nothing. The ruled clause: "an id already in the
shell's own list, never arbitrary URLs". `instances:save` is untouched:
it stays the settings pane's write surface, validated by
`core.NormalizeInstances`.

`home` is the desktop's own local origin - the origin the window was
launched on. It is DERIVED state: never a stored row, never written by a
save, never moved by a switch, and never supplied by a page. The message
door admits the four bodies above and none of them is home, a switch
rewrites the active origin only, and the tray holds the same value from
the launch, so a page can read it and cannot change it. A page that
ignores the member loses only its own default badge, never the route
home.

The list is WRITTEN in the settings pane (`desktop.instances`, a knob of
type `instances` beside the provider list) or by `omega settings set
desktop.instances '<json array>'` - both ride the same settings seam and
the same `core.NormalizeInstances` pass, so they land identical rows.
Inside a desktop window that knob's save goes to the APP's home instead
(every other knob keeps the active server), and a refusal answers on the
same event with the host's words. `PUT /instances` stays the wire for a
serve's own list; no new endpoint exists. The webui itself has no write
path of its own: the status bar panel only reads the list and switches.

- `GET /instances` - `{"instances":[{"name":"laptop","url":"http://127.0.0.1:8099"}]}`,
  never a bare array and never `null`. Rows come back normalized
  (name trimmed, scheme lowercased, no trailing slash).
- `PUT /instances` - body `{"instances":[...]}`, REPLACES the whole
  list, answers the normalized list. The rules are `core.NormalizeInstances`,
  the same function `Config.Validate` runs on a hand edit: name trimmed,
  non-empty, at most 64 characters; URL parsed with scheme `http` or
  `https` and a non-empty host, no spaces; a bare `host:port` takes
  `http` (the shorthand the settings editor accepts), and a bare
  non-http scheme is refused; a duplicate URL is refused (one row per
  endpoint); at most 32 rows. Any violation answers **400** with the row
  named and the file untouched.
- A host whose settings seam does not carry the list answers **501** on
  both methods - the same nil-safe floor `/settings` keeps.

A row added through the add-anyway hatch carries `"unverified": true`
(`core.SavedInstance`): the operator knows the address is real and it is down
right now. The flag is a note about the last check, never a verdict - a later
contact that answers makes the row healthy whatever it says, and an add whose
probe passes clears it. Both the settings pane and the status-bar panel render
the marker as text, with the reason in its tooltip. A payload that sets it to
anything but a boolean is refused.

### GET /instances/probe (does this address answer as omega)

Adding a connection is a commitment, so the settings pane asks the SERVE to
check the address before the row lands: a browser cannot read another origin's
`/health` body (this surface sends no CORS headers, by design), so the fetch has
to be the server's own. The route answers one envelope, always **200**, with
`Cache-Control: no-store`, and never writes:

- `{"ok":true,"url":"<normalized>","state":"omega","facts":{...}}` - `facts` is
  the health body as that instance served it (`status`, `uptime_seconds`, and
  the optional provider / database / last-error facts).
- `{"ok":false,"url":"<normalized, or the typed value when it never parsed>","failure":"...","reason":"<one line>"}`.

The checks run in order, and the first that fails is the answer:

- **syntax** - `core.NormalizeInstances` on one row: the same validator a hand
  edit and a `PUT /instances` ride. The reason is the validator's own sentence,
  so the pane can never accept a shape the file refuses.
- **unreachable** - `GET <url>/health` within 5s (3s to dial), no redirect hops
  followed (a hop is a different address than the one named), body read capped
  at 64 KiB, http/https only. DNS, dial, TLS and timeout failures land here,
  with the clamped cause in the reason.
- **not-omega** - anything that is not an object carrying `status: "ok"` and a
  numeric `uptime_seconds`: a foreign JSON body, an SPA page (200 and HTML), a
  403 without the guard's sentence. The reason names the code it answered with.
- **guard** - a 403 carrying the Host guard's own sentence IS an omega instance
  refusing the NAME it was called by. Its own class, because folding it into
  not-omega would report a real server as not one: the reason names the host and
  the cure (that box needs a build with the own-name allowance, or
  `<host:port>` in its `server.public_hosts`).

This route fetches an operator-typed address, so it deliberately does NOT borrow
`/attach-image`'s internal-address refusal - a tailnet or LAN address is the
whole point of the list. Its guards are the four classes above plus the shell's
Host/Origin guard, and loopback stays the default bind.

A build with no probe route answers its SPA catch-all instead: **200** with
HTML. The client reads a body that is not this envelope as `no-route` ("this
server cannot check addresses (its build predates the check)") - never as a
pass, and never as a guessed colour.

### GET /instances/status (one batch read behind the list's dots)

The status-bar panel and the settings pane paint one state dot per saved row:
green (healthy), orange (warning), red (error), or a hollow ring (unverified).
The dots are fed by ONE stateless batch read - the URLs come from the CLIENT,
not from the serving host's own list, because a desktop window's list lives in
the app and a page served by a remote must never be handed dots for that
remote's empty list:

- `GET /instances/status?urls=<a>&urls=<b>` answers
  `{"rows":[{"url":"<normalized>","state":"healthy|warning|error","failure":"<class, when the probe refused>","reason":"<one line>","facts":{...}}]}`,
  `Cache-Control: no-store`, one row per unique address in first-ask order. The
  probes run four at a time under the same 5s per-address bound as
  `/instances/probe`, so one dead row never delays another's verdict. An empty
  query answers `{"rows":[]}`; past the 32-row list cap answers **400**; a
  malformed address is that row's own `error` (with `failure: "syntax"`), never
  the whole request's. The route never writes and never caches.

The state law is `api.InstanceState` (agent/api/server_instances.go), stated
once:

- **healthy** - the probe answered omega and neither `provider.reachable` nor
  `database.healthy` is `false`. A fact the body does not carry is unknown, not
  degraded.
- **warning** - omega answered, and a SOURCED fact is `false`.
- **error** - nothing answered, or an answer that is not omega (a wrong address
  in the list - the row is telling the truth).
- **unverified** - the row carries the hatch flag AND nothing answered. The flag
  lives in the app's own list, never on this wire, so the pane applies it: it is
  the ONE place that can turn "no answer" into the neutral ring.

A not-omega ANSWER always wins over the flag (we know what it is, and it is
wrong); the flag only softens NO ANSWER. `last_error` is deliberately not a
colour input - it is a historical fact, so a row would sit orange forever; it
stays in the row's tooltip with the reason. The client polls on panel open
(immediately, then every 30s) and stops on close: a shut panel costs no traffic.
A build without this route answers its SPA catch-all, and the client then paints
no dots and one muted note ("states not checked (this server's build predates
them)") rather than a guessed colour.

The client never fetches a remote origin (CORS): a browser tab's switch
writes the `omega.instances` localStorage cache's `lastUsed` and
navigates, which reloads the window exactly as a browser does when the
origin changes. Inside the desktop window that switch is the host's
`SetURL`, and the window's next page asks the app for the list again.

### The registry-browser toggles and the agent editor

- `GET /disabled` - the folded state of the registry-browser
  namespaces (skills, tools, agents) as the config `disabled:` fold
  carries them.
- `PUT /disabled/skills|tools|agents` - body `{"name": ...,  "enabled":
true|false}`; the write lands in config.yaml's `disabled:` fold and a
  live toggle re-reads the seams. One refusal stands above the fold:
  `PUT /disabled/agents` for the default agent answers **409**
  ("the default agent cannot be disabled - it must always be on") and
  leaves config.yaml untouched.
- `PUT /agents/{name}` - the node-preserving agent DEFINITION layer
  editor (0.17.3 make-over). The field set is the whole agent:
  `description`, `system_prompt`, `provider` (`instance` + `model_name`),
  `max_turns`, `toggles`, `skills_allow`, `inherit`. Absent/nil fields
  leave the layer untouched; the default agent answers 409
  (`ErrAgentConfigLocked`). Sits beside the Agents tab's expansion
  editor.

  The laws the write lane enforces:
  - **Secret-free provider.** `provider.instance` names an instance
    from settings; `provider_type`, `host` and `api_key` are retired
    fields and answer **400** with the law spelled out (an old client
    fails loud instead of silently dropping a value).
    `provider.instance: default` (or empty) is the host's own
    `provider:` section.
  - **Always off.** `toggles` is the ENABLED capsule list; an empty or
    absent list enables nothing beyond the locked pair (agent-loop +
    provider, which are not toggleable and are **400** if named).
  - **Subset.** A capsule the host's `disabled:` fold names answers
    **400** - an agent can only enable what its host has enabled.
  - **Skills allowlist.** `skills_allow` names visible skills (own,
    shared, and main's own when `inherit.skills` is on); an unknown
    name answers **400**, and an empty or absent list means NO skills.
  - **Inherit-as-disabled.** `inherit` (a block of `skills`, `soul`,
    `user`, `memory`) is off by default; enabling a kind MATERIALIZES
    a copy of main's artifact into the agent home and never clobbers a
    file the agent owns.
  - `max_turns` is a JSON **number** written as a yaml int (`0` = no
    cap; absent = inherit); a negative answers **400**.
  - `unset` is the RESET verb: an array of dotted knob paths
    (`description`, `system_prompt`, `provider.instance`,
    `provider.model_name`, `provider.type`, `provider.host`,
    `provider.api_key`, `max_turns`, `toggles`, `skills.allow`,
    `inherit`). The four provider keys are the LEGACY layer vocabulary:
    writing them is refused, unsetting them scrubs a pre-merge layer. Each named key pair is deleted from the layer file,
    every other key, comment and style stays byte-intact, and a
    `provider` block left with no sub-keys is removed with them. The
    legacy secret keys stay in the vocabulary only as a scrub verb -
    writing them is refused. Unknown names and a key both set and
    unset in one request answer **400**.

- `POST /agents/{name}/canonical` - the roster row's click. It answers
  the agent's CANONICAL chat - the one permanent conversation the id
  names (`canonical` for the default agent, `<agent>-canonical` for a
  home) - and MINTS the next generation when the home holds no live one,
  either because the agent never ran or because the human archived the
  last canonical. Archive is RETIRE: the retired row stays archived and
  unreachable from the roster, and `-2`, `-3`, ... take its place. The
  most-recent session is never the target: it moved with every run and
  was usually a conversation the human owned in their own session list.

- `POST /agents` - create. A bare body (`name`, `description`)
  scaffolds an empty always-off home; `inherit_from` names a source
  agent (or `default`) and MATERIALIZES a clone instead. The clone is
  the source's whole home, copied - never linked - so clone-then-delete
  IS the rename path: the entire `config/` directory (the definition
  layer plus the hand-owned `crons.yaml` schedules), the skill tree,
  `user.md`, `memory.md`, `soul.md`, and every store in the source's
  `data/` (`omega.db` sessions, `notifications.db`, `kanban.db`,
  `ledger.db`). A session store's files are copied as files and its
  index through SQLite (`VACUUM INTO`), never a live WAL database
  byte-copied - that is a torn snapshot. The copied store's sessions
  are then re-tagged to the clone. A clone
  of `default` is the same copy minus the home config - that file
  carries the provider secret, and an agent file holds none - so the
  clone starts on the scaffold template; main's `crons.yaml` travels only
  when it is agent-home-legal (a job authoring `agent:`, carrying a
  `deliver:` target, or pinning `skills:` is refused BY NAME, because the
  cron loader treats each of those inside an agent home as a fatal load
  error - never copied and then dropped silently). Any failure after the
  scaffold removes the destination: folder presence is registration, so a
  half-built home never becomes a phantom agent. There is no
  rename-in-place route.

- `POST /sessions/{id}/new` - what `/new` means for ONE conversation.
  `{"kind":"fork"}` for a row the human owns: nothing is written and the
  shell opens a fresh tab, exactly as `/new` always did.
  `{"kind":"compacted"}` for a Machinery-Owned row (`machine_owned` on
  the session; an agent's canonical chat): the relationship is the
  point, so the conversation compacts instead of forking. The transcript
  keeps every row; the compact appends a `compress` tool call plus its
  result at the tail and records a context block (`from`/`to`/`keep` row
  ids) the next run derives its provider context from. The answer's
  `compacted` is the number of messages the compact took out of the live
  context and `summary` says whether a summary was actually written (a
  compact with no summary writes nothing - dropping the middle with
  nothing in its place costs more than it saves). Same id before and
  after.

- `DELETE /agents/{name}` - delete the HOME (0.17.3 make-over ruling
  2), sessions included: the definition file, the persona files, the
  agent's own skill tree and its own store directory all go as one
  step, so no half-deleted folder keeps registering an agent (folder
  presence IS registration). The session count is read BEFORE the
  removal and answered in the receipt - `{"deleted": "<name>",
"sessions": N}` - which is the number the panel's confirm dialog
  named. The default agent answers **409** (its home is the daemon's
  home), an unknown agent **404**, a malformed name **400**. A name
  left behind in the host's `disabled: agents:` fold is config litter,
  never an orphan home: it matches no directory, so it registers
  nothing.

### /boards (multi-board registry)

- `GET /boards` - the board registry, the current board flagged.
  `POST /boards` (`{"name": ...}`) creates one; `PATCH /boards/{name}`
  (`{"name": "<new>"}`) renames it in place; `DELETE /boards/{name}`
  removes a board **including the default and the current one** - the
  only guard left is the card precondition: a board holding a live card
  (any status but archived) is refused with a 400 carrying the count,
  while archived cards ride out with the board. There is no force. Zero
  boards is a legal registry: deleting the current board hands the
  pointer to the earliest survivor, and deleting the last board leaves
  none (the panel renders its create-board empty state, and the first
  board created afterwards claims the pointer).
  Registered by the capsule while the module is mounted (see module
  REST above); an error from the handler is the capsule's own answer
  (single-board implementations stay legal).

### /tasks (kanban)

- Every task route takes `?board=<name>`; the empty value is the
  current board (the is_current row in the one kanban.db, CLI:
  `omega kanban board use <name>`). There is no cross-board mutation
  endpoint: a PATCH moves a card inside its board only, switching
  boards is a pointer operation, never a card op.

- `GET /tasks` - list rows in board order (the column's drag order,
  newest-first fallback); `?status=` filters. The EMPTY value lists the
  active board: every status but `archived` - the default list is not
  an archive dump. `?status=archived` lists the
  archive, `?status=all` lists everything. The board grid module UI
  requests `all` deliberately (it renders the archived column).
  `?scope=all` lifts the read out of one board: every board's cards in
  one answer, each row carrying the `board` it lives on (the grid's
  all-boards search scope - the board view addresses a card by
  (board, id), so a mixed list must say which board a row belongs to).
  A board-scoped read carries no `board` field at all.
- `POST /tasks` - create; `title` required, unspecified status defaults
  to `triage` in the store. A fresh card lands on top of its column.
- `GET /tasks/{id}` - the task plus its thread (comments + events).
- `PATCH /tasks/{id}` - any legal status transition; PATCH pointer
  fields distinguish "set to this value (possibly empty)" from "leave
  alone". An `after_id` body is the drag-order slot instead: the card
  moves to `status` ("" keeps the column) and lands after that sibling
  ("" = top), the target column resequencing to dense positions - the
  order survives every reload. Requires the store to implement the
  `Reorderer` capability (the kanban store does; without it the PATCH
  answers 400 and the board refetches, the card snapping back).
- `POST /tasks/{id}/comments` - add a comment; an ABSENT author is
  `"web"`, so the board can tell a human UI comment from an agent tool
  comment.

All registered by the capsule (`harness/kanban/rest.go`) and served
from the live registry - absent module, unregistered path (the SPA
catch-all answers it).

#### The batch contract (the `kanban.batch` tool's `operations` array)

The batch is ATOMIC on the mounted store: the whole
`operations` array runs inside one SQLite transaction (the `Batcher`
capability) - every operation applies or none does, and a failed batch
rolls back the operations it already applied, so no create inside a
failed batch survives to orphan on the board. The failure report reads
`failed at operations[N]: ... (batch rolled back, M applied
operations reverted)`. In-batch referencing rides the same machinery:
an operation's `id` may be `LAST` (the task the most recent create in
the batch made) or `#N` (1-based, the task created at
`operations[N-1]`, matching the numbered result lines). References are
validated BEFORE anything applies - a malformed or forward-pointing
reference fails the whole batch at the door with zero side effects.
Done-notifications flush only after the batch commits; a rolled-back
batch emits none. A board whose provider lacks the `Batcher`
capability keeps the fail-forward semantics honestly reported (applied
ops stand, no rollback claim). Create-then-act in one call is the
intended shape:

```
kanban.batch {operations: [
  {action: create, title: "ship it"},
  {action: comment, id: "LAST", body: "opened by the pipeline"},
  {action: complete, id: "LAST"}
]}
```

### Finished things (notifications)

- `GET /notifications` - records newest-first (`?unread=1` filter,
  `?limit/?offset` paging, default 50, cap 200); the payload carries the
  live unread count over the whole set, not the page.
- `POST /notifications/read` - mark one (`{"id": N}`; a ghost id 404s)
  or everything (`{"all": true}`).
- `DELETE /notifications` - clear-all: every record drops (the webui
  tab's button); the reply carries `{"ok":true,"cleared":N}`.
- `DELETE /notifications/{id}` - clear ONE record (the row menu's
  Clear); a ghost or malformed id 404/400s, the reply carries
  `{"ok":true,"cleared":1}`.
- `GET /notifications/events` - SSE: each subsequent emit becomes one
  `notification` frame.

These routes STAY (settled Q6a): they are the capsule's public REST
surface. The module's view-model rides the canvas (arc 4b): the list
panel and the toast panel appear on `GET /ui/canvas`, every emit pushes
a toast delta, and row mark-read actions dispatch through
`POST /ui/actions` with `{"id": N}` args. The webui renders toasts from
the canvas, not from this SSE route, and so does the desktop tray (it
subscribes to the active instance's push channel - see the push channel
section). All answer 501 when the
notifications seam is not mounted - removing the module removes the
panels, the toast events and this surface together.

### Observability (event ring + log tail)

The `observability` capsule owns the two reads behind the webui logging
tab. Both are GET-only; both die with the capsule (a disabled module's
paths answer 404 at the module mux), and neither exports anything - no
OTLP, no exporter, no telemetry dependency (OTel is a
future concern, deliberately out of v1).

- `GET /observability/events` - the structured run-event stream, read
  from a bounded in-process ring (1024 records, oldest dropped). Each
  row: `seq` (monotonic, the client's ordering key), `time`
  (RFC3339Nano UTC), `session`, `origin` (the run's surface -
  `gateway` for an HTTP-channel run, `cron`, `delegate`, `interactive`;
  absent when the host declared none), `type` (`agent_start`,
  `turn_start`, `turn_end`, `tool_call`, `tool_result`, `stream_end`,
  `agent_end`), `level` (`info` / `warn` / `error`), `tool`, `turn`,
  `duration_ms`, `summary`, `error`. Filters: `?session=<id>` (absent =
  every session), `?level=error` (errors only) or `?level=warn`
  (warnings and errors; `all` / `info` = unfiltered - an unknown value
  is a 400, not a silently empty page), `?limit=N` (default 200, cap
  1000; the page is the newest N matches, returned oldest-first). The
  body also carries `returned`, `buffered` and `capacity`, so a client
  can tell "nothing yet" from "the ring rolled over while you were
  away". The origin is a RUN property: every record of a run carries
  the surface that started it.
  Sessionless runs (title generation runs detached from the
  conversation, a one-shot CLI run) carry no session and appear only in
  the unfiltered view - the session filter never has to guess.
  Durations are DERIVED, never measured: a turn's start→end span and a
  tool call's call→result span, both paired in-process (`duration_ms`
  is absent when nothing could be paired). Levels are derived too:
  `stream_end`/`agent_end` errors and `IsError` tool results are
  errors, a `cancelled`/`max_turns` finish and a `length`-capped
  stream are warnings. Token-level stream chunks are not recorded -
  the ring stays structural.
- `GET /observability/logs?lines=N` - the tail of the log the running
  process writes (default 200 lines, clamped 1..2000, 512 KiB read
  window), as `{"path": ..., "lines": [...]}` with the lines verbatim.
  404 when there is no log file (logging disabled, or a logger without
  a readable path). This is the secondary view: the disk side of the
  picture, and the only history across restarts. The shell's
  `GET /logs` (plus the subscription-gated `logs` socket topic that
  feeds it deltas) stays the raw-tail wire, and no shipped UI consumes
  it - the client half retired with the pane: the Logs tab reads the
  capsule's own route above.

The ring is fed from the run event spine through the session-attributed
observer (`core.SessionEventObserver`): the spine's events carry no
session, so the capsule subscribes through the shape that receives the
run's session id alongside each event. Recording stops when the capsule
dismounts (its lifecycle handle's Stop) - the leftover subscription
costs one atomic read per event thereafter.

### POST /attach-file

`multipart/form-data`: one `file` part plus an optional `session_id` text
part. PART ORDER IS LOAD-BEARING: the handler reads the parts in wire
order, so `session_id` must precede `file` - reversed, the bytes stage
under `_pending` and only `/chat`'s relocation moves them into the
session dir. The bytes are written into the session's upload directory
(`<home>/uploads/<session_id>/`), or - when no session id is supplied, as
on a draft chat - into `<home>/uploads/_pending/<token>/`; `/chat` moves
a staged file into the session's directory as soon as the id exists and
rewrites the reference before the turn is persisted. The answer is the
reference record `{kind, name, size, path}` (kind = the lowercased
extension without its dot, `file` when the name has none); the client
echoes it back in the user message's `attachments` array, which is what
the store persists.

One file per request, 10 MB per file (the same class as the image cap;
413 past it). No content is sniffed, extracted, inlined or parsed on
this lane - the answer is a reference, a path the agent opens with its
own tools.
Path rule on `/chat`: every `attachments[].path` must resolve to a
regular file inside `<home>/uploads/` (symlinks resolved, traversal and
anything outside the tree refused with 400).

What the agent sees (`agent/loop/attachments.go`): the reference rides
the message untouched through the store, the transcript and the
provider wire, and is rendered into the model-facing content of that
user message at each provider call - one block per attachment:

```
--- attached file ---
name: report.csv
type: csv
size: 220 bytes
path: <home>/uploads/<session>/report.csv
content:
a,b
1,2
--- end attached file content ---
```

`name`/`type`/`size`/`path` mirror `core.Attachment`. The `content:`
section is the ONE inlining exception: `.md`, `.txt`, `.csv` and
`.json` under 8 KB are inlined so the agent answers without a tool
round trip; every other file (pdf, archives, oversize or non-UTF-8
text) closes the block after `path:` with `content: not inlined - read
it with files.read`, and no path allow-list is needed - the uploads
tree is reachable by `files.read` with an absolute path. The rendered
copy is per call and never persisted.

### POST /attach-image

Body `{"url": "<http(s) URL>"}`. The SERVER fetches the bytes (the
webui never fetches cross-origin itself), sniffs the magic bytes, and
answers `{media_type, base64}` in the AI image shape the client then
rides through `/chat`. The internal-address guard (loopback, link-local
incl. cloud metadata, RFC1918, Tailscale CGNAT) runs on the first hop
AND on EVERY redirect hop - a public 302 pointing back into loopback or
the LAN aborts the fetch. 400 on non-http(s) URLs, oversize bodies, or
a guard hit. IP-literal guard only; hostnames resolving internally are
the known ceiling.

### GET /themes

The parsed theme files from `<home>/themes/` (token overrides +
`name`/`base`). A file that fails to parse rides along with `Error`
set and no tokens, so the picker can flag it; hot folder polling picks
up edits without restart.

## Read-only inspector surfaces

- `GET /tools` - the tool inventory (name + description). The bare
  read is the agent's executable registry the chat loop consumes:
  disabled tools are absent. `?disabled=1` is the fold-aware
  management read the settings tab rides: the same union
  before the fold filters it, each entry stamped with the fold's
  verdict (`disabled: true`), so a disabled tool keeps its row and
  its re-enable toggle.
- `GET /cron/jobs` - the job definitions (name, kind, schedule or
  minutes, resolved deliver target, agent, model, file, enabled, next
  fire time), sorted by name; an empty list when cron is unmounted (a
  normal state, not 501). `agent_owned` is the file-ownership mark:
  true when the job's yaml lives in an agent home's own
  `config/crons.yaml`. `agent` alone is ambiguous - the owning home's
  name on a wake row, the authored `agent:` on a main-home job - so
  the editor's read-only refusal and the toggle's state key
  (`<agent>/<name>` for wakes, the bare name for main) both read the
  mark. `running` is the live-fire mark (true while that job's turn or
  wake is in flight); it is what the row's Stop run row gates on.
- `POST /cron/run` (`{key}`) - start ONE fire now, in the background.
  A manual fire bypasses the `enabled:` flag (the operator asked for
  this occurrence) and a fire already in flight is a 409, never a
  queue; a manual fire leaves the catch-up ledger alone (it is not a
  covered scheduled time) but still lands the last-status record.
- `POST /cron/stop` (`{key}`) - cancel the fire in flight for that key;
  idle is a 409, an unknown key a 404. Both routes answer the fresh job
  set (the toggle's one-response contract), so the caller paints the
  live mark it landed.
- `GET /skills` - name + description only; skill content, directories,
  and the prompt section never ride the wire.
- `POST /skills/archive` (`{name}`) - the reversible exit: the folder is
  backed up into `.curator/backups`, an `archive` ledger row is appended,
  and the folder moves into `<skills>/.archive/<stamp>-<name>`; the
  answer is the fresh listing, so the row leaves without a refetch.
- `GET /skills/export?name=` - the whole skill folder as a
  `application/gzip` tar.gz attachment (`<name>.tar.gz`, `Content-
Disposition: attachment`), references included.
- `GET /logs?lines=N` - tail of the omega log (default 200, clamped
  1..2000, 512 KiB read window); 404 when there is no log file
  (logging disabled).
- `GET /files/browse` + `GET /files/read` - the process working
  directory for the webui inspector: read-only, GET-only, 64 KiB
  preview cap, and the path guard is the traversal set (absolute
  paths, empty segments and only `.` / `..` rejected - dotfiles list
  and read like everything else) plus
  symlink-containment. `/files/read` carries `mime` for every file
  (sniffed from the bytes) and `size` (the full size on disk); the
  viewer branches on the mime: `image/*` -> `<img>`,
  `application/pdf` -> the browser's native viewer in an iframe,
  otherwise text, with a binary flag keeping the no-preview state.
- `GET /files/raw` - the mime's byte face: raw
  bytes for `image/*` + `application/pdf`, under the read surface's
  exact root jail. `?download=1` is the download lane: any file serves
  as `Content-Disposition: attachment` (never rendered as a document).
  Anything still renderable-unfit answers 400, missing files 404; the
  response is `Content-Type: <mime>`, `nosniff`, byte-identical body.
- `POST /files/write` + `POST /files/mkdir` - the Files tab toolbar's
  write half (add file / add folder), same root jail and guard,
  POST-only bodies.
- `POST /files/rename` (`{path, name}`) + `POST /files/delete`
  (`{path}`) - the file tree row's two verbs, under the same root jail.
  Rename edits ONE leaf in place (no separators, no traversal; a dotfile
  is an ordinary row, so `.env` -> `.env.bak` is fine; the target's
  existing leaf is a loud 409, the source must exist). Delete
  removes a file or a folder; the workspace root itself is refused. A
  directory row renames and deletes like a file row - the tree's own
  confirm (the armed second pick) is the delete's gate.

## Commands (the slash palette's server surface)

The webui's `/` command palette rides two endpoints.
Slash commands run LOCALLY and never hit the agent - the command law,
same registration seams:

- `GET /commands` - the extension command registry
  (`ctx.Commands`): name + description + args per row. Skills are NOT
  here - they ride `/skills` and the palette renders them as
  `/<skill-name>` rows itself.
- `POST /commands/dispatch` - body `{"name": "/<command>"}` (plus
  optional `"args"`, plus optional `"session_id"` - the invoking
  surface's session; the palette sends the tab's own, so a
  session-scoped command acts on that tab instead of demanding the id
  in its args). Resolution order: a
  registered extension command executes through the chain-on-miss
  `ctx.CommandHandler` (rewired at boot and on every live module
  toggle) and answers `{"kind":"command","text":...,"actions":[...]}`;
  `actions` carries only intents a host in this repo RUNS (the dispatch
  consumes `run_compact` itself - every other intent a capsule used to
  declare was dead, so the store's session verbs now answer text and
  ship none);
  if no command matches and the name resolves to a skill, it answers
  `{"kind":"skill","name":...,"content":...}` - the content the client
  arms as a System preamble on its next send. Unknown names are 404,
  non-slash
  names 400, a missing handler 501. A registered command whose owner
  refuses answers 500 carrying the owner's own message - only an
  explicit miss (`core.CommandMiss`) reads as 404, so a refusal never
  masquerades as an unknown command. Dispatch is a local execution
  surface: it never enqueues an agent run.

## Canvas (view-model)

The web half of the canvas contract (arc 3b): the webui loads the
snapshot, then applies delta frames; actions go back through the pipe.
The per-module REST routes stay; these two endpoints are additive.

- `GET /ui/canvas` - the current panel snapshot of every mounted
  module, one JSON array of panel descriptors verbatim (`id`, `title`,
  `kind`, `payload`, `actions`). Mount order, panel ids sorted within
  a module. Nothing mounted is a 200 with `[]`, not an error.
- `POST /ui/actions` - the one action pipe. Body: `{"module",
"action", "args"}` (module-qualified, `args` raw JSON verbatim).
  Routes through the canvas runtime to the capsule's registered
  handler - zero per-module code. **404** on unknown module or
  unknown action (route failures read as 404s, never 500s); the
  handler's own error is a **500**; success returns the handler's
  result as `{"result": ...}`. Non-POST/GET method mismatches are 405.

The chat panel (chat-last 1/3, sharpened by 2b): the conversation itself
is a canvas surface - one chat panel per live frontend, module-owned.
In a `serve` process the `chat` panel (module `http_channel`) rides the
snapshot (`GET /ui/canvas`) and `view_model_delta` frames on the run
streams: its payload is the focus session's message rows (`session`,
`running`, `rows` - role, content block, status per row), snapshots
cover the newest 40 rows, streaming tokens batch onto
`view_model_delta` at the cadence and structural stream events flush
immediately. A persisted row also carries its wall clock (`time`, the
store's `created_at`; absent on the in-flight rows a run has not landed
yet) - the same stamp the transcript wire serves, so a renderer computes
a turn's total from its two ends and the live pane and a reload agree on
the number. A running tool call re-pushes on the cadence on its own
(the call emits no event until its result): its row carries a fresh
`elapsed_ms` throughout, so a remounted pane anchors at the call's true
elapsed. That repaint answers only for the session that owns the panel -
it stops the moment another conversation takes the panel over, and it
stops before the exit flush, so a finished run never repaints a running
panel. A YIELDED call (past the loop's inline budget) is the one row
with no repaint at all - its run ended, so nothing re-pushes the panel
until the wake - and its row therefore carries `started_at` (the call's
open clock) beside `running: false`: the reader derives the meter from
that stamp at paint time, so a pane rebuilt from the still-cached
payload (a dock-tab switch) counts on instead of restarting at zero.

Its actions (`stop`, `retry`, module `http_channel`) route
through the pipe and serve the same faces the REST routes serve. The
registration is Start-gated: the panel exists only once a channel
actually starts - a process that never serves carries no dead http
chat panel. The `/chat` REST + SSE API
surface stays untouched - the panel is additive for canvas renderers.

## The push channel (`GET /ws`)

One websocket per browser connection, and every live update is a typed
topic on it (design of record
`Workshop/omega/websocket-channel.md`). The socket replaces the webui's
polling: no shell view polls a GET route on a cadence beside it (the
kanban board's 5s `GET /tasks` and the logs pane's tail both died with
their panels). One module pane is the exception and polls
on purpose: the observability tab re-reads `/observability/events` every
5s while it is mounted (`harness/observability/ui/rows.ts`, `REFRESH_MS`),
because the closed topic set carries no observability topic - a topic
there would be an engine change (`docs/webui.md`).

**One hub per process.** The fan-out is bound once per process, never
per bind: a multi-bind server (several `server.bind` addresses) wires
every bind's `/ws` to the same `SocketHub` (`BindSocketHub`, the same
binding the run registry follows at channel start), so a frame any bind
publishes reaches every connected browser. Per-bind hubs served each
bind's clients from its own subscriber set - a browser on one bind
never saw a frame published on another.

**Events are hints, state is truth.** Nothing is buffered or replayed
server-side. On close the client reconnects with backoff, does one
`GET /health`, and refetches the visible panes through the ordinary GET
routes - which stay complete and authoritative. The socket is never the
only way to read a fact.

A module pane may render beyond a panel's view-model (the kanban board
carries bodies, priorities and drag positions the `tasks` panel does
not), so the canvas topic has a window seam of its own: every applied
panel delta is republished as `omega-canvas-delta` from
`webui/app/composables/canvas.ts`, and the reconnect catch-up fires the
same event with the reset id so such a pane re-reads its own REST route.
A delta that landed while the socket was down is never replayed, so
without that pulse the pane would stay stale until some later mutation
happened to fire.

The client half (`webui/app/composables/socket.ts`)
owns one connection per page load: it subscribes to the five topics it
speaks, `chat`, `chips`, `canvas`, `runs` and `health` (the server's
sixth, `logs`, has no client consumer - see below),
reconnects on an exponential ladder (0.5s doubling, 15s cap, jitter),
and runs a quiet-wire check - 15s without a frame while the health topic
beats every 5s means a half-open socket that will never fire `close`
(a wifi flap, a suspended laptop, the devtools offline toggle), so it is
cut by hand and the ladder rebuilds it. That budget is a DEADLINE
measured from the last frame: a check that finds the wire alive re-arms
for the remainder, never for a fresh whole budget, so the cut lands
within one budget of the final frame. A full-budget re-arm instead let a
dead wire sit undetected for up to 2x the budget (30s), longer than the
outage a reconnect catch-up is given - the half-open socket then revived
with the network and the catch-up refetch never ran.
The cut also hands recovery to the ladder ITSELF: a half-open socket's
`close` event is not a promise. Measured under `ab set offline` (both
agent-browser 0.26.0 and 0.42.0), `close()` was called at 15-16s of
silence and the close event stayed absent for the entire outage - it
only landed when the network returned, and a client that waits for it
sits dark with no timer armed (no reconnect, no catch-up refetch, a
stale pane, journey 111 red at 45s of polling). So the deadline tears
the socket out of the client's hands and schedules the ladder at once;
the browser's late close is ignored by the stale-socket guard in
`onclose` (pinned by
`test/socket.test.ts` "the ladder runs even when the dead socket never
reports close").
That timer is the liveness
heartbeat, not a poller: no GET repeats on a cadence anywhere in the
shell (the one repeated GET in the product is a module pane, the
observability tab's 5s ring read, see above). The `chips` topic feeds
the pending chip's live tail; `runs`
edges clear the pulse and wake an awaiting yielded call; `canvas` feeds
the panel store and the toast funnel; the verdict list has no topic of
its own and is refetched on the `verdict_issued` issuance frame, chat
call/turn edges, run edges and reconnect (the issuance frame is what
makes a smart-gate card visible at all: the gate registers its card
after the call-edge window and the frozen run emits no further edge
until the answer).

The sixth topic, `logs`, is **subscription-gated** and
has NO client consumer. It carries only the lines appended to the log
file since the previous frame - the snapshot half stays `GET /logs` (200
lines), and the pane that appended the deltas onto it retired with the
raw-tail view. The client half went after it: the topic in the webui's
set, the dispatch case, the pane
counter, the subscribe gate and the two window `CustomEvent`s that
bridged pane to shell. Nothing dispatched the pane's request any more, so
the counter sat at zero, the topic was never subscribed and the forward
had no listener - dormant plumbing on the shell's setup path, which a
reader reads as a live seam. A `logs` frame now reaches this client as an
unknown topic and drops. The wire is unchanged and keeps its Go pins
(`TestPushLogDelta`, `TestFollowLogsPublishesAppends`,
`TestSocketLogsTopicGated`), so a future raw-tail view re-wires
deliberately against a topic that is still honest.

**The desktop tray is the socket's second client.** `cmd/omega`'s notice
consumer (`desktop_notify.go`) dials the instance the window is showing -
the local home or a saved remote - and subscribes to `canvas` and `health`
only. It toasts the canvas toast panel the notifications capsule pushes
(payload = the record verbatim, the same funnel the webui's feed reads) and
ignores every other frame; the health beat is what its read deadline leans
on (a wire silent past 20 s is half-open and re-dialed). The ladder is
0.5 s doubling to 15 s and resets on a healthy open, so a remote killed and
restarted reconnects without an app restart; a connection switch re-dials
within a second instead of waiting for the old instance to go quiet.
`api/notices_toast_wiring_test.go` pins the capsule -> canvas -> wire shape
the tray reads.

### Frame envelope

Every pushed frame is one JSON text message:

```json
{"topic": "chat", "session": "s-1", "event": "response_chunk", "seq": 42, "data": {...}}
```

- `topic` - one of the six below (the closed set).
- `session` - the conversation the frame scopes to; absent on the
  global topics (`canvas`, `health`, `logs`).
- `event` - the chat topic's SSE event name (`response_chunk`,
  `tool_call`, `tool_result`, `turn_end`, `agent_end`, `error`,
  `view_model_delta`...) plus `verdict_issued`, the one chat-topic name
  that is not an agent event: the verdict hub pushes it when a card
  REGISTERS (see below). Absent elsewhere: the topic is the type and
  `data` is a typed payload.
- `seq` - the hub's monotonic frame counter, one publish order across
  all topics. It is diagnostic, not a loss detector: a subscriber to a
  subset sees the jumps of the frames it does not hold, and the `chips`
  topic may drop frames by design. Loss is signalled by the connection
  ending, never by a number.
- `data` - the payload: the chat/canvas frames carry the SSE bytes
  **verbatim**, so a client dispatches a socket frame exactly like a
  stream frame; the other topics carry a typed struct.

### Topics

| Topic    | Payload                                                                                                                                                                                                     | Source (the broadcast seam)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| -------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `chat`   | the run's SSE frame verbatim, plus the verdict issuance hint `{card_id, session_id, title}`                                                                                                                 | the run broadcast funnel - every frame `launchRun` broadcasts (token/thinking deltas, `tool_call`, `tool_result`, `turn_end`, `agent_end`, `error`). Wake turns launch through the same pipe, so yielded results stream on the same topic. **`verdict_issued`** is the one frame on this topic that is NOT an agent event: the verdict hub fires its registration listeners the moment a card becomes pending (`harness/verdict`'s `OnCardRegistered`), and the serving shell publishes that as one chat-topic frame scoped to the card's session. It is a HINT only - the client re-reads `GET /verdicts` for the card's shape, expiry and options |
| `chips`  | `{call_id, tool, fill, text, content, truncated, is_error, timeout, elapsed_ms}`                                                                                                                            | `fill` false: the run output tap - a tool's live output as it lands (the shell's capped buffer). `fill` true: the pending chip settles (`wakeHome`, the one settle entry point)                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| `canvas` | one `view_model_delta` panel descriptor                                                                                                                                                                     | `CanvasEmit` - every mounted capsule's panel state, notifications toasts and board changes included. Panel state names itself in the payload, so the shell carries no capsule noun                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| `runs`   | `{active}`                                                                                                                                                                                                  | the run slot: taken in `prepareRun`, released when the run's finish hook fires. This is the live-run truth `GET /sessions` used to be polled for                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `health` | `{status, uptime_seconds, version}` + `bundle` (the served SPA's build stamp) + the optional facts `{provider: {reachable, checked_at, detail?}, database: {healthy, detail?}, last_error: {message, at?}}` | the server heartbeat, every 5s. The same body `GET /health` serves                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| `logs`   | `{lines: string[]}`                                                                                                                                                                                         | the log follower (`api/server_inspector.go`): the lines appended to the log file since the previous frame, read by offset from the same path `GET /logs` tails (the write site is `harness/observability`'s `FileLogger` (the folded logging half)). A DELTA, never the tail - the pane's snapshot is `GET /logs`. Subscription-gated: nothing is read or published while no connection holds the topic, and a subscriber that did not ask receives nothing                                                                                                                                                                                         |

The `chips` topic is the one **lossy** topic: a consumer that falls
behind drops frames rather than losing the wire (the tool result and
the transcript remain the truth). On every other topic a stalled
consumer is cut and reconnects.

**The health body's optional facts** are all-or-nothing
per key: an ABSENT key means the process has no source for that fact -
no provider probe has landed yet, no store module is mounted, the
logger carries no last-error record, or the server predates the
enrichment - and the webui's health popover renders `not reported`
rather than inventing a value. A sourced fact always rides as an
object, so `last_error: {message: ""}` (a sourced "none since boot") is
distinguishable from an absent `last_error`. `provider` is a CACHED
probe - one model-list round trip a minute (`api/health.go`), never one
per 5s frame - and `checked_at` dates it; `database` is the store seam's
`Ping`, probed inline with a 2s budget; `last_error` is the newest
`ERROR:` entry the logger itself recorded.

### Client -> server

The only message is a subscription:

```json
{ "type": "subscribe", "topics": ["chat", "chips"] }
```

It **replaces** the connection's topic set (a connection starts
subscribed to all six). Unknown names are dropped; an empty list keeps
the current set. Any other `type` is ignored.

### Refusals

`/ws` is GET-only (`405` otherwise) and must carry upgrade headers - a
plain GET answers `400`. The same origin law as every other route
applies: the upgrader refuses an `Origin` whose host is not the serving
host, and the host guard stays wrapped around the mux. Loopback bind
until the gateway arc owns auth.

## SPA catch-all

Exact API patterns win over `/`. The catch-all serves real files, falls
back to `index.html` for client routes (`/chat/<id>`), and still 404s
asset-like misses (anything under `/_nuxt/` or a dotted path) - a bad
asset URL is a bug a deep link must not mask.

## Yielded turns (async agent loop)

An outstanding tool call - an immediate-yield dispatch
(`delegate.task`) or a call that ran past the loop's inline budget and
escalated - ends the run with `agent_end`
`finish_reason: "yielded"`: the result re-enters when it settles as a
wake run on the same session: every live subscriber sees TWO runs on
one send (detach at the first `agent_end`; reattach via
`/sessions/{id}/events` to ride the wake). The synthetic result
persists with store role `yield_result` (render role tool), the same
shape any future out-of-process executor writes. A home parked by the
runaway guard (25 consecutive wake turns with no human input) carries
a plain user-row note in the conversation.

A human stop ends that chain: the session's stop latch cancels the
outstanding calls and drops their results, so a cancelled home goes
quiet instead of waking on the next settlement.

A call that settles BEFORE the run reaches its last boundary is not
outstanding when the run ends: the result joins the live turn at that
boundary (the one delivery law above) and the run ends with the
provider's own `finish_reason` (`stop`). Both ends deliver the call
exactly once; which one a send reports depends on settle timing, so
`stop` after a dispatch is not a lost call - the result is already in
the conversation.

## Provider quirks that leak onto the wire

- **finish_reason is the provider's string**, passed through: Ollama
  maps its `done_reason` field directly (`tool_call`, `length`, ...).
  The one exception is `load` on a bare stream (nothing streamed):
  cloud load-without-generate is retried and, when it persists, ends
  the run as `finish_reason: "error"` instead of an empty turn. A
  `load` that follows streamed content passes through unchanged.
- **Errors are events, not Go errors**: provider failures come back as
  `stream_end` with `finish_reason: "error"` plus an `error` event;
  the channel always closes.
- **Retries are invisible**: 429 and 5xx retry with backoff inside the
  provider layer (budget `OMEGA_MAX_RETRIES`, default 3) before any
  frame reaches you; other 4xx and cancellation return immediately.
  The same budget applies to the Ollama `load` retry above.
- **Model override is per-run state**: a `/chat` model builds a provider
  copy; concurrent streams cannot bleed models into each other.
- **Context window fallback**: `/models` probes the provider once per
  model per process (then caches) and falls back to the config default
  (32768) when the provider cannot report one (keypool/ollama-cloud).
- **Anthropic**: consecutive tool results fold into one user message
  server-side; OpenAI-compat reasoning arrives as `reasoning` deltas
  surfaced as thinking chunks, and usage rides `stream_end` when the
  provider reports it.

## Related

- [cli.md](cli.md) - the binary behind this server
- [configuration.md](configuration.md) - the knobs `/settings` serves
- [webui.md](webui.md) - the SPA this wire serves
