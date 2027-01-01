# Performance

With local history off, Quack was **3.16× as fast as Sublime Text**, **16.27× as fast as Zed**
and **16.06× as fast as VSCodium**. Each figure is the geometric mean of the speedups over completed
tests. Sublime Text and Zed completed all 14. VSCodium completed 10 because it stops at 10,000 cursors by default.

We tested Quack [`e0a1e698`](https://github.com/QuackEditor/Quack/commit/e0a1e698), Sublime Text 4215,
Zed 1.33.0 and VSCodium 1.143.17232 with generated files and fresh profiles on Linux. We checked the saved bytes
before calculating speedups. The separate Timeline comparison below is excluded from these averages.

[![Startup, RAM disk, SSD and Timeline save times for four Linux editors](quack-benchmark.png)](quack-benchmark.png)

- **Startup → edit** runs from launching the app with a file until the first typed character is saved. We typed and
  saved repeatedly from the moment the window appeared, less often as time passed. Each editor had already
  opened the file once with the same profile. The chart shows the median of five starts.
- **Edits and saves** run from the first keystroke after the file opened until the editor closed or renamed the
  output file. The chart shows the median of three runs on a RAM disk and three on an SSD. The 10-edit test jumps to
  lines spread evenly through a 128 MiB file.
- **SSD speedups compare when each save was on disk.** Sublime Text and VSCodium flush the file before their time
  stops. For files of 4 MiB or more on ext4, Quack puts the new file in place first and keeps the original beside it until the
  flush finishes. If the power fails in between, Quack checks the file the next time it opens a project and restores
  the original if the new one is incomplete. "Saved" still appears only after the flush. Zed does not flush the file,
  so we flushed it right after each save.
- For one edit in the 128 MiB file with 128-byte lines on SSD, Quack’s median was **169.7 ms** until
  the new file appeared and **5,079.2 ms** until the flush finished. Sublime Text took **5,574.6 ms**.
- Zed has no default Linux shortcut for splitting a selection into lines, so we bound one. We also turned off
  its updates, telemetry and project trust prompt. It adds a missing final newline on save, which we accepted in the
  single-line test.
- All editors ran under Xvfb with software rendering on a Core i7-6500U with 8 GB of RAM. Editors that
  draw with the GPU may do better on a real display. Some Zed and VSCodium runs on the largest files
  also swapped memory, which adds to their times.

The [scripts and raw results](../scripts/benchmark/README.md) are in the repository.

## Timeline saves

We inserted one character at the start of each file on the SSD. Each time is the median of three runs
from the first keystroke until the editor closed or renamed the file. Background history writes and
deferred disk flushes can finish later. Small differences can fall within run-to-run variation.

| File | Local history | Quack | Sublime Text | Zed | VSCodium |
| --- | --- | ---: | ---: | ---: | ---: |
| 8 KiB | Off | 61.3 ms | 52.1 ms | 37.0 ms | 147.7 ms |
| 8 KiB | On | 62.0 ms | Unsupported | Unsupported | 177.3 ms |
| 8 MiB | Off | 66.6 ms | 295.5 ms | 89.9 ms | 583.1 ms |
| 8 MiB | On | 82.7 ms | Unsupported | Unsupported | 593.8 ms |

We set the local history file size limit to 16 MiB in Quack and VSCodium so both files qualified.
After each run we verified that history contained the exact edited bytes when enabled and no snapshots
when disabled. The tested Sublime Text and Zed builds lacked built-in local save history, so we ran
only the ordinary saves in those editors.

## Footprint

| Quack on Linux x86-64 | Executable | Warm startup | Private RAM | Resident RAM | Idle CPU (one core) |
| --- | ---: | ---: | ---: | ---: | ---: |
| 0.10.1 | 7.73 MiB | 182 ms | 72.5 MiB | 134.8 MiB | 0.50% |
| Before SDL3 ([`7cb7100`](https://github.com/QuackEditor/Quack/commit/7cb7100d09ebdac5238fbead026290259ffae989)) | 7.65 MiB | 176 ms | 63.5 MiB | 125.8 MiB | 0.05% |
| **0.11.0** | 10.11 MiB | 157 ms | 62.2 MiB | 123.2 MiB | 0.03% |

Most of the idle savings came from [releasing unused memory](linux-memory.md)
and skipping repeated Git scans in quiet Linux projects. The middle row shows
those changes with SDL2. Bundling SDL3 in 0.11.0 added 2.46 MiB to the Linux executable.

We built all three versions locally with Go 1.27.5 and release flags on
Ubuntu 24.04, using Xvfb and software OpenGL on a Core i7-6500U. Each opened
`cmd/quack/main.go` from the same clean 0.10.1 checkout in a focused 1190 × 790 window.

Warm startup is the median of 30 launches per build, rotating the order and
timing from invocation until the shell prompt returned after the first frame.
For each build, we let a separate window settle for 12 seconds, then sampled
memory once a second for a minute. RAM figures are medians. CPU is the average
over that minute, including child processes. Results vary with the graphics driver
and system load.

See the [benchmark commands](contributing.md#verification) for multi-cursor editing and large files.
