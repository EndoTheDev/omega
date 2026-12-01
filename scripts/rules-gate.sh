#!/usr/bin/env bash
set -uo pipefail

# rules-gate.sh - the ONE table-driven rule engine, phase 1 (advisory).
#
# One engine, one table: scripts/rules.table.tsv holds the census rows (id,
# target, shape, where, pattern, warning); this script reads it and reports a
# line per row:
#     RULE OK <id>
#     RULE WARNING <id> <check> <detail>
#     RULE SKIP <id> <reason>
#     RULE SUMMARY ok=<n> warning=<n> skip=<n>
#
# Advisory by construction: findings never fail the job, exactly like
# drift-gate.sh's DRIFT_ADVISORY mode. A row that cannot be expressed
# mechanically yet carries target=none and a skip reason, so the backlog is
# countable instead of silently absent. Hermes and vault rows skip on a host
# whose state root is absent (CI is Linux; that state lives on the dev box).
#
# Usage:
#     scripts/rules-gate.sh
#
# Environment:
#     RULES_TABLE        table path (default: scripts/rules.table.tsv)
#     RULES_ROOT         repo target root (default: the checkout above scripts/)
#     RULES_HERMES_ROOT  hermes target root (default: $HERMES_HOME or ~/.hermes)
#     RULES_VAULT_ROOT   vault target root (default: $VAULT_HOME or ~/vault)
#     RULES_STRICT       when set, any warning exits 1 (phase 2 opt-in)
#     GITHUB_STEP_SUMMARY  when set, a markdown table appends to it
#
# Exit codes: 0 findings or none (always, unless RULES_STRICT), 1 warnings
# under RULES_STRICT, 2 the table or a shape is unusable.

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TABLE="${RULES_TABLE:-$HERE/rules.table.tsv}"
REPO_ROOT="${RULES_ROOT:-$(cd "$HERE/.." && pwd)}"
HERMES_ROOT="${RULES_HERMES_ROOT:-${HERMES_HOME:-$HOME/.hermes}}"
VAULT_ROOT="${RULES_VAULT_ROOT:-${VAULT_HOME:-$HOME/vault}}"

[ -f "$TABLE" ] || {
  echo "rules gate: table not found: $TABLE" >&2
  exit 2
}

shopt -s nullglob globstar

ok=0
warn=0
skip=0
report=()
detail=""
skip_reason=""

has_glob() { [[ "$1" == *[\*\?\[]* ]]; }

# root_usable <target> <dir>: a hermes root only counts when it actually holds
# agent state (skills/ config/ memories/ pending/); a bare ~/.hermes with a
# kanban.db must read as absent, not as a pile of missing files.
root_usable() {
  [ -d "$2" ] || return 1
  case "$1" in
    hermes)
      [ -e "$2/skills" ] || [ -e "$2/config" ] || [ -e "$2/memories" ] || [ -e "$2/pending" ]
      ;;
    *) return 0 ;;
  esac
}

# resolve_matches <root> <entry>: prints the paths matching entry (relative to
# root), one per line. A plain name is a single existence test; a glob expands.
resolve_matches() {
  local root=$1 entry=$2 m
  if has_glob "$entry"; then
    (
      cd "$root" 2>/dev/null || exit 0
      for m in $entry; do
        printf '%s\n' "$m"
      done
    )
  else
    [ -e "$root/$entry" ] && printf '%s\n' "$entry"
  fi
}

# run_grep <root> <shape> <where> <pattern>: sets detail/skip_reason, rc = verdict.
# where entries starting with -- pass through to grep; globs expand; a pattern
# starting with ! inverts (the law requires no match).
run_grep() {
  local root=$1 shape=$2 where=$3 pat=$4
  local entry matches m
  local -a gflags=() targets=() entries=()
  skip_reason=""
  detail=""
  read -ra entries <<<"$where"
  for entry in "${entries[@]}"; do
    case "$entry" in
      --*) gflags+=("$entry"); continue ;;
    esac
    if has_glob "$entry"; then
      matches="$(resolve_matches "$root" "$entry")"
      if [ -z "$matches" ]; then
        skip_reason="path absent: $entry"
        return 3
      fi
      while IFS= read -r m; do targets+=("$root/$m"); done <<<"$matches"
    else
      if [ ! -e "$root/$entry" ]; then
        skip_reason="path absent: $entry"
        return 3
      fi
      targets+=("$root/$entry")
    fi
  done
  if [ "${#targets[@]}" -eq 0 ]; then
    skip_reason="no readable target for: $where"
    return 3
  fi

  local mode=-E
  [ "$shape" = "lint-text" ] && mode=-F
  local negate=0
  case "$pat" in
    !*) negate=1; pat=${pat#!} ;;
  esac

  local out rc hits=0
  out="$(grep -r "$mode" "${gflags[@]}" \
    --exclude-dir=.git --exclude-dir=node_modules --exclude-dir=.worktrees \
    --exclude-dir=.nuxt --exclude-dir=.output --exclude-dir=dist \
    -e "$pat" "${targets[@]}" 2>/dev/null)"
  rc=$?
  if [ "$rc" -eq 2 ]; then
    skip_reason="grep could not read a target for: $where"
    return 3
  fi
  [ -z "$out" ] || hits=$(printf '%s\n' "$out" | wc -l | tr -d ' ')

  if [ "$negate" -eq 1 ]; then
    if [ "$hits" -eq 0 ]; then
      return 0
    fi
    detail="$hits hit(s), first: ${out%%$'\n'*}"
    return 1
  fi
  if [ "$hits" -gt 0 ]; then
    return 0
  fi
  detail="no match for: $pat"
  return 1
}

# run_exists <root> <where> <pattern>: every where entry must hold (a leading
# ! means it must NOT match); a pattern of !<literal> also forbids the literal
# inside the matched files.
run_exists() {
  local root=$1 where=$2 pat=$3
  local entry neg matches lit bad=""
  local -a present=() entries=()
  skip_reason=""
  detail=""
  read -ra entries <<<"$where"
  for entry in "${entries[@]}"; do
    neg=0
    case "$entry" in
      !*) neg=1; entry=${entry#!} ;;
    esac
    matches="$(resolve_matches "$root" "$entry")"
    if [ "$neg" -eq 1 ]; then
      if [ -n "$matches" ]; then
        bad="stray: ${matches%%$'\n'*}"
        break
      fi
      continue
    fi
    if [ -z "$matches" ]; then
      bad="missing: $entry"
      break
    fi
    while IFS= read -r m; do present+=("$root/$m"); done <<<"$matches"
  done
  if [ -z "$bad" ] && [ "${pat#!}" != "$pat" ]; then
    lit=${pat#!}
    if [ "${#present[@]}" -eq 0 ]; then
      bad="no file matched for the content check"
    elif grep -rqF -- "$lit" "${present[@]}" 2>/dev/null; then
      bad="contains '$lit': $(grep -rlF -- "$lit" "${present[@]}" 2>/dev/null | head -1)"
    fi
  fi
  if [ -n "$bad" ]; then
    detail="$bad"
    return 1
  fi
  return 0
}

report_row() {
  local id=$1 check=$2 v=$3 d=$4
  d=${d//|/\\|}
  report+=("| $id | $check | $v | ${d:--} |")
}

while IFS=$'\t' read -r id target shape where pattern warning; do
  case "$id" in ''|'#'*) continue ;; esac
  case "$target" in
    none)
      skip=$((skip + 1))
      echo "RULE SKIP $id $pattern"
      report_row "$id" "$warning" SKIP "$pattern"
      continue
      ;;
    repo) root=$REPO_ROOT ;;
    hermes) root=$HERMES_ROOT ;;
    vault) root=$VAULT_ROOT ;;
    *)
      echo "rules gate: row $id names unknown target '$target'" >&2
      exit 2
      ;;
  esac

  if ! root_usable "$target" "$root"; then
    skip=$((skip + 1))
    reason="target root absent on this host: $target"
    echo "RULE SKIP $id $reason"
    report_row "$id" "$warning" SKIP "$reason"
    continue
  fi

  rc=0
  case "$shape" in
    repo-grep | lint-regex | lint-text) run_grep "$root" "$shape" "$where" "$pattern" || rc=$? ;;
    file-exists) run_exists "$root" "$where" "$pattern" || rc=$? ;;
    *)
      echo "rules gate: row $id names unknown shape '$shape'" >&2
      exit 2
      ;;
  esac

  case "$rc" in
    0)
      ok=$((ok + 1))
      echo "RULE OK $id"
      report_row "$id" "$warning" OK "-"
      ;;
    1)
      warn=$((warn + 1))
      detail=${detail:0:180}
      echo "RULE WARNING $id $warning $detail"
      report_row "$id" "$warning" WARNING "$detail"
      ;;
    *)
      skip=$((skip + 1))
      echo "RULE SKIP $id $skip_reason"
      report_row "$id" "$warning" SKIP "$skip_reason"
      ;;
  esac
done <"$TABLE"

echo "RULE SUMMARY ok=$ok warning=$warn skip=$skip"

if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
  {
    echo "## Rules gate (advisory)"
    echo ""
    echo "| id | check | verdict | detail |"
    echo "|----|-------|---------|--------|"
    for row in "${report[@]}"; do
      echo "$row"
    done
    echo ""
    echo "**RULE SUMMARY ok=$ok warning=$warn skip=$skip**"
  } >>"$GITHUB_STEP_SUMMARY"
fi

if [ -n "${RULES_STRICT:-}" ] && [ "$warn" -gt 0 ]; then
  exit 1
fi
exit 0
