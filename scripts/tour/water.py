"""Artwork for Lily Hop. World coordinates are 1920 x 1080 at 60 Hz."""

import random
from functools import lru_cache
from math import cos, pi, sin, tau
from pathlib import Path

import cairo as cr
import gi

gi.require_version("Rsvg", "2.0")
from gi.repository import Rsvg

W, H = 1920, 1080
icons = Path(__file__).resolve().parents[2] / "assets/icons/quack/in-app"


def clamp(v, lo=0.0, hi=1.0):
    return min(hi, max(lo, v))


def ramp(t, a, b):
    u = clamp((t - a) / (b - a))
    return u**3 * (10 + u * (6 * u - 15))


def surface(w=W, h=H):
    return cr.ImageSurface(cr.FORMAT_ARGB32, w, h)


def artwork(name, w, h):
    svg = Rsvg.Handle.new_from_file(str(icons / name))
    rect = Rsvg.Rectangle()
    rect.x = rect.y = 0
    rect.width = w
    rect.height = h
    s = surface(w, h)
    svg.render_document(cr.Context(s), rect)
    return s


duck = artwork("welcome.svg", 768, 768)
logo = artwork("wordmark.svg", 3072, 768)


@lru_cache(None)
def rgb(code):
    return tuple(int(code[i : i + 2], 16) / 255 for i in [0, 2, 4])


def ink(c, col, a=1):
    c.set_source_rgba(*rgb(col), clamp(a))


def grad(c, x, y, u, v, col, col2):
    g = cr.LinearGradient(x, y, u, v)
    g.add_color_stop_rgb(0, *rgb(col))
    g.add_color_stop_rgb(1, *rgb(col2))
    c.set_source(g)


def glow(c, x, y, r, col, a):
    g = cr.RadialGradient(x, y, 0, x, y, r)
    for pos, f in [(0, 1), (0.24, 0.62), (0.56, 0.19), (1, 0)]:
        g.add_color_stop_rgba(pos, *rgb(col), a * f)
    c.set_source(g)
    c.rectangle(x - r, y - r, 2 * r, 2 * r)
    c.fill()


def disk(c, x, y, r, col, a=1):
    c.arc(x, y, r, 0, tau)
    ink(c, col, a)
    c.fill()


def line(c, x, y, u, v, col, width, opacity=1):
    c.move_to(x, y)
    c.line_to(u, v)
    c.set_line_width(width)
    ink(c, col, opacity)
    c.stroke()


def ring(c, x, y, w, h, col, a, lw):
    c.save()
    c.translate(x, y)
    c.scale(w, h)
    c.arc(0, 0, 1, 0, tau)
    c.restore()
    ink(c, col, a)
    c.set_line_width(lw)
    c.stroke()


def rounded(c, x, y, w, h, r):
    c.new_sub_path()
    for i, (u, v) in enumerate(
        [(x + w - r, y + r), (x + w - r, y + h - r), (x + r, y + h - r), (x + r, y + r)]
    ):
        c.arc(u, v, r, (i - 1) * pi / 2, i * pi / 2)
    c.close_path()


def label(c, x, y, text, size, col, a=1, anchor=0.5, font="Inter Display SemiBold"):
    c.select_font_face(font)
    c.set_font_size(size)
    width = c.text_extents(text).x_advance
    c.move_to(x - width * anchor, y)
    ink(c, col, a)
    c.show_text(text)
    return width


def star(c, x, y, r, col, op):
    c.save()
    c.translate(x, y)
    c.scale(0.8, 1)
    c.move_to(r, 0)
    for _ in range(4):
        c.curve_to(0.27 * r, 0.08 * r, 0.08 * r, 0.27 * r, 0, r)
        c.rotate(pi / 2)
    ink(c, col, op)
    c.fill()
    c.restore()


def lily(c, x, y, r, angle, col):
    c.save()
    c.translate(x, y)
    c.rotate(angle)
    c.move_to(-0.12 * r, 0)
    c.arc(0, 0, r, 0.345, tau - 0.345)
    c.close_path()
    grad(c, -r, 0, r, 0, *col)
    c.fill_preserve()
    c.set_line_width(2)
    ink(c, "99FCE5", 0.19)
    c.stroke()
    for i in range(6):
        a = 0.72 + i * 0.95
        line(
            c,
            -r * 0.1,
            0,
            r * 0.91 * cos(a),
            r * 0.91 * sin(a),
            "08264A",
            max(0.8, 0.014 * r),
            0.15,
        )
    for u, v, s in [(-0.45, -0.29, 0.078), (-0.32, -0.4, 0.03), (-0.52, 0.38, 0.04)]:
        disk(c, u * r, v * r, s * r, "092A50", 0.32)
        disk(c, (u - 0.01) * r, (v - 0.014) * r, s * r, "B6F9FE", 0.55)
        disk(c, (u - 0.03) * r, (v - 0.036) * r, 0.47 * s * r, "EEFFFF", 0.9)
    c.restore()


def flower(c, x, y, r, tilt, t):
    c.save()
    c.translate(x, y)
    c.rotate(tilt)
    glow(c, 0, -r * 0.32, r, "FA639A", 0.25)
    for k in [-2, 2, -1, 1, 0]:
        c.save()
        c.rotate(k * (0.60 + 0.054 * sin(t * 1.72)))
        h = r * (1 - 0.085 * abs(k))
        c.move_to(0, 0)
        c.curve_to(-h * 0.42, -h * 0.13, -h * 0.35, -h * 0.68, 0, -h)
        c.curve_to(h * 0.38, -h * 0.61, h * 0.4, -h * 0.19, 0, 0)
        grad(c, 0, 0, 0, -h, "CF427F", ["FFE4DA", "FFBDD1", "FF839F"][abs(k)])
        c.fill_preserve()
        ink(c, "FFF4DA", 0.65)
        c.set_line_width(1.7)
        c.stroke()
        c.restore()
    c.restore()


def dragon(c, x, y, size, angle, t):
    c.save()
    c.translate(x, y)
    c.rotate(angle)
    c.scale(size, size)
    wing = sin(t * tau * 5)
    line(c, 0, 0, -75, 0, "43D6D1", 7)
    for i in range(5):
        disk(c, -18 - i * 12, 0, 2.4, "ADFFF4")
    for s in [-1, 1]:
        for pair in [-1, 1]:
            c.save()
            c.rotate(s * (pi / 2 + 0.38 * pair + 0.26 * wing))
            c.scale(0.95 + 0.05 * wing, 0.93 + 0.07 * wing)
            c.move_to(5, 0)
            c.curve_to(30, -7, 77, -23, 76, -2)
            c.curve_to(76, 19, 30, 7, 5, 0)
            grad(c, 4, 0, 73, -3, "60A9C6", "D6FFFD")
            c.fill()
            line(c, 8, 0, 65, -1, "DAFFFF", 1.7, 0.74)
            c.restore()
    disk(c, 0, 0, 11, "60F3D0")
    disk(c, 19, 0, 9, "86FFF8")
    for s in [-1, 1]:
        disk(c, 22, 6 * s, 3, "114455")
    c.restore()


def backdrop():
    s = surface()
    c = cr.Context(s)
    grad(c, 360, 0, 1350, H, "143B54", "101831")
    c.paint()
    for x, y, r, col, a in [
        (1340, -200, 1090, "4254A0", 0.72),
        (-100, 850, 1020, "0AA69A", 0.42),
        (2020, 630, 1030, "0A899F", 0.64),
        (840, 1100, 1160, "091028", 0.75),
    ]:
        glow(c, x, y, r, col, a)
    return s


bg = backdrop()
rng = random.Random(44)
flies = [
    (rng.uniform(-20, 1940), rng.uniform(-10, 1100), rng.random() * tau, rng.uniform(1, 5.6))
    for _ in range(112)
]
pads = [
    (28, 153, 167, 2.7, 0),
    (262, 38, 151, -0.6, 1),
    (520, -42, 170, 0.15, 0),
    (450, 18, 109, 1.26, 2),
    (79, 56, 180, 0.52, 3),
    (660, 23, 66, -0.54, 1),
    (762, 11, 45, 1.14, 2),
    (838, 46, 16, 2, 3),
    (43, 341, 25, -0.3, 2),
    (105, 298, 11, 2, 1),
]
leaves = [("195876", "204168"), ("24889A", "276893"), ("338BB4", "63BDC1"), ("67CBBB", "2FA5AE")]


def pool(c, t, full):
    c.set_line_cap(cr.LINE_CAP_ROUND)
    c.set_source_surface(bg)
    c.paint()
    if full:
        for i in range(5):
            u = (t * 0.117 + i / 5) % 1
            ring(c, 946, 497, 335 + u * 880, 95 + u * 462, "87F0F6", 0.18 * sin(pi * u), 2.2)
    for j in [0, 1]:
        k = 1 - 2 * j
        for i, (x, y, r, a, col) in enumerate(pads):
            if not full and x > 330:
                continue
            u = j * W + k * (x + 10 * sin(t * 0.71 + i * 2.4))
            v = j * H + k * (y + 8 * cos(t * 0.62 + i * 2.4))
            lily(c, u, v, r, a + j * pi + 0.12 * sin(t * 0.58 + i), leaves[col])
        if full:
            flower(
                c,
                j * W + k * (313 + 8 * cos(t)),
                j * H + k * (161 + 6 * sin(t * 0.81)) + 70,
                151,
                0.093 * sin(t * 1.83 + j),
                t,
            )
    for i, (x, y, ph, r) in enumerate(flies):
        if not full and 95 < x < 1825 and 62 < y < 928:
            continue
        x += 52 * sin(t * 0.55 + ph) + 17 * sin(t * 1.64 + ph)
        y += 43 * cos(t * 0.73 + ph) + 12 * sin(t * 1.95 + ph)
        a = 0.54 + 0.43 * sin(ph + t * 2.64)
        col = ["9FFFF2", "FFDB65", "FEACAD", "FFE699"][i % 4]
        if r > 3.9:
            glow(c, x, y, r * 9, col, 0.54 * a)
        if i % 7 == 0:
            star(c, x, y, r * 2.74, col, a)
        else:
            disk(c, x, y, r * 0.79, col, a)
    if full:
        dragon(
            c,
            1440 + 238 * sin(t * 0.92),
            146 + 49 * cos(1.38 * t),
            1.13,
            -0.41 + 0.38 * sin(t * 1.52),
            t,
        )
        dragon(
            c,
            197 + 102 * sin(t * 0.72),
            811 + 127 * cos(1.2 * t),
            0.78,
            -1.23 + 0.72 * sin(t),
            t + 0.4,
        )


def mascot(c, x, y, size, angle, t, sing=0):
    c.save()
    c.translate(x, y)
    c.rotate(angle)
    c.scale(size / 512, size / 512)
    c.translate(-256, -256)
    # The bill pivots about its hinge. The eyelids follow a separate blink clock.
    for bill in (False, True):
        c.save()
        c.move_to(0, 193)
        c.line_to(170, 215)
        c.line_to(170, 267)
        c.line_to(0, 336)
        c.close_path()
        if not bill:
            c.rectangle(0, 0, 512, 512)
            c.set_fill_rule(cr.FILL_RULE_EVEN_ODD)
        if bill:
            c.translate(164, 243)
            c.rotate(-0.16 * sing)
            c.translate(-164, -243)
        c.clip()
        c.scale(2 / 3, 2 / 3)
        c.set_source_surface(duck)
        c.paint()
        c.restore()
    blink = ramp(abs((t + 1.52) % 3.5 - 1.75), 0.008, 0.114)
    disk(c, 219.5, 167.5, 35, "F1E67C")
    c.save()
    c.translate(219.5, 167.5)
    c.scale(1, 0.12 + 0.88 * blink)
    disk(c, 0, 0, 30, "162336")
    disk(c, -9, -11, 8, "FFFFFF", blink)
    disk(c, 10, 9, 3.8, "FFEBC5", blink)
    c.restore()
    glow(c, 254, 214, 44, "F47F65", 0.86)
    for i in range(3):
        line(c, 233 + 14 * i, 220, 239 + 14 * i, 211, "FFB494", 4, 0.94)
    c.restore()


def splash(c, t, x, y):
    if not 0 < t < 1.6:
        return
    for i in [0, 0.16, 0.32]:
        u = clamp((t - i) / 1.22)
        ring(
            c,
            x,
            y,
            18 + 216 * u,
            10 + 53 * u,
            "9FFFF7",
            0.96 * (1 - u) * ramp(u, 0, 0.1),
            5 - 4 * u,
        )
    for i in range(13):
        u = clamp(t / (0.42 + 0.04 * (i % 5)))
        disk(
            c,
            x + u * (240 * cos(i * 2.4)),
            y - 650 * u * (1 - u) * (1 + 0.43 * sin(i)),
            3 + 7 * (1 - u),
            "BFFFFA",
            1 - u * u,
        )


def title(c, t, ending=False, typeset=label, footer=("github.com/QuackEditor/Quack", 32)):
    a = t - 114 if ending else t
    settle = ramp(a, -0.42, 0.84) if ending else ramp(a, 0, 1.53)
    x = 522 + (1 - settle) * (552 if ending else 924)
    y = (418 if ending else 469) + 7 * sin(t * pi * 2) - abs(sin(settle * 2 * pi)) * 155
    if not ending:
        splash(c, a - 0.76, 985, 594)
        splash(c, a - 1.42, 522, 595)
    else:
        splash(c, a - 0.66, 522, 549)
    sing = max(0, sin(4 * pi * a)) ** 0.44
    mascot(
        c,
        x,
        y,
        305 + (1 - settle) * 52,
        0.18 * sin(2 * tau * settle) + 0.046 * sin(t * tau),
        t,
        sing,
    )
    for i, (l, r) in enumerate([(770, 1399), (1399, 1993), (1993, 2540), (2540, 3072)]):
        # The four letters land in order, following the duck.
        dt = a - (0.49 if ending else 1.21) - i * 0.13
        if dt < 0:
            continue
        u = ramp(dt, 0, 0.46)
        s = 0.389 * (0.58 + 0.42 * u + 0.085 * sin(pi * u))
        mid = (l + r) / 2
        xx = 960 + (mid - 1536) * 0.389
        yy = (
            (410 if ending else 466)
            + (1 - u) * 178
            - 71 * sin(pi * u)
            + 7 * sin(t * tau - 0.52 * i)
        )
        c.save()
        c.translate(xx, yy)
        c.scale(s, s)
        c.translate(-mid, -384)
        c.rectangle(l, 0, r - l, 768)
        c.clip()
        c.set_source_surface(logo)
        c.paint_with_alpha(ramp(dt, 0, 0.24))
        c.restore()
    for i in range(6):
        u = (a * 1.12 - 0.13 * i) % 1
        star(
            c,
            x - 153 - i % 2 * 37 + (i % 3) * 78,
            y - 50 - 208 * u,
            (13 + i % 3 * 3) * sin(pi * u),
            "FFDF62",
            sin(pi * u),
        )
    op = ramp(a, 1 if ending else 1.91, 1.58 if ending else 2.38)
    typeset(
        c,
        960,
        (650 if ending else 725) + 22 * (1 - op),
        "Free and open source" if ending else "A tiny, lightning-fast code editor.",
        57,
        "F2FCFF",
        op,
    )
    if ending:
        typeset(c, 960, 757, "quackeditor.com", 69, "FFDE68", ramp(a, 1.52, 2.1))
        typeset(
            c,
            960,
            854,
            *footer,
            "A0E9EC",
            ramp(a, 2.04, 2.55),
            font="Fira Code Medium",
        )
