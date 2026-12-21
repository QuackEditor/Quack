package main

import "bytes"

// Recognize type arguments in calls such as useState<Item[]>([]) and
// components such as <List<Item> ...>. Go uses square brackets instead.
func typeArguments(b []byte) int {
	open, close := byte('<'), byte('>')
	if len(b) > 0 && b[0] == '[' {
		open, close = '[', ']'
	}
	depth := 0
	for i, c := range b {
		switch c {
		case open:
			depth++
		case close:
			if c == '>' && i > 0 && b[i-1] == '=' {
				continue
			}
			depth--
			if depth == 0 {
				return i + 1
			}
		case ';':
			return 0
		}
	}
	return 0
}

func startsJSX(b []byte, typed bool) bool {
	if len(b) < 2 {
		return false
	}
	if b[1] == '>' || b[1] == '/' {
		return true
	}
	if !ident(b[1]) {
		return false
	}
	if typed {
		// TSX generic arrows commonly start with <T,> or <T extends ...>.
		i := 1 + jsIdent(b[1:])
		tail := b[i+skipSpace(b[i:]):]
		if len(tail) > 0 && (tail[0] == ',' || tail[0] == '=') || bytes.HasPrefix(tail, []byte("extends ")) {
			return false
		}
		if bytes.HasPrefix(tail, []byte(">(")) && bytes.Contains(tail, []byte("=>")) {
			return false
		}
	}
	return true
}

func (j *jsState) openTag(p *palette, b []byte) (int, ink) {
	i := 1
	if b[1] == '/' {
		j.mode = jsxClose
		i++
	} else {
		j.enter(jsxTag)
	}
	start := i
	i += markupNameEnd(b[i:])
	name := b[start:i]
	if len(name) > 0 && (name[0] >= 'A' && name[0] <= 'Z' || bytes.IndexByte(name, '.') >= 0) {
		return i, p.function
	}
	return i, p.purple
}

func (j *jsState) jsx(p *palette, b []byte) (int, ink) {
	c := b[0]
	if j.quote != 0 || j.mode == jsxTag && (c == '\'' || c == '"') {
		return attributeString(b, &j.quote), p.green
	}
	if c == '{' && j.mode != jsxClose {
		j.enter(jsBody)
		return 1, p.purple
	}
	if j.mode == jsxText {
		if c == '<' && startsJSX(b, false) {
			return j.openTag(p, b)
		}
		return markupText(p, b, true)
	}
	switch {
	case space(c):
		return skipSpace(b), p.fg
	case c == '>':
		if j.mode == jsxClose {
			j.leave()
		} else {
			j.mode = jsxText
		}
		return 1, p.purple
	case bytes.HasPrefix(b, []byte("/>")):
		j.leave()
		return 2, p.purple
	case c == '<':
		if n := typeArguments(b); n > 0 {
			return n, p.teal
		}
	case c == '=':
		return 1, p.dim
	}
	return max(1, markupNameEnd(b)), p.teal
}
