package main

import (
	"bytes"
	"strconv"
	"strings"
	"unicode/utf8"
)

var keywords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields("if else for while do loop return switch case default break continue goto in of as import from export package namespace using use include require let var const type struct interface class extends implements enum new delete void function func fn def async await yield throw throws try catch finally except raise then end local match select range go defer chan map pub public private protected static union operator sizeof template abstract override this self super mut impl where trait mod pass lambda with elif None true false null nil undefined True False not and or is typeof instanceof string bool int int64 uint byte float32 float64 number char double auto") {
		m[w] = true
	}
	return m
}()

func ident(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || c == '$' || c >= 128
}
func digit(c byte) bool { return c >= '0' && c <= '9' }

// Line-local tokens intentionally tolerate incomplete code. Work is bounded
// to the visible columns, even on a minified bundle.
func token(b []byte) (int, ink) {
	c := b[0]
	if c == '#' || c == '/' && len(b) > 1 && (b[1] == '/' || b[1] == '*') {
		return len(b), muted
	}
	if c == '\'' || c == '"' || c == 96 {
		for i := 1; i < len(b); i++ {
			if b[i] == '\\' {
				i++
			} else if b[i] == c {
				return i + 1, green
			}
		}
		return len(b), green
	}
	if ident(c) {
		i := 1
		for i < len(b) && (ident(b[i]) || digit(b[i])) {
			i++
		}
		if keywords[string(b[:i])] {
			return i, purple
		}
		if i < len(b) && b[i] == '(' {
			return i, blue
		}
		if c >= 'A' && c <= 'Z' {
			return i, teal
		}
		return i, fg
	}
	if digit(c) {
		i := 1
		for i < len(b) && (digit(b[i]) || b[i] == '.' || ident(b[i])) {
			i++
		}
		return i, gold
	}
	if bytes.IndexByte([]byte("+-*/%!=&|:<>?"), c) >= 0 {
		return 1, teal
	}
	return 1, dim
}
func (a *app) codeView() {
	d := a.doc()
	if d == nil {
		x, y := a.Width+(a.w-a.Width)/2, a.h/2
		if t := a.current(); t != nil {
			a.text(a.Width+20, bar+40, t.problem, red)
			return
		}
		a.text(x-44, y-54, "QuickCode", fg)
		for i, s := range []string{"Open file", "Search project", "Find in file"} {
			a.text(x-106, y+i*30, s, dim)
			a.text(x+24, y+i*30, []string{"Ctrl P", "Ctrl Shift F", "Ctrl F"}[i], muted)
		}
		return
	}
	t := d.root
	x0 := a.codeX()
	rows := a.visibleRows()
	cols := a.columns() + 2
	topLine := d.row
	if d.src.ready == nil {
		d.row = clamp(d.row, 0, max(0, t.lines()-1))
		topLine = d.row
	}
	a.clip = box{a.Width + 1, bar, a.w - a.Width - scrollW - 1, a.h - bar}
	q := a.search.text
	if a.quick {
		q = ""
	}
	if a.dialog == "find" || a.dialog == "replace" {
		q = a.field.text
	}
	act := t.prefix(d.main().Head).lines
	for i := 0; i <= rows; i++ {
		line := i + topLine
		if line >= t.lines() {
			break
		}
		y := bar + 6 + i*a.lh
		baseline := y + (a.lh+a.Font)/2 - 2
		num := muted
		if line == act {
			num = fg
			a.fill(a.Width+1, y, a.w-a.Width, a.lh, current)
		}
		str := strconv.Itoa(line + 1)
		if line == t.lines()-1 && d.src.ready != nil {
			str = "…"
		}
		xx := x0 - 18 - len(str)*a.cw
		for _, c := range str {
			a.char(&a.code, c, xx, baseline, num)
			xx += a.cw
		}
		left := t.start(line)
		end := t.end(line)
		startCol := t.prefix(left).cols
		a.clip = box{x0 - 2, bar, a.w - x0 - scrollW + 2, a.h - bar}
		for _, c := range d.carets {
			if c.empty() || c.hi() <= left || c.lo() > end {
				continue
			}
			l, r := 0, cols+d.col
			if c.lo() > left {
				l = t.prefix(c.lo()).cols - startCol
			}
			if c.hi() <= end {
				r = t.prefix(c.hi()).cols - startCol
			}
			a.fill(x0+(l-d.col)*a.cw, y, (r-l)*a.cw, a.lh, selection)
		}
		from := left
		if d.col > 24 {
			from = t.offset(line, d.col-24)
		}
		b := t.read(from, min(end, from+4*(cols+32)))
		x := x0 + (t.prefix(from).cols-startCol-d.col)*a.cw
		if len(q) > 0 {
			j := 0
			for j < len(b) {
				k := bytes.Index(b[j:], []byte(q))
				if k == -1 {
					break
				}
				k += j
				first := x + measure(b[:k]).cols*a.cw
				a.fill(first, y, measure([]byte(q)).cols*a.cw, a.lh, 0x684d29)
				j = k + len(q)
			}
		}
		for len(b) > 0 && x < a.w {
			n, color := token(b)
			for tok := b[:n]; len(tok) > 0 && x < a.w; {
				r, l := utf8.DecodeRune(tok)
				tok = tok[l:]
				if r == '\t' {
					x += 4 * a.cw
					continue
				}
				if r > 32 && x >= x0-a.cw {
					a.char(&a.code, r, x, baseline, color)
				}
				x += a.cw
			}
			b = b[n:]
		}
		if a.focus == "code" && a.focused {
			for _, c := range d.carets {
				if c.Head >= left && c.Head <= end {
					a.fill(x0+(t.prefix(c.Head).cols-startCol-d.col)*a.cw, y+2, 2, a.lh-4, blue)
				}
			}
		}
		a.clip = box{a.Width + 1, bar, a.w - a.Width - scrollW - 1, a.h - bar}
	}
	a.full()
	if t.lines() > rows {
		h := a.h - bar
		thumb := max(20, h*rows/t.lines())
		y := bar + (h-thumb)*min(d.row, t.lines()-rows)/(t.lines()-rows)
		col := border
		if a.mx >= a.w-scrollW || a.drag == "scroll" {
			col = muted
		}
		a.fill(a.w-9, y, 7, thumb, col)
	}
}
