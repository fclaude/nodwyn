# ADR 0002: Log format and event kinds

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-09-20
- The full text, with its amendments: `git show 5c98baef:docs/adr/0002-log-format.md`

## Rule

**The log is the one source of truth.** The model's window, the search index and the
console's figures are derived from it and can be rebuilt. Each session has one file,
`sessions/<session>.jsonl` in nodwyn's data directory, of one JSON object a line:
`{seq, ts, session, kind, payload}`.

**Writing.**
- `seq` starts at 1 and has no gaps. The writer syncs the file after every event and
  never overwrites a session.
- Every payload is redacted before it is written, whoever opened the writer (ADR 25).
- One process writes at a time, holding an exclusive `flock`. A session's name,
  archiving and schedule can be recorded in a closed log by whoever takes that lock.
- A line that cannot be written is cut off again. If that fails too, the writer
  accepts nothing more until the log is opened again.
- A guard decision that cannot be recorded stops the action it was about.

**Reading.** A reader refuses a gap in `seq` and any kind it does not know, so an
older binary cannot read a log that holds a newer kind. For that reason a new fact
goes in an optional field of an existing kind when it fits one, and a missing field
means "not known", never zero or free. A partial last line, left by a crash, is
discarded when the session is resumed, and a note says so.

**Resuming** appends to the same file, starting with `session.resume`. The calls a
crash left without a result get one after that record, saying the outcome is unknown.
Placed before it, they counted the dead time as the tool's. Old records are redacted
again as they are read, and never rewritten.

**The kinds are fixed** in `internal/log`. `payloads.go` has their fields, and one
table of each kind with its payload's type, which the log, the protocol's schema
and line mode all read. A new one is added there and here:

| About | Kinds |
|---|---|
| The session | `session.start`, `.resume`, `.end`, `.title`, `.archive`, `.model`, `.judge`, `.delegates`, `.labels`, `.limits`, `.schedule` |
| Turns and runs | `turn.end`, `turn.checkpoint`, `turn.snapshot`, `turn.changes`, `run.state`, `run.turn`, `run.checkpoint`, `schedule.run`, `schedule.skip`, `eval.req`, `eval.result` |
| The conversation | `user.msg`, `harness.msg`, `llm.req`, `llm.resp`, `tool.call`, `tool.result`, `attach`, `gate.plan`, `plan.step` |
| The window | `context.narrow`, `.widen`, `.fold`, `.compact`, `.handover`, `result.fold` |
| Decisions and changes | `guard.decision`, `approval.change`, `binding.change`, `setting.change`, `redact.event`, `note` |
| Keys and what leaves | `cred.register`, `cred.refresh`, `egress.check`, `jev.req`, `doc.upload`, `mcp.egress`, `browser.egress`, `box.egress` |
| Files | `file.version`, `index.update`, `worktree.create`, `.restore`, `.remove` |
| Read in older logs, no longer written | `summary`, `summary.drop`, `session.origin`, `session.commands` |

**What a record never holds:**
- a key or a token: `cred.register` and `cred.refresh` name the class and the handle;
- a path or a query of a network request: they can carry what is being sent. The
  egress kinds hold the method, host, port, outcome and reason;
- an image's pixels, or the content of an uploaded document or an indexed file: a
  digest, a size and a destination stand for them.

**Egress records are bounded**: 1,000 for each contained or boxed MCP server, 1,000
for the browser and 200 for the work box, which records refusals and the first
connection to each host and port. One more record says how many were left out.

**What a request used** is on its `llm.resp`. `cached_tokens` is the provider's
count, and a reported zero is a zero. Where the provider gives none,
`estimated_cached_tokens` may hold an estimate from the prompt's evaluation time,
compared with the slowest reply this session had from the same server, host and
model. The first reply sets that measure and has no estimate. Figures mark estimates
with "≈". `wall_ms` is measured by nodwyn, so every provider has it.

**Records are history, not permission.** Nothing in a log is run again or approves
anything when a session is resumed.

## Why

- `nodwyn replay` has to rebuild the transcript, and each request to a model, from
  this file alone (ADR 9). What cannot be rebuilt from it is a bug.
- A strict reader makes an unknown kind an error, not a silent hole in the history.
- Closing a writer unlocks before it closes the file. The lock belongs to the open
  file, which a child process forked at that moment shares until its `exec`, and a
  resume just after a close was refused as "already open".
- The cache estimate is kept for each server, host and model, since a fast server
  would otherwise look cached beside a slow one's cold reply.

## Tried and dropped

- **An optional filter on the writer**, for redaction to install itself in. Nothing
  ever did, and a filter could make the log differ from what the required redaction
  saw.
- **Retrying the lock** when it is held: it would also wait for a real second writer,
  with no bound.
- **POSIX record locks**: they belong to the process, so a second writer in the same
  one is not refused, and closing any reader of the file drops them.
- **Summaries written by hand** (ADR 9).

## Known limits

- The log is not encrypted, and its hashes detect a rebuilding error, not tampering.
- `plan.step` is the model's claim that a step is done, not a proof.
- The cache estimate starts again when a session is resumed.
- A setting changed in Settings or in `config.toml` leaves no record. Only one chosen
  at a task's question does (`setting.change`).

## When it changed

- 2026-10-03: closing a writer unlocks first.
- 2026-10-27: the estimated cache share, then Ollama's own count of cached tokens, and
  an estimate kept for each server, host and model.
