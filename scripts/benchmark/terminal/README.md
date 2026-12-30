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

## Split panes with Quack and go-libghostty

This Linux benchmark uses Quack's current termemu adapter, including its live reflow, history index and frame generation. The alternative uses [go-libghostty](https://github.com/mitchellh/go-libghostty/tree/cb560b30038f9965470cd7726b39745d3175c80f) with its pinned native library. The script overlays one test onto `cmd/quack-term` with a temporary module file. Neither shipping binary depends on Ghostty.

Build on Linux x86-64 with Go, Python 3, pkg-config, a C compiler and Zig 0.17.1. From this directory run

```sh
work=$(mktemp -d)
git init -q "$work/ghostty"
git -C "$work/ghostty" fetch --depth 1 https://github.com/ghostty-org/ghostty.git eab9d18bcf61cf4899616fdc6ece62db7914f26d
git -C "$work/ghostty" checkout -q FETCH_HEAD
(cd "$work/ghostty" && zig build -Demit-lib-vt -Demit-xcframework=false -Dtarget=x86_64-linux-gnu -Dcpu=native -Doptimize=ReleaseFast --prefix "$work/native")
CGO_CFLAGS="-O2 -g -I$work/ghostty/include" PKG_CONFIG_PATH="$work/native/lib/pkgconfig" ./build-panes.sh "$work/panes"
export GOMAXPROCS=2
for config in '1 10000' '8 10000' '16 10000' '8 2000'; do
  set -- $config
  for engine in termemu ghostty ghostty termemu termemu ghostty; do
    ENGINE=$engine PANES=$1 LINES=$2 "$work/panes" -test.run='^TestPaneBench$' || exit 1
  done
done
```

Each process starts with 100 × 30 panes and the same numbered 80-cell lines with eight alternating green and yellow spans. Both have enough history capacity to retain the input at 55 columns. The benchmark uses memory-backed input and processes panes sequentially. Quack produces its normal changed runs with overscan. Ghostty updates its render state and scans packed visible cells, without converting them into Quack runs. This measures native viewport access for each backend. It excludes shell launch, PTY syscalls, IPC and GPU drawing.

- **Fill** creates and populates all panes, including the first frame.
- **Drag** moves one divider in five-column steps from 100/100 to 55/145 and back twice. With one pane only the first width changes.
- **All** alternates every populated pane between 55 and 100 columns for 12 steps.
- **Split** halves one pane, opens a new pane with a prompt, reads both frames, closes the new pane and restores the original width. It repeats 12 times, rotating the parent.
- **Anchor** checks whether the midpoint line number remains at the top after four width changes. This is outside the timings. The test also checks the number of rows before the prompt at both widths.

CPU is process user plus system time per step. RSS includes native memory, Go, and the shared input fixture, measured after forcing Go to release idle memory. Peak RSS is the process high-water mark to date. Each timing sample includes the viewport read.

### Pane results on Linux amd64

Core i7-6500U, Go 1.27.5, two Go scheduler threads, Zig ReleaseFast. Each cell is the median of three fresh processes. Timings show wall time / CPU time in milliseconds. Wall time is the nearest-rank p50 and CPU time is the mean within each run. RSS is after filling all panes. Peak covers all timed phases.

| Panes | Lines each | Engine | Fill ms | RSS MiB | Peak MiB | Drag ms | All ms | Split ms |
|---:|---:|---|---:|---:|---:|---:|---:|---:|
| 8 | 2,000 | termemu | 103.93 / 123.04 | 30.0 | 38.9 | 0.30 / 0.34 | 1.22 / 1.38 | 0.31 / 0.35 |
| 8 | 2,000 | ghostty | 26.89 / 27.67 | 23.5 | 27.5 | 3.17 / 3.49 | 15.11 / 15.94 | 3.45 / 3.54 |
| 1 | 10,000 | termemu | 79.21 / 87.07 | 23.8 | 31.4 | 0.33 / 0.37 | 0.43 / 0.44 | 0.81 / 0.86 |
| 1 | 10,000 | ghostty | 20.82 / 22.12 | 19.8 | 25.3 | 7.29 / 7.65 | 6.76 / 7.52 | 10.01 / 11.58 |
| 8 | 10,000 | termemu | 611.77 / 712.42 | 111.7 | 134.1 | 0.80 / 0.87 | 2.44 / 2.71 | 0.67 / 0.71 |
| 8 | 10,000 | ghostty | 154.84 / 159.25 | 75.5 | 89.1 | 13.42 / 13.99 | 58.28 / 60.52 | 10.57 / 12.23 |
| 16 | 10,000 | termemu | 1121.37 / 1299.97 | 213.1 | 244.4 | 0.60 / 0.63 | 5.54 / 5.50 | 0.71 / 0.80 |
| 16 | 10,000 | ghostty | 323.99 / 339.94 | 139.4 | 166.0 | 13.76 / 14.21 | 116.58 / 119.15 | 9.78 / 10.41 |

With 16 populated panes, Ghostty used 35% less resident memory after fill and loaded the fixture 3.5 times faster. Quack's termemu adapter took about 1/23 as long per divider step and 1/14 as long per split cycle. Divider p95 was 0.94 ms for termemu and 17.30 ms for Ghostty. Both retained the expected row counts and kept the sampled line at the top in all 24 processes. This check covers a line start. Positions inside a wrapped line were outside its scope.
