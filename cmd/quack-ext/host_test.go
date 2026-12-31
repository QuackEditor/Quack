package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/extensions/sdk"
	"github.com/QuackEditor/Quack/internal/extbridge"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

const testManifest = `{"id":"test.ext","name":"Test","version":"1.0.0","api":1,"main":"src/main.ts",
	"commands":{"go":{"title":"Go"},"other":{"title":"Other"}},"views":{"list":{"title":"List"}},
	"permissions":{"documents":"read","project":"read","hosts":["api.example.com","cdn.example.com"]}}`

func extension(t *testing.T, manifest string, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files["quack.json"] = manifest
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		must(t, os.MkdirAll(filepath.Dir(path), 0o755))
		must(t, os.WriteFile(path, []byte(text), 0o644))
	}
	return dir
}

// The window's side of a host.
type window struct {
	t    *testing.T
	in   io.WriteCloser
	got  chan extbridge.Message
	done chan error
	root string
	dir  string
	next uint64
}

func open(t *testing.T, source string) *window {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	compileApart = func(_ context.Context, dir, entry, out string) error {
		b, err := compile(dir, entry)
		if err != nil {
			return err
		}
		return replaceFile(out, b)
	}
	return connect(t, extension(t, testManifest, map[string]string{"src/main.ts": source}), t.TempDir())
}

func openHostAgain(t *testing.T, w *window) *window { return connect(t, w.dir, w.root) }

func connect(t *testing.T, dir, root string) *window {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	w := &window{t: t, in: inW, got: make(chan extbridge.Message, 100), done: make(chan error, 1), root: root, dir: dir}
	go func() { w.done <- newHost(outW).serve(inR); outW.Close() }()
	go func() {
		r := extbridge.NewReader(outR)
		for {
			m, err := r.Next()
			if err != nil {
				close(w.got)
				return
			}
			w.got <- m
		}
	}()
	t.Cleanup(func() { inW.Close() })
	return w
}

func (w *window) send(m extbridge.Message) {
	b, err := extbridge.Encode(m)
	must(w.t, err)
	_, err = w.in.Write(b)
	must(w.t, err)
}

func (w *window) run(command string) uint64 {
	w.next++
	w.send(extbridge.Message{ID: w.next, Kind: extbridge.Call, Extension: "test.ext", Method: "run",
		Data: extbridge.Data(extbridge.Run{Dir: w.dir, Root: w.root, Command: command})})
	return w.next
}

func (w *window) receive() extbridge.Message {
	w.t.Helper()
	select {
	case m := <-w.got:
		return m
	case <-time.After(8 * time.Second):
		w.t.Fatal("no message from the host")
	}
	panic("unreachable")
}

// Answer notices and return their text, until the run ends.
func (w *window) finish(id uint64) (notices []string, err *extbridge.Error) {
	w.t.Helper()
	for {
		m := w.receive()
		if m.Kind == extbridge.Reply && m.ID == id {
			return notices, m.Error
		}
		if m.Method == "ui.notify" {
			var n extbridge.Notice
			must(w.t, json.Unmarshal(m.Data, &n))
			notices = append(notices, n.Text)
			w.send(extbridge.Message{ID: m.ID, Kind: extbridge.Reply})
		}
	}
}

func (w *window) expect(command string, want ...string) {
	w.t.Helper()
	got, err := w.finish(w.run(command))
	if err != nil || !slices.Equal(got, want) {
		w.t.Fatalf("got %q, %v, want %q", got, err, want)
	}
}

func program(body string) string {
	return `import { commands, documents, http, project, storage, ui, QuackError } from "quack"
export function activate() {
  commands.register("go", { async run(ctx) {` + body + `} })
  commands.register("other", { run: () => ui.notify("other") })
}
`
}

func TestLanguageFeatures(t *testing.T) {
	w := open(t, program(`
		async function* count() { for (let i = 0; i < 3; i++) { await null; yield i } }
		class Box<T> { #v: T; constructor(v: T) { this.#v = v } get v() { return this.#v } }
		let sum = 0
		for await (const n of count()) sum += n
		await new Promise<void>(done => setTimeout(done, 5))
		await ui.notify(sum + " " + new Box("x").v + " " + ([] as string[])[0]?.length)`))
	w.expect("go", "3 x undefined")
	w.expect("other", "other")
}

func TestStorageStays(t *testing.T) {
	w := open(t, program(`
		const n = (await storage.get<number>("n")) ?? 0
		await storage.set("n", n + 1)
		if (n === 2) await storage.remove("n")
		await ui.notify("n " + n)`))
	for _, want := range []string{"n 0", "n 1", "n 2", "n 0"} {
		w.expect("go", want)
	}
}

func TestPrivateStorageAcrossHosts(t *testing.T) {
	a := open(t, program(`
		const n = (await storage.get<number>("count")) ?? 0
		const p = (await storage.project.get<number>("count")) ?? 0
		await storage.set("count", n + 1)
		await storage.project.set("count", p + 1)
		await ui.notify(n + " " + p)`))
	manifest := strings.Replace(testManifest, `"api":1`, `"api":3`, 1)
	must(t, os.WriteFile(filepath.Join(a.dir, "quack.json"), []byte(manifest), 0600))
	b := connect(t, a.dir, t.TempDir())
	check := func(w *window, private bool, want string) {
		t.Helper()
		got, err := w.finish(w.call("run", extbridge.Run{Command: "go", PrivateStorage: private}))
		if err != nil || len(got) != 1 || got[0] != want {
			t.Fatalf("private=%t: got %q, %v, want %q", private, got, err, want)
		}
	}
	// Each switch starts a fresh host. Only the default namespace changes.
	check(a, false, "0 0")
	check(openHostAgain(t, a), true, "0 1")
	check(b, true, "0 0")
	check(openHostAgain(t, b), false, "1 1")
	check(openHostAgain(t, a), true, "1 2")
	check(openHostAgain(t, a), false, "2 3")
}

func TestProjectAndDraftGrantsAtRuntime(t *testing.T) {
	const source = `
		const check = async (f: () => Promise<unknown>) => {
			try { await f(); return "ok" }
			catch (e) { return e instanceof QuackError ? e.code : "unexpected" }
		}
		await ui.notify([
			await check(() => project.readFile("sample.txt")),
			await check(() => ctx.listTabs()),
			await check(() => ctx.searchText("sample")),
			await check(() => ctx.searchText("sample", { includeDrafts: true })),
			await check(() => ctx.searchText("sample", { includeDrafts: true, folder: "src" })),
		].join(" "))`
	for _, tc := range []struct {
		name        string
		permissions extbridge.Permissions
		calls       []string
		want        string
	}{
		{"neither", extbridge.Permissions{}, nil,
			"PermissionDenied PermissionDenied PermissionDenied PermissionDenied PermissionDenied"},
		{"saved only", extbridge.Permissions{Project: "read"}, []string{"project.searchText"},
			"ok PermissionDenied ok PermissionDenied PermissionDenied"},
		{"drafts only", extbridge.Permissions{Documents: "edit"}, []string{"documents.listTabs"},
			"PermissionDenied ok PermissionDenied PermissionDenied PermissionDenied"},
		{"both", extbridge.Permissions{Project: "read", Documents: "read"},
			[]string{"documents.listTabs", "project.searchText", "project.searchDrafts", "project.searchDraftsOptions"},
			"ok ok ok ok ok"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := open(t, program(source))
			manifest, err := extbridge.ParseManifest([]byte(testManifest))
			must(t, err)
			manifest.API, manifest.Permissions = 4, tc.permissions
			must(t, os.WriteFile(filepath.Join(w.dir, "quack.json"), extbridge.Data(manifest), 0600))
			must(t, os.WriteFile(filepath.Join(w.root, "sample.txt"), []byte("sample"), 0600))
			id := w.call("run", extbridge.Run{Command: "go", Allowed: manifest.Digest()})
			for _, method := range tc.calls {
				m := w.receive()
				if m.Kind != extbridge.Call || m.Method != method {
					t.Fatalf("got %s, error %v, want %s", m.Method, m.Error, method)
				}
				w.send(extbridge.Message{ID: m.ID, Kind: extbridge.Reply, Data: json.RawMessage(`{"items":[]}`)})
			}
			m := w.receive()
			if m.Method != "ui.notify" {
				t.Fatalf("unexpected call after allowed reads: %s, error %v", m.Method, m.Error)
			}
			var notice extbridge.Notice
			must(t, json.Unmarshal(m.Data, &notice))
			w.send(extbridge.Message{ID: m.ID, Kind: extbridge.Reply})
			if end := w.receive(); end.Kind != extbridge.Reply || end.ID != id || end.Error != nil || notice.Text != tc.want {
				t.Fatalf("got %q, error %v, want %q", notice.Text, end.Error, tc.want)
			}
		})
	}
}

func TestProjectFileReadLimits(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "sample.txt")
	for _, tc := range []struct {
		name string
		data []byte
		code string
	}{
		{"empty", nil, ""},
		{"exact UTF-8 byte limit", bytes.Repeat([]byte("🦆"), extbridge.MaxText/4), ""},
		{"over limit", bytes.Repeat([]byte("x"), extbridge.MaxText+1), extbridge.TooLarge},
		{"invalid UTF-8", []byte{'a', 0xff}, extbridge.InvalidArgument},
	} {
		t.Run(tc.name, func(t *testing.T) {
			must(t, os.WriteFile(path, tc.data, 0600))
			v, err := readProjectFile(root, json.RawMessage(`{"path":"sample.txt"}`))
			if tc.code == "" {
				must(t, err)
				if v != string(tc.data) {
					t.Fatal("file content changed")
				}
			} else if err == nil || extbridge.AsError(err).Code != tc.code || v != nil {
				t.Fatalf("expected %s without partial data, got %v", tc.code, err)
			}
		})
	}
}

func TestProjectFiles(t *testing.T) {
	w := open(t, program(`
		const code = async (p: string) => { try { return await project.readFile(p) } catch (e) { return e instanceof QuackError ? e.code : String(e) } }
		await ui.notify([await code("a.txt"), await code("none"), await code("../x"), await code("link"), await code(".")].join(" "))`))
	must(t, os.WriteFile(filepath.Join(w.root, "a.txt"), []byte("hé"), 0o600))
	secret := filepath.Join(t.TempDir(), "secret")
	must(t, os.WriteFile(secret, []byte("secret"), 0o600))
	must(t, os.Symlink(secret, filepath.Join(w.root, "link")))
	w.expect("go", "hé NotFound InvalidArgument Failed InvalidArgument")
}

func TestErrorsUseSourceLines(t *testing.T) {
	w := open(t, program("\n\n    throw new Error('oops')"))
	_, err := w.finish(w.run("go"))
	if err == nil || !strings.Contains(err.Message, "oops") || !strings.Contains(err.Message, "src/main.ts:5:") {
		t.Fatal(err)
	}
	w.expect("other", "other") // still works
}

func TestLongCallbackStopsOnlyItsExtension(t *testing.T) {
	w := open(t, program(`await ui.notify("start"); for (;;) {}`))
	start := time.Now()
	_, err := w.finish(w.run("go"))
	if err == nil || !strings.Contains(err.Message, "over a second") || time.Since(start) > 5*time.Second {
		t.Fatal(err, time.Since(start))
	}
	w.expect("other", "other") // in a new engine
}

func TestCancelRun(t *testing.T) {
	w := open(t, program(`
		ctx.signal.onAbort(() => ui.notify("aborted"))
		await ctx.pick([{ label: "a", value: 1 }])`))
	id := w.run("go")
	m := w.receive()
	if m.Method != "ui.pick" {
		t.Fatal(m)
	}
	w.send(extbridge.Message{ID: id, Kind: extbridge.Cancel})
	cancelled, aborted := false, false
	for range 3 {
		switch r := w.receive(); {
		case r.Kind == extbridge.Cancel && r.ID == m.ID:
			cancelled = true
		case r.Method == "ui.notify":
			aborted = true
		case r.Kind == extbridge.Reply && r.ID == id:
			if r.Error == nil || r.Error.Code != extbridge.Cancelled {
				t.Fatal(r.Error)
			}
		}
	}
	if !cancelled || !aborted {
		t.Fatal("cancelled", cancelled, "aborted", aborted)
	}
}

func TestReactivateRestoresListenersWithoutRunningCommands(t *testing.T) {
	w := open(t, `import { commands, documents, ui } from "quack"
export function activate() {
  documents.onDidSave(e => ui.notify("saved " + e.path))
  commands.register("go", { run: () => ui.notify("replayed") })
}`)
	w.send(extbridge.Message{ID: 1, Kind: extbridge.Call, Extension: "test.ext", Method: extbridge.Reactivate,
		Data: extbridge.Data(extbridge.Run{Dir: w.dir, Root: w.root, Command: "go"})})
	if notices, err := w.finish(1); err != nil || len(notices) != 0 {
		t.Fatal(notices, err)
	}
	w.send(extbridge.Message{Kind: extbridge.Event, Method: "save", Data: extbridge.Data(map[string]string{"path": "x.go"})})
	if m := w.receive(); !strings.Contains(string(m.Data), "saved x.go") {
		t.Fatal(string(m.Data))
	}
}

func TestEventsAndPermissions(t *testing.T) {
	w := open(t, `import { commands, documents, ui } from "quack"
export function activate() {
  documents.onDidSave(e => ui.notify("saved " + e.path))
  commands.register("go", { async run() { try { await documents.edit("a", "1", []) } catch (e) { await ui.notify((e as { code: string }).code) } } })
  commands.register("other", { run() {} })
}`)
	w.expect("go", "PermissionDenied")
	w.send(extbridge.Message{Kind: extbridge.Event, Method: "save", Data: extbridge.Data(map[string]string{"path": "x.go"})})
	if m := w.receive(); !strings.Contains(string(m.Data), "saved x.go") {
		t.Fatal(string(m.Data))
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRequests(t *testing.T) {
	old := transport
	defer func() { transport = old }()
	var leaked []string
	transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		answer := func(status int, header, value, body string) *http.Response {
			return &http.Response{StatusCode: status, Header: http.Header{header: {value}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}
		}
		switch r.URL.String() {
		case "https://api.example.com/ok":
			return answer(200, "X-Test", "yes", `{"a":[1]}`), nil
		case "https://api.example.com/cdn":
			return answer(302, "Location", "https://cdn.example.com/file", ""), nil
		case "https://cdn.example.com/file":
			leaked = append(leaked, r.Header.Get("X-Token"))
			return answer(200, "X-Test", "", "file"), nil
		case "https://api.example.com/evil":
			return answer(302, "Location", "https://evil.example.net/", ""), nil
		case "https://api.example.com/big":
			return answer(200, "X-Test", "", strings.Repeat("x", maxResponse+1)), nil
		}
		t.Errorf("unexpected request %s", r.URL)
		return nil, io.EOF
	})
	w := open(t, program(`
		const get = async (url: string) => { try { const r = await http.fetch(url, { headers: { "X-Token": "secret" } }); return r.status + (r.headers["x-test"] ?? "") + await r.text() } catch (e) { return (e as { code: string }).code } }
		const list: string[] = []
		for (const u of ["https://api.example.com/ok", "https://api.example.com/cdn", "https://api.example.com/evil", "https://api.example.com/big",
			"http://api.example.com/ok", "https://other.example.com/", "https://api.example.com:444/ok", "https://a:b@api.example.com/ok"]) list.push(await get(u))
		await ui.notify(list.join(" "))`))
	w.expect("go", `200yes{"a":[1]} 200file PermissionDenied TooLarge PermissionDenied PermissionDenied PermissionDenied PermissionDenied`)
	if !slices.Equal(leaked, []string{""}) {
		t.Fatalf("a redirect took the headers to another host: %q", leaked)
	}
}

func (w *window) call(method string, q extbridge.Run) uint64 {
	w.next++
	q.Dir, q.Root = w.dir, w.root
	w.send(extbridge.Message{ID: w.next, Kind: extbridge.Call, Extension: "test.ext", Method: method, Data: extbridge.Data(q)})
	return w.next
}

func TestHostReplyEncodingError(t *testing.T) {
	var out bytes.Buffer
	h := newHost(&out)
	r := extbridge.NewReader(&out)
	for _, data := range []json.RawMessage{json.RawMessage("{"), extbridge.Data(strings.Repeat("x", extbridge.MaxMessage))} {
		must(t, h.send(extbridge.Message{ID: 7, Kind: extbridge.Reply, Method: extbridge.ListItems, Data: data}))
		reply, err := r.Next()
		must(t, err)
		if reply.ID != 7 || reply.Kind != extbridge.Reply || reply.Method != extbridge.ListItems || reply.Error == nil || len(reply.Data) != 0 {
			t.Fatal(reply)
		}
	}
}

func TestViews(t *testing.T) {
	w := open(t, `import { commands, ui, views } from "quack"
export function activate() {
  commands.register("go", { run: ctx => ctx.showView("list") })
  commands.register("other", { run: () => ui.setStatus({ text: "3", command: "go" }) })
  views.register("list", {
    items(ctx, parent) {
      if (parent === "bad") return [{ id: "a", label: "" }, { id: "a", label: "" }]
      if (parent === "icon") return [{ id: "a", label: "", icon: "nope" as "file" }]
      return parent ? [{ id: parent + "/1", label: "One" }] : [{ id: "top", label: "Top", note: "2", icon: "folder", color: "blue", expandable: true, menu: [{ id: "x", label: "X" }] }]
    },
    open: (ctx, item) => ctx.showPage({ title: item, markdown: "# Hi\n\nSome **bold** [link](https://example.com/a)" }),
    action: (ctx, item, action) => ui.notify(item + action),
  })
}`)
	list := func(parent string) (string, *extbridge.Error) {
		m := w.reply(w.call(extbridge.ListItems, extbridge.Run{View: "list", Item: parent}))
		return string(m.Data), m.Error
	}
	if s, err := list(""); err != nil || s != `[{"id":"top","label":"Top","note":"2","icon":"folder","color":"blue","expandable":true,"menu":[{"id":"x","label":"X"}]}]` {
		t.Fatal(s, err)
	}
	if s, err := list("top"); err != nil || !strings.Contains(s, "top/1") {
		t.Fatal(s, err)
	}
	for _, parent := range []string{"bad", "icon"} {
		if _, err := list(parent); err == nil || err.Code != extbridge.InvalidArgument {
			t.Fatal(parent, err)
		}
	}
	id := w.call(extbridge.OpenItem, extbridge.Run{View: "list", Item: "top"})
	m := w.receive()
	var p extbridge.Page
	must(t, json.Unmarshal(m.Data, &p))
	if m.Method != "ui.showPage" || p.Run != id || p.Title != "top" ||
		len(p.Blocks) != 3 || p.Blocks.IndexText() != "Hi\n\nSome bold link" || p.Blocks[0].Kind != "heading" ||
		len(p.Blocks[2].Parts) != 4 || !p.Blocks[2].Parts[1].Bold() || p.Blocks[2].Parts[3].URL != "https://example.com/a" {
		t.Fatalf("%s %+v", m.Method, p)
	}
	w.send(extbridge.Message{ID: m.ID, Kind: extbridge.Reply})
	w.reply(id)
	if got, err := w.finish(w.call(extbridge.RunAction, extbridge.Run{View: "list", Item: "top", Action: "x"})); err != nil || !slices.Equal(got, []string{"topx"}) {
		t.Fatal(got, err)
	}
	for command, want := range map[string]string{"go": `"view":"list"`, "other": `{"command":"go","text":"3"}`} {
		id := w.run(command)
		if m := w.receive(); !strings.Contains(string(m.Data), want) {
			var v any
			json.Unmarshal(m.Data, &v)
			if string(extbridge.Data(v)) != want {
				t.Fatal(string(m.Data))
			}
			w.send(extbridge.Message{ID: m.ID, Kind: extbridge.Reply})
		} else {
			w.send(extbridge.Message{ID: m.ID, Kind: extbridge.Reply})
		}
		w.reply(id)
	}
}

// The reply to a call.
func (w *window) reply(id uint64) extbridge.Message {
	w.t.Helper()
	for {
		if m := w.receive(); m.Kind == extbridge.Reply && m.ID == id {
			return m
		}
	}
}

func TestPageLimit(t *testing.T) {
	if _, err := renderPage(extbridge.Data(map[string]string{"markdown": strings.Repeat("x", extbridge.MaxPage+1)})); err == nil {
		t.Fatal("accepted")
	}
}

func TestViewFakes(t *testing.T) {
	dir := extension(t, testManifest, map[string]string{"src/main.ts": `import { commands, ui, views } from "quack"
export function activate(): void {
  commands.register("go", { run: ctx => ctx.showView("list") })
  commands.register("other", { run: () => ui.setStatus({ text: "3", command: "go" }) })
  views.register("list", {
    items: (_, parent) => parent ? [] : [{ id: "a", label: "A" }],
    open: (ctx, item) => ctx.showPage({ title: item, markdown: "*x*" }),
    action: () => views.refresh("list"),
  })
}`, "src/main.test.ts": `import { assert, editor, items, openItem, run, runAction, test } from "quack/test"
test("view", async () => {
  assert.equal((await items("list")).map(v => v.label), ["A"])
  assert.equal((await items("list", "a")).length, 0)
  await openItem("list", "a")
  assert.equal(editor.pages, [{ title: "a", markdown: "*x*" }])
  await runAction("list", "a", "x")
  assert.equal(editor.refreshed, ["list"])
  await run("go")
  assert.equal(editor.view, "list")
  await run("other")
  assert.equal(editor.status, { text: "3", command: "go" })
})`})
	config, err := sdk.Template.ReadFile("template/tsconfig.json")
	must(t, err)
	must(t, os.WriteFile(filepath.Join(dir, "tsconfig.json"), config, 0o600))
	must(t, writeTypes(dir))
	if r := check(dir); len(r.Problems) != 0 {
		t.Fatal(r.Problems)
	}
	if r := runTests(dir); len(r.Tests) != 1 || !r.Tests[0].OK {
		t.Fatalf("%+v", r)
	}
}

func TestBrokenInput(t *testing.T) {
	for name, line := range map[string]string{"not JSON": "nope\n", "too long": strings.Repeat("x", extbridge.MaxMessage+1) + "\n"} {
		if err := newHost(io.Discard).serve(strings.NewReader(line)); err == nil {
			t.Error(name)
		}
	}
	if err := newHost(io.Discard).serve(strings.NewReader("")); err != nil {
		t.Error(err)
	}
}

func TestMemoryLimit(t *testing.T) {
	limit, stop := overLimit, outOfMemory
	defer func() { overLimit, outOfMemory = limit, stop }()
	hit := make(chan bool, 1)
	overLimit = func() bool { return true }
	outOfMemory = func() {
		select {
		case hit <- true:
		default:
		}
	}
	m, err := extbridge.ParseManifest([]byte(testManifest))
	must(t, err)
	x := newMachine(m, "", nil, func(string, string) {})
	x.guard(func() error {
		_, err := x.vm.RunScript("test", "for (let i = 0, t = Date.now(); Date.now() - t < 200; i++);")
		return err
	})
	select {
	case <-hit:
	default:
		t.Fatal("the memory was not checked")
	}
}

func TestImports(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "outside.ts")
	must(t, os.WriteFile(outside, []byte("export const x = 1"), 0o600))
	for name, want := range map[string]string{
		`import "fs"`:                       `Cannot import "fs"`,
		`import "../../secret"`:             "secret",
		`import { x } from "./link"; x`:     "outside the extension",
		`let x: = 1`:                        "main.ts:1:",
		`import "` + outside + `"`:          "Cannot import",
		`import v from "./data.json"; v`:    "",
		`import { y } from "./lib/a.js"; y`: "",
	} {
		dir := extension(t, testManifest, map[string]string{"src/main.ts": name, "src/data.json": "{}", "src/lib/a.js": "export const y = 1"})
		must(t, os.Symlink(outside, filepath.Join(dir, "src/link.ts")))
		_, err := compile(dir, "src/main.ts")
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestCacheFollowsSources(t *testing.T) {
	dir := extension(t, testManifest, map[string]string{"src/main.ts": "1"})
	key := func() string { k, err := sourceKey(dir); must(t, err); return k }
	first := key()
	if key() != first {
		t.Fatal("not stable")
	}
	must(t, os.WriteFile(filepath.Join(dir, "src/main.ts"), []byte("2"), 0o600))
	if key() == first {
		t.Fatal("an edit kept the old build")
	}
}

func TestManifest(t *testing.T) {
	for _, change := range [][2]string{
		{`"test.ext"`, `"Test"`}, {`"test.ext"`, `"../x.y"`}, {`"1.0.0"`, `"1"`}, {`"api":1`, `"api":` + strconv.Itoa(extbridge.API+1)}, {`src/main.ts`, `../main.ts`},
		{`"project":"read"`, `"project":"write"`}, {`"hosts"`, `"host"`}, {`cdn.example.com`, `*.example.com`}, {`"title":"Go"`, `"title":""`},
	} {
		text := strings.Replace(testManifest, change[0], change[1], 1)
		if _, err := extbridge.ParseManifest([]byte(text)); err == nil {
			t.Error("accepted", change[1])
		}
	}
	m, err := extbridge.ParseManifest([]byte(testManifest))
	must(t, err)
	p := m.Permissions
	digest := p.Digest()
	slices.Reverse(p.Hosts)
	if p.Digest() != digest {
		t.Error("the order of hosts matters")
	}
	p.Documents = "edit"
	if p.Digest() == digest {
		t.Error("a new permission keeps the approval")
	}
}

func TestTemplate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "My Ext")
	must(t, create(dir))
	workflow, err := os.ReadFile(filepath.Join(dir, ".github", "workflows", "release.yml"))
	must(t, err)
	if !regexp.MustCompile(`(?m)^ +uses: QuackEditor/extensions/\.github/workflows/release\.yml@[a-f0-9]{40}\r?$`).Match(workflow) {
		t.Fatal("expected a pinned extension release workflow")
	}
	notify, err := os.ReadFile(filepath.Join(dir, ".github", "workflows", "notify.yml"))
	must(t, err)
	if !regexp.MustCompile(`(?m)^ +uses: QuackEditor/extensions/\.github/workflows/notify\.yml@[a-f0-9]{40}\r?$`).Match(notify) {
		t.Fatal("expected a pinned registry notification workflow")
	}
	if create(dir) == nil {
		t.Error("replaced a folder")
	}
	r := check(dir)
	if len(r.Problems) != 0 {
		t.Fatal(r.Problems)
	}
	if findTypeScript(dir) == "" && r.Types != "skipped" || findTypeScript(dir) != "" && r.Types != "passed" {
		t.Fatal(r.Types)
	}
	tests := runTests(dir)
	if tests.print(io.Discard, false) != 0 || len(tests.Tests) != 3 {
		t.Fatalf("%+v", tests)
	}
	nested := filepath.Join(dir, "examples/other")
	must(t, create(nested))
	if tests := runTests(dir); len(tests.Tests) != 3 {
		t.Fatal("ran the tests of another extension", len(tests.Tests))
	}
	must(t, os.WriteFile(filepath.Join(dir, "src/bad.test.ts"), []byte("import {test,run,assert,editor} from 'quack/test'\ntest('bad', async () => {\n  await run('count')\n  assert.equal(editor.notices.length, 5)\n})"), 0o600))
	tests = runTests(dir)
	last := tests.Tests[0]
	if last.OK || !strings.Contains(last.Error, "Want 5") || !strings.Contains(last.Error, "src/bad.test.ts:4") {
		t.Fatalf("%+v", last)
	}
	manifest := filepath.Join(dir, "quack.json")
	b, err := os.ReadFile(manifest)
	must(t, err)
	must(t, os.WriteFile(manifest, []byte(strings.Replace(string(b), `"count":`, `"more": { "title": "More" }, "count":`, 1)), 0o600))
	if r := check(dir); len(r.Problems) != 1 || r.Problems[0].Code != "command" {
		t.Fatal(r.Problems)
	}
}

func TestExtensionWithoutCode(t *testing.T) {
	dir := t.TempDir()
	write := func(files string) {
		must(t, os.WriteFile(filepath.Join(dir, "quack.json"), []byte(`{"id":"a.b","name":"A","version":"1.0.0","api":1,
			"languageServers":{"x":{"title":"X","command":["xls"],"languages":{"x":[`+files+`]}}}}`), 0o600))
	}
	write(`".x"`)
	if r := check(dir); r.print(io.Discard, false) != 0 {
		t.Fatal(r.Problems)
	}
	if r := runTests(dir); r.print(io.Discard, false) != 0 {
		t.Fatal(r.Problems)
	}
	write(`".x", ".py"`)
	if r := check(dir); len(r.Problems) != 1 || !strings.Contains(r.Problems[0].Message, ".py") {
		t.Fatal(r.Problems)
	}
}

// A shell in a linked folder says so in PWD.
func TestLinkedFolder(t *testing.T) {
	base := t.TempDir()
	must(t, create(filepath.Join(base, "real/ext")))
	link := filepath.Join(base, "link")
	if err := os.Symlink(filepath.Join(base, "real"), link); err != nil {
		t.Skip(err)
	}
	t.Chdir(filepath.Join(link, "ext"))
	if r := check("."); len(r.Problems) != 0 {
		t.Fatal(r.Problems)
	}
	if tests := runTests("."); tests.print(io.Discard, false) != 0 {
		t.Fatal(tests.Problems)
	}
}

// extensions/test uses all of the API, so this also runs the fake editor.
func TestFakeSearchPattern(t *testing.T) {
	for _, tc := range []struct {
		query, text       string
		regex, word, fold bool
		want              int
	}{
		{"o.e", "One ONE oneMore éone one🦆one", true, true, true, 4},
		{"o.e", "one O.E", false, false, true, 1},
		{"^x", "xxx", true, false, false, 1},
		{"a*", "💡aa a", true, false, false, 2},
		{"a|ab", "ab ab", true, true, false, 2},
		{"$", "abc", true, false, false, 0},
	} {
		count := testSearchPattern(tc.query, tc.regex, tc.word, tc.fold)
		if count == nil || count(tc.text, 10) != tc.want || count(tc.text, 1) != min(1, tc.want) {
			t.Errorf("unexpected count for %+v", tc)
		}
	}
	if testSearchPattern("[", true, false, false) != nil {
		t.Fatal("accepted invalid expression")
	}
}

func TestAPIExtension(t *testing.T) {
	const dir = "../../extensions/test"
	if r := check(dir); len(r.Problems) != 0 {
		t.Fatal(r.Problems)
	}
	var out strings.Builder
	if runTests(dir).print(&out, false) != 0 {
		t.Fatal(out.String())
	}
	types, err := sdk.Types.ReadFile("quack.d.ts")
	must(t, err)
	public, fake, _ := strings.Cut(string(types), `declare module "quack/test"`)
	used := func(file, text string, members *regexp.Regexp, before string) {
		b, err := os.ReadFile(filepath.Join(dir, "src", file))
		must(t, err)
		for _, m := range members.FindAllStringSubmatch(text, -1) {
			if !regexp.MustCompile(before + m[1] + `\b`).Match(b) {
				t.Errorf("%s doesn't use %s", file, m[1])
			}
		}
	}
	_, ctx, _ := strings.Cut(public, "interface CommandContext {")
	ctx, _, _ = strings.Cut(ctx, "\n  }")
	_, editor, _ := strings.Cut(fake, "const editor: {")
	used("main.ts", ctx, regexp.MustCompile(`(?m)^    (?:readonly )?(\w+)[<(:]`), `ctx\.`)
	used("main.ts", public, regexp.MustCompile(`(?m)^    (?:function|const) (\w+)`), `\.`)
	used("main.test.ts", editor, regexp.MustCompile(`(?m)^    (?:readonly )?(\w+)[<(:]`), `editor\.`)
}

// Every function in quack.d.ts exists in the runtime, and the other way around.
func TestTypesMatchRuntime(t *testing.T) {
	b, err := sdk.Types.ReadFile("quack.d.ts")
	must(t, err)
	text, _, _ := strings.Cut(string(b), `declare module "quack/test"`)
	var want []string
	space := regexp.MustCompile(`(?s)export namespace (\w+) \{(.*?)\n  \}`)
	member := regexp.MustCompile(`(?m)^    (?:function|const) (\w+)`)
	for _, m := range space.FindAllStringSubmatch(text, -1) {
		for _, f := range member.FindAllStringSubmatch(m[2], -1) {
			want = append(want, m[1]+"."+f[1])
		}
	}
	m, err := extbridge.ParseManifest([]byte(testManifest))
	must(t, err)
	x := newMachine(m, "", nil, func(string, string) {})
	must(t, x.load([]byte("exports.activate=()=>{}"), nil))
	var got []string
	quack := property(x.vm, property(x.vm, x.api, "modules").Object(), "quack").Object()
	keys, _ := quack.Keys(x.vm)
	for _, k := range keys {
		if k != "QuackError" {
			methods, _ := property(x.vm, quack, k).Object().Keys(x.vm)
			for _, f := range methods {
				got = append(got, k+"."+f)
			}
		}
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("runtime %q\ntypes   %q", got, want)
	}
	union, _, _ := strings.Cut(text[strings.Index(text, "type QuackCommand ="):], "\n\n")
	var ids []string
	for _, m := range regexp.MustCompile(`"(\w+)"`).FindAllStringSubmatch(union, -1) {
		ids = append(ids, m[1])
	}
	if known := slices.Sorted(maps.Keys(extbridge.QuackCommands)); !slices.Equal(ids, known) {
		t.Fatalf("types %q\nquack %q", ids, known)
	}
	schema, err := sdk.Types.ReadFile("manifest.schema.json")
	must(t, err)
	if list := string(extbridge.Data(ids)); !strings.Contains(strings.ReplaceAll(string(schema), ", ", ","), list) {
		t.Fatal("the schema has other commands")
	}
	codes := regexp.MustCompile(`(?m)^    \| "([A-Z]\w+)"`).FindAllStringSubmatch(text, -1)
	if len(codes) != 11 {
		t.Fatalf("%d error codes", len(codes))
	}
}

func TestProjectStorageIsolation(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	roots := []string{filepath.Join(t.TempDir(), "app"), filepath.Join(t.TempDir(), "app")}
	call := func(id, root, method string) string {
		t.Helper()
		value, err := storeScoped(id, root, method, json.RawMessage(`{"key":"list","value":[42]}`), false)
		must(t, err)
		if value == nil {
			return ""
		}
		return string(value.(json.RawMessage))
	}
	call("test.one", roots[0], "storage.project.set")
	if call("test.one", roots[0], "storage.project.get") != "[42]" || call("test.one", roots[1], "storage.project.get") != "" || call("test.two", roots[0], "storage.project.get") != "" || call("test.one", roots[0], "storage.get") != "" {
		t.Fatal("storage crossed namespaces")
	}
	call("test.one", roots[0], "storage.project.remove")
	if call("test.one", roots[0], "storage.project.get") != "" {
		t.Fatal("value was not removed")
	}
}

func TestProjectPermissionChecks(t *testing.T) {
	for _, tc := range []struct {
		method             string
		project, docs, git string
	}{
		{"project.searchText", "read", "", ""}, {"project.findFiles", "read", "", ""},
		{"project.searchDrafts", "read", "read", ""}, {"git.changes", "read", "", "read"},
		{"documents.listTabs", "", "read", ""}, {"documents.newDraft", "", "edit", ""}, {"documents.insertSnippet", "", "edit", ""},
		{"storage.project.get", "", "", ""}, {"storage.project.set", "", "", ""}, {"storage.project.remove", "", "", ""},
	} {
		p := extbridge.Permissions{Project: tc.project, Documents: tc.docs, Git: tc.git}
		m := machine{manifest: &extbridge.Manifest{API: 3, Permissions: p}}
		must(t, m.allowed(tc.method))
		for _, field := range []*string{&m.manifest.Permissions.Project, &m.manifest.Permissions.Documents, &m.manifest.Permissions.Git} {
			old := *field
			if old == "" {
				continue
			}
			*field = ""
			if old == "edit" {
				*field = "read"
			}
			if m.allowed(tc.method) == nil {
				t.Error("underprivileged call", tc.method)
			}
			*field = old
		}
		m.manifest.API = 2
		if m.allowed(tc.method) == nil {
			t.Error("API 2 accepted", tc.method)
		}
	}
}

func TestAPI5Permissions(t *testing.T) {
	m := machine{manifest: &extbridge.Manifest{API: 5}}
	if m.allowed("ui.setAnnotations") == nil {
		t.Fatal("annotations without document read")
	}
	m.manifest.Permissions.Documents = "read"
	must(t, m.allowed("ui.setAnnotations"))
	m.manifest.API = 4
	if m.allowed("ui.setAnnotations") == nil {
		t.Fatal("annotations with API 4")
	}
}

func TestAPI4Permissions(t *testing.T) {
	for method, p := range map[string]extbridge.Permissions{
		"ui.pickMany": {}, "ui.actionPage": {}, "ui.copyText": {Clipboard: "write"},
		"documents.symbols": {Documents: "read"}, "documents.readSelections": {Documents: "read"},
		"documents.replaceSelections": {Documents: "edit"}, "documents.previewEdits": {Documents: "edit"},
		"project.diagnostics":       {Project: "read", Documents: "read"},
		"project.searchTextOptions": {Project: "read"}, "project.searchDraftsOptions": {Project: "read", Documents: "read"},
		"git.diff": {Project: "read", Git: "read"}, "git.diffDrafts": {Project: "read", Git: "read", Documents: "read"},
	} {
		m := machine{manifest: &extbridge.Manifest{API: 3, Permissions: p}}
		if m.allowed(method) == nil {
			t.Error(method, "accepted with API 3")
		}
		m.manifest.API = 4
		must(t, m.allowed(method))
		v := &m.manifest.Permissions
		for _, field := range []*string{&v.Documents, &v.Git, &v.Project, &v.Clipboard} {
			old := *field
			if old == "" {
				continue
			}
			*field = ""
			if old == "edit" {
				*field = "read"
			}
			if m.allowed(method) == nil {
				t.Error(method, "accepted with insufficient permissions")
			}
			*field = old
		}
	}
}

func TestPageTab(t *testing.T) {
	manifest := strings.Replace(testManifest, `"api":1`, `"api":4`, 1)
	source := program(`await ctx.showPage({title: "Notes", markdown: "# Draft ![duck](duck.png)", tab: {path:"notes.md",refresh:"go"}})`)
	w := connect(t, extension(t, manifest, map[string]string{"src/main.ts": source}), t.TempDir())
	id := w.run("go")
	m := w.receive()
	var p extbridge.Page
	must(t, json.Unmarshal(m.Data, &p))
	if m.Method != "ui.actionPage" || p.Run != id || p.Tab == nil || p.Tab.Path != "notes.md" || p.Tab.Refresh != "go" ||
		len(p.Blocks) != 1 || p.Blocks[0].Kind != "heading" || p.Blocks.IndexText() != "Draft duck" || p.Blocks[0].Parts[1].Image != "duck.png" {
		t.Fatalf("%+v %+v", m, p)
	}
	w.send(extbridge.Message{ID: m.ID, Kind: extbridge.Reply})
	w.reply(id)
}

func TestInlineHintProvider(t *testing.T) {
	w := open(t, `import { inlineHints } from "quack"
export function activate() {
  inlineHints.register({ async provide(ctx) {
    const { beforeLines, beforeCursor, afterCursor, afterLines } = await ctx.readLines({ beforeLines: 1, afterLines: 1 })
    return [{ text: [beforeLines[0], beforeCursor, afterCursor, afterLines[0]].join("|") }, { text: "two\nlines"}]
  }})
 }`)
	const manifest = `{"id":"test.ext","name":"Test","version":"1.0.0","api":6,"main":"src/main.ts","inlineHints":true,"permissions":{"documents":"read"}}`
	if _, err := extbridge.ParseManifest([]byte(strings.Replace(manifest, `"api":6`, `"api":5`, 1))); err == nil {
		t.Fatal("provider allowed with an older API")
	}
	must(t, os.WriteFile(filepath.Join(w.dir, "quack.json"), []byte(manifest), 0600))
	request := func(id uint64) uint64 {
		w.send(extbridge.Message{ID: id, Kind: extbridge.Call, Extension: "test.ext", Method: extbridge.ProvideHints,
			Data: extbridge.Data(extbridge.Run{Root: w.root, Dir: w.dir, Hint: &extbridge.HintRequest{Position: extbridge.Position{Line: 1, Character: 5}}})})
		m := w.receive()
		var q struct {
			Run                     uint64
			BeforeLines, AfterLines int
		}
		if m.Method != "inlineHints.readLines" || json.Unmarshal(m.Data, &q) != nil || q.Run != id || q.BeforeLines != 1 || q.AfterLines != 1 {
			t.Fatalf("read request %+v %v", m, m.Error)
		}
		return m.ID
	}
	returnID := request(1)
	w.send(extbridge.Message{ID: returnID, Kind: extbridge.Reply, Data: extbridge.Data(map[string]string{"prefix": "one\r\na.tab", "suffix": "()\r\ntwo"})})
	m := w.receive()
	var hints []extbridge.InlineHint
	if m.Error != nil || m.ID != 1 || m.Method != extbridge.ProvideHints || json.Unmarshal(m.Data, &hints) != nil || len(hints) != 2 || hints[0].Text != "one|a.tab|()|two" || hints[1].Text != "two\nlines" {
		t.Fatalf("reply %s %v", m.Data, m.Error)
	}
	request(2)
	w.send(extbridge.Message{ID: 2, Kind: extbridge.Cancel})
	if _, err := w.finish(2); err == nil || err.Code != extbridge.Cancelled {
		t.Fatalf("cancelled provider returned %v", err)
	}
	x := machine{manifest: &extbridge.Manifest{API: 6, InlineHints: true}}
	if x.allowed("inlineHints.readLines") == nil {
		t.Fatal("read without permission")
	}
}

func TestInlineHintCancelDuringActivation(t *testing.T) {
	w := open(t, `import { commands, inlineHints, ui } from "quack"
export function activate() {
  let calls = 0
  inlineHints.register({ async provide() { calls++; return [] } })
  commands.register("go", { run: () => ui.notify(String(calls)) })
}`)
	const manifest = `{"id":"test.ext","name":"Test","version":"1.0.0","api":6,"main":"src/main.ts","inlineHints":true,"commands":{"go":{"title":"Go"}}}`
	must(t, os.WriteFile(filepath.Join(w.dir, "quack.json"), []byte(manifest), 0600))
	compile := compileApart
	defer func() { compileApart = compile }()
	resume := make(chan struct{})
	compileApart = func(ctx context.Context, dir, entry, out string) error {
		<-resume
		return compile(ctx, dir, entry, out)
	}
	w.next++
	w.send(extbridge.Message{ID: w.next, Kind: extbridge.Call, Extension: "test.ext", Method: extbridge.ProvideHints,
		Data: extbridge.Data(extbridge.Run{Root: w.root, Dir: w.dir, Hint: &extbridge.HintRequest{}})})
	w.send(extbridge.Message{ID: w.next, Kind: extbridge.Cancel})
	// Writing a second call through the pipe ensures the host processed Cancel.
	next := w.run("go")
	close(resume)
	if _, err := w.finish(1); err == nil || err.Code != extbridge.Cancelled {
		t.Fatalf("cancelled during activation: %v", err)
	}
	if got, err := w.finish(next); err != nil || !slices.Equal(got, []string{"0"}) {
		t.Fatalf("command saw %v provider calls, error %v", got, err)
	}
}

func TestApprovalAfterManifestUpdate(t *testing.T) {
	manifest := strings.Replace(testManifest, `"api":1`, `"api":4`, 1)
	approved, err := extbridge.ParseManifest([]byte(manifest))
	must(t, err)
	for _, tc := range []struct {
		name, before, after string
		review              bool
	}{
		{"version only", "1.0.0", "1.0.1", false},
		{"reordered hosts", `"api.example.com","cdn.example.com"`, `"cdn.example.com","api.example.com"`, false},
		{"new host", "cdn.example.com", "other.example.com", true},
		{"draft editing", `"documents":"read"`, `"documents":"edit"`, true},
		{"clipboard writes", `"project":"read"`, `"project":"read","clipboard":"write"`, true},
		{"native program", `"project":"read"`, `"project":"read","programs":{"version":["example","--version"]}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := open(t, program(`await ui.notify("ran")`))
			updated := strings.Replace(manifest, tc.before, tc.after, 1)
			must(t, os.WriteFile(filepath.Join(w.dir, "quack.json"), []byte(updated), 0600))
			m, err := extbridge.ReadInstalledManifest(w.dir)
			must(t, err)
			run := func(host *window, grant string) ([]string, *extbridge.Error) {
				return host.finish(host.call("run", extbridge.Run{Command: "go", Allowed: grant}))
			}
			got, failure := run(w, approved.Digest())
			if tc.review {
				if len(got) != 0 || failure == nil || !strings.Contains(failure.Message, "other permissions") {
					t.Fatalf("old approval: notices %q, error %v", got, failure)
				}
				got, failure = run(openHostAgain(t, w), m.Digest())
			}
			if failure != nil || !slices.Equal(got, []string{"ran"}) {
				t.Fatalf("valid approval: notices %q, error %v", got, failure)
			}
		})
	}
}

func TestWebViewEntryContents(t *testing.T) {
	dir := t.TempDir()
	m := &extbridge.Manifest{WebViews: map[string]extbridge.WebView{"page": {Entry: "page.html"}}}
	request := extbridge.Data(map[string]string{"view": "page", "html": "ignored"})
	for _, tc := range []struct {
		name  string
		data  []byte
		valid bool
	}{
		{"empty", nil, true},
		{"packaged", []byte("<body>🦆</body>"), true},
		{"at limit", bytes.Repeat([]byte("x"), extbridge.MaxText), true},
		{"over limit", bytes.Repeat([]byte("x"), extbridge.MaxText+1), false},
		{"invalid UTF-8", []byte{0xff}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			must(t, os.WriteFile(filepath.Join(dir, "page.html"), tc.data, 0600))
			b, err := webEntry(dir, m, request)
			if !tc.valid {
				if b != nil || err == nil || extbridge.AsError(err).Code != extbridge.InvalidArgument {
					t.Fatalf("invalid entry produced %d bytes, error %v", len(b), err)
				}
				return
			}
			must(t, err)
			var page struct{ HTML []byte }
			must(t, json.Unmarshal(b, &page))
			want := tc.data
			if len(want) == 0 {
				want = []byte("<body></body>")
			}
			if !bytes.Equal(page.HTML, want) {
				t.Fatal("returned content did not match the packaged page")
			}
		})
	}
}

func TestWebViewPermissions(t *testing.T) {
	const raw = `{"id":"test.chat","name":"Chat","version":"1.0.0","api":7,"main":"chat.ts","commands":{"show":{"title":"Show"}},"webviews":{"chat":{"entry":"chat.html","title":"Chat"}},"permissions":{"processes":{"agent":["example","serve"]}}}`
	m, err := extbridge.ParseManifest([]byte(raw))
	must(t, err)
	for _, bad := range []string{strings.Replace(raw, `"api":7`, `"api":6`, 1), strings.Replace(raw, "chat.html", "../chat.html", 1), strings.Replace(raw, "example", "/bin/example", 1)} {
		if _, err := extbridge.ParseManifest([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	digest := m.Digest()
	m.Permissions.Processes["agent"][1] = "different"
	if m.Digest() == digest {
		t.Fatal("changed program retained its grant")
	}
	m.Permissions.Processes["agent"][1] = "serve"
	m.WebViews["chat"] = extbridge.WebView{Title: "Chat", Entry: "other.html"}
	if m.Digest() == digest {
		t.Fatal("changed WebView retained its grant")
	}
	dir := t.TempDir()
	req := extbridge.Data(map[string]string{"view": "chat"})
	if _, err := webEntry(dir, m, req); err == nil {
		t.Fatal("missing entry")
	}
	outside := filepath.Join(t.TempDir(), "other.html")
	must(t, os.WriteFile(outside, []byte("outside"), 0600))
	if os.Symlink(outside, filepath.Join(dir, "other.html")) == nil {
		if _, err := webEntry(dir, m, req); err == nil {
			t.Fatal("followed symlink outside the extension")
		}
	}
}

func TestBackgroundPermissions(t *testing.T) {
	const raw = `{"id":"test.chat","name":"Chat","version":"1.0.0","api":9,"main":"chat.ts","commands":{"show":{"title":"Show"}},"webviews":{"chat":{"entry":"chat.html","title":"Chat"}},"permissions":{"processes":{"agent":["example","serve"]},"backgroundProcesses":{"agent":"src/worker.ts"}}}`
	m, err := extbridge.ParseManifest([]byte(raw))
	must(t, err)
	for _, bad := range []string{
		strings.Replace(raw, `"api":9`, `"api":8`, 1),
		strings.Replace(raw, `"agent":[`, `"other":[`, 1),
		strings.Replace(raw, "src/worker.ts", "../worker.ts", 1),
		strings.Replace(raw, "src/worker.ts", "worker.html", 1),
	} {
		if _, err := extbridge.ParseManifest([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	if !strings.Contains(strings.Join(m.Describe(), " "), "quitting Quack") {
		t.Fatal("missing background permission disclosure")
	}
	digest := m.Digest()
	m.Permissions.BackgroundProcesses["agent"] = "another.ts"
	if m.Digest() == digest {
		t.Fatal("changing the handler kept approval")
	}
	m.Permissions.BackgroundProcesses = nil
	if m.Digest() == digest {
		t.Fatal("background work did not require a separate approval")
	}
}

func TestWebViewReopen(t *testing.T) {
	w := open(t, `import { commands, webviews } from "quack"
export function activate() {
  commands.register("show", { run() { throw Error("command replayed") } })
  webviews.register("chat", { onMessage() { throw Error("unexpected message") } })
}`)
	must(t, os.WriteFile(filepath.Join(w.dir, "quack.json"), []byte(`{"id":"test.ext","name":"Chat","version":"1.0.0","api":7,"main":"src/main.ts","commands":{"show":{"title":"Show"}},"webviews":{"chat":{"entry":"chat.html","title":"Chat"}}}`), 0600))
	must(t, os.WriteFile(filepath.Join(w.dir, "chat.html"), []byte("fresh"), 0600))
	for _, location := range []string{"right", "tab"} {
		id := w.call(extbridge.WebMessage, extbridge.Run{View: "chat", Action: "reopen", Location: location})
		m := w.receive()
		var q struct{ View, Location, HTML string }
		if m.Method != "webviews.show" || json.Unmarshal(m.Data, &q) != nil || q.View != "chat" || q.Location != location || q.HTML == "" {
			t.Fatal(m.Method, m.Error, string(m.Data))
		}
		w.send(extbridge.Message{ID: m.ID, Kind: extbridge.Reply, Data: extbridge.Data(2)})
		if err := w.reply(id).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func TestPlaySound(t *testing.T) {
	w := open(t, program(`try {await ui.playSound()}catch(e){await ui.notify(e.code)}`))
	w.expect("go", "PermissionDenied")
	dir := extension(t, strings.Replace(testManifest, `"api":1`, `"api":12`, 1), map[string]string{"src/main.ts": program(`await ui.playSound();await ui.playSound("warning")`)})
	w = connect(t, dir, t.TempDir())
	id := w.run("go")
	for _, name := range []string{"completion", "warning"} {
		m := w.receive()
		if m.Method != "ui.playSound" || string(m.Data) != `{"name":"`+name+`"}` {
			t.Fatal(m.Method, string(m.Data), m.Error)
		}
		w.send(extbridge.Message{ID: m.ID, Kind: extbridge.Reply})
	}
	if _, err := w.finish(id); err != nil {
		t.Fatal(err)
	}
}

func TestQueuedCallsFailOnActivationErrorAndTimeout(t *testing.T) {
	t.Run("ActivationFailure", func(t *testing.T) {
		t.Setenv("XDG_STATE_HOME", t.TempDir())
		t.Setenv("XDG_CACHE_HOME", t.TempDir())
		old := compileApart
		t.Cleanup(func() { compileApart = old })
		entered := make(chan struct{}, 1)
		release := make(chan struct{})
		compileApart = func(_ context.Context, dir, entry, out string) error {
			select {
			case entered <- struct{}{}:
			default:
			}
			<-release
			b, err := compile(dir, entry)
			if err != nil {
				return err
			}
			return replaceFile(out, b)
		}
		dir := extension(t, `{"id":"test.ext","name":"Broken","version":"1.0.0","api":14,"main":"src/main.ts","commands":{"go":{"title":"Go"}},"webviews":{"v":{"title":"V","entry":"v.html"}}}`, map[string]string{
			"src/main.ts": "export function activate( { SYNTAX ERROR",
			"v.html":      "<!doctype html><p>hi</p>",
		})
		w := connect(t, dir, t.TempDir())
		id1 := w.call(extbridge.WebMessage, extbridge.Run{View: "v"})
		select {
		case <-entered:
		case <-time.After(5 * time.Second):
			t.Fatal("compileApart was not called")
		}
		id2 := w.call(extbridge.WebMessage, extbridge.Run{View: "v"})
		// Writing another message over the unbuffered pipe ensures id2 is queued before compile fails.
		w.send(extbridge.Message{ID: 999999, Kind: extbridge.Cancel})
		close(release)
		got := map[uint64]*extbridge.Error{}
		for len(got) < 2 {
			m := w.receive()
			if m.Kind == extbridge.Reply {
				got[m.ID] = m.Error
			}
		}
		if got[id1] == nil || got[id2] == nil {
			t.Fatalf("expected error replies for both calls, got %+v", got)
		}
	})

	t.Run("CallbackTimeout", func(t *testing.T) {
		w := open(t, `import { commands, ui } from "quack"
export function activate() {
  commands.register("go", { run() { ui.notify("started"); for (;;) {} } })
}`)
		id1 := w.run("go")
		m := w.receive()
		if m.Method != "ui.notify" {
			t.Fatalf("expected ui.notify before spin, got %+v", m)
		}
		w.send(extbridge.Message{ID: m.ID, Kind: extbridge.Reply})
		id2 := w.run("go")
		got := map[uint64]*extbridge.Error{}
		for len(got) < 2 {
			m := w.receive()
			if m.Kind == extbridge.Reply {
				got[m.ID] = m.Error
			}
		}
		if got[id1] == nil || got[id2] == nil {
			t.Fatalf("expected timeout error replies for both calls, got %+v", got)
		}
	})
}

func TestIsolatedDefaultStorage(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	call := func(root, method string, private bool) string {
		v, err := storeScoped("test.one", root, "storage."+method, json.RawMessage(`{"key":"item","value":"example"}`), private)
		must(t, err)
		if v == nil {
			return ""
		}
		return string(v.(json.RawMessage))
	}
	call("a", "set", false)
	if call("b", "get", false) == "" || call("a", "get", true) != "" {
		t.Fatal("shared storage mixed with isolated storage")
	}
	call("a", "set", true)
	if call("a", "get", true) == "" || call("b", "get", true) != "" || call("a", "project.get", true) != "" {
		t.Fatal("wrong namespace")
	}
	call("a", "remove", true)
	if call("a", "get", true) != "" || call("a", "get", false) == "" {
		t.Fatal("shared key changed")
	}
}
