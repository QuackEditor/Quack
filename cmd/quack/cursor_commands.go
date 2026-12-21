package main

import (
	"bytes"
	"errors"
	"sort"
	"strings"
	"time"
)

func (d *document) insertLine(above bool) error {
	t := d.root
	seen := make(map[int]bool)
	ops := make([]change, 0, len(d.carets))
	for _, c := range d.carets {
		row := t.prefix(c.Head).lines
		if seen[row] {
			continue
		}
		if d.src != nil && d.src.ready != nil && row >= t.lines()-1 {
			return errors.New("Indexing…")
		}
		seen[row] = true
		start, end := t.start(row), t.end(row)
		line := t.read(start, min(end, start+4096))
		indent := string(line[:len(line)-len(bytes.TrimLeft(line, " \t"))])
		if above {
			ops = append(ops, change{start, start, indent + d.eol})
		} else {
			ops = append(ops, change{end, end, d.eol + indent})
		}
	}
	d.applyCarets(ops, false)
	if above {
		for i, c := range d.carets {
			d.carets[i] = point(c.Head - len(d.eol))
		}
	}
	return nil
}

func (d *document) addCursor(above bool) error {
	step := 1
	if above {
		step = -1
	}
	t, size := d.root, d.indent.size()
	x, y := t.xy(d.main().Head, size)
	row := y + step
	if d.src != nil && d.src.ready != nil && max(y, row) >= t.lines()-1 {
		return errors.New("Indexing…")
	}
	if row < 0 || row >= t.lines() {
		return nil
	}
	// A run of short lines shouldn't lose the original column.
	for i := len(d.carets) - 2; i >= 0 && d.carets[i+1].Head == t.end(y); i-- {
		col, prev := t.xy(d.carets[i].Head, size)
		if prev != y-step {
			break
		}
		x, y = max(x, col), prev
	}
	at := t.offset(row, x, size)
	for _, c := range d.carets {
		if c.Head == at {
			return nil
		}
	}
	d.lastType = time.Time{}
	d.carets = append(d.carets, point(at))
	return nil
}

func (d *document) pasteLines(text string) error {
	n := len(d.carets)
	lines := strings.SplitN(strings.ReplaceAll(text, "\r\n", "\n"), "\n", n+2)
	if len(lines) == n+1 && lines[n] == "" {
		lines = lines[:n]
	}
	if len(lines) != n || text == "" {
		return errors.New("Expected one clipboard line per cursor")
	}
	// Match Copy's cursor order. Reject overlaps before apply can merge
	// ranges and silently drop a clipboard line.
	ordered := append([]cursor(nil), d.carets...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].lo() < ordered[j].lo() })
	for i, c := range ordered {
		if i > 0 && (c.lo() < ordered[i-1].hi() || c.lo() == ordered[i-1].lo()) {
			return errors.New("Cursors overlap")
		}
	}
	ops := make([]change, n)
	for i, c := range d.carets {
		ops[i] = change{c.lo(), c.hi(), lines[i]}
	}
	d.applyCarets(ops, false)
	return nil
}

func (d *document) splitLines() error {
	ranges := d.editRanges(splitSelection)
	if d.src != nil && d.src.ready != nil && len(ranges) > 0 && ranges[len(ranges)-1].last == d.root.lines()-1 {
		// The unfinished tail looks like one row. A split immediately
		// after Select All must include every selected line.
		if err := d.installIndex(<-d.src.indexResults()); err != nil {
			return err
		}
		ranges = d.editRanges(splitSelection)
	}
	count := 0
	for _, r := range ranges {
		count += r.last - r.first + 1
	}
	cs := make([]cursor, 0, count)
	var buf []byte
	for _, r := range ranges {
		n := r.last - r.first + 1
		if n >= 32 {
			start, end := d.root.start(r.first), d.root.end(r.last)
			if (end-start)/n <= 1024 {
				if buf == nil {
					buf = make([]byte, min(128<<10, d.root.len()))
				}
				var err error
				cs, err = d.root.appendLineEnds(cs, start, end, buf)
				if err != nil {
					return err
				}
				continue
			}
		}
		// Keep indexed lookups for sparse ranges spanning very long lines.
		for row := r.first; row <= r.last; row++ {
			cs = append(cs, point(d.root.end(row)))
		}
	}
	if len(cs) != count {
		return errFileChanged
	}
	d.carets = cs
	d.lastType = time.Time{}
	return nil
}

// For dense selections read bounded windows once, avoiding page lookups
// per cursor. end excludes the final line terminator, if any.
func (t *tree) appendLineEnds(cs []cursor, start, end int, buf []byte) ([]cursor, error) {
	prevCR := false
	for start < end {
		window := buf[:min(len(buf), end-start)]
		if err := readWindow(t, start, window); err != nil {
			return nil, err
		}
		for i := 0; i < len(window); {
			n := bytes.IndexByte(window[i:], '\n')
			if n < 0 {
				break
			}
			i += n
			at := start + i
			if i == 0 && prevCR || i > 0 && window[i-1] == '\r' {
				at--
			}
			cs = append(cs, point(at))
			i++
		}
		prevCR = window[len(window)-1] == '\r'
		start += len(window)
	}
	return append(cs, point(end)), nil
}
