package main

import (
	"math"
	"time"
	"unicode/utf8"
)

func (a *app) sideRows() int   { return max(1, (a.h-bar-6)/entryH) }
func (a *app) rowAt(y int) int { return max(0, (y-bar-5)/entryH) }
func (a *app) at(x, y int) int {
	d := a.doc()
	line := clamp(d.row+(y-bar-6)/a.lh, 0, d.root.lines()-1)
	col := max(0, d.col+int(math.Floor(float64(x-a.codeX())/float64(a.cw)+0.5)))
	return d.root.offset(line, col)
}
func (a *app) scroll(e event) {
	dx, dy := e.dx*4, -e.dy*3
	if e.shift && dx == 0 {
		dx = dy
		dy = 0
	}
	a.scrollDX += dx
	a.scrollDY += dy
	x, y := int(a.scrollDX), int(a.scrollDY)
	a.scrollDX -= float64(x)
	a.scrollDY -= float64(y)
	if e.x < a.Width {
		if a.searchMode() {
			a.resultRow = clamp(a.resultRow+y, 0, max(0, len(a.results)-a.sideRows()))
		} else {
			a.TreeRow = clamp(a.TreeRow+y, 0, max(0, len(a.entries)-a.sideRows()))
		}
	} else if d := a.doc(); d != nil {
		d.row = clamp(d.row+y, 0, max(0, d.root.lines()-a.visibleRows()+1))
		if x != 0 {
			limit := 0
			for i := d.row; i < min(d.root.lines(), d.row+a.visibleRows()); i++ {
				lineWidth := d.root.prefix(d.root.end(i)).cols - d.root.prefix(d.root.start(i)).cols
				limit = max(limit, lineWidth-a.columns()+3)
			}
			d.col = clamp(d.col+x, 0, limit)
		}
	}
	a.paint = true
}
func (a *app) inputPos(f *input, x int) {
	pos := 0
	x += f.scroll
	for _, c := range f.text {
		w := a.glyph(&a.ui, c).advance
		if x < w/2 {
			break
		}
		x -= w
		pos += utf8.RuneLen(c)
	}
	f.at = pos
}
func (a *app) mouse(e event) {
	x, y := e.x, e.y
	a.mx = x
	a.my = y
	if e.kind == evWheel {
		a.scroll(e)
		return
	}
	if e.kind == evUp {
		a.drag = ""
		return
	}
	d := a.doc()
	if e.kind == evMouse {
		icon := 0
		switch {
		case a.drag == "split" || abs(x-a.Width) < 4:
			icon = 3
		case y < bar && x < a.Width-32 || y >= bar && x >= a.Width && x < a.w-scrollW:
			icon = 1
		case x < a.Width || y < bar:
			icon = 2
		}
		a.win.pointer(icon)
		switch a.drag {
		case "split":
			a.Width = clamp(x, 150, a.w-280)
		case "select":
			if d != nil {
				if y < bar {
					d.row = max(0, d.row-1)
				} else if y > a.h-a.lh {
					d.row = min(d.root.lines()-1, d.row+1)
				}
				d.carets[len(d.carets)-1].Head = a.at(x, y)
			}
		case "scroll":
			a.dragScrollbar(y)
		case "search":
			a.inputPos(&a.search, x-36)
		case "":
			if x > a.Width && y > bar {
				return
			}
		}
		a.paint = true
		return
	}
	if e.kind != evDown {
		return
	}
	a.paint = true
	if a.dialog != "" {
		if a.dialog == "close" || a.dialog == "conflict" {
			return
		}
		r := a.dialogBox()
		if r.has(x, y) {
			if a.dialog == "replace" && y > r.y+40 {
				a.focus = "replacement"
			} else {
				a.focus = "dialog"
			}
			f := a.form()
			a.inputPos(f, x-r.x-100)
			f.anchor = f.at
			if e.clicks >= 2 {
				f.set(f.text)
			}
			return
		}
		a.dialog = ""
		a.focus = "code"
	}
	if abs(x-a.Width) < 4 {
		a.drag = "split"
		return
	}
	if x < a.Width {
		if y < bar {
			if x >= a.Width-32 && a.searchMode() {
				a.clearSearch()
				return
			}
			a.focus = "search"
			a.inputPos(&a.search, x-36)
			if !e.shift {
				a.search.anchor = a.search.at
			}
			if e.clicks >= 2 {
				a.search.set(a.search.text)
			}
			a.drag = "search"
			return
		}
		i := a.rowAt(y)
		if a.searchMode() {
			a.jump(i + a.resultRow)
			return
		}
		i += a.TreeRow
		if i >= len(a.entries) {
			return
		}
		if e.button == 3 {
			a.treeSelect = i
			a.rename(a.entries[i].name)
			return
		}
		a.openEntry(i)
		return
	}
	if y < bar {
		for _, area := range a.tabs {
			if area.has(x, y) {
				if e.button == 2 || x >= area.x+area.w-26 {
					a.removeTab(area.idx, false)
				} else {
					a.activate(area.idx)
				}
				return
			}
		}
		if a.buttons() && x >= a.w-146 {
			a.saveFiles(x >= a.w-82)
		}
		return
	}
	if d == nil {
		return
	}
	a.focus = "code"
	if x >= a.w-scrollW {
		a.drag = "scroll"
		a.dragScrollbar(y)
		return
	}
	pos := a.at(x, y)
	if e.clicks >= 3 || x < a.codeX()-8 {
		line := d.root.prefix(pos).lines
		d.set(cursor{d.root.start(line), d.root.start(line + 1)})
	} else if e.clicks == 2 {
		d.set(d.root.wordAt(pos))
	} else if e.alt {
		d.lastType = time.Time{}
		for i, c := range d.carets {
			if c.Head == pos {
				if len(d.carets) > 1 {
					d.carets = append(d.carets[:i], d.carets[i+1:]...)
				}
				return
			}
		}
		d.carets = append(d.carets, point(pos))
	} else if e.shift {
		d.carets[len(d.carets)-1].Head = pos
	} else {
		d.set(point(pos))
	}
	if e.clicks == 1 {
		a.drag = "select"
	}
}
func (a *app) dragScrollbar(y int) {
	d := a.doc()
	if d == nil {
		return
	}
	last := max(0, d.root.lines()-a.visibleRows()+1)
	d.row = clamp((y-bar-10)*last/max(1, a.h-bar-20), 0, last)
}
func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
