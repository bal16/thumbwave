#!/usr/bin/env python3
"""Generate monochrome/notification silhouettes from logo_solid.svg (D5 master).

The coloured icon is rendered from `assets/logo_solid.svg` as PNG layers
(see README.md). The themed-icon layer and the notification small icon are
solid-white derivatives of the same D5 geometry (256-space):

* controller body in white, colour seam disappears (single colour);
* the two exchange-arc bands and the two stick disc rings become
  transparent negative-space holes (evenOdd);
* each stick cap is kept as a white island inside its ring hole at 108dp;
  at 24dp the arcs are dropped entirely (small-size cut) because they
  would merge into a blob, leaving the two unequal discs.

Geometry system (see kit-d5-v2/GUIDELINES.md): centres (80,108) / (176,136),
radii 28 / 20, ring thickness 9 (caps 19 / 11), arc centreline radii 41 / 33
(gap 8 from the rings, shared stroke 10), spans +/-38 degrees around the
inter-centre axis.

Output: the two SVG masters in assets/ and the two VectorDrawables in
android/app/src/main/res/drawable/.
"""
import math
import os

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
RES = os.path.join(ROOT, "android/app/src/main/res/drawable")

# Controller body outline in 256-space (same path as logo_solid.svg).
BODY = ("M104 64L152 64C170 64 184 62 196 74C214 90 224 118 228 148"
        "C231 172 222 190 204 190C190 190 181 179 172 165"
        "C166 156 160 154 150 154L106 154C96 154 90 156 84 165"
        "C75 179 66 190 52 190C34 190 25 172 28 148"
        "C32 118 42 90 60 74C72 62 86 64 104 64Z")

# Optical centre of the glyph bbox on the 256 canvas.
CX, CY = 128, 127
GLYPH_W = 201.2  # bbox width in 256-space

# (centre, ring radius, cap radius) per stick.
DISCS = [((80, 108), 28, 19), ((176, 136), 20, 11)]

# Exchange arcs: (centre, centreline radius, start deg, end deg), angles in
# screen coordinates (0 = +x, positive clockwise), ordered lower -> upper.
AXIS_DEG = math.degrees(math.atan2(28, 96))  # 16.26, direction big -> small stick
ARCS = [
    ((80, 108), 41, AXIS_DEG + 38, AXIS_DEG - 38),
    ((176, 136), 33, AXIS_DEG + 180 - 38, AXIS_DEG + 180 + 38),
]
ARC_WIDTH = 10


def band_from_points(pts, width):
    """Filled band with round caps around a polyline centreline."""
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
    neg_tan = (-tangents[0][0], -tangents[0][1])
    start_normal = (-tangents[0][1], tangents[0][0])
    outline += cap(pts[0], start_normal, neg_tan, flip=True)
    return "M" + "L".join("%.1f %.1f" % p for p in outline) + "Z"


def arc_band_path(centre, radius, start_deg, end_deg, width, steps=24):
    pts = []
    for i in range(steps + 1):
        a = math.radians(start_deg + (end_deg - start_deg) * i / steps)
        pts.append((centre[0] + radius * math.cos(a), centre[1] + radius * math.sin(a)))
    return band_from_points(pts, width)


def circle_path(cx, cy, r):
    return ("M%g %gA%g %g 0 1 0 %g %gA%g %g 0 1 0 %g %gZ"
            % (cx - r, cy, r, r, cx + r, cy, r, r, cx - r, cy))


def silhouette_path(with_arcs):
    parts = [BODY]
    if with_arcs:
        for centre, radius, a0, a1 in ARCS:
            parts.append(arc_band_path(centre, radius, a0, a1, ARC_WIDTH))
    for (cx, cy), ring_r, cap_r in DISCS:
        parts.append(circle_path(cx, cy, ring_r))   # ring hole
        parts.append(circle_path(cx, cy, cap_r))    # cap island inside the hole
    return "".join(parts)


def render_svg(viewport, path_data, scale, tx, ty):
    return ('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" '
            'width="%d" height="%d">\n'
            '<g transform="translate(%g,%g) scale(%g)">'
            '<path d="%s" fill="#FFFFFF" fill-rule="evenodd"/></g>\n</svg>\n'
            % (viewport, viewport, viewport, viewport, tx, ty, scale, path_data))


def render_xml(viewport, path_data, scale, tx, ty, themed):
    comment = ("<!-- Themed-icon (Android 13+) monochrome layer: solid-white silhouette\n"
               "     derived from assets/logo_solid.svg (D5): body + negative-space\n"
               "     exchange arcs and two stick disc rings, caps kept as islands.\n"
               "     Same envelope as the coloured foreground so both layers register. -->"
               if themed else
               "<!-- Notification small icon (24dp): solid-white small-size cut derived\n"
               "       from assets/logo_solid.svg (arcs dropped); tinted by the system. -->")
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
    # Themed icon: same envelope as the coloured foreground (74% of the
    # 108dp layer, see README) so both layers register. The factor fits the
    # farthest glyph point (108.7 units from the bbox centre, grip tips)
    # inside the 66dp keyline circle with margin at every density.
    scale = 108 / 256 * 0.74
    tx, ty = 54 - CX * scale, 54 - CY * scale
    mono_path = silhouette_path(with_arcs=True)

    # Notification: small-size cut (no arcs), glyph ~20dp wide in 24dp.
    stat_scale = 20.0 / GLYPH_W
    stat_tx, stat_ty = 12 - CX * stat_scale, 12 - CY * stat_scale
    stat_path = silhouette_path(with_arcs=False)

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
