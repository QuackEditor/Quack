package main

import (
	"encoding/binary"
	"slices"
	"sort"
)

// Large cursor sets stay in creation order for paste and undo. Use a
// secondary view for painting, rebuilt only when the selection changes.
type cursorIndex struct {
	first    *cursor
	last     cursor
	root     *tree
	sorted   []cursor
	overlap  bool
	selected int
}

func (d *document) indexCursors() *cursorIndex {
	cs := d.carets
	v := &d.cursorView
	if v.first == &cs[0] && v.root == d.root && len(v.sorted) == len(cs) && v.last == d.main() {
		return v
	}
	*v = cursorIndex{first: &cs[0], root: d.root, last: d.main(), sorted: cs}
	if !sort.SliceIsSorted(cs, func(i, j int) bool { return cs[i].lo() < cs[j].lo() }) {
		v.sorted = slices.Clone(cs)
		sort.SliceStable(v.sorted, func(i, j int) bool { return v.sorted[i].lo() < v.sorted[j].lo() })
	}
	for i, c := range v.sorted {
		if i > 0 && c.lo() < v.sorted[i-1].hi() {
			v.overlap = true
		}
		if !c.empty() {
			v.selected += d.root.prefix(c.hi()).chars - d.root.prefix(c.lo()).chars
		}
	}
	return v
}

func (d *document) visibleCursors(left, right int) []cursor {
	if len(d.carets) < 32 {
		return d.carets
	}
	v := d.indexCursors()
	if v.overlap {
		return d.carets
	}
	cs := v.sorted
	i := sort.Search(len(cs), func(i int) bool { return cs[i].hi() >= left })
	j := sort.Search(len(cs), func(i int) bool { return cs[i].lo() > right })
	return cs[i:j]
}

// Most generated selections are ordered and close together. Encode signed
// differences so backwards selections and manual creation order also survive.
func packCursors(cs []cursor) []byte {
	buf := make([]byte, 0, len(cs)*2)
	prev := 0
	for _, c := range cs {
		buf = binary.AppendVarint(buf, int64(c.Anchor-prev))
		buf = binary.AppendVarint(buf, int64(c.Head-c.Anchor))
		prev = c.Head
	}
	return buf
}

func unpackCursors(buf []byte) []cursor {
	cs := make([]cursor, 0, len(buf)/2)
	prev := 0
	for len(buf) > 0 {
		da, n := binary.Varint(buf)
		if n <= 0 {
			return nil
		}
		dh, m := binary.Varint(buf[n:])
		if m <= 0 {
			return nil
		}
		a := prev + int(da)
		prev = a + int(dh)
		cs = append(cs, cursor{a, prev})
		buf = buf[n+m:]
	}
	return cs
}

// Group nearby changes before splitting the persistent tree. Sparse edits
// still share the unchanged source. Avoid building a source per keystroke
// per row when thousands of adjacent lines are edited together.
func (t *tree) replaceMany(ops []change) *tree {
	batch := len(ops) >= 32 && (t == nil || !t.p.src.binary)
	for len(ops) > 0 {
		i := len(ops) - 1
		o := ops[i]
		if batch {
			size := len(o.text)
			for i > 0 {
				p := ops[i-1]
				gap := ops[i].a - p.b
				// A pair of new pieces and tree nodes costs more than a
				// short copied gap. Cap copying per group and per gap.
				if gap > 512 || size+gap+len(p.text) > 256<<10 || o.b-p.a > 256<<10 {
					break
				}
				size += gap + len(p.text)
				i--
			}
			if i < len(ops)-1 {
				o.a = ops[i].a
				old := t.read(o.a, o.b)
				buf := make([]byte, 0, size)
				at := o.a
				for _, p := range ops[i:] {
					buf = append(buf, old[at-o.a:p.a-o.a]...)
					buf = append(buf, p.text...)
					at = p.b
				}
				t = t.replaceBytes(o.a, o.b, buf)
				ops = ops[:i]
				continue
			}
		}
		t = t.replace(o.a, o.b, o.text)
		ops = ops[:i]
	}
	return t
}
