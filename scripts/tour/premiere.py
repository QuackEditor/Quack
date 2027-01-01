"""Render Encore from the captured Quack project and two variable fonts."""

import sys
import time
from functools import lru_cache
from io import BytesIO
from math import pi, sin

import cairo as cr
from PIL import Image, ImageDraw, ImageFont

import encore as edit
from film import mouse, still
from timeline import FPS, cursor, screen
from water import (
    bg,
    clamp,
    ink,
    line,
    mascot,
    pool,
    ramp,
    rounded,
    star,
    surface,
    title,
)


@lru_cache(8)
def lettering(text, headline=False, points=47, color="#f5fbff"):
    family, size, limit = ("gluten", 180, 1470) if headline else ("nunito", points, 1580)

    def face(size):
        f = ImageFont.truetype(f"fonts/{family}.ttf", size)
        f.set_variation_by_axes([860, -4] if headline else [800])
        return f

    font = face(size)
    if font.getlength(text) > limit:
        font = face(int(size * limit / font.getlength(text)))
    l, t, r, b = font.getbbox(text)
    im = Image.new("RGBA", (r - l + 64, b - t + 80))
    d = ImageDraw.Draw(im)
    if headline:
        for dy, fill, width in [(15, "#070d26", 13), (10, "#ed8336", 6), (0, "#ffde45", 0)]:
            d.text((32 - l, 32 - t + dy), text, fill, font, stroke_width=width, stroke_fill=fill)
    else:
        d.text((32 - l, 32 - t), text, color, font)
    buf = BytesIO()
    im.save(buf, "PNG")
    buf.seek(0)
    return cr.ImageSurface.create_from_png(buf)


def pop(c, t):
    at, name = edit.current(edit.chapters, t)
    age = t - at
    if not 0 < age < 1.24:
        return
    enter = ramp(age, 0, 0.32)
    leave = ramp(age, 0.91, 1.24)
    pulse = enter * (1 - leave)
    ink(c, "070d26", 0.76 * pulse)
    c.paint()
    s = lettering(name, True)
    c.save()
    c.translate(960, 510 + 60 * (1 - enter) - 50 * leave)
    c.rotate(-0.048 + 0.09 * (1 - enter) - 0.07 * leave)
    k = 0.07 + 0.93 * pulse + 0.13 * sin(pi * enter) + 0.11 * sin(pi * leave)
    c.scale(k, k)
    w = s.get_width() / 2
    c.set_source_surface(s, -w, -s.get_height() / 2 + 8)
    c.paint_with_alpha(min(1, pulse * 3))
    for sign in (-1, 1):
        for j in range(3):
            x = sign * (w + 36 + 44 * age - abs(j - 1) * 60)
            y = (j - 1) * 117 + sign * 24
            star(
                c,
                x,
                y,
                (35 if j == 1 else 18) * sin(pi * age / 1.24) ** 0.6,
                "7cf6ea" if j == 1 else "ffdf4a",
                pulse,
            )
    c.restore()


@lru_cache(2)
def plate(name, lens):
    out = surface()
    c = cr.Context(out)
    c.set_source_surface(bg)
    c.paint()
    source = still(name)
    w, h = source.get_width(), source.get_height()
    zoom, x, y = lens
    z = zoom * 1.1875
    scale = z / 2
    xx = 48 - round(clamp(x * z - 912, 0, z * 1536 - 1824))
    yy = 25 - round(clamp(y * z - 484.5, 0, z * 816 - 969))
    if (w, h) != (3072, 1632):
        scale = min(1824 / w, 969 / h, 2)
        xx, yy = round(960 - w * scale / 2), round(509.5 - h * scale / 2)
    left, top = max(48, xx), max(25, yy)
    width, height = min(1824, w * scale), min(969, h * scale)
    for i in [28, 17, 9, 4]:
        rounded(c, left - i, top + 9 - i, width + 2 * i, height + 2 * i, 24 + i)
        ink(c, "02091b", 0.18)
        c.fill()
    rounded(c, left, top, width, height, 21)
    c.save()
    c.clip_preserve()
    c.translate(xx, yy)
    c.scale(scale, scale)
    c.set_source_surface(source)
    c.get_source().set_filter(cr.FILTER_BILINEAR)
    c.paint()
    c.restore()
    ink(c, "befaff", 0.38)
    c.set_line_width(1.6)
    c.stroke()
    return out, z, xx, yy


def branding(c, x, y, text, size, color, opacity, **kwargs):
    sub = lettering(text, points=size, color="#" + color)
    c.set_source_surface(sub, x - sub.get_width() / 2, y - sub.get_height() / 2 - size * 0.28)
    c.paint_with_alpha(opacity)


def frame(idx):
    t = idx / FPS
    ending = edit.END - 6
    k = ramp(t, 3.38, 4.05) * (1 - ramp(t, ending - 0.52, ending + 0.13))
    out = surface()
    c = cr.Context(out)
    if k < 1:
        pool(c, t, True)
        outro = t > ending - 1
        title(
            c,
            t - ending + 114 if outro else t,
            outro,
            branding,
            ("Open a folder from your terminal with   quack .", 40),
        )
    if k > 0:
        name = screen(t, edit.shots, edit.drags)
        layer, z, x, y = plate(name, edit.current(edit.lenses, t)[1])
        c.save()
        if k < 1:
            c.translate(0, 1080 * (1 - k))
        c.set_source_surface(layer)
        c.paint()
        mouse(c, cursor(t, edit.clicks, edit.drags), z, x, y)
        pop(c, t)
        at, text = edit.current(edit.captions, t)
        sub = lettering(text)
        a = ramp(t, at, at + 0.18)
        c.set_source_surface(
            sub, 960 - sub.get_width() / 2, 1044 - sub.get_height() / 2 + 12 * (1 - a)
        )
        c.paint_with_alpha(a)
        hop = sin(2 * pi * t) ** 2
        mascot(c, 94, 1038 - 6 * hop, 64, 0.1 * sin(2 * pi * t), t, hop)
        # The lower rule slows down for the longer second act.
        progress = t / 114 if t < 66 else 1 - (ending - t) * (1 - 66 / 114) / (ending - 66)
        line(c, 0, 1078, 1920 * progress, 1078, "ffde45", 4)
        c.restore()
    if t > edit.END - 0.55:
        ink(c, "0d1932", ramp(t, edit.END - 0.55, edit.END))
        c.paint()
    return out


if __name__ == "__main__":
    if sys.argv[1] == "render":
        for i in range(int(sys.argv[2]) * FPS, int(sys.argv[3]) * FPS):
            result = frame(i)
            sys.stdout.buffer.write(result.get_data())
    else:
        for value in sys.argv[1:]:
            path = f"proofs/encore-{value}-{time.time_ns()}.png"
            frame(round(float(value) * FPS)).write_to_png(path)
            print(path)
