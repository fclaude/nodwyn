# ADR 0052: The console installs on a phone as a web app

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-10-17
- The full text, with its amendments:
  `git show 5c98baef:docs/adr/0052-the-console-installs-on-a-phone.md`

## Rule

1. **The console is an installable web app.** The bridge serves a manifest, icons and a
   service worker from the binary, and a phone adds the page to its Home Screen.
2. **The service worker handles no fetch and caches nothing.** No task, prompt or diff
   is kept in a cache, and every request reaches the bridge and its checks.
3. **Notices are shown through the service worker**, in fixed words that never name a
   task. A click opens the task. They are off in a browser until the person says so,
   and offered once, beside the first task that waits: either answer ends the offer.
4. **The app and its notices need a secure page**: https, or this computer's loopback.
   Over plain http to another address the console works, but neither installs nor
   notifies, and Settings says why.
5. **The page keeps out of the screen's edges**, using the safe areas the phone reports.
6. **A paired browser is told while nodwyn is closed, by standard Web Push.**
   - The daemon sends it. It alone knows every task and window, and it runs when no
     console does. The subscription is part of the paired device, and ends with it.
   - Each browser asks for it, and finished tasks are a second choice, off at first.
     This computer's own console and a linked nodwyn are not offered it.
   - The message holds a kind and a task's id, encrypted for that browser.
   - A task that a window shows is told to nobody, and a device with nodwyn in front of
     the person is told nothing.
   - Only the push services of Apple, Google, Mozilla and Microsoft are sent to, over
     https at the usual port. The address is checked when it is saved and before each
     message, and no redirect is followed.
   - The signing key is a file, `push-key.pem`, beside `devices.toml`.

## Why

- **A web app needs no store, no signing and no second code base**, and an update of
  nodwyn updates it. People host nodwyn themselves, so nobody holds keys for them.
- **A service worker is the only way a phone shows a notice.** Android's Chrome refuses
  a page's own, and an iPhone allows them only to an app on the Home Screen.
- **The first task that waits is when a person learns they wanted notices.** Before the
  offer they were found under Settings, by those who thought to look.
- **A phone puts a page to sleep moments after it is put away**, so an open page's
  notices told it almost nothing.
- **The address of a subscription is a stranger's word.** The page supplies it, and a
  device that only answers may send one. Without the fixed list, the daemon would post
  wherever a page said, its own network included.
- **The push service learns little**: that this nodwyn told this browser something, when,
  and from which network address. Every message has the same length and urgency, and the
  contact named is the project's address, never the person's.
- **The key is not in the keychain** because locked keys are one of the things worth
  telling. Whoever stole it with `devices.toml` could show nodwyn's fixed notices, but
  could read nothing and sign in as nobody. The key alone sends nothing.

## Tried and dropped

- **A native shell around the same pages** (Capacitor): a store listing, signing for
  every release, and push keys that somebody has to hold. ADR 64 is a native app for
  someone who builds and signs it.
- **Wails or Tauri on mobile**: the first was not stable at the version ADR 44 pins, and
  the second adds a Rust tool chain for the same pages.

## Known limits

- A page that dies without a word counts as showing its task until the bridge's ping
  finds out, up to 90 seconds later.
- A question answered elsewhere leaves its notice on a closed phone until nodwyn is
  opened there. A push that shows nothing costs a browser its subscription.
- A linked host's tasks are not told through this computer. The phone pairs with that
  host for them (ADR 54).
- A phone that reaches every host through one of them is not built.
- The install, the safe areas and delivery by a real push service were not tried on a
  phone when this was recorded. The checks use Chromium and a fake push service.

## When it changed

- 2026-12-21: notices while nodwyn is closed (6). Until then a notice came only from an
  open page.
