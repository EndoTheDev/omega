#!/usr/bin/env bash
set -uo pipefail

# sdk-adoption_test.sh - fixture trees prove scripts/sdk-adoption.sh counts.
# Run: bash scripts/sdk-adoption_test.sh
#
# The ledger is a ratchet input, so the cases pin the counting rules, not just
# the output shape: a kit tag only counts in template text, a literal only in
# <style> text, and a per-component font-family counts even when it reads
# var(...) - type is inherited from the root token layer, and that is the rule
# the baselined 91 / 138 / 32 were recorded with.

SCRIPT="$(cd "$(dirname "$0")" && pwd)/sdk-adoption.sh"

pass=0
fail=0
ok() { pass=$((pass + 1)); }
bad() {
  fail=$((fail + 1))
  echo "FAIL: $1" >&2
}

tmpd() { mktemp -d "${TMPDIR:-/tmp}/sdk-adopt.XXXXXX"; }

# ---- the main fixture tree: one component per ledger class -------------
#   chat/KitOnly.vue     kit chrome + a raw hex      -> Tier A only (1 literal)
#   chat/Both.vue        kit chrome + token styles   -> on the SDK
#   chat/TokensOnly.vue  no kit + token styles       -> Tier B only
#   demo/CapsHex.vue     no kit + a raw hex          -> Tier B only (1 literal)
#   demo/CapsFont.vue    kit chrome + a font-family  -> Tier A only (1 literal)
# Expect: 5 components, 3 kit, 2 literal-free, 1 webui literal, 2 capsule
# literals, 3 legacy components.
MAIN="$(tmpd)" || exit 1
mkdir -p "$MAIN/webui/app/components/chat" "$MAIN/harness/demo/ui"
cat >"$MAIN/webui/app/components/chat/KitOnly.vue" <<'VUE'
<template>
  <Icon name="dot" />
</template>

<style scoped>
.legacy {
  color: #fff;
}
</style>
VUE
cat >"$MAIN/webui/app/components/chat/Both.vue" <<'VUE'
<template>
  <TabBand />
</template>

<style scoped>
.both {
  color: var(--fg);
  border-radius: var(--r);
}
</style>
VUE
cat >"$MAIN/webui/app/components/chat/TokensOnly.vue" <<'VUE'
<template>
  <div class="plain" />
</template>

<style scoped>
.plain {
  color: var(--fg);
}
</style>
VUE
cat >"$MAIN/harness/demo/ui/CapsHex.vue" <<'VUE'
<template>
  <div class="cap" />
</template>

<style scoped>
.cap {
  color: #1a2b3c;
}
</style>
VUE
cat >"$MAIN/harness/demo/ui/CapsFont.vue" <<'VUE'
<template>
  <TogglePill :on="on" />
</template>

<style scoped>
.pill {
  font-family: Inter, sans-serif;
}
</style>
VUE

out="$(SDK_ROOT="$MAIN" bash "$SCRIPT" 2>&1)"
rc=$?
[ "$rc" = 0 ] && ok || bad "the table run failed (rc $rc): $out"
grep -qE '^chat +3 +2 +2 +1$' <<<"$out" \
  && ok || bad "the chat row is misshapen: $out"
grep -qE '^capsules +2 +1 +0 +2$' <<<"$out" \
  && ok || bad "the capsules row is misshapen: $out"
grep -qE '^total +5 +3 +2 +3$' <<<"$out" \
  && ok || bad "the total row is misshapen: $out"

out="$(SDK_ROOT="$MAIN" bash "$SCRIPT" --budgets 2>&1)"
rc=$?
[ "$rc" = 0 ] && ok || bad "--budgets failed (rc $rc): $out"
grep -qxF 'sdk-legacy-components=3' <<<"$out" \
  && ok || bad "--budgets: sdk-legacy-components is not 3: $out"
grep -qxF 'raw-style-literals=1' <<<"$out" \
  && ok || bad "--budgets: raw-style-literals is not 1: $out"
grep -qxF 'capsules-raw-literals=2' <<<"$out" \
  && ok || bad "--budgets: capsules-raw-literals is not 2: $out"
[ "$(wc -l <<<"$out")" = 3 ] && ok || bad "--budgets printed more than the three keys: $out"

out="$(SDK_ROOT="$MAIN" bash "$SCRIPT" --list 2>&1)"
rc=$?
[ "$rc" = 0 ] && ok || bad "--list failed (rc $rc): $out"
grep -qF 'area: chat (2 of 3 off the SDK)' <<<"$out" \
  && ok || bad "--list: the chat count is wrong: $out"
grep -qF 'KitOnly.vue  missing=tokens literals=1' <<<"$out" \
  && ok || bad "--list: KitOnly.vue is not named as missing tokens: $out"
grep -qF 'TokensOnly.vue  missing=no-kit literals=0' <<<"$out" \
  && ok || bad "--list: TokensOnly.vue is not named as no-kit: $out"
grep -qF 'CapsHex.vue  missing=both literals=1' <<<"$out" \
  && ok || bad "--list: CapsHex.vue is not named as both: $out"
grep -qF 'CapsFont.vue  missing=tokens literals=1' <<<"$out" \
  && ok || bad "--list: CapsFont.vue is not named as missing tokens: $out"
grep -qF 'Both.vue' <<<"$out" \
  && bad "--list: Both.vue holds both tiers and must not be listed: $out"
ok

out="$(SDK_ROOT="$MAIN" bash "$SCRIPT" --culprits 2>&1)"
rc=$?
[ "$rc" = 0 ] && ok || bad "--culprits failed (rc $rc): $out"
# A legacy row names the component, its missing class AND the literal it owes -
# a grown sdk-legacy budget must point at the line, not just the file.
grep -qF 'webui/app/components/chat/KitOnly.vue (missing=tokens literals=1, e.g. webui/app/components/chat/KitOnly.vue:7: color: #fff;)' <<<"$out" \
  && ok || bad "--culprits: the legacy row for KitOnly.vue does not quote its literal: $out"
grep -qF 'harness/demo/ui/CapsHex.vue (missing=both literals=1, e.g. harness/demo/ui/CapsHex.vue:7: color: #1a2b3c;)' <<<"$out" \
  && ok || bad "--culprits: the legacy row for CapsHex.vue does not quote its literal: $out"
grep -qF 'harness/demo/ui/CapsFont.vue (missing=tokens literals=1, e.g. harness/demo/ui/CapsFont.vue:7: font-family: Inter, sans-serif;)' <<<"$out" \
  && ok || bad "--culprits: the legacy row for CapsFont.vue does not quote its literal: $out"
grep -qF 'TokensOnly.vue (missing=no-kit)' <<<"$out" \
  && ok || bad "--culprits: a no-kit component is not named with its class: $out"
if grep -qF 'Both.vue' <<<"$out"; then
  bad "--culprits: Both.vue is on the SDK and must not be a culprit: $out"
else
  ok
fi
# Each literal-bearing style line is its own result line, in the code-health
# vocabulary (`file:line: <text>`), filed under the budget that owns the tree.
grep -qF $'raw-style-literals\twebui/app/components/chat/KitOnly.vue:7: color: #fff;' <<<"$out" \
  && ok || bad "--culprits: the raw literal line is not named as file:line: text: $out"
grep -qF $'capsules-raw-literals\tharness/demo/ui/CapsHex.vue:7: color: #1a2b3c;' <<<"$out" \
  && ok || bad "--culprits: the capsule hex line is not named as file:line: text: $out"
grep -qF $'capsules-raw-literals\tharness/demo/ui/CapsFont.vue:7: font-family: Inter, sans-serif;' <<<"$out" \
  && ok || bad "--culprits: the capsule font-family line is not named as file:line: text: $out"
again="$(SDK_ROOT="$MAIN" bash "$SCRIPT" --culprits 2>&1)"
[ "$again" = "$out" ] && ok || bad "--culprits is not deterministic"

out="$(SDK_ROOT="$MAIN" bash "$SCRIPT" --markdown 2>&1)"
rc=$?
[ "$rc" = 0 ] && ok || bad "--markdown failed (rc $rc): $out"
grep -qF '| webui/app (shell, chat, settings, viewer) | 3 | 2 | 2 | 1 |' <<<"$out" \
  && ok || bad "--markdown: the webui row is missing or misshapen: $out"
grep -qF '| capsules (harness/*/ui) | 2 | 1 | 0 | 2 |' <<<"$out" \
  && ok || bad "--markdown: the capsules row is missing or misshapen: $out"
grep -qF '| total | 5 | 3 | 2 | 3 |' <<<"$out" \
  && ok || bad "--markdown: the total row is missing or misshapen: $out"

# Same tree, same numbers: a ledger that drifts between runs is not a ratchet.
again="$(SDK_ROOT="$MAIN" bash "$SCRIPT" --budgets 2>&1)"
[ "$again" = "$(SDK_ROOT="$MAIN" bash "$SCRIPT" --budgets 2>&1)" ] && ok \
  || bad "--budgets is not deterministic: $again"
[ "$again" = "$out" ] && bad "the fixture changed between cases" || ok

# ---- literal variants: each raw shape counts, and nothing else does ----
# Expect: 8 components, 2 literal-free (ScriptNoise + KitSplit), 6 literals.
VARIANTS="$(tmpd)" || exit 1
mkdir -p "$VARIANTS/webui/app/components/chat"
variant() {
  cat >"$VARIANTS/webui/app/components/chat/$1.vue"
}
variant Hex3 <<'VUE'
<template>
  <div />
</template>
<style scoped>
.a {
  color: #abc;
}
</style>
VUE
variant Hex8 <<'VUE'
<template>
  <div />
</template>
<style scoped>
.a {
  color: #11223344;
}
</style>
VUE
variant Rgb <<'VUE'
<template>
  <div />
</template>
<style scoped>
.a {
  background: rgb(1, 2, 3);
}
</style>
VUE
variant Rgba <<'VUE'
<template>
  <div />
</template>
<style scoped>
.a {
  background: rgba(0, 0, 0, 0.5);
}
</style>
VUE
variant FontLiteral <<'VUE'
<template>
  <div />
</template>
<style scoped>
.a {
  font-family: Inter, sans-serif;
}
</style>
VUE
variant FontVar <<'VUE'
<template>
  <div />
</template>
<style scoped>
.a {
  font-family: var(--mono);
}
</style>
VUE
variant ScriptNoise <<'VUE'
<template>
  <div />
</template>
<script setup lang="ts">
const tag = '<Icon />'
const color = '#fff'
</script>
<style scoped>
.a {
  color: var(--fg);
}
</style>
VUE
variant KitSplit <<'VUE'
<template>
  <Icon
    name="dot" />
</template>
<style scoped>
.a {
  color: var(--fg);
}
</style>
VUE

out="$(SDK_ROOT="$VARIANTS" bash "$SCRIPT" --budgets 2>&1)"
rc=$?
[ "$rc" = 0 ] && ok || bad "variants: --budgets failed (rc $rc): $out"
grep -qxF 'raw-style-literals=6' <<<"$out" \
  && ok || bad "variants: a literal shape is miscounted (want raw-style-literals=6): $out"
grep -qxF 'sdk-legacy-components=6' <<<"$out" \
  && ok || bad "variants: the Tier B count is wrong (want 6 legacy): $out"

out="$(SDK_ROOT="$VARIANTS" bash "$SCRIPT" 2>&1)"
grep -qE '^chat +8 +1 +2 +6$' <<<"$out" \
  && ok || bad "variants: the chat row is misshapen: $out"
listout="$(SDK_ROOT="$VARIANTS" bash "$SCRIPT" --list 2>&1)"
grep -qF 'ScriptNoise.vue  missing=no-kit literals=0' <<<"$listout" \
  && ok || bad "variants: a script-only literal leaked into the ledger, or the no-kit row is misshapen: $listout"
if grep -qF 'KitSplit.vue' <<<"$listout"; then
  bad "variants: a kit tag split across lines was not seen (KitSplit is on the SDK, it must not be listed)"
else
  ok
fi

# ---- unmeasurable: an empty tree is not full adoption ------------------
empty="$(tmpd)" || exit 1
out="$(SDK_ROOT="$empty" bash "$SCRIPT" 2>&1)"
rc=$?
[ "$rc" = 2 ] && ok || bad "an empty tree: expected rc 2, got $rc: $out"
grep -qF 'no .vue' <<<"$out" \
  && ok || bad "an empty tree: the cause is not named: $out"

# ---- the real tree: the ledger agrees with the recorded baseline -------
real_budgets="$(bash "$SCRIPT" --budgets 2>&1)"
rc=$?
[ "$rc" = 0 ] && ok || bad "the real tree did not measure (rc $rc): $real_budgets"
baseline="$(cd "$(dirname "$SCRIPT")" && pwd)/code-health.baseline"
for key in sdk-legacy-components raw-style-literals capsules-raw-literals; do
  want="$(awk -v k="$key" '$1 == k { print $2; exit }' "$baseline")"
  got="$(awk -F= -v k="$key" '$1 == k { print $2; exit }' <<<"$real_budgets")"
  [ -n "$want" ] && [ "$want" = "$got" ] && ok \
    || bad "the real tree measures $key=$got but the baseline says '$want'"
done

rm -rf "$MAIN" "$VARIANTS" "$empty"

echo "sdk-adoption_test: $pass ok, $fail fail"
[ "$fail" -eq 0 ] || exit 1
exit 0
