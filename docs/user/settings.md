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

## Keyboard and tools

**[Keyboard mode](keys.md)** switches between Regular, Vim and Emacs.

**Clear caches** resets the window's display caches and the current project's per-file word wrap choices. It also deletes saved Git avatars and failed lookups across projects. Quack rebuilds the caches as needed. Your preferences, open tabs, drafts and undo history stay intact.

**[Language servers (LSP)](servers.md)** checks supported files for errors and warnings, shows details on hover and adds navigation and rename actions to the right-click menu. It’s off by default.

**[Semantic highlighting](servers.md)** lets the active language server refine the colors of functions, methods and types. It defaults to on. While LSP is off, the switch is inactive and shows whether your choice is saved for later.

## Reading and navigation

**Indent guides** draw a vertical line for each indentation level using the file's tab size. They follow spaces and tabs and continue across short gaps. Quack estimates nesting from whitespace and looks at most eight lines and 512 bytes in either direction to bridge empty lines.

**Minimap** shows an overview of the file and its Git changes along the right edge. Click to jump or drag the highlighted area to scroll without moving the caret. It's on by default. The editor shows a scrollbar instead when the minimap is off or would leave less than about 60 columns for unwrapped lines.

In a split layout, each group keeps its minimap until there’s room for fewer than about 32 columns. Set its width from 64 to 176 pixels beside the switch in Settings.

Quack samples up to 1,024 lines and the first 100 columns of each line in the background. Colors are approximate. Scrolling and changing the window height reuse the cached overview. Git and Problems markers stay sharp as the text scales.

**Smooth caret blinking** fades the 1.5 px text caret in and out over a 1.2 second cycle. Turn it off for a sharp blink. In either mode, the caret stays visible while you type or scroll and rests fully visible after 10 seconds of inactivity.

See [scrolling](scroll.md), [fonts](fonts.md), [themes](appearance.md) and [project settings](project.md).
