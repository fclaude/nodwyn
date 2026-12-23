# ADR 0054: Several hosts in one window

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-10-18
- The full text, with its amendments:
  `git show 5c98baef:docs/adr/0054-several-hosts-in-one-window.md`

## Rule

1. **A host is another nodwyn this computer is linked to.** Linking pairs this computer
   with that host's console as a device (ADR 30), using an invitation made there.
2. **The link's token is a key in this computer's keychain**, bound to the host's name,
   for GET and POST, as the cookie. It goes through the same check as a model's key.
   `hosts.toml` keeps names and addresses and nothing secret. An address changed there
   is sent no token, because the binding names the host.
3. **The daemon relays.** It dials the host and carries messages both ways, so the page
   never sees the token.
4. **The page keeps one origin**, with one socket per host through this computer's
   bridge. This computer's browser and the person's passkey device may use the links. A
   device that only answers may not.
5. **The host decides what the link may do**, as below. There are two kinds:
   - **Owner access** comes from `nodwyn devices invite`, from an invitation made after a
     passkey touch, or from authorising an existing link at the host. It needs https or
     loopback. Access that came from a passkey ends when that passkey is removed. Access
     that the terminal gave ends when the device is revoked.
   - **Tasks only** comes from `nodwyn devices invite --tasks-only` or from any plain
     invitation. A link is never promoted silently.
6. **Unlinking** asks the host to forget this computer, then forgets the token, its
   bindings and its line, and says when the host could not be told.
7. **The window groups tasks by host**, folded at first, under one Needs you. Runs on
   chooses where a new task starts. The page that links
   them is **Computers**: in the console "host" is a network address, in the protocol and
   here it is still a linked nodwyn. A linked host's Settings are read and saved there.
   This computer's locked keychain is always shown, because every link needs it.
8. **Notices are per host**, in the same fixed words.
9. **Not built:** a phone that reaches every host through one of them, and linked hosts
   in line mode.

| On the host | Tasks only | Owner access |
|---|---|---|
| Read, start, steer, answer and stop tasks, attach files, turn "Don't ask" off | Yes | Yes |
| A task's model, judge, helpers, limits and schedule, a key the model asks for, unlocking the keychain | No, but it may add or lower a limit | Yes |
| Limits, timeouts, the models listed, the default model and judge, approvals, uploads to Google Docs | No | Yes, with no touch, unless the host was started with `--no-link-settings` |
| The policy, the judge's tuning, `box.hosts`, `browser.sites` | No | No |
| Providers, credentials, connected tools, folders, trust, deleting tasks, devices and invitations | No | No |
| Turn "Don't ask" on | No | No |

## Why

- **A link's token is trusted less than a device with a passkey**, because it is kept on
  another computer and a link cannot touch a passkey. The touch is what a stolen token
  lacks. A link therefore never holds one, whatever it has changed. The first version
  let a settings change renew a touch, and the link then had every setup method.
- **The line is drawn at what widens a task's reach.** A provider's address or key, the
  policy and the hosts a box or browser may reach decide where content goes, so they
  wait for a touch at the host. The default model and judge are chosen among those the
  host already has, which a link could already do for each task.
- **Approvals and uploads are the link's by the owner's choice**, although a stolen token
  could loosen them. The second click the window asks for stops a mistake, not a thief.
  What bounds a thief is that the bridge refuses a link "Don't ask" on. The daemon does
  not, since it does not count an owner's link as a device.
- **A link makes no invitation**, because a browser it paired would keep its access after
  the link was revoked.
- **`--no-link-settings` is a flag, not a setting**, so that a link that changes settings
  cannot change it.
- **A terminal's invitation gives owner access.** It could already make an owner's passkey
  in a browser, so requiring one for a link was only ceremony.

## Tried and dropped

- **The page talking to each host itself.** A console refuses other origins, its cookie is
  same-site, and a passkey belongs to one host's name.
- **The token in a file.** Any command the person approved could have read it, and it
  works from anywhere while it is used.
- **Approving a link by matching words.** The invitation already proves that the other
  host's person let this computer in.
- **A link that touches a passkey.** A page here cannot ask for another host's passkey,
  and a key the link made itself would prove only what the token does.
- **Every setting open to a link.** It was built and narrowed the same day, for the
  reason given first under Why.

## Known limits

- A link is as strong as the keychain that holds it. Whoever reads that keychain can act
  as this computer on the host, within the table, until the host revokes the link.
- An owner's link may also use the links that the host itself has. The window does not
  offer this.
- A linked host shows only while this computer's daemon runs.
- The checks run two daemons on one computer. Two computers, https between them and a
  proxy that ends TLS were not checked when this was recorded.

## When it changed

- 2026-10-18: links built, without settings.
- 2026-10-23: a link that is the person's changes the host's limits, models and default
  model; `--no-link-settings`. That day's §4, which code cites, keeps devices and the
  rest of setup refused to every link.
- 2026-10-30: the default judge, the approvals and Google Docs uploads became the link's.
- 2026-12-19: `box.hosts` and `browser.sites` were refused to a link.
