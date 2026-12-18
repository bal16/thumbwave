#!/usr/bin/env python3
"""Build the D5 logo kit v2 (mathematical refinement of kit-d5 v1).
Geometry system (256 canvas):
  centres B(80,108) S(176,136): dx=96 dy=28 dist=100 (7-24-25), seam x128 = midpoint x (+/-48)
  disc radii 28/20, shared ring thickness t=9 -> caps 19/11
  arcs: centreline radius = R + gap8 + stroke10/2, shared stroke 10, shared span +/-38deg
        measured around the inter-disc axis (centres line), tips face each other
  signature gap along axis = 100 - (41+5) - (33+5) = 16
  cap colour #2E4159 (flat, raised one step from ring navy for separation)
Review-only: nothing is applied to android/. v1 kit is untouched."""
import subprocess, pathlib, json
from PIL import Image, ImageDraw, ImageFont

ROOT = pathlib.Path(__file__).resolve().parent.parent.parent.parent
KIT = pathlib.Path(__file__).resolve().parent
SK = ROOT / ".agents/skills/logo-design/scripts"
MAST = KIT / "masters"; LOCK = KIT / "lockups"; APP = KIT / "app-icon"
for d in (MAST, LOCK, APP, KIT / "web", KIT / "variants"):
    d.mkdir(parents=True, exist_ok=True)

NAVY, BLUE, WHITE, CAP = "#141E2C", "#35A5DC", "#EAF2F8", "#2E4159"
BODY = ("M104 64 L152 64 C170 64 184 62 196 74 C214 90 224 118 228 148 "
        "C231 172 222 190 204 190 C190 190 181 179 172 165 "
        "C166 156 160 154 150 154 L106 154 C96 154 90 156 84 165 "
        "C75 179 66 190 52 190 C34 190 25 172 28 148 "
        "C32 118 42 90 60 74 C72 62 86 64 104 64 Z")
# arc endpoints computed from axis angle atan2(28,96)=16.26deg, span +/-38deg
ARCS = [("M103.9 141.3 A41 41 0 0 0 118.1 92.8", 10), ("M145.3 148.2 A33 33 0 0 1 156.7 109.2", 10)]
DISCS = [(80, 108, 28, 19), (176, 136, 20, 11)]
# body bounding box on 256 canvas (from svg_audit margins of the same body path)
BBX, BBY, BBW, BBH = 27.4, 63.9, 201.2, 126.1

def arcs_svg(knock, arcs=ARCS):
    return "".join(f'<path d="{d}" fill="none" stroke="{knock}" stroke-width="{w}" stroke-linecap="round"/>' for d, w in arcs)

def discs_svg(ring, cap, discs=DISCS):
    return "".join(f'<circle cx="{x}" cy="{y}" r="{r}" fill="{ring}"/><circle cx="{x}" cy="{y}" r="{cr}" fill="{cap}"/>' for x, y, r, cr in discs)

def color_inner(arcs=ARCS):
    return (f'<clipPath id="b"><path d="{BODY}"/></clipPath>'
            f'<g clip-path="url(#b)"><rect x="0" y="0" width="128" height="256" fill="{BLUE}"/>'
            f'<rect x="128" y="0" width="128" height="256" fill="{WHITE}"/></g>'
            + arcs_svg(NAVY, arcs) + discs_svg(NAVY, CAP))

def mono_inner(body, knock, arcs=ARCS):
    return f'<path d="{BODY}" fill="{body}"/>' + arcs_svg(knock, arcs) + discs_svg(knock, body)

def svg256(inner, bg=None, title="Thumbwave logo"):
    bgrect = f'<rect width="256" height="256" fill="{bg}"/>' if bg else ""
    return f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 256 256"><title>{title}</title>{bgrect}{inner}</svg>'

def svg1024(inner, bg=None, title="Thumbwave logo"):
    bgrect = f'<rect width="1024" height="1024" fill="{bg}"/>' if bg else ""
    return f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1024 1024"><title>{title}</title>{bgrect}<g transform="scale(4)">{inner}</g></svg>'

# ---- masters ----
(MAST / "thumbwave-symbol-color.svg").write_text(svg1024(color_inner(), bg=NAVY))
(MAST / "thumbwave-symbol-color-transparent.svg").write_text(svg1024(color_inner()))
(MAST / "thumbwave-symbol-mono-black.svg").write_text(svg256(mono_inner("#000", "#fff")))
(MAST / "thumbwave-symbol-mono-white.svg").write_text(svg256(mono_inner("#fff", "#000")))
(MAST / "thumbwave-symbol-small-color.svg").write_text(svg256(color_inner(arcs=[])))
(MAST / "thumbwave-symbol-small-black.svg").write_text(svg256(mono_inner("#000", "#fff", arcs=[])))
(MAST / "thumbwave-symbol-small-white.svg").write_text(svg256(mono_inner("#fff", "#000", arcs=[])))

# ---- lockups: symbol cropped to its bounding box, sized and spaced by rule ----
FONT = "font-family=\"'Poppins','Quicksand','DejaVu Sans',sans-serif\" font-weight=\"700\""
def wordmark(thumb_color):
    return f'<tspan fill="{thumb_color}">thumb</tspan><tspan fill="{BLUE}">wave</tspan>'

def placed_symbol(target_h, left, top):
    s = target_h / BBH
    tx = left - BBX * s; ty = top - BBY * s
    return s, f'<g transform="translate({tx:.1f},{ty:.1f}) scale({s:.4f})">{color_inner()}</g>'

def lockup_h(thumb_color):
    # symbol bbox height 168 centred in 256; gap after symbol = 40 (1x small-disc diameter at 256 scale)
    s, g = placed_symbol(168, 24, 44)
    text_x = 24 + BBW * s + 40
    return (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 760 256"><title>Thumbwave logo — horizontal lockup</title>'
            f'{g}<text x="{text_x:.0f}" y="151" font-size="64" letter-spacing="-1" {FONT}>{wordmark(thumb_color)}</text></svg>')

def lockup_stacked(thumb_color):
    # symbol bbox width 264 centred in 360; text gap below symbol = 1x small-disc diameter at lockup scale
    s = 264 / BBW
    tx = (360 - 264) / 2 - BBX * s; ty = 16 - BBY * s
    g = f'<g transform="translate({tx:.1f},{ty:.1f}) scale({s:.4f})">{color_inner()}</g>'
    sym_bottom = 16 + BBH * s
    baseline = sym_bottom + 40 * s + 32  # gap (small disc dia) + cap height of 44px font
    return (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 360 308"><title>Thumbwave logo — stacked lockup</title>'
            f'{g}<text x="180" y="{baseline:.0f}" text-anchor="middle" font-size="44" letter-spacing="-1" {FONT}>{wordmark(thumb_color)}</text></svg>')

(LOCK / "thumbwave-horizontal.svg").write_text(lockup_h(NAVY))
(LOCK / "thumbwave-horizontal-dark.svg").write_text(lockup_h(WHITE))
(LOCK / "thumbwave-stacked.svg").write_text(lockup_stacked(NAVY))
(LOCK / "thumbwave-stacked-dark.svg").write_text(lockup_stacked(WHITE))
(LOCK / "thumbwave-wordmark.svg").write_text(
    f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 80"><title>Thumbwave wordmark</title>'
    f'<text x="4" y="62" font-size="64" letter-spacing="-1" {FONT}>{wordmark(NAVY)}</text></svg>')
(LOCK / "thumbwave-wordmark-dark.svg").write_text(
    f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 80"><title>Thumbwave wordmark — dark</title>'
    f'<text x="4" y="62" font-size="64" letter-spacing="-1" {FONT}>{wordmark(WHITE)}</text></svg>')

def run(cmd):
    r = subprocess.run(cmd, capture_output=True, text=True)
    print("$", pathlib.Path(cmd[1]).name, "...", r.returncode)
    if r.returncode: print(r.stdout[-1500:], r.stderr[-1500:])
    return r

run(["python3", str(SK / "export_variants.py"), str(MAST / "thumbwave-symbol-mono-black.svg"),
     "--name", "thumbwave", "--title", "Thumbwave logo", "--keep-white",
     "--only", "black", "mono", "--mono", NAVY, "--mono", BLUE, "--out-dir", str(KIT / "variants")])
run(["python3", str(SK / "export_variants.py"), str(MAST / "thumbwave-symbol-color-transparent.svg"),
     "--name", "thumbwave", "--title", "Thumbwave logo",
     "--only", "app-icon", "favicon", "square",
     "--icon-bg", NAVY, "--icon-fg", "keep",
     "--favicon-source", str(MAST / "thumbwave-symbol-small-color.svg"),
     "--web-icons", "--out-dir", str(KIT / "web")])

R = KIT / "renders"; R.mkdir(exist_ok=True)
def rsvg(svg, png, w, h=None):
    subprocess.run(["rsvg-convert", "-w", str(w), "-h", str(h or w), str(svg), "-o", str(png)], check=True)

rsvg(MAST / "thumbwave-symbol-color-transparent.svg", R / "glyph_2048.png", 2048)
for dpi, s in [("mdpi", 108), ("hdpi", 162), ("xhdpi", 216), ("xxhdpi", 324), ("xxxhdpi", 432)]:
    out = APP / f"mipmap-{dpi}"; out.mkdir(parents=True, exist_ok=True)
    art = int(round(s * 1.05))
    subprocess.run(["magick", str(R / "glyph_2048.png"), "-resize", f"{art}x{art}",
                    "-background", "none", "-gravity", "center", "-extent", f"{s}x{s}",
                    str(out / "ic_launcher_foreground.png")], check=True)
(APP / "thumbwave-themed-white.svg").write_text((MAST / "thumbwave-symbol-mono-white.svg").read_text())
(APP / "thumbwave-notification-white.svg").write_text((MAST / "thumbwave-symbol-small-white.svg").read_text())
(APP / "README.md").write_text(
    "# App-icon assets (kit v2, NOT applied)\n\nGenerated from `../masters/thumbwave-symbol-color-transparent.svg`\n"
    "with the process in `assets/README.md` (glyph at 105% of the 108dp layer,\n"
    "background `@color/ic_launcher_background` = #141E2C).\n"
    "Themed/notification entries are SVG masters; converting them to Android\nVectorDrawables is part of the apply step.\n")

print("\n== audits ==")
for f in sorted(MAST.glob("*.svg")) + sorted(LOCK.glob("*.svg")):
    r = subprocess.run(["python3", str(SK / "svg_audit.py"), str(f)], capture_output=True, text=True)
    sc = [l for l in r.stdout.splitlines() if "score" in l or "ERROR" in l]
    print(f.name, "·", sc[0] if sc else (r.stdout + r.stderr)[-200:])

spec = {
    "brand": "Thumbwave", "tagline": "Your phone is the controller — rumble included.",
    "brief": "Thumbwave turns an Android phone into a wireless Linux PC game controller with bidirectional haptics: input out, rumble back. For PC/Linux gamers and emulator users (Steam Deck, home PC).",
    "adjectives": ["precise-technical", "warm-human", "energetic/playful"],
    "criteria": "Success: reads as a controller at 32px, exchange signature survives at 48px (16-unit gap), one-colour and themed versions work, distinct from generic dual-stick pictograms.",
    "industry": "software",
    "mockups": ["readme", "app-icon", "website", "terminal", "sticker", "social"],
    "nav": ["Features", "Pairing", "Download"],
    "brand_color": NAVY, "tile_color": NAVY, "greyscale": False, "final": True, "round": 3,
    "designer": "Thumbwave project",
    "concepts": [{
        "name": "D5 v2 — Unequal Exchange, refined on a shared grid",
        "symbol": "masters/thumbwave-symbol-mono-black.svg",
        "symbol_on_tile": "masters/thumbwave-symbol-color-transparent.svg",
        "symbol_on_dark": "masters/thumbwave-symbol-mono-white.svg",
        "lockup": "lockups/thumbwave-horizontal.svg",
        "lockup_on_dark": "lockups/thumbwave-horizontal-dark.svg",
        "stacked": "lockups/thumbwave-stacked.svg",
        "stacked_on_dark": "lockups/thumbwave-stacked-dark.svg",
        "idea": "Two unequal thumbsticks on a shared diagonal axis face each other; their ripples meet mid-gap, split by the colour seam: input out, rumble back.",
        "rationale": [
            "One system for both sticks: ring thickness 9, arc gap 8, arc stroke 10, arc span 76 degrees measured around the inter-disc axis",
            "Centres 100 units apart (7-24-25 triangle), symmetric +/-48 around the colour seam; signature gap exactly 16 units so it survives at 48px",
            "Flat shipped palette; small-size cut drops the arcs at <=24dp; caps simplified to one flat steel (#2E4159)",
            "Lockups crop the symbol to its bounding box and space by rule (gap = 1x small-disc diameter)",
        ],
    }],
    "recommendation": "Adopt D5 v2 as the Thumbwave mark pending final approval. Apply by regenerating the Android icon set from masters/thumbwave-symbol-color-transparent.svg (see app-icon/README.md); the APK still ships the previous master until then.",
    "next_steps": ["Approve this kit", "Apply: regenerate launcher/themed/notification icons", "Outline the wordmark with a licensed rounded font"],
}
(KIT / "presentation-spec.json").write_text(json.dumps(spec, indent=2))
r = run(["python3", str(SK / "presentation_board.py"), str(KIT / "presentation-spec.json"),
         "-o", str(KIT / "presentation.html")])
print(r.stdout[-400:] if r.stdout else "")

def font(size, bold=True):
    try: return ImageFont.truetype("DejaVuSans-Bold.ttf" if bold else "DejaVuSans.ttf", size)
    except OSError: return ImageFont.load_default()

tiles = [
    ("colour master (navy tile)", MAST / "thumbwave-symbol-color.svg", NAVY),
    ("colour transparent / white bg", MAST / "thumbwave-symbol-color-transparent.svg", "#FFFFFF"),
    ("mono black", MAST / "thumbwave-symbol-mono-black.svg", "#FFFFFF"),
    ("mono white (themed)", MAST / "thumbwave-symbol-mono-white.svg", "#000000"),
    ("small cut black (<=24dp)", MAST / "thumbwave-symbol-small-black.svg", "#FFFFFF"),
    ("small cut white", MAST / "thumbwave-symbol-small-white.svg", "#000000"),
]
for name, src, _ in tiles:
    rsvg(src, R / (src.stem + ".png"), 512)
for name, src, w, h in [("lockup-h", LOCK / "thumbwave-horizontal.svg", 1520, 512),
                        ("lockup-h-dark", LOCK / "thumbwave-horizontal-dark.svg", 1520, 512),
                        ("lockup-s", LOCK / "thumbwave-stacked.svg", 720, 616),
                        ("wordmark", LOCK / "thumbwave-wordmark.svg", 800, 160)]:
    rsvg(src, R / (src.stem + ".png"), w, h)

W2, PAD2, CELL2 = 1560, 28, 470
canvas = Image.new("RGB", (W2, 1650), "#F4F3EF"); d = ImageDraw.Draw(canvas)
d.text((PAD2, 14), "Thumbwave D5 v2 — refined kit contact sheet (review only)", font=font(30), fill="#111")
y = 64
for i, (name, src, bg) in enumerate(tiles):
    im = Image.open(R / (src.stem + ".png")).convert("RGBA").resize((CELL2, CELL2), Image.LANCZOS)
    b = Image.new("RGB", im.size, bg); b.paste(im, (0, 0), im)
    cx = PAD2 + (i % 3) * (CELL2 + 24); cy = y + (i // 3) * (CELL2 + 44)
    canvas.paste(b, (cx, cy)); d.text((cx, cy + CELL2 + 8), name, font=font(22), fill="#333")
y2 = y + 2 * (CELL2 + 44) + 10
for i, (name, src, bg) in enumerate([("horizontal lockup", LOCK / "thumbwave-horizontal.svg", "#FFFFFF"),
                                     ("horizontal (dark)", LOCK / "thumbwave-horizontal-dark.svg", NAVY),
                                     ("stacked", LOCK / "thumbwave-stacked.svg", "#FFFFFF")]):
    keys = {"thumbwave-horizontal.svg": "thumbwave-horizontal.png", "thumbwave-horizontal-dark.svg": "thumbwave-horizontal-dark.png", "thumbwave-stacked.svg": "thumbwave-stacked.png"}
    im = Image.open(R / keys[src.name]).convert("RGBA")
    w = 470; h = int(im.height * w / im.width)
    if h > 300: h = 300; w = int(im.width * h / im.height)
    im = im.resize((w, h), Image.LANCZOS)
    b = Image.new("RGB", (470, 300), bg); b.paste(im, ((470 - w) // 2, (300 - h) // 2), im)
    cx = PAD2 + i * (CELL2 + 24)
    canvas.paste(b, (cx, y2)); d.text((cx, y2 + 308), name, font=font(22), fill="#333")
canvas = canvas.crop((0, 0, W2, y2 + 350))
canvas.save(KIT / "kit-preview.png")
print("wrote", KIT / "kit-preview.png", canvas.size)
