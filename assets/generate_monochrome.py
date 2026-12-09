#!/usr/bin/env python3
"""Generate monochrome/notification silhouettes from logo_solid.svg.

The coloured icon is rendered from `assets/logo_solid.svg` as PNG layers
(see README.md). The themed-icon layer and the notification small icon are
solid-white derivatives of the same geometry:

* controller body in white, split seam disappears (single colour);
* grip ripples become transparent negative-space bands (evenOdd holes);
* the thumbstick disc becomes a transparent hole, with its four tick
  marks kept as white shapes inside the hole at 108dp (dropped at 24dp,
  where they would vanish, and the ripple bands are thickened).

One evenOdd path does all of this: body (filled) + ripple bands and disc
(holes) + ticks (filled again inside the disc hole).

Output: the two SVG masters in assets/ and the two VectorDrawables in
android/app/src/main/res/drawable/.
"""
import math
import os

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
RES = os.path.join(ROOT, "android/app/src/main/res/drawable")

# Controller body outline from logo_solid.svg (1024-space), centre ~(512, 510).
BODY = ("M512 350L448 350C424 350 412 326 382 326C322 326 286 374 268 446"
        "L240 572C228 634 250 694 304 694C340 694 366 662 392 630"
        "C408 610 424 606 454 606L570 606C600 606 616 610 632 630"
        "C658 662 684 694 720 694C774 694 796 634 784 572L756 446"
        "C738 374 702 326 642 326C612 326 600 350 576 350Z")

STICK_CX, STICK_CY, STICK_R = 512, 488, 74

# Ripple centreline beziers (start, control, end) from logo_solid.svg arcs.
RIPPLES = [
    ((332, 504), (298, 570), (368, 594)),   # left outer
    ((372, 508), (335, 550), (398, 572)),   # left inner
    ((692, 504), (726, 570), (656, 594)),   # right outer (mirror)
    ((652, 508), (689, 550), (626, 572)),   # right inner (mirror)
]

# Thumbstick ticks: identical 18x9 rects at radius 38..56 from stick centre.
TICKS = [
    (507.5, 432, 9, 18),    # top
    (507.5, 526, 9, 18),    # bottom
    (456, 483.5, 18, 9),    # left
    (550, 483.5, 18, 9),    # right
]


def bezier_points(p0, p1, p2, n=14):
    pts = []
    for i in range(n + 1):
        t = i / n
        mt = 1 - t
        x = mt * mt * p0[0] + 2 * mt * t * p1[0] + t * t * p2[0]
        y = mt * mt * p0[1] + 2 * mt * t * p1[1] + t * t * p2[1]
        pts.append((x, y))
    return pts


def band_path(p0, p1, p2, width):
    """Filled band with round caps around a quadratic bezier centreline."""
    pts = bezier_points(p0, p1, p2)
    hw = width / 2.0
    left, right, tangents = [], [], []
    for i, (x, y) in enumerate(pts):
        if i == 0:
            dx, dy = pts[1][0] - x, pts[1][1] - y
        elif i == len(pts) - 1:
            dx, dy = x - pts[-2][0], y - pts[-2][1]
        else:
            dx, dy = pts[i + 1][0] - pts[i - 1][0], pts[i + 1][1] - pts[i - 1][1]
        norm = math.hypot(dx, dy) or 1.0
        nx, ny = -dy / norm, dx / norm
        left.append((x + nx * hw, y + ny * hw))
        right.append((x - nx * hw, y - ny * hw))
        tangents.append((dx / norm, dy / norm))
    # Round caps: semicircle from one side of the band around the endpoint
    # (through the tangent direction) to the other side.
    def cap(centre, normal, tangent, flip):
        out = []
        for k in range(1, 4):
            th = math.pi * k / 4.0
            s = -1.0 if flip else 1.0
            out.append((
                centre[0] + hw * (s * math.cos(th) * normal[0] + math.sin(th) * tangent[0]),
                centre[1] + hw * (s * math.cos(th) * normal[1] + math.sin(th) * tangent[1]),
            ))
        return out

    outline = list(left)
    end_normal = (-tangents[-1][1], tangents[-1][0])
    outline += cap(pts[-1], end_normal, tangents[-1], flip=False)
    outline += list(reversed(right))
    # Start cap: from the right side around behind the start point, where
    # the outward direction is opposite the start tangent.
    neg_tan = (-tangents[0][0], -tangents[0][1])
    start_normal = (-tangents[0][1], tangents[0][0])
    outline += cap(pts[0], start_normal, neg_tan, flip=True)
    d = "M" + "L".join("%.1f %.1f" % p for p in outline) + "Z"
    return d


def circle_path(cx, cy, r):
    return ("M%d %dA%d %d 0 1 0 %d %dA%d %d 0 1 0 %d %dZ"
            % (cx - r, cy, r, r, cx + r, cy, r, r, cx - r, cy))


def rect_path(x, y, w, h):
    return "M%g %gH%gV%gH%gZ" % (x, y, x + w, y + h, x)


def silhouette_path(ripple_width, with_ticks):
    parts = [BODY]
    for p0, p1, p2 in RIPPLES:
        parts.append(band_path(p0, p1, p2, ripple_width))
    parts.append(circle_path(STICK_CX, STICK_CY, STICK_R))  # disc hole
    if with_ticks:
        for x, y, w, h in TICKS:
            parts.append(rect_path(x, y, w, h))
    return "".join(parts)


def render_svg(viewport, path_data, scale, tx, ty):
    return ('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" '
            'width="%d" height="%d">\n'
            '<g transform="translate(%g,%g) scale(%g)">'
            '<path d="%s" fill="#FFFFFF" fill-rule="evenodd"/></g>\n</svg>\n'
            % (viewport, viewport, viewport, viewport, tx, ty, scale, path_data))


def render_xml(viewport, path_data, scale, tx, ty, themed):
    comment = ("<!-- Themed-icon (Android 13+) monochrome layer: solid-white silhouette\n"
               "     derived from assets/logo_solid.svg (body + negative-space ripples\n"
               "     and thumbstick disc, tick marks kept inside the disc hole).\n"
               "     Same envelope as the coloured foreground so both layers register. -->"
               if themed else
               "<!-- Notification small icon (24dp): solid-white silhouette derived\n"
               "       from assets/logo_solid.svg; tinted by the system. -->")
    return ('<?xml version="1.0" encoding="utf-8"?>\n%s\n'
            '<vector xmlns:android="http://schemas.android.com/apk/res/android"\n'
            '    android:width="%ddp"\n'
            '    android:height="%ddp"\n'
            '    android:viewportWidth="%d"\n'
            '    android:viewportHeight="%d">\n'
            '    <group\n'
            '        android:scaleX="%g"\n'
            '        android:scaleY="%g"\n'
            '        android:translateX="%g"\n'
            '        android:translateY="%g">\n'
            '        <path\n'
            '            android:fillColor="#FFFFFFFF"\n'
            '            android:fillType="evenOdd"\n'
            '            android:pathData="%s" />\n'
            '    </group>\n'
            '</vector>\n'
            % (comment, viewport, viewport, viewport, viewport,
               scale, scale, tx, ty, path_data))


def main():
    # Themed icon: same 1.05x envelope as the coloured foreground (see README).
    scale = 108 / 1024 * 1.05
    tx, ty = 54 - 512 * scale, 54 - 510 * scale
    mono_path = silhouette_path(ripple_width=16, with_ticks=True)

    # Notification: glyph scaled to ~20dp wide; ripples thickened, ticks dropped.
    stat_scale = 24 / 1024 * 1.5
    stat_tx, stat_ty = 12 - 512 * stat_scale, 12 - 510 * stat_scale
    stat_path = silhouette_path(ripple_width=30, with_ticks=False)

    outputs = {
        os.path.join(ROOT, "assets/ic_launcher_monochrome.svg"):
            render_svg(108, mono_path, scale, tx, ty),
        os.path.join(ROOT, "assets/ic_stat_thumbwave.svg"):
            render_svg(24, stat_path, stat_scale, stat_tx, stat_ty),
        os.path.join(RES, "ic_launcher_monochrome.xml"):
            render_xml(108, mono_path, scale, tx, ty, True),
        os.path.join(RES, "ic_stat_thumbwave.xml"):
            render_xml(24, stat_path, stat_scale, stat_tx, stat_ty, False),
    }
    for path, content in outputs.items():
        with open(path, "w") as fh:
            fh.write(content)
        print("wrote", os.path.relpath(path, ROOT))


if __name__ == "__main__":
    main()
