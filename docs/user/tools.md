# Use extension tools

Run tests, format code and preview edits before applying them.

## Context menus and previews

Right-click a file, folder, tab, editor or selection to see commands for that location. When several apply, choose **Extensions…**. Opening the menu only reads the command list. A command can ask you to tick several choices, then press **Done**, or press **Escape** to cancel.

An extension can propose changes to the current document. **Apply** edits the draft in one undo step. **Discard**, **Escape** and the close button leave the draft alone. If the file changed during review, run the command again. A report can also offer buttons to open a project location or run another command.

Press **Tab** to open the actions menu.

## Project commands

A command can find files, search text, list changed Git paths or collect open tabs. Searches read saved files by default. Searching unsaved text also needs open-document access. Only loaded, named text drafts participate. An extension can show results in an editable untitled tab. **Save As** lets you choose where to write it.

Tools can also use regular expressions, case and whole-word options, folder searches, document symbols, current Problems and Git diffs. A command can read or replace all selections, including a small selection in a large file. Clipboard access allows a command to copy text while the window has focus.

Extensions cannot read the clipboard through this permission.

Quack runs one extension scan at a time per window. It stops the scan when you cancel the command or close its view. Opening a project, typing and saving do not start these scans.

## Executables and search paths

Open **Settings → Preferences → Git & tools → Executables and search paths** in a local project. Choose **Search paths for extensions** and enter `~/.orz/bin` or a list such as `~/.local/bin:~/.orz/bin`. Use `;` between paths on Windows. The desktop launcher can keep its usual environment.

Choose an extension or a language server to set its own folders. Choose an executable to inspect the current path, browse, type an absolute path or reset the override. Use **Edit · This project** to keep a choice in Quack’s private session for that folder.

Global settings live in `settings.json` under `ToolPaths`. Never put credentials in these settings.

For example, set the build extension’s `java` to `/opt/jdk-17/bin/java`. For JDTLS, add `/opt/jdk-21/bin` to its search paths and set **Environment** to `JAVA_HOME=/opt/jdk-21`. Only JDTLS inherits those additions. You can enter several variables separated by semicolons.

Quack checks overrides first, from server to extension to global. An invalid override stops the launch. Otherwise it searches server folders, extension folders, global folders and then inherited PATH. Project settings take precedence at the same level.

The picker lists matching project tools first. It checks `node_modules/.bin`, `.venv` and `venv` executables, `vendor/bin`, `bin`, Gradle and Maven wrappers, and explicitly declared relative commands. Select a local path to use it only in this project.

Quack never adds these directories to PATH. On Windows choose a native executable, not a batch file.

**Approval is separate.** Built-in language servers also need individual executable approval in each project. On first use, including after upgrading, review the path and choose **Deny** or **Allow for this project**. A changed path or symlink target needs fresh approval.

Revoke a grant under **Project approvals** in the same menu. Replacing the contents of a file at the same path does not trigger a check. Only approve trusted tools and projects. An interpreter can run arbitrary code with your privileges.

## Run a program

See [Programs, tests and formatters](https://quackeditor.com/extensions/docs/tools/). Review each command before allowing it in a project. Programs run with your access to the computer.

## Test targets and drafts

[Running tests](https://quackeditor.com/extensions/docs/tools/#test-targets-and-drafts) can offer to save your named drafts first. Choose **Save All and Run**, **Run Saved Files** or **Cancel**. Untitled tabs stay untouched.

## Formatters

[Formatters](https://quackeditor.com/extensions/docs/tools/#formatters) can format a whole draft or a selection. Enable format on save separately for each project and suffix.

## Language servers

See [extension language servers](https://quackeditor.com/extensions/docs/language-servers/) and [Quack's language server settings](servers.md). Install the server and click the language in the status bar to approve it.

## Shortcuts

An extension can [suggest shortcuts](https://quackeditor.com/extensions/docs/commands/#shortcuts). Change them in Settings.

## Accounts

Read [how extensions use accounts](https://quackeditor.com/extensions/docs/accounts/) and [how to manage logins](accounts.md).
