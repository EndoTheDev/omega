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
#      append, and the growth + identity assertions are still there.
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

# --- summary ---------------------------------------------------------------

echo
echo "tick-log-append_test: $pass ok, $fail fail, $skip skip"
[ "$fail" -eq 0 ]
