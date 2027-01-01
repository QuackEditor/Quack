# Command palette reference

Find commands by name, shortcut or open file.

Press `Ctrl+Shift+P` and type part of a file path to switch to any open tab, including drafts and tabs past the ninth. You can also search for these commands by name.

[Jump to the alphabetical command list](#built-in-commands-by-name).

## What commands do

| Command | What it does |
| --- | --- |
| Search Jump History | Finds a previous location by path or position. |
| Switch Between Source and Test | Looks in the same folder for pairs such as `edit.go` and `edit_test.go`, `app.ts` and `app.spec.ts`, or `main.py` and `test_main.py`. |
| Convert Indentation to Tabs / Spaces | Changes leading indentation on the current or selected lines using the current tab width. |
| Change File Encoding | Chooses UTF-8 with or without a byte order mark (BOM), then writes it on the next save. Some programs only read files that start with a BOM, such as games that load `.yml` translations. You can also click the encoding in the status bar. Existing files keep the encoding they have. |
| Change Language | Picks a [syntax highlighter](languages.md) for the current file or restores automatic detection. |
| Filter Lines Containing / Excluding | Enter a query to preview up to 3,000 matching or nonmatching lines. Enter jumps to a line. Esc closes the preview. Neither changes the text. |
| Copy Selection to New File / Move Selection to New File | Select one range and enter a new name in the same folder. Quack creates the file before changing the source. Undo in the source restores moved text and keeps the new file and its edits intact. Works locally, and over SSH on filesystems supporting hard links. |
| Show Unsaved Tabs | Filters the tab list to drafts and conflicts. Type a path to narrow the results. |
| Open Git Changed File | Searches the latest local Git status by file path, including individual files in new folders. |
| Toggle Git Changes in Tree | Shows only changed files and their parent folders. Toggle again to restore the full tree. |
| Toggle Current Line Blame | Shows who last changed the line at the primary caret. |
| Toggle File Blame | Adds an author and age column to the editor gutter. |
| Copy Original Git Lines | Copies removed lines from the open inline diff or the change at the cursor. The diff uses LF line endings. |
| Trim Trailing Whitespace | Removes spaces and tabs from the ends of the selected lines or the current line. |
| Select Inside Brackets | Selects the contents of a bracket pair at the cursor or the nearest enclosing pair. Uses the same textual matching as bracket jumps. |
| Open Copied Location | Opens a project location from the clipboard, such as `cmd/quack/hex.go:127:5` or `image.png:0x40`. Alt+Left takes you back. |
| Swap Selection Ends | Moves each cursor to the other end of its selection. |
| Insert Line Above / Below | Adds an indented blank line without splitting the current line. |
| Add Cursor Above / Below | Adds one cursor at the same display column where possible. |
| Paste One Line per Cursor | Distributes clipboard lines in cursor creation order, like Copy. Counts must match and selections must be separate. Ctrl+V still pastes the full clipboard at each cursor. |
| Next / Previous Matching File | Skips to the first match in another file in the project results. |
| Copy Matching Paths | Copies each path once, in result order. A notice indicates an ongoing or limited search. |
| Toggle Current Git Change | Opens or closes the inline diff at the cursor. |
| Next / Previous Changed File in Git | Previews available changes in tree order and reveals the file, even inside a collapsed folder. |
| New File / New Folder | Creates a single entry in the selected folder, the active file’s folder or the project root. Existing entries are protected. |
| Open Containing Folder | Opens the active file’s folder in the desktop file manager. |
| Copy Absolute Path | Copies the full path of a text or binary file. |
| Close Other Saved Tabs | Keeps the active tab, pinned tabs, drafts, conflicts and files still saving. |

## Built-in commands by name

Use `Ctrl+Shift+P` to run any available command. The keys below are the defaults for Regular mode. A dash means you can use the palette or [assign your own shortcut](bindings.md). Extensions can add more commands.

### A to D

| Command | Default shortcut |
| --- | --- |
| Accept Completion and Request Next | `Ctrl+Enter` |
| Accept Next Word of Completion | `Ctrl+\` |
| Add Cursor Above | `Ctrl+Alt+Up` |
| Add Cursor Below | `Ctrl+Alt+Down` |
| Add Folder to Workspace... | — |
| Add SSH Folder to Workspace... | — |
| Change File Encoding | — |
| Change Language | — |
| Close Comparison | — |
| Close Other Saved Tabs | — |
| Close Tab | `Ctrl+W` |
| Close Terminal | — |
| Compare with File | — |
| Compare with Last Save | — |
| Compare with Tab | — |
| Complete Nearby Word | `Ctrl+Space` |
| Convert Indentation to Spaces | — |
| Convert Indentation to Tabs | — |
| Convert to Lowercase | — |
| Convert to Uppercase | — |
| Copy Absolute Path | — |
| Copy File Location | `Ctrl+Shift+C` |
| Copy Matching Paths | — |
| Copy Original Git Lines | — |
| Copy Selection to New File | — |
| Copy Terminal Selection | — |
| Copy | `Ctrl+C` |
| Cut | `Ctrl+X` |
| Delete Line | `Ctrl+Shift+K` |
| Duplicate Line Down | `Alt+Shift+Down` |
| Duplicate Line Up | `Alt+Shift+Up` |

### E to H

| Command | Default shortcut |
| --- | --- |
| Expand Selection | `Alt+Shift+Right` |
| Filter Lines Containing | — |
| Filter Lines Excluding | — |
| Filter Project Search Files | — |
| Find Hex Bytes | `Ctrl+Alt+F` |
| Find in File | `Ctrl+F` |
| Find in Project | `Ctrl+Shift+F` |
| Find Next | `F3` |
| Find Previous | `Shift+F3` |
| Focus Next Editor Group | `Ctrl+Alt+PageDown` |
| Focus Previous Editor Group | `Ctrl+Alt+PageUp` |
| Fold 1 | — |
| Fold 2 | — |
| Fold 3 | — |
| Fold 4 | — |
| Fold 5 | — |
| Fold 6 | — |
| Fold All | — |
| Fold by Level | — |
| Fold | `Ctrl+Shift+[` |
| Go Back | `Alt+Left` |
| Go Forward | `Alt+Right` |
| Go to Line, Column or Percentage | `Ctrl+G` |
| Go to Symbol | — |
| Grow Editor Group | `Ctrl+Alt+]` |

### I to M

| Command | Default shortcut |
| --- | --- |
| Insert Line Above | — |
| Insert Line Below | — |
| Insert Snippet | — |
| Join All Editor Groups | — |
| Join Lines | `Ctrl+J` |
| Jump to Last Edit | `Ctrl+Shift+Backspace` |
| Jump to Matching Bracket | `Ctrl+Shift+\` |
| Keep Preview Open | `Ctrl+Shift+Enter` |
| Keyboard Mode | `Ctrl+Shift+M` |
| Move Line Down | `Alt+Down` |
| Move Line Up | `Alt+Up` |
| Move Selection to New File | — |
| Move Tab to Next Editor Group | `Ctrl+Alt+Shift+PageDown` |
| Move Tab to Previous Editor Group | `Ctrl+Alt+Shift+PageUp` |
| Move to Next Subword | `Ctrl+Alt+Right` |
| Move to Previous Subword | `Ctrl+Alt+Left` |

### N to R

| Command | Default shortcut |
| --- | --- |
| New File | — |
| New Folder | — |
| New Local Terminal | — |
| New Tab | `Ctrl+N` |
| New Terminal | — |
| New Window | — |
| Next Changed File in Git | `F8` |
| Next Git Change | `F7` |
| Next Matching File | — |
| Next Project Result | `F4` |
| Next Terminal | — |
| Open Containing Folder | — |
| Open Copied Location | — |
| Open Folder in New Window | — |
| Open Git Changed File | — |
| Open Settings | `Ctrl+,` |
| Open Workspace... | — |
| Paste and Indent | `Ctrl+V` |
| Paste into Terminal | — |
| Paste One Line per Cursor | — |
| Paste Without Reindenting | `Ctrl+Shift+V` |
| Pin or Unpin Tab | — |
| Previous Changed File in Git | `Shift+F8` |
| Previous Git Change | `Shift+F7` |
| Previous Matching File | — |
| Previous Project Result | `Shift+F4` |
| Previous Terminal | — |
| Quick Open | `Ctrl+P` |
| Recent Commands | — |
| Recover Deleted File... | — |
| Redo | `Ctrl+Shift+Z` |
| Refresh Comparison | — |
| Reload Project Settings | — |
| Remove Last Cursor | `Ctrl+U` |
| Reopen Closed Tab | `Ctrl+Shift+T` |
| Reopen Window | — |
| Replace All in Selection | `Ctrl+Alt+R` |
| Replace in File | `Ctrl+H` |
| Replace in Project | `Ctrl+Shift+H` |
| Replay Macro | — |
| Request Inline Hint | `Ctrl+Alt+Space` |
| Restart Quack | — |
| Restore from Last Commit | — |
| Restore from Staged | — |
| Reveal Active File in Tree | `Ctrl+Shift+E` |
| Run Last Task | `Ctrl+F5` |
| Run Saved Macro | — |
| Run Task | `Ctrl+Shift+B` |

### S to T

| Command | Default shortcut |
| --- | --- |
| Save All | `Ctrl+Shift+S` |
| Save File | `Ctrl+S` |
| Save Macro | — |
| Save Workspace As... | — |
| Search Jump History | — |
| Select All Occurrences | `Ctrl+Alt+D` |
| Select All | `Ctrl+A` |
| Select Inside Brackets | — |
| Select Line | `Ctrl+L` |
| Select Next Occurrence | `Ctrl+D` |
| Select to Next Subword | `Ctrl+Alt+Shift+Right` |
| Select to Previous Subword | `Ctrl+Alt+Shift+Left` |
| Set Up Remote Tools... | — |
| Show Effective File Settings | — |
| Show Output Panel | — |
| Show Problems Panel | — |
| Show Unsaved Tabs | — |
| Shrink Editor Group | `Ctrl+Alt+[` |
| Shrink Selection | `Alt+Shift+Left` |
| Skip Occurrence | `Ctrl+Shift+D` |
| Sort Lines Ascending | — |
| Sort Lines Descending | — |
| Split Editor Down | `Ctrl+Alt+-` |
| Split Editor Right | `Ctrl+Alt+\` |
| Split Selection into Cursors | `Ctrl+Shift+L` |
| Split Terminal | — |
| Start Recording Macro | — |
| Stop Recording Macro | — |
| Stop Task | — |
| Swap Selection Ends | — |
| Switch Between Source and Test | — |
| Switch Project | — |
| Switch to Last Used Tab | `Alt+Q` |
| Toggle Current Git Change | — |
| Toggle Current Line Blame | — |
| Toggle File Blame | — |
| Toggle Full Screen | `F11` |
| Toggle Git Changes in Tree | `Ctrl+Shift+G` |
| Toggle Line Comment | `Ctrl+/` |
| Toggle Match Case | — |
| Toggle Maximized Editor Group | `Ctrl+Alt+M` |
| Toggle Output Panel | — |
| Toggle Problems Panel | — |
| Toggle Regular Expressions in Project Search | — |
| Toggle Terminal | `Ctrl+Backtick` |
| Toggle Whole Word | — |
| Toggle Word Wrap | `Alt+Z` |
| Toggle Zen Mode | `Shift+F11` |
| Trim Trailing Whitespace | — |

### U to Z

| Command | Default shortcut |
| --- | --- |
| Undo Cursor Movement | `Ctrl+Shift+U` |
| Undo | `Ctrl+Z` |
| Unfold All | — |
| Unfold | `Ctrl+Shift+]` |
| Use Default Word Wrap | — |
| Workspace Git Graph | — |
