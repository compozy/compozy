#!/usr/bin/env bash
# Builds the gomobile binding of sdk/mobilebridge for one platform and links it into this module.
# EAS runs it from the app's `eas-build-pre-install` hook, because EAS runners do not have the
# artifacts of the GitHub mobilebridge job. The later `eas-build-post-install` hook is too late on
# iOS: it runs after `pod install`, and CocoaPods must find the framework. It uses the same flags as .github/workflows/mobilebridge.yml.
#
# Usage: build-mobilebridge.sh [ios|android]   (default: $EAS_BUILD_PLATFORM)
# Env:   GO_VERSION (default 1.27.5), GOMOBILE_VERSION (default: the pin below),
#        COMPOZY_MOBILEBRIDGE_DIR (skip the build and link this directory instead).
set -euo pipefail

platform="${1:-${EAS_BUILD_PLATFORM:-}}"
case "$platform" in
  ios | android) ;;
  *) echo "usage: build-mobilebridge.sh ios|android" >&2; exit 2 ;;
esac

module_dir=$(cd "$(dirname "$0")/.." && pwd)
repo_root=$(cd "$module_dir/../../.." && pwd)

if [[ -n ${COMPOZY_MOBILEBRIDGE_DIR:-} ]]; then
  exec node "$module_dir/scripts/link-mobilebridge.mjs" --platform "$platform"
fi

go_version="${GO_VERSION:-1.27.5}"
# Keep this pin equal to GOMOBILE_VERSION in .github/workflows/mobilebridge.yml.
gomobile_version="${GOMOBILE_VERSION:-v0.0.0-20261210021432-8278c22f72ca}"
tools="${TMPDIR:-/tmp}/compozy-mobilebridge-tools"
mkdir -p "$tools"

if ! command -v go >/dev/null || [[ $(go env GOVERSION) != "go$go_version" ]]; then
  os=$(uname -s | tr '[:upper:]' '[:lower:]')
  arch=$(uname -m)
  case "$arch" in x86_64) arch=amd64 ;; aarch64 | arm64) arch=arm64 ;; esac
  if [[ ! -x $tools/go/bin/go ]]; then
    curl -fsSL "https://go.dev/dl/go${go_version}.${os}-${arch}.tar.gz" | tar -xz -C "$tools"
  fi
  export PATH="$tools/go/bin:$PATH"
fi
export GOPATH="$tools/gopath"
export PATH="$GOPATH/bin:$PATH"

go install "golang.org/x/mobile/cmd/gomobile@${gomobile_version}"
# gomobile init installs gobind@latest, so install the pinned gobind after it.
gomobile init
go install "golang.org/x/mobile/cmd/gobind@${gomobile_version}"

# gomobile bind needs golang.org/x/mobile/bind in the module graph. Bind from a scratch copy of
# go.mod and go.sum so the checkout stays unchanged.
cd "$repo_root"
cp go.mod "$tools/go.mod.bak"
cp go.sum "$tools/go.sum.bak"
restore() {
  cp "$tools/go.mod.bak" "$repo_root/go.mod"
  cp "$tools/go.sum.bak" "$repo_root/go.sum"
}
trap restore EXIT
go get "golang.org/x/mobile/bind@${gomobile_version}"

out="$repo_root/sdk/mobilebridge/build"
if [[ $platform == ios ]]; then
  mkdir -p "$out/ios"
  gomobile bind -target=ios,iossimulator -iosversion 17.4 -trimpath -ldflags="-s -w" \
    -o "$out/ios/Mobilebridge.xcframework" ./sdk/mobilebridge
else
  # EAS Android images ship an NDK. gomobile reads ANDROID_NDK_HOME or the ndk under ANDROID_HOME.
  if [[ -z ${ANDROID_NDK_HOME:-} && -n ${ANDROID_HOME:-} && -d $ANDROID_HOME/ndk ]]; then
    ANDROID_NDK_HOME="$ANDROID_HOME/ndk/$(ls "$ANDROID_HOME/ndk" | sort -V | tail -1)"
    export ANDROID_NDK_HOME
  fi
  mkdir -p "$out/android"
  # gobind copies the Go comments to the Java files as UTF-8. EAS runners have an ASCII locale, and
  # javac reads its sources with that encoding.
  export JAVA_TOOL_OPTIONS="${JAVA_TOOL_OPTIONS:+$JAVA_TOOL_OPTIONS }-Dfile.encoding=UTF-8"
  # Google Play requires 16 KB page alignment, and gomobile does not set it.
  gomobile bind -target=android -androidapi 26 -trimpath \
    -ldflags="-s -w -extldflags=-Wl,-z,max-page-size=16384" \
    -o "$out/android/mobilebridge.aar" ./sdk/mobilebridge
fi

node "$module_dir/scripts/link-mobilebridge.mjs" --platform "$platform"
