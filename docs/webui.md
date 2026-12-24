# Web UI Reference

The omega web interface: a Nuxt 4 single-page app with a dock-based
shell (VS Code-style: menu bar, persisted pane tree, status bar). In
dev it runs via `nuxt dev` with a nitro devProxy to the dev omega on
`127.0.0.1:8098`. In production the built SPA is embedded into the
omega binary via `go:embed` and served by the HTTP channel at `/`. An
installed instance owns port 8099; the dev tree's omega serves 8098.
The two never touch each other.

Source of truth: `webui/` (contracts below), `api/static/`
(the committed built bundle), and the wire contract in [api.md](api.md).

Design law lives in [`.agents/DESIGN.md`](../.agents/DESIGN.md) -
iconset, icon sizes, theme tokens, the composer shape, UI families,
a11y, the architecture bar. This file is the map: values, anatomy,
mechanics. Laws are not restated here.

## Design tokens

The token laws (the invention ban, unread-only `--unread`,
dark-first/light-parity, recolor-only overrides, defaults for new
tokens) live in [`.agents/DESIGN.md`](../.agents/DESIGN.md). The
value map, `assets/css/main.css`:

- Accent: `#E8833A` (the single accent).
- Radii: 8px (panes) / 6px (cards) / 4px (chips).
- Type: Public Sans (`--sans`) + JetBrains Mono (`--mono`) - tokens in
  main.css `:root`. Two type tiers, both px:
  the identity tier (`--ui-font-size` 14px - the one reading size for
  prose; `--code-font-size` 13px - scripts, logs and diffs;
  `--ui-line-height` 1.2, `--ui-font-sans`/`--ui-font-mono` aliasing the
  two stacks) is the kit root's type system, so a kit component inherits
  the app's size and not its own 13px base; the row tier (`--row-name`
  14px at `--row-name-weight` 500, `--row-desc` 12px, `--row-meta` 11px,
  `--row-pad` 10px) is the dense list row. Body text reads
  `--ui-font-size`; there is no rem scale and no hero heading style, and
  sizes outside the two tiers remain per-component.
- The light ladder (the `html[data-theme='light']` block in main.css):
  `#ececec` z0 / `#f7f7f8` z1 / `#ededf0` z1-raised /
  `#ffffff` z2, stroke `#d5d5da`, text `#1a1a1d`, text-dim `#6a6a72`,
  plus the light shadow overrides. Theme selection rides `auto |
light | dark` (`ThemeMode`, composables/omega.ts) plus `theme:<name>`
  custom themes from the picker.
- Theme overrides: YAML files in `<home>/themes/` (one per theme,
  token overrides, `base:` + `name:`). Served by the HTTP channel
  (`GET /themes`, hot-reloaded from the folder poll), applied live from
  the theme picker - tokens map 1:1 to module components' styling, so
  overrides recolor modules for free.
- The bridge: `webui/app/composables/tokens.ts` is the single
  programmatic view of the `:root` set. Each property carries its
  `:root` value, its light-ladder value where the light block overrides
  it, its kind (`color`, `radius`, `shadow`, `font`, `layout`), and
  whether a user theme may override it. The overridable half is exactly
  the `api/themes.go` `themeTokenKeys` allowlist (16 keys: the fourteen
  color tokens - including `warn` and the modal backdrop's `--scrim` -
  plus the two layer shadows; the kit's `--ui-text-dim` is one of them and
  its value is `var(--text-dim)`, so the kit inherits the app gray instead
  of a second copy); radii, the type sizes, the families and `--menubar-h`
  are structural and never overridable.
  Primitives read the bridge (`cssVar()`); styles name the same tokens,
  and `webui/test/tokens.test.ts` pins both directions - a `main.css`
  rename or a Go allowlist change without the bridge is a red test, and
  no kit component may carry a literal color or an unregistered
  `var(--x)`.

## Geometry contracts

Constants in `main.css`. They are contracts, not suggestions - tuned
over many measured rounds, and changing one requires re-checking all
the others:

| Constant            | Value                            |
| ------------------- | -------------------------------- |
| MenuBar height      | 35px                             |
| Window control cell | 46px wide, the bar's full height |
| StatusBar height    | 29px                             |
| Tool pane floor     | 128px                            |
| Chat pane floor     | 320px                            |
| Gutter (divider)    | 8px                              |
| Mobile breakpoint   | 768px                            |

**The document root never scrolls.** `.shell` is the app frame: the
root (`html, body, #__nuxt`), `.shell` and `.pane-area` each clip, and
inner surfaces own their own scroll - the transcript, the session list,
the settings body, the file tree and a fenced code block all scroll
inside their box. Two rules hold it: `.shell`'s column is
`minmax(0, 1fr)` (a plain `1fr` takes the widest child's min-content
as its floor, so the top bar's chrome pushed the frame past the
viewport) and the bar's caption lane shrinks (the three 46px cells
compress when the band is narrower than its chrome). Without the pin
one overflow manufactures the second axis: a host drawing CLASSIC
scrollbars takes width for the vertical one, height for the
horizontal one, and `100dvh` still resolves to the full layout
viewport, so the whole SPA slides inside its own window.

**Top bar seats**: three regions
on the 35px bar. The BRAND is ONE element far left - `Ωmega`, the glyph
and the word in a single span whose text is its accessible name (the old
lone-glyph brand and the centered `Omega` wordmark are both dead). The
NAV CLUSTER (back / forward / the fake-input palette affordance / the
palette trigger) is ABSOLUTELY centered: `left: 50%` +
`translateX(-50%)` on the menubar's FULL width - the dead-center trick
the wordmark used, so the cluster stays centered whatever the left/right
widths are; never spacer-balanced. The EDGE TOGGLES (left / bottom /
right) and the settings gear stay pinned far right. Back/forward dim via
the REAL `disabled` attribute, never a lookalike. Below the 768px
breakpoint the CLUSTER HIDES and the toggles STAY - they are the drawer
handles. The palette SEAT (`.nav-palette-input`, 420x24, `26vw` cap)
holds the live `HH:MM` clock while the palette is closed - a button
dressed as an input, one click = the ctrl+k intent, the `nav-palette-clock`
span decorative (`aria-hidden`) so the affordance's name stays the
command-palette hint. **Opening the palette takes the seat over in place**: the palette's own
field teleports into
`#nav-palette-slot` (a `display: contents` anchor inside the cluster, so
the field is a flex item in exactly the box the clock filled), the clock
button stands down, and the bar's other chrome - the back/forward arrows
and the Ctrl+K toggle - hides by `visibility` (never `display`), which
keeps their layout so the seat cannot slide sideways mid-takeover. Esc
closes the palette and the clock returns, still ticking (the timer belongs
to the cluster, not to the button). Both palette doors ride app.vue's ONE
`paletteOpen` state, so both land on the identical state, and a
pointerdown anywhere outside the palette closes it (the scrimless
overlay listens on the document; the `data-palette-trigger` markers and
the teleported field itself are the exemptions, so a click that opens
cannot close on the way out).

**The title-bar lane (desktop window only)**: inside the Wails
window the header IS the title bar - the window is frameless, so the
system caption no longer stacks above the bar - and a WINDOW CONTROLS
lane sits pinned to the bar's right end: three EQUAL cells (46px wide,
each the bar's full `--menubar-h`) for minimise / maximise / close. The
maximise cell shows the restore glyph from the window's REAL state
(the framework's `windows:WindowMaximise` / `windows:WindowUnMaximise`
events), never from a click count. The lane is sized by its cells -
never a fixed width - and it is the ONLY space the bar reserves: the
nav cluster keeps its absolute centre. The cells are native caption
hit-test regions published by the page, so the press is a real Win32
caption press (the page only paints it, hover included), and the bar's
non-interactive strips are the drag surface - the brand and the spacer
(`data-caption-region`) - over which the OS owns the double-click
maximise, the caption system menu and the edge resize borders. A plain
browser tab renders none of it: the lane exists only where the Wails
Core shim does (`window._wails`), which `omega serve` in a browser never
has, so the browser header is unchanged.

The lane is the PAGE's, and the frame is the HOST's. A page announces it
with `{"omega":"chrome:ready"}` when the composable arms; the host keeps
the window frameless for it. A page that predates the lane draws no
cells, so at each navigation the host waits a 5s bound: nothing
announced AND a page other than the app's own origin hands the caption
back to the OS (`SetFrameless(false)`), which restores minimise /
maximise / close above the page. A late announcement after that puts
omega's own bar back. The app's own origin never un-frames - a cold
start would flash a native bar under omega's header.

**The command palette's geometry** (VS Code
quick-open): the panel HANGS from the top bar. Its top edge is
`var(--menubar-h)` - the same number the bar's own height reads - so the
seat you took over and the results below it read as one control, and it
is centred on that absolute-center section (420px wide, capped at
`100vw - 24px`). `position: fixed`, z 200: it overlays the panes and
never pushes them, with no scrim (the panes stay readable behind it).
That anchor is kept exactly as merged (both open paths land on x/y
505/35, 420 wide) but the panel is now the results
dropdown ALONE - the field lives in the bar's seat, so the list drops
from the bar's lower edge. Both open paths - the seat click and Ctrl+K -
ride ONE toggle, so they land on ONE geometry.

**Honest floors**: the floor is a
PER-COMPONENT registry fact, not a sidebar rule. `DOCKABLE_MIN_PX`
(composables/dockables.ts) attaches every dockable's `minPx` - chat is
the only 320px component (`CHAT_FLOOR_PX`), every tool component floors
at the shared 128px pane minimum (`MIN_PANE_PX`). One floor law backs
BOTH sides of every divider: the reveal's "no room" check and the
divider drag clamps read the same number through `paneFloorOf` /
`minDockPx` (composables/dock.ts) - a chat-holding pane keeps 320 on
both sides of a split; a tool pane keeps 128 from both sides. A reveal
or split that cannot seat every pane's floor does not squeeze into a
lie: it is refused and the shell surfaces the one-line toast
"no room - close a pane first" (app.vue) instead of a sub-floor pane.

The gutter divider (`PaneDivider`) retains its snap rebase mechanics:
the sidebars keep the +320 ladder (a rung at 320, 640, ... absorbs a drag
within +/-15px), and on a drag between two FLEXIBLE panes the shares
re-derive from the frozen pre-drag baseline (c50b749). The drag resizes
ONLY the two panes adjacent to the divider (the VS Code rule): every
other pane keeps its measured pixel width, so every other divider keeps
its x. A divider with a FIXED pane on one side writes that pane's px and
the ADJACENT neighbor absorbs the change 1:1 - every other flexible
sibling holds its measured px (before it, the flex reflow spread the
delta over the whole flex space, so a small pane beside a big one
tracked the pointer at a fraction of the drag). Fixed panes drag down to
the shared 128 floor. When an adjacent child is itself a split, the
change lands on THAT split's child nearest the divider and the split's
fractions are re-derived so its far children keep their pixel width - a
group never scales as a whole (that was the bug: the dragged pane's
sibling group shared the gain by ratio and moved its own divider too). A
pane that hits its floor passes the overflow one pane further out, in
the drag's direction; a divider with nothing left to take stops there
(the flat pair's wall). The payout is recomputed WHOLE on every event from
the drag-start leaf snapshot (not from the tree the last event left), so a
stroke that returns out of a push restores the pushed panes instead of
leaving them floored, and the wall is the leaves' actual give - a
three-level push walks past the near leaf one pane at a time. A child split
ACROSS the dragged axis has no
near leaf - its children run parallel to the divider - so its whole box
absorbs and its own fractions hold. The BOTTOM edge has no ladder: it
follows the pointer 1:1 between its floor and the chat floor above - no
share ceiling - so the drag runs to the top of the range with no rung to
fight. Below the mobile breakpoint the sidebars collapse into slide-in
drawers over a scrim; chrome (menu/status bar) rides above all overlays:
drawers z12, scrim z10.

**Same-pane split drag** (the VS Code read): tab
drag-and-drop runs ONE pure formula behind both the commit and the
ghost preview. Dropping a tab on an EDGE zone splits the target pane
and lands the dragged tab in the new half-pane; a drop on the CENTER
zone focuses/reorders within the target's bar. A pane's OWN edge
half-zones split that pane - center body drops stay focus-only.
A STACKED MEMBER'S HEADER ROW IS NOT A BODY ZONE: a release there takes
the stack path instead (the section seat, below), never a split.
Refusals render the hatched-red ghost with the reason: a pane of the
gesture vanished, a shell or sidebar asked to split ("a shell stacks
its views - it never splits"), the locked sessions tab as the dragged
view (it never leaves the left shell), a multi-instance tab asked to
join or host (its own session state is the instance).

**The sidebar shape law (canvas C2)**: a pinned shell (left, right,
bottom) is TABS + ONE container. It stacks its views as collapsible
rows of that one container - a chip released on a chip, on a member's
header row, or on the shell's body half (the top half takes the first
seat, the bottom half appends) - and it NEVER splits: no column split,
no row split, no local split tree. The shell's two columns ARE the two
sidebars, so the split-sidebar gesture is DELETED, not refused: a
sidebar body has no left/right half at all (`zoneForPointer`,
composables/dockdnd.ts, reads a sidebar's vertical lane only), its
actions menu carries no "split right" (`splitFitsZone`,
composables/panes.ts), and the store's split law refuses a shell's
split from every entry point (`splitLawRefusal`, dock.ts). The
hatched-red "a shell stacks its views - it never splits" line survives
as the pure law's guard, so no gesture reaches a shape the law forbids.
The sidebar's strip identity is its own: 28px icon chips with no `+` and
no split actions, so the icons-bleeding-at-the-sidebar-bottom class - a
text strip crushed into a narrow column - cannot come back. The column
split that grew the bleed is deleted; no overflow fix is owed to the
deleted element.

The universal panel band (`components/ui/TabBand.vue`) is a geometry
contract too: every tab panel (module tabs: files, cron, logs, skills,
tools, agents, notifications, insights, settings, kanban, mcp,
extensions; plus the sessions sidebar) renders ONE band (tab title
left, tab actions right, 22px min-height, 14px lead-in clearing the
-8px pane tuck, `lead=false` where the host supplies its own padding).
The band renders OUTSIDE the panel's scrollport, structurally pinned:
scrolling the body never moves the band. Band action buttons use the
shared `.band-tool` look (dimmed at rest, hover raises, disabled 0.4).
The `strip` variant is the pane tab strip's header: the same component,
no panel numbers - the `.dock-tabbar` row (35px, pinned panes 34px) is
the one source of its geometry, and the chips render through the kit's
`TabStrip` (see The dock model).
The BAND POSITION CONTRACT: the tools/settings/insights
tab roots stop sitting the band inside - the band is the host frame's
top row, never a child of the scroll body (the 22/14 numbers above are
the shared contract; a module panel that renders its own inner band is
a review finding).

**Frame rails**: a rail renders ONLY across a GUTTER between two
horizontally-adjacent cards - the row divider's own top/bottom strokes,
spanning exactly the divider's 4px width, aligned to the cards' border
rows. Nothing else strokes. The old whole-width pane-area strokes are
dead: a stroke never appears where a surface's own border is not -
one card means zero strokes, the card's border is the whole edge. The
menubar keeps its border-bottom and the statusbar its border-top; the
pane-area contributes no connecting stroke. Desktop law only.

## Registry rows and the toggle pill

The UI-family laws live in [`.agents/DESIGN.md`](../.agents/DESIGN.md).
The anatomy map:

**The registry row**: LINE 1 the name (the row tier: 14px at weight
500, full opacity), LINE 2 the subtitle (dim, smaller: the mono
schedule, the description, transport + status, module counts), and
exactly ONE control on the right, top-aligned with line 1. Expanded
content renders below the row-head in its own indent, seated on the
same paddings. Shared definition in
`assets/css/registry-row.css`, five consumers (cron, tools, skills,
mcp, modules). Status dots speak dot + word: green active, dim
sleeping (the agents roster's law); an enabled/disabled text label is
dead - the control column rides the pill.

**The toggle pill** (`components/ui/TogglePill.vue`): the row switch,
built on the foundation's `Switch` through `SwitchControl` - the kit
switch look (34x18 track, 14px thumb, `--accent` when on, `--stroke`
at rest) lives in `SwitchControl.vue` once, and the pill carries no
look of its own. The host passes `state`, `label`, `hint` and
`disabled`; the `state` is the switch's controlled value and the kit's
flip emits the one `click` intent, so a host never holds a next value.
No `:checked` prop exists on the pill itself for Vue's prop diff to
skip, so the stale-arm re-render trap is structurally dead for every
host that adopts it. ONE CLICK IS ONE SWITCH: the pill emits a single
intent per activation and carries no armed state and no confirm label,
so the arm/confirm two-step that used to make every toggle need a
double click cannot come back through the shared component. The host
owns the write path and re-renders the row from the server's answer;
the consequence text (what an exclusion means, a module's dependents)
rides the pill's `hint` in BOTH the accessible name and the title
(one composed string, so a screen reader hears the
consequence a hover tooltip would hide) - always informative, never a
gate. The host's class and its `on` class ride the switch button, so
the row paint hooks and every journey selector keep working. The
kit's native button is the keyboard path: Tab reaches it, Enter and
Space fire the same single switch, and no key handler rides the
wrapper. Adopted across the registry tabs (skills, tools, agents, MCP,
modules) and the agents roster; the MCP tab's "from mcp.yaml" caption
is gone (rows speak transport + live state from GET /mcp/servers). The
default agent's pill is non-interactive - the default
agent cannot be disabled (api.md's 409).

**The segmented control** (`components/ui/SegmentedControl.vue`): the
choice between two or three options, built on the foundation's
`SegmentedControl`, `SegmentedControlItem` and
`SegmentedControlIndicator`. The options are the host's
`{value, label, disabled?}` data; the wrapper emits
`update:modelValue` on a pick. The kit owns the radiogroup roles, the
one roving tab stop, the arrow keys, Enter/Space and the hidden radio
that takes part in a form; the indicator slides to the checked option
through the kit's measured `--segmented-control-indicator-*` box. The
look is the band chip paint (`.band-tool .kit-tool`) plus the token
fill and the `--text` weight on the checked option. The choices that
use it: the cron job form's kind (2) and deliver target (3), and the
board and logs band scopes (this board / all boards, this session /
all sessions). Every other choice (settings knob selects, the agent
form selects, the board switcher, the insights window) stays the
themed select `KitSelect`.

## The context menu

One menu for the whole window. `composables/contextMenu.ts` owns the
store and the laws; `components/ui/ContextMenu.vue` is the only
surface, mounted once by `app.vue`. A surface never keeps a menu of its
own: it registers a flat row list (`openContextMenu(x, y, rows)`) and
the store does the rest.

- **Every surface, one menu.** Omega menus fire on omega chrome (tabs,
  panes, sidebars, cards, the statusbar, the canvas) AND on browser-rendered
  content: the chat message, a selection, a code block, a link, an image, the
  chat's empty area, and every editable field. `composables/contentMenus.ts`
  owns the content row builders and the window-level fallback; a surface
  registers its rows through the injected service, and the fallback answers
  only when no surface did. The desktop runtime disables WebView2's native
  menu (`DefaultContextMenuDisabled`) so the SPA's menu is the only one -
  the browser keeps its native menu where nothing registers.
- **The content grammar.** A message menus Copy, Quote reply (text only),
  Branch from here, Continue (assistant only) and Edit (user only); a
  selection menus Copy and, where a composer can take it, Ask about this; a
  code block menus Copy and Save as file; a link menus Open in new tab and
  Copy link; an image menus Copy image, Open and Save; a text field menus
  Cut, Copy, Paste and Select all (Cut and Copy dim with no selection); the
  chat's blank area menus New session and Paste.
- **The selection-drag kill law.** A right-click that lands while the left
  button is still down belongs to the selection gesture, not to a menu: it
  is swallowed with no menu at all.
- **Rows are verbs that can act.** Separators are spacing, not verbs,
  and a list with no fireable row opens nothing at all - the right-click
  does nothing rather than showing a menu that lies. Leading, trailing
  and doubled separators are trimmed at registration.
- **Placement.** The menu opens at the cursor (the foundation menu's virtual
  anchor at the click point), flips up/left when the measured box would run
  past the viewport edge, then clamps to a 4px margin, so it is always fully on
  screen.
- **Keys.** Escape closes, ArrowUp/ArrowDown move the selection over the
  fireable rows (wrapping, skipping separators), Enter fires. A press
  outside closes; the surface is invisible for the frame before its own
  box is measured so it never paints at the wrong spot.
- **Selects what it menus.** A right-click on a row selects that row
  first, so the verbs act on the thing the user pointed at.
- **Dock tabs are the first surface** (`dockTabMenuItems` in
  `composables/dockables.ts`): Close and Close others. Close follows the
  tab's own X - absent on an uncloseable component and on the last main
  pane's locked lone tab; Close others appears only when another closable
  tab exists.
- **Sidebar rows are the second** (`sessionMenuItems`,
  `agentMenuItems`, `cronMenuItems`, one pure builder per capsule's
  `ui/` dir): a session row menus Rename (the row's inline editor),
  Branch, Export, Copy id, Archive or Unarchive, Delete and, on a running
  row only, Stop; an agent row starts with Edit agent (the agent's edit
  form in the second pane) and offers Sleep (only while the roster says
  awake - it ends a running wake) and Delete (never the locked default);
  a cron row starts with Run now (`POST /cron/run`, one fire the schedule
  did not order) or Stop run (`POST /cron/stop`, only while the row
  carries the live mark), then Edit scheduled job (the job's form pane),
  Edit as yaml (the crons.yaml tab through the config-document door -
  a document the tab cannot write still opens, read-only), Pause or
  Resume (the `enabled` flag) and Delete (never an agent-owned
  job, whose file main's delete route cannot touch). The empty space of
  each list is its own menu: the left bar's chats list
  (`AgentChatList.vue`) offers New agent, then New session, then
  New ephemeral chat; the scheduled jobs list offers New scheduled
  job, each opening the same create form or new-chat door the surface's
  own button opens; an empty list gives the same rows. The chats list
  pages each opened agent's
  chats five at a time: five show at first, the Show 5 more line adds
  five and stays while chats hide, the Show 5 less line hides five while
  more than five show, and five or fewer chats show no line at all.
  A chat with no title reads "New chat" in the list and in its tab: a
  technical id never stands in for a title (a row's `title` attribute
  still carries the id). A generated title arrives on the chat topic's
  `session_title` frame; the shell hands it to the list and the open
  tab, so the row and the tab show the new title at once with no page
  reload, for the main agent's chats and for an agent home's alike.
  Every row is an existing verb - a route or a client intent the surface
  already carried - so the menu is a second door to the same paths.
  `RegistryList` takes the builder as `row-menu`; a row surface that
  registers nothing keeps the browser's own menu. The cron console
  row also wears its last fire's status dot (green ok / red error /
  orange never fired), pulsing while a fire is live, and prints the
  result line in the same voice the settings cron section uses
  (`triggerLine`: `ok - <stamp>`, `error - <stamp>: <note>`, `running`
  while a fire is in flight) - one shape on both surfaces.
- **The statusbar is the third** (`components/shell/statusStats.ts`):
  every stat with a check state, one click hiding or showing it, then
  Reset statusbar - the last row, and the one write that clears the
  whole hidden set (an id-level toggle per hidden entry, so every stat
  shows again; dimmed when nothing is hidden). `checked` IS visibility.
- **Hiding is a flag, never a close.** A hidden sidebar chip keeps its
  seat, its ref and its pane; only the chip stops rendering (the pane body
  follows the active visible chip, so a hide never blanks a pane). The
  set lives in the layout record beside the tree, so it survives a reload,
  and the strip - the surface that stays visible - carries the restore
  list. Opening a view from the palette or the menubar clears its flag.
- **Board cards are the fourth** (`cardMenuItems` in
  `harness/kanban/ui/board/cardMenu.ts`): Open (the card's own click -
  the detail drawer), Copy id (client-side through the one clipboard
  path; the notice follows the copy's own answer, so a refused copy
  never reads as "copied"), Stop on a running card (the lane arrow's
  own PATCH to blocked, plus the card's live session run stopped
  through `POST /sessions/{id}/stop`), Archive, which is the lane
  arrow's own PATCH to the archived lane, and Delete, the drawer's
  DELETE /tasks/{id}. A card already archived carries no Archive row
  and an idle card carries no Stop: the verb cannot act, so the row is
  absent. Delete is irreversible, so it arms on the first pick (the row
  reads Confirm delete on the next open) and only fires on the second -
  the drawer's own armed confirm stays its door's, one confirm per
  pick.
- **The board surface is the fifth** (`boardMenuItems` in
  `harness/kanban/ui/board/boardMenu.ts`): Rename and Delete, the board
  dropdown's own two picks (PATCH and DELETE /boards/{name}). Delete
  shares the dropdown's ONE arm state, so the same destructive verb
  never grows a second confirm. A right-click on a card, in the drawer
  or in a text field keeps that surface's own menu, and no board
  selected means no rows at all.
- **The capsule interiors are the sixth** (`skillMenuItems`,
  `toolMenuItems`, `mcpMenuItems`, `fileMenuItems`,
  `notificationMenuItems`, one pure builder per capsule's `ui/` dir): a
  skills row menus Open (its viewer tab), Export (`GET /skills/export`,
  the folder as a tar.gz download), Enable or Disable, Archive
  (`POST /skills/archive`: the folder moves into `.archive`, backed up
  and ledgered, so the exit is reversible) and Delete (the editor's one
  armed confirm); a tools row menus Enable or Disable
  and nothing else, because that is the only verb the tab owns; an MCP
  server row menus Open (its detail), Edit (the detail's entry form, saved
  through `POST /mcp/save` - the route the CLI rides), edit as yaml (the
  whole mcp.yaml document in its main-pane tab, the fields the entry form
  does not carry, and it opens read-only when the document is), Enable or
  Disable and Delete (the detail's one confirm); a file tree row menus New (the
  tab's own new-node form,
  file mode, with the row as target), Rename (the same form in rename
  mode, `POST /files/rename`) and, on a file, Open, Copy and Copy
  path through the one clipboard path, plus Add file to chat through the
  composer's own attach lane (absent without a bound chat tab), while a
  directory row keeps New, Rename and Copy path; Delete
  (`POST /files/delete`) arms on the first pick and removes on the
  second, the board card's one shape; a notification record menus Clear
  (this record, `DELETE /notifications/{id}`) and Clear all (the whole
  feed).
- **The canvas has no rows to register.** In 0.17.4 the canvas
  view-model has no rendered node surface - the generic panel renderer
  left with the canvas tab fold (`canvas.test.ts` pins its absence), so
  each panel's rows ride its capsule's own UI and the chat transcript.
  The panel action vocabulary (chat stop/retry, cron refresh, kanban
  complete_task/switch_board, notifications mark_read/mark_all) holds no
  node rename and no node delete, so a canvas node menu would have
  nothing to fire. Adding those verbs is backend work, not menu wiring.
- **The long tail is chrome too** (`paneMenuItems` in
  `composables/panes.ts`, `components/settings/settingsMenu.ts`,
  `harness/terminal/ui/terminalMenu.ts`). A main pane's own area - its
  strip's free band, an empty pane's body - menus Close pane where the
  pane's actions popup offers remove, then the popup's split verbs below
  a rule; a pinned pane (a sidebar, the bottom shell) registers nothing.
  The settings tab's one standard
  row is Close, offered only where the dock would let its X close, and a
  right-click inside an editable field (or the config editor dialog)
  answers with the input grammar - Cut, Copy, Paste, Select all - so paste
  keeps working there. The terminal is chrome by
  the design line, so its right-click is Copy / Paste / Clear - Copy
  disabled on an empty selection, Paste handing the clipboard to xterm's
  own paste through the one clipboard read path.

## Motion

main.css's header states the law: "Motion: streaming cursor + message
fade only." Three keyframes exist and nothing else moves via
`animation` - `blink` (1s steps(2): streaming cursor + thinking-live
ink), `fade-in` (0.18s message arrival), and `status-pulse` (1.6s:
session-row streaming status glyph - dot or star, not just color).
Everything else animates through `transition`, not keyframes.

## The dock model

- **The chrome is the kit's.** `DockPane`'s header is the kit's
  `TabBand` in `strip` mode and its chips are the foundation's `Tabs`
  through the wrapper `ui/TabStrip.vue`: `TabsList` is the scrolling
  `.dock-tabs` row and each chip is a `TabsTab` rendered as omega's own
  markup through the kit's render slot (glyph, unread badge, title
  tooltip, close seat). The kit owns the tablist/tab roles, the selected
  state, the roving tab stop and the arrow keys; the dock owns which tab
  is active (the controlled value), the drop caret and the persisted
  layout. The tab and pane right-clicks register rows
  through the injected `CONTEXT_MENU_KEY` service, never a local menu
  store; `DockDivider` renders the foundation's `Separator` (role and
  aria from the behavior package) and keeps the shell's pointer gesture.
  DOM roles, aria, the drop caret, the key grammar and the persisted
  layout are unchanged - the kit owns the composition, the dock owns the
  semantics. The drag ghost stays content markup: a preview has no
  interaction of its own, and its glyph is the kit's `Icon`. The
  inspector panel stays a chrome-free module host - the pane around it
  (strip, divider, drop zones) is the compositor.
- **The shell is a pane tree, not fixed slots.** `composables/dock.ts`
  owns the persisted tree (splits + panes, under the desktop
  persistence key); `DockSplit`/`DockPane`/`DockDivider` render it. The
  same record carries the closed shells' stows and the visibility sets
  (hidden sidebar chips, hidden statusbar stats); a record with none of
  them keeps its older shape. A
  bare pane can be the tree root (all sidebars closed) - the renderer
  has an explicit single-pane root branch. A tree with zero panes is a
  bug, not a state.
- **Pane model**: left sidebar = sessions pane (pinned singleton, no
  X); right sidebar = inspector pane with the fixed module tabs (Files,
  Git, Cron, Skills, Tools, Agents, Settings, Kanban, Modules, Insights,
  MCP, Inbox - no X); the bottom panel under the main pane
  hosts the Logs tab (the structured event stream over a raw-tail
  chip; named "Logs" since the old raw-tail pane retired) and the
  Terminal, and its band carries its own close (the same X the strip
  uses) wired to the menubar toggle's hide: the layout record remembers
  the closed edge and a reload boots the pane closed;
  middle = main pane. The LAST main pane never closes its
  PANE: `removePane`
  (and the move-out
  auto-close) refuse it as a no-op - the main area never reaches zero
  panes. The pane X shows on hover and only while another MAIN pane
  exists (pinned shells don't count toward that census). **The last tab of
  a main pane closes when another main pane is open, and the pane closes
  with it; only the last main pane's lone tab stays locked** (see THE
  LOCKED LAST TAB below), so nothing is seated in a closed pane's place.
- **THE CHIP LABEL RULE**: a chip sheds its title only when the strip is
  short of room - a sidebar pane (the rail's whole job) or any pane
  narrower than `NARROW_MAX_PX` (360, `composables/narrow.ts`). A bottom
  panel strip keeps its labels: it spans the window, so hiding them
  spends nothing and costs the names. `iconOnlyStrip` (`ui/tabStrip.ts`)
  is the one predicate, fed by the pane's own measured width; an
  icon-only chip keeps its `aria-label` and `title`, a text chip reads
  its own label.
- **THE SIDEBAR SHAPE** (canvas C2): a pinned shell (left, right,
  bottom) is one column of content - a tab bar plus ONE container whose
  views stack as collapsible rows. It never holds two columns side by
  side; the shell's two columns ARE the two sidebars. Record v5 writes
  that shape: a record below it that carries a shell's saved local
  split tree - the deleted two-card model's work - folds into one
  container on load (`foldGrownViews`, dock.ts), while a main-area
  layout has no such tree and loads untouched. The boot counts a repair
  (`bootRepairs`, the raw record backs up first), and the boot's own
  re-persist writes v5 so the fold never runs twice.
- **THE STACK PERSISTS** (a `members` list on the record's tab): a view dragged onto a tab
  becomes that container's member and the grouping rides the layout record as per-user
  state - the tree stays the single truth, no manifest declares a group, and a record
  written before the field loads as the merged one-view shape. A release on a stacked
  member's HEADER ROW takes the same path at the pointer's seat: the view lands as a
  section above or below the row it hit (`foreignDropTargetAt`), the row previews that
  seat with the accent insertion line, and the band's drop-on and the header drop write
  the same record for the same seat. Stored layouts are not migrated - a pane already in
  the older shape keeps rendering until its next drop. A member the app no longer
  registers drops on load and the container returns to that default, never a refused
  record or an empty pane. **UNSTACK returns the view to its seat-map home**: the class's
  own zone's shell, else the first zone the class may occupy that is still open - through
  the host chip's `Unstack <view>` row or by dragging the section out (onto any strip, or
  onto another pane's body; its own body is still its container). The returning view
  lands focused and visible, and the last member leaving retires the member list, never
  the host. The strip's restore list shows the member tree under its host (nested rows),
  and `+` stays the new-session door alone - drag is the only way INTO a group.
- **A STACKED MEMBER IS VS CODE'S SHAPE** (one header row, a sash, the row as the handle).
  `DockSection` draws ONE 28px row per member - chevron, the view's glyph, its title - and
  the member's own `TabBand` teleports its lead and action seats INTO that row (stacked,
  the band draws no header of its own: `STACK_MEMBER_KEY`, `composables/stackmember.ts`).
  A view without a band (the terminal, a config document) gets the same row, minus the
  seats, so titles align down the stack. The body stays MOUNTED while collapsed and hides
  with `display: none` + `inert` (the row's teleported controls must stay live; the hidden
  body still leaves the tab order).
  A `.dock-sash` between adjacent rows trades height between exactly that pair
  (`dragSectionSash`): the weights are px-shaped and keyed by `sectionKeyOf` on the host
  tab's `sizes`, so a pane resize keeps the proportions and a reload reproduces the stack.
  A collapsed member is a floor - the sash beside it is inert, and every expanded member
  keeps a `SECTION_MIN_PX` floor so nothing is pushed past the pane's bottom.
  The ROW IS THE DRAG HANDLE, pointer-driven (touch reaches it): a drag past 4px reorders
  the member inside the stack, a release OUTSIDE the stack's box calls `unstackView` and
  the view opens as its own tab. The context menu's `Unstack <view>` row stays the
  non-drag door. The old HTML5 member drag (`ROW_MIME`) is retired with it.
- **THE LOCKED LAST TAB** (the live eyeball on commit
  8eabefc7's never-zero placeholder): the LAST main pane's lone tab is
  locked. `closeTab` refuses the request and `DockPane`'s X renders
  dimmed and disabled there, so the main area never reaches zero panes.
  The last tab of any other main pane closes, and the pane closes with
  it, for every closable tab kind and every split direction. The `newtab`
  placeholder that used to seat in the
  emptied pane is RETIRED: a blank "New Tab" body was the "empty bad
  looking space" a closed chat left behind. Nothing is minted to fill
  an empty pane - a pane a GESTURE leaves empty (a fresh split group, a
  shell whose last tab was dragged out) renders the bar-less empty strip
  and a drop refills it. Two dead states are REPAIRED rather than rendered:
  a persisted `newtab` seat (`LEGACY_DOCK_COMPONENTS`) and a zero-tab pane
  from an older record both boot onto a fresh new-chat tab
  (`repairPaneSeats`, a counted boot repair - the raw record backs up
  first), and a pane whose last chat died with its deleted session seats
  the same fresh chat. The empty-pane component menu stays deleted
  (DOCK-EMPTY-ACTIONS).
- **The empty-pane component menu is DELETED** (DOCK-EMPTY-
  ACTIONS removal): the 15-button inventory that WAS the empty pane's
  content is gone, and the icons-bleeding-at-the-sidebar-bottom bug died
  with the element (no overflow fix was owed to a deleted element). The
  `dock-empty` body is a blank surface; do not build a replacement menu
  there - the 0.17.4 canvas class-law + menu work is the future home for
  adding views. Until then the refill path is a tab drag (or the
  menubar/palette openers).
- **Sessions lock to the primary sidebar** - open a session or hit `new`
  and it opens in the MAIN pane, focusing the existing tab instead of
  reopening.
- **The new-conversation DIM**: while the
  FOCUSED chat tab IS the draft conversation, every "new conversation" door
  would only focus the tab already on screen, so each renders dimmed and
  disabled - `aria-disabled` + `tabindex -1` and the one global
  `.door-dimmed` value (0.4, the house disabled number), dimmed but never
  removed, the same law the last-tab close X obeys. The doors: the sessions
  sidebar's `+ New Session` chip and its picker's `New Session` entry, the
  palette's `New chat` command, and a main pane's `+`. The fact has ONE
  owner (`app.vue`'s `draftConversationFocused`, the pure
  `isDraftChatKey`), provided once through `DOCK_DRAFT_FOCUS_KEY` and handed
  to the store sidebar as a prop (module UI imports no shell code) - no two
  doors can disagree, and a click still runs its honest action (focus the
  draft). The dim lifts the moment a send binds the tab to a session.
- **Dockables** (`composables/dockables.ts`): the registry of openable
  domains - the pinned shells (sessions sidebar left, the inspector
  tabs right, the bottom host under the main pane) plus the main-pane
  tabs: chat (multi, closable), the viewer (multi, closable,
  row-click only - the opener splits it in BESIDE the chat pane
  that asked, and a second preview stacks a tab in that pane),
  the browser (singleton main tab, closable - the
  menu opener focuses the one instance), the config documents
  (mcp.yaml and crons.yaml; singleton main tabs, closable, named
  after the file - the config-document door opens and focuses them,
  and may hand the tab unsaved text in the same call, which mounts
  as a dirty edit - the `+` menu never mints one), the state tab
  (singleton main tab, closable, a `+` menu entry - the machine's
  effective config truth from GET /config/resolved, rendered
  read-only: the serving pick, the masked provider stack, the model
  seats, and the written-vs-served hash pair), the terminal
  (bottom host,
  unclosable), the Logs tab (bottom host, unclosable - the
  structured run-event stream over the raw log tail; see its own
  section), the Inbox tab (the notifications feed; right pane, unclosable,
  inbox glyph - the bell died). The `newtab` placeholder left the registry
  under a legacy id (persisted seats are retired on boot). `inspector` is
  legacy
  only: deserialization still accepts the persisted id and modernizes
  it, nothing opens one. The retired wake tab (it had its own registry id
  before the merge), the `canvas` host tab and the
  modules cockpit tab left the registry - the wake roster folded
  into the left bar's chats list, the canvas renderer into the settings
  MODULES page (`composables/canvas.ts` stays as the shared view-model store
  - snapshot GET /ui/canvas, delta merge, the action pipe, the toast
    funnel), and the module lifecycle surface is CONFIGURATION: the settings
    column lists every module with its switch (or its always-on chip), and
    the Modules page under OMEGA > System carries the rows with live
    toggles, the expandable tools/commands/panels detail, a module of the
    always-on tier (server, agent-loop, provider, observability,
    notifications, prompt) as a chip - the toggle endpoint refuses it at the
    seam; `/modules`, `/extensions` and `/panels` open that page. The
    Technical info switch (off by default, remembered in
    `omega.settings-technical`) hides the Modules page's tools/commands lines
    and always-on chips while it is off; row names and switches never depend
    on it. The `tools` row carries
    the loop's four `toolcalls.*` built-ins in its expanded detail, marked
    "always on while the module is on" with no individual toggle: the tools
    switch is their master cut, and the row's own tool count stays the
    module's own tools. Settings is an ON-DEMAND
    main tab: the menubar gear beside the right-sidebar
    toggle opens it, it closes like any tab, and the boot retires a
    persisted inspector seat (`retireInspectorSettings`). The `+` menu
    still carries no settings entry - the gear is the entry point. A module
    panel's dock tab menu carries one `Settings` row that opens the settings
    page with that module picked.
- **The runtime module gate**: a dockable whose pane body
  ships from a capsule's `ui/` dir is MODULE-OWNED, and the ownership map is
  DERIVED from the composition manifests (`modulePanels` + `moduleTabs`, the
  generated capsule scans) - never a second hardcoded list. A module owns the
  pane its own name names (the tab-capsule identity law), the views its `ui/`
  ships under another id (`MODULE_PANE_ALIASES`: `git` is the files module's,
  `sidebar` and `insights` are the store's), and the views the shell mounts
  itself (`SHELL_MOUNTED_VIEWS`: `agents`). When `GET /modules` reports an
  owner module disabled, the tab leaves the strip, the palette inventory and
  the mobile drawer in the same tick the settings row flips
  (`pruneGatedTabs`). The close is a plain close: no seat is remembered, so a
  module that comes back makes its tab AVAILABLE again and never reopens it by
  itself. A pruned pane that comes back out of a closed strip's stow is pruned
  again at the reveal, so a hidden strip cannot restore an off chip. One
  module-state store (`composables/moduleState.ts`) serves both the settings
  MODULES section and the gate, so the two can never disagree: one boot read
  plus the toggle responses, no polling timer. The `off` set is cached
  (`omega.modules-off`) and hydrated synchronously before the first render, so
  a reload with a module disabled never paints its chip. Panes no capsule
  ships (chat, viewer, settings) have no owner and are never gated; the
  always-on tier keeps its chip because it can never be off (Logs, and
  Inbox, which is not switchable). A terminal pane closed this way
  takes no live command with it as a pane bug: the module's own stop kills
  every shell (`Store.Stop` -> `Session.remove`), and the pane unmounts in the
  same tick.
- **Closing an edge pane HIDES state, never deletes it**:
  a sidebar/bottom pane's collapse removes the host from the tree but
  keeps the domain's state (search text, selected tab, scroll) so the
  reveal puts it back exactly as it was.
- **The give-away law**: pure window-narrow arithmetic -
  when the window cannot seat every fixed edge pane at its floor, the
  give-away squeezes the other edge roots to make room, but the
  component the user JUST revealed (the last request) is exempt: it
  survives, the other edge gives way. Reveal and resize read the same
  formula, so "no room" never fires while a give-away could seat the
  pane.
- **Chats panel order**:
  the head row IS the universal band - tab title left (`Chats`), the search
  seats IN the band top right (band-tool slot, on the band's own 22px row;
  the separate search row below the band is dead), and the New button with
  its list of agents keeps its own full-width row under the band.
- **Tab drag-and-drop** moves tabs between panes (edge zones split,
  see the geometry section); sessions stay in the sidebar. The desktop
  window runs the same gesture: its WebView2 is windowed-hosted, so the
  page's own drag session owns the OS drag source (a composition-hosted
  controller starts the drag and cancels it at once - no ghost, no caret,
  no drop). The header keeps the window chrome through
  `-webkit-app-region` (WebView2 non-client region support: caption drag
  and double-click maximise), and a no-drag 6px band along all four
  edges names the border a press grabs (`wails:resize:<edge>`) - the
  top edge included, since the band opts out of the header's drag rule -
  so the frameless window resizes from every edge while the header's
  controls keep their own clicks.
- **Boot repair**: a persisted dock shell from before a
  built host's bottom-home addition is repaired at boot - new
  bottom-home registry members are injected into the persisted bottom
  shell with the persisted layout untouched (the repair count is
  logged), so a fresh tab host survives old shells.
- **Module-owned UI (build-time composition)**: modules ship UI in
  `harness/<name>/ui/`; `nuxt.config.ts` composes them by array -
  `app/composables/module-panels.generated.ts` is generated at build
  time and there is NO runtime registry. `harness/tools/ui/ToolsList.vue`
  is the canary.
- **Mobile drawers resolve views, not panels**: below the 768px breakpoint
  every edge shell becomes an
  overlay drawer, and each drawer's tab chain ends in the generic
  `InspectorPanel` catch-all - which reads the PANEL manifest. A TAB
  capsule (terminal, notifications, observability) and a shell-owned view
  (files, settings, extensions, insights, agents) therefore each need
  their own branch AHEAD of that catch-all, or a loaded tab renders
  "module not loaded". The bug is a width breakpoint, not a device: a
  desktop window resized under 768px shows it.
- **The drawer CLAMPS its tab set**: a tab is free content in
  the dock, so any unlocked tab can be dragged into any pane - which put a
  tab the drawer had no branch for into the live edge pane (agents in the
  bottom pane, terminal in the right one) and rendered "module not loaded"
  through the catch-all. Branching every permutation is not available
  (chat and the viewer render from the tab payload a drawer chain does not
  carry), so the derivation keeps only the ids the drawer actually
  resolves: `DRAWER_RENDERABLE` in `composables/mobileDrawer.ts`, plus the
  module panels the catch-all honestly resolves. A tab dragged into a
  non-default host therefore stops at the drawer; the tab stays reachable
  because each drawer's list is the live pane UNION its registry floor
  (the home strip), clamped the same way - so a drifted or emptied pane
  never strands a home tab on mobile. `DRAWER_UNBRANCHED` names the ids no
  drawer seats (chat, viewer, browser). The desktop tree is untouched:
  above the breakpoint the `#pane-<id>` outlets render any tab in any pane.
  `webui/test/drawerresolves.test.ts` derives the drawer-reachable ids from
  the registry (`hostsOf` / `defaultHome` / `defaultHostTabs`), pins each
  drawer's branches against `DRAWER_RENDERABLE` in both directions, and
  fails the next dockable that is neither drawer-rendered, panel-resolved
  nor declared unbranched.

## Streaming + rendering rules

- Streaming renders **chronologically**. A tool phase ends the current
  response segment; text after tools is a fresh bubble (mirrors
  `accumulateAssistant` in the backend - same boundary, both sides).
  Thinking blocks accumulate per reasoning run; tool results attach to
  their calls by `tool_call_id`, not position.
- Stack mode: every block renders full width on the background. The
  assistant answer keeps the full column width but insets its text 8px
  from the turn's left edge, and the branch-anchor chips sit at left 4px
  / right 8px (the tuned numbers out of the chat-spacing tuner,
  2026-11-15, round 2 - the numbers are law). Within a turn the strips
  sit flush on a 0px gap in 24px rows (the panels that reuse those rows
  keep their 44px click floor); the 32px turn boundary is the dominant
  gap. Thinking strips de-card on dark, and while reasoning STREAMS the
  row is activity - no border, no raised fill, just the glyph, label and
  ticking elapsed; the card face (border + raised background) belongs to
  the collapsed artifact the phase leaves behind. Order never changes -
  live-pin is scroll + sticky layout, not render order, and its
  full-bleed inset IS the transcript's own side padding, per breakpoint
  (12px, 8px under the mobile inset - a hardcoded column number turns the
  scrollport horizontal mid-stream).
- Statusbar telemetry is honest: the token counter ticks per chunk
  (chars/4 estimate, corrected by real usage at stream end); live
  chunks/s comes from real arrival times.
- Scroll pinning follows only the stream whose session is being
  viewed; the `pinned` flag changes only on real scroll events - never
  re-measure after appending.
- Retry is regenerate-in-place via the server: the action row's retry
  chip (composer face retired) dispatches the chat panel's
  retry action through the pipe - it re-runs the session's LAST user
  message as a sibling variant without persisting a duplicate user
  bubble; a cancelled/partial response stays visible and the new
  response appends below. The chip renders only on the NEWEST assistant
  response while the run is idle. Client-side `dropLastExchange`
  transcript surgery is RETIRED - never reintroduce it.
- Transcript rows are ADDRESSED, never positioned: one rule
  (`transcriptAddress` in `composables/omega.ts`)
  names a row by its store row id plus its rendered shape, or by an
  explicit slot while the store has not named it yet. Both render paths
  resolve it - the live canvas paint and the REST restore - so a refetch
  (a remount, a variant select, the socket's catch-up) reuses the object
  of every row it already rendered and patches it in place. Keying a row
  by its payload index was the whole remount defect family: the chat
  panel is a sliding window, so one append moved every surviving index.
  Pinned by `webui/test/identity.test.ts` (canvas) and
  `webui/test/transcript.test.ts` (restore).
- The answer row's elapsed badge is the TURN TOTAL:
  prompt arrival to answer completion, subtracted from the two row
  timestamps the transcript already carries (`time` on the user row and
  on the answer row), so thinking, tool runs, smart-gate waits and the
  user's own answer latency all bill into it. Thinking blocks and tool
  rows keep their own segment spans - the per-phase anatomy is unchanged
  and the last badge is the bottom line. Computed on every paint, never
  tracked: the live canvas and a restored transcript render the same
  number. `webui/test/turntotal.test.ts` pins the law.
- A finished round with two or more steps folds its steps into ONE grey line
  above the answer: "Worked for <time>, N steps" - the time is the answer's
  turn total, the count every thinking block, tool call and mid-turn prose
  segment of the turn (the same boundary: a round opens at each user row and
  ends at the answer that carries its total). The line stands where the first
  step stood; a click opens the steps, one line each, in the order they ran: a
  thought reads "Thought for <time>" and its first sentence (a click shows the
  whole thought), a file its name plus the write's line delta, a command the
  agent's intent line (fallback: the tool name and its first argument), and a
  run of consecutive tool calls one line with the count of the others (a click
  shows each). A failed step says so in its line with the reason on a click.
  A round with exactly one step is not folded: no grey line stands above it
  and the step stands there as its own line in the same look; a round with no
  step shows nothing between the message and the answer. A round with a
  question waiting for the operator (a bound approval card or a pending
  verdict), a live step, or a branch anchor on a step never folds, and the live
  round renders as it always did. The fold pin is remembered per chat in
  localStorage (`omega.round-fold.<session>`) so opened rounds stay opened and
  closed ones stay closed across a reload and a server restart. A round whose
  step count changes shows the state its count now fits and keeps its pin for
  the fold it becomes again.
  `webui/test/roundfold.test.ts` pins the law.
- Vue reactivity trap (bit once, live-proven): after pushing an item
  into the reactive transcript, re-capture the reactive proxy
  (`st.transcript[len-1]`) before mutating it - raw-ref mutations
  bypass the proxy and never re-render. This is the stuck-cursor /
  ticking-timer bug class.
- Error payloads in the SSE driver THROW (`composables/omega.ts`) - a
  swallowed stream error is an invisible dead stream.

The per-surface reference - chat, composer, tabs, kanban, Settings, panes - moved to [webui-tabs.md](webui-tabs.md).

## Component map

### The kit (the shell-foundation home)

`webui/app/components/ui/` is the shared-component home: capsules consume
its instances and may never import another capsule's UI (the promotion
path is MOVE + IMPORT BACK). The foundation is vercel-labs/ui's behavior
library, added as the exact-pinned beta dependencies `@ui-sdk/core` and
`@ui-sdk/vue` (Apache-2.0, Vercel Labs): a behavior package, not a
component home - the look, the tokens and the public props stay omega's.
It is a dependency rather than a vendored fork because the tree already
builds from the npm lock and an exact pin keeps a beta from floating; it
is imported per entry (no Nuxt module, no auto-import globals), so the
SPA bundles only the parts the kit uses.

- `BandButton.vue` - the action seat's native button, built on the
  foundation's `Button`. Public props: `label` (required accessible name;
  `title` defaults to it), `title`, `icon` (Icon vocabulary name),
  `iconSize` (13 by default, the band/row-action size), `text` (visible
  text when no default slot), `pressed` (renders `aria-pressed`),
  `disabled`, `tone: "plain" | "danger"` (danger rides `--err` through
  the bridge), `type: "button" | "submit" | "reset"` (a form's submit
  seat passes `submit`). A disabled button reports `aria-disabled` and
  keeps focus (DESIGN.md's a11y law). Enter/Space are the native click;
  no key handler exists. It emits one `click` and exposes `focus()`, so
  a surface that held a ref on the native button keeps its focus return.
- `KitFold.vue` - the fold, built on the foundation's `Collapsible`
  (`Collapsible`, `CollapsibleTrigger`, `CollapsiblePanel`). Public
  props: `summary` (the trigger text), `summaryClass`, `open` (the
  starting and controlled state), `disabled`; the default slot is the
  panel content. The trigger is the kit's native button (aria-expanded
  and aria-controls come from the kit) and the panel leaves the page
  while closed.
- `TabBand.vue` - the universal panel top bar (title left, actions
  right, outside every scrollport). Its `strip` variant is the PANE TAB
  STRIP's row: it renders its default slot raw (the host's tablist and
  controls stay direct children of the header) and declares none of the
  panel numbers, so the dock sheet's `.dock-tabbar` geometry (35px, 2px
  gap, 4px right inset) is the only source. `TabStrip.vue` - the pane
  strip's tablist: chips are data (`TabStripEntry` in `ui/tabStrip.ts`),
  the kit renders `role="tab"`, the selected state, the glyph/badge/label,
  the close affordance and the drag hooks, and emits the host's dock
  semantics (select, tabmenu, close, dragstart, dragover, drop).
  `ContextMenu.vue` - the one menu surface (store-fed, injected by
  `CONTEXT_MENU_KEY`), built on the foundation's `Menu`: the kit owns the
  role, the items and the dismissal, the store keeps the click point and the
  keyboard grammar so a focused terminal cannot swallow Escape. The same
  surface serves anchored menus through `openContextMenu(x, y, rows, { caption })`
  (the pane actions and the settings config menu name their target in the
  caption line). `KitAlertDialog.vue` - the window that asks, built on the
  foundation's `AlertDialog` (modal role, focus trap, Escape answers
  cancel). The box sizes to its content (`width`/`height: fit-content`,
  centred by `inset: 0; margin: auto`) with the `--scrim` veil; focus starts
  inside and returns on the kit's `open-change-complete` seam, to the
  element that had focus when the window opened or to the `returnFocus`
  target (selector, element or function) when the surface replaced that
  element while the window was up; public props: `open`, `title`,
  `ariaLabel`, `description`, `contentClass`, `titleClass`, `actionsClass`,
  `maxWidth`, `initialFocus`, `dismissible`, `returnFocus`; slots:
  `description`, `body`, `actions`.
  `KitDialog.vue` - the dialog window, built on the foundation's `Dialog`
  with the same focus return and an `inline` mode for drawers seated in the
  page's own layout (the mobile drawer and the board detail drawer). A
  surface places itself (the command palette keeps its 420px under the top
  bar); `centered` opts into a viewport-centred box that fits its content.
  Public props: `open`, `modal`, `closeOnOutsidePress`, `dismissible`,
  `inline`, `keepMounted`, `backdrop`, `centered`, `title`, `contentClass`,
  `ariaLabel`, `initialFocus`, `finalFocus`, `persistentElements`,
  `returnFocus`; a `surface` slot lets a styled surface render its own root
  with the kit's props.
  `KitPopover.vue` - the small window beside a mark, built on the
  foundation's `Popover` (anchored by selector, point or element; the health
  segments' connection/health panel is the first surface). When the mark is
  inside the wrapper, a `#trigger` slot renders it with the kit's
  `PopoverTrigger` props (`v-bind="tp.props"`), so a press on the mark
  toggles the panel instead of reading as an outside press and the kit owns
  `aria-haspopup`/`aria-expanded`; public props: `open`, `anchor`, `side`,
  `align`, `sideOffset`, `collisionPadding`, `modal`, `dismissible`,
  `contentClass`, `ariaLabel`; slot: `trigger`.
  `KitToast.vue` - the messages that fade out, built on the foundation's
  `Toast` region, toast and close parts; the store keeps the dwell and the
  durable notifications row. `Icon.vue` - the icon wrapper (lucide by name,
  unknown name throws). `TogglePill.vue` - the one switch: the
  foundation's `Switch` through `SwitchControl`, with the pill's props
  (`state`, `label`, `hint`, `disabled`) and its one `click` intent.
  `SwitchControl.vue` - the switch face, built on the foundation's
  `Switch` with the omega look. `SegmentedControl.vue` - the choice
  between two or three options, built on the foundation's
  `SegmentedControl` (its indicator, its item, the radiogroup roles and
  the roving keyboard); public props: `label` (the group's accessible
  name), `options` (`{value, label, disabled?}`), `modelValue`,
  `disabled`, `orientation`; it emits `update:modelValue`.
  `KitSelect.vue` - the themed select (chip + listbox),
  built on the foundation's `Select` with omega's chip and row hooks.
  The field wrappers, each built on one foundation part and used by every
  surface (never the kit directly): `KitInput.vue` (`input`), `KitNumber.vue`
  (`number-input`, a string draft mapped to the number), `KitTextarea.vue`
  (`textarea`), `KitCheckbox.vue` (`checkbox`, a boolean or an array v-model
  with `value`), `KitSelect.vue` (`select`), `KitAutocomplete.vue`
  (`autocomplete`, the suggestions field: options while typing, or a plain
  text field when the host filters its own list; the kit filters `label` and
  `keywords` only, so the wrapper maps each option's `value` and `hint` into
  its keywords - typing a word of the hint or the value still matches).
  `SplitButton.vue` - one pressable control with two parts and a thin divider
  inside, both parts the foundation's `Button` (the New button: left starts a
  chat, right opens the list; both stay in the Tab order and press on their
  own). `Tooltip.vue` - the short description bubble, built on the
  foundation's `Tooltip` with a contents-only trigger span (hover/focus open,
  text empty never opens; used over a chat row and under a chat tab's name).
  The trigger hands its own default slot (the content a surface puts inside the
  tooltip) to the foundation's render slot, so the row or the tab name shows in
  place and is the hover surface.
  These keep their current behavior and public props until their
  adopt-on-touch rewrite; the foundation button is built on it now.

The band seat's paint is the `.kit-tool` class in `main.css`, carried only
by the kit's primitives, so pre-kit capsule markup keeps its current look
(a bare `.band-tool` element outside a `TabBand` still paints nothing).
`TabBand`'s scoped `.band-tool` copy stays until the last plain-button
consumer migrates, and the token test pins the two copies equal so the
look cannot drift - and pins that no global `.band-tool` rule exists.
The files band is the first consumer: its four action seats
(`harness/files/ui/FilesTab.vue`) ride `BandButton`, so they paint
`band-tool kit-tool` with the same labels, titles and 20px row as before.
The token bridge binds every primitive to the one token set (see Design
tokens).

Kit checklist: a text-only button on the kit must set
`justify-content: flex-start` - the kit button centers its content by
default, so a title inside it drifts to the middle.

A plain `<button>` is the kit's button through `BandButton` unless it is
a whole-row control of a list or menu (a changed-path row, the viewer's
directory row, a run record, a context menu item): those keep their own
markup because the kit has no part for a list row.

- `app.vue` - orchestrator: open/create routing (open in the main pane,
  focus-existing), URL sync (`/chat/<id>` vs `/`, plus the settings claim
  `/settings/` - written on every open/focus of that tab and handed back on
  a chat focus - and the READ-ONLY `/board` landing: the app never writes
  that one), scroll pinning, stacked-mode layout, live telemetry, tab-title
  spinner.
- `composables/chat.ts` - the stream driver (per-tab state incl. image
  and file attachments: `attachments` = the base64 image lane,
  `files` = the /attach-file reference records).
  `composables/omega.ts` - typed API client: SSE
  `parseFrame`/`handlePayload`, `streamChat` (throws
  `StreamInterruptedError` when the reader errors or ends without
  `agent_end`), sessions CRUD + pinned/read PATCH + archive/unarchive,
  search, transcript fetch, files browse/read, image attach
  (`attachImageUrl`), non-image attach (`uploadAttachment` - the
  multipart POST /attach-file, part order `session_id` then `file`),
  `renderMarkdown` (markdown-it, `html: false` - the lib's default
  escaping is the sanitizer), `createRenderScheduler`.
  `composables/mdtableresize.ts` - the markdown tables of the chat and the
  viewer: a border sits between two columns, and a drag (or Tab to a
  handle and Left/Right, Shift for the large step) moves width from one to
  the other, so the table keeps the width it had before the drag and the
  pair's sum stays constant; each side stops at its longest word (never
  below `MD_COL_MIN_PX`). The table's right border carries no handle. The
  chat lays a first share (each column at least its longest word in the
  font it renders in, the spare width to the column with the most text, a
  one-column table taking the full width) and remembers the dragged
  columns as their share of the table per table fingerprint in
  localStorage `omega.chat-table-widths` (`composables/tableWidths.ts`).
  When the pane changes width the table follows its wrapper and every column
  keeps its share, floored at its longest word, and a table whose floors
  exceed the box scrolls inside its own wrapper; an old pixel-width record
  does not sum to a share and falls back to the first share. The viewer
  keeps the stylesheet's first share and its drag stays inline for the
  render, with the same drag rule and the same pane-width behaviour. The
  width a table may take is read from the table's own `.md-table-scroll`
  wrapper, and the column sum leaves `MD_TABLE_EDGE_PX` (1px) spare for the
  collapsed outer border, so a table whose words fit ends flush with the
  wrapper and shows no scroll bar.
  `composables/moduleState.ts` - the one live module-state store: the
  settings MODULES rows and the dock's runtime gate read
  the same payload, one boot read plus the toggle responses, the disabled
  set cached for the synchronous boot hydrate.
- Shell: `MenuBar` (the three seats, see the top-bar paragraph),
  `NavCluster` (back / forward / the palette seat - clock closed, the
  palette's own field open, in place - / the Ctrl+K trigger, dead
  center), `StatusBar` (the connection control - the health dot and the
  connected instance's name - whose one panel leads with the home row and
  the saved-instance list, and keeps the health facts below it;
  token/ctx/rate telemetry, build
  version + the bundle's own build stamp - `/health` speaks for the
  server, never for a cached page, so the page's stamp sits beside it
  and a disagreement reads `stale <sha>`), `SearchInput`,
  `PaneDivider`, `TabBand` (the universal panel top bar: title left,
  actions right, outside every scrollport), `TogglePill` (the one
  switch, the foundation's `Switch` through `SwitchControl`, see above),
  `SegmentedControl` (the choice between two or three options on the
  foundation's segmented control: the cron form's kind and deliver and
  the board and logs band scopes), `KitSelect` (the themed select - chip button +
  role="listbox" pop, generalized over short option ladders: band
  toggles, the board switcher, the drawer status, settings knobs, the
  composer's reasoning-effort chip).
- Chat: `AppComposer` (auto-grow editable editor - `contenteditable`
  `.composer-input`, the chip law: a reference chip
  REPLACES the token span it represents, inline in the flow, and
  Backspace behind a chip dissolves it back to the raw token text while
  the chip's x removes outright; `/skill` tokens chip
  on the SAME machinery as `@file` ones - the composer scans with
  `ScanOpts.inlineSkills` (a skill token at ANY word boundary, the shape
  its caret-based slash palette accepts) and the chip is the one
  `ReferencePill` renderer, so a skill wears the zap + `/name` and a file
  the document glyph + basename. The transcript keeps the
  leading-invocation scan, where arbitrary prose "/" stays text. The
  `@` palette's two PREFIX rows insert the server's own injections
  (`@skill:<name>`, `@session:<id>`, core/atmention.go), and the scan
  classifies them by that prefix rather than as paths: an
  `@skill:<name>` token wears the SAME skill pill whichever door
  injected it (its click opens SKILL.md), while an opaque
  `@session:<id>` stays literal text - neither is a file reference.
  A URL is a third chip kind (`ScanOpts.urls`, on the composer surface
  alone): an `http(s)` address pasted or typed stands in the draft as
  text, wears the link glyph, and its row menu - the injected
  context-menu key - carries attach as image + remove, so a paste never
  decides the address was an attachment; the send carries every byte
  the draft held, which is what typing the URL produced - pinned by
  `webui/test/composerurl.test.ts`.
  Shift+Enter writes the newline as a
  text node (the editor claims every Enter - plain sends), and Chromium
  hangs a block-final newline in pre-wrap, so every write settles one
  draft-invisible sentinel `<br>` after it (AppComposer's capTail)
  that turns the break into a real line box and seats the
  caret on the new line - pinned by the 102-composer-shift-enter
  journey and `webui/test/composershiftnl.test.ts`. With an empty
  draft (or the caret at its head) Up walks back through this
  chat's own sent messages and Down walks forward, restoring the
  interrupted draft past the newest; a recalled message is a normal
  draft, and a multi-line draft at a non-zero caret keeps its own
  arrow movement - pinned by `webui/test/composerrecall.test.ts`.
  The slash palette owns Enter only when it HAS a row: a palette with no
  match (the registry still loading, or the name unregistered) hands the
  key back to the send, so a typed `/compact` can never be swallowed -
  pinned by `webui/test/composer.test.ts`.
  The compact shows as ONE block in the transcript, named compress, from
  start to finish - like a tool call: `Compacting...` and a live meter at
  the far right while it runs, the server's result line and the total time
  when it lands, the summary it wrote (and the folded file when one exists)
  when it is opened, and the skip or failure text tinted as a tool error.
  The wording is the server's (`agent.CompactSay`); the live block and the
  durable compress step the store holds render through ONE component
  (`webui/app/components/chat/CompactBlock.vue`), and only one of them is
  drawn at a time - pinned by `webui/test/compactnotice.test.ts`, the
  125-compact-block journey and `webui/test/commanddispatch.test.ts`. A
  send waiting behind a compact keeps its own plain `.compact-waiting` line.
  ONE morphing action button -
  send/stop, dimmed at idle with no draft, `+` opens the file picker,
  attach-strip (image thumbnails + non-image reference chips: type
  glyph + name + size, never thumbnailed - the reference lane,
  composables/attachments.ts owns the glyph/size helpers), paste +
  paperclip attach; the
  retry face is retired - the newest response's action row carries the
  msg-retry chip; `/` command palette + `@` mention
  picker, see [webui-tabs.md](webui-tabs.md); the composer shape law lives in
  [`.agents/DESIGN.md`](../.agents/DESIGN.md),
  pinned by the 22-composer journey and
  `webui/test/composershape.test.ts`; `ModelSelect` + the shared `KitSelect` effort chip (the dedicated
  ThinkingSelect retired - the KitSelect owns the select grammar; the
  model+effort pair is one nowrap wrap unit), `ChatMessage`,
  `ThinkingBlock`, `ToolCallLine` (running/done/error, expandable
  result), `ToolGroup` (the tool-group RENDERING law:
  a run's CONSECUTIVE tool rows collapse into ONE collapsible group -
  `composables/toolGroup.ts` folds each render list strictly, a
  variant-anchored row never gets swallowed, the group rides the shared
  `chat.tool_display` knob with auto open-while-live and a session-scoped
  pin; pinned by the 23-tool-group journey and `webui/test/toolgroup.test.ts`),
  `ChatTab` (transcript + composer, live-pin layout),
  `ChatItem`.
- **The live tool-status set has ONE owner**
  (`webui/app/composables/toolStatus.ts`): `isLive` is the call still in
  flight, `running` or `pending`, with its two named halves
  `isStreaming` (`running` only - the bytes are arriving in this
  process) and `isYielded` (`pending` only - the result re-enters as a
  later wake turn). A new status (waiting, queued) lands in
  `toolStatus.ts` and every consumer inherits the answer; no surface
  spells the set inline, and a caller that needs a narrower half names
  the predicate and says why at the call site.
- Chats: `AppSidebar` + `AgentChatList` (band head with the in-band search,
  the New split button and its kit menu of agents, the Pinned group with its
  chevron, the agent rows with their hover-revealed plus, the `Show archived
  chats (N)` line and the Archived group, the row menus for
  branch/rename/export/archive, order law above). Each chat row carries ONE
  status mark at its left - a dot at rest, the pin star on hover/focus and
  always for a pinned chat, colored by `sessionRowStatus` (idle grey,
  streaming orange, unread blue; the open chat never reads unread). The
  archive icon shows on row hover/focus, and a device with no hover shows the
  star and archive always. Chats a cron job made (label prefix `cron:`) never
  stand in this list, in search, or in the agent row's chat count; the chat's
  short description rides the kit tooltip over the row. A changed list surface
  moves to the kit: `SplitButton.vue` is the two-part button (foundation
  `Button`) and `Tooltip.vue` is the description bubble (foundation
  `Tooltip`).
- Files: `FileTree` + `FilesTab` + `InspectorPanel` (module panels slot
  in). The band's four action seats ride the kit's `BandButton`, the
  tree declares its row verbs through the injected `CONTEXT_MENU_KEY`
  (never the shell's opener), and the rows keep their 24px density law.
  See the Files tab section below. Agents form:
  `harness/agents/ui/AgentsPanel` (the create form and the edit form of
  one agent, in the group `Settings of this agent` - description, system
  prompt, provider instance, model and maximum turns; the create form
  starts every setting on inherit with main's value beside it; the
  default agent opens the same edit form - no inherit rows, no copy
  block, no delete: its values are the home config, read
  from `GET /settings?default=1` and saved through `PUT /agents/default`
  on the settings path, with a one-line note naming the home config
  path). Settings: `SettingsTab` (the left column -
  search, the four omega groups, every module with its switch - and the picked
  group, module or page on the right; the page shows only omega-wide values: the
  scope tabs and the agent's own knobs are gone; a dock-tab singleton; the theme
  picker is
  TWO knobs - color mode and the custom theme; model slots ride `ModelField`,
  the KitSelect listbox with capability filters; `docs/webui-tabs.md` is the
  pane reference).
  Terminal view: `harness/terminal/ui/TerminalTab` (the bottom-host PTY
  over the terminal module's routes; a fresh spawn lands in the
  resolved workspace - the focused chat session's pinned root rides
  the claim as `?session=<id>`, the server resolves it against the
  `server.default_workspace` knob and the process cwd). Browser view:
  `harness/browser/ui/BrowserTab` (URL bar + iframe over
  GET/PUT /browser/last; X-Frame-Options refusals render the fallback
  panel, never a silent blank frame). Both are tab capsules - their
  views live in the capsule, the shell's outlets bind them through
  `module-tabs.generated.ts`.
  Observability view: `harness/observability/ui/ObservabilityTab` (the
  event stream + the tail toggle over the observability capsule's two
  reads; the pure filter/format half is `ui/rows.ts`) - the tab the dock
  names "Logs".
- Canvas (arc 3c): `composables/canvas.ts` is the store -
  snapshot load (GET /ui/canvas) + view_model_delta merge (forwarded
  by the chat host's `canvasDelta` dep) + the action pipe POST
  (optimistic pending, error state on 4xx/5xx); the standalone
  generic host tab (`components/canvas/CanvasPanel.vue`) is gone -
  folded into the settings MODULES section with the rest of the module
  surface, the chat transcript renders FROM the
  canvas view-model.

## Testing

```bash
node --test "test/*.test.ts"        # from webui - node's built-in runner
npm run knip                        # from webui - dead exports/files/types/duplicates
bash scripts/build.sh               # SPA generate + sync to api/static
python3 scripts/stream_check.py http://127.0.0.1:8098   # transport probe (dev omega must run)
```

`knip.json` roots the analyzer at `webui/`, so a shell export whose only
consumers are capsule UIs (`harness/<name>/ui`) reads as dead there; the
census in `test/capsulecensus.test.ts` names those imports in-workspace and
asserts every capsule-imported shell name is still exported. The shell
components Nuxt auto-imports (a template tag, never an import statement)
are the other blind spot: each is a knip entry by name, the list explicit
per file, so a component the framework renders is analyzable while one
nothing renders still reads as an unused file. The kit carries no entry -
it is imported per entry (no auto-import globals), so an unmounted kit
component is caught on the next run.

`stream_check.py` exit codes: 0 healthy (incremental chunks), 1 buffered
(no incremental arrival), 2 no stream at all.

**The test law: tests receive the signal shape production sends.** A
unit test that unwraps a ref itself proves nothing - the auto-focus
lesson (2026-10-20): shipped 100% dead with every gate green, because
the test compared a `Ref` against its `.value` string, a signal-shape
mismatch that passes every gate including the health check. Same
family: a ReferenceError in a setup script passes every gate and only a
render catches it (the NUXT_E1005 lesson: `go test` and `node --test`
never see it, vue strips types, and no template check runs). Tests bind
at the production boundary or they do not exist.

Notable suites: `interrupted.test.ts` (transport-death detection + transcript
transitions), `identity.test.ts` (the chat transcript's row identity law - a
41-row window, the head leaving, every survivor keeping its object, and the
reactive-proxy binding an in-place id/content write must invalidate),
`composer-retry.test.ts` (the morphing button), `panemodel.test.ts`
(the pane invariants), `dock.test.ts`/`dockables.test.ts`/`panes.test.ts`
(tree model), `canvas.test.ts` (the canvas snapshot/delta/action flow),
`composition.test.ts` (module UI composition),
`themes.test.ts`, `images.test.ts`, `stacked.test.ts`,
`dockstackhead.test.ts` (one header row per stacked member + the row's
teleported seats), `dockstacksash.test.ts` (the member sash: adjacent-only,
collapsed = floor, weights on the record), `dockstackdrag.test.ts` (the header
as the drag handle: reorder inside, unstack out of bounds),
`reattach.test.ts` (stream reattach via runHub events).

## The embed lane

- The built SPA is COMMITTED: `api/static/` is
  tracked, so `go install` and plain `go build` always produce the
  complete product. Webui cards commit **SOURCE ONLY**; the merge pass
  runs `scripts/embed-lane.sh`, which owns every `static/` commit.
- `scripts/build.sh` runs `nuxt generate` (NOT `nuxt build` - an
  ssr:false `nuxt build` emits a nitro server; generate emits the
  static SPA) and syncs to `../api/static/`. Run it before
  `go build`.
- Never hand-resolve `static/` conflicts - regenerate.
- **The bundle names its own build.** `nuxt.config.ts` stamps it at
  config-eval time with the commit it builds from (`git rev-parse
--short=8 HEAD`; `OMEGA_BUILD_STAMP` pins it, a dev server stamps
  `dev`, a tree with no git stamps `unknown`) and writes that one value
  twice: `app/composables/buildstamp.generated.ts` (compiled into the
  JS, so a loaded page knows which bundle it RUNS) and
  `public/build.json` (rides into `dist/`, so the shell reads it from
  its embedded copy and serves it as `bundle` on `/health`). Both files
  are generated and gitignored. The statusbar renders that stamp beside
  the server's version; when the page's stamp and the served one
  disagree the segment reads `stale <sha>` - `/health`'s version can
  never speak for a cached page, because it describes the SERVER. A dev
  page and a bundle with no stamp never claim staleness (no claim beats
  a false alarm). Pinned by `webui/test/buildstamp.test.ts` (the
  compare rules, the config's stamp writer, the bar's pair) and
  `api/health_bundle_test.go` (the reader).

### Poisoned-bundle diagnosis

Conflict markers appearing in the SERVED UI = the SPA was built from
conflicted/stash-poisoned source (the build gate refuses to ship that,
but a manual build can slip one through). Diagnosis: grep the SERVED
content, never source strings - `grep -r` over the served CSS/module
files (find-based, conflict-marker pattern), then regenerate via
`scripts/build.sh`, re-serve, and verify the regenerated bundle came
out clean. A grep against the `.vue` sources will lie to you.

## Work guidance

- The visual feedback loop is the user's screenshots + the in-app
  comment system (headless-browser checks blocked on missing Chromium
  deps on the Pi; a real browser session works). In-app comment rounds
  keep scope narrow - never split one DOM group across changes.
- Verify SERVED content, never source strings.
- Vite dev-server cache ghosts are real: on mismatch, restart the dev
  server and hard-refresh before debugging.

## Related

- [api.md](api.md) - the HTTP wire the webui rides
- [configuration.md](configuration.md) - the knobs the settings pane renders
- [webui-tabs.md](webui-tabs.md) - the per-surface reference
