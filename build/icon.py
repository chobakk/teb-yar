"""Makes icon.ico from logo.jpg. Only needed again when the logo changes: python3 build/icon.py"""
import math
import sys
from pathlib import Path
from PIL import Image, ImageDraw

here = Path(__file__).parent
logo = Image.open(here / "logo.jpg").convert("RGB")
W, H = logo.size


def alpha_from_white(img):
    """Turns white into transparency without a pale fringe (colour is un-mixed from white)."""
    out = Image.new("RGBA", img.size)
    px, src = out.load(), img.load()
    for y in range(img.height):
        for x in range(img.width):
            low = min(src[x, y])
            a = 0 if low > 244 else min(255, round((255 - low) * 255 / 170))  # 170: how far turquoise is from white
            if a:
                px[x, y] = tuple(max(0, min(255, round(255 - (255 - c) * 255 / a))) for c in src[x, y]) + (a,)
    return out


# Outside the ring becomes transparent. The brush ring is uneven, so its outer edge is measured per degree.
ring = alpha_from_white(logo)
alpha, mx, my = ring.getchannel("A").load(), W / 2, H / 2
edge = []
for degree in range(360):
    dx, dy = math.cos(math.radians(degree)), math.sin(math.radians(degree))
    r = next(r for r in range(W // 2 - 2, 0, -1) if alpha[int(mx + r * dx), int(my + r * dy)] > 200) - 3
    r = max(r, 256)  # the brush left gaps on the left side
    edge.append((4 * (mx + r * dx), 4 * (my + r * dy)))
inside = Image.new("L", (W * 4, H * 4))
ImageDraw.Draw(inside).polygon(edge, fill=255)
inside = inside.resize((W, H), Image.LANCZOS)
full = Image.merge("RGBA", (*logo.split(), inside))
full = Image.alpha_composite(ring, full)
box = full.getbbox()
side = max(box[2] - box[0], box[3] - box[1])
cx, cy = (box[0] + box[2]) // 2, (box[1] + box[3]) // 2
full = full.crop((cx - side // 2, cy - side // 2, cx - side // 2 + side, cy - side // 2 + side))

# Small sizes: the stethoscope mark alone on a white disc.
mark = alpha_from_white(logo.crop((200, 130, 390, 315)))
mark = mark.crop(mark.getbbox())


def small(size):
    big = size * 16
    canvas = Image.new("RGBA", (big, big))
    ImageDraw.Draw(canvas).ellipse((0, 0, big - 1, big - 1), fill="white")
    m = mark.copy()
    m = m.resize((round(big * 0.94 * m.width / m.height), round(big * 0.94)), Image.LANCZOS)
    canvas.alpha_composite(m, ((big - m.width) // 2, (big - m.height) // 2))
    return canvas.resize((size, size), Image.LANCZOS)


images = [small(s) for s in (16, 24, 32, 48)] + [full.resize((s, s), Image.LANCZOS) for s in (64, 128, 256)]
images[-1].save(here / "icon.ico", sizes=[i.size for i in images], append_images=images[:-1])

if len(sys.argv) > 1:  # preview sheet on light and dark ground
    sheet = Image.new("RGB", (1100, 640), "#f3f3f3")
    ImageDraw.Draw(sheet).rectangle((0, 320, 1100, 640), fill="#202020")
    for row in (0, 320):
        x = 10
        for i in images:
            sheet.paste(i, (x, row + 10), i)
            if i.width < 64:
                b = i.resize((i.width * (96 // i.width), i.width * (96 // i.width)), Image.NEAREST)
                sheet.paste(b, (x, row + 160), b)
            x += max(i.width, 100) + 10
    sheet.save(sys.argv[1])
