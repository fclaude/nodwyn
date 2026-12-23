# ADR 0018: Turn budgets and long-running turns

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-09-21
- The full text, with its amendments: `git show 5c98baef:docs/adr/0018-turn-budgets-and-long-runs.md`

## Rule

### 1. Limits are a task's own

A task has no limit until a person sets one for it (ADR 49). Tool calls, tokens, writes
and commands, and time (waiting for the person included) each bound one turn. Spend
bounds the whole task.

- Reaching a limit stops the turn, and Scheme cannot catch that stop.
- A write or command counts even inside a Scheme tool. A refused one counts nothing.
- A prompt token the provider says it read from its cache counts a tenth, about what it
  is charged at.
- A request whose cost is unknown is not counted against a spend limit, and the task
  says so once. The judge's cost counts; its tokens do not count as the model's.

### 2. No limit asks first

Each limit is one number, and reaching it stops the turn. Older logs hold the answers to
a question a "soft" limit once asked (`turn.checkpoint`); clients still show them, and
nothing writes one.

### 3. The progress guard

A count of calls cannot tell long work from a stuck turn, so repeats stop one too:

| What | Stops at |
|---|---|
| The same call, with nothing else between | 4 in a row |
| A refused call tried again, even with others between | the refusal and 3 more |
| Failed calls | 10 in a row |
| One tool failing on one path, or one call that has no path | 6 of the last 16 replies |
| Reads of a command still running | 30 in a row |
| Calls that drive a terminal | 150 in a row |

- The reply's remaining calls are recorded as not executed, and the person sees why.
  Their next message starts fresh counts.
- In sandbox mode the first row warns the model instead (ADR 55).
- Any turn that stops short records `where`: the plan's marked steps, the files the file
  tools wrote and how the last command ended.
- A provider's own wait is honoured, up to five minutes (`llm.MaxRetryAfter`). An
  account out of credit (402) is not tried again.

### 4. A long run is a chain of turns

`nodwyn run` drives ordinary turns and adds no authority. After each it asks the person
whether to go on, and that yes approves no tool.

- **The plan is the run's**, not the turn's. Each turn records one before anything
  irreversible; later turns carry it with the steps already marked.
- The run ends when a reply's last line is exactly `NODWYN_RUN_COMPLETE`, which is the
  model's word and no proof. It counts when that reply is not the turn's last, since a
  turn that changed no file is asked about it once. A run also ends at its own deadline or turn count, both optional, or at the
  spend limit. A turn stopped by another limit may be followed by the next; one ended by
  the progress guard or an error may not.
- A run resumes from its log, with its deadline and turn count. A turn with no recorded
  end needs a person to review it first.

### 5. An unattended run has more guards, not fewer

- **No question waits.** Each is answered no; with `--yolo`, ordinary ones are answered
  yes and security ones still no. The record says that nobody answered. A resume must
  say `--unattended` and `--yolo` again.
- **It starts where a person has proved to be**: at a terminal, at this computer's
  console, or on a device signed in with their passkey (ADR 30). A device that only
  answers, and a linked nodwyn, start none.
- **A console starts one in a task** (`session.run`): on New task's first message, or on
  a reply. The task keeps its model, limits, label and worktree. Its ordinary questions
  are answered yes only if its "Don't ask" is on.
- **The task is a chat again when the run ends.** The daemon closes the unattended
  session and opens the task again as a chat, so later messages and scheduled turns ask
  the person. Clients stay subscribed, and "Don't ask" is off, as after any resume. A
  sandbox's session stays as it was (ADR 55).
- **It goes on by progress.** A turn that changed the files is followed by another: those
  of the folder and of folders mounted for writing, compared by content, a commit
  included. So is one that marked a plan step. The run stops at a turn that changed
  nothing or left the files as an earlier turn had them, or when they cannot be compared.
- **A stopped turn goes back to its last passing state.** When a test run passes after
  the turn changed something, the host keeps the uncommitted changes. If a limit or the
  progress guard then stops that turn, they are put back, and what they replace is saved
  under `kept/discarded`. This covers `--yolo` and unattended sessions in a git
  repository, never a chat or a person's own stop.

## Why

- **6 of 16** came from replaying 73 session logs. It fires once, on a chat that failed
  to edit one line for about thirty calls; 5 also fired on a turn that recovered, and
  matching the error text instead fired on a long edit that succeeded.
- **Polling has its own count** because four identical polls ended two sound turns. A
  poll waits up to a minute, so thirty is half an hour. 150 for a terminal is a guess.
- **Cached tokens count a tenth** because a long chat reached a limit of 2 million tokens
  in about twenty requests, nine tenths of it read from the cache.
- **Files are the measure of progress** because the lean tools have no `plan-step`: no
  unattended turn could mark one, so every run stopped after its first unfinished turn.
- **A run ends as a chat** because who answers is settled when a session is made. A
  message sent after a run, from a phone too, had its questions answered as the run's
  were: no, or yes with `--yolo`.
- **A phone may start one** because the person who proved to be there can already turn
  "Don't ask" on, which allows more. The rule kept only the away person from the work
  that needs them least.
- **Kept files are written back as bytes, not by `git checkout`**, whose hooks a
  stranger's clone could make run. The restore refuses if HEAD moved, and never touches a
  protected path, a credential file or a link.
- A hard stop ends the strategy, so only the host can put files back. No logged failure
  asked for it: of 190 turn ends, the three such stops were chats.

## Tried and dropped

- Default limits in `config.toml` (`[budget]`), and soft limits that asked: they
  interrupted ordinary long work (ADR 35, ADR 49). The question stayed in the core and in
  every client for two months after the last limit that could ask it, so it is gone.
- A mode to pick before a task (ADR 35). A run is one box beside the message, off for
  the next one.
- Runs that start only at the terminal: someone away from it could not hand over a long
  task without staying to press "continue".
- **Judged approval**, the judge answering a run's questions (ADR 46).
- A new plan in every turn: each explored the repository again.
- A separate planner for a run (ADR 32): the plan recorded is one fixed line.
- Giving unattended runs `plan-step`: a mark is only the model's word.

## Known limits

- One reply can overshoot a token or spend limit; nothing starts after it.
- A model that alternates a poll with another call is caught by neither count.
- A run whose every turn changes something ends only at the limits it was given. Work
  outside its folders, or in files git ignores, is not seen as progress.
- A passing test run does not prove the whole change. A file over 8 MiB, or changes over
  64 MiB or 4,000 files, keep nothing. A shell's change to a protected path is not undone.

## When it changed

- 2026-10-05: the rule on one tool failing on one file, the separate count for polls,
  `where`, and waiting for a provider's pause.
- 2026-10-06: a stopped turn nobody reads goes back to its last passing state.
- 2026-10-27: limits became a task's own, none unless set (ADR 49).
- 2026-11-21: each turn starts with nothing kept, since a later turn's stop had undone an
  earlier turn's finished edits.
- 2026-12-21: a turn that changes the files counts as progress.
- 2026-12-22: the console and a device with the passkey start runs, and a task whose run
  ended asks the person again.
