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
