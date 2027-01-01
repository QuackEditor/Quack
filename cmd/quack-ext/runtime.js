// Runs inside every extension before its own code, as the body of a function
// that gets `native`. All of the public API is here, on top of a few native
// functions. extensions/sdk/quack.d.ts describes it.
"use strict"

const { parse: parseJSON, stringify: stringifyJSON } = JSON

class QuackError extends Error {
  constructor(code, message) {
    super(message)
    this.name = "QuackError"
    this.code = code
  }
}

class Disposable {
  constructor(dispose) { this.dispose = () => { const f = dispose; dispose = () => {}; f() } }
}

class AbortSignal {
  constructor() { this.aborted = false; this.reason = undefined; this._list = new Set() }
  onAbort(f) {
    if (this.aborted) { f(); return new Disposable(() => {}) }
    this._list.add(f)
    return new Disposable(() => this._list.delete(f))
  }
  throwIfAborted() { if (this.aborted) throw this.reason }
  _abort() {
    if (this.aborted) return
    this.aborted = true
    this.reason = new QuackError("Cancelled", "The operation was cancelled")
    for (const f of this._list) f()
    this._list.clear()
  }
}

// Everything crosses as JSON, so neither side can see the other's objects.
async function call(method, data, options) {
  const signal = options && options.signal
  if (signal) signal.throwIfAborted()
  const id = native.next()
  const stop = signal && signal.onAbort(() => native.cancel(id))
  try {
    const text = await native.call(id, method, stringifyJSON(data === undefined ? null : data))
    return text === "" ? undefined : parseJSON(text)
  } catch (e) {
    if (e && e.quack) throw new QuackError(e.code, e.message)
    throw e
  } finally {
    if (stop) stop.dispose()
  }
}

const need = (ok, message) => { if (!ok) throw new QuackError("InvalidArgument", message) }

const handlers = new Map()
const commands = {
  register(id, handler) {
    need(typeof id === "string" && native.declared(id), `Declare the command "${id}" in quack.json`)
    need(handler && typeof handler.run === "function", `The command "${id}" needs a run function`)
    need(!handlers.has(id), `The command "${id}" already has a handler`)
    handlers.set(id, handler)
    return new Disposable(() => handlers.delete(id))
  },
}

let hintProvider
const inlineHints = {
  register(provider) {
    need(native.inlineHints, 'Declare "inlineHints": true in quack.json')
    need(provider && typeof provider.provide === "function", "Inline hints need a provide function")
    need(!hintProvider, "Inline hints already have a provider")
    hintProvider = provider
    return new Disposable(() => { hintProvider = undefined })
  },
}

async function provideHints(handler, id, hint, signal) {
  const count = n => Number.isInteger(n) && n >= 0 && n <= 500
  const readLines = async ({ beforeLines, afterLines }) => {
    need(count(beforeLines) && count(afterLines), "Request 0 to 500 lines per side")
    const data = await call("inlineHints.readLines", { run: id, beforeLines, afterLines }, { signal })
    signal.throwIfAborted()
    const before = data.prefix.split(/\r?\n/)
    const after = data.suffix.split(/\r?\n/)
    return { ...data, beforeCursor: before.pop(), afterCursor: after.shift(), beforeLines: before, afterLines: after }
  }
  // Release the host run even if a provider ignores its signal.
  let stop
  const cancelled = new Promise((_, reject) => { stop = signal.onAbort(() => reject(signal.reason)) })
  try {
    const hints = await Promise.race([handler.provide({ ...hint, readLines, signal }), cancelled])
    need(Array.isArray(hints), "provide must return an array")
    const position = p => p && Number.isSafeInteger(p.line) && Number.isSafeInteger(p.character)
    const result = []
    let size = 0
    for (const h of hints.slice(0, 20)) {
      if (!h || typeof h.text !== "string" || h.text.length > 16384) continue
      if (h.range !== undefined && (!h.range || !position(h.range.start) || !position(h.range.end))) continue
      size += h.text.length
      if (size > 65536) break
      const at = p => ({ line: p.line, character: p.character })
      result.push({ text: h.text, range: h.range && { start: at(h.range.start), end: at(h.range.end) } })
    }
    return stringifyJSON(result)
  } finally { stop.dispose() }
}

const webProviders = new Map()
const webInstances = new Map()
const viewLifetimes = new WeakMap()
const visibility = new WeakMap()
function setVisible(view, value) {
  const state = visibility.get(view)
  if (!state || state.visible === !!value) return
  state.visible = !!value
  for (const fn of state.listeners) {
    try { Promise.resolve(fn(state.visible)).catch(e => console.error(e)) }
    catch (e) { console.error(e) }
  }
}
const webviews = {
  register(id, provider) {
    need(typeof id === "string" && native.declaredWebView(id), "Declare this WebView in quack.json")
    need(provider && typeof provider.onMessage === "function", "A WebView needs an onMessage function")
    need(!webProviders.has(id), "WebView already registered")
    webProviders.set(id, provider)
    return new Disposable(() => webProviders.delete(id))
  },
}

// A view outlives the short command that revealed it. The editor owns and
// closes its process connection even when the extension stops responding.
function webInstance(instance) {
  if (webInstances.has(instance)) return webInstances.get(instance)
  const lifetime = new AbortSignal()
  const request = (op, data = {}) => call("webviews." + op, { instance, ...data }, { signal: lifetime })
  const state = { visible: false, listeners: new Set() }
  const view = {
    get visible() { return state.visible },
    onVisibilityChange(fn) {
      state.listeners.add(fn)
      return new Disposable(() => state.listeners.delete(fn))
    },
    onDispose: fn => lifetime.onAbort(fn),
    setTitle: title => request("setTitle", { title: String(title) }),
    postMessage: payload => request("post", { payload }),
    async startProcess(program, handler) {
      need(typeof program === "string" && handler && typeof handler.onMessage === "function", "Expected a program ID and message handler")
      if (!native.declaredProcess(program)) throw new QuackError("PermissionDenied", "Declare this interactive process in quack.json")
      const started = await request("start", { program, workspace: true })
      const process = typeof started === "number" ? started : started.process
      const send = payload => request("send", { process, payload })
      const stop = () => request("stop", { process })
      // One outstanding read per process keeps deliveries ordered and
      // bounds memory even when an extension takes time to handle a chunk.
      async function pump() {
        let reason
        try {
          while (!lifetime.aborted) {
            const result = await request("next", { process })
            if (result.exit) { reason = result.exit; break }
            for (const message of result.messages) await handler.onMessage(message)
          }
        } catch (e) {
          reason = String(e)
          if (!lifetime.aborted) await stop().catch(() => {})
        }
        if (!lifetime.aborted && handler.onExit) await handler.onExit(reason)
      }
      pump().catch(e => console.error(e))
      return { send, stop, workspaceFolders: started.folders || [] }
    },
  }
  visibility.set(view, state)
  viewLifetimes.set(view, lifetime)
  webInstances.set(instance, view)
  view.onDispose(() => webInstances.delete(instance))
  return view
}

const providers = new Map()
const views = {
  register(id, provider) {
    need(typeof id === "string" && native.declaredView(id), `Declare the view "${id}" in quack.json`)
    need(provider && typeof provider.items === "function", `The view "${id}" needs an items function`)
    need(!providers.has(id), `The view "${id}" already has a provider`)
    providers.set(id, provider)
    return new Disposable(() => providers.delete(id))
  },
  async refresh(id) {
    need(typeof id === "string" && native.declaredView(id), `Declare the view "${id}" in quack.json`)
    await call("views.refresh", { view: id })
  },
}

// Copy what the row needs, and fail here, where the message helps the author.
const icons = ["flask", "play", "file-play", "cursor", "refresh", "trash", "output", "branch", "check", "clock", "close", "commit", "dot", "download", "file", "folder", "info", "merge", "pencil", "plus", "search", "tag", "upload", "warning"]
const colors = ["blue", "dim", "green", "purple", "red", "yellow"]
const rows = list => {
  need(Array.isArray(list), "items must return an array")
  if (list.length > 1000) throw new QuackError("TooLarge", "A list can have at most 1,000 items")
  const seen = new Set()
  return list.map(v => {
    need(v && typeof v.id === "string" && v.id !== "" && v.id.length <= 200, "Every item needs an id of 1 to 200 characters")
    need(!seen.has(v.id), `Two items have the id "${v.id}"`)
    seen.add(v.id)
    need(v.icon === undefined || icons.includes(v.icon), `There is no icon "${v.icon}". Use one of: ${icons.join(", ")}`)
    need(v.color === undefined || colors.includes(v.color), `There is no color "${v.color}". Use one of: ${colors.join(", ")}`)
    const menu = (v.menu || []).map(m => ({ id: String(m.id), label: String(m.label) }))
    need(menu.length <= 20, "A menu can have at most 20 entries")
    return { id: v.id, label: String(v.label), note: v.note === undefined ? "" : String(v.note), icon: v.icon, color: v.color, expandable: !!v.expandable, openOnClick: v.openOnClick === true || undefined, expanded: v.expanded === true || undefined, menu }
  })
}

const listeners = { change: new Set(), save: new Set(), activate: new Set() }
const listen = name => f => {
  need(typeof f === "function", "Pass a function")
  const denied = native.permitted("documents")
  if (denied) throw new QuackError("PermissionDenied", denied)
  listeners[name].add(f)
  return new Disposable(() => listeners[name].delete(f))
}

const documents = {
  active: () => call("documents.active"),
  read: (path, options) => call("documents.read", { path }, options),
  edit: (path, revision, edits) => call("documents.edit", { path, revision, edits }),
  onDidChange: listen("change"),
  onDidSave: listen("save"),
  onDidActivate: listen("activate"),
}

const project = {
  get name() { return native.project },
  readFile: (path, options) => call("project.readFile", { path }, options),
}

const response = r => ({
  status: r.status, ok: r.status >= 200 && r.status < 300, url: r.url, headers: r.headers,
  async text() { return r.body },
  async json() { return parseJSON(r.body) },
})
const http = {
  image(url, options) { return call("http.image", { url: String(url) }, options) },
  async fetch(url, options = {}) {
    const { method = "GET", headers = {}, body = "", account = "", signal } = options
    if (account !== "") declaredAccount(account)
    return response(await call("http.fetch", { url: String(url), method, headers, body, account }, { signal }))
  },
}

const declaredAccount = id => {
  if (typeof id !== "string" || !native.account(id)) throw new QuackError("PermissionDenied", `Add "${id}" to permissions.accounts in quack.json`)
}
const accounts = {
  async current(id) { declaredAccount(id); return (await call("accounts.current", { account: id })) || null },
  async signOut(id) { declaredAccount(id); await call("accounts.signOut", { account: id }) },
}

const git = { status: options => call("git.status", undefined, options) }

const values = prefix => ({
  get: key => call(prefix + ".get", { key }),
  set: (key, value) => call(prefix + ".set", { key, value: value === undefined ? null : value }),
  remove: key => call(prefix + ".remove", { key }),
})
const storage = { ...values("storage"), project: values("storage.project") }

const ui = {
  async setAnnotations(batch) {
    if (batch === null) return call("ui.setAnnotations", null)
    const { path, revision, marks } = batch || {}
    need(typeof path === "string" && path && typeof revision === "string" && revision && Array.isArray(marks), "Provide a document path, revision and marks")
    if (marks.length > 10000) throw new QuackError("TooLarge", "At most 10,000 annotations")
    const index = n => Number.isSafeInteger(n) && n >= 0
    const position = p => p && index(p.line) && index(p.character)
    for (const mark of marks) {
      const { line, range, label, color } = mark || {}
      need(colors.includes(color), "Choose an annotation color")
      need(label === undefined || typeof label === "string" && label.length <= 40 && !/[\x00-\x1f\x7f-\x9f\u2028\u2029]/.test(label), "Use a short single-line label")
      need(range === undefined ? index(line) : line === undefined && range && position(range.start) && position(range.end), "Provide a line or a range")
    }
    await call("ui.setAnnotations", { path, revision, marks })
  },
  async setProblems(problems) {
    const list = []
    for (const v of problems) {
      if (list.length === 2000) break
      need(v && typeof v.path === "string" && v.path !== "", "Every problem needs a path")
      const { line, character } = v.position || {}
      need(Number.isInteger(line) && line >= 0 && Number.isInteger(character) && character >= 0, "Every problem needs a position, with line and character from 0")
      need(v.severity === undefined || v.severity === "error" || v.severity === "warning", 'severity must be "error" or "warning"')
      list.push({
        path: v.path, position: { line, character }, severity: v.severity || "error",
        message: String(v.message).slice(0, 1000), code: v.code === undefined ? "" : String(v.code).slice(0, 40),
      })
    }
    await call("ui.setProblems", { problems: list })
  },
  notify: (text, level = "info") => call("ui.notify", { text: String(text), level }),
  async playSound(name = "completion") {
    need(["completion", "notification", "warning"].includes(name), "Unknown sound")
    await call("ui.playSound", { name })
  },
  setStatusCounts: counts => call("ui.setStatusCounts", counts),
  async setStatus(status) {
    if (!status) return call("ui.setStatus", { text: "" })
    const { text, command = "" } = status
    need(command === "" || native.declared(command), `Declare the command "${command}" in quack.json`)
    return call("ui.setStatus", { text: String(text), command })
  },
}

const show = v => {
  if (typeof v === "string") return v
  if (v instanceof Error) return v.stack || String(v)
  try { const s = stringifyJSON(v); return s === undefined ? String(v) : s } catch (_) { return String(v) }
}
const console = {}
for (const level of ["debug", "log", "info", "warn", "error"]) {
  console[level] = (...list) => native.log(level, list.map(show).join(" "))
}

const globals = {
  console, AbortSignal,
  setTimeout: (f, ms = 0, ...args) => { need(typeof f === "function", "Pass a function"); return native.setTimeout(() => f(...args), Math.max(0, Number(ms) || 0)) },
  clearTimeout: id => native.clearTimeout(Number(id) || 0),
}

const running = new Map()

// The only object that can take the focus. It belongs to one run of a command.
function context(id, signal, target) {
  const own = (method, data) => call(method, Object.assign({ run: id }, data), { signal })
  return {
    signal,
    target,
    output(name) {
      need(typeof name === "string" && name.trim() === name && name.length > 0 && name.length <= 40, "Use a channel name of 1 to 40 characters")
      const write = (action, text, location) => own("ui.output", { name, action, text, location })
      return {
        append: (text, location) => write("append", text, location),
        replace: (text, location) => write("replace", text, location),
        clear: () => write("clear"),
        show: () => write("show"),
      }
    },
    async showWebView(view, options = {}) {
      need(webProviders.has(view), "Register this WebView in activate")
      const instance = await own("webviews.show", { view, location: options.location || "right" })
      return webInstance(instance)
    },
    async pickMany(items, options = {}) {
      const list = Array.from(items)
      const selected = await own("ui.pickMany", {
        title: options.title || "", items: list.map(v => ({ label: String(v.label), note: v.note || "" })),
      })
      return selected == null ? undefined : selected.map(i => list[i].value)
    },
    async copyText(text) {
      need(typeof text === "string" && !text.includes("\0"), "Expected text without NUL")
      return own("ui.copyText", { text })
    },
    readSelections: () => own("documents.readSelections"),
    async replaceSelections(texts) {
      need(Array.isArray(texts) && texts.every(s => typeof s === "string" && !s.includes("\0")), "Expected replacement strings")
      return own("documents.replaceSelections", { texts })
    },
    async previewEdits({ title, edits, revision }) {
      need(typeof title === "string" && Array.isArray(edits) && edits.length, "Provide a title and edits")
      return own("documents.previewEdits", { title, edits, revision })
    },
    symbols: () => own("documents.symbols"),
    diagnostics: () => own("project.diagnostics"),
    async gitDiff({ staged = false, includeDrafts = false, path } = {}) {
      need(!(staged && includeDrafts), "Drafts cannot be staged")
      return own(includeDrafts ? "git.diffDrafts" : "git.diff", { staged, path })
    },
    async pick(items, options = {}) {
      const list = Array.from(items)
      const i = await own("ui.pick", {
        title: options.title || "", items: list.map(v => ({ label: String(v.label), note: v.note || "" })),
      })
      return i === null || i === undefined ? undefined : list[i].value
    },
    async prompt(options) {
      const s = await own("ui.prompt", { title: options.title, value: options.value || "" })
      return s === null ? undefined : s
    },
    async findFiles(query = "") {
      need(typeof query === "string" && !/[\r\n\0]/.test(query), "Use a single line for the file query")
      return own("project.findFiles", { query })
    },
    async searchText(query, options = {}) {
      need(typeof query === "string" && query.length && !/[\r\n\0]/.test(query), "Search for a nonempty single line")
      const { regex, ignoreCase, wholeWord, folder } = options
      const advanced = regex || ignoreCase || wholeWord || folder
      const method = options.includeDrafts === true ? "project.searchDrafts" : "project.searchText"
      return own(advanced ? method + "Options" : method, { query, regex, ignoreCase, wholeWord, folder })
    },
    gitChanges: () => own("git.changes"),
    listTabs: () => own("documents.listTabs"),
    async newDraft(text) {
      need(typeof text === "string" && !text.includes("\0"), "Expected text without NUL")
      return own("documents.newDraft", { text })
    },
    async insertSnippet(text) {
      need(typeof text === "string" && !text.includes("\0"), "Expected text without NUL")
      return own("documents.insertSnippet", { text })
    },
    open: (path, position) => own("project.open", { path, position }),
    showDiff: ({ id, title, files }) => own("ui.showDiff", { id, title, files }),
    async showPage({ title, markdown, actions, tab }) {
      if (tab !== undefined) {
        need(tab && typeof tab.path === "string" && tab.path && (tab.refresh === undefined || native.declared(tab.refresh)), "Provide a tab path and an optional declared refresh command")
        tab = { path: tab.path, refresh: tab.refresh }
      }
      if (actions !== undefined) {
        need(Array.isArray(actions) && actions.length <= 20, "Provide at most 20 actions")
        for (const a of actions) {
          need(typeof a.label === "string" && a.label.trim() && (a.command ? native.declared(a.command) && !a.path : !!a.path), "Provide a label and a declared command or project path")
        }
      }
      return own(actions || tab ? "ui.actionPage" : "ui.showPage", { title: String(title), markdown: String(markdown), actions, tab })
    },
    async showView(id) {
      need(typeof id === "string" && native.declaredView(id), `Declare the view "${id}" in quack.json`)
      await own("ui.showView", { view: id })
    },
    openExternal: url => own("ui.openExternal", { url: String(url) }),
    async signIn(id, options = {}) {
      declaredAccount(id)
      return (await own("accounts.signIn", { account: id, server: options.server || "" })) || undefined
    },
    async send(url, options) {
      const { method = "POST", headers = {}, body = "", account, summary = "" } = options
      declaredAccount(account)
      const r = await own("http.send", { url: String(url), method, headers, body, account, summary: String(summary) })
      return r ? response(r) : undefined
    },
    async checkout({ remote, ref, branch }) { await own("git.checkout", { remote, ref, branch }) },
    async select(selection) {
      const list = Array.isArray(selection) ? selection : [selection]
      need(list.length > 0 && list.every(v => v && v.start && v.end), "Pass a range or a list of ranges")
      const at = p => ({ line: p.line, character: p.character })
      await own("documents.select", { selections: list.map(v => ({ start: at(v.start), end: at(v.end) })) })
    },
    async run(command) {
      const denied = native.quackCommand(String(command))
      if (denied) throw new QuackError(denied.code, denied.message)
      await own("quack.run", { command })
    },
    async prepareRun(reset = false) {
      const result = await own("quack.prepareRun", { reset: !!reset })
      if (!result) throw new QuackError("Cancelled", "Run cancelled")
      return result
    },
    format: action => own("quack.format", { action }),
    async exec(program, target, options) {
      const args = Array.isArray(target) ? target : undefined
      if (args) {
        need(typeof program === "string" && args.every(x => typeof x === "string"), "Expected executable and string arguments")
        target = undefined
      }
      const denied = native.program(String(program), stringifyJSON(args ?? target ?? null))
      if (denied) throw new QuackError(denied.code, denied.message)
      const onLines = options?.onLines
      if (onLines !== undefined) need(typeof onLines === "function" && !options.output, "Pass onLines or output")
      let r = await own("quack.exec", { program, args, target, output: options?.output, stream: !!onLines })
      while (r?.stream) {
        const stream = r.stream
        try {
          await onLines(r.text)
        } catch (e) {
          await own("quack.readOutput", { stream, stop: true }).catch(() => {})
          throw e
        }
        r = await own("quack.readOutput", { stream })
      }
      if (!r) throw new QuackError("Cancelled", "The user didn't enter a command")
      return r
    },
    async reviewPush() { await own("git.reviewPush", {}) },
  }
}

return {
  modules: { quack: { commands, views, webviews, inlineHints, accounts, documents, git, project, http, storage, ui, QuackError } },
  globals,
  hasHints: () => !!hintProvider,
  missing: (kind, ids) => ids.filter(id => !(kind === "command" ? handlers : kind === "webview" ? webProviders : providers).has(id)),
  abort(id) { const s = running.get(id); if (s) s._abort() },
  async run(id, method, text) {
    const q = parseJSON(text)
    const handler = method === "inlineHints" ? hintProvider
      : method === "webviews.message" ? webProviders.get(q.view)
      : method === "run" ? handlers.get(q.command) : providers.get(q.view)
    if (!handler) throw new QuackError("NotFound", `The extension has no handler for "${q.command || q.view || method}"`)
    const signal = new AbortSignal()
    running.set(id, signal)
    try {
      switch (method) {
        case "webviews.message": {
          if (q.action === "reopen") {
            await context(id, signal).showWebView(q.view, { location: q.location })
            break
          }
          const view = webInstance(q.instance)
          if (q.action === "ready") {
            setVisible(view, q.visible)
            if (handler.onOpen) await handler.onOpen(context(id, signal), view)
          } else await handler.onMessage(context(id, signal), view, q.payload)
          break
        }
        case "inlineHints": return await provideHints(handler, id, q.hint, signal)
        case "run": await handler.run(context(id, signal, q.target)); break
        case "items": {
          const items = rows(await handler.items({ signal }, q.item))
          if (q.item || !handler.buttons) return stringifyJSON(items)
          const denied = native.permitted("view.buttons")
          if (denied) throw new QuackError(denied.code, denied.message)
          const list = handler.buttons()
          need(Array.isArray(list) && list.length <= 12, "Use up to 12 view buttons")
          const buttons = list.map(({ command, icon, tooltip, disabled }) => {
            need(native.declared(command) && icons.includes(icon), "Use a declared command and a known icon")
            return { command, icon, tooltip, disabled: !!disabled }
          })
          return stringifyJSON({ items, buttons })
        }
        case "open": if (handler.open) await handler.open(context(id, signal), q.item); break
        case "action":
          if (!handler.action) throw new QuackError("NotFound", `The view "${q.view}" has no action function`)
          await handler.action(context(id, signal), q.item, q.action)
      }
      return ""
    } finally { running.delete(id); signal._abort() }
  },
  event(name, data) {
    if (name === "webviews.visibility") {
      setVisible(webInstances.get(data.instance), data.visible)
      return
    }
    if (name === "webviews.dispose") {
      const view = webInstances.get(data)
      if (view) viewLifetimes.get(view)._abort()
      return
    }
    for (const f of listeners[name]) {
      try {
        const p = f(data)
        if (p && typeof p.then === "function") p.then(undefined, e => console.error(e))
      } catch (e) { console.error(e) }
    }
  },
}
