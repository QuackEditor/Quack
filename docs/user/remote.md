# Open a folder over SSH

Edit files on a server and keep a local draft.

## Check your connection

Quack uses the local OpenSSH client and your SSH configuration. First connect with `ssh` in a terminal to verify the host key and confirm you can log in without a prompt. Load your key into your SSH agent if needed. Passwords in URLs are rejected.

The Unix server needs `python3` (3.8 or later) on its command path. Quack sends a small helper over SSH for the session. Basic Unix editing needs no installation. See [remote tools and offline drafts](offline.md) for Windows or additional tools.

## Open a folder

Click **Open remote** and enter a URL such as `ssh://dev@example.com/home/dev/app`. You can use an SSH config alias or specify the user and port. The same addresses work from the command line.

```sh
quack ssh://dev@example.com/home/dev/app
quack ssh:my-server:/home/dev/app
quack ssh://dev@example.com:2222/home/dev/my%20app
```

## Save and reconnect

Check the host in the window title before editing. Click a file to download a private working copy. For files over 100 MiB, Quack asks first. The tab shows progress while you work on other files.

Press Esc in the tab or close it to stop a download. Reopen the file or press `Ctrl+R` to try again. When a request takes a long time, a notice offers Esc to stop waiting. For saves, that notice appears after three seconds.

Press `Ctrl+S` to upload this file or `Ctrl+Shift+S` to upload all edited files. You can browse other files during the upload. Quack keeps your tabs and drafts on this computer. Reopen the same SSH address to resume.

## If someone else edits the file

Quack checks the server’s copy before uploading and again before replacing it. If the file changed, press `Ctrl+R` to reload and recover your edits. Use `Ctrl+Shift+R` to review anything Quack could not combine.

When someone else changes a file on the server, the file tree and open tabs without unsaved edits update by themselves. A tab with unsaved edits, or a file over 1 MiB, keeps its text and shows a notice until you press `Ctrl+R`. Quack watches up to 4,096 open files and 4,096 expanded folders per project.

## Search and remote limits

Quick Open and project search run on the server. They skip hidden entries, symbolic links and `node_modules`. Text search skips binary files and files over 8 MiB, and includes local text drafts. The SSH tree supports creating files and folders.

Rename requires a server with Linux `renameat2` support. With [remote tools](offline.md) you can also duplicate files and move them to Trash. Linux and BSD need `gio` and macOS needs `/usr/bin/trash`. Windows uses the Recycle Bin on fixed local drives. If Trash is unavailable, Quack leaves the item in place. **Open with System** remains local.
