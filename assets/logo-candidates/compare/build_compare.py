#!/usr/bin/env python3
"""Build side-by-side comparison assets: shipped master vs concept A9.
Outputs derived SVGs, renders, and compare.png montage. Review-only."""
import subprocess, pathlib
from PIL import Image, ImageDraw, ImageFont

ROOT = pathlib.Path(__file__).resolve().parent.parent.parent.parent
OUT = pathlib.Path(__file__).resolve().parent
SK = ROOT / ".agents/skills/logo-design/scripts"

def rsvg(svg, png, size):
    subprocess.run(["rsvg-convert", "-w", str(size), "-h", str(size),
                    str(svg), "-o", str(png)], check=True)

# --- 1. current symbol (drop navy bg rect, flatten gradient disc) ---
src = (ROOT / "assets/logo_solid.svg").read_text()
src = "\n".join(l for l in src.splitlines() if '<rect width="1024"' not in l)
src = src.replace("url(#solidStickDisc)", "#22344A")
(OUT / "current-symbol.svg").write_text(src)

# --- 2. A9 two-tone colour mock on navy (fitted to safe zone) ---
body = ("M104 64 L152 64 C170 64 184 62 196 74 C214 90 224 118 228 148 "
        "C231 172 222 190 204 190 C190 190 181 179 172 165 "
        "C166 156 160 154 150 154 L106 154 C96 154 90 156 84 165 "
        "C75 179 66 190 52 190 C34 190 25 172 28 148 "
        "C32 118 42 90 60 74 C72 62 86 64 104 64 Z")
inner = f'''
  <clipPath id="bodyClip"><path d="{body}"/></clipPath>
  <g clip-path="url(#bodyClip)">
    <rect x="0" y="0" width="128" height="256" fill="#35A5DC"/>
    <rect x="128" y="0" width="128" height="256" fill="#EAF2F8"/>
  </g>
  <path d="M58.9 139.8 A38 38 0 0 1 58.9 96.2" fill="none" stroke="#141E2C" stroke-width="11" stroke-linecap="round"/>
  <path d="M196.3 149.2 A37 37 0 0 0 196.3 106.8" fill="none" stroke="#141E2C" stroke-width="11" stroke-linecap="round"/>
  <circle cx="90" cy="118" r="24" fill="#141E2C"/><circle cx="90" cy="118" r="15" fill="#22344A"/>
  <circle cx="166" cy="128" r="23" fill="#141E2C"/><circle cx="166" cy="128" r="14" fill="#22344A"/>'''
(OUT / "a9-color.svg").write_text(
    f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 256 256">\n<rect width="256" height="256" fill="#141E2C"/>{inner}\n</svg>')
# tile-fitted: 512 canvas, art scaled 0.734 centred (~58% width like shipped glyph)
(OUT / "a9-tile.svg").write_text(
    f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 512 512">\n<rect width="512" height="512" fill="#141E2C"/>'
    f'<g transform="translate(107,107) scale(1.16)">{inner}</g></svg>')

# --- 3. A9 mono (colour-swap the greyscale concept) ---
a9 = (ROOT / "assets/logo-candidates/concept-a9-v2.svg").read_text()
mono = a9.replace("#000", "#TEMP").replace("#fff", "#000").replace("#TEMP", "#fff")
(OUT / "a9-mono.svg").write_text(mono)

# --- 4. renders ---
R = OUT / "renders"; R.mkdir(exist_ok=True)
rsvg(OUT / "current-symbol.svg", R / "cur-color-256.png", 256)
rsvg(OUT / "a9-color.svg", R / "a9-color-256.png", 256)
rsvg(OUT / "a9-tile.svg", R / "a9-tile-512.png", 512)
rsvg(ROOT / "assets/ic_launcher_monochrome.svg", R / "cur-mono-256.png", 256)
rsvg(OUT / "a9-mono.svg", R / "a9-mono-256.png", 256)
for s in (48, 32, 16):
    rsvg(OUT / "current-symbol.svg", R / f"cur-color-{s}.png", s)
    rsvg(OUT / "a9-tile.svg", R / f"a9-color-{s}.png", s)
rsvg(ROOT / "assets/ic_launcher_monochrome.svg", R / "cur-mono-24.png", 24)
rsvg(OUT / "a9-mono.svg", R / "a9-mono-512.png", 512)
# normalised A9 mono tile: glyph to ~58% of tile, like the shipped themed icon
_a9m = Image.open(R / "a9-mono-512.png").convert("RGBA").resize((297, 297), Image.LANCZOS)
_mt = Image.new("RGB", (512, 512), "#000"); _mt.paste(_a9m, (107, 107), _a9m)
_mt.save(R / "a9-mono-tile-512.png")
_mt.resize((24, 24), Image.LANCZOS).save(R / "a9-mono-24.png")
rsvg(OUT / "current-symbol.svg", R / "cur-color-160.png", 160)
rsvg(OUT / "a9-color.svg", R / "a9-color-160.png", 160)

# current app-icon tile: shipped foreground on navy
fg = Image.open(ROOT / "android/app/src/main/res/mipmap-xxxhdpi/ic_launcher_foreground.png").convert("RGBA")
tile = Image.new("RGB", (512, 512), "#141E2C"); tile.paste(fg, (40, 40), fg)
tile.save(R / "cur-tile-512.png")

# mirrored A9 (flip horizontal)
m = Image.open(R / "a9-color-160.png").transpose(Image.FLIP_LEFT_RIGHT); m.save(R / "a9-mirror-160.png")
c = Image.open(R / "cur-color-160.png").transpose(Image.FLIP_LEFT_RIGHT); c.save(R / "cur-mirror-160.png")

# --- 5. montage ---
def font(size, bold=True):
    names = ["DejaVuSans-Bold.ttf" if bold else "DejaVuSans.ttf"]
    for n in names:
        try: return ImageFont.truetype(n, size)
        except OSError: pass
    return ImageFont.load_default()

W, CELL, PAD = 1180, 520, 30
rows = []
H = 150
canvas = Image.new("RGB", (W, 2350), "#F4F3EF"); d = ImageDraw.Draw(canvas)
d.text((PAD, 18), "SAAT INI — shipped", font=font(28), fill="#111")
d.text((PAD + CELL + 40, 18), "A9 — konsep dual-stick", font=font(28), fill="#111")
x0 = [PAD, PAD + CELL + 40]

def paste(img_path, cx, cy, size=None, bg=None):
    im = Image.open(img_path).convert("RGBA")
    if size: im = im.resize((size, size), Image.LANCZOS)
    if bg:
        base = Image.new("RGB", im.size, bg); base.paste(im, (0, 0), im); im = base
    canvas.paste(im, (cx, cy), im if im.mode == "RGBA" else None)
    return im.size

def label(y, text):
    d.text((PAD, y), text, font=font(24), fill="#8A3324")

y = 70
label(y, "1 · APP ICON — tile navy #141E2C (glyph fit safe-zone)")
paste(R / "cur-tile-512.png", x0[0], y + 34, 380)
paste(R / "a9-tile-512.png", x0[1], y + 34, 380)
y += 440
label(y, "2 · THEMED / MONO — putih di atas hitam (Android 13+)")
paste(R / "cur-mono-256.png", x0[0], y + 34, 380, bg="#000")
paste(R / "a9-mono-tile-512.png", x0[1], y + 34, 380)
y += 440
label(y, "3 · UKURAN KECIL — warna di navy 48/32/16px  ·  mono 24px (notifikasi)")
for ci, pre in enumerate(["cur", "a9"]):
    cx = x0[ci]
    for s in (48, 32, 16):
        p = R / f"{pre}-color-{s}.png" if pre == "cur" else R / f"a9-color-{s}.png"
        if pre == "cur":
            im = Image.open(p).convert("RGBA"); base = Image.new("RGB", (s, s), "#141E2C"); base.paste(im, (0, 0), im); canvas.paste(base, (cx, y + 40))
        else:
            paste(p, cx, y + 40)
        d.text((cx, y + 40 + s + 6), f"{s}px", font=font(20), fill="#333")
        cx += s + 90
    p24 = R / ("cur-mono-24.png" if pre == "cur" else "a9-mono-24.png")
    im = Image.open(p24).convert("RGBA"); base = Image.new("RGB", (24, 24), "#000"); base.paste(im, (0, 0), im)
    canvas.paste(base, (x0[ci] + 330, y + 40))
    d.text((x0[ci] + 330, y + 40 + 30), "mono24", font=font(20), fill="#333")
y += 190
label(y, "4 · MIRROR — 160px (uji bacaan tak sengaja)")
paste(R / "cur-color-160.png", x0[0], y + 34, 160, bg="#141E2C")
paste(R / "cur-mirror-160.png", x0[0] + 190, y + 34, 160, bg="#141E2C")
paste(R / "a9-color-160.png", x0[1], y + 34, 160)
paste(R / "a9-mirror-160.png", x0[1] + 190, y + 34, 160)
y += 230
d.text((PAD, y), "Baris 4: asli | mirror. Mock A9: biru #35A5DC / putih #EAF2F8, cap #22344A datar.", font=font(20, False), fill="#555")
canvas = canvas.crop((0, 0, W, y + 50))
canvas.save(OUT / "compare.png")
print("wrote", OUT / "compare.png", canvas.size)

for f in ["current-symbol.svg", "a9-color.svg", "a9-tile.svg", "a9-mono.svg"]:
    out = subprocess.run(["python3", str(SK / "svg_audit.py"), str(OUT / f)],
                         capture_output=True, text=True)
    score = [l for l in out.stdout.splitlines() if "score" in l]
    print(f, score[0] if score else "?")
