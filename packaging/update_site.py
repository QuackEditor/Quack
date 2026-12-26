#!/usr/bin/env python3
"""Point a gh-pages checkout at a published release: update_site.py 0.15.0 <checkout>"""
import re
import sys
from datetime import datetime, timezone
from pathlib import Path

version = sys.argv[1].removeprefix("v") if len(sys.argv) == 3 else ""
if not re.fullmatch(r"\d+\.\d+\.\d+", version):
    sys.exit(__doc__)
site = Path(sys.argv[2])


def update(name, edits):
    """Apply every edit or fail, so a redesigned page isn't left half updated."""
    path = site / name
    old = text = path.read_text(encoding="utf-8")
    for pattern, value in edits:
        text, count = re.subn(pattern, lambda m: m[1] + value + m[2], text)
        if count != 1:
            sys.exit(f"{name}: expected one match for {pattern}, found {count}")
    if text != old:
        path.write_text(text, encoding="utf-8")
    return text != old


# The tour video and style.css have their own versions.
number = r"\d+\.\d+\.\d+"
changed = update("index.html", [
    (r'(src="page\.js\?v=)[^"]*(")', version),
    (rf'(<a id="release" href="[^"]*/releases/tag/v){number}(")', version),
    (rf'(<a id="release"[^>]*>Quack ){number}(</a>)', version),
    (rf'(<a id="guide" href="[^"]*/blob/v){number}(/docs/install\.md")', version),
])
if changed:
    today = datetime.now(timezone.utc).date().isoformat()
    update("sitemap.xml", [(r"(<lastmod>)[^<]*(</lastmod>)", today)])
