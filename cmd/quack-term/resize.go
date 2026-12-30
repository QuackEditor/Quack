package main

import te "github.com/ricochet1k/termemu"

func (t *emulator) Resize(w, h int) error {
	width, old := t.Size()
	// Snapshot and Restore are individually locked. Hold the parser at a
	// read boundary across both so no output can be overwritten in between.
	b := t.backend
	select {
	case <-b.idle:
		defer func() { b.idle <- struct{}{} }()
	case <-t.Done():
	}
	if w < width && !t.alt {
		t.rememberClipped(w, width, old)
	}
	if err := t.resizeGrid(w, h, old); err != nil {
		return err
	}
	if w > width && len(t.clipped) != 0 {
		return t.expandClipped(w)
	}
	return nil
}

// termemu truncates the active screen on a width reduction. Keep at most
// one original styled line per affected row, independent of scrollback.
// RegionChanged invalidates it on any write, erase or scroll.
func (t *emulator) rememberClipped(w, width, height int) {
	t.View(func(v te.LockedView) {
		for y := range height {
			if y < len(t.clipped) && t.clipped[y].Width != 0 {
				continue
			}
			line := v.StyledLine(0, width, y)
			end := 0
			for i, span := range line.Spans {
				end += span.Width
				if end <= w {
					continue
				}
				if !blankRow(line.Spans[i:]) {
					if len(t.clipped) < height {
						t.clipped = append(t.clipped, make([]te.Line, height-len(t.clipped))...)
					}
					t.clipped[y] = line
				}
				break
			}
		}
	})
}

func (t *emulator) expandClipped(w int) error {
	var snap te.Snapshot
	keep := false
	for y, line := range t.clipped {
		if line.Width == 0 {
			continue
		}
		if snap.Main.Lines == nil {
			snap = t.Snapshot()
		}
		// Restore clips the original spans to the new width, including
		// wide graphemes that straddled the previous right edge.
		snap.Main.Lines[y] = line
		if w >= line.Width {
			t.clipped[y] = te.Line{}
		} else {
			keep = true
		}
	}
	if !keep {
		t.clipped = nil
	}
	if snap.Main.Lines == nil {
		return nil
	}
	return t.Restore(snap)
}

// termemu adds space below the cursor when growing but always removes
// rows from the top when shrinking. Trim unused bottom rows first, so
// reversing a resize doesn't push the prompt into history.
func (t *emulator) resizeGrid(w, h, old int) error {
	if h == old {
		return t.Terminal.Resize(w, h)
	}
	b := t.backend
	// Track added height separately from the available history. The panel
	// can grow by more rows than there are to borrow, or resize several
	// times between frames.
	if !t.alt {
		t.extra = max(0, t.extra+h-old)
	}
	if h > old {
		return t.Terminal.Resize(w, h)
	}
	snap := t.Snapshot()
	if snap.OnAltScreen {
		return t.Terminal.Resize(w, h)
	}
	top := max(h, snap.Main.Cursor.Y+1)
	keep := old
	for keep > top && (keep > len(t.clipped) || t.clipped[keep-1].Width == 0) && blankRow(snap.Main.Lines[keep-1].Spans) {
		keep--
	}
	// Trim bottom padding and follow surviving rows as the top moves
	// into scrollback. A clipped row can temporarily look blank.
	if len(t.clipped) > 0 {
		end := min(keep, len(t.clipped))
		start := min(keep-h, end)
		n := copy(t.clipped, t.clipped[start:end])
		clear(t.clipped[n:])
		t.clipped = t.clipped[:n]
	}
	if keep == old {
		return t.Terminal.Resize(w, h)
	}
	for _, screen := range []*te.ScreenState{&snap.Main, &snap.Alt} {
		screen.Height = keep
		screen.BottomMargin = max(screen.TopMargin, screen.BottomMargin-(old-keep))
		if keep == h {
			screen.Width = w
		}
	}
	// A mixed shrink still needs to move real lines into scrollback.
	// Only notify the PTY of the final dimensions.
	b.deferSize = keep != h
	err := t.Restore(snap)
	b.deferSize = false
	if err != nil || keep == h {
		return err
	}
	return t.Terminal.Resize(w, h)
}

func blankRow(spans []te.Span) bool {
	for _, s := range spans {
		if s.Text != "" || s.Link != "" {
			return false
		}
		if bg, _ := s.Style.GetColor(te.ComponentBG); !bg.IsDefault() || s.Style.TestMode(te.ModeReverse|te.ModeUnderline|te.ModeStrike) {
			return false
		}
	}
	return true
}

// On growth, show the tail of history above the live grid in place of
// unused bottom space. No history is copied back into the parser. New
// output consumes this space, leaving the cursor at the live edge.
func (t *emulator) fitBorrowed(v te.LockedView) {
	t.borrowed = 0
	if t.extra == 0 {
		return
	}
	w, h := v.Size()
	t.extra = min(t.extra, h-1-v.CursorPos().Y)
	if v.GetViewInt(te.VIMouseMode) != te.MMNone {
		t.extra = 0
	}
	for y := h - 1; y >= h-t.extra; y-- {
		if !blankRow(v.StyledLine(0, w, y).Spans) {
			t.extra = h - 1 - y
			break
		}
	}
	t.borrowed = min(t.extra, t.history.len())
}
