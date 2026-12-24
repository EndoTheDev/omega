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
| `/sessions/{id}/resume`                    | GET, POST          | the restart lane: the read-only cut-run question (`{"cut_run": bool}`) / Continue: start the cut run from the saved wire                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| `/sessions/{id}/variants`                  | GET, POST, PATCH   | branch points + active-variant select                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `/sessions/{id}/queue`                     | GET                | the live turn's waiting steer rows (`{"queued": [{id, content, at}]}`)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| `/sessions/{id}/queue/{row}`               | DELETE             | drop one queued row before delivery (204; 404 when it is unknown or already delivered)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| `/sessions/{id}/new`                       | POST               | `/new` on one conversation: `{"kind":"fork"}` opens a fresh tab for the human's own row; `{"kind":"compacted"}` compacts a machinery-owned one in place (same id; the next run derives its context from the compact's carrier)                                                                                                                                                                                                                                                                                                                                        |
| `/sessions/{id}/branch`                    | POST               | fork a child session (store-linked)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| `/sessions/{id}/export`                    | GET                | active path as JSONL attachment                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| `/sessions/{id}/verdicts`                  | GET, POST          | one session's verdict cards / the answer POST                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| `/verdicts`                                | GET                | cross-session pending verdict cards (the Inbox tab's card rows)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| `/agents`                                  | GET                | agent homes (roster rows; each row carries `canonical_session_id` - the one conversation its click opens - plus `last_report`/`last_report_at`, the newest reply and its time)                                                                                                                                                                                                                                                                                                                                                                                        |
| `/agents/{name}`                           | GET, PUT, DELETE   | detail / the node-preserving config layer editor / delete the home, sessions included                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `/agents/{name}/canonical`                 | POST               | the roster row's click: answer the agent's canonical chat, MINTING the next generation when the home holds none (a fresh agent, or a retired canonical)                                                                                                                                                                                                                                                                                                                                                                                                               |
| `/agents/{name}/sessions`                  | GET, POST          | the agent's session list / create one bound to it (the expanded row's inspection surface; a NAMED agent's rows stay in its own home store, never in the human's list - a POST as the DEFAULT agent creates the caller's own sidebar-listed conversation: `POST /sessions` again)                                                                                                                                                                                                                                                                                      |
| `/disabled`                                | GET                | the registry-browser folded state (skills/tools/agents namespaces)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `/disabled/skills`, `/disabled/tools`      | PUT                | registry-browser toggle fold (one entry per name)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| `/disabled/agents`                         | PUT                | registry-browser toggle; the DEFAULT agent answers 409 (it must always be on)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| `/modules`                                 | GET                | mounted module capsules (introspection)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| `/modules/{name}`                          | PUT                | the live module toggle (`disabled:` fold); the always-on tier - `agent-loop`, `provider`, `observability` (the folded logging module), `notifications` (the finished-things store cron, the approval gate and the dock chip read) and `prompt` - answers 400 "module <name> is always on" (the seam's guard). A module switched off owns nothing that module makes possible: its tools leave `GET /tools`, `GET /tool-registry` and the run's tools block, its prompt section and its inventory row leave the prompt fold, and its commands, panel, routes and CLI subcommand leave the shell. Switching `tools` off is the master cut above that: `GET /tools` serves no tool, `GET /tool-registry` offers nothing (no module tool, no `toolcalls.*` built-in), and the next run reaches the provider with an empty tools block |
| `/themes`                                  | GET                | user theme tokens (`<home>/themes/*.yaml`)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `/insights`                                | GET                | session usage analytics                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| `/workspaces/browse`, `/workspaces/files`  | GET                | the workspace surface (browsers + Files tab root)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| `/boards`                                  | GET, POST          | board registry (multi-board, current flagged; a row carries `lane_labels`, the board's status->label overrides, and `lane_create`, the server's status->bool create capability the board's add zone renders from) / create                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| `/boards/{name}/lanes/{status}`            | PUT                | relabel ONE of the nine fixed lanes on one board (`{"label": "..."}`, max 40 chars); an empty label (or the bare status) resets it. The status grammar is unchanged - no lane is created, reordered or deleted |
| `/boards/{name}/lanes/{status}/assignee` | PUT                | set the default assignee for ONE lane on one board (`{"assignee": "..."}`, max 40 chars); an empty assignee clears it. New cards created in that lane inherit it; existing cards keep their own. The field rides `GET /boards` rows as `lane_assignees` (status -> assignee, only when set)                                                                                                                                                                                                                                                                              |
| `/tasks`                                   | GET, POST          | kanban board (list/create, `?board=` picker)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `/tasks/{id}`                              | GET, PATCH         | task detail (task+comments+events) / edits                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `/tasks/{id}/comments`                     | POST               | add a comment (author default: `web`)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `/notifications`                           | GET, DELETE        | finished-things list + unread (`?unread=1`, `?limit/?offset`) / clear-all (every record drops; the reply carries `cleared`)                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| `/notifications/{id}`                      | DELETE             | clear ONE record by id; a ghost id answers 404, the reply carries `cleared: 1`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| `/notifications/read`                      | POST               | mark one (`{"id": N}`) or all (`{"all": true}`)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| `/notifications/events`                    | GET                | SSE record stream (the public API surface; the webui's toasts ride the canvas)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| `/files/browse`, `/files/read`             | GET                | read-only working-dir surface for the inspector; read carries `mime`. The root is the `session` row, else the request's `workspace` (a sessionless tab's status-bar folder, the picker's own directory validation), else `server.default_workspace`, else the cwd; a refused `workspace` is a 400. The write pair (`/files/write`, `/files/mkdir`, `/files/rename`, `/files/delete`) and `/files/raw` accept the same `workspace` beside `session`                                                                                              |
| `POST /files/write`, `POST /files/mkdir`   | POST               | the toolbar's write half: add file / add folder (same root jail)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| `POST /files/rename`, `POST /files/delete` | POST               | the row's rename (`{path, name}`: one leaf, same directory, 409 on an existing target) and delete (`{path}`: file or folder, the root refused) - same root jail                                                                                                                                                                                                                                                                                                                                                                                                       |
| `/files/raw`                               | GET                | raw bytes under the read surface's root jail: `image/*` + `application/pdf` render, `?download=1` serves ANY file as a `Content-Disposition: attachment` never rendered                                                                                                                                                                                                                                                                                                                                                                                               |
| `/files/git/status`, `/files/git/diff`     | GET                | the git pane's read-only pair, against the same session root law: `status` answers the working tree's porcelain rows (`path`, the `XY` code, a rename's `orig`) from the repository toplevel, dropping rows outside the working directory; `diff` answers one path's unified diff (index and worktree against `HEAD`, an untracked path through git's no-index lane, 256 KiB cap at a line boundary, a binary delta named - never decoded). The path rides the read surface's segment rules, so no request names a path above the working directory; nothing here writes - commit, push and pull stay in the terminal capsule |
| `/tools`                                   | GET                | tool inventory (bare = executable registry; `?disabled=1` = fold-aware management read)                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| `/mcp/servers`                             | GET                | configured MCP servers (name, transport, command/url, args, env and headers, connection state, recorded failure, server-qualified tools) over the live bridge; env and header VALUES ride masked (`****`)                                                                                                                                                                                                                                                                                                                                                             |
| `/mcp/reload`                              | POST               | re-read mcp.yaml/MCP_SERVERS, swap the live bridge (mcp.yaml edits go live on the MCP tab's refresh - no restart) and re-wire the live channels so the mcp inventory snapshot (Tools section, `/extensions`) names the new server set; returns the fresh server list                                                                                                                                                                                                                                                                                                  |
| `/mcp/toggle`                              | POST               | the live MCP toggle through the module seam                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| `/mcp/save`                                | POST               | upsert one full MCP server entry into mcp.yaml (schema-validated, node-spliced, atomic), swap the live bridge; returns the fresh server list. A submitted `****` env/header value KEEPS the value on disk (a mask with nothing to keep is 400, never a mask written out as the credential)                                                                                                                                                                                                                                                                            |
| `/mcp/delete`                              | POST               | remove one MCP server entry from mcp.yaml and swap the bridge (the removed entry's connections close in the swap); unknown name 404                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| `/mcp/yaml`                                | GET, PUT           | the whole mcp.yaml document, for the settings pane's edit-as-YAML tab: GET answers `{path, source, writable, reason?, text}` with every env/header VALUE masked (`****`) and comments intact, or `writable: false` + `reason` when the live config is not a writable file (MCP_SERVERS, mcp.json); PUT takes the document as raw text (1 MiB cap, 413 above it), parse-checks it with the loader's own parser, restores submitted masks from the file, writes atomically and swaps the bridge - a document the loader cannot read is 400 and the file stays untouched |
| `/cron/jobs`                               | GET                | cron job list (empty when unmounted - not 501); rows carry the authored `prompt`, the fire-pinned `skills`, the last fire's `status` + `last` + `status_note`, `agent_owned` (the file-ownership mark: true only on an agent home's own wake row), and the quiet mark: `heartbeat` (the live fire's latest progress tick, RFC3339 local, present only while a fire is in flight) plus `heartbeat_timeout` (the `server.cron_heartbeat_timeout` window in seconds). A live row whose heartbeat is older than that window paints its console dot orange with the age in the tooltip - advisory only, no route stops or blocks a fire for it |
| `/cron/save`                               | POST               | upsert one full job definition into the main crons.yaml (schema-validated, hot-reloaded); returns the fresh job set. A body carrying the create intent (`expect_new: true`) over a name the main home already owns is 400 with the file untouched - the edit row sends no intent and still replaces in place                                                                                                                                                                                                                                                          |
| `/cron/delete`                             | POST               | remove one job from the main crons.yaml; unknown name 404                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| `/cron/toggle`                             | POST               | the row's toggle commit: writes the per-job `enabled:` flag only                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| `/cron/run`, `/cron/stop`                  | POST               | manual fire control: `{"key": ...}` starts one fire now (409 while one is in flight, 404 on an unknown key) / cancels the fire in flight (409 when idle); both answer the fresh job set with `running`                                                                                                                                                                                                                                 |
| `/cron/runs`                              | GET                | one job's recent fires (`?job=<state key>`), newest first: `id`, `started`/`finished` (RFC3339 local), `duration_ms`, `status` (`ok` / `error`), `error`, `manual`, `truncated`. The ring keeps the 20 most recent per job; an unknown job is 404 and a missing `job` 400. The console's run rows read this |
| `/cron/run`                               | GET                | one fire's record (`?job=<state key>&id=<run id>`): the row's shape plus `job` and `output` (the fire's final message, the last 8 KiB kept - `truncated` says it was cut; empty when the turn produced none). Unknown job or run id 404, a missing parameter 400. POST on the same path starts a fire |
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
| `/developer/captures`                      | GET                | the developer panel's "received" view (developer capsule): one capture per model call, exactly as the loop sent it (system prompt, feature list, history, compaction residue, pending placeholders, attachments) with an estimated token count per section; `?session=` reads the chat's own records file (`data/records/<chat>.jsonl`, untruncated; an old session file answers as the fallback when no records file exists), where a part whose text repeats the previous call's is stored once per chat and the record carries `text_same_as_previous` instead of the text, and the read resolves a marked part from the nearest earlier record in the same file (no earlier record: the part carries no text and the panel names it not stored), and seeds the live ring with the newest 64, no session reads the live ring (64 captures, 256 KB of section text each, a visible truncation marker); read-only. With the developer module off the path is an absent module's: 404 (`{"error":"no route: /developer/captures"}`) for a JSON client                                                                                                                                                         |
| `/developer/requests`                      | GET                | the "request log": the last model calls with status, finish reason, wire size, duration and the model's own usage report; `?session=`, `?limit=` (cap 64); never carries section text; read-only                                                                                                                                                                                                                                                                                                                                                                     |
| `/developer/approvals`                     | GET                | the verdict trail of one chat (`approval-decisions.jsonl` in the omega home, the trust capsule's file, read by path): `?session=` required for rows (none answers an empty list), `?limit=` (cap 200); tool, verdict, decider CLASS and time only, never the command text; read-only                                                                                                                                                                                                                                                                              |
| `/developer/env`                           | GET                | the "environment check": the directory a command of that session runs in (`?session=` reads its workspace pin through the store; `boundary_source` says whether the pin or the process cwd answered), the nearest AGENTS.md root, the trust state of that directory, secret KINDS and counts only (never a name or a value), the mounted modules and their commands; read-only                                                                                                                                                                                              |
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
survives page reloads). `description` is the chat's short summary (at
most 50 words, plain words about what the chat is about and what came
out of it), made with the title and refreshed after every ten new
operator messages; absent until one is made. Archived sessions drop out of the default list;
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
buckets read `updated_at`). A chat with no description gets one made
from its stored conversation when it is opened (the `{"read": true}`
stamp the shell sends). Pinned flag also via the row-actions;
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
final durations and no `started_at`.

Every item also carries `time`, the step's own stamp on the session's
one clock: a user, message or thinking item its store row's created_at
(the message timestamp as fallback), a tool_call item the moment the
call was dispatched (its assistant row's stamp) and a tool_result item
the moment it landed. The developer panel's "trace" view places each
step of a run from these stamps (it reads this transcript through the
sessions prefix, plus the child sessions a chat handed work to).

The response may also carry `files`: the last finished run's write
record - the workspace-relative paths that run's file tools wrote,
deduped and sorted. It is absent while a run is live and when the run
wrote nothing (an empty set is no key, so the webui renders no notice
row). The record is the server's own account, never a diff read back:
`files.write` / `files.edit` / `files.batch` report each successful
write as it lands (a rolled-back batch reports nothing), and the run's
end installs the set on the chat payload and here. The webui renders it
as one post-turn row ("N files changed" + `view diff`, which opens the
git pane scoped to exactly those paths). The record describes a working
tree, not history: the next run's start clears it, and it does not
survive a server restart.

### GET/POST /sessions/{id}/resume

The restart lane. A clean stop writes one marker in the omega home
(`<home>/live-runs.json`) naming the sessions that held a live run at that
moment; the next start reads it, removes it, and resumes those sessions' cut
runs by themselves through the Continue path below: the lost results land
first, the resume note lands, and the agent decides. Ephemeral sessions never
resume, and a session named in the marker that holds no cut run gets nothing.
Every other cut run waits for the Continue click, and a start without the
marker (a crash, a power cut, a kill) resumes nothing. The boot log names
every session that goes on by itself and every session that waits.
`OMEGA_RESUME_ON_START=0` (or `false`/`off`/`no`) turns the resuming off for
one start, for the deploy script's copy-boot step: the sessions in the marker
are found, nothing starts, and one log line says so.

A boot without the marker changes no chat file, starts no run, makes no
model call and settles no ledger row. The chat asks the read-only question
`GET /sessions/{id}/resume`, which answers `{"cut_run": true|false}` from the
same traces the boot sweep reads: rows of the pending-calls ledger, calls at
the end of the wire without a result, and the session's question cards. A
question that waits for an answer alone is no cut run, and an ephemeral chat
answers false. The read writes nothing.

`POST /sessions/{id}/resume` is the operator's Continue click. It starts the
cut run through `launchResume` from the saved wire: the lost results land
first, the resume note lands at the first turn boundary, and the agent decides
what to do next. A call the human decided before the restart lands its decision
as an interrupted result and never runs a second time; the ledger rows the plan
consumes settle once the run has started. It answers `200 {"started": true}`,
or `409` with `session already running` when a live run holds the chat (nothing
starts and nothing is written), or `409` with `no interrupted run to continue`
when nothing is cut off.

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

The config, board, and read-only inspector surfaces moved to [api-config.md](api-config.md).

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
  `/compact` additionally answers `"compact":{"state","before","after","folded"}`:
  one decision (`agent.CompactSay`) words both the chat line (`text`) and
  the line the server writes to `omega.log`, over the compact's real
  numbers (the model's reported read and summary counts plus the retained
  head/tail measure). The four states are `start`, `skipped`, `done`,
  `failed`; a summarizer failure is the `failed` line in the chat with
  200 - only a store without the block surface is 501. The `before` count
  is measured once, when the compact starts (the same number the start
  line logs and the context counter shows), and `after` is that count minus
  what the summarizer read plus what it wrote. The dispatch runs
  a compact on a context detached from the request (`compactRunTimeout`,
  ten minutes), so a long compact survives the one-minute command cap and
  a client that walks away. A send arriving while a compact runs is parked
  on the session queue (202) and goes out when the compact's own drain
  starts its turn; a compact requested during a live run waits for that
  run to finish. An `eph-` session compacts in server memory (hand-run and
  automatic); the summary dies with the chat, like the messages it
  replaced;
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

Alongside the rows the payload carries `files`: the last finished run's
write record (the same field the transcript serves, one source). A live
run's payload never carries one - the exit flush installs the finished
run's set and the next run's start clears it - so the notice row is
always the last run's, and a run that wrote nothing carries no row.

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
observability tab's 5s ring read, see
[api-config.md](api-config.md)). The `chips` topic feeds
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
| `chat`   | the run's SSE frame verbatim, plus the verdict issuance hint `{card_id, session_id, title}`, the session title hint `{session_id, title}` and the session description hint `{session_id, description}`                                                                                                                 | the run broadcast funnel - every frame `launchRun` broadcasts (token/thinking deltas, `tool_call`, `tool_result`, `turn_end`, `agent_end`, `error`). Wake turns launch through the same pipe, so yielded results stream on the same topic. **`verdict_issued`**, **`session_title`** and **`session_description`** are the frames on this topic that are NOT agent events. The verdict hub fires its registration listeners the moment a card becomes pending (`harness/trust/verdict`'s `OnCardRegistered`), and the serving shell publishes that as one chat-topic frame scoped to the card's session. It is a HINT only - the client re-reads `GET /verdicts` for the card's shape, expiry and options. **`session_title`** is the generated title hint: `maybeTitleSession` publishes one frame at the `SetSessionTitle` write (provisional and final both push; the last frame wins), scoped to the session, and the shell names the open tab and the chats-list row from it without a reload. **`session_description`** is the generated chat description hint: the same final title call (and the ten-message refresh / open hook) publishes one frame at the `SetSessionDescription` write, and the shell shows it under the chat tab's title and in the chats-list hover |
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
asset URL is a bug a deep link must not mask. A non-asset miss that asks
for JSON (`Accept: application/json`, no `text/html`) answers `404` with
`{"error":"no route: <path>"}`; a navigation still gets the app. A panel
read that receives the page instead of data is a parse error, not an
empty list - so the page declares JSON once for every read it makes
(`webui/app/composables/apiFetch.ts`: the install wraps `fetch` in
`app.vue`, a caller's own `Accept` always wins, and writes are left
alone).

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

### The flip ack

Every tool call gets exactly one real answer on the wire. A call that
flips to the background (immediate-yield, or converted after the 2s
inline budget) answers with one fixed-format row:

```text
[pending: <tool> call_id=<id> is running in the background. Do NOT re-run, re-dispatch, or work around it - the result arrives as a new message. Wait with toolcalls.wait, read it with toolcalls.get, list everything with toolcalls.list.]
```

The row is EPHEMERAL, like the pending placeholder it replaces: it is
never persisted, and every later turn of a run that still has the call
pending re-renders the same text. When the call settles, the result
takes that row's slot and only the result persists - one call never
carries two answers in the stored transcript. The row names the call
id, the owning tool and the one guidance line; the settled result comes
back as an ordinary tool row keyed by the same `tool_call_id`.

### The toolcalls surface

Four built-in tools over the loop's pending-calls table. They exist
only when the host installed the yield harness (a run with no ledger
has no background calls to navigate), their call ids ARE the ledger's
ids (tool call ids - no second id space), and they are filtered by the
same `disabled.tools` fold as every other tool. The host does not need
a capsule for them; `agent.YieldBoard` (installed by
`Agent.SetYieldLedger`) owns them and passes them into every run.

| Tool              | Arguments                 | Answers                                                                                                                                                                  |
| ----------------- | ------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `toolcalls.list`  | none                      | `{"running":[{"call_id","tool","state":"running","dispatched_at"}]}` - the session's unsettled calls in dispatch order                                                    |
| `toolcalls.get`   | `id`                      | one call: `state:"settled"` with `content`/`is_error`/`elapsed_ms`, or `state:"running"`. Unknown ids are a structured refusal                                          |
| `toolcalls.wait`  | `ids?`, `timeout_s?`      | `{"settled":[{call_id,tool,content,is_error,elapsed_ms}],"running":[id],"unknown":[id]}`. Omit `ids` to wait on everything running. Default 30s, capped at 600s          |
| `toolcalls.cancel`| `id`                      | `state:"cancelled"`, or a structured refusal (see below)                                                                                                                 |

`wait` returns the settled SUBSET: a call that settled before the wait
began is served from the board's bounded settled cache (32 results per
session; older ones read as unknown - the transcript owns the durable
record), and the wait returns as soon as the last asked call settles or
the timeout lapses. A wait that runs past the inline budget converts
like any other call: the turn ends and its answer arrives as a wake.

`cancel` is a refusal, never a silent drop: an id that already settled
answers `{"error":"already_settled", ..., "message":"... toolcalls.get"}`,
an id this process holds no live handle for (another process owns it, or
it predates this boot) answers `"error":"no_handle"`, and an id nothing
knows answers `"error":"unknown_call"`. Cancelling a live call settles
it into the board's cache WITHOUT waking the home - the turn that asked
already has its answer.

### The turn preamble

While at least one call of the session is unsettled, each turn sends one
ephemeral system row at the tail of the provider wire:

```text
2 tool calls running, 1 settled since last turn.
```

"N" is the ledger's pending count for the session; "M" counts results
that settled after the previous turn rendered the line (a cancelled call
does not count - the cancelling turn already saw it). The line is
wire-only: never persisted, and absent entirely when nothing is running,
so a quiet lane costs no tokens.

### Batched wakes

Results that are queued for a home when its run slot frees re-enter in
ONE wake run carrying all of them (one `yield_result` row per call, each
keyed by its own `tool_call_id`) instead of one wake run per result. A
result that loses the launch race goes back to the front of the queue in
arrival order.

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
- [api-config.md](api-config.md) - the config, board and inspector wire
