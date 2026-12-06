#!/bin/bash
# 124-viewer-beside - previews open BESIDE the chat (the viewer's seat rule). A
# transcript image click hands the attachment to the viewer opener; the opener
# SPLITS a pane in next to the chat that asked, and a second preview STACKS a
# tab in that same pane. Beats:
#   1. clicking a transcript image opens a viewer pane: an <img> whose src is
#      the attachment's data URL, fitted in the pane;
#   2. the seat is ADJACENT to the chat pane - a row split of exactly those two
#      panes, the chat keeping its transcript tab;
#   3. a second image stacks a SECOND tab in that same pane (one viewer pane per
#      chat pane), the newest tab active and named for its image;
#   4. a click on the image toggles actual size and back;
#   5. the old blank-window path is gone: window.open is never called.
# The image kind's geometry and identity are pinned in webui/test/dockviewer.test.ts;
# this recipe is the browser half.
. "${JROOT:?run must export JROOT}/lib.sh"

# a 1x1 PNG - the smallest honest attachment
PNG_B64='iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=='

SID=$(new_journey_session viewerbeside | tail -1)
TAG=$(journey_tag)
label_journey_session "$SID" "(journey) viewer-beside $TAG"

# seed the user turn with two attachments (the run's own provider answer is irrelevant:
# the user row is what the transcript restores)
seed=$(printf '{"session_id":"%s","messages":[{"role":"user","content":"look at these","images":[{"media_type":"image/png","base64":"%s"},{"media_type":"image/png","base64":"%s"}]}]}' \
  "$SID" "$PNG_B64" "$PNG_B64")
curl -s -X POST "${JOURNEY_BASE_URL}/chat" -H 'Content-Type: application/json' -d "$seed" >/dev/null

open_app
# the blank-window path is what this recipe kills: count any window.open from here on
js '(window.__omegaOpens=0, (()=>{const o=window.open;window.open=function(){window.__omegaOpens++;return null;}})(), 1)' >/dev/null 2>&1

open_journey_row "(journey) viewer-beside $TAG"
wait_js 'document.querySelectorAll(".msg-image").length >= 2' 20
step "ok: the transcript rendered two attachment images"

chat_pane=$(jsq '(()=>{const img=document.querySelector(".msg-image");const p=img?img.closest("[data-pane-id]"):null;return p?p.dataset.paneId:""})()' | tr -d '"')
[ -n "$chat_pane" ] || die "the transcript images sit in no pane"

# --- BEAT 1+2: a click opens the viewer BESIDE the chat --------------------
js '(()=>{const img=document.querySelector(".msg-image");if(!img)return 0;img.click();return 1})()' >/dev/null
wait_js '!!document.querySelector(".viewer-attimg img")' 15
step "ok: the image opened a viewer tab"

seat=$(jsq '(()=>{const v=document.querySelector(".viewer-attimg");const p=v?v.closest("[data-pane-id]"):null;if(!p)return "";const par=p.parentElement;const row=par&&par.classList.contains("dock-split")&&par.classList.contains("row");const panes=par?[...par.children].filter(c=>c.dataset&&c.dataset.paneId).length:0;return [p.dataset.paneId,row?1:0,panes].join(",")})()' | tr -d '"')
IFS=, read -r seat_pane seat_row seat_panes <<<"$seat"
[ -n "${seat_pane:-}" ] || die "the viewer rendered in no pane"
assert_ne "$seat_pane" "$chat_pane" "the viewer opened in its OWN pane, not the chat's tabs"
assert_eq "$seat_row" "1" "the seat is a ROW split (beside, not under)"
assert_eq "$seat_panes" "2" "exactly the chat and its viewer pane"

adjacent=$(jsq "(()=>{const chat=document.querySelector('.dock-pane[data-pane-id=\"$chat_pane\"]');const p=document.querySelector('.viewer-attimg');const vp=p?p.closest('.dock-pane'):null;if(!chat||!vp)return 0;if(chat.parentElement!==vp.parentElement)return 0;const panes=[...vp.parentElement.children].filter(c=>c.dataset&&c.dataset.paneId);return panes.length===2?1:0})()" | tr -d '"')
assert_eq "$adjacent" "1" "the viewer pane is ADJACENT to the opening chat pane"

src=$(jsq '(()=>{const i=document.querySelector(".viewer-attimg img");return i?(i.getAttribute("src")||"").slice(0,15):""})()' | tr -d '"')
assert_eq "$src" "data:image/png;" "the viewer paints the attachment's own data URL"

still=$(jsq "(()=>{const c=document.querySelector('.dock-pane[data-pane-id=\"$chat_pane\"]');return c&&c.querySelectorAll('.msg-image').length>=2?1:0})()" | tr -d '"')
assert_eq "$still" "1" "the chat pane kept its transcript"

# --- BEAT 3: a second image STACKS a tab in that same pane -----------------
js '(()=>{const imgs=[...document.querySelectorAll(".msg-image")];if(imgs.length<2)return 0;imgs[1].click();return 1})()' >/dev/null
wait_js "(()=>{const p=document.querySelector('.dock-pane[data-pane-id=\"$seat_pane\"]');return !!(p&&p.querySelectorAll('.dock-tab').length>=2)})()" 15
stacked=$(jsq "(()=>{const p=document.querySelector('.dock-pane[data-pane-id=\"$seat_pane\"]');if(!p)return '';const titles=[...p.querySelectorAll('.dock-tab')].map(t=>(t.getAttribute('title')||t.textContent||'').trim());return titles.join('|')})()" | tr -d '"')
assert_eq "$stacked" "attached image 1|attached image 2" "the second preview is a TAB named for its image"
pane_count=$(jsq 'document.querySelectorAll(".dock-pane").length' | tr -d '"')
step "ok: two stacked image tabs in one viewer pane (${pane_count} panes total)"

# --- BEAT 4: click toggles actual size ------------------------------------
js '(()=>{const w=document.querySelector(".viewer-attimg");if(!w)return 0;w.click();return 1})()' >/dev/null
wait_js '!!document.querySelector(".viewer-attimg.actual")' 10
js '(()=>{const w=document.querySelector(".viewer-attimg.actual");if(!w)return 0;w.click();return 1})()' >/dev/null
wait_js '!document.querySelector(".viewer-attimg.actual")' 10
step "ok: a click toggles actual size and back"

# --- BEAT 5: no blank window ever opened ----------------------------------
opens=$(jsq 'window.__omegaOpens' | tr -d '"')
assert_eq "$opens" "0" "no window.open fired - images go through the viewer"

assert_no_console_errors
step "done: previews open beside the chat, tabs stack, images ride the viewer"
