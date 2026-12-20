#!/bin/bash
# 87-agents-roster - the agents wake surface on the left bar's merged
# agents-and-chats list (the Agents tab is retired).
# One pass across the customer surface:
#
#   seed     - POST /agents/wake creates a throwaway agent (name,
#              directive, wake schedule) through the product's own
#              create flow; the roster REST row answers with the name
#              and the NEXT WAKE state.
#   list     - the served webui carries the merged agents-and-chats list
#              and NO Continuous chip (deletability law: the fold, not an
#              alias, and no hidden tab).
#   row      - the seeded agent renders as a group row: its name, its own
#              menu (Edit agent opens the agent form in the second pane,
#              Delete stays for a non-default agent).
#   chats    - card t_5df01d0f: TWO seeded agents, one click each. Each
#              agent home carries its own permanent chat, and clicking a
#              row must open THAT agent's chat: the URL follows the
#              clicked agent's own session id, a second tab is minted
#              (no dedupe onto the first agent's), and the accent row
#              follows the open agent. Before the fix both chats carried
#              the bare id "canonical" and the second row opened the
#              first agent's conversation.
#
# Residue-free: the seeded name carries the jrn- prefix and the EXIT
# trap removes its home folder - ruling 2 makes folder presence the
# registration, so removing the folder IS the uninstall (the canonical
# store, crons.yaml and the schedule all live inside it). The trap
# rides cleanup_journey_residue (card t_a99ffcd7), not just the
# captured dir: a die before SEED_DIR lands still reaps the home (the
# prefix glob), and the cron runner's GC sweeps the wake entry out of
# cronstate.json once the home is gone.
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


runtag=$(date +%d%H%M%S)
printf '%s' "$runtag" > "${JRN_TAGFILE:-$JOURNEY_WORKTMP/omega-jrn-runtag}"
CONT_NAME="jrn-${runtag}-roster"
JRN_ID="$CONT_NAME" # cleanup_journey_residue's fast path is a no-op; the trap below owns the home

# seeded_dir: capture the agent home's absolute dir from the roster row
# (the lane's OMEGA_HOME is the caller's business) once into globals.
clean_seeded_agent() {
  # card t_5df01d0f: the homes go through the PRODUCT's delete verb
  # first. Serving an agent's chat opens that home's store through the
  # daemon's routing handle, and on windows a held handle makes the data
  # files unremovable ("Device or resource busy") - the delete verb
  # releases it before removing the directory. The rm stays as the
  # fallback for a lane whose /agents route never answered.
  for name in "${CONT_NAME:-}" "${CONT_NAME2:-}"; do
    [ -n "$name" ] || continue
    curl -s -X DELETE "${JOURNEY_BASE_URL}/agents/${name}" >/dev/null 2>&1 || true
  done
  for d in "${SEED_DIR:-}" "${SEED_DIR2:-}"; do
    [ -n "$d" ] || continue
    case "$d" in
      */agents/jrn-*) [ -d "$d" ] && rm -rf "$d" ;;
      *) : ;; # a malformed dir is never rm'd blind
    esac
  done
}
trap 'clean_seeded_agent; cleanup_journey_residue' EXIT

# created_ok <response body> <agent name>: the create flow answered with
# THIS agent's name (the wire's {"created": "<name>"} row).
created_ok() {
  printf '%s' "$1" | python3 -c '
import json,sys
try:
    row = json.load(sys.stdin)
except Exception:
    sys.exit(1)
sys.exit(0 if str(row.get("created") or "") == sys.argv[1] else 1)' "$2" 2>/dev/null
}

# --- seed: the product's create flow ---
resp=$(curl -s -X POST "${JOURNEY_BASE_URL}/agents/wake" \
       -H 'Content-Type: application/json' \
       -d "{\"name\": \"${CONT_NAME}\", \"directive\": \"(journey) roster seed agent\", \"schedule\": \"17 8 * * *\"}")
created_ok "$resp" "$CONT_NAME" || die "POST /agents/wake failed: $resp"
step "ok: created $CONT_NAME"

# card t_5df01d0f: a SECOND agent home. Two agent chats are two chats
# only if their session IDs differ, and the id is what the roster row
# opens, the store router resolves and the shell's dedupe keys on - so
# the pair IS the fixture for the collision below. The name carries the
# jrn-b- prefix, so the two rows and their ids never collide.
CONT_NAME2="jrn-b-${runtag}"
resp2=$(curl -s -X POST "${JOURNEY_BASE_URL}/agents/wake" \
        -H 'Content-Type: application/json' \
        -d "{\"name\": \"${CONT_NAME2}\", \"directive\": \"(journey) second roster agent\", \"schedule\": \"23 9 * * *\"}")
created_ok "$resp2" "$CONT_NAME2" || die "POST /agents/wake (second agent) failed: $resp2"
step "ok: created $CONT_NAME2"

# --- the roster REST row answers with name + wake state ---
roster=$(curl -s "${JOURNEY_BASE_URL}/agents/roster")
row=$(printf '%s' "$roster" | python3 -c "
import json,sys
rows=json.load(sys.stdin)
print(json.dumps([r for r in rows if r.get('name')=='$CONT_NAME']))
" 2>/dev/null)
grep -q "$CONT_NAME" <<<"$row" || die "roster row for $CONT_NAME missing: $roster"
next=$(printf '%s' "$row" | grep -oE '"next_wake": ?"[^"]*"' | head -1)
case "$next" in
  *'T'*) ;; # an ISO timestamp means the schedule produced a next wake
  *) die "roster row lost the next wake: $row" ;;
esac
SEED_DIR=$(printf '%s' "$row" | python3 -c "
import json,sys
(rows,) = json.load(sys.stdin)
print(rows.get('dir') or '')" 2>/dev/null)
[ -n "$SEED_DIR" ] || die "roster row lost the dir: $row"
# the second home's dir rides the same roster payload (its row answered by
# the same create flow); captured so the EXIT trap can reap it too
SEED_DIR2=$(printf '%s' "$roster" | python3 -c '
import json,sys
rows = json.load(sys.stdin)
print(next((r.get("dir") or "" for r in rows if r.get("name") == sys.argv[1]), ""))' "$CONT_NAME2" 2>/dev/null)
[ -n "$SEED_DIR2" ] || die "roster lost the second agent's dir: $roster"
step "ok: roster row answers (dirs $SEED_DIR + $SEED_DIR2)"

menu_rows() {
  local r
  r=$(jsq '[...document.querySelectorAll(".context-menu-item .context-menu-label")].map(e=>e.textContent.trim()).join("|")')
  printf '%s' "${r//\"/}"
}

# --- the served webui ---
open_app

# the merged dock: the agents-and-chats list is the surface and the
# Continuous chip renders NOWHERE (card t_c7222095's deletability law -
# the fold, not an alias).
cont=$(jsq '(() => {const chip=(t)=>((t.getAttribute("aria-label")||"")||t.title||t.querySelector(".dock-tab-title")?.textContent||"").trim();return [...document.querySelectorAll(".dock-tab")].filter(t=>chip(t)==="Continuous").length})()' 2>&1 | tail -1)
assert_eq "$cont" "0" "no Continuous chip renders in the dock"
wait_js '!!document.querySelector(".agentchat-list .agentchat-agent")' 20
step "ok: the agents-and-chats list is the one surface (no Continuous chip)"

# the list renders the seeded agents as group rows (the rows may carry
# operator agents around ours - target THIS journey's rows, never the first).
wait_js "[...document.querySelectorAll('.agentchat-agent .agentchat-name')].some(el => el.textContent.trim() === '$CONT_NAME')" 10
wait_js "[...document.querySelectorAll('.agentchat-agent .agentchat-name')].some(el => el.textContent.trim() === '$CONT_NAME2')" 10
step "ok: the chats list renders the seeded agent rows"

# the row's own menu: Edit agent opens the agent form in the second pane,
# and a seeded (non-default) agent keeps its Delete verb.
jsq "(() => {const g=document.querySelector('.agentchat-agent[data-agent=\"$CONT_NAME\"] .agentchat-row'); if(!g) return 0; const r=g.getBoundingClientRect(); g.dispatchEvent(new MouseEvent('contextmenu',{bubbles:true,cancelable:true,clientX:Math.round(r.x+r.width/2),clientY:Math.round(r.y+r.height/2)})); return 1})()" >/dev/null 2>&1
wait_js '(() => !!document.querySelector(".context-menu.measured"))()' 10 \
  || die "the seeded agent row's right-click opened no menu"
rows_m=$(menu_rows)
case "|$rows_m|" in *"|Edit agent|"*) ;; *) die "the agent row menu lost Edit agent: $rows_m" ;; esac
case "|$rows_m|" in *"|Delete|"*) ;; *) die "the seeded agent row lost its Delete verb: $rows_m" ;; esac
jsq '(() => {const b=[...document.querySelectorAll(".context-menu-item")].find(x=>((x.querySelector(".context-menu-label")||{}).textContent||"").trim()==="Edit agent"); if(!b) return 0; b.click(); return 1})()' >/dev/null 2>&1
if ! wait_js "(() => {const t=document.querySelector('.agents-formpane .agents-form-title'); return !!t && (t.textContent||'').includes('edit $CONT_NAME')})()" 10; then
  die "the Edit agent row opened no edit form for $CONT_NAME"
fi
closed=$(jsq '(() => {const p=[...document.querySelectorAll(".dock-pane")].find(x=>x.querySelector(".agents-formpane")); if(!p) return 0; const ts=[...p.querySelectorAll(".dock-tab")]; const a=ts.find(t=>t.getAttribute("aria-selected")==="true")||ts[0]; const c=a&&a.querySelector(".dock-tab-close"); if(!c) return 0; c.click(); return 1})()')
assert_eq "${closed//\"/}" "1" "the agent edit form pane closed"
if ! wait_js '(() => !document.querySelector(".agents-formpane"))()' 10; then
  die "closing the agent edit form pane left it mounted"
fi
step "ok: an agent row menus Edit agent, and it opens that agent's edit form"

# --- card t_5df01d0f: each agent's row opens THAT agent's chat ----------
# Two agent homes carry one permanent chat each. Before the fix both
# chats carried the BARE id "canonical": the roster row handed that id to
# the shell, the shell's opener deduped the second click onto the first
# agent's tab (one session, one tab), the store router answered the first
# home that held the id, and the accent's match (canonical_session_id ===
# focused id) always found the first agent. The id is agent-qualified at
# the source now, so this pass proves the whole operator path: click A,
# then B - the URL, the tab census and the accent all follow B, and A's
# chat stays open beside it.
#
# The row's id is the agent's CANONICAL chat, never the most-recent one
# (card t_10ac04f0, R2): a click's target must not move when a worker
# run lands, so last_session_id left the wire as a rule - an absent
# canonical means the click mints one, and the retired field must never
# come back (the negative assertion below pins that).
agents=$(curl -s "${JOURNEY_BASE_URL}/agents")
chat_ref() {
  printf '%s' "$agents" | python3 -c '
import json,sys
rows = json.load(sys.stdin)
print(next((r.get("canonical_session_id") or "" for r in rows if r.get("name") == sys.argv[1]), ""))' "$1" 2>/dev/null
}
ID_A=$(chat_ref "$CONT_NAME")
ID_B=$(chat_ref "$CONT_NAME2")
[ -n "$ID_A" ] && [ -n "$ID_B" ] || die "a roster row lost its canonical_session_id (A=[$ID_A] B=[$ID_B]): $agents"
case "$ID_A" in "$CONT_NAME"-*) ;; *) die "A's canonical chat id [$ID_A] is not agent-qualified" ;; esac
case "$ID_B" in "$CONT_NAME2"-*) ;; *) die "B's canonical chat id [$ID_B] is not agent-qualified" ;; esac
assert_ne "$ID_A" "$ID_B" "two agents' permanent chats are two session ids"

# THE R2 negative law: the most-recent bind is retired. A row that carried
# last_session_id again would point every click at a moving target (the
# newest session, usually the human's own conversation), so assert the
# FIELD's absence on every row - a reintroduction REDs the nightly here.
# "-" is the parsed-and-clean answer; an unparsed payload is a loud fail,
# never a silent pass.
stale=$(printf '%s' "$agents" | python3 -c '
import json,sys
rows = json.load(sys.stdin)
bad = [str(r.get("name")) for r in rows if "last_session_id" in r]
print(",".join(bad) if bad else "-")' 2>/dev/null)
assert_eq "${stale:-unparsed}" "-" "no roster row carries the retired last_session_id field (the most-recent bind stays dead)"
step "ok: both agent chats are openable, their ids are agent-qualified, and last_session_id is gone"

# active_row: the agent group whose ACTIVE chat row is open ("the open
# agent's row"), "" when none does.
active_row() {
  jsq '(() => { const r = document.querySelector(".agentchat-agent.open .agentchat-chat.active"); if (!r) return ""; const g = r.closest(".agentchat-agent"); return g ? g.getAttribute("data-agent") : ""; })()' 2>&1 | tail -1 | tr -d '"'
}
dock_tabs() { jsq 'document.querySelectorAll(".dock-pane .dock-tab").length' 2>&1 | tail -1; }
# dock_newchat: the dock chips that read "New chat" - the ruled name of a
# chat without a title (card t_c6504a6d; a technical id is never a title).
dock_newchat() {
  jsq '(() => [...document.querySelectorAll(".dock-pane .dock-tab")].filter(x =>
    (((x.getAttribute("aria-label") || "") || x.title || x.querySelector(".dock-tab-title")?.textContent || x.textContent || "").trim() === "New chat")).length)()' 2>&1 | tail -1
}
# open_agent_row <name> <session-id>: open that agent's group when closed,
# then click its chat row. Polls until the click lands (the group's chats
# load from the agent's own /sessions read after the group opens).
open_agent_row() {
  poll_js_value "(()=>{const g=document.querySelector('.agentchat-agent[data-agent=\"$1\"]');if(!g)return 0;if(!g.classList.contains('open')){const r=g.querySelector('button.agentchat-chevron');if(!c)return 0;c.click();return 0}const c=g.querySelector('.agentchat-chat[data-session=\"$2\"]');if(!c)return 0;c.click();return 1})()" -eq 1
}

tabs0=$(dock_tabs)
# the main chat pane boots holding a draft chat tab, so the "New chat" chip
# count is asserted as a DELTA from this baseline, never as an absolute.
nc0=$(dock_newchat)
got=$(open_agent_row "$CONT_NAME" "$ID_A")
assert_eq "${got//\"/}" "1" "A's agent row opens its chat row"
wait_js "location.pathname === \"/chat/$ID_A\"" 15
tabsA=$(dock_tabs)
assert_eq "$tabsA" "$((tabs0 + 1))" "A's row opens ONE chat tab bound to A's session"
ncA=$(dock_newchat)
assert_eq "$ncA" "$((nc0 + 1))" "A's untitled chat chip reads New chat (one more New chat chip)"
assert_eq "$(active_row)" "$CONT_NAME" "A's row wears the accent once its chat is open"
step "ok: A ($CONT_NAME) opened its own chat ($ID_A)"

got=$(open_agent_row "$CONT_NAME2" "$ID_B")
assert_eq "${got//\"/}" "1" "B's agent row opens its chat row"
# THE acceptance law: B's click must move the shell to B's chat, not
# focus A's tab (the pre-fix dedupe) - and it must MINT a tab.
wait_js "location.pathname === \"/chat/$ID_B\"" 15
tabsB=$(dock_tabs)
assert_eq "$tabsB" "$((tabsA + 1))" "B's row mints its OWN chat tab (no dedupe onto A's)"
ncB=$(dock_newchat)
assert_eq "$ncB" "$((ncA + 1))" "B's untitled chat chip reads New chat too (one more New chat chip)"
assert_eq "$(active_row)" "$CONT_NAME2" "the accent follows the open agent - B's row, not A's"
step "ok: B ($CONT_NAME2) opened its own chat ($ID_B)"

# Both agent chats stay open, one chip each, and both chips read
# "New chat": a chat without a title shows "New chat" in the list and in
# the tab, and no technical id is shown as a title on any surface.
prefix_a=$(printf '%s' "$ID_A" | cut -c1-8)
prefix_b=$(printf '%s' "$ID_B" | cut -c1-8)
leak=$(jsq '(() => {
  const needles = ["'"$prefix_a"'", "'"$prefix_b"'"];
  const titles = [...document.querySelectorAll(".dock-pane .dock-tab")].map(x =>
    ((x.getAttribute("aria-label") || "") || x.title || x.querySelector(".dock-tab-title")?.textContent || x.textContent || "").trim());
  return titles.filter(s => needles.some(n => s.includes(n))).length;
})()' 2>&1 | tail -1)
assert_eq "$leak" "0" "no dock chip title shows a session id prefix ($prefix_a + $prefix_b)"

assert_no_console_errors
step "GREEN: agents roster (merged agents-and-chats list) journey"
