package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"sort"
	"sync"
	"unicode/utf8"
)

// Offsets are bytes. Columns are fixed-pitch cells (a tab occupies four).
// Prefix sums need one entry per page, independent of the number of lines.
const pageSize = 32768
const initialPages = 8

type counts struct{ lines, cols int }

func (a counts) plus(b counts) counts  { return counts{a.lines + b.lines, a.cols + b.cols} }
func (a counts) minus(b counts) counts { return counts{a.lines - b.lines, a.cols - b.cols} }
func measure(b []byte) counts {
	n := len(b)
	for i := 0; i < len(b); {
		if len(b)-i >= 8 && binary.LittleEndian.Uint64(b[i:])&0x8080808080808080 == 0 {
			i += 8
			continue
		}
		if b[i]&192 == 128 {
			n--
		}
		i++
	}
	return counts{bytes.Count(b, []byte{10}), n + 3*bytes.Count(b, []byte{9})}
}

type page struct {
	b                             []byte
	newlines, tabs, continuations []uint16
}

func makePage(b []byte) *page {
	p := &page{b: b}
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
	return counts{before(p.newlines, n), n + 3*before(p.tabs, n) - before(p.continuations, n)}
}

type indexResult struct {
	sums []counts
	err  error
}
type source struct {
	file    *os.File
	memory  []byte
	size    int
	sums    []counts // installed on the UI thread, never read by search workers
	ready   chan indexResult
	mu      sync.Mutex
	pages   [16]*page
	nums    [16]int
	readErr error
}

func inserted(b []byte) *source {
	s := &source{memory: b, size: len(b)}
	if len(b) > pageSize {
		s.sums, _ = s.index((len(b) + pageSize - 1) / pageSize)
	}
	return s
}
func openSource(path string) (*source, os.FileInfo, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, nil, errors.New("only regular files can be opened")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	st, err = f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	s := &source{file: f, size: int(st.Size())}
	pages := (s.size + pageSize - 1) / pageSize
	s.sums, err = s.index(min(pages, initialPages))
	if err == nil && s.size > 0 && bytes.IndexByte(s.slice(0, min(s.size, 8192)), 0) >= 0 {
		err = errors.New("binary file")
	}
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	if pages > initialPages {
		s.ready = make(chan indexResult, 1)
		ch := s.ready
		go func() { idx, e := s.index(pages); ch <- indexResult{idx, e} }()
	}
	return s, st, nil
}
func (s *source) index(n int) ([]counts, error) {
	sums := make([]counts, n+1)
	buf := make([]byte, 8*pageSize)
	for i := 0; i < n; {
		start := i * pageSize
		b := buf[:min(len(buf), s.size-start)]
		if s.file == nil {
			b = s.memory[start : start+len(b)]
		} else if _, err := s.file.ReadAt(b, int64(start)); err != nil {
			return nil, err
		}
		for len(b) > 0 && i < n {
			l := min(len(b), pageSize)
			sums[i+1] = sums[i].plus(measure(b[:l]))
			b = b[l:]
			i++
		}
	}
	return sums, nil
}
func (s *source) get(k int) *page {
	s.mu.Lock()
	defer s.mu.Unlock()
	slot := k % len(s.pages)
	if s.pages[slot] != nil && s.nums[slot] == k {
		return s.pages[slot]
	}
	a, b := k*pageSize, min(s.size, (k+1)*pageSize)
	var data []byte
	if s.file == nil {
		data = s.memory[a:b]
	} else {
		data = make([]byte, b-a)
		if _, e := s.file.ReadAt(data, int64(a)); e != nil {
			s.readErr = fmt.Errorf("file changed while reading: %w", e)
		}
	}
	p := makePage(data)
	s.pages[slot] = p
	s.nums[slot] = k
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
	if _, e := s.file.ReadAt(data, int64(a)); e != nil {
		s.mu.Lock()
		s.readErr = e
		s.mu.Unlock()
	}
	return data
}
func (s *source) prefix(n int) counts {
	if len(s.sums) == 0 {
		return measure(s.memory[:n])
	}
	k, r := n/pageSize, n%pageSize
	if k >= len(s.sums)-1 {
		v := s.sums[len(s.sums)-1]
		// The unindexed tail is a temporary final row.
		v.cols += max(0, n-(len(s.sums)-1)*pageSize)
		return v
	}
	if r == 0 {
		return s.sums[k]
	}
	return s.sums[k].plus(s.get(k).prefix(r))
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
}

func region(s *source, a, b int) piece {
	first := s.prefix(a)
	return piece{s, a, b, first, s.prefix(b).minus(first)}
}

type tree struct {
	left, right *tree
	p           piece
	priority    uint64
	size        int
	sum         counts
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
func node(l *tree, p piece, r *tree, priority uint64) *tree {
	return &tree{l, r, p, priority, l.len() + p.hi - p.lo + r.len(), l.stats().plus(p.span).plus(r.stats())}
}
func leaf(p piece) *tree {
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
		return l, node(r, p, t.right, t.priority)
	}
	if j > p.hi-p.lo {
		l, r := t.right.split(j - (p.hi - p.lo))
		return node(t.left, p, l, t.priority), r
	}
	return join(t.left, leaf(region(p.src, p.lo, p.lo+j))), join(leaf(region(p.src, p.lo+j, p.hi)), t.right)
}
func (t *tree) replace(a, b int, add string) *tree {
	l, rest := t.split(a)
	_, r := rest.split(b - a)
	if len(add) > 0 {
		l = join(l, leaf(region(inserted([]byte(add)), 0, len(add))))
	}
	return join(l, r)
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
	if line <= 0 {
		return 0
	}
	if line >= t.lines() {
		return t.len()
	}
	line -= t.left.stats().lines
	if line <= 0 {
		return t.left.start(line + t.left.stats().lines)
	}
	p := t.p
	if line <= p.span.lines {
		return t.left.len() + max(0, min(p.hi, p.src.lineStart(p.start.lines+line))-p.lo)
	}
	return t.left.len() + p.hi - p.lo + t.right.start(line-p.span.lines)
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
func (t *tree) xy(n int) (int, int) {
	v := t.prefix(n)
	return v.cols - t.prefix(t.start(v.lines)).cols, v.lines
}
func (t *tree) offset(line, col int) int {
	a, b := t.start(line), t.end(line)
	if col <= 0 || a >= b {
		return a
	}
	left := t.prefix(a).cols
	if col >= t.prefix(b).cols-left {
		return b
	}
	if a+col < b && t.prefix(a+col).cols == left+col && utf8.RuneStart(t.at(a+col)) {
		return a + col
	}
	// Byte offsets at rune boundaries only. Tab clicks snap to the next cell boundary.
	i := a + sort.Search(b-a, func(k int) bool { return t.prefix(a+k).cols >= left+col })
	for i < b && !utf8.RuneStart(t.at(i)) {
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
	for i > 0 && !utf8.RuneStart(t.at(i)) {
		i--
	}
	return i
}
func (t *tree) next(i int) int {
	if t.at(i) == '\r' && t.at(i+1) == '\n' {
		return i + 2
	}
	i = min(t.len(), i+1)
	for i < t.len() && !utf8.RuneStart(t.at(i)) {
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
func (t *tree) stream(w io.Writer) error {
	var err error
	t.walk(0, t.len(), func(s *source, a, b int) bool {
		if s.file != nil {
			if err = s.err(); err == nil {
				_, err = io.CopyN(w, io.NewSectionReader(s.file, int64(a), int64(b-a)), int64(b-a))
			}
		} else {
			_, err = w.Write(s.memory[a:b])
		}
		return err == nil
	})
	return err
}
