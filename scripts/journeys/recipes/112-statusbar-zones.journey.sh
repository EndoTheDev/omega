#!/bin/bash
# 112-statusbar-zones - the status bar's two zones (card t_8fd38f88).
# Endo's ruling (2026-11-10, settings-tier2 round 1/2): the bar is VSCode's
# arrangement - LEFT is work context (the workdir selector, which left the
# composer), RIGHT is live metrics + the build. No model segment, no
# session label. The CLICKABLE SET IS CLOSED: workdir, health, pending.
# Narrow screens collapse to the health dot + the workdir.
#
#   zones    - two children: .zone.left leads with the HEALTH segment, then
#              the picker (.ws-btn); .zone.right hosts the metrics in ENDO'S
#              ORDER (card t_32eb3d4c, revised by card t_816c1d78): the one
#              CONTEXT piece (used of window, its fill and percent), cache,
#              tok/s, messages, ch/s, the bundle - and the version LAST. Spent
#              no longer paints on the bar: it rides the context piece's hover
#              with the chat's call count. The composer renders NO .ws-btn.
#   closed   - the bar's only <button>s are health + (when live) pending;
#              every metric segment stays a span. Buttons INSIDE the open
#              panel are panel content, never bar segments.
#   metrics  - every METRIC segment renders a kit glyph (ui/Icon.vue) beside its
#              figure; the label WORD is gone from the bar and lives as the
#              segment's title AND aria-label, the same string in both (card
#              t_90722d9a, ruling 2026-11-30 "icons replace text + text on hover").
#   picker   - clicking the bar's chip opens the SAME .ws-pop directory
#              browser (the component's class law survived the move).
#   conns    - the health segment IS the connection control (card t_3cd02fe3):
#              the dot plus the connected instance's name, and the panel leads
#              with the connection list - the current row marked, the saved
#              rows above the facts, no add form, no remove, no reconnect.
#   health   - the dot opens .health-pop: server reachable, provider,
#              database, uptime and last error rows. provider/database/
#              last error are OPTIONAL by wire law (card t_0b52537a, after
#              701ce273 sourced them): each row renders a real value when
#              /health carries the fact and "not reported" when it does
#              not - the probe accepts either, and the "no source" note
#              must render exactly when at least one row is unsourced.
#   dots     - every connection row carries a state dot fed by ONE batch read
#              of the health body (/instances/status): the origin wears what
#              its OWN health body says, red for a dead port, a hollow ring for
#              a dead port the operator added anyway (unverified). The state
#              WORD rides the row's accessible name - never colour alone. The
#              origin is the state law, not a constant: warning when the body
#              SOURCES provider.reachable === false or database.healthy ===
#              false, healthy otherwise (an absent fact is unknown, never
#              degraded) - the zero-provider CI/nightly lane exercises the
#              orange branch on every run, a reachable provider the green one,
#              and webui/test/instancesstatus.test.ts pins the mapping.
#   narrow   - at 700px: every .hide-sm segment is gone, the health DOT and
#              the workdir chip are still there. At 340px the dot is alone
#              and the open panel is a bar-wide sheet inside the viewport.
#
# No model needed: the bar is chrome, the picker is a filesystem listing and
# the popover reads the health frame the socket already pushes.
. "${JROOT:?run must export JROOT}/lib.sh"

# --- the dots' witnesses (card t_0d90c69a) -----------------------------------
# The panel lists the saved rows and probes them on open. Seed two throwaway
# rows BEFORE the page loads - a dead port, and a dead port added anyway - then
# PUT the lane's own list back in the EXIT trap. No model, no provider: the
# dead port must be free on the lane, and 1/2 are the ports 121 already uses.
DOT_TAG=$(date +%H%M%S)
DOT_DEAD_NAME="jrn-dead-$DOT_TAG"
DOT_HATCH_NAME="jrn-hatch-$DOT_TAG"
DOT_BEFORE_FILE="$JOURNEY_WORKTMP/omega-112-instances-before.json"

dot_restore() {
  [ -f "$DOT_BEFORE_FILE" ] || return 0
  curl -s -X PUT "${JOURNEY_BASE_URL}/instances" \
    -H 'Content-Type: application/json' \
    -d "{\"instances\": $(cat "$DOT_BEFORE_FILE")}" >/dev/null
}
trap dot_restore EXIT

dot_snapshot() {
  curl -s "${JOURNEY_BASE_URL}/instances" | python3 -c '
import sys, json
try:
    sys.stdout.reconfigure(newline="\n")
except Exception:
    pass
rows = (json.load(sys.stdin) or {}).get("instances") or []
print(json.dumps(rows))
'
}

dot_seed() {
  python3 - "$DOT_BEFORE_FILE" "$DOT_DEAD_NAME" "$DOT_HATCH_NAME" <<'PY'
import json, sys
rows = json.load(open(sys.argv[1]))
# two free loopback ports the lane's own list does not already use: a duplicate
# URL is refused by the one validator, so the seed must not collide with a row
used = {(r.get("url") or "").rstrip("/") for r in rows}
ports, port = [], 1
while len(ports) < 2:
    if f"http://127.0.0.1:{port}" not in used:
        ports.append(port)
    port += 1
rows.append({"name": sys.argv[2], "url": f"http://127.0.0.1:{ports[0]}"})
rows.append({"name": sys.argv[3], "url": f"http://127.0.0.1:{ports[1]}", "unverified": True})
print(json.dumps(rows))
PY
}

dot_snapshot > "$DOT_BEFORE_FILE"
seeded=$(dot_seed)
curl -s -X PUT "${JOURNEY_BASE_URL}/instances" \
  -H 'Content-Type: application/json' \
  -d "{\"instances\": $seeded}" >/dev/null
wire_after_seed=$(curl -s "${JOURNEY_BASE_URL}/instances")
grep -q "$DOT_DEAD_NAME" <<<"$wire_after_seed" \
  || { printf 'the lane refused the dots seed: %s\n' "$seeded" >&2; exit 1; }
step "ok: seeded a dead port and an add-anyway dead port into the lane's list (restored on exit)"

open_app
wait_js '!!document.querySelector(".statusbar .zone.left .ws-btn")' 20 \
  || die "the status bar's left zone never rendered the workdir picker"
step "ok: the bar's left zone hosts the workdir picker"

# --- 1. two zones, and the composer chip is gone -----------------------------
probe_zones() {
  jsq '(()=>{const bar=document.querySelector(".statusbar");if(!bar)return 0;const zones=[...bar.querySelectorAll(":scope > .zone")];if(zones.length!==2)return 0;const left=bar.querySelector(".zone.left"),right=bar.querySelector(".zone.right");if(!left||!right)return 0;if(!left.querySelector(".ws-btn"))return 0;if(left.children.length!==2)return 0;if(!left.children[0].classList.contains("health"))return 0;if(right.querySelector(".seg.seg-btn.health"))return 0;if(!right.querySelector(".seg[title^=\"server build\"]"))return 0;if(document.querySelector(".composer .ws-btn"))return 0;if(document.querySelector(".composer .ws-pop"))return 0;return 1})()'
}
v=$(probe_zones)
[ "$v" = "1" ] || die "the two-zone shape is off (left=workdir, right=metrics+build, composer chip gone): $(jsq '(()=>{const bar=document.querySelector(".statusbar");const z=[...bar.querySelectorAll(":scope > .zone")].map(x=>x.className);return "zones="+z.join("|")+" composerChip="+!!document.querySelector(".composer .ws-btn")})()')"
step "ok: two zones - workdir left, metrics + build right, no composer chip"

# --- 1b. the metric zones read as glyphs, the label rides the hover -----------
# card t_90722d9a: every metric segment traded its label word for a kit glyph.
# The word survives as the segment's title AND its aria-label - the same string
# in both - and never as visible text. The CONTEXT piece is graded by its own
# probe below (its hover is the ruled two-line context + spent string, not a
# word). A BARE lane renders no figure segment at all (every figure is 0/absent
# with no session and no provider), so the probe grades every metric it FINDS and
# always bans the label words from the bar; the vitest zones test pins the source
# on every run.
probe_metrics() {
  jsq '(()=>{const r=document.querySelector(".statusbar .zone.right");if(!r)return "no-zone";
const labels=["prompt cache hit share of the latest response","canvas delta repaints per second (live)","chunks per second, last run","generation speed, last run"];
const segs=[...r.querySelectorAll(".seg")];
const metrics=segs.filter(s=>labels.includes(s.getAttribute("title")||""));
for(const s of metrics){const t=s.getAttribute("title"),a=s.getAttribute("aria-label");if(a!==t)return "label-mismatch["+t+"|"+a+"]";if(!s.querySelector("svg"))return "no-glyph["+t+"]";const fig=((s.querySelector("span")||{}).textContent||"").trim();if(!fig)return "no-figure["+t+"]";}
for(const s of segs){const txt=(s.textContent||"").replace(/\s+/g," ").trim();if(/(^|\s)(tok|cache|ctx|ch\/s|d\/s)(\s|$)/.test(txt))return "label-still-visible["+(s.getAttribute("title")||"?")+"|"+txt+"]";}
return "ok:"+metrics.length})()' 2>&1 | tail -1
}
v=$(probe_metrics | tr -d '"')
case "$v" in
  ok:*) step "ok: metric zones carry a kit glyph, the label is title+aria (same string); no label word on the bar [graded $v]" ;;
  *) die "the metric zones' glyph/label law is off: $v" ;;
esac

# --- 2. the clickable set is closed -----------------------------------------
probe_buttons() {
  jsq '(()=>{const bar=document.querySelector(".statusbar");const btns=[...bar.querySelectorAll("button")].filter(b=>!b.classList.contains("ws-btn")&&!b.closest(".health-pop"));const classes=btns.map(b=>b.className);for(const c of classes){if(!/(^|\s)seg-btn(\s|$)/.test(c))return 0}for(const c of classes){if(!/health|pending/.test(c))return 0}if(classes.length>2)return 0;if(!bar.querySelector(".seg.seg-btn.health"))return 0;return 1})()'
}
v=$(probe_buttons)
[ "$v" = "1" ] || die "the clickable set is not closed: $(jsq '(()=>{return [...document.querySelector(".statusbar").querySelectorAll("button")].map(b=>b.className).join("|")})()')"
step "ok: only health (and a live pending) are buttons - every metric stays a read"

# THE BAR'S ORDER (card t_32eb3d4c, revised by card t_816c1d78): the one context
# piece, cache, tok/s, messages, ch/s, the bundle - and the VERSION is the last item
# on the bar. The probe grades the zones THE LANE ACTUALLY RENDERS (a bare lane has no
# session, so the cache zone is absent) in the ruled sequence, then the tail: the
# version closes the bar, the bundle right before it.
# A provider that reports no model window (the unknown sentinel 0) leaves the context
# piece off the bar: absence is honest, never a guessed denominator.
meter_window=$(curl -s -m 10 "${JOURNEY_BASE_URL}/models" | python3 -c '
import sys, json
try:
    sys.stdout.reconfigure(newline="\n")
except Exception:
    pass
try:
    print(int((json.load(sys.stdin) or {}).get("context_window") or 0))
except Exception:
    print(0)
' 2>/dev/null)
[ -n "$meter_window" ] || die "the lane answered no /models body - the context piece's window has no source"

probe_order() {
  jsq '(()=>{const r=document.querySelector(".statusbar .zone.right");if(!r)return "no-zone";
const segs=[...r.querySelectorAll(".seg")];if(segs.length<1)return "short";
const title=s=>s.getAttribute("title")||"";
const idx=pred=>segs.findIndex(pred);
const ver=idx(s=>title(s).indexOf("server build")>=0);
if(ver<0)return "no-version";
if(ver!==segs.length-1)return "version-not-last["+segs[segs.length-1].className+"]";
const bundle=idx(s=>s.classList.contains("build-seg"));
if(bundle>=0&&bundle!==ver-1)return "bundle-not-before-version["+bundle+"/"+ver+"]";
const seq=[["context",idx(s=>s.classList.contains("ctx-meter"))],
["cache",idx(s=>title(s)==="prompt cache hit share of the latest response")],
["tok/s",idx(s=>title(s)==="generation speed, last run")],
["messages",idx(s=>/^[0-9]+ messages$/.test((s.textContent||"").replace(/\s+/g," ").trim()))],
["ch/s",idx(s=>{const t=title(s);return t==="chunks per second, last run"||t.indexOf("canvas delta repaints")>=0})],
["bundle",bundle],
["version",ver]].filter(x=>x[1]>=0);
for(let i=1;i<seq.length;i++){if(seq[i][1]<=seq[i-1][1])return "order["+seq.map(x=>x[0]+"@"+x[1]).join(",")+"]"}
return "ok:"+seq.map(x=>x[0]).join(">")})()' 2>&1 | tail -1 | tr -d '"'
}
order=$(probe_order)
case "$order" in
  ok:*) step "ok: the right zone reads in the ruled order [$order] - the version closes the bar" ;;
  *) die "the status bar's zone order is off: $order" ;;
esac

# --- 1c. the context piece: used of window, its fill and its percent ---------
# One piece replaces the old tokens + context + meter zones. Its first number is the
# active branch's latest completed run (provider-reported) or, before the first reply,
# the wire estimate marked with "~"; the window follows; then the fill and the percent.
# The fill's width IS the printed percent, and the percent is that used figure over the
# window (the journey allows one point either way: the printed figures are rounded for
# display, and the exact arithmetic is unit-pinned in webui/test/statusstats.test.ts).
# The hover carries the two ruled lines - the context line and the spent line with the
# chat's call count - as title AND aria-label, one string in both.
probe_context() {
  jsq '(()=>{const r=document.querySelector(".statusbar .zone.right");if(!r)return "no-zone";
const m=r.querySelector(".ctx-meter");
if(!m)return "absent";
const t=m.getAttribute("title")||"",a=m.getAttribute("aria-label")||"";
if(a!==t)return "label-mismatch["+t+"|"+a+"]";
const lines=t.split("\n");
if(lines.length!==2)return "lines["+lines.length+"|"+t+"]";
const ctx=lines[0].match(/^context: (~?[0-9]+(?:\.[0-9])?[KM]?) of ([0-9]+(?:\.[0-9])?[KM]?) \(([0-9]+)%\)$/);
if(!ctx)return "context-line["+lines[0]+"]";
if(!/^spent in this chat: ~?[0-9]+(?:\.[0-9])?[KM]? tokens( over [0-9]+ calls?)?$/.test(lines[1]))return "spent-line["+lines[1]+"]";
if(!m.querySelector("svg"))return "no-glyph";
const used=((m.querySelector(".ctx-used")||{}).textContent||"").trim();
if(used!==ctx[1])return "used["+used+"|"+ctx[1]+"]";
const win=((m.querySelector(".ctx-window")||{}).textContent||"").replace(/\s+/g," ").trim();
if(win!=="/ "+ctx[2]+" -")return "window["+win+"]";
const pctText=((m.querySelector(".meter-pct")||{}).textContent||"").trim();
if(pctText!==ctx[3]+"%")return "pct["+pctText+"|"+ctx[3]+"]";
const track=m.querySelector(".meter-track"),fill=m.querySelector(".meter-fill");
if(!track||!fill)return "no-track";
const tw=track.getBoundingClientRect().width,fw=fill.getBoundingClientRect().width;
if(tw<=0)return "track-zero";
const pct=parseInt(ctx[3],10);
const want=tw*pct/100;
if(Math.abs(fw-want)>1)return "fill["+fw.toFixed(1)+" vs "+want.toFixed(1)+" for "+pct+"%]";
const toN=s=>{const v=parseFloat(s.replace(/^~/,""));if(/K$/.test(s))return v*1000;if(/M$/.test(s))return v*1000000;return v};
const usedN=toN(ctx[1]),winN=toN(ctx[2]);
if(winN<=0)return "window-zero";
const wantPct=Math.min(100,Math.round(usedN/winN*100));
if(Math.abs(wantPct-pct)>1)return "pct-arithmetic["+pct+" vs "+wantPct+" for "+usedN+"/"+winN+"]";
if([...r.querySelectorAll(".seg")].pop()===m)return "still-tail";
const color=getComputedStyle(fill).backgroundColor;
if(!color||color==="rgba(0, 0, 0, 0)")return "no-paint";
return "ok:"+used+"|"+pctText+"|"+fw.toFixed(1)+"/"+tw.toFixed(1)})()' 2>&1 | tail -1 | tr -d '"'
}
v=$(probe_context)
if [ "$meter_window" -gt 0 ]; then
  case "$v" in
    ok:*) step "ok: context piece - used of window, one glyph, fill width is the percent, spent in the hover [$v]" ;;
    *) die "the context piece is wrong (lane window=$meter_window): $v" ;;
  esac
else
  assert_eq "$v" "absent" "no reported window: no context piece on the bar"
  step "ok: no model window reported - the context piece stays off the bar"
fi

# card t_be30543a: the version segment carries the SHORT VERSION alone - the
# uptime it used to repeat ("· up 8m 20s") now lives ONLY in the health
# popover (step 4), so the bar must render no uptime string at all. The probe
# targets the VERSION segment by its title, not by position - the bundle
# segment (t_9a7a451e) now sits just BEFORE it, with the version closing the bar.
vseg=$(jsq '(()=>{const r=document.querySelector(".statusbar .zone.right");if(!r)return "no-zone";const segs=[...r.querySelectorAll(".seg")];const v=segs.find(s=>((s.getAttribute("title")||"").indexOf("server build")>=0));if(!v)return "no-version-seg";const t=(v.textContent||"").replace(/\s+/g," ").trim();if(/\bup\b/.test(t))return "uptime-in-bar:"+t;return t?("ok:"+t):"empty"})()' 2>&1 | tail -1 | tr -d '"')
case "$vseg" in
  ok:*) step "ok: the version segment reads the short version alone [$vseg]" ;;
  *) die "the bar's version segment should read the short version alone - uptime lives in the health popover now: $vseg" ;;
esac

# --- 3. the picker survived the move ---------------------------------------
jsq 'document.querySelector(".statusbar .ws-btn").click()' >/dev/null 2>&1
wait_js '!!document.querySelector(".statusbar .ws-pop .ws-dirs")' 10 \
  || die "the bar's workdir chip opened no .ws-pop directory browser"
step "ok: the bar's picker opens the same directory popover"
jsq 'document.querySelector(".ws-pop .ws-close")?.click()' >/dev/null 2>&1

# --- 4. the health popover: the four facts, honestly sourced ---------------
jsq 'document.querySelector(".statusbar .seg.seg-btn.health").click()' >/dev/null 2>&1
wait_js '!!document.querySelector(".health-pop")' 10 \
  || die "the health dot opened no detail popover"
# card t_5656d52f: the trigger leads the bar, so the popover anchors LEFT -
# it must render FULLY inside the viewport from that new position
if ! wait_js '(()=>{const p=document.querySelector(".health-pop");if(!p)return false;const r=p.getBoundingClientRect();const vw=document.documentElement.clientWidth;const vh=document.documentElement.clientHeight;return r.left>=0&&r.top>=0&&r.right<=vw&&r.bottom<=vh})()' 10; then
  die "the health popover does not render fully inside the pane from the left edge ($(jsq '(()=>{const p=document.querySelector(".health-pop");if(!p)return "missing";const r=p.getBoundingClientRect();return "left="+Math.round(r.left)+" right="+Math.round(r.right)+" top="+Math.round(r.top)+" bottom="+Math.round(r.bottom)+" vw="+document.documentElement.clientWidth+" vh="+document.documentElement.clientHeight})()' 2>&1 | tr -d '\"'))"
fi
step "ok: the health popover renders fully inside the pane (left-anchored)"

# --- 4b. the connection list rides the same panel (card t_3cd02fe3) ---------
# The bar's control names the connected instance and the panel LEADS with the
# connection list: the current row marked aria-current, the saved rows below it,
# and no write surface (settings owns writes) and no reconnect control
# (switching and the retry loop are the recovery - nothing new).
# The lane's list is user config (desktop.instances), so the expected row count
# comes from the same GET /instances the panel reads. The current origin's own
# row is the marked one and is never doubled in the switch list.
counts=$(curl -s "${JOURNEY_BASE_URL}/instances" \
  | python3 -c 'import json,sys
base = sys.argv[1].rstrip("/")
rows = (json.load(sys.stdin) or {}).get("instances") or []
print(len(rows), len([r for r in rows if (r.get("url") or "").rstrip("/") != base]))' "${JOURNEY_BASE_URL}" 2>/dev/null)
[ -n "$counts" ] || die "the lane answered no /instances body - the panel's list has no source"
saved_other=${counts#* }
# The panel's list is a network read: a browser tab parks it behind the shell verdict
# (~3s), so a fast lane would grade the count before anything was asked. Wait for the
# panel's own pending note to clear, then grade the exact count as before.
if ! poll_js '(()=>{const p=document.querySelector(".health-pop");return !!p&&!p.querySelector(".hp-pending")})()' 40; then
  die "the panel's connection list never settled: $(jsq '(()=>{const p=document.querySelector(".health-pop");if(!p)return "no-panel";return (p.querySelector(".hp-pending")?"still-checking":"settled")+" rows="+p.querySelectorAll(".hp-crow").length})()' 2>&1 | tr -d '\"')"
fi
probe_connections() {
  jsq "(()=>{const p=document.querySelector('.health-pop');if(!p)return 'no-panel';const head=p.querySelector('.hp-head');if(!head||head.textContent.trim().toLowerCase()!=='connections')return 'no-heading';const cur=p.querySelector('.hp-crow[aria-current=\"true\"]');if(!cur)return 'unmarked-current';const cname=((cur.querySelector('.hp-cname')||{}).textContent||'').trim();if(!cname)return 'current-unnamed';const bar=document.querySelector('.statusbar .seg.seg-btn.health');const label=(bar&&bar.getAttribute('aria-label'))||'';if(label!=='Connection: '+cname)return 'label['+label+']name['+cname+']';const rows=[...p.querySelectorAll('.hp-switch')];if(rows.length!==$saved_other)return 'rows['+rows.length+'/'+'$saved_other'+']';for(const r of rows){const n=((r.querySelector('.hp-cname')||{}).textContent||'').trim();const u=((r.querySelector('.hp-curl')||{}).textContent||'').trim();if(!n||!u)return 'row-incomplete['+(r.textContent||'').replace(/\\s+/g,' ')+']'}const bad=[...p.querySelectorAll('*')].filter(e=>/reconnect/i.test(((e.getAttribute('aria-label')||'')+(e.getAttribute('title')||'')+(e.tagName==='BUTTON'?(e.textContent||''):''))));if(bad.length)return 'reconnect-control';return 'ok'})()"
}
v=$(probe_connections | tr -d '"')
assert_eq "$v" "ok" "the panel leads with the connection list - current row marked, saved rows switchable, no reconnect"
step "ok: the panel lists the connections above the facts - current instance marked and named on the bar, $saved_other saved row(s) switchable, no add/remove/reconnect control"

# --- 4c. the per-row state dots (card t_0d90c69a) ---------------------------
# The panel opened above and its poll read every listed address once. The seed
# guarantees three dots to read: the origin, the dead port (red), and the
# add-anyway dead port (the hollow ring). Each row's accessible name and title
# carry the state WORD and the reason - the assertion never trusts the colour
# alone.
#
# The origin's dot is NOT pinned green - its state is the lane's own fact.
# classifyInstance (webui/app/composables/instancesStatus.ts) degrades an omega
# answer to warning when a SOURCED fact is false (provider.reachable === false
# or database.healthy === false) and reads an absent fact as unknown, never
# broken; the zero-provider lane (the CI/nightly config's provider host) is the
# warning case by construction. So the expectation below comes from the lane's
# own /health body under that same predicate.
origin_state=$(curl -s -m 10 "${JOURNEY_BASE_URL}/health" | python3 -c '
import sys, json
try:
    sys.stdout.reconfigure(newline="\n")
except Exception:
    pass
try:
    body = json.load(sys.stdin)
except Exception:
    body = None
if not isinstance(body, dict):
    print("unreadable")
    raise SystemExit
def sourced_false(section, key):
    group = body.get(section)
    return isinstance(group, dict) and group.get(key) is False
print("warning" if sourced_false("provider", "reachable") or sourced_false("database", "healthy") else "healthy")
')
case "$origin_state" in
  healthy) ORIGIN_DOT_CLASS=ok; ORIGIN_DOT_WORD=healthy ;;
  warning) ORIGIN_DOT_CLASS=warn; ORIGIN_DOT_WORD=warning ;;
  *) die "the lane's /health body is unreadable, so the origin's state is unknown: [$origin_state]" ;;
esac
if ! poll_js '(()=>{const p=document.querySelector(".health-pop");if(!p)return false;const cur=p.querySelector(".hp-crow[aria-current=\"true\"] .dot");const dots=[...p.querySelectorAll(".hp-switch .dot")];return !!cur&&dots.length>=2})()' 40; then
  die "the panel's state dots never landed (the batch read answered nothing): $(jsq '(()=>{const p=document.querySelector(".health-pop");if(!p)return "no-panel";return "current="+!!p.querySelector(".hp-crow[aria-current=\"true\"] .dot")+" saved="+p.querySelectorAll(".hp-switch .dot").length})()' 2>&1 | tr -d '\"')"
fi
probe_dots() {
  jsq "(()=>{const p=document.querySelector('.health-pop');if(!p)return 'no-panel';
const byName=n=>[...p.querySelectorAll('.hp-switch')].find(b=>((b.querySelector('.hp-cname')||{}).textContent||'').trim()===n);
const cur=p.querySelector('.hp-crow[aria-current=\"true\"]');
if(!cur)return 'no-current';
const curDot=cur.querySelector('.dot');
if(!curDot||!curDot.classList.contains('$ORIGIN_DOT_CLASS'))return 'origin-dot-mismatch:want-$ORIGIN_DOT_CLASS:got:'+(curDot?curDot.className:'missing');
if(((cur.getAttribute('aria-label')||'')).indexOf('$ORIGIN_DOT_WORD')<0)return 'origin-word-missing:want-$ORIGIN_DOT_WORD:got:'+(cur.getAttribute('aria-label')||'');
const dead=byName('$DOT_DEAD_NAME');
if(!dead)return 'dead-row-missing';
const deadDot=dead.querySelector('.dot');
if(!deadDot||!deadDot.classList.contains('down'))return 'dead-not-red:'+(deadDot?deadDot.className:'missing');
if(((dead.getAttribute('aria-label')||'')+(dead.getAttribute('title')||'')).indexOf('error')<0)return 'dead-word-missing:'+(dead.getAttribute('title')||'');
const hatch=byName('$DOT_HATCH_NAME');
if(!hatch)return 'hatch-row-missing';
const hatchDot=hatch.querySelector('.dot');
if(!hatchDot||!hatchDot.classList.contains('unverified'))return 'hatch-not-ring:'+(hatchDot?hatchDot.className:'missing');
if(((hatch.getAttribute('aria-label')||'')).indexOf('unverified')<0)return 'hatch-word-missing:'+(hatch.getAttribute('aria-label')||'');
return 'ok'})()"
}
v=$(probe_dots | tr -d '"')
assert_eq "$v" "ok" "each row names its state - origin $origin_state ($ORIGIN_DOT_CLASS/$ORIGIN_DOT_WORD), dead port red, add-anyway row a hollow ring"
step "ok: panel dots - origin $origin_state (lane's own /health), dead port error (red), add-anyway unverified (ring); words ride the row's accessible name"
# the reasons are the tooltip: the dead row's title names why it is red
dead_title=$(jsq "(()=>{const p=document.querySelector('.health-pop');const b=[...p.querySelectorAll('.hp-switch')].find(x=>((x.querySelector('.hp-cname')||{}).textContent||'').trim()==='$DOT_DEAD_NAME');return b?((b.getAttribute('title')||'')):'missing'})()" 2>&1 | tail -1 | tr -d '"')
case "$dead_title" in
  *"unreachable at that address"*) step "ok: the red row's title carries the reason [$dead_title]" ;;
  *) die "the red row's title does not carry the probe's reason: [$dead_title]" ;;
esac

# card t_0b52537a: provider / database / last error are OPTIONAL facts on the
# /health body (701ce273) - absent means "not reported", present means a
# rendered value (a dead provider still renders "not reachable"; a sourced
# but silent logger renders "none"). The probe is runtime-honest: it takes
# EITHER shape per row, and pins the note to the unsourced count - the
# "no source" footnote renders exactly when at least one row is unsourced.
# .hp-note is shared with the connections notes inside .hp-conn, so the fact
# note is read as the panel's DIRECT child; a bare querySelector would grade
# "no saved connections yet" as if it were the footnote.
probe_health() {
  jsq '(()=>{const p=document.querySelector(".health-pop");if(!p)return 0;const keys=[...p.querySelectorAll(".hp-key")].map(k=>k.textContent.trim());for(const k of ["server","provider","database","uptime","last error"]){if(!keys.includes(k))return 0}const val=k=>{const row=[...p.querySelectorAll(".hp-row")].find(r=>r.querySelector(".hp-key").textContent.trim()===k);return row?row.querySelector(".hp-val").textContent.trim():""};if(!/^(reachable|not reachable)$/.test(val("server")))return 0;if(!/^[0-9]+(s|m|h)/.test(val("uptime")))return 0;let unsourced=0;for(const k of ["provider","database","last error"]){const fv=val(k);if(fv==="not reported"){unsourced=unsourced+1;continue}if(!fv)return 0}const note=(p.querySelector(":scope > .hp-note")||{}).textContent||"";const t=note.trim();if((unsourced>0)!==(t.length>0))return 0;if(unsourced>0){if(t.indexOf("/health")<0)return 0;const lead=unsourced===1?"one fact has":unsourced+" facts have";if(t.indexOf(lead)!==0)return 0}return 1})()'
}
v=$(probe_health)
[ "$v" = "1" ] || die "the health popover's facts are wrong: $(jsq '(()=>{const p=document.querySelector(".health-pop");const rows=[...p.querySelectorAll(".hp-row")].map(r=>r.querySelector(".hp-key").textContent+"="+r.querySelector(".hp-val").textContent.trim()).join(" | ");const n=p.querySelector(":scope > .hp-note");return rows+" || note="+(n?n.textContent.trim():"<none>")})()')"
step "ok: health popover - reachable server, live uptime, each optional fact sourced or honestly not reported, note matches the gaps"
assert_eq "$(jsq 'document.querySelector(".statusbar .seg.seg-btn.health").getAttribute("aria-expanded")' | tr -d '"')" "true" "the health control reports its open state"
jsq 'document.querySelector(".statusbar .seg.seg-btn.health").click()' >/dev/null 2>&1
wait_js '!document.querySelector(".health-pop")' 10 || die "the health popover never closed"

# --- 5. narrow: health dot + workdir only ----------------------------------
ab set viewport 700 800 >/dev/null 2>&1
wait_layout   # the width cross re-lays out the bar: settle before probing
probe_narrow() {
  jsq '(()=>{const bar=document.querySelector(".statusbar");if(!bar)return 0;const hidden=e=>getComputedStyle(e).display==="none";const shown=[...bar.querySelectorAll(".hide-sm")];if(!shown.length)return 0;for(const e of shown){if(!hidden(e))return 0}const dot=bar.querySelector(".seg.seg-btn.health .dot");if(!dot||hidden(dot))return 0;const ws=bar.querySelector(".ws-btn");if(!ws||hidden(ws))return 0;return 1})()'
}
v=$(probe_narrow)
[ "$v" = "1" ] || die "narrow 700px did not collapse to health dot + workdir: $(jsq '(()=>{const bar=document.querySelector(".statusbar");return [...bar.querySelectorAll(".seg")].map(e=>e.className+"["+getComputedStyle(e).display+"]").join(" | ")})()')"
step "ok: 700px - health dot and workdir stay, every metric hides"

# --- 5b. 340px: the dot alone, the sheet inside the viewport (t_3cd02fe3) ---
# The panel is closed here (step 4 closed it). At the phone width the bar keeps
# the dot alone (the name is a .hide-sm) and the open panel must sit fully
# inside the viewport with no horizontal overflow - the geometry the menubar
# pill could not hold.
ab set viewport 340 720 >/dev/null 2>&1
wait_layout
jsq 'document.querySelector(".statusbar .seg.seg-btn.health").click()' >/dev/null 2>&1
wait_js '!!document.querySelector(".health-pop")' 10 \
  || die "the connection panel did not open at 340px"
probe_340() {
  jsq '(()=>{const p=document.querySelector(".health-pop");if(!p)return "no-panel";const r=p.getBoundingClientRect();const vw=document.documentElement.clientWidth;if(r.left<0||r.right>vw)return "panel-outside:"+Math.round(r.left)+".."+Math.round(r.right)+"/"+vw;if(document.documentElement.scrollWidth>vw+1)return "hscroll:"+document.documentElement.scrollWidth+"/"+vw;const bar=document.querySelector(".statusbar");const dot=bar.querySelector(".seg.seg-btn.health .dot");if(!dot||getComputedStyle(dot).display==="none")return "dot-hidden";const name=bar.querySelector(".seg.seg-btn.health .hide-sm");if(name&&getComputedStyle(name).display!=="none")return "name-visible";return "ok"})()'
}
v=$(probe_340 | tr -d '"')
assert_eq "$v" "ok" "the 340px bar keeps the dot alone and the open sheet inside the viewport"
step "ok: 340px - the dot alone carries the name and the open sheet stays inside the viewport"
jsq 'document.querySelector(".statusbar .seg.seg-btn.health").click()' >/dev/null 2>&1
wait_js '!document.querySelector(".health-pop")' 10 || die "the panel never closed at 340px"
ab set viewport 1280 800 >/dev/null 2>&1 || true

assert_no_console_errors
step "112-statusbar-zones: green"
