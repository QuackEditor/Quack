package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

// Run the first connection in another process so even its OS resources
// disappear before the next editor connects.
func TestBackgroundRestart(t *testing.T) {
	root := os.Getenv("QUACK_TEST_WORKER_ROOT")
	first := root != ""
	if !first {
		root = t.TempDir()
		bin := t.TempDir()
		build := exec.CommandContext(t.Context(), "go", "build", "-o", filepath.Join(bin, "quack-ext"), "../quack-ext")
		if out, err := build.CombinedOutput(); err != nil {
			t.Fatalf("building quack-ext: %v: %s", err, out)
		}
		t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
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
