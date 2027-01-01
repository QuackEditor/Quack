# Search across files

Limit results to a folder, filter paths and replace across a project.

Select a short phrase and press `Ctrl+Shift+F`. Click a result to see it in context. Use `F4` and `Shift+F4` to move between results.

![Project search results grouped under main.go](images/search.png)

## Narrow the search

Right-click a folder and choose **Search in Folder**. The file tree shows only that folder, and the search field names it until you type. Click the × button or press Esc to return to the project. Local and SSH searches both use unsaved drafts in place of saved files.

Click the funnel before the match count or choose **Filter Project Search Files** in the palette. The filter opens below the search controls and updates results as you type. Enter comma-separated patterns like `*.go, !*_test.go, !vendor/**`.

A pattern with a slash matches from the project root. Click the funnel again to hide the row and keep filtering. Use the × in the filter field to search all files again. In project Replace, uncheck individual results or entire files before confirming.

The confirmation shows the selected counts.

## Replace across files

1. To limit changes to one folder, choose **Search in Folder** first.
2. Press `Ctrl+Shift+H`. Enter the search text, press Tab and fill in **Replace with**.
3. Check the preview in the results and the open file. For a regular expression, use `$1` or `${name}` to reuse part of a match.
4. Press Enter in the replacement field or click **Replace all**, then confirm.
5. Review the unsaved tabs. Undo once per file to back out, or press `Ctrl+Shift+S` to save them all.

Quack skips binary and read-only files. If any match has changed, it leaves all files alone. At 3,000 matches, narrow your search before replacing.

## Which files are included

In local projects, Quick Open (`Ctrl+P`) and project search follow ripgrep's default ignore rules. Both include non-hidden files that Git tracks even when they match a Git ignore rule. Quick Open matches characters in order anywhere in the file path.

Press Ctrl+P without typing to see the last 30 distinct files you chose through Quick Open in this project. With no history, the file tree stays visible. As you type, exact file names and paths come first, followed by recent matches, newest first.

Other matches are sorted by file name prefix, then text within the name or path, then letters across gaps. File names use the file tree's Git colors, with the matching letters highlighted. The **>_** icon marks Quick Open. A label beside it shows when you are searching **Symbols** or picking a file to **Compare**.

A row you select stays selected while more results arrive.

Project search groups matches by file and shows how many each file has. The total is beside the search option icons. The up and down arrows next to them open the previous or next match, like Shift+F4 and F4. Every row opens the match it highlights.

Matches on the same line share one line number and are joined by a vertical line. In a tall enough sidebar, the panel below the results shows the selected match with its file, line and surrounding text. Click it to open the match. In short windows, the selected row grows to two lines instead.

Project search starts with case-sensitive literal text. Open text drafts take precedence over disk files, including in ignored folders. Refine the query if it reaches 3,000 matches.
