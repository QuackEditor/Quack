package main

import (
	"slices"
	"strings"
	"testing"
)

func scopeFixture() *app {
	a := foldApp()
	a.h = 700
	d := a.doc()
	d.root = tiny("func outer() {\n\tif ready {\n\t\tfor running {\n" + strings.Repeat("\t\t\twork()\n", 45) + "\t\t}\n\t}\n}\n" + strings.Repeat("next()\n", 40))
	d.saved = d.root
	a.prefs.StickyScroll, a.prefs.Breadcrumbs = true, true
	return a
}

func TestScopeHeaders(t *testing.T) {
	a := scopeFixture()
	d := a.doc()
	s := a.editorList()
	if s.top() <= a.barHeight() || a.pinned(s, d, s.origin()).n != 0 {
		t.Fatal(s)
	}
	s.moveTo(20 * a.lh)
	p := a.pinned(s, d, s.origin())
	if p.n != 3 || p.lines != [3]int{0, 1, 2} {
		t.Fatal(p)
	}
	labels := d.scopeData(goCode).symbols(d.root, 20)
	if !slices.Equal(labels, []scopeLabel{{0, "outer"}, {1, "if"}, {2, "for"}}) {
		t.Fatal(labels)
	}
	d.set(point(d.root.start(21)))
	a.reveal()
	if s.destination() > float64(18*a.lh+codePad) {
		t.Fatal("caret covered", s.destination())
	}
	a.stopScroll()
	s.moveTo(53 * a.lh)
	if p := a.pinned(s, d, s.origin()); p.n != 0 {
		t.Fatal(p)
	}
	a.prefs.Breadcrumbs = false
	if a.editorList().top() != a.barHeight() {
		t.Fatal("unused bar")
	}
	a.prefs.StickyScroll = false
	if a.pinned(s, d, s.top()-20*a.lh).n != 0 {
		t.Fatal("disabled")
	}
}

func TestScopeRangeAndEdit(t *testing.T) {
	d := &document{root: tiny("func distant() {\n" + strings.Repeat("\twork()\n", 900) + "}\n"), carets: []cursor{point(0)}}
	if p := d.scopeData(goCode).parents(d.root, 880); p.n != 0 {
		t.Fatal("unbounded", p)
	}
	d.foldVersion = d.version
	d.foldHints = makeFoldSet([]foldRange{{StartLine: 0, EndLine: 901}}, 902)
	if p := d.scopeData(goCode).parents(d.root, 880); p.n != 1 || p.parents[0] != 0 {
		t.Fatal(p)
	}
	d.typeText("// ", false)
	if labels := d.scopeData(goCode).symbols(d.root, 5); len(labels) != 0 {
		t.Fatal("stale", labels)
	}
}

func TestScopeMarkdownPython(t *testing.T) {
	for _, tc := range []struct {
		kind syntaxKind
		text string
		want []scopeLabel
	}{
		{markdown, "# Top\n## First\n## Second\ntext", []scopeLabel{{0, "Top"}, {2, "Second"}}},
		{pythonCode, "class Example:\n    def run(self):\n        return 2\n        pass", []scopeLabel{{0, "Example"}, {1, "run"}}},
	} {
		d := &document{root: tiny(tc.text)}
		if got := d.scopeData(tc.kind).symbols(d.root, 3); !slices.Equal(got, tc.want) {
			t.Fatal(got)
		}
	}
}

func TestScopeClicks(t *testing.T) {
	a := scopeFixture()
	d := a.doc()
	d.set(point(d.root.start(17)))
	b := box{a.codeX(), a.editorList().top(), 180, a.lh}
	a.scopeTarget(b, d, 1, "", "")
	if a.editorRegion(b.x+5, b.y+5) == editorText {
		t.Fatal("text hover underneath header")
	}
	clickAt(a, b.x+5, b.y+5)
	if d.main().Head != d.root.start(1)+1 || a.focus != "code" {
		t.Fatal(d.main(), a.focus)
	}
}

func BenchmarkScopeLookup(b *testing.B) {
	d := &document{root: tiny(strings.Repeat("func outer() {\n\tif ready {\n"+strings.Repeat("\t\twork()\n", 200)+"\t}\n}\n", 500))}
	c := d.scopeData(goCode)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c.parents(d.root, 80000+i%10000)
	}
}

func TestScopeWrapAndFold(t *testing.T) {
	a := wrapApp("wrapped.go", "func outer() {\n\tif ready {\n"+strings.Repeat("\t\twork(with, several, arguments, that, wrap)\n", 50)+"\t}\n}\n", 25)
	a.h = 700
	d := a.doc()
	s := a.editorList()
	if a.viewRow(5) <= 5 {
		t.Fatal("fixture did not wrap")
	}
	s.moveTo(a.viewRow(5)*a.lh + codePad)
	if p := a.pinned(s, d, s.origin()); p.n != 2 || p.lines[1] != 1 {
		t.Fatal(p)
	}
	d.folds = makeFoldSet([]foldRange{{StartLine: 1, EndLine: 52}}, d.root.lines())
	s = a.editorList()
	s.moveTo(2*a.lh + codePad)
	if p := a.pinned(s, d, s.origin()); p.n > 1 || p.n == 1 && p.lines[0] != 0 {
		t.Fatal("folded child stayed pinned", p)
	}
}

func TestScopePush(t *testing.T) {
	a := scopeFixture()
	s := a.editorList()
	s.moveTo((48-2)*a.lh + codePad + 7)
	if p := a.pinned(s, a.doc(), s.origin()); p.n != 3 || p.push != 7 {
		t.Fatal(p)
	}
}

func BenchmarkScopeCached(b *testing.B) {
	a := scopeFixture()
	d := a.doc()
	s := a.editorList()
	s.moveTo(15 * a.lh)
	for b.Loop() {
		a.pinned(s, d, s.origin())
		d.scopeData(goCode).symbols(d.root, 20)
	}
}

func TestScopeSplit(t *testing.T) {
	a := previewApp(t)
	a.h = 700
	a.open("a.go")
	d := a.doc()
	d.root = scopeFixture().doc().root
	d.saved = d.root
	d.set(point(d.root.start(19)))
	a.editorList().moveTo(13 * a.lh)
	a.splitEditor(false)
	a.layoutGroups()
	a.editorList().moveTo(0)
	d.set(point(0))
	other := a.groups.root.first.leaf
	var hit box
	a.withGroup(other, func(d *document) {
		s := a.editorList()
		p := a.pinned(s, d, s.origin())
		if p.n != 3 {
			t.Fatal("parked headers", p)
		}
		hit = box{a.codeX(), s.top(), 120, a.lh}
		a.scopeTarget(hit, d, 1, "", "")
	})
	clickAt(a, hit.x+4, hit.y+5)
	if a.groups.focus != other || d.main().Head != d.root.start(1)+1 {
		t.Fatal("click did not jump in the correct group")
	}
	a.withGroup(a.groups.root.second.leaf, func(d *document) {
		if d.main().Head != 0 || d.row != 0 {
			t.Fatal("moved the other group")
		}
	})
}

func TestScopeSettings(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := scopeFixture()
	a.win = &window{pixelScale: 1}
	a.settings = &settingsPage{}
	a.Font = a.prefs.FontSize
	a.changeSetting(stickyScrollSetting)
	if a.prefs.StickyScroll || !a.prefs.Breadcrumbs {
		t.Fatal("independent scroll preference")
	}
	a.changeSetting(breadcrumbSetting)
	p, err := loadPreferences()
	must(t, err)
	if p.StickyScroll || p.Breadcrumbs || a.editorList().inset != 0 {
		t.Fatal("navigation settings did not persist")
	}
}
