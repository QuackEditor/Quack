# Remote tools and offline drafts

Run tools on the server and keep editing when your connection drops.

## Set up the server

Basic editing on Unix works over [SSH](remote.md) without installing development tools. For tasks, language servers and Git, choose **Set Up Remote Tools** in the palette or right-click the remote folder.

Approve setup for the SSH account and host. Release builds download the matching helper and checksum list on your computer, check the file, transfer it over SSH and verify the installed copy. Windows hosts need the native helper and a path with a drive letter such as `ssh://dev@host/C:/Projects/api`.

Extensions and sign-in prompts run on your computer. File access, searches, approved language servers, commands and formatters use the folder that owns the file. Remote Git uses the server’s configuration and credentials.

Check each program path before approving it. **Allow for this host** extends your approval to matching tools for this SSH account within the workspace.

## Continue offline

Keep the tabs you need open. Quack stores downloaded open files and drafts locally. Closing a tab removes its cached copy at the next successful checkpoint. This is separate from optional [SSH Timeline snapshots](timeline.md). Consider what stays on your computer when working with sensitive files.

You can still type, use Quick Open, search text and find project symbols in retained files and drafts. An offline notice marks incomplete results. Other folders in the workspace can still save.

## Save after reconnecting

Quack checks for remote changes when the connection returns. It never retries a failed upload automatically.

1. Press `Ctrl+R` to reload and recover your edits.
2. Review any conflicts with `Ctrl+Shift+R`.
3. Press `Ctrl+S` to send your changes.
