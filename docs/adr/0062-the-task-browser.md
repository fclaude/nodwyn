# ADR 0062: The task's web browser, from Raulí, on the sites the person lists

- Status: **accepted**, as it stands on 2026-12-22; screenshots, logins and a live view
  are not built
- Date: 2026-11-08
- The full text, with its amendments: `git show 5c98baef:docs/adr/0062-the-task-browser.md`

## Rule

1. **A task has a browser when `config.toml` lists sites for it.** `[browser] sites` is
   the person's list, in their config directory, written by hand or in Settings. A
   repository cannot add to it, so a stranger's clone cannot widen where its tasks
   browse, and neither can a linked nodwyn (ADR 54).
2. **Raulí's tools are primitives, `browser-NAME`, and cross nodwyn's guard first.** They
   are judged as a contained server's tools are (ADR 23): an address, typed text or a
   chosen value is something sent, so a key in it is refused unless its class is bound
   for every listed site. Text from outside may be sent, since the person listed the
   sites.
3. **An action on a page asks only with the work box off.** In the box, clicking, typing,
   pressing, choosing and uploading go ahead. The profile holds no login, so a click is
   an anonymous visitor's, on a site the person listed or allowed. With the box off each
   asks, naming the page and the element. Reading never asks.
4. **Pages are data.** Whatever they say is tagged `external:web`.
5. **Two checks keep the browser to its sites.** Every request a page makes is checked
   before it is sent. The browser's only way out is a proxy in nodwyn's process, which
   also catches what that check does not see: WebSockets and workers. Chromium sends
   loopback through the proxy too, so a page cannot reach a local service. A listed name
   that resolves to this computer is refused.

   In the work box (ADR 65), a host the project was allowed is reached as well, and
   `localhost` is the box's own, where the server the task is building listens. Opening a
   page on another host waits while the person is asked. What a page loads from another
   host is refused without a question, since a page asks for a dozen. In a folder
   labelled `local` only `localhost` is reached (ADR 71).
6. **The browser starts at the first call and closes with the task**, with a new profile
   each time. nodwyn drives it over a pipe, never a port, which any program on the
   computer could connect to. On Linux it runs in a box of its own that sees no folder of
   the person's. On macOS it runs beside the work box, in Chromium's own sandbox, which
   cannot start inside a Seatbelt profile.
7. **What it reached is in the log:** host, port and method, never a path, up to 1,000
   records a task and then a count.
8. **Files pass through the scratch directory, with the box on.** Downloads land there for
   the task's commands to read. `browser-upload` sends a copy of a file the model may
   read, and refuses a credential file or one that holds something shaped like a key.
   With the box off there are neither.

## Why

A coding agent needs documentation, issues and the page it is building, and `curl`
returns markup. A browser in a contained server would have worked, but with rules and
keys of its own, and the guard would have seen only the server's name and not the page.
Raulí was built so that whoever embeds it decides what the browser may do.

ADR 23 refuses to run a third party's server as a process of nodwyn's. Chromium is a
program the person installed, started by code nodwyn pins, as git is. What it loads is
the untrusted part.

Both checks are needed. `TestBrowserReachesOnlyItsSites` opens a page that asks another
host for an image and a third for a WebSocket. It fails with either the request check or
the loopback flag taken away.

## Tried and dropped

- **Asking about every click:** a click can pay or delete, but only with a login, and this
  browser has none.
- **Refusing all downloads:** the work box gave them a place where only the task's own
  commands read them.

## Known limits

- A listed site can receive anything the model can read, and a page can say anything to
  the model. List sites you would hand the folder to.
- A listed name that resolves to a private address is reached; only this computer and
  link-local addresses are refused.
- Chrome's own traffic to Google is refused by the proxy, and fills some of the log.
- With the box off, a command can start a browser of its own; its question is the
  command's.
- **Not built:** screenshots and clicking at a point, since a tool's result reaches the
  model as text; logins from the keychain; a live view; folding the sites into the
  project's hosts. Running code in a page (`eval`) is not offered: it can read cookies.

## When it changed

- **2026-12-10:** with the work box, actions stopped asking (3), `localhost` and the
  project's hosts were reached (5), the pipe and the browser's own box came (6), and
  downloads and uploads (8).
- **2026-12-19:** Settings writes the list of sites (1).
