# Performance

On a Linux RAM disk, Quack applied **262,144 simultaneous edits and saved the file in 97 ms**.
Sublime Text took 524 ms and Zed 20.4 seconds. VSCodium stopped at its default limit of 10,000 cursors.

This comparison used Quack [`6ad6135`](https://github.com/QuackEditor/Quack/commit/6ad6135), Sublime Text 4215,
Zed 1.33.0 and VSCodium 1.143.17232 with generated files and fresh editor profiles.
Timing started with the first keystroke after the file opened and ended when the editor closed
or renamed the output file. We checked the saved bytes before calculating speedups.
The chart shows the median of three runs on a RAM disk and three on an SSD.

[![Quack, Sublime Text, Zed and VSCodium on Linux. For one edit and save in a 128 MiB file with 128-byte lines on a RAM disk, Quack was 3.70× as fast as Sublime Text, 8.20× as fast as Zed and 17.47× as fast as VSCodium. The SSD ratios were 1.02×, 0.13× and 1.98×, so Zed was faster there.](quack-benchmark.png)](quack-benchmark.png)

- **Zed was faster on the SSD for both 128 MiB files.** A system call trace showed that Zed does not
  flush the saved file to disk. Quack, Sublime Text and VSCodium do, which takes longer
  and protects the save if the power fails.
- **Quack has since become faster than Zed there.** For files of 4 MiB or more on ext4, it now puts the new file in place before flushing it
  and keeps the original beside it until the flush finishes. If the power fails in between, Quack checks the file
  the next time it opens a project and restores the original if the new one is incomplete. "Saved" still appears
  only after the flush. In a later three-run comparison on a busier machine, the 128 MiB file with 128-byte lines took
  202 ms in Quack and 1,179 ms in Zed. With 8-byte lines it took 152 ms and 6,556 ms. Zed swapped memory in some of
  those runs. The chart shows the earlier results.
- Zed has no default Linux shortcut for splitting a selection into lines, so we bound one. We also turned off
  its updates, telemetry and project trust prompt. It adds a missing final newline on save, which we accepted in the
  single-line test.
- All editors ran under Xvfb with software rendering on a Core i7-6500U with 8 GB of RAM. Editors that
  draw with the GPU may do better on a real display. Some Zed and VSCodium runs on the largest files
  also swapped memory, which adds to their times.

The [scripts and raw results](../scripts/benchmark/README.md) are in the repository.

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

See the [benchmark commands](guide.md#verification) for multi-cursor editing and large files.
