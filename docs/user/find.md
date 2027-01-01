# Find and replace in a file

Preview each replacement before changing your draft.

Press `Ctrl+F` and type a word. Enter moves to the next match. After closing Find, use `F3` or `Shift+F3` to keep moving through matches.

To change a word, press `Ctrl+H`, enter the old text, press Tab and type the replacement. Check the preview before pressing Enter.

![The Find and Replace fields with Pond as the search term and Lake as its replacement](images/replace.png)

## Choose which matches count

**Match case** and **Whole word** apply to Find, Replace, highlighting, repeat searches, project and folder searches, and line filters. Use the Find buttons or click the **Aa** or underlined **ab** icon above project results. In text search fields, Alt+C and Alt+W toggle these options.

With Whole word on and Match case off, `user` finds `User` but skips `user_id` and `username`. Hex searches stay exact.

Toggle **.\*** or press Alt+R to use [Go regular expressions](https://pkg.go.dev/regexp/syntax). File Find and project search remember this option separately. Line filters stay literal. Ordinary patterns match within a line. To cross lines, use `\n` (or `\r?\n` for either line ending) or enable `(?s)` for dot matching across lines.

Multiline project searches require a local project. In regex replacements use `$1`, `${name}`, `\t`, `\n`, `\r` or `\\`.

## Keep Find open

Find stays below the code. As the editor narrows, **Match case**, **Whole word** and **RegExp** switch to icons. Typing selects the first match in the file. When space allows, the field shows your position, such as **2 of 14**. Counting stops after 10,000 matches and skips files over 1 MiB.

The next match has an outline until you select it. Click the arrow buttons or press Enter and Shift+Enter to move between matches. Use ↑ and ↓ in the search field to recall recent searches. Quack keeps up to 32 submitted queries of at most 4 KiB per search mode in memory for this window.

Press Esc to cancel a long search.

Click the pin beside **X** to keep Find or Replace open while you edit and switch tabs. Pinning turns off **Hide find and replace on blur** in **Settings → Preferences → Editor**. Click the pin again to turn it back on. Ctrl+F returns to the search field. Click **X** or press Esc to close the panel.

## Replace one, all or a selection

Expand the arrow beside Find. Each match appears crossed out with its replacement in green. Leave the replacement empty to delete the matched text.

- **One match** — Click **Replace** to change it and advance. If you move away from a match, click **Find next** first.
- **Whole file** — Press `Ctrl+Enter`. You’ll finish with one cursor. To keep a selection at each match, use **Select All Occurrences** instead.
- **One block** — Select the block and press `Ctrl+Alt+R`. The **Selection** panel limits the replacement to that block.

Tab switches fields. One Undo reverses the operation.

Need to edit more than one file? See [Project search](search.md).
