package main

import (
	"bytes"
	"context"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

// Only inspect bounded line prefixes for gutter hints. Indentation changes
// are intentionally approximate while editing incomplete code.
type foldLine struct {
	indent, heading      int
	comment, open, close byte
	blank                bool
}

func classifyFold(b []byte, kind syntaxKind, size int) foldLine {
	l := foldLine{}
	for len(b) > 0 && (b[0] == ' ' || b[0] == '\t') {
		if b[0] == '\t' {
			l.indent += size
		} else {
			l.indent++
		}
		b = b[1:]
	}
	b = bytes.TrimRight(b, " \t\r")
	if len(b) == 0 {
		l.blank = true
		return l
	}
	if kind == markdown {
		for l.heading < len(b) && b[l.heading] == '#' {
			l.heading++
		}
		if l.heading > 6 || l.heading < len(b) && b[l.heading] != ' ' {
			l.heading = 0
		}
		return l
	}
	switch {
	case bytes.HasPrefix(b, []byte("//")):
		l.comment = '/'
	case b[0] == '#':
		l.comment = '#'
	case bytes.HasPrefix(b, []byte("/*")) && !bytes.Contains(b, []byte("*/")):
		l.comment = '*'
	}
	if bytes.Contains(b, []byte("*/")) {
		l.close = '*'
	} else if bytes.IndexByte([]byte("}])"), b[0]) >= 0 {
		l.close = b[0]
	}
	switch b[len(b)-1] {
	case '{':
		l.open = '}'
	case '[':
		l.open = ']'
	case '(':
		l.open = ')'
	}
	return l
}

func (l foldLine) starts(next foldLine) bool {
	if l.blank {
		return false
	}
	if l.heading > 0 {
		return !next.blank && (next.heading == 0 || next.heading > l.heading)
	}
	if l.comment != 0 {
		return l.comment == '*' || next.comment == l.comment
	}
	return !next.blank && (next.indent > l.indent || l.open != 0)
}

func (l foldLine) ends(next foldLine) (end, include bool) {
	switch {
	case l.heading > 0:
		return next.heading != 0 && next.heading <= l.heading, false
	case l.comment == '*':
		return next.close == '*', true
	case l.comment != 0:
		return next.comment != l.comment, false
	}
	return next.indent <= l.indent, l.open != 0 && l.open == next.close
}

const foldPrefix = 256

func (a *app) foldable(d *document, line int) bool {
	if _, ok := d.folds.at(line); ok {
		return true
	}
	if _, ok := d.foldCandidates().at(line); ok {
		return true
	}
	t := d.root
	if line < 0 || line+1 >= t.lines() {
		return false
	}
	kind, _ := d.languageFor(a.activeName())
	read := func(i int) foldLine {
		start := t.start(i)
		return classifyFold(t.read(start, min(start+foldPrefix, t.end(i))), kind, d.indent.size())
	}
	head := read(line)
	if head.blank {
		return false
	}
	if line > 0 && head.comment != 0 && read(line-1).comment == head.comment {
		return false
	}
	for i := line + 1; i < min(t.lines(), line+5); i++ {
		if next := read(i); !next.blank {
			return head.starts(next)
		}
	}
	return false
}

// A single fold scans forward only to its boundary. Fold All resolves every
// nesting level in one pass. Work on larger snapshots runs off the UI thread.
func (a *app) localFolds(t *tree, kind syntaxKind, size, line int, apply func([]foldRange)) {
	first := max(0, line)
	start := t.start(first)
	work := func(ctx context.Context) func() {
		ranges := scanFolds(ctx, t, start, first, kind, size, line < 0)
		return func() { apply(ranges) }
	}
	if t.len()-start > 128<<10 {
		a.asyncScan(work)
	} else {
		work(context.Background())()
	}
}

func scanFolds(ctx context.Context, t *tree, start, first int, kind syntaxKind, size int, all bool) []foldRange {
	type block struct {
		foldLine
		line int
	}
	var stack []block
	var out []foldRange
	prev := block{line: -1}
	last := first - 1
	emit := func(start, end int) {
		if (all || start == first) && end > start && len(out) < lspbridge.MaxFolds {
			out = append(out, foldRange{StartLine: start, EndLine: end})
		}
	}
	visit := func(i int, b []byte) bool {
		l := classifyFold(b, kind, size)
		if l.blank {
			return true
		}
		if prev.line >= 0 && prev.starts(l) && len(stack) < 128 {
			if len(stack) == 0 || stack[len(stack)-1].comment == 0 {
				stack = append(stack, prev)
			}
		}
		for len(stack) > 0 {
			head := stack[len(stack)-1]
			end, include := head.ends(l)
			if !end {
				break
			}
			until := last
			if include {
				until = i
			}
			emit(head.line, until)
			stack = stack[:len(stack)-1]
			if include {
				break
			}
		}
		if !all && i > first && len(stack) == 0 {
			return false
		}
		prev = block{l, i}
		last = i
		return len(out) < lspbridge.MaxFolds
	}
	if err := visitLinesFrom(ctx, t, start, foldPrefix, func(row, _, _ int, b []byte) bool { return visit(first+row-1, b) }); err != nil {
		return nil
	}
	for _, head := range stack {
		emit(head.line, last)
	}
	return out
}
