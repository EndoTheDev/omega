# The Linux bench

One command proves the linux binary built from this checkout boots on a fresh home, serves
the webui, runs a conversation and keeps a setting across a restart, inside a throwaway
container. On the Pi that is a native arm64 build; on an x86 host, amd64 from the same tree.
It exists to catch container-only and fresh-home-only failures: a missing
SPA bundle, a Host guard rejecting a published port, a settings write that never
reaches `config.yaml`.

It is not a CI gate and not a substitute for the Go suite. The provider is the
deterministic mock, so no receipt ever depends on a live model.

## Prerequisites

- Docker with the Linux engine: Docker Desktop on Windows or macOS, or Docker Engine on a Linux host.
- Host port 18099 free. It is pinned because the image bakes `server.public_hosts`.
- Run from the repository root: the compose build context is the checkout.

## Run it

    bash scripts/bench-run.sh

On the Pi, from the dev machine:

    ssh pibtw 'cd /home/endo/dev/omega && git pull --ff-only origin dev && BENCH_OUT=/home/endo/dev/bench bash scripts/bench-run.sh'

That checkout is the host's own dev clone, owned by endo - not a bench-owned copy. The
pull is --ff-only and names its remote: it fast-forwards the tree and leaves its
branches and stash alone. Naming `origin dev` matters because that clone's `dev` carries
no upstream, so a bare `git pull` stops with "no tracking information for the current
branch".

Receipts land in `${BENCH_OUT:-D:/dev/bench}/<run-id>/`; override the root with
`BENCH_OUT`. Always set BENCH_OUT on a Linux host: the built-in default is a Windows
path, and an unset root writes a stray D: directory into the checkout. The run id is
also the compose project suffix, so a stuck run is easy to reap:
`docker compose -p omega-bench-<run-id> down -v`.

## Where it runs

The canonical host is the Pi's Docker engine (pibtw, aarch64). Containers isolate from
the engine that runs them: a bench run creates only its own compose project - no volume,
no custom network - and removes them at the end, so the Pi's own stack is untouched. The
Pi's containers (its website, its keypool proxy) are separate projects on the same
engine, and production omega runs as a systemd user unit outside it. The published port
binds 127.0.0.1 on the host, so a run opens nothing to the tailnet or the internet.

Read a Pi run's receipts back over ssh:

    scp -r pibtw:/home/endo/dev/bench/<run-id> ~/bench-receipts/

A run is on demand only. Nothing schedules it, and no run starts while a deploy is in
flight: the Pi serves production, and 18099 is also the deploy's copy-boot port, so a
run and a deploy cannot hold that port at once.

Division of labor: the Windows machine proves Windows things (the desktop, the sandbox,
dev work); the Pi proves Linux things (this bench, and native arm64 from the same tree).

## The desktop asset bench

`scripts/desktop-bench-linux.sh <omega-<version>-desktop-linux-<arch>.tar.gz> [arm64|amd64]`
runs the PACKAGED asset - the file a user downloads, not a dev build - inside one
throwaway container on this host's engine, from the repository root:

1. extract the tarball and run its `install.sh` for real,
2. require the installed binary, the `~/.local/bin` link, the app-menu entry (with the
   window's own `Exec`) and the icon,
3. `omega desktop --headless-health` against a fresh seeded home and require
   `"status":"ok"`,
4. serve that home and require `/settings` to carry the three window knobs and
   `desktop.instances`, and `/instances` to answer,
5. `xvfb-run -a -s "-screen 0 1600x1000x24" dbus-run-session` boots the window twice.
   First with `scripts/desktop-sni-watcher.py` holding `org.kde.StatusNotifierWatcher`
   on the session bus: the shell must register its item (the host logs
   `registered: /StatusNotifierItem`) and `xdotool` must find a MAPPED `omega` window at
   the window's own size - never the unmapped 10x10 helper Wails keeps for its instance
   lock. `window.png` is the visual receipt and it must carry more than one colour,
   because a mapped but blank webview screenshots just as green. Then on a bare session
   with no host: the window must still open and the missing tray must be one log line,
   never the boot-failure dialog,
6. `uninstall.sh` and require the link, the entry, the icon and the tree gone.

On the Pi, the same command the deploy uses:

    ssh pibtw 'cd /home/endo/dev/omega && BENCH_OUT=/home/endo/dev/bench \
      bash scripts/desktop-bench-linux.sh dist/omega-v0.19.2-desktop-linux-arm64.tar.gz arm64'

A bare Xvfb session has no StatusNotifier host, so the tray registers its D-Bus object
and is not drawn - that is the container's limit, not the asset's. The window, the
settings section and the instance list are the parts this bench can prove. It is not a
CI gate: the release workflow runs the same shape on native runners, and red there means
no release.

## The test door (Windows Sandbox)

The factory's test battery can run inside Windows Sandbox: the host stays clean, the
tree and its toolchains are staged into the folder `bench/windows-sandbox.wsb` maps,
and the receipt comes back there. The Wails shell stays the one thing proven on the
native machine - the sandbox has no WebView2 runtime, which is what the smoke's
fallback box records.

At logon the sandbox runs `sandbox-tests.ps1 -Guest`: a pending spec means the battery,
no spec hands over to `sandbox-smoke.ps1`, so opening the sandbox by hand still proves
the desktop boot. An unattended run does not use that door: a logon command only fires
for an interactive sign-in, which a worker session does not have. The runner drives the
sandbox through the `wsb` CLI instead - `start` (the config string carries the .wsb's
`Networking` and `MemoryInMB`), `share` the bench folder, `exec` the guest script as the
sandbox's SYSTEM account, `stop` - because the CLI is the one surface that returns a
guest exit code. The classic Windows Sandbox build without `wsb.exe` is refused by name
rather than silently gated natively. The host copies the runner and the smoke into the
mapped folder, so the copy the guest loads is the one in the tree. The `.wsb` carries
`MemoryInMB` 8192: the Go suite runs its packages in parallel, and the battery is
proven at that size.

    powershell -NoProfile -ExecutionPolicy Bypass -File scripts\sandbox-tests.ps1 `
      -Worktree D:\Code\omega\.worktrees\<task> -Gates go-vet,go-test,webui

A run stages `sandbox-tests\runs\<run>\tree` (the worktree minus `.git`, `bin/`,
`dist/` and `node_modules`), mirrors the Go toolchain, node, the Go module cache,
`webui\node_modules` and the host toolbox the suite shells out to (`python3` and the
coreutils `cat` that `harness/mcp` starts as a stdio server) once under
`sandbox-tests\`, writes the spec, starts the sandbox, shares the folder in, runs the
guest, and stops the sandbox. Mirrors are reused across runs; `-RefreshToolchain`
forces them, and a changed `go.sum` refreshes the module cache. One run at a time
(`sandbox-tests\run.lock`).

Gates are named, not free text: `go-vet` (`go vet ./...`), `go-test` (`go test ./...`)
and `webui` (`node --test "test/*.test.ts"` in `webui\`). Journeys are not on the list:
they are CI-owned and run nowhere locally, sandbox or not.

The receipt is `sandbox-tests\out\<run>\receipt.json`: the run id, the tree's HEAD and
dirty-file count, and one record per gate with its command, exit code, duration, log
file name and the last 20 lines. `<gate>.log` holds the full output and `guest.log` the
transcript. The runner exits 0 only when every gate exited 0; a red gate exits 1 with
the receipt path printed, and a missing receipt inside the budget exits 3.

`scripts/train-pass.sh` reaches the same door through `TRAIN_SANDBOX_TESTS=1` (default
off until a real card proves it green). The Go and webui legs move into the sandbox, the
other legs (the row-menu ratchet, dep law, identity law, the code-health gocyclo
budget, the fence eval, the `-race` probe on touched packages, the embed lane) stay
native, and the receipt path rides the gate log. A host without PowerShell reds that
flag loudly rather than silently gating natively.

`bash scripts/sandbox-tests_test.sh` is the door's own witness: the refusals before
staging, a red gate reported as a failure, and the receipt parsed as JSON. It needs
PowerShell and python3, so it SKIPs on the Linux lane like the other Windows witnesses.

## Receipts

| file                             | what it proves                                                            |
| -------------------------------- | ------------------------------------------------------------------------- |
| `00-meta.txt`                    | the tree, base image, tool versions and built image digest the run tested |
| `01-build.log`                   | the linux binary built from this checkout                                 |
| `02-health.json`                 | `omega serve` came up on a fresh home and reported healthy                |
| `03-webui.html`                  | the committed SPA bundle is served                                        |
| `04-entry.txt`                   | the entry script the shell loads is fetchable                             |
| `05-chat.sse`                    | one mock round trip: session, tool call, answer, stop                     |
| `06-settings.json`               | a settings write was accepted                                             |
| `06-settings-readback.json`      | the same knob reads back the new value                                    |
| `07-config.yaml`                 | the value landed in the container's `config.yaml`                         |
| `08-settings-after-restart.json` | the value survived a process restart                                      |
| `09-serve.log`                   | the server log of the run                                                 |
| `10-residue.txt`                 | no container, volume or network survived                                  |
| `11-sessions.json`               | the home started fresh: one session, the run's own                        |

`RESULT.txt` is the verdict: one PASS/FAIL line per assertion plus the receipt it rests
on. The script exits 0 only when every line passes.

## Limits

- Fixed host port 18099 and one run at a time; a second run waits for the port to free.
- CLI and pty flows, TUI scripts, update staging and published multi-arch images are out of scope.
