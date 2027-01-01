"""Platform drivers for a disposable Quack project. Coordinates are window-relative."""
import ctypes as c
import os
import signal
import struct
import subprocess as sp
import sys
import time
from pathlib import Path

from PIL import Image, ImageGrab


class Blocked(RuntimeError):
    """The host cannot provide desktop input or capture."""


class Process:
    def __init__(self, project, *, exe=None, log=None, parent=None):
        self.project = project
        self.parent = parent
        self.title = "Quack" if parent else project.name
        if parent:
            # Only attach to a welcome window launched by our fixture.
            # Emulated guests can need far longer to start a process.
            for _ in range(600 if os.getenv("QUACK_EMULATED") else 150):
                parent.check()
                children = parent.children()
                if children:
                    self.pid, = children
                    return
                time.sleep(.1)
            raise RuntimeError("Quack did not start a second window process")
        self.proc = sp.Popen([str(exe), "-trace", str(project)], stderr=log,
                             stdout=sp.PIPE, stdin=sp.PIPE, text=True)
        self.pid = self.proc.pid

    def children(self):
        # NetBSD matches argv[0], which includes the install directory.
        result = sp.run(["pgrep", "-P", str(self.pid), "-x", "(.*/)?(quack|Quack)"],
                        text=True, stdout=sp.PIPE, timeout=5)
        if result.returncode not in (0, 1):
            result.check_returncode()
        return list(map(int, result.stdout.split()))

    def check(self):
        if self.parent:
            self.parent.check()
            if self.pid not in self.parent.children():
                raise RuntimeError("Second Quack window exited unexpectedly")
        elif self.proc.poll() is not None:
            raise RuntimeError(f"Quack exited unexpectedly ({self.proc.returncode})")

    def wait(self):
        if self.parent:
            for _ in range(150):
                if self.pid not in self.parent.children():
                    return
                time.sleep(.1)
            raise RuntimeError("Second Quack window did not close")
        if self.proc.wait(timeout=15):
            raise RuntimeError("Quack failed during shutdown")

    def stop(self):
        if self.parent:
            if self.pid in self.parent.children():
                os.kill(self.pid, signal.SIGTERM)
                self.wait()
        elif self.proc.poll() is None:
            self.proc.kill()
            self.proc.wait()

    def settings_window(self, opened):
        # The modal belongs to the same process. Match both PID and title.
        previous = self.title
        if opened:
            self.title = "Quack Settings"
        try:
            self.ready()
        finally:
            self.title = previous

    def set_bounds(self, x, y, w, h):
        self.w, self.h = w, h
        self.bounds = (x, y, x + w, y + h)

    def welcome_size(self):
        return min(860, self.w), min(620, self.h)


class X11(Process):
    def command(self, *args):
        return sp.check_output(["xdotool", *map(str, args)], text=True, timeout=8)

    def ready(self):
        for _ in range(150):
            self.check()
            try:
                self.window = self.command("search", "--onlyvisible", "--all", "--pid", self.pid,
                                           "--name", f"^{self.title}$").splitlines()[0]
                self.focus()
                self.geometry()
                return
            except (sp.CalledProcessError, IndexError):
                time.sleep(.1)
        raise RuntimeError("No visible Quack window")

    def focus(self):
        self.command("windowfocus", "--sync", self.window)
        # SDL drops a click it handles within 10 ms of the focus change. A slow
        # guest can handle both at once, however far apart they were sent.
        time.sleep(3 if os.getenv("QUACK_EMULATED") else .3)

    def geometry(self):
        geo = self.command("getwindowgeometry", "--shell", self.window)
        values = dict(line.split("=") for line in geo.splitlines())
        self.set_bounds(*(int(values[k]) for k in ("X", "Y", "WIDTH", "HEIGHT")))

    def click(self, x, y, button=1):
        self.command("mousemove", self.bounds[0] + x, self.bounds[1] + y,
                     "sleep", ".05", "click", button)

    def drag(self, x, y, dx, dy):
        x, y = self.bounds[0] + x, self.bounds[1] + y
        self.command("mousemove", x, y, "sleep", ".08", "mousedown", 1,
                     "sleep", ".08", "mousemove", x+dx//2, y+dy//2,
                     "sleep", ".12", "mousemove", x+dx, y+dy, "sleep", ".15", "mouseup", 1)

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
    def children(self):
        from ctypes import wintypes as w

        class Entry(c.Structure):
            _fields_ = [("size", w.DWORD), ("usage", w.DWORD), ("pid", w.DWORD),
                        ("heap", c.c_size_t), ("module", w.DWORD), ("threads", w.DWORD),
                        ("parent", w.DWORD), ("priority", w.LONG), ("flags", w.DWORD),
                        ("exe", w.WCHAR * 260)]

        kernel = c.windll.kernel32
        kernel.CreateToolhelp32Snapshot.restype = w.HANDLE
        snapshot = w.HANDLE(kernel.CreateToolhelp32Snapshot(2, 0))  # TH32CS_SNAPPROCESS
        if snapshot.value == w.HANDLE(-1).value:
            raise c.WinError()
        try:
            children = []
            entry = Entry(c.sizeof(Entry))
            if not kernel.Process32FirstW(snapshot, c.byref(entry)):
                raise c.WinError()
            while True:
                if entry.parent == self.pid and entry.exe.lower() == "quack.exe":
                    children.append(entry.pid)
                if not kernel.Process32NextW(snapshot, c.byref(entry)):
                    return children
        finally:
            kernel.CloseHandle(snapshot)

    def ready(self):
        from ctypes import wintypes as w
        u = self.user = c.windll.user32
        u.SetProcessDPIAware()
        u.FindWindowW.restype = w.HWND
        u.GetForegroundWindow.restype = w.HWND
        u.GetWindowThreadProcessId.argtypes = [w.HWND, c.POINTER(w.DWORD)]
        u.IsWindowVisible.argtypes = u.SetForegroundWindow.argtypes = [w.HWND]
        u.GetClientRect.argtypes = [w.HWND, c.POINTER(w.RECT)]
        u.ClientToScreen.argtypes = [w.HWND, c.POINTER(w.POINT)]
        for _ in range(150):
            self.check()
            handle = u.FindWindowW(None, self.title)
            pid = w.DWORD()
            if handle:
                u.GetWindowThreadProcessId(handle, c.byref(pid))
                if pid.value == self.pid and u.IsWindowVisible(handle):
                    self.handle = handle
                    self.focus()
                    self.geometry()
                    return
            time.sleep(.1)
        raise RuntimeError("No visible Quack window")

    def focus(self):
        for _ in range(10):
            if self.user.GetForegroundWindow() == self.handle:
                return
            self.user.SetForegroundWindow(self.handle)
            time.sleep(.15)
        self.foreground()

    def geometry(self):
        from ctypes import wintypes as w
        rect, origin = w.RECT(), w.POINT()
        if not (self.user.GetClientRect(self.handle, c.byref(rect)) and
                self.user.ClientToScreen(self.handle, c.byref(origin))):
            raise c.WinError()
        self.set_bounds(origin.x, origin.y, rect.right, rect.bottom)

    def foreground(self):
        if self.user.GetForegroundWindow() != self.handle:
            raise Blocked("Quack does not own the foreground window")

    def send(self, sequence):
        # Windows must queue the complete chord before Ctrl+Q closes Quack.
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

    def move(self, x, y):
        self.foreground()
        if not self.user.SetCursorPos(self.bounds[0] + x, self.bounds[1] + y):
            raise Blocked("Windows could not move the pointer")
        time.sleep(.08)

    def click(self, x, y, button=1):
        self.move(x, y)
        down, up = {1: (2, 4), 2: (32, 64), 3: (8, 16)}[button]
        self.send([(0, down), (0, up)])

    def drag(self, x, y, dx, dy):
        self.move(x, y)
        self.send([(0, 2)])
        try:
            self.move(x + dx//2, y + dy//2)
            self.move(x + dx, y + dy)
        finally:
            self.send([(0, 4)])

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
    # A separate build with the quackdiag tag. The distributable has no control port.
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
        self.samples = self.project.parent / "window.bgra"
        self.helper = sp.Popen([str(Path("mac-input").resolve()), str(self.pid), str(self.samples)],
                               stdin=sp.PIPE, stdout=sp.PIPE, text=True)
        status = self.reply().split()
        if len(status) != 6 or status[0] != "ready":
            raise RuntimeError("No visible macOS window")
        self.window = int(status[1])
        self.set_bounds(*map(int, status[2:]))

    def reply(self):
        response = self.helper.stdout.readline().strip()
        if response.startswith("blocked"):
            raise Blocked(response)
        return response

    def send(self, command):
        self.check()
        self.helper.stdin.write(command + "\n")
        self.helper.stdin.flush()
        reply = self.reply()
        if reply != "ok":
            raise RuntimeError(f"macOS input helper failed: {reply or 'no reply'}")

    def settings_window(self, opened):
        previous = self.window
        for _ in range(150):
            self.helper.stdin.write("front\n")
            self.helper.stdin.flush()
            target, *bounds = map(int, self.reply().split())
            if target != previous:
                self.window = target
                self.set_bounds(*bounds)
                return
            time.sleep(.1)
        raise RuntimeError("Settings window did not change")

    def focus(self):
        self.send("focus")

    def refocus(self, peer, column, row):
        command = f"refocus {column} {row}"
        if peer:
            x, y = peer.bounds[:2]
            command += f" {peer.pid} {x+15} {y+120}"
        return self.record(command)

    def record(self, command):
        self.send(command)
        size = self.w//2, self.h//2
        with self.samples.open("rb") as stream:
            while phase := stream.read(1):
                pixels = stream.read(size[0]*size[1]*4)
                yield phase[0], Image.frombytes("RGB", size, pixels, "raw", "BGRX")

    def geometry(self):
        self.helper.stdin.write("geometry\n")
        self.helper.stdin.flush()
        self.set_bounds(*map(int, self.reply().split()))

    def welcome_geometry(self):
        # On the single-display Mac runners the Dock can change the work
        # area after launch. Use the same current limits as welcomeBounds.
        self.helper.stdin.write("workarea\n")
        self.helper.stdin.flush()
        x, y, width, height = map(int, self.reply().split())
        w, h = min(1190, width*92//100), min(790, height*90//100)
        ww, wh = min(860, w), min(620, h)
        return x+(width-w)//2+(w-ww)//2, y+(height-h)//2+(h-wh)//2, ww, wh

    def welcome_size(self):
        return self.welcome_geometry()[2:]

    def click(self, x, y, button=1):
        self.send(f"click {x} {y} {button}")

    def drag(self, x, y, dx, dy):
        self.send(f"drag {x} {y} {dx} {dy}")

    def key(self, key):
        self.send("key " + key)

    def type(self, text):
        self.send("type " + text)

    def capture(self):
        path = self.project.parent / "window.png"
        if sp.call(["screencapture", "-x", "-o", "-l", str(self.window), str(path)]):
            raise Blocked("macOS could not record the Quack window")
        with Image.open(path) as frame:
            return frame.convert("RGB")

    def stop(self):
        if hasattr(self, "helper"):
            self.helper.stdin.close()
            self.helper.wait(timeout=5)
        super().stop()
