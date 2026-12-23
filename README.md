<p align="center">
  <a href="https://quackeditor.github.io/Quack/"><img src="assets/icons/quack/in-app/wordmark.svg" width="296" alt="Quack"></a><br>
  <strong>A tiny, lightning-fast code editor.</strong><br>
  Free and open source for Linux, macOS, Windows and BSD.<br>
  ⚡ <a name="install-with-orz"></a><code>orz install quack</code>&ensp;or&ensp;
  <a name="install-with-mise"></a><code>mise use -g github:QuackEditor/Quack</code> (<a href="docs/install.md#mise-on-bsd">mise on BSD</a>)<br>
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

On Linux, macOS or Windows, [install and activate mise](https://mise.jdx.dev/getting-started.html) and run the command below. On BSD, use the [mise command for your system](docs/install.md#mise-on-bsd).

```sh
mise use -g github:QuackEditor/Quack
```

mise [waits 24 hours](https://mise.jdx.dev/configuration/settings.html#minimum_release_age) by default before picking up a new release.

With either package manager, run `quack .` in your project folder. On Linux and BSD, check the [system dependencies](docs/install.md) first.

For a direct download, pick your system below to get the [latest release](https://github.com/QuackEditor/Quack/releases/latest).

- 🍎 [macOS](#macos) · 🪟 [Windows](#windows) — See the first-launch steps below.
- 🐧 <a name="linux" href="docs/install.md#linux">Linux</a> · <a name="freebsd" href="docs/install.md#freebsd">FreeBSD</a> · <a name="netbsd" href="docs/install.md#netbsd">NetBSD</a> · <a name="openbsd" href="docs/install.md#openbsd">OpenBSD</a> — Install the listed packages, unpack the archive and run `./quack` inside the extracted folder.

Launch Quack and choose **Open folder**.

### macOS

Quack is ad-hoc signed but not yet notarized by Apple. Without a Developer ID signature, Gatekeeper may require manual approval on first launch.

1. Unzip the [Mac download](docs/install.md#macos) and move **Quack.app** to **Applications**.
2. Try to open Quack.
3. If macOS can’t verify the developer, go to **System Settings → Privacy & Security**.
4. Click **Open Anyway** and confirm.

**Terminal alternative** — This removes Quack’s quarantine flag. Use it only for downloads from [official Quack releases](https://github.com/QuackEditor/Quack/releases).

```sh
xattr -dr com.apple.quarantine /Applications/Quack.app
```

### Windows

Quack doesn’t yet have a trusted Windows code-signing certificate, so Microsoft SmartScreen may display a warning.

1. Choose **Extract All** on the [Windows ZIP](docs/install.md#windows), then run **quack.exe**. Keep the extracted files together.
2. If “Windows protected your PC” appears, click **More info**.
3. Click **Run anyway** if available.

These steps apply only to an unrecognized app from an [official Quack release](https://github.com/QuackEditor/Quack/releases). If Windows detects malware, don’t run the app.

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
