---
name: omega-development
description: Use when work touches omega code, docs or the web interface: the map of the rule set and the part to read.
---

# omega-development

The rules for work on omega, as one set of skills. Read this page first. It
sends you to the part that holds the rule for the task in front of you.

## When to use

- **Before a change to this repository.** Read the part for the area before you write code, a commit message or a document. (`AGENTS.md`)
- **When a rule here looks wrong.** The source file wins, and a newer ruling wins over an older file; name both on the card. (this set's design brief)
- **When no part looks right.** Name the task and the file it changes; the table below names the part. (this set's design brief)

## The parts

| The task in front of you | Part to read |
| --- | --- |
| A package boundary, a seam, a boot rule, the layer table | `architecture/SKILL.md` |
| A build, a test run, a gate command, a flake | `build-and-tests/SKILL.md` |
| A new, changed or removed capsule; a mount, a toggle, a route | `modules/SKILL.md` |
| A webui, SPA, theme, dock or panel change; a served-page check | `web-interface/SKILL.md` |
| A commit message; a review finding; a landing | `review-and-commits/SKILL.md` |
| A comment, a doc line, a name, a dash | `style/SKILL.md` |

## The sources

- **The law.** `AGENTS.md` is the worker map and the law until a newer one lands. (`AGENTS.md`)
- **The long form.** `docs/` holds the detail: `architecture.md`, `cli.md`, `api.md`, `webui.md`, `release-gate.md`, `modules.md`. (`AGENTS.md`)
- **The lens.** Workers and reviewers both load `.agents/COMMIT.md`, `.agents/REVIEW.md` and `.agents/DESIGN.md`. (`AGENTS.md`)

## How a part is written

- **One rule per line.** Each rule is one line and at most 50 words, in simplified technical English. (this set's design brief)
- **A rule and a pointer.** A part holds the rule and names its source file; it never copies a document from `docs/`. (this set's design brief)
- **No made-up rule.** A rule here is a rule of a source file, shortened; a new rule needs a card. (this set's design brief)
