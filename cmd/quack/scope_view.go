package main

import (
	"bytes"
	"path/filepath"
	"strings"
)

// Hit targets describe the last painted frame, including passive splits.
// Lines use source coordinates even when the editor is folded or wrapped.
type scopeHit struct {
	box
	doc         *document
	group       *editorGroup
	version     uint64
	line        int
	path, label string
}

func (a *app) breadcrumbHeight(d *document) int {
	if !a.prefs.Breadcrumbs || a.zen || a.revision != nil || d == nil || d.binary() || a.workBar() {
		return 0
	}
	h := max(24, a.fieldLine()+5)
	if a.editorFloor()-a.editorTop() < h+5*a.lh {
		return 0
	}
	return h
}

func (a *app) scopeTarget(b box, d *document, line int, path, label string) bool {
	a.scopeHits = append(a.scopeHits, scopeHit{b, d, a.paneGroup(), d.version, line, path, label})
	return a.overTool(b) && !a.editorSeparatorAt(a.mx, a.my)
}

func (a *app) scopeAt(x, y int) *scopeHit {
	for i := len(a.scopeHits) - 1; i >= 0; i-- {
		h := &a.scopeHits[i]
		if h.has(x, y) && h.doc.version == h.version {
			return h
		}
	}
	return nil
}

func (a *app) scopeMouse(e event, wasX, wasY int) bool {
	if len(a.scopeHits) == 0 || a.drag != "" || a.popupOpen() || a.confirming() || (e.kind != evMouse && e.kind != evDown) {
		return false
	}
	if e.kind == evMouse && a.scopeAt(wasX, wasY) != nil {
		a.paint = true
	}
	h := a.scopeAt(e.x, e.y)
	if h == nil || h.doc != a.doc() || h.group != a.paneGroup() || a.editorSeparatorAt(e.x, e.y) {
		return false
	}
	a.paint = true
	link := h.line >= 0 || h.label != ""
	if e.kind == evMouse {
		a.refreshSymbolLink()
		if a.win != nil {
			cursor := cursorArrow
			if link {
				cursor = cursorHand
			}
			a.win.pointer(cursor)
		}
		return true
	}
	if e.button != 1 || !link {
		return true
	}
	a.blurFind()
	a.dismissHover()
	if h.label != "" && (!a.symbolHeld || h.path == "." || h.path == "" && h.line < 0) {
		a.pickBreadcrumb(*h)
		return true
	}
	if h.path != "" {
		a.LeftSidebarHidden = false
		a.revealEntry(h.path)
		return true
	}
	d := h.doc
	a.keepPreview()
	a.focus = "code"
	pos := d.root.start(h.line)
	b := scopePrefix(d.root, h.line)
	pos += len(b) - len(bytes.TrimLeft(b, " \t"))
	a.goTo(jumpTarget{at: pos}, a.location())
	a.blink.restart()
	return true
}

type pinnedLines struct {
	lines [maxSticky]int
	n     int
	push  int // pixels of the last header that have scrolled behind its parent
}

func (p pinnedLines) height(stride int) int { return p.n*stride - p.push }

func stickyLimit(s scrollList) int { return min(maxSticky, s.pageRows()/4) }

func (a *app) pinned(s scrollList, d *document, origin int) pinnedLines {
	var pins pinnedLines
	if !a.prefs.StickyScroll || a.zen || origin >= s.top() || a.revision != nil || a.changes.open != nil || s.hint != nil || d.src != nil && d.src.ready != nil {
		return pins
	}
	kind, _ := d.languageFor(a.activeName())
	cache := d.scopeData(kind)
	prev := -1
	nextParent := func(row int) int {
		p := cache.parents(d.root, a.sourceLine(row))
		for j := p.n - 1; j >= 0; j-- {
			line := p.parents[j]
			if line > prev && d.folds.visible(line) == line {
				return line
			}
		}
		return -1
	}
	for slot := 0; slot < stickyLimit(s); slot++ {
		y := s.top() + slot*s.stride
		// Look through the last pixel of each pinned row. A header becomes
		// stationary only when its original position crosses that slot.
		row := (y + s.stride - 1 - origin) / s.stride
		if row >= s.count {
			break
		}
		next := nextParent(row)
		if next < 0 || origin+a.viewRow(next)*s.stride >= y {
			// As a block ends, its last line pushes the pinned header away.
			if row > 0 && origin+row*s.stride > y {
				if line := nextParent(row - 1); line >= 0 {
					pins.lines[pins.n] = line
					pins.n++
					pins.push = y - (origin + (row-1)*s.stride)
				}
			}
			break
		}
		pins.lines[pins.n] = next
		pins.n++
		prev = next
	}
	return pins
}

// Use the destination during smooth scrolling, so moving up never leaves
// the caret behind an overlay. Keep the normal reveal path away from the top.
func (a *app) revealCodeRow(s scrollList, row int) {
	a.revealRow(s, row, 1)
	if !a.prefs.StickyScroll || s.stride <= 0 || a.zen || a.revision != nil {
		return
	}
	start := s.rowTop(row) + s.pad
	offset := int(s.destination())
	if offset <= s.pad || start-offset >= maxSticky*s.stride {
		return
	}
	if pins := a.pinned(s, a.doc(), s.top()+s.pad-offset); start-offset < pins.n*s.stride {
		a.scrollTo(s, float64(start-stickyLimit(s)*s.stride))
	}
}

func (a *app) drawScopes(s scrollList, d *document, edge, right int, pins pinnedLines) {
	if a.zen || a.revision != nil || d.binary() {
		return
	}
	if a.prefs.Breadcrumbs && s.inset > 0 && !a.workBar() {
		a.drawBreadcrumbs(d, box{edge, s.header, a.editorEdge() - edge, s.inset})
	}

	if pins.n == 0 {
		return
	}
	kind, _ := d.languageFor(a.activeName())
	x0 := edge + a.documentGutter(d)
	columns := a.horizontal.shift(&d.col, a.cw, a.scale)
	for i, line := range pins.lines[:pins.n] {
		y := s.top() + i*a.lh
		b := box{edge, y, right - edge, a.lh}
		if i == pins.n-1 {
			b.h -= pins.push
			y -= pins.push
		}
		a.clip = b
		bg := a.bg
		if a.scopeTarget(b, d, line, "", "") {
			bg = a.hover
		}
		a.fillBox(b, bg)
		baseline := y + a.codeBaseline(a.Font)
		if a.prefs.LineNumbers {
			a.lineNumberAt(x0, line, baseline, a.muted, false)
		}
		if x0 >= right {
			continue
		}
		a.clip = box{x0 - 2, b.y, right - x0 + 2, b.h}
		a.shiftX = a.codeShift(x0, columns)
		a.codeText(scopePrefix(d.root, line), x0-columns.logical, x0, baseline, d.indent.size(), syntax{kind: kind}, true)
		a.shiftX = scrollShift{}
	}
	a.full()
	bottom := s.top() + pins.height(a.lh)
	a.bottomLine(edge, bottom, right-edge, a.border)
	for i := 0; i < 5; i++ {
		a.fill(edge, bottom+i, right-edge, 1, ink(0).opacity(uint8((5-i)*(5-i)*2)))
	}
}

type crumb struct {
	text, path  string
	line, width int
}

func (a *app) drawBreadcrumbs(d *document, b box) {
	a.clip = b
	a.fillBox(b, a.top)
	a.scopeTarget(b, d, -1, "", "")
	// Include the trailing chevron in each button. Adjacent buttons share
	// an edge so there is no dead space between their hit or hover areas.
	const inset, arrow = 8, 18
	var parts [16]crumb
	n, total := 0, 0
	add := func(label, path string, line int) {
		if label != "" && n < len(parts) {
			w := inset + a.width(&a.small, label) + arrow
			parts[n] = crumb{label, path, line, w}
			total += w
			n++
		}
	}
	add(a.title(), ".", -1)
	name := a.activeName()
	if a.current().Untitled {
		add("Untitled", "", -1)
	} else {
		// Retain the trailing components of deeply nested paths.
		start := 0
		for i, count := len(name)-1, 0; i >= 0; i-- {
			if name[i] == filepath.Separator {
				count++
				if count == 6 {
					start = i + 1
					break
				}
			}
		}
		for {
			end := strings.IndexByte(name[start:], filepath.Separator)
			if end < 0 {
				add(name[start:], name, -1)
				break
			}
			end += start
			label := name[start:end]
			if start == 0 && a.workspace != nil {
				if f := a.workspace.byKey[label]; f != nil {
					label = f.shortName()
				}
			}
			add(label, name[:end], -1)
			start = end + 1
		}
	}
	file := n - 1
	if d.src == nil || d.src.ready == nil {
		kind, _ := d.languageFor(name)
		line := d.root.prefix(d.main().Head).lines
		for _, label := range d.scopeData(kind).symbols(d.root, line) {
			add(label.text, "", label.line)
		}
	}
	// Keep the project picker reachable even in a narrow split. Collapse
	// its name first, then drop the oldest path components as necessary.
	compact := total > b.w
	if compact {
		parts[0].width = min(32, b.w)
	}
	room := b.w - parts[0].width
	first := n - 1
	if first > 0 {
		room -= parts[first].width
		for first > 1 && room >= parts[first-1].width {
			first--
			room -= parts[first].width
		}
	}
	x, mid := b.x, b.y+b.h/2
	for i := 0; i < n; i++ {
		if i > 0 && i < first {
			continue
		}
		p := parts[i]
		hit := box{x, b.y, min(p.width, b.x+b.w-x), b.h}
		if hit.w <= 0 {
			break
		}
		fg := a.dim
		if i == file {
			fg = a.fg
		} else if i > file {
			fg = a.teal
		}
		if a.scopeTarget(hit, d, p.line, p.path, p.text) {
			a.fillBox(hit, a.hover)
			fg = a.fg
		}
		x += hit.w
		if compact && i == 0 {
			a.icon(iconFolder, hit.x+hit.w/2, mid, fg)
			continue
		}
		if hit.w < p.width {
			p.text = a.fitName(&a.small, p.text, hit.w-inset-arrow)
		}
		a.note(hit.x+inset, mid+4, p.text, fg)
		id := iconRight
		if i == n-1 {
			id = iconDown
		}
		a.icon(id, x-arrow/2, mid, a.muted)
	}
	a.bottomLine(b.x, b.y+b.h, b.w, a.border)
	a.full()
}
