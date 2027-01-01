# Work with several repositories

Review a change across projects and choose which repositories to update.

## Choose a repository

By default, the folder name in the status bar follows your active file. Click it and filter by name or path. Each result shows the branch and changed files. Select one to keep it active across tabs and sessions, or choose **Follow Active File** to switch automatically.

Each folder keeps its own Git ignore rules regardless of your selection. Extensions use the active file’s folder for Git status and push or checkout reviews. Without an active file, they use the first folder. Check the folder, remote and branch before confirming. An existing branch can only move forward without a merge.

## Stage and commit

1. Press `Ctrl+Shift+G` for **Workspace Git Changes**. Review the branch and changed files under each repository.
2. Choose a tracked file to compare staged or unstaged changes. Open the file, stage its saved version or unstage it.
3. Choose **Commit**. Write one message for all selected repositories and edit individual messages where needed. Each commit includes only staged changes.

**Fetch**, **Pull** and **Push** also let you review several repositories. Pull moves a branch forward when there’s no conflicting history. If the branches have diverged, choose **Review Merge** in the results.

Each operation finishes independently. **Retry Failed** skips successful and uncertain results. If a server disconnects during a push, Quack checks whether the destination has the commit. If the outcome is still uncertain, check the destination before trying again.

## Inspect history or switch branches

Click the branch beside the folder name to toggle the Git panel. The gear shows actions. Click the change count for a file review. The branch arrow opens **Switch Branch…** for that repository.

A clean top-level repository can switch to another local branch on the same machine. Quack checks the latest commit again before switching.

Use the panel search button or **Workspace Git Graph** to search the full history by message, author or ID. The graph loads 200 commits at a time as you scroll. You can search older commits immediately, even before scrolling to them.

For example, enter `author:lee file:src/main.go` to find Lee’s commits touching that path. Paths start at the repository root. Switch repositories in the status bar to repeat the same [history search](history.md) there.

Click a commit for a read-only comparison. Merge commits are compared with their first parent. Right-click for copy and repository actions.

[Timeline](timeline.md) follows the file through renames. With [remote tools](offline.md), it can read the last 500 commits for a file in a top-level SSH repository. Saving remote snapshots locally is a separate choice.

## Merge into one folder

1. Open the repository root as a workspace folder. Save drafts and commit or stash tracked changes there. For SSH, set up remote tools first.
2. Choose **Git: Merge Branch** or **Merge Branch…** under the repository. Pick a local branch, remote-tracking branch or tag. To merge a specific commit, right-click it in **Workspace Git Graph**.
3. Check the destination folder and branch. **Preview Incoming Changes** shows changes since the branches split. **Review Merge…** takes you back with your choices and message intact.
4. Quack fast-forwards when possible. You can request a merge commit or choose **Review before committing merge** to inspect the staged result.

## Resolve a conflict

Choose **Current**, **Incoming** or **Both**, or edit the result. `Ctrl+S` saves without staging. **Mark Resolved** stages that file and moves to the next conflict.

Use **Git: Resolve Conflicts** or **Resume Merge…** to return later. Check the staged changes, then choose **Continue Merge…** to edit the message and commit. **Abort Merge…** asks before discarding the merge results.

The editor handles regular files up to 8 MiB per version. Choose a whole version for a binary file. Resolve links, submodules, competing renames and larger files with Git, then refresh the merge.
