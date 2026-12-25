"""Unpack the actual archive and keep native and diagnostic evidence distinct."""
import hashlib
import json
import os
import platform
import shutil
import subprocess as sp
import sys
import tarfile
from pathlib import Path

from mac_sign import verify_app
from package import windows_dlls


def windows_desktop(command, env, timeout):
    # Windows 11 setup owns the runner's default desktop. Give the driver and
    # all of its Quack children their own input desktop for this test only.
    import win32con as flags
    import win32event
    import win32process
    import win32service

    original = win32service.OpenInputDesktop(0, False, flags.DESKTOP_READOBJECTS | flags.DESKTOP_SWITCHDESKTOP)
    if win32service.GetUserObjectInformation(original, flags.UOI_NAME).lower() != "default":
        raise RuntimeError("Expected the runner's default input desktop")
    startup = win32process.STARTUPINFO()
    startup.lpDesktop = f"QuackTest-{os.getpid()}"
    desktop = win32service.CreateDesktop(startup.lpDesktop, 0,
                                        flags.DESKTOP_CREATEWINDOW | flags.DESKTOP_SWITCHDESKTOP, None)
    desktop.SwitchDesktop()
    try:
        process, _, _, _ = win32process.CreateProcess(
            sys.executable, sp.list2cmdline(command), None, None, False, 0, env, None, startup)
        if win32event.WaitForSingleObject(process, timeout * 1000) == win32event.WAIT_TIMEOUT:
            win32process.TerminateProcess(process, 1)
            raise sp.TimeoutExpired(command, timeout)
        return win32process.GetExitCodeProcess(process)
    finally:
        original.SwitchDesktop()


HERE = Path(__file__).parent
OUT = Path("evidence")
OUT.mkdir(exist_ok=True)
target = sys.argv[1]
system = target.split("-")[0]
archive, = (p for p in Path("dist").glob("quack-" + target + ".*") if p.suffix in (".gz", ".zip"))
digest = hashlib.sha256(archive.read_bytes()).hexdigest()
(OUT/"SHA256SUMS").write_text(f"{digest}  {archive.name}\n")
stage = Path("unpacked")
stage.mkdir()
if system == "darwin":
    sp.check_call(["ditto", "-xk", archive, stage])
    exe = stage/"Quack.app/Contents/MacOS/quack"
    verify_app(stage/"Quack.app")
    sp.check_call(["swiftc", HERE/"mac.swift", "-o", "mac-input"])
elif system == "windows":
    shutil.unpack_archive(archive, stage)
    exe = stage/"quack/quack.exe"
else:
    with tarfile.open(archive) as tar:
        tar.extractall(stage, filter="data")
    exe = stage/"quack/quack"

# Never launch a binary for a different CPU via a transparent emulator.
info = sp.check_output(["go", "version", "-m", exe], text=True)
for field, value in zip(("GOOS", "GOARCH"), target.split("-")):
    if f"build\t{field}={value}" not in info:
        raise ValueError(f"{exe} is not a {target} executable")
for line in info.splitlines():
    if "vcs.revision=" in line and os.getenv("PACKAGE_SHA"):
        if line.split("vcs.revision=")[1].strip() != os.environ["PACKAGE_SHA"]:
            raise ValueError("Binary revision differs from the selected build")
(OUT/"platform.txt").write_text(f"{platform.platform()} {platform.machine()}\n" + info)
env = os.environ.copy()
if system == "windows":
    # Check package dependencies before adding the CI-only software GL driver.
    prefix = Path(env["TOOLCHAIN"])
    env["PATH"] = os.pathsep.join([str(Path(env["SYSTEMROOT"])/"System32"), env["SYSTEMROOT"]])
elif system == "darwin":
    env["PATH"] = "/usr/bin:/bin:/usr/sbin:/sbin"

version = sp.check_output([exe, "-version"], env=env, timeout=30, text=True).strip()
print("Package version:", version, flush=True)
if os.getenv("QUACK_VERSION") and version != "Quack " + os.environ["QUACK_VERSION"]:
    raise ValueError(f"Incorrect package version: {version!r}")
(OUT / "version.txt").write_text(version + "\n")

if system == "windows":
    mesa = next(prefix.rglob("opengl32.dll"))
    print("Test driver:", mesa)
    shutil.copy(mesa, exe.parent)
    windows_dlls(mesa, prefix, exe.parent)
    for dependency in mesa.parent.glob("*gallium*.dll"):
        if (exe.parent/dependency.name).exists():
            continue
        shutil.copy(dependency, exe.parent)
        windows_dlls(dependency, prefix, exe.parent)
    env["GALLIUM_DRIVER"] = "llvmpipe"

# QEMU's ARM guests also emulate the software GL driver and PNG/GIF encoding.
timeout = 1200 if target in ("freebsd-arm64", "netbsd-arm64", "openbsd-arm64") else 220
native_suite = [sys.executable, HERE/"suite.py", exe, OUT/"native"]
if target == "windows-arm64":
    code = windows_desktop(native_suite, env, timeout)
else:
    code = sp.call(native_suite, env=env, timeout=timeout)
native = OUT / "native/result.json"
if code == 2 and native.exists() and json.loads(native.read_text())["status"] == "blocked":
    print("::warning::Partial coverage. Running internal diagnostics.", flush=True)
    diagnostic = exe.with_name("diagnostic"+exe.suffix)
    if system == "darwin":
        # Keep the diagnostic build outside the sealed app, with its bundled rg on PATH.
        diagnostic = stage/"diagnostic"
        env["PATH"] = str(exe.parent.resolve()) + os.pathsep + env["PATH"]
        env["DYLD_LIBRARY_PATH"] = str(Path(".mac-deps/lib").resolve())
    sp.check_call(["go", "build", "-tags", "quackdiag", "-o", diagnostic, "./cmd/quack"])
    code = sp.call([sys.executable, HERE/"suite.py", "--internal", diagnostic, OUT/"internal"], env=env, timeout=220)
    if target == "windows-arm64" and os.getenv("QUACK_VERSION"):
        sys.exit("Windows ARM64 releases require native desktop input and capture")
sys.exit(code)
