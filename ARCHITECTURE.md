# Quack task map

Paths default to `cmd/quack/`, one Go package (`main`). Each row starts at the owner of the behavior and follows its dependencies. Read the matching row and its named functions first. Tests usually sit beside the owner as `<stem>_test.go`. Paths beginning with `cmd/`, `internal/`, `docs/` or `.github/` are repository-relative.

```sh
# From the repo root, find a row, then print just one Go method.
rg -in 'paste|clipboard' ARCHITECTURE.md
sed -n '/^func .* paste(/,/^}/p' cmd/quack/clipboard.go
rg '^func Test' cmd/quack/clipboard_test.go
```

| Task | Start here |
|---|---|
| Launch, existing window, welcome, idle CPU | [Lifecycle](#lifecycle) |
| Typing, undo, large files, Unicode, binary | [Documents](#documents) |
| Shortcut, command, Vim, Emacs, mouse, dialog | [Input](#input) |
| Tabs, drafts, save, project tree, SSH | [Files](#files) |
| Find, replace, quick open, jump | [Search](#search) |
| Paint, fonts, scrolling, minimap, settings | [Display](#display) |
| Syntax, language support, hover, diagnostics | [Languages](#languages) |
| Git status, diff, history, checkout, branches, sync, conflicts, search, blame, stage, restore, commit | [Git](#git) |
| Desktop integration, builds, tests, performance | [Delivery](#delivery) |

**State ownership** — `app.go` defines `app`, the live UI and coordinator for one window. It embeds the project `session` from `state.go`. A session owns tabs and project geometry. A tab can exist without a loaded `document` (`edit.go`). A document holds cursors, history and roots of immutable piece trees (`buffer.go`). Use `a.doc()` for editing. It hides the underlying session document during Git review.

## Lifecycle

| Symptom or change | Read in this order |
|---|---|
| CLI, startup, first frame | `start.go` locks the OS thread → `main.go` `run` parses flags → `newApp` → `ui.go` `render`. `launch.go` handles detached launches and readiness with `launch_posix.go` or `desktop_windows.go`. Use `./quack -trace .` for foreground timing. |
| Folder/file opened twice, wrong tab | `main.go` `openProjectContext` → `activation.go` `forwardFile` probes ancestor session locks for files. `state.go` `openSession` handles project ownership. `listenForRaise` → `native.go` `postRaise` → `main.go` `evRaise` and `openRequestedFile`. Check `activation_test.go` and `reopen_test.go`. |
| Welcome, switch project, recents | `main.go` `loadWelcome`, `loadProject`, `returnToWelcome` manage transitions. `welcome.go` owns chooser events and async opening, `welcome_remote.go` the SSH form, `recent.go` recent locations and draft discovery. `pond.go` emits welcome shapes, `pond_motion.go` computes motion, `native.go` draws them. |
| Project window size, placement, first frame | `native.go` `showProject` / `showWelcome` → `restoreFrame` → `present`. `scale.go` calculates bounds. Wayland keeps compositor placement. See `window_x11.h` for synchronized resize, `window_windows.h` for offscreen drawing before resize, `titlebar_darwin.m` for AppKit frame changes and `redraw_darwin.go` for focus changes, exposure and live resizing inside SDL's event wait. During a Mac drag, `resize_darwin.m` presents the GL frame via IOSurface in the same AppKit transaction as the resize. The first regular swap removes that temporary view. |
| Stalls, stale results, idle wakeups | `main.go` `runProject` calls `app.go` `tick` to poll workers and advance animations, gates `paintFrame` on the scroll clock, then drains up to 64 events. Check `wait`, `scrollClock.timeout` and `inputTimeout` for the next wakeup. Signals and Git peer requests call `native.go` `postWake` to interrupt an idle wait without raising the window. A completed job may also need `a.paint` set. In `native.go`, `window.next` uses the SDL wait for [one-time shader compiler cleanup](docs/linux-memory.md#what-changed) after a quiet interval. |
| Restart with a new build | `restart.go` `restartWindows` finds sockets listed in the `windows` state directory. `listenForRestart` queues a `restartRequest` with the quit signals → `quitFor` → normal shutdown → `relaunch.start`. Detached windows spawn a new process, foreground ones replace themselves. `restartedView` restores focus and minimized state. |
| Quit, signal, failed switch | `runProject` waits for outstanding file operations and Git jobs, remembers geometry and calls `app.store`. Failed persistence keeps the project open. Check deferred worker shutdown there and session cleanup in `state.go` `close`. |

## Documents

| Task | Owner and handoff |
|---|---|
| Open huge file, wrong line count | `edit.go` `loadNamedDocument` → `buffer.go` `openSource`, binary sampling and initial page index. For a newly displayed document `ui.go` `render` starts `indexResults` after present. `app.tick` → `edit.go` `pollIndex`, `installIndex` → pending jumps. Background tabs and commands can start indexing earlier. |
| Byte lookup, memory, widths | `buffer.go` `source` supplies pages or inserted text. `tree` pieces reference those ranges. `splice`, `split` and `join` copy the edited path so history, searches and saves can retain old roots. `piece.cut` measures short ASCII fragments directly. `withLeft` and `withRight` share unchanged line widths across revisions. Check `prefix`, `lineOffset`, `xy`, `offset` for byte ↔ row/cell conversion, `walk` and `stream` for bounded reads. |
| Edit or undo | `edit.go` `typeText` / `erase` → `applyCarets` / `apply` → tree replacement, cursor and revision updates. `appendKey` combines adjacent ASCII keystrokes into short immutable pieces within an undo group. See `snapshot`, `history`, `dirty` for undo and saved-root identity. `app.go` `editDone` closes stale comparisons/hunks, keeps previews, reveals the caret, records last edit and schedules checkpoint/search. |
| Multiple cursors, paste order | `edit.go` cursors store byte Anchor/Head, last caret is primary. `many.go` indexes, packs and bulk-replaces while preserving creation order. `cursor_commands.go` adds cursors and splits/pastes lines. `clipboard.go` owns copy/cut, line fallback and paste indentation. Profile registers live in `keyboard.go`. |
| Selection or line transform | `selection_tools.go` handles selection undo, subwords, expansion, occurrences, rectangles and indent conversion. `line_commands.go` computes touched ranges and transforms lines, `line_tools.go` filters lines, `indent.go` detects indentation and supplies units. `selection.go` paints spans. |
| Unicode, split character | `emoji.go` indexes grapheme boundaries and cell widths, `text_runs.go` steps display units and draws shaped clusters, emoji and operators. `hebrew.go` maps logical cells and caret edges to the painted Hebrew runs for drawing and hit testing. Check both cursor boundaries and measured cells in `buffer.go`. |
| Binary/hex | `buffer.go` `binarySample` → `edit.go` `binary` → `hex.go` grid, offsets, ASCII pane, byte selection, navigation and overwrite. `file_find.go` separates typed hex from searched bytes. |

## Input

| Task | Owner and handoff |
|---|---|
| Missing or doubled keystroke | `input.h` `pollInput` translates SDL3 events → `native.go` `window.next` → `main.go` dispatches key and text separately → `keyboard.go` `key`, `typed`, `skipText`. After special cases, profiles get first chance before `keys.go` `regularKey` / `regularText`. Test both event paths. |
| Vim/Emacs in editor or fields | `keyboard.go` `syncKeyboard`, `profileKey`, `profileText`, `editTarget`, `fieldChanged` route by focus. `vim.go` handles modes, operators and repeat, `vim_motion.go` parses motions/text objects. `emacs.go` handles movement, kill/yank and incremental search. Check `keyboard_test.go` across focus changes. |
| Add command or change binding | `commands.go` command IDs, `commands` table, `available`, `commandKey`, `runCommand`. Follow existing actions into `keys.go` `shortcutAction` or `navigate`. `command_palette.go` filters, lays out and handles pickers. `quick_actions.go` owns recent commands, tab switching, test-file switching, word completion and pinning. |
| Dialog, text box, pointer | `keys.go` `form`, `modalKey` select the target. `input.go` handles single-field editing/history. `dialogs.go` shares layout, hit testing and actions. `mouse.go` `mouse`, `dialogMouse`, `editorRegion`, `selectionAt` route clicks and drags. Check the owning widget for local handlers. |
| Snippets, macros | `snippets.go` loads templates and snippets.json, expands fields and tracks placeholder edits. `macros.go` records operations, saves macros.json and replays via `app.tick`. Capture starts in `keyboard.go`. |

## Files

| Task | Owner and handoff |
|---|---|
| Tab open, preview, close | `app.go` `openMode`, `keepPreview`, `activate`, `showTab`, `removeTab` → `state.go` `loadTab`, `loadFrom`, `capture`. `tabs.go` owns strip geometry and drawing, `tab_transition.go` animated widths and reveal, `tab_drag.go` reorder/autoscroll, `tab_menu.go` context actions. See `preview_test.go`, `tabs_test.go`. |
| Unsaved changes after restart | `state.go` `stateHome`, `sessionDir`, `openSession` locate session.json. `app.editDone` schedules a checkpoint after 450 ms → `app.tick` → `startCheckpoint`, `persist`. Follow `diff` → stored deltas → `locate`, `recover` on load. See `TestAutomaticRecovery` in `workflow_test.go`. |
| Explicit save, external change | `save.go` queues immutable tab snapshots, `finishSave` reconciles with live tabs. `state.go` `document.save` → `save_disk.go` `writeFile` checks disk identity, preserves metadata and redirects linked readers before an in-place write. `app.go` `checkDisk`, `checkTab` on refocus → `ui.go` missing/conflict panels. See `missing_test.go`. |
| Sidebar, create, rename, copy, delete | `app.go` `rebuild`, `listLocal` → `ui.go` `drawSidebarPane`. `tree_menu.go` serves tree and editor menus. `tree_naming.go` handles inline names. `file_commands.go` creates entries and transfers selections. Moves use `app.go` `startMove` / `finishMove` and `state.go` `renamed`. `duplicate.go` and `trash.go` own copy and trash jobs. |
| Filesystem differences | `files_posix.go` / `files_windows.go` implement locks, shared reads, background commands and replacement. For exclusive moves check `files_linux.go`, `files_bsd.go` (Darwin/FreeBSD), Windows or `files_link.go` (NetBSD/OpenBSD) with `files_flags.go`. Linux can exercise the fallback via `-tags bsdrename` and `files_link_linux.go`. |
| Remote project | `main.go` `openProjectContext` → `ssh.go` `parseSSH`, connection multiplexing and request/reply calls → embedded `ssh.py` on the host. Trace list/stat/load/save/search on both sides. `download.go` asks before a large file is downloaded, then `sshProject.fetch` runs in the background on its own connection. The tab owns the job. `app.tick` polls it. `remote_wait.go` keeps the window responsive during other requests, replays input afterwards and refreshes in the background when the window regains focus. `call` is for the window thread, `exchange` for workers. Session and tab handling stay in the editor. |

## Search

| Task | Owner and handoff |
|---|---|
| Find/replace within file | `keys.go` `find` → `file_find.go` query/history, scan cancellation and `pollScan`. `matching.go` compiles matching options and returns original byte spans. `search.go` scans tree windows, including boundary matches. Check `file_find_test.go` and `matching_test.go`. |
| Project results, stale hits, quick open | `locations.go` `searchChanged` → `app.go` `scheduleSearch`, `runSearch` → `search.go` `searchProject` (ripgrep plus dirty trees) or `quickSearch` (filename subsequence) → `app.go` `drain`, `jump`. `addResult` keeps files in `comparePaths` order, whichever search finds them, after `quickRank` for Quick Open. `search_regexp.go` compiles regular expressions, scans lines and translates patterns for ripgrep and `ssh.py`. `folder_search.go` limits search and the file tree to one folder. `search_progress.go` controls visible batches, scrollbar and spinner, `ui.go` draws the sidebar and `search_view.go` its result rows, excerpts and match preview. |
| Go to line/path, back/forward | `locations.go` parses paths and positions, defers unindexed targets through `goTo`, `finishJump`, `land`. `navigation.go` stores lightweight locations and switches tabs. `commands.go` steps results and matches brackets. `project_commands.go` steps across files and builds file pickers. |
| Local outline | `symbols.go` `symbolRules`, `scanSymbols`, `showSymbols` scan declarations for the picker independently of LSP. |

## Display

| Task | Owner and handoff |
|---|---|
| Frame cost, blinking, overlay order | `caret.go` `paintFrame` chooses between full rendering and replay. `ui.go` `render` branches to welcome, settings or project. Project draws sidebar, tabs, review/code, status, overlays and popups. `paint.go` clips and batches quads, caches glyphs and flushes → `native.go` GL upload, draw and present. |
| Word wrap, input and reflow | `editor_strategy.go` dispatches typing, navigation, hit tests, selection, reveal and painting. `wrap_mode.go` binds the handlers from the global default and project-relative file overrides. The plain editor keeps source coordinates. `wrap_lines.go` measures breaks and stores sparse checkpoints. `wrap_layout.go` maps source lines through Git alignment to visual rows. Each wrapped document or split view owns its cache. `wrap_input.go` handles boundary affinity and advances exact jumps in bounded steps from `app.tick`. See `wrap_draw.go`, `wrap_minimap.go`, `wrap_patch.go` and `wrap_merge.go` for the different views. |
| Editor text, alignment, stale colors | `code.go` `codeView` selects visible content → `rows.go` `drawCodeRow` caches glyph rows → `code.go` `styledCodeText`. Inspect `rowKey` if a change appears only after scrolling. `guides.go` paints indentation, `gutter.go` maps expanded diff rows, `app.go` `codeX` / `codeRight` set bounds. |
| Fonts, ligatures, DPI | `fonts.go` discovers and loads faces. `shape.go` handles native shaping and emoji, `text_runs.go` groups display units. `scale.go` converts logical/pixel geometry, `dpi_linux.go` / `dpi_other.go` supply Xft DPI behavior. `native.go` `updateDPI` and `ui.go` `render` handle scale changes. |
| Page movement, smooth scroll, drag | `keys.go` `navigate` and `mouse.go` feed `scroll.go`. Start at `pageStep` / `scrollPage` for paging, `scrollAt` for targeting, `animateScroll` for motion, `scrollList` for shared geometry. `app.go` `reveal` keeps the caret visible. `scroll_arrow.go` handles held arrows. Check `scroll_test.go`. |
| Minimap | `minimap.go` tracks edits, samples lines and rasterizes asynchronously. For wrapped text, `wrap_minimap.go` counts visual rows on the worker and publishes the row heights and texture together. Git comparisons use `git_revision_rows.go` for row alignment and share one texture across both panes. Without room for the overview, `drawSplitMarks` puts the change marks beside the scrollbar. `app.tick` polls results. `minimap_view.go` positions the panel, viewport and Git marks. Check `native.go` `uploadMap` for GPU transfer and `mouse.go` for interaction. |
| Settings, defaults, reset, theme | `preferences.go` owns defaults, settings.json, validation and `applyPreferences`. `settings.go` handles controls and changes, `settings_view.go` draws them. `themes.go` supplies palettes, `surfaces.go` rounded shapes, lighting and shadows. |
| Clear caches | `settings_cache.go` resets derived window data and starts disk cleanup. `git_avatar.go` serializes removal with thumbnail writes. `app.tick` polls completion and requests a fresh paint for visible authors. |
| Window chrome and icons | `titlebar.go` shares layout and hit regions with native dragging, handles logo gestures, double-click maximize and buttons. `status.go` owns file/cursor info, branch and indentation controls. `icons.go`, `keyboard_icons.go`, `logo.go` build UI masks and window branding. |

## Languages

**Local syntax** — `languages.go` chooses a profile shared by editor, minimap, status and Markdown fences. `syntax.go` caches multiline state and handles HTML/CSS. `lexer.go` classifies words and spans. Follow `go_syntax.go` for Go type positions, `rust_syntax.go` for Rust calls, `c_syntax.go` for C and C++ declarators and template calls, `python_syntax.go` for Python names and calls, `python_string.go` for formatted strings, `javascript.go` for JS/TS context, `jsx.go` for tags versus type arguments and `markdown.go` for fences. `lexer.go` `modToken` handles go.mod and go.work, and `sumToken` handles go.sum. Test in `languages_test.go`, `syntax_test.go` or the corresponding language's test file.

**Draft declarations** — `draft_names.go` scans up to 64 KiB of the current draft once per revision. `c_names.go`, `python_names.go` and `rust_names.go` collect language-specific hints. Equal name tables keep their identity so cached glyph rows survive unrelated edits.

**Go conversions** — `go_types.go` scans a bounded set of local sibling files for package type names in the background. `app.go` schedules the scan on tab activation and disk refresh, and `save.go` refreshes it after saves. `codeSyntax` supplies the immutable names to both plain and wrapped rows so `syntax.next` can distinguish conversions from calls. The scan runs independently of LSP.

**Optional LSP** — `lsp.go` lazily launches `cmd/quack-lsp/` in the project directory. The editor and helper exchange newline-delimited JSON over stdio using `internal/lspbridge/bridge.go`. The helper speaks JSON-RPC to an external language server. Helper filenames below are relative to `cmd/quack-lsp/`.

| Task | Editor | Helper |
|---|---|---|
| Server selection, startup, timeout | `lsp.go` `helperPath`, `start`, `receive`, `exchange`, `stopLSP` | Shared `lspbridge.Language` → `main.go` `languageFor`, `serve`, `query`. Keeps the latest server warm for up to five idle minutes. `rpc.go` handles framing and calls, `process_unix.go` / `process_windows.go` child lifetime. |
| Server status and controls | `lsp.go` separates server events from replies. `tickDiagnostics` publishes them to the UI. `status.go` routes clicks and keys to the language menu in `lsp_status.go`, which draws the label, shows process details and handles retry and the global LSP switch. | `main.go` reports the launched command, process ID, startup, failures and idle exit through `lspbridge.ServerStatus`. `rpc.go` captures a bounded startup error log. |
| Definitions, references, rename | `lsp.go` `lspSnapshot`, `queryLSP`, `lspOffset`, `lspLocations`. `lsp_rename.go` reviews and prepares all edits before changing drafts. | `protocol.go` initializes, syncs workspace/drafts, maps URIs, definitions and workspace edits. Check UTF-16 server positions against editor byte offsets. |
| Hover content vs wrapping | `lsp_hover.go` schedules, discards stale results and handles pointer, copy and links. `lsp_hover_layout.go` measures, wraps and draws runs. | `hover.go` parses Markdown into text and byte-indexed style runs, `mdn.go` supplies JS references. |
| Diagnostics | `lsp_diagnostics.go` synchronizes revisions and draws squiggles. `lsp.go` separates reports from ordinary replies. | `diagnostics.go` tracks draft versions and handles published and pulled diagnostics. |
| Semantic colors | `lsp_semantic.go` sends visible lines against a synced revision, checks `semanticCall` and updates rows. Check `rows.go` for cache reuse. | `semantic.go` negotiates range/full tokens, applies deltas and converts to line-relative UTF-8 byte spans. See both packages' semantic tests. |

## Git

| Task | Owner and handoff |
|---|---|
| Wrong badge, branch or changed files | `git.go` `readGitStatus`, `parseGitStatus`, `pollGit` → `git_tree.go` filtered rows, `ui.go` sidebar and `status.go` branch. `git_watch_linux.go` uses inotify to skip periodic scans for up to a minute on quiet local trees. Explicit refreshes and trees without watch coverage keep using Git directly. `project_commands.go` navigates changes. |
| History graph and full history search | `status.go` → `git_history.go` snapshots HEAD and branch tips, streams graph pages and polls results. `git_history_search.go` runs a separate cancellable walk of those tips for each query, keeping the original graph and scroll position. Regaining window focus reloads the commits through `refreshHistory`, which keeps the focus, query, selection and scroll position. Searches and refreshes wait in `gitHistory.pending` behind the previous rows until their first page arrives or `historyHold` passes. `git_history_view.go` draws and hit-tests both lists. `git_history_scroll.go` sizes the graph and its horizontal scrollbar independently of the commit labels. |
| Commit tooltips | `git_history_hint.go` builds the card from a history row and tracks movement between the two. `datetime.go` and `datetime_darwin.m` format the commit timestamp in the system locale. The card shares wrapping, scrolling, text selection and copy controls with `lsp_hover.go` and `lsp_hover_layout.go`. |
| Git author avatars | `git_avatar_view.go` draws initials or circular atlas tiles for visible rows in history, inspection and blame. `git_avatar.go` owns the per-window request limit, deduplication and disk cache. `app.tick` polls completions. `git_avatar_remote.go` resolves GitHub and Gravatar images only in remote mode. `preferences.go` cancels work on mode changes. |
| Inspect commits, compare branches or revisions | `chooseHistory` inspects the clicked commit. `git_inspector.go` loads parents and metadata, reuses `git.go` `readStaged` for raw changes, then loads just the selected file. `git_range.go` holds the selected IDs, resolves the merge base or tips and tracks both paths for file comparisons. |
| Checkout | `git_sync.go` `syncBar` and the command palette open `git_checkout.go` `pickBranch`, which reads `historyRefs` independently of graph pages. The graph's **Checkout** action calls `checkoutHistory`. Both go through `requestCheckout` for pending drafts → `save.go` `finishSave` if needed → `git_stage.go` worker → `finishCheckout` refreshes tabs and tree. |
| Branch actions and sync controls | `git_sync.go` `syncRead` captures the worktree, operation, refs, upstream and independent Push destination. `pollSync` refreshes local state for both Git sidebars. `previewSync` uses the inspector and range views. `git_branches.go` validates names, checked-out branches and remote settings. |
| Git loading indicators | Each operation sets its own 100 ms deadline. After polling results, `app.tick` calls `git_progress.go` `pollGitProgress` to reveal pending messages and schedule the next wakeup through `inputTimeout`. |
| Fetch, progress and credentials | `git_transfer.go` runs manual and opt-in background transfers. `settings.go` sets the interval. `start.go` handles Git's askpass invocation using a private socket. `command_palette.go` masks the reply. Background jobs never request input. |
| Push, publish and remote deletion | `git_push.go` holds the review, pins the destination and checks ancestry for ordinary pushes. `git_push_receipt.go` records the intended ref change in the common repository's state directory. A read of the server ref resolves an interrupted Push. |
| Pull, merge or rebase | `git_pull.go` `planPull` checks the whole worktree and affected drafts. `integrate`, `advanceIntegration` and `recordOutcome` follow the actual operation state. `git_conflicts.go` reads index stages, `git_renames.go` groups competing names and `git_merge_editor.go` owns the independent result, caret and scroll. |
| Stash & Pull | `git_stash.go` captures selected files and affected drafts before stashing. `git_restore_layers.go` verifies each pending write and restores the index, disk and unsaved buffers in order. `git_stash_test.go` covers the separate versions and interrupted writes. |
| Write coordination and restart | `git_recovery.go` `withRepo` serializes writers by common Git directory. Worktree changes contact overlapping project windows through `activation.go`. Per-worktree recovery records live under `quack/git-sync` in the state directory. `main.go` protects the UI during writes. Run `go test ./cmd/quack -run TestSync` for disposable-repository tests. |
| Shared Git diff | `git_revision.go` owns the preview, pane names and document lifetime. `git_review.go` `snapshotComparison` builds two read-only documents outside the session. `git_revision_rows.go` aligns rows independently of source offsets. `git_revision_view.go`, `code.go` and the minimap draw both panes. `diff_view.go` owns the Unified, Split and Gutter choice, automatic layout and the temporary tab for files from a commit or the index. `DiffLayout` and `GitGutter` store an explicit choice. |
| File history and restore | `tree_menu.go` → `git_file_history.go` `streamFileHistory` follows a path from HEAD. `git_revision.go` compares a revision with the live draft and restores files or blocks. See `git_file_history_test.go`. |
| Blame | `git_blame.go` `tickBlame` debounces the caret or visible range and keys Git's incremental results by path, HEAD and draft root. `code.go` draws annotations and records click targets. `mouse.go` rechecks them on release before opening the original commit, path and line. |
| Gutter, removed lines, restore | `git_diff.go` `diffKey`, `readHunks`, `pollDiff` → `gutter.go` markers and expanded rows. `restore.go` recomputes against the selected Git blob and restores to the draft. See `restore_test.go`. |
| Compare tabs/files | `compare.go` `startCompare`, `compareText`, `stepDifference` produce and navigate a bounded patience diff. `app.editDone` invalidates it. |
| Stage, unstage or restore a change | `git_diff.go` feeds the index and draft to `git_working.go`, which maps picked lines and blocks to source coordinates and restores into the draft. `git_review.go` loads staged and deleted files. `git_menu.go` captures the selected comparison. `git_stage.go` checks the snapshot and hunk ranges, coordinates saves and updates the index. |
| Commit | `git_commit.go` handles message input and `submitCommit` → `git_stage.go` `commitStaged`, `pollGitJob` → status refresh. |

## Delivery

- **Build and install** — Root `Makefile` builds both binaries with `make`, stamps the commit hash as the version and restarts open windows. Linux uses system SDL3 when available. `scripts/build-sdl3.sh` builds shared SDL3 for the Linux fallback and for Linux and NetBSD releases. `.github/gui/package.py` puts it in `quack-libs/` beside the executable and checks the loader path. `go.mod` and `go.sum` pin Go dependencies. See the [installation guide](docs/install.md) for native prerequisites and [guide](docs/guide.md) for user behavior. `make install-desktop` invokes `desktop.go` with embedded `share/applications/quack.desktop` and hicolor artwork. `assets/icons/quack/` contains the platform exports and embedded app images. `logo.go` uses the color glyph atlas for the title bar and welcome screen.
- **OS services** — `desktop_xdg.go`, `desktop_darwin.go`, `desktop_windows.go` supply folder picker, external open, trash and ripgrep discovery. Native helpers include `picker_windows.c`, `trash_windows.c`, `trash_darwin.m`. For SDL3/GL integration start in `native.go`, then `input.h`, `window_corners.h`, `window_x11.h`, `window_wayland.h`, `titlebar_darwin.m`, `corners_windows.c`, `gl_windows.c` or `touchpad_windows.c`.
- **Tests** — From root run `go test ./cmd/quack -run TestWorkflow` for project behavior or `go test ./cmd/quack-lsp` for helper tests. `make test` runs race tests, vet and Linux's `testdata/scroll_x11.c` check. Windows scroll simulation uses `testdata/scroll_windows.c`. For performance see `perf_test.go` benchmarks and opt-in `TestGPU` with a disposable `QUACK_BENCH` fixture.
- **Release and desktop tests** — `.github/workflows/` contains `release.yml`, `bsd.yml` and `interactive-debug.yml`. Under `.github/gui/`, `package.py` builds archives, `resolve.py` selects artifacts (tests in `test_resolve.py`), `run.py` unpacks and runs, `suite.py` defines scenarios, `drivers.py` drives input and capture, `summary.py` reports results. `mac_sign.py` signs the finished app and verifies it before and after ZIP packaging. See `bsd.sh`, `freebsd.sh`, `mac-libs.sh`, `mac-icon.json` and `mac.swift` for platform details. [GUI testing](docs/gui-testing.md) distinguishes native coverage from the `quackdiag` fallback (`diagnostic.go` replaces `start.go`).
