package main

import (
	"fmt"
	"strings"
	"time"

	"qe/internal/lspbridge"
)

const diagnosticDelay = 250 * time.Millisecond

type diagnosticState struct {
	doc               *document
	name              string
	version, revision uint64
	due               time.Time
	saved             bool
	pending           chan struct{}
	items             []lspbridge.Diagnostic

	first, last, indent int
	rows                map[int]*diagnosticRow
}

type diagnosticRow struct {
	spans []diagnosticSpan
	lens  box
}

type diagnosticSpan struct {
	item       *lspbridge.Diagnostic
	start, end int // visual columns, exclusive end
	hit        box
}

// Coalesce typing into one immutable draft snapshot. Never enqueue more
// work behind a slow server or wake an idle helper for an unchanged tab.
func (a *app) tickDiagnostics(now time.Time) {
	c := a.lsp
	if !a.lspAvailable() || a.doc().root.len() > lspbridge.MaxDocument {
		if c != nil && c.diagnostics.doc != nil {
			d := &c.diagnostics
			*d = diagnosticState{revision: d.revision + 1, pending: d.pending}
			a.paint = true
		}
		return
	}
	doc, name := a.doc(), a.activeName()
	if c == nil || c.diagnostics.doc != doc || c.diagnostics.name != name || c.diagnostics.version != doc.version {
		c = a.languageClient()
		d := &c.diagnostics
		*d = diagnosticState{
			doc: doc, name: name, version: doc.version, revision: d.revision + 1,
			pending: d.pending, due: now.Add(diagnosticDelay),
			saved: d.doc == doc && d.saved && !doc.dirty(),
		}
		a.paint = true
	}
	d := &c.diagnostics
	select {
	case r := <-c.reports:
		if r.Revision == d.revision {
			d.items, d.rows = r.Items, nil
			a.paint = true
			// A diagnostic can arrive after the initial symbol hover.
			c.hover.refresh = true
		}
	default:
	}
	if d.pending != nil {
		select {
		case <-d.pending:
			d.pending = nil
		default:
			return
		}
	}
	if d.due.IsZero() || now.Before(d.due) || doc.src != nil && doc.src.ready != nil {
		return
	}
	d.due = time.Time{}
	s, err := a.lspSnapshot(lspbridge.Diagnostics, 0, "")
	if err != nil {
		return
	}
	s.query.Revision, s.query.Saved = d.revision, d.saved
	d.saved = false
	done := make(chan struct{})
	d.pending = done
	go func() {
		defer close(done)
		s.run(c.ctx, c)
	}()
}

// Expand multiline ranges only over the visible rows. Cache the UTF-16
// conversion until the document, diagnostics, indentation or viewport changes.
func (d *diagnosticState) visible(first, last, size int) map[int]*diagnosticRow {
	if len(d.items) == 0 {
		return nil
	}
	if d.rows != nil && d.first == first && d.last == last && d.indent == size {
		return d.rows
	}
	d.first, d.last, d.indent = first, last, size
	d.rows = make(map[int]*diagnosticRow)
	t := d.doc.root
	for _, severity := range []int{lspbridge.Error, lspbridge.Warning} {
		for i := range d.items {
			item := &d.items[i]
			start, end := item.Range.Start, item.Range.End
			if item.Severity != severity || start.Line > last || end.Line < first || start.Line < 0 || end.Line >= t.lines() {
				continue
			}
			lo, ok := lspOffset(t, start)
			hi, valid := lspOffset(t, end)
			if !ok || !valid || hi < lo {
				continue
			}
			x0, _ := t.xy(lo, size)
			x1, _ := t.xy(hi, size)
			for line := max(first, start.Line); line <= min(last, end.Line); line++ {
				left, right := 0, x1
				if line == start.Line {
					left = x0
				}
				if line < end.Line {
					right, _ = t.xy(t.end(line), size)
				} else if line != start.Line && end.Character == 0 {
					break
				}
				row := d.rows[line]
				if row == nil {
					row = &diagnosticRow{}
					d.rows[line] = row
				}
				row.spans = append(row.spans, diagnosticSpan{item: item, start: left, end: max(left+1, right)})
			}
		}
	}
	return d.rows
}

func (a *app) diagnosticColor(severity int) ink {
	if severity == lspbridge.Warning {
		return a.gitChanged
	}
	return a.red
}

// Keep annotations outside the document, selection and scroll width.
func (a *app) drawDiagnostics(row *diagnosticRow, line, left, right, y, end int) {
	row.lens = box{}
	var primary *lspbridge.Diagnostic
	// Draw errors last so a warning cannot cover an overlapping error.
	for i := len(row.spans) - 1; i >= 0; i-- {
		span := &row.spans[i]
		color := a.diagnosticColor(span.item.Severity)
		if span.item.Range.Start.Line == line {
			primary = span.item
		}
		x0 := left + span.start*a.cw
		from, to := max(x0, a.clip.x), min(left+span.end*a.cw, right)
		span.hit = box{from, y, max(0, to-from), a.lh}
		for x := from; x < to; x++ {
			dy := [...]int{0, 1, 2, 2, 1, 0}[(x-x0)%6]
			a.fill(x, y+a.lh-4+dy, 1, 2, color)
		}
	}
	x := max(a.clip.x+3, left+end*a.cw+18)
	if primary == nil || x+20 > right {
		return
	}
	color := a.diagnosticColor(primary.Severity)
	icon := iconClose
	if primary.Severity == lspbridge.Warning {
		icon = iconWarning
	}
	if a.lh >= 18 {
		a.badge(x+8, y+a.lh/2, 8, icon, color)
	} else {
		a.icon(icon, x+8, y+a.lh/2, color)
	}
	msg, _, _ := strings.Cut(primary.Message, "\n")
	msg = strings.TrimSpace(strings.ReplaceAll(msg, "\t", " "))
	suffix := ""
	if len(row.spans) > 1 {
		suffix = fmt.Sprintf("  +%d", len(row.spans)-1)
	}
	width := right - x - 30 - a.width(&a.small, suffix)
	ellipsis := a.width(&a.small, "…")
	for at, used, cut := 0, 0, 0; at < len(msg); {
		n, w := a.labelUnit(&a.small, msg[at:])
		if used+w > width {
			msg = msg[:cut] + "…"
			break
		}
		at, used = at+n, used+w
		if used+ellipsis <= width {
			cut = at
		}
	}
	baseline := y + a.lh/2 + 5
	stop := a.note(x+22, baseline, msg+suffix, color)
	row.lens = box{x, y, min(stop, right) - x, a.lh}
}
