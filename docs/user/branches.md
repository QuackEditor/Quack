# Switch branches safely

Preview a revision before changing the files on disk.

## Check out a branch or commit

Click the down arrow beside the branch name in the status bar, or press **Ctrl+Shift+P** and choose **Git: Checkout Branch**. Type part of a branch name, then click a result or press **Enter** to switch. **Esc** cancels. The picker lists local branches, known remote branches and tags, even outside the loaded graph.

Each group shows the newest commits first. The label shows the commit age unless it says **Current** or **Track remote**. Use **Fetch** to update remote branches.

**Track remote** next to `origin/dev` means Quack will create a local tracking branch named `dev`. If both names point to the same commit, Quack shows just `dev`. If they differ, the picker marks `origin/dev` as **Detached HEAD**. Choosing it checks out its exact commit and leaves `dev` unchanged.

You can also right-click a branch label in the graph and choose **Checkout**. Choosing Checkout on a commit message or hash detaches HEAD, even when that row also has a branch label. Commits you make with a detached HEAD won't advance a branch.

Switching affects the whole repository. If you have unsaved edits, choose **Save All and Switch** or **Cancel**. Git carries compatible changes across and stops if switching would overwrite work. Press **Esc** to cancel a switch that takes too long.

Some files may already have changed by then. Files already saved remain saved. If switching would leave a detached commit behind, **Create Branch and Switch** lets you name a branch for it before continuing.

The branch panel stays open after a switch.

## Manage branches

Right-click a commit or branch in History and choose **Create Branch Here**. Enter a name, then use **Checkout** separately if you want to switch. Right-click a local branch to rename or delete it. Renaming a local branch leaves its name on the server unchanged. Git protects branches in use by another worktree.

Deleting an unmerged branch can leave commits without a branch name. Review the commits missing from the current branch first. Force deletion requires typing the name. **Delete Remote Branch** is a separate action. Select the remote and branch, review the target and type the branch name to confirm. The local branch remains.

## Tag commits

Tags are gold in the graph. Right-click a commit and choose **Create Tag Here**. Type a name, then create a plain tag or one with a message. The menu of a tag can also **Push** it to a remote and **Delete** it from this computer. Quack never replaces or deletes a tag on the server.

You can merge a tag, or check it out with a detached HEAD. The branch picker lists tags last. A tag on a commit that no branch has doesn't appear in the graph, only in the picker.
