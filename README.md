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

![QuEdit editing its own duck icon in logo.go with the file tree, seven visible tabs and Git status](docs/quedit.png)

Open a folder with `qe .` and get your terminal prompt back. Click a file to preview it and start typing to keep the tab.
Close the window whenever you like. Your tabs, scroll positions and unsaved edits come back when you reopen the folder.

- 🔎 Search the whole project with `Ctrl+Shift+F`, including unsaved edits.
- ✍️ Edit several places at once with `Alt+click` or `Ctrl+D`.
- 🎨 Get [syntax highlighting](docs/guide.md#syntax-highlighting) for HTML, CSS, Markdown, JavaScript, TypeScript, JSX and TSX.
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

The Linux x86-64 executable is **4.13 MiB** in v0.1.1. The table shows our **v0.1.0** measurements.

| Executable | Private RAM | Resident RAM | Idle CPU |
| ---: | ---: | ---: | ---: |
| 4.07 MiB | 30.9–31.7 MiB | 91.7–92.6 MiB | 0.23–0.27% of one core |

Two 60-second idle runs with `main.go` open on Ubuntu 24.04 x86-64 and Intel HD 520 graphics.
One used a local build and one used the 0.1.0 download. Each run measured median RAM and
average CPU including Git checks. Resident RAM includes private and shared pages.

---

[MIT](LICENSE) © stagas
