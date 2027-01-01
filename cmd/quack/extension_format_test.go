//go:build !windows

package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

const formatExtension = `{"id":"test.ext","name":"Test","version":"1.0.0","api":2,"main":"src/main.ts","commands":{"go":{"title":"Go"}},
	"permissions":{"targets":{"file":["cat","{file}"]},"formatters":[
	{"name":"First","files":[".txt"],"config":["first.json"],"command":["./fmt.sh","{path}"],"fragment":true},
	{"name":"Second","files":[".txt"],"config":["package.json#other"],"command":["./other.sh"],"range":["{first}-{last}"]}]}}`

func formatApp(t *testing.T) (*app, *extensionClient) {
	a := manifestApp(t, formatExtension)
	prepareStatusPainter(a)
	a.allowTestExtension()
	approveFixture(t, a, "cat", "fixed")
	script(t, a, "fmt.sh", `test "$1" = "$PWD/a.txt" || exit 1
echo 'warning' >&2
sed 's/one/one!/;s/two/two!/'`)
	a.FormatOnSave = map[string]string{".txt": "test.ext"}
	return a, connectExtension(a)
}

func TestFormatManual(t *testing.T) {
	a, c := formatApp(t)
	d := a.doc()
	before := contents(d.root)
	d.carets = []cursor{point(3), point(len(before) - 1)}
	do := func(action string) extbridge.Message {
		a.extensions.runs[1].origin = a.extensionOrigin()
		return askQuack(t, a, c, "quack.format", map[string]any{"run": 1, "action": action})
	}
	if m := do("document"); m.Error != nil {
		t.Fatal(m.Error)
	}
	if contents(d.root) != "one!\ntwo! 🦆 x\n" || !slices.Equal(d.carets, []cursor{point(4), point(len(before) + 1)}) {
		t.Fatal(contents(d.root), d.carets)
	}
	d.history(false)
	if contents(d.root) != before {
		t.Fatal("undo")
	}
	d.set(cursor{0, 3})
	if m := do("selection"); m.Error != nil || contents(d.root) != "one!\ntwo 🦆 x\n" {
		t.Fatal(m.Error, contents(d.root))
	}
	data, err := os.ReadFile(filepath.Join(a.root, "a.txt"))
	must(t, err)
	if string(data) != before {
		t.Fatal("manual format wrote to disk")
	}
	if m := do("toggleOnSave"); m.Error != nil || len(a.FormatOnSave) != 0 {
		t.Fatal(m.Error, a.FormatOnSave)
	}
}

func TestFormatToggleOnSaveAsks(t *testing.T) {
	a, c := formatApp(t)
	a.strong = a.small
	a.FormatOnSave = nil
	ask := func() {
		t.Helper()
		a.extensions.runs[1].origin = a.extensionOrigin()
		sendQuack(c, "quack.format", map[string]any{"run": 1, "action": "toggleOnSave"})
		waitExtensions(t, a, "format on save prompt", func() bool { return a.picker != nil })
	}

	// Enabling asks first; Return on default Cancel does not enable.
	ask()
	if len(a.FormatOnSave) != 0 {
		t.Fatalf("enabled before confirmation: %v", a.FormatOnSave)
	}
	names := strings.Join(menuNames(a), "|")
	if a.picker.title.label != "Format .txt on save?" || a.picker.selected != 0 {
		t.Fatalf("%q selected=%d", a.picker.title.label, a.picker.selected)
	}
	for _, want := range []string{"Cancel", "Format .txt on save with Test", ".txt files in this project", "First · ./fmt.sh {path}", "Second · ./other.sh"} {
		if !strings.Contains(names, want) {
			t.Fatalf("missing %q in %q", want, names)
		}
	}
	if !slices.ContainsFunc(a.picker.menu, func(v menuAction) bool { return v.section == "One of these runs on every save, with your full access" }) {
		t.Fatalf("missing multi-formatter heading in %+v", a.picker.menu)
	}
	if slices.ContainsFunc(a.picker.menu, func(v menuAction) bool { return v.section == "Replaces" }) {
		t.Fatalf("unexpected Replaces section in %+v", a.picker.menu)
	}
	press(a, "Return", 0)
	if m := quackReply(t, a, c); m.Error == nil || m.Error.Code != extbridge.Cancelled || len(a.FormatOnSave) != 0 {
		t.Fatalf("return cancel: %+v %v", m, a.FormatOnSave)
	}

	// Escape and replacing the picker both cancel cleanly.
	ask()
	press(a, "Escape", 0)
	if m := quackReply(t, a, c); m.Error == nil || m.Error.Code != extbridge.Cancelled || len(a.FormatOnSave) != 0 {
		t.Fatalf("escape cancel: %+v %v", m, a.FormatOnSave)
	}
	ask()
	a.openCommands()
	if m := quackReply(t, a, c); m.Error == nil || m.Error.Code != extbridge.Cancelled || len(a.FormatOnSave) != 0 {
		t.Fatalf("replaced cancel: %+v %v", m, a.FormatOnSave)
	}
	a.finishCommands(false)

	// Replacing another extension discloses which extension is replaced.
	a.extensions.installed = append(a.extensions.installed, &installedExtension{Manifest: &extbridge.Manifest{ID: "other.ext", Name: "Other"}})
	a.FormatOnSave = map[string]string{".txt": "other.ext"}
	ask()
	if a.FormatOnSave[".txt"] != "other.ext" {
		t.Fatalf("replaced before confirmation: %v", a.FormatOnSave)
	}
	if !slices.ContainsFunc(a.picker.menu, func(v menuAction) bool { return v.section == "Replaces" && v.label == "Other (other.ext)" }) {
		t.Fatalf("missing replaced extension in %+v", a.picker.menu)
	}
	pickMenu(t, a, "Format .txt on save with Test")
	if m := quackReply(t, a, c); m.Error != nil || a.FormatOnSave[".txt"] != "test.ext" {
		t.Fatalf("allow: %+v %v", m, a.FormatOnSave)
	}

	// Disabling this extension's own hook needs no confirmation.
	a.extensions.runs[1].origin = a.extensionOrigin()
	if m := askQuack(t, a, c, "quack.format", map[string]any{"run": 1, "action": "toggleOnSave"}); m.Error != nil || len(a.FormatOnSave) != 0 || a.picker != nil {
		t.Fatalf("disable: %+v %v %v", m, a.FormatOnSave, a.picker)
	}

	// Ending the run while the prompt is open closes the menu and refuses Allow.
	ask()
	stale := a.picker
	a.finishExtension(1, nil)
	if a.picker != nil || len(a.FormatOnSave) != 0 {
		t.Fatalf("finishExtension left prompt open: picker=%v %v", a.picker, a.FormatOnSave)
	}
	stale.choose(1)
	if len(a.FormatOnSave) != 0 {
		t.Fatalf("stale Allow enabled format on save: %v", a.FormatOnSave)
	}
}

func TestFormatProvider(t *testing.T) {
	a, _ := formatApp(t)
	j := a.newFormatJob(a.current(), a.extensions.installed[0], false)
	must(t, os.Mkdir(filepath.Join(a.root, "pkg"), 0755))
	j.name = "pkg/a.txt"
	check := func(want string) {
		f, err := j.provider()
		if err != nil || f.Name != want {
			t.Fatal(f.Name, err)
		}
	}
	check("First")
	write := func(file, data string) { must(t, os.WriteFile(filepath.Join(a.root, file), []byte(data), 0600)) }
	write("first.json", "{}")
	write("pkg/package.json", "{}")
	check("First")
	write("pkg/package.json", `{"other":{}}`)
	check("Second")
	v := cursor{0, 3}
	j.selection = &v
	script(t, a, "other.sh", `test "$1" = '1-1' || exit 1
sed 's/two/three/'`)
	j.tools["./other.sh"] = a.tool(j.ext, "./other.sh", "formatter")
	j.run(context.Background())
	if j.err == nil || !strings.Contains(j.err.Error(), "outside") {
		t.Fatal(j.err)
	}
	write("pkg/first.json", "{}")
	check("First")
}

func TestFormatProviderStaysInProject(t *testing.T) {
	parent := t.TempDir()
	proj := filepath.Join(parent, "proj")
	pkg := filepath.Join(proj, "pkg")
	must(t, os.MkdirAll(pkg, 0755))
	must(t, os.WriteFile(filepath.Join(parent, "first.json"), []byte("{}"), 0600))
	outsideCfg := filepath.Join(parent, "outside.json")
	must(t, os.WriteFile(outsideCfg, []byte(`{"other":{}}`), 0600))
	must(t, os.Symlink(outsideCfg, filepath.Join(proj, "package.json")))
	must(t, os.WriteFile(filepath.Join(proj, "fallback.sh"), []byte("#!/bin/sh\ncat\n"), 0755))
	must(t, os.WriteFile(filepath.Join(pkg, "a.txt"), []byte("one\n"), 0600))
	ext := &installedExtension{Manifest: &extbridge.Manifest{
		ID: "test.ext", Name: "Test",
		Permissions: extbridge.Permissions{Formatters: []extbridge.Formatter{
			{Name: "First", Files: []string{".txt"}, Config: []string{"first.json"}, Command: []string{"./missing.sh"}},
			{Name: "Second", Files: []string{".txt"}, Config: []string{"package.json#other"}, Command: []string{"./missing.sh"}},
			{Name: "Fallback", Files: []string{".txt"}, Command: []string{"./fallback.sh"}},
		}},
	}}
	// Neither a parent-directory config above the project nor a symlink
	// escaping the project may be selected.
	j := &formatJob{root: proj + string(filepath.Separator), name: filepath.Join("pkg", "a.txt"), ext: ext}
	fallback := toolRequest{name: "./fallback.sh"}
	fallback.lookup.Override = filepath.Join(proj, "fallback.sh")
	j.tools = map[string]toolRequest{"./fallback.sh": fallback}
	f, err := j.provider()
	if err != nil || f.Name != "Fallback" {
		t.Fatalf("got (%q, %v), want Fallback in %q", f.Name, err, pkg)
	}
	// A regular config inside the project still wins.
	must(t, os.WriteFile(filepath.Join(proj, "first.json"), []byte("{}"), 0600))
	f, err = j.provider()
	if err != nil || f.Name != "First" {
		t.Fatalf("got (%q, %v), want First in %q", f.Name, err, proj)
	}
	// A trailing separator on root must not let local executable lookup climb above the project.
	must(t, os.MkdirAll(filepath.Join(parent, "node_modules", ".bin"), 0755))
	must(t, os.WriteFile(filepath.Join(parent, "node_modules", ".bin", "localfmt-test-only"), []byte("#!/bin/sh\ncat\n"), 0755))
	if path, err := j.executable(extbridge.Formatter{Name: "Local", Command: []string{"localfmt-test-only"}, Local: true}); err == nil {
		t.Fatalf("local executable escaped project root: %q", path)
	}
}

func TestFormatRunsInProjectRoot(t *testing.T) {
	a, _ := formatApp(t)
	parent, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	proj := filepath.Join(parent, "proj")
	must(t, os.MkdirAll(filepath.Join(proj, "pkg"), 0o755))
	must(t, os.WriteFile(filepath.Join(proj, "proj-marker"), nil, 0o600))
	a.root = proj
	script(t, a, "fmt.sh", `test -f proj-marker && test "$1" = "$PWD/pkg/a.txt" || { echo "pwd=$PWD arg=$1" >&2; exit 1; }
sed 's/one/one!/'`)
	script(t, a, "other.sh", `test -f proj-marker || { echo "pwd=$PWD" >&2; exit 1; }
sed 's/one/one!/'`)
	check := func(want string) {
		t.Helper()
		j := a.newFormatJob(a.current(), a.extensions.installed[0], false)
		j.name = "pkg/a.txt"
		f, err := j.provider()
		if err != nil || f.Name != want {
			t.Fatalf("provider=%q err=%v", f.Name, err)
		}
		j.run(context.Background())
		if j.err != nil {
			t.Fatalf("run %s: %v", want, j.err)
		}
	}
	// Without a config, a nested file still runs the formatter in the project root.
	check("First")
	// Ignore config above the project.
	must(t, os.WriteFile(filepath.Join(parent, "package.json"), []byte(`{"other":{}}`), 0o600))
	check("First")
	// A nested config selects Second without changing the working directory.
	must(t, os.WriteFile(filepath.Join(proj, "pkg", "package.json"), []byte(`{"other":{}}`), 0o600))
	check("Second")
}

func TestFormatterEnvironment(t *testing.T) {
	a, _ := formatApp(t)
	t.Setenv("QUACK_SAMPLE_TOKEN", "fixture")
	t.Setenv("QUACK_SAMPLE_LABEL", "ok=1")
	script(t, a, "fmt.sh", `test -z "${QUACK_SAMPLE_TOKEN+x}" || exit 10
test "$QUACK_SAMPLE_LABEL" = "ok=1" || exit 11
sed 's/one/one!/'`)
	job := a.newFormatJob(a.current(), a.extensions.installed[0], false)
	job.run(t.Context())
	must(t, job.err)
	if len(job.ops) == 0 {
		t.Fatal("expected the formatter to produce an edit")
	}
}

func pendingFormattedSave(t *testing.T, a *app) string {
	t.Helper()
	d := a.doc()
	d.typeText("edit ", true)
	want := contents(d.root)
	if !a.saveFiles(false) || !a.saving.formatting {
		t.Fatal("formatter did not start")
	}
	// The formatter has produced edits, but the UI has not applied them yet.
	<-a.saving.done
	job := a.saving.items[0].format
	if job == nil || job.err != nil || len(job.ops) == 0 {
		t.Fatal("expected a successful formatter result")
	}
	return want
}

func TestFormatSaveAfterExtensionChange(t *testing.T) {
	for _, change := range []string{"revoked", "replaced", "permissions changed"} {
		t.Run(change, func(t *testing.T) {
			a, _ := formatApp(t)
			want := pendingFormattedSave(t, a)
			x := a.extensions.installed[0]
			switch change {
			case "revoked":
				a.disallowExtension(x)
			case "replaced":
				replacement := *x
				a.extensions.installed[0] = &replacement
			case "permissions changed":
				x.Permissions.Hosts = []string{"example.org"}
			}
			if !a.finishSave(true) || a.picker != nil || a.current().dirty() {
				t.Fatal("save did not finish cleanly", a.notice)
			}
			got, err := os.ReadFile(filepath.Join(a.root, "a.txt"))
			must(t, err)
			if string(got) != want || contents(a.doc().root) != want {
				t.Fatal("accepted edits from a stale formatter")
			}
		})
	}
}

func TestRestrictedFormatSave(t *testing.T) {
	a, _ := formatApp(t)
	d := a.doc()
	want := pendingFormattedSave(t, a)
	a.setRestricted(true)
	check := func(want string) {
		t.Helper()
		if !a.finishSave(true) || a.current().dirty() || a.picker != nil {
			t.Fatal("save did not finish cleanly", a.notice)
		}
		got, err := os.ReadFile(filepath.Join(a.root, "a.txt"))
		must(t, err)
		if string(got) != want || contents(d.root) != want {
			t.Fatalf("disk %q, editor %q, want %q", got, contents(d.root), want)
		}
	}
	check(want)
	d.typeText("more ", true)
	want = contents(d.root)
	if !a.saveFiles(false) || a.saving.formatting {
		t.Fatal("restricted save should write directly")
	}
	check(want)
	a.setRestricted(false)
	d.typeText("again ", true)
	want = strings.NewReplacer("one", "one!", "two", "two!").Replace(contents(d.root))
	if !a.saveFiles(false) || !a.saving.formatting {
		t.Fatal("lost format-on-save approval")
	}
	check(want)
}

func TestFormatSave(t *testing.T) {
	for _, mode := range []string{"save", "all", "typing", "failure", "git", "empty", "external", "second save"} {
		t.Run(mode, func(t *testing.T) {
			a, _ := formatApp(t)
			d := a.doc()
			d.typeText("edit ", true)
			want := contents(d.root)
			file := filepath.Join(a.root, "a.txt")
			switch mode {
			case "failure":
				script(t, a, "fmt.sh", "echo bad >&2; exit 1")
			case "empty":
				script(t, a, "fmt.sh", "exit 0")
			case "external":
				must(t, os.WriteFile(file, []byte("external"), 0600))
			}
			if mode == "git" {
				if !a.saveForGit(a.current(), nil) {
					t.Fatal("no git save")
				}
			} else if !a.saveFiles(mode == "all") {
				t.Fatal("no save")
			}
			if mode == "typing" || mode == "second save" {
				d.typeText("more ", true)
				if mode == "second save" {
					want = contents(d.root)
					if !a.saveFiles(false) {
						t.Fatal("second save")
					}
				}
			}
			ok := a.finishSave(true)
			if ok == (mode == "external") {
				t.Fatal(ok, a.notice)
			}
			switch mode {
			case "save", "all", "second save":
				want = strings.ReplaceAll(strings.ReplaceAll(want, "one", "one!"), "two", "two!")
				if contents(d.root) != want || a.current().dirty() {
					t.Fatal(contents(d.root), a.notice)
				}
			case "failure", "empty":
				if !strings.Contains(a.notice, "without formatting") {
					t.Fatal(a.notice)
				}
			case "external":
				want = "external"
			case "typing":
				if !a.current().dirty() || !strings.Contains(contents(d.root), "more") {
					t.Fatal(contents(d.root))
				}
			}
			got, err := os.ReadFile(file)
			must(t, err)
			if string(got) != want {
				t.Fatalf("saved %q want %q", got, want)
			}
		})
	}
}

func TestFormatPreservesCRLF(t *testing.T) {
	a, _ := formatApp(t)
	file := filepath.Join(a.root, "windows.txt")
	must(t, os.WriteFile(file, []byte("one\r\ntwo\r\n"), 0600))
	a.open("windows.txt")
	script(t, a, "fmt.sh", "printf 'one!\\ntwo!\\n'")
	j := a.newFormatJob(a.current(), a.extensions.installed[0], false)
	j.run(context.Background())
	if j.err != nil {
		t.Fatal(j.err)
	}
	j.apply(a, a.doc())
	if got := contents(a.doc().root); got != "one!\r\ntwo!\r\n" {
		t.Fatalf("got %q", got)
	}
}

func TestFormatTimeout(t *testing.T) {
	a, _ := formatApp(t)
	j := a.newFormatJob(a.current(), a.extensions.installed[0], false)
	script(t, a, "fmt.sh", "sleep 10")
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	j.run(ctx)
	if j.err == nil || !strings.Contains(j.err.Error(), "timed out") || len(j.ops) > 0 {
		t.Fatal(j.err)
	}
}

func TestFormatChanges(t *testing.T) {
	for _, old := range []string{"", "a\r\nb\r\n", "🦆🐤", "a := 42\n", strings.Repeat("x ", 300)} {
		for _, next := range []string{"🦆", "🐤🐤", "", "a:=42\n", "a! \r\nb\r\n", strings.Repeat("🦆a", 30)} {
			got := old
			for _, op := range slices.Backward(formatChanges(old, next, 0)) {
				got = got[:op.a] + op.text + got[op.b:]
				if !utf8.ValidString(got) {
					t.Fatalf("split a character: %+v", op)
				}
			}
			if got != next {
				t.Fatalf("%q -> %q, got %q", old, next, got)
			}
		}
	}
}

func TestPrepareRunWaits(t *testing.T) {
	a, c := formatApp(t)
	q := map[string]any{"run": 1}
	if m := askQuack(t, a, c, "quack.prepareRun", q); string(m.Data) != `"clean"` {
		t.Fatal(m.Error, string(m.Data))
	}
	a.doc().typeText("draft ", true)
	a.extensions.runs[1].origin = a.extensionOrigin()
	a.RunSaves = map[string]string{"test.ext": "disk"}
	if m := askQuack(t, a, c, "quack.prepareRun", q); string(m.Data) != `"disk"` || a.saving != nil {
		t.Fatal(m.Error, string(m.Data))
	}
	a.RunSaves["test.ext"] = "saved"
	sendQuack(c, "quack.prepareRun", q)
	a.pollExtensions(time.Now())
	if a.saving == nil {
		t.Fatal("missing save")
	}
	a.finishSave(true)
	if m := quackReply(t, a, c); string(m.Data) != `"saved"` || a.hasDrafts() {
		t.Fatal(m.Error, string(m.Data))
	}
	a.doc().typeText("another ", true)
	a.extensions.runs[1].origin = a.extensionOrigin()
	must(t, os.WriteFile(filepath.Join(a.root, "a.txt"), []byte("external"), 0600))
	sendQuack(c, "quack.prepareRun", q)
	a.pollExtensions(time.Now())
	a.finishSave(true)
	if m := quackReply(t, a, c); m.Error == nil || !strings.Contains(m.Error.Message, "a.txt") {
		t.Fatal(m.Error)
	}
}

func TestTargetProjectFile(t *testing.T) {
	a, c := formatApp(t)
	run := func(file string) extbridge.Message {
		return askQuack(t, a, c, "quack.exec", extbridge.Exec{Run: 1, Program: "file", Target: &extbridge.Target{Path: file}})
	}
	if got := execResult(t, run("a.txt")); got.Output != contents(a.doc().root) {
		t.Fatal(got)
	}
	outside := filepath.Join(t.TempDir(), "elsewhere")
	must(t, os.WriteFile(outside, []byte("private"), 0600))
	must(t, os.Symlink(outside, filepath.Join(a.root, "link")))
	for _, name := range []string{"link", "missing", "../outside"} {
		if m := run(name); m.Error == nil {
			t.Fatal(name)
		}
	}
}

func TestSecurityProjectFormatterOptOut(t *testing.T) {
	a, _ := formatApp(t)
	a.FormatOnSave = nil
	must(t, os.WriteFile(filepath.Join(a.root, ".editorconfig"), []byte("[*]\nformat_on_save = test.ext\n"), 0600))
	a.reloadProjectSettings()
	d := a.doc()
	if d.rules.get("format_on_save") != "test.ext" {
		t.Fatal(d.rules)
	}
	d.typeText("edit ", true)
	want := contents(d.root)
	if !a.saveFiles(false) || !a.finishSave(true) || contents(d.root) != want {
		t.Fatal(a.notice, contents(d.root))
	}
}
