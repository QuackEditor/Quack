# Make a commit

Choose exactly which changes go into your next commit.

1. Save your edits and open Git Changes with `Ctrl+Shift+G`.
2. Click **+** beside each file to include it. Check the **Staged** list. Click **−** to take a file back out.
3. Write a message describing the change, then press `Ctrl+Enter` in the message field.

To send the commit to a remote repository, see [Push and pull](sync.md).

## Review a section

**Unstaged** shows changes in the open folder. **Staged** shows everything ready to commit in the repository, including changes staged in a terminal or outside the open folder. Short lists sit together. Long ones share the space and scroll separately. Click the caret at the right of a heading to collapse or expand its list.

Click anywhere else on **Unstaged** or **Staged** to see all the files and changes in that section on one page, even when the list is collapsed. The Unstaged overview compares the staging area with files on disk, including untracked files.

Click a file heading to open its comparison, or double-click a line to jump to it. **F7** and **Shift+F7** step through changes across files.

The two sections share a preview tab. Double-click a section heading or its tab to keep it open. You can then open the other section beside it. Quack restores both previews and kept tabs when you reopen the project.

The current hunk heading stays just below the file heading as you scroll. Use **Stage File** or **Unstage File** in a file heading to move the whole file. To move just one block of changes, use **Stage Hunk** or **Unstage Hunk** beside its `@@` heading.

In narrow windows these buttons show **+** or **−**. Hunk actions use the saved text shown in the overview and leave unsaved drafts alone. **Stage File** asks before saving an edited draft.

A partly staged file appears in both sections. For example, if the last commit has `height=100`, the staging area has `height=120` and your draft has `height=140`, the two entries show different comparisons.

## Read a comparison

| Section | Left | Right | Click a change marker in Unified or Split |
| --- | --- | --- | --- |
| **Unstaged** | Staged version, `120` | Editable draft, `140` | **Stage This Change** includes the full replacement. **Restore This Change** puts `120` back in the draft. Undo returns it to `140`. |
| **Staged** | Last commit, `100` | Staged version, `120` | **Unstage This Change** returns the staged value to `100`. Both panes are read-only and the draft stays at `140`. |

## Stage individual lines

- Click **+** beside a file in the sidebar to stage it or **−** to unstage it. You can also right-click and choose **Stage File**, **Unstage File** or [**Discard Changes**](stash.md#discard-changes-to-a-file). Use these actions for binary files or files beyond the text preview limits.
- If a file differs from its staged version only in its line endings or the final newline, there is no change to click and the heading says **Line endings differ**. Stage the whole file to include it.
- Select changed lines and right-click **Stage Selection** or **Unstage Selection**. **Ctrl+click** combines separate red and green lines across the panes. For a replacement, include both the old lines to remove and the new lines to add. Selecting only a green line keeps the old text.
- When staging selected lines from an edited draft, Quack asks before saving the whole file. Only the chosen changes enter the staging area. Restoring a block edits the draft without saving or staging it.
- In **Gutter**, click a marker in the working file to see removed lines. Drag over the red lines to select individual deletions, or right-click a deletion marker and choose **Stage Deletion**.

## Finish or stop a commit

Type a message at the bottom of the tree. **Enter** adds a line. Click the **checkmark** in the corner of the message field or press **Ctrl+Enter** in it to commit the staged changes. The checkmark lights up when there is something to commit.

Point at it to see how many files it includes. During a merge, rebase, cherry-pick or revert it continues the operation. A merge uses your message. The others keep the original ones. If Git rejects the commit, the message stays in the field.

If a hook or filter takes longer than two seconds, the checkmark becomes a red **×**, which stops the running commit or staging operation. A commit that Git has already created stays.
