#!/usr/bin/env bash
set -euo pipefail

# identity-purity.sh - the authorship machine law.
#
# Every commit the landing admits must carry an ALLOWED author AND an ALLOWED
# committer. A mistyped host git config mints commits under a name nobody
# chose (`user.email <...>`) and nothing downstream notices: the tree builds,
# the tests pass, and the byline stays wrong for months. A clean tree is not
# a check - this is.
#
# Allowlist (name match, exact):
#   endothedev      Endo
#   WhatToPutHere   Tommy
# plus ONE service identity, admitted as COMMITTER only:
#   GitHub <noreply@github.com>     the web UI's committer on a merge/commit
#                                   made through github.com
# A human named `GitHub` with any other email reds, and no author may be the
# service identity: the web UI commits on a person's behalf, it never authors.
#
# EXTENDING THE ALLOWLIST: a new contributor's name joins ALLOWED in the same
# commit that lands their first merge. Until it does, their commits red the
# landing range - that is the gate doing its job, not a bug to route around.
#
# Usage:
#   scripts/identity-purity.sh            the landing range <base>..HEAD
#   scripts/identity-purity.sh <base>     same, base named
#   scripts/identity-purity.sh --refs     origin/dev + origin/master + every tag
#
# base comes from the argument, else $IDENTITY_BASE, else the merge-base of
# HEAD and origin/dev. --refs mode reads the PUBLISHED graph only: local
# branches are not the gate's subject (a dev host's local master is a stale
# pre-rewrite branch nobody lands, so a --all scan would red forever on it).
#
# Exit codes: 0 clean, 1 identity violations, 2 usage/IO error.

ALLOWED=(endothedev WhatToPutHere)
SERVICE_NAME="GitHub"
SERVICE_EMAIL="noreply@github.com"
FMT='%H|%an <%ae>|%cn <%ce>'

usage() {
  cat <<'EOF'
identity-purity.sh - every author and committer on the landing must be allowlisted.

Usage:
  scripts/identity-purity.sh [<base>]   landing range <base>..HEAD
  scripts/identity-purity.sh --refs     origin/dev + origin/master + every tag
  scripts/identity-purity.sh --help

<base> defaults to $IDENTITY_BASE, else the merge-base of HEAD and origin/dev.
--refs reads the published graph only - never a local branch (a local master
can be a stale pre-rewrite branch the gate must not inherit).

Allowlist: endothedev, WhatToPutHere (name exact); plus the GitHub web-UI
committer GitHub <noreply@github.com>, committer only. A new contributor's
name joins the list in the same commit that lands their first merge.

Exit: 0 clean, 1 identity violations, 2 usage/IO error.
EOF
}

die() {
  echo "identity-purity: $*" >&2
  exit 2
}

REFS_MODE=0
BASE_ARG=""
while [ $# -gt 0 ]; do
  case "$1" in
    --refs) REFS_MODE=1 ;;
    -h|--help) usage; exit 0 ;;
    -*) die "unknown arg '$1' (try --help)" ;;
    *) BASE_ARG="$1" ;;
  esac
  shift
done

command -v git >/dev/null 2>&1 || die "git is not on PATH"
git rev-parse --git-dir >/dev/null 2>&1 || die "not inside a git checkout"

violations=0
checked=0

# scan reads "<sha>|<author>|<committer>" lines on stdin and prints one
# IDENTITY VIOLATION line per offending role.
scan() {
  local sha aident cident who ident name email allowed a
  while IFS='|' read -r sha aident cident; do
    [ -n "$sha" ] || continue
    checked=$((checked + 1))
    for who in author committer; do
      if [ "$who" = author ]; then ident="$aident"; else ident="$cident"; fi
      name="${ident%% <*}"
      email="${ident#*<}"
      email="${email%>}"
      allowed=0
      for a in "${ALLOWED[@]}"; do
        [ "$name" = "$a" ] && allowed=1
      done
      if [ "$who" = committer ] && [ "$name" = "$SERVICE_NAME" ] && [ "$email" = "$SERVICE_EMAIL" ]; then
        allowed=1
      fi
      if [ "$allowed" -eq 0 ]; then
        printf 'IDENTITY VIOLATION %s %s %s <%s>\n' "$sha" "$who" "$name" "$email"
        violations=$((violations + 1))
      fi
    done
  done
}

if [ "$REFS_MODE" = 1 ]; then
  [ -z "$BASE_ARG" ] || die "--refs takes no base argument"
  [ "$(git rev-parse --is-shallow-repository)" = "false" ] \
    || die "--refs needs the full history: this is a shallow clone (checkout fetch-depth 0, or git fetch --unshallow)"
  refs=()
  for r in origin/dev origin/master; do
    git rev-parse -q --verify "$r^{commit}" >/dev/null 2>&1 \
      || die "missing $r - fetch origin first; no local branch is substituted, local refs are not what lands"
    refs+=("$r")
  done
  while IFS= read -r t; do
    [ -n "$t" ] && refs+=("$t")
  done < <(git tag --list)
  ntags=$(( ${#refs[@]} - 2 ))
  label="origin/dev + origin/master + $ntags tag(s)"
  # One rev-list + one no-walk log: rev-list dedupes the graph, so a tag that
  # resolves into history already read costs nothing (73 spawned `git log`
  # calls cost ~10s on the Windows host, 10x this whole scan).
  scan < <(git rev-list "${refs[@]}" | git log --no-walk=unsorted --stdin --format="$FMT")
  [ "$checked" -gt 0 ] || die "no commits resolved over ${#refs[@]} refs - the scan examined nothing"
else
  base="$BASE_ARG"
  [ -n "$base" ] || base="${IDENTITY_BASE:-}"
  if [ -z "$base" ]; then
    base="$(git merge-base HEAD origin/dev 2>/dev/null || true)"
    [ -n "$base" ] || die "no base: pass one, set IDENTITY_BASE, or fetch origin/dev (its merge-base with HEAD is the default)"
  fi
  git rev-parse -q --verify "$base^{commit}" >/dev/null 2>&1 \
    || die "base '$base' does not resolve to a commit"
  label="$base..HEAD"
  scan < <(git log --format="$FMT" "$label")
fi

if [ "$violations" -gt 0 ]; then
  echo "identity-purity: $violations violation(s) over $label; allowlist: ${ALLOWED[*]}" >&2
  exit 1
fi
echo "identity-purity: clean - $checked commit(s) over $label"
exit 0
