#!/usr/bin/env bash
set -euo pipefail

# Put a macOS executable in an application bundle, and check the bundle.
version=${1:?usage: bash packaging/macos.sh VERSION EXECUTABLE ARCH}
executable=${2:?usage: bash packaging/macos.sh VERSION EXECUTABLE ARCH}
arch=${3:?usage: bash packaging/macos.sh VERSION EXECUTABLE ARCH}
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
app="$stage/Jive Vocals.app"
bin="$app/Contents/MacOS"
resources="$app/Contents/Resources"
icons="$stage/JiveVocals.iconset"
mkdir -p "$bin" "$resources" "$icons" artifacts
cp packaging/Info.plist "$app/Contents/"
plutil -insert CFBundleShortVersionString -string "$version" "$app/Contents/Info.plist"
plutil -insert CFBundleVersion -string "$version" "$app/Contents/Info.plist"

# The icon has no size of its own. Give it the largest one, so that sips never enlarges a bitmap.
sed 's/<svg /<svg width="1024" height="1024" /' pages/icon.svg >"$stage/icon.svg"
for size in 16 32 128 256 512; do
    sips -s format png -z "$size" "$size" "$stage/icon.svg" --out "$icons/icon_${size}x${size}.png"
    sips -s format png -z "$((size * 2))" "$((size * 2))" "$stage/icon.svg" --out "$icons/icon_${size}x${size}@2x.png"
done
iconutil -c icns "$icons" -o "$resources/JiveVocals.icns"
cp internal/desktop/fonts/*-OFL.txt internal/fonts/NotoSansCJK-OFL.txt "$resources/"
cp internal/desktop/icons/OFL.txt "$resources/FontAwesome-OFL.txt"
cp internal/desktop/flags/LICENSE "$resources/flag-icons-LICENSE"

install -m755 "$executable" "$bin/Jive Vocals"
codesign --force --sign - "$bin/Jive Vocals"
codesign --force --sign - "$app"
archive="artifacts/jive-vocals-$version-macos-$arch.zip"
ditto -c -k --keepParent "$app" "$archive"

ditto -x -k "$archive" "$stage/verify"
app="$stage/verify/Jive Vocals.app"
codesign --verify --deep --strict --verbose "$app"
otool -L -l "$app/Contents/MacOS/Jive Vocals" | awk '
    /\(compatibility version/ && $1 !~ /^\/(usr\/lib|System\/Library)\// ||
    $1 == "cmd" && $2 == "LC_RPATH" {
        print "Unexpected library or search path:", $0
        exit 1
    }'
"$app/Contents/MacOS/Jive Vocals" --version | grep -Fx "Version: $version"
