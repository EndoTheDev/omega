# HTTP API: Config and Board Surfaces

The config + board HTTP surface: settings, config, updates, instances, the
registry and agent editor, boards and tasks, notifications, observability,
attachments and themes. The agent-loop surface is [api.md](api.md).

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

`system_prompt` is not a knob: the settings tree carries no runtime row for
it and its single-knob read is the same 404. The default agent's form is
its door: `PUT /agents/default` maps the form's system prompt onto this
key (the values map accepts it for the same reason). The `runtime` group
carries `http_timeout` and `max_turns` only. The agents editor carries the
per-agent override (tier 3a scopes below) - that lane writes an agent's
own config layer, not the settings tree.

`GET /settings?scopes=1` answers the SCOPES half alone: the same
`SettingsSchema` envelope with `scopes` populated and `groups` empty,
so a client that re-reads the per-agent scopes after an edit pays for
that slice instead of the whole knob document. It is the SAME
structure cut at the wire - one `Settings` seam call, no second
registry - and the bare `/settings` read is unchanged. `?key=` wins
when both are present. Both slices exist because the launch reads one
value (`server.default_workspace`) and a client that re-reads the
per-agent scopes pays for that list only; neither renders the rest.

#### agent scopes (`scopes`, settings tier 3a)

The payload also carries `scopes`: one entry per agent home under
`<home>/agents/`, read by the agent form (`harness/agents/ui/AgentsPanel.vue`)
for the values a secondary agent inherits and the overridden flags its
inherit chips follow. The settings page renders no scope tab and no scope
strip: the settings of one agent live in its form. The list always rides
the wire and is never null - an empty list (no agent dirs) means the form
reads no scope for any agent. The main agent is never a scope in this
list: its home is the home root. Its own values ride the `?default=1`
read below and its form save is `PUT /agents/default`.

`GET /settings?default=1` answers the default agent's own values as one
scope named `default` (the same four groups, every knob `overridden:
true` - there is no inherit above the default agent) beside the full
knob groups the form reads (the provider instances). The home config is
its definition layer, so the values are the file's: a hand edit answers
on the next read. The plain `/settings` payload never carries this
scope and the settings page renders no agent value.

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
the main group's knob with the same key, which is the agent form's
inherited state (the chip and the grey note naming main's value).

`max_turns` follows the runtime lane: the inherited value is the
serving agent's live turn cap, not the yaml file's, because a run is
capped by the live knob (the same hot-apply the default agent's form
`max_turns` save rides). `error` is present only on a layer file that
could not be read or parsed; the scope then carries inherited values
and no override flags, and the field says so.

The write path does not live here: every scope write goes through the
agents REST edit endpoint (`PUT /agents/{name}`), unchanged; the default
agent's own write is `PUT /agents/default` (the settings path).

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
  leave the layer untouched. This route serves the agent homes; the
  default agent's values are the home config and its form save rides the
  settings path (`PUT /agents/default`, below). The settings page hides
  the agent-owned knobs (`provider.serving`, `provider.model_name`,
  `max_turns`): the form of an agent is their one door.

  `PUT /agents/default` - the default agent's form save. The body is the
  same agent-form diff as `PUT /agents/{name}`; each field maps onto its
  home config key (`description`, `system_prompt`, `provider_instance` ->
  `provider.serving`, `model_name` -> `provider.model_name`, `max_turns`,
  `mode`, `acting_mode`, `switches`) and the save rides the settings seam
  (`core.Settings.Save` - the writer `PUT /settings` uses: one value, one
  write path). The write is a parse-and-merge: only the changed leaves
  land, so comments and keys the form does not know stay byte-intact. The
  name is fixed (no name field) and `DELETE /agents/default` stays
  refused; `inherit`, `toggles` and `skills_allow` answer **400** (the
  default agent is the source, and its tools and skills are the host's
  modules and skills, set in settings); `unset` accepts `max_turns` only
  (the no-cap 0). The answer is the refreshed settings payload.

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
- `GET /files/browse` + `GET /files/read` - the webui inspector's
  working directory: read-only, GET-only, 64 KiB
  preview cap, and the path guard is the traversal set (absolute
  paths, empty segments and only `.` / `..` rejected - dotfiles list
  and read like everything else) plus
  symlink-containment. The root resolves from the `session` field's
  store row, else the request's `workspace` (the folder of an unsaved
  chat or of no chat in focus, validated by the same
  absolute-and-existing-directory rule the session workspace picker
  writes through; a refused folder is a 400, never a silent fallback),
  else `server.default_workspace`, else the process cwd; every write
  half accepts the same `workspace` beside `session`. `/files/read`
  carries `mime` for every file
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

## Related

- [api.md](api.md) - the agent-loop surface (chat, sessions, canvas, push channel)
- [configuration.md](configuration.md) - the same knobs, as YAML in the file
- [webui.md](webui.md) - the SPA whose settings pane, board and logs render this wire
