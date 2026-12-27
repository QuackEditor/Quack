"""Compose real 2x captures, a moving camera and animated pond graphics."""

import sys
import time
from bisect import bisect_right
from functools import lru_cache
from math import pi, sin
from pathlib import Path

import cairo as cr
from timeline import END, FPS, cursor, headings, screen, view
from water import (
    clamp,
    disk,
    dragon,
    ink,
    label,
    line,
    mascot,
    pool,
    ramp,
    ring,
    rounded,
    surface,
    title,
)


def mouse(c, p, z, ox, oy):
    if not p:
        return
    x, y, a, age, held = p
    size = 0.89 if held else 1
    c.save()
    c.translate(x * z + ox, y * z + oy)
    if 0 <= age < 0.42:
        u = age / 0.42
        r = 9 + 42 * (1 - (1 - u) ** 3)
        disk(c, 0, 0, r, "FFDB66", 0.22 * (1 - u) * a)
        ring(c, 0, 0, r, r, "FFDC60", a * (1 - u), 3)
        size *= 1 - 0.17 * max(0, 1 - abs(age - 0.06) / 0.09)
    c.rotate(-0.16)
    c.scale(size, size)
    c.set_line_join(cr.LINE_JOIN_ROUND)
    for j in [1, 0]:
        c.save()
        c.translate(j * 2, j * 4)
        c.move_to(0, 0)
        for xy in [(0, 39), (10, 30), (18, 47), (26, 43), (18, 27), (33, 27)]:
            c.line_to(*xy)
        c.close_path()
        c.set_line_width(3 + j * 2)
        ink(c, "11111B", a * (0.23 if j else 0.98))
        c.stroke_preserve()
        ink(c, "080B1A" if j else "FFFFFF", a * (0.23 if j else 1))
        c.fill()
        c.restore()
    c.restore()


@lru_cache(maxsize=5)
def still(name):
    return cr.ImageSurface.create_from_png(f"shots/{name}.png")


def caption(c, t):
    idx = max(0, bisect_right(headings, (t, chr(65535))) - 1)
    at, text, shortcut = headings[idx]
    end = headings[idx + 1][0] if idx + 1 < len(headings) else 113.7
    a = ramp(t, at, at + 0.19) * (1 - ramp(t, end - 0.13, end))
    y = 1038
    hop = sin(2 * pi * t) ** 2
    mascot(c, 89, y - 6 * hop, 68, 0.08 * sin(2 * pi * t), t, hop)
    w = label(c, 149, y + 12 + 9 * (1 - a), text, 40, "F6FCFF", a, 0)
    x = 149 + w + 30
    if shortcut:
        for key in shortcut.split() if shortcut.startswith("Ctrl ") else [shortcut]:
            c.select_font_face("Inter SemiBold")
            c.set_font_size(24)
            box = c.text_extents(key).x_advance + 31
            rounded(c, x, y - 23, box, 44, 12)
            ink(c, "83EEF5", 0.16 * a)
            c.fill()
            label(c, x + box / 2, y + 7, key, 24, "B5FFF7", a, font="Inter SemiBold")
            x += box + 10
    # The dragonfly travels the length of the pond as the cut progresses.
    u = clamp((t - 4 - 8 * ramp(t, 57, 114)) / 102)
    x = 1395 + 392 * u
    line(c, 1395, y, 1787, y, "CDF4FF", 3, 0.27)
    line(c, 1395, y, x, y, "8BFFF1", 3, 0.83)
    for at in [4, 21, 35, 57, 79, 96, 106]:
        disk(c, 1395 + 392 * (at - 4) / 102, y, 5.1, "FFE680" if t >= at else "7DAFB6")
    dragon(c, x, y - 4 * sin(t * 4), 0.41, -0.09 + 0.14 * sin(t * 2.7), t)


def editor(c, t, k):
    z, x, y = view(t)
    z *= 1.1875
    sw, sh = 1824, 969
    xx = 48 - clamp(x * z - sw / 2, 0, z * 1536 - sw)
    yy = 25 - clamp(y * z - sh / 2, 0, z * 816 - sh)
    c.save()
    if k < 1:
        c.translate(960, 540 + 1110 * (1 - k))
        c.scale(0.83 + 0.17 * k, 0.83 + 0.17 * k)
        c.translate(-960, -540)
    for i in [31, 23, 16, 10, 5, 2]:
        rounded(c, 48 - i, 35 - i, sw + 2 * i, sh + 2 * i, 24 + i)
        ink(c, "030A1D", 0.13)
        c.fill()
    c.save()
    rounded(c, 48, 25, sw, sh, 22)
    c.clip()

    def paint(name):
        c.save()
        c.translate(xx, yy)
        c.scale(z / 2, z / 2)
        c.set_source_surface(still(name))
        c.get_source().set_filter(cr.FILTER_BILINEAR)
        c.get_source().set_extend(cr.EXTEND_PAD)
        c.paint()
        c.restore()

    transition = next((at for at in (83.5, 85.5, 87.5) if abs(t - at) < 0.42), None)
    if transition:
        # Expand a circular reveal across the unchanged source file.
        paint(screen(transition - 0.5))
        u = ramp(t, transition - 0.42, transition + 0.42)
        r = 1380 * u
        c.save()
        c.arc(785, 399, r, 0, 2 * pi)
        c.clip()
        paint(screen(transition + 0.5))
        c.restore()
        ring(c, 785, 399, r + 1, r + 1, "ABFFF6", 0.7 * sin(pi * u), 4)
        ring(c, 785, 399, r + 19, r + 19, "ABFFF6", 0.43 * sin(pi * u), 2)
    else:
        paint(screen(t))
    mouse(c, cursor(t), z, xx, yy)
    c.restore()
    rounded(c, 48, 25, sw, sh, 22)
    ink(c, "D3FCFF", 0.38)
    c.set_line_width(1.7)
    c.stroke()
    caption(c, t)
    c.restore()


def frame(idx):
    t = idx / FPS
    out = surface()
    c = cr.Context(out)
    k = ramp(t, 3.38, 4.18) * (1 - ramp(t, 113.42, 114.24))
    pool(c, t, False)
    if k < 1:
        c.push_group()
        pool(c, t, True)
        c.pop_group_to_source()
        c.paint_with_alpha(1 - k)
    if k < 1:
        title(c, t, t > 100)
    if k > 0:
        editor(c, t, k)
    if t > END - 0.55:
        ink(c, "0D1932", ramp(t, END - 0.55, END))
        c.paint()
    return out


if __name__ == "__main__":
    if sys.argv[1] == "render":
        start = time.monotonic()
        for i in range(int(sys.argv[2]) * FPS, int(sys.argv[3]) * FPS):
            out = frame(i)
            sys.stdout.buffer.write(out.get_data())
            if i % 120 == 0:
                print(i // FPS, round(time.monotonic() - start, 1), file=sys.stderr, flush=True)
    else:
        for t in sys.argv[1:]:
            path = Path(f"proofs/frame-{t}-{time.time_ns()}.png")
            frame(round(float(t) * FPS)).write_to_png(str(path))
            print(path)
