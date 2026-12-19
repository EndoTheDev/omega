#!/bin/bash
# 111-socket-push - the push channel's webui half (card t_896cf5a8).
#
# Two customer-visible shapes, both only the browser can witness:
#
#   1. NOTHING POLLS. The shell used to fetch /health every 30s,
#      /sessions every 2s, /ui/canvas every 15s and
#      /notifications+/verdicts every 15s and 5s. Instrument fetch on
#      the live page and hold still for 17s: a single polling fetch is
#      a red. (Longer than every deleted cadence, so the 15s pair is
#      inside the window.) The websocket itself is not a fetch, so the
#      push traffic cannot mask a poller.
#
#   2. DROP -> RECONNECT -> REFETCH. The server buffers and replays
#      NOTHING: with the tab offline a session row appears on the
#      server (nothing can reach the page), and once the network comes
#      back the RECONNECT's catch-up refetches /sessions and the row
#      shows up. The fetch log is the witness that the catch-up did it -
#      no poller exists to do it (shape 1 proves that on the same page).
#
# No model needed: the "new row" is a REST session create, not a run.
. "${JROOT:?run must export JROOT}/lib.sh"
# CHAINED to the ONE exit path: this recipe cuts the tab's network on purpose,
# so the exit must still put it back online and clear the client state a later
# journey would inherit (journey_exit_cleanup = clean room + residue).
trap journey_exit_cleanup EXIT

open_app
step "ok: app open"

# --- 1: nothing polls beside the socket ----------------------------------
# THE BOOT BOUNDARY (card t_a071ee45): wait for the shell's OWN boot-settled
# marker before installing the recorder. `open_app`'s networkidle is NOT a
# boot boundary - it returns during hydration, while the app's boot reads
# are still waiting to be issued, and the quiet gap in between is unbounded
# on a loaded host (measured 1.5s at 8x CPU throttle, 2.3s on the review's
# run). Three nightlies red'd this recipe by installing the recorder inside
# that gap: the boot pair /notifications + /verdicts then landed after the
# install and the window graded a legitimate boot read as a poller
# (43807490891, 43845134289, 43908179838). app.vue sets the marker only
# after its boot reads RESOLVE (Promise.allSettled over the health,
# sessions, canvas, settings+models group and the notifications store's
# own boot pair), so "the marker is up" is the state, not a guess.
wait_js 'document.documentElement.dataset.omegaBooted==="1"' 30
step "ok: the page's boot reads settled (omegaBooted marker)"

# the chats list shows the agents first: open the default agent's group so its
# chat rows render below it (the catch-up refetch lands its new row there)
expand_default_agent 20
step "ok: the default agent's chats are open in the list"

rec=$(jsq '(()=>{window.__fetchLog=[];const of=window.fetch.bind(window);window.fetch=(...a)=>{try{const u=a[0]&&a[0].url?a[0].url:String(a[0]);window.__fetchLog.push(u)}catch{};return of(...a)};return 1})()' 2>&1 | tail -1 | tr -d '"\r')
assert_eq "$rec" "1" "fetch recorder installed on the live page"

# The marker is the shell's claim about reads IT issued; the recorder a
# moment later is a second, independent witness. So the window still opens
# only once the recorded log has been UNCHANGED across two consecutive 0.5s
# samples - a full 1s of quiet - bounded at 8 samples (4s). That is the
# belt to the marker's braces: a late pane-mount read (the terminal pane's
# `/terminal/sessions`) landing between the two is excluded by the same
# signal. Nothing in the shell polls the tracked routes (the pollers died
# with t_896cf5a8; only a spinner tick and a verdict card's local ticker
# use setInterval), and a real poller cannot hide in the grace either:
# its cadence is seconds and the window that follows is 17s.
_i=0
_prev=-1
_quiet=0
while [ "$_i" -lt 8 ]; do
  _len=$(jsq '(()=>{return (window.__fetchLog||[]).length})()' 2>&1 | tail -1 | tr -d '"\r')
  case "$_len" in ''|*[!0-9]*) die "fetch log length is garbage: $_len" ;; esac
  if [ "$_len" = "$_prev" ]; then
    _quiet=$((_quiet + 1))
    if [ "$_quiet" -ge 2 ]; then break; fi   # two unchanged 0.5s samples = 1s quiet
  else
    _quiet=0
    _prev=$_len
  fi
  sleep 0.5
  _i=$((_i + 1))
done
# name what the boot tail was (kept for the die below), then open the window
jsq '(()=>{window.__bootTail=(window.__fetchLog||[]).slice();window.__fetchLog=[];return 1})()' >/dev/null 2>&1
step "boot reads quiet (${_i} x 0.5s, ${_quiet} unchanged samples) - the poller window opens now"

step "watching 17s for a poller fetch (every deleted cadence is inside this window)"
# THE WINDOW IS WATCHED, NOT SLEPT THROUGH (card t_fdd12843). An absence claim
# needs a duration - a 15s poller cannot be disproved in less than 15s - so the
# window stays, but every 0.5s sample is graded: a poller reds at its FIRST
# repeat with the URLs named, instead of surfacing as a post-sleep count. The
# URLs are the evidence: a poller repeats a route, a boot read does not.
watch_absent \
  '(()=>{const re=/\/(sessions|health|ui\/canvas|notifications|verdicts)(\?|$)/;const hits=(window.__fetchLog||[]).filter(u=>re.test(u));return hits.length>0})()' \
  17 \
  "a polling fetch (health/sessions/canvas/notifications/verdicts)" \
  '(()=>{const re=/\/(sessions|health|ui\/canvas|notifications|verdicts)(\?|$)/;const hits=(window.__fetchLog||[]).filter(u=>re.test(u));return hits.join(",")+" | boot tail (excluded): "+((window.__bootTail||[]).join(",")||"none")})()'
step "ok: no polling fetch in 17s (health/sessions/canvas/notifications/verdicts)"

# the socket is actually alive: the health topic pushes every 5s, so the
# health popover's uptime row climbs without a single fetch. Uptime is the
# server's, so a still page that shows a moving number is a pushed fact.
# card t_be30543a: the bar's version segment no longer repeats the uptime -
# the popover row is the ONLY place it renders, so the probe opens the
# popover and reads it there. The click is local state (the popover renders
# the already-pushed health frame), not a fetch: the poller assertion above
# still covers the whole window.
jsq 'document.querySelector(".statusbar .seg.seg-btn.health").click()' >/dev/null 2>&1
wait_js '!!document.querySelector(".health-pop .hp-row")' 10 \
  || die "the health popover never opened (the pushed-frame probe has nothing to read)"
read_up() {
  jsq '(()=>{const p=document.querySelector(".health-pop");if(!p)return "";const row=[...p.querySelectorAll(".hp-row")].find(r=>(r.querySelector(".hp-key").textContent||"").trim()==="uptime");return row?(row.querySelector(".hp-val").textContent||"").trim():""})()' 2>&1 | tail -1 | tr -d '"'
}
up1=$(read_up)
[ -n "$up1" ] || die "the health popover renders no uptime row (the pushed-frame probe has nothing to read)"
# the row's voice drops the seconds above the hour mark ("2m 05s" below 1h,
# "1h 02m" above it), so a fixed 6s window can only see a change 1 minute in
# 10 on a lane that has been up past the hour - poll instead, bounded by the
# slowest honest change (the next minute boundary). Reading the DOM is not a
# fetch: the poller assertion above still covers the window.
up2="$up1"
_i=0
while [ "$up2" = "$up1" ] && [ "$_i" -lt 70 ]; do
  sleep 1
  up2=$(read_up)
  _i=$((_i + 1))
done
assert_ne "$up1" "$up2" "the health popover's uptime advanced from PUSHED frames only"
jsq 'document.querySelector(".statusbar .seg.seg-btn.health").click()' >/dev/null 2>&1
wait_js '!document.querySelector(".health-pop")' 10 \
  || die "the health popover never closed after the uptime probe"
step "ok: pushed health keeps the popover uptime live with zero fetches"

# --- 2: drop -> reconnect -> refetched pane -------------------------------
mark=$(jsq '(()=>{window.__fetchMark=(window.__fetchLog||[]).length;return window.__fetchMark})()' 2>&1 | tail -1 | tr -d '"\r')
case "$mark" in ''|*[!0-9]*) die "fetch log mark is garbage: $mark" ;; esac

ab set offline on >/dev/null 2>&1 || die "cannot put the tab offline"
online=$(jsq 'navigator.onLine' 2>&1 | tail -1 | tr -d '"\r')
assert_eq "$online" "false" "the tab is offline (the socket is cut)"

# a half-open socket never fires `close`: the client's quiet-wire check
# cuts it once 15s have passed with no frame (the health topic beats
# every 5s), and the backoff ladder starts. That budget is a deadline
# from the LAST FRAME, so the cut lands inside this hold: 18s offline
# plus the seed's 3s sleep puts ~21s of dark wire behind the cut, which
# is the margin the journey needs (card t_71f28526 pinned the deadline -
# a full-budget re-arm stretched the discovery window to 30s and the
# socket outlived the outage, reviving with the network instead of
# reconnecting, so the catch-up never ran).
# There is nothing to poll on: the cut is invisible in the DOM and the close
# EVENT is deferred to network-restore under CDP offline emulation, so the
# deadline can only be spanned in real seconds (card t_71f28526 measured it).
step "holding offline 18s (the quiet-wire budget)"
sleep 18   # recipe-lint: allow fixed-sleep - the quiet-wire budget IS 15 real seconds of silence: the client's cut lands at 15-16s and neither the DOM nor the socket reports it (t_71f28526)

# a NEW session row appears on the server while nothing can reach the page
SID=$(new_journey_session socket-push | tail -1)
TAG=$(journey_tag)
LABEL="(journey) socket-push $TAG"
label_journey_session "$SID" "$LABEL"
step "seeded $SID offline"

# nothing pushed, nothing replayed: the row cannot be on the page - watched
# across a 3s window rather than slept through, so a page that DID receive it
# reds at the first sample that sees it
watch_absent \
  "(()=>[...document.querySelectorAll('.agentchat-chat')].some(x=>(x.innerText||'').includes('socket-push $TAG')))()" \
  3 \
  "the seeded row appearing on the page while the socket is down (no replay, no poller)" \
  "(()=>[...document.querySelectorAll('.agentchat-chat')].map(x=>(x.innerText||'').trim()).join(' / '))()"
step "ok: the new row is NOT on the page while the socket is down (no replay, no poller)"

# back online: the ladder reconnects and CATCHES UP through the GET
# routes - the pane refetches and the row appears, no reload
ab set offline off >/dev/null 2>&1 || die "cannot put the tab back online"
poll_js "(()=>[...document.querySelectorAll('.agentchat-chat')].some(x=>(x.innerText||'').includes('socket-push $TAG')))()" 45 \
  || die "the row never appeared after reconnect - the catch-up refetch is dead"
step "ok: the row appeared on the RECONNECT's catch-up (no reload)"

# the catch-up's own receipt: the fetch log grew by the reconnect reads
# (/health is the first thing a reconnect does), and the sessions list
# rode along. A page that never reconnected could not have them.
caught=$(jsq "(()=>{const log=(window.__fetchLog||[]).slice(Number(window.__fetchMark)||0);return log.some(u=>/\\/health/.test(u))&&log.some(u=>/\\/sessions/.test(u))?1:0})()" 2>&1 | tail -1 | tr -d '"\r')
assert_eq "$caught" "1" "the reconnect ran GET /health then refetched /sessions"

assert_no_console_errors
step "green: no pollers, drop -> reconnect -> refetched pane"
