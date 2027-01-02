# Settings reference

Find a preference and see how it affects your editor.

Click the gear or press `Ctrl+,` to open the Settings window. Close it or press `Ctrl+,` again to return to the editor. Changes are saved as you make them.

Use `Ctrl+1` for **Preferences**, `Ctrl+2` for **Shortcuts** and `Ctrl+3` for **Extensions**. Use `Ctrl+Tab` or `Ctrl+Shift+Tab` to cycle through them.

In **Preferences**, type to find a setting across categories or press `Ctrl+F` to focus the search field. Press Enter to focus a result and Esc to clear the search. On small displays a category menu replaces the sidebar.

| Preferences | Settings |
| --- | --- |
| **Theme & fonts** | Built-in and installed themes, logo color, fonts, sizes, line height and ligatures |
| **Interface & tabs** | Scale, status bar color and tab shape |
| **Editor** | Line numbers, highlighting, indent guides, minimap, word wrap, caret, Find and scrolling |
| **Code assistance** | Inline hints, provider, language servers, semantic highlighting and diagnostic scope |
| **Git & tools** | Git auto-fetch, avatars, executables, search paths and caches |

Use **Shortcuts** to choose a keyboard mode, preset or [shortcut for each command](bindings.md). **Extensions** lets you [find, install and update extensions](extensions.md#use-an-extension) and manage project permissions.

## Where Quack looks for settings

The Settings window saves your **global preferences** for all projects. For **local settings**, create a `.quack` folder in the root of the project you opened and put `settings.json` inside it.

| Platform | Global file by default | Local file relative to the project root |
| --- | --- | --- |
| Linux, FreeBSD, NetBSD and OpenBSD | `~/.config/quack/settings.json` | `.quack/settings.json` |
| macOS | `~/Library/Application Support/quack/settings.json` | `.quack/settings.json` |
| Windows | `%APPDATA%\quack\settings.json` | `.quack\settings.json` |

On any platform, if `XDG_CONFIG_HOME` is an absolute path, Quack looks for `quack/settings.json` under that directory instead of the default location.

If the global file is missing, Quack checks the same configuration directory for `qe/settings.json`, then `qc/settings.json` from older versions. If none exists, Quack uses its built-in defaults. The next change you make in Settings writes to `quack/settings.json`.

Quack looks for the local file only at the project root. For each file you open, it also checks for `.editorconfig` from the file’s folder up to the project root or the first `root = true`. The project’s `editor` rules override EditorConfig, then matching `languages` rules take precedence. Explicit indentation and wrapping choices for a file win over both.

See the [project settings example](project.md#override-the-defaults) for the local file format. After editing project rules, run **Reload Project Settings**, then **Show Effective File Settings** to see which values apply to the current file and where they came from.

## Keyboard and tools

**[Keyboard mode](keys.md)** switches between Regular, Vim and Emacs.

**Clear caches** resets the window's display caches and the current project's per-file word wrap choices. It also deletes saved Git avatars, failed lookups and cached extension indexes and images across projects. See [caches and saved data](storage.md) for folder locations on each platform. Your preferences, open tabs, drafts and undo history stay intact.

**[Language servers (LSP)](servers.md)** checks supported files for errors and warnings, shows details on hover and adds navigation and rename actions to the right-click menu. It’s off by default.

**[Semantic highlighting](servers.md)** lets the active language server refine the colors of functions, methods and types. It defaults to on. While LSP is off, the switch is inactive and shows whether your choice is saved for later.

## Reading and navigation

**Indent guides** draw a vertical line for each indentation level using the file's tab size. They follow spaces and tabs and continue across short gaps. Quack estimates nesting from whitespace and looks at most eight lines and 512 bytes in either direction to bridge empty lines.

**Minimap** shows an overview of the file and its Git changes along the right edge. Click to jump or drag the highlighted area to scroll without moving the caret. It's on by default. The editor shows a scrollbar instead when the minimap is off or would leave less than about 60 columns for unwrapped lines.

In a split layout, each group keeps its minimap until there’s room for fewer than about 32 columns. Set its width from 64 to 176 pixels beside the switch in Settings.

Quack samples up to 1,024 lines and the first 100 columns of each line in the background. Colors are approximate. Scrolling and changing the window height reuse the cached overview. Git and Problems markers stay sharp as the text scales.

**Smooth caret blinking** fades the 1.5 px text caret in and out over a 1.2 second cycle. Turn it off for a sharp blink. In either mode, the caret stays visible while you type or scroll and rests fully visible after 10 seconds of inactivity.

See [scrolling](scroll.md), [fonts](fonts.md), [themes](appearance.md) and [project settings](project.md).
