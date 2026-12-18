#!/usr/bin/env python3
"""3-way comparison: shipped master vs A6 (generic dual) vs D5 (unequal exchange).
Review-only artifacts in this folder."""
import subprocess, pathlib
from PIL import Image, ImageDraw, ImageFont

ROOT = pathlib.Path(__file__).resolve().parent.parent.parent.parent
OUT = pathlib.Path(__file__).resolve().parent
LIB = ROOT / ".agents/skills/logo-design/assets/library/svg"
NAVY = "#141E2C"; CAP = "#22344A"

def rsvg(svg, png, size):
    subprocess.run(["rsvg-convert", "-w", str(size), "-h", str(size), str(svg), "-o", str(png)], check=True)

BODY = ("M104 64 L152 64 C170 64 184 62 196 74 C214 90 224 118 228 148 "
        "C231 172 222 190 204 190 C190 190 181 179 172 165 "
        "C166 156 160 154 150 154 L106 154 C96 154 90 156 84 165 "
        "C75 179 66 190 52 190 C34 190 25 172 28 148 "
        "C32 118 42 90 60 74 C72 62 86 64 104 64 Z")

def color_svg(arcs, discs):
    a = "".join(f'<path d="{d}" fill="none" stroke="{NAVY}" stroke-width="{w}" stroke-linecap="round"/>' for d, w in arcs)
    c = "".join(f'<circle cx="{x}" cy="{y}" r="{r}" fill="{NAVY}"/><circle cx="{x}" cy="{y}" r="{cr}" fill="{CAP}"/>' for x, y, r, cr in discs)
    inner = (f'<clipPath id="b"><path d="{BODY}"/></clipPath>'
             f'<g clip-path="url(#b)"><rect x="0" y="0" width="128" height="256" fill="#35A5DC"/>'
             f'<rect x="128" y="0" width="128" height="256" fill="#EAF2F8"/></g>{a}{c}')
    plain = f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 256 256"><rect width="256" height="256" fill="{NAVY}"/>{inner}</svg>'
    tile = f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 512 512"><rect width="512" height="512" fill="{NAVY}"/><g transform="translate(107,107) scale(1.16)">{inner}</g></svg>'
    return plain, tile

A6_ARCS = [("M64.5 122.6 A36 36 0 0 1 64.5 81.4", 10), ("M192.5 146.6 A36 36 0 0 0 192.5 105.4", 10)]
A6_DISCS = [(94, 102, 24, 15), (162, 126, 23, 14)]
D5_ARCS = [("M116.4 137.1 A38 38 0 0 0 116.4 78.9", 10), ("M142.9 142.5 A29 29 0 0 1 142.9 113.5", 9)]
D5_DISCS = [(92, 108, 28, 18), (168, 128, 20, 12)]

R = OUT / "renders"; R.mkdir(exist_ok=True)
for name, arcs, discs, src in [
    ("a6", A6_ARCS, A6_DISCS, ROOT / "assets/logo-candidates/concept-a6-v1.svg"),
    ("d5", D5_ARCS, D5_DISCS, ROOT / "assets/logo-candidates/concept-d5-v1.svg"),
]:
    plain, tile = color_svg(arcs, discs)
    (OUT / f"{name}-color.svg").write_text(plain)
    (OUT / f"{name}-tile.svg").write_text(tile)
    mono = src.read_text().replace("#000", "#TEMP").replace("#fff", "#000").replace("#TEMP", "#fff")
    (OUT / f"{name}-mono.svg").write_text(mono)
    rsvg(OUT / f"{name}-tile.svg", R / f"{name}-tile-512.png", 512)
    rsvg(OUT / f"{name}-color.svg", R / f"{name}-color-256.png", 256)
    rsvg(OUT / f"{name}-mono.svg", R / f"{name}-mono-512.png", 512)
    m = Image.open(R / f"{name}-mono-512.png").convert("RGBA").resize((297, 297), Image.LANCZOS)
    t = Image.new("RGB", (512, 512), "#000"); t.paste(m, (107, 107), m)
    t.save(R / f"{name}-mono-tile-512.png"); t.resize((24, 24), Image.LANCZOS).save(R / f"{name}-mono-24.png")
    for s in (48, 32, 16):
        rsvg(OUT / f"{name}-tile.svg", R / f"{name}-color-{s}.png", s)
    rsvg(OUT / f"{name}-color.svg", R / f"{name}-color-160.png", 160)
    Image.open(R / f"{name}-color-160.png").transpose(Image.FLIP_LEFT_RIGHT).save(R / f"{name}-mirror-160.png")

for ref in ("steam", "unity", "twitch"):
    rsvg(LIB / f"{ref}.svg", R / f"shelf-{ref}-128.png", 128)

# ----- montage: columns = current | A6 | D5 -----
def font(size, bold=True):
    try: return ImageFont.truetype("DejaVuSans-Bold.ttf" if bold else "DejaVuSans.ttf", size)
    except OSError: return ImageFont.load_default()

COLS = 3; CELL = 380; PAD = 28; GAP = 24
W = PAD * 2 + COLS * CELL + (COLS - 1) * GAP
x0 = [PAD + i * (CELL + GAP) for i in range(COLS)]
canvas = Image.new("RGB", (W, 2600), "#F4F3EF"); d = ImageDraw.Draw(canvas)
for i, t in enumerate(["SAAT INI — shipped", "A6 — dual generik", "D5 — unequal exchange"]):
    d.text((x0[i], 16), t, font=font(26), fill="#111")

def paste(path, cx, cy, size=None, bg=None):
    im = Image.open(path).convert("RGBA")
    if size: im = im.resize((size, size), Image.LANCZOS)
    if bg:
        b = Image.new("RGB", im.size, bg); b.paste(im, (0, 0), im); im = b
    canvas.paste(im, (cx, cy), im if im.mode == "RGBA" else None)

def label(y, t): d.text((PAD, y), t, font=font(23), fill="#8A3324")

CUR_TILE = ROOT / "assets/logo-candidates/compare/renders/cur-tile-512.png"
CUR_MONO = ROOT / "assets/logo-candidates/compare/renders/cur-mono-256.png"
y = 62
label(y, "1 · APP ICON — tile navy (glyph fit safe-zone)")
paste(CUR_TILE, x0[0], y + 32, 340); paste(R / "a6-tile-512.png", x0[1], y + 32, 340); paste(R / "d5-tile-512.png", x0[2], y + 32, 340)
y += 400
label(y, "2 · THEMED / MONO — putih di hitam (Android 13+)")
paste(CUR_MONO, x0[0], y + 32, 340, bg="#000"); paste(R / "a6-mono-tile-512.png", x0[1], y + 32, 340); paste(R / "d5-mono-tile-512.png", x0[2], y + 32, 340)
y += 400
label(y, "3 · KECIL — warna 48/32/16px · mono 24px (notifikasi)")
for ci, pre in enumerate(["cur", "a6", "d5"]):
    cx = x0[ci]
    for s in (48, 32, 16):
        p = ROOT / f"assets/logo-candidates/compare/renders/cur-color-{s}.png" if pre == "cur" else R / f"{pre}-color-{s}.png"
        if pre == "cur":
            im = Image.open(p).convert("RGBA"); b = Image.new("RGB", (s, s), "#141E2C"); b.paste(im, (0, 0), im); canvas.paste(b, (cx, y + 38))
        else:
            paste(p, cx, y + 38)
        d.text((cx, y + 38 + s + 6), f"{s}px", font=font(19), fill="#333"); cx += s + 74
    p24 = ROOT / "assets/logo-candidates/compare/renders/cur-mono-24.png" if pre == "cur" else R / f"{pre}-mono-24.png"
    im = Image.open(p24).convert("RGBA"); b = Image.new("RGB", (24, 24), "#000"); b.paste(im, (0, 0), im)
    canvas.paste(b, (x0[ci] + 280, y + 38)); d.text((x0[ci] + 280, y + 38 + 30), "mono24", font=font(19), fill="#333")
y += 180
label(y, "4 · MIRROR 130px — asli | mirror")
for ci, pre in enumerate(["cur", "a6", "d5"]):
    if pre == "cur":
        paste(ROOT / "assets/logo-candidates/compare/renders/cur-color-160.png", x0[ci], y + 32, 130, bg="#141E2C")
        paste(ROOT / "assets/logo-candidates/compare/renders/cur-mirror-160.png", x0[ci] + 150, y + 32, 130, bg="#141E2C")
    else:
        paste(R / f"{pre}-color-160.png", x0[ci], y + 32, 130)
        paste(R / f"{pre}-mirror-160.png", x0[ci] + 150, y + 32, 130)
y += 190
label(y, "5 · SHELF — steam · unity · twitch | saat ini | A6 | D5 (96px, putih)")
sx = PAD
for ref in ("steam", "unity", "twitch"):
    paste(R / f"shelf-{ref}-128.png", sx, y + 32, 96, bg="#FFFFFF"); sx += 116
sx += 30
paste(ROOT / "assets/logo-candidates/compare/renders/cur-color-160.png", sx, y + 32, 96, bg="#141E2C"); sx += 116
paste(R / "a6-color-160.png", sx, y + 32, 96); sx += 116
paste(R / "d5-color-160.png", sx, y + 32, 96)
y += 150
d.text((PAD, y), "Mock warna memakai palet shipped yang sama: belahan biru #35A5DC / putih #EAF2F8, lubang+ripple = navy, cap #22344A.", font=font(19, False), fill="#555")
canvas = canvas.crop((0, 0, W, y + 44))
canvas.save(OUT / "compare3.png")
print("wrote", OUT / "compare3.png", canvas.size)
