# ADR 0067: The full-screen terminal client is removed

- Status: accepted; implemented 2026-12-19
- Date: 2026-12-19
- Amends: ADR 11 (the terminal stack has no client left), ADR 21 and ADR 30
  (the clients of the daemon)

## Context

nodwyn had five ways in over one daemon: the console (in a browser, the
desktop window and the phone's Home Screen), the iPhone app, the full-screen
terminal client (`nodwyn tui`), line mode and the other CLI commands. A
review on 2026-12-19 counted the gaps `docs/clients.md` recorded: the console
had 3 rows "not built", the TUI 22, and the page's whole "Not built" list was
the TUI catching up. Every console feature either reached the TUI later or
became another row there, and its 3.7k lines and 3.2k lines of tests were
kept in step with a protocol the console moved.

The way nodwyn is meant to be used is a headless server where the work
happens, directed from smaller computers through the console and the phone
(ADR 30, ADR 54, ADR 64). A terminal on the server is still useful for a
script or a quick look over ssh, and line mode does that.

## Decision

1. `nodwyn tui` and `internal/frontend/tui` are deleted, with `docs/tui.md`
   and the TUI's column in `docs/clients.md`. The bubbletea, bubbles and
   lipgloss modules leave the binary.
2. Line mode stays the terminal client, unchanged. What only the TUI had
   (`:model`, `:judge`, `:hosts`, `:undo`, `:attach`, `:earlier`, `:index`,
   `:plan`, `:budget`, `:workflows`, `:outbox` and its inspectors) is the
   console's; `nodwyn workflows`, `nodwyn outbox` and `nodwyn hosts` keep
   the command line's share.
3. No RPC method goes with it: every method the TUI called is also called
   by the console, line mode or the iPhone app.
4. The keychain unlock line mode shares (`unlockDaemon`) moves to
   `cmd/nodwyn/unlock.go`, its test with it.

## Consequences

- A person on the server's own terminal has line mode, and the console from
  any other computer; there is no full-screen view in a terminal.
- A client feature is the console's first and line mode's only when a script
  needs it, so `docs/clients.md` stops recording a second client's backlog.
- Earlier ADRs that describe the TUI are history; this record says it is gone.
