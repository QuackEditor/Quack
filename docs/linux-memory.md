# What occupies a fresh Quack window on Linux?

On an Intel HD Graphics 520 desktop, a fresh project window settled at **59.2 MiB of resident memory** after idle cleanup. Almost all the reduction came from file-backed LLVM pages.

| Median per project window | Before (`a7f1e34`) | With LLVM cleanup |
| --- | ---: | ---: |
| Resident memory (RSS) | 96.1 MiB | 59.2 MiB |
| Proportional memory (PSS) | 61.4 MiB | 42.8 MiB |
| Private dirty memory | 22.2 MiB | 22.3 MiB |
| LLVM executable segment in RSS | 37.0 MiB | 0 MiB |

Each build opened `cmd/quack/main.go` from the same clean checkout of `a7f1e34` three times with fresh profiles. We read `/proc/PID/smaps` 13 seconds after the first frame on X11 with Mesa 25.2.8, a 2021 × 1191 window and 1.70× scale. Another Quack window shared LLVM during these runs, which affects PSS.

The same setup with the older `7cb7100` build measured 88.0 MiB RSS and 53.7 MiB PSS. Most of the growth through `a7f1e34` came from the Quack executable itself, whose resident pages grew from 7.3 to 12.8 MiB. Both builds already loaded LLVM.

## What changed

On this machine, Mesa loads LLVM even when Intel hardware draws the window. The existing idle worker now [releases clean LLVM code pages](../cmd/quack/compiler_linux.c) on Linux with glibc and an Intel Mesa renderer. It leaves software renderers such as llvmpipe alone.

The worker checks the executable segment with [Linux pagemap](https://docs.kernel.org/admin-guide/mm/pagemap.html). It skips the segment if the check fails or finds a private copy or a swapped page. It never touches writable segments or the loader’s relocated data. [`MADV_DONTNEED`](https://man7.org/linux/man-pages/man2/madvise.2.html) drops the pages from Quack’s resident set. The library stays loaded and Linux can bring pages back on demand. Other processes and the filesystem cache can still hold them.

We let the window reach idle cleanup before starting the workloads in `TestEditorPerformance` and `TestGPU`. The LLVM executable segment stayed at 0 MiB through typing, undo, resizing, opening 50 tabs, Git review and scrolling during project search. Median typing frames took 16.5–16.6 ms in both builds. With software OpenGL under Xvfb, llvmpipe kept its 53 MiB of LLVM code resident.

Cleanup only runs after the first frame and a quiet interval. Across 30 interleaved launches per build, median time to first frame went from 319 to 328 ms on the desktop and from 149 to 148 ms under Xvfb. Desktop timings varied from 273 to 577 ms.

### Earlier shader compiler and logo changes

| Window | Previous RSS (MiB) | RSS after cleanup (MiB) | Reduction (MiB) |
| --- | ---: | ---: | ---: |
| Project, 13 seconds after first frame | 98.3 | 89.8 | 8.5 |
| Welcome, 20 seconds after first frame | 105.6 | 90.5 | 15.1 |

Each figure is the median of three launches per build, comparing `7041950` with `81746d0`. Both used fresh profiles, X11, Mesa and 1.70× scale. The project window was 2021 × 1191 and the welcome window was 1460 × 1053.

After three seconds without input or explicit wakeups, [the window event loop](../cmd/quack/native.go) releases the shader compiler on the GL thread if the driver supports it. Cleanup runs on an idle timeout of at least 100 ms. The first WebView frame loads the editor shader with browser support and schedules another cleanup if the compiler was already released. It uses the existing SDL wait. On glibc, a worker calls `malloc_trim(0)` to return free pages. The project’s native heap fell from 12.29 to 3.86 MiB. The driver decides how much memory it can release.

The [welcome logo](../cmd/quack/logo.go) now uses a 512 × 512 export of the same SVG. The atlas can display up to 511 pixels. The shadow and color layers share one scaled image, which the editor drops when opening a project. Before compiler cleanup, welcome RSS at the first half-second sample fell from 105.56 to 98.93 MiB.

The measured builds paused the pond after 15 seconds without input. The pond now keeps moving while the welcome window has focus, so compiler cleanup can wait until the window loses focus or a project opens.

## Original memory breakdown

Before these changes, a fresh project window used **98.1 MiB of resident memory**. Linux counted 61.6 MiB of those pages as shared with other processes and 36.4 MiB as private. Charging each process its proportional share of shared pages gave Quack **60.2 MiB of proportional set size (PSS)**.

These are three ways of accounting for the same pages. Other applications running on the desktop affect the shared and private counts. Opening a second copy of the same editor left the first window at 98.3 MiB RSS but reduced its PSS from 60.5 to 48.4 MiB.

The table groups mappings in `/proc/PID/smaps` for the middle of three launches by RSS. Totals use unrounded values.

| Mapping | Resident MiB | Private MiB |
| --- | ---: | ---: |
| LLVM 20.1 | 44.08 | 6.60 |
| Mesa Gallium | 12.38 | 1.54 |
| Native process heap (`[heap]`) | 12.29 | 12.29 |
| Quack executable | 7.19 | 7.19 |
| Unnamed mappings, stacks and other special mappings | 5.83 | 5.82 |
| Other mapped files, including system libraries and fonts | 16.30 | 2.99 |
| **Total** | **98.07** | **36.44** |

**The graphics stack accounts for most of the RSS.** On this system Mesa's Gallium library links against LLVM even with Intel hardware rendering. A separate SDL program with no editor code went from 9.9 MiB after video initialization to 68.8 MiB after creating a hidden OpenGL window. Loading LLVM alone in a separate control process reproduced 44.0 MiB of LLVM mappings.

**The Go heap is small in this case.** A separate instrumented build retained about 1.7 MiB of Go objects after garbage collection. A heap profile attributed about 1.05 MiB to [loading fonts](../cmd/quack/fonts.go) and 184 KiB to the minimap raster. Those bytes are already included in the mapping totals. An empty project measured 96.6 MiB RSS. Opening the same file outside Git measured 97.0 MiB.

**The original welcome screen** measured 105.6 MiB RSS. A heap profile attributed 4 MiB of live Go memory to the decoded 1024 × 1024 welcome image held by the old global cache. The project measurements opened the file directly.

The Intel driver also reported 42.2 MiB resident for the graphics client in `/proc/PID/fdinfo`, including 20 MiB shared. At fullscreen the driver figure grew to 58.2 MiB while RSS stayed at 98.4 MiB. Count each `drm-client-id` once. Driver accounting can overlap process and compositor memory, so adding it to RSS would be misleading.

## Shader compiler experiment

The native heap grew by about 8.4 MiB when Mesa compiled the first shader. A tiny shader reproduced the allocation. In a separate build, calling `glReleaseShaderCompiler` after the first frame freed the compiler allocations, but glibc kept most of those pages resident. Calling `malloc_trim(0)` alone also left the heap close to 12.3 MiB. Combining both calls reduced it to 3.9 MiB.

Across three paired launches of that diagnostic build, median RSS fell from **98.39 to 90.07 MiB** and private memory fell from **36.47 to 28.16 MiB**. Each pair used the same delay after the first frame, 13 seconds for two pairs and 4 seconds for one. Running both calls on the window thread took **7.5–12.6 ms** in that experiment. This motivated moving the allocator work off the window thread.

## Repeat the fresh-window measurement

The original breakdown used Quack at `8234eca` built with `make`, a clean checkout of `86de6a5` as the project, fresh settings and session data, X11, Mesa 25.2.8 and a 2021 × 1191 window at 1.70×. The three RSS readings ranged from 98.06 to 98.27 MiB. Compare runs with the same renderer, scale and window size.

From the repository root, run the following in a shell and leave the window idle. For welcome, omit the file argument and increase the sleep to 20 seconds. Close the window once the measurements print. The temporary directory contains the isolated profile and a copy of the mappings.

```sh
make
scratch=$(mktemp -d)
XDG_CONFIG_HOME="$scratch" XDG_STATE_HOME="$scratch" ./quack -trace cmd/quack/main.go &
pid=$!
sleep 13
cat "/proc/$pid/smaps_rollup"
cp "/proc/$pid/smaps" "$scratch/smaps"
awk '/^[[:xdigit:]]+-[[:xdigit:]]+ / {
         name = $0
         sub(/^[^ ]+ +[^ ]+ +[^ ]+ +[^ ]+ +[^ ]+ */, "", name)
         if (name == "") name = "[unnamed]"
     }
     /^Rss:/ { rss[name] += $2 }
     END { for (name in rss) printf "%8.2f MiB  %s\n", rss[name]/1024, name }' \
    "$scratch/smaps" | sort -nr | head -20
echo "Profile and mappings saved in $scratch"
wait "$pid"
```
