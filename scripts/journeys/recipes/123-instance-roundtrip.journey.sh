#!/bin/bash
# 123-instance-roundtrip - an instance switch is a ROUND TRIP (card t_0be6ef4e).
#
# The status bar's connection control names one instance and its panel switches
# to another; in a browser tab that switch is a full page load on the other
# origin. The add/validate half shipped as 121; this is the switch half, walked
# with the PANE and the WIRE as the witnesses:
#   a        - the bar names this lane (A), the panel marks A current and lists
#              B as a switch row.
#   a->b     - the press leaves A for B's origin: B's boot marker lands, B's
#              dock renders panes, and B's bar names B.
#   control  - a settings knob changed ON B (updates.auto-check) is written to
#              B's config.yaml by the pane's own save.
#   b->a     - the press on B's panel leaves for A: A's page boots and the bar
#              names A again.
#   persist  - after the return, B still answers the knob on its own wire and
#              carries it in its config file; A's own value never moved.
#   list     - lane A's saved-instance wire is BYTE-IDENTICAL across the walk;
#              the only state the walk moves is the client's last-used marker
#              (the panel paints it on B), never a saved row.
#
# Lane B is a throwaway serve this recipe boots from the same binary: its own
# home under the run's scratch, a mock provider (no network, no key), a free
# port, and nothing of the operator's. It dies with the recipe, home and all.
# Lane A is the lane under test: its saved list is snapshotted and PUT back in
# the EXIT trap (121's shape).
. "${JROOT:?run must export JROOT}/lib.sh"

TAG=$(date +%H%M%S)
A_NAME="jrn-a-$TAG"
B_NAME="jrn-b-$TAG"
A_URL="${JOURNEY_BASE_URL%/}"

B_HOME="$JOURNEY_WORKTMP/omega-123-laneB-$TAG"
B_LOG="$JOURNEY_WORKTMP/omega-123-laneB-$TAG.log"
A_BEFORE="$JOURNEY_WORKTMP/omega-123-laneA-before-$TAG.json"
A_SEEDED="$JOURNEY_WORKTMP/omega-123-laneA-seeded-$TAG.json"
A_AFTER="$JOURNEY_WORKTMP/omega-123-laneA-after-$TAG.json"
CACHE_RAW="$JOURNEY_WORKTMP/omega-123-cache-$TAG.raw"

# the binary that serves this lane: run.sh's caller exports OMEGA_BIN on the
# nightly; a solo run falls back to the checkout's bin/ (the windows exe first)
# and then to an omega on PATH.
if [ -z "${OMEGA_BIN:-}" ]; then
  for cand in "$JROOT/../../bin/omega.exe" "$JROOT/../../bin/omega" "$(command -v omega 2>/dev/null)"; do
    [ -n "$cand" ] && [ -x "$cand" ] && OMEGA_BIN="$cand" && break
  done
fi
[ -n "${OMEGA_BIN:-}" ] || die "set OMEGA_BIN to the binary that serves this lane (no bin/omega under the checkout)"
[ -x "$OMEGA_BIN" ] || die "OMEGA_BIN is not an executable file ($OMEGA_BIN)"

B_PID=""
# a native windows process is not an MSYS child: the pid bash reports is its own
# wrapper's, and kill(1) cannot signal the exe. The listener's OWNING process is
# the pid Get-NetTCPConnection answers, so the stop names that one.
lane_b_winpid() {
  powershell -NoProfile -Command "(Get-NetTCPConnection -LocalPort $B_PORT -State Listen | Select-Object -First 1).OwningProcess" 2>/dev/null | tr -d '\r\n '
}
stop_lane_b() {
  [ -n "${B_PID:-}" ] || return 0
  local winpid i=0
  case "$(uname -s 2>/dev/null)" in
    MINGW*|MSYS*|CYGWIN*)
      winpid="$(lane_b_winpid)"
      case "$winpid" in ''|*[!0-9]*) winpid="$B_PID" ;; esac
      case "$winpid" in
        ''|*[!0-9]*) ;;
        *) powershell -NoProfile -Command "(Get-Process -Id $winpid).Kill()" >/dev/null 2>&1 || true ;;
      esac
      ;;
    *) kill "$B_PID" 2>/dev/null || true ;;
  esac
  # the listener's disappearance is the "process gone" signal: the home is only
  # removed once nothing can still hold its store open under windows.
  while [ "$i" -lt 20 ]; do
    journey_port_free "$B_PORT" && break
    sleep 0.5
    i=$((i + 1))
  done
  B_PID=""
  step "cleanup: lane B stopped"
}

drop_lane_b_home() {
  local i=0
  while [ "$i" -lt 10 ]; do
    rm -rf "$B_HOME" 2>/dev/null
    [ -d "$B_HOME" ] || return 0
    sleep 0.5
    i=$((i + 1))
  done
  step "WARN: lane B's home survived removal ($B_HOME)"
}

restore_instances() {
  [ -f "$A_BEFORE" ] || return 0
  curl -s -X PUT "$A_URL/instances" -H 'Content-Type: application/json' \
    -d "{\"instances\": $(cat "$A_BEFORE")}" >/dev/null
  step "cleanup: lane A's saved connections restored ($(python3 -c 'import json,sys;print(len(json.load(open(sys.argv[1]))))' "$A_BEFORE") row(s))"
}

cleanup() {
  stop_lane_b
  restore_instances || true
  drop_lane_b_home
}
trap cleanup EXIT

deq() { sed -e 's/^"//' -e 's/"$//' -e 's/\\"/"/g'; }
plain() { tr -d '"\r'; }

current_origin() { jsq 'location.origin' 2>&1 | tail -1 | deq; }
bar_name() { jsq '(()=>{const b=document.querySelector(".statusbar .seg.seg-btn.health");return b?(b.getAttribute("aria-label")||""):"none"})()' 2>&1 | tail -1 | deq; }
bar_names_js() { printf '%s' "(()=>{const b=document.querySelector('.statusbar .seg.seg-btn.health');return !!b&&(b.getAttribute('aria-label')||'')==='Connection: $1'})()"; }
current_row_name() { jsq '(()=>{const c=document.querySelector(".health-pop .hp-cur .hp-cname");return c?(c.textContent||"").trim():"none"})()' 2>&1 | tail -1 | deq; }
settings_error() { jsq '(document.querySelector(".settings-error")||{}).textContent||""' 2>&1 | tail -1 | deq; }

switch_row_js() {
  printf '%s' "(()=>{const rs=[...document.querySelectorAll('.health-pop .hp-switch')];const r=rs.find(x=>{const n=x.querySelector('.hp-cname');return !!n&&(n.textContent||'').trim()==='$1'});return !!r})()"
}
switch_click_js() {
  printf '%s' "(()=>{const rs=[...document.querySelectorAll('.health-pop .hp-switch')];const r=rs.find(x=>{const n=x.querySelector('.hp-cname');return !!n&&(n.textContent||'').trim()==='$1'});if(!r)return false;r.click();return true})()"
}
row_last_used_js() {
  printf '%s' "(()=>{const rs=[...document.querySelectorAll('.health-pop .hp-switch')];const r=rs.find(x=>{const n=x.querySelector('.hp-cname');return !!n&&(n.textContent||'').trim()==='$1'});return !!r&&!!r.querySelector('.hp-used')})()"
}

open_panel() {
  jsq '(()=>{const b=document.querySelector(".statusbar .seg.seg-btn.health");if(!b)return false;b.click();return true})()' >/dev/null 2>&1
  poll_js '!!document.querySelector(".health-pop")' 15 || die "the connection panel never opened (bar: [$(bar_name)])"
}

GEAR='(()=>{const b=document.querySelector("header.menubar button[aria-label=\"Open settings\"]");if(!b) return false;b.click();return true})()'
open_updates() {
  poll_js "$GEAR" 20 || die "the settings gear never rendered"
  poll_js '(()=>{const b=document.querySelector(".settings-nav-group[data-group=\"updates\"]");if(!b)return false;b.click();return true})()' 25 \
    || die "the settings column never rendered the Updates group"
  poll_js '(()=>{const b=document.querySelector(".settings-group-page[data-group=\"updates\"] .settings-page-row[data-page=\"updates\"]");if(!b)return false;b.click();return true})()' 25 \
    || die "the Updates group page never rendered the updates page row"
  poll_js '(()=>{const ids=[...document.querySelectorAll(".settings-category")].map(e=>e.getAttribute("data-category")).join(",");return ids==="updates"})()' 25 \
    || die "the updates section never filtered into the document (doc: [$(jsq '(()=>[...document.querySelectorAll(".settings-category")].map(e=>e.getAttribute("data-category")).join(","))()' 2>&1 | tail -1 | deq)])"
}

AUTO_CHECK_ROW="(()=>{const rows=[...document.querySelectorAll('.settings-body .setting-row.setting-toggle')];return rows.find(x=>x.getAttribute('data-knob')==='updates.auto_check')||null})()"
# the toggle is the kit's checkbox: a button role=checkbox carrying its value on
# aria-checked; the native input beside it is the form's hidden one and takes no state
AUTO_CHECK_BOX="(()=>{const r=$AUTO_CHECK_ROW;return r?r.querySelector('[role=checkbox]'):null})()"
auto_check_state() { jsq "(()=>{const c=$AUTO_CHECK_BOX;return c?(c.getAttribute('aria-checked')==='true'?'true':'false'):'nobox'})()" 2>&1 | tail -1 | deq; }
auto_check_click() { jsq "(()=>{const c=$AUTO_CHECK_BOX;if(!c)return 'nobox';c.click();return 'clicked'})()" 2>&1 | tail -1 | deq; }

# the knob a lane's own serve answers, read off its wire
wire_knob() { # wire_knob <base-url> <key>
  curl -s "$1/settings" | python3 -c '
import sys, json
try:
    sys.stdout.reconfigure(newline="\n")
except Exception:
    pass
doc = json.load(sys.stdin) or {}
for g in doc.get("groups") or []:
    for k in g.get("knobs") or []:
        if k.get("key") == sys.argv[1]:
            v = k.get("value")
            print("true" if v is True else "false" if v is False else json.dumps(v))
            raise SystemExit(0)
print("absent")
' "$2"
}

b_conf_auto_check() {
  grep -E '^[[:space:]]*auto_check:' "$B_HOME/config/config.yaml" 2>/dev/null \
    | head -1 | sed -e 's/^[^:]*:[[:space:]]*//' -e 's/[[:space:]]*$//' | tr -d '\r'
}

# cache_report: the client's own omega.instances record. A browser tab's fetch
# PAINTS the list and never adopts it (instances.ts: only an app-owned answer
# becomes the cache), so the record carries the last-used marker alone - the
# list's truth is the wire compared just above. Exit 0 = last-used is <b-url>.
cache_report() {
  python3 - "$CACHE_RAW" "$B_URL" <<'PY'
import json, sys
raw = open(sys.argv[1], encoding="utf-8").read().strip()
try:
    doc = json.loads(raw)
except Exception:
    doc = None
if isinstance(doc, str):
    try:
        doc = json.loads(doc)
    except Exception:
        doc = None
if not isinstance(doc, dict):
    print("no-cache")
    raise SystemExit(1)
last = doc.get("lastUsed") or ""
rows = doc.get("list") or []
print("last=" + last + " cached-rows=" + str(len(rows)))
raise SystemExit(0 if last == sys.argv[2] else 1)
PY
}

# --- 0. lane B: a second omega serve, throwaway home, mock provider --------
B_PORT="$(journey_pick_free_port 18300 200)"
case "$B_PORT" in ''|*[!0-9]*) die "no free port for lane B above 18300" ;; esac
B_URL="http://127.0.0.1:$B_PORT"

mkdir -p "$B_HOME/config" || die "cannot create lane B's home ($B_HOME)"
cat > "$B_HOME/config/config.yaml" <<YAML
provider:
  model_name: jrn-b-model
  serving: journey
  instances:
    - name: journey
      type: mock
      host: http://127.0.0.1:1
server:
  port: $B_PORT
YAML
OMEGA_HOME="$B_HOME" "$OMEGA_BIN" serve > "$B_LOG" 2>&1 &
B_PID=$!
# the BIND is the boot signal and a refused connect costs half a second; the
# health read would spend its whole read-retry budget on every sample of a
# serve that never came up, so the port is waited first and the body second.
BOOTWAIT=0
while [ "$BOOTWAIT" -lt 40 ] && journey_port_free "$B_PORT"; do
  sleep 0.5
  BOOTWAIT=$((BOOTWAIT + 1))
done
journey_port_free "$B_PORT" \
  && die "lane B never bound $B_PORT (log: $(tail -3 "$B_LOG" 2>/dev/null | tr '\n' ' '))"
poll_http "$B_URL/health" '"status":"ok"' 20 \
  || die "lane B's port answers but /health never came back ok (log: $(tail -3 "$B_LOG" 2>/dev/null | tr '\n' ' '))"
step "ok: lane B is a second omega serve on $B_URL (own home, mock provider, nothing of the operator's)"

# --- 1. seed both lists: A names B, B names A ------------------------------
curl -s "$A_URL/instances" | python3 -c '
import sys, json
try:
    sys.stdout.reconfigure(newline="\n")
except Exception:
    pass
rows = (json.load(sys.stdin) or {}).get("instances") or []
print(json.dumps(rows))
' > "$A_BEFORE"
[ -s "$A_BEFORE" ] || die "lane A never answered its saved-instance list"

seed_body() {
  python3 - "$A_BEFORE" "$A_NAME" "$A_URL" "$B_NAME" "$B_URL" <<'PY'
import json, sys
try:
    sys.stdout.reconfigure(newline="\n")
except Exception:
    pass
rows = json.load(open(sys.argv[1])) or []
a_name, a_url, b_name, b_url = sys.argv[2:6]
rows = [r for r in rows if r.get("url") not in (a_url, b_url)]
rows.append({"name": a_name, "url": a_url})
rows.append({"name": b_name, "url": b_url})
print(json.dumps({"instances": rows}))
PY
}
BODY="$(seed_body)"
[ -n "$BODY" ] || die "the seeded instance body never rendered"
curl -s -X PUT "$A_URL/instances" -H 'Content-Type: application/json' -d "$BODY" >/dev/null
curl -s -X PUT "$B_URL/instances" -H 'Content-Type: application/json' -d "$BODY" >/dev/null
poll_http "$A_URL/instances" "$B_NAME" 20 || die "lane A never listed the B row it was seeded with"
poll_http "$B_URL/instances" "$A_NAME" 20 || die "lane B never listed the A row it was seeded with"
curl -s "$A_URL/instances" > "$A_SEEDED"
step "ok: both lanes list the pair (A=$A_NAME, B=$B_NAME)"

# --- 2. leg a: the bar names A, the panel lists B --------------------------
open_app
poll_js "$(bar_names_js "$A_NAME")" 30 \
  || die "the status bar never named A as the current instance (bar: [$(bar_name)])"
step "ok: leg a - the status bar names A [$A_NAME] at $A_URL"
open_panel
assert_eq "$(current_row_name)" "$A_NAME" "leg a - the panel's current row is A"
poll_js "$(switch_row_js "$B_NAME")" 25 || die "the panel never listed B as a switch row"
step "ok: leg a - the panel lists B as a switch ($B_NAME -> $B_URL)"

# --- 3. leg a->b: the press leaves for B, B boots and names itself --------
jsq "$(switch_click_js "$B_NAME")" >/dev/null 2>&1
poll_js "location.origin==='$B_URL'" 40 \
  || die "the switch never left A for B (origin: $(current_origin), bar: [$(bar_name)])"
step "ok: leg a->b - the tab left A for $B_URL"
wait_booted 30 || die "B's page never published its boot marker"
poll_js "$(bar_names_js "$B_NAME")" 30 \
  || die "B's bar does not name B (bar: [$(bar_name)])"
PANES=$(jsq 'document.querySelectorAll("[data-pane-id]").length' 2>&1 | tail -1 | plain)
case "$PANES" in ''|*[!0-9]*) die "B rendered no pane count ($PANES)" ;; esac
[ "$PANES" -ge 1 ] || die "B's page booted with no dock pane"
step "ok: leg a->b - B booted, $PANES pane(s) rendered, the bar names B [$B_NAME]"

# --- 4. leg control: a knob changed on B lands in B's config ---------------
open_updates
was=$(auto_check_state)
case "$was" in true|false) ;; *) die "the updates section rendered no auto-check toggle ($was)" ;; esac
want="true"; [ "$was" = "true" ] && want="false"
assert_eq "$(auto_check_click)" "clicked" "the auto-check toggle takes a press"
poll_js "(()=>{const c=$AUTO_CHECK_BOX;return !!c&&c.getAttribute('aria-checked')==='$want'})()" 20 \
  || die "the auto-check toggle did not flip (state: $(auto_check_state), want $want)"
wait_js '!!document.querySelector(".settings-save-row")' 20 \
  || die "a changed knob never marked the pane dirty (no save row)"
jsq '(()=>{const b=document.querySelector(".settings-save-row .settings-save");if(!b)return false;b.click();return true})()' >/dev/null 2>&1
poll_js '!document.querySelector(".settings-save-row")' 30 \
  || die "the knob's save never cleared the save row (error: [$(settings_error)])"
assert_eq "$(b_conf_auto_check)" "$want" "leg control - the knob B's pane saved is in B's config.yaml"
step "ok: leg control - updates.auto-check flipped $was -> $want on B and the pane's save wrote it"

# --- 5. leg b->a: the press leaves for A, A boots and names itself --------
open_panel
assert_eq "$(current_row_name)" "$B_NAME" "leg b - the panel's current row is B"
poll_js "$(switch_row_js "$A_NAME")" 25 || die "B's panel never listed A as a switch row"
jsq "$(switch_click_js "$A_NAME")" >/dev/null 2>&1
poll_js "location.origin==='$A_URL'" 40 \
  || die "the switch never left B for A (origin: $(current_origin), bar: [$(bar_name)])"
step "ok: leg b->a - the tab left B for $A_URL"
wait_booted 30 || die "A's page never published its boot marker on the way back"
poll_js "$(bar_names_js "$A_NAME")" 30 \
  || die "A's bar does not name A after the return (bar: [$(bar_name)])"
step "ok: leg b->a - A booted and the bar names A [$A_NAME]"

# --- 6. leg persist: B kept the knob, A never took it --------------------
b_wire=$(wire_knob "$B_URL" "updates.auto_check")
assert_eq "$b_wire" "$want" "leg persist - B's own /settings still answers the knob after the return to A"
assert_eq "$(b_conf_auto_check)" "$want" "leg persist - B's config.yaml still carries it"
a_wire=$(wire_knob "$A_URL" "updates.auto_check")
assert_ne "$a_wire" "$want" "leg persist - lane A's own knob never moved (B's change is B's)"
step "ok: leg persist - B answers [$b_wire] and A answers [$a_wire]"

# --- 7. leg list: the saved-instance wire is unchanged, last-used moved ---
curl -s "$A_URL/instances" > "$A_AFTER"
cmp -s "$A_SEEDED" "$A_AFTER" \
  || die "lane A's saved-instance wire changed across the walk (before: $(tr -d '\r\n' < "$A_SEEDED"), after: $(tr -d '\r\n' < "$A_AFTER"))"
step "ok: leg list - lane A's saved-instance wire is byte-identical across the walk ($(wc -c < "$A_AFTER" | tr -d ' ') bytes)"

jsq 'localStorage.getItem("omega.instances")||""' 2>&1 | tail -1 > "$CACHE_RAW"
report=$(cache_report) || die "leg list - the client never moved its last-used marker to B [$report]"
step "ok: leg list - the client cache's last-used names B [$report]"

open_panel
poll_js "$(row_last_used_js "$B_NAME")" 20 \
  || die "the panel's last-used marker did not move onto B"
step "ok: leg list - the panel paints last-used on B"

assert_no_console_errors
step "123-instance-roundtrip: green"
