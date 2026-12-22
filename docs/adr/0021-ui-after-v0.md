# ADR 0021: The daemon, the protocol and the console

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-09-22
- The full text, with its amendments: `git show 5c98baef:docs/adr/0021-ui-after-v0.md`

The work was planned in four parts, and code and documents still use the names: U1,
tasks that resume from their logs; U2, the daemon and its protocol; U3, the graphical
client, which is the console; U4, several tasks at once and runs nobody watches. All
are built. How the console is reached is ADR 30, and working in it is ADR 35. The
terminal client that was the protocol's first user is gone (ADR 67).

## Rule

**The daemon owns the tasks**

1. Clients speak JSON-RPC to it over a Unix socket. A task goes on when its client
   goes away. A client is a front-end only: the guard, the log and the policy are the
   same whichever one is used (ADR 10).
2. **Whoever can connect to the socket has the person's authority.** The socket is mode
   0600 in a directory of the person's own, mode 0700, and only their own user is
   served. The kernel says which process connected, and that name is logged with each
   answer. A caller cannot supply its own.
3. **An ordinary answer is yes or no to one question.** Anything that lasts, such as
   binding a key to a host, has a method of its own, so a client cannot widen policy by
   the way it answers. An answer to a question that is over is refused.
4. **The log is the truth.** A client that reconnects reads what it missed from the log,
   up to a fixed point, and then follows live events. No client sends an operation again
   by itself after a failure. One that stops reading is disconnected, so it cannot hold
   up a task.
5. **A daemon never takes another's socket.** It removes one only when a connection to
   it is refused, which means that no process listens there. The check and the bind are
   made under a lock beside the socket. Without the lock, two daemons starting together
   could both find an old socket dead, and the second would remove the first's new one.
   The lock file is never deleted.

**A task that resumes**

6. Its log is locked by the one process writing it, and a line cut short by a crash is
   removed. A call with no recorded result is answered as "outcome unknown", since
   nothing can prove whether it took effect. It is never run again, and no turn restarts
   by itself.

**What the console shows**

7. Everything from a task is drawn as text, never as markup.
8. **Routine work folds; what matters does not.** Between two replies, calls, judge
   questions and token counts share one closed Activity row. Warnings, errors and a turn
   that stopped early stay in view, since nothing else says them. A failed call is
   counted on the row in red but does not open it: a command that exits 1 is routine. A
   call that was skipped is a note with its reason, not a failure.
9. **An error stays until it is dismissed.** A confirmation goes after four seconds.
10. **A page shows the control for the state it is in**, and keeps the rest in a menu.
11. The plan is a card under the latest message. In a tab it was out of sight whenever
    another tab was open.
12. A task's changes are read in the centre of the page. The side panel was too narrow.
    Comments go to lines of the current file.
13. **An estimate is marked ≈**, and is never added to a figure the provider reported. A
    figure nobody knows is shown as unknown, not as zero.
14. A shortcut must work from the message box without typing, moving the caret or
    selecting, and must not be one the browser or macOS uses. That rules out letters
    with Option or AltGr, arrows with Option or Shift alone, ⌘[ and ⌘], and ⌘ with a
    digit.
15. A notice on the desktop says that an answer is needed, never what about.

## Why

The core already sent every visible thing as an event on the stream the log records, so
a client is a new package and not a change to the core. A daemon was needed because a
task should outlive the window it was started from, and because a person wants to see
several.

The socket is a place where questions are answered, so it is the thing to protect.
Rules 2 and 3 are why no network listener speaks the protocol itself.

The console is served by the same program because a web page needs no build step and runs
wherever nodwyn does. A native window around it is a matter of packaging.

## Tried and dropped

- **Refusing any socket that already exists.** A daemon that was killed leaves its
  socket, so a service manager could not start it again.
- **Using `scheduler.lock` for this.** It belongs to a data directory, and two daemons on
  different sockets may share one.
- **A folder of documents having fewer tools and no Scheme.** The kind of folder no
  longer decides the tools (ADR 22).
- **Answers that approve a directory, or the rest of a turn** (ADR 17), and editing the
  file of standing approvals from the console.

## Known limits

- The protocol over TCP with a token was planned and is not built. Other devices use the
  console's own server, where they pair (ADR 30).
- The kernel's name identifies a process, not a person. Any program run by the same user
  can connect and answer.
- An unsent message is kept only in the browser tab. Loading the page again loses it.
- A daemon that removes a dead socket does not say so.

## When it changed

- 2026-09-30: the console was rebuilt around tasks, from a design made on a private
  canvas that is not in the repository. The tokens and typefaces in `style.css` are its.
- 2026-10-17: a daemon may start over the socket that a crash left (rule 5).
