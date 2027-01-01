# Encore

The local review cut runs 2 minutes 16 seconds at 1080p60. Keep a production folder outside the checkout for each edit. The repository holds the recipes. The folder holds footage, fonts, sound stems, cached video and review copies.

## Review a cut

Open `quack-encore-v2-review.html` beside its two MP4s. The player starts on the README encode. Switch to **Master** to inspect fine detail at the same time. Click a chapter to jump there. Focusing the note field pauses playback. **Add note** records the frame. **Save notes** downloads the list as JSON. Save before closing the page.

## Change a cut

Use the [Lily Hop](README.md) render dependencies plus Pillow with FreeType variable font support. From the checkout set `tools="$PWD/scripts/tour"`. In the production directory, activate the Python environment and run the commands below.

```sh
# Inspect individual frames before encoding.
mkdir -p proofs
python3 "$tools/premiere.py" 4.5 12.5 18.6 23.8 89.6
# Rebuild the score, all effects and seven synchronized 48 kHz WAV files.
python3 "$tools/score.py" --encore
# Make a new master, two-pass README encode and local review player.
bash "$tools/export-encore" quack-encore-v3
```

- **Picture** — Edit the chapter titles, captions, zooms, keystrokes, clicks and drags in `encore.py`. Times are absolute seconds. Coordinates are Quack logical pixels. `premiere.py` draws title animation, stars, captions, framing and branding. `water.py` supplies the pond and duck animation.
- **Sound** — Edit the chords, patches, Encore hook, drums and mix in `score.py`. The picture mix adds a reprise to the Lily Hop form for 68 bars at 120 BPM. `encore.py` places the hums and accents. The score derives typing and mouse cues from the picture. See `audio/cues.json` for sample positions and `audio/one-shots/` for isolated sounds. Use the five instrument and effects stems for an external mix, and put the result in `audio/mix.wav`.
- **Cache** — Use a dedicated `chunks/` per cut. For a picture change at 88–95 seconds run `REDO=1 FILM=premiere bash "$tools/render" 88 96` before exporting. Both bounds are multiples of four. For global changes set `REDO=1` on the export. Sound-only changes reuse all picture chunks.
- **Output** — Use a new basename per revision. The exporter checks both timelines and the sound kit, decodes the README version and enforces a strict 10,000,000-byte ceiling. Keep the master for future edits.

## Source material

Use the selected `shots/` PNGs from this production. The drag sequences are named `tabs`, `glide` and `tear`, with consecutive frames starting at zero and a final `End` shot. See [capture instructions](README.md#capture-another-take) for retakes. The new split, terminal, workspace, project, preference and Git footage uses private X displays and disposable repositories. The SSH folder is a disconnected example. The four extension inserts come from the QuackEditor Format, Quackie, Codex and Issues extension screenshot assets.

The recording environment sets a plain `$` prompt for every local shell. Check both panes before exporting. Use `localPrompt`, `localEcho1` through `localEcho10`, `localOutput` and `localSplit` for the terminal sequence. The exporter refreshes both terminal segments when the captures change.

The variable fonts are [Gluten](https://github.com/google/fonts/tree/main/ofl/gluten) and [Nunito](https://github.com/google/fonts/tree/main/ofl/nunito). Put the original TTFs in `fonts/gluten.ttf` and `fonts/nunito.ttf` with their OFL notices. The compositor uses weight 860 and slant −4 for Gluten, and weight 800 for Nunito.
