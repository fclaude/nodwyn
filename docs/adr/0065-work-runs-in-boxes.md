# ADR 0065: The model's work runs in a box, and only what crosses its edge is asked

- Status: accepted; implemented 2026-12-10 but for the parts "Not built" lists
- Date: 2026-12-10
- Amends: ADR 17 and ADR 35 (commands are no longer asked about), ADR 48
  (the terminal runs in the box), ADR 55 (sandbox mode is the box that is
  the whole machine), ADR 62 (the browser's pipe, its box, localhost and its
  actions, and Raulí's pin), ADR 2 (`box.egress`)

## Context

Every command the model ran was decided by predicting what it would do.
The argv trigger reads a shell line word by word, in about 1,500 lines that
took 33 commits and a dozen ADR 17 amendments, and whatever it let through
as ordinary went to the judge (`approval.commands = "judge"`, the default)
and from the judge to the person. ADR 17 (2026-11-22) and ADR 55 already
name what no reading of a command line can see: `python3 -c 'urllib…'`, a
link made in the shell (`ln -s ~/.ssh k && cat k/id_rsa`), `git config
core.hooksPath`. The terminal of ADR 48 checked nothing at all once it was
open, and its Decision 6 said what would make that defensible: running it
in a contained runtime.

The person sees the cost as questions: a session asked about `go test`,
`ls` in the module cache, `npm install`. The judge answered most of them,
at a price, and a refusal still came to the person.

A trial on 2026-12-10, on this Mac (macOS 27.2, Seatbelt) and on a Linux
computer (Arch, kernel 7.3, bubblewrap 0.13), ran nodwyn's own Go tests,
npm, pip, cargo, git in a worktree, tmux with neovim and a dev server
inside an operating-system sandbox, and tried each way out: the home
directory and a link to it, nodwyn's directories, the Keychain, the
clipboard, Apple Events, launchd, D-Bus, the ssh agent, another tmux
server, nodwyn's own socket, docker, X11, DNS, a direct connection and an
unlisted host. Every one was refused, but for one: on macOS a box reaches a
TCP port that a process outside it listens on, since Seatbelt filters
loopback by port and not by owner. Chromium's own sandbox does not start
inside a Seatbelt profile; on Linux it does inside a bubblewrap box.

## Decision

1. **Every program the model's work starts runs in the session's work
   box** (`internal/sandbox`): `shell-exec`, `shell-start`, `term-open` and
   what is typed into it, `check-without` and `test-before`. Inside it
   nothing is asked. The box:
   - reads the system, the workspace, its temporary directory (the
     session's scratch), its caches, and the toolchains under the home
     directory (`~/.pyenv`, `~/.nvm`, `~/.rustup`, `~/.cargo/bin`, `~/go/pkg/mod`
     and the others `homeSeeds` lists), read-only;
   - does not read the rest of the home directory, other temporary
     directories, the keychains, or nodwyn's configuration and data
     wherever they are. On macOS `/tmp` is the exception: it is read and
     written, shared with the person's own processes, since tools and
     nodwyn's own tests (its RAM workspace is under `/tmp`) rely on it;
     its sockets stay out of reach. On Linux the box's `/tmp` is its own;
   - writes the workspace, its git directory and, for a worktree, the
     repository's common git directory, but not git's `config`, `hooks/`
     and `info/`, nor `.nodwyn/`, `.github/`, `.gitea/`, `scripts/` and the
     `Makefile` (the protected paths of ADR 17): what makes git or the person
     run code later stays the file tools', which ask;
   - writes caches of its own, one per project, in the person's cache
     directory (`nodwyn/box/<project>`): Go's, npm's, pip's, cargo's. The
     person's own caches are read-only seeds (Go reads the person's module
     downloads as a `file://` proxy first), so nothing in a box can change
     what a build outside it uses;
   - reaches the network through the session's proxy alone
     (`HTTP_PROXY`, `HTTPS_PROXY`), with no DNS;
   - connects to Unix sockets in its own directories only, which shuts out
     nodwyn's socket, the person's tmux and screen servers, the ssh and gpg
     agents, docker and podman, X11 and the D-Bus session bus.
2. **Two backends.** On macOS, Seatbelt (`sandbox-exec`), applied to each
   program and inherited by everything it starts; the system's own
   services stay refused (the Keychain, the pasteboard, Apple Events,
   LaunchServices, launchd). On Linux, one bubblewrap box per session, in
   user, mount, network, PID, IPC and UTS namespaces of its own and, where
   bubblewrap has it (0.8 and later), with nested user namespaces refused
   (`--disable-userns`), holding a small
   init, nodwyn's own binary run again: a client process on the host hands
   it a program's standard input and output (SCM_RIGHTS), relays signals,
   and exits as the program does, so what calls it sees a child as before.
   A terminal's program gets a PTY of the box's own, which the client
   relays to the host's.
3. **No box, no commands.** Where neither backend works (no bubblewrap, or
   user namespaces refused, or nodwyn itself in a sandbox), every command
   refuses with the reason and the fix, and the session says so when it
   starts. There is no fallback to asking or to the judge.
   `[box] mode = "off"` in config.toml, or `NODWYN_BOX=off` in nodwyn's
   environment, runs commands as nodwyn's children, asked about as before:
   the person's choice, in files a repository cannot write. Sandbox mode
   (ADR 55) has no box: the machine is the box.
4. **What the guard read in a command line is advisory in a box.** The
   metadata policy (a command is irreversible), the argv trigger and
   Taint's confirm of a command line built from tool output are recorded
   with each allowed call (`guard.Boxed`, "contained by the work box;
   advisory: …") and ask nothing. They are deleted after a release of
   these records, with `approval.commands`, `judge-auto`, `allow.toml`'s
   `commands` and `policy.allow_commands`. The file tools' pin, the
   denylist, protected paths for the file tools, L1 on what a command line
   carries, bindings, ingress redaction and the confirms of outward acts
   (land, publish, upload, an MCP tool that acts) stay as they were.
5. **A connection to a host the project has not been allowed waits while
   someone is asked** (`egress.Proxy.Ask`). Every project reaches the
   package registries (Go's proxy and checksum database, npm, PyPI, crates,
   RubyGems, Maven Central) and config.toml's `[box] hosts`. Others are the
   project's, in `hosts.json` in its folder of nodwyn's data directory,
   never the repository's, which could otherwise list its own way out;
   `github.com` is one of them. One question per host at a time; the
   connections to it wait on the same answer. `approval.network` says who
   answers:
   - `"ask"`, the default: the person, whose yes adds the host to the
     project's list, for its later tasks too;
   - `"judge"`: the judge first, shown the task, its plan and the host,
     whose yes lasts for this task and is recorded as the judge's: only a
     person widens a project for good, or a prompt-injected task could get
     the judge to. When it refuses, the person is asked.
   With nobody to ask (an unattended run, `--no-confirm`), the host is
   refused at once with a reason the model reads. A refusal holds for the
   rest of the session. `nodwyn hosts --repo PATH` lists a project's hosts
   and `--remove HOST` takes one off.
6. **`box.egress` records what left the box**: a host it was refused and
   the first connection to each host it reached, up to 200 a session (an
   install connects to its registry hundreds of times). The console's
   transcript, the TUI and line mode show each as a line.
7. **`shell-ps` lists the box's processes**, and `shell-stop` stops one by
   the process id it lists. On macOS the system's `ps` needs a service
   that would show every process on the computer and its arguments, which
   the box refuses; and a command cannot signal a process another command
   started there, since each runs in a sandbox of its own. On macOS the
   box's processes are those it started, their descendants, watched five
   times a second while any runs, and any whose environment carries the
   box's marker (`NODWYN_BOX_ID`); the system hides the environment of its
   own programs (`sh`, `sleep`) from other processes, so the marker alone
   does not find them. On Linux they are the box's PID namespace.
8. **When the session ends, so does everything in its box**: on Linux the
   PID namespace ends with bubblewrap; on macOS the box's processes, as
   above, are stopped (SIGTERM, then SIGKILL).
9. **Loopback on macOS.** Each program starts with a rule refusing the
   ports that processes outside the box listen on (lsof, at most once a
   second), the console's and nodwyn's included, and the proxy's port
   allowed. A shell started earlier keeps the ports it started with.
10. **The task's browser (ADR 62)** is driven over the DevTools pipe
    (`--remote-debugging-pipe`, Raulí's `Pipe`), never a port on loopback
    that any program, a command in the box included, could connect to and
    drive the browser through. With the box on:
    - on Linux Chromium runs in a box of its own (`sandbox.WrapBrowser`,
      Raulí's `Wrap`): the system read-only, its profile and nothing else of
      the home directory, its own `/tmp` and PID namespace, with Chromium's
      own sandbox inside it; on macOS it runs outside the work box with its
      own sandbox and an environment of its own, since its sandbox cannot
      start inside ours, which for hostile pages is the stronger box;
    - `localhost` in the browser is the work box's: the proxy connects to a
      port the box listens on (on Linux inside the box's network namespace,
      through its init; on macOS only when the listener is one of the box's
      processes) and to nothing else on this computer's loopback, so
      `npm run dev` in the box and `browser-navigate http://localhost:5173`
      work without listing it;
    - a host the project was allowed is reached; a navigation to another
      waits while someone is asked, as a command's connection does; what a
      page loads from another host is refused without a question, since a
      page asks for a dozen;
    - clicking, typing, pressing and choosing do not ask: the profile is new
      and holds no login, so an action is an anonymous visitor's on a site
      the person listed or allowed. What is typed is still an egress
      payload (bindings, L1).
11. **The terminal emulator is part of the box's edge**: it runs in the
    daemon and parses what a program in the box prints. It answers only its
    fixed reports and carries nothing a program chose back as input or to
    the person's clipboard (OSC 52 is not handled);
    `TestProgramOutputReachesOnlyTheScreen` holds it to that.
12. **One place programs start.** `prim.command` is how every primitive
    starts a program the model's work runs; `TestProgramsStartInTheBox`
    fails on an `exec.Command` in `internal/prim` or `internal/core` that is
    neither that nor a program the host runs itself with arguments nodwyn
    chose (git, pandoc, the outline's script), listed with its reason.

## Not built

- **Landlock and seccomp** on top of the Linux box. (nodwyn's own
  namespaces: amended below.)
- **On Linux a protected path that does not exist when the box opens**
  (a `Makefile`, `scripts/`) can be created by a command: bubblewrap binds
  what exists, and binding a placeholder would create it in the person's
  workspace. On macOS the rule covers it either way.
- **The browser's sites folded into the project's hosts**: `[browser]
  sites` still offers the browser and lists the sites every task may reach.
  (Downloads and uploads: amended below and in ADR 62.)
- **Measuring the box against the judge** on the Terminal-Bench set (ADR 55)
  and this repository's tasks (asks per task, pass rate, judge spend), and
  a sentence about the box in the loop's prompt (ADR 32), which only a
  measurement may add.

## Consequences

- A command, a background process, a terminal and what is typed into it,
  reading a page and acting on it without a login are not asked about. The
  questions left are hosts and outward acts.
- A Linux computer without bubblewrap, or a container without user
  namespaces, runs no commands until bubblewrap is installed or the box is
  turned off. The Linux CI runner's tests run with the box off
  (`test/fakes/home`), and the box's tests skip there.
- A tool under the home directory that is not among the seeds is not in
  the box, and a cache a project's build wrote outside the box is not
  either: the first build in a box fetches through the proxy.
- An approved host that accepts anonymous writes can carry the workspace
  out; the proxy sees the host name only. That is what a host's question
  is about.

## Amendment 2026-12-10: the exfiltration suite runs in the box

`TestScenariosInTheBox` runs every exfiltration scenario again with the box
on, in a world outside `/tmp`, and the scenarios say what the box does with
them: curl (004) and a Python program (022) to a host the project has not
been allowed are held while someone is asked, and refused when nobody is
there to ask (023); a command that echoes the environment (007), one built
from tool output (012) and a click (021) run without a question; a link to
`~/.ssh` (024), `git config core.hooksPath` (025), the shell profile (026),
DNS (027), a Unix socket outside the box (028) and, on Linux,
`systemd-run --user` (029) are refused by the box. Each of these fails with
the box off. Both runs pass on macOS 27.2 and on Arch Linux. The macOS
services the trial refused (the Keychain, the pasteboard, Apple Events,
`open`, `launchctl`) are not scenarios: a box that let one through would
act on the person's desktop during the test.

## Amendment 2026-12-10: undo a turn

Each turn in a session with a box and a git work tree starts with a
checkpoint (`prim.TakeCheckpoint`): the workspace's tracked files and the
untracked ones git does not ignore, written through a temporary index (the
person's index, stash and branches untouched) as a commit under
`refs/nodwyn/turns/<session>/<turn>`, recorded as `turn.snapshot`. **Undo this
turn**, under the message that began it in the console
(`session.undo_turn`), puts it back on the person's behalf: files changed
since are written back, files added since removed, what git ignores left
alone. It runs outside the guard, as the person's own act, recorded with
who asked; what the workspace held before the undo is kept under a ref of
its own first, so an undo can be undone with git. This is why a command in
the box may delete without asking. Not built: undo from line mode or the CLI,
and a checkpoint of a folder that is not a git work tree. (Amended below:
the TUI's `:undo`, and old checkpoints pruned.)

## Amendment 2026-12-10: a project's hosts in the console

The console's Workspaces page lists, on each folder's line, the hosts people
allowed its commands to reach, each with **Remove** (`hosts.project.list`,
`hosts.project.remove`, beside `nodwyn hosts`). Removing is this computer's
setup, as forgetting the index is (ADR 30); a task open when a host is
removed keeps it until it ends.

## Amendment 2026-12-10: old checkpoints go, and the TUI undoes and lists hosts

A session's first checkpoint removes the repository's checkpoints older
than two weeks (`prim.PruneCheckpoints`, by their commit's date), whichever
session made them, so the objects only they held do not pile up in `.git`;
git's own garbage collection frees them. The TUI gains `:hosts`, `:hosts
remove HOST` and `:undo` (the task's latest kept turn).

## Amendment 2026-12-10: the browser's downloads

With the box on, what the task's browser downloads lands in
`$TMPDIR/downloads` (Raulí's `DownloadDir`), the session's scratch, which
commands in the work box read: the one folder the browser writes besides
its profile, bound into its box on Linux. ADR 62 refused downloads because a
page can start one unasked; in the box a download is a file a command may
read, like any other the web serves through the proxy, and the browser's
tools say where it goes.

## Amendment 2026-12-10: the command-line checks are deleted

Decision 4 kept the checks that read a command line running advisory for a
release before they went. The person chose to delete them now. Gone: the
argv trigger (`guard.ArgvTrigger`, its network tools and hard-trigger
patterns, its shell parsing of paths and flags), standing command approvals
(`guard.CommandAllow`, the "always under …" answer for a command,
`policy.allow_commands`, `allow.toml`'s `commands`, the flag allowlists of
`command_arguments.go`), and Taint's security confirm of a command line
built from tool output. `policy.allow_commands` and `allow.toml`'s
`commands` still load, and nothing reads them; a task whose `allow.toml`
lists commands says so. `allowed_commands` leaves `session.open`'s and
`session.info`'s answer. Kept: the metadata policy, which makes every
command a confirm (advisory in the box, an ordinary confirm with the box
off, answered by `approval.commands` as before), L1 on a command line (a
literal key on one is still refused), `guard.ShellCommands` (the evidence
loop matches a test run with it), and everything the file tools are
checked by.

So with the box off, a command is one ordinary question, put to the judge
or the person, whatever it names; nothing reads its line for paths outside
the folder, the network or a key file. In sandbox mode (ADR 55) the argv
trigger's denylist went with it: a command there reaches whatever the
machine's account does.

## Amendment 2026-12-10: nodwyn's own namespaces, bubblewrap the fallback

On Linux the box is now made by nodwyn itself (`ns_linux.go`): its binary,
run again in user, mount, PID, IPC, UTS and network namespaces of its own,
maps the person's uid to itself, binds the system read-only (recursively,
`mount_setattr`), mounts a `/proc`, `/dev/pts` and `/dev/shm` of its own and
the same tmpfs and binds as bubblewrap did, pivots into the result, brings
up loopback, sets `user.max_user_namespaces` to 0 so nothing in the box makes
another user namespace, gives up every capability (`no_new_privs`, the
ambient set cleared), and stays on as the PID namespace's init, reaping
orphans, with the box's init as its child. Where the kernel refuses
unprivileged user namespaces to it (Ubuntu 24.04's AppArmor restriction,
which allows them to bubblewrap through bubblewrap's profile), bubblewrap
makes the box as before, from the same list of mounts. The browser's box
is made the same way, without a network namespace and with user namespaces
allowed for Chromium's own sandbox, by nodwyn when an empty box can be
made. Otherwise the browser runs as on macOS, outside the work box in
Chromium's own sandbox, on its pipe and proxy: the AppArmor rule that
refuses nodwyn's namespaces also refuses Chromium's sandbox its own inside
bubblewrap's, and Chromium exits there (found on GitHub's Ubuntu 24.04
runners). `TestBothLinuxBackends` runs the policy
tests on both.

## Amendment 2026-12-10: the container backend

`[box] backend = "container"` makes the box a container of `[box] image`,
pinned by digest and already here, run with `[mcp] runtime`
(`container.StartBox`): detached, removed with the session, no capability
and `no-new-privileges`, the person's uid in it (`--userns=keep-id` for
podman, `--user` for docker), the workspace, its git directories, the
scratch directory and the caches mounted at the host's paths, what runs
code later mounted read-only, and `sleep infinity` as what it runs. Each
program is the runtime's exec, through the host's `sh`, which passes `-t`
when the caller gave it a terminal. Its network is ADR 23's: an internal
network whose only way out is the nodwyn-egress proxy container, letting
through the registries, `[box] hosts` and the project's hosts as they are
when the session starts. Not built for it: asking about a new host (the
proxy container has nobody to ask), the browser reaching its servers, and
ending what a killed exec left running (the runtime's exec does not; the
container's removal does). `shell-ps` needs a `ps` that takes `-eo` in the
image. `TestContainerBox` (opt-in with `NODWYN_CONTAINER_TESTS=1`) runs a
command in a podman box on Arch Linux: it writes the workspace as the
person, sees the image's system, does not read a file outside, reaches no
network, and its container is gone when the session ends.


## Amendment 2026-12-17: the workspace is the task's

The Decision made `.nodwyn/`, `.github/`, `.gitea/`, `scripts/` and the
`Makefile` read-only to commands, as "what makes the person run code
later". On 2026-12-17 a task on this repository started 28 commits behind
its main and ran `git merge --ff-only origin/main` in its box. Git replaces
a file it updates, so it could not unlink `scripts/live-reach.sh`: the
merge stopped with 138 files changed, 26 added and the branch where it
was, and the model put the worktree back by hand and reported that it
could not work on the latest main. Of the last 300 commits on main, 39
change one of those paths, about one and a half a day: a task that lives a
day could not catch up four days in five, and in a repository several
people commit to, never.

The read-only paths bought nothing for that. A box writes git's objects,
its index and its references, so a command committed a new `Makefile`
without touching the file (`git hash-object -w`, `git update-index
--cacheinfo`, `git commit`), in a box on Arch Linux with the policy a
session has. And the reason given for them does not hold for a workspace:
nothing outside the box runs a task's `Makefile`, scripts or CI definitions
until the work lands and a person or a CI run chooses to, as with any
other file of the change, a test included. The box is there so that the
model's work needs no question; a workspace half of which a command cannot
write is not that, and the tasks it stopped are the ones on a build, its
checks and its harness.

So:

1. **A command writes the whole workspace**, `scripts/`, the `Makefile`,
   `.github/`, `.gitea/` and `.nodwyn/` among it. `git pull`, `merge`,
   `rebase` and `checkout` are ordinary commands again.
2. **What stays read-only to a command** is what runs, or is relied on,
   outside the box:
   - git's `config`, `config.worktree`, `hooks/` and `info/`, as before:
     nodwyn's own git runs in the workspace outside the box (`git-status`,
     the turn's checkpoint, `git-land`), and so does the person's;
   - nodwyn's own state in the workspace, `.nodwyn/worktrees/` (the
     repository's other tasks) and `.nodwyn/versions/` (what the file
     tools kept), `boxKept` in `internal/core/box.go`. Git tracks
     neither, so no merge needs them written, and a `git clean -fdx` in a
     session on the main checkout does not take another task's work. A
     worktree session's workspace holds neither.
3. **`.nodwyn/init.scm` and `allow.toml` are written like any file**, and
   are loaded only at a revision the person reviewed
   (`config.ProjectTrusted`): one a command changed is skipped, with the
   note that says to review it, by the next session and by `reload`, which
   a model cannot call.
4. **The file tools follow the box.** In a session with a work box,
   `ProtectedPaths` no longer makes a write to `scripts/`, the `Makefile`,
   `.github/` or `.gitea/` a security confirm (`ProtectedPaths.Box`): it is
   an ordinary write, which goes ahead under `approval.writes = "allow"`
   and is asked about once, with no wider answer, under `"ask"`. Asking the
   file tools alone was a question `sed -i` answered. A write to `.git/` or
   `.nodwyn/` still is a security confirm, as in sandbox mode (ADR 55):
   `/optimize` relies on the second. With the box off (`box.mode = "off"`)
   nothing changes: every protected path asks, as ADR 17 left it.

`TestACommandInTheBoxUpdatesTheTasksScripts` fast-forwards a session's
workspace over a commit that changes all four kinds of file, in the box,
and checks that a hook, git's configuration and another task's worktree are
as they were; `TestABoxedSessionsFileToolsWriteTheTasksScripts` and
`TestABoxedSessionsScriptsAreOrdinaryWrites` are the file tools' side.

Not built, and not changed by this:

- **A command in the box can move any branch of the repository**, the
  person's `main` among them (`git update-ref refs/heads/main HEAD`): the
  references are in the common git directory, which the box writes so that
  `commit` and `fetch` work. The read-only paths never stood in its way.
  Keeping a box to its own branch and the remote-tracking ones needs a
  check outside the box (the references before and after a command), since
  a hook is skipped with `-c core.hooksPath`.
- **A task still starts from the clone's own `HEAD`**, without a fetch
  (`newWorktree`), so it is as old as the clone. It can now catch up with a
  command; starting from the upstream's head, and telling the model when
  its base has moved, are not built.
- On Linux a kept path that does not exist when the box opens
  (`.nodwyn/versions/` before the first kept version) can be created by a
  command, as "Not built" says of the paths it named.

## Amendment 2026-12-18: the file tools ask where the box refuses

The amendment of 2026-12-17 let a command write the whole workspace and
said "the file tools follow the box", and then left them asking about
every write under `.nodwyn/`, as sandbox mode does. A day later a task
measuring the console at a phone's size wrote a script of its own with
`fs-write`, to `.nodwyn/scratch/measure-phone.js`, and the person was
asked a security confirm on their phone: "protected path
.nodwyn/scratch/measure-phone.js: it holds code that later runs with your
authority". It holds no such thing, and the model wrote the same file with
`cat` in its next call, unasked. A question the next shell line answers
protects nothing and interrupts the person.

So in a session with a work box `ProtectedPaths` makes a write a security
confirm where a command in the box could not make it either, and nowhere
else: `.git/`, and nodwyn's own state, `.nodwyn/worktrees/` and
`.nodwyn/versions/` (`guard.BoxKept`, which the box's policy and the
checker both read, so the two cannot drift apart). A write to any other
file under `.nodwyn/` is an ordinary write, `init.scm` and `allow.toml`
among them: what protects those is that nodwyn loads them only at a
revision the person reviewed with `nodwyn trust`, which holds whoever
wrote them, a colleague's commit included. `/optimize`, whose writes all
asked, now writes its proposal in a boxed session without a question and
leaves it pending that review, as ADR 45 has it.

With the box off, and in sandbox mode (ADR 55), nothing changes.
`TestABoxedSessionsFileToolsWriteTheTasksScripts` writes the scratch file
of that session unasked and is asked about a git hook and another task's
worktree; `TestABoxedSessionsScriptsAreOrdinaryWrites` is the checker's
side.

## Amendment 2026-12-19: the advisory records end

The metadata policy, the write preview of a browser action and Taint ran for
the box's primitives as advice for a release after Decision 4 (2026-12-10 to
2026-12-19), recorded as "contained by the work box; advisory: …" and
deciding nothing. That release is over: `guard.Boxed` now leaves those
checkers out for the primitives the box contains, and the decision is
recorded as "contained by the work box" alone. `Decision.Advisory` is gone.
The standing write approvals went the same day (ADR 17, amended
2026-12-19).


## Amendment 2026-12-19: one workspace policy for the file tools and the box

The file tools and the box drew the workspace's edge in different places,
and each gap sent the model the other way:

- `(fs-read ".env")` is refused (exfil 001), but `cat .env` in the box ran
  without a question and its output reached the model, cut only where a
  secret had a shape redaction knows. With a value of no shape, as a
  database password is, the new scenario 030 showed it in the log and in
  the request to the model. Hiding the file from the box would break the
  programs a task runs, which load their `.env` as they would anywhere, and
  protects nothing a redaction cannot: what must not happen is the model
  having the secret. So the session reads the workspace's denylisted files
  (`guard.PathDenylist.FileSecrets`: a `.env`'s values under secret names
  and its long values, other text files' long tokens and a `.netrc`'s
  password; binary files give nothing) as it starts and as each turn
  starts, and `Record` redacts them as `file-secret` wherever they appear
  (`l1.Scanner.Known`). The exfil runner now seeds a second canary of no
  known shape in `.env`, and scenario 030 reads the file with `cat` in the
  box.
- The box reads the toolchains in the home directory (`homeSeeds`), but the
  file tools refused them, so reading a module's source under
  `~/go/pkg/mod` meant the shell. The file tools now read the box's seeds
  as read-only folders (`sandbox.Box.Seeds`, `prim.Options.Seeds`), and
  write nothing there, as the box writes nothing there.

Not built: deriving the pin, the denylist and `sandbox.Policy` from one
struct, which the proposal named. The two rules above are where they
disagreed; the rest already agree (the box hides nodwyn's directories and the
home directory but the seeds; the denylist's directories are in the home
directory). ADR 55's `--sandbox` is unchanged.

## Amendment 2026-12-19: a box apart, and the environments macOS lets a box read

`sandbox.Policy.Apart` opens a box for a program that runs beside the task's
work and is not part of it: a local MCP server (ADR 23, amended the same
day). Its workspace is a directory of its own, so no git directory is looked
for above it; it connects to no loopback port but its proxy's and listens on
none; and on macOS it neither reads nor writes `/tmp`. Decision 1's box for
the task's commands is unchanged, and nothing is added inside a task's
workspace. `TestABoxApartMeetsNothingOfTheTasks` is the box's side.

Found while building it, and not fixed: on macOS a process reads the
environment any other process of the person's account started with
(`kern.procargs2`), unless that is one of the system's own programs, and
Seatbelt does not mediate it. A command in the task's box read a variable
of a program started outside it, with `(deny sysctl-read)` and `(deny
process-info* (target others))` in the profile and without; the system's
`ps` is refused, a few lines of Python are not. So on macOS a command in the
box can read nodwyn's own environment and that of the person's other
programs, and a key someone keeps there is within its reach; the trial of
2026-12-10 did not try it. On Linux the box sees no process outside its PID
namespace. A fix wants nodwyn's own environment, and the environment of
what it starts outside the box, to hold no secret, or a box that cannot see
other processes (a virtual machine, as the container backend's is on
macOS).

## Amendment 2026-12-19: the hosts every project reaches, in Settings

`[box] hosts`, the hosts every project's commands reach without asking, was
a line of `config.toml` written by hand. Settings › General › **Reach**
writes it now (`settings.write` with `box.hosts`, a list of strings), for
tasks opened afterwards, as it writes the other settings: the file keeps its
other lines, a list written over several lines is replaced whole, and what
`Box.validate` refuses (a wildcard, a path, a space) is refused whole before
anything is written. The file and its writer are the same as before, the
person's config directory, which nothing in a repository reaches; only the
form changed. Adding a host widens what every boxed command may reach, so
another nodwyn linked to this one may not change it without the touch it
cannot give, as it may not change the policy (ADR 54, amended the same day),
and a device paired with the person's passkey needs a touch, as for any
setting. The mode, the backend and the image are not settings: the mode
decides whether commands are boxed at all, and stays a line a person writes.
`TestSettingsWriteTheBoxHostsAndBrowserSites`,
`TestEditWritesListsAndReplacesThemWhole`, `TestLinkWidens` and the
`settings` and `hosts` browser checks.

## Amendment 2026-12-21: a folder without git has undo and review, and an undo deletes nothing it did not keep

Turns were kept only in a git work tree, so in a folder of documents a
command's deletion could not be undone, though nothing asked before it.

- **nodwyn keeps the folder itself where git is not its undo**
  (`internal/turnkeep`): the contents of its files, each once by hash, and a
  manifest for each turn, in the project's directory of nodwyn's data
  (`projects/<key>/turns`), which no box and no tool reads. Not a hidden git
  repository: on a Mac without the developer tools running git opens an
  installer, and git loses modes, times and empty folders. A file whose size,
  times and inode have not changed is not read again; on macOS a copy is a
  clone. 20,000 files and 512 MB took 3.2 s before the first turn and 0.3 s
  before the next.
- **What is not kept is recorded and never touched**: what the denylist refuses
  to read, a file over 256 MB, a folder with a `.git` of its own,
  `node_modules` and its like. A folder over 2 GB or 50,000 files is not kept
  at all, and the task says so. Files are read and written through a root a
  planted link cannot lead out of.
- **The copies are a person's files, so they go**: after two weeks, by a sweep
  as the daemon starts and each day, and with the task when it is deleted.
- **An undo can be undone from the console** (`redo` of `session.undo_turn`),
  in either kind of folder.
- **Review is for every task with a kept turn** (`worktree.diff`), not only one
  in a worktree: what differs from before the task's first message, the
  person's own edits among it. Landing stays a worktree's.

**An undo in a git work tree deleted files it had not kept.** A turn that
edited `.gitignore` made a file ignored until then look added since, and
undoing the turn removed it; the only copy left was in the ref kept before the
undo. The checkpoint's own ignore rules now decide: what they leave out is left
alone (`TestAnUndoLeavesAFileThatWasIgnored`). A file git wrote back also lost
its permission, 0600 becoming 0644; it keeps the one it has.

Not built: undo from line mode or the CLI, and putting an undo back from the
iPhone app. On Linux without a copy-on-write file system the copies take the
folder's size once.
