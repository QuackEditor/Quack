package main

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

const maxAnnotations = 10_000

type annotationBatch struct {
	Path, Revision string
	Marks          []struct {
		Line         *int
		Range        *extbridge.Range
		Color, Label string
	}
}

// A range has one entry per affected source line. This bounds the work of
// drawing a row even when scrolling into the middle of many overlapping ranges.
type annotationMark struct {
	line         int
	span         cursor // empty for a whole-line tint
	color, label string
}

type annotationLayer struct {
	owner string
	marks []annotationMark // stable order within each line
}

func (d *document) clearAnnotations(owner string) {
	d.annotations = slices.DeleteFunc(d.annotations, func(l *annotationLayer) bool {
		return owner == "" || l.owner == owner
	})
}

func (a *app) clearAnnotations(owner string) {
	if a.session == nil {
		return
	}
	for _, t := range a.Tabs {
		if d := t.doc; d != nil && len(d.annotations) != 0 {
			d.clearAnnotations(owner)
			a.paint = true
		}
	}
}

// Like status updates, marks can arrive after the command loses focus.
func (c *extensionClient) setAnnotations(a *app, m extbridge.Message, q *annotationBatch) {
	x := a.extensions.byID(m.Extension)
	if x == nil || x.API < 5 || x.Permissions.Documents == "" || !a.extensionAllowed(x) {
		c.reply(m.ID, nil, extbridge.Errorf(extbridge.PermissionDenied, "Annotations require API 5 and document read"))
		return
	}
	if q == nil {
		a.clearAnnotations(x.ID)
		c.reply(m.ID, nil, nil)
		return
	}
	d, err := a.extensionDocument(q.Path)
	stale := extbridge.Errorf(extbridge.StaleDocument, "The document changed")
	switch {
	case err != nil:
		c.reply(m.ID, nil, err)
		return
	case a.extensionRevision(d) != q.Revision:
		c.reply(m.ID, nil, stale)
		return
	case len(q.Marks) == 0:
		d.clearAnnotations(x.ID)
		a.paint = true
		c.reply(m.ID, nil, nil)
		return
	}
	select {
	case c.work <- struct{}{}:
	default:
		c.reply(m.ID, nil, extbridge.Errorf(extbridge.Busy, "Too many calls are running"))
		return
	}
	// Keep the last good batch visible. A newer request, a clear or an
	// edit removes this ticket so a slow worker cannot put marks back.
	layer := &annotationLayer{owner: x.ID}
	if i := slices.IndexFunc(d.annotations, func(l *annotationLayer) bool { return l.owner == x.ID }); i >= 0 {
		layer.marks = d.annotations[i].marks
		d.annotations[i] = layer
	} else {
		d.annotations = append(d.annotations, layer)
	}
	root := d.root
	go func() {
		defer func() { <-c.work }()
		marks, err := q.prepare(root)
		c.post(func(a *app) {
			if current, _ := a.extensionDocument(q.Path); current != d || !slices.Contains(d.annotations, layer) || a.extensionRevision(d) != q.Revision {
				err = stale
			} else if err == nil {
				layer.marks = marks
				a.paint = true
			} else if len(layer.marks) == 0 {
				d.clearAnnotations(x.ID)
			}
			c.reply(m.ID, nil, err)
		})
	}()
}

func (q *annotationBatch) prepare(root *tree) ([]annotationMark, error) {
	invalid := extbridge.Errorf(extbridge.InvalidArgument, "Invalid annotation position, color or label")
	tooMany := extbridge.Errorf(extbridge.TooLarge, "At most 10,000 annotations and 32 per line")
	marks := make([]annotationMark, 0, len(q.Marks))
	var text string
	var starts []int
	counts := make(map[int]uint8, len(q.Marks))
	for _, v := range q.Marks {
		switch v.Color {
		case "blue", "dim", "green", "purple", "red", "yellow":
		default:
			return nil, invalid
		}
		if utf8.RuneCountInString(v.Label) > 40 || strings.IndexFunc(v.Label, unicode.IsControl) >= 0 || strings.ContainsAny(v.Label, "\u2028\u2029") {
			return nil, invalid
		}
		m := annotationMark{color: v.Color, label: v.Label}
		first, last := 0, 0
		switch r := v.Range; {
		case r == nil && v.Line != nil:
			first, last = *v.Line, *v.Line
			if first < 0 || first >= root.lines() {
				return nil, invalid
			}
		case r != nil && v.Line == nil:
			if starts == nil {
				var err error
				text, err = documentText(root)
				if err != nil {
					return nil, err
				}
				starts = extensionLineStarts(text)
			}
			first, last = r.Start.Line, r.End.Line
			if r.End.Character == 0 {
				last--
			}
			// Limit repeated UTF-16 scans of the same long line too.
			if counts[first] >= 32 {
				return nil, tooMany
			}
			start, ok := extensionOffset(text, starts, r.Start)
			end, valid := extensionOffset(text, starts, r.End)
			if !ok || !valid || start >= end {
				return nil, invalid
			}
			m.span = cursor{start, end}
		default:
			return nil, invalid
		}
		if last-first+1 > maxAnnotations-len(marks) {
			return nil, tooMany
		}
		for m.line = first; m.line <= last; m.line++ {
			counts[m.line]++
			if counts[m.line] > 32 {
				return nil, tooMany
			}
			marks = append(marks, m)
			m.label = ""
		}
	}
	slices.SortStableFunc(marks, func(x, y annotationMark) int { return x.line - y.line })
	return marks, nil
}

func (a *app) drawAnnotations(layers []*annotationLayer, s wrapSegment, left, right, x, y int, rtl hebrewRuns) *annotationMark {
	var label *annotationMark
	for _, l := range layers {
		i, _ := slices.BinarySearchFunc(l.marks, s.line, func(m annotationMark, n int) int { return m.line - n })
		for ; i < len(l.marks) && l.marks[i].line == s.line; i++ {
			m := &l.marks[i]
			if m.label != "" && label == nil {
				label = m
			}
			tint := a.viewInk(m.color).opacity(35)
			if m.span.empty() {
				a.fill(left, y, right-left, a.lh, tint)
				continue
			}
			if m.span.Head <= s.from || s.to < s.end && m.span.Anchor >= s.to {
				continue
			}
			rtl.spans(s.selection(m.span).shifted(-s.indent), func(part selectionSpan) {
				a.fill(x+part.left*a.cw, y, (part.right-part.left)*a.cw, a.lh, tint)
			})
		}
	}
	return label
}

func (a *app) annotationLabel(m *annotationMark, left, right, endX, y int) {
	x := endX + 2*a.cw
	if x >= left && x < right && x+a.width(&a.small, m.label) <= right {
		a.labelAt(&a.small, x, a.diagnosticBaseline(y), m.label, a.viewInk(m.color))
	}
}
