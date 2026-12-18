# Thumbwave — Logo Guidelines (compact)

> Status: **kit for review** in `assets/logo-candidates/kit-d5/`. The APK still
> ships the previous master (`assets/logo_solid.svg`) until this kit is approved
> and applied. Prepared with the `logo-design` skill, Phase 7.

## 1. The logo
- **Idea**: two unequal thumbsticks face each other and their ripples meet
  mid-gap — input out to the game, rumble back to the thumb (bidirectional
  haptics in one mark).
- **Versions**: primary colour symbol · mono black · mono white (reversed /
  themed) · small-size cut (no exchange arcs) · horizontal lockup · stacked
  lockup · wordmark-only.
- **Files**: `masters/*.svg` (source of truth) · `lockups/*.svg` ·
  `variants/` (script-derived mono) · `web/` (favicon/PWA set) ·
  `app-icon/` (Android densities, **not applied**). SVG for screens; convert
  to PDF/CMYK only for print with a proof.

## 2. Clear space
Keep a clear zone of **1 × the small stick's diameter** (the smaller disc)
around the symbol on all sides. For lockups, the same unit applies around the
whole lockup. The zone scales with the logo — never use a fixed distance.

## 3. Minimum size
| Version | Screen | Print |
|---|---|---|
| Horizontal lockup | 96 px wide | 25 mm wide |
| Full symbol (with exchange arcs) | 32 px | 10 mm |
| Small-size cut (discs only) | 16 px (favicon / 24dp notification) | 6 mm |

Below 32 px always use the small-size cut (`masters/thumbwave-symbol-small-*`):
the exchange arcs are dropped so the centre does not merge into a blob.

## 4. Colour
| Name | HEX | RGB | CMYK | Pantone |
|---|---|---|---|---|
| Navy (tile / "thumb" on dark) | #141E2C | 20, 30, 44 | 55, 32, 0, 83 | n/a — proof to HEX |
| Wave blue | #35A5DC | 53, 165, 220 | 76, 25, 0, 14 | n/a — proof to HEX |
| Ice white | #EAF2F8 | 234, 242, 248 | 6, 2, 0, 3 | n/a — proof to HEX |
| Cap steel | #22344A | 34, 52, 74 | 54, 30, 0, 71 | n/a — proof to HEX |

**Approved logo/background pairs**: full colour on navy #141E2C (primary) ·
mono black on white · mono white on black/navy.
**Not approved**: the colour version on white — the ice-white half washes out
(use mono black there). On photos use mono white/black on a calm area, or the
navy tile container.

## 5. Typography
- Wordmark: lowercase geometric rounded sans, bold; `thumb` in the
  background-contrast colour, `wave` always #35A5DC.
- **Current lockup files contain live text** (rendered here with a DejaVu Sans
  fallback). Before production use, re-set them in a licensed rounded font
  (e.g. Poppins Bold or Quicksand Bold, OFL) and outline the letters. Never
  retype the wordmark in another font.

## 6. Don'ts
- Don't equalise the two sticks — the unequal sizes are the differentiator.
- Don't mirror the mark: it is asymmetric; mirroring flips the story and seam.
- Don't flip the exchange arcs outward or move them off the centre seam.
- Don't recolour outside the palette, add gradients/shadows/outlines, rotate,
  stretch, or rearrange lockup parts.
- Don't place the colour version on white or on busy backgrounds without the
  navy container.
- Don't use the full symbol below 32 px (see small-size cut).

## 7. Production notes
- Knockouts (disc rings, exchange arcs) are painted in the tile colour
  #141E2C, following the existing `assets/README.md` precedent: the colour
  master is always rendered on the navy tile (Android adaptive background is
  the same navy). On any other dark background use `mono-white` instead.
- Android application (when approved): regenerate launcher foregrounds from
  `masters/thumbwave-symbol-color-transparent.svg` per `app-icon/README.md`;
  themed icon from `masters/thumbwave-symbol-mono-white.svg`, notification
  icon from `masters/thumbwave-symbol-small-white.svg` (VectorDrawable
  conversion happens at apply time).
- No trademark clearance has been performed; commission a professional search
  before public release.

## 8. Verification performed
- `svg_audit.py`: colour masters 99/100, small colour cut 100/100, mono
  versions 91–92/100; lockups score lower only for live text (section 5).
- All masters rendered and visually inspected (`kit-preview.png`), including
  mono reversed and the small-size cut.
- Presentation board: `presentation.html` (5 slides; software mockups:
  README, app-icon, website, terminal, sticker, social). PNG slide export
  was unavailable in this environment (no Chrome/Chromium).
