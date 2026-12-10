# Decision records

The decisions that shaped omega, one record per file. Each record states the
choice of its day: a later record supersedes an earlier one where it says so,
and the older text stays as it was written.

| Record                                                       | Decides                                                                                                   |
| ------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------- |
| [0001](0001-capsule-model.md)                                | Features ship as capsules: one capability, its module, routes and UI, removable without residue in core.  |
| [0002](0002-zero-js-preview-artifacts.md)                    | Rendered preview artifacts are plain HTML and CSS, with zero JavaScript.                                  |
| [0003](0003-wails-not-tauri.md)                              | The desktop shell is Wails, not Tauri: one Go toolchain, no second runtime.                               |
| [0004](0004-async-turn-loop.md)                              | The turn, not the tool, is the unit of waiting: a slow call yields and the process idles at no cost.      |
| [0005](0005-omega-ships-zero-modules.md)                     | Core owns mechanism, modules own policy, and omega bakes in no module's behavior.                         |
| [0006](0006-embedded-spa.md)                                 | The web UI is a built SPA compiled into the binary, with no external asset directory.                     |
| [0007](0007-dependency-law.md)                               | The dependency direction is mechanical: `agent/` never imports `harness/`, and `api/` is the shell.       |
| [0008](0008-importability-over-extraction.md)                | The shell resolves capsules through registered interfaces and never imports their internals.              |
| [0009](0009-landing-pipeline-gates.md)                       | The landing pipeline holds standing gates: an exclusive lock, gates on the exact tree, a rebase at claim. |
| [0010](0010-embedded-core-desktop-shell.md)                  | The desktop shell is a client of a detached agent process.                                                |
