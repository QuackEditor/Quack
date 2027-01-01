# Keyboard shortcuts

Look up a key combination in Regular mode.

These shortcuts describe **Regular**, the default [keyboard mode](keys.md). Press `Ctrl+Shift+M` to switch to Vim or Emacs throughout Quack. You can [change any of them](bindings.md) or use the ones from another editor.

For other layouts see [Vim and Emacs](keys.md). See also [split editors](split.md#keyboard-shortcuts), [terminal keys](terminal.md#text-tabs-and-shortcuts), [folding](fold.md#fold-by-level) and [code navigation](symbols.md#commands-and-shortcuts).

## Settings and navigation

| Action | Shortcut |
| --- | --- |
| Open or close Settings | Ctrl+, |
| Command palette | Ctrl+Shift+P |
| Choose keyboard mode | Ctrl+Shift+M |
| Open by file name, optionally with a position such as `main.go:27:5` | Ctrl+P, arrows, Enter |
| Find a declaration in this draft | Ctrl+P, type `@name`, Enter |
| Request completion from the language server, nearby words or a hint provider | Ctrl+Space |
| Request an inline hint from the project provider | Ctrl+Alt+Space |
| Accept the current completion and request the next one | Ctrl+Enter |
| Complete a word and cycle forward or backward through matches | Tab, Shift+Tab |
| Search the project using a short, single-line selection | Ctrl+Shift+F, arrows, Enter |
| Focus the search when no file or list has focus | Tab |
| Find in file | Ctrl+F, Enter for the next match |
| Repeat the last Find, even after closing it | F3 or Shift+F3 |
| Next or previous project result | F4 or Shift+F4 |

## Git and movement

| Action | Shortcut |
| --- | --- |
| Toggle Git changes in the file tree | Ctrl+Shift+G |
| Search Git history with the graph focused (Regular mode) | Ctrl+F |
| Next or previous Git change in this file | F7 or Shift+F7 |
| Next or previous changed file | F8 or Shift+F8 |
| Replace in file | Ctrl+H, Tab to replacement, Enter to replace, Ctrl+Enter for all |
| Go to a line, line and column, or percentage, such as `123:45` or `75%` | Ctrl+G |
| Copy the project-relative path and text position or hex offset | Ctrl+Shift+C |
| Jump to the matching bracket | `Ctrl+Shift+\` |
| Jump to the last edit across files | Ctrl+Shift+Backspace |
| Go back or forward through recent jumps | Alt+Left or Alt+Right |
| Rename a file or folder | F2 or right-click → Rename |
| Reveal the active file in the tree | Ctrl+Shift+E |

## Selections and cursors

| Action | Shortcut |
| --- | --- |
| Add a cursor | Alt+click |
| Add a cursor above or below | Ctrl+Alt+Up or Ctrl+Alt+Down |
| Remove the last extra cursor | Ctrl+U |
| Select the next occurrence | Ctrl+D |
| Select all occurrences | Ctrl+Alt+D |
| Make a rectangular selection by display column | Alt+Shift+drag |
| Expand or shrink a selection | Alt+Shift+Right or Left |
| Undo a cursor move or selection change | Ctrl+Shift+U |
| Move within a name such as `getUserID` | Ctrl+Alt+Left or Right, add Shift to select |
| Delete backward or forward, removing any intervening whitespace on the first press and the token on the next | Ctrl+Backspace or Ctrl+Delete |
| Skip a match by moving only the newest selection | Ctrl+Shift+D |
| Split the selection into cursors at the end of each selected line | Ctrl+Shift+L |
| Search and replace across the project | Ctrl+Shift+H, Tab between fields, Enter |
| Replace all in one selected block | Ctrl+Alt+R |

## Lines and clipboard

| Action | Shortcut |
| --- | --- |
| Select, delete or join lines | Ctrl+L, Ctrl+Shift+K or Shift+Delete, Ctrl+J |
| Move lines up or down | Alt+Up or Alt+Down |
| Duplicate lines above or below | Alt+Shift+Up or Alt+Shift+Down |
| Copy or cut selected text, or whole lines when nothing is selected | Ctrl+C, Ctrl+X |
| Paste with automatic indentation or keep the copied indentation | Ctrl+V, Ctrl+Shift+V |
| Select all | Ctrl+A |
| Undo and redo | Ctrl+Z, Ctrl+Shift+Z or Ctrl+Y |
| Indent, unindent, toggle line comments | Tab, Shift+Tab, Ctrl+/ |

## Tabs and files

| Action | Shortcut |
| --- | --- |
| Next or previous tab | Ctrl+Tab, Ctrl+Shift+Tab |
| Switch between the last two open tabs | Alt+Q |
| Switch to a tab by position | Ctrl+1 through Ctrl+9 |
| Keep the preview tab open | Ctrl+Shift+Enter |
| New unnamed tab | Ctrl+N |
| Reopen a closed tab | Ctrl+Shift+T |
| Save one or all | Ctrl+S, Ctrl+Shift+S |
| Close tab | Ctrl+W |
| Close tab and discard changes without asking | Ctrl+click the × or middle-click the tab |
| Close the window when no tabs are open | Ctrl+W |
| Leave a search or collapse selections | Esc |
| Refresh files and check for disk changes | Ctrl+R |
| Review unresolved edits | Ctrl+Shift+R |
| Scroll horizontally | Shift+wheel or horizontal trackpad scroll |
| Zoom code or reset | Ctrl+=, Ctrl+-, Ctrl+0 |
| Quit and keep drafts | Ctrl+Q or close the window |
