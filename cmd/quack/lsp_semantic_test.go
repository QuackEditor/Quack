package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

func TestSemanticPreferences(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path, err := settingsPath()
	must(t, err)
	must(t, os.MkdirAll(filepath.Dir(path), 0700))
	must(t, os.WriteFile(path, []byte(`{"EnableLSP":true}`), 0600))
	a := scrollApp()
	a.win = &window{pixelScale: 1}
	a.palette = &themes[0]
	a.Font = 16
	a.current().Name = "demo.ts"
	a.focus = "code"
	a.prefs, err = loadPreferences()
	must(t, err)
	if !a.prefs.SemanticHighlighting || !a.prefs.EnableLSP {
		t.Fatal("upgrade defaults")
	}
	defer a.stopLSP()
	c := a.languageClient()
	c.diagnostics.doc = a.doc()
	c.diagnostics.items = []lspbridge.Diagnostic{{Message: "keep"}}
	c.semantic = &semanticState{mode: "range", pending: true}
	a.openCommands()
	a.typed("Disable Semantic Highlighting")
	if len(a.picker.matches) == 0 || a.picker.matches[0].id != toggleSemantic {
		t.Fatal("palette command missing")
	}
	a.finishCommands(true)
	p, err := loadPreferences()
	must(t, err)
	if p.SemanticHighlighting || !p.EnableLSP || a.lsp != c || c.ctx.Err() != nil || c.semantic != nil || c.diagnostics.items[0].Message != "keep" {
		t.Fatal("toggle interrupted other LSP features or failed to persist")
	}
	a.settings = &settingsPage{}
	a.changeSetting(semanticHighlighting)
	if !a.prefs.SemanticHighlighting || c.diagnostics.due.IsZero() {
		t.Fatal("open file not scheduled")
	}
	a.changeSetting(semanticHighlighting)
	a.changeSetting(enableLSP)
	a.changeSetting(enableLSP)
	p, err = loadPreferences()
	must(t, err)
	if p.SemanticHighlighting || !p.EnableLSP {
		t.Fatal("master switch lost opt-out")
	}
}

func TestSemanticRouting(t *testing.T) {
	a := scrollApp()
	c := a.languageClient()
	defer a.stopLSP()
	c.replies = make(chan lspbridge.Reply, 1)
	c.tokenID.Store(3)
	c.receive(strings.NewReader(`{"Colors":{"ID":3,"Spans":[{"Line":7,"Start":2,"End":4}]}}
{"Report":{"Revision":11}}
{"Colors":{"ID":3,"Refresh":true}}
{"Colors":{"ID":1}}
{"HoverBlocks":[{"Kind":"paragraph","Parts":[{"Text":"method"}]}]}`))
	if (<-c.replies).HoverBlocks.IndexText() != "method" || len(c.colors) != 1 || (<-c.reports).Revision != 11 {
		t.Fatal("interleaved results displaced foreground reply")
	}
	if got := <-c.colors; got.ID != 3 || len(got.Spans) != 1 {
		t.Fatal("lost current colors", got)
	}
}

func TestSemanticViewport(t *testing.T) {
	a := scrollApp()
	a.prefs.EnableLSP = true
	a.current().Name = "demo.ts"
	defer a.stopLSP()
	now := time.Now()
	a.tickDiagnostics(now)
	c := a.lsp
	c.input = json.NewEncoder(io.Discard)
	c.replies = make(chan lspbridge.Reply, 10)
	for i := 0; i < cap(c.replies); i++ {
		c.replies <- lspbridge.Reply{}
	}
	d := &c.diagnostics
	c.colorsSynced(diagnosticSync{revision: d.revision, mode: "range"}, now)
	s := c.semantic
	a.tickSemantic(now)
	if s.pending {
		t.Fatal("raced initial diagnostics")
	}
	d.publications++
	a.tickSemantic(now)
	first := s.view
	if !s.pending || first.ID == 0 || first.First != 0 || first.Last >= d.doc.root.lines()-1 {
		t.Fatal("expected a bounded range", first)
	}
	c.colors <- &lspbridge.TokenReport{ID: first.ID, Spans: []lspbridge.ColorSpan{{Line: 3, Start: 1, End: 4}}}
	a.tickSemantic(now)
	if s.rows[3] == nil || !s.ready {
		t.Fatal("missing visible result")
	}
	d.doc.row = 2
	a.tickSemantic(now)
	if s.busy() {
		t.Fatal("overscan should cover small scrolls")
	}
	d.doc.row = 46
	a.tickSemantic(now)
	if s.pending || s.due.IsZero() {
		t.Fatal("expected scroll debounce")
	}
	a.tickSemantic(s.due)
	if !s.pending || s.view.ID == first.ID || s.view.First > 46 || s.view.First == 0 {
		t.Fatal("new range", s.view)
	}
	c.colors <- &lspbridge.TokenReport{ID: first.ID}
	a.tickSemantic(now)
	if !s.pending {
		t.Fatal("obsolete response consumed a newer request")
	}
	late := s.view.ID
	a.doc().version++
	a.tickDiagnostics(now)
	c.colors <- &lspbridge.TokenReport{ID: late, Spans: []lspbridge.ColorSpan{{Line: 50, Start: 0, End: 3}}}
	c.colorsSynced(diagnosticSync{revision: d.revision, mode: "range"}, now)
	a.tickSemantic(now)
	if s.rows != nil {
		t.Fatal("painted obsolete revision")
	}
	a.tickSemantic(now.Add(2 * time.Second))
	if !s.pending {
		t.Fatal("server without diagnostic publications never got a request")
	}
	c.colors <- &lspbridge.TokenReport{ID: s.view.ID}
	a.tickSemantic(now.Add(2 * time.Second))
	c.stop()
	a.tickSemantic(now.Add(6 * time.Minute))
	if a.lsp != c {
		t.Fatal("restarted idle helper with no change of view")
	}
	d.doc.row = 0
	a.tickSemantic(now.Add(7 * time.Minute))
	if a.lsp == c || a.lsp.diagnostics.due.IsZero() {
		t.Fatal("did not schedule a new sync outside the cached range")
	}
}

func TestSemanticSlowAnalysis(t *testing.T) {
	a := scrollApp()
	c := a.languageClient()
	defer a.stopLSP()
	d := &c.diagnostics
	d.name, d.doc = "slow.cpp", a.doc()
	d.version = d.doc.version
	now := time.Now()
	c.colorsSynced(diagnosticSync{mode: "full"}, now)
	s := c.semantic
	now = s.waitUntil
	a.tickSemantic(now)
	for i := 0; i < 3; i++ {
		if !s.pending {
			t.Fatal("missed publication", i)
		}
		c.colors <- &lspbridge.TokenReport{ID: s.view.ID, Millis: 3000}
		a.tickSemantic(now)
		if s.busy() {
			t.Fatal("retry without new diagnostics")
		}
		d.publications++
		a.tickSemantic(now)
	}
	if s.busy() {
		t.Fatal("unbounded retries")
	}
}

func TestSemanticAdaptiveRefresh(t *testing.T) {
	a := scrollApp()
	a.current().Name = "main.cpp"
	c := a.languageClient()
	defer a.stopLSP()
	d := &c.diagnostics
	d.name, d.doc = a.activeName(), a.doc()
	d.doc.root = tiny("int main(){}")
	d.version = d.doc.version
	now := time.Now()
	for i := 0; i < slowColorSamples; i++ {
		c.colorsSynced(diagnosticSync{mode: "full"}, now)
		// A server can stay silent when there are no diagnostics.
		a.tickSemantic(c.semantic.waitUntil)
		if !c.semantic.pending {
			t.Fatal("no whole-file request after the diagnostic wait")
		}
		c.colors <- &lspbridge.TokenReport{ID: c.semantic.view.ID, Millis: slowColorMillis + 1}
		a.tickSemantic(c.semantic.waitUntil)
		c.invalidateColors()
	}
	c.colorsSynced(diagnosticSync{mode: "full"}, now)
	if c.semantic.mode != "" || c.semantic.busy() {
		t.Fatal("slow dirty file scheduled without save")
	}
	d.name = "fast.cpp"
	c.colorsSynced(diagnosticSync{mode: "full"}, now)
	if !c.semantic.busy() {
		t.Fatal("slow file disabled a different file")
	}
	c.invalidateColors()
	d.name = a.activeName()
	c.colorsSynced(diagnosticSync{mode: "full", saved: true}, now)
	if !c.semantic.busy() {
		t.Fatal("save should request fresh colors")
	}
	c.semantic.recordCost(d.name, 1)
	c.invalidateColors()
	c.colorsSynced(diagnosticSync{mode: "full"}, now)
	if !c.semantic.busy() {
		t.Fatal("fast save did not restore normal updates")
	}
}

func TestSemanticRendering(t *testing.T) {
	a := scrollApp()
	a.scale = 1
	a.clip = box{0, 0, 500, 100}
	a.code.glyphs = make(map[rune]glyph)
	const text = "road.map(toXY, vec)"
	for _, r := range text + "/*return" {
		a.code.glyphs[r] = glyph{at: box{0, 0, 8, 11}}
	}
	var s semanticState
	paint := func(line int, src string, offset int, syntax syntax) []quad {
		a.list = nil
		a.drawCodeRow(line, []byte(src), 0, 0, 30, 4, syntax, offset, s.rows[line], nil)
		return slices.Clone(a.list)
	}
	shared := themes[0]
	shared.fg, shared.purple = 0, 0
	a.palette = &shared
	s.replace([]lspbridge.ColorSpan{{Start: 0, End: 6}})
	if keyword := paint(0, "return", 0, syntax{kind: tsCode}); keyword[0].color != shared.purple {
		t.Fatal("semantic span recolored a keyword with the same RGB as normal text")
	}
	for i := range themes {
		a.palette = &themes[i]
		state := syntax{kind: tsCode}
		s.replace(nil)
		base := paint(0, text, 0, state)
		spans := []lspbridge.ColorSpan{{Start: 9, End: 13, Function: true}, {Start: 15, End: 18}}
		s.replace(spans)
		row := s.rows[0]
		got := paint(0, text, 0, state)
		s.replace(spans)
		if s.rows[0] != row || len(got) != len(base) || len(got) < 17 {
			t.Fatal("cache or glyph count", a.name, len(got))
		}
		for j, q := range got {
			want := base[j].color
			if j >= 14 && j < 17 {
				want = a.teal
			}
			if q.color != want {
				t.Fatalf("%s glyph %d color %x want %x", a.name, j, q.color, want)
			}
		}
		if other := paint(128, text, 0, state); !slices.Equal(other, base) {
			t.Fatal("cached semantic colors leaked across rows")
		}
		if clipped := paint(0, "vec", 15, state); clipped[0].color != a.teal {
			t.Fatal("horizontal clipping lost byte offset")
		}
		if comment := paint(0, "//       toXY", 0, state); comment[0].color != a.muted {
			t.Fatal("comment recolored")
		}
		s.replace(nil)
		if !slices.Equal(paint(0, text, 0, state), base) {
			t.Fatal("stale colors after empty response")
		}
	}
}

func TestSemanticFunctionUse(t *testing.T) {
	a := scrollApp()
	a.scale = 1
	a.clip = box{0, 0, 800, 100}
	a.code.glyphs = make(map[rune]glyph)
	a.palette = themeFor("Monokai")
	for _, tc := range []struct {
		kind syntaxKind
		text string
		want ink
	}{
		{tsCode, "light: (color: Vec3, point: Vec3, normal: Vec3) => Vec3", a.fg},
		{tsCode, "addLitQuad(color, glow, light, marker)", a.fg},
		{tsCode, "const callback = light", a.fg},
		{tsCode, "obj.light", a.teal},
		{tsCode, "light(color, point, normal)", a.function},
		{tsCode, "light?.(color)", a.function},
		{tsCode, "light?.<Vec3>(color)", a.function},
		{tsCode, "function light(color: Vec3)", a.function},
		{tsCode, "const light = x => x", a.fg},
		{tsCode, "const light = () => {}", a.fg},
		{tsCode, "const light: Handler = async () => {}", a.fg},
		{jsCode, "let light = function () {}", a.fg},
		{jsCode, "new light()", a.teal},
		{tsCode, "new ui.light()", a.teal},
		{goCode, "light[[]Vec3](points)", a.function},
		{cCode, "void (*light)(void);", a.fg},
		{cCode, "register_callback(light);", a.fg},
		{cppCode, "auto light = [](int v) { return v; };", a.fg},
		{cppCode, "auto f = light<Vec3>;", a.fg},
		{cppCode, "light < limit && total > (point)", a.fg},
		{cppCode, "light<Vec3>(point)", a.function},
		{cppCode, "obj->light<std::vector<Vec3>>(point)", a.function},
		{rustCode, "light::<Vec3>(point)", a.function},
		{rustCode, "let light = |x| x;", a.fg},
		{rustCode, "iter.map(light)", a.fg},
		{rustCode, "let callback = light::<Vec<u8>>;", a.fg},
		{rustCode, "light < limit && total > (point)", a.fg},
		{rustCode, "light::<fn(u8) -> Vec<u8>>(f)", a.function},
		{rustCode, "let point = Light(1, 2);", a.teal},
	} {
		for _, r := range tc.text {
			a.code.glyphs[r] = glyph{at: box{0, 0, 8, 11}}
		}
		at := strings.Index(strings.ToLower(tc.text), "light")
		// A server can report the same function token for bindings, references and calls.
		line := &semanticLine{spans: []lspbridge.ColorSpan{{Start: at, End: at + len("light"), Function: true}}}
		a.list = nil
		a.drawCodeRow(0, []byte(tc.text), 0, 0, 30, 4, syntax{kind: tc.kind}, 0, line, nil)
		i := at - strings.Count(tc.text[:at], " ")
		if got := a.list[i].color; got != tc.want {
			t.Errorf("%s: got %x want %x", tc.text, got, tc.want)
		}
	}
}
