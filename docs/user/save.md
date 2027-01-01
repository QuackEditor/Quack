# Troubleshoot saving

Check what happens when you save, including large and linked files.

Save runs in the background. You can save again while a write is in progress. Quack queues the latest requested revision of each tab. Later edits stay in the draft until you save again. Quack waits for outstanding writes when you quit.

## Encoding and line endings

Quack keeps a leading UTF-8 byte order mark outside the editable text and writes it back on save. Copying the first line or editing a CSV header leaves the mark in place. Binary mode exposes the original bytes.

## What happens on disk

Quack writes and flushes a temporary file in the same directory and checks for external changes before replacing the original. This requires free space for the new contents. Local Unix saves preserve ownership and permissions. Quack copies extended attributes on Linux and macOS and user attributes on FreeBSD and NetBSD.

Windows uses the system file replacement API.

On ext4, saves of files of 4 MiB or more appear before they are flushed. Quack first flushes a record of the edits, up to 4,096 changes and 256 KiB of removed and added text. If the power fails before the file is on disk, the next launch rebuilds it from the original and the record.

Until then, other programs may see an incomplete file. Larger edits, and files with a UTF-8 byte order mark, return to the original instead.

**Hard-linked files** keep their shared inode so every name sees the edit. Files you may write but not recreate with the same owner and metadata, such as another user's file shared through a group, are also written in place. Quack stages a backup of the original before writing in place.

Allow space for both copies. This write is not atomic. Other processes may see a partial write, and a system interruption can leave an incomplete file. If both writing and rollback fail, Quack keeps the backup and reports its location.
