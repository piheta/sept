#!/bin/sh
# Signs the Mac app that GitHub built, lets Apple check it, and packs it for people
# (sept-macos.dmg) and for installed apps (sept-macos.zip).
# usage: build/darwin/sign.sh <folder with sept-macos-unsigned.zip>
#
# It needs a "Developer ID Application" certificate in the keychain, and a login for
# Apple's check, which `xcrun notarytool store-credentials sept-notary` saves there.
set -eu
dir=$(cd "$1" && pwd)
cd "$(dirname "$0")/../.."
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
app=$work/Sept.app

sign() { codesign --force --timestamp --sign "Developer ID Application" "$@"; }

# Apple's answer is attached to the file, so that a Mac can open it offline too.
check() {
	xcrun notarytool submit "$1" --keychain-profile sept-notary --wait --timeout 1h
	xcrun stapler staple -q "$2"
}

ditto -xk "$dir/sept-macos-unsigned.zip" "$work"
sign --options runtime --entitlements build/darwin/sept.entitlements "$app"
(cd "$work" && zip -qry sent.zip Sept.app)
check "$work/sent.zip" "$app"
spctl --assess --type execute "$app"
rm -f "$dir/sept-macos.zip" "$dir/sept-macos.dmg"
(cd "$work" && zip -qry "$dir/sept-macos.zip" Sept.app)

go run ./cmd/dmg -app "$app" -out "$dir/sept-macos.dmg"
sign "$dir/sept-macos.dmg"
check "$dir/sept-macos.dmg" "$dir/sept-macos.dmg"
spctl --assess --type open --context context:primary-signature "$dir/sept-macos.dmg"
