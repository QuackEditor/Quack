package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

const projectTools = `{"id":"test.ext","name":"Test","version":"1.0.0","api":3,"main":"src/main.ts",
 "commands":{"go":{"title":"Go"}},"permissions":{"project":"read","documents":"edit","git":"read"}}`

func TestExtensionProjectSearch(t *testing.T) {
	a := manifestApp(t, projectTools)
	a.doc().apply([]change{{0, 3, "DRAFT"}}, false)
	a.current().Pinned = true
	restored := &tab{Name: "b.txt", Edits: []delta{{}}}
	a.Tabs = append(a.Tabs, restored, &tab{Name: "Untitled-1", Untitled: true})
	c := connectExtension(a)
	ask := func(method, query string, result any) {
		t.Helper()
		m := askQuack(t, a, c, method, map[string]any{"run": 1, "query": query})
		if m.Error != nil {
			t.Fatal(m.Error)
		}
		must(t, json.Unmarshal(m.Data, result))
	}
	var tabs extensionResults[extensionTab]
	ask("documents.listTabs", "", &tabs)
	if !slices.Equal(tabs.Items, []extensionTab{{Path: "a.txt", Active: true, Pinned: true, Dirty: true, Loaded: true}, {Path: "b.txt", Dirty: true}}) {
		t.Fatal(tabs)
	}
	var files extensionResults[string]
	ask("project.findFiles", "att", &files)
	if !slices.Equal(files.Items, []string{"a.txt"}) {
		t.Fatal(files)
	}
	for _, tc := range []struct {
		q      string
		drafts bool
		path   string
		line   int
	}{
		{"one", false, "a.txt", 0}, {"DRAFT", false, "", 0}, {"one", true, "", 0}, {"DRAFT", true, "a.txt", 0},
		{"draft", true, "", 0}, {"other", true, "", 0}, {"two 🦆", false, "a.txt", 1}, {"other", false, "b.txt", 0}, {"o.e", false, "", 0},
	} {
		method, skip := "project.searchText", 0
		if tc.drafts {
			method, skip = "project.searchDrafts", 1
		}
		var hits extensionResults[extensionHit]
		ask(method, tc.q, &hits)
		if hits.SkippedDrafts == nil || *hits.SkippedDrafts != skip || hits.Truncated {
			t.Fatalf("unexpected search metadata for %+v: %+v", tc, hits)
		}
		if tc.path == "" {
			if len(hits.Items) != 0 {
				t.Fatal(tc, hits.Items)
			}
			continue
		}
		if len(hits.Items) != 1 || hits.Items[0].Path != tc.path || hits.Items[0].Line != tc.line || !strings.Contains(hits.Items[0].Excerpt, tc.q) {
			t.Fatalf("%+v: %+v", tc, hits)
		}
	}
	if restored.doc != nil {
		t.Fatal("loaded a restored tab")
	}
}

func TestExtensionFolderDraftSearch(t *testing.T) {
	a := manifestApp(t, api4Manifest)
	for _, folder := range []string{"src", "src-copy"} {
		must(t, os.Mkdir(filepath.Join(a.root, folder), 0700))
	}
	const disk = "marker on disk"
	for _, name := range []string{"src/text", "src/empty", "src/binary", "src/restored", "src/clean", "src-copy/text"} {
		must(t, os.WriteFile(filepath.Join(a.root, name), []byte(disk), 0600))
	}
	add := func(name string, d *document) *tab {
		v := &tab{Name: filepath.FromSlash(name), doc: d, Edits: []delta{{}}}
		a.Tabs = append(a.Tabs, v)
		return v
	}
	add("src/text", &document{root: tiny("marker in draft"), saved: tiny(disk)})
	add("src/empty", &document{saved: tiny(disk)})
	add("src/binary", &document{root: tiny("marker in binary"), saved: tiny(disk), hexCols: 16})
	restored := add("src/restored", nil)
	add("src/unsaved", &document{root: tiny("marker in untitled")}).Untitled = true
	add("src-copy/text", &document{root: tiny("marker in sibling")})
	add("src-copy/restored", nil)
	c := connectExtension(a)
	for _, tc := range []struct {
		method  string
		skipped int
		want    []string
	}{
		{"project.searchTextOptions", 0, []string{"src/binary", "src/clean", "src/empty", "src/restored", "src/text"}},
		{"project.searchDraftsOptions", 2, []string{"src/clean", "src/text"}},
	} {
		t.Run(tc.method, func(t *testing.T) {
			m := askQuack(t, a, c, tc.method, extensionScanOptions{Run: 1, Query: "marker", Folder: "src"})
			if m.Error != nil {
				t.Fatal(m.Error)
			}
			var hits extensionResults[extensionHit]
			must(t, json.Unmarshal(m.Data, &hits))
			var paths []string
			for _, hit := range hits.Items {
				paths = append(paths, hit.Path)
				want := disk
				if tc.method == "project.searchDraftsOptions" && hit.Path == "src/text" {
					want = "marker in draft"
				}
				if hit.Excerpt != want {
					t.Errorf("unexpected excerpt for %s", hit.Path)
				}
			}
			slices.Sort(paths)
			if !slices.Equal(paths, tc.want) || hits.Truncated || hits.SkippedDrafts == nil || *hits.SkippedDrafts != tc.skipped {
				t.Fatalf("unexpected paths or skipped draft count for %v", paths)
			}
			if restored.doc != nil {
				t.Fatal("search loaded a restored draft")
			}
		})
	}
}

func TestExtensionSearchReplyAfterAccessChange(t *testing.T) {
	for _, change := range []string{"unchanged", "command ended", "revoked", "restricted", "storage switched"} {
		t.Run(change, func(t *testing.T) {
			a := manifestApp(t, projectTools)
			x := a.extensions.installed[0]
			a.allowExtension(x)
			a.doc().typeText("draft-marker ", true)
			c := connectExtension(a)
			m := extbridge.Message{Kind: extbridge.Call, Method: "project.searchDrafts", Extension: x.ID, ID: 7}
			q := extensionScanOptions{Run: 1, Query: "draft-marker"}
			c.scanFor(a, m, q)
			// Hold the completed result until the original request is no longer authorized.
			for end := time.Now().Add(5 * time.Second); !c.waiting(); {
				if time.Now().After(end) {
					t.Fatal("search result was not queued")
				}
				time.Sleep(time.Millisecond)
			}
			deliver := c.take()
			switch change {
			case "command ended":
				a.finishExtension(1, nil)
			case "revoked":
				a.disallowExtension(x)
				a.allowExtension(x)
			case "restricted":
				a.setRestricted(true)
				a.setRestricted(false)
			case "storage switched":
				a.settings = &settingsPage{}
				a.changeSetting(privateStorageSetting)
				a.settings = nil
			}
			deliver(a)
			reply := quackReply(t, a, c)
			if c.query != nil || reply.ID != m.ID {
				t.Fatal("search did not release its slot or answer the original request")
			}
			if change == "unchanged" {
				if reply.Error != nil || !strings.Contains(string(reply.Data), q.Query) {
					t.Fatal("expected a matching draft")
				}
			} else if reply.Error == nil || reply.Error.Code != extbridge.Cancelled || len(reply.Data) != 0 {
				t.Fatal("late search returned data after cancellation")
			}
		})
	}
}

func TestExtensionSearchBounds(t *testing.T) {
	a := manifestApp(t, projectTools)
	c := connectExtension(a)
	must(t, os.WriteFile(filepath.Join(a.root, "many.txt"), []byte(strings.Repeat("hundreds\n", 400000)), 0600))
	var hits extensionResults[extensionHit]
	for _, query := range []string{"hundreds", "no matches"} {
		m := askQuack(t, a, c, "project.searchText", map[string]any{"run": 1, "query": query})
		if m.Error != nil {
			t.Fatal(m.Error)
		}
		must(t, json.Unmarshal(m.Data, &hits))
		if query == "hundreds" && (!hits.Truncated || len(hits.Items) != maxExtensionChoices) || query == "no matches" && (hits.Truncated || len(hits.Items) != 0) {
			t.Fatal(query, hits.Truncated, len(hits.Items))
		}
	}
	for i := range 10 {
		v := &extensionView{extension: "test.ext", id: "list"}
		a.extensions.view = v
		a.extensions.runs[1].view = v
		request := extbridge.Message{Kind: extbridge.Call, Method: "project.searchText", Extension: "test.ext", ID: 7}
		c.scanFor(a, request, extensionScanOptions{Run: 1, Query: "hundreds"})
		c.scanFor(a, request, extensionScanOptions{Run: 1, Query: "another"})
		a.closeExtensionView()
		for _, expected := range []string{extbridge.Busy, extbridge.Cancelled} {
			m := quackReply(t, a, c)
			if m.Error == nil || m.Error.Code != expected {
				t.Fatal(i, expected, m.Error)
			}
		}
		waitExtensions(t, a, "release search worker", func() bool { return c.query == nil })
	}
}

func TestExtensionGitChanges(t *testing.T) {
	root, git := gitFixture(t)
	sub := filepath.Join(root, "nested")
	must(t, os.Mkdir(sub, 0700))
	write := func(name, value string) { must(t, os.WriteFile(filepath.Join(root, name), []byte(value), 0600)) }
	write("nested/both", "one")
	write("nested/clean", "same")
	write(".gitignore", "hidden\nclean\n")
	git("add", "-f", ".")
	git("commit", "-qm", "init")
	write("outside", "no")
	write("nested/hidden", "no")
	write("nested/both", "two")
	git("add", "nested/both", "outside")
	write("nested/both", "three")
	write("nested/added", "new")
	got, err := extensionGitChanges(context.Background(), sub)
	must(t, err)
	changes := got.(extensionResults[extensionChange])
	if !slices.Equal(changes.Items, []extensionChange{{Path: "added", Untracked: true, Unstaged: true}, {Path: "both", Staged: true, Unstaged: true}}) {
		t.Fatal(changes.Items)
	}
	got, err = extensionSearch(context.Background(), sub, "project.findFiles", "", nil, 0)
	must(t, err)
	files := got.(extensionResults[string]).Items
	slices.Sort(files)
	if !slices.Equal(files, []string{"added", "both", "clean"}) {
		t.Fatal(files)
	}
}

func TestExtensionNewDraft(t *testing.T) {
	a := manifestApp(t, projectTools)
	c := connectExtension(a)
	const report = "Title\n${1:literal} 🦆"
	m := askQuack(t, a, c, "documents.newDraft", map[string]any{"run": 1, "text": report})
	if m.Error != nil || !a.current().Untitled || contents(a.doc().root) != report || !a.current().dirty() {
		t.Fatal(m.Error, a.current())
	}
	press(a, "Z", ctrl)
	if contents(a.doc().root) != "" {
		t.Fatal("undo")
	}
	press(a, "Z", ctrl|shift)
	if contents(a.doc().root) != report {
		t.Fatal("redo")
	}
	must(t, a.persist())
	root := a.root
	a.session.close()
	s, err := openSession(root)
	must(t, err)
	defer s.close()
	a.session = s
	a.switchTab(1)
	if !a.current().Untitled || contents(a.doc().root) != report {
		t.Fatal("draft lost after restart")
	}
	untitledSave(a, "report.md")
	b, err := os.ReadFile(filepath.Join(root, "report.md"))
	must(t, err)
	if string(b) != report {
		t.Fatal(string(b))
	}
}

func TestExtensionLateEdit(t *testing.T) {
	a := manifestApp(t, projectTools)
	c := connectExtension(a)
	a.open("b.txt")
	for _, method := range []string{"documents.newDraft", "documents.insertSnippet"} {
		m := askQuack(t, a, c, method, map[string]any{"run": 1, "text": "oops"})
		if m.Error == nil || m.Error.Code != extbridge.UserMoved || a.activeName() != "b.txt" || a.doc().dirty() {
			t.Fatal(method, m.Error)
		}
	}
}

const samplePack = `{"id":"test.ext","name":"Test","version":"1.0.0","api":3,
 "snippets":{"*":{"Greeting":"all"},"txt":{"Greeting":"${1:hello} ${2:world}$0"}},
 "themes":{"lagoon":{"name":"Lagoon","base":"Nord","colors":{"bg":"#19232D","fg":"#000000","purple":"#000000"}}}}`

func TestExtensionSnippets(t *testing.T) {
	for _, pack := range []bool{false, true} {
		manifest := projectTools
		if pack {
			manifest = samplePack
		}
		a := manifestApp(t, manifest)
		if pack {
			a.insertSnippet()
			a.typed("Greeting")
			press(a, "Return", 0)
			if a.extensions.client != nil {
				t.Fatal("started code for a snippet")
			}
		} else {
			c := connectExtension(a)
			m := askQuack(t, a, c, "documents.insertSnippet", map[string]any{"run": 1, "text": "${1:hello} ${2:world}$0"})
			if m.Error != nil {
				t.Fatal(m.Error)
			}
		}
		if a.querySelection() != "hello" {
			t.Fatal(pack, a.querySelection())
		}
		a.typed("Hey")
		press(a, "Tab", 0)
		if a.querySelection() != "world" {
			t.Fatal(pack, a.querySelection())
		}
		press(a, "Tab", 0)
		if a.doc().snippet != nil || !strings.HasPrefix(contents(a.doc().root), "Hey world") {
			t.Fatal(pack, contents(a.doc().root))
		}
	}
}

func TestExtensionSnippetLimits(t *testing.T) {
	a := manifestApp(t, samplePack)
	path, err := configFile("snippets.json")
	must(t, err)
	must(t, os.WriteFile(path, []byte(`{"txt":{"Greeting":"personal"}}`), 0600))
	a.insertSnippet()
	a.typed("Greeting")
	press(a, "Return", 0)
	if !strings.HasPrefix(contents(a.doc().root), "personal") {
		t.Fatal("pack displaced user snippet")
	}
	if a.expandTemplate(strings.Repeat("$1", 1001), true) || a.expandTemplate(strings.Repeat("x", 65537), true) {
		t.Fatal("oversized extension snippet")
	}
}

func TestExtensionBlackPaint(t *testing.T) {
	a := binaryApp(t, "\x00XY")
	prepareStatusPainter(a)
	a.code = a.small
	a.icons[iconExternal] = box{w: 12, h: 12}
	p := themes[0]
	p.selection, p.red = 0, 0
	a.palette = &p
	a.doc().set(cursor{0, 2})
	a.hexView(a.doc())
	if !slices.ContainsFunc(a.list, func(q quad) bool { return q.color == 0 }) {
		t.Fatal("black selection not painted")
	}
	a.list = nil
	a.drawHoverLines(&hoverCard{
		text: "A", panel: box{0, 0, 180, 48}, rows: 1, step: 24, baseline: 15,
		diagnostics: []hoverDiagnostic{{end: 1, severity: 1}},
		lines:       []hoverLine{{face: &a.small, cells: []hoverCell{{end: 1, width: 7, color: p.fg}}}},
	})
	if len(a.list) == 0 || a.list[0].color != 0 {
		t.Fatal("black diagnostic not painted", a.list)
	}
}

func TestExtensionThemes(t *testing.T) {
	a := manifestApp(t, samplePack)
	a.win = &window{pixelScale: 1}
	a.Font = 16
	a.settings = &settingsPage{}
	a.palette = &themes[0]
	if len(a.extensions.themes) != 1 || a.prefs.Pack.ID != "" {
		t.Fatal("installation changed the active theme")
	}
	a.changeSetting(themeFamily)
	if !a.settings.open || len(a.settings.fonts) != 1 {
		t.Fatal("no picker")
	}
	a.changeSetting(firstFont)
	saved := func() preferences { p, err := loadPreferences(); must(t, err); return p }
	check := func(bg ink) {
		t.Helper()
		p := saved()
		if p.Theme != "test.ext/lagoon" || a.palette.bg != bg || a.palette.fg != 0 || a.palette.pane != themeFor("Nord").pane || *a.palette != *p.selectedPalette() || a.extensions.client != nil {
			t.Fatal(p.Theme, a.palette, p.selectedPalette())
		}
	}
	check(0x19232d)
	path, err := configFile("extensions/test/quack.json")
	must(t, err)
	scan := func() {
		a.scanExtensions()
		waitExtensions(t, a, "theme scan", func() bool { return a.extensions.scanning == nil })
	}
	replace := func(text string) { must(t, os.WriteFile(path, []byte(text), 0600)); scan() }
	replace("{")
	check(0x19232d)
	replace(strings.ReplaceAll(samplePack, "19232D", "112233"))
	check(0x112233)
	before := saved().Pack
	current := a.extensions.extensionScan
	must(t, os.RemoveAll(filepath.Dir(path)))
	scan()
	if a.palette != &themes[0] || saved().Pack.ID != "" || saved().Theme != themes[0].name {
		t.Fatal("uninstall failed", saved().Theme)
	}
	current.themes[before.ID] = savedTheme{ID: before.ID, Name: "Old scan"}
	current.refreshSavedTheme(before)
	if saved().Pack.ID != "" {
		t.Fatal("a stale scan replaced the choice of another window")
	}
}

func TestExtensionInstallManifestOnly(t *testing.T) {
	a := extensionApp(t)
	address, commit := packageRepo(t)
	pack := strings.NewReplacer("test.ext", "test.pond", `"Test"`, `"Pond"`).Replace(samplePack)
	extensionTool = func(_ context.Context, args ...string) (string, error) {
		if args[0] != "forget" {
			t.Errorf("used code helper %v", args)
		}
		return "", nil
	}
	settle := func() { waitExtensions(t, a, "manifest install", func() bool { return a.extensions.scanning == nil }) }
	install := func(text, action string) {
		t.Helper()
		commit(map[string]string{"quack.json": text})
		a.installExtension(address)
		waitPackage(t, a)
		pickMenu(t, a, action+" Pond")
		settle()
	}
	install(pack, "Install")
	a.win = &window{pixelScale: 1}
	a.Font = 16
	a.settings = &settingsPage{}
	a.changeSetting(themeFamily)
	if !a.settings.open {
		t.Fatal("missing installed theme")
	}
	a.changeSetting(firstFont)
	a.settings = nil
	install(strings.NewReplacer("19232D", "224466", "1.0.0", "1.1.0").Replace(pack), "Update")
	if a.bg != 0x224466 || a.extensions.client != nil {
		t.Fatal("update", a.bg)
	}
	a.askUninstall(a.extensions.byID("test.pond"))
	pickMenu(t, a, "Uninstall Pond")
	settle()
	p, err := loadPreferences()
	must(t, err)
	if a.palette != &themes[0] || p.Pack.ID != "" || a.extensions.client != nil {
		t.Fatal("uninstall", p.Theme)
	}
}
