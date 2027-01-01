# Open several folders together

Keep a website and its API in one window, even if the API lives on a server.

1. Open your first folder. Press `Ctrl+Shift+P` and choose **Add Folder to Workspace**.
2. Select another folder. For a server, use **Add SSH Folder to Workspace** and enter its [SSH address](remote.md).
3. Next time, pick the workspace under **Recent** to reopen the same collection.

## Organize and search

Right-click a top-level folder in the tree to rename the workspace, change a label or reorder folders. Close that folder’s tabs before removing it. Its files stay on disk.

Use **Quick Open**, project search or **Go to Project Symbol** to search connected folders. The folder prefix tells you which result you’re opening. To narrow a text search, right-click a folder and choose **Search in Folder**.

Symbol results combine file outlines, open drafts and the active language server. Opening the list won’t start a server for every folder. If a folder loses its connection, see [offline drafts](offline.md).

## Share the folder list

Choose **Save Workspace As** to write a new `.quack-workspace` file. Quack uses relative paths where possible, so teammates can keep a different parent directory.

```json
{
  "name": "Team",
  "folders": [
    {"name": "Frontend", "path": "./web"},
    {"name": "API", "path": "ssh://dev@example.com/srv/api"}
  ]
}
```

Check the paths, SSH usernames and hostnames before sharing. Your layout, drafts and permissions stay on your computer. Export a fresh copy to share later changes.

Use **Open Workspace** or run `quack team.quack-workspace`. To connect an imported server folder, right-click it and choose **Connect via SSH**.

## Edit in two windows

Choose **Open Folder in New Window**. Both windows share changes and undo steps for open text files. Each keeps its own tabs, selections and scroll positions. If you close the last edited tab in one window, **Close Without Saving** leaves the other window’s draft open.

**Save All** includes shared drafts in these folders, even ones open only in the other window. Files in unrelated folders stay untouched.

If sharing stops, you can keep typing. Wait for Quack to check both drafts before saving. For shared files up to 8 MiB, Quack keeps an extra recovery copy of your edits. Larger files use each window’s usual draft history.

Press `Ctrl+Shift+R` to review overlapping changes. If Quack can’t verify a shared starting point, save each draft separately before reopening the file.
