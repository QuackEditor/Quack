package main

import (
	"slices"
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/markup"
)

// Compact tables use the same cell flow and hit testing as pages. Their
// height is an integral number of hover rows, including wrapped cells.
type compactTable struct {
	step, baseline int
	first          int // first visual row in the card
	offset         int // diagnostic prefix in the selectable text
	columns        []box
}

func (a *app) layoutHoverTable(c *hoverCard, rows markup.Document, available int) *markdownLayout {
	available = max(1, available)
	cols := max(1, min(len(rows[0].Cells), available/max(1, 5*a.cw)))
	widths := make([]int, cols)
	inset := min(7, available/cols/6)
	for _, row := range rows {
		for j, cell := range row.Cells {
			pen, widest := 0, 0
			for _, part := range cell {
				f := a.hoverFace(part.Style)
				for text := part.Text; text != ""; {
					line, rest, more := strings.Cut(text, "\n")
					pen += a.exactWidth(f, line)
					widest = max(widest, pen)
					if !more {
						break
					}
					text, pen = rest, 0
				}
			}
			widths[j%cols] = max(widths[j%cols], (widest+63)/64+2*inset)
		}
	}
	// Give short columns their natural width, then divide the remaining
	// space between longer columns. All bands share the same boundaries.
	sorted := slices.Clone(widths)
	slices.Sort(sorted)
	limit, remaining := available, available
	for i, w := range sorted {
		limit = remaining / (cols - i)
		if w >= limit {
			break
		}
		remaining -= w
	}
	t := &compactTable{step: c.step, baseline: c.baseline, offset: c.tableOffset}
	l := &markdownLayout{compact: t}
	for _, w := range widths {
		w = clamp(w, 1, limit)
		t.columns = append(t.columns, box{x: l.width + inset, w: w - 2*inset})
		l.width += w
	}
	a.measureMarkdown(l, rows, time.Time{})
	return l
}
