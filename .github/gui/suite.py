"""Run the same sequence against a native package or the diagnostic build."""
import argparse
import base64
import json
import os
import secrets
import subprocess as sp
import sys
import tempfile
import time
import traceback
from pathlib import Path

from PIL import Image, ImageChops
from drivers import Blocked, Internal, Mac, Windows, X11


def require(condition, reason):
    if not condition:
        raise AssertionError(reason)


def changed(a, b, region, minimum=150):
    diff = ImageChops.difference(a.crop(region), b.crop(region)).convert("L")
    return sum(diff.histogram()[24:]) >= minimum


def visible_text(image, region, minimum):
    # Xvfb can show a black and white stipple until the first GL swap.
    # Require midtones as well as bright text on the fixture's dark theme.
    levels = image.crop(region).convert("L").histogram()
    return sum(levels[100:]) >= minimum and sum(levels[1:255]) >= minimum


# At scale 1, the tab bar and breadcrumbs sit above the first source row.
# Keep the focus clicks and pixel checks on the same row on every platform.
FIRST_LINE_Y = 87


def first_line(left, right):
    return left, FIRST_LINE_Y - 13, right, FIRST_LINE_Y + 13


def draft_visible(frame, prefix, source):
    # Under QEMU the session can be checkpointed while X11 still shows
    # only part of the edit. Wait for the final "e" of "package example"
    # at its new position (10 px per column in the scale-1 BSD fixture).
    if not os.getenv("QUACK_EMULATED"):
        return True
    columns = len(prefix) + len(source.splitlines()[0])
    right = text_left(frame.width) + columns * 10
    return visible_text(frame, first_line(right-6, right+4), 8)


def wait_for(predicate, description, *, retry_errors=()):
    for attempt in range(100):
        try:
            if predicate():
                return
        except retry_errors:
            if attempt == 99:
                raise
        time.sleep(.1)
    raise AssertionError(description)


def wait_for_save(path, expected, description):
    # Windows can deny a read while the editor replaces the file.
    transient = (PermissionError,) if sys.platform == "win32" else ()
    wait_for(lambda: path.read_bytes() == expected, description, retry_errors=transient)


class Recording:
    def __init__(self, output):
        self.output = output
        self.frames = []
        self.times = []
        self.checks = []

    def frame(self, driver):
        driver.check()
        frame = driver.capture()
        if frame.size != (driver.w, driver.h):
            frame = frame.resize((driver.w, driver.h))
        small = frame.copy()
        small.thumbnail((900, 600))
        # Editor and welcome captures can have different aspect ratios.
        canvas = Image.new("RGB", (900, 600))
        canvas.paste(small, ((900-small.width)//2, (600-small.height)//2))
        self.frames.append(canvas.quantize(colors=128))
        self.times.append(time.monotonic())
        return frame

    def snapshot(self, driver, name, delay=.5, *, expect=None, reason="", retry=False):
        # Under QEMU, take one frame per checkpoint and retry only if
        # the previous screen is still visible. Keep the last frame on failure.
        emulated = os.getenv("QUACK_EMULATED")
        if emulated:
            time.sleep(delay)
        else:
            until = time.monotonic() + delay
            while time.monotonic() < until:
                self.frame(driver)
                time.sleep(.12)
        frame = self.frame(driver)
        if (emulated or retry) and expect:
            deadline = time.monotonic() + 10
            while not expect(frame) and time.monotonic() < deadline:
                time.sleep(.1)
                # A delayed X11 move can leave the crop at the drag midpoint.
                # Retrying the same screen coordinates would miss the window.
                if isinstance(driver, X11):
                    driver.geometry()
                frame = self.frame(driver)
        frame.save(self.output / (name + ".png"), compress_level=1 if emulated else 6)
        self.checks.append(name)
        print(name, flush=True)
        if expect:
            require(expect(frame), reason)
        return frame

    def finish(self):
        if len(self.frames) < 2:
            return False
        path = self.output / "recording.gif"
        durations = [max(80, min(1500, round(1000 * (b-a))))
                     for a, b in zip(self.times, self.times[1:])] + [800]
        self.frames[0].save(path, save_all=True, append_images=self.frames[1:],
                            duration=durations, loop=0, optimize=False)
        with Image.open(path) as gif:
            gif.seek(gif.n_frames - 1)
            gif.load()
            return gif.n_frames >= 10


def register_opener(root):
    # Exercise the real xdg-open with an isolated PNG handler.
    (root / "config").mkdir(exist_ok=True)
    data = root / "data"
    apps = data / "applications"
    apps.mkdir(parents=True)
    os.environ["XDG_DATA_HOME"] = str(data)
    handler = root / "viewer"
    handler.write_text('#!/bin/sh\nprintf "%s" "$1" > "' + str(root / "opened") + '"\n')
    handler.chmod(0o700)
    (apps / "viewer.desktop").write_text(
        "[Desktop Entry]\nType=Application\nName=Test viewer\n"
        f"Exec={handler} %f\nMimeType=image/png;\n")
    sp.check_call(["xdg-mime", "default", "viewer.desktop", "image/png"])


def checkpointed(path, name, marker):
    if not path.is_file():
        return False
    state = json.loads(path.read_text(encoding="utf-8"))
    return any(marker.encode() in base64.b64decode(edit.get("Add") or "")
               for tab in state["Tabs"] or [] if tab["Name"] == name
               for edit in tab.get("Edits") or [])


def welcome_visible(frame):
    # Check the filled Open folder button and the recent project list.
    # The pond itself may be animated, static or unavailable.
    w, h = frame.size
    x, y = w//2 - min(768, w-48)*35//100, h//2
    return (visible_text(frame, (x-60, y+34, x+60, y+58), 1900) and
            visible_text(frame, (w//2, y-74, w//2+240, y+20), 250))


def sidebar_width(w):
    # The default share and limits from cmd/quack/ui.go at QUACK_SCALE=1.
    return min(max(150, round(w*.27)), max(150, w-300))


def divider(frame):
    # The sidebar's width on screen. Its last column is a lighter line,
    # and nothing else is drawn on this row below the fixture's files.
    row = frame.crop((0, 400, frame.width, 401))
    diff = ImageChops.difference(row, Image.new("RGB", row.size, row.getpixel((0, 0))))
    line = diff.convert("L").point(lambda n: 255 if n >= 12 else 0).getbbox()
    require(line is not None, "no sidebar divider on screen")
    return line[0] + 1


def text_left(w):
    # First column for the fixture's three-digit gutter.
    return sidebar_width(w) + 54


def focus_mac_draft(d, rec, left):
    # The original process can be frontmost before the editor accepts
    # input again. Retry only the click, never the edit. The caret spans
    # the row above and below the glyphs even when the status bar is hidden.
    y = FIRST_LINE_Y
    for _ in range(3):
        d.focus()
        d.click(left+3, y)
        for _ in range(6):
            frame = rec.frame(d)
            strip = frame.crop((left-2, y-10, left+6, y+10)).convert("L")
            if any(strip.crop((x, 0, x+1, strip.height)).getextrema()[0] >= 100
                   for x in range(strip.width)):
                return
            time.sleep(.1)
    frame.save(rec.output / "14l-missing-caret.png")
    raise AssertionError("no first-column caret after returning from the second Mac window")


def test_mac_focus(d, rec, name, peer=None):
    # Keep the caret on the first line for both keyboard and mouse activation.
    point = (text_left(d.w), FIRST_LINE_Y)
    d.click(*point)
    time.sleep(.4)
    baseline = None
    counts = [0, 0, 0]
    worst = [None, None, None]
    peaks = [-1, -1, -1]
    for phase, frame in d.refocus(peer, *point):
        if baseline is None:
            require(phase == 0 and visible_text(frame, (0, 0, *frame.size), 300),
                    "missing initial editor frame")
            baseline = frame
            baseline.save(rec.output / f"{name}-focused.png")
        # Ignore the native traffic lights and the outer two-point window rim.
        diff = ImageChops.difference(baseline, frame).convert("L")
        diff.paste(0, (0, 0, 44, 21))
        diff = diff.crop((1, 1, frame.width-1, frame.height-1))
        score = sum(diff.histogram()[10:])
        counts[phase] += 1
        if score > peaks[phase]:
            peaks[phase], worst[phase] = score, frame
    for phase, label in ((1, "unfocus"), (2, "refocus")):
        require(counts[phase] >= 3, f"{name} missing frames on {label}")
        key = f"{name}-{label}"
        worst[phase].save(rec.output / (key + ".png"))
        rec.checks.append(key)
        print(f"{key}: {counts[phase]} frames, peak {peaks[phase]} changed pixels", flush=True)
    require(max(peaks[1:]) < 600, f"{name} flash on focus loss/return: {peaks[1:]}")


def record_mac_drag(d, rec, edge, region):
    # Compare stationary text and a control anchored to the moving
    # edge (the duck on the right, file status on the bottom).
    area = tuple(n//2 for n in region)
    baseline = worst = None
    peak = count = 0
    sizes = set()
    for moving, sample in d.record(f"resize {edge} start"):
        crop = sample.crop(area)
        # The display around the isolated window is black. Ignore
        # the faint ringing just outside the half-size image.
        w, h = sample.size
        strip = (0, h//2, w, h//2+1) if edge == "right" else (w//2, 0, w//2+1, h)
        bounds = sample.crop(strip).convert("L").point(lambda x: 255 if x >= 18 else 0).getbbox()
        require(bounds is not None, f"blank frame during {edge} drag")
        if edge == "right":
            w = bounds[2]
        else:
            h = bounds[3]
        control = sample.crop((w-45, 3, w-3, 18) if edge == "right" else (6, h-12, 112, h-2))
        if not moving:
            baseline, anchor = crop, control
            continue
        require(baseline is not None, "missing pre-drag frame")
        sizes.add((w, h))
        count += 1
        score = sum(sum(ImageChops.difference(a, b).convert("L").histogram()[12:])
                    for a, b in ((baseline, crop), (anchor, control)))
        if worst is None or score > peak:
            worst, peak = sample, score
    require(worst is not None and visible_text(baseline, (0, 0, *baseline.size), 300),
            f"missing frames or source text during {edge} drag")
    name = f"02-moving-{edge}"
    worst.save(rec.output / (name + ".png"))
    rec.checks.append(name)
    print(f"Moving {edge}: {count} frames, {len(sizes)} sizes, peak {peak} changed pixels", flush=True)
    require(len(sizes) >= 3, f"missing intermediate sizes during {edge} drag: {sizes}")
    return peak


def drag_mac_divider(d, rec, target, *, minimum=False):
    # A hosted runner can lose the entire drag or stop at its midpoint.
    # Measure again before each attempt. Drag past the minimum to clamp it.
    end = target - 10 if minimum else target
    tolerance = 0 if minimum else 1
    for attempt in range(3):
        at = divider(rec.frame(d))
        if abs(at - target) <= tolerance:
            return
        d.drag(at, 400, end - at, 0)
        until = time.monotonic() + 3
        while time.monotonic() < until:
            at = divider(rec.frame(d))
            if abs(at - target) <= tolerance:
                return
            time.sleep(.1)
        print(f"Divider drag {attempt+1} stopped at {at}, wanted {target}", flush=True)


def test_mac_redraw(d, rec, opened):
    test_mac_focus(d, rec, "02")
    # The sidebar keeps its share of the window. Hold it at its minimum
    # width so that the text stays in place while the window shrinks.
    side = divider(opened)

    drag_mac_divider(d, rec, 150, minimum=True)
    opened = rec.snapshot(d, "02-narrow-sidebar", .5, expect=lambda f: divider(f) == 150,
                          reason="dragging the divider did not narrow the sidebar")
    region = (200, 100, 520, 340)
    before = d.bounds
    stretched = []

    def at_size(width, height):
        d.geometry()
        return d.bounds[:2] == before[:2] and (d.w, d.h) == (width, height)

    for edge, dx, dy in (("right", 80, 0), ("bottom", 0, 80)):
        try:
            if record_mac_drag(d, rec, edge, region) >= 75:
                stretched.append(edge)
            wait_for(lambda: at_size(opened.width-dx, opened.height-dy),
                     f"dragging the {edge} edge did not resize the window by 80 points")
            frame = rec.snapshot(d, "02-resize-" + edge, .3)
            if changed(opened, frame, region, 300):
                stretched.append(frame.size)
        finally:
            d.send(f"resize {edge} end")
        wait_for(lambda: at_size(*opened.size), f"resize did not restore {before}")
    require(not stretched, f"distorted during resize at {stretched}")
    drag_mac_divider(d, rec, side)


def test_duck(d, rec, edited, line, session, recent, other_project):
    screen = rec.snapshot
    duck = (d.w-25 if isinstance(d, Mac) else 25, 21)
    before = d.bounds

    def wait_for_size(window, size, description, welcome=False):
        # Launching a second process can resize the Dock on macOS. Match
        # either measured work area, before launch or with the new app open.
        sizes = {size}
        if welcome and isinstance(window, Mac):
            sizes.add(window.welcome_size())
            print("Measured welcome sizes", sizes, "observed", window.w, window.h, flush=True)

        def resized():
            window.geometry()
            return (window.w, window.h) in sizes

        try:
            wait_for(resized, description)
        except AssertionError as error:
            raise AssertionError(f"{description}: expected {sizes}, got {(window.w, window.h)}") from error

    def same_draft(frame):
        return not changed(edited, frame, line, 160)

    d.click(*duck)
    screen(d, "14a-duck-click", expect=same_draft, reason="left-click left the editor")
    d.geometry()
    require(d.bounds == before and not d.children(), "left-click changed windows")
    d.drag(*duck, 24, 12)

    def moved():
        d.geometry()
        return d.bounds[0] >= before[0]+12 and d.bounds[1] >= before[1]+6

    wait_for(moved, "duck drag did not move the editor window")
    screen(d, "14b-duck-drag", retry=True, expect=same_draft, reason="drag left the editor")
    require((d.w, d.h) == edited.size, "duck drag resized the editor")
    require(not d.children(), "drag opened another window")

    # The context menu opens towards the center on either title bar.
    menu_x = d.w-127 if isinstance(d, Mac) else 127
    menu = (menu_x-90, 48, menu_x+90, 108)

    def choose(row, name):
        d.click(*duck, button=3)
        screen(d, name, .2, retry=True,
               expect=lambda f: changed(edited, f, menu, 500) and visible_text(f, menu, 250),
               reason="right-click did not show the duck menu")
        d.click(menu_x, 63 + 30*row)

    # A directory at the checkpoint path forces replacement to fail even
    # when the BSD guest runs as root. The draft must remain in the editor.
    backup = session.with_suffix(".bak")
    session.rename(backup)
    session.mkdir()
    try:
        choose(0, "14c-duck-menu")
        notice = (d.w//2, d.h-92, d.w-15, d.h-10)
        screen(d, "14d-duck-write-error", retry=True,
               expect=lambda f: same_draft(f) and changed(edited, f, notice, 400),
               reason="session write failure did not leave the editor open with a warning")
    finally:
        session.rmdir()
        backup.rename(session)

    welcome_size = d.welcome_size()
    # The move check can succeed halfway through the drag. Read the final
    # native position before switching so reopening must restore it exactly.
    d.geometry()
    project_bounds = d.bounds
    choose(0, "14e-switch-project")
    # Keep querying the original native window handle through both transitions.
    wait_for_size(d, welcome_size, "Switch project did not resize the editor window", welcome=True)
    # The initial editor was centered before the drag. On macOS account
    # for the Dock changing the usable area since the first launch.
    origin = (d.welcome_geometry()[:2] if isinstance(d, Mac) else
              tuple(before[i] + (edited.size[i] - welcome_size[i])//2 for i in range(2)))
    require(d.bounds[:2] == origin, f"welcome position {d.bounds[:2]} differs from {origin}")
    screen(d, "14f-duck-welcome", retry=True, expect=welcome_visible,
           reason="Switch project did not return to welcome")
    require(not d.children(), "Switch project left another Quack process running")
    require(session.with_name("lock").stat().st_size <= 1, "project still advertises an open window")
    # Reopen the first Recent row immediately in the same window.
    d.click(d.w//2+75, d.h//2-45)
    wait_for_size(d, edited.size, "reopening the project lost its saved size")
    require(d.bounds == project_bounds, f"reopened bounds {d.bounds} differ from {project_bounds}")
    screen(d, "14g-duck-reopened", retry=True, expect=same_draft,
           reason="the same window could not reopen the project with its draft")

    for shortcut in (False, True):
        welcome_size = d.welcome_size()
        if shortcut:
            d.click(*duck, button=2)
        else:
            choose(1, "14h-open-new-window")
        child = type(d)(d.project, parent=d)
        try:
            child.ready()
            wait_for_size(child, welcome_size, "second welcome opened at the wrong size", welcome=True)
            screen(child, "14k-middle-welcome" if shortcut else "14i-new-welcome",
                   retry=True, expect=welcome_visible, reason="second welcome screen missing")
            if not shortcut:
                # Select a different project and verify which folder was opened.
                welcome_width = child.w
                child.click(child.w//2+75, child.h//2+3)
                wait_for(lambda: Path(json.loads(recent.read_text(encoding="utf-8"))[0]) == other_project,
                         "second window did not open the other project")
                child.geometry()
                screen(child, "14j-second-project", retry=True,
                       expect=lambda f: not welcome_visible(f) and visible_text(f, (30, 45, 205, 132), 100),
                       reason="second project tree did not appear")
                if isinstance(d, Mac):
                    # The window grows from the welcome size after the project
                    # opens. Its final frame decides what the clicks can reach.
                    def grown():
                        child.geometry()
                        return child.w > welcome_width

                    wait_for(grown, "second project kept the welcome size")
                    # Leave the child's left edge and the parent's first row
                    # exposed so both clicks reach the intended editor.
                    child.drag(child.w-25, 21, -min(110, child.bounds[0]), 110)
                    child.geometry()
                    d.focus()
                    d.geometry()
                    require(child.bounds[0]+15 < d.bounds[0] and child.bounds[1] > d.bounds[1]+FIRST_LINE_Y,
                            f"overlapping click targets: {child.bounds} and {d.bounds}")
                    test_mac_focus(d, rec, "14j", child)
                    child.focus()
            child.key("ctrl+q")
            child.wait()
        finally:
            child.stop()
        d.focus()
        d.geometry()
    restored = screen(d, "14l-original-project", retry=True, expect=same_draft,
                      reason="opening another window lost the original project or its draft")
    if isinstance(d, Mac):
        red, green, blue = restored.getpixel((23, 21))
        require(red > green+70 and red > blue+70,
                "native close button moved out of the tab row after refocusing")


def test(driver, exe, root, rec, log):
    project = root / "quack-fixture"
    project.mkdir()
    original = project / "alpha.go"
    second = project / "beta.go"
    renamed = project / "gamma.go"
    body = "package example\n\n" + "".join(
        f"func line{i}() int {{ return {i} }}\n" for i in range(800))
    original.write_bytes(body.encode())
    other = b"package example\n\nconst searchtoken = 42\n"
    second.write_bytes(other)
    marker = "saved" + secrets.token_hex(4)
    draft = "draft" + secrets.token_hex(4)
    crash = "crash" + secrets.token_hex(4)
    os.environ.update(QUACK_SCALE="1", XDG_STATE_HOME=str(root / "state"),
                      XDG_CONFIG_HOME=str(root / "config"))
    x11 = driver is X11 and os.getenv("QUACK_X11_TESTS")
    recent = root / "state/quack/recent.json"
    other_project = root / "quack-other"
    if driver is not Internal:
        other_project.mkdir()
        (other_project / "another-file.txt").write_text("another project")
        recent.parent.mkdir(parents=True)
        recent.write_text(json.dumps([str(other_project)]), encoding="utf-8")
    mac = sys.platform == "darwin"
    # At QUACK_SCALE=1 the Mac sidebar has its own search row below the tabs.
    offset = 36 if mac else 0
    tree = (30, 46+offset, 190, 103+offset)
    if x11:
        picture = project / "sample.png"
        picture.write_bytes(Path("assets/icons/quack/linux/quack.png").read_bytes())
        register_opener(root)
    for phase in ("first", "restart", "recover"):
        d = driver(project, exe=exe, log=log)
        try:
            d.ready()
            w, h = d.w, d.h
            left = text_left(w)
            code = (left-19, 45, w-110, h-90)
            line = first_line(left-4, w-110)
            screen = rec.snapshot
            # A mapped X11 window can precede the first GL swap on either launch.
            if driver is X11:
                wait_for(lambda: visible_text(d.capture(), tree, 160),
                         "tree text is missing after launch")
            if phase == "first":
                start = screen(d, "01-launch", 1)
                require(w >= 700 and h >= 410, "display too small")
                require(visible_text(start, tree, 160), "tree text is missing")
                if mac:
                    require(visible_text(start, (w-46, 5, w-5, 37), 100), "missing duck after settings")
                d.click(91, 60+offset)

                def source_visible(frame):
                    return (changed(start, frame, code, 1500) and
                            visible_text(frame, (left-4, 50, left+386, 390), 1500))

                if x11:
                    wait_for(lambda: source_visible(d.capture()), "tree click did not reveal source text")
                # File loading can finish before the first source frame is painted.
                opened = screen(d, "02-open", expect=source_visible, retry=True,
                                reason="tree click did not reveal source text")
                if driver is Mac:
                    test_mac_redraw(d, rec, opened)
                    screen(d, "02-restored-sidebar", .5, retry=True,
                           expect=lambda f: not changed(opened, f, code, 500),
                           reason="dragging the divider back did not restore the sidebar")
                if x11:
                    d.key("ctrl+a")
                    d.key("ctrl+c")
                    clip = ["xclip", "-selection", "clipboard"]

                    def clipboard_matches(expected):
                        data = sp.run(clip + ["-o"], capture_output=True, timeout=15)
                        return data.returncode == 0 and data.stdout == expected.encode()

                    wait_for(lambda: clipboard_matches(body), "clipboard copy did not match the document")
                    prefix = marker[:5]
                    sp.run(clip + ["-i"], input=prefix.encode(), check=True,
                           stdout=sp.DEVNULL, stderr=sp.DEVNULL, timeout=8)
                    # xclip serves the selection in a background process. Under
                    # emulation, wait for both sides of the transfer before typing.
                    wait_for(lambda: clipboard_matches(prefix), "xclip did not take ownership of the clipboard")
                    d.key("ctrl+Home")
                    wait_for(lambda: not changed(opened, d.capture(), code, 500),
                             "selection did not clear before paste")
                    d.key("ctrl+v")
                    wait_for(lambda: any(checkpointed(path, original.name, prefix)
                                         for path in recent.parent.glob("*/session.json")),
                             "Quack did not checkpoint the pasted text")
                    d.type(marker[len(prefix):])
                else:
                    d.type(marker)
                typed = screen(d, "03-typed", expect=lambda f: changed(opened, f, line), retry=True,
                               reason="no visible typing")
                d.key("ctrl+s")
                saved = (marker + body).encode()
                wait_for_save(original, saved, "saved file mismatch")
                # Only compare the reopened view with a frame taken after
                # all the keystrokes reached disk, even under emulation.
                saved_frame = screen(d, "03-save-result")
                if x11:
                    print("Verified X11 clipboard copy and paste", flush=True)
                d.key("ctrl+w")
                screen(d, "04-close", expect=lambda f: changed(f, typed, code, 1500), retry=mac,
                       reason="tab did not close")
                d.click(91, 60+offset)
                reopened = screen(d, "05-reopen", expect=lambda f: not changed(saved_frame, f, line, 160), retry=mac,
                                  reason="reopened text differs")
                # Editing pins the preview. Undo it before switching tabs.
                d.type("x")
                d.key("ctrl+z")
                d.click(91, 87+offset)
                beta = screen(d, "06-second-tab", expect=lambda f: changed(f, reopened, code, 1500), retry=mac,
                              reason="second tab did not open")
                if mac:
                    d.click(left, 21)  # tab under the transparent title bar
                else:
                    d.key("ctrl+Tab")
                first = screen(d, "07-switch-tab", reason="tab switch failed", retry=mac,
                               expect=lambda f: changed(beta, f, code, 1500) and
                               not changed(f, reopened, code, 500))
                # A narrow window has no room for the minimap and shows a
                # scrollbar at its edge. Clicking either one jumps there.
                d.click(w-45 if w-sidebar_width(w) >= 736 else w-7, h*2//3)
                scrolled = screen(d, "08-minimap", .85, expect=lambda f: changed(first, f, code, 1500), retry=mac,
                                  reason="minimap or scrollbar did not scroll")
                if mac:
                    d.click(91, 60)  # sidebar search field
                else:
                    d.key("ctrl+shift+f")
                d.type("searchtoken")

                # The tree stays until results arrive, with its first row
                # selected. A match is on the second, below its file's name.
                def has_result(frame):
                    return (max(frame.getpixel((0, 116+offset))) >= 150 and
                            visible_text(frame, (10, 78+offset, 228, 128+offset), 300))

                # Slow runners and emulated guests can still be searching after a second.
                screen(d, "09-search", 1.2, expect=has_result, retry=True, reason="no project results")
                d.key("Return")
                hit = screen(d, "10-result", expect=lambda f: changed(scrolled, f, code, 1500), retry=mac,
                             reason="search result did not open")
                d.key("Escape")
                d.key("F2")
                d.type("gamma")
                d.key("Return")
                wait_for(lambda: renamed.exists(), "search did not select beta.go or rename failed")
                require(not second.exists() and renamed.read_bytes() == other, "rename lost data")
                editor = screen(d, "11-rename")
                if mac:
                    d.click(w-70, 21)  # settings gear to the left of the duck
                else:
                    d.key("ctrl+comma")
                d.settings_window(True)
                screen(d, "12-settings", expect=lambda f: changed(editor, f, code, 5000),
                       retry=True, reason="settings did not appear")
                d.type("monokai")
                screen(d, "12-filtered")
                d.key("Return")  # focus the matching theme
                d.key("Return")  # apply it
                settings = root / "config/quack/settings.json"
                wait_for(lambda: settings.is_file() and
                         json.loads(settings.read_text())["Theme"] == "Monokai",
                         "theme was not persisted")
                screen(d, "12-selected")
                d.key("ctrl+comma")
                d.settings_window(False)
                require((d.w,d.h) == (w,h), "settings resized the editor")
                theme = screen(d, "13-monokai", reason="theme did not render", retry=mac,
                               expect=lambda f: f.getpixel((w-145,h//2)) != hit.getpixel((w-145,h//2)))
                d.click(left, FIRST_LINE_Y)
                d.type(draft)
                edited = screen(d, "14-unsaved", 1 if os.getenv("QUACK_EMULATED") else .5,
                                expect=lambda f: changed(f, theme, line) and
                                draft_visible(f, draft, other),
                                retry=mac,
                                reason="no draft visible before exit")
                session, = recent.parent.glob("*/session.json")
                if driver is not Internal:
                    wait_for(lambda: checkpointed(session, renamed.name, draft),
                             "draft was not checkpointed before switching projects")
                    test_duck(d, rec, edited, line, session, recent, other_project)
                    require(renamed.read_bytes() == other, "changing projects saved the draft to disk")
                    # Quit with a new edit that the earlier project switch
                    # could not have stored.
                    if isinstance(d, Mac):
                        focus_mac_draft(d, rec, left)
                    else:
                        d.click(left, FIRST_LINE_Y)
                    d.type("z")
                    draft = "z" + draft
                    edited = screen(d, "14m-before-close", 0, retry=True,
                                    expect=lambda f: changed(edited, f, line),
                                    reason="no new edit before clean shutdown")
            elif phase == "restart":
                screen(d, "15-restored", 1, expect=lambda f: not changed(edited, f, line, 160), retry=mac,
                       reason="draft changed after restart")
                require(renamed.read_bytes() == other, "draft wrote to disk before save")
                d.key("ctrl+s")
                wait_for_save(renamed, draft.encode()+other, "draft did not survive restart")
                screen(d, "16-saved")
                # Kill only after a fresh automatic checkpoint. No clean
                # shutdown path can supply the bytes checked on restart.
                d.click(left, FIRST_LINE_Y)
                d.type(crash)
                wait_for(lambda: checkpointed(session, renamed.name, crash),
                         "the running editor did not checkpoint the new edit")
                unsaved = screen(d, "17-before-kill",
                                 expect=lambda f: draft_visible(f, crash + draft, other),
                                 reason="incomplete draft before forced stop")
                d.proc.kill()
                require(d.proc.wait(timeout=15) != 0, "expected a forced stop")
                continue
            else:
                screen(d, "18-recovered", 1, expect=lambda f: not changed(unsaved, f, line, 160), retry=mac,
                       reason="checkpointed draft changed after a forced stop")
                require(renamed.read_bytes() == draft.encode()+other, "checkpoint overwrote the source")
                d.key("ctrl+s")
                wait_for_save(renamed, (crash+draft).encode()+other,
                              "recovered draft bytes differ")
                screen(d, "19-recovery-saved")
                if x11:
                    d.click(91, 112)
                    screen(d, "20-binary")
                    d.click(w - 36, 55)
                    wait_for(lambda: (root / "opened").exists() and
                             (root / "opened").read_text() == str(picture), "external PNG handler")
                    print("Verified xdg-open and the PNG handler", flush=True)
            if driver is Mac and phase == "first":
                d.click(23, 21)  # close with the native red button and restore the draft
            elif driver is X11 and phase == "first":
                d.proc.terminate()  # SIGTERM should flush the last edit during shutdown.
            else:
                d.key("ctrl+q")
            d.wait()
        finally:
            d.stop()
    require(original.read_bytes() == saved, "original edit changed")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("exe", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--internal", action="store_true")
    args = parser.parse_args()
    args.output.mkdir(parents=True, exist_ok=True)
    rec = Recording(args.output)
    driver = Internal if args.internal else {"win32": Windows, "darwin": Mac}.get(sys.platform, X11)
    status, reason = "failed", ""
    try:
        with tempfile.TemporaryDirectory() as tmp, (args.output/"quack.log").open("w") as log:
            test(driver, args.exe.resolve(), Path(tmp).resolve(), rec, log)
        status = "partial" if args.internal else "passed"
    except Exception as e:
        traceback.print_exc()
        reason = str(e)
        if isinstance(e, Blocked) and not args.internal:
            status = "blocked"
    playable = rec.finish()
    if not playable and status in ("passed", "partial"):
        status, reason = "failed", "recording was missing or incomplete"
    report = dict(status=status, reason=reason, driver=driver.__name__,
                  captures=rec.checks, playable=playable)
    (args.output/"result.json").write_text(json.dumps(report, indent=2))
    print(report)
    return {"passed": 0, "partial": 0, "blocked": 2, "failed": 1}[status]


if __name__ == "__main__":
    sys.exit(main())
