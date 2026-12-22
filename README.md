<p align="center">
  <a href="https://quackeditor.github.io/Quack/"><img src="assets/icons/quack/in-app/wordmark.svg" width="296" alt="Quack"></a><br>
  <strong>A tiny, lightning-fast code editor.</strong><br>
  Free and open source for Linux, macOS, Windows and BSD.<br>
  ⚡ <a name="install-with-orz"></a><code>orz install quack</code>&ensp;
  <a href="https://quackeditor.github.io/Quack/">Website</a>&nbsp;·&nbsp;<a href="#downloads">Downloads</a>&nbsp;·&nbsp;<a href="docs/guide.md#editing">Guide</a>
</p>

https://github.com/user-attachments/assets/598b0748-849c-42f3-90b4-2097f669cb30

<p align="center">
  🎬 <em>Night Swim</em> · 72 seconds ·
  <a href="https://github.com/QuackEditor/Quack/releases/download/v0.10.0/quack-night-swim.mp4">1080p MP4</a>
</p>

- ⌨️ Use [Vim or Emacs](docs/guide.md#keyboard-mode) keys everywhere, even in search boxes.
- ✍️ Change every match in a file at once with [multiple cursors](docs/guide.md#editing).
- 🔎 Search the whole project, including edits you haven’t saved.
- 💡 Jump to definitions and rename symbols across files with [language servers](docs/guide.md#language-servers).
- 🌿 Compare branches, stage a single line and resolve conflicts in the [Git GUI](docs/guide.md#browse-git-history).
- 🌐 Open a folder [over SSH](docs/guide.md#remote-folders-over-ssh) and keep your drafts on your machine.
- 📝 Reopen a project with your [tabs and drafts](docs/guide.md#drafts-and-recovery) right where you left them.

<a name="downloads"></a>

## 📥 Download and install

To install [Quack](https://superarch.org/packages/quack) without root access on Linux, macOS or BSD, [set up orz](https://superarch.org/orz) and open a new terminal.

```sh
orz install quack
```

Or pick your system to download the [latest release](https://github.com/QuackEditor/Quack/releases/latest).

- 🍎 <a name="macos" href="docs/install.md#macos">macOS</a> — Unzip the download and drag **Quack.app** into **Applications**.
- 🪟 <a name="windows" href="docs/install.md#windows">Windows</a> — Extract the whole folder and open **quack.exe**. Keep the files together.
- 🐧 <a name="linux" href="docs/install.md#linux">Linux</a> · <a name="freebsd" href="docs/install.md#freebsd">FreeBSD</a> · <a name="netbsd" href="docs/install.md#netbsd">NetBSD</a> · <a name="openbsd" href="docs/install.md#openbsd">OpenBSD</a> — Install the listed packages, unpack the archive and run `./quack` inside the extracted folder.

Launch Quack and choose **Open folder**. If you installed with orz, you can also run `quack .` in your project.

<a name="performance"></a>

## 📊 Performance

On a Linux RAM disk, a development build of Quack applied **262,144 simultaneous edits** and saved the file in **120 ms**. [How we tested](docs/performance.md)

[![Edit and save times for Quack, Sublime Text and VSCodium on a Linux RAM disk and SSD](docs/quack-benchmark.png)](docs/quack-benchmark.png)

## 🛠️ Development and contributing

Quack is written in Go. To build it on Linux, [install the dependencies](docs/guide.md#build-and-run) and run these commands from the repository root.

```sh
make
./quack .
```

Most editor code and tests live in [cmd/quack](cmd/quack). The [code map](ARCHITECTURE.md) points you to the files for each feature.

- **Found a bug?** [Open an issue](https://github.com/QuackEditor/Quack/issues/new) with your OS, Quack version, steps to reproduce and the expected and actual results.
- **Have a fix?** Work on a branch in your fork, add a regression test and run `make test`. [Open a pull request](https://github.com/QuackEditor/Quack/compare) explaining the fix and how you tested it.

<a name="support"></a>

## ☕ Support

<a href="https://www.buymeacoffee.com/stagas"><img src="https://cdn.buymeacoffee.com/buttons/v2/default-yellow.png" alt="Buy me a coffee" width="181" height="50"></a>

## 📄 License

[MIT](LICENSE) © stagas
