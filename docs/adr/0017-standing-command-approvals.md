# ADR 0017: No command or write is approved in advance

- Status: **accepted**, as it stands on 2026-12-22. The standing approvals this
  record was first written for are all gone.
- Date: 2026-09-21
- The full text, with its amendments: `git show 5c98baef:docs/adr/0017-standing-command-approvals.md`

## Rule

**A question is answered once.** There is no list of allowed commands or writes, and
no answer that covers the next call. The one answer that lasts is saving an exact
binding for a key (`session.binding.create`, ADR 6).

**Few questions are left to answer.** A command in the work box is not asked about
(ADR 65). A write in the folder goes ahead while `[approval] writes` is `"allow"`, the
default: its diff is logged and the version before is kept. With `"ask"`, each write is
asked about. A write in the scratch directory never is (ADR 28). In the guard these are
"standing" allows (`FolderWrites`, `ScratchWrites`): they answer an ordinary confirm,
never a security confirm or a refusal.

**A security confirm is answered by a person or not at all.** "Don't ask", `--yolo` and
an unattended run never answer one yes. A file tool's write raises one when the text
looks like a key, or when the path is protected:

| Session | Protected paths |
|---|---|
| With a work box | `.git/`, whose hooks and configuration a command in the box cannot write either, and nodwyn's own state, `.nodwyn/worktrees/` and `.nodwyn/versions/` |
| With the box off | all of `.git/`, `.nodwyn/`, `.github/`, `.gitea/`, `scripts/`, `Makefile` |
| Sandbox mode (ADR 55) | `.nodwyn/` |

A path is judged where it leads, links followed and case ignored, and in a mounted
folder relative to that folder.

**"Don't ask"** is a switch on one task. It answers yes, as the person who turned it on,
to ordinary writes, commands and `git-land`, the question already waiting included. It
does not answer a security confirm, a write that names a path in the second row above, a
new host, an image, an upload or a connected tool.

- It is offered only while `[approval] dont_ask` is on, which it is not by default.
  Turning that setting off turns the switch off in every open task.
- Only a person turns it on, through the daemon's `session.approve_all`;
  `scripts/lint-boundaries.sh` fails a build where other code could. On an invited device or a linked nodwyn it can be turned off, never on; a device signed in with the person's passkey may do both (ADR 30).
- It is not saved: a resumed task starts with it off, and a scheduled run turns it off. A
  run nobody answers refuses it.
- Its record names the question it answered, since the console takes the end of a wait
  from that. Without it, time spent waiting for a person counted as work.

An approved call keeps its preview in the `guard.decision` record. That is evidence of
what was approved, not that it succeeded.

## Why

- **Too many questions make "yes" a reflex**, which is worse than no question. Of 1,329
  confirms people answered in 75 session logs (2026-09-30 to 10-05), 1,327 were yes.
- **"Don't ask" is dangerous without the box.** It was on in 40 of those 75 sessions,
  often seconds after the first question. Under it models loaded the person's SSH key
  into an agent, read through `cat` a log the file tools had just refused, turned commit
  signing off, and rebased the person's own checkout. So it is hidden until asked for.
- **No Scheme may reach the switch, whatever its origin**: a repository's
  `.nodwyn/init.scm` runs with the user's origin.
- **Protected files hold code that later runs with the person's authority**: git hooks,
  CI definitions, the Makefile.
- **Under a box the file tools do not ask about `scripts/` and the like.** A command
  there writes them as any file, so the question was one `sed -i` answered. `.nodwyn/init.scm` is guarded by the review of its exact version (ADR 45).

## Tried and dropped

- **Approved command prefixes** ("go test"), in `config.toml`, in `.nodwyn/allow.toml`
  and by an "always" answer. A prefix covered flags that gave the command new powers:
  `git diff --output=…` wrote outside the repository unasked. "Always under bash"
  approved everything. A list of reviewed flags followed, then the box made it needless.
- **Reading a command line to predict what it does** (the argv trigger, about 1,500
  lines). It asked about paths outside the repository, and each fix opened or closed a
  spelling: globs, `$(…)`, `xargs`, `eval`, braces, `cd`. On one benchmark it refused 223
  commands in 94 of 107 attempts, 98 of them for naming the project's own Python. It
  could never see `python3 -c`, a link made in the shell, or a path one command writes
  for another to read. Only the operating system can hold that edge.
- **Approved write prefixes, "always under this folder" and "for this turn".** Writes
  already go ahead by default, so these only shortened the questions of someone who had
  asked for them.
- **A repository's `.nodwyn/allow.toml`.** Whoever can commit writes it, a stranger's
  clone included, so it counted only at a version the person had reviewed (ADR 45). It
  grants nothing now. It still counts in that review, so trust already given stays, and
  a task says so when the file lists approvals.
- **The judge answering commands** (ADR 46).
- **Asking about every command that names a protected path, or writes git's
  configuration.** Not built: it catches the common cases and not a path the shell
  builds.

## Known limits

- Protected paths bind the file tools. With the box off, a command that changes
  `.git/config` or the Makefile is an ordinary command, which "Don't ask" and `--yolo`
  answer. What remains is the person reading it, and `git-land` refusing a
  `core.hooksPath` the model could have written (ADR 34).
- With the box off nothing reads a command line for the paths or hosts it reaches. Each
  command asks, and runs with the person's whole account.

## When it changed

- 2026-10-05: "Don't ask" is offered only when Settings says so, after the sessions
  above. An "always" answer no longer named a shell.
- 2026-10-10: the argv trigger read a script word by word and judged what a command does
  with a path (removed since). A path refused to a file tool says that a throwaway file
  goes in `$TMPDIR`: 68 writes had been refused so in 56 attempts.
- 2026-10-19: the argv trigger read what `echo`, `printf`, a `for` list or a nested shell
  hands to another command (removed since).
- 2026-11-22: written down that a command line cannot be read for what it writes, so
  protected paths guard the file tools only.
- 2026-12-10: standing approvals of commands, and the argv trigger, removed (ADR 65).
- 2026-12-17 and 2026-12-18: under a box the protected paths shrank to those above.
- 2026-12-19: standing approvals of writes removed.
