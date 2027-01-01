# Explore and refactor symbols

Find definitions and references, then preview a rename.

With a [language server](servers.md) running, put the cursor on a name. Try `F12` to see its definition or `Shift+F12` to see where it is used.

## Inspect a name or link

Pause over a symbol to see type information and documentation without moving the caret. Quack renders Markdown and highlights signatures and code examples using the editor's syntax colors. Long panels have a scrollbar and use the editor's scrolling settings.

Drag across text to copy the selection on release. To select beyond the visible lines, hold the pointer past the top or bottom edge. The farther you drag, the faster the panel scrolls. Double-click a word to copy it, or click the copy icon at the top right to copy everything.

The icon briefly changes to a checkmark after copying. The clipboard receives the displayed text without Markdown formatting or extra line breaks from wrapping.

Hover over an underlined link to preview its destination in the status bar. Click it to open it in your browser. For JavaScript and TypeScript, Quack adds an **MDN Reference** link for recognized standard built-ins such as `Array.map` and `Math.sin` when the server omits one. Press `Esc` to dismiss the panel.

Hold `Ctrl` (`Cmd` on macOS) and hover over a symbol to underline it and show the hand pointer. Click while holding the key to try **Go to Definition**, then **Go to Symbol** for an exact name in the current draft, then **Go to Type Definition**.

Quack skips the location you clicked. The local symbol lookup also works with LSP disabled.

## Commands and shortcuts

Search for `LSP` in the palette or right-click a symbol for navigation and editing actions. Availability depends on the language server.

| Action | Shortcut |
| --- | --- |
| Autocomplete | `Ctrl+Space` |
| Signature Help | `Ctrl+Shift+Space` |
| Quick Fix and Code Actions | `Ctrl+.` |
| Refactor… | `Ctrl+Shift+.` |
| Go to Project Symbol | `Ctrl+T` |
| Go to Definition | `F12` |
| Go to Type Definition | `Alt+F12` |
| Go to Implementation | `Ctrl+F12` |
| Find References | `Shift+F12` |
| Rename Symbol | `Ctrl+F2` |

## Search and refactor

**Go to Project Symbol** opens the sidebar with all available symbols for the active language server. Type to filter results as you go, or clear the field to see the full list again. Quack combines server results with local file outlines, including unsaved drafts.

Click a result or use the arrow keys and Enter to jump to it. Use `Alt+Left` to go back.

Select an expression or a block and press **Refactor…** (`Ctrl+Shift+.`) to see transformations offered by the language server. For example, with `gopls`, select an expression to extract a variable or a statement to extract a function.

You can also use **LSP: Extract...**, **LSP: Inline...** or **LSP: Rewrite...** in the command palette to narrow the results. **LSP: Organize Imports** and **LSP: Fix All** request file-wide actions when supported. Choose an action to review the edits, then apply them to drafts or cancel.

Command-only actions and file operations are skipped.

For **Rename Symbol**, enter the new name and review the list of affected files. Choose a file to inspect its replacements. **Apply to drafts** changes all affected tabs together. Undo once per tab or use **Save All** to write the changes. Quack rejects renames that require file operations or edits outside the project.
