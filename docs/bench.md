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
- Run from anywhere inside the checkout: the script resolves the compose file from
  its own folder, and the build context is the checkout root.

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

## The linux window smoke (from source)

The linux window is not a release asset: the release carries one cgo-free binary per
arch, and the window-capable build (`-tags "desktop,gtk3"`, cgo, GTK3 + WebKitGTK) is
built from source when the shell changes. `scripts/desktop-window-smoke.sh <home>
<omega-binary> <log> [screenshot.png]` boots one on the current display and requires a
MAPPED `omega` window at the window's own size - never the unmapped 10x10 helper Wails
keeps for its instance lock - plus a screenshot that carries more than one colour,
because a mapped but blank webview screenshots just as green.

Run it under a virtual display with a tray host on the session bus:

    xvfb-run -a -s "-screen 0 1600x1000x24" dbus-run-session -- bash -c '
      python3 scripts/desktop-sni-watcher.py --timeout 90 > tray.log &
      sleep 1
      bash scripts/desktop-window-smoke.sh "$HOME" bin/omega window.log window.png'

The host logs `registered: /StatusNotifierItem` when the tray item claims
`org.kde.StatusNotifierWatcher`; on a bare session with no host the window must still
open and the missing tray must be one log line, never the boot-failure dialog. The
release workflow no longer runs this gate - `scripts/desktop-package_test.sh` pins that
the linux desktop lane stays retired, so this is the bench a shell change runs by hand.

## The test door (Windows Sandbox)

The factory's test battery can run inside Windows Sandbox: the host stays clean, the
tree and its toolchains are staged into the folder `scripts/bench/windows-sandbox.wsb` maps,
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
the sandbox door runs the code and webui legs only. The journeys regression set runs
in the train battery, against a private lane the pass builds from the merged tree
(`docs/pipeline.md`, "The journeys gate runs before the push") when the host's
`TRAIN_JOURNEYS_LEG=1` switch is armed - never inside the sandbox, and never against
the standing lane.

The receipt is `sandbox-tests\out\<run>\receipt.json`: the run id, the tree's HEAD and
dirty-file count, and one record per gate with its command, exit code, duration, log
file name and the last 20 lines. `<gate>.log` holds the full output and `guest.log` the
transcript. The runner exits 0 only when every gate exited 0; a red gate exits 1 with
the receipt path printed, and a missing receipt inside the budget exits 3.

`scripts/train-pass.sh` reaches the same door through `TRAIN_SANDBOX_TESTS=1` (default
off until a real card proves it green). The Go and webui legs move into the sandbox, the
other legs (the row-menu ratchet, dep law, identity law, the code-health
ratchet, the fence eval, the `-race` probe on touched packages, the embed lane) stay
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
