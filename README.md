<p align="center">
  <img src="qe.png" width="104" height="104" alt="QuEdit duck">
</p>

<h1 align="center">QuEdit</h1>

<p align="center">
  A fast, minimal code editor for Linux, macOS, Windows, FreeBSD, NetBSD and OpenBSD. Written in Go.
</p>

<p align="center">
  <a href="#downloads">Download</a> ·
  <a href="docs/guide.md#editing">Shortcuts</a> ·
  <a href="docs/guide.md#build-and-run">Build from source</a> ·
  <a href="docs/gui-testing.md">Desktop tests</a>
</p>

https://github.com/user-attachments/assets/08f57ffc-0c55-495e-b64b-bda33341d797

<p align="center">
  36-second tour · 1080p · 60 fps · Unmute for sound
</p>

Run `qe .` to open the current folder and get your terminal prompt back. In the [source build](docs/guide.md#build-and-run), run `qe` to choose a folder or reopen one of your ten most recent projects, including SSH folders.

Click a file to preview it and start typing to keep the tab.
Close the window whenever you like. Your tabs, scroll positions and unsaved edits come back when you reopen the folder.

- 🔎 Search the whole project with `Ctrl+Shift+F`, including unsaved text edits. Press `F4` to jump to the next match.
- 🌐 Choose **Open remote** on the welcome screen or run `qe ssh://dev@example.com/home/dev/app` to open a [folder over SSH](docs/guide.md#remote-folders-over-ssh) (source build).
- 📂 Right-click in the file tree to create, rename or duplicate files and folders. **Delete** asks before moving them to the system Trash.
- ⌨️ Press `Ctrl+Shift+P` to find an open tab, jump between Git changes or run a [palette command](docs/guide.md#palette-commands).
- ✍️ Add cursors with `Alt+click`, `Ctrl+D` or `Ctrl+Alt+↑/↓`. Use **Paste One Line per Cursor** to give each cursor different text.
- 🔢 Edit [binary files](docs/guide.md#binary-files) in hex or ASCII.
- 🗺️ Jump to any part of a file with the [minimap](docs/guide.md#settings) and follow nested code with indent guides.
- 🎨 Get [syntax highlighting](docs/guide.md#syntax-highlighting) for JavaScript, TypeScript, HTML, CSS and Markdown. The source build adds Rust, Go, Python, C, C++, C#, Java, Swift and more.
- ⚡ Scroll through large files with GPU-rendered text and background indexing. Press `Ctrl+G` and enter `75%` to jump three quarters of the way through.

<a name="downloads"></a>

## 📥 Download QuEdit 0.6.2

| Platform | x64 | ARM64 | Setup |
| --- | --- | --- | --- |
| 🐧 Linux | [Intel / AMD](https://github.com/quedit/quedit/releases/download/v0.6.2/quedit-linux-amd64.tar.gz) | [ARM64](https://github.com/quedit/quedit/releases/download/v0.6.2/quedit-linux-arm64.tar.gz) | [Install](#linux) |
| 🍎 macOS | [Intel](https://github.com/quedit/quedit/releases/download/v0.6.2/quedit-darwin-amd64.zip) | [Apple Silicon](https://github.com/quedit/quedit/releases/download/v0.6.2/quedit-darwin-arm64.zip) | [Install](#macos) |
| 🪟 Windows | [Intel / AMD](https://github.com/quedit/quedit/releases/download/v0.6.2/quedit-windows-amd64.zip) | [ARM64 · experimental](https://github.com/quedit/quedit/releases/download/v0.6.2/quedit-windows-arm64.zip) | [Install](#windows) |
| 😈 FreeBSD | [Intel / AMD](https://github.com/quedit/quedit/releases/download/v0.6.2/quedit-freebsd-amd64.tar.gz) | — | [Install](#freebsd) |
| 🚩 NetBSD | [Intel / AMD](https://github.com/quedit/quedit/releases/download/v0.6.2/quedit-netbsd-amd64.tar.gz) | [ARM64](https://github.com/quedit/quedit/releases/download/v0.6.2/quedit-netbsd-arm64.tar.gz) | [Install](#netbsd) |
| 🐡 OpenBSD | [Intel / AMD](https://github.com/quedit/quedit/releases/download/v0.6.2/quedit-openbsd-amd64.tar.gz) | [ARM64](https://github.com/quedit/quedit/releases/download/v0.6.2/quedit-openbsd-arm64.tar.gz) | [Install](#openbsd) |

[What’s new in v0.6.2](https://github.com/quedit/quedit/releases/tag/v0.6.2) · [SHA-256 checksums](https://github.com/quedit/quedit/releases/download/v0.6.2/SHA256SUMS)

QuEdit needs OpenGL 3.3 and a [system monospace font](docs/guide.md#scaling-and-fonts). Install Git for change markers and inline diffs.

### macOS

Unzip the download, drag **QuEdit.app** to **Applications** and open it once. The app includes its libraries and ripgrep. It’s ad hoc signed and hasn’t been notarized. If macOS can’t verify the developer, review [Apple’s guidance for opening downloaded apps](https://support.apple.com/en-us/102445).

To use `qe` from any folder in Terminal, add this line to `~/.zshrc` (or `~/.bash_profile` for Bash).

```sh
alias qe='/Applications/QuEdit.app/Contents/MacOS/qe'
```

Open a new terminal tab and run `qe -version`, then `qe .` in your project.

### Windows

1. Choose **Extract All**. Move the extracted `quedit` folder somewhere permanent, such as `%LOCALAPPDATA%\QuEdit`. Keep `qe.exe`, `rg.exe` and the DLLs together.
2. Search Start for **Edit environment variables for your account**. Under **User variables**, select **Path → Edit → New** and paste the full path of the folder containing `qe.exe`. Confirm with **OK**.
3. Open a new PowerShell or Command Prompt window. Run `where.exe qe` to check the path, then `qe .` from any project.

Windows may warn about the unsigned executable. The ARM64 build is experimental because the [hosted runner can block native input](docs/gui-testing.md#test-environments).

### Linux

On Ubuntu 24.04 or newer, install the dependencies, then [install the downloaded archive](#unix-install).

```sh
sudo apt install libsdl2-2.0-0 libgl1 libx11-6 libxext6 libxi6 ripgrep xdg-utils \
  libharfbuzz0b libfreetype6 fonts-noto-color-emoji fonts-firacode fonts-dejavu-core fontconfig libglib2.0-bin
```

### FreeBSD

On FreeBSD 15.2 amd64, run this as root, then [install the archive](#unix-install) as your regular user in an X session.

```sh
pkg install sdl2 harfbuzz freetype2 mesa-libs mesa-dri libglvnd ripgrep dejavu fontconfig glib xdg-utils
```

### NetBSD

On NetBSD 11.1, install the [X11 sets](docs/guide.md#netbsd-and-openbsd) and configure the pkgsrc binary repository for your CPU. Run this as root, then [install the archive](#unix-install) as your regular user.

```sh
pkg_add SDL2 harfbuzz ripgrep dejavu-ttf xdg-utils glib2
```

Make sure `/usr/pkg/bin` and `/usr/X11R7/bin` are on your `PATH` for ripgrep, desktop helpers and fonts.

### OpenBSD

On OpenBSD 8.0, include the X11 sets during installation. Run this as root, then [install the archive](#unix-install) as your regular user.

```sh
pkg_add sdl2 harfbuzz ripgrep xdg-utils glib2
```

On NetBSD and OpenBSD, folder renames are non-atomic. If a move stops partway through, follow the [recovery instructions](docs/guide.md#renames-and-recovery).

<a name="unix-install"></a>

### Install `qe` on Linux and BSD

In your downloads folder, replace the example filename with the archive you chose above.

```sh
tar -xzf quedit-linux-amd64.tar.gz
mkdir -p "$HOME/.local/bin"
install -m 755 quedit/qe "$HOME/.local/bin/qe"
```

To run `qe` from any folder, add this line to `~/.profile` for sh or ksh, `~/.bashrc` for Bash, or `~/.zshrc` for Zsh.

```sh
export PATH="$HOME/.local/bin:$PATH"
```

Run the same `export` command in your current shell. Check `qe -version`, then open a project with `qe .` or a file with `qe path/to/file`. On Linux, run `qe -install-desktop` to add QuEdit to the applications menu.

<a name="footprint"></a>

## 📏 Footprint

The unpacked Linux [v0.6.2](https://github.com/quedit/quedit/releases/tag/v0.6.2) executable is **4.56 MiB** on x86-64 and **4.17 MiB** on ARM64.

| Linux x86-64 · v0.6.2 | Warm startup | Private RAM | Resident RAM | Idle CPU (one core) |
| --- | ---: | ---: | ---: | ---: |
| [GitHub release](https://github.com/quedit/quedit/actions/runs/50543649084) | 265 ms | 33.9 MiB | 95.7 MiB | 0.20% |
| Local build | 267 ms | 34.2 MiB | 95.9 MiB | 0.17% |

We tested both builds on Ubuntu 24.04 (X11, Intel HD 520) with QuEdit’s `cmd/qe/main.go` open
in a focused 2021 × 1191 window. The minimap, indent guides and smooth caret blinking were on.

Startup is the median of 10 launches per build with warm caches. We timed `qe cmd/qe/main.go`
until it returned control to the shell after drawing the first frame.

For idle usage, we waited 12 seconds, then sampled each window once a second for one minute.
RAM is the median of 60 samples. CPU is the average over the full minute, including Git checks.

Resident RAM includes private and shared pages. Linux counted 7.0 MiB of LLVM library pages as private
at the end of both runs. That figure depends on which other apps are using the same libraries.

<a name="support"></a>

## ☕ Support

<a href="https://www.buymeacoffee.com/stagas"><img src="https://cdn.buymeacoffee.com/buttons/v2/default-yellow.png" alt="Buy me a coffee" width="181" height="50"></a>

---

[MIT](LICENSE) © stagas
