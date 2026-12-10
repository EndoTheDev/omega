#!/usr/bin/env bash
set -euo pipefail

# tick-log-append.sh - the tick log's only writer: append the block, then prove
# the growth in the same command.
#
# WHY: a hand-written pass put a `cp` in the append chain on 2026-12-01 and the
# log was replaced by a shorter copy - ~105KB of blocks gone, nothing red until
# the block count was read by hand. The pass's ratchet line: "the tick's log
# write must be append-only with NO cp in the chain, and must verify in the same
# command that the file grew by the block's own byte count." This is that line,
# mechanically: append mode needs delta == the block's own bytes AND the same
# file identity before and after the write.
#
# Usage:
#     scripts/tick-log-append.sh <block-file>
#     scripts/tick-log-append.sh --check [--max-age <n>[s|m|h|d]]
#     scripts/tick-log-append.sh --reconcile --job <cron-job-id> [--db <registry>]
#
# Target: $FACTORY_TICK_LOG when set (tests, probes), else
# $LOCALAPPDATA/hermes/kanban/boards/project-omega/logs/factory-tick.log. An
# append never creates the target - a missing log is a wrong path, not a fresh
# start.
#
# --check: the log is non-empty, its last line is a block terminator
# (`==== end`), the newest block header (`==== <ISO-8601 timestamp> tick`) parses
# with an explicit UTC offset, and with --max-age that header is not older than
# the budget. A header's `(local HH:MM:SS +HH:MM)` annotation, when present, is
# the age source (the fleet writes its local wall time under a `Z` label).
#
# --reconcile: a pass writes its block as its LAST act, so a fire whose turn
# ends early (model stop, provider blip, the harness cap) leaves a completed
# registry row and no block at all - the log silently loses the whole pass. This
# mode reads the cron executions registry (read-only) and appends one stub block
# per COMPLETED fire whose window [started_at - 60s, finished_at + 420s] holds
# no real header. A fire whose window is still open (finished_at + 420s in the
# future) is left undecided: the registry stamps finished_at before the pass
# appends its block, so its own block can still land. A header is any `==== `
# line carrying a timestamp, wherever the timestamp sits on the line - the live
# log holds headers whose `tick` runs straight into the body (`... tickPASS
# START ...`), and a header the scan cannot see stubs a pass that did log. A
# header that does not state its zone - a `Z` label, or no
# label at all - is read both as literal UTC and as this host's wall time,
# because the fleet has written both shapes; an ambiguous header can therefore
# only prevent a stub, never cause one. A header carrying an explicit offset, or
# a `(local HH:MM:SS [+HH:MM])` annotation, is read as it states. It is an
# outside seat: it does not depend on the discipline of the pass that failed, so
# a nightly watchdog or the tick's own audit step runs it. A stub names the
# fire, both its timestamps and RECONSTRUCTED, and claims nothing about what the
# pass decided.
#
#     --job <id>   the tick job's id (env FACTORY_TICK_JOB). Required: the
#                  registry holds EVERY job's fires, and stubbing another job's
#                  fire would invent a tick block for a pass that never writes one.
#     --db <path>  the registry (env FACTORY_TICK_DB), else the single
#                  hermes/profiles/*/cron/executions.db - two profiles is
#                  ambiguity, refused, not guessed.
#
# A stub is headed with the reconcile instant, never the fire's own start time:
# the append lands at the tail, and both --check's --max-age and the watchdog's
# 40-minute read take the LAST header as the freshness signal, so a tail block
# headed hours ago would turn the only liveness read red on a healthy log. The
# fire's window lives in the stub body, and a stub is excluded from the
# "this fire logged" test, so a stub never masks a later fire's own block.
#
# Exit: 0 ok; 1 the log is not what it claims (growth mismatch, replaced file,
# check failure); 2 refused - bad usage, a target that is not a regular file, an
# unreadable block, an unusable clock, no python with sqlite3, or a registry
# that will not answer.

TARGET="${FACTORY_TICK_LOG:-}"

usage() {
  printf '%s\n' \
    "usage: scripts/tick-log-append.sh <block-file>" \
    "       scripts/tick-log-append.sh --check [--max-age <n>[s|m|h|d]]" \
    "       scripts/tick-log-append.sh --reconcile --job <cron-job-id> [--db <registry>]" \
    "target: \$FACTORY_TICK_LOG, else \$LOCALAPPDATA/hermes/kanban/boards/project-omega/logs/factory-tick.log" >&2
}

refuse() {
  printf 'tick-log-append: REFUSED: %s\n' "$1" >&2
  exit 2
}

# loud_fail <headline> <detail...>: the log is corrupt or unprovable. Exit 1,
# never 0, so a chain that ignores the exit code still cannot read this as a
# successful append.
loud_fail() {
  local headline=$1
  shift
  printf 'tick-log-append: %s\n' "$headline" >&2
  local detail
  for detail in "$@"; do
    printf '  %s\n' "$detail" >&2
  done
  exit 1
}

default_target() {
  local base="${LOCALAPPDATA:-${HOME}/AppData/Local}"
  if command -v cygpath >/dev/null 2>&1; then
    base="$(cygpath -u "$base")"
  fi
  printf '%s/hermes/kanban/boards/project-omega/logs/factory-tick.log' "$base"
}

file_size() {
  # wc -c is the portable byte count (GNU and BSD stat disagree on flags).
  wc -c <"$1" | tr -d '[:space:]'
}

file_id() {
  # dev:inode - the identity the size arithmetic cannot see. Empty when the host
  # has no stat that answers, which the caller reports as degraded.
  local id
  if id="$(stat -c '%d:%i' "$1" 2>/dev/null)"; then
    printf '%s' "$id"
  elif id="$(stat -f '%d:%i' "$1" 2>/dev/null)"; then
    printf '%s' "$id"
  fi
}

# assert_regular <path> <role>: the target is never appended through a symlink
# (a link can be repointed mid-run, so no append is provable), a directory, or a
# device. Refusal, not a warning.
assert_regular() {
  local path=$1 role=$2
  if [ ! -e "$path" ] && [ ! -L "$path" ]; then
    refuse "$role $path does not exist (this tool never creates the log - check the path)"
  fi
  if [ -L "$path" ]; then
    refuse "$role $path is a symlink - an append through a link is not provable"
  fi
  if [ -d "$path" ]; then
    refuse "$role $path is a directory"
  fi
  if [ ! -f "$path" ]; then
    refuse "$role $path is not a regular file"
  fi
}

iso_epoch() {
  local iso=$1 epoch
  if epoch="$(date -d "$iso" +%s 2>/dev/null)"; then
    printf '%s' "$epoch"
    return 0
  fi
  if command -v python3 >/dev/null 2>&1 &&
    epoch="$(python3 -c 'import datetime,sys; print(int(datetime.datetime.fromisoformat(sys.argv[1]).timestamp()))' "$iso" 2>/dev/null)"; then
    printf '%s' "$epoch"
    return 0
  fi
  return 1
}

age_seconds() {
  local spec=$1
  if ! [[ "$spec" =~ ^([0-9]+)([smhd]?)$ ]]; then
    refuse "--max-age wants <n>[s|m|h|d], got '$spec'"
  fi
  local n=${BASH_REMATCH[1]} unit=${BASH_REMATCH[2]}
  case "$unit" in
    '' | s) printf '%s' "$n" ;;
    m) printf '%s' "$((n * 60))" ;;
    h) printf '%s' "$((n * 3600))" ;;
    d) printf '%s' "$((n * 86400))" ;;
  esac
}

append_block() {
  local block=$1 target=$2

  assert_regular "$target" 'tick log'
  if [ ! -f "$block" ]; then
    refuse "block $block is not a regular file"
  fi

  local block_bytes pre post delta pre_id post_id
  block_bytes=$(file_size "$block")
  if [ "$block_bytes" -eq 0 ]; then
    refuse "block $block is empty - a zero-byte append proves no growth"
  fi

  pre=$(file_size "$target")
  if [ "$pre" -gt 0 ] && [ -n "$(tail -c 1 "$target")" ]; then
    refuse "tick log $target does not end with a newline - appending would fuse the block header onto the last line"
  fi
  pre_id=$(file_id "$target")
  if [ -z "$pre_id" ]; then
    printf 'tick-log-append: WARN no stat on this host - file-identity detection is degraded to the byte count\n' >&2
  fi

  # The one write verb. Never cp, mv, or a truncating redirection.
  cat "$block" >>"$target"

  post=$(file_size "$target")
  post_id=$(file_id "$target")
  delta=$((post - pre))

  if [ "$delta" -ne "$block_bytes" ]; then
    loud_fail "APPEND FAILED: the log did not grow by the block's own byte count" \
      "target: $target" \
      "before: $pre bytes" \
      "after:  $post bytes" \
      "delta:  $delta bytes" \
      "block:  $block_bytes bytes ($block)" \
      "a copy, a move, or a truncating write in the chain replaced the log (the 2026-12-01 loss class). Restore the log from a backup before the next pass."
  fi

  if [ -n "$pre_id" ] && [ "$post_id" != "$pre_id" ]; then
    loud_fail "APPEND FAILED: the tick log was replaced mid-append" \
      "target: $target" \
      "file:   $pre_id -> $post_id (dev:inode)" \
      "the byte arithmetic agreed ($pre -> $post, +$delta) but the path now names a different file. The block is not in the log you think it is."
  fi

  printf 'APPEND %s -> %s (+%s)\n' "$pre" "$post" "$delta"
}

check_log() {
  local target=$1 max_age=${2:-}

  assert_regular "$target" 'tick log'

  local size
  size=$(file_size "$target")
  if [ "$size" -eq 0 ]; then
    loud_fail "CHECK FAILED: the tick log is empty" "target: $target" "an empty log proves no pass ran; it is not a fresh start."
  fi

  local last
  last=$(tail -n 1 "$target" | tr -d '\r' | sed 's/[[:space:]]*$//')
  if [ "$last" != '==== end' ]; then
    loud_fail "CHECK FAILED: the newest block is unfinished" \
      "target: $target" \
      "last line: '$last'" \
      "expected the block terminator '==== end' - the block was cut short."
  fi

  # The header of the block that the final terminator closes. A header reset at
  # every terminator means the last block's own header is the one reported; a
  # last block with no parsable header reports nothing. A header may carry a
  # suffix after the word tick (the fleet writes `... tick (local 23:32 +07)`).
  local newest
  newest=$(awk '{ sub(/\r$/, "") } /^==== .*[[:space:]]tick([[:space:]]|$)/ { hdr = $0 } /^==== end$/ { closed = hdr; hdr = "" } END { if (closed != "") print closed }' "$target")
  if [ -z "$newest" ]; then
    loud_fail "CHECK FAILED: the newest block has no header" \
      "target: $target" \
      "expected a line '==== <ISO-8601 timestamp> tick' opening the block that ends at the last '==== end'."
  fi

  local ts=${newest#==== }
  ts=${ts%%[[:space:]]tick*}
  if ! [[ "$ts" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}([.][0-9]+)?(Z|[+-][0-9]{2}:?[0-9]{2})$ ]]; then
    loud_fail "CHECK FAILED: the newest block header is not an ISO timestamp" \
      "target: $target" \
      "header: '$newest'" \
      "expected '==== <YYYY-MM-DDTHH:MM:SS+HH:MM> tick' with an explicit UTC offset."
  fi

  local age_source=$ts
  # The fleet writes `==== <local wall time>Z tick (local <wall time> +07)`: the
  # Z label is wrong, the annotation is the wall time with its real offset.
  # Reading the Z literally puts the block hours in the future, which would make
  # --max-age unenforceable against the fleet's own headers.
  if [[ "$newest" =~ \(local[[:space:]]+([0-9]{2}:[0-9]{2}:[0-9]{2})[[:space:]]+([+-][0-9]{2}(:?[0-9]{2})?)\) ]]; then
    local ann_off=${BASH_REMATCH[2]}
    case "$ann_off" in
      [+-][0-9][0-9]) ann_off="${ann_off}:00" ;;
      [+-][0-9][0-9][0-9][0-9]) ann_off="${ann_off:0:3}:${ann_off:3:2}" ;;
    esac
    age_source="${ts%%T*}T${BASH_REMATCH[1]}${ann_off}"
  fi

  local age=''
  if [ -n "$max_age" ]; then
    local budget now epoch
    budget=$(age_seconds "$max_age")
    now=$(date +%s)
    epoch=$(iso_epoch "$age_source") || refuse "cannot compute an epoch for '$age_source' (no usable date parser on this host)"
    age=$((now - epoch))
    if [ "$age" -gt "$budget" ]; then
      loud_fail "CHECK FAILED: the newest block is older than --max-age" \
        "target: $target" \
        "newest header: $ts (${age}s old)" \
        "budget: ${budget}s (--max-age $max_age)" \
        "the tick has not logged inside its window."
    fi
  fi

  if [ -n "$age" ]; then
    printf 'CHECK OK %s bytes, newest %s (age %ss)\n' "$size" "$ts" "$age"
  else
    printf 'CHECK OK %s bytes, newest %s\n' "$size" "$ts"
  fi
}

# native_path <path>: the same path as a native interpreter on this host reads
# it. MSYS hands /c/... to a native python, which cannot open it.
native_path() {
  local dir base
  dir=$(cd "$(dirname "$1")" 2>/dev/null && pwd -W 2>/dev/null) || {
    printf '%s' "$1"
    return 0
  }
  base=$(basename "$1")
  printf '%s/%s' "$dir" "$base"
}

# find_python: the first interpreter that can open the registry. sqlite3 is
# stdlib, so this is a presence probe and never an install.
find_python() {
  local cand
  for cand in "${FACTORY_TICK_PYTHON:-}" python3 python; do
    [ -n "$cand" ] || continue
    command -v "$cand" >/dev/null 2>&1 || continue
    if "$cand" -c 'import sqlite3' >/dev/null 2>&1; then
      command -v "$cand"
      return 0
    fi
  done
  return 1
}

# default_db: the single executions.db under hermes/profiles/*/cron. Return 2
# when more than one exists - two profiles is ambiguity, not a guess.
default_db() {
  local base="${LOCALAPPDATA:-${HOME}/AppData/Local}" cand hits=()
  if command -v cygpath >/dev/null 2>&1; then
    base="$(cygpath -u "$base")"
  fi
  for cand in "$base"/hermes/profiles/*/cron/executions.db; do
    [ -f "$cand" ] && hits+=("$cand")
  done
  [ "${#hits[@]}" -gt 0 ] || return 1
  [ "${#hits[@]}" -eq 1 ] || return 2
  printf '%s' "${hits[0]}"
}

# reconcile_scan <log> <registry> <job-id>: one STUB line per completed fire the
# log has no real header for, then INSPECTED <n>. Reads both inputs, writes
# neither - the append stays this script's own.
reconcile_scan() {
  local log=$1 registry=$2 job=$3 py
  py=$(find_python) || refuse "--reconcile needs a python with sqlite3 to read the registry; none answered on this host"
  "$py" - "$(native_path "$log")" "$(native_path "$registry")" "$job" <<'PY'
import datetime as dt
import pathlib
import re
import sqlite3
import sys
import time

LOG, REGISTRY, JOB = sys.argv[1], sys.argv[2], sys.argv[3]
BEFORE_S, AFTER_S = 60, 420
MARK = "RECONSTRUCTED - no block was written by this pass"
TS = re.compile(r"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}")
TOKEN = re.compile(
    r"^(\d{4}-\d{2}-\d{2})T(\d{2}:\d{2}(?::\d{2})?(?:[.]\d+)?)(Z|[+-]\d{2}(?::?\d{2})?)?$"
)
ANN = re.compile(r"\(local\s+(\d{2}:\d{2}:\d{2})\s*([+-]\d{2}:?\d{2})?\)")
FIRE = re.compile(r"^fire: (\S+)$")
HOST_OFFSET = dt.datetime.now().astimezone().utcoffset() or dt.timedelta(0)

sys.stdout.reconfigure(newline="\n")


def stamp(text):
    if not text:
        return None
    text = text.strip()
    if text.endswith("Z"):
        text = text[:-1] + "+00:00"
    try:
        return dt.datetime.fromisoformat(text).timestamp()
    except ValueError:
        return None


def offset_text(off):
    if len(off) == 3:
        return off + ":00"
    if ":" not in off:
        return off[:3] + ":" + off[3:]
    return off


def utc_epoch(day, clock):
    moment = dt.datetime.fromisoformat(day + "T" + clock)
    return moment.replace(tzinfo=dt.timezone.utc).timestamp()


def wall_epoch(day, clock):
    # No stated zone: the clock is wall time, shifted explicitly by this host's
    # offset instead of letting the interpreter's zone decide silently.
    return utc_epoch(day, clock) - HOST_OFFSET.total_seconds()


def header_epochs(line):
    """Every epoch this header can honestly mean.

    A header is any `==== ` line carrying a timestamp, wherever the timestamp
    sits: the live log holds headers whose `tick` runs straight into the body
    (`2026-12-07T03:03:56+0700 tickPASS START ...`), and a shape this scan cannot
    see stubs a pass that did log.

    A header states its own zone when it carries an offset, and the annotation
    states it when the annotation carries one. Otherwise the label is ambiguous:
    the fleet has written local wall time under a `Z` label and true UTC under
    the same label, annotated and not. Such a header witnesses a window under
    BOTH readings, because a false "logged" only leaves a fire unstubbed while a
    false stub is a permanent fabricated record.
    """
    ann = ANN.search(line)
    epochs = []
    for token in line.split():
        token = token.strip("(),;")
        if TS.match(token):
            epochs.extend(token_epochs(token, ann))
    return epochs


def token_epochs(token, ann):
    match = TOKEN.match(token)
    if not match:
        # A header shape this parser does not know is still a header: read it
        # the one way fromisoformat can rather than dropping the witness.
        single = stamp(token)
        return [single] if single is not None else []
    day, clock, zone = match.group(1), match.group(2), match.group(3)
    if ann and ann.group(2):
        epochs = [stamp(day + "T" + ann.group(1) + offset_text(ann.group(2)))]
    elif ann:
        epochs = [wall_epoch(day, ann.group(1))]
    elif zone and zone != "Z":
        epochs = [stamp(day + "T" + clock + offset_text(zone))]
    else:
        epochs = [utc_epoch(day, clock), wall_epoch(day, clock)]
    return [epoch for epoch in epochs if epoch is not None]


blocks = []
current = None
with open(LOG, encoding="utf-8", errors="replace") as handle:
    for raw in handle:
        line = raw.rstrip("\r\n")
        if line.startswith("==== ") and TS.search(line):
            current = {
                "epochs": header_epochs(line),
                "stub": False,
                "opened": False,
                "lines": [],
            }
            blocks.append(current)
            continue
        if current is None:
            continue
        stripped = line.strip()
        if stripped and not current["opened"]:
            # A stub is its exact marker line opening the body - never the word,
            # because a real pass reporting on the stubs it appended is still a
            # witness for its own fire.
            current["opened"] = True
            current["stub"] = stripped == MARK
        current["lines"].append(line)

real = [epoch for block in blocks if not block["stub"] for epoch in block["epochs"]]
if not real:
    sys.stderr.write("tick-log-append: %s carries no tick header to anchor coverage\n" % LOG)
    sys.exit(2)

stubbed = set()
for block in blocks:
    if not block["stub"]:
        continue
    for line in block["lines"]:
        match = FIRE.match(line.strip())
        if match:
            stubbed.add(match.group(1))

floor = min(real)

try:
    con = sqlite3.connect(pathlib.Path(REGISTRY).resolve().as_uri() + "?mode=ro", uri=True)
    rows = con.execute(
        "select id, started_at, finished_at from executions"
        " where job_id = ? and status = 'completed'",
        (JOB,),
    ).fetchall()
    con.close()
except sqlite3.Error as err:
    sys.stderr.write("tick-log-append: registry %s did not answer: %s\n" % (REGISTRY, err))
    sys.exit(2)

inspected = 0
pending = 0
now = time.time()
for fire_id, started, finished in rows:
    start, end = stamp(started), stamp(finished)
    if start is None or end is None:
        continue
    if end + AFTER_S < floor:
        # The log does not reach back this far, so an empty window here proves
        # nothing about the fire and a stub would invent a gap.
        continue
    if end + AFTER_S > now:
        # finished_at is stamped before the pass appends its block, so its own
        # block can still land inside this window: decide it on a later run.
        pending += 1
        continue
    inspected += 1
    if fire_id in stubbed:
        continue
    if any(start - BEFORE_S <= epoch <= end + AFTER_S for epoch in real):
        continue
    sys.stdout.write("STUB\t%s\t%s\t%s\n" % (fire_id, started, finished))

sys.stdout.write("INSPECTED\t%d\n" % inspected)
if pending:
    sys.stderr.write(
        "tick-log-append: %d completed fire(s) left undecided, window still open\n"
        % pending
    )
PY
}

# reconcile_log <log> <job-id> <registry>: append one stub per missing fire.
reconcile_log() {
  local target=$1 job=$2 registry=$3

  assert_regular "$target" 'tick log'
  if [ ! -f "$registry" ]; then
    refuse "registry $registry is not a regular file (--db or \$FACTORY_TICK_DB)"
  fi

  local rows
  if ! rows=$(reconcile_scan "$target" "$registry" "$job"); then
    refuse "the reconcile scan failed on registry $registry (the reason is above)"
  fi

  local now count=0 inspected=0 line kind fire_id started finished stub
  now=$(date -u +%Y-%m-%dT%H:%M:%S+00:00)
  while IFS= read -r line; do
    [ -n "$line" ] || continue
    kind=${line%%$'\t'*}
    if [ "$kind" = INSPECTED ]; then
      inspected=${line#*$'\t'}
      continue
    fi
    [ "$kind" = STUB ] || continue
    line=${line#*$'\t'}
    fire_id=${line%%$'\t'*}
    line=${line#*$'\t'}
    started=${line%%$'\t'*}
    finished=${line#*$'\t'}
    stub=$(mktemp "${TMPDIR:-/tmp}/tick-stub-XXXXXX") ||
      refuse 'mktemp failed for the stub block'
    {
      printf '==== %s tick\n' "$now"
      printf 'RECONSTRUCTED - no block was written by this pass\n'
      printf 'fire: %s\n' "$fire_id"
      printf 'fire window: started %s finished %s\n' "$started" "$finished"
      printf 'reconciled %s by tick-log-append.sh --reconcile: the registry records\n' "$now"
      printf '  this fire as completed and the log holds no header inside its window.\n'
      printf '  This block records that the fire ran and what the registry says about\n'
      printf '  it; it makes no claim about what the pass decided.\n'
      printf '==== end\n'
    } >"$stub"
    printf 'RECONSTRUCT %s %s -> %s\n' "$fire_id" "$started" "$finished"
    append_block "$stub" "$target"
    rm -f "$stub"
    count=$((count + 1))
  done <<<"$rows"

  printf 'RECONCILE %s stub(s) appended, %s completed fire(s) inspected\n' "$count" "$inspected"
  if [ "$inspected" -eq 0 ]; then
    printf 'RECONCILE NOTE no completed fire for job %s in %s - a wrong job id or registry reads as a healthy empty run\n' \
      "$job" "$registry"
  fi
}

mode=append
block=''
max_age=''
job=${FACTORY_TICK_JOB:-}
registry=${FACTORY_TICK_DB:-}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --check)
      mode=check
      ;;
    --reconcile)
      mode=reconcile
      ;;
    --job)
      [ "$#" -ge 2 ] || {
        usage
        refuse '--job needs a cron job id'
      }
      job=$2
      shift
      ;;
    --job=*)
      job=${1#--job=}
      ;;
    --db)
      [ "$#" -ge 2 ] || {
        usage
        refuse '--db needs a registry path'
      }
      registry=$2
      shift
      ;;
    --db=*)
      registry=${1#--db=}
      ;;
    --max-age)
      [ "$#" -ge 2 ] || {
        usage
        refuse '--max-age needs a value'
      }
      max_age=$2
      shift
      ;;
    --max-age=*)
      max_age=${1#--max-age=}
      ;;
    -h | --help)
      usage
      exit 0
      ;;
    -*)
      usage
      refuse "unknown flag '$1'"
      ;;
    *)
      if [ -n "$block" ]; then
        usage
        refuse "one block file per run (got '$block' and '$1')"
      fi
      block=$1
      ;;
  esac
  shift
done

[ -n "$TARGET" ] || TARGET=$(default_target)

case "$mode" in
  check)
    if [ -n "$block" ]; then
      usage
      refuse "--check reads the log; it takes no block file (got '$block')"
    fi
    check_log "$TARGET" "$max_age"
    ;;
  reconcile)
    if [ -n "$block" ]; then
      usage
      refuse "--reconcile appends its own stubs; it takes no block file (got '$block')"
    fi
    if [ -n "$max_age" ]; then
      refuse '--max-age belongs to --check'
    fi
    if [ -z "$job" ]; then
      usage
      refuse "--reconcile needs the tick's cron job id (--job or \$FACTORY_TICK_JOB) - the registry holds every job's fires"
    fi
    if [ -z "$registry" ]; then
      rc=0
      registry=$(default_db) || rc=$?
      case "$rc" in
        0) ;;
        2) refuse 'more than one executions.db under hermes/profiles/*/cron - name the tick registry with --db' ;;
        *) refuse 'no executions.db under hermes/profiles/*/cron - name the tick registry with --db' ;;
      esac
    fi
    reconcile_log "$TARGET" "$job" "$registry"
    ;;
  append)
    if [ -z "$block" ]; then
      usage
      refuse 'append mode needs a block file'
    fi
    if [ -n "$max_age" ]; then
      refuse '--max-age belongs to --check'
    fi
    append_block "$block" "$TARGET"
    ;;
esac
