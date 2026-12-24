#!/usr/bin/env bash
# Drives the iPhone app end to end in the iOS Simulator, as a person does
# (ios/NodwynPhoneTests): it pairs with an invitation, starts tasks, answers
# their questions, reviews and undoes a change, stops a task, archives it and
# brings it back, searches the earlier ones, loses the console and finds it
# again, and is revoked. Once its person has signed it in with a passkey it
# starts work that nobody answers too. The sign-in itself is not driven: a
# simulator holds no passkey for this console, so the run marks the device as
# signed in, in its own devices.toml.
#
#   ios/scripts/phone.sh
#
# Everything it talks to is on this Mac and made for the run: a daemon with
# its work box on, as a person's is, and a console that pairs devices, both
# with a home of their own; the demo's scripted model (test/browser/demo);
# and a new simulator, deleted at the end, so that nothing is read from or
# left in a simulator you use. Pictures of each screen land in
# ios/build/phone/shots.
set -euo pipefail

ios=$(cd "$(dirname "$0")/.." && pwd)
root=$(cd "$ios/.." && pwd)
export DEVELOPER_DIR=${DEVELOPER_DIR:-/Applications/Xcode.app/Contents/Developer}
build="$ios/build"
out="$build/phone"
rm -rf "$out"
mkdir -p "$out/shots"

# Under /tmp, since a socket's path has to be short.
work=$(mktemp -d /tmp/nodwyn-phone.XXXXXX)
work=$(cd "$work" && pwd -P)
udid=""
model=""
daemon=""
helper=""
tests=""

# stop ends a program this script started and waits for it.
stop() {
  [[ -n $1 ]] && kill "$1" 2>/dev/null && wait "$1" 2>/dev/null || true
}
finish() {
  local status=$?
  trap - EXIT INT TERM
  stop "$tests"
  stop "$helper"
  [[ -f "$work/console.pid" ]] && kill "$(cat "$work/console.pid")" 2>/dev/null || true
  stop "$daemon"
  stop "$model"
  [[ -n $udid ]] && { xcrun simctl shutdown "$udid" || true; xcrun simctl delete "$udid"; } >/dev/null 2>&1
  rm -rf "$work"
  exit "$status"
}
trap finish EXIT
trap 'exit 130' INT TERM

# until_line waits for a line that matches in a log, and prints it.
until_line() {
  local pattern=$1 log=$2 i
  for ((i = 0; i < 300; i++)); do
    grep -m1 -E "$pattern" "$log" 2>/dev/null && return
    sleep 0.1
  done
  echo "phone.sh: $log never said $pattern:" >&2
  tail -20 "$log" >&2
  return 1
}

(cd "$root" && go build -o "$out/nodwyn" ./cmd/nodwyn && go build -o "$out/demo" ./test/browser/demo)

# The newest iPhone the newest iOS here can be, made for this run and booted
# while the app is built.
read -r type runtime < <(xcrun simctl list runtimes available -j | python3 -I -c '
import json, sys
found = [r for r in json.load(sys.stdin)["runtimes"] if r.get("platform") == "iOS"]
if not found:
    sys.exit("no iOS runtime is installed: add one in Xcode")
newest = max(found, key=lambda r: tuple(int(n) for n in r["version"].split(".")))
phones = [d for d in newest["supportedDeviceTypes"] if d["name"].startswith("iPhone")]
print(phones[-1]["identifier"], newest["identifier"])
')
udid=$(xcrun simctl create nodwyn-phone-test "$type" "$runtime")
xcrun simctl boot "$udid"

if [[ ! -f "$ios/Nodwyn/Nodwyn.entitlements" ]]; then
  printf '%s\n' '<?xml version="1.0" encoding="UTF-8"?>' \
    '<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">' \
    '<plist version="1.0">' '<dict>' '</dict>' '</plist>' >"$ios/Nodwyn/Nodwyn.entitlements"
fi
(cd "$ios" && xcodegen generate --quiet)
flags=(-project "$ios/Nodwyn.xcodeproj" -scheme NodwynPhone -configuration Debug -destination "id=$udid"
  -derivedDataPath "$build/test" CODE_SIGN_IDENTITY=- CODE_SIGN_STYLE=Manual DEVELOPMENT_TEAM=)
xcodebuild -quiet "${flags[@]}" build-for-testing

folder="$work/console"
mkdir -p "$work/home" "$work/config/nodwyn" "$work/data" "$work/requests" "$folder/notes"
mkdir -m 700 "$work/run"
# The scripted model's "Quiet" edits these two lines of a Makefile.
printf 'A scratch folder for the demo.\n' >"$folder/README.md"
printf 'build:\n\tgo build ./...\n\ntest:\n\tgo test ./...\n' >"$folder/Makefile"
"$out/demo" -model-only -pace=0 </dev/null >"$out/model.log" 2>&1 &
model=$!
url=$(until_line '^MODEL ' "$out/model.log")
# Writes ask, so that the phone has a plain question to answer as well as
# the security confirmation a protected file always is.
printf '[control]\nurl = "%s"\nmodel = "demo"\n\n[approval]\nwrites = "ask"\n' "${url#MODEL }" >"$work/config/nodwyn/config.toml"

own=(env "HOME=$work/home" "XDG_CONFIG_HOME=$work/config" "XDG_DATA_HOME=$work/data" "XDG_RUNTIME_DIR=$work/run")
port=$(python3 -I -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])')
"${own[@]}" "$out/nodwyn" daemon --no-keychain >"$out/daemon.log" 2>&1 &
daemon=$!
until_line 'listening' "$out/daemon.log" >/dev/null
start_console() {
  "${own[@]}" "$out/nodwyn" ui --no-open --listen "127.0.0.1:$port" >"$out/console.log" 2>&1 &
  echo $! >"$work/console.pid"
  until_line 'Browser view' "$out/console.log" >/dev/null
}
start_console
invite=$("${own[@]}" "$out/nodwyn" devices invite | sed -n 's/^Invitation: //p')

# What the test asks this Mac to do meanwhile (PhoneTests, mac): it names one
# of these by a file, and nothing else is taken from it.
# vouch has the phone signed in with a passkey, as the console records it
# (Device.Passkey, internal/frontend/web/devices.go), while no console holds
# the file.
vouch() {
  kill "$(cat "$work/console.pid")"
  while kill -0 "$(cat "$work/console.pid")" 2>/dev/null; do sleep 0.05; done
  python3 -I - "$work/config/nodwyn/devices.toml" <<'PY'
import re, sys
path = sys.argv[1]
text = open(path).read()
marked, n = re.subn(r'^(\s*)name = ["\']phone["\']$', r'\g<0>\n\1passkey = "key"', text, flags=re.M)
if n != 1:
    sys.exit(f"{path} names {n} devices phone:\n{text}")
now = "2026-01-01T00:00:00Z"
marked += f'\n[[passkey]]\nname = "key"\nid = "a2V5"\npublic_key = "a2V5"\nadded = {now}\nby = "phone"\nlast_used = {now}\n'
open(path, "w").write(marked)
PY
  start_console
}
serve_requests() {
  local dir="$work/requests" what
  while sleep 0.2; do
    for what in vouch stop-console start-console revoke; do
      [[ -f "$dir/$what" && ! -f "$dir/$what.done" ]] || continue
      case $what in
        vouch) vouch ;;
        stop-console) kill "$(cat "$work/console.pid")" ;;
        start-console) start_console ;;
        revoke) "${own[@]}" "$out/nodwyn" devices revoke phone ;;
      esac >>"$out/requests.log" 2>&1 && touch "$dir/$what.done"
    done
  done
}
serve_requests &
helper=$!

xcrun simctl bootstatus "$udid" >/dev/null
# A new simulator's keyboard first shows how to slide to type, over the keys.
xcrun simctl spawn "$udid" defaults write com.apple.keyboard.preferences DidShowContinuousPathIntroduction -bool true

# xcodebuild hands the test what is named TEST_RUNNER_, without the prefix.
export TEST_RUNNER_PHONE_INVITE="http://127.0.0.1:$port/#invite=$invite"
export TEST_RUNNER_PHONE_FOLDER="$folder"
export TEST_RUNNER_PHONE_REQUESTS="$work/requests"
export TEST_RUNNER_PHONE_SHOTS="$out/shots"
xcodebuild "${flags[@]}" -parallel-testing-enabled NO test-without-building >"$out/test.log" 2>&1 &
tests=$!
# Waited for rather than run in front, so that a signal is answered at once.
wait "$tests" || {
  grep -E "error:|Test Case|\*\* " "$out/test.log" >&2 || tail -30 "$out/test.log" >&2
  echo "phone.sh: failed; the whole log is $out/test.log and the screens are in $out/shots" >&2
  exit 1
}
grep -E "Test Case .*(passed|failed)|Executed" "$out/test.log" | head -2

# The answers were recorded as the phone's, by the name it paired with.
grep -rhq 'via web:phone' "$work/data" --include='*.jsonl' || {
  echo "phone.sh: no session's log records an answer as via web:phone" >&2
  exit 1
}
echo "phone.sh: the phone paired, worked, ran a task unattended, reconnected and was revoked; screens are in $out/shots"
