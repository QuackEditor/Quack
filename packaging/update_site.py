#!/usr/bin/env python3
"""Point a gh-pages checkout at a published release: update_site.py 0.15.0 <checkout>"""
import re
import subprocess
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


# Build from the release checkout, independently of extension directory updates.
subprocess.run(["go", "run", "./cmd/quack-registry", "handbook", str(site.resolve()),
                "docs/user", "v" + version], cwd=Path(__file__).resolve().parents[1], check=True)

# The tour video and style.css have their own versions.
number = r"\d+\.\d+\.\d+"
changed = update("index.html", [
    (r'(src="page\.js\?v=)[^"]*(")', version),
    (rf'(<a id="release" href="[^"]*/releases/tag/v){number}(")', version),
    (rf'(<a id="release"[^>]*>Quack ){number}(</a>)', version),
    (r'(<a id="guide" href=")[^"]*(")', "/docs/install/"),
    (r'("softwareHelp": ")[^"]*(")', "https://quackeditor.com/docs/"),
    (r'(?s)(<button id="watch"[^>]*>.*?</button>)(?:\s*<a class="docs-link".*?</a>)?()',
     '\n          <a class="docs-link" href="/docs/">'
     '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 6Q7 3 2 5v14q5-2 10 1 5-3 10-1V5q-5-2-10 1v14"/></svg>Docs</a>'),
])
if changed:
    today = datetime.now(timezone.utc).date().isoformat()
    update("sitemap.xml", [(r"(<lastmod>)[^<]*(</lastmod>)", today)])


# Keep the book link next to Watch tour in the same style as Extensions.
update("style.css", [
    (r"(?m)^(#watch svg [^\n]+)(?:\n[^\n]*[.]docs-link[^\n]*)*()",
     """
.actions .docs-link { display: inline-flex; align-items: center; gap: 7px; color: var(--teal); font-weight: 800; text-decoration: none }
.actions .docs-link svg { stroke-width: 2 }
.actions .docs-link:hover { text-decoration: underline }
@media (max-width: 430px) { .actions .docs-link { font-size: 15px; gap: 4px } }"""),
])
