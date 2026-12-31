package main

import (
	"strings"
	"testing"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

func TestExtensionDiff(t *testing.T) {
	a, c := openTestView(t)
	answerQuack(t, a, c, extbridge.ListItems, testItems)
	r := a.extensions.runs[1]
	r.ext.API = 16
	r.origin = a.extensionOrigin()
	doc := a.doc()
	count := len(a.Tabs)
	line, missing := 8, 49
	q := extensionDiff{Run: 1, ID: "repo/345", Title: "#345", Files: []extensionDiffFile{
		{Path: "src/a.go", Patch: "@@ -9,2 +9,2 @@ fn\n-old\n+new\n tail\n", Annotations: []diffAnnotation{
			{Side: "old", Line: &line, Author: "Ada", Body: "Why?"}, {Line: &line, Author: "Tom", Body: "Fixed"}, {Line: &missing, Body: "Other"},
		}},
		{Path: "img.png", Status: "added"},
	}}
	show := func() {
		t.Helper()
		if reply := askQuack(t, a, c, "ui.showDiff", q); reply.Error != nil {
			t.Fatal(reply.Error)
		}
	}
	show()
	o := a.overview()
	if o == nil || o.count != 2 || o.added != 1 || o.removed != 1 || a.doc() != nil || a.inspection() != nil || len(a.Tabs) != count+1 {
		t.Fatal("expected an isolated read-only tab")
	}
	rows := o.files[0].lines
	if len(rows) != 7 || rows[2].text != "Ada · Why?" || rows[4].text != "Tom · Fixed" || !strings.Contains(rows[6].text, "50") || o.files[1].info == "" {
		t.Fatal(rows)
	}
	o.picked = true
	o.head = overviewSpot{0, 6}
	if o.selection() != "old\nnew\ntail\n" {
		t.Fatal(o.selection())
	}
	if saved, _ := a.checkpointTabs(); len(saved) != count {
		t.Fatal("persisted an extension patch")
	}
	a.w, a.h = 1000, 700
	overviewGlyphs(a)
	a.codeView()
	a.openOverview(o, overviewRow{file: 0, line: overviewHead})
	if !o.files[0].folded || a.inspection() != nil {
		t.Fatal("expected fold without Git")
	}
	show()
	if len(a.Tabs) != count+1 || a.overview() == o {
		t.Fatal("did not refresh the existing tab")
	}
	a.closePreview()
	if a.doc() != doc || len(a.Tabs) != count {
		t.Fatal("lost original buffer")
	}
}

func TestExtensionDiffBounds(t *testing.T) {
	for _, f := range []extensionDiffFile{{Path: "../a"}, {Path: "/x"}, {Path: "a", Patch: "+no header"}, {Path: "a", Patch: "@@ -1 +1 @@\n+x\n+y"}, {Path: "a", Annotations: []diffAnnotation{{Side: "bad"}}}} {
		q := extensionDiff{Title: "Sample", ID: "test", Files: []extensionDiffFile{f}}
		if _, err := q.overview(); err == nil {
			t.Fatal(f)
		}
	}
}

func TestExtensionPartialPatch(t *testing.T) {
	f := overviewFile{name: "a.ts"}
	src := extensionDiffFile{Patch: "@@ -0,0 +1,3 @@\n+first"}
	must(t, src.rows(&f))
	if f.info == "" || f.added != 1 {
		t.Fatal("unmarked partial patch")
	}
	f = overviewFile{name: "b"}
	src = extensionDiffFile{Annotations: make([]diffAnnotation, overviewFileLines+1)}
	must(t, src.rows(&f))
	if f.comments != overviewFileLines || len(f.lines) != overviewFileLines || f.info == "" {
		t.Fatal("unbounded review notes")
	}
}
