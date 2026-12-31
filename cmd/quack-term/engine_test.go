package main

import (
	"bytes"
	"encoding/gob"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	tb "github.com/QuackEditor/Quack/internal/termbridge"
	te "github.com/ricochet1k/termemu"
)

type memoryPTY struct {
	io.Reader
	out bytes.Buffer
}

func (p *memoryPTY) Write(data []byte) (int, error) { return p.out.Write(data) }
func (p *memoryPTY) Resize(w, h int) error          { return nil }
func (p *memoryPTY) Close() error                   { return nil }

func parse(t testing.TB, w, h, n int, text string) (*emulator, *memoryPTY) {
	p := &memoryPTY{Reader: strings.NewReader(text)}
	e := newEngine(p, w, h, n, make(chan struct{}, 1), make(chan string, 8))
	t.Cleanup(func() { e.Close() })
	select {
	case <-e.Done():
	case <-time.After(30 * time.Second):
		t.Fatal("read loop stalled")
	}
	if err := e.Err(); err != nil {
		t.Fatal(err)
	}
	return e, p
}
func TestTerminalProtocol(t *testing.T) {
	e, p := parse(t, 30, 4, 50, "\x1b[38;2;1;2;3;1mA界\x1b]8;;https://example.org\aB\x1b]8;;\a\x1b]7;file:///tmp\a\x1b]52;c;dGVzdA==\a\x1b]52;c;?\a")
	f := e.frame()
	r := f.Lines[tb.Overscan].Runs
	if len(r) < 3 || r[0].FG != 0x010204 || r[0].Attr&tb.Bold == 0 || r[1].Width != 2 || r[2].Link != "https://example.org" || len(e.clip) != 1 || <-e.clip != "test" || f.Directory == "" || p.out.Len() != 0 {
		t.Fatalf("%+v clip=%d dir=%q reply=%q", r, len(e.clip), f.Directory, p.out.String())
	}
	if len(e.frame().Lines) != 0 {
		t.Fatal("unchanged rows resent")
	}
}
func TestTerminalClipboardProtocol(t *testing.T) {
	for _, tc := range []struct {
		name, selection, data, want string
	}{
		{"default", "", "dGVzdA==", "test"},
		{"clipboard", "c", "dGVzdA==", "test"},
		{"primary", "p", "dGVzdA==", ""},
		{"multiple", "cp", "dGVzdA==", ""},
		{"empty", "c", "", ""},
		{"invalid encoding", "c", "!", ""},
		{"default query", "", "?", ""},
		{"clipboard query", "c", "?", ""},
		{"primary query", "p", "?", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// A second, valid write also verifies the parser recovered.
			e, p := parse(t, 30, 4, 50, "\x1b]52;"+tc.selection+";"+tc.data+"\a\x1b]52;c;b2s=\x1b\\")
			if p.out.Len() != 0 {
				t.Fatal("terminal sent a clipboard reply to the PTY")
			}
			if tc.want != "" && (len(e.clip) == 0 || <-e.clip != tc.want) {
				t.Fatal("missing clipboard write")
			}
			if len(e.clip) != 1 || <-e.clip != "ok" {
				t.Fatal("unexpected writes or lost the following write")
			}
		})
	}
}

func TestTerminalClipboardLimit(t *testing.T) {
	e := &emulator{clip: make(chan string, 2)}
	data := make([]byte, tb.MaxText+1)
	e.Clipboard(te.LockedView{}, "c", data)
	e.Clipboard(te.LockedView{}, "c", data[:tb.MaxText])
	if len(e.clip) != 1 || len(<-e.clip) != tb.MaxText {
		t.Fatal("expected only the write at the size limit")
	}
}

func TestTerminalInput(t *testing.T) {
	e, p := parse(t, 80, 24, 10, "\x1b[?1049h\x1b[?1002h\x1b[?1006h\x1b[?1h\x1b[?2004h")
	f := e.frame()
	if !f.Alt || !f.Mouse {
		t.Fatal("missing modes")
	}
	for _, s := range []struct {
		q    tb.Request
		want string
	}{
		{tb.Request{Op: "key", Text: "C", Ctrl: true}, "\x03"},
		{tb.Request{Op: "key", Text: "Up"}, "\x1bOA"},
		{tb.Request{Op: "paste", Text: "abc"}, "\x1b[200~abc\x1b[201~"},
		{tb.Request{Op: "press", Button: 1, X: 3, Y: 7}, "\x1b[<0;4;8M"},
	} {
		p.out.Reset()
		e.input(s.q)
		if got := p.out.String(); got != s.want {
			t.Fatalf("%q want %q", got, s.want)
		}
	}
}

func coloredHistory(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "\x1b[32m%09d:\x1b[33mabcdefghij", i)
		b.WriteString(strings.Repeat("\x1b[32mabcdefghij\x1b[33mabcdefghij", 3) + "\x1b[0m\r\n")
	}
	b.WriteString(strings.Repeat("\r\n", 29))
	return b.String()
}
func TestTerminalAnchor(t *testing.T) {
	e, _ := parse(t, 100, 30, 1000, coloredHistory(1000))
	f := e.frame()
	if f.History != 1000 {
		t.Fatal(f.History)
	}
	e.input(tb.Request{Op: "view", Offset: 500})
	for _, width := range []int{55, 100, 55, 100, 55} {
		if err := e.Resize(width, 30); err != nil {
			t.Fatal(err)
		}
		f = e.frame()
		if f.History-f.Offset != 500*((80+width-1)/width) {
			t.Fatal(width, f.History, f.Offset)
		}
		if runs := e.previous[tb.Overscan]; len(runs) == 0 || runs[0].Text != "000000500:" || runs[0].FG != tb.Palette+2 {
			t.Fatalf("%+v", runs)
		}
	}
	e.input(tb.Request{Op: "view", Offset: 999})
	for _, width := range []int{100, 55, 100, 55} {
		e.Resize(width, 30)
		f = e.frame()
		if width == 55 && f.History-f.Offset != 1001 || width == 100 && f.History-f.Offset != 500 {
			t.Fatal("continuation moved", width, f.History, f.Offset)
		}
	}
}
func BenchmarkTerminalResize(b *testing.B) {
	for _, n := range []int{10000, 100000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			e, _ := parse(b, 100, 30, n, coloredHistory(n))
			e.frame()
			e.input(tb.Request{Op: "view", Offset: n / 2})
			enc := gob.NewEncoder(io.Discard)
			width := 55
			b.ReportAllocs()
			for b.Loop() {
				e.Resize(width, 30)
				f := e.frame()
				if err := enc.Encode(f); err != nil {
					b.Fatal(err)
				}
				width = 155 - width
			}
		})
	}
}
func BenchmarkTerminalScroll(b *testing.B) {
	e, _ := parse(b, 100, 30, 100000, coloredHistory(100000))
	e.frame()
	enc := gob.NewEncoder(io.Discard)
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		i = (i + 1) % 100000
		e.input(tb.Request{Op: "view", Offset: i})
		if err := enc.Encode(e.frame()); err != nil {
			b.Fatal(err)
		}
	}
}

func TestTerminalHeightRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		heights    []int
	}{
		{"prompt", "one\r\n\x1b[32m$ \x1b[0m", []int{12, 6, 9, 7, 6, 4, 6}},
		{"full", "one\r\ntwo\r\nthree\r\nfour\r\nfive\r\n$ ", []int{11, 6, 3, 6, 10, 4, 6}},
		{"history", strings.Repeat("before\r\n", 20) + "one\r\ntwo\r\nthree\r\nfour\r\nfive\r\n$ ", []int{8, 6, 4, 6, 9, 7, 6}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, _ := parse(t, 40, 6, 100, tc.text)
			initial := e.frame()
			visible := func() string { return fmt.Sprint(e.previous[tb.Overscan : len(e.previous)-tb.Overscan]) }
			want := visible()
			for range 3 {
				for _, rows := range tc.heights {
					if err := e.Resize(40, rows); err != nil {
						t.Fatal(err)
					}
					f := e.frame()
					if rows == 6 && (f.History != initial.History || f.Y != initial.Y || visible() != want) {
						t.Fatalf("history %d -> %d, cursor %d -> %d, screen %s", initial.History, f.History, initial.Y, f.Y, visible())
					}
				}
			}
		})
	}
}

func TestTerminalResizePreservesPadding(t *testing.T) {
	e, _ := parse(t, 40, 6, 100, strings.Repeat("history\r\n", 8)+"\x1b[2J\x1b[Hprompt")
	before := e.frame()
	for _, h := range []int{20, 9, 15, 6} {
		if err := e.Resize(40, h); err != nil {
			t.Fatal(err)
		}
	}
	after := e.frame()
	if after.History != before.History || after.Y != before.Y || !strings.HasPrefix(e.Line(0), "prompt") {
		t.Fatalf("blank rows changed after resize: %d %d", after.History, after.Y)
	}
}

func TestTerminalResizeWhileReading(t *testing.T) {
	e, _ := parse(t, 100, 30, 1100, coloredHistory(1000)+"prompt")
	e.frame()
	e.input(tb.Request{Op: "view", Offset: 500})
	for _, h := range []int{50, 20, 30, 60, 30} {
		if err := e.Resize(100, h); err != nil {
			t.Fatal(err)
		}
		f := e.frame()
		if f.History-f.Offset != 500 || e.previous[tb.Overscan][0].Text != "000000500:" {
			t.Fatal("moved anchor", h, f.History, f.Offset)
		}
	}
}

func BenchmarkTerminalHeight(b *testing.B) {
	e, _ := parse(b, 100, 30, 100000, coloredHistory(100000)+"prompt")
	e.frame()
	h := 50
	b.ReportAllocs()
	for b.Loop() {
		if err := e.Resize(100, h); err != nil {
			b.Fatal(err)
		}
		e.frame()
		h = 80 - h
	}
}

func TestTerminalResizeDuringOutput(t *testing.T) {
	r, w := io.Pipe()
	defer r.Close()
	p := &memoryPTY{Reader: r}
	e := newEngine(p, 40, 6, 256, make(chan struct{}, 1), make(chan string, 1))
	defer e.Close()
	go func() {
		defer w.Close()
		for i := range 200 {
			if _, err := fmt.Fprintf(w, "row%03d\r\n", i); err != nil {
				return
			}
		}
	}()
	for i := range 50 {
		if err := e.Resize(40, 6+i%2*4); err != nil {
			t.Fatal(err)
		}
		e.frame()
	}
	select {
	case <-e.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("parser stalled during resize")
	}
	f := e.frame()
	e.copySelection(tb.Request{EndY: f.History + f.Rows - 1, EndX: 40})
	select {
	case s := <-e.clip:
		lines := strings.Fields(s)
		if len(lines) != 200 {
			t.Fatal("row count", len(lines))
		}
		for i, line := range lines {
			if line != fmt.Sprintf("row%03d", i) {
				t.Fatal(i, line)
			}
		}
	default:
		t.Fatal("no output")
	}
}

func TestTerminalLiveWidthRoundTrip(t *testing.T) {
	e, _ := parse(t, 93, 44, 100, strings.Repeat("x", 46)+"\x1b[32m界\x1b]8;;https://example.org\aend of the colored line\x1b]8;;\a\x1b[m\r\n$ ")
	before := e.StyledLine(0, 93, 0)
	for _, size := range [][2]int{{47, 20}, {52, 20}, {35, 15}, {93, 44}} {
		if err := e.Resize(size[0], size[1]); err != nil {
			t.Fatal(err)
		}
	}
	if !before.Equivalent(e.StyledLine(0, 93, 0)) || len(e.clipped) != 0 {
		t.Fatalf("before: %+v after: %+v", before, e.StyledLine(0, 93, 0))
	}
}

func TestTerminalMouseGridEraseWhileNarrow(t *testing.T) {
	r, w := io.Pipe()
	defer r.Close()
	e := newEngine(&memoryPTY{Reader: r}, 40, 6, 100, make(chan struct{}, 1), make(chan string, 1))
	defer e.Close()
	io.WriteString(w, "\x1b[?1000hfirst line with a long tail\r\nsecond line with a long tail\r\nthird line with a long tail")
	io.WriteString(w, "\r") // A second read confirms the first batch was parsed.
	if err := e.Resize(10, 6); err != nil {
		t.Fatal(err)
	}
	io.WriteString(w, "\x1b[H\x1b[2K\x1b[2;1Hchanged")
	w.Close()
	<-e.Done()
	if err := e.Resize(40, 6); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(e.Line(0)) != "" || !strings.HasPrefix(e.Line(1), "changed") || strings.Contains(e.Line(1), "tail") || !strings.Contains(e.Line(2), "long tail") {
		t.Fatalf("unexpected rows %q %q %q", e.Line(0), e.Line(1), e.Line(2))
	}
}

func TestTerminalMouseGridClippedRowsFollowHeightShrink(t *testing.T) {
	e, _ := parse(t, 40, 4, 100, "\x1b[?1000hfirst line\r\nsecond long line\r\nthird long line\r\n$ ")
	for _, size := range [][2]int{{8, 4}, {8, 3}, {40, 3}} {
		if err := e.Resize(size[0], size[1]); err != nil {
			t.Fatal(err)
		}
	}
	if strings.TrimSpace(e.Line(0)) != "second long line" || strings.TrimSpace(e.Line(1)) != "third long line" || strings.TrimSpace(e.Line(2)) != "$" {
		t.Fatalf("misplaced rows %q %q %q", e.Line(0), e.Line(1), e.Line(2))
	}
}

func TestTerminalHistoryReflow(t *testing.T) {
	// Both sides of the height table cutoff, multi-byte single cells,
	// and a wide glyph straddling a wrap boundary.
	lines := []string{"", "➜───café", "abcd界xyzz", strings.Repeat("x", 511), strings.Repeat("y", 512)}
	e, _ := parse(t, 64, 5, 100, strings.Join(lines, "\r\n")+strings.Repeat("\r\n", 5))
	e.frame()
	if len(e.history.lines) != len(lines) || e.history.lines[1].wide != nil || e.history.lines[2].wide == nil {
		t.Fatal("incorrect history line classification")
	}
	for _, width := range []int{5, 8, 17, 64, 512, 7, 1} {
		if err := e.Resize(width, 5); err != nil {
			t.Fatal(err)
		}
		f := e.frame()
		want := 0
		for i, line := range e.history.lines {
			cells := []int{0, 8, 10, 511, 512}[i]
			rows := max(1, (cells+width-1)/width)
			if i == 2 && width == 1 {
				rows--
			}
			if i == 2 && width == 5 {
				rows = 3
			} // The wide glyph starts on the second row.
			if line.start != want || line.end != want+rows {
				t.Fatalf("width %d line %d: rows [%d,%d), want [%d,%d)", width, i, line.start, line.end, want, want+rows)
			}
			want += rows
		}
		if f.History != want {
			t.Fatalf("width %d: %d rows, want %d", width, f.History, want)
		}
		e.copySelection(tb.Request{EndY: want - 1, EndX: width})
		if got := strings.ReplaceAll(<-e.clip, "\n", ""); got != strings.Join(lines, "") {
			t.Fatalf("width %d: copied text changed: %.40q", width, got)
		}
	}
}

func BenchmarkTerminalSymbolResize(b *testing.B) {
	text := strings.ReplaceAll(coloredHistory(3000), "abcdefghij", "➜bcdefghij")
	e, _ := parse(b, 39, 29, 10000, text)
	e.frame()
	e.input(tb.Request{Op: "view", Offset: 4500})
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		if err := e.Resize(39-i%12, 29-i%8); err != nil {
			b.Fatal(err)
		}
		e.frame()
		i++
	}
}
