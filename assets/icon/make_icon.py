#!/usr/bin/env python3
"""FlashKit Desktop icon — deterministic, code-drawn, no image generation.

Concept: a flash-memory chip. A charcoal rounded-square chip body
carries three steel-grey pins on each side, and on its face a bold
amber "F" for FlashKit — whose middle crossbar IS a lightning bolt,
jutting right from the stem with its tip pointing down-right. The
bolt is the F's arm, not a separate symbol, so the mark is one
gesture: F + flash. Unique silhouette (chip pins + F-bolt), flat
fills only, readable at 16px.

Palette only: charcoal #17181A, amber #F59E0B, steel grey #8A919C
(pins), hairline #2E3237. No gradients, no glow, no glass, no
shadows, no purple/blue, no 3D, no decorative blobs, no text.

Everything is drawn from 512-canvas coordinates, supersampled 4x
and downscaled (LANCZOS) so each size is crisp.

Outputs (all under assets/icon/):
  icon-512.png   512px master (transparent outside chip + pins)
  icon-256.png   256px master
  flashkit.ico   Windows icon: 256 / 48 / 32 / 16
  preview.png    legibility check: 16/32/48 (columns, left to right)
                 on dark (top row) and light (bottom row), each
                 upscaled 4x nearest-neighbour so pixels are visible

Usage: python3 assets/icon/make_icon.py
Requires: Pillow (PIL).
"""

import os

from PIL import Image, ImageDraw

HERE = os.path.dirname(os.path.abspath(__file__))

TILE = (0x17, 0x18, 0x1A, 255)      # charcoal #17181A
BORDER = (0x2E, 0x32, 0x37, 255)    # hairline so the tile reads on dark
AMBER = (0xF5, 0x9E, 0x0B, 255)     # amber #F59E0B
STEEL = (0x8A, 0x91, 0x9C, 255)     # steel grey #8A919C (chip pins)

# --- 512-canvas geometry -------------------------------------------------
# Chip body: rounded square inset 40px, radius 88.
TILE_BOX = (40, 40, 472, 472)
TILE_RADIUS = 88

# Chip pins: 3 per side, protruding 26px past the tile edge, 40px tall.
# Drawn first so the tile overlaps their inner 4px.
PIN_X_LEFT = (14, 44)    # tile edge at x=40
PIN_X_RIGHT = (468, 498)  # tile edge at x=472
PIN_Y = ((130, 170), (236, 276), (342, 382))

# The "F": stem + top bar, both 72px thick.
F_STEM = (144, 124, 216, 388)     # x0, y0, x1, y1
F_TOPBAR = (144, 124, 372, 196)

# The bolt crossbar: a horizontal lightning bolt (classic 6-point bolt
# rotated 90 deg clockwise), tail merging into the stem, tip pointing
# right-down. Clockwise from the tail tip.
BOLT_512 = [
    (152, 244),  # tail tip (hidden inside the stem, no spike past it)
    (270, 324),  # lower jog tip
    (270, 263),  # inner notch (up)
    (384, 317),  # main tip, pointing right-down
    (252, 220),  # upper edge
    (252, 281),  # inner notch (down)
]

SS = 4  # supersampling factor


def _scale(box, big):
    """Scale a 512-canvas box/polygon to `big` px coordinates."""
    f = big / 512.0
    if isinstance(box[0], tuple):
        return [(int(x * f), int(y * f)) for (x, y) in box]
    return tuple(int(v * f) for v in box)


def draw(size):
    """Draw the icon at `size` px (chip + pins + F-bolt), RGBA."""
    big = size * SS
    img = Image.new("RGBA", (big, big), (0, 0, 0, 0))
    d = ImageDraw.Draw(img)

    # Pins first (tile drawn over their inner ends).
    for y0, y1 in PIN_Y:
        d.rectangle(
            _scale((PIN_X_LEFT[0], y0, PIN_X_LEFT[1], y1), big), fill=STEEL
        )
        d.rectangle(
            _scale((PIN_X_RIGHT[0], y0, PIN_X_RIGHT[1], y1), big), fill=STEEL
        )

    # Chip body.
    d.rounded_rectangle(
        _scale(TILE_BOX, big),
        radius=int(TILE_RADIUS * big / 512),
        fill=TILE,
        outline=BORDER,
        width=3 * SS,
    )

    # The "F": stem + top bar.
    d.rectangle(_scale(F_STEM, big), fill=AMBER)
    d.rectangle(_scale(F_TOPBAR, big), fill=AMBER)

    # The bolt crossbar.
    d.polygon(_scale(BOLT_512, big), fill=AMBER)
    return img.resize((size, size), Image.LANCZOS)


def main():
    master = draw(512)
    master.save(os.path.join(HERE, "icon-512.png"))
    draw(256).save(os.path.join(HERE, "icon-256.png"))

    # Windows .ico: 256 (PNG) + 48/32/16 (BMP), all from the master.
    ico_sizes = [(256, 256), (48, 48), (32, 32), (16, 16)]
    master.save(
        os.path.join(HERE, "flashkit.ico"),
        format="ICO",
        sizes=ico_sizes,
    )

    # Legibility preview: 16/32/48 on dark and light backgrounds.
    # Each icon is upscaled 4x with NEAREST so its real pixels are
    # visible; columns are 16 / 32 / 48 left to right, dark row on top.
    up = 4
    widths = [s * up for s in (16, 32, 48)]
    total_w = sum(widths)
    row_h = max(widths)
    prev = Image.new("RGBA", (total_w, row_h * 2), (0, 0, 0, 0))
    for row, bg in enumerate([(0x17, 0x18, 0x1A, 255), (0xF4, 0xF4, 0xF2, 255)]):
        x = 0
        for size, w in zip((16, 32, 48), widths):
            cell = Image.new("RGBA", (w, row_h), bg)
            icon = draw(size).resize((w, w), Image.NEAREST)
            cell.alpha_composite(icon, (0, (row_h - w) // 2))
            prev.alpha_composite(cell, (x, row * row_h))
            x += w
    prev.save(os.path.join(HERE, "preview.png"))
    print("wrote icon-512.png, icon-256.png, flashkit.ico, preview.png")


if __name__ == "__main__":
    main()
