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
records-file copy rides `observability`, so a call is on record with this
module off.

## The always-on counterpart

`observability` is the reference capsule for a surface that must stay
on: it carries no `Toggleable` opt-in, so a host cannot disable the
machinery that records what it did. It owns the file logger behind the
`logger` seam, the structured run-event ring, the omega.log tail
(`GET /observability/events`, `GET /observability/logs`) and the
records-file copy of every model call (`data/records/<chat>.jsonl`). Its whole
state is the bounded rings it owns.

## A module's own skills

A capsule can bring skills with it. At mount it resolves the `skills`
service and hands the provider its skill folder and its own name; at
dismount it withdraws them. The consumer declares the face it uses -
no core type exists for it:

```go
type skillContributor interface {
	ContributeSkills(module string, root fs.FS) error
	WithdrawSkills(module string)
}
```

- `root` holds the skill folders - the same shape as a user skills
  directory: `<name>/SKILL.md` with frontmatter and a body, beside its
  linked files. Every folder under `root` that holds a `SKILL.md` is
  one skill, named by its folder, the main folder first; a part may sit
  below its skill (`<name>/<part>/SKILL.md`) and stands as its own
  skill. A `SKILL.md` at `root` itself is a mount-time error. The
  shipped shape is `//go:embed` plus `fs.Sub`; a directory path works
  too.
- The set is read once, at mount. A module that changes its files
  re-registers: a second call replaces the module's set.
- The skills stand in `omega skills list`, in the Available Skills part
  of the system prompt and behind `skills.read`, beside the user's own
  skills. A user skill wins a name it shares with a module skill, and
  the `allow` and `disabled.skills` folds apply to both alike.
- They are read-only: `skills.write`, `skills.update`, the tab's save
  and the delete and archive routes refuse them, and the refusal names
  the module.
- They leave with the module: its `Dismount` calls `WithdrawSkills`, so
  a capsule that brings skills implements `agent.Dismounter`.
