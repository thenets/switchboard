#!/bin/sh
set -eu
cd "$(dirname "$0")"
swift build -c release
bin=$(swift build -c release --show-bin-path)
app="$PWD/.build/Switchboard.app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
cp "$bin/Switchboard" "$app/Contents/MacOS/"
cp Info.plist "$app/Contents/"
icons=.build/Switchboard.iconset
mkdir -p "$icons"
for size in 16 32 128 256 512; do
    for scale in 1 2; do
        suffix=""
        if [ "$scale" = 2 ]; then suffix="@2x"; fi
        pixels=$((size * scale))
        sips -z "$pixels" "$pixels" ../ios/Sources/Assets.xcassets/AppIcon.appiconset/AppIcon.png \
            --out "$icons/icon_${size}x${size}$suffix.png" >/dev/null
    done
done
iconutil -c icns "$icons" -o "$app/Contents/Resources/Switchboard.icns"
codesign --force --sign - "$app"
echo "$app"
