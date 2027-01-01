# Sync branches and remotes

Check incoming and outgoing commits before sharing work.

Open a local copy of your repository. Click the branch name in the status bar, then the gear at the top left. Click the gear again to hide the controls. On narrow sidebars, **Pull** and **Push** are under **More**.

Look beside the commit count for progress and the last fetch time when space allows. The gear becomes **Cancel** while you can still stop an operation. If saved local work needs attention, the controls appear automatically and **Git Changes** offers to resume.

A branch you haven’t pushed says **Local only**. If the project has no remote, the gear opens a menu to set one up. You can use SSH or HTTPS for the remote. For SSH folders with remote tools, use [Workspace Git Changes](workspace-git.md).

| Control | What it does |
| --- | --- |
| **↑** | Inspect outgoing commits and changes since the split with the Push destination. |
| **↓** | Inspect incoming commits and changes since the split with the Pull upstream. |
| **Fetch** | Update the locally known branches of one remote or all remotes. Leave your files in place. |
| **Pull** | Fetch the selected upstream and integrate its commits into the current branch. |
| **Push** | Review commits and the destination, then confirm publication. |
| **More** | Merge, rebase, amend, undo and stash. Manage branches, remotes, tracking, publishing and remote deletion. |

The menus group related actions under headings and show branches, tags and commit IDs in the colors of the graph. The arrow at the right of an action means it asks for more before it does anything, and red marks actions that can lose work. Type to filter a menu. Short menus show the field once you start typing.

The counts use locally known commits. A dash means Quack cannot calculate a count yet. **Git auto-fetch** starts off. Enable it in Settings and set **Fetch interval** in minutes. The default is five minutes. Automatic fetches run while the project has focus.

If a background fetch fails, check the connection and use a manual Fetch to retry.

## Configure remotes and publish

Use **More → Manage Remotes** to add, edit, rename or remove a remote. Removing a remote disconnects this repository from it. The server repository remains intact. Keep tokens and passwords out of URLs.

Fetch the branches first. Use **Set Pull Upstream** to choose where updates come from. Use **Set Push Destination** to send work elsewhere. For example, pull from `upstream/main` and push to `origin/topic`. Quack stores the Push remote in Git's branch configuration and the destination branch in `branch.<name>.quackPushBranch`.

Other clients may use a different Push branch.

For a new branch, choose **Publish Branch**, select the destination and choose whether to set an upstream. Confirm the outgoing preview. If another client updates the destination after review, fetch and compare again. **Force Push with Lease** can remove commits from the server branch.

Review both sides and type the destination branch name. Quack checks the server against the exact commit you reviewed, even if a background fetch ran afterward.

Manual transfers use your Git credential helper and SSH agent. Quack can also ask for a username, token or key passphrase. Secret input is masked and excluded from project sessions. Use **Escape** to cancel a prompt. Verify new SSH hosts using your usual SSH client.

If Push stops before confirmation, choose **More → Check Push** to read the server branch without resending the update. Quack compares it with the original and requested commits. Fetch the destination to refresh local counts and inspect its history.

If publishing was interrupted, check the upstream setting too.

## Pull and protect local work

Pull advances the branch immediately when a fast-forward is safe. Unrelated edits remain in place. When both sides have new commits, choose **Merge** to join the histories or **Rebase** to replay your local commits with new IDs. A clean merge commits automatically.

Select **Review before committing merge** to inspect the staged result and edit the merge message first.

**Stash & Pull** sets local work aside when needed. Affected drafts stay unsaved unless you tick **Save files before stashing**. Save drafts over 64 MiB before stashing. Select the untracked files to include. Quack preselects paths the update would overwrite.

An unchecked collision stops the update. Move any blocking ignored files yourself. If a second Quack window has unsaved work in the same working tree, protect that work there before retrying.
