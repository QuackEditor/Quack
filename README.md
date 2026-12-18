# QC · QuickCode

A small Go code editor for Linux. Click a file in the tree to open it. Type in the top left field to search the project. Press `Esc` to return to the same tree position.

## Build and run

Use Go 1.21 or newer with cgo, a C compiler, pkg-config, SDL2, X11 development headers, OpenGL 3.3 and ripgrep. On Ubuntu with Go already installed, the build and run commands are

```sh
sudo apt install build-essential pkg-config libsdl2-dev libgl-dev libx11-dev ripgrep
make
./qc .
./qc /path/to/project
./qc /path/to/file.go
```

With a file argument, its parent becomes the project. QC restores the last session for that folder. Only one instance can own a project's session at a time. Use `-maximized` or `-fullscreen` before the path to change the window size. Use `-trace` to see the GPU name, drawable size, scaling and timings through the first buffer swap.

## Editing

| Action | Shortcut |
| --- | --- |
| Open by file name | Ctrl+P, arrows, Enter |
| Search project contents | Ctrl+Shift+F, arrows, Enter |
| Find in file | Ctrl+F, Enter for the next match |
| Replace in file | Ctrl+H, Tab to replacement, Enter to replace, Ctrl+Enter for all |
| Go to line | Ctrl+G |
| Rename a file or folder | Right-click in the tree, or F2 for the current item |
| Add a cursor | Alt+click |
| Select the next occurrence | Ctrl+D |
| Copy, cut, paste, select all | Ctrl+C, Ctrl+X, Ctrl+V, Ctrl+A |
| Undo and redo | Ctrl+Z, Ctrl+Shift+Z or Ctrl+Y |
| Indent, unindent, toggle line comments | Tab, Shift+Tab, Ctrl+/ |
| Next or previous tab | Ctrl+Tab, Ctrl+Shift+Tab |
| Save one or all | Ctrl+S, Ctrl+Shift+S |
| Close tab | Ctrl+W or middle-click |
| Leave a search or collapse selections | Esc |
| Refresh files and check for disk changes | Ctrl+R |
| Review unresolved edits | Ctrl+Shift+R |
| Scroll horizontally | Shift+wheel or horizontal trackpad scroll |
| Zoom code or reset | Ctrl+=, Ctrl+-, Ctrl+0 |
| Quit and keep drafts | Ctrl+Q or close the window |

Drag the divider to resize the sidebar. A blue dot marks an unsaved tab. Project search uses case-sensitive literal text. It follows ripgrep's default ignore rules for disk files and searches open drafts directly, including those in ignored files. Refine the query if it reaches 3,000 matches. Quick open uses a subsequence match on file paths.

## Scaling and fonts

QC uses the desktop's Xft DPI on X11, including GNOME text scaling. It also accounts for the ratio between SDL window units and OpenGL pixels. Glyphs are rasterized at the target resolution. Restart after changing desktop DPI, or set a scale for one launch with `QC_SCALE=1.5 ./qc .`. Code zoom is separate and saved per project.

Set `QC_FONT` to a monospace TTF file to override the default. QC looks for JetBrains Mono in the user font directory, then DejaVu Sans Mono, then the built-in Go Mono. Layout uses one cell per Unicode code point and four per tab. Complex scripts, wide characters and combining marks may not align. Highlighting uses lightweight line-local rules.

## Drafts and recovery

Project state lives under `$XDG_STATE_HOME/qc` (by default `~/.local/state/qc`). It contains tab paths, selections, scroll positions, expanded folders and a compact record of outstanding edits. It can contain private code. QC checkpoints edits periodically and writes the session again on normal exit.

When an original changes, QC tries to relocate each edit using the surrounding text. Ambiguous changes stay in the log and block saving that file. Review them with Ctrl+Shift+R. You can copy the inserted text, insert it at the current selection or discard that pending change. The log cannot restore an entire deleted original. Restore a missing file at its old path and reopen the project to recover it.

Save writes to a temporary file in the same directory, flushes it and replaces the original after checking for external changes. This requires free space for the new contents. Replacement preserves ordinary permission bits but can break hard links and does not preserve extended attributes. File writes run in the background. Edits made during a save stay in the draft until the next save. QC waits for outstanding writes when you quit.

## Verification

Run `make test` for race-checked unit and integration tests plus Go vet. The optional GPU test creates a visible fullscreen window. It needs a hardware-accelerated desktop and approximately 1 GiB of scratch space for a synthetic project with 10,000 files, seven million lines of code and a separate single-line file.

```sh
scratch=$(mktemp -d)
QC_GENERATE_FIXTURE="$scratch/project" go test -run '^TestGenerateFixture$' -count=1
QC_BENCH="$scratch/project" go test -run '^TestGPU$' -count=1 -v
```

The benchmark reports time through buffer swap, frame intervals during search and resident memory on Linux. Check the renderer name to distinguish hardware from software rendering. The benchmark leaves the generated project in the scratch directory for repeat runs.
