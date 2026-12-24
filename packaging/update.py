#!/usr/bin/env python3
"""Point the AUR and Scoop recipes at a published release: update.py 0.15.0"""
import re
import sys
import urllib.request
from pathlib import Path

here = Path(__file__).resolve().parent
version = sys.argv[1].removeprefix("v") if len(sys.argv) == 2 else ""
if not re.fullmatch(r"\d+\.\d+\.\d+", version):
    sys.exit(__doc__)

url = f"https://github.com/QuackEditor/Quack/releases/download/v{version}/SHA256SUMS"
with urllib.request.urlopen(url, timeout=60) as response:
    sums = {name: digest for digest, name in map(str.split, response.read().decode().splitlines())}

files = {path: path.read_text() for path in
         (here / "aur/PKGBUILD", here / "aur/.SRCINFO", here / "scoop/quack.json")}
old = re.search(r"^pkgver=(.+)$", files[here / "aur/PKGBUILD"], re.M)[1]
assets = {"x86_64": "quack-linux-amd64.tar.gz", "aarch64": "quack-linux-arm64.tar.gz"}
for path, text in files.items():
    if old != version:
        text = text.replace(old, version)
        text = re.sub(r"(pkgrel ?= ?)\d+", r"\g<1>1", text)
    for arch, asset in assets.items():
        text = re.sub(rf"(sha256sums_{arch} ?= ?\(?'?)[0-9a-f]{{64}}", rf"\g<1>{sums[asset]}", text)
    text = re.sub(r'(/(quack-windows-\w+\.zip)",\s+"hash": ")[0-9a-f]{64}',
                  lambda m: m[1] + sums[m[2]], text)
    files[path] = text
for path, text in files.items():
    path.write_text(text)
