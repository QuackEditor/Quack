<p align="center">
  <a href="https://quackeditor.com/"><img src="assets/icons/quack/in-app/wordmark.svg" width="296" alt="Quack"></a><br>
  <strong>A tiny, lightning-fast code editor.</strong><br>
  Free and open source for Linux, macOS, Windows and BSD.<br>
  ⚡ <a name="install-with-orz"></a><code>orz install quack</code>&ensp;or&ensp;
  <a name="install-with-mise"></a><code>mise use -g github:QuackEditor/Quack</code> (<a href="docs/user/install.md#mise-on-bsd">mise on BSD</a>)<br>
  <a href="https://quackeditor.com/">Website</a>&nbsp;·&nbsp;<a href="#downloads">Downloads</a>&nbsp;·&nbsp;<a href="docs/user/README.md">Guide</a>
</p>

https://github.com/user-attachments/assets/8147c61a-1068-49eb-a044-329a1bf1e1b1

<p align="center">
  🎬 <em>Encore</em> · 2 min 16 sec ·
  <a href="https://github.com/QuackEditor/Quack/releases/download/v0.10.0/quack-encore.mp4">1080p60 MP4</a>
</p>

## 🦆 What can the duck do?

- 🧩 **[Extensions](docs/user/extensions.md)** — Install extensions from the [directory](https://quackeditor.com/extensions/) or Git, or [write your own in TypeScript](https://quackeditor.com/extensions/docs/).
- 🖼️ **[Rich WebViews for extensions](docs/user/views.md#webviews)** — Build interactive tools with HTML, CSS and JavaScript using [Ombrine](https://github.com/ombrine/ombrine). In local projects, open them in a tab or dock them in the right sidebar.
- 🪟 **[Split editors](docs/user/split.md)** — Drag a tab to an edge to work side by side, or split one file to edit two places at once.
- 💻 **[Terminal](docs/user/terminal.md)** — Run shells in tabs or side by side in split panes, powered by [termemu](https://github.com/ricochet1k/termemu). Press **Ctrl + Backtick** to hide or show the panel while your commands keep running.
- 💡 **[Language servers](docs/user/servers.md)** — Jump to definitions, find references, rename symbols and see diagnostics as you type. Add support for more languages through extensions.
- 🛠️ **[Formatting and tests](docs/user/tools.md#formatters)** — Use extensions to format a selection or a whole file, automatically format files on save, and [run individual tests](docs/user/tools.md#test-targets-and-drafts).
- 🌿 **[Built-in Git](docs/user/history.md)** — Explore the commit graph, stage individual lines, rebase interactively and resolve conflicts in a three-way merge editor.
- 📂 **[Workspaces](docs/user/workspaces.md)** — Open local and SSH folders together, search across them and [switch Git repositories](docs/user/workspace-git.md) from the status bar.
- 🌐 **[Remote editing](docs/user/remote.md)** — Open a folder over SSH, edit files on the server and keep unsaved drafts on your machine.
- ⌨️ **[Vim and Emacs modes](docs/user/keys.md)** — Use familiar bindings throughout Quack, even in search boxes. [Customize shortcuts](docs/user/bindings.md) in any mode.
- ✍️ **[Multiple cursors and macros](docs/user/snippets.md)** — Edit many places at once or record a sequence of edits and replay it.
- 📝 **[Session recovery](docs/user/recovery.md)** — Reopen a project with your tabs, selections and unsaved edits right where you left them.

<a name="downloads"></a>

## 📥 Bring the duck home

**With a package manager:** run one of these, then `quack .` in your project folder. 🦆

[orz](https://superarch.org/orz) on **Linux**, **macOS** or **BSD**, no root needed:

```sh
orz install quack
```

[mise](https://mise.jdx.dev/getting-started.html) on **Linux**, **macOS** or **Windows** (**BSD** has [its own command](docs/user/install.md#mise-on-bsd)). By default, mise [waits 24 hours](https://mise.jdx.dev/configuration/settings.html#minimum_release_age) before it picks up a new release.

```sh
mise use -g github:QuackEditor/Quack
```

[Scoop](https://scoop.sh) on **Windows**:

```powershell
scoop bucket add quack https://github.com/QuackEditor/scoop-bucket
scoop install quack/quack
```

On **Ubuntu** 24.04, **Debian** 13 or newer, download the `.deb` for [Intel / AMD](https://github.com/QuackEditor/Quack/releases/latest/download/quack-linux-amd64.deb) or [ARM64](https://github.com/QuackEditor/Quack/releases/latest/download/quack-linux-arm64.deb):

```sh
sudo apt install ./quack-linux-*.deb
```

On **Fedora**, download the `.rpm` for [Intel / AMD](https://github.com/QuackEditor/Quack/releases/latest/download/quack-linux-amd64.rpm) or [ARM64](https://github.com/QuackEditor/Quack/releases/latest/download/quack-linux-arm64.rpm):

```sh
sudo dnf install ./quack-linux-*.rpm
```

Both install everything the duck needs, with a menu entry. On **openSUSE**, use [zypper](docs/user/install.md#linux).

**Or download it:**

| System | Download | First launch |
| --- | --- | --- |
| 🍎 **macOS** | [Apple Silicon](https://github.com/QuackEditor/Quack/releases/latest/download/quack-darwin-arm64.zip) · [Intel](https://github.com/QuackEditor/Quack/releases/latest/download/quack-darwin-amd64.zip) | [See below](#macos) |
| 🪟 **Windows** | [Intel / AMD](https://github.com/QuackEditor/Quack/releases/latest/download/quack-windows-amd64.zip) · [ARM64](https://github.com/QuackEditor/Quack/releases/latest/download/quack-windows-arm64.zip) | [See below](#windows) |
| 🐧 **Linux** | [Intel / AMD](https://github.com/QuackEditor/Quack/releases/latest/download/quack-linux-amd64.tar.gz) · [ARM64](https://github.com/QuackEditor/Quack/releases/latest/download/quack-linux-arm64.tar.gz) | Install the <a name="linux" href="docs/user/install.md#linux">packages</a>, unpack, run `./quack` in the `quack` folder |
| 😈 **FreeBSD** | [Intel / AMD](https://github.com/QuackEditor/Quack/releases/latest/download/quack-freebsd-amd64.tar.gz) · [ARM64](https://github.com/QuackEditor/Quack/releases/latest/download/quack-freebsd-arm64.tar.gz) | Install the <a name="freebsd" href="docs/user/install.md#freebsd">packages</a>, unpack, run `./quack` in the `quack` folder |
| 🚩 **NetBSD** | [Intel / AMD](https://github.com/QuackEditor/Quack/releases/latest/download/quack-netbsd-amd64.tar.gz) · [ARM64](https://github.com/QuackEditor/Quack/releases/latest/download/quack-netbsd-arm64.tar.gz) | Install the <a name="netbsd" href="docs/user/install.md#netbsd">packages</a>, unpack, run `./quack` in the `quack` folder |
| 🐡 **OpenBSD** | [Intel / AMD](https://github.com/QuackEditor/Quack/releases/latest/download/quack-openbsd-amd64.tar.gz) · [ARM64](https://github.com/QuackEditor/Quack/releases/latest/download/quack-openbsd-arm64.tar.gz) | Install the <a name="openbsd" href="docs/user/install.md#openbsd">packages</a>, unpack, run `./quack` in the `quack` folder |

Then choose **Open folder**. The [install page](docs/user/install.md) shows how to get the `quack` command in your terminal. **Linux** and **BSD** need the packages with orz and mise too, but not with the `.deb` or `.rpm`.

### macOS

Apple hasn’t met our duck yet (Quack isn’t notarized), so **macOS** may stop it at the door the first time.

1. Unzip the [Mac download](docs/user/install.md#macos), move **Quack.app** to **Applications** and try to open it.
2. If **macOS** can’t verify the developer, go to **System Settings → Privacy & Security**, click **Open Anyway** and confirm.

Prefer the terminal? This removes the quarantine flag. Only use it for downloads from the [official releases](https://github.com/QuackEditor/Quack/releases).

```sh
xattr -dr com.apple.quarantine /Applications/Quack.app
```

### Windows

Choose **Extract All** on the [**Windows** ZIP](docs/user/install.md#windows), keep the files together and run **quack.exe**.

**Windows** doesn’t know our duck yet either (no trusted code-signing certificate), so SmartScreen may say “Windows protected your PC”. If your download is from the [official releases](https://github.com/QuackEditor/Quack/releases), click **More info**, then **Run anyway** if it’s offered. If **Windows** reports malware instead, don’t run it.

<a name="performance"></a>

## ⚡ Fast little feet

Across 14 Linux benchmarks with local history off, Quack was **3.16× as fast as Sublime Text**, **16.27× as fast as Zed** and **16.06× as fast as VSCodium** on average over completed tests. Quack launched and saved the first edit in **118 ms** and made and saved **262,144 edits in 117 ms** on a RAM disk.

The chart also compares SSD saves with Timeline off and on in Quack and VSCodium. [How we tested](docs/performance.md)

[![Startup, edits and saves with and without local history for Quack, Sublime Text, Zed and VSCodium on a Linux RAM disk and SSD](docs/quack-benchmark.png)](docs/quack-benchmark.png)

## 🛠️ Build it, fix it, feed it

Quack is written in Go. To build it on Linux, [install the dependencies](docs/contributing.md#build-and-run) and run these commands from the repository root.

```sh
make
./quack .
```

Most editor code and tests live in [cmd/quack](cmd/quack). The [code map](ARCHITECTURE.md) points you to the files for each feature.

- **Found a bug?** [Open an issue](https://github.com/QuackEditor/Quack/issues/new) with your OS, Quack version, steps to reproduce and the expected and actual results.
- **Have a fix?** Work on a branch in your fork, add a regression test and run `make test`. [Open a pull request](https://github.com/QuackEditor/Quack/compare) explaining the fix and how you tested it.

<a name="support"></a>

## 🍞 Bread for the duck

**Goal met: the duck is going to meet Apple!** 🍎 You raised the $99 for a year of the Apple Developer Program, so we can sign and notarize Quack and Macs can welcome it without a fuss. Thank you!

<img src="assets/goal.svg" width="616" alt="Goal met: $99 of $99 raised"><br>
**$99** raised of **$99**. ✅

**Next goal: introduce the duck to Windows.** 🪟 An [open source code-signing certificate](https://shop.certum.eu/open-source-code-signing-on-simplysign.html) costs €49. It puts a verified name on Quack, so Windows can start getting to know it. SmartScreen may still ask questions until the duck has built up a reputation.

<img src="assets/goal-windows.svg" width="616" alt="€29.11 raised of the €49 goal"><br>
**€29.11** raised of **€49**. Every crumb helps!

```
bitcoin:bc1qjs7af45y6cea5c7dq0w2et0yjlp3dy5rxclzps?message=quack
```
```
litecoin:ltc1q6x0fag0pmlm9tgaw06fhkqm6ykhkktmx26m83n?message=quack
```

<a href="bitcoin:bc1qjs7af45y6cea5c7dq0w2et0yjlp3dy5rxclzps?message=quack"><img src="assets/btc.png" width="300" alt="Bitcoin Quack Address"></a>
<a href="litecoin:ltc1q6x0fag0pmlm9tgaw06fhkqm6ykhkktmx26m83n?message=quack"><img src="assets/ltc.png" width="300" alt="Litecoin Quack Address"></a>

<br />

<a href="https://www.buymeacoffee.com/stagas"><img src="https://cdn.buymeacoffee.com/buttons/v2/default-yellow.png" alt="Buy me a coffee" width="181" height="50"></a>

## 💬 Come say hello

Join us in [#go-quack](https://web.libera.chat/#go-quack) on Libera.Chat IRC. Ask a question, share what you’re building with Quack, or just say hi. Everyone’s welcome!

## 📄 License

[MIT](LICENSE) © stagas
