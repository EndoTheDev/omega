#!/usr/bin/env bash
set -uo pipefail

# tick-log-append_test.sh - fixture proofs for scripts/tick-log-append.sh.
# Run: bash scripts/tick-log-append_test.sh
#
# The SUT exists because a hand-written tick pass put a `cp` in the append chain
# on 2026-12-01 and silently replaced the log with a shorter copy. So the
# acceptance case is NOT "the append works" - it is "a truncation in the chain
# goes red in the same command". Cases:
#
#   T1 the receipt and the growth: delta == the block's own byte count, and the
#      appended bytes are the block's bytes;
#   T2 a truncation injected between the pre-read and the write is caught
#      (rc 1, no APPEND line), and a replacement whose byte arithmetic
#      ACCIDENTALLY agrees is caught by file identity;
#   T3 refusals: symlinked target, directory, missing target, empty block, a log
#      whose tail has no newline - each rc 2 and the log untouched;
#   T4 --check in both directions: a well-formed log passes; a cut block, a
#      header-less block, a non-ISO header, an empty log and a stale block
#      (--max-age) all fail;
#   T5 static pins on the SUT: no cp/mv/install in code, the one write is an
#      append, and the growth + identity assertions are still there;
#   T6 --reconcile against a fixture registry: one stub per completed fire whose
#      window holds no real header, nothing for a logged fire, a non-completed
#      fire, another job's fire or a fire older than the log itself, a second run
#      appends nothing, the registry is opened read-only, and a stub's fresh
#      header keeps --max-age green. Nothing is appended for a fire whose window
#      has not closed yet (finished_at + 420s in the future) - a pass's own block
#      lands after its registry row. The header-shape cases pin the reading of
#      what the log actually holds: a `Z` label carrying local wall time, a `Z`
#      label carrying true UTC, a `(local HH:MM:SS)` annotation with no offset, a
#      minute-precision label, a real block whose prose mentions RECONSTRUCTED,
#      and three headers whose `tick` runs straight into the body
#      (`tickPASS START ...`, `tickPASS SHAPE: ...`, `tick-addendum`) - each of
#      those witnesses its own fire, never a stub.
#
# Fault injection is a PATH shim for `cat` (the SUT's only external write verb):
# it truncates or swaps the target the way a bad chain would, then execs the
# real cat. No sleeps, no races.

SUT_DIR="$(cd "$(dirname "$0")" && pwd)"
SUT="$SUT_DIR/tick-log-append.sh"

pass=0
fail=0
skip=0
ok() { pass=$((pass + 1)); }
bad() {
  fail=$((fail + 1))
  echo "FAIL: $1" >&2
}
skipped() {
  skip=$((skip + 1))
  echo "SKIP: $1" >&2
}

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

ERR="$TMP/stderr"
OUT=''
RC=0

run() { # <log-target> <args...>
  local target=$1
  shift
  : >"$ERR"
  OUT=$(FACTORY_TICK_LOG="$target" bash "$SUT" "$@" 2>"$ERR")
  RC=$?
}

# --- fixtures --------------------------------------------------------------

BLOCK_TS='2026-12-01T21:00:00+07:00'

# make_block <path> [<ts>]: the block-file shape the tick writes.
make_block() {
  local path=$1 ts=${2:-$BLOCK_TS}
  {
    printf '==== %s tick\n' "$ts"
    printf 'BOARD: 3 ready, 0 running.\n'
    printf 'LANE: :8098 healthy.\n'
    printf '==== end\n'
  } >"$path"
}

# make_log <path> [<ts>]: a closed log with one prior block.
make_log() {
  local path=$1 ts=${2:-'2026-12-01T20:00:00+07:00'}
  make_block "$path" "$ts"
}

bytes() { wc -c <"$1" | tr -d '[:space:]'; }

BLOCK="$TMP/block.txt"
make_block "$BLOCK"
BLOCK_BYTES=$(bytes "$BLOCK")

# --- T1: the receipt and the growth ---------------------------------------

LOG="$TMP/t1.log"
make_log "$LOG"
pre=$(bytes "$LOG")
run "$LOG" "$BLOCK"
post=$(bytes "$LOG")
[ "$RC" -eq 0 ] && ok || bad "T1a: a clean append exited $RC (stderr: $(cat "$ERR"))"
[ "$OUT" = "APPEND $pre -> $post (+$BLOCK_BYTES)" ] && ok \
  || bad "T1b: receipt was '$OUT', wanted 'APPEND $pre -> $post (+$BLOCK_BYTES)'"
[ "$post" -eq $((pre + BLOCK_BYTES)) ] && ok \
  || bad "T1c: log grew $pre -> $post, not by the block's $BLOCK_BYTES bytes"
tail -c "$BLOCK_BYTES" "$LOG" | cmp -s - "$BLOCK" && ok \
  || bad 'T1d: the appended tail is not the block byte for byte'
[ "$(grep -c '^==== end$' "$LOG")" -eq 2 ] && ok \
  || bad 'T1e: the log does not carry both block terminators'

# a second append still grows by exactly the block (no separator, no copy)
pre=$post
run "$LOG" "$BLOCK"
post=$(bytes "$LOG")
[ "$RC" -eq 0 ] && [ "$post" -eq $((pre + BLOCK_BYTES)) ] && ok \
  || bad "T1f: a second append exited $RC and grew $pre -> $post"

# --- T2: a bad write in the chain goes red ---------------------------------

# The shim: `cat` (the SUT's only write verb) damages the target first.
SHIM_DIR="$TMP/shim"
REAL_CAT="$(command -v cat)"
mkdir -p "$SHIM_DIR"
cat >"$SHIM_DIR/cat" <<SHIM
#!/usr/bin/env bash
case "\${TICK_TEST_FAULT:-}" in
  truncate) : >"\$TICK_TEST_TARGET" ;;
  replace)
    head -c "\$TICK_TEST_REPLACE_SIZE" /dev/zero >"\$TICK_TEST_TARGET.new" &&
      mv -f "\$TICK_TEST_TARGET.new" "\$TICK_TEST_TARGET"
    ;;
esac
exec "$REAL_CAT" "\$@"
SHIM
chmod +x "$SHIM_DIR/cat"

run_faulty() { # <target> <fault> <args...>; REPLACE_SIZE sizes the replace fault
  local target=$1 fault=$2
  shift 2
  : >"$ERR"
  OUT=$(TICK_TEST_FAULT="$fault" TICK_TEST_TARGET="$target" TICK_TEST_REPLACE_SIZE="${REPLACE_SIZE:-}" \
    PATH="$SHIM_DIR:$PATH" FACTORY_TICK_LOG="$target" bash "$SUT" "$@" 2>"$ERR")
  RC=$?
}

# T2a: truncated between the pre-read and the append - the incident's shape.
LOG="$TMP/t2a.log"
make_log "$LOG"
pre=$(bytes "$LOG")
run_faulty "$LOG" truncate "$BLOCK"
[ "$RC" -eq 1 ] && ok || bad "T2a: a truncating write exited $RC, not 1"
[ -z "$OUT" ] && ok || bad "T2a: a failed append still printed a receipt ('$OUT')"
grep -q "did not grow by the block's own byte count" "$ERR" && ok \
  || bad "T2a: the failure was not named (stderr: $(cat "$ERR"))"
grep -q "before: $pre bytes" "$ERR" && ok \
  || bad "T2a: the pre-append size was not reported (stderr: $(cat "$ERR"))"

# T2b: replaced by a file whose size makes delta == block bytes - the case only
# file identity can catch.
LOG="$TMP/t2b.log"
make_log "$LOG"
pre=$(bytes "$LOG")
REPLACE_SIZE=$((pre + BLOCK_BYTES))
if [ -n "$(stat -c '%d:%i' "$LOG" 2>/dev/null || stat -f '%d:%i' "$LOG" 2>/dev/null)" ]; then
  run_faulty "$LOG" replace "$BLOCK"
  # Did the swap actually land? A host that refuses a rename over an open file
  # never injected the fault, and a "pass" there would assert nothing.
  if [ "$(head -c 4 "$LOG" | tr -d '\0' | wc -c | tr -d '[:space:]')" = '0' ]; then
    [ "$RC" -eq 1 ] && ok || bad "T2b: a silently replaced log exited $RC, not 1"
    grep -q 'replaced mid-append' "$ERR" && ok \
      || bad "T2b: the replacement was not named (stderr: $(cat "$ERR"))"
    grep -q 'byte arithmetic agreed' "$ERR" && ok \
      || bad "T2b: the matching arithmetic was not reported (stderr: $(cat "$ERR"))"
    [ "$(bytes "$LOG")" -eq $((pre + BLOCK_BYTES)) ] && ok \
      || bad 'T2b: the fixture did not reproduce the arithmetic collision'
    # and the guard leaves a receipt-free exit - a chain cannot read it as a pass
    [ -z "$OUT" ] && ok || bad "T2b: a failed append still printed a receipt ('$OUT')"
  else
    skipped 'T2b: this host refused the mid-run rename, so the fault never fired'
  fi
else
  skipped 'T2b: this host has no stat (no file identity to test)'
fi

# --- T3: refusals, with the log left alone ---------------------------------

LOG="$TMP/t3.log"
make_log "$LOG"
before_sum=$(cksum <"$LOG")

LINK="$TMP/t3-link.log"
# A copy-the-file `ln -s` (cygwin's default) is not a link at all, so try the
# native-symlink switches before declaring the case untestable here.
try_symlink() { # <to> <at>
  local to=$1 at=$2
  ln -s "$to" "$at" 2>/dev/null
  if [ -L "$at" ]; then return 0; fi
  rm -f "$at"
  MSYS=winsymlinks:nativestrict ln -s "$to" "$at" 2>/dev/null
  if [ -L "$at" ]; then return 0; fi
  rm -f "$at"
  CYGWIN=winsymlinks:nativestrict ln -s "$to" "$at" 2>/dev/null
  if [ -L "$at" ]; then return 0; fi
  rm -f "$at"
  return 1
}

if try_symlink "$LOG" "$LINK"; then
  run "$LINK" "$BLOCK"
  [ "$RC" -eq 2 ] && ok || bad "T3a: a symlinked target exited $RC, not 2"
  grep -q 'is a symlink' "$ERR" && ok \
    || bad "T3a: the refusal did not name the symlink (stderr: $(cat "$ERR"))"
  [ "$(cksum <"$LOG")" = "$before_sum" ] && ok \
    || bad 'T3a: the real file behind the symlink was written anyway'
else
  skipped 'T3a: this host cannot create a symlink'
fi

run "$TMP" "$BLOCK"
[ "$RC" -eq 2 ] && ok || bad "T3b: a directory target exited $RC, not 2"
grep -q 'is a directory' "$ERR" && ok \
  || bad "T3b: the refusal did not name the directory (stderr: $(cat "$ERR"))"

run "$TMP/t3-missing.log" "$BLOCK"
[ "$RC" -eq 2 ] && ok || bad "T3c: a missing target exited $RC, not 2"
[ ! -e "$TMP/t3-missing.log" ] && ok || bad 'T3c: the guard created the log it was told to append to'

: >"$TMP/t3-empty-block.txt"
run "$LOG" "$TMP/t3-empty-block.txt"
[ "$RC" -eq 2 ] && ok || bad "T3d: an empty block exited $RC, not 2"

LOG="$TMP/t3-nonl.log"
printf '==== %s tick\nno terminator, no trailing newline' "$BLOCK_TS" >"$LOG"
before_sum=$(cksum <"$LOG")
run "$LOG" "$BLOCK"
[ "$RC" -eq 2 ] && ok || bad "T3e: a log without a trailing newline exited $RC, not 2"
[ "$(cksum <"$LOG")" = "$before_sum" ] && ok \
  || bad 'T3e: the refusal appended anyway and fused the block onto the last line'

run "$LOG" --check extra-block.txt
[ "$RC" -eq 2 ] && ok || bad "T3f: --check with a block file exited $RC, not 2"

run "$LOG"
[ "$RC" -eq 2 ] && ok || bad "T3g: append mode with no block exited $RC, not 2"

# --- T4: --check in both directions ---------------------------------------

LOG="$TMP/t4-good.log"
make_log "$LOG"
make_block "$TMP/t4-second.txt" "$BLOCK_TS"
cat "$TMP/t4-second.txt" >>"$LOG"
size=$(bytes "$LOG")
run "$LOG" --check
[ "$RC" -eq 0 ] && ok || bad "T4a: a well-formed log failed --check ($RC: $(cat "$ERR"))"
[ "$OUT" = "CHECK OK $size bytes, newest $BLOCK_TS" ] && ok \
  || bad "T4a: receipt was '$OUT'"

# The fleet's own header carries a suffix after the word tick
# (`==== 2026-12-01T23:32:48Z tick (local 23:32:48 +07)`); a suffix must not
# read as a header-less block, and the receipt names the bare timestamp.
LOG="$TMP/t4-suffix.log"
make_log "$LOG" '2026-12-01T20:00:00+07:00'
printf '==== 2026-12-01T23:32:48Z tick (local 23:32:48 +07)\nBOARD: 1 running\n==== end\n' >>"$LOG"
run "$LOG" --check
[ "$RC" -eq 0 ] && ok || bad "T4a2: a suffixed header failed --check ($RC: $(cat "$ERR"))"
[ "$OUT" = "CHECK OK $(bytes "$LOG") bytes, newest 2026-12-01T23:32:48Z" ] && ok \
  || bad "T4a2: receipt was '$OUT'"

# a cut block: the final terminator never landed
LOG="$TMP/t4-cut.log"
make_log "$LOG"
printf '==== %s tick\nBOARD: 1 ready\n' '2026-12-01T22:00:00+07:00' >>"$LOG"
run "$LOG" --check
[ "$RC" -eq 1 ] && ok || bad "T4b: a cut block exited $RC, not 1"
grep -q 'newest block is unfinished' "$ERR" && ok \
  || bad "T4b: the cut was not named (stderr: $(cat "$ERR"))"

# header-less: terminated, but the block carries no header at all
LOG="$TMP/t4-noheader.log"
printf 'recovery notes, no header\n==== end\n' >"$LOG"
run "$LOG" --check
[ "$RC" -eq 1 ] && ok || bad "T4c: a header-less block exited $RC, not 1"
grep -q 'has no header' "$ERR" && ok \
  || bad "T4c: the missing header was not named (stderr: $(cat "$ERR"))"

# a header that is not an ISO timestamp
LOG="$TMP/t4-noniso.log"
printf '==== yesterday tick\nBOARD: 1 ready\n==== end\n' >"$LOG"
run "$LOG" --check
[ "$RC" -eq 1 ] && ok || bad "T4d: a non-ISO header exited $RC, not 1"
grep -q 'not an ISO timestamp' "$ERR" && ok \
  || bad "T4d: the bad header was not named (stderr: $(cat "$ERR"))"

# an empty log is not a fresh start
LOG="$TMP/t4-empty.log"
: >"$LOG"
run "$LOG" --check
[ "$RC" -eq 1 ] && ok || bad "T4e: an empty log exited $RC, not 1"

# --max-age in both directions, against a header two hours old
if stale=$(date -u -d '2 hours ago' +%Y-%m-%dT%H:%M:%S+00:00 2>/dev/null); then
  LOG="$TMP/t4-stale.log"
  make_block "$LOG" "$stale"
  run "$LOG" --check --max-age 60m
  [ "$RC" -eq 1 ] && ok || bad "T4f: a 2h-old block passed --max-age 60m ($RC)"
  grep -q 'older than --max-age' "$ERR" && ok \
    || bad "T4f: the staleness was not named (stderr: $(cat "$ERR"))"
  run "$LOG" --check --max-age 3h
  [ "$RC" -eq 0 ] && ok || bad "T4g: a 2h-old block failed --max-age 3h ($RC: $(cat "$ERR"))"
  run "$LOG" --check --max-age nonsense
  [ "$RC" -eq 2 ] && ok || bad "T4h: a malformed --max-age exited $RC, not 2"

  # The fleet's annotated header: local wall time under a Z label plus
  # `(local <wall time> +07)` - two spells of the offset, both live shapes.
  # Reading the Z literally would place a 2h-old block in the future on a host
  # east of UTC and pass any budget, so the failing direction here is what
  # proves the annotation is the age source.
  wall=$(date -d '2 hours ago' +%H:%M:%S)
  day=$(date -d '2 hours ago' +%Y-%m-%d)
  off=$(date +%z)
  for off_spelling in "${off:0:3}" "${off:0:3}:${off:3:2}"; do
    LOG="$TMP/t4-annotated.log"
    printf '==== %sT%sZ tick (local %s %s)\nBOARD: 1 ready\n==== end\n' \
      "$day" "$wall" "$wall" "$off_spelling" >"$LOG"
    run "$LOG" --check --max-age 60m
    [ "$RC" -eq 1 ] && ok \
      || bad "T4i: an annotated ($off_spelling) 2h-old header passed --max-age 60m ($RC: $(cat "$ERR"))"
    run "$LOG" --check --max-age 3h
    [ "$RC" -eq 0 ] && ok \
      || bad "T4i: an annotated ($off_spelling) 2h-old header failed --max-age 3h ($RC: $(cat "$ERR"))"
  done
else
  skipped 'T4f-i: this host has no GNU date -d for a relative timestamp'
fi

# --- T5: static pins on the writer -----------------------------------------

# Comment lines may name cp/mv (this file and the SUT both explain the loss);
# only CODE counts. Assertions use herestrings: a writer piped into `grep -q`
# hands back SIGPIPE under pipefail when grep leaves at the first match, which
# reads as "absent" - the same false green the SUT exists to prevent.
sut_code="$(grep -vE '^[[:space:]]*#' "$SUT")"
_CPMV='(^|[;&|(]|[[:space:]])(cp|mv|install|rsync)([[:space:]]|$)'
_hits="$(printf '%s\n' "$sut_code" | grep -nE "$_CPMV" || true)"
[ -z "$_hits" ] && ok \
  || bad "T5a: the writer carries a copy/move verb in code: $_hits"
# the detector bites on the shape it forbids
grep -qE "$_CPMV" <<<'cp "$block" "$target"' && ok \
  || bad 'T5a: the cp/mv detector no longer sees the forbidden shape'

grep -qF 'cat "$block" >>"$target"' <<<"$sut_code" && ok \
  || bad 'T5b: the one write is no longer an append of the block to the target'
grep -qF 'delta=$((post - pre))' <<<"$sut_code" && ok \
  || bad 'T5c: the growth assertion is gone - an append with no check is the incident with a nicer name'
grep -qF 'post_id" != "$pre_id"' <<<"$sut_code" && ok \
  || bad 'T5d: the post-append file identity is gone - a replaced log can match the arithmetic'

# --- T6: --reconcile against a fixture registry ----------------------------

# The reconciler's inputs are a log and a cron registry. Neither exists in CI, so
# the case builds both: a fixture registry (sqlite, via the same python the SUT
# needs) and a log whose real headers are the only evidence a pass logged.
PY_BIN=""
for cand in python3 python; do
  if command -v "$cand" >/dev/null 2>&1 &&
    "$cand" -c 'import sqlite3' >/dev/null 2>&1; then
    PY_BIN="$(command -v "$cand")"
    break
  fi
done

if [ -z "$PY_BIN" ]; then
  skipped 'T6: no python with sqlite3 on this host - the reconcile cases need a registry'
else
  export FACTORY_TICK_PYTHON="$PY_BIN"

  # A native interpreter cannot open an MSYS /tmp/... path.
  native_path() { # <path>
    local dir base
    dir=$(cd "$(dirname "$1")" 2>/dev/null && pwd -W 2>/dev/null) || {
      printf '%s' "$1"
      return 0
    }
    base=$(basename "$1")
    printf '%s/%s' "$dir" "$base"
  }

  JOB='9e0ed45f4660'
  OTHER_JOB='437c3c649235'
  REG="$TMP/t6-registry.db"
  HDRS=$("$PY_BIN" - "$(native_path "$REG")" "$JOB" "$OTHER_JOB" <<'PYREGS'
import datetime as dt
import sqlite3
import sys
import time

path, job, other_job = sys.argv[1], sys.argv[2], sys.argv[3]
now = int(time.time())


def iso(offset):
    return dt.datetime.fromtimestamp(now + offset, dt.timezone.utc).isoformat()


con = sqlite3.connect(path)
con.execute(
    "CREATE TABLE executions (id TEXT PRIMARY KEY, job_id TEXT NOT NULL,"
    " status TEXT NOT NULL, started_at TEXT, finished_at TEXT)"
)
rows = [
    # one completed fire, no header anywhere near it -> a stub
    ("aaaa1111aaaa1111aaaa1111aaaa1111", job, "completed", iso(-7000), iso(-6800)),
    # a completed fire whose window holds the second real header -> nothing
    ("bbbb2222bbbb2222bbbb2222bbbb2222", job, "completed", iso(-3200), iso(-3000)),
    # a fire still running -> nothing (only completed fires are reconciled)
    ("cccc3333cccc3333cccc3333cccc3333", job, "running", iso(-2000), None),
    # a second unlogged fire in the same run -> its own stub
    ("dddd4444dddd4444dddd4444dddd4444", job, "completed", iso(-6000), iso(-5900)),
    # older than the log's own first header -> nothing (the log cannot cover it)
    ("eeee5555eeee5555eeee5555eeee5555", job, "completed", iso(-20000), iso(-19900)),
    # another cron job's fire in an empty window -> nothing (never the tick's)
    ("ffff6666ffff6666ffff6666ffff6666", other_job, "completed", iso(-2400), iso(-2300)),
]
con.executemany("INSERT INTO executions VALUES (?,?,?,?,?)", rows)
con.commit()
con.close()
print(iso(-14400) + "\t" + iso(-3100))
PYREGS
)
  HDRS=$(printf '%s' "$HDRS" | tr -d '\r')
  FIRST_HDR=${HDRS%%$'\t'*}
  SECOND_HDR=${HDRS#*$'\t'}

  LOGGED="$TMP/t6-reconcile.log"
  printf '==== %s tick\nBOARD: 3 ready, 0 running.\n==== end\n' "$FIRST_HDR" >"$LOGGED"
  printf '==== %s tick\nBOARD: 2 ready, 1 running.\n==== end\n' "$SECOND_HDR" >>"$LOGGED"

  reg_sum=$(cksum <"$REG")
  pre=$(bytes "$LOGGED")
  run "$LOGGED" --reconcile --job "$JOB" --db "$REG"
  post=$(bytes "$LOGGED")
  [ "$RC" -eq 0 ] && ok || bad "T6a: a reconcile run exited $RC (stderr: $(cat "$ERR"))"
  [ "$(printf '%s\n' "$OUT" | tail -n 1)" = "RECONCILE 2 stub(s) appended, 3 completed fire(s) inspected" ] && ok \
    || bad "T6a: receipt was '$OUT'"
  [ "$(grep -c 'RECONSTRUCTED - no block was written by this pass' "$LOGGED")" -eq 2 ] && ok \
    || bad 'T6b: the run did not append exactly one stub per unlogged fire'
  [ "$post" -gt "$pre" ] && ok || bad "T6b: the log did not grow ($pre -> $post)"
  [ "$(grep -c '^==== end$' "$LOGGED")" -eq 4 ] && ok \
    || bad 'T6b: the stubs are not terminated blocks of their own'

  stub_a=$(awk '/^fire: aaaa1111/ { found = 1 } END { print found + 0 }' "$LOGGED")
  [ "$stub_a" -eq 1 ] && ok || bad 'T6c: the unlogged completed fire got no stub'
  grep -q '^fire: dddd4444dddd4444dddd4444dddd4444$' "$LOGGED" && ok \
    || bad 'T6c: the overlapping unlogged fire got no stub (a stub masked it)'
  for silent in bbbb2222 cccc3333 eeee5555 ffff6666; do
    if grep -q "^fire: $silent" "$LOGGED"; then
      bad "T6c: $silent was stubbed but should not be"
    else ok; fi
  done
  # the stub names the fire's own window and claims nothing about the pass
  grep -q '^fire window: started .* finished .*$' "$LOGGED" && ok \
    || bad 'T6d: the stub carries no fire window'
  grep -q 'no claim about what the pass decided' "$LOGGED" && ok \
    || bad 'T6d: the stub does not disclaim what it cannot know'
  # ... and it is headed with the reconcile instant, not the fire's start: the
  # tail header is what --max-age and the watchdog read, so an old one would
  # report a healthy log as stale.
  run "$LOGGED" --check --max-age 5m
  [ "$RC" -eq 0 ] && ok || bad "T6e: --check --max-age 5m failed after a reconcile ($RC: $(cat "$ERR"))"
  run "$LOGGED" --check
  [ "$RC" -eq 0 ] && ok || bad "T6e: --check failed after a reconcile ($RC: $(cat "$ERR"))"

  # the registry is opened read-only: the scan must leave it byte-identical
  [ "$(cksum <"$REG")" = "$reg_sum" ] && ok || bad 'T6f: the reconcile wrote to the registry'

  # idempotent: a second run appends nothing at all
  pre=$post
  run "$LOGGED" --reconcile --job "$JOB" --db "$REG"
  post=$(bytes "$LOGGED")
  [ "$RC" -eq 0 ] && ok || bad "T6g: a second reconcile exited $RC (stderr: $(cat "$ERR"))"
  [ "$OUT" = "RECONCILE 0 stub(s) appended, 3 completed fire(s) inspected" ] && ok \
    || bad "T6g: a second run reported '$OUT'"
  [ "$post" -eq "$pre" ] && ok || bad "T6g: a second run grew the log $pre -> $post"

  # A fire whose closed window holds an earlier RECONSTRUCTED block's header: a
  # stub must never count as "this pass logged", or that fire stays missing
  # forever. And a fire whose window has not closed yet is left undecided - the
  # registry stamps finished_at before the pass appends its block, so its own
  # block can still land.
  "$PY_BIN" - "$(native_path "$REG")" "$(native_path "$LOGGED")" "$JOB" <<'PYLATE'
import datetime as dt
import sqlite3
import sys
import time

reg_path, log_path, job = sys.argv[1], sys.argv[2], sys.argv[3]
now = int(time.time())
con = sqlite3.connect(reg_path)
con.executemany(
    "insert into executions values (?,?,?,?,?)",
    [
        (
            "9999eeee9999eeee9999eeee9999eeee",
            job,
            "completed",
            dt.datetime.fromtimestamp(now - 900, dt.timezone.utc).isoformat(),
            dt.datetime.fromtimestamp(now - 600, dt.timezone.utc).isoformat(),
        ),
        (
            "8888ffff8888ffff8888ffff8888ffff",
            job,
            "completed",
            dt.datetime.fromtimestamp(now - 60, dt.timezone.utc).isoformat(),
            dt.datetime.fromtimestamp(now - 30, dt.timezone.utc).isoformat(),
        ),
    ],
)
con.commit()
con.close()
with open(log_path, "a", encoding="utf-8", newline="\n") as handle:
    handle.write(
        "==== %s tick\n"
        "RECONSTRUCTED - no block was written by this pass\n"
        "fire: 7777mask7777mask7777mask7777mask\n"
        "fire window: started x finished y\n"
        "==== end\n"
        % dt.datetime.fromtimestamp(now - 700, dt.timezone.utc).isoformat()
    )
PYLATE
  pre=$(bytes "$LOGGED")
  run "$LOGGED" --reconcile --job "$JOB" --db "$REG"
  post=$(bytes "$LOGGED")
  [ "$RC" -eq 0 ] && ok || bad "T6i: the late-fire reconcile exited $RC (stderr: $(cat "$ERR"))"
  [ "$(printf '%s\n' "$OUT" | tail -n 1)" = "RECONCILE 1 stub(s) appended, 4 completed fire(s) inspected" ] && ok \
    || bad "T6i: receipt was '$OUT'"
  grep -q '^fire: 9999eeee9999eeee9999eeee9999eeee$' "$LOGGED" && ok \
    || bad 'T6i: a stub inside the fire window masked the fire'
  if grep -q '^fire: 8888ffff8888ffff8888ffff8888ffff$' "$LOGGED"; then
    bad 'T6i2: a fire whose window is still open was stubbed'
  else ok; fi
  grep -q 'left undecided, window still open' "$ERR" && ok \
    || bad "T6i2: the open window was not reported (stderr: $(cat "$ERR"))"
  [ "$post" -gt "$pre" ] && ok || bad 'T6i: the late fire grew the log by nothing'

  # refusals: no job id (the registry holds every job's fires), no registry, a
  # block file, and --max-age in the wrong mode
  : >"$ERR"
  OUT=$(FACTORY_TICK_JOB='' FACTORY_TICK_LOG="$LOGGED" bash "$SUT" --reconcile --db "$REG" 2>"$ERR")
  RC=$?
  [ "$RC" -eq 2 ] && ok || bad "T6h: a reconcile without --job exited $RC, not 2"
  grep -q 'needs the tick.s cron job id' "$ERR" && ok \
    || bad "T6h: the missing job id was not named (stderr: $(cat "$ERR"))"
  pre=$(bytes "$LOGGED")
  run "$LOGGED" --reconcile --job "$JOB" --db "$TMP/t6-absent.db"
  [ "$RC" -eq 2 ] && ok || bad "T6h: an absent registry exited $RC, not 2"
  run "$LOGGED" --reconcile --job "$JOB" --db "$REG" "$BLOCK"
  [ "$RC" -eq 2 ] && ok || bad "T6h: a block file with --reconcile exited $RC, not 2"
  run "$LOGGED" --reconcile --job "$JOB" --db "$REG" --max-age 60m
  [ "$RC" -eq 2 ] && ok || bad "T6h: --max-age with --reconcile exited $RC, not 2"
  [ "$(bytes "$LOGGED")" -eq "$pre" ] && ok || bad 'T6h: a refused run still wrote to the log'

  # A wrong job id must not read as a quiet healthy run.
  run "$LOGGED" --reconcile --job 'no-such-job' --db "$REG"
  [ "$RC" -eq 0 ] && ok || bad "T6j: an unknown job id exited $RC, not 0"
  grep -q 'RECONCILE NOTE no completed fire for job no-such-job' <<<"$OUT" && ok \
    || bad "T6j: an empty scan did not name the job it found nothing for (output: $OUT)"

  # --- header shapes: an ambiguous label must never stub a pass that logged ---
  # The live log carries `Z` labels holding local wall time and `Z` labels
  # holding true UTC, plus `(local HH:MM:SS)` annotations with no offset. A stub
  # for a pass that DID log is a fabricated record; a missed stub is only today's
  # silence. So each shape witnesses its fire, and a real block that merely says
  # RECONSTRUCTED stays a witness for its own fire.
  ZREG="$TMP/t6z-registry.db"
  ZLOG="$TMP/t6z.log"
  ZINFO=$("$PY_BIN" - "$(native_path "$ZREG")" "$(native_path "$ZLOG")" "$JOB" <<'PYSHAPES'
import datetime as dt
import sqlite3
import sys

reg_path, log_path, job = sys.argv[1], sys.argv[2], sys.argv[3]
host = dt.datetime.now().astimezone().utcoffset() or dt.timedelta(0)
utc = dt.timezone.utc
wall = dt.timezone(host)
# Yesterday: a fire whose window is still open is left undecided by design.
today = (dt.datetime.now(wall) - dt.timedelta(days=1)).date()


def at(hour, minute, second=0):
    return dt.datetime(
        today.year, today.month, today.day, hour, minute, second, tzinfo=wall
    )


def iso(moment):
    return moment.astimezone(utc).isoformat()


def z_in(moment, zone):
    return moment.astimezone(zone).strftime("%Y-%m-%dT%H:%M:%SZ")


headers = [
    # zzzz0001: a `Z` label holding LOCAL wall time, unannotated. Only the wall
    # reading lands in the fire's window.
    z_in(at(10, 0, 30), wall) + " tick",
    # zzzz0002: a `Z` label holding TRUE UTC. Only the literal reading lands.
    z_in(at(10, 10, 30), utc) + " tick",
    # zzzz0003: a `(local HH:MM:SS)` annotation with no offset, label 2h off -
    # only the annotation's wall time lands in the fire's window.
    z_in(at(10, 21) - dt.timedelta(hours=2), wall)
    + " tick (local "
    + at(10, 21).strftime("%H:%M:%S")
    + ")",
    # zzzz0004: a clean explicit-offset header whose body reports on the stubs
    # a pass appended (the word RECONSTRUCTED is in the prose, not the marker).
    at(10, 31).isoformat() + " tick",
    # zzzz0006: a minute-precision label (`...T17:33+0700`), the shape six live
    # blocks carry. A stricter parse would drop the witness and fabricate a stub.
    at(10, 51).strftime("%Y-%m-%dT%H:%M%z") + " tick",
]
bodies = [
    "BOARD: 1 ready, 0 running.\n",
    "BOARD: 2 ready, 0 running.\n",
    "BOARD: 3 ready, 0 running.\n",
    "ACTION: appended 7 RECONSTRUCTED stubs from the registry.\nBOARD: 4 ready.\n",
    "BOARD: 6 ready, 0 running.\n",
]
with open(log_path, "w", encoding="utf-8", newline="\n") as handle:
    for header, body in zip(headers, bodies):
        handle.write("==== %s\n%s==== end\n" % (header, body))

con = sqlite3.connect(reg_path)
con.execute(
    "CREATE TABLE executions (id TEXT PRIMARY KEY, job_id TEXT NOT NULL,"
    " status TEXT NOT NULL, started_at TEXT, finished_at TEXT)"
)
fires = [
    ("zzzz0001aaaa0001aaaa0001aaaa0001", job, "completed", at(10, 0), at(10, 2)),
    ("zzzz0002aaaa0002aaaa0002aaaa0002", job, "completed", at(10, 10), at(10, 12)),
    ("zzzz0003aaaa0003aaaa0003aaaa0003", job, "completed", at(10, 20), at(10, 22)),
    ("zzzz0004aaaa0004aaaa0004aaaa0004", job, "completed", at(10, 30), at(10, 32)),
    ("zzzz0006aaaa0006aaaa0006aaaa0006", job, "completed", at(10, 50), at(10, 52)),
    # the control: no header anywhere near it, so silence here would make the
    # whole group vacuous
    ("zzzz5555aaaa5555aaaa5555aaaa5555", job, "completed", at(10, 40), at(10, 42)),
]
con.executemany(
    "INSERT INTO executions VALUES (?,?,?,?,?)",
    [(fid, jid, status, iso(start), iso(end)) for fid, jid, status, start, end in fires],
)
con.commit()
con.close()
print("ambig %d" % (0 if host == dt.timedelta(0) else 1))
PYSHAPES
)
  ZINFO=$(printf '%s' "$ZINFO" | tr -d '\r')
  Z_AMBIG=${ZINFO#ambig }

  pre=$(bytes "$ZLOG")
  run "$ZLOG" --reconcile --job "$JOB" --db "$ZREG"
  post=$(bytes "$ZLOG")
  [ "$RC" -eq 0 ] && ok || bad "T6k: the shape reconcile exited $RC (stderr: $(cat "$ERR"))"
  [ "$(printf '%s\n' "$OUT" | tail -n 1)" = "RECONCILE 1 stub(s) appended, 6 completed fire(s) inspected" ] && ok \
    || bad "T6k: receipt was '$OUT'"
  grep -q '^fire: zzzz5555aaaa5555aaaa5555aaaa5555$' "$ZLOG" && ok \
    || bad 'T6k: the control fire (no header near it) got no stub, so nothing was asserted'
  [ "$(grep -c 'RECONSTRUCTED - no block was written by this pass' "$ZLOG")" -eq 1 ] && ok \
    || bad 'T6k: the run appended an unexpected number of stubs'
  [ "$post" -gt "$pre" ] && ok || bad 'T6k: the reconcile grew the log by nothing'
  for shape in zzzz0003 zzzz0004 zzzz0006; do
    if grep -q "^fire: $shape" "$ZLOG"; then
      bad "T6k: $shape was stubbed but the log holds its block"
    else ok; fi
  done
  if [ "$Z_AMBIG" = 1 ]; then
    for shape in zzzz0001 zzzz0002; do
      if grep -q "^fire: $shape" "$ZLOG"; then
        bad "T6k: $shape was stubbed but its Z-labelled header witnesses the window"
      else ok; fi
    done
  else
    skipped 'T6k: this host runs at UTC, where a Z label cannot be ambiguous'
  fi
  # the stub just appended is recognised by its own marker on the next run
  pre=$post
  run "$ZLOG" --reconcile --job "$JOB" --db "$ZREG"
  post=$(bytes "$ZLOG")
  [ "$(printf '%s\n' "$OUT" | tail -n 1)" = "RECONCILE 0 stub(s) appended, 6 completed fire(s) inspected" ] && ok \
    || bad "T6l: a second shape reconcile reported '$OUT'"
  [ "$post" -eq "$pre" ] && ok || bad "T6l: a second shape reconcile grew the log $pre -> $post"

  # --- fused headers: `tick` running straight into the body ------------------
  # Three live shapes carry the word `tick` fused to the body with no separator
  # (`... tickPASS START ...`, `... tickPASS SHAPE: ...`, `... tick-addendum`).
  # A scan requiring `tick\b` cannot see them, so it stubs a pass that did log.
  PREG="$TMP/t6p-registry.db"
  PLOG="$TMP/t6p.log"
  "$PY_BIN" - "$(native_path "$PREG")" "$(native_path "$PLOG")" "$JOB" <<'PYFUSED'
import datetime as dt
import sqlite3
import sys

reg_path, log_path, job = sys.argv[1], sys.argv[2], sys.argv[3]
host = dt.datetime.now().astimezone().utcoffset() or dt.timedelta(0)
utc = dt.timezone.utc
wall = dt.timezone(host)
day = (dt.datetime.now(wall) - dt.timedelta(days=1)).date()


def at(hour, minute, second=0):
    return dt.datetime(day.year, day.month, day.day, hour, minute, second, tzinfo=wall)


def iso(moment):
    return moment.astimezone(utc).isoformat()


headers = [
    # a clean baseline header, so the coverage floor is early and every fused
    # header below must witness on its own
    at(9, 0, 0).isoformat() + " tick",
    at(10, 0, 10).isoformat() + " tickPASS START 09:57 local, fire id 0001",
    at(10, 10, 10).isoformat() + " tickPASS SHAPE: read-only hold",
    at(10, 20, 10).strftime("%Y-%m-%dT%H:%M%z") + " tick-addendum",
]
bodies = [
    "BOARD: baseline block.\n",
    "PASS: 09:57 start -> 10:02 end\n",
    "SHAPE: 14th consecutive pass, no lane write.\n",
    "ADDENDUM: board read only.\n",
]
with open(log_path, "w", encoding="utf-8", newline="\n") as handle:
    for header, body in zip(headers, bodies):
        handle.write("==== %s\n%s==== end\n" % (header, body))

con = sqlite3.connect(reg_path)
con.execute(
    "CREATE TABLE executions (id TEXT PRIMARY KEY, job_id TEXT NOT NULL,"
    " status TEXT NOT NULL, started_at TEXT, finished_at TEXT)"
)
fires = [
    ("aaaa0001aaaa0001aaaa0001aaaa0001", job, "completed", at(9, 58), at(10, 4)),
    ("aaaa0002aaaa0002aaaa0002aaaa0002", job, "completed", at(10, 8), at(10, 12)),
    ("aaaa0003aaaa0003aaaa0003aaaa0003", job, "completed", at(10, 18), at(10, 22)),
    # the control: no header anywhere near it
    ("aaaa4444aaaa4444aaaa4444aaaa4444", job, "completed", at(10, 30), at(10, 32)),
]
con.executemany(
    "INSERT INTO executions VALUES (?,?,?,?,?)",
    [(fid, jid, status, iso(start), iso(end)) for fid, jid, status, start, end in fires],
)
con.commit()
con.close()
PYFUSED
  pre=$(bytes "$PLOG")
  run "$PLOG" --reconcile --job "$JOB" --db "$PREG"
  post=$(bytes "$PLOG")
  [ "$RC" -eq 0 ] && ok || bad "T6m: the fused-header reconcile exited $RC (stderr: $(cat "$ERR"))"
  [ "$(printf '%s\n' "$OUT" | tail -n 1)" = "RECONCILE 1 stub(s) appended, 4 completed fire(s) inspected" ] && ok \
    || bad "T6m: receipt was '$OUT'"
  grep -q '^fire: aaaa4444aaaa4444aaaa4444aaaa4444$' "$PLOG" && ok \
    || bad 'T6m: the control fire got no stub, so nothing was asserted'
  [ "$post" -gt "$pre" ] && ok || bad 'T6m: the reconcile grew the log by nothing'
  for fused in aaaa0001 aaaa0002 aaaa0003; do
    if grep -q "^fire: $fused" "$PLOG"; then
      bad "T6m: $fused was stubbed but its fused header is a witness"
    else ok; fi
  done

  unset FACTORY_TICK_PYTHON
fi



echo
echo "tick-log-append_test: $pass ok, $fail fail, $skip skip"
[ "$fail" -eq 0 ]
