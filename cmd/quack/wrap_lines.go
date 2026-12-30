package main

import (
	"bytes"
	"sort"
	"unicode"
	"unicode/utf8"
)

// Breaks are relative to the source line so inserting text on an earlier
// line doesn't change them. Large lines keep one checkpoint per 128 rows
// and reconstruct only the block being displayed.
const wrapStride = 128
const wrapChunk = 64 << 10

type wrapRules struct {
	cols, tab int
	code      bool
}

func (r wrapRules) continuation(b []byte) int {
	if !r.code {
		return 0
	}
	// Even a file made entirely of tabs has to make forward progress.
	cap := r.cols / 2
	n := r.tab
	for _, c := range b {
		if n >= cap {
			return cap
		}
		switch c {
		case ' ':
			n++
		case '\t':
			n += r.tab
		default:
			return n
		}
	}
	return min(n, cap)
}

func asciiOpportunity(c byte, code bool) bool {
	switch c {
	case ' ', '\t', '/':
		return true
	case ',', '(', '.', '[', '{', ';':
		return code
	}
	return false
}

func wrapOpportunity(b []byte, code bool) bool {
	if b[0] < utf8.RuneSelf {
		return asciiOpportunity(b[0], code)
	}
	c, _ := utf8.DecodeRune(b)
	return c != 0xa0 && unicode.IsSpace(c)
}

// Prefer the last break that fits. Whitespace at the start of a line
// belongs to its first word, not to an otherwise empty leading row.
func (r wrapRules) cut(b []byte, indent int) int {
	i, cut, col := 0, 0, indent
	text := false
	for i < len(b) {
		n, w := 1, 1
		c := b[i]
		if c == '\t' {
			w = r.tab
		} else if c >= 128 || i+1 < len(b) && b[i+1] >= 128 {
			n, w, _ = displayUnit(b[i:])
		}
		if col+w > r.cols && i != 0 {
			// Let the space after a full row hang past the edge, instead of
			// pushing the next row out of line with its statement.
			if c == ' ' && n == 1 && text {
				return i + 1
			}
			if cut != 0 {
				return cut
			}
			return i
		}
		if c != ' ' && c != '\t' {
			text = true
		}
		if text && wrapOpportunity(b[i:i+n], r.code) {
			cut = i + n
		}
		i += n
		col += w
	}
	return i
}

// ASCII without tabs has a byte per cell. Look back from the candidate
// edge instead of decoding every character on the way there. An indented
// row still needs cut's leading whitespace rule.
func (r wrapRules) asciiCut(b []byte, indent int) int {
	n := max(1, r.cols-indent)
	if n >= len(b) {
		return len(b)
	}
	if b[0] == ' ' {
		return r.cut(b, indent)
	}
	if b[n] == ' ' {
		return n + 1
	}
	for i := n; i > 0; i-- {
		if asciiOpportunity(b[i-1], r.code) {
			return i
		}
	}
	return n
}

type wrapBreaks struct {
	rules                         wrapRules
	indent, rows, through, length int
	stride                        int
	marks                         []int
	block                         int
	local                         []int
}

func (l *wrapBreaks) complete() bool { return l.through >= l.length }
func (l *wrapBreaks) height() int    { return max(1, l.rows) }
func (l *wrapBreaks) pad(row int) int {
	if row == 0 {
		return 0
	}
	return l.indent
}

// Each chunk ends on a real break. Read ahead by a full row plus a
// display unit so an arbitrary read boundary never becomes a wrap point.
func (l *wrapBreaks) advance(t *tree, left int) {
	if l.complete() {
		return
	}
	stop := min(l.length, l.through+wrapChunk)
	ascii := !t.widths.mayHaveUnicode && t.stats().tabs == 0
	lookahead := (l.rules.cols + 1) * maxEmojiBytes
	if ascii {
		lookahead = l.rules.cols + 1
	}
	end := min(l.length, stop+lookahead)
	b := t.read(left+l.through, left+end)
	if !ascii && l.stride == 1 {
		// An ordinary line can use byte columns even in a mixed file.
		ascii = asciiOnly(b) && bytes.IndexByte(b, '\t') < 0
	}
	for l.through < stop {
		if len(b) == 0 {
			// The start of the line moved down on disk, past what is left.
			l.through = l.length
			break
		}
		if l.rows%l.stride == 0 {
			l.marks = append(l.marks, l.through)
		}
		var n int
		if ascii {
			n = l.rules.asciiCut(b, l.pad(l.rows))
		} else {
			n = l.rules.cut(b, l.pad(l.rows))
		}
		l.through += n
		l.rows++
		b = b[n:]
	}
	l.block = -1
}
func measureWrap(t *tree, left, end int, r wrapRules) *wrapBreaks {
	width := end - left
	if width > 0 && !t.byteColumns(r.tab) {
		width = t.prefix(end).cells(r.tab) - t.prefix(left).cells(r.tab)
	}
	if width <= r.cols {
		return nil
	}
	l := &wrapBreaks{rules: r, length: end - left, stride: 1, block: -1}
	if l.length > wrapChunk {
		l.stride = wrapStride
	}
	if r.code {
		l.indent = r.continuation(t.read(left, min(end, left+r.cols)))
	}
	l.advance(t, left)
	return l
}
func (l *wrapBreaks) at(t *tree, left, row int) int {
	if row <= 0 {
		return left
	}
	if row >= l.rows {
		return left + l.through
	}
	if l.stride == 1 {
		return left + l.marks[row]
	}
	block := row / l.stride
	if block != l.block {
		l.block = block
		off, end := l.marks[block], l.through
		if block+1 < len(l.marks) {
			end = l.marks[block+1]
		}
		b := t.read(left+off, left+end)
		l.local = l.local[:0]
		for len(b) > 0 {
			l.local = append(l.local, off)
			n := l.rules.cut(b, l.pad(block*l.stride+len(l.local)-1))
			off += n
			b = b[n:]
		}
		// The file can change on disk after it was measured. Rows the new
		// bytes no longer fill are empty, at the end of the block.
		for len(l.local) < l.stride {
			l.local = append(l.local, end)
		}
	}
	return left + l.local[row%l.stride]
}

func (l *wrapBreaks) locate(t *tree, left, pos int, previous bool) int {
	if l == nil {
		return 0
	}
	// The same byte is both End of one visual row and Home of the next.
	if previous && pos > left {
		pos--
	}
	block := max(0, sort.Search(len(l.marks), func(i int) bool { return l.marks[i] > pos-left })-1)
	if l.stride == 1 {
		return block
	}
	lo := block * l.stride
	n := min(l.stride, l.rows-lo)
	return lo + max(0, sort.Search(n, func(i int) bool { return l.at(t, left, lo+i) > pos })-1)
}

// The base row is the row after Git alignment, before wrapping. Only
// rows with continuations need entries. Each side can wrap differently.
type wrapBand struct {
	base, visual, height int
	side                 [2]*wrapBreaks
}
type wrapBands []wrapBand

func (w wrapBands) search(base int) int {
	return sort.Search(len(w), func(i int) bool { return w[i].base >= base })
}
func (w wrapBands) view(base int) int {
	i := w.search(base)
	if i == 0 {
		return base
	}
	p := &w[i-1]
	return base + p.visual - p.base + p.height - 1
}
func (w wrapBands) source(row int) (int, int) {
	i := sort.Search(len(w), func(i int) bool { return w[i].visual > row })
	if i == 0 {
		return row, 0
	}
	p := &w[i-1]
	if row >= p.visual+p.height {
		return p.base + row - p.visual - p.height + 1, 0
	}
	sub := row - p.visual
	return p.base, sub
}
func (w wrapBands) get(base int) *wrapBand {
	i := w.search(base)
	if i < len(w) && w[i].base == base {
		return &w[i]
	}
	return nil
}
func (w wrapBands) rebase(i int) {
	first := w.viewAt(i)
	for ; i < len(w); i++ {
		w[i].visual = w[i].base + first
		first += w[i].height - 1
	}
}
func (w wrapBands) viewAt(i int) int {
	if i == 0 {
		return 0
	}
	p := w[i-1]
	return p.visual - p.base + p.height - 1
}
func (w *wrapBands) put(b wrapBand) {
	b.height = 1
	for _, l := range b.side {
		if l != nil {
			b.height = max(b.height, l.height())
		}
	}
	i := w.search(b.base)
	found := i < len(*w) && (*w)[i].base == b.base
	if b.side == [2]*wrapBreaks{} {
		if !found {
			return
		}
		copy((*w)[i:], (*w)[i+1:])
		(*w)[len(*w)-1] = wrapBand{}
		*w = (*w)[:len(*w)-1]
	} else {
		if !found {
			*w = append(*w, wrapBand{})
			copy((*w)[i+1:], (*w)[i:])
		}
		same := found && (*w)[i].height == b.height
		b.visual = b.base + w.viewAt(i)
		(*w)[i] = b
		if same {
			return
		}
	}
	w.rebase(i)
}
