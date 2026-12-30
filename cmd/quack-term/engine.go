package main

import (
	"slices"
	"strings"
	"time"

	tb "github.com/QuackEditor/Quack/internal/termbridge"
	te "github.com/ricochet1k/termemu"
	"github.com/rivo/uniseg"
)

// Start the parser only after applying the real grid size. Otherwise the
// shell's first prompt can be wrapped at the library's default width.
type backend struct {
	terminalPTY
	ready     chan struct{}
	idle      chan struct{}
	deferSize bool
}

// Hand the parser a new batch only after any pending screen edit.
func (b *backend) Read(data []byte) (int, error) {
	<-b.ready
	b.idle <- struct{}{}
	n, err := b.terminalPTY.Read(data)
	<-b.idle
	return n, err
}
func (b *backend) SetSize(w, h int) error {
	if b.deferSize {
		return nil
	}
	return b.Resize(w, h)
}

type emulator struct {
	te.EmptyFrontend
	te.Terminal
	backend               *backend
	extra, borrowed       int
	changes               chan struct{}
	clip                  chan string
	alt                   bool
	syncStart             time.Time
	history               historyIndex
	damaged               [1024]bool
	clipped               []te.Line
	lastOffset, lastWidth int
	lastAlt               bool
	lastNext              te.ScrollID
	previous, scratch     [][]tb.Run
}

func newEngine(p terminalPTY, w, h, history int, changes chan struct{}, clip chan string) *emulator {
	b := &backend{terminalPTY: p, ready: make(chan struct{}), idle: make(chan struct{}, 1)}
	t := &emulator{backend: b, changes: changes, clip: clip}
	t.Terminal = te.NewWithMode(t, b, te.TextReadModeGrapheme, te.WithScrollback(history))
	_ = t.Terminal.Resize(w, h)
	t.Scrollback().Clear()
	close(b.ready)
	return t
}

func (t *emulator) signal() {
	select {
	case t.changes <- struct{}{}:
	default:
	}
}
func (t *emulator) RegionChanged(_ te.LockedView, r te.Region, reason te.ChangeReason) {
	for y := max(0, r.Y); y < min(len(t.damaged), r.Y2); y++ {
		t.damaged[y] = true
		if y < len(t.clipped) && reason != te.CRResize && reason != te.CRRestore && reason != te.CRPalette {
			t.clipped[y] = te.Line{}
		}
	}
	if reason == te.CRScreenSwitch {
		t.clipped = nil
		t.alt = !t.alt
	}
	t.signal()
}
func (t *emulator) CursorMoved(_ te.LockedView, _, _ int)                        { t.signal() }
func (t *emulator) ViewFlagChanged(_ te.LockedView, _ te.ViewFlag, _ bool)       { t.signal() }
func (t *emulator) ViewStringChanged(_ te.LockedView, _ te.ViewString, _ string) { t.signal() }
func (t *emulator) ViewIntChanged(_ te.LockedView, _ te.ViewInt, _ int)          { t.signal() }
func (t *emulator) Clipboard(_ te.LockedView, selection string, data []byte) {
	if (selection == "" || selection == "c") && len(data) > 0 && len(data) <= tb.MaxText {
		select {
		case t.clip <- string(data):
		default:
		}
	}
}
func (t *emulator) PromptMark(_ te.LockedView, m te.PromptMark) {
	if m.Kind == te.PromptMarkDone {
		t.signal()
	}
}

func (t *emulator) spans(v te.LockedView, y int, reader *historyReader) []te.Span {
	w, h := v.Size()
	if y >= 0 && y < h {
		return v.StyledLine(0, w, y).Spans
	}
	if y >= 0 || t.alt || y < -t.history.len() {
		return nil
	}
	return t.history.spans(v.Scrollback(), t.history.len()+y, reader)
}
func terminalLabels(v te.LockedView) (string, string) {
	title := v.GetViewString(te.VSWindowTitle)
	if len(title) > 1024 {
		title = ""
	}
	return title, v.GetViewString(te.VSCurrentDirectory)
}

func (t *emulator) labels() (title, dir string) {
	t.View(func(v te.LockedView) { title, dir = terminalLabels(v) })
	return
}

func (t *emulator) frame() (f tb.Frame) {
	t.View(func(v te.LockedView) {
		f.Cols, f.Rows = v.Size()
		f.Alt = t.alt
		if !t.alt {
			t.history.update(v.Scrollback(), f.Cols)
			t.fitBorrowed(v)
			f.History = t.history.len() - t.borrowed
			f.Offset = max(0, t.history.offset()-t.borrowed)
		}
		f.Title, f.Directory = terminalLabels(v)
		f.Mouse = v.GetViewInt(te.VIMouseMode) != te.MMNone
		pos := v.CursorPos()
		f.X, f.Y = pos.X, pos.Y
		if !t.alt {
			f.Y += t.borrowed
		}
		shape := v.GetViewInt(te.VICursorShape)
		f.Shape = max(0, shape-1) / 2
		f.Blink = v.GetViewFlag(te.VFBlinkCursor) || shape%2 == 1
		f.Hidden = !v.GetViewFlag(te.VFShowCursor)
		n := f.Rows + tb.Overscan*2
		full := len(t.previous) != n
		if full {
			t.previous = make([][]tb.Run, n)
			t.scratch = make([][]tb.Run, n)
		}
		offset := f.Offset
		if !t.alt {
			offset += t.borrowed
		}
		moved := full || t.lastWidth != f.Cols || t.lastAlt != f.Alt || t.lastOffset != offset || t.lastNext != t.history.next
		t.lastWidth, t.lastAlt = f.Cols, f.Alt
		t.lastOffset, t.lastNext = offset, t.history.next
		var reader historyReader
		for i := range n {
			y := i - tb.Overscan - offset
			if !moved && (y < 0 || y >= f.Rows || !t.damaged[y]) {
				continue
			}
			row := runs(t.scratch[i][:0], t.spans(v, y, &reader))
			if full || !slices.Equal(row, t.previous[i]) {
				f.Lines = append(f.Lines, tb.Line{Y: i, Runs: row})
				t.scratch[i], t.previous[i] = t.previous[i], row
			} else {
				t.scratch[i] = row
			}
		}
		clear(t.damaged[:])
	})
	return
}
func colorCode(c te.Color) uint32 {
	if c.IsDefault() {
		return 0
	}
	if c.IsRGB() {
		return uint32(c.Index()) + 1
	}
	i := c.Index() & 255
	if c.IsBright() {
		i += 8
	}
	return tb.Palette + uint32(i)
}
func runs(out []tb.Run, spans []te.Span) []tb.Run {
	x := 0
	for _, s := range spans {
		fg, _ := s.Style.GetColor(te.ComponentFG)
		bg, _ := s.Style.GetColor(te.ComponentBG)
		r := tb.Run{X: x, Width: s.Width, Text: s.Text, Link: s.Link, FG: colorCode(fg), BG: colorCode(bg), Underline: s.Style.TestMode(te.ModeUnderline | te.ModeDoubleUnderline)}
		for i, m := range [...]te.Mode{te.ModeBold, te.ModeDim, te.ModeItalic, te.ModeBlink, te.ModeRapidBlink, te.ModeReverse, te.ModeInvisible, te.ModeStrike} {
			if s.Style.TestMode(m) {
				r.Attr |= 1 << i
			}
		}
		if len(s.Text) == s.Width || s.Text == "" {
			out = append(out, r)
		} else {
			g := uniseg.NewGraphemes(s.Text)
			for g.Next() {
				r.Text, r.Width = g.Str(), g.Width()
				out = append(out, r)
				r.X += r.Width
			}
		}
		x += s.Width
	}
	return out
}
func (t *emulator) copySelection(q tb.Request) {
	var b strings.Builder
	t.View(func(v te.LockedView) {
		w, h := v.Size()
		history := t.history.len()
		if t.alt {
			history = 0
		}
		var reader historyReader
		for y := max(0, q.Y); y <= min(q.EndY, history+h-1); y++ {
			l, r := 0, w
			if y == q.Y {
				l = q.X
			}
			if y == q.EndY {
				r = q.EndX
			}
			var row strings.Builder
			for _, run := range runs(nil, t.spans(v, y-history, &reader)) {
				lo, hi := max(l-run.X, 0), min(r-run.X, run.Width)
				if hi <= lo {
					continue
				}
				if run.Text == "" {
					row.WriteString(strings.Repeat(" ", hi-lo))
				} else if len(run.Text) == run.Width {
					row.WriteString(run.Text[lo:hi])
				} else {
					row.WriteString(run.Text)
				}
			}
			if y > q.Y {
				b.WriteByte('\n')
			}
			b.WriteString(strings.TrimRight(row.String(), " "))
			if b.Len() > tb.MaxText {
				return
			}
		}
	})
	if b.Len() > 0 && b.Len() <= tb.MaxText {
		select {
		case t.clip <- b.String():
		default:
		}
	}
}

// Bound the wait in case a program never sends the matching DECRST 2026.
func (t *emulator) synchronized() bool {
	if !t.GetViewFlag(te.VFSynchronizedOutput) {
		t.syncStart = time.Time{}
		return false
	}
	if t.syncStart.IsZero() {
		t.syncStart = time.Now()
	}
	return time.Since(t.syncStart) < time.Second
}
