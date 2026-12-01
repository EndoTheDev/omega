#!/usr/bin/env bash
set -uo pipefail

# code-health_test.sh - the fixture that proves scripts/code-health.sh BITES.
# Run: bash scripts/code-health_test.sh
#
# Two bug classes are the point, and neither is visible from a green run:
#   1. the comparison never bites (a grown budget still passes), and
#   2. a measurement that FAILED reads as zero (the tool dies, the tree then
#      scores perfect). Every case below pins one direction.
#
# The measurement is overridden with a scripted emitter (CH_DEADCODE_CMD /
# CH_GOCYCLO_CMD), so a case costs milliseconds; the real toolchain runs once,
# in the last case, against the recorded baseline to prove the wiring.

GATE="$(cd "$(dirname "$0")" && pwd)/code-health.sh"
BASELINE_REAL="$(cd "$(dirname "$0")" && pwd)/code-health.baseline"

pass=0
fail=0
ok() { pass=$((pass + 1)); }
bad() {
  fail=$((fail + 1))
  echo "FAIL: $1" >&2
}

tmpf() { mktemp "${TMPDIR:-/tmp}/ch-test.XXXXXX"; }

# fx_base <deadcode> <gocyclo>: a fixture baseline whose comment line must
# survive --update (a rewrite that drops comments is a silent file rewrite).
fx_base() {
  local f
  f="$(tmpf)" || return 1
  {
    echo "# fixture baseline - the comment must survive --update"
    echo "deadcode $1"
    echo "gocyclo40 $2"
  } >"$f"
  printf '%s' "$f"
}

# emitter <dead|cyc> <n>: a script printing n well-shaped results.
emitter() {
  local kind="$1" n="$2" f
  f="$(tmpf)" || return 1
  {
    echo '#!/usr/bin/env bash'
    echo 'i=1'
    if [ "$kind" = dead ]; then
      echo "while [ \$i -le $n ]; do echo \"a/f\$i.go:\$i:1: unreachable func: F\$i\"; i=\$((i+1)); done"
    else
      echo "while [ \$i -le $n ]; do echo \"\$((41+i)) big fn\$i a/b.go:\$i:1\"; i=\$((i+1)); done"
    fi
  } >"$f"
  printf '%s' "$f"
}

# run <baseline> <dead-cmd> <cyc-cmd> [gate args...]: stdout+stderr captured
# by the caller, status returned.
run() {
  local base="$1" dcmd="$2" ccmd="$3"
  shift 3
  CH_BASELINE="$base" CH_DEADCODE_CMD="$dcmd" CH_GOCYCLO_CMD="$ccmd" \
    bash "$GATE" "$@"
}

# ---- direction 1: at the recorded baseline it passes -------------------
b="$(fx_base 3 1)"
out="$(run "$b" "bash $(emitter dead 3)" "bash $(emitter cyc 1)" 2>&1)"
rc=$?
[ "$rc" = 0 ] && ok || bad "at baseline: expected rc 0, got $rc: $out"
grep -qxF 'code-health: GREEN (deadcode 3/3, gocyclo>40 1/1)' <<<"$out" \
  && ok || bad "at baseline: the GREEN receipt is missing or misshapen: $out"

# ---- direction 2: growth bites, one leg at a time ----------------------
out="$(run "$b" "bash $(emitter dead 4)" "bash $(emitter cyc 1)" 2>&1)"
rc=$?
[ "$rc" = 1 ] && ok || bad "deadcode growth: expected rc 1, got $rc: $out"
grep -qF 'code-health: deadcode 4 (baseline 3) GREW +1' <<<"$out" \
  && ok || bad "deadcode growth: the named delta line is missing: $out"
grep -qF 'CODE-HEALTH RED' <<<"$out" \
  && ok || bad "deadcode growth: no RED verdict: $out"
grep -qF 'a/f4.go:4:1: unreachable func: F4' <<<"$out" \
  && ok || bad "deadcode growth: the offending result is not printed: $out"

out="$(run "$b" "bash $(emitter dead 3)" "bash $(emitter cyc 2)" 2>&1)"
rc=$?
[ "$rc" = 1 ] && ok || bad "gocyclo growth: expected rc 1, got $rc: $out"
grep -qF 'code-health: gocyclo>40 2 (baseline 1) GREW +1' <<<"$out" \
  && ok || bad "gocyclo growth: the named delta line is missing: $out"

# ---- direction 3: a drop passes and names the ratchet ------------------
out="$(run "$b" "bash $(emitter dead 1)" "bash $(emitter cyc 1)" 2>&1)"
rc=$?
[ "$rc" = 0 ] && ok || bad "a drop: expected rc 0, got $rc: $out"
grep -qF 'deadcode 1 (baseline 3) DOWN 2 - ratchet it: scripts/code-health.sh --update' <<<"$out" \
  && ok || bad "a drop: the ratchet hint is missing: $out"

# ---- direction 4: a failed tool is unmeasurable, never zero -----------
out="$(run "$b" false "bash $(emitter cyc 1)" 2>&1)"
rc=$?
[ "$rc" = 2 ] && ok || bad "deadcode tool failure: expected rc 2, got $rc: $out"
out="$(run "$b" "bash $(emitter dead 3)" false 2>&1)"
rc=$?
[ "$rc" = 2 ] && ok || bad "gocyclo tool failure: expected rc 2, got $rc: $out"

# ---- direction 5: an unrecognized output shape is unmeasurable --------
out="$(run "$b" 'echo noise' "bash $(emitter cyc 1)" 2>&1)"
rc=$?
[ "$rc" = 2 ] && ok || bad "deadcode shape rot: expected rc 2, got $rc: $out"
out="$(run "$b" "bash $(emitter dead 3)" 'echo noise' 2>&1)"
rc=$?
[ "$rc" = 2 ] && ok || bad "gocyclo shape rot: expected rc 2, got $rc: $out"

# ---- --update writes DOWN only ----------------------------------------
b="$(fx_base 3 1)"
out="$(run "$b" "bash $(emitter dead 4)" "bash $(emitter cyc 1)" --update 2>&1)"
rc=$?
[ "$rc" = 1 ] && ok || bad "--update raise: expected rc 1, got $rc: $out"
grep -qF 'refusing --update - deadcode grew 3 -> 4' <<<"$out" \
  && ok || bad "--update raise: the refusal is not named: $out"
grep -qxF 'deadcode 3' "$b" && ok || bad "--update raise: the baseline was rewritten to a raise"

out="$(run "$b" "bash $(emitter dead 1)" "bash $(emitter cyc 0)" --update 2>&1)"
rc=$?
[ "$rc" = 0 ] && ok || bad "--update drop: expected rc 0, got $rc: $out"
grep -qxF 'deadcode 1' "$b" && ok || bad "--update drop: deadcode did not ratchet down"
grep -qxF 'gocyclo40 0' "$b" && ok || bad "--update drop: gocyclo did not ratchet down"
grep -qF 'the comment must survive --update' "$b" \
  && ok || bad "--update drop: the rewrite ate the file's comments"

# ---- --leg gocyclo leaves the deadcode leg alone ----------------------
b="$(fx_base 3 1)"
out="$(run "$b" false "bash $(emitter cyc 1)" --leg gocyclo 2>&1)"
rc=$?
[ "$rc" = 0 ] && ok || bad "--leg gocyclo: expected rc 0 with the deadcode leg off, got $rc: $out"
grep -qF 'deadcode' <<<"$out" \
  && bad "--leg gocyclo: a deadcode line leaked into a gocyclo-only run: $out"
ok

# ---- baseline rot is unmeasurable, not unbounded ----------------------
f="$(tmpf)"
printf 'deadcode 3\n' >"$f"
out="$(run "$f" "bash $(emitter dead 3)" "bash $(emitter cyc 0)" 2>&1)"
rc=$?
[ "$rc" = 2 ] && ok || bad "baseline rot: expected rc 2 for a missing leg, got $rc: $out"

# ---- the real wiring: this tree at the recorded baseline --------------
# Two directions on the REAL measurement, not the emitters: the recorded
# baseline holds, and a baseline just below the measured count reds. The
# deadcode leg is left out (a whole-program build; the release job carries
# both legs, and the emitters above pin its comparison logic).
if command -v gocyclo >/dev/null 2>&1 || command -v go >/dev/null 2>&1; then
  out="$(CH_BASELINE="$BASELINE_REAL" bash "$GATE" --leg gocyclo 2>&1)"
  rc=$?
  [ "$rc" = 0 ] && ok || bad "real tree: the gocyclo budget does not hold at the recorded baseline: $out"
  grep -qF 'code-health: GREEN (gocyclo>40' <<<"$out" \
    && ok || bad "real tree: no GREEN receipt from the real measurement: $out"
  n="$(sed -n 's/^code-health: gocyclo>40 \([0-9][0-9]*\) (baseline [0-9][0-9]*) .*/\1/p' <<<"$out")"
  if [ -n "$n" ] && [ "$n" -gt 0 ]; then
    lowered="$(tmpf)"
    printf 'gocyclo40 %s\n' "$((n - 1))" >"$lowered"
    out="$(CH_BASELINE="$lowered" bash "$GATE" --leg gocyclo 2>&1)"
    rc=$?
    [ "$rc" = 1 ] && ok \
      || bad "real tree: a baseline one below the measured $n did not red (rc $rc): $out"
    grep -qF 'CODE-HEALTH RED' <<<"$out" \
      && ok || bad "real tree: the lowered baseline printed no RED verdict: $out"
  else
    echo "SKIP: real-tree bite - the measured gocyclo count is 0 (nothing to lower below)"
    ok
  fi
  # The package roots are relative: a run from a subdirectory must measure the
  # same tree, not find nothing and score a false zero.
  out="$(cd "$(dirname "$GATE")" && CH_BASELINE="$BASELINE_REAL" bash "$GATE" --leg gocyclo 2>&1)"
  rc=$?
  [ "$rc" = 0 ] || bad "subdir run: the gate red out of scripts/ (rc $rc): $out"
  case "$out" in
    *"gocyclo>40 $n (baseline"*) ok ;;
    *) bad "subdir run: the gate measured a different tree from scripts/ (rc $rc): $out" ;;
  esac
else
  echo "SKIP: real-tree leg - neither gocyclo nor go on PATH"
  ok
  ok
fi

echo "code-health_test: $pass ok, $fail fail"
[ "$fail" -eq 0 ] || exit 1
exit 0
