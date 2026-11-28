#!/usr/bin/env bash
set -euo pipefail
# --- the pin: no line here may pipe a writer into an early-exit grep --------
# `printf '%s' "$OUT" | grep -q` under pipefail hands back the WRITER's
# SIGPIPE when grep leaves at the first match, so a needle that IS present
# reads as missing - and the negated form reads it as absent, which is a false
# green that hides a defect. A herestring has no writer, so grep's early exit
# costs nothing. This file scans its own live lines; comments may name the
# shape, so they are skipped.
_PIN_SHAPE='\|[[:space:]]*grep[[:space:]]+-[a-zA-Z]*q'
_PIN_SELF="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/$(basename "${BASH_SOURCE[0]}")"
_pin_hits="$(grep -vE '^[[:space:]]*#' "$_PIN_SELF" | grep -nE "$_PIN_SHAPE" || true)"
[ -z "$_pin_hits" ] \
	|| { printf '%s: pipes a writer into grep -q (SIGPIPE under pipefail): %s\n' "${_PIN_SELF##*/}" "$_pin_hits" >&2; exit 1; }

# release-post.sh - the blog lane's semver hook.
#
# One release, one post per arc: a MAJOR or MINOR tag owes a draft card on the
# omega-blog board. A PATCH owes nothing - the patch train's story folds into
# the arc-closing post. The rule is code so it cannot be forgotten at a patch.
#
# The hook needs both the tag and the board. The tag event is seen twice: the
# release workflow runs this script with --dry-run at publish time (the
# decision lands in the run log where a wrong number is caught at ship time),
# and the host that owns `hermes kanban` runs it for real.
#
# Usage:
#   scripts/release-post.sh <tag> [flags]
#
#   --board <slug>         board to mint on (default: omega-blog)
#   --assignee <profile>   the writer seat (default: june)
#   --priority <n>         dispatch tiebreaker (default: 5)
#   --release-body <file>  the release body text ('-' = stdin)
#   --repo <owner/name>    release URL owner (default: parsed from origin)
#   --payload <file>       write the card payload as JSON
#   --dry-run              decide and print; mint nothing
#
# Output lines (parseable):
#   DECISION=<major|minor|patch|prerelease|none>
#   MINTED board=<slug> card=<id> tag=<tag>
#   NO_POST reason=<no-baseline|prerelease|patch>
# Exit: 0 decided (minted or nothing owed); 2 unusable input, nothing minted;
# 1 the board call failed.
#
# Run it outside a worker context: a kanban worker session may not create
# tasks through the CLI, by design.

die() { printf 'release-post: %s\n' "$*" >&2; exit 2; }

BOARD=omega-blog
ASSIGNEE=june
PRIORITY=5
BODY_FILE=""
REPO=""
PAYLOAD=""
DRY_RUN=0
TAG=""

while [ $# -gt 0 ]; do
	case "$1" in
	--board) BOARD="${2:-}"; shift 2 ;;
	--assignee) ASSIGNEE="${2:-}"; shift 2 ;;
	--priority) PRIORITY="${2:-}"; shift 2 ;;
	--release-body) BODY_FILE="${2:-}"; shift 2 ;;
	--repo) REPO="${2:-}"; shift 2 ;;
	--payload) PAYLOAD="${2:-}"; shift 2 ;;
	--dry-run) DRY_RUN=1; shift ;;
	-h | --help)
		sed -n '/^# Usage:/,/^# Run it outside/p' "$_PIN_SELF" | sed '$d'
		exit 0
		;;
	-*) die "unknown flag $1" ;;
	*) [ -z "$TAG" ] || die "one tag per run (got $TAG and $1)"; TAG="$1"; shift ;;
	esac
done

[ -n "$TAG" ] || die "usage: release-post.sh <tag> [--board <slug>] [--dry-run]"
git rev-parse --git-dir >/dev/null 2>&1 || die "not a git repo"

# Prereleases (nightlies, rcs) never announce and never post: they sort below
# their stable target and are not a product moment.
case "$TAG" in
*-*) PRERELEASE=1 ;;
*) PRERELEASE=0 ;;
esac

[[ "$TAG" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]] \
	|| die "tag '$TAG' is not a vX.Y.Z release tag (got a shape the lane cannot read)"

if [ "$PRERELEASE" -eq 1 ]; then
	printf 'DECISION=prerelease\nNO_POST reason=prerelease tag=%s\n' "$TAG"
	exit 0
fi

# previous_stable <tag>: the newest stable v* tag below it. The tag itself is
# mixed into the list so a hypothetical version sorts correctly; prerelease
# tags are dropped, they are not a baseline.
previous_stable() {
	local want=$1 line prev=""
	while IFS= read -r line; do
		[ "$line" = "$want" ] && break
		prev="$line"
	done < <({ git tag -l 'v*' | grep -v -- '-' || true; printf '%s\n' "$want"; } | sort -V)
	printf '%s' "$prev"
}

PREV="$(previous_stable "$TAG")"
if [ -z "$PREV" ]; then
	printf 'DECISION=none\nNO_POST reason=no-baseline tag=%s\n' "$TAG"
	echo "release-post: no stable tag below $TAG - nothing to compare, no post owed" >&2
	exit 0
fi

IFS=. read -r cx cy _ <<<"${TAG#v}"
IFS=. read -r px py _ <<<"${PREV#v}"
if [ "$cx" -ne "$px" ]; then
	LEVEL=major
elif [ "$cy" -ne "$py" ]; then
	LEVEL=minor
else
	LEVEL=patch
fi

if [ "$LEVEL" = patch ]; then
	printf 'DECISION=patch\nNO_POST reason=patch tag=%s previous=%s\n' "$TAG" "$PREV"
	exit 0
fi

printf 'DECISION=%s\n' "$LEVEL"

# --- the card --------------------------------------------------------------
if [ -z "$REPO" ]; then
	origin="$(git remote get-url origin 2>/dev/null || true)"
	case "$origin" in
	*github.com*)
		REPO="${origin#*github.com}"
		case "$REPO" in
		:*) REPO="${REPO#:}" ;;
		/*) REPO="${REPO#/}" ;;
		esac
		REPO="${REPO%.git}"
		;;
	esac
fi
[ -n "$REPO" ] || REPO="EndoTheDev/omega"

read_body() {
	if [ -n "$BODY_FILE" ]; then
		if [ "$BODY_FILE" = "-" ]; then
			cat
		else
			[ -r "$BODY_FILE" ] || die "release body '$BODY_FILE' is not readable - a draft without its material is not worth a writer's run"
			cat "$BODY_FILE"
		fi
		return
	fi
	if command -v gh >/dev/null 2>&1 \
		&& gh release view "$TAG" -R "$REPO" --json body -q .body 2>/dev/null; then
		return
	fi
	die "no release body: pass --release-body <file> or publish the release first (a draft without its material is not worth a writer's run)"
}

TAG_SHA="$(git rev-parse -q --verify "$TAG^{commit}" 2>/dev/null || true)"
if [ -z "$TAG_SHA" ]; then
	[ "$DRY_RUN" -eq 1 ] \
		|| die "tag $TAG is not in this repo - the mint reads a real tag's commits and receipts"
	TAG_SHA="$(git rev-parse HEAD)"
	printf 'NOTE tag %s is not in this repo - the dry run resolves against HEAD\n' "$TAG"
fi
PREV_SHA="$(git rev-parse "$PREV^{commit}")"
COUNT="$(git rev-list --count "$PREV_SHA..$TAG_SHA")"
STAT="$(git diff --shortstat "$PREV_SHA..$TAG_SHA" | sed 's/^ *//')"
[ -n "$STAT" ] || STAT="no file changes"
TITLE="blog draft: omega $TAG"
BODY="$(mktemp "${TMPDIR:-/tmp}/release-post.XXXXXX")"
trap 'rm -f "$BODY"' EXIT

{
	printf '# omega %s - the blog draft\n\n' "$TAG"
	printf 'A %s release. One post, house voice, state-of-the-project frame: what omega is now, and what this release changed in it.\n\n' "$LEVEL"
	printf '## The material\n\n'
	read_body
	printf '\n\n## Receipts\n\n'
	printf -- '- tag: `%s` at `%s`\n' "$TAG" "$TAG_SHA"
	printf -- '- previous stable tag: `%s` at `%s`\n' "$PREV" "$PREV_SHA"
	printf -- '- commits since: %s\n' "$COUNT"
	printf -- '- diff: %s\n' "$STAT"
	printf -- '- release: https://github.com/%s/releases/tag/%s\n' "$REPO" "$TAG"
	printf '\n## The law\n\n'
	printf -- '- 600-900 words. The version is named in passing, not as the frame.\n'
	printf -- '- User-visible behavior only. A mechanism the reader never sees is not a sentence.\n'
	printf -- '- Plain hyphens, no em-dashes. `minRead` recounted from the final text.\n'
	printf -- '- Funnel: june drafts, main verdicts, Endo publishes. Nothing ships without his exact word.\n'
} >"$BODY"

payload_json() {
	[ -n "$PAYLOAD" ] || return 0
	command -v python3 >/dev/null 2>&1 || die "python3 is required to write --payload"
	# native python cannot open an MSYS-spelled path (TMPDIR=/tmp), and the body
	# rides stdin so the shell's own handle carries it
	PAYLOAD_FOR_PY="$(cygpath -m "$PAYLOAD" 2>/dev/null || echo "$PAYLOAD")"
	OMEGA_PAYLOAD="$PAYLOAD_FOR_PY" OMEGA_BOARD="$BOARD" OMEGA_TAG="$TAG" \
		OMEGA_PREV="$PREV" OMEGA_LEVEL="$LEVEL" OMEGA_TITLE="$TITLE" \
		OMEGA_ASSIGNEE="$ASSIGNEE" python3 -c '
import json, os, sys
out = {
    "board": os.environ["OMEGA_BOARD"],
    "tag": os.environ["OMEGA_TAG"],
    "previous": os.environ["OMEGA_PREV"],
    "level": os.environ["OMEGA_LEVEL"],
    "title": os.environ["OMEGA_TITLE"],
    "assignee": os.environ["OMEGA_ASSIGNEE"],
    "idempotency_key": "release-post:" + os.environ["OMEGA_TAG"],
    "body": sys.stdin.read(),
}
with open(os.environ["OMEGA_PAYLOAD"], "w", encoding="utf-8") as fh:
    json.dump(out, fh, indent=2)
    fh.write("\n")
' <"$BODY"
}

payload_json

KEY="release-post:$TAG"
if [ "$DRY_RUN" -eq 1 ]; then
	printf "WOULD_MINT board=%s title='%s' assignee=%s key=%s bytes=%s\n" \
		"$BOARD" "$TITLE" "$ASSIGNEE" "$KEY" "$(wc -c <"$BODY" | tr -d ' ')"
	exit 0
fi

command -v hermes >/dev/null 2>&1 || die "hermes not on PATH - the mint runs where the board lives"

set +e
# a native `hermes` cannot open an MSYS-spelled path (TMPDIR=/tmp): hand it the
# same file in the form its own process can read
BODY_FOR_CLI="$(cygpath -m "$BODY" 2>/dev/null || echo "$BODY")"
OUT="$(hermes kanban --board "$BOARD" create "$TITLE" \
	--body-file "$BODY_FOR_CLI" \
	--assignee "$ASSIGNEE" \
	--created-by omega-release-hook \
	--priority "$PRIORITY" \
	--idempotency-key "$KEY" \
	--json 2>&1)"
RC=$?
set -e
if [ "$RC" -ne 0 ]; then
	printf 'release-post: hermes kanban create failed (%s):\n%s\n' "$RC" "$OUT" >&2
	exit 1
fi

CARD="$(printf '%s' "$OUT" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("id",""))' 2>/dev/null || true)"
[ -n "$CARD" ] || CARD="$(printf '%s' "$OUT" | sed -n '1p')"
printf 'MINTED board=%s card=%s tag=%s\n' "$BOARD" "$CARD" "$TAG"
