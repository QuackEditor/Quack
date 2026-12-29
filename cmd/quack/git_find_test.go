package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func checkDiffFind(t *testing.T, a *app, label string) {
	t.Helper()
	awaitScan(t, a)
	l := a.dialogLayout()
	if a.findMode() != "find" || l.panel.h == 0 || l.parts[toggleReplace].w != 0 || l.parts[replaceField].w != 0 || a.matchSummary().label != label {
		t.Fatalf("expected Find only, %q, got %q %q %q", label, a.dialog, a.focus, a.matchSummary().label)
	}
}

func TestFindCommitDiff(t *testing.T) {
	root, run := gitFixture(t)
	write := func(name, text string) { must(t, os.WriteFile(filepath.Join(root, name), []byte(text), 0644)) }
	write("a.go", "shared hit\nold hit\nold hit 2\nend\n")
	run("add", ".")
	run("commit", "-qm", "base")
	write("a.go", "shared hit\nnew hit\nnew hit 2\nend\n")
	write("b.go", strings.Repeat("x\n", 45)+strings.Repeat("y", 130)+"hit here\n")
	run("add", ".")
	run("commit", "-qm", "changes")
	a := historyApp(t, root)
	a.w, a.h = 1040, 480
	prepareStatusPainter(a)
	overviewGlyphs(a)
	a.open("a.go")
	a.typed("draft")
	d := a.doc()
	caret := d.main()
	a.toggleHistory()
	waitHistory(t, a)
	a.chooseHistory(historyIndex(t, a, "changes"), -1, false)
	waitHistory(t, a)
	o := a.overview()
	a.overviewList()
	a.foldOverview(o, 1)
	press(a, "F", ctrl)
	a.typed("hit")
	checkDiffFind(t, a, "1 of 6")
	if !o.files[1].folded || a.doc() != nil || a.overviewList().height+a.overviewList().top() != a.dialogLayout().panel.y {
		t.Fatal("wrong overview or panel bounds")
	}
	a.codeView()
	press(a, "H", ctrl)
	press(a, "R", ctrl|alt)
	press(a, "Return", shift)
	checkDiffFind(t, a, "6 of 6")
	if o.files[1].folded || a.finder.diff.hit.file != 1 || a.overviewList().destination() == 0 {
		t.Fatal("did not reveal wrapped match in folded file")
	}
	clickPart(a, nextMatch)
	checkDiffFind(t, a, "1 of 6")
	press(a, "F3", 0)
	checkDiffFind(t, a, "2 of 6")
	press(a, "F", ctrl)
	a.typed("b.go")
	checkDiffFind(t, a, "1 of 1")
	if a.finder.diff.hit.line != overviewHead {
		t.Fatal("missing file name")
	}
	press(a, "Escape", 0)
	if a.findOpen() || a.overview() != o || a.patchFind() != nil {
		t.Fatal("Escape left the overview")
	}
	a.inspectFile(a.inspection(), 0)
	waitHistory(t, a)
	a.keepDiff()
	p := a.revision
	for _, layout := range []string{unifiedLayout, splitLayout, "gutter"} {
		a.prefs.DiffLayout = layout
		if layout == "gutter" {
			p.toggleSplit()
		}
		a.bindEditor()
		press(a, "F", ctrl)
		a.typed("hit")
		checkDiffFind(t, a, "1 of 5")
		press(a, "Return", 0)
		checkDiffFind(t, a, "2 of 5")
		if p.right || a.doc().main() != (cursor{15, 18}) {
			t.Fatal("missing removal", layout, p.right, a.doc().main())
		}
		clickPart(a, nextMatch)
		if layout != splitLayout {
			press(a, "F3", 0)
		}
		if layout == "gutter" {
			if p.open == nil || !a.finder.diff.hit.right {
				t.Fatal("addition hidden in gutter")
			}
		} else if !p.right || a.doc().main() != (cursor{15, 18}) {
			t.Fatal("missing addition", layout, p.right, a.doc().main())
		}
		press(a, "H", ctrl)
		a.dialogAction(replaceEvery)
		if a.dialog != "find" || p.old.dirty() || p.draft.dirty() {
			t.Fatal("editable commit", layout)
		}
		press(a, "Escape", 0)
		press(a, "F3", shift)
		if a.findOpen() || a.finder.diff.hit.right {
			t.Fatal("repeat backwards after Escape", layout)
		}
	}
	if d != a.Tabs[0].doc || d.main() != caret || !d.dirty() {
		t.Fatal("modified draft")
	}
}

func TestFindChangesOverview(t *testing.T) {
	a := gitTreeApp(t)
	a.h = 500
	a.toggleGitView()
	prepareStatusPainter(a)
	overviewGlyphs(a)
	for _, staged := range []bool{false, true} {
		o := &commitOverview{files: []overviewFile{{name: "path", lines: []overviewLine{
			{sign: '-', text: "cat cats"}, {sign: '+', text: "Cat cat"},
		}}}}
		a.review = &gitReview{item: entry{dir: true, staged: staged}, page: o, cancel: func() {}}
		a.focus = "tree"
		press(a, "F", ctrl)
		a.typed("cat")
		checkDiffFind(t, a, "1 of 3")
		press(a, "W", alt)
		checkDiffFind(t, a, "1 of 2")
		clickPart(a, caseOption)
		checkDiffFind(t, a, "1 of 3")
		clickPart(a, prevMatch)
		checkDiffFind(t, a, "3 of 3")
		if o.picked || o.selection() != "" {
			t.Fatal("changed the line selection")
		}
		press(a, "Escape", 0)
		press(a, "F3", 0)
		if a.finder.diff.current != 1 || a.patchFind() == nil {
			t.Fatal("F3 did not wrap")
		}
		a.options = matchOptions{}
	}
	a.review = &gitReview{item: entry{name: "x", staged: true}, reviewData: reviewData{lines: []reviewLine{{'-', 0, "last"}, {'+', 0, "first"}}}, diffPick: diffPick{anchor: -1, head: -1}}
	a.focus = "review"
	press(a, "F", ctrl)
	a.typed("first")
	checkDiffFind(t, a, "1 of 1")
	if a.review.selection() != nil || a.finder.diff.hit.line != 1 {
		t.Fatal("search selected lines for staging")
	}
}

func TestFindLargeOverview(t *testing.T) {
	a := gitTreeApp(t)
	a.toggleGitView()
	a.h = 500
	o := &commitOverview{files: []overviewFile{{name: "a", lines: make([]overviewLine, 1500)}}}
	for i := range o.files[0].lines {
		o.files[0].lines[i].text = "x x x x x x x x"
	}
	a.review = &gitReview{page: o, cancel: func() {}}
	press(a, "F", ctrl)
	a.typed("x")
	if a.scanning == nil {
		t.Fatal("large patch scanned on UI thread")
	}
	checkDiffFind(t, a, "1 of 12000")
	press(a, "Return", shift)
	checkDiffFind(t, a, "12000 of 12000")
	if a.finder.diff.hit.line != 1499 {
		t.Fatal("missing last match")
	}
	press(a, "F", ctrl)
	a.typed("new")
	press(a, "Escape", 0)
	a.syncFind()
	if a.scanning != nil || !a.findOpen() {
		t.Fatal("canceled search restarted")
	}
	a.typed("er")
	a.review.page = &commitOverview{}
	awaitScan(t, a)
	a.syncFind()
	if a.finder.diff.page == o || a.finder.diff.total != 0 {
		t.Fatal("stale worker result")
	}
}

func TestFindPinnedDiff(t *testing.T) {
	a := gitTreeApp(t)
	a.h = 500
	a.open("a.go")
	a.prefs.KeepFind = true
	press(a, "H", ctrl)
	a.typed("world")
	a.replacement.set("draft")
	a.blurFind()
	a.toggleGitView()
	o := &commitOverview{files: []overviewFile{{name: "a.go", folded: true, lines: []overviewLine{{sign: '+', text: "world"}}}}}
	a.review = &gitReview{page: o, cancel: func() {}}
	a.syncFind()
	checkDiffFind(t, a, "1 match")
	if !o.files[0].folded {
		t.Fatal("pinned query changed the fold on open")
	}
	clickPart(a, nextMatch)
	checkDiffFind(t, a, "1 of 1")
	if o.files[0].folded {
		t.Fatal("did not reveal result")
	}
	a.closeGitView()
	a.syncFind()
	if a.findMode() != "replace" || a.replacement.text != "draft" || a.finder.diff.page != nil {
		t.Fatal("lost pinned replace or held the old overview")
	}
}

func TestFindLoadingOverview(t *testing.T) {
	a := gitTreeApp(t)
	a.h = 500
	a.toggleGitView()
	loading := make(chan overviewResult, 1)
	o := &commitOverview{loading: loading}
	a.review = &gitReview{page: o, cancel: func() {}}
	press(a, "F", ctrl)
	a.typed("needle")
	press(a, "Return", 0)
	press(a, "H", ctrl)
	if a.findMode() != "find" || a.field.text != "needle" || a.finder.diff.ready {
		t.Fatal("lost Find while opening the patch")
	}
	loading <- overviewResult{files: []overviewFile{{name: "needle.go", info: "Binary file"}}}
	a.pollOverview(o)
	a.syncFind()
	checkDiffFind(t, a, "1 of 1")
}
