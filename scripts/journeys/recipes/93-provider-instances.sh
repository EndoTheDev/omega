#!/bin/bash
# 93-provider-instances - the named provider instances journey (card
# t_7dcd4280): the settings pane's providers list editor renders the
# instance rows, an added row survives save + pane reload (the config
# round trip), the row leaves again through remove + save - and a
# session pinned to a removed instance name strands LOUD: its next
# send answers 400 "not configured", never a silent fallback to the
# default. No model needed: both stranded sends die at instance
# resolution, before any provider I/O.
#
# THE FOUR-FIELD ROW (0.19.3): every row is name, type, host, api key.
#   - the HOST is free text: no scheme forced, no validation wall - the
#     operator decides what the row names, and the value lands verbatim.
#   - the api KEY is write-only through the mask protocol: the wire
#     carries "****" for a stored secret, a typed value overwrites it,
#     an EMPTY cell keeps it (the server's keep path), and the pane
#     renders only the mask - the plain key never reads back. The one
#     refusal left is a mask on a brand-new name with no dropped keyed
#     row to inherit from (a rename's source must be unambiguous).
# The journey proves both faces: the wire protocol over PUT /settings,
# and the pane's cells (live, no config.yaml door) typing a key and a
# free-text host, saving, reloading, and reading the mask back. Every
# mutation lands on the row this recipe ADDS and then removes - a real
# lane's providers are never overwritten.
#
# Wire truth: GET /settings (the provider.instances knob value) is
# the config truth, GET /sessions (the row's provider field) is the
# pin truth. The pane is presentation truth.
#
# Selector law: every data-instance probe compares through
# getAttribute in a BACKSLASH-FREE expression - the old
# [data-instance=\"name\"] shape is a CSS value with literal quote
# characters under agent-browser 0.26.0 (the winbtw shim passes the
# eval raw) while CI's 0.41.x unescapes once, so the quoted-attr
# form reds on one CLI and greens on the other (the CLI split,
# proven live on this recipe). A backslash-free expr is a fixed
# point of any unescape pass - it agrees on every CLI.
#
# SAVE ROW law (nightly 43586645271, red on the 0.17.2 shipped tree):
# the pane's dirty signal is the ROW - `.settings-save-row` mounts only
# while the diff is non-empty. A bare `document.querySelector
# (".settings-save")` is NOT that signal any more: card t_a82d39c8 gave
# the settings band an edit-as-yaml <dialog> whose own save button
# carries the same class and is always parsed into the DOM (a closed
# dialog still matches a selector), so the old "the save row cleared"
# poll could never be true and the journey reded on a working save.
# Every dirty probe below reads `.settings-save-row`; every click
# targets `.settings-save-row .settings-save`.
#
# Lane note: the strand section pins a NEVER-configured instance name
# - it works on every lane (with or without a pre-existing providers:
# section), because the resolver answers not-found for any name the
# config does not carry. The settings edits are restored by the EXIT
# trap; the stranded seed session is deleted by the lib cleanup trap
# (overridden here to chain both).
. "${JROOT:?run must export JROOT}/lib.sh"

SIDTAG=$(date +%H%M%S)
ITAG=$(date +%d%b%H%M%S | tr 'A-Z' 'a-z')
PROV_NAME="jrn-inst-$ITAG"       # the instance the editor adds + removes
GHOST_NAME="jrn-ghost-$ITAG"     # the never-configured name the strand pins
NEWROW_NAME="jrn-new-$ITAG"      # the masked-probe row the wire pins add + drop
PLAIN_KEY="jrn-key-$ITAG"        # a plain key the pane/types write
MASK="****"                      # the wire's secret marker
# free-text hosts: no scheme, no port convention - the point is that
# nothing normalizes or refuses them
PROV_HOST="jrn-endpoint-$ITAG:9999"
HOST_PIN="jrn-pin-$ITAG/no-scheme/v1"
HOST_UI="jrn-ui-$ITAG:11434/v2"

# state this recipe owns on the lane: the original provider.instances
# list (restored by the trap) and the seed session (deleted by the trap).
INST_BEFORE_FILE="$JOURNEY_WORKTMP/omega-93-inst-before.json"
PIN_BODY="$JOURNEY_WORKTMP/omega-93-pin-body"

cleanup() {
  restore_providers || true
  cleanup_journey_sessions || true
}
trap cleanup EXIT

# restore_providers: PUT the original provider.instances list back.
# Empty snapshot = the lane carried none: an empty list replaces the
# map with nothing (the same wire the pane's save fires). Keyed lane
# rows ride masked in the snapshot - the mask keeps their secrets.
restore_providers() {
  [ -f "$INST_BEFORE_FILE" ] || return 0
  curl -s -X PUT "${JOURNEY_BASE_URL}/settings" \
    -H 'Content-Type: application/json' \
    -d "{\"values\": {\"provider.instances\": $(cat "$INST_BEFORE_FILE")}}" >/dev/null
  step "cleanup: provider.instances restored"
}

# deq: ab eval prints JS strings JSON-quoted - unquote before a shell
# comparator (the house dequote, cf 30-retry's sed, 83's deq).
deq() { sed -e 's/^"//' -e 's/"$//' -e 's/\\"/"/g'; }

# read_instances: the provider.instances knob value (JSON). python -
# stdout reconfigure(newline="\n") because windows translates \n to
# \r\n and the shell comparator must not eat a trailing \r; unknown
# pythons that lack reconfigure keep their plain print.
read_instances() {
  curl -s "$JOURNEY_BASE_URL/settings" | python3 -c '
import sys, json
try:
    sys.stdout.reconfigure(newline="\n")
except Exception:
    pass
doc = json.load(sys.stdin)
out = []
for g in doc.get("groups", []):
    for k in g.get("knobs", []):
        if k.get("key") == "provider.instances":
            out = k.get("value") or []
print(json.dumps(out))
'
}

# inst_has: the wire carries a row for the given name
inst_has() {
  read_instances | python3 -c '
import sys, json
try:
    sys.stdout.reconfigure(newline="\n")
except Exception:
    pass
names = [r.get("name", "") for r in json.load(sys.stdin)]
print("has" if sys.argv[1] in names else "no")
' "$1"
}

# wire_row_field <name> <field>: one field of the named wire row
wire_row_field() {
  read_instances | python3 -c '
import sys, json
try:
    sys.stdout.reconfigure(newline="\n")
except Exception:
    pass
for r in json.load(sys.stdin):
    if r.get("name") == sys.argv[1]:
        print(r.get(sys.argv[2], "") or "")
        break
' "$1" "$2"
}

# pin_new_list <name> <key>: the wire list + one NEW row carrying a
# plain key - the shape the pane writes for a fresh row with a key.
pin_new_list() {
  read_instances | python3 -c '
import sys, json
try:
    sys.stdout.reconfigure(newline="\n")
except Exception:
    pass
rows = json.load(sys.stdin)
rows.append({"name": sys.argv[1], "type": "openai", "host": "", "api_key": sys.argv[2]})
print(json.dumps(rows))
' "$1" "$2"
}

# pin_key_list <name> <key>: the wire list with the named row's
# api_key replaced - a plain write, or "" = the empty cell.
pin_key_list() {
  read_instances | python3 -c '
import sys, json
try:
    sys.stdout.reconfigure(newline="\n")
except Exception:
    pass
rows = json.load(sys.stdin)
hit = False
for r in rows:
    if r.get("name") == sys.argv[1]:
        r["api_key"] = sys.argv[2]
        hit = True
if not hit:
    sys.exit(1)
print(json.dumps(rows))
' "$1" "$2"
}

# pin_host_list <name> <host>: the wire list with the named row's host
# replaced - any text is a legal host now.
pin_host_list() {
  read_instances | python3 -c '
import sys, json
try:
    sys.stdout.reconfigure(newline="\n")
except Exception:
    pass
rows = json.load(sys.stdin)
hit = False
for r in rows:
    if r.get("name") == sys.argv[1]:
        r["host"] = sys.argv[2]
        hit = True
if not hit:
    sys.exit(1)
print(json.dumps(rows))
' "$1" "$2"
}

# pin_mask_list <name>: the wire list + a brand-new row carrying the
# mask - nothing is dropped, so the mask has no secret to inherit.
pin_mask_list() {
  read_instances | python3 -c '
import sys, json
try:
    sys.stdout.reconfigure(newline="\n")
except Exception:
    pass
rows = json.load(sys.stdin)
rows.append({"name": sys.argv[1], "type": "openai", "host": "", "api_key": "****"})
print(json.dumps(rows))
' "$1"
}

# put_instances <json>: PUT the list over the settings API; prints the
# HTTP status, the body lands in $PIN_BODY (a refused apply answers
# 400 + the raw error text).
put_instances() {
  curl -s -o "$PIN_BODY" -w '%{http_code}' -X PUT "${JOURNEY_BASE_URL}/settings" \
    -H 'Content-Type: application/json' \
    -d "{\"values\": {\"provider.instances\": $1}}"
}

# put_ok <label> <json>: the PUT must answer 200 - the field is the
# pane's to write now.
put_ok() {
  code=$(put_instances "$2")
  if [ "$code" != "200" ]; then
    die "$1: expected 200, got $code: $(cat "$PIN_BODY")"
  fi
  step "ok: $1 accepted"
}

# door_refused <label> <json>: the one refusal left - a mask with no
# stored secret behind it (a fresh name, nothing dropped).
door_refused() {
  assert_eq "$(put_instances "$2")" "400" "$1: the settings PUT refuses (400)"
  case "$(cat "$PIN_BODY")" in
    *"masked"*) step "ok: $1 answers the no-secret-to-inherit refusal" ;;
    *) die "$1 does not name the mask refusal: $(cat "$PIN_BODY")" ;;
  esac
}

# row_field: one field of the /sessions row (the 83 shape: provider is
# the pin the wire wrote).
row_field() {
  curl -s "$JOURNEY_BASE_URL/sessions" | python3 -c '
import sys, json
try:
    sys.stdout.reconfigure(newline="\n")
except Exception:
    pass
rows = json.load(sys.stdin)
for r in rows:
    if r["id"] == sys.argv[1]:
        print(r.get(sys.argv[2], "") or "")
        break
' "$1" "$2"
}

# fill_row <arilabel> <text>: fill the LAST row's input carrying the
# aria-label. Vue rides the input event; value alone does nothing.
fill_row() {
  jsq "(()=>{const rows=[...document.querySelectorAll('.providers-editor .provider-row')];const r=rows[rows.length-1];if(!r) return false;const i=[...r.querySelectorAll('input')].find(x=>(x.getAttribute('aria-label')||'')===\"$1\");if(!i) return false;i.value=\"$2\";i.dispatchEvent(new Event('input',{bubbles:true}));return true;})()" >/dev/null 2>&1
}

# row_present_js <name>: a boolean probe - the named row is rendered.
row_present_js() {
  printf '%s' '(()=>{return [...document.querySelectorAll(".providers-editor .provider-row")].some(x=>x.getAttribute("data-instance")==="'$1'")})()'
}

# row_named_input_js <name> <selector>: the named row's input value
# ("" when the row or its input is missing).
row_named_input_js() {
  printf '%s' '(()=>{const r=[...document.querySelectorAll(".providers-editor .provider-row")].find(x=>x.getAttribute("data-instance")==="'$1'");if(!r) return "";const i=r.querySelector("'$2'");return i?i.value:"";})()'
}

# fill_named <name> <selector> <text>: dispatch an input event into the
# NAMED row's cell (the pane's own @input handler takes it).
fill_named() {
  jsq '(()=>{const r=[...document.querySelectorAll(".providers-editor .provider-row")].find(x=>x.getAttribute("data-instance")==="'$1'");if(!r) return false;const i=r.querySelector("'$2'");if(!i) return false;i.value="'$3'";i.dispatchEvent(new Event("input",{bubbles:true}));return true;})()' >/dev/null 2>&1
}

# row_cell_live_js <name> <selector>: the named row's cell is ENABLED
# (the pane's four fields are all live - no config.yaml door).
row_cell_live_js() {
  printf '%s' '(()=>{const r=[...document.querySelectorAll(".providers-editor .provider-row")].find(x=>x.getAttribute("data-instance")==="'$1'");if(!r) return false;const i=r.querySelector("'$2'");return !!i && !i.disabled && !i.readOnly;})()'
}

# save_pane: click the save row's save button and wait for the diff to
# land (the row unmounts); a save ERROR keeps it - report the message.
save_pane() {
  if ! wait_js '!!document.querySelector(".settings-save-row")' 8; then
    die "save row never appeared after the edit (nothing marked dirty)"
  fi
  jsq '(()=>{const b=document.querySelector(".settings-save-row .settings-save");if(!b) return 0;b.click();return 1})()' >/dev/null 2>&1
  if ! poll_js '!document.querySelector(".settings-save-row")' 20; then
    err=$(jsq '(document.querySelector(".settings-error")||{}).textContent||""' 2>&1 | tail -1 | deq)
    die "the save never cleared the save row (error: $err)"
  fi
}

# remove_row <name>: click the named row's remove control.
remove_row() {
  jsq '(()=>{const r=[...document.querySelectorAll(".providers-editor .provider-row")].find(x=>x.getAttribute("data-instance")==="'$1'");if(!r) return false;const b=r.querySelector(".provider-remove");if(!b) return false;b.click();return true})()' >/dev/null 2>&1
}

open_settings() {
  open_app
  # card t_00e4a784: settings opens from the MENUBAR gear as an on-demand
  # main tab (the pinned inspector chip is gone). Poll the button, then
  # click it - a re-click focuses the live tab, never a duplicate.
  GEAR='(()=>{const b=document.querySelector("header.menubar button[aria-label=\"Open settings\"]");if(!b) return false;b.click();return true})()'
  if ! poll_js "$GEAR" 10; then
    die "settings menubar gear never rendered"
  fi
  # the settings column lands on omega's groups and one row Modules; that page lists
  # every module, provider among them, and its row opens the provider page, which
  # renders the instances editor as its options.
  if ! poll_js "(()=>{const m=document.querySelector('.settings-nav-modules');if(!m) return false;m.click();return true})()" 10; then
    die "the Modules row never rendered in the settings column"
  fi
  if ! wait_js "(()=>{const r=document.querySelector('.settings-modules-category .extension-row[data-module=\"provider\"]');const b=r&&r.querySelector('.extension-name');if(!b) return false;b.click();return true})()" 10; then
    die "the provider module row never rendered on the Modules page"
  fi
  wait_js '!!document.querySelector(".providers-editor .provider-add")' 15 \
    || die "providers editor never rendered after opening"
}

# --- 0. snapshot the lane's instances (the restore anchor) ----------
open_settings
INST_BEFORE=$(read_instances)
printf '%s' "$INST_BEFORE" > "$INST_BEFORE_FILE"
step "ok: provider.instances snapshot taken"
step "ok: provider instances editor renders"
assert_eq "$(jsq '!!document.querySelector(".providers-editor .provider-add")' 2>&1 | tail -1 | deq)" "true" \
  "providers editor renders with its add control"

# a lane may carry pre-existing rows; the editor must render each one
# (the pane is presentation truth for whatever the config carries)
have_rows=$(jsq 'document.querySelectorAll(".providers-editor .provider-row").length' 2>&1 | tail -1 | deq)
wire_rows=$(read_instances | python3 -c '
import sys, json
try:
    sys.stdout.reconfigure(newline="\n")
except Exception:
    pass
print(len(json.load(sys.stdin)))
')
assert_eq "$have_rows" "$wire_rows" "editor row count matches the wire provider.instances"

# --- 1. add a row, save, reload: the four fields persist -------------
jsq '(()=>{const b=document.querySelector(".providers-editor .provider-add"); if(!b) return false; b.click(); return true})()' >/dev/null 2>&1
if ! wait_js '(()=>{const rows=[...document.querySelectorAll(".providers-editor .provider-row")]; return rows.length > '"$wire_rows"' && rows[rows.length-1].querySelector(".provider-remove") !== null;})()' 10 \
  ; then
  die "add instance never appended a row"
fi
step "ok: add instance appended a row"

# fill the NEW row (last): name is the instance id (the id law:
# lowercase alnum/-/_, no 'default'), type stays the row default
# (openai), and the two credential cells are the OPERATOR's: a host
# with no scheme at all, and a plain key the pane must never read back.
fill_row "instance $((wire_rows + 1)) name" "$PROV_NAME"
fill_row "instance $((wire_rows + 1)) host" "$PROV_HOST"
fill_row "instance $((wire_rows + 1)) api key" "$PLAIN_KEY"
save_pane
step "ok: new instance $PROV_NAME saved with its host and key"

assert_eq "$(inst_has "$PROV_NAME")" "has" "saved instance is on the wire (provider.instances)"
assert_eq "$(wire_row_field "$PROV_NAME" host)" "$PROV_HOST" \
  "the free-text host landed VERBATIM (no scheme forced, no normalization)"
assert_eq "$(wire_row_field "$PROV_NAME" api_key)" "$MASK" \
  "the wire carries only the mask for the saved key"

# pane reload: the editor re-renders the saved row (config round trip)
open_settings
if ! poll_js "$(row_present_js "$PROV_NAME")" 10; then
  die "the added instance never re-rendered after a pane reload (did not persist)"
fi
step "ok: the added instance re-renders after a pane reload (persists)"
assert_eq "$(jsq "$(row_named_input_js "$PROV_NAME" "input[aria-label$=host]")" 2>&1 | tail -1 | deq)" "$PROV_HOST" \
  "the host cell reads the stored host back as written"
assert_eq "$(jsq "$(row_named_input_js "$PROV_NAME" "input[type=password]")" 2>&1 | tail -1 | deq)" "$MASK" \
  "the key cell renders ONLY the mask - the stored key never comes back"

# --- 1b. the mask protocol on the wire -------------------------------
# A stored key is write-only: "" and the mask both KEEP it, a plain
# value OVERWRITES it, and nothing is refused but a mask with no
# stored secret behind it. Every pin runs on the recipe's OWN row.
WIRE_AT_PINS=$(read_instances)

put_ok "a plain key on a NEW row" "$(pin_new_list "$NEWROW_NAME" "$PLAIN_KEY")"
assert_eq "$(wire_row_field "$NEWROW_NAME" api_key)" "$MASK" \
  "a new row's plain key lands as the mask on the wire"
put_ok "dropping the probe row" "$WIRE_AT_PINS"

put_ok "an EMPTY key cell on the stored row" "$(pin_key_list "$PROV_NAME" "")"
assert_eq "$(wire_row_field "$PROV_NAME" api_key)" "$MASK" \
  "an empty cell KEEPS the stored secret (the wire still masks)"
put_ok "a masked key on the stored row" "$(pin_key_list "$PROV_NAME" "$MASK")"
assert_eq "$(wire_row_field "$PROV_NAME" api_key)" "$MASK" \
  "the mask keeps the stored secret"
put_ok "a typed key on the stored row" "$(pin_key_list "$PROV_NAME" "$PLAIN_KEY-2")"
assert_eq "$(wire_row_field "$PROV_NAME" api_key)" "$MASK" \
  "a typed key overwrites the secret and still renders masked"

put_ok "a free-text host on the stored row" "$(pin_host_list "$PROV_NAME" "$HOST_PIN")"
assert_eq "$(wire_row_field "$PROV_NAME" host)" "$HOST_PIN" \
  "any host text lands verbatim - no validation wall"
put_ok "restoring the wire snapshot" "$WIRE_AT_PINS"
assert_eq "$(read_instances)" "$WIRE_AT_PINS" "the pin round trip restored the wire"

door_refused "a masked key on a brand-new name (nothing dropped)" "$(pin_mask_list "$NEWROW_NAME")"
assert_eq "$(read_instances)" "$WIRE_AT_PINS" "the refused PUT changed nothing (wire unchanged)"
step "ok: the mask protocol holds on the wire"

# --- 1c. the pane's cells are LIVE: a typed key + host reach the wire -
# The four fields are the operator's: no cell is disabled, no cell
# names a config.yaml door, typing marks the pane dirty, and the save
# carries the key (which comes back masked, never plain) and the host.
if ! poll_js "$(row_present_js "$PROV_NAME")" 8; then
  die "the saved instance row never rendered (pane write pin)"
fi
assert_eq "$(jsq "$(row_cell_live_js "$PROV_NAME" "input[type=password]")" 2>&1 | tail -1 | deq)" "true" \
  "the api key cell is LIVE (a typed value overwrites)"
assert_eq "$(jsq "$(row_cell_live_js "$PROV_NAME" "input[aria-label$=host]")" 2>&1 | tail -1 | deq)" "true" \
  "the host cell is LIVE (free text)"
assert_eq "$(jsq '!!document.querySelector(".providers-editor .provider-door")' 2>&1 | tail -1 | deq)" "false" \
  "no cell names a config.yaml door"
assert_eq "$(jsq '!!document.querySelector(".settings-save-row")' 2>&1 | tail -1 | deq)" "false" \
  "the pane starts the write pin clean (no dirty save row)"

fill_named "$PROV_NAME" "input[type=password]" "$PLAIN_KEY-3"
fill_named "$PROV_NAME" "input[aria-label$=host]" "$HOST_UI"
save_pane
step "ok: a key and a host typed into the pane saved"

assert_eq "$(wire_row_field "$PROV_NAME" api_key)" "$MASK" \
  "the pane's typed key reached the wire as the mask"
assert_eq "$(wire_row_field "$PROV_NAME" host)" "$HOST_UI" \
  "the pane's typed host reached the wire verbatim"

# reload: the key input renders the MASK (never the plain key), the
# host renders what was typed
open_settings
if ! poll_js "$(row_present_js "$PROV_NAME")" 10; then
  die "the instance row never re-rendered after the pane write"
fi
assert_eq "$(jsq "$(row_named_input_js "$PROV_NAME" "input[type=password]")" 2>&1 | tail -1 | deq)" "$MASK" \
  "the saved key renders masked after a reload (write-only holds)"
assert_eq "$(jsq "$(row_named_input_js "$PROV_NAME" "input[aria-label$=host]")" 2>&1 | tail -1 | deq)" "$HOST_UI" \
  "the saved host renders as typed"

# --- 2. remove the row, save: the instance leaves --------------------
remove_row "$PROV_NAME"
if ! wait_js "!($(row_present_js "$PROV_NAME"))" 8; then
  die "remove never dropped the row"
fi
save_pane
step "ok: instance $PROV_NAME removed + saved"

assert_eq "$(inst_has "$PROV_NAME")" "no" "removed instance is off the wire (provider.instances)"

# --- 3. the strand: pin a session to a name the config never had -----
# (the part-1 law exercised on the wire: a send naming an unknown
# instance writes the pin (wire wins and sticks) and fails LOUDLY;
# every later send without the field lifts the dead pin off the row
# and fails LOUDLY again - the default never picks the work up.)
JRN_ID=$(new_journey_session "prov-strand-$SIDTAG" | tail -1)
label_journey_session "$JRN_ID" "(journey) prov-strand $SIDTAG"

body_file="$JOURNEY_WORKTMP/omega-93-strand-body"
code1=$(curl -s -o "$body_file" -w '%{http_code}' -X POST "$JOURNEY_BASE_URL/chat" \
  -H 'Content-Type: application/json' \
  -d "{\"session_id\": \"$JRN_ID\", \"messages\": [{\"role\": \"user\", \"content\": \"jrn strand 1\"}], \"provider\": \"$GHOST_NAME\"}")
assert_eq "$code1" "400" "send naming an unknown instance fails loudly (400)"
case "$(cat "$body_file")" in
  *"not configured"*) step "ok: 400 carries the not-configured message" ;;
  *) die "400 body does not name the loud failure: $(cat "$body_file")" ;;
esac

pin=$(row_field "$JRN_ID" provider)
assert_eq "$pin" "$GHOST_NAME" "the wire name stuck on the session pin"

# NO provider field now: the session's dead pin must surface as the
# same loud 400 - never a silent fallback to the default instance.
code2=$(curl -s -o "$body_file" -w '%{http_code}' -X POST "$JOURNEY_BASE_URL/chat" \
  -H 'Content-Type: application/json' \
  -d "{\"session_id\": \"$JRN_ID\", \"messages\": [{\"role\": \"user\", \"content\": \"jrn strand 2\"}]}")
assert_eq "$code2" "400" "a send after removal strands on the session pin (400, not a silent default)"
case "$(cat "$body_file")" in
  *"not configured"*) step "ok: stranded send 400s with the not-configured message" ;;
  *) die "stranded send body does not name the loud failure: $(cat "$body_file")" ;;
esac

assert_no_console_errors
step "journey green"
