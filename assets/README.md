# Brand assets

Design masters for the Android app. Nothing here is read at build time except
through the commands below.

| File | Role |
|---|---|
| `master.png` | 2048x2048 master render of the launcher icon (source of truth for the coloured icon). |
| `ic_stat_thumbwave.svg` | Notification small icon master (flat white silhouette). |
| `ic_launcher_monochrome.svg` | Themed-icon (Android 13+) silhouette master (traced from `master.png`). Shipped as `drawable/ic_launcher_monochrome.xml` in `mipmap-anydpi-v33`. |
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

## Regenerating the monochrome / notification silhouette

Both `ic_launcher_monochrome.xml` and `ic_stat_thumbwave.xml` are potrace traces
of the bright glyph in `master.png` (same 74/108 dp envelope). Rebuild by
extracting a luminance mask from the tile crop, potracing it to SVG paths, then
wrapping the paths in a `<vector>` with the 1024-unit potrace coordinates mapped
via `translate(17,91) scale(0.0072265625,-0.0072265625)` (108dp) or the 24dp
equivalent (`translate(3.778,20.222) scale(0.016059,-0.016059)`). See the
generation recipe used in commit `feat(android): add monochrome launcher icon from master art`.
