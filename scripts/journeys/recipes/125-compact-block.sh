#!/bin/bash
# 125-compact-block - a compact is ONE block in the chat (Endo ruling 2026-12-12): named
# compress, opened by the start notice, settled by the result - never a loose text row.
#
# The chat here is a fresh throwaway session with nothing to fold, so the server answers
# "Skipped: too little to compact". Beats:
#   1. typing /compact and pressing Enter shows EXACTLY ONE .compact-block in the chat;
#   2. the block carries the server's skip text (the tool-face row, error-tinted);
#   3. no .compact-line row exists anywhere - the loose rows were deleted;
#   4. the block survives a beat: the check is the block's presence, so it fails when the
#      block disappears (a selector that only matched the words would pass on a loose row).
# No model needed: a skip never reaches the summarizer.
. "${JROOT:?run must export JROOT}/lib.sh"

SID=$(new_journey_session compactblock | tail -1)
TAG=$(journey_tag)
label_journey_session "$SID" "(journey) compact-block $TAG"

open_app
open_journey_row "(journey) compact-block $TAG"
wait_js '!!document.querySelector(".composer-input")' 20 \
  || die "the composer never rendered in the journey pane"

# focus the composer's editor directly (a placeholder lookup is a race: the pane mounts
# before the editor takes its seat, and a keyboard type with no focus goes nowhere)
js '(()=>{const e=document.querySelector(".composer-input");if(!e)return 0;e.focus();return 1})()' >/dev/null
ab keyboard type "/compact"
wait_js '(()=>{const e=document.querySelector(".composer-input");return !!e&&((e.innerText||e.textContent||"").includes("/compact"))})()' 10 \
  || die "the typed /compact never landed in the composer draft"
# the slash palette opens on the token; Escape closes it and keeps the draft, so Enter
# below is the composer's send. The palette owns Enter while it has a row (it completes
# the command), so the loop presses Enter until the draft is actually consumed - the
# same two keypresses a human makes.
ab press Escape
sent=0
for _ in 1 2 3 4; do
  ab press Enter
  sleep 0.5
  draft=$(jsq '(()=>{const e=document.querySelector(".composer-input");return (e.innerText||e.textContent||"").trim()})()' | tr -d '"')
  [ -z "$draft" ] && sent=1 && break
done
[ "$sent" = "1" ] || die "the composer never consumed the /compact draft (still: $(jsq '(()=>{const e=document.querySelector(".composer-input");return (e.innerText||e.textContent||"").slice(0,40)})()'))"
step "sent /compact in a short chat"

# --- BEAT 1: exactly one compact block, no loose row ------------------------
wait_js 'document.querySelectorAll(".compact-block").length === 1' 30 \
  || die "no compact block in the chat (blocks=$(jsq 'document.querySelectorAll(".compact-block").length') rows=$(jsq 'document.querySelectorAll(".compact-line").length'))"
step "ok: the chat shows exactly one compact block"

loose=$(jsq 'document.querySelectorAll(".compact-line").length' | tr -d '"')
assert_eq "$loose" "0" "no loose compact text row survives - the block is the surface"

# --- BEAT 2: the block carries the server's skip text ----------------------
wait_js '(()=>{const b=document.querySelector(".compact-block");return !!b&&/Skipped:/.test(b.textContent||"")})()' 20 \
  || die "the block does not carry the skip text (text=$(jsq '(document.querySelector(".compact-block")||{}).textContent'))"
state=$(jsq '(document.querySelector(".compact-block")||{dataset:{}}).dataset.compactState' | tr -d '"')
assert_eq "$state" "skipped" "the block shows the skip state it was told"
name=$(jsq '(()=>{const b=document.querySelector(".compact-block");const n=b?b.querySelector(".tool-name"):null;return n?n.textContent.trim():""})()' | tr -d '"')
assert_eq "$name" "compress" "the block is named compress, like a tool call"
step "ok: the block reads the server's skip line"

# --- BEAT 3: it stays one block (the presence is the assertion) ------------
sleep 1
still=$(jsq 'document.querySelectorAll(".compact-block").length' | tr -d '"')
assert_eq "$still" "1" "the compact block is still there - it is the chat's record of the compact"
