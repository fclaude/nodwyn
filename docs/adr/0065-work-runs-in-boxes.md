# ADR 0065: The model's work runs in a box, and only what crosses its edge is asked

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-12-10
- The full text, with its amendments: `git show 5c98baef:docs/adr/0065-work-runs-in-boxes.md`

## Rule

1. **Every program the model's work starts runs in the task's work box**
   (`internal/sandbox`), and nothing in it is asked. The box:
   - reads the system, the workspace, and the toolchains in the home directory
     that `homeSeeds` lists. It does not read the rest of the home directory,
     the keychains, or nodwyn's configuration and data;
   - writes the workspace, its temporary directory and caches of its own. The
     person's caches are read-only, so a box changes no build outside it;
   - does not write git's `config`, `config.worktree`, `hooks/` and `info/`, which
     git runs or obeys outside the box, nor `.nodwyn/worktrees/` and
     `.nodwyn/versions/` (`guard.BoxKept`);
   - has no DNS, reaches the network through the session's proxy alone, and
     connects only to Unix sockets in its own directories. That shuts out nodwyn's
     daemon, the person's tmux, the ssh agent, docker and D-Bus.
2. **Backends.** On macOS, a Seatbelt profile that children inherit. On Linux,
   namespaces nodwyn makes itself, or bubblewrap's where the kernel refuses them
   (Ubuntu 24.04); no program in the box can make user namespaces, with which it
   could undo the mounts (bubblewrap before 0.8 cannot forbid it). With `[box]
   backend = "container"`, a container of an image pinned by digest.
3. **No box, no commands.** Where none can run, every command refuses and says why.
   Only the person turns the box off (`[box] mode = "off"`, `NODWYN_BOX=off`), where
   a repository cannot write; each command then asks once. A folder labelled `local`
   keeps its box (ADR 71). In sandbox mode the machine is the box (ADR 55).
4. **Nothing reads a command line to predict what it does.** A key of a known shape
   on one is still refused, and landing, uploads and connected tools still ask.
5. **A connection to a new host waits while the person is asked.** A yes adds it to
   the project's list, kept in nodwyn's data directory: a list in the repository
   could name its own way out. Package registries and `[box] hosts` are not asked
   about; `github.com` is. With nobody there the host is refused at once.
   A refusal lasts for the session. A linked nodwyn cannot change `[box] hosts`.
6. `box.egress` records each refusal and the first connection to each host, up to
   200 a session.
7. `shell-ps` and `shell-stop` see the box's processes only.
8. When the session ends, so does everything in its box.
9. On macOS each program is refused the loopback ports that processes outside the
   box listen on when it starts.
10. **The task's browser** is driven over a pipe, never a port that a command could
    use. Its `localhost` is the box's. Opening a page on a new host asks; what a page
    loads from one is refused, since a page asks for a dozen. Its actions ask
    nothing, because its profile holds no login. On Linux it has a box of its own
    where nodwyn's namespaces work; elsewhere it runs in Chromium's own sandbox.
11. **The terminal emulator is part of the edge.** It runs in the daemon, and passes
    nothing a program chose to that program's input or the clipboard.
12. **One place starts programs**, `prim.command`; `TestProgramsStartInTheBox` lists
    the exceptions.
13. **A turn can be undone**, which is why a command may delete unasked. In a git
    work tree the workspace is kept as a commit under `refs/nodwyn/turns`; in any
    other folder nodwyn keeps the files in its own data (`internal/turnkeep`). Both
    last 14 days. What was not kept (ignored files, credential files) is never
    removed by an undo. At the end of a turn and of an undo, the same comparison
    records which files the task has changed (`turn.changes`), since a command's
    are in no `guard.decision`.
14. **The file tools follow the box**: a write asks only where a command could not
    make it, `.git/` and `BoxKept`. They read the toolchains too.
15. **A `.env` in the folder is readable in the box**, since programs need it. Its
    secret values are cut from what is recorded and what the model gets.
16. **A local MCP server gets a box apart** (ADR 23): only the folders it is given,
    no loopback but its proxy, and no `/tmp` shared with the task on macOS.

## Why

- **Reading command lines could not work.** It took about 1,500 lines and 33 commits,
  and still missed `python3 -c 'urllib…'`, a link made in the shell and `git config
  core.hooksPath`, while asking about `go test` and `ls`.
- **The kernel can.** A trial on 2026-12-10, on macOS 27.2 and Arch Linux, ran
  the usual tools in a box and tried each way out. All were refused but loopback on
  macOS, which Seatbelt filters by port and not by owner.
  `TestScenariosInTheBox` tries them again.
- **A question that the next shell line answers protects nothing.** So the file tools
  and the box draw one edge.
- **The whole workspace is the task's.** While `scripts/` and the `Makefile` were
  read-only, a `git merge` stopped with 138 files changed; 39 of the last 300 commits
  touched such a path. It protected nothing: a command could commit a new `Makefile`
  through git's index. Nothing outside runs those files until the work lands, and
  `.nodwyn/init.scm` loads only at a version the person reviewed.

## Tried and dropped

- **The argv trigger, standing command approvals and the question about commands
  built from tool output**: the box contains what they guessed at.
- **The judge answering for a host** (`approval.network`): it answers no question
  now (ADR 46).
- **Hiding `.env` from the box**: it breaks the programs a task runs.
- **A hidden git repository for folders without git**: running git on a Mac
  without the developer tools opens an installer, and git loses modes and times.
- **Chromium inside the Seatbelt box**: its own sandbox does not start there.

## Known limits

- **macOS:** `/tmp` is shared with the person's programs, as tools need it. A
  command can read the environment other programs of the account started with, nodwyn's
  included; Seatbelt does not mediate it. A shell started earlier keeps the
  ports it started with.
- **Linux:** a read-only path that does not exist when the box opens can be created.
  There is no Landlock or seccomp layer.
- **Container:** its hosts are fixed at the start and it asks about none. The browser
  does not reach its servers. One that a killed nodwyn left runs until the next contained
  server or container box starts (ADR 23).
- A command can move any branch of the repository, `main` included.
- An allowed host can receive the whole workspace; the proxy sees only its name.
- Turns in a folder without git over 2 GB or 50,000 files cannot be undone.
- Not built: undoing a turn from line mode.

## When it changed

- 2026-12-10: the box. The same day: command-line checks deleted, nodwyn's own
  namespaces, the container backend, undo, downloads.
- 2026-12-17: a command writes the whole workspace.
- 2026-12-18: the file tools ask only where the box refuses.
- 2026-12-19: advisory records of what the guard would have asked ended; `.env` values
  cut from output; file tools read the toolchains; the box apart; `[box] hosts` in
  Settings.
- 2026-12-21: undo and review in a folder without git.
