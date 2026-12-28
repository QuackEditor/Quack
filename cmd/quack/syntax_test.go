package main

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"
)

func checkTokens(t *testing.T, name, text string, want map[string]ink) {
	t.Helper()
	p := &themes[0]
	s := syntax{kind: syntaxFor(name)}
	colors := make([]ink, len(text))
	off := 0
	for _, line := range strings.Split(text, "\n") {
		b := []byte(line)
		first := true
		for len(b) > 0 {
			n, c := s.next(p, b, first)
			if n < 1 || n > len(b) || !utf8.Valid(b[:n]) {
				t.Fatalf("%s: token length %d in %q", name, n, b)
			}
			for i := 0; i < n; i++ {
				colors[off+i] = c
			}
			b, first, off = b[n:], false, off+n
		}
		off++
	}
	for word, c := range want {
		start := strings.Index(text, word)
		if start < 0 {
			t.Fatalf("fixture missing %q", word)
		}
		for i := start; i < start+len(word); i++ {
			if colors[i] != c {
				t.Errorf("%s: %q at byte %d has color %x, want %x", name, word, i, colors[i], c)
				break
			}
		}
	}
}

func TestWebSyntax(t *testing.T) {
	p := &themes[0]
	checkTokens(t, "PAGE.HTM", `<!doctype html>
<!-- muted
still muted --><my-card
 data-name="café" draggable=true>It's #1 &amp; 中文</my-card>
<STYLE>.btn { color: #fed; }</STYLE>
<script>const title = "hello";</script><br/>`, map[string]ink{
		"<!doctype": p.purple, "still muted -->": p.muted, "<my-card": p.purple, "</my-card>": p.purple,
		"data-name": p.teal, `"café"`: p.green, "true": p.green, "It's #1": p.fg, "&amp;": p.gold, "中文": p.fg,
		".btn": p.green, "color": p.teal, "#fed": p.gold, "const": p.purple, `"hello"`: p.green, "<br/>": p.purple,
	})
	checkTokens(t, "site.css", `/* a
comment */ @media screen {
#app .btn:hover, a:focus-visible {
  --primary: #ff8635;
  margin-top: -.25rem;
  color: var(--primary) !important;
  width: 50%; content: "#1";
}}`, map[string]ink{
		"comment */": p.muted, "@media": p.purple, "#app": p.blue, ".btn": p.green, ":hover": p.green, ":focus-visible": p.green,
		"--primary": p.teal, "#ff8635": p.gold, "margin-top": p.teal, "-.25rem": p.gold, "var": p.function, "!important": p.purple, "50%": p.gold, `"#1"`: p.green,
	})
	checkTokens(t, "guide.MARKDOWN", "# Heading\n#123 is an issue (see v3.2)\n- [x] **done** _soon_ ~~old~~ `#snippet`\n"+
		"[manual](guide) ![duck](quack.png)\n> quote\n1. text\n"+
		"````css\n#hero { color: #abcd; }\n```\n.block {}\n````\n"+
		"~~~html\n<a href='/'>tag</a>\n~~~\n## End", map[string]ink{
		"# Heading": p.blue, "#123 is an issue (see v3.2)": p.fg, "-": p.teal, "[x]": p.green, "**done**": p.purple, "_soon_": p.teal,
		"~~old~~": p.muted, "`#snippet`": p.gold, "[manual]": p.blue, "(guide)": p.green, "![duck]": p.blue, "(quack.png)": p.green,
		"> quote": p.dim, "1.": p.teal, "#hero": p.blue, "#abcd": p.gold, ".block": p.green, "href": p.teal, "## End": p.blue,
	})
	checkTokens(t, "main.go", "func main() { // comment", map[string]ink{"func": p.purple, "main": p.function, "// comment": p.muted})
}

func TestSVGSyntax(t *testing.T) {
	p := &themes[0]
	checkTokens(t, "quack.svg", iconSVG, map[string]ink{
		"<svg": p.purple, "viewBox": p.teal, `"-39 -15 1024 1024"`: p.green, "<path": p.purple,
		`"#FFF78F"`: p.green, "M423 127C416": p.green, "fill-rule": p.teal, "/>": p.purple, "</svg>": p.purple,
	})
	checkTokens(t, "assets/Icon.SVG", `<?xml version="1.0"?>
<svg xmlns:xlink="http://www.w3.org/1999/xlink">
<!-- wing --><svg:use xlink:href="#wing"/>
<style>.wing { fill: #abc; }</style>
<path d="M0 0
L10 10 Z" stroke-width="1"/>
</svg>`, map[string]ink{
		"<?xml": p.purple, "?>": p.purple, "xmlns:xlink": p.teal, "<!-- wing -->": p.muted,
		"<svg:use": p.purple, "xlink:href": p.teal, ".wing": p.green, "fill": p.teal, "#abc": p.gold,
		`L10 10 Z"`: p.green, "stroke-width": p.teal,
	})
	checkTokens(t, "guide.md", "~~~svg\n<svg><circle r='5'/></svg>\n~~~\n# End", map[string]ink{
		"<circle": p.purple, "'5'": p.green, "# End": p.blue,
	})
}

func TestSyntaxContext(t *testing.T) {
	p := &themes[0]
	d := document{root: tiny(strings.Repeat("plain\r\n", 2000) + "~~~css\r\n/* open\r\ncontinued\r\n*/\r\n~~~\r\n# title")}
	s := d.syntaxAt(markdown, 2002, p)
	if s.kind != cssCode || !s.cssComment {
		t.Fatalf("lost fence and comment: %+v", s)
	}
	if s = d.syntaxAt(markdown, 2001, p); s.kind != cssCode || s.cssComment {
		t.Fatalf("backward scroll: %+v", s)
	}
	if s = d.syntaxAt(markdown, 2005, p); s.kind != markdown || s.fence != 0 {
		t.Fatalf("unclosed fence: %+v", s)
	}
	d.root = d.root.replace(d.root.start(2000), d.root.start(2001), "<!--\n")
	if s = d.syntaxAt(markdown, 2002, p); !s.htmlComment {
		t.Fatalf("edit used stale context: %+v", s)
	}
	if s = d.syntaxAt(cssCode, 2002, p); !s.cssComment || s.htmlComment {
		t.Fatalf("rename used stale context: %+v", s)
	}
	for _, kind := range []syntaxKind{goCode, cssCode, rustCode, markdown} {
		first := d.syntaxAt(kind, 2002, p)
		if got := d.syntaxAt(kind, 2002, p); first != got {
			t.Fatalf("cached state changed after switching languages: %+v vs %+v", first, got)
		}
		if (d.syntax.web != nil) != (kind < goCode) {
			t.Fatal("wrong syntax cache for language", kind)
		}
	}
}

func TestSyntaxScroll(t *testing.T) {
	a := scrollApp()
	a.current().Name = "test.html"
	a.palette = &themes[0]
	a.scale = 1
	a.prefs.LineNumbers = false
	d := a.doc()
	d.src = &source{}
	d.root = tiny("<style>\n/* " + strings.Repeat("x", 280) + "\nend */\n</style>\n" + strings.Repeat("y", 1<<20))
	// Scroll past the short opening tag, then check the next rows even
	// when the comment opener is also outside the visible columns.
	a.code.glyphs = map[rune]glyph{'x': {}, 'y': {}}
	d.col = 100
	a.codeView()
	if s := d.syntaxAt(htmlCode, 2, a.palette); !s.style || !s.cssComment {
		t.Fatalf("horizontal scroll lost context: %+v", s)
	}
	if s := d.syntaxAt(htmlCode, 4, a.palette); s.style || s.cssComment {
		t.Fatalf("horizontal scroll lost closing tag: %+v", s)
	}
}

func TestSVGPathScroll(t *testing.T) {
	// The tag starts on the preceding line. Its quoted path extends well
	// past the visible columns and the short-line syntax cache.
	text := "<path class=\"g\"\n  d=\"M0 0 " + strings.Repeat("L1 2 ", 280) + "Z\" />\n</svg>"
	for _, tc := range []struct {
		name string
		wrap bool
		row  position
		col  position
	}{
		{"horizontal", false, 0, 60},
		{"wrapped", true, 0, 0},
		{"wrapped mid-path", true, 10, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := wrapApp("logo.svg", text, 60)
			if !tc.wrap {
				a.key(event{alt: true, key: "Z"})
			}
			prepareBracketPainter(a)
			d := a.doc()
			d.col = tc.col
			*a.editorList().pos = tc.row
			a.codeView()
			seen := false
			for _, q := range a.list {
				if q.u == 512+'L' {
					seen = true
					if q.color != a.green {
						t.Errorf("path at y=%d: got %x, want string color %x", q.y, q.color, a.green)
						break
					}
				}
			}
			if !seen {
				t.Fatal("no path commands visible")
			}
			if s := d.syntaxAt(htmlCode, 2, a.palette); s.inTag || s.quote != 0 {
				t.Error("path tag still open before </svg>")
			}
		})
	}
}

func TestSVGPathCache(t *testing.T) {
	const prefix = "<path d='"
	path := strings.Repeat("L1 2 ", 5000)
	d := document{root: tiny(prefix + path + "'/>\n<circle/>")}
	at := func(from int) *markupLine {
		start := d.syntaxAt(htmlCode, 0, &themes[0])
		return d.syntax.markupAt(0, 0, d.root.end(0), from, start)
	}
	// Jump deep into a single attribute, then scroll in both directions.
	for _, from := range []int{12000, 12040, 11980, len(prefix) + len(path), len(prefix) + len(path) + 1} {
		m := at(from)
		if (m.value.quote == '\'') != (from <= len(prefix)+len(path)) || m.next.inTag {
			t.Fatalf("wrong quote or closing tag at column %d", from)
		}
	}
	// Keep the line length and viewport the same while moving the quote.
	at(100)
	d.root = d.root.replace(50, 51, "'")
	if m := at(100); m.value.quote != 0 || m.next.quote != '\'' {
		t.Fatal("edited path reused cached quote boundaries")
	}
}

func BenchmarkWebSyntax(b *testing.B) {
	for name, example := range map[string]string{
		"page.html": `<section class="hero"><a href="#main">Quack &amp; friends</a></section>`,
		"site.css":  `#main .item:hover { color: #ff8635; width: calc(100% - 1rem); }`,
		"guide.md":  "Use **bold**, _italics_, [links](url) or `inline code`.",
		"loader.js": "const text = items.map(i => `#${i.id}: ${i.name}`).join(', ');",
		"store.ts":  "const result = read<Record<string, number>>(key) satisfies Options;",
		"list.jsx":  "return <ul>{items.map(i => <li key={i.id}>{i.name}</li>)}</ul>;",
		"view.tsx":  "const View = ({id}: Props) => <Card<Item> id={id} active={true} />;",
	} {
		b.Run(name, func(b *testing.B) {
			p := &themes[0]
			rows := bytes.Split([]byte(strings.Repeat(example+"\n", 40)), []byte{'\n'})
			s := syntax{kind: syntaxFor(name)}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				for _, row := range rows {
					first := true
					for len(row) > 0 {
						n, _ := s.next(p, row, first)
						row, first = row[n:], false
					}
				}
			}
		})
	}
}
