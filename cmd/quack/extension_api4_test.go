package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/lspbridge"
)

const api4Manifest = `{"id":"test.ext","name":"Test","version":"1.0.0","api":4,"main":"src/main.ts",
 "fileAssociations":{".txt":"go"},
 "commands":{"go":{"title":"Go","menus":["selection","file","folder","tab"],"when":{"extensions":[".txt"]}}},
 "permissions":{"project":"read","documents":"edit","git":"read","clipboard":"write"}}`

func TestExtensionContributions(t *testing.T) {
	for _, name := range extbridge.AssociationLanguages {
		if _, ok := fences[name]; !ok {
			t.Error("missing built-in syntax", name)
		}
	}
	a := manifestApp(t, api4Manifest)
	if kind, _ := a.doc().languageFor("a.TXT"); kind != goCode {
		t.Fatal(kind)
	}
	for _, tc := range []struct {
		kind, path       string
		selection, match bool
	}{
		{"editor", "a.txt", false, false}, {"editor", "a.txt", true, true}, {"file", "a.js", false, false}, {"folder", "foo", false, true}, {"tab", "a.TXT", false, true}, {"file", "../outside.txt", false, false},
	} {
		var m treeMenu
		a.addExtensionMenu(&m, tc.kind, tc.path, tc.selection)
		if (m.extension != nil) != tc.match {
			t.Error(tc)
		}
	}
	if a.extensions.client != nil {
		t.Fatal("menu discovery started a host")
	}
	a.open("b.txt")
	if kind, _ := a.doc().languageFor("b.txt"); kind != goCode {
		t.Fatal("new tab", kind)
	}
	a.allowExtension(a.extensions.installed[0])
	c := connectExtension(a)
	m := &treeMenu{fileTree: true, item: entry{name: "a.txt"}}
	a.addExtensionMenu(m, "file", "a.txt", false)
	a.treeMenu = m
	a.chooseTreeAction(m.count() - 2)
	select {
	case request := <-c.out:
		var q extbridge.Run
		must(t, json.Unmarshal(request.Data, &q))
		if request.Method != extbridge.RunCommand || q.Target == nil || q.Target.Kind != "file" || q.Target.Path != "a.txt" || a.activeName() != "b.txt" {
			t.Fatal(request.Method, q.Target, a.activeName())
		}
	default:
		t.Fatal("missing menu command")
	}
	a.extensions.associations = nil
	a.useFileAssociations()
	if kind, _ := a.doc().languageFor("b.txt"); kind == goCode {
		t.Fatal("cached association survived uninstall")
	}
}

func TestExtensionSelections(t *testing.T) {
	a := manifestApp(t, api4Manifest)
	d := a.doc()
	original := contents(d.root)
	d.carets = []cursor{{8, 12}, {3, 0}}
	c := connectExtension(a)
	read := func() []string {
		m := askQuack(t, a, c, "documents.readSelections", selectionRequest{Run: 1})
		if m.Error != nil {
			t.Fatal(m.Error)
		}
		var s []string
		must(t, json.Unmarshal(m.Data, &s))
		return s
	}
	replace := func(texts ...string) *extbridge.Error {
		return askQuack(t, a, c, "documents.replaceSelections", selectionRequest{Run: 1, Texts: texts}).Error
	}
	if got := read(); !slices.Equal(got, []string{"one", "🦆"}) {
		t.Fatal(got)
	}
	if replace("missing") == nil {
		t.Fatal("accepted missing replacement")
	}
	d.carets[0] = point(4)
	if e := replace("a", "b"); e == nil || e.Code != extbridge.StaleDocument {
		t.Fatal(e)
	}
	d.carets[0] = cursor{8, 12}
	read()
	if e := replace("1", "duck"); e != nil || contents(d.root) != "1\ntwo duck x\n" || d.main() != point(1) {
		t.Fatal(e, contents(d.root), d.carets)
	}
	d.history(false)
	if contents(d.root) != original || len(d.carets) != 2 {
		t.Fatal("undo")
	}
	d.apply([]change{{0, 0, strings.Repeat("x", extbridge.MaxText+1)}}, false)
	d.set(cursor{0, 3})
	a.extensions.runs[1].origin = a.extensionOrigin()
	if got := read(); !slices.Equal(got, []string{"xxx"}) {
		t.Fatal(got)
	}
	d.set(cursor{0, extbridge.MaxText + 1})
	a.extensions.runs[1].origin = a.extensionOrigin()
	if m := askQuack(t, a, c, "documents.readSelections", selectionRequest{Run: 1}); m.Error == nil || m.Error.Code != extbridge.TooLarge {
		t.Fatal(m.Error)
	}
}

func TestExtensionPickManyAndCopy(t *testing.T) {
	a := manifestApp(t, api4Manifest)
	c := connectExtension(a)
	old := extensionCopy
	defer func() { extensionCopy = old }()
	var copied string
	extensionCopy = func(s string) bool { copied = s; return true }
	copy := func(s string) *extbridge.Error {
		return askQuack(t, a, c, "ui.copyText", selectionRequest{Run: 1, Text: s}).Error
	}
	a.focused = false
	if copy("unfocused") == nil || copied != "" {
		t.Fatal("wrote without focus")
	}
	a.focused = true
	if copy("a\x00b") == nil || copy("🦆") != nil || copied != "🦆" {
		t.Fatal(copied)
	}
	start := func() {
		sendQuack(c, "ui.pickMany", map[string]any{"run": 1, "items": []extbridge.PickItem{{Label: "First"}, {Label: "Second"}, {Label: "Third"}}})
		waitExtensions(t, a, "picker", func() bool { return a.picker != nil })
	}
	start()
	pickMenu(t, a, "[ ] Third")
	pickMenu(t, a, "[ ] First")
	pickMenu(t, a, "Done")
	if m := quackReply(t, a, c); m.Error != nil || string(m.Data) != "[0,2]" {
		t.Fatal(m.Error, string(m.Data))
	}
	start()
	press(a, "Escape", 0)
	if m := quackReply(t, a, c); m.Error != nil || len(m.Data) > 0 && string(m.Data) != "null" {
		t.Fatal(m.Error, string(m.Data))
	}
}

func TestExtensionPrivateSettingsEdits(t *testing.T) {
	for _, tc := range []struct {
		name    string
		private bool
	}{
		{"settings.json", false},
		{"config/quack/settings.json", true},
		{"config/quack/extensions.json", true},
		{"config/quack/extensions/test.ext/src/main.ts", true},
		{"config/qc/extensions/other/quack.json", false},
		{"state/quack/extensions/test.ext/storage.json", true},
		{"state/qe/extensions/other/accounts.json", false},
		{"state/quack/" + sessionID("fixture") + "/session.json", true},
		{"config/qe/settings.json", false},
		{"alias.txt", true},
	} {
		name := tc.name
		t.Run(name, func(t *testing.T) {
			a := manifestApp(t, api4Manifest)
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(a.root, "config"))
			t.Setenv("XDG_STATE_HOME", filepath.Join(a.root, "state"))
			path := filepath.Join(a.root, name)
			if name == "alias.txt" {
				target, err := settingsPath()
				must(t, err)
				if err := os.Symlink(target, path); err != nil {
					t.Skip(err)
				}
				path = target
			}
			must(t, os.MkdirAll(filepath.Dir(path), 0700))
			must(t, os.WriteFile(path, []byte("{}"), 0600))
			a.open(filepath.FromSlash(name))
			d := a.doc()
			if d == nil || filepath.ToSlash(a.current().Name) != name || d.readOnly || d.binary() || contents(d.root) != "{}" {
				t.Fatal("expected an editable text tab")
			}
			c := connectExtension(a)
			edits := []extbridge.Edit{{Text: "change"}}
			for _, method := range []string{"documents.edit", "documents.insertSnippet", "documents.replaceSelections", "documents.previewEdits"} {
				before := d.version
				var request any
				switch method {
				case "documents.edit":
					request = extbridge.EditDocument{Path: name, Revision: a.extensionRevision(d), Edits: edits}
				case "documents.insertSnippet":
					request = map[string]any{"run": 1, "text": "change"}
				case "documents.replaceSelections":
					request = selectionRequest{Run: 1, Texts: []string{"change"}}
				case "documents.previewEdits":
					request = selectionRequest{Run: 1, Title: "Edit", Edits: edits, Revision: a.extensionRevision(d)}
				}
				m := askQuack(t, a, c, method, request)
				if !tc.private {
					if method == "documents.previewEdits" && a.page() != nil {
						a.pageAction(a.page(), 0)
					}
					if m.Error != nil || d.version == before {
						t.Fatalf("%s failed on ordinary project settings: %v", method, m.Error)
					}
				} else if m.Error == nil || m.Error.Code != extbridge.InvalidArgument || a.page() != nil || d.dirty() || d.version != before || contents(d.root) != "{}" {
					t.Fatalf("%s did not reject private settings cleanly: %v", method, m.Error)
				}
			}
		})
	}
}

func editPreviewFixture(t *testing.T, a *app, c *extensionClient) *extensionPage {
	t.Helper()
	d := a.doc()
	original := contents(d.root)
	edit := extbridge.Edit{Range: extbridge.Range{End: extbridge.Position{Character: 3}}, Text: "ONE"}
	a.extensions.runs[1].origin = a.extensionOrigin()
	m := askQuack(t, a, c, "documents.previewEdits", selectionRequest{Run: 1, Title: "Edit", Edits: []extbridge.Edit{edit}, Revision: a.extensionRevision(d)})
	p := a.page()
	if m.Error != nil || p == nil || !strings.Contains(p.card.text, "-one\n+ONE\n") || contents(d.root) != original {
		t.Fatal(m.Error, p, contents(d.root))
	}
	return p
}

func TestExtensionEditPreview(t *testing.T) {
	a := manifestApp(t, api4Manifest)
	c := connectExtension(a)
	d := a.doc()
	original := contents(d.root)
	preview := func() *extensionPage { return editPreviewFixture(t, a, c) }
	a.pageAction(preview(), 1)
	if a.page() != nil || contents(d.root) != original {
		t.Fatal("discard")
	}
	a.pageAction(preview(), 0)
	if a.page() != nil || contents(d.root) != "ONE\ntwo 🦆 x\n" {
		t.Fatal("apply", contents(d.root))
	}
	d.history(false)
	p := preview()
	d.apply([]change{{0, 0, "later "}}, false)
	a.pageAction(p, 0)
	if contents(d.root) != "later "+original {
		t.Fatal("applied stale preview")
	}
}

func TestExtensionEditPreviewAfterAccessChange(t *testing.T) {
	for _, change := range []string{"revoked", "restricted", "reinstalled"} {
		t.Run(change, func(t *testing.T) {
			a := manifestApp(t, api4Manifest)
			x := a.extensions.installed[0]
			a.allowExtension(x)
			d := a.doc()
			original := contents(d.root)
			p := editPreviewFixture(t, a, connectExtension(a))
			switch change {
			case "revoked":
				a.disallowExtension(x)
				a.allowExtension(x)
			case "restricted":
				a.setRestricted(true)
				a.setRestricted(false)
			case "reinstalled":
				replacement := *x
				a.extensions.installed[0] = &replacement
			}
			if change != "reinstalled" && a.page() == p {
				t.Fatal("revoked preview still visible")
			}
			a.pageAction(p, 0)
			if contents(d.root) != original || d.dirty() {
				t.Fatal("applied a proposal from the previous grant or installation")
			}
		})
	}
}

func TestExtensionActionPage(t *testing.T) {
	a := manifestApp(t, api4Manifest)
	c := connectExtension(a)
	show := func(actions ...extbridge.PageAction) *extbridge.Error {
		return askQuack(t, a, c, "ui.actionPage", extbridge.Page{Run: 1, Title: "Results", Blocks: pageText("Example"), Actions: actions}).Error
	}
	for _, v := range []extbridge.PageAction{{Path: "../a.txt"}, {Command: "other"}, {Path: "b.txt", Command: "go"}, {Path: "a.txt", Position: &extbridge.Position{Line: -1}}} {
		v.Label = "Open"
		if show(v) == nil || a.page() != nil {
			t.Fatal(v)
		}
	}
	if e := show(extbridge.PageAction{Label: "Go", Command: "go"}, extbridge.PageAction{Label: "Open", Path: "b.txt"}); e != nil {
		t.Fatal(e)
	}
	a.pageAction(a.page(), -1)
	pickMenu(t, a, "Open")
	waitExtensions(t, a, "file", func() bool { a.pollPage(); return a.current().Name == "b.txt" })
	if a.page() != nil {
		t.Fatal("page still open")
	}
}

func TestExtensionReports(t *testing.T) {
	a := manifestApp(t, api4Manifest)
	d := a.doc()
	d.apply([]change{{0, d.root.len(), "package sample\nfunc Hello() {}\n"}}, false)
	c := connectExtension(a)
	read := func(method string, q extensionScanOptions, v any) {
		q.Run = 1
		m := askQuack(t, a, c, method, q)
		if m.Error != nil {
			t.Fatal(method, m.Error)
		}
		must(t, json.Unmarshal(m.Data, v))
	}
	var symbols extensionResults[extensionSymbol]
	read("documents.symbols", extensionScanOptions{}, &symbols)
	if !slices.Equal(symbols.Items, []extensionSymbol{{"Hello", 1}}) {
		t.Fatal(symbols)
	}
	a.session.problems.shown = map[string][]lspbridge.Diagnostic{"a.txt": {{Message: "test", Code: "W", Severity: lspbridge.Warning}}, "../other": {{Message: "private"}}}
	var problems extensionResults[reportedProblem]
	read("project.diagnostics", extensionScanOptions{}, &problems)
	if len(problems.Items) != 1 || problems.Items[0].Severity != "warning" || problems.Items[0].Code != "W" {
		t.Fatal(problems)
	}
	must(t, os.Mkdir(filepath.Join(a.root, "src"), 0700))
	must(t, os.WriteFile(filepath.Join(a.root, "src", "b.txt"), []byte("One oneMore ONE\n"), 0600))
	var hits extensionResults[extensionHit]
	read("project.searchTextOptions", extensionScanOptions{Query: "o.e", Regex: true, WholeWord: true, IgnoreCase: true, Folder: "src"}, &hits)
	if len(hits.Items) != 2 || hits.Items[0].Path != "src/b.txt" {
		t.Fatal(hits)
	}
	read("project.searchDraftsOptions", extensionScanOptions{Query: "HELLO", IgnoreCase: true}, &hits)
	if len(hits.Items) != 1 || hits.Items[0].Line != 1 {
		t.Fatal(hits)
	}
	if m := askQuack(t, a, c, "project.searchTextOptions", extensionScanOptions{Run: 1, Query: "a", Folder: "../"}); m.Error == nil {
		t.Fatal("escaped folder")
	}
}

func TestExtensionUnifiedDiff(t *testing.T) {
	for _, tc := range []struct{ old, next, want string }{
		{"", "a\n", "@@ -0,0 +1,1 @@\n+a\n"},
		{"a\n", "", "@@ -1,1 +0,0 @@\n-a\n"},
		{"a\nb\nc\nd\n", "a\nB\nc\nD\n", "@@ -1,4 +1,4 @@\n a\n-b\n+B\n c\n-d\n+D\n"},
		{"a", "a\n", "@@ -1,1 +1,1 @@\n-a\n\\ No newline at end of file\n+a\n"},
	} {
		var out bytes.Buffer
		must(t, writeDiff(context.Background(), &out, []byte(tc.old), []byte(tc.next)))
		if out.String() != tc.want {
			t.Errorf("diff %q, want %q", out.String(), tc.want)
		}
	}
}

func TestExtensionGitPatch(t *testing.T) {
	root, git := gitFixture(t)
	dir := filepath.Join(root, "sub")
	must(t, os.Mkdir(dir, 0700))
	write := func(name, text string) { must(t, os.WriteFile(filepath.Join(root, name), []byte(text), 0600)) }
	write("outside", "base\n")
	write("sub/a[1].txt", "base\n")
	git("add", ".")
	git("commit", "-qm", "init")
	write("outside", "SECRET\n")
	write("sub/a[1].txt", "staged\n")
	git("add", "sub")
	write("sub/a[1].txt", "disk\n")
	for _, tc := range []struct {
		staged          bool
		draft, from, to string
	}{
		{true, "", "base", "staged"}, {false, "", "staged", "disk"}, {false, "draft", "staged", "draft"}, {false, "staged", "", ""},
	} {
		for _, name := range []string{"", "a[1].txt"} {
			drafts := map[string]*tree{}
			if tc.draft != "" {
				drafts["a[1].txt"] = tiny(tc.draft + "\n")
			}
			v, err := extensionPatch(context.Background(), dir, name, tc.staged, drafts, nil)
			must(t, err)
			patch := v.(gitPatch)
			if patch.SkippedDrafts != 0 || patch.Truncated || strings.Contains(patch.Patch, "SECRET") || tc.draft != "" && strings.Contains(patch.Patch, "disk") || tc.to == "" && patch.Patch != "" || tc.to != "" && !strings.Contains(patch.Patch, "-"+tc.from+"\n+"+tc.to+"\n") {
				t.Fatal(tc, name, patch)
			}
		}
	}
	// Deleting every byte in a loaded document leaves a nil root. A
	// restored, unloaded draft also has no tree but must hide the disk diff.
	for _, unloaded := range []bool{false, true} {
		skipped := map[string]bool{}
		if unloaded {
			skipped["a[1].txt"] = true
		}
		v, err := extensionPatch(context.Background(), dir, "", false, map[string]*tree{"a[1].txt": nil}, skipped)
		must(t, err)
		patch := v.(gitPatch)
		if patch.SkippedDrafts != len(skipped) || strings.Contains(patch.Patch, "disk") || strings.Contains(patch.Patch, "-staged\n") == unloaded {
			t.Fatal(unloaded, patch)
		}
	}
	write("sub/a[1].txt", strings.Repeat("x", patchLimit+1))
	v, err := extensionPatch(context.Background(), dir, "", false, nil, nil)
	must(t, err)
	if !v.(gitPatch).Truncated || len(v.(gitPatch).Patch) > patchLimit {
		t.Fatal("unbounded patch")
	}
}

func TestExtensionPageTab(t *testing.T) {
	a := manifestApp(t, api4Manifest)
	a.allowExtension(a.extensions.installed[0])
	c := connectExtension(a)
	a.extensions.next = 1
	source, d := a.current(), a.doc()
	target := &extbridge.PageTab{Path: "a.txt", Refresh: "go"}
	q := extbridge.Page{Run: 1, Title: "a.txt", Blocks: pageText("First"), Tab: target, Actions: []extbridge.PageAction{{Label: "Open source", Path: "a.txt"}}}
	show := func() {
		t.Helper()
		if e := askQuack(t, a, c, "ui.actionPage", q).Error; e != nil {
			t.Fatal(e)
		}
	}
	show()
	tab := a.current()
	if a.page() == nil || !a.fileTabSelected() || tab.title() != "Preview: a.txt" || !tab.Untitled || a.doc() != nil || len(a.Tabs) != 2 || a.Tabs[0] != source || source.Preview {
		t.Fatal("expected adjacent source and preview tabs")
	}
	if tabs, active := a.checkpointTabs(); len(tabs) != 1 || tabs[active] != source || len(a.extensionTabs().Items) != 1 {
		t.Fatal("preview was treated as a saved file")
	}
	must(t, a.persist())
	data, err := os.ReadFile(a.state)
	must(t, err)
	var saved session
	must(t, json.Unmarshal(data, &saved))
	if len(saved.Tabs) != 1 || saved.current().Name != "a.txt" {
		t.Fatal("preview was persisted", string(data))
	}
	a.page().card.row = 13
	a.pageAction(a.page(), 0)
	waitExtensions(t, a, "source tab", func() bool { a.pollPage(); return a.current() == source })
	if a.doc() != d || a.page() != nil || len(a.Tabs) != 2 {
		t.Fatal("lost the preview or source")
	}
	d.apply([]change{{0, 0, "new "}}, false)
	a.key(event{kind: evKey, key: "Tab", ctrl: true})
	if a.current() != tab || a.page() == nil || a.page().card.text != "First" {
		t.Fatal("missing cached page")
	}
	// Opening the source may have queued an activation before the refresh.
	next := func() extbridge.Message {
		t.Helper()
		select {
		case m := <-c.out:
			return m
		default:
			t.Fatal("no refresh")
			return extbridge.Message{}
		}
	}
	call := next()
	if call.Kind == extbridge.Event && call.Method == "activate" {
		call = next()
	}
	var r extbridge.Run
	must(t, json.Unmarshal(call.Data, &r))
	if call.Method != extbridge.RunCommand || r.Command != "go" || r.Target == nil || r.Target.Kind != "tab" || r.Target.Path != "a.txt" {
		t.Fatal(r)
	}
	q.Run = call.ID
	q.Blocks = pageText("Updated")
	show()
	if a.current() != tab || len(a.Tabs) != 2 || a.page().card.text != "Updated" || a.page().wantRow != 13 {
		t.Fatal("refresh replaced tab or lost scroll")
	}
	a.key(event{kind: evKey, key: "W", ctrl: true})
	if a.current() != source || a.doc() != d || !source.dirty() || len(a.Tabs) != 1 || len(a.nav.closed) != 0 {
		t.Fatal("closing preview lost draft")
	}
}

func TestExtensionPageTabTargets(t *testing.T) {
	a := manifestApp(t, api4Manifest)
	c := connectExtension(a)
	for _, tab := range []*extbridge.PageTab{{Path: "../a.txt"}, {Path: "a.txt", Refresh: "unknown"}, {Path: ""}} {
		q := extbridge.Page{Run: 1, Tab: tab}
		if e := askQuack(t, a, c, "ui.actionPage", q).Error; e == nil || e.Code != extbridge.InvalidArgument {
			t.Fatal(tab, e)
		}
	}
	for i, path := range []string{"a.txt", "b.txt", "a.txt"} {
		id := uint64(i + 1)
		a.extensions.runs[id] = &extensionRun{ext: a.extensions.installed[0], origin: a.extensionOrigin()}
		q := extbridge.Page{Run: id, Tab: &extbridge.PageTab{Path: path}, Title: path}
		if e := askQuack(t, a, c, "ui.actionPage", q).Error; e != nil {
			t.Fatal(e)
		}
	}
	if len(a.Tabs) != 3 || a.Active != 1 {
		t.Fatal("did not reuse the tab")
	}
	a.closeSavedFrom(0, a.Tabs[0])
	if len(a.Tabs) != 1 || a.page() != nil || a.doc() == nil {
		t.Fatal("bulk close")
	}
}

func TestExtensionPageTabLateRefresh(t *testing.T) {
	a := manifestApp(t, api4Manifest)
	owner := a.extensions.installed[0]
	a.allowExtension(owner)
	c := connectExtension(a)
	a.extensions.next = 1
	q := extbridge.Page{Run: 1, Blocks: pageText("First"), Tab: &extbridge.PageTab{Path: "a.txt", Refresh: "go"}}
	if e := askQuack(t, a, c, "ui.actionPage", q).Error; e != nil {
		t.Fatal(e)
	}
	a.switchTab(0)
	a.switchTab(1)
	q.Run = a.page().refresh
	if q.Run == 0 {
		t.Fatal("no refresh")
	}
	a.switchTab(0)
	a.switchTab(1)
	q.Blocks = pageText("Stale")
	if e := askQuack(t, a, c, "ui.actionPage", q).Error; e == nil || e.Code != extbridge.Cancelled || a.page().card.text != "First" {
		t.Fatal("late refresh replaced the newer page", e)
	}
	a.disallowExtension(owner)
	if a.page() != nil || len(a.Tabs) != 1 || a.doc() == nil {
		t.Fatal("revoked page remained open")
	}
}

func TestExtensionMenuIcons(t *testing.T) {
	manifest := strings.Replace(api4Manifest, `"api":4`, `"api":11,"views":{"tests":{"title":"Tests","icon":"flask"}}`, 1)
	a := manifestApp(t, manifest)
	ext := a.extensions.installed[0]
	check := func(want symbol) {
		t.Helper()
		for _, kind := range []string{"tab", "file", "folder", "editor"} {
			m := &treeMenu{fileTree: kind == "file"}
			a.addExtensionMenu(m, kind, "a.txt", kind == "editor")
			if m.extension == nil || m.action(m.extensionIndex()).icon != want {
				t.Fatalf("%s menu: expected icon %d, got %+v", kind, want, m.extension)
			}
		}
	}
	check(iconFlask)
	ext.Views["other"] = extbridge.View{Title: "Other", Icon: "folder"}
	check(iconExtension)
	cmd := ext.Commands["go"]
	cmd.Icon = "file-play"
	ext.Commands["go"] = cmd
	check(iconFilePlay)
	delete(ext.Views, "other")
	check(iconFilePlay)
	if a.extensions.client != nil {
		t.Fatal("resolving menu icons started the extension host")
	}
}

func TestExtensionWebPickerFocus(t *testing.T) {
	for _, method := range []string{"Escape", "Return", "click", "ui.pickMany", "ui.prompt"} {
		t.Run(method, func(t *testing.T) {
			a := manifestApp(t, api4Manifest)
			pane := &webPane{id: 1}
			a.web.panes[webSide] = pane
			a.focusWeb(webSide)
			c := connectExtension(a)
			call := "ui.pick"
			if strings.HasPrefix(method, "ui.") {
				call = method
			}
			sendQuack(c, call, map[string]any{"run": 1, "value": "query", "items": []extbridge.PickItem{{Label: "Current file"}}})
			waitExtensions(t, a, "picker", func() bool { return a.picker != nil })
			if a.webInput() != nil {
				t.Fatal("web input active behind picker")
			}
			switch method {
			case "click":
				b := a.commandLayout().list
				e := event{kind: evDown, button: 1, x: b.x + 10, y: b.y + 10}
				a.paletteMouse(e)
				e.kind = evUp
				a.paletteMouse(e)
			case "ui.pickMany":
				pickMenu(t, a, "[ ] Current file")
				pickMenu(t, a, "Done")
			case "ui.prompt":
				a.paletteKey(event{key: "Return"})
			default:
				a.paletteKey(event{key: method})
			}
			m := quackReply(t, a, c)
			if m.Error != nil || (method == "Return" || method == "click") && string(m.Data) != "0" {
				t.Fatalf("picker returned %q, %v", m.Data, m.Error)
			}
			if a.webInput() != pane || a.extensions.runs[1].origin.focus != "web" {
				t.Fatalf("expected keyboard input back in WebView, focus = %q", a.focus)
			}
		})
	}
}
