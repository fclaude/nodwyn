# Bounded supervised runs

`nodwyn run` is a batch tool for scripts and benchmarks: it carries a task to
its end with no conversation. In the console and the iPhone app every task is
a chat (ADR 35), and **Run unattended** beside a message has the task work on it the
same way ([below](#from-the-console-or-a-phone)). It submits the task to a running daemon. The driver is frontend
policy above the existing core session, plan gate and turn loop. It adds no
tool permissions, bypasses no checker, and does not change the loop's host
interface.

```sh
nodwyn daemon
# In another terminal:
nodwyn run --task task.txt --repo . --budget-wall 2h --max-turns 20
nodwyn run "Fix the failing test in internal/log"   # the task as a message
# nodwyn run start ... is the same command, spelled out
nodwyn ui
```

The console shows a run started here, and its Stop ends it; a message
afterwards goes on with the task as a chat, whose questions come to you.
`run.start` and `run.resume` with `auto_approve` or `unattended`
are refused to an actor relayed from a paired device that only answers, and no
browser's bridge relays a `run.` method ([browser view](browser.md)).

A run's writes in its folder go ahead without asking, as every session's
do (`[approval] writes`, ADR 35). A supervised run's other confirms are
answered as a chat's are, by the person. Its flags replace that, as below:
yes with `--yolo`, and declined when it is unattended. The judge answers
none (ADR 46, amended 2026-12-19); `--judge` is no longer a flag.

Each turn sends the message `(run-turn-prompt task complete-line turn
max-turns)` makes, a Scheme prompt a project may redefine
([docs/scheme.md](scheme.md) §9.1); the turn must plan before it acts (§9.5).

The task is UTF-8 text, at most 64 KiB: one message, in quotes and after the
flags, or the file `--task` names. A run's limits are optional, as a
task's are (ADR 49, amended 2026-10-27): with none, it goes on until the
model reports the task complete, a turn stops it, or you do. `--max-turns`
(`run.start {max_turns}`) is 1–10000 when given. `--budget-wall`
(`run.start {wall}`) is the total run lifetime, including model waits,
approval waits and time spent stopped. A resume keeps both.

The run's task takes a task's own limits (`run.start {limits}`, as
`session.open` takes them): `--max-tool-calls`, `--budget-tokens`,
`--budget-actions` and `--turn-wall` stop each of its turns, and
`--budget-cost USD` is the whole run's spend, as far as known. Each is none
unless given, and the task keeps them when the run resumes; while the run
goes on, `session.limits.set` is refused. A provider response can exceed a
token limit; no further operation then starts. The turn that reaches the
spend limit stops with outcome `spend_limit` and the run ends `limited`, so
a resumed run stops at once until the limit is raised or removed (on the
task between runs). The judge's tokens are recorded (`jev.req`) and shown,
not counted against the token limit; its cost, when its prices are known
(`[judge]`, else its provider's), counts against a spend limit. Requests
with no known cost are not counted (the manual, "Choosing models").

A run's turn ends on the model's word (docs/scheme.md §9): the default loop
reminds a model that stops before changing anything, once, and offers an
honest way out when the tests cannot run at all. In a git work tree git
decides what changed.

A turn is one message to the model and the work it does until it replies
without a tool call, or a budget stops it. It is the unit of the per-turn
budgets, of the run checkpoint and of resuming. The plan is not the turn's:
it is the run's.

Each turn requires a nonempty, durably recorded plan before execution. The
Scheme `nodwyn-turn` runs the plan gate first in every run turn, whatever `agent-turn`
a project defines ([docs/scheme.md](scheme.md) §9.5). The first turn records
the one-line plan `plan-minimal-text`, and the model may write a fuller one
with `plan-write`; there is no planner since 2026-12-19 (ADR 32, amended).
Each later turn carries the run's plan: it records the same plan again
(`gate.plan` decision `carried`) with the steps marked so far. When every
step is marked and the run goes on, the turn records the one-line plan
again. A resumed run carries the plan it had. The core refuses anything
irreversible until a plan is recorded and fails a turn that records none; a
project that redefines `nodwyn-turn` to plan its own way is held to the same
rule. A plan that cannot be recorded prevents execution.

The continuation asks for the plan's next unmarked step, marked with
`plan-step` when it is done, and a progress report; a plan that no longer
fits is set aside by marking its remaining steps skipped, with why. This is
an instruction to the model, not a parser that proves a step was completed:
a mark (`plan.step`) is the model's word, shown as such in the console's
plan panel, and the evidence is in the transcript.
Before another turn, the operator gets a **run checkpoint**. A one-time yes
continues the run; it grants no filesystem, command, credential or network
permission. The checkpoint's prompt ID and answering peer are recorded.
Tool prompts remain separate.

A successful plain model response whose exact final line is
`NODWYN_RUN_COMPLETE` ends the run as **model-reported completion**. This is not
proof that the task is correct or complete. Tool results, responses containing
tool calls, truncated responses, and marker substrings do not signal completion.
A turn that changed no file is asked about that once, after which the model may
answer without the line it has already said: in an unattended run the turn
completes the run all the same.
The final reply is the last one the conversation still shows: a reply inside a
folded context, such as a reviewer sub-agent's verdict, is not the model's
answer, so it neither completes a run nor hides the model's completion line.
Review the transcript and normal project checks. A turn stopped at one of its
task's limits permits a checkpoint and another turn; user refusal, cancellation, progress stops and
provider failures stop continuation.

## Stop, inspect and resume

```sh
nodwyn run status SESSION
nodwyn run stop SESSION
nodwyn run resume SESSION
```

Each command accepts `--socket PATH` before the session ID. Aborting the
session (`session.abort`, the console's **Stop**) stops the whole run,
including a between-turn checkpoint. A client closing
or disconnecting does not stop it. The active run reserves its session: manual
send, eval, policy, project-notes, file-restore and attach operations
are rejected until it stops. Prompt replies and inspection of recorded history
remain available.

The daemon stops and joins drivers before closing sessions on shutdown. There
is no automatic restart. Explicit resume reloads current session policy, retains
the original deadline and consumed turn count, and restores no temporary grants.
Completed, expired and exhausted runs cannot resume. An interrupted turn lacking
a durable `turn.end` outcome, or a truncated log tail, requires manual review;
the driver refuses to infer success or replay unfinished tools. Ordinary legacy
`turn.end` records without an outcome are unknown, not evidence of completion.

`run.state` records task, limits, disposition and initiating actor; `run.turn`
reserves a numbered turn; `run.checkpoint` records continuation choices. They go
through normal session redaction and persistence. Each submitted turn records
its task in the ordinary conversation and rebuilds context from history.
`turn.end` retains its historical text and adds optional outcome/error fields.

## Unattended runs

```sh
nodwyn run --task task.txt --repo . --budget-wall 2h --max-turns 20 --unattended
```

An unattended run is one nobody answers (ADR 18 §5). It gets more guards, not
fewer, and nothing in it ever waits for a person:

- **Questions are answered no.** Commands in the work box and writes in the folder
  raise none (`[approval] writes`, ADR 35), so they go ahead. What would ask (a
  command with the box off, a new host, a connected tool that acts) is refused,
  logged, and the model is told. With `--yolo` too, ordinary
  confirms are answered yes instead. Security confirms (a credential-shaped
  write, a protected path, a command built from tool output) are declined
  either way.
- **The run checkpoint is answered by progress.** A turn that changed the
  files is followed by the next: those of the folder and of any folder mounted
  for writing, by a file tool or a command, a commit included. A turn that
  changed nothing stops the run, with the reason in its status ("turn 3
  changed nothing"), for a person to look before another. So does one that put
  the files back as an earlier turn of the run had them, or two turns undoing
  each other's work would never end. What git ignores and what lies outside
  those folders is not looked at. Where your Scheme gives such a run the plan
  tools, a step marked done or skipped (`plan.step`) counts too. Each answer is
  a `run.checkpoint` with actor `unattended` and its reason. That the files
  changed does not say they are right, and a run whose every turn changes
  something ends only at its limits: give it `--max-turns` or
  `--budget-wall`.
- Everything else is as for a supervised run: a recorded plan in every turn,
  the run's, carried until every step is marked,
  the turn and wall limits it was given, the progress guard, completion only by the
  model's final line, the same pin, denylist and binding table.

`run.state` records how the run was started (`unattended`, `auto_approve`,
`sandbox`; an older run's `judge` too).
A resume never brings either back from the log: `nodwyn run resume SESSION`
resumes a supervised run, and `--unattended` (with `--yolo` if
wanted) must be said again, as the person resuming decides how it goes on. The console shows
an unattended run as such ("Unattended run"), and its
**Stop** ends it.

When an unattended or `--yolo` run ends, however it ends, the daemon opens its
task again as a chat, so that a message sent to it later asks you and is not
answered as the run was. (Until 2026-12-22 it was.) A sandbox run's
session stays as it is, for what its commands left running.

### From the console or a phone

**Run unattended**, in New task's **Options** or in a task's reply box, sends the
message as `session.run`: the task works on it turn after turn by the rules above.
It is there on the computer nodwyn runs on and on a device signed in with your
passkey, the iPhone app included, and not on a device that only answers or over a link
from another nodwyn.

- The task is the one you opened: its model, limits, label, attachments and worktree
  stay. It has no deadline or turn count of its own, so for a bound set the task's
  **Limits**; **Stop** ends it.
- Questions are answered no. If the task's **Don't ask** is on, ordinary ones are
  answered yes, as `--yolo` does.
- The box is for that message alone: the next task and the next message start with it
  off. When the run ends the task is a chat again, with **Don't ask** off.

Repository startup code and approval files require the external trust review in
[ADR 45](adr/0045-project-trust-and-security-boundaries.md), including for unattended
runs. Neither `--yolo` nor `--no-confirm` grants project trust.

## Sandbox runs

```sh
nodwyn run --sandbox container --task task.txt --repo /app --budget-wall 14m --max-turns 1
```

`--sandbox container` (`run.start {sandbox: "container"}`) says the machine
is a disposable container whose every file is the run's, as a benchmark's
task container is (ADR 55, [manual](manual.md#sandbox-mode-a-disposable-machine)).
The run is unattended and `--yolo` without saying so; its tools may reach any path but nodwyn's own directories and
credential files; what its commands start in the background keeps running
after them and after the session; the folder need not be a repository, and
may be `/` or the home directory. The first turn that ends on the model's
word is asked once to check its result as someone who did not watch it work
would, and to replace or own up to anything that only makes its checks pass;
the same call four times in a row warns the model instead of ending the
turn. A resume is in sandbox mode only when it says `--sandbox container`
again.
