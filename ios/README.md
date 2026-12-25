# nodwyn for iPhone

A native client of the console's bridge (ADR 64): it pairs with a console
that `nodwyn ui --listen` serves, as a phone's browser would, and shows the
console's screens. Nothing here is built by `make` or checked by `validate`;
GitHub's `mac.yml` does both when it has a Mac.

## Layout

- `project.yml`: the Xcode project's source (`xcodegen generate`); the
  project itself is not committed.
- `Nodwyn/Model`: the connection (`Connection.swift`, the bridge's socket
  and JSON-RPC), pairing and the keychain (`Hosts.swift`), the task list
  (`Desk.swift`, after `desk.js`), a task (`TaskModel.swift`, after
  `task.js`), the transcript (`Transcript.swift`, a port of
  `transcript.js`), a worktree review and the diff's rows (`Review.swift`,
  after `prompts.js`'s `parseDiff`) and attached files
  (`Attachments.swift`, after `attach.js`). Keep these in step with the
  console's files they name.
- `Nodwyn/UI`: the screens, with the console's colours and typefaces
  (`Theme.swift`; the fonts and their licences are in `Resources`).
- `NodwynTests`: the model's unit tests (XCTest): the daemon's records
  read, the transcript drawn from session logs the demo daemon wrote
  (`NodwynTests/Fixtures`), the review and attachment requests checked
  against `docs/protocol.schema.json`, which the test bundle carries, and
  sending, against a socket that answers in the order a test gives.
- `NodwynPhoneTests`: the app driven as a person drives it, against a
  daemon and a console on this Mac.
- `scripts/build.sh`: the simulator build and the ad hoc package;
  `scripts/test.sh`: the unit tests in the simulator; `scripts/phone.sh`:
  the end-to-end test.

## Running it in the simulator

Needs Xcode and `xcodegen` (`brew install xcodegen`).

```sh
go run ./test/browser/demo -seed -port 7811     # prints CODE
ios/scripts/build.sh sim                        # prints the .app's path
xcrun simctl install booted PATH && xcrun simctl launch booted com.nodwyn.app
```

In the app, type `http://127.0.0.1:7811` and the demo's code. To try the
invitation a phone uses, start a console that pairs devices on the demo's
socket, with a home of its own so its `devices.toml` is not yours:

```sh
HOME=$(mktemp -d) nodwyn ui --socket DEMO_SOCKET --no-open --listen 127.0.0.1:7812
HOME=SAME_HOME nodwyn devices invite
```

and paste `http://127.0.0.1:7812/#invite=CODE` into the app.

## Testing it

```sh
ios/scripts/test.sh                              # an iPhone simulator it picks
NODWYN_IOS_SIMULATOR="iPhone 17" ios/scripts/test.sh
```

It builds unsigned and runs `NodwynTests` with `xcodebuild test`, on an
iPhone simulator already booted or else the first on the newest iOS, which
it shuts down again afterwards. GitHub runs `build.sh sim`, this script and
the one below on a macOS runner (the `ios` job in
`.github/workflows/mac.yml`), when it has one to give; `make validate` does
not: a change here is checked with them. A new fixture is a session log from the demo daemon's data
directory (`DIR/data/sessions/*.jsonl` of `go run ./test/browser/demo
-seed`), after driving a task from the app.

The whole path is tested end to end by

```sh
ios/scripts/phone.sh
```

which needs Go besides, and takes about two minutes, most of them the test.
It starts a daemon with its work box on, a console that pairs devices and the
demo's scripted model, all on this Mac with a home of their own, makes a new
simulator, and drives the app in it: it pairs with an invitation, gives a
folder by its path, starts tasks, allows and denies what they ask, comments on
a change and undoes it, stops a task, names, closes and archives it and brings
it back, searches the earlier tasks, starts work nobody answers from a new
task and from a reply, loses the console and finds it again, starts again
still paired, and is revoked. A simulator holds no passkey, so before the
unattended part the script marks the phone as signed in with one, in its own
`devices.toml`: that a passkey signs the app in is not covered. It checks the files the answers were about, not
only the screens, and that the log records them as `via web:phone`. Pictures
of each screen land in `build/phone/shots`. It deletes the simulator and stops
what it started, and touches none of yours. `mac.yml` runs it on a push to main,
and keeps the pictures and logs of a failed run as the job's `iphone-app`
artifact. Run it yourself after a change here, or to what the console's bridge
sends. It does not drive an attached file, a schedule, the settings, a saved
credential, or deleting a task, which an invited phone is not offered.

## Installing it on an iPhone

Sign Xcode in to your Apple developer team (Settings › Accounts) and
register the phone with the team (plug it in and run the app on it from
Xcode once, or add its UDID on developer.apple.com).

**With your passkey** the app is your device on a console, as a browser
signed in with the passkey is. The console names the app, and the app names
the console's host:

```sh
nodwyn ui ... --name https://HOST --apple-app TEAMID.com.nodwyn.app
NODWYN_IOS_TEAM=TEAMID NODWYN_IOS_PASSKEY_HOSTS=HOST ios/scripts/build.sh device UDID
```

`device` builds with development signing and installs over Xcode's pairing
with the phone (`xcrun devicectl list devices` gives the UDID). iOS checks a
host's association through Apple's servers, which cannot reach a tailnet
name; a development build instead lets the phone fetch it itself when
Settings › Developer › Associated Domains Development is on (Developer Mode
must be on first). A host the internet reaches works in an ad hoc build too.
Without an account signed in to Xcode, make an iOS App Development profile
for the app id on developer.apple.com (with Associated Domains enabled on the
id), download it and pass it as `NODWYN_IOS_PROFILE=PATH`: the build is then
signed with it and the certificate it names, which must be in the keychain.

**From a page**, for phones registered with the team:

```sh
NODWYN_IOS_TEAM=TEAMID BASE_URL=https://HOST/PATH ios/scripts/build.sh adhoc DIR
```

and serve `DIR` at `BASE_URL` over https with a certificate the phone
trusts. Open `BASE_URL/` in Safari on the phone and tap **Install**; the
first launch may ask to trust the developer in Settings › General › VPN &
Device Management. `NODWYN_IOS_BUNDLE` sets the bundle identifier when the
default is taken in your team; the console's `--apple-app` names the same
one.
