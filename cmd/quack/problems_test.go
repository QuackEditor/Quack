package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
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
	a.session.problems.update(&lspbridge.ProjectReport{Group: "typescript", Reset: true, Files: map[string][]lspbridge.Diagnostic{
		"demo.ts": items, "a/first.ts": {problemAtLine(lspbridge.Warning, 3, 0, "other")},
	}})
	return a
}

func TestProblemsByFile(t *testing.T) {
	a := problemsApp(t)
	rows := a.problemRows()
	if errors, warnings := a.problemCounts(); errors != 1 || warnings != 41 || len(rows) != 44 {
		t.Fatal("wrong counts", errors, warnings, len(rows))
	}
	if rows[0].item != nil || rows[0].name != "demo.ts" || rows[0].errors != 1 || rows[0].warnings != 40 {
		t.Fatal("expected the file with errors first", rows[0])
	}
	if rows[1].item.Message != "error" || rows[2].item.Range.Start.Line != 1 || rows[41].item.Range.Start.Line != 40 {
		t.Fatal("expected errors first, then file order")
	}
	if rows[42].item != nil || rows[42].name != "a/first.ts" || rows[43].item.Message != "other" {
		t.Fatal("missing the second file")
	}

	a.openProblem(0)
	if rows = a.problemRows(); len(rows) != 3 || rows[1].name != "a/first.ts" {
		t.Fatal("the heading did not fold its file", len(rows))
	}
	a.openProblem(0)
	if len(a.problemRows()) != 44 {
		t.Fatal("the heading did not unfold its file")
	}

	// Problems anywhere in the project show in any file.
	a.current().Name = "README"
	if len(a.problemRows()) != 44 {
		t.Fatal("problems disappeared in a file without a server")
	}
	a.prefs.EnableLSP = false
	if len(a.problemRows()) != 0 {
		t.Fatal("problems shown with LSP off")
	}
}

func TestProblemReports(t *testing.T) {
	bad := []lspbridge.Diagnostic{problemAtLine(lspbridge.Error, 0, 0, "bad")}
	report := func(group string, reset bool, files map[string][]lspbridge.Diagnostic) *lspbridge.ProjectReport {
		return &lspbridge.ProjectReport{Group: group, Reset: reset, Files: files}
	}
	var p projectProblems
	var inbox problemInbox
	// Reports that arrive between two frames add up.
	inbox.add(report("go", true, nil))
	inbox.add(report("go", false, map[string][]lspbridge.Diagnostic{"a.go": bad}))
	inbox.add(report("go", false, map[string][]lspbridge.Diagnostic{"b.go": bad}))
	r := inbox.take()
	if r == nil || !r.Reset || len(r.Files) != 2 || inbox.take() != nil {
		t.Fatal("lost a report", r)
	}
	p.update(r)
	p.update(report("typescript", true, map[string][]lspbridge.Diagnostic{"c.ts": bad}))
	if p.errors != 3 {
		t.Fatal("another server's start removed problems", p.errors)
	}
	p.update(report("go", false, map[string][]lspbridge.Diagnostic{"a.go": nil}))
	if p.errors != 2 || p.files["b.go"] == nil {
		t.Fatal("clearing one file changed others", p.files)
	}
	p.update(report("go", true, nil))
	if p.errors != 1 || p.files["c.ts"] == nil {
		t.Fatal("a new server kept what the old one found", p.files)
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
	report := func(items ...lspbridge.Diagnostic) {
		a.lsp.project.add(&lspbridge.ProjectReport{Group: "typescript", Files: map[string][]lspbridge.Diagnostic{"demo.ts": items}})
		a.tickDiagnostics(now)
	}
	report(problemAtLine(lspbridge.Error, 0, 0, "bad"))
	a.doc().version++
	a.tickDiagnostics(now)
	if len(a.problemRows()) != 2 {
		t.Fatal("an edit cleared the list")
	}
	report()
	if len(a.problemRows()) != 0 {
		t.Fatal("fixed problems stayed listed")
	}
}

func TestProblemsInOpenTabs(t *testing.T) {
	a := keyApp(t, regularMode, "package a\n")
	a.prefs.EnableLSP = true
	approveTestServers(a)
	for _, name := range []string{"one.ts", "two.js", "three.ts"} {
		must(t, os.WriteFile(filepath.Join(a.root, name), []byte("let x\n"), 0600))
		a.openMode(name, false)
	}
	s, err := a.lspSnapshot(lspbridge.Diagnostics, 0, "")
	must(t, err)
	if s.query.WholeProject || s.query.Name != "three.ts" || !slices.Equal(s.query.Open, []string{"one.ts", "two.js"}) {
		t.Fatal("expected the other TypeScript tabs", s.query.Name, s.query.Open)
	}
	a.languageClient()
	defer a.stopLSP()
	bad := []lspbridge.Diagnostic{problemAtLine(lspbridge.Error, 0, 0, "bad")}
	a.lsp.project.add(&lspbridge.ProjectReport{Group: "typescript", Files: map[string][]lspbridge.Diagnostic{"one.ts": bad, "two.js": bad, "lib.ts": bad}})
	a.lsp.project.pending.Files["a.go"] = bad
	now := time.Now()
	a.tickDiagnostics(now)
	d := &a.lsp.diagnostics
	d.due = time.Time{}
	a.tickDiagnostics(now)
	if !d.due.IsZero() {
		t.Fatal("asked again without a change")
	}
	a.removeTab(slices.IndexFunc(a.Tabs, func(t *tab) bool { return t.Name == "one.ts" }), true)
	a.lsp.project.add(&lspbridge.ProjectReport{Group: "typescript", Files: map[string][]lspbridge.Diagnostic{"one.ts": bad}})
	a.tickDiagnostics(now)
	files := a.session.problems.files
	if files["one.ts"] != nil || files["two.js"] == nil || files["lib.ts"] != nil || files["a.go"] == nil {
		t.Fatal("expected problems only for open tabs", files)
	}
	if d.due.IsZero() {
		t.Fatal("did not tell the server about the closed tab")
	}

	a.activate(slices.IndexFunc(a.Tabs, func(t *tab) bool { return t.Name == "a.go" }))
	if s, err = a.lspSnapshot(lspbridge.Diagnostics, 0, ""); err != nil || len(s.query.Open) != 0 {
		t.Fatal("sent TypeScript tabs to gopls", s.query.Open, err)
	}
}

func TestDiagnosticScopeSetting(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := settingsApp(960)
	a.prefs.EnableLSP = true
	a.current().Name = "active.ts"
	a.showCategory(codeAssistance)
	defer a.stopLSP()
	choose := func(id setting) {
		t.Helper()
		a.settingsView()
		for _, c := range a.settings.controls {
			if c.id == id {
				a.clickAt(c.x+c.w/2, c.y+c.h/2)
				p, err := loadPreferences()
				must(t, err)
				s, err := a.lspSnapshot(lspbridge.Diagnostics, 0, "")
				must(t, err)
				if p.WholeProjectDiagnostics != (id == wholeProjectSetting) || s.query.WholeProject != p.WholeProjectDiagnostics {
					t.Fatal("diagnostic scope did not reach settings and helper", id)
				}
				return
			}
		}
		t.Fatal("missing diagnostic setting", id)
	}
	choose(wholeProjectSetting)
	client := a.languageClient()
	bad := []lspbridge.Diagnostic{problemAtLine(lspbridge.Error, 0, 0, "bad")}
	p := &a.session.problems
	p.publish("extension", map[string][]lspbridge.Diagnostic{"other.ts": bad})
	client.project.add(&lspbridge.ProjectReport{Group: "typescript", Files: map[string][]lspbridge.Diagnostic{"active.ts": bad, "closed.ts": bad}})
	a.tickDiagnostics(time.Now())
	if len(p.shown) != 3 {
		t.Fatal("missing project problems", p.shown)
	}
	choose(openedFilesSetting)
	if client.ctx.Err() == nil || len(p.shown) != 2 || p.shown["active.ts"] == nil || p.shown["other.ts"] == nil {
		t.Fatal("switching scope must cancel old work and keep open tabs and extension results", p.shown)
	}
}

func TestProblemsPanelCloses(t *testing.T) {
	a := problemsApp(t)
	a.languageClient()
	defer a.stopLSP()
	report := func(reset bool, files map[string][]lspbridge.Diagnostic) {
		a.lsp.project.add(&lspbridge.ProjectReport{Group: "typescript", Reset: reset, Files: files})
		a.pollProblems()
	}
	bad := map[string][]lspbridge.Diagnostic{"demo.ts": {problemAtLine(lspbridge.Error, 0, 0, "bad")}}
	a.toggleProblems()
	report(false, map[string][]lspbridge.Diagnostic{"a/first.ts": nil})
	if a.problemsPanel().h == 0 {
		t.Fatal("closed with problems left")
	}
	// A restarted server first reports nothing, then what it finds.
	report(true, nil)
	if a.problemsPanel().h != 0 || a.editorBottom() != a.contentBottom() {
		t.Fatal("an empty panel takes room")
	}
	report(false, bad)
	if a.problemsPanel().h == 0 {
		t.Fatal("a restarted server closed the panel")
	}
	report(false, map[string][]lspbridge.Diagnostic{"demo.ts": nil})
	if a.ProblemsPanel || a.problemsPanel().h != 0 {
		t.Fatal("the panel stayed open without problems")
	}
	report(false, bad)
	if a.problemsPanel().h != 0 {
		t.Fatal("the panel opened by itself")
	}
}

func TestProblemInOtherFile(t *testing.T) {
	a := keyApp(t, regularMode, "package a\n")
	a.prefs.EnableLSP = true
	approveTestServers(a)
	must(t, os.WriteFile(filepath.Join(a.root, "b.go"), []byte("one\n\ttwo three\n"), 0600))
	files := map[string][]lspbridge.Diagnostic{"b.go": {problemAtLine(lspbridge.Error, 1, 5, "bad")}, "gone.go": {problemAtLine(lspbridge.Error, 1, 5, "bad")}}
	a.session.problems.update(&lspbridge.ProjectReport{Group: "go", Files: files})
	a.openProblem(1)
	if a.activeName() != "b.go" || a.current() == nil || !a.current().Preview {
		t.Fatal("did not preview the file", a.activeName())
	}
	for i := 0; i < 1000 && a.doc().src.ready != nil; i++ {
		a.tick()
		time.Sleep(time.Millisecond)
	}
	if at := a.doc().main().Head; at != len("one\n\ttwo ") {
		t.Fatal("jumped to the wrong place", at)
	}
	a.openProblem(3)
	if a.activeName() != "b.go" {
		t.Fatal("opened a missing file")
	}
}

// All of the count takes the color of the worst problem.
func TestProblemCountColor(t *testing.T) {
	a := problemsApp(t)
	for _, want := range []ink{a.red, a.gitChanged} {
		a.list = nil
		a.drawStatus()
		b := a.status.problems
		for _, q := range a.list {
			x := int(q.x)
			if x >= b.x+29 && x < b.x+b.w && q.color == a.fg {
				t.Fatal("part of the count has the usual color")
			}
		}
		if !slices.ContainsFunc(a.list, func(q quad) bool { return int(q.x) >= b.x+29 && int(q.x) < b.x+b.w && q.color == want }) {
			t.Fatal("the count is not colored")
		}
		a.session.problems.update(&lspbridge.ProjectReport{Group: "typescript", Files: map[string][]lspbridge.Diagnostic{"demo.ts": nil}})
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
	clickAt(a, a.Width+80, s.origin()+s.stride+s.stride/2)
	root := a.doc().root
	if head := a.doc().main().Head; head != root.start(70)+4 || a.focus != "code" {
		t.Fatal("jumped to the wrong place", head, a.focus)
	}
	if a.currentProblem(a.problemRows()) != 1 {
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
	if a.session.problems.row == 0 || a.doc().row != row {
		t.Fatal("the wheel scrolled the wrong list", a.session.problems.row, a.doc().row-row)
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
	tools := a.panelTools()
	x, y := (tools.problems.x+tools.problems.w+tools.close.x)/2, h.y+h.h/2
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
	// The header works like the edge.
	y = a.problemsPanel().y + problemsBar/2
	a.mouse(event{kind: evDown, button: 1, clicks: 1, x: x, y: y})
	a.mouse(event{kind: evMouse, x: x, y: y - 50})
	a.mouse(event{kind: evUp, button: 1, x: x, y: y - 50})
	if a.problemsHeight() != normal+50 || a.drag != "" {
		t.Fatal("the header did not resize the panel", normal, a.problemsHeight())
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
	a.openProblem(1)
	if head := a.doc().main().Head; head != a.doc().root.start(1) {
		t.Fatal("expected the last line", head)
	}
}

func sidebarProblemsApp(t *testing.T) *app {
	t.Helper()
	a := problemsApp(t)
	a.icons[iconRight] = a.icons[iconDown]
	a.icons[iconSmallClose] = box{600, 0, 14, 14}
	a.icons[iconWarning] = box{620, 0, 14, 14}
	a.sizedDisks = map[int]box{14: {w: 14, h: 14}, 12: {w: 12, h: 12}}
	a.lights = map[lightProfile]box{{6, 12}: {w: 13, h: 12}}
	a.squiggleMask = box{500, 500, 128, 3}
	return a
}

func TestSidebarProblemSquiggles(t *testing.T) {
	a := sidebarProblemsApp(t)
	a.entries = []entry{{name: "demo.ts"}, {name: "a/first.ts", depth: 1}, {name: "first.ts"}}
	a.git.branch = "main"
	a.git.paths = map[string]gitMark{"demo.ts": {kind: gitUntracked}}
	pane, _ := a.sidebarPanes()
	draw := func() []quad {
		a.list = nil
		a.drawSidebarPane(pane)
		var waves []quad
		for _, q := range a.list {
			if q.u == 500 {
				waves = append(waves, q)
			}
		}
		return waves
	}
	waves := draw()
	if !slices.ContainsFunc(a.list, func(q quad) bool {
		return q.x == 36 && q.color == a.gitNew
	}) {
		t.Fatal("error underline replaced the untracked filename color")
	}
	if len(waves) != 2 || waves[0].color != a.red || waves[1].color != a.gitChanged {
		t.Fatalf("expected one error and one warning underline, got %+v", waves)
	}
	for i, name := range []string{"demo.ts", "first.ts"} {
		if int(waves[i].x) != 36+i*16 || int(waves[i].w) != a.width(&a.files, name) {
			t.Fatalf("underline misses %s: %+v", name, waves[i])
		}
	}
	checkBadges := func() {
		t.Helper()
		for i, u := range []int16{600, 620} {
			if len(waves) <= i || !slices.ContainsFunc(a.list, func(q quad) bool {
				return q.u == u && q.color == waves[i].color && q.x == waves[i].x+waves[i].w+6 && q.w == 14
			}) {
				t.Fatalf("missing or clipped badge on row %d", i)
			}
		}
	}
	checkBadges()
	a.Width = 112
	waves = draw()
	checkBadges()
	if int(waves[0].x+waves[0].w)+20 > a.Width-32 {
		t.Fatal("error badge overlaps the Git marker gutter")
	}
	a.prefs.EnableLSP = false
	if waves := draw(); len(waves) != 0 {
		t.Fatalf("disabled server still underlines files: %+v", waves)
	}
}

func TestProblemsCopy(t *testing.T) {
	a := problemsApp(t)
	a.toggleProblems()
	p := &a.session.problems
	err := problemAtLine(lspbridge.Error, 4, 2, "missing name\n  expected identifier")
	err.Source, err.Code = "ts", "1003"
	p.update(&lspbridge.ProjectReport{Group: "typescript", Reset: true, Files: map[string][]lspbridge.Diagnostic{
		"src/demo.ts": {err},
		"a.ts":        {problemAtLine(lspbridge.Warning, 0, 0, "unused variable")},
	}})
	r := p.rows[1]
	var single strings.Builder
	writeProblem(&single, r.name, r.item)
	if got := single.String(); got != "src/demo.ts:5:3: error [ts 1003]: missing name\n  expected identifier" {
		t.Fatal("single problem text", got)
	}
	s := a.problemsList()
	button := a.problemCopyButton(s.origin() + s.stride)
	if button.w != s.stride || button.h != s.stride || a.onSplit(button.x) || a.problemAt(button.x, button.y) != 1 || button.x+button.w > a.Width+36-7 {
		t.Fatal("copy button should fit before the severity badge", button)
	}
	a.openProblem(0)
	want := "src/demo.ts:5:3: error [ts 1003]: missing name\n  expected identifier\na.ts:1:1: warning: unused variable\n"
	if got := p.text(); got != want {
		t.Fatalf("copied %q, want %q", got, want)
	}
	for _, width := range []int{960, a.Width + 180} {
		a.w = width
		b := a.panelTools().copy
		close := a.problemsClose()
		if b.x+b.w > a.w || b.y != close.y+close.h || close.x+close.w != a.w {
			t.Fatal("misaligned Problems controls", b, close)
		}
		for _, button := range []box{b, close} {
			if button.w != problemsBar || button.h != problemsBar || !a.overProblemsButton(button.x, button.y) {
				t.Fatal("button does not fill the header", button)
			}
		}
		clickAt(a, close.x, close.y)
		if a.ProblemsPanel || a.drag != "" {
			t.Fatal("close button conflicts with resizing", close)
		}
		a.toggleProblems()
	}
}

func TestProblemsCopyFile(t *testing.T) {
	a := problemsApp(t)
	a.toggleProblems()
	a.openProblem(0)
	p := &a.session.problems
	r := p.rows[0]
	var out strings.Builder
	p.writeFile(&out, r.name)
	if strings.Count(out.String(), "demo.ts:") != 41 || strings.Contains(out.String(), "first.ts") {
		t.Fatal("expected only the folded file's errors and warnings", out.String())
	}
	s := a.problemsList()
	l := a.problemFileLayout(r, s.origin(), a.w)
	if l.button.x != l.countsX+a.problemCountsWidth(problemLabels{"1", "40"}) || l.button.w != s.stride || l.button.h != s.stride || a.problemAt(l.button.x, l.button.y) != 0 {
		t.Fatal("expected a square button after both counts", l)
	}
}

func TestProblemsCopyTimeout(t *testing.T) {
	a := problemsApp(t)
	p := &a.session.problems
	now := time.Now()
	for _, row := range []*problemRow{nil, &p.rows[0], &p.rows[1]} {
		a.paint = false
		p.copiedUntil, p.copiedRow = now.Add(time.Second), row
		if ms := a.inputTimeout(2000, now); ms != 1000 {
			t.Fatalf("idle wake in %d ms", ms)
		}
		a.tickProblemCopy(now.Add(999 * time.Millisecond))
		if a.paint || p.copiedUntil.IsZero() || p.copiedRow != row {
			t.Fatal("confirmation cleared early")
		}
		a.tickProblemCopy(now.Add(time.Second))
		if !a.paint || !p.copiedUntil.IsZero() || p.copiedRow != nil {
			t.Fatal("copy icon was not restored")
		}
	}
}

func TestSidebarCollapsedFolderProblems(t *testing.T) {
	a := sidebarProblemsApp(t)
	a.entries = []entry{{name: "src", dir: true}, {name: "src2", dir: true}}
	a.Expanded = make(map[string]bool)
	errFile := filepath.Join("src", "nested", "deep", "bad.ts")
	warnFile := filepath.Join("src", "a.ts")
	p := &a.session.problems
	p.update(&lspbridge.ProjectReport{Files: map[string][]lspbridge.Diagnostic{
		errFile:  {problemAtLine(lspbridge.Error, 0, 0, "error")},
		warnFile: {problemAtLine(lspbridge.Warning, 0, 0, "warning")},
	}})
	check := func(color ink, icon int16) {
		t.Helper()
		a.list = nil
		pane, _ := a.sidebarPanes()
		a.drawSidebarPane(pane)
		var marks []int16
		for _, q := range a.list {
			if q.u == 500 || q.u == 600 || q.u == 620 {
				if q.color != color {
					t.Fatal("unexpected mark", q)
				}
				marks = append(marks, q.u)
			}
		}
		if icon != 0 && !slices.Equal(marks, []int16{500, icon}) || icon == 0 && len(marks) != 0 {
			t.Fatal("wrong folder marks", marks)
		}
	}
	check(a.red, 600)
	a.Expanded["src"] = true
	check(0, 0)
	a.entries = append(a.entries, entry{name: filepath.Join("src", "nested"), dir: true, depth: 1})
	check(a.red, 600)
	a.Expanded["src"] = false
	a.entries = a.entries[:2]
	p.update(&lspbridge.ProjectReport{Files: map[string][]lspbridge.Diagnostic{errFile: nil}})
	check(a.gitChanged, 620)
	p.update(&lspbridge.ProjectReport{Files: map[string][]lspbridge.Diagnostic{warnFile: nil}})
	check(0, 0)
}

func TestProblemsPanelAcrossGitTabs(t *testing.T) {
	a := problemsApp(t)
	overviewGlyphs(a)
	a.gitView = &gitView{}
	a.toggleProblems()
	panel := a.problemsPanel()
	check := func(s scrollList) {
		t.Helper()
		if b := a.problemsPanel(); b != panel || s.top()+s.height != panel.y {
			t.Fatalf("panel %v, want %v, list ends at %d", b, panel, s.top()+s.height)
		}
		a.list = a.list[:0]
		a.drawEditor(nil)
		if a.status.problems.w == 0 || len(a.list) == a.hold.end {
			t.Fatal("missing problem count or panel")
		}
		a.mouse(event{kind: evDown, button: 1, x: panel.x + 80, y: panel.y - 1})
		if a.drag != "problemSplit" {
			t.Fatalf("Git view took panel resize: %q", a.drag)
		}
		a.drag = ""
	}
	for _, output := range []bool{false, true} {
		if output {
			a.logs.current, a.logs.visible = &outputChannel{label: "Go Tests"}, true
			a.ProblemsPanel = false
		}
		a.review = &gitReview{item: entry{name: "demo.ts", staged: true}}
		check(a.reviewList())
		a.review.page = &commitOverview{}
		check(a.overviewList())
		a.review = nil
		a.current().diff = &keptDiff{page: &commitOverview{}}
		check(a.overviewList())
		a.current().diff = nil
		a.revision = &revisionPreview{old: &document{readOnly: true}}
		if a.problemsPanel() != panel || len(a.problemRows()) == 0 {
			t.Fatal("read-only revision hid project problems")
		}
		a.revision = nil
	}
}
