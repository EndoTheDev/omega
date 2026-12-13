#!/bin/bash
# records-restart.journey - a chat's model-call records leave the session file and
# survive a restart of the process.
#
# Every other recipe drives the shared lane. This one RESTARTS the process, so it
# boots its own: a private OMEGA_HOME under the host's temp dir, the mock provider
# (deterministic, no network, so the nightly's no-model lane runs it too), a free
# port, and the binary at $OMEGA_BIN (default bin/omega - build it first).
#
# The pins, in order:
#   a. a real call lands in data/records/<chat>.jsonl and NOT in the session file
#      (the session file keeps the conversation only);
#   b. the process is restarted HARD, the chat is opened in the browser, and the
#      received view answers from the records file: the scoped read returns the
#      calls, and the ring-backed unscoped read answers them too (the seed) - the
#      panel's ring starts empty at boot, so the unscoped read is the restart proof;
#   c. deleting the chat removes its records file.
#
# The panel PANE needs the Settings switch to mount, so this recipe grades the panel's
# own received view (GET /developer/captures) and the ring behind it over HTTP
# against the same private lane, after the chat is opened in the browser by clicking
# its sidebar row like a customer.
. "${JROOT:?run must export JROOT}/lib.sh"

OMEGA_BIN="${OMEGA_BIN:-$JROOT/../../bin/omega}"
[ -x "$OMEGA_BIN" ] || die "no omega binary at $OMEGA_BIN - build it (./build.sh) or set OMEGA_BIN"

ROOT=$(mktemp -d "${TMPDIR:-/tmp}/omega-records-XXXXXX") || die "mktemp failed"
# Native tools (the binary) need a native path on Windows hosts; cygpath is MSYS-only.
NROOT="$ROOT"
if command -v cygpath >/dev/null 2>&1; then NROOT=$(cygpath -m "$ROOT"); fi
HOME_DIR="$NROOT/home"
LOG="$ROOT/serve.log"
SERVE_PID=""
PORT=""
BASE=""
SID=""

serve_stop() {
  [ -n "$SERVE_PID" ] || return 0
  kill -TERM "$SERVE_PID" 2>/dev/null || true
  local i=0
  while [ "$i" -lt 40 ]; do
    curl -s -m 1 "$BASE/health" >/dev/null 2>&1 || return 0
    sleep 0.25
    i=$((i + 1))
  done
  kill -9 "$SERVE_PID" 2>/dev/null || true
  sleep 0.5   # recipe-lint: allow fixed-sleep - process death: the port is graded by the caller's next health read, and this pause only gives the reaped process's listener time to close
  return 0
}

cleanup() {
  serve_stop
  [ -n "$SID" ] && [ -n "$BASE" ] && curl -s -m 2 -X DELETE "$BASE/sessions/$SID" >/dev/null 2>&1 || true
  rm -rf "$ROOT" 2>/dev/null || true
}
trap cleanup EXIT

# boot_lane <port> [fresh]: start the private home on that port and wait for /health. A
# port another process holds never answers OUR health, so the boot fails clean and the
# caller picks the next one. `fresh` wipes the home first (a port probe); a restart keeps
# it, because the restart is the thing under test.
boot_lane() {
  local port="$1" fresh="${2:-1}"
  PORT="$port"
  BASE="http://127.0.0.1:$port"
  if [ "$fresh" = "1" ]; then rm -rf "$HOME_DIR"; fi
  mkdir -p "$HOME_DIR/config"
  cat >"$HOME_DIR/config/config.yaml" <<YAML
provider:
  model_name: mock-1
  serving: default
  instances:
    - name: default
      type: mock
server:
  port: $port
YAML
  OMEGA_HOME="$HOME_DIR" "$OMEGA_BIN" serve --config "$HOME_DIR/config/config.yaml" >>"$LOG" 2>&1 &
  SERVE_PID=$!
  local i=0
  while [ "$i" -lt 120 ]; do
    if ! kill -0 "$SERVE_PID" 2>/dev/null; then return 1; fi
    if curl -s -m 1 "$BASE/health" 2>/dev/null | grep -q '"status":"ok"'; then return 0; fi
    sleep 0.5
    i=$((i + 1))
  done
  return 1
}

booted=0
for candidate in $((18100 + ($$ % 200))) $((18300 + ($$ % 200))) 18477 18539; do
  if boot_lane "$candidate"; then booted=1; break; fi
  serve_stop
  SERVE_PID=""
done
[ "$booted" = "1" ] || die "the private omega lane never answered /health on its own home (log: $LOG)"
step "ok: private lane up on $BASE (home $HOME_DIR)"
JOURNEY_BASE_URL="$BASE"
export JOURNEY_BASE_URL

# --- 1: a real call records itself -------------------------------------------
TAG="$(date +%s)-$$"
SID="jrn-records-$TAG"
resp=$(curl -s -X POST "$BASE/sessions" -H 'Content-Type: application/json' -d "{\"id\":\"$SID\"}")
case "$resp" in *"$SID"*) ;; *) die "POST /sessions answered no id: $resp" ;; esac
SEEDTEXT="journey records restart $TAG"
curl -s -X POST "$BASE/chat" -H 'Content-Type: application/json' \
  -d "{\"session_id\":\"$SID\",\"messages\":[{\"role\":\"user\",\"content\":\"$SEEDTEXT\"}]}" \
  --max-time 60 >/dev/null || true

RECORD_FILE="$HOME_DIR/data/records/$SID.jsonl"
i=0
while [ "$i" -lt 120 ]; do
  if [ -f "$RECORD_FILE" ] && [ "$(grep -c '"kind":"record"' "$RECORD_FILE" 2>/dev/null || true)" -ge 1 ]; then break; fi
  sleep 0.5
  i=$((i + 1))
done
[ -f "$RECORD_FILE" ] || die "no records file after the call: $RECORD_FILE"
RECORDS=$(grep -c '"kind":"record"' "$RECORD_FILE" 2>/dev/null || true)
[ "${RECORDS:-0}" -ge 1 ] || die "the records file holds no record line: $RECORD_FILE"
step "ok: $RECORDS record line(s) in data/records/$SID.jsonl"

SESSION_FILE="$HOME_DIR/data/sessions/$SID.jsonl"
[ -f "$SESSION_FILE" ] || die "no session file: $SESSION_FILE"
STRAY=$(grep -c '"kind":"capture"' "$SESSION_FILE" 2>/dev/null || true)
assert_eq "${STRAY:-0}" "0" "the call never lands in the session file (the conversation's file only)"
grep -q "\"request_bytes\":[1-9]" "$RECORD_FILE" || die "the record carries no request size: $RECORD_FILE"
grep -q "\"answer_bytes\":[1-9]" "$RECORD_FILE" || die "the record carries no answer size: $RECORD_FILE"
grep -q '"status":"ok"' "$RECORD_FILE" || die "the record of a completed call is not marked ok: $RECORD_FILE"
grep -q "\"session\":\"$SID\"" "$RECORD_FILE" || die "the record does not name the chat: $RECORD_FILE"
step "ok: the record carries its sizes, its provider envelope and the chat"

# the run is over before the hard restart, so the restart cannot be blamed on a
# call that was still landing
i=0
while [ "$i" -lt 240 ]; do
  case "$(curl -s -m 2 "$BASE/sessions/$SID/transcript")" in
    *'"running":false'*) break ;;
  esac
  sleep 0.5
  i=$((i + 1))
done

# --- 2: a HARD restart, then the chat opens and its records come back --------
RECORDS_BEFORE=$(cat "$RECORD_FILE")
serve_stop
SERVE_PID=""
LANE_PORT="$PORT"
boot_lane "$LANE_PORT" 0 || die "the lane did not come back on port $LANE_PORT after the restart (log: $LOG)"
step "ok: lane restarted on the same home and port"

# The restart must not rewrite what landed. A later detached call (title generation is its
# own model call) may APPEND - that is a new record, not a changed one.
case "$(cat "$RECORD_FILE")" in
  "$RECORDS_BEFORE"*) ;;
  *) die "the restart changed the records already on disk" ;;
esac

open_app
wait_booted 30 || die "the restarted lane's SPA never booted"

# open the chat like a customer: its sidebar row
LABEL="(journey) records restart $TAG"
label_journey_session "$SID" "$LABEL"
ab reload >/dev/null 2>&1 || true
wait_booted 30 || die "the SPA never re-booted for the session row"
open_journey_row "$LABEL"
poll_js "location.pathname.indexOf('/chat/') === 0" 20 \
  || die "the chat never opened at /chat/<id>"
step "ok: the old chat opens after the restart"

# the received view, read from the page's own origin: the chat's records answer
scoped=$(curl -s -m 5 "$BASE/developer/captures?session=$SID&limit=64")
case "$scoped" in
  *'"source":"session"'*) ;;
  *) die "the received view did not answer from the chat's durable copy: ${scoped:0:300}" ;;
esac
got=$(printf '%s' "$scoped" | grep -o '"id":"cap-[^"]*"' | wc -l | tr -d ' ')
[ "${got:-0}" -ge 1 ] || die "the received view returned no records after the restart: ${scoped:0:300}"
case "$scoped" in
  *"$SEEDTEXT"*) ;;
  *) die "the request did not survive the restart (the seed text is not in the received view)" ;;
esac
case "$scoped" in
  *'"status":"ok"'*) ;;
  *) die "the answer's status did not survive the restart" ;;
esac
step "ok: the received view returned $got record(s) with the request and the answer"

# the ring: the unscoped read answers what the chat open seeded, so the panel's live
# views work after a restart instead of starting empty
live=$(curl -s -m 5 "$BASE/developer/captures")
case "$live" in
  *'"source":"live"'*) ;;
  *) die "the unscoped read did not answer from the live ring: ${live:0:300}" ;;
esac
buffered=$(printf '%s' "$live" | sed -n 's/.*"buffered":\([0-9][0-9]*\).*/\1/p')
[ "${buffered:-0}" -ge 1 ] || die "the ring is still empty after the chat was opened (buffered=${buffered:-0}) - the seed did not run"
step "ok: opening the chat seeded the ring ($buffered record(s) in memory)"

# --- 3: deleting the chat takes its records with it --------------------------
code=$(curl -s -o /dev/null -w '%{http_code}' -X DELETE "$BASE/sessions/$SID")
case "$code" in 200|204) ;; *) die "DELETE /sessions/$SID answered $code" ;; esac
[ ! -e "$RECORD_FILE" ] || die "the records file survived the chat's deletion: $RECORD_FILE"
step "ok: deleting the chat removed data/records/$SID.jsonl"

SID=""
assert_no_console_errors
step "ok: records-restart complete"
