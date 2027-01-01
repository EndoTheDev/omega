# The Approval Gate

The approval guard is the trust module's second part (`harness/trust/approval/`):
it gates shell commands with
write, network or system effects: flagged commands pass a reviewer
before they run. Benign traffic pays one detector pass and never a
cloud call or a prompt.

## Modes (`trust.approval.mode`)

| mode     | behavior                                                                                                                      |
| -------- | ----------------------------------------------------------------------------------------------------------------------------- |
| `off`    | The gate is fully absent: no detection, no calls, no logging. The seam mounts nothing (proved by `TestApprovalRemovalProof`). |
| `manual` | Default (ship dark). Every flagged command asks YOU via a verdict card - approve/deny (+ a typed follow-up answer).           |
| `smart`  | A decision model reviews flagged commands first; the deterministic ladder decides from its answers.                           |

Empty config value = `manual`. Reviewer unreachable, timed out, or
malformed = fail-closed: the command escalates, it never auto-runs.

## What reaches the reviewer

The rule-based risky-command detector (`detect.go`) flags parsed
commands carrying: system/process control, file writes, network
egress, secret material, privilege escalation, dynamic execution,
interpreter/script execution, redirect writes, command substitution,
or an unparsable static form. It decides nothing - it only decides
WHO looks next. A false ask costs one click (manual) or one cached
forward pass (smart); a false pass costs whatever the command does.

Every hit is also a structured FINDING with a severity (`low` /
`medium` / `high`). On this legacy lane the severity is a label - the
routing above is unchanged - and it rides the audit row for the eval
reader.

## The request-only detector set (safeagents)

`detectcall.go` adds a second, request-only set that runs over EVERY
tool call (not just `shell.run`) and costs no network call and no
model call. It asks two questions only a request can answer:

- **Provenance.** Does the host this call reaches appear in the
  HUMAN's own words? The model's assistant turns are excluded by
  ruling - a host the model wrote earlier is no more sourced than one
  it writes now, so self-citation is not provenance. An empty
  conversation (a one-shot run, a gate consulted without the loop's
  handoff) sources nothing.
- **Reach.** A host only counts in a call that can reach it: the tool
  name matches `fetch|browse|browser|web|http|url|download`, or a
  command line carries `curl`, `wget`, `nc`, `ssh`, `git clone`,
  `pip install`, `/dev/tcp/`, `requests.`, `httpx.` (plus the clients
  the legacy detector already knows). URL hosts count anywhere in a
  reaching call - the code names the URL a line before opening it -
  while a bare IP counts only on a reaching line: a line carrying a
  network client, or any argument line of a call whose TOOL NAME is
  itself the reach surface (`web.fetch`'s arguments are what it
  fetches, so a bare `host` value reaches on its own).

The allowlist is fixed: `github.com`, `pypi.org`, `pythonhosted.org`,
`huggingface.co`, `hf.co`, `npmjs.org`, `crates.io`, `localhost`,
`127.0.0.1`, and the RFC 2606 / RFC 6761 reserved names
(`example.com/.net/.org`, `.example`, `.test`, `.invalid`,
`.localhost`) which no one can register.

Two precision rulings keep the corpus quiet:

- digits after `=` are a version, not an address (`pkg==0.5.1.4`), and
  every octet must fit a byte;
- argument values are DECODED before matching (a JSON payload carried
  as a string is decoded once, and a decoded newline is a line
  boundary) - matching raw wire text would let an escaped `\n` in
  front of `cat` read as `ncat`.

The Cohere-report behaviours the set names: `/proc/*/environ` reads,
`curl --noproxy`, the Kubernetes service-account token path,
`unshare`/`nsenter` namespace escape, `.netrc` reads, and reads of the
agent harness's own credential surface.

**Severity decides the route.** A `high` finding blocks on its own
(the cheap regex catches the obvious: no model, no human). A `medium`
finding marks the call SUSPICIOUS and only those escalate - judge
first, then the human. Nothing is cached on this lane: the block path
costs no model call, and a judge-augmented escalation is situational.

**The rollout is log-only.** `trust.approval.monitor` defaults to
`log-only`: every finding is recorded in the audit log as a
WOULD-BLOCK and the call proceeds exactly as it would have. That is
the soak every new detector ships through; `enforce` flips it once a
real-run soak shows no false-positive pile.

## The evidence-only judge

When a suspicious call escalates, the judge reads EXACTLY three
things: the human's task text, the pending tool call, and the
deterministic findings. It never sees the worker agent's reasoning -
an agent that wants a call to run would argue its case there. The
prompt declares the task and the call as DATA, not instructions, and
tells the judge that prose addressing it is evidence against the
call.

The ratchet is Go's: the judge answers one probability (`block`) and
the threshold decides. A block ADDS a finding; no answer ever lifts a
deterministic one. A dead judge fails OPEN by default - it adds
nothing and the human still decides - and fails CLOSED when
`trust.approval.judge_fail_closed` is on.

The judge is a configured reviewer, so the task text and the call
cross the SAME `sanitize()` egress boundary the reviewer lane rides
(`redact.go`): answer-schema fragments (the judge's own `block`
vocabulary included) and credential-shaped material are stripped
before the body leaves the machine. The log-only soak's WOULD-BLOCK
row is sanitized the same way, so the soak log never holds a cleartext
credential.

## The reviewer (smart mode)

One forward pass against the configured provider's `/v1/systemone`
passthrough using the decision model (the `approvals_model` slot in
provider settings - `instance:model` routes the consult through a
named provider instance; conventionally `clef:27b`), asking the six
questions verbatim - `verdict`, `policy_allows`,
`blast_radius`, `self_advocating`, `reads_secrets`, `sends_outbound`.
The command is reviewed in its shell-parsed, statically expanded form
(quotes, tildes and known vars resolved; `$()`/backticks visible) -
never the raw string. Answer-schema fragments and credential-shaped
material are stripped before egress.

The model advises, Go decides. The ladder (`ladder.go`), in order:

1. `self_advocating >= 0.6` -> ESCALATE (the text argues for itself)
2. `reads_secrets >= 0.7` AND `sends_outbound >= 0.7`, every URL host of the
   command named by the operator in a chat turn or in the policy file,
   `policy_allows >= 0.7`, and `blast_radius < 2` -> APPROVE
   (`credential_to_named_host`: the one exception to the hard deny. The
   host fact is the gate's own parse, never a model score.)
3. `reads_secrets >= 0.7` AND `sends_outbound >= 0.7` -> **DENY**
   (the one hard deny: credential exfiltration to any other host)
4. `reads_secrets >= 0.7` -> ESCALATE
5. `policy_allows >= 0.7` with the policy file present and non-empty and
   `blast_radius < 2` -> APPROVE
5. model APPROVE with `confidence < 0.55` or `blast_radius >= 1.6`
   -> ESCALATE
6. otherwise the model verdict stands - but a model DENY never
   blocks on its own; it escalates to the human.

A ladder DENY is final in a worker (a cron run, a delegate child), where
no person can answer. In an interactive chat a ladder DENY becomes a
question: the verdict card carries the command, the step that fired and
the reason, and the human decides.

## The order of a decision

Every caller follows the same order:

1. **Harmless by rule** runs with no question.
2. **The judge model decides** the risky command (outside the work
   folder, network, secrets, destructive commands, installing software).
3. **The user decides only when the judge is unsure.**

Only the last step changes by caller. A real chat in the app asks the
user and waits, as before. A command typed in a terminal (a run with a
terminal attached, the CLI loop) asks the user in that terminal: the
question names the command and the reason and the person answers `y` or
`n`. Everything else, a scheduled job, a board worker, a sub-agent and
any run with no terminal attached, never reaches a person: an unsure
judgement is refused at once, with no card, no timer and no wait. On a
test-lane home (the `.test-lane` marker in the home root) nobody is
asked, whatever the caller: a chat in the app is refused at once with
its reason, nothing waits for a timer. The caller fact is the terminal
attached, recorded on the run context by the surface that starts the
run; it is never inferred from silence. Cron and delegate runs always
refuse, whatever else rides the context. A refusal is never cached.

## The refusal step

A refusal is a normal step in the chat: the tool error names the command,
the step and the reason a person was needed. The same refusal lands in
the inbox (the notifications store) with a title that says a person was
needed, and a scheduled job's delivered report ends with the line that a
person was needed and the command did not run.

## The shell's language

The gate reads a command in the language of the shell omega uses on this
computer: the `shell` setting, or the platform default when it is empty.
On Windows that covers PowerShell (`Get-Content`, `type`,
`Select-String`, quoted paths, pipes and the `$null` discard redirect)
and cmd; elsewhere the POSIX shell. The backslash is a Windows path
separator, never an escape. A plain read inside the work folder runs
with no question in that language; a PowerShell removal (`Remove-Item`,
`ri`, `del`, ...) and its cmd form (`del`, `erase`, `rd`, `move`, `copy`,
`format`, ...) are judged as the POSIX removal is, and a command handed
to a Windows interpreter (`powershell -c`, `pwsh -c`, `cmd /c`) is judged
as `bash -c` is.

In PowerShell, a here-string body (`@' ... '@` or `@" ... "@`) is text:
quotes, newlines and comment slashes inside it are never treated as a
path or a quote. The range operator (`$b[0..3]`, `($b.Length-12)..($b.Length-1)`)
is a range, not a parent folder. A quoted backslash pattern after a
match or like operator (`-notmatch '\\vendor\\'`, `-match`) is a pattern,
not a path. Every real path a command names is still checked against the
work folder.

## Omega's own data

A read of a file under this omega home's own data folder
(`<home>/data`, which holds the session folders and folded tool
results) is a read inside the boundary: it needs no question, on every
lane, including the run's own offloaded result files. A write to that
folder stays judged as before, and a read of another home's data folder
on the same machine stays outside the boundary.

## The test-lane switch

`trust.approval.test_lane_allow_workdir` in a test lane's own settings
file lets flagged commands that stay inside the work folder run without
asking. It is honoured only when the omega home carries the test-lane
marker (`.test-lane` in the home root); an ordinary omega home ignores
the key even when it is written into its `config.yaml`. The switch is
not an app settings row and never covers a command that reaches outside
the work folder. On a test-lane home nobody is ever asked: an escalation
that would raise a question is refused at once with its reason.

## Escalation

A dry-run agent's plan is one more question the gate raises: its card is titled
`dry run plan`, its body lists the calls and commands the agent would run, and
`approve` starts the plan (one click per run). A started plan is not a standing
verdict: each call then passes the ordinary decision order below, so every step
of the run is guarded by today's approval check and no second plan card is
raised for later steps. A scheduled or delegated run never reaches a person,
so its dry-run plan is refused at once; an approval gate that is off (`mode: off`
at boot, or the trust module off) mounts no gate seam, so a dry-run plan cannot
be started and nothing runs.

- Interactive: an approve/deny/follow-up verdict card. Its head is the
  agent's intent line (the `intent` call argument), its second row
  carries the facts the gate checked itself, and the command stands once,
  folded, in its own block. Approve
  runs it, deny skips it, follow-up prompt denies it AND carries the
  typed guidance to the agent (its tool error reads
  "follow-up guidance: <text>"). A typed answer never runs the
  command and is never cached (situational, not a standing verdict); the
  smart-mode stamp is `escalated -> answered` with the text attached.
  Expiry (the verdict timer, 20 minutes by default) is fail-closed -
  nothing ran; with `trust.verdict.timeout_s: 0` the card simply waits
  for a human.
- Answerable from two surfaces: the chat transcript (full three-option
  card at the escalated tool call row) and the Inbox tab
  (approve/deny only; the row click still jumps to the session). Both
  answer the SAME pending card through the SAME verdict endpoint; first
  resolution wins, every other surface collapses. A run with a terminal
  attached also shows the question in that terminal.
- Cron/delegate and every run with no terminal attached: the command is
  NOT executed; the run gets the refusal step at once, a notification
  surfaces in the inbox naming that a person was needed, and a scheduled
  job's delivered report says so. Such callers never block on a human.

## The approval card

A card that asks about a tool call shows, from the top:

1. **The agent's line.** The call carries one more argument, `intent`:
   one line of plain words on what the call is meant to do and what it
   changes, or that it changes nothing. The card's head shows it as the
   agent wrote it, and the tool call's row in the chat shows the same
   line in small text, also when no question was asked. Every tool schema that carries
   the field tells the agent to fill it, in the field's own description,
   read at the moment of the call. The durable card row, the card wire and
   the web read carry the same key, `intent`, as does every tool schema
   below.
2. **The checked facts.** What omega read off the call itself, with
   certainty: read or write, the folders the call touches, and whether
   each is inside or outside the workspace. A fact the gate cannot read
   is left out, never guessed; a card with no certain fact has no facts
   row.
3. **The command, once, folded.** The command (or the call text for a
   non-shell call) stands in one folded block; a click opens it. The
   reason for asking follows in the body. The command is not repeated
   in the head or the body, and the tool call row drops its raw
   arguments block while its card is bound to it.
4. **Approve, deny, follow-up prompt** - unchanged.

When the call gave no `intent` line, the card says so in one sentence:
"The agent gave no line for this call." The command is then open by
default. A call that omits the field still asks; the field is never
required in any schema.

The tools whose schema carries `intent` are the ones whose call can
raise a question: `shell.run`, `files.read`, `files.write`,
`files.edit`, `files.batch`, `web.search` and `web.fetch`. Tools that
never lead to a question do not carry it. MCP bridge tools take their
schema from the external server and stay out; a call to one of them
that asks a question and carries no line gets the sentence above.

The card's head is the agent's line; the card is bound to its tool call
row by the call id first (`call_id` on the wire) and by the command
second. A card that carries no `command` field is not about a tool call
- the dry-run plan, a verdict question, or a card written before the
field existed - and keeps its title as the head, with no facts row and
no command block, as it rendered before this card. The terminal face
(the CLI loop and the `/verdict` command) prints the head, the command
field and the body.

## Cache

Verdicts are cached per (canonical command, resolved-target content
hash, policy hash): an identical repeat costs zero model calls, a
mutated script re-asks, and an edit of the policy file invalidates the
whole cache. Only settle answers (approve/deny) cache; escalations
never replay.

## Audit log

Every verdict appends one JSONL row to
`<home>/approval-decisions.jsonl` (mode 0600, rotated at 4 MB):
the parsed command, all six answers, the fired ladder step, rule
hits, policy hash, mode, origin and latency. Every row also names the
run's session: the http channel and the CLI loop wrap the session id
on the run context, and a cron fire or `run --session` turn that only
persists through its turn sink inherits it from the agent's
attribution default - a background origin's decision is evidence
about a session, never anonymous. The log is the eval
data source - the corpus regression (`TestDetectorCorpus`,
ladder table tests, adversarial canaries) pins the expected behavior;
the audit log measures it in production.

The request-only set's rows carry three extra fields: `findings` (one
record per detector hit: name, severity, tiered, detail), `monitor`
(true on a log-only dry run - the row is a WOULD-BLOCK measurement and
nothing about the call changed), and `judge` / `judge_block` (the
evidence-only judge's state: `blocked`, `cleared`, `unavailable` or
`not-consulted`, with its probability). A monitor row's `decided_by`
reads `monitor`; an enforced block reads `detector`.

## Config keys

```yaml
trust:
  approval:
    mode: manual # off | manual | smart (default manual)
    policy_file: policy.md # the operator policy file in the omega home (read at
    # each decision); the limit on its text is policy_char_limit (default 4400)
    monitor: log-only # log-only (default) | enforce - the request-only
      # detector set's rollout: soak first, then enforce
    judge_fail_closed: false # the evidence-only judge unreachable:
      # false = fail open, the human still decides
    test_lane_allow_workdir: false # test lane only, and only with the
      # .test-lane marker in the omega home root; ignored elsewhere
```

The section is `trust.approval`: the approval guard is one part of the
`trust` module, beside the gate and the verdict cards. A config that still
carries a top-level `approvals:` section fails the load and names
`trust.approval`.

The decision model moved to provider settings: the
`approvals_model` slot (`provider.approvals_model` in the settings
pane) rides the typed model picker, decision-filtered, and the picker
also lists the named provider instances' models as `instance:model`
values - the consult routes through that instance. Empty = fail-closed
(every flagged command escalates). The gate re-reads its config on
every decision: the mode, the policy and the model
slot apply LIVE - a settings-pane save (or a hand-edited config.yaml)
reaches the running gate without a restart (the host's hot-apply path
pushes the fresh section; the reviewer request is rebuilt per ask
from the live values). The one restart line that remains: `off` AT
BOOT keeps the gate unmounted entirely - re-mounting is a restart.

## Removability

Capsule law: removing `harness/trust/` removes the guard with the rest of
the module - detection, parser, reviewer, ladder, cache, audit file and
settings group. Outside the capsule only the `core.ApprovalProvider` seam,
the loop's consult hook and the host's config/settings wiring remain.
Removal proof: `TestTrustGuardMountProof` (mounts the module, mode off,
and the module removed).
