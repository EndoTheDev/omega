#!/usr/bin/env bash
set -uo pipefail

# release-post_test.sh - scratch-repo tests for scripts/release-post.sh.
# Run: bash scripts/release-post_test.sh
# The hook's contract, proven against real git fixtures and a stub board CLI:
# a patch tag mints ZERO cards, a minor tag mints EXACTLY ONE draft card on
# omega-blog with the release body plus receipts, a rerun of the same tag
# returns that same card (the idempotency key is what makes "exactly one"
# true), prereleases mint nothing, and unusable input mints nothing loudly.
#
# The suite spells its temp base NATIVELY on Windows: the fixtures are driven
# through a native git. The stub board CLI goes on PATH in POSIX form - MSYS
# splits a `C:/x/bin` PATH entry at the drive colon, so the stub would never
# resolve and the REAL hermes would answer instead.

POST="$(cd "$(dirname "$0")" && pwd)/release-post.sh"

pass=0
fail=0
ok() { pass=$((pass + 1)); }
bad() { fail=$((fail + 1)); echo "FAIL: $1"; }

# --- the pin: no line here may pipe a writer into an early-exit grep --------
_PIN_SHAPE='\|[[:space:]]*grep[[:space:]]+-[a-zA-Z]*q'
_PIN_SELF="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/$(basename "${BASH_SOURCE[0]}")"
_pin_hits="$(grep -vE '^[[:space:]]*#' "$_PIN_SELF" | grep -nE "$_PIN_SHAPE" || true)"
[ -z "$_pin_hits" ] && ok \
	|| bad "PIN: an assertion pipes a writer into grep -q (SIGPIPE under pipefail): $_pin_hits"

GUSER=(git -c user.email=t@t -c user.name=t)

fixture_error() {
	echo "release-post_test: $* - refusing to continue (a fixture commit would land in the repo the suite was launched from)" >&2
}

TMPDIR_NATIVE="$(cygpath -m "${TMPDIR:-/tmp}" 2>/dev/null || true)"
[ -n "$TMPDIR_NATIVE" ] && [ -d "$TMPDIR_NATIVE" ] && export TMPDIR="$TMPDIR_NATIVE"

TMPROOT_PROBE="$(mktemp -d "${TMPDIR:-/tmp}/rlsprobe.XXXXXX")" \
	|| { fixture_error "mktemp -d failed under '${TMPDIR:-/tmp}'"; exit 1; }
[ -d "$TMPROOT_PROBE" ] || { fixture_error "mktemp -d returned '$TMPROOT_PROBE', which is not a directory"; exit 1; }
rmdir "$TMPROOT_PROBE" 2>/dev/null || true

SUITE="$(mktemp -d "${TMPDIR:-/tmp}/rlspost.XXXXXX")" || { fixture_error "mktemp -d failed under '${TMPDIR:-/tmp}'"; exit 1; }
STUB_DIR="$SUITE/stub"
mkdir -p "$STUB_DIR"
STUB_POSIX="$(cygpath -u "$STUB_DIR" 2>/dev/null || echo "$STUB_DIR")"
: >"$STUB_DIR/calls.log"
STUB_BIN="$STUB_POSIX/bin"
mkdir -p "$STUB_BIN"

# stub hermes: records the call, copies the card body, dedupes on the key the
# way the store does (an existing key returns the existing card, no second row)
cat >"$STUB_BIN/hermes" <<STUB
#!/usr/bin/env bash
n=\$(cat "$STUB_DIR/calls.log" 2>/dev/null | wc -l)
printf 'CALL %s\n' "\$*" >>"$STUB_DIR/calls.log"
key="" body=""
while [ \$# -gt 0 ]; do
	case "\$1" in
	--idempotency-key) key="\${2:-}"; shift 2 ;;
	--body-file) body="\${2:-}"; shift 2 ;;
	*) shift ;;
	esac
done
n=\$((n + 1))
[ -n "\$body" ] && cp "\$body" "$STUB_DIR/body.\$n"
if [ -n "\$key" ]; then
	id="\$(sed -n "s|^\$key ||p" "$STUB_DIR/keys" 2>/dev/null | head -1)"
	if [ -n "\$id" ]; then
		printf '{"id":"%s","dedup":true}\n' "\$id"
		exit 0
	fi
	printf '%s t_stub%s\n' "\$key" "\$n" >>"$STUB_DIR/keys"
	printf '{"id":"t_stub%s"}\n' "\$n"
	exit 0
fi
printf '{"id":"t_stub%s"}\n' "\$n"
STUB
chmod +x "$STUB_BIN/hermes"

# stub gh: the fallback body source when the caller names no --release-body
cat >"$STUB_BIN/gh" <<STUB
#!/usr/bin/env bash
echo "## What changed (from the published release)"
echo "- the tray remembers where it was"
STUB
chmod +x "$STUB_BIN/gh"

RELBODY="$SUITE/release-body.md"
cat >"$RELBODY" <<'EOF'
## What changed

- The chat pane keeps its scroll position when a run finishes.
- A tool row names the file it read.
EOF

# new_fixture: a repo with a real tag ladder - 1.0.0, 1.1.0, 1.1.1, one nightly
# above 1.1.1, and 1.2.0 on HEAD. The nightly is the trap: it must never count
# as the baseline.
new_fixture() {
	local root
	if ! root="$(mktemp -d "${TMPDIR:-/tmp}/rls-fx.XXXXXX")"; then
		fixture_error "mktemp -d failed under '${TMPDIR:-/tmp}'"
		return 1
	fi
	if [ -z "$root" ] || [ ! -d "$root" ]; then
		fixture_error "mktemp -d returned '$root', which is not a directory"
		return 1
	fi
	if ! git init -q -b master "$root"; then
		fixture_error "git init failed in '$root'"
		return 1
	fi
	"${GUSER[@]}" -C "$root" commit --allow-empty -q -m "chore: seed" || return 1
	"${GUSER[@]}" -C "$root" tag v1.0.0 || return 1
	"${GUSER[@]}" -C "$root" commit --allow-empty -q -m "feat(chat): the pane" || return 1
	"${GUSER[@]}" -C "$root" tag v1.1.0 || return 1
	"${GUSER[@]}" -C "$root" commit --allow-empty -q -m "fix(chat): a scroll jump" || return 1
	"${GUSER[@]}" -C "$root" tag v1.1.1 || return 1
	"${GUSER[@]}" -C "$root" commit --allow-empty -q -m "feat(shell): the dock" || return 1
	"${GUSER[@]}" -C "$root" tag v1.2.0-nightly.20261120 || return 1
	"${GUSER[@]}" -C "$root" commit --allow-empty -q -m "feat(shell): the tray" || return 1
	"${GUSER[@]}" -C "$root" tag v1.2.0 || return 1
	"${GUSER[@]}" -C "$root" tag v2.0.0 || return 1
	echo "$root"
}

# run_post <repo> <args...>: stdout+stderr -> OUT, exit code -> RC, with the
# stub board CLI first on PATH.
run_post() {
	local root=$1
	shift
	OUT="$(cd "$root" && PATH="$STUB_POSIX/bin:$PATH" bash "$POST" "$@" 2>&1)"
	RC=$?
}

calls() { wc -l <"$STUB_DIR/calls.log" | tr -d ' '; }
reset_calls() { : >"$STUB_DIR/calls.log"; rm -f "$STUB_DIR"/body.* "$STUB_DIR"/keys; }
last_body() { ls "$STUB_DIR"/body.* 2>/dev/null | sort -V | tail -1; }

FX="$(new_fixture)" || exit 1

# --- T1: a patch tag mints ZERO cards --------------------------------------
reset_calls
run_post "$FX" v1.1.1 --release-body "$RELBODY"
[ "$RC" -eq 0 ] && ok || bad "T1: a patch tag must exit 0 (got $RC: $OUT)"
grep -q '^DECISION=patch$' <<<"$OUT" && ok || bad "T1: expected DECISION=patch, got: $OUT"
grep -q '^NO_POST reason=patch' <<<"$OUT" && ok || bad "T1: expected NO_POST reason=patch, got: $OUT"
[ "$(calls)" -eq 0 ] && ok || bad "T1: a patch minted $(calls) cards, must be 0"

# --- T2: a minor tag mints EXACTLY ONE draft card on omega-blog ------------
reset_calls
run_post "$FX" v1.2.0 --release-body "$RELBODY" --payload "$SUITE/payload.json"
[ "$RC" -eq 0 ] && ok || bad "T2: a minor tag must exit 0 (got $RC: $OUT)"
grep -q '^DECISION=minor$' <<<"$OUT" && ok || bad "T2: expected DECISION=minor, got: $OUT"
[ "$(calls)" -eq 1 ] && ok || bad "T2: a minor minted $(calls) cards, must be exactly 1"
CALL1="$(sed -n '1p' "$STUB_DIR/calls.log")"
grep -qF -- '--board omega-blog' <<<"$CALL1" && ok || bad "T2: the card must land on omega-blog, got: $CALL1"
grep -qF -- '--assignee june' <<<"$CALL1" && ok || bad "T2: the card must be the writer seat's, got: $CALL1"
grep -qF -- '--idempotency-key release-post:v1.2.0' <<<"$CALL1" && ok || bad "T2: missing the per-tag idempotency key, got: $CALL1"
grep -qF -- '--created-by omega-release-hook' <<<"$CALL1" && ok || bad "T2: the card's author must be the hook, got: $CALL1"
grep -qF 'blog draft: omega v1.2.0' <<<"$CALL1" && ok || bad "T2: the title must name the release, got: $CALL1"
B1="$(last_body)"
[ -n "$B1" ] && grep -q 'The chat pane keeps its scroll position' "$B1" && ok \
	|| bad "T2: the card body must carry the release body"
grep -q '## Receipts' "$B1" && ok || bad "T2: the card body must carry the receipts block"
grep -qF "tag: \`v1.2.0\` at \`$("${GUSER[@]}" -C "$FX" rev-parse 'v1.2.0^{commit}')\`" "$B1" && ok \
	|| bad "T2: receipts must pin the tag's commit"
grep -q 'previous stable tag: `v1.1.1`' "$B1" && ok \
	|| bad "T2: the baseline must be v1.1.1 - the nightly above it is not a stable tag"
grep -q 'commits since: 2' "$B1" && ok || bad "T2: receipts must count the commits since the baseline"

# --- T2b: the payload names the same decision the call carried -------------
if [ -f "$SUITE/payload.json" ]; then
	ok
	P="$(cat "$SUITE/payload.json")"
	grep -qF '"board": "omega-blog"' <<<"$P" && ok || bad "T2b: payload board wrong"
	grep -qF '"level": "minor"' <<<"$P" && ok || bad "T2b: payload level wrong"
	grep -qF '"idempotency_key": "release-post:v1.2.0"' <<<"$P" && ok || bad "T2b: payload key wrong"
else
	bad "T2b: --payload wrote no file"
fi

# --- T3: a rerun of the same tag returns the SAME card, never a second one -
CARD1="$(sed -n 's/^MINTED .*card=\([^ ]*\).*/\1/p' <<<"$OUT")"
run_post "$FX" v1.2.0 --release-body "$RELBODY"
[ "$RC" -eq 0 ] && ok || bad "T3: a rerun must exit 0 (got $RC: $OUT)"
CARD2="$(sed -n 's/^MINTED .*card=\([^ ]*\).*/\1/p' <<<"$OUT")"
[ -n "$CARD1" ] && [ "$CARD1" = "$CARD2" ] && ok \
	|| bad "T3: a rerun must resolve to the first card (got '$CARD1' then '$CARD2')"
grep -qF 'release-post:v1.2.0' <<<"$(sed -n '2p' "$STUB_DIR/calls.log")" && ok \
	|| bad "T3: the rerun must carry the same idempotency key"

# --- T4: a prerelease tag mints nothing ------------------------------------
reset_calls
run_post "$FX" v1.2.0-nightly.20261120 --release-body "$RELBODY"
[ "$RC" -eq 0 ] && ok || bad "T4: a prerelease must exit 0 (got $RC: $OUT)"
grep -q '^DECISION=prerelease$' <<<"$OUT" && ok || bad "T4: expected DECISION=prerelease, got: $OUT"
[ "$(calls)" -eq 0 ] && ok || bad "T4: a nightly minted $(calls) cards, must be 0"

# --- T5: an unreadable tag shape mints nothing, loudly ---------------------
reset_calls
run_post "$FX" v1.2 --release-body "$RELBODY"
[ "$RC" -eq 2 ] && ok || bad "T5: a 'v1.2' tag must exit 2 (got $RC)"
grep -q 'not a vX.Y.Z release tag' <<<"$OUT" && ok || bad "T5: the refusal must name the shape, got: $OUT"
[ "$(calls)" -eq 0 ] && ok || bad "T5: a bad tag minted $(calls) cards, must be 0"

# --- T6: no stable tag below it - nothing owed, not an error --------------
EMPTY="$(mktemp -d "${TMPDIR:-/tmp}/rls-first.XXXXXX")" || exit 1
git init -q -b master "$EMPTY" && "${GUSER[@]}" -C "$EMPTY" commit --allow-empty -q -m seed \
	&& "${GUSER[@]}" -C "$EMPTY" tag v1.0.0 || exit 1
reset_calls
run_post "$EMPTY" v1.0.0 --release-body "$RELBODY"
[ "$RC" -eq 0 ] && ok || bad "T6: a first release must exit 0 (got $RC: $OUT)"
grep -q '^NO_POST reason=no-baseline' <<<"$OUT" && ok || bad "T6: expected NO_POST reason=no-baseline, got: $OUT"
[ "$(calls)" -eq 0 ] && ok || bad "T6: a baseline-less tag minted $(calls) cards, must be 0"

# --- T7: no release body = no card (a draft without material is not worth it)
reset_calls
run_post "$FX" v1.2.0 --release-body "$SUITE/absent-body.md"
[ "$RC" -eq 2 ] && ok || bad "T7: a missing release body must exit 2 (got $RC: $OUT)"
grep -q 'not readable' <<<"$OUT" && ok || bad "T7: the refusal must name the missing body, got: $OUT"
[ "$(calls)" -eq 0 ] && ok || bad "T7: a bodyless run minted $(calls) cards, must be 0"

# --- T8: --dry-run decides and writes nothing to the board -----------------
reset_calls
run_post "$FX" v1.2.0 --release-body "$RELBODY" --dry-run --payload "$SUITE/dry.json"
[ "$RC" -eq 0 ] && ok || bad "T8: a dry run must exit 0 (got $RC: $OUT)"
grep -q '^DECISION=minor$' <<<"$OUT" && ok || bad "T8: the dry run must decide minor, got: $OUT"
grep -q '^WOULD_MINT board=omega-blog' <<<"$OUT" && ok || bad "T8: the dry run must name what it would mint, got: $OUT"
[ "$(calls)" -eq 0 ] && ok || bad "T8: the dry run minted $(calls) cards, must be 0"
[ -f "$SUITE/dry.json" ] && ok || bad "T8: the dry run wrote no payload"

# --- T9: a major tag fires the lane too ------------------------------------
reset_calls
run_post "$FX" v2.0.0 --release-body "$RELBODY"
[ "$RC" -eq 0 ] && ok || bad "T9: a major tag must exit 0 (got $RC: $OUT)"
grep -q '^DECISION=major$' <<<"$OUT" && ok || bad "T9: expected DECISION=major, got: $OUT"
[ "$(calls)" -eq 1 ] && ok || bad "T9: a major minted $(calls) cards, must be exactly 1"

# --- T10: the baseline picks the newest STABLE tag, not the nightly above it
rm -f "$STUB_DIR/keys"
reset_calls
run_post "$FX" v1.2.0 --release-body "$RELBODY"
grep -qF "previous stable tag: \`v1.1.1\`" "$(last_body)" && ok \
	|| bad "T10: the baseline must skip v1.2.0-nightly.20261120 and land on v1.1.1"

# --- T11: an MSYS temp base still yields a readable payload ---------------
# mktemp under a POSIX /tmp returns a path a NATIVE python cannot open; the
# body must reach the payload through the shell's own handle.
KEEP_TMPDIR="${TMPDIR:-}"
unset TMPDIR
OUT="$(cd "$FX" && PATH="$STUB_POSIX/bin:$PATH" bash "$POST" v1.2.0 \
	--release-body "$RELBODY" --dry-run --payload "$SUITE/msys.json" 2>&1)"
RC=$?
if [ -n "$KEEP_TMPDIR" ]; then export TMPDIR="$KEEP_TMPDIR"; else unset TMPDIR; fi
[ "$RC" -eq 0 ] && ok || bad "T11: a dry run under a POSIX temp base must exit 0 (got $RC: $OUT)"
if [ -f "$SUITE/msys.json" ]; then
	ok
	grep -q '## Receipts' "$SUITE/msys.json" && ok || bad "T11: the payload body is empty or truncated"
else
	bad "T11: no payload written under a POSIX temp base"
fi

# --- T12: the host wire - no body file, the published release answers -----
reset_calls
run_post "$FX" v1.2.0
[ "$RC" -eq 0 ] && ok || bad "T12: the gh fallback must exit 0 (got $RC: $OUT)"
[ "$(calls)" -eq 1 ] && ok || bad "T12: the gh fallback minted $(calls) cards, must be exactly 1"
grep -qF 'from the published release' "$(last_body)" && ok \
	|| bad "T12: the card body must come from the published release"

# --- T13: a mint needs a real tag - a typo does not become a card ----------
reset_calls
run_post "$FX" v1.3.0 --release-body "$RELBODY"
[ "$RC" -eq 2 ] && ok || bad "T13: a tag absent from the repo must exit 2 on a mint (got $RC: $OUT)"
grep -q 'is not in this repo' <<<"$OUT" && ok || bad "T13: the refusal must name the unknown tag, got: $OUT"
[ "$(calls)" -eq 0 ] && ok || bad "T13: an unknown tag minted $(calls) cards, must be 0"

echo
echo "release-post_test: $pass ok, $fail fail"
[ "$fail" -eq 0 ]
