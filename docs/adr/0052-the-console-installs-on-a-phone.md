# ADR 0052: The console installs on a phone as a web app

- Status: accepted; §1–§5 implemented 2026-10-17; Web Push (§6) built
  2026-12-21, below;
  several hosts in one app built as ADR 54
- Date: 2026-10-17
- Amends: 30 (the phone view becomes an app on the Home Screen)

## Context

The person wants nodwyn always on, on a server, and to use it from any
computer and from a phone (ADR 30's `nodwyn ui --listen`). A phone already
reaches the console in its browser: it pairs with the code and a name, and
answers as `via web:phone`. Asked how to make that a phone app, we weighed
four ways on 2026-10-17:

- **A web app the console serves** (a manifest and a service worker): no
  store, no signing, no second code base. A phone adds it to the Home Screen
  and it opens full screen. An iPhone shows notifications only to such an
  app (iOS 16.4 and later), and only through its service worker.
- **A native shell around the same pages** (Capacitor): a store listing, an
  Apple developer account, signing for every release, and push through
  Apple's and Google's services with keys someone has to hold. For a tool
  people host themselves, nobody is in place to hold them.
- **Wails' mobile targets** (ADR 44 chose Wails v3 for the desktop): not
  stable at the pinned beta.
- **Tauri's mobile targets:** a Rust tool chain beside Go's, for the same
  window on the same pages.

The console already lays itself out for a phone (ADR 30 §6), and every
notice it shows is the fixed "nodwyn needs your answer". But Android's
Chrome refuses `new Notification` on a page and requires a service
worker's `showNotification`; an iPhone's Home Screen app has only the
latter. So on a phone the console's notices never appeared.

## Decision

1. **The console is an installable web app.** The bridge serves a manifest
   (`manifest.json`: name, `standalone` display, the console's dark
   colours, start at `/`), its icons (`icons/`: an SVG and PNGs at 180, 192
   and 512 pixels, the 512 one also maskable) and a service worker
   (`sw.js`), all from the embedded assets, like the rest of the page. The
   page links the manifest, the Apple touch icon and the theme colour.
2. **The service worker handles no fetch.** It caches nothing, so no task,
   prompt or diff is ever kept in a cache, and every request still reaches
   the bridge and its host, origin and pairing checks as before. It is
   there to make the console installable and to show its notices.
3. **Notices are shown through the service worker when one is
   registered,** with the same fixed text, the task's tag, and the task's
   id as data that is never shown. A click on one focuses an open console
   and opens that task, or opens the console at that task. Without a
   service worker, a notice is shown as before. A prompt that stops
   waiting closes its notice either way.
4. **An app and its notices need a secure page:** https (`--tls-cert`, or a
   proxy that ends TLS, `--name https://NAME`) or this computer's loopback.
   Over plain http to another address the console works as before but
   neither installs as an app nor shows notices; Settings › This browser
   says why, and on an iPhone or iPad it says to add nodwyn to the Home
   Screen first. Its notification switch is called Notifications, since it
   is no longer only a desktop's.
5. **The page keeps out of the screen's edges.** The page already asks for
   the whole screen (`viewport-fit=cover`); in an app on the Home Screen
   nothing else keeps the composer from the home indicator, so the page
   and the phone's task drawer are padded by the screen's safe areas, which
   are zero on a desktop.

## 6. Not built

- **Web Push** (built since, differently: the amendment of 2026-12-21), so
  that a notice arrives while the app is closed. The bridge
  would send a fixed, encrypted notice through the push service of the
  phone's browser (Apple's, Google's or Mozilla's), which is an egress
  decision of its own, with its keys in the keychain.
- **Several hosts in one app**, the design canvas of 2026-10-17: tasks of
  this computer and of an always-on host side by side, and a phone that
  reaches every host through one. The first is built as ADR 54 (2026-10-18);
  the phone's home host is not.
- **Pairing without the code,** which the remote-first trust proposal of
  2026-10-17 covers.

## Consequences

- No store and no signing: an update of nodwyn updates the app, since the
  page and its worker come from the bridge. The worker is fetched again on
  every load (`no-store`), and takes over at once.
- An app on an iPhone's Home Screen keeps its own storage, apart from
  Safari's, so a phone paired in Safari may have to pair again in the app.
  This was not tried on a device.
- The safe-area padding and the install itself were not tried on a phone:
  Chromium's checks see insets of zero and cannot add an app to a Home
  Screen.

## Amendment 2026-12-01: a native app beside the web app

The person asked for a native iPhone app, and holds the developer account
and the signing team this ADR said someone would have to hold. ADR 64 builds
it as a client of the same bridge, signed ad hoc with the builder's team and
installed by the builder; nothing here changes. The web app stays what a
person who hosts nodwyn without building the app installs. The native app
signs in with the person's passkey only where the console names it
(`--apple-app`, ADR 64 §7); elsewhere the web app is the phone's way to
change setup.

## Amendment 2026-12-21: notices while nodwyn is closed

A notice came only while a page was open, and a phone puts a page to sleep
moments after it is put away, so in practice a phone was told nothing. A
paired browser can now be told by Web Push: a question, and if the person
chooses, a task that finished.

1. **The daemon sends, not the bridge** (as §6 had it). The daemon alone
   knows every task and every window, whichever bridge a window came through,
   and it runs when no console does. The bridge keeps the subscription, since
   the paired devices are its own.
2. **It is standard Web Push, with Go's standard library:** RFC 8030, the
   encryption of RFC 8291 (checked against that RFC's example), and VAPID,
   RFC 8292. There is no relay of nodwyn's and no account to hold.
3. **The words are fixed and the browser's.** The message says a kind and a
   task's id, both encrypted for the one browser; the service worker holds
   the words: "nodwyn needs your answer", "A nodwyn task has finished", and
   the daemon's own "nodwyn can't run a scheduled task" (ADR 53 §11) when
   locked keys hold one back. The push service learns that this nodwyn told
   this browser something, when, and from which network address. It learns
   no kind: every message has the same length and urgency. It is told the
   project's public address as the contact VAPID asks for, never the
   person's or their host's.
4. **It is asked for in each browser, and belongs to the paired device.**
   Turning on Settings › This browser › Notifications there subscribes it;
   finished tasks are a second choice, off at first. A browser that had
   notices on before this is not subscribed until its person says so, since
   a push service then learns something. The subscription is part of the
   device's entry in `devices.toml`, so a revocation, and 90 days without
   use, end it, and so do turning it off and a push service's 404 or 410.
   This computer's own console is offered none: it is no paired device, and
   the daemon's desktop notices are its (ADR 53 §11). Another nodwyn linked
   to this one is none either (ADR 54), and a read-only console changes
   nothing, this included.
5. **Nobody is told of what they are looking at.** A connection and its
   subscriptions outlive the moment a phone is locked, so neither says that
   anybody is looking. Each window says what it shows and whether it is in
   front of the person (`session.showing`), when that changes. A task that
   any window shows is told to no device, and a device with nodwyn open in
   front of the person is told nothing, since the page shows what waits. A
   client that never says (a terminal, the iPhone app) shows the task it is
   subscribed to. A question is told once. A finished notice is for a turn of
   the conversation or a schedule that ended by itself: not one a person
   stopped, and not the turns that read a policy or restore a file.
6. **A subscription's address is a stranger's word.** The page writes it,
   from what its browser gave, and any device that only answers may send one;
   the daemon would then post wherever it says, its own network included. So
   only the push services of the browsers there are are taken, over https at
   the usual port: `web.push.apple.com`, `fcm.googleapis.com`, and names
   under `push.services.mozilla.com` and `notify.windows.com`. It is checked
   when it is made and again before each message, since a file can be
   changed. No redirect is followed, a request ends after ten seconds, a few
   kilobytes of an answer are read and none is shown to anyone, and a failure
   of the network or the service is tried twice more. What a page can gain is
   a message, encrypted with keys it chose, at a push service.
7. **The VAPID key is a file, `push-key.pem`, not in the keychain.** Locked
   keys are one of the things worth telling, and a daemon started at login has
   them locked. The file is 0600 beside `devices.toml`, in the directory a
   task's file tools never reach, and its name is on the credential denylist
   too. Whoever stole it and `devices.toml` could show the person nodwyn's
   fixed notices at will, naming any task, which opens nodwyn at a task that
   may not exist. They could read no notice and no task, sign in as nobody,
   and show no words of their own; the key alone sends nothing. Deleting it
   makes another, and each browser subscribes again when nodwyn is next
   opened in it.

Limits, known: a page that dies without a word (a phone that loses its
network with the task on the screen) counts as showing the task until the
bridge's ping finds out, up to 90 seconds. A question answered elsewhere
leaves its notice on a closed phone until nodwyn is opened there, since a
push that shows nothing costs a browser its subscription. Tasks of a linked
host are not told through this computer; the phone pairs with that host for
them. The native iPhone app (ADR 64) needs Apple's own push service and its
builder's key, and still has no notices; the web app on the Home Screen has
these.

Checked: `internal/push` (the RFC's example, the hosts refused, no redirect,
the retries), `internal/frontend/rpc` (`push_test.go`: once a question, not
while shown, a turn stopped or watched, locked keys), `internal/frontend/web`
(`push_test.go`: a real daemon and bridge and a fake push service that
verifies and decrypts), and the `push` browser check. Not checked: delivery by
a real push service to a real phone.
