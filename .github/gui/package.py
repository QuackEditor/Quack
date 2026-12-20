"""Build the native archives used by desktop tests and GitHub releases."""
import hashlib
import io
import os
import plistlib
import re
import shutil
import subprocess as sp
import sys
import tarfile
import tempfile
import urllib.request
import zipfile
from pathlib import Path

RG = {
    "aarch64-pc-windows-msvc": "3302ede09745d33ca2b287bf3c6434c54cb35c3b408a7d3a265939961add5a1a",
    "x86_64-pc-windows-msvc": "f418ae83e63046a94a7b5f3a44bf3a169f66e689164856ecee02547131c73931",
    "aarch64-apple-darwin": "5a145656d5067144001bfce6648767fd3254599aa736f1ffdb7fb907760b8ca1",
    "x86_64-apple-darwin": "aa9183b0e0bfac03c5818895ad18b75001c402d230063898abfe5a58cd413caa",
}


def ripgrep(dest, arch):
    windows = sys.platform == "win32"
    target = ("aarch64" if arch == "arm64" else "x86_64") + ("-pc-windows-msvc" if windows else "-apple-darwin")
    name = "ripgrep-16.0.0-" + target + (".zip" if windows else ".tar.gz")
    with urllib.request.urlopen("https://github.com/BurntSushi/ripgrep/releases/download/16.0.0/" + name, timeout=60) as response:
        data = response.read()
    if hashlib.sha256(data).hexdigest() != RG[target]:
        raise ValueError(f"ripgrep checksum mismatch: {name}")
    stream = io.BytesIO(data)
    if windows:
        with zipfile.ZipFile(stream) as archive:
            archive.extractall(dest)
    else:
        with tarfile.open(fileobj=stream) as archive:
            archive.extractall(dest, filter="data")
    files = next(dest.glob("ripgrep-*"))
    exe = "rg.exe" if windows else "rg"
    shutil.move(files / exe, dest / exe)
    licenses = dest.parent / "Resources" if not windows else dest
    for doc in files.glob("LICENSE*"):
        shutil.copy(doc, licenses / ("ripgrep-" + doc.name))
    shutil.rmtree(files)


def windows_icon(work, arch):
    from PIL import Image

    # Compile a multi-size icon for Explorer and shortcuts. Keep the COFF
    # object outside the archive and the source tree.
    sizes = [16, 20, 24, 32, 40, 48, 64, 96, 128, 256]
    machine = {"amd64": "X64", "arm64": "ARM64"}[arch]
    with Image.open("qe.png") as duck:
        duck.save(work / "qe.ico", sizes=[(n, n) for n in sizes])
    (work / "qe.rc").write_text('1 ICON "qe.ico"\n', encoding="ascii")
    sp.check_call(["llvm-rc", "/no-preprocess", "/FO", "qe.res", "qe.rc"], cwd=work)
    sp.check_call(["llvm-cvtres", "/machine:" + machine, "/timestamp:0",
                   "/out:qe-icon.o", "qe.res"], cwd=work)
    return work / "qe-icon.o"


def windows_dlls(exe, prefix, dest):
    # Walk the imports recursively. System DLLs come from Windows.
    files = {f.name.lower(): f for f in (prefix/"bin").glob("*.dll")}
    pending = [exe]
    seen = set()
    # sdl2-compat loads SDL3 by name at startup, outside its import table.
    if exe.name.lower() == "qe.exe" and "sdl3.dll" in files:
        pending.append(Path(shutil.copy(files["sdl3.dll"], dest)))
        seen.add("sdl3.dll")
    while pending:
        path = pending.pop()
        output = sp.check_output(["llvm-objdump", "-p", path], text=True)
        for key in re.findall(r"DLL Name: (\S+)", output.lower(), re.I):
            if key not in files or key in seen or key == "opengl32.dll":
                continue
            seen.add(key)
            pending.append(Path(shutil.copy(files[key], dest)))
    print("Bundled DLLs", sorted(seen))
    for directory in (prefix/"share/licenses").iterdir():
        if directory.is_dir() and (directory.name.lower() in {
            "sdl2-compat", "sdl3", "bzip2", "glib2", "gettext", "gettext-runtime",
        } or any(directory.name.lower() in name for name in seen)):
            shutil.copytree(directory, dest/"licenses"/directory.name, dirs_exist_ok=True)


def mac_icon(resources):
    # Stage an Icon Composer document with the same 1024px duck as the README.
    # Xcode 26 generates both the layered icon and a flattened legacy icon.
    with tempfile.TemporaryDirectory() as tmp:
        work = Path(tmp).resolve()
        icon = work / "qe.icon"
        (icon / "Assets").mkdir(parents=True)
        shutil.copyfile(Path(__file__).with_name("mac-icon.json"), icon / "icon.json")
        shutil.copyfile("qe.png", icon / "Assets/qe.png")
        sp.check_call(["xcrun", "actool", icon, "--compile", resources.resolve(),
                       "--platform", "macosx", "--target-device", "mac", "--app-icon", "qe",
                       "--minimum-deployment-target", "12.0", "--optimization", "space",
                       "--output-partial-info-plist", work / "icon.plist"], stdin=sp.DEVNULL)
        for name in ("Assets.car", "qe.icns"):
            if not (resources / name).stat().st_size:
                raise ValueError(f"Empty macOS icon resource: {name}")


def mac_app(root, version):
    lib = Path(".mac-deps")
    contents = root / "Contents"
    resources = contents / "Resources"
    frameworks = contents / "Frameworks"
    resources.mkdir(parents=True)
    frameworks.mkdir()
    mac_icon(resources)
    plist = dict(CFBundleExecutable="qe", CFBundleName="QuEdit", CFBundlePackageType="APPL",
                 CFBundleIdentifier="org.quedit.qe", CFBundleVersion="1",
                 CFBundleIconFile="qe", CFBundleIconName="qe",
                 NSHighResolutionCapable=True)
    if version:
        plist.update(CFBundleVersion=version, CFBundleShortVersionString=version)
    (contents/"Info.plist").write_bytes(plistlib.dumps(plist))
    shutil.copytree(lib/"licenses", resources/"licenses")
    for f in (lib / "lib").glob("*.dylib"):
        if not f.is_symlink():
            shutil.copy(f, frameworks)
    # Resolve each versioned install name to the real file without leaving
    # symlinks or references to a runner's build directory in the zip.
    # Signing the main executable also checks nested code in the app.
    for path in [*frameworks.glob("*"), contents/"MacOS/qe-lsp", contents/"MacOS/qe"]:
        path.chmod(0o755)
        for line in sp.check_output(["otool", "-L", path], text=True).splitlines()[1:]:
            if "compatibility version" not in line:
                continue
            name = line.strip().split(" (")[0]
            if name.startswith(("/System/", "/usr/lib/")):
                continue
            filename = Path(name).name
            actual = (lib/"lib"/filename).resolve(strict=True).name
            new = "@executable_path/../Frameworks/" + actual
            if actual != path.name and name != new:
                sp.check_call(["install_name_tool", "-change", name, new, path])
        sp.check_call(["codesign", "--force", "--sign", "-", path])
    return resources


def build(target, dest):
    system, arch = target.split("-")
    actual = sp.check_output(["go", "env", "GOOS", "GOARCH"], text=True).split()
    if actual != [system, arch]:
        raise ValueError(f"expected {target}, got {actual}")
    env = os.environ.copy()
    if system == "darwin":
        env["DYLD_LIBRARY_PATH"] = str(Path(".mac-deps/lib").resolve())
    # Keep gesture and recovery checks on every target, even on runners
    # where the desktop blocks native mouse events.
    cases = ("NativeFileOperations|DesktopIcons|DesktopExec|Logo.*|MacTitleBar|MacSidebar|"
             "AutomaticRecovery|RecentDrafts|RaiseOpenFolder|RaiseOpenRemote|ProjectWindowGeometry|"
             "WelcomeOpenFolder|WelcomeSSH|WelcomeRemoteDialog")
    check = ["go", "test", "-count=1"]
    if system in ("netbsd", "openbsd"):
        check += ["-v"]
        cases += ("|(Rename|Move|InlineRename|Duplicate|CopyDoesNotOverwrite|CommandNavigation|"
                  "BinaryHeaderOpen|ContainingFolder|Workflow|DetachedLaunch|Desktop).*")
    sp.check_call([*check, "-run", f"^Test({cases})$", "./cmd/qe"], env=env)
    root = Path("stage") / ("QuEdit.app" if system == "darwin" else "quedit")
    base = root/"Contents/MacOS" if system == "darwin" else root
    base.mkdir(parents=True)
    exe = base / ("qe.exe" if system == "windows" else "qe")
    version = os.getenv("QE_VERSION")
    flags = "-s -w"
    if system == "windows":
        icon = windows_icon(root.parent, arch)
        flags += f" -H windowsgui -linkmode=external -extldflags={icon.as_posix()}"
    if version:
        if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", version):
            raise ValueError("Invalid release version")
        flags += " -X main.appVersion=" + version
    sp.check_call(["go", "build", "-trimpath", "-ldflags", flags, "-o", exe, "./cmd/qe"])
    helper = base / ("qe-lsp.exe" if system == "windows" else "qe-lsp")
    sp.check_call(["go", "build", "-trimpath", "-ldflags", "-s -w", "-o", helper, "./cmd/qe-lsp"])
    docs = root
    if system == "windows":
        resources = sp.check_output(["llvm-readobj", "--coff-resources", exe], text=True)
        if "Type: GROUP_ICON" not in resources or "Type: ICON" not in resources:
            raise ValueError(f"Missing Windows application icon in {exe}")
        windows_dlls(exe, Path(os.environ["TOOLCHAIN"]), base)
    elif system == "darwin":
        docs = mac_app(root, version)
    else:
        shutil.copytree("cmd/qe/share", root / "share")
    if system in ("darwin", "windows"):
        ripgrep(base, arch)
    for doc in ("LICENSE", "THIRD_PARTY_NOTICES"):
        shutil.copy(doc, docs)
    if system == "darwin":
        sp.check_call(["codesign", "--force", "--deep", "--sign", "-", root])
        sp.check_call(["codesign", "--verify", "--deep", "--strict", root])
    dest.mkdir(exist_ok=True)
    name = dest / ("quedit-" + target)
    if system == "darwin":
        sp.check_call(["ditto", "-ck", "--keepParent", root, str(name)+".zip"])
    else:
        shutil.make_archive(str(name), "zip" if system == "windows" else "gztar", root.parent, root.name)


if __name__ == "__main__":
    build(sys.argv[1], Path("dist"))
