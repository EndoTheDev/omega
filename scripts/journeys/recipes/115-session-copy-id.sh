#!/bin/bash
# 115-session-copy-id - the sessions list's copy-id row action (card
# t_61cc8762, Endo's 0.17.2 batch item 3): a chat row's menu carries Copy id
# beside its other verbs; clicking it sends the row's EXACT session id down
# the ONE clipboard path and the shell's toast stack confirms it.
#
# The node suite (webui/test/clipboard.test.ts) pins the source shape - the
# ONE copy path, the funnel payload. THIS recipe is the browser witness: a
# real pointer right-click on the chat row, a real click on the menu's Copy
# id row, the rendered toast.
#
# Clipboard BYTES: this lane is a private http://127.0.0.1 origin, which
# Chromium treats as a secure context, but clipboard READ is permission
# gated and run.sh grants nothing - `ab clipboard read` answers
# NotAllowedError (probed on this lane). So the payload receipt rides the
# app's OWN call: navigator.clipboard.writeText is instrumented before
# the click and the recorded argument must be the row's id, with the
# original primitive still doing the write. A permission-granted
# readText round trip is the separate browser_exec probe on the lane.
. "${JROOT:?run must export JROOT}/lib.sh"

SID=$(new_journey_session copy-id | tail -1)
TAG=$(journey_tag)
LABEL="(journey) copy-id $TAG"
label_journey_session "$SID" "$LABEL"

# REST-seed law: the merged list fetches /agents and /sessions at boot, so a
# session created through POST /sessions never arrives in an already-open page
# - load AFTER the seed.
open_app

# the default agent's group opens to its chats; the seeded chat row is there
expand_default_agent 20

row_ready=$(poll_js_value "document.querySelector('.agentchat-chat[data-session=\"$SID\"]') ? 1 : 0" -eq 1)
assert_eq "$row_ready" "1" "journey chat row rendered under the default agent"

title_ok=$(jsq "(()=>{const t=document.querySelector('.agentchat-chat[data-session=\"$SID\"] .agentchat-chat-title');return t && (t.textContent||'').trim()===\"$LABEL\" ? 1 : 0})()" 2>&1 | tail -1 | tr -d '"')
assert_eq "$title_ok" "1" "the chat row carries the journey session's label"

menu_rows() {
  local r
  r=$(jsq '[...document.querySelectorAll(".context-menu-item .context-menu-label")].map(e=>e.textContent.trim()).join("|")')
  printf '%s' "${r//\"/}"
}

right_click_at() {
  ab mouse move "$1" "$2" >/dev/null 2>&1
  sleep 0.15   # recipe-lint: allow fixed-sleep - input pacing: the real pointer
               # pipeline coalesces a move and a press that land in one task
  ab mouse down right >/dev/null 2>&1
  ab mouse up right >/dev/null 2>&1
}

click_row() {
  local label=$1 box
  box=$(jsq "(() => {const b=[...document.querySelectorAll('.context-menu-item')].find(x=>((x.querySelector('.context-menu-label')||{}).textContent||'').trim()==='$label'); if(!b) return ''; const r=b.getBoundingClientRect(); return Math.round(r.x+r.width/2)+' '+Math.round(r.y+r.height/2);})()")
  box=${box//\"/}
  [ -n "$box" ] || die "no menu row named $label"
  ab mouse move $box >/dev/null 2>&1
  sleep 0.15   # recipe-lint: allow fixed-sleep - input pacing: move and press pacing
  ab mouse down >/dev/null 2>&1
  ab mouse up >/dev/null 2>&1
}

# --- instrument the ONE copy path's primitive, then open the row menu -------
# The wrapper records what the APP hands over while the original still
# performs the write; a fallback to execCommand keeps the record intact.
jsq '(()=>{
  window.__copyArgs=[];
  const c=navigator.clipboard;
  if(c&&typeof c.writeText==="function"){
    const o=c.writeText.bind(c);
    Object.defineProperty(c,"writeText",{configurable:true,value:(t)=>{window.__copyArgs.push(t);return o(t);}});
  }
  return "instrumented";
})()' >/dev/null 2>&1

row_c=$(jsq "(()=>{const r=document.querySelector('.agentchat-chat[data-session=\"$SID\"]');if(!r)return '';const b=r.getBoundingClientRect();return Math.round(b.x+b.width/2)+' '+Math.round(b.y+b.height/2);})()" 2>&1 | tail -1)
row_c=${row_c//\"/}
[ -n "$row_c" ] || die "the journey chat row's centre never resolved"
right_click_at $row_c
wait_js '(() => !!document.querySelector(".context-menu.measured"))()' 10 \
  || die "the chat row's right-click opened no menu"
assert_eq "$(menu_rows)" "Rename|Branch|Export|Copy id|Archive|Delete" \
  "an idle chat row menus Rename, Branch, Export, Copy id, Archive, Delete"

click_row "Copy id"

# --- the live toast confirms, naming the id --------------------------------
toast=$(poll_js_value "(()=>{const want='copied session id $SID';return [...document.querySelectorAll('.notif-toast')].some(t=>(t.innerText||'').includes(want))?1:0})()" -eq 1)
assert_eq "$toast" "1" "the toast stack confirms the copy and names the id"

# --- the payload receipt: the app's own clipboard call carried the id ------
payload=$(jsq '(()=>{const a=(window.__copyArgs||[]);return a.length?a[a.length-1]:""})()' 2>&1 | tail -1)
payload=${payload//\"/}
assert_eq "$payload" "$SID" "the row's session id is what the copy path wrote"

# --- .stop: a copy never opens the session ---------------------------------
route=$(jsq 'location.pathname' 2>&1 | tail -1 | tr -d '"')
assert_eq "$route" "/" "the copy click never opens the session row"

assert_no_console_errors
step "ok: session copy-id action verified live"
