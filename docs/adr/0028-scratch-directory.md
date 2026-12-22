# ADR 0028: A scratch directory beside the repository

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-09-27
- The full text, with its amendments: `git show 5c98baef:docs/adr/0028-scratch-directory.md`

## Rule

Each session has a directory for throwaway files, outside the repository.

- **Where.** `os.MkdirTemp` makes it in the system's temporary directory as
  `nodwyn-scratch-<session>-<random>`, mode 0700. A resumed session gets a new, empty one.
- **What may use it.** The file tools accept absolute paths in it, commands get it as
  `TMPDIR`, and `$TMPDIR/…` means it in a tool's path as well. Writes there are not asked
  about, unless the text looks like a key. They count against a limit on writes and
  commands.
- **What stays refused.** Links are followed, so one that leads out of it does not escape.
  Credential file names are refused in it as anywhere.
- **The denylist's exception is this one directory**, by the path the session made, and
  only when both the path named and where it leads are inside. If `TMPDIR` is set inside
  nodwyn's data directory, the rest of that directory stays refused.
- **When it goes.** A clean close removes it, except in sandbox mode, where programs left
  running still use it (ADR 55). A session holds a lock on its own. Each new session
  removes those a week untouched, unlocked, owned by this user and not links; it also
  clears the old place, `<data>/scratch`.

A session nobody answers may use `/tmp` too, but no other session's scratch directory
there (ADR 32).

## Why

- The file tools refuse paths outside the folder. Models then wrote throwaway scripts
  into the repository, where they reached its diff, or went round through the shell.
- It is short-lived and outside the repository, so a question about each file in it would
  protect nothing.
- The random name and private mode stop another user from planting or sharing it.
- **It must be outside nodwyn's own directories.** In the data directory it was inside
  what the guard protects, so a test suite building repositories under `TMPDIR` was
  refused its own files. On nine benchmark tasks 5 to 17 calls of a run went on working
  round that, and one run edited three unrelated tests to do it.
- `HOME` stays the person's, since commands need its caches and configuration. Tests that
  need another use `test/fakes/home`.
- **Code is not a credential by its name.** The denylist's name patterns skip source and
  documentation files (`credentials.go`), except dotfiles (`.env.js`): refusing them sent
  the model to the shell. `git-status` names every changed file, since a name is no
  secret, and `git-diff` leaves out the contents of refused ones.

## Tried and dropped

- A shared, predictable path, `$TMPDIR/nodwyn-scratch/<session>`: another user could
  create it first.
- nodwyn's data directory, for the reason above.
- Sweeping by age alone: a task left open for more than a week lost its directory.

## Known limits

- A system whose temporary directory forbids running programs (`noexec`) needs another
  `TMPDIR` for nodwyn.
- A `TMPDIR` inside the repository puts the scratch files in its diff.
- A session that crashes leaves its directory until the sweep.

## When it changed

- 2026-10-02: the denylist's exception, and source files no longer refused by name.
- 2026-10-16: moved from the data directory to the system's temporary directory.
