//go:build !windows

package main

import (
	"os"
	"path/filepath"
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

func TestExecutableSettings(t *testing.T) {
	a := manifestApp(t, serverExtension)
	prepareStatusPainter(a)
	a.toggleSettings()
	a.showSettings(projectSettings)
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
	if a.settings == nil || a.settings.group != projectSettings || a.picker == nil || a.picker.submit != nil {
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
