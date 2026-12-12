---
name: web-interface
description: Use when a change touches the omega webui, a theme, an icon, a panel, the dock or a served page.
---

# Web interface

Read this part for any webui, SPA, theme, icon, dock or panel change. The
product reference is `docs/webui.md`; the UI rules live once in
`.agents/DESIGN.md`.

## The law of the tree

- **The reference.** `docs/webui.md` holds the geometry contracts, design tokens, dock model, test law, embed lane and bundle diagnosis. (`AGENTS.md`)
- **The rules live once.** A rule is stated once; a restatement elsewhere is a review finding and the copy dies. (`.agents/DESIGN.md`)
- **Verify the served page.** Examine the content the server sends, never a source string. (`AGENTS.md`)
- **A stale source is not a result.** A rebuilt `server.go` needs a serve restart: the binary is a snapshot of its build time. (`AGENTS.md`)

## Tokens and icons

- **Tokens only.** No component invents a color; every color resolves to a token in `webui/app/assets/css/main.css`. (`.agents/DESIGN.md`)
- **`--unread` is narrow.** It marks unread items only, never a generic highlight. (`.agents/DESIGN.md`)
- **A theme recolors only.** An override changes color tokens and the two layer shadows; radii and fonts are never overridable. (`.agents/DESIGN.md`)
- **A new token ships with a default.** Give it a sane value in `main.css`. (`.agents/DESIGN.md`)
- **One icon file.** A lucide icon is referenced by name from `webui/app/composables/icons.ts` only: no icon font, no hand-rolled SVG. (`.agents/DESIGN.md`)
- **One name, one meaning.** The `ICONS` map is the vocabulary; an unknown name throws at render. (`.agents/DESIGN.md`)
- **The wrapper.** Every call site renders the shared `ui/Icon.vue` wrapper. (`.agents/DESIGN.md`)
- **Icon sizes.** 16 for menubar chrome, 13 for row actions and band tools; a size never rides an ad hoc inline attribute. (`.agents/DESIGN.md`)

## Components and the composer

- **One anatomy per family.** One shared component, no per-tab variants; a consumer carrying a family-anatomy block is a finding. (`.agents/DESIGN.md`)
- **One composer, no modes.** No display-mode setting, no mode classes, no centered card. (`.agents/DESIGN.md`)
- **Specify before you build.** An interactive component names its roles, states, keys, focus and dismissal before code. (`.agents/DESIGN.md`)
- **A narrow module UI measures itself.** A module component sets its narrow class below `NARROW_MAX_PX=360` and imports no shell code. (`AGENTS.md`)

## Access and keyboard

- **Accessible name on the host.** An icon-only affordance carries `title` plus `aria-label`, and the glyph is aria-hidden. (`.agents/DESIGN.md`)
- **Keyboard parity.** A pointer path has a keyboard path; focus plus Enter toggles the chevronless tree row. (`.agents/DESIGN.md`)
- **`aria-disabled` over `disabled`.** Use it on a control that may hold focus when it deactivates, so focus does not drop to the page. (`.agents/DESIGN.md`)

## The embed lane

- **Source only.** A webui card commits source only; the merge pass runs `scripts/embed-lane.sh`, which owns every `static/` commit. (`docs/webui.md`)
- **Generate, not build.** `scripts/build.sh` runs `nuxt generate` and syncs to `../api/static/`; an `ssr:false` build emits a server. (`docs/webui.md`)
- **Regenerate a conflict.** Never hand-resolve a `static/` conflict. (`docs/webui.md`)
- **Diagnose the served files.** A poisoned bundle is found by grepping the served CSS and modules, never the `.vue` sources. (`docs/webui.md`)
- **The bundle names its build.** The statusbar compares the page stamp with the served stamp and reads `stale <sha>` on a disagreement. (`docs/webui.md`)
