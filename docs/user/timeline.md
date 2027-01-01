# Recover a previous version

Compare saved versions or bring back a deleted file.

## Open Timeline

Right-click a file in the tree and choose **Timeline**. The sidebar lists local saves and Git commits for that file, newest first. The filter button lets you hide either source or open **Timeline settings**.

Every project and workspace on this machine shares the same local history for a file’s full path. For example, a save to `src/main.go` also appears when you open `src` as its own project. Rename a file or folder in Quack and its local history follows it. A **Renamed** entry shows the old and new names. Git follows committed renames on the current branch.

When the newest local save matches the file on disk, it appears as **Current** above the dated history. This row has no timestamp or change counts. Click it to open the editable file with any unsaved changes intact.

Click an earlier version or use **↑** and **↓** to preview a change. The green and red counts before the time show lines added and removed. A save compares with the previous local snapshot. A commit compares with its Git parent, even if you staged only part of a save.

Both sides are read-only. Press **Enter** to move focus into the preview.

Consecutive saves with identical contents share one snapshot. Quack captures **Original version** before the first eligible overwrite. Quack compares it with the most recent preceding Git version of the file, even when commits are hidden.

If the two match exactly, Timeline hides the duplicate original. Without an earlier Git version, or if cleanup removes a save’s predecessor, the preview starts from an empty file and the sidebar omits the line counts. Right-click a version and choose **Compare with Current** to see it alongside your editable draft, including unsaved edits.

## Recover a deletion

**Recover a deleted file.** Open the command palette and run **Recover Deleted File...**, or right-click empty space in the file tree. In a workspace, choose a project folder. Recovery includes missing files in that folder and its subfolders, even if another project recorded the snapshots. Right-click a subfolder to narrow the list. Search by path, select a file and choose a dated version to restore.

Quack creates missing folders and opens the recovered file. It leaves existing files untouched.

Moving a file to Trash in Quack adds **Deleted** to its Timeline. Recovering it adds **Restored**, even when you choose the most recent version. **Restore and Save** also adds **Restored** when it writes a revision. Deleting a file shows every line removed. Recovery shows every line in the selected version added back. Restoring over an existing file shows the changes from the preceding save. When an event points to the **Current** snapshot, its menu offers **Compare with Current** and omits **Restore and Save**. The recovery picker lists only saved versions.

Recovery uses local Timeline snapshots. Quack brings older history into the shared Timeline as you browse or save files. For older snapshots that lack a filename, open the original project, choose **Find older history by path...** and enter the original project-relative path. A file deleted outside Quack can be recovered if Quack recorded its path and contents before deletion.

When moving a file or folder to Trash, Quack also snapshots eligible text files, including files you haven’t edited. This extra capture covers up to 1,000 files and 32 MiB per operation. It skips symbolic links, Git metadata and binary files.

Use the system Trash to recover an entire folder or preserve file permissions. For SSH, enable Timeline for SSH to keep eligible snapshots locally. Reconnect before browsing or restoring deleted files. Capturing a snapshot when moving a remote file to Trash requires [remote tools](offline.md).

## Choose what to keep

In **Settings → Git & tools → Timeline**, configure these limits.

- Keep up to 100 local versions per file by default. Git commits are independent. Set a global limit in MiB to remove the oldest snapshots across projects when needed. Zero leaves this limit off.
- Save snapshots for text files up to 1 MiB by default. Set the limit anywhere from 1 to 32 MiB.
- Edit the comma-separated exclusion patterns to skip sensitive files. Defaults include `.env`, `.env.*`, `*.key` and `*.pem`. Other Git-ignored files are eligible.
- SSH history starts off. Enabling it keeps copies of remote files on this machine.

Quack compresses snapshots in the background under its private state directory. A crash can interrupt a pending snapshot. An error writing history leaves the saved file intact.

## Compare versions

Pick **Unified**, **Split** or **Gutter** in the bar above the text. You can select text, **Find** and **Copy** in either version. The panes scroll together and differences update as you type. Use **F7** and **Shift+F7** to move between changes. Press **Esc** to return to the file tree.

**Split** shows one version in each pane. **Unified** stacks them in one column. Removed lines are marked **−** and sit above their replacements, marked **+**. The gutter shows the old line number, then the new one. Editing, selecting, staging and restoring work the same way.

Until you choose, Quack uses **Split** when each pane fits about 48 characters and **Unified** otherwise.

To compare two Git commits, right-click one revision and choose **Select for Comparison**, then right-click another and choose **Compare with Selected**. Both versions are read-only. Quack shows both paths if the file moved.

Quack remembers your choice across Git comparisons and restarts. Picking the view the window would use anyway makes it automatic again. The normal editor keeps its usual change markers. In file history's **Gutter** view, click a marker to see the corresponding lines from your draft.

The minimap on the right marks changes across the file. In **Gutter** it includes expanded changes. In **Split** it shows both versions in aligned columns when each pane has room for 80 characters. Otherwise, colored markers appear beside the scrollbar.

Click or drag the minimap to scroll without moving the caret or losing focus in the history list.

## Restore all or part of a file

- **Restore This Change** replaces one block in the draft while comparing with current edits. Click it in the expanded change or right-click a gutter marker. Undo works immediately. Save when ready.
- **Restore and Save** is in the right-click menu for saves and commits. Confirm **Restore and Save** to replace the entire file at its current path and save immediately. **Undo** brings back your previous draft. Save again to put that draft on disk.

Neither action stages changes. Comparisons support text files up to 32 MiB per side and 500,000 line breaks combined. A deletion has no file to restore.
