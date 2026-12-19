package main

import "bytes"

func markerRun(b []byte) int {
	i := 1
	for i < len(b) && b[i] == b[0] {
		i++
	}
	return i
}

func (s *syntax) markdownFence(b []byte) bool {
	b = b[skipSpace(b):]
	if len(b) < 3 || b[0] != 96 && b[0] != '~' {
		return false
	}
	n := markerRun(b)
	if n < 3 {
		return false
	}
	info := bytes.TrimSpace(b[n:])
	if s.fence != 0 {
		if b[0] != s.fence || n < s.fenceLen || len(info) > 0 {
			return false
		}
		*s = syntax{kind: markdown}
		return true
	}
	*s = syntax{fence: b[0], fenceLen: n}
	lang := info[:nameEnd(info)]
	switch {
	case bytes.EqualFold(lang, []byte("html")), bytes.EqualFold(lang, []byte("svg")):
		s.kind = htmlCode
	case bytes.EqualFold(lang, []byte("css")):
		s.kind = cssCode
	case bytes.EqualFold(lang, []byte("js")), bytes.EqualFold(lang, []byte("javascript")):
		s.kind = jsCode
	case bytes.EqualFold(lang, []byte("ts")), bytes.EqualFold(lang, []byte("typescript")):
		s.kind = tsCode
	case bytes.EqualFold(lang, []byte("jsx")):
		s.kind = jsxCode
	case bytes.EqualFold(lang, []byte("tsx")):
		s.kind = tsxCode
	}
	return true
}

func (s *syntax) md(p *palette, b []byte, first bool) (int, ink) {
	if s.htmlComment || s.inTag || s.style || s.script {
		return s.html(p, b)
	}
	if s.linkEnd != 0 {
		end := s.linkEnd
		s.linkEnd = 0
		if i := bytes.IndexByte(b, end); i > 0 {
			return i + 1, p.green
		}
	}
	if first {
		i := skipSpace(b)
		if i == len(b) {
			return i, p.fg
		}
		text := b[i:]
		n := markerRun(text)
		gap := n == len(text) || space(text[n])
		switch text[0] {
		case '#':
			if n <= 6 && gap {
				return len(b), p.blue
			}
		case '>':
			return len(b), p.dim
		case '-', '*', '_', '+', '=':
			if n >= 3 && n+skipSpace(text[n:]) == len(text) {
				return len(b), p.purple
			}
			if gap && n == 1 && (text[0] == '-' || text[0] == '*' || text[0] == '+') {
				return i + 1, p.teal
			}
		default:
			if digit(text[0]) {
				j := 1
				for j < len(text) && digit(text[j]) {
					j++
				}
				if j+1 < len(text) && (text[j] == '.' || text[j] == ')') && space(text[j+1]) {
					return i + j + 1, p.teal
				}
			}
		}
	}
	c := b[0]
	switch c {
	case 96, '*', '_', '~':
		n := markerRun(b)
		if n < len(b) && (c == 96 || !space(b[n])) && (c != '~' || n >= 2) {
			if j := bytes.Index(b[n:], b[:n]); j > 0 {
				color := p.teal
				switch {
				case c == 96:
					color = p.gold
				case c == '~':
					color = p.muted
				case n >= 2:
					color = p.purple
				}
				return 2*n + j, color
			}
		}
		return n, p.fg
	case '[':
		if j := bytes.IndexByte(b, ']'); j >= 0 && j+1 < len(b) {
			switch b[j+1] {
			case '(':
				s.linkEnd = ')'
				return j + 1, p.blue
			case '[':
				s.linkEnd = ']'
				return j + 1, p.blue
			case ':':
				return j + 1, p.blue
			}
		}
		if len(b) >= 3 && b[2] == ']' && (b[1] == ' ' || b[1] == 'x' || b[1] == 'X') {
			return 3, p.green
		}
	case '!':
		if len(b) > 1 && b[1] == '[' {
			return 1, p.blue
		}
	case '<':
		if j := bytes.IndexByte(b, '>'); j > 0 && !bytes.ContainsAny(b[:j], " \t") && bytes.ContainsAny(b[:j], ":@") {
			return j + 1, p.blue
		}
		if len(b) > 1 && (ident(b[1]) || b[1] == '/' || b[1] == '!') {
			return s.html(p, b)
		}
	case '|':
		return 1, p.dim
	case '\\':
		if len(b) > 1 && b[1] < 128 {
			return 2, p.fg
		}
	}
	// Keep prose (including identifiers with underscores) in the normal
	// text color. Only punctuation with Markdown meaning starts a token.
	i := 1
	for i < len(b) {
		switch b[i] {
		case 96, '*', '~', '[', '!', '<', '|', '\\':
			return i, p.fg
		case '_':
			if !ident(b[i-1]) && !digit(b[i-1]) {
				return i, p.fg
			}
		}
		i++
	}
	return i, p.fg
}
