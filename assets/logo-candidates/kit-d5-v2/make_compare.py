#!/usr/bin/env python3
"""Side-by-side v1 vs v2 colour masters (review aid)."""
import subprocess, pathlib
from PIL import Image, ImageDraw, ImageFont

KIT = pathlib.Path(__file__).resolve().parent
ROOT = KIT.parent.parent.parent
R = KIT / "renders"; R.mkdir(exist_ok=True)
V1 = ROOT / "assets/logo-candidates/kit-d5/masters/thumbwave-symbol-color.svg"
V2 = KIT / "masters/thumbwave-symbol-color.svg"

def rsvg(svg, png, w, h=None):
    subprocess.run(["rsvg-convert", "-w", str(w), "-h", str(h or w), str(svg), "-o", str(png)], check=True)

for tag, src in [("v1", V1), ("v2", V2)]:
    rsvg(src, R / f"cmp-{tag}-512.png", 512)
    rsvg(src, R / f"cmp-{tag}-48.png", 48)

def font(size, bold=True):
    try: return ImageFont.truetype("DejaVuSans-Bold.ttf" if bold else "DejaVuSans.ttf", size)
    except OSError: return ImageFont.load_default()

W, CELL, PAD = 1180, 520, 30
canvas = Image.new("RGB", (W, 760), "#F4F3EF"); d = ImageDraw.Draw(canvas)
d.text((PAD, 16), "v1 — kit sebelum refinement", font=font(28), fill="#111")
d.text((PAD + CELL + 40, 16), "v2 — grid bersama + lockup rules", font=font(28), fill="#111")
for i, tag in enumerate(["v1", "v2"]):
    im = Image.open(R / f"cmp-{tag}-512.png").convert("RGBA").resize((CELL, CELL), Image.LANCZOS)
    canvas.paste(im, (PAD + i * (CELL + 40), 64), im)
    small = Image.open(R / f"cmp-{tag}-48.png").convert("RGBA").resize((96, 96), Image.NEAREST)
    canvas.paste(small, (PAD + i * (CELL + 40), 600), small)
    d.text((PAD + i * (CELL + 40) + 110, 630), "48px", font=font(22), fill="#333")
canvas.save(KIT / "compare-v1-v2.png")
print("wrote", KIT / "compare-v1-v2.png")
