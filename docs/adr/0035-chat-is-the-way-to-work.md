# ADR 0035: A chat is the way to work, and it asks less

- Status: **accepted**, as it stands on 2026-12-22. ADR 65 now decides what a command
  asks, and ADR 49 what limits a task
- Date: 2026-10-02
- The full text, with its amendments:
  `git show 5c98baef:docs/adr/0035-chat-is-the-way-to-work.md`

## Rule

1. **Every task the console starts is a chat.** There is no mode to pick. A long
   request is a message like any other, and the turn goes on until the model answers
   or something stops it. **Run unattended**, a box beside a message, has the task work
   on that message turn after turn with nobody answering, and it is a chat again
   afterwards (ADR 18). `nodwyn run` is the same for scripts and benchmarks.
2. **Writes in the folder go ahead.** `[approval] writes = "allow"` is the default and
   covers the folder, the scratch directory and folders mounted for writing.
   - The diff is logged and shown. The content before is kept: by git when git has the
     file committed and unchanged, otherwise in `.nodwyn/versions`.
   - A protected path and content that looks like a credential still ask every time.
     The repository pin, the credential denylist and a read-only mount still refuse.
   - `writes = "ask"` brings the question back, answered once for each write.
   - A person's Restore is a write like any other.
3. **Commands ask nothing in the work box** (ADR 65). With the box off, each asks the
   person. The judge answers no question (ADR 46). A person can turn on "Don't ask" for
   one task, once Settings offers it (ADR 17).
4. **Nothing interrupts a turn by default.** A task has no limits until the person sets
   them (ADR 49), and the progress guard stops one that is stuck (ADR 18).
5. **A turn that did not finish leaves its plan to the next message.** That is a turn
   ended by an error, a limit or the person's Stop. The steps keep their numbers and
   marks. A turn that finished leaves none, since the next message is a new request.
6. **A message can be sent while a turn runs.** *Steer* stops the turn and runs the
   message next, ahead of the queue. *Queue* runs it when the turn ends. In the console
   Send and Enter correct the next main request after outstanding calls finish.
   If the turn ends first, the correction starts the next one. Interrupt uses
   *steer*. On the wire a busy send that names no mode is
   refused. Stop discards the queue. The queue is the session's, and every client is
   told what it holds.

## Why

- The console once offered a chat, a run and an unattended run, each with settings for
  who answers. From the person's seat a run is a chat in which the program types
  "continue", so they were choosing between combinations before typing a request.
- The default asked the most: at every write, at commands, and at 50 tool calls or 20
  minutes. Asked too often, a person answers yes by reflex, which is worse than no
  question (ADR 17).
- A free write is safe because it can be undone. The version store therefore keeps
  uncommitted, untracked and ignored files, which git cannot give back.
- Plans carry over because of a session where the provider failed three times in the
  middle of a five-step plan. The person typed "continue", and the model began again
  from `git status`. It wrote the plan again 47 requests later.
- Steering keeps the plan of the turn it stops (rule 5), so the message can be a
  correction of it.
- The Changes tab lists what the folder shows was changed (`turn.changes`), not
  what was allowed. It was made of the allowed writes, so a task that did its work
  with commands had "No files changed", and a write that failed was listed. Where
  nothing was kept to compare with, the allowed writes are listed and called that.
- The version index and its objects are files whoever writes the repository can change.
  They supply content and never authority: comparing a version checks the root, the
  denylist, the hash and the size before it reads anything.

## Tried and dropped

- **Modes for starting a task**, and the `[tasks]` table. An old file that has it loads,
  and nothing reads it.
- **The judge answering commands** (`approval.commands` and `approval.network`, with
  `judge`, `judge-auto`, `ask` and `allow`, chosen for each task from 2026-10-30). With
  the judge chosen apart, that made eight combinations, some of which refused every
  command or paid for a judge nobody listened to. The box made most of the questions
  unnecessary, and the judge left the loop on 2026-12-19 (ADR 46).
- **Soft limits equal to hard ones** (500 calls, 10 million tokens, 200 actions, 4
  hours): replaced by each task's own limits, none by default.
- **Stopping on every correction** discarded commands in progress and made a correction cost another turn.
- **A queue each client kept to itself**: a message queued on the computer showed on
  the phone only once it started.

## Known limits

- Writing and running code happens with nobody looking at either. What protects the
  person is the box, the guard and undo.
- The queue is in memory. A daemon that stops loses what was waiting.
- The queue does not record who added a message.
- Line mode reads no line while a turn runs, so it cannot queue or steer.
- `[approval] writes` applies to every session, unattended runs included.

## When it changed

- 2026-10-30: who answers commands became a choice for each task, recorded as
  `session.commands`. Nothing records it now, and resuming an old log ignores it.
