# ADR 0064: The iPhone app

- Status: **accepted**, as it stands on 2026-12-26
- Date: 2026-12-01
- The full text, with its amendments: `git show 5c98baef:docs/adr/0064-the-iphone-app.md`

## Rule

1. **A SwiftUI app in `ios/`, a client of the console's bridge.** It opens the same
   socket and calls the same methods as the page. It offers a control only when `hello`
   lists its method, so the bridge decides what the phone may do (ADR 30), and the app
   needs no rule of its own.
2. **It pairs as a browser does**, with an invitation and a name. It keeps the sign-in in
   the iOS keychain, for this phone only, never synced, and keeps no cookie jar. Several
   consoles may be paired, and one is shown at a time.
3. **It directs work, and most setup stays in the console** (`docs/clients.md` lists what
   it can do). A photo, unless it is a GIF, is drawn again before it is sent, so its
   location and other metadata do not reach the model.
4. **The transcript is the console's.** `Transcript.swift` is a port of `transcript.js`,
   with the same folds, words and counts, so a task reads the same in both.
5. **The connection behaves as the console's**, and no request is sent twice.
6. **It is built and installed outside nodwyn's releases.** The builder's own team signs
   it, and it installs on phones registered with that team. The repository names no
   team, device or host. `mac.yml` builds it unsigned, runs its unit tests
   and drives it end to end in the simulator, against a real daemon and console on the
   same Mac (`ios/scripts/phone.sh`). A release requires these checks of the
   console and daemon (ADR 42). A change in `ios/` runs both scripts before it lands.
7. **It signs in with the person's passkey where the console names the app**
   (`--apple-app TEAMID.BUNDLE`) and the app was built for that host. The phone is then
   the person's device, and changes setup after a touch. Elsewhere it only answers.
8. **Typing redraws only the reply box**, never the conversation. The conversation is
   laid out whole and never lazily, and opens on its latest 30 entries, which bounds the
   work.
9. **Not built:**
   - notices while the app is in the background;
   - schedules, kept versions, providers, credentials, connected tools and policy
     files, which are the console's;
   - a console's linked hosts (ADR 54);
   - Swift checks in `make validate`, which runs where there is no Mac.

## Why

- **The owner asked for a native app** and had the developer account and signing team
  that ADR 52 did not want to require. Whoever does not build it uses the web app.
- **The bridge is already the boundary for a phone.** It pairs devices, refuses what an
  invited one may not do and records each answer as `via web:NAME`.
- **Naming the app grants nothing.** iOS lets an app ask for a host's passkeys only when
  each names the other, so the console serves a file naming the apps its starter listed,
  and none without the flag. The person still touches the passkey, and the console still
  checks the answer. Whoever starts the console writes that list, and the passkeys are
  theirs.

- **A lazy list froze the app.** SwiftUI's `LazyVStack`, near its end, was laid out
  again without end when a question or a reply arrived, and the app stopped answering.
  Telling it where to scroll in other ways moved the freeze and did not remove it. An
  ordinary stack of every entry took over twice as long to take a message at 80
  messages, so the page shows the latest ones.

- **The end-to-end run is in `mac.yml`'s one iPhone job.** It was left to a person, because
  GitHub's Macs are often not to be had. A step in a job that already has a Mac waits for
  no other, and nothing else checks the app against a real console.

## Known limits

- It is a second client to keep in step. A change to an event, a question's answers or
  what the console shows a task needs the same change in `ios/`.
- Background notices need Apple's push service and the builder's own key. The web app has
  them (ADR 52).
- A host the internet cannot reach, such as a tailnet name, works with passkeys only in a
  development build with iOS's Associated Domains Development on.
- Plain http is allowed to any address, for consoles on a VPN. The pairing screen says
  that the network must do the encrypting.

## When it changed

- 2026-12-23: CI runs the end-to-end test.
- 2026-12-19: reviews, attachments, Undo this turn and the unit tests were added.
