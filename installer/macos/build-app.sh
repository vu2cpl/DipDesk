#!/bin/bash
# Build a macOS DipDesk.app bundle. Uses only Go and tools that ship with
# macOS (qlmanage, sips, iconutil, lipo, codesign). Run on macOS.
#
# Output: dist/DipDesk.app (universal2: arm64 + amd64).

set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
VERSION="$(sed -n 's/.*appVersion[^"]*"\([^"]*\)".*/\1/p' "$ROOT/server.go" | head -1)"
if [ -z "$VERSION" ]; then
    echo "could not read appVersion from server.go" >&2
    exit 1
fi

APP="$ROOT/dist/DipDesk.app"
echo "DipDesk $VERSION → $APP"

rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"

# Binary — universal2 if both architectures are reachable.
cd "$ROOT"
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 \
    go build -ldflags "-s -w" -o "$APP/Contents/MacOS/DipDesk-arm64" .
CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 \
    go build -ldflags "-s -w" -o "$APP/Contents/MacOS/DipDesk-amd64" .
lipo -create -output "$APP/Contents/MacOS/DipDesk" \
    "$APP/Contents/MacOS/DipDesk-arm64" \
    "$APP/Contents/MacOS/DipDesk-amd64"
rm "$APP/Contents/MacOS/DipDesk-arm64" "$APP/Contents/MacOS/DipDesk-amd64"

# Icon — render ui/icon.svg at 1024 px, then make an .iconset of every size
# macOS needs, then wrap into a .icns. qlmanage warns to stderr; silence.
TMP="$(mktemp -d)"
trap "rm -rf '$TMP'" EXIT
qlmanage -t -s 1024 -o "$TMP" "$ROOT/ui/icon.svg" >/dev/null 2>&1
BASE="$TMP/icon.svg.png"
ICONSET="$TMP/DipDesk.iconset"
mkdir -p "$ICONSET"
for s in 16 32 64 128 256 512 1024; do
    sips -z "$s" "$s" "$BASE" --out "$ICONSET/icon_${s}x${s}.png" >/dev/null
done
for s in 16 32 128 256 512; do
    d=$((s * 2))
    sips -z "$d" "$d" "$BASE" --out "$ICONSET/icon_${s}x${s}@2x.png" >/dev/null
done
iconutil -c icns "$ICONSET" -o "$APP/Contents/Resources/DipDesk.icns"

# Info.plist — bundle id is a placeholder; replace with your own if you publish
# a signed build. LSUIElement=false keeps a Dock tile.
cat > "$APP/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>CFBundleName</key>                   <string>DipDesk</string>
    <key>CFBundleDisplayName</key>            <string>DipDesk</string>
    <key>CFBundleIdentifier</key>             <string>com.github.myqrplife.dipdesk</string>
    <key>CFBundleVersion</key>                <string>$VERSION</string>
    <key>CFBundleShortVersionString</key>     <string>$VERSION</string>
    <key>CFBundleExecutable</key>             <string>DipDesk</string>
    <key>CFBundleIconFile</key>               <string>DipDesk</string>
    <key>CFBundlePackageType</key>            <string>APPL</string>
    <key>CFBundleInfoDictionaryVersion</key>  <string>6.0</string>
    <key>LSMinimumSystemVersion</key>         <string>11.0</string>
    <key>LSApplicationCategoryType</key>      <string>public.app-category.utilities</string>
    <key>NSHighResolutionCapable</key>        <true/>
    <key>NSHumanReadableCopyright</key>       <string>GNU GPL v3 or later</string>
</dict>
</plist>
PLIST

# Ad-hoc codesign — stops the "app is damaged and can't be opened" dialog
# when the download has a com.apple.quarantine xattr. Does NOT make the app
# Developer-ID-signed or notarized: first-time users still see "Apple cannot
# verify this developer" and must right-click → Open.
codesign --sign - --force --deep "$APP" 2>/dev/null

echo "built: $APP"
echo "size:  $(du -sh "$APP" | awk '{print $1}')"
