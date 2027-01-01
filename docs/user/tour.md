# Find your way around Quack

Use the command palette, read the status bar and hide distractions.

## Find an action

Press `Ctrl+Shift+P` to open the command palette. Type part of a name, such as `dup` for Duplicate Line, or a shortcut such as `Ctrl+/` to see what it does. Then use the arrow keys and Enter or click a result. Press Esc to return to your selection and sidebar search.

The palette remembers your last 30 distinct commands across projects and restarts. Recent matches appear newest first, just below any exact name or shortcut match. **Recent Commands** searches only that history.

![Command palette filtered to the split editor actions](images/palette.png)

## Read the status bar

The left side groups Git controls with the current file. Click the file path to copy its project-relative path. Buffer size and line count appear beside it when space allows. In a comparison, the numbers of added and removed lines take their place.

On the right, click the line and column to jump to a line or click the indentation to change it. The wrap icon beside the encoding and line ending toggles [word wrap](wrap.md). Click the language name to [change the highlighter](languages.md) or manage [language servers](servers.md).

Click the keyboard icon to switch modes. Selection and cursor counts appear beside the position when space allows.

Click **Tabs** or **Spaces** to select what Tab inserts and choose a width of 1–8 cells. The choice applies immediately to that file and stays with it across sessions. Changing the setting leaves existing text untouched. **Auto-detect** clears the override and checks the first 32 KiB of the current buffer, including any restored edits.

Hard tabs default to four cells because their display width isn't stored in the file.

For branch names and change counts, see [Review changes](changes.md).

## Focus on your text

Press `F11` to toggle full screen. With a text file open, press `Shift+F11` to toggle Zen mode. It hides the panels, tabs, line numbers, minimap and status bar and centers the current file in a column up to 100 characters wide. Other tabs stay open.

Use either mode on its own or combine them. Both commands are in the command palette.

## Move the window

Drag the Quack logo or the empty space beside the tabs to move the window. Double-click either to maximize or restore it. Drag an edge or corner to resize it. Closing the window keeps unsaved edits in the project session.

On macOS, the standard window controls sit above the sidebar search field. You can drag the empty space beside them. The duck sits to the right of the settings gear. On other platforms, look for the duck beside search and the window controls at the far right.
