"""Private X display only. All positions are in Quack logical pixels."""

import math
import os
import subprocess as sp
import time

from PIL import ImageGrab

assert os.environ["DISPLAY"] == os.getenv("LILY_DISPLAY", ":182")
wait = time.sleep


def x(*args):
    sp.run(["xdotool", *map(str, args)], check=True)


def move(a, b):
    x("mousemove", round(2 * a), round(2 * b))


def click(a, b, button=1):
    move(a, b)
    x("click", button)


def double(a, b):
    move(a, b)
    x("click", "--repeat", 2, "--delay", 70, 1)


def key(*args):
    x("key", *args)


def snap(name, delay=0.35):
    wait(delay)
    frame = ImageGrab.grab(xdisplay=os.environ["DISPLAY"])
    assert frame.size == (3072, 1632)
    frame.save(f"shots/{name}.png", compress_level=1)


def typein(name, text):
    for i, char in enumerate(text, 1):
        x("type", "--delay", 12, char)
        snap(f"{name}{i}", 0.09)


def drag(name, a, b, end, frames):
    move(a, b)
    wait(0.2)
    x("mousedown", 1)
    wait(0.1)
    for i in range(frames + 1):
        u = 0.5 - 0.5 * math.cos(math.pi * i / frames)
        move(a + (end[0] - a) * u, b + (end[1] - b) * u)
        snap(f"{name}{i}", 0.062)
    x("mouseup", 1)
    snap(name + "End")
