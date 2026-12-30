package main

import (
	"slices"

	te "github.com/ricochet1k/termemu"
	"github.com/rivo/uniseg"
)

// A grid application owns its row positions. Only recover clipped cells.
func (t *emulator) widen(snap te.Snapshot, width int) error {
	s := &snap.Main
	for y, line := range t.clipped {
		if line.Width > 0 {
			s.Lines[y] = line
			if line.Width <= width {
				t.clipped[y] = te.Line{}
			}
		}
	}
	s.Width, snap.Alt.Width = width, width
	return t.Restore(snap)
}

// Rebuild only the live grid. Work upwards so that completed logical
// lines pushed off the top can go straight into termemu's scrollback
// at their original width, without splitting them at the viewport edge.
func (t *emulator) reflow(snap te.Snapshot, width, height int) error {
	s := &snap.Main
	for y, line := range t.clipped {
		if line.Width > 0 {
			s.Lines[y] = line
		}
	}
	t.clipped = nil
	end := s.Height
	for end > s.Cursor.Y+1 && blankRow(s.Lines[end-1].Spans) {
		end--
	}
	// Readline and ZLE redraw on SIGWINCH by moving up from the cursor
	// by the OLD number of prompt rows. Rewrapping those rows first
	// duplicates the prompt on shrink and erases output on growth.
	editing := snap.ViewFlags[te.VFBracketedPaste]
	input := s.Cursor.Y
	// ZLE emits an explicit CRLF when the prompt exactly fills a row.
	if editing && input > 0 && s.Cursor.X == 0 && !s.Wrapped[input] &&
		blankRow(s.Lines[input].Spans) && rowOverflows(s.Lines[input-1], s.Width-1) {
		input--
	}
	used := end
	lines := make([]te.Line, 0, height)
	wrapped := make([]bool, 0, height)
	cursor, saved := s.Cursor, s.SavedCursor
	for end > 0 {
		first := end - 1
		for first > 0 && s.Wrapped[first] {
			first--
		}
		group := s.Lines[first:end]
		// Blank cells before a prompt cursor are part of its position.
		minLast := 0
		if s.Cursor.Y == end-1 {
			minLast = s.Cursor.X
			if s.PendingWrap {
				minLast++
			}
		}
		rows := group
		fixed := editing && end > input && first <= s.Cursor.Y
		if !fixed && (len(group) > 1 || minLast > width || rowOverflows(group[0], width)) {
			rows = wrapRows(group, width, minLast)
		}
		if len(lines)+len(rows) > height && end <= s.Cursor.Y {
			break
		}
		move := func(p te.Pos, pending bool) (te.Pos, bool) {
			if fixed {
				return te.Pos{X: min(p.X, width-1), Y: p.Y - end - len(lines)}, pending && p.X == width-1
			}
			x := p.X
			if pending {
				x++
			}
			for _, line := range group[:p.Y-first] {
				x += line.Width
			}
			y := 0
			for y+1 < len(rows) && x >= rows[y].Width {
				x -= rows[y].Width
				y++
			}
			// Negative rows are relative to the end of the rebuilt content.
			return te.Pos{X: min(x, width-1), Y: y - len(rows) - len(lines)}, x >= width
		}
		if s.Cursor.Y >= first && s.Cursor.Y < end {
			cursor, s.PendingWrap = move(s.Cursor, s.PendingWrap)
		}
		if s.SavedCursor.Y >= first && s.SavedCursor.Y < end {
			saved, s.SavedPendingWrap = move(s.SavedCursor, s.SavedPendingWrap)
		}
		for i := len(rows) - 1; i >= 0; i-- {
			lines = append(lines, rows[i])
			wrapped = append(wrapped, i > 0 || s.Wrapped[first])
		}
		end = first
	}
	slices.Reverse(lines)
	slices.Reverse(wrapped)
	cursor.Y += len(lines)
	if saved.Y < 0 {
		saved.Y += len(lines)
	} else if saved.Y < end {
		saved.Y = 0
	}
	s.Cursor, s.SavedCursor = cursor, saved
	s.Lines, s.Wrapped = lines, wrapped

	// Use empty rows below the prompt first. Borrow the tail of history
	// when a full line crosses the boundary or reflow frees space again.
	if end > 0 || t.extra > 0 || used == s.Height {
		t.extra = max(0, height-len(lines))
	} else {
		t.extra = max(0, height-s.Height)
	}
	b := t.backend
	if end > 0 {
		b.deferSize = true
		err := t.Terminal.Resize(s.Width, s.Height-end)
		b.deferSize = false
		if err != nil {
			return err
		}
	}
	// A single logical line (for example a long command) can itself
	// exceed the viewport. Let termemu scroll its excess rows normally.
	gridHeight := max(height, len(lines))
	for _, screen := range []*te.ScreenState{s, &snap.Alt} {
		screen.Width, screen.Height, screen.BottomMargin = width, gridHeight, gridHeight-1
	}
	if editing {
		t.rememberClipped(width, lines[max(0, len(lines)-height):])
	}
	b.deferSize = gridHeight > height
	err := t.Restore(snap)
	b.deferSize = false
	if err != nil || gridHeight == height {
		return err
	}
	return t.Terminal.Resize(width, height)
}

// Padding alone does not require splitting or copying a styled row.
func rowOverflows(line te.Line, width int) bool {
	end := line.Width
	for i := len(line.Spans) - 1; i >= 0 && end > width; i-- {
		if !blankRow(line.Spans[i : i+1]) {
			return true
		}
		end -= line.Spans[i].Width
	}
	return false
}

func wrapRows(group []te.Line, width, minLast int) []te.Line {
	rows := make([]te.Line, 1, len(group))
	for i, line := range group {
		spans := line.Spans
		// A wide glyph at the wrap boundary leaves one padding cell.
		// Exclude it from both the text and logical cursor offset.
		if i+1 < len(group) && len(spans) > 0 && spans[len(spans)-1].Text == "" && spans[len(spans)-1].Width == 1 && startsWide(group[i+1]) {
			spans = spans[:len(spans)-1]
			group[i].Width--
		}
		if i == len(group)-1 {
			used := line.Width
			for len(spans) > 0 && used > minLast && blankRow(spans[len(spans)-1:]) {
				last := &spans[len(spans)-1]
				if used-last.Width < minLast {
					last.Width -= used - minLast
					break
				}
				used -= last.Width
				spans = spans[:len(spans)-1]
			}
		}
		for _, sp := range spans {
			row := &rows[len(rows)-1]
			for sp.Width > width-row.Width {
				room := width - row.Width
				if room > 0 {
					part := spanPrefix(sp, room)
					// Even a one-column pane must consume a wide glyph.
					if part.Width == 0 && row.Width == 0 {
						g := uniseg.NewGraphemes(sp.Text[len(part.Text):])
						if g.Next() {
							part.Text = sp.Text[:len(part.Text)+len(g.Str())]
							part.Width = g.Width()
						} else {
							part.Text, part.Width = sp.Text, sp.Width
						}
					}
					if part.Width > 0 {
						appendSpan(row, part)
						sp.Width -= part.Width
						sp.Text = sp.Text[len(part.Text):]
					}
				}
				if sp.Width <= 0 {
					break
				}
				rows = append(rows, te.Line{})
				row = &rows[len(rows)-1]
			}
			if sp.Width > 0 {
				appendSpan(row, sp)
			}
		}
	}
	return rows
}

func spanPrefix(sp te.Span, room int) te.Span {
	if sp.Text == "" {
		sp.Width = room
	} else if len(sp.Text) == sp.Width {
		sp.Text, sp.Width = sp.Text[:room], room
	} else {
		g := uniseg.NewGraphemes(sp.Text)
		n := 0
		sp.Width = 0
		for g.Next() && sp.Width+g.Width() <= room {
			sp.Width += g.Width()
			n += len(g.Str())
		}
		sp.Text = sp.Text[:n]
	}
	return sp
}

func startsWide(line te.Line) bool {
	if len(line.Spans) == 0 {
		return false
	}
	g := uniseg.NewGraphemes(line.Spans[0].Text)
	return g.Next() && g.Width() > 1
}

func appendSpan(row *te.Line, sp te.Span) {
	row.Width += sp.Width
	if n := len(row.Spans); n > 0 {
		prev := &row.Spans[n-1]
		if prev.Style == sp.Style && prev.Link == sp.Link && (prev.Text == "") == (sp.Text == "") {
			prev.Text += sp.Text
			prev.Width += sp.Width
			return
		}
	}
	row.Spans = append(row.Spans, sp)
}
