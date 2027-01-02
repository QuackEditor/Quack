# Open a folder over SSH

Edit files on a server and keep a local draft.

## Check your connection

Quack uses the local OpenSSH client and your SSH configuration. First connect with `ssh` in a terminal to verify the host key and confirm you can log in without a prompt. Load your key into your SSH agent if needed. Passwords in URLs are rejected.

On Unix, Quack normally runs a short Python 3.8+ helper for the session. If the shell reports that `python3` is missing, Quack switches to SFTP automatically. Both modes work without installing software on the server. See [remote tools and offline drafts](offline.md) for Windows or additional tools.

## Open a folder

Click **Open remote** and enter a URL such as `ssh://dev@example.com/home/dev/app`. You can use an SSH config alias or specify the user and port. The same addresses work from the command line.

```sh
quack ssh://dev@example.com/home/dev/app
quack sftp://dev@example.com/home/dev/app
quack ssh:my-server:/home/dev/app
quack ssh://dev@example.com:2222/home/dev/my%20app
```

## Use SFTP only

Choose `sftp://` to skip the Python check and open only the SFTP subsystem. Quack uses the same local `ssh` client and never starts a remote shell or installs a helper in this mode. On Windows, if your SSH client and keys are available only in Git Bash, launch Quack from there. Use the absolute remote path shown by `pwd` in your SFTP session.

Look for **SFTP** in the window title. You can browse, create, rename and edit files, and keep [offline drafts](offline.md). Quick Open, text search and project symbols cover open files and retained drafts. Remote terminals, Git, tasks and language servers are unavailable.

- Quack checks for changes every 15 seconds. Before replacing a file, it reads the original back to detect conflicting edits even when its size and timestamp match. Saving requires permission to create a temporary file in the same folder and support for the OpenSSH atomic rename extension. Extended attributes and custom ACLs may be lost.
- **Delete** asks before moving an item into a private `.quack-trash` folder at the project root. The item stays on the server until you move it back or remove it with another client. Keep this folder out of Git and deployments.

## Save and reconnect

Check the host in the window title before editing. Click a file to download a private working copy. For files over 100 MiB, Quack asks first. The tab shows progress while you work on other files.

Press Esc in the tab or close it to stop a download. Reopen the file or press `Ctrl+R` to try again. When a request takes a long time, a notice offers Esc to stop waiting. For saves, that notice appears after three seconds.

Press `Ctrl+S` to upload this file or `Ctrl+Shift+S` to upload all edited files. You can browse other files during the upload. Quack keeps your tabs and drafts on this computer. Reopen the same SSH address to resume.

## If someone else edits the file

Quack checks the server’s copy before uploading and again before replacing it. If the file changed, press `Ctrl+R` to reload and recover your edits. Use `Ctrl+Shift+R` to review anything Quack could not combine.

When someone else changes a file on the server, the file tree and open tabs without unsaved edits update by themselves. A tab with unsaved edits, or a file over 1 MiB, keeps its text and shows a notice until you press `Ctrl+R`. Quack watches up to 4,096 open files and 4,096 expanded folders per project.

## Search and remote limits

With Python, Quick Open and project search run on the server. They skip hidden entries, symbolic links and `node_modules`. Text search skips binary files and files over 8 MiB, and includes local text drafts. The SSH tree supports creating files and folders.

The Python helper requires Linux `renameat2` support for renames. With [remote tools](offline.md) you can also duplicate files and move them to Trash. Linux and BSD need `gio` and macOS needs `/usr/bin/trash`. Windows uses the Recycle Bin on fixed local drives. If Trash is unavailable, Quack leaves the item in place. **Open with System** remains local.
