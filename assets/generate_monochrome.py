#!/usr/bin/env python3
"""Generate the monochrome/notification silhouettes from master_vector.svg.

The coloured icon is rendered from `master_vector.svg` as PNG layers (see
README.md). Its gradients cannot be used in an Android VectorDrawable, so the
themed-icon layer and the notification small icon are simplified derivatives
of the same geometry, in solid white:

* main ribbon, inner double-headed arc, one ripple arc per lobe;
* the thin outer orbit arcs are thickened for the 108dp themed icon and
  dropped entirely at 24dp, where they would vanish;
* the knob becomes an annulus with four tick marks (108dp) or a solid disc
  (24dp).

Output: the two SVG masters in assets/ and the two VectorDrawables in
android/app/src/main/res/drawable/.
"""
import os

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
RES = os.path.join(ROOT, "android/app/src/main/res/drawable")

RIBBON = ("M252 164C220 164 198 140 162 142C114 145 92 200 92 256"
          "C92 312 114 367 162 370C198 372 224 342 266 336"
          "C226 332 196 356 164 354C126 352 108 304 108 256"
          "C108 208 126 160 164 158C196 156 218 174 252 164Z")
INNER_ARC = "M156 190A110 110 0 0 0 156 322"
HEAD_TOP = "M168 172L134 186L164 208Z"
HEAD_BOTTOM = "M168 340L164 304L134 326Z"
RIPPLE = "M181 206A84 84 0 0 0 181 306"
ORBIT_TOP = "M114 138C148 110 186 112 214 130C230 140 244 144 256 144"
ORBIT_LEFT = "M94 358C54 298 54 214 94 158"
ORBIT_LEFT_HEAD = "M100 150L82 162L98 172Z"
ORBIT_BOTTOM = "M114 378C152 406 192 400 224 378"
ORBIT_BOTTOM_HEAD = "M232 372L212 373L223 389Z"


def circle(cx, cy, r):
    return ("M%d %dA%d %d 0 1 0 %d %dA%d %d 0 1 0 %d %dZ"
            % (cx - r, cy, r, r, cx + r, cy, r, r, cx - r, cy))


def rect(x, y, w, h):
    return "M%d %dH%dV%dH%dZ" % (x, y, x + w, y + h, x)


def lobe_elements(orbit_width, inner_width, ripple_width):
    """(pathData, kind, width) for one lobe; kind is fill/stroke/evenodd."""
    els = [(RIBBON, "fill", None),
           (INNER_ARC, "stroke", inner_width),
           (HEAD_TOP, "fill", None),
           (HEAD_BOTTOM, "fill", None),
           (RIPPLE, "stroke", ripple_width)]
    if orbit_width:
        els += [(ORBIT_TOP, "stroke", orbit_width),
                (ORBIT_LEFT, "stroke", orbit_width),
                (ORBIT_LEFT_HEAD, "fill", None),
                (ORBIT_BOTTOM, "stroke", orbit_width),
                (ORBIT_BOTTOM_HEAD, "fill", None)]
    return els


def knob_elements(detailed):
    if detailed:
        annulus = circle(256, 256, 57) + circle(256, 256, 45)
        ticks = [rect(252, 217, 8, 13), rect(252, 282, 8, 13),
                 rect(217, 252, 13, 8), rect(282, 252, 13, 8)]
        return [(annulus, "evenodd", None), (ticks[0] + ticks[1] + ticks[2] + ticks[3],
                                            "fill", None)]
    return [(circle(256, 256, 52), "fill", None)]


def render_svg(viewport, elements, knob, scale, translate):
    def el(d, kind, w):
        if kind == "fill":
            return '<path d="%s" fill="#FFFFFF"/>' % d
        if kind == "evenodd":
            return '<path d="%s" fill="#FFFFFF" fill-rule="evenodd"/>' % d
        return ('<path d="%s" fill="none" stroke="#FFFFFF" '
                'stroke-width="%s" stroke-linecap="round"/>' % (d, w))

    lobe = "".join(el(*e) for e in elements)
    return ('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" '
            'width="%d" height="%d">\n'
            '<g transform="translate(%s,%s) scale(%s)">%s</g>\n'
            '<g transform="rotate(180 %s %s)">'
            '<g transform="translate(%s,%s) scale(%s)">%s</g></g>\n%s\n</svg>\n'
            % (viewport, viewport, viewport, viewport,
               translate, translate, scale, lobe,
               viewport // 2, viewport // 2, translate, translate, scale, lobe,
               '<g transform="translate(%s,%s) scale(%s)">%s</g>'
               % (translate, translate, scale, "".join(el(*e) for e in knob))))


def render_xml(viewport, elements, knob, scale, translate, detailed):
    def el(d, kind, w):
        common = ""
        if kind == "fill":
            attrs = 'android:fillColor="#FFFFFFFF"'
        elif kind == "evenodd":
            attrs = ('android:fillColor="#FFFFFFFF"\n'
                     '            android:fillType="evenOdd"')
        else:
            attrs = ('android:fillColor="#00000000"\n'
                     '            android:strokeColor="#FFFFFFFF"\n'
                     '            android:strokeWidth="%s"\n'
                     '            android:strokeLineCap="round"' % w)
        indent = "        "
        return ("%s<path\n%s            %s\n%s            android:pathData=\"%s\" />"
                % (indent, indent, attrs, indent, d))

    mid = viewport // 2
    lobe = "\n".join(el(*e) for e in elements)
    knob_xml = "\n".join(el(*e) for e in knob)
    comment = ("<!-- Themed-icon (Android 13+) monochrome layer: simplified silhouette\n"
               "     derived from assets/master_vector.svg. Same 80% envelope as the\n"
               "     coloured foreground so both layers register. -->"
               if detailed else
               "<!-- Notification small icon (24dp): simplified silhouette derived\n"
               "       from assets/master_vector.svg; tinted by the system. -->")
    return ('<?xml version="1.0" encoding="utf-8"?>\n%s\n'
            '<vector xmlns:android="http://schemas.android.com/apk/res/android"\n'
            '    android:width="%ddp"\n'
            '    android:height="%ddp"\n'
            '    android:viewportWidth="%d"\n'
            '    android:viewportHeight="%d">\n'
            '    <group\n'
            '        android:rotation="180"\n'
            '        android:pivotX="%d"\n'
            '        android:pivotY="%d">\n'
            '        <group\n'
            '            android:scaleX="%s"\n'
            '            android:scaleY="%s"\n'
            '            android:translateX="%s"\n'
            '            android:translateY="%s">\n'
            '%s\n'
            '        </group>\n'
            '    </group>\n'
            '    <group\n'
            '        android:scaleX="%s"\n'
            '        android:scaleY="%s"\n'
            '        android:translateX="%s"\n'
            '        android:translateY="%s">\n'
            '%s\n'
            '    </group>\n'
            '</vector>\n'
            % (comment, viewport, viewport, viewport, viewport, mid, mid,
               scale, scale, translate, translate, lobe,
               scale, scale, translate, translate, knob_xml))


def main():
    # Themed icon: orbit arcs thickened from 5.5 to 10 (512-space units).
    mono_scale, mono_translate = 0.16875, 10.8
    mono_elements = lobe_elements(orbit_width=10, inner_width=18, ripple_width=16)
    mono_knob = knob_elements(detailed=True)

    # Notification: no orbit arcs; inner strokes thickened for 24dp.
    stat_scale, stat_translate = 0.0421875, 1.2
    stat_elements = lobe_elements(orbit_width=0, inner_width=22, ripple_width=20)
    stat_knob = knob_elements(detailed=False)

    outputs = {
        os.path.join(ROOT, "assets/ic_launcher_monochrome.svg"):
            render_svg(108, mono_elements, mono_knob, mono_scale, mono_translate),
        os.path.join(ROOT, "assets/ic_stat_thumbwave.svg"):
            render_svg(24, stat_elements, stat_knob, stat_scale, stat_translate),
        os.path.join(RES, "ic_launcher_monochrome.xml"):
            render_xml(108, mono_elements, mono_knob, mono_scale, mono_translate, True),
        os.path.join(RES, "ic_stat_thumbwave.xml"):
            render_xml(24, stat_elements, stat_knob, stat_scale, stat_translate, False),
    }
    for path, content in outputs.items():
        with open(path, "w") as fh:
            fh.write(content)
        print("wrote", os.path.relpath(path, ROOT))


if __name__ == "__main__":
    main()
