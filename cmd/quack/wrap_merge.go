package main

import (
	"path/filepath"
	"strings"
)

// Merge fields use proportional UI glyphs. Break at the same opportunities
// as code, but measure in the same pixels as inputHit and label.
type mergeFragment struct{ lo, hi, pad int }
type mergeText struct {
	value  string
	starts []int
	parts  map[int][]mergeFragment
}

func (m *mergeText) set(value string) {
	m.value = value
	m.starts = append(m.starts[:0], 0)
	for n := 0; n < len(value); {
		i := strings.IndexByte(value[n:], '\n')
		if i < 0 {
			break
		}
		n += i + 1
		m.starts = append(m.starts, n)
	}
	m.parts = make(map[int][]mergeFragment)
}

type mergeWrap struct {
	width, font, tab int
	scale            scale
	code             bool
	panes            [3]mergeText
	sub              int // continuation of c.row, shared between panes
	previous         bool
	goal             int
}
type mergePoint struct{ line, sub int }

func (c *mergeEditor) wrapName() string {
	name := filepath.FromSlash(c.record.Conflict.Name)
	if c.record.Project != "" && c.record.Root != "" && c.record.Project != c.record.Root {
		if rel, err := filepath.Rel(c.record.Project, filepath.Join(c.record.Root, name)); err == nil {
			return rel
		}
	}
	return name
}
func (a *app) mergeLayout(c *mergeEditor) *mergeWrap {
	name := c.wrapName()
	if !a.wrapEnabled(name) {
		c.wrap = nil
		return nil
	}
	w := c.wrap
	tab := 4
	if i, ok := a.Indents[name]; ok {
		tab = i.size()
	}
	if w == nil || w.width != a.w || w.font != a.Font || w.scale != a.scale || w.tab != tab {
		d := c.record.Conflict
		kind, _ := languageByName(name)
		w = &mergeWrap{sub: max(0, d.WrapSub), width: a.w, font: a.Font, tab: tab, scale: a.scale, code: kind != plainCode && kind != markdown, goal: -1}
		w.panes[0].set(string(d.Left.Data))
		w.panes[1].set(string(d.Right.Data))
		w.panes[2].set(c.field.text)
		c.wrap = w
	} else if w.panes[2].value != c.field.text {
		w.panes[2].set(c.field.text)
		w.previous, w.goal = false, -1
	}
	return w
}
func (a *app) mergeParts(w *mergeWrap, side, line int) []mergeFragment {
	m := &w.panes[side]
	if line < 0 || line >= len(m.starts) {
		return nil
	}
	if p := m.parts[line]; p != nil {
		return p
	}
	width := a.w
	if side != 2 {
		width /= 2
	}
	width = max(1, width-26)
	left, end := m.starts[line], len(m.value)
	if line+1 < len(m.starts) {
		end = m.starts[line+1] - 1
		if end > left && m.value[end-1] == '\r' {
			end--
		}
	}
	text := m.value
	indent := 0
	if w.code {
		indent = w.tab * a.width(&a.files, " ")
		for i := left; i < end && indent < width/2 && (text[i] == ' ' || text[i] == '\t'); i++ {
			indent += a.width(&a.files, text[i:i+1])
		}
		indent = min(indent, width/2)
	}
	pad := 0
	var parts []mergeFragment
	for {
		i, x, cut := left, pad*64, left
		seen := false
		for i < end {
			n, px := a.labelUnit(&a.files, text[i:end])
			if x+px > width*64 && i > left {
				if cut > left {
					i = cut
				}
				break
			}
			if text[i] != ' ' && text[i] != '\t' {
				seen = true
			}
			if seen && wrapOpportunity([]byte(text[i:i+n]), w.code) {
				cut = i + n
			}
			i += n
			x += px
		}
		parts = append(parts, mergeFragment{left, i, pad})
		if i == end {
			break
		}
		left, pad = i, indent
	}
	m.parts[line] = parts
	return parts
}

// Only the upper pair shares padding. Result follows the same source
// anchor and uses all available vertical space for its own text.
func (a *app) mergeHeight(w *mergeWrap, side, line int) int {
	if side == 2 {
		return len(a.mergeParts(w, 2, line))
	}
	return max(len(a.mergeParts(w, 0, line)), len(a.mergeParts(w, 1, line)))
}
func (a *app) stepMerge(w *mergeWrap, side int, p mergePoint, delta int) mergePoint {
	last := len(w.panes[2].starts) - 1
	if side != 2 {
		last = max(len(w.panes[0].starts), len(w.panes[1].starts)) - 1
	}
	p.line = min(last, p.line)
	p.sub = min(p.sub, a.mergeHeight(w, side, p.line)-1) + delta
	for p.sub < 0 && p.line > 0 {
		p.line--
		p.sub += a.mergeHeight(w, side, p.line)
	}
	for p.line < last {
		h := a.mergeHeight(w, side, p.line)
		if p.sub < h {
			break
		}
		p.sub -= h
		p.line++
	}
	p.sub = clamp(p.sub, 0, a.mergeHeight(w, side, p.line)-1)
	return p
}
func (a *app) mergeCaret(c *mergeEditor) mergePoint {
	line, _ := mergePosition(&c.field)
	parts := a.mergeParts(c.wrap, 2, line)
	for i, p := range parts {
		if c.field.at < p.hi || c.field.at == p.hi && c.wrap.previous {
			return mergePoint{line, i}
		}
	}
	return mergePoint{line, len(parts) - 1}
}
func (a *app) hitMerge(c *mergeEditor, p mergePoint, x int) {
	part := a.mergeParts(c.wrap, 2, p.line)[p.sub]
	f := &c.field
	f.at = part.lo + a.inputHit(&input{text: f.text[part.lo:part.hi]}, x-part.pad).Head
	c.wrap.previous = f.at == part.hi
}
func (a *app) moveMerge(c *mergeEditor, e event, rows int) {
	w, f := c.wrap, &c.field
	pos := a.mergeCaret(c)
	part := a.mergeParts(w, 2, pos.line)[pos.sub]
	switch e.key {
	case "Home":
		f.at, w.previous, w.goal = part.lo, false, -1
	case "End":
		f.at, w.previous, w.goal = part.hi, true, -1
	default:
		if w.goal < 0 {
			w.goal = part.pad + a.width(&a.files, f.text[part.lo:f.at])
		}
		delta := map[string]int{"Up": -1, "Down": 1, "PageDown": rows, "PageUp": -rows}[e.key]
		a.hitMerge(c, a.stepMerge(w, 2, pos, delta), w.goal)
	}
	if !e.shift {
		f.anchor = f.at
	}
}
func (a *app) revealMerge(c *mergeEditor, rows int) {
	w := a.mergeLayout(c)
	cur := a.mergeCaret(c)
	top := a.stepMerge(w, 2, mergePoint{c.row, w.sub}, 0)
	last := a.stepMerge(w, 2, top, rows-1)
	if cur.line < top.line || cur.line == top.line && cur.sub < top.sub {
		top = cur
	}
	if cur.line > last.line || cur.line == last.line && cur.sub > last.sub {
		top = a.stepMerge(w, 2, cur, 1-rows)
	}
	c.row, w.sub = top.line, top.sub
}
func (a *app) drawMergeRows(c *mergeEditor, side int, b box, height int) {
	w := c.wrap
	value := w.panes[side].value
	pos := a.stepMerge(w, side, mergePoint{c.row, w.sub}, 0)
	h := a.mergeHeight(w, side, pos.line)
	if h == 0 {
		return
	}
	pos.sub = min(h-1, pos.sub)
	var cur mergePoint
	if side == 2 {
		cur = a.mergeCaret(c)
	}
	for y := b.y; y < b.y+b.h; y += height {
		parts := a.mergeParts(w, side, pos.line)
		if pos.sub < len(parts) {
			part := parts[pos.sub]
			x := b.x + 12 + part.pad
			fg := a.fg
			if side == 2 {
				f := &c.field
				start := parts[0].lo
				if strings.HasPrefix(value[start:], "<<<<<<<") || strings.HasPrefix(value[start:], ">>>>>>>") || value[start:parts[len(parts)-1].hi] == "=======" {
					fg = a.red
				}
				lo, hi := max(part.lo, min(f.at, f.anchor)), min(part.hi, max(f.at, f.anchor))
				if lo < hi {
					a.fill(x+a.width(&a.files, value[part.lo:lo]), y, a.width(&a.files, value[lo:hi]), height, a.selection)
				}
				if pos == cur {
					a.fill(x+a.width(&a.files, value[part.lo:f.at]), y, 2, height, a.blue)
				}
			}
			a.label(&a.files, x, y+height/2+a.fileBaseline, value[part.lo:part.hi], fg)
		}
		pos.sub++
		if pos.sub >= h {
			pos.line++
			pos.sub = 0
			h = a.mergeHeight(w, side, pos.line)
			if h == 0 {
				return
			}
		}
	}
}
func (a *app) mergeWrapBox() box { return box{a.w - 39, a.h - 24, 32, 24} }
