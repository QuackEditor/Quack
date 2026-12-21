# What occupies a fresh Quack window on Linux?

On an Intel HD Graphics 520 desktop, a fresh project window used **98.1 MiB of resident memory**. Linux counted 61.6 MiB of those pages as shared with other processes and 36.4 MiB as private. Charging each process its proportional share of shared pages gave Quack **60.2 MiB of proportional set size (PSS)**.

These are three ways of accounting for the same pages. Other applications running on the desktop affect the shared and private counts. Opening a second copy of the same editor left the first window at 98.3 MiB RSS but reduced its PSS from 60.5 to 48.4 MiB.

## Where the pages came from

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

**The welcome screen is a separate case.** It measured 105.6 MiB RSS. A heap profile attributed 4 MiB of live Go memory to the decoded 1024 × 1024 welcome image held by [`welcomeArt`](../cmd/quack/logo.go). The project measurements opened the file directly.

The Intel driver also reported 42.2 MiB resident for the graphics client in `/proc/PID/fdinfo`, including 20 MiB shared. At fullscreen the driver figure grew to 58.2 MiB while RSS stayed at 98.4 MiB. Count each `drm-client-id` once. Driver accounting can overlap process and compositor memory, so adding it to RSS would be misleading.

## Shader compiler experiment

The native heap grew by about 8.4 MiB when Mesa compiled the first shader. A tiny shader reproduced the allocation. In a separate build, calling `glReleaseShaderCompiler` after the first frame freed the compiler allocations, but glibc kept most of those pages resident. Calling `malloc_trim(0)` alone also left the heap close to 12.3 MiB. Combining both calls reduced it to 3.9 MiB.

Across three paired launches of that diagnostic build, median RSS fell from **98.39 to 90.07 MiB** and private memory fell from **36.47 to 28.16 MiB**. Each pair used the same delay after the first frame, 13 seconds for two pairs and 4 seconds for one. The two calls took **7.5–12.6 ms** on the window thread. Quack does not make these calls in normal builds. Before adopting this optimization, test first-input latency, later allocations and recompilation when switching projects on each supported driver.

## Repeat the fresh-window measurement

The runs used Quack at `8234eca` built with `make`, a clean checkout of `86de6a5` as the project, fresh settings and session data, X11, Mesa 25.2.8 and a 2021 × 1191 window at 1.70×. The three RSS readings ranged from 98.06 to 98.27 MiB. Compare runs with the same renderer, scale and window size.

From the repository root, run the following in a shell and leave the window idle. Close it once the measurements print. The temporary directory contains the isolated profile and a copy of the mappings.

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
