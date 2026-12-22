# ADR 0039: Tasks are named, archived and deleted, and listed by folder

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-10-03
- The full text, with its amendments:
  `git show 5c98baef:docs/adr/0039-named-archived-deleted-tasks.md`

## Rule

- **A task's name is a record in its own log.** The latest `session.title` is the
  title; an empty one takes the name back, and the task is read by its first message
  again. A name is one line of at most 120 characters.
- **The model names a task nobody has named**, in its first reply, by calling
  `name-task` with three to seven words. The tool is there only in tasks the daemon
  opens (`core.Options.Titles`), and an unattended run is not offered it. Once the log
  holds any title (a person's, a workflow's, the model's, or one a person took back),
  the call changes nothing. A later rename by a person always wins.
- **A request that offers fewer tools still offers `name-task`** until the task has a
  name, because the system prompt has already asked for it.
- **Only a closed task is archived or deleted.** Archiving is a `session.archive`
  record; resuming the task brings it back. Archiving a scheduled task pauses its
  schedule ([ADR 49](0049-scheduled-tasks.md)).
- **Deleting removes what nodwyn kept of the task**: its log, the log's index and
  memory, and the undo copies of a plain folder. The files it changed stay as they
  are. The console asks first.
- **Any paired device renames and archives.** This computer deletes, and so does a
  device signed in with the person's passkey after a touch of it
  ([ADR 30](0030-one-app-three-ways-to-reach-it.md)).
- **The sidebar lists what needs an answer first**, then tasks under their folders, the
  most recently active folder first, then the archive, folded.

## Why

- Tasks started with the same request could not be told apart.
- Names and the archive are in the logs because the store is a view of the logs. A
  file of names beside them would be a second database.
- Only a nodwyn process holding a log's lock writes it, in nodwyn's data directory and
  never in a repository, so a stranger's clone cannot name, archive or delete a task.
  Names go through the log's redaction, so a key typed into one is blanked.
- A task that can still ask a question must never be hidden, so an open one is closed
  before it is archived.
- A log is the record of what a session did, paired devices included. A device that
  only answers must not be able to remove it.
- A first message is not a name ("hey, so the login page keeps sending me back…").
  The tool costs a few words of output in a reply the model was making anyway.
- When a request offered no tools, the model still followed the prompt and answered
  with a call to `name-task` and no text. This is why the tool stays offered.

## Tried and dropped

- **Asking the model for a title in a request of its own**, before the first turn
  (2026-10-23, for part of a day): every new task waited for the extra round trip.

## Known limits

- A model that never calls `name-task` leaves the task read by its first message.
  Nothing asks again.
- Deleting a task deletes its audit trail with it.
- `nodwyn sessions` lists first messages, and leaves out nothing for being archived.

## When it changed

- 2026-10-23: the model names a task in its first reply.
