#!/bin/bash
# 78-bottom-panel - the bottom panel journey (t_67fc1905).
# The horizontal pane pinned under the main panel - the terminal + Logs
# home:
#   1  fresh load: the bottom shell renders (edge-bottom pane, 200 default
#      rung) seating the pinned roster Terminal, Logs (t_01c53e78's one
#      logs surface), the Logs tab still streams its tail once activated,
#      and the panel sits UNDER the main pane (geometry, not just presence)
#   2  divider drag grows the bottom panel to the full height - the chat's
#      320 floor is the only wall (t_e920f7e6 retired the 50% share cap),
#      the composer stays visible, and the drag back down follows 1:1
#   3  reload persists the resized tree
#   4  close/reopen: the menubar toggle round-trips the panel; closure
#      SURVIVES a reload (the record's closed-edge set, card t_aa9dbada),
#      the reopen restores the remembered height
#   5  mobile (<768px): the bottom cell zero-collapses (state survives),
#      the bottom toggle stays REACHABLE at every breakpoint (the parity
#      contract, 16ac10a - below the band's 470px layout fold, t_051e0b66,
#      it is the Layout menu's "Bottom panel" row), and the logs view
#      stays reachable on mobile
#      the bottom-only way (logs is bottom-hosted, 3dbb9c5) - through the
#      drawer's own Logs chip, since the drawer opens on the strip's first
#      tab (the terminal since t_01c53e78)
#
# No model needed: pure shell UI. Runs against JOURNEY_BASE_URL.
. "${JROOT:?run must export JROOT}/lib.sh"

open_app
ab set viewport 1280 800 >/dev/null 2>&1

# clean baseline: the fresh default tree (column root = main row + bottom)
js 'localStorage.clear()' >/dev/null 2>&1
ab reload >/dev/null 2>&1
ab wait --load networkidle >/dev/null 2>&1 || true
wait_booted

# --- 1: presence, default height, logs tab live -------------------------
bottom=$(jsq 'document.querySelector(".dock-pane.edge-bottom")?1:0')
assert_eq "$bottom" "1" "bottom panel renders (edge-bottom pane)"

height=$(jsq 'Math.round(document.querySelector(".dock-pane.edge-bottom").getBoundingClientRect().height)')
assert_eq "$height" "200" "fresh bottom panel height = the default rung 200"

tab=$(jsq '(() => {
  const pane = document.querySelector(".dock-pane.edge-bottom");
  if (!pane) return "";
  return Array.from(pane.querySelectorAll(".dock-tab")).map((t) => (t.getAttribute("title") || "").trim()).join(",");
})()' 2>/dev/null | tr -d '"')
# the fresh bottom strip's pinned roster, in order: the terminal first
# (t_55a3fc4b seated it beside the logs home), then the Logs tab - card
# t_01c53e78 (Endo ruling 2026-11-13) retires the raw-tail http_channel
# pane and RENAMES the observability tab "Logs": one logs surface, two
# tabs, terminal first. Both are unclosable (the pinned-bottom shape), so
# nothing here can close a tab. A third "Observability" chip is the
# RETIRED shape - strict equality keeps that regression (or a missing
# tab) loud instead of silently green. Each chip names itself in its
# title attribute: the bottom strip is an EDGE strip, so its chips are
# icon-only and render no visible title text (t_72ca4805).
assert_eq "$tab" "Terminal,Logs" "the bottom strip seats the pinned roster Terminal, Logs (t_01c53e78: the observability tab renamed Logs, the raw-tail pane retired), terminal first"

# the Logs tab still streams: the surviving logs surface reads its raw
# tail from /observability/logs behind the tab's tail chip (5s refresh,
# the capsule's REFRESH_MS). The terminal is the ACTIVE tab on a fresh
# strip, so the Logs view is not mounted yet - click its chip first, then
# the tail chip, then let the read paint.
js 'Array.from(document.querySelectorAll(".dock-pane.edge-bottom .dock-tab")).find((t) => t.getAttribute("title") === "Logs")?.click()' >/dev/null 2>&1
poll_js 'document.querySelectorAll(".dock-pane.edge-bottom .obs-pane").length === 1' 12 \
  || die "the Logs tab mounts no view (the observability capsule's obs-pane is missing)"
js 'document.querySelector(".dock-pane.edge-bottom .obs-tail")?.click()' >/dev/null 2>&1
poll_js 'document.querySelectorAll(".dock-pane.edge-bottom .obs-tail-line").length >= 1' 12 \
  || die "the Logs tab shows no tail lines (the /observability/logs read painted nothing)"
lines=$(jsq 'document.querySelectorAll(".dock-pane.edge-bottom .obs-tail-line").length')
step "ok: logs tab live in the bottom panel ($lines tail lines)"

# under-ness: the bottom cell's top edge sits BELOW the main chat pane's
# top edge and above the statusbar - a horizontal pane under the main one
under=$(jsq '(() => {
  const b = document.querySelector(".dock-pane.edge-bottom");
  const chat = document.querySelector(".dock-pane .composer");
  if (!b || !chat) return 0;
  return b.getBoundingClientRect().top > chat.getBoundingClientRect().top ? 1 : 0;
})()')
assert_eq "$under" "1" "bottom panel renders under the main panel"

# --- 2: divider drag (full height; the chat floor is the only wall) ------
# t_be305778: the shell anchors to the viewport bottom - drag UP GROWS it
# (the divider is its top edge); the drag-down variant was the inverted
# gesture this card fixed.
# t_e920f7e6: the 50% share cap is gone - the drag runs to the chat's
# 320px floor above, so at this journey's fixed 1280x800 viewport the
# pane tops out at 409 (the 729px content box - 320). Keep the 409 in
# sync if the chrome heights change.
divx=$(jsq '(() => {
  const ds = document.querySelectorAll(".dock-divider");
  return Math.round(ds[ds.length - 1].getBoundingClientRect().x) + 2;
})()')
divy=$(jsq '(() => {
  const ds = document.querySelectorAll(".dock-divider");
  return Math.round(ds[ds.length - 1].getBoundingClientRect().y) + 3;
})()')
[ -n "$divx" ] && [ -n "$divy" ] || die "no bottom divider found"
ab mouse move "$divx" "$divy" >/dev/null 2>&1
ab mouse down >/dev/null 2>&1
# drag past the top of the range: the pane must hold at the chat floor,
# never at a share of the box (the retired cap stopped this drag at 364)
d=30; while [ "$d" -le 380 ]; do ab mouse move "$divx" $((divy - d)) >/dev/null 2>&1; sleep 0.03; d=$((d + 30)); done
ab mouse move "$divx" 1 >/dev/null 2>&1
ab mouse up >/dev/null 2>&1
wait_layout   # the divider drag resizes the pane: read once it holds still
height=$(jsq 'Math.round(document.querySelector(".dock-pane.edge-bottom").getBoundingClientRect().height)')
assert_eq "$height" "409" "a full-height drag lands the bottom panel on the chat's 320 floor (409 at 1280x800; the retired 50% cap stopped at 364)"
chatH=$(jsq '(() => {
  const chat = document.querySelector(".dock-pane.kind-chat");
  return chat ? Math.round(chat.getBoundingClientRect().height) : 0;
})()')
assert_eq "$chatH" "320" "the chat above keeps its 320px floor"
# the composer's input row must clear the divider: at the chat's 320 floor the
# card's own tail rides under the strip (the documented pre-existing squeeze)
composer=$(jsq '(() => {
  const chat = document.querySelector(".dock-pane.kind-chat");
  const c = chat?.querySelector(".composer-input");
  const ds = document.querySelectorAll(".dock-divider");
  const div = ds[ds.length - 1];
  if (!chat || !c || !div) return 0;
  const cr = c.getBoundingClientRect();
  return cr.height > 0 && cr.bottom <= div.getBoundingClientRect().top ? 1 : 0;
})()')
assert_eq "$composer" "1" "the composer's input row stays above the divider at the chat floor"

# the drag back down follows the pointer 1:1: 409 - 109 = 300
divy=$(jsq '(() => {
  const ds = document.querySelectorAll(".dock-divider");
  return Math.round(ds[ds.length - 1].getBoundingClientRect().y) + 3;
})()')
ab mouse move "$divx" "$divy" >/dev/null 2>&1
ab mouse down >/dev/null 2>&1
d=30; while [ "$d" -le 90 ]; do ab mouse move "$divx" $((divy + d)) >/dev/null 2>&1; sleep 0.03; d=$((d + 30)); done
ab mouse move "$divx" $((divy + 109)) >/dev/null 2>&1
ab mouse up >/dev/null 2>&1
wait_layout
height=$(jsq 'Math.round(document.querySelector(".dock-pane.edge-bottom").getBoundingClientRect().height)')
assert_eq "$height" "300" "the drag back down follows the pointer 1:1 (no snap at 300)"

# --- 3: the resized tree survives a reload ------------------------------
ab reload >/dev/null 2>&1
ab wait --load networkidle >/dev/null 2>&1 || true
wait_booted
height=$(jsq 'Math.round(document.querySelector(".dock-pane.edge-bottom")?.getBoundingClientRect().height ?? 0)')
assert_eq "$height" "300" "reload restores the resized bottom panel"
# the ACTIVE tab, not the first chip: step 1 activated the Logs tab, and
# the reload must restore that selection (the persisted strip's active
# index). The first chip is the terminal since t_01c53e78. The strip is
# icon-only, so the name rides the chip's title attribute (t_72ca4805).
tab=$(jsq '(() => {
  const pane = document.querySelector(".dock-pane.edge-bottom");
  if (!pane) return "";
  const active = Array.from(pane.querySelectorAll(".dock-tab")).find((t) => t.getAttribute("aria-selected") === "true");
  return (active?.getAttribute("title") ?? "").trim();
})()' 2>/dev/null | tr -d '"')
assert_eq "$tab" "Logs" "reload keeps the Logs tab the bottom panel's active tab"

# --- 4: close/reopen round-trip (closure survives reload) ---------------
js 'Array.from(document.querySelectorAll("button.icon-btn.edge-toggle")).find(b => b.getAttribute("aria-label") === "Toggle bottom panel").click()' >/dev/null 2>&1
wait_js '!document.querySelector(".dock-pane.edge-bottom")' 10
bottom=$(jsq 'document.querySelector(".dock-pane.edge-bottom")?1:0')
assert_eq "$bottom" "0" "the menubar toggle closes the bottom panel"
ab reload >/dev/null 2>&1
ab wait --load networkidle >/dev/null 2>&1 || true
wait_booted
bottom=$(jsq 'document.querySelector(".dock-pane.edge-bottom")?1:0')
assert_eq "$bottom" "0" "the closed state survives a reload (closed-edge set)"
js 'Array.from(document.querySelectorAll("button.icon-btn.edge-toggle")).find(b => b.getAttribute("aria-label") === "Toggle bottom panel").click()' >/dev/null 2>&1
wait_js '!!document.querySelector(".dock-pane.edge-bottom")' 10
bottom=$(jsq 'document.querySelector(".dock-pane.edge-bottom")?1:0')
assert_eq "$bottom" "1" "the menubar toggle reopens the bottom panel"
height=$(jsq 'Math.round(document.querySelector(".dock-pane.edge-bottom").getBoundingClientRect().height)')
assert_eq "$height" "300" "reopen restores the remembered height (300)"

# --- 5: mobile - the cell zero-collapses, state survives ----------------
ab set viewport 420 840 >/dev/null 2>&1
wait_js 'Math.round(document.querySelector(".dock-pane.edge-bottom")?.getBoundingClientRect().height ?? -1)===0' 10
height=$(jsq 'Math.round(document.querySelector(".dock-pane.edge-bottom")?.getBoundingClientRect().height ?? -1)')
assert_eq "$height" "0" "mobile: the bottom cell zero-collapses (state survives in the tree)"
# 16ac10a parity contract: the bottom toggle stays reachable at every
# breakpoint - card t_4bf1d5b7: below 768px it drives the mobile BOTTOM
# DRAWER (the zero-collapse cell can never render the tree pane, so the
# desktop reveal would be a dead click: Endo's report 2026-10-29).
# t_051e0b66: at 420px the band is under its 470px layout fold, so the
# named toggle folds into the ONE Layout button - reachable as its
# "Bottom panel" row.
named=$(jsq 'document.querySelectorAll("button.edge-toggle[aria-label=\"Toggle bottom panel\"]").length')
assert_eq "$named" "0" "mobile: the named bottom toggle folds below the band's 470px layout fold (t_051e0b66)"
js 'document.querySelector("button.edge-toggle.band-layout-btn")?.click()' >/dev/null 2>&1
wait_js '!!document.querySelector(".context-menu.measured")' 10
rows=$(jsq '[...document.querySelectorAll(".context-menu-item .context-menu-label")].map(e=>e.textContent.trim()).join(",")')
rows=${rows#\"}; rows=${rows%\"}
assert_eq "$rows" "Left sidebar,Bottom panel,Right sidebar,Settings" "mobile: the Layout menu keeps every folded toggle reachable (parity contract, 16ac10a)"
ab press Escape >/dev/null 2>&1 || true
wait_js '!document.querySelector(".context-menu")' 10
ab set viewport 1280 800 >/dev/null 2>&1
wait_js 'Math.round(document.querySelector(".dock-pane.edge-bottom")?.getBoundingClientRect().height ?? -1)>0' 10
height=$(jsq 'Math.round(document.querySelector(".dock-pane.edge-bottom")?.getBoundingClientRect().height ?? -1)')
assert_eq "$height" "300" "desktop again: the panel is back at its resized height (state survived mobile)"

# logs stays reachable on mobile the bottom-only way (Endo's ruling,
# 3dbb9c5: logs is bottom-hosted only) - card t_4bf1d5b7: the path is
# the menubar BOTTOM toggle -> the bottom drawer (side="bottom"), the
# same fixed-drawer + scrim rule the inspector drawer rides. At 420px
# the toggle is the Layout menu's "Bottom panel" row (t_051e0b66). The
# drawer seats the logs view and streams the tail; the tree is never
# touched.
ab set viewport 420 840 >/dev/null 2>&1
wait_layout
js 'document.querySelector("button.edge-toggle.band-layout-btn")?.click()' >/dev/null 2>&1
wait_js '!!document.querySelector(".context-menu.measured")' 10
js '(()=>{const l=[...document.querySelectorAll(".context-menu-item .context-menu-label")].find(e=>e.textContent.trim()==="Bottom panel");l?.closest(".context-menu-item")?.click()})()' >/dev/null 2>&1
wait_js '!!document.querySelector(".mobile-drawer.bottom.open")' 10
bopen=$(jsq 'document.querySelector(".mobile-drawer.bottom.open")?1:0')
bscrim=$(jsq 'document.querySelector(".scrim")?1:0')
assert_eq "$bopen" "1" "mobile: the bottom toggle opens the bottom drawer (4bf1d5b7)"
assert_eq "$bscrim" "1" "mobile: the bottom drawer renders over the scrim"
# the drawer's chip strip IS the bottom roster (one chip vocabulary,
# icon-only, the name on aria-label) and it opens on the strip's first
# tab - the terminal since t_01c53e78. The Logs body rides its own chip.
drawertabs=$(jsq '(() => {
  const d = document.querySelector(".mobile-drawer.bottom.open");
  if (!d) return "";
  return Array.from(d.querySelectorAll(".mobile-drawer-tab")).map((t) => (t.getAttribute("aria-label") || "").trim()).join(",");
})()' 2>/dev/null | tr -d '"')
assert_eq "$drawertabs" "Terminal,Logs" "mobile: the bottom drawer seats the pinned roster (Terminal, Logs)"
js '(() => {
  const d = document.querySelector(".mobile-drawer.bottom.open");
  Array.from(d?.querySelectorAll(".mobile-drawer-tab") ?? []).find((t) => (t.getAttribute("aria-label") || "").trim() === "Logs")?.click();
})()' >/dev/null 2>&1
poll_js 'document.querySelectorAll(".mobile-drawer.bottom.open .obs-pane").length === 1' 12 \
  || die "mobile: the bottom drawer seats no logs view (the Logs chip mounts nothing)"
js 'document.querySelector(".mobile-drawer.bottom.open .obs-tail")?.click()' >/dev/null 2>&1
poll_js 'document.querySelectorAll(".mobile-drawer.bottom.open .obs-tail-line").length >= 1' 12 \
  || die "mobile: the bottom drawer seats no logs tail (the /observability/logs read painted nothing)"
step "ok: mobile bottom drawer seats the live logs tail"
# the right drawer never seats logs (3dbb9c5 stands) - chip names now
# ride aria-label (icon-only chips, card t_4bf1d5b7); at 420px the drawer
# opens via the Layout menu's "Right sidebar" row (t_051e0b66)
js 'document.querySelector("button.edge-toggle.band-layout-btn")?.click()' >/dev/null 2>&1
wait_js '!!document.querySelector(".context-menu.measured")' 10
js '(()=>{const l=[...document.querySelectorAll(".context-menu-item .context-menu-label")].find(e=>e.textContent.trim()==="Right sidebar");l?.closest(".context-menu-item")?.click()})()' >/dev/null 2>&1
wait_js '!!document.querySelector(".mobile-drawer.right.open")' 10
drawerlogs=$(jsq 'Array.from(document.querySelectorAll(".mobile-drawer.right.open .mobile-drawer-tab")).filter(t => (t.getAttribute("aria-label")||"").trim() === "Logs").length')
assert_eq "$drawerlogs" "0" "mobile: the right drawer holds no Logs tab (logs is bottom-only, 3dbb9c5)"

# clean exit: back at desktop, drawer closed, bottom panel still there
js 'document.querySelector(".scrim")?.click()' >/dev/null 2>&1
ab set viewport 1280 800 >/dev/null 2>&1
wait_layout   # the width cross re-lays out the dock: settle before the final read
bottom=$(jsq 'document.querySelector(".dock-pane.edge-bottom")?1:0')
assert_eq "$bottom" "1" "final: the bottom panel is present at desktop"

# console check via lib.sh's shared detector; JOURNEY_DEV_LANE (a
# recipe-local shell var, unset again after) filters ONLY the nuxt DEV
# server's vite HMR websocket noise: this verify lane serves the dev
# bundle through the worktree proxy, which cannot ride the websocket
# upgrade. The embedded lane (CI, :8098) asserts genuine silence.
JOURNEY_DEV_LANE=1
assert_no_console_errors
# unset: run.sh SOURCES its recipes in one process - without this, the
# dev filter would leak into any recipe running after this one
unset JOURNEY_DEV_LANE