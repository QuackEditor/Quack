package main

import (
	"bytes"
	"errors"
	"os"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type cursor struct{ Anchor, Head int }

func point(p int) cursor     { return cursor{p, p} }
func (c cursor) lo() int     { return min(c.Anchor, c.Head) }
func (c cursor) hi() int     { return max(c.Anchor, c.Head) }
func (c cursor) empty() bool { return c.Head == c.Anchor }

type change struct {
	a, b int
	text string
}
type revision struct {
	root   *tree
	carets []cursor
}
type document struct {
	path        string
	src         *source
	disk        os.FileInfo
	root, saved *tree
	carets      []cursor
	undo, redo  []revision
	eol, indent string
	row, col    int
	lastType    time.Time
	conflict    []delta
	version     uint64
	pending     int
}

func (d *document) dirty() bool { return d.root != d.saved || len(d.conflict) > 0 }
func (d *document) close() {
	if d.src != nil {
		d.src.file.Close()
	}
}
func loadDoc(path string) (*document, error) {
	s, info, e := openSource(path)
	if e != nil {
		return nil, e
	}
	t := leaf(region(s, 0, s.size))
	d := &document{path: path, src: s, disk: info, root: t, saved: t, carets: []cursor{point(0)}, eol: "\n", indent: "  ", pending: -1}
	b := t.read(0, 8192)
	if bytes.Contains(b, []byte("\r\n")) {
		d.eol = "\r\n"
	}
	// Prefer the smallest observed indent to avoid mistaking nested code
	// for a four-space project.
	if strings.HasSuffix(path, ".go") {
		d.indent = "\t"
	}
	for _, line := range bytes.Split(b, []byte{10}) {
		if len(line) == 0 {
			continue
		}
		if line[0] == '\t' {
			d.indent = "\t"
			break
		}
		if n := len(line) - len(bytes.TrimLeft(line, " ")); n >= 2 && n < len(line) {
			if n == 2 {
				d.indent = "  "
				break
			}
			if n == 4 {
				d.indent = "    "
			}
		}
	}
	return d, nil
}
func (d *document) pollIndex() (bool, error) {
	select {
	case res := <-d.src.ready:
		d.src.ready = nil
		if res.err != nil {
			return true, res.err
		}
		d.src.sums = res.sums
		cache := make(map[*tree]*tree)
		fix := func(t *tree) *tree {
			v, ok := cache[t]
			if !ok {
				v = t.reindex()
				cache[t] = v
			}
			return v
		}
		d.root = fix(d.root)
		d.saved = fix(d.saved)
		for _, stack := range [][]revision{d.undo, d.redo} {
			for i := range stack {
				stack[i].root = fix(stack[i].root)
			}
		}
		d.row = min(d.row, d.root.lines()-1)
		return true, nil
	default:
		return false, nil
	}
}
func (d *document) main() cursor       { return d.carets[len(d.carets)-1] }
func (d *document) set(c cursor)       { d.carets = []cursor{c}; d.lastType = time.Time{} }
func (d *document) snapshot() revision { return revision{d.root, append([]cursor(nil), d.carets...)} }
func (d *document) history(redo bool) {
	from, to := &d.undo, &d.redo
	if redo {
		from, to = to, from
	}
	if len(*from) == 0 {
		return
	}
	*to = append(*to, d.snapshot())
	prev := (*from)[len(*from)-1]
	*from = (*from)[:len(*from)-1]
	d.root = prev.root
	d.carets = prev.carets
	d.version++
	d.lastType = time.Time{}
}
func (d *document) apply(ops []change, typing bool) {
	if len(ops) == 0 {
		return
	}
	sort.SliceStable(ops, func(i, j int) bool { return ops[i].a < ops[j].a })
	valid := ops[:0]
	for _, o := range ops {
		if o.a < 0 || o.a > o.b || o.b > d.root.len() {
			continue
		}
		if len(valid) > 0 {
			q := &valid[len(valid)-1]
			if o.a < q.b || o.a == q.a {
				q.b = max(q.b, o.b)
				continue
			}
		}
		valid = append(valid, o)
	}
	if len(valid) == 0 {
		return
	}
	if !typing || time.Since(d.lastType) > 500*time.Millisecond || len(valid) != len(d.carets) {
		d.undo = append(d.undo, d.snapshot())
		if len(d.undo) > 1500 {
			d.undo = append([]revision(nil), d.undo[200:]...)
		}
	}
	d.lastType = time.Time{}
	if typing {
		d.lastType = time.Now()
	}
	d.redo = nil
	next := make([]cursor, len(valid))
	shift := 0
	for i, o := range valid {
		next[i] = point(o.a + shift + len(o.text))
		shift += len(o.text) - (o.b - o.a)
	}
	for i := len(valid) - 1; i >= 0; i-- {
		o := valid[i]
		d.root = d.root.replace(o.a, o.b, o.text)
	}
	d.carets = next
	d.version++
}
func (d *document) typeText(s string, pair bool) {
	t := d.root
	var ops []change
	back := 0
	if pair && len(s) == 1 && len(d.carets) == 1 {
		c := d.main()
		const closers = ")]}'\"\x60"
		if c.empty() && strings.Contains(closers, s) && t.at(c.Head) == s[0] {
			d.set(point(c.Head + 1))
			return
		}
		if i := strings.Index("([{'\"\x60", s); i >= 0 {
			end := string(closers[i])
			if !c.empty() || c.Head == t.len() || strings.ContainsRune(" \t\r\n)}],;", rune(t.at(c.Head))) {
				s += string(t.read(c.lo(), c.hi())) + end
				back = 1
			}
		}
	}
	for _, c := range d.carets {
		text := s
		if s == "\n" {
			start := t.start(t.prefix(c.lo()).lines)
			line := t.read(start, min(c.lo(), start+4096))
			n := len(line) - len(bytes.TrimLeft(line, " \t"))
			indent := string(line[:n])
			text = d.eol + indent
			if strings.ContainsRune("{[(", rune(t.at(c.lo()-1))) {
				text += d.indent
				if len(d.carets) == 1 && strings.ContainsRune("}])", rune(t.at(c.hi()))) {
					text += d.eol + indent
					back = len(d.eol) + len(indent)
				}
			}
		}
		ops = append(ops, change{c.lo(), c.hi(), text})
	}
	d.apply(ops, pair && back == 0 && s != "\n")
	if back > 0 {
		d.set(point(d.main().Head - back))
	}
}
func word(c rune) bool { return c == '_' || unicode.IsLetter(c) || unicode.IsDigit(c) }
func (t *tree) kind(i int) int {
	r, _ := utf8.DecodeRune(t.read(i, i+4))
	if word(r) {
		return 1
	}
	if unicode.IsSpace(r) {
		return 0
	}
	return 2
}
func (t *tree) wordLeft(i int) int {
	for i > 0 && t.kind(t.prev(i)) == 0 {
		i = t.prev(i)
	}
	k := t.kind(t.prev(i))
	for i > 0 && t.kind(t.prev(i)) == k {
		i = t.prev(i)
	}
	return i
}
func (t *tree) wordRight(i int) int {
	k := t.kind(i)
	for i < t.len() && t.kind(i) == k {
		i = t.next(i)
	}
	for i < t.len() && t.kind(i) == 0 {
		i = t.next(i)
	}
	return i
}
func (t *tree) wordAt(i int) cursor {
	if i == t.len() || (t.kind(i) != 1 && t.kind(t.prev(i)) == 1) {
		i = t.prev(i)
	}
	l, r := i, i
	k := t.kind(i)
	for l > 0 && t.kind(t.prev(l)) == k {
		l = t.prev(l)
	}
	for r < t.len() && t.kind(r) == k {
		r = t.next(r)
	}
	return cursor{l, r}
}
func (d *document) erase(back, byWord bool) {
	var ops []change
	t := d.root
	for _, c := range d.carets {
		a, b := c.lo(), c.hi()
		if a == b {
			if back {
				if byWord {
					a = t.wordLeft(a)
				} else {
					a = t.prev(a)
				}
			} else if byWord {
				b = t.wordRight(b)
			} else {
				b = t.next(b)
			}
		}
		if a != b {
			ops = append(ops, change{a, b, ""})
		}
	}
	d.apply(ops, false)
}
func (d *document) selection() string {
	var ss []string
	for _, c := range d.carets {
		if !c.empty() {
			ss = append(ss, string(d.root.read(c.lo(), c.hi())))
		}
	}
	return strings.Join(ss, d.eol)
}
func (d *document) lineEdit(unindent, comment bool) {
	t := d.root
	if !comment && !unindent {
		selected := false
		for _, c := range d.carets {
			selected = selected || !c.empty()
		}
		if !selected {
			d.typeText(d.indent, false)
			return
		}
	}
	prefix := d.indent
	if comment {
		prefix = "// "
		for _, ext := range []string{".py", ".sh", ".yaml", ".yml", ".rb", ".toml", ".conf"} {
			if strings.HasSuffix(d.path, ext) {
				prefix = "# "
			}
		}
	}
	var starts []int
	seen := map[int]bool{}
	remove := comment
	for _, c := range d.carets {
		first, last := t.prefix(c.lo()).lines, t.prefix(c.hi()).lines
		if last > first && c.hi() == t.start(last) {
			last--
		}
		for line := first; line <= last; line++ {
			if seen[line] {
				continue
			}
			seen[line] = true
			a := t.start(line)
			if comment {
				for t.at(a) == ' ' || t.at(a) == '\t' {
					a++
				}
				if string(t.read(a, a+len(prefix))) != prefix {
					remove = false
				}
			}
			starts = append(starts, a)
		}
	}
	var ops []change
	for _, a := range starts {
		if remove {
			ops = append(ops, change{a, a + len(prefix), ""})
		} else if unindent {
			b := a
			if t.at(a) == '\t' {
				b++
			} else {
				for b < a+len(d.indent) && t.at(b) == ' ' {
					b++
				}
			}
			if b > a {
				ops = append(ops, change{a, b, ""})
			}
		} else {
			ops = append(ops, change{a, a, prefix})
		}
	}
	old := d.carets
	d.apply(ops, false)
	translate := func(pos int) int {
		n := pos
		for _, o := range ops {
			if o.a <= pos {
				n += len(o.text) - min(pos-o.a, o.b-o.a)
			}
		}
		return n
	}
	for i, c := range old {
		old[i] = cursor{translate(c.Anchor), translate(c.Head)}
	}
	d.carets = old
}
func (d *document) nextOccurrence() error {
	c := d.main()
	if c.empty() {
		d.set(d.root.wordAt(c.Head))
		return nil
	}
	pattern := d.root.read(c.lo(), c.hi())
	hit := findNext(d.root, pattern, c.hi())
	if hit < 0 {
		return errors.New("no match")
	}
	for _, other := range d.carets {
		if other.lo() == hit {
			return nil
		}
	}
	d.carets = append(d.carets, cursor{hit, hit + len(pattern)})
	d.lastType = time.Time{}
	return nil
}
