package main

import (
	te "github.com/ricochet1k/termemu"
	"github.com/rivo/uniseg"
)

// termemu normally pads each live row on growth. Repack soft-wrapped
// output before padding, while the original row widths are still known.
func (t *emulator) widen(width int) error {
	snap := t.Snapshot()
	s := &snap.Main
	changed := s.PendingWrap || s.SavedPendingWrap
	if s.PendingWrap {
		s.Cursor.X++
		s.PendingWrap = false
	}
	if s.SavedPendingWrap {
		s.SavedCursor.X++
		s.SavedPendingWrap = false
	}

	for y, line := range t.clipped {
		if line.Width == 0 {
			continue
		}
		s.Lines[y] = line
		changed = true
		if line.Width <= width {
			t.clipped[y] = te.Line{}
		}
	}
	if s.AutoWrap && s.TopMargin == 0 && s.BottomMargin == s.Height-1 && snap.ViewInts[te.VIMouseMode] == te.MMNone {
		changed = t.rewrap(s, width) || changed
	}
	for len(t.clipped) > 0 && t.clipped[len(t.clipped)-1].Width == 0 {
		t.clipped = t.clipped[:len(t.clipped)-1]
	}
	if !changed {
		return t.Terminal.Resize(width, s.Height)
	}
	s.Width, snap.Alt.Width = width, width
	return t.Restore(snap)
}

func (t *emulator) rewrap(s *te.ScreenState, width int) bool {
	dst := 0
	changed := false
	for first := 0; first < s.Height; {
		end := first + 1
		for end < s.Height && s.Wrapped[end] {
			end++
		}
		group := s.Lines[first:end]
		// Rows still wider than the target have a saved right edge.
		// Leave them intact until that edge fits again.
		repack := len(group) > 1
		for _, line := range group {
			if line.Width > width {
				repack = false
			}
		}
		rows := group
		if repack {
			rows = wrapRows(group, width)
			changed = true
		}
		move := func(pos *te.Pos, pending *bool) {
			if pos.Y < first || pos.Y >= end {
				return
			}
			if !repack {
				pos.Y -= first - dst
				return
			}
			x := pos.X
			for _, line := range group[:pos.Y-first] {
				x += line.Width
			}
			y := 0
			for y+1 < len(rows) && x >= rows[y].Width {
				x -= rows[y].Width
				y++
			}
			pos.X, pos.Y = min(x, width-1), dst+y
			*pending = x >= width
		}
		move(&s.Cursor, &s.PendingWrap)
		move(&s.SavedCursor, &s.SavedPendingWrap)
		copy(s.Lines[dst:], rows)
		s.Wrapped[dst] = s.Wrapped[first]
		for i := 1; i < len(rows); i++ {
			s.Wrapped[dst+i] = true
		}
		for i := 0; i < len(rows) && dst+i < len(t.clipped); i++ {
			if first+i < len(t.clipped) {
				t.clipped[dst+i] = t.clipped[first+i]
			} else {
				t.clipped[dst+i] = te.Line{}
			}
		}
		dst += len(rows)
		first = end
	}
	clear(s.Lines[dst:])
	clear(s.Wrapped[dst:])
	if dst < len(t.clipped) {
		clear(t.clipped[dst:])
	}
	return changed
}

func wrapRows(group []te.Line, width int) []te.Line {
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
			for len(spans) > 0 && blankRow(spans[len(spans)-1:]) {
				spans = spans[:len(spans)-1]
			}
		}
		for _, sp := range spans {
			row := &rows[len(rows)-1]
			if room := width - row.Width; sp.Width > room {
				// Each source span fits a whole new row, so at most one split.
				if room > 0 {
					part := spanPrefix(sp, room)
					if part.Width > 0 {
						row.Spans = append(row.Spans, part)
						row.Width += part.Width
						sp.Width -= part.Width
						sp.Text = sp.Text[len(part.Text):]
					}
				}
				rows = append(rows, te.Line{})
				row = &rows[len(rows)-1]
			}
			row.Spans = append(row.Spans, sp)
			row.Width += sp.Width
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
