package main

import (
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

func TestAssistanceCompletionEdits(t *testing.T) {
	initial := "package demo\n😀 Pri"
	a := keyApp(t, regularMode, initial)
	approveTestServers(a)
	a.prefs.EnableLSP = true
	a.focus = "code"
	d := a.doc()
	d.set(point(len(initial)))
	a.completeWord()
	h := a.assist
	if h == nil || !h.manual {
		t.Fatal("missing explicit request")
	}
	edit := lspbridge.TextEdit{NewText: "Println"}
	edit.Range.Start = lspbridge.Position{Line: 1, Character: 3}
	edit.Range.End = lspbridge.Position{Line: 1, Character: 6}
	v := lspbridge.CompletionItem{Label: "Println", TextEdit: &edit, AdditionalTextEdits: []lspbridge.TextEdit{{NewText: "// import\n"}}}
	a.finishAssistance(h, lspbridge.Reply{Completions: []lspbridge.CompletionItem{{Label: "Print"}, v}})
	h.panel = box{10, 10, 200, 70}
	a.key(event{key: "Down"})
	a.key(event{key: "Tab"})
	want := "// import\npackage demo\n😀 Println"
	checkText(t, a, want)
	if d.main() != point(len(want)) {
		t.Fatal(d.main())
	}
	d.history(false)
	checkText(t, a, initial)
	v.AdditionalTextEdits[0] = edit
	if _, valid := completionChanges(d, v); valid {
		t.Fatal("accepted overlapping edits")
	}
	v.AdditionalTextEdits = nil
	edit.Range.Start.Character = 1
	if _, valid := completionChanges(d, v); valid {
		t.Fatal("accepted split surrogate")
	}
}

func TestAssistanceLifetime(t *testing.T) {
	a := keyApp(t, regularMode, "fmt.")
	approveTestServers(a)
	a.prefs.EnableLSP, a.prefs.InlineHints = true, true
	a.focus = "code"
	d := a.doc()
	d.set(point(4))
	a.assistTyping(d)
	h := a.assist
	if h == nil || h.method != lspbridge.Completion || h.manual {
		t.Fatal("missing member completion")
	}
	d.set(point(3))
	a.pollAssistance(time.Now())
	if a.assist != nil || a.currentAssist(h) {
		t.Fatal("kept stale request")
	}
	d.set(point(4))
	a.plainTypeText(d, "Println")
	a.plainTypeText(d, "(")
	if a.assist == nil || a.assist.method != lspbridge.Signature {
		t.Fatal("missing signature")
	}
	a.plainTypeText(d, ",")
	a.plainTypeText(d, " ")
	if a.assist == nil || a.assist.method != lspbridge.Signature {
		t.Fatal("lost signature after space")
	}
	a.key(event{key: "Escape"})
	if a.assist != nil {
		t.Fatal("escape kept request")
	}
	a.ToolGrants = nil
	a.assistTyping(d)
	if a.assist != nil || a.lsp != nil {
		t.Fatal("unapproved server")
	}
}

func TestAssistanceLocalFallback(t *testing.T) {
	a := keyApp(t, regularMode, "hello he")
	approveTestServers(a)
	a.focus = "code"
	a.prefs.EnableLSP = true
	a.doc().set(point(8))
	a.completeWord()
	if a.assist == nil {
		t.Fatal("missing request")
	}
	a.finishAssistance(a.assist, lspbridge.Reply{})
	if a.picker == nil || !a.picker.tabAccept {
		t.Fatal("missing nearby word picker")
	}
}

func TestSignatureCodeRendering(t *testing.T) {
	a := keyApp(t, regularMode, "package main")
	a.w, a.h = 1000, 620
	prepareStatusPainter(a)
	a.code.glyphs = make(map[rune]glyph)
	for r, g := range a.small.glyphs {
		g.dy, g.at.x = -10, 900
		a.code.glyphs[r] = g
	}
	a.prefs.FontLigatures = false
	h := &assistance{origin: a.extensionOrigin(), anchor: box{400, 310, 1, 25}, signature: &lspbridge.SignatureHelp{Label: "Println(n int, ok bool) error", Parameter: "ok bool", ParameterStart: 15, Count: 1}}
	for _, cw := range []int{8, 13} {
		a.cw, a.lh, a.Font = cw, 2*cw, float64(cw+5)
		a.list = nil
		a.drawSignature(h)
		if h.panel.w != len(h.signature.Label)*cw+24 || h.panel.h != a.lh+14 {
			t.Fatal("incorrect code dimensions", h.panel)
		}
		colors := map[ink]bool{}
		marked := false
		for _, q := range a.list {
			if q.u == 900 && q.w == 7 && q.h == 12 {
				colors[q.color] = true
			}
			if q.color == a.blue && q.h == 1 && int(q.x) == h.panel.x+12+15*cw && int(q.w) == 7*cw {
				marked = true
			}
		}
		if len(colors) < 2 || !marked {
			t.Fatalf("missing syntax or parameter emphasis: %v, %v", colors, marked)
		}
	}
	a.Width, a.w = 320, 550
	a.list = nil
	a.drawSignature(h)
	if h.panel.h != a.lh+14 || h.panel.x < 6 || h.panel.x >= a.Width || h.panel.x+h.panel.w > a.w {
		t.Fatal("signature did not extend over sidebar", h.panel)
	}
}

func TestAssistanceCompletionScroll(t *testing.T) {
	a := keyApp(t, regularMode, "fmt.")
	approveTestServers(a)
	a.focus, a.prefs.EnableLSP = "code", true
	a.w, a.h, a.Font = 1000, 620, 16
	a.prefs.SmoothFactor = .25
	a.prefs.FontLigatures = false
	prepareStatusPainter(a)
	a.code = a.small
	for r, g := range a.code.glyphs {
		g.dy, g.at.x = -10, 900
		a.code.glyphs[r] = g
	}
	a.doc().set(point(4))
	a.completeWord()
	h := a.assist
	if h == nil {
		t.Fatal("missing completion")
	}
	h.anchor = box{500, 150, 1, 25}
	for i := 0; i < 36; i++ {
		h.items = append(h.items, lspbridge.CompletionItem{Kind: 3, Label: "Print", Detail: "func(n int)", InsertText: "Print"})
	}
	a.drawAssistance()
	s := a.completionList(h)
	track := h.track(s)
	if track.w == 0 || s.pageRows() != 7 {
		t.Fatal("missing track", track)
	}
	colors := map[ink]bool{}
	for _, q := range a.list {
		if q.u == 900 {
			colors[q.color] = true
		}
	}
	if !colors[a.function] || !colors[a.teal] {
		t.Fatal("missing function or type color", colors)
	}
	x, y := h.panel.x+18, s.top()+s.stride-3
	e := event{kind: evWheel, x: x, y: y, dy: -.5, continuous: true}
	a.mouse(e)
	if s.offset() != 0 || !a.scrolling() || s.destination() != 32 {
		t.Fatal("wheel did not queue a smooth step", s.destination())
	}
	now := a.wheel.input
	a.animateScroll(now)
	a.drawAssistance()
	if s.offset() != 8 || h.selected != 1 {
		t.Fatal("hover did not follow animated list", s.offset(), h.selected)
	}
	a.animateScroll(now.Add(time.Second))
	top, height := s.thumb()
	tx := track.x + track.w/2
	a.mouse(event{kind: evDown, x: tx, y: top + height/2, button: 1})
	if a.drag != "completionScroll" {
		t.Fatal("thumb did not capture", a.drag)
	}
	a.mouse(event{kind: evMouse, x: x, y: track.y + track.h + 40})
	a.mouse(event{kind: evUp, x: x, y: track.y + track.h + 40, button: 1})
	a.animateScroll(a.wheel.input.Add(time.Second))
	if a.drag != "" || s.offset() != s.limit() || a.doc().row != 0 || a.assist != h {
		t.Fatal("drag did not reach end", s.offset(), a.drag)
	}
	a.mouse(event{kind: evDown, x: tx, y: track.y + 2, button: 1})
	a.mouse(event{kind: evUp, x: tx, y: track.y + 2, button: 1})
	a.animateScroll(a.arrow.start.Add(time.Second))
	if s.offset() != s.limit()-s.stride {
		t.Fatal("up arrow did not scroll one row", s.offset())
	}
	a.drawAssistance()
	if h.selected != s.index(s.top()) {
		t.Fatal("hidden keyboard selection after dragging", h.selected)
	}
	a.key(event{key: "Up"})
	a.drawAssistance()
	if h.selected != s.index(s.top())-1 {
		t.Fatal("stationary pointer stole keyboard selection", h.selected)
	}
	a.mouse(e)
	a.key(event{key: "Escape"})
	if a.scrolling() || a.cadence.pos != nil || a.assist != nil {
		t.Fatal("dismissed list retained motion")
	}
}
