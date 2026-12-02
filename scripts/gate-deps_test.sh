#!/usr/bin/env bash
set -uo pipefail

# gate-deps_test.sh - fixture tests for scripts/gate-deps.sh.
# Run: bash scripts/gate-deps_test.sh
#
# Every case but S8 drives a fixture through OMEGA_GATE_FIXTURE, so the
# verdict is the script's own scan logic and not this checkout's shape.
# S8 is the live run: the gate must be green on a clean tree.
#
# The acceptance case is S3: api/ importing harness/ reds. Before api/ was in
# the framework list the same fixture passed, which is exactly the difference
# between a check and a tree that happens to be clean.

HERE="$(cd "$(dirname "$0")" && pwd)"
SCRIPT="$HERE/gate-deps.sh"
FIXDIR="$HERE/gate-deps_testdata"

pass=0
fail=0
ok() { pass=$((pass + 1)); }
bad() { fail=$((fail + 1)); echo "FAIL: $1" >&2; }

# run_fix <fixture> -> RC, OUT
run_fix() {
	OUT="$(OMEGA_GATE_FIXTURE="$FIXDIR/$1" bash "$SCRIPT" 2>&1)"
	RC=$?
}

# --- the two original tiers keep their red ----------------------------------

# S1: llm/agent - a direct hit and a closure hit are both named, both counted
run_fix bad.txt
[ "$RC" -eq 1 ] && ok || bad "S1: bad.txt must exit 1, got $RC: $OUT"
grep -q 'dep-law violation: github.com/EndoTheDev/omega/agent (framework) imports github.com/EndoTheDev/omega/harness/store (opinion capsule)' <<<"$OUT" &&
	ok || bad "S1: the direct framework->opinion hit is not named: $OUT"
grep -q 'framework dep closure includes github.com/EndoTheDev/omega/harness/store' <<<"$OUT" &&
	ok || bad "S1: the closure hit is not named: $OUT"
grep -q '^2 dep-law violation(s)' <<<"$OUT" && ok ||
	bad "S1: expected 2 violations (one direct, one closure): $OUT"
grep -q 'framework (core/ agent/ llm/ api/)' <<<"$OUT" && ok ||
	bad "S1: the verdict does not name the framework tier: $OUT"

# --- the new tiers: core/ and api/ -----------------------------------------

# S2: api/ importing harness/ is the gap this card closes
run_fix api-bad.txt
[ "$RC" -eq 1 ] && ok || bad "S2: api-bad.txt must exit 1, got $RC: $OUT"
grep -q 'dep-law violation: github.com/EndoTheDev/omega/api (framework) imports github.com/EndoTheDev/omega/harness/store (opinion capsule)' <<<"$OUT" &&
	ok || bad "S2: the api/ direct hit is not named: $OUT"
grep -q '^1 dep-law violation(s)' <<<"$OUT" && ok ||
	bad "S2: expected exactly 1 violation: $OUT"

# S3: core/ importing harness/ (core is stdlib-only today; the gate holds it
# independently of core/importability_test.go)
run_fix core-bad.txt
[ "$RC" -eq 1 ] && ok || bad "S3: core-bad.txt must exit 1, got $RC: $OUT"
grep -q 'dep-law violation: github.com/EndoTheDev/omega/core (framework) imports github.com/EndoTheDev/omega/harness/datadir (opinion capsule)' <<<"$OUT" &&
	ok || bad "S3: the core/ direct hit is not named: $OUT"

# S4: a transitive edge through a clean framework package still reds - the
# api/ leg must cover the closure, not just the direct imports
run_fix api-transitive-bad.txt
[ "$RC" -eq 1 ] && ok || bad "S4: api-transitive-bad.txt must exit 1, got $RC: $OUT"
grep -q 'framework dep closure includes github.com/EndoTheDev/omega/harness/store' <<<"$OUT" &&
	ok || bad "S4: the api/ closure hit is not named: $OUT"

# --- the legal shapes stay green -------------------------------------------

# S5: harness -> harness is legal (harness/README.md), and a capsule reading
# the framework is the intended direction
run_fix opinion-clean.txt
[ "$RC" -eq 0 ] && ok || bad "S5: opinion-clean.txt must pass, got $RC: $OUT"
grep -q 'dep-law violation' <<<"$OUT" && bad "S5: a legal opinion edge was flagged: $OUT" || ok

# S6: framework -> framework edges are the graph, not a violation; and the
# harness match is the dir, never the bare prefix (harnessx/ stays legal)
run_fix clean.txt
[ "$RC" -eq 0 ] && ok || bad "S6: clean.txt must pass, got $RC: $OUT"
grep -q 'dep-law violation' <<<"$OUT" && bad "S6: a legal framework edge was flagged: $OUT" || ok

# --- the gate itself -------------------------------------------------------

# S7: the scan covers all four framework roots; a revert to llm/agent only
# must fail here, not in a live tree that happens to be clean
for root in ./llm/... ./agent/... ./core/... ./api/...; do
	grep -qF "$root" "$SCRIPT" && ok || bad "S7: the framework list lost $root"
done

# S8: the live tree passes (production imports, this checkout)
OUT="$(bash "$SCRIPT" 2>&1)"
RC=$?
[ "$RC" -eq 0 ] && ok || bad "S8: the gate reds on this tree: $OUT"
[ -z "$OUT" ] || bad "S8: a green run must be silent, got: $OUT"

# S9: the harness->harness allowance is stated where the scan can read it -
# the header cites harness/README.md so a later "hardening" cannot silently
# ban legal capsule edges
grep -q 'harness -> harness' "$SCRIPT" && ok ||
	bad "S9: the harness->harness allowance is not stated in gate-deps.sh"
grep -q 'harness/README.md' "$SCRIPT" && ok ||
	bad "S9: the allowance no longer cites harness/README.md"

# --- P1: no assertion may pipe into grep -q -------------------------------
# `printf '%s' "$OUT" | grep -q` under pipefail hands back the WRITER's
# SIGPIPE when grep exits at the FIRST match, so a line that IS present reads
# as missing and the case goes red on a healthy SUT: nightly-only,
# timing-dependent, and the debugging run always passes. A herestring has no
# writer, so grep's early exit costs nothing.
PIPE_SHAPE='\|[[:space:]]*grep[[:space:]]+-[a-zA-Z]*q'
SELF="$HERE/$(basename "$0")"
piped="$(grep -vE '^[[:space:]]*#' "$SELF" | grep -nE "$PIPE_SHAPE")"
[ -z "$piped" ] && ok ||
	bad "P1: an assertion pipes into grep -q (writer SIGPIPE under pipefail): $piped"
# assembled from PIPE_TOKEN, never written out: the detector scans THIS file
PIPE_TOKEN='|'
PIPE_SAMPLE="printf '%s' \"\$OUT\" $PIPE_TOKEN grep -q 'x'"
grep -qE "$PIPE_SHAPE" <<<"$PIPE_SAMPLE" && ok ||
	bad "P1: the detector no longer sees the pre-fix pipe shape"

echo
echo "gate-deps_test: $pass ok, $fail fail"
[ "$fail" -eq 0 ]
