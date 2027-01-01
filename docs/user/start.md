# Open your first project

Take a folder from your computer and make your first edit.

1. Start Quack and choose **Open folder**. Pick a folder you know and trust.
2. Click a file in the left sidebar. If the folder is empty, press `Ctrl+N` to start a new file.
3. Type a line. The dot on the tab means your changes are still a draft.
4. Press `Ctrl+S` to save. Give a new file a name when prompted.

Close the window and open the same folder again. Quack brings your tabs back, even if you left an edit unfinished.

![A Go project with its files on the left, the active tab above the code and the status bar below](images/editor.png)

## Search this folder

Type in the top left field to search the project. Press Esc to return to the same place in the file tree.

## Opening unfamiliar code

Open a local folder with `quack -restricted ./folder` to [disable extensions, terminals and language servers](privacy.md#restrict-a-project) before they start.

## Switch folders or open another window

Run `quack` to see the welcome screen. Choose **Open workspace** to open a saved `.quack-workspace` file, or select a workspace under **Recent**. To [create a workspace](workspaces.md), start with one folder and add another from the command palette.

Click **Open folder** or press `Ctrl+O` (`⌘O` on macOS) to choose a folder. On Linux and the BSDs, Quack uses the system picker through the XDG desktop portal and falls back to Zenity or KDialog.

Windows and macOS use their built-in dialogs. Use `quack .` to open the current folder directly.

Open the command palette with `Ctrl+Shift+P` and choose **Switch Project** to close the current project and return to the welcome screen. A maximized window stays maximized. Quack keeps your tabs and unsaved edits for next time. Choose **New Window** to keep the current project open.

In either case, you can open a local folder or an SSH project from the welcome screen.

With no file open, click the duck in the center of the editor to switch projects, or the project path below it to copy the path. You can also right-click the title bar duck and choose **Switch Project** or **New Window**. Middle-click the title bar duck to open a new window, or drag it to move the current window.

## Return to a recent project

Choose **Open remote** to enter an [SSH URL](remote.md). Press Enter to connect or Esc to cancel. Once a local or remote folder opens, start typing to search the project. Press Esc to return to the editor. Opening a file directly puts the cursor in the file.

**Recent** lists the last 30 projects, including [SSH folders](remote.md), plus older projects with saved drafts. It shows up to five at a time, or up to eight in a tall or fullscreen window. SSH folders show their host and as much of the folder as fits. Scroll and click a project, or use the arrow keys and Enter to reopen it.

A dot on a project icon marks unsaved edits or unresolved conflicts. **Reopen edited** opens each marked project in its own window, bringing existing windows to the front. Quack checks drafts locally and only connects to an SSH host when you open that project.

Local folders that no longer exist turn red. **Clear not found** removes them from the list, except for projects with unsaved edits. SSH folders aren't checked. To remove any single entry, hover over it and click the **×** at the end of its row, or select it with the arrow keys and press Delete.

This never deletes the folder or its drafts. If you open the folder again, it returns to the list with its drafts.

Quack stores recent paths and SSH URLs in `$XDG_STATE_HOME/quack/recent.json` (by default `~/.local/state/quack/recent.json`). Removing this file clears the history. Projects with drafts can still appear because Quack also records their paths in the session files.

The window title shows just the project folder name. Quack restores the last session for that folder, including the window size and position from normal windowed mode.

You return to the screen you left: tabs, a project search and its results, Git Changes with the unfinished commit message, history and its search, an open commit or comparison, the find panel, and the places **Back** and **Forward** lead to.

Searches and Git views load again, so they show the current state of the project. Clicking, scrolling or typing before they are ready stops the rest from being restored. Use `-maximized` or `-fullscreen` before the path to change the window size.

Opening a local or SSH folder that's already open brings its window to the front. If you chose the folder on the welcome screen, that screen closes.

## Explore the welcome screen

Click anywhere on the **Did you know?** card below the duck for another tip. Quack shuffles the tips when you open a project and shows each available tip once before reshuffling. The keys follow your [keyboard mode](keys.md) and [custom shortcuts](bindings.md).

The welcome pond uses your theme and keeps moving while the window has focus, even without mouse or keyboard input. It pauses when Quack loses focus, a dialog opens or a project is opening. To keep the pond still, turn off **Startup animation** in **Settings → Preferences → Interface & tabs**. On detected software renderers, the pond stays still. Opening a file or folder directly skips the pond entirely.
