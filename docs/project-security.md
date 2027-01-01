# Project permissions and privacy

**“Allow for this project” tells Quack where to remember your decision.** An approved native program can read and change files outside that folder with your account's permissions.

For example, Quack checks that an extension's `project.readFile` request stays inside the project. If you also approve a formatter, the formatter runs as a separate program. It starts in the project directory and can use your files, network and inherited environment variables independently of the extension API. Keep secrets out of the environment you use to launch Quack when working with third-party tools.

If a project must stay isolated, run Quack and its tools in an environment that only grants the file and network access the work requires. This applies the [principle of least privilege](https://csrc.nist.gov/glossary/term/least_privilege) to the whole process, including any programs it starts.

## Restrict a project

Use `quack -restricted ./folder` to apply restrictions before a local project starts. Use a folder that is closed in Quack. For an open folder, choose **Settings → Preferences → Git & tools → Project privacy → Restricted project**. Quack saves the restriction before opening the project. Opening a subfolder or a file inside it also inherits the restriction. To lift an inherited restriction, allow tools in the parent and reopen the subfolder.

Confirming the switch stops terminal tabs and extension work, closes WebViews and stops language servers. Finish any work in those tools first. While restricted, Quack blocks extension code, formatters, hint providers, language servers, terminals, Git auto-fetch and remote avatars. Turning the switch off allows existing approvals to take effect again.

Editing, recovery, local search, Git and manual actions such as browsing the extension directory remain available. Quack can still invoke system tools such as Git and ripgrep. Use operating system isolation for a hard limit on file or network access.

Quack checks local and worktree Git settings before each Git command. It stops Git operations if it finds repository-defined filters, hooks, credential helpers, HTTP proxy or TLS overrides, configuration includes or other program settings. Quack also disables automatic discovery of bare repositories and external text conversion for blame. It skips the default repository hooks and accepts an absolute hooks directory from user or system configuration. It also skips checking for uncommitted changes inside submodules. Open a submodule separately to review its working tree. Use an external Git client for repositories that require local hooks or filters, after reviewing their configuration.

The same section offers two independent switches.

- **Isolate extension storage** gives extensions an empty project-specific store on first use. Switching closes WebViews and restarts the extension host on demand. Switching back restores access to shared storage. Both stores remain on disk. This setting leaves accounts, shared API keys, explicit project storage and native tools' own files alone.
- **Terminal clipboard writes** allows the focused terminal to set your clipboard. The default is off, including for SSH projects. Manual copy and paste still work.

Quack filters common credential variables such as `GITHUB_TOKEN`, `AWS_SECRET_ACCESS_KEY`, `DATABASE_URL` and `SSH_AUTH_SOCK` from extension and language server processes. Tools that previously relied on those variables may need separate configuration. Your shell and Quack's own Git commands keep their normal environments. Variable names vary, so keep unrelated secrets out of the parent environment.

## What can run

| Feature | Access and lifetime | How to limit it |
| --- | --- | --- |
| [Extensions](extensions.md#use-an-extension) | Installation and project approval are separate. Quack asks again if an update requests more permissions. Extensions only run in local projects. | Review the source and permissions in **Settings → Extensions**. Use the project switch to withdraw approval. |
| [Programs and language servers](extensions.md#executables-and-search-paths) | Test runners, formatters, login commands and servers run with your access. A tool can also run project code. Executable approvals track paths and symlink targets. Replacing the contents at an approved path keeps that approval. | Review **Git & tools → Executables and search paths → Project approvals**. Revoke a tool when you no longer trust its source. Quack disables LSP by default. |
| [WebViews](extensions.md#webviews) | The packaged page runs in an offline renderer. It can exchange messages with its extension. An approved interactive program can receive input and return output. A separately approved Linux background program can continue after Quack exits. | Review the extension's hosts and programs together. Closing a view stops its ordinary program. Revoke project approval to stop background work. |
| [Terminal](guide.md#terminal) | A shell has the local or SSH account's access. Hiding the panel keeps shells alive. Reopening a project starts fresh shells for saved tabs, even hidden ones. A live restart can reconnect to existing jobs. | Close the tabs before leaving a project to avoid starting those shells on reopen. Clipboard writes require opt-in and terminal focus. Quack blocks clipboard reads through OSC 52. Check pasted text before running it. |

## What can leave the project

Project read access covers saved files. Document read access covers open text, including unsaved edits. Review these permissions together with the destinations the extension can contact. For example, a selected [hint provider](guide.md#editing) can run as you type and send draft text to an approved service. Choose **Preferences → Code assistance → Hint provider → Local words only** to stop provider requests.

The extension host checks public HTTPS requests and redirects against the declared hosts. [Account requests](extensions.md#logins) use separate rules. The host adds the credential and refuses redirects. Ordinary account writes require confirmation. Approving a shared API key permits automatic POST requests to the listed endpoints, including requests that may incur charges. Each project must approve use separately. Signing out of that shared key affects all projects using it.

Quack also makes requests of its own. Opening Extensions refreshes the official directory. Markdown Preview asks before loading remote images. Git auto-fetch is off by default. [Author avatars](guide.md#author-avatars) default to local initials. Remote mode may send a repository name and commit ID to the Git host or an email hash to Gravatar.

## What stays on disk

| Data | Scope |
| --- | --- |
| [Recovery data](guide.md#drafts-and-recovery) | Quack keeps paths, search text, unfinished commit messages and draft edits in local project state. [SSH projects](guide.md#remote-folders-over-ssh) also leave local drafts. Git recovery can include file contents. **Clear caches** preserves drafts. Protect the state directory and its backups like source code. |
| [Extension storage](../extensions/sdk/quack.d.ts) | An extension's ordinary storage is shared across windows and projects by default. `storage.project` separates values by extension and project. Keep credentials in the account system and project data in project storage. |
| [Pasted tokens and API keys](extensions.md#logins) | Quack uses the operating system keyring. If it cannot save a new credential, Quack warns you and keeps it in memory for the session. |
| [Terminal state](../cmd/quack/terminal_state.go) | Quack saves layout and working directories. Shell output and command history stay out of the project session file. Your shell may keep its own history. |

## Checks for maintainers

These are focused regression tests for the stated behavior. They cannot establish that every access path is safe.

| Boundary | Examples |
| --- | --- |
| Project privacy | [`TestRestrictedProjectLaunch`, `TestRestrictedProjectTools`, `TestTerminalClipboardPrivacy`](../cmd/quack/project_privacy_test.go) cover startup, runtime restrictions and clipboard opt-in. [`TestIsolatedDefaultStorage`](../cmd/quack-ext/host_test.go) checks storage separation. |
| Project file reads and storage | [`TestProjectFiles`, `TestProjectPermissionChecks`, `TestProjectStorageIsolation`](../cmd/quack-ext/host_test.go) cover file scope, required permissions and separate storage namespaces. The [file reader](../internal/localfile/file.go) uses [Go's directory-relative file API](https://go.dev/blog/osroot). |
| Installation and executable grants | [`TestExtensionInstall`](../cmd/quack/extension_install_test.go), [`TestDynamicExecApproval`](../cmd/quack/executable_test.go) and [`TestLSPProjectApproval`](../cmd/quack/lsp_trust_test.go) cover approval, updates and project scope. |
| WebViews | [`TestWebViewOfflineLoader` and `TestWebViewRendererAPIs`](../cmd/quack-ext/webview_quack_test.go) exercise the production `quack` build tag. [`TestBackgroundRestart` and `TestUninstallStopsBackground`](../cmd/quack/web_background_linux_test.go) cover Linux worker lifetime. |
| Credentials and network | [`TestAccountWrites`](../cmd/quack-ext/accounts_test.go), [`TestAPIKeyBoundaries`](../cmd/quack-ext/api_keys_test.go), [`TestHTTPImage`](../cmd/quack-ext/images_test.go) and [`TestInlineHintKeyApproval`](../cmd/quack/inline_hints_test.go) cover confirmation, endpoints, redirects and revocation. |
| Terminal | [`TestTerminalProtocol`](../cmd/quack-term/engine_test.go) checks clipboard behavior. [`TestTerminalWorld` and `TestTerminalRemoteWorld`](../cmd/quack/world_test.go) cover hidden tabs and local versus remote restoration. |
| Editor privacy | [`TestMarkdownImageLayout`](../cmd/quack/markdown_image_test.go), [`TestAvatarLazyLoadingAndPrivacy`](../cmd/quack/git_avatar_test.go) and [`TestSettingsClearCaches`](../cmd/quack/settings_cache_test.go) cover image consent, local avatars and retained drafts. |

If you see access you did not authorize, [report it privately](../SECURITY.md#report-vulnerabilities-privately). Use sample files and fake credentials.
