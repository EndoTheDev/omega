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

## v0.19.8

hook: A restart of omega no longer loses a run: runs that were live at the stop go on by themselves, and an older cut run waits for your click.
- a run that was running when omega stopped goes on by itself after the next start, so ten agents at work need no click after a restart
- a run that a restart cut off earlier no longer starts by itself: the chat shows "This run was cut off by a restart." with a button Continue, and the run goes on when you click it
- after the click on Continue, the result of the old call lands in the chat every time
## v0.19.7

hook: Your chats and your agents live in one list called Chats, every chat carries a short description, and you decide how an agent acts before it runs.
- one list called Chats: a click on an agent opens its latest chat, pinned chats sit together at the top, archived chats wait behind one line, and a New button starts a chat with any agent or an ephemeral chat
- every chat gets a short description of what it is about, made together with its title; you see it when the mouse rests on a chat and under the title of the open chat
- an agent acts in one of three ways: explain only, plan first and act after your click, or act on its own; a new page in the settings, "What omega sends", lists what leaves your computer and to whom
- `omega doctor` checks what omega needs and says in one sentence how to fix what is missing
- a chat keeps a record of each model call with the cache savings, an agent runs in the background and asks you when it is unsure, and your questions and unfinished runs survive a restart of omega
## v0.19.6

hook: The control round: every omega module now has one switch for its whole feature, long chats stay readable, and the interface gains stacked tabs.
- stacked sidebar tabs: drag a tab onto another tab to stack the two, as in VS Code; the stacking is remembered, and the bottom pane gets its own tabs and a close button
- a module switch now switches the whole feature: with the store module off a chat is not saved, with the tools module off no tool is offered, a tab whose module is off is hidden, and a settings entry whose module is off says so
- long chats stay readable: large tool results are folded away step by step, a compaction shows in the chat as one block with a live timer, and the status bar shows how full the context is
- the developer panel is its own module: step through what the agent received and answered, call by call, with the system prompt in parts
- previews open beside the chat, the terminal remembers the shell you chose, and each system has one download file instead of two
## v0.19.5

hook: The kit release: every pane of the web interface now shares one look and one type scale, right-click menus reach every surface, and the macOS build finally gets a working terminal.
- settings, files, kanban and the chat canvas share one look: one type scale and one set of controls across every pane
- right-click menus across the interface, desktop first; a message offers copy, quote-reply, branch from here, continue and edit
- a working terminal on macOS: the terminal pane opens a real shell instead of refusing
- kanban boards: rename a lane without changing the status it tracks, give a lane a default assignee that new cards inherit, and sort cards at review as one-way or two-way
- on Windows the git pane and MCP servers no longer flash console windows; chat gains a files-changed notice with a diff button, arrow-up message recall and a URL chip

## v0.19.4

hook: The authoring round: building an extension for omega gets a public step-by-step guide with a working example, and the kanban board opens the first right-click menu that extensions can define themselves.

- right-click menus on the kanban board, with positioning, escape and keyboard handling
- a step-by-step guide (docs/sdk.md) walks a newcomer from zero to a working extension that compiles and runs from the repo
- the api and webui references split into focused files - the chat loop, the config and board surface, the webui kit, the per-surface reference - so each topic has one home

## v0.19.3
hook: A real settings window arrives and the macOS desktop app ships - omega gains a proper control surface and its third desktop platform.
- The macOS desktop app (Apple Silicon, unsigned) is on the releases page - unpack it and the window, tray and setup wizard open like the Windows app.
- A settings window: add, rename and remove provider entries in a simple form, edit MCP servers and cron jobs as YAML in place, and set the verdict timer (0 turns it off).
- A read-only resolved view shows the machine's effective config - every override visible in one place.
- On Windows, omega run from a terminal now behaves like a console program: help and version print in place and tool runs no longer flash a console window.
- Cron and MCP panels open empty-handed gracefully: a missing config file shows an empty document to fill in, and duplicate names are refused up front.

## v0.19.2

hook: The platform release: the omega desktop app comes to Linux - the same window, tray, and settings, now on your server desk too.

- the desktop app now runs on Linux - download, unpack, run: the same window, tray, and settings as on Windows
- a saved remote instance's events reach the desktop tray - its runs toast where you sit
- the bottom pane's divider drags the full height - the old ceiling is gone, the composer's minimum is the only floor
- the darwin server archives ship as always - the macOS desktop app builds and arrives in a coming release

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
