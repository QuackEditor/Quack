# Work with extension views

Open side panels, inspect output and interact with extension tabs.

A view takes the place of the file tree. Open it with **Show** and its name in the palette, for example **Issues: Show Open Issues**.

| Key | Does |
|---|---|
| Up, Down, Page Up, Page Down, Home, End | Select an item |
| Right, Left | Expand or fold it, or go to its parent |
| Enter | Open it |
| Shift+Enter or right click | Show its menu |
| Ctrl+R | Refresh the view |
| Escape | Close the page, then the view |

A page covers the editor until you close it or open a file. You can select and copy its text and click its links. When you reopen a project, the view comes back and loads once you pause. A page doesn't come back.

A running extension can also show a label at the right of the status bar. Clicking it runs one of the extension's commands. It is hidden in a narrow window.

## Sidebar actions and output
Use the buttons at the top of a view to run its commands. Hover for a label or open **…** for actions that do not fit. Some rows open a file or jump to a symbol when you click the label. Use the arrow beside the row to expand it instead.

Look for **Output** beside **Problems** after running a command. Choose a channel to see its messages, such as a test log or a summary. An extension can show progress while a command runs or post the results when it finishes.

## WebViews

[Extensions](extensions.md) can open a WebView in a tab or the right sidebar on Windows, macOS, Linux, NetBSD, OpenBSD and FreeBSD. [Install Quack](install.md) and keep the matching `quack-ext` beside `quack`. Drag the sidebar's left edge to resize it.

Quack uses [Ombrine](https://github.com/QuackEditor/ombrine-webview) for JavaScript, HTML and CSS. The renderer runs in a separate process and ships with Quack.

You can keep multiple WebView tabs open alongside one WebView in the right sidebar. When you reopen the project or restart Quack, it restores the tab order, pins, active tab and sidebar width. Each extension must still be installed and approved for the project. Close a view to keep it from reopening.

Restored tabs load fresh pages when you first view them. If you open a file or start working while extensions load, the tabs stay in the background.

Each WebView has its own temporary browser session. Press `Escape` to return keyboard focus to the editor. Closing the last view stops the helper.

The empty right sidebar lists available extension tools. Choose one to open its page. If it needs approval, review the request first.

## Programs that keep running

A WebView can also own one interactive program. The project approval lists its command. The program runs in the project directory with your account's access. The extension can send it input and read its output. Closing the page, reloading extensions or revoking permission ends the program.

### Choose folders for a program

In a [workspace](workspaces.md), open a file in the local folder where you want the program to start. With no workspace file active, Quack uses the first folder. If that folder is remote or restricted, open a file in an unrestricted local folder first.

When several local folders are eligible, Quack offers two choices.

- **Allow for this folder** gives the program one working directory. Opening a file in another folder later leaves the running program where it started.
- **Allow for all local folders** lets the extension use the current unrestricted local folders together. Approval excludes SSH folders and folders added later.

For example, open a file in your API folder and launch Quackie. Approve all local folders to include the website in the same chat. Quackie still follows the chat’s access setting. A read-only chat stays read-only.

To change an earlier choice, finish any running tasks first. Open **Settings → Preferences → Git & tools → Executables and search paths**. Under **Project approvals**, find the folder and revoke the program. Reopen the view to review the request again.

On Linux, an extension can ask separately to keep a program running in the background. If you approve, it can keep using your account’s access even after Quack closes. Reopening its page can reconnect you to that program.

## Status bar counters

An extension can show counts such as pending reviews. Hover over the icon for details or click it to run the associated command. A zero count hides the item. On Linux, background programs can keep counts up to date. Some extensions remember pending items for the next time you open that project.
