package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestBreadcrumbChildren(t *testing.T) {
	for _, tc := range []struct {
		kind syntaxKind
		text string
		want []string
	}{
		{goCode, "func demo() {\n\t// start\n\tx := 2\n\tif x > 0 {\n\t\tinside()\n\t}\n\treturn x\n}\nfunc other() {}", []string{"x := 2", "if x > 0", "return x"}},
		{pythonCode, "class Demo:\n    def start(self):\n        return 2\n    def stop(self):\n        pass\nclass More:", []string{"def start(self):", "def stop(self):"}},
		{markdown, "# Book\n## Entry\n### Nested\n~~~\n# Ignore\n~~~\n## More\n# End", []string{"Entry", "More"}},
	} {
		list, err := scopeChildren(context.Background(), tiny(tc.text), 0, tc.kind, 4, nil)
		must(t, err)
		var names []string
		for _, s := range list {
			names = append(names, s.name)
		}
		if !slices.Equal(names, tc.want) {
			t.Fatalf("%v: %v", tc.kind, names)
		}
	}
}

func TestBreadcrumbNavigation(t *testing.T) {
	a := scopeFixture()
	a.h = 560
	d := a.doc()
	d.root = tiny("func render() {\n\tstart()\n" + strings.Repeat("\tpaint()\n", 22) + "\tfinish()\n}\nfunc next() {}")
	d.set(point(d.root.start(7)))
	x, y := a.w-55, bar+4
	hit := box{x, y, 48, 20}
	a.scopeTarget(hit, d, 0, "", "render")
	clickAt(a, x+3, y+3)
	if a.picker == nil || len(a.picker.matches) != 24 || d.main().Head != d.root.start(7) {
		t.Fatal("opening the picker moved the caret or skipped children")
	}
	l := a.commandLayout()
	if l.panel.x+l.panel.w > a.w || l.panel.y < hit.y+hit.h || l.track.w == 0 {
		t.Fatal(l)
	}
	a.typed("finish")
	if len(a.picker.matches) != 1 {
		t.Fatal(a.picker.matches)
	}
	press(a, "Return", 0)
	if a.picker != nil || d.main().Head != d.root.start(24)+1 || len(a.nav.back) == 0 {
		t.Fatal("filtered jump", d.main())
	}
	a.scopeTarget(hit, d, -1, a.activeName(), "file.go")
	clickAt(a, x+3, y+3)
	if a.picker == nil || len(a.picker.matches) != 2 {
		t.Fatal("file outline")
	}
	press(a, "Escape", 0)
	if a.picker != nil || d.main().Head != d.root.start(24)+1 {
		t.Fatal("cancel")
	}
	a.scopeTarget(hit, d, 0, "", "render")
	a.mouse(event{kind: evDown, button: 1, x: x + 3, y: y + 3, ctrl: true, command: true})
	if a.picker != nil || d.main().Head != 0 || len(a.nav.back) != 2 {
		t.Fatal("direct jump", d.main())
	}
}

func TestBreadcrumbFolders(t *testing.T) {
	a := previewApp(t)
	a.h = 640
	a.open("a.go")
	dir := filepath.Join(a.root, "src")
	must(t, os.MkdirAll(filepath.Join(dir, "pkg"), 0700))
	must(t, os.MkdirAll(filepath.Join(dir, ".git"), 0700))
	must(t, os.WriteFile(filepath.Join(dir, "pkg", "child.go"), []byte("package pkg"), 0600))
	must(t, os.WriteFile(filepath.Join(dir, "other.go"), nil, 0600))
	a.pickFolder(box{a.Width + 15, 560, 40, 22}, "src")
	if a.picker == nil || len(a.picker.menu) != 2 || a.picker.menu[0].label != "pkg" {
		t.Fatal("folder contents")
	}
	if b := a.commandLayout().panel; b.y+b.h > 560 {
		t.Fatal("did not flip above lower group", b)
	}
	press(a, "Return", 0)
	if a.picker == nil || a.picker.menu[0].label != "child.go" {
		t.Fatal("subfolder")
	}
	press(a, "Return", 0)
	if a.activeName() != filepath.Join("src", "pkg", "child.go") {
		t.Fatal(a.activeName())
	}
}

func TestBreadcrumbSplit(t *testing.T) {
	a := previewApp(t)
	a.h = 720
	a.open("a.go")
	d := a.doc()
	d.root = tiny(foldExample)
	d.saved = d.root
	a.splitEditor(false)
	a.layoutGroups()
	left := a.groups.root.first.leaf
	var hit box
	a.withGroup(left, func(d *document) {
		hit = box{a.codeX(), a.editorTop() + 2, 80, 20}
		a.scopeTarget(hit, d, 0, "", "main")
	})
	clickAt(a, hit.x+4, hit.y+4)
	if a.groups.focus != left || a.picker == nil {
		t.Fatal("left group did not open a picker")
	}
	l := a.commandLayout()
	clickAt(a, l.list.x+15, l.list.y+8)
	if d.main().Head != d.root.start(1)+1 || a.groups.focus != left || a.picker != nil {
		t.Fatal("chosen scope", d.main())
	}
	a.withGroup(a.groups.root.second.leaf, func(d *document) {
		if d.main().Head != 0 {
			t.Fatal("moved other group's caret")
		}
	})
}

func TestBreadcrumbRootAndHover(t *testing.T) {
	a := previewApp(t)
	a.h = 640
	prepareStatusPainter(a)
	a.icons[iconRight], a.icons[iconFolder] = a.icons[iconDown], a.icons[iconFile]
	must(t, os.Mkdir(filepath.Join(a.root, "src"), 0700))
	name := filepath.Join("src", "sample.go")
	must(t, os.WriteFile(filepath.Join(a.root, name), []byte("package sample"), 0600))
	a.open(name)
	b := box{a.Width, bar, a.w - a.Width, a.breadcrumbHeight(a.doc())}
	draw := func() {
		a.scopeHits = nil
		a.list = nil
		a.drawBreadcrumbs(a.doc(), b)
	}
	draw()
	if len(a.scopeHits) != 4 || a.scopeHits[1].path != "." || a.scopeHits[1].label != filepath.Base(a.root) {
		t.Fatal(a.scopeHits)
	}
	x := b.x
	for _, h := range slices.Clone(a.scopeHits[1:]) {
		if h.x != x || h.y != b.y || h.h != b.h {
			t.Fatal("gap around breadcrumb", h)
		}
		x += h.w
		a.mx, a.my = x-1, b.y+b.h-1
		draw()
		if got := a.scopeAt(a.mx, a.my); got == nil || got.label != h.label {
			t.Fatal("trailing edge misses", h)
		}
		if !slices.ContainsFunc(a.list, func(q quad) bool {
			return q.color == a.hover && (box{int(q.x), int(q.y), int(q.w), int(q.h)}) == h.box
		}) {
			t.Fatal("background did not fill button", h)
		}
	}
	// Keep the root picker available when the intervening folders do not fit.
	b.w = 145
	draw()
	root := a.scopeHits[1]
	if root.path != "." || root.x != b.x || a.scopeHits[len(a.scopeHits)-1].path != name {
		t.Fatal(a.scopeHits)
	}
	clickAt(a, root.x+root.w/2, root.y+2)
	if a.picker == nil || a.picker.title.label != a.title() || len(a.picker.menu) != 5 || a.picker.menu[0].label != "src" {
		t.Fatal("expected project folders and files")
	}
	a.typed("b.go")
	press(a, "Return", 0)
	if a.activeName() != "b.go" {
		t.Fatal("root file opened under the wrong path", a.activeName())
	}
}

func TestBreadcrumbFilePrefixes(t *testing.T) {
	a := previewApp(t)
	a.h = 640
	prepareStatusPainter(a)
	a.ui = a.small
	for _, name := range []string{"README.md", "LICENSE", "widget.tsx"} {
		must(t, os.WriteFile(filepath.Join(a.root, name), nil, 0600))
	}
	a.pickFolder(box{a.Width, bar, 60, 24}, ".")
	p := a.picker
	p.selected = -1
	r := box{240, 100, 360, 32}
	for i, item := range p.menu {
		a.list = nil
		a.fileIcon(r.x-8+menuIcon-7, r.y+r.h/2, item.label)
		want := slices.Clone(a.list)
		// The test faces have equal bearings. Prefix letters should share
		// the filename baseline, while the LICENSE icon remains centered.
		if item.label != "LICENSE" {
			for j := range want {
				want[j].y++
			}
		}
		a.list = nil
		a.drawChoice(r, item, i)
		if item.label != "LICENSE" && len(a.list) > len(want) && a.list[0].y != a.list[len(want)].y {
			t.Errorf("%s: prefix and label have different baselines", item.label)
		}
		if len(want) == 0 || len(a.list) < len(want) || !slices.Equal(a.list[:len(want)], want) {
			t.Errorf("picker prefix differs from file tree for %s", item.label)
		}
	}
}
