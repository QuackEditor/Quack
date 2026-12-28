package main

import "bytes"

func (kind syntaxKind) ini() bool {
	switch kind {
	case iniCode, editorConfigCode, gitConfigCode, desktopCode, systemdCode:
		return true
	}
	return false
}

// Keep the assignment local to one line. Only the first separator belongs
// to the key, even when the value contains another assignment or a URL.
func (s *lexState) iniToken(p *palette, b []byte, kind syntaxKind, first bool) (int, ink) {
	if first {
		s.want = iniKey
	}
	if n := skipSpace(b); n > 0 {
		// In generic INI a trailing comment needs a value and a gap.
		// In particular, "accent = #ffcc00" starts with the value.
		if kind == iniCode && s.want == iniText && n < len(b) && (b[n] == ';' || b[n] == '#') {
			return len(b), p.muted
		}
		return n, p.dim
	}
	c := b[0]
	if c == '#' || c == ';' && kind != desktopCode {
		if s.want == iniKey || kind == gitConfigCode {
			return len(b), p.muted
		}
	}
	switch s.want {
	case iniKey:
		if c == '[' {
			s.want = iniText
			return s.iniSection(b, kind), p.blue
		}
		var end int
		switch kind {
		case iniCode:
			end = bytes.IndexAny(b, "=:")
		case gitConfigCode:
			end = bytes.IndexAny(b, "=;#")
			if end < 0 {
				end = len(b) // Git permits boolean keys without a value.
			}
		default:
			end = bytes.IndexByte(b, '=')
		}
		if end > 0 {
			s.want = iniSeparator
			return len(bytes.TrimRight(b[:end], " \t\r")), p.teal
		}
	case iniSeparator:
		s.want = 0
		return 1, p.dim
	}

	start := s.want == 0
	s.want = iniText
	if c == '"' || c == '\'' && (kind == iniCode || kind == systemdCode) {
		return s.quoted(b, &languages[kind]), p.green
	}
	n := 1
	for n < len(b) && !space(b[n]) {
		// Git comments need no separating space. A quote in the
		// middle of a word can protect either marker.
		if kind == gitConfigCode && (b[n] == '"' || b[n] == '#' || b[n] == ';') {
			break
		}
		if kind == iniCode && (b[n] == '"' || b[n] == '\'' && b[n-1] == '=') {
			break
		}
		n++
	}
	// Only a complete value is a literal. "on" in "Always on" is prose.
	if start && (iniNumber(b[:n]) || languages[kind].classify(b[:n]) == wordLiteral) {
		end := n + skipSpace(b[n:])
		if end == len(b) || (kind == iniCode || kind == gitConfigCode) && (b[end] == '#' || b[end] == ';') {
			return n, p.gold
		}
	}
	return n, p.fg
}

func (s *lexState) iniSection(b []byte, kind syntaxKind) int {
	// EditorConfig globs can contain their own character classes.
	if kind == editorConfigCode {
		if i := bytes.LastIndexByte(b, ']'); i >= 0 {
			return i + 1
		}
		return len(b)
	}
	for i := 1; i < len(b); i++ {
		if b[i] == ']' {
			return i + 1
		}
		if kind == gitConfigCode && b[i] == '"' {
			i += s.quoted(b[i:], &languages[kind]) - 1
		}
	}
	return len(b)
}

func iniNumber(b []byte) bool {
	if b[0] == '+' || b[0] == '-' {
		b = b[1:]
		if len(b) == 0 {
			return false
		}
	}
	if digit(b[0]) || b[0] == '.' && len(b) > 1 && digit(b[1]) {
		return jsNumber(b) == len(b)
	}
	return false
}
