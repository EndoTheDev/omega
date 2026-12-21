#!/bin/bash
# 100-kanban-crud - the board tab as a standalone CRUD surface (round
# t_f81e845e): the kanban tab must manage cards WITHOUT the REST API or
# the CLI. In a browser, driving the real UI:
#
#   a. CREATE - the + in any column opens the full form (title, body,
#      assignee, priority); the card lands in that column wearing its
#      priority chip and a body-preview line;
#   b. EDIT - the drawer edits the title (pencil), the body (click),
#      and the priority (the listbox); every save round-trips to the
#      server (GET /tasks and GET /tasks/{id} carry the change);
#   c. COMMENT - the comment form appends and the event trail grows a
#      comment row; the events list renders created/edited/comment;
#   d. DELETE - the drawer's danger zone (never the grid, never the
#      body editor) arms a confirm that NAMES the card (id + title);
#      confirming removes the card: gone from the DOM, gone from the
#      server (404). There is no undo - the confirm is the safety.
#
# The board is PINNED (j100-crud, recipe 78/98's shape); this run's card
# carries the run tag in the title and DELETEs out at exit (the
# TaskDeleter capability is new; the archive fallback keeps older lanes
# working).
. "${JROOT:?run must export JROOT}/lib.sh"

BTAG="j100"
OMEGA_BIN="${OMEGA_BIN:-$JROOT/../../bin/omega}"
BOARD="$BTAG-crud"
TAG="$(date +%s%N | cut -c1-13)"
A=""

ensure_board() {
  if "$OMEGA_BIN" kanban board create "$1" >/dev/null 2>&1; then
    return 0
  fi
  if "$OMEGA_BIN" kanban board list 2>/dev/null | sed 's/^[* ] \+//' | awk '{print $1}' | grep -qx "$1"; then
    return 0
  fi
  die "board ensure $1"
}

# delete_cards <ids...>: exit cleanup - DELETE rides the new route; a
# lane serving an older embed (or a store without the capability)
# falls back to archive, the old recipe's cleanup.
delete_cards() {
  local id
  for id in "$@"; do
    [ -n "$id" ] || continue
    if ! curl -s -X DELETE "${JOURNEY_BASE_URL}/tasks/${id}?board=${BOARD}" >/dev/null 2>&1; then
      curl -s -X PATCH "${JOURNEY_BASE_URL}/tasks/${id}?board=${BOARD}" \
        -H 'Content-Type: application/json' -d '{"status":"archived"}' >/dev/null || true
    fi
  done
}

# col_ids <status>: the server's order for that column.
col_ids() {
  curl -s "${JOURNEY_BASE_URL}/tasks?board=${BOARD}&status=$1" \
    | tr -d '\r' | grep -oE '"id":"t_[0-9a-f]+"' | grep -oE 't_[0-9a-f]+' \
    | tr '\n' ' ' | sed 's/ *$//'
}

# task_by_title <title>: the id whose title matches (GET /tasks scan). It POLLS:
# every caller reads it right after a press that writes, and the wire lands when
# the write lands - a one-shot read turns a landed save into a red that blames
# the server (measured: the row was in GET /tasks one second after the red).
#
# It also COUNTS what it read, the way poll_http does (mechanism: an answer is
# not a row). curl exits 0 on a 404/500 too, so a lane that answers
# `list tasks: no such board "x"` - or an empty list - reads here as "the row
# never arrived", and the red then blames the product. On give-up the counts and
# the last body go to the log, so the red carries its own wire evidence.
task_by_title() {
  local t i=0 out code body url answered=0 silent=0 last_body="" status rc=0
  url="${JOURNEY_BASE_URL}/tasks?board=${BOARD}"
  t="$(journey_budget "${2:-10}")"
  while [ "$i" -lt $((t * 2)) ]; do
    # stderr is NOT discarded: the curl shim names a transport failure on it,
    # and that line is the only evidence a silent read ever carries
    body="$(curl -s -w '\n%{http_code}' "$url")"
    rc=$?
    code="$(printf '%s' "$body" | tail -1)"
    last_body="$(printf '%s' "$body" | sed '$d' | head -c 200)"
    case "$code" in
      2*)
        answered=$((answered + 1))
        out=$(printf '%s' "$body" | sed '$d' | tr -d '\r' \
          | grep -oE '\{"id":"t_[0-9a-f]+","title":"[^"]*"[^}]*\}' \
          | grep -F "\"$1\"" | grep -oE 't_[0-9a-f]+' | head -1)
        [ -n "$out" ] && { printf '%s' "$out"; return 0; }
        status="answered"
        ;;
      000|"")
        silent=$((silent + 1))
        status="never answered rc=${rc}"
        ;;
      *)
        answered=$((answered + 1))
        status="answered ${code}"
        ;;
    esac
    sleep 0.5
    i=$((i + 1))
  done
  printf '%s [journey] task_by_title: %s reads answered and never carried %q, %s never answered (last read: %s body: %s)\n' \
    "$(date +%H:%M:%S)" "$answered" "$1" "$silent" "$status" "$last_body" >&2
  return 0
}

# js_click <selector>: one DOM click on the first match (selectors use
# UNQUOTED attribute values - the printf lands inside a JS double
# quoted string). Returns non-zero when the selector matched nothing:
# a click that never landed must not read as "the drawer stayed".
# JS_CLICK_SEL names the selector a caller's miss line reports.
js_click() {
  local hit
  JS_CLICK_SEL="$1"
  hit=$(js "$(printf '(()=>{const e=document.querySelector("%s");if(!e) return 0;e.click();return 1})()' "$1")" 2>&1 \
    | tail -1 | tr -d '"\r')
  [ "$hit" = "1" ]
}

# js_line <script>: one eval whose LAST output line is printed unquoted
# (the diagnostic reader; never dies).
js_line() {
  js "$1" 2>&1 | tail -1 | tr -d '\r' | sed 's/^"//; s/"$//'
}

# js_click_card <id>: click the card with the id (the click trails a
# pointerup WITHOUT a moved drag, so the drawer opens).
js_click_card() {
  js "$(printf '(()=>{const e=[...document.querySelectorAll(".card")].find(x=>x.dataset.id==="%s");if(!e) return 0;e.dispatchEvent(new MouseEvent("click",{bubbles:true}));return 1})()' "$1")" >/dev/null
}

# pick_listbox <scopeSel> <label>: open a BandSelect pop inside scope and
# pick the option whose text matches exactly.
pick_listbox() {
  js "$(printf '(()=>{const s=document.querySelector("%s");if(!s) return 0;const c=s.querySelector(".model-chip");if(!c) return 0;if(c.getAttribute("aria-expanded")!=="true")c.click();return 1})()' "$1")" >/dev/null
  js "$(printf '(()=>{const s=document.querySelector("%s");const o=[...s.querySelectorAll(".model-list li")].find(l=>(l.textContent||"").trim()==="%s");if(!o) return 0;o.click();return 1})()' "$1" "$2")" >/dev/null
}

switch_to_board() {
  # recipe 98's two-mount law (card t_2bfd52ac): poll, reload, poll
  # again, die NAMING the registry answer.
  if ! poll_js "(()=>{return !!document.querySelector('.board-switch-select .model-chip')})()" 15; then
    ab reload >/dev/null 2>&1 || true
    ab wait --load networkidle >/dev/null 2>&1 || true
    poll_js "(()=>{return !!document.querySelector('.board-switch-select .model-chip')})()" 10 ||
      die "board switcher chip never rendered on two mounts (GET /boards: $(curl -s "${JOURNEY_BASE_URL}/boards" | head -c 200))"
  fi
  js '(()=>{const c=document.querySelector(".board-switch-select .model-chip");if(c.getAttribute("aria-expanded")!=="true")c.click();return 1})()' >/dev/null
  wait_js "(()=>{return [...document.querySelectorAll('.board-switch-select .model-list li')].some(l=>(l.textContent||'').trim()==='$BOARD')})()" 15
  js "$(printf '(()=>{const o=[...document.querySelectorAll(".board-switch-select .model-list li")].find(l=>(l.textContent||"").trim()==="%s");if(!o) return 0;o.click();return 1})()' "$BOARD")" >/dev/null
  wait_js "(()=>{return document.body.textContent.includes('$BTAG-crud')})()" 15
}

step "pinning board: $BOARD"
ensure_board "$BOARD"
trap 'delete_cards "$A"' EXIT

# ---- boot ----------------------------------------------------------------
open_app
ab open "${JOURNEY_BASE_URL}/board" >/dev/null 2>&1 || die "cannot open /board"
ab wait --load networkidle >/dev/null 2>&1 || true
switch_to_board
step "ok: pinned board $BOARD live"

# ---- a: CREATE through the full form --------------------------------------
TITLE="$BTAG-crud $TAG alpha"
BODY="the full spec body for $TAG"
ASSIG="cody"
COL='.board-col[data-status=todo]'
js_click "$COL .lane-add-zone"
wait_js '(()=>{return !!document.querySelector(".board-col[data-status=todo] .col-create-title")})()' 8
ab type "$COL .col-create-title" "$TITLE" >/dev/null
ab fill "$COL .col-create-body" "$BODY" >/dev/null
ab fill "$COL .col-create-assignee" "$ASSIG" >/dev/null
pick_listbox "$COL .col-create-prio" "P2"
js_click "$COL .col-create-actions .col-add-btn"
wait_text "$TITLE" 10

A=$(task_by_title "$TITLE")
# the card renders from the create's own answer; the WIRE is a separate write
[ -n "$A" ] || die "created card never reached GET /tasks (title: $TITLE)"
# the order lands with the same write, so it polls the same way
_i=0
while [ "$_i" -lt 40 ] && [ "$(col_ids todo | awk '{print $1}')" != "$A" ]; do
  sleep 0.5
  _i=$((_i + 1))
done
[ "$(col_ids todo | awk '{print $1}')" = "$A" ] || die "created card did not land at the top of todo (ids: $(col_ids todo))"

# the card wears the P2 chip and the body preview
wait_js "$(printf '(()=>{const e=[...document.querySelectorAll(".card")].find(x=>x.dataset.id==="%s");if(!e||!e.querySelector(".card-prio"))return false;return (e.querySelector(".card-prio").textContent||"").trim()==="P2"&&((e.querySelector(".card-preview")||{}).textContent||"").includes("full spec body")})()' "$A")" 8
step "ok: create form made a todo card with P2 chip + body preview"

# ---- b: open the drawer, EDIT title, body, priority ------------------------
js_click_card "$A"
wait_js '(()=>{return !!document.querySelector(".drawer")})()' 8
# the event trail renders the create event (kind text is CSS-uppercased:
# match the DOM text, not the rendered case)
wait_js '(()=>{return [...document.querySelectorAll(".event-row .event-kind")].some(x=>(x.textContent||"").trim()==="created")})()' 8
step "ok: drawer opens with the event trail"

NEW_TITLE="$TITLE renamed"

# title edit: pencil -> input (the draft pre-fills the current title,
# so fill the FULL new title) -> save
js_click '.drawer-edit'
wait_js '(()=>{return !!document.querySelector(".drawer-edit-form .drawer-edit-input")})()' 8
ab fill '.drawer-edit-form .drawer-edit-input' "$NEW_TITLE" >/dev/null
js_click '.drawer-edit-form .drawer-save'
wait_text "$NEW_TITLE" 10
# the save's wire answer is a separate write - poll it, never a one-shot read
poll_http "$JOURNEY_BASE_URL/tasks?board=$BOARD" "$NEW_TITLE" 10 \
  || die "title save did not round-trip (GET /tasks)"
step "ok: title edit round-trips to the server"

# body edit: click the pre -> textarea -> save
EDITBODY="$BODY edited body"
js_click '.drawer-body'
wait_js '(()=>{return !!document.querySelector(".drawer-body-input")})()' 8
ab fill '.drawer-body-input' "$EDITBODY" >/dev/null
js_click '.drawer-body-actions .drawer-save'
wait_js '(()=>{const t=[...document.querySelectorAll(".card .card-preview")].some(x=>(x.textContent||"").includes("edited body"));return t})()' 10
poll_http "$JOURNEY_BASE_URL/tasks/$A?board=$BOARD" "edited body" 10 || die "body save did not round-trip"
step "ok: body edit round-trips to the server"

# priority edit: the drawer's listbox -> P3, chip + server agree
pick_listbox '.drawer-priority' "P3"
wait_js "$(printf '(()=>{const c=[...document.querySelectorAll(".card")].find(x=>x.dataset.id==="%s");if(!c)return false;return ((c.querySelector(".card-prio")||{}).textContent||"").trim()==="P3"})()' "$A")" 10
poll_http "$JOURNEY_BASE_URL/tasks/$A?board=$BOARD" '"priority":3' 10 || die "priority save did not round-trip"
step "ok: priority edit round-trips (P3 on the server)"

# ---- c: COMMENT + the event trail ------------------------------------------
ab fill '.comment-input' "the $TAG round-trip note" >/dev/null
js_click '.comment-send'
wait_text "the $TAG round-trip note" 10
poll_http "$JOURNEY_BASE_URL/tasks/$A?board=$BOARD" "round-trip note" 10 || die "comment did not reach GET /tasks/{id}"
# events: created + edited + comment kinds all render in the trail
wait_js '(()=>{const k=[...document.querySelectorAll(".event-row .event-kind")].map(x=>(x.textContent||"").trim());return k.includes("created")&&k.includes("edited")&&k.includes("comment")})()' 10
step "ok: comment posted, event trail renders created/edited/comment"

# ---- d: DELETE - the drawer's danger zone, card gone everywhere -------------
# drawer_close_dump <arm_ms> <confirm_ms>: one diagnosis block on stderr for a
# red at the drawer-close wait. The bare timeout named only "(last: false)":
# a confirm click that never landed, a confirm that disarmed, and a drawer
# that stayed all read the same. The arm -> confirm gap is load-bearing (the
# drawer's confirm disarms after 6000 ms), and a fresh GET of the row splits
# the wire from the paint (404 = the delete landed, 200 = it never left).
drawer_close_dump() {
  local arm_ms="$1" confirm_ms="$2" out
  printf '%s [journey] drawer-close diagnostics: arm->confirm gap %sms (disarm timer 6000ms)\n' \
    "$(date +%H:%M:%S)" "$((confirm_ms - arm_ms))" >&2
  printf '%s [journey]   .drawer: %s\n' "$(date +%H:%M:%S)" \
    "$(js_line '(()=>{const d=document.querySelector(".drawer");return d?("present class=["+(d.className||"")+"]"):"absent"})()')" >&2
  printf '%s [journey]   confirm strip: %s\n' "$(date +%H:%M:%S)" \
    "$(js_line '(()=>{const a=!!document.querySelector(".drawer-confirm-actions");const t=document.querySelector(".drawer-confirm-text");return "confirm-actions="+a+" confirm-text="+(t?("["+(t.textContent||"").trim()+"]"):"<absent>")})()')" >&2
  printf '%s [journey]   card %s still in the document: %s\n' "$(date +%H:%M:%S)" "$A" \
    "$(js_line "(()=>{return [...document.querySelectorAll('.card')].some(x=>x.dataset.id==='$A')})()")" >&2
  out=$(curl -s -w '\n%{http_code}' "${JOURNEY_BASE_URL}/tasks/${A}?board=${BOARD}" 2>&1)
  printf '%s [journey]   GET /tasks/%s?board=%s -> %s body: %s\n' "$(date +%H:%M:%S)" "$A" "$BOARD" \
    "$(printf '%s' "$out" | tail -1)" "$(printf '%s' "$out" | sed '$d' | tr -d '\r' | cut -c1-160)" >&2
  printf '%s [journey]   visible toast/notice: %s\n' "$(date +%H:%M:%S)" \
    "$(js_line '(()=>{const els=[...document.querySelectorAll(".notif-toast, .board-notice, [role=status]")];return els.map(e=>(e.textContent||"").trim()).filter(Boolean).join(" | ")||"<none>"})()')" >&2
  printf '%s [journey]   console record:\n' "$(date +%H:%M:%S)" >&2
  ab console 2>&1 | sed -n '1,40s/^/    /p' >&2
}

# card t_5a638160: the control no longer hides inside the body editor. It is
# a drawer-level button; the confirm strip NAMES the card (id + title) and its
# own button is the trigger. No undo exists, so the confirm is the safety.
wait_js "(()=>{return !!document.querySelector('.drawer-danger .drawer-delete')})()" 8 ||
  die "the drawer never shows its delete control"
step "ok: the drawer-level delete control renders without opening the body editor"
ARM_AT="$(date +%s%3N)"
js_click '.drawer-danger .drawer-delete' ||
  die "arm click missed: '$JS_CLICK_SEL' matched nothing in the document (the drawer never showed its delete control)"
wait_js "(()=>{const t=(document.querySelector('.drawer-confirm-text')||{}).textContent||'';return t.includes('$A')&&t.includes('$NEW_TITLE')})()" 5 ||
  die "the confirm does not name the card (want id $A and title $NEW_TITLE)"
step "ok: the confirm names the card ($A + its title)"
CONFIRM_AT="$(date +%s%3N)"
js_click '.drawer-confirm-actions .drawer-delete' ||
  die "confirm click missed: '$JS_CLICK_SEL' matched nothing in the document (the confirm strip was gone $((CONFIRM_AT - ARM_AT))ms after the arm click)"
if ! poll_js "(()=>{return !document.querySelector('.drawer')})()" 8; then
  drawer_close_dump "$ARM_AT" "$CONFIRM_AT"
  die "the drawer stayed open after the confirm click (the diagnostics block above names which side)"
fi
wait_js "(()=>{return ![...document.querySelectorAll('.card')].some(x=>x.dataset.id==='$A')})()" 8
# the DELETE is a write the server applies: poll its own answer, never a
# guessed second (card t_fdd12843)
code=""
_i=0
while [ "$_i" -lt 20 ]; do
  code=$(curl -s -o /dev/null -w '%{http_code}' "${JOURNEY_BASE_URL}/tasks/${A}?board=${BOARD}")
  [ "$code" = "404" ] && break
  sleep 0.5
  _i=$((_i + 1))
done
[ "$code" = "404" ] || die "deleted card still answers GET $code (task $A)"
step "ok: the confirmed delete removes the card (drawer closes, server 404s)"

assert_no_console_errors
A=""   # the delete already cleaned this run's card
step "100-kanban-crud GREEN"
