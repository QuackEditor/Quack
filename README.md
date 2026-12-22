<p align="center">
  <img src="assets/icons/quack/in-app/wordmark.svg" width="380" alt="Quack">
</p>

<p align="center"><a href="https://quackeditor.github.io/Quack/">quackeditor.github.io/Quack</a></p>

<p align="center">
  A fast, lightweight code editor with a <strong>Git GUI</strong> and <strong>Vim and Emacs modes</strong>.<br>
  Written in Go for Linux, macOS, Windows, FreeBSD, NetBSD and OpenBSD.
</p>

<p align="center">
  <a href="#install-with-orz">Install with orz</a> ·
  <a href="#downloads">Download</a> ·
  <a href="#git">Git GUI</a> ·
  <a href="#keyboard-modes">Vim &amp; Emacs</a> ·
  <a href="#lsp">Language servers</a> ·
  <a href="docs/guide.md#editing">Shortcuts</a> ·
  <a href="#performance">Performance</a> ·
  <a href="docs/guide.md#build-and-run">Build from source</a> ·
  <a href="docs/gui-testing.md">Desktop tests</a>
</p>

<a name="install-with-orz"></a>

## ⚡ Install with orz

On Linux, macOS, FreeBSD, NetBSD or OpenBSD, you can install [Quack](https://superarch.org/packages/quack) without root access.
If you’re new to Superarch’s package manager, [install orz](https://superarch.org/orz) and open a new terminal.

```sh
orz install quack
```

Run `quack .` to open the current folder. For Windows or manual installation, see [Downloads](#downloads).

---

<p align="center">
  <a href="https://quackeditor.github.io/Quack/#tour">
    <img src="https://quackeditor.github.io/Quack/assets/tour.webp?v=night-swim" width="720" alt="Play Night Swim, a tour of Quack showing four Git branches beside the editor">
  </a><br>
  <a href="https://quackeditor.github.io/Quack/#tour"><strong>▶ Watch Night Swim</strong></a> · 72 seconds · 1080p · 60 fps ·
  <a href="https://github.com/QuackEditor/Quack/releases/download/v0.10.0/quack-night-swim.mp4">Download MP4</a>
</p>

Edit with multiple cursors, try all four themes, then follow a change from the branch graph to a three-pane merge.

Run `quack` to open a local folder, connect over SSH or pick up one of your **30 most recent projects**.
A dot marks projects with unsaved edits. Choose **Reopen edited** to bring them back, including older projects with drafts.
The welcome screen has an animated pond that matches your theme and pauses when idle.
Use `quack path/to/file` to start editing a file. You get your shell prompt back after the first frame.
If the file belongs to an open project, Quack brings the closest matching window forward and opens the file there.

Right-click the title bar duck and choose **Switch project** to close the current window and open a fresh welcome window. Choose **Open new window** or middle-click the duck to keep both projects open. Drag the duck to move the window.

Click a file to preview it and start typing to keep the tab.
Close the window whenever you like. Your tabs, scroll positions and unsaved edits come back when you reopen the folder.

<a name="git"></a>

## 🌿 Git GUI

Click the branch in the status bar to browse the commit graph. Search by author, file or message,
compare branches side by side and trace a line back to its commit with blame.

Press `Ctrl+Shift+G` to review changes. Stage a line, a block or an entire file, then commit.
Preview what you’ll send or receive before you push or pull. Manage branches, merge or rebase,
and resolve conflicts in the three-pane editor. **Stash & Pull** keeps your staged changes,
saved files and unsaved drafts separate when it restores your work.

[Explore the Git tools](docs/guide.md#browse-git-history) · [Branches and remotes](docs/guide.md#sync-branches-and-remotes)

<a name="keyboard-modes"></a>

## ⌨️ Vim and Emacs modes

Press `Ctrl+Shift+M` or run **Keyboard Mode** from the command palette to choose **Regular**, **Vim** or **Emacs**.
You can also change the mode in **Settings** (`Ctrl+,`).
Your choice applies immediately across projects, including search fields, menus and lists.
**Regular** is the default.

| Action | [Vim](docs/guide.md#vim) | [Emacs](docs/guide.md#emacs) |
| --- | --- | --- |
| Find in file | `/` or `?`, then `n` or `N` | `Ctrl+S` or `Ctrl+R`, repeat to advance |
| Select text | `v` for characters or `V` for lines, then move | `Ctrl+Space` to set the mark, then move |
| Undo | `u` | `Ctrl+/` |
| Save | `:w` then Enter | `Ctrl+X Ctrl+S` |

In **Vim**, type `ciw` to change a word, enter the replacement and press `Esc`. Move to another word and press `.` to repeat.
In **Emacs**, cut to the end of the line with `Ctrl+K`, paste with `Ctrl+Y` and cycle through earlier kills with `Alt+Y`.
Both modes apply edits at every cursor. Press `Ctrl+Shift+P` to find a command by name or by its current shortcut.

<a name="lsp"></a>

## 🔍 Language servers

Quack includes `quack-lsp`, an optional helper for Go, TypeScript, JavaScript, Rust, Python, C and C++.
[Install the language server you need](docs/guide.md#language-servers), open a trusted local project and turn on **Enable LSP** in Settings or the command palette. It’s off by default. Turning it on trusts the current folder. For each other project, click the language name in the status bar and choose **Trust** only if you trust its code.

- See errors and warnings as you type. Hover over a symbol for its signature, documentation and examples.
- Press `F12` to jump to a definition or `Shift+F12` to find references. Use `Alt+Left` to go back.
- Press `Ctrl+F2` to rename a symbol across files. Review each change before applying it to your drafts.
- Turn off **Semantic Highlighting** to keep Quack’s built-in colors while using the other language tools.

## 🛠️ Editing and navigation

These shortcuts use **Regular** mode.

- 🔎 Press `Ctrl+Shift+F` to search the project, including unsaved drafts, or right-click a folder to search just there. Toggle **Match Case** or **Whole Word** and press `F4` for the next match. In a file, use `Ctrl+Shift+H` to replace only within a selection.
- 🧭 Press `Ctrl+P` and type `@name` to jump to a declaration in the current draft. Go back with `Alt+Left` or jump to your last edit with `Ctrl+Shift+Backspace`.
- ✍️ Add cursors with `Alt+click` or `Ctrl+D`, select a column with `Alt+Shift+drag` or split selected lines with `Ctrl+Shift+L`. There’s no fixed cursor limit. Undo a selection change with `Ctrl+Shift+U`.
- 🧩 Complete a word with `Ctrl+Space` or press Tab to move through [snippet fields](docs/guide.md#symbols-snippets-and-macros). Record a macro once and replay it in any keyboard mode.
- 🗂️ Click the [change count beside the branch](docs/guide.md#status-bar) or press `Ctrl+Shift+G` to see changed files in the tree. Jump between them with `F8` and `Shift+F8`.
- 🌿 [Manage branches and sync remotes](docs/guide.md#sync-branches-and-remotes). Inspect incoming and outgoing changes, resolve conflicts in three panes and recover staged edits and unsaved drafts after Pull.
- 🔀 [Compare a draft](docs/guide.md#comparing-text) with its last save, another file or an open tab. [Restore one Git change](docs/guide.md#git-changes-in-the-gutter) from the last commit or staging area without touching the saved file or index.
- 📌 Pin tabs, find unsaved drafts and switch between source and test files from the [command palette](docs/guide.md#palette-commands).
- 🌐 Choose **Open remote** or run `quack ssh://dev@example.com/home/dev/app` to browse, search, edit and save [files over SSH](docs/guide.md#remote-folders-over-ssh). Drafts stay on your machine.
- 📂 Right-click in a local project to create, rename or duplicate files and folders. Use **Copy path** to copy a local path or SSH URL. **Delete** asks before moving an item to the system Trash.
- 🔢 Edit [binary files](docs/guide.md#binary-files) in hex or ASCII.
- 🗺️ Scroll smoothly with the [minimap](docs/guide.md#settings), scrollbar or Page Up and Page Down. Each page keeps one line in view for context.
- 🎨 Get [syntax highlighting](docs/guide.md#syntax-highlighting) for Go, Rust, Python, C, C++, C#, Java, Swift, JavaScript, TypeScript and more, even in Markdown code blocks.
- ⚡ Scroll through large files with GPU-rendered text and background indexing. Press `Ctrl+G` and enter `75%` to jump three quarters of the way through.

<a name="downloads"></a>

## 📥 Download Quack 0.12.1

**Security update.** Quack now requires [project trust](#lsp) before starting language servers. If you already have LSP enabled, you’ll need to trust each project once after upgrading.

Press `Alt+Z` to toggle [word wrap](docs/guide.md#word-wrap) in the editor, Git comparisons and merge views. Quack remembers your choice for each file. Click the language name in the status bar to see which language server is running or why it failed to start.

| Platform | x64 | ARM64 | Setup |
| --- | --- | --- | --- |
| 🐧 Linux | [Intel / AMD](https://github.com/QuackEditor/Quack/releases/download/v0.12.1/quack-linux-amd64.tar.gz) | [ARM64](https://github.com/QuackEditor/Quack/releases/download/v0.12.1/quack-linux-arm64.tar.gz) | [Install](#linux) |
| 🍎 macOS | [Intel](https://github.com/QuackEditor/Quack/releases/download/v0.12.1/quack-darwin-amd64.zip) | [Apple Silicon](https://github.com/QuackEditor/Quack/releases/download/v0.12.1/quack-darwin-arm64.zip) | [Install](#macos) |
| 🪟 Windows | [Intel / AMD](https://github.com/QuackEditor/Quack/releases/download/v0.12.1/quack-windows-amd64.zip) | [ARM64 · experimental](https://github.com/QuackEditor/Quack/releases/download/v0.12.1/quack-windows-arm64.zip) | [Install](#windows) |
| 😈 FreeBSD | [Intel / AMD](https://github.com/QuackEditor/Quack/releases/download/v0.12.1/quack-freebsd-amd64.tar.gz) | — | [Install](#freebsd) |
| 🚩 NetBSD | [Intel / AMD](https://github.com/QuackEditor/Quack/releases/download/v0.12.1/quack-netbsd-amd64.tar.gz) | [ARM64](https://github.com/QuackEditor/Quack/releases/download/v0.12.1/quack-netbsd-arm64.tar.gz) | [Install](#netbsd) |
| 🐡 OpenBSD | [Intel / AMD](https://github.com/QuackEditor/Quack/releases/download/v0.12.1/quack-openbsd-amd64.tar.gz) | [ARM64](https://github.com/QuackEditor/Quack/releases/download/v0.12.1/quack-openbsd-arm64.tar.gz) | [Install](#openbsd) |

[What’s new in v0.12.1](https://github.com/QuackEditor/Quack/releases/tag/v0.12.1) · [SHA-256 checksums](https://github.com/QuackEditor/Quack/releases/download/v0.12.1/SHA256SUMS)

Quack needs OpenGL 3.3 and a [system monospace font](docs/guide.md#scaling-and-fonts). Install Git for change markers, diffs, history and remote sync.

On Linux and BSD, **Open folder** uses Zenity or KDialog when available and falls back to the system picker through the XDG desktop portal. For **Open remote**, set up [OpenSSH key access](docs/guide.md#remote-folders-over-ssh) on your machine. The remote Unix host needs Python 3.8 or newer.

### macOS

Unzip the download, drag **Quack.app** to **Applications** and open it once. Look for the yellow duck on a graphite background in Finder and the Dock.

The app includes its libraries and ripgrep. It’s ad hoc signed and hasn’t been notarized. If macOS can’t verify the developer, review [Apple’s guidance for opening downloaded apps](https://support.apple.com/en-us/102445).

To use `quack` from any folder in Terminal, add this line to `~/.zshrc` (or `~/.bash_profile` for Bash).

```sh
alias quack='/Applications/Quack.app/Contents/MacOS/quack'
```

Open a new terminal tab and run `quack -version`, then `quack .` in your project.

### Windows

1. Choose **Extract All**. Move the extracted `quack` folder somewhere permanent, such as `%LOCALAPPDATA%\Quack`. Keep `quack.exe`, `quack-lsp.exe`, `rg.exe` and the DLLs together.
2. Search Start for **Edit environment variables for your account**. Under **User variables**, select **Path → Edit → New** and paste the full path of the folder containing `quack.exe`. Confirm with **OK**.
3. Open a new PowerShell or Command Prompt window. Run `where.exe quack` to check the path, then `quack .` from any project.

Windows may warn about the unsigned executable. The ARM64 build is experimental because the [hosted runner can block native input](docs/gui-testing.md#test-environments).

### Linux

On Ubuntu 26.04 or newer, add `libsdl3-0` to the command below to use system SDL3. On Ubuntu 24.04, run it as written and use the shared library in the [downloaded archive](#unix-install).

```sh
sudo apt install libgl1 libegl1 libx11-6 libxext6 libxi6 libxrandr2 libxcursor1 libxfixes3 \
  libwayland-client0 libwayland-cursor0 libwayland-egl1 libxkbcommon0 ripgrep xdg-utils \
  libharfbuzz0b libfreetype6 fonts-noto-color-emoji fonts-firacode fonts-dejavu-core fontconfig libglib2.0-bin zenity
```

### FreeBSD

On FreeBSD 15.2 amd64, run this as root, then [install the archive](#unix-install) as your regular user in an X session.

```sh
pkg install sdl3 harfbuzz freetype2 mesa-libs mesa-dri libglvnd ripgrep dejavu fontconfig glib xdg-utils
```

### NetBSD

NetBSD releases include an SDL3 build with OpenGL support. On NetBSD 11.1, install the [X11 sets](docs/guide.md#netbsd-and-openbsd) and configure the pkgsrc binary repository for your CPU. Run this as root, then [install the archive](#unix-install) as your regular user.

```sh
pkg_add harfbuzz ripgrep dejavu-ttf xdg-utils glib2
```

Make sure `/usr/pkg/bin` and `/usr/X11R7/bin` are on your `PATH` for ripgrep, desktop helpers and fonts.

### OpenBSD

On OpenBSD 8.0, include the X11 sets during installation. Run this as root, then [install the archive](#unix-install) as your regular user.

```sh
pkg_add sdl3 harfbuzz ripgrep xdg-utils glib2
```

On NetBSD and OpenBSD, folder renames are non-atomic. If a move stops partway through, follow the [recovery instructions](docs/guide.md#renames-and-recovery).

<a name="unix-install"></a>

### Install `quack` on Linux and BSD

In your downloads folder, replace the example filename with the archive you chose above.

```sh
tar -xzf quack-linux-amd64.tar.gz
mkdir -p "$HOME/.local/bin"
install -m 755 quack/quack quack/quack-lsp "$HOME/.local/bin/"
```

You can omit `quack/quack-lsp` if you don’t use [language servers](docs/guide.md#language-servers).

**On NetBSD**, install the bundled SDL3 library for OpenGL support. **On Linux**, do this only if you don’t have system SDL3. Skip this step for older archives without a `quack-libs` folder.

```sh
mkdir -p "$HOME/.local/bin/quack-libs"
install -m 644 quack/quack-libs/libSDL3.so.0 "$HOME/.local/bin/quack-libs/"
```

To run `quack` from any folder, add this line to `~/.profile` for sh or ksh, `~/.bashrc` for Bash, or `~/.zshrc` for Zsh.

```sh
export PATH="$HOME/.local/bin:$PATH"
```

Run the same `export` command in your current shell. Check `quack -version`, then open a project with `quack .` or a file with `quack path/to/file`.

On Linux and BSD, run `quack -install-desktop` to add Quack and its duck icon to your applications menu. Run it again if you move the executable.

<a name="performance"></a>

## 📊 Performance

On a Linux RAM disk, Quack applied **262,144 simultaneous edits and saved the file in 120 ms**.
Sublime Text took 647 ms. VSCodium stopped at its default limit of 10,000 cursors.

This comparison used earlier development builds of Quack with generated files and fresh editor profiles.
Timing started with the first keystroke after the file opened and ended when the editor closed
or renamed the output file. We checked the saved bytes before calculating speedups.
The chart shows the median of three runs on a RAM disk and a single run on an SSD.

[![Quack, Sublime Text and VSCodium on Linux. For one edit and save in a 128 MiB file with 128-byte lines, Quack was 3.97× as fast as Sublime Text and 52.45× as fast as VSCodium on a RAM disk. The SSD ratios were 1.13× and 2.92×.](docs/quack-benchmark.png)](docs/quack-benchmark.png)

<a name="footprint"></a>

### 📏 Footprint

| Quack on Linux x86-64 | Executable | Warm startup | Private RAM | Resident RAM | Idle CPU (one core) |
| --- | ---: | ---: | ---: | ---: | ---: |
| 0.10.1 | 7.73 MiB | 182 ms | 72.5 MiB | 134.8 MiB | 0.50% |
| Before SDL3 ([`7cb7100`](https://github.com/QuackEditor/Quack/commit/7cb7100d09ebdac5238fbead026290259ffae989)) | 7.65 MiB | 176 ms | 63.5 MiB | 125.8 MiB | 0.05% |
| **0.11.0** | 10.11 MiB | 157 ms | 62.2 MiB | 123.2 MiB | 0.03% |

Most of the idle savings came from [releasing unused memory](docs/linux-memory.md)
and skipping repeated Git scans in quiet Linux projects. The middle row shows
those changes with SDL2. Statically linking SDL3 in 0.11.0 added 2.46 MiB
to the Linux executable.

We built all three versions locally with Go 1.27.5 and release flags on
Ubuntu 24.04, using Xvfb and software OpenGL on a Core i7-6500U. Each opened
`cmd/quack/main.go` from the same clean 0.10.1 checkout in a focused 1190 × 790 window.

Warm startup is the median of 30 launches per build, rotating the order and
timing from invocation until the shell prompt returned after the first frame.
For each build, we let a separate window settle for 12 seconds, then sampled
memory once a second for a minute. RAM figures are medians. CPU is the average
over that minute, including child processes. Results vary with the graphics driver
and system load.

See the [benchmark commands](docs/guide.md#verification) for multi-cursor editing and large files.

<a name="support"></a>

## ☕ Support

<a href="https://www.buymeacoffee.com/stagas"><img src="https://cdn.buymeacoffee.com/buttons/v2/default-yellow.png" alt="Buy me a coffee" width="181" height="50"></a>

---

[MIT](LICENSE) © stagas
