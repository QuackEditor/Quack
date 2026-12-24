# Editor comparison

These scripts produce the [benchmark image](../../docs/quack-benchmark.png) and the results in [Performance](../../docs/performance.md). They compare Quack with Sublime Text, Zed and VSCodium on Linux.

- `compare.py` runs each editor on a private Xvfb display with a fresh profile and prints one JSON record per trial.
- `results.jsonl` holds the published trials.
- `checks.json` holds the pass or fail marks for the image, entered by hand.
- `render.cjs` draws the image from both files.

## Run the trials

You need Python 3.9, `xvfb-run`, `xauth`, `xdotool`, `xclip`, `xwininfo`, ImageMagick and Mesa's lavapipe Vulkan driver. Set `ZED_BIN` or `CODIUM_BIN` if those editors are not in the default paths in `compare.py`. Use the `zed-editor` executable, not the `zed` launcher.

From the repository root:

```sh
make
python3 scripts/benchmark/compare.py ./quack --rounds 5 --cases startup startup128 > startup.jsonl
python3 scripts/benchmark/compare.py ./quack > ram.jsonl
python3 scripts/benchmark/compare.py ./quack --dir /path/on/ssd --storage SSD > ssd.jsonl
python3 scripts/benchmark/compare.py ./quack --rounds 1 --cases hard meta bom mixed
python3 scripts/benchmark/compare.py ./quack --rounds 1 --cases languages conflict --shots shots
```

Run timing trials one at a time on a quiet machine. A case that an editor fails is not repeated, so exit status 1 is normal: VSCodium stops at 10,000 cursors. Judge `languages` and `conflict` from the screenshots.

`swap_in` and `swap_out` count memory pages swapped during a trial, and `load` is the one-minute load average. Rerun trials with heavy swapping when memory allows.

`startup` and `startup128` launch each editor once to prepare its profile, then time a second launch. `spread` makes 10 edits through a 128 MiB file. `flushed_ms` is when a save by Quack or Zed was on disk. The script flushes Zed's files itself.

## Draw the image

Put the new trials in `results.jsonl` and update `checks.json`. The renderer expects three completed trials per editor, case and storage, and five for the startup cases. The large numbers are geometric means of all completed cases. Editor versions and notes are written in `render.cjs`.

Install [sharp](https://sharp.pixelplumbing.com/) where Node can find it, plus the Inter and JetBrains Mono fonts. Pass the Quack version to print:

```sh
node scripts/benchmark/render.cjs 6109fea
```

## About the published results

Trials marked `superseded` are not in the image. The first 128 MiB startup trials queued a save every 20 ms, which made Zed swap and Sublime Text fall behind, so we spaced out the saves and repeated them. In one later Zed trial, two of those repeated saves overlapped and Zed asked whether to overwrite the file, so we replaced it.

We later reran the single-edit SSD case in all four editors with Quack `c63f560`, three rounds each, and marked the 12 earlier trials `superseded`.
