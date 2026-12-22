# ADR 0044: Wails owns the desktop window

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-10-05
- The full text, with its amendments: `git show 5c98baef:docs/adr/0044-wails-desktop.md`

## Rule

1. **The window is Wails v3, pinned to a beta** (`v3.0.0-beta.28`), behind the
   `webview` build tag. A change of version needs a run of the real window
   (`NODWYN_TEST_DESKTOP=1`), not only a build.
2. **The console stays as it is.** The window opens the same loopback address, with the
   same pairing ticket, cookies, content policy and origin checks. The console is not
   served through Wails' asset server, and no task method is a Wails service.
3. **The bridge does three things**: choose a folder, show one fixed notice, and open
   an HTTP or HTTPS link. A request must come from the window's own origin and carry
   a random capability that only the host creates, one for each window. A reply is
   delivered only while the page is still on that origin.
4. **One window for each account and daemon socket.** A second start shows and focuses
   the first, and its arguments and ticket are ignored. The browser mode does not
   take part.
5. **The icons are the bundle's rounded tile.** The running app embeds the image from
   `packaging/macos/Nodwyn.icns`. The Linux launcher installs the same tile, cropped
   for a dock that adds no margin, under the name `com.nodwyn.app`.
6. **Releases carry two native builds** (ADR 42): the universal macOS app, and a
   Linux amd64 archive on Ubuntu 24.04's GTK 3 and WebKitGTK 4.1. The portable
   archives have no window and open the browser.

## Why

- The small webview binding used before left folder choosers and dialogs to scripts for
  each platform.
- Wails v2 serves pages from an origin of its own, so the console's authenticated
  transport would have had to be adapted to it. Version 3 opens the loopback address
  directly and reports which origin a message came from. That was worth a beta.
- The capability is there because GTK reports a page's address without saying which
  frame sent the message. A file in a repository can choose neither the origin nor the
  capability.
- The console's icon is a square without margins, made for a phone's mask. In the
  Dock and in GNOME's dock it looked larger than its neighbours, or like a black box.

## Tried and dropped

- **The console's square as the app's icon**, on macOS and then on Linux: see above.
- **An SVG icon for the Linux launcher**: the tile has no vector source, and an SVG
  would be chosen over it. The installer removes one left by an earlier version.
- **A Homebrew formula that wrapped the portable binary**: it had no window and no icon.
  Homebrew installs the release's app.

## Known limits

- Building the app does not open its window: that needs a desktop session, so neither
  CI nor a release shows that the window works.
- No Windows app. The host needs Unix processes, file locks and sockets; Windows goes
  through WSL 2 (ADR 60).
- No native Linux arm64 build, and no automated check of the GNOME dock.
- The macOS app is signed ad hoc and not notarised.
