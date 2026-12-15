# Draws the extension icons and the tray icons (one per state).
import sys
from PIL import Image, ImageDraw
root = sys.argv[1]
def draw(size, color):
    s = size * 4
    im = Image.new("RGBA", (s, s), (0, 0, 0, 0))
    d = ImageDraw.Draw(im)
    r = s // 5
    d.rounded_rectangle([0, 0, s - 1, s - 1], radius=r, fill=(13, 15, 17, 255))
    # an open book: two pages
    m = s // 8
    d.polygon([(m, s*0.30), (s//2, s*0.38), (s//2, s*0.80), (m, s*0.72)], fill=(238, 241, 243, 255))
    d.polygon([(s-m, s*0.30), (s//2, s*0.38), (s//2, s*0.80), (s-m, s*0.72)], fill=(200, 206, 212, 255))
    # status bar on top
    d.rectangle([m, s*0.10, s-m, s*0.20], fill=color)
    return im.resize((size, size), Image.LANCZOS)
red = (232, 37, 26, 255)
for n in (16, 48, 128):
    draw(n, red).save(f"{root}/extension/icon{n}.png")
states = {"app": red, "study": (60, 207, 116, 255), "offtask": (240, 162, 58, 255), "block": red, "away": (154, 164, 173, 255), "offline": (90, 160, 255, 255)}
for k, c in states.items():
    big = draw(256, c)
    big.save(f"{root}/win/icons/{k}.ico", sizes=[(16, 16), (20, 20), (24, 24), (32, 32), (48, 48), (256, 256)])
print("ok")
