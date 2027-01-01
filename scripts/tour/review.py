"""Generate a local review page alongside an Encore export."""

import json
import sys
from pathlib import Path

import encore

name = Path(sys.argv[1]).stem
page = Path(__file__).with_name("review.html").read_text()
chapters = [(0, "Quack"), *encore.chapters, (encore.END - 6, "Finale")]
Path(f"{name}-review.html").write_text(
    page.replace("EDIT_CHAPTERS", json.dumps(chapters)).replace("EDIT_MOVIE", json.dumps(name))
)
