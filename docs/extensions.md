# Quack Extensions

Extensions add commands, snippet and theme packs, sidebar views, pages, [language servers](#language-servers), [test targets](#test-targets-and-drafts) and [formatters](#formatters) to Quack. Commands use TypeScript and need no Node.js to build or run. Themes, snippets and file associations can ship in a manifest alone. **This is an early version**, and the API can still change.

Quack reads manifests after the first frame. Commands and views run in the separate `quack-ext` helper. In a local project, you can enable formatting on save for a file type. **Save** and **Save All** then run the formatter before writing to disk. If formatting fails, Quack warns you and saves the original draft.

See [Project privacy](project-security.md#restrict-a-project) to pause extension code, isolate stored values by project and check which environment variables Quack filters.

## Use an extension

Open **Settings → Extensions** or choose **Extensions: Manage** in the palette.

Search once across the [official registry](https://quackeditor.com/extensions/registry.json) and installed extensions. Search matches names, IDs, authors, descriptions, repositories and categories. **Ctrl+F** returns to the search field.

- **Updates** comes first. Quack offers a newer version only when the repository matches and the API is compatible. You approve each update individually.
- **Installed** includes the other installed extensions and local folders. Use its switch to allow it in this project. Expand the row to review permissions or remove it.
- **Available** shows the remaining listings. **Install** downloads the registered commit. Check the source and permissions before agreeing.

Click an extension card to see up to three screenshot thumbnails, the formatted README, license and API version. Click a thumbnail to enlarge it, then click the enlarged image to close it. Right-click a link for **Open in browser** and **Copy URL**. These actions also work on links in extension pages and language server popups, and on web addresses in the editor.

Quack reads its local index when you open Extensions and refreshes it in the background. **Reload** refreshes it again. Search and previously loaded images work offline, even if a refresh fails. An offline index can be out of date. **Clear caches** in **Preferences → Git & tools** removes cached indexes and images.

Quack only contacts the official registry for discovery. Previously saved custom registries are inactive. Choose **Install…** to install directly from Git or load a local folder.

Anyone can submit an extension to the official registry. **A listing does not guarantee safety.** Review the publisher, code and permissions. A Git URL or folder that doesn't match a listing is unlisted.

### From the website

[Browse the directory](https://quackeditor.com/extensions/) on any device. On desktop, **Install in Quack** opens a link such as `quack://extensions/install?url=https%3A%2F%2Fgithub.com%2FQuackEditor%2Fquack-ext-issues.git`. The directory includes the ID, version and full commit. Quack asks before downloading, then checks the manifest and asks before installing. If no local project is open, choose one first. Phones and tablets show a preview with no installation controls.

The packaged Linux and BSD desktop entry registers the scheme. For a local binary, use `quack -install-desktop`. The macOS application bundle declares it. On Windows run `quack.exe -install-protocol` once for the current user. If your desktop doesn’t handle links, expand **Install from Git** on the extension page, copy the Git URL and use the command below.

### From Git or a folder

Open the command palette and choose **Extensions: Install from Git**, then enter the address of a repository, such as `https://example.com/name/extension.git` or `git@example.com:name/extension.git`. Quack downloads and builds the extension, then shows where it comes from and what it can do. Nothing is installed until you agree. The commands appear in the palette under the extension's name. You can give them shortcuts in Settings. An extension can suggest some, which only work while nothing else uses the key.

The first time you run extension code in a project, Quack shows what the extension can do and asks you to allow it. It asks again if an update wants more. Extensions don't work in SSH projects.

After changing an extension's files, choose **Extensions: Reload**. To stop a command, choose **Extensions: Cancel Running Commands**.

**Settings > Extensions** lists the installed extensions and any problems. **Permissions** shows what an extension can do. You can allow or stop an extension in the current project there, after Quack shows everything it asks for.

### Install, update and uninstall

- **Install from Git** copies the latest commit of the repository's default branch. A registry install uses its recorded commit instead. The copy stays at that commit, and Quack never updates an extension by itself.
- **Update** in **Settings > Extensions** checks the registered release, or the default branch for an unlisted extension, and shows the new version and any new permissions. If you go on working during the download, Quack doesn't interrupt you. Choose **Extensions: Finish Installing** when you are ready.
- **Uninstall** removes the files, the extension's stored data and its logins.

To stop a download, choose **Extensions: Cancel Running Commands**.

You need Git. For a private repository, it uses your credential helper or SSH key, and Quack doesn't ask for a password. An extension can't contain links or submodules, and nothing in the repository runs while installing. `quack.json` must be at the top of the repository, which can have at most 2,000 files and 10 MiB. The server must support shallow clones, as the usual Git services do.

If another extension with the same ID comes from a different address, uninstall the old one first. It doesn't get its permissions or logins.

To use an extension from a folder instead, choose **Extensions: Load Folder** and pick the folder, or put it in the `extensions` folder beside `settings.json`. **Unload** asks before removing the extension’s stored data and logins. It keeps the source files. A different folder needs a new approval even when its extension ID matches.

### Themes and snippets

Under **Settings → Preferences → Theme & fonts**, open the first tile to search your installed themes. Installing a pack leaves your current colors alone. Updating the selected theme refreshes its colors. Removing it brings back the built-in Quack theme. Other windows follow on their next extension reload. If a pack cannot be read, Quack keeps its last working colors.

Choose **Insert Snippet** to see templates for the current file. Pack entries show the extension ID. Use one caret, then **Tab** and **Shift+Tab** to move between fields. Your own entries in `snippets.json` take priority.

Neither picker runs extension code. Authors can put both kinds of pack in [one manifest](https://quackeditor.com/extensions/docs/packs/).

API 4 packs can also associate a suffix with a built-in language. For example, a pack can highlight `.templ` files as HTML. Quack applies the mapping when the pack loads and removes it when you uninstall the pack. This starts no language server.

### Context menus and previews

Right-click a file, folder, tab, editor or selection to see commands for that location. When several apply, choose **Extensions…**. Opening the menu only reads the command list. A command can ask you to tick several choices, then press **Done**, or press **Escape** to cancel.

An extension can propose changes to the current document. **Apply** edits the draft in one undo step. **Discard**, **Escape** and the close button leave the draft alone. If the file changed during review, run the command again. A report can also offer buttons to open a project location or run another command. Press **Tab** to open the actions menu.

### Project commands

A command can find files, search text, list changed Git paths or collect open tabs. Searches read saved files by default. Searching unsaved text also needs open-document access. Only loaded, named text drafts participate. An extension can show results in an editable untitled tab. **Save As** lets you choose where to write it.

API 4 adds regular expressions, case and whole-word options, folder searches, document symbols, current Problems and Git diffs. A command can read or replace all selections, including a small selection in a large file. Clipboard access allows a command to copy text while the window has focus. Extensions cannot read the clipboard through this API.

Quack runs one extension scan at a time per window. It stops the scan when you cancel the command or close its view. Opening a project, typing and saving do not start these scans.

### Views and pages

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

### Sidebar actions and output

With API 11, set `views.results.icon` in `quack.json` to a built-in symbol such as `"flask"` or a packaged transparent PNG such as `"assets/toolbar.png"`. Quack displays the image at 18 logical pixels. The top-level `icon` remains the artwork for Settings.

A view provider can return up to 12 header buttons from `buttons()`. Each button names a declared command and a built-in icon. Quack uses the command title as the default tooltip and moves actions that don't fit into **…**. Call `views.refresh("results")` when the button state or rows change. Use stable IDs across refreshes and answer `items` with just the children of the requested parent. Set `expandable: true` on branches. Quack can open one `expanded: true` branch per list automatically and respects manual collapse.

With API 13, set `openOnClick: true` on an expandable item to run its `open` handler when the user clicks the label or presses Enter. The arrow still expands and collapses children. Use `await ctx.open("cart_test.go", { symbol: "TestCart" })` to jump to a declaration in that file. Quack checks the project path and looks up the exact name in the current draft.

Commands can write to named channels in **Output** beside **Problems**. This handler runs a declared program named `check` and keeps its log separate from the summary.

```ts
const report = ctx.output("Report")
await report.replace("Checking…")
await report.show()
await ctx.output("Log").clear()
const result = await ctx.exec("check", undefined, { output: "Log" })
await report.replace(result.code ? "\x1b[31mCheck failed\x1b[0m" : "\x1b[32m✓ Passed\x1b[0m")
```

`exec` copies captured output to **Log** on completion and returns plain text to the extension. For incremental output, await `append(text)` in batches. `replace(text)` starts a report at the top. Both accept a second argument with `path` and optional `position` to link lines to a project file. Writing does not open the panel or change the selected channel.

Output accepts Unicode and ANSI SGR colors, bold, dim, italic and underline. Styles reset between writes. Use `ctx.showPage({ title, markdown })` for a finished Markdown document. Each channel retains up to 1 MiB of text, 10,000 lines and 16,384 style changes during the project session.

### WebViews

In local projects, API 7 extensions can open a packaged page in the right sidebar or an editor tab. [Ombrine](guide.md#extension-webviews) renders the page in a separate `quack-ext` process. Click the icon beside **×** in the heading to move the page to a tab or dock it on the right. You can keep several WebView tabs open at once, including different views from the same extension. Opening the same view again reveals or moves it. Switching tabs and docking preserve the page, its draft and any running program. The right sidebar holds one WebView. Move it to a tab or close it before docking another.

With API 14, add `"sidebar": true` to a command that opens a WebView on the right, for example `"commands": { "chat": { "title": "Open Chat", "sidebar": true } }`. The empty right sidebar lists the command beside the extension’s `icon`. Selecting it runs the usual command with project approval. Its handler still calls `ctx.showWebView("chat")`. Leave the flag off commands that open tabs.

A WebView can also own one interactive program. The project approval lists its command. The program runs in the project directory with your account's access. The extension can send it input and read its output. Closing the page, reloading extensions or revoking permission ends the program.

For extension authors, declare `"webviews": { "chat": { "title": "Chat", "entry": "dist/chat.html" } }` in `quack.json`. Ship one self-contained UTF-8 HTML file up to 1 MiB with inline scripts and styles. Register the page and a command in `activate`.

```ts
webviews.register("chat", {
  onOpen: (_, view) => view.postMessage({ ready: true }),
  onMessage: (_, view, message) => view.postMessage({ received: message }),
})
commands.register("chat", {
  async run(ctx) { await ctx.showWebView("chat", { location: "right" }) },
})
```

The packaged page uses `window.quack.postMessage(value)` to send JSON up to 64 KiB and `window.quack.onMessage(fn)` to receive JSON up to 256 KiB. Register the listener before DOMContentLoaded. Pages cannot navigate away or access the network directly. Route requests through the extension and its declared permissions. The editor supplies CSS variables including `--quack-background`, `--quack-foreground`, `--quack-accent`, `--quack-font` and `--quack-size`.

Call `view.startProcess` in `onOpen` with an ID from `permissions.processes` to exchange newline-delimited JSON. Each entry is a fixed array of program and arguments. Keep session state on the extension side and restore the page if a browser recovery calls `onOpen` again. See the [API types](../extensions/sdk/quack.d.ts) for the callbacks and the fake editor.

Closing a WebView normally stops its program. On Linux, API 9 adds an optional `permissions.backgroundProcesses` mapping from a declared process ID to a TypeScript file, for example `{ "agent": "src/worker.ts" }`. This requires separate project approval. The program can still act with your account’s access after Quack closes.

Export a synchronous `handle: BackgroundHandler` from that file. A separate helper runs it without editor or storage APIs. The handler receives `attach`, `detach`, `input` from the extension and `output` from the program. Use `port.send` to write to the program and `port.post` to reply to the current view. Return true while work must continue without a view. When detached and idle, the helper exits after a short grace period.

Calling `startProcess` again from the same project and extension with the same grant and process ID reconnects to the worker if it is still running. Only the latest connection receives messages. Keep enough state to restore the view on reconnect. Calling `stop()` or revoking the project grant ends the worker. Uninstalling the extension, or an update that changes its permissions, ends its workers in all projects.

### Status bar counters

With API 10, declare up to 12 items in `quack.json`. Each uses a built-in icon and runs a declared command when clicked. Higher priorities stay visible longer. Lower order values appear farther left.

```json
{
  "commands": { "reviews": { "title": "Show reviews" } },
  "statusBar": {
    "pending": {
      "icon": "clock", "command": "reviews", "tooltip": "Pending reviews",
      "color": "blue", "priority": 2, "order": 1
    }
  }
}
```

Call `await ui.setStatusCounts({ pending: 3 })` to replace your foreground counts. Zero and omitted items disappear. Use integers up to 999999. Existing `ui.setStatus` text labels work independently.

On Linux, set an item's `process` to a declared background process ID to let its adapter update the count with `port.setStatus({ pending: 3 })`. This updates only the supplied items. Quack observes approved workers on project open without starting the program or keeping an idle worker alive. Live counts disappear when the worker exits.

For a process item with `"persistent": true`, pass a map such as `port.setStatus({ pending: { review42: "v2" } })`. Quack counts the keys and saves the map locally for this project, extension, grant and process. Use opaque IDs and revisions of 1–128 bytes. Keep sensitive content out of the map. Read it with `port.savedStatus("pending")` and pass an empty map to clear it. A false return from `setStatus` means saving failed.

A command can use `ctx.showWebView("chat", { location: "existing" })` to reveal a page where it is. A new page opens in the right sidebar if free, otherwise in a tab. Use `view.visible` and `view.onVisibilityChange` to distinguish a visible page from a hidden tab, regardless of keyboard focus.

### Logins

Some extensions can use your account on a service. Quack asks for the login, not the extension, and the choice counts for one project. You can paste a token, use the login that Git has for the same site, or let Quack run a program such as `gh` if the extension names one. The approval shows the whole command.

- The extension never sees the token. Quack adds it only to requests to that one server and doesn't follow redirects with it.
- Quack checks whose token it is. If the login is missing or belongs to someone else, the request fails. It never uses another login instead, and ignores `GH_TOKEN` and other variables that end in `_TOKEN`.
- Before an extension changes something with your login, Quack shows the account, the address and the content. Nothing is sent until you choose **Send**.
- Quack saves pasted tokens and API keys in macOS Keychain, Windows Credential Manager or a Linux Secret Service keyring. On Linux, make sure your desktop keyring is running and unlocked. If Quack cannot save a new credential, it warns you and keeps it in memory for this session.
- Older credentials saved through Git migrate on first use. Quack checks that the keyring can return the secret before asking Git to remove its copy.

A login from Git may lack the rights that a service wants for its API. `git push` can use another account than the login, for example your SSH key.

### Issues & Pull Requests

[This extension](https://github.com/QuackEditor/quack-ext-issues) has its own repository. Install it from `https://github.com/QuackEditor/quack-ext-issues.git`. It lists issues and pull requests from GitHub and GitLab, shows checks, checks out pull requests and creates them.

**Only allow extensions you trust.** They run in a separate process and can only use what Quack offers them, but that is not a sandbox of the operating system.

## Write an extension

[Build your first extension](https://quackeditor.com/extensions/docs/getting-started/) with the bundled `quack-ext` helper. The [developer documentation](https://quackeditor.com/extensions/docs/) covers the editor API, testing and distribution. The [Markdown sources](https://github.com/QuackEditor/extensions/tree/main/docs) live with the registry.

### Executables and search paths

Open **Settings → Preferences → Git & tools → Executables and search paths** in a local project. Choose **Search paths for extensions** and enter `~/.orz/bin` or a list such as `~/.local/bin:~/.orz/bin`. Use `;` between paths on Windows. The desktop launcher can keep its usual environment.

Choose an extension or a language server to set its own folders. Choose an executable to inspect the current path, browse, type an absolute path or reset the override. Use **Edit · This project** to keep a choice in Quack’s private session for that folder. Global settings live in `settings.json` under `ToolPaths`. Never put credentials in these settings.

For example, set the build extension’s `java` to `/opt/jdk-17/bin/java`. For JDTLS, add `/opt/jdk-21/bin` to its search paths and set **Environment** to `JAVA_HOME=/opt/jdk-21`. Only JDTLS inherits those additions. You can enter several variables separated by semicolons.

Quack checks overrides first, from server to extension to global. An invalid override stops the launch. Otherwise it searches server folders, extension folders, global folders and then inherited PATH. Project settings take precedence at the same level. The picker lists matching project tools first. It checks `node_modules/.bin`, `.venv` and `venv` executables, `vendor/bin`, `bin`, Gradle and Maven wrappers, and explicitly declared relative commands. Select a local path to use it only in this project. Quack never adds these directories to PATH. On Windows choose a native executable, not a batch file.

**Approval is separate.** Built-in language servers also need individual executable approval in each project. On first use, including after upgrading, review the path and choose **Deny** or **Allow for this project**. A changed path or symlink target needs fresh approval. Revoke a grant under **Project approvals** in the same menu. Replacing the contents of a file at the same path does not trigger a check. Only approve trusted tools and projects. An interpreter can run arbitrary code with your privileges.

### Run a program

See [Programs, tests and formatters](https://quackeditor.com/extensions/docs/tools/). Review each command before allowing it in a project. Programs run with your access to the computer.

### Test targets and drafts

[Running tests](https://quackeditor.com/extensions/docs/tools/#test-targets-and-drafts) can offer to save your named drafts first. Choose **Save All and Run**, **Run Saved Files** or **Cancel**. Untitled tabs stay untouched.

### Formatters

[Formatters](https://quackeditor.com/extensions/docs/tools/#formatters) can format a whole draft or a selection. Enable format on save separately for each project and suffix.

### Language servers

See [extension language servers](https://quackeditor.com/extensions/docs/language-servers/) and [Quack's language server settings](guide.md#language-servers). Install the server and click the language in the status bar to approve it.

### Shortcuts

An extension can [suggest shortcuts](https://quackeditor.com/extensions/docs/commands/#shortcuts). Change them in Settings.

### Accounts

Read [how extensions use accounts](https://quackeditor.com/extensions/docs/accounts/) and [how to manage logins](#logins).

## Publish an extension

Follow the [publishing guide](https://quackeditor.com/extensions/docs/publishing/) to prepare a release and submit it to the directory.

### Share a Git repository

For a direct install, [share your Git URL](https://quackeditor.com/extensions/docs/publishing/#share-a-git-url).
