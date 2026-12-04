# REVIEW.md

The reviewer lens law. Workers and the review pass both load this:
workers so a diff fails these checks before review, reviewers so
findings land in one shared shape. The factory skill points here as
the single authority - this content lives nowhere else.

## What failure looks like (per area)

Each block names a class this repo has actually shipped:

- **webui** - renders wrong, throws on tab switch, drifts from the
  iconset law (icon or size), mode/class drift between shell and
  module UI, bundle stale vs source (the embed-lane miss: source
  edited, static/ never rebuilt).
- **Go core/agent** - blocks the agent loop, races the config lock,
  leaks goroutines or zombies, blocks a pipe on a grandchild kill.
- **harness** - corrupts state when a crash lands mid-write, bakes
  config at mount instead of reading it live (the snapshot class)
  escapes the capability jail.
- **docs** - lies: a stale claim contradicted by code. Or restates
  a law that already lives elsewhere.

## Finding tags

Every finding is tagged at post:

- `IMPORTANT` - blocks the merge.
- `NIT` - never blocks a merge.
- `PRE-EXISTING` - present at the merge-base; the card did not
  introduce it. Never counted against the author. Does not block
  the card.

## One-way doors

The dispatch guard classifies every ready card from its declared `FILES:`
surface against `scripts/oneway-paths.txt` and stamps one-way cards: the card
(or the guard's comment) carries `one-way <class>` and `receipts-owed: <names>`.
On a two-way card both are absent and this section changes nothing - there is
no light pass.

The classes are closed: `store-format`, `api-shape`, `security`, `dependency`,
`funnel-spine`, `home-config` - plus `unprovable`, a card that declares no
surface at all. `<names>` map to these receipts:

- `fixture-boot-merge` - the merge battery booted the candidate binary over
  `harness/store/testdata/fixtures/legacy-*.sqlite`: health at the candidate
  version, source archived, known-broken row byte-equal. The train prints it
  on a store-format landing, and the landing is `SOAK-DUE`.
- `route-diff` - the route files' `HandleFunc`/`RegisterRoute` lines diffed
  across the landing, in the merge comment. `compat-read` - which client
  breaks across a rolling update, and the answer.
- `security-read` - the before/after paragraph: who could do what, who can do
  what now, what still stops the rest (file:line), and the test that pins the
  new refusal.
- `gomod-diff` - `git diff <base>..HEAD -- go.mod` plus the smallest-module
  justification. `matrix` - the build matrix it must survive (CGO off,
  windows/linux/macos, arm64+amd64).
- `dispatch-suite` - `bash scripts/factory-dispatch_test.sh` green.
  `verdict-delta` - what a guard verdict now says that it did not say before.
  `workflow-run` - the run of the changed workflow, when
  `.github/workflows/` is in the surface.
- `config-read` - a previous release's `config.yaml` still LOADS on the
  candidate. `config-fixture-owed` is the standing post-tag debt, not the
  card's to close.
- `files-surface` - owed by a card with no `FILES:` line; the fix is a
  declared surface, not a receipt.

The verdict gate: on a one-way card a verdict cannot read APPROVE until every
named receipt is present on the card and QUOTED, not summarized. A missing or
summarized receipt is `IMPORTANT` - no new tag, and `IMPORTANT` already blocks
a merge.

Round law: on round N>1 a receipt is re-checked only when the surface it
measures changed; otherwise the no-repeat rule stands and the receipt holds.

A card touching `.agents/` (`REVIEW.md`, `DESIGN.md`, `COMMIT.md`,
`ISSUES.md`) is a law change and routes to main's deliberate pass - no class
is attached. A card carrying both a one-way class and a `.agents/` edit carries
both stamps.

## Security lens

Every diff answers one question in the review comment: does the
change touch auth, path handling, subprocess, or config writes? A
yes without analysis is itself a finding. (Receipt: unauthed PUT
/settings hot-setting provider.instances survived to a retroactive
audit on 2026-11-07. This lens exists so review catches it, not a
later audit.)

## Review comment shape

- Lead with a count: `3 findings: 1 important, 2 nits`. Nothing to
  fix is said plainly: `Nothing to fix.`
- Evidence rule: every finding names file + line. No guesses from
  names.
- Flag the CLASS, not the instance: a repeated defect becomes a law
  line in this file or a lint check. Fixes land at the source.

## Comment lens

Source comments obey the comment law in `docs/release-gate.md` (A
comment earns its line; history never lives in source comments). Two
findings fall out of it, both cheap to check and both real:

- A new comment that only narrates the next line, restates a
  self-describing struct field or yaml key, or divides sections with a
  banner is a `NIT`. Say it once; do not relitigate style.
- A new comment carrying a card id (`t_xxxxxxxx`), a date, an incident
  narrative, or a "proven"/"ruling"/"receipt" citation is `IMPORTANT`.
  That record belongs in the commit message, the card body or the vault
  Log - never in the file every future refactor has to drag along.

The test for keeping one: would a competent reader plausibly break this
code without the comment? If not, it does not earn its line.

## Reviewer scope

Skip in review: generated bundles, `.worktrees/`, `bin/` (tracked
skills data excepted).

---

Pattern adapted (ideas, not expression) from the Claude Code team's
review writeup: <https://claude.dev/blog/solving-code-review-at-anthropic>
