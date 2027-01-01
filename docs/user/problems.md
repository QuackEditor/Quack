# Find and fix errors

Jump from a warning to the line that caused it.

Start with a [language server](servers.md) for your project.

## Read the markers

Red squiggles mark errors and amber squiggles mark warnings. Quack shows a short message after the code where space permits. A `+N` count means there are more problems on that line. Hover over the message to see all of them, or over an underline to see that problem alongside any symbol documentation.

Diagnostics update when you pause typing, even before you save.

When the project has problems, the status bar shows how many beside the line and column, in red if there are errors and in amber if there are only warnings. Click the count to open the **Problems panel** below the editor, or run **Toggle Problems Panel** from the command palette.

It groups problems by file, starting with files that have errors. Click a problem to jump to it or a file name to fold its list. Drag the panel's top edge or header to resize it, or double-click either to restore the default height.

The panel closes when the last problem is fixed. Quack remembers the height and whether the panel is open for each project.

Hover over a problem or file row and click its copy button to copy one diagnostic or all diagnostics for that file. The copy button in the panel header copies the entire list.

## Output and file badges

When an extension produces output, **Output** appears beside **Problems**. Run **Toggle Output Panel** to reopen it. The channel menu switches between reports and logs. Click an underlined source location to open it, drag across text to copy a selection or use the copy button for the whole channel.

Scroll up to pause following new lines. Scroll to the bottom to resume.

The file tree marks files with diagnostics and shows problems inside collapsed folders. Look for a squiggle under the file name on its tab. The minimap shows Git changes on the left and problems on the right.

## Choose which files to check

Choose **Settings → Preferences → Code assistance → Check for problems** to control which files appear in Problems. **Opened files** is the default. Quack sends the active file first, then the other tabs handled by the same server, including unsaved edits.

**Whole project** also checks closed files in the background. Servers that push their own reports control their timing and how much of the workspace they cover. Problems published directly by extensions are independent of this setting.

For TypeScript and JavaScript, **Whole project** uses the compiler's file list. Quack starts at the project's `tsconfig.json` or `jsconfig.json` and follows project references. If the folder has no root config, Quack uses the top-level configs in its subfolders.

The compiler resolves `extends`, `files`, `include`, `exclude` and imports. An excluded file can still be part of the program through an import. Open tabs are always checked. With no config, only open tabs are checked. For older versions using `typescript-language-server`, install `typescript` in the project for closed-file checks.

When you approve `typescript-language-server`, you also allow **Whole project** checks to load `node_modules/typescript/lib/typescript.js` from that project. Quack asks again for older bridge approvals. If the project has no compiler there, Quack looks for TypeScript alongside the server.

Quack looks for files that changed on disk when its window regains focus or the Git status changes, then asks the server again.

## Apply a suggested fix

For **Quick Fix and Code Actions**, place the cursor on a diagnostic or select code. Pick an action and review the affected files before applying it to drafts. Quack offers text edits inside the project and skips actions that require server commands or file operations.
