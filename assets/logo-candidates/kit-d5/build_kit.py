#!/usr/bin/env python3
"""Build the D5 logo kit (review-only; nothing is applied to android/).
Masters follow the repo precedent: navy tile + painted knockouts in the
tile colour (see assets/README.md), flattened to the shipped palette."""
import subprocess, pathlib, json
from PIL import Image, ImageDraw, ImageFont

ROOT = pathlib.Path(__file__).resolve().parent.parent.parent.parent
KIT = pathlib.Path(__file__).resolve().parent
SK = ROOT / ".agents/skills/logo-design/scripts"
MAST = KIT / "masters"; LOCK = KIT / "lockups"; APP = KIT / "app-icon"
for d in (MAST, LOCK, APP, KIT / "web", KIT / "variants"):
    d.mkdir(parents=True, exist_ok=True)

NAVY, BLUE, WHITE, CAP = "#141E2C", "#35A5DC", "#EAF2F8", "#22344A"
BODY = ("M104 64 L152 64 C170 64 184 62 196 74 C214 90 224 118 228 148 "
        "C231 172 222 190 204 190 C190 190 181 179 172 165 "
        "C166 156 160 154 150 154 L106 154 C96 154 90 156 84 165 "
        "C75 179 66 190 52 190 C34 190 25 172 28 148 "
        "C32 118 42 90 60 74 C72 62 86 64 104 64 Z")
ARCS = [("M116.4 137.1 A38 38 0 0 0 116.4 78.9", 10), ("M142.9 142.5 A29 29 0 0 1 142.9 113.5", 9)]
DISCS = [(92, 108, 28, 18), (168, 128, 20, 12)]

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

# ---- lockups (live text: outline with a licensed rounded font before production) ----
FONT = "font-family=\"'Poppins','Quicksand','DejaVu Sans',sans-serif\" font-weight=\"700\""
def wordmark(thumb_color):
    return f'<tspan fill="{thumb_color}">thumb</tspan><tspan fill="{BLUE}">wave</tspan>'

def lockup_h(thumb_color):
    return (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 720 256"><title>Thumbwave logo — horizontal lockup</title>'
            f'{color_inner()}'
            f'<text x="282" y="156" font-size="64" letter-spacing="-1" {FONT}>{wordmark(thumb_color)}</text></svg>')

def lockup_stacked(thumb_color):
    return (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 256 336"><title>Thumbwave logo — stacked lockup</title>'
            f'{color_inner()}'
            f'<text x="128" y="312" text-anchor="middle" font-size="36" letter-spacing="-1" {FONT}>{wordmark(thumb_color)}</text></svg>')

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
    print("$", " ".join(cmd[1:4]), "...", r.returncode)
    if r.returncode: print(r.stdout[-1500:], r.stderr[-1500:])
    return r

# ---- script variants: mono derived from mono-black master (keep-white = true holes) ----
run(["python3", str(SK / "export_variants.py"), str(MAST / "thumbwave-symbol-mono-black.svg"),
     "--name", "thumbwave", "--title", "Thumbwave logo", "--keep-white",
     "--only", "black", "mono", "--mono", NAVY, "--mono", BLUE,
     "--out-dir", str(KIT / "variants")])
# ---- web + app-icon tile + favicon from small colour cut ----
run(["python3", str(SK / "export_variants.py"), str(MAST / "thumbwave-symbol-color-transparent.svg"),
     "--name", "thumbwave", "--title", "Thumbwave logo",
     "--only", "app-icon", "favicon", "square",
     "--icon-bg", NAVY, "--icon-fg", "keep",
     "--favicon-source", str(MAST / "thumbwave-symbol-small-color.svg"),
     "--web-icons", "--out-dir", str(KIT / "web")])

# ---- android-style densities (kit only, mirrors assets/README.md process) ----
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
    "# App-icon assets (kit, NOT applied)\n\nGenerated from `../masters/thumbwave-symbol-color-transparent.svg`\n"
    "with the process in `assets/README.md` (glyph at 105% of the 108dp layer,\n"
    "background `@color/ic_launcher_background` = #141E2C).\n"
    "Themed/notification entries are SVG masters; converting them to Android\nVectorDrawables is part of the apply step.\n")

# ---- audits ----
print("\n== audits ==")
for f in sorted(MAST.glob("*.svg")) + sorted(LOCK.glob("*.svg")):
    r = subprocess.run(["python3", str(SK / "svg_audit.py"), str(f)], capture_output=True, text=True)
    sc = [l for l in r.stdout.splitlines() if "score" in l or "ERROR" in l]
    print(f.name, "·", sc[0] if sc else r.stdout[-200:])

# ---- presentation spec + board (HTML; PNG needs Chrome, unavailable) ----
spec = {
    "brand": "Thumbwave", "tagline": "Your phone is the controller — rumble included.",
    "brief": "Thumbwave turns an Android phone into a wireless Linux PC game controller with bidirectional haptics: input out, rumble back. For PC/Linux gamers and emulator users (Steam Deck, home PC).",
    "adjectives": ["precise-technical", "warm-human", "energetic/playful"],
    "criteria": "Success: reads as a controller at 32px, one-colour and themed-icon versions work, distinct from generic dual-stick pictograms, navy/blue equity kept.",
    "industry": "software",
    "mockups": ["readme", "app-icon", "website", "terminal", "sticker", "social"],
    "nav": ["Features", "Pairing", "Download"],
    "brand_color": NAVY, "tile_color": NAVY, "greyscale": False, "final": True, "round": 2,
    "designer": "Thumbwave project",
    "concepts": [{
        "name": "D5 — Unequal Exchange",
        "symbol": "masters/thumbwave-symbol-mono-black.svg",
        "symbol_on_tile": "masters/thumbwave-symbol-color-transparent.svg",
        "symbol_on_dark": "masters/thumbwave-symbol-mono-white.svg",
        "lockup": "lockups/thumbwave-horizontal.svg",
        "lockup_on_dark": "lockups/thumbwave-horizontal-dark.svg",
        "stacked": "lockups/thumbwave-stacked.svg",
        "stacked_on_dark": "lockups/thumbwave-stacked-dark.svg",
        "idea": "Two unequal thumbsticks face each other, their ripples meeting mid-gap: input out, rumble back.",
        "rationale": [
            "Unequal hero/partner sticks (r28/r20) break the generic symmetric dual-stick layout and the 'eyes' reading",
            "Facing exchange arcs are the bidirectional-haptics story, ownable in pictogram space",
            "Flat shipped palette (navy/blue/white/steel); small-size cut drops the arcs at <=24dp",
            "Clean geometry: audit 91/100 greyscale, 98/100 colour mock",
        ],
    }],
    "recommendation": "Adopt D5 as the Thumbwave mark pending final approval. Apply by regenerating the Android icon set from masters/thumbwave-symbol-color-transparent.svg (see app-icon/README.md); the APK still ships the previous master until then.",
    "next_steps": ["Approve this kit", "Apply: regenerate launcher/themed/notification icons", "Outline the wordmark with a licensed rounded font"],
}
(KIT / "presentation-spec.json").write_text(json.dumps(spec, indent=2))
r = run(["python3", str(SK / "presentation_board.py"), str(KIT / "presentation-spec.json"),
         "-o", str(KIT / "presentation.html")])
print(r.stdout[-800:] if r.stdout else "")

# ---- contact sheet ----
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
for name, src, w, h in [("lockup-h", LOCK / "thumbwave-horizontal.svg", 1440, 512),
                        ("lockup-h-dark", LOCK / "thumbwave-horizontal-dark.svg", 1440, 512),
                        ("lockup-s", LOCK / "thumbwave-stacked.svg", 512, 672),
                        ("wordmark", LOCK / "thumbwave-wordmark.svg", 800, 160)]:
    rsvg(src, R / (src.stem + ".png"), w, h)

W2, PAD2, CELL2 = 1560, 28, 470
canvas = Image.new("RGB", (W2, 1650), "#F4F3EF"); d = ImageDraw.Draw(canvas)
d.text((PAD2, 14), "Thumbwave D5 — kit contact sheet (review only)", font=font(30), fill="#111")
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
print("\n== kit tree ==")
for p in sorted(KIT.rglob("*")):
    if p.is_file() and "renders" not in str(p) and p.name != "build_kit.py":
        print(p.relative_to(KIT))
