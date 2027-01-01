# Set changes aside

Keep unfinished work for later or discard changes to a file.

## Stash changes

Choose **More → Stash Changes** or run **Git: Stash Changes** to set all your local changes aside. You can include untracked files and add a message. Files with unsaved edits are saved first, and the menu says how many.

**Stashes** in the same places lists what you put aside, including the stashes that Quack or a terminal made. Pick one to:

- **Apply** it and keep the stash, or **Pop** it to drop the stash as well. What was staged is staged again when possible. When it isn't, **Pop** keeps the stash.
- **Inspect** its changes in the editor. **Inspect Untracked Files** shows the new files in it.
- **Create Branch** from the commit you made the stash on. The changes go there and the stash is dropped.
- **Drop** it. The notice has its ID, in case you need it back.

If a stash conflicts with your files, it stays in the list and the conflicts appear [in the sidebar](merge.md#resolve-and-resume). Drop it once you have resolved them.

## Discard changes to a file

Right-click a file under **Unstaged** and choose **Discard Changes** to return it to its staged version, or to the last commit if nothing is staged. The confirmation tells you when the file also has unsaved edits. **This can't be undone.** New files have **Delete** instead, which moves them to the Trash.
