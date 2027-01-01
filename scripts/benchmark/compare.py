#!/usr/bin/env python3
"""Measure Linux keyboard-to-save latency in private Xvfb sessions.

Each output line describes one trial. See README.md in this directory.
"""
import ctypes
import gzip
import hashlib
import json
import os
import select
import struct
import subprocess as sp
import sys
import tempfile
import time
from pathlib import Path

def cmd(*args):
    return sp.run(args, stdout=sp.PIPE, stderr=sp.DEVNULL).stdout.decode().strip()


def x(*args):
    return cmd('xdotool', *args)


def shot(n):
    cmd('import', '-window', 'root', str(shots / (n + '.png')))


def keys(*args):
    x('key', '--delay', '10', *args)


# Read before HOME changes. The zed launcher would hand the file to a running window.
ZED_BIN = os.environ.setdefault('ZED_BIN', os.path.expanduser('~/.local/zed.app/libexec/zed-editor'))
CODIUM_BIN = os.environ.get('CODIUM_BIN', '/usr/share/codium/codium')
# Defaults except for network activity that could disturb a trial.
ZED = {'auto_update': False, 'telemetry': {'diagnostics': False, 'metrics': False},
       'session': {'trust_all_worktrees': True}}
HISTORY_EDITORS = ('quack', 'codium')
SAVE_CASES = {'save8k': 8 << 10, 'save8m': 8 << 20}
SPLIT = {'quack': ('ctrl+a', 'ctrl+shift+l'), 'subl': ('ctrl+a', 'ctrl+shift+l', 'Right'),
         'codium': ('ctrl+a', 'alt+shift+i'), 'zed': ('ctrl+a', 'alt+shift+i')}


def spawn(editor, home, path, timeline=False):
    log = open(home / 'log', 'wb')
    env = os.environ.copy()
    for key in ['HOME', 'XDG_CONFIG_HOME', 'XDG_STATE_HOME', 'XDG_CACHE_HOME', 'XDG_DATA_HOME']:
        env[key] = env[key].replace(str(S / 'home'), str(home))
    if editor in HISTORY_EDITORS:
        if editor == 'quack':
            profile = Path(env['XDG_CONFIG_HOME']) / 'quack'
            settings = {'TimelineSize': 16} if timeline else {'TimelineExclude': 'test.txt,test.csv'}
        else:
            profile = home / 'profile/User'
            settings = {'workbench.localHistory.enabled': timeline, 'workbench.localHistory.maxFileSize': 16384}
        profile.mkdir(parents=True, exist_ok=True)
        (profile / 'settings.json').write_text(json.dumps(settings))
    if editor == 'zed':
        cfg = Path(env['XDG_CONFIG_HOME']) / 'zed'
        cfg.mkdir(parents=True, exist_ok=True)
        (cfg / 'settings.json').write_text(json.dumps(ZED))
        # Zed ships this action without a default Linux shortcut.
        (cfg / 'keymap.json').write_text(json.dumps([{'context': 'Editor', 'bindings': {'alt-shift-i': 'editor::SplitSelectionIntoLines'}}]))
    return sp.Popen({
        'quack': [str(quack), '-trace'],
        'subl': ['subl', '--detached', '-n'],
        'codium': [CODIUM_BIN, '--user-data-dir', str(home / 'profile'), '--extensions-dir', str(home / 'extensions'), '--new-window'],
        'zed': [ZED_BIN],
    }[editor] + [str(path)], stdout=log, stderr=sp.STDOUT, env=env, start_new_session=True)


def launch(editor, home, path, timeline=False):
    p = spawn(editor, home, path, timeline)
    for _ in range(500):
        if p.poll() is not None:
            raise Exception((p.returncode, (home / 'log').read_text()[-500:]))
        root = int(cmd('xwininfo', '-root', '-int').split('Window id: ')[1].split()[0])
        found = x('search', '--onlyvisible', '--pid', str(p.pid)).splitlines() or x('search', '--onlyvisible', '--name', '.*').splitlines()
        for w in found:
            if int(w) == root:
                continue
            if 'WIDTH=' in (g := x('getwindowgeometry', '--shell', w)) and int(g.split('WIDTH=')[1].split()[0]) > 650:
                x('windowfocus', '--sync', w)
                x('windowsize', w, '1160', '720')
                x('windowmove', w, '42', '38')
                return (p, w)
        time.sleep(0.08)
    raise Exception(('no window', p.pid, cmd('xwininfo', '-root', '-tree')[:900]))


def editor_slow(p):
    return any(k in str(p.args[0]) for k in ('codium', 'zed'))


def stop(p, w):
    if p.poll() is None:
        x('windowfocus', w)
        keys('ctrl+q')
        try:
            p.wait(6 if editor_slow(p) else 2)
        except sp.TimeoutExpired:
            p.terminate()
            try:
                p.wait(1)
            except sp.TimeoutExpired:
                p.kill()
                p.wait()
    try:
        os.killpg(p.pid, 9)  # helpers in the trial's own process group
    except ProcessLookupError:
        pass
    time.sleep(0.5)


def swaps():
    v = dict(l.split() for l in open('/proc/vmstat'))
    return int(v['pswpin']), int(v['pswpout'])


# One-based lines, evenly spaced through the 1,048,576 lines of a 128 MiB file.
SPREAD = [(1 << 20) * k // 10 + 1 for k in range(10)]


def timer(file, keysToSend, timeout=18):
    lib = ctypes.CDLL(None)
    fd = lib.inotify_init()
    if lib.inotify_add_watch(fd, os.fsencode(file.parent), 0x08 | 0x80) < 0:
        os.close(fd)
        raise OSError('inotify watch failed')
    start = time.perf_counter()
    keysToSend() if callable(keysToSend) else keys(*keysToSend)
    try:
        while time.perf_counter() - start < timeout:
            if not select.select([fd], [], [], 0.3)[0]:
                continue
            data = os.read(fd, 65536)
            now = time.perf_counter()
            while data:
                _, mask, _, n = struct.unpack_from('iIII', data)
                if data[16:16 + n].split(b'\x00')[0] == os.fsencode(file.name):
                    return round((now - start) * 1000, 1)
                data = data[16 + n:]
    finally:
        os.close(fd)


def prepare(case, path):
    if case == 'spread':
        n = (128 << 20) // 128
        line = b'a' * 127 + b'\n'
        parts, last = [], 0
        for at in SPREAD:
            parts += [line * (at - 1 - last), b'x']
            last = at - 1
        src, result = line * n, b''.join(parts + [line * (n - last)])
        seq = 'spread'
    elif case.startswith('m') and case[1:].isdigit():
        n = int(case[1:])
        line = b'abc ' + b't' * 26 + b'!'
        src = (line + b'\n') * n
        result = (line + b'x\n') * n
        seq = None  # Split and append shortcuts depend on the editor.
    else:
        seq = ('x', 'ctrl+s')
        if case in SAVE_CASES:
            src = (b'a' * 127 + b'\n') * (SAVE_CASES[case] // 128)
        elif case == 'line':
            src = b'p' * (32 << 20)
        elif case == 'bom':
            src = b'\xef\xbb\xbfid,name\r\n1,Alice\r\n'
        elif case == 'hard' or case == 'meta':
            src = b'hello\nworld\n'
        elif case == 'mixed':
            src = b'one\r\ntwo\nthree\r\nfour\n'
        else:
            n = 128 if case == 'single' else 8
            src = (b'a' * (n - 1) + b'\n') * ((128 << 20) // n)
        result = src[:3] + b'x' + src[3:] if case == 'bom' else b'x' + src
    path.write_bytes(src)
    if case in ('meta', 'hard'):
        os.chmod(path, 489)
        os.setxattr(path, 'user.quack_test', b'preserved')
        if case == 'hard':
            os.link(path, path.parent / 'linked')
    return (seq, hashlib.sha256(result).hexdigest(), len(result))


def wait_ready(case):
    """Wait until the first character can be selected and copied."""
    expected = {'line': 'p', 'bom': 'i', 'hard': 'h', 'meta': 'h', 'mixed': 'o', 'conflict': 'o', 'languages': 'C'}.get(case, 'a')
    sp.run(['xclip', '-i', '-selection', 'clipboard'], input=b'-', stdout=sp.DEVNULL, stderr=sp.DEVNULL)
    for attempt in range(60):
        keys('ctrl+Home', 'shift+Right', 'ctrl+c', 'ctrl+Home')
        time.sleep(0.2)
        if cmd('timeout', '1', 'xclip', '-o', '-selection', 'clipboard') == expected:
            return True
        time.sleep(0.25)
    return False


def verify_history(editor, home, digest, timeline):
    # Check after shutdown so background writes have finished, outside the timer.
    if editor == 'quack':
        paths = list(home.glob('**/timeline/*/*/*.gz'))
        def read(path):
            return gzip.decompress(path.read_bytes())
    else:
        paths = list((home / 'profile/User/History').glob('*/*.txt'))
        read = Path.read_bytes
    if not timeline:
        return not paths
    return any(hashlib.sha256(read(path)).hexdigest() == digest for path in paths)


def case_run(editor, case, timeline):
    tag = editor + '-' + case + ('-timeline' if timeline else '')
    with tempfile.TemporaryDirectory(dir=fixtures) as tmp:
        h = Path(tmp)
        (h / 'fixture').mkdir()
        file = h / 'fixture' / ('test.csv' if case == 'bom' else 'test.txt')
        seq, digest, size = prepare(case, file)
        with file.open('rb') as fixture:
            os.fsync(fixture.fileno())
        old = file.stat()
        p, w = launch(editor, h, file, timeline)
        try:
            time.sleep(4 if case in ('single', 'dense', 'line', 'spread', *SAVE_CASES) else 2.4)
            if not wait_ready(case):
                shot(tag + '-unready')
                print(json.dumps(dict(editor=editor, case=case, storage=storage, ready=False, alive=p.poll() is None)), flush=True)
                return
            x('windowsize', w, '1160', '720')
            x('windowmove', w, '42', '38')
            time.sleep(0.8)
            if case == 'm5' or case == 'bom':
                shot(tag + '-start')
            if editor == 'subl' and 'test.' not in x('getwindowname', w):
                print('unexpected title', x('getwindowname', w))
            if seq is None:
                seq = SPLIT[editor] + ('x', 'ctrl+s')
            typist = Typist() if seq == 'spread' else None
            before, began = swaps(), time.perf_counter()
            ms = timer(file, typist.spread if typist else seq, timeout=45)
            if typist:
                typist.close()
            flushed = None
            if editor == 'quack' and ms is not None:
                # On ext4 Quack keeps the original beside a large save until the new file is flushed.
                while any(file.parent.glob('.quack-*')) and time.perf_counter() - began < 60:
                    time.sleep(0.005)
                flushed = round((time.perf_counter() - began) * 1000, 1)
            elif editor == 'zed' and ms is not None:
                # Zed leaves flushing to the kernel, so force it to see when the save is on disk.
                with file.open('rb') as f:
                    os.fsync(f.fileno())
                flushed = round((time.perf_counter() - began) * 1000, 1)
            after = swaps()
            # Allow asynchronous history writes to finish before quitting.
            time.sleep(2 if case in SAVE_CASES else 0.12)
            data = hashlib.sha256()
            with file.open('rb') as f:
                while (block := f.read(1 << 20)):
                    data.update(block)
            # Zed adds a missing final newline by default. Accept only that one extra byte.
            newline = False
            if file.stat().st_size == size + 1:
                body = file.read_bytes()
                newline = body[-1:] == b'\n' and hashlib.sha256(body[:-1]).hexdigest() == digest
                del body
            result = dict(editor=editor, case=case, storage=storage, timeline=timeline, ms=ms, ok=data.hexdigest() == digest or newline, final_newline=newline, swap_in=after[0] - before[0], swap_out=after[1] - before[1], load=os.getloadavg()[0], size=file.stat().st_size, expected=size, alive=p.poll() is None)
            if flushed is not None:
                result['flushed_ms'] = flushed
            if case in ('hard', 'meta'):
                st = file.stat()
                result.update(inode=old.st_ino == st.st_ino, mode=st.st_mode == old.st_mode, owner=(st.st_uid, st.st_gid) == (old.st_uid, old.st_gid), xattr='user.quack_test' in os.listxattr(file) and os.getxattr(file, 'user.quack_test') == b'preserved')
                if case == 'hard':
                    result['hardlink'] = os.path.samefile(file, file.parent / 'linked') and file.read_bytes() == (file.parent / 'linked').read_bytes()
            if not result['ok'] or case in ('m5', 'bom', 'mixed', 'hard'):
                shot(tag + '-end')
                with file.open('rb') as f:
                    result['bytes'] = str(f.read(80))
                    if seq[0] == 'ctrl+a':
                        f.seek(0)
                        result['changed'] = f.read().count(b'x\n')
        finally:
            stop(p, w)
        if case in SAVE_CASES and editor in HISTORY_EDITORS:
            result['history_verified'] = verify_history(editor, h, digest, timeline)
        print(json.dumps(result), flush=True)
        return result['ok'] and result['alive'] and ms is not None and result.get('history_verified', True)


class Typist:
    """Type through XTest without the cost of starting xdotool for each key."""
    def __init__(self):
        self.x, self.t = ctypes.CDLL('libX11.so.6'), ctypes.CDLL('libXtst.so.6')
        self.x.XOpenDisplay.restype = ctypes.c_void_p
        self.x.XDefaultRootWindow.restype = ctypes.c_ulong
        self.x.XStringToKeysym.restype = ctypes.c_ulong
        # Windows can vanish between listing and use while an editor starts.
        self.ignore = ctypes.CFUNCTYPE(ctypes.c_int, ctypes.c_void_p, ctypes.c_void_p)(lambda d, e: 0)
        self.x.XSetErrorHandler(self.ignore)
        self.d = ctypes.c_void_p(self.x.XOpenDisplay(None))
        self.root = ctypes.c_ulong(self.x.XDefaultRootWindow(self.d))
        self.code = {k: self.x.XKeysymToKeycode(self.d, ctypes.c_ulong(self.x.XStringToKeysym(k))) for k in (b'x', b's', b'g', b'Return', b'Control_L', *(b'%d' % n for n in range(10)))}

    def window(self):
        """Return the topmost visible window that is large enough to be an editor."""
        r, parent, kids, n = ctypes.c_ulong(), ctypes.c_ulong(), ctypes.POINTER(ctypes.c_ulong)(), ctypes.c_uint()
        self.x.XQueryTree(self.d, self.root, ctypes.byref(r), ctypes.byref(parent), ctypes.byref(kids), ctypes.byref(n))
        found = None
        for w in reversed(kids[:n.value]):
            a = (ctypes.c_int * 64)()  # XWindowAttributes: width is int 2, map_state is int 23 on 64-bit
            if self.x.XGetWindowAttributes(self.d, ctypes.c_ulong(w), a) and a[2] > 650 and a[23] == 2:
                found = w
                break
        if kids:
            self.x.XFree(kids)
        return found

    def focus(self, w):
        self.x.XSetInputFocus(self.d, ctypes.c_ulong(w), 1, ctypes.c_ulong(0))

    def edit_and_save(self):
        self.press(b'x')
        self.press(b's', ctrl=True)

    def press(self, key, ctrl=False):
        for k, down in ([(b'Control_L', 1)] if ctrl else []) + [(key, 1), (key, 0)] + ([(b'Control_L', 0)] if ctrl else []):
            self.t.XTestFakeKeyEvent(self.d, self.code[k], down, ctypes.c_ulong(0))
        self.x.XFlush(self.d)

    def spread(self):
        """Jump to each line, insert a character, then save."""
        for at in SPREAD:
            self.press(b'g', ctrl=True)
            for digit in str(at):
                self.press(digit.encode())
            self.press(b'Return')
            self.press(b'x')
        self.press(b's', ctrl=True)

    def close(self):
        self.x.XCloseDisplay(self.d)


def settle(file, quiet=3, timeout=60):
    """Wait until the file has stopped changing for a few seconds."""
    last, since, end = None, time.monotonic(), time.monotonic() + timeout
    while time.monotonic() < end:
        try:
            st = file.stat()
            now = (st.st_ino, st.st_size, st.st_mtime_ns)
        except FileNotFoundError:
            now = None
        if now is None or now != last:
            last, since = now, time.monotonic()
        elif time.monotonic() - since > quiet:
            return
        time.sleep(0.1)


def startup_run(editor, case, timeout=45):
    """Time a warm launch until the first typed character is saved in the file."""
    line = b'abc ' + b't' * 26 + b'!\n' if case == 'startup' else b'a' * 127 + b'\n'
    src = line * (240 if case == 'startup' else (128 << 20) // 128)
    with tempfile.TemporaryDirectory(dir=fixtures) as tmp:
        h = Path(tmp)
        (h / 'fixture').mkdir()
        file = h / 'fixture' / 'test.txt'
        file.write_bytes(src)
        # The first launch creates the profile and fills the disk cache.
        p, w = launch(editor, h, file)
        try:
            time.sleep(4)
            ready = wait_ready('single')
        finally:
            stop(p, w)
        if not ready or file.stat().st_size != len(src):
            print(json.dumps(dict(editor=editor, case=case, storage=storage, ready=False)), flush=True)
            return
        time.sleep(1)
        lib = ctypes.CDLL(None)
        fd = lib.inotify_init()
        if lib.inotify_add_watch(fd, os.fsencode(file.parent), 0x08 | 0x80) < 0:
            raise OSError('inotify watch failed')
        typist, w, shown, ms, presses, due = Typist(), None, None, None, 0, 0
        before = swaps()
        start = time.perf_counter()
        p = spawn(editor, h, file)
        try:
            while ms is None and time.perf_counter() - start < timeout and p.poll() is None:
                if (top := typist.window()) and top != w:
                    w = top
                    typist.focus(w)
                    shown = shown or round((time.perf_counter() - start) * 1000, 1)
                now = time.perf_counter()
                if w and now >= due:
                    typist.edit_and_save()
                    presses += 1
                    # Back off so that a slow start does not queue hundreds of saves.
                    due = now + max(0.02, (now - start) * 0.05)
                if select.select([fd], [], [], 0.01)[0]:
                    os.read(fd, 65536)
                    now = time.perf_counter()
                    try:
                        with file.open('rb') as f:
                            if f.read(1) == b'x':
                                ms = round((now - start) * 1000, 1)
                    except FileNotFoundError:
                        pass
            after = swaps()
            settle(file)  # Queued saves are still running.
            data = file.read_bytes()
            typed = len(data) - len(data.lstrip(b'x'))
            ok = 0 < typed <= presses and data[typed:] == src
            result = dict(editor=editor, case=case, storage=storage, timeline=False, ms=ms, window_ms=shown, ok=ok, typed=typed, sent=presses,
                          swap_in=after[0] - before[0], swap_out=after[1] - before[1], load=os.getloadavg()[0],
                          size=len(data), expected=len(src) + typed, alive=p.poll() is None)
            print(json.dumps(result), flush=True)
            if not ok:
                shot(editor + '-' + case + '-end')
            return ok and result['alive'] and ms is not None
        finally:
            os.close(fd)
            typist.close()
            stop(p, str(w))


def selected():
    sp.run(['xclip', '-i', '-selection', 'clipboard'], input=b'-', stdout=sp.DEVNULL, stderr=sp.DEVNULL)
    keys('ctrl+a', 'ctrl+c')
    time.sleep(0.4)
    return sp.run(['timeout', '1', 'xclip', '-o', '-selection', 'clipboard'], stdout=sp.PIPE).stdout


def check_run(editor, case):
    """Save screenshots of text rendering, or of reopening a draft whose file changed on disk."""
    with tempfile.TemporaryDirectory(dir=fixtures) as tmp:
        h = Path(tmp)
        (h / 'fixture').mkdir()
        f = h / 'fixture' / 'test.txt'
        src = 'original\n' if case == 'conflict' else 'Chinese   中文测试   你好世界\nHebrew    שלום עולם\nHebrew    שָׁלוֹם עוֹלָם\nMixed     hello שלום 123 world\n'
        f.write_text(src)
        p, w = launch(editor, h, f)
        try:
            time.sleep(2.4)
            if not wait_ready(case):
                shot(editor + '-' + case + '-unready')
                print(editor, case, 'not ready', flush=True)
                return
            time.sleep(0.8)
            if case == 'languages':
                shot('languages-' + editor)
                print(editor, case, 'copied intact:', selected().decode() == src, flush=True)
                return
            keys('ctrl+a', 'l', 'o', 'c', 'a', 'l')
            time.sleep(2.5)
            print(editor, 'draft', selected(), 'disk', f.read_bytes(), flush=True)
            keys('ctrl+Home')
        finally:
            stop(p, w)
        new = f.with_suffix('.new')
        new.write_text('external\n')
        new.replace(f)
        p, w = launch(editor, h, f)
        try:
            time.sleep(5)
            shot('conflict-' + editor)
            print(editor, 'reopened', selected(), 'disk', f.read_bytes(), flush=True)
            if editor == 'quack':
                keys('ctrl+shift+r')
                time.sleep(1)
                shot('conflict-quack-review')
        finally:
            stop(p, w)


if __name__ == '__main__':
    import argparse
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('quack', type=Path, help='Quack executable')
    parser.add_argument('--rounds', type=int, default=3)
    parser.add_argument('--cases', nargs='+', default=['single', 'spread', 'dense', 'm65536', 'm262144', 'line'],
                        choices=['single', 'dense', 'm5', 'm65536', 'm262144', 'line', 'hard', 'meta', 'bom', 'mixed', 'languages', 'conflict', 'startup', 'startup128', 'spread', *SAVE_CASES])
    parser.add_argument('--editors', nargs='+', default=['quack', 'subl', 'zed', 'codium'])
    parser.add_argument('--dir', type=Path, default=Path('/dev/shm'), help='where the edited files live')
    parser.add_argument('--storage', default='tmpfs', choices=['tmpfs', 'SSD'], help='label for --dir in the results')
    parser.add_argument('--shots', type=Path, help='keep screenshots in this directory')
    args = parser.parse_args()
    quack = args.quack.resolve(strict=True)
    fixtures, storage = args.dir.resolve(strict=True), args.storage
    if args.shots:
        args.shots.mkdir(parents=True, exist_ok=True)
    if args.rounds < 1:
        parser.error('rounds must be positive')
    if not os.environ.get('QUACK_COMPARISON_XVFB'):
        # The launched processes, clipboard and keystrokes belong on a private display.
        os.environ['QUACK_COMPARISON_XVFB'] = '1'
        os.execvp('xvfb-run', ['xvfb-run', '-a', '-s', '-screen 0 1280x800x24 -nolisten tcp -noreset',
                               sys.executable, *sys.argv])
    if not (os.environ.get('DISPLAY', '').startswith(':') and
            'xvfb-run.' in os.environ.get('XAUTHORITY', '')):
        sys.exit('Missing isolated Xvfb display')
    with tempfile.TemporaryDirectory(prefix='quack-compare-') as scratch:
        S = Path(scratch)
        shots = args.shots.resolve() if args.shots else S
        base = S / 'home'
        for folder in (base, S / 'run', S / 'tmp'):
            folder.mkdir(mode=0o700)
        os.environ.update(HOME=str(base), XDG_CONFIG_HOME=str(base / '.config'),
                          XDG_STATE_HOME=str(base / '.local/state'), XDG_CACHE_HOME=str(base / '.cache'),
                          XDG_DATA_HOME=str(base / '.local/share'), XDG_RUNTIME_DIR=str(S / 'run'),
                          TMPDIR=str(S / 'tmp'), SDL_VIDEODRIVER='x11', GDK_BACKEND='x11',
                          LIBGL_ALWAYS_SOFTWARE='1', LP_NUM_THREADS='2', ZED_ALLOW_EMULATED_GPU='1',
                          VK_ICD_FILENAMES='/usr/share/vulkan/icd.d/lvp_icd.json')
        for key in ('WAYLAND_DISPLAY', 'SESSION_MANAGER', 'VSCODE_IPC_HOOK_CLI'):
            os.environ.pop(key, None)
        os.environ['DBUS_SESSION_BUS_ADDRESS'] = 'disabled:'
        passed = True
        failed = set()
        for index in range(args.rounds):
            k = index % len(args.editors)
            editors = args.editors[k:] + args.editors[:k]
            for case in args.cases:
                for editor in editors:
                    if case in ('languages', 'conflict'):
                        check_run(editor, case)
                        continue
                    modes = [False]
                    if case in SAVE_CASES and editor in HISTORY_EDITORS:
                        modes = [False, True] if index % 2 == 0 else [True, False]
                    for timeline in modes:
                        key = editor, case, timeline
                        if key in failed:
                            continue
                        ok = startup_run(editor, case) if case.startswith('startup') else case_run(editor, case, timeline)
                        if not ok:
                            passed = False
                            failed.add(key)
        sys.exit(0 if passed else 1)
