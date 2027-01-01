#!/usr/bin/env bash
set -euo pipefail

# SC-010 verifies the distributed app, including the original vendor signature.
app=${1:?Specify the signed CompozyOS.app path.}
source_dir=desktop/.artifacts/native-apps
target="${app}/Contents/Resources/native-apps"
for item in LICENSE THIRD_PARTY_NOTICES.md driver.json CuaDriver.app; do
  diff -qr "${source_dir}/${item}" "${target}/${item}"
done
test -s "${target}/LICENSE"
test -s "${target}/THIRD_PARTY_NOTICES.md"
test -x "${target}/input-detector"
codesign --verify --strict --verbose=2 "${target}/input-detector"
codesign --verify --deep --strict --verbose=2 "${target}/CuaDriver.app"
codesign --display --entitlements - --xml "${target}/CuaDriver.app" |
  python3 -c 'import plistlib,sys
if plistlib.loads(sys.stdin.buffer.read()).get("com.apple.security.automation.apple-events") is not True:
    sys.exit("missing_apple_events_entitlement")'
codesign --verify --deep --strict --verbose=2 "${app}"
xcrun stapler validate "${app}"
spctl --assess --type execute --verbose=4 "${app}"
