#!/usr/bin/env bash
set -uo pipefail

# oneway-paths_test.sh - the door table's own guard.
#
# scripts/oneway-paths.txt is HAND-curated (core/messages.go carries the stored
# row's shape, so a directory scan of harness/store/ cannot see it). Hand-made
# data rots quietly: an entry that names a deleted file stops escalating
# anything and nothing else notices. This suite holds the table's shape - the
# six closed classes, a minimum count per class, every literal entry naming a
# real file - and the MATCHER's boundary rules, each of which was a ruling:
# store/index.go is two-way, agent/api/ is not swallowed by a bare api/, and a
# `_test.go` surface never escalates.
#
# Run: bash scripts/oneway-paths_test.sh

DIR="$(cd "$(dirname "$0")" && pwd)"
ROOT="$(cd "$DIR/.." && pwd)"
LIST="$DIR/oneway-paths.txt"
GUARD="$DIR/factory-dispatch.sh"
WORKFLOW="$ROOT/.github/workflows/fixtures.yml"

pass=0
fail=0
ok() { pass=$((pass + 1)); }
bad() { fail=$((fail + 1)); echo "FAIL: $1" >&2; }

[ -f "$LIST" ] && ok || { echo "oneway-paths_test: no $LIST" >&2; exit 2; }
[ -f "$GUARD" ] || { echo "oneway-paths_test: no $GUARD" >&2; exit 2; }

# ---- shape: every live line is `<class> <token>`, class from the closed set ----
CLOSED="store-format api-shape security dependency funnel-spine home-config"
badlines="$(grep -vE '^[[:space:]]*(#|$)' "$LIST" | awk 'NF != 2' || true)"
[ -z "$badlines" ] && ok || bad "T1: every entry must be exactly <class> <token> (got: $badlines)"
unknown="$(grep -vE '^[[:space:]]*(#|$)' "$LIST" | awk -v set="$CLOSED" '
  BEGIN { n = split(set, a, " "); for (i = 1; i <= n; i++) want[a[i]] = 1 }
  !($1 in want) { print $0 }' || true)"
[ -z "$unknown" ] && ok || bad "T2: a class outside the closed six (got: $unknown)"

# ---- minimum counts: a class present by name with no entries proves nothing ----
count_of() { grep -cE "^$1[[:space:]]" "$LIST" || true; }
min_total=25
total="$(grep -cE '^[a-z-]+[[:space:]]' "$LIST" || true)"
[ "$total" -ge "$min_total" ] && ok || bad "T3: table has $total entries, floor $min_total"
for spec in "store-format 6" "api-shape 12" "security 4" "dependency 1" "funnel-spine 2" "home-config 2"; do
	set -- $spec
	n="$(count_of "$1")"
	[ "$n" -ge "$2" ] && ok || bad "T3: class $1 has $n entries, floor $2"
done

# ---- every literal entry names a real file, or the class silently dies ----
missing=""
while IFS= read -r tok; do
	case "$tok" in
	*/ | *'*'* | *'?'*) continue ;;   # a prefix dir or a glob: not a literal
	esac
	[ -e "$ROOT/$tok" ] || missing="$missing $tok"
done < <(grep -vE '^[[:space:]]*(#|$)' "$LIST" | awk '{ print $2 }')
[ -z "$missing" ] && ok || bad "T4: entries name files that do not exist:$missing"

# ---- the matcher, sourced from the guard (the one implementation) ----
ONEWAY_LIST="$LIST"
# shellcheck disable=SC1090
source <(sed -n '/^oneway_token_matches()/,/^}/p; /^oneway_class_of_token()/,/^}/p' "$GUARD")

want_class() {  # token class label
	local got
	got="$(oneway_class_of_token "$1" || true)"
	[ "$got" = "$2" ] && ok || bad "$3: token $1 classes '$got', want '$2'"
}
want_none() {  # token label
	local got
	got="$(oneway_class_of_token "$1" || true)"
	[ -z "$got" ] && ok || bad "$2: token $1 must match no class (got '$got')"
}

want_class harness/store/jsonl.go store-format T5a
want_class core/messages.go store-format T5b
want_class agent/api/server.go api-shape T5c
want_class harness/kanban/rest.go api-shape T5d
want_class cmd/omega/update_windows.go security T5e
want_class cmd/omega/instance_owner_other.go security T5f
want_class go.mod dependency T5g
want_class scripts/oneway-paths_test.sh funnel-spine T5h
want_class .github/workflows/ci.yml funnel-spine T5i
want_class cmd/omega/config.go home-config T5j
want_class harness/cron/save.go home-config T5k

# Boundary rules (each one a ruling, each one a false positive if it regresses):
want_none harness/store/index.go T6a            # derived index: two-way
want_none api/middleware.go T6b                 # no bare `api/` entry may exist
want_none cmd/omega/loop.go T6c                 # Q4: per-file, not the directory
want_none harness/store/store_impl.go T6d       # exact entries only, no package prefix
want_none docs/api.md T6e                       # a wrong doc is a lie, not a door

# ---- one table, two readers: the workflow's dev paths are the store-format set ----
wf_missing=""
while IFS= read -r tok; do
	case "$tok" in *'*'* | */) continue ;; esac
	grep -qF -- "'$tok'" "$WORKFLOW" || wf_missing="$wf_missing $tok"
done < <(grep -E '^store-format[[:space:]]' "$LIST" | awk '{ print $2 }')
[ -z "$wf_missing" ] && ok || bad "T7: store-format entries missing from fixtures.yml dev paths:$wf_missing"

echo "oneway-paths_test: $pass ok, $fail fail"
[ "$fail" -eq 0 ]
