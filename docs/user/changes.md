# See what changed

Review the difference between your draft, the saved file and the next commit.

Press `Ctrl+Shift+G` to show Git changes in the sidebar. Save with `Ctrl+S` first if you want your latest edits to appear.

![Staged and unstaged lists beside a comparison of the saved file and staging area](images/changes.png)

## Read the status bar

When Git is installed, Quack shows the current branch and the file's Git status, including staged and partly staged changes. The file tree and tabs mark modified files with **M**, untracked files with **U**, added files with **A**, renames with **R**, copies with **C**, deletions with **D** and conflicts with **!**.

A colored dot on a folder summarizes changes inside it, including deleted paths. The file tree shows ignored files and folders in muted grey and other untracked entries in green. Tracked files keep their normal Git colors even when they match an ignore rule.

Click the **branch name** to show or hide the [branch panel](history.md) with the commit graph and Git controls. Click the **down arrow** beside it to [switch branches](branches.md). Click the **plus and minus icon with the file count beside it** or press **Ctrl+Shift+G** to open [Git Changes](commit.md).

A blue underline marks whatever is switched on or open. The count includes each changed file once. Use **↑** and **↓** to preview files and **Enter** to focus the preview. Click the icon again or press **Esc** in the tree to restore the previous folders and scroll position.

**F8** and **Shift+F8** visit the next and previous changed files with the filter on or off. In Git Changes they visit both sections, including deleted files. In the normal tree they skip missing files. Use **F7** and **Shift+F7** to step through changes within a file.

## Open the editable file

Right-click a staged or unstaged file and choose **Open Working File in Tab** to leave Git Changes and edit the working copy. If the file already has a tab, Quack returns to it with your unsaved edits intact.

When reviewing unstaged edits, **Staging area** shows the Git index and **Working tree** shows the file on disk. **Unsaved draft** means the comparison includes edits that have not been saved.

The tree and status bar reflect files on disk. The dot on an editor tab marks unsaved edits. Quack checks Git in the background on open, after saving or renaming, when the window regains focus and periodically while editing. Press **Ctrl+R** to refresh immediately.

## Git changes in the gutter

In Git Changes the gutter compares the working file with the staged version. In the normal tree it compares the file with the last commit (`HEAD`), including staged, unstaged and unsaved edits. A green bar marks added lines, a gold bar marks replacements and a red triangle marks a deletion between lines.

These markers also work with line numbers hidden.

Click a marker to see that change inline. Red rows show the old text and green rows show the editable text. Click the header or press **Esc** to close the diff. Clicking a line number still selects the line.

Choose **Restore from Last Commit** or **Restore from Staged** in the palette, or click **Restore HEAD** or **Restore staged** in the expanded header. This replaces one change in the draft. The saved file and staging area stay untouched.

Undo reverses the restore. If the staged version has multiple changes in that range, close the header and put the cursor on the one to restore.

Quack runs comparisons in the background. For tracked files larger than 32 MiB, save to refresh the gutter. Quack skips previews with more than 32 MiB of removed text or 250,000 changes.

## Trace a line with Git blame

Right-click in a local working file or open the command palette. **Toggle Current Line Blame** shows the author, age and subject beside the primary caret line. With word wrap off, scroll right past the end of the line with **Shift+wheel** or a sideways swipe to read the annotation.

Diagnostics take priority. **Toggle File Blame** adds an author and age column in the gutter. It also works with line numbers hidden. Both settings start off and work independently.

New or modified draft lines show **Uncommitted**. Click a committed annotation to inspect the original file and line in the commit that changed it. Press **Esc** to return to your draft. Blame supports text files up to 32 MiB.
