# Thumbwave — Logo Guidelines (compact, kit v2)

> Status: **refined kit for review** in `assets/logo-candidates/kit-d5-v2/`
> (supersedes `kit-d5/` v1, which is kept untouched for comparison). The APK
> still ships the previous master (`assets/logo_solid.svg`) until this kit is
> approved and applied.

## 1. The logo
- **Idea**: two unequal thumbsticks face each other on a shared diagonal axis;
  their ripples meet mid-gap, split by the colour seam — input out to the
  game, rumble back to the thumb.
- **Versions**: primary colour symbol · mono black · mono white (reversed /
  themed) · small-size cut (no exchange arcs) · horizontal lockup · stacked
  lockup · wordmark-only.
- **Files**: `masters/*.svg` (source of truth) · `lockups/*.svg` ·
  `variants/` (script-derived mono) · `web/` (favicon/PWA set) ·
  `app-icon/` (Android densities, **not applied**).

## 2. Construction (256-unit grid)
- Stick centres (80,108) and (176,136): 100 units apart (7-24-25 triangle),
  symmetric ±48 around the seam x=128.
- Disc radii 28 / 20; shared ring thickness 9 (caps 19 / 11).
- Exchange arcs: shared stroke 10, shared gap 8 ring→arc, shared span 76°,
  measured around the inter-centre axis so the tips face each other.
- Signature gap between arc tips: exactly 16 units on the axis; the seam
  passes through this gap, touching neither arc.
- Body silhouette is retained from the A3 family exploration (same path as
  the shipped master's proportions, smoothed shoulders).

## 3. Clear space
Keep a clear zone of **1 × the small stick's diameter** (40 units at 256)
around the symbol on all sides; for lockups the same unit around the whole
lockup. It scales with the logo — never a fixed distance.

## 4. Minimum size
| Version | Screen | Print |
|---|---|---|
| Horizontal lockup | 96 px wide | 25 mm wide |
| Full symbol (with exchange arcs) | 32 px | 10 mm |
| Small-size cut (discs only) | 16 px (favicon / 24dp notification) | 6 mm |

Below 32 px always use the small-size cut (`masters/thumbwave-symbol-small-*`).

## 5. Colour
| Name | HEX | RGB | CMYK | Pantone |
|---|---|---|---|---|
| Navy (tile / "thumb" on dark) | #141E2C | 20, 30, 44 | 55, 32, 0, 83 | n/a — proof to HEX |
| Wave blue | #35A5DC | 53, 165, 220 | 76, 25, 0, 14 | n/a — proof to HEX |
| Ice white | #EAF2F8 | 234, 242, 248 | 6, 2, 0, 3 | n/a — proof to HEX |
| Cap steel | #2E4159 | 46, 65, 89 | 48, 27, 0, 65 | n/a — proof to HEX |

**Approved pairs**: full colour on navy #141E2C (primary) · mono black on
white · mono white on black/navy. **Not approved**: colour version on white
(the ice-white half washes out — use mono black). On photos use mono
white/black on a calm area or the navy tile container.

## 6. Typography
- Wordmark: lowercase geometric rounded sans, bold; `thumb` in the
  background-contrast colour, `wave` always #35A5DC.
- Lockup spacing is by rule: symbol cropped to its bounding box; horizontal
  gap = 1× small-disc diameter (40 units at 256 scale); stacked gap = 1×
  small-disc diameter at lockup scale.
- **Lockup files contain live text** (rendered here with a DejaVu Sans
  fallback). Before production, re-set in a licensed rounded font (e.g.
  Poppins Bold / Quicksand Bold, OFL) and outline the letters. Never retype
  the wordmark in another font.

## 7. Don'ts
- Don't equalise the discs, change the ring thickness on one stick only, or
  re-aim the arcs off the inter-disc axis.
- Don't mirror the mark (it is asymmetric; mirroring flips seam and story),
  rotate, stretch, recolour outside the palette, or add gradients/shadows.
- Don't use the full symbol below 32 px (see small-size cut).
- Don't place the colour version on white or busy backgrounds.

## 8. Production notes
- Knockouts (disc rings, exchange arcs) are painted in the tile colour
  #141E2C, following the existing `assets/README.md` precedent: the colour
  master is always rendered on the navy tile (the Android adaptive
  background is the same navy). On any other dark background use mono-white.
- Android application (when approved): regenerate launcher foregrounds from
  `masters/thumbwave-symbol-color-transparent.svg` per `app-icon/README.md`;
  themed icon from `masters/thumbwave-symbol-mono-white.svg`, notification
  icon from `masters/thumbwave-symbol-small-white.svg` (VectorDrawable
  conversion happens at apply time).
- No trademark clearance has been performed; commission a professional
  search before public release.

## 9. Verification performed
- `svg_audit.py`: colour masters 99/100, small colour cut 100/100, mono
  versions 91–92/100. Lockups score lower under the heuristic (live text +
  transforms); their spacing was verified visually instead.
- All masters and lockups rendered and visually inspected
  (`kit-preview.png`), including reversed mono and the small-size cut.
- Presentation board: `presentation.html` (5 slides; software mockups).
  PNG slide export unavailable here (no Chrome/Chromium).
