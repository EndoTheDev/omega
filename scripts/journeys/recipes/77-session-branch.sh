#!/bin/bash
# 77-session-branch - the session management parity journey (t_6bf696e4):
# the chats list's row verbs work against the REAL backend - branch forks
# the session (the child row opens with the parent's history), rename edits
# the label inline and survives a reload, export is the /export-parity JSONL.
JOURNEY_NEEDS_MODEL=1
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


# fresh_open: this recipe runs against a long-lived chrome (one the
# runner did NOT launch with a profile reset), so ab open to the SAME
# url is a no-op and the SPA keeps stale editing state (renamingId from
# a prior run hides every row's title). about:blank first forces a real
# navigation, so open_app re-mounts the app clean.
fresh_open() { ab open "about:blank" >/dev/null 2>&1; open_app; }

# open_row <label-fallback>: expand the default agent's group and click the
# chat row carrying the label.
open_row() {
  expand_default_agent 20
  local out
  out=$(poll_js_value "(()=>{const rows=[...document.querySelectorAll('.agentchat-chat')];const r=rows.find(x=>(x.innerText||'').includes(\"$1\"));if(!r)return 0;r.click();return 1})()" -eq 1)
  assert_eq "${out//\"/}" "1" "journey chat row rendered and clicked: $1"
}

# open_chat_row_menu <css-selector>: a real contextmenu event on the chat row
open_chat_row_menu() {
  local sel="$1"
  jsq "(()=>{const r=document.querySelector('$sel');if(!r)return 0;const b=r.getBoundingClientRect();r.dispatchEvent(new MouseEvent('contextmenu',{bubbles:true,cancelable:true,clientX:Math.round(b.x+b.width/2),clientY:Math.round(b.y+b.height/2)}));return 1})()" >/dev/null 2>&1
  wait_js '(() => !!document.querySelector(".context-menu.measured"))()' 10 \
    || die "the chat row's right-click opened no menu ($sel)"
}

menu_rows() {
  local r
  r=$(jsq '[...document.querySelectorAll(".context-menu-item .context-menu-label")].map(e=>e.textContent.trim()).join("|")')
  printf '%s' "${r//\"/}"
}

click_menu_row() {
  local label="$1"
  jsq "(()=>{const b=[...document.querySelectorAll('.context-menu-item')].find(x=>((x.querySelector('.context-menu-label')||{}).textContent||'').trim()==='$label');if(!b)return 0;b.click();return 1})()" >/dev/null 2>&1
  wait_js '(() => !document.querySelector(".context-menu"))()' 10 \
    || die "the menu stayed open after $label"
}

JRN_ID=$(new_journey_session branch-root | tail -1)
TAG=$(journey_tag)
ROOTLABEL="(journey) branch-root $TAG"
label_journey_session "$JRN_ID" "$ROOTLABEL"

# seed one exchange so the child inherits something visible
send_journey_message "$JRN_ID" "branch seed - reply with exactly: seedok"
step "seeded exchange"

# wait for the run to persist (the store is the source of truth; the
# SPA's background /sessions poll is too coarse to drive a tight assert)
seeded=0
for i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
  seeded=$(curl -s "$JOURNEY_BASE_URL/sessions" | python3 -c "
import sys, json
rows = json.load(sys.stdin)
print(1 if any(r['id'] == '$JRN_ID' and r.get('message_count', 0) > 0 for r in rows) else 0)
")
  [ "$seeded" = "1" ] && break
  sleep 2
done
assert_eq "$seeded" "1" "seeded exchange persisted (store message_count > 0)"

fresh_open
open_row "(journey) branch-root "

# the chat row renders under the default agent with its label
shown=$(poll_js_value '(()=>{const rows=Array.from(document.querySelectorAll(".agentchat-chat"));const r=rows.find(x=>(x.innerText||"").includes("branch-root"));return r?1:0})()' -eq 1)
assert_eq "$shown" "1" "the chat row renders under the default agent"

# --- branch: the row menu's Branch verb ------------------------------
open_chat_row_menu ".agentchat-chat[data-session=\"$JRN_ID\"]"
assert_eq "$(menu_rows)" "Rename|Branch|Export|Copy id|Archive|Delete" "the chat row menus Branch beside its siblings"
click_menu_row "Branch"

# the app POSTs /branch, refreshes the list and opens the child: poll
# for a NEW active chat row (the child's own session id)
child_found=$(poll_js_value "(()=>{const r=document.querySelector('.agentchat-chat.active');return (r && r.getAttribute('data-session') !== '$JRN_ID') ? 1 : 0})()" -eq 1)
assert_eq "$child_found" "1" "child chat row renders and is the active tab"
CHILD=$(jsq 'document.querySelector(".agentchat-chat.active")?.getAttribute("data-session")||""' 2>&1 | tail -1 | tr -d '"')
assert_ne "$CHILD" "$JRN_ID" "branch minted a new session id"

# both rows render in the default agent's group
pair=$(poll_js_value "(()=>{const ids=[...document.querySelectorAll('.agentchat-chat')].map(r=>r.getAttribute('data-session'));return ids.includes('$JRN_ID') && ids.includes('$CHILD') ? 1 : 0})()" -eq 1)
assert_eq "$pair" "1" "the parent and the child chat rows both render"

# the child's transcript inherits the parent's history as a prefix -
# the verbatim USER turn is always persisted, so it survives regardless
# of how the model phrased its answer
inh=$(poll_js_value '(()=>{const t = document.body.innerText || ""; return t.includes("branch seed") ? 1 : 0;})()' -eq 1)
assert_eq "$inh" "1" "child transcript inherits the parent's history (seed user turn visible)"

# --- rename: the child row's inline editor via the menu --------------
NEWLABEL="(journey) branch-child $TAG"
open_chat_row_menu ".agentchat-chat[data-session=\"$CHILD\"]"
click_menu_row "Rename"
renamed=$(poll_js_value "(()=>{const inp=document.querySelector('.agentchat-rename');if(!inp)return 0;return 1})()" -eq 1)
assert_eq "$renamed" "1" "rename action opened the inline editor"

# type + Enter (the input has focus on render); committed -> PUT -> row
# shows the new label
typed=$(poll_js_value "(()=>{const inp = document.querySelector('.agentchat-rename'); if (!inp) return 0; const set = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value').set; set.call(inp, \"$NEWLABEL\"); inp.dispatchEvent(new Event('input', {bubbles: true})); inp.dispatchEvent(new KeyboardEvent('keyup', {key: 'Enter', bubbles: true})); return 1})()" -eq 1)
assert_eq "$typed" "1" "rename draft typed + Enter committed"

label_set=$(poll_js_value "(()=>{const r=document.querySelector('.agentchat-chat[data-session=\"$CHILD\"]');return r && (r.innerText||'').includes('branch-child') ? 1 : 0})()" -eq 1)
assert_eq "$label_set" "1" "renamed label renders on the row"

# --- export: the /export-parity JSONL --------------------------------
# the child row's menu carries Export; the wire check below proves the download
open_chat_row_menu ".agentchat-chat[data-session=\"$CHILD\"]"
case "|$(menu_rows)|" in
  *"|Export|"*) ;;
  *) die "the child chat row menu lost Export: $(menu_rows)" ;;
esac
ab press Escape >/dev/null 2>&1
wait_js '(() => !document.querySelector(".context-menu"))()' 10 || die "Escape did not close the row menu"
step "ok: the child chat row's menu carries Export"

# the wire truth: the same shape the TUI /export writes - one
# {"role","content"} line per message, parent history first
CHILD_WIRE=$(curl -s "$JOURNEY_BASE_URL/sessions?archived=include" | python3 -c "
import sys, json
rows = json.load(sys.stdin)
for r in rows:
    if r.get('label', '') and 'branch-child' in r.get('label', ''):
        print(r['id'])
        break
")
[ -n "$CHILD_WIRE" ] || die "export: child session not found on the lane"
sleep 1
body=$(curl -s "$JOURNEY_BASE_URL/sessions/$CHILD_WIRE/export")
role=$(printf '%s' "$body" | head -1 | python3 -c "import sys, json; line=json.loads(sys.stdin.readline()); print(line['role'])")
content=$(printf '%s' "$body" | head -1 | python3 -c "import sys, json; line=json.loads(sys.stdin.readline()); print(line['content'])")
assert_eq "$role" "user" "export first line is the seeded user turn (TUI /export JSONL shape)"
assert_ne "$content" "" "export content present"
cd=$(curl -s -I "$JOURNEY_BASE_URL/sessions/$CHILD_WIRE/export" | grep -i content-disposition | head -1)
grep -q attachment <<<"$cd" || die "export: not served as an attachment download ($cd)"
step "ok: export served as attachment download"

# --- reload: the label survives --------------------------------------
fresh_open
expand_default_agent 20
persist=$(poll_js_value "(()=>{const r=document.querySelector('.agentchat-chat[data-session=\"$CHILD\"]');return r && (r.innerText||'').includes('branch-child') ? 1 : 0})()" -eq 1)
assert_eq "$persist" "1" "the renamed child row survives a reload"

assert_no_console_errors
step "journey green"
