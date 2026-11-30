#!/bin/bash
# 122-mcp-create - the MCP tab's create journey (card t_913966fc).
#
# The bug this pins: the MCP band's "+" opened mcp.yaml as an unsaved draft in
# the yaml editor (a text splice), so the panel never showed a form and each
# click stacked comment debris into the file. The contract now:
#
#   a  creator  - the + opens the tab's entry form in create mode (an empty
#                 draft under a free name); the yaml editor does NOT open
#   b  save     - name + command save through POST /mcp/save; the row renders
#                 and the wire carries the entry (hot swap, no restart)
#   c  layout   - the landed mcp.yaml is block style, one entry per line
#
# Journey-session scoped: the server name is a jrn- prefixed throwaway; the
# cleanup trap POSTs /mcp/delete so a red never leaves an entry on the lane.
# Drive-by-aria-label + text (the worker-onboarding law): refs invalidate each
# render snapshot.

. "${JROOT:?run must export JROOT}/lib.sh"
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

# MCP: the throwaway server's name (a bare word: no dots, spaces or slashes).
MCP="jrn-mcp-$(date +%d%b%H%M%S | tr 'A-Z' 'a-z')"

cleanup() {
  curl -s -X POST "$JOURNEY_BASE_URL/mcp/delete" \
    -H 'Content-Type: application/json' \
    -d "{\"name\": \"$MCP\"}" >/dev/null 2>&1 || true
}
trap cleanup EXIT

open_app

# --- open the MCP tab (a pinned right-area dock tab) ---------------------
tabclicked=$(jsq '(()=>{const name=(t)=>((t.getAttribute("aria-label")||"")||t.title||((t.querySelector(".dock-tab-title")||{textContent:""}).textContent)).trim();
 const t=[...document.querySelectorAll(".dock-tab")].find((t)=>name(t).toLowerCase()==="mcp");
 if(!t) return 0; t.click(); return 1})()')
assert_eq "$tabclicked" "1" "mcp tab clicked"
wait_js '(()=>{const b=[...document.querySelectorAll(".mcp-list .band-tool")];return b.some((x)=>x.getAttribute("aria-label")==="add mcp server")})()' 15
step "ok: mcp tab renders (band + add tool)"

# --- a: the creator ------------------------------------------------------
add=$(jsq '(()=>{const b=[...document.querySelectorAll(".mcp-list .band-tool")].find((x)=>x.getAttribute("aria-label")==="add mcp server");if(!b) return 0;b.click();return 1})()')
assert_eq "$add" "1" "add mcp server tool clicked"
wait_js '(()=>{const e=document.querySelector(".mcp-list .mcp-editor");return !!e && (e.innerText||"").toLowerCase().includes("add mcp server")})()' 10
step "ok: the + opened the create form"

# the yaml editor is NOT the create path: no config document rendered
opened_yaml=$(jsq '(()=>document.querySelector(".config-document") ? 1 : 0)()')
assert_eq "$opened_yaml" "0" "the + never opens the mcp.yaml editor"

# fill name / command (v-model rides real input events)
setfield() {
  local label="$1" value="$2"
  jsq "(()=>{const lab=[...document.querySelectorAll('.mcp-list .mcp-editor-field')].find((l)=>((l.querySelector('span')||{textContent:''}).textContent.trim())==='$label');if(!lab) return 0;const inp=lab.querySelector('input')||lab.querySelector('textarea');if(!inp) return 0;const proto=inp.tagName==='TEXTAREA'?HTMLTextAreaElement.prototype:HTMLInputElement.prototype;const set=Object.getOwnPropertyDescriptor(proto,'value').set;set.call(inp,'$value');inp.dispatchEvent(new Event('input',{bubbles:true}));return 1})()"
}
assert_eq "$(setfield name "$MCP")" "1" "name field filled"
assert_eq "$(setfield command 'jrn-nonexistent-binary')" "1" "command field filled"

# --- b: the save ---------------------------------------------------------
save=$(jsq '(()=>{const b=[...document.querySelectorAll(".mcp-list .mcp-editor-save")].find((x)=>(x.textContent||"").trim()==="add server");if(!b) return 0;b.click();return 1})()')
assert_eq "$save" "1" "add server clicked"
wait_js "(()=>{const c=document.querySelector('.mcp-list');return !!c && (c.innerText||'').includes('$MCP')})()" 15
step "ok: saved row renders ($MCP)"

wire=$(curl -s "$JOURNEY_BASE_URL/mcp/servers")
grep -q "\"name\":\"$MCP\"" <<<"$wire" || die "GET /mcp/servers lost the created entry"
step "ok: the created entry rides the wire (hot swap, no restart)"

# --- c: the canonical layout --------------------------------------------
doc=$(curl -s "$JOURNEY_BASE_URL/mcp/yaml")
layout=$(printf '%s' "$doc" | python3 -c '
import json, sys
body = json.load(sys.stdin)
text = body.get("text", "")
name = sys.argv[1]
block = ("- name: " + name) in text
flow = ("{" in text) or ("[" in text)
print("1" if block and not flow else 0)' "$MCP")
assert_eq "$layout" "1" "the landed mcp.yaml is block style, one entry per line"

assert_no_console_errors
step "JOURNEY GREEN: MCP tab creates through the form, never the yaml editor"
