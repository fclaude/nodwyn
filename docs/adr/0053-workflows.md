# ADR 0053: Schedules: a message or a program, a daily spend limit, and a daemon that keeps running

- Status: **accepted**, as it stands on 2026-12-22; workflows that watched a source, and
  the outbox, were built and then removed
- Date: 2026-10-17
- The full text, with its amendments: `git show 5c98baef:docs/adr/0053-workflows.md`

## Rule

The parts keep the numbers other files cite.

### 1. A schedule is when a task runs, and what it does

It belongs to a task (ADR 49). All its runs go to that
one task, and its definition is in that task's log. There is no second record to keep in
step.

What it does is a **message** or a **Scheme program**, never both, up to 1 MiB. Saving a
program checks that it reads as Scheme and runs nothing. A program runs with the
standing of its author, the person who saved it, under the guard; it asks no model unless
it says so, and leaves no handover for the next run.

### 2. Every run is a chat's turn

There is no unattended mode. "Don't ask" is turned off for a run, questions wait for the
person, the spend limit holds, and the person can reply in the task (ADR 35, ADR 49).

### 3. Timing is a rule said in words

Set times on chosen weekdays, an interval of at least 5 minutes, dates of a month, or
once, said back by the daemon as a sentence with the next times and the zone. It is not
cron.

### 4 to 8. Withdrawn with the workflows that watched a source

- **4.** Watchers polled a forge, a mailbox or a command for events.
- **5.** An event reached its run as an attached file, framed as data, while the
  workflow's own message was the request. The reason still holds for anything like it: a
  person's message is what a task is judged against, so a stranger's email sent as one
  would become the person's request.
- **6.** Each pull request or email thread had a task of its own.
- **7.** An outbox held an answer until the person posted it.
- **8.** Each such workflow had a log of its own.

### 9. No model or repository makes a schedule

An injected instruction wants nothing more than to run again. This computer makes,
changes and resumes a schedule, and so do a phone with the person's passkey and a
linked nodwyn with the owner's access. An invited phone may pause one or run it now. No
primitive does any of it.

### 10. Spend is bounded by the day as well as by the run

Once the day's runs, their follow-ups included, reach the daily limit, the rest of the
day's times are skipped in one record, and runs go on the next day. **Run now** is a
person's choice, and is not held to it.

### 11. The daemon keeps running, and says when it needs the person

- **A login item**, written only when asked: a systemd user unit or a launchd agent. It
  never starts or stops a daemon now, so it does not race the app's. A file at its place
  that nodwyn did not write is left alone, and a `go run` build is refused. Closing the
  app's window leaves a daemon started at login running.
- **Desktop notices**, off until turned on, when a task needs an answer and no window of
  this computer is watching, and once when a locked keychain holds a run. Their words are
  fixed and never a task's, since a lock screen shows them.
- **A locked keychain holds a run, and does not skip it.** Home says so, and the run goes
  once, late, after the unlock (ADR 49).

### 12. The console has a Schedules page, and the command line follows

The page lists every schedule with its next run, today's runs and cost, and how the
last one ended. `nodwyn schedules` lists the same in the daemon's words, and pauses,
resumes or runs one. A schedule is made only in the console, by the dialog that starts
any task on a schedule, so there stays one way to start a task.

## Why

The person asked for scheduled tasks to be more of a workflow builder. The review that
followed found that a schedule could only repeat in five ways, had no page, and told
nobody when a run needed them, because the daemon stopped with the app's window.

## Tried and dropped

- **Three words for one thing.** The page was Workflows, what it listed a timetable, and
  the dialog that made one Schedule…, from when a workflow could also watch a source. A
  person who had made a schedule had no reason to look for it under Workflows. The old
  address and command still work, and old logs keep the word.

- **Workflows on pull requests, Gmail and a command's output, with the outbox**
  (2026-10-17 to 2026-12-19). They were built and tested against stand-ins, and nothing
  records a use beyond the tests. Code nobody runs still has to be kept working, reviewed
  and explained. It is in git: bringing it back is a revert, and wants the record of the
  use that asks for it.
- **A log of its own for a schedule:** its task's log already holds its runs, skips and
  sums.
- **A cron line, a zone for each workflow, one workflow starting another:** not proposed.

## Known limits

- Old logs of removed workflows stay in the data directory, unread. The tasks they opened
  still show the attachment and the run's marker, so `session.origin` stays a known kind.
- A program's definitions last while its task is open, and are gone when it is resumed.
  What must last goes in a file.
- There is no way to try a program apart: **Run now** does what it says, for real.

## When it changed

- **2026-10-17:** built in slices. Slice 0 is the login item, the notices and the locked
  keychain (§11); slice 2 the page and the daily limit (§10, §12); slices 3 to
  5 the watchers, the outbox and Gmail, since removed; slice 6 the command line (§12).
- **2026-11-11:** a run is a message or a Scheme program (§1).
- **2026-12-19:** workflows that watch a source, and the outbox, removed (§4 to §8).
