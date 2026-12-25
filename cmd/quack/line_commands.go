package main

import (
	"errors"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Inclusive rows. Anchor and head may be in either order. The start
// of the next row is a common endpoint of a whole-line selection.
func (t *tree) touchedLines(c cursor) (int, int) {
	first, last := t.prefix(c.lo()).lines, t.prefix(c.hi()).lines
	if last > first && c.hi() == t.start(last) {
		last--
	}
	return first, last
}

type editRange struct {
	first, last int
	indices     []int
}

// One block per overlapping range, retaining the original cursor order
// so the primary cursor stays primary even when it is above the others.
func (d *document) editRanges(cmd commandID) []editRange {
	t := d.root
	ranges := make([]editRange, 0, len(d.carets))
	for i, c := range d.carets {
		var first, last int
		if cmd == uppercase || cmd == lowercase {
			// Byte ranges for case conversion. Empty cursors still move
			// when an earlier selection changes its UTF-8 byte length.
			first, last = c.lo(), c.hi()-1
		} else {
			first, last = t.touchedLines(c)
			if cmd == joinLines && first == last && c.hi() <= t.end(last) && t.start(last+1) < t.len() {
				last++
			}
		}
		ranges = append(ranges, editRange{first, last, []int{i}})
	}
	// An empty cursor at the start of a selection belongs to it.
	sort.Slice(ranges, func(i, j int) bool {
		a, b := ranges[i], ranges[j]
		return a.first < b.first || a.first == b.first && a.last > b.last
	})
	gap := 0
	if cmd == moveUp || cmd == moveDown || cmd == deleteLines {
		gap = 1
	}
	out := ranges[:0]
	for _, r := range ranges {
		if len(out) > 0 && r.first <= out[len(out)-1].last+gap && !(gap == 1 && t.start(r.first) == t.len()) {
			prev := &out[len(out)-1]
			prev.last = max(prev.last, r.last)
			prev.indices = append(prev.indices, r.indices...)
		} else {
			out = append(out, r)
		}
	}
	return out
}

func (d *document) lineCommand(cmd commandID) error {
	defer d.recordCommand(macroLineCommands[cmd])()
	t := d.root
	ranges := d.editRanges(cmd)
	// The unfinished tail looks like one giant row. Only a command that
	// needs its line boundaries waits for the existing background index.
	if d.src != nil && d.src.ready != nil && cmd != uppercase && cmd != lowercase && len(ranges) > 0 {
		last := ranges[len(ranges)-1].last
		if cmd == moveDown {
			last++
		}
		if last >= t.lines()-1 {
			if err := d.installIndex(<-d.src.indexResults()); err != nil {
				return err
			}
			t = d.root
			ranges = d.editRanges(cmd)
		}
	}
	next := append([]cursor(nil), d.carets...)
	var ops []change
	shift := 0
	for _, r := range ranges {
		if cmd == uppercase || cmd == lowercase {
			op := d.caseChange(cmd, r, next, shift)
			if op.text != "" {
				ops = append(ops, op)
				shift += len(op.text) - (op.b - op.a)
			}
			continue
		}
		start, end := t.start(r.first), t.end(r.last)
		after := t.start(r.last + 1)
		// The zero-width row after a final newline has no line to
		// swap or remove. Keep the existing final separator intact.
		if start == t.len() && (cmd == moveUp || cmd == moveDown || cmd == deleteLines) {
			for _, i := range r.indices {
				next[i] = point(start + shift)
			}
			continue
		}
		op := change{a: start, b: end}
		offset, limit := shift, after+shift
		var place *cursor
		switch cmd {
		case selectLines:
			for _, i := range r.indices {
				next[i] = oriented(d.carets[i], start, after)
			}
			continue
		case deleteLines:
			op.b = after
			if end == t.len() && r.first > 0 {
				op.a = t.end(r.first - 1)
			}
			c := point(op.a + shift)
			place = &c
		case duplicateUp, duplicateDown:
			op.b = start
			op.text = string(t.read(start, after))
			if after == end {
				eol := d.eol
				if eol == "" {
					eol = "\n"
				}
				op.text += eol
			}
			if cmd == duplicateDown {
				offset += len(op.text)
				limit += len(op.text)
			}
		case moveUp:
			if r.first == 0 {
				continue
			}
			op.a = t.start(r.first - 1)
			prevEnd := t.end(r.first - 1)
			op.text = string(t.read(start, end)) + string(t.read(prevEnd, start)) + string(t.read(op.a, prevEnd))
			offset -= start - op.a
			limit = offset + end + (start - prevEnd)
		case moveDown:
			if after == t.len() {
				continue
			}
			op.b = t.end(r.last + 1)
			op.text = string(t.read(after, op.b)) + string(t.read(end, after)) + string(t.read(start, end))
			offset += op.b - end
			limit = t.start(r.last+2) + shift
		case joinLines:
			if r.first == r.last {
				for _, i := range r.indices {
					next[i] = point(d.carets[i].Head + shift)
				}
				continue
			}
			op.text = joinText(string(t.read(start, end)))
			c := point(start + shift + len(strings.TrimRight(string(t.read(start, t.end(r.first))), " \t")))
			place = &c
		case sortAscending, sortDescending:
			if r.first == r.last {
				continue
			}
			old := string(t.read(start, end))
			op.text = sortedText(old, cmd == sortDescending)
			for _, i := range r.indices {
				next[i] = oriented(d.carets[i], start+shift, after+shift)
			}
			if old != op.text {
				ops = append(ops, op)
			}
			continue
		}
		if op.a != op.b || op.text != "" {
			ops = append(ops, op)
		}
		for _, i := range r.indices {
			c := d.carets[i]
			translate := func(p int) int {
				if after > end && p == after {
					return limit
				}
				return p + offset
			}
			next[i] = cursor{translate(c.Anchor), translate(c.Head)}
			if place != nil {
				next[i] = *place
			}
		}
		shift += len(op.text) - (op.b - op.a)
	}
	d.apply(ops, false)
	d.lastType = time.Time{}
	d.carets = uniqueCarets(next)
	return nil
}

func (d *document) caseChange(cmd commandID, r editRange, next []cursor, shift int) change {
	letter := unicode.ToUpper
	if cmd == lowercase {
		letter = unicode.ToLower
	}
	// strings.ToUpper and ToLower replace bytes that are not UTF-8.
	convert := func(s string) string {
		var out strings.Builder
		out.Grow(len(s))
		for len(s) > 0 {
			r, n := utf8.DecodeRuneInString(s)
			if r == utf8.RuneError {
				out.WriteString(s[:n])
			} else {
				out.WriteRune(letter(r))
			}
			s = s[n:]
		}
		return out.String()
	}
	lo, hi := r.first, r.last+1
	s := string(d.root.read(lo, hi))
	text := convert(s)
	for _, i := range r.indices {
		c := d.carets[i]
		if c.empty() {
			next[i] = point(lo + shift + len(convert(s[:c.Head-lo])))
		} else {
			next[i] = oriented(c, lo+shift, lo+shift+len(text))
		}
	}
	if s == text {
		return change{}
	}
	return change{lo, hi, text}
}

func oriented(old cursor, lo, hi int) cursor {
	if old.Anchor > old.Head {
		return cursor{hi, lo}
	}
	return cursor{lo, hi}
}

func uniqueCarets(cs []cursor) []cursor {
	if len(cs) < 2 {
		return cs
	}
	seen := map[[2]int]bool{}
	out := cs[:0]
	for i, c := range cs {
		k := [2]int{c.lo(), c.hi()}
		if seen[k] || i < len(cs)-1 && k == [2]int{cs[len(cs)-1].lo(), cs[len(cs)-1].hi()} {
			continue
		}
		seen[k] = true
		out = append(out, c)
	}
	return out
}

func joinText(text string) string {
	var out strings.Builder
	out.Grow(len(text))
	for {
		line, rest, more := strings.Cut(text, "\n")
		if out.Len() > 0 {
			line = strings.TrimLeft(line, " \t")
		}
		if more {
			line = strings.TrimRight(line, " \t\r")
		}
		if line != "" {
			if out.Len() > 0 {
				out.WriteByte(' ')
			}
			out.WriteString(line)
		}
		if !more {
			return out.String()
		}
		text = rest
	}
}

// Preserve the separators in their original positions, including mixed
// LF and CRLF files. The final separator is outside the replacement.
func sortedText(text string, desc bool) string {
	lines := strings.Split(text, "\n")
	var cr []bool
	for i, s := range lines[:len(lines)-1] {
		if strings.HasSuffix(s, "\r") {
			if cr == nil {
				cr = make([]bool, len(lines))
			}
			cr[i] = true
			lines[i] = s[:len(s)-1]
		}
	}
	sort.Strings(lines)
	if desc {
		for i, j := 0, len(lines)-1; i < j; i, j = i+1, j-1 {
			lines[i], lines[j] = lines[j], lines[i]
		}
	}
	for i, yes := range cr {
		if yes {
			lines[i] += "\r"
		}
	}
	return strings.Join(lines, "\n")
}

// Build only deletions. Leave all untouched pieces and original EOLs in place.
func (d *document) trimTrailing() error {
	t := d.root
	var ops []change
	for _, r := range d.editRanges(trimSpaces) {
		if d.src != nil && d.src.ready != nil && r.last == t.lines()-1 {
			return errors.New("Indexing…")
		}
		for row := r.first; row <= r.last; row++ {
			end := t.end(row)
			at := end
			for at > 0 {
				b := t.at(at - 1)
				if b != ' ' && b != '\t' {
					break
				}
				at--
			}
			if at < end {
				ops = append(ops, change{at, end, ""})
			}
		}
	}
	if len(ops) > 0 {
		d.applyLineEdits(ops)
	}
	return nil
}
