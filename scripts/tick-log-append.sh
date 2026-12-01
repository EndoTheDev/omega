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
# Exit: 0 ok; 1 the log is not what it claims (growth mismatch, replaced file,
# check failure); 2 refused - bad usage, a target that is not a regular file, an
# unreadable block, or an unusable clock.

TARGET="${FACTORY_TICK_LOG:-}"

usage() {
  printf '%s\n' \
    "usage: scripts/tick-log-append.sh <block-file>" \
    "       scripts/tick-log-append.sh --check [--max-age <n>[s|m|h|d]]" \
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

mode=append
block=''
max_age=''

while [ "$#" -gt 0 ]; do
  case "$1" in
    --check)
      mode=check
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
