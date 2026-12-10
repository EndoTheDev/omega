# Ω omega

![Go Version](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go)
![License](https://img.shields.io/badge/license-MIT-blue)
![Status](https://img.shields.io/github/v/release/EndoTheDev/omega)
[![Sponsor](https://img.shields.io/badge/sponsor-ko--fi-FF5E5B)](https://ko-fi.com/endothedev)
[![Sponsor](https://img.shields.io/badge/sponsor-GitHub-ea4aaa?logo=github)](https://github.com/sponsors/EndoTheDev)

omega is an AI assistant that reads files, runs
commands, and edits code. It talks to LLM providers (Ollama, OpenAI,
Anthropic) and streams responses in real time. Single binary, three
faces: a plain CLI agent loop (first run walks you through setup), a
served webui, and a native desktop app for Windows and macOS - persistent
sessions, context compaction and the in-process module system in all
three. No screen furniture in
the terminal: the browser, or the desktop window, is the app.

![the omega desktop app - sessions, chat and the code explorer](docs/screenshots/desktop-app.png)

The web interface is a VS Code-style dock: draggable panes with
honest per-pane floors, live-streaming chat with retry and image
attachments, sessions with search and pinning, settings, cron,
logs, a file manager with image previews, a terminal pane, an
embedded browser, the approval gate and a kanban board - all
embedded, no separate frontend to
run (`omega serve`). Conversations branch: every retry is a sibling
variant you can switch between. The desktop app and the webui can also
connect to other omega instances and switch between them live, each
connection showing its own health. Agents can ask mid-run via verdict
cards (single- or multi-choice, or free text), risky shell commands
pass the approval gate, finished tasks land in the notifications feed, chats can be
ephemeral (in-memory only, nothing on disk), and multiple named
agents run side by side.

> **Warning:** The shell tool executes commands the LLM generates with
> no sandboxing. Use Ollama for sensitive work - cloud providers
> receive file contents and command output.

## Community

Join the [Discord](https://discord.gg/vQvHrHWkbx) for release announcements and discussion.

## Quick Start

```bash
git clone https://github.com/EndoTheDev/omega.git
cd omega
./build.sh        # or build.bat on Windows
bin/omega         # first run walks you through the setup wizard:
                  # provider, model, api key -> writes bin/config.yaml
```

Or install via `go install`:

```bash
go install github.com/EndoTheDev/omega/cmd/omega@latest
```

`go install` puts the binary in `~/go/bin` (or `$GOBIN`) - add it to PATH
if it isn't already:

```bash
export PATH="$HOME/go/bin:$PATH"   # add to ~/.bashrc or ~/.zshrc
```

Releases also ship one prebuilt binary per OS (with the webui
embedded) at [github.com/EndoTheDev/omega/releases](https://github.com/EndoTheDev/omega/releases).

Windows: `omega-vX.Y.Z-windows_amd64.zip` holds one image. Double-click
`omega.exe` and the app window opens (tray control, the setup wizard on
first run); run `omega` in a terminal and the same exe attaches to that
console and runs the CLI. `install.ps1` inside the archive adds the Start
Menu entry and an uninstall entry. The `-windows-desktop` archive retired
at 0.19.6.

Linux: `omega-vX.Y.Z-linux_amd64.tar.gz` (`linux_arm64` for 64-bit ARM).
Unpack it, run `omega setup`, then `omega serve` and open the address in a
browser. The `-desktop-linux` archive retired at 0.19.6: the window is a
from-source build (`go build -tags "desktop,gtk3"`), because a
WebKitGTK-linked binary cannot be the one binary a headless server runs.

The macOS desktop ships too: `omega-vX.Y.Z-desktop-darwin-arm64.zip` for
Apple Silicon, `desktop-darwin-amd64` for Intel. The app is unsigned - the
first launch is right-click > Open (the archive's `install.txt` carries the
steps); the darwin server archives ship as always
(`omega-vX.Y.Z-darwin_arm64.tar.gz`).

### Runtime layout & update

omega's home is the executable's directory (override with `OMEGA_HOME`).
Installed into a `bin` directory (`go install`, `~/.local/bin`), the home
moves to `~/.omega` - config, example configs, the session store and logs
live there. Update an installed copy with:

```bash
omega update
```

## Architecture

```txt
HTTP channel -> agent (loop + tools) -> llm (provider streaming)
```

| Layer | Responsibility                                                  |
| ----- | --------------------------------------------------------------- |
| Agent | Multi-turn loop, tools, compaction, harness capsules            |
| LLM   | Ollama + OpenAI + Anthropic streaming                           |
| CLI   | Entry point, CLI agent loop + setup, config loading, trust gate |

See [docs/architecture.md](docs/architecture.md) for details.

## Modules

All modules are in-process Go packages under `harness/`. See
[harness/README.md](harness/README.md) for the full list.

## Documentation

| Topic            | File                                               |
| ---------------- | -------------------------------------------------- |
| CLI              | [docs/cli.md](docs/cli.md)                         |
| Desktop app      | [docs/cli.md](docs/cli.md) (the `omega desktop` command) |
| Configuration    | [docs/configuration.md](docs/configuration.md)     |
| HTTP API         | [docs/api.md](docs/api.md)                         |
| Web UI           | [docs/webui.md](docs/webui.md)                     |
| Approval gate    | [docs/approvals.md](docs/approvals.md)             |
| Extensions       | [docs/modules.md](docs/modules.md)                 |
| Extension SDK    | [docs/sdk.md](docs/sdk.md)                         |
| Project Trust    | [docs/project-trust.md](docs/project-trust.md)     |
| Architecture     | [docs/architecture.md](docs/architecture.md)       |
| Design decisions | [docs/adr/README.md](docs/adr/README.md)           |
| Landing pipeline | [docs/pipeline.md](docs/pipeline.md)               |
| Review gate      | [docs/release-gate.md](docs/release-gate.md)       |
| Troubleshooting  | [docs/troubleshooting.md](docs/troubleshooting.md) |

## License

[MIT](LICENSE)
