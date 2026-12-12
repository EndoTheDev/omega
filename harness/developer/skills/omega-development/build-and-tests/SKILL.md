---
name: build-and-tests
description: Use when a change needs a build, a test run or a gate check on omega.
---

# Build and tests

Read this part when you are about to build, test or verify a change. The full
text is `docs/architecture.md` (Development) and `docs/webui.md` (Testing).

## The commands

- **Build all.** `go build ./...` compiles every package. (`AGENTS.md`)
- **Vet all.** `go vet ./...` finds no suspicious construct. (`AGENTS.md`)
- **Test all.** `go test ./...` runs every layer test. (`AGENTS.md`)
- **One script.** `./build.sh`, or `build.bat` on Windows, runs vet, test and build into `bin/`. (`docs/architecture.md`)
- **Webui tests.** `node --test "test/*.test.ts"` from `webui` uses node's built-in runner. (`docs/webui.md`)
- **Dead code.** `npm run knip` from `webui` finds dead exports, files, types and duplicates. (`docs/webui.md`)
- **Stream probe.** `python3 scripts/stream_check.py http://127.0.0.1:8098` reads exit 0 healthy, 1 buffered, 2 no stream. (`docs/webui.md`)
- **Comment density.** `python3 scripts/comment-census.py` prints the per-language totals and the files above the 30% ceiling. (`AGENTS.md`)
- **Run the tests you touch.** Run the relevant tests before you declare done. (`AGENTS.md`)

## The gate rules

- **Never pass `-count=1`.** It bypasses the test cache to hunt flakes; gate runs trust the cache and flake detection is the nightly's. (`AGENTS.md`)
- **Bound a wait to catch a hang.** Use the package's `testWaitTimeout` (30s); a short poll deadline makes a test red on a loaded machine. (`AGENTS.md`)
- **A separate signal decides failure.** The wait bound catches a hang, not correctness. (`AGENTS.md`)
- **One test file per package.** Each non-trivial package leaves a `_test.go` file behind. (`AGENTS.md`)
- **No test framework.** There is none until a reason exists. (`AGENTS.md`)
- **Tests bind at the production boundary.** A test receives the signal shape that production sends; an unwrapped ref proves nothing. (`docs/webui.md`)

## Repairs

- **No lint suppression.** `//nolint`, `eslint-disable` and `@ts-ignore` are review findings, not repairs. (`AGENTS.md`)
- **Suppressions assert nothing.** No errcheck step runs in this pipeline, so a suppression reports a check that does not exist. (`AGENTS.md`)
- **Handle it or discard it.** Correct the error, or discard it explicitly with `_ = f()` and a reason. (`AGENTS.md`)
