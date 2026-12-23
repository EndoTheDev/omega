#!/bin/bash
# 117-right-click-surfaces - the right-click arc's step 2: sidebar rows, the statusbar
# and the sidebar tabs.
#
# The shared menu (composable contextMenu.ts + the one ui/ContextMenu.vue surface) already
# had dock tabs as its first surface (recipe 116). This recipe proves the three surfaces
# this step adds, through the REAL input pipeline - a real right-button press, the real
# rows, and a real verb fired from each:
#
#   rows      a session row menus Rename / Branch / Export / Copy id / Archive / Delete
#             (Stop only on a running row), an agent row menus Edit agent (+ Sleep while
#             it is awake, Delete only off the locked default), a cron row menus Run
#             now-or-Stop run / Edit-scheduled job / Edit-as-yaml (the crons.yaml tab) /
#             Pause-or-Resume / Delete - and Edit, Branch, Pause, Delete and New agent
#             each DO their thing.
#   empty     a right-click on the empty space of the chats list menus New agent,
#             New session, then New ephemeral chat; New agent opens the agent create
#             form, New session opens a new chat, and New ephemeral chat opens an
#             ephemeral chat tab (the chip reads not saved).
#   statusbar every stat is a checked row, then the Reset row; a click hides one, a reload
#             keeps it hidden, and the menu that stays on the bar shows it again.
#   tabs      a secondary-sidebar chip hides (the strip keeps the rest), the hide
#             survives a reload, and the strip's own right-click lists it for restore;
#             a module panel's chip menu leads with Settings, which opens the settings
#             page on that module's page.
#
# The pure laws (item lists, check states, the hidden-set record) are pinned in
# webui/test/rowmenus.test.ts, statusstats.test.ts and hiddentabs.test.ts. This recipe is
# the browser half.
#
# Residue: one jrn- session (the suite's own reaper owns it), one jrn- cron job (deleted
# BY THE RECIPE through the row menu - the delete row is part of the proof), no agent home.
. "${JROOT:?run must export JROOT}/lib.sh"
# --- the pin: no line here may pipe a writer into an early-exit grep --------
# `printf '%s' "$OUT" | grep -q` under pipefail hands back the WRITER's
# SIGPIPE when grep leaves at the first match, so a needle that IS present
# reads as missing - and the negated form reads it as absent, which is a false
# green that hides a defect. A herestring has no writer, so grep's early exit
# costs nothing. This file scans its own live lines; comments may name the
# shape, so they are skipped.
_PIN_SHAPE='\|[[:space:]]*grep[[:space:]]+-[a-zA-Z]*q'
_PIN_SELF="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/$(basename "${BASH_SOURCE[0]}")"
_pin_hits="$(grep -vE '^[[:space:]]*#' "$_PIN_SELF" | grep -nE "$_PIN_SHAPE" || true)"
[ -z "$_pin_hits" ] \
	|| { printf '%s: pipes a writer into grep -q (SIGPIPE under pipefail): %s\n' "${_PIN_SELF##*/}" "$_pin_hits" >&2; exit 1; }


JOB="jrn-rc$(date +%d%b%H%M%S | tr 'A-Z' 'a-z')"
LABEL="jrn-rightclick-$(date +%d%b%H%M%S)"

# a red must never leave a job firing on the lane. CHAINED to the residue path:
# a bare trap here would replace run.sh's journey_exit_cleanup and the recipe
# would reap neither its session nor its terminal.
cleanup() {
  curl -s -X POST "$JOURNEY_BASE_URL/cron/delete" \
    -H 'Content-Type: application/json' \
    -d "{\"name\": \"$JOB\"}" >/dev/null 2>&1 || true
}
trap 'cleanup; journey_exit_cleanup' EXIT

menu_rows() {
  local r
  r=$(jsq '[...document.querySelectorAll(".context-menu-item .context-menu-label")].map(e=>e.textContent.trim()).join("|")')
  printf '%s' "${r//\"/}"
}

menu_count() { jsq 'document.querySelectorAll(".context-menu-item").length'; }

right_click_at() {
  ab mouse move "$1" "$2" >/dev/null 2>&1
  sleep 0.15   # recipe-lint: allow fixed-sleep - input pacing: the real pointer
               # pipeline coalesces a move and a press that land in one task
  ab mouse down right >/dev/null 2>&1
  ab mouse up right >/dev/null 2>&1
}

# right_click_js <expr returning "x y">
right_click_js() {
  local box
  box=$(jsq "$1")
  box=${box//\"/}
  [ -n "$box" ] || die "the right-click target never rendered: $1"
  right_click_at $box
}

click_row() {
  local label=$1 box
  # the label span, never the row's whole text: a checked row carries its state glyph first
  box=$(jsq "(() => {const b=[...document.querySelectorAll('.context-menu-item')].find(x=>((x.querySelector('.context-menu-label')||{}).textContent||'').trim()==='$label'); if(!b) return ''; const r=b.getBoundingClientRect(); return Math.round(r.x+r.width/2)+' '+Math.round(r.y+r.height/2);})()")
  box=${box//\"/}
  [ -n "$box" ] || die "no menu row named $label"
  ab mouse move $box >/dev/null 2>&1
  sleep 0.15   # recipe-lint: allow fixed-sleep - input pacing: move and press pacing
  ab mouse down >/dev/null 2>&1
  ab mouse up >/dev/null 2>&1
}

# THE TAB NAME: a chip's own word, whatever the strip renders (aria-label on the icon-only
# sidebar chips, the title text on a main-pane tab) - matched case-insensitively.
TAB_NAME_JS="const name=(t)=>((t.getAttribute('aria-label')||t.title||((t.querySelector('.dock-tab-title')||{textContent:''}).textContent)||'')).trim().toLowerCase();"

# chip_box <name>: the chip's centre, empty when the chip is not rendered
chip_box() {
  jsq "(() => {${TAB_NAME_JS} const t=[...document.querySelectorAll('.dock-tab')].find((x)=>name(x)==='$(printf '%s' "$1" | tr 'A-Z' 'a-z')'); if(!t) return ''; const r=t.getBoundingClientRect(); return Math.round(r.x+r.width/2)+' '+Math.round(r.y+r.height/2);})()"
}

chip_click() {
  local clicked
  clicked=$(jsq "(() => {${TAB_NAME_JS} const t=[...document.querySelectorAll('.dock-tab')].find((x)=>name(x)==='$(printf '%s' "$1" | tr 'A-Z' 'a-z')'); if(!t) return 0; t.click(); return 1})()")
  assert_eq "${clicked//\"/}" "1" "the $1 chip is on the strip"
}

open_app
ab set viewport 1440 900 >/dev/null 2>&1
ab wait --load networkidle >/dev/null 2>&1 || true
js 'localStorage.clear()' >/dev/null 2>&1
ab reload >/dev/null 2>&1
wait_booted

# --- seed: one labeled session and one cron job --------------------------
JRN_ID=$(new_journey_session rightclick)
label_journey_session "$JRN_ID" "$LABEL"
saved=$(curl -s -X POST "$JOURNEY_BASE_URL/cron/save" -H 'Content-Type: application/json' \
  -d "{\"name\":\"$JOB\",\"kind\":\"interval\",\"minutes\":600,\"prompt\":\"journey right-click probe - say nothing and finish\",\"deliver\":\"new-session\",\"enabled\":true}")
grep -q "\"name\":\"$JOB\"" <<<"$saved" || die "POST /cron/save did not land $JOB"
ab reload >/dev/null 2>&1
wait_booted
step "seed: session $JRN_ID and cron job $JOB on the lane"

# --- 1. a session row ----------------------------------------------------
expand_default_agent 20
wait_js "(() => [...document.querySelectorAll('.agentchat-chat')].some((r)=>(r.innerText||'').includes('$LABEL')))()" 20
row_js="(() => {const row=[...document.querySelectorAll('.agentchat-chat')].find(r=>(r.innerText||'').includes('$LABEL')); if(!row) return ''; const r=row.getBoundingClientRect(); return Math.round(r.x+r.width/2)+' '+Math.round(r.y+r.height/2);})()"
right_click_js "$row_js"
wait_js '(() => !!document.querySelector(".context-menu.measured"))()' 10
rows=$(menu_rows)
assert_eq "$rows" "Rename|Branch|Export|Copy id|Archive|Delete" "an idle session row menus Rename, Branch, Export, Copy id, Archive, Delete - no New session, no Stop"
step "ok: the session row's right-click opens the shared menu"

ab press Escape >/dev/null 2>&1
if ! wait_js '(() => !document.querySelector(".context-menu"))()' 10; then
  die "Escape did not close the row menu"
fi
step "ok: Escape closes it"

# The chat pane's active tab title: only a NON-pinned pane carries .dock-tab-title
# (sidebar zones render their chips icon-only - TabStrip.vue, tabStrip.ts iconOnlyStrip),
# and on a fresh boot the pinned left edge pane precedes the chat pane in the DOM. The boot
# draft tab is already titled "new chat", so focus the seeded session first: the New session
# row must move the active chat tab from $LABEL to "new chat".
CHAT_TITLE_FN='const chatActiveTitle=()=>{const p=[...document.querySelectorAll(".dock-pane")].find((x)=>!x.classList.contains("pinned")&&x.querySelector(".dock-tab-title")); const t=p?[...p.querySelectorAll(".dock-tab")].find((x)=>x.getAttribute("aria-selected")==="true"):null; return t?((t.querySelector(".dock-tab-title")||{}).textContent||"").trim():"";};'
open_journey_row "$LABEL"
if ! wait_js "(() => {${CHAT_TITLE_FN} return chatActiveTitle() === '$LABEL';})()" 15; then
  die "the seeded session row focused no chat tab"
fi

# the chats list's empty space (the list's own padding, off every row) menus New agent, New session, New ephemeral chat
right_click_js "(() => {const l=document.querySelector('.agentchat-list'); if(!l) return ''; const r=l.getBoundingClientRect(); return Math.round(r.x+3)+' '+Math.round(r.y+r.height/2);})()"
wait_js '(() => !!document.querySelector(".context-menu.measured"))()' 10
assert_eq "$(menu_rows)" "New agent|New session|New ephemeral chat" "the chats list's empty space menus New agent, New session, New ephemeral chat"
click_row "New session"
if ! wait_js "(() => {${CHAT_TITLE_FN} return /new chat/i.test(chatActiveTitle());})()" 10; then
  die "the chats list's New session row opened no new chat"
fi
step "ok: the chats list's empty space opens New session"

# the third row mints an ephemeral chat tab: the chip reads its marker and no store row appears
sessions_before=$(curl -s "$JOURNEY_BASE_URL/sessions")
right_click_js "(() => {const l=document.querySelector('.agentchat-list'); if(!l) return ''; const r=l.getBoundingClientRect(); return Math.round(r.x+3)+' '+Math.round(r.y+r.height/2);})()"
wait_js '(() => !!document.querySelector(".context-menu.measured"))()' 10
click_row "New ephemeral chat"
if ! wait_js "(() => {${CHAT_TITLE_FN} return chatActiveTitle() === 'not saved';})()" 10; then
  die "the chats list's New ephemeral chat row opened no ephemeral chat tab"
fi
sessions_after=$(curl -s "$JOURNEY_BASE_URL/sessions")
assert_eq "$sessions_after" "$sessions_before" "New ephemeral chat wrote no session row"
step "ok: the chats list's empty space opens New ephemeral chat (an ephemeral tab, no store row)"

right_click_js "$row_js"
wait_js '(() => !!document.querySelector(".context-menu.measured"))()' 10
click_row "Branch"
if ! wait_js "(() => {const r=document.querySelector('.agentchat-chat.active'); return !!r && r.getAttribute('data-session') !== '$JRN_ID';})()" 20; then
  die "the Branch row forked no session"
fi
if ! wait_js '(() => !document.querySelector(".context-menu"))()' 10; then
  die "the menu stayed open after its row ran"
fi
step "ok: Branch forked the session (the child chat row opened active)"

# --- 1b. the chats list's New agent door -----------------------------------
# the empty space's other row opens the agent create form in the second pane
right_click_js "(() => {const l=document.querySelector('.agentchat-list'); if(!l) return ''; const r=l.getBoundingClientRect(); return Math.round(r.x+3)+' '+Math.round(r.y+r.height/2);})()"
wait_js '(() => !!document.querySelector(".context-menu.measured"))()' 10
assert_eq "$(menu_rows)" "New agent|New session|New ephemeral chat" "the chats list's empty space menus New agent, New session, New ephemeral chat"
click_row "New agent"
if ! wait_js '(() => !!document.querySelector(".agents-create"))()' 10; then
  die "the chats list's New agent row opened no create form"
fi
clicked=$(jsq '(() => {const b=[...document.querySelectorAll(".agents-create .agents-editor-btn")].find(x=>(x.textContent||"").trim()==="cancel"); if(!b) return 0; b.click(); return 1})()')
assert_eq "${clicked//\"/}" "1" "the agent create form's cancel button clicked from the chats list"
if ! wait_js '(() => !document.querySelector(".agents-create"))()' 10; then
  die "the agent create form's cancel left the create pane open"
fi
step "ok: the chats list's empty space menus New agent, New session, New ephemeral chat, and New agent opens the create form"

# --- 2. the statusbar ----------------------------------------------------
right_click_js "(() => {const b=document.querySelector('.statusbar'); const r=b.getBoundingClientRect(); return Math.round(r.x+r.width/2)+' '+Math.round(r.y+r.height/2);})()"
wait_js '(() => !!document.querySelector(".context-menu.measured"))()' 10
assert_eq "$(menu_count)" "8" "the bar lists its seven stats plus the Reset row"
checks=$(jsq '[...document.querySelectorAll(".context-menu-item .context-menu-check")].map(e=>e.textContent.trim()==="\u2713"?1:0).join("")')
assert_eq "${checks//\"/}" "1111111" "every stat opens checked - none is hidden yet"
step "ok: the statusbar's right-click lists every stat with its check state"

click_row "Message count"
if ! wait_js '(() => !(document.querySelector(".statusbar .zone.right").innerText||"").includes("messages"))()' 10; then
  die "hiding the message count left it on the bar"
fi
step "ok: a click hides the stat it names"

ab reload >/dev/null 2>&1
wait_booted
if ! wait_js '(() => !(document.querySelector(".statusbar .zone.right").innerText||"").includes("messages"))()' 10; then
  die "the hidden stat came back on reload - the set did not persist"
fi
step "ok: the hidden set survives a reload"

right_click_js "(() => {const b=document.querySelector('.statusbar'); const r=b.getBoundingClientRect(); return Math.round(r.x+r.width/2)+' '+Math.round(r.y+r.height/2);})()"
wait_js '(() => !!document.querySelector(".context-menu.measured"))()' 10
uncheck=$(jsq '(() => {const row=[...document.querySelectorAll(".context-menu-item")].find(x=>((x.querySelector(".context-menu-label")||{}).textContent||"").trim()==="Message count"); if(!row) return "missing"; const c=row.querySelector(".context-menu-check"); if(!c) return "nocheck"; const t=(c.textContent||"").trim(); return t===""?"empty":t;})()')
assert_eq "${uncheck//\"/}" "empty" "the hidden stat reads unchecked in the menu that stays"
click_row "Message count"
if ! wait_js '(() => (document.querySelector(".statusbar .zone.right").innerText||"").includes("messages"))()' 10; then
  die "the restore click did not put the stat back"
fi
step "ok: the bar's own menu restores it"

# --- 3. a secondary-sidebar tab hides and comes back ---------------------
chip=$(chip_box "Files")
[ -n "${chip//\"/}" ] || die "the Files chip never rendered"
# The pane class follows its ACTIVE tab, never its identity: hiding Files hands
# the body to the first visible chip. Capture the hosting pane by its stable
# handle so the contract is the pane (never which chip takes the body).
files_pane=$(jsq "(() => {${TAB_NAME_JS} const p=[...document.querySelectorAll('.dock-pane')].find((x)=>[...x.querySelectorAll('.dock-tab')].some((t)=>name(t)==='files')); return p?(p.getAttribute('data-pane-id')||''):'';})()")
files_pane=${files_pane//\"/}
[ -n "$files_pane" ] || die "no pane hosts the Files chip"
right_click_js "$(chip_box "Files")"
wait_js '(() => !!document.querySelector(".context-menu.measured"))()' 10
assert_eq "$(menu_rows)" "Settings|Hide this tab" "a module panel's chip menus Settings then Hide this tab"
click_row "Hide this tab"
if ! wait_js "(() => {${TAB_NAME_JS} return ![...document.querySelectorAll('.dock-tab')].some((x)=>name(x)==='files')})()" 10; then
  die "the hidden chip is still on the strip"
fi
if ! wait_js "(() => {const p=[...document.querySelectorAll('.dock-pane')].find((x)=>x.getAttribute('data-pane-id')==='$files_pane'); return !!p && !!p.querySelector('.dock-content')})()" 10; then
  die "hiding a chip blanked its pane - the body did not follow the next visible tab"
fi
step "ok: Hide takes the chip and the pane keeps rendering"

ab reload >/dev/null 2>&1
wait_booted
if ! wait_js "(() => {${TAB_NAME_JS} return ![...document.querySelectorAll('.dock-tab')].some((x)=>name(x)==='files')})()" 10; then
  die "the hidden chip came back on reload - the flag did not persist"
fi
step "ok: the hidden chip survives a reload"

# the strip IS the visible surface that keeps the restore door: a right-click on the
# secondary sidebar's own bar (not a chip) lists what it hid
strip_box="(() => {${TAB_NAME_JS} const p=[...document.querySelectorAll('.dock-pane')].find((x)=>[...x.querySelectorAll('.dock-tab')].some((t)=>name(t)==='skills')); if(!p) return ''; const bar=p.querySelector('.dock-tabbar'); if(!bar) return ''; const r=bar.getBoundingClientRect(); return Math.round(r.right-8)+' '+Math.round(r.y+r.height/2);})()"
right_click_js "$strip_box"
wait_js '(() => !!document.querySelector(".context-menu.measured"))()' 10
assert_eq "$(menu_rows)" "Show Files" "the strip lists the hidden tab for restore"
click_row "Show Files"
if ! wait_js "(() => {${TAB_NAME_JS} return [...document.querySelectorAll('.dock-tab')].some((x)=>name(x)==='files')})()" 10; then
  die "the restore row put no chip back"
fi
step "ok: the strip's right-click restores the chip"

# a module panel's chip menu leads with Settings: the row opens the settings
# page with that panel's module picked (Files is a module panel, its module
# page carries no options of its own - the no-options line says so).
right_click_js "$(chip_box "Files")"
wait_js '(() => !!document.querySelector(".context-menu.measured"))()' 10
assert_eq "$(menu_rows)" "Settings|Hide this tab" "the restored Files chip menus Settings then Hide this tab"
click_row "Settings"
if ! wait_js "(() => {const m=document.querySelector('.settings-module-page'); return !!m && m.getAttribute('data-module')==='files';})()" 15; then
  die "the Files chip's Settings row opened no files module page"
fi
step "ok: a module panel's Settings row opens the files module page"

# leave the shell as the suite found it: close the Settings tab and drop the
# remembered pick this step planted
jsq '(()=>{const t=[...document.querySelectorAll(".dock-tab")].find(x=>x.title==="Settings"); const c=t&&t.querySelector(".dock-tab-close"); if(!c) return 0; c.click(); return 1})()' >/dev/null 2>&1 || true
wait_js '![...document.querySelectorAll(".dock-tab")].some(x=>x.title==="Settings")' 10
js 'localStorage.removeItem("omega.settings-category")' >/dev/null 2>&1 || true

# --- 4. an agent row in the chats list ------------------------------------
# the Agents tab is gone - the default agent's group row carries the row menu
# (Edit agent; no Delete on the locked default, no toggle).
wait_js '(() => !!document.querySelector(".agentchat-agent[data-agent=\"default\"] .agentchat-row"))()' 15
right_click_js "(() => {const row=document.querySelector('.agentchat-agent[data-agent=\"default\"] .agentchat-row'); if(!row) return ''; const r=row.getBoundingClientRect(); return Math.round(r.x+r.width/2)+' '+Math.round(r.y+r.height/2);})()"
wait_js '(() => !!document.querySelector(".context-menu.measured"))()' 10
assert_eq "$(menu_rows)" "Edit agent" "the locked default agent offers Edit agent and no Delete"
click_row "Edit agent"
if ! wait_js '(() => {const t=document.querySelector(".agents-formpane .agents-form-title"); return !!t && (t.textContent||"").includes("edit default")})()' 10; then
  die "the Edit agent row opened no edit form for the locked default agent"
fi
closed=$(jsq '(() => {const p=[...document.querySelectorAll(".dock-pane")].find(x=>x.querySelector(".agents-formpane")); if(!p) return 0; const ts=[...p.querySelectorAll(".dock-tab")]; const a=ts.find(t=>t.getAttribute("aria-selected")==="true")||ts[0]; const c=a&&a.querySelector(".dock-tab-close"); if(!c) return 0; c.click(); return 1})()')
assert_eq "${closed//\"/}" "1" "the agent edit form pane closed"
if ! wait_js '(() => !document.querySelector(".agents-formpane"))()' 10; then
  die "closing the agent edit form pane left it mounted"
fi
step "ok: an agent row menus Edit agent, and it opens that agent's edit form"

# --- 5. a cron row and the scheduled jobs list's empty space -------------
chip_click "cron"
wait_js "(() => {const c=document.querySelector('.cron-list'); return !!c && (c.innerText||'').includes('$JOB')})()" 15
row_js="(() => {const row=[...document.querySelectorAll('.cron-row')].find(r=>(r.innerText||'').includes('$JOB')); if(!row) return ''; const r=row.getBoundingClientRect(); return Math.round(r.x+r.width/2)+' '+Math.round(r.y+r.height/2);})()"
# the empty space of the list (the container's own padding, off every row) menus New scheduled job
right_click_js "(() => {const b=document.querySelector('.cron-body'); if(!b) return ''; const r=b.getBoundingClientRect(); return Math.round(r.x+3)+' '+Math.round(r.y+r.height/2);})()"
wait_js '(() => !!document.querySelector(".context-menu.measured"))()' 10
assert_eq "$(menu_rows)" "New scheduled job" "the scheduled jobs list's empty space menus New scheduled job"
click_row "New scheduled job"
if ! wait_js '(() => {const t=document.querySelector(".cron-editor-title"); return !!t && (t.textContent||"").includes("add cron job")})()' 10; then
  die "the New scheduled job row opened no create form"
fi
clicked=$(jsq '(() => {const b=[...document.querySelectorAll(".cron-editor-btn")].find(x=>(x.textContent||"").trim()==="cancel"); if(!b) return 0; b.click(); return 1})()')
assert_eq "${clicked//\"/}" "1" "the cron create form's cancel button clicked"
if ! wait_js '(() => !document.querySelector(".cron-editor"))()' 10; then
  die "the cron create form's cancel left the create pane open"
fi
step "ok: the scheduled jobs list's empty space menus New scheduled job, and it opens the create form"

right_click_js "$row_js"
wait_js '(() => !!document.querySelector(".context-menu.measured"))()' 10
assert_eq "$(menu_rows)" "Run now|Edit scheduled job|Edit as yaml|Pause|Delete" "an enabled cron row menus Edit scheduled job after Run now, then Edit as yaml, Pause and Delete"
click_row "Edit scheduled job"
if ! wait_js "(() => {const t=document.querySelector('.cron-editor-title'); return !!t && (t.textContent||'').includes('edit $JOB')})()" 10; then
  die "the Edit scheduled job row opened no edit form for $JOB"
fi
clicked=$(jsq '(() => {const b=[...document.querySelectorAll(".cron-editor-btn")].find(x=>(x.textContent||"").trim()==="cancel"); if(!b) return 0; b.click(); return 1})()')
assert_eq "${clicked//\"/}" "1" "the cron edit form's cancel button clicked"
if ! wait_js '(() => !document.querySelector(".cron-editor"))()' 10; then
  die "the cron edit form's cancel left the edit pane open"
fi
step "ok: a cron row menus Edit scheduled job, and it opens that job's edit form"

right_click_js "$row_js"
wait_js '(() => !!document.querySelector(".context-menu.measured"))()' 10
click_row "Pause"
if ! wait_js "(() => [...document.querySelectorAll('.cron-row.disabled')].some((r)=>(r.innerText||'').includes('$JOB')))()" 15; then
  die "the Pause row did not pause $JOB"
fi
step "ok: Pause runs the row's own toggle route"

right_click_js "$row_js"
wait_js '(() => !!document.querySelector(".context-menu.measured"))()' 10
assert_eq "$(menu_rows)" "Run now|Edit scheduled job|Edit as yaml|Resume|Delete" "a paused cron row menus Edit scheduled job after Run now, then Edit as yaml, Resume and Delete - the toggle verb follows the state"
click_row "Delete"
# the row menu's Delete opens the job form pane un-armed: the form's own danger button
# is the two-step delete guard (delete job, then confirm delete?).
if ! wait_js '(() => {const f=document.querySelector(".cron-editor"); const b=document.querySelector(".cron-editor-btn.danger"); return !!f && !!b && (b.textContent||"").includes("delete job")})()' 10; then
  die "the Delete row did not open the form pane's delete job button"
fi
clicked=$(jsq '(() => {const b=[...document.querySelectorAll(".cron-editor-btn.danger")].find((x)=>(x.textContent||"").includes("delete job")); if(!b) return 0; b.click(); return 1})()')
assert_eq "${clicked//\"/}" "1" "the form pane's delete job button clicked"
if ! wait_js '(() => {const b=[...document.querySelectorAll(".cron-editor-btn.danger")].find((x)=>(x.textContent||"").includes("confirm delete?")); return !!b})()' 10; then
  die "the delete job button did not arm the confirm delete? - the armed confirm is still a two-step guard"
fi
jsq '(() => {const b=[...document.querySelectorAll(".cron-editor-btn.danger")].find((x)=>(x.textContent||"").includes("confirm delete?")); if(!b) return 0; b.click(); return 1})()' >/dev/null
i=0
gone=0
while [ "$i" -lt 20 ]; do
  if ! grep -q "\"name\":\"$JOB\"" <<<"$(curl -s "$JOURNEY_BASE_URL/cron/jobs")"; then gone=1; break; fi
  sleep 0.5
  i=$((i + 1))
done
[ "$gone" = "1" ] || die "the deleted job still rides the wire"
step "ok: Delete opens the form pane's delete job button, arms the confirm and removes the job"

step "done: the row menus, the statusbar stat menu and the sidebar tab hide/restore all act"
