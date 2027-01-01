# Lily Hop

For the newer 1080p60 README production and revision player, see [Encore](ENCORE.md).

Quack’s two-minute pond tour. The edit uses the actual editor and a disposable Go project. Keep the footage, render cache, private profile and exports in a production directory outside the editor checkout. The first cut used Quack at `283849e` and Pages at `baeee26`.

## Remix the soundtrack

The sound kit works with just `score.py`, `timeline.py`, Python 3.12, NumPy and SciPy. Everything is synthesized locally. The default score is in F major at 120 BPM. Each bar lasts two seconds. The five 48 kHz stereo stems start at sample zero.

| File under `audio/` | Contents |
| --- | --- |
| `one-shots/` | Individual hums, quacks, keyboard and mouse sounds, splashes, drops, transitions, chime and drum hits |
| `cues.json` | Each timed effect with clip name, sample offset, time, gain and pan |
| `groove.wav`, `harmony.wav`, `melody.wav` | Bass and drums, keys and plucks, and the lead part |
| `duck.wav`, `foley.wav` | Voice and interaction stems |
| `music.wav`, `mix.wav` | Music bed and full mix before the video export trim |

Run these from the production directory, with `tools` pointing to the folder containing the two scripts.

```sh
python3 "$tools/score.py"
python3 "$tools/score.py" --seconds 30 --output short
python3 "$tools/score.py" --seconds 150 --output long
python3 "$tools/score.py" --form count pond hop out --bpm 112 --output alternate
```

The default arrangement follows the picture. Custom lengths render a music bed so you can place effects for a different cut. `--seconds` fits whole bars, adjusts the tempo slightly when needed and keeps a closing cadence. Use `--form` to reorder or repeat sections. See `sections` for their chords. The seed fixes the sound of the switches, drums and splashes. A frame at 60 fps spans 800 audio samples.

## Render from an existing capture

From the checkout, set `tools="$PWD/scripts/tour"`, then change to the production directory containing `shots/`. The compositor uses Pycairo, PyGObject, librsvg, Inter, Fira Code and FFmpeg with libx264.

```sh
mkdir -p proofs
python3 "$tools/film.py" 2.8 34 56.15 61.2 85.5
python3 "$tools/score.py"
bash "$tools/render"
bash "$tools/finish" lily-hop-v2.mp4
```

`timeline.py` contains the cuts, camera paths, captions, drags and keystrokes. `water.py` draws the pond and animates the supplied Quack artwork. The renderer caches four-second segments. After a change, use e.g. `REDO=1 bash "$tools/render" 52 64` to replace the affected segments. Use a fresh output name when finishing. The final pass trims the mix by 2 dB and checks both streams, every video timestamp and the sound kit.

## Capture another take

In a fresh production directory, prepare a local copy of the site and launch the editor on a private X display. Install Pillow, Xvfb, xdotool and gopls for editor capture. Site capture uses Chrome and playwright-core.

```sh
mkdir -p assets shots
git -C "$tools/../.." archive gh-pages | tar -xf - -C assets
node "$tools/site.cjs"
bash "$tools/studio"
```

This creates the seven-branch fixture with fictional authors. Use `LILY_DISPLAY` to choose an unused display if `:182` is busy. To reopen the same project, run `bash "$tools/studio" resume`. In another shell in the production directory, source `"$tools/studio.sh"` in a subshell and use `take.py` interactively. The capture helpers use logical pixels at 2× and save PNGs. For example, with the pointer at the start of the minimap thumb, `drag("glide", 1475, 74, (1475, 572), 240)` records four seconds.

The shot list is an edit of selected takes. Fresh takes require driving the UI and checking the positions against the current build. Use the sample repo for the conflict, trust only that project for gopls and install Go Tests in its private profile. Check the visible names, paths and Git metadata before using new shots.
