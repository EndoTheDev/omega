#!/usr/bin/env bash
set -uo pipefail

# code-health.sh - the ratchet on the tree's code-health numbers.
#
# WHY: a cleaning pass without a gate is an event, and the sediment returns -
# a tree cleaned to zero one release carries the sediment again the next. Five
# numbers are budgeted here, in two families, and each may only ever move DOWN.
#
#   deadcode    whole-program reachability over the module's own package
#               roots (`go run golang.org/x/tools/cmd/deadcode@<pinned>`),
#               counted as `unreachable` result lines. The tool version is
#               PINNED so two runs are comparable; bumping it is a baseline
#               re-record, not a free edit.
#   gocyclo40   production functions over cyclomatic 40, non-test
#               (`gocyclo -over 40 -ignore '_test\.go'`), counted as results.
#
# The SDK family is the webui's adoption ledger (scripts/sdk-adoption.sh), the
# floor under the ladder toward every component on the ui-sdk:
#
#   sdk-legacy-components  .vue components whose own <style> still carries a
#                          raw hex, rgb()/rgba() or font-family declaration
#                          (Tier B of the ledger) - the debt the ladder retires.
#   raw-style-literals     the literal-bearing style LINES in webui/app.
#   capsules-raw-literals  the same count for harness/*/ui.
#
# The ledger owns the definitions (a literal is a style LINE, not an
# occurrence; Tier A/Tier B live in its header); this gate compares its three
# numbers to the baseline. A red prints the offending RESULTS, one per line:
# a component with its missing class and an example literal, or a literal
# style line as `file:line: <text>` - the same shape deadcode's red uses.
#
# THE NUMBER NEVER GROWS SILENTLY. Above baseline is a RED: the fix is a
# cleanup, or an explicit card that raises the baseline WITH a ruling quote. A
# drop is ratcheted with --update in the same pass as the cleanup that earned
# it - --update writes only LOWER numbers and refuses a raise (exit 1), so the
# baseline cannot be talked upward by this tool.
#
# AN UNMEASURABLE BUDGET IS RED, NEVER ZERO. A missing tool, a failed build or
# an output shape this script does not recognize exits 2: a tool that prints
# nothing must never read as a perfect score, which is the exact false green
# the ratchet exists to stop.
#
# HOOKS: per-merge, train-pass.sh runs EVERY leg on the merged tree before the
# push - a grown number refuses the merge instead of reddening the tip (the
# deadcode leg is a whole-program build, seconds per passing lane run); per
# release, the `code-health` job in .github/workflows/release.yml runs every
# leg plus the fixture scripts/code-health_test.sh that proves the comparison
# bites in both directions.
#
# Usage:
#   scripts/code-health.sh                  every budget against the baseline
#   scripts/code-health.sh --leg gocyclo    one family: deadcode | gocyclo |
#                                           sdk | both (the two Go legs) | all
#   scripts/code-health.sh --update         ratchet the baseline DOWN
#
# Environment:
#   CH_BASELINE      baseline file (default: scripts/code-health.baseline)
#   CH_DIRS          package roots measured (default: cmd agent core harness api llm)
#   CH_OVER          gocyclo threshold (default: 40)
#   CH_DEADCODE_VER  pinned deadcode module version (default: v0.53.0)
#   CH_DEADCODE_TARGET_OS   the system the deadcode count is for (default: linux)
#   CH_DEADCODE_TARGET_ARCH the cpu of that system (default: amd64)
#   CH_GOCYCLO_VER   pinned gocyclo module version (default: v0.6.0)
#   CH_DEADCODE_CMD  test override: command printing deadcode output
#   CH_GOCYCLO_CMD   test override: command printing gocyclo results
#   CH_SDK_ROOT      tree the SDK ledger scans (default: the checkout root)
#
# Output is one greppable line per budget, then one verdict line:
#   code-health: deadcode 40 (baseline 40) ok
#   code-health: gocyclo>40 6 (baseline 6) ok
#   code-health: sdk-legacy-components 34 (baseline 34) ok
#   code-health: raw-style-literals 91 (baseline 91) ok
#   code-health: capsules-raw-literals 108 (baseline 108) ok
#   code-health: GREEN (deadcode 40/40, gocyclo>40 6/6, sdk-legacy-components 34/34, ...)
# A red prints CODE-HEALTH RED plus the measured results that owe a cleanup.
#
# Exit codes: 0 every measured budget holds or sits under its baseline,
# 1 a budget GREW, 2 unmeasurable (tool, IO, output shape, baseline rot) or a
# refused baseline raise.

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
DIRS="${CH_DIRS:-cmd agent core harness api llm}"
OVER="${CH_OVER:-40}"
DEADCODE_VER="${CH_DEADCODE_VER:-v0.53.0}"
DEADCODE_TARGET_OS="${CH_DEADCODE_TARGET_OS:-linux}"
DEADCODE_TARGET_ARCH="${CH_DEADCODE_TARGET_ARCH:-amd64}"
GOCYCLO_VER="${CH_GOCYCLO_VER:-v0.6.0}"
# CH_BASELINE is resolved from the checkout root (below), so a relative
# spelling means the same file wherever the caller stood.
BASELINE="${CH_BASELINE:-$SCRIPT_DIR/code-health.baseline}"
SDK_SCRIPT="$SCRIPT_DIR/sdk-adoption.sh"

LEG=all
UPDATE=0

die() {
  echo "code-health: $*" >&2
  exit 2
}

usage() {
  awk 'NR == 1 { next } /^#/ { started = 1; sub(/^# ?/, ""); print; next } started { exit }' "${BASH_SOURCE[0]}"
}

while [ $# -gt 0 ]; do
  case "$1" in
    --leg)
      [ $# -ge 2 ] || die "--leg needs a value (all|both|deadcode|gocyclo|sdk)"
      LEG="$2"
      shift
      ;;
    --leg=*) LEG="${1#--leg=}" ;;
    --update) UPDATE=1 ;;
    -h | --help)
      usage
      exit 0
      ;;
    *) die "unknown arg '$1' (try --help)" ;;
  esac
  shift
done

case "$LEG" in
  all | both | deadcode | gocyclo | sdk) ;;
  *) die "--leg must be all, both, deadcode, gocyclo or sdk (got '$LEG')" ;;
esac

case "$OVER" in
  '' | *[!0-9]*) die "CH_OVER must be an integer (got '$OVER')" ;;
esac

# Measure from the checkout root: the package roots are relative, and a run
# from a subdirectory finds nothing - a false zero that passes.
if ROOT="$(git rev-parse --show-toplevel 2>/dev/null)"; then
  cd "$ROOT" || die "cannot enter the checkout root $ROOT"
fi
for d in $DIRS; do
  [ -d "$d" ] || die "package root '$d' does not exist in $(pwd) - run this from the checkout"
done

[ -f "$BASELINE" ] || die "no baseline file at $BASELINE (it records the budgets; without it nothing is bounded)"
[ -r "$BASELINE" ] || die "baseline $BASELINE is unreadable"

# baseline_of <key>: the recorded budget. A missing key is baseline rot - the
# leg would otherwise be unbounded, which is the gate silently switching off.
baseline_of() {
  local key="$1" val
  val="$(awk -v k="$key" '$1 == k { print $2; found = 1; exit } END { if (!found) exit 1 }' "$BASELINE")"
  [ -n "$val" ] || die "baseline $BASELINE has no '$key' line - a budget with no baseline is a gate with no bite"
  case "$val" in
    *[!0-9]*) die "baseline $BASELINE: '$key' is not an integer (got '$val')" ;;
  esac
  printf '%s' "$val"
}

want_deadcode() { [ "$LEG" = all ] || [ "$LEG" = both ] || [ "$LEG" = deadcode ]; }
want_gocyclo() { [ "$LEG" = all ] || [ "$LEG" = both ] || [ "$LEG" = gocyclo ]; }
want_sdk() { [ "$LEG" = all ] || [ "$LEG" = sdk ]; }

# ---- measurement -------------------------------------------------------
# Each measure_* sets DEAD_N/CYC_N (the count) and DEAD_LINES/CYC_LINES (the
# recognized result lines), and returns 2 (cause on stderr) when the tool did
# not produce a measurement. Never 0 on failure. These are globals, not echo
# returns: the result lines feed the red receipt, and a $( ) call would drop
# them with its subshell.

DEAD_LINES=()
CYC_LINES=()
DEAD_N=""
CYC_N=""

measure_deadcode() {
  local out rc errf pats=() d line
  DEAD_LINES=()
  DEAD_N=""
  errf="$(mktemp "${TMPDIR:-/tmp}/code-health-dead.XXXXXX")" || die "mktemp failed (no scratch dir)"
  if [ -n "${CH_DEADCODE_CMD:-}" ]; then
    out="$(bash -c "$CH_DEADCODE_CMD" 2>"$errf")"
    rc=$?
  else
    command -v go >/dev/null 2>&1 || {
      rm -f "$errf"
      echo "code-health: deadcode leg needs go on PATH (or CH_DEADCODE_CMD)" >&2
      return 2
    }
    for d in $DIRS; do pats+=("./$d/..."); done
    # The count belongs to the build, not to the host: the same tree gives a different
    # number on every system. The tool is built for the host, and the one fixed target
    # is set only for the tool's own run, so every host gives the same count.
    toolbin="$(mktemp -d "${TMPDIR:-/tmp}/code-health-deadcode-tool.XXXXXX")" || return 2
    if ! GOBIN="$toolbin" go install "golang.org/x/tools/cmd/deadcode@$DEADCODE_VER" 2>"$errf"; then
      echo "code-health: deadcode leg could not build its tool:" >&2
      sed 's/^/    /' "$errf" >&2 || true
      rm -f "$errf"; rm -rf "$toolbin"
      return 2
    fi
    # The target is exported inside a subshell: a value set in front of an
    # assignment stays in the shell and never reaches the tool.
    out="$(GOOS="$DEADCODE_TARGET_OS" GOARCH="$DEADCODE_TARGET_ARCH" "$toolbin/deadcode" "${pats[@]}" 2>"$errf")"
    rc=$?
    rm -f "$errf"; rm -rf "$toolbin"
  fi
  if [ "$rc" != 0 ]; then
    echo "code-health: deadcode leg did not run (rc $rc):" >&2
    sed 's/^/    /' "$errf" >&2 || true
    rm -f "$errf"
    return 2
  fi
  while IFS= read -r line; do
    [ -n "$line" ] || continue
    case "$line" in
      *": unreachable "*)
        DEAD_LINES+=("$line")
        DEAD_N=$((DEAD_N + 1))
        ;;
      *)
        echo "code-health: deadcode leg printed an unrecognized line - the tool's output shape changed and this gate no longer counts it: $line" >&2
        rm -f "$errf"
        return 2
        ;;
    esac
  done <<<"$out"
  DEAD_N="${DEAD_N:-0}"
  rm -f "$errf"
  return 0
}

measure_gocyclo() {
  local out rc errf line
  CYC_LINES=()
  CYC_N=""
  errf="$(mktemp "${TMPDIR:-/tmp}/code-health-cyc.XXXXXX")" || die "mktemp failed (no scratch dir)"
  if [ -n "${CH_GOCYCLO_CMD:-}" ]; then
    out="$(bash -c "$CH_GOCYCLO_CMD" 2>"$errf")"
    rc=$?
  elif command -v gocyclo >/dev/null 2>&1; then
    out="$(gocyclo -over "$OVER" -ignore '_test\.go' $DIRS 2>"$errf")"
    rc=$?
  elif command -v go >/dev/null 2>&1; then
    out="$(go run "github.com/fzipp/gocyclo/cmd/gocyclo@$GOCYCLO_VER" -over "$OVER" -ignore '_test\.go' $DIRS 2>"$errf")"
    rc=$?
  else
    rm -f "$errf"
    echo "code-health: gocyclo leg needs gocyclo or go on PATH (or CH_GOCYCLO_CMD)" >&2
    return 2
  fi
  # gocyclo exits 1 whenever it FOUND results - a non-zero status is only a
  # failure when no result line came back (a build error, a bad flag).
  while IFS= read -r line; do
    [ -n "$line" ] || continue
    if [[ "$line" =~ ^[0-9]+[[:space:]].*\.go:[0-9]+:[0-9]+$ ]]; then
      CYC_LINES+=("$line")
      CYC_N=$((CYC_N + 1))
    else
      echo "code-health: gocyclo leg printed an unrecognized line - the tool's output shape changed and this gate no longer counts it: $line" >&2
      rm -f "$errf"
      return 2
    fi
  done <<<"$out"
  if [ "${CYC_N:-0}" -eq 0 ] && [ "$rc" != 0 ]; then
    echo "code-health: gocyclo leg did not run (rc $rc):" >&2
    sed 's/^/    /' "$errf" >&2 || true
    rm -f "$errf"
    return 2
  fi
  CYC_N="${CYC_N:-0}"
  rm -f "$errf"
  return 0
}

# The SDK family comes from the ledger script, not a tool chain: a non-zero
# exit, a missing key or an unrecognized culprit class is UNMEASURABLE (2) -
# three zeros would read as total adoption.
SDK_LEGACY_N=""
SDK_RAW_N=""
SDK_CAPS_N=""
SDK_LEGACY_LINES=()
SDK_RAW_LINES=()
SDK_CAPS_LINES=()

measure_sdk() {
  local out key detail val
  [ -f "$SDK_SCRIPT" ] || {
    echo "code-health: sdk legs need the ledger script $SDK_SCRIPT" >&2
    return 2
  }
  if ! out="$(SDK_ROOT="${CH_SDK_ROOT:-$(pwd)}" bash "$SDK_SCRIPT" --budgets 2>&1)"; then
    echo "code-health: sdk ledger did not run:" >&2
    printf '%s\n' "$out" | sed 's/^/    /' >&2
    return 2
  fi
  for key in sdk-legacy-components raw-style-literals capsules-raw-literals; do
    val="$(awk -F= -v k="$key" '$1 == k { print $2; found = 1; exit } END { if (!found) exit 1 }' <<<"$out")"
    if [ -z "$val" ]; then
      echo "code-health: sdk ledger printed no '$key' line - its output shape changed and this gate no longer counts it" >&2
      return 2
    fi
    case "$val" in
      *[!0-9]*)
        echo "code-health: sdk ledger '$key' is not an integer (got '$val')" >&2
        return 2
        ;;
    esac
    case "$key" in
      sdk-legacy-components) SDK_LEGACY_N="$val" ;;
      raw-style-literals) SDK_RAW_N="$val" ;;
      capsules-raw-literals) SDK_CAPS_N="$val" ;;
    esac
  done
  if ! out="$(SDK_ROOT="${CH_SDK_ROOT:-$(pwd)}" bash "$SDK_SCRIPT" --culprits 2>&1)"; then
    echo "code-health: sdk ledger --culprits did not run:" >&2
    printf '%s\n' "$out" | sed 's/^/    /' >&2
    return 2
  fi
  while IFS=$'\t' read -r key detail; do
    [ -n "$key" ] || continue
    case "$key" in
      sdk-legacy-components) SDK_LEGACY_LINES+=("$detail") ;;
      raw-style-literals) SDK_RAW_LINES+=("$detail") ;;
      capsules-raw-literals) SDK_CAPS_LINES+=("$detail") ;;
      *)
        echo "code-health: sdk ledger printed an unrecognized culprit class '$key' - its output shape changed" >&2
        return 2
        ;;
    esac
  done <<<"$out"
  return 0
}

# ---- the verdict -------------------------------------------------------
REDS=0
PARTS=()

# judge <label> <count> <baseline> <lines...>: one greppable receipt line and
# a RED counter. Under baseline is a pass that OWES a ratchet, named here so
# the cleanup that earned it carries the --update.
judge() {
  local label="$1" count="$2" base="$3"
  shift 3
  if [ "$count" -gt "$base" ]; then
    printf 'code-health: %s %s (baseline %s) GREW +%s\n' "$label" "$count" "$base" "$((count - base))"
    REDS=$((REDS + 1))
    local line shown=0
    for line in "$@"; do
      printf '    %s\n' "$line"
      shown=$((shown + 1))
      [ "$shown" -lt 60 ] || {
        printf '    ... (%s more, output capped at 60)\n' "$(($# - shown))"
        break
      }
    done
  else
    if [ "$count" -lt "$base" ]; then
      printf 'code-health: %s %s (baseline %s) DOWN %s - ratchet it: scripts/code-health.sh --update\n' \
        "$label" "$count" "$base" "$((base - count))"
    else
      printf 'code-health: %s %s (baseline %s) ok\n' "$label" "$count" "$base"
    fi
  fi
}

if want_deadcode; then
  DEAD_BASE="$(baseline_of deadcode)" || exit 2
  measure_deadcode || exit 2
fi
if want_gocyclo; then
  CYC_BASE="$(baseline_of gocyclo40)" || exit 2
  measure_gocyclo || exit 2
fi
if want_sdk; then
  SDK_LEGACY_BASE="$(baseline_of sdk-legacy-components)" || exit 2
  SDK_RAW_BASE="$(baseline_of raw-style-literals)" || exit 2
  SDK_CAPS_BASE="$(baseline_of capsules-raw-literals)" || exit 2
  measure_sdk || exit 2
fi

# sync_pins <sdk-legacy> <raw> <capsules>: the SDK numbers live in three
# homes - the baseline, the pinned triple in the test fixture, and the header
# example above. --update writes all three so a ratchet cannot leave a pin
# behind and red the suite. Only the repo's own baseline beside this script
# qualifies: a CH_BASELINE temp or fixture copy leaves the other two alone.
sync_pins() {
  local sl="$1" sr="$2" sc="$3" base_dir base_real gate testf tmp
  base_dir="$(cd "$(dirname "$BASELINE")" 2>/dev/null && pwd)" || return 0
  base_real="${base_dir%/}/$(basename "$BASELINE")"
  [ "$base_real" = "$SCRIPT_DIR/code-health.baseline" ] || return 0
  gate="$SCRIPT_DIR/code-health.sh"
  testf="$SCRIPT_DIR/code-health_test.sh"
  [ -f "$gate" ] && [ -f "$testf" ] || return 0
  tmp="$(mktemp "${TMPDIR:-/tmp}/code-health-sync.XXXXXX")" || die "mktemp failed (no scratch dir)"
  awk -v sl="$sl" -v sr="$sr" -v sc="$sc" '
    /^for pair in sdk-legacy-components:[0-9][0-9]* raw-style-literals:[0-9][0-9]* capsules-raw-literals:[0-9][0-9]*; do$/ {
      print "for pair in sdk-legacy-components:" sl " raw-style-literals:" sr " capsules-raw-literals:" sc "; do"
      next
    }
    { print }' "$testf" >"$tmp" || { rm -f "$tmp"; die "could not write $tmp"; }
  cat "$tmp" >"$testf" || { rm -f "$tmp"; die "could not update $testf"; }
  awk -v sc="$sc" '
    /^#   code-health: capsules-raw-literals [0-9][0-9]* \(baseline [0-9][0-9]*\) ok$/ {
      print "#   code-health: capsules-raw-literals " sc " (baseline " sc ") ok"
      next
    }
    { print }' "$gate" >"$tmp" || { rm -f "$tmp"; die "could not write $tmp"; }
  cat "$tmp" >"$gate" || { rm -f "$tmp"; die "could not update $gate"; }
  rm -f "$tmp"
  echo "code-health: synced code-health_test.sh pins and code-health.sh header example"
}

# ---- --update: ratchet DOWN only ---------------------------------------
# A raise is refused here, not written: raising a budget is a card with a
# ruling quote, never a tool run.
if [ "$UPDATE" = 1 ]; then
  grew=0
  if want_deadcode && [ "$DEAD_N" -gt "$DEAD_BASE" ]; then
    echo "code-health: refusing --update - deadcode grew $DEAD_BASE -> $DEAD_N; raise that budget in a card with a ruling quote" >&2
    grew=1
  fi
  if want_gocyclo && [ "$CYC_N" -gt "$CYC_BASE" ]; then
    echo "code-health: refusing --update - gocyclo>$OVER grew $CYC_BASE -> $CYC_N; raise that budget in a card with a ruling quote" >&2
    grew=1
  fi
  if want_sdk && [ "$SDK_LEGACY_N" -gt "$SDK_LEGACY_BASE" ]; then
    echo "code-health: refusing --update - sdk-legacy-components grew $SDK_LEGACY_BASE -> $SDK_LEGACY_N; raise that budget in a card with a ruling quote" >&2
    grew=1
  fi
  if want_sdk && [ "$SDK_RAW_N" -gt "$SDK_RAW_BASE" ]; then
    echo "code-health: refusing --update - raw-style-literals grew $SDK_RAW_BASE -> $SDK_RAW_N; raise that budget in a card with a ruling quote" >&2
    grew=1
  fi
  if want_sdk && [ "$SDK_CAPS_N" -gt "$SDK_CAPS_BASE" ]; then
    echo "code-health: refusing --update - capsules-raw-literals grew $SDK_CAPS_BASE -> $SDK_CAPS_N; raise that budget in a card with a ruling quote" >&2
    grew=1
  fi
  [ "$grew" = 0 ] || exit 1
  tmp="$(mktemp "${TMPDIR:-/tmp}/code-health-base.XXXXXX")" || die "mktemp failed (no scratch dir)"
  awk -v d="$DEAD_N" -v g="$CYC_N" -v sl="$SDK_LEGACY_N" -v sr="$SDK_RAW_N" -v sc="$SDK_CAPS_N" '
    { if ($1 == "deadcode" && d != "") { print $1, d; next }
      if ($1 == "gocyclo40" && g != "") { print $1, g; next }
      if ($1 == "sdk-legacy-components" && sl != "") { print $1, sl; next }
      if ($1 == "raw-style-literals" && sr != "") { print $1, sr; next }
      if ($1 == "capsules-raw-literals" && sc != "") { print $1, sc; next }
      print }' "$BASELINE" >"$tmp" || { rm -f "$tmp"; die "could not write $tmp"; }
  mv "$tmp" "$BASELINE" || { rm -f "$tmp"; die "could not replace $BASELINE"; }
  if want_deadcode; then echo "code-health: baseline deadcode -> $DEAD_N"; fi
  if want_gocyclo; then echo "code-health: baseline gocyclo40 -> $CYC_N"; fi
  if want_sdk; then
    echo "code-health: baseline sdk-legacy-components -> $SDK_LEGACY_N"
    echo "code-health: baseline raw-style-literals -> $SDK_RAW_N"
    echo "code-health: baseline capsules-raw-literals -> $SDK_CAPS_N"
    sync_pins "$SDK_LEGACY_N" "$SDK_RAW_N" "$SDK_CAPS_N"
  fi
  exit 0
fi

if want_deadcode; then
  judge deadcode "$DEAD_N" "$DEAD_BASE" "${DEAD_LINES[@]+"${DEAD_LINES[@]}"}"
  PARTS+=("deadcode $DEAD_N/$DEAD_BASE")
fi
if want_gocyclo; then
  judge "gocyclo>$OVER" "$CYC_N" "$CYC_BASE" "${CYC_LINES[@]+"${CYC_LINES[@]}"}"
  PARTS+=("gocyclo>$OVER $CYC_N/$CYC_BASE")
fi
if want_sdk; then
  judge sdk-legacy-components "$SDK_LEGACY_N" "$SDK_LEGACY_BASE" "${SDK_LEGACY_LINES[@]+"${SDK_LEGACY_LINES[@]}"}"
  PARTS+=("sdk-legacy-components $SDK_LEGACY_N/$SDK_LEGACY_BASE")
  judge raw-style-literals "$SDK_RAW_N" "$SDK_RAW_BASE" "${SDK_RAW_LINES[@]+"${SDK_RAW_LINES[@]}"}"
  PARTS+=("raw-style-literals $SDK_RAW_N/$SDK_RAW_BASE")
  judge capsules-raw-literals "$SDK_CAPS_N" "$SDK_CAPS_BASE" "${SDK_CAPS_LINES[@]+"${SDK_CAPS_LINES[@]}"}"
  PARTS+=("capsules-raw-literals $SDK_CAPS_N/$SDK_CAPS_BASE")
fi

joined="$(printf '%s, ' "${PARTS[@]}")"
joined="${joined%, }"

if [ "$REDS" -gt 0 ]; then
  printf 'CODE-HEALTH RED: %s budget(s) grew past baseline (%s) - clean up, or raise the baseline in a card with a ruling quote\n' \
    "$REDS" "$joined"
  exit 1
fi
printf 'code-health: GREEN (%s)\n' "$joined"
exit 0
