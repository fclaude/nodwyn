#!/usr/bin/env bash
# Builds the iPhone app (ADR 64).
#
#   ios/scripts/build.sh sim               build for the simulator
#   ios/scripts/build.sh device UDID       build with development signing and
#                                          install on that iPhone (paired with
#                                          this Mac in Xcode)
#   ios/scripts/build.sh adhoc DIR         archive, export ad hoc, and write
#                                          DIR/nodwyn.ipa, DIR/manifest.plist
#                                          and DIR/index.html for BASE_URL
#
# An ad hoc build installs only on the iPhones registered with the signing
# team before it was built, from an https page that links its manifest
# (itms-services). The team and the bundle identifier are the builder's:
#
#   NODWYN_IOS_TEAM     the Apple developer team id (required for adhoc)
#   NODWYN_IOS_BUNDLE   the bundle identifier (default com.nodwyn.app)
#   BASE_URL            the https address DIR will be served at (required
#                       for adhoc): the manifest names the package by it
#   NODWYN_IOS_PROFILE  a development profile from developer.apple.com to
#                       sign a device build with, instead of Xcode's account
#   NODWYN_IOS_PASSKEY_HOSTS
#                       the consoles' host names whose passkeys the app may
#                       use, space-separated; each console names the app
#                       with nodwyn ui --apple-app TEAMID.BUNDLE. A host the
#                       internet cannot reach (a tailnet name) works only in
#                       a device build, with Settings › Developer ›
#                       Associated Domains Development on, since Apple's
#                       servers cannot fetch its association file
#
# Xcode must be signed in to the team (Settings > Accounts), which lets
# -allowProvisioningUpdates make the app id and the ad hoc profile.
set -euo pipefail

ios=$(cd "$(dirname "$0")/.." && pwd)
export DEVELOPER_DIR=${DEVELOPER_DIR:-/Applications/Xcode.app/Contents/Developer}
bundle=${NODWYN_IOS_BUNDLE:-com.nodwyn.app}
build="$ios/build"

# entitlements writes the app's associated domains: webcredentials for each
# passkey host, in developer mode for a device build (the phone fetches the
# host's association file itself rather than through Apple's servers).
entitlements() {
  local mode=${1:-} hosts=() h
  for h in ${NODWYN_IOS_PASSKEY_HOSTS:-}; do
    case $h in *[!A-Za-z0-9.-]*) echo "NODWYN_IOS_PASSKEY_HOSTS takes host names: not $h" >&2; exit 2 ;; esac
    hosts+=("    <string>webcredentials:$h$mode</string>")
  done
  {
    echo '<?xml version="1.0" encoding="UTF-8"?>'
    echo '<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">'
    echo '<plist version="1.0">'
    echo '<dict>'
    if ((${#hosts[@]})); then
      echo '  <key>com.apple.developer.associated-domains</key>'
      echo '  <array>'
      printf '%s\n' "${hosts[@]}"
      echo '  </array>'
    fi
    echo '</dict>'
    echo '</plist>'
  } >"$ios/Nodwyn/Nodwyn.entitlements"
}

generate() {
  [[ -f "$ios/Nodwyn/Nodwyn.entitlements" ]] || entitlements
  (cd "$ios" && xcodegen generate --quiet)
}

sim() {
  entitlements
  generate
  xcodebuild -quiet -project "$ios/Nodwyn.xcodeproj" -scheme Nodwyn -configuration Debug \
    -destination 'generic/platform=iOS Simulator' -derivedDataPath "$build/sim" \
    PRODUCT_BUNDLE_IDENTIFIER="$bundle" CODE_SIGN_IDENTITY=- CODE_SIGN_STYLE=Manual DEVELOPMENT_TEAM= build
  echo "$build/sim/Build/Products/Debug-iphonesimulator/Nodwyn.app"
}

adhoc() {
  local out=${1:?usage: build.sh adhoc DIR}
  local team=${NODWYN_IOS_TEAM:?set NODWYN_IOS_TEAM to the signing team id}
  local base=${BASE_URL:?set BASE_URL to the https address DIR is served at}
  case $base in https://*) ;; *) echo "BASE_URL must be https: iOS installs only from https" >&2; exit 2 ;; esac
  base=${base%/}
  entitlements
  generate
  local number archive export version
  number=$(date -u +%Y%m%d%H%M)
  archive="$build/adhoc/Nodwyn.xcarchive"
  export="$build/adhoc/export"
  rm -rf "$archive" "$export"
  mkdir -p "$build/adhoc" "$out"

  xcodebuild -quiet -project "$ios/Nodwyn.xcodeproj" -scheme Nodwyn -configuration Release \
    -destination 'generic/platform=iOS' -archivePath "$archive" -allowProvisioningUpdates \
    DEVELOPMENT_TEAM="$team" PRODUCT_BUNDLE_IDENTIFIER="$bundle" CURRENT_PROJECT_VERSION="$number" archive

  cat >"$build/adhoc/ExportOptions.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>method</key><string>release-testing</string>
  <key>teamID</key><string>$team</string>
  <key>signingStyle</key><string>automatic</string>
  <key>thinning</key><string>&lt;none&gt;</string>
</dict>
</plist>
PLIST
  xcodebuild -quiet -exportArchive -archivePath "$archive" -exportPath "$export" \
    -exportOptionsPlist "$build/adhoc/ExportOptions.plist" -allowProvisioningUpdates

  version=$(plutil -extract CFBundleShortVersionString raw "$archive/Products/Applications/Nodwyn.app/Info.plist")
  cp "$export/Nodwyn.ipa" "$out/nodwyn.ipa"
  rsvg-convert -w 57 -h 57 "$ios/../internal/frontend/web/assets/icons/icon.svg" -o "$out/icon-57.png" 2>/dev/null ||
    sips -Z 57 "$ios/Nodwyn/Resources/Assets.xcassets/AppIcon.appiconset/icon-1024.png" --out "$out/icon-57.png" >/dev/null
  sips -Z 512 "$ios/Nodwyn/Resources/Assets.xcassets/AppIcon.appiconset/icon-1024.png" --out "$out/icon-512.png" >/dev/null

  # The manifest iOS reads before it installs: where the package is, and
  # what it is.
  cat >"$out/manifest.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>items</key>
  <array>
    <dict>
      <key>assets</key>
      <array>
        <dict><key>kind</key><string>software-package</string><key>url</key><string>$base/nodwyn.ipa</string></dict>
        <dict><key>kind</key><string>display-image</string><key>url</key><string>$base/icon-57.png</string></dict>
        <dict><key>kind</key><string>full-size-image</string><key>url</key><string>$base/icon-512.png</string></dict>
      </array>
      <key>metadata</key>
      <dict>
        <key>bundle-identifier</key><string>$bundle</string>
        <key>bundle-version</key><string>$version</string>
        <key>kind</key><string>software</string>
        <key>title</key><string>nodwyn</string>
      </dict>
    </dict>
  </array>
</dict>
</plist>
PLIST

  local link
  link="itms-services://?action=download-manifest&amp;url=$(python3 -I -c 'import sys, urllib.parse; print(urllib.parse.quote(sys.argv[1], safe=""))' "$base/manifest.plist")"
  cat >"$out/index.html" <<HTML
<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Install nodwyn</title>
<style>
  body { font: 18px/1.5 -apple-system, system-ui, sans-serif; background: #171613; color: #ece7dc; margin: 0; padding: 48px 24px; }
  main { max-width: 420px; margin: 0 auto; }
  img { width: 96px; height: 96px; border-radius: 22px; }
  h1 { font: 600 34px/1.2 Georgia, serif; margin: 24px 0 8px; }
  a.install { display: block; margin: 28px 0; padding: 16px; border-radius: 12px; background: #4b68d9; color: #fff; text-align: center; text-decoration: none; font-weight: 600; }
  p { color: #b5ae9f; }
</style>
</head>
<body>
<main>
  <img src="icon-512.png" alt="">
  <h1>nodwyn for iPhone</h1>
  <p>Version $version, build $number.</p>
  <a class="install" href="$link">Install</a>
  <p>Open this page in Safari on an iPhone registered with the signing team. After it installs, open nodwyn and type your console's address.</p>
</main>
</body>
</html>
HTML
  echo "Built nodwyn $version ($number) for these devices:"
  unzip -p "$out/nodwyn.ipa" Payload/Nodwyn.app/embedded.mobileprovision | security cms -D 2>/dev/null |
    plutil -extract ProvisionedDevices json -o - - | tr -d '[]"' | tr ',' '\n' | sed 's/^/  /'
  echo
  echo "Serve $out at $base and open $base/ on the iPhone."
}

device() {
  local udid=${1:?usage: build.sh device UDID (xcrun devicectl list devices)}
  local team=${NODWYN_IOS_TEAM:?set NODWYN_IOS_TEAM to the signing team id}
  local app="$build/device/Build/Products/Release-iphoneos/Nodwyn.app"
  entitlements "?mode=developer"
  generate
  if [[ -n ${NODWYN_IOS_PROFILE:-} ]]; then
    signed "$team" "$NODWYN_IOS_PROFILE" "$app"
  else
    xcodebuild -quiet -project "$ios/Nodwyn.xcodeproj" -scheme Nodwyn -configuration Release \
      -destination generic/platform=iOS -derivedDataPath "$build/device" -allowProvisioningUpdates \
      DEVELOPMENT_TEAM="$team" PRODUCT_BUNDLE_IDENTIFIER="$bundle" CURRENT_PROJECT_VERSION="$(date -u +%Y%m%d%H%M)" build
  fi
  xcrun devicectl device install app --device "$udid" "$app"
}

# signed builds the app unsigned and signs it with a development profile
# downloaded from developer.apple.com (NODWYN_IOS_PROFILE), for when Xcode
# has no account signed in to make one: the profile's certificate must be
# in this Mac's keychain, and its app id must be the bundle's, with
# Associated Domains when NODWYN_IOS_PASSKEY_HOSTS names hosts.
signed() {
  local team=$1 profile=$2 app=$3 work="$build/device/sign"
  xcodebuild -quiet -project "$ios/Nodwyn.xcodeproj" -scheme Nodwyn -configuration Release \
    -destination generic/platform=iOS -derivedDataPath "$build/device" CODE_SIGNING_ALLOWED=NO \
    PRODUCT_BUNDLE_IDENTIFIER="$bundle" CURRENT_PROJECT_VERSION="$(date -u +%Y%m%d%H%M)" build
  rm -rf "$work"
  mkdir -p "$work"
  security cms -D -i "$profile" >"$work/profile.plist"
  local appid identity
  appid=$(/usr/libexec/PlistBuddy -c 'Print :Entitlements:application-identifier' "$work/profile.plist")
  if [[ $appid != "$team.$bundle" ]]; then
    echo "$profile is for $appid, not $team.$bundle" >&2
    exit 2
  fi
  # The identity is the profile's certificate, found by its SHA-1.
  identity=$(python3 -I -c 'import hashlib, plistlib, sys; print(hashlib.sha1(plistlib.load(open(sys.argv[1], "rb"))["DeveloperCertificates"][0]).hexdigest().upper())' "$work/profile.plist")
  # The entitlements are the profile's, with the associated domains this
  # build asks for in place of the profile's wildcard.
  # PlistBuddy, since plutil reads the dots in these keys as a path.
  plutil -extract Entitlements xml1 -o "$work/entitlements.plist" "$work/profile.plist"
  local key=:com.apple.developer.associated-domains i=0 domain
  /usr/libexec/PlistBuddy -c "Delete $key" "$work/entitlements.plist" 2>/dev/null || true
  if /usr/libexec/PlistBuddy -c "Print $key" "$ios/Nodwyn/Nodwyn.entitlements" >/dev/null 2>&1; then
    /usr/libexec/PlistBuddy -c "Add $key array" "$work/entitlements.plist"
    while domain=$(/usr/libexec/PlistBuddy -c "Print $key:$i" "$ios/Nodwyn/Nodwyn.entitlements" 2>/dev/null); do
      /usr/libexec/PlistBuddy -c "Add $key:$i string $domain" "$work/entitlements.plist"
      i=$((i + 1))
    done
  fi
  cp "$profile" "$app/embedded.mobileprovision"
  codesign --force --timestamp=none --generate-entitlement-der --sign "$identity" --entitlements "$work/entitlements.plist" "$app"
}

case "${1:-}" in
  sim) sim ;;
  device) shift; device "$@" ;;
  adhoc) shift; adhoc "$@" ;;
 *) sed -n '2,33p' "$0" | sed 's/^# \{0,1\}//'; exit 2 ;;
esac
