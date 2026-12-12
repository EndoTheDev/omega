---
name: modules
description: Use when a change adds, changes or removes a capsule in omega: its mount, its routes or its skills.
---

# Modules

Read this part when a change adds, changes or removes a capsule. The full text
is `docs/modules.md`, `docs/architecture.md` and `harness/README.md`; the
removal recipe is `docs/removing-a-module.md`.

## The contract

- **Plugin contract.** Every extension implements `agent.Plugin`: `Name`, `Provides`, `Requires` and `MountWithAPI`. (`AGENTS.md`)
- **One mount path.** The host calls `MountAllAPI` at startup; it is the only mount path and the loop reads from `Context`. (`AGENTS.md`)
- **Mount order is declared data.** A mount that reads another capsule's seam needs a `Requires()` edge naming it. (`AGENTS.md`)
- **Topo sort only.** `MountAllAPI`'s topoSort is the only order; a slice position in `buildPlugins()` is a tiebreak with no dependency meaning. (`AGENTS.md`)
- **Goroutine fence.** A module registers its Start and Stop handles on `Context.RunGroup`; Mount never starts background work. (`AGENTS.md`)
- **Lifecycle order.** The host calls Start after the mount commit and StopAll walks the handles in reverse; a blocking Start is a fence violation. (`AGENTS.md`)
- **Import law.** A module imports `core/` for contracts and `agent/` only for the loop runtime and its helpers. (`AGENTS.md`)
- **No module imports another.** Shared shapes live in `core/`; `api/` is the shell ring, so a module may import it. (`AGENTS.md`)

## To add one

- **The recipe.** Create `harness/<name>/` with `<name>.go`, `plugin.go` and `<name>_test.go`, and register it in `buildPlugins()`. (`AGENTS.md`)
- **Say what it is.** Declare the surface and offer the supply in `MountWithAPI` with `api.Register*` and `api.Offer`. (`AGENTS.md`)
- **Full steps.** `harness/README.md` is the extension authoring guide. (`AGENTS.md`)
- **Tool merge.** Extension tools merge into the registry at run time; a built-in tool wins a name conflict. (`AGENTS.md`)

## To toggle or remove one

- **The tier law.** A capsule is toggleable unless it sits in the always-on tier: observability, prompt and notifications. (`AGENTS.md`)
- **The switch removes the surface.** Disabling a capsule removes its panel tab, its Settings row, its routes and its skills together. (`docs/modules.md`)
- **Module REST.** A capsule registers its routes with `api.RegisterRoute`; `api/module_routes.go` serves them from the live `Context`. (`AGENTS.md`)
- **A module-rooted miss answers 404.** A path of an absent module rides the SPA catch-all; only store and settings keep a 501 guard. (`AGENTS.md`)
- **Deletability is the test.** Removing a module folder removes the feature from source and binary; `scripts/nm-purity.sh` is the proof. (`.agents/DESIGN.md`)
- **The bar owns the UI.** A removed capsule drops its manifest entry and the shell hosts nothing; no alias keeps the feature alive. (`.agents/DESIGN.md`)
- **The recipes.** `docs/removing-a-module.md` and `docs/migrating-a-module.md` hold the steps. (`AGENTS.md`)

## A module's own skills

- **Contribute at mount, withdraw at dismount.** A capsule that brings skills hands the `skills` service its folder at mount and removes it in `Dismount`. (`docs/modules.md`)
- **The folder shape.** A skill is `<name>/SKILL.md` with frontmatter and a body; a part sits below it at `<name>/<part>/SKILL.md`. (`docs/modules.md`)
- **Read-only.** Every write verb and route refuses a module skill and the refusal names the module; a user skill wins a shared name. (`docs/modules.md`)
- **The set is a snapshot.** The files are read once at mount; a module that changes them contributes again. (`docs/modules.md`)

## The http_channel capsule

- **Persistence order.** user, then assistant with text and thinking and calls, then tool results, then assistant; an old baked session is never rewritten. (`AGENTS.md`)
- **List rows.** Pinned, read or archived never touches `updated_at`. (`AGENTS.md`)
- **Detached runs.** A disconnect never cancels a run; a mid-turn send parks as a steer row with 202. (`AGENTS.md`)
- **Run limits.** One live run per session holds for run starts, and `server.run_timeout` ends a hung run. (`AGENTS.md`)
- **Test split.** Pure logic tests go in `server_pure_test.go` and handler tests in `server_test.go`. (`AGENTS.md`)
- **SPA-affecting change.** It ships the built `static/` output; `scripts/embed-lane.sh` owns those commits at merge time. (`AGENTS.md`)
