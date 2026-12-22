# ADR 0048: A terminal for the model

- Status: **accepted**, as it stands on 2026-12-22 (it began as an experiment that was
  off by default)
- Date: 2026-10-14
- The full text, with its amendments: `git show 5c98baef:docs/adr/0048-experimental-terminal.md`

## Rule

1. **Every session has a terminal**: `term-open` runs a program on a pseudo-terminal,
   and five more tools type, press keys, read the screen, wait and hang up. The model
   reads the screen as text.
2. **What is typed is not checked; the work box contains it** (ADR 65). In the box,
   opening a terminal asks nothing. With the box off it is a shell with the person's
   privileges, so `term-open` asks once, and its question says so.
3. **tmux is the session's own.** Its socket is in a private directory. On Linux that
   is the box's own `/tmp`, and the server ends with the box. On macOS, and with the
   box off, closing the session ends the server by naming its socket, and only if
   that socket exists.
4. **Where a person answers, only `term-open` is offered at first.** The other five come
   with the request after the model calls it, for the rest of the session. A
   session nobody answers has all six (`lean-tools`, ADR 32).
5. **The emulator stays out of the core.** The primitives use an interface
   (`internal/termemu`); the adapter over the Charm library is
   `internal/frontend/termvt`, which `cmd/nodwyn` links in. The boundary lint of ADR 10
   was not changed for it.
6. **Terminal calls have their own count.** Pressing `Down` four times is how one moves
   down a file, so successful calls are not repeats. A turn ends at 150 with no other
   tool between.
7. **A terminal cannot hold up the daemon.** At most three are open, a send that
   the program does not read fails after five seconds, and a panic in the emulator
   ends that terminal alone.

## Why

- tmux, neovim, `less` and most REPLs do not work over the pipes of `shell-start`, and a
  full-screen program writes escape codes rather than a screen.
- The owner asked for it without guards, to see what it was worth. Checking each key
  was never a sensible control: what makes unchecked typing defensible is that the
  kernel limits what the program reaches. Once the box did, the owner made the
  terminal a tool of every session.
- The six tools are 4.7 KB of every request, a fifth of the tools in a session a person
  answers. Offering five of them later costs one re-reading of the
  conversation, and only in a session that uses a terminal.
- Naming the tmux socket matters. Given a `TMUX_TMPDIR` that no longer exists, tmux
  falls back to `/tmp/tmux-UID`, the person's own server. Closing a session twice ended
  that server and the work in it.

## Tried and dropped

- **`[experimental] terminal`**, the switch it was behind: the line still loads and
  nothing reads it.

## Known limits

- The screen is plain text. A menu entry marked only by colour, or a selection, is
  invisible to the model.
- There is no resizing after the start, no mouse and no bracketed paste, so an editor
  with auto-indent mangles pasted code.
- The person has no live view of a terminal in any client.
- A test run in a terminal does not count as one for the loop.
- The limit of 150 calls is a guess, and what the terminal is worth has not been measured.

## When it changed

- 2026-10-22: closing the set names the tmux socket.
- 2026-12-10: the terminal runs in the work box.
- 2026-12-19: every session has it.
- 2026-12-21: five of the tools wait until a terminal is asked for.
