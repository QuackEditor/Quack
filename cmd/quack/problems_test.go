package main

import (
	"slices"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

func problemAtLine(severity, line, column int, message string) lspbridge.Diagnostic {
	d := lspbridge.Diagnostic{Severity: severity, Message: message}
	d.Range.Start = lspbridge.Position{Line: line, Character: column}
	d.Range.End = lspbridge.Position{Line: line, Character: column + 1}
	return d
}

func problemsApp(t *testing.T) *app {
	t.Helper()
	a := scrollApp()
	a.w, a.h, a.scale = 960, 700, 1
	a.current().Name = "demo.ts"
	a.prefs.EnableLSP = true
	prepareStatusPainter(a)
	a.files, a.ui.glyphs = a.small, a.small.glyphs
	a.doc().src = &source{}
	var items []lspbridge.Diagnostic
	for i := 40; i > 0; i-- {
		items = append(items, problemAtLine(lspbridge.Warning, i, 2, "warning"))
	}
	items = append(items, problemAtLine(lspbridge.Error, 70, 4, "error"), problemAtLine(3, 1, 0, "hint"))
	a.doc().problems = sortProblems(items)
	return a
}

func TestProblemsOrder(t *testing.T) {
	a := problemsApp(t)
	items := a.problems()
	if errors, warnings := countProblems(items); errors != 1 || warnings != 40 {
		t.Fatal("wrong counts", errors, warnings)
	}
	if items[0].Message != "error" || items[1].Range.Start.Line != 1 || items[40].Range.Start.Line != 40 {
		t.Fatal("expected errors first, then file order")
	}
	a.prefs.EnableLSP = false
	if len(a.problems()) != 0 {
		t.Fatal("problems shown without a server")
	}
}

// The list must not blink while the server checks an edit.
func TestProblemsKeepLastReport(t *testing.T) {
	a := scrollApp()
	a.current().Name = "demo.ts"
	a.prefs.EnableLSP = true
	defer a.stopLSP()
	now := time.Now()
	a.tickDiagnostics(now)
	d := &a.lsp.diagnostics
	report := func(items ...lspbridge.Diagnostic) {
		a.lsp.reports <- &lspbridge.DiagnosticReport{Revision: d.revision, Items: items}
		a.tickDiagnostics(now)
	}
	report(problemAtLine(lspbridge.Error, 0, 0, "bad"))
	a.doc().version++
	a.tickDiagnostics(now)
	if len(d.items) != 0 || len(a.problems()) != 1 {
		t.Fatal("an edit cleared the list", len(d.items), len(a.problems()))
	}
	report()
	if len(a.problems()) != 0 {
		t.Fatal("fixed problems stayed listed")
	}
}

func TestProblemsPanel(t *testing.T) {
	a := problemsApp(t)
	a.drawStatus()
	b := a.status.problems
	if b.w == 0 || b.x+b.w > a.status.cursor.x {
		t.Fatal("expected the count before the line and column", b, a.status.cursor)
	}
	if a.editorBottom() != a.contentBottom() {
		t.Fatal("a closed panel takes room")
	}
	clickAt(a, b.x+5, b.y+5)
	p := a.problemsPanel()
	if p.h == 0 || p.x != a.Width || p.y+p.h != a.contentBottom() {
		t.Fatal("the count did not open the panel", p)
	}
	if s := a.editorList(); s.top()+s.height != p.y || a.sidebarList().top()+a.sidebarList().height != a.contentBottom() {
		t.Fatal("the panel should only shorten the editor")
	}
	if a.editorRegion(p.x+50, p.y+5) != outsideEditor {
		t.Fatal("the editor takes clicks inside the panel")
	}

	// A row jumps to its source, and Go Back returns.
	s := a.problemsList()
	clickAt(a, a.Width+80, s.origin()+s.stride/2)
	root := a.doc().root
	if head := a.doc().main().Head; head != root.start(70)+4 || a.focus != "code" {
		t.Fatal("jumped to the wrong place", head, a.focus)
	}
	if a.currentProblem(a.problems()) != 0 {
		t.Fatal("the problem at the caret is not marked")
	}

	// The wheel scrolls the list and leaves the text alone.
	a.stopScroll()
	a.prefs.ScrollSpeed = 1
	row := a.doc().row
	a.mouse(event{kind: evWheel, x: a.Width + 80, y: s.top() + 20, dy: -1})
	for i := 0; i < 100 && a.scrolling(); i++ {
		a.animateScroll(time.Now().Add(time.Duration(i) * 16 * time.Millisecond))
	}
	if a.doc().problemRow == 0 || a.doc().row != row {
		t.Fatal("the wheel scrolled the wrong list", a.doc().problemRow, a.doc().row-row)
	}

	c := a.problemsClose()
	clickAt(a, c.x+c.w/2, c.y+c.h/2)
	if a.ProblemsPanel || a.problemsPanel().h != 0 {
		t.Fatal("the close button left the panel open")
	}
}

func TestProblemsResize(t *testing.T) {
	a := problemsApp(t)
	a.toggleProblems()
	normal := a.problemsHeight()
	h := a.problemsHandle()
	x, y := h.x+200, h.y+h.h/2
	drag := func(to int) {
		a.mouse(event{kind: evDown, button: 1, clicks: 1, x: x, y: a.problemsPanel().y})
		a.mouse(event{kind: evMouse, x: x, y: to})
		a.mouse(event{kind: evUp, button: 1, x: x, y: to})
	}
	drag(y - 100)
	if a.problemsHeight() != normal+100 || a.drag != "" {
		t.Fatal("the edge did not follow the pointer", normal, a.problemsHeight())
	}
	_, least, most := a.problemsLimits()
	drag(0)
	if a.problemsHeight() != most {
		t.Fatal("the panel covers the editor", a.problemsHeight(), most)
	}
	drag(a.h)
	if a.problemsHeight() != least {
		t.Fatal("the panel can disappear", a.problemsHeight(), least)
	}
	a.mouse(event{kind: evDown, button: 1, clicks: 2, x: x, y: a.problemsPanel().y})
	if a.problemsHeight() != normal {
		t.Fatal("double-click did not restore the height")
	}
}

func TestProblemsHover(t *testing.T) {
	a := problemsApp(t)
	a.toggleProblems()
	hovered := func() bool {
		a.list = nil
		a.drawProblems()
		return slices.ContainsFunc(a.list, func(q quad) bool { return q.color == a.hover })
	}
	p, s := a.problemsPanel(), a.problemsList()
	a.mx, a.my = p.x+60, s.origin()+2
	if !hovered() {
		t.Fatal("expected a highlighted row")
	}
	for _, y := range []int{p.y - 1, p.y + 1, p.y + problemsBar/2, a.contentBottom() + 2} {
		if a.my = y; hovered() {
			t.Fatal("a row lights up from outside the list", y-p.y)
		}
	}
}

// A line that an edit removed must not leave the document's bounds.
func TestStaleProblem(t *testing.T) {
	a := problemsApp(t)
	a.doc().root = tiny("one\ntwo")
	a.openProblem(0)
	if head := a.doc().main().Head; head != a.doc().root.start(1) {
		t.Fatal("expected the last line", head)
	}
}
