# Browse Git history

Find the commit that changed a line or introduced a file.

## Open the graph

Click the branch name in the status bar to open the **branch panel** below the file tree. Click it again to close the panel. It shows a graph of local branches and remote branches already known to Git. The graph and search results show recent commits across branches first, keeping each parent below its children.

The header counts each commit in the graph once, including rows that load as you scroll. The ring marks the current commit. Ages use short units such as **2h**, **2d** and **3w**. The current commit is also in bold.

Hover over a commit to see the author and local date and time at the top. The subject appears below, followed by the branch labels and full commit ID. Hover over the author, subject or ID to reveal a button that copies the author as `Name <email>`, the subject or the full ID.

Drag across any text, including the timestamp, to copy it on release. Double-click a word to copy it immediately and briefly highlight it. A checkmark confirms the copy, in place of the clock for the date. Long tooltips scroll as you drag past the top or bottom. Press **Esc** to dismiss the tooltip.

## Follow a branch

The commit text sits right beside the graph. As you scroll, it moves to make room for the widest row in view, and all rows stay aligned.

When a path in view runs past the graph's edge, a minimap of all lanes appears below the list. Each bar is a lane in its own color, brighter if it has a path in the rows on screen, and the highlighted area marks the lanes in view. Drag it, swipe sideways or use **Shift+wheel**.

Only the graph moves. The label beside the minimap, such as `1-8/18`, shows the lanes in view and their total, with **+** if later pages could add more. With the graph focused, **←** and **→** pan one column at a time. **↑** and **↓** bring the selected commit's dot into view.

Click a commit message, hash or branch label to **inspect** the commit. **Enter** inspects the selected row. Double-click a commit to keep its tab. Neither changes your branch or files. The commit opens on an [overview](history.md#read-a-whole-commit) of all its changes, in a tab of its own after your open files.

A file you select opens in a second tab beside it. Close that tab to return to the overview. Closing the overview, **Back** or Esc returns to your files. Double-click a file in the list or either tab to keep that one too, so that the next commit opens beside it.

The other tabs stay too when you switch to another tab, in italics, until you open another commit or go **Back**. Kept tabs stay when you go **Back** and until you close them. Selecting one opens its commit again. Reopening the project restores these tabs.

The sidebar shows the full message, author, date and changed files. The up and down arrows above the files open the previous or next one, like Shift+F8 and F8. Click the full hash at the top to copy it. Drag across the message, author or date to copy that text on release, or double-click a word.

Hover over the headline, body or author for a button that copies the headline, the body or the author as `Name <email>`. Right-click a commit and choose **Copy Commit ID** to copy its full hash.

- Use **↑** and **↓** to preview a changed file, then **Enter** to focus its diff. **F7** moves to the next change and **F8** to the next file in this comparison. Add **Shift** to go backwards.
- Both panes are read-only. The left shows the parent and the right shows the selected commit. The first commit has an empty left pane. For a merge, use **Parent 1** above the message to choose another parent.
- Press **Esc** or click **‹ Back** to return to the same graph row or search result.

## Read a whole commit

The overview shows every changed file of a commit or comparison on one page, with three lines around each change. The header of the file you are reading stays at the top.

Press **Ctrl+F** to search the overview, including file names, hunk headings and lines in folded files. This also works in the **Staged** and **Unstaged** overviews. Open a file’s commit diff to search both full versions. Shared lines count once.

Use **Enter** or **F3** for the next match and add **Shift** to go backwards. These views support Find only.

- Click a file's header to open its full comparison, or double-click a line to open the file there. The heading above the files in the sidebar, or the overview's tab, returns to the same place.
- Click the arrow in a header to fold or unfold that file.
- Drag across lines, or Shift+click, to select them. **Ctrl+C** copies them without the `+` and `-` signs.
- **F7** and **Shift+F7** move between changes. The arrows, **Page Up**, **Page Down**, **Home** and **End** scroll.
- Files longer than 3,000 lines are cut short. Open them to see the rest.

## Use the branch panel

The panel starts closed. Quack remembers whether it is open for all projects, across branch switches and restarts. You can also run **Git: Toggle Branch Panel** from the command palette.

Drag the panel's top edge or header to resize it. Double-click either to reset it to half of the sidebar. Where it meets the sidebar's edge, one drag resizes both and a double-click resets both. Each project keeps its own height. Click the gear in the panel's header for the [Git controls](sync.md).

A commit you click opens above the panel in place of the file tree, and the graph stays visible. Press **Esc** to get the tree back. **Tab** moves between the tree and the graph, and **Esc** returns to the editor.

To search history, click the search icon in the panel's header, press **Ctrl+F** with the graph focused or run **Git: Search History**. The graph then fills the sidebar. Click the branch name to return to the panel, or press **Esc** in the list.

In a local project, click the branch name to return to the panel from Git Changes, search results or a file’s commit list. In a [workspace](workspace-git.md), use the folder name beside the branch to select a repository. SSH repositories need [remote tools](offline.md).

## Search history

Click the search icon in the branch panel to open **Search history**. The search covers the current revision and every known local and remote branch, including commits beyond the loaded graph. Matching text in commit subjects and IDs is highlighted.

Select a result to inspect it. Click **X** or press **Esc** to clear the field and return to the graph. With the field empty, click **X** to close the history and return to the previous view.

| Query | Finds |
| --- | --- |
| `sidebar` | Text in a commit subject, message body or author name |
| `author:"Alex Lee"` | Commits by a matching author |
| `a3f19c` | Commit IDs starting with these characters |
| `file:cmd/quack/scroll.go` | Commits touching this path, relative to the repository root |
| `author:alex file:"old folder/file.go" scroll` | A combination of filters and text |

Paths are literal, even when Quack has a subfolder open. You can search either name of a renamed file. To follow the file through earlier names, use **Timeline** on the file itself.

## Right-click in the graph

The menu depends on what you click:

- **A commit** — its message, hash or place in the graph. Check it out, create a branch or tag there, cherry-pick, revert or [edit](rewrite.md#edit-commits-with-an-interactive-rebase) it, or reset your branch to it. The menu also lists the branches and tags at the commit. **Copy Message** copies the full commit message. **Copy as Patch** copies text for `git am` or `git apply`.
- **A local branch.** Check it out, merge it, rebase onto it, rename it or delete it. Choose **Pull origin**, **Pull upstream** or another configured remote to fetch and update that branch. Quack uses the same branch name unless you track a differently named branch on that remote. Your upstream setting stays the same. An inactive branch can only fast-forward, so your checkout and edits stay in place. **Fast-forward to** uses the last fetch instead. **Push** or **Publish** sends the branch without a checkout.
- **A remote branch.** Check it out as a local branch, fetch its remote, **Set as Upstream** of your current branch or delete it on the server. **Pull into** updates a matching inactive local branch.
- **A tag.** Check it out, merge it, push it or delete it.
- **+2** or a similar number lists the branches and tags without room in the row.

An arrow at the right leads to another menu or a question. The menu of a branch or tag leads to its commit. For repositories on GitHub, **Open on GitHub** shows a commit or a remote branch in your browser. A commit has to be pushed first.

## Compare commits or branches

Right-click a commit, branch or tag and choose **Compare with** your current branch. **Show Commits Not in** your branch lists what it is missing. For something your branch already contains, **Show Commits Since** lists what came after it.

To compare any two, right-click the first commit or branch label and choose **Select for Comparison**. The header shows your base. Right-click the target and choose **Compare with Selected**. A commit comparison shows the two snapshots directly.

For two branch labels, **Changes since split** compares the common ancestor with the target branch. Use the menu above the file list to switch to **Compare tips**. This includes changes unique to the base branch too. If Git cannot find a common ancestor, choose **Compare tips**.
