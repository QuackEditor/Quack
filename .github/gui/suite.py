"""Run the same sequence against a native package or the diagnostic build."""
import argparse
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


def wait_for(predicate, description):
    for _ in range(100):
        if predicate():
            return
        time.sleep(.1)
    raise AssertionError(description)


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
        self.frames.append(small.quantize(colors=128))
        self.times.append(time.monotonic())
        return frame

    def snapshot(self, driver, name, delay=.5, *, expect=None, reason=""):
        # Under QEMU, take one frame per checkpoint and retry only if
        # the previous screen is still visible. Keep the last frame on failure.
        emulated = os.getenv("QE_EMULATED")
        if emulated:
            time.sleep(delay)
        else:
            until = time.monotonic() + delay
            while time.monotonic() < until:
                self.frame(driver)
                time.sleep(.12)
        frame = self.frame(driver)
        if emulated and expect:
            deadline = time.monotonic() + 10
            while not expect(frame) and time.monotonic() < deadline:
                time.sleep(.1)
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


def test(driver, exe, root, rec, log):
    project = root / "qe-fixture"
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
    os.environ.update(QE_SCALE="1", XDG_STATE_HOME=str(root / "state"),
                      XDG_CONFIG_HOME=str(root / "config"))
    x11 = driver is X11 and os.getenv("QE_X11_TESTS")
    mac = sys.platform == "darwin"
    # At QE_SCALE=1 the Mac sidebar has its own search row below the tabs.
    offset = 36 if mac else 0
    tree = (30, 46+offset, 190, 103+offset)
    if x11:
        picture = project / "sample.png"
        picture.write_bytes(Path("qe.png").read_bytes())
        register_opener(root)
    for phase in ("first", "restart"):
        d = driver(exe, project, log)
        try:
            d.ready()
            w, h = d.w, d.h
            code = (295, 45, w-110, h-90)
            line = (310, 45, w-110, 82)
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
                            visible_text(frame, (310, 50, 700, 390), 1500))

                if x11:
                    wait_for(lambda: source_visible(d.capture()), "tree click did not reveal source text")
                opened = screen(d, "02-open")
                require(source_visible(opened), "tree click did not reveal source text")
                if x11:
                    d.key("ctrl+a")
                    d.key("ctrl+c")
                    clip = ["xclip", "-selection", "clipboard"]

                    def copied():
                        data = sp.run(clip + ["-o"], capture_output=True, timeout=15)
                        return data.returncode == 0 and data.stdout == body.encode()

                    wait_for(copied, "clipboard copy did not match the document")
                    d.key("ctrl+Home")
                    sp.run(clip + ["-i"], input=marker[:5].encode(), check=True,
                           stdout=sp.DEVNULL, stderr=sp.DEVNULL, timeout=8)
                    time.sleep(.25)
                    d.key("ctrl+v")
                    d.type(marker[5:])
                else:
                    d.type(marker)
                typed = screen(d, "03-typed", expect=lambda f: changed(opened, f, line),
                               reason="no visible typing")
                d.key("ctrl+s")
                saved = (marker + body).encode()
                wait_for(lambda: original.read_bytes() == saved, "saved file mismatch")
                # Only compare the reopened view with a frame taken after
                # all the keystrokes reached disk, even under emulation.
                saved_frame = screen(d, "03-save-result")
                if x11:
                    print("Verified X11 clipboard copy and paste", flush=True)
                d.key("ctrl+w")
                screen(d, "04-close", expect=lambda f: changed(f, typed, code, 1500),
                       reason="tab did not close")
                d.click(91, 60+offset)
                reopened = screen(d, "05-reopen", expect=lambda f: not changed(saved_frame, f, line, 160),
                                  reason="reopened text differs")
                # Editing pins the preview. Undo it before switching tabs.
                d.type("x")
                d.key("ctrl+z")
                d.click(91, 87+offset)
                beta = screen(d, "06-second-tab", expect=lambda f: changed(f, reopened, code, 1500),
                              reason="second tab did not open")
                if mac:
                    d.click(314, 21)  # tab under the transparent title bar
                else:
                    d.key("ctrl+Tab")
                first = screen(d, "07-switch-tab", reason="tab switch failed",
                               expect=lambda f: changed(beta, f, code, 1500) and
                               not changed(f, reopened, code, 500))
                d.click(w-45, h*2//3)
                scrolled = screen(d, "08-minimap", .85, expect=lambda f: changed(first, f, code, 1500),
                                  reason="minimap did not scroll")
                if mac:
                    d.click(91, 60)  # sidebar search field
                else:
                    d.key("ctrl+shift+f")
                d.type("searchtoken")

                def has_result(frame):
                    return (changed(scrolled, frame, (8, 47+offset, 244, 145+offset)) and
                            visible_text(frame, (10, 78+offset, 228, 108+offset), 200))

                # Emulated guests can still show "Searching…" after a second.
                if x11:
                    wait_for(lambda: has_result(d.capture()), "no project results")
                require(has_result(screen(d, "09-search", 1.2)), "no project results")
                d.key("Return")
                hit = screen(d, "10-result", expect=lambda f: changed(scrolled, f, code, 1500),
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
                # Enumerating system fonts may take several seconds on a cold VM.
                wait_for(lambda: changed(editor, rec.frame(d), code, 5000),
                         "settings did not appear")
                screen(d, "12-settings")
                d.click(w//2 - min(w-48,810)//8, 204)
                settings = root / "config/qe/settings.json"
                wait_for(lambda: settings.is_file() and
                         json.loads(settings.read_text())["Theme"] == "Monokai",
                         "theme was not persisted")
                screen(d, "12-selected")
                d.key("Escape")
                theme = screen(d, "13-monokai", reason="theme did not render",
                               expect=lambda f: f.getpixel((w-145,h//2)) != hit.getpixel((w-145,h//2)))
                # First column at QE_SCALE=1 for the fixture's three-digit gutter.
                d.click(314, 58)
                d.type(draft)
                edited = screen(d, "14-unsaved", 1 if os.getenv("QE_EMULATED") else .5,
                                expect=lambda f: changed(f, theme, line),
                                reason="no draft visible before exit")
            else:
                screen(d, "15-restored", 1, expect=lambda f: not changed(edited, f, line, 160),
                       reason="draft changed after restart")
                require(renamed.read_bytes() == other, "draft wrote to disk before save")
                d.key("ctrl+s")
                wait_for(lambda: renamed.read_bytes() == draft.encode()+other, "draft did not survive restart")
                screen(d, "16-saved")
                if x11:
                    d.click(91, 112)
                    screen(d, "17-binary")
                    d.click(w - 36, 55)
                    wait_for(lambda: (root / "opened").exists() and
                             (root / "opened").read_text() == str(picture), "external PNG handler")
                    print("Verified xdg-open and the PNG handler", flush=True)
            if driver is Mac and phase == "first":
                d.click(23, 21)  # close with the native red button and restore the draft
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
        with tempfile.TemporaryDirectory() as tmp, (args.output/"qe.log").open("w") as log:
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
