package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/bits"
	"math/rand"
	"os"
	"sort"
	"sync"
	"unicode/utf8"
)

// Keep tab counts separate from character counts. Switching a document's
// tab width then needs no changes to its pieces, history or background index.
const utf8BOM = "\ufeff"
const pageSize = 32768
const initialPages = 8
const maxTabSize = 8

type textWidth struct{ chars, tabs, wide int }

func (w textWidth) cells(size int) int { return w.chars + w.wide + (size-1)*w.tabs }
func (w textWidth) plus(v textWidth) textWidth {
	return textWidth{w.chars + v.chars, w.tabs + v.tabs, w.wide + v.wide}
}
func (w textWidth) minus(v textWidth) textWidth {
	return textWidth{w.chars - v.chars, w.tabs - v.tabs, w.wide - v.wide}
}

type counts struct {
	lines int
	textWidth
}

func (a counts) plus(b counts) counts {
	return counts{a.lines + b.lines, a.textWidth.plus(b.textWidth)}
}
func (a counts) minus(b counts) counts {
	return counts{a.lines - b.lines, a.textWidth.minus(b.textWidth)}
}

// The longest line can differ for every tab width. Only the first and
// last lines can change when two ranges meet, including across a CRLF.
type lineWidths struct {
	first, tail                 textWidth
	complete                    [maxTabSize]int
	multiline, startsLF, endsCR bool
}

func (a lineWidths) join(b lineWidths) lineWidths {
	if !a.multiline && a.tail.chars == 0 {
		return b
	}
	if !b.multiline && b.tail.chars == 0 {
		return a
	}
	if b.multiline {
		joined := a.tail.plus(b.first)
		if a.endsCR && b.startsLF {
			joined.chars--
		}
		if !a.multiline {
			a.first = joined
		}
		for i := range a.complete {
			a.complete[i] = max(a.complete[i], b.complete[i], joined.cells(i+1))
		}
		a.multiline = true
		a.tail = b.tail
	} else {
		a.tail = a.tail.plus(b.tail)
	}
	a.endsCR = b.endsCR
	return a
}

func summarizeRange(b []byte, cols columnIndex, startByte int) (counts, lineWidths) {
	if len(b) >= 256 && len(cols) == 0 && asciiOnly(b) && bytes.IndexByte(b, '\t') < 0 {
		return plainSummary(b, nil, 0, 0)
	}
	return summarizePage(b, cols, startByte, nil, 0, 0)
}

// Most source pages need only newline positions. Check 32 bytes at once
// before measuring tabs and Unicode clusters.
func asciiOnly(b []byte) bool {
	for len(b) >= 32 {
		v := binary.LittleEndian.Uint64(b) | binary.LittleEndian.Uint64(b[8:]) |
			binary.LittleEndian.Uint64(b[16:]) | binary.LittleEndian.Uint64(b[24:])
		if v&0x8080808080808080 != 0 {
			return false
		}
		b = b[32:]
	}
	for _, c := range b {
		if c >= 128 {
			return false
		}
	}
	return true
}

func plainSummary(b []byte, samples *lineSamples, offset, firstLine int) (counts, lineWidths) {
	c := counts{textWidth: textWidth{chars: len(b)}}
	w := lineWidths{startsLF: b[0] == '\n', endsCR: b[len(b)-1] == '\r'}
	start, longest := 0, 0
	for {
		n := bytes.IndexByte(b[start:], '\n')
		if n < 0 {
			break
		}
		start += n + 1
		if n > 0 && b[start-2] == '\r' {
			n--
		}
		if c.lines == 0 {
			w.first.chars = n
		}
		longest = max(longest, n)
		c.lines++
		if samples != nil && firstLine+c.lines == len(samples.starts)*samples.step {
			samples.add(offset + start)
		}
	}
	if start > 0 {
		w.multiline = true
		for i := range w.complete {
			w.complete[i] = longest
		}
		if samples != nil {
			samples.last = offset + start
		}
	}
	w.tail.chars = len(b) - start
	return c, w
}

func summarizePage(b []byte, cols columnIndex, startByte int, samples *lineSamples, offset, firstLine int) (counts, lineWidths) {
	var c counts
	var w lineWidths
	if len(b) == 0 {
		return c, w
	}
	w.startsLF, w.endsCR = b[0] == '\n', b[len(b)-1] == '\r'
	prior := cols.before(startByte)
	start, extra, tabs, plain := 0, 0, 0, 0
	for base := 0; base < len(b); base += 8 {
		// Ordinary ASCII takes one cell per byte. Inspect only candidates
		// for non-ASCII (high bit set) or bytes below 16 (tab and LF).
		// A borrow can flag extra candidates, so check the actual byte.
		const high = uint64(0x8080808080808080)
		var mask uint64
		if left := len(b) - base; left >= 8 {
			v := binary.LittleEndian.Uint64(b[base:])
			mask = (v | (v - 0x1010101010101010)) & high
		} else {
			mask = high >> (8 * (8 - left))
		}
		for ; mask != 0; mask &= mask - 1 {
			i := base + bits.TrailingZeros64(mask)/8
			switch {
			case b[i] == '\n':
				width := textWidth{chars: i - start + extra, tabs: tabs}
				if len(cols) > 0 {
					current := cols.before(startByte + i)
					width = width.plus(current.minus(prior))
					c.wide += width.wide
					prior = current
				}
				c.chars += width.chars + 1
				c.lines++
				if samples != nil && firstLine+c.lines == len(samples.starts)*samples.step {
					samples.add(offset + i + 1)
				}
				if i > 0 && b[i-1] == '\r' {
					width.chars--
				}
				if !w.multiline {
					w.first, w.multiline = width, true
				}
				if tabs == 0 {
					plain = max(plain, width.chars+width.wide)
				} else {
					for j := range w.complete {
						w.complete[j] = max(w.complete[j], width.cells(j+1))
					}
				}
				start, extra, tabs = i+1, 0, 0
			case b[i] == '\t':
				tabs++
				c.tabs++
			case b[i]&192 == 128:
				extra--
			}
		}
	}
	if samples != nil && start > 0 {
		samples.last = offset + start
	}
	for i := range w.complete {
		w.complete[i] = max(w.complete[i], plain)
	}
	w.tail = textWidth{chars: len(b) - start + extra, tabs: tabs}.plus(cols.before(startByte + len(b)).minus(prior))
	c.wide += w.tail.wide
	c.chars += w.tail.chars
	return c, w
}
func measure(b []byte) counts {
	var total counts
	carry := 0
	for len(b) > 0 {
		n := min(pageSize, len(b))
		cols, next := indexColumns(b[:min(len(b), n+maxEmojiBytes)], n, carry)
		c, _ := summarizeRange(b[:n], cols, 0)
		total = total.plus(c)
		b, carry = b[n:], next
	}
	return total
}

type page struct {
	b                             []byte
	newlines, tabs, continuations []uint16
}

func makePage(b []byte) *page {
	p := &page{b: b}
	if len(b) >= 256 && asciiOnly(b) && bytes.IndexByte(b, '\t') < 0 {
		p.newlines = make([]uint16, 0, bytes.Count(b, []byte{'\n'}))
		for pos := 0; pos < len(b); {
			n := bytes.IndexByte(b[pos:], '\n')
			if n < 0 {
				break
			}
			pos += n + 1
			p.newlines = append(p.newlines, uint16(pos-1))
		}
		return p
	}
	for i, c := range b {
		switch {
		case c == 10:
			p.newlines = append(p.newlines, uint16(i))
		case c == 9:
			p.tabs = append(p.tabs, uint16(i))
		case c&192 == 128:
			p.continuations = append(p.continuations, uint16(i))
		}
	}
	return p
}
func before(a []uint16, end int) int {
	return sort.Search(len(a), func(i int) bool { return int(a[i]) >= end })
}
func (p *page) prefix(n int) counts {
	return counts{before(p.newlines, n), textWidth{n - before(p.continuations, n), before(p.tabs, n), 0}}
}

type pageIndex struct {
	samples *lineSamples
	columns map[int]columnIndex
	carry   int
	sums    []counts
	widths  []lineWidths // range tree with one leaf per page
}
type indexResult struct {
	pageIndex
	err error
}
type source struct {
	pageIndex    // installed on the UI thread, never read by search workers
	file         *diskReader
	memory       []byte
	size         int
	skip         int // leading UTF-8 signature, outside editable byte offsets
	binary       bool
	hint         languageHint
	ready        chan indexResult
	indexStarted bool
	mu           sync.Mutex
	cache        *pageCache
	readErr      error
}

// Small edits reside in memory and never need a page cache.
type pageCache struct {
	pages [16]*page
	nums  [16]int
}

func inserted(b []byte) *source {
	s := &source{memory: b, size: len(b)}
	if len(b) > pageSize || !asciiOnly(b) {
		s.pageIndex, _ = s.index((len(b) + pageSize - 1) / pageSize)
	}
	return s
}
func openSource(path string, forceBinary bool) (*source, os.FileInfo, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, nil, errors.New("only regular files can be opened")
	}
	f, err := openShared(path)
	if err != nil {
		return nil, nil, err
	}
	st, err = f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	s := &source{file: &diskReader{File: f}, size: int(st.Size())}
	// Detect binary data before allocating a text index. A hex view can
	// address even the last row directly from the file size.
	sample := make([]byte, min(s.size, 8192))
	if _, err := f.ReadAt(sample, 0); err != nil {
		f.Close()
		return nil, nil, err
	}
	if forceBinary && s.size > 0 || binarySample(sample, len(sample) < s.size) {
		s.binary = true
		return s, st, nil
	}
	s.skip = bomSize(sample)
	s.size -= s.skip
	s.hint = sniffLanguage(sample[s.skip:])
	pages := (s.size + pageSize - 1) / pageSize
	s.pageIndex, err = s.index(min(pages, initialPages))
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	if pages > initialPages {
		s.ready = make(chan indexResult, 1)
	}
	return s, st, nil
}

// Defer the full index allocation until the first frame is presented.
// Background tabs and commands that need the whole index can also start
// it directly. Only the UI thread starts a worker or installs its result.
func (s *source) indexResults() <-chan indexResult {
	ch := s.ready
	if ch != nil && !s.indexStarted {
		s.indexStarted = true
		go func() {
			idx, err := s.index((s.size + pageSize - 1) / pageSize)
			ch <- indexResult{idx, err}
		}()
	}
	return ch
}

func bomSize(sample []byte) int {
	if bytes.HasPrefix(sample, []byte(utf8BOM)) {
		return len(utf8BOM)
	}
	return 0
}

func (s *source) readAt(b []byte, at int) (int, error) {
	return s.file.ReadAt(b, int64(at+s.skip))
}

func binarySample(b []byte, more bool) bool {
	for len(b) > 0 {
		c := b[0]
		if c == 0x7f || c < 0x20 && (c < '\t' || c > '\r') && c != '\x1b' {
			return true
		}
		if c < utf8.RuneSelf {
			b = b[1:]
			continue
		}
		// The sample may end partway through a valid character.
		if more && len(b) < utf8.UTFMax && !utf8.FullRune(b) {
			return false
		}
		_, n := utf8.DecodeRune(b)
		if n == 1 {
			return true
		}
		b = b[n:]
	}
	return false
}

func (s *source) index(n int) (pageIndex, error) {
	idx := pageIndex{sums: make([]counts, n+1), widths: make([]lineWidths, 2*n), carry: s.carry, columns: maps.Clone(s.columns)}
	// Continue the initial index in the background without rereading it.
	done := len(s.widths) / 2
	if s.file != nil && s.size > initialPages*pageSize {
		idx.samples = &lineSamples{starts: make([]int, 1, 2*mapRows), step: 1}
		if s.samples != nil {
			// The UI still owns the initial index during the background pass.
			idx.samples.starts = append(idx.samples.starts[:0], s.samples.starts...)
			idx.samples.step, idx.samples.last = s.samples.step, s.samples.last
		}
	}
	copy(idx.sums, s.sums)
	copy(idx.widths[n:], s.widths[done:])
	const chunk = 8*pageSize + maxEmojiBytes
	var buf []byte
	if s.file != nil {
		buf = make([]byte, min(chunk, s.size))
	}
	for i := done; i < n; {
		start := i * pageSize
		var b []byte
		length := min(chunk, s.size-start)
		if s.file == nil {
			b = s.memory[start : start+length]
		} else {
			b = buf[:length]
			if _, err := s.readAt(b, start); err != nil {
				return pageIndex{}, err
			}
		}
		for stop := min(n, i+8); i < stop; {
			l := min(len(b), pageSize)
			var c counts
			var w lineWidths
			if idx.carry == 0 && asciiOnly(b[:min(len(b), l+maxEmojiBytes)]) && bytes.IndexByte(b[:l], '\t') < 0 {
				c, w = plainSummary(b[:l], idx.samples, i*pageSize, idx.sums[i].lines)
			} else {
				cols, carry := indexColumns(b[:min(len(b), l+maxEmojiBytes)], l, idx.carry)
				idx.carry = carry
				if len(cols) > 0 {
					if idx.columns == nil {
						idx.columns = make(map[int]columnIndex)
					}
					idx.columns[i] = cols
				}
				c, w = summarizePage(b[:l], cols, 0, idx.samples, i*pageSize, idx.sums[i].lines)
			}
			idx.sums[i+1] = idx.sums[i].plus(c)
			idx.widths[n+i] = w
			b = b[l:]
			i++
		}
	}
	for i := n - 1; i > 0; i-- {
		idx.widths[i] = idx.widths[2*i].join(idx.widths[2*i+1])
	}
	return idx, nil
}

// An edit can split a piece spanning gigabytes. Only measure the two
// partial pages, folding precomputed ranges in file order for the middle.
func (s *source) lineWidths(a, b int) lineWidths {
	if len(s.sums) == 0 {
		_, w := summarizeRange(s.memory[a:b], nil, 0)
		return w
	}
	n := len(s.widths) / 2
	b = min(b, n*pageSize) // exclude the temporary unindexed row
	var left, right lineWidths
	if a >= b {
		return left
	}
	if a%pageSize != 0 {
		end := min(b, (a/pageSize+1)*pageSize)
		_, left = summarizeRange(s.slice(a, end), s.columns[a/pageSize], a%pageSize)
		a = end
	}
	if a == b {
		return left
	}
	if b%pageSize != 0 && b != s.size {
		start := b - b%pageSize
		_, right = summarizeRange(s.slice(start, b), s.columns[start/pageSize], 0)
		b = start
	}
	for i, j := n+a/pageSize, n+(b+pageSize-1)/pageSize; i < j; i, j = i/2, j/2 {
		if i%2 == 1 {
			left = left.join(s.widths[i])
			i++
		}
		if j%2 == 1 {
			j--
			right = s.widths[j].join(right)
		}
	}
	return left.join(right)
}
func (s *source) get(k int) *page {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cache == nil {
		s.cache = &pageCache{}
	}
	c := s.cache
	slot := k % len(c.pages)
	if c.pages[slot] != nil && c.nums[slot] == k {
		return c.pages[slot]
	}
	a, b := k*pageSize, min(s.size, (k+1)*pageSize)
	var data []byte
	if s.file == nil {
		data = s.memory[a:b]
	} else {
		data = make([]byte, b-a)
		if _, e := s.readAt(data, a); e != nil {
			s.readErr = fmt.Errorf("file changed while reading: %w", e)
		}
	}
	var p *page
	if s.binary {
		p = &page{b: data}
	} else {
		p = makePage(data)
	}
	c.pages[slot] = p
	c.nums[slot] = k
	return p
}
func (s *source) err() error { s.mu.Lock(); defer s.mu.Unlock(); return s.readErr }
func (s *source) slice(a, b int) []byte {
	if a >= b {
		return nil
	}
	if s.memory != nil {
		return s.memory[a:b]
	}
	if a/pageSize == (b-1)/pageSize {
		return s.get(a / pageSize).b[a%pageSize : a%pageSize+b-a]
	}
	data := make([]byte, b-a)
	if _, e := s.readAt(data, a); e != nil {
		s.mu.Lock()
		s.readErr = e
		s.mu.Unlock()
	}
	return data
}
func (s *source) prefix(n int) counts {
	if len(s.sums) == 0 {
		c, _ := summarizeRange(s.memory[:n], nil, 0)
		return c
	}
	// A complete last page already includes its partial-page counts.
	if n == s.size && n <= (len(s.sums)-1)*pageSize {
		return s.sums[len(s.sums)-1]
	}
	k, r := n/pageSize, n%pageSize
	if k >= len(s.sums)-1 {
		v := s.sums[len(s.sums)-1]
		// The unindexed tail is a temporary final row.
		v.chars += max(0, n-(len(s.sums)-1)*pageSize)
		return v
	}
	if r == 0 {
		return s.sums[k]
	}
	part := s.get(k).prefix(r)
	part.textWidth = part.textWidth.plus(s.columns[k].before(r))
	return s.sums[k].plus(part)
}
func (s *source) lineStart(line int) int {
	if line <= 0 {
		return 0
	}
	if len(s.sums) == 0 {
		i := 0
		for ; line > 0; line-- {
			i += bytes.IndexByte(s.memory[i:], 10) + 1
		}
		return i
	}
	k := sort.Search(len(s.sums), func(i int) bool { return s.sums[i].lines >= line }) - 1
	p := s.get(k)
	idx := line - s.sums[k].lines - 1
	if idx >= len(p.newlines) {
		return min(s.size, (k+1)*pageSize)
	}
	return k*pageSize + int(p.newlines[idx]) + 1
}

// A persistent piece tree. Split and join copy only the path to the edit.
// Undo, saves and concurrent searches can keep the previous root.
type piece struct {
	src         *source
	lo, hi      int
	start, span counts
	widths      lineWidths
}

func region(s *source, a, b int) *piece {
	if s.binary {
		return &piece{src: s, lo: a, hi: b}
	}
	if len(s.sums) == 0 && a == 0 {
		span, widths := summarizeRange(s.memory[:b], nil, 0)
		return &piece{src: s, hi: b, span: span, widths: widths}
	}
	first := s.prefix(a)
	return &piece{s, a, b, first, s.prefix(b).minus(first), s.lineWidths(a, b)}
}

type tree struct {
	left, right *tree
	p           *piece
	priority    uint64
	size        int
	sum         counts
	widths      lineWidths
}

func (t *tree) len() int {
	if t == nil {
		return 0
	}
	return t.size
}
func (t *tree) stats() counts {
	if t == nil {
		return counts{}
	}
	return t.sum
}
func (t *tree) lines() int { return t.stats().lines + 1 }
func (t *tree) widestLine(size int) int {
	if t == nil {
		return 0
	}
	return max(t.widths.complete[size-1], t.widths.tail.cells(size))
}
func node(l *tree, p *piece, r *tree, priority uint64) *tree {
	w := p.widths
	if l != nil {
		w = l.widths.join(w)
	}
	if r != nil {
		w = w.join(r.widths)
	}
	return &tree{l, r, p, priority, l.len() + p.hi - p.lo + r.len(), l.stats().plus(p.span).plus(r.stats()), w}
}
func leaf(p *piece) *tree {
	if p.lo == p.hi {
		return nil
	}
	return node(nil, p, nil, rand.Uint64())
}
func join(l, r *tree) *tree {
	if l == nil {
		return r
	}
	if r == nil {
		return l
	}
	if l.priority > r.priority {
		return node(l.left, l.p, join(l.right, r), l.priority)
	}
	return node(join(l, r.left), r.p, r.right, r.priority)
}
func (t *tree) split(at int) (*tree, *tree) {
	if at <= 0 {
		return nil, t
	}
	if at >= t.len() {
		return t, nil
	}
	p := t.p
	j := at - t.left.len()
	if j < 0 {
		l, r := t.left.split(at)
		return l, t.withLeft(r)
	}
	if j > p.hi-p.lo {
		l, r := t.right.split(j - (p.hi - p.lo))
		return t.withRight(l), r
	}
	if j == 0 {
		return t.left, node(nil, p, t.right, t.priority)
	}
	if j == p.hi-p.lo {
		return node(t.left, p, nil, t.priority), t.right
	}
	return join(t.left, leaf(region(p.src, p.lo, p.lo+j))), join(leaf(region(p.src, p.lo+j, p.hi)), t.right)
}
func (t *tree) replace(a, b int, add string) *tree {
	raw := t != nil && t.p.src.binary
	if !raw {
		a, b, add = t.clusterEdit(a, b, add)
	}
	var middle *tree
	if len(add) > 0 {
		var src *source
		if raw {
			src = &source{memory: []byte(add), size: len(add), binary: true}
		} else {
			src = inserted([]byte(add))
		}
		middle = leaf(region(src, 0, len(add)))
	}
	return t.splice(a, b, middle)
}

// Copy each common ancestor once. Newly split pieces have fresh random
// priorities, so lift any higher-priority children above the copied path.
func (t *tree) withLeft(l *tree) *tree {
	if l != nil && l.priority > t.priority {
		return node(l.left, l.p, t.withLeft(l.right), l.priority)
	}
	return node(l, t.p, t.right, t.priority)
}

func (t *tree) withRight(r *tree) *tree {
	if r != nil && r.priority > t.priority {
		return node(t.withRight(r.left), r.p, r.right, r.priority)
	}
	return node(t.left, t.p, r, t.priority)
}

func (t *tree) splice(a, b int, middle *tree) *tree {
	if t == nil || a == 0 && b == t.size {
		return middle
	}
	p := t.p
	start := t.left.len()
	end := start + p.hi - p.lo
	if b <= start {
		return t.withLeft(t.left.splice(a, b, middle))
	}
	if a >= end {
		return t.withRight(t.right.splice(a-end, b-end, middle))
	}
	// The range intersects this piece. Measure only its surviving ends.
	left, right := t.left, t.right
	if a < start {
		left, _ = left.split(a)
	} else if a > start {
		left = join(left, leaf(region(p.src, p.lo, p.lo+a-start)))
	}
	if b > end {
		_, right = right.split(b - end)
	} else if b < end {
		right = join(leaf(region(p.src, p.lo+b-start, p.hi)), right)
	}
	return join(join(left, middle), right)
}
func (t *tree) reindex() *tree {
	if t == nil {
		return nil
	}
	p := t.p
	return node(t.left.reindex(), region(p.src, p.lo, p.hi), t.right.reindex(), t.priority)
}
func (t *tree) prefix(n int) counts {
	if n <= 0 {
		return counts{}
	}
	if n >= t.len() {
		return t.stats()
	}
	if n <= t.left.len() {
		return t.left.prefix(n)
	}
	p := t.p
	end := p.lo + n - t.left.len()
	v := t.left.stats()
	if end <= p.hi {
		return v.plus(p.src.prefix(end).minus(p.start))
	}
	return v.plus(p.span).plus(t.right.prefix(end - p.hi))
}
func (t *tree) start(line int) int {
	return t.lineOffset(line, false)
}
func (t *tree) lineOffset(line int, sample bool) int {
	if line <= 0 {
		return 0
	}
	if line >= t.lines() {
		return t.len()
	}
	line -= t.left.stats().lines
	if line <= 0 {
		return t.left.lineOffset(line+t.left.stats().lines, sample)
	}
	p := t.p
	if line <= p.span.lines {
		n := p.start.lines + line
		if idx := p.src.samples; sample && idx != nil {
			if n == p.src.sums[len(p.src.sums)-1].lines {
				return t.left.len() + idx.last - p.lo
			}
			// A piece can begin halfway through an edited line. Use the
			// exact lookup if rounding down would cross that boundary.
			if at := idx.starts[n/idx.step]; at > p.lo {
				return t.left.len() + at - p.lo
			}
		}
		return t.left.len() + max(0, min(p.hi, p.src.lineStart(n))-p.lo)
	}
	return t.left.len() + p.hi - p.lo + t.right.lineOffset(line-p.span.lines, sample)
}
func (t *tree) end(line int) int {
	if line >= t.lines()-1 {
		return t.len()
	}
	n := t.start(line+1) - 1
	if n > 0 && t.at(n-1) == '\r' {
		n--
	}
	return max(0, n)
}
func (t *tree) xy(n, size int) (int, int) {
	v := t.prefix(n)
	return v.cells(size) - t.prefix(t.start(v.lines)).cells(size), v.lines
}
func (t *tree) offset(line, col, size int) int {
	a, b := t.start(line), t.end(line)
	if col <= 0 || a >= b {
		return a
	}
	left := t.prefix(a).cells(size)
	if col >= t.prefix(b).cells(size)-left {
		return b
	}
	if a+col < b && t.prefix(a+col).cells(size) == left+col && !t.insideCharacter(a+col) {
		return a + col
	}
	// Byte offsets at rune boundaries only. Tab clicks snap to the next cell boundary.
	i := a + sort.Search(b-a, func(k int) bool { return t.prefix(a+k).cells(size) >= left+col })
	for i < b && t.insideCharacter(i) {
		i++
	}
	return i
}
func (t *tree) at(pos int) byte {
	for t != nil && pos >= 0 && pos < t.size {
		if pos < t.left.len() {
			t = t.left
			continue
		}
		pos -= t.left.len()
		p := t.p
		if pos < p.hi-p.lo {
			return p.src.slice(p.lo+pos, p.lo+pos+1)[0]
		}
		pos -= p.hi - p.lo
		t = t.right
	}
	return 0
}
func (t *tree) prev(i int) int {
	i = max(0, i-1)
	if t.at(i) == '\n' && t.at(i-1) == '\r' {
		return i - 1
	}
	for i > 0 && t.insideCharacter(i) {
		i--
	}
	return i
}
func (t *tree) next(i int) int {
	if t.at(i) == '\r' && t.at(i+1) == '\n' {
		return i + 2
	}
	i = min(t.len(), i+1)
	for i < t.len() && t.insideCharacter(i) {
		i++
	}
	return i
}

// Walk a bounded byte range; returning false stops traversal.
func (t *tree) walk(a, b int, visit func(*source, int, int) bool) bool {
	if t == nil || a >= b {
		return true
	}
	l := t.left.len()
	p := t.p
	end := l + p.hi - p.lo
	if a < l && !t.left.walk(a, min(b, l), visit) {
		return false
	}
	if b > l && a < end && !visit(p.src, p.lo+max(0, a-l), p.lo+min(b, end)-l) {
		return false
	}
	return b <= end || t.right.walk(max(0, a-end), b-end, visit)
}
func (t *tree) read(a, b int) []byte {
	a = max(0, a)
	b = min(b, t.len())
	if a >= b {
		return nil
	}
	var buf []byte
	t.walk(a, b, func(s *source, i, j int) bool {
		v := s.slice(i, j)
		if len(v) == b-a {
			buf = v
		} else {
			if buf == nil {
				buf = make([]byte, 0, b-a)
			}
			buf = append(buf, v...)
		}
		return true
	})
	return buf
}

// Use one buffer for the whole traversal. After scattered edits a file
// can alternate between hundreds of thousands of short file and memory spans.
func (t *tree) stream(w io.Writer) error {
	if t == nil {
		return nil
	}
	out := bufio.NewWriterSize(w, min(t.len(), 64<<10))
	var err error
	t.walk(0, t.len(), func(s *source, a, b int) bool {
		if s.file == nil {
			_, err = out.Write(s.memory[a:b])
			return err == nil
		}
		if err = s.err(); err != nil {
			return false
		}
		for a < b {
			if out.Available() == 0 {
				if err = out.Flush(); err != nil {
					return false
				}
			}
			buf := out.AvailableBuffer()[:min(out.Available(), b-a)]
			if _, err = s.readAt(buf, a); err != nil {
				return false
			}
			if _, err = out.Write(buf); err != nil {
				return false
			}
			a += len(buf)
		}
		return true
	})
	if err != nil {
		return err
	}
	return out.Flush()
}
