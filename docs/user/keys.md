# Choose your keyboard mode

Switch between Regular, Vim and Emacs.

Click the current mode’s icon at the right end of the status bar, press `Ctrl+Shift+M` or run **Keyboard Mode** from the command palette. The current mode is highlighted. Choose **Regular**, **Vim** or **Emacs** with the arrow keys and Enter, or click a mode.

The change takes effect immediately and applies across projects. You can also change the mode under **Settings → Shortcuts**.

Your custom shortcuts take priority, followed by Vim or Emacs bindings and then the preset. Press `Ctrl+Shift+P` to look up a command by name or by its current shortcut. For example, in Emacs, `Ctrl+S` searches and `Ctrl+X Ctrl+S` saves. You can also run **Save File** or **Refresh Files** from the palette.

Movements, selections and edits apply at every cursor. Undo restores the whole edit. Searches and jumps take you to one destination. An explicit copy (`y` in Vim or `Alt+W` in Emacs) updates the system clipboard. Deletes and kills stay in Quack.

When the number of cursors matches, each cursor gets its own text back. To paste from another app, run **Paste and Indent** or **Paste Without Reindenting**.

## Vim

Files open in Normal mode. Check the status bar for the current mode and any unfinished command. To replace a word, type `ciw`, enter the new text and press `Esc`. Move to another word and press `.` to repeat the change.

| Action | Keys |
| --- | --- |
| Move, skip words, jump to line edges | `h j k l`, `w b e`, `0 ^ $` |
| Go to a line or matching bracket | `gg`, `G`, `12G`, `%` |
| Find a character on the line | `f`, `F`, `t` or `T` followed by the character |
| Enter Insert mode or open a line | `i a I A`, `o O` |
| Select characters or lines | `v`, `V` |
| Delete, change or copy | `d`, `c` or `y` with a motion or text object, such as `3dw`, `ciw` or `di"` |
| Work on whole lines | `dd`, `cc`, `yy`, `J` |
| Delete or replace a character, put text | `x`, `r` then a character, `p` or `P` |
| Undo, redo, repeat | `u`, `Ctrl+R`, `.` |
| Search forward or backward, repeat search | `/`, `?`, `n`, `N` |
| Save, save all, close tab, save and close | `:w`, `:wa`, `:q`, `:wq` then Enter |

Use `j` and `k` in lists and menus. Search, rename, palette and dialog fields open in Insert mode. Press `Esc` once to keep the text and enter Normal mode. Use `h` and `l` within the field, `j` and `k` for results or history, and `i` to resume typing. Press `Esc` again to dismiss.

Binary files open in Normal mode. Press `i` to overwrite bytes in the hex or ASCII column. In hex overwrite mode, `dd` writes one byte. Press `Esc` to cancel an unfinished byte and return to navigation.

## Emacs

Use `Ctrl+Space` to set the mark, then move to select text. Press `Ctrl+G` to cancel a selection, pending command or search. During incremental search, cancellation restores the starting cursors and scroll position.

| Action | Keys |
| --- | --- |
| Move by character, word or line | `Ctrl+B/F`, `Alt+B/F`, `Ctrl+P/N` |
| Move to line edges or file edges | `Ctrl+A/E`, `Alt+<` and `Alt+>` |
| Navigate results, menus and lists | `Ctrl+P` and `Ctrl+N` |
| Delete backward or forward | `Ctrl+H` and `Ctrl+D` |
| Cut or copy the selection | `Ctrl+W` and `Alt+W` |
| Kill to end of line or by word | `Ctrl+K`, `Alt+D`, `Alt+Backspace` |
| Paste a kill, then cycle through earlier kills | `Ctrl+Y`, then `Alt+Y` |
| Undo | `Ctrl+/` or `Ctrl+X U` |
| Search forward or backward as you type | `Ctrl+S` and `Ctrl+R`. Repeat to advance, press Enter to accept. |
| Open the command palette or Quick Open | `Alt+X`, `Ctrl+X Ctrl+F` |
| Save, save all, close tab | `Ctrl+X Ctrl+S`, `Ctrl+X S`, `Ctrl+X K` |
