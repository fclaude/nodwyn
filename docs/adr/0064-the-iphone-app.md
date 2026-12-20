# ADR 0064: The iPhone app

- Status: accepted; §1–§8 implemented 2026-12-01; §9 not built, but for
  attachments, the review of a worktree's diff and Undo this turn (amended
  2026-12-19)
- Date: 2026-12-01
- Amends: 52 (a native app beside the web app on the Home Screen)

## Context

ADR 52 made the console a web app a phone adds to its Home Screen, and
weighed a native shell then: a store listing, an Apple developer account,
signing for every release and push keys somebody holds. On 2026-12-01 the
person asked for the real app, built from the console's screens, installed
on their own iPhone from a link. They have the developer account and the
signing team already (another app of theirs is built and installed the same
way), so the costs ADR 52 named fall on someone who chose to carry them, and
none falls on a person who hosts nodwyn and never builds the app.

The console's bridge (`internal/frontend/web/server.go`) is already the
boundary a phone talks through: it pairs devices by invitation, keeps their
sign-in as a cookie, refuses what an invited device may not do, removes
those methods from `hello`, and records each answer as `via web:NAME`. A
client that speaks to the bridge as the page does needs nothing new from
the daemon or the bridge.

## Decision

1. **A SwiftUI app in `ios/`, a client of the bridge.** It opens the
   console's socket (`/socket`) with the Origin the console expects and its
   sign-in, says `hello`, and calls the same JSON-RPC methods the console
   does (protocol.md). It asks for no method the console does not offer,
   and it offers a control only when `hello` lists its method, as the
   console's `conn.has` does, so an invited device sees what the bridge
   lets it do and nothing else. No Go code and no protocol change.
2. **It pairs as the console's pairing page does.** The person types the
   console's address, or pastes an invitation link (`/#invite=CODE`), and
   names the device; `POST /pair` returns the device's cookie, which the
   app keeps in the iOS keychain (this device only, never synced or
   restored elsewhere) and sends itself, keeping no cookie jar. A console on
   this computer's loopback address takes its pairing code instead and
   returns the run's session (ADR 30, amended 2026-10-19), which only a
   simulator on the same Mac reaches. Several consoles may be paired; one
   is shown at a time.
3. **It replicates the console's screens on a phone:** the top bar with
   the count of what needs you, the drawer of tasks by folder, Home (Needs
   you with Review and Allow once, the ask bar with the model and approvals
   pickers and the worktree switch when the bridge offers them, the
   folders, running and finished tasks, answers waiting to be posted), a
   task (its heading and state, Stop, Resume, rename, close, archive,
   delete, the conversation, the plan, the question it waits on, spend,
   turn time and context, the reply box that steers or queues while a
   response runs, the changes of a worktree), Workflows (pause, resume,
   check now), Search (ADR 51), Settings (read-only) and the paired hosts.
   It uses the console's colours, light and dark, and its typefaces, under
   their licences. The choices a person makes on the console are made here
   too, each offered when `hello` lists its method: a new task's model and
   effort, judge and who answers its commands; an open task's model and
   effort, judge, approvals, Don't ask and limits; and in Settings the
   approvals, the judge, the timeouts, the default model, unlocking the
   keychain, and inviting and revoking devices. Providers, models,
   credentials, MCP servers and workspaces are still set up in the console.
4. **The transcript is the console's.** `Transcript.swift` is a port of
   `transcript.js`: reads fold into "Looked around", writes into "Edited",
   commands into a run, routine work behind "Activity", with the same words
   and counts, so a task reads the same in both. Questions are the
   console's ask cards (`prompts.js`), answered with the same methods and
   parameters. The task follows protocol.md's catch-up order (subscribe
   with `latest_run`, read the rest of the fixed prefix, then what arrived
   live).
5. **The connection behaves as the console's.** A dropped socket fails
   every request waiting on it, which is never sent again, and is made
   again after a wait that doubles from a second to thirty; a revoked
   device (1008) goes back to pairing and a daemon that is not running
   (1013) is tried every five seconds at the most. Coming back to the
   foreground connects at once, or asks a socket that looks live to
   answer, as the console does when a page is shown again.
6. **It is built and installed outside the repository's release.**
   `ios/scripts/build.sh sim` builds for the simulator; `adhoc DIR` signs
   an ad hoc build with the builder's team (`NODWYN_IOS_TEAM`) and bundle
   identifier (`NODWYN_IOS_BUNDLE`), and writes the package, its manifest
   and an install page for the https address it will be served at. The
   repository names no team, no device and no host; the Xcode project is
   generated from `ios/project.yml` and not committed. An ad hoc build
   installs only on the iPhones registered with that team before it was
   built.

7. **The app signs in with the person's passkey** (ADR 30), with the
   console's own endpoints (`/passkey/options`, `/register`, `/assert`), so
   a phone is the person's device as a browser signed in with the passkey
   is: it makes a passkey with an invitation from the terminal or from the
   person's device, signs in with a passkey the person already has for that
   console (synced to the phone), and gives the touch a setup change waits
   for. iOS lets an app ask for a host's passkeys only when both name each
   other: the console serves `/.well-known/apple-app-site-association`
   naming the apps its starter listed with `nodwyn ui --apple-app
   TEAMID.BUNDLE` (and `nodwyn app`), and nothing without the flag; the
   app is built with the host in its associated domains
   (`NODWYN_IOS_PASSKEY_HOSTS`). The file grants nothing: it says which app
   iOS may let ask, the person still touches the passkey, and the console
   still checks the answer. It is written by whoever starts the console,
   who is the person whose passkeys it names (AGENTS.md, a file the host
   reads). A host the internet cannot reach (a tailnet name) is associated
   only in iOS's developer mode, where the phone fetches the file itself:
   a development-signed build (`build.sh device`) and, in the iPhone's own
   settings, Developer, Associated Domains Development on.
8. **Typing redraws only the box.** What is typed is the box's own state,
   never the page's, and a reply's Markdown is read once, so a keystroke
   does not lay out the conversation again.

## 9. Not built

- **Notices while the app is in the background**, which need Apple's push
  service and keys someone holds (ADR 52 §6).
- **Schedules, providers and models, credentials, MCP servers, workspaces
  and the policy files**: the console does these; the app says to use it.
  Attachments and the review of a worktree's diff with comments were built
  on 2026-12-19 (amendment below).
- **Several hosts in one list** (ADR 54): the app shows one console at a
  time; that console's linked hosts are not shown.
- **Tests run by `validate`.** The app is checked by building it and
  driving it in the simulator against `test/browser/demo` (`ios/README.md`);
  no Go test covers Swift, and `make validate` does not build it. The
  bridge's association file has a Go test. Since 2026-12-19 the model has
  unit tests of its own, run by `ios/scripts/test.sh` (amendment below),
  still outside `validate`.

## Consequences

- A second client of the bridge to keep in step: a change to an event's
  shape, a prompt's answers or what the console shows a task wants the same
  change in `ios/`, and docs/clients.md records what each can do.
- The person installs from a page they host; nothing is published to a
  store, and a new phone is registered with the team before the next build.
- Plain http to another address is allowed by the app, as by a browser, for
  a console reached over a VPN (`--listen 100.x.y.z`); the pairing screen
  says that the network must encrypt it.

## Amendment 2026-12-19: directing work from the phone

The person directs a headless host from smaller computers, the phone
among them, so what a person away from the desk does to steer a task
comes to the app ahead of setup, which stays with the console. Each is
built on a method the bridge already grants a device that answers
(`tierAnswer` in `server.go`), so a device paired by invitation has them
too, and no Go code or protocol changes:

1. **A review of a worktree's changes.** The task's Changes (its **⋯**
   menu) takes a comment on a line of the diff (tap it) or on a whole file,
   kept on the task until sent, and **Send review** sends them as one
   message with an optional note (`worktree.review`), as the console's
   Review does: by the line of the file as it is now, never with the line's
   text, and not while the task works, which the daemon would refuse. The
   diff's rows are read by `DiffRow.parse`, the console's `parseDiff`.
2. **Attachments.** The reply box's paperclip chooses photos from the
   library or files from Files, uploaded before the message to the bridge's
   `POST /attach` with the device's sign-in, as `attach.js` does, to an
   open task that is not working. A photo is drawn again, as PNG when it
   was one and as JPEG otherwise, so where it was taken and the rest of its
   metadata does not reach the model; a GIF goes as it is. An image's
   upload waits for its confirm, which the page answers meanwhile; the app
   waits as long as the bridge does (twelve minutes).
3. **Undo this turn** (ADR 65) under the message a `turn.snapshot` names,
   after a confirm that says what it does, with the result the daemon's
   `policy.result` gives, as the console's. The transcript also says the
   work box's connections (`box.egress`) as the console does.

Kept versions and restoring them, schedules and notices in the background
are still not built: the first two are rarely what a person away from the
desk needs, and notices need the push service §9 names.

The model has unit tests (`ios/NodwynTests`, XCTest, hosted by the app in
the simulator, `ios/scripts/test.sh`): the JSON readings the screens rely
on, the transcript drawn from session logs the demo daemon wrote and from
live events in the schema's shapes (Undo's `turn.snapshot`, `box.egress`,
a streamed reply), the diff's rows and lines, the review's and the
upload's requests, the bridge's answer, and a photo's metadata dropped.
The `worktree.review` request is checked against
`docs/protocol.schema.json`, which the test bundle carries, so a change to
the daemon's contract that the app does not follow fails there. They are
not run by `validate`, which builds no Swift.

CI builds the app for the simulator and runs these tests on a macOS
runner (the `ios` job in `.github/workflows/ci.yml`), with the scripts a
person runs, unsigned and with no secret, under the workflow's read-only
permission. A release calls `ci.yml` but skips that job, since the app is
not part of a release (§6).
