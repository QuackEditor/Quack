//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/toolpath"
)

func TestDynamicExecApproval(t *testing.T) {
	a := manifestApp(t, `{"id":"test.ext","name":"Java Tools","version":"1.0.0","api":15,"main":"src/main.ts","commands":{"go":{"title":"Go"}},"permissions":{"executables":["java"],"programs":{"java":["java","-version"]}}}`)
	prepareStatusPainter(a)
	a.allowTestExtension()
	t.Cleanup(a.extensions.programs.end)
	c := connectExtension(a)
	home := t.TempDir()
	t.Setenv("HOME", home)
	bin := filepath.Join(home, ".orz", "bin")
	must(t, os.MkdirAll(bin, 0755))
	for _, version := range []string{"17", "21"} {
		must(t, os.WriteFile(filepath.Join(bin, version), []byte("#!/bin/sh\nprintf '%s' '"+version+" ' \"$1\""), 0755))
	}
	path := filepath.Join(bin, "java")
	must(t, os.Symlink("17", path))
	a.prefs.ToolPaths = &toolpath.Settings{"": {Paths: []string{"~/.orz/bin"}}}
	args := []string{"$(echo changed) *"}
	q := extbridge.Exec{Run: 1, Program: "java", Args: &args}
	prompt := func(action string) extbridge.Message {
		t.Helper()
		sendQuack(c, "quack.exec", q)
		waitExtensions(t, a, "path question", func() bool { return a.picker != nil })
		if !strings.Contains(strings.Join(menuNames(a), "|"), "Edit "+path) {
			t.Fatal(menuNames(a))
		}
		pickMenu(t, a, action)
		return quackReply(t, a, c)
	}
	if m := prompt("Deny"); m.Error == nil || m.Error.Code != extbridge.PermissionDenied || len(a.ToolGrants) > 0 {
		t.Fatal(m)
	}
	if got := execResult(t, prompt("Allow for this project")); got.Output != "17 "+args[0] {
		t.Fatal(got)
	}
	if got := execResult(t, askQuack(t, a, c, "quack.exec", q)); got.Output != "17 "+args[0] || a.picker != nil {
		t.Fatal(got)
	}
	x := a.extensions.installed[0]
	if _, e := a.tool(x, "java", "fixed").authorized(); e == nil {
		t.Fatal("crossed permission scopes")
	}
	other := *x
	other.dir += "-other"
	if _, e := a.tool(&other, "java", "arguments").authorized(); e == nil {
		t.Fatal("crossed extension sources")
	}
	must(t, os.Remove(path))
	must(t, os.Symlink("21", path))
	if got := execResult(t, prompt("Allow for this project")); got.Output != "21 "+args[0] {
		t.Fatal(got)
	}
	a.disallowExtension(x)
	if len(a.ToolGrants) > 0 {
		t.Fatal("revocation left grants")
	}
}

func TestToolApprovalAfterContextChange(t *testing.T) {
	for _, change := range []string{"unchanged", "restricted", "revoked", "reinstalled", "other project", "remote"} {
		t.Run(change, func(t *testing.T) {
			a := manifestApp(t, formatExtension)
			prepareStatusPainter(a)
			x := a.extensions.installed[0]
			a.allowExtension(x)
			req := a.tool(x, "cat", "fixed")
			loc, err := req.resolve()
			must(t, err)
			var answers []bool
			a.askTool(req, loc, nil, nil, func(ok bool) { answers = append(answers, ok) })
			if a.picker == nil {
				t.Fatal("missing tool confirmation")
			}
			switch change {
			case "restricted":
				a.setRestricted(true)
			case "revoked":
				a.disallowExtension(x)
			case "reinstalled":
				replacement := *x
				a.extensions.installed[0] = &replacement
			case "other project":
				a.root = t.TempDir()
			case "remote":
				a.remote = &sshProject{}
				defer func() { a.remote = nil }()
			}
			pickMenu(t, a, "Allow for this project")
			want := change == "unchanged"
			if !slices.Equal(answers, []bool{want}) {
				t.Fatalf("approval callback returned %v, want [%t]", answers, want)
			}
			if _, granted := a.ToolGrants[req.key()]; granted != want {
				t.Fatalf("stored grant = %t, want %t", granted, want)
			}
		})
	}
}

func TestGlobalToolsInTwoWindows(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a, b := scrollApp(), scrollApp()
	a.setToolOverride(false, "lsp:go", "gopls", "/go")
	b.setToolOverride(false, "lsp:python", "pyright-langserver", "/python")
	check := func(goPath, javaPath string) {
		t.Helper()
		p, err := loadPreferences()
		must(t, err)
		if p.ToolPaths == nil {
			t.Fatal("missing tool settings")
		}
		s := *p.ToolPaths
		if s["lsp:go"].Overrides["gopls"] != goPath || s["lsp:python"].Overrides["pyright-langserver"] != "/python" ||
			s["build"].Overrides["java"] != javaPath || s["build"].Overrides["javac"] != "/javac" {
			t.Fatal(s)
		}
	}
	a.setToolOverride(false, "build", "java", "/java")
	b.setToolOverride(false, "build", "javac", "/javac")
	check("/go", "/java")
	a.setToolOverride(false, "build", "java", "")
	a.setToolOverride(false, "lsp:go", "gopls", "/new-go")
	check("/new-go", "")
}

func TestExecutableSettings(t *testing.T) {
	a := manifestApp(t, serverExtension)
	prepareStatusPainter(a)
	a.toggleSettings()
	a.showCategory(gitTools)
	a.changeSetting(toolSetting)
	submit := func(value string) { t.Helper(); a.picker.field.set(value); press(a, "Return", 0) }
	wait := func() { t.Helper(); waitExtensions(t, a, "path menu", func() bool { return a.picker != nil }) }
	pickMenu(t, a, "Search paths for extensions")
	pickMenu(t, a, "Search paths ·")
	submit("")
	if a.picker == nil || a.picker.submit != nil || a.settings == nil {
		t.Fatal("empty Enter did not return to search paths")
	}
	pickMenu(t, a, "Search paths ·")
	submit("~/.orz/bin")
	prefs, err := loadPreferences()
	must(t, err)
	if prefs.ToolPaths == nil || (*prefs.ToolPaths)[""].Paths[0] != "~/.orz/bin" {
		t.Fatal(prefs.ToolPaths)
	}
	pickMenu(t, a, "Search paths ·")
	a.picker.field.set("discard")
	press(a, "Escape", 0)
	if a.settings == nil || a.settings.preferences.category != gitTools || a.picker == nil || a.picker.submit != nil {
		t.Fatal("Escape left executable settings")
	}
	pickMenu(t, a, "Search paths · ~/.orz/bin")
	submit("")
	prefs, err = loadPreferences()
	must(t, err)
	if prefs.ToolPaths != nil && len((*prefs.ToolPaths)[""].Paths) > 0 {
		t.Fatal("empty Enter retained search paths")
	}
	press(a, "Escape", 0)
	pickMenu(t, a, "Pond Server")
	pickMenu(t, a, "Edit · This project")
	pickMenu(t, a, "Environment")
	submit("JAVA_HOME=/opt/jdk-21")
	pickMenu(t, a, "pondls ·")
	wait()
	pickMenu(t, a, "Enter path")
	path, err := os.Executable()
	must(t, err)
	submit(path)
	lookup := a.lookup("test.pond", "test.pond/ls", "pondls")
	if lookup.Override != path || lookup.Env["JAVA_HOME"] != "/opt/jdk-21" || len(a.ToolGrants) > 0 {
		t.Fatal(lookup)
	}
	pickMenu(t, a, "pondls ·")
	wait()
	pickMenu(t, a, "Enter path")
	submit("")
	if a.lookup("test.pond", "test.pond/ls", "pondls").Override != "" {
		t.Fatal("did not reset")
	}
	cfg, err := settingsPath()
	must(t, err)
	must(t, os.Symlink(cfg, filepath.Join(a.root, "alias")))
	if !a.privateToolPath("alias") {
		t.Fatal("alias to private settings writable")
	}
	must(t, os.WriteFile(filepath.Join(a.root, "settings.json"), []byte(`{"ToolGrants":{"x":{}}}`), 0600))
	if a.privateToolPath("settings.json") || len(a.ToolGrants) != 0 {
		t.Fatal("repository files confused with private settings")
	}
}

func TestToolProjectAndExtensionIsolation(t *testing.T) {
	a := manifestApp(t, strings.Replace(execExtension, "no-such-program", "java", 1))
	x := a.extensions.installed[0]
	y := *x
	m := *x.Manifest
	m.ID = "test.other"
	y.Manifest = &m
	a.allowExtension(x)
	a.allowExtension(&y)
	bin := t.TempDir()
	first, second := filepath.Join(bin, "17"), filepath.Join(bin, "21")
	for _, path := range []string{first, second} {
		must(t, os.WriteFile(path, []byte("fixture"), 0755))
	}
	a.setToolOverride(true, x.ID, "java", first)
	a.setToolOverride(true, y.ID, "java", first)
	r := a.tool(x, "java", "fixed")
	loc, err := r.resolve()
	must(t, err)
	a.rememberTool(r, loc)
	if _, err := a.tool(&y, "java", "fixed").authorized(); err == nil {
		t.Fatal("shared a grant across extensions")
	}
	a.setToolOverride(true, y.ID, "java", second)
	r = a.tool(&y, "java", "fixed")
	loc, err = r.resolve()
	must(t, err)
	a.rememberTool(r, loc)
	for ext, want := range map[*installedExtension]string{x: first, &y: second} {
		got, err := a.tool(ext, "java", "fixed").authorized()
		if err != nil || got != want {
			t.Fatal(got, err)
		}
	}
	oldRoot := a.root
	a.root = t.TempDir()
	if _, err := a.tool(x, "java", "fixed").authorized(); err == nil {
		t.Fatal("grant survived a project change")
	}
	a.root = oldRoot
}

func TestToolApprovalAcrossRestarts(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	m, err := extbridge.ParseManifest([]byte(formatExtension))
	must(t, err)
	x := &installedExtension{Manifest: m, dir: t.TempDir()}
	x.source.URL = "https://example.org/first"
	open := func(start func(string) (*session, error)) *app {
		t.Helper()
		s, err := start(root)
		must(t, err)
		a := scrollApp()
		a.session = s
		a.extensions.installed = []*installedExtension{x}
		return a
	}
	save := func(a *app) {
		t.Helper()
		err := a.persist()
		a.session.close()
		must(t, err)
	}
	a := open(openSession)
	a.allowExtension(x)
	approveFixture(t, a, "cat", "fixed")
	save(a)

	a = open(openRestrictedProject)
	if _, err := a.tool(x, "cat", "fixed").authorized(); err == nil {
		t.Fatal("restricted launch used the saved tool approval")
	}
	save(a)
	a = open(openSession)
	if !a.restricted() {
		t.Fatal("ordinary reopen lost the restriction")
	}
	a.setRestricted(false)
	_, err = a.tool(x, "cat", "fixed").authorized()
	must(t, err)
	for _, scope := range []string{"arguments", "process", "formatter"} {
		if _, err := a.tool(x, "cat", scope).authorized(); err == nil {
			t.Errorf("fixed command approval covered %s", scope)
		}
	}
	// Approving a replacement extension must not approve its executable.
	x.source.URL = "https://example.org/second"
	a.allowExtension(x)
	if _, err := a.tool(x, "cat", "fixed").authorized(); err == nil {
		t.Fatal("new source inherited the executable grant")
	}
	approveFixture(t, a, "cat", "fixed")
	a.disallowExtension(x)
	save(a)

	a = open(openSession)
	defer a.session.close()
	if a.extensionAllowed(x) {
		t.Fatal("revocation did not survive a restart")
	}
	a.allowExtension(x)
	if _, err := a.tool(x, "cat", "fixed").authorized(); err == nil {
		t.Fatal("approving the extension restored a revoked executable grant")
	}
}

func TestRetryPreviouslyApprovedPath(t *testing.T) {
	a := keyApp(t, regularMode, "package main")
	a.prefs.EnableLSP, a.focused = true, true
	defer a.stopLSP()
	first, err := os.Executable()
	must(t, err)
	second := filepath.Join(t.TempDir(), "gopls")
	must(t, os.WriteFile(second, nil, 0755))
	wait := func() { waitExtensions(t, a, "review", func() bool { return a.extensions.chosen == nil }) }
	a.setToolOverride(true, "lsp:go", "gopls", first)
	a.reviewServer()
	wait()
	pickMenu(t, a, "Allow for this project")
	a.setToolOverride(true, "lsp:go", "gopls", second)
	a.reviewServer()
	wait()
	pickMenu(t, a, "Edit ")
	a.picker.field.set(first)
	press(a, "Return", 0)
	wait()
	if a.picker == nil || a.tool(nil, "gopls", "go").lookup.Override != second {
		t.Fatal("expected confirmation before restoring the old path")
	}
	pickMenu(t, a, "Allow for this project")
	if got, err := a.tool(nil, "gopls", "go").authorized(); err != nil || got != first {
		t.Fatal(got, err)
	}
}

func TestProjectTypeScriptApproval(t *testing.T) {
	a := keyApp(t, regularMode, "let x = 1")
	a.current().Name = "a.ts"
	a.prefs.EnableLSP = true
	a.focused = true
	defer a.stopLSP()
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	node := filepath.Join(bin, "node")
	must(t, os.WriteFile(node, nil, 0755))
	global := filepath.Join(bin, "typescript-language-server")
	must(t, os.WriteFile(global, nil, 0755))
	pkg := filepath.Join(a.root, "node_modules", "typescript")
	must(t, os.MkdirAll(filepath.Join(pkg, "bin"), 0755))
	launcher := filepath.Join(pkg, "bin", "tsc")
	must(t, os.WriteFile(launcher, nil, 0755))
	link := filepath.Join(a.root, "node_modules", ".bin", "tsc")
	must(t, os.MkdirAll(filepath.Dir(link), 0755))
	must(t, os.Symlink(launcher, link))
	writeVersion := func(v string) {
		must(t, os.WriteFile(filepath.Join(pkg, "package.json"), []byte(`{"name":"typescript","version":"`+v+`"}`), 0644))
	}
	name := builtinTools["typescript"]
	writeVersion("6.0.3")
	if len(projectToolsFor(a.root, "typescript", name)) != 0 {
		t.Fatal("offered tsc without native LSP")
	}
	writeVersion("7.1.2")
	wait := func() { waitExtensions(t, a, "project server", func() bool { return a.picker != nil }) }
	a.reviewServer()
	wait()
	names := menuNames(a)
	if i := slices.Index(names, link); i < 0 || slices.Index(names, global) <= i {
		t.Fatal(names)
	}
	pickMenu(t, a, link)
	wait()
	pickMenu(t, a, "Deny")
	if a.lspAvailable() || len(a.ToolPaths) != 0 {
		t.Fatal("selection alone authorized or saved a project tool")
	}
	a.reviewServer()
	wait()
	pickMenu(t, a, global)
	if !slices.ContainsFunc(a.picker.wraps, func(item menuAction) bool {
		return strings.Contains(item.label, "node_modules/typescript/lib/typescript.js")
	}) {
		t.Fatal("missing project compiler disclosure")
	}
	pickMenu(t, a, "Allow for this project")
	if !a.lspAvailable() {
		t.Fatal("cannot choose global server")
	}
	key := a.serverRequest().key()
	old := a.ToolGrants[key]
	if old.Node.Path != node {
		t.Fatal("Node approval missing", old)
	}
	old.Rights = ""
	a.ToolGrants[key] = old
	if a.lspAvailable() {
		t.Fatal("old bridge approval covered the project compiler")
	}
	a.reviewServer()
	wait()
	pickMenu(t, a, global)
	pickMenu(t, a, "Allow for this project")
	a.reviewServer() // Retry after a global bridge that cannot load TypeScript 7.
	wait()
	pickMenu(t, a, link)
	wait()
	pickMenu(t, a, "Allow for this project")
	r := a.tool(nil, name, "typescript")
	if r.approved.Path != link || r.approved.Target != launcher || r.lookup.Override != link || len(a.globalTools()) != 0 {
		t.Fatal(r)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if _, err := r.authorized(); err == nil {
		t.Fatal("fell back after removal")
	}
}
