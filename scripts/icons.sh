#!/bin/sh
# Regenerate package resources from the same SVG that the NSGo UI embeds.
set -eu
cd "$(dirname "$0")/../assets"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
src=logo.svg

# Full bleed for iOS, the legacy Android launcher and the white launch screen.
rsvg-convert -b white -w 1024 -h 1024 -o Icon.png "$src"

# On Android the launcher supplies the mask and the white background.
# Render 72dp of artwork in a 108dp xxxhdpi canvas, with room for motion.
echo 'rect { display: none; }' > "$tmp/foreground.css"
echo 'rect { display: none; } path { fill: white !important; }' > "$tmp/monochrome.css"
for layer in foreground monochrome; do
    rsvg-convert --page-width 432 --page-height 432 --top 72 --left 72 \
        -w 288 -h 288 -s "$tmp/$layer.css" -o "android-$layer.png" "$src"
done

# Preserve the rounded tile and optical inset on the macOS icon grid.
mkdir "$tmp/AppIcon.iconset"
for size in 16 32 128 256 512; do
    for scale in 1 2; do
        pixels=$((size * scale))
        pad=$(((pixels * 100 + 512) / 1024))
        side=$((pixels - 2 * pad))
        suffix=""
        if [ "$scale" = 2 ]; then suffix="@2x"; fi
        rsvg-convert --page-width "$pixels" --page-height "$pixels" --left "$pad" --top "$pad" \
            -w "$side" -h "$side" -o "$tmp/AppIcon.iconset/icon_${size}x${size}$suffix.png" "$src"
    done
done
iconutil -c icns "$tmp/AppIcon.iconset" -o AppIcon.icns
