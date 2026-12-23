"""Sign the finished macOS app and package it for distribution."""
import json
import os
import plistlib
import subprocess as sp
import tempfile
from pathlib import Path


def sign_app(root, identity):
    flags = ["codesign", "--force", "--sign", identity,
             "--timestamp=none" if identity == "-" else "--timestamp"]

    def sign(path, executable=False, version=None):
        options = []
        if executable:
            # Keep each program's own entitlements. Libraries don't get them.
            options.append("--preserve-metadata=entitlements")
            if identity != "-":
                options += ["--options", "runtime"]
        if version:
            options += ["--bundle-version", version]
        sp.check_call([*flags, *options, path])

    def visit(path, main=None):
        # codesign signs a bundle's primary executable when it seals the bundle.
        if path.is_symlink() or path == main:
            return
        if path.is_file():
            kind = sp.check_output(["file", "-b", path], text=True)
            if kind.startswith("Mach-O"):
                sign(path, executable="executable" in kind)
            elif os.access(path, os.X_OK) and "script" in kind:
                sign(path)
            return
        if path.suffix == ".framework":
            versions = path / "Versions"
            if versions.is_dir():
                # The default signs only Versions/Current. Visit each real version.
                for version in sorted(versions.iterdir()):
                    if not version.is_symlink() and version.is_dir():
                        visit(version, version / path.stem)
                        sign(path, version=version.name)
            else:
                for child in sorted(path.iterdir()):
                    visit(child, path / path.stem)
                sign(path)
            return
        info = path / "Contents/Info.plist"
        name = plistlib.loads(info.read_bytes()).get("CFBundleExecutable") if info.is_file() else None
        if path.suffix == ".app" and not name:
            raise ValueError(f"Missing CFBundleExecutable in {info}")
        if name:
            main = path / "Contents/MacOS" / name
        for child in sorted(path.iterdir()):
            visit(child, main)
        if name:
            kind = sp.check_output(["file", "-b", main], text=True)
            sign(path, executable="executable" in kind)

    visit(root)


def verify_app(root):
    if root.is_symlink() or not root.is_dir():
        raise ValueError(f"Expected an application bundle at {root}")
    helpers = [p for p in root.rglob("*.app") if not p.is_symlink() and p.is_dir()]
    for app in [*helpers, root]:
        sp.check_call(["codesign", "--verify", "--deep", "--strict", "--verbose=2", app])
        sp.check_call(["codesign", "--display", "--verbose=4", app])


def package_app(root, archive):
    identity = os.getenv("QUACK_MAC_SIGN_IDENTITY") or "-"
    profile = os.getenv("QUACK_MAC_NOTARY_PROFILE")
    if profile and identity == "-":
        raise ValueError("Notarization requires a Developer ID signing identity")

    sign_app(root, identity)
    verify_app(root)
    compress = ["ditto", "-ck", "--sequesterRsrc", "--keepParent", root]
    if profile:
        # A ZIP can't be stapled. Submit a temporary copy, then ship the stapled app.
        with tempfile.TemporaryDirectory() as tmp:
            submission = Path(tmp) / "Quack.zip"
            sp.check_call([*compress, submission])
            result = sp.check_output(["xcrun", "notarytool", "submit", submission, "--wait",
                                      "--keychain-profile", profile, "--output-format", "json"])
            if json.loads(result)["status"] != "Accepted":
                raise RuntimeError(f"Notarization failed: {result!r}")
        sp.check_call(["xcrun", "stapler", "staple", root])
        verify_app(root)
    sp.check_call([*compress, archive])
