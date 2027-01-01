package main

import (
	"fmt"
	"image"
	"math"
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

const diagnosticDelay = 250 * time.Millisecond

type diagnosticSync struct {
	revision uint64
	mode     string
	saved    bool
}

type diagnosticState struct {
	doc               *document
	name              string
	version, revision uint64
	due               time.Time
	saved             bool
	pending           chan diagnosticSync
	publications      uint64
	useProject        bool
	items             []lspbridge.Diagnostic

	first, last, indent int
	rows                map[int]*diagnosticRow
}

type diagnosticRow struct {
	spans []diagnosticSpan
	count int // a single diagnostic can span two writing directions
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
	a.syncDiagnostics(now, diagnosticDelay)
}

func (a *app) syncDiagnostics(now time.Time, delay time.Duration) {
	c := a.lsp
	if c != nil {
		if status := c.latest.Load(); status != c.status {
			c.status = status
			if status != nil && status.State == lspbridge.Failed {
				a.clearSemantic()
			}
			a.paint = true
		}
		a.pollProblems()
	}
	if !a.lspAvailable() || a.doc().root.len() > lspbridge.MaxDocument {
		if a.focused && a.undisturbed() && a.extensions.chosen == nil && a.needsServerApproval() {
			if _, group := lspbridge.Language(a.activeName()); group != "" && !a.askedServers[group] {
				a.reviewServer()
			}
		}
		if c != nil && c.diagnostics.doc != nil {
			a.clearSemantic()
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
		if c.semantic != nil {
			c.invalidateColors()
		}
		*d = diagnosticState{
			doc: doc, name: name, version: doc.version, revision: d.revision + 1,
			pending: d.pending, due: now.Add(delay),
			useProject: (d.doc != doc || d.name != name) && !doc.dirty(),
			saved:      d.doc == doc && d.saved && !doc.dirty(),
		}
		a.paint = true
	}
	d := &c.diagnostics
	if r := c.folds.Swap(nil); r != nil && r.Revision == d.revision {
		doc.foldHints = makeFoldSet(r.Ranges, doc.root.lines())
		doc.foldVersion = doc.version
		a.paint = true
	}
	select {
	case r := <-c.reports:
		if r.Revision == d.revision {
			d.publications++
			d.useProject = false
			d.items, d.rows = r.Items, nil
			a.paint = true
			// A diagnostic can arrive after the initial symbol hover.
			c.hover.refresh = true
		}
	default:
	}
	// Push servers may have already reported this file before didOpen.
	// Follow project updates until the first draft report, even an empty one.
	if d.useProject {
		items := a.session.problems.files[name]
		if len(items) != len(d.items) || len(items) > 0 && &items[0] != &d.items[0] {
			d.items, d.rows = items, nil
		}
	}
	if d.pending != nil {
		select {
		case sync := <-d.pending:
			d.pending = nil
			if sync.revision == d.revision && a.prefs.SemanticHighlighting && sync.mode != "" {
				c.colorsSynced(sync, now)
			}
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
	s.query.Folding = doc.root.len() <= 1<<20
	s.query.Highlight = a.prefs.SemanticHighlighting
	s.query.Project = true
	d.saved = false
	done := make(chan diagnosticSync, 1)
	d.pending = done
	go func() {
		defer close(done)
		r, _ := s.run(c.ctx, c)
		done <- diagnosticSync{s.query.Revision, r.TokenMode, s.query.Saved}
		postWake()
	}()
}

// Diagnostic hit boxes use window coordinates. Each inactive view needs
// its own geometry, even when two panes show the same document.
func (a *app) paneDiagnostics(d *document) *diagnosticState {
	if a.lsp == nil {
		return nil
	}
	current := &a.lsp.diagnostics
	if current.doc != d || current.version != d.version {
		current = nil
	}
	if a.passive == nil {
		return current
	}
	state := &a.passive.diagnostics
	items := a.session.problems.shown[a.activeName()]
	if current != nil {
		items = current.items
	}
	if len(items) == 0 {
		*state = diagnosticState{}
		return nil
	}
	if state.doc != d || state.version != d.version || len(items) != len(state.items) || &items[0] != &state.items[0] {
		*state = diagnosticState{doc: d, version: d.version, items: items}
	}
	return state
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
				row.count++
				t.lineDirections(line, size).spans(selectionSpan{left, max(left+1, right)}, func(part selectionSpan) {
					row.spans = append(row.spans, diagnosticSpan{item: item, start: part.left, end: part.right})
				})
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

// Rasterize a one-pixel stroke at the display scale. Tile several periods
// at once so long diagnostics need only a few quads.
func squiggleMask(dpi scale) *image.Alpha {
	period, height := dpi.px(6), dpi.px(3)
	m := image.NewAlpha(image.Rect(0, 0, 8*period, height))
	pen := max(1., float64(dpi))
	for x := 0; x < m.Stride; x++ {
		phase := 2 * math.Pi * (float64(x%period) + .5) / float64(period)
		center := float64(height)/2 - (float64(height)-pen)/2*math.Cos(phase)
		for y := 0; y < height; y++ {
			coverage := (pen+1)/2 - math.Abs(float64(y)+.5-center)
			m.Pix[y*m.Stride+x] = uint8(255*min(1., max(0., coverage)) + .5)
		}
	}
	return m
}

func (p *painter) drawSquiggle(origin, from, to, bottom int, color ink) {
	if from >= to {
		return
	}
	if p.squiggleMask.w == 0 {
		p.squiggleMask = p.cacheMask(squiggleMask(p.scale))
	}
	m := p.squiggleMask
	x, end, y := p.drawX(from), p.drawX(to), p.drawY(bottom)-m.h
	// Keep the wave anchored to the token when its start scrolls offscreen.
	offset := (x - p.drawX(origin)) % m.w
	for x < end {
		w := min(m.w-offset, end-x)
		p.emit(x, y, w, m.h, m.x+offset, m.y, color)
		x += w
		offset = 0
	}
}

// Center the visible ascenders and descenders in device pixels. Use the same
// glyphs for every message so the baseline stays put as the wording changes.
func (p *painter) diagnosticBaseline(y int) int {
	top := p.glyph(&p.small, 'h').dy
	g := p.glyph(&p.small, 'p')
	bottom := g.dy + g.at.h
	end := p.drawY(y + p.lh)
	centered := (p.drawY(y) + end - top - bottom) / 2
	// Lower the text by one device pixel to align it with the badge.
	return min(centered+1, end-bottom)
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
		a.drawSquiggle(x0, from, to, y+a.lh, color)
	}
	x := max(a.clip.x+3, left+end*a.cw+18)
	if primary == nil || x+20 > right {
		return
	}
	color := a.diagnosticColor(primary.Severity)
	icon := iconSmallClose
	if primary.Severity == lspbridge.Warning {
		icon = iconWarning
	}
	a.badge(x+8, y+a.lh/2, min(8, a.lh/2), icon, color)
	msg, _, _ := strings.Cut(primary.Message, "\n")
	msg = strings.TrimSpace(strings.ReplaceAll(msg, "\t", " "))
	suffix := ""
	if row.count > 1 {
		suffix = fmt.Sprintf("  +%d", row.count-1)
	}
	width := (right-x-30)*64 - a.exactWidth(&a.small, suffix)
	ellipsis := a.exactWidth(&a.small, "…")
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
	stop := a.labelAt(&a.small, x+22, a.diagnosticBaseline(y), msg+suffix, color)
	row.lens = box{x, y, min(stop, right) - x, a.lh}
}
