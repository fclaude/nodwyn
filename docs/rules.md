# The rules in force

What nodwyn does today, on one page: what asks you, what is refused, and who
may do what. Each rule names the decision record that says why
([docs/adr](adr/README.md)); [the manual](manual.md) says how to use it. When a
rule changes, this page changes in the same commit.

## The idea

The model works freely inside a box, and you are asked at the box's edges.
Commands and edits in the folder need no approval, because the box limits what
they can reach and every turn can be undone. Questions are kept for what leaves
the computer or cannot be taken back.

## What runs without asking

- **Commands, background programs and the terminal**, in the task's work box: an
  operating-system sandbox that reads the system and the folder, writes the
  folder, and cannot see the rest of your home directory. No box, no commands
  ([65](adr/0065-work-runs-in-boxes.md), [48](adr/0048-experimental-terminal.md)).
- **Searches in the folder** use the same checks as reading a file. A
  named document can use local OCR. A folder search skips documents unless
  the model asks for text or for text and scans
  ([70](adr/0070-documents-with-nothing-installed.md)).
- **Edits in the folder.** The version before an overwrite is kept, and a turn
  can be undone ([17](adr/0017-standing-command-approvals.md),
  [35](adr/0035-chat-is-the-way-to-work.md), [65](adr/0065-work-runs-in-boxes.md)).
- **Package registries** (Go, npm, Yarn, PyPI, crates.io, RubyGems, Maven), and
  any host this project was already allowed. nodwyn sees which host is reached,
  not what is sent to it ([65](adr/0065-work-runs-in-boxes.md)).
- **The task's browser**, on the hosts allowed, clicks and typing included. It
  holds none of your sign-ins ([62](adr/0062-the-task-browser.md)).
- **A connected tool you declared as one that reads**
  ([23](adr/0023-untrusted-mcp-servers.md)).

## What asks you

| What | How often |
|---|---|
| A new network host | Once for the project; a yes is kept ([65](adr/0065-work-runs-in-boxes.md)) |
| Landing a worktree's work (`git-land`) | Each time, unless "Don't ask" is on ([34](adr/0034-sessions-in-git-worktrees.md)) |
| A connected tool that changes things, or is not declared | Each call ([23](adr/0023-untrusted-mcp-servers.md)) |
| Attaching an image, or the pages of a scan | Each time: a picture cannot be redacted ([22](adr/0022-cowork-workspaces-attachments-mcp.md)) |
| Uploading to Google Docs | Each time, until you choose always or never ([22](adr/0022-cowork-workspaces-attachments-mcp.md)) |
| Writing text that looks like a key | Each time ([25](adr/0025-ingress-redaction.md)) |
| A file tool writing git's own files, or nodwyn's state in the folder | Each time ([17](adr/0017-standing-command-approvals.md)) |

- **With the box off, every command asks**, and so does each of the browser's
  actions ([65](adr/0065-work-runs-in-boxes.md)).
- **"Don't ask"** is a switch on a task, offered once Settings allows it. It
  answers ordinary writes, commands and landing. It never answers a new host, a
  key, an image or a connected tool ([17](adr/0017-standing-command-approvals.md)).
- **Nothing is approved in advance.** There are no lists of allowed commands or
  writes ([17](adr/0017-standing-command-approvals.md)), and the judge answers
  nothing for you ([46](adr/0046-the-judge-is-a-providers.md)).
- A question waits as long as it takes, except an image's, which lapses after ten
  minutes.

## What is refused

No answer of yours changes these from inside a task.

- **File tools outside the folder**, its scratch directory and the folders you
  added to it ([22](adr/0022-cowork-workspaces-attachments-mcp.md)).
- **File tools on credential files**: `.env` and `.env.*`, `*.pem`, `*.key`, `id_*`,
  `.netrc`, `.npmrc` and their like, and folders such as `~/.ssh` and `~/.aws`. A
  command in the box can read a `.env` that is in the folder, since programs need
  it; its secret values are blanked in what the model reads and what is recorded
  ([25](adr/0025-ingress-redaction.md), [65](adr/0065-work-runs-in-boxes.md)).
- **A key sent anywhere you did not bind it to**
  ([6](adr/0006-unbound-egress-default.md)).
- **The rest of your home directory, your keychains and nodwyn's own files**, from
  a command in the box ([65](adr/0065-work-runs-in-boxes.md)).
- **All of the network, in a folder labelled `local`**, registries included
  ([71](adr/0071-a-folder-and-its-models-carry-a-label.md)).

## Keys

- Keys live in an encrypted keychain, with a passphrase or without one
  ([5](adr/0005-keychain-crypto.md)). The model handles a reference to a key, never
  its value ([1](adr/0001-value-representation.md)).
- A key goes only where a binding says: this kind of key, to this host, in this
  position, with these methods. With no binding it is refused
  ([6](adr/0006-unbound-egress-default.md)).
- What is recorded or sent to a model is searched for keys of known shapes and
  for the values in the folder's credential files. A key of an unknown shape, or an
  encoded one, is not recognised ([25](adr/0025-ingress-redaction.md)).

## Models and folders

- You choose the model for each conversation. nodwyn never switches to another by
  itself ([40](adr/0040-a-conversations-model-is-a-choice.md),
  [41](adr/0041-model-providers-and-efforts.md)).
- **A folder can carry a label.** Its tasks then ask only models with the same
  label, checked before a request is sent, and may hand work to any of them. They
  get no judge. A task keeps every label it has been under. `local` closes the
  network as well ([71](adr/0071-a-folder-and-its-models-carry-a-label.md)).
- A label is your word about a model. nodwyn does not check where its server sends
  things.
- The judge is a tool a program may call, off until you set one up
  ([46](adr/0046-the-judge-is-a-providers.md), [47](adr/0047-a-tasks-judge-is-a-choice.md)).

## A project's own files

- `AGENTS.md` (or `CLAUDE.md`) is read into the prompt
  ([36](adr/0036-agents-md-in-the-system-prompt.md)).
- `.nodwyn/init.scm` is code. It runs only after you have reviewed that exact
  version, with `nodwyn trust` or your passkey, and any change asks for a new review
  ([45](adr/0045-project-trust-and-security-boundaries.md)).

## Phones and other computers

| | An invited phone | A phone with your passkey | A linked nodwyn |
|---|---|---|---|
| Read tasks, send, stop, answer questions, start a task | Yes | Yes | Yes |
| Choose the model or the judge, set a schedule, unlock the keychain | No | Yes | Yes, but for a "tasks only" link |
| Settings | No | After a passkey touch | Most, without a touch, but for a "tasks only" link; never the policy, the judge's tuning, the hosts of the box and browser, or providers |
| Keys, connected tools, folders, deleting tasks, other devices | No | After a passkey touch | No |
| Turn "Don't ask" on, once Settings offers it | No | Yes | No |
| Start a run nobody watches | No | Yes | No |

- An invitation works once, for ten minutes. A touch lasts 15 minutes from the last
  change it allowed. A device unused for 90 days is forgotten
  ([30](adr/0030-one-app-three-ways-to-reach-it.md)).
- Any paired phone can invite another that only answers. Each device is removed on
  its own.
- The first passkey is made from a terminal on the computer nodwyn runs on.
- Notices to a phone say only that a task finished or needs an answer, never what
  about ([52](adr/0052-the-console-installs-on-a-phone.md)). Linked computers are
  [54](adr/0054-several-hosts-in-one-window.md); the iPhone app is
  [64](adr/0064-the-iphone-app.md).

## Runs and schedules

- **A run nobody watches** starts from a terminal (`nodwyn run`), or with **Run
  unattended** on a new task or a reply, on the computer itself or a phone with your
  passkey. A question is answered no; with `--yolo`, or where you turned the task's
  "Don't ask" on, ordinary ones are answered yes and those about hosts, keys and
  images still no. It has the shell, the editor, the terminal and the connected tools
  you declared as ones that read ([18](adr/0018-turn-budgets-and-long-runs.md),
  [23](adr/0023-untrusted-mcp-servers.md), [32](adr/0032-working-habits.md)). It
  goes on while its turns change files or mark steps, and stops when one does neither
  or the model says the work is done. Then the task is a chat again, and asks you.
- **A scheduled task** is an ordinary chat turn. It asks as usual and waits for you;
  later times are skipped meanwhile. Times missed while the computer slept, or while
  the keychain was locked, run once ([49](adr/0049-scheduled-tasks.md)).
- **Work on a repository** can have a worktree of its own, started from the commit
  your checkout is on ([34](adr/0034-sessions-in-git-worktrees.md)).

  Review counts the task's rebased ranges and pending edits. The landing
  records the final commit and checks each configured push destination.
- **Send during work** in the console corrects the next main request after
  pending tools finish. Interrupt cancels and sends next. Queue waits for
  the turn to end ([35](adr/0035-chat-is-the-way-to-work.md)).
- **Repeated shell format errors** prompt an explicit argument list. A
  second look reserves a final answer after at most four tool rounds per
  helper, including retries for truncated replies ([32](adr/0032-working-habits.md)).

## What stops a task

- **Your limits**, on calls, tokens, time or money. There are none until you set
  them ([49](adr/0049-scheduled-tasks.md)).
- **Going in circles** ([18](adr/0018-turn-budgets-and-long-runs.md)): the same call
  four times in a row, a refused call tried three more times, ten failures in a row,
  one tool failing on one target in 6 of the last 16 replies, 30 reads of a command
  still running, or 150 terminal calls in a row.
- **Time**: 30 minutes for a model's reply and 10 for a command, both settings. In a
  run nobody watches, a command past its time is left running instead.

## What is kept

- Every task has a log, with keys of known shapes blanked. It is kept until you
  delete the task, and it is not encrypted ([2](adr/0002-log-format.md),
  [39](adr/0039-named-archived-deleted-tasks.md)).
- Overwritten versions stay in the folder's `.nodwyn/versions`, up to 20 a file and
  256 MB in all. What undo needs is kept for 14 days, and scratch directories for 7.
- Deleting a task removes its log and its undo copies of a plain folder. It does not
  remove `.nodwyn/versions`, nor a repository's undo snapshots before their 14 days.

## Known limits

- **On macOS**, a command in the box shares `/tmp` with your other programs, and can
  read the environment other programs were started with. Keep keys out of the
  environment ([65](adr/0065-work-runs-in-boxes.md)).
- A command in the box can move any branch of the repository
  ([65](adr/0065-work-runs-in-boxes.md)).
- A host you allow can receive anything in the folder.
- A copy of a labelled folder, made elsewhere or by a syncing service, does not
  carry the label ([71](adr/0071-a-folder-and-its-models-carry-a-label.md)).
