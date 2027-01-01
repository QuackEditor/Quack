# Edit text and lines

Select words, move lines, add comments and undo edits.

Try `Alt+Up` or `Alt+Down` to move a line. Add Shift to leave a copy behind. Press `Ctrl+Z` to undo.

## Select and copy

In any text field, double-click to select a word or triple-click to select the whole value. Hold Ctrl to move or delete by word and Shift to extend a selection. Each field has its own undo and redo history. For example, Ctrl+Z while renaming a file restores the previous name without undoing a code edit.

In the editor, double-click and drag to select whole words or operators. Triple-click and drag up or down to select full lines. Drag back across the starting point to extend the selection in the opposite direction.

Right-click a selection in the text editor to **Copy**, **Cut** or **Paste** over it. If you right-click outside the selection, Copy and Cut use the clicked line and Paste inserts at the click.

## Brackets and comments

Type an opening bracket or a quote supported by the file’s language to wrap several selections together. Backspace between the two characters of a newly inserted empty pair removes both. In Markdown and plain text, single quotes, double quotes and backticks are literal. Type three backticks to start or end a Markdown code block.

`Ctrl+/` uses the file’s [language](languages.md). For example, it inserts `--` in SQL, `#` in Dockerfiles and `//` in Go. HTML and CSS use paired comment markers on each line.

## Sort lines

Use **Sort Lines Ascending** or **Sort Lines Descending** in the palette to order the selected lines. **Convert to Uppercase** and **Convert to Lowercase** change just the selected text. Line commands treat overlapping selections as one block.

A selection that ends at column one leaves that last line alone. Undo reverses the whole edit across all cursors.

## Undo and save

Undo groups typing, corrections, line breaks and tab insertion until you pause for half a second. You can undo immediately. Moving the cursor, switching tabs or saving starts a new group. A paste has its own undo step.

A large edit can pause the editor while it copies the text and again while it prepares the recovery log. Save normally to write the file to disk.

## Compare text

Choose **Compare with Last Save** for the active file’s saved contents, **Compare with File** for another project file on disk, or **Compare with Tab** for another tab’s current draft. The header identifies the reference. F7 and Shift+F7 step through differences.

Esc or **Close Comparison** returns to the Git gutter. If an edit invalidates the comparison, use **Refresh Comparison**. The preview supports up to 32 MiB per side and 500,000 newline characters across both.
