# Set up a language server

Turn on code navigation, error checks and refactoring for your language.

A language server is a separate program that understands your code. For example, Go developers use `gopls`. Install the server for your language first.

## Choose a server

LSP is off by default. Put `quack-lsp` beside `quack` or on your `PATH`. Install the server you need separately. Use language servers only in trusted projects. Some servers run project build scripts or load plugins.

| Files | Server |
| --- | --- |
| Go | `gopls` |
| TypeScript and JavaScript, including JSX and TSX | `typescript-language-server --stdio` or TypeScript 7+ `tsc --lsp --stdio` |
| Rust | `rust-analyzer` |
| Python | `pyright-langserver --stdio` |
| C and C++ | `clangd` |

[Extensions](tools.md#language-servers) can add servers for other languages. Click the language in the status bar to allow one in the project.

## Enable it in Quack

1. Open a local project you trust. Click the language name in the status bar and turn on **Enable LSP**. This switches on language support across languages. You can also use Settings or the command palette (`Ctrl+Shift+P`).
2. Check the program path and choose **Allow for this project**. Each server needs its own approval in each folder, including built-in choices like `gopls`.
3. Give the server time to read your project. Try [Go to Definition](symbols.md) on a function name.

To reconsider a denied request, click the language name and choose **Allow…**. Quack checks the saved path and the file it points to before each launch. If either changes, use **Retry** to review the new program.

The language name turns amber while the server starts or the executable needs approval, blue with an underline when it’s running, and red if it fails. Hover over it for a short status. Click it to see the server name, executable path, launch arguments and process ID when available.

If startup fails, the panel shows the reason and a **Retry** button. After five minutes without a request the server goes **Idle**. Click **Start** in the panel or keep editing to start it again.

## If Quack cannot find the program

Use **Settings → Preferences → Git & tools** → [Executables and search paths](tools.md#executables-and-search-paths) to select a server or toolchain per project. Only a server’s own extra folders are prepended to its PATH. Changing the settings restarts the server on demand.

For Go, Quack also checks the inherited `GOBIN`, the first `GOPATH` entry’s `bin` folder or the default `~/go/bin` after PATH. Add any custom directory set only through `go env -w` yourself.

For TypeScript 7 or newer, Quack offers the project's `node_modules/.bin/tsc` first. Choose it and confirm **Allow for this project** to use the native server. If a previously approved `typescript-language-server` fails to initialize, click the language name and choose **Retry** to see local choices.

An explicit path takes precedence. You can change it under **Git & tools**.

## What the helper sees

Requests include the active UTF-8 draft and related unsaved text drafts (up to 8 MiB each and 32 MiB total). Nearby-word matching stays local.

The helper keeps one server at a time and exits after five minutes without a request. **Disable LSP** and quitting the editor also stop the helper and its server. The setting is saved across launches.
