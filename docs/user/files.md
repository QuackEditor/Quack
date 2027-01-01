# Organize files and folders

Create, rename, copy and delete items in the sidebar.

Right-click a folder and choose **New File**. Type the name and press Enter. To rename it later, select it and press `F2`.

## Find the active file

Choose **Reveal File in Tree** to expand the folders and select the file for the tab you right-clicked. The active tab stays open and selected.

Right-click a file or folder and choose **Copy Path** to copy its absolute path or SSH URL.

As you scroll through a folder, its name stays at the top of the file tree. Nested folders stack below their parents up to half the pane height. Click a pinned folder to collapse it or right-click it for the usual folder menu.

Right-click anywhere in the file tree and choose **Collapse All** to close every folder. When you reopen a folder, its subfolders stay collapsed.

## Create and duplicate

The same menu offers **New File**, **New Folder**, **Rename** and **Duplicate**. New items go inside the folder you clicked or beside the file you clicked. Right-click empty space to create an item at the project root. Type the name in the tree and press Enter to confirm or Esc to cancel.

**Duplicate** suggests an unused name and copies the saved contents in the background. Unsaved edits stay with the original. Folder copies include hidden files, skip `.git` and preserve symbolic links without following them.

## Move to Trash

Choose **Delete** and confirm **Move to Trash** to send a file or an entire folder to the system Trash. Press Esc to cancel. Quack uses the macOS Trash, Windows Recycle Bin or `gio trash` on Linux and the BSDs. Open tabs keep their drafts. To recover a file, restore it from Trash and press Ctrl+R.

If you deleted a file by mistake, try [Timeline](timeline.md). On NetBSD and OpenBSD, see [interrupted moves](recovery.md#renames-and-recovery).
