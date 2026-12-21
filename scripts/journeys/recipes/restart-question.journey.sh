#!/bin/bash
# restart-question.journey - a question to the human, and the unfinished run behind it,
# survive a restart of omega.
#
# This recipe RESTARTS the process, so it boots its own lane: a private OMEGA_HOME under the
# host's temp dir, the mock provider (deterministic, no network), a free port and the binary
# at $OMEGA_BIN (default bin/omega - build it first). The mock answers a user line
# "!tool <name> <json>" with exactly that call, which is how a run asks for approval here
# without a model.
#
# The pins, in order:
#   a. a run asks for approval: the card on the wire carries the exact command he was shown
#      and its issued time, and the command has NOT run while the card waits;
#   b. the process is killed HARD while the run waits and booted again on the same home: the
#      card is back with the SAME id and the SAME issued time and carries no expiry - a
#      question that survived a restart never expires - and the restarted lane starts no run
#      by itself (a waiting question alone answers no Continue line);
#   c. the answer runs exactly that command, once (the marker file holds one line), the agent
#      continues by itself, the card settles, and the chat holds one resume note;
#   d. the same for a verdict card: asked, killed, re-shown, answered - the tool result
#      carries the recorded answer and the agent continues;
#   e. a kill AFTER the answer, while the approved command is still running: the restarted
#      lane starts no run by itself; the read-only cut-run question answers true and the
#      Continue click (POST /sessions/{id}/resume) lands the interrupted result carrying the
#      decision with the resume note, and the command does not run a second time (the marker
#      file still holds one line).
#
# The kill is SIGKILL on purpose: a graceful stop cancels the waiting turn and persists a
# failed result (the pre-change behavior), so only a crash reproduces the gap this round
# closes.
#
# recipe-lint: allow no-browser - the card, the answer and the resume are all wire facts
# (GET /verdicts, POST /verdicts, GET /sessions/{id}/transcript) plus one file the approved
# command writes; the browser renders the same reads, and the suite never attaches a page
# here, so this recipe's lane leaves nothing behind to clean.
. "${JROOT:?run must export JROOT}/lib.sh"

OMEGA_BIN="${OMEGA_BIN:-$JROOT/../../bin/omega}"
[ -x "$OMEGA_BIN" ] || die "no omega binary at $OMEGA_BIN - build it (./build.sh) or set OMEGA_BIN"

ROOT=$(mktemp -d "${TMPDIR:-/tmp}/omega-restart-XXXXXX") || die "mktemp failed"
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
    kill -0 "$SERVE_PID" 2>/dev/null || return 0
    sleep 0.25
    i=$((i + 1))
  done
  kill -9 "$SERVE_PID" 2>/dev/null || true
  return 0
}

# serve_kill_hard is the restart under test: no shutdown path, the process simply dies with
# its waiting turn.
serve_kill_hard() {
  [ -n "$SERVE_PID" ] || return 0
  kill -9 "$SERVE_PID" 2>/dev/null || true
  local i=0
  while [ "$i" -lt 40 ]; do
    kill -0 "$SERVE_PID" 2>/dev/null || return 0
    sleep 0.1
    i=$((i + 1))
  done
  return 0
}

cleanup() {
  serve_stop
  [ -n "$SID" ] && [ -n "$BASE" ] && curl -s -m 2 -X DELETE "$BASE/sessions/$SID" >/dev/null 2>&1 || true
  # JOURNEY_KEEP=1 leaves the home and the serve log for a debugger (never set by the suite).
  [ "${JOURNEY_KEEP:-0}" = "1" ] && return 0
  rm -rf "$ROOT" 2>/dev/null || true
}
trap cleanup EXIT

# boot_lane <port> [fresh]: start the private home on that port and wait for /health. A port
# another process holds never answers OUR health. `fresh` wipes the home first; a restart
# keeps it, because the restart is the thing under test.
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
trust:
  approval:
    mode: manual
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
for candidate in $((18100 + ($$ % 200))) $((18300 + ($$ % 200))) 18467 18529; do
  if boot_lane "$candidate"; then booted=1; break; fi
  serve_stop
  SERVE_PID=""
done
[ "$booted" = "1" ] || die "the private omega lane never answered /health on its own home (log: $LOG)"
step "ok: private lane up on $BASE (home $HOME_DIR)"

TAG="$(date +%s)-$$"
MARKER="$HOME_DIR/approve-marker.txt"

# --- a: a run asks for approval, and the command does not run while it waits ----------
SID="jrn-restart-$TAG"
resp=$(curl -s -X POST "$BASE/sessions" -H 'Content-Type: application/json' -d "{\"id\":\"$SID\"}")
case "$resp" in *"$SID"*) ;; *) die "POST /sessions answered no id: $resp" ;; esac

CMD="echo omega-approve-$TAG >> $MARKER"
printf '{"session_id":"%s","messages":[{"role":"user","content":"!tool shell.run {\\"command\\":\\"%s\\"}"}]}' \
  "$SID" "$CMD" >"$NROOT/chat.json"
curl -s -X POST "$BASE/chat" -H 'Content-Type: application/json' -d @"$NROOT/chat.json" --max-time 20 >/dev/null || true

poll_http "$BASE/sessions/$SID/verdicts" "omega-approve-$TAG" 30 \
  || die "no approval card appeared for the run (log: $LOG)"
CARDS="$(curl -s -m 5 "$BASE/sessions/$SID/verdicts")"
case "$CARDS" in
  *'"expires_at":0'*) die "a live approval card carries no timer - the configured timer is the rule in a live session: ${CARDS:0:300}" ;;
  *) ;;
esac
ISSUED=$(printf '%s' "$CARDS" | sed -n 's/.*"issued_at":\([0-9][0-9]*\).*/\1/p')
CARD_ID=$(printf '%s' "$CARDS" | sed -n 's/.*"id":"\([^"]*\)".*/\1/p')
[ -n "$CARD_ID" ] && [ -n "$ISSUED" ] || die "the card names no id/issued time: ${CARDS:0:300}"
[ ! -e "$MARKER" ] || die "the command ran while the card still waited: $MARKER"
step "ok: the card shows the command and its issued time ($ISSUED), and nothing ran"

# --- b: a HARD restart, and the question is back -------------------------------------
serve_kill_hard
SERVE_PID=""
boot_lane "$PORT" 0 || die "the lane did not come back on port $PORT after the kill (log: $LOG)"
step "ok: the lane came back on the same home after a hard kill"

# The restarted lane starts no run by itself: the waiting question is the only trace, so it
# answers no Continue line and the chat gains no resume note or interrupted result.
poll_http "$BASE/sessions/$SID/resume" '"cut_run":false' 30 \
  || die "a waiting question alone answered a Continue line (log: $LOG)"
curl -s -m 5 "$BASE/sessions/$SID" | grep -q '"running":false' \
  || die "the restarted lane started a run by itself after the hard kill (log: $LOG)"
if curl -s -m 5 "$BASE/sessions/$SID/transcript" | grep -q "the run resumed after a restart"; then
  die "the restarted lane wrote a resume note before any answer or Continue (log: $LOG)"
fi

poll_http "$BASE/sessions/$SID/verdicts" "omega-approve-$TAG" 30 \
  || die "the question did not survive the restart (log: $LOG)"
CARDS="$(curl -s -m 5 "$BASE/sessions/$SID/verdicts")"
assert_eq "$(printf '%s' "$CARDS" | sed -n 's/.*"id":"\([^"]*\)".*/\1/p')" "$CARD_ID" "the restarted card is the same card"
assert_eq "$(printf '%s' "$CARDS" | sed -n 's/.*"issued_at":\([0-9][0-9]*\).*/\1/p')" "$ISSUED" "the restarted card keeps its original time"
case "$CARDS" in
  *'"expires_at":0'*) ;;
  *) die "a question that survived a restart carries an expiry: ${CARDS:0:300}" ;;
esac
step "ok: a question that survived a restart never expires"

# --- c: the answer runs exactly that command, once, and the agent continues ----------
ANSWER=$(printf '{"card_id":"%s","option_index":1}' "$CARD_ID")
code=$(curl -s -o /dev/null -w '%{http_code}' -X POST "$BASE/sessions/$SID/verdicts" \
  -H 'Content-Type: application/json' -d "$ANSWER")
case "$code" in 200) ;; *) die "answering the card answered $code" ;; esac

poll_grep "$MARKER" "omega-approve-$TAG" 30 || die "the approved command never ran ($MARKER)"
LINES=$(grep -c "omega-approve-$TAG" "$MARKER" 2>/dev/null || true)
assert_eq "${LINES:-0}" "1" "the approved command ran exactly once"

poll_http "$BASE/sessions/$SID/transcript" '"kind":"tool_result"' 30 \
  || die "the resumed run never answered the call in the chat (log: $LOG)"
poll_http "$BASE/sessions/$SID/transcript" "omega-approve-$TAG" 30 \
  || die "the command's output never reached the chat (log: $LOG)"
poll_http "$BASE/sessions/$SID/transcript" "the run resumed after a restart" 30 \
  || die "the chat carries no resume note"
poll_http "$BASE/sessions/$SID/transcript" '"running":false' 30 \
  || die "the resumed run never finished"
case "$(curl -s -m 5 "$BASE/sessions/$SID/verdicts")" in
  *'"count":0'*) ;;
  *) die "the answered card is still pending" ;;
esac
step "ok: the answer ran the shown command, the agent continued, and the card settled"

# --- d: the same for a verdict card -------------------------------------------------
SID2="jrn-restart-$TAG-v"
resp=$(curl -s -X POST "$BASE/sessions" -H 'Content-Type: application/json' -d "{\"id\":\"$SID2\"}")
case "$resp" in *"$SID2"*) ;; *) die "POST /sessions answered no id: $resp" ;; esac
printf '{"session_id":"%s","messages":[{"role":"user","content":"!tool verdict.request {\\"title\\":\\"omega-verdict-%s\\",\\"options\\":[{\\"label\\":\\"yes\\"},{\\"label\\":\\"no\\"}]}"}]}' \
  "$SID2" "$TAG" >"$NROOT/chat2.json"
curl -s -X POST "$BASE/chat" -H 'Content-Type: application/json' -d @"$NROOT/chat2.json" --max-time 20 >/dev/null || true

poll_http "$BASE/sessions/$SID2/verdicts" "omega-verdict-$TAG" 30 \
  || die "no verdict card appeared (log: $LOG)"
CARDS2="$(curl -s -m 5 "$BASE/sessions/$SID2/verdicts")"
CARD2_ID=$(printf '%s' "$CARDS2" | sed -n 's/.*"id":"\([^"]*\)".*/\1/p')
CARD2_ISSUED=$(printf '%s' "$CARDS2" | sed -n 's/.*"issued_at":\([0-9][0-9]*\).*/\1/p')
[ -n "$CARD2_ID" ] || die "the verdict card names no id: ${CARDS2:0:300}"

serve_kill_hard
SERVE_PID=""
boot_lane "$PORT" 0 || die "the lane did not come back on port $PORT after the second kill (log: $LOG)"
poll_http "$BASE/sessions/$SID2/verdicts" "omega-verdict-$TAG" 30 \
  || die "the verdict card did not survive the restart (log: $LOG)"
CARDS2="$(curl -s -m 5 "$BASE/sessions/$SID2/verdicts")"
assert_eq "$(printf '%s' "$CARDS2" | sed -n 's/.*"id":"\([^"]*\)".*/\1/p')" "$CARD2_ID" "the restarted verdict card is the same card"
assert_eq "$(printf '%s' "$CARDS2" | sed -n 's/.*"issued_at":\([0-9][0-9]*\).*/\1/p')" "$CARD2_ISSUED" "the verdict card keeps its original time"

code=$(curl -s -o /dev/null -w '%{http_code}' -X POST "$BASE/sessions/$SID2/verdicts" \
  -H 'Content-Type: application/json' -d "{\"card_id\":\"$CARD2_ID\",\"option_index\":1}")
case "$code" in 200) ;; *) die "answering the verdict card answered $code" ;; esac
# The transcript renders no verdict rows, so the card id can only appear inside the answer's
# tool result - the proof that the recorded decision reached the agent.
poll_http "$BASE/sessions/$SID2/transcript" "$CARD2_ID" 30 \
  || die "the answered verdict never reached the agent as its tool result (log: $LOG)"
poll_http "$BASE/sessions/$SID2/transcript" "the run resumed after a restart" 30 \
  || die "the resumed verdict run left no resume note"
poll_http "$BASE/sessions/$SID2/transcript" '"running":false' 30 \
  || die "the resumed verdict run never finished"
case "$(curl -s -m 5 "$BASE/sessions/$SID2/verdicts")" in
  *'"count":0'*) ;;
  *) die "the answered verdict card is still pending" ;;
esac
step "ok: the verdict answer survived the restart and reached the agent"

# --- e: a kill AFTER the answer never runs the decided command twice ------------------
# The record persists before the gate wakes the command, so "answered, no result" is the
# transcript's state for the WHOLE duration of the approved work. A restart must treat that as
# "may have run" and land the interrupted result, never the command again.
SID3="jrn-restart-$TAG-k"
resp=$(curl -s -X POST "$BASE/sessions" -H 'Content-Type: application/json' -d "{\"id\":\"$SID3\"}")
case "$resp" in *"$SID3"*) ;; *) die "POST /sessions answered no id: $resp" ;; esac
MARKER3="$HOME_DIR/answer-kill-marker.txt"
# The command writes its marker FIRST and then sleeps, so the marker proves the answer started
# the work while the kill still lands inside it. cmd has no sleep: a loopback ping is one
# second per hop; unix has sleep.
case "$(uname -s 2>/dev/null)" in
  MINGW*|MSYS*|CYGWIN*)
    CMD3="echo omega-answer-kill-$TAG >> $MARKER3 & ping -n 20 127.0.0.1 >nul"
    ;;
  *)
    CMD3="echo omega-answer-kill-$TAG >> $MARKER3; sleep 20"
    ;;
esac
printf '{"session_id":"%s","messages":[{"role":"user","content":"!tool shell.run {\\"command\\":\\"%s\\"}"}]}' \
  "$SID3" "$CMD3" >"$NROOT/chat3.json"
curl -s -X POST "$BASE/chat" -H 'Content-Type: application/json' -d @"$NROOT/chat3.json" --max-time 20 >/dev/null || true

poll_http "$BASE/sessions/$SID3/verdicts" "omega-answer-kill-$TAG" 30 \
  || die "no approval card appeared for the kill-after-answer run (log: $LOG)"
CARD3_ID=$(curl -s -m 5 "$BASE/sessions/$SID3/verdicts" | sed -n 's/.*"id":"\([^"]*\)".*/\1/p')
[ -n "$CARD3_ID" ] || die "the kill-after-answer card names no id"
code=$(curl -s -o /dev/null -w '%{http_code}' -X POST "$BASE/sessions/$SID3/verdicts" \
  -H 'Content-Type: application/json' -d "{\"card_id\":\"$CARD3_ID\",\"option_index\":1}")
case "$code" in 200) ;; *) die "answering the kill-after-answer card answered $code" ;; esac
poll_grep "$MARKER3" "omega-answer-kill-$TAG" 30 \
  || die "the approved command never started before the kill ($MARKER3)"
serve_kill_hard
SERVE_PID=""
boot_lane "$PORT" 0 || die "the lane did not come back after the kill inside the command (log: $LOG)"

# The restarted lane starts no run by itself: the cut run waits for the operator's Continue
# click, reached through the read-only cut-run question and the POST route.
curl -s -m 5 "$BASE/sessions/$SID3" | grep -q '"running":false' \
  || die "the restarted lane started a run by itself after the kill inside the command (log: $LOG)"
if curl -s -m 5 "$BASE/sessions/$SID3/transcript" | grep -q "interrupted"; then
  die "the restarted lane landed an interrupted result before Continue (log: $LOG)"
fi
if curl -s -m 5 "$BASE/sessions/$SID3/transcript" | grep -q "the run resumed after a restart"; then
  die "the restarted lane wrote a resume note before Continue (log: $LOG)"
fi
poll_http "$BASE/sessions/$SID3/resume" '"cut_run":true' 30 \
  || die "the cut run answered no cut_run line before Continue (log: $LOG)"
code=$(curl -s -o /dev/null -w '%{http_code}' -X POST "$BASE/sessions/$SID3/resume")
case "$code" in 200) ;; *) die "POST /sessions/$SID3/resume (Continue) answered $code" ;; esac
step "ok: the restarted lane stayed quiet until the Continue click"

poll_http "$BASE/sessions/$SID3/transcript" "interrupted" 30 \
  || die "Continue landed no interrupted result for the decided call (log: $LOG)"
poll_http "$BASE/sessions/$SID3/transcript" "the run resumed after a restart" 30 \
  || die "the kill-after-answer run left no resume note"
poll_http "$BASE/sessions/$SID3/transcript" '"running":false' 30 \
  || die "the kill-after-answer run never finished"
poll_http "$BASE/sessions/$SID3/resume" '"cut_run":false' 30 \
  || die "the cut-run line survived Continue"
LINES3=$(grep -c "omega-answer-kill-$TAG" "$MARKER3" 2>/dev/null || true)
assert_eq "${LINES3:-0}" "1" "the decided command ran exactly once across the kill"
case "$(curl -s -m 5 "$BASE/sessions/$SID3/verdicts")" in
  *'"count":0'*) ;;
  *) die "the answered kill-after-answer card is still pending" ;;
esac
step "ok: an answer that landed before a hard kill did not run its command twice"

step "ok: restart-question complete"
