---
name: review-and-commits
description: Use when you write a commit message or a review finding on omega, or land a card.
---

# Review and commits

Read this part before you write a commit message or a review finding. The full
text is `.agents/COMMIT.md`, `.agents/REVIEW.md` and `docs/release-gate.md`.

## The commit

- **Subject.** `<type>(<scope>): <present-tense summary>` in Conventional Commit form. (`.agents/COMMIT.md`)
- **Log entry.** The second line reads `Log entry: <short evolutionary event>`. (`.agents/COMMIT.md`)
- **Spacing.** Exactly one blank line between the subject, the log entry and the body. (`.agents/COMMIT.md`)
- **Two beats.** The body says what was wrong, then what changed. (`.agents/COMMIT.md`)
- **Capability, not implementation.** No type names, config keys, function names or signatures in the body. (`.agents/COMMIT.md`)
- **Five hundred.** The body targets 500 characters or fewer; a longer body describes implementation. (`.agents/COMMIT.md`)
- **No first person.** No "I", no "we", no "the system"; statements just are. (`.agents/COMMIT.md`)
- **Jabs are rare.** A jab that appears in every commit stops being a jab. (`.agents/COMMIT.md`)
- **Mark each breaking change.** Put `!` after the commit type when a change breaks a setting, an HTTP route, a command or flag, or a stored session. The body of the commit says what breaks. (`.agents/COMMIT.md`)
- **The quality test.** A future version can name what changed, what capability was gained, what weakness was removed and why it was correct. (`.agents/COMMIT.md`)

## The gate

- **Three rounds.** A gate round is one reviewer pass over one diff; a fourth round is forbidden, so stop and card the approach question. (`AGENTS.md`)
- **Round 3 is the new diff.** From round 3 a re-review covers only the lines changed since the last round. (`AGENTS.md`)
- **One tag per finding.** `Important` blocks the merge, `Nit` never blocks, and `Pre-existing` neither blocks nor blames the author. (`AGENTS.md`)
- **No repeats.** A finding posted in one round is never repeated in a later round; the first post stands until it is resolved. (`AGENTS.md`)
- **Incidents become evals.** Every red that burnt a lane once enters `scripts/journeys/regression.list` and runs forever. (`AGENTS.md`)
- **What runs when.** The gate runs `scripts/journeys/run.sh --regression`; the nightly runs the full suite. (`AGENTS.md`)
- **Recipe or pin.** A recipe is for what only the browser can witness; a pin test is for a compile-time shape; a deliberately broken shape stays red. (`AGENTS.md`)

## The reviewer

- **The one-way stamp.** A one-way card carries its class and its receipts, quoted; a missing or summarized receipt is `Important`. (`.agents/REVIEW.md`)
- **The security lens.** Every diff answers whether it touches auth, path handling, subprocess or config writes; a yes without analysis is a finding. (`.agents/REVIEW.md`)
- **The count, then the evidence.** Lead with the count of findings; every finding names file and line, and no evidence comes from a name. (`.agents/REVIEW.md`)
- **Flag the class.** A repeated defect becomes a law line or a lint check; fixes land at the source. (`.agents/REVIEW.md`)
- **What to skip.** Skip generated bundles, `.worktrees/` and `bin/` in review. (`.agents/REVIEW.md`)
