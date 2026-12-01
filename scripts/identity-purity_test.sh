#!/usr/bin/env bash
set -uo pipefail

# identity-purity_test.sh - the negative branches of scripts/identity-purity.sh.
# A gate that greens because today's tree is clean has not been shown to run:
# every fixture below mints a known-bad identity and asserts the RED. The
# positive legs (the allowlisted pair, Tommy's noreply, --refs on this repo)
# exist so a red is shown to be selective, not a script that always fails.

PURITY="$(cd "$(dirname "$0")" && pwd)/identity-purity.sh"
REPO="$(cd "$(dirname "$0")/.." && pwd)"
# native git cannot open an MSYS path (/d/Code/...): hand it the C:/ spelling.
if command -v cygpath >/dev/null 2>&1; then
  REPO="$(cygpath -m "$REPO")"
fi

# winbtw seam: git here is a native exe that cannot open an MSYS /tmp path,
# and mktemp seeds there by default - every fixture died before its
# assertion, which then failed as a lie. Repoint the temp base at a
# Windows-visible dir when cygpath exists; the Linux/CI lane keeps /tmp.
if command -v cygpath >/dev/null 2>&1 && [ -n "${LOCALAPPDATA:-}" ]; then
  WINTMP="$(cygpath -m "$LOCALAPPDATA/Temp" 2>/dev/null || true)"
  if [ -n "$WINTMP" ] && [ -d "$WINTMP" ]; then
    export TMPDIR="$WINTMP"
  fi
fi

ROOTDIR="$(mktemp -d "${TMPDIR:-/tmp}/identity-purity.XXXXXX")"
trap 'rm -rf "$ROOTDIR"' EXIT

pass=0
fail=0
ok() { pass=$((pass + 1)); }
bad() { fail=$((fail + 1)); echo "FAIL: $1" >&2; }

# fixture <name> -> inits a repo whose ROOT commit is allowlisted, prints the
# root sha. Every case lands ONE commit on top of that root and scans
# root..HEAD, so the range is exactly the case's commit.
fixture() {
  local d="$ROOTDIR/$1"
  git init -q "$d" || return 1
  git -C "$d" -c user.name=endothedev -c user.email=endothedev@gmail.com \
    -c commit.gpgsign=false commit -q --allow-empty -m root || return 1
  git -C "$d" rev-parse HEAD
}

# run <dir> [args...] -> PURITY's output on stdout+stderr, exit code in RC.
run() {
  local d="$1"
  shift
  OUT="$( cd "$d" && bash "$PURITY" "$@" 2>&1 )"
  RC=$?
}

TOMMY="WhatToPutHere"
TOMMY_EMAIL="165361500+TommyBoiss@users.noreply.github.com"

# 1. a bad AUTHOR reds, and names the sha and the offending identity
root="$(fixture bad-author)"
git -C "$ROOTDIR/bad-author" -c user.name="user.email" -c user.email=endothedev@gmail.com \
  -c commit.gpgsign=false commit -q --allow-empty -m "minted by a broken config"
HEAD_SHA="$(git -C "$ROOTDIR/bad-author" rev-parse HEAD)"
run "$ROOTDIR/bad-author" "$root"
[ "$RC" -eq 1 ] && ok || bad "bad author exited $RC, want 1"
grep -qF "IDENTITY VIOLATION $HEAD_SHA author user.email <endothedev@gmail.com>" <<<"$OUT" \
  && ok || bad "bad author was not named on the violation line: $OUT"

# 2. a bad COMMITTER reds even when the author is allowlisted
root="$(fixture bad-committer)"
GIT_COMMITTER_NAME="endo (pibtw)" GIT_COMMITTER_EMAIL="endo@dev" \
  git -C "$ROOTDIR/bad-committer" -c user.name=endothedev -c user.email=endothedev@gmail.com \
  -c commit.gpgsign=false commit -q --allow-empty -m "good author, bad committer"
HEAD_SHA="$(git -C "$ROOTDIR/bad-committer" rev-parse HEAD)"
run "$ROOTDIR/bad-committer" "$root"
[ "$RC" -eq 1 ] && ok || bad "bad committer exited $RC, want 1"
grep -qF "IDENTITY VIOLATION $HEAD_SHA committer endo (pibtw) <endo@dev>" <<<"$OUT" \
  && ok || bad "bad committer was not named on the violation line: $OUT"
grep -qF " author " <<<"$OUT" \
  && bad "an allowlisted author was reported as a violation: $OUT" \
  || ok

# 3. the allowlisted pair greens (author Endo, committer Tommy)
root="$(fixture allowlisted)"
GIT_COMMITTER_NAME="$TOMMY" GIT_COMMITTER_EMAIL="$TOMMY_EMAIL" \
  git -C "$ROOTDIR/allowlisted" -c user.name=endothedev -c user.email=endothedev@gmail.com \
  -c commit.gpgsign=false commit -q --allow-empty -m "the allowlisted pair"
run "$ROOTDIR/allowlisted" "$root"
[ "$RC" -eq 0 ] && ok || bad "the allowlisted pair exited $RC, want 0: $OUT"

# 4. Tommy's GitHub noreply email greens as author AND committer
root="$(fixture tommy)"
GIT_AUTHOR_NAME="$TOMMY" GIT_AUTHOR_EMAIL="$TOMMY_EMAIL" \
  GIT_COMMITTER_NAME="$TOMMY" GIT_COMMITTER_EMAIL="$TOMMY_EMAIL" \
  git -C "$ROOTDIR/tommy" -c commit.gpgsign=false commit -q --allow-empty -m "tommy, noreply both roles"
run "$ROOTDIR/tommy" "$root"
[ "$RC" -eq 0 ] && ok || bad "Tommy's noreply identity exited $RC, want 0: $OUT"

# 5. the GitHub web-UI committer greens, COMMITTER only: the same name with
# any other email reds, and GitHub as an author reds (the service never authors)
root="$(fixture service)"
GIT_COMMITTER_NAME="GitHub" GIT_COMMITTER_EMAIL="noreply@github.com" \
  git -C "$ROOTDIR/service" -c user.name=endothedev -c user.email=endothedev@gmail.com \
  -c commit.gpgsign=false commit -q --allow-empty -m "web-ui committer"
run "$ROOTDIR/service" "$root"
[ "$RC" -eq 0 ] && ok || bad "the GitHub noreply committer exited $RC, want 0: $OUT"

root="$(fixture service-email)"
GIT_COMMITTER_NAME="GitHub" GIT_COMMITTER_EMAIL="someone@example.com" \
  git -C "$ROOTDIR/service-email" -c user.name=endothedev -c user.email=endothedev@gmail.com \
  -c commit.gpgsign=false commit -q --allow-empty -m "name spoofed, wrong email"
run "$ROOTDIR/service-email" "$root"
[ "$RC" -eq 1 ] && ok || bad "a GitHub committer with a foreign email exited $RC, want 1"

root="$(fixture service-author)"
GIT_AUTHOR_NAME="GitHub" GIT_AUTHOR_EMAIL="noreply@github.com" \
  GIT_COMMITTER_NAME="GitHub" GIT_COMMITTER_EMAIL="noreply@github.com" \
  git -C "$ROOTDIR/service-author" -c commit.gpgsign=false commit -q --allow-empty -m "service as author"
run "$ROOTDIR/service-author" "$root"
[ "$RC" -eq 1 ] && ok || bad "the service identity as AUTHOR exited $RC, want 1"
grep -qF " author GitHub <noreply@github.com>" <<<"$OUT" \
  && ok || bad "the service identity was not reported as an author violation: $OUT"

# 6. the default base is the argument -> IDENTITY_BASE, in that order
root="$(fixture env-base)"
GIT_COMMITTER_NAME="endo" GIT_COMMITTER_EMAIL="endo@dev" \
  git -C "$ROOTDIR/env-base" -c user.name=endothedev -c user.email=endothedev@gmail.com \
  -c commit.gpgsign=false commit -q --allow-empty -m "bad committer for the env seed"
OUT="$( cd "$ROOTDIR/env-base" && IDENTITY_BASE="$root" bash "$PURITY" 2>&1 )"
RC=$?
[ "$RC" -eq 1 ] && ok || bad "IDENTITY_BASE did not scope the range (exited $RC, want 1): $OUT"

# 7. usage/IO refuse loud with exit 2 - never a silent green
OUT="$(bash "$PURITY" --nonsense 2>&1)"
RC=$?
[ "$RC" -eq 2 ] && ok || bad "--nonsense exited $RC, want 2"
OUT="$( cd "$ROOTDIR" && bash "$PURITY" 2>&1 )"
RC=$?
[ "$RC" -eq 2 ] && ok || bad "a non-repo dir exited $RC, want 2"
OUT="$( cd "$ROOTDIR/allowlisted" && bash "$PURITY" definitely-not-a-ref 2>&1 )"
RC=$?
[ "$RC" -eq 2 ] && ok || bad "an unresolvable base exited $RC, want 2"
OUT="$(bash "$PURITY" --refs extra 2>&1)"
RC=$?
[ "$RC" -eq 2 ] && ok || bad "--refs with a base arg exited $RC, want 2"

# 8. --refs greens on the real repo, and reads the PUBLISHED graph only: a
# local branch carrying a bad identity must not red it (a dev host's local
# master is a stale pre-rewrite branch nobody lands).
git -C "$REPO" rev-parse -q --verify origin/dev >/dev/null 2>&1 \
  && [ "$(git -C "$REPO" rev-parse --is-shallow-repository)" = "false" ] \
  && ok || bad "this checkout cannot run --refs (no origin/dev or shallow): the refs leg is untested"
OUT="$( cd "$REPO" && bash "$PURITY" --refs 2>&1 )"
RC=$?
[ "$RC" -eq 0 ] && ok || bad "--refs on this repo exited $RC, want 0: $OUT"
grep -qE 'clean - [1-9][0-9]* commit' <<<"$OUT" \
  && ok || bad "--refs scanned nothing (a vacuous green): $OUT"

# the clone carries the same published graph plus one local-only bad branch
# (no checkout: the fixture needs refs, not a working tree)
CLONE="$ROOTDIR/clone"
git clone -q --shared --no-checkout "$REPO" "$CLONE" || bad "could not clone the repo for the local-branch leg"
# git clone copies the SOURCE's local branches, not its remote-tracking refs.
# actions/checkout leaves master only as refs/remotes/origin/master, so a clone of
# that checkout has origin/dev but no origin/master and --refs refuses (correctly).
for r in dev master; do
  git -C "$CLONE" rev-parse --verify -q "refs/remotes/origin/$r" >/dev/null && continue
  git -C "$CLONE" update-ref "refs/remotes/origin/$r" \
    "$(git -C "$REPO" rev-parse "refs/remotes/origin/$r")" \
    || bad "the fixture could not seed origin/$r from the checkout"
done
TREE="$(git -C "$CLONE" rev-parse 'origin/dev^{tree}')"
BAD="$(GIT_AUTHOR_NAME="user.email" GIT_AUTHOR_EMAIL="endothedev@gmail.com" \
  GIT_COMMITTER_NAME="user.email" GIT_COMMITTER_EMAIL="endothedev@gmail.com" \
  git -C "$CLONE" commit-tree "$TREE" -p origin/dev -m "local only, bad identity")" \
  || bad "could not mint the local-only bad commit"
git -C "$CLONE" update-ref refs/heads/stale "$BAD" || bad "could not seed the stale local branch"
# HEAD must sit on the local branch: the range scan reads HEAD, --refs must not
git -C "$CLONE" symbolic-ref HEAD refs/heads/stale || bad "could not point the clone at the stale branch"
OUT="$( cd "$CLONE" && bash "$PURITY" "$(git -C "$CLONE" rev-parse origin/dev)" 2>&1 )"
RC=$?
[ "$RC" -eq 1 ] && ok || bad "the local-only bad commit did not red the range scan (exited $RC): $OUT"
OUT="$( cd "$CLONE" && bash "$PURITY" --refs 2>&1 )"
RC=$?
[ "$RC" -eq 0 ] && ok || bad "--refs read a local branch (red on stale, which never lands): $OUT"

echo
echo "identity-purity_test: $pass ok, $fail fail"
[ "$fail" -eq 0 ]
