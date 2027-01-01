# Use the terminal

Run a shell alongside your code and keep it open while you edit.

Press **Ctrl + Backtick** to open or hide the terminal. Hiding keeps the shell running. Use **+** to add a tab in the current section. The split button opens a new section to its right. Drag the divider between two sections to resize them.

Quack remembers their relative widths for each project. Each section shows its selected terminal and has its own tab strip. Scroll over a strip to switch tabs in that section. Use **×** beside a tab to close it. Closing the last tab removes its section.

Closing the final section stops the separate `quack-term` process and leaves the panel open. Use **+** to start a new shell. The split button returns when a shell is open.

![The Terminal tab with a running shell and its output](images/terminal.png)

## Switch projects and restart

Quack remembers the panel’s visibility and height, tab order, splits and focused pane for each project. **Reopen Window** and **Restart Quack** reconnect to the running shells, including their jobs and scrollback, if the new editor connects within 30 seconds using a compatible helper protocol.

Quitting Quack or closing a project ends the shells. The next time you open the project, all saved tabs start fresh shells in their last known directories, even when the panel is hidden. Background tabs update their titles without streaming screen contents.

Linux tracks local shell directories directly. Other platforms and SSH sessions use the directory reported by the shell through OSC 7 when available. Quack saves no terminal output or command history and never replays commands.

New shells start in the project directory. Right-click a file or folder in the tree and choose **Open in Terminal** to start there. SSH projects open a remote shell by default. Choose **New Local Terminal** from the terminal context menu for a local shell in your home directory.

## Text, tabs and shortcuts

The terminal uses the editor’s code font, size, line height and theme. ANSI accents follow the palette, including live theme previews. Quack adjusts low-contrast text against its cell or selection background, including ANSI, 256-color and RGB text. Background colors stay unchanged.

- **Ctrl+Shift+P** opens Quack’s command palette. Press **Esc** to return to the shell. Click empty space beside the terminal tabs to return focus to the editor.
- **Ctrl+Shift+C** copies a selection and **Ctrl+Shift+V** pastes. **Ctrl+C** goes to the shell.
- **Ctrl+PageUp** and **Ctrl+PageDown** switch terminal tabs. Search for Terminal in Keyboard Shortcuts to customize the commands.
- Hold **Shift** to select text when a program handles the mouse. **Ctrl+Click** opens a web hyperlink.
- Quack blocks OSC 52 clipboard reads and writes by default. To allow writes from the focused terminal in this project, enable **Preferences → Git & tools → Terminal clipboard writes**. Reads stay blocked.

## Scrollback history

Set `QUACK_TERM_HISTORY` before launching Quack to keep between 1 and 100,000 physical rows per session. The default is 10,000. When reading history, Quack keeps the same text in view through width changes until the corresponding line is evicted.

Typing returns to live output. Reflow applies to scrollback. Programs drawing a live grid are responsible for repainting after a resize. See the [terminal measurements](https://github.com/QuackEditor/Quack/blob/main/scripts/benchmark/terminal/README.md) for CPU and memory trade-offs.
