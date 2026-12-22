# ADR 0030: One app, three ways to reach it: desktop, browser, phone

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-09-30
- The full text, with its amendments:
  `git show 5c98baef:docs/adr/0030-one-app-three-ways-to-reach-it.md`

## Rule

1. **Every client reaches tasks through a daemon.** `nodwyn app` and `nodwyn chat`
   use the daemon on the default socket, or start one in their own process when none
   answers. Closing the app ends its tasks only when it owns the daemon, and they
   resume later from their logs.
2. **The window is the console.** A build with the `webview` tag opens it in a window
   of its own (ADR 44), and the default build, without cgo, in the browser.
3. **This computer pairs with a launch ticket**, good once and for a minute, carried
   in the address's fragment, which browsers send to no server. A console on loopback
   alone also takes the pairing code it prints. The page keeps the sign-in, a random
   token good for one run of the console, in its origin's storage. It is not a cookie.
4. **Another device pairs with an invitation and a name.** A console started with
   `--listen`, `--name` or `--acme` prints no pairing code and takes none. An
   invitation is 100 bits, good once and for ten minutes, and never takes the name of
   a device already paired. Answers are recorded as the bridge's kernel identity
   followed by `via web:NAME`.
5. **What a device may do depends on who proved to be there**, as in the table. The
   bridge decides it (`tierOf` and `access` in `internal/frontend/web/server.go`), and
   the daemon also refuses an invited device what the table's second row names.
6. **One console serves every screen**, the phone's included (ADR 52).

| | This computer's console | Invited device | Device with the passkey |
|---|---|---|---|
| Read, start and steer tasks, answer, stop, turn "Don't ask" off, add or lower a limit | Yes | Yes | Yes |
| Choose the model, judge and helpers, raise a limit, set a schedule, give a key the model asks for, unlock the keychain, turn "Don't ask" on where Settings offers it, start a run nobody watches (ADR 18) | Yes | No | Yes |
| Setup: settings, providers, credentials, connected tools, folders, policy and bindings, devices, deleting a task | Yes | No | After a touch |
| Trust a project's startup code (ADR 45), authorise a linked computer | No | No | After a touch |
| Invite a device that only answers | Yes | Yes | Yes |
| Invite a device that may make a passkey | No | No | After a touch |
| Evaluate Scheme | No | No | No |

7. **The person is a passkey**, over https or at a `localhost` name. The first comes
   from `nodwyn devices invite` at the terminal. A touch lasts 15 minutes after the
   device's last setup action, and restarting the console forgets it. Removing a
   passkey leaves its devices able only to answer. The last one cannot be removed.
8. **A device in use stays signed in.** Its cookie is renewed for 90 days at each load
   and connection, and a device unused for 90 days is forgotten. `devices.toml` holds
   only hashes and public keys, so the file pairs nothing.
9. **A dropped page comes back by itself**, and nothing is sent twice. It never reloads
   itself: after an upgrade a banner offers Reload, because a reload loses drafts, which
   are never written to the browser's storage.
10. **Slow work is done outside the daemon's lifecycle lock** (`server.slow`), so a key
    derivation or a call to a provider does not hold up another client's answer.
11. **A task's folder is never** the whole disk, the home directory, or one that holds
    or lies inside nodwyn's own directories or a credential directory.

## Why

- **One process shape keeps every guard path the same**, for people who never open a
  terminal and for an owner who answers from other machines.
- **An invited device is trusted with answers, not with policy.** That limits the
  console, not the authority: a device that may approve a command can run commands as
  you. Invite only devices you would hand a terminal.
- **A pairing code did not suit a server nobody sits at.** It stayed in the journal and
  paired any number of devices, and through a forward to loopback it gave every setup
  method (a run on 2026-10-17).
- **Setup needs a touch, not only a sign-in**, because a stolen cookie or token has no
  passkey to touch.
- **This computer's sign-in is no cookie**, because a browser sends a loopback cookie
  to every port, so a task's dev server could have used the console.
- **This computer's console makes no passkey and grants no trust.** An audit on
  2026-10-19 used its cookie alone to register a passkey, which outlasted the console,
  and to trust a repository's code. The refusal stays now that the cookie is gone, so
  that no other leak of the sign-in gives lasting access.
- **The daemon does not check a device's claim.** A process of the same user that claims
  nothing already has every method.

## Tried and dropped

- **A VPN's identity in place of a passkey.** Not everyone has one, and it names a
  machine, so any program on that laptop would speak for the person.
- **A random `*.localhost` name to keep the cookie.** Not every webview is known to
  resolve it, and there the page would not load.
- **The ticket handed over in a private file.** A sandboxed browser may be unable to
  read it, and the console would silently fail to open.
- **The first passkey from this computer while none exists.** The first to register
  wins, and a server on loopback could be first.
- **Line mode running its own session.** It held the log, so nothing else could open the
  task.

## Known limits

- Script running on the console's own origin can read this computer's sign-in. The
  console allows only its own scripts and shows session content as text.
- A device's sign-in is still a cookie for the console's host name. Another HTTP
  service on that name receives it, and without TLS it crosses the network in clear.
- Another user of the computer can read the launch ticket in the process list and spend
  it first. On a shared computer, use `--no-open` and the pairing code.
- `--acme` was never tried against a real certificate authority.
- The macOS app is not notarised, so its first launch needs Open Anyway in System
  Settings. Native Windows is not supplied (ADR 60).

## When it changed

- 2026-10-16: this computer's cookie held a token for the run, not the pairing code; the
  console kept its port between launches; slow work left the lock.
- 2026-10-17: invitations, passkeys, the touch, the 90 days, the audit lines and
  `--acme`; pages reconnect and say when nodwyn was upgraded; line mode became a client
  of the daemon and refuses `--url`, a server nobody had set up.
- 2026-10-19: this computer's console makes no passkey, and its sign-in stopped being a
  cookie.
- 2026-12-22: a run nobody watches may be started here, and with the passkey (ADR 18).
