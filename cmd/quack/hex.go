package main

import (
	"bytes"
	"encoding/hex"
	"errors"
	"math/bits"
	"strings"
)

const hexRowSize = 16
const hexDigits = "0123456789ABCDEF"

func (a *app) hexHeaderHeight() int { return a.lh + 8 }

func (a *app) hexOpenBox() box {
	if a.remote != nil {
		return box{x: a.codeRight()}
	}
	width := 64
	return box{a.codeRight() - width, a.editorTop(), width, a.hexHeaderHeight()}
}

// Keep the two views of each byte aligned even in narrow panes. Only
// the number of bytes per row changes, never the underlying byte offset.
type hexGrid struct {
	cols, digits, cw   int
	offset, hex, ascii int
}

func (a *app) hexGrid() hexGrid {
	g := hexGrid{cols: hexRowSize, digits: max(8, (bits.Len(uint(a.doc().root.len()-1))+3)/4), cw: a.cw}
	g.offset = a.editorLeft() + 16
	g.hex = g.offset + (g.digits+2)*g.cw
	for {
		g.ascii = g.hex + (3*g.cols+1+(g.cols-1)/8)*g.cw
		if g.ascii+g.cols*g.cw+10 <= a.codeRight() {
			break
		}
		if g.cols > 4 {
			g.cols /= 2
		} else if g.digits > 0 {
			// Keep a row selection gutter when the offsets no longer fit.
			g.digits, g.hex = 0, g.offset+2*g.cw
		} else if g.cols > 1 {
			g.cols /= 2
		} else {
			break
		}
	}
	return g
}

func (g hexGrid) hexX(i int) int { return g.hex + (3*i+i/8)*g.cw }

func (g hexGrid) column(x int) int {
	if x >= g.ascii-g.cw {
		return clamp((x-g.ascii)/g.cw, 0, g.cols-1)
	}
	for i := 1; i < g.cols; i++ {
		if x < (g.hexX(i-1)+2*g.cw+g.hexX(i))/2 {
			return i - 1
		}
	}
	return g.cols - 1
}

func (p *palette) hexASCII(b byte, focused bool) (rune, ink) {
	if b >= ' ' && b <= '~' {
		if focused {
			return rune(b), p.bg
		}
		return rune(b), p.teal
	}
	// A placeholder should never look like the literal byte 0x2E.
	if focused {
		return '.', p.bg.opacity(130)
	}
	return '.', p.muted.opacity(155)
}

// A cursor range is half open. The focused byte is inclusive, including
// when dragging rightward across the last byte in a row.
func (d *document) hexOffset() int {
	c := d.main()
	if c.Head > c.Anchor {
		return c.Head - 1
	}
	return min(c.Head, d.root.len()-1)
}

func (d *document) hexAnchor() int {
	c := d.main()
	if c.Anchor > c.Head {
		return c.Anchor - 1
	}
	return min(c.Anchor, d.root.len()-1)
}

func (d *document) selectBytes(anchor, at int) {
	if at < anchor {
		d.set(cursor{anchor + 1, at})
	} else {
		d.set(cursor{anchor, at + 1})
	}
}

// Include just enough bytes on either side of the viewport to see a
// crossing match. Search the real bytes, never the displayed dots.
func (d *document) hexMatches(start, end int, query string) []bool {
	if query == "" || start >= end || len(query) > 4096 {
		return nil
	}
	matches := make([]bool, end-start)
	left := max(0, start-len(query)+1)
	data := d.root.read(left, end+len(query)-1)
	for {
		i := bytes.Index(data, []byte(query))
		if i < 0 {
			return matches
		}
		at := left + i
		for j := max(at, start); j < min(end, at+len(query)); j++ {
			matches[j-start] = true
		}
		left = at + len(query)
		data = data[i+len(query):]
	}
}

func (a *app) hexView(d *document) {
	topBar := a.editorTop()
	s := a.editorList()
	s.bound()
	g := a.hexGrid()
	c, at := d.main(), d.hexOffset()
	base := a.codeBaseline(a.Font)
	a.clip = box{a.editorLeft(), topBar, a.editorEdge() - a.editorLeft(), s.height + s.inset}
	a.fill(a.editorLeft(), topBar, a.editorEdge()-a.editorLeft(), s.inset, a.pane)
	a.bottomLine(a.editorLeft(), s.top(), a.editorEdge()-a.editorLeft(), a.border)
	a.clip.w = a.codeRight() - a.clip.x
	baseline := topBar + s.inset/2 + 4
	if g.digits != 0 {
		a.label(&a.caption, g.offset, baseline, "OFFSET", a.dim)
	}
	open := a.hexOpenBox()
	// In a narrow pane, keep the full byte grid even if its label won't fit.
	if g.ascii+a.width(&a.caption, "ASCII") <= open.x {
		color := a.dim
		if d.asciiColumn {
			color = a.blue
		}
		a.label(&a.caption, g.ascii, baseline, "ASCII", color)
	}
	if open.w > 0 {
		width := a.width(&a.small, "Open")
		x := open.x + (open.w-width-16)/2
		a.note(x, baseline, "Open", a.blue)
		a.icon(iconExternal, x+width+11, topBar+s.inset/2, a.blue)
		if a.drag == "" && open.has(a.mx, a.my) && !a.editorSeparatorAt(a.mx, a.my) {
			a.fill(x, baseline+3, width+18, 1, a.blue)
		}
	}
	for i := 0; i < g.cols; i++ {
		color := a.muted
		if i == at%g.cols {
			color = a.blue
		}
		a.hexByte(byte(i), g.hexX(i), topBar+4+base, color)
	}
	a.clip.y, a.clip.h = s.top(), s.height
	a.shiftY = s.shift(a.scale)
	origin := s.origin()
	first := s.index(s.top() - 1)
	last := min(s.count, s.index(s.top()+s.height)+1)
	var matches []bool
	if a.findOpen() {
		matches = d.hexMatches(first*g.cols, last*g.cols, a.findQuery())
	}
	for row := first; row < last; row++ {
		y := origin + row*a.lh
		start := row * g.cols
		b := d.root.read(start, start+g.cols)
		original := b
		if d.root != d.saved {
			original = d.saved.read(start, start+g.cols)
		}
		if d.src.err() != nil {
			a.current().problem = a.reloadHint()
			break
		}
		offsetColor := a.muted
		if at/g.cols == row {
			offsetColor = a.blue
			if a.prefs.HighlightLine {
				a.fill(a.editorLeft(), y, a.editorEdge()-a.editorLeft(), a.lh, a.lineBG)
			}
		}
		for i := 0; i < g.digits; i++ {
			shift := 4 * (g.digits - 1 - i)
			a.char(&a.code, rune(hexDigits[(start>>shift)&15]), g.offset+i*a.cw, y+base, offsetColor)
		}
		for i, v := range b {
			x, ascii := g.hexX(i), g.ascii+i*a.cw
			hexColor := a.fg
			if original[i] != v {
				hexColor = a.gold
			} else if v == 0 {
				hexColor = a.dim
			}
			j := start + i
			ch, asciiColor := a.hexASCII(v, j == at)
			var bg ink
			filled := true
			switch {
			case j == at:
				bg, hexColor = a.blue, a.bg
			case j >= c.lo() && j < c.hi():
				bg = a.selection
			case matches != nil && matches[j-first*g.cols]:
				bg = a.match
			default:
				filled = false
			}
			if filled {
				a.fill(x-1, y, 2*a.cw+2, a.lh, bg)
				a.fill(ascii, y, a.cw, a.lh, bg)
			}
			if j == at && a.hexHigh != 0 {
				a.char(&a.code, rune(a.hexHigh), x, y+base, hexColor)
			} else {
				a.hexByte(v, x, y+base, hexColor)
			}
			a.char(&a.code, ch, ascii, y+base, asciiColor)
			if j == at && a.focus == "code" && a.caretFocused() {
				caret := x
				if d.asciiColumn {
					caret = ascii
				} else if a.hexHigh != 0 {
					caret += a.cw
				}
				a.fill(caret, y+a.lh-3, a.cw, 2, a.bg)
			}
		}
	}
	a.shiftY = scrollShift{}
	a.leftLine(g.ascii-g.cw, s.top(), s.height, a.border)
	a.finishEditor(s)
}

func (a *app) hexByte(b byte, x, y int, color ink) {
	a.char(&a.code, rune(hexDigits[b>>4]), x, y, color)
	a.char(&a.code, rune(hexDigits[b&15]), x+a.cw, y, color)
}

func (a *app) navigateHex(e event) {
	d := a.doc()
	s := a.editorList()
	n, at := d.hexCols, d.hexOffset()
	last := d.root.len() - 1
	page := e.pageDirection() * s.pageStep()
	switch e.key {
	case "Left":
		at--
		if d.main() == point(d.root.len()) {
			at = last
		}
	case "Right":
		at++
	case "Home":
		at -= at % n
		if e.ctrl {
			at = 0
		}
	case "End":
		at += n - 1 - at%n
		if e.ctrl {
			at = last
		}
	case "Up", "Down", "PageUp", "PageDown":
		row := at / n
		if page != 0 {
			row += page
		} else if e.key == "Up" {
			row--
		} else {
			row++
		}
		at = clamp(row, 0, s.count-1)*n + at%n
	}
	at = clamp(at, 0, last)
	if e.shift {
		d.selectBytes(d.hexAnchor(), at)
	} else {
		d.set(point(at))
	}
	a.reveal()
}

func (d *document) hexSelection() (string, error) {
	c := d.main()
	lo, hi := c.lo(), c.hi()
	if c.empty() {
		lo = d.hexOffset()
		hi = lo + 1
	}
	// Avoid expanding an accidental Select All on a multi-gigabyte file.
	if hi-lo > 8<<20 {
		return "", errors.New("Select up to 8 MiB to copy")
	}
	data := d.root.read(lo, hi)
	if d.asciiColumn {
		var out strings.Builder
		out.Grow(len(data))
		for _, b := range data {
			if b < ' ' || b > '~' {
				b = '.'
			}
			out.WriteByte(b)
		}
		return out.String(), d.src.err()
	}
	return hexText(data), d.src.err()
}

func hexText(data []byte) string {
	var out strings.Builder
	out.Grow(3 * len(data))
	for i, v := range data {
		if i > 0 {
			out.WriteByte(' ')
		}
		out.WriteByte(hexDigits[v>>4])
		out.WriteByte(hexDigits[v&15])
	}
	return out.String()
}

// Commit a whole byte at once. A pending high digit is visual only, so a
// click, Escape or Save cannot leave a half-entered byte in the file.
func (a *app) typeBytes(text string) {
	d := a.doc()
	if text == "" {
		return
	}
	if d.asciiColumn {
		if !printableASCII(text) {
			a.message("Enter printable ASCII characters")
			return
		}
		a.overwriteBytes([]byte(text))
		return
	}
	if len(text) == 1 && a.hexHigh == 0 {
		digit := strings.ToUpper(text)[0]
		if strings.IndexByte(hexDigits, digit) < 0 {
			a.message("Enter hex digits 0–9 or A–F")
			return
		}
		if d.main().lo() >= d.root.len() {
			a.message("End of file")
			return
		}
		d.set(point(d.main().lo()))
		a.hexHigh = digit
		a.notice = ""
		a.reveal()
		return
	}
	if a.hexHigh != 0 {
		text = string(a.hexHigh) + text
	}
	if len(text) > 2 {
		text = strings.Join(strings.Fields(text), "")
	}
	data, err := hex.DecodeString(text)
	if err != nil {
		a.message("Enter two hex digits per byte")
		return
	}
	a.hexHigh = 0
	a.overwriteBytes(data)
}

func printableASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < ' ' || s[i] > '~' {
			return false
		}
	}
	return true
}

func (a *app) overwriteBytes(data []byte) bool {
	d := a.doc()
	at := d.main().lo()
	if len(data) == 0 || len(data) > d.root.len()-at {
		a.message("Overwrite would go past the end of the file")
		return false
	}
	end := at + len(data)
	old := d.root.read(at, end)
	if d.src.err() != nil {
		a.message(a.reloadHint())
		return false
	}
	a.notice = ""
	if bytes.Equal(old, data) {
		d.set(point(end))
		a.reveal()
		return true
	}
	d.apply([]change{{at, end, string(data)}}, false)
	a.editDone()
	return true
}
