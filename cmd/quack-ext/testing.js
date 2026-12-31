// A fake editor for `quack-ext test`. It answers the calls that quack and the
// host would answer. extensions/sdk/quack.d.ts describes the module.
"use strict"

const reject = (code, message) => { throw { quack: true, code, message } }
const tests = []
const hintRuns = new Map()
let api, state, nextStream = 0

const fresh = () => ({
  webviews: new Map(), annotations: new Map(),
  symbols: [], diagnostics: [], copied: [], previews: [], diff: { patch: "", truncated: false, skippedDrafts: 0 },
  projectStorage: new Map(), drafts: [], changes: [],
  active: undefined, documents: new Map(), files: new Map(), routes: [], requests: [], answers: [],
  outputs: new Map(), notices: [], sounds: [], opened: [], pages: [], diffs: [], refreshed: [], status: null, statusCounts: {}, view: undefined, storage: new Map(),
  git: undefined, accounts: new Map(), links: [], checkouts: [], pushReviews: 0, ran: [], programs: new Map(), streams: new Map(), executed: [], argv: [], targets: [], formats: [], problems: [],
})
state = fresh()

const offset = (text, p) => {
  const lines = text.split("\n")
  if (!Number.isInteger(p.line) || p.line < 0 || p.line >= lines.length || !Number.isInteger(p.character) || p.character < 0 || p.character > lines[p.line].length) {
    reject("InvalidArgument", `There is no position ${p.line}:${p.character}`)
  }
  let at = p.character
  for (let i = 0; i < p.line; i++) at += lines[i].length + 1
  return at
}
const zero = { line: 0, character: 0 }
const doc = path => state.documents.get(path) || reject("NotFound", `${path} is not open`)
const answer = (kind, title) => {
  const a = state.answers.shift()
  if (!a) throw new Error(`The command opened a ${kind} "${title}", but the test has no answer for it. Add one with editor.answer().`)
  return a.value
}

const respond = r => {
  state.requests.push(r)
  const route = state.routes.findLast(v => v.method === r.method && v.url === r.url)
  if (!route) throw new Error(`The test has no response for ${r.method} ${r.url}. Add one with editor.respond().`)
  const { status = 200, headers = {}, body = "" } = route.response
  return { status, headers, url: r.url, body: typeof body === "string" ? body : JSON.stringify(body) }
}
const checkAccount = r => {
  const login = state.accounts.get(r.account)
  if (!login) reject("SignedOut", "Sign in first")
  const denied = native.accountRequest(login.server, JSON.stringify(r))
  if (denied) reject("PermissionDenied", denied)
}

const results = items => ({ items: items.slice(0, 1000), truncated: items.length > 1000 })
const search = (query, drafts, { folder, regex, wholeWord, ignoreCase } = {}) => {
  const count = native.searchPattern(query, !!regex, !!wholeWord, !!ignoreCase)
  if (!count) reject("InvalidArgument", "Invalid regular expression")
  const sources = new Map(state.files)
  if (drafts) for (const [path, d] of state.documents) sources.set(path, d.text)
  const items = []
  for (const path of Array.from(sources.keys()).sort()) {
    if (folder && folder !== "." && !path.startsWith(folder + "/")) continue
    const lines = sources.get(path).split(/\r?\n/)
    for (let line = 0; line < lines.length; line++) {
      const excerpt = lines[line]
      const hits = count(excerpt, 1001 - items.length)
      for (let i = 0; i < hits; i++) {
        items.push({ path, line, excerpt })
        if (items.length > 1000) return { ...results(items), skippedDrafts: 0 }
      }
    }
  }
  return { ...results(items), skippedDrafts: 0 }
}
const values = (prefix, field) => ({
  [prefix + ".get"]: ({ key }) => state[field].has(key) ? state[field].get(key) : null,
  [prefix + ".set"]: ({ key, value }) => { state[field].set(key, value); return null },
  [prefix + ".remove"]: ({ key }) => { state[field].delete(key); return null },
})

// Do not run external programs in tests. Feed output into the same
// asynchronous pump as the real editor, including its acknowledgement.
const web = id => {
  const page = state.webviews.get(id)
  if (!page) reject("Cancelled", "The WebView was closed")
  return page
}
let nextView = 0
const methods = {
  async "webviews.show"({ view, location }) {
    const pages = Array.from(state.webviews.values())
    const old = pages.find(p => p.view === view)
    if (location === "existing") location = old?.location || (pages.some(p => p.location === "right") ? "tab" : "right")
    if (location === "right" && pages.some(p => p.location === location && p.view !== view)) reject("Busy", "WebView position in use")
    if (old) { old.location = location; old.setVisible(true); return old.instance }
    const instance = ++nextView
    const page = {
      setVisible: visible => api.event("webviews.visibility", { instance, visible }),
      instance, view, location, messages: [], input: [], process: 0,
      postMessage: payload => start("webviews.message", { instance, view, payload }),
      async output(message) {
        if (!page.read) throw Error("The program is not reading output")
        const read = page.read
        page.read = null
        await new Promise(resolve => {
          page.ack = resolve
          read({ messages: [message] })
        })
      },
      close() {
        methods["webviews.stop"]({ instance })
        state.webviews.delete(instance)
        api.event("webviews.dispose", instance)
      },
    }
    state.webviews.set(instance, page)
    await start("webviews.message", { instance, view, action: "ready", visible: true })
    return instance
  },
  "webviews.setTitle"({ instance, title }) { web(instance).title = title },
  "webviews.post"({ instance, payload }) { web(instance).messages.push(payload) },
  "webviews.start"({ instance, program }) {
    const page = web(instance)
    if (page.program) reject("Busy", "Already running")
    page.program = program
    return ++page.process
  },
  "webviews.send"({ instance, payload }) { web(instance).input.push(payload) },
  "webviews.next"({ instance }) {
    const page = web(instance)
    return new Promise(resolve => {
      page.read = resolve
      if (page.ack) { page.ack(); page.ack = null }
    })
  },
  "webviews.stop"({ instance }) {
    const page = web(instance)
    if (page.read) page.read({ exit: "Stopped" })
    if (page.ack) page.ack()
    page.program = page.read = page.ack = undefined
  },
  "project.findFiles": ({ query }) => results(Array.from(state.files.keys()).filter(path => {
    let at = 0
    const name = path.toLowerCase()
    for (const ch of query.toLowerCase()) {
      at = name.indexOf(ch, at)
      if (at++ < 0) return false
    }
    return true
  }).sort()),
  "project.searchText": ({ query }) => search(query, false),
  "project.searchDrafts": ({ query }) => search(query, true),
  "project.searchTextOptions": q => search(q.query, false, q),
  "project.searchDraftsOptions": q => search(q.query, true, q),
  "git.diff": () => state.diff,
  "git.diffDrafts": () => state.diff,
  "documents.symbols": () => results(state.symbols),
  "project.diagnostics": () => results(state.diagnostics),
  "documents.readSelections": () => {
    const d = doc(state.active)
    return d.selections.map(v => d.text.slice(offset(d.text, v.start), offset(d.text, v.end)))
  },
  "documents.replaceSelections": ({ texts }) => {
    const d = doc(state.active)
    if (texts.length !== d.selections.length) reject("InvalidArgument", "Provide one replacement per selection")
    const edits = d.selections.map((range, i) => ({ range, text: texts[i] }))
    const ends = edits.map(({ range, text }) => [offset(d.text, range.start), offset(d.text, range.end), text.length])
    methods["documents.edit"]({ path: state.active, revision: String(d.revision), edits })
    d.selections = ends.map(([at, , size]) => {
      for (const [a, b, n] of ends) if (a < at) size += n - (b - a)
      const lines = d.text.slice(0, at + size).split("\n")
      const pos = { line: lines.length - 1, character: lines[lines.length - 1].length }
      return { start: pos, end: pos }
    })
    return null
  },
  "documents.previewEdits": ({ run, ...preview }) => {
    const d = doc(state.active)
    if (preview.revision !== undefined && String(d.revision) !== preview.revision) reject("StaleDocument", "The document changed")
    state.previews.push(preview)
    return null
  },
  "git.changes": () => results(state.changes),
  "documents.listTabs": () => results(Array.from(state.documents, ([path, d]) => ({
    path, active: path === state.active, loaded: true, dirty: state.files.get(path) !== d.text, pinned: false,
  }))),
  "documents.newDraft": ({ text }) => { state.drafts.push(text); state.active = undefined },
  "documents.insertSnippet": ({ text }) => {
    const d = doc(state.active)
    if (!text || d.selections.length !== 1) reject("InvalidArgument", "Use one selection")
    const range = d.selections[0]
    const start = offset(d.text, range.start)
    let stop, delta = 0
    const body = text.replace(/\$\{([0-9]+)(?::([^}]*))?\}|\$([0-9]+)/g, (match, a, value = "", b, at) => {
      const n = Number(a || b) || Infinity
      if (!stop || n < stop.n) stop = { n, at: start + at + delta, size: value.length }
      delta += value.length - match.length
      return value
    })
    d.text = d.text.slice(0, start) + body + d.text.slice(offset(d.text, range.end))
    const pos = at => {
      const lines = d.text.slice(0, at).split("\n")
      return { line: lines.length - 1, character: lines[lines.length - 1].length }
    }
    const at = stop ? stop.at : start + body.length
    d.selections = [{ start: pos(at), end: pos(at + (stop ? stop.size : 0)) }]
    d.revision++
  },
  "inlineHints.readLines": ({ run, beforeLines, afterLines }) => {
    const { text, position } = hintRuns.get(run)
    const at = offset(text, position)
    const prefix = text.slice(0, at).split("\n").slice(-beforeLines - 1).join("\n")
    const suffix = text.slice(at).split("\n").slice(0, afterLines + 1).join("\n").replace(/\r$/, "")
    return { prefix, suffix, truncated: false }
  },
  "documents.active": () => {
    const d = state.documents.get(state.active)
    return d ? { path: state.active, revision: String(d.revision), selection: d.selections[0], selections: d.selections } : null
  },
  "documents.read": ({ path }) => { const d = doc(path); return { text: d.text, revision: String(d.revision) } },
  "documents.edit": ({ path, revision, edits }) => {
    const d = doc(path)
    if (String(d.revision) !== revision) reject("StaleDocument", `${path} has changed since it was read`)
    const list = edits.map(e => [offset(d.text, e.range.start), offset(d.text, e.range.end), e.text]).sort((a, b) => a[0] - b[0])
    for (let i = 0; i < list.length; i++) {
      if (list[i][0] > list[i][1] || i > 0 && list[i][0] < list[i - 1][1]) reject("InvalidArgument", "Edits must not overlap")
    }
    let text = d.text
    for (const [a, b, s] of list.reverse()) text = text.slice(0, a) + s + text.slice(b)
    d.text = text
    d.revision++
    return { text: "", revision: String(d.revision) }
  },
  "documents.select": ({ selections }) => {
    const d = state.documents.get(state.active)
    if (!d) reject("NotFound", "There is no document in the current tab")
    if (selections.length > 1000) reject("TooLarge", "There can be at most 1,000 selections")
    const list = selections.map(v => [offset(d.text, v.start), offset(d.text, v.end)]).sort((a, b) => a[0] - b[0])
    list.forEach((v, i) => {
      if (v[0] > v[1] || i > 0 && (v[0] < list[i - 1][1] || v[0] === list[i - 1][0])) reject("InvalidArgument", "Selections must not overlap or start at the same place")
    })
    d.selections = selections
    return null
  },
  "quack.run": ({ command }) => { state.ran.push(command); return null },
  "quack.prepareRun": ({ reset }) => reset ? "reset" : "clean",
  "quack.format": ({ action }) => { state.formats.push(action); return null },
  "quack.exec": ({ program, args, target, output, stream }) => {
    state.targets.push(target)
    state.argv.push(args)
    state.executed.push(program)
    const r = state.programs.get(program)
    if (r === undefined) throw new Error(`The test has no result for the program "${program}". Add one with editor.setProgram().`)
    if (stream && r?.output) {
      const id = ++nextStream
      state.streams.set(id, { result: r, offset: 0 })
      return methods["quack.readOutput"]({ stream: id })
    }
    if (r && output) state.outputs.set(output, (state.outputs.get(output) || "") + (r.output || ""))
    return r === null ? null : { code: r.code || 0, output: r.output || "", truncated: !!r.truncated }
  },
  "quack.readOutput": ({ stream, stop }) => {
    const entry = state.streams.get(stream)
    const { result, offset } = entry
    if (!stop && offset < result.output.length) {
      const newline = result.output.indexOf("\n", offset + 65535)
      entry.offset = newline < 0 ? result.output.length : newline + 1
      return { stream, text: result.output.slice(offset, entry.offset) }
    }
    state.streams.delete(stream)
    return { code: result.code || 0, output: "", truncated: !!result.truncated }
  },
  "ui.setAnnotations": batch => {
    if (!batch) return void state.annotations.clear()
    const { path, revision, marks } = batch, d = doc(path)
    if (String(d.revision) !== revision) reject("StaleDocument", "The document changed")
    const lines = d.text.split("\n"), counts = new Map()
    const valid = ({ line, character }) => line < lines.length && character <= lines[line].length &&
      !(character > 0 && /[\ud800-\udbff]/.test(lines[line][character - 1]) && /[\udc00-\udfff]/.test(lines[line][character]))
    let total = 0
    for (const { line, range } of marks) {
      let first = line, last = line
      if (range) {
        const { start, end } = range
        if (!valid(start) || !valid(end) || start.line > end.line || start.line === end.line && start.character >= end.character) reject("InvalidArgument", "Invalid annotation range")
        first = start.line
        last = end.line - (end.character === 0 ? 1 : 0)
      } else if (line >= lines.length) reject("InvalidArgument", "Invalid annotation line")
      for (let n = first; n <= last; n++) {
        counts.set(n, (counts.get(n) || 0) + 1)
        if (++total > 10000 || counts.get(n) > 32) reject("TooLarge", "Too many annotations")
      }
    }
    state.annotations.set(path, batch)
  },
  "ui.setProblems": ({ problems }) => {
    state.problems = problems.map(v => {
      const { code, ...rest } = v
      return code === "" ? rest : v
    })
    return null
  },
  "project.readFile": ({ path }) => state.files.has(path) ? state.files.get(path) : reject("NotFound", `There is no file ${path}`),
  "project.open": ({ path, position }) => { state.opened.push(position ? { path, position } : { path }); return null },
  "http.image": ({ url }) => {
    const denied = native.hostPermitted(url)
    if (denied) reject("PermissionDenied", denied)
    const { status, body } = respond({ url, method: "GET", headers: {}, account: "", body: "" })
    if (status !== 200) reject("Network", "The server answered " + status)
    if (!/^data:image\/(png|jpeg|webp);base64,/.test(body)) reject("InvalidArgument", "Expected an image data URL")
    return body
  },
  "http.fetch": async r => {
    if (r.account) {
      if (!native.account(r.account).apiKey && r.method !== "GET" && r.method !== "HEAD") reject("InvalidArgument", "Use ctx.send to change something with an account")
      checkAccount(r)
    } else {
      const denied = native.hostPermitted(r.url)
      if (denied) reject("PermissionDenied", denied)
    }
    return respond(r)
  },
  "http.send": async ({ run, summary, ...r }) => {
    if (native.account(r.account).apiKey) reject("InvalidArgument", "Use http.fetch with API keys")
    checkAccount(r)
    if (answer("confirmation", summary) !== "send") return null
    return respond(r)
  },
  "accounts.current": ({ account }) => state.accounts.get(account) || null,
  "accounts.signOut": ({ account }) => { state.accounts.delete(account); return null },
  "accounts.signIn": ({ account, server }) => {
    const name = answer("sign-in", account)
    if (name === undefined) return null
    state.accounts.set(account, { name, server: native.account(account).server || server })
    return state.accounts.get(account)
  },
  "git.status": () => state.git || reject("NotFound", "This project has no Git repository"),
  "git.checkout": ({ remote, ref, branch }) => { state.checkouts.push({ remote, ref, branch }); return null },
  "git.reviewPush": () => { state.pushReviews++; return null },
  "ui.openExternal": ({ url }) => {
    if (!url.startsWith("https://")) reject("InvalidArgument", "Only https links can be opened")
    state.links.push(url)
    return null
  },
  ...values("storage", "storage"),
  ...values("storage.project", "projectStorage"),
  "ui.notify": n => { state.notices.push(n); return null },
  "ui.playSound": ({ name }) => { state.sounds.push(name); return null },
  "ui.output": ({ name, action, text }) => {
    if (action === "show") state.shownOutput = name
    else state.outputs.set(name, (action === "append" ? state.outputs.get(name) || "" : "") + (text || ""))
    return null
  },
  "ui.setStatusCounts": s => { state.statusCounts = s; return null },
  "ui.setStatus": s => { state.status = s.text === "" ? null : s.command ? { text: s.text, command: s.command } : { text: s.text }; return null },
  "ui.copyText": ({ text }) => { state.copied.push(text); return null },
  "ui.pickMany": ({ title, items }) => {
    if (!items.length) return []
    const labels = answer("picker", title)
    if (labels === undefined) return null
    if (!Array.isArray(labels)) throw new Error("Provide an array of picker labels")
    const selected = []
    for (const label of labels) {
      const i = items.findIndex((v, i) => v.label === label && !selected.includes(i))
      if (i < 0) throw new Error(`The picker has no remaining item "${label}"`)
      selected.push(i)
    }
    return selected.sort((a, b) => a - b)
  },
  "ui.showDiff"({ id, title, files }) { state.diffs.push({ id, title, files }) },
  "ui.actionPage": q => methods["ui.showPage"](q),
  "ui.showPage": ({ title, markdown, actions, tab }) => {
    if (markdown.length > 256 << 10) reject("TooLarge", "A page can have at most 256 KiB")
    state.pages.push({ title, markdown, ...(actions && { actions }), ...(tab && { tab }) })
    return null
  },
  "ui.showView": ({ view }) => { state.view = view; return null },
  "views.refresh": ({ view }) => { state.refreshed.push(view); return null },
  "ui.pick": ({ title, items }) => {
    const label = answer("picker", title)
    if (label === undefined) return null
    const i = items.findIndex(v => v.label === label)
    if (i < 0) throw new Error(`The picker has no item "${label}". It has: ${items.map(v => v.label).join(", ")}`)
    return i
  },
  "ui.prompt": ({ title }) => { const s = answer("prompt", title); return s === undefined ? null : s },
}

const editor = {
  webView(view) { return Array.from(state.webviews.values()).find(p => p.view === view) },
  setDocument(path, text, options = {}) {
    const old = state.documents.get(path)
    state.documents.set(path, { text, revision: old ? old.revision + 1 : 1, selections: options.selections || [options.selection || { start: zero, end: zero }] })
    if (options.active !== false) state.active = path
  },
  text: path => doc(path).text,
  selections: path => doc(path).selections,
  setFile(path, text) { state.files.set(path, text) },
  respond(method, url, response) { state.routes.push({ method, url, response }) },
  answer(value) { state.answers.push({ value }) },
  async emit(name, event) { api.event(name, event); await null },
  get copied() { return state.copied },
  get previews() { return state.previews },
  setSymbols(items) { state.symbols = items },
  setDiagnostics(items) { state.diagnostics = items },
  setGitDiff(result) { state.diff = result },
  setGitChanges(changes) { state.changes = changes },
  get drafts() { return state.drafts },
  setGit(status) { state.git = status },
  signIn(account, login) { state.accounts.set(account, login) },
  get links() { return state.links },
  get checkouts() { return state.checkouts },
  setProgram(name, result) { state.programs.set(name, result === undefined ? null : result) },
  get targets() { return state.targets },
  get argv() { return state.argv },
  get formats() { return state.formats },
  get executed() { return state.executed },
  annotations(path) {
    const batch = state.annotations.get(path)
    return batch && batch.revision === String(doc(path).revision) ? batch.marks : []
  },
  get problems() { return state.problems },
  get ran() { return state.ran },
  get pushReviews() { return state.pushReviews },
  get requests() { return state.requests },
  get notices() { return state.notices },
  get sounds() { return state.sounds },
  get opened() { return state.opened },
  output(name) { return state.outputs.get(name) || "" },
  get shownOutput() { return state.shownOutput },
  get diffs() { return state.diffs },
  get pages() { return state.pages },
  get refreshed() { return state.refreshed },
  get statusCounts() { return state.statusCounts },
  get status() { return state.status },
  get view() { return state.view },
}

const show = v => { const s = JSON.stringify(v); return s === undefined ? String(v) : s }
const same = (a, b) => {
  if (Object.is(a, b)) return true
  if (typeof a !== "object" || typeof b !== "object" || !a || !b || Array.isArray(a) !== Array.isArray(b)) return false
  const ka = Object.keys(a), kb = Object.keys(b)
  return ka.length === kb.length && ka.every(k => Object.prototype.hasOwnProperty.call(b, k) && same(a[k], b[k]))
}
const assert = {
  ok(v, message) { if (!v) throw new Error(message || `Expected a true value, got ${show(v)}`) },
  equal(got, want) { if (!same(got, want)) throw new Error(`Got  ${show(got)}\nWant ${show(want)}`) },
  async rejects(f, code) {
    try { await f() } catch (e) {
      if (code !== undefined && e.code !== code) throw new Error(`Expected the error ${code}, got ${e.code || e}`)
      return
    }
    throw new Error("Expected an error")
  },
}

let runs = 0
const start = (method, q) => api.run(--runs, method, JSON.stringify(q))
return {
  native: Object.assign({}, native, {
    async call(id, method, data) {
      const denied = native.permitted(method)
      if (denied) reject("PermissionDenied", denied)
      await null
      const v = await methods[method](JSON.parse(data))
      return v === undefined ? "" : JSON.stringify(v)
    },
    cancel() {},
  }),
  module: {
    editor, assert,
    test(name, run) { tests.push({ name, run }) },
    run: async (command, target) => { await start("run", { command, target }) },
    async provideHints(language, trigger = "automatic") {
      const path = state.active
      const { text, revision, selections } = doc(path)
      const position = selections[0].end
      const id = --runs
      hintRuns.set(id, { text, position })
      try {
        const hint = { path: path || undefined, draftId: String(Array.from(state.documents.keys()).indexOf(path) + 1), language, revision: String(revision), position, trigger }
        return JSON.parse(await api.run(id, "inlineHints", JSON.stringify({ hint })))
      } finally { hintRuns.delete(id) }
    },
    buttons: async view => JSON.parse(await start("items", { view })).buttons || [],
    items: async (view, parent) => {
      const result = JSON.parse(await start("items", { view, item: parent }))
      return result.items || result
    },
    openItem: async (view, item) => { await start("open", { view, item }) },
    runAction: async (view, item, action) => { await start("action", { view, item, action }) },
  },
  connect(v) { api = v },
  names: () => tests.map(t => t.name).join("\n"),
  count: () => tests.length,
  start: async i => { await tests[i].run() },
}
