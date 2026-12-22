# ADR 0049: Scheduled tasks, one task each, and turn limits a task can do without

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-10-15
- The full text, with its amendments:
  `git show 5c98baef:docs/adr/0049-scheduled-tasks.md`

## Rule

The numbers are cited from code and other records.

1. **A schedule belongs to one task, and every run goes into it.** When a time is due,
   nodwyn resumes the task if it is closed and sends the schedule's message, or runs
   its Scheme program ([ADR 53](0053-workflows.md)). A run is an ordinary chat turn: it
   asks as usual and waits. It turns "Don't ask" off, and an unattended session cannot
   be scheduled. Archiving pauses the schedule; deleting the task deletes it.
2. **A task's limits are its own, and none unless set.** Four are for each turn (tool
   calls, tokens, writes and commands, time) and one, spend, is for the whole task. A
   turn stops at a limit without asking first, and a change applies from the next
   turn. The task keeps its limits when resumed. `config.toml` sets none: an old
   `[budget]` table loads and does nothing. The request and command timeouts and the
   progress guard ([ADR 18](0018-turn-budgets-and-long-runs.md)) always apply.
3. **Worktree or folder is the task's choice.** Each run starts from today's base: a
   worktree with nothing to keep is removed when the task closes and made again from
   the local base branch, with its new base recorded. One that holds only ignored files
   is fast-forwarded. One with work in it goes on where it was left. Nothing is fetched.
4. **The timing is a rule in the daemon's local civil time**: once, or on every day,
   chosen weekdays, dates of the month or the nth weekday, at up to 48 set times or at
   an interval of 5 minutes to 24 hours. An interval counts from the start of its
   window each day. A minute that summer time skips moves to the next valid one; a
   repeated minute runs once. A new timing starts after now. The daemon says the rule
   and the next times in words, and names the zone. Schedules from before rules keep
   their times.
5. **A missed time runs once, late, and says how many it stands for.** The scheduler
   checks at start and every 30 seconds against the wall clock. A closed task's time
   that finds the keychain locked is held the same way, and runs after the unlock. A
   lock in the data directory keeps two daemons from running the same time.
6. **A busy task skips its time**, with a line saying why, as does one waiting for an
   answer or open in another nodwyn.
7. **A scheduled task closes after 15 idle minutes** with no question waiting. The daemon
   answers other requests meanwhile.
8. **A run starts from a handover note.** When a turn ends well with nothing pending,
   and more than a quarter of the window was added since the last note, the model
   writes one at once. The person's conversation leaves it out. The next run uses it
   only if nothing was said after it; otherwise the conversation stays whole.
9. **The log holds the schedule and every run**: `session.schedule`, `schedule.run`,
   `schedule.skip` and `context.handover`. A spend limit for a run covers the run and
   the person's replies to it, until the next run. The task's own spend limit still
   covers the whole task: a turn stops at whichever it reaches first.
10. **A derived index, `<id>.idx`, makes a long log cheap to read.** Listing, paging,
    resuming, totals and spend read the index and only the part of the log they need.
    Nothing is recorded only there. A reader checks it against the log and rebuilds it
    on any mismatch.
11. **The console opens a task at its latest run** and pages back through earlier ones,
    each folded to its last reply. Totals come from the daemon.
12. **Schedules are made by this computer, or by a device signed in with the person's
    passkey.** Other paired devices may pause a schedule and run it now, and may add or
    lower a task's limit, never raise or remove one. The model has no way to schedule.

## Why

- There is one way to work ([ADR 35](0035-chat-is-the-way-to-work.md)). A schedule that
  answered its own questions would bring a second one back.
- A turn's time limit counts waiting for a person. Under the old
  four-hour limit, a task that asked at 03:10 would have been stopped before anyone was
  up to answer.
- The owner asked for limits only on the few tasks that want them. This gives up a
  bound on a turn nobody watches: what remains are the timeouts and the progress guard.
- An interval counted from the last run would drift. Five minutes is the shortest
  because each run is a model's turn.
- Skipping a time because the keychain was locked lost every run due after a restart
  until someone unlocked it.
- The handover is written at once because the provider still has the conversation
  cached. Applying a note that missed later messages made a daily comparison lose the
  day before.
- A schedule is in the log, not a file or a repository, so only the process holding the
  log's lock can write it, and no clone can start a timer.
- Reading a page used to parse the whole log. A daily run like the largest task seen
  (7 MB from one message) would add 0.4 to 2.5 GB a year.
- Lasting beyond the session is what an injected instruction wants most, so only a
  person schedules.

## Tried and dropped

- **One set of limits for every task, with a switch on each** (until 2026-10-27), and
  soft limits that asked before the hard one.
- **Five fixed repeats** (until 2026-10-17): they could not say "every 30 minutes in
  working hours".
- **A schedules file, and a task for each run**: the first draft, never built.
- **Cron expressions**: every time asked for fits a rule, and a rule reads as a
  sentence.

## Known limits

- The daemon must be running. It can start at login (ADR 53).
- The keychain check looks at the default model's key, not at that of the model the
  task was moved to.
- A skip that another process's lock prevents from being written is kept in memory. If
  the daemon stops first, the time counts as missed and runs late.
- A time window cannot cross midnight, and a schedule has no zone of its own.
- Line mode reads a resumed task's whole log to show it.
- A log grows without end. Splitting one waits until a single log passes a few GB.

## When it changed

- 2026-10-17: rules for the timing, said in words, with recent runs (4); a locked
  keychain holds a time (5); a passkey's device schedules (12).
- 2026-10-27: a task's limits are its own, none unless set (2, 12).
- 2026-12-22: the task's own spend limit holds beside a run's (9). A run's used to
  replace it from the first run on, so that a schedule without one removed it. 
