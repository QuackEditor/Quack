# Hide sections of code

Collapse a function or reduce a long file to an outline.

Move the pointer over the line numbers and click a down arrow to collapse a block. Click the right arrow to expand it. The label beside a collapsed line shows how many lines are hidden. Folding changes only the view. Each editor group remembers its own folds.

Right-click a fold arrow to fold or unfold that block, fold or unfold the entire file, or choose a nesting level.

## Fold by level

| Command | Default shortcut |
|---|---|
| Fold at the current line | Ctrl+Shift+[ |
| Unfold at the current line | Ctrl+Shift+] |
| Fold All, Unfold All | Command palette |
| Fold 1 through Fold 6 | Command palette or a custom shortcut |
| Fold by Level | Command palette, enter 1 for the outermost blocks |

Up and Down skip collapsed lines. Jumping to a hidden result expands the enclosing blocks. Opening an inline Git change expands the file.

Choose **Fold 2** to expand the current file and collapse only its second-level blocks. Each numbered command replaces the previous folds. If the file has no blocks at that level, everything stays expanded. Other files and split views keep their folds.

## How Quack finds blocks

Quack uses folding ranges from a connected language server when available. It also recognizes indentation, common block delimiters, comments and Markdown headings locally. These hints can be approximate while typing. Files over 1 MiB use local detection. Large scans run in the background when you request a fold.
