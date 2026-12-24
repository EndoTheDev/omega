# Web UI: Per-Surface Reference

The per-surface reference: chat and the ephemeral tab, the composer's palette
and mentions, the left bar's agents-and-chats list, the Files and Logs tabs,
the kanban board, the Settings pane, and the terminal and browser panes. The
rendering kit is [webui.md](webui.md).

## Ephemeral chat

- An ephemeral chat is a **chat tab, not a session**. It opens through the
  left bar's chats list: a right-click on the list's empty space offers
  `New ephemeral chat` below `New session` and mints a fresh ephemeral tab.
  With the store module off, a new chat takes this same door (the store-off
  unsaved-chat door); the old left bar's `+ new` type picker left with the
  chats list. The tab carries the `EPHEMERAL_DRAFT_REF` marker until the
  send; the server mints an `eph-` id on the leading `session` frame.
- **Pure in-memory.** No store row, no messages on disk: conversation
  context, transcript items and telemetry live in the server's
  `ephRegistry` (api/server_ephemeral.go). Restart
  kills; reload reattaches from server memory (transcript endpoint,
  same reattach machinery). Never a persisted-then-deleted shape.
- **Invisible to every store-derived surface by law**: session lists,
  search (FTS5), export, counts `/sessions` - the store never
  sees it. The `eph-` prefix is the namespace guard every endpoint
  routes on.
- **Memory tool denied** (run-scoped, `agent.WithDeniedTools`, the
  loop filters post-merge so extension ToolProviders cannot
  reintroduce it). Ceiling: nothing blocks files/shell writes to
  memory.md yet - that is the parked sandbox round's job; it does not
  block ephemeral.
- **Close = gone** (v2 has no upgrade-to-persist; a persist action is
  a separate follow-up card). Closing the last tab on an `eph-` id
  DELETEs the registry record, even mid-run (the run cancels first).
- Retry/fork/variants never exist on an ephemeral tab - the store
  tree they replay is absent. The server 400s the flag combination.
- **Store off means unsaved chat.** With the store module off the database is
  closed, so saved sessions are not readable (they are untouched and return
  when the store is on). The sessions panel swaps its rows for one line:
  "Sessions are not saved - the store module is off." A new chat opens this
  same ephemeral tab; the tab chip reads `not saved` and a line above the
  composer names the limits. Switching the store on mid-chat never promotes
  that tab (the ephemeral bit never flips) - the next new chat is saved.

## The composer's `/` palette and `@` mentions

The webui is the shell; the palette is webui-native. Registration and
resolution mirror the one command law every surface follows:

- **A `/` token at the caret opens the command palette** (caret/token-based,
  mid-sentence included - the draft's leading word is just the
  boundary-free case). Rows: the webui's
  shell commands (`composables/commands.ts` `WEBUI_SHELL_COMMANDS` -
  `/new` and `/sessions` plus the local-action set
  `/copy /logs /modules /fork /help /panels /retry /theme /variant`;
  the session verbs `/resume /branch /label`; `/extensions` rides the
  palette as the /modules alias), then extension commands from
  `GET /commands`, then skills as `/<skill-name>` rows.
  Typing filters case-insensitively
  over name AND description; ArrowUp/ArrowDown navigate, Enter picks
  or (with the draft not in palette mode) submits, Esc dismisses.
- **ONE row per name: a shell name wins.** The host routes a shell name
  to the app's own handler BEFORE any dispatch, so a module command of
  the same name would be a second row over a door that can never open -
  `paletteCommands` drops those extension rows (`/new`, `/sessions`,
  `/resume`, `/branch`, `/label` are registered by the store capsule
  for the terminal loop and hidden here; `/logs` is the observability
  capsule's log tail there, while the shell's row opens the tab).
- **The session verbs are the shell's, because only the shell can act
  on them.** `/resume <#|id|label>` opens a session in a chat tab (the
  `#` counts the rows the sessions pane renders, newest first inside
  each bucket; an id is exact, a label is a case-insensitive prefix);
  `/branch [id]` POSTs `/sessions/{id}/branch` and opens the child;
  `/label <text>` PUTs the label on the tab's session and the sidebar
  row follows (`/label` with no text clears it). None of them touches
  `POST /commands/dispatch` from the webui - a server could create the
  row, never the tab. The store capsule keeps the same verbs for the
  terminal loop, answering TEXT (the resolved session, the branched id,
  the label it set) and declaring no `CmdAction`: `new_session`,
  `load_session`, `branch_session` and `set_label` had no executor on
  any surface, so a client with no field for `actions` showed "no answer
  from the server" and the command read as a dead no-op.
- **`/logs` opens the bottom strip's Logs tab.** The view is a
  bottom-home singleton, so the verb takes the palette's dockable door: a
  closed bottom shell is revealed, a live Logs tab is focused - never a
  second copy. An off observability module answers on the status line
  instead of opening a dead pane.
- **Shell commands act LOCALLY and never hit the agent.** `/fork`,
  `/retry`, `/variant`, `/theme` and friends run through the app's own
  handler; extension commands and `/<skill-name>` go to
  `POST /commands/dispatch` (host-local execution - a module command
  returns its result text; a skill returns content the NEXT send arms
  as a system preamble). api.md's "Commands" section documents the
  wire.
- **`/help` is the one REFERENCE-shaped output**. It
  opens the Ctrl+K command palette and answers with a single status
  note ("the palette is the command reference - it is open"). Every
  other shell command keeps the status line: that surface is for
  notices, not reference - a command list crammed into one transient
  line is unreadable and unactionable.
- **The Ctrl+K palette IS the command reference**, so the surface
  `/help` opens cannot drift from the commands that exist. After the
  dockable rows and the shell actions it lists the `/` shell set
  straight from `WEBUI_SHELL_COMMANDS` - name plus description (title
  over description, the hint column stays keybindings-only) - and its
  filter searches names AND descriptions. Picking a `/` row runs that
  verb on the active chat tab through the same host path a typed
  command takes.
- **`@` opens the mention picker.** A bare `@` (or a non-prefixed
  token) lists workspace files plus the two prefix rows;
  `@session:` lists sessions, `@skill:` lists skills. Picking inserts
  the completed token at the caret. The picker only helps TYPE tokens
  - expansion is SERVER-SIDE on the `/chat` submit path through the
    one `core.ExpandAtMentions` law (`core/atmention.go`). The browser
    never reads or expands files;
    unresolvable tokens stay literal in the message.

## The Files tab

- **The tree is chevronless**: expand/collapse triangles
  do not exist. The folder icon alone carries the state - the glyph
  flips `lucide-folder` / `lucide-folder-open` and the row carries
  `aria-expanded`. Keyboard parity: focus + Enter toggles. Hover
  indent guides: one hairline `::before` per nesting level, revealed
  purely by CSS `:hover` on the root tree (0.15s opacity fade) - zero
  listeners, zero layout shift; no narrow exemption.
- **The path guard is the traversal set**: every file
  surface (browse, read, raw) rejects absolute paths, empty segments,
  and ONLY the `.` / `..` traversal segments - dotfiles and dot-folders
  (`.git`, `.worktrees`, ...) list and read like everything else.
  Listed rows carry no error state; a failed read is a one-line
  notice, not a phantom row.
- **The viewer renders ONE body per content class**: `GET /files/read`
  carries the sniffed `mime` (+ `size`)
  field; the viewer tab branches on it - `image/*` -> an `<img>` and
  `application/pdf` -> the browser's native viewer in an `<iframe>`,
  both served by `GET /files/raw` (raw bytes under the read surface's
  exact root jail); `.md`/`.markdown` files and skill bodies render
  through the chat's markdown grammar (same markdown-it + hljs fence
  path, same codeblock decoration); a non-UTF-8 file keeps the honest
  "binary file - no preview" state with the size and a download link
  (the raw route's `?download=1` attachment lane); everything else
  stays the line-numbered monospace text body. The raw route serves
  image/\* + pdf only - other mimes answer 400 outside the download
  lane.

## The left bar's agents-and-chats list

The Agents tab is gone: the dock carries no `agents` view, and the left bar
(`Chats`, the locked `sidebar` view; the id stays for stored layouts) is the
one list.

- **The New row comes first.** Under the `Chats` band stands ONE split `New`
  button from the kit (two parts with a thin divider inside): a click on the
  left part starts a new chat with the main agent (the same intent the main
  agent's row plus sends); the right arrow part opens the kit's menu
  (`ContextMenu.vue`) with `New chat` for the main agent, then one entry per
  other agent (`New chat with <name>`), then `New ephemeral chat`. Both parts
  keep their own Tab stop and press state. A click outside the menu or
  `Escape` closes it.
- **The pinned group comes first in the list.** A `Pinned` group stands at the
  top of the list, before the first agent, holding every pinned chat from
  every agent together, newest first. Its head carries the same chevron as the
  agent rows and opens and closes the group; it starts open. Each row shows
  its title, its agent's name, its age and its star; the star unpins the chat.
  A pinned chat stands in this group only and leaves its agent's group;
  unpinning moves it back. An archived chat stands in `Archived` only, never in
  `Pinned`. All pinned chats show (no `Show 5 more` line), the group is absent
  while no chat is pinned, a search hit in a pinned chat shows here, and the
  open chat is marked in the group where it stands.
- **The agents come next.** `harness/store/ui/AgentChatList.vue` renders one
  row per agent home over `GET /agents`, the main agent included (its row
  carries the `main` badge beside the name). A closed row shows the name, the
  agent's acting mode in one word (`act`, `explain-only` or `dry-run`) and the
  agent's description. A click anywhere on the row opens the newest chat with
  that agent (or brings its open tab to the front); an agent with no chat
  starts a new chat with that agent. The row click never opens or closes the
  group - the arrow at the left of the row, and only the arrow, does that. The
  name is plain text with no click of its own; the plus and the menu keep
  their own clicks. The agent of the chat that is open is always open; the
  other agents stay closed. Agents with chats come first, in the order of last
  use; agents without a chat follow in roster order. The row's plus is hidden
  until the mouse is over the row.
- **An opened agent shows its chats, five at a time.** The unpinned rows come
  from `GET /agents/{name}/sessions` for a named agent, and from the shell's
  own session list for the main agent; the two are joined on session id so
  pin, archive and label ride the store row. Newest first: `Show 5 more` opens
  five more while chats wait beyond the shown pages, `Show 5 less` takes five
  back while more than five show, and a group of five or fewer renders neither
  line. Each chat row carries ONE status mark at its left (a dot at rest, the
  pin star while the mouse rests on the row or focus is inside it, and always
  for a pinned chat; grey idle, orange streaming, blue unread, streaming wins
  and the open chat never reads unread), the archive icon on hover/focus, its
  title and its age; a click opens the chat in a tab. A device without hover
  shows the star and archive always. Resting the mouse on a chat row shows the
  chat's short description in the kit's `Tooltip` (a chat with no description
  yet shows none), so the right chat is found without opening it. Chats a cron
  job made carry the scheduler's `cron:` label prefix and never stand in this
  list or its search; they stay reachable through the Cron panel, whose small
  number counts the cron chats waiting for an operator answer.
- **The chat tab's description rides its tooltip.** Resting the mouse on a
  chat tab shows the chat's short description under the name of the chat,
  from the session row's `description` or the pushed `session_description`
  frame; the open chat carries no description line under the tab strip.
- **Archived chats hide behind a line.** Archived chats are hidden by default
  and stay out of the agent groups and `Pinned`. With no archived chat the
  line is absent. At the end of the list stands `Show archived chats (N)`,
  where `N` is the number of archived chats. A click on the line shows the
  archived chats in an `Archived` group at the end of the list, newest first,
  each row carrying its agent's name; a second click hides them again. An
  archived chat opens in a tab like any other row.
- **The band search.** The `Chats` band carries the shared `SearchInput` in
  its band-tool seat; its placeholder reads `Search chats`. The query rides the
  store's own `/sessions/search`
  (debounced, the same FTS door the old chats list used) and the list narrows
  to the chats the search answers; a cleared query restores the full list.
  The band stacks its search row under the title when the list measures under
  190 px.
- **The row menu.** A right-click on an agent row opens `agentMenuItems`:
  `Edit agent` (opens the agent form pane in the second pane), `Sleep` while
  the agent is awake (the roster read over `GET /agents/roster` decides), then
  `Delete` for every agent but the main one, which arms the delete confirm. A
  right-click on a chat row opens `sessionMenuItems` (`Rename`, `Branch`,
  `Export`, `Copy id`, `Archive`, `Delete`, and `Stop` while the run is live).
  A right-click on the list's empty space offers `New agent`, then
  `New session`, then `New ephemeral chat`. The row's plus starts a new chat
  with that agent, the same chat `New` starts for the main agent; the main
  agent's plus is the shell's new-conversation intent, and it dims while the
  draft conversation holds the focus.
- **Delete = delete the home.** The confirm names the session count
  (`DELETE /agents/{name}`, and the receipt carries the same count).
- **Agent work sessions stay apart from the maintainer's list** (full
  separation): a machinery-owned row (`machine_owned`) never rides the main
  store list; a named agent's chats render under its own row, read from its
  own `/agents/{name}/sessions` route.
- **`/new` inside an agent chat folds the conversation**: the shell POSTs
  `/sessions/{id}/new`, and a machinery-owned row answers `compacted` - same
  tab, same id, the transcript whole, and the next run's context restarted at
  the fold's boundary with the compactor's summary when one was earned. The
  human's own conversations answer `fork` and open a fresh tab exactly as
  before.
- **An agent-owned chat runs on its own home's model.** The opened tab is the
  same ChatTab, and its composer carries the app's model chip, but the chat
  floor ignores that pick for a session whose owner is an agent home
  (`agent/api/server.go`): the home's config layer names the provider and
  model, and neither the wire's pick nor one remembered from an earlier send
  sticks on the row. The stream's `agent_start` reports the home's `model_name`.
  The chip is a daemon-catalog control; it cannot address another home's models.
- **The form lives in the shared second pane.** The second main pane holds
  every agent and cron form, the same seat rule files and skills follow:
  - **The door.** The list's `New agent` row and the agent row menu's
    `Edit agent` dispatch `omega:open-agent-form` with `{ name }` (`""` =
    create); module UI imports no shell code, so the literal is copied in
    `AgentChatList.vue` and `app.vue` and pinned equal by
    `webui/test/agentpane.test.ts`. The shell's `openFormPane` opens the form
    in the shared second pane: when no form pane exists it splits a fresh main
    pane after the chat pane the viewer opens beside; when a form pane exists
    anywhere in the main area (even after the user moved or resized it) the
    form becomes a tab in that same pane and comes to the front. A tab already
    editing the same form is focused, never duplicated; a sidebar is never a
    seat. The target rides the tab's `form` payload (`{ name? }`), so it
    survives the layout record and the chip reads the agent's name (or
    `new agent`) through `agentFormTabTitle`.
  - **What the pane holds.** `harness/agents/ui/AgentsPanel.vue` is the form
    pane and nothing else. Both the create and the edit form use the cron
    editor's layout: two columns over the full pane width with the same field
    sizes and gutters, folding to one column below 760 px through the pane's
    container query. The description and the system prompt span both columns.
    Create: the kind choice (`scaffold` -> `POST /agents`, `wake` ->
    `POST /agents/wake`, `clone` -> `POST /agents` with `inherit_from` - the
    CLONE law's materialized copy at birth), name, description, the
    kind-conditional fields, the model picker, the one-tool mode switch, the
    acting mode select (`act`, `explain only`, `dry run`) and the four lists:
    features, tools, skills and `copy from the main agent`.
    The form reads the main agent's row once when it opens and every box the
    main agent has on starts on (`seedCreateFromMain`): features unless the
    main switch is false, tools from its `toggles` (`trust` is one box of that
    list), skills from its `skills_allow` against its visible registry, and
    copy kinds from its `inherits`. The main row has no agent config file, so
    an absent `toggles` or `skills_allow` on it means every tool the host
    offers and every skill in its registry (all on); an explicit list,
    including an empty one, is read as it stands, and a non-main row with no
    list is off. A later roster reload never re-seeds the
    draft, so unsaved boxes stay as the operator left them. The operator may
    switch any box off before the first save; the new agent then owns its own
    lists and a later change of the main agent never touches it. Edit: the
    same pane pre-filled with the 0.17.3 definition fields (description,
    system prompt, referenced
    provider instance, model, maximum turns, toggles/tools, skills allowlist,
    copy kinds) plus the one-tool mode switch, the acting mode select and the
    feature switches. The
    provider is one row. The model is the chat's searchable `ModelSelect` with
    the inherit row on: the inherited model is the default and shows as `main`
    with the model name in the grey line under it. The one-tool mode is a
    switch (the kit's `Switch` through `SwitchControl.vue`), off by default,
    with one grey line saying that off means the normal mode with the selected
    tools. The acting mode is a three-value select: `act` (the default), `explain
    only` or `dry run`, with one grey line under it. The features, tools, skills and `copy from the main agent` lists
    fill the form in three checkbox columns on a wide pane (two and then one
    as it narrows). Each list carries a count line (`agentCountLine`, for
    example `Tools: 15 of 15 on`) and two small buttons, `all on` and
    `all off`, that flip every box of that list at once and never save the
    form. The grey lines read: features `Off hides this part of omega from
    the agent`; tools `No tools. This agent can only talk` when empty and
    `These are the tools the agent may use` when some are on; skills
    `No skills for this agent` when empty; `copy from the main agent`
    `On means: a copy is made the next time you save`.
  - **Save.** The save bar stays in view at the bottom of the pane while the
    form scrolls behind it: `create agent` and `cancel` on the create form;
    `save agent`, `cancel` and `delete agent` in the danger colour (a two-beat
    armed confirm) on the edit form. The save result renders in the bar beside
    the buttons (`editMsg`, the create error, the delete error), never at the
    end of the scroll. Create posts the definition (name, description, model,
    mode, the OFF switches) and `createFollowUp` sends the lists (`toggles`,
    `skills_allow`, `inherit`) as a `PUT /agents/{name}` on every create
    kind, empty lists included - a clone starts from its source's config, so
    an empty list is the operator's all-off answer; `POST /agents/wake`
    carries name, directive and schedule, and its definition fields ride the
    same PUT. Edit PUTs the diff of the same fields
    (`mode` and the off-switch `switches` map included). A save error renders
    in the pane's error line (or `editMsg`) and changes nothing; a create
    closes the pane through `omega:close-agent-form` and both paths broadcast
    `omega:agents-changed` so the merged list reloads.
  - **No roster in the pane.** The pane carries no `RegistryList`, no band, no
    wake strip and no per-agent soft toggle. The agents module's UI is
    shell-mounted (`SHELL_MOUNTED_VIEWS`) and never enters the panel manifest.
- **The 0.17.3 make-over** (pinned by `webui/test/agentsmakeover.test.ts`):
  - **One create door.** The list's `New agent` row opens the agent form pane
    in the second split pane, the same way files and skills open; the form
    holds the agent-kind choice that decides the wire: `scaffold`
    (`POST /agents`), `wake` (`POST /agents/wake`, directive + wake schedule)
    or `inherit from an agent` (`POST /agents` with `inherit_from` - the CLONE
    law's materialized copy at birth, the rename path is clone then delete).
    The old `@` duplicate door and its second form are gone, and the create
    door no longer depends on the agents capsule - only the wake KIND does.
  - **No secret in the panel.** The provider is a `<select>` over the instance
    names `GET /settings` defines; host, type and api key have no field at all
    (an agent file holds none - `agent/configedit.go`).
  - **Inheritance chips (one way).** The four inheritable knobs (system
    prompt, provider instance, model, maximum turns) are shown one way, as in
    the cron form: a small `inherited from main` badge after the label and one
    grey line under the field naming the inherited value, with nothing inside
    the field. A changed draft value drops both; the small `inherit from main`
    button (the layer's `unset` verb) brings the inherited value back. The
    state machine is the cron editor's chain, fed by `GET /settings`' per-agent
    scopes. Toggles and skills are never in it: they are the agent's own set.
  - **Settings of this agent.** The settings of one agent live in its form, in
    the group `Settings of this agent`: description, system prompt, provider
    instance, model and maximum turns - the same five the scope tabs carried.
    The create form carries all five too and starts every one on `inherit`
    (an empty field is left off the write, so the new agent follows main). Its
    inherit notes read main's values from `GET /settings?default=1`.
  - **Always off + explicit allowlist.** Tools are checkboxes over the host's
    mounted, toggleable capsules (never the locked pair, never one the host
    has off) and an empty set says `No tools. This agent can only talk`; the
    skills allowlist is a checkbox set over the agent's visible registry and
    an empty set says `No skills for this agent`. The lists are named `tools`
    and `copy from the main agent` in the form.

## The Crons tab

- **The list.** `harness/cron/ui/CronJobs.vue` owns the Crons tab: the
  band (`TabBand` titled `Cron`) carries the search, refresh and `+`
  actions; the rows carry the status dot, cadence, next fire and result
  line, the runs expander, the pencil edit control and the enable pill.
- **The form lives in the shared second pane.** The band's `+` (create) and the
  row's pencil (edit) dispatch `omega:open-cron-form` with `{ name }`
  (`""` = create); module UI imports no shell code, so the literal is
  copied in `CronJobs.vue` (through `harness/cron/ui/edit.ts`) and
  `app.vue`, and pinned equal by `webui/test/cronpane.test.ts`. The
  shell's `openFormPane` opens the cron form in the ONE form pane shared with
  the agent forms: when no form pane exists it splits a fresh main pane AFTER
  the chat pane the viewer opens beside; when a form pane exists anywhere in
  the main area (even after the user moved or resized it) the cron form
  becomes a tab in that same pane and comes to the front. A tab already editing
  the same job is focused, never duplicated; a sidebar is never a seat. The
  target rides the tab's `form` payload (`{ name? }`), so it survives the
  layout record and the chip reads the job's name (or `new cron job`) through
  `cronFormTabTitle`.
- **What the pane holds.** The job editor as it was: name, kind, schedule
  or minutes, deliver and file, the agent and model comboboxes with the
  inheritance chain, the skills picker and the prompt, the same error
  line and the save / cancel / delete actions. The inline editor panel
  above the rows is retired: the list face carries no `cron-editor`.
- **Save and delete.** A save POSTs `/cron/save` (the create carries
  `expect_new`), a delete POSTs `/cron/delete` through the pane's
  two-step armed confirm (the row menu's Delete opens the job's pane,
  where that confirm lives); both broadcast `omega:crons-changed` so a
  mounted list reloads, and then close the pane through
  `omega:close-cron-form` (removing a lone pane whole). Cancel closes
  the pane the same way, so the list is what stands again.
- **Narrow.** The `#pane-cronform` outlet has no `isMobile` gate: the form
  renders in the main pane at every width and the pane's own narrow class
  collapses the field grid to one column below `NARROW_MAX_PX` (the
  module-UI recipe).

## The kanban board (lane rails)

The board is `harness/kanban/ui/Board.vue` over the pure lane logic in
`harness/kanban/ui/board/boardLogic.ts` (pinned by
`webui/test/kanban.test.ts`). Nine lanes in the Hermes status grammar,
one horizontal scroll strip, 236px columns.

- **ANY lane folds to a rail**. A folded lane is a
  thin vertical strip (`LANE_RAIL_PX` = 36px, the 32-40 ruled band):
  the lane's colored dot on top, the lane name in `writing-mode:
vertical-rl` uppercase small, the count below when the lane holds
  cards. The header's dot + name are the fold control on every lane -
  the old settled-only fold (done/archived collapsed, the "N folded"
  note) is dead; `isSettled` no longer exists.
- **Dots align across the board.** The rail's dot row and an expanded
  lane's header row are the same height (`--lane-head-h: 24px`), so the
  dot row reads as one line whichever state each lane is in.
- **The rail is also a drop target**, not just a button. The drag
  machinery resolves the lane element (`.board-col[data-status]`), and
  the rail renders inside that same element, so dragging a card onto a
  rail moves it into that status (top of the lane - `after_id` empty).
  No rail-specific drop code exists. **A live drag freezes the lane
  shapes** (`frozenLanes`, snapshotted when the gesture turns into a
  drag): the optimistic reorder would otherwise fold the lane the card
  left and unfold the rail it entered, sliding the whole strip under the
  cursor mid-gesture - the drop then lands on whatever moved under it
  (measured: a release on the folded `blocked` rail persisted into
  `ready`). Rails stay rails while dragging; the lane the card lands in
  takes its new shape after the commit.
- **Lane tone** (`LANE_TONES`, the Hermes mapping): triage gray, todo
  light gray, scheduled violet `#a78bfa`, ready blue `#60a5fa`, running
  green `#34d399`, blocked red `#f87171`, review amber `#fbbf24`, done
  gray `#6f6f6f`, archived dim `#4a4a4a`.
- **The auto-collapse law.** An EMPTY lane folds to its rail
  automatically, and a lane holding cards stays open. A pin (`open` /
  `collapsed`) is the user's override and is the ONLY override since the
  0.17.3 make-over: a CLICK on a collapsed lane expands it - the empty
  lane included, so an empty rail opens to its create form instead of
  being a dead strip. Nothing reconciles a pin away any more (the old
  `reconcileLanePins` dropped a drained lane's pin, which re-folded the
  lane the user had just opened). Pins are component state, never
  persisted.
- **A rail keeps the create control.** The rail carries the same `+` the
  header does, so a lane can always grow from nothing; opening the create
  form holds the lane in its column shape while the editor is up.
- **~180ms width ease** (`LANE_EASE_MS`, cubic-bezier(0.4, 0, 0.2, 1))
  on `flex-basis` - Hermes snaps, omega eases. The numbers ride CSS
  custom properties set from the constants, so the view and the logic
  cannot drift.
- **The narrow stack has no rails** ("not in mobile
  view"). Below `NARROW_MAX_PX` the lanes stack full width and every
  lane renders expanded - the fold is a horizontal-scroll affordance.
- **The card grammar**. A card is a reading surface:
  the title and the body teaser clamp at `CARD_CLAMP_LINES` (2) lines
  (`-webkit-line-clamp`, fed to CSS as `--card-clamp` from the
  constant), the assignee is a bordered chip, and ONE meta row carries
  the assignee, the running heartbeat, the created-age and the move
  controls. The row never spills: `.card-meta` clips and the heartbeat
  chip is the row's shrinker (before that, a wide row gave the whole
  lane a horizontal scrollbar).
- **The running heartbeat chip.** A card in `running` wears a live
  `working - Xm` chip computed from `started_at` (`heartbeatChip` in
  boardLogic); the board re-dates ONE `now` on a `HEARTBEAT_TICK_MS`
  (5s) setTimeout chain - a clock, never a fetch (the dead poll stays
  dead, pinned by the no-setInterval test). A running card's created-age
  stands down in the chip's favour: one time telling per card. When the
  row carries `last_heartbeat_at` and it has aged past
  `HEARTBEAT_STALE_MS` (120s) the chip flips to `stale - Xm quiet` in
  the blocked-lane red with a flat dot. Staleness needs an AGED stamp:
  a row with no heartbeat field never reads stale. The Hermes board
  stamps that field; omega's own kanban store does not yet (its rows end
  at `started_at`), so the stale face stays dark on an omega store until
  the wire grows the field - heartbeat emission is a separate card, the
  eye is wired for it now.

## The Settings pane

`SettingsTab.vue` is the settings page end state (card t_3f1b016a; design note
`Workshop/omega/settings-rehome.md`): a LEFT COLUMN and the picked group, module or
page on the right. A setting lives where the thing it changes lives. Every row of the
four omega groups carries a plain name, its control, one line of help, the default
and a reset; a modified row keeps its dot, an unsaved draft keeps its star, and a
technical row is hidden while Technical info is off.

- **The rows** (`SettingsTab.vue`): the plain name is the knob's `label`; the
  technical `key` stands beside it only while Technical info is on. The help line
  says what the setting does and names its unit. The default stands under the
  control and the reset sets the row back to it; at the default the reset is grey and
  does nothing. Every row of the four groups is marked in `ROW_MARKS`
  (`settingsNav.ts`) as `person` or `technical` (limits, timeouts, sizes, file names,
  paths and operator details); the count beside a group, a page's row count, the
  document and the group page's closing line read the one `rowVisibility` switch. A
  row the page cannot change says so in one line (`READONLY_ROWS`: `server.bind` is
  kept in config.yaml and its control is disabled).

- **The column** holds, top to bottom: the search over all settings, the heading
  OMEGA with the four groups Updates, Data, Safety and System, and one row, Modules.
  No module stands in the column. Each group shows the count of the rows it shows
  now (`groupTally`: the rows of its pages read through the Technical info switch);
  the Modules row shows the count of the module rows and opens the modules page. The
  tables are DATA in `settingsNav.ts`: `OMEGA_GROUPS` (the four groups with their
  one-line summaries and pages), `PAGE_LINES`, `MODULE_PAGES` (module -> its settings
  pages) and `MODULE_LIVES` (module -> where it lives in daily use, plus the dockable
  component that opens that panel).
- **The Modules page** (`ModulesSection.vue`, the `modules` category) lists every
  module `GET /modules` reports on one line: its name, a short description, and its
  switch - or the always-on chip in place of a switch for a module that cannot be
  switched off. The order is the one server rule (`api/server_modules.go`
  `orderModules`, read UI-side through `extensionsRows.ts compareModuleRows`): the
  always-on block first, then the switchable block, each name-ascending by code
  point; a switched-off module keeps its place. A click on a module opens its own
  page (state, daily place and options); the switch commits only the toggle.
- **The group page** closes with one line: how many of the group's rows are shown, a
  link that switches the technical rows on or off (the same "Technical info" switch
  as the band), and a link `open the config file` that opens the resolved settings
  file (`config_path` from `GET /config/resolved`) in the viewer. The link's viewer
  ref (`configFileRef` in `settingsNav.ts`) roots the read at the file's own folder:
  `workspace` is that folder and `name` is the bare file name, because `GET /files/read`
  refuses absolute paths. A rooted ref names no session (a pinned session workspace
  outranks the request workspace) and is its own tab identity.
- **No page of the old list is lost**: every old category stands in an omega group
  (updates; store and sessions; What omega sends and trust; server, shell, logging,
  runtime, desktop, chat and dock) or under its module (provider, compactor,
  skills, memory, developer; trust also stands in Safety as in the design note).
  Modules is the column's own row, not a page of System. Commonly Used is dropped:
  its curated knobs are the provider and chat knobs.
- **The right side** shows what was clicked. A group shows its pages with their line
  and count, and closes with its row line (above); a page click opens that page as
  the settings section it was; the Modules row opens the Modules page; a module click
  shows its name and registry description, whether it is on (its switch or always-on
  chip), where it lives in daily use ("It lives with ..." - a dockable module opens
  its panel there), and its options: the settings page of that module with its rows
  and filter. A module with no setting of its own says so in one line. With nothing
  picked the landing lists the four groups. The pick is one id -
  `group:<id>`, `module:<name>` or a page id - remembered per client
  (`omega.settings-category`) and carried in the in-app URL on the query axis
  (`?settings=<id>`, replaceState only); a deep link outranks the remembered pick.
  The old one-document scroll-spy, section clamp and expansion state are gone.
- **The search** heads the column: `filterSettingRows` over the page's groups matches
  plain name, help line and technical key, and feeds `columnHits`, which lists each
  matching knob with the page and place it opens; `moduleHits` adds the matching
  modules (label, wire name or description) as hits that open the module's page. A
  knob hit click opens the page holding the setting and clears the query; a technical
  hit while Technical info is off switches it on, so the row is on screen. The search
  reads every row, the rows the Technical info switch hides included.
- **No value of an agent on the page**: the settings of one agent - its provider
  instance, model, system prompt, description and max turns - live in the form of the
  agent (`harness/agents/ui/AgentsPanel.vue`, the group "Settings of this agent").
  The page shows only what counts for all of omega: the three agent-owned knobs the
  schema still carries (`provider.serving`, `provider.model_name`, `max_turns`) are
  filtered out of the column, the search, the pages and the owner lookup. The scope
  tabs (Main and one per agent) are gone.
- **Technical info** sits at the top of the pane, off by default and remembered
  (`omega.settings-technical`). Off, the technical rows of the four groups hide
  (`ROW_MARKS`), a row's technical key is not drawn, and the Modules page hides the
  lines about tools and commands (the summary, the `N tools - M commands` meta, the
  `no UI` chip, the expanded detail); on, they show. The always-on chip, the row
  names and the switches never depend on it. The group counts, the page counts, the
  document and the group page's closing line follow it.
- **The filter band** carries `modified only` (the pressed-state switch over the
  same `isModified` test the row dots use), the narrow drawer toggle and the config
  menu. The narrow toggle opens the column as a drawer over the right side; a pick
  closes it.
- **The dock menu** carries one `Settings` row on every module panel's tab menu
  (`dockTabMenuItems`, wired in `DockPane.vue` through the composition manifests'
  ownership join): it opens the settings tab with that module picked
  (`module:<name>`).
- **The path names the pane too**: `/settings/` is the settings route, and
  the client WRITES it - every door that opens or focuses the tab (the
  gear, the `/modules` family of commands, the palette's dockable entry, a
  settings chip click) replaceStates the path, so a copied address bar
  reloads into the same view. A boot or a popstate on the path opens the
  tab through the gear's own opener (a live instance focuses in place).
  Every chat focus hands the path back - both openers (the sidebar's row open
  and new intents, the palette's recent-session switch, the capsule
  `CHAT_SESSION_OPEN_EVENT` seam), a chat tab click, a popstate into a
  chat entry, and closing the settings tab itself (the dock's
  neighbor-focus lands in the same re-focus path) - so the claim never
  outlives the tab, and the release WRITES the path the pause held (a
  derivation suppressed while the claim was up would otherwise stay stale
  when the focused chat does not change). Settings stays a CLOSABLE tab:
  the path is a focus claim, never a pinned view.
  The TRAILING SLASH is the contract, not decoration - the knob API owns
  the bare noun (agent/api/server.go registers exact `/settings`, beside
  `/settings/raw` and `/settings/reset`) while `/settings/` misses every
  API pattern and the catch-all hands it to the SPA shell, exactly the
  split `/board/` has. So a deep link lands the app, never the JSON; the
  bare form is the API and the client never writes it.
  The two axes compose - `/settings/?settings=<id>` reloads with the tab
  open and the pick restored, and a claim keeps whatever query the
  pick axis already carries. The pick and the column are pinned by
  `webui/test/settingsnav.test.ts` and walked by
  `scripts/journeys/recipes/113-settings-nav.journey.sh`; the two-door path
  contract is pinned by `TestSettingsPathTwoDoorContract`
  (api/server_test.go) and the claim/address-bar wiring by
  `webui/test/routepath.test.ts`.
- **A pick is remembered per client** (`omega.settings-category` in
  localStorage, never a server key), kept RAW and normalised against the
  live column and nav on open (`resolvePick`), so a remembered page the nav no
  longer carries opens the landing without clobbering the memory. The pane
  answers the landing when no pick resolves. Pinned by
  `webui/test/settingsnav.test.ts` and walked live by `113-settings-nav.journey.sh`.
- **The whole-document band**: beside the knob rows, the
  pane's band carries three config-document actions - `reset to defaults`
  (POST `settings/reset`, the defaults belong to the host, so the client
  never assembles them), `export to yaml` (downloads the live config as a
  yaml file), and `edit as yaml` (a native `<dialog>` editing the document
  as text; the save PUTs through `/settings/raw`, which validates and
  persists via the host's own write path - the body is capped at 1 MiB, a
  larger document is refused with 413). The menu edits the main `config.yaml`,
  the page's one document; an agent's own layer is its form's. The endpoints
  are documented in `api.md`.
- **One shared YAML editor** (`app/components/settings/YamlEditor.vue` +
  `app/composables/yaml.ts`) is the door the tabs that edit a config file
  as text use: `modelValue` in, `update:modelValue` out, ONE plain
  `<textarea>` - the document is the truth, so no schema-driven widget
  ever appears beside it. A `writer` prop is the only way out
  (`/settings/raw` today, a capsule route for a tab that owns its own
  file); without one the editor renders as a read-only viewer. Saving
  runs the shared path: the document is parse-checked before the writer
  is called, so a document that will not parse never travels, and every
  refusal - the parser's `line N: <fault>` or the host's own sentence -
  renders as ONE row under the textarea (the whole sentence rides that
  row's title). An empty document is a fault, exactly as the host refuses
  one. A save owns the text it took: keystrokes typed while the host is
  answering are not on disk, so the editor stays dirty and the next save
  carries them - the baseline is never the live prop. The check is
  structural only (grammar, duplicate keys) and loads
  as its own chunk: what the keys MEAN stays the host's call. Pinned by
  `webui/test/yamleditor.test.ts`, which mounts the SFC through vite both
  ways - server-rendered for the markup, and on a node host for a real
  save round-trip (the suite has no DOM). The
  band's `edit as yaml` dialog predates the component and keeps its own
  path until a card moves it.
- **The MCP servers section** (the pane's `mcp` category, rendered by
  `harness/mcp/ui/ServersSettings.vue` - a capsule's view lives in its
  own `ui/`) is the document tab the shared editor was built for. It
  reads `GET /mcp/yaml` and does three things: it LISTS the servers the
  document carries (name, transport from `url`/`command`, disabled
  state), it splices a skeleton entry into the text on `add server`, and
  it hands the whole document to ONE `YamlEditor` whose writer is `PUT
/mcp/yaml`. The list is a summary, never a form: the textarea is where
  an entry is added or changed, so nothing the file holds is hidden,
  reordered or renamed. The add splice is text surgery at the `servers`
  list's own column (comments survive; a flow-style list is refused with
  one row rather than guessed at) and arrives as an EDIT - the component
  keeps its baseline, so the spliced entry is unsaved until the operator
  saves it. The MCP dock tab's band carries the add as a `+` beside
  refresh: it opens the tab's entry form in create mode (an empty draft
  under a fresh unique name) and posts through `POST /mcp/save`, so the
  schema is checked before any byte lands and the yaml editor stays on
  the row menu's `edit as yaml`. A document the tab cannot write disables
  the `+` and prints the source's own refusal as the band's hint line. A
  save adopts the document the host
  answers, so the masks
  come back. A source the tab cannot write (`MCP_SERVERS`, `mcp.json`, a
  file that will not parse) renders read-only with the reason as the
  caption. The section follows the pane's filter and spy like MODULES:
  a live query or `modified only` hides it, and its nav entry is
  appended next to the MODULES one. Pinned by
  `webui/test/settingsmcp.test.ts`; the file round trip is a Go pin
  (`harness/mcp/rawdoc_test.go`).
- **The cron section is the jobs document plus its trigger.** The pane
  appends a `cron` category (`cronNavCategory`, like MODULES: a jump
  target with no knob rows) rendering `harness/cron/ui/CronSettings.vue`.
  The rows are the scheduler's own `GET /cron/jobs` set - name, cadence,
  the last fire's result line, and ONE `instant trigger` button per job.
  The trigger rides the same `POST /cron/run {key}` the dock tab's menu
  calls, with the row's STATE key (`<agent>/<name>` for an agent home's
  wake); there is no confirmation step, because the click is the
  decision. A fire is detached on the host, so the row reads `running`
  while it is in flight and the tab re-reads the job set until the
  outcome lands, then prints `ok - <stamp>` or `error - <stamp>: <note>`.
  Below the rows, ONE `YamlEditor` holds the whole main `crons.yaml`
  through `GET`/`PUT /cron/yaml`: the operator's bytes are the document,
  so comments and key order survive the save, and a file that will not
  parse renders read-only with the parser's own reason. Pinned by
  `webui/test/settingscron.test.ts` (the trigger's wire path, the result
  line, the pane's nav/section wiring) and `harness/cron/rawdoc_test.go`
  (the document round trip and every refusal).
- **The desktop window's own options sit in the same section.** The desktop
  section carries four rows - start with system, start minimized, minimize to
  tray, close to tray - rendered by `DesktopWindowField.vue` from ONE source
  per mode. Inside the embedded window the page asks the app over the raw
  message door (`window:get` / `window:set`, answered on
  `omega:window-options`): the three config toggles live in the app's own
  `config.yaml` and the registration is the OS's, and the pane's server may be
  another home entirely. The autostart row flips the SAME `autostartControl`
  the tray's Start with Windows row flips, so the two surfaces cannot
  disagree. A browser tab has no host to ask and no registration to read: it
  renders the three config toggles through `/settings` (the serving server's
  `config.yaml`) plus the one-line reason, the same split `desktop.instances`
  already carries. Pinned by `webui/test/settingspane.test.ts` (the row
  census, the checked state following the door's answer, the pane's handoff).
- **The What omega sends page.** The pane appends a `sends` category
  (`sendsNavCategory`, like MODULES: a jump target with no knob rows) after
  MODULES, rendering `app/components/settings/WhatOmegaSends.vue`.
  One row per service names what leaves the computer, which service gets it
  and when; the list below names the rules that keep the rest on this
  computer. The rows are the page's own table (`SENDS_ROWS`); their keys are
  the rows of `whatOmegaSends` in `cmd/omega/settings.go`, which the outbound
  census holds against the code: a non-test Go file with an outbound HTTP
  call or websocket dial that no row's `Sources` names (and `localOnlyCalls`
  does not allowlist with a reason) fails `TestEveryOutboundCallHasARow`, and
  `TestThePageListsEveryRow` fails until the page carries a row for it. A
  live query or `modified only` hides the page as it hides MODULES. Pinned
  by `webui/test/settingsnav.test.ts` and `webui/test/settingssurface.test.ts`.
- **The connections editor proves the address before the row lands.**
  The `desktop.instances` knob renders `InstancesField.vue`: one row per
  saved connection, plus a draft row for the add. The add is a COMMITMENT,
  so it is async - the field asks the serve to probe the address
  (`GET /instances/probe`, documented in `api.md`; the browser cannot read
  another origin's `/health` itself) and the button reads `checking...`
  while it runs. A passing probe appends the row with the NORMALIZED
  address the serve proved; a refusal appends nothing and prints the
  serve's `reason` inline in the field's own alert line (`role="alert"`),
  with an `add anyway` control beside it.
  - The hatch is offered on every refusal but `syntax`: a shape the file's
    validator refuses could never be saved by any build, so a hatch there
    would be a button into a refused write.
  - The hatch appends the row with `unverified: true` on
    `core.SavedInstance`. The marker renders as TEXT (never a colour) in
    both surfaces that read the row type - the pane's row and the
    status-bar panel's connection list - with the reason in its tooltip.
  - Live evidence outranks the flag: an add whose probe passes clears it
    on that row (an absent flag and a verified row are one row, so a
    round-tripped list never reads dirty), and the pane's save carries the
    flag through untouched.
  - An older serve answers its SPA shell where the probe route would be: a
    non-envelope body reads as `no-route` - "this server cannot check
    addresses (its build predates the check)" - never as a pass.
    Pinned by `webui/test/instances.test.ts` (the probe envelopes, the add
    and hatch rows, the cache keeping the flag) and
    `webui/test/settingspane.test.ts` (the source pins), walked live by
    `scripts/journeys/recipes/121-instance-add-validation.journey.sh`.
- **Every connection row wears a state dot, and the word rides its name.**
  The status-bar panel's rows and the pane's rows both paint one dot from
  ONE batch read of the health body (`GET /instances/status`, documented in
  `api.md`). The URL list comes from the page, never from the serving
  host's own list: a desktop window's list is the app's, so a page served
  by a remote must not be handed dots for the remote's empty one.
  - Four states, one law (`api.InstanceState` server-side,
    `classifyInstance` in `webui/app/composables/instancesStatus.ts` where
    the app-local hatch flag applies): **healthy** green (omega answered,
    no sourced fact is false), **warning** orange (a sourced
    `provider.reachable` / `database.healthy` is false), **error** red
    (nothing answered, or an answer that is not omega), **unverified** the
    hollow `--text-dim` ring (the flag softened a NO ANSWER; a not-omega
    answer always wins over the flag). An absent fact is unknown, never
    degraded; `last_error` is history and stays in the tooltip.
  - Colour is never the only carrier: the panel row's `title` and
    `aria-label` carry the state word and the probe's reason, the pane's
    dot is a `role="img"` whose accessible name is `word: reason`.
    `.dot.ok` / `.dot.warn` / `.dot.down` / `.dot.unverified` in
    `main.css`; `--warn` is a theme-overridable token beside `--ok` and
    `--err`.
  - One poll: the composable reads immediately on open, ticks every 30s,
    stops on close, and refreshes once after a pane save. Nothing runs on
    page load and nothing runs with the panel shut.
  - A build without the route answers its SPA shell: the page paints no
    dots and one muted note ("states not checked (this server's build
    predates them)"), never a guessed colour.
  - A page that is not home inside a desktop window opens NO batch: its
    `/instances/status` request would probe the serving server's network,
    so a red dot beside Home would be a false health claim about the
    shell's own machine. The rows render without dots and one muted note
    in the same idiom - "states not checked here (this page cannot see
    the home's network)". At home, and in a browser tab, the dots are
    unchanged.
    Pinned by `webui/test/instancesstatus.test.ts` (the state table, the
    precedence and flag rules, the poll lifecycle) and
    `webui/test/statusbar-zones.test.ts` (the dot markup, the accessible
    names, the no-batch page and its note); journey 112 asserts the green /
    red / ring rows live (the orange branch needs a broken provider on the
    lane, so the node suite owns it).
- **Home is the app's own row, marked default wherever the list renders.**
  In a desktop window the app's answer also carries the local home's
  origin. The panel then leads its switches with that row - labelled with
  a stored row's name when one names the address exactly, else `Home` -
  and badges it `default` as TEXT (the `hp-unverified` idiom: always
  rendered, never a colour, never a tooltip-only mark). While the page IS
  home, the current row wears the same badge and no switch row is drawn;
  a stored row naming the home address folds into it, so one place never
  renders twice. The row set travels to WHATEVER page is loaded, and the
  source that fills it is decided ONCE: the shim's arm against the
  desktopChrome bound (`shellDecision` / `whenShellDecided`), never a
  mount-time check. The panel paints its cache while the verdict is
  undecided and asks nothing; armed reads the app, absent reads the
  serving server. A switch names a row KEY, and the host resolves it
  against its own list plus home - a miss navigates nothing and its
  refusal is rendered as words in the connection block (`role="status"`),
  cleared by the next clean answer, while the last-used mark moves on the
  attempt. The tray's `Connection` submenu leads with the same home row
  (`<name> - <origin> (default)`), checked while the window is on the
  active home, and it is there whether the stored list is empty,
  unreadable or belongs to another page - the tray is shell-owned, so the
  way back survives any page. Home is DERIVED from the launch: never a
  stored row, never written by a save, never moved by a switch, never
  supplied by a page. A browser tab is unchanged: its own origin is its
  home, and its fetch adds no home member. Pinned by
  `webui/test/statusbar-zones.test.ts` and `webui/test/instances.test.ts`
  (the reply and load pass-through, the verdict-gated source, the badges,
  the fold, the refusal note), `webui/test/windowcontrols.test.ts` (the
  three verdict values and the late arm), and by the `cmd/omega` desktop
  tests (the tray row on every list state, the answer carry, the switch's
  resolution and refusal, the door refusing a page-named home); journey
  112 keeps the browser-tab panel green.

## The Logs tab

- The face of the observability capsule (`harness/observability`, the
  engine half): two read-only routes, ONE tab. The tab is NAMED "Logs":
  the old raw-tail
  `http_channel` pane answered the same question with nothing but a
  `GET /logs` tail, and retired with its component - one logs surface
  survives. The STRUCTURED event
  stream is the primary view - `GET /observability/events?session=&level=&limit=`
  answers `{events, returned, buffered, capacity}` with rows of
  `{seq, time, session, origin, type, level, tool, turn, duration_ms,
summary, error}` (level is DERIVED server-side: error on a failure field
  or an IsError result, warn on an unclean stop, info otherwise; origin
  is the run's declared surface, and it is what gives the gateway chip
  its rows). The raw log
  tail is the SECONDARY view inside the same tab (ruling 1: not a peer
  tab) - `GET /observability/logs?lines=` answers
  `{path, lines}` verbatim.
- **Band controls**: the session chip (scope defaults to the OPEN
  session, the chip flips the whole ring into view - a shell with no
  focused session says "all sessions" and disables the toggle), the
  errors-only chip, the tail chip that swaps the pane's view, and the
  clear action. No free-text search in v1 (ruling 4, deferred until the
  stream proves too loud) and no OTel anything (ruling 5).
- **The source family** (its own strip under the band, stream view
  only): one toggle per source, multi-select, AND-composed with the
  severity chip. Sources are DERIVED client-side from a record's own
  provenance (`rows.ts eventSource`), because the ring has one producer
  family - the agent loop's spine - so a record carries exactly four
  clues: its type, its tool, its session and its origin. Precedence:
  the RUN outranks the record (a `cron:`-labelled session belongs
  entirely to the scheduler, label read from `/sessions`; an
  HTTP-channel run, whose every record carries origin `gateway`, belongs
  entirely to the serving layer), then the TOOL's capsule (`kanban.*` is
  the board), then the provider stream (`stream_end`), and the loop owns
  the rest. Five sources are the whole vocabulary: the `gateway`
  producer is the serving layer itself - `agent/api` stamps each run it
  starts with `core.WithRunOrigin(ctx, "gateway")`, `SessionEventObserver`
  hands `(session, origin)` to the recorder, and the ring row carries
  `origin`. Every record lands in exactly one source; an empty enabled
  set means every source is OFF, not every source on.
- **Clear is a display watermark**, never a delete:
  `clearedThrough` holds the highest `seq` read at click time, rows at
  or below it stop rendering, the ring total in the meta line holds
  (the records are still read) and the log file is untouched - new
  records paint as they arrive. The meta line names the watermark
  ("cleared through N"). The button is disabled in the tail view (the
  tail is the file's own verbatim lines) and when the ring is empty.
- **Colors ride the existing ladder, one accent per source**: llm
  `--accent`, cron `--ok`, kanban `--text`, agent `--text-dim` (the
  loop is most rows, so it is the quietest), gateway a derivation of two
  ladder tokens (`color-mix(in srgb, var(--accent) 55%, var(--text-dim))`)
  - the palette carries no fifth hue and the accent's dimmed variant is
    the serving layer's: it sits beside the stream it carries, and a theme
    override recolors it for free. `--unread` and `--err` are
    semantic-only and never decorate a source. The accent paints the
    chip's dot/border and the row's type cell; the level rail above it
    keeps its own meaning (error `--err`, warn `--accent`).
- **Filters differ by kind, on purpose**: the session scope is a SERVER
  parameter (the ring's `Page()` selects the newest N of that session;
  filtering the newest N of everything would starve a quiet session),
  while errors-only and the source chips are CLIENT filters over the
  fetched page - one page is `limit=1000` against a 1024-record ring,
  i.e. the whole live history, so a toggle is instant and costs no round
  trip.
- **Rows paint newest first** and the DOM is capped at 300 (the ring is
  1024 records; the meta line carries "N of M events" plus the error
  count and the ring's fill). Error rows carry a `--err` rail and level
  cell, warnings the accent rail; a row's failure text rides its own
  line, and the session column appears only in the all-sessions scope.
- **Refresh is bounded by mount**, not a permanent poll: fetch on open
  plus one `REFRESH_MS` (5s) interval cleared on unmount - the dock
  unmounts a sibling-activated outlet, so a background tab costs
  nothing. The push channel (`composables/socket.ts`) carries a CLOSED
  topic set of five names the client speaks (chat, chips, canvas, runs,
  health - the server's sixth, `logs`, lost its client half with the
  raw-tail pane), none of them an observability topic;
  riding it would be an engine-side change
  (`agent/api/sockets.go`), so v1 does not pretend to subscribe.
- **Degradation is a sentence, not a blank pane**: a 404 from the
  events route reads "observability module is not loaded" (the capsule
  is toggleable - disabling it drops both routes whole), a 404 from the
  tail reads "no log file" (logging off, or a logger with no path), and
  a transient failure never wipes the last good page.
- The view is the capsule's own (`harness/observability/ui/
ObservabilityTab.vue` + the pure `rows.ts`); the shell's registry
  keeps the composition (`TAB_MODULES`, the bottom home) and `app.vue`
  binds the component from `module-tabs.generated.ts`, passing
  `focusedSessionId` as the default scope. Pinned by
  `webui/test/observability.test.ts`.

## Terminal and browser panes

Two module capsules complete the main surface (terminal + browser):
the terminal module hosts a PTY in the
bottom pane (`TerminalTab`, journey 95), and the browser module hosts
an any-origin iframe tab in the main area (`BrowserTab` over
GET/PUT /browser/last, the resume URL; sites refusing embedding get
an explicit fallback panel, journey 96). Both are in-process capsules
of the module table (docs/architecture.md). Both views are the
capsules' own - they ship at `harness/<name>/ui/` and the shell's dock
outlets bind them from the generated module-tabs manifest
(`module-tabs.generated.ts`; the shell's registry in
`dockables.ts` keeps the composition: `TAB_MODULES`, the pinned-root
order, title/icon/policy). Removing a capsule drops its manifest
entry - the tab hosts nothing, same shape as a removed panel capsule.

## Related

- [webui.md](webui.md) - the rendering kit these surfaces are built from
- [api.md](api.md) - the HTTP wire they ride
