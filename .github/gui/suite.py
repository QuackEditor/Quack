"""Run the same sequence against a native package or the diagnostic build."""
import argparse
import json
import os
import secrets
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
    # The fixture always starts with the dark default theme. Reject a blank
    # or unpainted region even if its background changed between frames.
    return sum(image.crop(region).convert("L").histogram()[100:]) >= minimum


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

    def snapshot(self, driver, name, delay=.5):
        until = time.monotonic() + delay
        while time.monotonic() < until:
            self.frame(driver)
            time.sleep(.12)
        frame = self.frame(driver)
        frame.save(self.output / (name + ".png"))
        self.checks.append(name)
        print(name, flush=True)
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
    for phase in ("first", "restart"):
        d = driver(exe, project, log)
        try:
            d.ready()
            w, h = d.w, d.h
            code = (295, 45, w-110, h-90)
            line = (310, 45, w-110, 82)
            screen = rec.snapshot
            if phase == "first":
                start = screen(d, "01-launch", 1)
                require(w >= 700 and h >= 410, "display too small")
                require(visible_text(start, (30, 46, 190, 103), 160), "tree text is missing")
                d.click(91, 60)
                opened = screen(d, "02-open")
                require(changed(start, opened, code, 1500) and
                        visible_text(opened, (310, 50, 700, 390), 1500),
                        "tree click did not reveal source text")
                d.type(marker)
                typed = screen(d, "03-typed")
                require(changed(opened, typed, line), "no visible typing")
                d.key("ctrl+s")
                saved = (marker + body).encode()
                screen(d, "03-save-result")
                wait_for(lambda: original.read_bytes() == saved, "saved file mismatch")
                d.key("ctrl+w")
                closed = screen(d, "04-close")
                require(changed(closed, typed, code, 1500), "tab did not close")
                d.click(91, 60)
                reopened = screen(d, "05-reopen")
                require(not changed(typed, reopened, line, 160), "reopened text differs")
                # Editing pins the preview. Undo it before switching tabs.
                d.type("x")
                d.key("ctrl+z")
                d.click(91, 87)
                beta = screen(d, "06-second-tab")
                require(changed(beta, reopened, code, 1500), "second tab did not open")
                d.key("ctrl+Tab")
                first = screen(d, "07-switch-tab")
                require(changed(beta, first, code, 1500) and
                        not changed(first, reopened, code, 500), "tab switch failed")
                d.click(w-45, h*2//3)
                scrolled = screen(d, "08-minimap", .85)
                require(changed(first, scrolled, code, 1500), "minimap did not scroll")
                d.key("ctrl+shift+f")
                d.type("searchtoken")
                results = screen(d, "09-search", 1.2)
                require(changed(scrolled, results, (8, 47, 244, 145)) and
                        visible_text(results, (10, 78, 228, 108), 200), "no project results")
                d.key("Return")
                hit = screen(d, "10-result")
                require(changed(scrolled, hit, code, 1500), "search result did not open")
                d.key("Escape")
                d.key("F2")
                d.type("gamma")
                d.key("Return")
                wait_for(lambda: renamed.exists(), "search did not select beta.go or rename failed")
                require(not second.exists() and renamed.read_bytes() == other, "rename lost data")
                editor = screen(d, "11-rename")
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
                theme = screen(d, "13-monokai")
                require(theme.getpixel((w-145,h//2)) != hit.getpixel((w-145,h//2)), "theme did not render")
                # First column at QE_SCALE=1 for the fixture's three-digit gutter.
                d.click(314, 58)
                d.type(draft)
                edited = screen(d, "14-unsaved")
                require(changed(edited, theme, line), "no draft visible before exit")
            else:
                restored = screen(d, "15-restored", 1)
                require(renamed.read_bytes() == other, "draft wrote to disk before save")
                require(not changed(edited, restored, line, 160), "draft changed after restart")
                d.key("ctrl+s")
                wait_for(lambda: renamed.read_bytes() == draft.encode()+other, "draft did not survive restart")
                screen(d, "16-saved")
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
