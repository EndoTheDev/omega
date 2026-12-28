#!/usr/bin/env bash
set -uo pipefail

# code-health_test.sh - the fixture that proves scripts/code-health.sh BITES.
# Run: bash scripts/code-health_test.sh
#
# Two bug classes are the point, and neither is visible from a green run:
#   1. the comparison never bites (a grown budget still passes), and
#   2. a measurement that FAILED reads as zero (the tool dies, the tree then
#      scores perfect). Every case below pins one direction, for every budget
#      family: the two Go numbers (scripted emitters) and the three webui SDK
#      numbers (a real fixture tree the ledger scans).
#
# The Go measurement is overridden with a scripted emitter (CH_DEADCODE_CMD /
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

# The SDK fixture tree: three components, one per ledger class.
#   KitOnly  kit chrome + a raw hex      -> Tier A only, 1 webui literal
#   Both     kit chrome + token styles   -> on the SDK
#   Capsule  no kit + an rgba() literal  -> Tier B only, 1 capsule literal
sdk_fixture() {
  local fx
  fx="$(mktemp -d "${TMPDIR:-/tmp}/ch-sdk.XXXXXX")" || return 1
  mkdir -p "$fx/webui/app/components/chat" "$fx/harness/demo/ui"
  cat >"$fx/webui/app/components/chat/KitOnly.vue" <<'VUE'
<template>
  <Icon name="dot" />
</template>

<style scoped>
.legacy {
  color: #fff;
}
</style>
VUE
  cat >"$fx/webui/app/components/chat/Both.vue" <<'VUE'
<template>
  <TabBand />
</template>

<style scoped>
.both {
  color: var(--fg);
}
</style>
VUE
  cat >"$fx/harness/demo/ui/Capsule.vue" <<'VUE'
<template>
  <div class="cap" />
</template>

<style scoped>
.cap {
  background: rgba(0, 0, 0, 0.5);
}
</style>
VUE
  printf '%s' "$fx"
}

SDK_FX="$(sdk_fixture)" || {
  echo "ch-test: could not build the SDK fixture tree" >&2
  exit 1
}
trap 'rm -rf "$SDK_FX"' EXIT

# fx_base <deadcode> <gocyclo> [legacy] [raw] [capsules]: a fixture baseline
# whose comment line must survive --update (a rewrite that drops comments is a
# silent file rewrite). The SDK numbers default to the fixture tree's own
# measurement (2 legacy, 1 webui literal, 1 capsule literal).
fx_base() {
  local f
  f="$(tmpf)" || return 1
  {
    echo "# fixture baseline - the comment must survive --update"
    echo "deadcode $1"
    echo "gocyclo40 $2"
    echo "sdk-legacy-components ${3:-2}"
    echo "raw-style-literals ${4:-1}"
    echo "capsules-raw-literals ${5:-1}"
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

# run <baseline> <dead-cmd> <cyc-cmd> [gate args...]: the SDK leg scans the
# fixture tree, so no case reads the checkout's own webui.
run() {
  local base="$1" dcmd="$2" ccmd="$3"
  shift 3
  CH_BASELINE="$base" CH_DEADCODE_CMD="$dcmd" CH_GOCYCLO_CMD="$ccmd" CH_SDK_ROOT="$SDK_FX" \
    bash "$GATE" "$@"
}

# ---- direction 1: at the recorded baseline it passes -------------------
b="$(fx_base 3 1)"
out="$(run "$b" "bash $(emitter dead 3)" "bash $(emitter cyc 1)" 2>&1)"
rc=$?
[ "$rc" = 0 ] && ok || bad "at baseline: expected rc 0, got $rc: $out"
grep -qxF 'code-health: GREEN (deadcode 3/3, gocyclo>40 1/1, sdk-legacy-components 2/2, raw-style-literals 1/1, capsules-raw-literals 1/1)' <<<"$out" \
  && ok || bad "at baseline: the GREEN receipt is missing or misshapen: $out"

# ---- direction 2: growth bites, one budget at a time ------------------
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

# ---- direction 3: each SDK budget bites and names the literal ---------
b="$(fx_base 3 1 1 1 1)"
out="$(run "$b" "bash $(emitter dead 3)" "bash $(emitter cyc 1)" 2>&1)"
rc=$?
[ "$rc" = 1 ] && ok || bad "sdk legacy growth: expected rc 1, got $rc: $out"
grep -qF 'code-health: sdk-legacy-components 2 (baseline 1) GREW +1' <<<"$out" \
  && ok || bad "sdk legacy growth: the named delta line is missing: $out"
grep -qF 'webui/app/components/chat/KitOnly.vue' <<<"$out" \
  && ok || bad "sdk legacy growth: the offending component is not named: $out"
# WORK 2: the red names the file AND the literal, as deadcode names its result.
grep -qF 'webui/app/components/chat/KitOnly.vue:7: color: #fff;' <<<"$out" \
  && ok || bad "sdk legacy growth: the offending literal is not quoted: $out"

b="$(fx_base 3 1 2 0 1)"
out="$(run "$b" "bash $(emitter dead 3)" "bash $(emitter cyc 1)" 2>&1)"
rc=$?
[ "$rc" = 1 ] && ok || bad "raw literal growth: expected rc 1, got $rc: $out"
grep -qF 'code-health: raw-style-literals 1 (baseline 0) GREW +1' <<<"$out" \
  && ok || bad "raw literal growth: the named delta line is missing: $out"
grep -qF 'webui/app/components/chat/KitOnly.vue' <<<"$out" \
  && ok || bad "raw literal growth: the offending file is not named: $out"
grep -qF 'webui/app/components/chat/KitOnly.vue:7: color: #fff;' <<<"$out" \
  && ok || bad "raw literal growth: the offending literal is not quoted: $out"

b="$(fx_base 3 1 2 1 0)"
out="$(run "$b" "bash $(emitter dead 3)" "bash $(emitter cyc 1)" 2>&1)"
rc=$?
[ "$rc" = 1 ] && ok || bad "capsule literal growth: expected rc 1, got $rc: $out"
grep -qF 'code-health: capsules-raw-literals 1 (baseline 0) GREW +1' <<<"$out" \
  && ok || bad "capsule literal growth: the named delta line is missing: $out"
grep -qF 'harness/demo/ui/Capsule.vue' <<<"$out" \
  && ok || bad "capsule literal growth: the offending file is not named: $out"
grep -qF 'harness/demo/ui/Capsule.vue:7: background: rgba(0, 0, 0, 0.5);' <<<"$out" \
  && ok || bad "capsule literal growth: the offending literal is not quoted: $out"

# ---- direction 4: a drop passes and names the ratchet -----------------
b="$(fx_base 3 1 3 2 2)"
out="$(run "$b" "bash $(emitter dead 1)" "bash $(emitter cyc 1)" 2>&1)"
rc=$?
[ "$rc" = 0 ] && ok || bad "a drop: expected rc 0, got $rc: $out"
grep -qF 'deadcode 1 (baseline 3) DOWN 2 - ratchet it: scripts/code-health.sh --update' <<<"$out" \
  && ok || bad "a drop: the ratchet hint is missing: $out"
for key in sdk-legacy-components raw-style-literals capsules-raw-literals; do
  grep -qF "code-health: $key" <<<"$out" \
    && ok || bad "a drop: the $key line is missing: $out"
done
grep -qF 'code-health: sdk-legacy-components 2 (baseline 3) DOWN 1' <<<"$out" \
  && ok || bad "a drop: the sdk ratchet hint is missing: $out"

# ---- direction 5: a failed tool is unmeasurable, never zero -----------
out="$(run "$b" false "bash $(emitter cyc 1)" 2>&1)"
rc=$?
[ "$rc" = 2 ] && ok || bad "deadcode tool failure: expected rc 2, got $rc: $out"
out="$(run "$b" "bash $(emitter dead 3)" false 2>&1)"
rc=$?
[ "$rc" = 2 ] && ok || bad "gocyclo tool failure: expected rc 2, got $rc: $out"

# An SDK tree with no .vue at all is unmeasurable, never three zeros.
empty="$(mktemp -d "${TMPDIR:-/tmp}/ch-empty.XXXXXX")"
out="$(CH_BASELINE="$b" CH_DEADCODE_CMD="bash $(emitter dead 3)" CH_GOCYCLO_CMD="bash $(emitter cyc 1)" CH_SDK_ROOT="$empty" \
  bash "$GATE" --leg sdk 2>&1)"
rc=$?
rm -rf "$empty"
[ "$rc" = 2 ] && ok || bad "sdk empty tree: expected rc 2, got $rc: $out"
grep -qF 'sdk ledger did not run' <<<"$out" \
  && ok || bad "sdk empty tree: the unmeasurable cause is not named: $out"

# ---- direction 6: an unrecognized output shape is unmeasurable --------
b="$(fx_base 3 1)"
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

b="$(fx_base 3 1 1 1 1)"
out="$(run "$b" "bash $(emitter dead 3)" "bash $(emitter cyc 1)" --update 2>&1)"
rc=$?
[ "$rc" = 1 ] && ok || bad "--update sdk raise: expected rc 1, got $rc: $out"
grep -qF 'refusing --update - sdk-legacy-components grew 1 -> 2' <<<"$out" \
  && ok || bad "--update sdk raise: the refusal is not named: $out"

b="$(fx_base 3 1)"
out="$(run "$b" "bash $(emitter dead 1)" "bash $(emitter cyc 0)" --update 2>&1)"
rc=$?
[ "$rc" = 0 ] && ok || bad "--update drop: expected rc 0, got $rc: $out"
grep -qxF 'deadcode 1' "$b" && ok || bad "--update drop: deadcode did not ratchet down"
grep -qxF 'gocyclo40 0' "$b" && ok || bad "--update drop: gocyclo did not ratchet down"
grep -qxF 'sdk-legacy-components 2' "$b" && ok || bad "--update drop: sdk-legacy-components did not ratchet down"
grep -qxF 'raw-style-literals 1' "$b" && ok || bad "--update drop: raw-style-literals did not ratchet down"
grep -qxF 'capsules-raw-literals 1' "$b" && ok || bad "--update drop: capsules-raw-literals did not ratchet down"
grep -qF 'the comment must survive --update' "$b" \
  && ok || bad "--update drop: the rewrite ate the file's comments"

# ---- --update writes all three homes of the SDK numbers ----------------
# A ratchet that writes only the baseline leaves the test pin and the header
# example behind, and the suite then reds the tree. The sandbox copy carries
# the gate, the test, the ledger and a raised fixture baseline: --update must
# move the baseline, the pinned triple and the example together, changing no
# other byte. A CH_BASELINE fixture copy in the repo leaves the repo's own
# files byte-identical.
sb="$(mktemp -d "${TMPDIR:-/tmp}/ch-sync.XXXXXX")"
gate_dir="$(dirname "$GATE")"
cp "$GATE" "$gate_dir/code-health_test.sh" "$gate_dir/sdk-adoption.sh" "$sb/"
b="$(fx_base 3 1 5 2 2)"
cp "$b" "$sb/code-health.baseline"
out="$(CH_DEADCODE_CMD="bash $(emitter dead 3)" CH_GOCYCLO_CMD="bash $(emitter cyc 1)" CH_SDK_ROOT="$SDK_FX" \
  bash "$sb/code-health.sh" --update 2>&1)"
rc=$?
[ "$rc" = 0 ] && ok || bad "update sync: expected rc 0, got $rc: $out"
grep -qxF 'sdk-legacy-components 2' "$sb/code-health.baseline" \
  && ok || bad "update sync: the sandbox baseline sdk-legacy-components did not move"
grep -qxF 'raw-style-literals 1' "$sb/code-health.baseline" \
  && ok || bad "update sync: the sandbox baseline raw-style-literals did not move"
grep -qxF 'capsules-raw-literals 1' "$sb/code-health.baseline" \
  && ok || bad "update sync: the sandbox baseline capsules-raw-literals did not move"
grep -qxF 'for pair in sdk-legacy-components:2 raw-style-literals:1 capsules-raw-literals:1; do' "$sb/code-health_test.sh" \
  && ok || bad "update sync: the sandbox test pin did not follow the ratchet"
grep -qxF '#   code-health: capsules-raw-literals 1 (baseline 1) ok' "$sb/code-health.sh" \
  && ok || bad "update sync: the sandbox header example did not follow the ratchet"
[ "$(diff "$GATE" "$sb/code-health.sh" | grep -c '^[<>]')" = 2 ] \
  && ok || bad "update sync: the script rewrite touched bytes beyond the example line"
[ "$(diff "$gate_dir/code-health_test.sh" "$sb/code-health_test.sh" | grep -c '^[<>]')" = 2 ] \
  && ok || bad "update sync: the test rewrite touched bytes beyond the pin line"
rm -rf "$sb"

before_test="$(sha256sum "$gate_dir/code-health_test.sh" | awk '{print $1}')"
before_gate="$(sha256sum "$GATE" | awk '{print $1}')"
b="$(fx_base 3 1 5 2 2)"
out="$(run "$b" "bash $(emitter dead 3)" "bash $(emitter cyc 1)" --update 2>&1)"
rc=$?
[ "$rc" = 0 ] && ok || bad "update temp baseline: expected rc 0, got $rc: $out"
after_test="$(sha256sum "$gate_dir/code-health_test.sh" | awk '{print $1}')"
after_gate="$(sha256sum "$GATE" | awk '{print $1}')"
[ "$before_test" = "$after_test" ] && ok \
  || bad "update temp baseline: the repo's test file was rewritten ($before_test -> $after_test)"
[ "$before_gate" = "$after_gate" ] && ok \
  || bad "update temp baseline: the repo's gate file was rewritten ($before_gate -> $after_gate)"

# ---- --leg isolation ---------------------------------------------------
b="$(fx_base 3 1)"
out="$(run "$b" false "bash $(emitter cyc 1)" --leg gocyclo 2>&1)"
rc=$?
[ "$rc" = 0 ] && ok || bad "--leg gocyclo: expected rc 0 with the deadcode leg off, got $rc: $out"
grep -qF 'deadcode' <<<"$out" \
  && bad "--leg gocyclo: a deadcode line leaked into a gocyclo-only run: $out"
ok

out="$(run "$b" false false --leg sdk 2>&1)"
rc=$?
[ "$rc" = 0 ] && ok || bad "--leg sdk: expected rc 0 with the Go legs off, got $rc: $out"
grep -qF 'deadcode' <<<"$out" \
  && bad "--leg sdk: a deadcode line leaked into an sdk-only run: $out"
ok

# ---- baseline rot is unmeasurable, not unbounded ----------------------
f="$(tmpf)"
printf 'deadcode 3\n' >"$f"
out="$(run "$f" "bash $(emitter dead 3)" "bash $(emitter cyc 0)" 2>&1)"
rc=$?
[ "$rc" = 2 ] && ok || bad "baseline rot: expected rc 2 for a missing leg, got $rc: $out"

# ---- the recorded baseline carries the three SDK keys -----------------
for pair in sdk-legacy-components:34 raw-style-literals:91 capsules-raw-literals:108; do
  key="${pair%%:*}"
  want="${pair##*:}"
  got="$(awk -v k="$key" '$1 == k { print $2; exit }' "$BASELINE_REAL")"
  [ "$got" = "$want" ] && ok || bad "baseline: '$key' is '$got', expected '$want'"
done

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

# ---- the real SDK ledger measured against the recorded baseline --------
out="$(CH_BASELINE="$BASELINE_REAL" bash "$GATE" --leg sdk 2>&1)"
rc=$?
[ "$rc" = 0 ] && ok || bad "real tree: the SDK budgets do not hold at the recorded baseline: $out"
for key in sdk-legacy-components raw-style-literals capsules-raw-literals; do
  grep -qF "code-health: $key" <<<"$out" \
    && ok || bad "real tree: no '$key' measurement: $out"
done

# ---- the deadcode target is fixed: one build, one number ----------------
# The count belongs to the build. A leg that measures for the host gives a
# different number on every system, and a baseline from one host is wrong on
# the next. Two pins: the tool call names the target, and a change of the
# target through its setting changes the count.
grep -qE 'GOOS="\$DEADCODE_TARGET_OS" GOARCH="\$DEADCODE_TARGET_ARCH"' "$GATE" \
  && ok || bad "fixed target: the deadcode tool call does not name the target"
if command -v go >/dev/null 2>&1; then
  # One run, on any machine: the leg reports the baseline's own number. The
  # old host-dependent measure gives another number, because it counts the
  # host's build and not the fixed target.
  base_n="$(sed -n 's/^deadcode \([0-9][0-9]*\)$/\1/p' "$BASELINE_REAL")"
  out="$(bash "$GATE" --leg deadcode 2>&1)"
  got_n="$(sed -n 's/^code-health: deadcode \([0-9][0-9]*\) .*/\1/p' <<<"$out")"
  if [ -n "$base_n" ] && [ "$got_n" = "$base_n" ]; then
    ok
  else
    bad "fixed target: the leg reports $got_n, want the baseline's $base_n: $out"
  fi
else
  echo "SKIP: fixed-target leg - no go on PATH"
  ok
fi

# ---- the baseline is LF on every checkout --------------------------------
# The ratchet reads the baseline line by line. A checkout with CRLF puts a
# carriage return behind every number, and the leg fails on an integer it
# cannot read. The attribute rule keeps the file LF; this pin sees that it holds.
if grep -q "$(printf '\r')" "$BASELINE_REAL"; then
  bad "line endings: the baseline holds a carriage return (the LF rule in .gitattributes is gone or not applied)"
else
  ok
fi

echo "code-health_test: $pass ok, $fail fail"
[ "$fail" -eq 0 ] || exit 1
exit 0
