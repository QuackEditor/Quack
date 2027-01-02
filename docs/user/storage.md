# Caches and saved data

Find Quack’s files and clear caches without losing drafts or file history.

## Where files live

| Platform | Cache folder | Saved state folder |
| --- | --- | --- |
| Linux, FreeBSD, NetBSD and OpenBSD | `~/.cache/quack` | `~/.local/state/quack` |
| macOS | `~/Library/Caches/quack` | `~/.local/state/quack` |
| Windows | `%LOCALAPPDATA%\quack` | `%USERPROFILE%\.local\state\quack` |

On Linux and BSD, setting `XDG_CACHE_HOME` to an absolute path tells Quack to use `$XDG_CACHE_HOME/quack`. On all platforms, if you set `XDG_STATE_HOME`, Quack looks for saved state in `$XDG_STATE_HOME/quack`.

For preferences, shortcuts, snippets and installed extensions, see [where Quack looks for settings](settings.md#where-quack-looks-for-settings). The global settings folder contains `settings.json`, `shortcuts.json`, `snippets.json` and the `extensions` folder.

## Clear caches

Open **Settings → Preferences → Git & tools → Clear caches**. Quack resets the current window’s display caches and per-file word wrap choices for the current project. It also clears two folders shared by all projects.

| Cache subfolder | Contents | Removed by Clear caches |
| --- | --- | --- |
| `git-avatars` | Git avatars and failed lookups | Yes |
| `registries` | Extension catalog indexes and images | Yes |
| `extensions` | Compiled JavaScript bundles for extensions | No |
| `servers` | Downloads for setting up the Quack server over SSH, grouped by version | No |

If you rely on the extension catalog offline, wait until you can reconnect before clearing it. **On Windows, keep the parent cache folder.** It may also contain your Quack installation.

## Keep your saved state

The state folder can contain private code and unsaved edits. **Clear caches** leaves your drafts, open tabs, undo history and [Timeline](timeline.md) intact.

- Each project has a folder named with a hash of its location. Its `session.json` records open tabs and their positions. Older projects may still use a folder under `qe` or `qc` alongside `quack`.
- `timeline/files` holds saved versions of files.
- `recent.json` and `recent-commands.json` record recent projects and commands.
- `extensions` holds saved data for each extension. The folder with the same name in the cache contains only compiled code.

To reopen unsaved work, see [draft recovery](recovery.md).
