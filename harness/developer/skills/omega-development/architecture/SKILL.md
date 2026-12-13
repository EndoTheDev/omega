---
name: architecture
description: Use when a change touches a layer boundary, a seam, a wire contract or a boot rule in omega.
---

# Architecture

Read this part when a change touches a package boundary, a seam, a wire
contract or the boot. The full text is `docs/architecture.md` and
`docs/api.md`; `AGENTS.md` holds the never-violate rules.

## Layers

- **No layer skipping.** Each layer imports only from the layer directly below it. (`AGENTS.md`)
- **In-process streaming.** `chat` imports internal packages to stream in the process; `serve` exposes everything over HTTP. (`AGENTS.md`)
- **HTTP only for clients.** An external client talks to the HTTP channel and to nothing else. (`AGENTS.md`)
- **No re-exports.** A type is imported from the layer that defines it. (`AGENTS.md`)
- **Three tiers.** `core/`, `agent/`, `llm/` and `api/` never import `harness/*`; `harness/*` imports the framework; `cmd/omega` is the one composition root. (`docs/architecture.md`)
- **The tier gate.** `scripts/gate-deps.sh` enforces the split and allows each `harness` to `harness` edge by name. (`docs/architecture.md`)
- **The census floor.** Delete every capsule and a usable agent with a chat face remains; `agent/api/api_census_test.go` pins it. (`AGENTS.md`)

## Seams

- **Surface and services.** At mount a capsule declares its surface with `api.Register*` and offers its services with `api.Offer(key, svc)`. (`AGENTS.md`)
- **One tenant per key.** A second claim on a key is a boot error. (`docs/architecture.md`)
- **Need keys are closed.** The list is `provider`, `store`, `loop`, `logger`, `compactor`, `prompt` and `approvals`. (`AGENTS.md`)
- **Service keys are closed.** The list is `skills`, `memory`, `trust`, `cron`, `notifications` and `verdicts`. (`AGENTS.md`)
- **Local interfaces.** A consumer declares its own interface for a service; no type in `core` names one, and an owner capsule never names its consumers. (`AGENTS.md`)
- **A new need key is a design event.** Argue it in a card. (`AGENTS.md`)
- **Resolution happens at bind.** A missing supply is the documented floor; a wrong shape stops the start and names the need; never resolve lazily mid-turn. (`docs/architecture.md`)

## Contracts

- **Tool errors are structured returns.** A tool returns `(string, error)`; the error becomes an `IsError` tool result, never a panic into the agent. (`AGENTS.md`)
- **One executor.** The agent loop is the only place a tool executes; the HTTP channel and the CLI loop route every call through it. (`AGENTS.md`)
- **Fresh events channel.** Each run drains a new channel; a second write to a used channel panics. (`AGENTS.md`)
- **`model_name`.** A provider reference uses `model_name`, not `model` or `provider_model`. (`AGENTS.md`)
- **Provider failures are stream events.** `StreamEnd` carries `FinishReason="error"` and `Error`; the channel always closes. (`AGENTS.md`)
- **Sealed interfaces.** Messages and events are sealed, and the code dispatches by type switch on the concrete type. (`AGENTS.md`)

## Posture

- **Binary purity.** `core` carries zero capsule nouns and standard library imports only; `scripts/nm-purity.sh` proves a capsule leaves the binary whole. (`AGENTS.md`)
- **Loopback by default.** The HTTP channel is unauthenticated and `/chat` reaches the shell tools; a wider bind is the `server.bind` opt-in behind the Host/Origin check, a CSRF heuristic, not authentication. (`AGENTS.md`)
- **No secrets in the repository.** `.env` and the home `config/*.yaml` files are gitignored. (`AGENTS.md`)
- **Avoid breaking changes.** Keep a setting, an HTTP route, a command line command or flag, or a stored session stable when a change permits it. (`AGENTS.md`)
- **One map.** A new `AGENTS.md` outside the root is a review finding; its content goes to its mapped home. (`AGENTS.md`)
- **Read the ADR first.** Read the ADR of a settled mechanism before you remove or change it. (`AGENTS.md`)
