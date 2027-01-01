# Launch Quack from a terminal

Open a project, start a restricted session or restart the editor.

| Command | Result |
| --- | --- |
| `quack` | Choose a project. |
| `quack .` | Open the current folder. |
| `quack team.quack-workspace` | Open the local and SSH folders in a [saved workspace](workspaces.md). |
| `quack -restricted ./folder` | Open a closed local folder with tools restricted. |
| `quack -maximized .` | Open a maximized window. |
| `quack -fullscreen .` | Start in full screen. |
| `quack ssh:my-server:/home/dev/app` | Open a [remote folder](remote.md). |

## Open a single file

Run `quack path/to/file.go` to open a file in the closest open project that contains it. Quack brings that window forward and opens a new tab or focuses the existing tab. The tab stays open when you preview other files. If no open project contains the file, its parent folder becomes the project.

## Wait for the window

On Linux, macOS and the BSDs, Quack returns your shell prompt after the first frame. You can close the terminal and keep editing. Use `quack -wait .` to keep the command running until you close the editor.

The `-trace` option also stays in the foreground and prints the GPU name, drawable size, scaling and timings through the first buffer swap.

## Version and restart

Run `./quack -version` to check the release version. Local builds made with `make` report the short commit hash, which also appears on the welcome screen. Plain `go build` reports `dev`.

In the command palette, choose **Reopen Window** to restart only the current window or **Restart Quack** to restart all open windows. From the terminal, `quack -restart` restarts all windows with the executable you run it from. Each window saves its session and returns with the same project, tabs, drafts and window state.

A window that is saving or running a Git operation finishes first. `make` does this after it builds a new `./quack`.

## Desktop integration

On Linux and BSD, run `./quack -install-desktop` to add Quack to your applications menu and the **Open With** list for text files. The launcher points to this executable and opens the welcome screen when launched without a file. Run the command again if you move the binary.

The launcher and [duck icons](https://github.com/QuackEditor/Quack/blob/main/assets/icons/quack/linux/hicolor) go under `$XDG_DATA_HOME`, which defaults to `~/.local/share`.
