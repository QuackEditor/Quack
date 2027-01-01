package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

func useTestExtensionHost(t *testing.T) {
	t.Helper()
	bin := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-o", filepath.Join(bin, "quack-ext"), "../quack-ext")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building quack-ext: %v: %s", err, out)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
}

func TestWebProcessEnvironment(t *testing.T) {
	useTestExtensionHost(t)
	t.Setenv("QUACK_SAMPLE_TOKEN", "fixture")
	t.Setenv("QUACK_SAMPLE_LABEL", "ok=1")
	const check = `while read -r line; do
		if test -z "${QUACK_SAMPLE_TOKEN+x}" && test "$QUACK_SAMPLE_LABEL" = "ok=1"; then
			echo true
		else
			echo false
		fi
	done`
	for _, mode := range []string{"interactive", "background"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			p := newWebProcess(ctx, 1)
			p.tool = testTool(t, "sh")
			if mode == "background" {
				const code = `export function handle(e, port) {
					if (e.type === "input") port.send(e.message)
					if (e.type === "output") port.post(e.message)
					return true
				}`
				must(t, os.WriteFile(filepath.Join(root, "worker.ts"), []byte(code), 0600))
				p.worker = extbridge.Background{Directory: root, Entry: "worker.ts"}
				p.address = backgroundAddress(root, &installedExtension{Manifest: &extbridge.Manifest{ID: "test.worker"}, dir: root}, "check")
				defer stopBackground(p.address)
			}
			go p.run(root, []string{"sh", "-c", check})
			defer func() {
				p.cancel()
				for range p.output {
				}
			}()
			p.input <- json.RawMessage(`1`)
			select {
			case line, ok := <-p.output:
				if !ok {
					t.Fatal(p.exit)
				}
				if string(line) != "true" {
					t.Fatal("WebView program inherited a sample credential or lost the ordinary setting")
				}
			case <-ctx.Done():
				t.Fatal("no reply from WebView program")
			}
		})
	}
}

// Run the first connection in another process so even its OS resources
// disappear before the next editor connects.
func TestBackgroundRestart(t *testing.T) {
	root := os.Getenv("QUACK_TEST_WORKER_ROOT")
	first := root != ""
	if !first {
		root = t.TempDir()
		useTestExtensionHost(t)
	}
	address := backgroundAddress(root, &installedExtension{Manifest: &extbridge.Manifest{ID: "test.worker"}, dir: root}, "echo")
	path := filepath.Join(root, "status.json")
	items := map[string]extbridge.StatusItem{"busy": {}, "done": {Persistent: true}}
	connect := func() *webProcess {
		p := newWebProcess(context.Background(), 1)
		if !first {
			t.Cleanup(p.cancel)
		}
		p.address = address
		p.worker = extbridge.Background{Directory: root, Entry: "worker.ts", StatusFile: path, StatusBar: items}
		p.tool = testTool(t, "cat")
		go p.run(root, []string{"cat"})
		return p
	}
	expect := func(p *webProcess, want string) {
		t.Helper()
		select {
		case line, ok := <-p.output:
			if !ok {
				t.Fatal(p.exit)
			}
			if string(line) != want {
				t.Fatalf("got %s, want %s", line, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no reply from background process")
		}
	}
	if first {
		p := connect()
		p.input <- json.RawMessage(`"running"`)
		expect(p, `"running"`)
		return
	}
	const code = `
 let last = ""
 export function handle(e, port) {
    if (e.type === "input") port.send(e.message)
    if (e.type === "output") {
      last = e.message
      port.setStatus({ busy: last === "running" ? 1 : 0 })
      if (last === "done") port.setStatus({ done: { task: "v1" } })
    }
    if (e.type === "attach" && !last && port.savedStatus("done")?.task === "v1") port.post("restored")
    if (last && (e.type === "attach" || e.type === "output")) port.post(last)
    return last === "running"
 }`
	if err := os.WriteFile(filepath.Join(root, "worker.ts"), []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
	defer stopBackground(address)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestBackgroundRestart$")
	cmd.Env = append(os.Environ(), "QUACK_TEST_WORKER_ROOT="+root)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("first editor: %v: %s", err, b)
	}
	time.Sleep(3200 * time.Millisecond) // longer than the idle grace period
	changes := make(chan extbridge.StatusCounts, 8)
	observe := func() {
		observeStatus(t.Context(), address, path, items, func(c extbridge.StatusCounts) { changes <- c })
	}
	expectCounts := func(busy, done int) {
		t.Helper()
		select {
		case c := <-changes:
			if c["busy"] != busy || c["done"] != done {
				t.Fatalf("unexpected status: %v", c)
			}
		case <-time.After(4 * time.Second):
			t.Fatal("no status")
		}
	}
	go observe()
	expectCounts(1, 0) // before opening a page in the new editor
	p := connect()
	expect(p, `"running"`)
	p.cancel() // panel close
	for range p.output {
	}
	p = connect()
	expect(p, `"running"`)
	p.input <- json.RawMessage(`"done"`)
	expect(p, `"done"`)
	// Two changes can coalesce into one snapshot.
	for {
		select {
		case c := <-changes:
			if c["done"] == 1 && c["busy"] == 0 {
				goto finished
			}
		case <-time.After(4 * time.Second):
			t.Fatal("missing completion")
		}
	}
finished:
	p.cancel()
	waitForExit := func() {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
			c, err := dialBackground(context.Background(), address)
			if errors.Is(err, syscall.ECONNREFUSED) {
				return
			}
			if c != nil {
				c.Close()
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("worker still running")
	}
	waitForExit() // an observer must not keep an idle worker alive
	expectCounts(0, 1)
	observe() // cold start with no worker
	expectCounts(0, 1)
	p = connect()
	expect(p, `"restored"`)
	p.input <- json.RawMessage(`"running"`)
	expect(p, `"running"`)
	stopBackground(address)
	waitForExit()
}

// Restricting or revoking in one project leaves the others alone. Uninstalling
// ends the workers of all projects.
func TestUninstallStopsBackground(t *testing.T) {
	useTestExtensionHost(t)
	a := extensionApp(t)
	repo, commit := packageRepo(t)
	commit(map[string]string{
		"quack.json": `{"id":"test.pond","name":"Pond","version":"1.0.0","api":9,"main":"main.ts","commands":{"swim":{"title":"Swim"}},"webviews":{"pond":{"title":"Pond","entry":"pond.html"}},"permissions":{"processes":{"echo":["cat"]},"backgroundProcesses":{"echo":"worker.ts"}}}`,
		"main.ts":    "",
		"pond.html":  "",
		"worker.ts":  `export function handle(e, port) { if (e.type === "input") port.send(e.message); if (e.type === "output") port.post(e.message); return true }`,
	})
	a.installExtension(repo)
	waitPackage(t, a)
	pickMenu(t, a, "Install Pond")
	waitExtensions(t, a, "the change", func() bool { return a.extensions.scanning == nil })
	x := a.extensions.byID("test.pond")
	if x == nil {
		t.Fatal(a.notice)
	}
	a.allowExtension(x)
	req := a.tool(x, "cat", "process")
	loc, err := req.resolve()
	must(t, err)
	a.rememberTool(req, loc)
	start := func(root, address string) string {
		t.Helper()
		p := newWebProcess(t.Context(), 1)
		defer p.cancel()
		p.address = address
		p.tool = testTool(t, "cat")
		p.record = backgroundRecord(x, p.address)
		p.worker = extbridge.Background{Directory: x.dir, Entry: "worker.ts"}
		t.Cleanup(func() { stopBackground(p.address) })
		go p.run(root, []string{"cat"})
		p.input <- json.RawMessage(`1`)
		select {
		case _, ok := <-p.output:
			if !ok {
				t.Fatal(p.exit)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("no reply from background process")
		}
		return p.address
	}
	running := func(address string) bool {
		t.Helper()
		c, err := dialBackground(t.Context(), address)
		if errors.Is(err, syscall.ECONNREFUSED) {
			return false
		}
		must(t, err)
		c.Close()
		return true
	}
	waitForExit := func(address string) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); running(address); time.Sleep(50 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("worker still running")
			}
		}
	}
	other := t.TempDir()
	here := start(a.root, a.workerAddress(x, "echo"))
	there := start(other, backgroundAddress(other, x, "echo"))
	a.setRestricted(true)
	a.extensions.webWorkers.Wait()
	waitForExit(here)
	if !running(there) {
		t.Fatal("restriction stopped the other project's worker")
	}
	a.setRestricted(false)
	if !a.extensionAllowed(x) || a.tool(x, "cat", "process").approved != loc || running(here) {
		t.Fatal("resuming must retain approvals without restarting the worker")
	}
	start(a.root, here)
	a.disallowExtension(x)
	waitForExit(here)
	if !running(there) {
		t.Fatal("stopped the worker of another project")
	}
	a.askUninstall(x)
	pickMenu(t, a, "Uninstall Pond")
	waitForExit(there)
	waitExtensions(t, a, "the change", func() bool { return a.extensions.scanning == nil })
	a.extensions.webWorkers.Wait()
	if len(recordedBackgrounds(x)) != 0 {
		t.Fatal("kept the records")
	}
}

func TestWorkspaceWebProcess(t *testing.T) {
	useTestExtensionHost(t)
	a := extensionApp(t)
	x := a.extensions.commands[0].ext
	x.Permissions.Processes = map[string][]string{"echo": {"sh", "-c", `while read -r line; do printf '"%s"\n' "$PWD"; done`}}
	x.Permissions.BackgroundProcesses = map[string]string{"echo": "worker.ts"}
	must(t, os.WriteFile(filepath.Join(x.dir, "worker.ts"), []byte(`export function handle(e, port) {
 if (e.type === "input") port.send(e.message)
 if (e.type === "output") port.post(e.message)
 return true
 }`), 0600))
	first, second := a.root, t.TempDir()
	a.root = filepath.Join(t.TempDir(), "Work.quack-workspace")
	config := workspaceFile{Folders: []workspaceLocation{{Path: first}, {Path: second}}}
	must(t, os.WriteFile(a.root, extbridge.Data(config), 0600))
	must(t, a.initWorkspace(config))
	a.allowExtension(x)
	c := newExtensionClient()
	a.extensions.client = c
	defer c.stop()
	w := &extensionWeb{client: c, owner: x, ready: true}
	a.web.live = map[int]*webPane{1: {id: 1, extension: w}}
	if a.webProcessRoot() != first {
		t.Fatal("no active workspace file", a.webProcessRoot())
	}
	a.current().Name = filepath.Join(a.workspace.folders[1].key, "a.txt")
	req := a.tool(x, "sh", "process")
	if req.root != second {
		t.Fatal("wrong process folder", req.root)
	}
	loc, err := req.resolve()
	must(t, err)
	a.rememberTool(req, loc)
	address := a.workerAddress(x, "echo")
	defer stopBackground(address)
	c.webRequest(extbridge.Message{ID: 1, Extension: x.ID, Method: "webviews.start", Data: extbridge.Data(webRequest{Instance: 1, Program: "echo"})})(a)
	waitExtensions(t, a, "workspace process", func() bool { return len(c.out) > 0 })
	if reply := <-c.out; reply.Error != nil || w.process == nil {
		t.Fatal("start", reply.Error)
	}
	defer w.process.cancel()
	w.process.input <- json.RawMessage("1")
	select {
	case line, ok := <-w.process.output:
		if !ok || string(line) != string(extbridge.Data(second)) {
			t.Fatal("working directory", string(line), w.process.exit)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no background reply")
	}
	a.current().Name = filepath.Join(a.workspace.folders[0].key, "a.txt")
	if a.currentToolRoot(req) || a.tool(x, "sh", "process").approved.Path != "" || a.workerAddress(x, "echo") == address {
		t.Fatal("worker or grant crossed folders")
	}
	req = a.tool(x, "sh", "process")
	a.askTool(req, loc, nil, nil, func(ok bool) {
		if !ok {
			t.Fatal("approval failed")
		}
	})
	pickMenu(t, a, "Allow for all local folders")
	shared := a.tool(x, "sh", "process")
	if roots := a.processRoots(shared); !slices.Equal(roots, []string{first, second}) {
		t.Fatal("shared", roots)
	}
	a.workspace.folders[1].restricted = true
	if roots := a.processRoots(shared); !slices.Equal(roots, []string{first}) {
		t.Fatal("restricted included", roots)
	}
	a.workspace.folders[0].restricted = true
	if a.webProcessRoot() != "" {
		t.Fatal("restricted folder allowed")
	}
}
