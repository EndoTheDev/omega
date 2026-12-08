#!/usr/bin/env bash
set -uo pipefail

# sdk-adoption.sh - the two-tier ledger of the webui SDK adoption.
#
# WHY: the end goal is every component on the ui-sdk; the ratchet in
# scripts/code-health.sh is only the floor. One "adopted?" bit would hide which
# half is missing, so every .vue under webui/app and harness/*/ui is classified
# on BOTH tiers:
#
#   Tier A (kit chrome)   the template renders at least one kit component -
#                         TabBand, BandButton, BandSelect, TogglePill, Icon,
#                         TabStrip, ContextMenu - matched as tags outside
#                         <script> and <style>.
#   Tier B (token styles) the component's own <style> blocks carry no raw hex
#                         (#[0-9a-f]{3,8}), no rgb()/rgba(), and no
#                         font-family declaration. Type is inherited from the
#                         root token layer, so a per-component family - even
#                         `font-family: var(--mono)` - is a literal here; this
#                         is the rule the baselined 32 literal-free components
#                         were counted with (the vault's 2026-12-07 scan).
#
# A component is ON the SDK when both tiers hold. A "raw literal" is a style
# LINE carrying a hex, an rgb()/rgba() or a font-family declaration - lines,
# not occurrences: the baselined 91 / 138 are lines, and they sum to the total.
# (The vault note's 152 "raw color literals" counted hex+rgb OCCURRENCES in the
# same styles; its two area rows are the line counts. The ratchet bounds the
# rows, so this table's total column is their sum.)
# Areas: chat, settings, viewer, shell, app (the rest of webui/app), capsules
# (harness/*/ui).
#
# Read-only: files only, no network, one awk pass over the tree.
#
# Usage:
#   scripts/sdk-adoption.sh               per-area table
#   scripts/sdk-adoption.sh --list        the components still off the SDK, per area
#   scripts/sdk-adoption.sh --markdown    the vault snapshot table (two rows + total)
#   scripts/sdk-adoption.sh --budgets     key=value lines for scripts/code-health.sh
#   scripts/sdk-adoption.sh --culprits    one tab-separated line per offending
#                                         RESULT, in the code-health vocabulary:
#                                         a legacy component with its missing
#                                         class and an example literal line
#                                         (`<rel> (missing=X literals=N, e.g.
#                                         <rel>:<line>: <text>)`), or one line
#                                         per literal-bearing style line
#                                         (`<rel>:<line>: <text>`) under the
#                                         literal budget that owns the file.
#
# Environment:
#   SDK_ROOT   tree to scan (default: the checkout root)
#
# Exit codes: 0 a measurement, 2 unmeasurable (a missing root, or no .vue found
# anywhere - a scan that finds nothing must never read as full adoption).

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

die() {
  echo "sdk-adoption: $*" >&2
  exit 2
}

usage() {
  awk 'NR == 1 { next } /^#/ { started = 1; sub(/^# ?/, ""); print; next } started { exit }' "${BASH_SOURCE[0]}"
}

MODE=table
while [ $# -gt 0 ]; do
  case "$1" in
    --list) MODE=list ;;
    --markdown) MODE=markdown ;;
    --budgets) MODE=budgets ;;
    --culprits) MODE=culprits ;;
    -h | --help)
      usage
      exit 0
      ;;
    *) die "unknown arg '$1' (try --help)" ;;
  esac
  shift
done

ROOT="${SDK_ROOT:-}"
if [ -z "$ROOT" ]; then
  ROOT="$(git rev-parse --show-toplevel 2>/dev/null)" || ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
fi
[ -d "$ROOT" ] || die "SDK_ROOT '$ROOT' is not a directory"
ROOT="$(cd "$ROOT" && pwd)" || die "cannot enter SDK_ROOT '$ROOT'"

AREAS="chat settings viewer shell app capsules"

# One pass per file. Two tab-separated record kinds: `F <path> <kit 0|1>
# <literal lines>` once per file, and `L <path> <line> <text>` per
# literal-bearing style line (the text is what a grown budget's red quotes).
# The awk state machine is what keeps a kit tag in a script string, and a
# literal outside <style>, out of the count: only template text names kit
# chrome, only <style> text carries a style literal.
LIST="$(mktemp "${TMPDIR:-/tmp}/sdk-adoption-list.XXXXXX")" || die "mktemp failed (no scratch dir)"
{
  [ -d "$ROOT/webui/app" ] && find "$ROOT/webui/app" -type f -name '*.vue'
  [ -d "$ROOT/harness" ] && find "$ROOT/harness" -type f -path '*/ui/*' -name '*.vue'
} | LC_ALL=C sort >"$LIST"
mapfile -t FILES <"$LIST"
rm -f "$LIST"
[ "${#FILES[@]}" -gt 0 ] || die "no .vue under $ROOT/webui/app or $ROOT/harness/*/ui - nothing measured is not full adoption"

ROWS="$(
  awk '
    function emit() { if (prev != "") printf "F\t%s\t%d\t%d\n", prev, kit, lit }
    FNR == 1 {
      emit()
      prev = FILENAME
      kit = 0
      lit = 0
      instyle = 0
      inscript = 0
    }
    {
      line = $0
      if (instyle) {
        if (line ~ /<\/style>/) { instyle = 0; next }
        if (line ~ /#[0-9a-fA-F]{3,8}/ || line ~ /rgba?\(/ || line ~ /font-family[ \t]*:/) {
          lit++
          txt = line
          sub(/^[ \t]+/, "", txt)
          printf "L\t%s\t%d\t%s\n", FILENAME, FNR, txt
        }
        next
      }
      if (inscript) {
        if (line ~ /<\/script>/) inscript = 0
        next
      }
      if (line ~ /<style([ \t>]|$)/) {
        if (line !~ /<\/style>/) instyle = 1
        next
      }
      if (line ~ /<script([ \t>]|$)/) {
        if (line !~ /<\/script>/) inscript = 1
        next
      }
      if (line ~ /<(TabBand|BandButton|BandSelect|TogglePill|Icon|TabStrip|ContextMenu)([ \t\/>]|$)/) kit = 1
    }
    END { emit() }
  ' "${FILES[@]}"
)"

[ -n "$ROWS" ] || die "no .vue under $ROOT/webui/app or $ROOT/harness/*/ui - nothing measured is not full adoption"

area_of() {
  case "$1" in
    harness/*) area=capsules ;;
    webui/app/components/chat/*) area=chat ;;
    webui/app/components/settings/*) area=settings ;;
    webui/app/components/shell/*) area=shell ;;
    webui/app/components/ViewerTab.vue) area=viewer ;;
    *) area=app ;;
  esac
}

# Accumulators: totals plus one slot per area in $AREAS.
N_TOTAL=0
KIT_TOTAL=0
LITFREE_TOTAL=0
LIT_TOTAL=0
declare -A AREA_N=() AREA_KIT=() AREA_FREE=() AREA_LIT=()
for a in $AREAS; do
  AREA_N[$a]=0
  AREA_KIT[$a]=0
  AREA_FREE[$a]=0
  AREA_LIT[$a]=0
done

DETAIL="$(mktemp "${TMPDIR:-/tmp}/sdk-adoption.XXXXXX")" || die "mktemp failed (no scratch dir)"
LITS="$(mktemp "${TMPDIR:-/tmp}/sdk-adoption-lits.XXXXXX")" || die "mktemp failed (no scratch dir)"
trap 'rm -f "$DETAIL" "$LITS"' EXIT

# FIRST_LIT[rel] caches a file's first literal-bearing style line, so a legacy
# component's red line can quote the literal it owes without a second scan.
declare -A FIRST_LIT=()

while IFS=$'\t' read -r kind a b c; do
  [ -n "$kind" ] || continue
  case "$kind" in
    F)
      path="$a"
      kit="$b"
      lit="$c"
      [ -n "$path" ] || continue
      rel="${path#"$ROOT"/}"
      area_of "$rel"
      AREA_N[$area]=$(( ${AREA_N[$area]} + 1 ))
      AREA_KIT[$area]=$(( ${AREA_KIT[$area]} + kit ))
      AREA_LIT[$area]=$(( ${AREA_LIT[$area]} + lit ))
      [ "$lit" -eq 0 ] && AREA_FREE[$area]=$(( ${AREA_FREE[$area]} + 1 ))
      printf '%s\t%s\t%s\t%s\n' "$rel" "$area" "$kit" "$lit" >>"$DETAIL"
      N_TOTAL=$((N_TOTAL + 1))
      KIT_TOTAL=$((KIT_TOTAL + kit))
      LIT_TOTAL=$((LIT_TOTAL + lit))
      [ "$lit" -eq 0 ] && LITFREE_TOTAL=$((LITFREE_TOTAL + 1))
      ;;
    L)
      rel="${a#"$ROOT"/}"
      case "$rel" in
        harness/*) class=capsules-raw-literals ;;
        *) class=raw-style-literals ;;
      esac
      detail="$rel:$b: $c"
      [ -n "${FIRST_LIT[$rel]+x}" ] || FIRST_LIT[$rel]="$detail"
      printf '%s\t%s\n' "$class" "$detail" >>"$LITS"
      ;;
  esac
done <<<"$ROWS"

WEBUI_LIT=0
CAPS_N=0
CAPS_KIT=0
CAPS_FREE=0
CAPS_LIT=0
for a in $AREAS; do
  lit="${AREA_LIT[$a]}"
  n="${AREA_N[$a]}"
  kit="${AREA_KIT[$a]}"
  free="${AREA_FREE[$a]}"
  if [ "$a" = capsules ]; then
    CAPS_N=$n
    CAPS_KIT=$kit
    CAPS_FREE=$free
    CAPS_LIT=$lit
  else
    WEBUI_LIT=$((WEBUI_LIT + lit))
  fi
done
WEBUI_N=$((N_TOTAL - CAPS_N))
WEBUI_KIT=$((KIT_TOTAL - CAPS_KIT))
WEBUI_FREE=$((LITFREE_TOTAL - CAPS_FREE))
LEGACY=$((N_TOTAL - LITFREE_TOTAL))

case "$MODE" in
  budgets)
    printf 'sdk-legacy-components=%s\n' "$LEGACY"
    printf 'raw-style-literals=%s\n' "$WEBUI_LIT"
    printf 'capsules-raw-literals=%s\n' "$CAPS_LIT"
    ;;
  culprits)
    # Legacy: every component off the SDK, its missing class, and the first
    # literal line it owes (when it owes one) - a red names the RESULT, as
    # deadcode's `file:line: unreachable <func>` does. Literal budgets: one
    # `<rel>:<line>: <text>` line per literal-bearing style line, so a grown
    # count points at the exact literal to clean up.
    while IFS=$'\t' read -r rel area kit lit; do
      if [ "$kit" -eq 0 ] || [ "$lit" -gt 0 ]; then
        if [ "$kit" -eq 0 ] && [ "$lit" -gt 0 ]; then miss="both"
        elif [ "$kit" -eq 0 ]; then miss="no-kit"
        else miss="tokens"
        fi
        if [ "$lit" -gt 0 ]; then
          printf 'sdk-legacy-components\t%s (missing=%s literals=%s, e.g. %s)\n' \
            "$rel" "$miss" "$lit" "${FIRST_LIT[$rel]}"
        else
          printf 'sdk-legacy-components\t%s (missing=%s)\n' "$rel" "$miss"
        fi
      fi
    done <"$DETAIL"
    cat "$LITS"
    ;;
  list)
    for area in $AREAS; do
      n="${AREA_N[$area]}"
      remaining=0
      body=""
      while IFS=$'\t' read -r rel rarea kit l; do
        [ "$rarea" = "$area" ] || continue
        [ "$kit" -eq 0 ] || [ "$l" -gt 0 ] || continue
        if [ "$kit" -eq 0 ] && [ "$l" -gt 0 ]; then miss="both"
        elif [ "$kit" -eq 0 ]; then miss="no-kit"
        else miss="tokens"
        fi
        body+="  $rel  missing=$miss literals=$l"$'\n'
        remaining=$((remaining + 1))
      done <"$DETAIL"
      echo "area: $area ($remaining of $n off the SDK)"
      printf '%s' "$body"
    done
    ;;
  markdown)
    printf '| area | components | Tier A (kit chrome) | Tier B (literal-free) | raw literals |\n'
    printf '|---|---|---|---|---|\n'
    printf '| webui/app (shell, chat, settings, viewer) | %s | %s | %s | %s |\n' \
      "$WEBUI_N" "$WEBUI_KIT" "$WEBUI_FREE" "$WEBUI_LIT"
    printf '| capsules (harness/*/ui) | %s | %s | %s | %s |\n' \
      "$CAPS_N" "$CAPS_KIT" "$CAPS_FREE" "$CAPS_LIT"
    printf '| total | %s | %s | %s | %s |\n' \
      "$N_TOTAL" "$KIT_TOTAL" "$LITFREE_TOTAL" "$LIT_TOTAL"
    ;;
  table)
    printf '%-10s %10s %8s %8s %8s\n' area components tier-a tier-b literals
    for area in $AREAS; do
      n="${AREA_N[$area]}"
      kit="${AREA_KIT[$area]}"
      free="${AREA_FREE[$area]}"
      lit="${AREA_LIT[$area]}"
      printf '%-10s %10s %8s %8s %8s\n' "$area" "$n" "$kit" "$free" "$lit"
    done
    printf '%-10s %10s %8s %8s %8s\n' total "$N_TOTAL" "$KIT_TOTAL" "$LITFREE_TOTAL" "$LIT_TOTAL"
    ;;
esac

exit 0
