# ADR 0032: The default loop works the way pil did

- Status: **accepted**; this is the loop as it stands on 2026-12-21
- Date: 2026-09-30
- The dated amendments this record was made of, with the session logs and task
  names behind each, are in git: `git show 5872c3d1:docs/adr/0032-working-habits.md`.
  Code that cites "ADR 32, amended" with a date means the rows of that date in the
  tables below.

## Context

nodwyn's first defaults were tuned on 121 SWE-bench Verified tasks, on failures
read in the logs: malformed command lines, a context filled with output that did
not matter, the wrong interpreter, plans that overrode what a run showed. The
combination that held up was called pil. Habits, reminders, a planner and a review
of the finished change were added to it for two weeks, each for a failure someone
had seen, and most without being measured. When they were measured, most of them
bought nothing, and a harness with none of them resolved more.

## Decision

**There is one loop, and it says little.** What the harness adds to the model has
to earn its place in a measurement, or keep a run safe. Otherwise it is left out.

**Who answers decides the prompt and the tools**, never the loop:

- *A session a person answers* gets the interactive prompt and every tool. The
  rules on changing code (`code-rules`) go only to a folder that has code; a folder
  of documents has a prompt of its own. The terminal's tools but `term-open` wait
  until a terminal is asked for.
- *A session nobody answers* gets the lean prompt, about 90 tokens and the
  repository's `AGENTS.md`, and `lean-tools`: `shell-exec`, `fs-edit` and the
  terminal's six, with `delegate` when models are offered and the MCP tools the
  person declared as reads. Its plan is one line the
  model does not see. A project adds tools with `(define lean-tools (append
  lean-tools '("name")))`.

**What the loop says while the model works:**

| When | What | Where |
|---|---|---|
| A turn ends with no file changed | It is asked once whether the request needs a change | A run |
| Two malformed command lines within four calls, with no valid shell-exec between them | Ask for an executable and argument array or a file tool. Different commands caused 42 rejections in one review. | Every session |
| A second look at a failed reproduction | Both readers see the corrections already delivered to the main model. Each reader gets four tool rounds and one text answer about the symptom. Truncation retries count against those rounds. Retrying the final answer used to exceed the limit. Two exhausted readers had spent 20 requests. | Interactive code tasks |
| Six test commands in a row did not run | It may finish and say so | A run |
| Twelve rounds that only looked | Write down what was found, and start | A session nobody answers |
| Three rounds of long thinking and no edit | Write the design down, then edit | Every session |
| An empty reply, or one cut off | It is asked again | Every session |
| The first time a turn ends in sandbox mode | Check the result as a stranger would | Sandbox mode (ADR 55) |

**How the context is kept small** (ADR 9): a read is folded when it is stale or old,
if the fold pays for the cache it costs or the context is past three quarters of its
size; reads of a file being edited stay. Past its threshold the conversation is
compacted into a note, and the turn's plan is put back after it. A second compaction
in a turn that wrote nothing gives the model six requests to make its edits, then
asks for a report and ends the turn.

**Plans are the model's.** `plan-write` records numbered steps in plain words and
`plan-step` marks one. Nothing drafts, checks or marks a plan for it.

**This repository's own demands are its own.** The reminder to run `validate`, and
the question about a missing test, document or decision, are in `.nodwyn/init.scm`,
not in the loop nodwyn ships.

A rule added to the prompts names, in a comment, the failure it comes from, and adds
its row here.

## What was measured

Resolved tasks, unless said. "Commit-bench" replays this repository's own commits
and grades them by each commit's tests (ADR 69).

| Date | Tried | On | What it showed | Now |
|---|---|---|---|---|
| 2026-09-30 | pil, the first set of habits | SWE-bench 121, Qwen3.8 27B | 86, against 87 for Pi | The start of this loop |
| 2026-10-01 | Folding old reads | The same runs | 66% of what was saved stayed saved after re-reads | Kept |
| 2026-10-10 | Planning before running, against two harnesses that do not | 40 long tasks, three runs each | The most resolved (73 of 107, against 73 of 120 and 66 of 120), at 11.6 minutes against 5.1. Lost where the plan had settled a detail from reading alone | "The run decides" stays as a rule; the planner is gone |
| 2026-10-16 | The full loop: habits, explorer, planner, review | SWE-bench 121, Muse | 98 and 98, against 104, 106 and 103 for Pi. The explorer and planner were 31% of the cost, what followed the review 17% | Gone |
| 2026-10-17 | Two tools instead of six | SWE-bench 121, Muse | 103 and 102, against 102 and 101, at about 20% less cost | The lean tools |
| 2026-10-17 | The same with reminders added back | SWE-bench 121, Muse | 99 and 99, 101 and 99 | Few reminders |
| 2026-10-17 | The code index (`outline`, `tests-for`) | The same runs | Used in about 13% of sessions, no effect | Removed 2026-12-21 |
| 2026-10-17 | A project's own tools offered to a lean session | Commit-bench | Shorter sessions, less complete changes: tests in 84% against 91% | Not offered; a project adds them |
| 2026-10-18 | `AGENTS.md` in the lean prompt | Commit-bench, 64 runs | Within noise: 59 of 64 | Kept: it is the repository speaking |
| 2026-10-18 | This repository's question about a missing test, document or decision | Commit-bench, 64 runs | 64 of 64; tests in 94% against 88%, documents in 77% against 61% | Kept, in `.nodwyn/init.scm` |
| 2026-12-19 | The explorer and planner turned back on | Commit-bench 10, two runs each, Muse Glimmer 1.5 | 15 of 20 against 18 of 20, for 70% more output | Removed |
| 2026-12-20 | `lean-quiet` off (questions and hints back) | The same | 18 of 20, 7% more output | Removed |
| 2026-12-20 | Two finish reminders | The same | 18 of 20, 4% more output | Removed |
| 2026-12-20 | The finish review | The same | 18 of 20, 15% dearer | Removed 2026-12-21 |
| 2026-12-20 | The environment hint | The same | Never fired, so nothing learnt. In October it helped 2 or 3 sessions of 20 | Removed |
| 2026-12-21 | The trimmed loop | Nine of those tasks | 18 of 18 against 32 of 36, the same cost | This loop |
| 2026-12-21 | The reading reminder, where nobody answers | The same nine | 18 of 18, 20% less output and 21% less time | On there |

Read these with care. Ten tasks tried twice cannot tell two tasks' difference from
chance: an arm that changed nothing a run does came to 16 of 20. The server's build
changed during the December runs, between the second-reminder arm and the review's,
so the arms of 2026-12-20 compare across it; those of 2026-12-21 do not. One task is
left out of the last two rows because its tests check the reminder's own words. All
of it is one model at a time on Python repositories or on this one.

**Not measured:** the interactive prompt as a whole, the prompt for a folder of
documents, the message about long thinking, folding at three quarters, the six
requests before a stop, the terminal's worth, and the finish check in sandbox mode.

## What came from a failure in a log, and stays

| Date | What happened | What was done |
|---|---|---|
| 2026-09-30 | Compaction never ran, since it counted in the server's tokens and the window in its own | It measures what the window trims by |
| 2026-10-01 | A check script in the scratch directory counted as a change, and running it as no test | A write there is no change, and running it is a test run; git says what changed |
| 2026-10-02 | A fold made the server read 26,000 to 50,000 tokens again | A fold waits until it pays for itself |
| 2026-10-02 | A request to propose first was told to make the change | Where a person reads the answer, a turn may end unchanged |
| 2026-10-02 | A page went blank on a click with every Go test green | Code a browser runs is checked in one, or reported unchecked |
| 2026-10-02 | A question was read about for 34 rounds with no answer | A question is answered as soon as what was read settles it |
| 2026-10-03 | A failing check piped into `tail` reported success; a server outlived its command | `bash -c` runs with `pipefail`, and a command's leftovers are stopped |
| 2026-10-03, 2026-10-05 | Stashes took other sessions' work | The unchanged code is a copy of the last commit, never a stash |
| 2026-10-04 | Steps were marked together at the end | A step is marked as its work is done |
| 2026-10-05 | One rule fitted models that batch their calls very differently | Counts can be tables by model family (`tuned`) |
| 2026-10-05 | 138 passing `go test` runs were folded as having run nothing | A run is known by any runner's words |
| 2026-10-05 | A file being edited was read 49 times | Its reads stay until the edits move on |
| 2026-10-05 | 15 compactions in 24 minutes, and no edit | The second without a write stops the turn |
| 2026-10-05 | 14 rounds of long thinking over one fix | The message about long thinking |
| 2026-10-05 | Most models made one call a reply | Reads known to be needed go together |
| 2026-10-05 | Landing work through the shell went wrong in many ways | A worktree lands with `git-land` (ADR 34) |
| 2026-10-05 | A plan written again lost its marks | A step kept word for word keeps its mark |
| 2026-10-05 | Nobody ever wrote project notes | The model keeps them, outside the repository |
| 2026-10-06 | A turn could end on an empty reply | It is asked again once |
| 2026-10-06 | An edit of the project's Scheme was undone for lack of trust | It is kept, and waits for the review (ADR 45) |
| 2026-10-10 | A plan was quoted against the model's own run | A run that contradicts the plan wins, and a detail is settled at the edit |
| 2026-10-10 | Exits that ran no test counted as failures | They count as no result |
| 2026-10-10 | A handover note was cut off after long thinking | It is short, puts the unmade edit first, and is asked for again if cut |
| 2026-10-11 | Checks passed with the fix absent | A check is run once against the option rejected |
| 2026-10-14 | The project's own test tools were not seen as test runs | `tool-commands` says what each one runs |
| 2026-10-14 | A sub-agent's last request read its whole context again | It wraps up with the tools it had |
| 2026-10-15 | None of 37 compactions kept the plan, and one run designed everything twice | The plan is put back after the note |
| 2026-10-15 | A run that knew its edits ended with none | Six requests to write before the stop |
| 2026-10-15 | 94 of 108 folds came too early | They wait for three quarters of the context |
| 2026-10-15, 2026-10-16 | An old test was rewritten to fit a wrong change | Decide which side is wrong first; the old expectation stands unless the request names the new one |
| 2026-10-16 | Hints written for a benchmark reached every chat | They went, and per-turn state is reset in `turn-start` |
| 2026-10-16 | A reload ran a wrapper over itself without end | It starts from what `init.scm` first found |
| 2026-10-16 | Slow checks were started in the background and polled 115 times | A check that ends by itself is one `shell-exec` call, and its status is not masked |
| 2026-10-16 | Whole long documents were read again and again | They are read by the part, found by a search |
| 2026-10-17 | `/tmp` was refused in up to 22% of lean sessions | It is a scratch directory where nobody answers |
| 2026-10-17 | A check over ten minutes was killed with nothing shown | In a lean session it is left running, and its output is in a file |
| 2026-10-17 | An edit missed for a literal `\n`, or named a tool not offered | `fs-edit` undoes one level of escapes, and shows the closest text |
| 2026-10-18 | "No file has changed" was said of work outside the folder | Not said in sandbox mode |
| 2026-10-19 | A sandbox run made its checks pass with a result shaped to them, and did not say | The finish check in sandbox mode |
| 2026-11-22, 2026-11-23 | A program that offered no tools got a call to one, or nothing | `name-task` stays offered until used, an empty reply is asked again, and a stray call is answered as not run |
| 2026-12-21 | The first request of a chat was 36 KB | Rules on code only where there is code; the terminal's tools wait |
| 2026-12-28 | A run nobody answers could not use an MCP server approved for its folder, not even to search it: no MCP tool was in `lean-tools` | The tools declared as reads, which ask nothing, are offered there; one that asks is not, as nobody can answer it. The benchmarks had no MCP server |

## Tried and dropped

What was built, what it was for, and why it went, so that it is not built again
without new evidence.

- **An explorer and a planner before the work** (2026-09-30 to 2026-12-19). The
  explorer's list of places did win some tasks. The planner chose details from
  reading, and the model kept to them against its own runs. Slower, dearer, and
  fewer tasks resolved.
- **Plans in a set form** (2026-10-03 to 2026-12-21): kinds of step, short names, a
  test and a document in every plan, plans as Scheme forms, steps marked by the
  harness from evidence. The form suited changes to this repository and no other
  work.
- **A review as the turn ends** (2026-10-11 to 2026-12-21): the check run again
  without each part of the change, the original tests put back, removed
  definitions, dropped conditions, claims no run showed, lines no test ran. Each
  point was right about the case it came from. Together they sent finished work back
  for rounds that seldom changed it, and in one run answering them was more than
  half the cost.
- **A question on each edited expectation, answered in a form and read**
  (2026-10-16 to 2026-12-20). It read real replies well, and no run showed that it
  changed what a model did.
- **Reminders of an untested or failing change** (to 2026-12-20), and **hints at tools
  while the model works** (to 2026-12-20). A tie, for more output.
- **Two profiles, lean and full** (2026-10-17 to 2026-12-19). The full one resolved
  fewer tasks, and nothing had measured it where it was the default.
- **The judge deciding whether a request needs a plan, and scoring one** (to
  2026-12-19). It took questions for changes. The judge stays, as a tool (ADR 46).
- **The code index** (to 2026-12-21). `read-definition` and `index-grep` stay.
- **Rewriting the model's commands**, such as taking off a trailing `| tail`: refused
  by the owner. A long output is shown by its ends, with a file behind it.

`scheme`, the tool that runs a small program over the other tools, stays to be worked
on and measured. No session is offered it by default.
