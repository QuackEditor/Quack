# Change previous commits

Reorder, combine, copy or undo commits.

If others already use your branch, consider **Revert** to record a new commit that reverses a change. Rewriting history changes the commit IDs.

## Cherry-pick or revert a commit

Right-click a commit from another branch and choose **Cherry-pick** to apply its changes to the current branch. For a commit already on your branch, choose **Revert** to add a new commit that undoes it. For a merge, pick the parent to compare it with. Parent 1 is usually the branch that was merged into.

Unrelated edits that aren't staged can stay. If the commit changes nothing on your branch, choose **Skip This Commit** or **Abort**. Quack also picks up a cherry-pick or revert that you started in a terminal.

## Amend, undo or reset

Click the **pencil** beside the checkmark in the commit field to amend the last commit. Its message replaces your draft. Edit it, stage more changes if you like, then commit. Click the pencil again to stop amending and get your draft back. Quack also stops when another commit arrives on the branch.

Choose **Undo Last Commit** in the menu of the newest commit to take it apart. Its changes are staged again and its message is back in the field.

To go back further, right-click a commit and choose **Reset … to Here**:

- **Keep changes staged** and **Keep changes unstaged** leave your files alone. The changes from the commits after it become local changes.
- **Reset files too** makes your files match the commit. If you have local changes, you can **Stash them first** or **Discard them**. Discarding asks you to type the name of the branch. Quack never overwrites an untracked file.

The notice shows the ID your branch had before. To go back, run `git reset` with that ID in a terminal. Quack warns you when a commit is already pushed. **More** and the command palette also have **Amend Last Commit** and **Undo Last Commit**.

## Edit commits with an interactive rebase

Right-click a commit on your branch and choose **Interactive Rebase from Here** to edit it and everything after it. **More → Interactive Rebase** or **Git: Interactive Rebase** in the command palette starts with the commits you haven't pushed yet, or with the last ten.

To move them at the same time, choose **Rebase … onto** another branch, then **Interactive rebase**.

To change a single commit, right-click it and choose **Edit Commit**, then **Reword**, **Squash**, **Stop at** or **Drop**. The list opens with that step filled in.

The commits take the place of the file tree, oldest first. Nothing changes until you click **Start rebase**. Click a commit to read it in the editor, and drag it to change the order. Click the action at its left to choose another, or press its key:

| Key | Action |
| --- | --- |
| **P** | Pick: keep the commit |
| **R** | Reword: change its message |
| **E** | Edit: stop after it to change its files |
| **S** | Squash: join it with the commit above and edit their message |
| **F** | Fixup: join it with the commit above and drop its message |
| **D** | Drop: remove the commit |

## Review the new order

**Up** and **Down** select a commit, and **Alt+Up** and **Alt+Down** move it. **Tab** switches between the list and the message below it. **Ctrl+Enter** starts the rebase. **Escape** cancels, and asks first if you changed the list.

The line above the buttons says what is missing, or how many commits you already pushed would be rewritten. After rebasing those, use **Force Push with Lease**. The list can't include merges, so start after the last one.

At an **Edit** stop, change and stage files, then click **Continue** to add them to the commit. Conflicts and local changes that are in the way work the same as in [any other rebase](merge.md).
