# ADR 0054: Several hosts in one window

- Status: accepted; §1–§8 implemented 2026-10-18; §9 not built, but for
  a linked host's Settings (amended 2026-10-23)
- Date: 2026-10-18
- Amends: 30 (a link is a device of the other host), 52 (§6, several hosts
  in one app)

## Context

The person runs nodwyn on a laptop and on a server that is always on
(workshop), and wants both in one window: the laptop's tasks and workshop's side
by side, what waits for an answer on either, and a new task started on the
one that should run it. Today the console holds one socket, to the bridge
that served the page, which relays it to one daemon. Seeing workshop's tasks
takes workshop's own console in another tab, and the desktop window cannot open
one at all: it loads only this computer's loopback address
(`cmd/nodwyn/app_bridge.go`). A design canvas of 2026-10-17 (a private
claude.ai artifact, [link removed]) drew
the window: tasks grouped by host in the sidebar, Needs you across hosts, a
Runs on picker that the folders and models follow, a Hosts page and Add a
host.

What bounds the design: ADR 30's amendment "a computer nobody sits at" made
pairing an invitation and the person a passkey, and the person asked for no
hand-made tunnel, nothing that depends on one VPN, and no sign-in that
lapses while it is used. A console's cookie, its content policy and a
passkey all belong to its origin.

Weighed and not chosen:

- **The page talks to each host's console itself.** Each console refuses
  another origin, its cookie is `SameSite=Strict`, a passkey is bound to its
  host's name, and the window opens no address but loopback.
- **The bridge keeps the link's token in a file**, beside `devices.toml`.
  Simpler, but a token kept in clear is read by any command the person
  approved, and works from anywhere for 90 days. The keychain holds secrets,
  the daemon holds the keychain, and it sends a key only where a binding
  allows (ADR 6).
- **An approval with matching words**, as the canvas drew it. An invitation
  already proves that the other host's person let this computer in: 100
  bits, good once for ten minutes, and the way every device pairs.
- **A link that touches a passkey.** A page at this computer's address
  cannot ask for a passkey of another host's name (WebAuthn binds it to the
  RP ID), and a key the link made itself would prove only that it holds the
  keychain, which the token already proves.

## Decision

1. **A host is another nodwyn this computer is linked to.** Linking pairs
   this computer with that host's console as a device, named as the person
   chooses (`laptop`), with an invitation made there (`nodwyn devices
   invite`, or Settings › Keys & devices on one of its devices).
   `host.link {name, address, as, invite}` on this computer's daemon posts
   the invitation to the host's `/pair` with `host: true` and keeps the
   device cookie it gets back. A host's name is this computer's for it
   (`workshop`), in the form of a device's.
2. **The link's token is a credential in this computer's keychain,** of
   class `nodwyn-host-NAME`, whose value is the cookie
   (`nodwyn_device=…`), with binding rows for the host's name, GET and
   POST, at `header:Cookie`. Linking needs the keychain open. The daemon
   sends the cookie through the one authorizer a model's key goes through
   (`core.Keyed`), so it goes to that host's name and nowhere else, and a
   command may not take it away. `hosts.toml` in the config directory keeps
   each link's name, address and the name this computer has there. The
   daemon writes it, as the user, in the config directory (0700), which a
   task's file tools never reach; it holds nothing secret, and the one thing
   it decides, the address the daemon dials, is checked against the binding
   table, so an address changed there is sent no cookie.
3. **The daemon relays.** `host.connect {name}`, on a daemon connection of
   its own, dials the host's `/socket` with the cookie and the host's
   origin; after its reply, the connection carries the console's messages to
   the host and the host's back, one JSON message per line, until either end
   closes. A host that refuses the link (revoked there, or not used for 90
   days) is said apart from one that cannot be reached or whose token is
   locked away, and a host that closes the link says why (`host.closed`).
   An upload to a host's task goes through `host.attach`.
4. **The window keeps one origin and holds one connection per host:**
   `/socket` for this computer, `/socket?host=NAME` for a linked host, which
   the bridge relays through `host.connect`, and `/attach?host=NAME`
   likewise. A host's link is this computer's authority there, so this
   computer's browser and the person's device of this console use it, a
   device that only answers here does not, and only they link and unlink
   (ADR 30's tiers: using a link is the person's, linking is setup).
5. **The other host's rules decide what the link may do.** It is a device
   there: it reads, starts tasks, answers and steers, recorded as `via
   web:laptop`. It is the person's, and makes that host's choices (a task's
   model, judge, helpers, limits and schedule, a key the model asks for,
   unlocking its keychain), when its invitation was made by a device of
   that host signed in with the person's passkey, after a touch, and it
   linked at an address where a browser could use one (https, or a
   `localhost` name), so what the person types through it does not cross the
   network in clear: the link then carries that passkey's name, and loses
   those choices when the passkey is removed, as a device signed in with it
   does. One made by `nodwyn devices invite` or the host's own console,
   which vouch with no passkey, makes a link that answers. A link never changes the host's setup, since it cannot
   touch a passkey: the host's bridge offers it no setup method, and the
   Hosts page opens the host's own console for that (amended 2026-10-23: a
   link that is the person's changes the host's limits and models, unless the
   host refuses it). The host's Settings ›
   Keys & devices says the device is another nodwyn.
6. **Unlinking forgets the token, its binding rows and the line in
   `hosts.toml`,** having first asked the host to forget this computer
   (`devices.leave`, which any device may ask for itself), and says when the
   host could not be told.
7. **What the window shows.** With a linked host, the sidebar groups tasks
   by host, each with its state (ready, connecting, not reachable, refused,
   keys locked), under one Needs you for every host; Home's Runs on chooses
   the host a new task starts on, and its folders, models and what it may
   choose follow that host; the lists below it are every host's, each task
   naming its host; a task's page names its host; and Hosts lists this
   computer and each link, with its state, address, the name this computer
   has there and what it may do there, Add a host, Unlink, and a link to the
   host's own console. With no link the window is as it was. Settings,
   Connections, Workspaces and Workflows are this computer's (amended
   2026-10-23: Settings also shows a linked host's).
8. **Notices are per host:** a linked host's task that asks shows the same
   fixed notice, and opening it opens that task on that host.
9. **Not built:** a home host that a phone reaches every host through
   (plan.md, Next 1.4); the TUI and line mode, which see this computer
   only; a linked host's Settings in this window (built 2026-10-23, see the
   amendment).

## Evidence

- `internal/frontend/web`: `TestALinkedHostIsReachedThroughThisComputersDaemon`
  runs two daemons and two consoles. A link vouched for by the person's
  passkey is recorded by the host's daemon as `via web:laptop
  passkey:phone`, is offered the person's choices and no setup, opens a
  task and sends it a file there; one from the host's terminal answers
  only. The token is in the keychain and bound to the host's name alone;
  an address changed in `hosts.toml` is sent no cookie; the host's
  revocation closes the open socket with 1008 and refuses the next;
  unlinking a revoked link says the host could not be told, and one the
  host still takes is told (`devices.leave`), each forgetting the token,
  its rows and its line. `TestOnlyThePersonUsesThisComputersLinks` places
  the methods in the bridge's tiers.
- The `hosts` browser check, two daemons and two consoles on one computer:
  Add a host, the sidebar by host, Runs on, a task started on the host with
  a file, Needs you across hosts and an answer recorded there as the
  laptop's, a notice that names its host and opens its task there, the
  phone's width, a revocation, and Unlink.

Not verified: two computers, https between them, or a host behind a proxy
that ends TLS; the vouched link in a browser (the check's host listens on
plain http, where a link answers); and the host's Settings › Keys & devices
saying a device is another nodwyn, which `nodwyn devices` and the Go test
show.

## Consequences

- The daemon's protocol gains `host.list`, `host.link`, `host.unlink`,
  `host.connect` and `host.attach`; the console's bridge gains
  `devices.leave`, `host` on `/pair` and on a device in `devices.list`.
- Both hosts need this version: an older console refuses `host` on `/pair`
  as an unknown field, which Add a host shows as its answer.
- A link is as strong as the keychain it is kept in: without a passphrase,
  the keychain's file is as safe as its permissions (ADR 5), and whoever
  reads it can act on the host as this computer until the host revokes it.
- Every request for a linked host passes this computer's daemon, so the
  window shows a host only while this computer's daemon runs.

## Amendment 2026-10-23: a linked host's settings

The person could not change a linked host's settings from the window: §5
offered a link no setup method, since setup waits for a touch of the
passkey and a link cannot give one, and §7 kept Settings to this computer.
They asked to change them, by default, with a way for a host to refuse it.
Built first as every settings method, it was narrowed the same day (see
Review below) to the settings that cannot widen what a task may do.

**Decision.**

1. **A link that is the person's changes the host's limits and models
   without a touch.** The host's bridge grants a link vouched for by the
   person's passkey (§5: `devices.toml` names its passkey) `settings.write`
   for the settings that do not widen what a task may do (the budgets, the
   loop's timeouts, the window, `mcp.runtime`, desktop notices),
   `settings.model.write` and `settings.model.remove` (a model of the list,
   among the providers already configured), `models.test`, and
   `settings.docs.write` for asking or refusing an upload to Google Docs. It
   says its hello with that passkey, so the host's daemon takes it as the
   person's; the daemon is unchanged. The bridge's audit records each such
   change, as it records a device's.
2. **What would widen stays behind the touch, which a link cannot give.**
   The bridge refuses a link `settings.write` of any `approval.*`, `policy.*`
   or `judge.*` setting (what a task does without asking, "Don't ask" and
   the standing approvals among them, plain HTTP for credentials, and the
   judge that stands between a command and its approval), however the
   value changes and in a call that holds other settings too;
   `settings.docs.write` of `allow`, which stops asking about an upload;
   and, outright, `settings.provider.write`, `settings.provider.remove` and
   `settings.control.write`, which decide where a task's content goes (a
   provider's address and key, the default model). The hello does not offer
   those three, so the page shows no control for them; the others fail with
   the host's reason, and the page shows the approvals, the policy and the
   Judge tab as the host's own console's.
3. **A link that only answers gets none of it.** `host: true` on `/pair` is
   the pairing side's own word, so whoever holds a plain invitation, the kind
   given to a phone that answers, could pair as a link. A vouched link
   exists only where a browser could use a passkey (https or a `localhost`
   name), so a key typed into the host's Settings does not cross the network
   in clear.
4. **The rest of setup stays refused to every link:** workspaces, MCP
   servers, credentials, the keychain's creation and passphrase, deleting a
   task, a task's bindings and policy, starting at login, linking, devices
   and passkeys, and `trust.set`. Those are changed in the host's own
   console.
5. **A link never holds a touch.** A setup action a device takes renews its
   touch, so that a person who has touched is not asked again within a
   sitting; the first built version renewed it for a link too, and a link
   that had changed one setting then passed for a device that had touched,
   and was granted every setup method. A link is never touched and never
   renews one (`caller.touched`, the connection's renewal).
6. **A host refuses its links the settings with `--no-link-settings`**, a
   flag of `nodwyn ui` and `nodwyn app` beside `--listen`, read when the
   console starts, as `--read-only` is. It is off by default. The flag is
   written by whoever starts the host's console: a command line, or a unit
   or login item the person wrote on that host. No console method sets it,
   and it is not a setting, so a link that changes settings cannot change
   it.
7. **The window shows a linked host's Settings** at
   `#/host/NAME/settings/TAB`, read and saved over that host's socket:
   General and Models, with the host named in the heading. The approvals
   and the policy are drawn and cannot be chosen, the providers and the
   default model have no control, and the Judge tab is the host's own
   console's. Settings chooses whose settings it shows when there is a link,
   and each host's card on Hosts opens its Settings. When the host's hello
   does not offer `settings.write`, the page says why (this computer only
   answers there, or the host refuses its links the settings) and shows no
   control. The edits waiting in the save bar are cleared when another
   host's settings are shown, so none is saved to the wrong host. Keys &
   devices and This browser stay this computer's, and so do Connections,
   Workspaces and Workflows.

**Review.** The link's token is a bearer credential kept on the linking
computer, so a link that could change `approval.dont_ask`, the standing
approvals, the policy or the judge, or a provider's address, would make
that computer's keychain a way to widen what the host's tasks may do
without the touch of a passkey that a stolen token lacks. The first
version granted every settings method on the ground that a vouched
invitation "already lets whoever uses it make a passkey and change setup
after touching it"; but the touch is the part a stolen token does not have.
What stays is what a link already did (it makes the person's choices for a
task, `session.model.set` and the limits among them): the budgets, the
models of the list and the checks that ask.

**Evidence.** `TestALinkChangesTheHostsSettings` places every settings
method for a vouched link (granted for the five, refused for the three that
decide where content goes), for one that only answers (refused), for the
person's device before a touch (asked for one), and on a read-only console
and one started with `--no-link-settings` (refused to the link, still
granted to this computer and to a device that touched). `TestLinkWidens`
lists what `settings.write` and `settings.docs.write` may hold for a link.
`TestALinkedHostIsReachedThroughThisComputersDaemon` sends `settings.write`
of a budget through `/socket?host=workshop` from a vouched link: workshop's
`config.toml` changes and the laptop's does not; then `approval.dont_ask`,
`policy.allow_insecure_http`, `judge.server`, a call that mixes a budget
with `approval.writes`, an upload set to `allow` and a provider write, each
refused with workshop's file as it was; then `mcp.remove`, `credentials.remove`,
`startup.write`, `trust.set` and `host.unlink`, refused after the write
that worked (the touch the first version renewed: with that renewal back,
they reach the daemon). The answering link is offered no `settings.write`.
The `hosts` browser check opens workshop's Settings from Hosts with a link that
answers, and sees the refusal and no control. It links again with an
invitation made by workshop's phone, signed in with a passkey from Chromium's
virtual authenticator at `localhost:PORT`, and sees General and Models only,
the approval chips disabled and no Add a provider; it changes the tool-call
limit and saves, and workshop's `config.toml` changes and the laptop's does
not. Last, it restarts workshop's console with `--no-link-settings`, and the
page says workshop refuses it and shows no control.

**Consequences.** Whoever reads the linking computer's keychain can still
change the host's limits and models until the host revokes the link or is
started with `--no-link-settings` (§Consequences above), but not what its
tasks may do unasked or where their content goes. A host older than this one
offers a vouched link no settings, which the page says as it says a host's
refusal.

## Amendment 2026-10-23: a link chooses the host's default model

The person could not change a linked host's default model from the window:
the amendment above refused a link `settings.control.write` with the
providers, as deciding where a task's content goes, so the Models tab drew
the default picker disabled. They asked to change it.

**Decision.** The host's bridge grants a link vouched for by the person's
passkey `settings.control.write` without a touch, as it grants
`settings.model.write`, unless the host's console was started with
`--no-link-settings`; the hello offers it, and the Models tab's default
picker saves through the save bar on that host. `settings.provider.write`
and `settings.provider.remove` stay refused outright, and §2's other
refusals stand.

**Why the Review's argument does not hold for it.** `settings.control.write`
takes a `[models.NAME]` entry or a configured server and a model on it,
never an address or a key (`controlParams`; a provider is saved only by
`settings.provider.write`). So it chooses among the providers the host's
own console set up, which is what a link already does for each task with
`session.model.set`, and what `settings.model.write` already lets it add to
the list. A stolen link token gains no new destination for a task's content
from it: it could already start every task on any of those models.

**Evidence.** `TestALinkChangesTheHostsSettings` places
`settings.control.write` with the granted settings (refused to a link that
only answers and with `--no-link-settings`, a touch for the person's device
before one), and the providers still refused.
`TestALinkedHostIsReachedThroughThisComputersDaemon` sees it in the vouched
link's hello, and a `settings.control.write` through `/socket?host=workshop`
changes workshop's `[control]` and not the laptop's. The `hosts` browser check
finds workshop's default picker enabled over the vouched link, chooses workshop's
other model, saves, and sees the call sent to workshop only and workshop's
`config.toml` changed. Each of the three fails on the code before this
change.

## Amendment 2026-10-23: the console adds and removes a linked host's models

The host's bridge already offered a vouched link `settings.model.write` and
`settings.model.remove` (amendment 2026-10-23, §1), but the console's Models
tab drew its model controls only when the host also offered
`settings.provider.write`, which a link never has: the person saw a linked
host's models and could not add, change or remove one from the window.

The Models tab now gates each model control on the model methods alone.
On a vouched link it offers **Add a model** (and **Add a model on NAME**, on
each provider the host already has), **Edit** and **Remove**, and sends them
to the host viewed through its socket, as it does for this computer. The
default model still has no Remove. **Add a provider** and a provider's
**Edit** and **Remove** stay for what offers `settings.provider.write`, so a
link still cannot name a new address or key for a task's content to go to; a
hint says that providers are changed on the host's own computer. With
`--no-link-settings` the hello offers neither model method and the tab does
not open at all.

**Evidence.** The `hosts` browser check, over the vouched link to workshop,
finds no provider Edit, Remove or Add a provider, adds a model on workshop's
provider and sees one `settings.model.write` sent to workshop, none to the
laptop, workshop's `config.toml` gaining the entry and the laptop's unchanged;
changes its efforts, chooses it as workshop's default and sees no Remove on it;
removes another and sees `settings.model.remove` with its name sent to workshop
only and gone from workshop's `config.toml`. It fails on the console before this
change, which draws no Add a model on that tab.

## Amendment 2026-10-27: hosts start folded

With several hosts the sidebar listed every host's folders and tasks open, so
the list of computers was lost under their tasks. A host's heading now starts
folded, showing its name and state, and opens its folders when chosen. This
browser remembers the hosts opened (`nodwyn-hosts-open`, where folders still
remember the ones folded in `nodwyn-folded`), so a host folded under the old
rule is folded again until it is opened. A search shows every match whatever is
folded, and Needs you is unchanged, so a task that asks is still in view.

**Evidence.** The `hosts` browser check sees both headings folded on first
sight, with no folders under them; opens workshop without opening this computer;
sees workshop still open after a reload; and folds it again. It fails on the
sidebar before this change ("workshop starts open").

## Amendment 2026-10-30: a linked host's default judge is the link's to choose

A linked host's Settings had a General and a Models tab; the judge, all of it,
waited for a touch, so the person could pick a task's judge on a host
(`session.judge.set`) but not the judge new tasks start with. `judge.server`
names one of the judges the host's own console set up, with no address or key,
exactly as `settings.control.write` names one of its models, so a stolen link
token gains no new destination from it, and "No judge" only makes the host ask
the person more. `linkWidens` now lets `judge.server` through; what the judge
sees (`judge.content`), how sure it must be (`judge.approve_threshold`), its
timeout, model and prices stay behind the touch, and so does a call that mixes
`judge.server` with one of them. The host's Settings gain a Judge tab with the
picker enabled and the rest shown and disabled; a judge's key and the judges
themselves are still set up in the host's own console.

**Evidence.** `TestLinkWidens` and the vouched-link test in `hosts_test.go`;
the `hosts` browser check sees the Judge tab on workshop with the default-judge
picker enabled and what the judge sees and its threshold disabled.

## Amendment 2026-10-30: a linked host's approvals are the link's to choose

The person could not change how a linked host asks about writes and commands
from this window, although the same window already chooses a task's model and
judge on that host and its default judge. A link that is the person's now
changes `approval.*` (`approval.writes`, `approval.commands`,
`approval.dont_ask`) with no touch. This widens what a stolen link token can
do: it could set the host to run commands without asking. The person chose
that trade; what bounds it is the same as for the rest of a link's settings:
the host's console started with `--no-link-settings` refuses all of it, the
daemon still refuses `session.approve_all` turned on for a device, the
policy (`policy.*`) and the judge's tuning still wait for the touch, and the
console asks for a second click before sending a choice that lets a task do
more unasked (writes without asking, commands to The judge alone or Without
asking, offering Don't ask). That second click is this window's: it guards a
misclick, not a stolen token.

**Evidence.** `TestLinkWidens` no longer reports `approval.*`; the `hosts`
browser check chooses The judge alone on workshop, sees the bar ask first with
nothing sent, then one `settings.write` to workshop only.

## Amendment 2026-10-30: a linked host's Google Docs uploads are the link's to choose

After the approvals became the link's, the answer to an upload to Google Docs
stayed half of it: a link could set a host to ask or to refuse, never to stop
asking, so **Always allow** was greyed out on a linked host's General tab
while running commands without asking, which lets a task do far more, was
offered there. The bridge no longer refuses a link `settings.docs.write` of
`allow` (`linkWidens` reads `settings.write` only), and the console asks for
the same second click before sending it as for the approvals that loosen. An
upload still needs the host's own Google credential, which a link cannot add,
and its binding table; `--no-link-settings` still refuses all of it.

**Evidence.** `TestLinkWidens` no longer reports `google_upload: "allow"`, and
`TestALinkedHostIsReachedThroughThisComputersDaemon` saves it on workshop and
not on the laptop; the `hosts` browser check chooses Always allow with The
judge alone, sees the bar ask about both with nothing sent, then one
`settings.docs.write` and one `settings.write` to workshop only.

## Amendment 2026-11-11: names are optional when linking

The console asks for the address and invitation. It derives the local host
name from the address, adding a number if needed, and names this computer on
the other host from its daemon's host name and a random suffix. The person can
still supply either name under Choose names. The daemon and pairing rules are
unchanged: a name already paired there is never replaced by an invitation.
The hosts browser check links twice without choosing names, verifies both
links and their distinct names, and exercises an explicit duplicate name.

## Amendment 2026-11-15: owner access when linking computers

A person linking their own computers received tasks-only access from a terminal
invitation, although that invitation could already register an owner passkey in
a browser. Settings then explained a save that was unavailable and required a
browser invitation followed by unlinking and linking again. The source of an
invitation should not impose that ceremony on the owner.

1. **Owner access is the default for an owner invitation.** An invitation from
   `nodwyn devices invite` directly authorises another nodwyn to choose models,
   manage tasks and change the ordinary settings already available to a
   passkey-authorised link. The host device stores `owner = true`, separately
   from `passkey`; this terminal grant survives passkey removal. Invitations
   made after passkey confirmation keep their existing association with that
   passkey and lose their authority if it is removed. A plain invitation stays
   restricted, including one made by the local console; the terminal offers
   `nodwyn devices invite --tasks-only` for deliberate restricted access.
2. **Ownership requires secure transport, independently of WebAuthn.** HTTPS
   (including an IP address) or loopback qualifies. An owner invitation used on
   another plain-HTTP address is refused without consuming it. Existing owner
   links receive no owner methods over an insecure transport.
3. **An existing link is authorised in place.** In the destination console,
   Settings > Keys & devices offers **Authorise owner access** for a restricted
   computer. It asks for confirmation and calls `devices.authorise {name}` only
   after the destination's passkey check. This method is refused to local-console
   tokens, restricted devices and links themselves. Alternatively,
   `nodwyn devices authorise NAME` on the destination grants terminal-backed
   ownership. Both keep the device token, pairing date and local host entry.
   Existing links are never silently promoted based on their original inviter.
4. **A permission change reconnects the existing socket.** The device watcher
   closes it with 1012, so the ordinary reconnect reads the new capabilities
   and refreshes the desk. Per-request checks also retain the connection's
   original authority until that reconnect; removing authority takes effect
   before another privileged request is relayed.
5. **Sensitive changes retain destination confirmation.** Links never acquire
   a passkey touch. Providers, credentials, policy, judge tuning and the rest
   of setup stay in the destination console with its existing passkey checks.
   `--no-link-settings` still refuses links the ordinary settings. The existing
   second confirmation for loosening approval or upload settings remains.
6. **The interface names the access.** Hosts says **Owner access** or **Tasks
   only**. Restricted Settings offers **Authorise on HOST** and a destination
   terminal command, with no unlink/relink instructions or unavailable save
   explanation. Owner Settings links to the destination for sensitive changes.
7. **The daemon records terminal authority honestly.** `hello` accepts optional
   `owner: true` with `via` and without `passkey`, recording `owner:terminal` in
   the actor. It has the same task authority as a passkey claim. The Unix socket
   authenticates the same-user bridge: a process that could forge this claim
   already has all methods by omitting `via`.

The bridge and terminal write `devices.toml` as the user in the private config
directory, as before. The new grant comes from the terminal or a confirmed
passkey, never from repository content, a browser-supplied owner flag or an
unconfirmed local-console session.

Evidence: `TestTerminalInvitationsAuthoriseComputerLinks`,
`TestOwnerInvitationRequiresSecureTransport`,
`TestAuthoriseAnExistingComputerLink`,
`TestALinkedHostIsReachedThroughThisComputersDaemon`,
`TestOwnerComputerMakesThisComputersChoices` and
`TestCLIAuthorisesExistingComputerLinks`. The `hosts` browser check exercises
both the default owner link and passkey authorisation of an existing restricted
link, asserting its unchanged token and host entry, automatic reconnect, model
and settings actions, and the existing sensitive-setting restrictions.

## Amendment 2026-11-21: what bounds a link's approvals

The 2026-10-30 amendment counted on "the daemon still refuses
`session.approve_all` turned on for a device" to bound a link that sets
`approval.dont_ask`. A link that is the person's says `hello` with `owner`
or a passkey, and the daemon then does not count it as a device, so the
bound did not hold: such a link could offer Don't ask and turn it on for
the host's open tasks. The host's bridge now refuses `session.approve_all`
with `on` true (or unreadable) to every link, as it refuses a setting that
widens (`linkWidens`); turning it off is still the link's. The console never
offered turning it on for a task on another host.

The 2026-10-23 amendment's §4 keeps devices refused to every link, but
`devices.invite` was in the tier every paired device has, so a link could
make plain invitations on the host. The bridge now refuses it to a link
(`linkRefused`). `TestALinkMakesNoInvitation` and `TestLinkWidens` hold both.

## Amendment 2026-12-02: this computer's locked keys are said whatever Runs on names

Home's keychain block followed the host Runs on named, so a window that
started with Runs on on a linked host showed no unlock form at all: this
computer's keychain was locked, which is why that host could not be reached
at all (§2: a link's token is one of these keys), and the host's own keychain
had nothing to unlock. The person had to choose this computer in Runs on to
get the form back, and the host again afterwards.

Home now shows this computer's block whenever its keychain is locked,
whatever Runs on names, and says what those keys hold back: this computer's
tasks and the hosts linked to it. The host a task starts on is offered its
own block only once these are open, since nothing there works before they
are, and a task there needs that host's keys. Unlocking from there is this
computer's `keychain.unlock`, after which the window reads its links again
and the host comes back with Runs on untouched.

**Evidence.** The `hosts` browser check restarts the laptop's daemon with its
keychain locked and Runs on kept as workshop, finds the passphrase form on
Home, sees Runs on say that the keychain holds workshop back, and brings
workshop back by unlocking without touching Runs on.


## Amendment 2026-12-19: where a host's tasks reach stays behind the touch

Settings now writes `box.hosts` (the hosts every project's boxed commands
reach without asking, ADR 65) and `browser.sites` (the sites a task's
browser may use, ADR 62). Each widens where the host's tasks may connect,
as the policy does, so `linkWidens` refuses a link's `settings.write` that
names either, emptied or not, and the window shows both disabled on a
linked host's Settings; they are changed in the host's own console.
`TestLinkWidens`, the vouched link's refused writes in
`TestALinkedHostIsReachedThroughThisComputersDaemon`, and the `hosts`
browser check.
