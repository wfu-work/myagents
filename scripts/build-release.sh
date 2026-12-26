#!/usr/bin/env bash
# Build artifacts on Apple Silicon. Android is signed separately on Linux.
set -euo pipefail
cd "$(dirname "$0")/.."

tag=${1:?usage: build-release.sh vMAJOR.MINOR.PATCH OUTPUT_DIR}
out=${2:?provide an empty output directory}
if [[ ! $tag =~ ^v(0|[1-9][0-9]{0,3})\.(0|[1-9][0-9]{0,2})\.(0|[1-9][0-9]{0,2})$ ]]; then
  echo "Expected a stable version tag such as v0.7.0" >&2
  exit 1
fi
version=${tag#v}
number=$((BASH_REMATCH[1] * 1000000 + BASH_REMATCH[2] * 1000 + BASH_REMATCH[3]))
if ((number < 1 || number > 2100000000)); then
  echo "Invalid Android versionCode: $number" >&2
  exit 1
fi
mkdir -p "$out"
out=$(cd "$out" && pwd)
if [[ -n $(ls -A "$out") ]]; then
  echo "Output directory must be empty" >&2
  exit 1
fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
dist="$work/dist"
name="MyAgents-$tag"
nsgo build -target macos_arm64,android_arm64,ios,ios_simulator \
  -version "$version" -build-number "$number" -channel none -release \
  -installers=false -open=false -output "$dist"

mac="$dist/MyAgents-$version-macos_arm64/MyAgents.app"
sim="$dist/MyAgents-$version-ios_simulator/MyAgents.app"
device="$dist/MyAgents-$version-ios/MyAgents.app"
ipa="$dist/MyAgents-$version-ios/MyAgents.ipa"
apk="$dist/MyAgents-$version-android_arm64/MyAgents.apk"
codesign --verify --deep --strict "$mac"
codesign --verify --deep --strict "$sim"
for plist in "$mac/Contents/Info.plist" "$sim/Info.plist" "$device/Info.plist"; do
  test "$(plutil -extract CFBundleShortVersionString raw "$plist")" = "$version"
  test "$(plutil -extract CFBundleVersion raw "$plist")" = "$number"
done
test ! -f "$device/embedded.mobileprovision"
unzip -tq "$ipa"
unzip -Z1 "$ipa" > "$work/ipa.files"
grep -qx 'Payload/MyAgents.app/MyAgents' "$work/ipa.files"
unzip -tq "$apk"

bundle="$work/$name"
bridge=internal/agent/claude/bridge
mkdir -p "$bundle/runtime" "$bundle/scripts" "$bundle/$bridge" "$bundle/assets"
ditto "$mac" "$bundle/MyAgents.app"
go build -trimpath -o "$bundle/runtime/myagentsd" ./cmd/myagentsd
install -m 755 scripts/{install,stop}-macos.command "$bundle/scripts/"
cp "$bridge"/{claude.mjs,package.json,package-lock.json} "$bundle/$bridge/"
cp README.md "$bundle/"
cp assets/logo.svg "$bundle/assets/"
cp -R docs "$bundle/"
ditto -c -k --norsrc --keepParent "$bundle" "$out/$name-macOS-arm64.zip"
ditto -c -k --norsrc --keepParent "$sim" "$out/$name-iOS-Simulator-arm64.zip"
cp "$ipa" "$out/$name-iOS-unsigned.ipa"
cp "$apk" "$out/$name-Android-arm64.apk"
for archive in "$out"/*.zip; do unzip -tq "$archive"; done
