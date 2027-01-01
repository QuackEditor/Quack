# Bring branches together

Choose a merge or rebase and resolve conflicting edits.

## Merge or rebase a branch

Right-click a branch label in the graph and choose **Merge … into** your current branch, or **Rebase** your branch **onto** it. Right-clicking a commit message uses the branch at that commit. On a commit without a branch you can still rebase onto it.

You can also choose **More → Merge Branch** or **Rebase onto Branch**, or run **Git: Merge Branch** and **Git: Rebase onto Branch** from the command palette.

If your branch has no commits of its own, a merge can **Fast-forward** to the other branch or **Create a merge commit**. Otherwise select **Review before committing merge** to inspect the staged result and edit the message first.

A rebase replays your commits with new IDs. The menu says how many it replays, how many of them you already pushed and whether it flattens merges. After rebasing pushed commits, use **Force Push with Lease**.

If local changes are in the way, **Stash & Merge** and **Stash & Rebase** work like [Stash & Pull](sync.md#pull-and-protect-local-work). Conflicts work the [same way too](merge.md#resolve-and-resume).

## Resolve and resume

Files that Git could not merge are listed under **Merge conflicts** in the sidebar, above the branch panel. In **Git Changes** the list is at the top. It covers the whole repository, including files outside an open subfolder. The number beside a file counts its open conflicts.

Resolved files keep a check mark until the merge ends.

Click a file to open it in the editor. The current and incoming versions appear side by side with their lines aligned, above the editable **Result**. In a rebase they are the updated branch and the commit being replayed, in a revert the current version and the one without the commit.

The buttons say so. Current changes are green and incoming ones are blue, with the changed words marked. Lines you wrote yourself have a yellow edge. Scrolling one half shows the same place in the other. Drag the bar between them to resize both.

| Action | Button | Shortcut |
| --- | --- | --- |
| Take one version of a conflict | **Use current** or **Use incoming** | Alt+1 or Alt+2 |
| Take both versions | **Use both** | Alt+3 |
| Go to the next or previous conflict | The arrows beside the count | F7 or Shift+F7 |
| Save without resolving | **Save** | Ctrl+S |
| Save and stage | **Mark resolved** | Ctrl+Enter |

## Finish the operation

After **Mark resolved**, the next file with conflicts opens. The buttons above apply to the conflict at the cursor. Each conflict in the result also has its own **Current**, **Incoming** and **Both**. You can edit the result like any other text.

- The tab stays open when you open other files, and the next conflict you click takes its place. Double-click the file in the list or its tab to keep the tab. Merge tabs close after a restart, but the results stay.
- **Undo** or **Ctrl+Z** takes back the last choice or edit.
- Closing the tab, pressing **Escape** in a temporary one or opening another file keeps unfinished work. If the file has changed on disk since then, the editor opens the current file. Your earlier result stays in the menu at the top right of the conflict list as **Save a copy** until the merge or rebase ends.
- If one side deleted a file that the other changed, the deleted text appears in red beside the changed version. Choose **Delete file**, or edit the result and choose **Keep file**.
- Choose a whole version for a binary file. When restoring an unsaved draft, Quack saves the kept version to disk if the incoming file was deleted or a binary file changed length. For a conflicting rename, choose the destination or keep both paths. Resolve submodule revisions externally and refresh.
- Click **Continue** below the list after resolving every file. The branch panel shows which rebase step is active. A later commit may need another decision. If you continue in a terminal instead, look at the commit message there: it can still hold the list of conflicts Git added. **Abort** abandons the current integration and its conflict resolutions. During a rebase, cherry-pick or revert, **Skip This Commit** in the menu at the top right of the list leaves out the commit it stopped at. It is not offered when the rebase stopped to edit a commit.
- After integration or abort, Quack restores staged changes, saved edits and unsaved drafts separately. A file can need more than one decision. If an incoming tracked file occupies a stashed untracked path, restore your copy beside it or merge the text as an unstaged edit.

After closing the editor, reopen the same project and use the sidebar to resume. Quack checks the operation against Git. It stores the original file versions and unfinished results privately under `quack/git-sync` in the [state directory](recovery.md).

Recovery files can contain source text and unsaved edits. If you finished the merge or rebase in a terminal, use **Save a copy** to keep an unfinished result before restoring local work. If a restored file or staged version has changed since the last checkpoint, Quack stops.

Keep the backup and stash while reviewing those changes. Use **Save a copy** in the same menu for the versions it has not put back, then **Discard preserved work** to end the recovery. Your stash stays, but it does not hold unsaved drafts.

If you made a newer stash during the operation, Quack leaves both stashes in place. A conflict during restoration can occur after the branch has already updated. Resume the local work instead of repeating Pull.
