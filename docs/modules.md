# Modules

Modules are in-process Go packages that provide tools, commands,
and capability seams to omega. Each module implements the
`agent.Plugin` interface and is compiled into the `omega` binary.
There are no separate processes, no JSON-RPC, and no stdio.

For the full list of modules and how to write new ones, see
[harness/README.md](../harness/README.md).

For the module system architecture (Context, Plugin, MountAll),
see [architecture.md](architecture.md).

## The smallest capsule grammar

`developer` is the reference capsule for a surface that needs neither
a seam nor a tool: no `Offer`, no `Provides`, no config section, no
command - a session-attributed spine subscription into a bounded ring it
owns, plus four read-only routes (`GET /developer/captures`,
`/developer/requests`, `/developer/approvals`, `/developer/env`; the wire
is documented in [api.md](api.md), the capsule row in
[harness/README.md](../harness/README.md)). Disabling it removes the
panel tab, its Settings row and its routes together, and the ring stops
filling - the model-call recording itself is not here: the always-on
session-file copy rides `observability`, so a call is on record with this
module off.

## The always-on counterpart

`observability` is the reference capsule for a surface that must stay
on: it carries no `Toggleable` opt-in, so a host cannot disable the
machinery that records what it did. It owns the file logger behind the
`logger` seam, the structured run-event ring, the omega.log tail
(`GET /observability/events`, `GET /observability/logs`) and the
session-file capture copy of every model call. Its whole state is the
bounded rings it owns.
