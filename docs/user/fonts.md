# Adjust text size and spacing

Scale the whole window or just the code.

Press `Ctrl+=` or `Ctrl+-` to zoom the code. Press `Ctrl+0` to return to the default size.

**Interface font** and **Code font** are separate, each with its own size from 10 to 36 px in steps of 0.5. **Interface size** applies to tab titles, the file tree, search results and every text field. Above 16 px it also enlarges the Git graph and file history, which then hide the commit hashes in a narrow sidebar.

Buttons, menus and the status bar use the interface font but stay compact. **Code size** applies to the editor. If you upgrade, the interface keeps the size you had. **Line height** and project zoom affect only the code.

Changes apply immediately and are saved across projects in `quack/settings.json` under the system config folder (usually `~/.config` on Linux and the BSDs, `~/Library/Application Support` on macOS and `%AppData%` on Windows). Set `XDG_CONFIG_HOME` to an absolute path to override it.

If Quack can't read the file, for example after a typo in a hand edit, the next change of a setting keeps it as `settings.json.bad` and writes a new one. Code zoom is saved separately per project until the default size changes. `Ctrl+0` returns to the configured code size.

## Interface scale

**Settings → Preferences → Interface & tabs → Interface scale** makes everything larger or smaller, from 75% to 400%. It applies immediately to this window and to windows you open later, as far as the display has room.

**Auto** follows the desktop and is one of the steps: at 100% on macOS and Wayland, which already scale the window themselves, otherwise at the desktop's scale. `QUACK_SCALE=1.5 ./quack .` overrides the setting for one launch and the windows opened from it.

Quack uses the desktop's Xft DPI on X11, including GNOME text scaling. It also accounts for the ratio between SDL window units and OpenGL pixels. Glyphs are rasterized at the target resolution. Restart after changing desktop DPI.

## Font choices and ligatures

Quack uses system fonts. Settings lists installed fonts from system font folders on macOS and Windows or via `fc-list` on Linux and the BSDs. **Code font** lists only monospace fonts. A saved font takes precedence.

On Linux and the BSDs, the default code font tries `QUACK_FONT`, earlier font overrides, JetBrains Mono in your user font directory, Fira Code, DejaVu Sans Mono and finally the Fontconfig monospace match. Set `QUACK_FONT` to a monospace TTF file if your font lives elsewhere.

Older Go Mono selections use an installed copy or fall back to **Default**. The default interface font is DejaVu Sans, the system sans-serif match or the code font. Titles use the bold file of the interface font. Quack thickens fonts that have none, including variable fonts.

**Code ligatures** lets fonts such as JetBrains Mono and Fira Code draw operators like `->`, `=>` and `!=` as joined symbols. You can still select and edit each character. Turn this off in Settings to see the individual characters.

## Emoji and Hebrew

Install **Noto Color Emoji** for color emoji in code, tabs, search and the file tree. In the editor, emoji and wide East Asian characters occupy two cells. A letter and its combining accents move and delete together. Quack tries installed fallback fonts for missing glyphs.

Install a font covering the scripts you use, such as Noto Sans CJK or Noto Sans Hebrew.

The editor displays Hebrew words and phrases right to left within the code grid. Numbers and code punctuation keep their positions. Copying, saving and keyboard navigation follow the original text order. Lines longer than 16 KiB stay in source order so scrolling can read just the visible text.

Full bidirectional paragraph layout and shaping across letters are unsupported.
