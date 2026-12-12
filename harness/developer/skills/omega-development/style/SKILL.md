---
name: style
description: Use when you write a comment, a doc line, a name or public text in omega.
---

# Style

Read this part before you write a comment, a doc line or a public name. The
comment law lives in `.agents/REVIEW.md` and `docs/release-gate.md`; the prose
rules in `AGENTS.md`.

## Comments

- **A comment earns its line.** Keep one only when a competent reader would break the code without it. (`AGENTS.md`)
- **What goes.** Narration of the next line, prose over a self-describing field, restated yaml keys, section banners and commented-out code all go. (`AGENTS.md`)
- **History never lives there.** No card id, no date, no incident narrative, no "proven" or "ruling" or "receipt" citation. (`AGENTS.md`)
- **Machine input is exempt.** `//go:build`, `//go:embed`, a shebang and a tool pragma are not prose. (`AGENTS.md`)
- **Density has a number.** The target is about 10% of nonblank lines repo-wide, near zero in config plumbing; measure it with `scripts/comment-census.py`. (`AGENTS.md`; same text at `docs/release-gate.md`)
- **The test.** Would a competent reader plausibly break this code without the comment? If not, it does not earn its line. (`.agents/REVIEW.md`)

## Words

- **No emoji and no long dashes.** Use a plain hyphen. (`AGENTS.md`)
- **Public docs carry the dash rule.** It applies to `README.md`, `CONTRIBUTING.md` and everything under `docs/`. (`AGENTS.md`)
- **Wrap a bare URL.** A public doc writes `<https://example.com>`. (`AGENTS.md`)
- **Markdown is linted.** (`AGENTS.md`)
- **No diary.** No diary entry and no TODO comment in a law file; keep it factual and contract-focused. (`AGENTS.md`)
- **Names.** A public API uses a descriptive name; a short name is fine for a local variable. (`AGENTS.md`)
- **The glossary names it.** Read `docs/glossary.md` before you name anything in code, docs or UI text; one definition per term. (`AGENTS.md`)

## Keeping the tree true

- **A rename reaches the docs.** A symbol rename does not carry into `docs/` by itself; sync the mapped doc home in the same change. (`AGENTS.md`)
- **One statement of a rule.** A restated rule is a review finding; the copy dies and the original keeps the rule. (`.agents/DESIGN.md`)
