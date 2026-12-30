package main

import (
	"bytes"
	"context"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

func TestLegacyProjectCompiler(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("requires Node")
	}
	root, bridge := t.TempDir(), t.TempDir()
	lib := filepath.Join(root, "node_modules", "typescript", "lib")
	if err := os.MkdirAll(lib, 0755); err != nil {
		t.Fatal(err)
	}
	// A separate bridge has no compiler of its own. Verify the checker
	// actually asks the local module to parse the closed-file config.
	module := `exports.getParsedCommandLineOfConfigFile = () => { process.stdout.write("local"); return null }`
	if err := os.WriteFile(filepath.Join(lib, "typescript.js"), []byte(module), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), node, "-e", legacyCompiler, bridge, "typescript-language-server")
	cmd.Dir = root
	cmd.Stdin = bytes.NewBufferString(`{"configs":["tsconfig.json"],"drafts":{}}`)
	if got, err := cmd.CombinedOutput(); err != nil || string(got) != "local{}" {
		t.Fatalf("compiler lookup: %s (%v)", got, err)
	}
}

func TestTypeScriptConfigs(t *testing.T) {
	root := t.TempDir()
	path := func(name string) string { return filepath.Join(root, name) }
	var out bytes.Buffer
	s := server{in: struct {
		io.Writer
		io.Closer
	}{&out, nil}}
	write := func(name, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path(name)), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path(name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	sync := func(want ...string) *typeScriptProgram {
		t.Helper()
		s.disk.next = time.Time{}
		if err := s.syncDisk(root, "typescript"); err != nil {
			t.Fatal(err)
		}
		got := s.disk.typeScriptConfigs(root)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("configs %q, want %q", got, want)
		}
		return s.disk.program
	}
	write("plain.ts", "")
	sync()
	write("first/jsconfig.json", "{}")
	write("second/tsconfig.json", "{}")
	write("second/jsconfig.json", "{}")
	write("second/fixtures/tsconfig.json", "{}")
	write("node_modules/lib/tsconfig.json", "{}")
	sync(path("first/jsconfig.json"), path("second/tsconfig.json"))
	write("tsconfig.json", `{"extends":"./base.json"}`)
	config := path("tsconfig.json")
	original := sync(config)
	if original == nil || sync(config) != original {
		t.Fatal("looked up the same program twice")
	}
	write("base.json", `{"exclude":["first"]}`)
	next := sync(config)
	if original == next {
		t.Fatal("reused the program after a configuration change")
	}
	write("plain.ts", `import "./another"`)
	if sync(config) == next {
		t.Fatal("reused the program after a source change")
	}
}

// Use the compiler installed for the extension SDK when available.
func TestTypeScriptProgram(t *testing.T) {
	dir, err := filepath.Abs("../../extensions")
	if err != nil {
		t.Fatal(err)
	}
	launcher := filepath.Join(dir, "node_modules", "typescript", "bin", "tsc")
	compiler := exec.Command("node", launcher, "--lsp", "--stdio")
	if _, err := os.Stat(launcher); err != nil || compiler.Err != nil {
		t.Skip("requires the extension SDK's TypeScript 7 and Node")
	}
	root := t.TempDir()
	for name, text := range map[string]string{
		"tsconfig.json": `{ // a solution
			"files": [], "references": [{"path":"./tsconfig.app.json"}, {"path":"./lib"}],
		}`,
		"tsconfig.app.json":  `{"extends":"./base.json","include":["src/**/*.ts"]}`,
		"base.json":          `{"exclude":["src/excluded.ts", "src/imported.ts"]}`,
		"src/excluded.ts":    "",
		"src/with spaces.ts": `import "./imported"`,
		"src/imported.ts":    "",
		"other.ts":           "",
		"lib/tsconfig.json":  `{"files":["entry.ts"]}`,
		"lib/entry.ts":       "",
		"lib/other.ts":       "",
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	files := diskFiles{}.typeScriptFiles(t.Context(), root, compiler)
	want := map[string]bool{}
	for _, name := range []string{"src/with spaces.ts", "src/imported.ts", "lib/entry.ts"} {
		want[fileURI(filepath.Join(root, name))] = true
	}
	if !maps.Equal(files, want) {
		t.Fatalf("got %v, want %v", files, want)
	}
}

func TestClosedTypeScriptDiagnostics(t *testing.T) {
	root := t.TempDir()
	uri := func(name string) string { return fileURI(filepath.Join(root, name)) }
	d := diagnosticInbox{}
	bad := []serverDiagnostic{{Diagnostic: lspbridge.Diagnostic{Message: "bad"}}}
	ctx, cancel := context.WithCancel(t.Context())
	d.closed(ctx, uri("former.ts"), bad)
	d.closed(ctx, uri("kept.ts"), bad)
	d.publish(uri("tsconfig.json"), nil, bad)
	d.track(uri("open.ts"), 1)
	d.publish(uri("open.ts"), nil, bad)
	d.closed(ctx, uri("open.ts"), nil)
	if r := d.projectReport(root, "typescript"); len(r.Files) != 4 || len(r.Files["open.ts"]) != 1 {
		t.Fatal("lost the draft's problems", r)
	}
	cancel()
	d.closed(ctx, uri("late.ts"), bad)
	d.pruneTypeScript(ctx, root, nil)
	d.pruneTypeScript(t.Context(), root, map[string]bool{uri("kept.ts"): true})
	r := d.projectReport(root, "typescript")
	if items, ok := r.Files["former.ts"]; !ok || len(items) != 0 || len(r.Files) != 1 {
		t.Fatal("expected to clear only the excluded file", r)
	}
}

func TestTypeScriptWaitForTabs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := diagnosticInbox{}
		d.track("active", 1)
		d.track("other", 2)
		done := make(chan struct{})
		go func() {
			d.waitForTabs(t.Context(), map[string]openDraft{"active": {version: 1}, "other": {version: 2}})
			close(done)
		}()
		d.publish("active", nil, nil)
		synctest.Wait()
		select {
		case <-done:
			t.Fatal("started the compiler before the other tab was checked")
		default:
		}
		d.publish("other", nil, nil)
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("still waiting after both reports")
		}
	})
}
