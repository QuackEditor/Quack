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


def mac_app(root, version):
    lib = Path(".mac-deps")
    contents = root / "Contents"
    resources = contents / "Resources"
    frameworks = contents / "Frameworks"
    resources.mkdir(parents=True)
    frameworks.mkdir()
    plist = dict(CFBundleExecutable="qe", CFBundleName="QuEdit", CFBundlePackageType="APPL",
                 CFBundleIdentifier="org.quedit.qe", CFBundleVersion="1", CFBundleIconFile="qe",
                 NSHighResolutionCapable=True)
    if version:
        plist.update(CFBundleVersion=version, CFBundleShortVersionString=version)
    (contents/"Info.plist").write_bytes(plistlib.dumps(plist))
    icons = Path("qe.iconset")
    icons.mkdir(exist_ok=True)
    for size in (16, 32, 128, 256, 512):
        for factor, suffix in [(1, ""), (2, "@2x")]:
            sp.check_call(["sips", "-Z", str(size*factor), "qe.png", "--out",
                           icons/f"icon_{size}x{size}{suffix}.png"])
    sp.check_call(["iconutil", "-c", "icns", icons, "-o", resources/"qe.icns"])
    shutil.copytree(lib/"licenses", resources/"licenses")
    for f in (lib / "lib").glob("*.dylib"):
        if not f.is_symlink():
            shutil.copy(f, frameworks)
    # Resolve each versioned install name to the real file without leaving
    # symlinks or references to a runner's build directory in the zip.
    for path in [*frameworks.glob("*"), contents/"MacOS/qe"]:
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
    check = ["go", "test", "-count=1"]
    if system in ("netbsd", "openbsd"):
        check += ["-v", "-run", ("^Test(NativeFileOperations|Rename|Move|InlineRename|Duplicate|"
                                "CopyDoesNotOverwrite|CommandNavigation|BinaryHeaderOpen|"
                                "ContainingFolder|Workflow|DetachedLaunch)")]
    else:
        check += ["-run", "^TestNativeFileOperations$"]
    sp.check_call([*check, "./cmd/qe"], env=env)
    root = Path("stage") / ("QuEdit.app" if system == "darwin" else "quedit")
    base = root/"Contents/MacOS" if system == "darwin" else root
    base.mkdir(parents=True)
    exe = base / ("qe.exe" if system == "windows" else "qe")
    version = os.getenv("QE_VERSION")
    flags = "-s -w" + (" -H windowsgui" if system == "windows" else "")
    if version:
        if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", version):
            raise ValueError("Invalid release version")
        flags += " -X main.appVersion=" + version
    sp.check_call(["go", "build", "-trimpath", "-ldflags", flags, "-o", exe, "./cmd/qe"])
    docs = root
    if system == "windows":
        windows_dlls(exe, Path(os.environ["TOOLCHAIN"]), base)
    if system == "darwin":
        docs = mac_app(root, version)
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
