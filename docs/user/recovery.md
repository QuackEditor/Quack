# Get your edits back

Reopen a draft, resolve a conflict or recover after an interrupted move.

Open the same folder and look for the dot on an edited tab. Press `Ctrl+Shift+R` to review unresolved edits. If you need an earlier saved version, open [Timeline](timeline.md).

## When a file changes or disappears

When an original changes, Quack tries to relocate each edit using the surrounding text. Ambiguous changes stay in the log and block saving that file. Review them with Ctrl+Shift+R. You can copy the inserted text, insert it at the current selection or discard that pending change.

If a file moves or disappears, its tab title turns red with a strikethrough. The draft log cannot restore an entire deleted original. Restore the file at its old path and press `Ctrl+R` to refresh the tab.

## Find your project data

Project state lives under `$XDG_STATE_HOME/quack` (by default `~/.local/state/quack`). It contains tab paths, the IDs of commits you had open, search and find text, an unfinished commit message, selections, scroll positions, expanded folders and a compact record of outstanding edits.

It can contain private code. Quack checkpoints edits periodically and writes the session again on normal exit.

Quack reads existing settings and reuses earlier project folders so your drafts and session locks stay available after an upgrade.

## Renames and recovery

[NetBSD](https://man.netbsd.org/NetBSD-11.1/rename.2) and [OpenBSD](https://man.openbsd.org/OpenBSD-8.0/rename.2) can replace an existing destination during an ordinary rename. Checking first would still let another process claim the name in between.

Quack creates each name exclusively using a hard link for a file or symlink and a new directory for a folder. **The whole move is non-atomic.** Other processes can see two names for a file or a partly populated folder. Folder identities change and open directory handles stay with the old directories.

Duplicate uses the same rules to publish its copy.

Quack scans folders in the background, including hidden entries and `.git`. It stops on unsupported entries such as special files, filesystem boundaries, BSD file flags or folder permissions it cannot preserve. The filesystem must allow hard links.

Recreated folders retain ordinary permissions, group and modification time to filesystem precision. Avoid concurrent changes during the move, especially through open handles or other programs running as your user. You can keep editing.

Saving and tree changes wait until the move finishes.

If a move stops partway through, look beside the destination for **`.quack-move-…/RECOVER.txt`**. Quack leaves the paths in that note for manual recovery and keeps draft paths unchanged on failure.

1. Back up the old path, new path and recovery folder before editing anything. Some names can refer to the same file.
2. Compare both paths with `original` and any `retiring` entry in the recovery folder. Copy missing files into a fresh folder and keep both versions of any conflict.
3. Check the recovered files and reopen your drafts before removing leftovers. Quack never resumes or rolls back an interrupted rename automatically.
