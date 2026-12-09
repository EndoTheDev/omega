#!/bin/bash
# 114-tools-groups - the Tools tab is TOOL-FIRST (card t_bcf45938).
#
# The panel used to render hand-kept module rows whose "detail" lines were borrowed tool
# texts (and once doubled: "why are there 2 `files` sections?", Endo 2026-11-07). It now
# reads the ONE registry payload (GET /tool-registry): every module with tools is a group
# header (name, authored one-liner, live tool count, module toggle), its tools list under
# it as `module.tool` rows with the LIVE registry description, and the loop's built-ins
# close the list as a read-only group.
#
# Pins:
#   a  groups           - one header per tool-bearing module, payload order, each with the
#                         payload's live tool count; a module with no tools renders no
#                         header, and no group name renders twice.
#   b  collapsed         - a fresh panel renders NO tool rows; the header alone is the row.
#   c  expand            - the expander opens the group; the rows are the payload's tools
#                         (name-sorted `module.tool` identities) with the payload's live
#                         descriptions.
#   d  module toggle     - one pill on the header; disabling the module folds every tool
#                         it owns, keeps every group and row seated, marks each row
#                         "not offered", and the header reads off. Re-enabling clears it.
#   e  search            - a tool-name query hides every group with no matching tool, opens
#                         the survivors, shows only the matching rows and a match count;
#                         clearing restores the collapsed list.
#   f  built-ins         - the tail group is named for the module the payload names as its
#                         owner (the tools switch, card t_c44e8ecf - never a hand-kept
#                         label), lists the payload's built-ins with their descriptions,
#                         and carries NO toggle and NO expander.
#
# Lane-home scoped by law: the fold this recipe toggles lives in the serving lane's
# config.yaml, so OMEGA_HOME must name the lane's home (the bin/ dir the serve process
# owns), never a checkout root. OMEGA_HOME wins, else OMEGA_BIN's directory. Residue-free:
# the cleanup trap re-enables only the names STILL folded, so a green run leaves the fold
# untouched and a red one puts it back; a leftover fold from a crashed earlier run is
# cleared at pre-flight.
#
# Drive-by-aria-label (worker-onboarding law): the toggle is clicked through its aria state
# machine ("disable files" -> "enable files"); ONE click switches.
. "${JROOT:?run must export JROOT}/lib.sh"

if [ -z "${OMEGA_HOME:-}" ]; then
  [ -n "${OMEGA_BIN:-}" ] || die "set OMEGA_HOME or OMEGA_BIN to the serving lane home"
  OMEGA_HOME="$(dirname "$OMEGA_BIN")"
fi
CONFIG="$OMEGA_HOME/config/config.yaml"
[ -d "$OMEGA_HOME" ] || die "OMEGA_HOME does not exist: $OMEGA_HOME (set it to the serving lane's home, never a checkout root)"

# --- wire helpers -----------------------------------------------------------

# registry_body: GET /tool-registry, or die with the status named (a failed read is not an
# empty registry).
registry_body() {
  local body code
  body=$(curl -s -w '\n%{http_code}' "$JOURNEY_BASE_URL/tool-registry")
  code="$(printf '%s' "$body" | tail -1)"
  case "$code" in
    200) ;;
    *) die "GET /tool-registry did not answer (code=${code:-<none>}) - the panel's payload is unknown" ;;
  esac
  printf '%s' "$body" | sed '$d'
}

# wire_groups: "name:count" pairs, comma separated, payload order (modules WITH tools).
wire_groups() {
  registry_body | python3 -c '
import json, sys
d = json.load(sys.stdin)
out = ["%s:%d" % (m.get("name", ""), len(m.get("tools") or [])) for m in (d.get("modules") or []) if m.get("tools")]
print(",".join(out))' 2>/dev/null | tr -d '\r'
}

# wire_group_tools <module>: the module's tool names, comma separated, sorted.
wire_group_tools() {
  registry_body | python3 -c '
import json, sys
want = sys.argv[1]
d = json.load(sys.stdin)
for m in d.get("modules") or []:
    if m.get("name") == want:
        print(",".join(sorted(t.get("name", "") for t in (m.get("tools") or []))))
        break' "$1" 2>/dev/null | tr -d '\r'
}

# wire_description <tool>: the tool's live description on the payload.
wire_description() {
  registry_body | python3 -c '
import json, sys
want = sys.argv[1]
d = json.load(sys.stdin)
for m in d.get("modules") or []:
    for t in m.get("tools") or []:
        if t.get("name") == want:
            print(t.get("description", ""))
            raise SystemExit
' "$1" 2>/dev/null | tr -d '\r'
}

# wire_builtin_names / wire_builtin_description <name>: the built-ins array.
wire_builtin_names() {
  registry_body | python3 -c '
import json, sys
d = json.load(sys.stdin)
print(",".join(sorted(b.get("name", "") for b in (d.get("builtins") or []))))' 2>/dev/null | tr -d '\r'
}
wire_builtin_description() {
  registry_body | python3 -c '
import json, sys
want = sys.argv[1]
d = json.load(sys.stdin)
for b in d.get("builtins") or []:
    if b.get("name") == want:
        print(b.get("description", ""))
        raise SystemExit
' "$1" 2>/dev/null | tr -d '\r'
}

# wire_builtin_module: the distinct module values the payload stamps on builtins[],
# comma separated - the owner the panel names the read-only group after. Two owners
# is a shape no single header can render, so the caller dies naming the list rather
# than picking one silently.
wire_builtin_module() {
  registry_body | python3 -c '
import json, sys
d = json.load(sys.stdin)
print(",".join(sorted({b.get("module", "") for b in (d.get("builtins") or [])})))' 2>/dev/null | tr -d '\r'
}

# wire_offered <tool>: "true"/"false" - the payload's offered verdict for one tool.
wire_offered() {
  registry_body | python3 -c '
import json, sys
want = sys.argv[1]
d = json.load(sys.stdin)
for m in d.get("modules") or []:
    for t in m.get("tools") or []:
        if t.get("name") == want:
            print("true" if t.get("offered") else "false")
            raise SystemExit
' "$1" 2>/dev/null | tr -d '\r'
}

# fold_names: every name GET /disabled carries under tools, sorted, space separated.
fold_names() {
  local body code
  body=$(curl -s -w '\n%{http_code}' "$JOURNEY_BASE_URL/disabled")
  code="$(printf '%s' "$body" | tail -1)"
  case "$code" in
    200) ;;
    *) die "GET /disabled did not answer (code=${code:-<none>}) - the fold state is unknown, not clean" ;;
  esac
  printf '%s' "$body" | sed '$d' | python3 -c '
import json, sys
try:
    fold = (json.load(sys.stdin) or {}).get("tools", []) or []
except Exception:
    sys.exit(0)
print(" ".join(sorted(str(n) for n in fold)))' 2>/dev/null | tr -d '\r'
}

# files_fold: the files.* names the fold carries (the recipe's own residue only; other
# names are the lane owner's state and are never touched).
files_fold() {
  python3 -c 'import sys; print(" ".join(n for n in sys.argv[1].split() if n in sys.argv[2].split()))' "$(fold_names)" "$FILES_NAMES" | tr -d '\r'
}

clear_files_fold() {
  local n
  for n in $(files_fold); do
    curl -s -X PUT "$JOURNEY_BASE_URL/disabled/tools" \
      -H 'Content-Type: application/json' \
      -d "{\"name\": \"$n\", \"enabled\": true}" >/dev/null 2>&1 || true
  done
}
trap clear_files_fold EXIT

# --- browser probes ---------------------------------------------------------

# group_names: the served group header names, comma separated, render order.
group_names() {
  jsq '(()=>{const n=[...document.querySelectorAll(".tools-list .tool-group")].map(g=>((g.querySelector(".reg-row-name")||{}).textContent||"").trim()).filter(Boolean);return n.join(",")})()' 2>&1 | tail -1 | tr -d '"'
}

# group_counts: "name:count" pairs from the served headers, comma separated.
group_counts() {
  jsq '(()=>{const n=[...document.querySelectorAll(".tools-list .tool-group")].map(g=>{const name=((g.querySelector(".reg-row-name")||{}).textContent||"").trim();const c=((g.querySelector(".tool-group-count")||{}).textContent||"").trim();return name+":"+c}).filter(s=>s!==":");return n.join(",")})()' 2>&1 | tail -1 | tr -d '"'
}

# tool_row_count: rendered tool rows across every open group.
tool_row_count() {
  jsq 'document.querySelectorAll(".tools-list .tool-group .tool-row").length' 2>&1 | tail -1
}

# group_tool_names <module>: the module group's rendered tool-row names, comma separated.
group_tool_names() {
  jsq "(()=>{const g=[...document.querySelectorAll('.tools-list .tool-group')].find(x=>((x.querySelector('.reg-row-name')||{}).textContent||'').trim()==='$1');if(!g)return 'NO_GROUP';return [...g.querySelectorAll('.tool-row-name')].map(n=>(n.textContent||'').trim()).join(',')})()" 2>&1 | tail -1 | tr -d '"'
}

# group_tool_desc <module> <tool>: one rendered row's description text.
group_tool_desc() {
  jsq "(()=>{const rows=[...document.querySelectorAll('.tools-list .tool-group .tool-row')];const r=rows.find(x=>((x.querySelector('.tool-row-name')||{}).textContent||'').trim()==='$2');if(!r)return 'NO_ROW';return ((r.querySelector('.tool-row-desc')||{}).textContent||'').trim()})()" 2>&1 | tail -1 | tr -d '"'
}

# group_expand <module>: click the header's expander when the group is shut. Prints 1.
group_expand() {
  jsq "(()=>{const g=[...document.querySelectorAll('.tools-list .tool-group')].find(x=>((x.querySelector('.reg-row-name')||{}).textContent||'').trim()==='$1');if(!g)return 0;const b=g.querySelector('.tool-group-expander');if(!b)return 0;if(b.getAttribute('aria-expanded')!=='true')b.click();return 1})()" 2>&1 | tail -1
}

# group_expanded <module>: the header's aria-expanded state.
group_expanded() {
  jsq "(()=>{const g=[...document.querySelectorAll('.tools-list .tool-group')].find(x=>((x.querySelector('.reg-row-name')||{}).textContent||'').trim()==='$1');if(!g)return 'NO_GROUP';const b=g.querySelector('.tool-group-expander');return b?b.getAttribute('aria-expanded'):'NO_EXPANDER'})()" 2>&1 | tail -1 | tr -d '"'
}

# group_state <module>: "<off 0|1>|<markers>|<rows>" - the header's dim class, the
# "not offered" markers and the visible row count.
group_state() {
  jsq "(()=>{const g=[...document.querySelectorAll('.tools-list .tool-group')].find(x=>((x.querySelector('.reg-row-name')||{}).textContent||'').trim()==='$1');if(!g)return 'NO_GROUP';const rows=[...g.querySelectorAll('.tool-row')];const marks=rows.filter(r=>[...r.querySelectorAll('.tool-row-marker')].some(m=>(m.textContent||'').trim()==='not offered')).length;return (g.classList.contains('registry-off')?'1':'0')+'|'+marks+'|'+rows.length})()" 2>&1 | tail -1 | tr -d '"'
}

# toggle_click <exact-aria>: click the pane's group toggle once. Prints 1 or 0.
toggle_click() {
  jsq "(()=>{const b=[...document.querySelectorAll('.tools-list button.registry-toggle')].find(x=>(x.getAttribute('aria-label')||'')==='$1');if(!b){return 0}b.click();return 1})()" 2>&1 | tail -1
}

# --- the files group's own set: the payload's, never a pinned count ---------
# The module owns its tool list, so the fold expectations and the row-count pins
# move with the payload (files.glob/files.grep joined the group once) instead of
# going stale on every registry change.
FILES_NAMES="$(wire_group_tools files | tr ',' ' ')"
[ -n "$FILES_NAMES" ] || die "the payload lists no files module tools - the group has nothing to fold"
FILES_COUNT="$(printf '%s\n' $FILES_NAMES | wc -l | tr -d ' \r')"

# --- pre-flight: the fold this recipe toggles must start clean ---------------
leftover=$(files_fold)
if [ -n "$leftover" ]; then
  step "pre-flight: clearing a leftover files fold ($leftover)"
  clear_files_fold
  [ -z "$(files_fold)" ] || die "pre-flight could not clear the files fold: $(files_fold)"
fi

WIRE_GROUPS="$(wire_groups)"
[ -n "$WIRE_GROUPS" ] || die "the payload named no module with tools - the panel has nothing to pin"
WIRE_GROUP_NAMES="$(printf '%s' "$WIRE_GROUPS" | python3 -c 'import sys;print(",".join(p.split(":")[0] for p in sys.stdin.read().strip().split(",") if p))')"
WIRE_GROUP_COUNT="$(printf '%s' "$WIRE_GROUPS" | python3 -c 'import sys;print(len([p for p in sys.stdin.read().strip().split(",") if p]))')"
step "payload groups: $WIRE_GROUPS"

# --- boot: the SPA as the customer opens it ---------------------------------
open_app
js 'localStorage.clear()' >/dev/null 2>&1
ab reload >/dev/null 2>&1
ab wait --load networkidle >/dev/null 2>&1 || true
sleep 1

# The pane is identified by its CHIP SET plus a rendered width, never by a pane class.
TOOLS_PANE='(()=>{const p=[...document.querySelectorAll(".dock-pane")].find(x=>x.getBoundingClientRect().width>0&&[...x.querySelectorAll(".dock-tab")].some(t=>((t.getAttribute("aria-label")||t.textContent||"").trim())==="Tools"));return p?1:0})()'
if [ "$(jsq "$TOOLS_PANE" 2>&1 | tail -1)" != "1" ]; then
  js 'document.querySelector("[aria-label=\"Toggle right sidebar\"]")?.click()'
  wait_js '(()=>{const p=[...document.querySelectorAll(".dock-pane")].find(x=>x.getBoundingClientRect().width>0&&[...x.querySelectorAll(".dock-tab")].some(t=>((t.getAttribute("aria-label")||t.textContent||"").trim())==="Tools"));return !!p})()' 10 \
    || die "no rendered pane hosts the Tools chip (right sidebar closed and the toggle did not open it)"
fi
js '(()=>{const p=[...document.querySelectorAll(".dock-pane")].find(x=>x.getBoundingClientRect().width>0&&[...x.querySelectorAll(".dock-tab")].some(t=>((t.getAttribute("aria-label")||t.textContent||"").trim())==="Tools"));const t=[...p.querySelectorAll(".dock-tab")].find(e=>((e.getAttribute("aria-label")||e.textContent||"").trim())==="Tools");t.click();return 1})()' >/dev/null 2>&1
wait_js '(()=>{return !!document.querySelector(".tools-list .tool-group")})()' 15 \
  || die "the Tools tab never rendered a module group (wrong lane, or the tools panel failed to mount)"

# --- (a) one header per tool-bearing module, with the live count ------------
assert_eq "$(group_names)" "$WIRE_GROUP_NAMES" \
  "the rendered groups are the payload's tool-bearing modules, in order"
assert_eq "$(group_counts)" "$WIRE_GROUPS" "every header carries its module's live tool count"
# the duplicate-section red shape: a group name rendered twice (the t_7871a56a class)
assert_eq "$(group_names | tr ',' '\n' | sort | uniq -d | tr '\n' ',')" "" "no group renders twice"
step "ok: (a) groups and counts match the payload"

# --- (b) collapsed by default ----------------------------------------------
assert_eq "$(tool_row_count)" "0" "a fresh panel renders NO tool rows (collapsed default)"
assert_eq "$(group_expanded files)" "false" "the files header starts shut"
step "ok: (b) collapsed by default"

# --- (c) the expander opens the payload's rows -----------------------------
assert_eq "$(group_expand files)" "1" "the files group's expander answered"
poll_js "(()=>{const g=[...document.querySelectorAll('.tools-list .tool-group')].find(x=>((x.querySelector('.reg-row-name')||{}).textContent||'').trim()==='files');return !!g&&g.querySelectorAll('.tool-row').length>0&&g.querySelector('.tool-group-expander').getAttribute('aria-expanded')==='true'})()" 10 \
  || die "the files group never rendered its tool rows on click"
assert_eq "$(group_tool_names files)" "$(wire_group_tools files)" \
  "the files rows are the payload's tools, name-sorted module.tool identities"
READ_WANT="$(wire_description files.read)"
assert_eq "$(group_tool_desc files files.read)" "$READ_WANT" \
  "the row carries the LIVE registry description (files.read)"
step "ok: (c) expanded: $(group_tool_names files)"

# --- (d) the module toggle: fan-out, the muted marker, the row stays -------
clicked=$(toggle_click "disable files")
assert_eq "$clicked" "1" "the files header's module toggle answered"
if ! poll_http "$JOURNEY_BASE_URL/disabled" '"files\.read"' 15; then
  step "the fold never took the click (GET /disabled still carries no files.read) - pressing once more"
  toggle_click "disable files" >/dev/null
fi
assert_eq "$(files_fold | tr ' ' '\n' | sort | tr '\n' ' ')" "$(printf '%s\n' $FILES_NAMES | sort | tr '\n' ' ')" \
  "one module click folded every tool the files group owns"
assert_eq "$(wire_offered files.read)" "false" "the payload's offered rule went off for files.read"
wait_js "(()=>{const g=[...document.querySelectorAll('.tools-list .tool-group')].find(x=>((x.querySelector('.reg-row-name')||{}).textContent||'').trim()==='files');return !!g&&g.classList.contains('registry-off')})()" 10 \
  || die "the disabled module's header never dimmed"
assert_eq "$(group_state files)" "1|$FILES_COUNT|$FILES_COUNT" "the rows STAY seated, every one marked not offered"
assert_eq "$(group_expanded files)" "true" "the disabled group stays expanded (no vanish, no reload)"
step "ok: (d) module toggle fanned out; $FILES_COUNT rows marked not offered"

clicked=$(toggle_click "enable files")
assert_eq "$clicked" "1" "the re-enable click landed"
if ! wait_js "(()=>{const g=[...document.querySelectorAll('.tools-list .tool-group')].find(x=>((x.querySelector('.reg-row-name')||{}).textContent||'').trim()==='files');return !!g&&!g.classList.contains('registry-off')})()" 10; then
  step "the enable never reached the header - pressing once more"
  toggle_click "enable files" >/dev/null
  wait_js "(()=>{const g=[...document.querySelectorAll('.tools-list .tool-group')].find(x=>((x.querySelector('.reg-row-name')||{}).textContent||'').trim()==='files');return !!g&&!g.classList.contains('registry-off')})()" 10 \
    || die "one click did not re-enable the files module"
fi
assert_eq "$(files_fold)" "" "the fold cleared on the wire"
assert_eq "$(wire_offered files.read)" "true" "the payload offers files.read again"
assert_eq "$(group_state files)" "0|0|$FILES_COUNT" "no marker survives the re-enable"
step "ok: (d) re-enable cleared the fold and the markers"

# --- (e) search: hide the empty groups, show the matches, count them -------
# a NAME query: exactly one tool carries the token, in exactly one module
ab type 'input[placeholder="Search tools"]' "verdict.request" >/dev/null
poll_js '(()=>{const g=document.querySelectorAll(".tools-list .tool-group");return g.length===1&&((g[0].querySelector(".reg-row-name")||{}).textContent||"").trim()==="verdict"})()' 10 \
  || die "the search never narrowed the list to the verdict group (groups: $(group_names))"
assert_eq "$(group_tool_names verdict)" "verdict.request" "the surviving group shows only the matching row"
assert_eq "$(group_expanded verdict)" "true" "a search opens its survivors (the match is visible)"
MATCH_TEXT="$(jsq '(()=>((document.querySelector(".tools-list .tools-match")||{}).textContent||"").trim())()' 2>&1 | tail -1 | tr -d '"')"
case "$MATCH_TEXT" in
  1*matching*tool*) ;;
  *) die "the search match count is wrong: got [$MATCH_TEXT] want [1 matching tool]" ;;
esac
# a DESCRIPTION query: shell.kill is the only tool naming SIGTERM
jsq '(()=>{const b=document.querySelector(".tools-list .band-search .search-clear");if(!b)return 0;b.click();return 1})()' >/dev/null 2>&1
ab type 'input[placeholder="Search tools"]' "SIGTERM" >/dev/null
poll_js '(()=>{const g=document.querySelectorAll(".tools-list .tool-group");return g.length===1&&((g[0].querySelector(".reg-row-name")||{}).textContent||"").trim()==="terminal"})()' 10 \
  || die "the description search never narrowed the list to the terminal group (groups: $(group_names))"
assert_eq "$(group_tool_names terminal)" "shell.kill" "a description match finds its tool"
# clear through the input's own clear button: the full list returns, and the collapse
# state is the USER's again - the group they opened stays open, the search-opened ones shut
jsq '(()=>{const b=document.querySelector(".tools-list .band-search .search-clear");if(!b)return 0;b.click();return 1})()' >/dev/null 2>&1
poll_js "(()=>document.querySelectorAll('.tools-list .tool-group').length===$WIRE_GROUP_COUNT)()" 10 \
  || die "clearing the search never restored the full group list (groups: $(group_names))"
assert_eq "$(group_expanded files)" "true" "the group the user opened stays open across a search"
assert_eq "$(group_expanded terminal)" "false" "a group the search opened shuts again when it clears"
assert_eq "$(tool_row_count)" "$FILES_COUNT" "only the user-opened group's rows remain after the clear"
step "ok: (e) search hides empty groups, counts matches, clears clean"

# --- (f) the built-ins: present, read-only, toggle-free --------------------
WANT_BUILTINS="$(wire_builtin_names)"
[ -n "$WANT_BUILTINS" ] || die "the payload carries no built-ins - the read-only group has nothing to pin"
BUILTIN_MODULES="$(wire_builtin_module)"
case "$BUILTIN_MODULES" in
  "") die "the payload names no owning module for its built-ins - the read-only group has no header to render" ;;
  *,*) die "the payload names more than one owning module for its built-ins ($BUILTIN_MODULES) - the read-only group carries one header, never a pick" ;;
esac
WANT_BUILTIN_MODULE="$BUILTIN_MODULES"
WAIT_BUILTINS='(()=>{const rows=[...document.querySelectorAll(".builtin-group .tool-row")];return rows.length>0})()'
wait_js "$WAIT_BUILTINS" 10 || die "the built-ins group never rendered"
GOT_BUILTINS="$(jsq '(()=>[...document.querySelectorAll(".builtin-group .tool-row-name")].map(n=>(n.textContent||"").trim()).sort().join(","))()' 2>&1 | tail -1 | tr -d '"')"
assert_eq "$GOT_BUILTINS" "$WANT_BUILTINS" "the built-ins group lists the payload's built-ins"
assert_eq "$(jsq '(()=>((document.querySelector(".builtin-group .builtin-head .reg-row-name")||{}).textContent||"").trim())()' 2>&1 | tail -1 | tr -d '"')" \
  "$WANT_BUILTIN_MODULE" "the read-only group is named for the loop's owning module"
GOT_GET_DESC="$(jsq '(()=>{const r=[...document.querySelectorAll(".builtin-group .tool-row")].find(x=>((x.querySelector(".tool-row-name")||{}).textContent||"").trim()==="toolcalls.get");return r?((r.querySelector(".tool-row-desc")||{}).textContent||"").trim():"NO_ROW"})()' 2>&1 | tail -1 | tr -d '"')"
assert_eq "$GOT_GET_DESC" "$(wire_builtin_description toolcalls.get)" "a built-in row explains itself in the payload's words"
assert_eq "$(jsq 'document.querySelectorAll(".builtin-group button.toggle-pill, .builtin-group .tool-group-expander").length' 2>&1 | tail -1)" \
  "0" "the built-ins group is read-only: no toggle, no expander"
step "ok: (f) built-ins: $(printf '%s' "$GOT_BUILTINS")"

assert_no_console_errors
step "114-tools-groups GREEN"
