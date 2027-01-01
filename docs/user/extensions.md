# Add an extension

Find a tool, review its permissions and keep it up to date.

Open **Settings → Extensions** to search **Updates**, **Installed** and **Available** together. You can also install from Git or load a local folder. [Extensions](extensions.md) can add commands, views, pages, language servers and formatters. You approve their permissions for each local project.

![Extensions tab with a search box and installation controls](images/extensions.png)

## Use an extension

Open **Settings → Extensions** or choose **Extensions: Manage** in the palette.

Search once across the [official registry](https://quackeditor.com/extensions/registry.json) and installed extensions. Search matches names, IDs, authors, descriptions, repositories and categories. **Ctrl+F** returns to the search field.

- **Updates** comes first. Quack offers a newer version only when the repository matches and the API is compatible. You approve each update individually.
- **Installed** includes the other installed extensions and local folders. Use its switch to allow it in this project. Expand the row to review permissions or remove it.
- **Available** shows the remaining listings. **Install** downloads the registered commit. Check the source and permissions before agreeing.

Click an extension card to see up to three screenshot thumbnails, the formatted README, license and API version. Click a thumbnail to enlarge it, then click the enlarged image to close it. Right-click a link for **Open in browser** and **Copy URL**.

These actions also work on links in extension pages and language server popups, and on web addresses in the editor.

Quack reads its local index when you open Extensions and refreshes it in the background. **Reload** refreshes it again. Search and previously loaded images work offline, even if a refresh fails. An offline index can be out of date. **Clear caches** in **Preferences → Git & tools** removes cached indexes and images.

Quack only contacts the official registry for discovery. Previously saved custom registries are inactive. Choose **Install…** to install directly from Git or load a local folder.

Anyone can submit an extension to the official registry. **A listing does not guarantee safety.** Review the publisher, code and permissions. A Git URL or folder that doesn't match a listing is unlisted.

## From the website

[Browse the directory](https://quackeditor.com/extensions/) on any device. On desktop, **Install in Quack** opens a link such as `quack://extensions/install?url=https%3A%2F%2Fgithub.com%2FQuackEditor%2Fquack-ext-issues.git`. The directory includes the ID, version and full commit.

Quack asks before downloading, then checks the manifest and asks before installing. If no local project is open, choose one first. Phones and tablets show a preview with no installation controls.

The packaged Linux and BSD desktop entry registers the scheme. For a local binary, use `quack -install-desktop`. The macOS application bundle declares it. On Windows run `quack.exe -install-protocol` once for the current user.

If your desktop doesn’t handle links, expand **Install from Git** on the extension page, copy the Git URL and use the command below.

## From Git or a folder

Open the command palette and choose **Extensions: Install from Git**, then enter the address of a repository, such as `https://example.com/name/extension.git` or `git@example.com:name/extension.git`. Quack downloads and builds the extension, then shows where it comes from and what it can do.

Nothing is installed until you agree. The commands appear in the palette under the extension's name. You can give them shortcuts in Settings. An extension can suggest some, which only work while nothing else uses the key.

The first time you run extension code in a project, Quack shows what the extension can do and asks you to allow it. It asks again if an update wants more. Extensions don't work in SSH projects.

After changing an extension's files, choose **Extensions: Reload**. To stop a command, choose **Extensions: Cancel Running Commands**.

**Settings > Extensions** lists the installed extensions and any problems. **Permissions** shows what an extension can do. You can allow or stop an extension in the current project there, after Quack shows everything it asks for.

## Install, update and uninstall

- **Install from Git** copies the latest commit of the repository's default branch. A registry install uses its recorded commit instead. The copy stays at that commit, and Quack never updates an extension by itself.
- **Update** in **Settings > Extensions** checks the registered release, or the default branch for an unlisted extension, and shows the new version and any new permissions. If you go on working during the download, Quack doesn't interrupt you. Choose **Extensions: Finish Installing** when you are ready.
- **Uninstall** removes the files, the extension's stored data and its logins.

To stop a download, choose **Extensions: Cancel Running Commands**.

You need Git. For a private repository, it uses your credential helper or SSH key, and Quack doesn't ask for a password. An extension can't contain links or submodules, and nothing in the repository runs while installing. `quack.json` must be at the top of the repository, which can have at most 2,000 files and 10 MiB.

The server must support shallow clones, as the usual Git services do.

If another extension with the same ID comes from a different address, uninstall the old one first. It doesn't get its permissions or logins.

To use an extension from a folder instead, choose **Extensions: Load Folder** and pick the folder, or put it in the `extensions` folder beside `settings.json`. **Unload** asks before removing the extension’s stored data and logins.

It keeps the source files. A different folder needs a new approval even when its extension ID matches.

## Themes and snippets

Under **Settings → Preferences → Theme & fonts**, open the first tile to search your installed themes. Installing a pack leaves your current colors alone. Updating the selected theme refreshes its colors. Removing it brings back the built-in Quack theme.

Other windows follow on their next extension reload. If a pack cannot be read, Quack keeps its last working colors.

Choose **Insert Snippet** to see templates for the current file. Pack entries show the extension ID. Use one caret, then **Tab** and **Shift+Tab** to move between fields. Your own entries in `snippets.json` take priority.

Neither picker runs extension code. Authors can put both kinds of pack in [one manifest](https://quackeditor.com/extensions/docs/packs/).

Packs can also associate a suffix with a built-in language. For example, a pack can highlight `.templ` files as HTML. Quack applies the mapping when the pack loads and removes it when you uninstall the pack. This starts no language server.

## When extensions run

Extensions add commands, snippet and theme packs, sidebar views, pages, [language servers](tools.md#language-servers), [test targets](tools.md#test-targets-and-drafts) and [formatters](tools.md#formatters) to Quack. Commands use TypeScript and need no Node.js to build or run.

Themes, snippets and file associations can ship in a manifest alone. **This is an early version**, and the API can still change.

Quack reads manifests after the first frame. Commands and views run in the separate `quack-ext` helper. In a local project, you can enable formatting on save for a file type. **Save** and **Save All** then run the formatter before writing to disk. If formatting fails, Quack warns you and saves the original draft.

See [Project privacy](privacy.md#restrict-a-project) to pause extension code, isolate stored values by project and check which environment variables Quack filters.

Want to build your own? Open the [extension developer guides](https://quackeditor.com/extensions/docs/).
