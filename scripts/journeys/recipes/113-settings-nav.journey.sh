#!/bin/bash
# 113-settings-nav - the settings page end state: the short left column and the right side.
#
# The settings page is a short column (search, the four groups of omega, one row Modules)
# and the picked group, module or page on the right. The witness:
#
#   column    - the search heads the column; OMEGA holds the four groups Updates, Data,
#               Safety, System; one row Modules opens the modules page. No module stands
#               in the column.
#   group     - a click on a group shows its pages with their counts; the page closes
#               with how many of its rows show, the technical toggle and the config file
#               link; a click on a page opens the page's rows as they exist today.
#   modules   - the Modules row opens the page of every module GET /modules reports,
#               each name once, in the server's order (always-on on top, each part
#               alphabetical), each row with its description and its switch or its
#               always-on chip.
#   module    - a click on a module on that page shows its name and description, whether
#               it is on, where it lives in daily use, and its options; a module with no
#               option says so in one line; an always-on module shows its chip.
#   search    - typing in the column search lists the matching settings with their
#               place; a click opens the page that holds the setting.
#   tech      - Technical info sits at the top, off by default and remembered; off hides
#               the Modules page's tools/commands lines, on shows them as today; the
#               always-on chip never depends on it.
#   memory    - the last pick is remembered and a reload reopens it.
#   narrow    - the column is a drawer over the right side; a pick closes it.
#   dockmenu  - a module panel's tab menu carries one "Settings" row that opens the
#               settings page with that module picked.
#
# No seeding, no model: the lane's own home is enough. Residue-free.
. "${JROOT:?run must export JROOT}/lib.sh"

plain() { tr -d '"'; }
col_rows() { jsq '(()=>{return [...document.querySelectorAll(".settings-nav-cat")].map(e=>e.getAttribute("data-group")||e.getAttribute("data-page")||"").join(",")})()' 2>&1 | plain; }
module_rows() { jsq '(()=>{return [...document.querySelectorAll(".settings-modules-category .extension-row")].map(e=>e.getAttribute("data-module")).join(",")})()' 2>&1 | plain; }
module_toggle_rows() { jsq '(()=>{return [...document.querySelectorAll(".settings-modules-category .extension-row")].filter(e=>e.querySelector(".module-toggle")).map(e=>e.getAttribute("data-module")).join(",")})()' 2>&1 | plain; }
module_chip_rows() { jsq '(()=>{return [...document.querySelectorAll(".settings-modules-category .extension-row")].filter(e=>e.querySelector(".module-alwayson")).map(e=>e.getAttribute("data-module")).join(",")})()' 2>&1 | plain; }
click_group() { jsq "(()=>{const b=document.querySelector('.settings-nav-group[data-group=\\\"$1\\\"]');if(!b) return 0;b.click();return 1})()" 2>&1 | plain; }
click_page() { jsq "(()=>{const b=document.querySelector('.settings-page-row[data-page=\\\"$1\\\"]');if(!b) return 0;b.click();return 1})()" 2>&1 | plain; }
click_modules() { jsq '(()=>{const b=document.querySelector(".settings-nav-modules");if(!b) return 0;b.click();return 1})()' 2>&1 | plain; }
click_module() { jsq "(()=>{const r=document.querySelector('.settings-modules-category .extension-row[data-module=\\\"$1\\\"]');const b=r&&r.querySelector('.extension-name');if(!b) return 0;b.click();return 1})()" 2>&1 | plain; }
open_modules_page() {
  assert_eq "$(click_modules)" "1" "the Modules row is clickable"
  if ! poll_js '(()=>{const s=document.querySelector(".settings-modules-category");return !!s&&s.querySelectorAll(".extension-row").length>0})()' 15; then
    die "the Modules row did not open the modules page"
  fi
}
open_module() {
  open_modules_page
  assert_eq "$(click_module "$1")" "1" "the module row $1 is clickable"
  if ! poll_js "(()=>{const m=document.querySelector('.settings-module-page');return !!m&&m.getAttribute('data-module')==='$1'})()" 15; then
    die "the module row $1 did not open its page"
  fi
}
pane_ids() { jsq '(()=>{return [...document.querySelectorAll(".settings-category")].map(e=>e.getAttribute("data-category")).join(",")})()' 2>&1 | plain; }
pane_rows() { jsq '(()=>{return document.querySelectorAll(".settings-body .setting-row,.settings-body .setting-item").length})()' 2>&1 | plain; }
url_section() { jsq '(()=>{return new URL(window.location.href).searchParams.get("settings")||""})()' 2>&1 | plain; }
stored_pick() { jsq '(()=>{return localStorage.getItem("omega.settings-category")||""})()' 2>&1 | plain; }
tech_on() { jsq '(()=>{const b=document.querySelector(".settings-tech-toggle");return b&&b.classList.contains("on")?1:0})()' 2>&1 | plain; }
click_tech() { jsq '(()=>{const b=document.querySelector(".settings-tech-toggle");if(!b) return 0;b.click();return 1})()' 2>&1 | plain; }
right_click_chip() {
  local label=$1 box
  box=$(jsq "(() => {const t=[...document.querySelectorAll('.dock-tab')].find(e=>((e.getAttribute('title')||e.getAttribute('aria-label')||'').trim()==='$label')); if(!t) return ''; const r=t.getBoundingClientRect(); return Math.round(r.x+r.width/2)+' '+Math.round(r.y+r.height/2);})()" 2>&1 | plain)
  [ -n "$box" ] || die "no dock chip named $label"
  ab mouse move $box >/dev/null 2>&1
  sleep 0.15   # recipe-lint: allow fixed-sleep - input pacing: the real pointer
               # pipeline coalesces a move and a press that land in one task
  ab mouse down right >/dev/null 2>&1
  ab mouse up right >/dev/null 2>&1
}
menu_rows() { jsq '[...document.querySelectorAll(".context-menu-item .context-menu-label")].map(e=>e.textContent.trim()).join("|")' 2>&1 | plain; }
click_menu_row() {
  local label=$1 box
  box=$(jsq "(() => {const b=[...document.querySelectorAll('.context-menu-item')].find(x=>(x.textContent||'').trim().startsWith('$label')); if(!b) return ''; const r=b.getBoundingClientRect(); return Math.round(r.x+r.width/2)+' '+Math.round(r.y+r.height/2);})()" 2>&1 | plain)
  [ -n "$box" ] || die "no menu row named $label"
  ab mouse move $box >/dev/null 2>&1
  sleep 0.15   # recipe-lint: allow fixed-sleep - input pacing: move and press pacing
  ab mouse down >/dev/null 2>&1
  ab mouse up >/dev/null 2>&1
}

open_app
ab set viewport 1280 800 >/dev/null 2>&1
ab wait --load networkidle >/dev/null 2>&1 || true

# a virgin client: no remembered pick, no remembered technical switch
js 'localStorage.removeItem("omega.settings-category"); localStorage.removeItem("omega.settings-technical")' >/dev/null 2>&1
ab reload >/dev/null 2>&1
ab wait --load networkidle >/dev/null 2>&1 || true

GEAR='(()=>{const b=document.querySelector("header.menubar button[aria-label=\"Open settings\"]");if(!b) return false;b.click();return true})()'
if ! poll_js "$GEAR" 15; then
  die "settings menubar gear never rendered"
fi
if ! poll_js '(()=>{return !!document.querySelector(".settings-nav")&&!!document.querySelector(".settings-body")})()' 15; then
  die "the settings column and right side never rendered"
fi
step "ok: Settings opened on the column pane"

# --- the column: search, OMEGA with four groups, one row Modules ------------------
if ! wait_js '(()=>{const s=[...document.querySelectorAll(".settings-nav-heading")].map(e=>e.textContent.trim().split(/\s+/)[0]);const g=[...document.querySelectorAll(".settings-nav-group")].map(e=>e.getAttribute("data-group"));const rows=document.querySelectorAll(".settings-nav .settings-nav-cat");const m=document.querySelector(".settings-nav-modules");return s.includes("OMEGA")&&!s.includes("MODULES")&&g.join(",")==="updates,data,safety,system"&&rows.length===5&&!!m})()' 15; then
  die "the column is not the short page (headings: $(jsq '[...document.querySelectorAll(".settings-nav-heading")].map(e=>e.textContent.trim()).join("|")' 2>&1 | plain), rows: $(col_rows))"
fi
step "ok: the column reads OMEGA [updates,data,safety,system] then the one row Modules"
assert_eq "$(jsq '(()=>{const rows=[...document.querySelectorAll(".settings-nav .settings-nav-cat")];return rows.map(e=>{return (e.querySelector(".settings-nav-label")||{textContent:""}).textContent.trim()}).join(",")})()' 2>&1 | plain)" "Updates,Data,Safety,System,Modules" "the five column rows are the four groups and Modules"
named=$(jsq '(()=>{return document.querySelectorAll(".settings-nav .settings-nav-module, .settings-nav [data-module]").length})()' 2>&1 | plain)
assert_eq "$named" "0" "no module stands in the column"

assert_eq "$(jsq '(()=>{const n=document.querySelector(".settings-nav-search");const s=document.querySelector(".settings-nav");return (n&&s&&n.contains(document.querySelector(".settings-nav-search input")))?1:0})()' 2>&1 | plain)" "1" "the search heads the left column"
if ! wait_js '!!document.querySelector(".settings-landing")' 10; then
  die "a fresh pane did not open on the landing"
fi

# --- the Modules page: every module GET /modules reports, in the server order -----
open_modules_page
wire=$(curl -s "$JOURNEY_BASE_URL/modules" | python3 -c 'import json,sys; d=json.load(sys.stdin); print(",".join(m.get("name","") for m in d.get("modules") or []))')
[ -n "$wire" ] || die "GET /modules answered no modules"
if ! poll_js "(()=>{const w='$wire'.split(',');const r=[...document.querySelectorAll('.settings-modules-category .extension-row')].map(e=>e.getAttribute('data-module'));return r.length===w.length&&r.every((x,i)=>x===w[i])})()" 15; then
  die "the Modules page rows are not the registry list in GET /modules order (wire $wire, page $(module_rows))"
fi
names=$(module_rows)
dupes=$(printf '%s' "$names" | tr ',' '\n' | sort | uniq -d | wc -l | tr -d ' ')
assert_eq "$dupes" "0" "every module name appears once"
step "ok: the Modules page lists all $(printf '%s' "$names" | tr ',' '\n' | wc -l | tr -d ' ') modules in the server order"

# the always-on rows stand on top with the chip; switchable rows follow with a switch
toggles=$(module_toggle_rows)
chips=$(module_chip_rows)
[ -n "$toggles" ] || die "no module row carries a switch"
[ -n "$chips" ] || die "no always-on module row carries its chip"
first_toggle=$(printf '%s' "$names" | tr ',' '\n' | grep -n -x -m1 -F -f <(printf '%s' "$toggles" | tr ',' '\n') | head -1 | cut -d: -f1)
last_chip=$(printf '%s' "$names" | tr ',' '\n' | grep -n -x -F -f <(printf '%s' "$chips" | tr ',' '\n') | tail -1 | cut -d: -f1)
[ "${last_chip:-0}" -lt "${first_toggle:-0}" ] || die "an always-on chip sits below a switchable row (chips $chips, toggles $toggles)"
step "ok: always-on rows ($chips) stand above every switchable row"

# --- the right side: a group's pages, a page as today -----------------------------
assert_eq "$(click_group safety)" "1" "a group row is clickable"
if ! poll_js '(()=>{const g=document.querySelector(".settings-group-page");return !!g&&g.getAttribute("data-group")==="safety"})()' 15; then
  die "the group click did not open the Safety group page"
fi
if ! wait_js '(()=>{const rows=[...document.querySelectorAll(".settings-group-page .settings-page-row")];return rows.length>0&&rows.every(r=>!!r.querySelector(".settings-page-count")&&(r.querySelector(".settings-page-count").textContent||"").trim().length>0)})()' 10; then
  die "the group page did not show its pages with counts"
fi
pages=$(jsq '[...document.querySelectorAll(".settings-group-page .settings-page-row")].map(e=>e.getAttribute("data-page")).join(",")' 2>&1 | plain)
case ",$pages," in
  *,sends,*) ;;
  *) die "the Safety group lost the What omega sends page ($pages)" ;;
esac
if ! wait_js '(()=>{const e=document.querySelector(".settings-group-page .settings-group-end");if(!e) return false;const t=(e.textContent||"").trim();return /of \d+ rows shown/.test(t)&&!!e.querySelector(".settings-group-tech")&&!!e.querySelector(".settings-group-config")})()' 10; then
  die "the group page lost its closing line (rows shown, technical toggle, config file)"
fi
assert_eq "$(tech_on)" "0" "Technical info starts off on the group page"
assert_eq "$(jsq '(()=>{const b=document.querySelector(".settings-group-page .settings-group-tech");if(!b) return 0;b.click();return 1})()' 2>&1 | plain)" "1" "the closing line's technical link is clickable"
if ! wait_js '(()=>{const b=document.querySelector(".settings-tech-toggle");return !!b&&b.classList.contains("on")})()' 10; then
  die "the closing line's technical link did not switch the technical rows"
fi
assert_eq "$(jsq '(()=>{const b=document.querySelector(".settings-group-page .settings-group-tech");if(!b) return 0;b.click();return 1})()' 2>&1 | plain)" "1" "the technical link switches back"
if ! wait_js '(()=>{const b=document.querySelector(".settings-tech-toggle");return !!b&&!b.classList.contains("on")})()' 10; then
  die "the technical link did not switch back off"
fi
step "ok: the Safety group shows its pages with counts ($pages) and its closing line"

assert_eq "$(click_group system)" "1" "the System group row is clickable"
if ! poll_js '(()=>{const g=document.querySelector(".settings-group-page");return !!g&&g.getAttribute("data-group")==="system"})()' 15; then
  die "the System group page never opened"
fi
assert_eq "$(click_page server)" "1" "a page row is clickable"
if ! poll_js '(()=>{const s=[...document.querySelectorAll(".settings-category")].find(e=>e.getAttribute("data-category")==="server");return !!s&&s.querySelectorAll(".setting-row,.setting-item").length>0})()' 15; then
  die "the server page did not open with its rows (sections: $(pane_ids))"
fi
rows=$(pane_rows)
[ "${rows:-0}" -gt 0 ] || die "the server page rendered no rows"
step "ok: a page click opens the page as today ($rows rows)"

# --- a row: plain name, help, default, reset; technical rows follow the switch -----
assert_eq "$(jsq '(()=>{const r=document.querySelector(".setting-item[data-knob=\\\"server.port\\\"]");if(!r) return 0;return (r.querySelector(".setting-name")&&r.querySelector(".setting-help")&&r.querySelector(".setting-default")&&r.querySelector(".setting-reset"))?1:0})()' 2>&1 | plain)" "1" "a row carries its plain name, help, default and reset"
port_default=$(curl -s "$JOURNEY_BASE_URL/settings" | python3 -c 'import json,sys;d=json.load(sys.stdin);print(next(k["default"] for g in d["groups"] for k in g["knobs"] if k["key"]=="server.port"))')
assert_eq "$(jsq '(()=>{const r=document.querySelector(".setting-item[data-knob=\\\"server.port\\\"]");return r?(r.querySelector(".setting-default").textContent||"").trim():"missing"})()' 2>&1 | plain)" "default $port_default" "the default stands under the control"
assert_eq "$(jsq '(()=>{const r=document.querySelector(".setting-item[data-knob=\\\"server.port\\\"]");const b=r&&r.querySelector(".setting-reset");return b&&b.getAttribute("aria-disabled")==="true"?1:0})()' 2>&1 | plain)" "1" "at its default the reset is grey"
assert_eq "$(tech_on)" "0" "Technical info is off by default"
assert_eq "$(jsq '(()=>{return document.querySelector(".setting-item[data-knob=\\\"server.bind\\\"]")?1:0})()' 2>&1 | plain)" "0" "Technical info off hides the technical rows"
ab fill '.setting-item[data-knob="server.port"] input' "9000" >/dev/null 2>&1 || die "the port input never took text"
if ! wait_js '(()=>{const r=document.querySelector(".setting-item[data-knob=\\\"server.port\\\"]");const b=r&&r.querySelector(".setting-reset");return !!b&&b.getAttribute("aria-disabled")!=="true"})()' 10; then
  die "a changed row never enabled its reset"
fi
assert_eq "$(jsq '(()=>{const b=document.querySelector(".setting-item[data-knob=\\\"server.port\\\"] .setting-reset");if(!b) return 0;b.click();return 1})()' 2>&1 | plain)" "1" "the reset is clickable"
if ! wait_js "(()=>{const i=document.querySelector('.setting-item[data-knob=\\\"server.port\\\"] input');return !!i&&i.value==='$port_default'})()" 10; then
  die "the reset did not read the default value again"
fi
assert_eq "$(jsq '(()=>{const b=document.querySelector(".setting-item[data-knob=\\\"server.port\\\"] .setting-reset");return b&&b.getAttribute("aria-disabled")===\"true\"?1:0})()' 2>&1 | plain)" "1" "after the reset the reset is grey again"
assert_eq "$(click_tech)" "1" "the Technical info switch is clickable"
if ! wait_js '(()=>{const r=document.querySelector(".setting-item[data-knob=\\\"server.bind\\\"]");const k=r&&r.querySelector(".setting-key");const ro=r&&r.querySelector(".setting-readonly");return !!r&&!!k&&!!ro})()' 10; then
  die "Technical info on did not show the technical row with its key and its read-only line"
fi
assert_eq "$(jsq '(()=>{const r=document.querySelector(".setting-item[data-knob=\\\"server.bind\\\"]");const i=r&&r.querySelector("input");return i&&i.disabled?1:0})()' 2>&1 | plain)" "1" "the server.bind control is disabled (config.yaml is its door)"
step "ok: the rows carry their name, help, default and reset; the technical rows follow the switch"
assert_eq "$(click_tech)" "1" "the Technical info switch turns off again"
if ! wait_js '(()=>{const r=document.querySelector(".setting-item[data-knob=\\\"server.bind\\\"]");const ks=document.querySelectorAll(".settings-body .setting-key");return !r&&ks.length===0})()' 10; then
  die "Technical info off did not hide the technical row and its keys again"
fi

# --- a module: name, description, state, daily place, options --------------------
open_module provider
if ! poll_js '(()=>{const m=document.querySelector(".settings-module-page");if(!m||m.getAttribute("data-module")!=="provider") return false;const state=m.querySelector("[data-fact=\"state\"] .settings-fact-label");const lives=m.querySelector("[data-fact=\"lives\"] .settings-fact-label");return !!state&&/always on/i.test(state.textContent||"")&&!!lives&&/It lives with/.test(lives.textContent||"")&&!!m.querySelector(".settings-page-title")})()' 15; then
  die "the provider module page lost its name, state or daily place"
fi
if ! poll_js '(()=>{const s=[...document.querySelectorAll(".settings-category")].find(e=>e.getAttribute("data-category")==="provider");return !!s&&s.querySelectorAll(".setting-row,.setting-item").length>0})()' 15; then
  die "the provider module page did not render its options"
fi
step "ok: a module click shows its name, state, daily place and options"

open_module cron
if ! poll_js '(()=>{const m=document.querySelector(".settings-module-page");if(!m||m.getAttribute("data-module")!=="cron") return false;const none=m.querySelector(".settings-no-options");return !!none&&document.querySelectorAll(".settings-category").length===0})()' 15; then
  die "a module without an option did not say so in one line (sections: $(pane_ids))"
fi
step "ok: a module with no setting of its own says so in one line"

# --- search: the column lists the hits; a click opens the place of the setting ---
ab fill '.settings-nav-search input' "model" >/dev/null 2>&1 || die "the column search never accepted text"
if ! wait_js '(()=>{const h=[...document.querySelectorAll(".settings-search-hit")];return h.length>0&&h.every(e=>!!e.querySelector(".settings-search-place"))})()' 10; then
  die "the column search listed no hits with their place"
fi
hit_key=$(jsq '(()=>{const h=document.querySelector(".settings-search-hit");return h?h.getAttribute("data-key"):""})()' 2>&1 | plain)
[ -n "$hit_key" ] || die "the search hit carries no key"
jsq '(()=>{const h=document.querySelector(".settings-search-hit");if(!h) return 0;h.click();return 1})()' >/dev/null 2>&1
if ! poll_js "(()=>{const row=document.querySelector('[data-knob=\"$hit_key\"]');return !!row})()" 15; then
  die "the search hit click did not open the page of $hit_key"
fi
assert_eq "$(jsq '(()=>{const i=document.querySelector(".settings-nav-search input");return i?i.value:""})()' 2>&1 | plain)" "" "a hit click clears the column search"
step "ok: a search hit opens the place of the setting ($hit_key)"
# the search may have turned Technical info on for a technical hit; this block runs off
if [ "$(tech_on)" = "1" ]; then
  assert_eq "$(click_tech)" "1" "the Technical info switch turns off again"
fi

# --- the search finds a hidden technical row by its plain name and its key -------
ab fill '.settings-nav-search input' "Database file" >/dev/null 2>&1 || die "the column search never accepted text"
if ! wait_js '(()=>{const h=[...document.querySelectorAll(".settings-search-hit")];return h.some(e=>e.getAttribute("data-key")==="store.db_path")})()' 10; then
  die "the search did not find the hidden technical row by its plain name"
fi
jsq '(()=>{const h=[...document.querySelectorAll(".settings-search-hit")].find(e=>e.getAttribute("data-key")==="store.db_path");if(!h) return 0;h.click();return 1})()' >/dev/null 2>&1
if ! poll_js '(()=>{return [...document.querySelectorAll(".setting-item")].some(e=>e.getAttribute("data-knob")==="store.db_path")})()' 15; then
  die "the hidden row hit did not open its page with the row shown"
fi
assert_eq "$(tech_on)" "1" "a technical hit switches Technical info on so the row is on screen"
assert_eq "$(click_tech)" "1" "the Technical info switch turns off again"
js 'localStorage.removeItem("omega.settings-technical")' >/dev/null 2>&1
step "ok: the search finds a hidden row by plain name and by key"

# --- Technical info: off by default, remembered, hides the technical lines --------
assert_eq "$(tech_on)" "0" "Technical info is off by default"
open_modules_page
# off: the tools/commands lines are hidden; row names, switches and always-on chips stay
tech=$(jsq '(()=>{const s=document.querySelector(".settings-modules-category");const meta=s?s.querySelectorAll(".extension-meta").length:0;const chip=s?s.querySelectorAll(".module-alwayson").length:0;const rows=s?s.querySelectorAll(".extension-row").length:0;const sw=s?s.querySelectorAll(".module-toggle").length:0;return [meta,chip,rows,sw].join("|")})()' 2>&1 | plain)
IFS='|' read -r meta chip rows sw <<<"$tech"
assert_eq "$meta" "0" "Technical info off hides the tools/commands lines on Modules"
[ "${chip:-0}" -gt 0 ] || die "Technical info off hid the always-on chips (the chip never depends on the switch)"
[ "${rows:-0}" -gt 0 ] || die "Technical info off hid the module rows"
[ "${sw:-0}" -gt 0 ] || die "Technical info off hid the module switches"
step "ok: Technical info off hides the technical lines only ($tech)"

assert_eq "$(click_tech)" "1" "the Technical info switch is clickable"
if ! poll_js '(()=>{const s=document.querySelector(".settings-modules-category");return !!s&&s.querySelectorAll(".extension-meta").length>0&&s.querySelectorAll(".module-alwayson").length>0})()' 10; then
  die "Technical info on did not show the tools/commands lines and always-on chips"
fi
step "ok: Technical info on shows the technical lines as today"
assert_eq "$(click_tech)" "1" "the Technical info switch turns off again"
assert_eq "$(tech_on)" "0" "Technical info is off again"
js 'localStorage.removeItem("omega.settings-technical")' >/dev/null 2>&1

# --- memory + URL: a pick is remembered and a reload reopens it ------------------
open_module cron
assert_eq "$(stored_pick)" "module:cron" "the pick is remembered as the anchor"
assert_eq "$(url_section)" "module:cron" "the in-app URL carries the same pick"
ab reload >/dev/null 2>&1
ab wait --load networkidle >/dev/null 2>&1 || true
if ! poll_js "$GEAR" 15; then
  die "settings gear never re-rendered after reload"
fi
if ! poll_js '(()=>{const m=document.querySelector(".settings-module-page");return !!m&&m.getAttribute("data-module")==="cron"})()' 20; then
  die "the reload did not restore the remembered module pick"
fi
step "ok: a reload lands on the remembered pick (module:cron)"

# --- narrow: the column is a drawer over the right side --------------------------
ab set viewport 340 780 >/dev/null 2>&1
if ! wait_js '(()=>{const a=document.querySelector("aside.settings");return !!a&&a.classList.contains("narrow")})()' 15; then
  die "the pane never flipped narrow at 340px"
fi
closed=$(jsq '(()=>{const n=document.querySelector(".settings-nav");const c=document.querySelector(".settings-body");return (n?1:0)+"|"+(c?1:0)})()' 2>&1 | plain)
assert_eq "$closed" "0|1" "narrow shows the right side; the column is not on screen until asked"
assert_eq "$(jsq '(()=>{return document.querySelector(".settings-jump")?1:0})()' 2>&1 | plain)" "1" "the drawer toggle rides the band"
js '(()=>{const b=document.querySelector(".settings-jump");if(b) b.click();return 1})()' >/dev/null 2>&1
if ! wait_js '(()=>{const n=document.querySelector(".settings-nav");return !!n&&n.classList.contains("drawer")})()' 10; then
  die "the column drawer never opened"
fi
assert_eq "$(click_group data)" "1" "a drawer entry is a pick"
if ! poll_js '(()=>{const n=document.querySelector(".settings-nav");const g=document.querySelector(".settings-group-page");return !n&&!!g&&g.getAttribute("data-group")==="data"})()' 15; then
  die "a drawer pick did not open its group and close the drawer"
fi
step "ok: narrow opens the column as a drawer; a pick closes it"

ab set viewport 1280 800 >/dev/null 2>&1
if ! wait_js '(()=>{const a=document.querySelector("aside.settings");const n=document.querySelector(".settings-nav");return !!a&&!a.classList.contains("narrow")&&!!n})()' 15; then
  die "widening did not restore the always-on column"
fi

# --- dock menu: a module panel carries one "Settings" row -------------------------
# the sidebar's cron chip opens the Cron panel; its right-click menu holds Settings
cron_tab=$(jsq '(()=>{const t=[...document.querySelectorAll(".dock-tab")].find(e=>((e.getAttribute("title")||e.getAttribute("aria-label")||"").trim()==="cron"));return t?1:0})()' 2>&1 | plain)
if [ "$cron_tab" = "1" ]; then
  jsq '(()=>{const t=[...document.querySelectorAll(".dock-tab")].find(e=>((e.getAttribute("title")||e.getAttribute("aria-label")||"").trim()==="cron"));if(!t) return 0;t.click();return 1})()' >/dev/null 2>&1
  right_click_chip cron
  if ! wait_js '!!document.querySelector(".context-menu.measured")' 10; then
    die "the cron panel's tab menu never opened"
  fi
  rows=$(menu_rows)
  case "|$rows|" in
    *"|Settings|"*) ;;
    *) die "the cron panel's tab menu carries no Settings row ($rows)" ;;
  esac
  click_menu_row Settings
  if ! poll_js '(()=>{const m=document.querySelector(".settings-module-page");return !!m&&m.getAttribute("data-module")==="cron"})()' 15; then
    die "the Settings row did not open the settings page with cron picked"
  fi
  step "ok: a module panel's Settings row opens the settings page with that module picked"
else
  step "note: no cron chip in the dock on this lane - the dock-menu step is skipped (pinned in webui/test/settingsnav.test.ts)"
fi

js 'localStorage.removeItem("omega.settings-category"); localStorage.removeItem("omega.settings-technical")' >/dev/null 2>&1
step "113-settings-nav green"
