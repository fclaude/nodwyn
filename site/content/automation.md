# Schedules and workflows

A task can start by itself, on a schedule. You set one up on Home or on a task, and the Workflows page lists them all.

## A schedule

A schedule runs one message again and again, in a task of its own. Write the message on Home, open **Options** and choose **Schedule…**, or choose **Schedule…** from a task's **⋯** menu to schedule that task's last message.

**Run type** also offers **Run Scheme**. Write a program in the highlighted
editor to run it directly in the task's harness, with its tools, approvals,
limits and Stop button. Saving checks syntax; **Run now** executes it and
shows its output and returned value in the task. For a first check:

```scheme
(display "Workflow ran")
(+ 20 22)
```

This returns `42` and asks no model. To ask one explicitly, use `add-message`
followed by `model-turn`. A program's definitions last while its task is
open and reset when it resumes; keep lasting state in files. Manual runs
perform real actions, so try file-writing programs in a scratch workspace.

![A Scheme program in the schedule dialog](shot:schedule-scheme)

![The schedule dialog on Home](shot:schedule)

The dialog offers set times on chosen weekdays, an interval within the hours of a day, and monthly dates or a weekday of the month. **Recent runs** lists when each one started, how it ended or why it was skipped, and what it cost.
If saving fails, the dialog shows the error and keeps your draft so you can correct it and try again.

Scheduled runs happen in the daemon, so they need it to be running. Settings › General › **While you're away** › **Start at login** keeps it going after you close the window, and on a computer nobody logs in to, [the server page](server.html) shows how to have it start at boot. If the keychain has a passphrase, a daemon that started by itself is locked, and a run that needs a key waits until you unlock it from Home, once. It then runs once, late.

## Workflows

Workflows is a page for everything that starts without you.

![Workflows](shot:workflows)

It lists every timetable: when it runs next, today's runs and spend against the daily spend limit you can set, and how the latest one ended. Each can be paused, resumed or run right now, and **Schedule…** opens its dialog.

**New timetable** opens the Schedule dialog on Home. If you haven't chosen a folder, Home asks you to add one first.

From a terminal, `nodwyn workflows` lists them, and `nodwyn workflows pause`, `resume` or `run` acts on one.
