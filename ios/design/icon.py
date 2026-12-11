"""Draws the Switchboard app icon: a dark patch panel of jack sockets joined
by two glowing patch cords. Run: python3 ios/design/icon.py <out.png>
Drawn at 4x and scaled down for smooth edges. Full-bleed and opaque, as
iOS wants (it rounds the corners itself)."""
import sys
from PIL import Image, ImageDraw, ImageFilter

S = 4096
OUT = 1024

def lerp(a, b, t):
    return tuple(round(x + (y - x) * t) for x, y in zip(a, b))

def bezier(p0, p1, p2, p3, n=1600):
    pts = []
    for i in range(n + 1):
        t = i / n
        u = 1 - t
        pts.append((u**3 * p0[0] + 3 * u * u * t * p1[0] + 3 * u * t * t * p2[0] + t**3 * p3[0],
                    u**3 * p0[1] + 3 * u * u * t * p1[1] + 3 * u * t * t * p2[1] + t**3 * p3[1]))
    return pts

def stroke(draw, pts, width, color):
    # Overlapping discs along the curve: smooth, round-capped, no seams
    # (PIL's wide polylines leave hatching on tight curves).
    r = width / 2
    for x, y in pts:
        draw.ellipse((x - r, y - r, x + r, y + r), fill=color)

# Background: deep indigo, lighter at the top.
img = Image.new("RGB", (S, S))
top, bottom = (44, 40, 112), (14, 14, 38)
px = ImageDraw.Draw(img)
for y in range(S):
    px.line((0, y, S, y), fill=lerp(top, bottom, y / S))

# Jack sockets: a 3x3 panel.
cols = [1000, 2048, 3096]
jacks = [(x, y) for y in cols for x in cols]
d = ImageDraw.Draw(img)
for x, y in jacks:
    d.ellipse((x - 250, y - 250, x + 250, y + 250), fill=(70, 72, 140))
    d.ellipse((x - 175, y - 175, x + 175, y + 175), fill=(24, 24, 56))
    d.ellipse((x - 95, y - 95, x + 95, y + 95), fill=(8, 8, 22))

# Patch cords hang between jacks; a soft glow under each.
cords = [
    ((1000, 1000), (1250, 2700), (2700, 2900), (3096, 2048), (255, 176, 32)),   # amber
    ((2048, 3096), (2000, 1700), (3300, 1500), (3096, 1000), (255, 90, 120)),   # coral
]
glow = Image.new("RGBA", (S, S), (0, 0, 0, 0))
g = ImageDraw.Draw(glow)
for p0, p1, p2, p3, c in cords:
    stroke(g, bezier(p0, p1, p2, p3), 330, c + (150,))
glow = glow.filter(ImageFilter.GaussianBlur(120))
img = Image.alpha_composite(img.convert("RGBA"), glow)

d = ImageDraw.Draw(img)
for p0, p1, p2, p3, c in cords:
    pts = bezier(p0, p1, p2, p3)
    stroke(d, pts, 200, c)
    stroke(d, pts, 70, lerp(c, (255, 255, 255), 0.45))  # highlight along the cord
    for x, y in (p0, p3):  # plugs seated in their jacks
        d.ellipse((x - 215, y - 215, x + 215, y + 215), fill=c)
        d.ellipse((x - 120, y - 120, x + 120, y + 120), fill=lerp(c, (255, 255, 255), 0.55))

img.convert("RGB").resize((OUT, OUT), Image.LANCZOS).save(sys.argv[1] if len(sys.argv) > 1 else "icon.png")
