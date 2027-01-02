package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

func fakeExtensionHost(mode string) {
	write := func(m extbridge.Message) {
		b, _ := extbridge.Encode(m)
		os.Stdout.Write(b)
	}
	switch mode {
	case "deaf": // never reads
		time.Sleep(20 * time.Second)
	case "silent":
		io.Copy(io.Discard, os.Stdin)
	case "spin":
		go io.Copy(io.Discard, os.Stdin)
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); {
		}
	case "crash":
		extbridge.NewReader(os.Stdin).Next()
		fmt.Fprintln(os.Stderr, "quack-ext: it broke")
		os.Exit(1)
	case "garbage":
		fmt.Println("this is not a message")
		time.Sleep(20 * time.Second)
	case "views": // refreshes and pages without an end, and never the rows asked for
		go io.Copy(io.Discard, os.Stdin)
		page := extbridge.Page{Run: 1, Title: "Page", Blocks: pageText(strings.Repeat(strings.Repeat("word ", 30)+"\n", 1500))}
		for i := uint64(1); ; i++ {
			for method, data := range map[string]any{"ui.showPage": page, "views.refresh": extbridge.Run{View: "list"}, "ui.setStatus": extbridge.Status{Text: fmt.Sprint(i)}} {
				write(extbridge.Message{ID: i, Kind: extbridge.Call, Extension: "test.ext", Method: method, Data: extbridge.Data(data)})
			}
		}
	case "queries":
		go io.Copy(io.Discard, os.Stdin)
		methods := []string{"project.findFiles", "project.searchText", "project.searchDrafts", "git.changes", "documents.listTabs", "documents.insertSnippet", "documents.newDraft",
			"project.searchTextOptions", "project.searchDraftsOptions", "git.diff", "git.diffDrafts", "documents.symbols", "project.diagnostics", "documents.readSelections", "documents.replaceSelections", "documents.previewEdits", "ui.copyText", "ui.pickMany"}
		for i := uint64(1); ; i++ {
			method := methods[i%uint64(len(methods))]
			run := 1
			switch method {
			case "documents.insertSnippet", "documents.newDraft", "documents.replaceSelections", "documents.previewEdits", "ui.copyText", "ui.pickMany":
				run = 0
			}
			write(extbridge.Message{ID: i, Kind: extbridge.Call, Extension: "test.ext", Method: method, Data: extbridge.Data(map[string]any{"run": run, "query": "one"})})
		}
	case "services": // questions and Git calls without an end
		go io.Copy(io.Discard, os.Stdin)
		request := extbridge.WriteRequest{Run: 1, Name: "ada", Server: "example.com", Method: "POST", Path: "/x", Fields: slices.Repeat([]string{strings.Repeat("x", 400)}, 100)}
		for i := uint64(1); ; i++ {
			for method, data := range map[string]any{extbridge.Confirm: request, extbridge.Secret: extbridge.Run{}, "git.status": nil, "git.checkout": extbridge.GitCheckout{Run: 1, Remote: "origin", Ref: "refs/x", Branch: "x"}} {
				write(extbridge.Message{ID: i, Kind: extbridge.Call, Extension: "test.ext", Method: method, Data: extbridge.Data(data)})
			}
		}
	case "output":
		go io.Copy(io.Discard, os.Stdin)
		for i := uint64(1); ; i++ {
			write(extbridge.Message{ID: i, Kind: extbridge.Call, Extension: "test.ext", Method: "ui.output", Data: extbridge.Data(outputRequest{Run: 1, Name: "Log", Action: "append", Text: strings.Repeat("\x1b[32m✓\x1b[0m test\n", 100)})})
		}
	case "flood":
		go io.Copy(io.Discard, os.Stdin)
		for i := uint64(1); ; i++ {
			write(extbridge.Message{ID: i, Kind: extbridge.Call, Extension: "test.ext", Method: "ui.notify", Data: extbridge.Data(extbridge.Notice{Text: strings.Repeat("x", 100)})})
		}
	}
}

const testExtension = `{"id":"test.ext","name":"Test","version":"1.0.0","api":1,"main":"src/main.ts",
	"commands":{"go":{"title":"Go"}},"permissions":{"documents":"edit"}}`

func extensionApp(t testing.TB) *app { return manifestApp(t, testExtension) }

func manifestApp(t testing.TB, manifest string) *app {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir, err := configFile("extensions/test")
	must(t, err)
	must(t, os.MkdirAll(dir, 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "quack.json"), []byte(manifest), 0o600))
	root := t.TempDir()
	must(t, os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\ntwo 🦆 x\n"), 0o600))
	must(t, os.WriteFile(filepath.Join(root, "b.txt"), []byte("other\n"), 0o600))
	s, err := openSession(root)
	must(t, err)
	a := scrollApp()
	a.session = s
	a.git.next = time.Time{}
	a.w, a.h, a.scale = 960, 700, 1
	t.Cleanup(func() { a.stopExtensions(); s.close() })
	a.open("a.txt")
	if a.doc() == nil {
		t.Fatal("no document", a.notice)
	}
	a.scanExtensions()
	waitExtensions(t, a, "the scan", func() bool { return a.extensions.scanning == nil })
	if len(a.extensions.installed) == 0 {
		t.Fatal("no extension", a.notice)
	}
	return a
}

func waitExtensions(t testing.TB, a *app, what string, done func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !done(); {
		if time.Now().After(end) {
			t.Fatal("waited too long for ", what)
		}
		a.pollExtensions(time.Now())
		time.Sleep(time.Millisecond)
	}
}

func (a *app) allowTestExtension() {
	c := a.extensions.commands[0]
	a.Extensions = map[string]string{c.ext.ID: c.ext.grant()}
}

func TestExtensionNeverBlocks(t *testing.T) {
	real := extensionHost
	defer func() { extensionHost = real }()
	for _, mode := range []string{"missing", "stuck start", "deaf", "silent", "spin", "crash", "garbage", "flood", "output", "views", "services", "queries"} {
		t.Run(mode, func(t *testing.T) {
			extensionHost = func(ctx context.Context) (*exec.Cmd, error) {
				switch mode {
				case "missing":
					return nil, errors.New("no host")
				case "stuck start":
					<-ctx.Done()
					return nil, ctx.Err()
				}
				cmd := exec.CommandContext(ctx, os.Args[0])
				cmd.Env = append(os.Environ(), "QUACK_FAKE_EXT="+mode)
				return cmd, nil
			}
			// An overloaded machine can pause any step, even without a host. A
			// wait for the host would come back every time.
			for attempt := 1; ; attempt++ {
				slowest, at := workBesideHost(t)
				t.Log("slowest", slowest, "on line", at)
				if slowest <= 150*time.Millisecond {
					return
				}
				if attempt == 3 {
					t.Fatal("the window waited", slowest, "on line", at)
				}
			}
		})
	}
}

// Type, save and switch tabs while extensions are asked for something.
func workBesideHost(t *testing.T) (slowest time.Duration, at int) {
	a := manifestApp(t, viewExtension)
	a.focus = "code"
	provider := a.extensions.installed[0]
	provider.API = 11
	provider.InlineHints = true
	a.HintProvider = provider.ID
	prepareStatusPainter(a)
	a.markdownFonts = &markdownFonts{body: a.small, strong: a.strong}
	a.files, a.italic, a.code = a.small, a.small, a.small
	a.allowTestExtension()
	step := func(f func()) {
		start := time.Now()
		f()
		if d := time.Since(start); d > slowest {
			slowest = d
			_, _, at, _ = runtime.Caller(1)
		}
	}
	d := a.doc()
	for i := range 100 {
		if i%20 == 5 {
			step(func() { a.runCommand(viewCommand(a)) })
		}
		if i%10 == 0 {
			step(func() { a.runCommand(a.extensions.commands[0].command) })
		}
		step(func() {
			d.typeText("x", true)
			a.editDone()
			a.requestHints(d, true)
		})
		step(func() { a.pollExtensions(time.Now()) })
		step(a.sidebar)
		time.Sleep(2 * time.Millisecond)
	}
	// More messages than the queue and the pipe hold.
	for range 5000 {
		step(func() { a.extensionEvent("change", "a.txt") })
	}
	step(func() { a.open("b.txt") })
	step(func() { a.open("a.txt") })
	step(func() { a.saveFiles(false) })
	if a.saving == nil {
		t.Fatal("no save")
	}
	<-a.saving.done
	a.finishSave(false) // syncs the session to the disk, with or without extensions
	if b, err := os.ReadFile(filepath.Join(a.root, "a.txt")); err != nil || strings.Count(string(b), "x") != 101 {
		t.Fatalf("saved %q, %v", b, err)
	}
	step(a.stopExtensions)
	return slowest, at
}

// What a keystroke and the poll after it take on the UI thread.
func BenchmarkExtensionTyping(b *testing.B) {
	for _, mode := range []string{"none", "flood", "views", "silent"} {
		b.Run(mode, func(b *testing.B) {
			a := extensionApp(b)
			a.focus = "code"
			if mode != "none" {
				real := extensionHost
				extensionHost = func(ctx context.Context) (*exec.Cmd, error) {
					cmd := exec.CommandContext(ctx, os.Args[0])
					cmd.Env = append(os.Environ(), "QUACK_FAKE_EXT="+mode)
					return cmd, nil
				}
				defer func() { extensionHost = real }()
				if mode == "silent" {
					provider := a.extensions.installed[0]
					provider.InlineHints = true
					a.allowTestExtension()
					a.HintProvider = provider.ID
					a.requestHints(a.doc(), true)
					waitExtensions(b, a, "pending request", func() bool { return a.extensions.hint != nil && a.extensions.hint.id != 0 })
				} else {
					a.allowTestExtension()
					a.runCommand(a.extensions.commands[0].command)
					waitExtensions(b, a, "the flood", func() bool {
						return a.extensions.notice != "" || a.notice == strings.Repeat("x", 100) || len(a.extensions.status) > 0
					})
				}
			}
			a.closePage()
			d := a.doc()
			var times []time.Duration
			for b.Loop() {
				start := time.Now()
				d.typeText("x", true)
				a.editDone()
				a.requestHints(d, false)
				a.pollExtensions(time.Now())
				times = append(times, time.Since(start))
				b.StopTimer()
				time.Sleep(4 * time.Millisecond)
				b.StartTimer()
			}
			slices.Sort(times)
			b.ReportMetric(float64(times[len(times)/2].Microseconds()), "p50-µs")
			b.ReportMetric(float64(times[len(times)*99/100].Microseconds()), "p99-µs")
		})
	}
}

func TestExtensionStartsOnlyOnUse(t *testing.T) {
	real := extensionHost
	defer func() { extensionHost = real }()
	var started atomic.Int32
	extensionHost = func(context.Context) (*exec.Cmd, error) { started.Add(1); return nil, errors.New("no host") }
	a := extensionApp(t)
	a.doc().typeText("x", true)
	a.editDone()
	a.open("b.txt")
	a.saveFiles(true)
	<-a.saving.done
	a.finishSave(false)
	a.openCommands()
	if !slices.ContainsFunc(a.picker.all, func(c command) bool { return c.name == "Test: Go" }) {
		t.Fatal("not in the palette")
	}
	a.finishCommands(false)
	a.pollExtensions(time.Now())
	if a.extensions.client != nil || started.Load() != 0 || a.extensionWait() != 30000 {
		t.Fatal("started without use")
	}
	// The first use asks, and closing the question doesn't start it.
	a.runCommand(a.extensions.commands[0].command)
	if a.picker == nil || a.extensions.client != nil {
		t.Fatal("no question")
	}
	a.finishCommands(false)
	if a.extensions.client != nil || len(a.Extensions) != 0 {
		t.Fatal("started without approval")
	}
	a.runCommand(a.extensions.commands[0].command)
	a.picker.choose(1)
	a.picker = nil
	if a.Extensions["test.ext"] == "" {
		t.Fatal("approval not stored")
	}
	waitExtensions(t, a, "the failed start", func() bool { return a.extensions.client == nil })
	if started.Load() != 2 || a.picker == nil || !strings.Contains(a.notice, "no host") {
		t.Fatal(started.Load(), a.notice)
	}
	a.finishCommands(false)
	// Wanting more needs another approval.
	a.extensions.commands[0].ext.Permissions.Hosts = []string{"example.com"}
	a.runCommand(a.extensions.commands[0].command)
	if a.picker == nil {
		t.Fatal("new permission without a question")
	}
}

// Leave requests on the outbound channel for the test to inspect.
func holdExtensionHost(t *testing.T) {
	real := extensionHost
	t.Cleanup(func() { extensionHost = real })
	extensionHost = func(ctx context.Context) (*exec.Cmd, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
}

func TestExtensionCrashRecovery(t *testing.T) {
	real := extensionHost
	defer func() { extensionHost = real }()
	extensionHost = func(ctx context.Context) (*exec.Cmd, error) {
		cmd := exec.CommandContext(ctx, os.Args[0])
		cmd.Env = append(os.Environ(), "QUACK_FAKE_EXT=crash")
		return cmd, nil
	}
	a := extensionApp(t)
	a.allowTestExtension()
	a.runCommand(a.extensions.commands[0].command)
	x := &a.extensions
	waitExtensions(t, a, "second crash", func() bool { return x.paused })
	if x.client != nil || a.picker == nil || strings.Count(x.crashLog, "it broke") != 2 {
		t.Fatal("expected one automatic restart and a dialog", x.crashLog)
	}
	choose := func(i int, label string) {
		t.Helper()
		p := a.picker
		if p == nil || !strings.Contains(p.menu[i].label, label) {
			t.Fatal("missing", label)
		}
		a.picker = nil
		p.choose(i)
	}
	choose(2, "View logs")
	if !strings.Contains(a.picker.menu[1].label, "it broke") {
		t.Fatal("missing host error")
	}
	choose(0, "Back")
	choose(0, "Restart")
	waitExtensions(t, a, "manual restart failed", func() bool { return x.paused })
	choose(1, "Disable and restart")
	choose(2, "Test")
	choose(0, "Disable all and restart")
	if x.paused || x.client == nil || !x.disabled["test.ext"] || !a.extensionAllowed(x.installed[0]) {
		t.Fatal("expected a temporary disable without revoking approval")
	}
	a.runCommand(x.commands[0].command)
	if len(x.runs) != 0 {
		t.Fatal("disabled command ran")
	}
	a.reloadExtensions()
	if x.paused || x.disabled["test.ext"] {
		t.Fatal("reload did not reset recovery")
	}
}

func TestExtensionDisableMany(t *testing.T) {
	a := extensionApp(t)
	holdExtensionHost(t)
	x := &a.extensions
	x.paused = true
	x.active = map[string]bool{}
	for _, id := range []string{"demo.two", "demo.three", "demo.idle"} {
		ext := *x.installed[0]
		m := *ext.Manifest
		m.ID, m.Name = id, id
		ext.Manifest = &m
		x.installed = append(x.installed, &ext)
	}
	for _, ext := range x.installed[:3] {
		a.allowExtension(ext)
		x.active[ext.ID] = true
	}
	choose := func(label string) {
		t.Helper()
		p := a.picker
		for i, item := range p.menu {
			if item.label == label {
				a.picker = nil
				p.choose(i)
				return
			}
		}
		t.Fatal("missing", label)
	}
	prepareStatusPainter(a)
	a.disableAndRestart()
	checkRows := func(disabled bool) {
		t.Helper()
		p := a.picker
		if len(p.menu) != 7 || p.menu[0].disabled != disabled || p.menu[1].label != "Select all" || p.menu[3].label != "demo.two" {
			t.Fatal("restart or checkbox rows moved", menuNames(a))
		}
	}
	checkRows(true)
	p := a.picker
	l := a.commandLayout()
	if p.selected != 1 || l.hit(l.list.x+20, l.list.y+l.scroll.stride/2) != -1 {
		t.Fatal("disabled action is selectable")
	}
	p.selected = 0
	a.finishCommands(true)
	if a.picker != p || !x.paused {
		t.Fatal("disabled action closed the picker")
	}
	choose("Select all")
	checkRows(false)
	choose("Select all")
	checkRows(true)
	choose("demo.two")
	checkRows(false)
	choose("demo.three")
	choose("Back")
	if !x.paused || len(x.disabled) != 0 {
		t.Fatal("Back applied changes")
	}
	choose("Disable and restart")
	choose("demo.two")
	choose("demo.three")
	choose("Disable selected (2) and restart")
	if len(x.disabled) != 2 || !x.disabled["demo.two"] || !x.disabled["demo.three"] || len(x.active) != 1 || !x.active["test.ext"] {
		t.Fatal(x.disabled, x.active)
	}
	a.extensionsStopped(x.client, "again")
	choose("Disable and restart")
	choose("Select all")
	choose("Disable all and restart")
	if len(x.disabled) != 4 || len(x.active) != 0 || x.paused {
		t.Fatal(x.disabled, x.active)
	}
}

// A client without a process. The test plays the host.
func connectExtension(a *app) *extensionClient {
	c := newExtensionClient()
	a.extensions.client = c
	a.extensions.runs = map[uint64]*extensionRun{1: {ext: a.extensions.installed[0], name: "Test: Go", origin: a.extensionOrigin()}}
	a.extensions.loads = make(map[uint64]viewLoad)
	return c
}

func askQuack(t *testing.T, a *app, c *extensionClient, method string, data any) extbridge.Message {
	t.Helper()
	sendQuack(c, method, data)
	return quackReply(t, a, c)
}

func sendQuack(c *extensionClient, method string, data any) {
	sendQuackCall(c, 7, method, data)
}

func sendQuackCall(c *extensionClient, id uint64, method string, data any) {
	if f := c.handle(extbridge.Message{ID: id, Kind: extbridge.Call, Extension: "test.ext", Method: method, Data: extbridge.Data(data)}); f != nil {
		c.post(f)
	}
}

func quackReply(t *testing.T, a *app, c *extensionClient) (m extbridge.Message) {
	t.Helper()
	waitExtensions(t, a, "a reply", func() bool {
		for {
			select {
			case m = <-c.out:
				if m.Kind == extbridge.Reply {
					return true
				}
			default:
				return false
			}
		}
	})
	return m
}

func TestExtensionEditsDocument(t *testing.T) {
	a := extensionApp(t)
	c := connectExtension(a)
	d := a.doc()
	d.set(point(len("one\ntwo 🦆")))
	var active extbridge.Document
	must(t, json.Unmarshal(askQuack(t, a, c, "documents.active", nil).Data, &active))
	if active.Path != "a.txt" || active.Selection.Start != (extbridge.Position{Line: 1, Character: 6}) {
		t.Fatalf("%+v", active)
	}
	var text extbridge.DocumentText
	must(t, json.Unmarshal(askQuack(t, a, c, "documents.read", extbridge.ReadDocument{Path: "a.txt"}).Data, &text))
	if text.Revision != active.Revision || text.Text != contents(d.root) {
		t.Fatalf("%+v", text)
	}
	at := func(line, from, to int) extbridge.Range {
		return extbridge.Range{Start: extbridge.Position{Line: line, Character: from}, End: extbridge.Position{Line: line, Character: to}}
	}
	edit := extbridge.EditDocument{Path: "a.txt", Revision: text.Revision, Edits: []extbridge.Edit{{Range: at(1, 4, 6), Text: "duck"}, {Range: at(0, 0, 0), Text: "zero\n"}}}
	r := askQuack(t, a, c, "documents.edit", edit)
	if r.Error != nil || contents(d.root) != "zero\none\ntwo duck x\n" {
		t.Fatal(r.Error, contents(d.root))
	}
	if got := d.main().Head; got != len("zero\none\ntwo duck") {
		t.Fatal("moved the caret to", got)
	}
	if r = askQuack(t, a, c, "documents.edit", edit); r.Error == nil || r.Error.Code != extbridge.StaleDocument {
		t.Fatal("edited an old revision", r.Error)
	}
	d.history(false)
	if contents(d.root) != text.Text {
		t.Fatal("not one undo step", contents(d.root))
	}

	// The user types while the edit is on its way.
	must(t, json.Unmarshal(askQuack(t, a, c, "documents.read", extbridge.ReadDocument{Path: "a.txt"}).Data, &text))
	edit.Revision = text.Revision
	sendQuack(c, "documents.edit", edit)
	c.take()(a)
	d.typeText("!", true)
	want := contents(d.root)
	if r = quackReply(t, a, c); r.Error == nil || r.Error.Code != extbridge.StaleDocument || contents(d.root) != want {
		t.Fatal("overwrote typing", r.Error)
	}
	must(t, json.Unmarshal(askQuack(t, a, c, "documents.read", extbridge.ReadDocument{Path: "a.txt"}).Data, &text))
	for _, bad := range [][]extbridge.Edit{{{Range: at(9, 0, 0)}}, {{Range: at(1, 5, 5)}}, {{Range: at(0, 2, 1)}}, {{Range: at(0, 0, 2)}, {Range: at(0, 1, 3)}}} {
		if r = askQuack(t, a, c, "documents.edit", extbridge.EditDocument{Path: "a.txt", Revision: text.Revision, Edits: bad}); r.Error == nil || r.Error.Code != extbridge.InvalidArgument {
			t.Fatal("accepted", bad, r.Error)
		}
	}
	if r = askQuack(t, a, c, "documents.read", extbridge.ReadDocument{Path: "b.txt"}); r.Error == nil || r.Error.Code != extbridge.NotFound {
		t.Fatal(r.Error)
	}
}

func TestExtensionEmptyPrompt(t *testing.T) {
	a := extensionApp(t)
	c := connectExtension(a)
	for _, key := range []string{"Return", "Keypad Enter", "Escape"} {
		sendQuack(c, "ui.prompt", map[string]any{"run": 1, "title": "Search all pulls (empty for all)"})
		a.pollExtensions(time.Now())
		if a.picker == nil {
			t.Fatal("missing prompt")
		}
		a.paletteKey(event{key: key})
		if a.picker != nil {
			t.Fatalf("%s left the empty prompt open", key)
		}
		r := quackReply(t, a, c)
		if r.Error != nil || key == "Escape" && r.Data != nil || key != "Escape" && string(r.Data) != `""` {
			t.Fatalf("%s returned %q, %v", key, r.Data, r.Error)
		}
	}
}

func TestExtensionTakesFocusOnlyInPlace(t *testing.T) {
	a := extensionApp(t)
	c := connectExtension(a)
	pick := map[string]any{"run": 1, "title": "Which?", "items": []extbridge.PickItem{{Label: "A"}, {Label: "B\nb"}}}
	sendQuack(c, "ui.pick", pick)
	a.pollExtensions(time.Now())
	if a.picker == nil || a.picker.menu[1].label != "B b" {
		t.Fatal("no picker")
	}
	a.picker.selected = 1
	a.finishCommands(true)
	if r := quackReply(t, a, c); string(r.Data) != "1" {
		t.Fatal(string(r.Data), r.Error)
	}
	sendQuack(c, "ui.prompt", map[string]any{"run": 1, "title": "Name", "value": "x"})
	a.pollExtensions(time.Now())
	a.finishCommands(false)
	if r := quackReply(t, a, c); r.Data != nil || r.Error != nil {
		t.Fatal("closing is no answer", string(r.Data), r.Error)
	}
	// Another menu replaces the picker without closing it.
	sendQuack(c, "ui.pick", pick)
	a.pollExtensions(time.Now())
	a.openCommands()
	if r := quackReply(t, a, c); r.Data != nil {
		t.Fatal(string(r.Data))
	}
	if r := askQuack(t, a, c, "ui.pick", pick); r.Error == nil || r.Error.Code != extbridge.UserMoved {
		t.Fatal("replaced the palette", r.Error)
	}
	a.finishCommands(false)
	a.extensions.runs[1].origin = a.extensionOrigin()
	if r := askQuack(t, a, c, "project.open", map[string]any{"run": 1, "path": "b.txt"}); r.Error != nil || a.activeName() != "b.txt" {
		t.Fatal(r.Error, a.activeName())
	}
	for path, code := range map[string]string{"none.txt": extbridge.NotFound, "../x": extbridge.InvalidArgument} {
		if r := askQuack(t, a, c, "project.open", map[string]any{"run": 1, "path": path}); r.Error == nil || r.Error.Code != code {
			t.Fatal(path, r.Error)
		}
	}
	a.doc().typeText("x", true)
	for method, data := range map[string]any{"ui.pick": pick, "project.open": map[string]any{"run": 1, "path": "a.txt"}} {
		if r := askQuack(t, a, c, method, data); r.Error == nil || r.Error.Code != extbridge.UserMoved || a.picker != nil || a.activeName() != "b.txt" {
			t.Fatal(method, "took the focus while typing", r.Error)
		}
	}
	if r := askQuack(t, a, c, "ui.pick", map[string]any{"run": 9, "items": []extbridge.PickItem{{Label: "A"}}}); r.Error == nil || r.Error.Code != extbridge.Cancelled {
		t.Fatal("picker without a command", r.Error)
	}
}

func TestExtensionBudget(t *testing.T) {
	a := extensionApp(t)
	c := connectExtension(a)
	ran := 0
	for range 100 {
		c.post(func(*app) { ran++; time.Sleep(300 * time.Microsecond) })
	}
	a.pollExtensions(time.Now())
	if ran == 0 || ran > 5 || a.extensionWait() != 1 {
		t.Fatal("ran", ran, "wait", a.extensionWait())
	}
}

func TestExtensionEvents(t *testing.T) {
	a := extensionApp(t)
	c := connectExtension(a)
	event := func() string {
		select {
		case m := <-c.out:
			return m.Method + string(m.Data)
		default:
			return ""
		}
	}
	now := time.Now()
	a.pollExtensions(now)
	for i := range 5 {
		a.doc().typeText("x", true)
		a.pollExtensions(now.Add(time.Duration(i) * 100 * time.Millisecond))
	}
	if s := event(); s != "" {
		t.Fatal("told while typing", s)
	}
	a.pollExtensions(now.Add(time.Second))
	a.pollExtensions(now.Add(2 * time.Second))
	if s := event(); s != `change{"path":"a.txt"}` {
		t.Fatal(s)
	}
	if s := event(); s != "" {
		t.Fatal("told twice", s)
	}
	a.saveFiles(false)
	<-a.saving.done
	a.finishSave(false)
	if s := event(); s != `save{"path":"a.txt"}` {
		t.Fatal(s)
	}
	a.open("b.txt")
	a.pollExtensions(now)
	if s := event(); s != `activate{"path":"b.txt"}` {
		t.Fatal(s)
	}
}

// Set QUACK_EXT to a built quack-ext to try the template with a real host.
func TestExtensionHost(t *testing.T) {
	bin := os.Getenv("QUACK_EXT")
	if bin == "" {
		t.Skip("set QUACK_EXT to the path of quack-ext")
	}
	real := extensionHost
	defer func() { extensionHost = real }()
	extensionHost = func(ctx context.Context) (*exec.Cmd, error) { return exec.CommandContext(ctx, bin, "serve"), nil }
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	a := extensionApp(t)
	dir := filepath.Join(t.TempDir(), "words")
	if b, err := exec.Command(bin, "new", dir).CombinedOutput(); err != nil {
		t.Fatal(string(b))
	}
	a.addExtensionFolder(dir)
	waitExtensions(t, a, "the folder", func() bool { return a.extensions.scanning == nil })
	i := slices.IndexFunc(a.extensions.commands, func(c extensionCommand) bool { return c.name == "words: Count Words" })
	if i < 0 {
		t.Fatal(a.notice)
	}
	c := a.extensions.commands[i]
	a.Extensions = map[string]string{c.ext.ID: c.ext.grant()}
	for _, kind := range []string{"first run", "second run"} {
		a.notice = ""
		start := time.Now()
		a.runCommand(c.command)
		waitExtensions(t, a, "the answer", func() bool { return strings.Contains(a.notice, "words in") || strings.HasPrefix(a.notice, "words ·") })
		if a.notice != "4 words in a.txt" {
			t.Fatal(a.notice)
		}
		t.Log(kind, time.Since(start))
		waitExtensions(t, a, "the end", func() bool { return len(a.extensions.runs) == 0 && time.Now().After(a.extensions.noticeAt) })
	}
}

func TestExtensionRangeRoundTrip(t *testing.T) {
	const text = "a😀\r\n\nβ\n"
	carets := []cursor{point(len(text)), {1, 5}, point(7), {8, 10}}
	got := extensionRanges(text, carets)
	for i, c := range carets {
		if single := extensionRanges(text, []cursor{c})[0]; got[i] != single {
			t.Fatal(c, got[i], single)
		}
	}
	restored, err := extensionCarets(text, got)
	must(t, err)
	if !slices.Equal(restored, []cursor{{1, 5}, point(7), {8, 10}, point(len(text))}) {
		t.Fatal(restored)
	}
}

func TestExtensionCancelledOpen(t *testing.T) {
	a := extensionApp(t)
	c := connectExtension(a)
	r := a.extensions.runs[1]
	c.openFor(a, r, 7, "b.txt", nil)
	r.cancelled = true // before the UI processes the worker's result
	if m := quackReply(t, a, c); m.Error == nil || m.Error.Code != extbridge.Cancelled || a.activeName() == "b.txt" {
		t.Fatal(m.Error, a.activeName())
	}
}

func TestExtensionOpenSymbol(t *testing.T) {
	a := extensionApp(t)
	const path = "cart_test.go"
	must(t, os.WriteFile(filepath.Join(a.root, path), []byte("package cart\n"), 0600))
	a.open(path)
	const draft = "package cart\n\nfunc TestCart() {}"
	a.typed(draft)
	a.open("b.txt")
	c := connectExtension(a)
	q := map[string]any{"run": 1, "path": path, "position": map[string]string{"symbol": "TestCart"}}
	if r := askQuack(t, a, c, "project.open", q); r.Error == nil || r.Error.Code != extbridge.PermissionDenied {
		t.Fatal("expected API 13 requirement", r.Error)
	}
	a.extensions.runs[1].ext.API = 13
	if r := askQuack(t, a, c, "project.open", q); r.Error != nil || a.activeName() != path || a.doc().main().Head != strings.Index(draft, "TestCart") {
		t.Fatal(r.Error, a.fileLocation())
	}
}

func TestRightSidebarCommands(t *testing.T) {
	a := manifestApp(t, `{"id":"test.ext","name":"Test","version":"1.0.0","api":14,"main":"main.ts",
 "commands":{"chat":{"title":"Open Chat","sidebar":true},"tab":{"title":"Open in Tab"}},
 "webviews":{"chat":{"title":"Chat","entry":"chat.html"}}}`)
	a.web.width = 300
	rows := a.extensions.sidebarCommands
	if len(rows) != 1 || rows[0].name != "Test: Open Chat" || len(a.extensions.commands) != 2 {
		t.Fatal(rows)
	}
	b := a.rightSidebarLayout()
	l := a.sidebarCommandLayout(b)
	x, y := l.list.x+20, l.scroll.origin()+commandHeight/2
	if l.hit(x, y) != 0 || l.hit(x, y+commandHeight) != -1 || l.hit(x, b.y) != -1 {
		t.Fatal("wrong sidebar hit targets")
	}
	if !a.webMouse(event{kind: evDown, button: 1, x: x, y: y}) || a.picker == nil || a.picker.title.label != "Allow Test?" || a.extensions.client != nil {
		t.Fatal("clicking logo should request approval")
	}
	a.finishCommands(false)
	a.extensions.sidebarCommands = make([]extensionCommand, 50)
	l = a.sidebarCommandLayout(b)
	l.scroll.moveTo(l.scroll.limit())
	if l.hit(x, l.list.y+l.list.h-10) != 49 {
		t.Fatal("last command unreachable")
	}
	a.extensions.sidebarCommands = nil
	if l = a.sidebarCommandLayout(b); l.hit(x, y) != -1 || l.scroll.offset() != 0 {
		t.Fatal("stale command after reload")
	}
}

func TestRightSidebarCommandScrollbarDragAndArrow(t *testing.T) {
	a := manifestApp(t, `{"id":"test.ext","name":"Test","version":"1.0.0","api":14,"main":"main.ts",
 "commands":{"chat":{"title":"Open Chat","sidebar":true}},
 "webviews":{"chat":{"title":"Chat","entry":"chat.html"}}}`)
	a.web.width = 300
	a.extensions.sidebarCommands = make([]extensionCommand, 40)
	b := a.rightSidebarLayout()
	l := a.sidebarCommandLayout(b)
	tx := l.track.x + scrollW/2
	ty := l.track.y + l.scrollbar().arrowHeight() + 10
	a.mouse(event{kind: evDown, button: 1, x: tx, y: ty})
	if a.drag != "sidebarCommands" || a.dragButton != 1 {
		t.Fatalf("drag=%q dragButton=%d", a.drag, a.dragButton)
	}
	a.mouse(event{kind: evUp, button: 1, x: tx, y: ty})
	if a.drag != "" {
		t.Fatalf("drag stayed active after release: %q", a.drag)
	}
	ay := l.scrollbar().top() + 4
	a.mouse(event{kind: evDown, button: 1, x: tx, y: ay})
	a.mouse(event{kind: evMouse, x: tx + 1, y: ay})
	if a.arrow.button != 1 {
		t.Fatalf("arrow hold lost on motion: button=%d hit=%v", a.arrow.button, a.arrow.hit)
	}
	a.mouse(event{kind: evUp, button: 1, x: tx + 1, y: ay})
}
