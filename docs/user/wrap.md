# Read long lines without scrolling sideways

Wrap text to fit the pane and set a preference for each file.

Choose **Off**, **On** or **Auto** under **Settings → Preferences → Editor → Word wrap**. **Auto** wraps files Quack identifies as Plain text or Markdown, including README files, reStructuredText and AsciiDoc. It leaves code unwrapped.

**Auto** is the default. When you upgrade from the old two-way switch, **Off** becomes **Auto** and **On** stays on. Choosing **Off** in the new settings keeps wrapping off.

Press **Alt+Z**, click the wrap icon beside the line ending in the status bar, or choose **Toggle Word Wrap** in the command palette. The underline shows when wrapping is on. Quack remembers your choice for that file in the project across restarts, even if you change the default.

**Use Default Word Wrap** clears the choice for one file. **Settings → Preferences → Git & tools → Clear caches** clears all file wrap choices in the current project.

## Move through wrapped lines

Wrapping fits text to the pane without adding line breaks to saved or copied text. Markdown and plain text continue at the left edge. Code can also break after punctuation. Continuations use the line’s leading whitespace plus one indentation level, capped at half the available width. A long word can break between characters.

Use the arrow keys, Page Up and Page Down to move through screen rows. Shift extends your selection. Home and End stay on the current row. On the first row, Home still switches between the first nonblank character and the start. Ctrl+Home and Ctrl+End go to the ends of the file.

Vim `j` and `k` and Emacs Ctrl+N and Ctrl+P follow screen rows. Line commands, adding a cursor above or below, and rectangular selection use source lines. The status bar reports source positions.

## Comparisons and the minimap

**Split** and **Unified** comparisons wrap long lines by default so you can see edits at the ends of lines. Both sides honor the same per-file override. Opening a comparison leaves your editor settings unchanged. Clicking a continuation in a patch selects the source line for Git actions.

In a merge, the two versions line up with one another and the result skips alignment gaps. The wrap icon in the status bar changes the setting for the file being resolved.

The minimap shows wrapped rows, including continuation indents. Quack calculates the overview in the background. On very large files the scrollbar adjusts as Quack measures more rows. A jump far into a long line waits for the exact breaks. You can keep editing or move elsewhere to cancel it. Binary views keep their byte grid.
