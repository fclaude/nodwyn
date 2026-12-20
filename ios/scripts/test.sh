#!/usr/bin/env bash
# Runs the iPhone app's unit tests (ios/NodwynTests) in the iOS Simulator,
# unsigned, as CI does.
#
#   ios/scripts/test.sh                    on a simulator chosen as below
#   NODWYN_IOS_SIMULATOR=NAME|UDID ios/scripts/test.sh
#
# With no simulator named it takes an iPhone that is already booted, else
# the first available iPhone on the newest iOS runtime; one it booted for
# the run is shut down again afterwards, and one that was booted is left
# as it was.
set -euo pipefail

ios=$(cd "$(dirname "$0")/.." && pwd)
export DEVELOPER_DIR=${DEVELOPER_DIR:-/Applications/Xcode.app/Contents/Developer}
build="$ios/build"

# choose prints the UDID and state of the simulator to run on.
choose() {
  xcrun simctl list devices available -j | python3 -I -c '
import json, re, sys
want = sys.argv[1]
devices = []
for runtime, list_ in json.load(sys.stdin)["devices"].items():
    m = re.search(r"iOS-(\d+)-(\d+)", runtime)
    if not m:
        continue
    for d in list_:
        devices.append(((int(m.group(1)), int(m.group(2))), d))
if want:
    found = [d for _, d in devices if want in (d["udid"], d["name"])]
else:
    phones = [(v, d) for v, d in devices if d["name"].startswith("iPhone")]
    booted = [d for _, d in phones if d["state"] == "Booted"]
    found = booted or [d for _, d in sorted(phones, key=lambda p: p[0], reverse=True)]
if not found:
    sys.exit("no available simulator" + (f" named {want}" if want else " for an iPhone: install an iOS runtime in Xcode"))
print(found[0]["udid"], found[0]["state"])
' "${NODWYN_IOS_SIMULATOR:-}"
}

read -r udid state < <(choose)
if [[ $state != Booted ]]; then
  # Booted here, so shut down here, whatever the tests did.
  trap 'xcrun simctl shutdown "$udid" >/dev/null 2>&1 || true' EXIT
fi

# The project names the entitlements file build.sh writes from the passkey
# hosts; a test build signs with none.
if [[ ! -f "$ios/Nodwyn/Nodwyn.entitlements" ]]; then
  printf '%s\n' '<?xml version="1.0" encoding="UTF-8"?>' \
    '<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">' \
    '<plist version="1.0">' '<dict>' '</dict>' '</plist>' >"$ios/Nodwyn/Nodwyn.entitlements"
fi
(cd "$ios" && xcodegen generate --quiet)
# Built quietly, then run aloud: -quiet would hide why a test failed.
flags=(-project "$ios/Nodwyn.xcodeproj" -scheme Nodwyn -configuration Debug -destination "id=$udid"
  -derivedDataPath "$build/test" CODE_SIGN_IDENTITY=- CODE_SIGN_STYLE=Manual DEVELOPMENT_TEAM=)
xcodebuild -quiet "${flags[@]}" build-for-testing
xcodebuild "${flags[@]}" test-without-building 2>&1 | grep -v -e '^[0-9-]* [0-9:.]* xcodebuild\[[0-9:]*\] \[MT\]' -e '^$'
