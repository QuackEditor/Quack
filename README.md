<p align="center">
  <img src="qe.png" width="104" height="104" alt="QuEdit duck">
</p>

<h1 align="center">QuEdit</h1>

<p align="center">
  A fast, minimal code editor for quick edits on Linux. Written in Go.
</p>

<p align="center">
  <a href="https://github.com/quedit/quedit/releases/latest">Download</a> ·
  <a href="docs/guide.md#editing">Shortcuts</a> ·
  <a href="docs/guide.md#build-and-run">Build from source</a>
</p>

![QuEdit showing indentation guides in minimap.go and the visible lines highlighted in the minimap](docs/quedit.png)

Open a folder with `qe .` and get your terminal prompt back. Click a file to preview it and start typing to keep the tab.
Close the window whenever you like. Your tabs, scroll positions and unsaved edits come back when you reopen the folder.

- 🔎 Search the whole project with `Ctrl+Shift+F`, including unsaved edits.
- ✍️ Edit several places at once with `Alt+click` or `Ctrl+D`.
- 🗺️ Jump to any part of a file with the [minimap](docs/guide.md#settings) and follow nested code with indent guides.
- 🎨 Get [syntax highlighting](docs/guide.md#syntax-highlighting) for HTML, SVG, CSS, Markdown, JavaScript, TypeScript, JSX and TSX.
- ⚡ Scroll through large files with GPU-rendered text and background indexing.

## 🐧 Run on Linux

Download **[x86-64](https://github.com/quedit/quedit/releases/latest/download/quedit-linux-amd64.tar.gz)** or **[ARM64](https://github.com/quedit/quedit/releases/latest/download/quedit-linux-arm64.tar.gz)**.
QuEdit uses SDL2 and OpenGL 3.3. On Ubuntu 24.04, run these commands from your download folder.
For ARM64, change `amd64` to `arm64`.

```sh
sudo apt install libsdl2-2.0-0 libgl1 libx11-6 libxext6 libxi6 ripgrep \
  libharfbuzz0b libfreetype6 fonts-noto-color-emoji fonts-firacode
tar -xzf quedit-linux-amd64.tar.gz
./quedit/qe .
```

Run `./quedit/qe path/to/file.go` to open a file directly. See the [guide](docs/guide.md) for the desktop launcher, Git indicators, themes and draft recovery.

## 📏 Footprint

The [v0.1.3](https://github.com/quedit/quedit/releases/tag/v0.1.3) executable is **4.40 MiB** on x86-64 and **4.08 MiB** on ARM64.

| Linux x86-64 build | Private RAM | Resident RAM | Idle CPU (one core) |
| --- | ---: | ---: | ---: |
| Release download | 32.8 MiB | 94.1 MiB | 0.20% |
| Local build | 33.1 MiB | 94.6 MiB | 0.20% |

We left each build idle for 60 seconds with QuEdit’s `main.go` open, the minimap and indent guides enabled,
and a 2021 × 1191 window on Ubuntu 24.04 (X11, Intel HD 520).
RAM is the median of one sample per second. Resident RAM includes private and shared pages.
CPU is the average over the full minute, including Git checks.

---

[MIT](LICENSE) © stagas
