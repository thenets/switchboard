"""Draws the Switchboard app icon: the Voice Prompt mark (a lime command
chevron, three white voice bars and a lime cursor) on Void.
Run: python3 ios/design/icon.py ios/Sources/Assets.xcassets/AppIcon.appiconset/AppIcon.png

The geometry is the mark's 100 x 100 box (ios/Sources/Mark.swift,
MarkGeometry); the identity sets the box at 82/128 of the icon, centred.
Drawn at 4x and scaled down for smooth edges. Full-bleed and opaque, as
iOS wants (it rounds the corners itself)."""
import sys
from PIL import Image, ImageDraw

OUT = 1024
S = OUT * 4

VOID = (0x0D, 0x10, 0x14)
PAPER = (0xEC, 0xEF, 0xF3)
LIME = (0xC5, 0xF0, 0x3C)

CHEVRON = [(14, 32), (30, 50), (14, 68)]
CHEVRON_WIDTH = 9
BARS = [(40, 38, 8, 24), (54, 24, 8, 52), (68, 34, 8, 32)]
BAR_RADIUS = 4
CURSOR = (82, 40, 9, 20)
CURSOR_RADIUS = 2

u = S * 82 / 128 / 100          # pixels per box unit
o = (S - 100 * u) / 2           # the box, centred


def pt(x, y):
    return (o + x * u, o + y * u)


def rrect(d, x, y, w, h, r, fill):
    x0, y0 = pt(x, y)
    x1, y1 = pt(x + w, y + h)
    d.rounded_rectangle((x0, y0, x1, y1), radius=r * u, fill=fill)


img = Image.new("RGB", (S, S), VOID)
d = ImageDraw.Draw(img)

# The chevron: a round-capped, round-joined stroke.
pts = [pt(x, y) for x, y in CHEVRON]
w = CHEVRON_WIDTH * u
d.line(pts, fill=LIME, width=round(w), joint="curve")
for x, y in pts:
    d.ellipse((x - w / 2, y - w / 2, x + w / 2, y + w / 2), fill=LIME)

for x, y, bw, bh in BARS:
    rrect(d, x, y, bw, bh, BAR_RADIUS, PAPER)
rrect(d, *CURSOR, CURSOR_RADIUS, LIME)

img.resize((OUT, OUT), Image.LANCZOS).save(sys.argv[1] if len(sys.argv) > 1 else "icon.png")
