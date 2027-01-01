# Jump to a file, line or symbol

Go straight to the right place and retrace your steps.

Press `Ctrl+P` and start typing a filename. Choose a match with the arrow keys and press Enter. If a teammate sent you a location, try `main.go:27:4` to open line 27 at column 4.

Press `Alt+Left` to go back and `Alt+Right` to return. To revisit an older jump, run **Search Jump History** from the palette.

![Quick Open with main.go selected](images/quick.png)

## Find a function

Choose **Go to Symbol** or type `@` in Quick Open. Type part of a name, press Enter to jump, then Alt+Left to return. To open a declaration in another file, type a filename followed by `@` and the exact symbol name, such as `buffer_test.go@TestFoobar`.

Select the file and press Enter. Quack uses the first matching declaration in the current draft. Quack recognizes common declarations in Go, JavaScript, TypeScript, JSX, TSX, Python and Rust, plus Markdown headings. Other languages use general patterns.

Unusual syntax and multiline declarations can be missed.

## Go to a line or bracket

Place the primary cursor next to a bracket to highlight its pair. If there are brackets on both sides, Quack uses the one on the right. Highlighting checks up to 4 KiB of nearby text already in memory. Press `Ctrl+Shift+\` to jump to the match even when the pair is too far apart to highlight.

Both actions count nested pairs of `()`, `[]` or `{}`, including those in strings and comments.

Line and column numbers start at one. Columns follow the displayed tab width. Back, Forward and Reopen keep up to 64 positions each while the window is open. Reopening a discarded tab loads the file from disk.

Enter `75%` in Go to Line to move three quarters of the way through the current buffer, measured in bytes. Quack snaps to a character boundary. If the destination is still being indexed, you can keep working. Editing, moving the cursor, pressing Esc or switching tabs cancels the jump.

## Sticky scroll and breadcrumbs

When you scroll past the start of a function or block, **Sticky scroll** keeps its opening line visible. Click a pinned line to jump back to it. Each split follows its own scroll position. Up to three lines stay pinned, using at most a quarter of the visible rows.

**Breadcrumbs** start with the project name. Click it to browse the root folder from any file. In narrow panes, a folder icon takes its place.

Click a folder to browse its contents, a filename to list symbols in the current draft, or a block to pick a line inside it. The list shows direct children, so you can jump to a method without scrolling through its body. If a declaration has no children, the picker lists the file's symbols.

Type to filter the list. Use the arrow keys and Enter to choose an item, or press Esc to cancel. Ctrl-click (⌘-click on macOS) a symbol to jump straight to its declaration or a path to reveal it in the sidebar.

Both features are on by default. Toggle them independently in **Settings → Preferences → Editor**. Zen mode hides both. Quack reuses available language server folding ranges and checks nearby code, so it can miss distant or unusually indented blocks.
