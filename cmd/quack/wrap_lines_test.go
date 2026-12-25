package main

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestWrapLineBreaks(t *testing.T) {
	for _, c := range []struct {
		text   string
		cols   int
		code   bool
		first  string
		indent int
	}{
		{"hello world", 8, false, "hello ", 0}, {"render(a,b,c)", 10, true, "render(a,", 2},
		{"https://example.org/releases/latest", 30, false, "https://example.org/releases/", 0},
		{"  abc def ghi", 8, true, "  abc ", 4}, {"\tfoo bar baz", 8, true, "\tfoo ", 4},
		{"hello world", 5, false, "hello ", 0}, {"call(a, b)", 7, true, "call(a, ", 2}, {"é界 x", 3, false, "é界 ", 0},
		{"ab👨‍👩‍👧‍👦x", 3, false, "ab", 0}, {"a\u0301bcd", 1, false, "a\u0301", 0}, {"a界c", 2, false, "a", 0},
	} {
		r := wrapRules{cols: c.cols, tab: 2, code: c.code}
		tr := tiny(c.text)
		l := measureWrap(tr, 0, tr.len(), r)
		if l == nil || l.indent != c.indent || l.at(tr, 0, 1) != len(c.first) {
			t.Fatalf("%q %#v", c.text, l)
		}
		for i := 0; i < l.rows; i++ {
			from, to := l.at(tr, 0, i), l.at(tr, 0, i+1)
			if from >= to || !utf8.Valid(tr.read(from, to)) || l.locate(tr, 0, from, false) != i || l.locate(tr, 0, to, true) != i {
				t.Fatalf("%q %d %d %d", c.text, i, from, to)
			}
		}
	}
}

func TestWrapCheckpoints(t *testing.T) {
	b := []byte(strings.Repeat("ab cd.界\t👩‍🚀xyz(a,b) ", 16000))
	tr := tiny(string(b))
	l := measureWrap(tr, 0, tr.len(), wrapRules{cols: 31, tab: 4, code: true})
	if l.complete() {
		t.Fatal("measured the entire line in one pass")
	}
	for !l.complete() {
		l.advance(tr, 0)
	}
	if len(l.marks) > l.rows/wrapStride+1 {
		t.Fatal("dense long line")
	}
	pos := 0
	for i := 0; i < l.rows; i++ {
		pos += l.rules.cut(b[pos:], l.pad(i))
		if l.at(tr, 0, i+1) != pos || l.locate(tr, 0, pos, true) != i {
			t.Fatalf("row %d at %d", i, pos)
		}
	}
	if pos != len(b) {
		t.Fatal(pos)
	}
}

// A rewrite on disk can move the start of a line that is only partly measured.
func TestWrapMovedLineEnds(t *testing.T) {
	tr := tiny(strings.Repeat("x", 3*wrapChunk))
	l := measureWrap(tr, 0, tr.len(), wrapRules{cols: 50, tab: 4})
	rows := l.rows
	stuck := time.AfterFunc(5*time.Second, func() { panic("still measuring") })
	defer stuck.Stop()
	l.advance(tr, 2*wrapChunk)
	if !l.complete() || l.rows != rows || l.at(tr, 2*wrapChunk, rows) != 5*wrapChunk {
		t.Fatal(l.rows, rows, l.through)
	}
}

func TestWrapIndex(t *testing.T) {
	var w wrapIndex
	for _, i := range []int{8, 1, 3, 7, 5} {
		w.put(wrapBand{base: i, side: [2]*wrapBreaks{{rows: 2}, {rows: 4}}})
	}
	w.put(wrapBand{base: 3})
	for i := 0; i < 25; i++ {
		base, sub := w.source(i)
		if w.view(base)+sub != i {
			t.Fatal(i, base, sub)
		}
	}
}

func TestWrapASCIICheckpoints(t *testing.T) {
	for _, text := range []string{"  abc     ", "abc,def ghi.", "x()/y[] { z; ", "longword", "     "} {
		for _, code := range []bool{false, true} {
			b := []byte(strings.Repeat(text, 30))
			for n := 1; n < 60; n++ {
				r := wrapRules{cols: n, tab: 4, code: code}
				for i := 0; i < len(text); i++ {
					if r.asciiCut(b[i:], n/3) != r.cut(b[i:], n/3) {
						t.Fatalf("mismatch at %d in %q, width %d", i, text, n)
					}
				}
			}
		}
	}
}
