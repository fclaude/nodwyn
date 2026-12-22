# ADR 0055: Sandbox mode, a run on a disposable machine

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-10-18
- The full text, with its amendments: `git show 5c98baef:docs/adr/0055-sandbox-mode.md`

## Rule

1. **A run declares it.** `nodwyn run --sandbox container` says that the machine is
   the run's own and is thrown away afterwards. Only that flag turns it on: not
   `config.toml`, not a repository, not the model or a project's Scheme. A resumed run
   is in sandbox mode only when it says so again. A folder labelled `local` refuses
   it, since commands there use the machine's own network (ADR 71).
2. **Nobody is asked.** It implies `--yolo` and `--unattended`: ordinary questions are
   answered yes, security questions no.
3. **What the guard relaxes.** The file tools reach any path, and the folder's
   `Makefile`, `scripts/` and `.git/` are the task's to write. There is no work box:
   the machine is the box (ADR 65). A command's line is not read, so a command
   reaches whatever the machine's account does. The rest holds: the file tools refuse
   nodwyn's own directories and credential files and do not write `.nodwyn/`, keys go
   only where they are bound, secrets are cut from what the model reads, and
   commands get the scrubbed environment.
4. **What a command leaves in the background keeps running**, after the call and after
   the session. The call returns when the command's own program ends, with what was
   printed up to a second later. Later output is read and dropped, so the program
   never writes to a closed pipe while the daemon runs.
5. **The scratch directory is kept** when the session ends, because those programs
   have `TMPDIR` set to it.
6. **No git is needed and none is made.** The folder may be any folder, `/` and the
   home directory included, but nodwyn's or the credential directories.
7. **The loop** says that the machine is the model's to change, and never says "No file
   has changed", since a command may change files anywhere on it.
8. **A finish check, once a session.** The first time a turn ends on the model's word,
   it is asked to check its result as a stranger would, and to replace or own up to
   whatever only makes its checks pass or came from outside its own work.
9. **The same call four times in a row warns** and does not end the turn. The other
   stops for going in circles are unchanged.

## Why

- Terminal-Bench gives an agent a task in a container and grades what it leaves
  there: a server configured in `/etc`, a toolchain in `/usr/local`, a service left
  running. Of its 89 tasks, 79 use two images without git. On a person's computer the
  folder is the boundary that protects everything else; in a container thrown away
  after the task, the container is, and the folder's boundary only stands in the way.
- It is a flag and not a setting because a setting would also apply to a session
  that a person opens later from the console.
- The finish check comes from a pass of those 89 tasks. Twice a run passed its
  checks with a result shaped to them and did not say so: three pixel values written
  in by hand, and expected pages left in place "as a fallback". Other runs went looking
  for the task's published files.
- The warning comes from a run that polled a 50-minute training job with one command.
  The guard ended it at minute 52 of 57, before the job finished. A sandbox run has
  its own limits on time and calls.

## Tried and dropped

- **Refusing a command line that names a credential directory**: it went with the argv
  trigger (ADR 65). It never saw a path that a command makes as it runs.
- **A private `git init`**: most images have no git, it would show only the folder while
  the changes are elsewhere, and a task's tests may see a directory nobody asked for.

## Known limits

- nodwyn provides no isolation in this mode. On a machine that is not disposable it
  gives the model everything the account can reach, `~/.ssh` through a command
  included.
- A variable the image sets (`PYTHONPATH`, a toolchain's home) is not passed to
  commands. A command sets it itself.
- The effect of the finish check and of the warning has not been measured.

## When it changed

- 2026-10-19: the finish check, and a repeated call warns instead of stopping.
- 2026-12-10: no work box in this mode, and command lines are no longer read.
