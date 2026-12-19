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

Open a folder with `qe .` and get your terminal prompt back. Click a file to preview it and start typing to keep the tab.
Close the window whenever you like. Your tabs, scroll positions and unsaved edits come back when you reopen the folder.

- 🔎 Search the whole project with `Ctrl+Shift+F`, including unsaved text edits. Press `F4` to jump to the next match.
- 📂 Right-click in the file tree to create, rename or duplicate files and folders. **Delete** asks before moving them to the system Trash.
- ⌨️ Press `Ctrl+Shift+P` to find an open tab, jump between Git changes or run a [palette command](docs/guide.md#palette-commands).
- ✍️ Add cursors with `Alt+click`, `Ctrl+D` or `Ctrl+Alt+↑/↓`. Use **Paste One Line per Cursor** to give each cursor different text.
- 🔢 Edit [binary files](docs/guide.md#binary-files) in hex or ASCII.
- 🗺️ Jump to any part of a file with the [minimap](docs/guide.md#settings) and follow nested code with indent guides.
- 🎨 Get [syntax highlighting](docs/guide.md#syntax-highlighting) for HTML, SVG, CSS, Markdown, JavaScript, TypeScript, JSX and TSX.
- ⚡ Scroll through large files with GPU-rendered text and background indexing. Press `Ctrl+G` and enter `75%` to jump three quarters of the way through.

<a name="downloads"></a>

## 📥 Download QuEdit

| Platform | x64 | ARM64 | Setup |
| --- | --- | --- | --- |
| 🐧 Linux | [Intel / AMD](https://github.com/quedit/quedit/releases/latest/download/quedit-linux-amd64.tar.gz) | [ARM64](https://github.com/quedit/quedit/releases/latest/download/quedit-linux-arm64.tar.gz) | [Install](#linux) |
| 🍎 macOS | [Intel](https://github.com/quedit/quedit/releases/latest/download/quedit-darwin-amd64.zip) | [Apple Silicon](https://github.com/quedit/quedit/releases/latest/download/quedit-darwin-arm64.zip) | [Install](#macos) |
| 🪟 Windows | [Intel / AMD](https://github.com/quedit/quedit/releases/latest/download/quedit-windows-amd64.zip) | [ARM64](https://github.com/quedit/quedit/releases/latest/download/quedit-windows-arm64.zip) | [Install](#windows) |
| 😈 FreeBSD | [Intel / AMD](https://github.com/quedit/quedit/releases/latest/download/quedit-freebsd-amd64.tar.gz) | — | [Install](#freebsd) |

For NetBSD and OpenBSD on amd64 and arm64, [build from source](docs/guide.md#netbsd-and-openbsd).

[What’s new in v0.5.0](https://github.com/quedit/quedit/releases/tag/v0.5.0) · [SHA-256 checksums](https://github.com/quedit/quedit/releases/latest/download/SHA256SUMS)

QuEdit needs OpenGL 3.3 and a [system monospace font](docs/guide.md#scaling-and-fonts). Install Git for change markers and inline diffs.

### Linux

On Ubuntu 24.04 or newer, run these commands from your downloads folder. For ARM64, replace `amd64` with `arm64`.

```sh
sudo apt install libsdl2-2.0-0 libgl1 libx11-6 libxext6 libxi6 ripgrep xdg-utils \
  libharfbuzz0b libfreetype6 fonts-noto-color-emoji fonts-firacode fonts-dejavu-core fontconfig libglib2.0-bin
tar -xzf quedit-linux-amd64.tar.gz
install -Dm755 quedit/qe ~/.local/bin/qe
~/.local/bin/qe -install-desktop
```

Open QuEdit from your applications menu. With `~/.local/bin` on your `PATH`, run `qe .` in any project.

### macOS

Unzip the download, drag **QuEdit.app** to **Applications** and open it. The app includes its libraries and ripgrep. It’s ad hoc signed and hasn’t been notarized. If macOS can’t verify the developer, review [Apple’s guidance for opening downloaded apps](https://support.apple.com/en-us/102445).

To open the current project from Terminal, run `/Applications/QuEdit.app/Contents/MacOS/qe .`.

### Windows

Choose **Extract All** and keep `qe.exe`, `rg.exe` and the DLLs together in the `quedit` folder. Double-click **qe.exe**, or run `.\quedit\qe.exe .` from PowerShell in the folder where you extracted the ZIP. Windows may show a publisher warning because the executable is unsigned.

The ARM64 build is experimental. It passed internal checks, but the [Windows ARM64 runner blocked native input](docs/gui-testing.md#test-environments).

### FreeBSD

On FreeBSD 15.2 amd64, install the dependencies as root.

```sh
pkg install sdl2 harfbuzz freetype2 mesa-libs mesa-dri libglvnd ripgrep dejavu fontconfig glib xdg-utils
```

From your desktop session, extract and run QuEdit as your regular user.

```sh
tar -xzf quedit-freebsd-amd64.tar.gz
./quedit/qe .
```

<a name="footprint"></a>

## 📏 Footprint

The unpacked Linux [v0.5.0](https://github.com/quedit/quedit/releases/tag/v0.5.0) executable is **4.52 MiB** on x86-64 and **4.17 MiB** on ARM64.

| Linux x86-64 · v0.4.0 measurements | Private RAM | Resident RAM | Idle CPU (one core) |
| --- | ---: | ---: | ---: |
| [GitHub release](https://github.com/quedit/quedit/actions/runs/50491118160) | 77.8 MiB | 94.5 MiB | 0.27% |
| Local build | 77.9 MiB | 94.5 MiB | 0.30% |

We tested both builds on Ubuntu 24.04 (X11, Intel HD 520) with QuEdit’s `cmd/qe/main.go` open
in a focused 2021 × 1191 window. The minimap, indent guides and smooth caret blinking were on.

After 12 seconds of warmup, we sampled each idle window once a second for one minute.
RAM is the median of 60 samples. CPU is the average over the full minute, including Git checks.

Resident RAM includes private and shared pages. Linux counted 37.4 MiB of LLVM library pages as private
in the release run. That figure varies with which other apps are using the same libraries.

<a name="support"></a>

## ☕ Support

<a href="https://www.buymeacoffee.com/stagas"><img src="https://cdn.buymeacoffee.com/buttons/v2/default-yellow.png" alt="Buy me a coffee" width="181" height="50"></a>

---

[MIT](LICENSE) © stagas
