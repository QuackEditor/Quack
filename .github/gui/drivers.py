"""Platform drivers for a disposable QuEdit project. Coordinates are window-relative."""
import ctypes as c
import os
import struct
import subprocess as sp
import sys
import time
from pathlib import Path

from PIL import Image, ImageGrab


class Blocked(RuntimeError):
    """The host cannot provide desktop input or capture."""


class Process:
    def __init__(self, exe, project, log):
        self.log = log
        self.project = project
        self.proc = sp.Popen([str(exe), "-trace", str(project)], stderr=log,
                             stdout=sp.PIPE, stdin=sp.PIPE, text=True)
        self.start = time.monotonic()

    def check(self):
        if self.proc.poll() is not None:
            raise RuntimeError(f"QuEdit exited unexpectedly ({self.proc.returncode})")

    def wait(self):
        if self.proc.wait(timeout=15):
            raise RuntimeError("QuEdit failed during shutdown")

    def stop(self):
        if self.proc.poll() is None:
            self.proc.kill()
            self.proc.wait()


class X11(Process):
    def command(self, *args):
        return sp.check_output(["xdotool", *map(str, args)], text=True, timeout=8)

    def ready(self):
        for _ in range(150):
            self.check()
            try:
                win = self.command("search", "--onlyvisible", "--name", "^qe-fixture$").splitlines()[0]
                self.command("windowfocus", "--sync", win)
                geo = self.command("getwindowgeometry", "--shell", win)
                values = dict(line.split("=") for line in geo.splitlines())
                x, y, self.w, self.h = (int(values[k]) for k in ("X", "Y", "WIDTH", "HEIGHT"))
                self.bounds = (x, y, x + self.w, y + self.h)
                return
            except (sp.CalledProcessError, IndexError):
                time.sleep(.1)
        raise RuntimeError("No visible QuEdit window")

    def click(self, x, y):
        self.command("mousemove", self.bounds[0] + x, self.bounds[1] + y,
                     "sleep", ".05", "click", "1")

    def key(self, key):
        self.command("key", "--clearmodifiers", key)

    def type(self, text):
        self.command("type", "--delay", "18", text)

    def capture(self):
        if Image.core.HAVE_XCB:
            return ImageGrab.grab(self.bounds, xdisplay=os.environ["DISPLAY"]).convert("RGB")
        # pkgsrc Pillow lacks XCB. xwd stores the 24-bit Xvfb root in a
        # padded ZPixmap, following its header and XWDColor records.
        raw = sp.check_output(["xwd", "-silent", "-root"], timeout=15)
        header = struct.unpack_from(">25I", raw)
        if header[1:4] != (7, 2, 24) or header[7] != 0 or header[11] not in (24, 32):
            raise RuntimeError(f"Unexpected Xvfb pixel format: {header}")
        start = header[0] + 12 * header[19]
        mode = "BGR" if header[11] == 24 else "BGRX"
        return Image.frombytes("RGB", header[4:6], raw[start:], "raw", mode, header[12]).crop(self.bounds)


class Windows(Process):
    def ready(self):
        from ctypes import wintypes as w
        u = self.user = c.windll.user32
        u.SetProcessDPIAware()
        u.FindWindowW.restype = w.HWND
        for _ in range(150):
            self.check()
            handle = u.FindWindowW(None, self.project.name)
            pid = w.DWORD()
            if handle:
                u.GetWindowThreadProcessId(handle, c.byref(pid))
                if pid.value == self.proc.pid and u.IsWindowVisible(handle):
                    self.handle = handle
                    for _ in range(10):
                        u.SetForegroundWindow(handle)
                        time.sleep(.15)
                        if u.GetForegroundWindow() == handle:
                            break
                    self.foreground()
                    rect, origin = w.RECT(), w.POINT()
                    u.GetClientRect(handle, c.byref(rect))
                    u.ClientToScreen(handle, c.byref(origin))
                    x, y = origin.x, origin.y
                    self.w, self.h = rect.right, rect.bottom
                    self.bounds = (x, y, x + self.w, y + self.h)
                    return
            time.sleep(.1)
        raise RuntimeError("No visible QuEdit window")

    def foreground(self):
        if self.user.GetForegroundWindow() != self.handle:
            raise Blocked("QuEdit does not own the foreground window")

    def send(self, sequence):
        # Windows must queue the complete chord before Ctrl+Q closes QuEdit.
        # Otherwise a modifier release could reach the next foreground window.
        from ctypes import wintypes as w

        class Mouse(c.Structure):
            _fields_ = [("x", w.LONG), ("y", w.LONG), ("data", w.DWORD),
                        ("flags", w.DWORD), ("time", w.DWORD), ("extra", c.c_size_t)]

        class Keyboard(c.Structure):
            _fields_ = [("vk", w.WORD), ("scan", w.WORD), ("flags", w.DWORD),
                        ("time", w.DWORD), ("extra", c.c_size_t)]

        class Data(c.Union):
            _fields_ = [("mouse", Mouse), ("keyboard", Keyboard)]

        class Input(c.Structure):
            _fields_ = [("kind", w.DWORD), ("data", Data)]

        events = (Input * len(sequence))()
        for i, (vk, flags) in enumerate(sequence):
            if vk:
                events[i] = Input(1, Data(keyboard=Keyboard(vk, 0, flags)))
            else:
                events[i] = Input(0, Data(mouse=Mouse(0, 0, 0, flags)))
        self.foreground()
        if self.user.SendInput(len(events), events, c.sizeof(Input)) != len(events):
            raise Blocked("SendInput rejected an event")
        time.sleep(.04)

    def click(self, x, y):
        self.foreground()
        self.user.SetCursorPos(self.bounds[0] + x, self.bounds[1] + y)
        time.sleep(.08)
        self.send([(0, 2), (0, 4)])

    def key(self, key):
        codes = {"ctrl": 17, "shift": 16, "Tab": 9, "F2": 113, "comma": 188,
                 "Escape": 27, "Return": 13}
        keys = [codes[k] if k in codes else ord(k.upper()) for k in key.split("+")]
        self.send([(vk, 0) for vk in keys] + [(vk, 2) for vk in reversed(keys)])

    def type(self, text):
        for letter in text:
            self.key(letter)

    def capture(self):
        self.foreground()
        return ImageGrab.grab(self.bounds).convert("RGB")


class Internal(Process):
    # A separate build with the qediag tag. The distributable has no control port.
    def command(self, cmd):
        self.check()
        self.proc.stdin.write(cmd + "\n")
        self.proc.stdin.flush()
        result = self.proc.stdout.readline().strip()
        if not result.startswith("ok "):
            raise RuntimeError("diagnostic failed: " + result)
        return result.split()[1:]

    def ready(self):
        self.w, self.h = map(int, self.command("ready"))

    def click(self, x, y):
        self.command(f"click {x} {y}")

    def key(self, key):
        self.command("key " + key)

    def type(self, text):
        self.command("type " + text)

    def capture(self):
        self.command("capture")
        with Image.open(self.project.parent / "frame.png") as frame:
            return frame.convert("RGB")


class Mac(Process):
    def ready(self):
        self.helper = sp.Popen([str(Path("mac-input").resolve()), str(self.proc.pid)],
                               stdin=sp.PIPE, stdout=sp.PIPE, text=True)
        status = self.reply().split()
        if len(status) != 4 or status[0] != "ready":
            raise RuntimeError("No visible macOS window")
        self.window, self.w, self.h = map(int, status[1:])

    def reply(self):
        self.check()
        response = self.helper.stdout.readline().strip()
        if response.startswith("blocked"):
            raise Blocked(response)
        return response

    def send(self, command):
        self.helper.stdin.write(command + "\n")
        self.helper.stdin.flush()
        if self.reply() != "ok":
            raise RuntimeError("macOS input helper failed")

    def click(self, x, y):
        self.send(f"click {x} {y}")

    def key(self, key):
        self.send("key " + key)

    def type(self, text):
        self.send("type " + text)

    def capture(self):
        path = self.project.parent / "window.png"
        if sp.call(["screencapture", "-x", "-o", "-l", str(self.window), str(path)]):
            raise Blocked("macOS could not record the QuEdit window")
        with Image.open(path) as frame:
            return frame.convert("RGB")

    def stop(self):
        if hasattr(self, "helper"):
            self.helper.stdin.close()
            self.helper.wait(timeout=5)
        super().stop()
