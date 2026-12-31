// Uses all of the public API, to check the types, the runtime and the fake
// editor against each other. It is not an example. Those are in
// https://github.com/QuackEditor/quack-ext-template.
import { accounts, commands, documents, git, http, inlineHints, project, QuackError, storage, ui, views, webviews, type CommandContext, type Range, type ViewItem } from "quack"

const line = (n: number, from: number, to: number): Range => ({ start: { line: n, character: from }, end: { line: n, character: to } })

async function useEditor(ctx: CommandContext): Promise<void> {
  const doc = await documents.active()
  if (!doc) throw new QuackError("NotFound", "Open a file")
  const { text, revision } = await documents.read(doc.path, { signal: ctx.signal })
  const edited = await documents.edit(doc.path, revision, [{ range: line(0, 0, 0), text: `${project.name} ${text.length} ${doc.selections.length} ` }])
  if (edited.revision === revision) throw new Error("The revision stays")
  await ui.setAnnotations(null)
  await ui.setAnnotations({ path: doc.path, revision: edited.revision, marks: [
    { line: 0, color: "green", label: "1 hit" },
    { range: line(0, 0, 1), color: "red" },
  ] })
  await ctx.select(line(0, 0, 1))
  await ctx.select([line(0, 2, 3), line(0, 0, 1)])
  await ctx.run("save")
  const choice = await ctx.pick([{ label: "One", value: 1, note: "first" }, { label: "Two", value: 2 }], { title: "Pick" })
  const name = await ctx.prompt({ title: "Name", value: "x" })
  await ui.notify(`${choice?.toFixed(1)} ${name?.toUpperCase()}`)
  await ui.playSound("completion")
  await ui.setStatus({ text: "Done", command: "editor" })
  const out = ctx.output("Build")
  await out.clear()
  await out.replace("Result")
  await out.append("!", { path: "a.txt" })
  await out.show()
  await ui.setStatusCounts({ edits: 1 })
  await ctx.showPage({ title: "Page", markdown: await project.readFile("a.md", { signal: ctx.signal }) })
  await ctx.open("b.txt", { line: 1, character: 2 })
  await ctx.showView("list")
  await views.refresh("list")
}

async function runPrograms(ctx: CommandContext): Promise<void> {
  await ctx.prepareRun()
  await ctx.format("document")
  await ctx.exec("one", { path: "a.txt", names: ["test"] })
  await ctx.exec("java", ["-jar", "app.jar"])
  const check = await ctx.exec("check")
  const build = await ctx.exec("build")
  await ui.setProblems([
    { path: "a.c", position: { line: check.code, character: 0 }, message: check.output, code: "E1" },
    { path: "b.c", position: { line: 0, character: 0 }, message: build.output, severity: build.truncated ? "error" : "warning" },
  ])
}

async function useServices(ctx: CommandContext): Promise<void> {
  const login = await accounts.current("example") ?? await ctx.signIn("example", { server: "api.example.com" })
  if (!login) return
  const open = await http.fetch("https://example.com/a", { signal: ctx.signal })
  const image = await http.image("https://example.com/image", { signal: ctx.signal })
  if (!image.startsWith("data:image/png;base64,")) throw Error("Missing image")
  const mine = await http.fetch("https://api.example.com/b", { account: "example" })
  const { n } = await mine.json<{ n: number }>()
  const sent = await ctx.send("https://api.example.com/c", { account: "example", summary: "Add", body: "{}", headers: { "Content-Type": "application/json" } })
  await storage.set("last", { login: login.name, text: await open.text(), n, sent: sent?.status ?? null })
  const last = await storage.get<{ n: number }>("last")
  await storage.remove("last")
  const status = await git.status()
  await ui.notify(`${status.branch} ${status.remotes[0]?.path} ${last?.n} ${await storage.get("last")}`, "warning")
  await ctx.checkout({ remote: "origin", ref: "refs/pull/1/head", branch: "pull-1" })
  await ctx.reviewPush()
  await ctx.openExternal("https://example.com/")
  await accounts.signOut("example")
}

// Each of these is a type error, and tsc fails if one isn't.
async function useWrongly(ctx: CommandContext): Promise<void> {
  const code = async (f: () => Promise<unknown>): Promise<string> => {
    try { await f() } catch (err) { return err instanceof QuackError ? err.code : String(err) }
    return "none"
  }
  const codes = [
    // @ts-expect-error unknown command
    await code(() => ctx.run("quit")),
    await code(() => ctx.exec("other", ["x"])),
    // @ts-expect-error no position
    await code(() => ui.setProblems([{ path: "a", message: "b" }])),
    // @ts-expect-error unknown severity
    await code(() => ui.setProblems([{ path: "a", message: "b", position: { line: 0, character: 0 }, severity: "hint" }])),
    // @ts-expect-error a command, not text
    await code(() => ctx.select("all")),
  ]
  // @ts-expect-error there is no DOM
  codes.push(typeof document)
  // @ts-expect-error there is no Node.js
  codes.push(typeof process)
  await ui.notify(codes.join(" "))
}

export function activate(): void {
  webviews.register("chat", {
    async onOpen(_, view) {
      const process = await view.startProcess("agent", { onMessage: message => view.postMessage(message) })
      await process.send({ init: true })
      view.onDispose(() => { void ui.notify("Disposed") })
    },
    onMessage: (_, view, message) => view.postMessage(message),
  })
  commands.register("chat", { async run(ctx) { await ctx.showWebView("chat") } })
  commands.register("move", { async run(ctx) { await ctx.showWebView("chat", { location: "tab" }) } })
  inlineHints.register({
    async provide(ctx) {
      if (ctx.trigger !== "manual") return []
      const window = await ctx.readLines({ beforeLines: 1, afterLines: 1 })
      ctx.signal.throwIfAborted()
      return [
        { text: window.prefix + "|" + window.suffix },
        { text: [...window.beforeLines, window.beforeCursor, window.afterCursor, ...window.afterLines].join("/"),
          range: { start: ctx.position, end: ctx.position } },
      ]
    },
  })
  commands.register("project", { async run(ctx) {
    const paths = await ctx.findFiles("txt")
    const saved = await ctx.searchText("TODO")
    const drafts = await ctx.searchText("TODO", { includeDrafts: true })
    const tabs = await ctx.listTabs()
    const git = await ctx.gitChanges()
    await storage.set("k", "global")
    await storage.project.set("k", paths.items[0]!)
    const path = await storage.project.get<string>("k")
    await storage.project.remove("k")
    await ctx.insertSnippet("Hello ${1:name}$0")
    await ctx.newDraft([path, saved.items.length, drafts.items[0]?.line, tabs.items[0]?.path, git.items[0]?.staged, await storage.get("k"), await storage.project.get("k"), "$1"].join(":"))
  } })
  commands.register("helpers", { async run(ctx) {
    const choices = await ctx.pickMany([{ label: "A", value: 1 }, { label: "B", value: 2 }])
    if (!choices) return
    const hits = await ctx.searchText("o.e", { regex: true, wholeWord: true, ignoreCase: true, folder: "src", includeDrafts: true })
    const symbols = await ctx.symbols()
    const problems = await ctx.diagnostics()
    const diff = await ctx.gitDiff({ path: ctx.target?.path, includeDrafts: true })
    await ctx.copyText([ctx.target?.kind, choices.join(","), hits.items.length, symbols.items[0]?.name, problems.items[0]?.message, diff.patch].join(":"))
    await ctx.replaceSelections((await ctx.readSelections()).map(v => v.toUpperCase()))
    if (ctx.target) {
      await ctx.previewEdits({ title: "Changes", edits: [{ range: line(0, 0, 1), text: "!" }] })
    } else {
      await ctx.showDiff({ id: "sample", title: "Sample", files: [{ path: "a.txt", patch: "@@ -1 +1 @@\n-old\n+new" }] })
      await ctx.showPage({ title: "Report", markdown: "# Results", actions: [{ label: "Go", command: "editor" }, { label: "Open", path: "a.txt" }] })
    }
  } })
  commands.register("editor", { run: useEditor })
  commands.register("programs", { run: runPrograms })
  commands.register("services", { run: useServices })
  commands.register("wrong", { run: useWrongly })
  views.register("list", {
    buttons: () => [{ command: "editor", icon: "play" }],
    items(_, parent): ViewItem[] {
      return parent === undefined
        ? [{ id: "a", label: "A", icon: "dot", color: "green", note: "1", expandable: true, openOnClick: true }]
        : [{ id: `${parent}/b`, label: "B", menu: [{ id: "tell", label: "Tell" }] }]
    },
    async open(ctx, id) { await ctx.open(id, id === "a" ? { symbol: "TestCart" } : undefined) },
    async action(_, id, action) { await ui.notify(`${action} ${id}`) },
  })
  const seen = (kind: string) => ({ path }: { readonly path: string }) => ui.notify(`${kind} ${path}`)
  documents.onDidChange(seen("change"))
  documents.onDidSave(seen("save"))
  documents.onDidActivate(seen("activate")).dispose()
}
