package main

import (
	"errors"
	"strings"
)

// Empty selections can point at an entire minified bundle. Check the size
// before reading any of those lines, as in the hex editor.
func (d *document) currentLines() (string, error) {
	t := d.root
	var b strings.Builder
	seen := make(map[int]bool)
	separator := ""
	for _, c := range d.carets {
		row := t.prefix(c.Head).lines
		if seen[row] {
			continue
		}
		seen[row] = true
		if d.src != nil && d.src.ready != nil && row == t.lines()-1 {
			return "", errors.New("Indexing…")
		}
		lo, hi := t.start(row), t.start(row+1)
		if lo == hi {
			continue
		}
		if hi-lo > (8<<20)-b.Len()-len(separator) {
			return "", errors.New("Select up to 8 MiB of lines to copy")
		}
		b.WriteString(separator)
		b.Write(t.read(lo, hi))
		separator = ""
		if hi == t.len() && t.at(hi-1) != '\n' {
			separator = d.eol
		}
	}
	return b.String(), nil
}

func (d *document) copyOrCut(cut bool, write func(string) bool) error {
	text := d.selection()
	lines := text == ""
	if lines {
		var err error
		text, err = d.currentLines()
		if err != nil {
			return err
		}
	}
	if text == "" {
		return nil
	}
	if d.src != nil && d.src.err() != nil {
		return d.src.err()
	}
	if strings.IndexByte(text, 0) >= 0 || !write(text) {
		return errors.New("Could not copy the text to clipboard")
	}
	if cut {
		if lines {
			return d.lineCommand(deleteLines)
		}
		d.typeText("", false)
	}
	return nil
}

// Measure leading whitespace in the same fixed-width cells as the editor.
func leadingCells(line string, size int) (int, int) {
	n, cells := 0, 0
	for n < len(line) {
		switch line[n] {
		case ' ':
			cells++
		case '\t':
			cells += size
		default:
			return n, cells
		}
		n++
	}
	return n, cells
}

func (d *document) paste(text string, literal bool) error {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if text == "" {
		return nil
	}
	if !strings.Contains(text, "\n") {
		d.typeText(text, false)
		return nil
	}
	size := d.indent.size()
	common := -1
	for rest := text; !literal && rest != ""; {
		line, tail, _ := strings.Cut(rest, "\n")
		n, width := leadingCells(line, size)
		if n < len(line) && (common < 0 || width < common) {
			common = width
		}
		rest = tail
	}
	ops := make([]change, 0, len(d.carets))
	if common < 0 {
		// Inserting a single newline via typeText would run Enter's auto-indent.
		text = strings.ReplaceAll(text, "\n", d.eol)
		for _, c := range d.carets {
			ops = append(ops, change{c.lo(), c.hi(), text})
		}
		d.applyCarets(ops, false)
		return nil
	}
	cache := make(map[string]string)
	// Bound expansion when many cursors or deep indents multiply the paste.
	budget := max(32<<20, len(text))
	tooLarge := errors.New("Indented paste too large · use Ctrl+Shift+V to paste as copied")
	for _, c := range d.carets {
		at := c.lo()
		start := d.root.start(d.root.prefix(at).lines)
		prefix := string(d.root.read(start, min(at, start+4096)))
		n, _ := leadingCells(prefix, size)
		// The text before the insertion point already supplies the first indent.
		dest := d.indent.leading(prefix[:n])
		block, ok := cache[dest]
		if !ok {
			var b strings.Builder
			for rest, first := text, true; rest != ""; first = false {
				line, tail, more := strings.Cut(rest, "\n")
				n, width := leadingCells(line, size)
				if n < len(line) {
					if len(line)-n+width-common > budget-b.Len() || (!first && len(dest) > budget-b.Len()) {
						return tooLarge
					}
					if !first {
						b.WriteString(dest)
					}
					b.WriteString(d.indent.leading(strings.Repeat(" ", width-common)))
					b.WriteString(line[n:])
				}
				if more {
					if b.Len()+len(d.eol) > budget {
						return tooLarge
					}
					b.WriteString(d.eol)
				}
				rest = tail
			}
			block = b.String()
			cache[dest] = block
		}
		budget -= len(block)
		if budget < 0 {
			return tooLarge
		}
		ops = append(ops, change{at, c.hi(), block})
	}
	d.applyCarets(ops, false)
	return nil
}
