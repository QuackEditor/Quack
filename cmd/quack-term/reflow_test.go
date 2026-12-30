package main

import (
	"strings"
	"testing"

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
