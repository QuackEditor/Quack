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

Open a folder with `qe .` and click a file to preview it. Start typing to keep the tab.
Close the window whenever you like. Your tabs, scroll positions and unsaved edits come back when you reopen the folder.

- 🔎 Search the whole project with `Ctrl+Shift+F`, including unsaved edits.
- ✍️ Edit several places at once with `Alt+click` or `Ctrl+D`.
- ⚡ Scroll through large files with GPU-rendered text and background indexing.

## 🐧 Run on Linux

Download **[x86-64](https://github.com/quedit/quedit/releases/latest/download/quedit-linux-amd64.tar.gz)** or **[ARM64](https://github.com/quedit/quedit/releases/latest/download/quedit-linux-arm64.tar.gz)**.
QuEdit uses SDL2 and OpenGL 3.3. On Ubuntu 24.04, run these commands from your download folder.
For ARM64, change `amd64` to `arm64`.

```sh
sudo apt install libsdl2-2.0-0 libgl1 libx11-6 libxext6 libxi6 ripgrep
tar -xzf quedit-linux-amd64.tar.gz
./quedit/qe .
```

Run `./quedit/qe path/to/file.go` to open a file directly. See the [guide](docs/guide.md) for the desktop launcher, Git indicators, themes and draft recovery.

## 📏 Footprint

| Executable | Private RAM | Resident RAM | Idle CPU |
| ---: | ---: | ---: | ---: |
| 4.07 MiB | 31.7 MiB | 92.6 MiB | 0.23% of one core |

Measured over 60 idle seconds with `main.go` open in this repo on Ubuntu 24.04 x86-64
with Intel HD 520 graphics. RAM figures are medians. Resident RAM includes private and shared pages.
CPU includes Git checks. Memory use varies with the graphics driver, window size and files you open.

---

[MIT](LICENSE) © stagas
