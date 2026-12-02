#!/usr/bin/env bash
set -euo pipefail

# Dependency-law gate: the framework tier - core/, agent/, llm/, api/ - never
# imports the opinion tier - harness/* - directly or transitively. Capsules
# read the framework; the framework never reaches back. cmd/omega is the
# composition root: the one place allowed to name a capsule.
#
# harness -> harness imports are LEGAL: opinions read other opinions
# (browser -> datadir; continuous -> store + datadir; files -> store +
# datadir; kanban -> datadir). That rule lives in harness/README.md, and the
# PKG guard below skips an opinion package for exactly that reason - do not
# "harden" this gate into a ban on capsule edges.
#
# Production imports only (restructure part 2, t_905fa502): the law guards
# the shipped graph, and _test.go files may ride harness fixtures (the cmd
# tests and the moved agent/api tests open the real store). The scan below
# therefore reads .Imports, never .TestImports.
#
# Self-test override: OMEGA_GATE_FIXTURE=<file> reads synthetic cascade
# data instead of querying go list. Two line shapes:
#   PKG <importpath>|<imports>                 direct imports of a layer package
#   <importpath>                               a path in the transitive dep closure
# See gate-deps_testdata/; scripts/gate-deps_test.sh drives them.

# The script lives in scripts/ but the dep-law scan runs against the module
# root, so anchor there regardless of the caller's CWD.
cd "$(dirname "$0")/.."
MODROOT="$(go list -m -f '{{.Path}}')"
FRAMEWORK=(./llm/... ./agent/... ./core/... ./api/...)

violations=0
violation() {
	echo "dep-law violation: $1"
	violations=$((violations + 1))
}

gen() {
	# Production imports only: .Imports of each framework package (never
	# .TestImports - test files ride harness fixtures, see header) plus the
	# flat transitive closure of the framework roots.
	go list -f '{{.ImportPath}}|{{join .Imports " "}}|' "${FRAMEWORK[@]}" &&
		go list -deps "${FRAMEWORK[@]}"
}

scan() {
	local line pkg fields field imp
	# The `|| [ -n "$line" ]` keeps a final line that carries no newline:
	# a dropped line is a silently unchecked import.
	while IFS= read -r line || [ -n "$line" ]; do
		[ -z "$line" ] && continue
		case "$line" in
		*"|"*)
			pkg=${line%%|*}
			pkg=${pkg#PKG }
			# Opinion reads opinion: legal, never a framework subject
			# (harness/README.md).
			case "$pkg" in
			"$MODROOT"/harness/*) continue ;;
			esac
			fields=${line#*|}
			for field in ${fields//|/ }; do
				for imp in $field; do
					case "$imp" in
					"$MODROOT"/harness/*)
						violation "$pkg (framework) imports $imp (opinion capsule)" ;;
					esac
				done
			done ;;
		"$MODROOT"/harness/*)
			violation "framework dep closure includes $line" ;;
		esac
	done
}

if [[ -n ${OMEGA_GATE_FIXTURE:-} ]]; then
	scan <"$OMEGA_GATE_FIXTURE"
else
	output="$(gen)"
	scan <<<"$output"
fi

if [ "$violations" -gt 0 ]; then
	echo "$violations dep-law violation(s): harness/ never appears in the framework (core/ agent/ llm/ api/) import graph"
	exit 1
fi
