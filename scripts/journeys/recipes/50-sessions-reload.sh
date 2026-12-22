#!/bin/bash
# 50-sessions-reload - the sidebar state journey: the pinned marker survives a
# reload, the chat row renders under its agent, and search narrows as you type
# (the FTS5 semantics tripwire). The sidebar is the merged agents-and-chats
# list: the default agent's row opens to its chats.
. "${JROOT:?run must export JROOT}/lib.sh"

SID=$(new_journey_session sessions | tail -1)
TAG=$(journey_tag)
label_journey_session "$SID" "(journey) sessions-reload $TAG"

# the merged list shows the agents first: expand the default agent's row so its
# chats render below it
open_app
expand_default_agent 20
open_journey_row "(journey) sessions-reload $TAG"
step "ok: opened journey session"

# seed one exchange so the row has real traffic under it
send_journey_message "$SID" "meta seed - reply with one word"

# the chat row renders under its agent with the journey's own title
shown=$(poll_js_value "(()=>{const r=document.querySelector('.agentchat-chat[data-session=\"$SID\"] .agentchat-chat-title'); return r && (r.textContent||'').includes('sessions-reload $TAG') ? 1 : 0;})()" -eq 1)
assert_eq "$shown" "1" "the seeded chat renders under its agent with its title"

# pin it: rest the mouse on the journey row first (the dot turns into the star and
# the archive icon shows), then click the row's own pin control - the predicate
# CLICKS, so it is polled as an event and breaks on its first 1; the budget is the
# poll floor's, never an iteration count
box=$(jsq '(()=>{const rows=[...document.querySelectorAll(".agentchat-chat")];const r=rows.find(x=>(x.innerText||"").includes("(journey) sessions-reload"));if(!r)return "";const b=r.getBoundingClientRect();return `${Math.round(b.left+b.width/2)} ${Math.round(b.top+b.height/2)}`})()' 2>&1 | tail -1 | tr -d '"\r')
[ -n "$box" ] || die "the journey chat row was not found to hover"
ab mouse move $box >/dev/null 2>&1
star_shown=$(poll_js_value '(()=>{const rows=[...document.querySelectorAll(".agentchat-chat")];const r=rows.find(x=>(x.innerText||"").includes("(journey) sessions-reload"));if(!r)return 0;const s=r.querySelector(".agentchat-glyph-star");return s && getComputedStyle(s).opacity === "1" ? 1 : 0})()' -eq 1)
assert_eq "$star_shown" "1" "resting the mouse on the row shows the pin star"
pinned_now=$(poll_js_value '(()=>{const rows = Array.from(document.querySelectorAll(".agentchat-chat")); const r = rows.find(x => (x.innerText || "").includes("(journey) sessions-reload")); if (!r) return 0; const b = r.querySelector("button.agentchat-pin"); if (!b) return 0; const al = b.getAttribute("aria-label") || ""; b.click(); return al.includes("Pin") ? 1 : 0;})()' -eq 1)
assert_eq "$pinned_now" "1" "row pin affordance available and clicked"

# The click's flip is optimistic (togglePin rolls back on throw), so the DOM
# answers before the PATCH lands. Wait on the SERVER holding the pin: a reload
# issued against an in-flight write comes back with the row unpinned.
# GET /sessions is one compact JSON array, so id and pinned sit in one object.
poll_http "$JOURNEY_BASE_URL/sessions" "\"id\":\"$SID\"[^}]*\"pinned\":true" 10 \
  || die "pin never persisted: GET /sessions never showed $SID pinned"

# reload: the pin survives. The row now stands in the top Pinned group (a
# pinned chat leaves its agent's group), so read the row's pin mark there.
open_app
in_pinned=$(poll_js_value "(()=>{const r=document.querySelector('.agentchat-pinned .agentchat-chat[data-session=\"$SID\"]'); if(!r) return 0; const b=r.querySelector('button.agentchat-pin'); return b && b.classList.contains('pinned') ? 1 : 0;})()" -eq 1)
assert_eq "$in_pinned" "1" "pin survives reload (the journey chat row stands pinned in the Pinned group)"

# search narrows as you type: the unique token filters the list down to ours -
# but narrowing needs a NON-match to lose. A virgin lane (the nightly CI lane is
# one: fresh db) holds only this journey's session, and "1 row narrowed to 1
# row" is no narrowing. Seed a control row the token must NOT match; cleanup
# deletes it like any journey session, and a reload pulls it into the sidebar.
CTRL=$(new_journey_session search-control | tail -1)
label_journey_session "$CTRL" "(journey) search-control"
open_app
expand_default_agent 20
rows=$(poll_js_value '(()=>{const lis=Array.from(document.querySelectorAll(".agentchat-chat")); return lis.filter(li=>li.getClientRects().length>0).length;})()' -ge 2)
[ "${rows:-0}" -ge 2 ] 2>/dev/null || die "control row missing from the sidebar (rows=$rows)"

# the search seat rides the band of the merged list; the search input is a hard
# contract of the list, so an absent input reds here instead of skipping the pin
wait_js '!!document.querySelector("input[placeholder=\"Search chats\"]")' 10 \
  || die "the merged list carries no Search chats input"
before=$rows
ab type 'input[placeholder="Search chats"]' "sessions-reload $TAG" >/dev/null
# the filter's effect IS the observable: poll for the visible row count to drop
poll_js "(()=>{const lis=Array.from(document.querySelectorAll('.agentchat-chat')).filter(li=>li.getClientRects().length>0);return lis.length<$before})()" 10 \
  || die "the search never narrowed the list (rows before=$before)"
vis=$(jsq '(()=>{const lis=Array.from(document.querySelectorAll(".agentchat-chat")); return lis.filter(li=>li.getClientRects().length>0).length;})()' 2>&1)
[ "${vis:-0}" -lt "$before" ] 2>/dev/null || die "search did not narrow: rows before=$before after=$vis"
ours=$(jsq '(()=>{const lis=Array.from(document.querySelectorAll(".agentchat-chat")); const vis = lis.filter(li => li.getClientRects().length > 0); return vis.some(x => (x.innerText || "").includes("(journey) sessions-reload"))?1:0;})()' 2>&1)
assert_eq "$ours" "1" "search keeps the matching row"
step "ok: search narrows as you type ($before -> $vis rows)"

assert_no_console_errors
