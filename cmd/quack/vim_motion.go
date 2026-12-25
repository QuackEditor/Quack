package main

import (
	"strconv"
	"strings"
)

// Parse one complete Normal command, or wait for the rest of a count,
// operator, text object, or two-key motion. Counts multiply in e.g. 2d3w.
type vimCommand struct {
	op, motion string
	count      int
	explicit   bool
}

func parseVim(keys string, visual bool) (vimCommand, bool) {
	c := vimCommand{count: 1}
	count := func() {
		if keys == "" || keys[0] < '1' || keys[0] > '9' {
			return
		}
		rest := strings.TrimLeft(keys, "0123456789")
		n, _ := strconv.Atoi(keys[:len(keys)-len(rest)])
		c.count = int(min(100000, int64(c.count)*int64(min(n, 100000))))
		c.explicit = true
		keys = rest
	}
	count()
	if keys != "" && strings.ContainsRune("dcy", rune(keys[0])) {
		c.op, keys = keys[:1], keys[1:]
		if visual {
			return c, true
		}
		count()
	}
	switch keys {
	case "", "g", "r", "f", "F", "t", "T":
		return c, false
	}
	if (c.op != "" || visual) && (keys == "i" || keys == "a") {
		return c, false
	}
	c.motion = keys
	return c, true
}

func vimColumn(t *tree, p int) int {
	row := t.prefix(p).lines
	if p == t.end(row) && p > t.start(row) {
		return t.prev(p)
	}
	return p
}

func firstNonBlank(t *tree, row int) int {
	p, end := t.start(row), t.end(row)
	for p < end && (t.at(p) == ' ' || t.at(p) == '\t') {
		p++
	}
	return p
}

func wordEnd(t *tree, p int) int {
	for p < t.len() && t.kind(p) == 0 {
		p = t.next(p)
	}
	k := t.kind(p)
	for p < t.len() && t.kind(p) == k {
		p = t.next(p)
	}
	return p
}

// Motion endpoints are exclusive for operators. A standalone e or $
// instead lands on the last character, never inside a multibyte rune.
func (c vimCommand) move(d *document, from int) (int, bool) {
	t, n := d.root, c.count
	p := from
	row := t.prefix(p).lines
	start, end := t.start(row), t.end(row)
	switch c.motion {
	case "h", "l":
		for ; n > 0; n-- {
			if c.motion == "h" {
				p = max(start, t.prev(p))
			} else {
				p = min(end, t.next(p))
			}
			if p == start || p == end {
				break
			}
		}
	case "j", "k":
		if c.motion == "k" {
			n = -n
		}
		target := clamp(row+n, 0, t.lines()-1)
		// Vim cancels the operator when there is no line to move to.
		if c.op != "" && target == row {
			return from, false
		}
		col, _ := t.xy(p, d.indent.size())
		p = t.offset(target, col, d.indent.size())
	case "0":
		p = start
	case "^":
		p = firstNonBlank(t, row)
	case "$":
		p = t.end(min(row+n-1, t.lines()-1))
	case "gg", "G":
		target := n - 1
		if c.motion == "G" && !c.explicit {
			target = t.lines() - 1
		}
		p = firstNonBlank(t, min(target, t.lines()-1))
	case "w", "b", "e":
		for i := 0; i < n; i++ {
			last := p
			switch c.motion {
			case "w":
				if c.op == "c" && i == n-1 && t.kind(p) != 0 {
					p = wordEnd(t, p)
				} else {
					p = wordRight(t, p)
					if c.op != "" && (c.op != "c" || t.kind(from) == 0) {
						// Vim counts an empty line as a word here.
						at := t.prefix(last).lines
						for r := at + 1; t.start(r) < p; r++ {
							if t.start(r) == t.end(r) {
								p = t.start(r)
								break
							}
						}
						if i == n-1 {
							stop := t.end(at)
							if last == stop && from == start && c.op != "c" {
								stop = t.start(at + 1)
							}
							p = min(p, stop)
						}
					}
				}
			case "b":
				p = wordLeft(t, p)
			case "e":
				if i == 0 && p < t.len() && t.kind(p) != 0 && t.kind(t.next(p)) != t.kind(p) {
					p = t.next(p)
				}
				p = wordEnd(t, p)
			}
			if last == p {
				break
			}
		}
		if c.motion == "e" && c.op == "" && p > 0 {
			p = t.prev(p)
		}
	default:
		if len(c.motion) < 2 || !strings.ContainsAny(c.motion[:1], "fFtT") {
			return from, false
		}
		backwards := c.motion[0] == 'F' || c.motion[0] == 'T'
		for n > 0 {
			if backwards {
				if p <= start {
					return from, false
				}
				p = t.prev(p)
			} else {
				p = t.next(p)
				if p >= end {
					return from, false
				}
			}
			if string(t.read(p, t.next(p))) == c.motion[1:] {
				n--
			}
		}
		if c.motion[0] == 't' {
			p = t.prev(p)
		}
		if c.motion[0] == 'T' {
			p = t.next(p)
		}
		if c.op != "" && !backwards {
			p = t.next(p)
		}
	}
	if c.op == "" {
		p = vimColumn(t, p)
	}
	return p, true
}

func (c vimCommand) textObject(t *tree, at int) (cursor, bool) {
	around, object := c.motion[0] == 'a', c.motion[1]
	row := t.prefix(at).lines
	start, end := t.start(row), t.end(row)
	if object == 'w' {
		if at >= t.len() {
			return cursor{}, false
		}
		lo, hi, k := at, at, t.kind(at)
		for lo > start && t.kind(t.prev(lo)) == k {
			lo = t.prev(lo)
		}
		for hi < end && t.kind(hi) == k {
			hi = t.next(hi)
		}
		for i := 1; i < c.count && hi < end; i++ {
			hi = min(end, wordEnd(t, hi))
		}
		if around {
			old := hi
			for hi < end && t.kind(hi) == 0 {
				hi = t.next(hi)
			}
			if old == hi {
				for lo > start && t.kind(t.prev(lo)) == 0 {
					lo = t.prev(lo)
				}
			}
		}
		return cursor{lo, hi}, lo < hi
	}
	left, right := -1, -1
	if object == '"' || object == '\'' || object == 96 {
		escaped := false
		for i := start; i < end; i++ {
			ch := t.at(i)
			if ch == object && !escaped {
				if left < 0 {
					left = i
				} else if i >= at {
					right = i
					break
				} else {
					left = -1
				}
			}
			escaped = ch == '\\' && !escaped
		}
	} else if pair := strings.IndexByte(bracketPairs, object); pair >= 0 {
		open, close := bracketPairs[pair&^1], bracketPairs[pair|1]
		depth := 0
		for i := at; i >= 0 && at-i < 8<<20; i-- {
			if t.at(i) == close && i != at {
				depth++
			}
			if t.at(i) == open {
				if depth == 0 {
					left = i
					break
				}
				depth--
			}
		}
		if left >= 0 {
			for i := left + 1; i < t.len() && i-left < 8<<20; i++ {
				if t.at(i) == open {
					depth++
				}
				if t.at(i) == close {
					if depth == 0 {
						right = i
						break
					}
					depth--
				}
			}
		}
	}
	if left < 0 || right < 0 {
		return cursor{}, false
	}
	if around {
		return cursor{left, right + 1}, true
	}
	return cursor{left + 1, right}, true
}

func (c vimCommand) span(d *document, at int) (cursor, bool, bool) {
	t := d.root
	if c.op == c.motion {
		row := t.prefix(at).lines
		return cursor{t.start(row), t.start(row + c.count)}, true, true
	}
	if len(c.motion) == 2 && (c.motion[0] == 'i' || c.motion[0] == 'a') {
		sel, ok := c.textObject(t, at)
		return sel, false, ok
	}
	p, ok := c.move(d, at)
	switch c.motion {
	case "j", "k", "gg", "G":
		return cursor{t.start(t.prefix(min(p, at)).lines), t.start(t.prefix(max(p, at)).lines + 1)}, true, ok
	}
	return cursor{at, p}, false, ok
}
