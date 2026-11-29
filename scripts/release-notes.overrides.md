# release notes: per-release hand-written prose

Read by `scripts/release-notes.sh` (or by `NOTES_OVERRIDES=...`). One section
per release; the script prefers this file over the tag annotation for the
post's hook and bullets. The tag annotation stays the fallback, so a release
with no section here still renders (the hook is then generated from the class
counts, and the script says so on stderr).

Format:

    ## <version>          a section heading naming the version exactly
    hook: <one sentence>   plain words, the theme and why it matters
    - <bullet>             user-observable behavior, never the mechanism
    - <bullet>             at most five (the five-highlight law)

Rules for the text:

- Write for two readers at once. A new user should read the hook and want the
  update; an existing user should understand what is new or different.
- A bullet states what a user sees or does, never how it is built. Test each
  one: would someone who never worked on this codebase understand it without
  asking?
- A theme name may appear in the hook, but the hook must also say what changed
  in user-visible terms.
- Plain hyphens only: no em-dashes, no en-dashes (the script normalizes them
  anyway, and the style law is the repo's).
- Do not restate the stats line - the script prints it from the commit log.
- User-facing omega changes only (Endo 2026-11-23): factory, pipeline and internal-hygiene lines stay out of the hook and the bullets; the mechanical changelog block stays complete.

## v0.19.2

hook: The platform release: the omega desktop app comes to Linux and the Mac - the same window, tray, and settings on every machine you own.

- the desktop app now runs on Linux - download, unpack, run: the same window, tray, and settings as on Windows
- the Mac app ships unsigned - the first launch needs the right-click > Open path once, then it opens like any app
- a saved remote instance's events reach the desktop tray - its runs toast where you sit
- the bottom pane's divider drags the full height - the old ceiling is gone, the composer's minimum is the only floor
- one release now ships the desktop app for all three platforms in a single tag run

## v0.19.1

hook: The polish round: settings get one home, the desktop gets smoother, and updates now protect your data.

- one settings section holds all four window options, in the webui and the desktop
- the bottom pane's divider tracks the pointer with no dead zone
- a session that crosses midnight shows a day divider, never bubble text
- picking a workspace re-roots the files tab to it
- a failed update rolls your data back together with the binary

## v0.19.0

hook: omega comes to the desktop - a native Windows app that holds your whole agent, with live switching between every omega you run.

- omega now runs as a native desktop app: its own window, tray control, no browser needed
- connect to more than one omega in the same window and switch between them live, each connection showing its own health
- a new connection proves its address before it lands, so a typo never becomes a dead row
- the window behaves like a proper app: tabs drag to rearrange, resize from any edge, and it never shrinks below usable

## v0.18.1

hook: A fix for the update path - omega now starts cleanly on data carried over from older versions.

- updating from an older version no longer fails to start: omega boots and keeps every existing session
- long-lived sessions keep their original last-changed times through the update, instead of picking up wrong ones

## v0.17.3

hook: The make-over: the web ui's biggest visual and interaction refresh yet.

- the command palette now edits the top bar's clock field right where it lives - click, type, done, no trip through settings
- the agents tab now works like sessions do: agent cards with one-line previews, timestamps, and rebind-to-canonical-chat
- under the hood, the build pipeline runs more work in parallel without collisions
- folder references pin like file references, so a whole folder can ride along with a message
- the files tree was rebuilt: hover guides show where a row sits and the tree scans faster
