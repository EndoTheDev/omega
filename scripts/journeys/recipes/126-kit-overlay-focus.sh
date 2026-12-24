#!/bin/bash
# 126-kit-overlay-focus - the kit overlays' placement, box size, focus return and the
# health popover's toggle, measured in a real browser (card t_740771ac).
#
#   palette  Ctrl+K opens the command palette as the 420px panel hanging under the 35px
#            top bar, centred on the window: a dialog wrapper that centres EVERY surface
#            would stretch and shift it (measured [641,24,960,1056] before the fix).
#   asking   the board card delete confirm is a sized box centred on the window (height
#            fits its content, never a full-height column); Escape answers the no-change
#            choice, the card stays, and focus returns to the "delete card" button the
#            surface replaced while the window was up.
#   health   the health segment is the kit popover's own trigger: a real press opens the
#            panel, a second real press closes it (the outside-press race left it open
#            before), a third opens it again, and Escape closes it with focus back on the
#            segment.
#
# The node pins live in webui/test/kitoverlays.test.ts, statusbar-zones.test.ts and
# settingsconfig.test.ts; this recipe is the browser half. The seeded card is DELETEd
# on exit.
. "${JROOT:?run must export JROOT}/lib.sh"
# --- the pin: no line here may pipe a writer into an early-exit grep --------
_PIN_SHAPE='\|[[:space:]]*grep[[:space:]]+-[a-zA-Z]*q'
_PIN_SELF="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/$(basename "${BASH_SOURCE[0]}")"
_pin_hits="$(grep -vE '^[[:space:]]*#' "$_PIN_SELF" | grep -nE "$_PIN_SHAPE" || true)"
[ -z "$_pin_hits" ] \
	|| { printf '%s: pipes a writer into grep -q (SIGPIPE under pipefail): %s\n' "${_PIN_SELF##*/}" "$_pin_hits" >&2; exit 1; }

BTAG="j126"
TAG="$(date +%s%N | cut -c1-13)"
CARD=""
BOARD=""

cleanup() {
  [ -n "$CARD" ] || return 0
  if ! curl -s -X DELETE "${JOURNEY_BASE_URL}/tasks/${CARD}?board=${BOARD}" >/dev/null 2>&1; then
    curl -s -X PATCH "${JOURNEY_BASE_URL}/tasks/${CARD}?board=${BOARD}" \
      -H 'Content-Type: application/json' -d '{"status":"archived"}' >/dev/null || true
  fi
}
trap 'cleanup; journey_exit_cleanup' EXIT

# press_xy <x> <y> <left|right>: a real pointer press at the point
press_xy() {
  ab mouse move "$1" "$2" >/dev/null 2>&1
  sleep 0.15   # recipe-lint: allow fixed-sleep - input pacing: the real pointer
               # pipeline coalesces a move and a press that land in one task
  ab mouse down "$3" >/dev/null 2>&1 || ab mouse down >/dev/null 2>&1
  ab mouse up "$3" >/dev/null 2>&1 || ab mouse up >/dev/null 2>&1
}

# center_of <selector>: "x y" of the element's centre (empty when absent)
center_of() {
  local box
  box=$(jsq "(() => { const e=document.querySelector('$1'); if(!e) return ''; const r=e.getBoundingClientRect(); return Math.round(r.left+r.width/2)+' '+Math.round(r.top+r.height/2); })()" 2>&1 | tail -1 | tr -d '"\r')
  printf '%s' "$box"
}

# the lane's current board: the board page opens it and the seeded card lands on it
BOARD=$(curl -s "${JOURNEY_BASE_URL}/boards" | python3 -c '
import sys, json
try:
    sys.stdout.reconfigure(newline="\n")
except Exception:
    pass
boards = (json.load(sys.stdin) or {}).get("boards") or []
cur = next((b.get("name") for b in boards if b.get("current")), "")
print(cur or (boards[0].get("name") if boards else ""))
')
[ -n "$BOARD" ] || die "the lane answered no board: GET /boards: $(curl -s "${JOURNEY_BASE_URL}/boards" | head -c 200)"
TITLE="$BTAG overlay focus $TAG"
resp=$(curl -s -X POST "${JOURNEY_BASE_URL}/tasks?board=${BOARD}" -H 'Content-Type: application/json' \
  -d "{\"title\":\"$TITLE\",\"status\":\"todo\",\"assignee\":\"cody\"}")
CARD=$(printf '%s' "$resp" | tr -d '\r' | grep -oE 't_[0-9a-f]+' | head -1)
[ -n "$CARD" ] || die "POST /tasks?board=$BOARD answered no card id: $(printf '%s' "$resp" | head -c 200)"

open_app
ab open "${JOURNEY_BASE_URL}/board" >/dev/null 2>&1 || die "cannot open /board"
ab wait --load networkidle >/dev/null 2>&1 || true
wait_js "(() => [...document.querySelectorAll('.card')].some(c => c.dataset.id === '$CARD'))()" 20 \
  || die "the seeded card $CARD never rendered on board $BOARD (cards: $(jsq 'document.querySelectorAll(".card").length' 2>&1 | tr -d '"'))"
step "ok: board $BOARD shows the seeded card $CARD"

# --- beat 1: the command palette keeps its place and its width ----------------
ab press Control+k >/dev/null 2>&1 || die "could not press Ctrl+K"
wait_js '!!document.querySelector(".command-palette")' 10 || die "Ctrl+K opened no command palette"
geo=$(jsq '(() => { const p=document.querySelector(".command-palette"); const r=p.getBoundingClientRect(); const bar=document.querySelector(".menubar"); const bh=bar?Math.round(bar.getBoundingClientRect().height):35; return [Math.round(r.width), Math.round(r.height), Math.round(r.top), Math.round(r.left+r.width/2), bh, window.innerWidth].join(","); })()' 2>&1 | tail -1 | tr -d '"\r')
IFS=, read -r p_w p_h p_top p_cx p_bh p_vw <<<"$geo"
assert_eq "$p_w" "420" "the palette keeps its 420px width"
assert_eq "$p_top" "$p_bh" "the palette hangs under the top bar"
assert_eq "$((p_cx * 2 - p_vw))" "0" "the palette stays centred on the window"
if [ "$p_h" -gt 800 ]; then
  die "the palette stretched to a full-height column: height=${p_h}px (geo=${geo})"
fi
ab press Escape >/dev/null 2>&1
poll_js '!document.querySelector(".command-palette")' 5 || die "Escape never closed the command palette"
step "ok: the palette is 420x${p_h} under the ${p_top}px bar, centred"

# --- beat 2: the asking window is a sized centred box; Escape cancels ---------
cxy=$(center_of ".card[data-id=\"$CARD\"]")
[ -n "$cxy" ] || die "the seeded card has no box on the board"
press_xy $cxy left
wait_js '!!document.querySelector(".drawer")' 10 || die "clicking the card opened no detail drawer"
dxy=$(center_of ".drawer-delete")
[ -n "$dxy" ] || die "the drawer carries no delete button"
press_xy $dxy left
wait_js '!!document.querySelector("[role=alertdialog]")' 10 || die "the delete button opened no asking window"
box=$(jsq '(() => { const d=document.querySelector("[role=alertdialog]"); const r=d.getBoundingClientRect(); return [Math.round(r.width), Math.round(r.height), Math.round(r.left+r.width/2), Math.round(r.top+r.height/2), window.innerWidth, window.innerHeight, d.contains(document.activeElement)?1:0, (d.textContent||"").includes("'"$CARD"'")?1:0].join(","); })()' 2>&1 | tail -1 | tr -d '"\r')
IFS=, read -r a_w a_h a_cx a_cy a_vw a_vh a_focus a_names <<<"$box"
if [ "$a_h" -gt 300 ]; then
  die "the asking window stretched past its content: height=${a_h}px (box=${box})"
fi
if [ "$a_h" -lt 40 ]; then
  die "the asking window collapsed: height=${a_h}px (box=${box})"
fi
assert_eq "$((a_cx * 2 - a_vw))" "0" "the asking window is centred on the window (x)"
assert_eq "$((a_cy * 2 - a_vh))" "0" "the asking window is centred on the window (y)"
assert_eq "$a_focus" "1" "focus starts inside the asking window"
assert_eq "$a_names" "1" "the asking window names the card it would delete"
ab press Escape >/dev/null 2>&1
poll_js '!document.querySelector("[role=alertdialog]")' 5 || die "Escape never closed the asking window"
poll_js '(() => { const a=document.activeElement; return !!a && a.classList.contains("drawer-delete"); })()' 5 \
  || die "focus never returned to the drawer's delete button (active: $(jsq 'document.activeElement ? document.activeElement.tagName + "." + (document.activeElement.className || "") : "null"' 2>&1 | tr -d '"\r'))"
wait_js '!document.querySelector(".drawer-delete.armed")' 5 || true
card_body=$(curl -s "${JOURNEY_BASE_URL}/tasks/${CARD}?board=${BOARD}")
grep -F "\"id\":\"$CARD\"" <<<"$card_body" >/dev/null || die "Escape deleted the card: GET /tasks/$CARD answered $(printf '%s' "$card_body" | head -c 160)"
step "ok: the asking window is ${a_w}x${a_h} centred; Escape cancelled and focus returned to delete card"

# --- beat 3: the health segment toggles through the kit trigger ---------------
hxy=$(center_of ".statusbar .seg.seg-btn.health")
[ -n "$hxy" ] || die "the status bar carries no health segment"
press_xy $hxy left
wait_js '!!document.querySelector(".health-pop")' 10 || die "the first press opened no health panel"
first=$(jsq '(() => { const p=document.querySelector(".health-pop"); const r=p.getBoundingClientRect(); const b=document.querySelector(".statusbar .seg.seg-btn.health"); const inside=r.left>=0 && r.top>=0 && r.right<=document.documentElement.clientWidth && r.bottom<=document.documentElement.clientHeight; return (inside?1:0)+","+b.getAttribute("aria-expanded"); })()' 2>&1 | tail -1 | tr -d '"\r')
assert_eq "$first" "1,true" "the health panel opens inside the window, the segment says expanded"
press_xy $hxy left
poll_js '!document.querySelector(".health-pop")' 5 \
  || die "the second press on the health segment left its panel open (the outside-press race): aria-expanded=$(jsq 'document.querySelector(".statusbar .seg.seg-btn.health").getAttribute("aria-expanded")' 2>&1 | tr -d '"\r')"
state=$(jsq 'document.querySelector(".statusbar .seg.seg-btn.health").getAttribute("aria-expanded")' 2>&1 | tr -d '"\r')
assert_eq "$state" "false" "the second press closes the panel and the segment says collapsed"
press_xy $hxy left
wait_js '!!document.querySelector(".health-pop")' 10 || die "the third press opened no health panel"
ab press Escape >/dev/null 2>&1
poll_js '!document.querySelector(".health-pop")' 5 || die "Escape never closed the health panel"
poll_js '(() => { const a=document.activeElement; return !!a && a.classList.contains("health"); })()' 5 \
  || die "Escape never returned focus to the health segment"
step "ok: the health segment toggles its kit popover with real presses"

assert_no_console_errors
step "done: palette geometry, asking window box + focus return, health toggle"
