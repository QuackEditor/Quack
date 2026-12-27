"""Make the cast, the Git graph and one deliberate collision at dusk."""

import datetime as dt
import hashlib
import json
import os
import subprocess as sp
from pathlib import Path

home = Path("studio/home").resolve()
repo = Path("studio/lily-hop").resolve()
repo.mkdir()
home.mkdir()
assert Path.home() == home
(home / ".gitconfig").write_text("""[user]
    name = Pip Reed
    email = pip@example.test
[init]
    defaultBranch = main
""")
cache = home / ".cache/quack/registries"
cache.mkdir(parents=True)
directory = Path("assets/extensions")
for path in [directory / "registry.json", *directory.glob("images/*.png")]:
    key = (
        "image:" + path.stem
        if path.suffix == ".png"
        else "https://quackeditor.com/extensions/registry.json"
    )
    (cache / hashlib.sha256(key.encode()).hexdigest()).write_bytes(path.read_bytes())
prefs = home / ".config/quack"
prefs.mkdir(parents=True)
(prefs / "settings.json").write_text(
    json.dumps(
        {
            "FontSize": 18,
            "InterfaceSize": 16,
            "MinimapWidth": 112,
            "LineHeight": 140,
            "AutoFetch": False,
            "Theme": "Quack",
            "DiffLayout": "Split",
        }
    )
)
os.chdir(repo)


def git(*args, **env):
    sp.run(["git", *args], env=dict(os.environ, **env), check=True)


def write(name, text):
    Path(name).write_text(text.strip() + "\n")


def change(name, old, new):
    source = Path(name).read_text()
    assert old in source
    write(name, source.replace(old, new))


def commit(n, subject, name="Pip Reed"):
    date = (start + dt.timedelta(minutes=n * 12)).isoformat()
    git("add", ".")
    git(
        "commit",
        "-qm",
        subject,
        GIT_AUTHOR_DATE=date,
        GIT_COMMITTER_DATE=date,
        GIT_AUTHOR_NAME=name,
        GIT_AUTHOR_EMAIL=name.split()[0].lower() + "@example.test",
    )


def pond(gold):
    layers = [
        "Sky",
        "Reeds",
        "Water",
        "Rushes",
        "Ripples",
        "Pebbles",
        "Lilies",
        "Flowers",
        "Bubbles",
        "Wings",
        "Pollen",
        "Stars",
        "Reflections",
        "Mist",
    ]
    source = """package pond

import "math"

type Canvas interface {
    Dot(x, y, radius float64, color string)
    Ring(x, y, radius float64, color string)
}

// Paint brings the water to life, one layer at a time.
func Paint(c Canvas, seconds float64) {
    breeze := math.Sin(seconds * 0.8)
    tide := 12 * breeze
"""
    for name in layers:
        source += f"    paint{name}(c, tide, seconds)\n"
    source += "}\n"
    for i, name in enumerate(layers):
        lit = gold and i % 3 != 1
        color = ["#89caff", "#34a595", "#f897ab", "#c4bcfe", "#7fe1ce"][i % 5]
        source += f'''
// {name} drift in the evening breeze.
func paint{name}(c Canvas, tide, t float64) {{
    const count = {15 + i * 2 + 5 * lit}
    const speed = {0.24 if lit else 0.16}
    const ink = "{"#ffcf58" if lit else color}"
    spacing := 1280.0 / count

    for i := 0; i < count; i++ {{
        phase := float64(i) * 2.4 + t * speed
        sway := math.Cos(phase)
        x := float64(i) * spacing + {24 if lit else 16} * sway
        y := {80 + i * 42} + tide + {i + 5} * math.Sin(phase)
        radius := {3 + i % 5}.0 + sway * 1.5

        c.Dot(x, y, radius, ink)
        if sway > {0.5 if lit else 0.8} {{
            c.Ring(x, y, radius * {2.2 if lit else 1.6}, ink)
        }}
    }}
}}
'''
    write("pond.go", source)


start = dt.datetime.now(dt.UTC).replace(microsecond=0) - dt.timedelta(hours=6)
git("init", "-q")
write("go.mod", "module example.test/lily-hop\n\ngo 1.23")
write(
    "README.md",
    "# Lily Hop\n\nA tiny pond at golden hour.\n\nOne duck. Two wings. A sky full of stars.",
)
commit(0, "Find a quiet spot")
write(
    "duck.go",
    """package pond

// Duck is a tiny swimmer with a very big voice.
type Duck struct {
    Name string
    Tempo int
    Song string
}

// Hum plays one bar of the duck's favorite tune.
// A happy duck always sings twice.
func (d Duck) Hum() string {
    return d.Song + " " + d.Song
}

func Chorus() string {
    pip := Duck{Name: "Pip", Tempo: 120, Song: "doo"}
    kit := Duck{Name: "Kit", Tempo: 120, Song: "da"}

    return pip.Hum() + " " + kit.Hum()
}""",
)
write(
    "duck_test.go",
    """package pond

import "testing"

func TestHum(t *testing.T) {
    duck := Duck{Name: "Pip", Song: "doo"}
    if song := duck.Hum(); song != "doo doo" {
        t.Errorf("unexpected melody: %s", song)
    }
}""",
)
commit(1, "Teach Pip to hum", "Kit Lake")
write(
    "lights.go",
    """package pond

import "math"

// Fireflies trace little loops above the water.
func Fireflies(c Canvas, t float64) {
    for i := 0; i < 32; i++ {
        phase := t + float64(i)
        x := 36 * float64(i)
        y := 210 + 32 * math.Sin(phase)
        c.Dot(x, y, 4, "#ffe262")
    }
}

// Lanterns glow along the shore.
func Lanterns(c Canvas, t float64) {
    pulse := math.Cos(t) * 2
    for i := 0; i < 7; i++ {
        x := 80 + float64(i) * 150
        c.Ring(x, 120, 12 + pulse, "#ff9866")
    }
}""",
)
write(
    "dusk.go",
    """package pond

// Dusk switches on the lights at sunset.
func Dusk(c Canvas, t float64) {
    Paint(c, t)
    // Let there be light!
}""",
)
pond(False)
commit(2, "Paint fourteen layers of water and sky")
git("tag", "v0.1")
branches = [
    ("petals", "Ada Fern", "Flowers", "Fold the petals", "Blush at sunset", "Open the lilies"),
    ("breeze", "Oli Ray", "Reeds", "Sway in time", "Rustle the reeds", "A little more swing"),
    ("bubbles", "Mia Bay", "Bubbles", "Let bubbles rise", "Add a soft pop", "Scatter the foam"),
    ("moon", "Nico Pond", "Stars", "Wait for dusk", "Catch a falling star", "Make the moon glow"),
    ("wings", "Flo Bee", "Wings", "Draw a dragonfly", "Fold its wings", "Loop over the lake"),
    (
        "fireflies",
        "Bea Sky",
        "Fireflies",
        "Make room for fireflies",
        "Invite more fireflies",
        "Light up the pond",
    ),
]
for i, (branch, author, layer, *titles) in enumerate(branches):
    git("switch", "-qc", branch, "v0.1")
    for j, title in enumerate(titles):
        if branch == "fireflies":
            file, old, new = [
                ("lights.go", "210 + 32", "220 + 36"),
                ("lights.go", "< 32", "< 48"),
                ("dusk.go", "// Let there be light!", "Fireflies(c, t)"),
            ][j]
            change(file, old, new)
        else:
            file = branch + ".go"
            write(file, f"package pond\n\n// {title}.\nconst {layer}Count = {8 + 4 * i + 3 * j}")
        commit(3 + i + 7 * j, title, author)
git("switch", "-q", "main")
change("duck.go", '"Kit"', '"Lulu"')
commit(9, "Give Lulu a solo")
pond(True)
commit(16, "Catch the golden hour", "Kit Lake")
change("dusk.go", "// Let there be light!", "Lanterns(c, t)")
commit(23, "Hang the lanterns")
git("log", "--all", "--graph", "--oneline", "--decorate")
