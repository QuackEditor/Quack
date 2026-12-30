# Terminal engine benchmark

Run on Linux from this directory. The nested module keeps the comparison dependency out of the editor and helper builds.

```sh
go build -o /tmp/termbench .
export GOMAXPROCS=2
for engine in xterm-go termemu; do
  for work in one eight redraw; do
    /tmp/termbench "$engine" "$work"
  done
  for work in codex viewport damage; do
    /tmp/termbench "$engine" "$work" /path/to/recording
  done
done
```

Record only disposable sessions. The input file contains a little-endian uint32 byte count followed by the raw PTY output for each read. Repeat until EOF. Captures can contain private text and are excluded from the repository. No captured command is executed.

Each invocation uses a fresh process. CPU time includes user and system time during replay. Peak RSS includes the process, Go runtime and input fixture. Heap is measured after GC while the engine is still live. Allocated bytes include temporary objects. Rendering work here means reading styled text through each engine's own API. It excludes Quack drawing, IPC and GPU time.

## Linux amd64 results

Medians from five alternating runs, Go 1.27.5, Core i7-6500U, 100 columns by 30 rows. The Codex CLI 0.171.0 recording contains 659 reads (45,459 bytes) while typing, using the slash menu and resizing with an offline provider. No request was submitted. Replay uses a fixed grid, preserving the bytes and read boundaries without the original pauses or resize events. Each process runs the capture 100 times. Times and allocation counts are per replay. Peak RSS is for the process.

| Workload | Engine | Wall ms | CPU ms | Peak RSS MiB | Heap MiB | Allocated KiB |
|---|---|---:|---:|---:|---:|---:|
| codex | xterm-go | 1.41 | 1.41 | 6.62 | 2.11 | 18.19 |
| codex | termemu | 1.75 | 1.76 | 7.12 | 0.78 | 18.92 |
| viewport | xterm-go | 8.93 | 8.96 | 6.62 | 2.11 | 18.19 |
| viewport | termemu | 4.09 | 4.66 | 10.04 | 0.78 | 2097.18 |
| redraw | xterm-go | 60.57 | 61.07 | 10.62 | 3.27 | 4.02 |
| redraw | termemu | 27.90 | 28.08 | 11.00 | 3.59 | 2472.33 |
| one | xterm-go | 298.00 | 327.21 | 150.75 | 133.84 | 135942.86 |
| one | termemu | 133.69 | 145.04 | 31.00 | 24.88 | 21898.42 |
| eight | xterm-go | 428.40 | 462.49 | 150.75 | 133.84 | 135942.86 |
| eight | termemu | 570.71 | 623.02 | 122.25 | 114.92 | 114112.59 |
| damage | xterm-go | 2.47 | 2.49 | 6.62 | 2.11 | 18.19 |
| damage | termemu | 2.16 | 2.26 | 9.81 | 0.78 | 510.75 |

- **codex** parses the capture with no viewport reads.
- **viewport** also reads all visible text and colors after each chunk. This deliberately stresses the renderer API.
- **damage** reads the rows reported by each library. The engines report different ranges. termemu returned about 2,248 rows per replay and xterm-go about 3,213. These are native access costs, not identical rendering operations.
- **redraw** parses 1,000 full screens with cursor positioning, colors and line erases.
- **one** and **eight** fill 100,000 retained rows with 80 styled characters in one or eight color runs. Both check history length.

termemu used less CPU for damaged rows and full redraws. Its history footprint grows with the number of style changes. xterm-go allocated less during redraws and used less CPU on the eight-run workload. The raw capture is local, so a new recording will give different results.

## Reflow and viewport stability

Run `/tmp/termbench xterm-go resize 100000` and `/tmp/termbench termemu resize 100000`. Repeat with 10000. Both start at 100 × 30 with enough capacity to avoid eviction. Each 80-cell ASCII line begins with a unique number and has eight alternating green and yellow spans. The test switches to 55 columns and back three times. It checks row counts and samples six complete numbered lines, including all 80 color positions, after every change.

Medians in milliseconds from three cycles. View time includes resize and reading the 30 rows at the anchor. All rows time includes the view and forcing every logical line to reflow. CPU covers the whole operation. Peak RSS includes full materialization and earlier resizes in the process.

| Lines | Engine | Width | View ms | All rows ms | CPU ms | Peak RSS MiB |
|---:|---|---:|---:|---:|---:|---:|
| 10,000 | xterm-go | 55 | 39.75 | 39.76 | 40.90 | 44.97 |
| 10,000 | termemu | 55 | 0.11 | 52.05 | 57.55 | 34.23 |
| 10,000 | xterm-go | 100 | 18.40 | 18.40 | 19.48 | 44.97 |
| 10,000 | termemu | 100 | 0.11 | 29.53 | 45.05 | 34.40 |
| 100,000 | xterm-go | 55 | 304.37 | 304.37 | 306.61 | 399.54 |
| 100,000 | termemu | 55 | 0.11 | 506.18 | 581.01 | 284.03 |
| 100,000 | xterm-go | 100 | 159.29 | 159.30 | 160.29 | 399.66 |
| 100,000 | termemu | 100 | 0.09 | 334.83 | 459.20 | 289.15 |

xterm-go reflows the whole history eagerly. Its default viewport kept the same physical row, moving the top from source line 50,000 to 25,000. A marker on the first row tracked source line 50,000. A follow-up test placed a second marker on its continuation. Widening disposed that marker.

termemu leaves viewport positioning to the host. A stored ScrollID plus cell 55 located the same text through every reversal, alternating between part 1 column 0 and part 0 column 55. The view result assumes the host already knows the ID. It excludes computing scrollbar extent. The Quack helper benchmark measures the additional indexing and encoding work.
