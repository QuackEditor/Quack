package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

// TypeScript 7 accepts document pulls even for excluded files. Ask the same
// compiler which files belong to its programs, then pull only those URIs from
// the running server so it sees unsaved edits in their dependencies.
func (s *server) pullTypeScript(ctx context.Context, root string, disk diskFiles, open map[string]openDraft) {
	if s.provider == nil || s.command == "typescript-language-server" {
		s.legacyTypeScript(ctx, root, disk, open)
		return
	}
	files := disk.typeScriptFiles(ctx, root, s.cmd)
	if files == nil || ctx.Err() != nil {
		return
	}
	s.diagnostics.pruneTypeScript(ctx, root, files)
	for _, uri := range slices.Sorted(maps.Keys(files)) {
		if ctx.Err() != nil {
			return
		}
		if open[uri].version != 0 {
			continue
		}
		if items, full, err := s.pull(ctx, uri); err == nil && full {
			s.diagnostics.closed(ctx, uri, items)
		}
	}
}

// A changed config or import can remove a file without deleting it. No
// further pull would clear its old problems. Keep open tabs and config errors.
func (d *diagnosticInbox) pruneTypeScript(ctx context.Context, root string, files map[string]bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	for uri := range d.listed {
		if d.open[uri] == nil && !files[uri] {
			if _, group := lspbridge.Language(localFile(root, uri)); group == "typescript" {
				d.list(uri, nil)
			}
		}
	}
}

type typeScriptProgram struct {
	mu    sync.Mutex // only background pulls wait for an earlier lookup
	files map[string]bool
}

func (disk diskFiles) typeScriptFiles(ctx context.Context, root string, compiler *exec.Cmd) map[string]bool {
	p := disk.program
	if p == nil { // the disk watcher is off
		p = &typeScriptProgram{}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.files != nil {
		return p.files
	}
	files, seen := map[string]bool{}, map[string]bool{}
	configs := disk.typeScriptConfigs(root)
	for len(configs) > 0 {
		if ctx.Err() != nil {
			return nil
		}
		config := configs[0]
		configs = configs[1:]
		if seen[config] || !projectPath(root, config) {
			continue
		}
		seen[config] = true
		// Solution configs often contain just references. Let tsc parse
		// JSON with comments, inheritance and relative reference paths.
		var cfg struct{ References []struct{ Path string } }
		data, err := runTypeScript(ctx, compiler, root, config, "--showConfig")
		if err != nil {
			return nil
		}
		if json.Unmarshal(data, &cfg) == nil {
			for _, ref := range cfg.References {
				path := ref.Path
				if !filepath.IsAbs(path) {
					path = filepath.Join(filepath.Dir(config), path)
				}
				if info, err := os.Stat(path); err == nil && info.IsDir() {
					path = filepath.Join(path, "tsconfig.json")
				}
				configs = append(configs, filepath.Clean(path))
			}
		}
		// The expanded "files" from --showConfig omits imported sources.
		data, err = runTypeScript(ctx, compiler, root, config, "--listFilesOnly")
		if err != nil {
			return nil
		}
		for line := range bytes.Lines(data) {
			addTypeScriptFile(files, root, string(bytes.TrimRight(line, "\r\n")))
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	p.files = files
	return files
}

// A root configuration owns its subtree, including its exclusions. In a
// folder of independent projects start at each top-level configuration.
func (disk diskFiles) typeScriptConfigs(root string) []string {
	for _, base := range []string{"tsconfig.json", "jsconfig.json"} {
		path := filepath.Join(root, base)
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return []string{path}
		}
	}
	dirs := map[string]string{}
	for uri := range disk.files {
		base := filepath.Base(uri)
		if base == "tsconfig.json" || base == "jsconfig.json" {
			path := filepath.Join(root, localFile(root, uri))
			dir := filepath.Dir(path)
			if dir != root && (base == "tsconfig.json" || dirs[dir] == "") {
				dirs[dir] = path
			}
		}
	}
	var configs []string
	for dir, path := range dirs {
		parent := filepath.Dir(dir)
		for parent != root && dirs[parent] == "" {
			parent = filepath.Dir(parent)
		}
		if parent == root {
			configs = append(configs, path)
		}
	}
	return configs
}

func projectPath(root, path string) bool {
	name, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(name) && !strings.Contains("/"+filepath.ToSlash(name)+"/", "/node_modules/")
}

func addTypeScriptFile(files map[string]bool, root, path string) {
	path = filepath.FromSlash(path)
	if _, group := lspbridge.Language(path); group == "typescript" && filepath.IsAbs(path) && projectPath(root, path) {
		files[fileURI(path)] = true
	}
}

// Reuse the project's Node launcher or the tsc executable selected at startup.
// Both queries are read-only, even for incremental and composite builds.
func runTypeScript(ctx context.Context, compiler *exec.Cmd, root, config, option string) ([]byte, error) {
	args := []string{option, "--pretty", "false", "--project", config}
	if compiler.Args[0] == "node" {
		args = append([]string{compiler.Args[1]}, args...)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, compiler.Path, args...)
	cmd.Env = compiler.Env
	cmd.Dir = root
	out, err := compilerOutput(cmd)
	// tsc can print the file list and still exit nonzero for config errors.
	var exit *exec.ExitError
	if ctx.Err() == nil && errors.As(err, &exit) && exit.ExitCode() > 0 && len(out) > 0 {
		err = nil
	}
	return out, err
}

// Bound compiler output just like a single language server reply.
type compilerBuffer []byte

func (b *compilerBuffer) Write(p []byte) (int, error) {
	if len(*b)+len(p) > 32<<20 {
		*b = nil
		return 0, errors.New("TypeScript output exceeds 32 MiB")
	}
	*b = append(*b, p...)
	return len(p), nil
}

func compilerOutput(cmd *exec.Cmd) ([]byte, error) {
	configure(cmd)
	cmd.Cancel = func() error { terminate(cmd); return nil }
	cmd.WaitDelay = time.Second
	var out compilerBuffer
	cmd.Stdout = &out
	err := cmd.Run()
	return out, err
}

//go:embed typescript.js
var legacyCompiler string

// Let the push server finish checking the open tabs first. Bound the wait
// because some versions omit publications for clean files.
func (d *diagnosticInbox) waitForTabs(ctx context.Context, open map[string]openDraft) {
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	for uri, draft := range open {
		d.mu.Lock()
		doc := d.open[uri]
		if doc == nil || doc.version != draft.version || doc.ready {
			d.mu.Unlock()
			continue
		}
		if doc.wait == nil {
			doc.wait = make(chan struct{})
		}
		wait := doc.wait
		d.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			return
		case <-wait:
		}
	}
}

// Only the older bridge needs a separate type check. Wait through short
// pauses in typing so a new edit can cancel it before Node starts.
func (s *server) legacyTypeScript(ctx context.Context, root string, disk diskFiles, open map[string]openDraft) {
	configs := disk.typeScriptConfigs(root)
	if len(configs) == 0 {
		s.diagnostics.pruneTypeScript(ctx, root, nil)
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(500 * time.Millisecond):
	}
	s.diagnostics.waitForTabs(ctx, open)
	if ctx.Err() != nil {
		return
	}
	drafts := make(map[string]string, len(open))
	for uri, draft := range open {
		drafts[filepath.Join(root, localFile(root, uri))] = draft.text
	}
	input, err := json.Marshal(map[string]any{"configs": configs, "drafts": drafts})
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	lookup := s.tools
	lookup.Override = ""
	node, err := lookup.Resolve(root, "node")
	if err != nil {
		return
	}
	cmd := exec.CommandContext(ctx, node.Path, "-e", legacyCompiler, filepath.Dir(s.location.Target), s.command)
	cmd.Env = s.cmd.Env
	cmd.Dir = root
	cmd.Stdin = bytes.NewReader(input)
	output, err := compilerOutput(cmd)
	var reports map[string][]serverDiagnostic
	if err != nil || json.Unmarshal(output, &reports) != nil {
		return
	}
	files := map[string]bool{}
	for path, items := range reports {
		if projectPath(root, path) {
			uri := fileURI(path)
			files[uri] = true
			s.diagnostics.closed(ctx, uri, items)
		}
	}
	s.diagnostics.pruneTypeScript(ctx, root, files)
}
