package main

import (
	"bytes"
	"slices"
	"sort"
	"strings"
)

// Scope lookup is local to the caret and the top few visible rows. Cache
// those queries across frames without retaining any old document trees.
const (
	scopeLines = 384
	scopeBytes = 24 << 10
	maxSticky  = 3
)

type scopePath struct {
	line    int
	parents [8]int // nearest first
	n       int
}

func (p *scopePath) add(line int) {
	if p.n < len(p.parents) {
		p.parents[p.n] = line
		p.n++
	}
}

type scopeCache struct {
	version    uint64
	hints      *foldSet
	kind       syntaxKind
	size       int
	paths      [maxSticky + 3]scopePath
	used, next int
	caret      int
	labels     []scopeLabel
}

type scopeLabel struct {
	line int
	text string
}

func (d *document) scopeData(kind syntaxKind) *scopeCache {
	if d.scopes == nil {
		d.scopes = &scopeCache{caret: -1}
	}
	c := d.scopes
	size, hints := d.indent.size(), d.foldCandidates()
	if c.version != d.version || c.hints != hints || c.kind != kind || c.size != size {
		*c = scopeCache{version: d.version, hints: hints, kind: kind, size: size, caret: -1, labels: c.labels[:0]}
	}
	return c
}

func scopePrefix(t *tree, line int) []byte {
	start := t.start(line)
	return t.read(start, min(t.end(line), start+foldPrefix))
}

func (c *scopeCache) parents(t *tree, line int) scopePath {
	for i := 0; i < c.used; i++ {
		if c.paths[i].line == line {
			return c.paths[i]
		}
	}
	p := c.lookup(t, line)
	c.paths[c.next] = p
	c.next = (c.next + 1) % len(c.paths)
	c.used = min(c.used+1, len(c.paths))
	return p
}

func (c *scopeCache) lookup(t *tree, line int) scopePath {
	p := scopePath{line: line}
	if line <= 0 || line >= t.lines() {
		return p
	}
	// Reuse ranges already returned by the language server, including scopes
	// whose headers are too far away for the local fallback.
	if h := c.hints; h != nil {
		i := sort.Search(len(h.Ranges), func(i int) bool { return h.Ranges[i].StartLine >= line })
		for j := i - 1; j >= max(0, i-scopeLines) && p.n < len(p.parents); j-- {
			r := h.Ranges[j]
			if r.EndLine >= line {
				p.add(r.StartLine)
			}
		}
		i = sort.Search(len(h.outer), func(i int) bool { return h.outer[i].StartLine >= line })
		if i > 0 {
			r := h.outer[i-1]
			if r.EndLine >= line && (p.n == 0 || p.parents[p.n-1] != r.StartLine) {
				p.add(r.StartLine)
			}
		}
		if p.n > 0 {
			return p
		}
	}
	if c.kind == plainCode {
		return p
	}
	current := classifyFold(scopePrefix(t, line), c.kind, c.size)
	for n := line + 1; current.blank && n < min(t.lines(), line+5); n++ {
		current = classifyFold(scopePrefix(t, n), c.kind, c.size)
	}
	depth := current.indent
	if current.close != 0 {
		depth++
	}
	if c.kind == markdown {
		depth = current.heading
		if depth == 0 {
			depth = 7
		}
	}
	if depth == 0 {
		return p
	}
	end := t.start(line)
	// Read a bounded window once instead of a separate tree lookup per line.
	start := max(0, end-scopeBytes)
	var scratch [scopeBytes]byte
	b := t.readInto(start, end, scratch[:])
	for i := line - 1; i >= max(0, line-scopeLines) && len(b) > 0 && p.n < len(p.parents); i-- {
		b = b[:len(b)-1]
		j := bytes.LastIndexByte(b, '\n') + 1
		if j == 0 && start > 0 {
			break
		}
		data := b[j:]
		b = b[:j]
		l := classifyFold(data[:min(len(data), foldPrefix)], c.kind, c.size)
		if l.blank || l.comment != 0 {
			continue
		}
		if c.kind == markdown {
			if l.heading != 0 && l.heading < depth {
				p.add(i)
				depth = l.heading
			}
			if depth == 1 {
				break
			}
			continue
		}
		if l.indent >= depth {
			continue
		}
		depth = l.indent
		// A closing delimiter or a sibling statement ends a scope.
		if l.open != 0 || l.close == 0 && !bytes.HasSuffix(bytes.TrimSpace(data), []byte(";")) {
			p.add(i)
		}
		if depth == 0 {
			break
		}
	}
	return p
}

func scopeName(kind syntaxKind, b []byte, parent bool) string {
	b = bytes.TrimSpace(b)
	if len(b) == 0 {
		return ""
	}
	for _, r := range symbolRules(kind) {
		if m := r.FindSubmatchIndex(b); m != nil {
			return string(b[m[2]:m[3]])
		}
	}
	if !parent {
		return ""
	}
	text := strings.TrimSpace(strings.TrimRight(string(b), "{[:"))
	if i := strings.IndexAny(text, " \t("); i > 0 {
		switch text[:i] {
		case "if", "for", "switch", "while", "catch", "case", "else", "match":
			return text[:i]
		}
	}
	return text
}

func (c *scopeCache) symbols(t *tree, line int) []scopeLabel {
	if c.caret == line {
		return c.labels
	}
	c.caret = line
	c.labels = c.labels[:0]
	if c.kind == plainCode {
		return nil
	}
	path := c.parents(t, line)
	lines := path.parents[:path.n]
	slices.Reverse(lines)
	add := func(i int, parent bool) {
		if name := scopeName(c.kind, scopePrefix(t, i), parent); name != "" {
			c.labels = append(c.labels, scopeLabel{i, name})
		}
	}
	for _, i := range lines {
		add(i, true)
	}
	add(line, false)
	return c.labels
}
