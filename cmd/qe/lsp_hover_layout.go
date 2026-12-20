package main

import (
	"bytes"

	"qe/internal/lspbridge"
)

// Measure each display unit once. Painting, dragging across soft wraps and
// clicking links use these same advances even as the typeface changes.
type hoverCell struct {
	end, width int
	style      lspbridge.HoverStyle
	color      ink
	link       string
}

type hoverLine struct {
	start, indent int
	cells         []hoverCell
}

func (a *app) hoverFace(style lspbridge.HoverStyle) *face {
	switch {
	case style&(lspbridge.InlineCode|lspbridge.CodeBlock) != 0:
		return &a.code
	case style&lspbridge.Emphasis != 0:
		return &a.italic
	default:
		return &a.ui
	}
}

func (a *app) layoutHover(c *hoverCard, anchor box) {
	const maxLines = 512
	maxW := min(610, a.w-16)
	width := 234
	if c.mdn != "" {
		width = 335
	}
	c.step = max(24, a.fieldLine()+2, a.Font+6)
	runs := c.runs
	var run lspbridge.HoverRun
	var lexer syntax
	source := []byte(c.text)
	for start := 0; start < len(source) && len(c.lines) < maxLines; {
		end := bytes.IndexByte(source[start:], '\n')
		if end < 0 {
			end = len(source)
		} else {
			end += start
		}
		var cells []hoverCell
		var tokenEnd int
		color := a.fg
		for at := start; at < end; {
			if at >= run.End {
				// Empty lines can skip an entire run, e.g. a blank code block.
				for len(runs) > 0 && runs[0].End <= at {
					runs = runs[1:]
				}
				run = lspbridge.HoverRun{End: len(source)}
				if len(runs) > 0 {
					if runs[0].Start > at {
						run.End = runs[0].Start
					} else {
						run, runs = runs[0], runs[1:]
						lexer = syntax{kind: fenceKind([]byte(run.Language))}
					}
				}
			}
			if at >= tokenEnd {
				tokenEnd, color = min(run.End, end), a.fg
				switch {
				case run.Style&lspbridge.CodeBlock != 0:
					n, tint := lexer.next(a.palette, source[at:tokenEnd], at == start)
					tokenEnd, color = at+n, tint
				case run.URL != "" || run.Style&lspbridge.Heading != 0:
					color = a.blue
				case run.Style&lspbridge.InlineCode != 0:
					color = a.teal
				case run.Style&lspbridge.Emphasis != 0:
					color = a.purple
				case run.Style&(lspbridge.Quote|lspbridge.Strike) != 0:
					color = a.dim
				}
			}
			n, w := a.labelUnit(a.hoverFace(run.Style), c.text[at:end])
			at += n
			cells = append(cells, hoverCell{at, w, run.Style, color, run.URL})
			// A single generated signature can be many megabytes long.
			if len(cells) >= maxLines*128 {
				break
			}
		}
		if len(cells) == 0 {
			c.lines = append(c.lines, hoverLine{start: start})
		}
		indent := 0
		for len(cells) > 0 && len(c.lines) < maxLines {
			n, w, cut, cutWidth := 0, indent, 0, 0
			for i, cell := range cells {
				if i > 0 && w+cell.width > maxW-36 {
					if cut > 0 {
						n, w = cut, cutWidth
					}
					break
				}
				n, w = i+1, w+cell.width
				ch := source[cell.end-1]
				if ch == ' ' || cell.style&lspbridge.CodeBlock != 0 && (ch == ',' || ch == '(' || ch == '.') {
					cut, cutWidth = n, w
				}
			}
			width = max(width, w+36)
			c.lines = append(c.lines, hoverLine{start, indent, cells[:n:n]})
			if cells[0].style&lspbridge.CodeBlock != 0 {
				indent = 2 * a.cw
			}
			start, cells = cells[n-1].end, cells[n:]
		}
		start = end + 1
	}
	width = min(width, maxW)
	above, below := anchor.y-a.barHeight()-5, a.contentBottom()-anchor.y-anchor.h-5
	c.rows = min(12, len(c.lines), max(1, (max(above, below)-49)/c.step))
	height := 49 + c.rows*c.step
	y := anchor.y + anchor.h
	if height > below {
		y = anchor.y - height
	}
	c.panel = box{clamp(anchor.x-8, 8, a.w-width-8), max(a.barHeight(), y), width, height}
}

func (a *app) drawHoverLines(c *hoverCard) {
	b, step := c.panel, c.step
	for i, line := range c.lines[c.top : c.top+c.rows] {
		y, x := b.y+39+i*step, b.x+18+line.indent
		if len(line.cells) == 0 {
			continue
		}
		style := line.cells[0].style
		switch {
		case style&lspbridge.Rule != 0:
			a.divider(b.x+14, y+step/2, b.w-28)
			continue
		case style&lspbridge.CodeBlock != 0:
			a.fill(b.x+8, y, b.w-16, step, a.top)
		case style&lspbridge.Quote != 0:
			a.fill(b.x+9, y, 3, step, a.muted)
		}
		var diagnostic ink
		for _, issue := range c.diagnostics {
			if line.start < issue.end {
				diagnostic = a.diagnosticColor(issue.severity)
				break
			}
		}
		at := line.start
		for _, cell := range line.cells {
			color := cell.color
			if diagnostic != 0 {
				color = diagnostic
			}
			if at < c.selection.hi() && cell.end > c.selection.lo() {
				a.fill(x, y, cell.width, step, a.selection)
			} else if cell.style&lspbridge.InlineCode != 0 {
				a.fill(x, y+2, cell.width, step-4, a.teal.opacity(22))
			}
			f := a.hoverFace(cell.style)
			baseline := y + step/2 + 5
			if f == &a.code {
				baseline = y + (step+a.Font)/2 - 2
			}
			s := c.text[at:cell.end]
			a.label(f, x, baseline, s, color)
			if cell.style&lspbridge.Strong != 0 {
				a.label(f, x+1, baseline, s, color.opacity(145))
			}
			if cell.link != "" {
				a.fill(x, baseline+2, cell.width, 1, a.blue)
			}
			if cell.style&lspbridge.Strike != 0 {
				a.fill(x, y+step/2, cell.width, 1, color)
			}
			at, x = cell.end, x+cell.width
		}
	}
}
