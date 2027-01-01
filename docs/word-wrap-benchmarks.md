# Word wrap performance

**Typing stayed near 56 frames/s with wrapping off or on.** With wrapping off, none of the measured input operations added allocations. Small timing differences varied between trials. With wrapping on, 50 open tabs retained another 609 KiB of Go heap in this workload. Zoom and compact patch scrolling showed the clearest additional costs.

Tests ran on a Linux system with an Intel i7-6500U, Intel HD 520, Mesa 25.2.8, X11, SDL 3.4.22 and Go 1.27.5. Quack presented a 2021 × 1191 pixel window at 1.70× with default fonts and isolated profiles. These are measurements of this desktop. The first launch, shader caches and display pacing can all affect individual frames.

## How to read the results

The tests use five pairs of fresh processes, with the original build first in odd rounds and second in even rounds. The longer input microbenchmarks use seven pairs. GPU, index handoff and project search include three additional pairs to investigate run-to-run variation, for eight in total. Each cell reports the median of the runs. Brackets give the smallest and largest run values. Changes compare medians. Frame timings run from the input handler through buffer swap. The 95th percentiles are computed within each run. They include refresh and compositor waits.

The original source was `fa35043`. The first matrix used `ee91b45` with wrapping off for the stock suite and the standalone idle measurements. The follow-up and three extra GPU pairs used `dc1c1bb` with identical benchmark hooks copied into a clean export of the original source. It repeated input, tab memory, and review measurements after removing nested dispatch from plain hit testing and reveal, and moving preference writes to the existing checkpoint writer. The giant-line test used `9267a61`, which includes the optimized breaker.

## Plain editor

| Input, ns per operation | Before | After off | Change |
|---|---:|---:|---:|
| Type and undo through editor | 23,703 [22,911–25,061] | 25,340 [23,507–26,901] | +1,637 (+6.9%) |
| Down and up | 2,027 [1,915–2,204] | 2,072 [1,946–2,255] | +45.00 (+2.2%) |
| Mouse hit | 847.0 [795.9–860.3] | 861.5 [829.4–891.8] | +14.50 (+1.7%) |
| Type and undo in document | 1,082 [1,023–1,237] | 1,147 [1,023–1,765] | +65.00 (+6.0%) |

Both builds allocated 17 times per editor type-and-undo pair, twice per down-and-up pair, zero times per mouse hit and nine times per document type-and-undo pair. The initial 100 ms mouse sample showed a 10.3% increase. After direct calls within the plain handlers, the longer sample showed 1.7% with overlapping ranges.

The 6.9% editor type-and-undo increase prompted a second comparison. Seven alternating one-second trials per build pinned to logical CPU 1 with `GOMAXPROCS=1` gave 26,145 ns before [25,210–26,942] and 26,070 ns after [25,723–37,020], a change of −75 ns (−0.3%). In separate CPU profiles, the existing `plainSummary` buffer function accounted for 66% and 64% of cumulative samples. The measurements do not establish an exact zero-cost dispatch.

## Input through presentation

The workload uses TypeScript with tabs, Greek, Hebrew and emoji. Each run includes 100 typing frames, 60 moves, 40 pointer selections, 24 paste or undo frames, 22 width changes, four zoom changes and 40 tab switches. **Off again** starts with a toggle on and off in the same process.

| Frame time, ms | Before | After off | Off change | Wrapped | Off again |
|---|---:|---:|---:|---:|---:|
| Typing | 12.31 | 12.60 | +0.286 (+2.3%) | 12.84 | 12.85 |
| Movement | 11.74 | 10.95 | -0.800 (-6.8%) | 13.38 | 11.61 |
| Drag selection | 13.28 | 12.95 | -0.336 (-2.5%) | 13.25 | 14.93 |
| Paste and undo | 12.36 | 13.34 | +0.976 (+7.9%) | 10.81 | 10.96 |
| Resize | 11.91 | 12.08 | +0.171 (+1.4%) | 13.01 | 12.47 |
| Zoom | 19.40 | 25.84 | +6.44 (+33.2%) | 41.20 | 18.67 |
| Tab switch | 14.19 | 12.86 | -1.33 (-9.4%) | 11.90 | 11.80 |
| Typing p95 | 36.04 | 34.67 | -1.38 (-3.8%) | 35.05 | 35.66 |
| Typing worst frame | 38.28 | 38.75 | +0.477 (+1.2%) | 39.05 | 39.28 |
| Enable | — | — | — | 53.46 | 51.26 |
| Disable | — | — | — | — | 10.20 |

Median typing throughput was 55.71 frames/s before, 56.19 with wrapping off, 56.65 with wrapping on and 56.17 after switching it off again. The median time of a typing frame rose 0.29 ms with wrapping off and its p95 fell 1.38 ms. The ranges of median typing times overlap. Zoom varied substantially with wrapping off, and consistently took about 41 ms with wrapping on.

The first enable happens immediately after the first frame, so it includes cold rendering work. Its median dropped from 93.80 ms in the initial matrix to 53.46 ms after the changes, including moving the session write off the input path. Disabling took 10.20 ms. These timings include presentation.

## Startup, files and search

| Time, ms | Before | After off | Change |
|---|---:|---:|---:|
| Startup | 269.6 [234.1–306.5] | 245.0 [234.9–348.5] | -24.61 (-9.1%) |
| Normal first frame | 26.00 [5.87–38.00] | 7.04 [4.31–31.77] | -18.96 (-72.9%) |
| 7 million lines first frame | 6.65 [4.55–29.46] | 17.52 [5.42–33.57] | +10.87 (+163.5%) |
| 500 MiB line first frame | 29.87 [4.78–32.83] | 22.21 [3.33–33.53] | -7.67 (-25.7%) |
| 5 GiB binary first frame | 3.38 [3.02–30.20] | 18.75 [2.76–37.56] | +15.37 (+454.9%) |
| 7 million lines index | 385.5 [360.1–921.6] | 395.0 [383.4–458.1] | +9.49 (+2.5%) |
| 500 MiB line index | 248.8 [228.8–271.7] | 251.7 [218.5–288.5] | +2.83 (+1.1%) |
| Index handoff after 128 edits | 3.95 [2.90–13.68] | 3.83 [2.94–7.22] | -0.121 (-3.0%) |
| Search 3,000 hits | 26.49 [16.95–30.21] | 24.47 [18.32–29.82] | -2.02 (-7.6%) |
| Search miss | 324.1 [304.0–392.8] | 315.1 [298.2–351.1] | -9.00 (-2.8%) |
| Search unsaved content | 296.0 [274.9–332.2] | 310.6 [278.3–651.3] | +14.55 (+4.9%) |
| 262,144 cursors | 92.64 [88.04–100.1] | 87.31 [83.85–96.55] | -5.34 (-5.8%) |
| Scattered batch edits | 26.18 [20.60–48.02] | 23.64 [18.05–30.80] | -2.54 (-9.7%) |

Click-to-first-frame results fell into two clusters around 5 ms and 25–30 ms, including for the unchanged binary grid. Three extra pairs still left large percentage differences between the medians. Startup and first-frame comparisons are inconclusive. The seven-million-line file scrolled at about 57 frames/s in both builds.

The separate pre-implementation run included a 6.37 s first launch. That unpaired sample is excluded from the table. The paired processes used the same fixture and warmed OS caches. The stock GPU workload opens each file from the sidebar, types during indexing, then types and undoes 20 times and scrolls for 180 frames under project search. The one-line control scrolls horizontally.

## Wrapped layout

With 520 logical pixels for the editor including the gutter and minimap, the 500 MiB JavaScript line produced 8,192,000 rows. The index stored 64,000 checkpoints. The first jump measured to the middle. The second continued from there. Warm jumps reused the checkpoints. These are five runs of each step through the first presentation after the exact byte was ready, excluding final scroll animation. The test drives work slices back to back. Normal event-loop waits can add time.

| Jump | Time in ms [range] | Work slices | Slice p95 in ms |
|---|---:|---:|---:|
| Midpoint | 295.1 [287.2–338.9] | 142 | 2.10 |
| End from midpoint | 295.0 [273.1–323.0] | 142 | 2.13 |
| Warm midpoint | 3.99 [2.51–8.43] | 0 | 0 |
| Warm end | 6.52 [2.13–29.83] | 0 | 0 |

The first implementation took 3.63 s and 3.48 s for those two halves in one exploratory run. For indexed ASCII without tabs the breaker can now search backwards from each row edge. Files with Unicode or tabs keep the general display-unit measurement.

| Vertical scroll during search | First frame, ms | Frames/s | p95, ms | Frames over 25 ms out of 90 |
|---|---:|---:|---:|---:|
| Normal | 8.75 | 55.94 | 34.58 | 38 |
| 7 million lines | 25.77 | 56.30 | 34.39 | 38 |
| 500 MiB line | 18.88 | 55.85 | 34.87 | 36 |

## Git and merge views

The test supplies a prepared 60-line replacement in memory and measures the first frame, four selections and 20 scroll positions per view. This excludes Git subprocess time. Result selection includes writing recovery data. First frames and selections have few samples and high variance.

| Frame time, ms | Before | After off | Off change | Wrapped | Off again |
|---|---:|---:|---:|---:|---:|
| Inline open | 2.02 | 2.18 | +0.159 (+7.9%) | 2.40 | 1.97 |
| Inline select | 11.88 | 9.86 | -2.01 (-17.0%) | 10.21 | 11.88 |
| Inline scroll | 12.70 | 12.62 | -0.083 (-0.7%) | 17.57 | 11.69 |
| Split open | 7.00 | 11.58 | +4.58 (+65.4%) | 24.09 | 11.86 |
| Split select | 18.32 | 13.55 | -4.78 (-26.1%) | 18.85 | 18.49 |
| Split scroll | 12.79 | 13.35 | +0.559 (+4.4%) | 13.81 | 14.49 |
| Compact open | 18.48 | 5.05 | -13.43 (-72.7%) | 10.97 | 9.65 |
| Compact select | 19.04 | 16.73 | -2.30 (-12.1%) | 15.48 | 17.73 |
| Compact scroll | 12.36 | 14.74 | +2.38 (+19.3%) | 19.70 | 13.32 |
| Merge open | 5.72 | 18.75 | +13.03 (+227.6%) | 5.40 | 21.25 |
| Merge select | 66.64 | 64.69 | -1.95 (-2.9%) | 71.81 | 87.58 |
| Merge scroll | 12.72 | 13.71 | +0.985 (+7.7%) | 13.86 | 14.06 |

Compact scrolling had a median frame time of 12.36 ms before, 14.74 ms with wrapping off and 19.70 ms with wrapping on. The corresponding p95s were 34.69, 33.98 and 33.16 ms. Median throughput fell from 59.45 to 55.31 and 52.26 frames/s. The run ranges overlapped. The tests do not rule out a slowdown in this view.

## Memory and idle CPU

| Memory, KiB | Before | After off | Off change | Wrapped | Off again |
|---|---:|---:|---:|---:|---:|
| 1 tab heap | 1,866 | 1,872 | +6.00 (+0.3%) | 1,852 | 1,876 |
| 1 tab PSS | 63,944 | 63,766 | -178.0 (-0.3%) | 64,166 | 63,721 |
| 10 tabs heap | 2,346 | 2,350 | +4.00 (+0.2%) | 2,457 | 2,355 |
| 10 tabs PSS | 64,119 | 64,016 | -103.0 (-0.2%) | 64,801 | 63,621 |
| 50 tabs heap | 4,469 | 4,472 | +3.00 (+0.1%) | 5,081 | 4,477 |
| 50 tabs PSS | 66,683 | 66,663 | −20 (<0.1%) | 67,986 | 66,255 |
| Back to 1 heap | 1,907 | 1,907 | 0 (+0.0%) | 1,916 | 1,914 |
| Back to 1 PSS | 65,207 | 65,537 | +330.0 (+0.5%) | 66,195 | 65,488 |

Each tab holds a 240-line file. Heap measurements follow a forced collection. PSS is proportional set size and includes native memory. After closing 49 wrapped tabs, the heap was 9 KiB above the original one-tab return measurement. The test reuses the remaining tab, which stays wrapped. File contents, the number of visited rows and viewport width all affect the cost.

Five additional process pairs opened a small file in fresh profiles. After a 14-second settling period, Linux process time was sampled for five seconds in the foreground and for five seconds after minimization. Median CPU was 0% in both states for both builds at this sampling resolution. The highest sample was 0.2%. Median foreground PSS went from 50,590 to 50,755 KiB and private memory from 26,564 to 26,716 KiB. These idle measurements cover the default unwrapped state. The extended tab exercise measured memory and frame times.

## Reproduce

Use the [fixture and editor tests](contributing.md#verification) in separate clean profiles. Copy the same `editor_perf_test.go` into the original source before compiling the comparison binary. The standalone binaries used `make`. The test binaries used `go test -c`. With `QUACK_BENCH` set to the generated project, repeat the following commands in alternating build order.

```sh
go test ./cmd/quack -run '^$' -bench '^BenchmarkScatteredEdits$' -benchtime=1x -benchmem
go test ./cmd/quack -run '^$' -bench '^BenchmarkCursorWorkflow$' -benchtime=5x -benchmem
go test ./cmd/quack -run '^$' -bench '^Benchmark(ExpandFolder|Pages|TypeUndo|IndentGuides|EditorHandlers|WebSyntax|LanguageSyntax|LanguageContext)$' -benchtime=100ms -benchmem
go test ./cmd/quack -run '^Test(GPU|IndexHandoff|ProjectSearchTiming)$' -count=1 -v
go test ./cmd/quack -run '^$' -bench '^Benchmark(EditorHandlers|TypeUndo)$' -benchtime=450ms -benchmem
QUACK_EDITOR_BENCH=plain go test ./cmd/quack -run '^TestEditorPerformance$' -count=1 -v
```

Use `QUACK_EDITOR_BENCH=wrapped` and `QUACK_EDITOR_BENCH=toggled` on the new editor. Run `TestWrapPerformance` with `QUACK_WRAP_BENCH=1` for the separate wrapped fixture. The last three cases require the new editor. To repeat the single-CPU follow-up on Linux, run the following command seven times per build in alternating order.

```sh
GOMAXPROCS=1 taskset -c 1 go test ./cmd/quack -run '^$' -bench '^BenchmarkEditorHandlers$/^typeUndo$' -benchtime=1s -benchmem -count=1
```
