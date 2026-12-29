# Clients: what each front-end does

nodwyn has four ways in, over one core:

- **The console**: the browser view, also shown by `nodwyn app` and
  `nodwyn ui` (`internal/frontend/web`, [browser.md](browser.md),
  [app.md](app.md)). It always talks to a daemon, through the bridge in
  `internal/frontend/web/server.go`.
- **Line mode**: `nodwyn` or `nodwyn chat` (`internal/frontend/plain`), the
  scriptable client. It talks to the daemon on the default socket, or one
  it starts in its own process when none answers, as `nodwyn app` does (ADR 30,
  amended 2026-10-17); its operations are calls in `daemon.go`, and
  "Line mode and the daemon" below says what became of its per-run flags.
- **The iPhone app**: `ios/` (ADR 64), a SwiftUI client of the console's
  bridge, built and signed by whoever installs it. It has its own section
  below rather than a column in every table: it does a part of what the
  console does, on the console's methods.
- **The CLI**: the other subcommands in `cmd/nodwyn/cli.go` (`sessions`,
  `replay`, `versions`, `undo`, `credential`, `keychain`, `mcp`, `trust`,
  `devices`, `startup`, `run`, `eval`, `repl`).

This page records what each one can do as of 2026-10-17 (the judge choice,
ADR 47, a task's helpers, ADR 27, a task's own limits, ADR 49 amended
2026-10-27,
retrieval, ADR 50, line mode on the daemon, the console as a phone's
app, ADR 52, devices that pair by invitation and sign in with a passkey,
ADR 30 amended 2026-10-17 twice, workflows, ADR 53, and several hosts in one
window, ADR 54, included; the terminal UI was removed on 2026-12-19, ADR 67, and
the workflows that watched a source and their outbox the same day, ADR 53), so work on a client starts from it instead of a
fresh survey of the code. It does not
replace the per-client docs. A change that gives one client something
updates its row here in the same commit, and a gap is either **not built**,
saying where that is recorded, or **deliberate**, saying why.

Windows is planned through WSL 2 using the Linux host and a Windows browser;
that flow is not yet verified. The [Windows guide](windows.md) records its
limits and acceptance gate; the tables do not claim native Windows support.

In the tables, **yes** means built and tested. **—** means absent: the
notes say whether that is deliberate or simply not built. **read** means
it can see the thing but not change it.

## Tasks and sessions

| | Console | Line mode | CLI |
|---|---|---|---|
| Start a task in a folder | yes, Home's ask bar | yes, `--repo` | — |
| Start in a git worktree (ADR 34) | yes, the default for a git workspace | not built (ADR 34) | `nodwyn run`: not built |
| The worktree's branch shown | yes, the header and sidebar | — | — |
| Resume a stored session | yes, the sidebar | yes, `--resume` | — |
| Switch between open tasks | yes, the sidebar; several open at once | one session | — |
| Tasks needing an answer, across tasks | yes, Home (`attention.list`) | — | — |
| Spend across tasks: today and the last seven days, by the browser's clock (`spend.read`) | yes, Home's **Spend**, a line per host | — | not built |
| Keyboard: a new task (⌘N), the next task (⌥⌘↓), the next that needs you (⌥⇧⌘↓), Stop (⌘.), the message box (⌘/) | yes; Ctrl and Alt away from a Mac | Ctrl-C stops a turn | — |
| Several hosts in one window (ADR 54): the tasks of this computer and of the nodwyns it is linked to, grouped by host (a host's heading folds its folders, and a host starts folded), Needs you across them, **Runs on** for a new task, a linked host's tasks opened, answered and given files | yes, this computer's console (`/socket?host=`, `/attach?host=`); what a linked host lets its link do, its settings in Settings (`#/host/NAME/settings`) when the link has owner access and the host was not started with `--no-link-settings` (General, and Models, where the link adds, changes and removes models among the host's providers, not the providers), and the rest of its setup in its own console | not built: this computer's tasks | — |
| Told when a task needs an answer while looking elsewhere | yes, offered once beside the first task that waits, and under Settings › This browser › Notifications; on a phone through the console's service worker (ADR 52); on a paired device over https also while nodwyn is closed, by Web Push, once turned on there (ADR 52, amended 2026-12-21); deliberate gap on this computer's own console, which is no paired device: with no window open, the daemon's desktop notices (Settings › General › While you're away, ADR 53 §11) | — | — |
| Told when a task finished by itself, while nodwyn is closed | a paired device over https, Settings › This browser › While nodwyn is closed › **Also when one finishes** (ADR 52, amended 2026-12-21) | — | — |
| Connected and execution daemon identity | Console header: daemon-supplied account@host for the connection and selected linked route | — | — |
| Application shortcut icon | yes, the macOS bundle, which the native window also carries; the `scripts/install-desktop.py` Linux launcher uses the console mark | — | — |
| Installed on a phone's Home Screen (ADR 52) | yes, over https: the console is a web app; the iPhone app is native (ADR 64, below) | — | — |
| Create and manage schedules (ADR 49) | yes, Home’s **Options › Schedule…** and a task’s **Schedule…** (in its **⋯** menu): set times on chosen weekdays, an interval within hours of the day, monthly dates or weekday, once, a first minute and a last day; the daemon's sentence, next times and zone name; Home’s cards pause and run now; a device signed in with a passkey creates and changes them, and other paired devices can pause or run now | not built | not built |
| A schedule's recent runs: when, how each ended or why it was skipped, cost (`history` in `schedule.read`, ADR 49 amended 2026-10-17) | yes, **Recent runs** in a task's **Schedule…** | — | `replay` shows the records |
| Every schedule in one place, with today's runs and spend and a daily spend limit (ADR 53, slices 2 and 6): pause, resume or run now | yes, the **Schedules** page; **New schedule** opens Home's Schedule dialog or prompts for a folder | — | `nodwyn schedules`, `nodwyn schedules pause\|resume\|run REF` |
| A schedule's run type: a message or a Scheme program (ADR 53 amended 2026-11-11) | yes, **Run type** in the schedule dialog; Scheme syntax highlighting, validation on save, recorded source/output/result; Run now | — | read and act through `nodwyn schedules`; deliberate gap: no editor |
| Name a task | yes (`session.rename`); a task nobody named shows the title the model wrote from its first message (ADR 39, amended 2026-10-23) | — | `nodwyn sessions` lists first messages |
| Archive, delete (ADR 39) | yes; delete on this computer, or on a device signed in with a passkey after a touch of it | — | — |
| Quit while a turn runs | the task goes on in an independently running daemon; closing `nodwyn app` (or Ctrl+Q in its Linux window) ends tasks its own process serves | aborts it | — |
| Come back after the connection drops | yes, by itself after a wait that grows to 30 s, at once when the page is shown again or the network returns; reloads the open task from its log and sends nothing again; a revoked device stops trying; back to an upgraded daemon (another version in `hello`), says so and offers Reload, keeping the reply drafts until the reader reloads | ends, saying it lost the daemon; not built: reconnecting | — |
| Close a task: its log released, a worktree with nothing unlanded removed (`session.close`) | yes, the task's **⋯** menu, Close | quitting closes a task it opened; one another client had open stays open | — |

## The conversation

| | Console | Line mode | CLI |
|---|---|---|---|
| Jump from a search match to bounded, read-only turn history (`log.context`) | yes; load earlier/later within that turn, or open the live task | replays whole | `memory recall` reads an event and the turn’s card |
| Open at the latest run; page back through collapsed earlier runs (ADR 49) | yes; earlier contents load on expansion | replays whole | `replay` reads whole |
| Send a message, abort a turn | yes | yes, including typed and pasted lines longer than 4096 characters | — |
| Correct, queue or interrupt a running response | Send or Enter corrects after pending tools, Interrupt stops and sends next, Queue waits, every queued message is listed until it starts, whichever client queued it (the daemon's `queue`) | — (line mode reads no line while a turn runs) | — |
| A turn another client or the schedule started | live | shown when line mode next reads a line, with its message | — |
| `/compact`, `/optimize` | yes | yes | — |
| Evaluate Scheme (`session.eval`) | deliberate gap: the console never offers it (protocol.md) | yes, `:eval` (recorded as `eval.req` and `eval.result`) | `nodwyn eval`, `nodwyn repl` |
| Thinking | inline, folded | `--show-thinking` | `--show-thinking replay` |
| Tool calls | grouped into one Activity row per stretch between replies | a card per call | — |
| A named focused context's reply (a sub-agent's answer) | folded as a note in the Activity row, streaming there too | printed as a reply | `replay` prints it |
| Retrieval calls said in words (`index-search` and where it searched, `recall` and its seq, `index-update`; ADR 50) | yes, folded as looks (`searched 3 times · recalled 1 event · updated the index`) | yes | `replay` |
| An index build or refresh (`index.update`) | a line under the call that made it | a line | `replay` |
| Usage per reply (tokens, cache share, cost) | yes; reported cache reads win, otherwise timing estimates show ≈ | yes; the same precedence | — |
| Rendered markdown | yes | — | — |
| Attach a file (ADR 22) | yes, the composer's paperclip (staged upload) | not built | — |
| An image's confirm | yes, inline | not built | — |

## Approvals and policy

| | Console | Line mode | CLI |
|---|---|---|---|
| Answer a confirm once, or save its exact binding | yes | yes | — |
| Save a binding (`session.binding.create`) | yes, on this computer | yes | `nodwyn credential` |
| Masked secret prompts | yes | yes | — |
| Don't ask (`session.approve_all`) | yes, when Settings offers it; a paired device sees it while on and turns it off | `--yolo` turns it on at start, when Settings offers it | `nodwyn run --yolo` answers a run's confirms itself |
| A task's own limits (`limits`, `session.limits.set`, ADR 49 amended 2026-10-27) | yes: the task panel's **Limits**, add, change and remove; a paired device adds or lowers only; a CLI run's absent time and turn limits show as "no limit" on Home, with no maximum or expiry in its heading and sidebar | yes: `--max-tool-calls`, `--budget-tokens`, `--budget-actions`, `--budget-wall`, `--budget-cost` for the task opened, or in place of the resumed task's | `nodwyn run`: the same flags, `--turn-wall` for each turn's time, besides the run's optional `--budget-wall` and `--max-turns` |
| A host a command in the work box reaches for the first time (ADR 65: `prompt.confirm` with `Prim` `network`) | yes: **Connect to HOST?**, answered **Allow for this project** (kept for its later tasks) or **Deny** (for this task); the iPhone app asks the same | yes, in the same words | `nodwyn run` refuses it unless the person is there to answer |
| A project's hosts: list and remove (ADR 65: `hosts.project.list`, `hosts.project.remove`) | yes: Workspaces, a folder's line of hosts, each with **Remove** (removing is this computer's setup) | not built | `nodwyn hosts --repo PATH [--remove HOST]` |
| The hosts every project's boxed commands reach without asking (`[box] hosts`, `box.hosts`, ADR 65 amended 2026-12-19) | yes: Settings › General › **Reach**, this computer's setup (a linked host's link may not change it, as it may not the policy); a refused host and the first connection to each host are lines in the transcript (`box.egress`) | not built; the same lines in the transcript | edit `config.toml` (`[box] hosts`) |
| The work box's mode, backend and image (`[box]`, ADR 65) | deliberate: no setting, the mode decides whether commands are boxed at all and stays a line written by hand | — | edit `config.toml` (`[box] mode`, `[box] backend` and `image`) |

## Models (ADR 40, ADR 41)

| | Console | Line mode | CLI |
|---|---|---|---|
| See the model and its efforts | yes, the picker | the banner names the model | — |
| Move the conversation to a configured model | yes | not built | — |
| Set up the first model | yes, Home's first screen | yes, in a terminal: the provider, its key and the model, saved with the console's methods; not a ChatGPT plan | `nodwyn run`: the daemon's, or an error saying what to add |
| Choose a model as a task opens | yes, New task's picker; the next task starts on the model, effort and judge chosen last, kept by the daemon (`newtask.last`, ADR 41, amended 2026-10-27) | `--model NAME`: a `[models.NAME]`, or a model on `[control]`'s server (with `--resume`, moves the task to it); `--url` is refused | `nodwyn run`: not built |
| A model on a server with no `[models.NAME]` entry (`server` + `model`) | not offered: the picker lists names | — | — |
| A choice while a turn runs is queued | yes | — | — |
| Choosing from a paired device | yes, signed in with a passkey; refused to one paired by a plain invitation (ADR 30, amended 2026-10-17) | — | — |
| Edit a model's labels (ADR 27, amended 2026-10-09) | yes, Settings › Models (on a linked host too: its models are added, changed and removed there, ADR 54); reaches open tasks | — | edit `config.toml` |
| Let a task's model hand work to other models (`delegates`) | yes, New task's Helpers fold, on this computer or a device signed in with a passkey; the helpers ticked last are the next task's; in a labelled folder every other model with the label, nothing ticked (ADR 71) | in a labelled folder, the models with the label | `nodwyn run`: the same |

## Changing a task while a turn runs

A task can be changed while a turn runs in four ways, set once here (the
checks that keep a turn, an attachment and a change from overlapping are one
function, `Session.busyWith`, in `internal/core/session.go`):

| Change | While a turn runs |
|---|---|
| Move to another model | queued, applied when the turn ends (ADR 40) |
| Send a message | refused, as a plain send always is while a turn runs; *correct* reaches the next main model request after outstanding calls or starts the next turn, a message sent as *queue* waits and runs when the turn ends, and one sent as *steer* stops the turn and runs next |
| Move to another judge, or none | refused: "choose its judge when this turn ends" |
| Attach a file | refused until the turn ends |
| A task's limits set | applies from the next turn |
| Don't ask | applies at once |

The model queues and the judge refuses on purpose, for now: the queue and
its "will apply when the turn ends" state were built for the model (ADR 40)
and no client shows one for the judge. Making the judge queue is a change in
every client's picker, not in the core's guard.

The session holds queued messages in arrival order. Corrections precede them and an explicit interrupt goes first. The daemon tells every client what is queued
(`queue` in `session.subscribe` and a `queue` event at each change), so a
client lists another's queued messages too. Stop discards them with the turn. A model chosen
while the turn ran is applied first, so a queued message runs on it. An
attachment or a model switch under way, no model chosen, and a task a run
drives refuse a queued or steering message as they refuse a plain one, and
an evaluation is never queued.

## The judge (ADR 46, ADR 47)

| | Console | Line mode | CLI |
|---|---|---|---|
| See the task's judge, and the judges set up | yes, the Judge select under New task's Options and in a conversation's picker: the judge the task has, the others to choose, or "None set up" | — | — |
| Choose a task's judge as it opens | yes, New task's Options | `[judge]`'s | `nodwyn run`: `[judge]`'s |
| Move a task to another judge, or none | yes, between turns | not built | — |
| Set a judge up: Jev's key, an OpenAI API key | Settings › Judge, in place | — | edit `config.toml`, `:eval (credential-register …)` |
| The default judge | Settings › Judge (Models links to it) | — | `[judge] server` |
| Choosing from a paired device | yes, signed in with a passkey; refused to one paired by a plain invitation (ADR 30, ADR 47, both amended 2026-10-17) | — | — |

## Memory (ADR 51)

| | Console | Line mode | CLI |
|---|---|---|---|
| The model sees what it found under each turn's card, and recalls a turn's message with the card and its events (`index-search`, `recall`) | yes, as any tool's result | yes | `nodwyn run`: yes |
| A person searches this conversation or earlier tasks | yes, the sidebar's search box (**Search conversations for "…"**) or a task's **Search**; task/turn groups, matches in words with the query marked, and links into recorded history | `:eval`, likewise | `nodwyn memory search`, `nodwyn memory recall`, whatever the switch |

## Files and changes

| | Console | Line mode | CLI |
|---|---|---|---|
| What a task changed (`worktree.diff`): in a worktree across its rebased ranges and pending edits, in the folder itself since its first message (ADR 65, amended 2026-12-21) | yes: the Changes tab lists the files, and Review shows them in the centre panel; Home names them of a finished task | — | `git diff` in the worktree |
| Line comments sent as one message (`worktree.review`) | yes, Review in the centre panel | — | — |
| Land a worktree task's work on its base (`git-land`, ADR 34 amended 2026-12-19) | Changes shows the final commit, target, verification per push destination, checkout and last validation. Review and Changes offer **Land on BASE**, which sends the message that has the model call `git-land` (it asks before it pushes); opening a pull request instead is not built | yes, by asking for it in words ("land it") in a worktree task it resumes | — (`nodwyn run` starts no worktree) |
| Kept versions of a file, restore (`versions.*`, `session.restore`) | yes, Changes | — | `nodwyn versions`, `nodwyn undo` |
| Undo a turn (`session.undo_turn`, ADR 65) | yes: **Undo this turn** under the message that began it, and **Undo the last turn** in Changes, in two steps, when the task is open and idle, in a git work tree or any other folder; then **Put the changes back** | not built | not built |
| Recorded write approvals, attachments list | yes, Changes | the conversation only | `replay` |
| A document the task read, wrote or was given, opened (`document.preview`, ADR 70) | yes, **Documents** under Changes: a PDF by page, a spreadsheet as a table, the rest as text | — | — |
| Project notes (`notes.read`, `session.notes.write`) | yes, Workspace | — | — |
| The repository index: what it holds, and forgetting it (`index.status`, `index.forget`; ADR 50) | yes, Workspaces (a folder's line and **Forget the index**) and a task's Workspace tab | — | delete `projects/<key>/index` in the data directory |

## The model's terminal (ADR 48)

The terminal tools are the model's (`term-open` and five more), in every
session since 2026-12-19 (ADR 48, amended), so every client that runs a
session has them; none of the clients shows a terminal.

| | Console | Line mode | CLI |
|---|---|---|---|
| Turn it on | nothing to do: every session has it | same | same; `nodwyn run` too |
| The opening prompt | with the box off only; in the work box (ADR 65) a terminal opens without one | same | `nodwyn run` follows its flags |
| The model's calls and the screens it read | as tool calls and results, like any tool | same | `replay` |
| A live view of the terminal for the person | not built | — | — |

## Inspection

The console's **Details** (Workspace tab) and line mode's commands read the
same log.

| | Console | Line mode | CLI |
|---|---|---|---|
| Log records filtered by kind | Details › Log (latest run and inherited setup; earlier runs expand in Conversation) | `:log [n]` | `replay` |
| Plan record, step marks | pinned under the conversation (the step being worked on spins), Details › Plan record | — | — |
| Indexed whole-task totals and turn/run counts (`session.totals`, ADR 49) | yes, Details › Totals and the files changed, including closed tasks | — | — |
| Budget, spend, and an older log's budget checkpoints | Details › This turn, Totals and Budget | — | `replay` shows the records |
| Live gauges (spend, time, context, cache hit, 90% warnings) | yes, the summary at the top of the side panel; session totals from `session.totals` | — | — |
| Tools offered, with schemas | Details › Tools | `:tools` | — |
| Bindings and approvals in effect | Details › Policy | `:allow` | — |
| A transcript replayed from the log | — (the conversation is it) | — | `nodwyn replay` |

## Setup and the computer (ADR 30)

All deliberate gaps outside the console. They are forms over `config.toml`,
the keychain and the config directory, and the CLI covers what a terminal
needs. The console's column is this computer's, and that of a device signed
in with the person's passkey after a touch of it (ADR 30, amended
2026-10-17); a device paired by a plain invitation has none of it. Another
nodwyn linked here with owner access has the first row for a host's
limits, models and default model, with no touch (its approvals, loosening ones after a second click in the window, and its default judge, chosen among the host's own; not its policy, the judge's tuning or providers, which wait for a touch), unless this computer's console was started with
`--no-link-settings` (ADR 54, amended 2026-10-23), and none of the rest.

| | Console | Line mode | CLI |
|---|---|---|---|
| Providers, models, efforts, judges, limits, timeouts | Settings: Models, Judge, and General (limits, timeouts and the context window under Advanced); one Save bar for the settings; a linked host's, at `#/host/NAME/settings`, when it lets the link change them (General, its approvals and Google Docs uploads after a second click when they loosen, Models and the default judge on Judge: add, change and remove a model among the host's providers, never a provider) | — | edit `config.toml` |
| MCP servers, remote, boxed or contained (ADR 23, amended 2026-12-19): add, inspect, approve; pull a contained one's image | Connections › Tools ("In a box, on this computer" adds a boxed one by its program) | — | `nodwyn mcp` (lists all three; pulls a contained image); add or edit in `mcp.toml` |
| The task's web browser: the sites it may reach (`browser.sites`, ADR 62 amended 2026-12-19; with the work box, also the project's hosts and the box's own `localhost`, ADR 65) | yes: Settings › General › **Reach** (not a linked host's link, as for the policy); a task's transcript shows each request a page made that was refused (`browser.egress`) | not built; refused page requests are lines in the transcript | edit `config.toml` (`[browser] sites`) |
| Credentials: add, replace, allow a host, take a host back, remove; OAuth2 sign-in | Connections › Credentials (a ChatGPT plan is connected on its provider, Settings › Models); a sign-in whose browser is on another computer finishes from the address it ended on, pasted into the card (`credentials.authorize.finish`, ADR 24 amended 2026-10-17) | — | `nodwyn credential` (taking a host back is an edit of `bindings.toml`) |
| Keychain: create, unlock, passphrase | Settings › Keys & devices, beside a provider form that needs it, and on Home when one is locked: this computer's whatever Runs on names, a linked host's once this computer's are open (ADR 54) | the same; under a script, only with `--keychain-tty`, which asks the controlling terminal | `nodwyn keychain` |
| Named workspaces and mounts | Workspaces | — | edit `workspaces.toml` |
| Label a folder, so only models with the label are asked there (ADR 71) | Workspaces, the folder's editor, which also labels the models ticked; Home and a task offer the matching models and show the label | tasks there obey it; none to set | edit `workspaces.toml` (`label = "local"`) and the models' `labels`; `nodwyn run` obeys it |
| Let the model search a folder's earlier tasks (ADR 50) | Workspaces, the folder's editor; a task's Workspace tab says which | — | edit `workspaces.toml` (`earlier_tasks = true`) |
| Project trust (ADR 45) | Workspaces › **Review…**: both files whole, **Trust this revision** and **Revoke trust**, on a device signed in with a passkey after a touch of it; deliberate gap on this computer's own console and on a device paired by invitation (this computer's sign-in was a cookie every loopback server was sent, and the grant stays the passkey's; ADR 45 amended 2026-10-17 and 2026-10-19) | — | `nodwyn trust` |
| Pair devices | yes: Settings › Keys & devices › **Invite a device** (a code and a link, good once for ten minutes); over https one from a device signed in with a passkey, after a touch, makes a passkey, which signs other browsers in with no invitation; deliberate gap on this computer's own console, whose invitation lets in a device that only answers (making the person stays the terminal's and the passkey's; ADR 30 amended 2026-10-19) | — | `nodwyn devices invite`, which makes the first passkey |
| List and revoke devices, remove a passkey | yes, on this computer or after a passkey touch, each after a confirm; another nodwyn linked here is said to be one | — | `nodwyn devices` (another nodwyn linked here says so), `nodwyn devices revoke NAME`; a passkey only in the console |
| Link to another nodwyn, authorise an existing link, and unlink (ADR 54: `host.link`, `host.unlink`) | **Computers**: **Add a computer** (its address and an invitation made there; names chosen automatically or supplied optionally), its state and what it may do there, **Settings** (that host's), **Open its console**, **Unlink** after a confirm; owner invitations from the terminal or a passkey-confirmed browser grant Owner access by default; Tasks only links offer **Authorise on HOST**, with **Authorise owner access** in the destination’s Keys & devices after confirmation and a passkey touch (`devices.authorise`), keeping the token and reconnecting automatically | — | `nodwyn devices authorise NAME` on the destination upgrades an existing link; `devices invite --tasks-only` restricts an invitation; linking and unlinking stay in the console |
| Start the daemon at login (`startup.read`, `startup.write`; ADR 53 §11) | Settings › General › While you're away, on this computer | — | `nodwyn startup`, `nodwyn startup on`, `nodwyn startup off` |
| The daemon's desktop notices (`notify.desktop`) | Settings › General › While you're away; the daemon shows them whichever client is in use, when no window of this computer watches | — | edit `config.toml` (`[notify] desktop = true`) |
| Home says when locked keys hold back a scheduled run (`held`) | yes, the Scheduled section and the card, unlocked from Home's callout | — | — |

## Runs (ADR 35)

| | Console | Line mode | CLI |
|---|---|---|---|
| Have a message worked on unattended (`session.run`, ADR 18) | **Run unattended** in New task's Options and in the reply box, on this computer or a device signed in with a passkey; not for a task on a linked host | not built | `nodwyn run --unattended`, a task of its own |
| Start, stop, resume a run with a deadline and a turn count | shows a run and **Stop** aborts it; starts none | — | `nodwyn run` |
| A run in sandbox mode, on a disposable machine whose every path but nodwyn's own and credential files is its tools' (`sandbox`, ADR 55) | shows it as the unattended run it is; starts none | — | `nodwyn run --sandbox container`, and again at `resume` |

## The iPhone app (ADR 64)

The app speaks to the bridge as the console does, so what it may do is what
the bridge grants the device it paired as; it offers a control only when
`hello` lists its method. As of 2026-12-19:

| | iPhone app |
|---|---|
| Pair | yes: an invitation (typed, or an invitation link pasted) and a name; a loopback console's pairing code in the simulator. Several consoles, one shown at a time |
| Sign in with a passkey: make one with an invitation, sign in with one already made, the touch before a setup change | yes, where the console names the app (`--apple-app`) and the app is built for its host (ADR 64 §7); otherwise it pairs as a device that answers |
| Home: Needs you (Review; Allow once for a plain command or write, as the console), start a task in a folder, in a worktree when offered, the model and effort, the judge and who answers commands when the bridge offers them, running and finished tasks | yes: the console's classifications, one waiting card per task (generic until `attention.list` supplies its first event), and five recently finished |
| Add a folder by its path (the console also browses for one: `folder.list` in a browser, the system's chooser in the app window) | by its path only, as the console otherwise: the next task starts there, which lists it; named as a workspace (`workspace.save`) when the bridge offers that (this computer's) |
| Tasks by folder, archived shown on request, rename, close, archive, delete | yes |
| A task's conversation as the console folds it; the latest run, then earlier runs one at a time | yes; it opens on the latest 30 entries, and **Show earlier messages** gives the ones before; the work box's connections (`box.egress`) as the console says them |
| Answer questions: confirm (once, save a binding), a key, a choice | yes, with the console's answers and parameters |
| Send, steer, queue, stop, resume a closed task | yes; every queued message is listed, whichever client queued it |
| Have a message worked on unattended (`session.run`, ADR 18) | yes, on a phone signed in with the passkey: a switch in New task, and one under the reply box while a message to an idle task is being written |
| Attach a file (ADR 22): photos from the library, files from Files | yes, the reply box's paperclip, to an open idle task (`POST /attach`, as the console stages it); a photo goes as PNG or JPEG drawn again without its location and other metadata, a GIF as it is; an image's confirm is answered on the page while its upload waits |
| Open a document of the task (`document.preview`, ADR 70) | not built |
| Undo a turn (`session.undo_turn`, ADR 65) | yes: **Undo this turn** under the message a `turn.snapshot` names, after a confirm, when the task is idle; putting the changes back is the console's |
| The plan, spend, turn time, context | read |
| A task's model and effort, judge, approvals, Don't ask, limits | yes, when the bridge offers each |
| What a task changed (`worktree.diff`), in a worktree or in the folder itself, and line comments sent as one message (`worktree.review`) | yes: Changes in the task's **⋯** menu; tap a line, or **Comment on the file**, then **Send review**, which waits while the task works; unsent comments are kept while the task is shown. A closed task lists the files alone, as its last turn left them |
| Schedules: their next time and today's runs; pause, resume, run now | yes; making and changing one is the console's |
| Conversation search (ADR 51) | yes; opening a match opens the task, not its history |
| Settings: approvals, the judge, timeouts, the default model, unlocking the keychain, inviting and revoking devices | yes, when the bridge offers each; read otherwise |
| Schedules, kept versions and restoring them, providers and models, credentials, MCP servers, workspaces, the policy files | not built: the console's |
| Several hosts in one window (ADR 54) | not built: the console's linked hosts are not shown |
| Notices while in the background | not built (ADR 64 §9): it needs Apple's push service and the builder's own key; nodwyn's web app on the Home Screen has them (ADR 52) |
| Come back after the connection drops | yes, as the console: a wait that grows to 30 s, at once on coming to the foreground; a revoked device goes back to pairing |

## Not built, in the order proposed

1. `--worktree` for line mode and `nodwyn run`, with `--worktree-base`
   (ADR 34).

## Line mode and the daemon

Every client reaches tasks through a daemon (ADR 30, amended 2026-10-17), so
a task open in line mode is open for every client and for the scheduler,
which runs its schedule as for a closed task. Until then line mode ran its
session in its own process and held the task's log: while it had a task
open the daemon could not open it, run its schedule, or even record that
the run was skipped.

Its per-run flags each reach the daemon or are refused, with a sentence
saying where the setting is now:

| Flag | On the daemon |
|---|---|
| `--repo`, `--resume` | `session.open`, `session.resume`; the daemon's task-root refusal now applies. `--repo` beside `--resume` must name the task's folder, checked before it is resumed |
| `--model NAME` | `session.open`'s `name` for a configured model, else `server` and `model` for a model on `[control]`'s server; with `--resume`, `session.model.set` |
| `--url` | refused: the daemon reaches only the servers config.toml names |
| `--budget-*`, `--max-tool-calls` | the task's own limits: `session.open`'s `limits` for a new task; with `--resume`, `session.limits.set` with those named in place of the task's, `0` removing one (ADR 49, amended 2026-10-27) |
| `--no-confirm` | line mode answers every confirm no without reading a line; a question with set answers (uploads to Google Docs), none of which only declines, stops the turn |
| `--yolo` | `session.approve_all`, so it needs `[approval] dont_ask`, as the console's switch does; security confirms ask, or with `--no-confirm` are declined. The task is not unattended: `nodwyn run --yolo` is |
| `--no-keychain`, `--keychain-tty` | the daemon's keychain is left locked, or its passphrase asked on the controlling terminal under a script (`keychain.unlock`) |
| `--show-thinking` | line mode's own |

Quitting closes a task line mode opened, as it always did, and leaves open
one another client had open, turning off a Don't ask its `--yolo` turned
on. Ctrl-C aborts a turn line mode started and otherwise quits; a turn
another client or the schedule started is shown when line mode next reads
a line, since its input is read in turn with the events. Line mode refuses
a daemon that keeps its tasks in another data directory than its own (a
script that set `XDG_DATA_HOME` and not `XDG_RUNTIME_DIR`), closing the
task it opened there before any model is asked.

## Found while writing this

- The daemon's task-root refusal is still the daemon's, not core's (ADR 34,
  amended 2026-10-08); since 2026-10-17 every client opens tasks through
  it.
- The console reads whole-task totals from the daemon's log index; its
  current-turn gauges still read the loaded conversation.

The window's title names the daemon the page shows as `account@host`, and
Settings › This browser › This connection the one it is connected to. A bar
over a linked host's task or settings names that host's daemon; a task of this
computer has none. The new-task Runs on picker names its selected
daemon separately. These names come
from the daemon handshake, independently of the browser address. A linked
host that cannot be read has no handshake to name it: its Runs on option,
and the line under the composer when it is chosen, say its state and the
reason its link last closed with, and its model's field says *Not
reachable* rather than offer the models it last had (for example `workshop · not reachable —
workshop cannot be reached: connection refused`). Native Linux
release and package instructions are in [the Linux desktop contract](../packaging/linux/README.md).
