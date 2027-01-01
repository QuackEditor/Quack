/**
 * The API of Quack extensions, versions 1 through 16.
 *
 * Quack never waits for an extension. An extension starts when the user runs
 * one of its commands or opens one of its views, every call returns a promise, and events arrive after
 * the fact. Code that runs for over a second without `await` is stopped.
 */
declare module "quack" {
  /** Why a call failed. Compare `code`, since messages can change. */
  export type ErrorCode =
    /** Any other failure. */
    | "Failed"
    /** The user cancelled the command, or its signal was aborted. */
    | "Cancelled"
    /** quack.json lacks the permission. The message says which one to add. */
    | "PermissionDenied"
    /** The document has changed since the given revision. Read it again. */
    | "StaleDocument"
    /** There is no such file or open document. */
    | "NotFound"
    /** A text, response or edit is over its limit. */
    | "TooLarge"
    | "InvalidArgument"
    /** More than 64 calls are waiting for an answer. */
    | "Busy"
    /** The user went on to something else, so this command can't take the focus. */
    | "UserMoved"
    /** The request got no response. An HTTP error status is not an error. */
    | "Network"
    /** The user hasn't signed in to the account, or the login no longer works. Offer `ctx.signIn`. */
    | "SignedOut"

  export class QuackError extends Error {
    constructor(code: ErrorCode, message: string)
    readonly name: "QuackError"
    readonly code: ErrorCode
  }

  export interface Disposable {
    /** Undoes the registration. Later calls do nothing. */
    dispose(): void
  }

  /** Lines and characters start at 0. Characters count UTF-16 units, like string indexes. */
  export interface Position {
    readonly line: number
    readonly character: number
  }

  /** `end` is not included. An empty range is a caret or a place to insert at. */
  export interface Range {
    readonly start: Position
    readonly end: Position
  }

  /** Options of calls that can take long. */
  export interface CallOptions {
    /** Stops the call with the error "Cancelled". */
    readonly signal?: AbortSignal
  }

  export interface PickItem<T> {
    readonly label: string
    /** Shown in a dimmer color at the right. */
    readonly note?: string
    /** What `pick` returns for this item. It is never shown. */
    readonly value: T
  }

  /** A bounded reply. Narrow the query when truncated is true. */
  export interface Results<T> {
    readonly items: readonly T[]
    readonly truncated: boolean
  }

  export interface SearchHit {
    readonly path: string
    /** Zero-based line, ready for ctx.open(path, { line, character: 0 }). */
    readonly line: number
    readonly excerpt: string
  }

  export interface SearchResults extends Results<SearchHit> {
    /** Number of unloaded or binary named drafts skipped instead of using stale disk matches. */
    readonly skippedDrafts: number
  }

  export interface OpenTab {
    readonly path: string
    readonly active: boolean
    readonly dirty: boolean
    readonly pinned: boolean
    readonly loaded: boolean
  }

  export interface GitChange {
    readonly path: string
    readonly staged: boolean
    readonly unstaged: boolean
    readonly untracked: boolean
  }

  /** A right-click target. The path is relative to the project. */
  export interface CommandTarget {
    readonly kind: "file" | "folder" | "editor" | "selection" | "tab"
    readonly path: string
  }

  export interface SearchOptions {
    readonly includeDrafts?: boolean
    /** API 4. Use Quack's project regular expressions. */
    readonly regex?: boolean
    readonly ignoreCase?: boolean
    readonly wholeWord?: boolean
    /** API 4. Restrict results to this project-relative directory. */
    readonly folder?: string
  }

  /** A bounded patch for tracked project files. Check truncated and skippedDrafts before treating it as complete. */
  export interface GitDiff {
    readonly patch: string
    readonly truncated: boolean
    readonly skippedDrafts: number
  }

  /** API 16. A read-only native changes tab. Reuse an ID to replace its contents.
   * Up to 500 files, 1 MiB of JSON. Paths are labels only. No checkout or disk reads. */
  export interface ExtensionDiff {
    readonly id: string
    readonly title: string
    readonly files: readonly DiffFile[]
  }

  export interface DiffFile {
    readonly path: string
    readonly previousPath?: string
    readonly status?: "added" | "modified" | "removed" | "renamed" | "copied"
    /** Unified hunks starting with @@, without file headers. Up to 3000 rows per file. */
    readonly patch?: string
    readonly info?: string
    /** Zero-based source line. Omit for a file note. Unmatched notes keep their original coordinates. */
    readonly annotations?: readonly { readonly side?: "old" | "new"; readonly line?: number; readonly author?: string; readonly body: string }[]
  }

  export interface DocumentSymbol {
    readonly name: string
    /** Zero-based source line. */
    readonly line: number
  }

  /** A declared command or a project location. Markdown cannot invoke commands. */
  export type PageAction =
    | { readonly label: string; readonly command: string }
    | { readonly label: string; readonly path: string; readonly position?: Position }

  export interface ExtensionPage {
    readonly title: string
    readonly markdown: string
    /**
     * API 4. Keep a read-only preview tab for this project-relative path.
     * One tab per extension and path, at most one new tab per run.
     * When you return to the tab, Quack runs the
     * optional declared refresh command with a "tab" target for that path.
     * Older hosts ignore this option. Tabs last for the current session.
     */
    readonly tab?: { readonly path: string; readonly refresh?: string }
    /** API 4. Up to 20 clickable actions. */
    readonly actions?: readonly PageAction[]
  }

  export interface EditPreview {
    readonly title: string
    readonly edits: readonly TextEdit[]
    /** The source revision, when edits were computed from a document read. */
    readonly revision?: string
  }

  /** API 11. Project-local, named output. Await writes in order. Each write
   * accepts up to 256 KiB of text with ANSI SGR styling. Other terminal
   * controls are ignored. Styles reset between writes. History keeps the latest 10,000 lines, 1 MiB and 16,384 style changes at most.
   * Attach a project location to make the written lines clickable. */
  export interface OutputChannel {
    append(text: string, location?: { path: string; position?: Position }): Promise<void>
    replace(text: string, location?: { path: string; position?: Position }): Promise<void>
    clear(): Promise<void>
    /** Reveal without taking keyboard focus. Fails with UserMoved like showView. */
    show(): Promise<void>
  }

  /**
   * Belongs to one run of a command or view action. Only this object can take
   * the focus. Methods that take focus fail with "UserMoved" when the user
   * moves on. Read-only scans can finish while the user continues editing.
   * File, text, symbol and Git scans share one slot per window and a 10 second timeout.
   * Results are capped at 1,000 items or 512 KiB of paths and excerpts.
   */
  export interface CommandContext {
    /** API 11. Up to 8 channels per extension and 16 per project. Names are 1 to 40 characters. */
    output(name: string): OutputChannel
    /** API 7. Open, reveal or move a registered WebView. The page starts asynchronously.
     * API 10. "existing" preserves placement, preferring a free sidebar for a new view. */
    showWebView(id: string, options?: { readonly location?: "right" | "tab" | "existing" }): Promise<WebView>

    /** API 4. Available only for a menu invocation. */
    readonly target: CommandTarget | undefined

    /** API 4. Choose multiple items from up to 1,000 rows. Done returns values in input order. Escape cancels. */
    pickMany<T>(items: Iterable<PickItem<T>>, options?: { readonly title?: string }): Promise<T[] | undefined>

    /** API 4. A command in the focused window can write up to 1 MiB. Needs clipboard write. */
    copyText(text: string): Promise<void>

    /** API 4. Read up to 1 MiB of selected text, main selection first, even in a large file. Needs document read. */
    readSelections(): Promise<string[]>

    /** API 4. One replacement per selection, main first, as one undo step. Needs document edit. */
    replaceSelections(texts: readonly string[]): Promise<void>

    /** API 4. Resolves when the comparison opens. Only Apply changes the draft, in one undo step. Needs document edit. */
    previewEdits(preview: EditPreview): Promise<void>

    /** API 4. Get the current draft's native outline without starting a server. Needs document read. */
    symbols(): Promise<Results<DocumentSymbol>>

    /** API 4. Snapshot the Problems panel without running checks. Needs project and document read. */
    diagnostics(): Promise<Results<Problem>>

    /** API 4. Compare disk against the index, or the index against HEAD with staged. Needs Git and project read. Drafts require document read and cannot be combined with staged. */
    gitDiff(options?: { readonly staged?: boolean; readonly includeDrafts?: boolean; readonly path?: string }): Promise<GitDiff>

    /** Aborted when the user cancels the command, and once it has finished. */
    readonly signal: AbortSignal

    /**
     * Shows a list that the user can filter. At most 1,000 items.
     * @returns the value of the chosen item, or undefined if the user closed the list
     * @example
     * const n = await ctx.pick([{ label: "One", value: 1 }, { label: "Two", value: 2 }])
     */
    pick<T>(items: Iterable<PickItem<T>>, options?: { readonly title?: string }): Promise<T | undefined>

    /**
     * Asks for one line of text.
     * @returns the text, or undefined if the user closed the field
     */
    prompt(options: { readonly title: string; readonly value?: string }): Promise<string | undefined>

    /** API 3. Match paths as in Quick Open. Needs project read. Omit the query for all paths up to the limit. */
    findFiles(query?: string): Promise<Results<string>>

    /**
     * API 3. Find a single-line query up to 4,096 bytes. Defaults to a case-sensitive literal. Needs project read.
     * Searches disk unless includeDrafts is true, which also needs document read.
     * API 4 adds regex, ignoreCase, wholeWord and folder.
     * Loaded text drafts replace saved matches. Unloaded drafts are skipped and counted.
     * Returns at most 1,000 hits. One scan per window, cancelled with the command.
     */
    searchText(query: string, options?: SearchOptions): Promise<SearchResults>

    /** API 3. List changed project paths on disk and in the index. Needs Git and project read. */
    gitChanges(): Promise<Results<GitChange>>

    /** API 3. Named file tabs in order, without loading them. Needs document read. */
    listTabs(): Promise<Results<OpenTab>>

    /** API 3. Open one unsaved, editable tab per run with literal text up to 1 MiB. Needs document edit. */
    newDraft(text: string): Promise<void>

    /** API 3. Expand a template at one caret or selection. Up to 64 KiB and 1,000 fields. Needs document edit. */
    insertSnippet(template: string): Promise<void>

    /**
     * Opens a file of the project in a tab. API 13 accepts { symbol: "TestCart" }
     * to jump to the first exact declaration in the current draft, like Quick Open.
     * @param path relative to the project, with forward slashes
     */
    open(path: string, position?: Position | { readonly symbol: string }): Promise<void>

    /**
     * Shows a read-only page. Without tab it covers the editor until the user
     * closes it or opens another file or page. At most 256 KiB of
     * Markdown. Images show their alternative text, and HTML is left out.
     * API 4 adds native action buttons for declared commands and project locations.
     * @example
     * await ctx.showPage({ title: "Issue 12", markdown: `# ${issue.title}\n\n${issue.body}` })
     */
    showPage(page: ExtensionPage): Promise<void>
    /** API 16. Open a native, read-only diff with optional line comments. */
    showDiff(diff: ExtensionDiff): Promise<void>

    /** Opens a view of this extension in the sidebar. */
    showView(id: string): Promise<void>

    /** Opens an https link in the browser. */
    openExternal(url: string): Promise<void>

    /**
     * Lets the user choose a login for this project. Quack asks for it, checks
     * whose it is and keeps the token, which the extension never sees.
     * API 8: for an apiKey account, set or replace the shared key using
     * Quack's masked prompt. Each project must approve use separately.
     * @param account from `"accounts"` in permissions
     * @param options.server suggested when quack.json names no server. The user can change it.
     * @returns the login, or undefined if the user gave up
     * @throws QuackError "SignedOut" if the login doesn't work
     */
    signIn(account: string, options?: { readonly server?: string }): Promise<Login | undefined>

    /**
     * Changes something on a server with the user's account. Quack shows the
     * account, the address, the body and your summary, and sends it only if the
     * user agrees. Needs `"write": true` in the account. Redirects are not followed.
     * @returns undefined if the user declined
     * @throws QuackError "SignedOut"
     * @example
     * const res = await ctx.send("https://api.example.com/items", {
     *   account: "example", summary: "Add an item", body: JSON.stringify({ title }),
     *   headers: { "Content-Type": "application/json" },
     * })
     * if (res && !res.ok) throw new Error(`The server answered ${res.status}`)
     */
    send(url: string, options: SendOptions): Promise<Response | undefined>

    /**
     * Fetches `ref` into the local branch `branch` and switches to it. Quack
     * asks what to do with drafts. An existing branch only moves forward.
     * Needs `"git": "checkout"`. Resolves once the fetch is done.
     * @throws QuackError "Failed" if the branch has other commits or is the current one, or "Busy"
     * @example
     * await ctx.checkout({ remote: "origin", ref: "refs/pull/42/head", branch: "pr/42" })
     */
    checkout(options: { readonly remote: string; readonly ref: string; readonly branch: string }): Promise<void>

    /**
     * Selects text in the current document, scrolls to it and moves the focus
     * there. Of several selections, the first is the main one. An empty range
     * is a caret. Needs `"documents": "read"`. At most 1,000 selections in a
     * document of up to 1 MiB, without overlaps.
     * @throws QuackError "NotFound" without a document, or "InvalidArgument"
     * @example
     * const doc = await documents.active()
     * if (doc) await ctx.select({ start: { line: doc.selection.start.line, character: 0 }, end: doc.selection.end })
     */
    select(selection: Range | readonly Range[]): Promise<void>

    /**
     * Runs one of Quack's own commands, as the command palette would. List it
     * in `"commands"` in permissions. Resolves once it has started: a save can
     * still be running, and after a command that opens a field, such as
     * "find", the other methods of `ctx` fail with "UserMoved".
     * @throws QuackError "PermissionDenied", or "Failed" if it isn't available here
     * @example
     * await ctx.run("save")
     */
    run(command: QuackCommand): Promise<void>

    /**
     * API 2. With permissions.targets, offer to save named drafts before running.
     * Wait for outstanding writes. Throws Cancelled on dismissal or Failed on
     * save failure. Pass true to clear the saved choice for this project.
     */
    prepareRun(reset?: boolean): Promise<"clean" | "saved" | "disk" | "reset">

    /** API 2. Apply a declared formatter or toggle format on save for this file type. */
    format(action: "document" | "selection" | "toggleOnSave"): Promise<void>

    /**
     * Runs a program in the project's folder and waits until it ends. Declare
     * it under `"programs"` in permissions, where the user approves the exact
     * command, or under `"customPrograms"`, for which the user types one. You
     * can also declare a command under targets (API 2). For those commands
     * supply a project path and, when declared, literal names. Quack inserts
     * the path and builds an anchored filter.
     *
     * API 15. To pass an argument array, declare the executable name in
     * `permissions.executables`. Even an empty array requires separate project
     * approval. Quack runs the selected file directly without a shell.
     * Example: `await ctx.exec("java", ["-version"])`.
     *
     * It waits for saves in progress first. The user can go on typing or switch
     * tabs, and it doesn't fail with "UserMoved". Running
     * the same program again stops the earlier one, whose call fails with
     * "Cancelled". It also stops with `ctx.signal`, when the command ends, and
     * after 10 minutes. At most 4 run at once.
     * @throws QuackError "PermissionDenied", "NotFound" if it isn't installed,
     * "Cancelled", "Busy", or "Failed" if a save failed or it took too long. A
     * program that reports errors doesn't throw, so check `code`.
     * @example
     * // "programs": { "check": ["npx", "--no-install", "tsc", "--noEmit", "--pretty", "false"] }
     * const { code, output } = await ctx.exec("check")
     */
    exec(program: string, target?: ProgramTarget | readonly string[], options?: {
      /** API 11. Append captured output, including any ANSI styling, to this
       * channel on completion. The returned output stays plain. */
      output?: string
      /** API 11. Receive plain output in order, batched at line boundaries.
       * The last line may lack a newline. Quack awaits each callback before
       * delivering more. Lines over 256 KiB may be skipped (truncated=true).
       * The returned output is empty. Cannot be combined with output. */
      onLines?: (text: string) => void | Promise<void>
    }): Promise<ExecResult>

    /**
     * Shows Quack's review of what a push would send. Only the user can push.
     * Needs `"git": "checkout"`. Resolves at once, so end the command after it.
     */
    reviewPush(): Promise<void>
  }

  export interface ProgramTarget {
    /** A project file or directory, relative to the root. Use "." for the root. */
    readonly path: string
    /** Literal alternatives for {names} or successive path elements for {segments}. */
    readonly names?: readonly string[]
  }

  export interface ExecResult {
    /** 0 usually means success. -1 if a signal ended the program. */
    readonly code: number
    /** What it printed to stdout and stderr, in order, with \n line ends and without colors. */
    readonly output: string
    /** Whether the output was over 1 MiB. Only its start is here. */
    readonly truncated: boolean
  }

  export interface Problem {
    /** Relative to the project, or absolute. A file outside of the project is listed but can't be opened. */
    readonly path: string
    /** Counts from 0, while most compilers count from 1. */
    readonly position: Position
    /** "error" by default. */
    readonly severity?: "error" | "warning"
    /** At most 1,000 characters. */
    readonly message: string
    /** Such as "TS2322". */
    readonly code?: string
  }

  /** The commands that `ctx.run` accepts. */
  export type QuackCommand =
    | "addCursorAbove" | "addCursorBelow" | "deleteLine" | "duplicateLineDown" | "duplicateLineUp" | "expandSelection"
    | "find" | "findInProject" | "findNext" | "findPrevious" | "goBack" | "goForward" | "goToLastEdit" | "goToLine"
    | "goToMatchingBracket" | "goToSymbol" | "indentWithSpaces" | "indentWithTabs" | "insertLineAbove"
    | "insertLineBelow" | "joinLines" | "lastTab" | "lowercase" | "moveLineDown" | "moveLineUp" | "newTab"
    | "nextChangedFile" | "nextGitChange" | "nextTab" | "previousChangedFile" | "previousGitChange" | "previousTab"
    | "quickOpen" | "redo" | "reopenTab" | "replace" | "revealFile" | "save" | "saveAll" | "selectAll"
    | "selectAllOccurrences" | "selectBrackets" | "selectLine" | "selectNextOccurrence" | "shrinkSelection"
    | "sortLinesAscending" | "sortLinesDescending" | "splitSelection" | "switchTest" | "toggleBranchPanel"
    | "toggleComment" | "toggleFileBlame" | "toggleGitView" | "toggleLineBlame" | "toggleProblems" | "toggleWordWrap"
    | "trimWhitespace" | "undo" | "uppercase"

  export interface CommandHandler {
    run(ctx: CommandContext): Promise<void> | void
  }

  export namespace commands {
    /**
     * Sets the code of a command. Call it in `activate`, once for each command
     * in quack.json, which also holds the title.
     * @throws QuackError "InvalidArgument" if quack.json doesn't declare the command
     * @example
     * export function activate(): void {
     *   commands.register("hello", { run: () => ui.notify("Hello") })
     * }
     */
    function register(id: string, handler: CommandHandler): Disposable
  }

  export type Icon =
    | "flask" | "play" | "file-play" | "cursor" | "refresh" | "trash" | "output"
    | "branch" | "check" | "clock" | "close" | "commit" | "dot" | "download" | "file" | "folder" | "info"
    | "merge" | "pencil" | "plus" | "search" | "tag" | "upload" | "warning"

  export type Color = "blue" | "dim" | "green" | "purple" | "red" | "yellow"

  export interface ViewItem {
    /** Identifies the item in the whole view, also after a refresh. 1 to 200 characters. */
    readonly id: string
    /** One line. */
    readonly label: string
    /** Shown in a dimmer color at the right. Keep it short. */
    readonly note?: string
    readonly icon?: Icon
    /** Of the icon. "dim" by default. */
    readonly color?: Color
    /** Whether the item has children. Quack asks `items` for them once the user expands it. */
    readonly expandable?: boolean
    /** API 13. On expandable items, click the label or press Enter to open. The arrow still toggles children. */
    readonly openOnClick?: boolean
    /** API 11. Suggest opening this branch. Quack follows one suggestion per list and respects manual collapse. */
    readonly expanded?: boolean
    /** Entries of the context menu. `action` runs them. At most 20. */
    readonly menu?: readonly { readonly id: string; readonly label: string }[]
  }

  /**
   * API 9, Linux. Export a synchronous handle function from the .ts entry in
   * permissions.backgroundProcesses. It runs in a separate runtime with no
   * editor or storage APIs. Each message is JSON, up to 1 MiB. Return true
   * while work should continue with no view. Return false to exit when idle.
   * Attach and detach occur on each connection. A new editor can reconnect
   * to the same project, extension, grant and program after a restart.
   */
  export type BackgroundHandler = (
    event: { type: "attach" | "detach" } | { type: "input" | "output", message: Json },
    port: {
      /** Write a line to the declared program. */
      send(message: Json): void
      /** Post a line to the connected WebProcess handler, if present. */
      post(message: Json): void
      /** API 10. Update declared process counters. For persistent items pass a
       * map of opaque keys to revisions. Returns false if saving failed. */
      setStatus(counts: Readonly<Record<string, number | Readonly<Record<string, string>>>>): boolean
      /** API 10. Last saved keys and revisions for this process and project. */
      savedStatus(id: string): Readonly<Record<string, string>> | null
    }
  ) => boolean

  /** API 7. One approved JSON lines connection per live WebView. */
  export interface WebProcess {
    /** Approved local workspace directories, working directory first. Empty outside workspaces. */
    readonly workspaceFolders?: readonly string[]
    /** Await sends to preserve order. One JSON value per line, up to 1 MiB. */
    send(message: Json): Promise<void>
    stop(): Promise<void>
  }

  export interface WebView {
    /** API 10. True when displayed, independently of keyboard focus. */
    readonly visible: boolean
    onVisibilityChange(handler: (visible: boolean) => void): Disposable
    /** API 16. Update this tab and sidebar heading without reopening the view.
     * Quack displays a single line of up to 160 characters. Pass "" to restore the manifest title. */
    setTitle(title: string): Promise<void>
    /** Send up to 256 KiB of JSON after onOpen. */
    postMessage(message: Json): Promise<void>
    /** Moving the view leaves it, its page and its process alive. */
    onDispose(handler: () => void): Disposable
    /** Runs the approved command until stopped or closed. API 9 background processes can reattach. */
    startProcess(id: string, handler: {
      onMessage(message: Json): void | Promise<void>
      onExit?(reason: string): void | Promise<void>
    }): Promise<WebProcess>
  }

  export interface WebViewProvider {
    /** Also called after a renderer recovery. Restore state without restarting the process. */
    onOpen?(ctx: CommandContext, view: WebView): void | Promise<void>
    onMessage(ctx: CommandContext, view: WebView, message: Json): void | Promise<void>
  }

  export namespace webviews {
    /** API 7. Register a webviews entry during activate. Package its assets inline in the HTML. */
    function register(id: string, provider: WebViewProvider): Disposable
  }

  export interface ViewButton {
    readonly command: string
    readonly icon: Icon
    readonly tooltip?: string
    readonly disabled?: boolean
  }

  export interface ViewProvider {
    /** API 11. Up to 12 declared commands. Called with the root items on refresh. */
    buttons?(): readonly ViewButton[]
    /**
     * Returns the rows below `parent`, or the top rows without one. At most
     * 1,000. Quack calls it when the user opens the view or expands an item,
     * and after a refresh. It shows the old rows until the new ones arrive.
     */
    items(ctx: { readonly signal: AbortSignal }, parent?: string): Promise<readonly ViewItem[]> | readonly ViewItem[]
    /** Called when the user opens an item that isn't expandable. A newer one cancels it. */
    open?(ctx: CommandContext, item: string): Promise<void> | void
    /** Called with the id of the chosen entry of an item's menu. */
    action?(ctx: CommandContext, item: string, action: string): Promise<void> | void
  }

  /** Lists in the sidebar. The user opens them from the command palette. */
  export namespace views {
    /**
     * Sets the code of a view. Call it in `activate`, once for each view in
     * quack.json, which also holds the title.
     * @throws QuackError "InvalidArgument" if quack.json doesn't declare the view
     * @example
     * let count = 50
     * views.register("issues", {
     *   async items({ signal }) {
     *     const issues = await load(count, signal)
     *     const rows: ViewItem[] = issues.map(v => ({ id: `issue-${v.id}`, label: v.title, icon: "dot", color: "green" }))
     *     return issues.length < count ? rows : [...rows, { id: "more", label: "Load more" }]
     *   },
     *   async open(ctx, item) {
     *     if (item === "more") { count += 50; return views.refresh("issues") }
     *     await ctx.showPage(await describe(item, ctx.signal))
     *   },
     * })
     */
    function register(id: string, provider: ViewProvider): Disposable

    /** Asks for the rows again if the view is open. Selected and expanded items stay. At most 4 times a second. */
    function refresh(id: string): Promise<void>
  }

  /** A suggestion for the original draft. Newlines are allowed in either form. */
  export interface InlineHint {
    readonly text: string
    /** Omit to insert at the caret. A replacement must touch or contain the caret. */
    readonly range?: Range
  }

  export interface InlineHintLines {
    /** Text on either side of the cursor, preserving the original line endings. */
    readonly prefix: string
    readonly suffix: string
    /** Surrounding lines in document order without line endings or the cursor line. */
    readonly beforeLines: readonly string[]
    readonly afterLines: readonly string[]
    readonly beforeCursor: string
    readonly afterCursor: string
    /** The requested window exceeded the byte limit. */
    readonly truncated: boolean
  }

  export interface InlineHintContext {
    /** One indentation level for this draft, a tab or spaces. Older hosts may omit it. */
    readonly indentUnit?: string
    /** API 8. Opaque identity for this open draft, stable across revisions in this window. */
    readonly draftId: string
    /** Project-relative path, omitted for untitled drafts. */
    readonly path?: string
    readonly language: string
    readonly revision: string
    readonly position: Position
    readonly trigger: "automatic" | "manual"
    /** Pass this to asynchronous work so it stops when the user moves on. */
    readonly signal: AbortSignal
    /**
     * Read from this request's draft. Counts exclude the current line.
     * Each side supports 0 to 500 lines and up to 64 KiB, including the
     * current line fragment. Needs documents read or edit permission.
     */
    readLines(options: { readonly beforeLines: number; readonly afterLines: number }): Promise<InlineHintLines>
  }

  export interface InlineHintProvider {
    /**
     * Return up to 20 suggestions in priority order, or [] to decline.
     * Each text may contain up to 16 KiB and 200 line breaks. Ranges
     * span at most 64 KiB within 500 lines of the cursor. Invalid
     * alternatives are skipped. Pass ctx.signal to http.fetch.
     */
    provide(ctx: InlineHintContext): Promise<readonly InlineHint[]>
  }

  export namespace inlineHints {
    /**
     * Declare "inlineHints": true in quack.json (API 6). Only the provider
     * chosen for this project runs. Tab applies a suggestion and cycles
     * through alternatives. Escape dismisses it. Quack applies the edit.
     * @example
     * inlineHints.register({
     *   async provide(ctx) {
     *     if (ctx.language !== "go") return []
     *     const { beforeCursor } = await ctx.readLines({ beforeLines: 0, afterLines: 0 })
     *     return beforeCursor.endsWith("if err != nil {") ? [{ text: "\n\treturn err\n}" }] : []
     *   },
     * })
     */
    function register(provider: InlineHintProvider): Disposable
  }

  export interface ActiveDocument {
    /** Relative to the project, with forward slashes. */
    readonly path: string
    readonly revision: string
    /** The main selection. */
    readonly selection: Range
    /** All selections, with the main one first. At most 1,000. */
    readonly selections: readonly Range[]
  }

  export interface DocumentText {
    /** Lines end in "\n", or "\r\n" if the file has those. */
    readonly text: string
    /** Pass it to `edit`. */
    readonly revision: string
  }

  export interface TextEdit {
    readonly range: Range
    readonly text: string
  }

  /** Open documents, including unsaved changes. Needs `"documents": "read"` in permissions. */
  export namespace documents {
    /** The document in the current tab, or null, for example in a comparison or a binary file. */
    function active(): Promise<ActiveDocument | null>

    /**
     * Reads an open document of at most 1 MiB.
     * @throws QuackError "NotFound" if it isn't open, or "TooLarge"
     */
    function read(path: string, options?: CallOptions): Promise<DocumentText>

    /**
     * Changes the document in the current tab as one undo step, without saving
     * it. Needs `"documents": "edit"`. All ranges refer to the text of
     * `revision` and must not overlap. At most 1,000 edits and 1 MiB of text.
     * @returns the new revision
     * @throws QuackError "StaleDocument" if the user has typed since. Read the
     * document again and compute new edits, or give up.
     * @example
     * const doc = await documents.active()
     * if (doc) {
     *   const { text, revision } = await documents.read(doc.path)
     *   const start = { line: 0, character: 0 }
     *   if (!text.startsWith("//")) await documents.edit(doc.path, revision, [{ range: { start, end: start }, text: "// Title\n" }])
     * }
     */
    function edit(path: string, revision: string, edits: readonly TextEdit[]): Promise<{ readonly revision: string }>

    /**
     * Called after the user pauses typing. Several changes arrive as one event,
     * and a busy extension can miss some.
     */
    function onDidChange(f: (event: { readonly path: string }) => void | Promise<void>): Disposable
    /** Called after a file was saved. It can't change or delay the save. */
    function onDidSave(f: (event: { readonly path: string }) => void | Promise<void>): Disposable
    /** Called after another document came into view. */
    function onDidActivate(f: (event: { readonly path: string }) => void | Promise<void>): Disposable
  }

  export namespace project {
    /** The name of the project's folder. */
    const name: string

    /**
     * Reads a UTF-8 file of at most 1 MiB from disk, without unsaved changes.
     * Needs `"project": "read"`.
     * @param path relative to the project, with forward slashes
     * @throws QuackError "NotFound", "TooLarge" or "InvalidArgument"
     */
    function readFile(path: string, options?: CallOptions): Promise<string>
  }

  export interface Login {
    /** For an API key, the service title from the manifest. */
    readonly name: string
    /** True when a shared API key could only be kept in the current host process. */
    readonly sessionOnly?: boolean
    /** With the port, if it isn't 443. */
    readonly server: string
  }

  /**
   * Project logins and shared API keys. Declare each service in permissions.accounts.
   * For API 8 keys use { title: "Example", server: "api.example.com",
   * apiKey: { post: ["/complete"] } }. Each project approves automatic use
   * separately. Extensions never see a token.
   */
  export namespace accounts {
    /** The chosen login, or null. It isn't checked before the first request. */
    function current(account: string): Promise<Login | null>
    /** Forgets the project login. For API 8 apiKey accounts, removes the shared key across all projects. */
    function signOut(account: string): Promise<void>
  }

  export interface GitRemote {
    readonly name: string
    /** In lowercase. For SSH this can be an alias from the user's SSH settings. */
    readonly server: string
    /** Without slashes around it and without ".git", such as "owner/name". */
    readonly path: string
  }

  export interface GitStatus {
    /** Empty if no branch is checked out. */
    readonly branch: string
    /** The full commit ID, or empty before the first commit. */
    readonly head: string
    /** The first line of the last commit message. */
    readonly subject: string
    /** Where the branch was pushed to, as of the last fetch or push, or null. */
    readonly pushed: { readonly remote: string; readonly branch: string; /** Whether nothing is left to push or pull. */ readonly upToDate: boolean } | null
    readonly remotes: readonly GitRemote[]
  }

  export namespace git {
    /**
     * Needs `"git": "read"`.
     * @throws QuackError "NotFound" if the project has no repository
     */
    function status(options?: CallOptions): Promise<GitStatus>
  }

  export interface SendOptions {
    /** From `"accounts"` in permissions. */
    readonly account: string
    /** "POST" by default. */
    readonly method?: "POST" | "PUT" | "PATCH" | "DELETE"
    /** Accept, Accept-Language, Content-Type, If-None-Match, If-Modified-Since, User-Agent and names that end in -Version. */
    readonly headers?: Readonly<Record<string, string>>
    /** At most 1 MiB. */
    readonly body?: string
    /** Tells the user what this does, in one line. */
    readonly summary: string
  }

  export interface FetchOptions extends CallOptions {
    /**
     * Adds the user's login for this account. The URL must be on its server,
     * the method GET or HEAD, and the headers those that `ctx.send` allows.
     * API 8: accounts declared with apiKey instead allow only POST to
     * exact paths listed in apiKey.post. The host attaches a bearer key.
     * Redirects are not followed. Use `ctx.send` to change something.
     */
    readonly account?: string
    /** "GET" by default. */
    readonly method?: "GET" | "HEAD" | "POST" | "PUT" | "PATCH" | "DELETE"
    readonly headers?: Readonly<Record<string, string>>
    /** At most 1 MiB. */
    readonly body?: string
  }

  export interface Response {
    readonly status: number
    /** Whether the status is 200 to 299. */
    readonly ok: boolean
    /** After redirects. */
    readonly url: string
    /** Names are in lowercase. */
    readonly headers: Readonly<Record<string, string>>
    text(): Promise<string>
    /** Parses the body. The type is not checked, so validate what matters. */
    json<T = unknown>(): Promise<T>
  }

  export namespace http {
    /**
     * API 16. Fetch a small public PNG, JPEG or WebP as a base64 data URL for
     * an image in a WebView. No login, cookies or custom headers. The URL and
     * redirects must use HTTPS hosts listed in permissions.hosts. Limit of
     * 128 KiB and 1024 pixels per side. In tests, supply the data URL as the
     * body of a GET response with editor.respond.
     */
    function image(url: string, options?: CallOptions): Promise<string>

    /**
     * Sends an https request to a host listed in `"hosts"` in permissions, with
     * a limit of 30 seconds and a 3 MiB response. Redirects can only lead to
     * listed hosts. A request with an account needs no entry in `"hosts"`.
     * @throws QuackError "PermissionDenied", "Network", "TooLarge" or "SignedOut"
     * @example
     * const res = await http.fetch("https://api.example.com/items", { signal: ctx.signal })
     * if (!res.ok) throw new Error(`The server answered ${res.status}`)
     * const items = await res.json<{ name: string }[]>()
     */
    function fetch(url: string, options?: FetchOptions): Promise<Response>
  }

  /** What JSON can hold. */
  export type Json = null | boolean | number | string | readonly Json[] | { readonly [key: string]: Json }

  export interface ProjectStorage {
    get<T extends Json = Json>(key: string): Promise<T | null>
    set(key: string, value: Json): Promise<void>
    remove(key: string): Promise<void>
  }

  /** Values that stay after a restart. Shared across windows unless the user isolates storage for this project. At most 1 MiB. Not for secrets. */
  export namespace storage {
    /** API 3. Separate JSON storage for this project, up to 1 MiB. */
    const project: ProjectStorage
    /** @returns null if there is no value */
    function get<T extends Json = Json>(key: string): Promise<T | null>
    function set(key: string, value: Json): Promise<void>
    function remove(key: string): Promise<void>
  }

  /** API 5. Tint a whole source line (from 0) or a nonempty UTF-16 range. */
  export type Annotation = ({ readonly line: number; readonly range?: never } | { readonly range: Range; readonly line?: never }) & {
    readonly color: Color
    /** Up to 40 characters. The first label on a line appears after the code when there is room. */
    readonly label?: string
  }

  export namespace ui {
    /**
     * API 5. Replace this extension's annotations on one loaded text document.
     * Needs document read. Use the revision from documents.read. A changed
     * document rejects the call with StaleDocument. Editing, closing the file
     * or stopping the host clears the marks. Pass null to clear all your files.
     * Up to 10,000 highlighted lines per call (each range counts once per
     * line it touches), with at most 32 marks per line. A range's label goes
     * on its first line. Marks never change layout, selection or diagnostics.
     * @example
     * const { revision } = await documents.read(path)
     * await ui.setAnnotations({ path, revision, marks: [{ line: 0, color: "green", label: "1 hit" }] })
     */
    function setAnnotations(batch: { readonly path: string; readonly revision: string; readonly marks: readonly Annotation[] } | null): Promise<void>

    /** Shows a short message for four seconds, without taking the focus. */
    function notify(text: string, level?: "info" | "warning"): Promise<void>

    /** API 12. Request a short built-in chime. Defaults to "completion".
     * Resolves when the editor handles the request. Unavailable audio and
     * repeat requests within one second are silently skipped. */
    function playSound(name?: "completion" | "notification" | "warning"): Promise<void>

    /**
     * Shows a label in the status bar while the extension runs, or removes it
     * with null. An extension has one label, and it is hidden in a narrow window.
     * @example
     * await ui.setStatus({ text: "3 reviews", command: "reviews" })
     */
    function setStatus(status: { /** At most 40 characters. */ readonly text: string; /** Runs on a click. */ readonly command?: string } | null): Promise<void>
    /** API 10. Replace the extension's foreground statusBar counts. Zero hides an item. */
    function setStatusCounts(counts: Readonly<Record<string, number>>): Promise<void>

    /**
     * Shows problems in the Problems panel, where the user can click one to go
     * there. Each call replaces the whole list of this extension, and an empty
     * one clears it. It leaves the problems of language servers alone, and
     * keeps the first 2,000. Works while the user goes on typing. The panel
     * opens by itself only while a command of this extension runs.
     * @example
     * await ui.setProblems([{ path: "src/a.ts", position: { line: 2, character: 4 }, message: "Missing name" }])
     */
    function setProblems(problems: Iterable<Problem>): Promise<void>
  }
}

/** Only in *.test.ts, run by `quack-ext test`. */
declare module "quack/test" {
  import type { InlineHint, Annotation, CommandTarget, DocumentSymbol, EditPreview, ExtensionPage, ExtensionDiff, GitDiff, GitChange, ProgramTarget, ExecResult, GitStatus, Json, Login, Position, Problem, QuackCommand, Range, ViewItem } from "quack"

  /** Adds a test. Each one gets a new extension and an empty fake editor. */
  export function test(name: string, run: () => void | Promise<void>): void

  /** Runs a command like the user would, and fails if the command fails. */
  export function run(command: string, target?: CommandTarget): Promise<void>

  /** Ask the provider at the active fake document's main caret. */
  export function provideHints(language: string, trigger?: "automatic" | "manual"): Promise<InlineHint[]>

  /** Asks a view for its rows, like opening it or expanding `parent` would. */
  export function buttons(view: string): Promise<import("quack").ViewButton[]>
  export function items(view: string, parent?: string): Promise<ViewItem[]>
  /** Opens an item of a view, like a click. */
  export function openItem(view: string, item: string): Promise<void>
  /** Runs an entry of the menu of an item. */
  export function runAction(view: string, item: string, action: string): Promise<void>

  export const assert: {
    ok(value: unknown, message?: string): asserts value
    /** Compares objects and arrays by their content. */
    equal<T>(got: T, want: T): void
    /** Expects an error, with this `code` if given. */
    rejects(f: () => Promise<unknown>, code?: string): Promise<void>
  }

  export interface FakeResponse {
    /** 200 by default. */
    readonly status?: number
    readonly headers?: Readonly<Record<string, string>>
    /** Anything but a string is sent as JSON. */
    readonly body?: Json
  }

  /** A test page and its simulated JSON lines program. No browser or child is started. */
  export interface FakeWebView {
    /** Last title requested, or undefined before setTitle. */
    readonly title: string | undefined
    setVisible(visible: boolean): void
    readonly location: "right" | "tab"
    readonly messages: readonly Json[]
    readonly program: string | undefined
    readonly input: readonly Json[]
    postMessage(message: Json): Promise<void>
    output(message: Json): Promise<void>
    close(): void
  }

  export const editor: {
    webView(id: string): FakeWebView | undefined
    /** Opens a document or replaces its text, like typing would. It becomes the current tab by default. */
    setDocument(path: string, text: string, options?: { readonly selection?: Range; readonly selections?: readonly Range[]; readonly active?: boolean }): void
    /** The text of an open document. */
    text(path: string): string
    /** The selections of an open document, with the main one first. */
    selections(path: string): readonly Range[]
    /** Sets what `ctx.exec` returns for a program, with code 0 and no output by default. Undefined closes the field in which the user types the command. */
    setProgram(name: string, result: Partial<ExecResult> | undefined): void
    /** The programs that `ctx.exec` was asked to run, in order. */
    readonly executed: readonly string[]
    readonly targets: readonly (ProgramTarget | undefined)[]
    /** Argument arrays passed to exec, or undefined for a fixed command. */
    readonly argv: readonly (readonly string[] | undefined)[]
    readonly formats: readonly string[]
    /** This extension's current annotations on a document. */
    annotations(path: string): readonly Annotation[]
    /** What `ui.setProblems` set last. */
    readonly problems: readonly Problem[]
    /** What `ctx.run` ran, in order. The fake editor only records it. */
    readonly ran: readonly QuackCommand[]
    /** Adds a file for `project.readFile`. */
    setFile(path: string, text: string): void
    /** Sets the response to a request, in place of an earlier one. A request without one fails the test. */
    respond(method: string, url: string, response: FakeResponse): void
    /** Answers the next `pick` with the label of an item, or the next `prompt` with a text. The answer to `signIn` is the account name, and to `send` it is "send". Undefined closes any of them. */
    answer(value: string | readonly string[] | undefined): void
    /** Sends an event to the listeners. */
    emit(name: "change" | "save" | "activate", event: { readonly path: string }): Promise<void>
    /** Sets what `git.status` returns. */
    /** Sets the paths that ctx.gitChanges returns. */
    setGitChanges(changes: readonly GitChange[]): void
    /** Literal text passed to ctx.newDraft. */
    readonly drafts: readonly string[]
    setGit(status: GitStatus): void
    /** Signs in without asking. */
    signIn(account: string, login: Login): void
    /** What `ctx.openExternal` opened. */
    readonly links: readonly string[]
    readonly checkouts: readonly { readonly remote: string; readonly ref: string; readonly branch: string }[]
    /** How often `ctx.reviewPush` was called. */
    readonly pushReviews: number
    readonly requests: readonly { readonly account: string; readonly url: string; readonly method: string; readonly headers: Readonly<Record<string, string>>; readonly body: string }[]
    readonly notices: readonly { readonly text: string; readonly level: "info" | "warning" }[]
    /** Requested cues in order. Tests never open an audio device. */
    readonly sounds: readonly ("completion" | "notification" | "warning")[]
    readonly opened: readonly { readonly path: string; readonly position?: Position | { readonly symbol: string } }[]
    output(name: string): string
    readonly shownOutput?: string
    readonly pages: readonly ExtensionPage[]
    readonly diffs: readonly ExtensionDiff[]
    readonly copied: readonly string[]
    readonly previews: readonly EditPreview[]
    setDiagnostics(items: readonly Problem[]): void
    setSymbols(items: readonly DocumentSymbol[]): void
    setGitDiff(result: GitDiff): void
    /** The views that were refreshed, in order. */
    readonly refreshed: readonly string[]
    readonly statusCounts: Readonly<Record<string, number>>
    readonly status: { readonly text: string; readonly command?: string } | null
    /** The last view opened with `ctx.showView`. */
    readonly view: string | undefined
  }
}
