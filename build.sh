#!/bin/bash
# Builds both editions into dist/. Needs Go; runs on macOS or Linux. The Mac app
# must carry a signature of its own (ad hoc, no account needed), or Apple silicon
# calls it damaged. On Linux that takes rcodesign, from
# https://github.com/indygreg/apple-platform-rs/releases
#   HackFix-Mac.zip      HackFix.app, for after macOS is installed
#   HackFix-Windows.zip  HackFix.exe, which carries HackFix-Mac.zip along to the USB drive
# rsrc_windows_amd64.syso (icon, version, manifest) comes from winres/:
#   go run github.com/tc-hib/go-winres@v0.3.3 make --in winres/winres.json --out rsrc --arch amd64
set -eu
cd "$(dirname "$0")"
export GOTOOLCHAIN=go1.24.11 CGO_ENABLED=0 GOARCH=amd64
X="-X main.knowURL=${KNOW_URL:-}" # where newer copies of data/know.json are published, if anywhere
V=$(sed -n 's/^const appVersion = "\(.*\)"$/\1/p' build.go)
A=dist/HackFix.app/Contents
mkdir -p "$A/MacOS" "$A/Resources"
for c in amd64 arm64; do GOOS=darwin GOARCH=$c go build -trimpath -ldflags="-s -w $X" -o dist/mac-$c .; done
GOARCH= go run scripts/fat.go "$A/MacOS/HackFix" dist/mac-amd64 dist/mac-arm64 # one app for Intel and Apple silicon
rm dist/mac-amd64 dist/mac-arm64
cp data/HackFix.icns THIRD-PARTY.txt "$A/Resources/"
cat > "$A/Info.plist" <<P
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleName</key><string>HackFix</string>
<key>CFBundleIdentifier</key><string>app.hackfix</string>
<key>CFBundleExecutable</key><string>HackFix</string>
<key>CFBundleIconFile</key><string>HackFix</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleShortVersionString</key><string>$V</string>
<key>CFBundleVersion</key><string>$V</string>
<key>LSMinimumSystemVersion</key><string>11.0</string>
<key>LSUIElement</key><true/>
</dict></plist>
P
if command -v codesign >/dev/null; then codesign --force --sign - dist/HackFix.app; else "${RCODESIGN:-rcodesign}" sign dist/HackFix.app; fi
rm -f dist/HackFix-Mac.zip dist/HackFix-Windows.zip
(cd dist && zip -qr HackFix-Mac.zip HackFix.app)
GOOS=windows go build -trimpath -ldflags="-s -w -H=windowsgui $X" -o dist/HackFix.exe .
zip -qj dist/HackFix-Windows.zip dist/HackFix.exe THIRD-PARTY.txt
ls -l dist
