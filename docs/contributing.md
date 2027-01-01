# Building and testing Quack

## Build and run

The editor and its tests live in [cmd/quack](../cmd/quack). On Linux, run `make` to build `./quack`, the optional [language server helper](user/servers.md) `./quack-lsp` and `./quack-ext` for [extensions](user/extensions.md) and HTTPS downloads. `quack-ext` also renders [extension WebViews](user/views.md#webviews).

Quack links SDL3 dynamically. On Linux, Make uses the system development package (`libsdl3-dev` on Ubuntu 26.04 and newer) when pkg-config can find it. Otherwise Make downloads and verifies SDL 3.4.22 and builds a shared library under `.sdl3/`. Keep that directory with the checkout. For a standalone installation, see the [archive instructions](user/install.md#unix-install).

On Linux, run `make` once before opening the checkout in an editor. Go commands and `gopls` look in `.sdl3/` and then the standard compiler paths. For a custom SDL3 installation, Make uses pkg-config automatically. Pass `-tags=sdl3pkgconfig` to direct Go commands or set it in the language server’s build flags to use pkg-config too.

For a Linux build, use Go 1.27 or newer with cgo, a C compiler, pkg-config, SDL3, Wayland client, X11, Xext, XInput, HarfBuzz and FreeType development headers, OpenGL 3.3 and ripgrep. On Ubuntu with Go already installed, the build and run commands are

```sh
sudo apt install build-essential pkg-config cmake curl libasound2-dev libpulse-dev libgl-dev libegl-dev libx11-dev libxext-dev libxi-dev libxrandr-dev libxcursor-dev \
  libxfixes-dev libxss-dev libxtst-dev libwayland-dev libxkbcommon-dev libdbus-1-dev libibus-1.0-dev ripgrep xdg-utils \
  libharfbuzz-dev libfreetype-dev libglib2.0-dev fonts-noto-color-emoji fonts-firacode fonts-dejavu-core fontconfig libglib2.0-bin
make
./quack
./quack .
./quack /path/to/project
./quack /path/to/file.go
```

### NetBSD and OpenBSD

Use the amd64 or arm64 system compiler and Go with cgo. Install the OS development and X11 sets, including the X headers, fonts and OpenGL libraries. Run Quack in an X session with OpenGL 3.3 and a monospace font. Fontconfig provides font discovery, ripgrep provides project search, and `xdg-open` uses your desktop’s file associations. Install Git for change markers and GLib for `gio trash`.

On **NetBSD 11.1**, install the X sets `xbase`, `xcomp`, `xetc`, `xfont` and `xserver`. With pkgsrc binary packages configured for amd64 or aarch64, run as root

```sh
pkg_add go pkgconf cmake gmake curl harfbuzz ripgrep dejavu-ttf xdg-utils glib2 git
```

The SDL3 binary package for NetBSD 11 lacks OpenGL support. From the repository root, build a local copy with GLX and set the library paths in your regular user’s shell.

```sh
export PATH=/usr/pkg/bin:/usr/X11R7/bin:$PATH
export PKG_CONFIG_PATH=/usr/pkg/lib/pkgconfig:/usr/X11R7/lib/pkgconfig
sh scripts/build-sdl3.sh
export PKG_CONFIG_PATH="$PWD/.sdl3/lib/pkgconfig:$PKG_CONFIG_PATH"
export CGO_LDFLAGS="-Wl,-rpath,$PWD/.sdl3/lib"
```

On **OpenBSD 8.0**, include Xenocara and the compiler sets during installation. Run as root

```sh
pkg_add go sdl3 harfbuzz ripgrep xdg-utils glib2 git
```

On either system, run these commands from the repository root as your regular user. `GOTOOLCHAIN=local` uses the packaged Go compiler.

```sh
export GOTOOLCHAIN=local
pkg-config --modversion sdl3 x11 gl harfbuzz freetype2
fc-match monospace
go test ./cmd/quack -run '^Test(NativeFileOperations|Rename|Move|InlineRename|Duplicate|Workflow)'
go build -trimpath -ldflags="-s -w" -o quack ./cmd/quack
./quack -trace .
```

## Verification

Run `make test` for race-checked unit and integration tests plus Go vet. It splits the editor's tests between processes, two per CPU core up to 16 by default. Set `QUACK_TEST_JOBS=4` to choose their number, or leave it empty to use one process.

To measure editing with 1 to 262,144 cursors, run the following command. It reports splitting, typing, Undo, looking up cursors for 40 visible rows and reopening a draft in microseconds. The viewport measurement excludes drawing. Bytes allocated cover the entire workflow.

```sh
go test ./cmd/quack -run '^$' -bench '^BenchmarkCursorWorkflow$' -benchmem -benchtime=5x
```

The optional GPU test creates a visible fullscreen window. It needs a hardware-accelerated desktop and approximately 1 GiB of scratch space on a filesystem that supports sparse files. The project includes 10,000 small files, a normal source file, seven million lines of code, a separate single-line file and a sparse 5 GiB binary.

```sh
scratch=$(mktemp -d)
QUACK_GENERATE_FIXTURE="$scratch/project" go test ./cmd/quack -run '^TestGenerateFixture$' -count=1
QUACK_BENCH="$scratch/project" go test ./cmd/quack -run '^TestGPU$' -count=1 -v
```

The benchmark reports startup and click-to-view times through buffer swap. It scrolls, types and undoes edits during indexing, then measures 20 keystrokes and 180 scrolling frames during project search for each file. A zero overlap count means no background indexing was observed. Slow frames exceed 25 ms. Resident memory is measured on Linux. Check the renderer name to distinguish hardware from software rendering. The benchmark leaves the generated project in the scratch directory for repeat runs.

See the [word wrap measurements](word-wrap-benchmarks.md) for before-and-after results. To repeat them, reuse the fixture above. The first test measures typing, movement, selection, resizing, zoom, tab switching and Git views in an isolated project. Set `QUACK_EDITOR_BENCH` to `plain`, `wrapped` or `toggled` (on and then off). The second test measures vertical scrolling during search and exact jumps into the 500 MiB line.

```sh
QUACK_EDITOR_BENCH=wrapped go test ./cmd/quack -run '^TestEditorPerformance$' -count=1 -v
QUACK_BENCH="$scratch/project" QUACK_WRAP_BENCH=1 go test ./cmd/quack -run '^TestWrapPerformance$' -count=1 -v
```

For a fresh window, see [Linux memory measurements](linux-memory.md) for a breakdown of resident, shared and private memory and a way to repeat the measurement.

## Releases

Linux and BSD archives include a `quack/share` tree for packagers. Install it under the same prefix as `bin/quack` so the desktop can find `quack.desktop` and the hicolor SVG and PNG icons. The packaged launcher runs `quack` from the desktop’s `PATH`. Windows builds embed a multi-size icon in `quack.exe` for Explorer and shortcuts. The macOS bundle includes the layered icon and a legacy `.icns` file.

The [test workflow](../.github/workflows/tests.yml) runs the Linux test suite on x86-64 for pull requests and pushes to `main`, with the SDL3 package of Ubuntu 26.04. When tests pass on the current commit of `main`, the [release workflow](../.github/workflows/release.yml) checks all commits since the latest published release. A `feat` or breaking change raises the minor version. A `fix`, `perf` or `revert` raises the patch version. Other types alone don’t start a release. Existing tags reserve their numbers, including those from older failed builds.

The workflow builds a candidate version into native archives for Linux, macOS, Windows, FreeBSD, NetBSD and OpenBSD. The [desktop tests](gui-testing.md) check the unpacked applications and report any limits on native input or capture. The workflow also installs the Linux `.deb` and `.rpm` packages in clean Ubuntu, Debian and Fedora containers.

Only after every platform passes and all packages are present does the workflow generate notes and publish the tested commit. [Free AI Release Notes](https://github.com/pacnpal/free-ai-release-notes) summarizes changes since the last published release using the `OPENROUTER_API_KEY` repository secret, which sends the commit messages, author names, file names and pull request titles to OpenRouter. If that fails, the workflow uses the commit list. [Release Changelog Builder](https://github.com/mikepenz/release-changelog-builder-action) adds a **Contributors** section that credits the author of each merged pull request, apart from the maintainer and bots. The release includes all twelve archives, the Linux packages and their SHA-256 checksums. The workflow then points the website at the new version and opens a pull request for the [package recipes](../packaging/README.md). The recipe pull request merges automatically once its checks pass.

If a build fails, no tag or draft is created. Re-run the failed jobs or let the next successful build include the missed changes. To release a version by hand, push a tag such as `v0.11.0`. That leaves a draft for you to review and publish, without updating the website or recipes. While Quack is below 1.0, breaking changes don’t start 1.0.0. To change that, update the [version rules](../.github/gui/release.py).

## Checks for maintainers

These are focused regression tests for the stated behavior. They cannot establish that every access path is safe.

| Boundary | Examples |
| --- | --- |
| Project privacy | [`TestRestrictedProjectLaunch`, `TestRestrictedProjectTools`, `TestTerminalClipboardPrivacy`](../cmd/quack/project_privacy_test.go) cover startup, runtime restrictions and clipboard opt-in. [`TestIsolatedDefaultStorage`](../cmd/quack-ext/host_test.go) checks storage separation. |
| Project file reads and storage | [`TestProjectFiles`, `TestProjectPermissionChecks`, `TestProjectStorageIsolation`](../cmd/quack-ext/host_test.go) cover file scope, required permissions and separate storage namespaces. The [file reader](../internal/localfile/file.go) uses [Go's directory-relative file API](https://go.dev/blog/osroot). |
| Installation and executable grants | [`TestExtensionInstall`](../cmd/quack/extension_install_test.go), [`TestDynamicExecApproval`](../cmd/quack/executable_test.go) and [`TestLSPProjectApproval`](../cmd/quack/lsp_trust_test.go) cover approval, updates and project scope. |
| WebViews | [`TestWebViewOfflineLoader` and `TestWebViewRendererAPIs`](../cmd/quack-ext/webview_quack_test.go) exercise the production `quack` build tag. [`TestBackgroundRestart` and `TestUninstallStopsBackground`](../cmd/quack/web_background_linux_test.go) cover Linux worker lifetime. |
| Credentials and network | [`TestAccountWrites`](../cmd/quack-ext/accounts_test.go), [`TestAPIKeyBoundaries`](../cmd/quack-ext/api_keys_test.go), [`TestHTTPImage`](../cmd/quack-ext/images_test.go) and [`TestInlineHintKeyApproval`](../cmd/quack/inline_hints_test.go) cover confirmation, endpoints, redirects and revocation. |
| Terminal | [`TestTerminalProtocol`](../cmd/quack-term/engine_test.go) checks clipboard behavior. [`TestTerminalWorld` and `TestTerminalRemoteWorld`](../cmd/quack/world_test.go) cover hidden tabs and local versus remote restoration. |
| Editor privacy | [`TestMarkdownImageLayout`](../cmd/quack/markdown_image_test.go), [`TestAvatarLazyLoadingAndPrivacy`](../cmd/quack/git_avatar_test.go) and [`TestSettingsClearCaches`](../cmd/quack/settings_cache_test.go) cover image consent, local avatars and retained drafts. |

If you see access you did not authorize, [report it privately](../SECURITY.md#report-vulnerabilities-privately). Use sample files and fake credentials.

## Write an extension

[Build your first extension](https://quackeditor.com/extensions/docs/getting-started/) with the bundled `quack-ext` helper. The [developer documentation](https://quackeditor.com/extensions/docs/) covers the editor API, testing and distribution. The [Markdown sources](https://github.com/QuackEditor/extensions/tree/main/docs) live with the registry.

## Publish an extension

Follow the [publishing guide](https://quackeditor.com/extensions/docs/publishing/) to prepare a release and submit it to the directory.

### Share a Git repository

For a direct install, [share your Git URL](https://quackeditor.com/extensions/docs/publishing/#share-a-git-url).

## Sidebar actions and output

With API 11, set `views.results.icon` in `quack.json` to a built-in symbol such as `"flask"` or a packaged transparent PNG such as `"assets/toolbar.png"`. Quack displays the image at 18 logical pixels. The top-level `icon` remains the artwork for Settings.

A view provider can return up to 12 header buttons from `buttons()`. Each button names a declared command and a built-in icon. Quack uses the command title as the default tooltip and moves actions that don't fit into **…**. Call `views.refresh("results")` when the button state or rows change. Use stable IDs across refreshes and answer `items` with just the children of the requested parent. Set `expandable: true` on branches. Quack can open one `expanded: true` branch per list automatically and respects manual collapse.

With API 13, set `openOnClick: true` on an expandable item to run its `open` handler when the user clicks the label or presses Enter. The arrow still expands and collapses children. Use `await ctx.open("cart_test.go", { symbol: "TestCart" })` to jump to a declaration in that file. Quack checks the project path and looks up the exact name in the current draft.

Commands can write to named channels in **Output** beside **Problems**. This handler runs a declared program named `check` and keeps its log separate from the summary.

```ts
const report = ctx.output("Report")
await report.replace("Checking…")
await report.show()
await ctx.output("Log").clear()
const result = await ctx.exec("check", undefined, { output: "Log" })
await report.replace(result.code ? "\x1b[31mCheck failed\x1b[0m" : "\x1b[32m✓ Passed\x1b[0m")
```

`exec` copies captured output to **Log** on completion and returns plain text to the extension. For incremental output, await `append(text)` in batches. `replace(text)` starts a report at the top. Both accept a second argument with `path` and optional `position` to link lines to a project file. Writing does not open the panel or change the selected channel.

Output accepts Unicode and ANSI SGR colors, bold, dim, italic and underline. Styles reset between writes. Use `ctx.showPage({ title, markdown })` for a finished Markdown document. Each channel retains up to 1 MiB of text, 10,000 lines and 16,384 style changes during the project session.
## WebViews
In local projects, API 7 extensions can open a packaged page in the right sidebar or an editor tab. [Ombrine](user/views.md#webviews) renders the page in a separate `quack-ext` process. Click the icon beside **×** in the heading to move the page to a tab or dock it on the right. You can keep several WebView tabs open at once, including different views from the same extension. Opening the same view again reveals or moves it. Switching tabs and docking preserve the page, its draft and any running program. The right sidebar holds one WebView. Move it to a tab or close it before docking another.

With API 14, add `"sidebar": true` to a command that opens a WebView on the right, for example `"commands": { "chat": { "title": "Open Chat", "sidebar": true } }`. The empty right sidebar lists the command beside the extension’s `icon`. Selecting it runs the usual command with project approval. Its handler still calls `ctx.showWebView("chat")`. Leave the flag off commands that open tabs.

A WebView can also own one interactive program. The project approval lists its command. The program runs in the project directory with your account's access. The extension can send it input and read its output. Closing the page, reloading extensions or revoking permission ends the program.

For extension authors, declare `"webviews": { "chat": { "title": "Chat", "entry": "dist/chat.html" } }` in `quack.json`. Ship one self-contained UTF-8 HTML file up to 1 MiB with inline scripts and styles. Register the page and a command in `activate`.

```ts
webviews.register("chat", {
  onOpen: (_, view) => view.postMessage({ ready: true }),
  onMessage: (_, view, message) => view.postMessage({ received: message }),
})
commands.register("chat", {
  async run(ctx) { await ctx.showWebView("chat", { location: "right" }) },
})
```

The packaged page uses `window.quack.postMessage(value)` to send JSON up to 64 KiB and `window.quack.onMessage(fn)` to receive JSON up to 256 KiB. Register the listener before DOMContentLoaded. Pages cannot navigate away or access the network directly. Route requests through the extension and its declared permissions. The editor supplies CSS variables including `--quack-background`, `--quack-foreground`, `--quack-accent`, `--quack-font` and `--quack-size`.

Call `view.startProcess` in `onOpen` with an ID from `permissions.processes` to exchange newline-delimited JSON. Each entry is a fixed array of program and arguments. Keep session state on the extension side and restore the page if a browser recovery calls `onOpen` again. See the [API types](https://github.com/QuackEditor/Quack/blob/main/extensions/sdk/quack.d.ts) for the callbacks and the fake editor.

Closing a WebView normally stops its program. On Linux, API 9 adds an optional `permissions.backgroundProcesses` mapping from a declared process ID to a TypeScript file, for example `{ "agent": "src/worker.ts" }`. This requires separate project approval. The program can still act with your account’s access after Quack closes.

Export a synchronous `handle: BackgroundHandler` from that file. A separate helper runs it without editor or storage APIs. The handler receives `attach`, `detach`, `input` from the extension and `output` from the program. Use `port.send` to write to the program and `port.post` to reply to the current view. Return true while work must continue without a view. When detached and idle, the helper exits after a short grace period.

Calling `startProcess` again from the same project and extension with the same grant and process ID reconnects to the worker if it is still running. Only the latest connection receives messages. Keep enough state to restore the view on reconnect. Calling `stop()` or revoking the project grant ends the worker. Uninstalling the extension, or an update that changes its permissions, ends its workers in all projects.

## Status bar counters

With API 10, declare up to 12 items in `quack.json`. Each uses a built-in icon and runs a declared command when clicked. Higher priorities stay visible longer. Lower order values appear farther left.

```json
{
  "commands": { "reviews": { "title": "Show reviews" } },
  "statusBar": {
    "pending": {
      "icon": "clock", "command": "reviews", "tooltip": "Pending reviews",
      "color": "blue", "priority": 2, "order": 1
    }
  }
}
```

Call `await ui.setStatusCounts({ pending: 3 })` to replace your foreground counts. Zero and omitted items disappear. Use integers up to 999999. Existing `ui.setStatus` text labels work independently.

On Linux, set an item's `process` to a declared background process ID to let its adapter update the count with `port.setStatus({ pending: 3 })`. This updates only the supplied items. Quack observes approved workers on project open without starting the program or keeping an idle worker alive. Live counts disappear when the worker exits.

For a process item with `"persistent": true`, pass a map such as `port.setStatus({ pending: { review42: "v2" } })`. Quack counts the keys and saves the map locally for this project, extension, grant and process. Use opaque IDs and revisions of 1–128 bytes. Keep sensitive content out of the map. Read it with `port.savedStatus("pending")` and pass an empty map to clear it. A false return from `setStatus` means saving failed.

A command can use `ctx.showWebView("chat", { location: "existing" })` to reveal a page where it is. A new page opens in the right sidebar if free, otherwise in a tab. Use `view.visible` and `view.onVisibilityChange` to distinguish a visible page from a hidden tab, regardless of keyboard focus.
