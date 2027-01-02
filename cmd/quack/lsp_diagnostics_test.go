package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

func TestDiagnosticSync(t *testing.T) {
	a := scrollApp()
	a.current().Name = "demo.ts"
	now := time.Now()
	a.tickDiagnostics(now)
	if a.lsp != nil {
		t.Fatal("disabled LSP created a client")
	}
	a.prefs.EnableLSP = true
	defer a.stopLSP()
	a.tickDiagnostics(now)
	c := a.lsp
	d := &c.diagnostics
	if d.due.IsZero() || c.input != nil {
		t.Fatal("opened helper before dwell")
	}

	// Simulate a slow first check while the draft changes twice.
	var requests bytes.Buffer
	c.input = json.NewEncoder(&requests)
	c.replies = make(chan lspbridge.Reply, 1)
	a.tickDiagnostics(d.due)
	old, pending := d.revision, d.pending
	if pending == nil {
		t.Fatal("opening the tab did not schedule diagnostics")
	}
	for i, text := range []string{"let x", "let x = 1"} {
		a.doc().root = tiny(text)
		a.doc().version++
		a.tickDiagnostics(now.Add(time.Duration(i+1) * time.Second))
	}
	c.reports <- &lspbridge.DiagnosticReport{Revision: old, Items: []lspbridge.Diagnostic{{Message: "old"}}}
	a.tickDiagnostics(d.due)
	if d.pending != pending || len(d.items) != 0 {
		t.Fatal("stale report rendered or new check queued behind busy server")
	}
	c.replies <- lspbridge.Reply{}
	// The worker sends a result before closing the channel. This test
	// consumes the result itself, so wait for closure before polling it.
	for range pending {
	}
	c.replies <- lspbridge.Reply{}
	a.tickDiagnostics(d.due)
	for range d.pending {
	}
	dec := json.NewDecoder(&requests)
	var q lspbridge.Request
	must(t, dec.Decode(&q))
	must(t, dec.Decode(&q))
	if dec.More() || q.Text != "let x = 1" || q.Revision != d.revision || q.Action != lspbridge.Diagnostics {
		t.Fatal("expected only the latest draft", q)
	}
	c.reports <- &lspbridge.DiagnosticReport{Revision: d.revision, Items: []lspbridge.Diagnostic{{Message: "fresh"}}}
	a.tickDiagnostics(now)
	if len(d.items) != 1 || d.items[0].Message != "fresh" {
		t.Fatal("missing updated report")
	}
	c.reports <- &lspbridge.DiagnosticReport{Revision: d.revision}
	a.tickDiagnostics(now.Add(10 * time.Minute))
	if len(d.items) != 0 || d.pending != nil || !d.due.IsZero() {
		t.Fatal("empty report did not clear or idle tab restarted diagnostics")
	}
	a.current().Name = "other.ts"
	a.tickDiagnostics(now)
	if d.revision == q.Revision || d.due.IsZero() {
		t.Fatal("tab switch failed to invalidate diagnostics")
	}
}

func TestDiagnosticStream(t *testing.T) {
	a := scrollApp()
	c := a.languageClient()
	defer a.stopLSP()
	c.replies = make(chan lspbridge.Reply, 1)
	c.receive(strings.NewReader(`{"Report":{"Revision":1}}
{"HoverBlocks":[{"Kind":"paragraph","Parts":[{"Text":"symbol"}]}]}
{"Report":{"Revision":2}}`))
	if r := <-c.replies; r.HoverBlocks.IndexText() != "symbol" || len(c.reports) != 1 || (<-c.reports).Revision != 2 {
		t.Fatal("diagnostics displaced a hover reply or lost the latest set")
	}
}

func issue(level int, message string, from, to lspbridge.Position) lspbridge.Diagnostic {
	i := lspbridge.Diagnostic{Severity: level, Message: message}
	i.Range.Start, i.Range.End = from, to
	return i
}

func TestDiagnosticSquiggle(t *testing.T) {
	for _, dpi := range []scale{1, 1.25, 163.0 / 96, 2} {
		m := squiggleMask(dpi)
		// Each column should cover one logical pixel, even on the slopes.
		for x := 0; x < m.Stride; x++ {
			alpha := 0
			for y := 0; y < m.Rect.Dy(); y++ {
				alpha += int(m.AlphaAt(x, y).A)
			}
			if delta := float64(alpha) - 255*float64(dpi); delta < -1 || delta > 1 {
				t.Fatalf("uneven stroke at %gx, column %d: alpha %d", dpi, x, alpha)
			}
		}

		// Start partway through a wave and cross multiple tile boundaries.
		p := painter{scale: dpi, clip: box{20, 0, 200, 50}}
		p.squiggleMask = box{7, 9, m.Stride, m.Rect.Dy()}
		p.drawSquiggle(-15, 20, 208, 30, 0xffffff)
		x := p.drawX(20)
		for _, q := range p.list {
			if int(q.x) != x || int(q.u) != 7+(x-p.drawX(-15))%m.Stride || int(q.y+q.h) != p.drawY(30) {
				t.Fatalf("misaligned wave at %gx: %+v", dpi, q)
			}
			x += int(q.w)
		}
		if x != p.drawX(208) {
			t.Fatalf("incorrect underline extent at %gx", dpi)
		}
		p.resetAtlas()
		if p.squiggleMask.w != 0 {
			t.Fatal("stale squiggle after atlas reset")
		}
	}
}

func TestDiagnosticBaseline(t *testing.T) {
	// A 12px label on a 163 DPI display. Include a descender like the y in Type.
	p := painter{scale: 163.0 / 96, clip: box{0, 0, 400, 200}}
	p.small.glyphs = map[rune]glyph{
		'h': {dy: -16, at: box{w: 10, h: 16}, advance: 8},
		'p': {dy: -12, at: box{w: 10, h: 17}, advance: 8},
	}
	p.shiftY = scrollShift{logical: 3, physical: 5}
	for _, height := range []int{13, 14, 15, 25} {
		p.lh = height
		for y := 60; y < 70; y++ {
			p.list = p.list[:0]
			p.labelAt(&p.small, 10, p.diagnosticBaseline(y), "hp", 0xffffff)
			above := int(p.list[0].y) - p.drawY(y)
			below := p.drawY(y+height) - int(p.list[1].y+p.list[1].h)
			// A one-pixel drop leaves one or two more pixels above than below.
			if below < 0 || above-below < 1 || above-below > 2 {
				t.Fatalf("height %d at y=%d: %dpx above, %dpx below", height, y, above, below)
			}
		}
	}
}

func TestDiagnosticRanges(t *testing.T) {
	p := func(line, col int) lspbridge.Position { return lspbridge.Position{Line: line, Character: col} }
	d := diagnosticState{doc: &document{root: tiny("\t😀abc\r\nnext\nlast")}, items: []lspbridge.Diagnostic{
		issue(lspbridge.Warning, "multiline", p(0, 3), p(2, 0)),
		issue(lspbridge.Error, "character", p(0, 3), p(0, 4)),
		issue(lspbridge.Error, "split surrogate", p(0, 2), p(0, 4)),
		issue(lspbridge.Error, "empty", p(1, 4), p(1, 4)),
		issue(lspbridge.Error, "reversed", p(0, 4), p(0, 1)),
	}}
	rows := d.visible(0, 2, 4)
	if len(rows) != 2 || len(rows[0].spans) != 2 || len(rows[1].spans) != 2 || rows[2] != nil {
		t.Fatal("wrong multiline end or accepted invalid range", rows)
	}
	first, empty := rows[0].spans[0], rows[1].spans[0]
	if first.item.Message != "character" || first.start != 6 || first.end != 7 || empty.start != 4 || empty.end != 5 {
		t.Fatal("wrong severity order or columns", first, empty)
	}
	if x := d.visible(0, 0, 2)[0].spans[0].start; x != 4 {
		t.Fatal("indentation change kept stale coordinates", x)
	}
}

func TestHebrewDiagnostic(t *testing.T) {
	d := diagnosticState{doc: &document{root: tiny("xשלום")}, items: []lspbridge.Diagnostic{
		issue(lspbridge.Error, "mixed", lspbridge.Position{}, lspbridge.Position{Character: 2}),
	}}
	row := d.visible(0, 0, 4)[0]
	if row == nil || row.count != 1 || len(row.spans) != 2 || row.spans[0].start != 0 || row.spans[0].end != 1 || row.spans[1].start != 4 || row.spans[1].end != 5 {
		t.Fatal("diagnostic failed to follow the selected cells", row)
	}
}

func TestDiagnosticHover(t *testing.T) {
	a := scrollApp()
	a.prefs.EnableLSP = true
	a.current().Name = "file.ts"
	a.focused, a.focus = true, "code"
	a.doc().root = tiny("value()")
	c := a.languageClient()
	defer a.stopLSP()
	h := &c.hover
	x, y := a.codeX(), a.editorList().origin()
	errorItem := &lspbridge.Diagnostic{Severity: lspbridge.Error, Source: "ts", Code: "2349", Message: "Not callable.\nNo call signatures."}
	warning := &lspbridge.Diagnostic{Severity: lspbridge.Warning, Message: "Check argument"}
	row := &diagnosticRow{lens: box{x + 100, y, 150, a.lh}, spans: []diagnosticSpan{
		{item: errorItem, hit: box{x + 10, y, 10, a.lh}},
		{item: warning, hit: box{x + 50, y, 10, a.lh}},
	}}
	c.diagnostics.rows = map[int]*diagnosticRow{0: row}
	for _, tc := range []struct{ offset, count int }{{105, 2}, {55, 1}} {
		a.mouse(event{kind: evMouse, x: x + tc.offset, y: y + 4})
		a.tickHover(h.due)
		if h.card == nil || len(h.card.diagnostics) != tc.count || h.pending != nil || !strings.Contains(h.card.text, "Warning") {
			t.Fatal("missing standalone diagnostic over lens or punctuation", tc, h.card)
		}
		a.dismissHover()
	}
	a.mx, a.my = x+1, y+4
	a.hoverDiagnostics(box{x, y, 50, a.lh})
	h.content = lspbridge.HoverContent{
		Hover: "const value: number\nMDN",
		Runs: []lspbridge.HoverRun{
			{Start: 0, End: 19, Style: lspbridge.CodeBlock, Language: "typescript"},
			{Start: 20, End: 23, URL: "https://developer.mozilla.org/"},
		},
	}
	a.updateHoverCard()
	card := h.card
	if card == nil || len(card.diagnostics) != 1 || !strings.Contains(card.text, "ts (2349)") || !strings.Contains(card.text, "No call signatures.\nconst value") || len(card.runs) != 2 {
		t.Fatal("lost diagnostic or symbol help", card)
	}
	link := card.runs[1]
	if card.text[link.Start:link.End] != "MDN" {
		t.Fatal("diagnostic broke link offsets")
	}
}

func TestWrappedDiagnosticAtLineEnd(t *testing.T) {
	a := wrapApp("file.ts", "1234567890", 8)
	a.prefs.EnableLSP = true
	c := a.languageClient()
	defer a.stopLSP()
	l := a.editorList()
	w := a.wrapGrid()
	row, ok := a.wrapPosition(w, a.doc().root.len())
	if !ok || row == 0 {
		t.Fatal("expected a wrapped line")
	}
	s := w.segment(row, a.wrapSide())
	item := &lspbridge.Diagnostic{Severity: lspbridge.Error, Message: "Expected semicolon"}
	c.diagnostics.rows = map[int]*diagnosticRow{0: {spans: []diagnosticSpan{{item: item, start: 10, end: 11}}}}
	a.mx = a.codeX() + (s.indent+s.cells(s.to))*a.cw + 1
	a.my = l.origin() + row*a.lh + 1
	a.hoverDiagnostics(box{})
	if len(c.hover.issues) != 1 || c.hover.issues[0] != item {
		t.Fatal("missed the final diagnostic cell", s, a.mx)
	}
}

func TestInitialDiagnosticSync(t *testing.T) {
	a := scrollApp()
	a.current().Name = "demo.ts"
	a.prefs.EnableLSP = true
	c := a.languageClient()
	defer a.stopLSP()
	var requests bytes.Buffer
	c.input = json.NewEncoder(&requests)
	c.replies = make(chan lspbridge.Reply, 1)
	c.replies <- lspbridge.Reply{}
	now := time.Now()
	a.syncDiagnostics(now, 0)
	d := &c.diagnostics
	if d.pending == nil || !d.due.IsZero() {
		t.Fatal("initial sync waited for typing")
	}
	for range d.pending {
	}
	a.doc().version++
	a.tickDiagnostics(now)
	if !d.due.Equal(now.Add(diagnosticDelay)) {
		t.Fatal("editing lost its debounce")
	}
}

func TestDiagnosticOpenReportedFile(t *testing.T) {
	a := scrollApp()
	a.prefs.EnableLSP, a.prefs.WholeProjectDiagnostics = true, true
	c := a.languageClient()
	defer a.stopLSP()
	now := time.Now()
	bad := problemAtLine(lspbridge.Error, 2, 8, "undefined: x")
	c.project.add(&lspbridge.ProjectReport{Group: "go", Files: map[string][]lspbridge.Diagnostic{"other.go": {bad}}})
	a.tickDiagnostics(now)

	root := tiny("package p\n\nvar _ = x\n")
	doc := &document{root: root, saved: root}
	a.Tabs = append(a.Tabs, &tab{Name: "other.go", doc: doc})
	a.Active = 1
	a.tickDiagnostics(now)
	d := a.paneDiagnostics(doc)
	row := d.visible(0, 3, 4)[2]
	if row == nil || len(row.spans) != 1 || row.spans[0].start != 8 || row.spans[0].item.Message != bad.Message {
		t.Fatal("opening a reported file lost the squiggle and lens")
	}
	// A project update can arrive while the first draft check is pending.
	bad.Message = "new message"
	c.project.add(&lspbridge.ProjectReport{Group: "go", Files: map[string][]lspbridge.Diagnostic{"other.go": {bad}}})
	a.tickDiagnostics(now)
	if row := d.visible(0, 3, 4)[2]; row == nil || row.spans[0].item.Message != bad.Message {
		t.Fatal("cached rows ignored an updated project report")
	}
	c.reports <- &lspbridge.DiagnosticReport{Revision: d.revision}
	a.tickDiagnostics(now)
	a.tickDiagnostics(now)
	if len(d.visible(0, 3, 4)) != 0 {
		t.Fatal("project report overrode a fresh empty report")
	}
	doc.root = tiny("package p\n")
	doc.version++
	a.tickDiagnostics(now)
	if len(d.items) != 0 {
		t.Fatal("reused project coordinates after editing")
	}
}
