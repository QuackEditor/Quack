# Edit side by side

See two parts of one file or keep a second file in view.

1. Open a file. Press `Ctrl+Alt+\` to split right or `Ctrl+Alt+-` to split down.
2. Click the new pane. Scroll to another function, or use `Ctrl+P` to open a different file there.
3. Drag the divider to give the longer lines more room.

![Two views of main.go with independent cursor positions](images/split.png)

## Open files in a group

Right-click a file tab and choose **Split Editor Right** or **Split Editor Down**. The top row shows the project and active file. Each group gets a full-width tab bar below the window controls.

Both groups show the same file. Each view has its own selections, scroll position and minimap. Click or drag either minimap to scroll that view. Edits, undo and saves apply to the shared document. Closing one view leaves the other open.

Click in a group to focus it, then open a file from the tree or Quick Open. If the file is already open, Quack takes you to its group. Each group has its own preview tab. Use **+** to create a new tab in that group. Scroll over a pane to read it without moving keyboard focus.

Press `Ctrl+Shift+T` or choose **Reopen Closed Tab** on a group's tab bar to restore its most recently closed tab. If another group still has the file open, the restored view shares its draft and keeps its own caret and scroll position. If you just closed the last tab in a group, reopening it also brings back the split.

## Move and resize panes

Drag a tab to another group's tab bar to place it between tabs, or drop it in the middle of the editor to move it there. Drop it near an edge to split in that direction. If it's the only tab in its group, dropping it at its own edge gives you a second view. Press Esc to cancel a drag.

Drag a divider to resize a group. Where dividers meet, drag the intersection to resize both directions at once. Double-click a divider to split the space equally or double-click the intersection to reset both directions.

Click the four corners at the right of a tab bar to maximize that group and click again to restore the layout. When the window gets too small, Quack temporarily shows just the focused group. Git reviews, extension pages and Zen mode use the full editor area.

## Keyboard shortcuts

| Action | Default shortcut |
| --- | --- |
| Split right or down | `Ctrl+Alt+\` or `Ctrl+Alt+-` |
| Focus the previous or next group | `Ctrl+Alt+PageUp` or `Ctrl+Alt+PageDown` |
| Move the tab to the previous or next group | Add `Shift` to either focus shortcut |
| Shrink or grow the focused group | `Ctrl+Alt+[` or `Ctrl+Alt+]` |
| Maximize or restore | `Ctrl+Alt+M` |
| Switch tabs within a group | `Ctrl+Tab`, `Ctrl+Shift+Tab` or `Ctrl+1` through `Ctrl+9` |

Quack remembers the layout when you reopen the project. Click the inward chevrons beside the panel buttons on the top row to bring everything back to a single tab bar. **Join All Editor Groups** also appears in the tab menu and command palette. Each file keeps one tab, with the focused view preserved.
