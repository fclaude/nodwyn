# Browser view

## Home and a task

The console is organized around tasks (ADR 21's design canvas): **Home** starts
a task in a folder and lists what needs an answer, what is running and what
finished; a **task** shows its conversation with its plan and the approval inline,
and beside it a compact monitoring summary, what the task changed, and one
**Details** fold for the rest. Worktree tasks also have a **Review** button
which opens their changes in the centre panel.

The task's heading shows the one action for the state the task is in, **Stop**
while it works (it is not there when there is nothing to stop) or **Resume**
once it is saved, and one **⋯** menu for the rarer ones: **Search**,
**Schedule…**, **Close** (an open task), **Archive** or **Unarchive** and
**Delete…** (a saved one).

While a task works, **Send** and Enter steer it: the response stops, as **Stop**
does, and the message goes next, ahead of any queued. **Queue**, beside it, sends
the message to run when the response ends, after any queued before it. What was sent
shows above the box, dashed, as queued until the message starts, and **Stop** discards what still waits. Both are
`session.send` with `mode` `queue` or `steer`, are off for a task a run drives, and
need a message in the box.

## The monitoring summary

The summary keeps total task spend, current turn
time and context fullness in three fixed positions; the tool
calls are in Details › This turn and the cache rate is Details ›
Totals' **Token cache rate**: the rounded, token-weighted share of raw prompt
tokens read from cache across the session, not the percentage of requests
hitting cache (missing or unreported usage is excluded; no positive prompt
total shows **unknown**, reported zero cache reads give **0%**; where no reply
reports cache reads, as older Ollama servers do, the rate is estimated from each
reply's prompt-eval time and shows marked **≈**; with truncated
history it covers the log that remains). A task whose requests the log cannot
price shows **unpriced** for spend, here and in Totals, not "at least $0.0000". Other unknown
figures stay as a dash. Context shows a percentage against the recorded high
water, or an estimate when no high water is known. A reserved warning line flags tokens, time, tool calls,
spend or context at 90% of their displayed limit, and says when that limit
has been reached. These are monitoring hints, not new enforcement rules.

## What changed, and Details

The latest ask's plan is pinned at the end of the conversation, not in the
panel. Under the summary and the limits the panel lists the files the task
changed, with each file's kept versions, its documents and its attachments.
**Review** replaces the centre conversation with the same changes at full
width, to comment on; **Close review** restores the conversation and its
reply draft.

Everything else about the task is in one fold under them, **Details**, closed
until it is opened: this turn's budget, the task's totals, where it works, the
tools it was offered, the project notes it kept, and **Records**, which opens
the log, the plan record, the budget, the policy and the tools in the centre.
Opened, it stays open through events and from one task to the next, until the
page is loaded again. On desktop only what is under the summary scrolls, so
long notes cannot move it, and the panel keeps its scroll position through
redraws. On narrow screens the summary and the content stack with ordinary
page scrolling, and Details is 44 px tall to touch.

## The plan

The plan shows the
model's progress through
it: the steps it marked done (with what it says shows it), the ones it
skipped, and the next. A step folds to its title, the clause up to its
first dash, and the mark's note waits behind the fold too, so the plan
reads at a glance; clicking a step shows the whole of it, the note with it.

## The figures

After each reply the conversation shows its tokens,
how much of the prompt came from the cache — the provider's report, or,
where it reports none, an estimate from the reply's prompt-eval time, marked
≈ — and what it cost, when the model has prices (the manual, "Choosing models");
over several requests, the largest single prompt too, since each request
sends the whole prompt again. Details' Context meter shows how full
the context the model holds is against the window's high water, from the
start of a task: while a sub-agent asks in a context of its own, the meter
follows it and names it (*Context · reviewer*), and shows the conversation's again once it folds; what the
provider counted and how often it was compacted are in its tooltip, so the
panel does not shift on every reply. "Tokens used", shown from the turn's
start, is the token budget's
count: each request's prompt and reply, a prompt token the provider read
from its cache counted as a tenth. Beside them the turn's clock is split: "Model wait",
each request to a model from its sending to its reply, and "Tool time",
each tool call from its start to its result, the wait for your approval
left out. Only a figure with a limit behind it is a bar (Time, Tool calls,
Tokens used and Context, and the total spend when a spend limit is set);
the bars come first and the rest are plain rows under them. Details' **Totals**
includes a plain "Token cache rate" row (defined in [the manual](manual.md)).
The totals' aggregation is
kept in the daemon's derived log index (`session.totals`), together with spend,
judge usage, speed, clocks, approved previews and attachment metadata. Recorded
events refresh the snapshot; clock ticks extend only its open clocks while the
task runs. Totals also shows turn counts and, for CLI driver runs, run
counts; their tooltips give the latest start time. Closed tasks need no resume
to read these figures. Older daemons without this method retain the browser's
whole-log calculation.

## History in a task

The conversation opens at its latest indexed run. Earlier runs fetches five
older last-reply previews at a time; a run's event pages load only when it is
expanded, within a fixed sequence range. Closing and reopening a loaded run
reuses its content. Failures can be retried without disabling the live task;
replies to a former task cannot replace the current conversation. A latest-run
subscription selects its history and live watermark together. Historical runs
have separate renderers, so old choices and turn records do not change the
current model, prompts or gauges. The Log and Plan record inspectors label
their latest-run scope. A task without run records retains its whole
conversation view; earlier conversation before its first run remains reachable.
Run markers include CLI driver starts and `schedule.run`.

## Schedules

Home’s **Options › Schedule…** opens a schedule form beside the ordinary ask
choices, without sending immediately: its message is a required field, started
from the composer's text, so it works with the box empty. When a task cannot
start yet (no folder, a locked keychain, a model that cannot be used) the
button is disabled and says why. **Schedule…** in a task's **⋯** menu, with or without a schedule, opens its
saved definition and controls; **Remove schedule** asks first. The dialog is
titled **Schedule** here and on Home: scheduling has that one name, and
**Repeat** is only the field for how often.
**Repeat** chooses the form of the rule (at set times, every few minutes or
hours, monthly, once); days of the week are chips, times of day a list with
**Add a time**, and **Starts** and **Last day** bound it. The page works out no
times: `schedule.next` returns the rule's sentence and the next times as the
daemon's labels ("Tuesdays and Thursdays at 15:00", "Next: Tue 20 Oct 15:00,
then Thu 22 Oct 15:00", on the daemon's wall clock, which the browser's zone
does not move), and its refusal of a rule shows in the same place. The five
labels, with the daemon's zone name, are the line's tooltip. The dialog shows
the status and zone, the sentence, the message, that line and **Recent runs**
(the daemon's `history`: when, what came of it, cost), with **Close** at its
top right and the edit form folded behind **Edit**; the transcript shows a
`session.schedule` record by its `words`. Schedule creation and
changes are local-only; devices can pause and run now. A pause survives reload,
as do edits and removal. Runs discard Don’t ask and use normal approvals.
The **Schedules** page (`#/schedules`, `schedules.js`; `#/workflows`, its
address until 2026-12, still opens it) lists each schedule from the desk's list with its sentence, next time or why not, `today` (runs
and cost against `day_cost`) and the latest `history` entry, with Pause or
Resume, Run now and Schedule…; it follows the list as runs start and end.
**New schedule** goes to Home and opens its Schedule dialog once Home is
drawn. With none, it says a schedule starts from Home.
The schedule dialog offers **Run type**:
**Send a message** or **Run Scheme**. `runeditor.js` shares the editor:
a native textarea over a highlighted layer of text nodes, with comments,
strings, keywords and literals coloured in either theme, Tab indentation
and scrolling kept together. Only the selected message or program is sent.
The saved program is highlighted in the schedule dialog and the task's
evaluation record. Syntax is checked before saving; a run records
`eval.req`, output and `eval.result` under the normal task lifetime.
**Run now** executes a schedule's program. A program can ask a
model with `add-message` and `model-turn`. The page works out no words of
its own. In an older log, written while workflows could watch a source
(until 2026-12-19, ADR 53), the transcript labels an event such a workflow
attached "Attached by workflow “name”", never "You attached", and its run
marker "Workflow run · the event". The dialog has a daily spend limit beside the one per run and says
what today's runs came to.
Home lists each schedule's sentence and next time, or Paused, each card with Pause or Resume and
Run now. The daemon coalesces missed times,
records skips and closes idle scheduled sessions after 15 minutes; see the
manual and ADR 49 for log-lock deferral and startup requirements.
Whole-task spend stays in Totals, against the task's own limit; an open
scheduled task also shows This run, against the run's, and warns near either. The `schedule` browser check
performs creation, reload, pause, edit, resume, run now with an actual write
confirmation, removal and the phone layout.

## Activity and compaction

A compaction is
a note behind **Activity**: what set it off, and the context's size before
and after. Routine activity (judge requests, focused contexts, instructions
to the model, groups of calls and the token line) shares one closed
**Activity** row per stretch between replies; click it to see it all. Its
summary follows the work without opening, and counts a failed call in red
("1 failed"), whose run or group is open inside. A call that was skipped
without running (a sub-agent out of rounds, the rest of a batch after a
failure) did not fail: it is a note in the row that says why, one note for
the calls skipped in a row for the same reason. Replies, warnings, errors,
a turn that stopped short and a worktree that left uncommitted files out
stay in view; a question is asked in its card at the end of the
conversation. This folds the display only: `/compact [focus]` changes the
model's context.

## Other pages

**Connections** (MCP tools and credentials),
**Workspaces**, **Computers** (the other nodwyns this computer is linked to,
below) and **Settings** hold the rest; Settings also creates, unlocks and
sets the passphrase of the keychain. The
U3 inspectors described below sit under a task's **Details**, in the
Workspace tab. For the app
window and first-run setup see [app.md](app.md).

## Messages and failures

Messages sit at the top of the window, clear of the composer. A confirmation
("Allowed once.") is a toast that goes after four seconds, one at a time. An
error stays until it is dismissed, is announced as an alert and is not
replaced by the next message: it often says what not to do next ("check the
conversation before sending again"), and a person looking elsewhere must still
find it. An identical error is shown once, and one that can be tried again
has a **Retry** button. A read the desk makes on its own (the task list,
what waits for you, the settings, the workspaces, the models' check) that
fails is such an error, not a silent gap: only a daemon that does not offer
the method (`conn.has` is false) is treated as an older one. A page that
throws while it is drawn is replaced by its failure, with the message,
**Reload** and **Home**, instead of leaving the previous page under a sidebar
that already moved on; an error nobody caught is shown the same way as an
error toast. A lost connection says so on its own banner and is not reported
once for every read it cut short.

## Settings

Settings is what tasks start with when nobody says otherwise, kept in
`config.toml`; every other line of the file, comments included, stays as
you wrote it. It is five tabs, each at an address of its own
(`#/settings/judge`), so a link opens one and a reload keeps it;
`#/settings` is the first. Only the tab shown is drawn, and the bar of
unsaved changes keeps those made in every tab. The tabs:

- **General** — Approvals, and under a fold called Advanced, what most people
  never change:
  - **Approvals** — what a task does without asking you (ADR 35): whether it
  writes files in its folder without asking (the default) or asks first,
  and who answers a command no allow list covers: the judge, then you when
  it refuses or there is none (the default); you; or nobody, and it runs;
  whether tasks offer **Don't ask**; and, once a Google credential is stored,
  how uploads to Google Docs are handled (the manual, "Documents out"). A
  write to a protected file, content that looks like a credential and a
  command built from what a tool returned always ask. A protected file is
  one the model's file tools write; a command that changes one is a command,
  answered by whoever answers commands. The transcript says
  which calls went ahead, which the judge allowed, and why it refused one.
  - **Advanced** — **Waiting**: how long a model reply and a command may
  take. A task's limits are not here: they are the task's own, set on its
  panel (below). **Context window**: the water marks between
  which a task's context is summarized or trimmed (unset, they follow each
  model's context less its reply cap; set, they shrink only for a model that
  cannot hold them), the largest tool result shown whole, and the fallback
  reply cap of a model that has none of its own and none its provider
  publishes. **Containers**: podman, docker, or whichever is installed, for
  contained MCP servers. The fold is closed, and open while a change waits in
  it. The addresses `#/settings/context` and `#/settings/tools`, which were
  tabs of their own, open it and are replaced by `#/settings/general`.
- **Models** (ADR 41, ADR 47) — two things.
  *Default for new tasks* is a model from the list and its default effort, as
  a task chooses them; it waits in the bar like the settings (the judge new
  tasks ask is the Judge tab's, which this row links to).
  *Providers and their models* lists each model server as a card with the
  models on it under it, each with whether it can
  be used and, when not, the sentence that says what to fix (needs its key,
  keychain locked, key not allowed, not answering); **Test** sends it one short
  request and shows the reply or the provider's refusal; **Check again** asks
  every server now; **Add a provider** and **Edit** (whose form opens where it
  was asked for: below the list for Add a provider, in the provider's card
  for Edit, with the keychain's form beside it in that card when a key needs
  it unlocked) take a preset (which says
  the kind), an address, a dialect, a name (under a **More** fold, when
  adding) and an API key (kept in the keychain, bound for the provider's
  requests and its model list, never in the page again; the form takes a key
  for a provider that has none, and a stored key's value is changed under
  Credentials, which the form links to), with presets that only fill the form.
  The models under each provider are the list the pickers offer, each with the
  efforts it takes and
  a line saying its context length and prices; **Add a model** and **Edit**
  (whose form opens where it was asked for: in the provider's card for its
  own Add a model, which keeps that provider, under the model for Edit, and
  below the list for the Add a model there)
  take a provider, a model id (suggested from what the provider lists, asked
  with its key as the form opens, and offered as buttons when the list is
  short) and, under a **More** fold that is closed when adding and open when
  changing, its efforts (*As published*, the provider's, once the id is
  given and `models.published` describes it), what it is for and the effort
  it starts at; and its own settings (ADR 41,
  amended 2026-10-05), each with what the provider publishes as its
  placeholder: its context length, its reply cap, which comes out of it, with
  a line under both saying what the conversation is left with as they are
  typed, its prices, which price a request when the provider reports no cost,
  and whether it takes images (what its provider publishes, else yes, until
  you choose); under *More settings*
  its temperature and seed, and for a chat-completions model which
  field caps its reply (not on the Responses API, which reads none and has
  no seed, as its hint says), how its requests name their session and whether they
  ask the provider to cache the prompt, which a Claude model needs (the
  manual, "Keeping the cache warm"), or for Ollama how long it stays loaded.
  The default model's settings are its entry's, so editing it changes the
  model wherever it is chosen. These forms are drawn from state kept for the
  visit, so the readiness checks that arrive while one is being typed into
  redraw the page without losing what was typed, and leaving Settings drops
  it, a key included.
- **Judge** (ADR 46, ADR 47) — what new tasks ask, and the judges set up.
  *Status* says which judge new tasks ask and whether it can be asked: its
  key stored, unlocked and allowed for its host, as a provider's key is
  checked (the judge's service is not asked, so ready is not yet its answer),
  or why not. *Default for new tasks* chooses among them, or none. *Judges*
  is a card for each judge set up, with its host, its model and its price
  (both known: its provider's judge model, and the price nodwyn keeps for its
  questions), and, for Jev, **Replace the key** (a link to Credentials) and
  **Remove**. A judge not
  set up yet is offered in place: paste Jev's key, or an OpenAI API key, and
  that is all; one added when there is none is chosen as the default, which
  waits in the bar like the rest. A ChatGPT
  plan's server is no judge, since the Decisions API takes an API key, and
  the OpenAI card says so. Under a fold called **Tuning**, closed unless
  something in it is set: *Who may ask it* (a task's programs, or the model
  too; the judge is turned off by *No judge*, and a hand-written
  `judge.content` of `none` or `plan+summaries` is shown as such until one of
  the two is chosen), *Waits for an answer* and the
  default judge's own prices, each empty for the published one. A `[judge]
  model` its provider does not answer to is said, with a button that clears
  it.
- **Keys & devices** — the keychain (its create and change forms say the
  8-character minimum, check it before sending, and keep what was typed when
  the daemon refuses, so a wrong current passphrase does not empty the new
  one; what is typed is forgotten once it worked, and an unlock forgets it as
  it sends); **Credentials over remote HTTP**; and **Other devices**:
  **Invite a device** (an invitation's code, and its link where the address
  is not this computer's loopback; on this computer, one that lets in a
  device that only answers, with a line naming `nodwyn devices invite` for
  one that makes a passkey), the paired devices, each with whether it
  signed in with a passkey and who let it in, and **Revoke**, which asks
  first; the passkeys, each with **Remove**, which asks first; and, on a
  device that only answers where passkeys work, **Sign in with a passkey**.
- **This browser** — its appearance, whether it shows the model's thinking,
  its notifications, and this connection. What it holds applies at once, as it says.

**Saving.** One rule. A choice made in Settings
waits in the bar at the bottom of the page and is saved with the others:
the settings of every tab, the default model and effort, and the answer for
uploads to Google Docs. Acting at once are keys and the passphrase (a secret is
never staged), a provider or a model, each its own form with its own Save, and
the choices of **This browser**, which change nothing on the computer.

A field left empty takes its default, which it shows; clearing one puts the
default back. The daemon checks the settings together as it would on loading
the
file, so a soft limit can be raised past the old hard one along with it.
They apply to tasks started afterwards; an open task keeps the limits and
model it started with, and its Budget details say which. A task's model and
effort are changed under its own message box (below). The judge's address,
its credentials, the keys of the providers (beyond saving one with its
provider) and the other `[policy]` entries are set where they are reviewed, or in
`config.toml`.

**Credential transport.** Keys & devices offers **Credentials over remote HTTP**,
set to **Require HTTPS** by default. **Allow HTTP** saves
`policy.allow_insecure_http = true` in user configuration. New/resumed tasks take
that choice; provider tests and model lists use the daemon's current choice.
Loopback HTTP remains available with the switch off. Credentials on remote HTTP
can be read or changed along the route. Bindings, redirect refusal and TLS
certificate checks still apply; the separate MCP, OAuth endpoint and Google
upload URL rules are unchanged.

**Project startup.** The console opens an untrusted project's tasks with the default
loop, skipping its init and approval files and showing a note. Review and accept
them using `nodwyn trust --repo PATH` from this computer's terminal. A changed
revision needs review again before reload/resume. A device signed in with a
passkey (Other devices, below) can do it from Workspaces: each folder with startup
files says whether they are trusted, and **Review…** shows both files whole with
their revision; **Trust this revision** sends that revision, after a touch of the
passkey, and the daemon refuses it if the files changed since; **Revoke trust**
asks first. Files too large to read whole are not offered. This computer's own
console and a device paired by invitation can read the state but not grant it
(this computer's sign-in was a cookie every server on loopback was sent, and
the grant stays the passkey's so that no leak of that sign-in grants it):
`nodwyn trust` is the way there. Existing tasks must be restarted
after a grant or a revocation, to load or discard their code and grants.

**The model picker.** Under the message box of the New task window, and under
a conversation's, a **Model** and an **Effort** select. Both list the models
of Settings grouped by provider, each labelled with what is wrong when it
cannot be used, and the efforts that model takes (*Not configurable* when it
takes none). Choosing another model keeps the effort when the new model takes
it, else takes that model's own default, and says so. A **Judge** select
(ADR 47) is under New task's **Options**, and in a conversation's picker: *No judge*,
then each judge of Settings › Judge, labelled with what is wrong when it
cannot be asked. A judge that cannot be asked does not stop a task: a program that asks it gets
an error. The lines under the picker say why. A conversation's summary
names the judge it asks ("judge Jev"), and nothing when it has none.

- *New task.* It starts on what was chosen for the task before it (ADR 41,
  amended 2026-10-27), and before any choice on the default of Settings. The
  choices (Runs on; per host the model and effort, the judge, the helpers
  and, per folder, In a worktree) are kept by this computer's
  daemon (`newtask.last`, `new-task.toml`), saved as each is made and not
  dropped when a task starts, so a reload, an app restart or another browser
  starts with them; a daemon without the method leaves them to this
  browser's storage. Picking the default model or judge again keeps none,
  so the next task follows Settings' default; a choice never changes the
  default. The model, effort and judge are sent only when they differ from
  the default. A model that cannot be used is said so and a task is not
  started on it; one removed from the list is said to be gone, and the page
  does not pick another.
- *A conversation.* The selects show what the next message is answered with
  and change it (`session.model.set`). After a choice, the lines under them
  say that the change takes effect from the next message; an unchanged running
  response shows no change notice. When a choice is queued, they say it keeps the
  model and effort it started with and the choice waits for it, naming both,
  and, if the choice could not be applied when it ended, why. A conversation
  whose model is no longer offered shows *Choose a model…* and its reply box
  stays shut until one is chosen. A closed task shows the model and effort it
  was left on in its heading. The selection is the daemon's and the log's, so
  it is the same after a reload, a reconnection or reopening the task, from
  any window. An open task whose model's context nobody knows (its model
  state's `context_unknown`) says under its heading that it works in the
  default window, which compacts early, with an **Open Settings** button
  (ADR 41, amended 2026-10-05) to Settings › Models. Its Judge select moves
  the task to another judge, or none, from its next question
  (`session.judge.set`); while a response runs it waits, since a judge is
  chosen between turns, and the transcript says each choice ("Judge: Jev ·
  jev-latest at api.typesafe.ai"). The judge is what the task's Scheme asks;
  it answers no question of the person's (ADR 46, amended 2026-12-19), so
  nothing beside it chooses who answers commands. The task picker's summary
  says the judge ("judge Jev").
- **Helpers** (ADR 27, amended 2026-10-09). Beside the picker, New task has
  a **Helpers: none** fold listing the other models with the labels each
  carries; ticked models are sent as `delegates` in `session.open` /
  `worktree.open`, so the task's model may hand work to them with its
  `delegate` tool. None is the default; the models ticked are kept for the
  next task as the model is (ADR 27, amended 2026-10-27), the model chosen
  and the default model are not offered, and the fold is on this computer
  only, like the Judge select. A task's page says "May hand work to: ..." beside its
  picker. Settings › Models edits a model's labels (*What it is for*, with
  hint buttons); the change reaches open tasks.
- **A labelled folder** (ADR 71). The picker offers only the models that carry
  the folder's labels, starting on the first that can be asked when the choice
  kept for other folders has none, and leaves that choice as it was. The Judge
  select and the Helpers ticks give way to a line naming the models work may be
  handed to. The folder's chip, its row on Workspaces and the task's heading
  show the label. `desk.labelsOf` finds the labels of a folder nobody named that
  lies in a labelled one, or holds one; the daemon decides.
- A paired device sees the selects, disabled, and a line saying the model is
  chosen on the computer nodwyn runs on; Home shows only the default model's
  name. It has no Judge or Commands select: the judge, and who answers
  commands, are chosen on that computer too (ADR 47, ADR 35).

## Tasks, folders and files

**Starting.** Home's composer starts a task in the folder picked last,
which this browser remembers like the theme; until a folder has been
picked, it starts in the first one on the list. The **Work in** chips are
the one folder control. The bar holds what every task needs: **Attach**,
**Options**, the model (its Effort select is left out for a model that takes
none) and Send. **Options** holds the rare choices, **In a worktree**,
the helpers, the **Judge** and **Schedule…**, and says how many differ from
their defaults; Escape closes it. It and its Helpers fold stay as they were
left through any redraw of Home, until a task starts. A started task's page
opens when its start gets there, from Home or on that page: a start that
ends after you went elsewhere (an image's confirm stopped) leaves you there.
A task listed before its first message was recorded is read again at its
next change, so it does not stay "Untitled task" while it asks. **Enter** starts the task and
**Shift+Enter** breaks the line, as in a task's reply box (Cmd or Ctrl+Enter
starts it too), and a line under the box says so. **Schedule…** opens the
schedule with the message typed so far; the schedule is saved with the
message the form holds, so it works with an empty box and is disabled, with
the reason as its title, only where a task cannot start (keys locked, no
folder, the model blocked). A start the daemon refuses before any task opened
says "The task did not start: …" and leaves the message in the box; only a
lost connection or a timeout, which may have started one, sends the person
to the task list. On a phone only **Needs you** comes above the composer;
Running, Scheduled and Recently finished follow it. A section with nothing in
it is not drawn, Spend among them, so a new person's Home is the composer
alone. **Add a folder** names one
and, in the app window, opens the system's folder chooser; in a browser,
**Browse…** lists the folders of this computer, one level at a time, for who
may add one (`folder.list`). With a message written and no folder chosen, the
line under it says **Choose a folder first.**, and Enter opens that form.
`nodwyn app` started inside a git repository starts with it chosen: the launch
address carries it beside the ticket, and the tab forgets it unless a task is
started or the folder picked. A repository with no commit yet is not offered a
worktree, which would be refused. Workspaces lists
named folders and **Folders tasks used**. **Add a workspace** names another;
**Edit** changes its name and **mounted folders** (other folders a task may
read, or read and write, by absolute path). **Forget**, on both kinds
of row and only on the computer nodwyn runs on, takes a folder out of the
lists after a confirm; what it keeps and what brings the folder back is in
[the manual](manual.md#forgetting-a-folder-in-the-console).

**Finding a task.** The sidebar's magnifier opens one search box. It filters
every task's title, folder and branch, the archive included, and, above them,
offers **Search conversations for "…"**, which looks for what was said in the
tasks (**Enter** takes it too); **Escape** clears and closes the box. The
conversation search is anchored on the task on screen, else the newest task in
the folder Home would start in, else the newest, since the daemon takes the
project from the task it is given.
Home offers the
first six folders; the rest are a click away on Workspaces. The name,
mounted folders and forgotten markers are kept in `workspaces.toml` in the
config directory, never in the folder, so a folder someone else commits
cannot mount anything (ADR 22). Mount changes apply to tasks started
afterwards; already-open tasks keep what they loaded.

**Labels** ([ADR 71](adr/0071-a-folder-and-its-models-carry-a-label.md)). A
folder's editor has a **Label** field. A word typed there brings up the models
with a box each, ticked for those that carry it; **Save** writes the ticks that
changed to the models (`settings.model.write`) and then the folder, and refuses
a label with no model ticked, under which no task could start. No model is
ticked for the person: an address does not say whose machine answers behind it.

**Retrieval** ([ADR 50](adr/0050-retrieval.md)). A folder's editor has
**Let the model search the earlier tasks here**, off until ticked; it counts
from each task's next call, open ones included, and a folder's row says when
it is on. A folder whose repository index exists has a line saying what it
holds (files, size, when it changed, how many working trees) with **Forget
the index**, which deletes it until the next search builds it again; a
paired device sees the line but not the button. A task's **Details**
show the same two things for its folder (**Search index**, **Earlier
tasks**, under Workspace), and read the index again each time they are opened. In the
conversation the model's searches, recalls and index updates fold with its
other looks and say what they did in words; a build of the index is a line
under the call that made it, and the build's own reads of files never mark
that call.

**In a worktree.** Under Home's **Options**, **In a worktree** is checked
by default for a git workspace, and as it was left for the folder's task
before once it was changed there, is disabled with the reason for a named
folder that is not a git repository (a folder no workspace names is left to
the daemon, which refuses), and starts the task in a git worktree of its own
([ADR 34](adr/0034-sessions-in-git-worktrees.md)): a checkout of the
repository on a branch of its own, `nodwyn/<id>`, in
`.nodwyn/worktrees/<id>`, so several tasks can work on one repository at
once without touching each other's files or the ones you are editing.
Uncheck it to start in the folder itself; the choice is kept for that
git workspace in this tab. Only a git repository's top
folder with a commit can have one; any other is refused, in a sentence,
when the task starts. Uncommitted changes in the folder are not in the
worktree, and the conversation says how many. The task is listed under
its repository; its heading shows the branch, and its Workspace panel the
branch and where it started. Its changes stay on that branch until it is
merged. The task's **Review** button, or **Review** beside a worktree task
under Home's **Recently finished**, opens its changes in the centre panel.
Each file has its status and a diff, rendered as literal text. **Unified** is
the default, with old and current-file line numbers; **Side-by-side** aligns
the old and new files, leaving a blank where only one has a line. Long lines
wrap within the diff; on a phone the split diff scrolls sideways without
widening the page. A line starting with `++` or `--` is content, not a header.
A closed task's review says to resume it, with **Resume and review** beside
the message: one step resumes the task and opens the review (Home's **Review**
link lands there for a saved task). **Close review** restores the
conversation and reply form without discarding either draft. The review is
built again only when something it shows changed (its diff, the comments, the
layout, whether the task works), not for every recorded event, so a selection
in a long diff and the reading place stay while the task works. Comments and an
unsaved notes draft survive a reload of the same task, which a failed send or
answer causes; only another task starts without them.

**+** on a current-file line (or **Comment on file**) writes a comment, which
**Remove** takes back. Old-only deletions have no line-comment control; use a
file comment instead. **Send review** sends all comments as one message ordered
by file and line, with only the current-file line number and the comment,
and clears them only after acceptance. Send waits while the task works;
a refusal keeps the comments and overall note. Once opened, the diff is read
again when a turn ends; **Refresh** reads it now. A failed refresh keeps the
previous diff, and late replies cannot reopen a closed review. A comment whose
file or line the diff no longer shows is listed under its own heading, still
counted, and one whose line now says something else is marked. Comments, an
unfinished comment and the overall note survive redraws, mode changes and
closing/reopening in this tab, with the reading position and textarea caret.
Reloading the page loses these drafts. Home's approval **Review** links still
open the conversation's pending request, not this worktree review.
Closing the task removes the worktree and its branch only when
nothing in them would be lost: no change, no untracked or ignored file (an
attachment is one), no commit its base lacks. Otherwise both stay, and
resuming the task works in them again; a worktree that was removed is made
again on resume.

**Limits.** A task has none unless you set some for it
([ADR 49](adr/0049-scheduled-tasks.md), amended 2026-10-27): its turns work,
and wait for your answer, as long as they need. Its panel says so in one
line under the monitor, **Limits** **None**, beside **Add a limit**, which
shows the kinds not yet set: tool calls, writes and commands, tokens and
time, each a turn's, and spend, the whole task's. Picking one opens a field
for its value (a time as `45m` or `1h30m`, a spend as `5` or `2.50`); Enter
or **Set** saves it, Escape or **Cancel** leaves it, and a value that cannot
be a limit is said and not sent. Each limit set is a chip: its text opens
the same field to change it, its cross removes it. A change is one
`session.limits.set` with every limit the task then has, applies from the
next turn, and is a line in the conversation; a turn stops at a limit
without asking first. Details' **This turn** shows a bar against each
limit set and "no limits" without any, and Details › Budget says "no
limit" for each not set. During a run the chips are read only: a run keeps
the limits it started with. A paired device may add a limit or lower one,
which only stops a turn sooner; it has no cross, and the daemon refuses it a
raise. Home offers no limits: a task starts without any.

**The task list.** The sidebar puts what needs your answer first, across
folders. Every other task is under its folder, newest activity first, and
the folder whose task worked last comes first; the order follows as turns
end and tasks close. A folder shows five tasks and **Show N more**, and
its heading folds it (this browser remembers which). The sidebar’s filter matches
titles and folder paths in every folder and in the archive
([ADR 39](adr/0039-named-archived-deleted-tasks.md)). Only the task list
scrolls: the search, New task, the places (Connections, Workspaces,
Settings) and the model's state stay in view however long it is, and a
redraw keeps the list where it was.

**Switching.** A task picked from the list puts the focus in its message
box, so the next word goes to its reply, and a word not sent is kept for
it. An open task's page is kept while another is shown: it stays
subscribed, draws what happens meanwhile, and comes back at once as it
was, without reading the conversation again. The eight most recently
shown are kept; a saved task's page, or one past those, is read from its
log when it is opened. The page says "Loading the conversation…" until its
first event is drawn; a load that fails says so where the conversation would
be, with the message and **Retry**, and the reply box says why it is off; it
is read again on Retry, or when the task is opened again (a scheduled run),
never on its own while other tasks change the list. A
saved task's reply box is not dead: **Send** resumes the task and then sends
the message (nothing is sent if resuming fails, and the text stays in the
box), and **Resume** in the heading stays too. A key typed into a request card is cleared when you
switch away.

Streamed text and thinking are joined for the next display frame, without
redrawing the task's heading and detail panels for each fragment. A task
kept off screen buffers those fragments until it is shown or another kind
of event arrives. Replies and questions flush preceding fragments at once,
so their order does not depend on a background tab receiving frames. The
conversation follows new text only while you are already near its end.

A task is read by its first message until you name it: the pencil beside
its heading (or a double click on it) turns the heading into a field;
Enter or clicking away saves, Escape keeps the name, and an empty name
gives back the first message. A closed task has **Archive**, which moves
it under **Archived** at the end of the list (**Unarchive**, or resuming
it, brings it back), and **Delete…**, which asks, then removes its
conversation and log for good and leaves the files it changed as they
are. An open task is closed first. Right-clicking a conversation in the
sidebar opens the same choice as a menu: **Close** for an open task,
**Archive** or **Unarchive** and **Delete…** for a saved one. A paired phone renames and archives;
this computer deletes, and so does a device signed in with a passkey,
after a touch of it.

**Attaching.** The paperclip in either composer attaches files to the next
message (at most 20 MB each): text formats, PDF, `.docx`, `.xlsx`, `.pptx`,
and images (PNG, JPEG, GIF, WebP; at most 10 MB) when the control model
takes them; line mode attaches nothing. Nothing need be installed for any of
them. Each file is copied into the folder's
`.nodwyn/attachments/`, its text redacted and capped, and shown to the
model as data. The conversation shows a chip per file with how many
secret-like strings were hidden.

An image cannot be redacted, so before it is attached the task asks, as a
security request card: it names the file, the model and its host, and
whether that host is this computer. Sending waits for your answer; from
Home the task opens first, so the card is in front of you. **Deny** (or
**Stop**) leaves the image out and keeps your message unsent, in the task's
reply box: send it there, with or without attaching again. Home starts
afresh, so the same image is not asked about twice. An attached image shows as
"image · 1200×800 · ~1,105 tokens": what it costs the context. It goes only
to the host you allowed, never to the judge.

A **scan** (a PDF whose pages are pictures) is asked about the same way, once
for the whole of it: its first ten pages go to the model as images, and the
card says how many and where to. If the model takes no images and `tesseract`
is installed on the computer the task runs on, the scan is read there and
attached as text, with nothing to ask.

**Documents.** Beside a task, under Changes, **Documents** lists each PDF, Word
file, spreadsheet and presentation it read, wrote or was given, the latest
first. **Open** shows one in the centre: a PDF a page at a time as a picture,
a spreadsheet as a table of its first thousand rows, any other as its text.
It works on a phone and for a task that is closed. The computer the task runs
on draws and reads the document and sends only pictures and text, so nothing
in it can run or load here, and only a document in the task's folder (or one
mounted in its workspace) that the task itself may read is shown. Text hides
the folder's secrets as the conversation does; a page's picture shows what is
on the page.

**Undo.** Unless git already has a file committed and unchanged, nodwyn keeps
its previous content before changing it, so a write that went ahead without
asking can be taken back. A task's **Changes** list names the files it
changed, by its file tools or by a command, each **added**, **modified** or
**deleted**: the host compares the folder at the end of every turn and every
undo (`turn.changes`), so a file put back leaves the list. **written** marks a
file the comparison does not cover, in a mounted folder or ignored by git. Click
the filename, or focus it and press Enter or Space (the focus stays on it
while events redraw the panel), to expand its diff since the task began, read
from the folder as Review reads it, with line numbers and addition/deletion
counts; long lines wrap, since the side pane is too narrow to scroll them.
Beside the list, **Undo the last turn** does what **Undo this turn** does under
its message, and a worktree task has **Land on BASE**.

A folder nobody kept (the work box is off, and the task has no worktree) has no
comparison. The list is then the writes nodwyn allowed, says that what commands
changed is not known, and shows each write as it was allowed; so does a closed
task, whose folder is not read. Empty and oversized diffs say so explicitly.

**History** lists kept versions. **Compare with current file** reads the chosen
kept version and today's file on demand: deletions are lines from the kept
version, additions are lines in the current file. A missing current file is
shown as a deletion. This read-only comparison does not restore anything or
refresh automatically. Open previews and comparisons survive redraws; replies
for closed History lists, old requests or another task are discarded.
**Restore** writes a kept version back as a write like any other (it
asks only when Settings › General › Approvals has writes ask), and keeps the current
content too. From a terminal: `nodwyn versions FILE` and `nodwyn undo FILE`.

**Tools from MCP servers.** Connections › Tools adds a remote server (HTTPS, or
plain HTTP to this computer only; a key goes to the keychain, bound to that host only)
and the folders it is offered in, lists its tools for
review, and approves that exact tool list. For each tool you say what it does
— reads, changes things, or leave it undeclared — and whether it is offered;
nothing is offered until you choose. An undeclared tool asks every call and
offers no standing answer. If the server later changes its tool list, new
tasks withhold its tools until you review again.

A server can also be **contained, on this computer** (ADR 23 W3b): its image
pinned by digest, the hosts it may reach (none, or a list its proxy lets
through), the workspace folders it sees, and, if it needs a key, the
variable it reads it from; the key goes to the keychain, bound for every
listed host. Its page says what it can reach, whether podman or docker is
there, and whether its image is; Pull downloads the image by its digest,
which nothing else in nodwyn does and a task never does. Reviewing its tools
starts it in a container and removes it after. A confirm for one of its
tools says it sends to the contained server and what that can reach; a
connection its proxy refused shows in the task.

Or **in a box, on this computer** (ADR 23, amended 2026-12-19): the program
to run (a full path or a name on your `PATH`) and its arguments, the hosts
it may reach, the workspace folders it sees (where they are), and the key
variable. nodwyn runs it in a work box of its own, as it runs a task's
commands, with a proxy of its own for its hosts and nothing of your home
folder but your toolchains; there is no image and nothing to pull. Its row
reads "Boxed · COMMAND · network: …", and its page says what it can reach;
reviewing its tools starts it in its box and stops it after, and where no
box can run the page says why it did not start.

## Credentials

**Connections › Credentials** (`#/connections/credentials`, or Settings ›
Keys & devices › Manage credentials) lists what the keychain holds: each
credential's class, kind (an API key, or an OAuth2 account with its provider
and granted scopes, and when its access token runs out), what is configured
to send it (the main model, another model, a model server, an MCP server,
Google Docs, the judge) and the binding rows that allow it somewhere. A credential allowed
nowhere is marked: nodwyn refuses every request that would carry it. A class
a model or an MCP server sends that the keychain does not hold is named at
the top, with a button to add it; so is a keychain without a passphrase.

- **Add a key**: a class, the value (a password field; nothing shows it
  again), and optionally the host it may go to, its methods and where it goes
  in the request (`Authorization: Bearer`, another header, a query parameter,
  the body, or a contained MCP server's environment variable). The host is
  saved as one exact binding row per method.
- **Allow it for a host** adds binding rows for a credential already stored;
  an OAuth2 credential's rows carry the scopes it was granted, so a broader
  token is refused.
- **Replace the key** gives a static key a new value after it was rotated
  where it was issued; its id and class stay, so its bindings and what uses
  it carry on.
- **Connect an account (OAuth2)**: a provider (google, microsoft, github,
  notion, or custom with its endpoints), your OAuth client's id (and secret
  if the provider insists), scopes (the provider's narrowest useful set by
  default) and a class. nodwyn opens the provider's consent page; when you
  agree, the provider sends the browser back to a listener on this
  computer's loopback, and the tokens go into the keychain. The page waits
  up to five minutes and shows the outcome. **Authorize again** does the same
  for a credential the provider stopped refreshing. It works from a browser
  on the computer nodwyn runs on, since that is where the provider sends you
  back.
- **Remove…** asks first, naming what uses it; an OAuth2 credential can be
  revoked at its provider and removed, or removed here only. Its class's
  rows leave `bindings.toml` with it, so the next credential given the class
  does not inherit them, unless another credential still has the class.
- **Remove** on a row of *Where it may go* takes that host back after a
  confirm (`credentials.unbind`): the row as listed, whatever its methods,
  goes from `bindings.toml`, and every other byte of the file, comments
  included, stays. A row the text cannot be cut at (written as an inline
  array) is refused with the file unchanged: edit it in the file, or in a
  task's Details › Policy.

No reply carries a value or a token. A paired device sees the list but
changes nothing.

## Other devices (ADR 30)

```sh
nodwyn ui --listen 127.0.0.1:7777 --name https://desk.example.net   # behind your proxy that ends TLS
nodwyn ui --listen 0.0.0.0:7777 --name desk.example.net:7777 --tls-cert cert.pem --tls-key key.pem
nodwyn ui --acme nodwyn.example.net --acme-accept-terms   # the console gets its own certificate, on :443
nodwyn ui --listen 100.101.102.103:7777          # a VPN address, plain http: devices only answer
nodwyn ui --name https://desk.example.net --apple-app TEAMID.BUNDLE   # the iPhone app may use your passkeys here
nodwyn devices invite                            # an invitation for another device
nodwyn devices                                   # list paired devices
nodwyn devices revoke phone
```

A console other machines reach (`--listen`, `--name`) takes no pairing code
and prints none (ADR 30, amended 2026-10-17). A browser on another machine
pairs with an **invitation** and a device name: `nodwyn devices invite`
prints one on the computer nodwyn runs on, and this computer's browser or a
paired device makes one in Settings › Keys & devices, with a link
(`/#invite=CODE`) that fills it in.
An invitation is twenty characters, good once and for ten minutes; it is
typed in any case, with or without its dashes. It names a new device: a name
a paired device or a passkey has already is refused, and the invitation stays
good for another. This computer's browser pairs
with the launch ticket `nodwyn ui` opens it with, when it listens on
loopback; nothing on such a console pairs this computer by code, so neither
a forward to its loopback address nor another account on the computer can.

**Over https, the person signs in with a passkey.** Where passkeys work
(https, through `--tls-cert` or a proxy named `--name https://NAME`, or a
`localhost` name), the invitation from the terminal or from a device signed
in with a passkey, after a touch of it, makes a passkey on the device that
uses it (**Connect and make a passkey**; **Connect without a passkey** pairs
one that only answers). Any other browser then signs in with that passkey,
with no invitation (**Sign in with a passkey** on the pairing page): a passkey
synced to the person's other devices, or the one on their phone through the
browser's QR code. A device paired without one signs in with it from Settings
› Keys & devices. The person's first passkey comes from `nodwyn devices
invite`: an invitation made in this computer's own browser lets in a device
that only answers, as one from such a device does. This computer's sign-in was
a cookie the browser sent to every server on this computer it visited (a
task's dev server, a container's published port), and a passkey made with it
outlasted the console, was reached wherever the console is, and could trust a
project's startup code; the person stays the terminal's and the passkey's to
make, so that no leak of this computer's sign-in makes one (ADR 30, amended
2026-10-19). The person's device makes the choices this computer makes:
a task's model, judge and helpers, raising or removing its limits, its
schedule, a key the
model asks for, unlocking the keychain. To change setup (Settings, providers
and models, credentials and OAuth sign-in, the keychain's creation and
passphrase, MCP servers, workspaces, the index, the policy files and
bindings, devices and passkeys) or delete a task, it asks for a touch of the
passkey in a dialog, **Use your passkey**, once: the touch lasts until 15
minutes after the device's last setup change, and the request it held back
is sent after it. The console's standard error says each sign-in,
invitation, touch and setup change a device made, never a value.

A device stays signed in while it is used. Its cookie (HttpOnly,
SameSite=Strict, Secure over https) is set again for 90 days whenever its
console loads or connects; a device not seen for 90 days is forgotten.
`devices.toml` in the config directory keeps each token's and invitation's
SHA-256 and each passkey's public key, so the file cannot pair anything, and
a restart or an upgrade signs nobody out. Revoking takes effect without a
restart: new requests are refused at once, and a console the device already
has open is closed before its next request, or within five seconds if it is
only watching. Removing a passkey (a lost phone's) signs nothing in with it
again, and the devices signed in with it only answer; the last one stays.

The console answers only to the names it listens on, so a wildcard
`--listen` (`0.0.0.0`, `::`) needs `--name` with the name browsers use. A name
is `host:port` as the browser's address bar has it; a proxy that ends TLS in
front of the console sends the bare name and an `https://` origin, which
`--name https://NAME` says: the console then expects that origin for that
name, marks the device cookie Secure, and still speaks http to the proxy. A
refused origin is answered with the one expected. `--tls-cert` and
`--tls-key` are read again when either file changes, so a renewed certificate
is served without a restart. `--acme NAME` gets the certificate itself from an
ACME CA such as Let's Encrypt (it serves https on :443 for that name, keeps
its certificates in `acme/` of the config directory and renews them; the CA's
terms are accepted with `--acme-accept-terms`, and `--acme-directory` and
`--acme-email` name another CA and an address for its notices). Every answer from a device is recorded as the
bridge's kernel identity followed by `via web:NAME`, and `passkey:NAME` for
the person's device.

The console pings an open page every 30 seconds and closes a connection that
has not answered within a minute: a proxy such as `tailscale serve`, or a
network on the way, keeps a connection that carries pings open, and a phone
that slept or lost its network gives back its connection to the daemon. The
page connects again by itself when it can (the conversation, above): after
a sleep, a change of network or a restart of `nodwyn ui` or the daemon, a
paired device comes back without pairing again, and a revoked one goes to
pairing and stops trying.

A device that only answers (paired by a plain invitation, or over plain
http, where browsers allow no passkeys) can read tasks, start and steer them,
and answer approvals once, as the core offers; it can also restore a kept file version, save project notes,
read the policy files, see the credentials, stop a run and invite another
device that only answers. Its tasks ask what Settings › General › Approvals
says they ask. It cannot start a run that nobody answers (it is shown no **Run
unattended**), turn on "don't ask", turn a task's
limits off or on (its tasks start with them on), save a credential binding,
write a policy file, unlock or create the keychain or change its passphrase,
add, replace, allow, authorize or remove a credential (a key the model asks
for included: the device shows the request), change Settings, the model or
how uploads to Google Docs are handled (it can answer the first upload's
question with "allow by hand" or "deny", never "always allow"), edit
workspaces, add, review, approve, pull or remove MCP servers, evaluate
Scheme, or list and revoke devices. A request counts as remote when it comes
from another address or names this console by anything but its loopback
address (a proxy connects from loopback on a phone's behalf). Launch tickets
pair only local browsers. Without https, traffic is unencrypted unless the
network encrypts it, and the cookie can be read on the way.

**The iPhone app** (ADR 64) pairs as a browser does and signs in with the
passkey when the console names it: `--apple-app TEAMID.BUNDLE` (repeatable)
serves `/.well-known/apple-app-site-association`, which iOS reads before it
lets an app ask for a host's passkeys. Without the flag there is no such
file and the app pairs as a device that answers. The file grants nothing:
the person still touches the passkey and the console still checks it.

**On a phone, the console is an app** (ADR 52). The page links a manifest
(`manifest.json`, its icons in `icons/`) and registers a service worker
(`sw.js`), so a phone that reaches the console over https adds it to its Home
Screen (Safari's Share › Add to Home Screen, Chrome's Install app) and opens
it full screen. The worker handles no fetch and keeps no cache: every request
reaches the bridge and its checks as before, and no task, prompt or diff is
stored on the phone. It shows the console's notices, and those the daemon
sends while nodwyn is closed (see "Cross-session attention" below). The page keeps out of the notch and the home indicator by
the screen's safe areas, which are zero elsewhere. An iPhone's Home Screen
app keeps its storage apart from Safari's, so it may ask to pair again. Over
plain http to another address neither the app nor its notices are offered;
the console still works in the phone's browser.

# Local browser view

The U3 session desk supports conversations, prompt replies and session lifecycle
controls. Run a daemon, then attach the browser bridge in another terminal:

```sh
nodwyn daemon
nodwyn ui                         # opens the local browser page
nodwyn ui --read-only             # view only; no replies or lifecycle changes
nodwyn ui --socket /absolute/private/sock --no-open
```

`nodwyn ui` connects to an existing daemon and opens the page with a one-time
launch ticket in the address's fragment, so that browser pairs itself. The
ticket is on the browser's command line while it starts, which another user of
the same computer can read in the process list; it is good once and for a
minute, but on a computer other people log in to, start with `--no-open` and
paste the pairing code instead (the code is never on a command line). It
also prints a random pairing code for another browser on this computer;
paste that code into its page. With `--listen` or `--name` it prints none:
other machines reach that console, which pairs devices by invitation and
this computer only by the launch ticket (Other devices, above). The code is never put in a URL or session log.
Keep it in the terminal rather than sharing it. The page that paired receives
a token made for this run, never the code, and keeps it in the browser's local
storage for the console's origin, which a page of another port or name cannot
read; it sends the token itself, in its requests' `Authorization` header and
among the subprotocols of its socket, and the console takes it only from this
computer, until it stops. It is no cookie (ADR 30, amended 2026-10-19):
browsers send a loopback cookie to every port on that address, so a server on
another port of 127.0.0.1 that this browser visited, such as a task's dev
server, received it and could use this console as you. What stays possible is
script running on the console's own origin, which the console allows only from
itself (`script-src 'self'`), session content being shown as text. A browser
whose site data is cleared pairs again with the code or a launch ticket.
Without `--listen`, restarting the bridge creates a new code and session and
takes the port it had the last time when that port is free (kept in the
data directory as `console-port`), so what the console keeps in this browser,
the theme, thinking shown, folders folded, is still there; with `--listen`,
the port is yours and a device's cookie survives restarts.

The desk shows saved and open sessions, their repository and last activity,
recorded conversations, streamed text, tool arguments and results, guard
decisions, and model usage. Reads and searches in a row fold into one group.
Writes in a row fold the same way, into one Edited group whose header counts
distinct files, each write keeping its row with its outcome; a failed write
opens its row and the group. A line of narration the model writes between two
writes goes into the group, in order, behind its fold, since the group says
what the line was about; a longer reply, or the words before a command, stay
where they are and end the group. Commands in a row fold the same way, into
one run whose header says how many ran and for how long together, counts up
each second while one runs, says when one waits for your answer, and counts
those that failed; a failed or refused command opens its row and the run. A
read, a command, a mark or a reply of more than a line ends the other groups,
so the transcript keeps its order. The model's marks on its plan join one
line in a row ("Steps 1, 2 of 5 marked done"), their notes behind its fold.
All of these sit inside their stretch's **Activity** row. A read-style wrapper
that runs a shell command keeps the guard's recorded, redacted command in its
call row without changing the read group into a run of commands.
The model's thinking is hidden, as in line mode without `--show-thinking`, unless
Settings › This browser › The model's thinking is **Shown** (kept in this
browser); shown, a reply that only thinks and calls tools puts its thinking
in the group or run its calls join, between the calls, under the thought's
first line. It reads a fixed log prefix in pages
before applying live events, deduplicating durable sequence numbers. Reloading
the page reads that prefix again. The figures include usage from the recorded
replies in that history, just as they do for replies delivered live; nested
shell decisions inside read-style wrappers do not interrupt replay. Browser
reload retains pairing through the session the page keeps (a device's
through its cookie), and the address keeps the task, so the same task opens
again.

A connection that drops comes back by itself. The banner over the page says
it is disconnected and counts down to the next try: a second, then two, four
and so on up to thirty seconds, and no sooner than every five while the
daemon is not running, which the banner says. **Reconnect now** does not
wait, and neither does the page when it is shown again or the network comes
back; a connection that looks live then is asked to answer within ten
seconds, since after a sleep a socket can look open with nobody at the other
end. A page that was never live shows the same on its connection card.
Coming back reads the desk and the open task again from the log, as a first
connection does. Nothing that was on its way when the connection dropped is
sent again: a request waiting then fails and says so, and the reply box
keeps its draft. Project notes being edited and a worktree review's comments
not yet sent are lost, as on a reload. A browser the console no longer takes
goes to pairing and stops trying: the console closes a revoked device's
socket saying so, and a socket refused before it opened is followed by `GET
/paired`, which says whether the console takes this browser; a stopped
console, or the 5xx a proxy in front of one answers, is tried again.
A page that comes back to a daemon of another version than the one it first
connected to (nodwyn upgraded, as a package update does on an always-on
computer) still runs the console it loaded: a banner says nodwyn was
restarted as that version and offers **Reload**. The page never reloads by
itself, since the reply drafts and the New task message are only in this
tab's memory and a reload loses them; they are not handed over through the
browser's storage (ADR 30, amended 2026-10-17). A reconnect to the same
version shows no banner.
Untrusted text is rendered as literal text, never HTML or executable Markdown.
Quotes and lists nest at most eight deep; deeper lines show as text. A record
the console cannot draw shows a line saying so in its place, and the rest of
the conversation draws, so no single reply can close a task to the console.

Create a session with an existing absolute repository directory, resume a saved
session, and send messages from the composer. Abort cancels the current turn or
pending prompt. Close ends the session and preserves its transcript; it is disabled
while known busy, but another client can start work concurrently, so closing can
still interrupt work. Drafts remain separately in memory for each session in this
tab and disappear on page reload. A failed reply may follow successful delivery:
inspect the transcript before sending again. No operation is automatically retried.

`--read-only` retains the original view-only mode. The server filters advertised
methods and enforces this restriction independently of the browser controls.
With `--listen`, another device pairs with an invitation (`nodwyn devices
invite`) and reads tasks too; a passkey is not offered there, and another
nodwyn cannot link to a read-only console.
The interactive mode includes a pending-prompt panel with reasons, literal
arguments, egress scope, and the existing write diff (additions/deletions colored
without changing the diff algorithm). Allow once and Deny answer only that live
prompt; a keyed request with an exact binding proposal also offers to save the
binding. No grant overrides a denial. Under the
composer, **Don't ask: approve writes and commands** answers every ordinary
write and command in that task without asking (and a worktree task's git-land), and the question waiting when
it is checked, until it is unchecked or the task closes; security and
protected-path questions still ask (a command that changes a protected
file is not one: it is answered), the conversation says when it was switched
and each call it approved says so. It is the daemon's, not Scheme's
(`session.approve_all`, [protocol](protocol.md)), it is never saved, so a
resumed task starts asking again. This computer turns it on, and so does a
device signed in with your passkey. An invited device sees the switch only while
it is on, and can turn it off (the daemon refuses to turn it on for one), so a
task skipping its questions can be stopped from a phone without aborting it. The
switch is shown only while Settings › General › Approvals offers it (**Don't ask in tasks**, `approval.dont_ask`, off by
default), or while it is still on; offering it shows a red warning in place
of the hint, and taking the offer away turns the switch off in every open
task (ADR 17, amended 2026-10-05). The daemon sends
derived scope labels in optional prompt metadata and validates the actual pending
prompt again when an answer arrives. An older daemon without this metadata gets
only one-time browser buttons.

When an unbound call has a core-approved exact binding proposal, the panel shows
its credential class, host, method and injection position. Saving that row uses
the separate binding method, persists beyond the session, and permits the pending
call. That prompt-bound operation cannot substitute row fields. The separate policy-file
editor below proposes explicit file changes for another review. Resume never reinstates session/turn grants from their audit history.
Scheme evaluation remains unavailable from the browser.

Credential prompts use a password field and the existing shared keychain path.
Input is cleared on submit, session switch, refresh, or disconnect; it is never
saved as a draft or included in the transcript. JavaScript strings cannot be
reliably wiped from browser memory; the UI does not claim a secure memory arena.
Budget checkpoints show usage, what the turn has cost so far when that is
known, and unchanged hard ceilings, with continue, stop, and explicit absolute
soft-limit choices. More budget grants no tool authority.

Read-only mode displays the pending prompt but exposes no reply controls and
rejects replies at the server. Pending state is restored from the daemon on
reconnect; stale/replayed answers are rejected by core. Resolution in another
client clears the panel. Browser replies retain the Unix peer identity of the
bridge in audit receipts; individual tabs are not separate security principals.

The bridge gives each relayed call 30 seconds. The daemon answers one request
at a time on a connection, so the calls that may take longer, a model's
**Test** (a minute) and an MCP image's pull (thirty minutes), go over a
connection of their own with a little more time than the daemon gives them,
and the console's other requests, an abort or an answer, are not held up
behind them.

Closing a browser tab or stopping `nodwyn ui` does not close sessions in the separately running daemon. Stopping the daemon still closes its
sessions normally. The session list's titles and history metadata are snapshots, read
again when this console starts, resumes or closes a task, or another client opens one;
reload the page to update them at other times. Open/running/needs-answer state updates live across the daemon's
sessions, including sessions opened by another client. These updates do not
reload the selected conversation, replace an inspector or discard a draft.

The session view buttons open fixed snapshots:

- **Plan record** shows the latest user message's recorded gate outcome, score and plan,
  and the steps the model marked since (`plan.step`), in order.
  A newer message without a recorded outcome never inherits an older plan.
- **Budget** separates current configured soft/hard limits from the latest turn's
  recorded checkpoints. Checkpoint usage is not live remaining allowance.
- **Log** filters durable records by kind prefix and shows the last 1–1000 matches.
- **Policy** shows the last validated bindings, current command/write prefixes and
  turn approval. It does not restore authority from recorded receipts. Separate
  buttons open the guarded policy-file editor.
- **Tools** shows the model's current tool catalog and input schemas.

Every inspector names its log watermark. Live transcript events keep arriving but
an open inspector stays fixed until Refresh view reloads history and metadata.
Current session metadata is sampled separately from the log prefix. Saved sessions
retain plan/log views; current limits, policy and tools require an open session.
Pending prompts take priority over inspector navigation. Read-only mode has the
same snapshot inspectors. It retains its server-side mutation restrictions.

Without `--listen` the bridge binds only `127.0.0.1`, on the port it had the last time when free, else a new one; with it,
the address you give, for paired devices (above). Every request checks its
exact Host; pairing and WebSocket upgrades also require the exact browser
origin. Cross-site fetches and framing are refused. There is no general TCP
RPC transport: the daemon's Unix socket remains private, and kernel peer
identity still identifies the bridge process.

Implementation is deliberately small: embedded HTML/CSS/plain JavaScript,
`internal/frontend/web` for the HTTP/WebSocket boundary, and the existing RPC
client for session data. There is no JavaScript build system, second history store or policy evaluator.
`app.js` is the entry point (pairing, router, shell); `connection.js` is a
connection to the bridge, one per host; `desk.js` holds what every page reads
(tasks, what needs you), one per host; `hosts.js` the hosts and their page; `sidebar.js`, `home.js`, `task.js`, `transcript.js` and `pages.js`
draw the views; `task.js` keeps a task's conversation and applies its events, and the rest of the task view is in modules whose methods it mixes into `TaskView` (a name two of them define stops the console loading): `taskhead.js` the heading and its actions, `taskcomposer.js` the reply box, drafts, sending and the model picker, `taskaside.js` the side panel and its tabs, `taskchanges.js` Changes and kept versions, `taskstats.js` the monitor, This turn and Totals, `taskplan.js` the pinned plan, `taskreview.js` the worktree review `taskdocument.js` a task's documents and `taskinspect.js` the inspectors under Details; `prompts.js` renders review choices; `notices.js` offers notices beside the first of them; `setup.js` the keychain
forms; `modelpicker.js` the model and effort picker of the New task window, a conversation and Settings; `models.js` Settings › Models, whose provider and model forms the first run draws too; `credentials.js` Connections › Credentials; `attach.js` attachments; `dropdown.js` the list every select opens, drawn in the console's colours instead of the system's white popup (the select keeps its value and events; a pointer at rest where the list opens does not take a row from the keyboard, only one that moves does; a phone keeps the system's picker); `markdown.js` model replies;
`inspectors.js` fixed snapshots from the same redacted records; `policy.js`
policy drafts and review controls; `dom.js` the helpers that keep every string
text. A pinned WebSocket library avoids a
homegrown frame parser. `nodwyn licenses` prints the notices that travel with
the binary: the console's typefaces and the licence of every Go library linked
into it (`licenses/go-modules.txt`, written by `python3 scripts/licenses.py`
from `go list -deps` on each platform nodwyn is built for, and checked against
`go.mod` by a test).

## Several hosts in one window (ADR 54)

This computer's console shows the tasks of the other nodwyns it is linked
to beside its own: a laptop's window with an always-on server's tasks, say.
**Computers** (in the sidebar's places, on this computer or a device signed in
with your passkey) lists this computer and each linked host, with its state
(ready, connecting, not reachable, refused, keys locked), its address, the
name this computer has there and what it may do there.

**Add a computer** links this one to another nodwyn. On the other computer,
make an invitation (`nodwyn devices invite` in its terminal, or Settings ›
Keys & devices in its console); here, give the other console's address and
the invitation. The form chooses a local host name from the address and a
device name from this computer's host name with a random suffix; it chooses
another local name if that one is already linked. **Choose names (optional)**
offers both names for a person to supply instead. Both names start with a lower-case
letter or digit and contain at most 32 lower-case letters, digits, dots,
underscores or dashes. If the device name is already paired on the other host,
choose another or revoke the old device there, then retry the invitation.
This computer's daemon pairs
with the other console as a device, and keeps the device's token in this
computer's keychain, bound to the host's name: linking needs the keychain
open, and the form offers to unlock or create it first. The token never
reaches the page or a file in clear, and a changed address in `hosts.toml`
(where each link's name, address and name there are kept, in the config
directory) is sent no token.

An owner invitation from `nodwyn devices invite` or a passkey-confirmed
browser grants **Owner access**: task models, judges, helpers and limits,
schedules, unlocking keys, and ordinary settings. This requires https or
loopback, independently of whether that address can use browser passkeys.
The terminal offers `nodwyn devices invite --tasks-only` for restricted access;
plain invitations from browsers remain restricted.

A **Tasks only** link can be authorised without relinking. Its Settings offers
**Authorise on HOST**, opening the destination's Settings > Keys & devices.
**Authorise owner access** there confirms the choice and calls
`devices.authorise {name}`, requiring the person's passkey touch. The local
console's token and other links cannot call it. Alternatively,
`nodwyn devices authorise NAME` runs on the destination's terminal. Both keep
the existing token and pairing date. A changed grant closes the socket with
1012; the page reconnects, refreshes its desk and offers the new capabilities.
Terminal ownership is recorded as `owner` on the device and `owner:terminal`
in the daemon actor; passkey authorisation remains tied to that key.

Sensitive setup (folders, MCP servers, credentials, keychain, devices, policy,
judge tuning, starting at login and trust) stays in the destination's own
console, with its existing passkey checks. The link never holds a touch.
**Open its console** opens that host's browser view. Its Keys & devices and
`nodwyn devices`
say the device is another nodwyn, and revoking it there ends the link here:
the host shows as refused, and **Unlink** forgets it. **Unlink** asks first,
asks the host to forget this computer, and forgets the token, its binding
rows and its line; a host that could not be told says so, and is revoked
there by hand.

With a linked host, the sidebar groups tasks under each host's name and
state, below one **Needs you** for every host, each task there naming its
host. A host's heading folds its folders away, keeping its state in view
(this browser remembers which hosts are open: a host starts folded, unlike a
folder). Home's **Runs on** chooses the host a new task starts on, and the next
task starts on the one chosen last (`newtask.last`): the folders,
the model (from that host's list, when it lets this computer choose) and the
options follow it, and Enter starts it there. The lists below Home's
composer are every host's, each card naming its host. A linked host's task
is at `#/host/NAME/task/ID`, names its host in its heading, and is answered,
searched and given files there; a notice of one opens it there. With no
link, the window is as it was.

The page keeps one origin: a linked host's socket is `/socket?host=NAME` on
this computer's console, which this computer's daemon relays to that host's
console, and a file for a linked host's task is `POST /attach?host=NAME`.
Every request for a linked host passes this computer's daemon, so the window
shows a host only while it runs. Connections, Workspaces and Schedules stay
this computer's.

**A linked host's Settings** are at `#/host/NAME/settings` (each host's
card on Computers has **Settings**, and Settings has a chip for each host when
there is a link): its General, Models and Judge tabs, read from that host and
saved there over its socket, named as that host's. The limits, the
default model and the models of its list change from here; its default
judge is chosen among the host's own, as its default model is; its
approvals (Writing files, Running commands, Don't ask) are chosen from
here too, and a choice that lets a task do more unasked asks for a second
click first (the check is this window's, to stop a misclick, not a stolen
link's). The policy, who may ask the judge and its
timeout are shown and cannot be chosen, and its providers have no control,
since those decide where a task's content goes and wait for a touch of your
passkey that a link cannot give. They change only
when the link makes your choices there and the host lets it: a host whose
console was started with `nodwyn ui --no-link-settings` (or `nodwyn app
--no-link-settings`) refuses every link its settings. Otherwise the page
says why (this computer only answers there, or the host refuses its links
the settings), shows no control, and offers the host's own console. What
waits in the save bar is cleared when another host's settings are shown.
Its keychain, credentials and devices are changed in its own console, and
This browser is this computer's.

## Verification and remaining U3 work

Tests cover pairing, missing/wrong credentials, origin/Host rejection, read-only
method enforcement, filtered capability discovery, browser lifecycle/message
operations, durable history after resume, live daemon events and session survival
after browser detach.
Browser checks use isolated synthetic sessions and local fake services, covering
literal HTML-like text, paging, refresh, collapsed thinking/tool details, reload,
disconnect notices and narrow layouts. These are acceptance fixtures, not claims
of production usage.

Browser acceptance also covers creation, message errors, independent drafts,
close/resume, and aborting a pending confirmation without executing its operation.
Prompt tests also cover attributed one-time approval/denial, stale and forged
answers, canary credential isolation, and checkpoint hard ceilings. Browser checks
exercise pending snapshots, cross-client resolution, masked input clearing,
read-only prompt display, and valid/invalid checkpoint choices.
Scope tests additionally cover temporary grant lifetime, protected/security
confirmations, exact persistent binding and host injection, forged destinations,
and clean authority after resume.
Inspector browser checks cover paged log filters, older-plan exclusion, fixed
snapshot refresh, current/saved session distinctions and prompt priority.
The policy editor completes the current U3 scope. Its target is the shared
`bindings.toml`. Reads and writes use fixed host
primitives through the interpreter and guard, with no arbitrary path or browser
Scheme evaluation. The editor is unavailable through read-only bridges. Its
buttons are the console's own (`.btn`), and **Reload file and discard edits**
asks (**Discard edits** / **Keep editing**) when the draft differs from the
file, so one slip does not lose it.

**Review and save** shows the conversation, where that confirmation is asked,
and once it is answered the editor comes back with its draft and says whether
the policy was saved.

Each save validates TOML and requires a one-time diff confirmation. Session/turn
approvals cannot waive it. A revision comparison under the shared policy lock
rejects stale edits; a new read and review are required. Publication is atomic
and mode 0600. Cooperative writers use the sibling `.lock`; an unrelated editor
can still ignore that advisory lock. Files are capped at 64 KiB, final symlinks
and non-regular files are refused, and repository approval paths cannot escape
through parent symlinks. Recognized secrets are refused instead of round-tripping
redacted text as editable policy.

Bindings apply before the next egress operation. Repository approval-file changes
need a fresh `nodwyn trust` review before new or resumed sessions load them;
existing sessions retain their current grants.
Global `config.toml` settings and transient grants are not edited by this view.
Drafts stay only in the selected tab/session and clear on switching, refresh or
disconnect. After answering a prompt, reopen Policy to see the result. Successful
saves require reloading before another edit; failures retain the draft. A failed
connection never retries a save automatically.

Tests cover per-save confirmation, denial/cancellation, stale revisions,
caller-supplied paths/actors, environment-name hijacking, model-origin rejection,
known-secret containment, bounded reads and filesystem escape checks. Browser
acceptance covers creation, persistence, validation errors, stale saves and draft
retention after a failed write.
Cross-session notifications and runs are described below.
Optional general TCP transport remains separate roadmap work.


## Cross-session attention (U4)

The sidebar marks every open session needing a confirmation, credential reply or
budget answer. Select that session to review its normal pending-prompt panel.
The lightweight `session.watch` feed contains only IDs, state flags and revisions;
it does not subscribe the browser to other sessions' transcripts or prompt text.
Late snapshots cannot replace a newer state. Closed/resolved sessions clear their
attention indicator, and disconnect clears the live-state claim. Home's Needs you
list offers **Allow once** beside **Review** only for a plain command or write;
a security confirmation or a send to another host offers **Review** alone, since
its reasons, destination and diff are on the task's card. On a phone, where
the sidebar is a drawer, the topbar's "N needs you" pill is a link: to the
task when one waits, to Home when several do.

Notifications are optional. The first time a task waits, its card and Home's
**Needs you** offer them: **Tell me when a task needs me** asks the browser and
turns them on, **No thanks** leaves them off, and either ends the offer in this
browser. A browser that blocks or lacks notifications, and the app window,
are not asked. In Settings › This browser › Notifications,
**Turn on** asks this browser for permission; the choice is
kept in this browser (`nodwyn-notify` in local storage), so it holds across
reloads, and counts only while the browser still allows them: a permission
taken back turns them off, and nodwyn never asks for it again unprompted. In
the app window the system's notifications are used instead, with no browser
permission to grant, and are on until turned off. When the page
is hidden, a new needs-answer transition can produce a generic notification.
It never includes task text, prompt arguments, diffs, credential classes or
values. Clicking it opens the corresponding session for review. Where the
console's service worker is registered (a secure page; ADR 52) the notice is
shown through it, which is the only way a phone shows one: it carries the
task's id as data it never shows, and a click on it brings an open console to
the task, or opens the console there. On an iPhone's Safari, which shows
notifications only to an app on the Home Screen, Settings says to add nodwyn
there first. Resolution
closes the notification where supported; reconnect snapshots do not re-notify old
prompts. Blocked or unsupported browser notifications leave sidebar attention
available. Browser/OS notification delivery still depends on their permission
and focus settings.

**While nodwyn is closed** (ADR 52, amended 2026-12-21), a paired device over
https is told by the daemon itself, through the push service of its browser:
Apple's, Google's, Mozilla's or Microsoft's, and no other address. Turning
notifications on there subscribes it, for questions and for a scheduled run
that locked keys hold back; **While nodwyn is closed** › **Also when one
finishes** adds tasks that finished by themselves. The words are fixed and in
the service worker; the message, encrypted for that browser, says only which
kind and which task to open. It works while the keychain is locked. Nobody is
told of a task that a window shows, on any device, nor on a device that has
nodwyn open in front of the person: the page says so with `session.showing`
whenever it is hidden, shown or changes page. A question is told once. A
notice is taken back when nodwyn is next open and in front there and the task
no longer waits; one answered elsewhere stays on a closed phone until then.
A browser that had notices on before is not subscribed until **Turn on** beside
While nodwyn is closed is chosen. The subscription is kept with the device in
`devices.toml` and ends when it is turned off, when the device is revoked, or
when the push service says it is gone. The key that signs the messages is
`push-key.pem` beside it; deleted, it is made again, and each browser
subscribes again when nodwyn is next opened in it. A notice that could not be
sent is said on the daemon's standard error. This computer's own page is
offered none of this: the daemon's desktop notices (Settings › General ›
While you're away) are for it.

RPC/WebSocket tests cover content-free snapshots and live transitions. Browser
acceptance verifies another session's prompt and resolution without disturbing a
draft, and notification mocks verify opt-in, generic text, revision ordering,
deduplication and reconnect behavior. Native OS notification delivery was not
exercised by those mocks.

## Runs (U4)

Every task Home starts is a chat (ADR 35). A request that takes long is a
message like any other: the turn goes on until the model answers or a hard
limit stops it, and asks you only what Settings › General › Approvals leaves to you.

**Run unattended**, in New task's **Options** and in the reply box of an open, idle
task, has the task go on by itself: turn after turn until the model says the work is
done or a turn changes nothing, with every question answered no (or ordinary ones yes,
while the task's Don't ask is on). It is one box for one message, never kept. Your message
is shown once, however many turns work on it, and the conversation says that the run
started, why each turn was followed by another, and how it ended. Then the task is a chat
again, and asks you. A device that only answers is not shown it, and neither is a task
on a linked host ([runs](runs.md)).

`nodwyn run` carries a task to its end with no conversation, for scripts
and benchmarks ([runs](runs.md)). The console shows such a run like any
task: its status says "Run" or "Unattended run" (and "judged" when the judge
answers its confirms) with the turn count, the sidebar shows the turns and
the time left when those limits are set, and the plan panel shows each turn's
progress. Home says "no limit" for a run's unset turn or time limit; neither
the task heading nor the sidebar gives an unset turn maximum or says an
unset deadline expired. A supervised
run's checkpoint arrives as an ordinary prompt. **Stop** aborts the session
and with it the run; a message afterwards goes on with the task as a chat.
The transcript says when an unattended run went on or stopped by itself,
and which confirms the judge allowed or refused.

Workspace paths and task roots resolve symlinks for identity, including macOS's
`/tmp` and `/var` aliases. An existing alias does not become a second project;
mounts and MCP workspace choices follow the same identity. See
[the security reference](security.md) for notes and conflicting legacy entries.

## Conversation search (ADR 51)

The sidebar's search box (**Search conversations for "…"**, or Enter) and a
task's **Search** (in its menu) open `#/search/ID?q=WORDS&scope=project`; the
scope is `project` (this task and the project's earlier ones, the default),
`conversation` (this task only) or `earlier` (the others only). `project` is
two calls of the read-only `conversation.search`, this task's results first;
the others are one. It sends the anchor task ID, not a project path. The daemon derives the project from that
log and uses the existing `.mem` word index and turn ranking. Human search
is independent of the model’s earlier-tasks switch, as the memory CLI is:
paired devices and read-only bridges may read these same logs. Nothing resumes
a task or changes its permissions. Results include archived tasks and worktrees
of the recorded project, excluding the anchor in earlier scope.

Twenty best matching events per call are grouped by task and turn. A match
says what it is in words (**Your message**, **A reply**, **File read:
evidence.txt**, **Command: …**, **The plan**, an attachment's name) with its
time, built from the event's kind and heading, which stays as the tooltip; a
turn is headed by the time of its first match and how it ended, not its
sequence numbers; the query's words are marked in the snippets. The times and
up to three snippets are text nodes (the marks too). A long line retains the matched words,
and redaction precedes clipping. Missing source reads mark the result incomplete.
The form survives desk updates, supports empty/error states and Retry, and
resubmitting a query refreshes it. Query and scope survive reload and Back in
the URL.

A match links to `#/history/ID/SEQ`, retaining its search URL for Back.
`log.context` selects the containing indexed turn and run and returns at most
81 nearby records. The separate historical Transcript opens the match’s folds
and highlights its rendered node, including a result nested in an earlier call.
Unsupported presentation falls back to the redacted record. Earlier/later loads
use `log.read`, at most 500 records, within the fixed turn/run boundaries.
No latest-run catch-up, model change, approval application or subscription occurs.
Open task returns to the ordinary current conversation; an open task parked by
search keeps its live subscription and draft. Leaving either search or context
invalidates pending replies. Failed reads can be retried without replacing a
newer view. The `conversation-search` browser check exercises these actions,
project/worktree/archived isolation, literal untrusted snippets, reload, failure
and stale-response paths, and desktop/phone layouts.

This slice adds keyword search and focused history. A History panel listing
all cards, and search settings with semantic ranking, remain unbuilt: Settings
has no search section.
