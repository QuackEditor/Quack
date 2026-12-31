import type { Range } from "quack"
import { assert, buttons, editor, provideHints, items, openItem, run, runAction, test } from "quack/test"

const line = (n: number, from: number, to: number): Range => ({ start: { line: n, character: from }, end: { line: n, character: to } })

test("inline hints read both sides of the caret", async () => {
  const range = line(2, 5, 5)
  editor.setDocument("a.go", "skip\r\none\r\na.tab()\r\ntwo\r\nskip", { selection: range })
  assert.equal(await provideHints("go"), [])
  assert.equal(await provideHints("go", "manual"), [
    { text: "one\r\na.tab|()\r\ntwo" },
    { text: "one/a.tab/()/two", range },
  ])
})

test("on demand helpers", async () => {
  const path = "src/a.txt"
  editor.setDocument(path, "One two oneMore", { selections: [line(0, 4, 7), line(0, 0, 3)] })
  editor.setFile("elsewhere.txt", "one")
  editor.setSymbols([{ name: "test", line: 0 }])
  editor.setDiagnostics([{ message: "oops", path, position: { line: 0, character: 1 } }])
  editor.setGitDiff({ patch: "+x", truncated: false, skippedDrafts: 0 })
  editor.answer(["B", "A"])
  await run("helpers", { kind: "selection", path })
  assert.equal(editor.text(path), "ONE TWO oneMore")
  assert.equal(editor.copied, ["selection:1,2:1:test:oops:+x"])
  assert.equal(editor.previews, [{ title: "Changes", edits: [{ range: line(0, 0, 1), text: "!" }] }])
  editor.answer(undefined)
  await run("helpers")
  assert.equal(editor.pages, [])
  editor.answer([])
  await run("helpers")
  assert.equal(editor.diffs[0]?.id, "sample")
  assert.equal(editor.pages[0]?.actions?.[0], { label: "Go", command: "editor" })
})

test("project tools", async () => {
  editor.setFile("a.txt", "saved")
  editor.setDocument("a.txt", "new\nTODO")
  editor.setGitChanges([{ path: "a.txt", staged: true, unstaged: true, untracked: false }])
  await run("project")
  assert.equal(editor.text("a.txt"), "Hello namenew\nTODO")
  assert.equal(editor.selections("a.txt"), [line(0, 6, 10)])
  assert.equal(editor.drafts, ["a.txt:0:1:a.txt:true:global::$1"])
})

test("editor", async () => {
  editor.setDocument("a.txt", "one\n", { selection: line(0, 0, 3) })
  editor.setFile("a.md", "# A")
  editor.answer("Two")
  editor.answer("me")
  await run("editor")
  assert.equal(editor.output("Build"), "Result!")
  assert.equal(editor.shownOutput, "Build")
  assert.equal((await buttons("list"))[0]?.command, "editor")
  assert.ok(editor.text("a.txt").endsWith(" 4 1 one\n"), editor.text("a.txt"))
  assert.equal(editor.annotations("a.txt"), [{ line: 0, color: "green", label: "1 hit" }, { range: line(0, 0, 1), color: "red" }])
  assert.equal(editor.selections("a.txt"), [line(0, 2, 3), line(0, 0, 1)])
  assert.equal(editor.ran, ["save"])
  assert.equal(editor.notices, [{ text: "2.0 ME", level: "info" }])
  assert.equal(editor.sounds, ["completion"])
  assert.equal(editor.status, { text: "Done", command: "editor" })
  assert.equal(editor.statusCounts, { edits: 1 })
  assert.equal(editor.pages, [{ title: "Page", markdown: "# A" }])
  assert.equal(editor.opened, [{ path: "b.txt", position: { line: 1, character: 2 } }])
  assert.equal(editor.view, "list")
  assert.equal(editor.refreshed, ["list"])
  editor.setDocument("a.txt", "changed")
  assert.equal(editor.annotations("a.txt"), [])
})

test("editor without a document", async () => {
  await assert.rejects(() => run("editor"), "NotFound")
})

test("programs", async () => {
  editor.setProgram("one", {})
  editor.setProgram("java", {})
  editor.setProgram("check", { code: 2, output: "no" })
  editor.setProgram("build", { output: "hm" })
  await run("programs")
  assert.equal(editor.executed, ["one", "java", "check", "build"])
  assert.equal(editor.targets[0], { path: "a.txt", names: ["test"] })
  assert.equal(editor.argv[1], ["-jar", "app.jar"])
  assert.equal(editor.formats, ["document"])
  assert.equal(editor.problems, [
    { path: "a.c", position: { line: 2, character: 0 }, severity: "error", message: "no", code: "E1" },
    { path: "b.c", position: { line: 0, character: 0 }, severity: "warning", message: "hm" },
  ])
  editor.setProgram("build", undefined)
  await assert.rejects(() => run("programs"), "Cancelled")
})

test("services", async () => {
  editor.answer("ada")
  editor.respond("GET", "https://example.com/a", { body: "text" })
  editor.respond("GET", "https://example.com/image", { body: "data:image/png;base64,iVBORw0KGgo=" })
  editor.respond("GET", "https://api.example.com/b", { body: { n: 7 } })
  editor.respond("POST", "https://api.example.com/c", { status: 201 })
  editor.answer("send")
  editor.setGit({ branch: "main", head: "1", subject: "x", pushed: null, remotes: [{ name: "origin", server: "example.com", path: "o/n" }] })
  await run("services")
  assert.equal(editor.notices, [{ text: "main o/n 7 null", level: "warning" }])
  assert.equal(editor.requests.map(r => `${r.method} ${r.url} ${r.account}`), ["GET https://example.com/a ", "GET https://example.com/image ", "GET https://api.example.com/b example", "POST https://api.example.com/c example"])
  assert.equal(editor.checkouts, [{ remote: "origin", ref: "refs/pull/1/head", branch: "pull-1" }])
  assert.equal(editor.pushReviews, 1)
  assert.equal(editor.links, ["https://example.com/"])
  // It signed out, and gives up without a new login.
  editor.answer(undefined)
  await run("services")
  assert.equal(editor.requests.length, 4)
  editor.signIn("example", { name: "bob", server: "api.example.com" })
  editor.answer(undefined)
  await run("services")
  assert.equal(editor.requests.length, 7)
})

test("view and events", async () => {
  assert.equal((await items("list")).map(v => v.id), ["a"])
  assert.equal((await items("list", "a")).map(v => v.id), ["a/b"])
  assert.ok((await items("list"))[0]?.openOnClick)
  await openItem("list", "a")
  await openItem("list", "a/b")
  assert.equal(editor.opened, [{ path: "a", position: { symbol: "TestCart" } }, { path: "a/b" }])
  await runAction("list", "a/b", "tell")
  await editor.emit("change", { path: "c" })
  await editor.emit("save", { path: "s" })
  await editor.emit("activate", { path: "x" })
  assert.equal(editor.notices.map(v => v.text), ["tell a/b", "change c", "save s"])
})

test("wrong", async () => {
  await run("wrong")
  assert.equal(editor.notices[0]?.text, "InvalidArgument PermissionDenied InvalidArgument InvalidArgument InvalidArgument undefined undefined")
})

test("moving an open WebView keeps one page and one process", async () => {
  await run("chat")
  const page = editor.webView("chat")!
  assert.equal(page.location, "right")
  assert.equal(page.program, "agent")
  await page.postMessage("from page")
  await page.output("from program")
  await run("move")
  assert.ok(page === editor.webView("chat"))
  assert.equal(page.location, "tab")
  assert.equal(page.messages, ["from page", "from program"])
  assert.equal(page.input, [{ init: true }])
  page.close()
  assert.equal(editor.webView("chat"), undefined)
  assert.equal(page.program, undefined)
  await run("chat")
  assert.ok(page !== editor.webView("chat"))
})
