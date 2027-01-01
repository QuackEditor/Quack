# Change several places at once

Rename repeated text or add the same ending to several lines.

1. Select the first word you want to change.
2. Press `Ctrl+D` to add the next match. Use `Ctrl+Shift+D` to skip one, or `Ctrl+Alt+D` to select them all.
3. Type once to replace every selection. Press Esc to return to one cursor.

To choose unrelated spots, hold Alt and click each one. Use `Ctrl+U` to remove the last extra cursor.

![Three occurrences of Pond selected together](images/cursors.png)

## Copy and paste several lines

With several empty cursors, Copy and Cut take each distinct line once in cursor order, up to 8 MiB in total. Cut removes text only after the clipboard accepts it. Multiline paste aligns the block to each destination and keeps relative indentation. Both paste shortcuts follow the file’s line endings.

To append text to several lines, select them, press `Ctrl+Shift+L` and type. Blank lines inside the selection get a cursor too. Quack has no fixed cursor count limit. Large edits use more memory and can take longer. A rectangle stops at the end of each short line.

## Select a column

Hold Alt and Shift while dragging across several lines. This makes a rectangle, which is useful for changing one column of a table. See [selection shortcuts](shortcuts.md).
