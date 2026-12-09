# Brand assets

Design masters for the Android app. Nothing here is read at build time except
through the commands below.

| File | Role |
|---|---|
| `master.png` | 2048x2048 master render of the launcher icon (source of truth for the coloured icon). |
| `ic_stat_thumbwave.svg` | Notification small icon master (flat white silhouette). |
| `ic_launcher_monochrome.svg` | Themed-icon (Android 13+) silhouette master. Currently unused. |
| `banner.jpeg`, `master_with_bg*.jpeg` | Store / README artwork. Not shipped in the APK. |

## Regenerating the launcher icon

The launcher icon is **raster**: `master.png` is cropped to the tile, the tile's
rounded corners are filled with the background colour, and the result is scaled
to 74/108 of each adaptive-icon layer so the glyph stays inside the inner 72dp
visible circle.

```bash
# tile bounds in master.png (measured), rim trimmed by 40px
magick assets/master.png -crop 1570x1570+240+239 +repage /tmp/tile.png
magick -size 1570x1570 xc:'#2A3546' \
  \( /tmp/tile.png \( -size 1570x1570 xc:black -fill white \
       -draw 'roundrectangle 0,0 1569,1569 500,500' \) -alpha off \
     -compose CopyOpacity -composite \) -compose Over -composite /tmp/square.png

for pair in mdpi:108 hdpi:162 xhdpi:216 xxhdpi:324 xxxhdpi:432; do
  d=${pair%%:*}; s=${pair##*:}
  art=$(python3 -c "print(int(round($s*74/108)))")
  magick /tmp/square.png -resize ${art}x${art} -background none \
    -gravity center -extent ${s}x${s} \
    "android/app/src/main/res/mipmap-$d/ic_launcher_foreground.png"
done
```

`#2A3546` must match `ic_launcher_background` in
`android/app/src/main/res/values/colors.xml`.
