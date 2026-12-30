package main

import (
	"io"
	"strings"
	"testing"
	"time"

	tb "github.com/QuackEditor/Quack/internal/termbridge"
)

func TestTerminalSplitResizeRewrap(t *testing.T) {
	const quote = "I think the essential way to do anything great, you have to have some incremental development philosophy because you're just going to be wrong with your grand design that you don't iterate on."
	e, _ := parse(t, 29, 14, 100, "\x1b[32m"+quote+"\x1b[m\r\n\r\n$ ")
	for _, width := range []int{50, 79, 158, 230, 115, 64, 34, 33, 32, 33, 47, 19, 90, 230} {
		if err := e.Resize(width, 14); err != nil {
			t.Fatal(err)
		}
		n := (len(quote) + width - 1) / width
		for y := 0; y < n; y++ {
			want := quote[y*width : min(len(quote), (y+1)*width)]
			if got := e.Line(y); !strings.HasPrefix(got, want) || strings.TrimSpace(got[len(want):]) != "" {
				t.Fatalf("width %d row %d: %q want %q", width, y, got, want)
			}
		}
		f := e.frame()
		if f.Y != n+1 || f.X != 2 || strings.TrimSpace(e.Line(n)) != "" || !strings.HasPrefix(e.Line(n+1), "$ ") || strings.TrimSpace(e.Line(n+2)) != "" {
			t.Fatalf("width %d: prompt at %d,%d, want 2,%d", width, f.X, f.Y, n+1)
		}
	}
}

func TestTerminalRewrapCursor(t *testing.T) {
	e, _ := parse(t, 5, 6, 20, "abcde\r\nfghij\r\n1234567890")
	for _, width := range []int{7, 10, 12} {
		if err := e.Resize(width, 6); err != nil {
			t.Fatal(err)
		}
		s := e.Snapshot().Main
		if strings.TrimSpace(e.Line(0)) != "abcde" || strings.TrimSpace(e.Line(1)) != "fghij" || s.Cursor.Y != 2+9/width || s.Cursor.X != min(width-1, 10-(9/width)*width) || s.PendingWrap != (width == 10) {
			t.Fatalf("width %d: cursor %v pending %v", width, s.Cursor, s.PendingWrap)
		}
	}
}

func TestTerminalRewrapWideLink(t *testing.T) {
	e, _ := parse(t, 6, 6, 20, "abcdefg\x1b[31m\x1b]8;;https://example.org\a界hello\x1b]8;;\a\x1b[m\r\n$ ")
	if err := e.Resize(8, 6); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(e.Line(0)) != "abcdefg" || strings.TrimSpace(e.Line(1)) != "界hello" || e.StyledLine(0, 8, 1).Spans[0].Link != "https://example.org" {
		t.Fatalf("%q %q", e.Line(0), e.Line(1))
	}
	if err := e.Resize(20, 6); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(e.Line(0)) != "abcdefg界hello" {
		t.Fatalf("%q", e.Line(0))
	}
}

func TestTerminalRewrapLeavesAlternateScreenAlone(t *testing.T) {
	e, _ := parse(t, 6, 6, 20, "\x1b[?1049habcdefghijk")
	if err := e.Resize(16, 6); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(e.Line(0)) != "abcdef" || strings.TrimSpace(e.Line(1)) != "ghijk" {
		t.Fatal("alternate screen layout changed")
	}
}

func TestTerminalReflowOverflow(t *testing.T) {
	e, _ := parse(t, 40, 4, 100, "first line\r\nsecond long line\r\nthird long line\r\n$ ")
	for _, size := range [][2]int{{8, 4}, {8, 3}, {40, 3}, {40, 4}, {5, 4}, {40, 4}} {
		if err := e.Resize(size[0], size[1]); err != nil {
			t.Fatal(err)
		}
		f := e.frame()
		if f.Y != size[1]-1 || f.X != 2 {
			t.Fatalf("size %v: prompt %d,%d", size, f.X, f.Y)
		}
		e.copySelection(tb.Request{EndY: f.History + f.Rows - 1, EndX: f.Cols})
		if got := strings.ReplaceAll(<-e.clip, "\n", ""); strings.ReplaceAll(got, " ", "") != "firstlinesecondlonglinethirdlongline$" {
			t.Fatalf("size %v: %q", size, got)
		}
	}
}

func TestTerminalNarrowPromptSpaces(t *testing.T) {
	e, _ := parse(t, 30, 6, 20, "shell$\x1b[m  ")
	for _, width := range []int{7, 4, 8, 30} {
		if err := e.Resize(width, 6); err != nil {
			t.Fatal(err)
		}
		s := e.Snapshot().Main
		if s.Cursor.Y != 7/width || s.Cursor.X != min(width-1, 8-(7/width)*width) || s.PendingWrap != (8%width == 0) {
			t.Fatalf("width %d: cursor %v pending %v", width, s.Cursor, s.PendingWrap)
		}
	}
}

// Replay ZLE's SIGWINCH redraw, including its explicit newline when the
// prompt ends at the right margin. Check scrollback as well as the grid.
func TestTerminalShellRedraw(t *testing.T) {
	r, w := io.Pipe()
	defer r.Close()
	defer w.Close()
	e := newEngine(&memoryPTY{Reader: r}, 55, 8, 100, make(chan struct{}, 1), make(chan string, 1))
	defer e.Close()
	write := func(text string) {
		t.Helper()
		if _, err := io.WriteString(w, text); err != nil {
			t.Fatal(err)
		}
		// Reading this NUL confirms parsing finished for the previous batch.
		if _, err := io.WriteString(w, "\x00"); err != nil {
			t.Fatal(err)
		}
	}
	const prompt = "➜  quack:git:(feat/quack-term) "
	const output = "before final line"
	const colored = "\x1b[32m" + prompt + "\x1b[m"
	write(output + "\r\n" + colored + "\x1b[?2004h")
	old := 55
	for _, width := range []int{31, 30, 18, 16, 15, 14, 11, 10, 9, 10, 11, 16, 31, 55} {
		if err := e.Resize(width, max(4, width/5)); err != nil {
			t.Fatal(err)
		}
		redraw := "\r\r" + strings.Repeat("\x1b[A", 31/old) + "\x1b[J" + colored
		if width == 31 {
			redraw += "\r\n\x1b[K"
		}
		write(redraw)
		f := e.frame()
		e.copySelection(tb.Request{EndY: f.History + f.Rows - 1, EndX: f.Cols})
		got := <-e.clip
		if strings.ReplaceAll(strings.TrimSpace(got), "\n", "") != output+strings.TrimSpace(prompt) {
			t.Fatalf("width %d: %q", width, got)
		}
		old = width
	}
}

func TestTerminalShellResizeWithoutRedraw(t *testing.T) {
	e, _ := parse(t, 40, 6, 100, "\x1b[?2004h$ echo hello world")
	for _, width := range []int{12, 7, 10, 40} {
		if err := e.Resize(width, 6); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.TrimSpace(e.Line(0)); got != "$ echo hello world" {
		t.Fatal(got)
	}
}

// After the first wide character is cut off, the rest of the span starts with
// the zero-width one.
func TestTerminalReflowZeroWidthAtOneColumn(t *testing.T) {
	e, _ := parse(t, 10, 4, 50, "界\u200b界a\r\n\r\n\r\n\r\n\r\n")
	e.frame()
	if err := e.Resize(1, 4); err != nil {
		t.Fatal(err)
	}
	done := make(chan string, 1)
	go func() {
		f := e.frame()
		e.copySelection(tb.Request{EndY: f.History + f.Rows - 1, EndX: f.Cols})
		done <- <-e.clip
	}()
	select {
	case got := <-done:
		// Copied text never includes the zero-width space.
		if strings.TrimRight(got, "\n") != "界\n界\na" {
			t.Fatalf("copied %q", got)
		}
	case <-time.After(5 * time.Second):
		panic("the rewrap does not end") // do not let it use up the memory
	}
}

func TestTerminalScrollbackWideWrapPadding(t *testing.T) {
	e, _ := parse(t, 8, 4, 50, "abcdefg界hello\r\n\r\n\r\n\r\n\r\n")
	e.frame()
	var h20 int
	for _, width := range []int{20, 14, 9} {
		if err := e.Resize(width, 4); err != nil {
			t.Fatal(err)
		}
		f := e.frame()
		if width == 20 {
			h20 = f.History
		} else if width == 14 && f.History != h20 {
			t.Fatalf("width 14: history %d, want %d (wrap padding inflated logical width)", f.History, h20)
		}
		e.copySelection(tb.Request{EndY: f.History + f.Rows - 1, EndX: f.Cols})
		got := <-e.clip
		if width >= 14 {
			if strings.TrimRight(got, "\n") != "abcdefg界hello" {
				t.Fatalf("width %d: copied %q, want %q", width, got, "abcdefg界hello")
			}
		} else {
			lines := strings.Split(got, "\n")
			if len(lines) < 2 || lines[0] != "abcdefg界" || lines[1] != "hello" {
				t.Fatalf("width %d: lines %q", width, lines)
			}
		}
	}

	// Live grid cursor must also exclude the dropped wrap padding cell.
	live, _ := parse(t, 8, 6, 20, "abcdefg界hello")
	if err := live.Resize(20, 6); err != nil {
		t.Fatal(err)
	}
	s := live.Snapshot().Main
	if s.Cursor.X != 14 || s.Cursor.Y != 0 || s.PendingWrap {
		t.Fatalf("width 20 live cursor %+v pending=%v, want {14 0} false", s.Cursor, s.PendingWrap)
	}
	if err := live.Resize(14, 6); err != nil {
		t.Fatal(err)
	}
	s = live.Snapshot().Main
	if s.Cursor.X != 13 || s.Cursor.Y != 0 || !s.PendingWrap {
		t.Fatalf("width 14 live cursor %+v pending=%v, want {13 0} true", s.Cursor, s.PendingWrap)
	}
}
